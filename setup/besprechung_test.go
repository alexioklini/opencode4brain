package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteMeeting(t *testing.T) {
	dir := t.TempDir()
	from := time.Date(2026, 12, 15, 14, 5, 0, 0, time.Local)
	lines := []meetingLine{{Who: "Andere", At: 7, Text: "Guten Tag."}, {Who: "Ich", At: 75, Text: "Hallo."}}
	file, err := writeMeeting(dir, "Besprechung 15.12.2026, 14:05", from, from.Add(42*time.Minute), lines)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(file) != "2026-12-15 14.05 Besprechung.md" || filepath.Base(filepath.Dir(file)) != "Besprechungen" {
		t.Fatalf("file %s", file)
	}
	data, _ := os.ReadFile(file)
	for _, want := range []string{"# Besprechung 15.12.2026, 14:05", "14:05–14:47 (42 Minuten)", "**Andere** · 00:07\nGuten Tag.", "**Ich** · 01:15\nHallo."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %q in\n%s", want, data)
		}
	}
	// A second one in the same minute does not overwrite the first.
	second, _ := writeMeeting(dir, "x", from, from, lines)
	if second == file || filepath.Base(second) != "2026-12-15 14.05 Besprechung 2.md" {
		t.Fatalf("second %s", second)
	}
	if p := meetingPrompt(file, from); !strings.Contains(p, file) || !strings.Contains(p, "15.12.2026, 14:05") {
		t.Fatalf("prompt %s", p)
	}
}

func TestHexSettingsNothingVisible(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		e := &env{goos: goos, base: "/b"}
		got := map[string]string{}
		for _, s := range e.hexSettings() {
			got[s[0]] = s[1]
		}
		for k, v := range map[string]string{"sound_effects": "off", "meetings.default_policy": "never_offer", "meetings.summaries": "off",
			"indicator_position": "hidden", "meetings.show_recording_indicator": "off", "paste_last_hotkey": "none"} {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", goos, k, got[k], v)
			}
		}
		// Hex refuses "none" for the dictation shortcut: a chord nobody presses.
		if !strings.Contains(got["dictation_hotkey"], "+f19") {
			t.Errorf("%s: dictation_hotkey %q", goos, got["dictation_hotkey"])
		}
		if goos == "windows" && got["enable_on_launch"] != "off" || goos == "darwin" && got["labs.hide_menu_bar_icon"] != "on" {
			t.Errorf("%s: %v", goos, got)
		}
		if !strings.HasPrefix(got["meetings.output_folder"], e.hexDir()) {
			t.Errorf("%s: meetings in %q", goos, got["meetings.output_folder"])
		}
	}
}
