package main

// The text of a PDF. A damaged or hostile file can make a PDF reader run on or crash, so it is read in a
// process of its own (this program with »pdf-text«) that ends with the call's time.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const pdfTime = 30 * time.Second

type pdfText struct {
	Pages int      `json:"pages"` // of the whole file
	From  int      `json:"from"`
	Texts []string `json:"texts"` // the pages from From on, until enough characters
}

var pdfCommand = func(ctx context.Context, args ...string) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, self, append([]string{"pdf-text"}, args...)...), nil
}

func readPDF(ctx context.Context, data []byte, from, max int) (pdfText, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfTime)
	defer cancel()
	var out pdfText
	cmd, err := pdfCommand(ctx, strconv.Itoa(from), strconv.Itoa(max))
	if err != nil {
		return out, err
	}
	var buf bytes.Buffer
	cmd.Stdin, cmd.Stdout = bytes.NewReader(data), &buf
	if err := cmd.Run(); err != nil {
		return out, err
	}
	return out, json.Unmarshal(buf.Bytes(), &out)
}

// cmdPDF is the process: the file on stdin, pdfText on stdout.
func cmdPDF(args []string, in io.Reader, out io.Writer) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("PDF nicht lesbar")
		}
	}()
	if len(args) != 2 {
		return errors.New("pdf-text SEITE ZEICHEN")
	}
	from, _ := strconv.Atoi(args[0])
	max, _ := strconv.Atoi(args[1])
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	ans := pdfText{Pages: r.NumPage(), From: from, Texts: []string{}}
	for n, i := 0, from; i <= ans.Pages && n < max; i++ {
		t := ""
		if p := r.Page(i); !p.V.IsNull() {
			t = pageText(p)
		}
		ans.Texts = append(ans.Texts, t)
		n += utf8.RuneCountInString(t)
	}
	return json.NewEncoder(out).Encode(ans)
}

// piece: a string shown on a page, from x to end on the line at y.
type piece struct {
	x, end, y, size float64
	text            string
}

// matrix [a b c d e f] as in PDF: x' = a·x + c·y + e, y' = b·x + d·y + f.
type matrix [6]float64

func (m matrix) mul(n matrix) matrix { // m first, then n
	return matrix{m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3], m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5]}
}

func shift(x, y float64) matrix { return matrix{1, 0, 0, 1, x, y} }

// pdfFont: a font with its widths, in thousandths of the size. The library knows them only for simple
// fonts; without those of composite fonts (two bytes per character, as Word and browsers write them) a
// gap between words cannot be told from one between two letters.
type pdfFont struct {
	pdf.Font
	enc    pdf.TextEncoding
	double bool
	wide   map[int]float64
	other  float64
}

func newFont(f pdf.Font) *pdfFont {
	o := &pdfFont{Font: f, enc: f.Encoder(), other: 1000}
	if f.V.Key("Subtype").Name() != "Type0" {
		return o
	}
	o.double, o.wide = true, map[int]float64{}
	d := f.V.Key("DescendantFonts").Index(0)
	if dw := d.Key("DW"); !dw.IsNull() {
		o.other = dw.Float64()
	}
	w := d.Key("W") // first [w w …]  or  first last w
	for i := 0; i+1 < w.Len(); {
		first, next := int(w.Index(i).Int64()), w.Index(i+1)
		if next.Kind() == pdf.Array {
			for j := 0; j < next.Len(); j++ {
				o.wide[first+j] = next.Index(j).Float64()
			}
			i += 2
			continue
		}
		for c := first; c <= int(next.Int64()) && c <= 0xffff; c++ {
			o.wide[c] = w.Index(i + 2).Float64()
		}
		i += 3
	}
	return o
}

// width of a shown string, unscaled; c and word are the extra spacing per character and per blank.
func (f *pdfFont) width(raw string, size, c, word float64) float64 {
	sum := 0.0
	if f.double {
		for i := 0; i+1 < len(raw); i += 2 {
			w, ok := f.wide[int(raw[i])<<8|int(raw[i+1])]
			if !ok {
				w = f.other
			}
			sum += w/1000*size + c
		}
		return sum
	}
	for i := 0; i < len(raw); i++ {
		w := f.Width(int(raw[i]))
		if w == 0 { // one of the standard fonts, whose widths a file need not carry
			w = 520
			if strings.IndexByte(" .,:;iljtf'|!()I", raw[i]) >= 0 {
				w = 278
			}
		}
		sum += w/1000*size + c
		if raw[i] == ' ' {
			sum += word
		}
	}
	return sum
}

// pieces reads a content stream; forms (depth) are pages within the page.
func pieces(contents, resources pdf.Value, base matrix, depth int, out *[]piece) {
	type state struct {
		ctm                            matrix
		font                           *pdfFont
		size, c, word, scale, lead, up float64
	}
	g := state{ctm: base, scale: 1}
	var saved []state
	tm, line := matrix{1, 0, 0, 1, 0, 0}, matrix{1, 0, 0, 1, 0, 0}
	fonts := map[string]*pdfFont{}
	show := func(raw string) {
		if g.font == nil || raw == "" {
			return
		}
		w := g.font.width(raw, g.size, g.c, g.word) * g.scale
		text := raw
		if g.font.enc != nil {
			text = g.font.enc.Decode(raw)
		}
		at := shift(0, g.up).mul(tm).mul(g.ctm)
		tm = shift(w, 0).mul(tm)
		to := shift(0, g.up).mul(tm).mul(g.ctm)
		*out = append(*out, piece{at[4], to[4], at[5], math.Abs(g.size) * math.Hypot(at[2], at[3]), text})
	}
	next := func(x, y float64) { line = shift(x, y).mul(line); tm = line }
	pdf.Interpret(contents, func(stk *pdf.Stack, op string) {
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}
		need := map[string]int{"cm": 6, "Tm": 6, "Td": 2, "TD": 2, "Tf": 2, "\"": 3, "Tj": 1, "TJ": 1, "'": 1, "Tc": 1, "Tw": 1, "Tz": 1, "TL": 1, "Ts": 1, "Do": 1}[op]
		if len(args) < need {
			return
		}
		args = args[len(args)-need:]
		n := func(i int) float64 { return args[i].Float64() }
		m := func() matrix { return matrix{n(0), n(1), n(2), n(3), n(4), n(5)} }
		switch op {
		case "q":
			saved = append(saved, g)
		case "Q":
			if len(saved) > 0 {
				g, saved = saved[len(saved)-1], saved[:len(saved)-1]
			}
		case "cm":
			g.ctm = m().mul(g.ctm)
		case "BT":
			tm, line = matrix{1, 0, 0, 1, 0, 0}, matrix{1, 0, 0, 1, 0, 0}
		case "Tm":
			line = m()
			tm = line
		case "Td":
			next(n(0), n(1))
		case "TD":
			g.lead = -n(1)
			next(n(0), n(1))
		case "T*":
			next(0, -g.lead)
		case "Tf":
			name := args[0].Name()
			if fonts[name] == nil {
				fonts[name] = newFont(pdf.Font{V: resources.Key("Font").Key(name)})
			}
			g.font, g.size = fonts[name], n(1)
		case "Tc":
			g.c = n(0)
		case "Tw":
			g.word = n(0)
		case "Tz":
			g.scale = n(0) / 100
		case "TL":
			g.lead = n(0)
		case "Ts":
			g.up = n(0)
		case "\"":
			g.word, g.c = n(0), n(1)
			next(0, -g.lead)
			show(args[2].RawString())
		case "'":
			next(0, -g.lead)
			show(args[0].RawString())
		case "Tj":
			show(args[0].RawString())
		case "TJ":
			for i := 0; i < args[0].Len(); i++ {
				if x := args[0].Index(i); x.Kind() == pdf.String {
					show(x.RawString())
				} else {
					tm = shift(-x.Float64()/1000*g.size*g.scale, 0).mul(tm)
				}
			}
		case "Do":
			form := resources.Key("XObject").Key(args[0].Name())
			if form.Key("Subtype").Name() != "Form" || depth >= 5 {
				return
			}
			ctm := g.ctm
			if x := form.Key("Matrix"); x.Len() == 6 {
				var f matrix
				for i := range f {
					f[i] = x.Index(i).Float64()
				}
				ctm = f.mul(ctm)
			}
			res := form.Key("Resources")
			if res.IsNull() {
				res = resources
			}
			pieces(form, res, ctm, depth+1, out)
		}
	})
}

// pageText puts the pieces of a page together in the order they were written: another height is a new
// line, a gap a blank, a wide gap (a column) a tab.
func pageText(p pdf.Page) string {
	var list []piece
	if !p.V.Key("Contents").IsNull() {
		pieces(p.V.Key("Contents"), p.Resources(), matrix{1, 0, 0, 1, 0, 0}, 0, &list)
	}
	var b strings.Builder
	for i, t := range list {
		if i > 0 {
			last := list[i-1]
			size := math.Max(math.Min(t.size, last.size), 1)
			switch gap := t.x - last.end; {
			case math.Abs(t.y-last.y) > size*0.5:
				b.WriteByte('\n')
			case gap > size*2:
				b.WriteByte('\t')
			case gap > size*0.17 || gap < -size*2:
				b.WriteByte(' ')
			}
		}
		b.WriteString(t.text)
	}
	lines := strings.Split(blanks.ReplaceAllString(b.String(), " "), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(blank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

var blanks = regexp.MustCompile(`[ \r\f\v\x{a0}]+`)
