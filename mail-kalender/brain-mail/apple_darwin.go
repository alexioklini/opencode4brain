//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// osascriptTimeout: longer than the 2 minutes macOS gives an Apple event, so Mail's own
	// time-out (-1712) is what the user hears about.
	osascriptTimeout = 150 * time.Second
	// probeTimeout: jxaMailProbe sends no Apple event to Mail; only a question of macOS to the
	// user (»… möchte auf »Mail« zugreifen«) keeps it waiting.
	probeTimeout = 60 * time.Second
)

func newApple() (Source, error) {
	within := osascriptWithin
	if bundle := brainSetupApp(); bundle != "" {
		within = func(limit time.Duration) runner { return viaBrainSetup(bundle, limit, osascriptWithin(limit)) }
	}
	return &apple{run: within(osascriptTimeout), quick: within(probeTimeout)}, nil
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
// NSCalendarsFullAccessUsageDescription. So brain-mail does not rely on the chain: it has
// LaunchServices start a fresh instance of Brain Setup.app (`open -n`), which is responsible for
// itself, carries the texts for Mail and Calendar in its Info.plist, and runs osascript as its
// child (brain-setup apple-zugriff). macOS then asks »„Brain Setup“ möchte …« – from a terminal,
// a chat of the window, the desktop app and an agent alike.

// brainSetupApp: the app bundle of Brain Setup, "" when there is none (or BRAIN_MAIL_DIREKT=1:
// osascript directly, e.g. on a Mac without a login window).
func brainSetupApp() string {
	if os.Getenv("BRAIN_MAIL_DIREKT") == "1" {
		return ""
	}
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

// appRequest and appAnswer: the files between brain-mail and brain-setup apple-zugriff
// (setup/apple_zugriff.go; keep both in step).
type appRequest struct {
	Language string   `json:"language"`
	Script   string   `json:"script"`
	Args     []string `json:"args"`
	Timeout  int      `json:"timeout_s"`
}

type appAnswer struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Exit     int    `json:"exit"`
	TimedOut bool   `json:"timed_out"`
}

// launch: starts the instance and waits for it; replaced in tests.
var launch = func(ctx context.Context, bundle string, args ...string) error {
	full := append([]string{"-n", "-g", "-j", "-W", "-a", bundle, "--args"}, args...)
	return exec.CommandContext(ctx, "/usr/bin/open", full...).Run()
}

// viaBrainSetup: the script runs in an instance of Brain Setup. When the instance did not answer
// at all – no login window (`open` fails), or a Brain Setup before 0.24.5 that does not know
// apple-zugriff – osascript runs directly (direct): macOS then asks for the chain as before.
func viaBrainSetup(bundle string, limit time.Duration, direct runner) runner {
	return func(language, script string, args ...string) (string, error) {
		dir, err := os.MkdirTemp("", "brain-mail-")
		if err != nil {
			return direct(language, script, args...)
		}
		defer os.RemoveAll(dir)
		request, answer := filepath.Join(dir, "anfrage.json"), filepath.Join(dir, "antwort.json")
		data, _ := json.Marshal(appRequest{Language: language, Script: script, Args: args, Timeout: int(limit / time.Second)})
		if err := os.WriteFile(request, data, 0o600); err != nil {
			return direct(language, script, args...)
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit+30*time.Second)
		defer cancel()
		launch(ctx, bundle, "apple-zugriff", request, answer) // its result tells less than the answer file
		raw, err := os.ReadFile(answer)
		if err != nil {
			if ctx.Err() != nil {
				return "", errors.New("timed out (-1712)")
			}
			return direct(language, script, args...)
		}
		var a appAnswer
		if json.Unmarshal(raw, &a) != nil {
			return "", errors.New("Brain Setup: unreadable answer")
		}
		if a.TimedOut {
			return "", errors.New("timed out (-1712)")
		}
		if a.Exit != 0 {
			return "", fmt.Errorf("%s exit status %d", strings.TrimSpace(a.Stderr), a.Exit)
		}
		return strings.TrimSuffix(a.Stdout, "\n"), nil
	}
}
