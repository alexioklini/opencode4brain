package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSecurityAndBusyEventsArePassedOn(t *testing.T) {
	n := parseSecurityEvent([]byte(`{"type":"rpc.opencode4brain.security","data":{"sessionID":"ses_1","entry":{"kind":"sperre","lock":"programm"}}}`))
	if n == nil || n.SessionID != "ses_1" || !strings.Contains(string(n.Entry), `"programm"`) {
		t.Errorf("security: %+v", n)
	}
	for _, bad := range []string{`{"type":"rpc.opencode4brain.security","data":{"sessionID":"","entry":{}}}`,
		`{"type":"rpc.opencode4brain.security","data":{"sessionID":"ses_1","entry":"x"}}`,
		`{"type":"rpc.opencode4brain.masked","data":{"sessionID":"ses_1","entry":{}}}`, `kaputt`} {
		if parseSecurityEvent([]byte(bad)) != nil {
			t.Errorf("taken: %s", bad)
		}
	}
	b := parseBusyEvent([]byte(`{"type":"rpc.opencode4brain.busy","data":{"sessionID":"ses_1","what":"pii","on":true}}`))
	if b == nil || !b.On || b.What != "pii" {
		t.Errorf("busy: %+v", b)
	}
	for _, bad := range []string{`{"type":"rpc.opencode4brain.busy","data":{"sessionID":"ses_1","what":"anderes","on":true}}`,
		`{"type":"rpc.opencode4brain.busy","data":{"what":"pii","on":true}}`, `{"type":"rpc.opencode4brain.security","data":{"sessionID":"ses_1","what":"pii"}}`} {
		if parseBusyEvent([]byte(bad)) != nil {
			t.Errorf("taken: %s", bad)
		}
	}
}

func TestSicherheitNewestFirstAtMost500(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.secDir(), 0o700)
	var lines []string
	for n := 0; n < 520; n++ {
		lines = append(lines, `{"kind":"pruefung","n":`+itoa(n)+`}`)
	}
	lines = append(lines, "kaputt", `"kein Objekt"`, "")
	os.WriteFile(e.secFile("ses_1"), []byte(strings.Join(lines, "\n")), 0o600)
	got := e.readSicherheit("ses_1")
	if len(got) != secMax {
		t.Fatalf("%d entries", len(got))
	}
	var first, last struct{ N int }
	json.Unmarshal(got[0], &first)
	json.Unmarshal(got[len(got)-1], &last)
	if first.N != 519 || last.N != 20 {
		t.Errorf("order: %d … %d", first.N, last.N)
	}
	if len(e.readSicherheit("ses_none")) != 0 {
		t.Error("a chat without a file")
	}
}

func TestSicherheitAPI(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.secDir(), 0o700)
	os.WriteFile(e.secFile("ses_1"), []byte(`{"kind":"sperre"}`+"\n"+`{"kind":"rueckfrage"}`+"\n"), 0o600)
	a := &appServer{base: e, token: "tok"}
	call := func(id string) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/api/sicherheit?id="+id, nil)
		req.Header.Set("X-Token", "tok")
		rec := httptest.NewRecorder()
		a.api(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := call("ses_1")
	entries, _ := out["entries"].([]any)
	if code != http.StatusOK || len(entries) != 2 || entries[0].(map[string]any)["kind"] != "rueckfrage" {
		t.Errorf("%d %v", code, out)
	}
	if code, _ := call("..%2Fx"); code != 400 {
		t.Errorf("odd id: %d", code)
	}
}

func TestSicherheitIntoTheWastebasketAndBack(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.secDir(), 0o700)
	os.WriteFile(e.secFile("ses_1"), []byte(`{"kind":"sperre"}`+"\n"), 0o600)
	bin := t.TempDir()
	if err := e.secToBin("ses_1", bin); err != nil {
		t.Fatal(err)
	}
	if err := e.secToBin("ses_ohne", t.TempDir()); err != nil {
		t.Errorf("a chat without a file: %v", err)
	}
	os.Remove(e.secFile("ses_1"))
	e.secFromBin(bin, "ses_1")
	if data, _ := os.ReadFile(e.secFile("ses_1")); string(data) != `{"kind":"sperre"}`+"\n" {
		t.Errorf("back: %q", data)
	}
	e.secFromBin(bin, "../x")
	if exists(filepath.Join(filepath.Dir(e.secDir()), "x.jsonl")) {
		t.Error("odd id accepted")
	}
}

func TestSicherheitTextForTheSearch(t *testing.T) {
	data := []byte(`{"at":"2026-12-18T10:11:12.000Z","kind":"pruefung","outcome":"rueckfrage","request_id":"123456789","text":"rm Akte Muster"}` + "\n" +
		"kaputt\n" + `{"at":"2026-12-18T10:11:13.000Z","kind":"sperre","lock":"auftrag","reason":"Frau Muster","labels":[{"label":"IBAN DE02120300000000202051","p":0.9}]}` + "\n")
	text := secText(data)
	for _, want := range []string{"rm Akte Muster", "Frau Muster", "DE02120300000000202051", "rueckfrage"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing in %q", want, text)
		}
	}
	for _, not := range []string{"2026-12-18", "123456789", "pruefung"} {
		if strings.Contains(text, not) {
			t.Errorf("%q in %q", not, text)
		}
	}
	// a term of digits finds no time
	if hits := hitsIn(dsgvoTerms([]string{"20261218"}), text); len(hits) != 0 {
		t.Errorf("time found: %v", hits)
	}
}

// the daily tidying: the »Sicherheit« of a chat deleted past Brain goes, a day old at least and
// only when opencode says the chat is gone
func TestPruneSecFiles(t *testing.T) {
	w := newDeleteWorld(t)
	e := w.srv.base
	os.MkdirAll(e.secDir(), 0o700)
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	for _, id := range []string{"ses_alt", "ses_weg", "ses_nicht_gelistet", "ses_weg_neu"} {
		os.WriteFile(e.secFile(id), []byte(`{"kind":"sperre"}`+"\n"), 0o600)
		if id != "ses_weg_neu" {
			os.Chtimes(e.secFile(id), old, old)
		}
	}
	os.Rename(e.secFile("ses_weg_neu"), filepath.Join(e.secDir(), "ses_weg.jsonl.tmp")) // the plugin's cut-back file
	e.pruneSecFiles([]ocSession{{ID: "ses_alt"}}, now)
	for id, want := range map[string]bool{"ses_alt": true, "ses_weg": false, "ses_nicht_gelistet": true} {
		if got := exists(e.secFile(id)); got != want {
			t.Errorf("%s: exists=%v, want %v", id, got, want)
		}
	}
	if !exists(filepath.Join(e.secDir(), "ses_weg.jsonl.tmp")) {
		t.Error("a file of another name went")
	}
	// the daily run does it, also without a period
	os.WriteFile(e.secFile("ses_weg"), []byte(`{"kind":"sperre"}`+"\n"), 0o600)
	os.Chtimes(e.secFile("ses_weg"), old, old)
	if _, _, err := e.cleanup(nil); err != nil {
		t.Fatal(err)
	}
	if exists(e.secFile("ses_weg")) || !exists(e.secFile("ses_alt")) {
		t.Errorf("cleanup: weg %v, alt %v", exists(e.secFile("ses_weg")), exists(e.secFile("ses_alt")))
	}
}

// the data protection search reads a chat's »Sicherheit« with the chat, one in the wastebasket with
// its entry, and one without its chat as a find of its own that can be deleted
func TestDsgvoSearchFindsSicherheit(t *testing.T) {
	w := newDeleteWorld(t)
	e := w.srv.base
	os.MkdirAll(e.secDir(), 0o700)
	os.WriteFile(e.secFile("ses_alt"), []byte(`{"at":"2026-12-18T10:00:00Z","kind":"pruefung","text":"cat Akte_Kowalski.txt"}`+"\n"), 0o600)
	os.WriteFile(e.secFile("ses_weg"), []byte(`{"at":"2026-12-18T10:00:00Z","kind":"sperre","text":"curl kowalski.example"}`+"\n"), 0o600)
	entry := filepath.Join(e.binDir(), "2026-12-17", "1000-1")
	os.MkdirAll(entry, 0o700)
	os.WriteFile(filepath.Join(entry, "liste.json"), []byte(`{"art":"chat","titel":"Brief"}`), 0o600)
	os.WriteFile(filepath.Join(entry, secBinName), []byte(`{"kind":"sperre","text":"rm Kowalski.docx"}`+"\n"), 0o600)

	load, _ := json.Marshal(map[string]any{"anfrage": 8, "begriffe": []string{"Kowalski"}})
	r, err := e.jobDsgvoSearch(load)
	if err != nil || !r.Done {
		t.Fatalf("search: %v %+v", err, r)
	}
	res := r.Result.(dsgvoSearchResult)
	kinds := map[string]dsgvoFind{}
	for _, f := range res.Finds {
		kinds[f.Kind] = f
		if strings.Contains(f.Place, "ses_") || strings.Contains(f.Place, "jsonl") {
			t.Errorf("internals in the report: %+v", f)
		}
	}
	if kinds["chat"].Place != "Alt" || kinds["chat"].Hits["Kowalski"] != 1 || kinds["papierkorb"].Hits["Kowalski"] != 1 ||
		kinds["sicherheit"].Hits["Kowalski"] != 1 || !kinds["sicherheit"].Deletable ||
		kinds["sicherheit"].Place != "Verlauf »Sicherheit« eines gelöschten Chats" {
		t.Fatalf("finds: %+v", res.Finds)
	}
	del, _ := json.Marshal(map[string]any{"anfrage": 8, "funde": []int{kinds["sicherheit"].Nr}, "begriffe": []string{"Kowalski"}})
	d, err := e.jobDsgvoDelete(del)
	if err != nil || !d.Done {
		t.Fatalf("delete: %v %+v", err, d)
	}
	if got := d.Result.(dsgvoDeleteResult).Finds[itoa(kinds["sicherheit"].Nr)]; got != "geloescht" || exists(e.secFile("ses_weg")) {
		t.Errorf("delete: %s, file %v", got, exists(e.secFile("ses_weg")))
	}
	if !exists(e.secFile("ses_alt")) {
		t.Error("the log of a chat not chosen went")
	}
}
