package main

// Evaluations without a model (step 4.3a, docs/plan-ansichten.md »Aktualisieren«): an evaluation
// whose definition has a program (the field fetch, Python) gets its data from it – no chat, no
// tokens. »brain-setup agents board-refresh <id>« writes the program as holen.py into the working
// folder of the evaluation and runs it with the Python of the shared environment (as wiki.py), at
// most boardFetchTimeout, in that folder. The program writes its JSON to the file named in
// BRAIN_DATEN (beside daten.json); brain-setup checks it against the page with the plugin and only
// then moves it to daten.json and keeps it as a state – a half-written file is never taken.
//
// A failure leaves the newest state as it is and becomes the run's »Letzter Fehler«. After two
// failures in a row an evaluation that also has a task (prompt) gets its data from a run with the
// model instead (startSpecialAgent). A program cut off by an update (its process is gone, the
// marker laeuft.json is still there) is started once more when the update service or the app
// starts next.
//
// »Nur melden, wenn« (an execution's notify): after a new state, a number of the page (e.g. the
// value of a kpi) is worked out with »ansichten.py eval« and compared with a limit; if it is over
// or under it, the evaluation is »gemeldet« (gemeldet.json) until somebody opens it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	boardFetchFile   = "holen.py"
	boardFetchLog    = "holen.log"     // in the evaluation's folder: the program's last output, for a repair
	boardFetchState  = "holen.json"    // failures in a row
	boardFetchMarker = "laeuft.json"   // a program is running (process, run)
	boardReportFile  = "gemeldet.json" // »Nur melden, wenn« was met
	boardFetchPrefix = "holen-"        // ids of runs without a model
)

// boardFetchTimeout: how long a program may run.
var boardFetchTimeout = 60 * time.Second

var boardFetchMu sync.Mutex

// hasFetch: an evaluation that gets its data from a program.
// isBoard: a KI-Applikation (output type board) – it runs as »Neu laden« does, also from an automation.
func (d specialAgent) isBoard() bool { return d.Output.Type == "board" }

func (d specialAgent) hasFetch() bool {
	return d.Output.Type == "board" && strings.TrimSpace(d.Fetch) != ""
}

// boardWorkDir: the working folder of an evaluation – its directory (a template), else its own one.
func (e *env) boardWorkDir(def specialAgent, values map[string]string) (string, error) {
	if def.Directory == "" {
		dir := filepath.Join(e.boardFolder(agentKey(def)), "arbeit")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("Arbeitsordner: %v", err)
		}
		return dir, nil
	}
	v := map[string]string{}
	for k, x := range values {
		v[k] = x
	}
	now := time.Now()
	v["date"], v["date.de"], v["time"], v["home"] = now.Format("2006-01-02"), now.Format("02.01.2006"), now.Format("15-04"), e.home
	dir := filepath.Clean(e.expandHome(fill(def.Directory, v)))
	if !filepath.IsAbs(dir) {
		return "", errors.New("Der Arbeitsordner ist kein vollständiger Ordner")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("Arbeitsordner: %v", err)
	}
	return dir, nil
}

// boardMarker: a program that runs (laeuft.json), to start it once more after an update.
type boardMarker struct {
	PID       int               `json:"pid"`
	Run       string            `json:"run"`
	Agent     string            `json:"agent"`
	Execution string            `json:"execution,omitempty"`
	Trigger   string            `json:"trigger,omitempty"`
	Values    map[string]string `json:"values,omitempty"`
	At        time.Time         `json:"at"`
	Again     bool              `json:"again,omitempty"` // this one is already the start once more
}

func (e *env) readBoardMarker(key string) *boardMarker {
	var m boardMarker
	data, err := os.ReadFile(filepath.Join(e.boardFolder(key), boardFetchMarker))
	if err != nil || json.Unmarshal(data, &m) != nil {
		return nil
	}
	return &m
}

// boardFetchFails: how often the program failed in a row.
func (e *env) boardFetchFails(key string) int {
	var s struct {
		Fails int `json:"fails"`
	}
	if data, err := os.ReadFile(filepath.Join(e.boardFolder(key), boardFetchState)); err == nil {
		json.Unmarshal(data, &s)
	}
	return s.Fails
}

func (e *env) setBoardFetchFails(key string, n int) {
	data, _ := json.Marshal(map[string]int{"fails": n})
	writeAtomic(filepath.Join(e.boardFolder(key), boardFetchState), data, 0o600)
}

// boardFetchOptions: who asked for a refresh and with which values.
type boardFetchOptions struct {
	Execution string
	Trigger   string
	Values    map[string]string
	Again     bool             // started once more after an update
	Changed   func(r agentRun) // the run started or ended (the app's window)
}

// boardFetch runs the program of an evaluation once and keeps a valid result as a state. It
// returns the run (kept in runs.json, never a chat) and whether a run with the model should get
// the data now (two failures in a row, the definition has a task). err: it could not start at all
// (it runs already).
func (e *env) boardFetch(def specialAgent, o boardFetchOptions) (*agentRun, bool, error) {
	key := agentKey(def)
	folder := e.boardFolder(key)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, false, err
	}
	boardFetchMu.Lock()
	if m := e.readBoardMarker(key); m != nil && processAlive(m.PID) {
		boardFetchMu.Unlock()
		return nil, false, errors.New("Läuft gerade schon.")
	}
	now := e.now()
	trigger := o.Trigger
	if trigger == "" {
		trigger = "manual"
	}
	run := &agentRun{ID: fmt.Sprintf("%s%d", boardFetchPrefix, now.UnixNano()), Agent: key, Name: def.Name, Title: def.Name,
		Board: true, Version: def.Version, Draft: def.Draft, Scope: def.Scope, Execution: o.Execution, Trigger: trigger,
		State: "running", Started: now}
	marker, _ := json.Marshal(boardMarker{PID: os.Getpid(), Run: run.ID, Agent: key, Execution: o.Execution, Trigger: trigger,
		Values: o.Values, At: now, Again: o.Again})
	writeAtomic(filepath.Join(folder, boardFetchMarker), marker, 0o600)
	boardFetchMu.Unlock()
	defer os.Remove(filepath.Join(folder, boardFetchMarker))

	keep := func() {
		if run.Scope != "central" {
			e.saveRun(*run)
		}
		if o.Changed != nil {
			o.Changed(*run)
		}
	}
	keep()
	err := e.runBoardFetch(def, run, o.Values)
	run.Finished = e.now()
	fails := 0
	if err != nil {
		run.State, run.Error = "failed", err.Error()
		fails = e.boardFetchFails(key) + 1
	} else {
		run.State = "done"
	}
	e.setBoardFetchFails(key, fails)
	keep()
	return run, fails >= 2 && strings.TrimSpace(def.Prompt) != "", nil
}

// runBoardFetch: holen.py in the working folder, its output checked; a valid one becomes
// daten.json and a state. The error is the reason for the user.
func (e *env) runBoardFetch(def specialAgent, run *agentRun, values map[string]string) error {
	if !exists(e.boardScript()) {
		return errBoardMissing
	}
	py, err := e.wikiPython()
	if err != nil {
		return errBoardMissing
	}
	dir, err := e.boardWorkDir(def, values)
	if err != nil {
		return err
	}
	run.Directory = dir
	if err := os.WriteFile(filepath.Join(dir, boardFetchFile), []byte(def.Fetch), 0o600); err != nil {
		return fmt.Errorf("Das Programm ließ sich nicht ablegen: %v", err)
	}
	temp := filepath.Join(dir, ".daten-"+run.ID+".tmp")
	os.Remove(temp)
	defer os.Remove(temp)
	given, _ := json.Marshal(values)
	ctx, cancel := context.WithTimeout(context.Background(), boardFetchTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, py[0], append(append([]string{}, py[1:]...), boardFetchFile)...)
	hideWindow(cmd)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "BRAIN_DATEN="+temp, "BRAIN_ARBEIT="+dir,
		"BRAIN_WIKI="+e.wikiScript(), "BRAIN_WERTE="+string(given))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	runErr := cmd.Run()
	// The program's own words stay beside it, for whoever repairs it (the model in the draft).
	writeAtomic(filepath.Join(e.boardFolder(run.Agent), boardFetchLog), []byte(tailText(output.String(), 8000)+"\n"), 0o600)
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return fmt.Errorf("Das Programm hat länger als %d Sekunden gebraucht.", int(boardFetchTimeout/time.Second))
	case runErr != nil:
		return errors.New("Das Programm ist fehlgeschlagen.")
	}
	data, err := os.ReadFile(temp)
	if err != nil {
		return errors.New("Die Daten fehlen.")
	}
	ok, problems, _, err := e.boardCheck(def.Board, data)
	if err != nil {
		return err
	}
	if !ok {
		return boardDataError(problems)
	}
	if err := os.Rename(temp, filepath.Join(dir, boardDataFile)); err != nil {
		return fmt.Errorf("Die Daten ließen sich nicht ablegen: %v", err)
	}
	if err := e.saveBoardState(*run, data); err != nil {
		return fmt.Errorf("Die Daten ließen sich nicht ablegen: %v", err)
	}
	run.Reported = e.boardReport(*run, def.Board, data)
	return nil
}

// boardRefresh: »Neu laden« without the app – the program, and after two failures in a row the run
// with the model, which is waited for. The run that counts is returned.
func (e *env) boardRefresh(def specialAgent, o boardFetchOptions) (*agentRun, error) {
	run, fallback, err := e.boardFetch(def, o)
	if err != nil || !fallback {
		return run, err
	}
	llm, err := e.startSpecialAgent(def, o.Values, run.Trigger)
	if err != nil {
		now := e.now()
		failed := agentRun{ID: fmt.Sprintf("fehler-%d", now.UnixNano()), Agent: agentKey(def), Name: def.Name, Title: def.Name,
			Version: def.Version, Draft: def.Draft, Scope: def.Scope, Execution: o.Execution, Trigger: run.Trigger, State: "failed",
			Error: err.Error(), Started: now, Finished: now, Board: true}
		if def.Scope != "central" {
			e.saveRun(failed)
		}
		return &failed, nil
	}
	llm.Execution = o.Execution
	if def.Scope != "central" {
		e.saveRun(*llm)
	}
	var runs agentRuns
	runs.list = []*agentRun{llm}
	e.watchRun(llm, &runs, func() {})
	return llm, nil
}

// boardRefreshCommand: »agents board-refresh« (and »agents run|exec« of an evaluation with a
// program) – one line with the outcome; exit code 0 only for new data.
func boardRefreshCommand(e *env, def specialAgent, o boardFetchOptions) int {
	run, err := e.boardRefresh(def, o)
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	line := def.Name + ": " + run.State
	if run.Error != "" {
		line += " – " + run.Error
	}
	if run.Reported != "" {
		line += " – gemeldet: " + run.Reported
	}
	fmt.Fprintln(e.out, line)
	if run.State != "done" {
		return exitProblem
	}
	return exitOK
}

// resumeBoardFetches: programs an update cut off (their marker is there, their process gone) are
// started once more – each only once, and only by one process (the marker is taken by renaming).
func (e *env) resumeBoardFetches() {
	entries, _ := os.ReadDir(filepath.Join(e.base, "auswertungen"))
	for _, x := range entries {
		if !x.IsDir() {
			continue
		}
		folder := filepath.Join(e.base, "auswertungen", x.Name())
		var m boardMarker
		data, err := os.ReadFile(filepath.Join(folder, boardFetchMarker))
		if err != nil || json.Unmarshal(data, &m) != nil || processAlive(m.PID) {
			continue
		}
		taken := filepath.Join(folder, fmt.Sprintf("laeuft-%d.json", os.Getpid()))
		if os.Rename(filepath.Join(folder, boardFetchMarker), taken) != nil {
			continue // another process took it
		}
		os.Remove(taken)
		for _, r := range e.loadRuns() {
			if r.ID == m.Run && (r.State == "running" || r.State == "waiting") {
				r.State, r.Finished = "stopped", e.now()
				e.saveRun(r)
			}
		}
		if m.Again {
			continue
		}
		def, err := e.findAgent(m.Agent, false)
		if err != nil || !def.hasFetch() {
			continue
		}
		e.say("KI-Applikation %s: Programm nach dem Neustart noch einmal", def.Name)
		e.boardRefresh(*def, boardFetchOptions{Execution: m.Execution, Trigger: m.Trigger, Values: m.Values, Again: true})
	}
}

// ---- »Nur melden, wenn« -------------------------------------------------------------------------

// execNotify: report a new state only when a number of the page is over or under a limit.
type execNotify struct {
	Value string  `json:"value"`           // an expression of the page, e.g. the value of a kpi
	Label string  `json:"label,omitempty"` // what the user chose it by (the kpi's label)
	Op    string  `json:"op"`              // over | under
	Limit float64 `json:"limit"`
}

func checkNotify(n *execNotify, def *specialAgent) []string {
	if n == nil {
		return nil
	}
	var problems []string
	if def != nil && def.Output.Type != "board" {
		problems = append(problems, "Melden gibt es nur bei KI-Applikationen")
	}
	if strings.TrimSpace(n.Value) == "" {
		problems = append(problems, "Bitte eine Kennzahl wählen")
	}
	if n.Op != "over" && n.Op != "under" {
		problems = append(problems, "Bitte „über“ oder „unter“ wählen")
	}
	return problems
}

// boardReportEntry: an evaluation was reported (gemeldet.json) – until it is opened.
type boardReportEntry struct {
	At        time.Time `json:"at"`
	Text      string    `json:"text"`
	Execution string    `json:"execution,omitempty"`
	Run       string    `json:"run,omitempty"`
}

// boardEval works out an expression of a page over the data of a state (»ansichten.py eval«).
func (e *env) boardEval(page, data []byte, expr string) (any, error) {
	script := e.boardScript()
	if !exists(script) {
		return nil, errBoardMissing
	}
	py, err := e.wikiPython()
	if err != nil {
		return nil, errBoardMissing
	}
	dir, err := os.MkdirTemp("", "brain-ansicht-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	pageFile, dataFile := filepath.Join(dir, "seite.json"), filepath.Join(dir, boardDataFile)
	if os.WriteFile(pageFile, page, 0o600) != nil || os.WriteFile(dataFile, data, 0o600) != nil {
		return nil, errors.New("Die Prüfung ist fehlgeschlagen.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), boardTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, py[0], append(append([]string{}, py[1:]...), script, "eval", pageFile, dataFile, expr, "--json")...)
	hideWindow(cmd)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Run()
	var res struct {
		OK    bool   `json:"ok"`
		Value any    `json:"value"`
		Error string `json:"error"`
	}
	if json.Unmarshal(stdout.Bytes(), &res) != nil || !res.OK {
		return nil, errors.New("Die Kennzahl lässt sich nicht berechnen.")
	}
	return res.Value, nil
}

// notifyMet: the value is a number over or under the limit.
func notifyMet(n execNotify, value any) bool {
	v, ok := value.(float64)
	if !ok {
		return false
	}
	if n.Op == "under" {
		return v < n.Limit
	}
	return v > n.Limit
}

// germanNumber: 1234.5 → 1.234,5.
func germanNumber(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if frac != "" {
		return sign + b.String() + "," + frac
	}
	return sign + b.String()
}

// boardReport: after a new state of a run of an execution with »Nur melden, wenn«, whether it is
// met; then the evaluation is reported. Returns the text of the report, "" if none.
func (e *env) boardReport(run agentRun, page, data []byte) string {
	if run.Execution == "" {
		return ""
	}
	d, err := e.readLocal()
	if err != nil {
		return ""
	}
	x := d.execution(run.Execution)
	if x == nil || x.Notify == nil {
		return ""
	}
	value, err := e.boardEval(page, data, x.Notify.Value)
	if err != nil || !notifyMet(*x.Notify, value) {
		return ""
	}
	label := x.Notify.Label
	if label == "" {
		label = "Kennzahl"
	}
	word := "über"
	if x.Notify.Op == "under" {
		word = "unter"
	}
	text := fmt.Sprintf("%s %s %s", label, word, germanNumber(x.Notify.Limit))
	entry, _ := json.Marshal(boardReportEntry{At: e.now(), Text: text, Execution: x.ID, Run: run.ID})
	writeAtomic(filepath.Join(e.boardFolder(run.Agent), boardReportFile), entry, 0o600)
	return text
}

// boardReported: the open report of an evaluation, nil if none.
func (e *env) boardReported(key string) *boardReportEntry {
	var r boardReportEntry
	data, err := os.ReadFile(filepath.Join(e.boardFolder(key), boardReportFile))
	if err != nil || json.Unmarshal(data, &r) != nil {
		return nil
	}
	return &r
}

// boardSeen: the evaluation was opened – its report is done.
func (e *env) boardSeen(key string) {
	os.Remove(filepath.Join(e.boardFolder(key), boardReportFile))
}

// boardReports: the names of the evaluations reported and not yet opened (the icon's menu).
func (e *env) boardReports() []string {
	var out []string
	for _, d := range e.boardAgents() {
		if e.boardReported(d.Key) != nil {
			out = append(out, d.Name)
		}
	}
	return out
}
