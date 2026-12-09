package main

import (
	"bufio"
	"encoding/json"
	"fmt"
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

// uFakePII: the PII service – »Anna Huber« is a person; the first interactive call asks the user.
type uFakePII struct {
	mu      sync.Mutex
	calls   int
	reviews int
	waits   int
	autos   int
}

func (f *uFakePII) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer nutzer" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/v1/anonymize":
			var body struct {
				Session     string `json:"session_id"`
				Interactive bool   `json:"interactive"`
				Auto        bool   `json:"auto"`
				Items       []struct {
					Text string `json:"text"`
				} `json:"items"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if !strings.HasPrefix(body.Session, "uebersetzung-") {
				w.WriteHeader(400)
				return
			}
			out := map[string]any{}
			texts := []string{}
			for _, it := range body.Items {
				if strings.Contains(it.Text, "STRENG VERTRAULICH") {
					out["confidential"] = []map[string]string{{"marker": "STRENG VERTRAULICH"}}
				}
				texts = append(texts, strings.ReplaceAll(strings.ReplaceAll(it.Text, "Anna Huber", "[[PERSON_1]]"), "anna@firma.at", "[[EMAIL_ADDRESS_1]]"))
			}
			out["texts"] = texts
			f.mu.Lock()
			if body.Auto {
				f.autos++
			}
			f.mu.Unlock()
			if body.Interactive {
				f.mu.Lock()
				f.reviews++
				f.mu.Unlock()
				out["review"] = map[string]any{"id": "rv1", "count": 1}
			}
			data, _ := json.Marshal(out)
			w.Write(data)
		case r.URL.Path == "/v1/review/rv1/wait":
			f.mu.Lock()
			f.waits++
			status := "waiting"
			if f.waits > 1 {
				status = "resolved"
			}
			f.mu.Unlock()
			fmt.Fprintf(w, `{"status":%q}`, status)
		case strings.HasSuffix(r.URL.Path, "/tokens"):
			io.WriteString(w, `{"tokens":{"[[PERSON_1]]":"Anna Huber","[[EMAIL_ADDRESS_1]]":"anna@firma.at"}}`)
		default:
			w.WriteHeader(404)
		}
	})
}

func uWithPII(t *testing.T, e *env) *uFakePII {
	f := &uFakePII{}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	cfg := e.configDir()
	os.WriteFile(filepath.Join(cfg, "opencode.json"), []byte(`{"plugin": [["opencode4brain", {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"}]], "provider": {"llmrouter": {"models": {"canto-4": {"id": "qwen3.6-35b-a3b:16gb", "name": "Canto 4 (Lokal)"}, "rhapsody-4.1": {"id": "deepseek-v4", "name": "Rhapsody 4.1"}}}}}`), 0o600)
	os.WriteFile(filepath.Join(cfg, "piivault.url"), []byte(srv.URL+"\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "nutzer.key"), []byte("nutzer\n"), 0o600)
	return f
}

func TestUebersetzungenCloudMasksAndPutsTheValuesBack(t *testing.T) {
	e, router := uTestEnv(t)
	pii := uWithPII(t, e)
	var notices []reviewNotice
	j, err := e.uNewJob(uRequest{Kind: "text", Text: "Frau Anna Huber (anna@firma.at) kommt morgen.", To: "en", Where: "cloud"})
	if err != nil {
		t.Fatal(err)
	}
	j = e.uRunWith(j, func() {}, func(n reviewNotice) { notices = append(notices, n) })
	if j.State != "done" || j.Model != "rhapsody-4.1" || j.Where != "cloud" {
		t.Fatalf("%+v", j)
	}
	// The cloud model saw only placeholders, was told to keep them, and the user reads the real values.
	sent := router.systems[len(router.systems)-1]
	if !strings.Contains(sent, "[[PERSON_1]]") || !strings.Contains(sent, "Platzhalter") {
		t.Fatalf("instruction: %s", sent)
	}
	if j.Result != "LLM: Frau Anna Huber (anna@firma.at) kommt morgen." {
		t.Fatalf("result %q", j.Result)
	}
	// The review was shown in the window for this job, and the job waited for it.
	if len(notices) != 1 || notices[0].ReviewID != "rv1" || notices[0].SessionID != "uebersetzung-"+j.ID || pii.waits < 2 {
		t.Fatalf("notices %+v waits %d", notices, pii.waits)
	}
}

// »Automatisch schützen« in the settings of Übersetzungen: nobody is asked, the job does not wait.
func TestUebersetzungenCloudAutomaticAsksNobody(t *testing.T) {
	e, _ := uTestEnv(t)
	pii := uWithPII(t, e)
	s := e.uLoadSettings()
	s.PIIAuto = true
	if err := e.uSaveSettings(s); err != nil {
		t.Fatal(err)
	}
	var notices []reviewNotice
	j, err := e.uNewJob(uRequest{Kind: "text", Text: "Frau Anna Huber kommt morgen.", To: "en", Where: "cloud"})
	if err != nil {
		t.Fatal(err)
	}
	j = e.uRunWith(j, func() {}, func(n reviewNotice) { notices = append(notices, n) })
	if j.State != "done" || j.Result != "LLM: Frau Anna Huber kommt morgen." {
		t.Fatalf("%+v", j)
	}
	if len(notices) != 0 || pii.reviews != 0 || pii.waits != 0 || pii.autos == 0 {
		t.Fatalf("notices %+v reviews %d waits %d autos %d", notices, pii.reviews, pii.waits, pii.autos)
	}
}

func TestUebersetzungenCloudLostPlaceholderIsAnError(t *testing.T) {
	e, _ := uTestEnv(t)
	uWithPII(t, e)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "VERLIEREN: Anna Huber", To: "en", Where: "cloud"})
	if j.State != "failed" || !strings.Contains(j.Error, "nicht unverändert") || strings.Contains(j.Result, "jemand") {
		t.Fatalf("%+v", j)
	}
}

func TestUebersetzungenCloudOnlyWithProtection(t *testing.T) {
	e, router := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Anna Huber", To: "en", Where: "cloud"})
	if j.State != "failed" || !strings.Contains(j.Error, "PII-Schutz") || strings.Contains(strings.Join(router.calls, ","), "deepseek") {
		t.Fatalf("%+v calls %v", j, router.calls)
	}
	// Without the protection no cloud model is offered.
	view := (&appServer{base: e}).uebersetzungenView(true)
	if len(view["cloud_models"].([]uModel)) != 0 {
		t.Fatalf("%+v", view["cloud_models"])
	}
	uWithPII(t, e)
	view = (&appServer{base: e}).uebersetzungenView(true)
	if c := view["cloud_models"].([]uModel); len(c) != 1 || c[0].ID != "rhapsody-4.1" || c[0].Name != "Rhapsody 4.1" {
		t.Fatalf("%+v", c)
	}
	// Strictly confidential stays here.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "STRENG VERTRAULICH: Anna Huber", To: "en", Where: "cloud"})
	if j.State != "failed" || !strings.Contains(j.Error, "Streng vertraulich") || strings.Contains(strings.Join(router.calls, ","), "deepseek") {
		t.Fatalf("%+v", j)
	}
}

func TestUebersetzungenLocalNeverAsksThePIIService(t *testing.T) {
	e, router := uTestEnv(t)
	pii := uWithPII(t, e)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Frau Anna Huber kommt.", To: "en"})
	if j.State != "done" || j.Result != "[en] Frau Anna Huber kommt." || pii.calls != 0 {
		t.Fatalf("%+v pii calls %d", j, pii.calls)
	}
	for _, m := range router.calls {
		if m == "deepseek-v4" {
			t.Fatal("cloud model called")
		}
	}
}

func TestUebersetzungenCloudDocumentOneReview(t *testing.T) {
	e, _ := uTestEnv(t)
	pii := uWithPII(t, e)
	if _, err := e.wikiPython(); err != nil {
		t.Skip("no python")
	}
	file := filepath.Join(e.home, "brief.txt")
	os.WriteFile(file, []byte("Sehr geehrte Anna Huber,\n\nbitte antworten Sie an anna@firma.at.\n"), 0o600)
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: file, To: "en", Where: "cloud"})
	if j.State != "done" {
		t.Fatalf("%+v", j)
	}
	data, _ := os.ReadFile(j.Output)
	if !strings.Contains(string(data), "Anna Huber") || !strings.Contains(string(data), "anna@firma.at") || strings.Contains(string(data), "[[") {
		t.Fatalf("%s", data)
	}
	if pii.reviews != 1 {
		t.Fatalf("reviews %d", pii.reviews)
	}
}

// ---- the engine: a stand-in process ----------------------------------------------------------

// TestUHelperEngine is the stand-in speech engine (run as a child process of the tests).
func TestUHelperEngine(t *testing.T) {
	if os.Getenv("GO_UE_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	say := func(v any) { data, _ := json.Marshal(v); fmt.Println(string(data)) }
	switch args[0] {
	case "datei":
		if strings.Contains(args[1], "lang") {
			time.Sleep(60 * time.Second)
		}
		fmt.Fprintln(os.Stderr, "fortschritt 1.0 2.0")
		say(map[string]any{"event": "bereit"})
		say(map[string]any{"event": "fertig", "text": "Hallo Welt", "sprache": "de", "segments": []uSeg{{0, 2, "Hallo Welt"}}})
	case "live":
		say(map[string]any{"event": "bereit"})
		r := bufio.NewReader(os.Stdin)
		total := 0
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			total += n
			if total >= 3200 && n > 0 {
				say(map[string]any{"event": "vorlaeufig", "segments": []uSeg{{0, 1, "Guten"}}})
			}
			if err != nil {
				break
			}
		}
		say(map[string]any{"event": "text", "segments": []uSeg{{0, 1, fmt.Sprintf("Guten Morgen %d", total)}}})
		say(map[string]any{"event": "fertig", "text": fmt.Sprintf("Guten Morgen %d", total), "sprache": "de", "segments": []uSeg{{0, 1, "Guten Morgen"}}})
	}
	os.Exit(0)
}

func uFakeEngine(t *testing.T) *[]int {
	t.Setenv("GO_UE_HELPER", "1")
	var pids []int
	var mu sync.Mutex
	uEngineHook = func(*env, uSettings) *uEngine {
		return &uEngine{argv: []string{os.Args[0], "-test.run=^TestUHelperEngine$", "--"}, model: "modell"}
	}
	uStarted = func(pid int) { mu.Lock(); pids = append(pids, pid); mu.Unlock() }
	t.Cleanup(func() { uEngineHook, uStarted = nil, nil })
	return &pids
}

func uNoProcessLeft(t *testing.T, pids []int) {
	t.Helper()
	if len(pids) == 0 {
		t.Fatal("no process was started")
	}
	for _, pid := range pids {
		if processAlive(pid) {
			t.Fatalf("process %d still runs", pid)
		}
	}
}

func TestUebersetzungenAudioOnTheDeviceLeavesNoProcess(t *testing.T) {
	e, router := uTestEnv(t)
	pids := uFakeEngine(t)
	file := filepath.Join(e.home, "memo.wav")
	os.WriteFile(file, []byte("ton"), 0o600)
	j := uRunJob(t, e, uRequest{Kind: "audio", File: file})
	if j.State != "done" || j.Input != "Hallo Welt" || j.From != "de" || j.Progress != 0.5 {
		t.Fatalf("%+v", j)
	}
	for _, m := range router.calls {
		if strings.HasPrefix(m, "whisper") {
			t.Fatal("the M4 was asked")
		}
	}
	uNoProcessLeft(t, *pids)
	// The old choice »the company's server« is gone: still on this device.
	e.uSaveSettings(uSettings{Target: "de", AudioEngine: "m4"})
	j = uRunJob(t, e, uRequest{Kind: "audio", File: file})
	if j.State != "done" || j.Input != "Hallo Welt" {
		t.Fatalf("%+v", j)
	}
}

func TestUebersetzungenCancelEndsTheProcess(t *testing.T) {
	e, _ := uTestEnv(t)
	pids := uFakeEngine(t)
	file := filepath.Join(e.home, "lang.wav")
	os.WriteFile(file, []byte("ton"), 0o600)
	j, err := e.uNewJob(uRequest{Kind: "audio", File: file})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan uJob)
	go func() { done <- e.uRun(j, func() {}) }()
	for i := 0; i < 100 && len(*pids) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !uCancel(j.ID) {
		t.Fatal("not running")
	}
	select {
	case j = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not end the job")
	}
	if j.State != "cancelled" {
		t.Fatalf("%+v", j)
	}
	uNoProcessLeft(t, *pids)
}

func TestUebersetzungenLiveRecording(t *testing.T) {
	e, _ := uTestEnv(t)
	pids := uFakeEngine(t)
	a := &appServer{base: e}
	rec := httptest.NewRecorder()
	if !a.uebersetzungenLive(rec, "uebersetzungen/live/start", uRequest{From: "de"}) || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var j uJob
	json.Unmarshal(rec.Body.Bytes(), &j)
	if len(*pids) != 1 {
		t.Fatal("the engine was not started at once")
	}
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest("POST", "/api/uebersetzungen/live/chunk?id="+j.ID, strings.NewReader(strings.Repeat("\x00\x01", 1600)))
		rec = httptest.NewRecorder()
		a.uebersetzungenChunk(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	a.uebersetzungenLive(httptest.NewRecorder(), "uebersetzungen/live/stop", uRequest{ID: j.ID})
	var got uJob
	for i := 0; i < 100; i++ {
		got, _ = e.uFind(j.ID)
		if got.State == "done" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got.State != "done" || got.Input != "Guten Morgen 9600" || got.Pending != "" {
		t.Fatalf("%+v", got)
	}
	// The sound is kept as a WAV file of 16 kHz mono with its true length.
	data, _ := os.ReadFile(got.File)
	if len(data) != 44+9600 || string(data[:4]) != "RIFF" || uint32(data[40])|uint32(data[41])<<8 != 9600 {
		t.Fatalf("wav %d bytes", len(data))
	}
	uNoProcessLeft(t, *pids)
	// A piece after the end is refused.
	rec = httptest.NewRecorder()
	a.uebersetzungenChunk(rec, httptest.NewRequest("POST", "/api/uebersetzungen/live/chunk?id="+j.ID, strings.NewReader("xx")))
	if rec.Code == 200 {
		t.Fatal("piece after the end taken")
	}
}
