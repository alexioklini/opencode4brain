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

// shortPathName: the 8.3 form of a path (no spaces), "" when the volume has none.
func shortPathName(path string) string {
	long, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 520)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
