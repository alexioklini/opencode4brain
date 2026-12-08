package main

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// uFakeRouter: the router's models (three local, one cloud) and answers that show what was asked.
type uFakeRouter struct {
	mu      sync.Mutex
	calls   []string // model of every call
	systems []string // instructions to the language model
}

func (f *uFakeRouter) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer geheim" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[
				{"id":"apple-translate","is_local":true,"capabilities":["translate"]},
				{"id":"apple-fm-system","is_local":true,"capabilities":["chat"]},
				{"id":"qwen3.6-35b-a3b:16gb","is_local":true,"capabilities":["chat"],"max_context":32768},
				{"id":"whisper-large-v3-turbo","is_local":true},
				{"id":"deepseek-v4","is_local":false,"capabilities":["chat","tools"]}]}`)
		case "/v1/chat/completions":
			var body struct {
				Model    string              `json:"model"`
				Messages []map[string]string `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.calls = append(f.calls, body.Model)
			f.mu.Unlock()
			system, user := body.Messages[0]["content"], body.Messages[1]["content"]
			out := ""
			if strings.HasPrefix(system, "to=") {
				if strings.Contains(user, "Kaputt") {
					w.WriteHeader(500)
					io.WriteString(w, `{"error":{"code":"translate_error","message":"notInstalled"}}`)
					return
				}
				if strings.Contains(user, "VERDREHT") { // Apple Translation spells a placeholder its own way
					user = strings.ReplaceAll(user, "[[Z1]]", "[[Z9]]")
				}
				var lines []string
				for _, l := range strings.Split(user, "\n") {
					lines = append(lines, "["+strings.Fields(strings.TrimPrefix(system, "to="))[0]+"] "+l)
				}
				out = strings.Join(lines, "\n")
			} else if strings.HasPrefix(system, "Bestimme die Sprache") {
				out = "de"
				if strings.HasPrefix(user, "Hello") {
					out = "en."
				}
			} else if strings.HasPrefix(system, "Schlage") {
				out = "1. Guten Tag\n- Grüß Gott\nHallo\nServus\nMoin"
			} else {
				f.mu.Lock()
				f.systems = append(f.systems, system)
				f.mu.Unlock()
				out = "LLM: " + user
				if strings.Contains(user, "ANSCHRIFT") { // Apple's guardrails
					w.WriteHeader(400)
					io.WriteString(w, `{"error":{"message":"The model's safety guardrails were triggered.","type":"api_error","code":"api_error"}}`)
					return
				}
				if strings.Contains(user, "ZAHLWEG") && body.Model == "apple-fm-system" { // a model that drops a number
					out = strings.ReplaceAll(out, "[[Z1]]", "")
				}
				if strings.Contains(user, "VERLIEREN") { // a model that drops a placeholder
					out = uToken.ReplaceAllString(out, "jemand")
				}
			}
			data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": out}}}})
			w.Write(data)
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(1 << 20); err != nil || r.FormValue("model") != "whisper-large-v3-turbo" {
				w.WriteHeader(400)
				return
			}
			f.mu.Lock()
			f.calls = append(f.calls, r.FormValue("model"))
			f.mu.Unlock()
			io.WriteString(w, `{"text":" Guten Morgen ","language":"de","segments":[{"start":0,"end":1.5,"text":" Guten Morgen"}]}`)
		default:
			w.WriteHeader(404)
		}
	})
}

func uTestEnv(t *testing.T) (*env, *uFakeRouter) {
	t.Helper()
	home := t.TempDir()
	e := &env{home: home, base: filepath.Join(home, "base"), configDirOverride: filepath.Join(home, "cfg"),
		out: io.Discard, log: io.Discard, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
	f := &uFakeRouter{}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	os.MkdirAll(e.configDir(), 0o700)
	os.WriteFile(filepath.Join(e.configDir(), "llmrouter.url"), []byte(srv.URL+"/v1\n"), 0o600)
	os.WriteFile(filepath.Join(e.configDir(), "llmrouter.key"), []byte("geheim\n"), 0o600)
	// The names of the models as opencode.json has them (the plugin's list names canto-4 and rhapsody-4.1).
	os.WriteFile(e.configFile(), []byte(`{"provider": {"llmrouter": {"models": {"canto-4": {"id": "qwen3.6-35b-a3b:16gb", "name": "Canto 4 (Lokal)"}, "rhapsody-4.1": {"id": "deepseek-v4", "name": "Rhapsody 4.1"}}}}}`), 0o600)
	// The skill as the plugin installs it.
	script, _ := filepath.Abs(filepath.Join("..", "uebersetzungen", "skills", "uebersetzen", "scripts", "uebersetzen.py"))
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(e.uScript()), 0o755)
	os.WriteFile(e.uScript(), data, 0o644)
	uModels = uModelsCache{} // no list from another test
	return e, f
}

func uRunJob(t *testing.T, e *env, r uRequest) uJob {
	t.Helper()
	j, err := e.uNewJob(r)
	if err != nil {
		t.Fatal(err)
	}
	return e.uRun(j, func() {})
}

func TestUebersetzungenTextGoesToTheLocalTranslator(t *testing.T) {
	e, f := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo\n\nWelt", To: "en"})
	if j.State != "done" || j.Model != "apple-translate" || j.Result != "[en] Hallo\n\n[en] Welt" {
		t.Fatalf("%+v", j)
	}
	// With a style the local language model writes it, with an instruction.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en", Style: "formell"})
	if j.State != "done" || j.Model != "apple-fm-system" || j.Result != "LLM: Hallo" {
		t.Fatalf("%+v", j)
	}
	j = uRunJob(t, e, uRequest{Kind: "verbessern", Text: "Hallo"})
	if j.State != "done" || j.Model != "apple-fm-system" {
		t.Fatalf("%+v", j)
	}
	for _, m := range f.calls {
		if m == "deepseek-v4" {
			t.Fatal("a cloud model was called")
		}
	}
	// The history: newest first, deleted on request.
	list := e.uHistory()
	if len(list) != 3 || list[0].Kind != "verbessern" {
		t.Fatalf("%+v", list)
	}
	if err := e.uDelete(list[0].ID); err != nil || len(e.uHistory()) != 2 {
		t.Fatal("not deleted", err)
	}
	if e.uDelete("../einstellungen") == nil {
		t.Fatal("a path was taken as an id")
	}
}

func TestUebersetzungenNeverACloudModel(t *testing.T) {
	e, f := uTestEnv(t)
	if err := e.uSaveSettings(uSettings{Target: "de", Model: "deepseek-v4"}); err != nil {
		t.Fatal(err)
	}
	// A model outside the plugin's list counts as the default (Apple), never the cloud.
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en"})
	if j.State != "done" || j.Model != "apple-translate" || strings.Contains(strings.Join(f.calls, ","), "deepseek") {
		t.Fatalf("%+v calls=%v", j, f.calls)
	}
	// The page offers only local models.
	a := &appServer{base: e}
	view := a.uebersetzungenView(true)
	for _, m := range view["models"].([]uModel) {
		if !m.Local {
			t.Fatalf("cloud model offered: %+v", m)
		}
	}
	if ms := view["models"].([]uModel); len(ms) != 2 || ms[0].ID != "apple" || ms[1].ID != "canto-4" || ms[0].Name != "Apple (auf dem M4)" {
		t.Fatalf("%+v", view["models"])
	}
}

func TestUebersetzungenMissingLanguagePackInPlainWords(t *testing.T) {
	e, _ := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Kaputt", To: "ja"})
	if j.State != "failed" || j.Error != "Diese Sprache ist für die Übersetzung noch nicht eingerichtet." {
		t.Fatalf("%+v", j)
	}
}

func TestUebersetzungenAudio(t *testing.T) {
	e, _ := uTestEnv(t)
	file := filepath.Join(e.home, "memo.m4a")
	os.WriteFile(file, []byte("ton"), 0o600)
	j := uRunJob(t, e, uRequest{Kind: "audio", File: file, To: "en", Translate: true})
	if j.State != "done" || j.Input != "Guten Morgen" || j.From != "de" || j.Result != "[en] Guten Morgen" || len(j.Segments) != 1 {
		t.Fatalf("%+v", j)
	}
	if _, err := e.uNewJob(uRequest{Kind: "audio", File: filepath.Join(e.home, "x.exe")}); err == nil {
		t.Fatal("no audio file taken")
	}
}

func TestUebersetzungenChecksRequests(t *testing.T) {
	e, _ := uTestEnv(t)
	for _, r := range []uRequest{
		{Kind: "text", Text: "", To: "en"},
		{Kind: "text", Text: "x", To: "xx"},
		{Kind: "text", Text: "x"},
		{Kind: "text", Text: "x", To: "en", Style: "frech"},
		{Kind: "dokument", File: filepath.Join(e.home, "fehlt.docx"), To: "en"},
		{Kind: "nix"},
	} {
		if _, err := e.uNewJob(r); err == nil {
			t.Fatalf("taken: %+v", r)
		}
	}
	if uOutputName("/a/Bericht.pdf", "en") != filepath.Join("/a", "Bericht (Englisch).pdf") {
		t.Fatal(uOutputName("/a/Bericht.pdf", "en"))
	}
}

// A Word file: translated into a copy beside it, the formatting of each part kept.
func TestUebersetzungenDocumentKeepsTheFile(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, _ := uTestEnv(t)
	src := filepath.Join(e.home, "Brief.docx")
	uWriteZip(t, src, map[string]string{
		"[Content_Types].xml": "<Types/>",
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w" xmlns:mc="mc" mc:Ignorable="w14"><w:body>` +
			`<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Hallo</w:t></w:r><w:r><w:t xml:space="preserve"> Welt</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Zweiter Absatz</w:t></w:r></w:p><w:p/></w:body></w:document>`,
	})
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, To: "en"})
	if j.State != "done" {
		t.Fatalf("%+v", j)
	}
	if j.Output != filepath.Join(e.home, "Brief (Englisch).docx") {
		t.Fatal(j.Output)
	}
	doc := uReadZip(t, j.Output, "word/document.xml")
	if !strings.Contains(doc, `<w:t>[en] Hallo Welt</w:t>`) || !strings.Contains(doc, `<w:t>[en] Zweiter Absatz</w:t>`) ||
		!strings.Contains(doc, `mc:Ignorable="w14"`) || !strings.Contains(doc, "<w:b/>") {
		t.Fatal(doc)
	}
	if exists(filepath.Join(e.uDir(), "arbeit", j.ID)) {
		t.Fatal("work folder left")
	}
}

func uWriteZip(t *testing.T, file string, members map[string]string) {
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, content := range members {
		w, _ := z.Create(name)
		io.WriteString(w, content)
	}
	z.Close()
	f.Close()
}

func uReadZip(t *testing.T, file, member string) string {
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == member {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			return string(data)
		}
	}
	t.Fatal("missing " + member)
	return ""
}
