//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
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

var agentMutex windows.Handle

// holdAgentLock: one update service per user. The named mutex is held for the life of the
// process; a successor (--replace) waits for the old one to let go. false: another one runs.
func holdAgentLock(wait time.Duration) bool {
	name, _ := windows.UTF16PtrFromString(`Local\brain-setup-update-service`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil && h == 0 {
		return true // no lock to be had: as before
	}
	ev, _ := windows.WaitForSingleObject(h, uint32(wait/time.Millisecond))
	if ev == windows.WAIT_OBJECT_0 || ev == windows.WAIT_ABANDONED {
		agentMutex = h
		return true
	}
	windows.CloseHandle(h)
	return false
}

// processAlive: a process of that id still runs.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

// ownGroup: nothing to prepare here; killGroup ends the program together with whatever it
// started (faehigkeiten_events.go).
func ownGroup(cmd *exec.Cmd) {}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hideWindow(kill)
	kill.Run()
	cmd.Process.Kill()
}

// detach: a program the app starts that is to outlive the call (Hex), without a window.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
}
