//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// osascriptTimeout: longer than the 2 minutes macOS gives an Apple event, so Mail's own
	// time-out (-1712) is what the user hears about.
	osascriptTimeout = 150 * time.Second
	// probeTimeout: jxaMailProbe sends no Apple event to Mail; only a question of macOS to the
	// user (»… möchte auf »Mail« zugreifen«) keeps it waiting.
	probeTimeout = 60 * time.Second
	// shortSearchTimeout: a search by script without Full Disk Access (apple.go SearchMail)
	shortSearchTimeout = 20 * time.Second
)

func newApple() (Source, error) {
	within := osascriptWithin
	var data dataAsker
	if os.Getenv("BRAIN_MAIL_DIREKT") != "1" {
		w := &brainSetupWay{}
		within = func(limit time.Duration) runner { return w.runner(limit, osascriptWithin(limit)) }
		data = func(kind string, body any) (string, error) { return w.data(kind, body, osascriptTimeout) }
	}
	return &apple{run: within(osascriptTimeout), quick: within(probeTimeout), short: within(shortSearchTimeout), data: data}, nil
}

// osascriptWithin: runs a script given on stdin; its arguments go to the run handler.
// osascript is part of every macOS – no Python, nothing to install.
func osascriptWithin(limit time.Duration) runner {
	return func(language, script string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-l", language, "-"}, args...)...)
		cmd.Stdin = strings.NewReader(script)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		if ctx.Err() != nil {
			return "", errors.New("timed out (-1712)")
		}
		if err != nil {
			return "", errors.New(strings.TrimSpace(errOut.String()) + " " + err.Error())
		}
		return strings.TrimSuffix(out.String(), "\n"), nil
	}
}

// ---- the way through Brain Setup -------------------------------------------------------------
//
// Whom macOS asks (and whose permission counts) is the "responsible" process of the chain, not
// osascript and not brain-mail. Measured on mac-test (2026-12-12, beta 115): the opencode
// service that runs every chat's shell is responsible for itself – the binary »opencode« without
// an Info.plist, not Brain Setup – and under InfraScout the root daemon of OSMates. macOS refuses
// a calendar request without asking when the responsible program has no
// NSCalendarsFullAccessUsageDescription. So brain-mail does not rely on the chain: its scripts
// run as children of Brain Setup, which is responsible for itself and carries the texts for Mail
// and Calendar in its Info.plist. macOS then asks »„Brain Setup“ möchte …« – from a terminal, a
// chat of the window, the desktop app and an agent alike.
//
// In this order:
//  1. the menu bar app, which runs from login on (Brain Setup 0.24.6 or later): one request over
//     its socket ~/.brain-setup/zugriff/apple.sock (setup/apple_dienst_darwin.go) – milliseconds;
//  2. no app running: brain-mail starts it in the background (`open -g -j -a … --args app
//     --background`, the same app as at login) and waits up to 15 s for its socket;
//  3. still none (an older app that has no socket, no login window): an instance of Brain Setup
//     per script (`open -n … --args apple-zugriff`, setup/apple_zugriff.go);
//  4. no answer at all (no Brain Setup, Brain Setup before 0.24.5, no login window): osascript
//     directly – macOS then asks for the program that started brain-mail, and says so.

// appRequest and appAnswer: what goes between brain-mail and Brain Setup, over the socket and in
// the files of apple-zugriff (setup/apple_zugriff.go; keep both in step).
type appRequest struct {
	Language string   `json:"language"`
	Script   string   `json:"script"`
	Args     []string `json:"args"`
	Timeout  int      `json:"timeout_s"`
	// the release this process was started with and the chat's session id (freigabe.go): Brain
	// Setup runs no script without them (setup/mail_freigabe.go)
	Freigabe string `json:"freigabe,omitempty"`
	Sitzung  string `json:"sitzung,omitempty"`
	// Kind instead of a script (Brain Setup 0.25.0 or later): a read of Mail's own data or of
	// EventKit inside the app (setup/apple_daten_darwin.go), its parameters in Data
	Kind string          `json:"kind,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

type appAnswer struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Exit     int    `json:"exit"`
	TimedOut bool   `json:"timed_out"`
}

// brainSetupHome: ~/.brain-setup (BRAIN_SETUP_HOME as for brain-setup itself).
func brainSetupHome() string {
	if dir := os.Getenv("BRAIN_SETUP_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".brain-setup")
}

func appleSocket() string { return filepath.Join(brainSetupHome(), "zugriff", "apple.sock") }

// brainSetupApp: the app bundle of Brain Setup, "" when there is none.
func brainSetupApp() string {
	bundle := os.Getenv("BRAIN_SETUP_APP")
	if bundle == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		bundle = filepath.Join(home, "Applications", "Brain Setup.app")
	}
	if info, err := os.Stat(filepath.Join(bundle, "Contents", "MacOS", "brain-setup")); err != nil || info.IsDir() {
		return ""
	}
	return bundle
}

// appRunning: the menu bar app is there (its lock file names a living process) – an app without
// a socket is then older than 0.24.6, and starting it again would only show its window.
var appRunning = func() bool {
	data, err := os.ReadFile(filepath.Join(brainSetupHome(), "app.json"))
	if err != nil {
		return false
	}
	var l struct {
		PID int `json:"pid"`
	}
	if json.Unmarshal(data, &l) != nil || l.PID <= 0 {
		return false
	}
	return syscall.Kill(l.PID, 0) == nil
}

// startApp: the menu bar app in the background, as at login; replaced in tests.
var startApp = func(bundle string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "-g", "-j", "-a", bundle, "--args", "app", "--background").Run()
}

// launch: starts an instance for one script and waits for it; replaced in tests.
var launch = func(ctx context.Context, bundle string, args ...string) error {
	full := append([]string{"-n", "-g", "-j", "-W", "-a", bundle, "--args"}, args...)
	return exec.CommandContext(ctx, "/usr/bin/open", full...).Run()
}

// appStartWait: how long brain-mail waits for the socket of the app it started.
var appStartWait = 15 * time.Second

// errNoService: nobody listens on the socket – the next way is tried. Any other error of the
// socket way is the answer: the script may have run (a mail sent), so it does not run twice.
var errNoService = errors.New("Brain Setup: kein Dienst")

// brainSetupWay: one per brain-mail process; remembers that the app did not come, so a second
// script of the same command does not wait again.
type brainSetupWay struct {
	mu        sync.Mutex
	noService bool
	warned    bool
}

func (w *brainSetupWay) runner(limit time.Duration, direct runner) runner {
	return func(language, script string, args ...string) (string, error) {
		req := appRequest{Language: language, Script: script, Args: args, Timeout: int(limit / time.Second),
			Freigabe: os.Getenv(freigabeEnv), Sitzung: os.Getenv("OPENCODE_SESSION_ID")}
		w.mu.Lock()
		tryService := !w.noService
		w.mu.Unlock()
		if tryService {
			a, err := askService(appleSocket(), req, limit)
			if errors.Is(err, errNoService) {
				if bundle := brainSetupApp(); bundle != "" && !appRunning() && startApp(bundle) == nil {
					a, err = waitService(appleSocket(), req, limit)
				}
			}
			if !errors.Is(err, errNoService) {
				return answerOf(a, err)
			}
			w.mu.Lock()
			w.noService = true
			w.mu.Unlock()
		}
		if bundle := brainSetupApp(); bundle != "" {
			if a, ok, err := perInstance(bundle, req, limit); ok {
				return answerOf(a, err)
			}
		}
		w.mu.Lock()
		if !w.warned {
			w.warned = true
			fmt.Fprintln(os.Stderr, "Hinweis: Brain Setup ist nicht erreichbar – macOS fragt deshalb für das Programm, das brain-mail gestartet hat. Abhilfe: Brain Agent öffnen und noch einmal versuchen.")
		}
		w.mu.Unlock()
		return direct(language, script, args...)
	}
}

// data: one request of a kind (setup/apple_daten_darwin.go) – only over the socket of the
// resident app (started when it is not running), never per instance or directly: without the
// app there is no Full Disk Access and no EventKit of »Brain Setup«. errDataNone and its kin:
// the caller takes the script way (apple.go useData).
func (w *brainSetupWay) data(kind string, body any, limit time.Duration) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req := appRequest{Kind: kind, Data: raw, Timeout: int(limit / time.Second),
		Freigabe: os.Getenv(freigabeEnv), Sitzung: os.Getenv("OPENCODE_SESSION_ID")}
	w.mu.Lock()
	noService := w.noService
	w.mu.Unlock()
	if noService {
		return "", errDataNone
	}
	a, err := askService(appleSocket(), req, limit)
	if errors.Is(err, errNoService) {
		if bundle := brainSetupApp(); bundle != "" && !appRunning() && startApp(bundle) == nil {
			a, err = waitService(appleSocket(), req, limit)
		}
	}
	if errors.Is(err, errNoService) {
		w.mu.Lock()
		w.noService = true
		w.mu.Unlock()
		return "", errDataNone
	}
	if err != nil {
		return "", err
	}
	return dataAnswer(a)
}

// askService: one request over the socket of the app.
func askService(socket string, req appRequest, limit time.Duration) (appAnswer, error) {
	var a appAnswer
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return a, errNoService
	}
	defer c.Close()
	// waiting for a free turn (several chats) and macOS's question to the user count as well
	c.SetDeadline(time.Now().Add(limit + 30*time.Second))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return a, errNoService // nothing was read, so nothing ran
	}
	if err := json.NewDecoder(c).Decode(&a); err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return a, errors.New("timed out (-1712)")
		}
		return a, errors.New("Brain Setup hat die Anfrage abgebrochen (beendet oder neu gestartet). Bitte noch einmal versuchen.")
	}
	return a, nil
}

// waitService: the socket of an app that is just starting.
func waitService(socket string, req appRequest, limit time.Duration) (appAnswer, error) {
	until := time.Now().Add(appStartWait)
	for {
		if _, err := os.Stat(socket); err == nil {
			if a, err := askService(socket, req, limit); !errors.Is(err, errNoService) {
				return a, err
			}
		}
		if time.Now().After(until) {
			return appAnswer{}, errNoService
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// perInstance: the script runs in an instance of Brain Setup of its own; ok false when the
// instance did not answer at all – no login window (`open` fails), or a Brain Setup before
// 0.24.5 that does not know apple-zugriff.
func perInstance(bundle string, req appRequest, limit time.Duration) (appAnswer, bool, error) {
	var a appAnswer
	dir, err := os.MkdirTemp("", "brain-mail-")
	if err != nil {
		return a, false, nil
	}
	defer os.RemoveAll(dir)
	request, answer := filepath.Join(dir, "anfrage.json"), filepath.Join(dir, "antwort.json")
	data, _ := json.Marshal(req)
	if err := os.WriteFile(request, data, 0o600); err != nil {
		return a, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit+30*time.Second)
	defer cancel()
	launch(ctx, bundle, "apple-zugriff", request, answer) // its result tells less than the answer file
	raw, err := os.ReadFile(answer)
	if err != nil {
		if ctx.Err() != nil {
			return a, true, errors.New("timed out (-1712)")
		}
		return a, false, nil
	}
	if json.Unmarshal(raw, &a) != nil {
		return a, true, errors.New("Brain Setup: unreadable answer")
	}
	return a, true, nil
}

// answerOf: the answer as the runner gives it (the same as osascript directly).
func answerOf(a appAnswer, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if a.TimedOut {
		return "", errors.New("timed out (-1712)")
	}
	if a.Exit != 0 {
		return "", errors.New(strings.TrimSpace(a.Stderr) + " exit status " + strconv.Itoa(a.Exit))
	}
	return strings.TrimSuffix(a.Stdout, "\n"), nil
}

// dataAnswer: the answer of a kind as apple.go takes it (exit codes: setup/apple_daten_darwin.go).
func dataAnswer(a appAnswer) (string, error) {
	if a.TimedOut {
		return "", errors.New("timed out (-1712)")
	}
	switch a.Exit {
	case 0:
		return a.Stdout, nil
	case 4:
		return "", fail("nicht-gefunden", "Nicht gefunden – die Mail oder der Ordner ist nicht (mehr) da.")
	case 5:
		return "", fail("ausgeschaltet", "%s", freigabeAus)
	case 6:
		return "", errDataNoAccess
	case 8:
		return "", errDataNoCalendar
	}
	// 2 »Anfrage: unvollständig«: a Brain Setup before 0.25.0, which knows no kind; 7: the data
	// are not there or not understood – both: the script way
	return "", fmt.Errorf("%w: %s", errDataNone, strings.TrimSpace(a.Stderr))
}
