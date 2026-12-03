//go:build !windows

package main

import "os/exec"

// hideWindow: only Windows opens a console window for a program started from the app.
func hideWindow(cmd *exec.Cmd) {}

func shortPathName(path string) string { return "" }
