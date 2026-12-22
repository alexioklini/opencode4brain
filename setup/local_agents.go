package main

// Own specialised agents and own executions (since 0.8.0).
//
// A user defines an agent in the app (a draft), tries it (a test run of the draft) and switches it
// live: from then on it is a card under »Meine Agenten«, a /command in the chat, and can be given
// executions – exactly like the agents the router assigns. Nothing of it leaves the device; handing
// an agent in for a team or for everyone comes with the stewards (router, later).
//
// An execution is the user's own way of running any agent – own, of a team or global: by hand
// with saved values, on a schedule, or on an MCP event. It follows its agent: a new version of the
// agent is the version the next run uses. »Als eigene Kopie« makes an own agent of a router agent
// instead, which no longer follows.
//
// The file is ~/.brain-setup/agents-local.json; only the app (and »brain-setup agents …«) write it.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	localAgentsFile = "agents-local.json"
	localPrefix     = "local:"
	localScope      = "local"
	localCategory   = "_local" // the group »Meine Agenten« in the app's view
	keptVersions    = 20
)

type localVersion struct {
	Version    int          `json:"version"`
	Definition specialAgent `json:"definition"`
	At         string       `json:"at"`
	Note       string       `json:"note,omitempty"`
}

type localAgent struct {
	ID       string         `json:"id"`
	Draft    specialAgent   `json:"draft"`
	Live     *specialAgent  `json:"live,omitempty"` // the version in use; nil: not live
	Versions []localVersion `json:"versions,omitempty"`
	From     string         `json:"from,omitempty"` // copied from a router agent: id@version
	Created  string         `json:"created"`
	Updated  string         `json:"updated"`
}

// lastVersion: the newest version ever switched live (also when it is offline now).
func (l *localAgent) lastVersion() int {
	n := 0
	for _, v := range l.Versions {
		if v.Version > n {
			n = v.Version
		}
	}
	return n
}

type localExecution struct {
	ID       string            `json:"id"`
	Agent    string            `json:"agent"` // agentKey: local:<id> or the router's id
	Name     string            `json:"name,omitempty"`
	Mode     string            `json:"mode"` // manual | schedule | event
	Schedule *agentSchedule    `json:"schedule,omitempty"`
	Event    *agentEvent       `json:"event,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
	Notify   *execNotify       `json:"notify,omitempty"` // an evaluation: »Nur melden, wenn« (board_fetch.go)
	Created  string            `json:"created"`
}

type localData struct {
	Agents     []localAgent     `json:"agents"`
	Executions []localExecution `json:"executions"`
	Wissen     []wikiSchedule   `json:"wissen,omitempty"` // corpora kept up to date on a schedule (wissen.go)
}

var localMu sync.Mutex

// agentKey names an agent across both sources: local agents may carry the id of a router agent.
func agentKey(a specialAgent) string {
	if a.Scope == localScope {
		return localPrefix + a.ID
	}
	return a.ID
}

func (e *env) localFile() string { return filepath.Join(e.base, localAgentsFile) }

func (e *env) readLocal() (*localData, error) {
	data, err := os.ReadFile(e.localFile())
	out := &localData{Agents: []localAgent{}, Executions: []localExecution{}}
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("%s ist kein gültiges JSON: %v", localAgentsFile, err)
	}
	if out.Agents == nil {
		out.Agents = []localAgent{}
	}
	if out.Executions == nil {
		out.Executions = []localExecution{}
	}
	return out, nil
}

func (e *env) writeLocal(d *localData) error {
	text, _ := json.MarshalIndent(d, "", "  ")
	os.MkdirAll(e.base, 0o700)
	return writeAtomic(e.localFile(), append(text, '\n'), 0o600)
}

// changeLocal reads, changes and writes the file under one lock.
func (e *env) changeLocal(f func(d *localData) error) error {
	localMu.Lock()
	defer localMu.Unlock()
	d, err := e.readLocal()
	if err != nil {
		return err
	}
	if err := f(d); err != nil {
		return err
	}
	return e.writeLocal(d)
}

func (d *localData) agent(id string) *localAgent {
	for i := range d.Agents {
		if d.Agents[i].ID == id {
			return &d.Agents[i]
		}
	}
	return nil
}

func (d *localData) execution(id string) *localExecution {
	for i := range d.Executions {
		if d.Executions[i].ID == id {
			return &d.Executions[i]
		}
	}
	return nil
}

// liveAgents: the own agents that are live, as definitions.
func (d *localData) liveAgents() []specialAgent {
	var out []specialAgent
	for _, l := range d.Agents {
		if l.Live != nil {
			def := *l.Live
			def.Scope = localScope
			out = append(out, def)
		}
	}
	return out
}

// allAgents: the router's agents, then the own live ones.
func (e *env) allAgents() []specialAgent {
	var out []specialAgent
	if defs, err := e.specialAgents(); err == nil {
		out = append(out, defs...)
	}
	if d, err := e.readLocal(); err == nil {
		out = append(out, d.liveAgents()...)
	}
	return out
}

// findAgent finds an agent by its key; with »draft« an own agent's draft (for its test run).
func (e *env) findAgent(key string, draft bool) (*specialAgent, error) {
	if id, ok := strings.CutPrefix(key, localPrefix); ok {
		d, err := e.readLocal()
		if err != nil {
			return nil, err
		}
		l := d.agent(id)
		switch {
		case l == nil:
			return nil, errors.New("gibt es nicht mehr – wurde gelöscht")
		case draft:
			def := l.Draft
			def.ID, def.Scope, def.Draft, def.Version = id, localScope, true, l.lastVersion()+1
			return &def, nil
		case l.Live == nil:
			return nil, fmt.Errorf("„%s“ ist noch nicht freigeschaltet", l.Draft.Name)
		}
		def := *l.Live
		def.Scope = localScope
		return &def, nil
	}
	return e.specialAgent(key)
}

// ---- checking a definition --------------------------------------------------------------------

var (
	inputID    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	inputTypes = map[string]bool{"text": true, "textarea": true, "date": true, "select": true, "file": true, "folder": true}
	effects    = map[string]bool{"allow": true, "ask": true, "deny": true}
	cronField  = regexp.MustCompile(`^[0-9*/,\-]+$`)
)

// checkDefinition: what must hold before an agent goes live (a draft may be incomplete).
func checkDefinition(def specialAgent) []string {
	var problems []string
	if !commandName.MatchString(def.ID) {
		problems = append(problems, "Der Name braucht Buchstaben oder Ziffern")
	}
	if strings.TrimSpace(def.Name) == "" {
		problems = append(problems, "Bitte einen Namen angeben")
	}
	if strings.TrimSpace(def.Prompt) == "" {
		problems = append(problems, "Bitte beschreiben, was der Agent tun soll")
	}
	if def.Icon != "" && (len(def.Icon) > 20<<10 || !strings.HasPrefix(strings.TrimSpace(def.Icon), "<svg")) {
		problems = append(problems, "Das Symbol ist zu groß oder kein Bild")
	}
	seen := map[string]bool{}
	for i, in := range def.Inputs {
		label := fmt.Sprintf("%d. Feld", i+1)
		if in.Label != "" {
			label = "Feld „" + in.Label + "“"
		}
		switch {
		case !inputID.MatchString(in.ID):
			problems = append(problems, label+": bitte anders benennen")
		case seen[in.ID]:
			problems = append(problems, label+": gibt es zweimal")
		}
		seen[in.ID] = true
		if strings.TrimSpace(in.Label) == "" {
			problems = append(problems, label+": Bezeichnung fehlt")
		}
		if !inputTypes[in.Type] {
			problems = append(problems, label+": unbekannte Art")
		}
		if in.Type == "select" && len(in.Options) == 0 {
			problems = append(problems, label+": bitte die Möglichkeiten eintragen")
		}
	}
	switch def.Output.Type {
	case "text":
	case "file":
		if strings.TrimSpace(def.Output.Folder) == "" || strings.TrimSpace(def.Output.Name) == "" {
			problems = append(problems, "Ergebnis als Datei: bitte Ordner und Dateiname angeben")
		}
	case "board":
		// The page itself is checked by the plugin (checkAgent).
		if !hasJSON(def.Board) {
			problems = append(problems, "Ergebnis als KI-Applikation: die Seite fehlt")
		} else if len(def.Board) > 64<<10 {
			problems = append(problems, "Die Seite der KI-Applikation ist zu groß")
		}
	default:
		problems = append(problems, "Bitte wählen, wie das Ergebnis kommen soll")
	}
	if strings.TrimSpace(def.Fetch) != "" && def.Output.Type != "board" {
		problems = append(problems, "Ein Programm zum Datenholen gibt es nur bei KI-Applikationen")
	}
	if k := def.Knowledge; k != nil {
		if len(k.Collections) > 50 {
			problems = append(problems, "Wissen: höchstens 50 Sammlungen")
		}
		for _, c := range k.Collections {
			if !validWikiName(nfcName(c)) {
				problems = append(problems, "Wissen: „"+c+"“ ist kein Name einer Sammlung")
			}
		}
	}
	if c := def.Capabilities; c != nil {
		problems = append(problems, cleanCaps(c)...)
		for _, name := range c.Knowledge {
			if !validWikiName(nfcName(name)) {
				problems = append(problems, "Wissen: „"+name+"“ ist kein Name einer Sammlung")
			}
		}
	}
	for i, raw := range def.Permissions {
		var p struct{ Action, Resource, Effect string }
		if json.Unmarshal(raw, &p) != nil || p.Action == "" || !effects[p.Effect] {
			problems = append(problems, fmt.Sprintf("Recht %d ist unvollständig", i+1))
		}
	}
	if len(def.Model) > 0 && string(def.Model) != "null" {
		var m struct {
			ID       string `json:"id"`
			Provider string `json:"providerID"`
		}
		if json.Unmarshal(def.Model, &m) != nil || m.ID == "" || m.Provider == "" {
			problems = append(problems, "Das gewählte Modell ist unvollständig")
		}
	}
	return problems
}

// cronParts: an own execution may run at several fixed times with different minutes – several
// cron expressions separated by »;«, one opencode automation each.
func cronParts(cron string) []string {
	var out []string
	for _, p := range strings.Split(cron, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func checkCron(cron string) bool {
	parts := cronParts(cron)
	if len(parts) == 0 || len(parts) > 24 {
		return false
	}
	for _, p := range parts {
		if !checkOneCron(p) {
			return false
		}
	}
	return true
}

func checkOneCron(cron string) bool {
	f := strings.Fields(cron)
	if len(f) != 5 {
		return false
	}
	for _, x := range f {
		if !cronField.MatchString(x) {
			return false
		}
	}
	return true
}

// checkExecution: the plan is complete and the agent's required fields are given (a file can
// not be asked of a schedule).
func checkExecution(x localExecution, def *specialAgent) []string {
	var problems []string
	switch x.Mode {
	case "manual":
	case "schedule":
		if x.Schedule == nil || !checkCron(x.Schedule.Cron) {
			problems = append(problems, "Bitte Tage und Uhrzeit wählen")
		} else if x.Schedule.TZ != "" {
			if _, err := time.LoadLocation(x.Schedule.TZ); err != nil {
				problems = append(problems, "Unbekannte Zeitzone")
			}
		}
	case "event":
		if x.Event == nil || strings.TrimSpace(x.Event.Server) == "" || strings.TrimSpace(x.Event.Event) == "" {
			problems = append(problems, "Bitte angeben, bei welchem Ereignis der Agent starten soll")
		} else if len(x.Event.Args) > 0 && !json.Valid(x.Event.Args) {
			problems = append(problems, "Die Angaben zum Ereignis sind unvollständig")
		}
	default:
		problems = append(problems, "Bitte wählen, wann der Agent laufen soll")
	}
	if def == nil {
		return append(problems, "Diesen Agenten gibt es nicht mehr")
	}
	problems = append(problems, checkNotify(x.Notify, def)...)
	if x.Mode == "manual" {
		return problems
	}
	for _, in := range def.Inputs {
		v := strings.TrimSpace(x.Values[in.ID])
		if v == "" {
			v = strings.TrimSpace(in.Default)
		}
		if in.Required && v == "" && !(x.Mode == "event") {
			problems = append(problems, "„"+in.Label+"“ fehlt – bei regelmäßigen Läufen fragt niemand nach")
		}
	}
	return problems
}

func newID(prefix string) string {
	b := make([]byte, 5)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// ---- changes from the app ------------------------------------------------------------------

type problemList []string

func (p problemList) Error() string { return strings.Join(p, " · ") }

// saveLocalDraft stores the draft of an own agent; a new id makes a new agent. The id of an
// agent that was live once stays: executions and runs name it.
func (e *env) saveLocalDraft(def specialAgent, from string) (*localAgent, error) {
	def.Scope, def.Key, def.Draft, def.Version, def.Run = "", "", false, 0, agentRunMode{}
	def.ID = strings.TrimSpace(def.ID)
	if !commandName.MatchString(def.ID) {
		return nil, problemList{"Der Name braucht Buchstaben oder Ziffern"}
	}
	var saved localAgent
	err := e.changeLocal(func(d *localData) error {
		now := e.now().Format(time.RFC3339)
		l := d.agent(def.ID)
		if l == nil {
			if from == "" && def.Name == "" {
				def.Name = def.ID
			}
			d.Agents = append(d.Agents, localAgent{ID: def.ID, Created: now, From: from})
			l = &d.Agents[len(d.Agents)-1]
		}
		l.Draft, l.Updated = def, now
		saved = *l
		return nil
	})
	return &saved, err
}

// goLive switches the draft live as the next version.
func (e *env) goLive(id, note string) (*localAgent, error) {
	var saved localAgent
	err := e.changeLocal(func(d *localData) error {
		l := d.agent(id)
		if l == nil {
			return fmt.Errorf("Diesen Agenten gibt es nicht mehr")
		}
		def := l.Draft
		def.ID = id
		if p := e.checkAgent(def); len(p) > 0 {
			return problemList(p)
		}
		if l.Live != nil && sameDefinition(*l.Live, def) {
			return fmt.Errorf("Es gibt keine Änderungen zum Freischalten")
		}
		def.Version = l.lastVersion() + 1
		now := e.now().Format(time.RFC3339)
		l.Live, l.Updated = &def, now
		l.Versions = append(l.Versions, localVersion{Version: def.Version, Definition: def, At: now, Note: strings.TrimSpace(note)})
		if len(l.Versions) > keptVersions {
			l.Versions = l.Versions[len(l.Versions)-keptVersions:]
		}
		saved = *l
		return nil
	})
	return &saved, err
}

func sameDefinition(a, b specialAgent) bool {
	a.Version, b.Version = 0, 0
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return reflect.DeepEqual(ja, jb)
}

// takeOffline: the agent is no card and no command any more; its executions wait.
func (e *env) takeOffline(id string) error {
	return e.changeLocal(func(d *localData) error {
		l := d.agent(id)
		if l == nil {
			return fmt.Errorf("Diesen Agenten gibt es nicht mehr")
		}
		l.Live, l.Updated = nil, e.now().Format(time.RFC3339)
		return nil
	})
}

// restoreVersion copies a version into the draft.
func (e *env) restoreVersion(id string, version int) error {
	return e.changeLocal(func(d *localData) error {
		l := d.agent(id)
		if l == nil {
			return fmt.Errorf("Diesen Agenten gibt es nicht mehr")
		}
		for _, v := range l.Versions {
			if v.Version == version {
				l.Draft, l.Updated = v.Definition, e.now().Format(time.RFC3339)
				l.Draft.Version = 0
				return nil
			}
		}
		return fmt.Errorf("Diese Fassung gibt es nicht mehr")
	})
}

// deleteLocal removes an own agent and its executions – and, for a KI-Applikation, its states and
// finished runs: a new one under the same id began with the old figures (win-test, beta 133).
func (e *env) deleteLocal(id string) error {
	err := e.changeLocal(func(d *localData) error {
		keep := d.Agents[:0]
		for _, l := range d.Agents {
			if l.ID != id {
				keep = append(keep, l)
			}
		}
		d.Agents = keep
		xs := d.Executions[:0]
		for _, x := range d.Executions {
			if x.Agent != localPrefix+id {
				xs = append(xs, x)
			}
		}
		d.Executions = xs
		return nil
	})
	if err == nil {
		e.forgetLocalHistory(localPrefix + id)
	}
	return err
}

// forgetLocalHistory: the states folder and the finished runs of a deleted own agent; a run still
// going stays and ends as usual.
func (e *env) forgetLocalHistory(key string) {
	if !strings.HasPrefix(key, localPrefix) || strings.TrimPrefix(key, localPrefix) == "" {
		return
	}
	os.RemoveAll(e.boardFolder(key))
	runsMu.Lock()
	defer runsMu.Unlock()
	list := e.loadRuns()
	keep := list[:0]
	for _, r := range list {
		if r.Agent != key || r.State == "running" || r.State == "waiting" {
			keep = append(keep, r)
		}
	}
	if len(keep) == len(list) {
		return
	}
	data, _ := json.MarshalIndent(keep, "", "  ")
	writeAtomic(e.runsFile(), data, 0o600)
}

// copyAgent makes an own draft of any agent: it no longer follows the original.
func (e *env) copyAgent(key string) (*localAgent, error) {
	def, err := e.findAgent(key, false)
	if err != nil {
		return nil, err
	}
	d, err := e.readLocal()
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(def.ID, "-kopie")
	if len(base) > 32 {
		base = base[:32]
	}
	id := base + "-kopie"
	for i := 2; d.agent(id) != nil; i++ {
		id = fmt.Sprintf("%s-kopie%d", base, i)
	}
	copy := *def
	copy.ID, copy.Name = id, def.Name+" (Kopie)"
	return e.saveLocalDraft(copy, fmt.Sprintf("%s@%d", key, def.Version))
}

// sharedFrom marks an own agent that a colleague shared (From: »shared:<name>«).
const sharedFrom = "shared:"

// adoptShared takes a colleague's agent as an own draft (not live): one shared again by the same
// colleague replaces that draft; another one of the same id gets a free one.
func (e *env) adoptShared(def specialAgent, from string) (*localAgent, error) {
	from = strings.TrimSpace(from)
	if from == "" {
		from = "Kollege"
	}
	d, err := e.readLocal()
	if err != nil {
		return nil, err
	}
	base := strings.TrimSpace(def.ID)
	if !commandName.MatchString(base) {
		base = "geteilt"
	}
	if len(base) > 34 {
		base = base[:34]
	}
	id := base
	for i := 2; ; i++ {
		l := d.agent(id)
		if l == nil || l.From == sharedFrom+from {
			break
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
	def.ID = id
	return e.saveLocalDraft(def, sharedFrom+from)
}

// saveExecution adds or changes an own execution; an empty id makes a new one.
func (e *env) saveExecution(x localExecution) (*localExecution, error) {
	def, _ := e.findAgent(x.Agent, false)
	if p := checkExecution(x, def); len(p) > 0 {
		return nil, problemList(p)
	}
	// The trigger as it stood: a new or changed one names an event its connector offers, and
	// the automation of a changed one is made anew (faehigkeiten_events.go).
	var before *localExecution
	if d, err := e.readLocal(); err == nil && x.ID != "" {
		if have := d.execution(x.ID); have != nil {
			copy := *have
			before = &copy
		}
	}
	if p := e.checkEvent(x, before); len(p) > 0 {
		return nil, problemList(p)
	}
	if x.Mode == "event" && x.Event != nil && string(bytes.TrimSpace(x.Event.Args)) == "null" {
		x.Event.Args = nil
	}
	if x.Mode != "schedule" {
		x.Schedule = nil
	}
	if x.Mode != "event" {
		x.Event = nil
	}
	if x.Notify != nil {
		x.Notify.Value, x.Notify.Label = strings.TrimSpace(x.Notify.Value), strings.TrimSpace(x.Notify.Label)
	}
	if x.Schedule != nil && x.Schedule.TZ == "" {
		x.Schedule.TZ = "Europe/Vienna"
	}
	x.Name = strings.TrimSpace(x.Name)
	if x.Name == "" {
		x.Name = def.Name
	}
	err := e.changeLocal(func(d *localData) error {
		if x.ID == "" {
			x.ID, x.Created = newID("x"), e.now().Format(time.RFC3339)
			d.Executions = append(d.Executions, x)
			return nil
		}
		have := d.execution(x.ID)
		if have == nil {
			return fmt.Errorf("Diese Ausführung gibt es nicht mehr")
		}
		x.Created = have.Created
		*have = x
		return nil
	})
	if err == nil && before != nil && before.Mode == "event" && before.Event != nil && x.Event != nil && !sameEvent(before.Event, x.Event) {
		e.redoEvent(x.ID)
	}
	return &x, err
}

func (e *env) deleteExecution(id string) error {
	return e.changeLocal(func(d *localData) error {
		keep := d.Executions[:0]
		for _, x := range d.Executions {
			if x.ID != id {
				keep = append(keep, x)
			}
		}
		d.Executions = keep
		return nil
	})
}

// executionAgent: the agent of an execution with the execution's values in its plan.
func (e *env) executionAgent(id string) (*localExecution, *specialAgent, error) {
	d, err := e.readLocal()
	if err != nil {
		return nil, nil, err
	}
	x := d.execution(id)
	if x == nil {
		return nil, nil, fmt.Errorf("unbekannte Ausführung %q", id)
	}
	def, err := e.findAgent(x.Agent, false)
	if err != nil {
		return x, nil, err
	}
	return x, def, nil
}

// ---- in step with opencode ---------------------------------------------------------------

// commandAgents: the agents that get a /command – the router's, then own live ones whose id no
// router agent uses (the router's wins). Evaluations get none: they are opened under »Auswertungen«.
func (e *env) commandAgents(router []specialAgent) []specialAgent {
	out := []specialAgent{}
	taken := map[string]bool{}
	for _, a := range router {
		taken[a.ID] = true
		if a.Output.Type != "board" {
			out = append(out, a)
		}
	}
	if d, err := e.readLocal(); err == nil {
		for _, a := range d.liveAgents() {
			if !taken[a.ID] && a.Output.Type != "board" {
				out = append(out, a)
			}
		}
	}
	return out
}

// syncLocalMu: one sync at a time. Saves start it in the background; two at once both found an
// automation missing and created it twice (win-test, beta 133: »Automation angelegt: 2«).
var syncLocalMu sync.Mutex

// syncLocal brings commands and automations in step after a change in the app.
func (e *env) syncLocal() {
	syncLocalMu.Lock()
	defer syncLocalMu.Unlock()
	data, err := e.readAgentsData()
	if err != nil || data == nil {
		data = &agentsData{}
	}
	e.syncCommands(e.commandAgents(data.Agents))
	e.syncSkill()
	e.syncAutomations(data, e.loadState().DeviceID)
}

var execTag = regexp.MustCompile(`\(brain-exec ([a-z0-9]+)@([0-9a-z-]+)\)$`)

func execAutomationName(x localExecution, def specialAgent) string {
	ver := fmt.Sprint(def.Version)
	if def.Draft {
		ver = "test" + ver
	}
	if def.Scope == localScope {
		ver = "l" + ver
	}
	return fmt.Sprintf("Brain-Agent %s (brain-exec %s@%s)", x.Name, x.ID, ver)
}

// eventsTriedFile: the event automations of own executions asked for once (id@version); apart
// from agents-local.json, which only the app writes.
func (e *env) eventsTriedFile() string { return filepath.Join(e.base, "events-tried.json") }

func (e *env) eventTried(tag string) bool {
	var tried []string
	if data, err := os.ReadFile(e.eventsTriedFile()); err == nil {
		json.Unmarshal(data, &tried)
	}
	for _, t := range tried {
		if t == tag {
			return true
		}
	}
	tried = append(tried, tag)
	if len(tried) > 200 {
		tried = tried[len(tried)-200:]
	}
	data, _ := json.Marshal(tried)
	writeAtomic(e.eventsTriedFile(), data, 0o600)
	return false
}

// sameEvent: the same connector, event and filters.
func sameEvent(a, b *agentEvent) bool {
	args := func(raw json.RawMessage) []byte {
		if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
			return []byte(`{}`)
		}
		return raw
	}
	return a.Server == b.Server && a.Event == b.Event && sameJSON(args(a.Args), args(b.Args))
}
