package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pluginZip puts a plugin zip (files by name inside it) into the source and returns its
// manifest entry.
func (d *device) pluginZip(name string, files map[string]string) string {
	d.t.Helper()
	data := zipOf(d.t, files)
	if err := os.WriteFile(filepath.Join(d.source, "files", name), data, 0o644); err != nil {
		d.t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf(`{"file": %q, "sha256": %q}`, name, hex.EncodeToString(sum[:]))
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	z.Close()
	return buf.Bytes()
}

func zipPlugins(tag, zipEntry string) string {
	return fmt.Sprintf(`"config": {
  "plugins": [{"package": "git+https://example.org/pii.git#%s", "options": {"userKey": "{file:nutzer.key}"}}],
  "pluginFiles": {"git+https://example.org/pii.git#%s": %s},
  "credentials": [{"file": "nutzer.key", "label": "Nutzerschlüssel", "secret": true}]
}`, tag, tag, zipEntry)
}

// A device that had its plugin from git takes it from the zip: the folder in place of the
// address (options kept, one entry), unpacked with its checksum; the next version replaces
// the folder and the old one goes.
func TestPluginsComeFromTheirZips(t *testing.T) {
	d := setUp(t)
	cli := fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}`, platformKey(), d.cli("2.4.3"))
	d.publish(2, cli+", "+zipPlugins("v2", d.pluginZip("pii-2.0.0.zip", map[string]string{
		"pii/package.json": `{"name":"pii","version":"2.0.0"}`, "pii/server.js": "export default {}", "pii/skills/a/SKILL.md": "a",
	})))
	d.expect(d.run("apply"), exitOK)
	folder := d.path(".brain-setup", "plugins", "pii-2.0.0")
	config := d.read(".config", "opencode", "opencode.json")
	if !strings.Contains(config, pluginPath(folder)) || strings.Contains(config, "pii.git") || !strings.Contains(config, `"userKey": "{file:nutzer.key}"`) {
		t.Fatalf("configuration:\n%s\n%s", config, d.out.String())
	}
	if strings.Count(config, `"package"`) != 1 {
		t.Fatalf("one entry expected:\n%s", config)
	}
	if !exists(filepath.Join(folder, "skills", "a", "SKILL.md")) || !exists(filepath.Join(folder, pluginMarker)) {
		t.Fatal("plugin not unpacked")
	}
	if !strings.Contains(d.out.String(), "Plugin pii-2.0.0 geladen") {
		t.Errorf("report:\n%s", d.out.String())
	}

	// Nothing to do the second time, and the check finds the folders loaded.
	d.expect(d.run("check"), exitOK)
	os.Remove(d.path("fake", "calls"))
	d.expect(d.run("apply"), exitOK)
	if strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Error("an unchanged plugin restarted the service")
	}

	d.publish(3, cli+", "+zipPlugins("v3", d.pluginZip("pii-2.0.1.zip", map[string]string{
		"pii/package.json": `{"name":"pii","version":"2.0.1"}`, "pii/server.js": "export default {}",
	})))
	d.expect(d.run("apply"), exitOK)
	config = d.read(".config", "opencode", "opencode.json")
	if !strings.Contains(config, "pii-2.0.1") || strings.Contains(config, "pii-2.0.0") || strings.Count(config, `"package"`) != 1 {
		t.Fatalf("configuration after the next version:\n%s", config)
	}
	// the version before stays as a fallback; the one before that goes
	if !exists(folder) || !exists(d.path(".brain-setup", "plugins", "pii-2.0.1", "package.json")) {
		t.Fatal("fallback folder removed or new one missing")
	}
	d.publish(4, cli+", "+zipPlugins("v4", d.pluginZip("pii-2.0.2.zip", map[string]string{
		"pii/package.json": `{"name":"pii","version":"2.0.2"}`, "pii/server.js": "export default {}",
	})))
	d.expect(d.run("apply"), exitOK)
	if exists(folder) || !exists(d.path(".brain-setup", "plugins", "pii-2.0.1")) || !exists(d.path(".brain-setup", "plugins", "pii-2.0.2", "package.json")) {
		t.Fatal("not only the version before kept")
	}
}

// A zip that does not match its checksum is not unpacked, and the configuration that would
// name its folder is not kept.
func TestPluginZipWithWrongChecksum(t *testing.T) {
	d := setUp(t)
	before := d.read(".config", "opencode", "opencode.json")
	entry := d.pluginZip("pii-2.0.0.zip", map[string]string{"pii/package.json": "{}"})
	entry = strings.Replace(entry, `"sha256": "`, `"sha256": "0`, 1)
	entry = entry[:strings.LastIndex(entry, `"`)-1] + `"}`
	cli := fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}`, platformKey(), d.cli("2.4.3"))
	d.publish(2, cli+", "+zipPlugins("v2", entry))
	d.expect(d.run("apply"), exitProblem)
	if exists(d.path(".brain-setup", "plugins", "pii-2.0.0")) {
		t.Fatal("a zip with a wrong checksum was unpacked")
	}
	if got := d.read(".config", "opencode", "opencode.json"); got != before {
		t.Fatalf("configuration not taken back:\n%s", got)
	}
}

// A list that still names the git address (a device set up by hand) gets the folder in the
// same place instead of a second entry.
func TestMergeReplacesTheGitAddressOfAZipPlugin(t *testing.T) {
	e := &env{base: "/home/u/.brain-setup"}
	m := &manifest{}
	m.Config.Plugins = []json.RawMessage{
		json.RawMessage(`{"package": "git+https://x/r.git#v2", "options": {"a": 1}}`),
		json.RawMessage(`"git+https://x/r.git#wiki-v2::path:wiki"`),
	}
	m.Config.PluginFiles = map[string]artifact{
		"git+https://x/r.git#v2":                 {File: "r-2.0.0.zip"},
		"git+https://x/r.git#wiki-v2::path:wiki": {File: "r-wiki-2.0.0.zip"},
	}
	e.localizePlugins(m)
	e.localizePlugins(m) // twice: the same
	text := `{"plugins": ["other", {"package": "git+https://x/r.git#v1", "options": {"a": 1}}, "git+https://x/r.git#wiki-v1::path:wiki"]}`
	res, err := mergeConfig(text, m, &state{})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Plugins []json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal([]byte(res.text), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"other", "/home/u/.brain-setup/plugins/r-2.0.0", "/home/u/.brain-setup/plugins/r-wiki-2.0.0"}
	if len(got.Plugins) != 3 {
		t.Fatalf("plugins: %s", res.text)
	}
	for i, w := range want {
		if p := pluginPackage(got.Plugins[i]); p != w {
			t.Errorf("plugin %d: %q, want %q (%s)", i, p, w, res.text)
		}
	}
	if !strings.Contains(string(got.Plugins[1]), `"a"`) {
		t.Errorf("options lost: %s", got.Plugins[1])
	}
}

func TestLocalPluginNames(t *testing.T) {
	for _, c := range []struct{ pkg, id, name, tag string }{
		{"/Users/a/.brain-setup/plugins/opencode4brain-0.20.0", "/Users/a/.brain-setup/plugins/opencode4brain", "opencode4brain", "0.20.0"},
		{"C:/Users/a/.brain-setup/plugins/opencode-wiki-2.0.2", "C:/Users/a/.brain-setup/plugins/opencode-wiki", "opencode-wiki", "2.0.2"},
		{"/opt/x/plugin", "/opt/x/plugin", "plugin", ""},
	} {
		if got := pluginID(c.pkg); got != c.id {
			t.Errorf("pluginID(%q) = %q", c.pkg, got)
		}
		if name, tag := pluginLabel(c.pkg); name != c.name || tag != c.tag {
			t.Errorf("pluginLabel(%q) = %q, %q", c.pkg, name, tag)
		}
	}
	for in, want := range map[string]string{
		"file:///Users/A/p/x-1.0.0/":   "/users/a/p/x-1.0.0",
		"/Users/A/p/x-1.0.0":           "/users/a/p/x-1.0.0",
		`C:\Users\A\p\x-1.0.0`:         "c:/users/a/p/x-1.0.0",
		"file:///C:/Users/A/p/x-1.0.0": "c:/users/a/p/x-1.0.0",
		"git+https://x/r.git#v1":       "git+https://x/r.git#v1",
	} {
		if got := pluginTarget(in); got != want {
			t.Errorf("pluginTarget(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnpackPluginRefusesOddZips(t *testing.T) {
	dir := t.TempDir()
	for name, files := range map[string]map[string]string{
		"two folders": {"a/package.json": "{}", "b/x": "1"},
		"outside":     {"a/../../x": "1", "a/package.json": "{}"},
		"no package":  {"a/server.js": "1"},
	} {
		file := filepath.Join(dir, "p.zip")
		os.WriteFile(file, zipOf(t, files), 0o644)
		target := filepath.Join(dir, "plugins", "p-1.0.0")
		if err := unpackPlugin(file, target, "x"); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if exists(target) {
			t.Errorf("%s: folder left", name)
		}
	}
}
