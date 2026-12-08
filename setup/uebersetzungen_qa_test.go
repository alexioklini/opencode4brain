package main

// The acceptance cases of »Übersetzungen« (abnahme/uebersetzungen, run by abnahme/abnahme.py)
// against this app with a stand-in router and PII service – the cases' own logic, not the models,
// so that a broken case is found before the test VMs. Runs only when BRAIN_UE_QA_PYTHON names a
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
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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
		case path == "/v1/decisions" && r.Method == http.MethodGet:
			reply(map[string]any{"items": []any{}, "total": len(f.decided)})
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

// qaFault makes the stand-in router fail on purpose (the diagnosis' self-test): "400" answers
// every model call with 400, "langsam" waits 8 s first; qaSeen keeps the X-Request-Id it got.
var qaFault, qaSeen atomic.Value

func qaRouter() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Request-Id"); id != "" {
			qaSeen.Store(id)
		}
		if r.URL.Path != "/v1/models" {
			switch f, _ := qaFault.Load().(string); f {
			case "400":
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"invalid request: stand-in refuses","type":"invalid_request_error","code":"invalid"}}`)
				return
			case "langsam":
				time.Sleep(8 * time.Second)
			}
		}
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
				// The checks read the written translation through this same OCR: the stand-in page
				// the app writes is far smaller than the scanned original, so it reads as English.
				if raw, _ := json.Marshal(body.Messages); len(raw) < 100_000 {
					out = "# Application to open an account\n\nName of the account holder: Erika Musterfrau\n\nAccount type: current account with overdraft facility"
				}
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
var qaKeep = regexp.MustCompile(`\[\[[A-Z_]+_\d+\]\]|\[\[[ZNGDBP]\d+\]\]|⟦/?\d+⟧|[A-Z]{2}\d{2}(?: ?\d{4}){4} ?\d{2}|\b[A-Z]{4}DE[A-Z0-9]{5}\b|\d[\d.,]*\d|[A-Z]{2,3}-\d{4}-\d{3,5}`)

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
	data, _ := os.ReadFile(filepath.Join("..", "abnahme", "uebersetzungen", "daten", "bank.json"))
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
	logFile, _ := os.OpenFile(filepath.Join(e.base, "log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	defer logFile.Close()
	a.base.log = logFile // the cases' reports take the app's lines about their job
	aus := filepath.Join(home, "aus")
	abnahme := func(args ...string) (string, int) {
		cmd := exec.Command(py, append([]string{filepath.Join("..", "abnahme", "abnahme.py")}, args...)...)
		cmd.Env = append(os.Environ(), "BRAIN_SETUP_HOME="+e.base, "XDG_CONFIG_HOME="+filepath.Join(home, "xdg"), "UEBERSETZEN_OCR=router", "ABNAHME_OHNE_BILD=1")
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	// every case once (no window here), as on a VM one after the other
	text, _ := abnahme("--alle", "uebersetzungen", "--ohne", "fenster", "--aus", aus)
	t.Log(text)
	if strings.Contains(text, a.token) || strings.Contains(text, "geheim") || strings.Contains(text, "nutzer\n") {
		t.Fatal("a key or the token was printed")
	}
	var list struct {
		Faelle []struct {
			ID       string   `json:"id"`
			Requires []string `json:"requires"`
			Code     string   `json:"code"`
		} `json:"faelle"`
	}
	data, _ = os.ReadFile(filepath.Join("..", "abnahme", "uebersetzungen", "faelle.json"))
	if err := json.Unmarshal(data, &list); err != nil || len(list.Faelle) < 30 {
		t.Fatalf("faelle.json: %v", err)
	}
	// The picture of a scan has no text layer the stand-in can read back in the result's language.
	standIn := map[string]bool{"doc-kontoeroeffnung-scan-png-apple": true, "doc-kontoeroeffnung-scan-png-canto4": true}
	for _, c := range list.Faelle {
		if c.Code == "gui" { // operated in the window by abnahme-gui; its guest part below
			continue
		}
		var res struct {
			OK      bool     `json:"ok"`
			Skipped string   `json:"skipped"`
			Reasons []string `json:"reasons"`
			Files   []string `json:"files"`
		}
		raw, err := os.ReadFile(filepath.Join(aus, "uebersetzungen", c.ID, "result.json"))
		if err != nil || json.Unmarshal(raw, &res) != nil {
			t.Errorf("%s: no result.json", c.ID)
			continue
		}
		if !slices.Contains(res.Files, "report.txt") {
			t.Errorf("%s: no report.txt", c.ID)
		}
		if slices.Contains(c.Requires, "fenster") {
			if res.Skipped == "" {
				t.Errorf("%s: not skipped without a window", c.ID)
			}
			continue
		}
		if !res.OK && !standIn[c.ID] {
			t.Errorf("%s: %v", c.ID, res.Reasons)
		}
	}
	// A GUI case's guest part: --vorbereite puts the file into the shared folder and remembers the
	// jobs, the window (here: the same request the page sends) starts one, --pruefe checks that job.
	t.Setenv("ABNAHME_GAST_ORDNER", filepath.Join(home, "abn"))
	if out, code := abnahme("--fall", "uebersetzungen/gui-text-apple", "--aus", aus); code != 1 || !strings.Contains(out, "GUI-Fall") {
		t.Errorf("--fall runs a GUI case: %d %s", code, out)
	}
	if out, code := abnahme("--vorbereite", "uebersetzungen/gui-dokument-xlsx", "--aus", aus); code != 0 {
		t.Fatalf("--vorbereite: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, "abn", "Preisverzeichnis.xlsx")); err != nil {
		t.Error("the file is not in the shared folder")
	}
	window := func(req map[string]any) {
		body, _ := json.Marshal(map[string]any{"ue": req})
		r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/uebersetzungen/start", a.port), strings.NewReader(string(body)))
		r.Header.Set("X-Token", a.token)
		res, err := http.DefaultClient.Do(r)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("start: %v %v", err, res)
		}
		res.Body.Close()
	}
	window(map[string]any{"kind": "dokument", "file": filepath.Join(home, "abn", "Preisverzeichnis.xlsx"), "to": "en"})
	guiOut, guiCode := abnahme("--pruefe", "uebersetzungen/gui-dokument-xlsx", "--aus", aus)
	if guiCode != 0 || !strings.Contains(guiOut, "Auftrag aus dem Fenster") || !strings.HasSuffix(strings.TrimSpace(guiOut), "ERGEBNIS: ok") {
		t.Errorf("--pruefe: %d\n%s", guiCode, guiOut)
	}
	if _, err := os.Stat(filepath.Join(aus, "uebersetzungen", "gui-dokument-xlsx", "pruefung", "diagnose", "app-log.txt")); err != nil {
		t.Error("no diagnosis for the GUI case")
	}
	abnahme("--vorbereite", "uebersetzungen/gui-text-apple", "--aus", aus)
	guiOut, guiCode = abnahme("--pruefe", "uebersetzungen/gui-text-apple", "--aus", aus) // the window started nothing
	if guiCode != 1 || !strings.Contains(guiOut, "das Fenster hat keinen Auftrag gestartet") {
		t.Errorf("--pruefe without a job: %d\n%s", guiCode, guiOut)
	}
	// one case alone: its report has the steps, the result, the app's lines and the last line
	one, code := abnahme("--fall", "uebersetzungen/cloud-pii-alles-schuetzen", "--aus", aus)
	report, _ := os.ReadFile(filepath.Join(aus, "uebersetzungen", "cloud-pii-alles-schuetzen", "report.txt"))
	for _, want := range []string{"Schritt 1/6: Vorbereitung", "Schritt 2/6: Fall", "Schritt 6/6: Ergebnis", "Anfrage gesendet", "Auftrag 2", "Rückfrage:", "Antwort ", "An die Cloud gesendet", "Antwort des Routers 1",
		"Ergebnis:", "Protokoll der App", "Übersetzungen 2", "fertig – Modell rhapsody-4.1", "ERGEBNIS: ok"} {
		if !strings.Contains(string(report), want) {
			t.Errorf("report without %q:\n%s", want, report)
		}
	}
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(one), "ERGEBNIS: ok") {
		t.Errorf("exit %d:\n%s", code, one)
	}
	if strings.Contains(string(report), a.token) {
		t.Fatal("the token is in a report")
	}
	// a document case puts the result beside its copy
	if _, err := os.Stat(filepath.Join(aus, "uebersetzungen", "doc-darlehensvertrag-canto4", "Darlehensvertrag (Englisch).docx")); err != nil {
		t.Error("the document's result is not in the case's folder")
	}
	// Every case leaves its diagnosis; a forced failure names its component and first error line.
	for _, f := range []string{"versionen.json", "system.json", "app-log.txt", "auftraege.json", "aufrufe.txt", "einstellungen.json", "schritte.json", "zusammenfassung.txt", "cloud-gesendet.json"} {
		if _, err := os.Stat(filepath.Join(aus, "uebersetzungen", "cloud-pii-alles-schuetzen", "diagnose", f)); err != nil {
			t.Errorf("no diagnose/%s", f)
		}
	}
	if id, _ := qaSeen.Load().(string); !strings.HasPrefix(id, "abn-") {
		t.Errorf("the router got no correlation id: %q", id)
	}
	appLog, _ := os.ReadFile(filepath.Join(aus, "uebersetzungen", "cloud-pii-alles-schuetzen", "diagnose", "app-log.txt"))
	if !strings.Contains(string(appLog), "[abn-cloud-pii-alles-schuetzen-2]") {
		t.Errorf("the app's lines carry no correlation id:\n%s", appLog)
	}
	type forcedResult struct {
		OK        bool   `json:"ok"`
		Component string `json:"component"`
		First     string `json:"first_error"`
	}
	forced := func(id string, env ...string) forcedResult {
		var res forcedResult
		cmd := exec.Command(py, filepath.Join("..", "abnahme", "abnahme.py"), "--fall", "uebersetzungen/"+id, "--aus", aus)
		cmd.Env = append(append(os.Environ(), "BRAIN_SETUP_HOME="+e.base, "XDG_CONFIG_HOME="+filepath.Join(home, "xdg"), "UEBERSETZEN_OCR=router", "ABNAHME_OHNE_BILD=1"), env...)
		out, _ := cmd.CombinedOutput()
		raw, _ := os.ReadFile(filepath.Join(aus, "uebersetzungen", id, "result.json"))
		json.Unmarshal(raw, &res)
		if res.OK || !strings.Contains(string(out), "Diagnose:") || !strings.Contains(string(out), "Korrelations-ID: abn-"+id+"-2") {
			t.Errorf("%s: no diagnosis block:\n%s", id, out)
		}
		summary, _ := exec.Command(py, filepath.Join("..", "abnahme", "abnahme.py"), "--diagnose", "uebersetzungen/"+id, "--aus", aus).Output()
		if !strings.Contains(string(summary), "Komponente: "+res.Component) {
			t.Errorf("--diagnose: %s", summary)
		}
		return res
	}
	qaFault.Store("400")
	if r := forced("text-kundenbrief-sollzins-de-en-canto4"); r.Component != "router" || !strings.Contains(r.First, "400") || !strings.Contains(r.First, "stand-in refuses") {
		t.Errorf("router 400: %+v", r)
	}
	qaFault.Store("langsam")
	if r := forced("text-kundenbrief-sollzins-de-en-canto4", "ABNAHME_LIMIT_S=4"); r.Component != "timeout" || !strings.Contains(r.First, "letzter Fortschritt") {
		t.Errorf("timeout: %+v", r)
	}
	qaFault.Store("")
	time.Sleep(5 * time.Second) // the slow call of the timed-out job ends
	script := e.uScript()
	good, _ := os.ReadFile(script)
	os.WriteFile(script, []byte("import sys\nsys.stderr.write('Traceback (most recent call last):\\n  File \"x\", line 1\\nZeroDivisionError: division by zero\\n')\nsys.exit(1)\n"), 0o644)
	r := forced("doc-preisverzeichnis-apple")
	os.WriteFile(script, good, 0o644)
	if r.Component != "script" || !strings.Contains(r.First, "ZeroDivisionError: division by zero") {
		t.Errorf("script crash: %+v", r)
	}
	// an unknown case and an unknown area end with FEHLER
	if out, code := abnahme("--fall", "uebersetzungen/gibt-es-nicht"); code != 1 || !strings.Contains(out, "ERGEBNIS: FEHLER") {
		t.Errorf("%d %s", code, out)
	}
	if out, code := abnahme("--liste", "gibt-es-nicht"); code != 1 || !strings.Contains(out, "ERGEBNIS: FEHLER") {
		t.Errorf("%d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.uDir(), "qa-protokoll")); err == nil {
		t.Error("the QA record stays switched on")
	}
}
