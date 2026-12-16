package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const userConfig = `{
  // my own notes stay
  "$schema": "https://opencode.ai/config.json",
  "model": "llmrouter/rhapsody-4.1",
  "theme": "tokyonight", /* mine */
  "mcp": {
    "notes": { "type": "local", "command": ["notes-mcp"] }
  },
  "provider": {
    "own": { "name": "Mine" },
    "llmrouter": {
      "name": "old",
      "models": { "gone": { "id": "x" } }
    }
  },
  "plugins": [
    // the PII plugin
    {
      "package": "git+https://github.com/alexioklini/opencode4brain.git#v0.11.3",
      "options": { "vaultURL": "{file:piivault.url}" }
    },
    "my-own-plugin@1.0.0",
    "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.6.0::path:wiki"
  ]
}
`

func testManifest(t *testing.T, text string) *manifest {
	t.Helper()
	m := &manifest{}
	if err := json.Unmarshal([]byte(text), m); err != nil {
		t.Fatal(err)
	}
	return m
}

const wanted = `{
  "schema": 1, "serial": 7, "channel": "stable",
  "config": {
    "settings": [
      { "path": "/$schema", "value": "https://opencode.ai/config.json" },
      { "path": "/model", "value": "llmrouter/epos-5.3", "mode": "default" },
      { "path": "/small_model", "value": "llmrouter/elegy-5.3", "mode": "default" },
      { "path": "/provider/llmrouter", "value": { "name": "LLM-Router", "models": { "zeta": { "id": "z" }, "alpha": { "id": "a" } } } }
    ],
    "plugins": [
      { "package": "git+https://github.com/alexioklini/opencode4brain.git#v0.12.1", "options": { "vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}" } },
      "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.7.0::path:wiki"
    ]
  }
}`

func newState() *state {
	return &state{Defaults: map[string]json.RawMessage{}}
}

func TestMergeKeepsWhatIsTheUsers(t *testing.T) {
	m := testManifest(t, wanted)
	res, err := mergeConfig(userConfig, m, newState())
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{
		"// my own notes stay", `"theme": "tokyonight", /* mine */`, `"notes": { "type": "local", "command": ["notes-mcp"] }`,
		`"own": { "name": "Mine" }`, "// the PII plugin", `"my-own-plugin@1.0.0"`,
		// A model the user chose stays, because this program never wrote it.
		`"model": "llmrouter/rhapsody-4.1"`,
	} {
		if !strings.Contains(res.text, kept) {
			t.Errorf("lost: %s\n%s", kept, res.text)
		}
	}
	for _, gone := range []string{"v0.11.3", "wiki-v1.6.0", `"gone"`, `"old"`} {
		if strings.Contains(res.text, gone) {
			t.Errorf("still there: %s", gone)
		}
	}
	for _, added := range []string{`#v0.12.1"`, `"userKey": "{file:nutzer.key}"`, "wiki-v1.7.0::path:wiki", `"small_model": "llmrouter/elegy-5.3"`} {
		if !strings.Contains(res.text, added) {
			t.Errorf("missing: %s\n%s", added, res.text)
		}
	}
	// The order of the manifest is kept inside a managed value, and the result is valid JSON.
	if strings.Index(res.text, `"zeta"`) > strings.Index(res.text, `"alpha"`) {
		t.Error("key order of the manifest was not kept")
	}
	doc, err := openDocument(res.text)
	if err != nil {
		t.Fatalf("result is not valid: %v\n%s", err, res.text)
	}
	var plain map[string]any
	if err := json.Unmarshal(nodeJSON(doc.text, doc.root), &plain); err != nil {
		t.Fatal(err)
	}
	if n := len(plain["plugins"].([]any)); n != 3 {
		t.Errorf("plugins: %d entries, want 3", n)
	}
	if len(res.notes) != 1 || !strings.Contains(res.notes[0], "model") {
		t.Errorf("notes: %v", res.notes)
	}

	// A second run finds nothing to do and leaves the text byte for byte.
	st := newState()
	st.Defaults, st.Plugins = res.defaults, res.plugins
	again, err := mergeConfig(res.text, m, st)
	if err != nil {
		t.Fatal(err)
	}
	if again.text != res.text || len(again.changes) != 0 {
		t.Errorf("not stable: %v", again.changes)
	}
}

func TestMergeDefaultsFollowUntilTheUserChooses(t *testing.T) {
	m := testManifest(t, wanted)
	st := newState()
	res, err := mergeConfig("", m, st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.text, "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"model\": \"llmrouter/epos-5.3\"") {
		t.Errorf("new file:\n%s", res.text)
	}
	st.Defaults, st.Plugins = res.defaults, res.plugins

	// The manifest moves on: the device follows, because the value is still the one written.
	next := testManifest(t, strings.Replace(wanted, "llmrouter/epos-5.3", "llmrouter/saga-3.5", 1))
	res2, err := mergeConfig(res.text, next, st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res2.text, `"model": "llmrouter/saga-3.5"`) {
		t.Errorf("default did not follow:\n%s", res2.text)
	}
	st.Defaults = res2.defaults

	// The user chooses: from now on the manifest does not win.
	own := strings.Replace(res2.text, "llmrouter/saga-3.5", "llmrouter/canto-4", 1)
	res3, err := mergeConfig(own, m, st)
	if err != nil {
		t.Fatal(err)
	}
	if res3.text != own || len(res3.changes) != 0 {
		t.Errorf("the user's model was changed: %v", res3.changes)
	}
}

func TestMergePlugins(t *testing.T) {
	m := testManifest(t, wanted)
	st := newState()
	// Two entries of one plugin (an old version left behind) and a retired managed plugin.
	st.Plugins = []string{"git+https://example.org/old.git"}
	text := `{
	"plugins": [
		"git+https://example.org/old.git#v1",
		"git+https://github.com/alexioklini/opencode4brain.git#v0.9.0",
		"keep-me",
		"git+https://github.com/alexioklini/opencode4brain.git#v0.10.0",
	],
}`
	res, err := mergeConfig(text, m, st)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openDocument(res.text)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.text)
	}
	var plain struct{ Plugins []json.RawMessage }
	if err := json.Unmarshal(nodeJSON(doc.text, doc.root), &plain); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range plain.Plugins {
		got = append(got, pluginPackage(p))
	}
	want := "git+https://github.com/alexioklini/opencode4brain.git#v0.12.1 keep-me git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.7.0::path:wiki"
	if strings.Join(got, " ") != want {
		t.Errorf("plugins:\n got %v\nwant %s\n%s", got, want, res.text)
	}
	// Tabs of the file are used for what is added.
	if !strings.Contains(res.text, "\n\t\t{\n\t\t\t\"package\"") {
		t.Errorf("indent of the file not used:\n%s", res.text)
	}
}

func TestPluginID(t *testing.T) {
	for pkg, id := range map[string]string{
		"git+https://github.com/a/b.git#v1.2.3":             "git+https://github.com/a/b.git",
		"git+https://github.com/a/b.git#wiki-v1::path:wiki": "git+https://github.com/a/b.git::path:wiki",
		"git+https://github.com/a/b.git":                    "git+https://github.com/a/b.git",
		"name@1.2.3":                                        "name",
		"@scope/name@1.2.3":                                 "@scope/name",
		"@scope/name":                                       "@scope/name",
	} {
		if got := pluginID(pkg); got != id {
			t.Errorf("%s: %s, want %s", pkg, got, id)
		}
	}
}

func TestBrokenFileIsReportedWithItsPlace(t *testing.T) {
	// The mistake that once switched every plugin off: a missing comma.
	text := "{\n  \"a\": 1\n  \"b\": 2\n}"
	_, err := mergeConfig(text, testManifest(t, wanted), newState())
	if err == nil {
		t.Fatal("no error")
	}
	if got := describeSyntaxError(text, err); !strings.Contains(got, "Zeile 2") || !strings.Contains(got, "Komma fehlt") {
		t.Errorf("message: %s", got)
	}
	for _, bad := range []string{"", "[1]", `{"a": }`, `{"a": 1} x`, `{"a": "b`, `{/* open`} {
		if _, err := openDocument(bad); err == nil {
			t.Errorf("accepted: %q", bad)
		}
	}
}

func TestEditsKeepLineEndingsAndCommas(t *testing.T) {
	doc, err := openDocument("{\r\n  \"a\": 1,\r\n  \"list\": [],\r\n}\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.set([]string{"b", "c"}, []byte(`{"d":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := doc.appendElem(doc.lookup([]string{"list"}), []byte(`"x"`), 2); err != nil {
		t.Fatal(err)
	}
	want := "{\r\n  \"a\": 1,\r\n  \"list\": [\r\n    \"x\"\r\n  ],\r\n  \"b\": {\r\n    \"c\": {\r\n      \"d\": true\r\n    }\r\n  },\r\n}\r\n"
	if doc.text != want {
		t.Errorf("got  %q\nwant %q", doc.text, want)
	}
	// An equal value in another layout is not rewritten.
	if changed, _ := doc.set([]string{"b"}, []byte(`{"c":{"d":true}}`)); changed {
		t.Error("equal value was rewritten")
	}
	for i := 0; i < 1; i++ {
		if err := doc.removeElem(doc.lookup([]string{"list"}), 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := openDocument(doc.text); err != nil || strings.Contains(doc.text, `"x"`) {
		t.Errorf("after removal: %v %q", err, doc.text)
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"2.4.3", "2.4.3", 0}, {"2.4.3", "2.10.0", -1}, {"v2.5.0", "2.4.9", 1}, {"1.0", "1.0.1", -1}} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s ? %s = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	exact, minimum := &product{Version: "2.4.3"}, &product{Version: "2.4.3", Policy: "minimum"}
	if !exact.wants("2.5.0", "exact") || minimum.wants("2.5.0", "exact") || !minimum.wants("2.4.2", "exact") || !exact.wants("", "exact") {
		t.Error("policy")
	}
}

// A connector the manifest no longer brings goes from the file, with its rules; others stay.
func TestMergeRemovesAConnectorWithItsRules(t *testing.T) {
	text := `{
  "mcp": {
    "servers": {
      "demo-bank": { "type": "remote", "url": "https://x/mcp" }
    },
    "notes": { "type": "local", "command": ["notes-mcp"] }
  },
  "permissions": [
    { "action": "demo-bank_*", "resource": "*", "effect": "deny" },
    { "action": "tambas_*", "resource": "*", "effect": "deny" }
  ],
  "policies": [
    { "action": "mcp.use", "resource": "demo-bank", "effect": "deny" }
  ]
}
`
	m := testManifest(t, `{"schema": 1, "serial": 8, "config": {"remove": ["/mcp/servers/demo-bank", "/mcp/servers/nie-da"]}}`)
	res, err := mergeConfig(text, m, &state{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.text, "demo-bank") {
		t.Fatalf("demo-bank still there:\n%s", res.text)
	}
	if !strings.Contains(res.text, "tambas_*") || !strings.Contains(res.text, "notes-mcp") {
		t.Fatalf("other entries went too:\n%s", res.text)
	}
	if _, err := openDocument(res.text); err != nil {
		t.Fatal(err)
	}
	if len(res.changes) != 1 {
		t.Fatalf("changes: %v", res.changes)
	}
	again, _ := mergeConfig(res.text, m, &state{})
	if again.text != res.text || len(again.changes) != 0 {
		t.Fatal("a second run changes something")
	}
}

// The order of the models is the order of the chat's model choice: an update that only reorders
// them is written (beta 161, mac-test kept the old order), and the same order changes nothing.
func TestMergeWritesANewOrderOfTheModels(t *testing.T) {
	m := testManifest(t, wanted)
	first, err := mergeConfig(userConfig, m, newState())
	if err != nil {
		t.Fatal(err)
	}
	if got := modelOrderOfText(t, first.text); strings.Join(got, ",") != "llmrouter:zeta,llmrouter:alpha" {
		t.Fatalf("first order %v", got)
	}
	again, _ := mergeConfig(first.text, m, newState())
	if again.text != first.text || len(again.changes) != 0 {
		t.Errorf("same order changed something: %v", again.changes)
	}
	swapped := testManifest(t, strings.Replace(wanted, `"zeta": { "id": "z" }, "alpha": { "id": "a" }`, `"alpha": { "id": "a" }, "zeta": { "id": "z" }`, 1))
	res, _ := mergeConfig(first.text, swapped, newState())
	if got := modelOrderOfText(t, res.text); strings.Join(got, ",") != "llmrouter:alpha,llmrouter:zeta" || len(res.changes) == 0 {
		t.Errorf("new order not written: %v %v", got, res.changes)
	}
}

func modelOrderOfText(t *testing.T, text string) []string {
	t.Helper()
	file := t.TempDir() + "/opencode.json"
	doc, err := openDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	out = append(out, nodeJSON(doc.text, doc.root)...)
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return modelOrder(file)
}
