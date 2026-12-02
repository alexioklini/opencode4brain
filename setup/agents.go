package main

// Specialised agents: a form in the app, a prompt for opencode. The definitions are made
// centrally (setup/agents/ in the repository), travel signed in the manifest and lie on the
// device as brain-agents.json in the opencode configuration folder. A run is an ordinary
// opencode session of the background service – created, prompted and watched over its API,
// as if the user had typed the prompt; nothing is executed here.

import (
	"encoding/json"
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
	Type   string `json:"type"`             // text | file
	Folder string `json:"folder,omitempty"` // template, e.g. {{ort}}
	Name   string `json:"name,omitempty"`   // template of the file name, e.g. KYC_{{nachname}}.{{format}}
}

type specialAgent struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon,omitempty"` // SVG
	Agent       string            `json:"agent,omitempty"`
	Model       json.RawMessage   `json:"model,omitempty"`
	Title       string            `json:"title,omitempty"` // template of the session title
	Inputs      []agentInput      `json:"inputs"`
	Prompt      string            `json:"prompt"`
	Output      agentOutput       `json:"output"`
	Permissions []json.RawMessage `json:"permissions,omitempty"`
}

// specialAgents reads brain-agents.json; nil without the file.
func (e *env) specialAgents() ([]specialAgent, error) {
	data, err := os.ReadFile(filepath.Join(e.configDir(), agentsFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Agents []specialAgent `json:"agents"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s ist kein gültiges JSON: %v", agentsFile, err)
	}
	return file.Agents, nil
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
	s = strings.Trim(strings.Join(strings.Fields(s), "_"), "._-")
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
	State      string             `json:"state"`            // running, waiting, done, failed, stopped
	Text       string             `json:"text,omitempty"`   // the last reply
	Error      string             `json:"error,omitempty"`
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

// startSpecialAgent checks the values against the form, fills the prompt, and starts the session.
func (e *env) startSpecialAgent(def specialAgent, values map[string]string) (*agentRun, error) {
	if !exists(e.cliPath()) {
		return nil, fmt.Errorf("Brain-Agent ist nicht installiert")
	}
	v := map[string]string{}
	var files []map[string]string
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
		case "file":
			val = filepath.Clean(e.expandHome(val))
			if info, err := os.Stat(val); err != nil || info.IsDir() {
				return nil, fmt.Errorf("„%s“: Datei nicht gefunden", in.Label)
			}
			files = append(files, map[string]string{"uri": fileURI(val), "name": filepath.Base(val)})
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
	title := def.Name
	if def.Title != "" {
		title = fill(def.Title, v)
	}

	create := map[string]any{
		"title":    title,
		"location": map[string]string{"directory": dir},
		"metadata": map[string]string{"brainAgent": def.ID},
	}
	if def.Agent != "" {
		create["agent"] = def.Agent
	}
	if len(def.Model) > 0 {
		create["model"] = def.Model
	}
	if len(def.Permissions) > 0 {
		var rules []json.RawMessage
		for _, p := range def.Permissions {
			rules = append(rules, json.RawMessage(fill(string(p), jsonEscaped(v))))
		}
		create["permissions"] = rules
	}
	var session struct {
		ID string `json:"id"`
	}
	if err := e.api("session.create", nil, create, &session); err != nil {
		return nil, err
	}
	prompt := map[string]any{"text": fill(def.Prompt, v)}
	if len(files) > 0 {
		prompt["files"] = files
	}
	if err := e.api("session.prompt", map[string]string{"sessionID": session.ID}, prompt, nil); err != nil {
		return nil, err
	}
	return &agentRun{ID: session.ID, Agent: def.ID, Name: def.Name, Title: title, SessionID: session.ID,
		Directory: dir, Output: output, State: "running", Started: now}, nil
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
	set := func(f func()) {
		runs.mu.Lock()
		f()
		runs.mu.Unlock()
		changed()
	}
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
		set(func() {
			run.Permission = nil
			run.Text = text
			run.Finished = time.Now()
			switch {
			case run.State == "stopped":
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
