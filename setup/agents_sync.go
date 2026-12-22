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
	e.syncCommands(e.commandAgents(got.Agents))
	e.syncSkill()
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

// quoteArg: s as one word of a shell command. On Windows in double quotes, which Git Bash,
// PowerShell and cmd read alike as long as s holds no double quote, dollar sign, backtick or
// backslash – the only values put through it there are wiki names (wikiArg), whose characters
// (wikiNamePattern: letters, digits, space, »_ . -«) never do.
func quoteArg(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return singleQuote(s)
}

// singleQuote: s in single quotes as sh and bash read it.
func singleQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// shellProgram: this program as the start of an automation's shell command, for the shell
// opencode runs it in.
func (e *env) shellProgram() string {
	return shellProgramFor(e.goos, e.cliProgram(), shortPathName, e.gitBash() != "")
}

// shellProgramFor: on Windows opencode runs the command in Git Bash (set up by brain-setup,
// gitbash.go), else in PowerShell or cmd.exe. A bare path with forward slashes works in all of
// them: without spaces as it is, else its 8.3 short form. Without one: in single quotes for
// bash, or the PowerShell form where there is no Git Bash.
func shellProgramFor(goos, path string, short func(string) string, bash bool) string {
	if goos != "windows" {
		return singleQuote(path)
	}
	bare := func(p string) bool { return p != "" && !strings.ContainsAny(p, " &'\"`$;()%^|<>*?[]{}!#,\\") }
	if p := slashPath(goos, path); bare(p) {
		return p
	}
	if p := slashPath(goos, short(path)); bare(p) {
		return p
	}
	if bash {
		return singleQuote(slashPath(goos, path))
	}
	return "& '" + strings.ReplaceAll(path, "'", "''") + "'"
}

type automationInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Trigger struct {
		Type string `json:"type"`
		Cron string `json:"cron"`
		TZ   string `json:"tz"`
	} `json:"trigger"`
	Action struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	} `json:"action"`
}

// stale: an automation of brain-setup whose plan or command is no longer the wanted one (a plan
// changed, an older command) – it is made anew.
func (x automationInfo) stale(cron, tz, command string) bool {
	if x.Trigger.Type == "cron" && cron != "" && (x.Trigger.Cron != cron || (tz != "" && x.Trigger.TZ != "" && x.Trigger.TZ != tz)) {
		return true
	}
	return x.Action.Type == "shell" && command != "" && x.Action.Command != command
}

// syncAutomations keeps one opencode automation per scheduled or event agent of this device and
// per own execution on a schedule or an event: a schedule runs »brain-setup agents run <id>« (or
// »agents exec <id>«; a new unattended session each time, as from the app); an event sends the
// filled prompt. Automations of agents no longer assigned, of executions deleted, or of an older
// version, are deleted. Only automations named by brain-setup are touched.
func (e *env) syncAutomations(data *agentsData, deviceID string) {
	if !exists(e.cliPath()) {
		return
	}
	// One at a time, also across processes: the window, the update service and »brain-setup agents
	// …« of a chat each sync. Two at once both found an automation missing and made it twice
	// (Beta 133, again win-test and mac-test Beta 277 right after an update).
	automationsMu.Lock()
	defer automationsMu.Unlock()
	if unlock := e.waitLock("automations.lock", 60*time.Second); unlock != nil {
		defer unlock()
	}
	var have []automationInfo
	if err := e.api("experimental.automation.list", nil, nil, &have); err != nil {
		e.say("Hinweis: opencode-Automationen nicht lesbar: %v", err)
		return
	}
	type plan struct {
		def     specialAgent
		x       *localExecution
		command string
		values  map[string]string
		mode    string
		sched   *agentSchedule
		event   *agentEvent
	}
	want := map[string]plan{}
	// An event starts nothing while its connector is »Aus«: no automation is kept, and it is
	// asked for again once the connector is back on (faehigkeiten_events.go).
	connectors := map[string]bool{}
	available := func(ev *agentEvent) bool {
		on, seen := connectors[ev.Server]
		if !seen {
			on = !e.connectorOff(ev.Server)
			connectors[ev.Server] = on
		}
		return on
	}
	unavailable := map[string]bool{} // own executions
	for _, a := range data.Agents {
		if (a.Run.Mode == "schedule" && a.Run.Schedule != nil) || (a.Run.Mode == "event" && a.Run.Event != nil) {
			if a.Run.Mode == "event" && a.runsHere(deviceID) && !available(a.Run.Event) {
				data.untry(e, a.ID)
				continue
			}
			if a.runsHere(deviceID) {
				command := "agents run " + a.ID + " --trigger " + a.Run.Mode
				if a.hasFetch() {
					command = "agents board-refresh " + a.ID + " --trigger " + a.Run.Mode
				}
				want[automationName(a)] = plan{def: a, command: command,
					values: a.Run.Values, mode: a.Run.Mode, sched: a.Run.Schedule, event: a.Run.Event}
			}
		}
	}
	if local, err := e.readLocal(); err == nil {
		router := map[string]specialAgent{}
		for _, a := range data.Agents {
			router[a.ID] = a
		}
		live := map[string]specialAgent{}
		for _, a := range local.liveAgents() {
			live[agentKey(a)] = a
		}
		for i := range local.Executions {
			x := &local.Executions[i]
			def, ok := router[x.Agent]
			if !ok {
				def, ok = live[x.Agent]
			}
			if !ok || (x.Mode != "schedule" && x.Mode != "event") {
				continue // an agent no longer assigned or offline: its execution waits
			}
			if x.Mode == "event" && x.Event != nil && !available(x.Event) {
				unavailable[x.ID] = true
				e.untryEvent(x.ID)
				continue
			}
			command := "agents exec " + x.ID + " --trigger " + x.Mode
			if def.hasFetch() {
				// An evaluation with a program: no model, no chat (board_fetch.go).
				command = "agents board-refresh " + agentKey(def) + " --execution " + x.ID + " --trigger " + x.Mode
			}
			p := plan{def: def, x: x, command: command, values: x.Values, mode: x.Mode, sched: x.Schedule, event: x.Event}
			name := execAutomationName(*x, def)
			if x.Mode == "schedule" && x.Schedule != nil {
				// Fixed times with different minutes: one automation per time plan.
				for i, part := range cronParts(x.Schedule.Cron) {
					one := p
					one.sched = &agentSchedule{Cron: part, TZ: x.Schedule.TZ}
					n := name
					if i > 0 {
						n = strings.Replace(name, " (brain-exec ", fmt.Sprintf(" · %d (brain-exec ", i+1), 1)
					}
					want[n] = one
				}
				continue
			}
			want[name] = p
		}
		// Corpora kept up to date on a schedule: »brain-setup wissen sync <name>«, no model.
		// A central collection is planned only on its keeper's device: who is no longer its
		// Verantwortlicher loses the automation here (wissen_keep.go). Without an answer (no list,
		// no router) it stays as it is.
		central := map[string]wikiEntry{}
		if len(local.Wissen) > 0 {
			var list struct {
				Wikis []wikiEntry `json:"wikis"`
			}
			if e.wikiJSON(60*time.Second, &list, "list") == nil {
				for _, w := range list.Wikis {
					if w.Managed {
						central[w.Name] = w
					}
				}
			}
		}
		for _, w := range local.Wissen {
			if w.Schedule == nil || !validWikiName(w.Name) {
				continue
			}
			if c, ok := central[w.Name]; ok {
				if _, keeps, err := e.keeps(c); err == nil && !keeps {
					continue
				}
			}
			for i, part := range cronParts(w.Schedule.Cron) {
				n := wikiAutomationName(w.Name)
				if i > 0 {
					n = strings.Replace(n, " (brain-wiki ", fmt.Sprintf(" · %d (brain-wiki ", i+1), 1)
				}
				command := "wissen sync " + wikiArg(w.Name)
				if w.Summarize == "new" || w.Summarize == "all" {
					command += " --zusammenfassen=" + w.Summarize + " --modell=" + w.summaryModel()
				}
				want[n] = plan{def: specialAgent{Name: "Wissen " + w.Name}, command: command,
					mode: "schedule", sched: &agentSchedule{Cron: part, TZ: w.Schedule.TZ}}
			}
		}
	}
	wantedExec := map[string]bool{}
	for _, p := range want {
		if p.x != nil && p.mode == "schedule" {
			wantedExec[p.x.ID] = true
		}
	}
	redo := map[string]bool{} // own executions whose trigger changed: made anew
	for _, id := range e.eventsRedo() {
		redo[id] = true
	}
	redone := true
	present := map[string]bool{}
	for _, x := range have {
		if m := execTag.FindStringSubmatch(x.Name); m != nil && redo[m[1]] && x.Trigger.Type == "event" {
			if err := e.api("experimental.automation.delete", map[string]string{"automationID": x.ID}, nil, nil); err != nil {
				e.say("Hinweis: Automation %s nicht entfernt: %v", x.Name, err)
				redone = false
			}
			continue
		}
		if !automationTag.MatchString(x.Name) && !execTag.MatchString(x.Name) && !wikiTag.MatchString(x.Name) {
			// Made in a chat for an own execution brain-setup keeps: taken over – removed here,
			// made anew below under its name – so it never runs twice. Others only get a command
			// the shell runs.
			if m := execCommand.FindStringSubmatch(" " + x.Action.Command); x.Action.Type == "shell" && m != nil && wantedExec[m[1]] {
				if err := e.api("experimental.automation.delete", map[string]string{"automationID": x.ID}, nil, nil); err != nil {
					e.say("Hinweis: Automation %s nicht übernommen: %v", x.Name, err)
				}
				continue
			}
			e.mendForeignCommand(x)
			continue
		}
		if p, ok := want[x.Name]; ok {
			cron, tz, command := "", "", ""
			if p.mode == "schedule" && p.sched != nil {
				cron, tz, command = p.sched.Cron, p.sched.TZ, e.shellProgram()+" "+p.command
			}
			if p.event != nil && p.def.isBoard() && x.Action.Type != "shell" {
				// made before 0.30.0: the event of a KI-Applikation without a program started a
				// chat, which never became a state – removed here and asked for anew below
				if p.x != nil {
					e.untryEvent(p.x.ID)
				} else {
					data.untry(e, p.def.ID)
				}
			} else if !x.stale(cron, tz, command) && !present[x.Name] {
				present[x.Name] = true
				continue
			}
			// a second one of the same name (made twice before): removed, one stays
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
	// Why an own execution has no automation – shown at the execution in the app.
	execProblems := map[string]string{}
	defer e.saveExecProblems(execProblems)
	for id := range unavailable {
		execProblems[id] = connectorUnavailable
	}
	if redone && len(redo) > 0 {
		for id := range redo {
			e.untryEvent(id)
		}
		os.Remove(e.eventsRedoFile())
	}
	for _, name := range names {
		if present[name] {
			continue
		}
		p := want[name]
		var err error
		if p.mode == "schedule" && p.sched != nil {
			trigger := map[string]string{"type": "cron", "cron": p.sched.Cron}
			if p.sched.TZ != "" {
				trigger["tz"] = p.sched.TZ
			}
			command := e.shellProgram() + " " + p.command
			err = e.createShellAutomation(name, trigger, command)
		} else if p.event != nil {
			tried := func(tag string) bool { return data.tried(e, tag) }
			if p.x != nil {
				tried = e.eventTried
			}
			shell := ""
			if p.def.isBoard() {
				// an event updates a KI-Applikation like »Neu laden« (its program, or a run of the
				// model whose data become the new state) – never as a chat, which no state comes of
				shell = e.shellProgram() + " " + p.command
			}
			err = e.setupEventAutomation(p.def, p.values, *p.event, name, tried, shell)
		}
		if err != nil {
			e.say("Hinweis: Automation für %s nicht angelegt: %v", p.def.Name, err)
		}
		if p.x != nil {
			execProblems[p.x.ID] = errText(err)
		}
	}
}

// tried: whether the event automation of a router agent was asked for already; else it is noted.
func (data *agentsData) tried(e *env, tag string) bool {
	for _, t := range data.EventTried {
		if t == tag {
			return true
		}
	}
	data.EventTried = append(data.EventTried, tag)
	text, _ := json.MarshalIndent(data, "", "  ")
	writeAtomic(filepath.Join(e.configDir(), agentsFile), append(text, '\n'), 0o600)
	return false
}

var anyTag = regexp.MustCompile(`\(brain-(?:agent|exec) [a-z0-9-]+@[0-9a-z-]+\)$`)

// setupEventAutomation: opencode lets only its automation_create tool, in a local session, watch
// an MCP event – not the HTTP interface. So a session is asked to create it, once per version.
// shell: instead of the prompt, a command (an evaluation with a program, board_fetch.go).
func (e *env) setupEventAutomation(a specialAgent, fixed map[string]string, event agentEvent, name string, tried func(string) bool, shell string) error {
	tag := strings.TrimSuffix(anyTag.FindString(name), ")") // as kept since 0.5.0: "(brain-agent kyc@3"
	if tried(tag) {
		return nil
	}
	values := map[string]string{}
	for k, v := range fixed {
		values[k] = v
	}
	values["date"], values["date.de"], values["home"] = "{{date}}", "{{date.de}}", e.home
	prompt := fill(a.Prompt, values) + "\n\nDas auslösende Ereignis steht unten. Fehlende Angaben liest du daraus; frage niemanden."
	trigger := map[string]any{"type": "event", "server": event.Server, "event": event.Event}
	if len(event.Args) > 0 {
		trigger["args"] = event.Args
	}
	action := map[string]any{"type": "prompt", "prompt": prompt}
	if shell != "" {
		action = map[string]any{"type": "shell", "command": shell}
	}
	spec, _ := json.MarshalIndent(map[string]any{"name": name, "trigger": trigger, "action": action}, "", "  ")
	var session struct {
		ID string `json:"id"`
	}
	if err := e.api("session.create", nil, map[string]any{
		"title":    "Einrichtung: " + a.Name + " (Auslöser)",
		"location": map[string]string{"directory": e.home},
		"metadata": map[string]any{"brainAgent": agentKey(a), "setup": true, "unattended": true},
		// The runs of the automation go by the rules of the session that made it: the connector
		// of the event is theirs to use, also when it is »Auf Anfrage« (faehigkeiten_events.go).
		"permissions": []any{
			map[string]string{"action": "automation_create", "resource": "*", "effect": "allow"},
			eventRule(&event),
			map[string]string{"action": "question", "resource": "*", "effect": "deny"},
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

// reportRun tells the router how a run ended (for the test runs and the overview); runs of own
// agents stay on the device.
func (e *env) reportRun(r agentRun) {
	if r.Scope == localScope || r.Scope == "central" || strings.HasPrefix(r.Agent, localPrefix) || r.Trigger == "test" {
		return
	}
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

// agentsCommand: brain-setup agents sync | run <key> | exec <id> [--trigger schedule|event] (the
// automations call run and exec; they wait for the session and record the run like the app).
func agentsCommand(e *env, o *options) int {
	usage := "brain-setup agents sync | run <id> | exec <ausführung> [--trigger schedule|event] | board-refresh <id> [--execution <ausführung>] | local …"
	// Help is an answer, not a mistake (beta 170, win-test: the model asked `agents local --help`,
	// `board-refresh --help`, `test --help`, got exit 1 each time and counted them as failures).
	if wantsHelp(o) {
		if len(o.values) > 0 && o.values[0] == "local" {
			fmt.Fprintln(e.out, localUsage)
		} else {
			fmt.Fprintln(e.out, usage)
		}
		return exitOK
	}
	if len(o.values) == 0 {
		fmt.Fprintln(e.out, usage)
		return exitProblem
	}
	trigger := o.last("trigger")
	if trigger == "" {
		trigger = "manual"
	}
	switch o.values[0] {
	case "local":
		return localCommand(e, o)
	case "board-refresh":
		// An evaluation anew: its program (no model, no chat), or a run when it has none.
		if len(o.values) < 2 {
			fmt.Fprintln(e.out, usage)
			return exitProblem
		}
		var def *specialAgent
		var values map[string]string
		var err error
		key := e.agentKey(o.values[1])
		execution := strings.TrimSpace(o.last("execution"))
		if execution != "" {
			var x *localExecution
			if x, def, err = e.executionAgent(execution); err == nil && x.Agent != key {
				err = fmt.Errorf("Die Ausführung gehört zu einem anderen Agenten")
			} else if err == nil {
				values = x.Values
			}
		} else if def, err = e.findAgent(key, false); err == nil {
			values = def.Run.Values
		}
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		if def.Output.Type != "board" {
			fmt.Fprintln(e.out, "Das ist keine KI-Applikation.")
			return exitProblem
		}
		if !def.hasFetch() {
			run, err := e.startSpecialAgent(*def, values, trigger)
			if err != nil {
				fmt.Fprintln(e.out, err)
				return exitProblem
			}
			run.Execution = execution
			e.saveRun(*run)
			var runs agentRuns
			runs.list = []*agentRun{run}
			e.watchRun(run, &runs, func() {})
			fmt.Fprintf(e.out, "%s: %s %s\n", def.Name, run.State, run.Error)
			return map[bool]int{true: exitOK, false: exitProblem}[run.State == "done"]
		}
		return boardRefreshCommand(e, *def, boardFetchOptions{Execution: execution, Trigger: trigger, Values: values})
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
		if !changed {
			e.syncLocal()
		}
		defs, _ := e.specialAgents()
		own := 0
		if d, err := e.readLocal(); err == nil {
			own = len(d.liveAgents())
		}
		fmt.Fprintf(e.out, "%d spezialisierte Agenten%s, %d eigene\n", len(defs), map[bool]string{true: " (neu geschrieben)", false: ""}[changed], own)
		return exitOK
	case "run", "exec":
		if len(o.values) < 2 {
			fmt.Fprintln(e.out, usage)
			return exitProblem
		}
		var def *specialAgent
		var values map[string]string
		execution := ""
		var err error
		if o.values[0] == "run" {
			if def, err = e.findAgent(o.values[1], false); err == nil {
				values = def.Run.Values
			}
		} else {
			var x *localExecution
			if x, def, err = e.executionAgent(o.values[1]); err == nil {
				values, execution = x.Values, x.ID
			}
		}
		if err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		if def.hasFetch() {
			return boardRefreshCommand(e, *def, boardFetchOptions{Execution: execution, Trigger: trigger, Values: values})
		}
		run, err := e.startSpecialAgent(*def, values, trigger)
		if err != nil {
			// A run that could not start is in the history too, with its reason.
			now := e.now()
			e.saveRun(agentRun{ID: fmt.Sprintf("fehler-%d", now.UnixNano()), Agent: agentKey(*def), Name: def.Name, Title: def.Name,
				Version: def.Version, Scope: def.Scope, Execution: execution, Trigger: trigger, State: "failed",
				Error: err.Error(), Started: now, Finished: now})
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		run.Execution = execution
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
	fmt.Fprintln(e.out, usage)
	return exitProblem
}

// ownCommand: a shell command that runs this program's agents, e.g. made by an LLM in a chat with
// automation_create: the program (quoted or not) and »agents exec|run …«.
var ownCommand = regexp.MustCompile(`^\s*(?:&\s*)?["']?([^"']*brain-setup(?:\.exe)?)["']?\s+(agents\s+(?:exec|run)\s+.*)$`)

// mendForeignCommand: an automation brain-setup did not name but that runs its agents keeps its
// name and plan; only a command the shell cannot run (an old form) is written anew.
func (e *env) mendForeignCommand(x automationInfo) {
	m := ownCommand.FindStringSubmatch(x.Action.Command)
	if x.Action.Type != "shell" || m == nil || x.Trigger.Type != "cron" {
		return
	}
	want := e.shellProgram() + " " + strings.TrimSpace(m[2])
	if x.Action.Command == want {
		return
	}
	trigger := map[string]string{"type": "cron", "cron": x.Trigger.Cron}
	if x.Trigger.TZ != "" {
		trigger["tz"] = x.Trigger.TZ
	}
	if err := e.createShellAutomation(x.Name, trigger, want); err != nil {
		e.say("Hinweis: Automation %s nicht erneuert: %v", x.Name, err)
		return
	}
	if err := e.api("experimental.automation.delete", map[string]string{"automationID": x.ID}, nil, nil); err != nil {
		e.say("Hinweis: alte Automation %s nicht entfernt: %v", x.Name, err)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// execProblemsFile: per own execution the reason its automation could not be made, last sync.
func (e *env) execProblemsFile() string { return filepath.Join(e.base, "exec-problems.json") }

func (e *env) saveExecProblems(problems map[string]string) {
	keep := map[string]string{}
	for id, text := range problems {
		if text != "" {
			keep[id] = tailText(text, 1500)
		}
	}
	data, _ := json.Marshal(keep)
	writeAtomic(e.execProblemsFile(), data, 0o600)
}

func (e *env) execProblems() map[string]string {
	out := map[string]string{}
	if data, err := os.ReadFile(e.execProblemsFile()); err == nil {
		json.Unmarshal(data, &out)
	}
	return out
}

// ---- the session of the shell automations ----------------------------------------------------

// opencode (≥ 2.4.3) takes a shell automation only with a session it belongs to (»A shell action
// needs a session«). All of brain-setup's hang on one session of their own, hidden in the app's
// chat list (metadata.setup); its id is kept and the session made anew when it is gone.
func (e *env) automationSessionFile() string { return filepath.Join(e.base, "automation-session.json") }

func (e *env) automationSession() (string, error) {
	var kept struct {
		ID string `json:"id"`
	}
	if data, err := os.ReadFile(e.automationSessionFile()); err == nil {
		json.Unmarshal(data, &kept)
	}
	if kept.ID != "" {
		var s struct {
			ID string `json:"id"`
		}
		if e.api("session.get", map[string]string{"sessionID": kept.ID}, nil, &s) == nil && s.ID == kept.ID {
			return kept.ID, nil
		}
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := e.api("session.create", nil, map[string]any{
		"title":    "Brain-Agent: Automationen",
		"location": map[string]string{"directory": e.home},
		"metadata": map[string]any{"setup": true, "unattended": true},
	}, &made); err != nil {
		return "", err
	}
	if made.ID == "" {
		return "", fmt.Errorf("keine Sitzung für die Automationen")
	}
	data, _ := json.Marshal(map[string]string{"id": made.ID})
	writeAtomic(e.automationSessionFile(), data, 0o600)
	return made.ID, nil
}

// createShellAutomation makes a cron automation that runs a command, in brain-setup's session.
func (e *env) createShellAutomation(name string, trigger map[string]string, command string) error {
	session, err := e.automationSession()
	if err != nil {
		return err
	}
	return e.api("experimental.automation.create", nil, map[string]any{
		"sessionID": session, "name": name, "directory": e.home, "trigger": trigger,
		"action": map[string]string{"type": "shell", "command": command},
	}, nil)
}
