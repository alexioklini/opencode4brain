// brain-setup keeps a device at the state a signed manifest describes: opencode CLI and
// desktop app in the wanted version, the plugins, and an opencode.json in which the managed
// parts are current while everything the user set up stays.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Set by the build (-ldflags "-X main.version=…").
var version = "dev"

const usage = `brain-setup – hält opencode auf dem Soll-Stand

  brain-setup check                 zeigt, was vom Soll-Stand abweicht (ändert nichts)
  brain-setup apply [--force]       stellt den Soll-Stand her; --force wartet nicht auf laufende Sitzungen
  brain-setup doctor                prüft Installation, Konfiguration, Dienste und Zeitplan
  brain-setup install [--source <Adresse oder Ordner>]… [--channel stable|beta] [--no-desktop]
                                    richtet brain-setup auf diesem Gerät ein (Programm, Zeitplan, erster Lauf)
  brain-setup uninstall             entfernt Zeitplan und brain-setup; opencode und die Konfiguration bleiben
  brain-setup mirror <Ordner> [--channel <Kanal>] [--platform <Plattform>]…
                                    legt Manifest und Dateien für einen lokalen Update-Server ab
  brain-setup version

Rückgabe: 0 in Ordnung, 1 Fehler, 2 Abweichung (check), 3 ein Update wartet (apply)
`

func main() { os.Exit(realMain(os.Args[1:])) }

func realMain(args []string) int {
	e, err := newEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitProblem
	}
	return dispatch(e, args)
}

// options are the flags after the command; values of a repeated flag are collected.
type options struct {
	flags  map[string][]string
	values []string
}

func parseOptions(args []string, withValue ...string) (*options, error) {
	o := &options{flags: map[string][]string{}}
	takes := map[string]bool{}
	for _, name := range withValue {
		takes[name] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			o.values = append(o.values, a)
			continue
		}
		name, value, hasValue := strings.Cut(a[2:], "=")
		if takes[name] {
			if !hasValue {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("--%s braucht einen Wert", name)
				}
				i++
				value = args[i]
			}
			o.flags[name] = append(o.flags[name], value)
			continue
		}
		o.flags[name] = append(o.flags[name], "")
	}
	return o, nil
}

func (o *options) has(name string) bool { _, ok := o.flags[name]; return ok }
func (o *options) last(name string) string {
	if v := o.flags[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

func dispatch(e *env, args []string) int {
	command := "help"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	o, err := parseOptions(args, "source", "channel", "platform", "key")
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	switch command {
	case "version", "--version", "-v":
		fmt.Fprintln(e.out, "brain-setup "+version)
		return exitOK
	case "check":
		return runManaged(e, o, append([]string{command}, args...), true, false)
	case "apply":
		return runManaged(e, o, append([]string{command}, args...), false, false)
	case "doctor":
		return runManaged(e, o, append([]string{command}, args...), true, true)
	case "install":
		return install(e, o)
	case "uninstall":
		return uninstall(e)
	case "mirror":
		return mirror(e, o)
	case "keygen":
		return keygen(e, o)
	case "sign":
		return sign(e, o)
	case "help", "--help", "-h":
		fmt.Fprint(e.out, usage)
		return exitOK
	}
	fmt.Fprintf(e.out, "unbekannter Befehl %q\n\n%s", command, usage)
	return exitProblem
}

// runManaged is check, apply and doctor: load the manifest, then compare or change.
func runManaged(e *env, o *options, args []string, dry, doctor bool) int {
	set := e.loadSettings()
	st := e.loadState()
	if !dry {
		defer e.openLog()()
	}
	m, problems, err := loadManifest(set.Sources, set.Channel, st.Serial)
	for _, p := range problems {
		e.say("Hinweis: %s", p)
	}
	if err != nil {
		e.say("✗ %v – ohne Manifest wird nichts geändert", err)
		if doctor {
			diagnose(e, nil, set, st)
		}
		return exitProblem
	}
	if m.Schema != manifestSchema {
		// A newer program may understand it: only the update of this program is tried.
		if updated, code, _ := selfUpdate(e, m, set, args, dry); updated {
			return code
		}
		e.say("✗ das Manifest hat das Format %d, diese Version von brain-setup versteht nur %d", m.Schema, manifestSchema)
		return exitProblem
	}
	updated, code, pendingSelf := selfUpdate(e, m, set, args, dry)
	if updated {
		return code
	}
	e.loadUserPath()
	r := &runner{e: e, m: m, st: st, set: set, dry: dry, force: o.has("force"), notify: o.has("notify")}
	if pendingSelf != "" {
		r.deviations = append(r.deviations, pendingSelf)
	}
	if !dry {
		unlock, err := e.lock()
		if err != nil {
			e.say("%v", err)
			return exitDeferred
		}
		defer unlock()
	}
	code = r.run()
	if doctor {
		if diagnose(e, m, set, st) && code == exitOK {
			code = exitProblem
		}
	}
	return code
}

// diagnose prints what a look at the device shows beyond the comparison with the manifest.
// It returns true if something is wrong.
func diagnose(e *env, m *manifest, set *settings, st *state) bool {
	bad := false
	line := func(ok bool, format string, args ...any) {
		mark := "✓"
		if !ok {
			mark, bad = "✗", true
		}
		e.say("%s %s", mark, fmt.Sprintf(format, args...))
	}
	e.say("")
	e.say("brain-setup %s, Kanal %s, Quellen: %s", version, set.Channel, strings.Join(set.Sources, ", "))
	if st.LastRun != "" {
		e.say("letzter Lauf %s: %s", st.LastRun, st.LastResult)
	}
	if exists(e.selfPath()) {
		line(true, "Programm in %s", e.selfPath())
	} else {
		line(false, "brain-setup ist auf diesem Gerät nicht eingerichtet (»brain-setup install«)")
	}
	if e.scheduled() {
		line(true, "regelmäßiger Lauf ist eingerichtet")
	} else {
		line(false, "kein regelmäßiger Lauf eingerichtet")
	}

	cli := e.cliVersion()
	line(cli != "", "opencode CLI %s (%s)", orNone(cli), e.cliPath())
	if found, err := exec.LookPath("opencode"); err == nil {
		resolved, _ := filepath.EvalSymlinks(found)
		managed, _ := filepath.EvalSymlinks(e.cliPath())
		if resolved != managed {
			line(false, "im Suchpfad steht ein anderes opencode zuerst: %s", found)
		}
	}
	if desktop, place := e.desktopVersion(); desktop != "" {
		e.say("✓ Desktop-App %s %s", desktop, place)
	} else if set.wantsDesktop() {
		line(false, "Desktop-App ist nicht installiert")
	}

	file := e.configFile()
	if data, err := os.ReadFile(file); err != nil {
		line(false, "%s fehlt", file)
	} else if _, err := openDocument(string(data)); err != nil {
		line(false, "%s: %s", file, describeSyntaxError(string(data), err))
	} else {
		line(true, "%s ist gültiges JSON", file)
	}
	if m == nil {
		return bad
	}
	for _, name := range m.Config.RequiredFiles {
		if data, err := os.ReadFile(filepath.Join(e.configDir(), name)); err == nil && strings.TrimSpace(string(data)) != "" {
			line(true, "Datei %s vorhanden", name)
		} else {
			line(false, "Datei %s fehlt in %s", name, e.configDir())
		}
	}
	if cli != "" {
		if n, err := e.activeSessions(); err != nil {
			line(false, "opencode-Dienst antwortet nicht: %v", err)
		} else {
			e.say("✓ opencode-Dienst läuft, %d laufende Sitzung(en)", n)
		}
	}
	client := &http.Client{Timeout: 5 * time.Second}
	for _, c := range m.Checks {
		data, err := os.ReadFile(filepath.Join(e.configDir(), c.URLFile))
		if err != nil {
			line(false, "%s: %s fehlt", c.Name, c.URLFile)
			continue
		}
		address := strings.TrimRight(strings.TrimSpace(string(data)), "/") + c.Path
		res, err := client.Get(address)
		if err != nil {
			line(false, "%s nicht erreichbar (%s)", c.Name, address)
			continue
		}
		res.Body.Close()
		if res.StatusCode < 500 {
			line(true, "%s erreichbar (%s)", c.Name, address)
		} else {
			line(false, "%s meldet einen Fehler (%s, HTTP %d)", c.Name, address, res.StatusCode)
		}
	}
	return bad
}

func install(e *env, o *options) int {
	set := e.loadSettings()
	if sources := o.flags["source"]; len(sources) > 0 {
		// The given sources first, GitHub as the last resort unless it was named itself.
		set.Sources = nil
		github := false
		for _, s := range sources {
			if s == "github" {
				s = defaultSource
			}
			github = github || s == defaultSource
			set.Sources = append(set.Sources, s)
		}
		if !github && !o.has("no-github") {
			set.Sources = append(set.Sources, defaultSource)
		}
	}
	if c := o.last("channel"); c != "" {
		set.Channel = c
	}
	if o.has("no-desktop") {
		no := false
		set.Desktop = &no
	} else if o.has("desktop") {
		set.Desktop = nil
	}
	if err := e.copySelf(); err != nil {
		e.say("✗ Programm nicht abgelegt: %v", err)
		return exitProblem
	}
	if err := e.saveSettings(set); err != nil {
		e.say("✗ Einstellungen nicht gespeichert: %v", err)
		return exitProblem
	}
	e.say("brain-setup %s liegt in %s (Kanal %s)", version, e.selfPath(), set.Channel)
	args := []string{"apply"}
	if o.has("force") {
		args = append(args, "--force")
	}
	code := dispatch(e, args)
	// The schedule comes last: its first run would otherwise meet this one.
	if err := e.schedule(); err != nil {
		e.say("✗ Zeitplan nicht eingerichtet: %v", err)
		return exitProblem
	}
	e.say("✓ regelmäßiger Lauf eingerichtet (alle %d Stunden)", intervalHours)
	return code
}

func uninstall(e *env) int {
	if err := e.unschedule(); err != nil {
		e.say("Hinweis: Zeitplan: %v", err)
	}
	// On Windows the running program cannot delete itself; it steps aside and the folder
	// goes at the next sign of life or by hand.
	if err := os.RemoveAll(e.base); err != nil {
		e.say("Hinweis: %s ließ sich nicht ganz entfernen: %v", e.base, err)
	}
	fmt.Fprintln(e.out, "brain-setup ist entfernt; opencode und seine Konfiguration sind unverändert.")
	return exitOK
}

// mirror fills a folder that a local update server (or a share) can hand out: the signed
// manifest as it is and every file it names.
func mirror(e *env, o *options) int {
	if len(o.values) != 1 {
		fmt.Fprint(e.out, usage)
		return exitProblem
	}
	dir := o.values[0]
	set := e.loadSettings()
	channel := set.Channel
	if c := o.last("channel"); c != "" {
		channel = c
	}
	m, problems, err := loadManifest(set.Sources, channel, 0)
	for _, p := range problems {
		e.say("Hinweis: %s", p)
	}
	if err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	only := map[string]bool{}
	for _, p := range o.flags["platform"] {
		only[p] = true
	}
	bad := false
	for _, p := range m.products() {
		for platform, a := range p.Files {
			if len(only) > 0 && !only[platform] {
				continue
			}
			if _, err := fetchArtifact(a, set.Sources, filepath.Join(dir, "files"), func(s string) { e.say("%s", s) }); err != nil {
				e.say("✗ %v", err)
				bad = true
			}
		}
	}
	if err := writeAtomic(filepath.Join(dir, channel+".json"), m.raw, 0o644); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if err := writeAtomic(filepath.Join(dir, channel+".json.sig"), m.sig, 0o644); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if bad {
		return exitProblem
	}
	e.say("✓ Stand %d des Kanals %s liegt in %s", m.Serial, channel, dir)
	return exitOK
}

// ---- for the release: keys and signatures --------------------------------------------------

func keygen(e *env, o *options) int {
	if len(o.values) != 1 {
		fmt.Fprintln(e.out, "brain-setup keygen <Datei für den geheimen Schlüssel>")
		return exitProblem
	}
	if exists(o.values[0]) {
		fmt.Fprintln(e.out, "die Datei gibt es schon; ein vorhandener Schlüssel wird nicht überschrieben")
		return exitProblem
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	if err := os.MkdirAll(filepath.Dir(o.values[0]), 0o700); err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	if err := os.WriteFile(o.values[0], []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	fmt.Fprintln(e.out, base64.StdEncoding.EncodeToString(pub))
	return exitOK
}

func loadSigningKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("die Schlüsseldatei ist unlesbar")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// sign writes <manifest>.sig and refuses a key the program would not trust.
func sign(e *env, o *options) int {
	if len(o.values) != 1 || o.last("key") == "" {
		fmt.Fprintln(e.out, "brain-setup sign <Manifest> --key <Datei mit dem geheimen Schlüssel>")
		return exitProblem
	}
	key, err := loadSigningKey(o.last("key"))
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	data, err := os.ReadFile(o.values[0])
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, data)) + "\n")
	channel := strings.TrimSuffix(filepath.Base(o.values[0]), ".json")
	if _, err := parseManifest(data, sig, channel); err != nil {
		fmt.Fprintf(e.out, "nicht signiert: %v\n", err)
		return exitProblem
	}
	if err := os.WriteFile(o.values[0]+".sig", sig, 0o644); err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	fmt.Fprintln(e.out, "signiert:", o.values[0]+".sig")
	return exitOK
}
