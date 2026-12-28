package main

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBelegeEventIsPassedOn(t *testing.T) {
	n := parseBelegeEvent([]byte(`{"type":"rpc.opencode4brain.belege","data":{"sessionID":"ses_1","entry":{"kind":"pruefung","messageID":"msg_1","summary":"1 belegt"}}}`))
	if n == nil || n.SessionID != "ses_1" || !strings.Contains(string(n.Entry), `"msg_1"`) {
		t.Errorf("belege: %+v", n)
	}
	for _, bad := range []string{`{"type":"rpc.opencode4brain.belege","data":{"sessionID":"","entry":{}}}`,
		`{"type":"rpc.opencode4brain.belege","data":{"sessionID":"ses_1","entry":"x"}}`,
		`{"type":"rpc.opencode4brain.security","data":{"sessionID":"ses_1","entry":{}}}`, `kaputt`} {
		if parseBelegeEvent([]byte(bad)) != nil {
			t.Errorf("taken: %s", bad)
		}
	}
}

func TestBelegeAPIOldestFirstAtMost200(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.belDir(), 0o700)
	var lines []string
	for n := 0; n < 210; n++ {
		lines = append(lines, `{"kind":"pruefung","n":`+itoa(n)+`}`)
	}
	lines = append(lines, "kaputt", "")
	os.WriteFile(e.belFile("ses_1"), []byte(strings.Join(lines, "\n")), 0o600)
	a := &appServer{base: e, token: "tok"}
	call := func(id string) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/api/belege?id="+id, nil)
		req.Header.Set("X-Token", "tok")
		rec := httptest.NewRecorder()
		a.api(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := call("ses_1")
	entries, _ := out["entries"].([]any)
	if code != http.StatusOK || len(entries) != belMax || entries[0].(map[string]any)["n"] != float64(10) {
		t.Errorf("%d %d", code, len(entries))
	}
	if code, out := call("ses_none"); code != 200 || len(out["entries"].([]any)) != 0 {
		t.Errorf("a chat without a file: %d %v", code, out)
	}
	if code, _ := call("..%2Fx"); code != 400 {
		t.Errorf("odd id: %d", code)
	}
}

func TestBelegeGoWithTheChat(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.belDir(), 0o700)
	line := `{"kind":"pruefung","aussagen":[{"text":"Verantwortlich ist Lukas Maier."}]}` + "\n"
	os.WriteFile(e.belFile("ses_1"), []byte(line), 0o600)
	if !strings.Contains(e.belWords("ses_1"), "Lukas Maier") {
		t.Error("the data protection search reads the claims")
	}
	bin := t.TempDir()
	if err := e.belToBin("ses_1", bin); err != nil {
		t.Fatal(err)
	}
	os.Remove(e.belFile("ses_1"))
	e.belFromBin(bin, "ses_1")
	if data, _ := os.ReadFile(e.belFile("ses_1")); string(data) != line {
		t.Errorf("back: %q", data)
	}
	if e.belToBin("ses_ohne", t.TempDir()) != nil || e.belWords("ses_ohne") != "" {
		t.Error("a chat without a file")
	}
}

func TestBelegeViewNamesThePrueferPrices(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	a := &appServer{base: e, token: "tok"}
	if view, _ := a.belegeView("ses_1"); view["preise"] != nil {
		t.Errorf("without opencode.json: %v", view["preise"])
	}
	os.WriteFile(e.configFile(), []byte(`{"provider":{"llmrouter":{"models":{"lyric-4":{"cost":{"input":0.064,"output":0.386}}}}}}`), 0o600)
	view, _ := a.belegeView("ses_1")
	p, _ := view["preise"].(map[string]float64)
	if p["input"] != 0.064 || p["output"] != 0.386 {
		t.Errorf("%v", view["preise"])
	}
}

func TestBelReportsNewestFirstOnlyTheirs(t *testing.T) {
	dir := t.TempDir()
	if got := belReports(""); len(got) != 0 {
		t.Errorf("no folder: %v", got)
	}
	now := time.Now()
	for i, n := range []string{"Prüfbericht 20.12.2026.md", "Prüfbericht 21.12.2026.md", "Prüfbericht 21.12.2026 (2).md", "Bericht.md", "Prüfbericht.txt"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, []byte("x"), 0o600)
		os.Chtimes(f, now, now.Add(time.Duration(i)*time.Minute))
	}
	os.Mkdir(filepath.Join(dir, "Prüfbericht alt.md"), 0o700)
	got := belReports(dir)
	if len(got) != 3 || got[0]["name"] != "Prüfbericht 21.12.2026 (2)" || got[2]["name"] != "Prüfbericht 20.12.2026" || got[0]["path"] != filepath.Join(dir, "Prüfbericht 21.12.2026 (2).md") {
		t.Errorf("%v", got)
	}
}

// »Als Tabelle speichern«: the newest check per answer, in the answers' order, with the values the
// popover shows; the file lands as »Belege <Datum>.xlsx« (no chat folder known here: Downloads).
func TestBelegeExportWritesTheTable(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	os.MkdirAll(e.belDir(), 0o700)
	lines := []string{
		`{"kind":"pruefung","at":"2026-12-21T15:31:00Z","messageID":"msg_1","status":"fertig","aussagen":[{"text":"alt","status":"offen"}]}`,
		`{"kind":"pruefung","at":"2026-12-21T15:40:00Z","messageID":"msg_2","status":"nicht-geprueft","aussagen":[]}`,
		`{"kind":"pruefung","at":"2026-12-21T15:32:00Z","messageID":"msg_1","status":"fertig","aussagen":[` +
			`{"text":"Verantwortlich ist Hans Peter Wimmer.","status":"belegt","quote":{"text":"Verantwortlich ist Hans Peter Wimmer.","name":"bericht.pdf","path":"/w/bericht.pdf","page":3,"kontext":"2026: S. 1"}},` +
			`{"text":"Der Umsatz stieg auf 4,53 Mio. Euro.","status":"widerspruch","quote":{"text":"4,35 Mio. Euro","name":"bericht.pdf","page":2},"auch":{"text":"4,53 Mio. Euro","name":"notiz.docx","line":3,"status":"belegt"}},` +
			`{"text":"Der Zins liegt bei 20 %.","status":"ohne","datei":"/w/out/Bericht.docx","stelle":"Abschnitt »Ergebnis«"},` +
			`{"text":"Rest","status":"offen"}],"dateien":[{"file":"/w/planung.xlsx","status":"fertig","befunde":[{"text":"Summe 1.250, gerechnet 1.200","where":"Blatt Q1, B11"}]}]}`,
	}
	os.WriteFile(e.belFile("ses_1"), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	table := belTable(e.readBelege("ses_1"), time.UTC)
	got := [][]string{}
	for _, r := range table.Rows {
		row := []string{}
		for _, c := range r {
			row = append(row, c.T)
		}
		got = append(got, row)
	}
	want := [][]string{
		{"Antwort 1", "21.12.2026, 15:32", "Verantwortlich ist Hans Peter Wimmer.", "belegt", "Verantwortlich ist Hans Peter Wimmer.", "bericht.pdf", "S. 3", "", "2026: S. 1"},
		{"Antwort 1", "21.12.2026, 15:32", "Der Umsatz stieg auf 4,53 Mio. Euro.", "Widerspruch", "4,35 Mio. Euro", "bericht.pdf", "S. 2", "So steht es in: „4,53 Mio. Euro“ – notiz.docx, Zeile 3", ""},
		{"Antwort 1", "21.12.2026, 15:32", "Der Zins liegt bei 20 %.", "ohne Beleg", "", "", "", "", "in Bericht.docx, Abschnitt »Ergebnis«"},
		{"Antwort 1", "21.12.2026, 15:32", "Rest", "nicht geprüft", "", "", "", "", ""},
		{"Antwort 1", "21.12.2026, 15:32", "Summe 1.250, gerechnet 1.200", "Befund in Datei", "", "planung.xlsx", "Blatt Q1, B11", "", ""},
		{"Antwort 2", "21.12.2026, 15:40", "", "nicht geprüft", "", "", "", "", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("rows: %q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d:\n got %q\nwant %q", i, got[i], want[i])
		}
	}
	if strings.Join(table.Head, "|") != "Antwort|Zeit|Aussage|Status|Zitat|Quelle|Fundstelle (S./Zeile)|auch|Hinweis" {
		t.Errorf("head %q", table.Head)
	}
	// through the API: the file is there and holds the claims in clear
	a := &appServer{base: e, token: "tok"}
	req := httptest.NewRequest("POST", "/api/belege/export", strings.NewReader(`{"id":"ses_1"}`))
	req.Header.Set("X-Token", "tok")
	rec := httptest.NewRecorder()
	a.api(rec, req)
	var out map[string]string
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || !strings.HasPrefix(out["name"], "Belege ") || !strings.HasSuffix(out["name"], ".xlsx") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if filepath.Dir(out["path"]) != filepath.Join(e.home, "Downloads") {
		t.Errorf("where: %s", out["path"])
	}
	z, err := zip.OpenReader(out["path"])
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	all := ""
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		all += string(b)
	}
	for _, s := range []string{"Hans Peter Wimmer", "Widerspruch", "nicht geprüft", "Fundstelle (S./Zeile)"} {
		if !strings.Contains(all, s) {
			t.Errorf("not in the file: %s", s)
		}
	}
	// a chat without checks: nothing written
	req = httptest.NewRequest("POST", "/api/belege/export", strings.NewReader(`{"id":"ses_leer"}`))
	req.Header.Set("X-Token", "tok")
	rec = httptest.NewRecorder()
	a.api(rec, req)
	if rec.Code != 400 {
		t.Errorf("empty chat: %d", rec.Code)
	}
}

// The quick check's table names the sources the answer cites (Beta 319: »zitiert« and an empty column).
func TestBelTableNamesTheCitedSources(t *testing.T) {
	line := `{"kind":"pruefung","art":"zitate","messageID":"msg_1","status":"fertig","aussagen":[` +
		`{"text":"A","status":"zitiert","zitate":[{"name":"q.pdf","path":"/w/q.pdf","ort":"S. 9","page":2,"text":"Satz","stand":"gelesen"},{"name":"n.md","ort":"Zahlen"}]},` +
		`{"text":"B","status":"zitiert","zitate":[{"name":"EZB","adresse":"https://ecb.europa.eu/x"}]},` +
		`{"text":"C","status":"ungelesen","zitate":[{"name":"f.docx","ort":"§ 4","stand":"ungelesen"}]},{"text":"D","status":"ohne"}]}`
	table := belTable([]json.RawMessage{json.RawMessage(line)}, time.UTC)
	want := []string{"mit Quelle|Satz|q.pdf|S. 2||auch: n.md, Zahlen", "mit Quelle||EZB|||https://ecb.europa.eu/x", "Quelle nicht gelesen||f.docx|§ 4||", "ohne Quellenangabe|||||"}
	for i, r := range table.Rows {
		cells := []string{}
		for _, c := range r[3:] {
			cells = append(cells, c.T)
		}
		if got := strings.Join(cells, "|"); got != want[i] {
			t.Errorf("row %d: %q, want %q", i, got, want[i])
		}
	}
	if len(table.Rows) != len(want) {
		t.Errorf("%d rows", len(table.Rows))
	}
}
