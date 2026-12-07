//go:build !windows

package main

// The probe of the first connector that comes centrally (demo-bank/): from the manifest's entry
// to an agent that starts when the bank reports something.
//
// It needs a real opencode, python3 and the LLM router (one real model sets the trigger up and
// answers the run), so it runs only when asked for:
//
//	cd setup && BRAIN_SETUP_NO_AGENT=1 BRAIN_SETUP_DEMO_BANK_PROBE=/path/to/an/empty/scratch/folder go test -run TestDemoBankProbe -v -timeout 15m .
//
// It starts the Demo-Bank (own data folder, a test key, the simulator off) and an opencode
// service of its own (configuration and data in the scratch folder, free ports) and ends them
// again. From ~/.config/opencode it only reads: the entry of the router in opencode.json, and
// llmrouter.url / llmrouter.key through links. BRAIN_SETUP_DEMO_BANK_MODEL names the model
// (default rhapsody-4.1). Run it again after every update of opencode.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDemoBankProbe(t *testing.T) {
	scratch := os.Getenv("BRAIN_SETUP_DEMO_BANK_PROBE")
	if scratch == "" {
		t.Skip("set BRAIN_SETUP_DEMO_BANK_PROBE to a scratch folder to run the probe")
	}
	user, _ := os.UserHomeDir()
	opencode := filepath.Join(user, ".opencode", "bin", "opencode")
	userCfg := filepath.Join(user, ".config", "opencode")
	if !exists(opencode) || !exists(filepath.Join(userCfg, "llmrouter.url")) {
		t.Skipf("needs %s and the router's files in %s", opencode, userCfg)
	}
	python := "python3.12"
	if _, err := exec.LookPath(python); err != nil {
		python = "python3"
	}
	model := os.Getenv("BRAIN_SETUP_DEMO_BANK_MODEL")
	if model == "" {
		model = "rhapsody-4.1"
	}
	scratch, _ = filepath.Abs(scratch)
	bank, _ := filepath.Abs(filepath.Join("..", "demo-bank"))
	cfg := filepath.Join(scratch, "cfg", "opencode")
	home := filepath.Join(scratch, "home")
	for _, dir := range []string{cfg, filepath.Join(scratch, "work"), filepath.Join(scratch, "state", "opencode"), filepath.Join(home, ".opencode", "bin"), filepath.Join(scratch, "bank")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := func(from, to string) {
		os.Remove(to)
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	link(opencode, filepath.Join(home, ".opencode", "bin", "opencode"))
	link(filepath.Join(userCfg, "llmrouter.url"), filepath.Join(cfg, "llmrouter.url"))
	link(filepath.Join(userCfg, "llmrouter.key"), filepath.Join(cfg, "llmrouter.key"))
	const key, password = "probe-schluessel-demo-bank", "demo-bank-probe"
	put(t, filepath.Join(cfg, "nutzer.key"), key+"\n")
	for _, old := range []string{capFile, "opencode.json"} {
		os.Remove(filepath.Join(cfg, old))
	}
	portBank, portOC := freePort(t), freePort(t)

	// The manifest's fragment as the README gives it, with the address of the probe's bank.
	m := demoBankManifest(t)
	local := fmt.Sprintf("http://127.0.0.1:%d/mcp", portBank)
	for i, s := range m.Config.Settings {
		if strings.HasSuffix(s.Path, "/url") {
			m.Config.Settings[i].Value, _ = json.Marshal(local)
		}
	}
	var users struct {
		Provider map[string]json.RawMessage `json:"provider"`
	}
	data, err := os.ReadFile(filepath.Join(userCfg, "opencode.json"))
	if err != nil || json.Unmarshal(data, &users) != nil || users.Provider["llmrouter"] == nil {
		t.Skip("no router in the user's opencode.json")
	}
	start, _ := json.MarshalIndent(map[string]any{"provider": map[string]json.RawMessage{"llmrouter": users.Provider["llmrouter"]},
		"enabled_providers": []string{"llmrouter"}, "model": "llmrouter/" + model, "small_model": "llmrouter/" + model}, "", "  ")
	merged, err := mergeConfig(string(start)+"\n", m, newState())
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(cfg, "opencode.json"), merged.text)

	trace := filepath.Join(scratch, "bank-spur.jsonl")
	os.Remove(trace)
	for _, kv := range [][2]string{{"XDG_CONFIG_HOME", filepath.Join(scratch, "cfg")}, {"XDG_DATA_HOME", filepath.Join(scratch, "data")},
		{"XDG_STATE_HOME", filepath.Join(scratch, "state")}, {"XDG_CACHE_HOME", filepath.Join(scratch, "cache")},
		{"OPENCODE_DISABLE_CLAUDE_CODE", "1"}, {"OPENCODE_SERVER_PASSWORD", password}, {ownConnectorsEnv, ""}} {
		t.Setenv(kv[0], kv[1])
	}
	run := func(log, dir string, extra []string, name string, args ...string) {
		t.Helper()
		out, err := os.Create(filepath.Join(scratch, log))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(name, args...)
		cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = append(os.Environ(), extra...), dir, out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			done := make(chan struct{})
			go func() { cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			out.Close()
		})
	}
	bankEnv := []string{"DEMO_BANK_HOME=" + filepath.Join(scratch, "bank"), "DEMO_BANK_TOKEN=" + key, "DEMO_BANK_PRO_MINUTE=0", "DEMO_BANK_TRACE=" + trace, "PYTHONUNBUFFERED=1"}
	run("bank.log", bank, bankEnv, python, "-m", "demo_bank", "serve", "--port", fmt.Sprint(portBank))
	// The probe's service runs as opencode's background service does (`serve --service`), with a
	// port of its own in the probe's configuration: it writes its own service file, and
	// `opencode api` of this probe finds it. Without that the command line would try to start a
	// service on the usual port – the user's.
	put(t, filepath.Join(cfg, "service.json"), fmt.Sprintf(`{"port":%d,"password":%q}`+"\n", portOC, password))
	os.Remove(filepath.Join(scratch, "state", "opencode", "service.json"))
	run("serve.log", filepath.Join(scratch, "work"), nil, opencode, "serve", "--service")
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })

	log, _ := os.Create(filepath.Join(scratch, "app.log"))
	defer log.Close()
	e := &env{home: home, base: filepath.Join(scratch, "base"), configDirOverride: cfg, out: log, log: log, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
	a := &appServer{base: e, listeners: map[chan event]bool{}, status: &deviceStatus{manifest: m}}
	ok := func(cond bool, text string, detail ...any) {
		t.Helper()
		if !cond {
			t.Errorf("ANDERS %s %v", text, detail)
			return
		}
		t.Logf("OK     %s", text)
	}
	wait := func(what string, limit time.Duration, done func() bool) bool {
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(time.Second) {
			if done() {
				return true
			}
		}
		t.Errorf("ANDERS %s: not within %s", what, limit)
		return false
	}

	// The command line of opencode must reach the probe's service and no other: asked once, and
	// the probe ends at once when it does not.
	if !wait("the probe's service answers on its own port", 90*time.Second, func() bool {
		s := readServiceFile(e.serviceFiles())
		return s != nil && s.URL == fmt.Sprintf("http://127.0.0.1:%d", portOC) && s.alive()
	}) {
		t.Fatalf("see %s", filepath.Join(scratch, "serve.log"))
	}
	if out, err := e.run(time.Minute, e.cliPath(), "api", "experimental.automation.list"); err != nil || strings.Contains(out, "Managed service") {
		t.Fatalf("`opencode api` does not reach the probe's service, the probe ends here: %v %.300s", err, out)
	}

	// 1. The page »Konnektoren«: the connector under its name, connected, »Auf Anfrage«.
	var c connectorView
	if !wait("the connector connects", 90*time.Second, func() bool {
		view, err := a.connectorsView()
		if err != nil {
			return false
		}
		for _, x := range view["connectors"].([]connectorView) {
			if x.ID == "demo-bank" {
				c = x
			}
		}
		return c.State == "ok"
	}) {
		t.Fatalf("state: %+v (see %s)", c, filepath.Join(scratch, "serve.log"))
	}
	ok(c.Name == "Demo-Bank" && c.Given && c.Mode == "ask" && !c.Editable, "the page shows »Demo-Bank«, Vorgegeben, Auf Anfrage, verbunden", c)

	// 2. Its events, as the page of the connector gets them (GET /api/connectors/events).
	events, _ := a.eventsView("demo-bank")["events"].([]connectorEvent)
	titles := map[string]string{}
	var big connectorEvent
	for _, ev := range events {
		titles[ev.Name] = ev.Title
		if ev.Name == "buchung.gross" {
			big = ev
		}
	}
	ok(len(events) == 7 && titles["buchung.neu"] == "Neue Buchung" && titles["kurs.sprung"] == "Kurs stark verändert", "seven events with German titles", titles)
	ok(len(big.Fields) == 1 && big.Fields[0].Name == "ab_betrag_eur" && big.Fields[0].Type == "number" && big.Fields[0].Title == "Ab Betrag in Euro",
		"»Große Buchung« has its filter as a number field", big.Fields)

	// 3. An own agent with an execution »Wenn etwas passiert«; the app sets the trigger up.
	def := specialAgent{ID: "grosse-buchung", Name: "Große Buchung prüfen", Description: "Probe",
		Prompt: "Eine große Buchung wurde gemeldet. Lies mit dem Konnektor Demo-Bank (run_sql) die Buchung zur transaktion_id aus dem Ereignis " +
			"und antworte in einem Satz mit Gegenpartei, Betrag in Euro und Verwendungszweck.", Output: agentOutput{Type: "text"}}
	if _, err := e.saveLocalDraft(def, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive(def.ID, ""); err != nil {
		t.Fatal(err)
	}
	x, err := e.saveExecution(localExecution{Agent: localPrefix + def.ID, Name: "Probe", Mode: "event",
		Event: &agentEvent{Server: "demo-bank", Event: "buchung.gross", Args: json.RawMessage(`{"ab_betrag_eur": 5000}`)}})
	if err != nil {
		t.Fatalf("execution: %v", err)
	}
	if bad, err := e.saveExecution(localExecution{Agent: localPrefix + def.ID, Mode: "event", Event: &agentEvent{Server: "demo-bank", Event: "gibt.es.nicht"}}); err == nil {
		t.Errorf("ANDERS an event the connector does not offer was saved: %+v", bad)
	}
	e.syncLocal()
	type automation struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Count   int    `json:"runCount"`
		Outcome string `json:"lastOutcome"`
		Trigger struct {
			Type, Server, Event string
			Args                json.RawMessage
		} `json:"trigger"`
		Action struct {
			To struct {
				Session string `json:"session"`
			} `json:"to"`
		} `json:"action"`
	}
	find := func() *automation {
		var list []automation
		if e.api("experimental.automation.list", nil, nil, &list) != nil {
			return nil
		}
		for i := range list {
			if list[i].Trigger.Type == "event" && strings.Contains(list[i].Name, x.ID) {
				return &list[i]
			}
		}
		return nil
	}
	var made *automation
	if !wait("the trigger is set up (a session with "+model+" creates the automation)", 3*time.Minute, func() bool { made = find(); return made != nil }) {
		t.Fatalf("no automation (see %s)", filepath.Join(scratch, "app.log"))
	}
	ok(made.Status == "active" && made.Trigger.Server == "demo-bank" && made.Trigger.Event == "buchung.gross" && strings.Contains(string(made.Trigger.Args), "5000"),
		"automation: active, on buchung.gross of demo-bank with the filter", made)
	subscribed := func() bool {
		data, _ := os.ReadFile(trace)
		return strings.Contains(string(data), `"method": "events/stream"`)
	}
	wait("opencode subscribes at the bank", 20*time.Second, subscribed)
	withAgent := false
	forgetEvents()
	for _, ev := range a.eventsView("demo-bank")["events"].([]connectorEvent) {
		withAgent = withAgent || (ev.Name == "buchung.gross" && len(ev.Agents) == 1 && ev.Agents[0].Name == def.Name)
	}
	ok(withAgent, "the page of the connector names the agent at »Große Buchung«")

	// 4. Something happens at the bank: first what the filter leaves out, then a large booking.
	ctl := func(args ...string) string {
		cmd := exec.Command(python, append([]string{filepath.Join(bank, "demo_bank_ctl.py"), "--port", fmt.Sprint(portBank)}, args...)...)
		cmd.Env = append(os.Environ(), bankEnv...)
		out, _ := cmd.CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	ctl("ereignis", "kurssprung")
	time.Sleep(5 * time.Second)
	if got := find(); got == nil || got.Count != 0 {
		t.Errorf("ANDERS another event started the agent: %+v", got)
	}
	mark, _ := os.ReadFile(trace)
	fired := ctl("ereignis", "grosse-buchung")
	var booked struct {
		ID int `json:"transaktion_id"`
	}
	json.Unmarshal([]byte(fired), &booked)
	ok(booked.ID > 0, "the bank books a large transfer on demand", fired)
	var ran *automation
	wait("the event starts the agent", 2*time.Minute, func() bool { ran = find(); return ran != nil && ran.Count >= 1 })
	if ran != nil {
		ok(ran.Outcome == "fired" || ran.Outcome == "", "the run was started", ran.Outcome)
	}
	// The run asks the bank about that booking – the connector is »Auf Anfrage«, the run may use it.
	asked := func() bool {
		data, _ := os.ReadFile(trace)
		rest := string(data[len(mark):])
		return strings.Contains(rest, `"method": "tools/call"`) && strings.Contains(rest, fmt.Sprint(booked.ID))
	}
	ok(wait("the agent reads the booking through the connector", 3*time.Minute, asked), "the run called run_sql for the booking of the event")
	if ran != nil && ran.Action.To.Session != "" {
		call := func() string {
			s := readServiceFile(e.serviceFiles())
			if s == nil {
				return ""
			}
			res, err := s.request("POST", "/api/experimental/session/"+ran.Action.To.Session+"/wait", strings.NewReader("{}"), 5*time.Minute)
			if err == nil {
				res.Body.Close()
			}
			res, err = s.request("GET", "/api/session/"+ran.Action.To.Session+"/message", nil, time.Minute)
			if err != nil {
				return ""
			}
			defer res.Body.Close()
			data, _ := io.ReadAll(res.Body)
			return string(data)
		}
		text := call()
		if i := strings.LastIndex(text, `"type":"text"`); i >= 0 {
			end := i + 700
			if end > len(text) {
				end = len(text)
			}
			t.Logf("INFO   last text of the run: %s", text[i:end])
		}
	}
	for _, id := range func() (ids []string) {
		var list []automation
		e.api("experimental.automation.list", nil, nil, &list)
		for _, x := range list {
			ids = append(ids, x.ID)
		}
		return
	}() {
		e.api("experimental.automation.remove", map[string]string{"automationID": id}, nil, nil)
	}
}
