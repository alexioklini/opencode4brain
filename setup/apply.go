package main

// One run: compare the device with the manifest and, unless it is only a check, bring it
// there. A run happens only when the user starts one; what would interrupt work is left
// undone while a session is running.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	exitOK       = 0
	exitProblem  = 1
	exitDeviates = 2 // check: the device is not at the wanted state
	exitDeferred = 3 // update: left undone because a session is running
	// The service replaced this program: it has to start anew before it goes on.
	exitRestart  = 75
	keepBackups  = 5
	busyNote     = " – es läuft gerade eine Sitzung; später erneut oder mit --force"
	backupMarker = ".vor-setup-"
)

type runner struct {
	e     *env
	m     *manifest
	st    *state
	set   *settings
	dry   bool
	force bool
	// The access data changed: the service has to read them again.
	restart bool

	done       []string // changed in this run
	deviations []string // check: what a run would change
	deferred   []string // left for a later run
	problems   []string
	selfFailed bool // this program could not be brought to the manifest's version

	busyKnown bool
	busy      bool
}

// selfUpdate replaces this program with the version of the manifest and starts it again
// with the same arguments. It returns true and the exit code if that happened; otherwise the
// step that is still due (a check) or that failed (a run: a problem, the run does not count as
// the manifest's state – beta 140: a checksum that did not match was retried every 17 s while the
// window showed »Stand 140«).
func selfUpdate(e *env, m *manifest, set *settings, args []string, dry bool) (bool, int, string) {
	if m.Setup == nil || version == "dev" {
		return false, 0, ""
	}
	if compareVersions(version, m.Setup.Version) == 0 && !dry {
		// macOS: our signature, which an update by a version before 0.25.3 replaced ad hoc.
		e.keepSignature(m, set)
	}
	if compareVersions(version, m.Setup.Version) >= 0 {
		return false, 0, ""
	}
	label := fmt.Sprintf("brain-setup: %s → %s", version, m.Setup.Version)
	if dry {
		return false, 0, label
	}
	if os.Getenv("BRAIN_SETUP_REEXEC") != "" {
		return false, 0, ""
	}
	a, ok := m.Setup.Files[e.programKey()]
	if !ok {
		e.say("%s: für %s steht nichts im Manifest", label, e.programKey())
		return false, 0, ""
	}
	file, err := e.fetch(a, set.Sources, filepath.Join(e.base, "downloads"))
	if err != nil {
		e.say("%s gescheitert: %v", label, err)
		return false, 0, label + " gescheitert: " + err.Error()
	}
	// The installed copy is the one the user starts; without one, the running file.
	self, target := e.selfPath(), e.cliProgram()
	if !exists(self) {
		if self, err = os.Executable(); err != nil {
			return false, 0, ""
		}
		target = self
	}
	data, err := programFrom(file, e.exe("brain-setup"))
	if err == nil {
		// A new program that does not even start must never replace the one that works: on 70
		// devices nothing could bring them back from afar.
		err = e.tryProgram(data, m.Setup.Version)
	}
	if err == nil {
		err = e.putProgram(data, target)
	}
	os.Remove(file)
	if err == nil && exists(e.selfPath()) {
		// The app's own file where it is a second one (Windows).
		err = e.updateAppProgram(m, set)
	}
	if err != nil {
		e.say("%s gescheitert: %v", label, err)
		return false, 0, label + " gescheitert: " + err.Error()
	}
	e.say("%s", label)
	if e.unattended {
		// The service starts anew with the new version and goes on from there.
		return true, exitRestart, ""
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(os.Environ(), "BRAIN_SETUP_REEXEC=1")
	if e.adminKey != "" {
		cmd.Env = append(cmd.Env, adminKeyEnv+"="+e.adminKey)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, e.out, e.out
	if e.gui {
		cmd.Stdin = nil
	}
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return true, exit.ExitCode(), ""
		}
		e.say("neue Version startet nicht: %v", err)
		return true, exitProblem, ""
	}
	return true, exitOK, ""
}

// isBusy says whether a session is running that a restart would interrupt. A deadline in
// the manifest or --force ends the waiting.
func (r *runner) isBusy() bool {
	if r.busyKnown {
		return r.busy
	}
	r.busyKnown = true
	if r.force || r.m.deadlinePassed(r.e.now()) || !exists(r.e.cliPath()) {
		return false
	}
	n, err := r.e.activeSessions()
	r.busy = err == nil && n > 0
	return r.busy
}

func orNone(v string) string {
	if v == "" {
		return "nicht installiert"
	}
	return v
}

func (r *runner) fetch(p *product) (string, error) {
	a, ok := p.Files[r.e.platform()]
	if !ok {
		return "", fmt.Errorf("für %s steht nichts im Manifest", r.e.platform())
	}
	return r.e.fetch(a, r.set.Sources, filepath.Join(r.e.base, "downloads"))
}

func (r *runner) run() int {
	e, m := r.e, r.m
	if !r.dry {
		e.removeLeftovers()
	}
	restart := r.restart
	// Plugins from their zips where the manifest gives them: folders in place of git addresses.
	e.localizePlugins(m)

	// ---- opencode CLI
	// The program before stays aside until the run is through: a run with errors puts it back.
	cliBackup, cliBefore, cliLabel := "", "", ""
	if m.Opencode != nil {
		installed := e.cliVersion()
		if m.Opencode.wants(installed, "exact") {
			label := fmt.Sprintf("opencode CLI: %s → %s", orNone(installed), m.Opencode.Version)
			switch {
			case r.dry:
				r.deviations = append(r.deviations, label)
			case installed != "" && r.isBusy():
				r.deferred = append(r.deferred, label+busyNote)
			default:
				if installed != "" {
					cliBackup = filepath.Join(e.base, "rollback", e.exe("opencode"))
					if err := copyFile(e.cliPath(), cliBackup); err != nil {
						e.say("Hinweis: keine Sicherung der CLI (%v) – sie kann nicht zurückgenommen werden", err)
						cliBackup = ""
					}
					cliBefore = installed
				}
				if err := r.updateCLI(installed); err != nil {
					r.problems = append(r.problems, label+" gescheitert: "+err.Error())
				} else {
					r.done = append(r.done, label)
					cliLabel = label
					restart = true
				}
			}
		}
	}

	// ---- desktop app
	if m.Desktop != nil && r.set.wantsDesktop() {
		installed, place := e.desktopVersion()
		if m.Desktop.wants(installed, "minimum") {
			label := fmt.Sprintf("Desktop-App: %s → %s", orNone(installed), m.Desktop.Version)
			switch {
			case r.dry:
				r.deviations = append(r.deviations, label)
			case e.desktopRunning(place) && !(r.force && e.unattended):
				r.deferred = append(r.deferred, label+" – die App ist geöffnet; bitte schließen und »brain-setup update« erneut starten")
			default:
				// An update that must not wait (forced, or announced to the users) ends the open app,
				// brings the new one and opens it again.
				reopen := false
				if e.desktopRunning(place) {
					if err := e.quitDesktop(place); err != nil {
						r.deferred = append(r.deferred, label+" – "+err.Error())
						break
					}
					reopen = true
				}
				if err := r.updateDesktop(place); err != nil {
					r.problems = append(r.problems, label+" gescheitert: "+err.Error())
				} else {
					r.done = append(r.done, label)
				}
				if reopen {
					if err := e.openDesktop(); err != nil {
						e.say("Hinweis: die Desktop-App ließ sich nicht wieder öffnen: %v", err)
					}
				}
			}
		}
	}

	// ---- plugins from their zips, before the configuration names their folders
	r.pluginFiles()
	// ---- configuration
	configChanged, backup, hadConfig, pending := r.config(&restart)
	// ---- Git Bash (Windows), the shell the service is pointed at
	r.git()
	// ---- Hex, the speech recognition of meeting transcripts
	r.hex()
	// ---- a Mac without Apple's developer tools: the stand-ins, before the service's PATH names them
	r.appleTools()
	r.serviceEnv(&restart)

	// ---- the service takes the new state
	targets := make([]string, 0, len(m.Config.Plugins))
	for _, entry := range m.Config.Plugins {
		targets = append(targets, pluginPackage(entry))
	}
	timeout := time.Duration(m.ReadyTimeout) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	cli := exists(e.cliPath())
	switch {
	case r.dry || !cli:
	case restart:
		e.say("starte den opencode-Dienst neu und warte, bis die Plugins geladen sind …")
		err := e.restartService()
		// Plugins can only be expected where the wanted configuration is in force.
		if err == nil && pending != nil {
			err = e.waitReady(targets, timeout)
		}
		if err != nil {
			reason := err.Error()
			if configChanged {
				// The state before is one that worked: back to it.
				if hadConfig {
					data, rerr := os.ReadFile(backup)
					if rerr == nil {
						rerr = writeAtomic(e.configFile(), data, 0o600)
					}
					if rerr != nil {
						reason += "; Zurücknehmen gescheitert: " + rerr.Error()
					}
				} else {
					os.Remove(e.configFile())
				}
				if rerr := e.restartService(); rerr != nil {
					reason += "; Neustart nach dem Zurücknehmen gescheitert: " + rerr.Error()
				}
				r.problems = append(r.problems, "die neue Konfiguration wurde zurückgenommen: "+reason)
				// What was written is no longer there: it must not read as done.
				kept := r.done[:0]
				for _, d := range r.done {
					if !strings.HasPrefix(d, filepath.Base(e.configFile())) {
						kept = append(kept, d)
					}
				}
				r.done = kept
				pending = nil
			} else {
				r.problems = append(r.problems, "nach dem Neustart: "+reason)
			}
		}
	case pending != nil && len(targets) > 0 && len(r.deferred) == 0:
		// Nothing was changed: the plugins should simply be there. Right after login they
		// are still being loaded, so this waits like after a restart.
		if _, err := e.pluginStates(); err != nil {
			e.say("Hinweis: der opencode-Dienst antwortet nicht (%v)", err)
		} else if err := e.waitReady(targets, timeout); err != nil {
			r.problems = append(r.problems, "Plugins sind nicht geladen: "+err.Error())
		}
	}
	if r.dry && cli && pending != nil && len(r.deviations) == 0 && len(targets) > 0 {
		if states, err := e.pluginStates(); err != nil {
			e.say("Hinweis: der opencode-Dienst antwortet nicht (%v)", err)
		} else {
			for _, t := range targets {
				if s := states[pluginTarget(t)]; s.Status != "active" {
					detail := "nicht geladen"
					if s.Error != "" {
						detail = "Fehler: " + s.Error
					}
					r.deviations = append(r.deviations, fmt.Sprintf("Plugin %s: %s", t, detail))
				}
			}
		}
	}

	// ---- a run with errors: the CLI before comes back as well (the configuration already is)
	if cliBackup != "" && len(r.problems) > 0 && !r.dry {
		reason := ""
		if err := r.restoreCLI(cliBackup, cliBefore); err != nil {
			reason = "; Zurücknehmen der CLI gescheitert: " + err.Error()
		} else if cli {
			if err := e.restartService(); err != nil {
				reason = "; Neustart nach dem Zurücknehmen gescheitert: " + err.Error()
			}
		}
		if reason == "" {
			r.problems = append(r.problems, "opencode CLI auf "+cliBefore+" zurückgenommen")
			kept := r.done[:0]
			for _, d := range r.done {
				if d != cliLabel {
					kept = append(kept, d)
				}
			}
			r.done = kept
		} else {
			r.problems = append(r.problems, strings.TrimPrefix(reason, "; "))
		}
	}
	if cliBackup != "" {
		os.Remove(cliBackup)
	}
	if !r.dry && len(r.problems) == 0 {
		e.prunePluginCache()
		e.prunePluginFolders(m)
	}

	// ---- remember
	if !r.dry {
		if pending != nil {
			r.st.Defaults, r.st.Plugins = pending.defaults, pending.plugins
		}
		if m.Serial > r.st.Serial && !r.selfFailed {
			r.st.Serial = m.Serial
		}
		if len(r.problems) == 0 && len(r.deferred) == 0 {
			// Through without errors: a failure before does not hold any longer.
			r.st.FailedSerial, r.st.FailedAt, r.st.FailedReason = 0, "", ""
		}
		r.st.LastRun = e.now().Format(time.RFC3339)
		r.st.LastResult = r.summary()
		if err := e.saveState(r.st); err != nil {
			r.problems = append(r.problems, "Zustand nicht gespeichert: "+err.Error())
		}
	}
	return r.report()
}

func (r *runner) updateCLI(installed string) error {
	e := r.e
	file, err := r.fetch(r.m.Opencode)
	if err != nil {
		return err
	}
	if err := e.installCLI(file); err != nil {
		return err
	}
	os.Remove(file)
	if got := e.cliVersion(); got != r.m.Opencode.Version {
		return fmt.Errorf("das installierte Programm meldet %q", got)
	}
	if installed == "" {
		if note := e.ensureOnPath(); note != "" {
			r.done = append(r.done, note)
		}
	}
	return nil
}

// restoreCLI puts the program from before the run back.
func (r *runner) restoreCLI(backup, before string) error {
	e := r.e
	fresh := fmt.Sprintf("%s.new-%d", e.cliPath(), os.Getpid())
	if err := copyFile(backup, fresh); err != nil {
		return err
	}
	if err := e.replaceFile(fresh, e.cliPath()); err != nil {
		os.Remove(fresh)
		return err
	}
	if got := e.cliVersion(); got != before {
		return fmt.Errorf("das zurückgelegte Programm meldet %q", got)
	}
	return nil
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o755)
}

func (r *runner) updateDesktop(place string) error {
	e := r.e
	file, err := r.fetch(r.m.Desktop)
	if err != nil {
		return err
	}
	if err := e.installDesktop(file, place); err != nil {
		return err
	}
	os.Remove(file)
	if got, _ := e.desktopVersion(); got != r.m.Desktop.Version {
		return fmt.Errorf("die installierte App meldet %q", got)
	}
	return nil
}

// config brings the files in opencode's configuration folder to the wanted state. It
// returns whether opencode.json was written, the copy of the state before, whether there
// was a file before, and what the state has to remember (nil while the wanted state is
// not in force).
func (r *runner) config(restart *bool) (changed bool, backup string, had bool, pending *mergeResult) {
	e, m := r.e, r.m
	dir := e.configDir()

	// Plain files that are the same on every device (addresses of the services).
	names := make([]string, 0, len(m.Config.Files))
	for name := range m.Config.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !plainFileName(name) {
			r.problems = append(r.problems, fmt.Sprintf("Manifest: Datei %q ist nicht erlaubt", name))
			continue
		}
		want := strings.TrimSpace(m.Config.Files[name])
		have, _ := os.ReadFile(filepath.Join(dir, name))
		if strings.TrimSpace(string(have)) == want {
			continue
		}
		label := "Datei " + name + " auf den Soll-Stand gesetzt"
		if r.dry {
			r.deviations = append(r.deviations, "Datei "+name+" weicht ab")
		} else if err := writeAtomic(filepath.Join(dir, name), []byte(want+"\n"), 0o600); err != nil {
			r.problems = append(r.problems, label+" gescheitert: "+err.Error())
		} else {
			r.done = append(r.done, label)
			// The specialised agents are read by the app, not by opencode.
			if name != agentsFile {
				*restart = true
			}
		}
	}

	// Files only this user has (keys): without them opencode cannot read the configuration.
	var missing []string
	for _, c := range m.Config.Credentials {
		if e.credentialValue(c) == "" {
			missing = append(missing, c.File)
		}
	}
	if len(missing) > 0 {
		r.problems = append(r.problems, fmt.Sprintf("Zugangsdaten fehlen (%s in %s) – »brain-setup credentials« fragt sie ab; opencode.json wird erst danach geschrieben", strings.Join(missing, ", "), dir))
		return
	}

	// The access files of central connectors: opencode does not start with a {file:…} missing.
	if !r.dry {
		if err := e.ensureConnectorAccess(m.Faehigkeiten); err != nil {
			r.problems = append(r.problems, "Zugangsdaten der Konnektoren: "+err.Error())
		}
	}

	file := e.configFile()
	data, err := os.ReadFile(file)
	had = err == nil
	if err != nil && !os.IsNotExist(err) {
		r.problems = append(r.problems, err.Error())
		return
	}
	text := string(data)
	res, err := mergeConfig(text, m, r.st)
	if err != nil {
		if _, isSyntax := err.(*syntaxError); isSyntax {
			r.problems = append(r.problems, fmt.Sprintf("%s ist kein gültiges JSON (%s) – opencode lädt damit keine Plugins, der PII-Schutz ist aus. Bitte von Hand richten; brain-setup ändert eine kaputte Datei nicht",
				filepath.Base(file), describeSyntaxError(text, err)))
		} else {
			r.problems = append(r.problems, filepath.Base(file)+": "+err.Error())
		}
		return
	}
	for _, note := range res.notes {
		e.say("Hinweis: %s", note)
	}
	if had && res.text == text {
		return false, "", had, res
	}
	what := filepath.Base(file)
	if !had {
		what += " (neu angelegt)"
	}
	if r.dry {
		for _, c := range res.changes {
			r.deviations = append(r.deviations, what+": "+c)
		}
		return
	}
	if had && r.isBusy() {
		for _, c := range res.changes {
			r.deferred = append(r.deferred, what+": "+c+busyNote)
		}
		return
	}
	if had {
		backup = fmt.Sprintf("%s%s%d-%s", file, backupMarker, m.Serial, e.now().Format("20060102-150405"))
		if err := os.WriteFile(backup, data, 0o600); err != nil {
			r.problems = append(r.problems, "Sicherung gescheitert: "+err.Error())
			return false, "", had, nil
		}
		r.pruneBackups(file)
	}
	// What is written must read back as the same valid JSON.
	if _, err := openDocument(res.text); err != nil {
		r.problems = append(r.problems, "interner Fehler: das Ergebnis wäre kein gültiges JSON")
		return false, backup, had, nil
	}
	if err := writeAtomic(file, []byte(res.text), 0o600); err != nil {
		r.problems = append(r.problems, what+" nicht geschrieben: "+err.Error())
		return false, backup, had, nil
	}
	for _, c := range res.changes {
		r.done = append(r.done, what+": "+c)
	}
	*restart = true
	return true, backup, had, res
}

// pruneBackups keeps the newest copies this program made; the user's own are not touched.
func (r *runner) pruneBackups(file string) {
	matches, _ := filepath.Glob(file + backupMarker + "*")
	type copyOf struct {
		path string
		at   time.Time
	}
	var copies []copyOf
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil {
			copies = append(copies, copyOf{m, info.ModTime()})
		}
	}
	sort.Slice(copies, func(i, j int) bool { return copies[i].at.After(copies[j].at) })
	for i, c := range copies {
		if i >= keepBackups {
			os.Remove(c.path)
		}
	}
}

func (r *runner) summary() string {
	switch {
	case len(r.problems) > 0:
		return "Fehler: " + strings.Join(r.problems, "; ")
	case len(r.deferred) > 0:
		return "offen: " + strings.Join(r.deferred, "; ")
	case len(r.done) > 0:
		return "aktualisiert: " + strings.Join(r.done, "; ")
	}
	return "auf dem Soll-Stand"
}

func (r *runner) report() int {
	e := r.e
	for _, d := range r.done {
		e.say("✓ %s", d)
	}
	for _, d := range r.deviations {
		e.say("• %s", d)
	}
	for _, d := range r.deferred {
		e.say("… %s", d)
	}
	for _, p := range r.problems {
		e.say("✗ %s", p)
	}
	switch {
	case len(r.problems) > 0:
		return exitProblem
	case len(r.deviations) > 0:
		e.say("Das Gerät weicht vom Soll-Stand %d (%s) ab; »brain-setup update« stellt ihn her.", r.m.Serial, r.m.Channel)
		return exitDeviates
	case len(r.deferred) > 0:
		e.say("Nicht alles wurde eingespielt; »brain-setup update« erneut starten, wenn nichts mehr im Weg ist.")
		return exitDeferred
	}
	e.say("Auf dem Soll-Stand %d (%s).", r.m.Serial, r.m.Channel)
	return exitOK
}

// withoutReexec: an environment for a process that must update itself (the update service).
func withoutReexec(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "BRAIN_SETUP_REEXEC=") {
			out = append(out, kv)
		}
	}
	return out
}

// serviceEnv sets what is missing of serviceEnvironmentFor (gitbash.go) with `opencode service
// set env` and has the service restarted; like the configuration it waits while a session runs.
// Terminal, desktop and the app's chat all talk to the service.
func (r *runner) serviceEnv(restart *bool) {
	e := r.e
	if !exists(e.cliPath()) {
		return
	}
	out, err := e.run(30*time.Second, e.cliPath(), "service", "get")
	var current struct {
		Env map[string]string `json:"env"`
	}
	if err != nil || json.Unmarshal([]byte(strings.TrimSpace(out)), &current) != nil {
		e.say("Hinweis: Einstellungen des opencode-Dienstes nicht lesbar (%v)", err)
		return
	}
	wanted := e.appleServicePath()
	applePath := wanted
	if applePath != "" && !r.dry && len(e.appleStandInsMissing()) > 0 {
		applePath = "" // the folder could not be written (a problem already): no PATH into nothing
	}
	for _, kv := range serviceEnvironmentFor(e.goos, e.gitBash(), applePath) {
		if current.Env[kv[0]] == kv[1] {
			continue
		}
		label := "opencode-Dienst: " + kv[0] + "=" + kv[1]
		switch {
		case r.dry:
			r.deviations = append(r.deviations, label)
		case r.isBusy():
			r.deferred = append(r.deferred, label+busyNote)
		default:
			if _, err := e.run(30*time.Second, e.cliPath(), "service", "set", "env", kv[0], kv[1]); err != nil {
				r.problems = append(r.problems, label+": "+err.Error())
				continue
			}
			r.done = append(r.done, label)
			*restart = true
		}
	}
	// The developer tools came: brain-setup's PATH goes, the service has its own one again.
	if old := current.Env["PATH"]; wanted == "" && e.ownServicePath(old) {
		label := "opencode-Dienst: PATH ohne Stellvertreter (Apples Entwicklerwerkzeuge sind da)"
		switch {
		case r.dry:
			r.deviations = append(r.deviations, label)
		case r.isBusy():
			r.deferred = append(r.deferred, label+busyNote)
		default:
			if _, err := e.run(30*time.Second, e.cliPath(), "service", "unset", "env", "PATH"); err != nil {
				r.problems = append(r.problems, label+": "+err.Error())
				return
			}
			r.done = append(r.done, label)
			*restart = true
		}
	}
}
