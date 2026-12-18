package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
