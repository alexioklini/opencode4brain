//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console program started from the app (powershell, opencode, tasklist)
// from flashing a window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
