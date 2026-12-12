//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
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
	t.Setenv("BRAIN_MAIL_DIREKT", "1")
	if got := brainSetupApp(); got != "" {
		t.Fatalf("BRAIN_MAIL_DIREKT: %q", got)
	}
	t.Setenv("BRAIN_MAIL_DIREKT", "")
	t.Setenv("BRAIN_SETUP_APP", filepath.Join(t.TempDir(), "none.app"))
	if got := brainSetupApp(); got != "" {
		t.Fatalf("missing bundle: %q", got)
	}
}

// The script goes to an instance of Brain Setup (open -n … --args apple-zugriff <request> <answer>);
// its answer file is the result. Without an answer osascript runs directly.
func TestViaBrainSetup(t *testing.T) {
	bundle := fakeBundle(t)
	old := launch
	defer func() { launch = old }()
	var got appRequest
	var gotArgs []string
	reply := func(a appAnswer) {
		launch = func(ctx context.Context, b string, args ...string) error {
			gotArgs = args
			if b != bundle || len(args) != 3 || args[0] != "apple-zugriff" {
				return errors.New("wrong call")
			}
			data, _ := os.ReadFile(args[1])
			json.Unmarshal(data, &got)
			out, _ := json.Marshal(a)
			return os.WriteFile(args[2], out, 0o600)
		}
	}
	directCalls := 0
	direct := func(language, script string, args ...string) (string, error) { directCalls++; return "direkt", nil }

	reply(appAnswer{Stdout: "3\n"})
	out, err := viaBrainSetup(bundle, 60*time.Second, direct)("JavaScript", "S", "a", "b")
	if err != nil || out != "3" || got.Language != "JavaScript" || got.Script != "S" || strings.Join(got.Args, ",") != "a,b" || got.Timeout != 60 {
		t.Fatalf("%q %v %+v", out, err, got)
	}
	if _, err := os.Stat(filepath.Dir(gotArgs[1])); !os.IsNotExist(err) {
		t.Fatal("the request folder stayed")
	}
	reply(appAnswer{Stderr: "execution error: Not authorized to send Apple events to Mail. (-1743)", Exit: 1})
	if _, err := viaBrainSetup(bundle, time.Minute, direct)("AppleScript", "S"); err == nil || !strings.Contains(err.Error(), "-1743") {
		t.Fatal(err)
	}
	reply(appAnswer{TimedOut: true})
	if _, err := viaBrainSetup(bundle, time.Minute, direct)("AppleScript", "S"); err == nil || !timedOut(err) {
		t.Fatal(err)
	}
	// an older Brain Setup without apple-zugriff, or no login window: no answer → directly
	launch = func(ctx context.Context, b string, args ...string) error { return errors.New("exit status 1") }
	if out, err := viaBrainSetup(bundle, time.Minute, direct)("AppleScript", "S"); err != nil || out != "direkt" || directCalls != 1 {
		t.Fatalf("%q %v %d", out, err, directCalls)
	}
}
