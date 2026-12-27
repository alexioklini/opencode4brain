package main

// The update service (»brain-setup agent«): runs from login on (macOS: LaunchAgent, Windows:
// the user's Run key) and keeps the device at the central state by itself.
//
//   every 2 minutes    fetch the signed manifest and compare (channel »beta«, the test
//                      machines: every 15 s, no offset, 30 s warning – agentPace)
//   a new state        each device at its own minute within agentSpread (not all at once);
//                      brought in at once when no chat runs, otherwise announced (»Update um
//                      HH:MM – bitte Arbeit beenden«) and brought in after agentAnnounce:
//                      running chats are interrupted, everything restarts, and the chats that
//                      were interrupted are told to go on
//   a failed update    taken back (configuration and CLI, apply.go) and tried again later
//                      (agentRetries in all); only then it counts as failed and waits for a
//                      newer state, somebody updating by hand, or the router forcing it
//   every minute       ask the router whether an update is forced on this device; then the
//                      user is told to finish their work and the update runs after the lead
//                      time the router gave, running chat or not
//
// What it sees and does it writes to ~/.brain-setup/agent.json: the app and »brain-setup
// status« show it, the opencode plugin turns its notice into a message in opencode.
// No admin key: the service only brings in what the signed manifest says.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

var (
	agentCheckEvery   = 2 * time.Minute
	agentCommandEvery = time.Minute
	// agentAnnounce: the lead time of an update while a chat runs.
	agentAnnounce = 5 * time.Minute
	// agentSpread: a new state reaches each device at its own minute within this time, from its
	// id – 70 devices do not download at the same moment. Forced updates get forcedSpread.
	agentSpread  = 10 * time.Minute
	forcedSpread = 3 * time.Minute
	// A failed update is tried agentRetries times in all, agentRetryWait × attempt apart.
	agentRetries   = 3
	agentRetryWait = 5 * time.Minute
	// A file that cannot be loaded says nothing about the version (Beta 284: the manifest was out 37 s
	// before the files; both test devices used up their attempts in 15 s and stayed on the old
	// state): tried on until it is there, at first soon, then every hour.
	agentLoadWaits = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}
	// forcedPatience: how long a forced update waits for a newer state to show before it counts
	// as »already current« – only where the manifest came from GitHub (a copy of up to five
	// minutes); the router's is fresh.
	forcedPatience = 5 * time.Minute
	agentTick      = 15 * time.Second
	// A notice about a finished update stays this long (a new opencode window still sees it).
	agentNoticeKeep = 30 * time.Minute
	// The longest lead time the router may ask for.
	agentMaxGrace = time.Hour
)

// agentPace: how fast the service follows its channel. »stable« (the 70 devices) as above; »beta«,
// the QA channel of the two test machines, has a new state in within half a minute: the manifest
// every 15 s (only fully compared when it changed, or every agentCheckEvery), no offset per
// device, a few seconds between attempts, and a running chat is warned 30 s ahead.
type agentPace struct {
	check, tick, spread, announce, retryWait, first time.Duration
	quick                                           bool
}

const betaChannel = "beta"

func paceFor(channel string) agentPace {
	if channel == betaChannel {
		return agentPace{check: 15 * time.Second, tick: 5 * time.Second, spread: 0, announce: 30 * time.Second,
			retryWait: 5 * time.Second, first: 15 * time.Second, quick: true}
	}
	return agentPace{check: agentCheckEvery, tick: agentTick, spread: agentSpread, announce: agentAnnounce,
		retryWait: agentRetryWait, first: 2 * time.Minute}
}

func (a *agent) pace() agentPace { return paceFor(a.e.loadSettings().Channel) }

type agentNotice struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // available · forced · updated · failed · cleanup
	Title   string `json:"title"`
	Message string `json:"message"`
	At      string `json:"at"`
}

// agentForced: an update that runs at Deadline, chat or not – ordered by the router (ID), or
// announced by the device itself because a chat ran when a new state came (ID "").
type agentForced struct {
	ID       string `json:"id"`
	Deadline string `json:"deadline"`
	Message  string `json:"message,omitempty"`
}

// agentInfo is agent.json.
type agentInfo struct {
	PID     int    `json:"pid"`
	Version string `json:"version"`
	Beat    string `json:"beat"`
	// starting · current · available (auto update off) · waiting (for a pause of the chats)
	// · updating · updated · failed · forced · setup · error · restarting · stopped
	State        string       `json:"state"`
	Text         string       `json:"text"`
	Serial       int64        `json:"serial,omitempty"`
	Pending      []string     `json:"pending,omitempty"`
	Auto         bool         `json:"auto"`
	CheckedAt    string       `json:"checkedAt,omitempty"`
	NextCheck    string       `json:"nextCheck,omitempty"`
	LastActivity string       `json:"lastActivity,omitempty"`
	Sessions     int          `json:"sessions"`
	Forced       *agentForced `json:"forced,omitempty"`
	LastUpdate   string       `json:"lastUpdate,omitempty"`
	LastResult   string       `json:"lastResult,omitempty"`
	FailedSerial int64        `json:"failedSerial,omitempty"`
	FailedReason string       `json:"failedReason,omitempty"`
	Notice       *agentNotice `json:"notice,omitempty"`
	// SeenSerial/SeenAt: when this device first saw the newest state (agentSpread).
	SeenSerial int64  `json:"seenSerial,omitempty"`
	SeenAt     string `json:"seenAt,omitempty"`
	// Attempts at TriesSerial that failed; the next one not before RetryAt.
	TriesSerial int64  `json:"triesSerial,omitempty"`
	Tries       int    `json:"tries,omitempty"`
	RetryAt     string `json:"retryAt,omitempty"`
	// Loads: attempts at LoadsSerial that only failed because a file could not be loaded.
	LoadsSerial int64 `json:"loadsSerial,omitempty"`
	Loads       int   `json:"loads,omitempty"`
	// Resume: chats an update interrupted; they are told to go on once it is through.
	Resume []string `json:"resume,omitempty"`
	// LastAck: the last answer to a forced update; Unsent while the router did not get it.
	LastAck *agentAck `json:"lastAck,omitempty"`
}

type agentAck struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Unsent bool   `json:"unsent,omitempty"`
}

func (e *env) agentFile() string    { return filepath.Join(e.base, "agent.json") }
func (e *env) agentTrigger() string { return filepath.Join(e.base, "agent.trigger") }

func (e *env) readAgent() *agentInfo {
	data, err := os.ReadFile(e.agentFile())
	if err != nil {
		return nil
	}
	var a agentInfo
	if json.Unmarshal(data, &a) != nil {
		return nil
	}
	return &a
}

// alive: the service wrote a sign of life in the last three minutes.
func (a *agentInfo) alive(now time.Time) bool {
	// A service that is handing over (restarting) or whose process is gone is not alive: else the
	// successor launchd starts after an update took it for a running one and quit with 0 – and
	// launchd does not start a service again after an exit of 0 (2026-12-03, MacBook Air).
	if a == nil || a.PID == 0 || a.State == "stopped" || a.State == "restarting" || !processAlive(a.PID) {
		return false
	}
	beat, err := time.Parse(time.RFC3339, a.Beat)
	return err == nil && now.Sub(beat) < 3*time.Minute
}

// triggerAgent asks the service to look now instead of at its next turn.
func (e *env) triggerAgent() {
	writeAtomic(e.agentTrigger(), []byte(e.now().Format(time.RFC3339)+"\n"), 0o600)
}

// ---- an update the user asks for in the window (since 0.32.1) ----------------------------------
// »Aktualisieren« needs no admin key: the service brings in only what the signed manifest says, as
// it does on its own (main.go: unattended runs need no key). The wish lets it skip its waiting –
// the minute of this device, a switched-off automatic update, a failed attempt's pause – and,
// with »Trotzdem jetzt« (force), stop running chats cleanly and resume them after the restart.
// Without force a running chat gets the usual announcement. A wish older than an hour is dropped.

const updateWishLife = time.Hour

func (e *env) updateWishFile() string { return filepath.Join(e.base, "agent.update-now") }

// requestUpdate: the user's wish, for the service's next turn, which starts now.
func (e *env) requestUpdate(force bool) error {
	data, _ := json.Marshal(map[string]any{"at": e.now().Format(time.RFC3339), "force": force})
	if err := writeAtomic(e.updateWishFile(), data, 0o600); err != nil {
		return err
	}
	e.triggerAgent()
	return nil
}

// takeUpdateWish: whether the user asked (and with force), the wish then gone.
func (e *env) takeUpdateWish() (wished, force bool) {
	data, err := os.ReadFile(e.updateWishFile())
	if err != nil {
		return false, false
	}
	os.Remove(e.updateWishFile())
	var w struct {
		At    string `json:"at"`
		Force bool   `json:"force"`
	}
	if json.Unmarshal(data, &w) != nil {
		return false, false
	}
	at, err := time.Parse(time.RFC3339, w.At)
	if err != nil || e.now().Sub(at) > updateWishLife {
		return false, false
	}
	return true, w.Force
}

type agent struct {
	e          *env
	info       agentInfo
	m          *manifest
	nextCheck  time.Time
	nextCmd    time.Time
	dbTried    time.Time // chat_db.go
	emptyTried time.Time // leere_ordner.go
	nextPII    time.Time // chats deleted while the PII service was out of reach (chat_loeschen.go)
	stamp      time.Time // of this program's file at the start
	// commandSeen: forced updates that met no newer state yet, since when (forcedPatience).
	commandSeen map[string]time.Time
	// beta: the serial and time of the last full comparison; an unchanged manifest is not compared
	// again before agentCheckEvery.
	fullSerial int64
	fullAt     time.Time
	jobs       *jobRunner // jobs from the router (auftraege.go)
}

func runAgent(e *env, o *options) int {
	manifestFallback = true // a half-published new state is not a problem (manifest.go)
	// The service is never the restarted copy of an update: inherited from a process that was
	// (the app's update starts one when none runs), the mark made it skip every update of this
	// program for good – silently (2026-12-03, Windows: »Stand 27«, brain-setup 0.9.6).
	os.Unsetenv("BRAIN_SETUP_REEXEC")
	if other := e.readAgent(); other.alive(e.now()) && other.PID != os.Getpid() {
		if !o.has("replace") {
			fmt.Fprintf(e.out, "Der Update-Dienst läuft schon (Prozess %d).\n", other.PID)
			return exitOK
		}
		// The previous version hands over: it has written »restarting« and quits.
		for i := 0; i < 40 && e.readAgent().alive(e.now()) && e.readAgent().State != "restarting"; i++ {
			time.Sleep(250 * time.Millisecond)
		}
	}
	// One update service only (Windows: a named mutex). Several started at once – at login, by
	// the window, after an update – each saw no other and ran on, multiplying with every update.
	wait := time.Duration(0)
	if o.has("replace") {
		wait = 30 * time.Second
	}
	if !holdAgentLock(wait) {
		fmt.Fprintln(e.out, "Der Update-Dienst läuft schon.")
		return exitOK
	}
	defer e.openLog()()
	quiet := *e
	quiet.out = io.Discard
	quiet.in, quiet.interactive, quiet.hidden, quiet.gui = nil, false, false, true
	// After login opencode itself is still starting; after a restart for a new version the
	// service goes on at once – also where the system starts it anew (macOS: launchd after the
	// exit, without --replace): the old one left the trigger (restart).
	first := e.now().Add(paceFor(e.loadSettings().Channel).first)
	if o.has("replace") || o.has("now") || exists(e.agentTrigger()) {
		first = e.now()
	}
	a := &agent{e: &quiet, nextCheck: first}
	a.info = agentInfo{PID: os.Getpid(), Version: version, State: "starting", Text: "Startet …",
		Auto: e.loadSettings().autoUpdate()}
	if old := e.readAgent(); old != nil {
		// What the users were told stays (a finished update is announced after the restart).
		a.info.Notice, a.info.LastUpdate, a.info.LastResult, a.info.Forced = old.Notice, old.LastUpdate, old.LastResult, old.Forced
		a.info.SeenSerial, a.info.SeenAt, a.info.TriesSerial, a.info.Tries, a.info.RetryAt = old.SeenSerial, old.SeenAt, old.TriesSerial, old.Tries, old.RetryAt
		a.info.Resume, a.info.LastAck = old.Resume, old.LastAck
		continueUpdate(&a.info, old)
	}
	if info, err := os.Stat(e.ownProgram()); err == nil {
		a.stamp = info.ModTime()
	}
	a.save()
	e.say("Update-Dienst %s gestartet", version)

	// A central opencode instance (runner.key) runs its agents from here (runner.go).
	go quiet.runnerLoop()
	// A program of an evaluation an update cut off is started once more (board_fetch.go).
	go quiet.resumeBoardFetches()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	for {
		a.turn()
		select {
		case <-stop:
			a.info.State, a.info.Text = "stopped", "Beendet."
			a.save()
			return exitOK
		case <-time.After(a.pace().tick):
		}
	}
}

// turn is one round of the loop: what is due is done.
func (a *agent) turn() {
	now := a.e.now()
	a.jobNotes()
	if a.replaced() {
		a.restart()
		return
	}
	if exists(a.e.agentTrigger()) {
		os.Remove(a.e.agentTrigger())
		a.nextCheck = now
	}
	if !now.Before(a.nextCmd) {
		a.nextCmd = now.Add(agentCommandEvery)
		a.pollCommand()
		a.pollJobs()
		// An announced update need not wait once no chat runs any more.
		if f := a.info.Forced; f != nil && f.ID == "" && a.running() == 0 {
			f.Deadline = now.Format(time.RFC3339)
		}
		if len(a.info.Resume) > 0 && a.info.State != "updating" {
			a.resume()
		}
		// The specialised agents assigned at the router: asked with the command, cheap (etag).
		if _, err := a.e.syncAgents(a.m, false); err != nil {
			a.e.say("Spezialisierte Agenten: %v", err)
		}
	}
	// Chats aufräumen: once a day, at a minute of this device's own, never during an update
	if a.info.State != "updating" && a.m != nil {
		c := a.e.loadCleanup()
		next, err := time.Parse(time.RFC3339, c.Next)
		_, _, test := a.e.cleanupTest()
		switch {
		case test && (err != nil || next.After(now.Add(time.Minute))):
			// the test switch: at once, not at the device's minute later on (mac-test, Beta 187)
			next = now
		case err != nil:
			next = now.Add(10*time.Minute + spreadOffset(a.e.loadState().DeviceID, time.Hour))
			c.Next = next.Format(time.RFC3339)
			a.e.saveCleanup(c)
		}
		if !now.Before(next) {
			a.cleanup(now)
		}
		a.emptyFoldersTurn(now)
		a.chatDBTurn(now) // what deleted chats left in the database (chat_db.go)
	}
	if !now.Before(a.nextPII) {
		a.nextPII = now.Add(time.Hour)
		if exists(a.e.piiPendingFile()) {
			a.e.flushPIIPending(a.e.readPIIPending())
		}
	}
	if f := a.info.Forced; f != nil {
		if deadline, err := time.Parse(time.RFC3339, f.Deadline); err != nil || !now.Before(deadline) {
			a.update(true)
		}
	} else if !now.Before(a.nextCheck) {
		a.check()
	}
	a.save()
}

// replaced: somebody updated this program by hand; the service starts anew with it.
func (a *agent) replaced() bool {
	info, err := os.Stat(a.e.ownProgram())
	return err == nil && !a.stamp.IsZero() && !info.ModTime().Equal(a.stamp)
}

func (a *agent) restart() {
	a.info.State, a.info.Text = "restarting", "Startet neu …"
	a.save()
	// The rest of the update (configuration, plugins) right after the new start, not at the next
	// turn minutes later (2026-12-08, beta 67: the skill stayed old for over five minutes).
	a.e.triggerAgent()
	a.e.say("Update-Dienst: neue Version, Neustart")
	a.e.restartAgentProcess()
}

// continueUpdate: the second half of an update (configuration, plugins) follows at once after a
// restart for a new version – the window keeps showing the update instead of »Startet …« between.
func continueUpdate(info, old *agentInfo) {
	if old != nil && (old.State == "restarting" || old.State == "updating") {
		info.State, info.Text = "updating", "Das Update wird abgeschlossen …"
	}
}

func (a *agent) save() {
	a.info.Beat = a.e.now().Format(time.RFC3339)
	writeJSON(a.e.agentFile(), &a.info)
}

func (a *agent) set(state, text string) {
	a.info.State, a.info.Text = state, text
}

func (a *agent) notice(kind, id, title, message string) {
	if a.info.Notice != nil && a.info.Notice.ID == id {
		return // already told; the plugin repeats what needs repeating
	}
	a.info.Notice = &agentNotice{ID: id, Kind: kind, Title: title, Message: message, At: a.e.now().Format(time.RFC3339)}
}

func clock(t time.Time) string { return t.Format("15:04") }

// check: fetch the manifest, compare, and bring a new state in where nothing is in the way.
func (a *agent) check() {
	e := a.e
	now := e.now()
	set, st := e.loadSettings(), e.loadState()
	pace := paceFor(set.Channel)
	a.nextCheck = now.Add(pace.check)
	a.info.CheckedAt, a.info.NextCheck = now.Format(time.RFC3339), a.nextCheck.Format(time.RFC3339)
	a.info.Auto = set.autoUpdate()
	a.info.FailedSerial, a.info.FailedReason = st.FailedSerial, st.FailedReason
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		// once per spell, so »Updates gerade nicht erreichbar« can be traced afterwards (beta 235)
		if a.info.State != "error" {
			e.say("Update-Dienst: Manifest nicht geladen: %s", shortError(err))
		}
		a.set("error", "Updates gerade nicht erreichbar.")
		return
	}
	// beta: an unchanged manifest of a current device is not compared in full every 15 s.
	if pace.quick && m.Serial == a.fullSerial && a.info.State == "current" && now.Sub(a.fullAt) < agentCheckEvery && !exists(e.updateWishFile()) {
		a.m = m
		return
	}
	a.fullSerial, a.fullAt = m.Serial, now
	a.m = m
	a.info.Serial = m.Serial
	// Automations someone deleted or paused in opencode come back with the next check.
	// Own executions too (local_agents.go); the skill for own agents in the chat (local_cli.go).
	if exists(e.configFile()) {
		e.syncSkill()
	}
	if data, err := e.readAgentsData(); err == nil {
		e.syncAutomations(data, st.DeviceID)
	}
	defer a.report()
	if !exists(e.cliPath()) || !exists(e.configFile()) {
		a.set("setup", "Noch nicht eingerichtet.")
		a.info.Pending = nil
		return
	}
	pending := a.pending(m, set, st)
	a.info.Pending = pending
	wished, force := e.takeUpdateWish()
	if wished && len(pending) == 0 {
		e.say("Update-Dienst: Update auf Wunsch im Fenster – schon aktuell")
	}
	if len(pending) == 0 {
		// Nothing left to do: this state is the device's. When an update only replaced this program
		// (and restarted the service), no run wrote it down – the app showed the old state.
		if st.Serial < m.Serial {
			st.Serial = m.Serial
			e.saveState(st)
		}
		a.set("current", "Aktuell.")
		// »updated« and »Chats aufgeräumt« stay a while: the window looks every 10 s and a beta check
		// runs every 15 s – cleared at once, the window never saw the clean-up (mac-test, Beta 188)
		if n := a.info.Notice; n != nil && ((n.Kind != "updated" && n.Kind != "cleanup") || a.older(n.At, agentNoticeKeep)) {
			a.info.Notice = nil
		}
		return
	}
	if wished {
		// asked for in the window: no waiting; a running chat is announced, or stopped and resumed
		e.say("Update-Dienst: Update auf Wunsch im Fenster%s", map[bool]string{true: " (laufende Chats werden fortgesetzt)", false: ""}[force])
		if !force && a.running() > 0 {
			a.announce(m.Serial, now.Add(pace.announce))
			return
		}
		a.update(force)
		return
	}
	if st.FailedSerial != 0 && st.FailedSerial >= m.Serial {
		a.set("failed", "Update gescheitert; vorige Version wieder aktiv.")
		a.notice("failed", fmt.Sprintf("failed-%d", m.Serial), "Update gescheitert",
			"Du kannst normal weiterarbeiten.")
		return
	}
	if !set.autoUpdate() {
		a.set("available", "Neue Version vorhanden.")
		a.notice("available", fmt.Sprintf("available-%d", m.Serial), "Neue Version vorhanden",
			"Für Brain-Agent gibt es ein Update.")
		return
	}
	// Each device at its own minute: not all 70 download at the same moment.
	if a.info.SeenSerial != m.Serial {
		a.info.SeenSerial, a.info.SeenAt = m.Serial, now.Format(time.RFC3339)
	}
	seen, err := time.Parse(time.RFC3339, a.info.SeenAt)
	if err != nil {
		seen = now
	}
	if at := seen.Add(spreadOffset(st.DeviceID, pace.spread)); now.Before(at) {
		a.set("waiting", fmt.Sprintf("Update wird um %s eingespielt.", clock(at)))
		if at.Before(a.nextCheck) {
			a.nextCheck = at
		}
		return
	}
	// A failed attempt is tried again a while later.
	if a.info.TriesSerial == m.Serial && a.info.RetryAt != "" {
		if retry, err := time.Parse(time.RFC3339, a.info.RetryAt); err == nil && now.Before(retry) {
			text := "Update hat nicht geklappt – neuer Versuch um %s."
			if a.info.LoadsSerial == m.Serial {
				text = "Update noch nicht ladbar – neuer Versuch um %s."
			}
			a.set("waiting", fmt.Sprintf(text, clock(retry)))
			if retry.Before(a.nextCheck) {
				a.nextCheck = retry
			}
			return
		}
	}
	if a.running() > 0 {
		a.announce(m.Serial, now.Add(pace.announce))
		return
	}
	a.update(false)
}

// announce: a chat runs – the users are told, and the update comes at the deadline anyway.
func (a *agent) announce(serial int64, deadline time.Time) {
	a.info.Forced = &agentForced{Deadline: deadline.Format(time.RFC3339)}
	a.set("forced", fmt.Sprintf("Update um %s.", clock(deadline)))
	a.notice("forced", fmt.Sprintf("announce-%d", serial), "Update um "+clock(deadline)+" – bitte Arbeit beenden",
		fmt.Sprintf("Brain-Agent startet um %s neu.", clock(deadline)))
}

// spreadOffset: this device's fixed place within span, from its id.
func spreadOffset(id string, span time.Duration) time.Duration {
	if id == "" || span < time.Second {
		return 0
	}
	h := fnv.New32a()
	h.Write([]byte(id))
	return time.Duration(h.Sum32()%uint32(span/time.Second)) * time.Second
}

func (a *agent) older(at string, d time.Duration) bool {
	t, err := time.Parse(time.RFC3339, at)
	return err != nil || a.e.now().Sub(t) > d
}

// pending: what a run would change; the loading state of plugins is not an update.
func (a *agent) pending(m *manifest, set *settings, st *state) []string {
	var list []string
	if m.Setup != nil && version != "dev" && compareVersions(version, m.Setup.Version) < 0 {
		list = append(list, fmt.Sprintf("brain-setup: %s → %s", version, m.Setup.Version))
	}
	if m.Schema != manifestSchema {
		return append(list, fmt.Sprintf("neues Manifest-Format %d", m.Schema))
	}
	quiet := *a.e
	quiet.out, quiet.log = io.Discard, io.Discard
	r := &runner{e: &quiet, m: m, st: st, set: set, dry: true}
	r.run()
	for _, d := range r.deviations {
		if !strings.HasPrefix(d, "Plugin ") {
			list = append(list, d)
		}
	}
	return list
}

// cleanup runs »Chats aufräumen« and tells the user in the chats what was done and what comes.
func (a *agent) cleanup(now time.Time) {
	step := 24 * time.Hour
	if _, _, test := a.e.cleanupTest(); test {
		step = time.Minute
	}
	deleted, soon, err := a.e.cleanup(a.m)
	c := a.e.loadCleanup()
	c.Next = now.Add(step).Format(time.RFC3339)
	day := now.Format("2006-01-02")
	switch {
	case err != nil:
		a.e.say("Chats aufräumen: %v", err)
	case deleted > 0:
		a.e.say("Chats aufräumen: %d Chats in den Papierkorb", deleted)
		a.notice("cleanup", "cleanup-done-"+now.Format(time.RFC3339), "Chats aufgeräumt",
			fmt.Sprintf("%d nicht mehr benutzte Chats liegen jetzt im Papierkorb (Brain Agent, unten »Papierkorb«).", deleted))
	case len(soon) > 0 && c.Told != day:
		c.Told = day
		a.notice("cleanup", "cleanup-soon-"+day, "Chats werden aufgeräumt",
			fmt.Sprintf("%d nicht mehr benutzte Chats werden in den nächsten Tagen gelöscht. In Brain Agent steht bei jedem das Datum; »Behalten« im Menü des Chats hält ihn.", len(soon)))
	}
	a.e.saveCleanup(c)
}

// running counts the chats running now; a service that does not answer has none.
func (a *agent) running() int {
	a.info.Sessions = len(a.runningChats())
	return a.info.Sessions
}

func (a *agent) runningChats() []string {
	var active map[string]json.RawMessage
	if err := a.e.api("session.active", nil, nil, &active); err != nil {
		return nil
	}
	ids := make([]string, 0, len(active))
	for id := range active {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// resume tells the chats an update interrupted to go on.
func (a *agent) resume() {
	var left []string
	for _, id := range a.info.Resume {
		err := a.e.api("session.prompt", map[string]string{"sessionID": id}, map[string]string{
			"text": "Brain-Agent wurde gerade für ein Update neu gestartet und hat dich dabei unterbrochen. Bitte mach dort weiter, wo du aufgehört hast.",
		}, nil)
		if err != nil && !a.e.sessionGone(id) {
			left = append(left, id)
		}
	}
	if len(left) > 0 {
		a.e.say("Update-Dienst: %d unterbrochene Chats noch nicht fortgesetzt", len(left))
	}
	a.info.Resume = left
}

// sessionGone: the service answers, but no longer has this chat (deleted meanwhile – by hand or by
// »Chats aufräumen«); it is not resumed then. Before, the service tried every minute for ever
// (mac-test, Beta 188).
func (e *env) sessionGone(id string) bool {
	var one json.RawMessage
	if e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &one) == nil {
		return false
	}
	var list []json.RawMessage
	return e.oc("GET", "/api/session?limit=1", nil, &list) == nil
}

// update brings the state in, as »brain-setup update« would, but without key and questions.
// forced: the router asked for it; a running chat does not hold it up.
func (a *agent) update(forced bool) {
	e := a.e
	serial := a.info.Serial
	commandID := ""
	if f := a.info.Forced; f != nil {
		commandID = f.ID
	}
	a.info.Forced = nil
	if !exists(e.cliPath()) || !exists(e.configFile()) {
		a.ack(commandID, "failed", "opencode ist auf diesem Gerät nicht eingerichtet")
		a.set("setup", "Noch nicht eingerichtet.")
		a.info.Notice = nil
		return
	}
	if forced {
		// Running chats are stopped cleanly before the restart and told to go on afterwards.
		for _, id := range a.runningChats() {
			if a.e.api("session.interrupt", map[string]string{"sessionID": id}, map[string]any{}, nil) == nil {
				a.info.Resume = append(a.info.Resume, id)
			}
		}
	}
	// The second half after a restart keeps saying so (continueUpdate).
	if a.info.State != "updating" {
		a.set("updating", "Das Update wird eingespielt …")
	}
	a.save()
	e.say("Update-Dienst: spiele den neuen Stand ein%s", map[bool]string{true: " (ohne auf Chats zu warten)", false: ""}[forced])

	var out bytes.Buffer
	run := *e
	run.out = io.MultiWriter(&out, e.log)
	run.unattended = true
	args := []string{}
	if forced {
		args = append(args, "--force")
	}
	o, _ := parseOptions(args)
	code := func() (code int) {
		defer func() {
			if p := recover(); p != nil {
				fmt.Fprintf(run.out, "✗ interner Fehler: %v\n", p)
				code = exitProblem
			}
		}()
		return runManaged(&run, o, append([]string{"update"}, args...), false, false, nil)
	}()

	now := e.now()
	st := e.loadState()
	if st.Serial > serial {
		serial = st.Serial
	}
	a.info.LastUpdate, a.info.LastResult = now.Format(time.RFC3339), st.LastResult
	pace := a.pace()
	a.nextCheck = now.Add(pace.check)
	a.info.NextCheck = a.nextCheck.Format(time.RFC3339)
	switch code {
	case exitRestart:
		a.ack(commandID, "restart", "brain-setup aktualisiert; der Dienst macht nach dem Neustart weiter")
		if commandID != "" {
			// After the restart the rest is still forced.
			a.info.Forced = &agentForced{ID: commandID, Deadline: now.Format(time.RFC3339)}
		}
		a.restart()
		return
	case exitOK:
		a.info.Pending = nil
		a.info.Tries, a.info.TriesSerial, a.info.RetryAt = 0, 0, ""
		a.info.Loads, a.info.LoadsSerial = 0, 0
		a.set("updated", fmt.Sprintf("Update um %s eingespielt.", clock(now)))
		a.notice("updated", fmt.Sprintf("updated-%d", serial), "Brain-Agent aktualisiert",
			"Update eingespielt.")
		a.ack(commandID, "done", fmt.Sprintf("Stand %d eingespielt", serial))
	case exitDeferred:
		reason := lastLines(out.String(), "…", 2)
		if !forced {
			// A chat started meanwhile: announced, then in it goes.
			a.announce(serial, now.Add(pace.announce))
			break
		}
		if !a.retry(serial, commandID, orDefault(reason, "etwas war im Weg"), now) {
			a.set("waiting", fmt.Sprintf("Update hat nicht ganz geklappt – neuer Versuch um %s.", clock(a.nextCheck)))
			a.ack(commandID, "deferred", reason)
		}
	default:
		reason := orDefault(lastLines(out.String(), "✗", 3), "unbekannter Fehler")
		if commandID == "" && onlyDownloads(out.String()) {
			a.loadAgain(serial, now)
			break
		}
		if a.retry(serial, commandID, reason, now) {
			break
		}
		st.FailedSerial, st.FailedAt, st.FailedReason = serial, now.Format(time.RFC3339), truncate(reason, 400)
		e.saveState(st)
		a.info.FailedSerial, a.info.FailedReason = st.FailedSerial, st.FailedReason
		a.set("failed", "Update gescheitert; vorige Version wieder aktiv.")
		a.notice("failed", fmt.Sprintf("failed-%d", serial), "Update gescheitert",
			"Du kannst normal weiterarbeiten.")
		a.ack(commandID, "failed", truncate(reason, 300))
	}
	if len(a.info.Resume) > 0 {
		a.resume()
	}
	a.save()
	a.report()
}

// retry plans another attempt at serial when attempts are left (a download that broke off, a
// service that took too long – most failures do not come back). A forced one stays forced.
func (a *agent) retry(serial int64, commandID, reason string, now time.Time) bool {
	if a.info.TriesSerial != serial {
		a.info.TriesSerial, a.info.Tries = serial, 0
	}
	a.info.Tries++
	if a.info.Tries >= agentRetries {
		a.info.Tries, a.info.TriesSerial, a.info.RetryAt = 0, 0, ""
		return false
	}
	at := now.Add(a.pace().retryWait * time.Duration(a.info.Tries))
	a.info.RetryAt = at.Format(time.RFC3339)
	a.nextCheck = at
	a.info.NextCheck = at.Format(time.RFC3339)
	if commandID != "" {
		a.info.Forced = &agentForced{ID: commandID, Deadline: at.Format(time.RFC3339)}
		a.ack(commandID, "accepted", fmt.Sprintf("Versuch %d nicht gelungen, neuer Versuch um %s", a.info.Tries, clock(at)))
	}
	a.set("waiting", fmt.Sprintf("Update hat nicht geklappt – neuer Versuch um %s.", clock(at)))
	return true
}

// takenBack ends the lines about what a failed run put back (apply.go).
const takenBack = "zurückgenommen"

// onlyDownloads: the run failed, and nothing in it but files that could not be loaded (a wrong
// checksum is another matter).
func onlyDownloads(out string) bool {
	found := false
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "✗") {
			continue
		}
		if strings.HasSuffix(line, takenBack) {
			continue // what the run then did: the version before again
		}
		if !strings.Contains(line, notLoaded) || strings.Contains(line, "Prüfsumme") {
			return false
		}
		found = true
	}
	return found
}

// loadAgain plans the next attempt when files were missing; the state never counts as failed for it.
// A newer state is looked for meanwhile as always.
func (a *agent) loadAgain(serial int64, now time.Time) {
	if a.info.LoadsSerial != serial {
		a.info.LoadsSerial, a.info.Loads = serial, 0
	}
	at := now.Add(agentLoadWaits[min(a.info.Loads, len(agentLoadWaits)-1)])
	a.info.Loads++
	a.info.TriesSerial, a.info.RetryAt = serial, at.Format(time.RFC3339)
	if at.Before(a.nextCheck) {
		a.nextCheck = at
		a.info.NextCheck = a.info.RetryAt
	}
	a.set("waiting", fmt.Sprintf("Update noch nicht ladbar – neuer Versuch um %s.", clock(at)))
}

// lastLines: the lines of a run's output that start with mark, joined, without the mark.
func lastLines(text, mark string, n int) string {
	var found []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, mark) {
			found = append(found, strings.TrimSpace(strings.TrimPrefix(line, mark)))
		}
	}
	if len(found) > n {
		found = found[len(found)-n:]
	}
	return strings.Join(found, "; ")
}

// report tells the router the state, the service's view included.
func (a *agent) report() {
	quiet := *a.e
	quiet.out, quiet.log = io.Discard, io.Discard
	a.save()
	if err := quiet.report(collectStatus(&quiet, true)); err != nil {
		a.e.say("Meldung an den Router: %v", err)
	}
}

// ---- commands of the router ------------------------------------------------------------------

type routerCommand struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	GraceSeconds int    `json:"grace_seconds"`
	Message      string `json:"message"`
}

// commandCall: the router's address for commands, beside the one for reports.
func commandCall(m *manifest) *serviceCall {
	if m == nil || m.Report == nil {
		return nil
	}
	c := *m.Report
	c.Path = strings.TrimSuffix(c.Path, "/report") + "/command"
	return &c
}

func (a *agent) pollCommand() {
	e := a.e
	if a.m == nil {
		set, st := e.loadSettings(), e.loadState()
		if m, _, err := loadManifest(set.Sources, set.Channel, st.Serial); err == nil {
			a.m = m
		}
	}
	call := commandCall(a.m)
	st := e.loadState()
	if call == nil || st.DeviceID == "" {
		return
	}
	if l := a.info.LastAck; l != nil && l.Unsent {
		a.ack(l.ID, l.State, l.Detail)
	}
	var answer struct {
		Command *routerCommand `json:"command"`
	}
	if err := e.call(call, "GET", "device_id="+url.QueryEscape(st.DeviceID), nil, &answer); err != nil {
		return // an older router knows no commands
	}
	c := answer.Command
	if c == nil || c.Kind != "update" {
		if a.info.Forced != nil && a.info.Forced.ID != "" {
			// Taken back at the router before it ran. Only an order of the router: the service's own
			// announcement (a chat runs, announce) has no ID and keeps its deadline (win-test, beta
			// 241: it was cleared as »am Router zurückgenommen« and announced again with a new time).
			e.say("Update-Dienst: das erzwungene Update wurde am Router zurückgenommen")
			a.info.Forced = nil
			a.info.Notice = nil
			a.nextCheck = e.now()
		}
		return
	}
	if a.info.Forced != nil && a.info.Forced.ID == c.ID {
		return
	}
	if c.ID == st.LastCommand {
		// The router still holds it open: the last answer was lost, or the run was cut off.
		l := a.info.LastAck
		switch {
		case l == nil || l.ID != c.ID || l.State == "accepted" || l.State == "restart":
			e.say("Update-Dienst: das erzwungene Update %s wurde unterbrochen; es läuft jetzt", c.ID)
			a.info.Forced = &agentForced{ID: c.ID, Deadline: e.now().Format(time.RFC3339)}
		default:
			a.ack(l.ID, l.State, l.Detail)
		}
		return
	}
	// Up to date already? A command given right after a new state was published often meets
	// GitHub's copy of the old manifest (up to five minutes): it is asked again every minute for
	// a while before it counts as »already current« – else the command would just fade away.
	set := e.loadSettings()
	if m, _, err := loadManifest(set.Sources, set.Channel, st.Serial); err == nil {
		a.m = m
		a.info.Serial = m.Serial
		if exists(e.cliPath()) && exists(e.configFile()) && len(a.pending(m, set, st)) == 0 {
			if m.fromRouter {
				// The router's manifest is fresh: no newer state is on its way.
				st.LastCommand = c.ID
				e.saveState(st)
				a.ack(c.ID, "current", fmt.Sprintf("bereits auf Stand %d", m.Serial))
				return
			}
			if a.commandSeen == nil {
				a.commandSeen = map[string]time.Time{}
			}
			first, seen := a.commandSeen[c.ID]
			if !seen {
				a.commandSeen[c.ID] = e.now()
				e.say("Update-Dienst: der Router erzwingt ein Update (%s); noch kein neuer Stand sichtbar, ich frage weiter", c.ID)
				return
			}
			if e.now().Sub(first) < forcedPatience {
				return
			}
			st.LastCommand = c.ID
			e.saveState(st)
			delete(a.commandSeen, c.ID)
			a.ack(c.ID, "current", fmt.Sprintf("bereits auf Stand %d", m.Serial))
			return
		}
	}
	st.LastCommand = c.ID
	e.saveState(st)
	delete(a.commandSeen, c.ID)
	e.say("Update-Dienst: der Router erzwingt ein Update (%s)", c.ID)
	grace := time.Duration(c.GraceSeconds) * time.Second
	if grace < 0 {
		grace = 0
	}
	if grace > agentMaxGrace {
		grace = agentMaxGrace
	}
	// »Alle jetzt aktualisieren« must not send every device out at the same second.
	deadline := e.now().Add(grace + spreadOffset(st.DeviceID, forcedSpread))
	a.info.Forced = &agentForced{ID: c.ID, Deadline: deadline.Format(time.RFC3339), Message: truncate(strings.TrimSpace(c.Message), 300)}
	when := "jetzt"
	if grace >= time.Minute {
		when = "um " + clock(deadline)
	}
	a.set("forced", fmt.Sprintf("Update %s.", when))
	message := fmt.Sprintf("Update %s – bitte alle Arbeiten beenden.", when)
	if a.info.Forced.Message != "" {
		message += " " + a.info.Forced.Message
	}
	a.notice("forced", "forced-"+c.ID, "Update wird eingespielt", message)
	a.ack(c.ID, "accepted", "Update "+when)
	a.save()
}

// ack tells the router how far a forced update is.
func (a *agent) ack(id, state, detail string) {
	if id == "" {
		return
	}
	call := commandCall(a.m)
	st := a.e.loadState()
	if call == nil || st.DeviceID == "" {
		return
	}
	a.info.LastAck = &agentAck{ID: id, State: state, Detail: detail, Unsent: true}
	body, _ := json.Marshal(map[string]string{"device_id": st.DeviceID, "id": id, "state": state, "detail": detail})
	if err := a.e.call(call, "POST", "", body, nil); err != nil {
		a.e.say("Rückmeldung an den Router: %v – sie wird wiederholt", err)
		return
	}
	a.info.LastAck.Unsent = false
}

// ---- for the terminal -------------------------------------------------------------------------

// agentLine: one line about the service, after check and doctor.
func agentLine(e *env, m *manifest) {
	a := e.readAgent()
	switch {
	case a == nil || !a.alive(e.now()):
		if exists(e.cliPath()) {
			e.say("• Update-Dienst läuft nicht – »brain-setup update« (oder die App) richtet ihn ein")
		}
	default:
		e.say("Update-Dienst: %s", a.Text)
	}
}

// agentStatusCommand is »brain-setup status«.
func agentStatusCommand(e *env) int {
	a := e.readAgent()
	now := e.now()
	if a == nil || !a.alive(now) {
		fmt.Fprintln(e.out, "Der Update-Dienst läuft nicht.")
		if a != nil && a.Text != "" {
			fmt.Fprintln(e.out, "Zuletzt: "+a.Text)
		}
		fmt.Fprintln(e.out, "»brain-setup update« (oder die App) richtet ihn ein und startet ihn.")
		return exitProblem
	}
	fmt.Fprintf(e.out, "Update-Dienst %s läuft (Prozess %d), selbst einspielen: %s\n", a.Version, a.PID, map[bool]string{true: "ja", false: "nein, nur melden"}[a.Auto])
	if t, err := time.Parse(time.RFC3339, a.CheckedAt); err == nil {
		fmt.Fprintf(e.out, "geprüft %s", clock(t.Local()))
		if n, err := time.Parse(time.RFC3339, a.NextCheck); err == nil {
			fmt.Fprintf(e.out, ", nächste Prüfung %s", clock(n.Local()))
		}
		fmt.Fprintln(e.out)
	}
	fmt.Fprintln(e.out)
	fmt.Fprintln(e.out, a.Text)
	for _, p := range a.Pending {
		fmt.Fprintln(e.out, "  • "+p)
	}
	if a.LastUpdate != "" {
		if t, err := time.Parse(time.RFC3339, a.LastUpdate); err == nil {
			fmt.Fprintf(e.out, "\nletztes Update %s %s: %s\n", t.Local().Format("02.01."), clock(t.Local()), a.LastResult)
		}
	}
	switch a.State {
	case "current", "updated":
		return exitOK
	case "failed", "error":
		return exitProblem
	}
	return exitDeviates
}

// autoUpdateCommand switches between bringing new states in and only telling (admin key).
func autoUpdateCommand(e *env, o *options) int {
	if len(o.values) != 1 || (o.values[0] != "on" && o.values[0] != "off") {
		fmt.Fprintln(e.out, "brain-setup autoupdate on|off")
		return exitProblem
	}
	set, st := e.loadSettings(), e.loadState()
	m, _, _ := loadManifest(set.Sources, set.Channel, st.Serial)
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	on := o.values[0] == "on"
	set.AutoUpdate = &on
	if err := e.saveSettings(set); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	e.triggerAgent()
	if on {
		e.say("✓ Neue Stände werden von selbst eingespielt; läuft gerade ein Chat, nach einer Ankündigung von 5 Minuten.")
	} else {
		e.say("✓ Neue Stände werden nur gemeldet; eingespielt wird mit »brain-setup update«.")
	}
	return exitOK
}
