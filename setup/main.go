// brain-setup sets a device up and, when asked to, brings it to the state a signed manifest
// describes: the opencode CLI in the wanted version, Brain Agent, the plugins, and an
// opencode.json in which the managed parts are current while everything the user set up
// stays. Addresses and keys are asked for and stay on the device. It runs only when called.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Set by the build (-ldflags "-X main.version=…"); guiBuild marks the Windows program
// without a console window.
var (
	version  = "dev"
	guiBuild = ""
)

const usage = `brain-setup – richtet opencode ein und bringt es auf den aktuellen Stand

  brain-setup install [--source <Adresse oder Ordner>]… [--channel stable|beta]
                                    komplette Einrichtung: fragt Adressen und Schlüssel ab, lädt und
                                    installiert opencode CLI und Brain Agent, legt opencode.json an
  brain-setup update [--force]      bringt alles auf den aktuellen Stand; --force auch während einer Sitzung
  brain-setup status                Zustand des Update-Dienstes: neuer Stand, ausstehend, eingespielt, gescheitert
  brain-setup channel stable|beta   den Kanal wechseln und seinen Stand einspielen
  brain-setup autoupdate on|off     neue Stände selbst einspielen (Vorgabe) oder nur melden
  brain-setup check                 zeigt, was vom aktuellen Stand abweicht (ändert nichts)
  brain-setup doctor                prüft Installation, Konfiguration, Zugangsdaten und Dienste (ändert nichts)
  brain-setup credentials           fragt Adressen und Schlüssel neu ab
  brain-setup remove-other          entfernt ein anderes opencode, das im Suchpfad vor dem eigenen steht
                                    (eine Installation mit npm, z. B. @opencode/cli oder opencode-ai)
  brain-setup uninstall             entfernt brain-setup; opencode, Konfiguration und Zugangsdaten bleiben
  brain-setup mirror <Ordner> [--channel <Kanal>] [--platform <Plattform>]…
                                    legt Manifest und Dateien für einen lokalen Update-Server ab
  brain-setup version

Der Update-Dienst (»brain-setup agent«, nach der Einrichtung bei jeder Anmeldung) prüft alle
10 Minuten und spielt einen neuen Stand ein, sobald 5 Minuten lang kein Chat lief.
Rückgabe: 0 in Ordnung, 1 Fehler, 2 Abweichung (check), 3 nicht alles eingespielt (update)
`

func main() { os.Exit(realMain(os.Args[1:])) }

func executablePath() string {
	p, _ := os.Executable()
	return p
}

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
		// An option not listed above keeps a value written with »=« (it is never lost); without
		// one it is a switch.
		o.flags[name] = append(o.flags[name], value)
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
	// Started from Finder (an old macOS adds -psn_…) or as the Windows app: the app.
	if len(args) > 0 && strings.HasPrefix(args[0], "-psn_") {
		args = args[1:]
	}
	if len(args) == 0 && (guiBuild != "" || (e.goos == "darwin" && !e.interactive && strings.Contains(executablePath(), ".app/Contents/MacOS/"))) {
		command = "app"
	}
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	o, err := parseOptions(args, "source", "channel", "platform", "key", "version", "trigger", "note", "values", "token", "url", "listen", "to", "data", "execution", "zusammenfassen", "modell")
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	switch command {
	case "version", "--version", "-v":
		fmt.Fprintln(e.out, "brain-setup "+version)
		return exitOK
	case "check":
		return runManaged(e, o, append([]string{command}, args...), true, false, nil)
	case "update", "apply":
		return runManaged(e, o, append([]string{command}, args...), false, false, credentialStep(true))
	case "doctor":
		return runManaged(e, o, append([]string{command}, args...), true, true, nil)
	case "credentials":
		return runManaged(e, o, append([]string{command}, args...), false, false, credentialStep(false))
	case "install":
		return install(e, o, append([]string{command}, args...))
	case "uninstall":
		return uninstall(e)
	case "remove-other":
		return removeForeign(e)
	case "mirror":
		return mirror(e, o)
	case "app":
		return runApp(e, o)
	case "agent":
		return runAgent(e, o)
	case "status":
		return agentStatusCommand(e)
	case "agents":
		return agentsCommand(e, o)
	case "wissen":
		return wissenCommand(e, o)
	case "runner":
		return runnerCommandLine(e, o)
	case "autoupdate":
		return autoUpdateCommand(e, o)
	case "channel":
		if len(o.values) != 1 {
			fmt.Fprint(e.out, usage)
			return exitProblem
		}
		return switchChannel(e, o.values[0])
	case "apple-zugriff":
		// A script of brain-mail in an instance LaunchServices started (macOS, apple_zugriff.go).
		return appleZugriffCommand(e, o)
	case "window":
		// the address comes on standard input (app.go show), never as an argument
		address := readWindowAddress(os.Stdin)
		if address == "" || len(o.values) != 0 {
			return exitProblem
		}
		return runWindow(e, address)
	case "makebundle":
		// For the release: an app bundle around a built program (macOS).
		if len(o.values) != 2 {
			return exitProblem
		}
		if err := makeBundle(o.values[0], o.values[1], o.last("version")); err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		return exitOK
	case "winicon":
		return winIconCommand(e, o)
	case "adminkey":
		return adminKeyCommand(e, o)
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

// credentialStep asks for the access data before a run: all of them, or only those missing.
// While a session is running nothing is asked, because new access data restart the service.
func credentialStep(onlyMissing bool) func(*runner) {
	return func(r *runner) {
		missing := false
		for _, c := range r.m.Config.Credentials {
			missing = missing || r.e.credentialValue(c) == ""
		}
		if onlyMissing && !missing {
			return
		}
		if !r.e.interactive {
			if !onlyMissing && !r.e.gui {
				r.e.say("Hinweis: keine Eingabe möglich (kein Terminal) – Zugangsdaten werden nicht abgefragt")
			}
			return
		}
		if !missing && r.isBusy() {
			r.e.say("Hinweis: es läuft gerade eine Sitzung – Zugangsdaten werden jetzt nicht abgefragt (später erneut oder mit --force)")
			return
		}
		r.restart = r.e.enterCredentials(r.m, onlyMissing)
	}
}

// runManaged is check, update, doctor and the run of an installation: load the manifest,
// then compare or change. before runs once the manifest is known and nothing is changed yet.
func runManaged(e *env, o *options, args []string, dry, doctor bool, before func(*runner)) int {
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
	if !dry {
		// The service needs no key: it only brings in what the signed manifest says.
		if !e.unattended {
			if err := requireAdmin(e, adminFor(m, st)); err != nil {
				e.say("✗ %v", err)
				return exitProblem
			}
		}
		if m.Admin != nil {
			st.Admin = m.Admin
		}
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
	r := &runner{e: e, m: m, st: st, set: set, dry: dry, force: o.has("force")}
	if pendingSelf != "" && dry {
		r.deviations = append(r.deviations, pendingSelf)
	} else if pendingSelf != "" {
		r.problems = append(r.problems, pendingSelf)
		r.selfFailed = true
	}
	if !dry {
		unlock, err := e.lock()
		if err != nil {
			e.say("%v", err)
			return exitDeferred
		}
		defer unlock()
	}
	if before != nil {
		before(r)
	}
	code = r.run()
	if doctor {
		if diagnose(e, m, set, st) && code == exitOK {
			code = exitProblem
		}
	}
	if dry {
		agentLine(e, m)
	}
	// A device that was set up by hand (or with a version before the service) gets the
	// update service with its next change – also in the run a previous version starts after
	// it replaced itself (that version knows no service).
	if !dry && !e.unattended && exists(e.cliPath()) {
		// A device set up through the fix wizard of an app started from its download folder
		// (opencode and the configuration were already there) had no program of its own in
		// ~/.brain-setup, and without it no update service: put it there now.
		if !exists(e.ownProgram()) && os.Getenv("BRAIN_SETUP_NO_AGENT") == "" {
			if err := e.copySelf(); err != nil {
				e.say("Hinweis: Programm nicht abgelegt: %v", err)
			} else if err := e.ensureCompanion(m, set); err != nil {
				e.say("Hinweis: Programm nicht abgelegt: %v", err)
			}
		}
		if err := e.ensureAgent(); err != nil {
			e.say("Hinweis: Update-Dienst nicht eingerichtet: %v", err)
		}
	}
	// The router learns the state after a change or a doctor at the terminal; the app
	// and the service report by themselves.
	if (!dry || doctor) && !e.gui && os.Getenv("BRAIN_SETUP_REEXEC") == "" {
		reportQuietly(e)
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
	// The program works from anywhere; its place only matters for finding it again.
	if exists(e.selfPath()) {
		line(true, "Programm in %s", e.selfPath())
	} else {
		e.say("• brain-setup liegt nicht in %s (»brain-setup install« legt es dort ab)", e.base)
	}

	cli := e.cliVersion()
	line(cli != "", "opencode CLI %s (%s)", orNone(cli), e.cliPath())
	if f := e.foreignCLI(); f != nil {
		line(false, "%s", f.describe())
		if f.Manager == "npm" {
			e.say("  entfernen: %s remove-other (oder in der App „Beheben“)", e.selfPath())
		}
	}
	if desktop, place := e.desktopVersion(); desktop != "" && compareVersions(desktop, desktopNotOurs) < 0 && (set.Desktop == nil || *set.Desktop) {
		e.say("• Desktop-App %s %s – das nächste Update entfernt sie (die Chats bleiben)", desktop, place)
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
	for _, c := range m.Config.Credentials {
		if e.credentialValue(c) != "" {
			line(true, "%s vorhanden (%s)", c.Label, c.File)
		} else {
			line(false, "%s fehlt (%s in %s) – »brain-setup credentials«", c.Label, c.File, e.configDir())
		}
	}
	if cli != "" {
		if n, err := e.activeSessions(); err != nil {
			line(false, "opencode-Dienst antwortet nicht: %v", err)
		} else {
			e.say("✓ opencode-Dienst läuft, %d laufende Sitzung(en)", n)
		}
	}
	for _, r := range e.checkServices(m) {
		line(r.ok, "%s", r.text)
	}
	return bad
}

// install sets a device up from nothing: this program to its place, the access data asked
// for, the programs loaded and installed, opencode.json written, and a look at the result.
func install(e *env, o *options, args []string) int {
	set := e.loadSettings()
	st := e.loadState()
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
	if c := o.last("channel"); c != "" && c != set.Channel {
		st.toChannel(set.Channel, c) // each channel counts its states itself (kanal.go)
		set.Channel = c
	}
	// --no-desktop (scripts of before 0.36.0): nothing to install any more, the choice is kept –
	// an app on such a device was never brain-setup's (desktop_alt.go)
	if o.has("no-desktop") {
		no := false
		set.Desktop = &no
	}
	// The key is asked before anything is put on the device.
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		e.say("✗ %v – ohne Manifest wird nichts eingerichtet", err)
		return exitProblem
	}
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if err := e.copySelf(); err != nil {
		e.say("✗ Programm nicht abgelegt: %v", err)
		return exitProblem
	}
	if err := e.ensureCompanion(m, set); err != nil {
		e.say("✗ Programm nicht abgelegt: %v", err)
		return exitProblem
	}
	if err := e.saveSettings(set); err != nil {
		e.say("✗ Einstellungen nicht gespeichert: %v", err)
		return exitProblem
	}
	e.saveState(st)
	e.say("brain-setup %s liegt in %s (Kanal %s)", version, e.selfPath(), set.Channel)
	code := runManaged(e, o, args, false, true, credentialStep(false))
	e.say("")
	if code == exitOK {
		e.say("Fertig. Brain Agent startet über sein Symbol; opencode im Terminal mit »opencode« (neues Fenster).")
	}
	e.say("Später auf den aktuellen Stand bringen: %s update", e.selfPath())
	return code
}

func uninstall(e *env) int {
	set, st := e.loadSettings(), e.loadState()
	m, _, _ := loadManifest(set.Sources, set.Channel, st.Serial)
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	e.removeApp()
	e.removeAgent()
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
			// "windows-x64" also takes its "windows-x64-cli" and "windows-x64-app".
			base := strings.TrimSuffix(strings.TrimSuffix(platform, "-cli"), "-app")
			if len(only) > 0 && !only[platform] && !only[base] {
				continue
			}
			if _, err := e.fetch(a, set.Sources, filepath.Join(dir, "files")); err != nil {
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
