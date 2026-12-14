package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// logBuffer: a log several connectors asked at once can write to.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *logBuffer) Len() int { return len(l.String()) }

// eventsEnv: an env with a log that can be read, and no list kept from another test.
func eventsEnv(t *testing.T) (*env, *logBuffer) {
	t.Helper()
	e, log := capEnv(t), &logBuffer{}
	e.log = log
	forgetEvents()
	t.Cleanup(forgetEvents)
	return e, log
}

func eventNames(list []connectorEvent) string {
	var names []string
	for _, ev := range list {
		names = append(names, ev.Name)
	}
	return strings.Join(names, ",")
}

func jsonText(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The schema of an event's arguments becomes plain fields, in the order they stand there.
func TestEventFieldsFromTheSchema(t *testing.T) {
	fields := schemaFields(json.RawMessage(`{"type": "object", "required": ["postfach", "stufe"], "properties": {
		"postfach": {"type": "string", "title": "Postfach"},
		"absender": {"type": ["string", "null"], "description": "Muster"},
		"prio": {"type": "string", "enum": ["hoch", "normal"]},
		"stufe": {"type": "integer", "enum": [1, 2, 3], "title": "Stufe"},
		"minuten": {"type": "integer", "default": 5},
		"betrag": {"type": "number"},
		"gelesen": {"type": "boolean"},
		"frei": {},
		"liste": {"type": "array", "items": {"type": "string"}},
		"ding": {"type": "object"},
		"nichts": {"enum": [null, true]}
	}}`))
	want := `[{"name":"postfach","title":"Postfach","type":"text","required":true},{"name":"absender","type":"text"},` +
		`{"name":"prio","type":"select","options":["hoch","normal"]},{"name":"stufe","title":"Stufe","type":"select","options":["1","2","3"],"numeric":true,"required":true},` +
		`{"name":"minuten","type":"number"},{"name":"betrag","type":"number"},{"name":"gelesen","type":"bool"},{"name":"frei","type":"text"}]`
	if got := jsonText(t, fields); got != want {
		t.Fatalf("fields:\n got %s\nwant %s", got, want)
	}
	for _, schema := range []string{``, `null`, `{}`, `[]`, `{"properties": []}`, `{"properties": {"a": 1}}`} {
		if got := schemaFields(json.RawMessage(schema)); got == nil || len(got) != 0 {
			t.Errorf("schema %q: %v", schema, got)
		}
	}
	// Only events an agent can be started on; a name twice counts once.
	list := parseEvents([]json.RawMessage{
		json.RawMessage(`{"name": "a", "title": "  Neue   Nachricht ", "delivery": ["push", "poll"]}`),
		json.RawMessage(`{"name": "b", "delivery": ["poll"]}`),
		json.RawMessage(`{"name": "c"}`),
		json.RawMessage(`{"name": "a"}`),
		json.RawMessage(`{"name": ""}`),
		json.RawMessage(`"kaputt"`),
	})
	if eventNames(list) != "a,c" || list[0].Title != "Neue Nachricht" || list[1].Title != "" || list[0].Fields == nil || list[0].Agents == nil {
		t.Fatalf("events: %+v", list)
	}
}

// A program on this device is started, asked as opencode asks it, and ended – against the test
// connector of the pre-check.
func TestEventsOfAProgram(t *testing.T) {
	// On Windows python3 may be the stand-in of the Microsoft Store, which only says it is missing.
	python := ""
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil && exec.Command(p, "-c", "pass").Run() == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("no python")
	}
	probe, err := filepath.Abs(filepath.Join("..", "tools", "konnektoren_vorpruefung", "probe_mcp.py"))
	if err != nil || !exists(probe) {
		t.Skip("no test connector")
	}
	e, log := eventsEnv(t)
	seen := filepath.Join(t.TempDir(), "mitschnitt.jsonl")
	// The environment of the entry reaches the program, a {file:…} in it resolved.
	put(t, filepath.Join(e.configDir(), "wohin.txt"), seen+"\n")
	config := func(extra string) {
		put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"probe": {"type": "local", "command": [%q, %q], "environment": {"PROBE_MCP_LOG": "{file:wohin.txt}"}%s}}}}`, python, probe, extra))
	}
	config("")
	list := e.connectorEvents("probe")
	if eventNames(list) != "probe.tick,probe.mail" {
		t.Fatalf("events: %+v\n%s", list, log)
	}
	if got := jsonText(t, list[1].Fields); got != `[{"name":"from","type":"text"},{"name":"priority","type":"select","options":["hoch","normal"]}]` {
		t.Errorf("filters of probe.mail: %s", got)
	}
	if got := jsonText(t, list[0].Fields); got != `[{"name":"every_seconds","type":"number"}]` || list[0].Description == "" {
		t.Errorf("probe.tick: %s %q", got, list[0].Description)
	}
	asked := func() int { return strings.Count(read(t, seen), `"events/list"`) }
	if asked() != 1 || !strings.Contains(read(t, seen), `"server/discover"`) || strings.Contains(read(t, seen), `"initialize"`) {
		t.Fatalf("what the program was asked:\n%s", read(t, seen))
	}
	// Kept for a while: nothing is started for the second question; after a change it is.
	if eventNames(e.connectorEvents("probe")) != "probe.tick,probe.mail" || asked() != 1 {
		t.Error("asked again though the list was kept")
	}
	forgetEvents()
	if e.connectorEvents("probe"); asked() != 2 {
		t.Error("not asked anew after a change")
	}
	config(`, "timeout": 5000`)
	if e.connectorEvents("probe"); asked() != 3 {
		t.Error("not asked anew after the entry changed")
	}
	// »Aus«: nothing is started, nothing is listed.
	config(`, "disabled": true`)
	if list := e.connectorEvents("probe"); len(list) != 0 || asked() != 3 {
		t.Errorf("a connector that is off: %+v", list)
	}
	if len(e.connectorEvents("fehlt")) != 0 || len(e.allConnectorEvents()) != 0 {
		t.Error("events of what is not there")
	}
	if log.Len() != 0 {
		t.Errorf("log: %s", log)
	}
}

// A program that says nothing is ended at the time limit, with whatever it started; one that
// does not start gives an empty list as well.
func TestEventsOfAProgramThatHangs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	e, log := eventsEnv(t)
	before := eventsLimit
	eventsLimit = 400 * time.Millisecond
	t.Cleanup(func() { eventsLimit = before })
	dir := t.TempDir()
	script := fmt.Sprintf(`echo $$ > %q; sleep 30 & echo $! > %q; wait`, filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	put(t, e.configFile(), jsonText(t, map[string]any{"mcp": map[string]any{"servers": map[string]any{
		"haengt":    map[string]any{"type": "local", "command": []string{"sh", "-c", script}},
		"plappert":  map[string]any{"type": "local", "command": []string{"sh", "-c", `while true; do echo '{"jsonrpc":"2.0","method":"notifications/x"}'; echo kein json; sleep 0.05; done`}},
		"endet":     map[string]any{"type": "local", "command": []string{"sh", "-c", "exit 3"}},
		"fehlt":     map[string]any{"type": "local", "command": []string{filepath.Join(dir, "gibt-es-nicht")}},
		"ohne":      map[string]any{"type": "local", "command": []string{}},
		"abgelehnt": map[string]any{"type": "local", "command": []string{"sh", "-c", `read line; echo '{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found"}}'; sleep 30`}},
	}}}))
	start := time.Now()
	all := e.allConnectorEvents() // all at once
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
	for name, list := range all {
		if len(list) != 0 {
			t.Errorf("%s: %+v", name, list)
		}
	}
	if len(all) != 6 {
		t.Fatalf("asked: %v", all)
	}
	for _, file := range []string{"a", "b"} {
		pid, err := strconv.Atoi(strings.TrimSpace(read(t, filepath.Join(dir, file))))
		if err != nil {
			t.Fatal(err)
		}
		gone := false
		for i := 0; i < 40 && !gone; i++ {
			gone = !processAlive(pid)
			time.Sleep(50 * time.Millisecond)
		}
		if !gone {
			t.Errorf("process %s (%d) still runs", file, pid)
		}
	}
	for _, part := range []string{"Ereignisse von Konnektor haengt: keine Antwort in der Zeit", "Konnektor fehlt: Programm startet nicht", "Konnektor endet: Programm hat sich beendet", "Konnektor ohne: kein Programm", "Konnektor abgelehnt: Fehler -32601"} {
		if !strings.Contains(log.String(), part) {
			t.Errorf("log without %q:\n%s", part, log)
		}
	}
	// An empty list is kept too, for a shorter while: the program is not started again at once.
	os.Remove(filepath.Join(dir, "a"))
	if len(e.connectorEvents("haengt")) != 0 || exists(filepath.Join(dir, "a")) {
		t.Error("asked again at once")
	}
}

// eventConnector: a connector in the net with the events extension. It notes what it was asked
// and with which key.
type eventConnector struct {
	*httptest.Server
	mu       sync.Mutex
	want     string // the Authorization it takes ("" for any)
	events   []string
	plain    bool // without the extension
	stream   bool // answers events/list as an event stream
	methods  []string
	auth     []string
	versions []string
}

func newEventConnector(t *testing.T, events ...string) *eventConnector {
	c := &eventConnector{events: events}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Cursor string            `json:"cursor"`
				Meta   map[string]string `json:"_meta"`
			} `json:"params"`
		}
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || json.Unmarshal(body, &req) != nil || r.Header.Get("MCP-Method") != req.Method {
			w.WriteHeader(400)
			return
		}
		c.methods = append(c.methods, req.Method)
		c.auth = append(c.auth, r.Header.Get("Authorization"))
		c.versions = append(c.versions, r.Header.Get("MCP-Protocol-Version")+"/"+req.Params.Meta["io.modelcontextprotocol/protocolVersion"])
		if c.want != "" && r.Header.Get("Authorization") != c.want {
			w.Header().Set("WWW-Authenticate", `Bearer realm="probe"`)
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error": "unauthorized, erwartet `+c.want+`"}`)
			return
		}
		answer := func(result string) {
			text := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result)
			if c.stream && req.Method == "events/list" {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/x\"}\n\nevent: message\ndata: %s\n\n", text)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, text)
		}
		switch req.Method {
		case "server/discover":
			caps := `{"tools": {}, "extensions": {"io.modelcontextprotocol/events": {"listChanged": true}}}`
			if c.plain {
				caps = `{"tools": {}}`
			}
			answer(`{"supportedVersions": ["2026-07-28"], "capabilities": ` + caps + `}`)
		case "events/list":
			// one event per page
			at, _ := strconv.Atoi(req.Params.Cursor)
			if at >= len(c.events) {
				answer(`{"events": [], "ttlMs": 60000, "cacheScope": "private"}`)
				return
			}
			next := ""
			if at+1 < len(c.events) {
				next = fmt.Sprintf(`, "nextCursor": "%d"`, at+1)
			}
			answer(`{"events": [` + c.events[at] + `]` + next + `, "ttlMs": 60000, "cacheScope": "private"}`)
		default:
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32601,"message":"Method not found"}}`, req.ID)
		}
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *eventConnector) asked() (methods, auth string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	methods, auth = strings.Join(c.methods, ","), strings.Join(c.auth, ",")
	c.methods, c.auth = nil, nil
	return
}

const (
	mailEvent = `{"name": "mail.neu", "title": "Neue Nachricht", "delivery": ["push"], "inputSchema": {"type": "object", "properties": {"absender": {"type": "string", "title": "Absender"}}}}`
	fileEvent = `{"name": "akte.geaendert", "inputSchema": {"type": "object", "properties": {"art": {"type": "string", "enum": ["kredit", "konto"]}}, "required": ["art"]}}`
	pollEvent = `{"name": "nur.abfrage", "delivery": ["poll"]}`
)

// An address in the net with a key: the headers of the entry go along, the key read from its file.
func TestEventsOfAnAddressWithAKey(t *testing.T) {
	e, log := eventsEnv(t)
	c := newEventConnector(t, mailEvent, pollEvent, fileEvent)
	c.want = "Bearer schluessel-4711"
	put(t, filepath.Join(e.configDir(), connectorKeyFile("post")), "schluessel-4711\n")
	put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"post": {"type": "remote", "url": %q, "oauth": false, "headers": {"Authorization": "Bearer {file:konnektor-post.key}", "X-Mandant": "7"}}}}}`, c.URL+"/mcp"))
	list := e.connectorEvents("post")
	if eventNames(list) != "mail.neu,akte.geaendert" || list[0].Title != "Neue Nachricht" || !list[1].Fields[0].Required {
		t.Fatalf("events: %+v\n%s", list, log)
	}
	if methods, auth := c.asked(); methods != "server/discover,events/list,events/list,events/list" || strings.Count(auth, "Bearer schluessel-4711") != 4 {
		t.Errorf("asked: %s with %s", methods, auth)
	}
	for _, v := range c.versions {
		if v != "2026-07-28/2026-07-28" {
			t.Errorf("protocol: %s", v)
		}
	}
	// The same as an event stream.
	c.stream = true
	forgetEvents()
	if eventNames(e.connectorEvents("post")) != "mail.neu,akte.geaendert" {
		t.Error("the answer as an event stream was not read")
	}
	// A new key: asked anew, and with it. A wrong one: an empty list, and no key in the log.
	c.asked()
	c.want = "Bearer neu"
	time.Sleep(20 * time.Millisecond)
	put(t, filepath.Join(e.configDir(), connectorKeyFile("post")), "falsch-GEHEIM\n")
	if list := e.connectorEvents("post"); len(list) != 0 {
		t.Errorf("with a wrong key: %+v", list)
	}
	if methods, auth := c.asked(); methods != "server/discover" || auth != "Bearer falsch-GEHEIM" {
		t.Errorf("asked: %s with %s", methods, auth)
	}
	if !strings.Contains(log.String(), "Ereignisse von Konnektor post: HTTP 401") || strings.Contains(log.String(), "GEHEIM") || strings.Contains(log.String(), "Bearer") || strings.Contains(log.String(), c.URL) {
		t.Errorf("log: %s", log)
	}
}

// A connector without the extension has no events: it is not asked for any, and nothing is logged.
func TestEventsOfAConnectorWithoutThem(t *testing.T) {
	e, log := eventsEnv(t)
	c := newEventConnector(t, mailEvent)
	c.plain = true
	down := httptest.NewServer(nil)
	down.Close()
	put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"alt": {"type": "remote", "url": %q, "oauth": false}, "weg": {"type": "remote", "url": %q, "oauth": false}, "krumm": {"type": "remote", "url": "ftp://x"}}}}`, c.URL, down.URL))
	if list := e.connectorEvents("alt"); len(list) != 0 {
		t.Fatalf("events: %+v", list)
	}
	if methods, _ := c.asked(); methods != "server/discover" || log.Len() != 0 {
		t.Errorf("asked %s, log %s", methods, log)
	}
	// Not reachable, no address: empty as well, the reason in the log only.
	if len(e.connectorEvents("weg")) != 0 || len(e.connectorEvents("krumm")) != 0 {
		t.Error("events of a connector that does not answer")
	}
	if !strings.Contains(log.String(), "Konnektor weg: keine Antwort") || !strings.Contains(log.String(), "Konnektor krumm: keine Adresse") || strings.Contains(log.String(), down.URL) {
		t.Errorf("log: %s", log)
	}
}

// Signed in with the browser: the access data the service keeps go to the connector's own
// address – and nowhere else: not into the log, not to the window, not to another address.
func TestEventsOfAnAddressSignedIn(t *testing.T) {
	a, _ := ruleApp(t)
	e, log := a.base, &logBuffer{}
	e.log = log
	forgetEvents()
	t.Cleanup(forgetEvents)
	f := newFakeCapService(t)
	c := newEventConnector(t, mailEvent)
	c.want = "Bearer " + fakeToken
	put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"kalender": {"type": "remote", "url": %q}, "notizen": {"type": "remote", "url": %q, "oauth": false}}}}`, c.URL+"/mcp", c.URL+"/mcp"))
	f.mcp = `[{"name": "kalender", "status": {"status": "connected"}, "integrationID": "mcp_k1"}, {"name": "notizen", "status": {"status": "connected"}, "integrationID": "mcp_anderer"}]`
	f.creds, f.credURL = []string{"cred_1"}, c.URL+"/mcp"
	put(t, e.localFile(), `{"agents": [{"id": "post", "draft": {"id": "post", "name": "Posteingang"}, "live": {"id": "post", "name": "Posteingang", "version": 1}}],
		"executions": [{"id": "x1", "agent": "local:post", "name": "Bei Post", "mode": "event", "event": {"server": "kalender", "event": "mail.neu"}}]}`)

	view := a.eventsView("kalender")
	text := jsonText(t, view)
	if text != `{"events":[{"name":"mail.neu","title":"Neue Nachricht","fields":[{"name":"absender","title":"Absender","type":"text"}],"agents":[{"id":"local:post","name":"Posteingang"}]}]}` {
		t.Fatalf("view: %s\n%s", text, log)
	}
	if _, auth := c.asked(); !strings.Contains(auth, "Bearer "+fakeToken) {
		t.Errorf("asked with %q", auth)
	}
	// A connector that is not signed in with the browser gets no token, whatever the service keeps.
	if list := e.connectorEvents("notizen"); len(list) != 0 {
		t.Errorf("events without a sign-in: %+v", list)
	}
	if _, auth := c.asked(); auth != "" {
		t.Errorf("a connector without sign-in was asked with %q", auth)
	}
	// Access data kept for another address stay where they are.
	forgetEvents()
	f.mu.Lock()
	f.credURL = "https://anderswo.intern/mcp"
	f.mu.Unlock()
	if list := e.connectorEvents("kalender"); len(list) != 0 {
		t.Errorf("events with access data of another address: %+v", list)
	}
	if _, auth := c.asked(); auth != "" {
		t.Errorf("access data of another address were sent: %q", auth)
	}
	// Every connector at once, for the lists of the window.
	forgetEvents()
	f.mu.Lock()
	f.credURL = c.URL
	f.mu.Unlock()
	all := jsonText(t, a.eventsView(""))
	if !strings.Contains(all, `"kalender":[{"name":"mail.neu"`) || !strings.Contains(all, `"notizen":[]`) {
		t.Errorf("all: %s", all)
	}
	for what, s := range map[string]string{"log": log.String(), "view": text, "all": all} {
		if strings.Contains(s, fakeToken) || strings.Contains(s, "tok-") {
			t.Errorf("the token stands in the %s: %s", what, s)
		}
	}
	if !strings.Contains(log.String(), "Konnektor notizen: HTTP 401") {
		t.Errorf("log: %s", log)
	}
}

// Which agents start on an event: those assigned to this device and those with an own execution.
func TestAgentsOfAnEvent(t *testing.T) {
	e, _ := eventsEnv(t)
	put(t, filepath.Join(e.base, "state.json"), `{"deviceId": "dev-1"}`)
	put(t, filepath.Join(e.configDir(), agentsFile), `{"agents": [
		{"id": "kyc", "name": "KYC-Prüfung", "run": {"mode": "event", "event": {"server": "post", "event": "mail.neu"}}},
		{"id": "fern", "name": "Anderes Gerät", "run": {"mode": "event", "event": {"server": "post", "event": "mail.neu"}, "devices": ["dev-9"]}},
		{"id": "plan", "name": "Nach Plan", "run": {"mode": "schedule", "schedule": {"cron": "0 7 * * *"}, "event": {"server": "post", "event": "mail.neu"}}},
		{"id": "hand", "name": "Von Hand"}]}`)
	put(t, e.localFile(), `{"agents": [{"id": "ablage", "draft": {"id": "ablage", "name": "Ablage neu"}, "live": {"id": "ablage", "name": "Ablage", "version": 2}}],
		"executions": [
			{"id": "x1", "agent": "local:ablage", "name": "Bei Post", "mode": "event", "event": {"server": "post", "event": "mail.neu"}},
			{"id": "x2", "agent": "local:ablage", "name": "Bei Post, dringend", "mode": "event", "event": {"server": "post", "event": "mail.neu", "args": {"prio": "hoch"}}},
			{"id": "x3", "agent": "hand", "name": "Akte", "mode": "event", "event": {"server": "post", "event": "akte.geaendert"}},
			{"id": "x4", "agent": "local:weg", "name": "Verwaist", "mode": "event", "event": {"server": "dms", "event": "mail.neu"}},
			{"id": "x5", "agent": "local:ablage", "name": "Täglich", "mode": "schedule", "schedule": {"cron": "0 7 * * *"}, "event": {"server": "post", "event": "mail.neu"}}]}`)
	agents := e.eventAgents()
	got := jsonText(t, withAgents("post", []connectorEvent{{Name: "mail.neu"}, {Name: "akte.geaendert"}, {Name: "leer", Agents: []eventAgent{}}}, agents))
	want := `[{"name":"mail.neu","fields":null,"agents":[{"id":"local:ablage","name":"Ablage"},{"id":"kyc","name":"KYC-Prüfung"}]},` +
		`{"name":"akte.geaendert","fields":null,"agents":[{"id":"hand","name":"Von Hand"}]},{"name":"leer","fields":null,"agents":[]}]`
	if got != want {
		t.Fatalf("agents:\n got %s\nwant %s", got, want)
	}
	if list := agents[[2]string{"dms", "mail.neu"}]; len(list) != 1 || list[0].Name != "Verwaist" {
		t.Errorf("an execution whose agent is gone: %+v", list)
	}
	if !e.eventUses("post") || !e.eventUses("dms") || e.eventUses("kalender") {
		t.Error("eventUses")
	}
}

// A new or changed trigger must name an event its connector offers – when it can be asked.
func TestEventCheckedWhenSaved(t *testing.T) {
	e, _ := eventsEnv(t)
	c := newEventConnector(t, mailEvent, fileEvent)
	plain := newEventConnector(t)
	plain.plain = true
	put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"post": {"type": "remote", "url": %q, "oauth": false}, "stumm": {"type": "remote", "url": %q, "oauth": false}, "aus": {"type": "remote", "url": %q, "oauth": false, "disabled": true}}}}`,
		c.URL+"/mcp", plain.URL, c.URL+"/mcp"))
	put(t, e.localFile(), `{"agents": [{"id": "ablage", "draft": {"id": "ablage", "name": "Ablage"}, "live": {"id": "ablage", "name": "Ablage", "prompt": "Lege ab.", "version": 1}}], "executions": []}`)
	save := func(id, server, event, args string) (*localExecution, error) {
		x := localExecution{ID: id, Agent: "local:ablage", Mode: "event", Event: &agentEvent{Server: server, Event: event}}
		if args != "" {
			x.Event.Args = json.RawMessage(args)
		}
		return e.saveExecution(x)
	}
	if _, err := save("", "post", "gibt.es.nicht", ""); err == nil || err.Error() != eventUnknown {
		t.Fatalf("an event the connector does not name: %v", err)
	}
	if _, err := save("", "post", "nur.abfrage", ""); err == nil {
		t.Error("an event that cannot start an agent was taken")
	}
	x, err := save("", "post", "mail.neu", `{"absender": "*@kunde.at"}`)
	if err != nil || x.ID == "" || x.Name != "Ablage" {
		t.Fatalf("an event the connector names: %+v %v", x, err)
	}
	// Where the list cannot be had – no such connector, one that is »Aus«, one without events –
	// only the form is checked, as before.
	for _, server := range []string{"fremd", "aus", "stumm"} {
		if _, err := save("", server, "irgendwas", ""); err != nil {
			t.Errorf("connector %s: %v", server, err)
		}
	}
	if _, err := save("", "post", "", ""); err == nil {
		t.Error("no event at all was taken")
	}
	// The connector stops naming the event: the stored trigger stays and can be saved again
	// (a new name, other values); changing it to another unknown event is refused.
	c.mu.Lock()
	c.events = []string{fileEvent}
	c.mu.Unlock()
	forgetEvents()
	if _, err := save(x.ID, "post", "mail.neu", `{"absender": "*@kunde.at"}`); err != nil {
		t.Errorf("the stored trigger: %v", err)
	}
	if len(e.eventsRedo()) != 0 {
		t.Errorf("made anew without a change: %v", e.eventsRedo())
	}
	if _, err := save(x.ID, "post", "mail.alt", ""); err == nil || err.Error() != eventUnknown {
		t.Errorf("changed to an unknown event: %v", err)
	}
	// Other filters, or another event: the automation is made anew.
	if _, err := save(x.ID, "post", "mail.neu", `{"absender": "*@bank.at"}`); err != nil || strings.Join(e.eventsRedo(), ",") != x.ID {
		t.Errorf("other filters: %v, anew: %v", err, e.eventsRedo())
	}
	os.Remove(e.eventsRedoFile())
	if _, err := save(x.ID, "post", "akte.geaendert", `{"art": "kredit"}`); err != nil || strings.Join(e.eventsRedo(), ",") != x.ID {
		t.Errorf("another event: %v, anew: %v", err, e.eventsRedo())
	}
	d, _ := e.readLocal()
	if got := d.execution(x.ID); got == nil || got.Event.Event != "akte.geaendert" || string(got.Event.Args) != `{"art": "kredit"}` && !sameJSON(got.Event.Args, []byte(`{"art":"kredit"}`)) {
		t.Errorf("stored: %+v", got)
	}
}

// The run of an agent that starts on an event may use the connector the event comes from, also
// when that is »Auf Anfrage« (a deny in opencode.json): its session carries the allow.
func TestEventRunMayUseItsConnector(t *testing.T) {
	const allow = `{"action":"kalender_*","resource":"*","effect":"allow"}`
	def := specialAgent{Permissions: []json.RawMessage{json.RawMessage(`{"action":"read","resource":"*","effect":"allow"}`)},
		Run: agentRunMode{Mode: "event", Manual: true, Event: &agentEvent{Server: "kalender", Event: "termin.neu"}}}
	rules := runRules(def, nil, nil)
	if len(rules) != 3 || string(rules[1]) != allow || !strings.Contains(string(rules[2]), `"question"`) {
		t.Fatalf("rules: %s", rules)
	}
	// It is the rule that beats the one the level writes into the file, for this connector only.
	r, ok := parseRule(rules[1])
	deny := connectorRule("kalender", "deny")
	if !ok || r.Action != deny.Action || r.Resource != deny.Resource || r.Effect != "allow" {
		t.Errorf("rule: %+v against %+v", r, deny)
	}
	if ruleName("connectors", r, map[string]bool{"kalender": true, "notizen": true}) != "kalender" {
		t.Errorf("not the rule of this connector: %+v", r)
	}
	if rules := runRules(specialAgent{}, nil, nil); len(rules) != 1 {
		t.Errorf("an agent without an event: %s", rules)
	}
}

// fakeAutomationCLI: an »opencode« that notes what it is called with and answers like the service.
func fakeAutomationCLI(t *testing.T, e *env, automations string) (calls func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	seen := filepath.Join(t.TempDir(), "calls.txt")
	list := filepath.Join(t.TempDir(), "automations.json")
	put(t, list, `{"data": `+automations+`}`)
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + quoteArg(seen) + "\ncase \"$2\" in\n" +
		"  experimental.automation.list) cat " + quoteArg(list) + " ;;\n" +
		"  session.create) echo '{\"data\": {\"id\": \"ses_1\"}}' ;;\n" +
		"  *) echo '{\"data\": {}}' ;;\nesac\n"
	put(t, e.cliPath(), script)
	if err := os.Chmod(e.cliPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() string {
		data, _ := os.ReadFile(seen)
		os.Remove(seen)
		return string(data)
	}
}

func TestEventAutomationFollowsItsConnector(t *testing.T) {
	e, _ := eventsEnv(t)
	calls := fakeAutomationCLI(t, e, `[]`)
	config := func(extra string) {
		put(t, e.configFile(), `{"mcp": {"servers": {"post": {"type": "remote", "url": "http://127.0.0.1:9/mcp", "oauth": false`+extra+`}}}}`)
	}
	config("")
	put(t, e.localFile(), `{"agents": [{"id": "ablage", "draft": {"id": "ablage", "name": "Ablage"}, "live": {"id": "ablage", "name": "Ablage", "prompt": "Lege ab.", "version": 1}}],
		"executions": [{"id": "x1", "agent": "local:ablage", "name": "Bei Post", "mode": "event", "event": {"server": "post", "event": "mail.neu", "args": {"absender": "a"}}}]}`)
	data := &agentsData{}

	// The session that makes the automation carries the allow for the connector of the event:
	// the runs of the automation go by its rules.
	e.syncAutomations(data, "")
	made := calls()
	if !strings.Contains(made, "session.create") || !strings.Contains(made, `{"action":"post_*","resource":"*","effect":"allow"}`) || !strings.Contains(made, `"automation_create"`) ||
		!strings.Contains(made, `\"server\": \"post\"`) || !strings.Contains(made, `\"absender\": \"a\"`) {
		t.Fatalf("the automation was not asked for with the rule:\n%s", made)
	}
	if p := e.execProblems()["x1"]; p != "" {
		t.Errorf("problem: %q", p)
	}
	// Asked once: the next turn asks nothing.
	if e.syncAutomations(data, ""); strings.Contains(calls(), "session.create") {
		t.Error("asked for twice")
	}

	// The connector is »Aus«: nothing starts – the automation that is there goes, none is asked
	// for, and the execution says why.
	const name = "Brain-Agent Bei Post (brain-exec x1@l1)"
	calls = fakeAutomationCLI(t, e, `[{"id": "aut_1", "name": "`+name+`", "status": "active", "trigger": {"type": "event"}, "action": {"type": "prompt"}}]`)
	config(`, "disabled": true`)
	e.syncAutomations(data, "")
	off := calls()
	if strings.Contains(off, "session.create") || !strings.Contains(off, "experimental.automation.delete --param automationID=aut_1") {
		t.Fatalf("with the connector off:\n%s", off)
	}
	if p := e.execProblems()["x1"]; p != connectorUnavailable {
		t.Errorf("problem: %q", p)
	}
	// Back on: asked for again, the problem is gone.
	calls = fakeAutomationCLI(t, e, `[]`)
	config("")
	e.syncAutomations(data, "")
	if on := calls(); !strings.Contains(on, "session.create") || e.execProblems()["x1"] != "" {
		t.Fatalf("with the connector back on: %q\n%s", e.execProblems()["x1"], on)
	}

	// The trigger changed: the automation that is there goes and is asked for anew.
	calls = fakeAutomationCLI(t, e, `[{"id": "aut_2", "name": "`+name+`", "status": "active", "trigger": {"type": "event"}, "action": {"type": "prompt"}}]`)
	if e.syncAutomations(data, ""); strings.Contains(calls(), "automation.delete") {
		t.Error("an automation that is as wanted was removed")
	}
	if _, err := e.saveExecution(localExecution{ID: "x1", Agent: "local:ablage", Name: "Bei Post", Mode: "event", Event: &agentEvent{Server: "post", Event: "mail.neu", Args: json.RawMessage(`{"absender": "b"}`)}}); err != nil {
		t.Fatal(err)
	}
	e.syncAutomations(data, "")
	again := calls()
	if !strings.Contains(again, "experimental.automation.delete --param automationID=aut_2") || !strings.Contains(again, `\"absender\": \"b\"`) || len(e.eventsRedo()) != 0 {
		t.Fatalf("after the trigger changed (anew: %v):\n%s", e.eventsRedo(), again)
	}
}

// A KI-Applikation without a program on an event: the event updates it like »Neu laden«
// (board-refresh, a shell command) – never a chat, whose answer would not become a state. One
// made as a chat by an older version goes and is made anew.
func TestEventOfAKIApplikationRefreshesIt(t *testing.T) {
	e, _ := eventsEnv(t)
	put(t, e.configFile(), `{"mcp": {"servers": {"post": {"type": "remote", "url": "http://127.0.0.1:9/mcp", "oauth": false}}}}`)
	put(t, e.localFile(), `{"agents": [{"id": "posteingang", "draft": {"id": "posteingang", "name": "Posteingang"}, "live": {"id": "posteingang", "name": "Posteingang", "prompt": "Liste die Mails.", "version": 1,
		"output": {"type": "board"}, "board": {"board": 1, "title": "Posteingang", "data": {"m": {"columns": {"b": "text"}}}, "layout": [{"type": "table", "data": "m"}]}}}],
		"executions": [{"id": "x2", "agent": "local:posteingang", "name": "Bei Post", "mode": "event", "event": {"server": "post", "event": "mail.neu"}}]}`)
	const name = "Brain-Agent Bei Post (brain-exec x2@l1)"
	calls := fakeAutomationCLI(t, e, `[{"id": "aut_9", "name": "`+name+`", "status": "active", "trigger": {"type": "event"}, "action": {"type": "prompt"}}]`)
	e.syncAutomations(&agentsData{}, "")
	made := calls()
	if !strings.Contains(made, "experimental.automation.delete --param automationID=aut_9") {
		t.Fatalf("the chat automation stayed:\n%s", made)
	}
	if !strings.Contains(made, `\"type\": \"shell\"`) || !strings.Contains(made, `agents exec x2 --trigger event`) {
		t.Fatalf("not asked for as a refresh:\n%s", made)
	}
	// as wanted now: it stays
	calls = fakeAutomationCLI(t, e, `[{"id": "aut_10", "name": "`+name+`", "status": "active", "trigger": {"type": "event"}, "action": {"type": "shell", "command": "x"}}]`)
	if e.syncAutomations(&agentsData{}, ""); strings.Contains(calls(), "automation.delete") {
		t.Error("the refresh automation was removed")
	}
}
