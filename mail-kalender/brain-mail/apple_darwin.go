//go:build darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// osascriptTimeout: longer than the 2 minutes macOS gives an Apple event, so Mail's own
// time-out (-1712) is what the user hears about.
const osascriptTimeout = 150 * time.Second

func newApple() (Source, error) {
	return &apple{run: osascript}, nil
}

// osascript runs a script given on stdin; its arguments go to the run handler.
// osascript is part of every macOS – no Python, nothing to install.
func osascript(language, script string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), osascriptTimeout)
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
