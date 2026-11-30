package main

// One run: compare the device with the manifest and, unless it is only a check, bring it
// there. Everything that would interrupt work waits while a session is running.

import (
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
	exitDeferred = 3 // apply: something waits for a quiet moment
	retryAfter   = 6 * time.Hour
	keepBackups  = 5
	backupMarker = ".vor-setup-"
)

type runner struct {
	e      *env
	m      *manifest
	st     *state
	set    *settings
	dry    bool
	force  bool
	notify bool

	done       []string // changed in this run
	deviations []string // check: what a run would change
	deferred   []string // waits for a later run
	problems   []string

	busyKnown bool
	busy      bool
}

// selfUpdate replaces this program with the version of the manifest and starts it again
// with the same arguments. It returns true and the exit code if that happened.
func selfUpdate(e *env, m *manifest, set *settings, args []string, dry bool) (bool, int, string) {
	if m.Setup == nil || version == "dev" || compareVersions(version, m.Setup.Version) >= 0 {
		return false, 0, ""
	}
	label := fmt.Sprintf("brain-setup: %s → %s", version, m.Setup.Version)
	if dry {
		return false, 0, label
	}
	if os.Getenv("BRAIN_SETUP_REEXEC") != "" {
		return false, 0, ""
	}
	a, ok := m.Setup.Files[e.platform()]
	if !ok {
		e.say("%s: für %s steht nichts im Manifest", label, e.platform())
		return false, 0, ""
	}
	file, err := fetchArtifact(a, set.Sources, filepath.Join(e.base, "downloads"), func(s string) { e.say("%s", s) })
	if err != nil {
		e.say("%s gescheitert: %v", label, err)
		return false, 0, ""
	}
	// The installed copy is the one the schedule starts; without one, the running file.
	self := e.selfPath()
	if !exists(self) {
		if self, err = os.Executable(); err != nil {
			return false, 0, ""
		}
	}
	data, err := os.ReadFile(file)
	if err == nil {
		err = e.putProgram(data, self)
	}
	os.Remove(file)
	if err != nil {
		e.say("%s gescheitert: %v", label, err)
		return false, 0, ""
	}
	e.say("%s", label)
	cmd := exec.Command(self, args...)
	cmd.Env = append(os.Environ(), "BRAIN_SETUP_REEXEC=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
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
	return fetchArtifact(a, r.set.Sources, filepath.Join(r.e.base, "downloads"), func(s string) { r.e.say("%s", s) })
}

func (r *runner) run() int {
	e, m := r.e, r.m
	if !r.dry {
		e.removeLeftovers()
	}
	// After a failed attempt the same manifest is not tried again at every run.
	backoff := ""
	if f := r.st.Failed; f != nil && f.Serial == m.Serial && !r.force && e.now().Sub(f.At) < retryAfter {
		backoff = fmt.Sprintf("der letzte Versuch ist gescheitert (%s), nächster ab %s oder mit --force",
			f.Reason, f.At.Add(retryAfter).Format("15:04"))
	}
	restart := false

	// ---- opencode CLI
	if m.Opencode != nil {
		installed := e.cliVersion()
		if m.Opencode.wants(installed, "exact") {
			label := fmt.Sprintf("opencode CLI: %s → %s", orNone(installed), m.Opencode.Version)
			switch {
			case r.dry:
				r.deviations = append(r.deviations, label)
			case backoff != "":
				r.deferred = append(r.deferred, label+" – "+backoff)
			case installed != "" && r.isBusy():
				r.deferred = append(r.deferred, label+" – wartet, es läuft gerade eine Sitzung")
			default:
				if err := r.updateCLI(installed); err != nil {
					r.problems = append(r.problems, label+" gescheitert: "+err.Error())
				} else {
					r.done = append(r.done, label)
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
			case e.desktopRunning(place):
				r.deferred = append(r.deferred, label+" – wartet, bis die App geschlossen ist")
			default:
				if err := r.updateDesktop(place); err != nil {
					r.problems = append(r.problems, label+" gescheitert: "+err.Error())
				} else {
					r.done = append(r.done, label)
				}
			}
		}
	}

	// ---- configuration
	configChanged, backup, hadConfig, pending := r.config(backoff, &restart)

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
			r.st.Failed = &failure{Serial: m.Serial, At: e.now(), Reason: reason}
		} else {
			r.st.Failed = nil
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
				if s := states[t]; s.Status != "active" {
					detail := "nicht geladen"
					if s.Error != "" {
						detail = "Fehler: " + s.Error
					}
					r.deviations = append(r.deviations, fmt.Sprintf("Plugin %s: %s", t, detail))
				}
			}
		}
	}

	// ---- remember
	if !r.dry {
		if pending != nil {
			r.st.Defaults, r.st.Plugins = pending.defaults, pending.plugins
		}
		if m.Serial > r.st.Serial {
			r.st.Serial = m.Serial
		}
		r.st.LastRun = e.now().Format(time.RFC3339)
		r.st.LastResult = r.summary()
		r.tell()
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
func (r *runner) config(backoff string, restart *bool) (changed bool, backup string, had bool, pending *mergeResult) {
	e, m := r.e, r.m
	dir := e.configDir()

	// Plain files that are the same on every device (addresses of the services).
	names := make([]string, 0, len(m.Config.Files))
	for name := range m.Config.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name != filepath.Base(name) || strings.HasPrefix(name, "opencode.json") || strings.HasPrefix(name, ".") {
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
			*restart = true
		}
	}

	// Files only this user has (keys): without them opencode cannot read the configuration.
	var missing []string
	for _, name := range m.Config.RequiredFiles {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || strings.TrimSpace(string(data)) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		r.problems = append(r.problems, fmt.Sprintf("in %s fehlen: %s – opencode.json wird erst geschrieben, wenn sie da sind", dir, strings.Join(missing, ", ")))
		return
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
	for _, c := range res.changes {
		switch {
		case r.dry:
			r.deviations = append(r.deviations, what+": "+c)
		case backoff != "":
			r.deferred = append(r.deferred, what+": "+c+" – "+backoff)
		}
	}
	if r.dry || backoff != "" {
		return
	}
	if had && r.isBusy() {
		for _, c := range res.changes {
			r.deferred = append(r.deferred, what+": "+c+" – wartet, es läuft gerade eine Sitzung")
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
		return "wartet: " + strings.Join(r.deferred, "; ")
	case len(r.done) > 0:
		return "aktualisiert: " + strings.Join(r.done, "; ")
	}
	return "auf dem Soll-Stand"
}

// tell shows the user a message after a scheduled run; the same one only once a day.
func (r *runner) tell() {
	if !r.notify {
		return
	}
	var key, message string
	switch {
	case len(r.problems) > 0:
		key, message = "problem", "opencode-Wartung: "+r.problems[0]
	case len(r.deferred) > 0:
		key, message = "deferred", "Ein Update für opencode wartet, bis keine Sitzung mehr läuft."
	case len(r.done) > 0:
		r.e.notifyUser("opencode wurde aktualisiert: " + r.done[0])
		return
	default:
		return
	}
	key = fmt.Sprintf("%s-%d", key, r.m.Serial)
	today := r.e.now().Format("2006-01-02")
	if r.st.Notified[key] == today {
		return
	}
	r.st.Notified = map[string]string{key: today}
	r.e.notifyUser(message)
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
		e.say("Das Gerät weicht vom Soll-Stand %d (%s) ab; »brain-setup apply« stellt ihn her.", r.m.Serial, r.m.Channel)
		return exitDeviates
	case len(r.deferred) > 0:
		return exitDeferred
	}
	e.say("Auf dem Soll-Stand %d (%s).", r.m.Serial, r.m.Channel)
	return exitOK
}
