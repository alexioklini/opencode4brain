package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// A router and PII service in one: identity, costs, device reports, and the checks.
type fakeServices struct {
	*httptest.Server
	mu      sync.Mutex
	reports []string
	query   string
}

func newFakeServices(t *testing.T) *fakeServices {
	f := &fakeServices{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer geheim" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/me":
			fmt.Fprint(w, `{"admin":false,"user":{"id":3,"name":"anna","display_name":"Anna Berger","teams":[{"id":1,"name":"Vertrieb"}]}}`)
		case "/v1/usage/summary":
			f.mu.Lock()
			f.query = r.URL.RawQuery
			f.mu.Unlock()
			fmt.Fprint(w, `{"key":{"name":"anna-laptop"},"currency":"USD","complete":true,"periods":{"today":{"requests":3,"cost_usd":1.25},"week":{"cost_usd":2},"last_7_days":{"cost_usd":3},"last_30_days":{"requests":40,"cost_usd":12.5}},"budget":{"state":"running","per_working_day_eur":1.34}}`)
		case "/v1/devices/report":
			body, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.reports = append(f.reports, string(body)+" user="+r.Header.Get("x-user-token"))
			f.mu.Unlock()
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (d *device) servicesManifest(f *fakeServices, serial int) {
	d.publish(serial, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}},
"config": {
  "plugins": [{"package": "git+https://example.org/pii.git#v1", "options": {"userKey": "{file:nutzer.key}"}}],
  "credentials": [
    {"file": "llmrouter.url", "label": "Router"},
    {"file": "nutzer.key", "label": "Nutzerschlüssel", "secret": true}
  ]
},
"checks": [{"name": "Router", "urlFile": "llmrouter.url", "path": "/v1/me", "keyFile": "nutzer.key"}],
"identity": {"urlFile": "llmrouter.url", "path": "/v1/me", "keyFile": "nutzer.key"},
"usage": {"urlFile": "llmrouter.url", "path": "/v1/usage/summary", "keyFile": "nutzer.key"},
"report": {"urlFile": "llmrouter.url", "path": "/v1/devices/report", "keyFile": "nutzer.key", "userKeyFile": "nutzer.key"}`,
		platformKey(), d.cli("2.4.3")))
}

func (d *device) env() *env {
	e, err := newEnv()
	if err != nil {
		d.t.Fatal(err)
	}
	e.out, e.in, e.interactive = io.Discard, nil, false
	e.apps = []string{d.path("Applications", desktopApp)}
	if !exists(e.base + "/settings.json") {
		e.saveSettings(&settings{Sources: []string{d.source}, Channel: "stable", Desktop: new(bool)})
	}
	return e
}

func TestStatusCostsUserAndReport(t *testing.T) {
	d := newDevice(t)
	f := newFakeServices(t)
	d.servicesManifest(f, 1)
	e := d.env()

	s := collectStatus(e, true)
	if s.Overall != "setup" || s.CLI.Installed != "" || s.CLI.Wanted != "2.4.3" {
		t.Fatalf("before: %+v", s)
	}
	d.write(f.URL+"/\n", ".config", "opencode", "llmrouter.url")
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.expect(d.run("update"), exitOK)
	// The update at the terminal reported by itself.
	if len(f.reports) != 1 {
		t.Fatalf("reports after the update: %d", len(f.reports))
	}

	s = collectStatus(e, true)
	if s.Overall != "ok" {
		t.Fatalf("after: %s %v %v %v", s.Overall, s.problemList(), s.Deviations, s.Checks)
	}
	if s.User == nil || s.User.DisplayName != "Anna Berger" || len(s.User.Teams) != 1 {
		t.Errorf("user: %+v", s.User)
	}
	if s.Costs == nil || !strings.Contains(string(s.Costs.Budget), `"per_working_day_eur":1.34`) {
		t.Errorf("budget not passed on to the window: %+v", s.Costs)
	}
	if s.Costs == nil || s.Costs.Periods["today"].CostUSD != 1.25 || s.Costs.Periods["last_30_days"].Requests != 40 {
		t.Errorf("costs: %+v %s", s.Costs, s.CostsError)
	}
	if !strings.Contains(f.query, "tz=") && !strings.Contains(f.query, "utc_offset_minutes=") {
		t.Errorf("no time zone sent: %q", f.query)
	}
	if len(s.Plugins) != 1 || s.Plugins[0].Status != "active" || s.Plugins[0].Tag != "v1" {
		t.Errorf("plugins: %+v", s.Plugins)
	}
	// The key never appears in what the window gets.
	data, _ := json.Marshal(s)
	if strings.Contains(string(data), "geheim") {
		t.Error("the key is part of the status")
	}

	if err := e.report(s); err != nil {
		t.Fatal(err)
	}
	if len(f.reports) != 2 {
		t.Fatalf("reports: %v", f.reports)
	}
	report := f.reports[1]
	for _, want := range []string{`"overall":"ok"`, `"installed":"2.4.3"`, `"device_id":"`, "user=geheim"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %s: %s", want, report)
		}
	}
	body := strings.Split(report, " user=")[0]
	if strings.Contains(body, "geheim") || strings.Contains(body, f.URL) {
		t.Errorf("report carries a key or an address: %s", body)
	}
	// The device keeps its id.
	first := e.loadState().DeviceID
	e.report(s)
	if e.loadState().DeviceID != first || first == "" {
		t.Error("device id changed")
	}
}

func TestAppServiceNeedsTokenAndAdminKey(t *testing.T) {
	d := newDevice(t)
	f := newFakeServices(t)
	d.servicesManifest(f, 1)
	d.write(f.URL+"\n", ".config", "opencode", "llmrouter.url")
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	t.Setenv(adminKeyEnv, "")
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", srv.port)
	call := func(method, path, body string, headers map[string]string) (int, string) {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	token := map[string]string{"X-Token": srv.token}
	admin := map[string]string{"X-Token": srv.token, "X-Admin-Key": testAdminKey}

	if code, _ := call("GET", "/api/status", "", nil); code != 401 {
		t.Errorf("status without token: %d", code)
	}
	if code, _ := call("GET", "/?t=wrong", "", nil); code != 404 {
		t.Errorf("page with a wrong token: %d", code)
	}
	if code, body := call("GET", "/api/status", "", token); code != 200 || !strings.Contains(body, `"overall":"setup"`) {
		t.Errorf("status: %d %s", code, body)
	}
	if code, _ := call("POST", "/api/admin", `{"key":"wrong"}`, token); code != 403 {
		t.Errorf("wrong admin key accepted: %d", code)
	}
	if code, _ := call("POST", "/api/admin", `{"key":"`+testAdminKey+`"}`, token); code != 200 {
		t.Errorf("admin key refused: %d", code)
	}
	if code, _ := call("POST", "/api/run", `{"op":"update"}`, token); code != 403 {
		t.Errorf("update without admin key: %d", code)
	}
	if code, _ := call("POST", "/api/credentials/test", `{"values":{}}`, token); code != 403 {
		t.Errorf("credentials test without admin key: %d", code)
	}
	if code, body := call("POST", "/api/credentials/test", `{"values":{"nutzer.key":"falsch","llmrouter.url":"kein-url"}}`, admin); code != 200 ||
		!strings.Contains(body, "http://") || !strings.Contains(body, "abgelehnt") {
		t.Errorf("credentials test: %d %s", code, body)
	}
	// A look runs without the key.
	if code, _ := call("POST", "/api/run", `{"op":"check"}`, token); code != 202 {
		t.Errorf("check: %d", code)
	}
	waitOp(t, srv)
	if code, _ := call("POST", "/api/run", `{"op":"update"}`, admin); code != 202 {
		t.Errorf("update with admin key: %d", code)
	}
	op := waitOp(t, srv)
	if op.Code != exitOK || !exists(d.path(".opencode", "bin", "opencode")) {
		t.Fatalf("update from the app: %d\n%s", op.Code, strings.Join(op.Lines, "\n"))
	}
	if code, body := call("GET", "/api/status", "", token); code != 200 || !strings.Contains(body, `"overall":"ok"`) {
		t.Errorf("status after the update: %s", body)
	}
	if len(f.reports) == 0 {
		time.Sleep(200 * time.Millisecond)
	}
	f.mu.Lock()
	n := len(f.reports)
	f.mu.Unlock()
	if n == 0 {
		t.Error("the app did not report to the router")
	}
	_ = os.Getpid
}

func waitOp(t *testing.T, srv *appServer) operation {
	t.Helper()
	for i := 0; i < 400; i++ {
		srv.mu.Lock()
		op := srv.op
		collecting := srv.collecting
		srv.mu.Unlock()
		if op != nil && !op.Running && !collecting {
			return *op
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("operation did not end")
	return operation{}
}

// A plugin of the new state waits for the update: »Neue Version da«, not »Es gibt Probleme«.
func TestPluginWaitingForUpdateIsNoProblem(t *testing.T) {
	if !pendingUpdate([]string{"opencode.json: mcp.servers.tambas.url: ergänzt"}) {
		t.Fatal("a change to the configuration is an update")
	}
	if pendingUpdate([]string{"Plugin git+https://x#v1: nicht geladen"}) {
		t.Fatal("a plugin that fails to load alone is no update")
	}
	s := &deviceStatus{}
	s.CLI.Installed, s.Config.Exists, s.Config.Valid, s.Service.Running = "2.5.1", true, true, true
	s.Plugins = []pluginStatus{{Name: "opencode4brain", Tag: "0.22.2", Status: "update"}}
	s.Deviations = []string{"Plugin opencode4brain 0.22.2: neue Version"}
	s.assess()
	if s.Overall != "update" || len(s.problemList()) != 0 {
		t.Fatalf("overall %q, problems %v", s.Overall, s.problemList())
	}
	s.Plugins[0].Status = "missing"
	s.assess()
	if s.Overall != "problem" {
		t.Fatalf("a missing plugin without an update is a problem, got %q", s.Overall)
	}
}

// A service that lists none of our plugins (opencode right after a restart) gives no »nicht
// geladen«: the plugins count as unknown until it has loaded them (mac-test, beta 110).
func TestServiceStillStartingIsNoProblem(t *testing.T) {
	s := &deviceStatus{}
	s.CLI.Installed, s.Config.Exists, s.Config.Valid, s.Service.Running = "2.5.1", true, true, true
	s.Plugins = []pluginStatus{{Name: "opencode4brain", Tag: "0.22.2", Status: ""}}
	s.assess()
	if s.Overall == "problem" {
		t.Fatalf("unknown plugin state is no problem: %v", s.problemList())
	}
}
