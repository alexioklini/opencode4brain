package main

// The device: where things lie, running programs, what is remembered between runs.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type env struct {
	ueTrace *uTrace // the running translation job's record (uebersetzungen_diagnose.go)
	home    string
	base    string // ~/.brain-setup: the program, its settings, state, log and downloads
	goos    string
	goarch  string
	out     io.Writer
	log     io.Writer
	now     func() time.Time
	// Answers of the user; asked only where there is somebody to answer.
	in          *bufio.Reader
	interactive bool
	// The admin key once it was accepted; passed on to a newer version of this program.
	adminKey string
	// Running inside the app: no questions at the terminal.
	gui bool
	// A folder in place of opencode's configuration folder (trying access data).
	configDirOverride string
	hidden            bool // a real terminal: keys are not shown while typed
	// Where opencode's old desktop app may lie (macOS, desktop_alt.go); nil for the usual places.
	apps []string
	// Tests: the steps of removing the old desktop app and of the Windows shortcuts.
	desktopOps  *desktopRemoval
	shortcutOps *shortcutOps
	// Run by the update service (agent.go): no admin key (the signed manifest is the
	// authority), no questions, and a newer version of this program is not started from
	// inside the run – the service starts anew with it.
	unattended bool
	// How far a download is; the app shows a bar per file. Without it: a bar in the terminal.
	onProgress func(file string, done, total int64)
}

func newEnv() (*env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	e := &env{home: home, goos: runtime.GOOS, goarch: runtime.GOARCH, out: os.Stdout, log: io.Discard, now: time.Now}
	e.in = bufio.NewReader(os.Stdin)
	if stdinIsTerminal() {
		e.interactive, e.hidden = true, true
	}
	e.base = os.Getenv("BRAIN_SETUP_HOME")
	if e.base == "" {
		e.base = filepath.Join(home, ".brain-setup")
	}
	updateRouter = func() (string, string) {
		return e.credentialValue(credential{File: "llmrouter.url"}), e.credentialValue(credential{File: "llmrouter.key"})
	}
	return e, nil
}

// platform is the key of this device in the manifest: darwin-arm64, windows-x64, …
func (e *env) platform() string {
	arch := e.goarch
	if arch == "amd64" {
		arch = "x64"
	}
	return e.goos + "-" + arch
}

// programKey is the key of this program's own file in the manifest's "setup" part: on
// Windows the console program is "<platform>-cli" beside "<platform>-app".
func (e *env) programKey() string {
	if e.goos == "windows" {
		return e.platform() + "-cli"
	}
	return e.platform()
}

func (e *env) exe(name string) string {
	if e.goos == "windows" {
		return name + ".exe"
	}
	return name
}

func (e *env) selfPath() string { return filepath.Join(e.base, e.exe("brain-setup")) }
func (e *env) cliPath() string  { return filepath.Join(e.home, ".opencode", "bin", e.exe("opencode")) }

// configDir is where opencode reads its global configuration.
func (e *env) configDir() string {
	if e.configDirOverride != "" {
		return e.configDirOverride
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "opencode")
	}
	return filepath.Join(e.home, ".config", "opencode")
}

// configFile is opencode.json, or opencode.jsonc where only that one exists.
func (e *env) configFile() string {
	dir := e.configDir()
	json, jsonc := filepath.Join(dir, "opencode.json"), filepath.Join(dir, "opencode.jsonc")
	if !exists(json) && exists(jsonc) {
		return jsonc
	}
	return json
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// say prints a line for the user and keeps it in the log.
func (e *env) say(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	fmt.Fprintln(e.out, line)
	fmt.Fprintf(e.log, "%s %s\n", e.now().Format("2006-01-02 15:04:05"), line)
}

// fetch loads a file of the manifest and shows how far it is.
func (e *env) fetch(a artifact, sources []string, dir string) (string, error) {
	return fetchArtifact(a, sources, dir, func(s string) { e.say("%s", s) }, e.meter(a.File))
}

// meter reports a download's progress: to the app, as a bar in a terminal, or in quarters
// where the output is a file or a pipe. At most a few times a second.
func (e *env) meter(file string) func(done, total int64) {
	var last time.Time
	quarter := 0
	open := false
	return func(done, total int64) {
		end := done < 0 || done >= total
		if !end && time.Since(last) < 250*time.Millisecond {
			return
		}
		last = time.Now()
		switch {
		case e.onProgress != nil:
			e.onProgress(file, done, total)
		case total <= 0:
		case e.interactive && !e.gui:
			if done < 0 {
				if open {
					fmt.Fprintln(e.out)
				}
				return
			}
			fmt.Fprintf(e.out, "\r  %s", progressBar(done, total))
			open = true
			if end {
				fmt.Fprintln(e.out)
				open = false
			}
		default:
			if done < 0 {
				return
			}
			for q := int(done * 4 / total); quarter < q && quarter < 4; {
				quarter++
				fmt.Fprintf(e.out, "  … %d %%\n", quarter*25)
			}
		}
	}
}

// progressBar: [██████░░░░░░░░░░░░░░]  31 %   86 von 275 MB
func progressBar(done, total int64) string {
	const width = 24
	if done > total {
		done = total
	}
	filled := int(done * width / total)
	return fmt.Sprintf("[%s%s] %3d %%  %4d von %d MB", strings.Repeat("█", filled), strings.Repeat("░", width-filled),
		done*100/total, done>>20, total>>20)
}

// run starts a program and returns what it printed. Errors carry its own message.
func (e *env) run(timeout time.Duration, name string, args ...string) (string, error) {
	return e.runEnv(timeout, nil, name, args...)
}

// runEnv: run with these KEY=value added to this process's environment (for the program only).
func (e *env) runEnv(timeout time.Duration, extra []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if len(extra) > 0 {
		cmd.Env = append(os.Environ(), extra...)
	}
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), fmt.Errorf("%s: keine Antwort nach %s", filepath.Base(name), timeout)
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		// One line, whatever the program printed.
		detail = strings.Join(strings.Fields(detail), " ")
		if len(detail) > 300 {
			detail = detail[:300] + "…"
		}
		if detail != "" {
			return stdout.String(), fmt.Errorf("%s: %v: %s", filepath.Base(name), err, detail)
		}
		return stdout.String(), fmt.Errorf("%s: %v", filepath.Base(name), err)
	}
	return stdout.String(), nil
}

// ---- settings: how this device is set up -------------------------------------------------

type settings struct {
	Sources []string `json:"sources"`
	Channel string   `json:"channel"`
	// Desktop: false = set up with --no-desktop (up to 0.35 no desktop app was installed): an app
	// there is not brain-setup's and stays (desktop_alt.go).
	Desktop *bool `json:"desktop,omitempty"`
	// The update service brings a new state in by itself; false: it only tells.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
	// Theme: the window's look – "light", "dark", or empty for the system's.
	Theme string `json:"theme,omitempty"`
	// PIIChat: the PII mode of new chats – "auto" (»Automatisch schützen«) or empty for »Ich
	// entscheide«. The plugin reads it from this file (src/server.js); a chat's own choice wins.
	PIIChat string `json:"piiChat,omitempty"`
	// Thinking: the model's thinking in the chat – empty: only the newest open, the earlier ones
	// closed (»Nur aktuelles aufgeklappt«, the default since 0.32.0; embed.js closes them); "show":
	// all open; "hide": all closed (opencode's own way, opens by a click). Before 0.32.0 empty meant
	// closed – those devices now get the new default (the operator's wish, 16.12.2026). Written into
	// opencode's settings in the frame (chat_proxy.go).
	Thinking string `json:"thinking,omitempty"`
	// Chats aufräumen (aufraeumen.go): the period ("30d", "3m", "nie"; empty: the manifest's) and
	// what goes with a chat ("loeschen"/"behalten"; empty: the manifest's).
	ChatRetention string `json:"chatAufbewahrung,omitempty"`
	ChatWork      string `json:"chatArbeitsdateien,omitempty"`
	ChatResults   string `json:"chatErgebnisse,omitempty"`
	// ChatFrontend: "eigen" or "opencode" chosen on this device (empty: the manifest's, else opencode).
	ChatFrontend string `json:"chatFrontend,omitempty"`
	// Look: the theme chosen on this device (look.go; empty: the manifest's, else »brain«). »Theme«
	// above is older and means light/dark.
	Look string `json:"look,omitempty"`
	// Base: where the folders of projects and chats are made (basisordner.go; empty: ~/Brain Agent),
	// and the ones chosen before.
	Base        string   `json:"basisordner,omitempty"`
	FormerBases []string `json:"fruehereBasisordner,omitempty"`
}

// theme: "light", "dark" or "auto" (as the system).
func (s *settings) theme() string {
	if s.Theme == "light" || s.Theme == "dark" {
		return s.Theme
	}
	return "auto"
}

// thinkingMode: "current" (the default), "show" or "hide".
func (s *settings) thinkingMode() string {
	if s.Thinking == "show" || s.Thinking == "hide" {
		return s.Thinking
	}
	return "current"
}

// showThinking: whether opencode draws the model's thinking open (all, or the newest – embed.js
// closes the earlier ones).
func (s *settings) showThinking() bool { return s.thinkingMode() != "hide" }

func (s *settings) autoUpdate() bool { return s.AutoUpdate == nil || *s.AutoUpdate }

func (e *env) loadSettings() *settings {
	s := &settings{}
	if data, err := os.ReadFile(filepath.Join(e.base, "settings.json")); err == nil {
		_ = json.Unmarshal(data, s)
	}
	if len(s.Sources) == 0 {
		s.Sources = []string{defaultSource}
	}
	if s.Channel == "" {
		s.Channel = "stable"
	}
	return s
}

// settingsMu: settings.json is read, changed and written whole. Two requests of the window at
// once (»Klar«, then »Dunkel« – beta 219, mac-test) each read the old file, and the one written
// last took back the other's change. Whoever changes settings.json holds the lock from reading to
// writing: defer e.lockSettings()().
var settingsMu sync.Mutex

func (e *env) lockSettings() func() {
	settingsMu.Lock()
	return settingsMu.Unlock
}

func (e *env) saveSettings(s *settings) error {
	return writeJSON(filepath.Join(e.base, "settings.json"), s)
}

// ---- state: what this program remembers ---------------------------------------------------

type state struct {
	// The newest manifest this device has accepted; an older one is refused afterwards.
	Serial int64 `json:"serial"`
	// The same of the channels this device was on before (kanal.go).
	Serials map[string]int64 `json:"serials,omitempty"`
	// Defaults as this program last wrote them: a value still equal to it is not the user's own.
	Defaults map[string]json.RawMessage `json:"defaults,omitempty"`
	// Managed plugins (without version), to remove one that leaves the manifest.
	Plugins []string `json:"plugins,omitempty"`
	// The admin key's hash of the last accepted manifest.
	Admin *adminHash `json:"admin,omitempty"`
	// A random name of this device towards the router, kept for good.
	DeviceID   string `json:"deviceId,omitempty"`
	LastRun    string `json:"lastRun,omitempty"`
	LastResult string `json:"lastResult,omitempty"`
	// An update the service brought in failed and was taken back: this state is not tried
	// again by itself (a newer one is; a run by hand or one the router forces is).
	FailedSerial int64  `json:"failedSerial,omitempty"`
	FailedAt     string `json:"failedAt,omitempty"`
	FailedReason string `json:"failedReason,omitempty"`
	// The last command of the router this device took (agent.go), so that none runs twice.
	LastCommand string `json:"lastCommand,omitempty"`
	// Windows: where the desktop shortcut »Brain Agent« was made once (verknuepfung.go); deleted by
	// the user it is not made again.
	DesktopShortcut string `json:"desktopShortcut,omitempty"`
}

func (e *env) loadState() *state {
	s := &state{}
	if data, err := os.ReadFile(filepath.Join(e.base, "state.json")); err == nil {
		_ = json.Unmarshal(data, s)
	}
	if s.Defaults == nil {
		s.Defaults = map[string]json.RawMessage{}
	}
	return s
}

func (e *env) saveState(s *state) error {
	return writeJSON(filepath.Join(e.base, "state.json"), s)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'), 0o600)
}

// writeAtomic writes beside the file and moves the result into place, so that nobody ever
// reads half a file. Each write has its own temporary file: two requests of the app at once
// shared »<file>.<pid>.tmp« before (beta 107, win-test). On Windows the move fails while anyone
// has the target open (Go's own reads, a virus scanner: »Access is denied«), so it is tried again
// for up to two seconds, and in the end the file is written in place.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	temp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(temp, mode)
	}
	if err != nil {
		os.Remove(temp)
		return err
	}
	err = os.Rename(temp, path)
	for try := 0; err != nil && runtime.GOOS == "windows" && try < 20; try++ {
		time.Sleep(100 * time.Millisecond)
		err = os.Rename(temp, path)
	}
	if err != nil {
		os.Remove(temp)
		if runtime.GOOS == "windows" {
			if werr := os.WriteFile(path, data, mode); werr == nil {
				return nil
			}
		}
		return err
	}
	return nil
}

// ---- lock: one run at a time ---------------------------------------------------------------

func (e *env) lock() (func(), error) {
	path := filepath.Join(e.base, "lock")
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil {
		// Left behind by a run that died: its process is gone, or it is very old.
		data, _ := os.ReadFile(path)
		pid, perr := strconv.Atoi(strings.TrimSpace(string(data)))
		if e.now().Sub(info.ModTime()) > 2*time.Hour || (perr == nil && pid > 0 && pid != os.Getpid() && !processAlive(pid)) {
			os.Remove(path)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, errors.New("ein anderer Lauf von brain-setup ist gerade tätig")
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	return func() { os.Remove(path) }, nil
}

// automationsMu: one automation sync per process (waitLock: one across processes).
var automationsMu sync.Mutex

// waitLock: a lock file in ~/.brain-setup that another process of brain-setup may hold; waited for
// up to `wait`. One left by a process that died, or older than 2 minutes, is taken over. Without it
// in time: nil (the caller goes on, as before the lock).
func (e *env) waitLock(name string, wait time.Duration) func() {
	path := filepath.Join(e.base, name)
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		return nil
	}
	deadline := time.Now().Add(wait)
	for {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			return func() { os.Remove(path) }
		}
		if info, err := os.Stat(path); err == nil {
			data, _ := os.ReadFile(path)
			pid, perr := strconv.Atoi(strings.TrimSpace(string(data)))
			if time.Since(info.ModTime()) > 2*time.Minute || (perr == nil && pid > 0 && pid != os.Getpid() && !processAlive(pid)) {
				os.Remove(path)
				continue
			}
		}
		if time.Now().After(deadline) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// openLog appends to ~/.brain-setup/log.txt; a file over 1 MB becomes log.old.txt.
func (e *env) openLog() func() {
	path := filepath.Join(e.base, "log.txt")
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		return func() {}
	}
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		os.Rename(path, filepath.Join(e.base, "log.old.txt"))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return func() {}
	}
	e.log = f
	return func() { f.Close(); e.log = io.Discard }
}

// ---- opencode ------------------------------------------------------------------------------

var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// cliVersion is the version of the opencode this program manages, "" if there is none.
func (e *env) cliVersion() string {
	if !exists(e.cliPath()) {
		return ""
	}
	out, err := e.run(30*time.Second, e.cliPath(), "--version")
	if err != nil {
		return ""
	}
	return versionPattern.FindString(out)
}

// activeSessions counts the sessions whose agent is running right now.
func (e *env) activeSessions() (int, error) {
	out, err := e.run(30*time.Second, e.cliPath(), "api", "session.active")
	if err != nil {
		return 0, err
	}
	var answer struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return 0, fmt.Errorf("unerwartete Antwort des Dienstes")
	}
	return len(answer.Data), nil
}

// lastActivity is the newest moment any chat was worked on: started, answered, changed.
// Zero time if there is no chat at all.
func (e *env) lastActivity() (time.Time, error) {
	out, err := e.run(30*time.Second, e.cliPath(), "api", "session.list")
	if err != nil {
		return time.Time{}, err
	}
	var answer struct {
		Data []struct {
			Time struct {
				Created int64 `json:"created"`
				Updated int64 `json:"updated"`
				Busy    int64 `json:"busy"`
				Idle    int64 `json:"idle"`
			} `json:"time"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return time.Time{}, fmt.Errorf("unerwartete Antwort des Dienstes")
	}
	var newest int64
	for _, s := range answer.Data {
		for _, t := range []int64{s.Time.Created, s.Time.Updated, s.Time.Busy, s.Time.Idle} {
			if t > newest {
				newest = t
			}
		}
	}
	if newest == 0 {
		return time.Time{}, nil
	}
	return time.UnixMilli(newest), nil
}

type pluginState struct {
	Status string
	Error  string
}

// pluginStates asks the running service which package plugins it has loaded, by package.
func (e *env) pluginStates() (map[string]pluginState, error) {
	out, err := e.run(60*time.Second, e.cliPath(), "api", "plugin.list")
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data []struct {
			Source struct {
				Type   string `json:"type"`
				Target string `json:"target"`
				// A plugin from a folder: {"type":"local","path":…} (opencode 2.4.4).
				Path string `json:"path"`
			} `json:"source"`
			State struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			} `json:"state"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return nil, fmt.Errorf("unerwartete Antwort des Dienstes")
	}
	states := map[string]pluginState{}
	for _, p := range answer.Data {
		// A package, or a folder on this device (the plugins from zips, plugins_local.go).
		switch {
		case p.Source.Type == "package":
			states[pluginTarget(p.Source.Target)] = pluginState{p.State.Status, p.State.Error}
		case p.Source.Type == "local" && p.Source.Path != "":
			states[pluginTarget(p.Source.Path)] = pluginState{p.State.Status, p.State.Error}
		}
	}
	return states, nil
}

func (e *env) restartService() error {
	_, err := e.run(2*time.Minute, e.cliPath(), "service", "restart")
	return err
}

// waitReady waits until the service has loaded every wanted plugin. A plugin the service
// reports as failed ends the wait at once.
func (e *env) waitReady(targets []string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	for {
		states, err := e.pluginStates()
		if err != nil {
			last = err.Error()
		} else {
			var waiting []string
			for _, t := range targets {
				switch s := states[pluginTarget(t)]; s.Status {
				case "active":
				case "failed":
					return fmt.Errorf("Plugin %s lädt nicht: %s", t, s.Error)
				default:
					waiting = append(waiting, t)
				}
			}
			if len(waiting) == 0 {
				return nil
			}
			last = "noch nicht geladen: " + strings.Join(waiting, ", ")
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("nach %s %s", timeout, last)
		}
		time.Sleep(pollInterval)
	}
}

var pollInterval = 3 * time.Second
