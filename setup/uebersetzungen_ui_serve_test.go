package main

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// TestUIServeUebersetzungen: the real window with stand-in data, to look at the page's layout in a
// browser (docs/setup.md, Übersetzungen). Only with BRAIN_UE_UI_SERVE=<file>: it writes the address
// with the token there and serves for BRAIN_UE_UI_SECONDS (default 120). Nothing of this machine's
// app or configuration is used.
func TestUIServeUebersetzungen(t *testing.T) {
	file := os.Getenv("BRAIN_UE_UI_SERVE")
	if file == "" {
		t.Skip("BRAIN_UE_UI_SERVE is not set")
	}
	home := t.TempDir()
	e := &env{home: home, base: filepath.Join(home, "base"), configDirOverride: filepath.Join(home, "xdg", "opencode"),
		out: io.Discard, log: io.Discard, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
	cfg := e.configDir()
	os.MkdirAll(cfg, 0o700)
	os.MkdirAll(e.base, 0o700)
	router := httptest.NewServer(qaRouter())
	defer router.Close()
	os.WriteFile(filepath.Join(cfg, "llmrouter.url"), []byte(router.URL+"/v1\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "llmrouter.key"), []byte("geheim\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "piivault.url"), []byte("http://127.0.0.1:9\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "nutzer.key"), []byte("nutzer\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "opencode.json"), []byte(`{"plugin": [["opencode4brain", {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"}]], "provider": {"llmrouter": {"options": {"baseURL": "{file:llmrouter.url}", "apiKey": "{file:llmrouter.key}"},
	    "models": {"canto-4": {"id": "qwen3.6-35b-a3b:16gb", "name": "Canto 4 (Lokal)"}, "rhapsody-4.1": {"id": "deepseek/deepseek-v4.1-flash", "name": "Rhapsody 4.1"}}}}}`), 0o600)
	os.MkdirAll(filepath.Dir(e.uScript()), 0o755)
	os.WriteFile(e.uScript(), []byte("# stand-in\n"), 0o644)
	e.uSaveSettings(uSettings{Target: "en", Glossary: []uTerm{{Source: "Kreditakte", Target: "loan file", Lang: "en"}}})
	now := time.Now()
	for i, j := range []uJob{
		{Kind: "text", Title: "Sehr geehrte Frau Huber, anbei erhalten Sie die Kreditakte …", From: "de", To: "en", Detected: true,
			Input:  "Sehr geehrte Frau Huber,\n\nanbei erhalten Sie die Kreditakte zu Ihrem Antrag. Bitte prüfen Sie die Angaben bis Freitag.\n\nMit freundlichen Grüßen",
			Result: "Dear Ms Huber,\n\nPlease find enclosed the loan file for your application. Please check the details by Friday.\n\nKind regards"},
		{Kind: "text", Title: "Wir freuen uns auf die Zusammenarbeit", From: "de", To: "fr", Input: "Wir freuen uns auf die Zusammenarbeit", Result: "Nous nous réjouissons de notre collaboration"},
		{Kind: "verbessern", Title: "hallo herr beispiel, sorry …", Input: "hallo herr beispiel, sorry", Result: "Sehr geehrter Herr Beispiel, entschuldigen Sie bitte."},
		{Kind: "dokument", Title: "Darlehensvertrag.docx", From: "de", To: "en", File: "/Users/x/Dokumente/Darlehensvertrag.docx", Output: "/Users/x/Dokumente/Darlehensvertrag (Englisch).docx"},
		{Kind: "audio", Title: "Besprechung.m4a", From: "de", To: "en", Input: "Guten Tag, hier ist Max Beispiel.", Result: "Hello, this is Max Beispiel."},
	} {
		j.ID = "2026120" + strconv.Itoa(i) + "-100000-abcdef"
		j.State, j.Created, j.Finished = "done", now.Add(-time.Duration(i)*time.Hour), now
		e.uSave(j)
	}
	// two jobs that run, as if started by another program
	for i, j := range []uJob{
		{Kind: "dokument", Title: "Darlehensvertrag.docx", From: "de", To: "en", File: "/Users/x/Dokumente/Darlehensvertrag.docx",
			Phase: "Wird übersetzt (12 von 30)", Progress: 0.4, Created: now.Add(-75 * time.Second)},
		{Kind: "dokument", Title: "Kontoeroeffnung-Scan.png", From: "de", To: "fr", Where: "cloud", File: "/Users/x/Kontoeroeffnung-Scan.png",
			Phase: "Text wird erkannt", Created: now.Add(-8 * time.Second)},
	} {
		j.ID = "2026120" + strconv.Itoa(i+5) + "-100000-abcdef"
		j.State = "running"
		e.uSave(j)
	}
	uModels = uModelsCache{}
	a, err := newAppServer(e)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := json.Marshal(map[string]any{"url": a.url()})
	os.WriteFile(file, info, 0o600)
	secs, _ := strconv.Atoi(os.Getenv("BRAIN_UE_UI_SECONDS"))
	if secs <= 0 {
		secs = 120
	}
	time.Sleep(time.Duration(secs) * time.Second)
}
