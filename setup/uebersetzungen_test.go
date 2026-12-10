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
	apple   []string // instructions to Apple Translation (to=…, from=…)
	bodies  []map[string]any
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
			raw, _ := io.ReadAll(r.Body)
			json.Unmarshal(raw, &body)
			var all map[string]any
			json.Unmarshal(raw, &all)
			f.mu.Lock()
			f.calls = append(f.calls, body.Model)
			f.bodies = append(f.bodies, all)
			f.mu.Unlock()
			system, user := body.Messages[0]["content"], body.Messages[1]["content"]
			out := ""
			if strings.Contains(user, "STURZ") && !strings.HasPrefix(system, "Bestimme") { // no model can translate this piece
				w.WriteHeader(500)
				io.WriteString(w, `{"error":{"code":"translate_error","message":"boom"}}`)
				return
			}
			if strings.HasPrefix(system, "to=") {
				f.mu.Lock()
				f.apple = append(f.apple, system)
				f.mu.Unlock()
				if strings.Contains(user, "Kaputt") {
					w.WriteHeader(500)
					io.WriteString(w, `{"error":{"code":"translate_error","message":"notInstalled"}}`)
					return
				}
				if strings.Contains(user, "VERDREHT") { // Apple Translation spells a placeholder its own way
					user = strings.ReplaceAll(user, "[[D1]]", "[[D9]]")
					user = strings.ReplaceAll(user, "15.02.2027", "02/15/2027") // and writes a date its way
				}
				var lines []string
				for _, l := range strings.Split(user, "\n") {
					lines = append(lines, "["+strings.Fields(strings.TrimPrefix(system, "to="))[0]+"] "+l)
				}
				out = strings.Join(lines, "\n")
				if strings.Contains(user, "LÜCKE") { // Apple Translation cuts the text short
					out += " [...]"
				}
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
				if strings.HasPrefix(user, uContextLead) && strings.HasSuffix(user, "ECHOZELLE") { // translates the context, not the cell
					out = uContextText + "Cell in the spreadsheet \"account maintenance\"; title \"price list\"; column \"service\""
				}
				if strings.Contains(user, "ANSCHRIFT") { // Apple's guardrails
					w.WriteHeader(400)
					io.WriteString(w, `{"error":{"message":"The model's safety guardrails were triggered.","type":"api_error","code":"api_error"}}`)
					return
				}
				if strings.Contains(user, "ZAHLWEG") && body.Model == "apple-fm-system" { // a model that drops a number
					out = strings.ReplaceAll(strings.ReplaceAll(out, "[[D1]]", ""), "15.02.2027", "")
				}
				if strings.Contains(user, "VERLIEREN") { // a model that drops a placeholder
					out = uToken.ReplaceAllString(strings.ReplaceAll(out, "31.03.2027", "Ende März"), "jemand")
				}
				told := strings.Contains(system, "Achtung:") // one more try, told what was wrong
				if strings.Contains(user, "LÜCKE") && !told {
					out += " [...]"
				}
				if strings.Contains(user, "STUR") { // canto-4 keeps »Sie«; only a rewrite helps
					out = "Können Sie mir helfen? STUR"
					if strings.HasPrefix(system, "Schreibe den deutschen Text so um") {
						out = strings.ReplaceAll(user, "Können Sie", "Kannst du")
					}
				}
				if strings.Contains(user, "ZWEIMAL") { // the first rewrite still keeps »Sie« (acceptance beta 96)
					out = "Vielen Dank für Ihre Anfrage. Bitte unterschreiben Sie. ZWEIMAL"
					if strings.HasPrefix(system, "Schreibe den deutschen Text so um") && strings.Contains(system, "Achtung:") {
						out = "Danke für deine Anfrage. Bitte unterschreibe. ZWEIMAL"
					}
				}
				if strings.Contains(user, "ANREDE") { // canto-4 wrote »Sie« although »du« was asked for
					out = map[bool]string{false: "Können Sie mir helfen? ANREDE", true: "Kannst du mir helfen? ANREDE"}[told]
				}
				if strings.Contains(user, "HALB") { // the language model translates what Apple Translation left German
					out = "The account maintenance HALB is free."
				}
				if strings.Contains(user, "Nochmals") { // Apple's model: a new typo, also when told
					out = strings.ReplaceAll(out, "Nochmals", "Nochmalmals")
				}
				if strings.Contains(user, "ECKIG") { // canto-4 writes the marks in ASCII
					out = strings.NewReplacer("⟦/", "[/", "⟦", "[", "⟧", "]").Replace(out)
				}
			}
			if strings.Contains(user, "BLEIBT") && strings.HasPrefix(body.Model, "apple") { // Apple's models give the piece back as it was
				out = user
				if i := strings.LastIndex(user, "\n"); i >= 0 {
					out = user[i+1:]
				}
			}
			if strings.Contains(user, "APPLEBRICHT") && strings.HasPrefix(body.Model, "apple") { // Apple's models break every placeholder and the date
				out = "The rate applies until the end of March."
			}
			if strings.Contains(user, "KLAMMERREST") && strings.HasPrefix(body.Model, "apple") { // Apple's models leave »[ ]« before a number
				out = strings.ReplaceAll(uShieldTokenRE.ReplaceAllStringFunc(out, func(t string) string { return "[ ]" + t }), "3,85", "[ ]3,85")
			}
			if strings.Contains(user, "KLAMMERMARKE") && strings.HasPrefix(body.Model, "apple") { // brackets around the marks of a bold run (beta 89, case 22)
				out = strings.NewReplacer("⟦2⟧", "[⟦2⟧]", "⟦/2⟧", "[⟦/2⟧ ]").Replace(out)
			}
			if strings.Contains(user, "MARKELEER") && strings.HasPrefix(body.Model, "apple") { // the marks of a bold run as »[ ]«
				out = strings.NewReplacer("⟦2⟧", "[ ]", "⟦/2⟧", "[ ]").Replace(out)
			}
			if strings.Contains(user, "APPLESCHEITERT") && strings.HasPrefix(body.Model, "apple") { // Apple's models refuse the piece outright
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"The model's safety guardrails were triggered.","type":"api_error","code":"api_error"}}`)
				return
			}
			data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": out}}}})
			w.Write(data)
		case "/v1/audio/transcriptions":
			// speech never goes to the router (decision of 08.12.2026)
			f.mu.Lock()
			f.calls = append(f.calls, "transcriptions")
			f.mu.Unlock()
			w.WriteHeader(404)
		default:
			w.WriteHeader(404)
		}
	})
}

func uTestEnv(t *testing.T) (*env, *uFakeRouter) {
	t.Helper()
	// the stand-in models answer with the text they got: words of the original stay
	uSourceCheck = false
	t.Cleanup(func() { uSourceCheck = true })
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
	os.WriteFile(e.configFile(), []byte(`{"provider": {"llmrouter": {"models": {"canto-4": {"id": "qwen3.6-35b-a3b:16gb", "name": "Canto 4"}, "rhapsody-4.1": {"id": "deepseek-v4", "name": "Rhapsody 4.1"}}}}}`), 0o600)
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

// Apple Translation without the language (or taking a piece for another one): the language model
// translates it; only when that fails too the job says so in plain words.
func TestUebersetzungenMissingLanguagePackInPlainWords(t *testing.T) {
	e, _ := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Kaputt", To: "ja"})
	if j.State != "done" || j.Result != "LLM: Kaputt" {
		t.Fatalf("%+v", j)
	}
	for raw, want := range map[string]string{
		`{"error":{"code":"translate_error","message":"notInstalled"}}`:              "Diese Sprache ist für die Übersetzung noch nicht eingerichtet.",
		`{"error":{"code":"translate_error","message":"unsupportedSourceLanguage"}}`: "Die Sprache dieser Stelle hat das Modell nicht erkannt.",
		`{"error":{"message":"boom"}}`:                                               "Das Modell konnte diesen Text nicht übersetzen.",
	} {
		err := uProblem(500, []byte(raw))
		if err.Error() != want || uTechnical(err) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, status := range []int{502, 503, 504, 429} {
		if err := uProblem(status, []byte(`{}`)); !uTechnical(err) || strings.Contains(err.Error(), "(") {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestUebersetzungenAudio(t *testing.T) {
	e, router := uTestEnv(t)
	file := filepath.Join(e.home, "memo.m4a")
	os.WriteFile(file, []byte("ton"), 0o600)
	// no speech recognition on this device: a plain sentence, the router is not asked
	uEngineHook = func(*env, uSettings) *uEngine { return nil }
	t.Cleanup(func() { uEngineHook = nil })
	j := uRunJob(t, e, uRequest{Kind: "audio", File: file, To: "en", Translate: true})
	if j.State != "failed" || j.Error != uNoSpeech || strings.Contains(strings.Join(router.calls, ","), "transcriptions") {
		t.Fatalf("%+v %v", j, router.calls)
	}
	uEngineHook = nil
	uFakeEngine(t)
	j = uRunJob(t, e, uRequest{Kind: "audio", File: file, To: "en", Translate: true})
	if j.State != "done" || j.Input != "Hallo Welt" || j.From != "de" || j.Result != "[en] Hallo Welt" || len(j.Segments) != 1 {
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

// The language of a document is recognised once and given for every piece (Apple Translation took a
// German paragraph for Czech); a piece no model can do stays as it was, the rest is translated.
func TestUebersetzungenDocumentOneLanguageAndGaps(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, f := uTestEnv(t)
	src := filepath.Join(e.home, "Brief.docx")
	body := ""
	for _, p := range []string{"Erster Absatz", "STURZ hier", "Dritter Absatz", "Vierter Absatz", "Fünfter Absatz"} {
		body += `<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`
	}
	uWriteZip(t, src, map[string]string{"[Content_Types].xml": "<Types/>",
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>` + body + `</w:body></w:document>`})
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, To: "en"})
	if j.State != "done" || j.From != "de" || !j.Detected || j.Note != "Diese Stelle ist noch in der Originalsprache: „STURZ hier“." {
		t.Fatalf("%+v", j)
	}
	doc := uReadZip(t, j.Output, "word/document.xml")
	if !strings.Contains(doc, "<w:t>STURZ hier</w:t>") || !strings.Contains(doc, "<w:t>[en] Fünfter Absatz</w:t>") {
		t.Fatal(doc)
	}
	for _, s := range f.apple {
		if !strings.Contains(s, "from=de") {
			t.Fatalf("no source language: %q", s)
		}
	}
	// a technical failure stops the document; its message has no status code
	if err := uProblem(503, nil); !uTechnical(err) || strings.ContainsAny(err.Error(), "0123456789") {
		t.Fatal(err)
	}
}

// A local language model other than Apple's answers without thinking and with a limit; a cloud model
// and Apple's get neither.
func TestUebersetzungenChatBody(t *testing.T) {
	e, _ := uTestEnv(t)
	msgs := []map[string]string{{"role": "system", "content": "x"}, {"role": "user", "content": strings.Repeat("a", 300)}}
	b := e.uChatBody("qwen3.6-35b-a3b:16gb", msgs)
	if kw, _ := b["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] != false || b["max_tokens"] != 301*2/3+512 {
		t.Fatalf("%+v", b)
	}
	for _, m := range []string{"apple-fm-system", "deepseek-v4", "apple-translate"} {
		if b := e.uChatBody(m, msgs); b["chat_template_kwargs"] != nil || b["max_tokens"] != nil {
			t.Fatalf("%s: %+v", m, b)
		}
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
