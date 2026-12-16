package main

// Evaluations without a model (board_fetch.go): holen.py with stand-ins for Python programs, the
// plugin's ansichten.py and opencode – no network, no real app.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAnsichtenEval: the stand-in of board_plugin_test.go, which also works out count(antraege).
var fakeAnsichtenEval = strings.Replace(fakeAnsichten, `if args[0] == "check":`, `if args[0] == "eval":
    data = json.load(open(args[2]))
    if args[3] == "count(antraege)":
        print(json.dumps({"ok": True, "value": float(len(data["antraege"]))}))
        sys.exit(0)
    print(json.dumps({"ok": False, "error": "bad-expression"}))
    sys.exit(2)
if args[0] == "check":`, 1)

// Programs that stand in for holen.py.
const (
	fetchGood = `import json, os
json.dump({"antraege": [{"kunde": "Huber", "betrag": 120000}, {"kunde": "Maier", "betrag": 5}]}, open(os.environ["BRAIN_DATEN"], "w"))
`
	fetchBad = `import json, os
json.dump({"anträge": []}, open(os.environ["BRAIN_DATEN"], "w"))
`
	fetchSlow = `import os, time
open(os.environ["BRAIN_DATEN"], "w").write('{"antraege": [')
time.sleep(5)
`
	fetchFails = `import sys
print("kaputt", file=sys.stderr)
sys.exit(1)
`
)

// fetchDevice: a device with the stand-ins and the live evaluation kredite with the given program.
func fetchDevice(t *testing.T, fetch string) (*device, *env) {
	t.Helper()
	needPython(t)
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	installFakeAnsichten(d)
	d.write(fakeAnsichtenEval, ".config", "opencode", "skills", "brain-ansichten", "scripts", "ansichten.py")
	e := d.env()
	def := boardAgent()
	def.Fetch = fetch
	if _, err := e.saveLocalDraft(def, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive("kredite", ""); err != nil {
		t.Fatal(err)
	}
	d.write("", "fake", "calls")
	return d, e
}

func setFetch(t *testing.T, e *env, fetch string) {
	t.Helper()
	def := boardAgent()
	def.Fetch = fetch
	if _, err := e.saveLocalDraft(def, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive("kredite", ""); err != nil {
		t.Fatal(err)
	}
}

func tempFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, x := range entries {
		if strings.HasSuffix(x.Name(), ".tmp") {
			out = append(out, x.Name())
		}
	}
	return out
}

// A valid program: a state, daten.json in the working folder, no chat; broken output and a program
// that runs too long leave the state as it was and never take the file in between.
func TestBoardFetchValidInvalidAndTimeout(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	work := filepath.Join(e.boardFolder("local:kredite"), "arbeit")

	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitOK)
	states := e.boardStates("local:kredite")
	if len(states) != 1 || !strings.HasPrefix(states[0].Run, boardFetchPrefix) || states[0].Version != 1 {
		t.Fatalf("states: %+v", states)
	}
	if data := d.read(strings.TrimPrefix(filepath.Join(work, "daten.json"), d.home+"/")); !strings.Contains(data, "Huber") {
		t.Errorf("daten.json: %q", data)
	}
	if got := d.read(strings.TrimPrefix(filepath.Join(work, boardFetchFile), d.home+"/")); got != fetchGood {
		t.Errorf("holen.py: %q", got)
	}
	if calls := d.read("fake", "calls"); strings.Contains(calls, "session.create") || strings.Contains(calls, "session.prompt") {
		t.Errorf("a chat was made:\n%s", calls)
	}
	runs := e.loadRuns()
	if len(runs) != 1 || runs[0].State != "done" || !runs[0].Board || runs[0].SessionID != "" || runs[0].Trigger != "manual" {
		t.Fatalf("run: %+v", runs)
	}
	if e.readBoardMarker("local:kredite") != nil {
		t.Error("the marker stayed")
	}

	// Output that does not fit: failed, the state and daten.json stay.
	setFetch(t, e, fetchBad)
	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitProblem)
	runs = e.loadRuns()
	if runs[0].State != "failed" || runs[0].Error != "Die Daten passen nicht zur Seite: „antraege“ fehlt." {
		t.Fatalf("broken output: %+v", runs[0])
	}
	if n := len(e.boardStates("local:kredite")); n != 1 {
		t.Errorf("%d states after broken output", n)
	}
	if data := d.read(strings.TrimPrefix(filepath.Join(work, "daten.json"), d.home+"/")); !strings.Contains(data, "Huber") {
		t.Errorf("daten.json was replaced: %q", data)
	}
	if left := tempFiles(t, work); len(left) > 0 {
		t.Errorf("files in between left: %v", left)
	}
	a := &appServer{base: e}
	cards := a.boardsView()["boards"].([]boardCard)
	if cards[0].Error == "" || cards[0].At == nil {
		t.Errorf("tile after a failure: %+v", cards[0])
	}

	// Too long: stopped, the half-written file is not taken.
	saved := boardFetchTimeout
	boardFetchTimeout = time.Second
	t.Cleanup(func() { boardFetchTimeout = saved })
	setFetch(t, e, fetchSlow)
	e.setBoardFetchFails("local:kredite", 0) // one failure only: no run with the model here
	start := time.Now()
	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitProblem)
	if time.Since(start) > 4*time.Second {
		t.Errorf("not stopped in time: %v", time.Since(start))
	}
	runs = e.loadRuns()
	if runs[0].State != "failed" || !strings.Contains(runs[0].Error, "länger als 1 Sekunden") {
		t.Fatalf("too long: %+v", runs[0])
	}
	if data := d.read(strings.TrimPrefix(filepath.Join(work, "daten.json"), d.home+"/")); !strings.Contains(data, "Huber") {
		t.Errorf("half a file was taken: %q", data)
	}
	if left := tempFiles(t, work); len(left) > 0 {
		t.Errorf("files in between left: %v", left)
	}
	if calls := d.read("fake", "calls"); strings.Contains(calls, "session.create") {
		t.Errorf("a run with the model after failures of different programs? %s", calls)
	}
}

// Two failures in a row: the run with the model gets the data (its prompt is there); a success of
// the program counts the failures from naught again.
func TestBoardFetchFallsBackAfterTwoFailures(t *testing.T) {
	d, e := fetchDevice(t, fetchFails)
	work := filepath.Join(e.boardFolder("local:kredite"), "arbeit")
	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitProblem)
	if calls := d.read("fake", "calls"); strings.Contains(calls, "session.create") {
		t.Fatalf("a run with the model after one failure:\n%s", calls)
	}
	if runs := e.loadRuns(); runs[0].Error != "Das Programm ist fehlgeschlagen." {
		t.Errorf("reason: %+v", runs[0])
	}
	if log := d.read(strings.TrimPrefix(filepath.Join(e.boardFolder("local:kredite"), boardFetchLog), d.home+"/")); !strings.Contains(log, "kaputt") {
		t.Errorf("the program's words are not kept: %q", log)
	}

	d.write(`{"antraege": [{"kunde": "Huber", "betrag": 1}]}`, "fake", "daten.json")
	d.write("#!/bin/sh\ncp \"$HOME/fake/daten.json\" '"+filepath.Join(work, "daten.json")+"'\n", "fake", "on-prompt")
	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitOK)
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "session.create") || !strings.Contains(calls, "Lies die Anträge") {
		t.Fatalf("no run with the model after two failures:\n%s", calls)
	}
	states := e.boardStates("local:kredite")
	if len(states) != 1 || states[0].Run != "ses_run" {
		t.Fatalf("states: %+v", states)
	}
	runs := e.loadRuns()
	if runs[0].ID != "ses_run" || runs[0].State != "done" || runs[1].State != "failed" || runs[2].State != "failed" {
		t.Fatalf("runs: %+v", runs)
	}

	// Without a prompt nothing falls back.
	if e.boardFetchFails("local:kredite") != 2 {
		t.Errorf("fails: %d", e.boardFetchFails("local:kredite"))
	}
	def := boardAgent()
	def.Fetch, def.Prompt = fetchFails, ""
	if _, fallback, _ := e.boardFetch(def, boardFetchOptions{}); fallback {
		t.Error("a fallback without a prompt")
	}
	setFetch(t, e, fetchGood)
	d.expect(d.run("agents", "board-refresh", "local:kredite"), exitOK)
	if e.boardFetchFails("local:kredite") != 0 {
		t.Errorf("failures not reset: %d", e.boardFetchFails("local:kredite"))
	}
}

// »Nur melden, wenn« of an execution: over a limit the evaluation is reported (tile, run, menu)
// until it is opened; under it or with another comparison not.
func TestBoardFetchReportsOnlyWhenMet(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	x, err := e.saveExecution(localExecution{Agent: "local:kredite", Mode: "manual",
		Notify: &execNotify{Value: "count(antraege)", Label: "Anträge", Op: "over", Limit: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.saveExecution(localExecution{Agent: "local:kredite", Mode: "manual", Notify: &execNotify{Value: " ", Op: "neben"}}); err == nil ||
		!strings.Contains(err.Error(), "Kennzahl") || !strings.Contains(err.Error(), "„über“") {
		t.Errorf("incomplete notify: %v", err)
	}
	// »agents exec« of an evaluation with a program runs the program.
	d.expect(d.run("agents", "exec", x.ID), exitOK)
	runs := e.loadRuns()
	if runs[0].Reported != "Anträge über 1" || runs[0].Execution != x.ID || !strings.HasPrefix(runs[0].ID, boardFetchPrefix) {
		t.Fatalf("run: %+v", runs[0])
	}
	if !strings.Contains(d.out.String(), "gemeldet: Anträge über 1") {
		t.Errorf("output: %s", d.out.String())
	}
	a := &appServer{base: e}
	cards := a.boardsView()["boards"].([]boardCard)
	if cards[0].Reported != "Anträge über 1" {
		t.Errorf("tile: %+v", cards[0])
	}
	if names := e.boardReports(); len(names) != 1 || names[0] != "Kreditanträge" {
		t.Errorf("menu: %v", names)
	}
	view, err := a.boardView("local:kredite", "", false)
	if err != nil || view["reported"] != "Anträge über 1" {
		t.Errorf("page: %+v %v", view, err)
	}
	if e.boardReported("local:kredite") != nil || len(e.boardReports()) != 0 {
		t.Error("still reported after it was opened")
	}

	// Under 1: two rows are not under it.
	e.changeLocal(func(l *localData) error { l.execution(x.ID).Notify.Op = "under"; return nil })
	d.expect(d.run("agents", "board-refresh", "local:kredite", "--execution", x.ID), exitOK)
	if r := e.loadRuns()[0]; r.Reported != "" || e.boardReported("local:kredite") != nil {
		t.Errorf("reported under the limit: %+v", r)
	}
	// An expression the page cannot work out reports nothing.
	e.changeLocal(func(l *localData) error { l.execution(x.ID).Notify.Value = "sum(x.y)"; return nil })
	d.expect(d.run("agents", "board-refresh", "local:kredite", "--execution", x.ID), exitOK)
	if e.boardReported("local:kredite") != nil {
		t.Error("reported with a broken expression")
	}
	// Without the execution's agent: refused.
	d.expect(d.run("agents", "board-refresh", "local:andere", "--execution", x.ID), exitProblem)

	// A run with the model of the same execution reports too (finishBoardRunReport).
	e.changeLocal(func(l *localData) error {
		n := l.execution(x.ID).Notify
		n.Value, n.Op = "count(antraege)", "over"
		return nil
	})
	work := filepath.Join(e.boardFolder("local:kredite"), "arbeit")
	os.WriteFile(filepath.Join(work, boardPageFile), []byte(testPage), 0o600)
	text, err := e.finishBoardRunReport(agentRun{ID: "ses_x", Agent: "local:kredite", Execution: x.ID, Directory: work, Started: time.Now().Add(-time.Minute)})
	if err != nil || text != "Anträge über 1" {
		t.Errorf("run with the model: %q %v", text, err)
	}
}

func TestNotifyMetAndGermanNumber(t *testing.T) {
	for _, c := range []struct {
		op    string
		limit float64
		value any
		want  bool
	}{{"over", 10, 11.0, true}, {"over", 10, 10.0, false}, {"under", 10, 9.5, true}, {"under", 10, 10.0, false},
		{"over", 0, nil, false}, {"over", 0, "12", false}, {"over", 0, true, false}} {
		if got := notifyMet(execNotify{Op: c.op, Limit: c.limit}, c.value); got != c.want {
			t.Errorf("%s %v %v: %v", c.op, c.limit, c.value, got)
		}
	}
	for v, want := range map[float64]string{1234.5: "1.234,5", 100000: "100.000", -12: "-12", 0.25: "0,25", 999: "999"} {
		if got := germanNumber(v); got != want {
			t.Errorf("%v: %q, want %q", v, got, want)
		}
	}
}

// Executions on a schedule of an evaluation with a program: a command automation running
// board-refresh in the hidden session »Brain-Agent: Automationen«; evaluations get no /command.
func TestBoardFetchAutomationAndNoCommand(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	x, err := e.saveExecution(localExecution{Agent: "local:kredite", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 * * * 1-5"}})
	if err != nil {
		t.Fatal(err)
	}
	e.syncLocal()
	calls := d.read("fake", "calls")
	want := "agents board-refresh local:kredite --execution " + x.ID + " --trigger schedule"
	if !strings.Contains(calls, want) || !strings.Contains(calls, `"name":"Brain-Agent Kreditanträge (brain-exec `+x.ID+`@l1)"`) ||
		!strings.Contains(calls, `"type":"shell"`) || !strings.Contains(calls, `"sessionID":"ses_run"`) {
		t.Errorf("automation:\n%s", calls)
	}
	if !strings.Contains(calls, "Brain-Agent: Automationen") {
		t.Errorf("not in the hidden session:\n%s", calls)
	}
	if exists(d.path(".config", "opencode", "commands", "kredite.md")) {
		t.Error("an evaluation got a /command")
	}
	for _, a := range e.commandAgents([]specialAgent{{ID: "auswertung", Output: agentOutput{Type: "board"}}, {ID: "brief", Output: agentOutput{Type: "text"}}}) {
		if a.Output.Type == "board" {
			t.Errorf("command for %s", a.ID)
		}
	}
	// Without a program the execution runs the agent as before.
	setFetch(t, e, "")
	d.write("", "fake", "calls")
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "agents exec "+x.ID+" --trigger schedule") {
		t.Errorf("without a program:\n%s", calls)
	}
}

// A program an update cut off: its marker is there, its process gone – started once more, once.
func TestBoardFetchResumesOnceAfterAnUpdate(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	cmd := exec.Command("true")
	cmd.Run()
	dead := cmd.Process.Pid
	folder := e.boardFolder("local:kredite")
	os.MkdirAll(folder, 0o700)
	old := agentRun{ID: boardFetchPrefix + "1", Agent: "local:kredite", Board: true, State: "running", Trigger: "schedule", Started: time.Now().Add(-time.Minute)}
	e.saveRun(old)
	marker, _ := json.Marshal(boardMarker{PID: dead, Run: old.ID, Agent: "local:kredite", Trigger: "schedule", At: old.Started})
	os.WriteFile(filepath.Join(folder, boardFetchMarker), marker, 0o600)

	e.resumeBoardFetches()
	runs := e.loadRuns()
	if len(runs) != 2 || runs[0].State != "done" || runs[0].Trigger != "schedule" || runs[1].State != "stopped" {
		t.Fatalf("runs: %+v", runs)
	}
	if len(e.boardStates("local:kredite")) != 1 || exists(filepath.Join(folder, boardFetchMarker)) {
		t.Error("no state or the marker stayed")
	}

	// Already the start once more: not again.
	marker, _ = json.Marshal(boardMarker{PID: dead, Run: runs[0].ID, Agent: "local:kredite", At: time.Now(), Again: true})
	os.WriteFile(filepath.Join(folder, boardFetchMarker), marker, 0o600)
	e.resumeBoardFetches()
	if n := len(e.loadRuns()); n != 2 || exists(filepath.Join(folder, boardFetchMarker)) {
		t.Errorf("started a second time: %d runs", n)
	}

	// A program that still runs (its process is there) is neither started again nor twice.
	marker, _ = json.Marshal(boardMarker{PID: os.Getpid(), Run: "x", Agent: "local:kredite", At: time.Now()})
	os.WriteFile(filepath.Join(folder, boardFetchMarker), marker, 0o600)
	e.resumeBoardFetches()
	if _, _, err := e.boardFetch(boardAgentWith(fetchGood), boardFetchOptions{}); err == nil || err.Error() != "Läuft gerade schon." {
		t.Errorf("twice at once: %v", err)
	}
	if n := len(e.loadRuns()); n != 2 {
		t.Errorf("%d runs", n)
	}
	_ = d
}

func boardAgentWith(fetch string) specialAgent {
	def := boardAgent()
	def.Fetch, def.Scope, def.Version = fetch, localScope, 1
	return def
}

// »Neu laden« in the window: an evaluation with a program answers at once with its run, which the
// window sees go; no chat.
func TestBoardFetchFromTheWindow(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	a := &appServer{base: e}
	def, err := e.findAgent("local:kredite", false)
	if err != nil {
		t.Fatal(err)
	}
	run, err := a.startBoardFetch(*def, nil, "manual", "")
	if err != nil || run.State != "running" || !run.Board {
		t.Fatalf("start: %+v %v", run, err)
	}
	for i := 0; i < 100 && len(e.boardStates("local:kredite")) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := a.runs.find(run.ID); got == nil || got.State != "done" {
		t.Fatalf("followed: %+v", got)
	}
	if calls := d.read("fake", "calls"); strings.Contains(calls, "session.create") {
		t.Errorf("a chat was made:\n%s", calls)
	}
}

// Beta 170, win-test: the model asked for help and named the app in three ways; help is an answer
// (exit 0), and »agents board-refresh kredite«, »… local:kredite« and »agents local board-refresh
// kredite« all refresh the own app.
func TestBoardRefreshNamesAndHelp(t *testing.T) {
	d, e := fetchDevice(t, fetchGood)
	for _, args := range [][]string{
		{"agents", "--help"}, {"agents", "local", "--help"}, {"agents", "local", "-h"},
		{"agents", "local", "board-refresh", "--help"}, {"agents", "local", "test", "--help"}, {"agents", "board-refresh", "help"},
	} {
		d.expect(d.run(args...), exitOK)
	}
	d.expect(d.run("agents", "board-refresh", "kredite"), exitOK)
	d.expect(d.run("agents", "local", "board-refresh", "kredite"), exitOK)
	d.expect(d.run("agents", "local", "board-refresh", "local:kredite"), exitOK)
	if states := e.boardStates("local:kredite"); len(states) != 3 {
		t.Fatalf("three refreshes, states: %d", len(states))
	}
	d.expect(d.run("agents", "board-refresh", "gibt-es-nicht"), exitProblem)
	d.expect(d.run("agents", "local"), exitProblem)
}
