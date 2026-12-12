//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mail und Kalender: macOS asks for Mail (Automation) and the calendar in the name of this app,
// and refuses a calendar request when the app's Info.plist has no text for it.
func TestBundleNamesWhyItReadsMailAndCalendar(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "Brain Setup.app")
	if err := writeBundle(bundle, "0.0.0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"NSAppleEventsUsageDescription", "NSCalendarsFullAccessUsageDescription", "NSCalendarsUsageDescription", "NSMicrophoneUsageDescription"} {
		if !strings.Contains(string(data), "<key>"+key+"</key><string>") {
			t.Errorf("Info.plist without %s", key)
		}
	}
}

// After an update the app starts anew through LaunchServices: only then are its osascript
// children Brain Setup's for macOS (measured 2026-12-12).
func TestAppRestartGoesThroughLaunchServices(t *testing.T) {
	e := &env{goos: "darwin", home: t.TempDir()}
	os.MkdirAll(filepath.Join(e.appBundle(), "Contents"), 0o755)
	os.WriteFile(filepath.Join(e.appBundle(), "Contents", "Info.plist"), []byte("<plist/>"), 0o644)
	cmd, wait := e.appRestart(e.cliProgram(), []string{"app", "--replace", "--background"})
	want := []string{"/usr/bin/open", "-n", "-g", "-j", "-a", e.appBundle(), "--args", "app", "--replace", "--background"}
	if !wait || strings.Join(cmd.Args, "|") != strings.Join(want, "|") {
		t.Fatalf("%v %v", cmd.Args, wait)
	}
	// a program outside the bundle (development): directly
	if cmd, wait = e.appRestart("/tmp/brain-setup", []string{"app"}); wait || cmd.Args[0] != "/tmp/brain-setup" {
		t.Fatalf("%v %v", cmd.Args, wait)
	}
	// only the bundle's own program relaunches itself (this test program is not)
	if e.relaunchThroughLaunchServices([]string{"app", "--replace"}) {
		t.Fatal("a program outside the bundle relaunched")
	}
}
