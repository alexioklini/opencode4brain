//go:build !windows

package main

// brain-setup apple-zugriff <request> <answer>: runs one script of brain-mail (Mail and Calendar
// on the Mac) as a child of this program, so that macOS asks for and remembers the access of
// »Brain Setup« – the app whose Info.plist carries the texts for Mail and Calendar
// (place_darwin.go).
//
// Since 0.24.6 this is only the fallback: brain-mail sends its scripts to the menu bar app that
// runs anyway (apple_dienst_darwin.go) and starts an instance per script only when that app does
// not answer – an older app, or none.
//
// Why: macOS attributes an access to the "responsible" process of a chain, not to osascript.
// Measured on mac-test (2026-12-12, beta 115): the opencode service that runs every chat's shell
// is responsible for itself (the binary »opencode«, no Info.plist), so a calendar request from a
// chat was refused without a question. brain-mail therefore has LaunchServices start a fresh
// instance (`open -n -a "Brain Setup.app" --args apple-zugriff …`): an app LaunchServices starts
// is responsible for itself, and its osascript child inherits that. Counterpart:
// mail-kalender/brain-mail/apple_darwin.go (keep the two file formats in step).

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
	"syscall"
	"time"
)

type appleRequest struct {
	Language string   `json:"language"`
	Script   string   `json:"script"`
	Args     []string `json:"args"`
	Timeout  int      `json:"timeout_s"`
	// brain-mail's release and the chat's session id (mail_freigabe.go): no script without them
	Freigabe string `json:"freigabe,omitempty"`
	Sitzung  string `json:"sitzung,omitempty"`
	// Kind instead of a script: one of the fixed reads of apple_daten_darwin.go (Mail's data,
	// the calendar through EventKit), with its parameters in Data
	Kind string          `json:"kind,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

type appleAnswer struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Exit     int    `json:"exit"`
	TimedOut bool   `json:"timed_out"`
}

// osascriptPath: replaced in tests.
var osascriptPath = "/usr/bin/osascript"

func appleZugriffCommand(e *env, o *options) int {
	if e.goos != "darwin" || len(o.values) != 2 {
		return exitProblem
	}
	request, answer := o.values[0], o.values[1]
	r, err := readAppleRequest(request)
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	a := appleAnswer{Exit: 5, Stderr: mailReleaseOff}
	if e.mailReleaseValid(r.Freigabe, r.Sitzung) {
		if r.Kind != "" {
			a = e.appleData(r)
		} else {
			a = runAppleScript(r)
		}
	}
	data, _ := json.Marshal(a)
	if err := writeAtomic(answer, data, 0o600); err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	return exitOK
}

// readAppleRequest: only a request of this user, in a folder only this user can write to (as
// brain-mail makes it in its temporary folder), in one of the two languages.
func readAppleRequest(path string) (appleRequest, error) {
	var r appleRequest
	if !filepath.IsAbs(path) {
		return r, errors.New("Anfrage: kein absoluter Pfad")
	}
	for _, p := range []string{path, filepath.Dir(path)} {
		info, err := os.Stat(p)
		if err != nil {
			return r, err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Getuid() || info.Mode().Perm()&0o022 != 0 {
			return r, errors.New("Anfrage: nicht von diesem Benutzer")
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	return checkAppleRequest(data)
}

// checkAppleRequest: a request of brain-mail – a script in one of the two languages or one of the
// fixed kinds (apple_daten_darwin.go), a time limit of at most 5 minutes (also for the resident
// service, apple_dienst_darwin.go). A Brain Setup before 0.25.0 knows no kind and answers
// »Anfrage: unvollständig« (exit 2): brain-mail then takes AppleScript.
func checkAppleRequest(data []byte) (appleRequest, error) {
	var r appleRequest
	if json.Unmarshal(data, &r) != nil {
		return r, errors.New("Anfrage: unvollständig")
	}
	if r.Kind != "" {
		if !appleDataKinds[r.Kind] {
			return r, errors.New("Anfrage: unvollständig")
		}
	} else if (r.Language != "JavaScript" && r.Language != "AppleScript") || r.Script == "" {
		return r, errors.New("Anfrage: unvollständig")
	}
	if r.Timeout < 1 || r.Timeout > 300 {
		r.Timeout = 150
	}
	return r, nil
}

func runAppleScript(r appleRequest) appleAnswer { return runAppleScriptCtx(context.Background(), r) }

// runAppleScriptCtx: ends the script also when ctx ends (the resident service: brain-mail went away).
func runAppleScriptCtx(parent context.Context, r appleRequest) appleAnswer {
	ctx, cancel := context.WithTimeout(parent, time.Duration(r.Timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, osascriptPath, append([]string{"-l", r.Language, "-"}, r.Args...)...)
	cmd.Stdin = strings.NewReader(r.Script)
	cmd.WaitDelay = 500 * time.Millisecond // ended: do not wait for what it left behind
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	a := appleAnswer{Stdout: out.String(), Stderr: errOut.String()}
	if ctx.Err() != nil {
		a.TimedOut = parent.Err() == nil
		if !a.TimedOut {
			a.Exit, a.Stderr = 1, "abgebrochen"
		}
		return a
	}
	if err != nil {
		a.Exit = 1
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			a.Exit = exit.ExitCode()
		}
		if a.Stderr == "" {
			a.Stderr = err.Error()
		}
	}
	return a
}
