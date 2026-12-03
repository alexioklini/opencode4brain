//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// hideWindow: only Windows opens a console window for a program started from the app.
func hideWindow(cmd *exec.Cmd) {}

func shortPathName(path string) string { return "" }

// holdAgentLock: launchd keeps one update service; nothing to hold here.
func holdAgentLock(wait time.Duration) bool { return true }

// processAlive: a process of that id exists (signal 0 asks without sending anything).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
