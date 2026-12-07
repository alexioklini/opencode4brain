package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A connector that comes with the manifest (the first one: demo-bank/). The test reads the very
// fragment the README of the connector tells to add to the manifest, so the two cannot drift.
func demoBankManifest(t *testing.T) *manifest {
	t.Helper()
	data, err := os.ReadFile("../demo-bank/manifest-fragment.json")
	if err != nil {
		t.Fatal(err)
	}
	m := &manifest{}
	if err := json.Unmarshal(data, m); err != nil {
		t.Fatal(err)
	}
	if m.Faehigkeiten == nil || len(m.Config.Settings) == 0 {
		t.Fatalf("the fragment names no connector: %s", data)
	}
	return m
}

func TestGivenConnectorFromTheManifest(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	t.Setenv(ownConnectorsEnv, "")
	m := demoBankManifest(t)

	// The settings of the manifest make the entry, beside what the user has; a second run changes nothing.
	const users = `{
  // mine
  "model": "llmrouter/rhapsody-4.1",
  "mcp": { "servers": { "notizen": { "type": "local", "command": ["notizen"] } } }
}
`
	res, err := mergeConfig(users, m, newState())
	if err != nil {
		t.Fatal(err)
	}
	put(t, e.configFile(), res.text)
	s := server(t, e, "demo-bank")
	headers, _ := s["headers"].(map[string]any)
	if s["type"] != "remote" || !strings.HasPrefix(s["url"].(string), "https://") || !strings.HasSuffix(s["url"].(string), "/mcp") ||
		s["oauth"] != false || headers["Authorization"] != "Bearer {file:nutzer.key}" || len(s) != 4 {
		t.Fatalf("entry: %v", s)
	}
	if !strings.Contains(res.text, "// mine") || server(t, e, "notizen")["type"] != "local" {
		t.Fatalf("the user's part is gone:\n%s", res.text)
	}
	if again, err := mergeConfig(res.text, m, newState()); err != nil || again.text != res.text || len(again.changes) != 0 {
		t.Fatalf("second run: %v %v", err, again.changes)
	}

	// In the window: its name and its line, »Vorgegeben«, »Auf Anfrage«, nothing to change but the level.
	a.status = &deviceStatus{manifest: m}
	view, err := a.connectorsView()
	if err != nil {
		t.Fatal(err)
	}
	if view["may_add"] != false {
		t.Errorf("may_add: %v", view["may_add"])
	}
	var c *connectorView
	for i, x := range view["connectors"].([]connectorView) {
		if x.ID == "demo-bank" {
			c = &view["connectors"].([]connectorView)[i]
		}
	}
	if c == nil || c.Name != "Demo-Bank" || c.Description == "" || !c.Given || c.Mode != "ask" || c.Fixed || c.Editable || c.Local || c.Auth != "none" {
		t.Fatalf("view: %+v", c)
	}
	for _, word := range []string{"MCP", "Server", "JSON", "Konnektor", "demo-bank"} {
		if strings.Contains(c.Name+" "+c.Description, word) {
			t.Errorf("%q in %q / %q", word, c.Name, c.Description)
		}
	}
	// »Auf Anfrage« is a rule in the file; the plugin of terminal and desktop finds level and name.
	if list := ruleList(t, e, "permissions"); len(list) != 2 || list[0] != "demo-bank_* * deny" && list[1] != "demo-bank_* * deny" {
		t.Fatalf("permissions: %v", list)
	}
	var file struct {
		Defaults struct {
			Connectors map[string]string `json:"connectors"`
		} `json:"defaults"`
		Info map[string]connectorInfo `json:"connector_info"`
	}
	if err := json.Unmarshal([]byte(read(t, e.capPath())), &file); err != nil {
		t.Fatal(err)
	}
	if file.Defaults.Connectors["demo-bank"] != "ask" || file.Info["demo-bank"].Title != "Demo-Bank" || file.Info["demo-bank"].Description != c.Description {
		t.Fatalf("levels file: %+v", file)
	}
	before := stat(t, e.capPath()).ModTime()
	a.connectorsView()
	if !stat(t, e.capPath()).ModTime().Equal(before) {
		t.Error("the levels file was written without a change")
	}

	// The user may not change or remove it, only set its level.
	if _, err := call("connectors/save", `{"id": "demo-bank", "title": "Meins", "address": "https://woanders.example/x", "auth": "none"}`); err == nil {
		t.Error("a given connector was changed")
	}
	if _, err := call("connectors/remove", `{"id": "demo-bank"}`); err == nil {
		t.Error("a given connector was removed")
	}
	if _, err := call("connectors/mode", `{"id": "demo-bank", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "demo-bank"); s["disabled"] != true {
		t.Fatalf("off: %v", s)
	}
	// »Aus« survives the next run of the manifest: it sets its own fields, not the whole entry.
	text := read(t, e.configFile())
	if again, err := mergeConfig(text, m, newState()); err != nil || again.text != text {
		t.Fatalf("the manifest undid »Aus«: %v\n%s", err, again.text)
	}
	if _, err := call("connectors/mode", `{"id": "demo-bank", "mode": "always"}`); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "demo-bank"); s["disabled"] == true || len(ruleList(t, e, "permissions")) != 1 {
		t.Fatalf("always: %v %v", s, ruleList(t, e, "permissions"))
	}

	// In a chat it carries its name.
	f := newFakeCapService(t)
	f.session("s1", "")
	got, err := call("connectors/chat", `{"session": "s1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if item := chatItems(t, got)["demo-bank"]; item.Title != "Demo-Bank" || !item.On || item.Fixed {
		t.Fatalf("chat: %+v", item)
	}

	// A manifest that names a connector without a name leaves the user's words alone.
	levels := e.loadLevels()
	levels.Info["notizen"] = connectorInfo{Title: "Meine Notizen"}
	if err := e.saveLevels(levels); err != nil {
		t.Fatal(err)
	}
	m.Faehigkeiten.Connectors["notizen"] = capabilityRule{Mode: "ask"}
	if c := connByID(t, e, m.Faehigkeiten, nil, "notizen"); c.Name != "Meine Notizen" || !c.Given {
		t.Fatalf("named by the user: %+v", c)
	}
}

// The page of a connector that comes centrally shows its name and its line – not where it
// lives, and not its key in the file.
func TestGivenConnectorPage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	m := demoBankManifest(t)
	rule := m.Faehigkeiten.Connectors["demo-bank"]
	one, _ := json.Marshal(connectorView{ID: "demo-bank", Name: rule.Name, Description: rule.Description, Given: true, Mode: "ask",
		Address: "https://demo-bank.example/mcp", Auth: "none", State: "ok"})
	script := strings.Replace(faehUIHarness[:strings.Index(faehUIHarness, "// Still loading")], "ctx.isView =", "ctx.F_EVENTS = {}; ctx.isView =", 1) + `
ctx.state.faeh.skills = { mayAdd: false, list: [] };
ctx.state.faeh.connectors = { mayAdd: false, list: [` + string(one) + `] };
const visible = (html) => html.replace(/<[^>]*>/g, ' ');
for (const [what, html] of [['list', ctx.faehPage('connectors')], ['page', ctx.connectorPage('demo-bank')]]) {
  const text = visible(html);
  check(text.includes('Demo-Bank'), what + ': the name', html);
  for (const word of ['demo-bank', 'https://', '/mcp', 'MCP', 'Server', 'JSON', 'Bearer', 'nutzer.key']) check(!text.includes(word), what + ' shows ' + word, html);
  check(!html.includes('https://') && !html.includes('<input') && !html.includes('Entfernen'), what + ': nothing to change, no address', html);
}
check(ctx.faehPage('connectors').includes('Vorgegeben · verbunden') && !ctx.faehPage('connectors').includes('id="f-new"'), 'the row', ctx.faehPage('connectors'));
const page = ctx.connectorPage('demo-bank');
check(page.includes('Erfundene Kunden') && page.includes('Verbunden') && page.includes('Nicht nötig') && count(page, 'data-fmode=') === 3 && count(page, ' disabled') === 0, 'the page', page);
console.log(process.exitCode ? 'failed' : 'ok');
`
	harness := t.TempDir() + "/harness.js"
	if err := os.WriteFile(harness, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/faehigkeiten.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
