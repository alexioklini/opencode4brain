package main

// The driver reports a GUI case to a stand-in router (--bericht): announced with the guest's serial,
// lines while it runs, result and the case's files; the guest's check gets --bericht. A router that
// is down or refuses costs one line before the result and changes nothing else.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testAPIKey  = "lr-erfundenerSchluessel0123456789abcd"
	testUserKey = "lru-erfundenerNutzer0123456789abcdefgh"
)

type standIn struct {
	mu      sync.Mutex
	starts  []map[string]any
	lines   []string
	results []map[string]any
	files   map[string]int
	refuse  int
}

func (s *standIn) handler(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	if s.refuse != 0 {
		answer(s.refuse, map[string]any{"error": map[string]any{"message": "Dieser Nutzer darf keine Testergebnisse melden"}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testAPIKey || r.Header.Get("x-user-token") != testUserKey {
		answer(401, map[string]any{})
		return
	}
	switch {
	case r.URL.Path == "/v1/tests/cases":
		var m map[string]any
		json.Unmarshal(body, &m)
		s.starts = append(s.starts, m)
		answer(200, map[string]any{"run": 1, "case": 7, "attempt": 1})
	case r.URL.Path == "/v1/tests/cases/7/lines":
		var m struct {
			Lines []string `json:"lines"`
		}
		json.Unmarshal(body, &m)
		s.lines = append(s.lines, m.Lines...)
		answer(200, map[string]any{"lines": len(s.lines)})
	case r.URL.Path == "/v1/tests/cases/7/result":
		var m map[string]any
		json.Unmarshal(body, &m)
		s.results = append(s.results, m)
		answer(200, map[string]any{"ok": true})
	case r.URL.Path == "/v1/tests/cases/7/files":
		s.files[r.URL.Query().Get("name")] = len(body)
		answer(200, map[string]any{})
	default:
		answer(404, map[string]any{})
	}
}

func keyFolder(t *testing.T, url string) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "llmrouter.url"), []byte(url+"/v1\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "llmrouter.key"), []byte(testAPIKey+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "nutzer.key"), []byte(testUserKey+"\n"), 0o600)
	return dir
}

func fastReports(t *testing.T) {
	every := reportEvery
	reportEvery = 20 * time.Millisecond
	t.Cleanup(func() { reportEvery = every })
}

func TestGUIReportsToTheRouter(t *testing.T) {
	fastReports(t)
	router := &standIn{files: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(router.handler))
	defer server.Close()
	dir, state := setup(t, screens(), caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe",
		"--bericht", keyFolder(t, server.URL))
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(out), "ERGEBNIS: ok") {
		t.Fatalf("%d\n%s", code, out)
	}
	router.mu.Lock()
	defer router.mu.Unlock()
	if len(router.starts) != 1 || router.starts[0]["serial"] != "98" || router.starts[0]["channel"] != "beta" ||
		router.starts[0]["vm"] != "mac-test" || router.starts[0]["gui"] != true || router.starts[0]["case"] != "gui-probe" {
		t.Fatalf("start: %v", router.starts)
	}
	joined := strings.Join(router.lines, "\n")
	for _, want := range []string{"Fall uebersetzungen/gui-probe", "Schritt 1/16", "gast | 09:00:00", "ERGEBNIS: ok"} {
		if !strings.Contains(joined, want) {
			t.Errorf("line %q not sent:\n%s", want, joined)
		}
	}
	if len(router.results) != 1 || router.results[0]["status"] != "ok" {
		t.Errorf("result: %v", router.results)
	}
	pngs := 0
	for name := range router.files {
		if strings.HasSuffix(name, ".png") {
			pngs++
		}
	}
	if pngs < 14 || router.files["bericht.txt"] == 0 || router.files["ergebnis.json"] == 0 {
		t.Errorf("files: %v", router.files)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "--pruefe uebersetzungen/gui-probe --bericht") {
		t.Errorf("the guest's check without --bericht:\n%s", got)
	}
	if strings.Contains(got, "--vorbereite uebersetzungen/gui-probe --bericht") {
		t.Error("the preparation reports nothing")
	}
	for _, secret := range []string{testAPIKey, testUserKey} {
		if strings.Contains(out, secret) || strings.Contains(joined, secret) {
			t.Error("a key in the output")
		}
	}
	if strings.Contains(out, "Bericht an den Router") {
		t.Errorf("a note although all went out:\n%s", out)
	}
}

func TestGUIReportFailureCostsOneLine(t *testing.T) {
	fastReports(t)
	router := &standIn{files: map[string]int{}, refuse: 403}
	server := httptest.NewServer(http.HandlerFunc(router.handler))
	defer server.Close()
	dir, state := setup(t, screens(), caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe",
		"--bericht", keyFolder(t, server.URL))
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || lines[len(lines)-1] != "ERGEBNIS: ok" {
		t.Fatalf("%d\n%s", code, out)
	}
	if !strings.HasPrefix(lines[len(lines)-2], "Bericht an den Router: nicht vollständig gesendet – Router antwortet 403") ||
		strings.Count(out, "Bericht an den Router") != 1 {
		t.Errorf("one note before the result:\n%s", out)
	}
	if strings.Contains(strings.Join(calls(t, state), "\n"), "--bericht") {
		t.Error("the guest reports although the case was not announced")
	}
	// a router that is down: the same, quickly
	server.Close()
	start := time.Now()
	out, code = drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe",
		"--bericht", keyFolder(t, server.URL))
	if code != 0 || !strings.Contains(out, "Router nicht erreichbar") || time.Since(start) > 20*time.Second {
		t.Errorf("%d %v\n%s", code, time.Since(start), out)
	}
	// without a folder nothing happens at all
	out, _ = drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if strings.Contains(out, "Bericht") {
		t.Error(out)
	}
}
