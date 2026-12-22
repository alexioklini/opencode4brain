package main

// »Skills« and »Konnektoren«, wave 2b (docs/plan-skills-konnektoren.md): the events a connector
// can raise, and the agents that start on them.
//
//   - opencode keeps the list to itself (docs/plan-skills-konnektoren-0-ergebnis.md, 5), so the
//     connector is asked here, as opencode 2.4.4 asks it: server/discover, and events/list when
//     it names the extension io.modelcontextprotocol/events (SEP-3415, protocol 2026-07-28). A
//     program on this device is started for that and ended again; an address in the net is asked
//     with the headers of its entry, or – signed in with the browser – with the access data the
//     service keeps. Those are used for this one request to this one address and are neither
//     logged nor handed to the window.
//   - Whatever goes wrong gives an empty list; the reason goes to the log only.
//   - An event with its filters is what »Wenn etwas passiert« of an execution stores (event:
//     {server, event, args}); the filters come from the schema of its arguments as plain fields.
//   - The lists are kept in memory for some minutes and asked anew when a connector changes.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	eventsExtension      = "io.modelcontextprotocol/events"
	eventsProtocol       = "2026-07-28"
	connectorUnavailable = "Konnektor nicht verfügbar"
	eventUnknown         = "Dieses Ereignis gibt es bei diesem Konnektor nicht"
	maxEventsAnswer      = 4 << 20
	maxEvents            = 200
	maxEventFields       = 30
	maxEventOptions      = 100
)

var (
	// Variables so that tests need not wait.
	eventsLimit     = 8 * time.Second  // for one connector, all in all
	eventsKeep      = 5 * time.Minute  // a list that came
	eventsKeepEmpty = 60 * time.Second // none came: asked again sooner
	errNoEvents     = errors.New("keine Ereignisse")
	eventsMu        sync.Mutex
	eventsCache     = map[string]*eventsEntry{}
)

type eventsEntry struct {
	mu    sync.Mutex // one question to a connector at a time
	mark  string     // the entry the list was asked with
	until time.Time
	list  []connectorEvent
}

// eventField: one filter of an event as a field of the form.
type eventField struct {
	Name     string   `json:"name"`
	Title    string   `json:"title,omitempty"`
	Type     string   `json:"type"` // text · number · select · bool
	Options  []string `json:"options,omitempty"`
	Numeric  bool     `json:"numeric,omitempty"` // the options are numbers
	Required bool     `json:"required,omitempty"`
}

type eventAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type connectorEvent struct {
	Name        string       `json:"name"`
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	Fields      []eventField `json:"fields"`
	Agents      []eventAgent `json:"agents"`
}

// ---- the schema of the arguments as fields ---------------------------------------------------

// objectMembers: the members of a JSON object in the order they stand.
func objectMembers(raw json.RawMessage) (keys []string, values map[string]json.RawMessage) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil
	}
	values = map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		var v json.RawMessage
		if err != nil || !ok || dec.Decode(&v) != nil {
			return nil, nil
		}
		if _, twice := values[key]; !twice {
			keys = append(keys, key)
		}
		values[key] = v
	}
	return keys, values
}

func cutText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// schemaFields makes the fields out of the schema of an event's arguments: texts, numbers,
// choices and yes/no. What a form cannot hold (lists, objects) is left out.
func schemaFields(schema json.RawMessage) []eventField {
	fields := []eventField{}
	var s struct {
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if json.Unmarshal(schema, &s) != nil {
		return fields
	}
	required := map[string]bool{}
	for _, name := range s.Required {
		required[name] = true
	}
	keys, props := objectMembers(s.Properties)
	for _, name := range keys {
		if len(fields) >= maxEventFields {
			break
		}
		var p struct {
			Type  json.RawMessage   `json:"type"`
			Title string            `json:"title"`
			Enum  []json.RawMessage `json:"enum"`
		}
		if name == "" || len([]rune(name)) > 100 || json.Unmarshal(props[name], &p) != nil {
			continue
		}
		kind := ""
		var one string
		var many []string
		if json.Unmarshal(p.Type, &one) == nil {
			kind = one
		} else if json.Unmarshal(p.Type, &many) == nil {
			for _, t := range many {
				if t != "null" && kind == "" {
					kind = t
				}
			}
		}
		f := eventField{Name: name, Title: cutText(p.Title, 100), Required: required[name]}
		switch {
		case len(p.Enum) > 0:
			f.Type, f.Numeric = "select", true
			for _, raw := range p.Enum {
				var text string
				var number json.Number
				raw = bytes.TrimSpace(raw)
				switch {
				case len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &text) == nil:
					f.Numeric = false
				case len(raw) > 0 && (raw[0] == '-' || (raw[0] >= '0' && raw[0] <= '9')) && json.Unmarshal(raw, &number) == nil:
					text = number.String()
				default:
					continue // null, true, a list: nothing to choose
				}
				if len(f.Options) < maxEventOptions {
					f.Options = append(f.Options, text)
				}
			}
			if len(f.Options) == 0 {
				continue
			}
		case kind == "integer" || kind == "number":
			f.Type = "number"
		case kind == "boolean":
			f.Type = "bool"
		case kind == "string" || kind == "":
			f.Type = "text"
		default:
			continue
		}
		fields = append(fields, f)
	}
	return fields
}

// parseEvents: what events/list answered, as the window shows it. Only events opencode can
// start an agent on (delivery »push«, or none named).
func parseEvents(raw []json.RawMessage) []connectorEvent {
	list, seen := []connectorEvent{}, map[string]bool{}
	for _, one := range raw {
		var ev struct {
			Name        string          `json:"name"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			Delivery    []string        `json:"delivery"`
			InputSchema json.RawMessage `json:"inputSchema"`
		}
		if json.Unmarshal(one, &ev) != nil || strings.TrimSpace(ev.Name) == "" || len(ev.Name) > 200 || seen[ev.Name] || len(list) >= maxEvents {
			continue
		}
		push := len(ev.Delivery) == 0
		for _, d := range ev.Delivery {
			push = push || d == "push"
		}
		if !push {
			continue
		}
		seen[ev.Name] = true
		list = append(list, connectorEvent{Name: ev.Name, Title: cutText(ev.Title, 120), Description: cutText(ev.Description, 300),
			Fields: schemaFields(ev.InputSchema), Agents: []eventAgent{}})
	}
	return list
}

// ---- asking a connector ----------------------------------------------------------------------

// rpcCall sends one request and answers with its result.
type rpcCall func(method string, params map[string]any) (json.RawMessage, error)

type rpcAnswer struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
}

// answerOf: the answer to request id among what a connector sent (it may send messages of its
// own in between).
func answerOf(raw []byte, id int) (json.RawMessage, bool, error) {
	var m rpcAnswer
	if json.Unmarshal(bytes.TrimSpace(raw), &m) != nil || m.Method != "" || string(m.ID) != fmt.Sprint(id) {
		return nil, false, nil
	}
	if m.Error != nil {
		return nil, true, fmt.Errorf("Fehler %d", m.Error.Code)
	}
	return m.Result, true, nil
}

func rpcRequest(id int, method string, params map[string]any) []byte {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]string{"io.modelcontextprotocol/protocolVersion": eventsProtocol}
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return data
}

// listEvents: server/discover, then events/list page by page. errNoEvents: the connector does
// not offer events.
func listEvents(call rpcCall) ([]json.RawMessage, error) {
	found, err := call("server/discover", nil)
	if err != nil {
		return nil, err
	}
	var d struct {
		Capabilities struct {
			Extensions map[string]json.RawMessage `json:"extensions"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(found, &d) != nil || d.Capabilities.Extensions[eventsExtension] == nil {
		return nil, errNoEvents
	}
	var all []json.RawMessage
	cursor := ""
	for page := 0; page < 20; page++ {
		var params map[string]any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		res, err := call("events/list", params)
		if err != nil {
			return nil, err
		}
		var r struct {
			Events     []json.RawMessage `json:"events"`
			NextCursor string            `json:"nextCursor"`
		}
		if json.Unmarshal(res, &r) != nil {
			return nil, errors.New("unlesbare Antwort")
		}
		all = append(all, r.Events...)
		if r.NextCursor == "" || r.NextCursor == cursor || len(all) > maxEvents {
			break
		}
		cursor = r.NextCursor
	}
	return all, nil
}

// eventsStdio starts the program of a connector, asks it and ends it – whatever it does.
// talk: what to ask over the connection (listEvents for the events, guideTalk for the guide).
func (e *env) eventsStdio(ctx context.Context, c connectorEntry, talk func(rpcCall) ([]json.RawMessage, error)) ([]json.RawMessage, error) {
	var command []string
	var environment map[string]string
	json.Unmarshal(c.raw["command"], &command)
	json.Unmarshal(c.raw["environment"], &environment)
	if len(command) == 0 || command[0] == "" {
		return nil, errors.New("kein Programm")
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = os.Environ()
	for k, v := range environment {
		cmd.Env = append(cmd.Env, k+"="+e.substitute(v, e.configDir()))
	}
	cmd.Dir = e.home
	if dir := c.str("cwd"); dir != "" {
		cmd.Dir = dir
	}
	hideWindow(cmd)
	ownGroup(cmd)
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New("Programm startet nicht")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errors.New("Programm startet nicht")
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("Programm startet nicht")
	}
	over := make(chan struct{})
	defer func() {
		close(over)
		stdin.Close()
		killGroup(cmd) // and whatever it started
		cmd.Wait()
	}()
	lines := make(chan []byte, 8)
	go func() {
		defer close(lines)
		r, total := bufio.NewReaderSize(stdout, 64<<10), 0
		for {
			line, err := r.ReadBytes('\n')
			if total += len(line); total > maxEventsAnswer {
				return
			}
			if len(bytes.TrimSpace(line)) > 0 {
				select {
				case lines <- line:
				case <-over:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	id := 0
	return talk(func(method string, params map[string]any) (json.RawMessage, error) {
		id++
		sent := make(chan error, 1)
		go func() { _, err := stdin.Write(append(rpcRequest(id, method, params), '\n')); sent <- err }()
		for {
			select {
			case <-ctx.Done():
				return nil, errors.New("keine Antwort in der Zeit")
			case err := <-sent:
				if err != nil {
					return nil, errors.New("Programm nimmt nichts an")
				}
				sent = nil
			case line, ok := <-lines:
				if !ok {
					return nil, errors.New("Programm hat sich beendet")
				}
				if res, mine, err := answerOf(line, id); mine {
					return res, err
				}
			}
		}
	})
}

// sameOrigin: two addresses of the same scheme and host.
func sameOrigin(a, b string) bool {
	x, err1 := url.Parse(a)
	y, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && x.Host != "" && strings.EqualFold(x.Scheme, y.Scheme) && strings.EqualFold(x.Host, y.Host)
}

// connectorToken: the access data the service keeps for a connector the user signed in to with
// the browser, "" when there are none. Only for the request to that connector's own address.
func (e *env) connectorToken(name, address string) string {
	list, err := e.mcpList()
	if err != nil {
		return ""
	}
	id := ""
	for _, s := range list {
		if s.Name == name {
			id = s.IntegrationID
		}
	}
	if id == "" {
		return ""
	}
	var creds []struct {
		IntegrationID string `json:"integrationID"`
		Value         struct {
			Access string `json:"access"`
		} `json:"value"`
		Metadata struct {
			ServerURL string `json:"serverUrl"`
		} `json:"metadata"`
	}
	if e.oc("GET", "/api/credential", nil, &creds) != nil {
		return ""
	}
	for _, c := range creds {
		if c.IntegrationID == id && c.Value.Access != "" && (c.Metadata.ServerURL == "" || sameOrigin(c.Metadata.ServerURL, address)) {
			return c.Value.Access
		}
	}
	return ""
}

// eventsHTTP asks a connector in the net. No error here carries the address, a header or what
// the connector answered.
func (e *env) eventsHTTP(ctx context.Context, c connectorEntry, auth string, talk func(rpcCall) ([]json.RawMessage, error)) ([]json.RawMessage, error) {
	address := c.str("url")
	if u, err := url.Parse(address); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("keine Adresse")
	}
	headers := map[string]string{}
	var given map[string]string
	json.Unmarshal(c.raw["headers"], &given)
	authorized := false
	for k, v := range given {
		headers[k] = e.substitute(v, e.configDir())
		authorized = authorized || strings.EqualFold(k, "Authorization")
	}
	if auth == "login" && !authorized {
		if token := e.connectorToken(c.name, address); token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	}
	// A connector that sends us elsewhere is not followed: the headers are for its address only.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	id, session := 0, ""
	return talk(func(method string, params map[string]any) (json.RawMessage, error) {
		id++
		req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(rpcRequest(id, method, params)))
		if err != nil {
			return nil, errors.New("keine Adresse")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", eventsProtocol)
		req.Header.Set("MCP-Method", method)
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, errors.New("keine Antwort")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("HTTP %d", res.StatusCode)
		}
		if s := res.Header.Get("Mcp-Session-Id"); s != "" && len(s) < 512 {
			session = s
		}
		body := io.LimitReader(res.Body, maxEventsAnswer)
		if !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
			raw, _ := io.ReadAll(body)
			if result, mine, err := answerOf(raw, id); mine {
				return result, err
			}
			return nil, errors.New("unlesbare Antwort")
		}
		scan := bufio.NewScanner(body)
		scan.Buffer(make([]byte, 64<<10), maxEventsAnswer)
		for scan.Scan() {
			if line := scan.Bytes(); bytes.HasPrefix(line, []byte("data:")) {
				if result, mine, err := answerOf(line[5:], id); mine {
					return result, err
				}
			}
		}
		return nil, errors.New("unlesbare Antwort")
	})
}

// ---- the list of a connector, kept for a while -----------------------------------------------

func (e *env) noteEvents(name string, err error) {
	fmt.Fprintf(e.log, "%s Ereignisse von Konnektor %s: %v\n", e.now().Format("2006-01-02 15:04:05"), name, err)
}

// forgetEvents: a connector changed (its entry, its key, its connection): every list is asked anew.
func forgetEvents() {
	eventsMu.Lock()
	eventsCache = map[string]*eventsEntry{}
	eventsMu.Unlock()
}

// connectorEvents: the events of one connector, without the agents. Empty for one that is
// »Aus«, gone, without events, not reachable or not signed in.
func (e *env) connectorEvents(name string) []connectorEvent {
	entries, err := e.readConnectors()
	if err != nil {
		return nil
	}
	for _, c := range entries {
		if c.name == name {
			return e.eventsOf(c)
		}
	}
	return nil
}

func (e *env) eventsOf(c connectorEntry) []connectorEvent {
	if c.disabled() {
		return nil
	}
	auth := c.auth(e.loadLevels().Info[c.name])
	entry, _ := json.Marshal(c.raw)
	mark := string(entry) + "\x00" + auth
	if auth == "key" {
		if info, err := os.Stat(filepath.Join(e.configDir(), connectorKeyFile(c.name))); err == nil {
			mark += info.ModTime().String()
		}
	}
	key := e.configDir() + "\x00" + c.name
	eventsMu.Lock()
	kept := eventsCache[key]
	if kept == nil {
		kept = &eventsEntry{}
		eventsCache[key] = kept
	}
	eventsMu.Unlock()
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.mark == mark && time.Now().Before(kept.until) {
		return kept.list
	}
	ctx, cancel := context.WithTimeout(context.Background(), eventsLimit)
	defer cancel()
	var raw []json.RawMessage
	var err error
	if c.local() {
		raw, err = e.eventsStdio(ctx, c, listEvents)
	} else {
		raw, err = e.eventsHTTP(ctx, c, auth, listEvents)
	}
	if err != nil && err != errNoEvents {
		e.noteEvents(c.name, err)
	}
	kept.list, kept.mark, kept.until = nil, mark, time.Now().Add(eventsKeepEmpty)
	if err == nil {
		kept.list = parseEvents(raw)
	}
	if len(kept.list) > 0 {
		kept.until = time.Now().Add(eventsKeep)
	}
	return kept.list
}

// allConnectorEvents asks every connector that is not »Aus«, all at once.
func (e *env) allConnectorEvents() map[string][]connectorEvent {
	out := map[string][]connectorEvent{}
	entries, err := e.readConnectors()
	if err != nil {
		return out
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, c := range entries {
		if c.disabled() {
			continue
		}
		wg.Add(1)
		go func(c connectorEntry) {
			defer wg.Done()
			list := e.eventsOf(c)
			mu.Lock()
			out[c.name] = list
			mu.Unlock()
		}(c)
	}
	wg.Wait()
	return out
}

// ---- the agents that start on an event -------------------------------------------------------

// eventAgents: per connector and event the agents that start on it – those assigned to this
// device (brain-agents.json, run.event) and those with an own execution »Wenn etwas passiert«.
func (e *env) eventAgents() map[[2]string][]eventAgent {
	out, seen := map[[2]string][]eventAgent{}, map[string]bool{}
	add := func(ev *agentEvent, id, name string) {
		at := [2]string{ev.Server, ev.Event}
		if mark := ev.Server + "\x00" + ev.Event + "\x00" + id; !seen[mark] {
			seen[mark] = true
			out[at] = append(out[at], eventAgent{ID: id, Name: name})
		}
	}
	names := map[string]string{}
	if data, err := e.readAgentsData(); err == nil && data != nil {
		device := e.loadState().DeviceID
		for _, a := range data.Agents {
			names[a.ID] = a.Name
			if a.Run.Mode == "event" && a.Run.Event != nil && a.runsHere(device) {
				add(a.Run.Event, a.ID, a.Name)
			}
		}
	}
	if local, err := e.readLocal(); err == nil {
		for _, l := range local.Agents {
			if l.Live != nil {
				names[localPrefix+l.ID] = l.Live.Name
			} else {
				names[localPrefix+l.ID] = l.Draft.Name
			}
		}
		for _, x := range local.Executions {
			if x.Mode != "event" || x.Event == nil {
				continue
			}
			name := names[x.Agent]
			if name == "" {
				name = x.Name
			}
			add(x.Event, x.Agent, name)
		}
	}
	for _, list := range out {
		sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	}
	return out
}

// eventUses: an agent starts on an event of this connector.
func (e *env) eventUses(name string) bool {
	for at := range e.eventAgents() {
		if at[0] == name {
			return true
		}
	}
	return false
}

func withAgents(name string, list []connectorEvent, agents map[[2]string][]eventAgent) []connectorEvent {
	out := make([]connectorEvent, len(list))
	for i, ev := range list {
		out[i] = ev
		if found := agents[[2]string{name, ev.Name}]; len(found) > 0 {
			out[i].Agents = found
		}
	}
	return out
}

// eventsView: GET /api/connectors/events?name=… → {events: […]}; without a name the events of
// every connector that is not »Aus«: {connectors: {name: […]}}.
func (a *appServer) eventsView(name string) map[string]any {
	e := a.base
	agents := e.eventAgents()
	if name != "" {
		return map[string]any{"events": withAgents(name, e.connectorEvents(name), agents)}
	}
	all := map[string][]connectorEvent{}
	for n, list := range e.allConnectorEvents() {
		all[n] = withAgents(n, list, agents)
	}
	return map[string]any{"connectors": all}
}

// ---- an agent that starts on an event --------------------------------------------------------

// connectorOff: a connector of that name stands in the settings and is »Aus«. One that is not
// there at all is none of ours to judge (it may come from elsewhere), nor is a file that cannot
// be read.
func (e *env) connectorOff(name string) bool {
	entries, _ := e.readConnectors()
	for _, c := range entries {
		if c.name == name {
			return c.disabled()
		}
	}
	return false
}

// eventRule: the rule that lets the session of an agent use the connector its event comes from,
// also when that is »Auf Anfrage« (a deny in opencode.json, which a rule of the session beats).
func eventRule(ev *agentEvent) json.RawMessage {
	raw, _ := json.Marshal(connectorRule(ev.Server, "allow"))
	return raw
}

// checkEvent: a new or changed trigger names an event its connector offers – when the connector
// can be asked; else only the form counts, as before.
func (e *env) checkEvent(x localExecution, before *localExecution) []string {
	if x.Mode != "event" || x.Event == nil {
		return nil
	}
	if before != nil && before.Mode == "event" && before.Event != nil && before.Event.Server == x.Event.Server && before.Event.Event == x.Event.Event {
		return nil
	}
	list := e.connectorEvents(x.Event.Server)
	if len(list) == 0 {
		return nil
	}
	for _, ev := range list {
		if ev.Name == x.Event.Event {
			return nil
		}
	}
	return []string{eventUnknown}
}

// ---- triggers that are to be made anew -------------------------------------------------------

func (e *env) eventsRedoFile() string { return filepath.Join(e.base, "events-redo.json") }

// redoEvent notes an execution whose trigger changed: its automation is removed at the next
// turn and made anew (syncAutomations).
func (e *env) redoEvent(id string) {
	list := e.eventsRedo()
	for _, have := range list {
		if have == id {
			return
		}
	}
	data, _ := json.Marshal(append(list, id))
	writeAtomic(e.eventsRedoFile(), data, 0o600)
}

func (e *env) eventsRedo() []string {
	var list []string
	if data, err := os.ReadFile(e.eventsRedoFile()); err == nil {
		json.Unmarshal(data, &list)
	}
	return list
}

// untryEvent forgets that the automation of an execution was asked for, so it is asked for again.
func (e *env) untryEvent(id string) {
	var tried, keep []string
	data, err := os.ReadFile(e.eventsTriedFile())
	if err != nil || json.Unmarshal(data, &tried) != nil {
		return
	}
	for _, t := range tried {
		if !strings.HasPrefix(t, "(brain-exec "+id+"@") {
			keep = append(keep, t)
		}
	}
	if len(keep) != len(tried) {
		data, _ = json.Marshal(keep)
		writeAtomic(e.eventsTriedFile(), data, 0o600)
	}
}

// untry: the same for an agent of the router.
func (data *agentsData) untry(e *env, id string) {
	var keep []string
	for _, t := range data.EventTried {
		if !strings.HasPrefix(t, "(brain-agent "+id+"@") {
			keep = append(keep, t)
		}
	}
	if len(keep) == len(data.EventTried) {
		return
	}
	data.EventTried = keep
	text, _ := json.MarshalIndent(data, "", "  ")
	writeAtomic(filepath.Join(e.configDir(), agentsFile), append(text, '\n'), 0o600)
}
