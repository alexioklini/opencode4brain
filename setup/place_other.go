//go:build !darwin

package main

import (
	"errors"
	"os/exec"
)

func makeBundle(bundle, program, v string) error { return errors.New("nur auf macOS") }

// appRestart: the app anew after an update (place_darwin.go: through LaunchServices).
func (e *env) appRestart(program string, args []string) (cmd *exec.Cmd, wait bool) {
	return exec.Command(program, args...), false
}

func (e *env) relaunchThroughLaunchServices(args []string) bool { return false }

// keepSignature: only macOS signs the app (signing_darwin.go).
func (e *env) keepSignature(m *manifest, set *settings) {}
