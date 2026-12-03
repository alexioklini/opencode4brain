//go:build !windows

package main

import (
	"os"
	"testing"
)

// Started from Finder or with open, the input is /dev/null: that is no terminal, so the app
// starts instead of the help.
func TestDevNullIsNoTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	saved := os.Stdin
	os.Stdin = null
	defer func() { os.Stdin = saved }()
	if stdinIsTerminal() {
		t.Fatal("/dev/null counts as a terminal")
	}
}
