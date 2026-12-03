//go:build !windows

package main

import (
	"os/exec"
	"time"
)

// hideWindow: only Windows opens a console window for a program started from the app.
func hideWindow(cmd *exec.Cmd) {}

func shortPathName(path string) string { return "" }

// holdAgentLock: launchd keeps one update service; nothing to hold here.
func holdAgentLock(wait time.Duration) bool { return true }
