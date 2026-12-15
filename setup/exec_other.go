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

// ownGroup puts a program into a process group of its own, so that killGroup ends it together
// with whatever it started (faehigkeiten_events.go).
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) != nil {
		cmd.Process.Kill()
	}
}

// detach: a program the app starts that is to outlive the call, in a group of its own.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
