package main

// Whole runs against a device in a temporary folder: a folder as update source, signed with
// a key made for the test, and a stand-in for opencode that answers the few calls this
// program makes (version, running sessions, loaded plugins, restart).

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The stand-in reports every package it finds in the configuration as loaded; one whose
// name contains "bad" fails to load.
const fakeOpencode = `#!/bin/sh
D="$HOME/fake"
echo "$*" >> "$D/calls"
case "$1 $2" in
  "--version ") echo "opencode vVERSION" ;;
  "api session.active") cat "$D/active" 2>/dev/null || echo '{"data":{}}' ;;
  "api session.list") cat "$D/sessions" 2>/dev/null || echo '{"data":[]}' ;;
  "api plugin.list")
    printf '{"location":{},"data":[{"id":"x","source":{"type":"builtin"},"features":{},"state":{"status":"active"}}'
    for p in $(grep -o 'git+[^"]*' "$HOME/.config/opencode/opencode.json" 2>/dev/null); do
      case "$p" in
        *bad*) printf ',{"source":{"type":"package","target":"%s"},"features":{},"state":{"status":"failed","error":"kaputt"}}' "$p" ;;
        *) printf ',{"source":{"type":"package","target":"%s"},"features":{},"state":{"status":"active"}}' "$p" ;;
      esac
    done
    # plugin folders unpacked by brain-setup: loaded where the folder has a package.json
    for p in $(grep -o '"/[^"]*/\.brain-setup/plugins/[^"]*"' "$HOME/.config/opencode/opencode.json" 2>/dev/null | tr -d '"'); do
      if [ -f "$p/package.json" ]; then s=active; else s=failed; fi
      printf ',{"id":"x","source":{"type":"local","path":"%s"},"features":{},"state":{"status":"%s","error":"fehlt"}}' "$p" "$s"
    done
    echo ']}' ;;
  "service restart") echo restarted ;;
  "service get") cat "$D/service" 2>/dev/null || echo '{}' ;;
  "service set") printf '{"env":{"%s":"%s"}}' "$4" "$5" > "$D/service" ;;
  "service unset") echo '{}' > "$D/service" ;;
  "api experimental.automation.list") cat "$D/automations" 2>/dev/null || echo '{"data":[]}' ;;
  "api experimental.automation.delete") echo '{"data":{}}' ;;
  "api experimental.automation.create")
    # as opencode 2.4.3: a shell action needs a session
    case "$*" in
      *'"type":"shell"'*) case "$*" in *'"sessionID":"ses_'*) echo '{"data":{}}' ;; *) echo 'A shell action needs a session' >&2; exit 1 ;; esac ;;
      *) echo '{"data":{}}' ;;
    esac ;;
  "api session.get") echo '{"data":{"id":"ses_run"}}' ;;
  "api session.create") echo '{"data":{"id":"ses_run"}}' ;;
  "api session.prompt") if [ -x "$D/on-prompt" ]; then "$D/on-prompt" "$@"; fi; echo '{"data":{}}' ;;
  "api session.interrupt") echo '{"data":{}}' ;;
  "api session.permission.list") echo '{"data":[]}' ;;
  "api session.message.list") echo '{"data":[{"type":"idle","outcome":"succeeded"},{"type":"assistant","content":[{"type":"text","text":"Bericht fertig"}]}]}' ;;
esac
`

type device struct {
	t      *testing.T
	home   string
	source string
	key    ed25519.PrivateKey
	out    bytes.Buffer
	// What the user types at the next run; empty: nobody is there to answer.
	input string
}

func newDevice(t *testing.T) *device {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for opencode is a shell script")
	}
	d := &device{t: t, home: t.TempDir(), source: t.TempDir()}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	d.key = priv
	saved, savedPoll, savedApple := trustedKeys, pollInterval, appleLookups
	trustedKeys, pollInterval = []string{base64.StdEncoding.EncodeToString(pub)}, 5*time.Millisecond
	// A Mac with Apple's developer tools, whatever the test machine has (appletools_test.go: without).
	appleLookups = appleLookup{resolve: func(string) (string, error) { return "/Library/Developer/CommandLineTools", nil },
		exists: func(p string) bool { return p == "/Library/Developer/CommandLineTools/usr/bin/git" }}
	t.Cleanup(func() { trustedKeys, pollInterval, appleLookups = saved, savedPoll, savedApple })
	for k, v := range map[string]string{
		"HOME": d.home, "XDG_CONFIG_HOME": "", "BRAIN_SETUP_NO_AGENT": "1", "BRAIN_SETUP_HOME": "", "BRAIN_SETUP_REEXEC": "",
		adminKeyEnv: testAdminKey,
	} {
		t.Setenv(k, v)
	}
	os.MkdirAll(filepath.Join(d.home, "fake"), 0o755)
	os.MkdirAll(filepath.Join(d.source, "files"), 0o755)
	return d
}

func (d *device) path(parts ...string) string {
	return filepath.Join(append([]string{d.home}, parts...)...)
}

func (d *device) write(content string, parts ...string) {
	d.t.Helper()
	p := d.path(parts...)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		d.t.Fatal(err)
	}
}

func (d *device) read(parts ...string) string {
	data, _ := os.ReadFile(d.path(parts...))
	return string(data)
}

// artifact puts a zip with one file into the source and returns its manifest entry.
func (d *device) artifact(name, inner, content string) string {
	d.t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: inner, Method: zip.Deflate}
	h.SetMode(0o755)
	w, _ := z.CreateHeader(h)
	w.Write([]byte(content))
	z.Close()
	if err := os.WriteFile(filepath.Join(d.source, "files", name), buf.Bytes(), 0o644); err != nil {
		d.t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return fmt.Sprintf(`{"file": %q, "sha256": %q}`, name, hex.EncodeToString(sum[:]))
}

func (d *device) cli(version string) string {
	return d.artifact("opencode-"+version+".zip", "opencode", strings.Replace(fakeOpencode, "VERSION", version, 1))
}

// publish signs a manifest and puts it into the source.
func (d *device) publish(serial int, body string) {
	d.t.Helper()
	text := fmt.Sprintf(`{"schema": 3, "serial": %d, "channel": "stable", "readyTimeoutSeconds": 1, "admin": %s, %s}`, serial, testAdminJSON(), body)
	os.WriteFile(filepath.Join(d.source, "stable.json"), []byte(text), 0o644)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(d.key, []byte(text)))
	os.WriteFile(filepath.Join(d.source, "stable.json.sig"), []byte(sig), 0o644)
}

func (d *device) run(args ...string) int {
	d.t.Helper()
	e, err := newEnv()
	if err != nil {
		d.t.Fatal(err)
	}
	d.out.Reset()
	e.out = &d.out
	e.apps = []string{d.path("Applications", desktopApp)}
	e.in, e.interactive, e.hidden = bufio.NewReader(strings.NewReader(d.input)), d.input != "", false
	d.input = ""
	if !exists(filepath.Join(e.base, "settings.json")) {
		e.saveSettings(&settings{Sources: []string{d.source}, Channel: "stable"})
	}
	return dispatch(e, args)
}

func (d *device) expect(code, want int) {
	d.t.Helper()
	if code != want {
		d.t.Fatalf("exit %d, want %d:\n%s", code, want, d.out.String())
	}
}

func plugins(tag string) string {
	return fmt.Sprintf(`"config": {
  "settings": [{"path": "/model", "value": "llmrouter/epos", "mode": "default"}],
  "plugins": [{"package": "git+https://example.org/pii.git#%s", "options": {"userKey": "{file:nutzer.key}"}}],
  "credentials": [{"file": "nutzer.key", "label": "Nutzerschlüssel", "secret": true}],
  "files": {"piivault.url": "http://vault.example:8765"}
}`, tag)
}

func TestFreshDeviceToWantedState(t *testing.T) {
	d := newDevice(t)
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.4.3"), plugins("v1")))

	// Nothing installed yet: the check names what is missing and changes nothing.
	d.expect(d.run("check"), exitProblem)
	if !strings.Contains(d.out.String(), "opencode CLI: nicht installiert → 2.4.3") || exists(d.path(".opencode")) {
		t.Fatalf("check:\n%s", d.out.String())
	}

	// The key is not there and nobody to ask: programs are installed, the configuration waits.
	d.expect(d.run("update"), exitProblem)
	if !strings.Contains(d.out.String(), "Zugangsdaten fehlen (nutzer.key") || exists(d.path(".config", "opencode", "opencode.json")) {
		t.Fatalf("apply without key:\n%s", d.out.String())
	}
	if got := d.read(".opencode", "bin", "opencode"); !strings.Contains(got, "v2.4.3") {
		t.Fatal("CLI was not installed")
	}
	if !strings.Contains(d.read(".zshrc"), ".opencode/bin") {
		t.Error("search path was not extended")
	}

	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.expect(d.run("apply"), exitOK)
	config := d.read(".config", "opencode", "opencode.json")
	if !strings.Contains(config, "pii.git#v1") || !strings.Contains(config, `"model": "llmrouter/epos"`) {
		t.Fatalf("configuration:\n%s", config)
	}
	if got := strings.TrimSpace(d.read(".config", "opencode", "piivault.url")); got != "http://vault.example:8765" {
		t.Errorf("piivault.url: %q", got)
	}
	if !strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Error("service was not restarted")
	}
	// The service runs without Claude Code's skills and CLAUDE.md.
	if !strings.Contains(d.read("fake", "calls"), "service set env OPENCODE_DISABLE_CLAUDE_CODE 1") {
		t.Error("service environment was not set")
	}

	// In order now; a further run changes nothing and does not restart.
	os.Remove(d.path("fake", "calls"))
	d.expect(d.run("check"), exitOK)
	d.expect(d.run("apply"), exitOK)
	if strings.Contains(d.read("fake", "calls"), "service restart") || d.read(".config", "opencode", "opencode.json") != config {
		t.Error("a run without changes touched the device")
	}
}

func setUp(t *testing.T) *device {
	d := newDevice(t)
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.4.3"), plugins("v1")))
	d.expect(d.run("apply"), exitOK)
	os.Remove(d.path("fake", "calls"))
	return d
}

func TestUpdateWaitsForRunningSession(t *testing.T) {
	d := setUp(t)
	d.publish(2, fmt.Sprintf(`"opencode": {"version": "2.5.0", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.5.0"), plugins("v2")))
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")

	d.expect(d.run("apply"), exitDeferred)
	if strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v2") || strings.Contains(d.read(".opencode", "bin", "opencode"), "2.5.0") {
		t.Fatal("changed although a session is running")
	}
	if strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Fatal("restarted although a session is running")
	}

	// The session ends: the next run does it.
	os.Remove(d.path("fake", "active"))
	d.expect(d.run("apply"), exitOK)
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v2") || !strings.Contains(d.read(".opencode", "bin", "opencode"), "2.5.0") {
		t.Fatalf("not updated:\n%s", d.out.String())
	}
	backups, _ := filepath.Glob(d.path(".config", "opencode", "opencode.json"+backupMarker+"*"))
	if len(backups) != 1 {
		t.Errorf("copies of the state before: %v", backups)
	}
}

func TestDeadlineAndForceEndTheWaiting(t *testing.T) {
	d := setUp(t)
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	d.publish(2, plugins("v2"))
	d.expect(d.run("apply"), exitDeferred)
	d.expect(d.run("apply", "--force"), exitOK)
	d.publish(3, `"deadline": "2020-01-01", `+plugins("v3"))
	d.expect(d.run("apply"), exitOK)
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v3") {
		t.Fatal("deadline did not end the waiting")
	}
}

func TestFailedPluginTakesConfigurationBack(t *testing.T) {
	d := setUp(t)
	before := d.read(".config", "opencode", "opencode.json")
	d.publish(2, plugins("bad"))
	d.expect(d.run("apply"), exitProblem)
	if d.read(".config", "opencode", "opencode.json") != before {
		t.Fatalf("configuration was not taken back:\n%s", d.out.String())
	}
	if n := strings.Count(d.read("fake", "calls"), "service restart"); n != 2 {
		t.Errorf("%d restarts, want 2 (with the new state, with the old one)", n)
	}
	if !strings.Contains(d.out.String(), "zurückgenommen") || !strings.Contains(d.out.String(), "kaputt") || strings.Contains(d.out.String(), "✓ opencode.json") {
		t.Errorf("report:\n%s", d.out.String())
	}

	// A corrected manifest goes through.
	d.publish(3, plugins("v2"))
	d.expect(d.run("apply"), exitOK)
}

func TestManifestMustBeSignedAndNotOlder(t *testing.T) {
	d := setUp(t)
	d.publish(5, plugins("v2"))
	d.expect(d.run("apply"), exitOK)

	// An older, validly signed manifest (a replay) is refused.
	d.publish(4, plugins("v1"))
	d.expect(d.run("apply"), exitProblem)
	if !strings.Contains(d.out.String(), "älter") {
		t.Errorf("report:\n%s", d.out.String())
	}

	// A changed manifest no longer fits its signature.
	d.publish(6, plugins("v3"))
	file := filepath.Join(d.source, "stable.json")
	data, _ := os.ReadFile(file)
	os.WriteFile(file, bytes.Replace(data, []byte("#v3"), []byte("#v9"), 1), 0o644)
	d.expect(d.run("apply"), exitProblem)
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v2") {
		t.Fatal("an unsigned state was applied")
	}

	// A file that does not match its checksum is not installed.
	d.publish(7, fmt.Sprintf(`"opencode": {"version": "2.6.0", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.6.0"), plugins("v2")))
	os.WriteFile(filepath.Join(d.source, "files", "opencode-2.6.0.zip"), []byte("something else"), 0o644)
	d.expect(d.run("apply"), exitProblem)
	if !strings.Contains(d.read(".opencode", "bin", "opencode"), "2.4.3") {
		t.Fatal("a file with a wrong checksum was installed")
	}
}

// The stable manifest names the beta it was promoted from (`"beta"`, written by build.mjs --promote
// for the router): brain-setup ignores the field, and it is covered by the signature like the rest.
func TestStableManifestWithItsBetaSerial(t *testing.T) {
	d := setUp(t)
	d.publish(5, `"beta": 132, `+plugins("v2"))
	d.expect(d.run("apply"), exitOK)
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v2") {
		t.Fatalf("not applied:\n%s", d.out.String())
	}
	d.publish(6, `"beta": 133, `+plugins("v3"))
	file := filepath.Join(d.source, "stable.json")
	data, _ := os.ReadFile(file)
	os.WriteFile(file, bytes.Replace(data, []byte(`"beta": 133`), []byte(`"beta": 140`), 1), 0o644)
	d.expect(d.run("apply"), exitProblem)
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "#v2") {
		t.Fatal("a manifest with a changed beta serial was applied")
	}
}

func TestBrokenConfigurationIsNotTouched(t *testing.T) {
	d := setUp(t)
	broken := "{\n  \"model\": \"x\"\n  \"plugins\": []\n}\n"
	d.write(broken, ".config", "opencode", "opencode.json")
	d.expect(d.run("apply"), exitProblem)
	if d.read(".config", "opencode", "opencode.json") != broken || !strings.Contains(d.out.String(), "Zeile 2") {
		t.Fatalf("report:\n%s", d.out.String())
	}
}

func TestDesktopAppIsInstalledWhenOlder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("unpacking the app uses ditto")
	}
	d := newDevice(t)
	plist := `<plist><dict><key>CFBundleShortVersionString</key><string>VERSION</string></dict></plist>`
	app := func(v string) string {
		return d.artifact("desktop-"+v+".zip", desktopApp+"/Contents/Info.plist", strings.Replace(plist, "VERSION", v, 1))
	}
	d.publish(1, fmt.Sprintf(`"desktop": {"version": "2.4.3", "policy": "minimum", "files": {%q: %s}}, "config": {}`, platformKey(), app("2.4.3")))
	d.expect(d.run("apply"), exitOK)
	if !strings.Contains(d.read("Applications", desktopApp, "Contents", "Info.plist"), "2.4.3") {
		t.Fatalf("not installed:\n%s", d.out.String())
	}
	// The app updated itself in the meantime: a newer one is left alone.
	d.write(strings.Replace(plist, "VERSION", "2.9.0", 1), "Applications", desktopApp, "Contents", "Info.plist")
	d.expect(d.run("check"), exitOK)
	// An older one is replaced.
	d.publish(2, fmt.Sprintf(`"desktop": {"version": "3.0.0", "policy": "minimum", "files": {%q: %s}}, "config": {}`, platformKey(), app("3.0.0")))
	d.expect(d.run("check"), exitDeviates)
	d.expect(d.run("apply"), exitOK)
	if !strings.Contains(d.read("Applications", desktopApp, "Contents", "Info.plist"), "3.0.0") {
		t.Fatalf("not replaced:\n%s", d.out.String())
	}
	leftovers, _ := filepath.Glob(d.path("Applications", ".brain-setup-*"))
	if len(leftovers) != 0 {
		t.Errorf("left behind: %v", leftovers)
	}
}

// A device with nothing on it: the installation asks for what only this user has, checks it
// against the services, installs the programs and writes the configuration.
func TestInstallAsksForAccessDataAndSetsEverythingUp(t *testing.T) {
	d := newDevice(t)
	var seen []string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		if r.URL.Path == "/v1/me" && r.Header.Get("Authorization") != "Bearer richtig" {
			w.WriteHeader(401)
		}
	}))
	defer service.Close()
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}},
"config": {
  "plugins": [{"package": "git+https://example.org/pii.git#v1", "options": {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"}}],
  "credentials": [
    {"file": "piivault.url", "label": "Adresse des PII-Dienstes", "example": "https://pii.example"},
    {"file": "nutzer.key", "label": "Nutzerschlüssel", "secret": true}
  ]
},
"checks": [{"name": "PII-Dienst", "urlFile": "piivault.url", "path": "/v1/me", "keyFile": "nutzer.key"}]`, platformKey(), d.cli("2.4.3")))

	// A wrong address is asked for again; a refused key can be corrected.
	d.input = "vault.example\n" + service.URL + "/\nfalsch\nj\n\nrichtig\n"
	d.expect(d.run("install", "--source", d.source, "--no-github", "--no-desktop"), exitOK)
	out := d.out.String()
	for _, want := range []string{"http:// oder https://", "wird abgelehnt", "Adressen und Schlüssel funktionieren", "Schlüssel angenommen", "Fertig."} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "richtig") || strings.Contains(d.read(".brain-setup", "log.txt"), "richtig") {
		t.Error("the key was printed or logged")
	}
	if got := d.read(".config", "opencode", "piivault.url"); got != service.URL+"\n" {
		t.Errorf("piivault.url: %q", got)
	}
	if got := d.read(".config", "opencode", "nutzer.key"); got != "richtig\n" {
		t.Errorf("nutzer.key: %q", got)
	}
	if info, err := os.Stat(d.path(".config", "opencode", "nutzer.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("the key file is readable by others")
	}
	if !strings.Contains(d.read(".config", "opencode", "opencode.json"), "pii.git#v1") || !exists(d.path(".brain-setup", "brain-setup")) {
		t.Fatalf("not set up:\n%s", out)
	}
	if exists(d.path("Library", "LaunchAgents")) {
		t.Error("a schedule was set up")
	}

	// Up to date: an update asks nothing and changes nothing.
	os.Remove(d.path("fake", "calls"))
	d.input = "should not be read\n"
	d.expect(d.run("update"), exitOK)
	if strings.Contains(d.out.String(), "Zugangsdaten") || strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Errorf("update:\n%s", d.out.String())
	}

	// A new key: the service reads it after a restart; opencode.json stays as it is.
	config := d.read(".config", "opencode", "opencode.json")
	d.input = "\nrichtig2\nn\n"
	d.expect(d.run("credentials"), exitOK)
	if d.read(".config", "opencode", "nutzer.key") != "richtig2\n" || !strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Errorf("credentials:\n%s", d.out.String())
	}
	if d.read(".config", "opencode", "opencode.json") != config {
		t.Error("opencode.json changed")
	}
	// While a session runs, access data are not touched.
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	d.input = "\nanders\n"
	d.run("credentials")
	if d.read(".config", "opencode", "nutzer.key") != "richtig2\n" {
		t.Error("key changed while a session was running")
	}
}

// A missing value is asked for at an update, too.
func TestUpdateAsksOnlyForWhatIsMissing(t *testing.T) {
	d := newDevice(t)
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.4.3"), plugins("v1")))
	d.input = "geheim\n"
	d.expect(d.run("update"), exitOK)
	if d.read(".config", "opencode", "nutzer.key") != "geheim\n" || !exists(d.path(".config", "opencode", "opencode.json")) {
		t.Fatalf("update:\n%s", d.out.String())
	}
}

func TestMirrorAndUninstall(t *testing.T) {
	d := setUp(t)
	d.expect(d.run("install", "--source", d.source, "--no-github", "--channel", "stable", "--no-desktop"), exitOK)
	if !exists(d.path(".brain-setup", "brain-setup")) {
		t.Fatalf("install:\n%s", d.out.String())
	}
	d.expect(d.run("doctor"), exitOK)

	// A mirror is a complete source of its own.
	mirrorDir := filepath.Join(t.TempDir(), "mirror")
	d.expect(d.run("mirror", mirrorDir), exitOK)
	for _, name := range []string{"stable.json", "stable.json.sig", "files/opencode-2.4.3.zip"} {
		if !exists(filepath.Join(mirrorDir, name)) {
			t.Errorf("mirror lacks %s", name)
		}
	}
	d.expect(d.run("install", "--source", mirrorDir, "--no-github"), exitOK)
	d.expect(d.run("check"), exitOK)

	d.expect(d.run("uninstall"), exitOK)
	if exists(d.path(".brain-setup")) {
		t.Error("uninstall left something behind")
	}
	if !exists(d.path(".config", "opencode", "opencode.json")) || !exists(d.path(".config", "opencode", "nutzer.key")) {
		t.Error("uninstall removed configuration or access data")
	}
}

const testAdminKey = "test-admin-key"

var testAdmin string

func testAdminJSON() string {
	if testAdmin == "" {
		h, _ := makeAdminHash(testAdminKey, 1000)
		data, _ := json.Marshal(h)
		testAdmin = string(data)
	}
	return testAdmin
}

// Without the admin key nothing is changed; looking needs none.
func TestChangesNeedTheAdminKey(t *testing.T) {
	d := newDevice(t)
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.4.3"), plugins("v1")))
	t.Setenv(adminKeyEnv, "")
	d.expect(d.run("update"), exitProblem)
	if exists(d.path(".opencode")) || !strings.Contains(d.out.String(), "Admin-Schlüssel") {
		t.Fatalf("changed without the key:\n%s", d.out.String())
	}
	d.expect(d.run("install", "--source", d.source, "--no-github"), exitProblem)
	if exists(d.path(".brain-setup", "brain-setup")) {
		t.Fatal("installed without the key")
	}
	t.Setenv(adminKeyEnv, "wrong")
	d.expect(d.run("update"), exitProblem)
	// Typed at the terminal: three tries.
	t.Setenv(adminKeyEnv, "")
	d.input = "falsch\n" + testAdminKey + "\n"
	d.expect(d.run("update"), exitOK)
	if !exists(d.path(".opencode", "bin", "opencode")) || !strings.Contains(d.out.String(), "falscher Admin-Schlüssel") {
		t.Fatalf("with the key:\n%s", d.out.String())
	}
	d.expect(d.run("check"), exitOK)
	d.run("doctor") // looks only; the missing desktop app makes it report a problem
	d.expect(d.run("uninstall"), exitProblem)
}

func platformKey() string {
	e := &env{goos: runtime.GOOS, goarch: runtime.GOARCH}
	return e.platform()
}

// The service environment: a check reports it missing, a running session defers it, the next
// run sets it and restarts the service.
func TestServiceEnvironment(t *testing.T) {
	d := setUp(t)
	d.write("{}", "fake", "service")
	d.expect(d.run("check"), exitDeviates)
	if !strings.Contains(d.out.String(), "OPENCODE_DISABLE_CLAUDE_CODE=1") {
		t.Errorf("check: %s", d.out.String())
	}
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	d.expect(d.run("apply"), exitDeferred)
	if strings.Contains(d.read("fake", "calls"), "service set") {
		t.Fatal("set while a session is running")
	}
	os.Remove(d.path("fake", "active"))
	d.expect(d.run("apply"), exitOK)
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "service set env OPENCODE_DISABLE_CLAUDE_CODE 1") || !strings.Contains(calls, "service restart") {
		t.Errorf("calls: %s", calls)
	}
}
