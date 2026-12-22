package main

// Specialised agents: a form in the app, a prompt for opencode. The definitions are made
// centrally (setup/agents/ in the repository), travel signed in the manifest and lie on the
// device as brain-agents.json in the opencode configuration folder. A run is an ordinary
// opencode session of the background service – created, prompted and watched over its API,
// as if the user had typed the prompt; nothing is executed here.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const agentsFile = "brain-agents.json"

type agentOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type agentInput struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Type        string        `json:"type"` // text, textarea, date, select, file, folder
	Required    bool          `json:"required,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Hint        string        `json:"hint,omitempty"`
	Default     string        `json:"default,omitempty"`
	Options     []agentOption `json:"options,omitempty"`
}

type agentOutput struct {
	Type   string `json:"type"`             // text | file | board (an evaluation, board_plugin.go)
	Folder string `json:"folder,omitempty"` // template, e.g. {{ort}}
	Name   string `json:"name,omitempty"`   // template of the file name, e.g. KYC_{{nachname}}.{{format}}
}

// agentRunMode: how a specialised agent starts – by the user in the app (manual), by an opencode
// automation on a cron (schedule) or on an MCP event (event).
type agentRunMode struct {
	Mode     string            `json:"mode,omitempty"`   // manual (default) | schedule | event
	Manual   bool              `json:"manual,omitempty"` // with schedule/event: also a card in the app
	Schedule *agentSchedule    `json:"schedule,omitempty"`
	Event    *agentEvent       `json:"event,omitempty"`
	Values   map[string]string `json:"values,omitempty"`  // fixed values without a form
	Devices  []string          `json:"devices,omitempty"` // empty: every device of the assigned users
}

type agentSchedule struct {
	Cron string `json:"cron"`
	TZ   string `json:"tz,omitempty"`
}

type agentEvent struct {
	Server string          `json:"server"`
	Event  string          `json:"event"`
	Args   json.RawMessage `json:"args,omitempty"`
}

// startable: whether the app shows a card the user can start.
func (r agentRunMode) startable() bool { return r.Mode == "" || r.Mode == "manual" || r.Manual }

type agentCategory struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
	Position    int    `json:"position,omitempty"`
}

type specialAgent struct {
	ID      string `json:"id"`
	Version int    `json:"version,omitempty"`
	Draft   bool   `json:"draft,omitempty"` // the test version for testers
	// Where it is defined: local (on this device, local_agents.go), team:<id> or global (the
	// router; empty from a router before the scopes).
	Scope       string            `json:"scope,omitempty"`
	Key         string            `json:"key,omitempty"` // only in the app's view: agentKey
	Category    string            `json:"category,omitempty"`
	Run         agentRunMode      `json:"run,omitempty"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon,omitempty"` // SVG
	Agent       string            `json:"agent,omitempty"`
	Model       json.RawMessage   `json:"model,omitempty"`
	Title       string            `json:"title,omitempty"`     // template of the session title
	Directory   string            `json:"directory,omitempty"` // the working folder, template; empty: result folder or home
	Inputs      []agentInput      `json:"inputs"`
	Prompt      string            `json:"prompt"`
	Output      agentOutput       `json:"output"`
	Permissions []json.RawMessage `json:"permissions,omitempty"`
	// Evaluations (contract v2.1): the page of output type board, which collections of »Wissen« a
	// run sees, and the program that fetches the data without a model (board_fetch.go).
	Board     json.RawMessage `json:"board,omitempty"`
	Knowledge *agentKnowledge `json:"knowledge,omitempty"`
	Fetch     string          `json:"fetch,omitempty"`
	// Contract v2.2: the skills, connectors and collections a run uses, and nothing else
	// (agent_caps.go); without it the agent runs as before.
	Capabilities *agentCapabilities `json:"capabilities,omitempty"`
}

// agentsData is brain-agents.json: what the router assigned to this user (since 0.5.0; before,
// the file came with the manifest and had only agents).
type agentsData struct {
	Etag       string          `json:"etag,omitempty"`
	Fetched    string          `json:"fetched,omitempty"`
	Categories []agentCategory `json:"categories,omitempty"`
	Agents     []specialAgent  `json:"agents"`
	// Event automations whose setup was asked for once per version (id@version).
	EventTried []string `json:"event_tried,omitempty"`
}

func (e *env) readAgentsData() (*agentsData, error) {
	data, err := os.ReadFile(filepath.Join(e.configDir(), agentsFile))
	if os.IsNotExist(err) {
		return &agentsData{}, nil
	}
	if err != nil {
		return nil, err
	}
	var file agentsData
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s ist kein gültiges JSON: %v", agentsFile, err)
	}
	return &file, nil
}

// specialAgents reads brain-agents.json; nil without the file.
func (e *env) specialAgents() ([]specialAgent, error) {
	file, err := e.readAgentsData()
	if err != nil {
		return nil, err
	}
	return file.Agents, nil
}

func (e *env) specialAgent(id string) (*specialAgent, error) {
	defs, err := e.specialAgents()
	if err != nil {
		return nil, err
	}
	for i := range defs {
		if defs[i].ID == id {
			return &defs[i], nil
		}
	}
	return nil, errors.New("gibt es nicht mehr – wurde gelöscht oder ist nicht mehr freigegeben")
}

var placeholder = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.]+)\s*(?:\|([^}]*))?\}\}`)

// fill replaces {{name}} by its value and {{name|fallback}} by the value or, when it is
// empty, the fallback.
func fill(template string, values map[string]string) string {
	return placeholder.ReplaceAllStringFunc(template, func(m string) string {
		parts := placeholder.FindStringSubmatch(m)
		if v := values[parts[1]]; v != "" {
			return v
		}
		return parts[2]
	})
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}._ -]+`)

// fileName makes a file name from user input: no path, no characters systems refuse.
func fileName(s string) string {
	s = unsafeName.ReplaceAllString(s, "_")
	s = strings.Join(strings.Fields(s), "_")
	s = regexp.MustCompile(`_{2,}`).ReplaceAllString(s, "_")
	s = strings.Trim(s, "._-")
	if s == "" {
		s = "Ergebnis"
	}
	return s
}

func (e *env) expandHome(path string) string {
	if path == "~" {
		return e.home
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		return filepath.Join(e.home, path[2:])
	}
	return path
}

var dateValue = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// agentRun is one start of a specialised agent, as the app shows it.
type agentRun struct {
	ID         string             `json:"id"`
	Agent      string             `json:"agent"`
	Name       string             `json:"name"`
	Title      string             `json:"title"`
	SessionID  string             `json:"session_id"`
	Directory  string             `json:"directory"`
	Output     string             `json:"output,omitempty"` // the expected file
	Board      bool               `json:"board,omitempty"`  // an evaluation: daten.json in Directory becomes a state
	Version    int                `json:"version,omitempty"`
	Draft      bool               `json:"draft,omitempty"`
	Scope      string             `json:"scope,omitempty"`     // as the agent's: local, team:<id>, global
	Execution  string             `json:"execution,omitempty"` // the user's own execution that started it
	Trigger    string             `json:"trigger,omitempty"`   // manual, schedule, event, test
	State      string             `json:"state"`               // running, waiting, done, failed, stopped
	Text       string             `json:"text,omitempty"`      // the last reply
	Error      string             `json:"error,omitempty"`
	Reported   string             `json:"reported,omitempty"` // an evaluation: »Nur melden, wenn« was met (board_fetch.go)
	Permission *pendingPermission `json:"permission,omitempty"`
	Started    time.Time          `json:"started"`
	Finished   time.Time          `json:"finished,omitempty"`
}

type pendingPermission struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
	Message   string   `json:"message,omitempty"`
}

type agentRuns struct {
	mu   sync.Mutex
	list []*agentRun
}

func (r *agentRuns) snapshot() []agentRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]agentRun, 0, len(r.list))
	for i := len(r.list) - 1; i >= 0; i-- {
		out = append(out, *r.list[i])
	}
	return out
}

func (r *agentRuns) find(id string) *agentRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.list {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// api calls the background service over »opencode api«.
func (e *env) api(op string, params map[string]string, body any, answer any) error {
	args := []string{"api", op}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--param", k+"="+params[k])
	}
	if body != nil {
		data, _ := json.Marshal(body)
		args = append(args, "--data", string(data))
	}
	out, err := e.run(2*time.Minute, e.cliPath(), args...)
	if err != nil {
		return err
	}
	if answer == nil {
		return nil
	}
	var wrap struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &wrap); err != nil || len(wrap.Data) == 0 {
		return fmt.Errorf("unerwartete Antwort des Dienstes auf %s", op)
	}
	return json.Unmarshal(wrap.Data, answer)
}

// runRules: the rules of a run's session – those of the agent, as they are. A rule of the
// session beats one of opencode.json, so an agent that carries {"action": "skill", "resource":
// "*", "effect": "allow"} keeps every skill that is »Auf Anfrage« on this device
// (faehigkeiten_chat.go; docs/plan-skills-konnektoren-0-ergebnis.md, 4).
func runRules(def specialAgent, v map[string]string, caps []json.RawMessage) []json.RawMessage {
	var rules []json.RawMessage
	for _, p := range def.Permissions {
		rules = append(rules, json.RawMessage(fill(string(p), jsonEscaped(v))))
	}
	// The capabilities after the agent's own rules: they decide which skills and connectors it uses.
	rules = append(rules, caps...)
	// An agent that starts on an event works with the connector the event comes from, also
	// when that is »Auf Anfrage« on this device (faehigkeiten_events.go).
	if def.Run.Event != nil && def.Run.Event.Server != "" {
		rules = append(rules, eventRule(def.Run.Event))
	}
	// Nobody is there to answer a question: the agent decides itself (last rule wins).
	return append(rules, json.RawMessage(`{"action":"question","resource":"*","effect":"deny"}`))
}

// startSpecialAgent checks the values against the form, fills the prompt, and starts the session.
func (e *env) startSpecialAgent(def specialAgent, values map[string]string, trigger string) (*agentRun, error) {
	if !exists(e.cliPath()) {
		return nil, fmt.Errorf("Brain-Agent ist nicht installiert")
	}
	v := map[string]string{}
	var files []map[string]string
	var inputDirs []string // folders and files' folders from the form: the run may use them (ordner.js)
	for _, in := range def.Inputs {
		val := strings.TrimSpace(values[in.ID])
		if val == "" {
			val = strings.TrimSpace(in.Default)
		}
		if val == "" {
			if in.Required {
				return nil, fmt.Errorf("„%s“ fehlt", in.Label)
			}
			continue
		}
		switch in.Type {
		case "date":
			if !dateValue.MatchString(val) {
				return nil, fmt.Errorf("„%s“: kein Datum", in.Label)
			}
			if t, err := time.Parse("2006-01-02", val); err == nil {
				v[in.ID+".de"] = t.Format("02.01.2006")
			}
		case "select":
			ok := false
			for _, o := range in.Options {
				if o.Value == val {
					ok = true
					v[in.ID+".label"] = o.Label
				}
			}
			if !ok {
				return nil, fmt.Errorf("„%s“: unbekannte Auswahl", in.Label)
			}
		case "folder":
			val = filepath.Clean(e.expandHome(val))
			if !filepath.IsAbs(val) {
				return nil, fmt.Errorf("„%s“: bitte einen vollständigen Ordner angeben", in.Label)
			}
			if err := os.MkdirAll(val, 0o755); err != nil {
				return nil, fmt.Errorf("„%s“: %v", in.Label, err)
			}
			inputDirs = append(inputDirs, val)
		case "file":
			val = filepath.Clean(e.expandHome(val))
			if info, err := os.Stat(val); err != nil || info.IsDir() {
				return nil, fmt.Errorf("„%s“: Datei nicht gefunden", in.Label)
			}
			files = append(files, map[string]string{"uri": fileURI(val), "name": filepath.Base(val)})
			inputDirs = append(inputDirs, filepath.Dir(val))
		}
		v[in.ID] = val
	}
	now := time.Now()
	v["date"] = now.Format("2006-01-02")
	v["date.de"] = now.Format("02.01.2006")
	v["time"] = now.Format("15-04")
	v["home"] = e.home

	dir := e.home
	output := ""
	if def.Output.Type == "file" {
		dir = filepath.Clean(e.expandHome(fill(def.Output.Folder, v)))
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("kein Ausgabeort")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		name := fill(def.Output.Name, v)
		ext := filepath.Ext(name)
		base := fileName(strings.TrimSuffix(name, ext))
		output = filepath.Join(dir, base+ext)
		for i := 2; exists(output); i++ {
			output = filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
		}
		v["output.file"] = output
		v["output.folder"] = dir
		v["output.name"] = filepath.Base(output)
		v["output.stem"] = strings.TrimSuffix(filepath.Base(output), ext)
	}
	// The working folder of the agent (since 0.9.4): where it reads and writes; a template like
	// the output folder. Without it, the result's folder or the home folder as before.
	if def.Directory != "" {
		work := filepath.Clean(e.expandHome(fill(def.Directory, v)))
		if !filepath.IsAbs(work) {
			return nil, fmt.Errorf("Der Arbeitsordner ist kein vollständiger Ordner")
		}
		if err := os.MkdirAll(work, 0o755); err != nil {
			return nil, fmt.Errorf("Arbeitsordner: %v", err)
		}
		dir = work
	}
	// An evaluation without a working folder works in its own one, not in the home folder.
	board := def.Output.Type == "board"
	tail := ""
	if board {
		if def.Directory == "" {
			dir = filepath.Join(e.boardFolder(agentKey(def)), "arbeit")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("Arbeitsordner: %v", err)
			}
		}
		var err error
		if tail, err = e.prepareBoardRun(def, dir); err != nil {
			return nil, err
		}
	}
	if def.Capabilities != nil {
		if problem := e.capsProblem(def.Capabilities); problem != "" {
			return nil, fmt.Errorf("%s", problem)
		}
	} else if missing := e.knowledgeMissing(def.Knowledge); missing != "" {
		return nil, fmt.Errorf("Sammlung „%s“ ist nicht verfügbar.", missing)
	}
	title := def.Name
	if def.Title != "" {
		title = fill(def.Title, v)
	}

	// For the PII protection (plugin ≥ 0.14.2): the values typed into the form are the only text
	// searched in full; without a file in the form, tool results only for those known values.
	var typed []string
	hasFile := false
	for _, in := range def.Inputs {
		switch in.Type {
		case "file":
			hasFile = true
		case "text", "textarea", "date":
			if val := v[in.ID]; val != "" {
				if in.Type == "date" && v[in.ID+".de"] != "" {
					val = v[in.ID+".de"]
				}
				typed = append(typed, in.Label+": "+val)
			}
		}
	}
	meta := map[string]any{"brainAgent": agentKey(def), "version": def.Version, "trigger": trigger, "unattended": true}
	if len(typed) > 0 {
		meta["piiInput"] = strings.Join(typed, "\n")
	}
	if !hasFile {
		meta["piiTools"] = "known"
	}
	if viewRun(board, trigger) {
		meta["view"] = true // not a chat of the list (chat.go, 4.3b)
	}
	create := map[string]any{
		"title":    title,
		"location": map[string]string{"directory": dir},
		// unattended: nobody answers here – no questions, and the PII protection masks new findings
		// at once (plugin ≥ 0.14.1). The same agent used in a normal chat asks as usual.
		"metadata": meta,
	}
	if def.Agent != "" {
		create["agent"] = def.Agent
	}
	if len(def.Model) > 0 && string(def.Model) != "null" {
		create["model"] = e.opencodeModel(def.Model)
	}
	caps := def.Capabilities
	if caps != nil && board { // the page of a KI-Applikation is written with the skill of the views
		c := *caps
		c.Skills = append(append([]string{}, caps.Skills...), "brain-ansichten")
		caps = &c
	}
	rules := runRules(def, v, e.capsRules(caps))
	for _, d := range inputDirs {
		rule, _ := json.Marshal(map[string]string{"action": "external_directory", "resource": filepath.ToSlash(d) + "/*", "effect": "allow"})
		rules = append(rules, rule)
	}
	create["permissions"] = rules
	var session struct {
		ID string `json:"id"`
	}
	if err := e.api("session.create", nil, create, &session); err != nil {
		return nil, err
	}
	// The collections of »Wissen« the run sees, set before it starts (wiki.py chat).
	if err := e.setKnowledge(session.ID, dir, runKnowledge(def)); err != nil {
		return nil, err
	}
	prompt := map[string]any{"text": fill(def.Prompt, v) + tail}
	if len(files) > 0 {
		prompt["files"] = files
	}
	if err := e.api("session.prompt", map[string]string{"sessionID": session.ID}, prompt, nil); err != nil {
		return nil, err
	}
	return &agentRun{ID: session.ID, Agent: agentKey(def), Name: def.Name, Title: title, SessionID: session.ID,
		Version: def.Version, Draft: def.Draft, Scope: def.Scope, Trigger: trigger,
		Directory: dir, Output: output, Board: board, State: "running", Started: now}, nil
}

// jsonEscaped: the values for a template inside JSON (permission rules).
func jsonEscaped(v map[string]string) map[string]string {
	out := map[string]string{}
	for k, s := range v {
		data, _ := json.Marshal(s)
		out[k] = string(data[1 : len(data)-1])
	}
	return out
}

func fileURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/… on Windows
	}
	return "file://" + p
}

// watchRun follows a run until its session is idle: a permission the agent waits for is
// shown in the app; at the end the last reply and whether the file is there.
func (e *env) watchRun(run *agentRun, runs *agentRuns, changed func()) {
	// Central runs (runner.go) are reported by the runner, not kept in this device's history.
	central := run.Scope == "central"
	set := func(f func()) {
		runs.mu.Lock()
		f()
		copy := *run
		runs.mu.Unlock()
		if !central {
			e.saveRun(copy)
		}
		changed()
	}
	defer func() {
		runs.mu.Lock()
		copy := *run
		runs.mu.Unlock()
		if !central {
			e.reportRun(copy)
		}
	}()
	seen := false // the session was seen running: before that an idle one has not started yet
	for {
		time.Sleep(3 * time.Second)
		runs.mu.Lock()
		stopped := run.State == "stopped"
		runs.mu.Unlock()
		var asks []struct {
			ID        string   `json:"id"`
			Action    string   `json:"action"`
			Resources []string `json:"resources"`
			Message   string   `json:"message"`
		}
		if !stopped {
			if err := e.api("session.permission.list", map[string]string{"sessionID": run.SessionID}, nil, &asks); err == nil && len(asks) > 0 {
				a := asks[0]
				set(func() {
					run.State = "waiting"
					run.Permission = &pendingPermission{a.ID, a.Action, a.Resources, a.Message}
				})
				continue
			}
		}
		var active map[string]json.RawMessage
		if err := e.api("session.active", nil, nil, &active); err != nil {
			continue
		}
		if _, busy := active[run.SessionID]; busy {
			seen = true
			set(func() {
				if run.State == "waiting" {
					run.State = "running"
				}
				run.Permission = nil
			})
			continue
		}
		text, outcome := e.lastReply(run.SessionID)
		if !seen && outcome == "" && !stopped && time.Since(run.Started) < time.Minute {
			continue
		}
		// An evaluation: its data file, checked against the page, becomes a state.
		var boardErr error
		reported := ""
		runs.mu.Lock()
		copy := *run
		runs.mu.Unlock()
		if copy.Board && copy.State != "stopped" {
			reported, boardErr = e.finishBoardRunReport(copy)
		}
		set(func() {
			run.Permission = nil
			run.Text = text
			run.Finished = time.Now()
			run.Reported = reported
			switch {
			case run.State == "stopped":
			case run.Board && boardErr == nil:
				run.State = "done"
			case run.Board:
				run.State = "failed"
				run.Error = boardErr.Error()
			case run.Output != "" && exists(run.Output):
				run.State = "done"
			case run.Output != "":
				run.State = "failed"
				run.Error = "Die Datei wurde nicht angelegt."
			case outcome != "" && outcome != "succeeded":
				run.State = "failed"
				run.Error = "Der Agent hat nicht zu Ende gearbeitet (" + outcome + ")."
			default:
				run.State = "done"
			}
		})
		runs.mu.Lock()
		over := *run
		runs.mu.Unlock()
		e.archiveViewRun(over) // a run that is not a chat goes to the archive (chat.go, 4.3b)
		return
	}
}

// lastReply: the text of the newest answer and how the last turn ended.
func (e *env) lastReply(sessionID string) (string, string) {
	var messages []struct {
		Type    string `json:"type"`
		Outcome string `json:"outcome"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if e.api("session.message.list", map[string]string{"sessionID": sessionID}, nil, &messages) != nil {
		return "", ""
	}
	outcome, text := "", ""
	for _, m := range messages { // newest first
		if m.Type == "idle" && outcome == "" {
			outcome = m.Outcome
		}
		if m.Type == "assistant" && text == "" {
			var parts []string
			for _, c := range m.Content {
				if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
					parts = append(parts, c.Text)
				}
			}
			text = strings.Join(parts, "\n\n")
		}
		if outcome != "" && text != "" {
			break
		}
	}
	return text, outcome
}

// opencodeModel: the router names a model by its own id (glm-5.3); opencode knows it by the key
// in opencode.json (provider.llmrouter.models["epos-5.3"].id = "glm-5.3"). A key is kept as it
// is; an id is turned into the key that carries it.
func (e *env) opencodeModel(raw json.RawMessage) json.RawMessage {
	var model map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &model) != nil {
		return raw
	}
	id, _ := model["id"].(string)
	provider, _ := model["providerID"].(string)
	data, err := os.ReadFile(e.configFile())
	if id == "" || provider == "" || err != nil {
		return raw
	}
	doc, err := openDocument(string(data))
	if err != nil {
		return raw
	}
	var models map[string]struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(doc.value([]string{"provider", provider, "models"}), &models) != nil {
		return raw
	}
	if _, ok := models[id]; ok {
		return raw
	}
	// Several keys may carry one id (epos-5.3 and epos-5.3-moa): the shortest, then the first
	// in order, is the plain model.
	best := ""
	for key, m := range models {
		if m.ID == id && (best == "" || len(key) < len(best) || (len(key) == len(best) && key < best)) {
			best = key
		}
	}
	if best == "" {
		return raw
	}
	model["id"] = best
	out, _ := json.Marshal(model)
	return out
}
