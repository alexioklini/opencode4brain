//go:build windows

package main

import (
	"os"
	"syscall"
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

// hideInput stops the console from showing what is typed; the returned function shows it again.
func hideInput() (func(), bool) {
	const echoInput = 0x0004
	handle := syscall.Handle(os.Stdin.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(handle, &mode); err != nil {
		return nil, false
	}
	if r, _, _ := setConsoleMode.Call(uintptr(handle), uintptr(mode&^echoInput)); r == 0 {
		return nil, false
	}
	return func() { setConsoleMode.Call(uintptr(handle), uintptr(mode)) }, true
}

// stdinIsTerminal says whether someone can type in a console.
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
