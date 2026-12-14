//go:build windows

package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetClassName        = user32.NewProc("GetClassNameW")
	procGetWindowText       = user32.NewProc("GetWindowTextW")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procIsIconic            = user32.NewProc("IsIconic")
	procShowWindow          = user32.NewProc("ShowWindow")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procBringWindowToTop    = user32.NewProc("BringWindowToTop")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procKeybdEvent          = user32.NewProc("keybd_event")
	procGetCurrentThreadID  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentThreadId")
)

func init() { bringToFront = outlookToFront }

// outlookWindow: the top-most visible window of Outlook (class rctrl_renwnd32) whose title starts with
// the subject – the window Display opened (EnumWindows goes from the top of the z-order down).
func outlookWindow(subject string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := procIsWindowVisible.Call(h); v == 0 {
			return 1
		}
		buf := make([]uint16, 512)
		procGetClassName.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if windows.UTF16ToString(buf) != "rctrl_renwnd32" {
			return 1
		}
		procGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if subject == "" || strings.HasPrefix(windows.UTF16ToString(buf), subject) {
			found = h
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

// outlookToFront: Outlook's Activate cannot take the foreground from Brain Agent (Windows' foreground
// lock; win-test, beta 146: the mail lay behind Brain Agent). Attached to the input of the window in
// front, this process may hand it on; an Alt press is the last resort, as Windows lets the process of
// the latest input set the foreground.
func outlookToFront(subject string) {
	var h uintptr
	for i := 0; i < 20 && h == 0; i++ { // Display returns before the window is drawn
		if h = outlookWindow(subject); h == 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if h == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
		procShowWindow.Call(h, 9) // SW_RESTORE
	}
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == h {
		return
	}
	fgThread, _, _ := procGetWindowThreadPID.Call(fg, 0)
	me, _, _ := procGetCurrentThreadID.Call()
	if fgThread != 0 && fgThread != me {
		procAttachThreadInput.Call(me, fgThread, 1)
		procBringWindowToTop.Call(h)
		procSetForegroundWindow.Call(h)
		procAttachThreadInput.Call(me, fgThread, 0)
	}
	if now, _, _ := procGetForegroundWindow.Call(); now != h {
		const vkMenu, keyUp = 0x12, 0x2
		procKeybdEvent.Call(vkMenu, 0, 0, 0)
		procKeybdEvent.Call(vkMenu, 0, keyUp, 0)
		procSetForegroundWindow.Call(h)
	}
}
