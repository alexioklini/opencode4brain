package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A click on a citation shows a file the chat read – only one the check noted, with the quote's part.
func TestCitationSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	e := &env{home: home}
	dir := t.TempDir()
	read, other := filepath.Join(dir, "richtlinie.md"), filepath.Join(dir, "geheim.md")
	long := strings.Repeat("Füllzeile ohne Bedeutung.\n", 4000) + "Der **Zinssatz** muss mindestens 4,00 % betragen.\n" + strings.Repeat("Ende.\n", 4000)
	for _, f := range []string{read, other} {
		if err := os.WriteFile(f, []byte(long), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(e.belDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	line, _ := json.Marshal(map[string]any{"kind": "pruefung", "quellen": []string{read, "relativ.md"}})
	if err := os.WriteFile(e.belFile("ses_1"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &chatProxy{a: &appServer{base: e}}
	ask := func(session, path, quote string) (int, previewContent) {
		w := httptest.NewRecorder()
		q := url.Values{"session": {session}, "path": {path}, "quelle": {"1"}, "zitat": {quote}, "suche": {"1"}}
		p.previewContent(w, httptest.NewRequest(http.MethodGet, "/__brain/dateiinhalt?"+q.Encode(), nil))
		var v previewContent
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	code, v := ask("ses_1", read, "Zinssatz muss … 4,00 %")
	if code != 200 || !strings.Contains(v.Text, "**Zinssatz** muss mindestens") || !v.More || len(v.Text) > 21000 {
		t.Fatalf("read source: %d, %d bytes, more %v", code, len(v.Text), v.More)
	}
	for _, c := range [][2]string{{"ses_1", other}, {"ses_2", read}, {"ses_1", "relativ.md"}, {"../x", read}} {
		if code, _ := ask(c[0], c[1], ""); code != 404 {
			t.Fatalf("%v: %d", c, code)
		}
	}
	// without the mark a source stays closed, as before
	w := httptest.NewRecorder()
	p.previewContent(w, httptest.NewRequest(http.MethodGet, "/__brain/dateiinhalt?"+url.Values{"session": {"ses_1"}, "path": {read}}.Encode(), nil))
	if w.Code != 404 {
		t.Fatalf("not a result of the chat: %d", w.Code)
	}
}
