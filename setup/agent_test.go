package main

// The update service against a device in a temporary folder: it brings a new state in only
// after a pause of the chats, takes a failed update back and does not try it again, and
// runs an update the router forces even while a chat runs.

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestAgentAnnouncesAnUpdateDuringAChatAndResumesIt(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	a := d.agent()

	// A chat runs: the users are told when the update comes; nothing happens yet.
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a.check()
	if a.info.State != "forced" || a.info.Forced == nil || a.info.Forced.ID != "" {
		t.Fatalf("announced: %s: %s %+v", a.info.State, a.info.Text, a.info.Forced)
	}
	if n := a.info.Notice; n == nil || n.Kind != "forced" || !strings.Contains(n.Title, "bitte Arbeit beenden") ||
		!strings.Contains(n.Message, "startet um") {
		t.Fatalf("notice: %+v", a.info.Notice)
	}
	if deadline, _ := time.Parse(time.RFC3339, a.info.Forced.Deadline); deadline.Sub(time.Now()) < agentAnnounce-time.Minute {
		t.Errorf("deadline %s", a.info.Forced.Deadline)
	}
	a.turn()
	if !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.3") {
		t.Fatal("updated before the announced time")
	}

	// The time is up: the chat is interrupted, the update runs, the chat is told to go on.
	d.write("", "fake", "calls")
	a.info.Forced.Deadline = time.Now().Add(-time.Second).Format(time.RFC3339)
	a.turn()
	calls := d.read("fake", "calls")
	if a.info.State != "updated" || !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.4") {
		t.Fatalf("update after the announcement: %s: %s\n%s", a.info.State, a.info.Text, d.read(".brain-setup", "log.txt"))
	}
	interrupt, restart, prompt := strings.Index(calls, "session.interrupt --param sessionID=ses_1"),
		strings.Index(calls, "service restart"), strings.LastIndex(calls, "session.prompt --param sessionID=ses_1")
	if interrupt < 0 || restart < interrupt || prompt < restart || len(a.info.Resume) != 0 {
		t.Fatalf("interrupt, restart, resume in this order:\n%s", calls)
	}

	// No chat running: a new state goes in at once.
	d.write(`{"data":{}}`, "fake", "active")
	d.agentManifest(3, "2.4.4", "v3", "http://127.0.0.1:9")
	d.write("", "fake", "calls")
	a.check()
	if a.info.State != "updated" || strings.Contains(d.read("fake", "calls"), "session.interrupt") {
		t.Fatalf("without a chat: %s: %s", a.info.State, a.info.Text)
	}
	// An announced update goes earlier once the chats are over.
	d.agentManifest(4, "2.4.4", "v4", "http://127.0.0.1:9")
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a.check()
	d.write(`{"data":{}}`, "fake", "active")
	a.nextCmd = time.Time{}
	a.turn()
	if a.info.State != "updated" {
		t.Fatalf("after the chat ended: %s: %s", a.info.State, a.info.Text)
	}
	if got := d.env().readAgent(); got == nil || got.State != "updated" {
		t.Errorf("agent.json: %+v", got)
	}
}

func TestAgentSpreadsANewStateOverTheDevices(t *testing.T) {
	defer func(s time.Duration) { agentSpread = s }(agentSpread)
	agentSpread = 10 * time.Minute
	if spreadOffset("", agentSpread) != 0 || spreadOffset("a", 0) != 0 {
		t.Error("no id, no span: no wait")
	}
	seen := map[time.Duration]bool{}
	for i := 0; i < 70; i++ {
		o := spreadOffset(fmt.Sprintf("geraet-%d", i), agentSpread)
		if o < 0 || o >= agentSpread || o != spreadOffset(fmt.Sprintf("geraet-%d", i), agentSpread) {
			t.Fatalf("offset %s", o)
		}
		seen[o/time.Minute] = true
	}
	if len(seen) < 8 {
		t.Errorf("70 devices in only %d minutes", len(seen))
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	st := d.env().loadState()
	for st.DeviceID = "g"; spreadOffset(st.DeviceID, agentSpread) < time.Minute; st.DeviceID += "g" {
	}
	d.env().saveState(st)
	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	a := d.agent()
	a.check()
	if a.info.State != "waiting" || !strings.Contains(a.info.Text, "wird um") || a.info.SeenSerial != 2 {
		t.Fatalf("its own minute: %s: %s", a.info.State, a.info.Text)
	}
	a.info.SeenAt = time.Now().Add(-agentSpread).Format(time.RFC3339)
	a.check()
	if a.info.State != "updated" {
		t.Fatalf("after its minute: %s: %s", a.info.State, a.info.Text)
	}
}

func TestAgentTakesAFailedUpdateBackAndDoesNotRetry(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	before := d.read(".config", "opencode", "opencode.json")
	d.agentManifest(2, "2.4.4", "bad2", "http://127.0.0.1:9")
	d.lastChat(time.Hour)
	a := d.agent()
	// A failure may pass (a download broke off): taken back and tried again later, quietly.
	for try := 1; try < agentRetries; try++ {
		a.check()
		if a.info.State != "waiting" || !strings.Contains(a.info.Text, "neuer Versuch") || d.env().loadState().FailedSerial != 0 {
			t.Fatalf("attempt %d: %s: %s", try, a.info.State, a.info.Text)
		}
		if got := d.read(".opencode", "bin", "opencode"); !strings.Contains(got, "v2.4.3") {
			t.Fatalf("attempt %d: the CLI was not taken back", try)
		}
		a.check() // before the time of the next attempt: nothing
		if a.info.State != "waiting" || a.info.Tries != try {
			t.Fatalf("waited not: %s %d", a.info.State, a.info.Tries)
		}
		a.info.RetryAt = time.Now().Add(-time.Second).Format(time.RFC3339)
	}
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
	if a.info.State != "forced" || a.info.Forced == nil || a.info.Forced.ID != "" {
		t.Fatalf("before the command (announced by the device): %s %+v", a.info.State, a.info.Forced)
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

// An answer the router did not get is sent again; an order the device took but never finished
// (a crash, a power loss) runs again; a current device answers at once on a fresh manifest.
func TestForcedUpdatesAreNeverLeftOpen(t *testing.T) {
	d := newDevice(t)
	f := newFakeRouter(t)
	d.setUp(f.URL)
	st := d.env().loadState()
	st.DeviceID, st.LastCommand = "geraet1", "c1"
	d.env().saveState(st)
	a := d.agent()
	a.info.LastAck = &agentAck{ID: "c0", State: "done", Detail: "Stand 1 eingespielt", Unsent: true}
	f.mu.Lock()
	f.command = `{"id":"c1","kind":"update","grace_seconds":0}`
	f.mu.Unlock()
	a.nextCmd = time.Time{}
	a.info.LastAck = &agentAck{ID: "c1", State: "accepted", Unsent: true}
	a.turn()
	f.mu.Lock()
	acks := strings.Join(f.acks, "\n")
	f.mu.Unlock()
	if !strings.Contains(acks, `"id":"c1"`) || a.info.LastAck.Unsent {
		t.Fatalf("the lost answer was not sent again: %s", acks)
	}
	// The order was taken (accepted) but the run never ended: it runs now.
	if a.info.State != "updated" && a.info.Forced == nil {
		t.Fatalf("the cut-off order: %s %+v", a.info.State, a.info.Forced)
	}
	f.mu.Lock()
	acks = strings.Join(f.acks, "\n")
	f.mu.Unlock()
	if !strings.Contains(acks, `"state":"done"`) && !strings.Contains(acks, `"state":"current"`) {
		t.Errorf("the cut-off order ended without an answer: %s", acks)
	}
}

// »Aktualisieren« in the window without the admin key: the wish makes the service update at once –
// also with automatic updates off and before this device's minute; a running chat is announced,
// or with »Trotzdem jetzt« stopped and resumed; an old wish is dropped.
func TestUserAsksForAnUpdateWithoutAdminKey(t *testing.T) {
	defer func(s time.Duration) { agentSpread = s }(agentSpread)
	agentSpread = 10 * time.Minute
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	e := d.env()
	st := e.loadState()
	for st.DeviceID = "g"; spreadOffset(st.DeviceID, agentSpread) < time.Minute; st.DeviceID += "g" {
	}
	e.saveState(st)
	set := e.loadSettings()
	off := false
	set.AutoUpdate = &off
	e.saveSettings(set)
	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	a := d.agent()
	a.check()
	if a.info.State != "available" {
		t.Fatalf("automatic off: %s: %s", a.info.State, a.info.Text)
	}
	// an old wish does nothing
	writeAtomic(e.updateWishFile(), []byte(`{"at":"`+time.Now().Add(-2*time.Hour).Format(time.RFC3339)+`"}`), 0o600)
	a.check()
	if a.info.State != "available" || exists(e.updateWishFile()) {
		t.Fatalf("old wish: %s", a.info.State)
	}
	// a chat runs: announced, not stopped
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	if err := e.requestUpdate(false); err != nil {
		t.Fatal(err)
	}
	a.check()
	if a.info.State != "forced" || strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.4") {
		t.Fatalf("with a chat: %s: %s", a.info.State, a.info.Text)
	}
	// »Trotzdem jetzt«: stopped, updated, resumed
	d.write("", "fake", "calls")
	e.requestUpdate(true)
	a.check()
	if a.info.State != "updated" || !strings.Contains(d.read(".opencode", "bin", "opencode"), "v2.4.4") {
		t.Fatalf("forced by the user: %s: %s\n%s", a.info.State, a.info.Text, d.read(".brain-setup", "log.txt"))
	}
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "session.interrupt --param sessionID=ses_1") {
		t.Errorf("chat not stopped: %s", calls)
	}
	// no chat, before its minute: at once
	d.write(`{"data":{}}`, "fake", "active")
	d.agentManifest(3, "2.4.4", "v3", "http://127.0.0.1:9")
	e.requestUpdate(false)
	a.check()
	if a.info.State != "updated" || exists(e.updateWishFile()) {
		t.Fatalf("at once: %s: %s", a.info.State, a.info.Text)
	}
}

// After the restart in the middle of an update the window goes on showing the update.
func TestContinueUpdateAfterRestart(t *testing.T) {
	for _, c := range []struct{ old, want string }{{"restarting", "updating"}, {"updating", "updating"}, {"current", "starting"}, {"updated", "starting"}} {
		info := agentInfo{State: "starting", Text: "Startet …"}
		continueUpdate(&info, &agentInfo{State: c.old})
		if info.State != c.want {
			t.Errorf("%s: %s, want %s", c.old, info.State, c.want)
		}
	}
	info := agentInfo{State: "starting"}
	continueUpdate(&info, nil)
	if info.State != "starting" {
		t.Errorf("nil: %s", info.State)
	}
}

// While the update service installs or restarts, the stopped opencode service is no problem.
func TestServiceStoppedDuringUpdateIsNoProblem(t *testing.T) {
	s := &deviceStatus{}
	s.CLI.Installed = "2.6.4"
	s.Config.Exists, s.Config.Valid = true, true
	s.Agent = &agentInfo{State: "updating", Beat: time.Now().Format(time.RFC3339)}
	s.assess()
	if s.Overall == "problem" || len(s.problemList()) != 0 {
		t.Fatalf("updating: %s %v", s.Overall, s.problemList())
	}
	s.Agent = &agentInfo{State: "updating", Beat: time.Now().Add(-10 * time.Minute).Format(time.RFC3339)}
	s.assess()
	if s.Overall != "problem" {
		t.Fatalf("stale update still hides the stopped service: %s", s.Overall)
	}
}

// The service's own announcement (a chat runs) is no order of the router: a router without an open
// order does not take it back (win-test, beta 241: »am Router zurückgenommen«, then announced anew).
func TestOwnAnnouncementSurvivesTheCommandPoll(t *testing.T) {
	f := newFakeRouter(t)
	d := newDevice(t)
	d.setUp(f.URL)
	d.agentManifest(2, "2.4.4", "v2", f.URL)
	a := d.agent()
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	a.check()
	if a.info.Forced == nil || a.info.Forced.ID != "" {
		t.Fatalf("announced: %+v", a.info.Forced)
	}
	deadline := a.info.Forced.Deadline
	a.pollCommand()
	if a.info.Forced == nil || a.info.Forced.Deadline != deadline {
		t.Fatalf("the announcement was taken back: %+v\n%s", a.info.Forced, d.read(".brain-setup", "log.txt"))
	}
	if strings.Contains(d.read(".brain-setup", "log.txt"), "zurückgenommen") {
		t.Fatal("logged as taken back at the router")
	}
}

// Files that cannot be loaded (the manifest was out before them, no network) never use up the
// attempts: tried on with growing waits, taken as soon as they are there. A newer state counts anew.
func TestAgentKeepsTryingMissingFiles(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	d.agentManifest(2, "2.4.4", "v2", "http://127.0.0.1:9")
	d.lastChat(time.Hour)
	files := filepath.Join(d.source, "files")
	away := files + ".weg"
	if err := os.Rename(files, away); err != nil {
		t.Fatal(err)
	}
	a := d.agent()
	last := time.Duration(0)
	for try := 1; try <= len(agentLoadWaits)+2; try++ {
		a.check()
		if a.info.State != "waiting" || !strings.Contains(a.info.Text, "noch nicht ladbar") || d.env().loadState().FailedSerial != 0 || a.info.Loads != try {
			t.Fatalf("attempt %d: %s: %s (%d)\n%s", try, a.info.State, a.info.Text, a.info.Loads, d.read(".brain-setup", "log.txt"))
		}
		at, _ := time.Parse(time.RFC3339, a.info.RetryAt)
		if wait := time.Until(at); wait < last-2*time.Second || wait > time.Hour+time.Second {
			t.Fatalf("attempt %d waits %s after %s", try, wait, last)
		} else {
			last = wait
		}
		a.check() // before its time: nothing
		if a.info.Loads != try {
			t.Fatal("did not wait")
		}
		a.info.RetryAt = time.Now().Add(-time.Second).Format(time.RFC3339)
	}
	os.Rename(away, files)
	a.check()
	if a.info.State != "updated" || a.info.Loads != 0 {
		t.Fatalf("once the files are there: %s: %s", a.info.State, a.info.Text)
	}
	for out, want := range map[string]bool{
		"✗ a.zip nicht zu bekommen: HTTP 404\n✓ x": true, "✗ a.zip nicht zu bekommen: x: Prüfsumme stimmt nicht": false,
		"✗ a.zip nicht zu bekommen: HTTP 404\n✗ opencode antwortet nicht": false, "✓ alles": false} {
		if onlyDownloads(out) != want {
			t.Errorf("%q: want %v", out, want)
		}
	}
}
