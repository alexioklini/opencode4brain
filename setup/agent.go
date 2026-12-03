package main

// The update service (»brain-setup agent«): runs from login on (macOS: LaunchAgent, Windows:
// the user's Run key) and keeps the device at the central state by itself.
//
//   every 10 minutes   fetch the signed manifest and compare
//   a new state        brought in once no chat has run for 5 minutes; otherwise looked at
//                      again 10 minutes later
//   a failed update    taken back (configuration and CLI, apply.go) and not tried again
//                      until a newer state comes, somebody updates by hand, or the router
//                      forces it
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
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	agentCheckEvery   = 2 * time.Minute
	agentIdleNeeded   = 5 * time.Minute
	agentCommandEvery = time.Minute
	// forcedPatience: how long a forced update waits for a newer state to show before it counts
	// as »already current« (GitHub serves the manifest as a copy of up to five minutes).
	forcedPatience = 10 * time.Minute
	agentTick      = 15 * time.Second
	// A notice about a finished update stays this long (a new opencode window still sees it).
	agentNoticeKeep = 30 * time.Minute
	// The longest lead time the router may ask for.
	agentMaxGrace = time.Hour
)

type agentNotice struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // available · forced · updated · failed
	Title   string `json:"title"`
	Message string `json:"message"`
	At      string `json:"at"`
}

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

type agent struct {
	e         *env
	info      agentInfo
	m         *manifest
	nextCheck time.Time
	nextCmd   time.Time
	stamp     time.Time // of this program's file at the start
	// commandSeen: forced updates that met no newer state yet, since when (forcedPatience).
	commandSeen map[string]time.Time
}

func runAgent(e *env, o *options) int {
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
	// service goes on at once.
	first := e.now().Add(2 * time.Minute)
	if o.has("replace") || o.has("now") {
		first = e.now()
	}
	a := &agent{e: &quiet, nextCheck: first}
	a.info = agentInfo{PID: os.Getpid(), Version: version, State: "starting", Text: "Der Update-Dienst startet …",
		Auto: e.loadSettings().autoUpdate()}
	if old := e.readAgent(); old != nil {
		// What the users were told stays (a finished update is announced after the restart).
		a.info.Notice, a.info.LastUpdate, a.info.LastResult, a.info.Forced = old.Notice, old.LastUpdate, old.LastResult, old.Forced
	}
	if info, err := os.Stat(e.ownProgram()); err == nil {
		a.stamp = info.ModTime()
	}
	a.save()
	e.say("Update-Dienst %s gestartet", version)

	// A central opencode instance (runner.key) runs its agents from here (runner.go).
	go quiet.runnerLoop()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	for {
		a.turn()
		select {
		case <-stop:
			a.info.State, a.info.Text = "stopped", "Der Update-Dienst wurde beendet."
			a.save()
			return exitOK
		case <-time.After(agentTick):
		}
	}
}

// turn is one round of the loop: what is due is done.
func (a *agent) turn() {
	now := a.e.now()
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
		// The specialised agents assigned at the router: asked with the command, cheap (etag).
		if _, err := a.e.syncAgents(a.m, false); err != nil {
			a.e.say("Spezialisierte Agenten: %v", err)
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
	a.info.State, a.info.Text = "restarting", "Der Update-Dienst startet in der neuen Version neu …"
	a.save()
	a.e.say("Update-Dienst: neue Version, Neustart")
	a.e.restartAgentProcess()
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
	a.nextCheck = now.Add(agentCheckEvery)
	a.info.CheckedAt, a.info.NextCheck = now.Format(time.RFC3339), a.nextCheck.Format(time.RFC3339)
	set, st := e.loadSettings(), e.loadState()
	a.info.Auto = set.autoUpdate()
	a.info.FailedSerial, a.info.FailedReason = st.FailedSerial, st.FailedReason
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		a.set("error", "Der zentrale Stand ist nicht erreichbar: "+shortError(err)+" – nächster Versuch "+clock(a.nextCheck))
		return
	}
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
		a.set("setup", "Brain-Agent ist noch nicht eingerichtet – das übernimmt die IT im Admin-Bereich.")
		a.info.Pending = nil
		return
	}
	pending := a.pending(m, set, st)
	a.info.Pending = pending
	if len(pending) == 0 {
		// Nothing left to do: this state is the device's. When an update only replaced this program
		// (and restarted the service), no run wrote it down – the app showed the old state.
		if st.Serial < m.Serial {
			st.Serial = m.Serial
			e.saveState(st)
		}
		a.set("current", fmt.Sprintf("Auf dem aktuellen Stand %d.", m.Serial))
		if n := a.info.Notice; n != nil && (n.Kind != "updated" || a.older(n.At, agentNoticeKeep)) {
			a.info.Notice = nil
		}
		return
	}
	if st.FailedSerial != 0 && st.FailedSerial >= m.Serial {
		a.set("failed", fmt.Sprintf("Das Update auf Stand %d ist gescheitert und wurde zurückgenommen; es wird nicht von selbst wiederholt. „Aktualisieren“ in Brain Setup versucht es erneut.", m.Serial))
		a.notice("failed", fmt.Sprintf("failed-%d", m.Serial), "Update gescheitert",
			"Das Update von Brain-Agent ist gescheitert; der vorige Stand wurde wiederhergestellt. Du kannst normal weiterarbeiten.")
		return
	}
	if !set.autoUpdate() {
		a.set("available", fmt.Sprintf("Neuer Stand %d vorhanden – „Aktualisieren“ in Brain Setup spielt ihn ein.", m.Serial))
		a.notice("available", fmt.Sprintf("available-%d", m.Serial), "Neue Version vorhanden",
			"Für Brain-Agent gibt es ein Update. Die IT spielt es ein.")
		return
	}
	if busy := a.busy(); busy != "" {
		a.set("waiting", fmt.Sprintf("Neuer Stand %d vorhanden – Update ausstehend: %s. Es wird eingespielt, sobald 5 Minuten lang kein Chat lief (nächste Prüfung %s).",
			m.Serial, busy, clock(a.nextCheck)))
		a.notice("available", fmt.Sprintf("available-%d", m.Serial), "Neue Version vorhanden",
			"Für Brain-Agent gibt es ein Update. Es wird von selbst eingespielt, sobald 5 Minuten lang kein Chat läuft; Brain-Agent startet dabei kurz neu.")
		return
	}
	a.update(false)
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

// busy says why an update has to wait: a chat is running or ran in the last 5 minutes.
// "" when nothing is in the way. A service that does not answer has no chat running.
func (a *agent) busy() string {
	e := a.e
	a.info.Sessions, a.info.LastActivity = 0, ""
	n, err := e.activeSessions()
	if err != nil {
		return ""
	}
	a.info.Sessions = n
	if n > 0 {
		return "es läuft gerade ein Chat"
	}
	last, err := e.lastActivity()
	if err != nil || last.IsZero() {
		return ""
	}
	a.info.LastActivity = last.Format(time.RFC3339)
	if quiet := e.now().Sub(last); quiet < agentIdleNeeded {
		minutes := int(quiet.Minutes())
		if minutes < 1 {
			return "eben wurde noch gechattet"
		}
		return fmt.Sprintf("der letzte Chat war vor %d Minute%s", minutes, map[bool]string{true: "", false: "n"}[minutes == 1])
	}
	return ""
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
		a.set("setup", "Brain-Agent ist noch nicht eingerichtet – das übernimmt die IT im Admin-Bereich.")
		a.info.Notice = nil
		return
	}
	a.set("updating", "Das Update wird eingespielt …")
	a.save()
	e.say("Update-Dienst: spiele den neuen Stand ein%s", map[bool]string{true: " (vom Router erzwungen)", false: ""}[forced])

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
	a.nextCheck = now.Add(agentCheckEvery)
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
		a.set("updated", fmt.Sprintf("Stand %d um %s eingespielt.", serial, clock(now)))
		a.notice("updated", fmt.Sprintf("updated-%d", serial), "Brain-Agent aktualisiert",
			"Das Update ist eingespielt; Brain-Agent läuft im neuen Stand.")
		a.ack(commandID, "done", fmt.Sprintf("Stand %d eingespielt", serial))
	case exitDeferred:
		reason := lastLines(out.String(), "…", 2)
		a.set("waiting", fmt.Sprintf("Nicht alles eingespielt: %s – nächster Versuch %s.", orDefault(reason, "etwas war im Weg"), clock(a.nextCheck)))
		a.ack(commandID, "deferred", reason)
	default:
		reason := orDefault(lastLines(out.String(), "✗", 3), "unbekannter Fehler")
		st.FailedSerial, st.FailedAt, st.FailedReason = serial, now.Format(time.RFC3339), truncate(reason, 400)
		e.saveState(st)
		a.info.FailedSerial, a.info.FailedReason = st.FailedSerial, st.FailedReason
		a.set("failed", fmt.Sprintf("Das Update auf Stand %d ist gescheitert und wurde zurückgenommen (%s); es wird nicht von selbst wiederholt.", serial, truncate(reason, 200)))
		a.notice("failed", fmt.Sprintf("failed-%d", serial), "Update gescheitert",
			"Das Update von Brain-Agent ist gescheitert; der vorige Stand wurde wiederhergestellt. Du kannst normal weiterarbeiten.")
		a.ack(commandID, "failed", truncate(reason, 300))
	}
	a.save()
	a.report()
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
	var answer struct {
		Command *routerCommand `json:"command"`
	}
	if err := e.call(call, "GET", "device_id="+url.QueryEscape(st.DeviceID), nil, &answer); err != nil {
		return // an older router knows no commands
	}
	c := answer.Command
	if c == nil || c.Kind != "update" {
		if a.info.Forced != nil {
			// Taken back at the router before it ran.
			e.say("Update-Dienst: das erzwungene Update wurde am Router zurückgenommen")
			a.info.Forced = nil
			a.info.Notice = nil
			a.nextCheck = e.now()
		}
		return
	}
	if c.ID == st.LastCommand || (a.info.Forced != nil && a.info.Forced.ID == c.ID) {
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
	deadline := e.now().Add(grace)
	a.info.Forced = &agentForced{ID: c.ID, Deadline: deadline.Format(time.RFC3339), Message: truncate(strings.TrimSpace(c.Message), 300)}
	when := "jetzt"
	if grace >= time.Minute {
		when = "um " + clock(deadline)
	}
	a.set("forced", fmt.Sprintf("Der Administrator hat ein Update angeordnet; es wird %s eingespielt, auch wenn ein Chat läuft.", when))
	message := fmt.Sprintf("Ein neues Update wird %s eingespielt – bitte alle Arbeiten beenden. Brain-Agent startet dabei neu; eine laufende Antwort bricht ab.", when)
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
	body, _ := json.Marshal(map[string]string{"device_id": st.DeviceID, "id": id, "state": state, "detail": detail})
	if err := a.e.call(call, "POST", "", body, nil); err != nil {
		a.e.say("Rückmeldung an den Router: %v", err)
	}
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
		e.say("✓ Neue Stände werden von selbst eingespielt, sobald 5 Minuten lang kein Chat lief.")
	} else {
		e.say("✓ Neue Stände werden nur gemeldet; eingespielt wird mit »brain-setup update«.")
	}
	return exitOK
}
