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

// Hex discards a recording in which nobody spoke: the window said »Mitschrift wird erstellt …« for
// 30 minutes and took no new recording (both VMs, Beta 310).
func TestAwaitMeeting(t *testing.T) {
	type step struct {
		status string
		fails  bool
		idle   bool
	}
	gone, quiet, busy := step{status: meetingGone, idle: true}, step{fails: true, idle: true}, step{status: "transcribing"}
	for name, c := range map[string]struct {
		steps []step
		want  string
		asked int
	}{
		"nobody spoke":              {[]step{busy, gone, gone, gone}, meetingGone, 4},
		"complete":                  {[]step{busy, busy, {status: "complete"}}, "complete", 3},
		"failed":                    {[]step{{status: "failed"}}, "failed", 1},
		"missing, Hex still at it":  {[]step{{status: meetingGone}, {status: meetingGone}, {status: meetingGone}, {status: meetingGone}, {status: "complete"}}, "complete", 5},
		"the list does not answer":  {[]step{quiet, quiet, quiet, quiet, {status: "complete"}}, "complete", 5},
		"missing only now and then": {[]step{gone, gone, quiet, gone, gone, busy, {status: "complete"}}, "complete", 7},
		"never settles":             {[]step{{status: meetingGone}, quiet, {status: meetingGone}}, "", 3},
	} {
		n := 0
		got := awaitMeeting(len(c.steps), func() { n++ }, func() (string, error) {
			if c.steps[n].fails {
				return "", errHexNotRunning
			}
			return c.steps[n].status, nil
		}, func() bool { return c.steps[n].idle })
		asked := n
		if got == "complete" || got == "failed" || got == meetingGone {
			asked++
		}
		if got != c.want || asked != c.asked {
			t.Errorf("%s: %q after %d, want %q after %d", name, got, asked, c.want, c.asked)
		}
	}
}

// After a meeting Hex is started anew once the old one has ended, and again when the new one did not
// come up (win-test, Beta 312).
func TestStartAgain(t *testing.T) {
	// what answers at each look: o the old Hex, - nothing, n the new one
	for name, c := range map[string]struct {
		looks  string
		starts int
		ok     bool
	}{
		"ends, comes up":           {"oo-n", 1, true},
		"comes up slowly":          {"o----n", 1, true},
		"the first start was lost": {"o------n", 2, true},
		"the old one stays":        {"oooooooo", 0, false},
		"never comes up":           {"-----------", 3, false},
	} {
		n, starts := 0, 0
		ok := startAgain(len(c.looks), func() { n++ }, func() bool { return c.looks[n] == '-' }, func() error { starts++; return nil })
		if starts != c.starts || ok != c.ok {
			t.Errorf("%s: started %d times, %v; want %d, %v", name, starts, ok, c.starts, c.ok)
		}
	}
}
