package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// asBeta: the channel beta gets the stable one's manifest under its name.
func (d *device) asBeta() {
	d.t.Helper()
	data, err := os.ReadFile(filepath.Join(d.source, "stable.json"))
	if err != nil {
		d.t.Fatal(err)
	}
	text := strings.Replace(string(data), `"channel": "stable"`, `"channel": "beta"`, 1)
	os.WriteFile(filepath.Join(d.source, "beta.json"), []byte(text), 0o644)
	os.WriteFile(filepath.Join(d.source, "beta.json.sig"), []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(d.key, []byte(text)))), 0o644)
}

// toBeta: the device follows the channel beta.
func (d *device) toBeta() {
	d.t.Helper()
	d.asBeta()
	e := d.env()
	s := e.loadSettings()
	s.Channel = "beta"
	e.saveSettings(s)
}

func TestAgentPaceByChannel(t *testing.T) {
	st, beta := paceFor("stable"), paceFor("beta")
	if st.check != 2*time.Minute || st.spread != agentSpread || st.announce != 5*time.Minute || st.first != 2*time.Minute || st.quick {
		t.Errorf("stable changed: %+v", st)
	}
	if beta.check > 15*time.Second || beta.tick > 5*time.Second || beta.spread != 0 || beta.announce > 30*time.Second || beta.retryWait > 5*time.Second {
		t.Errorf("beta: %+v", beta)
	}
	// A new state within 30 s: the longest wait is one check interval plus one tick.
	if beta.check+beta.tick > 30*time.Second {
		t.Errorf("beta too slow: %+v", beta)
	}
}

// On beta a new state goes in at once, whatever the device's place in the spread; with a chat the
// warning is 30 s. On stable the same device waits for its minute.
func TestAgentBetaTakesANewStateAtOnce(t *testing.T) {
	defer func(s time.Duration) { agentSpread = s }(agentSpread)
	agentSpread = 10 * time.Minute
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	st := d.env().loadState()
	for st.DeviceID = "g"; spreadOffset(st.DeviceID, agentSpread) < time.Minute; st.DeviceID += "g" {
	}
	d.env().saveState(st)

	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	a := d.agent()
	a.check()
	if a.info.State != "waiting" {
		t.Fatalf("stable waits for its minute: %s: %s", a.info.State, a.info.Text)
	}

	d.agentManifest(3, "2.4.4", "v3", "http://127.0.0.1:9")
	d.toBeta()
	a = d.agent()
	a.check()
	if a.info.State != "updated" || !a.nextCheck.Before(time.Now().Add(16*time.Second)) {
		t.Fatalf("beta at once: %s: %s, next %s", a.info.State, a.info.Text, a.nextCheck)
	}
	// Unchanged: the next turns only fetch the manifest.
	a.check()
	if a.info.State != "current" {
		t.Fatalf("current: %s: %s", a.info.State, a.info.Text)
	}
	at := a.fullAt
	a.check()
	if !a.fullAt.Equal(at) {
		t.Error("an unchanged manifest was compared again at once")
	}

	// A chat runs: warned 30 s ahead, not 5 minutes.
	d.agentManifest(4, "2.4.4", "v4", "http://127.0.0.1:9")
	d.toBeta()
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a.check()
	if a.info.Forced == nil {
		t.Fatalf("announced: %s: %s", a.info.State, a.info.Text)
	}
	if deadline, _ := time.Parse(time.RFC3339, a.info.Forced.Deadline); deadline.Sub(time.Now()) > 31*time.Second {
		t.Errorf("beta warning %s", a.info.Forced.Deadline)
	}
}

// After a restart for a new version the service goes on at once, also when the system starts it
// anew without --replace (macOS: launchd).
func TestAgentGoesOnAtOnceAfterItsRestart(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	e := d.env()
	e.triggerAgent()
	if !exists(e.agentTrigger()) {
		t.Fatal("no trigger")
	}
	a := &agent{e: e}
	a.turn()
	if exists(e.agentTrigger()) || a.info.CheckedAt == "" {
		t.Fatalf("the trigger was not taken: %+v", a.info)
	}
}
