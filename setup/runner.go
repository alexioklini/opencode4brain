package main

// A central opencode instance (since 0.9.0): brain-setup on a server, set up with a runner key
// of the router (»brain-setup runner setup«). The update service then also asks the router every
// few seconds which team or global agents run here and which runs a steward started by hand
// (GET /v1/runner/poll), keeps an opencode automation per scheduled agent, runs the agents like
// the app does, and reports every run (POST /v1/runner/runs). The results stay here, under
// ~/.brain-setup/central-results/<run>/; the router fetches one only when a user opens it, from
// the small result server this process runs (GET /results/<run>, Bearer = the router's secret).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	runnerKeyFile    = "runner.key"
	runnerConfigFile = "runner.json"
	runnerPoll       = 10 * time.Second
	centralFile      = "central-agents.json"
)

type runnerConfig struct {
	URL    string `json:"url"`    // where the router reaches the result server
	Listen string `json:"listen"` // address of the result server, e.g. :8431
}

type centralPlan struct {
	Mode     string            `json:"mode"`
	Schedule *agentSchedule    `json:"schedule,omitempty"`
	Event    *agentEvent       `json:"event,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
}

type centralAgent struct {
	specialAgent
	Central centralPlan `json:"central"`
}

type runnerCommand struct {
	RunID   int               `json:"run_id"`
	AgentID string            `json:"agent_id"`
	Version int               `json:"version"`
	Values  map[string]string `json:"values"`
}

type runnerPollAnswer struct {
	Runner struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Scope string `json:"scope"`
	} `json:"runner"`
	FetchSecret string          `json:"fetch_secret"`
	Etag        string          `json:"etag"`
	Agents      []centralAgent  `json:"agents"`
	Commands    []runnerCommand `json:"commands"`
}

// centralState is central-agents.json: what the router gave this runner last.
type centralState struct {
	runnerPollAnswer
	Fetched    string   `json:"fetched"`
	EventTried []string `json:"event_tried,omitempty"`
}

func (e *env) runnerKey() string {
	return e.credentialValue(credential{File: runnerKeyFile})
}

func (e *env) runnerConfig() runnerConfig {
	var c runnerConfig
	if data, err := os.ReadFile(filepath.Join(e.configDir(), runnerConfigFile)); err == nil {
		json.Unmarshal(data, &c)
	}
	if c.Listen == "" {
		c.Listen = ":8431"
	}
	return c
}

func (e *env) centralFile() string { return filepath.Join(e.base, centralFile) }

func (e *env) readCentral() *centralState {
	var s centralState
	if data, err := os.ReadFile(e.centralFile()); err == nil {
		json.Unmarshal(data, &s)
	}
	return &s
}

func (e *env) writeCentral(s *centralState) {
	data, _ := json.MarshalIndent(s, "", "  ")
	writeAtomic(e.centralFile(), append(data, '\n'), 0o600)
}

func (e *env) centralAgent(id string) (*centralAgent, error) {
	for _, a := range e.readCentral().Agents {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, fmt.Errorf("Agent %q läuft nicht auf diesem Ausführungsort", id)
}

// runnerCall: /v1/runner/<suffix> beside the device report, with the runner key.
func (e *env) runnerCall(method, suffix, query string, body []byte) (int, []byte, error) {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		return 0, nil, err
	}
	call := agentsCall(m, "")
	if call == nil {
		return 0, nil, fmt.Errorf("kein Router im Manifest")
	}
	c := *call
	c.Path = strings.TrimSuffix(c.Path, "/agents") + "/runner/" + suffix
	c.UserKeyFile = ""
	return e.request(&c, method, query, body, map[string]string{"x-runner-token": e.runnerKey()})
}

// ---- the loop in the update service ---------------------------------------------------------

type centralRunner struct {
	e       *env
	mu      sync.Mutex
	running map[int]bool // commands being run
	secret  string
	server  *http.Server
}

// runnerLoop runs beside the update service for as long as it lives; without a runner key it
// only looks now and then whether one came.
func (e *env) runnerLoop() {
	r := &centralRunner{e: e, running: map[int]bool{}}
	r.secret = e.readCentral().FetchSecret
	for {
		if e.runnerKey() == "" {
			time.Sleep(time.Minute)
			continue
		}
		r.serve()
		if err := r.poll(); err != nil {
			e.say("Ausführungsort: %v", err)
			time.Sleep(time.Minute)
			continue
		}
		time.Sleep(runnerPoll)
	}
}

func (r *centralRunner) poll() error {
	e := r.e
	have := e.readCentral()
	status, data, err := e.runnerCall("GET", "poll", "url="+url.QueryEscape(e.runnerConfig().URL), nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("Router: HTTP %d %s", status, shortBody(data))
	}
	var got runnerPollAnswer
	if err := json.Unmarshal(data, &got); err != nil {
		return fmt.Errorf("Router: unerwartete Antwort")
	}
	r.mu.Lock()
	r.secret = got.FetchSecret
	r.mu.Unlock()
	if got.Etag != have.Etag || got.FetchSecret != have.FetchSecret {
		state := &centralState{runnerPollAnswer: got, Fetched: e.now().Format(time.RFC3339), EventTried: have.EventTried}
		state.Commands = nil
		e.writeCentral(state)
		e.syncCentralAutomations(state)
	}
	for _, c := range got.Commands {
		r.mu.Lock()
		busy := r.running[c.RunID]
		if !busy {
			r.running[c.RunID] = true
		}
		r.mu.Unlock()
		if busy {
			continue
		}
		go func(c runnerCommand) {
			defer func() { r.mu.Lock(); delete(r.running, c.RunID); r.mu.Unlock() }()
			def, err := e.centralAgent(c.AgentID)
			if err != nil {
				e.reportCentral(agentRun{Agent: c.AgentID, Version: c.Version, Trigger: "manual", State: "failed",
					Error: err.Error(), Started: e.now(), Finished: e.now()}, c.RunID, "")
				return
			}
			values := map[string]string{}
			for k, v := range def.Central.Values {
				values[k] = v
			}
			for k, v := range c.Values {
				values[k] = v
			}
			e.runCentral(*def, values, "manual", c.RunID)
		}(c)
	}
	return nil
}

func shortBody(data []byte) string {
	var answer struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &answer) == nil && answer.Error != "" {
		return answer.Error
	}
	if len(data) > 120 {
		data = data[:120]
	}
	return strings.TrimSpace(string(data))
}

// ---- one central run -----------------------------------------------------------------------

func (e *env) resultsDir() string { return filepath.Join(e.base, "central-results") }

var centralRunKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// runCentral runs a central agent like the app: a new unattended session; a file result goes
// into this run's folder. It reports start and end and keeps the result for the router.
func (e *env) runCentral(def centralAgent, values map[string]string, trigger string, runID int) *agentRun {
	agent := def.specialAgent
	if agent.hasFetch() {
		// An evaluation with a program: run here without a model (board_fetch.go); its states stay
		// on this runner, the router hears how it ended.
		agent.Scope = "central"
		run, err := e.boardRefresh(agent, boardFetchOptions{Trigger: trigger, Values: values})
		if err != nil {
			now := e.now()
			run = &agentRun{Agent: agent.ID, Name: agent.Name, Version: agent.Version, Trigger: trigger, State: "failed",
				Error: err.Error(), Started: now, Finished: now}
		}
		e.reportCentral(*run, runID, e.keepCentralBoard(agent, run))
		return run
	}
	pending := filepath.Join(e.resultsDir(), fmt.Sprintf("pending-%d-%d", runID, time.Now().UnixNano()))
	if agent.Output.Type == "file" {
		agent.Output.Folder = pending
	}
	run, err := agent2run(e, agent, values, trigger)
	if err != nil {
		failed := agentRun{Agent: agent.ID, Name: agent.Name, Version: agent.Version, Trigger: trigger, State: "failed",
			Error: err.Error(), Started: e.now(), Finished: e.now()}
		e.reportCentral(failed, runID, "")
		return &failed
	}
	// The folder is named after the run (its session) from now on.
	dir := filepath.Join(e.resultsDir(), run.SessionID)
	if agent.Output.Type == "file" {
		os.Rename(pending, dir)
		run.Output = filepath.Join(dir, filepath.Base(run.Output))
		run.Directory = dir
	}
	os.MkdirAll(dir, 0o700)
	id := e.reportCentral(*run, runID, "")
	var runs agentRuns
	runs.list = []*agentRun{run}
	e.watchRun(run, &runs, func() {})
	if agent.Output.Type == "board" {
		// An evaluation: its data (daten.json) are the run's file.
		e.reportCentral(*run, id, e.keepCentralBoard(agent, run))
		return run
	}
	result := map[string]string{"text": run.Text}
	if run.Output != "" && exists(run.Output) {
		result["file_name"] = filepath.Base(run.Output)
		result["file"] = run.Output
	}
	data, _ := json.MarshalIndent(result, "", "  ")
	writeAtomic(filepath.Join(dir, "result.json"), data, 0o600)
	e.reportCentral(*run, id, result["file_name"])
	return run
}

// centralKeyOf: the name of a run towards the router – its session, or the run of a program.
func centralKeyOf(r agentRun) string {
	if r.SessionID != "" {
		return r.SessionID
	}
	if centralRunKey.MatchString(r.ID) {
		return r.ID
	}
	return ""
}

// keepCentralBoard: after a central run of an evaluation, its checked data as daten.json in the
// run's folder, the file the router fetches for the devices (contract v2.1). Returns the file's
// name, "" when the run brought no data.
func (e *env) keepCentralBoard(def specialAgent, run *agentRun) string {
	key := centralKeyOf(*run)
	if key == "" || run.State != "done" {
		return ""
	}
	var data []byte
	for _, s := range e.boardStates(agentKey(def)) {
		if s.Run == run.ID {
			if full, err := e.boardStateFile(agentKey(def), s.ID); err == nil {
				data = full.Data
			}
			break
		}
	}
	if len(data) == 0 && run.Directory != "" {
		data, _ = os.ReadFile(filepath.Join(run.Directory, boardDataFile))
	}
	if len(data) == 0 {
		return ""
	}
	dir := filepath.Join(e.resultsDir(), key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	file := filepath.Join(dir, boardDataFile)
	if writeAtomic(file, data, 0o600) != nil {
		return ""
	}
	result, _ := json.MarshalIndent(map[string]string{"text": run.Text, "file_name": boardDataFile, "file": file}, "", "  ")
	writeAtomic(filepath.Join(dir, "result.json"), result, 0o600)
	return boardDataFile
}

// agent2run starts the session (watchRun reports nothing here: reportRun is for devices).
func agent2run(e *env, def specialAgent, values map[string]string, trigger string) (*agentRun, error) {
	def.Scope = "central"
	run, err := e.startSpecialAgent(def, values, trigger)
	if err != nil {
		return nil, err
	}
	run.Scope = "central"
	return run, nil
}

// reportCentral tells the router about a run; it answers with the router's run id.
func (e *env) reportCentral(r agentRun, runID int, fileName string) int {
	body := map[string]any{"run_key": centralKeyOf(r), "agent_id": r.Agent, "version": r.Version, "trigger": r.Trigger,
		"state": r.State, "title": r.Title, "started": r.Started.Format(time.RFC3339), "error": r.Error,
		"has_file": fileName != "", "file_name": fileName}
	if body["run_key"] == "" {
		body["run_key"] = fmt.Sprintf("fehler-%d", time.Now().UnixNano())
	}
	if !r.Finished.IsZero() {
		body["finished"] = r.Finished.Format(time.RFC3339)
	}
	if runID > 0 {
		body["run_id"] = runID
	}
	data, _ := json.Marshal(body)
	status, answer, err := e.runnerCall("POST", "runs", "", data)
	if err != nil || status >= 300 {
		e.say("Ausführungsort: Lauf nicht gemeldet (%v %d %s)", err, status, shortBody(answer))
		return runID
	}
	var got struct {
		RunID int `json:"run_id"`
	}
	json.Unmarshal(answer, &got)
	if got.RunID > 0 {
		return got.RunID
	}
	return runID
}

// ---- automations of the central agents --------------------------------------------------------

var centralTag = regexp.MustCompile(`\(brain-central ([a-z0-9-]+)@([0-9]+)\)$`)

func (e *env) syncCentralAutomations(s *centralState) {
	if !exists(e.cliPath()) {
		return
	}
	var have []automationInfo
	if err := e.api("experimental.automation.list", nil, nil, &have); err != nil {
		e.say("Hinweis: opencode-Automationen nicht lesbar: %v", err)
		return
	}
	want := map[string]centralAgent{}
	for _, a := range s.Agents {
		if (a.Central.Mode == "schedule" && a.Central.Schedule != nil) || (a.Central.Mode == "event" && a.Central.Event != nil) {
			want[fmt.Sprintf("Zentral %s (brain-central %s@%d)", a.Name, a.ID, a.Version)] = a
		}
	}
	for _, x := range have {
		if !centralTag.MatchString(x.Name) {
			continue
		}
		if a, ok := want[x.Name]; ok {
			cron, tz, command := "", "", ""
			if a.Central.Mode == "schedule" && a.Central.Schedule != nil {
				cron, tz, command = a.Central.Schedule.Cron, a.Central.Schedule.TZ, shellProgram(e.cliProgram())+" runner run "+a.ID+" --trigger schedule"
			}
			if !x.stale(cron, tz, command) {
				delete(want, x.Name)
				continue
			}
		}
		e.api("experimental.automation.delete", map[string]string{"automationID": x.ID}, nil, nil)
	}
	names := make([]string, 0, len(want))
	for n := range want {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		a := want[name]
		var err error
		if a.Central.Mode == "schedule" {
			trigger := map[string]string{"type": "cron", "cron": a.Central.Schedule.Cron}
			if a.Central.Schedule.TZ != "" {
				trigger["tz"] = a.Central.Schedule.TZ
			}
			err = e.createShellAutomation(name, trigger, shellProgram(e.cliProgram())+" runner run "+a.ID+" --trigger schedule")
		} else {
			tried := func(tag string) bool {
				for _, t := range s.EventTried {
					if t == tag {
						return true
					}
				}
				s.EventTried = append(s.EventTried, tag)
				e.writeCentral(s)
				return false
			}
			err = e.setupEventAutomation(a.specialAgent, a.Central.Values, *a.Central.Event, name, tried, "")
		}
		if err != nil {
			e.say("Hinweis: Automation für %s nicht angelegt: %v", a.Name, err)
		}
	}
}

// ---- the result server ---------------------------------------------------------------------

func (r *centralRunner) serve() {
	if r.server != nil {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/results/", r.result)
	r.server = &http.Server{Addr: r.e.runnerConfig().Listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := r.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			r.e.say("Ausführungsort: Ergebnis-Dienst auf %s: %v", r.server.Addr, err)
		}
	}()
}

func (r *centralRunner) result(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	secret := r.secret
	r.mu.Unlock()
	if secret == "" || req.Header.Get("Authorization") != "Bearer "+secret {
		http.Error(w, `{"error":"unbekannt"}`, 401)
		return
	}
	rest := strings.TrimPrefix(req.URL.Path, "/results/")
	key, file := strings.CutSuffix(rest, "/file")
	if !centralRunKey.MatchString(key) {
		http.Error(w, `{"error":"unbekannt"}`, 404)
		return
	}
	data, err := os.ReadFile(filepath.Join(r.e.resultsDir(), key, "result.json"))
	if err != nil {
		http.Error(w, `{"error":"Kein Ergebnis"}`, 404)
		return
	}
	var result map[string]string
	json.Unmarshal(data, &result)
	if !file {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"text": result["text"], "file_name": result["file_name"]})
		return
	}
	path := result["file"]
	if path == "" || filepath.Dir(path) != filepath.Join(r.e.resultsDir(), key) {
		http.Error(w, `{"error":"Keine Datei"}`, 404)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, `{"error":"Keine Datei"}`, 404)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(path)))
	io.Copy(w, f)
}

// ---- command line --------------------------------------------------------------------------

// runnerCommand: brain-setup runner setup --token lrr-… --url http://host:8431 [--listen :8431]
// | status | run <id> [--trigger schedule] (the automations call run).
func runnerCommandLine(e *env, o *options) int {
	usage := "brain-setup runner setup --token <lrr-…> --url <adresse für den Router> [--listen :8431] | status | run <agent>"
	if len(o.values) == 0 {
		fmt.Fprintln(e.out, usage)
		return exitProblem
	}
	switch o.values[0] {
	case "setup":
		token, address := strings.TrimSpace(o.last("token")), strings.TrimSpace(o.last("url"))
		if !strings.HasPrefix(token, "lrr-") || address == "" {
			fmt.Fprintln(e.out, usage)
			return exitProblem
		}
		if err := writeAtomic(filepath.Join(e.configDir(), runnerKeyFile), []byte(token+"\n"), 0o600); err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		c := runnerConfig{URL: strings.TrimRight(address, "/"), Listen: o.last("listen")}
		if c.Listen == "" {
			c.Listen = ":8431"
		}
		data, _ := json.MarshalIndent(c, "", "  ")
		writeAtomic(filepath.Join(e.configDir(), runnerConfigFile), data, 0o600)
		status, answer, err := e.runnerCall("GET", "poll", "url="+url.QueryEscape(c.URL), nil)
		if err != nil || status != 200 {
			fmt.Fprintf(e.out, "✗ Router: %v %d %s\n", err, status, shortBody(answer))
			return exitProblem
		}
		var got runnerPollAnswer
		json.Unmarshal(answer, &got)
		fmt.Fprintf(e.out, "✓ Ausführungsort „%s“ (%s), %d Agenten – der Update-Dienst übernimmt (Ergebnisse auf %s)\n",
			got.Runner.Name, got.Runner.Scope, len(got.Agents), c.Listen)
		e.triggerAgent()
		return exitOK
	case "status":
		s := e.readCentral()
		fmt.Fprintf(e.out, "Ausführungsort „%s“ (%s), zuletzt %s, %d Agenten\n", s.Runner.Name, s.Runner.Scope, s.Fetched, len(s.Agents))
		for _, a := range s.Agents {
			fmt.Fprintf(e.out, "  %s v%d – %s\n", a.ID, a.Version, a.Central.Mode)
		}
		return exitOK
	case "run":
		if len(o.values) < 2 {
			fmt.Fprintln(e.out, usage)
			return exitProblem
		}
		def, err := e.centralAgent(o.values[1])
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		trigger := o.last("trigger")
		if trigger == "" {
			trigger = "manual"
		}
		run := e.runCentral(*def, def.Central.Values, trigger, 0)
		fmt.Fprintf(e.out, "%s: %s\n", def.Name, run.State)
		if run.State != "done" {
			return exitProblem
		}
		return exitOK
	}
	fmt.Fprintln(e.out, usage)
	return exitProblem
}
