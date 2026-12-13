package main

// Sharing evaluations (app_board_central.go, step 4.6b): the checks before handing in and
// approving, the data a runner keeps for the router, and the central states on a device – with a
// stand-in router, the stand-ins for ansichten.py and wiki.py, no network.

import (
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
)

// shareRouter: a stand-in router that records the calls; files: central run → data file.
type shareRouter struct {
	mu     sync.Mutex
	calls  []string
	bodies map[string]string
	runs   string
	files  map[string]string
	manage string
}

func newShareRouter(t *testing.T) (*shareRouter, *httptest.Server) {
	f := &shareRouter{bodies: map[string]string{}, files: map[string]string{}, runs: `{"runs": []}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		f.bodies[r.Method+" "+r.URL.Path] = string(body)
		switch {
		case r.URL.Path == "/v1/agents/submissions":
			w.WriteHeader(201)
			fmt.Fprint(w, `{"id": 9}`)
		case r.URL.Path == "/v1/agents/manage":
			fmt.Fprint(w, f.manage)
		case r.URL.Path == "/v1/agents/central/runs":
			fmt.Fprint(w, f.runs)
		case strings.HasPrefix(r.URL.Path, "/v1/agents/central/runs/") && strings.HasSuffix(r.URL.Path, "/file"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/agents/central/runs/"), "/file")
			data, ok := f.files[id]
			if !ok {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error": "Keine Datei"}`)
				return
			}
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''daten.json")
			fmt.Fprint(w, data)
		case r.URL.Path == "/v1/runner/runs":
			fmt.Fprint(w, `{"run_id": 7}`)
		default:
			fmt.Fprint(w, `{"ok": true}`)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *shareRouter) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

// shareDevice: a device with the stand-in router, the plugin's stand-in and two collections –
// »Meine Notizen« (private) and »Kreditakten« (team).
func shareDevice(t *testing.T) (*device, *env, *shareRouter) {
	t.Helper()
	needPython(t)
	d := newDevice(t)
	f, srv := newShareRouter(t)
	d.setUp(srv.URL)
	installFakeAnsichten(d)
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	d.write(`[{"name": "Meine Notizen", "path": "/x/n"}, {"name": "Kreditakten", "path": "/x/k", "scope": "team"},
	 {"name": "Laufwerk", "path": "/x/l", "scope": "shared"}]`, "fake", "wikis")
	return d, d.env(), f
}

func proxy(t *testing.T, a *appServer, method, path string, body any) (int, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	raw, _ := json.Marshal(routerRequest{Method: method, Path: path, Body: data})
	w := httptest.NewRecorder()
	a.routerProxy(w, raw)
	return w.Code, w.Body.String()
}

func submission(collections ...string) map[string]any {
	def := boardAgent()
	def.Knowledge = &agentKnowledge{Collections: collections, Only: true}
	return map[string]any{"scope": "team:3", "definition": def, "note": ""}
}

// Handing in: a private collection, a missing one and a broken page are refused here and never
// reach the router; a team collection or a share passes.
func TestShareRefusesPrivateCollectionsAndBrokenPages(t *testing.T) {
	_, e, f := shareDevice(t)
	a := &appServer{base: e}

	code, body := proxy(t, a, "POST", "/submissions", submission("Kreditakten", "Meine Notizen"))
	if code != 400 || !strings.Contains(body, "Die Sammlung „Meine Notizen“ sehen andere nicht.") || strings.Contains(body, "Kreditakten") {
		t.Fatalf("private: %d %s", code, body)
	}
	if f.called("POST /v1/agents/submissions") {
		t.Fatal("a refused evaluation reached the router")
	}
	if code, body = proxy(t, a, "POST", "/submissions", submission("Gibt es nicht")); code != 400 || !strings.Contains(body, "„Gibt es nicht“ ist nicht verfügbar") {
		t.Errorf("missing: %d %s", code, body)
	}
	broken := submission()
	def := boardAgent()
	def.Board = json.RawMessage(`{"board": 1, "kaputt": true}`)
	broken["definition"] = def
	if code, body = proxy(t, a, "POST", "/submissions", broken); code != 400 || !strings.Contains(body, "Die Seite der KI-Applikation ist fehlerhaft.") {
		t.Errorf("broken page: %d %s", code, body)
	}
	if f.called("POST /v1/agents/submissions") {
		t.Fatal("a refused evaluation reached the router")
	}

	if code, body = proxy(t, a, "POST", "/submissions", submission("Kreditakten", "Laufwerk")); code != 201 {
		t.Fatalf("valid: %d %s", code, body)
	}
	if got := f.bodies["POST /v1/agents/submissions"]; !strings.Contains(got, `"Kreditakten"`) || !strings.Contains(got, `"board":1`) {
		t.Errorf("handed in: %s", got)
	}
	// Other agents are not checked.
	text := map[string]any{"scope": "team:3", "definition": specialAgent{ID: "brief", Name: "Brief", Prompt: "p", Output: agentOutput{Type: "text"},
		Knowledge: &agentKnowledge{Collections: []string{"Meine Notizen"}}}}
	if code, _ = proxy(t, a, "POST", "/submissions", text); code != 201 {
		t.Errorf("a text agent: %d", code)
	}
}

// Approving: the steward's device checks what was handed in (private here → refused; a
// collection the steward does not have is no reason).
func TestShareApproveChecksTheSubmission(t *testing.T) {
	_, e, f := shareDevice(t)
	a := &appServer{base: e}
	sub := func(colls string) string {
		def := boardAgent()
		data, _ := json.Marshal(def)
		return fmt.Sprintf(`{"submissions": [{"id": 5, "definition": %s}]}`,
			strings.Replace(string(data), `"output"`, `"knowledge": {"collections": [`+colls+`]}, "output"`, 1))
	}
	f.manage = sub(`"Meine Notizen"`)
	code, body := proxy(t, a, "POST", "/manage/submissions/5/approve", map[string]string{"category": "x"})
	if code != 400 || !strings.Contains(body, "sehen andere nicht") || f.called("POST /v1/agents/manage/submissions/5/approve") {
		t.Fatalf("private: %d %s", code, body)
	}
	f.manage = sub(`"Nur im Team 7"`)
	if code, body = proxy(t, a, "POST", "/manage/submissions/5/approve", map[string]string{"category": "x"}); code != 200 ||
		!f.called("POST /v1/agents/manage/submissions/5/approve") {
		t.Fatalf("not here: %d %s", code, body)
	}
}

// The review: the page with the data of the newest try of that id here, none before.
func TestShareReviewShowsTheNewestTry(t *testing.T) {
	_, e, _ := shareDevice(t)
	a := &appServer{base: e}
	get := func(id string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/board/review?id="+id, nil)
		if !a.boardShareGet(w, "board/review", r.URL.Query()) {
			t.Fatal("not answered")
		}
		return w.Code, w.Body.String()
	}
	if code, body := get("kredite"); code != 200 || !strings.Contains(body, `"data":null`) {
		t.Errorf("no try: %d %s", code, body)
	}
	e.saveBoardState(agentRun{ID: "ses_try", Agent: "kredite", Draft: true}, []byte(`{"antraege": [{"kunde": "Huber"}]}`))
	if code, body := get("kredite"); code != 200 || !strings.Contains(body, "Huber") {
		t.Errorf("try: %d %s", code, body)
	}
	if code, _ := get("../x"); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

// A runner keeps the checked data of a central evaluation as the run's file daten.json and tells
// the router so; the result server hands it out with the secret.
func TestRunnerKeepsTheDataOfACentralEvaluation(t *testing.T) {
	needPython(t)
	d := newDevice(t)
	var mu sync.Mutex
	var reports []map[string]any
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/runner/runs" {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			reports = append(reports, body)
			mu.Unlock()
			fmt.Fprint(w, `{"run_id": 7}`)
			return
		}
		fmt.Fprint(w, `{"ok": true}`)
	}))
	defer router.Close()
	d.setUp(router.URL)
	installFakeAnsichten(d)
	d.write(fakeAnsichtenEval, ".config", "opencode", "skills", "brain-ansichten", "scripts", "ansichten.py")
	e := d.env()
	def := boardAgent()
	def.Fetch, def.Scope, def.Version = fetchGood, "team:3", 2

	run := e.runCentral(centralAgent{specialAgent: def}, nil, "manual", 7)
	if run.State != "done" {
		t.Fatalf("run: %+v", run)
	}
	mu.Lock()
	last := reports[len(reports)-1]
	mu.Unlock()
	key, _ := last["run_key"].(string)
	if last["has_file"] != true || last["file_name"] != "daten.json" || last["run_id"] != float64(7) || !strings.HasPrefix(key, boardFetchPrefix) {
		t.Fatalf("report: %v", last)
	}
	data, err := os.ReadFile(filepath.Join(e.resultsDir(), key, "daten.json"))
	if err != nil || !strings.Contains(string(data), "Huber") {
		t.Fatalf("daten.json: %s %v", data, err)
	}
	if strings.Contains(d.read(".brain-setup", "runs.json"), key) {
		t.Error("a central run went into the device's own history")
	}
	r := &centralRunner{e: e, secret: "s3cret"}
	req := httptest.NewRequest("GET", "/results/"+key+"/file", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	w := httptest.NewRecorder()
	r.result(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Huber") || !strings.Contains(w.Header().Get("Content-Disposition"), "daten.json") {
		t.Errorf("file: %d %s", w.Code, w.Body.String())
	}

	// A program that fails: no file.
	def.Fetch = fetchFails
	run = e.runCentral(centralAgent{specialAgent: def}, nil, "manual", 8)
	mu.Lock()
	last = reports[len(reports)-1]
	mu.Unlock()
	if run.State != "failed" || last["has_file"] != false || last["state"] != "failed" {
		t.Errorf("failed: %+v %v", run, last)
	}

	// Without a program: the run with the model writes daten.json; the same file goes to the router.
	def.Fetch = ""
	work := filepath.Join(e.boardFolder("kredite"), "arbeit")
	d.write(`{"antraege": [{"kunde": "Modell", "betrag": 3}]}`, "fake", "daten.json")
	d.write("#!/bin/sh\ncp \"$HOME/fake/daten.json\" '"+filepath.Join(work, "daten.json")+"'\n", "fake", "on-prompt")
	run = e.runCentral(centralAgent{specialAgent: def}, nil, "manual", 9)
	mu.Lock()
	last = reports[len(reports)-1]
	mu.Unlock()
	if run.State != "done" || last["has_file"] != true || last["run_key"] != "ses_run" {
		t.Fatalf("with the model: %+v %v", run, last)
	}
	if data, _ := os.ReadFile(filepath.Join(e.resultsDir(), "ses_run", "daten.json")); !strings.Contains(string(data), "Modell") {
		t.Errorf("daten.json with the model: %s", data)
	}
}

// writeRouterBoard: the router gave this user the evaluation kredite (team).
func writeRouterBoard(d *device) {
	def := boardAgent()
	def.Scope, def.Version = "team:3", 2
	data, _ := json.Marshal(agentsData{Agents: []specialAgent{def}})
	d.write(string(data), ".config", "opencode", agentsFile)
}

// A device: the central runs of an evaluation it has, the data of the newest finished ones
// fetched and kept as states; the tile moves to »Zentral«; data that do not fit are named, not
// fetched again; »Aktualisieren« fetches nothing twice.
func TestCentralEvaluationOnTheDevice(t *testing.T) {
	d, e, f := shareDevice(t)
	writeRouterBoard(d)
	a := &appServer{base: e}
	f.runs = `{"runs": [
	 {"id": 12, "agent_id": "kredite", "state": "running", "started": "2026-12-06T09:00:00Z"},
	 {"id": 11, "agent_id": "kredite", "state": "done", "started": "2026-12-06T08:00:00Z", "finished": "2026-12-06T08:00:30Z", "has_file": true, "file_name": "daten.json"},
	 {"id": 10, "agent_id": "kredite", "state": "done", "started": "2026-12-05T08:00:00Z", "finished": "2026-12-05T08:00:30Z", "has_file": true, "file_name": "daten.json"},
	 {"id": 3, "agent_id": "anderer", "state": "done", "has_file": true, "file_name": "bericht.docx"}]}`
	f.files["11"] = `{"antraege": [{"kunde": "Neu", "betrag": 2}]}`
	f.files["10"] = `{"antraege": [{"kunde": "Alt", "betrag": 1}]}`

	changed, err := e.syncCentralBoards()
	if err != nil || !changed {
		t.Fatalf("sync: %v %v", changed, err)
	}
	states := e.boardStates("central:kredite")
	if len(states) != 2 || states[0].Run != "zentral-11" || states[1].Run != "zentral-10" {
		t.Fatalf("states: %+v", states)
	}
	if !strings.HasPrefix(e.boardFolder("central:kredite"), filepath.Join(e.base, "auswertungen", "central_kredite")) {
		t.Errorf("folder: %s", e.boardFolder("central:kredite"))
	}

	view := a.boardsView()
	cards := view["boards"].([]boardCard)
	if len(cards) != 1 || cards[0].Key != "central:kredite" || cards[0].Scope != "central" || !cards[0].Running || cards[0].At == nil {
		t.Fatalf("tiles: %+v", cards)
	}
	page, err := a.boardView("central:kredite", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if s := page["state"].(*boardState); !strings.Contains(string(s.Data), "Neu") || !strings.Contains(string(page["previous"].(json.RawMessage)), "Alt") {
		t.Errorf("page: %+v", page)
	}
	if page["running"] != true || page["central"] != true {
		t.Errorf("page: %+v", page)
	}
	if _, err := a.boardView("central:kredite", states[1].ID, false); err != nil {
		t.Errorf("an earlier state: %v", err)
	}

	// Again: nothing new to fetch.
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	if changed, err := e.syncCentralBoards(); err != nil || changed || f.called("GET /v1/agents/central/runs/11/file") {
		t.Errorf("again: %v %v", changed, err)
	}

	// The run ends with data that do not fit: the newest state stays, the reason shows.
	f.runs = strings.Replace(f.runs, `{"id": 12, "agent_id": "kredite", "state": "running", "started": "2026-12-06T09:00:00Z"}`,
		`{"id": 12, "agent_id": "kredite", "state": "done", "started": "2026-12-06T09:00:00Z", "finished": "2026-12-06T09:01:00Z", "has_file": true, "file_name": "daten.json"}`, 1)
	f.files["12"] = `{"anträge": []}`
	if changed, err := e.syncCentralBoards(); err != nil || !changed {
		t.Fatalf("sync: %v %v", changed, err)
	}
	page, _ = a.boardView("central:kredite", "", false)
	if !strings.Contains(fmt.Sprint(page["error"]), "passen nicht zur Seite") || page["running"] != false || len(e.boardStates("central:kredite")) != 2 {
		t.Errorf("bad data: %+v", page)
	}
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	e.syncCentralBoards()
	if f.called("GET /v1/agents/central/runs/12/file") {
		t.Error("data that did not fit were fetched again")
	}

	// The window's route.
	w := httptest.NewRecorder()
	a.centralBoardSync(w)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "changed") {
		t.Errorf("route: %d %s", w.Code, w.Body.String())
	}
}

// Without central runs the tiles stay as they are.
func TestCentralNothingWithoutRuns(t *testing.T) {
	d, e, _ := shareDevice(t)
	writeRouterBoard(d)
	a := &appServer{base: e}
	if _, err := e.syncCentralBoards(); err != nil {
		t.Fatal(err)
	}
	cards := a.boardsView()["boards"].([]boardCard)
	if len(cards) != 1 || cards[0].Key != "kredite" || cards[0].Scope != "team:3" {
		t.Errorf("tiles: %+v", cards)
	}
	if _, err := a.boardView("central:kredite", "", false); err != nil {
		t.Errorf("view without data: %v", err)
	}
}

// A private collection named only in the capabilities (contract 2.2) is refused as well.
func TestShareRefusesAPrivateCollectionInTheCapabilities(t *testing.T) {
	_, e, _ := shareDevice(t)
	a := &appServer{base: e}
	def := boardAgent()
	def.Capabilities = &agentCapabilities{Knowledge: []string{"Meine Notizen"}}
	code, body := proxy(t, a, "POST", "/submissions", map[string]any{"scope": "team:3", "definition": def, "note": ""})
	if code != 400 || !strings.Contains(body, "Die Sammlung „Meine Notizen“ sehen andere nicht.") {
		t.Fatalf("capabilities: %d %s", code, body)
	}
	def.Capabilities = &agentCapabilities{Knowledge: []string{"Kreditakten"}}
	if code, body = proxy(t, a, "POST", "/submissions", map[string]any{"scope": "team:3", "definition": def, "note": ""}); code != 201 {
		t.Errorf("a team collection: %d %s", code, body)
	}
}
