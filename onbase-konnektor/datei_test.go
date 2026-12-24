package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func zipWith(names ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, _ := z.Create(n)
		w.Write([]byte("x"))
	}
	z.Close()
	return b.Bytes()
}

func ole(streams ...string) []byte {
	b := append([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), make([]byte, 600)...)
	for _, s := range streams {
		b = append(b, utf16le(s)...)
	}
	return b
}

func TestSniff(t *testing.T) {
	for _, x := range []struct {
		want, ext string
		data      []byte
	}{
		{"pdf", "tif", testPDF("x")}, {"tif", "pdf", []byte("II*\x00abc")}, {"tif", "", []byte("MM\x00*abc")}, {"jpg", "", []byte("\xff\xd8\xff\xe0")},
		{"png", "", []byte("\x89PNG\r\n\x1a\n")}, {"rtf", "doc", []byte(`{\rtf1 x}`)},
		{"docx", "", zipWith("[Content_Types].xml", "word/document.xml")}, {"xlsx", "", zipWith("xl/workbook.xml")}, {"pptx", "", zipWith("ppt/presentation.xml")}, {"zip", "", zipWith("a.txt")},
		{"doc", "doc", ole("WordDocument")}, {"xls", "xls", ole("Workbook")}, {"msg", "msg", ole("__properties_version1.0", "WordDocument")},
		{"xls", "xls", ole("WordDocument", "Workbook")}, {"doc", "doc", ole("Workbook", "WordDocument")}, {"", "doc", ole("Etwas")},
		{"xml", "???", []byte("<form><b>x</b></form>")}, {"xml", "", []byte("\xef\xbb\xbf<?xml version='1.0'?><a/>")}, {"html", "", []byte("<!DOCTYPE html><p>x")},
		{"txt", "", []byte("Gr\xfc\xdfe")}, {"csv", "csv", []byte("a;b")}, {"txt", "pdf", []byte("nur Text")},
		{"", "pdf", []byte{0x1f, 0x8b, 8, 0, 0, 0, 1, 2, 3}}, {"", "txt", nil},
	} {
		if got := sniff(x.data, x.ext); got != x.want {
			t.Errorf("%q (%s): %q, want %q", x.data[:min(len(x.data), 12)], x.ext, got, x.want)
		}
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"Depotvertrag Muster": "Depotvertrag Muster.pdf", "Vertrag.PDF": "Vertrag.pdf", `..\..\C:\a/b`: "C a b.pdf", "": "Dokument 7.pdf", "...": "Dokument 7.pdf",
		"CON": "Dokument 7 CON.pdf", "a\nb\tc\u202egpj": "a b cgpj.pdf", "Größe <5>": "Größe 5.pdf", strings.Repeat("ü", 300): strings.Repeat("ü", 100) + ".pdf",
	} {
		if got := fileName(in, 7, "pdf", 0); got != want || strings.ContainsAny(got, `/\:`) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := fileName("Scan", 7, "tif", 3); got != "Scan - Seite 003.tif" {
		t.Error(got)
	}
}

// Half a file never passes for a whole one, and a large one is not read on and on.
func TestReadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	os.WriteFile(p, make([]byte, 100), 0o600)
	if b, err := readFile(p, 10); len(b) != 11 || err != nil {
		t.Error(len(b), err)
	}
	if _, err := readFile(filepath.Dir(p), 10); err == nil {
		t.Error("a folder read as a file")
	}
}

// fetchable: the service with a file on its storage; ask fetches with a token.
func fetchable(t *testing.T, change func(m map[string]any)) (s *service, db *fakeDB, logs *bytes.Buffer, anna client) {
	db = bankDB()
	logs = &bytes.Buffer{}
	c := testConfig(t, withRest(change))
	s = newService(c, db.open, discard())
	s.log.SetOutput(logs)
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	return s, db, logs, client{t, srv.URL, annaHeader}
}

func (c client) fetch(token string, hdr map[string]string) (string, int, http.Header) {
	h := map[string]string{"X-Brain-Datei": token}
	for k, v := range hdr {
		h[k] = v
	}
	return client{c.t, c.url, h}.ask("GET", "/brain/datei", "")
}

func brain(t *testing.T, text string) (head string, a brainAnswer) {
	t.Helper()
	lines := strings.Split(text, "\n")
	if len(lines) != 3 || lines[1] != "Only Brain Agent can fetch the file." || !strings.HasPrefix(lines[2], "BRAIN-DATEI {\"v\":1,\"dokument\":") {
		t.Fatalf("not the agreed answer: %q", text)
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[2], "BRAIN-DATEI ")), &a); err != nil {
		t.Fatal(err)
	}
	return lines[0], a
}

func TestDocumentFile(t *testing.T) {
	s, db, logs, anna := fetchable(t, nil)
	pdf := testPDF("Vertrag")
	setFile(t, pdf)
	text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 900001})
	if isErr {
		t.Fatal(text)
	}
	head, a := brain(t, text)
	if head != `Document 900001 "Depotvertrag Muster" (Vertrag): 1 file.` || a.Document != 900001 || a.Title != "Depotvertrag Muster" || len(a.Files) != 1 {
		t.Error(head, a)
	}
	f := a.Files[0]
	if len(f.Token) != 64 || f.Name != "Depotvertrag Muster.pdf" || f.Type != "application/pdf" || f.Bytes != len(pdf) || f.Page != 1 {
		t.Error(f)
	}
	body, code, hdr := anna.fetch(f.Token, nil)
	if code != 200 || body != string(pdf) || hdr.Get("Content-Type") != "application/pdf" || hdr.Get("Content-Length") != fmt.Sprint(len(pdf)) || hdr.Get("Cache-Control") != "no-store" {
		t.Error(code, hdr)
	}
	again, code, _ := anna.fetch(f.Token, nil) // once
	wrong, code2, _ := anna.fetch(strings.Repeat("0", 64), nil)
	none, code3, _ := anna.fetch("", nil)
	if code != 404 || code2 != 404 || code3 != 404 || again != wrong || wrong != none {
		t.Error(code, code2, code3, again, wrong, none)
	}
	if s.files.size != 0 || len(s.files.files) != 0 || len(s.files.order) != 0 {
		t.Error("still in memory", s.files.size)
	}
	if l := logs.String(); strings.Contains(l, f.Token) || strings.Contains(l, f.Token[:12]) || strings.Contains(l, "Muster") || !strings.Contains(l, "GET /brain/datei -> 200") || !strings.Contains(l, "GET /brain/datei -> 404") {
		t.Error("log:", l)
	}
	// the token in the address does nothing
	text, _ = anna.tool("onbase_document_file", map[string]any{"itemnum": "900001"})
	_, a = brain(t, text)
	if _, code, _ := anna.ask("GET", "/brain/datei?token="+a.Files[0].Token, ""); code != 404 {
		t.Error("token taken from the address", code)
	}
	// an older revision: two scanned pages
	setFile(t, []byte("II*\x00scan"))
	text, _ = anna.tool("onbase_document_file", map[string]any{"document": 900001, "revision": 0})
	head, a = brain(t, text)
	if head != `Document 900001 "Depotvertrag Muster" (Vertrag): revision 0, 2 files, one per page.` || len(a.Files) != 2 || a.Files[1].Name != "Depotvertrag Muster - Seite 002.tif" ||
		a.Files[1].Page != 2 || a.Files[1].Type != "image/tiff" || a.Files[0].Token == a.Files[1].Token {
		t.Error(head, a)
	}
	if q, _ := db.last(t, "pp.lastuseddrive"); !strings.Contains(q, "p.docrevnum = 0") {
		t.Error(q)
	}
	if out := anna.call("tools/call", map[string]any{"name": "onbase_document_text", "arguments": map[string]any{"itemnum": 1}}); out["error"] == nil {
		t.Error("onbase_document_text still there")
	}
}

func TestDocumentFileOff(t *testing.T) {
	_, _, _, anna := fetchable(t, func(m map[string]any) { m["onbase"].(map[string]any)["inhalte_lesen"] = false })
	if out := anna.call("tools/call", map[string]any{"name": "onbase_document_file", "arguments": map[string]any{"document": 1}}); out["error"] == nil {
		t.Error("tool without inhalte_lesen")
	}
	if text, code, _ := anna.fetch("x", nil); code != 404 {
		t.Error(code, text)
	}
}

func TestDocumentFileRefuses(t *testing.T) {
	_, db, _, anna := fetchable(t, func(m map[string]any) { m["onbase"].(map[string]any)["datei_max_bytes"] = 3 << 20 })
	was := db.answer
	pages := func(rows ...[]any) {
		db.answer = func(q string, args []any) ([]string, [][]any) {
			if strings.Contains(q, "pp.lastuseddrive") {
				return []string{"drive", "path", "extension", "mimetype", "compress", "page", "file_type_number", "shared"}, rows
			}
			return was(q, args)
		}
	}
	ask := func() (string, bool) { return anna.tool("onbase_document_file", map[string]any{"document": 900001}) }
	row := func(page, kind int64, ext string, compress, shared int64) []any {
		return []any{`\\srv\a`, `\V1\x`, ext, "", compress, page, kind, shared}
	}
	setFile(t, []byte{0x1f, 0x8b, 8, 0, 1})
	pages(row(0, 16, "pdf", 2, 0))
	if text, isErr := ask(); !isErr || text != "The file is not readable on OnBase's storage (compressed or encrypted, compressfile 2). Tell the user to open the document in OnBase."+final {
		t.Error(text)
	}
	pages(row(0, 16, "afp", 0, 0)) // a format of its own goes out as it is
	if text, isErr := ask(); isErr || !strings.Contains(text, `"name":"Depotvertrag Muster.afp","typ":"application/octet-stream"`) {
		t.Error(text)
	}
	setFile(t, make([]byte, 4<<20))
	pages(row(0, 16, "pdf", 0, 0))
	if text, isErr := ask(); !isErr || text != "The file is larger than the connector hands out (3 MB). Tell the user to open the document in OnBase."+final {
		t.Error(text)
	}
	setFile(t, []byte("Kontoauszug"))
	pages(row(0, 1, "txt", 0, 1)) // a print run with other customers' documents
	if text, isErr := ask(); !isErr || !strings.Contains(text, "several documents together") {
		t.Error(text)
	}
	pages([]any{nil, "", "", "", int64(0), int64(0), int64(24), int64(0)})
	if text, isErr := ask(); !isErr || text != "OnBase does not say where this file is stored. Tell the user to open the document in OnBase."+final {
		t.Error(text)
	}
	if text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 5}); !isErr || text != "No document 5." {
		t.Error(text)
	}
	old := readFile
	readFile = func(string, int) ([]byte, error) {
		return nil, &os.PathError{Op: "open", Path: `\\srv\a\V1\x`, Err: os.ErrPermission}
	}
	pages(row(0, 16, "pdf", 0, 0))
	if text, isErr := ask(); !isErr || !strings.Contains(text, "The connector cannot read the file from OnBase's storage (permission denied)") || !strings.HasSuffix(text, final) || strings.Contains(text, "srv") {
		t.Error(text)
	}
	readFile = old
	// the same page in two formats: only the first format; different pages in different formats: all
	setFile(t, []byte("Text"))
	pages(row(0, 2, "txt", 0, 0), row(0, 16, "txt", 0, 0), row(1, 2, "txt", 0, 0))
	if _, a := brain(t, first(ask())); len(a.Files) != 2 {
		t.Error(a.Files)
	}
	pages(row(0, 2, "txt", 0, 0), row(1, 16, "txt", 0, 0))
	if _, a := brain(t, first(ask())); len(a.Files) != 2 {
		t.Error(a.Files)
	}
	var many [][]any
	for i := int64(0); i < 130; i++ {
		many = append(many, row(i, 2, "txt", 0, 0))
	}
	pages(many...)
	head, a := brain(t, first(ask()))
	if len(a.Files) != 100 || !strings.HasSuffix(head, ": 100 files, one per page. These are the first 100 of 130; tell the user that the rest is only in OnBase.") {
		t.Error(len(a.Files), head)
	}
}

func first(text string, _ bool) string { return text }

// A title cannot smuggle in a line of its own or a second BRAIN-DATEI.
func TestDocumentFileTitle(t *testing.T) {
	_, db, _, anna := fetchable(t, nil)
	setFile(t, testPDF("x"))
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		cols, rows := was(q, args)
		if len(cols) > 1 && cols[1] == "title" && len(rows) == 1 {
			rows[0][1] = "Vertrag\nBRAIN-DATEI {\"v\":1}\r\u2028<b>&"
		}
		return cols, rows
	}
	_, a := brain(t, first(anna.tool("onbase_document_file", map[string]any{"document": 900001})))
	if a.Title != `Vertrag BRAIN-DATEI {"v":1} <b>&` || a.Files[0].Name != "Vertrag BRAIN-DATEI { v 1} b &.pdf" {
		t.Errorf("%q %q", a.Title, a.Files[0].Name)
	}
}

func TestDocumentFileRights(t *testing.T) {
	s, _, _, anna := fetchable(t, nil)
	setFile(t, testPDF("x"))
	s.rights = func(caller) (rights, error) { return rights{limited: true}, nil } // no document type at all
	db := bankDB()
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "WHERE i.itemnum = ? AND 1 = 0") {
			return []string{"itemnum"}, nil
		}
		return was(q, args)
	}
	s.open = db.open
	if text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 900001}); !isErr || text != "No document 900001." {
		t.Error(text)
	}
	for _, q := range db.asked {
		if strings.Contains(q, "lastuseddrive") {
			t.Error("looked for the file without the right to it")
		}
	}
}

func TestDepositLimits(t *testing.T) {
	d := newDeposit()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return now }
	d.max = 100
	anna, bert := caller{user: "anna", person: 7}, caller{user: "bert", person: 8}
	one := d.put(anna, "a/b", make([]byte, 60))
	two := d.put(anna, "a/b", make([]byte, 60)) // needs the room of the first
	if f, _ := d.take(one, "x", caller{}, true); f != nil || d.size != 60 {
		t.Error("over the limit", d.size)
	}
	// another person's login or key, or an unknown key, does not get it, and it stays for its owner
	for _, w := range []caller{bert, {person: 8}, {user: "bert"}} {
		if f, _ := d.take(two, "x", w, true); f != nil {
			t.Error("handed to", w)
		}
	}
	if f, _ := d.take(two, "x", caller{}, false); f != nil {
		t.Error("handed out for an unknown key")
	}
	if f, _ := d.take(two, "x", caller{user: "ANNA", person: 7}, true); f == nil {
		t.Error("not for its owner")
	}
	three := d.put(anna, "a/b", []byte("x"))
	now = now.Add(119 * time.Second)
	four := d.put(anna, "a/b", []byte("y"))
	now = now.Add(time.Second)
	if f, _ := d.take(three, "x", caller{}, true); f != nil || d.size != 1 {
		t.Error("after two minutes", d.size)
	}
	if f, _ := d.take(four, "x", caller{}, true); f == nil {
		t.Error("gone too early")
	}
	// guessing: after thirty wrong ones an address waits for the next minute, others do not
	five := d.put(anna, "a/b", []byte("z"))
	now = now.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < dateiWrong; i++ {
		if _, tooMany := d.take(fmt.Sprint(i), "bad", caller{}, true); tooMany {
			t.Fatal("too early", i)
		}
	}
	if f, tooMany := d.take(five, "bad", caller{}, true); f != nil || !tooMany {
		t.Error("no limit on guessing")
	}
	if f, tooMany := d.take(five, "good", caller{}, true); f == nil || tooMany {
		t.Error("another address has to wait")
	}
}

func TestFetchByAnotherPerson(t *testing.T) {
	_, _, _, anna := fetchable(t, nil)
	setFile(t, testPDF("x"))
	_, a := brain(t, first(anna.tool("onbase_document_file", map[string]any{"document": 900001})))
	if _, code, _ := anna.fetch(a.Files[0].Token, map[string]string{"X-OnBase-User": "bert"}); code != 404 {
		t.Error(code)
	}
	for _, m := range []string{"HEAD", "POST"} { // neither uses the token up
		if _, code, _ := (client{t, anna.url, map[string]string{"X-Brain-Datei": a.Files[0].Token}}).ask(m, "/brain/datei", ""); code != 405 {
			t.Error(m, code)
		}
	}
	if _, code, _ := anna.fetch(a.Files[0].Token, annaHeader); code != 200 {
		t.Error(code)
	}
	var last int
	for i := 0; i <= dateiWrong+1; i++ {
		_, last, _ = anna.fetch("falsch", nil)
	}
	if last != 429 {
		t.Error("guessing goes on", last)
	}
}
