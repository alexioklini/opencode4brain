package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const time10s = 10 * time.Second

// fixedClock: a clock at 03.12.2026 08:00 plus i minutes.
func fixedClock(i int) func() time.Time {
	at := time.Date(2026, 12, 3, 8, i, 0, 0, time.Local)
	return func() time.Time { return at }
}

// fakeAnsichten stands in for ansichten.py of the plugin opencode-ansichten: a page is fine with
// "board": 1 and without "kaputt"; its one dataset antraege has the columns kunde and betrag. Every
// call is a line in fake/ansichten-calls.
const fakeAnsichten = `import json, os, sys
D = os.path.join(os.environ["HOME"], "fake")
args = sys.argv[1:]
with open(os.path.join(D, "ansichten-calls"), "a") as f:
    f.write(json.dumps(args) + "\n")
INFO = {"datasets": {"antraege": {"kunde": "text", "betrag": "money"}}, "inline": [], "blocks": 2, "types": ["kpi", "table"]}
def out(ok, problems, info):
    print(json.dumps({"ok": ok, "problems": problems, "info": info}))
    sys.exit(0 if ok else 1)
page = json.load(open(args[1]))
if page.get("board") != 1 or "kaputt" in page:
    out(False, [{"code": "unknown-block", "detail": "kaputt", "at": "layout[0]"}], None)
if args[0] == "check":
    out(True, [], INFO)
try:
    data = json.load(open(args[2]))
except Exception:
    out(False, [{"code": "json-syntax", "detail": "x", "at": ""}], INFO)
problems = []
if "antraege" not in data:
    problems.append({"code": "missing-dataset", "detail": "antraege", "at": ""})
else:
    for i, row in enumerate(data["antraege"]):
        for k in row:
            if k not in INFO["datasets"]["antraege"]:
                problems.append({"code": "unknown-column", "detail": "antraege." + k, "at": "antraege[%d]" % i})
out(not problems, problems, INFO)
`

const testPage = `{"board": 1, "title": "Kreditanträge", "data": {"antraege": {"columns": {"kunde": "text", "betrag": "money"}}},
 "layout": [{"type": "kpi", "label": "Anträge", "value": "count(antraege)"}, {"type": "table", "data": "antraege"}]}`

func installFakeAnsichten(d *device) {
	d.write(fakeAnsichten, ".config", "opencode", "skills", "brain-ansichten", "scripts", "ansichten.py")
	d.write("function drawBoard(){}", ".config", "opencode", "skills", "brain-ansichten", "ui", "board.js")
	d.write(".bb{}", ".config", "opencode", "skills", "brain-ansichten", "ui", "board.css")
}

func needPython(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
}

func boardAgent() specialAgent {
	return specialAgent{ID: "kredite", Name: "Kreditanträge", Prompt: "Lies die Anträge aus der Excel-Datei.",
		Output: agentOutput{Type: "board"}, Board: json.RawMessage(testPage)}
}

// The definition: a page is required for output type board; knowledge defaults to »only these«.
func TestBoardDefinition(t *testing.T) {
	def := boardAgent()
	def.Board = nil
	if p := strings.Join(checkDefinition(def), " · "); !strings.Contains(p, "die Seite fehlt") {
		t.Errorf("no page: %q", p)
	}
	if p := checkDefinition(boardAgent()); len(p) != 0 {
		t.Errorf("with page: %v", p)
	}
	text := specialAgent{ID: "x", Name: "x", Prompt: "p", Output: agentOutput{Type: "text"}, Fetch: "print(1)"}
	if p := strings.Join(checkDefinition(text), " "); !strings.Contains(p, "nur bei KI-Applikationen") {
		t.Errorf("fetch without board: %q", p)
	}
	var k specialAgent
	json.Unmarshal([]byte(`{"knowledge": {"collections": ["Verträge"]}}`), &k)
	if k.Knowledge == nil || !k.Knowledge.Only || k.Knowledge.Collections[0] != "Verträge" {
		t.Errorf("knowledge: %+v", k.Knowledge)
	}
	json.Unmarshal([]byte(`{"knowledge": {"collections": [], "only": false}}`), &k)
	if k.Knowledge.Only {
		t.Error("only: false was lost")
	}
	// Fields pass through the file of own agents unchanged.
	def = boardAgent()
	def.Knowledge, def.Fetch = &agentKnowledge{Collections: []string{"Akten"}, Only: false}, "print(1)"
	data, _ := json.Marshal(def)
	var back specialAgent
	json.Unmarshal(data, &back)
	again, _ := json.Marshal(back)
	if string(again) != string(data) || back.Knowledge.Only || back.Fetch != "print(1)" {
		t.Errorf("round trip:\n%s", data)
	}
}

func TestBoardDataErrorInPlainWords(t *testing.T) {
	err := boardDataError([]boardIssue{{"missing-dataset", "antraege", ""}, {"bad-value", "antraege.betrag=x; erwartet Zahl", "antraege[0]"},
		{"unknown-column", "antraege.betrg", "antraege[1]"}, {"unknown-dataset", "zusatz", "zusatz"}})
	want := "Die Daten passen nicht zur Seite: „antraege“ fehlt; falscher Wert in „antraege.betrag“; Spalte „antraege.betrg“ gehört nicht dazu."
	if err.Error() != want {
		t.Errorf("got  %q\nwant %q", err, want)
	}
}

// Without the plugin: its own error, for the check as for a run.
func TestBoardWithoutPlugin(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	if _, _, _, err := e.boardCheck([]byte(testPage), nil); err != errBoardMissing {
		t.Errorf("check: %v", err)
	}
	if p := e.checkAgent(boardAgent()); !strings.Contains(strings.Join(p, " "), "Ansichten sind nicht installiert") {
		t.Errorf("live: %v", p)
	}
	if e.boardInstalled() {
		t.Error("installed without the plugin")
	}
}

// A run of an evaluation with a stand-in for opencode that writes daten.json: valid data become a
// state, data that do not fit make the run fail with the reason in plain words.
func TestBoardRunKeepsValidDataAndFailsOnBroken(t *testing.T) {
	needPython(t)
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	installFakeAnsichten(d)
	e := d.env()
	if _, err := e.saveLocalDraft(boardAgent(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive("kredite", ""); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(e.boardFolder("local:kredite"), "arbeit")
	write := func(data string) {
		d.write(data, "fake", "daten.json")
		d.write("#!/bin/sh\ncp \"$HOME/fake/daten.json\" '"+filepath.Join(work, "daten.json")+"'\n", "fake", "on-prompt")
	}

	write(`{"antraege": [{"kunde": "Huber", "betrag": 120000}]}`)
	d.expect(d.run("agents", "run", "local:kredite"), exitOK)
	states := e.boardStates("local:kredite")
	if len(states) != 1 || states[0].Run != "ses_run" || states[0].Version != 1 {
		t.Fatalf("states: %+v", states)
	}
	s, err := e.boardStateFile("local:kredite", states[0].ID)
	if err != nil || !strings.Contains(string(s.Data), "Huber") {
		t.Fatalf("state: %+v %v", s, err)
	}
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, filepath.Join(work, "daten.json")) || !strings.Contains(calls, "betrag (money)") {
		t.Errorf("the prompt does not say where the data go:\n%s", calls)
	}
	if !strings.Contains(calls, `"directory":"`+work+`"`) {
		t.Errorf("not in its own folder:\n%s", calls)
	}
	if exists(filepath.Join(work, boardPageFile)) {
		t.Error("the page beside the data stayed")
	}
	a := &appServer{base: e}
	view := a.boardsView()
	cards := view["boards"].([]boardCard)
	if !view["installed"].(bool) || len(cards) != 1 || cards[0].At == nil || cards[0].Error != "" {
		t.Fatalf("tiles: %+v", view)
	}

	write(`{"anträge": []}`)
	d.expect(d.run("agents", "run", "local:kredite"), exitProblem)
	runs := e.loadRuns()
	if runs[0].State != "failed" || runs[0].Error != "Die Daten passen nicht zur Seite: „antraege“ fehlt." {
		t.Fatalf("broken data: %+v", runs[0])
	}
	if n := len(e.boardStates("local:kredite")); n != 1 {
		t.Errorf("%d states after a failed run", n)
	}
	cards = a.boardsView()["boards"].([]boardCard)
	if cards[0].Error == "" || cards[0].At == nil {
		t.Errorf("tile after a failure: %+v", cards[0])
	}
	page, err := a.boardView("local:kredite", "", false)
	if err != nil || page["error"] == nil || page["state"] == nil {
		t.Errorf("page: %+v %v", page, err)
	}

	// No new file: the run did not deliver.
	os.Remove(d.path("fake", "on-prompt"))
	run, err := e.startSpecialAgent(boardAgent(), nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	os.Chtimes(filepath.Join(work, "daten.json"), run.Started.Add(-time10s), run.Started.Add(-time10s))
	if err := e.finishBoardRun(*run); err == nil || err.Error() != "Die Daten fehlen." {
		t.Errorf("no data: %v", err)
	}
}

// The states of an evaluation: newest first, at most boardKeep.
func TestBoardStatesAreLimited(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	for i := 0; i < boardKeep+5; i++ {
		run := agentRun{ID: "ses_" + strings.Repeat("x", i%3) + string(rune('a'+i%26)), Agent: "kredite"}
		e.now = fixedClock(i)
		if err := e.saveBoardState(run, []byte(`{"antraege": []}`)); err != nil {
			t.Fatal(err)
		}
	}
	list := e.boardStates("kredite")
	if len(list) != boardKeep || !list[0].At.After(list[1].At) {
		t.Errorf("%d states, first %v", len(list), list[0].At)
	}
	if _, err := e.boardStateFile("kredite", "../agents-local"); err == nil {
		t.Error("a path was read")
	}
}

// Knowledge of a run: back to the preset, the chosen ones on, with »only« the others off – before
// the task is sent. A collection that is missing stops the run before it starts.
func TestBoardRunSetsKnowledge(t *testing.T) {
	needPython(t)
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	d.write(`[{"name": "Verträge", "path": "/v"}, {"name": "Akten", "path": "/a"}]`, "fake", "wikis")
	e := d.env()
	def := specialAgent{ID: "frage", Name: "Frage", Prompt: "p", Output: agentOutput{Type: "text"},
		Knowledge: &agentKnowledge{Collections: []string{"Verträge"}, Only: true}}
	d.write("", "fake", "calls")
	if _, err := e.startSpecialAgent(def, nil, "manual"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(d.read("fake", "wiki-calls")), "\n") {
		var c []string
		json.Unmarshal([]byte(line), &c)
		if len(c) > 0 && c[0] == "chat" {
			got = append(got, strings.Join(c[5:], " "))
		} else if len(c) > 0 {
			got = append(got, c[0])
		}
	}
	want := []string{"list", "--reset --json", "--set Verträge --on --json", "--set Akten --off --json"}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Errorf("wiki calls\n got  %q\n want %q", got, want)
	}
	if !strings.Contains(d.read("fake", "wiki-calls"), `"--session", "ses_run"`) {
		t.Errorf("not for the run's session:\n%s", d.read("fake", "wiki-calls"))
	}
	if calls := d.read("fake", "calls"); strings.Index(calls, "session.create") > strings.Index(calls, "session.prompt") {
		t.Errorf("order:\n%s", calls)
	}

	// »Zusätzlich zu meinen«: nothing is switched off.
	os.Remove(d.path("fake", "wiki-calls"))
	def.Knowledge.Only = false
	e.startSpecialAgent(def, nil, "manual")
	if strings.Contains(d.read("fake", "wiki-calls"), "--off") {
		t.Errorf("switched off with only=false:\n%s", d.read("fake", "wiki-calls"))
	}

	def.Knowledge.Collections = []string{"Fehlt"}
	d.write("", "fake", "calls")
	if _, err := e.startSpecialAgent(def, nil, "manual"); err == nil || err.Error() != "Sammlung „Fehlt“ ist nicht verfügbar." {
		t.Errorf("missing collection: %v", err)
	}
	if strings.Contains(d.read("fake", "calls"), "session.create") {
		t.Error("a session was made for a run that cannot start")
	}
}

// /board/ serves exactly board.js and board.css of the installed plugin, nothing else.
func TestBoardRouteServesOnlyTheRenderer(t *testing.T) {
	d := newDevice(t)
	installFakeAnsichten(d)
	d.write("geheim", ".config", "opencode", "skills", "brain-ansichten", "ui", "other.js")
	e := d.env()
	a := &appServer{base: e}
	for path, want := range map[string]int{"/board/board.js": 200, "/board/board.css": 200, "/board/other.js": 404,
		"/board/../scripts/ansichten.py": 404, "/board/": 404, "/board/ui/board.js": 404, "/board/board.js/": 404} {
		rec := httptest.NewRecorder()
		a.boardFile(rec, httptest.NewRequest("GET", "http://x"+strings.Replace(path, "..", "%2e%2e", 1), nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
		if want == 200 && strings.Contains(rec.Body.String(), "geheim") {
			t.Errorf("%s: wrong file", path)
		}
	}
	rec := httptest.NewRecorder()
	a.boardFile(rec, httptest.NewRequest("GET", "http://x/board/board.js", nil))
	if rec.Body.String() != "function drawBoard(){}" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Errorf("board.js: %q %s", rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	a.boardFile(rec, httptest.NewRequest(http.MethodPost, "http://x/board/board.js", nil))
	if rec.Code != 404 {
		t.Errorf("POST: %d", rec.Code)
	}
}

// board-preview checks the draft's page and keeps the preview for the window.
func TestBoardPreviewFromTheCommandLine(t *testing.T) {
	needPython(t)
	d := newDevice(t)
	installFakeAnsichten(d)
	e := d.env()
	e.saveLocalDraft(boardAgent(), "")
	d.write(`{"antraege": [{"kunde": "Huber", "betrag": 1}]}`, "daten.json")
	d.expect(d.run("agents", "local", "board-preview", "kredite", "--data", d.path("daten.json")), exitOK)
	p := e.readBoardPreview()
	if p == nil || p.Key != "local:kredite" || !strings.Contains(string(p.Data), "Huber") {
		t.Fatalf("preview: %+v\n%s", p, d.out.String())
	}
	d.write(`{"x": []}`, "daten.json")
	d.expect(d.run("agents", "local", "board-preview", "kredite", "--data", d.path("daten.json")), exitProblem)
	if !strings.Contains(d.out.String(), "missing-dataset") {
		t.Errorf("problems for the LLM: %s", d.out.String())
	}
}

// Deleting an own KI-Applikation takes its states and finished runs with it; a new one under the
// same id starts empty (win-test, beta 133).
func TestDeletingAnOwnAppForgetsItsStatesAndRuns(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	if _, err := e.saveLocalDraft(boardAgent(), ""); err != nil {
		t.Fatal(err)
	}
	key := localPrefix + boardAgent().ID
	folder := e.boardFolder(key)
	os.MkdirAll(folder, 0o700)
	os.WriteFile(filepath.Join(folder, "stand.json"), []byte("{}"), 0o600)
	e.saveRun(agentRun{ID: "r1", Agent: key, State: "done", Started: time.Now()})
	e.saveRun(agentRun{ID: "r2", Agent: key, State: "running", Started: time.Now()})
	e.saveRun(agentRun{ID: "r3", Agent: "local:anderes", State: "done", Started: time.Now()})
	if err := e.deleteLocal(boardAgent().ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("states left: %v", err)
	}
	var ids []string
	for _, r := range e.loadRuns() {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "r2,r3" {
		t.Errorf("runs: %v", ids)
	}
}

// Syncs started side by side run one after the other (two at once created an automation twice).
func TestSyncLocalRunsOneAtATime(t *testing.T) {
	syncLocalMu.Lock()
	done := make(chan bool)
	go func() { syncLocalMu.Lock(); syncLocalMu.Unlock(); done <- true }()
	select {
	case <-done:
		t.Fatal("a second sync did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	syncLocalMu.Unlock()
	<-done
}
