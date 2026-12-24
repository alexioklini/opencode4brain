package main

// Files for Brain Agent. The connector only fetches a document's files from OnBase's storage; Brain Agent
// reads them like any other document (text, check for personal data, preview). So that the bytes do not
// pass through the model, onbase_document_file keeps them in memory for a moment and names a token for
// each; Brain Agent's plugin takes them from GET /brain/datei and puts paths in the tokens' place.

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
)

const (
	dateiPath    = "/brain/datei"
	dateiHeader  = "X-Brain-Datei"
	dateiAge     = 120 * time.Second
	dateiMemory  = 200 << 20 // all files waiting
	dateiPages   = 100       // files of one document
	dateiWrong   = 30        // wrong tokens per minute and address
	dateiReading = 2         // documents read from the storage at once
	brainLine    = "BRAIN-DATEI "
	brainOnly    = "Only Brain Agent can fetch the file."
)

// ---- what a file is ------------------------------------------------------------------------------

// fileKinds: the endings Brain Agent knows, with their type.
var fileKinds = map[string]string{
	"pdf": "application/pdf", "tif": "image/tiff", "jpg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"doc":  "application/msword", "xls": "application/vnd.ms-excel", "ppt": "application/vnd.ms-powerpoint", "msg": "application/vnd.ms-outlook",
	"rtf": "application/rtf", "txt": "text/plain", "xml": "application/xml", "html": "text/html", "csv": "text/csv", "json": "application/json",
	"eml": "message/rfc822", "zip": "application/zip",
}

var plainExt = regexp.MustCompile(`^[a-z0-9]{1,8}$`)

func utf16le(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

// sniff: a file's ending from its content; ext is what OnBase says and decides only what the content leaves
// open. "" when the content is nothing known (packed, encrypted or a format of its own).
func sniff(data []byte, ext string) string {
	starts := func(s string) bool { return bytes.HasPrefix(data, []byte(s)) }
	switch {
	case bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")):
		return "pdf"
	case starts("II*\x00"), starts("MM\x00*"), starts("II+\x00"), starts("MM\x00+"):
		return "tif"
	case starts("\xff\xd8\xff"):
		return "jpg"
	case starts("\x89PNG\r\n\x1a\n"):
		return "png"
	case starts("GIF87a"), starts("GIF89a"):
		return "gif"
	case starts(`{\rtf`):
		return "rtf"
	case starts("PK\x03\x04"):
		if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			for _, f := range z.File {
				switch strings.SplitN(f.Name, "/", 2)[0] {
				case "word":
					return "docx"
				case "xl":
					return "xlsx"
				case "ppt":
					return "pptx"
				}
			}
		}
		return "zip"
	case starts("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"): // old Office: the names of its streams tell which
		has := func(s string) bool { return bytes.Contains(data, utf16le(s)) }
		if has("__properties_version1.0") {
			return "msg"
		}
		found := ""
		for _, k := range []struct{ ext, stream string }{{"doc", "WordDocument"}, {"xls", "Workbook"}, {"xls", "Book"}, {"ppt", "PowerPoint Document"}} {
			if has(k.stream) && (found == "" || k.ext == ext) { // one can lie within another
				found = k.ext
			}
		}
		return found
	}
	text := decode(data[:min(len(data), 64<<10)])
	if len(data) == 0 || !looksLikeText(text) {
		return ""
	}
	low := strings.ToLower(strings.TrimSpace(text[:min(len(text), 4096)]))
	switch {
	case strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html") || strings.HasPrefix(low, "<") && strings.Contains(low, "<html"):
		return "html"
	case strings.HasPrefix(low, "<?xml") || strings.HasPrefix(low, "<") && (ext == "xml" || ext == "" || !plainExt.MatchString(ext)):
		return "xml"
	case ext == "htm" || ext == "html":
		return "html"
	case ext == "csv" || ext == "json" || ext == "eml" || ext == "xml":
		return ext
	}
	return "txt"
}

var badInName = regexp.MustCompile(`[\\/:*?"<>|]+`)
var windowsNames = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)

// oneLine: a title without control and direction characters.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return ' '
		}
		if unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)), " ")
}

// fileName: a name for the file from the document's title; page 0 when it is the only one.
func fileName(title string, itemnum int64, ext string, page int) string {
	name := strings.Join(strings.Fields(badInName.ReplaceAllString(oneLine(title), " ")), " ")
	if e := path.Ext(name); strings.EqualFold(e, "."+ext) {
		name = strings.TrimSuffix(name, e)
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	name = strings.Trim(name, ". ")
	if name == "" || windowsNames.MatchString(name) {
		name = strings.TrimSpace(fmt.Sprintf("Dokument %d %s", itemnum, name))
	}
	if page > 0 {
		name += fmt.Sprintf(" - Seite %03d", page)
	}
	return name + "." + ext
}

// ---- files waiting to be fetched ------------------------------------------------------------------

type heldFile struct {
	who  caller
	at   time.Time
	typ  string
	data []byte
}

// deposit: files in memory, each under the hash of its token. They go when they are fetched, after
// two minutes, or when newer ones need the room, oldest first.
type deposit struct {
	now    func() time.Time
	max    int
	mu     sync.Mutex
	files  map[[32]byte]*heldFile
	order  [][32]byte // oldest first
	size   int
	minute int64
	wrong  map[string]int // address: wrong tokens in this minute
	slots  chan struct{}
}

func newDeposit() *deposit {
	return &deposit{now: time.Now, max: dateiMemory, files: map[[32]byte]*heldFile{}, wrong: map[string]int{}, slots: make(chan struct{}, dateiReading)}
}

func (d *deposit) drop(k [32]byte) {
	if f := d.files[k]; f != nil {
		d.size -= len(f.data)
		delete(d.files, k)
	}
	if i := slices.Index(d.order, k); i >= 0 {
		d.order = slices.Delete(d.order, i, i+1)
	}
}

func (d *deposit) clean() {
	for len(d.order) > 0 && d.now().Sub(d.files[d.order[0]].at) >= dateiAge {
		d.drop(d.order[0])
	}
}

func (d *deposit) put(who caller, typ string, data []byte) string {
	b := make([]byte, 32)
	rand.Read(b)
	token := hex.EncodeToString(b)
	k := sha256.Sum256([]byte(token))
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clean()
	for len(d.order) > 0 && d.size+len(data) > d.max {
		d.drop(d.order[0])
	}
	d.files[k] = &heldFile{who, d.now(), typ, data}
	d.order = append(d.order, k)
	d.size += len(data)
	time.AfterFunc(dateiAge+time.Second, func() { // so memory is free again without another call
		d.mu.Lock()
		defer d.mu.Unlock()
		d.clean()
	})
	return token
}

// take hands a file out, once. from is the address that asks, who what it says about itself: without
// anything the token is enough, but somebody else's login or key does not get the file.
func (d *deposit) take(token, from string, who caller, known bool) (f *heldFile, tooMany bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m := d.now().Unix() / 60; m != d.minute {
		d.minute, d.wrong = m, map[string]int{}
	}
	if d.wrong[from] >= dateiWrong {
		return nil, true
	}
	d.clean()
	k := sha256.Sum256([]byte(token))
	f = d.files[k]
	if f == nil || !known || (who.person != 0 && who.person != f.who.person) || (who.user != "" && !strings.EqualFold(who.user, f.who.user)) {
		d.wrong[from]++
		return nil, false
	}
	d.drop(k)
	return f, false
}

// datei answers GET /brain/datei. The log gets neither the token nor the file's name.
func (s *service) datei(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method != "GET" { // HEAD too: it would use the token up for nothing
		h.Set("Allow", "GET")
		send(w, 405, obj{"error": "GET only"})
		return
	}
	who, known := caller{user: header(r, "X-OnBase-User")}, true
	if s.id != nil && r.Header.Get("Authorization") != "" {
		c, status := s.identify(r)
		if status == 503 {
			h.Set("Retry-After", "10")
			send(w, 503, obj{"error": "the user management does not answer; the key could not be checked"})
			return
		}
		who.person, known = c.person, status == 0
	}
	from, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		from = r.RemoteAddr
	}
	f, tooMany := s.files.take(strings.TrimSpace(r.Header.Get(dateiHeader)), from, who, known)
	switch {
	case tooMany:
		h.Set("Retry-After", "60")
		send(w, 429, obj{"error": "too many requests"})
		s.log.Printf("GET %s -> 429", dateiPath)
	case f == nil:
		send(w, 404, obj{"error": "not found"})
		s.log.Printf("GET %s -> 404", dateiPath)
	default:
		h.Set("Content-Type", f.typ)
		h.Set("Content-Length", strconv.Itoa(len(f.data)))
		h.Set("Content-Disposition", "attachment")
		w.Write(f.data)
		s.log.Printf("GET %s -> 200 %d Bytes %s", dateiPath, len(f.data), f.who.label())
	}
}

// ---- the tool -------------------------------------------------------------------------------------

type brainFile struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	Type  string `json:"typ"`
	Bytes int    `json:"bytes"`
	Page  int    `json:"seite"`
}

type brainAnswer struct {
	V        int         `json:"v"`
	Document int64       `json:"dokument"`
	Title    string      `json:"titel"`
	Files    []brainFile `json:"dateien"`
}

// documentFile reads a document's files and keeps them for Brain Agent.
func documentFile(s *source, itemnum, rev int64) (string, error) {
	if !s.c.OnBase.InhalteLesen {
		return "", errNoContent
	}
	doc, row, err := s.document(itemnum) // with the caller's rights
	if err != nil {
		return "", err
	}
	list, err := s.storedFiles(itemnum, rev, "")
	if err != nil {
		return "", err
	}
	all := len(list)
	list = list[:min(all, dateiPages)]
	select {
	case s.deposit.slots <- struct{}{}:
		defer func() { <-s.deposit.slots }()
	case <-s.ctx.Done():
		return "", s.ctx.Err()
	}
	type read struct {
		ext  string
		data []byte
	}
	var got []read
	size, room := 0, s.deposit.max/2 // one document never pushes out its own first pages
	for _, f := range list {
		if s.ctx.Err() != nil {
			return "", s.ctx.Err()
		}
		data, ext, err := f.whole(min(s.c.OnBase.DateiMax, room))
		if err != nil {
			return "", err
		}
		if size += len(data); size > room {
			if len(got) == 0 {
				return "", f.errLarge(room)
			}
			break
		}
		got = append(got, read{ext, data})
	}
	title := oneLine(str(doc.get(row, "title")))
	dummy, named := list[0].dummy != nil, title
	if dummy {
		named = dummyName + title
	}
	ans := brainAnswer{V: 1, Document: itemnum, Title: title}
	for i, g := range got {
		page := 0
		if len(got) > 1 {
			page = i + 1
		}
		typ := fileKinds[g.ext]
		if typ == "" {
			typ = "application/octet-stream"
		}
		ans.Files = append(ans.Files, brainFile{s.deposit.put(s.who, typ, g.data), fileName(named, itemnum, g.ext, page), typ, len(g.data), i + 1})
	}
	files := fmt.Sprintf("%d files, one per page", len(got))
	if len(got) == 1 {
		files = "1 file"
	}
	if rev != latest {
		files = fmt.Sprintf("revision %d, %s", rev, files)
	}
	head := fmt.Sprintf("Document %d %q (%s): %s.", itemnum, title, oneLine(str(doc.get(row, "doctype"))), files)
	if len(got) < all {
		head += fmt.Sprintf(" These are the first %d of %d; tell the user that the rest is only in OnBase.", len(got), all)
	}
	if dummy {
		head += "\n" + dummyHint
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ans); err != nil {
		return "", err
	}
	return head + "\n" + brainOnly + "\n" + brainLine + strings.TrimSpace(b.String()), nil
}
