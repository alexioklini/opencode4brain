package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withAccess(v string) func(m map[string]any) {
	return func(m map[string]any) {
		o := m["onbase"].(map[string]any)
		delete(o, "inhalte_lesen")
		o["file-access"] = v
	}
}

func TestFileAccessSetting(t *testing.T) {
	load := func(o string) (*config, error) {
		return parseConfig([]byte(`{"sql":{"server":"s","datenbank":"d"},"onbase":{` + o + `}}`))
	}
	for o, want := range map[string]string{``: "nein", `"inhalte_lesen":true`: "ja", `"inhalte_lesen":false`: "nein", `"file-access":"Dummy "`: "dummy", `"file-access":"ja"`: "ja",
		`"inhalte_lesen":true,"file-access":"nein"`: "nein", `"inhalte_lesen":true,"file-access":"dummy"`: "dummy"} {
		if c, err := load(o); err != nil || c.OnBase.FileAccess != want || c.OnBase.InhalteLesen != (want != "nein") {
			t.Error(o, err, c)
		}
	}
	if _, err := load(`"file-access":"yes"`); err == nil || !strings.Contains(err.Error(), "dummy") {
		t.Error("a value that is none passed", err)
	}
}

// dummy: the real way up to the storage, which is never touched.
func TestDummyFiles(t *testing.T) {
	_, db, logs, anna := fetchable(t, withAccess("dummy"))
	old := readFile
	t.Cleanup(func() { readFile = old })
	readFile = func(string, int) ([]byte, error) { t.Error("the storage was read"); return nil, errors.New("no") }
	was, rows := db.answer, [][]any{}
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "pp.lastuseddrive") {
			return []string{"drive", "path", "extension", "mimetype", "compress", "page", "file_type_number", "shared"}, rows
		}
		return was(q, args)
	}
	row := func(drive, ext string, page, shared int64) []any {
		return []any{drive, `\V1\47\8.dat`, ext, "", int64(2), page, int64(16), shared}
	}
	out := os.Getenv("DUMMY_OUT") // a folder: the files for a look with real readers
	for ext, want := range map[string]string{"pdf": "pdf", "docx": "docx", "doc": "docx", "xls": "xlsx", "tif": "tif", "png": "jpg", "htm": "html", "xml": "xml", "txt": "txt", "afp": "pdf", "": "pdf"} {
		rows = [][]any{row(`\\geheim-srv\ablage$`, ext, 0, 0)}
		text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 900001})
		lines := strings.Split(text, "\n")
		if isErr || len(lines) != 4 || lines[1] != dummyHint {
			t.Fatal(ext, text)
		}
		_, a := brain(t, strings.Join([]string{lines[0], lines[2], lines[3]}, "\n"))
		if a.Files[0].Name != "DUMMY Depotvertrag Muster."+want || a.Files[0].Type != fileKinds[want] {
			t.Error(ext, a.Files[0])
		}
		body, code, _ := anna.fetch(a.Files[0].Token, nil)
		if code != 200 || sniff([]byte(body), want) != want {
			t.Error(ext, code, sniff([]byte(body), want))
		}
		if strings.Contains(body+text, "geheim-srv") {
			t.Error("the server's name goes out", ext)
		}
		if want == "txt" && (!strings.Contains(body, "Dokumentnummer: 900001") || !strings.Contains(body, `Pfad ab der Ablage: \V1\47\8.dat`) || !strings.Contains(body, "Netzwerkpfad") || !strings.Contains(body, "kein echtes Dokument")) {
			t.Error(body)
		}
		if out != "" {
			os.WriteFile(filepath.Join(out, "aus-"+ext+"."+want), []byte(body), 0o600)
		}
	}
	if l := logs.String(); !strings.Contains(l, `\\geheim-srv\ablage$\V1\47\8.dat`) || strings.Contains(l, "Depotvertrag") {
		t.Error("log:", l)
	}
	// a scan of three pages; a drive letter is named
	rows = [][]any{row(`G:\`, "tif", 0, 0), row(`G:\`, "tif", 1, 0), row(`G:\`, "tif", 2, 0)}
	text, _ := anna.tool("onbase_document_file", map[string]any{"document": 900001})
	if !strings.Contains(text, "3 files, one per page") || !strings.Contains(text, "DUMMY Depotvertrag Muster - Seite 003.tif") || !strings.Contains(logs.String(), "Laufwerksbuchstabe") {
		t.Error(text)
	}
	// what would be refused stays refused
	rows = [][]any{row(`\\a\b`, "pdf", 0, 1)}
	if text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 900001}); !isErr || !strings.Contains(text, "several documents together") {
		t.Error(text)
	}
	rows = [][]any{row("", "pdf", 0, 0)}
	if text, isErr := anna.tool("onbase_document_file", map[string]any{"document": 900001}); !isErr || !strings.Contains(text, "does not say where") {
		t.Error(text)
	}
}
