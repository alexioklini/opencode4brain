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
