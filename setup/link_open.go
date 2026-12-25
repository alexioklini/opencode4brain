package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// openTarget: what goes to the system's opener. Windows' url.dll takes a file:// address with
// %20 or %C3%A4 (»Anhänge«) as a file that is not there and opens nothing (win-test Beta 253); the
// plain path opens the file with its program. Only such an encoded address of an existing FILE is
// turned into its path: folders go on as they came – the app opens them as »file://C:/…«, which
// url.dll shows in the Explorer, and as a path it opened nothing (stable 107, 2026-12-21).
func openTarget(address string, windows bool) string {
	if !windows || !strings.HasPrefix(strings.ToLower(address), "file:") || !strings.Contains(address, "%") {
		return address
	}
	path := fileURLPath(address)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return address
}

var errLinkGone = errors.New("Diese Datei wurde nicht gefunden.")

// linkGone: a link to a file that is no longer there – said instead of a click that does nothing.
// Any other trouble with the path is the system's to report, and so is a share (it may only be
// away at the moment, and asking it can take long).
func linkGone(address string) error {
	if !strings.HasPrefix(strings.ToLower(address), "file:") {
		return nil
	}
	path := fileURLPath(address)
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
		return nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return errLinkGone
	}
	return nil
}

// notOpened: the system refused the address. On a Mac without a program for the file (a .msg without
// Outlook) nothing at all was seen; Windows shows its own choice of programs.
func notOpened(address string) string {
	if !strings.HasPrefix(strings.ToLower(address), "file:") {
		return "Der Link ließ sich nicht öffnen."
	}
	if ext := filepath.Ext(fileURLPath(address)); ext != "" {
		return "Die Datei ließ sich nicht öffnen. Vielleicht fehlt ein Programm für " + ext + "-Dateien."
	}
	return "Die Datei ließ sich nicht öffnen."
}
