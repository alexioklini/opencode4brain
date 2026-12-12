//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeBundle(t *testing.T) string {
	bundle := filepath.Join(t.TempDir(), "Brain Setup.app")
	os.MkdirAll(filepath.Join(bundle, "Contents", "MacOS"), 0o755)
	os.WriteFile(filepath.Join(bundle, "Contents", "MacOS", "brain-setup"), []byte("#!/bin/sh\n"), 0o755)
	return bundle
}

func TestBrainSetupAppIsFoundOrSkipped(t *testing.T) {
	bundle := fakeBundle(t)
	t.Setenv("BRAIN_SETUP_APP", bundle)
	if got := brainSetupApp(); got != bundle {
		t.Fatalf("%q", got)
	}
	t.Setenv("BRAIN_SETUP_APP", filepath.Join(t.TempDir(), "none.app"))
	if got := brainSetupApp(); got != "" {
		t.Fatalf("missing bundle: %q", got)
	}
}

// shortHome: a Brain Setup folder whose socket path fits the 104 bytes of macOS.
func shortHome(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "bm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("BRAIN_SETUP_HOME", dir)
	return dir
}

// fakeService: the socket of the menu bar app; answer decides what it says (nil: it hangs up).
func fakeService(t *testing.T, answer func(appRequest) *appAnswer) {
	sock := appleSocket()
	os.MkdirAll(filepath.Dir(sock), 0o700)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var r appRequest
			json.NewDecoder(c).Decode(&r)
			if a := answer(r); a != nil {
				json.NewEncoder(c).Encode(a)
			}
			c.Close()
		}
	}()
}

type wayCalls struct{ start, launch, direct int }

func fakeWays(t *testing.T, bundle string, running bool, startErr error) *wayCalls {
	calls := &wayCalls{}
	t.Setenv("BRAIN_SETUP_APP", bundle)
	oldStart, oldLaunch, oldRunning, oldWait := startApp, launch, appRunning, appStartWait
	t.Cleanup(func() { startApp, launch, appRunning, appStartWait = oldStart, oldLaunch, oldRunning, oldWait })
	appStartWait = time.Second
	appRunning = func() bool { return running }
	startApp = func(string) error { calls.start++; return startErr }
	launch = func(ctx context.Context, b string, args ...string) error {
		calls.launch++
		return errors.New("exit status 1")
	}
	return calls
}

func (c *wayCalls) directRunner() runner {
	return func(language, script string, args ...string) (string, error) { c.direct++; return "direkt", nil }
}

// The menu bar app runs: the script goes over its socket, nothing is started.
func TestScriptGoesToTheResidentApp(t *testing.T) {
	shortHome(t)
	t.Setenv(freigabeEnv, "chat.1.abc")
	t.Setenv("OPENCODE_SESSION_ID", "ses_1")
	calls := fakeWays(t, fakeBundle(t), true, nil)
	var got appRequest
	fakeService(t, func(r appRequest) *appAnswer {
		got = r
		switch r.Script {
		case "FAIL":
			return &appAnswer{Stderr: "execution error: Not authorized to send Apple events to Mail. (-1743)", Exit: 1}
		case "SLOW":
			return &appAnswer{TimedOut: true}
		case "GONE":
			return nil
		}
		return &appAnswer{Stdout: "3\n"}
	})
	run := (&brainSetupWay{}).runner(60*time.Second, calls.directRunner())
	out, err := run("JavaScript", "S", "a", "b")
	if err != nil || out != "3" || got.Language != "JavaScript" || got.Script != "S" || strings.Join(got.Args, ",") != "a,b" || got.Timeout != 60 ||
		got.Freigabe != "chat.1.abc" || got.Sitzung != "ses_1" { // Brain Setup checks the release too
		t.Fatalf("%q %v %+v", out, err, got)
	}
	if _, err := run("AppleScript", "FAIL"); err == nil || !strings.Contains(err.Error(), "-1743") {
		t.Fatal(err)
	}
	if _, err := run("AppleScript", "SLOW"); err == nil || !timedOut(err) {
		t.Fatal(err)
	}
	// the app hung up in the middle (quit, update): an error, never a second run elsewhere
	if _, err := run("AppleScript", "GONE"); err == nil || !strings.Contains(err.Error(), "abgebrochen") {
		t.Fatal(err)
	}
	if calls.start+calls.launch+calls.direct != 0 {
		t.Fatalf("other ways tried: %+v", calls)
	}
}

// No app: brain-mail starts it in the background and waits for its socket.
func TestScriptStartsTheAppWhenNoneRuns(t *testing.T) {
	shortHome(t)
	calls := fakeWays(t, fakeBundle(t), false, nil)
	startApp = func(string) error {
		calls.start++
		go func() {
			time.Sleep(300 * time.Millisecond)
			fakeService(t, func(appRequest) *appAnswer { return &appAnswer{Stdout: "ok"} })
		}()
		return nil
	}
	out, err := (&brainSetupWay{}).runner(time.Minute, calls.directRunner())("JavaScript", "S")
	if err != nil || out != "ok" || calls.start != 1 || calls.launch+calls.direct != 0 {
		t.Fatalf("%q %v %+v", out, err, calls)
	}
}

// An app runs but has no socket (older than 0.24.6): an instance per script, no start.
func TestOlderAppGetsAnInstancePerScript(t *testing.T) {
	shortHome(t)
	bundle := fakeBundle(t)
	calls := fakeWays(t, bundle, true, nil)
	var got appRequest
	launch = func(ctx context.Context, b string, args ...string) error {
		calls.launch++
		if b != bundle || len(args) != 3 || args[0] != "apple-zugriff" {
			return errors.New("wrong call")
		}
		data, _ := os.ReadFile(args[1])
		json.Unmarshal(data, &got)
		out, _ := json.Marshal(appAnswer{Stdout: "3\n"})
		return os.WriteFile(args[2], out, 0o600)
	}
	run := (&brainSetupWay{}).runner(time.Minute, calls.directRunner())
	for i := 0; i < 2; i++ {
		if out, err := run("JavaScript", "S", "a"); err != nil || out != "3" || got.Script != "S" {
			t.Fatalf("%q %v %+v", out, err, got)
		}
	}
	if calls.start != 0 || calls.launch != 2 || calls.direct != 0 {
		t.Fatalf("%+v", calls)
	}
}

// Neither the app nor an instance answers (no login window, no Brain Setup): osascript directly,
// and the second script of the same command does not wait for the app again.
func TestNoBrainSetupRunsDirectly(t *testing.T) {
	shortHome(t)
	calls := fakeWays(t, fakeBundle(t), false, errors.New("no login window"))
	run := (&brainSetupWay{}).runner(time.Minute, calls.directRunner())
	for i := 0; i < 2; i++ {
		if out, err := run("AppleScript", "S"); err != nil || out != "direkt" {
			t.Fatalf("%q %v", out, err)
		}
	}
	if calls.start != 1 || calls.launch != 2 || calls.direct != 2 {
		t.Fatalf("%+v", calls)
	}
	// without any bundle: directly at once
	calls = fakeWays(t, filepath.Join(t.TempDir(), "none.app"), false, nil)
	if out, _ := (&brainSetupWay{}).runner(time.Minute, calls.directRunner())("AppleScript", "S"); out != "direkt" || calls.start+calls.launch != 0 {
		t.Fatalf("%q %+v", out, calls)
	}
}

// A read of Mail's data (apple_daten.go) goes to the resident app only, with the release; what
// the app answers decides whether the scripts take over.
func TestDataGoesToTheResidentAppOnly(t *testing.T) {
	shortHome(t)
	t.Setenv(freigabeEnv, "chat.1.abc")
	t.Setenv("OPENCODE_SESSION_ID", "ses_1")
	calls := fakeWays(t, fakeBundle(t), true, nil)
	var got appRequest
	fakeService(t, func(r appRequest) *appAnswer {
		got = r
		var body map[string]any
		json.Unmarshal(r.Data, &body)
		switch body["case"] {
		case "old": // Brain Setup before 0.25.0
			return &appAnswer{Stderr: "Anfrage: unvollständig", Exit: 2}
		case "nofda":
			return &appAnswer{Stderr: "kein Festplattenvollzugriff", Exit: 6}
		case "unknown":
			return &appAnswer{Stderr: "Mail-Daten nicht lesbar: messages.subject fehlt", Exit: 7}
		case "gone":
			return &appAnswer{Exit: 4, Stderr: "nicht-gefunden"}
		case "off":
			return &appAnswer{Exit: 5}
		case "nocal":
			return &appAnswer{Exit: 8, Stderr: "0"}
		}
		return &appAnswer{Stdout: `[{"nr":1}]`}
	})
	w := &brainSetupWay{}
	out, err := w.data("mail-suchen", map[string]any{"max": 5}, time.Minute)
	if err != nil || out != `[{"nr":1}]` || got.Kind != "mail-suchen" || got.Script != "" || got.Freigabe != "chat.1.abc" || got.Sitzung != "ses_1" {
		t.Fatalf("%q %v %+v", out, err, got)
	}
	for c, want := range map[string]error{"old": errDataNone, "nofda": errDataNoAccess, "unknown": errDataNone, "nocal": errDataNoCalendar} {
		if _, err := w.data("mail-suchen", map[string]any{"case": c}, time.Minute); !errors.Is(err, want) {
			t.Errorf("%s: %v", c, err)
		}
	}
	if _, err := w.data("mail-lesen", map[string]any{"case": "gone"}, time.Minute); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatal(err)
	}
	if _, err := w.data("mail-lesen", map[string]any{"case": "off"}, time.Minute); asFailure(err).Kind != "ausgeschaltet" {
		t.Fatal(err)
	}
	if calls.start+calls.launch+calls.direct != 0 {
		t.Fatalf("other ways tried: %+v", calls)
	}
	// no app at all: the scripts, and no instance of Brain Setup per read
	shortHome(t)
	calls = fakeWays(t, fakeBundle(t), true, nil)
	w = &brainSetupWay{}
	if _, err := w.data("mail-suchen", map[string]any{}, time.Minute); !errors.Is(err, errDataNone) || calls.launch != 0 {
		t.Fatalf("%v %+v", err, calls)
	}
}
