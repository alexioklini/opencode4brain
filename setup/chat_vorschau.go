package main

// Previews of the files a chat made, below the answer that names them (operator, 2026-12-23). The
// chat view asks with the paths its answer links to; only what the plugin noted as a result of this
// very chat (src/chatdateien.js) is shown, and on a click on a citation (operator, 2026-12-28) a
// source the check of answers noted as read – never another place. Everything is made on this device; nothing goes to the model.
//
//	POST /__brain/dateien {session, paths}      → [{path, name, art, groesse}] of those that qualify
//	GET  /__brain/datei?session&path            → the file itself (pictures, sound, video)
//	GET  /__brain/dateiinhalt?…&quelle=1&zitat&suche=1 → the same of a file the chat read (belSource):
//	     with the words an answer quotes, on a PDF page marked (suche: the page they are on)
//	GET  /__brain/dateiinhalt?session&path&seite → what the preview shows of the others: a PDF page
//	     as PNG, a table's first rows per sheet, the text of a document or of slides
//
// CSV, Markdown and text are read here; PDF, Excel, Word and PowerPoint by the shared Python
// environment of the plugin (pypdfium2, openpyxl, markitdown) – without it: »nicht möglich«.

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// previewKinds: how a file is shown, by its ending; the type a browser gets for the file itself.
var previewKinds = map[string][2]string{
	".png": {"bild", "image/png"}, ".jpg": {"bild", "image/jpeg"}, ".jpeg": {"bild", "image/jpeg"}, ".gif": {"bild", "image/gif"},
	".webp": {"bild", "image/webp"}, ".svg": {"bild", "image/svg+xml"},
	".mp3": {"ton", "audio/mpeg"}, ".wav": {"ton", "audio/wav"}, ".m4a": {"ton", "audio/mp4"}, ".ogg": {"ton", "audio/ogg"},
	".mp4": {"video", "video/mp4"}, ".webm": {"video", "video/webm"}, ".mov": {"video", "video/quicktime"},
	".pdf": {"pdf", ""}, ".xlsx": {"tabelle", ""}, ".xlsm": {"tabelle", ""}, ".csv": {"tabelle", ""}, ".tsv": {"tabelle", ""},
	".html": {"seite", "text/html; charset=utf-8"}, ".htm": {"seite", "text/html; charset=utf-8"},
	".docx": {"text", ""}, ".pptx": {"text", ""}, ".md": {"text", ""}, ".txt": {"text", ""},
}

const (
	previewFiles   = 40       // paths asked about at once
	previewText    = 64 << 10 // bytes read of a text file
	previewDoc     = 40 << 20 // a larger document is not opened for a preview
	previewPicture = 25 << 20 // a larger picture is not sent
	previewTimeout = 25 * time.Second
	previewRows    = 60
	previewCols    = 20
	previewSearch  = 2 << 20 // bytes read of a text a quote is looked for in
	previewQuote   = 2000    // bytes of a quote
)

type previewFile struct {
	Path string `json:"path"` // as asked, so the view finds its link again
	Name string `json:"name"`
	Kind string `json:"art"`
	Size int64  `json:"groesse"`
}

// previewPath: the file `path` when it is a result of the chat `session` and still there.
func (e *env) previewPath(session, path string) (string, os.FileInfo, bool) {
	if !chatIDSafe.MatchString(session) || path == "" || !filepath.IsAbs(filepath.FromSlash(path)) {
		return "", nil, false
	}
	key := func(p string) string {
		p = filepath.Clean(filepath.FromSlash(p))
		if runtime.GOOS != "linux" {
			p = strings.ToLower(p)
		}
		return p
	}
	want := key(path)
	for _, r := range e.readChatFiles(session).Results {
		if key(r.Path) != want {
			continue
		}
		file := filepath.Clean(filepath.FromSlash(r.Path))
		// a link in its place would lead somewhere else: only the file itself
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			return "", nil, false
		}
		return file, info, true
	}
	return "", nil, false
}

func (p *chatProxy) previewList(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "unbekannt", 405)
		return
	}
	var req struct {
		Session string   `json:"session"`
		Paths   []string `json:"paths"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		http.Error(w, "unbekannt", 400)
		return
	}
	out := []previewFile{}
	for i, path := range req.Paths {
		if i == previewFiles {
			break
		}
		kind, ok := previewKinds[strings.ToLower(filepath.Ext(path))]
		if !ok {
			continue
		}
		file, info, ok := p.a.base.previewPath(req.Session, path)
		if !ok || info.Size() == 0 {
			continue
		}
		out = append(out, previewFile{Path: path, Name: filepath.Base(file), Kind: kind[0], Size: info.Size()})
	}
	previewJSON(w, 200, out)
}

func previewJSON(w http.ResponseWriter, code int, v any) {
	data, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(data)
}

// previewRaw: a picture, sound or video as it is.
func (p *chatProxy) previewRaw(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	file, info, ok := p.a.base.previewPath(q.Get("session"), q.Get("path"))
	kind := previewKinds[strings.ToLower(filepath.Ext(file))]
	if !ok || kind[1] == "" || (kind[0] == "bild" && info.Size() > previewPicture) {
		http.Error(w, "unbekannt", 404)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.Error(w, "unbekannt", 404)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", kind[1])
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-cache")
	// an SVG may hold scripts and addresses: opened on its own it runs and loads nothing
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; media-src 'self'; sandbox")
	if kind[0] == "seite" {
		// A page the chat made (sliders, charts) may calculate, in an origin of its own and without any
		// address: it reaches neither Brain Agent nor the network. The chat view's own policy keeps its
		// frame from going elsewhere.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors http://127.0.0.1:*; sandbox allow-scripts")
	}
	if scheme := q.Get("hell"); kind[0] == "seite" && (scheme == "0" || scheme == "1") && info.Size() <= previewPage {
		// light or dark as Brain Agent, not as the system: Safari's engine does not hand the window's
		// choice on to a frame (mac-test, Beta 295)
		if data, err := io.ReadAll(io.LimitReader(f, previewPage)); err == nil {
			http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(schemeFixed(data, scheme == "0")))
			return
		}
		_, _ = f.Seek(0, io.SeekStart)
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

const previewPage = 20 << 20

var schemeQuery = regexp.MustCompile(`(?i)\(\s*prefers-color-scheme\s*:\s*(light|dark)\s*\)`)

// schemeFixed answers a page's question for light or dark, in its styles and its scripts.
func schemeFixed(page []byte, dark bool) []byte {
	return schemeQuery.ReplaceAllFunc(page, func(q []byte) []byte {
		if bytes.Contains(bytes.ToLower(q), []byte("dark")) == dark {
			return []byte("(min-width:0px)")
		}
		return []byte("(max-width:0px)")
	})
}

// previewContent: what the preview shows of a document.
type previewContent struct {
	Kind   string         `json:"art"`
	Pages  int            `json:"seiten,omitempty"`
	PNG    string         `json:"png,omitempty"` // base64
	Sheets []previewSheet `json:"blaetter,omitempty"`
	Unset  bool           `json:"ohneWerte,omitempty"` // formulas nobody calculated yet, shown as ƒ
	Text   string         `json:"text,omitempty"`      // Markdown, or plain text (Plain)
	Plain  bool           `json:"einfach,omitempty"`
	More   bool           `json:"mehr,omitempty"` // the file goes on
	Error  string         `json:"fehler,omitempty"`
	Page   int            `json:"seite,omitempty"`    // the page shown, when it was looked for
	Found  bool           `json:"gefunden,omitempty"` // the quote is marked in the picture
}

type previewSheet struct {
	Name string     `json:"name"`
	Rows [][]string `json:"zeilen"`
	More bool       `json:"mehr,omitempty"`
}

// previewCache: made previews by file, its time and size and the page; the oldest go first.
type previewCache struct {
	mu    sync.Mutex
	seen  map[string]previewContent
	order []string
}

var (
	previews     = &previewCache{seen: map[string]previewContent{}}
	previewSlots = make(chan struct{}, 2) // so many documents are opened at once
)

func (c *previewCache) get(key string) (previewContent, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.seen[key]
	return v, ok
}

func (c *previewCache) put(key string, v previewContent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seen[key]; !ok {
		c.order = append(c.order, key)
	}
	c.seen[key] = v
	for len(c.order) > 40 {
		delete(c.seen, c.order[0])
		c.order = c.order[1:]
	}
}

func (p *chatProxy) previewContent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source, quote := q.Get("quelle") == "1", ""
	find := p.a.base.previewPath
	if source {
		find = p.a.base.belSource
		if quote = q.Get("zitat"); len(quote) > previewQuote {
			quote = strings.ToValidUTF8(quote[:previewQuote], "")
		}
	}
	file, info, ok := find(q.Get("session"), q.Get("path"))
	ext := strings.ToLower(filepath.Ext(file))
	kind := previewKinds[ext]
	if !ok || kind[0] == "" || kind[1] != "" {
		http.Error(w, "unbekannt", 404)
		return
	}
	page, _ := strconv.Atoi(q.Get("seite"))
	if page < 1 {
		page = 1
	}
	key := strings.Join([]string{file, info.ModTime().UTC().Format(time.RFC3339Nano), strconv.FormatInt(info.Size(), 10), strconv.Itoa(page), q.Get("suche"), quote}, "|")
	if v, ok := previews.get(key); ok {
		previewJSON(w, 200, v)
		return
	}
	var v previewContent
	var err error
	switch ext {
	case ".csv", ".tsv", ".md", ".txt":
		v, err = previewPlain(file, ext, quote)
	default:
		if info.Size() > previewDoc {
			err = errors.New("too large")
			break
		}
		select {
		case previewSlots <- struct{}{}:
			defer func() { <-previewSlots }()
		case <-r.Context().Done():
			return
		}
		v, err = p.a.base.previewDocument(r.Context(), file, ext, page, quote, q.Get("suche") == "1")
	}
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		previewJSON(w, 200, previewContent{Kind: kind[0], Error: "Keine Vorschau möglich."})
		return
	}
	v.Kind = kind[0]
	previews.put(key, v)
	previewJSON(w, 200, v)
}

// previewPlain: CSV, Markdown and text, read here.
func previewPlain(file, ext, quote string) (previewContent, error) {
	f, err := os.Open(file)
	if err != nil {
		return previewContent{}, err
	}
	defer f.Close()
	limit := previewText
	if quote != "" { // the place may be far down: read on, the part around it is shown
		limit = previewSearch
	}
	buf := make([]byte, limit+1)
	n, _ := readFull(f, buf)
	more := n > limit
	data := buf[:min(n, limit)]
	if more { // whole lines only
		if i := bytes.LastIndexByte(data, '\n'); i > 0 {
			data = data[:i]
		}
	}
	text := previewDecode(data)
	if ext == ".md" || ext == ".txt" {
		if quote != "" {
			part, cut := previewAround(text, quote, 20000)
			return previewContent{Text: part, Plain: ext == ".txt", More: more || cut}, nil
		}
		return previewContent{Text: text, Plain: ext == ".txt", More: more}, nil
	}
	first, _, _ := strings.Cut(text, "\n")
	comma := ','
	if ext == ".tsv" {
		comma = '\t'
	} else if strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	} else if strings.Count(first, "\t") > strings.Count(first, ",") {
		comma = '\t'
	}
	rd := csv.NewReader(strings.NewReader(text))
	rd.Comma, rd.LazyQuotes, rd.FieldsPerRecord = comma, true, -1
	sheet := previewSheet{Rows: [][]string{}, More: more}
	for {
		row, err := rd.Read()
		if err != nil {
			break
		}
		if len(sheet.Rows) == previewRows {
			sheet.More = true
			break
		}
		if len(row) > previewCols {
			row = row[:previewCols]
		}
		sheet.Rows = append(sheet.Rows, append([]string{}, row...))
	}
	return previewContent{Sheets: []previewSheet{sheet}}, nil
}

func readFull(f *os.File, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := f.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// previewDecode: UTF-8 (with or without its mark), else Windows-1252 as Excel writes it.
func previewDecode(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if utf8.Valid(data) {
		return strings.ReplaceAll(string(data), "\r\n", "\n")
	}
	high := []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")
	var b strings.Builder
	for _, c := range data {
		if c >= 0x80 && c < 0xa0 {
			b.WriteRune(high[c-0x80])
		} else {
			b.WriteRune(rune(c))
		}
	}
	return strings.ReplaceAll(b.String(), "\r\n", "\n")
}

// previewScript: a PDF page, a workbook's first rows, a document's text → one JSON object.
const previewScript = `
import base64, io, json, sys, warnings
warnings.filterwarnings("ignore")
ext, name, page, rows, cols, quote, search = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4]), int(sys.argv[5]), sys.argv[6], sys.argv[7] == "1"
out = {}
if ext == ".pdf":
    import pypdfium2
    doc = pypdfium2.PdfDocument(name)
    page = min(page, len(doc))
    import re, unicodedata
    def letters(t): return [x for x in unicodedata.normalize("NFKC", t).lower() if x.isalnum()]
    parts = [k for k in ("".join(letters(x)) for x in re.split(r"\[?(?:\u2026|\.{3})\]?", quote)) if len(k) > 2]
    def places(n):   # the characters of the quote on page n
        tp = doc[n - 1].get_textpage()
        text, flat, at = tp.get_text_range(), [], []
        for i, c in enumerate(text):
            for x in letters(c): flat.append(x); at.append(i)
        flat, start, got = "".join(flat), 0, []
        for k in parts:
            i = flat.find(k, start)
            if i < 0: return tp, []
            start = i + len(k)
            got += range(at[i], at[start - 1] + 1)
        return tp, got
    tp, marked = None, []
    if parts:
        for n in [page] + ([x for x in range(1, len(doc) + 1) if x != page][:400] if search else []):
            tp, marked = places(n)
            if marked: page = n; break
    p = doc[page - 1]
    w, h = p.get_size()
    scale = min(1400 / max(w, 1), 2000 / max(h, 1), 3)
    b = io.BytesIO()
    picture = p.render(scale=scale).to_pil().convert("RGB")
    if marked and not p.get_rotation():
        from PIL import Image, ImageChops, ImageDraw
        layer = Image.new("RGB", picture.size, "white"); draw = ImageDraw.Draw(layer)
        left, bottom = p.get_cropbox()[:2]
        lines = []
        for i in marked:
            if i >= tp.count_chars(): break
            a, lo, z, hi = tp.get_charbox(i, loose=True)
            if z <= a: continue
            if lines and abs(lines[-1][1] - lo) < 3 and a >= lines[-1][0] - 1: l = lines[-1]; l[2] = max(l[2], z); l[3] = max(l[3], hi)
            else: lines.append([a, lo, z, hi])
        for a, lo, z, hi in lines:
            draw.rectangle([(a - left) * scale - 2, h * scale - (hi - bottom) * scale - 1, (z - left) * scale + 2, h * scale - (lo - bottom) * scale + 1], fill=(255, 226, 110))
        picture = ImageChops.multiply(picture, layer)
    picture.save(b, "PNG")
    out = {"seiten": len(doc), "seite": page, "gefunden": bool(marked), "png": base64.b64encode(b.getvalue()).decode()}
elif ext in (".xlsx", ".xlsm"):
    import datetime, openpyxl
    book = openpyxl.load_workbook(name, read_only=True, data_only=True)
    plain = openpyxl.load_workbook(name, read_only=True)
    missing = [False]
    def show(c):
        v, f = c.value, getattr(c, "number_format", "") or ""
        if v is None: return ""
        if isinstance(v, bool): return "ja" if v else "nein"
        if isinstance(v, datetime.datetime): return v.strftime("%d.%m.%Y") if (v.hour, v.minute) == (0, 0) else v.strftime("%d.%m.%Y %H:%M")
        if isinstance(v, datetime.date): return v.strftime("%d.%m.%Y")
        if isinstance(v, (int, float)):
            pct = "%" in f
            v = v * 100 if pct else v
            digits = len(f.split(".")[1].split(";")[0].rstrip("%\"€ _)-").replace("#", "0")) if "." in f else None
            digits = min(digits, 6) if digits is not None and set(f.split(".")[1][:digits]) <= set("0#") else (0 if float(v).is_integer() else 2)
            group = "#,##" in f
            t = (f"{v:,.{digits}f}" if group else f"{v:.{digits}f}").replace(",", " ").replace(".", ",").replace(" ", ".")
            return t + (" %" if pct else " €" if "€" in f else "")
        return str(v)[:300]
    sheets = []
    for ws in book.worksheets[:8]:
        if ws.sheet_state != "visible": continue
        got, more = [], False
        # a file written by a program holds formulas without their values (or with 0 for each):
        # no figures then, but »ƒ« – Excel calculates them when it opens the file
        both = []
        for i, (row, raw) in enumerate(zip(ws.iter_rows(max_col=cols), plain[ws.title].iter_rows(max_col=cols))):
            if i >= rows: more = True; break
            both.append([(c, isinstance(f.value, str) and f.value.startswith("=")) for c, f in zip(row, raw)])
        values = [c.value for r in both for c, f in r if f]
        unset = len(values) > 2 and all(v in (None, 0) for v in values)
        for r in both:
            got.append(["ƒ" if f and (unset or c.value is None) else show(c) for c, f in r])
        missing[0] = missing[0] or any("ƒ" in r for r in got)
        while got and not any(got[-1]): got.pop()
        wide = max((max((i + 1 for i, x in enumerate(r) if x), default=0) for r in got), default=0)
        sheets.append({"name": ws.title, "zeilen": [r[:wide] for r in got], "mehr": more})
    out = {"blaetter": sheets, "ohneWerte": missing[0]}
else:
    import re
    from markitdown import MarkItDown
    t = MarkItDown().convert(name).text_content
    t = re.sub(r"!\[[^\]]*\]\([^)]*\)", "", t)
    t = re.sub(r"<!--\s*Slide number:\s*(\d+)\s*-->", r"**Folie \1**\n", t)
    out = {"text": t[:2000000]} if quote else {"text": t[:20000], "mehr": len(t) > 20000}
sys.stdout.write(json.dumps(out))
`

func (e *env) previewDocument(ctx context.Context, file, ext string, page int, quote string, search bool) (previewContent, error) {
	var v previewContent
	python := filepath.Join(e.pythonEnvDir(), "venv", "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(e.pythonEnvDir(), "venv", "Scripts", "python.exe")
	}
	if !exists(python) {
		return v, errors.New("no python")
	}
	ctx, stop := context.WithTimeout(ctx, previewTimeout)
	defer stop()
	cmd := exec.CommandContext(ctx, python, "-I", "-c", previewScript, ext, file, strconv.Itoa(page), strconv.Itoa(previewRows), strconv.Itoa(previewCols), quote, map[bool]string{true: "1", false: "0"}[search])
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
	hideWindow(cmd)
	data, err := cmd.Output()
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(data, &v); err == nil && quote != "" && v.Text != "" {
		v.Text, v.More = previewAround(v.Text, quote, 20000)
	}
	return v, err
}

// previewAround: the part of a long text the quote stands in, whole lines, at most about `size` bytes;
// without the quote its beginning. more: something was left out.
func previewAround(text, quote string, size int) (string, bool) {
	if len(text) <= size {
		return text, false
	}
	letters := func(s string) (string, []int) {
		var b strings.Builder
		var at []int
		for i, r := range s {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				n := b.Len()
				b.WriteRune(unicode.ToLower(r))
				for ; n < b.Len(); n++ {
					at = append(at, i)
				}
			}
		}
		return b.String(), at
	}
	first := strings.FieldsFunc(strings.ReplaceAll(quote, "...", "…"), func(r rune) bool { return r == '…' })
	from := 0
	if len(first) > 0 {
		flat, at := letters(text)
		if key, _ := letters(first[0]); len(key) > 2 {
			if i := strings.Index(flat, key); i >= 0 {
				from = max(0, at[i]-size/3)
			}
		}
	}
	if from > 0 {
		if i := strings.IndexByte(text[from:], '\n'); i >= 0 && i < size/4 {
			from += i + 1
		}
	}
	part := text[from:]
	if len(part) > size {
		part = part[:size]
		if i := strings.LastIndexByte(part, '\n'); i > size/2 {
			part = part[:i]
		}
	}
	return strings.ToValidUTF8(part, ""), true
}

// previewRoute serves the preview's addresses; false: not one of them.
func (p *chatProxy) previewRoute(w http.ResponseWriter, r *http.Request, u *url.URL) bool {
	switch u.Path {
	case "/__brain/dateien":
		p.previewList(w, r)
	case "/__brain/datei":
		p.previewRaw(w, r)
	case "/__brain/dateiinhalt":
		p.previewContent(w, r)
	default:
		return false
	}
	return true
}
