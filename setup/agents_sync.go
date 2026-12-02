package main

// The specialised agents come from the LLM router (since 0.5.0): the update service asks every
// minute which agents the router assigns to this user and keeps three things in step with it –
// brain-agents.json (the app's cards), a command per agent for the normal chat (/kyc asks its
// fields there), and an opencode automation per agent that runs on a schedule or an MCP event.
// Nothing here runs an agent on its own: the app and the automations start ordinary sessions of
// the local opencode service.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// agentsCall: the router's agent list beside the device report (/v1/devices/report → /v1/agents).
func agentsCall(m *manifest, suffix string) *serviceCall {
	if m == nil || m.Report == nil {
		return nil
	}
	c := *m.Report
	c.Path = strings.TrimSuffix(c.Path, "/devices/report") + "/agents" + suffix
	return &c
}

// request is e.call with extra headers and the status: the agent list answers 304.
func (e *env) request(c *serviceCall, method, query string, body []byte, header map[string]string) (int, []byte, error) {
	base := e.credentialValue(credential{File: c.URLFile})
	key := e.credentialValue(credential{File: c.KeyFile})
	if base == "" || key == "" {
		return 0, nil, fmt.Errorf("Zugangsdaten fehlen")
	}
	address := strings.TrimRight(base, "/") + c.Path
	if query != "" {
		address += "?" + query
	}
	var reader io.Reader
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req, err := http.NewRequest(method, address, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "brain-setup/"+version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserKeyFile != "" {
		if user := e.credentialValue(credential{File: c.UserKeyFile}); user != "" {
			req.Header.Set("x-user-token", user)
		}
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("nicht erreichbar")
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return res.StatusCode, data, nil
}

// syncAgents fetches the assigned agents and brings file, commands and automations in step.
// changed: the definitions are new. An older router (404) or no credentials change nothing.
func (e *env) syncAgents(m *manifest, force bool) (changed bool, err error) {
	call := agentsCall(m, "")
	st := e.loadState()
	if call == nil || st.DeviceID == "" {
		return false, nil
	}
	have, _ := e.readAgentsData()
	if have == nil {
		have = &agentsData{}
	}
	header := map[string]string{}
	if have.Etag != "" && !force {
		header["If-None-Match"] = have.Etag
	}
	status, data, err := e.request(call, "GET", "device_id="+url.QueryEscape(st.DeviceID), nil, header)
	if err != nil {
		return false, err
	}
	switch {
	case status == http.StatusNotModified:
		return false, nil
	case status == 404:
		return false, nil // a router without agents
	case status != 200:
		return false, fmt.Errorf("Agenten vom Router: HTTP %d", status)
	}
	var got agentsData
	if err := json.Unmarshal(data, &got); err != nil {
		return false, fmt.Errorf("Agenten vom Router: unerwartete Antwort")
	}
	got.Fetched = e.now().Format(time.RFC3339)
	got.EventTried = have.EventTried
	if got.Agents == nil {
		got.Agents = []specialAgent{}
	}
	text, _ := json.MarshalIndent(&got, "", "  ")
	if err := writeAtomic(filepath.Join(e.configDir(), agentsFile), append(text, '\n'), 0o600); err != nil {
		return false, err
	}
	e.syncCommands(got.Agents)
	e.syncAutomations(&got, st.DeviceID)
	return true, nil
}

// ---- commands: the agent in the normal chat ---------------------------------------------------

const commandMark = "<!-- brain-setup: spezialisierter Agent"

var commandName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// syncCommands writes commands/<id>.md for every agent that can be started by hand: typed as
// /<id> in a normal chat, it asks the fields with opencode's question tool and then does the
// task – with questions and the PII review as in any chat. A file of the same name the user
// made is left alone; commands of agents no longer assigned are removed.
func (e *env) syncCommands(agents []specialAgent) {
	dir := filepath.Join(e.configDir(), "commands")
	want := map[string]bool{}
	for _, a := range agents {
		if !a.Run.startable() || !commandName.MatchString(a.ID) {
			continue
		}
		file := filepath.Join(dir, a.ID+".md")
		if data, err := os.ReadFile(file); err == nil && !strings.Contains(string(data), commandMark) {
			e.say("Hinweis: Befehl /%s nicht angelegt – %s gehört nicht brain-setup", a.ID, file)
			continue
		}
		want[a.ID+".md"] = true
		os.MkdirAll(dir, 0o755)
		a.Model = e.opencodeModel(a.Model)
		text := commandText(a)
		if data, err := os.ReadFile(file); err == nil && string(data) == text {
			continue
		}
		if err := writeAtomic(file, []byte(text), 0o644); err != nil {
			e.say("Hinweis: Befehl /%s: %v", a.ID, err)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name := entry.Name()
		if want[name] || !strings.HasSuffix(name, ".md") {
			continue
		}
		file := filepath.Join(dir, name)
		if data, err := os.ReadFile(file); err == nil && strings.Contains(string(data), commandMark) {
			os.Remove(file)
		}
	}
}

func yamlText(s string) string {
	data, _ := json.Marshal(strings.Join(strings.Fields(s), " "))
	return string(data)
}

func commandText(a specialAgent) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("description: " + yamlText(a.Name+" – "+a.Description) + "\n")
	if a.Agent != "" {
		b.WriteString("agent: " + a.Agent + "\n")
	}
	var model struct {
		ID       string `json:"id"`
		Provider string `json:"providerID"`
	}
	if json.Unmarshal(a.Model, &model) == nil && model.ID != "" && model.Provider != "" {
		b.WriteString("model: " + model.Provider + "/" + model.ID + "\n")
	}
	b.WriteString("---\n")
	fmt.Fprintf(&b, "%s %s, Version %d – wird von brain-setup geschrieben, Änderungen gehen verloren -->\n\n", commandMark, a.ID, a.Version)
	fmt.Fprintf(&b, "Du führst den spezialisierten Agenten „%s“ aus.\n\n", a.Name)
	if len(a.Inputs) > 0 {
		b.WriteString("Erfrage zuerst mit dem Werkzeug question die Angaben, die unten noch nicht stehen – möglichst in einer einzigen Frage mit allen Feldern:\n\n")
		for _, in := range a.Inputs {
			line := "- " + in.Label + " (`" + in.ID + "`"
			if in.Required {
				line += ", Pflicht"
			} else {
				line += ", optional"
			}
			switch in.Type {
			case "date":
				line += ", Datum"
			case "folder":
				line += ", Ordner"
			case "file":
				line += ", Datei"
			}
			line += ")"
			if len(in.Options) > 0 {
				var opts []string
				for _, o := range in.Options {
					opts = append(opts, o.Label+" = `"+o.Value+"`")
				}
				line += ": " + strings.Join(opts, ", ")
			}
			if in.Default != "" {
				line += " – Vorgabe `" + in.Default + "`"
			}
			if in.Hint != "" {
				line += " – " + in.Hint
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\nSchon angegeben: $ARGUMENTS\n\n")
	}
	b.WriteString("Setze dann im Auftrag unten die Platzhalter in doppelten geschweiften Klammern ein: `{{feld}}` ist der Wert, `{{feld|Ersatz}}` der Ersatz, wenn er leer ist, `{{feld.de}}` ein Datum als TT.MM.JJJJ, `{{feld.label}}` der angezeigte Text einer Auswahl, `{{date}}` das heutige Datum als JJJJ-MM-TT, `{{date.de}}` als TT.MM.JJJJ, `{{home}}` der Benutzerordner.")
	if a.Output.Type == "file" {
		fmt.Fprintf(&b, " `{{output.folder}}` ist `%s`, `{{output.name}}` ist `%s` (ohne Zeichen, die Dateisysteme ablehnen; gibt es die Datei schon, mit _2, _3 …), `{{output.file}}` beides zusammen, `{{output.stem}}` der Name ohne Endung.", a.Output.Folder, a.Output.Name)
	}
	b.WriteString("\n\n## Auftrag\n\n")
	b.WriteString(a.Prompt + "\n")
	return b.String()
}

// ---- automations: schedule and event ----------------------------------------------------------

var automationTag = regexp.MustCompile(`\(brain-agent ([a-z0-9-]+)@([0-9a-z-]+)\)$`)

func automationName(a specialAgent) string {
	ver := fmt.Sprint(a.Version)
	if a.Draft {
		ver = "test" + ver
	}
	return fmt.Sprintf("Brain-Agent %s (brain-agent %s@%s)", a.Name, a.ID, ver)
}

func (a specialAgent) runsHere(deviceID string) bool {
	if len(a.Run.Devices) == 0 {
		return true
	}
	for _, d := range a.Run.Devices {
		if d == deviceID {
			return true
		}
	}
	return false
}

func quoteArg(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type automationInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// syncAutomations keeps one opencode automation per scheduled or event agent of this device:
// a schedule runs »brain-setup agents run <id>« (a new unattended session each time, as from the
// app); an event sends the filled prompt. Automations of agents no longer assigned, or of an
// older version, are deleted. Only automations named by brain-setup are touched.
func (e *env) syncAutomations(data *agentsData, deviceID string) {
	if !exists(e.cliPath()) {
		return
	}
	var have []automationInfo
	if err := e.api("experimental.automation.list", nil, nil, &have); err != nil {
		e.say("Hinweis: opencode-Automationen nicht lesbar: %v", err)
		return
	}
	want := map[string]specialAgent{}
	for _, a := range data.Agents {
		if (a.Run.Mode == "schedule" && a.Run.Schedule != nil) || (a.Run.Mode == "event" && a.Run.Event != nil) {
			if a.runsHere(deviceID) {
				want[automationName(a)] = a
			}
		}
	}
	present := map[string]bool{}
	for _, x := range have {
		if !automationTag.MatchString(x.Name) {
			continue
		}
		if _, ok := want[x.Name]; ok {
			present[x.Name] = true
			continue
		}
		if err := e.api("experimental.automation.delete", map[string]string{"automationID": x.ID}, nil, nil); err != nil {
			e.say("Hinweis: Automation %s nicht entfernt: %v", x.Name, err)
		}
	}
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if present[name] {
			continue
		}
		a := want[name]
		var err error
		if a.Run.Mode == "schedule" {
			trigger := map[string]string{"type": "cron", "cron": a.Run.Schedule.Cron}
			if a.Run.Schedule.TZ != "" {
				trigger["tz"] = a.Run.Schedule.TZ
			}
			command := quoteArg(e.cliProgram()) + " agents run " + a.ID + " --trigger schedule"
			err = e.api("experimental.automation.create", nil, map[string]any{
				"name": name, "directory": e.home, "trigger": trigger,
				"action": map[string]string{"type": "shell", "command": command},
			}, nil)
		} else {
			err = e.setupEventAutomation(data, a, name)
		}
		if err != nil {
			e.say("Hinweis: Automation für %s nicht angelegt: %v", a.Name, err)
		}
	}
}

// setupEventAutomation: opencode lets only its automation_create tool, in a local session, watch
// an MCP event – not the HTTP interface. So a session is asked to create it, once per version.
func (e *env) setupEventAutomation(data *agentsData, a specialAgent, name string) error {
	tag := strings.TrimSuffix(automationTag.FindStringSubmatch(name)[0], ")")
	for _, t := range data.EventTried {
		if t == tag {
			return nil
		}
	}
	data.EventTried = append(data.EventTried, tag)
	text, _ := json.MarshalIndent(data, "", "  ")
	writeAtomic(filepath.Join(e.configDir(), agentsFile), append(text, '\n'), 0o600)

	values := map[string]string{}
	for k, v := range a.Run.Values {
		values[k] = v
	}
	values["date"], values["date.de"], values["home"] = "{{date}}", "{{date.de}}", e.home
	prompt := fill(a.Prompt, values) + "\n\nDas auslösende Ereignis steht unten. Fehlende Angaben liest du daraus; frage niemanden."
	trigger := map[string]any{"type": "event", "server": a.Run.Event.Server, "event": a.Run.Event.Event}
	if len(a.Run.Event.Args) > 0 {
		trigger["args"] = a.Run.Event.Args
	}
	spec, _ := json.MarshalIndent(map[string]any{
		"name": name, "trigger": trigger, "action": map[string]any{"type": "prompt", "prompt": prompt},
	}, "", "  ")
	var session struct {
		ID string `json:"id"`
	}
	if err := e.api("session.create", nil, map[string]any{
		"title":    "Einrichtung: " + a.Name + " (Auslöser)",
		"location": map[string]string{"directory": e.home},
		"metadata": map[string]any{"brainAgent": a.ID, "setup": true, "unattended": true},
		"permissions": []map[string]string{
			{"action": "automation_create", "resource": "*", "effect": "allow"},
			{"action": "question", "resource": "*", "effect": "deny"},
		},
	}, &session); err != nil {
		return err
	}
	return e.api("session.prompt", map[string]string{"sessionID": session.ID}, map[string]string{
		"text": "Lege mit dem Werkzeug automation_create genau diese Automation an und tu sonst nichts. Antworte danach nur mit „angelegt“ oder dem Fehler.\n\n```json\n" + string(spec) + "\n```",
	}, nil)
}

// ---- runs: one list for the app and the automations -----------------------------------------

var runsMu sync.Mutex

func (e *env) runsFile() string { return filepath.Join(e.base, "runs.json") }

func (e *env) loadRuns() []agentRun {
	var list []agentRun
	data, err := os.ReadFile(e.runsFile())
	if err == nil {
		json.Unmarshal(data, &list)
	}
	return list
}

// keptRuns: how many runs runs.json holds – the history of the app.
const keptRuns = 500

// saveRun replaces the run of the same ID or adds it; the newest keptRuns are kept.
func (e *env) saveRun(r agentRun) {
	runsMu.Lock()
	defer runsMu.Unlock()
	list := e.loadRuns()
	found := false
	for i := range list {
		if list[i].ID == r.ID {
			list[i], found = r, true
		}
	}
	if !found {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Started.After(list[j].Started) })
	if len(list) > keptRuns {
		list = list[:keptRuns]
	}
	data, _ := json.MarshalIndent(list, "", "  ")
	writeAtomic(e.runsFile(), data, 0o600)
}

// reportRun tells the router how a run ended (for the test runs and the overview).
func (e *env) reportRun(r agentRun) {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	call := agentsCall(m, "/runs")
	if err != nil || call == nil || st.DeviceID == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{
		"device_id": st.DeviceID, "agent_id": r.Agent, "version": r.Version, "draft": r.Draft,
		"trigger": r.Trigger, "state": r.State, "started": r.Started.Format(time.RFC3339),
		"finished": r.Finished.Format(time.RFC3339), "error": r.Error,
	})
	e.request(call, "POST", "", body, nil)
}

// agentsCommand: brain-setup agents sync | run <id> [--trigger schedule] (the automations call
// run; it waits for the session and records the run like the app).
func agentsCommand(e *env, o *options) int {
	if len(o.values) == 0 {
		fmt.Fprintln(e.out, "brain-setup agents sync | run <id> [--trigger schedule|event]")
		return exitProblem
	}
	switch o.values[0] {
	case "sync":
		set, st := e.loadSettings(), e.loadState()
		m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		changed, err := e.syncAgents(m, true)
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		defs, _ := e.specialAgents()
		fmt.Fprintf(e.out, "%d spezialisierte Agenten%s\n", len(defs), map[bool]string{true: " (neu geschrieben)", false: ""}[changed])
		return exitOK
	case "run":
		if len(o.values) < 2 {
			fmt.Fprintln(e.out, "brain-setup agents run <id>")
			return exitProblem
		}
		def, err := e.specialAgent(o.values[1])
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		trigger := o.last("trigger")
		if trigger == "" {
			trigger = "manual"
		}
		run, err := e.startSpecialAgent(*def, def.Run.Values, trigger)
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		e.saveRun(*run)
		var runs agentRuns
		runs.list = []*agentRun{run}
		e.watchRun(run, &runs, func() {})
		fmt.Fprintf(e.out, "%s: %s %s\n", def.Name, run.State, run.Output)
		if run.State != "done" {
			return exitProblem
		}
		return exitOK
	}
	fmt.Fprintln(e.out, "brain-setup agents sync | run <id>")
	return exitProblem
}
