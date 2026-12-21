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
