package main

// The bank QA (uebersetzungen/test/qa-bank/run.py) against this app with a stand-in router and
// PII service – the runner's own logic, not the models. Runs only when BRAIN_UE_QA_PYTHON names a
// Python with PyMuPDF (the real run is on the test machines against the M4):
//
//	BRAIN_UE_QA_PYTHON=…/venv/bin/python BRAIN_SETUP_NO_AGENT=1 go test -run TestQABank -v .

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type qaFakePII struct {
	mu        sync.Mutex
	values    map[string]string // value -> type
	decided   map[string]string // value -> confirmed | false_positive (remembered)
	sessions  map[string]map[string]string
	reviews   map[string]*qaReview
	n         int
	sentClear []string
}

type qaReview struct {
	session  string
	items    []map[string]any
	created  time.Time
	attended bool
	state    string
	decision map[int]string
	def      string
}

func (f *qaFakePII) token(session, value string) string {
	vault := f.sessions[session]
	if vault == nil {
		vault = map[string]string{}
		f.sessions[session] = vault
	}
	for t, v := range vault {
		if v == value {
			return t
		}
	}
	t := fmt.Sprintf("[[%s_%d]]", f.values[value], len(vault)+1)
	vault[t] = value
	return t
}

func (f *qaFakePII) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		path := r.URL.Path
		reply := func(v any) { data, _ := json.Marshal(v); w.Write(data) }
		switch {
		case path == "/v1/anonymize":
			session := body["session_id"].(string)
			interactive, _ := body["interactive"].(bool)
			var texts []string
			var pending []string
			for _, raw := range body["items"].([]any) {
				text := raw.(map[string]any)["text"].(string)
				if strings.Contains(strings.ToLower(text), "streng vertraulich") {
					reply(map[string]any{"texts": []string{}, "confidential": []map[string]string{{"marker": "STRENG VERTRAULICH"}}})
					return
				}
				texts = append(texts, text)
				for v := range f.values {
					if strings.Contains(text, v) && f.decided[v] == "" && f.decided[session+"|"+v] == "" {
						pending = append(pending, v)
					}
				}
			}
			sort.Strings(pending)
			if interactive && len(pending) > 0 {
				f.n++
				id := fmt.Sprintf("rv%d", f.n)
				rv := &qaReview{session: session, created: time.Now(), state: "open"}
				for i, v := range pending {
					rv.items = append(rv.items, map[string]any{"index": i + 1, "entity_type": f.values[v], "text": v})
				}
				f.reviews[id] = rv
				reply(map[string]any{"texts": texts, "review": map[string]any{"id": id, "count": len(pending)}})
				return
			}
			// longest first, so a name inside a longer value stays whole
			keys := make([]string, 0, len(f.values))
			for v := range f.values {
				keys = append(keys, v)
			}
			sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
			for i, text := range texts {
				for _, v := range keys {
					if f.decided[v] == "false_positive" || f.decided[session+"|"+v] == "false_positive" {
						continue
					}
					if strings.Contains(text, v) {
						text = strings.ReplaceAll(text, v, f.token(session, v))
					}
				}
				texts[i] = text
			}
			reply(map[string]any{"texts": texts})
		case strings.HasSuffix(path, "/attend"):
			rv := f.reviews[strings.Split(path, "/")[3]]
			if rv == nil || rv.state != "open" {
				w.WriteHeader(404)
				return
			}
			rv.attended = true
			reply(map[string]any{"id": strings.Split(path, "/")[3], "session_id": rv.session, "items": rv.items})
		case strings.HasSuffix(path, "/resolve"):
			rv := f.reviews[strings.Split(path, "/")[3]]
			if rv == nil {
				w.WriteHeader(404)
				return
			}
			rv.state = "resolved"
			decision := map[int]string{}
			for _, d := range body["decisions"].([]any) {
				m := d.(map[string]any)
				decision[int(m["index"].(float64))] = m["decision"].(string)
			}
			for _, it := range rv.items {
				d := decision[it["index"].(int)]
				if d == "" {
					d = body["default"].(string)
				}
				f.decided[it["text"].(string)] = d
			}
			reply(map[string]any{"ok": true})
		case strings.HasSuffix(path, "/wait"):
			rv := f.reviews[strings.Split(path, "/")[3]]
			if rv == nil {
				reply(map[string]string{"status": "not_found"})
				return
			}
			if rv.state == "open" && !rv.attended && time.Since(rv.created) > 2*time.Second {
				rv.state = "unattended"
			}
			if rv.state == "open" {
				f.mu.Unlock()
				time.Sleep(300 * time.Millisecond)
				f.mu.Lock()
				reply(map[string]string{"status": "waiting"})
				return
			}
			reply(map[string]string{"status": rv.state})
		case strings.HasSuffix(path, "/tokens"):
			session := strings.Split(path, "/")[3]
			out := map[string]string{}
			for t, v := range f.sessions[session] {
				out[t] = v
			}
			reply(map[string]any{"tokens": out})
		case path == "/v1/decisions/reset-matching":
			q, _ := body["q"].(string)
			if q == "" {
				w.WriteHeader(400)
				return
			}
			for v := range f.decided {
				if strings.Contains(v, q) {
					delete(f.decided, v)
				}
			}
			reply(map[string]any{"reset": 1, "kept": 0})
		default:
			w.WriteHeader(404)
		}
	})
}

func qaRouter() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[
				{"id":"apple-translate","is_local":true,"capabilities":["translate"]},
				{"id":"apple-fm-system","is_local":true,"capabilities":["chat"],"max_context":8192},
				{"id":"qwen3.6-35b-a3b:16gb","is_local":true,"capabilities":["chat","tools"],"max_context":131072},
				{"id":"apple-vision-ocr","is_local":true},
				{"id":"whisper-large-v3-turbo","is_local":true},
				{"id":"deepseek/deepseek-v4.1-flash","is_local":false,"capabilities":["chat","tools"]}]}`)
		case "/v1/chat/completions":
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Content any `json:"content"`
				} `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			out := ""
			if body.Model == "apple-vision-ocr" {
				out = "# Antrag auf Kontoeröffnung\n\nName des Kontoinhabers: Erika Musterfrau\n\nKontoart: Girokonto mit Kontokorrentkredit"
			} else {
				system, _ := body.Messages[0].Content.(string)
				user, _ := body.Messages[len(body.Messages)-1].Content.(string)
				switch {
				case strings.HasPrefix(system, "to=de"):
					out = qaEach(user, "de")
				case strings.HasPrefix(system, "to="):
					out = qaEach(user, "en")
				case strings.HasPrefix(system, "Bestimme die Sprache"):
					out = "de"
				case strings.HasPrefix(system, "Überarbeite"):
					out = "Sehr geehrter Herr Beispiel, " + user
				case strings.Contains(system, "ins Deutsch") && strings.Contains(system, "vertraut"):
					out = strings.Replace(qaEach(user, "de"), "für Sie", "für dich", -1)
				case strings.Contains(system, "ins Deutsch"):
					out = qaEach(user, "de")
				default:
					out = qaEach(user, "en")
				}
			}
			data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": out}}}})
			w.Write(data)
		case "/v1/audio/transcriptions":
			io.WriteString(w, `{"text":"Guten Tag, hier ist Max Beispiel. Es geht um Ihren Kontokorrentkredit und den Sollzins.","language":"de"}`)
		default:
			w.WriteHeader(404)
		}
	})
}

// qaEach: a stand-in translation – the facts, marks and placeholders of each line kept, the words
// those of the target language.
var qaKeep = regexp.MustCompile(`\[\[[A-Z_]+_\d+\]\]|\[\[[ZNG]\d+\]\]|⟦/?\d+⟧|[A-Z]{2}\d{2}(?: ?\d{4}){4} ?\d{2}|\b[A-Z]{4}DE[A-Z0-9]{5}\b|\d[\d.,]*\d|[A-Z]{2,3}-\d{4}-\d{3,5}`)

func qaEach(text, to string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		kept := strings.Join(qaKeep.FindAllString(l, -1), " ")
		if to == "de" {
			lines[i] = "Der Text für Sie und die Bank " + kept
		} else {
			lines[i] = "The text for you and the bank " + kept
		}
	}
	return strings.Join(lines, "\n")
}

func TestQABank(t *testing.T) {
	py := os.Getenv("BRAIN_UE_QA_PYTHON")
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("BRAIN_UE_QA_PYTHON is not set")
	}
	home := t.TempDir()
	e := &env{home: home, base: filepath.Join(home, "base"), configDirOverride: filepath.Join(home, "xdg", "opencode"),
		out: io.Discard, log: io.Discard, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
	cfg := e.configDir()
	os.MkdirAll(cfg, 0o700)
	os.MkdirAll(e.base, 0o700)
	router := httptest.NewServer(qaRouter())
	defer router.Close()
	var cases struct {
		Bank        string   `json:"bank"`
		Persoenlich []string `json:"persoenlich"`
	}
	data, _ := os.ReadFile(filepath.Join("..", "uebersetzungen", "test", "qa-bank", "faelle.json"))
	json.Unmarshal(data, &cases)
	pii := &qaFakePII{values: map[string]string{cases.Bank: "ORGANIZATION"}, decided: map[string]string{},
		sessions: map[string]map[string]string{}, reviews: map[string]*qaReview{}}
	for _, v := range cases.Persoenlich {
		pii.values[v] = "WERT"
	}
	vault := httptest.NewServer(pii.handler())
	defer vault.Close()
	os.WriteFile(filepath.Join(cfg, "llmrouter.url"), []byte(router.URL+"/v1\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "llmrouter.key"), []byte("geheim\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "piivault.url"), []byte(vault.URL+"\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "nutzer.key"), []byte("nutzer\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "opencode.json"), []byte(`{"plugin": [["opencode4brain", {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"}]],
	  "provider": {"llmrouter": {"options": {"baseURL": "{file:llmrouter.url}", "apiKey": "{file:llmrouter.key}"},
	    "models": {"canto-4": {"id": "qwen3.6-35b-a3b:16gb", "name": "Canto 4 (Lokal)"},
	               "rhapsody-4.1": {"id": "deepseek/deepseek-v4.1-flash", "name": "Rhapsody 4.1 (Standard)"}}}}}`), 0o600)
	// the skill as the plugin installs it, and its Python
	scripts, _ := filepath.Abs(filepath.Join("..", "uebersetzungen", "skills", "uebersetzen", "scripts"))
	os.MkdirAll(filepath.Join(e.uSkillDir(), "scripts"), 0o755)
	entries, _ := os.ReadDir(scripts)
	for _, en := range entries {
		if strings.HasSuffix(en.Name(), ".py") {
			b, _ := os.ReadFile(filepath.Join(scripts, en.Name()))
			os.WriteFile(filepath.Join(e.uSkillDir(), "scripts", en.Name()), b, 0o644)
		}
	}
	wrapper := filepath.Join(e.uEnvDir(), "venv", "bin", "python")
	os.MkdirAll(filepath.Dir(wrapper), 0o755)
	os.WriteFile(wrapper, []byte("#!/bin/sh\nexec "+py+" \"$@\"\n"), 0o755)
	uModels = uModelsCache{}
	a, err := newAppServer(e)
	if err != nil {
		t.Fatal(err)
	}
	lock, _ := json.Marshal(appLock{PID: os.Getpid(), Port: a.port, Token: a.token})
	os.WriteFile(e.appLockFile(), lock, 0o600)
	cmd := exec.Command(py, filepath.Join("..", "uebersetzungen", "test", "qa-bank", "run.py"),
		"--lokal-modell", "apple-translate", "--lokal-modell", "canto-4", "--lokal-modell", "rhapsody-4.1",
		"--cloud", "rhapsody-4.1", "--aus", filepath.Join(home, "aus"))
	cmd.Env = append(os.Environ(), "BRAIN_SETUP_HOME="+e.base, "XDG_CONFIG_HOME="+filepath.Join(home, "xdg"), "UEBERSETZEN_OCR=router")
	out, _ := cmd.CombinedOutput()
	text := string(out)
	t.Log(text)
	if strings.Contains(text, a.token) || strings.Contains(text, "geheim") || strings.Contains(text, "nutzer\n") {
		t.Fatal("a key or the token was printed")
	}
	for _, want := range []string{
		"Modell rhapsody-4.1 lokal                      FEHLER", // a cloud model is never taken as local
		"Zahlen, Daten, IBAN, BIC de→en                 ok",
		"Beschwerdeantwort formell                      ok",
		"Kundenanfrage en→de Sie                        ok",
		"Kundenanfrage en→de du                         ok",
		"Dauerauftrag.pdf                               ok",
		"Cloud: alles schützen                          ok",
		"Cloud: ein Wert ist kein PII                   ok",
		"Cloud: Streng vertraulich abgelehnt            ok",
		"Cloud: verlorener Platzhalter → Fehler         ok",
		"Cloud-Dokument: maskiert und zurück            ok",
		"Sprachnachricht                                ok",
		"Darlehensvertrag.docx                          ok",
		"Preisverzeichnis.xlsx                          ok",
		"Kreditrisiko.pptx                              ok",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing in the table: %q", want)
		}
	}
	// canto-4 is a name from opencode.json for a local router model
	if !regexp.MustCompile(`ok\s+Kundenbrief Sollzins de→en\s+[\d.]+ s\s+canto-4`).MatchString(text) {
		t.Error("canto-4 not used as a local model")
	}
	if _, err := os.Stat(filepath.Join(e.uDir(), "qa-protokoll")); err == nil {
		t.Error("the QA record stays switched on")
	}
}
