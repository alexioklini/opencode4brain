package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Stable 5 → beta 40 → back to stable 5 (which one state number alone would refuse) → beta again; an
// older state of a channel the device already had newer stays refused.
func TestSwitchChannel(t *testing.T) {
	t.Setenv(adminKeyEnv, testAdminKey)
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	d.lastChat(time.Hour)
	d.agentManifest(5, "2.4.3", "v5", "http://127.0.0.1:9")
	d.expect(d.run("update"), exitOK)
	beta := func(serial int, tag string) {
		stable, _ := os.ReadFile(filepath.Join(d.source, "stable.json"))
		sig, _ := os.ReadFile(filepath.Join(d.source, "stable.json.sig"))
		d.agentManifest(serial, "2.4.4", tag, "http://127.0.0.1:9")
		d.asBeta()
		os.WriteFile(filepath.Join(d.source, "stable.json"), stable, 0o644)
		os.WriteFile(filepath.Join(d.source, "stable.json.sig"), sig, 0o644)
	}
	is := func(channel string, serial int64, tag string) {
		t.Helper()
		set, st := d.env().loadSettings(), d.env().loadState()
		conf := d.read(".config", "opencode", "opencode.json")
		if set.Channel != channel || st.Serial != serial || !strings.Contains(conf, "#"+tag) {
			t.Fatalf("%s %d, want %s %d with %s\n%s", set.Channel, st.Serial, channel, serial, tag, d.out.String())
		}
	}
	is("stable", 5, "v5")
	d.expect(d.run("channel", "beta"), exitProblem) // there is none yet: nothing changes
	is("stable", 5, "v5")
	d.expect(d.run("channel", "nightly"), exitProblem)
	beta(40, "v40")
	d.expect(d.run("channel", "beta"), exitOK)
	is("beta", 40, "v40")
	d.expect(d.run("channel", "stable"), exitOK)
	is("stable", 5, "v5")
	if got := d.read(".opencode", "bin", "opencode"); !strings.Contains(got, "v2.4.3") {
		t.Error("the CLI of stable did not come back")
	}
	beta(39, "v39") // older than what this device had of beta
	d.expect(d.run("channel", "beta"), exitProblem)
	is("stable", 5, "v5")
	beta(41, "v41")
	d.expect(d.run("install", "--channel", "beta"), exitOK)
	is("beta", 41, "v41")
	// the admin key is needed
	t.Setenv(adminKeyEnv, "falsch")
	d.expect(d.run("channel", "stable"), exitProblem)
	is("beta", 41, "v41")
}

// The new version a run at the terminal starts keeps the terminal; from the app it stays hidden.
func TestSuccessorKeepsTheTerminal(t *testing.T) {
	for _, c := range []struct{ gui, interactive, hidden bool }{{false, true, false}, {true, false, true}, {true, true, true}, {false, false, true}} {
		if got := hideSuccessor(&env{gui: c.gui, interactive: c.interactive}); got != c.hidden {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
