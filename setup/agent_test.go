package main

// The update service against a device in a temporary folder: it brings a new state in only
// after a pause of the chats, takes a failed update back and does not try it again, and
// runs an update the router forces even while a chat runs.

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// agentManifest: a CLI version, a plugin tag, and the router for reports and commands.
func (d *device) agentManifest(serial int, cli, tag, router string) {
	d.publish(serial, fmt.Sprintf(`"opencode": {"version": %q, "files": {%q: %s}},
"config": {
  "plugins": [{"package": "git+https://example.org/pii.git#%s", "options": {"userKey": "{file:nutzer.key}"}}],
  "credentials": [{"file": "nutzer.key", "label": "Nutzerschlüssel", "secret": true}]
},
"report": {"urlFile": "llmrouter.url", "path": "/v1/devices/report", "keyFile": "nutzer.key"}`,
		cli, platformKey(), d.cli(cli), tag))
	d.write(router+"\n", ".config", "opencode", "llmrouter.url")
}

// lastChat makes the newest chat be `ago` old.
func (d *device) lastChat(ago time.Duration) {
	d.write(fmt.Sprintf(`{"data":[{"id":"ses_1","time":{"created":1,"updated":%d}}]}`, time.Now().Add(-ago).UnixMilli()), "fake", "sessions")
}

func (d *device) agent() *agent {
	e := d.env()
	e.gui = true
	return &agent{e: e, nextCheck: time.Now()}
}

// A router that hands out one command and keeps what the device answers.
type fakeRouter struct {
	*httptest.Server
	mu      sync.Mutex
	command string
	acks    []string
}

func newFakeRouter(t *testing.T) *fakeRouter {
	f := &fakeRouter{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/v1/devices/command" && r.Method == "GET":
			if f.command == "" {
				fmt.Fprint(w, `{"command":null}`)
			} else {
				fmt.Fprintf(w, `{"command":%s}`, f.command)
			}
		case r.URL.Path == "/v1/devices/command":
			body, _ := io.ReadAll(r.Body)
			f.acks = append(f.acks, string(body))
			fmt.Fprint(w, `{"ok":true}`)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (d *device) setUp(router string) {
	d.t.Helper()
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.agentManifest(1, "2.4.3", "v1", router)
	d.expect(d.run("update"), exitOK)
}

func TestAgentWaitsForAPauseOfTheChats(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	a := d.agent()

	// A chat a minute ago: the update waits and the user is told.
	d.lastChat(time.Minute)
	a.check()
	if a.info.State != "waiting" || !strings.Contains(a.info.Text, "der letzte Chat war vor 1 Minute") {
		t.Fatalf("recent chat: %s: %s", a.info.State, a.info.Text)
	}
	if a.info.Notice == nil || a.info.Notice.Kind != "available" || a.info.Notice.Title != "Neue Version vorhanden" {
		t.Fatalf("notice: %+v", a.info.Notice)
	}
	if !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.3") {
		t.Fatal("updated during a chat")
	}
	if a.nextCheck.Sub(time.Now()) < agentCheckEvery-time.Minute {
		t.Errorf("next check %s", a.nextCheck)
	}

	// A chat running now, however old the last one.
	d.lastChat(time.Hour)
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a.check()
	if a.info.State != "waiting" || !strings.Contains(a.info.Text, "es läuft gerade ein Chat") {
		t.Fatalf("running chat: %s: %s", a.info.State, a.info.Text)
	}

	// Quiet for more than five minutes: in it goes.
	d.write(`{"data":{}}`, "fake", "active")
	d.lastChat(6 * time.Minute)
	a.check()
	if a.info.State != "updated" || !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.4") ||
		!strings.Contains(d.read(".config", "opencode", "opencode.json"), "pii.git#v2") {
		t.Fatalf("update after the pause: %s: %s\n%s", a.info.State, a.info.Text, d.read(".brain-setup", "log.txt"))
	}
	if a.info.Notice == nil || a.info.Notice.Kind != "updated" {
		t.Errorf("notice after the update: %+v", a.info.Notice)
	}
	// What the window and »brain-setup status« read.
	if got := d.env().readAgent(); got == nil || got.State != "updated" {
		t.Errorf("agent.json: %+v", got)
	}
	a.check()
	if a.info.State != "current" {
		t.Errorf("after the update: %s: %s", a.info.State, a.info.Text)
	}
}

func TestAgentTakesAFailedUpdateBackAndDoesNotRetry(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	before := d.read(".config", "opencode", "opencode.json")
	d.agentManifest(2, "2.4.4", "bad2", "http://127.0.0.1:9")
	d.lastChat(time.Hour)
	a := d.agent()
	a.check()
	if a.info.State != "failed" || a.info.Notice == nil || a.info.Notice.Kind != "failed" {
		t.Fatalf("failed update: %s: %s", a.info.State, a.info.Text)
	}
	if got := d.read(".opencode", "bin", "opencode"); !strings.Contains(got, "v2.4.3") {
		t.Error("the CLI was not taken back")
	}
	if got := d.read(".config", "opencode", "opencode.json"); got != before {
		t.Errorf("the configuration was not taken back:\n%s", got)
	}
	st := d.env().loadState()
	if st.FailedSerial != 2 || st.FailedReason == "" {
		t.Errorf("failure not remembered: %+v", st)
	}
	s := collectStatus(d.env(), false)
	if s.Failed == nil || s.Overall != "problem" || !strings.Contains(strings.Join(s.problemList(), "\n"), "Update auf Stand 2 gescheitert") {
		t.Errorf("status: %s %+v", s.Overall, s.problemList())
	}

	// The next turn does not try again.
	d.write("", "fake", "calls")
	a.check()
	if a.info.State != "failed" || strings.Contains(d.read("fake", "calls"), "service restart") {
		t.Fatalf("tried again: %s\n%s", a.info.State, d.read("fake", "calls"))
	}

	// A newer state is tried; it works and the failure is forgotten.
	d.agentManifest(3, "2.4.4", "v3", "http://127.0.0.1:9")
	a.check()
	if a.info.State != "updated" || d.env().loadState().FailedSerial != 0 {
		t.Fatalf("newer state: %s: %s", a.info.State, a.info.Text)
	}
}

func TestRouterForcesAnUpdateDuringAChat(t *testing.T) {
	d := newDevice(t)
	f := newFakeRouter(t)
	d.setUp(f.URL)
	st := d.env().loadState()
	st.DeviceID = "geraet1"
	d.env().saveState(st)
	d.agentManifest(2, "2.4.4", "v2", f.URL)
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a := d.agent()
	a.check()
	if a.info.State != "waiting" {
		t.Fatalf("before the command: %s", a.info.State)
	}

	// Five minutes of lead time: the user is told, nothing happens yet.
	f.mu.Lock()
	f.command = `{"id":"c1","kind":"update","grace_seconds":300,"message":"Bitte speichern."}`
	f.mu.Unlock()
	a.turn()
	if a.info.State != "forced" || a.info.Forced == nil || a.info.Notice == nil || a.info.Notice.Kind != "forced" ||
		!strings.Contains(a.info.Notice.Message, "bitte alle Arbeiten beenden") || !strings.Contains(a.info.Notice.Message, "Bitte speichern.") {
		t.Fatalf("forced: %s %+v %+v", a.info.State, a.info.Forced, a.info.Notice)
	}
	if !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.3") {
		t.Fatal("updated before the lead time ran out")
	}
	// The same command again is not taken twice.
	a.nextCmd = time.Time{}
	a.turn()

	// The lead time is over: in it goes, running chat or not.
	a.info.Forced.Deadline = time.Now().Add(-time.Second).Format(time.RFC3339)
	a.turn()
	if a.info.State != "updated" || !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.4") {
		t.Fatalf("forced update: %s: %s", a.info.State, a.info.Text)
	}
	f.mu.Lock()
	acks := strings.Join(f.acks, "\n")
	f.mu.Unlock()
	if strings.Count(acks, `"state":"accepted"`) != 1 || !strings.Contains(acks, `"state":"done"`) || !strings.Contains(acks, `"device_id":"geraet1"`) {
		t.Errorf("acks:\n%s", acks)
	}

	// Already at the state: nobody is bothered. The command is asked again for a while (the
	// manifest may still be GitHub's old copy), then answered as current.
	f.mu.Lock()
	f.command, f.acks = `{"id":"c2","kind":"update","grace_seconds":0}`, nil
	f.mu.Unlock()
	a.nextCmd = time.Time{}
	a.turn()
	f.mu.Lock()
	acks = strings.Join(f.acks, "\n")
	f.mu.Unlock()
	if a.info.Forced != nil || strings.Contains(acks, `"state":"current"`) {
		t.Errorf("answered at once although a newer state may still come: %+v\n%s", a.info.Forced, acks)
	}
	a.commandSeen["c2"] = time.Now().Add(-forcedPatience - time.Second)
	a.nextCmd = time.Time{}
	a.turn()
	f.mu.Lock()
	acks = strings.Join(f.acks, "\n")
	f.mu.Unlock()
	if a.info.Forced != nil || !strings.Contains(acks, `"state":"current"`) {
		t.Errorf("command when current: %+v\n%s", a.info.Forced, acks)
	}
}

// A new state that changes nothing here (only brain-setup itself was new, and it restarted) is
// still written down as the device's state.
func TestStateIsWrittenDownWhenNothingIsLeft(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	d.agentManifest(2, "2.4.3", "v1", "http://127.0.0.1:9") // same contents, next state
	a := d.agent()
	a.check()
	if st := d.env().loadState(); st.Serial != 2 || a.info.State != "current" {
		t.Errorf("state %d, service %s: %s", st.Serial, a.info.State, a.info.Text)
	}
}
