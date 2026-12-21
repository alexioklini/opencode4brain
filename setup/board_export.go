package main

// »Herunterladen« of a view (docs/plan-ansichten.md »Renderer in der App«, step 4.7): »Als Excel«
// writes the tables of the page as the window shows them – filtered, sorted, all rows – into an
// Excel file in Downloads, one sheet per table (board/excel). The window sends the cells as text,
// as board.js drew them, and marks the cells of number columns; here German numbers (1.234,5),
// amounts (… €), shares (… %), dates (06.12.2026), months (12.2026) and times (06.12.2026, 14:30)
// become numbers and dates with a matching format, everything else stays text. The file is written
// here without a library (a workbook is a zip of a few XML files); no Python needed, so it also
// works on a device without the office packages. »Öffnen« (board/excel-open) opens only a file
// written here. »Als PDF« is the print dialog of the window (window_darwin.go brainPrint, on
// Windows the print of WebView2; the print rules in ui/app.css).

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	excelMaxBody   = 32 << 20 // what the window may send
	excelMaxTables = 50
	excelMaxRows   = 200000 // per table
	excelMaxCols   = 200
	excelMaxCell   = 32767 // Excel's limit for the text of a cell
)

// excelCell: one cell as drawn; N marks a cell of a number column (money, percent, number).
type excelCell struct {
	T string `json:"t"`
	N bool   `json:"n,omitempty"`
}

// excelTable: one table of the page.
type excelTable struct {
	Name string        `json:"name"`
	Head []string      `json:"head"`
	Rows [][]excelCell `json:"rows"`
	Foot []excelCell   `json:"foot,omitempty"` // the line »Summe«
}

type excelRequest struct {
	Title  string       `json:"title"`
	Tables []excelTable `json:"tables"`
}

// excelValue: what a cell holds in the file – a number with its format, or text.
type excelValue struct {
	Text   string
	Number float64
	IsNum  bool
	Format string // number format; "" = general
}

var (
	reGermanNum = regexp.MustCompile(`^(-?)(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d+))?$`)
	reDate      = regexp.MustCompile(`^(\d{2})\.(\d{2})\.(\d{4})$`)
	reDateTime  = regexp.MustCompile(`^(\d{2})\.(\d{2})\.(\d{4}),? (\d{2}):(\d{2})$`)
	reMonth     = regexp.MustCompile(`^(\d{2})\.(\d{4})$`)
)

// excelParse turns the text of a cell into a value.
func excelParse(c excelCell) excelValue {
	t := strings.TrimSpace(strings.ReplaceAll(c.T, " ", " "))
	if t == "" || t == "–" {
		return excelValue{}
	}
	if c.N {
		suffix := ""
		body := t
		if s, ok := strings.CutSuffix(body, "€"); ok {
			suffix, body = "€", strings.TrimSpace(s)
		} else if s, ok := strings.CutSuffix(body, "%"); ok {
			suffix, body = "%", strings.TrimSpace(s)
		}
		body = strings.Replace(body, "−", "-", 1)
		if m := reGermanNum.FindStringSubmatch(body); m != nil {
			whole := strings.ReplaceAll(m[2], ".", "")
			lit := m[1] + whole
			if m[3] != "" {
				lit += "." + m[3]
			}
			n, err := strconv.ParseFloat(lit, 64)
			if err == nil {
				dec := len(m[3])
				frac := ""
				if dec > 0 {
					frac = "." + strings.Repeat("0", dec)
				}
				switch suffix {
				case "€":
					return excelValue{Number: n, IsNum: true, Format: `#,##0` + frac + ` "€"`}
				case "%":
					return excelValue{Number: n / 100, IsNum: true, Format: "0" + frac + "%"}
				}
				return excelValue{Number: n, IsNum: true, Format: "#,##0" + frac}
			}
		}
		return excelValue{Text: t}
	}
	if m := reDateTime.FindStringSubmatch(t); m != nil {
		if d, ok := excelDate(m[3], m[2], m[1], m[4], m[5]); ok {
			return excelValue{Number: d, IsNum: true, Format: "dd.mm.yyyy hh:mm"}
		}
	}
	if m := reDate.FindStringSubmatch(t); m != nil {
		if d, ok := excelDate(m[3], m[2], m[1], "0", "0"); ok {
			return excelValue{Number: d, IsNum: true, Format: "dd.mm.yyyy"}
		}
	}
	if m := reMonth.FindStringSubmatch(t); m != nil {
		if d, ok := excelDate(m[2], m[1], "01", "0", "0"); ok {
			return excelValue{Number: d, IsNum: true, Format: "mm.yyyy"}
		}
	}
	return excelValue{Text: t}
}

// excelDate: the serial number Excel keeps for a date (days since 30.12.1899, time as fraction).
func excelDate(y, m, d, hh, mm string) (float64, bool) {
	yi, _ := strconv.Atoi(y)
	mi, _ := strconv.Atoi(m)
	di, _ := strconv.Atoi(d)
	hi, _ := strconv.Atoi(hh)
	ni, _ := strconv.Atoi(mm)
	if mi < 1 || mi > 12 || di < 1 || di > 31 || hi > 23 || ni > 59 || yi < 1900 {
		return 0, false
	}
	t := time.Date(yi, time.Month(mi), di, hi, ni, 0, 0, time.UTC)
	if t.Day() != di || int(t.Month()) != mi {
		return 0, false // 31.02.
	}
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	return t.Sub(base).Hours() / 24, true
}

// excelSheetName: at most 31 characters, none of []:*?/\, unique in the workbook.
func excelSheetName(name string, i int, used map[string]bool) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) || r < 32 {
			return ' '
		}
		return r
	}, name)
	name = strings.Trim(strings.Join(strings.Fields(name), " "), "'")
	if name == "" {
		name = fmt.Sprintf("Tabelle %d", i+1)
	}
	cut := func(s string, n int) string {
		r := []rune(s)
		if len(r) > n {
			r = r[:n]
		}
		return strings.TrimSpace(string(r))
	}
	base := cut(name, 31)
	out := base
	for k := 2; used[strings.ToLower(out)]; k++ {
		suffix := fmt.Sprintf(" (%d)", k)
		out = cut(base, 31-len(suffix)) + suffix
	}
	used[strings.ToLower(out)] = true
	return out
}

// excelCol: A, B, …, Z, AA, …
func excelCol(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r != 0xFFFE && r != 0xFFFF && r != utf8.RuneError):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// writeXLSX writes the tables as a workbook: one sheet per table, the head bold and fixed, the
// line »Summe« bold.
func writeXLSX(w io.Writer, tables []excelTable) error {
	if len(tables) == 0 {
		return errors.New("Keine Tabelle.")
	}
	formats := []string{}      // custom number formats, ids from 164
	styles := map[string]int{} // format|bold → index in cellXfs
	xfs := []string{`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>`}
	style := func(format string, bold bool) int {
		key := format + "|" + strconv.FormatBool(bold)
		if s, ok := styles[key]; ok {
			return s
		}
		id := 0
		if format != "" {
			id = -1
			for i, f := range formats {
				if f == format {
					id = 164 + i
				}
			}
			if id < 0 {
				formats = append(formats, format)
				id = 163 + len(formats)
			}
		}
		font := 0
		if bold {
			font = 1
		}
		xf := fmt.Sprintf(`<xf numFmtId="%d" fontId="%d" fillId="0" borderId="0" xfId="0"`, id, font)
		if id != 0 {
			xf += ` applyNumberFormat="1"`
		}
		if bold {
			xf += ` applyFont="1"`
		}
		xfs = append(xfs, xf+"/>")
		styles[key] = len(xfs) - 1
		return styles[key]
	}
	style("", true)

	z := zip.NewWriter(w)
	put := func(name, body string) error {
		f, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, body)
		return err
	}
	used := map[string]bool{}
	var sheets, rels, types strings.Builder
	for i, t := range tables {
		name := excelSheetName(t.Name, i, used)
		var s strings.Builder
		s.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		cols := len(t.Head)
		for _, r := range t.Rows {
			cols = max(cols, len(r))
		}
		cols = min(cols, excelMaxCols)
		if len(t.Head) > 0 {
			s.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
		}
		// Widths from the longest text of a column (Excel does not fit them by itself).
		if cols > 0 {
			s.WriteString("<cols>")
			for c := 0; c < cols; c++ {
				width := 8
				measure := func(text string) { width = max(width, min(60, utf8.RuneCountInString(text)+2)) }
				if c < len(t.Head) {
					measure(t.Head[c])
				}
				for ri, r := range t.Rows {
					if ri > 500 {
						break
					}
					if c < len(r) {
						measure(r[c].T)
					}
				}
				fmt.Fprintf(&s, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, c+1, c+1, width)
			}
			s.WriteString("</cols>")
		}
		s.WriteString("<sheetData>")
		row := 0
		line := func(cells []excelCell, head, bold bool) {
			row++
			fmt.Fprintf(&s, `<row r="%d">`, row)
			for c, cell := range cells {
				if c >= excelMaxCols {
					break
				}
				ref := excelCol(c) + strconv.Itoa(row)
				v := excelValue{Text: strings.TrimSpace(cell.T)}
				if !head {
					v = excelParse(cell)
				}
				if v.IsNum {
					fmt.Fprintf(&s, `<c r="%s" s="%d"><v>%s</v></c>`, ref, style(v.Format, bold), strconv.FormatFloat(v.Number, 'f', -1, 64))
					continue
				}
				if v.Text == "" {
					continue
				}
				text := v.Text
				if len(text) > excelMaxCell {
					text = text[:excelMaxCell]
					for !utf8.ValidString(text) {
						text = text[:len(text)-1]
					}
				}
				st := ""
				if bold {
					st = fmt.Sprintf(` s="%d"`, style("", true))
				}
				fmt.Fprintf(&s, `<c r="%s" t="inlineStr"%s><is><t xml:space="preserve">%s</t></is></c>`, ref, st, xmlText(text))
			}
			s.WriteString("</row>")
		}
		if len(t.Head) > 0 {
			head := make([]excelCell, len(t.Head))
			for c, h := range t.Head {
				head[c] = excelCell{T: h}
			}
			line(head, true, true)
		}
		for ri, r := range t.Rows {
			if ri >= excelMaxRows {
				break
			}
			line(r, false, false)
		}
		if len(t.Foot) > 0 {
			line(t.Foot, false, true)
		}
		s.WriteString("</sheetData></worksheet>")
		if err := put(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), s.String()); err != nil {
			return err
		}
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlText(name), i+1, i+1)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i+1)
	}
	n := len(tables)
	var fmts strings.Builder
	if len(formats) > 0 {
		fmt.Fprintf(&fmts, `<numFmts count="%d">`, len(formats))
		for i, f := range formats {
			fmt.Fprintf(&fmts, `<numFmt numFmtId="%d" formatCode="%s"/>`, 164+i, xmlText(f))
		}
		fmts.WriteString("</numFmts>")
	}
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
			types.String() + `</Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`</Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets>` + sheets.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() +
			fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, n+1) +
			`</Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + fmts.String() +
			`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
			`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
			`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
			`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
			fmt.Sprintf(`<cellXfs count="%d">`, len(xfs)) + strings.Join(xfs, "") + `</cellXfs>` +
			`<cellStyles count="1"><cellStyle name="Standard" xfId="0" builtinId="0"/></cellStyles>` +
			`</styleSheet>`},
	}
	for _, p := range parts {
		if err := put(p.name, p.body); err != nil {
			return err
		}
	}
	return z.Close()
}

// boardExports: the files written here, by a number the window gets – »Öffnen« opens only these.
var boardExports = struct {
	sync.Mutex
	next  int
	files map[string]string
}{files: map[string]string{}}

// boardExcel: board/excel – the tables into a file in Downloads.
func (a *appServer) boardExcel(w http.ResponseWriter, r *http.Request) {
	var req excelRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, excelMaxBody)).Decode(&req); err != nil {
		fail(w, 400, "Die Tabelle ist zu groß.")
		return
	}
	tables := []excelTable{}
	for _, t := range req.Tables {
		if len(t.Head) > 0 || len(t.Rows) > 0 {
			tables = append(tables, t)
		}
	}
	if len(tables) == 0 {
		fail(w, 400, "Keine Tabelle.")
		return
	}
	if len(tables) > excelMaxTables {
		tables = tables[:excelMaxTables]
	}
	path, err := a.base.saveExcel(req.Title, tables)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	boardExports.Lock()
	boardExports.next++
	id := strconv.Itoa(boardExports.next)
	boardExports.files[id] = path
	boardExports.Unlock()
	answer(w, 200, map[string]string{"id": id, "name": filepath.Base(path)})
}

// saveExcel writes the workbook into Downloads: »<Titel> <Datum>.xlsx«, a number added when the name is taken.
func (e *env) saveExcel(title string, tables []excelTable) (string, error) {
	dir := filepath.Join(e.home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("Der Ordner Downloads ist nicht erreichbar.")
	}
	return saveExcelIn(dir, title, tables)
}

// saveExcelIn writes the workbook into dir as »<Titel> <Datum>.xlsx« (a number added when the name is taken).
func saveExcelIn(dir, title string, tables []excelTable) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "KI-Applikation"
	}
	stem := strings.ReplaceAll(fileName(truncate(title, 80)), "_", " ") + " " + time.Now().Format("2006-01-02")
	target := filepath.Join(dir, stem+".xlsx")
	for i := 2; exists(target); i++ {
		target = filepath.Join(dir, fmt.Sprintf("%s (%d).xlsx", stem, i))
	}
	tmp, err := os.CreateTemp(dir, ".brain-*.xlsx")
	if err != nil {
		return "", errors.New("Die Datei konnte nicht gespeichert werden.")
	}
	err = writeXLSX(tmp, tables)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", errors.New("Die Datei konnte nicht gespeichert werden.")
	}
	return target, nil
}

// boardExcelOpen: board/excel-open – a file written here, in the program the system has for it.
func (a *appServer) boardExcelOpen(w http.ResponseWriter, id string) {
	boardExports.Lock()
	path := boardExports.files[id]
	boardExports.Unlock()
	if path == "" || !exists(path) {
		fail(w, 404, "Die Datei ist nicht mehr da.")
		return
	}
	if err := a.base.openURL(fileURI(path)); err != nil {
		a.base.revealFile(path)
	}
	answer(w, 200, map[string]bool{"ok": true})
}
