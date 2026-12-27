package main

// The chat in the app window (since setup 0.7.0). The left list of the window – chats,
// automations, specialised agents – comes from the opencode background service over its HTTP
// interface; the right side shows the service's own web interface, reduced to the session,
// through the proxy of chat_proxy.go. No terminal is needed any more; it stays possible for
// whoever wants it (opencode's desktop app is no longer shipped since 0.36.0, desktop_alt.go).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ocService is the running background service: its address and password, as opencode writes
// them to service.json.
type ocService struct {
	ID       string `json:"id"` // of this run: a new one with every start
	URL      string `json:"url"`
	Password string `json:"password"`
}

var (
	ocMu     sync.Mutex
	ocCached *ocService
)

// serviceFiles: where opencode keeps service.json (its state folder, XDG on every system).
func (e *env) serviceFiles() []string {
	var list []string
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		list = append(list, filepath.Join(x, "opencode", "service.json"))
	}
	list = append(list, filepath.Join(e.home, ".local", "state", "opencode", "service.json"))
	if e.goos == "windows" {
		if x := os.Getenv("LOCALAPPDATA"); x != "" {
			list = append(list, filepath.Join(x, "opencode", "service.json"))
		}
	}
	return list
}

func readServiceFile(files []string) *ocService {
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s ocService
		if json.Unmarshal(data, &s) == nil && strings.HasPrefix(s.URL, "http://127.0.0.1:") {
			s.URL = strings.TrimRight(s.URL, "/")
			return &s
		}
	}
	return nil
}

func (s *ocService) request(method, path string, body io.Reader, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest(method, s.URL+path, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("opencode", s.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return (&http.Client{Timeout: timeout}).Do(req)
}

func (s *ocService) alive() bool {
	res, err := s.request("GET", "/api/info", nil, 3*time.Second)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// opencodeService finds the running service; one that does not run is started.
func (e *env) opencodeService() (*ocService, error) {
	ocMu.Lock()
	defer ocMu.Unlock()
	if ocCached != nil {
		return ocCached, nil
	}
	if s := readServiceFile(e.serviceFiles()); s != nil && s.alive() {
		ocCached = s
		return s, nil
	}
	if !exists(e.cliPath()) {
		return nil, fmt.Errorf("Brain-Agent ist auf diesem Gerät nicht installiert")
	}
	e.run(90*time.Second, e.cliPath(), "service", "start")
	for i := 0; i < 20; i++ {
		if s := readServiceFile(e.serviceFiles()); s != nil && s.alive() {
			ocCached = s
			return s, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil, fmt.Errorf("Der Brain-Agent-Dienst antwortet nicht")
}

// forgetService: the service went away or started anew (new address, new password).
func forgetService(s *ocService) {
	ocMu.Lock()
	if ocCached == s {
		ocCached = nil
	}
	ocMu.Unlock()
}

// ocRaw: as oc, but the whole answer (also its cursor) goes into out.
func (e *env) ocRaw(method, path string, out any) error {
	var raw json.RawMessage
	if err := e.oc(method, path, nil, &ocWhole{&raw}); err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// ocWhole asks oc for the whole answer instead of its "data".
type ocWhole struct{ raw *json.RawMessage }

// oc calls the service's HTTP interface; data receives the answer's "data".
func (e *env) oc(method, path string, body, data any) error {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	for attempt := 0; attempt < 2; attempt++ {
		s, err := e.opencodeService()
		if err != nil {
			return err
		}
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		res, err := s.request(method, path, reader, 20*time.Second)
		if err != nil {
			forgetService(s)
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 32<<20))
		res.Body.Close()
		if res.StatusCode == 401 {
			forgetService(s)
			continue
		}
		if res.StatusCode >= 300 {
			var m struct {
				Message string `json:"message"`
			}
			json.Unmarshal(raw, &m)
			if m.Message == "" {
				m.Message = fmt.Sprintf("HTTP %d", res.StatusCode)
			}
			return fmt.Errorf("Brain-Agent-Dienst: %s", m.Message)
		}
		if data == nil {
			return nil
		}
		if whole, ok := data.(*ocWhole); ok {
			*whole.raw = append(json.RawMessage(nil), raw...)
			return nil
		}
		var wrap struct {
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &wrap) != nil || len(wrap.Data) == 0 {
			return fmt.Errorf("unerwartete Antwort des Dienstes auf %s", path)
		}
		return json.Unmarshal(wrap.Data, data)
	}
	return fmt.Errorf("Der Brain-Agent-Dienst antwortet nicht")
}

// ---- chats ---------------------------------------------------------------------------------

type ocSession struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID"`
	Title    string `json:"title"`
	Outcome  string `json:"outcome"`
	Time     struct {
		Created  int64 `json:"created"`
		Updated  int64 `json:"updated"`
		Busy     int64 `json:"busy"`
		Idle     int64 `json:"idle"`
		Viewed   int64 `json:"viewed"`
		Archived int64 `json:"archived"`
	} `json:"time"`
	Metadata map[string]any `json:"metadata"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Directory string `json:"directory"`
}

func (s ocSession) dir() string {
	if s.Location.Directory != "" {
		return s.Location.Directory
	}
	return s.Directory
}

// chatItem is one chat of the left list.
type chatItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Directory string `json:"directory"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
	State     string `json:"state"` // idle · busy · waiting · failed
	Unread    bool   `json:"unread"`
	Ask       string `json:"ask,omitempty"`   // what a waiting chat asks for
	Error     string `json:"error,omitempty"` // why a run failed
	Agent     string `json:"agent,omitempty"` // the specialised agent that started it
	Trigger   string `json:"trigger,omitempty"`
	Due       string `json:"due,omitempty"`     // »Chats aufräumen« deletes it then (aufraeumen.go)
	Kept      bool   `json:"kept,omitempty"`    // marked »Behalten«
	Project   string `json:"project,omitempty"` // its project (projekte.go); one that is gone counts as none
	hidden    bool   // a run kept out of the list (hiddenRun)
}

// ---- runs that are not chats (docs/plan-ansichten.md, »Chatliste«, step 4.3b) -------------------
//
// A run of an evaluation and a run of an agent started by a schedule or an event carries
// metadata.view: it is not shown in the list of chats, and once it is over (its state taken over,
// its result there, or failed) it is archived. It shows up only while it needs the user (a
// permission or a question open) or after »Im Chat nachfragen« opened it (metadata.kept). Agents
// started by hand stay chats as before.

// viewRun: a run of this kind is not a chat.
func viewRun(board bool, trigger string) bool {
	return board || trigger == "schedule" || trigger == "event"
}

// hiddenRun: the session of such a run, not opened by the user.
func hiddenRun(meta map[string]any) bool {
	view, _ := meta["view"].(bool)
	kept, _ := meta["kept"].(bool)
	return view && !kept
}

// archiveViewRun: a run of this kind that is over goes to the archive (not one the user opened).
func (e *env) archiveViewRun(r agentRun) {
	if r.SessionID == "" || !viewRun(r.Board, r.Trigger) || r.State == "running" || r.State == "waiting" {
		return
	}
	var s ocSession
	if e.api("session.get", map[string]string{"sessionID": r.SessionID}, nil, &s) == nil {
		if kept, _ := s.Metadata["kept"].(bool); kept {
			return
		}
	}
	if err := e.api("session.update", map[string]string{"sessionID": r.SessionID}, map[string]any{"archived": true}, nil); err != nil {
		e.say("Lauf %s nicht archiviert: %v", r.SessionID, err)
	}
}

// keepRun: the user opened a run's session (»Im Chat nachfragen«) – back from the archive, and in
// the list from now on.
func (e *env) keepRun(id string) error {
	var s ocSession
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s); err != nil {
		return err
	}
	meta := map[string]any{}
	for k, v := range s.Metadata {
		meta[k] = v
	}
	meta["kept"] = true
	return e.oc("PATCH", "/api/session/"+url.PathEscape(id), map[string]any{"archived": false, "metadata": meta}, nil)
}

type chatState struct {
	mu      sync.Mutex
	parents map[string]string // session → parent (sub-sessions of a waiting chat)
	fresh   map[string]bool   // opened empty by »Neuer Chat«; removed again if left empty
}

// rootOf: the chat a (sub-)session belongs to.
func (a *appServer) rootOf(id string, roots map[string]*chatItem) string {
	for i := 0; i < 5 && id != ""; i++ {
		if roots[id] != nil {
			return id
		}
		a.chat.mu.Lock()
		parent, known := a.chat.parents[id]
		a.chat.mu.Unlock()
		if !known {
			var s ocSession
			if a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s) != nil {
				return ""
			}
			parent = s.ParentID
			a.chat.mu.Lock()
			a.chat.parents[id] = parent
			a.chat.mu.Unlock()
		}
		id = parent
	}
	return ""
}

// chatsView: every chat of the service (newest change first), its state, and the folders worked
// in lately.
func (a *appServer) chatsView() (map[string]any, error) {
	e := a.base
	var list []ocSession
	if err := e.oc("GET", "/api/session?limit=400&order=desc&archived=false&parentID=null", nil, &list); err != nil {
		return nil, err
	}
	var active map[string]json.RawMessage
	e.oc("GET", "/api/session/active", nil, &active)
	runs := map[string]agentRun{}
	for _, r := range a.allRuns() {
		if _, ok := runs[r.SessionID]; !ok {
			runs[r.SessionID] = r
		}
	}
	items := []*chatItem{}
	byID := map[string]*chatItem{}
	opened := e.openedChats()
	projects, projectsErr := e.loadProjects()
	if projectsErr != nil {
		projects = &projectData{Projects: []project{}}
	}
	projects = projects.active()
	for _, s := range list {
		if s.ParentID != "" || s.Time.Archived != 0 {
			continue
		}
		if setup, _ := s.Metadata["setup"].(bool); setup {
			continue // the session that sets up an event automation
		}
		mine, _ := s.Metadata[projectKey].(string)
		if projects.find(mine) == nil {
			mine = ""
		}
		c := &chatItem{Project: mine, ID: s.ID, Title: plainTitle(s.Title), Directory: s.dir(), Created: s.Time.Created, Updated: s.Time.Updated, State: "idle",
			hidden: hiddenRun(s.Metadata)}
		if c.Updated == 0 {
			c.Updated = c.Created
		}
		if agentID, _ := s.Metadata["brainAgent"].(string); agentID != "" {
			c.Agent = agentID
			c.Trigger, _ = s.Metadata["trigger"].(string)
		}
		// a task held back by the check (block, »Nicht ausführen«) is no failure (Beta 239)
		if s.Outcome == "failed" && !e.taskWithheld(s.ID, s.Time.Idle) {
			c.State = "failed"
		}
		if r, ok := runs[s.ID]; ok && r.State == "failed" {
			c.State, c.Error = "failed", r.Error
		}
		// read: shown by opencode's own view, or opened in Brain Agent's window (its own chat view
		// since 0.35.7 tells opencode nothing – the dot stayed, Brain Agent 20.12.)
		c.Unread = s.Time.Idle > 0 && s.Time.Idle > max(s.Time.Viewed, opened[s.ID])
		items = append(items, c)
		byID[s.ID] = c
	}
	// Running chats, and those waiting for an answer (a permission or a question, also in a
	// sub-session).
	for id := range active {
		root := a.rootOf(id, byID)
		if root == "" {
			continue
		}
		c := byID[root]
		if c.State != "waiting" {
			c.State = "busy"
		}
		var asks []struct {
			Action    string   `json:"action"`
			Resources []string `json:"resources"`
		}
		if e.oc("GET", "/api/session/"+url.PathEscape(id)+"/permission", nil, &asks) == nil && len(asks) > 0 {
			c.State = "waiting"
			c.Ask = "Freigabe: " + asks[0].Action
			if len(asks[0].Resources) > 0 && asks[0].Resources[0] != "*" {
				c.Ask += " – " + truncate(strings.Join(asks[0].Resources, ", "), 80)
			}
			continue
		}
		var forms []json.RawMessage
		if e.oc("GET", "/api/session/"+url.PathEscape(id)+"/form", nil, &forms) == nil && len(forms) > 0 {
			c.State, c.Ask = "waiting", "Rückfrage"
		}
	}
	// A chat whose newest answer is a form not sent yet waits for the user (board_chat_form.go).
	a.formsWaiting(items)
	// Runs of evaluations and automatic agents only while they need the user (4.3b).
	shown := []*chatItem{}
	for _, c := range items {
		if !c.hidden || c.State == "waiting" {
			shown = append(shown, c)
		}
	}
	items = shown
	sort.SliceStable(items, func(i, j int) bool { return items[i].Updated > items[j].Updated })

	var folders []string
	seen := map[string]bool{}
	for _, c := range items {
		key := strings.ToLower(filepath.Clean(c.Directory))
		if c.Directory == "" || seen[key] {
			continue
		}
		seen[key] = true
		if temporary(c.Directory) || strings.Contains(c.Directory, string(filepath.Separator)+".brain-setup") || !isDir(c.Directory) {
			continue
		}
		folders = append(folders, c.Directory)
		if len(folders) == 8 {
			break
		}
	}
	dues, kept := a.chatDues(list)
	for _, c := range items {
		c.Due, c.Kept = dues[c.ID], kept[c.ID]
	}
	view := map[string]any{"chats": items, "folders": folders, "home": e.home, "projekte": projects.Projects, "standard": projects.Default, "basis": e.baseHomes()}
	if projectsErr != nil {
		view["projekteFehler"] = projectsErr.Error()
	}
	return view, nil
}

// chatTitles: the titles of chats by id, for the remembered PII decisions of single chats that
// the list on the left does not hold (older or archived ones). Unknown ids are left out.
var chatIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func (e *env) chatTitles(ids []string) map[string]string {
	titles := map[string]string{}
	for i, id := range ids {
		if i == 100 {
			break
		}
		if !chatIDPattern.MatchString(id) {
			continue
		}
		var s ocSession
		if e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s) == nil {
			titles[id] = s.Title
		}
	}
	return titles
}

// newChat opens an empty chat in the folder; the app shows it at once.
func (a *appServer) newChat(dir string) (string, string, error) {
	e := a.base
	dir, err := e.workDir(dir)
	if err != nil {
		return "", "", err
	}
	var s ocSession
	if err := e.oc("POST", "/api/session", map[string]any{"location": map[string]string{"directory": dir}}, &s); err != nil {
		return "", "", err
	}
	a.chat.mu.Lock()
	a.chat.fresh[s.ID] = true
	a.chat.mu.Unlock()
	return s.ID, dir, nil
}

// ---- an evaluation in the chat (docs/plan-ansichten.md, step 4.4b) -----------------------------

const (
	boardQuestionMax = 2000  // the user's question
	boardContextMax  = 12000 // what the window sends of the cut-out shown: filters and rows
)

// chatWith opens a chat in the folder (the home folder if it is gone) and sends the text as the
// user's first message.
func (a *appServer) chatWith(dir, text string) (string, error) {
	e := a.base
	dir, err := e.workDir(dir)
	if err != nil {
		dir = e.home
	}
	var s ocSession
	if err := e.oc("POST", "/api/session", map[string]any{"location": map[string]string{"directory": dir}}, &s); err != nil {
		return "", err
	}
	if err := e.oc("POST", "/api/session/"+url.PathEscape(s.ID)+"/prompt", map[string]any{"text": text}, nil); err != nil {
		return "", err
	}
	return s.ID, nil
}

// changeInChat: »Im Chat ändern« – a new chat with the task; the skill brain-ansichten knows how
// (the key names the agent for the model).
func (a *appServer) changeInChat(key, dir string) (string, error) {
	def, err := a.base.findAgent(key, true)
	if err != nil {
		return "", err
	}
	if def.Scope != localScope {
		return "", fmt.Errorf("Diese KI-Applikation lässt sich hier nicht ändern.")
	}
	return a.chatWith(dir, fmt.Sprintf("Ich möchte die KI-Applikation „%s“ ändern (%s).", def.Name, agentKey(*def)))
}

// followUpInChat: »Im Chat nachfragen« – the chat of the run whose state is shown, if it had one
// (kept in the list from now on); else, with the user's question, a new chat with the cut-out
// shown (filters and visible rows, from the window) as context. Without a question and without a
// chat of the run: {ask: true}, the window asks for it.
func (a *appServer) followUpInChat(key, runID, question, context string) (map[string]any, error) {
	e := a.base
	def, err := e.findAgent(key, false)
	if err != nil {
		return nil, err
	}
	if def.Output.Type != "board" {
		return nil, fmt.Errorf("Das ist keine KI-Applikation.")
	}
	key = agentKey(*def)
	dir := ""
	if runID != "" {
		for _, r := range a.allRuns() {
			if r.ID != runID || r.Agent != key {
				continue
			}
			dir = r.Directory
			if r.SessionID != "" && e.keepRun(r.SessionID) == nil {
				a.agentsChanged()
				return map[string]any{"id": r.SessionID}, nil
			}
		}
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return map[string]any{"ask": true}, nil
	}
	if strings.HasPrefix(dir, e.base) {
		dir = "" // the evaluation's own folder of this program: the chat goes to the home folder
	}
	text := truncate(question, boardQuestionMax) + "\n\nZur KI-Applikation „" + def.Name + "“ (" + key + ")"
	if context = strings.TrimSpace(context); context != "" {
		text += ":\n\n" + truncate(context, boardContextMax)
	}
	id, err := a.chatWith(dir, text)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id}, nil
}

// plainTitle: the title a model gave the chat, without what small models put around it (»Title: …«,
// »**…**«, quotes; both VMs, Beta 291).
func plainTitle(t string) string {
	out := strings.TrimSpace(titleLead.ReplaceAllString(strings.TrimSpace(t), ""))
	out = strings.TrimSpace(strings.TrimLeft(out, "#"))
	// only a pair around the whole title goes, never marks inside it
	for _, m := range []string{"**", "__", "`", "\""} {
		if len(out) > 2*len(m) && strings.HasPrefix(out, m) && strings.HasSuffix(out, m) && strings.Count(out, m) == 2 {
			out = strings.TrimSpace(out[len(m) : len(out)-len(m)])
		}
	}
	if out = strings.TrimSpace(titleLead.ReplaceAllString(out, "")); out == "" {
		return t
	}
	return out
}

var titleLead = regexp.MustCompile(`(?i)^(\*\*)?(chat[- ]?)?(title|titel)(\*\*)?\s*:(\*\*)?\s*`)

// chatEmpty: nobody wrote in the chat yet.
func (e *env) chatEmpty(id string) (bool, error) {
	var messages []struct {
		Type string `json:"type"`
	}
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id)+"/message?limit=50", nil, &messages); err != nil {
		return false, err
	}
	for _, m := range messages {
		// another model, agent or folder leaves an entry of its own: still nobody wrote in it
		if m.Type != "model-switched" && m.Type != "agent-selected" && m.Type != "location-switched" {
			return false, nil
		}
	}
	return true, nil
}

// discardChat removes a chat »Neuer Chat« opened and nobody wrote in.
func (a *appServer) discardChat(id string) error {
	a.chat.mu.Lock()
	fresh := a.chat.fresh[id]
	delete(a.chat.fresh, id)
	a.chat.mu.Unlock()
	if !fresh {
		return nil
	}
	if empty, err := a.base.chatEmpty(id); err != nil || !empty {
		return err
	}
	var s ocSession
	_ = a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s)
	if err := a.base.oc("DELETE", "/api/session/"+url.PathEscape(id), nil, nil); err != nil {
		return err
	}
	dropTemp(id)
	_ = os.Remove(filepath.Join(a.base.configDir(), "llm-wiki-chats", id+".json")) // a project's knowledge
	// its own folder goes with it while no file is in it (on Windows later: opencode watches it, leere_ordner.go)
	if dir := s.dir(); a.base.ownChatFolder(dir) {
		a.base.dropIfEmpty(dir)
	}
	return nil
}

func (a *appServer) chatAction(w http.ResponseWriter, path string, req request) {
	e := a.base
	var err error
	switch path {
	case "chat/new":
		var id, dir string
		hints := []string{}
		if req.Project == "standard" {
			req.Project = "" // the default project; without one, a chat without a project
			if d, derr := e.loadProjects(); derr == nil {
				req.Project = d.Default
			}
		}
		if req.Project != "" {
			id, dir, hints, err = a.newProjectChat(req.Project)
		} else {
			id, dir, err = a.newChat(req.Dir)
		}
		if err == nil {
			answer(w, 200, map[string]any{"id": id, "directory": dir, "project": req.Project, "hinweise": hints})
			return
		}
	case "chat/change", "chat/followup":
		// »Im Chat ändern« and »Im Chat nachfragen« of an evaluation (4.4b).
		var out map[string]any
		if path == "chat/change" {
			var id string
			if id, err = a.changeInChat(req.Key, req.Dir); err == nil {
				out = map[string]any{"id": id}
			}
		} else {
			out, err = a.followUpInChat(req.Key, req.ID, req.Note, req.What)
		}
		if err == nil {
			answer(w, 200, out)
			return
		}
		fail(w, 400, err.Error())
		return
	case "chat/leer":
		var empty bool
		if empty, err = e.chatEmpty(req.ID); err == nil {
			answer(w, 200, map[string]bool{"leer": empty})
			return
		}
	case "chat/discard":
		err = a.discardChat(req.ID)
	case "chat/rename":
		title := strings.TrimSpace(req.Title)
		if title == "" {
			fail(w, 400, "Bitte einen Titel angeben.")
			return
		}
		err = e.oc("PATCH", "/api/session/"+url.PathEscape(req.ID), map[string]any{"title": truncate(title, 200)}, nil)
	case "chat/move":
		// Another working folder for the chat; while it works, from its next step on. With its
		// results and helper files, or leaving them readable (chat_umzug.go).
		moved, code, merr := a.moveChat(req.ID, req.Dir, req.Files)
		if merr != nil {
			fail(w, code, merr.Error())
			return
		}
		answer(w, 200, moved)
		return
	case "chat/delete":
		how := chatDeleteHow{Bin: true, Work: true}
		if req.Delete != nil {
			how = *req.Delete
		}
		done, derr := a.deleteChat(req.ID, how)
		if derr != nil {
			fail(w, 409, derr.Error())
			return
		}
		answer(w, 200, done)
		return
	case "chat/archived":
		// the archive view: chats only hidden, with when they were last used
		var list []ocSession
		if err = e.oc("GET", "/api/session?limit=400&order=desc&archived=true&parentID=null", nil, &list); err == nil {
			items := []map[string]any{}
			known, _ := e.loadProjects()
			if known == nil {
				known = &projectData{}
			}
			for _, s := range list {
				if s.ParentID != "" || s.Time.Archived == 0 {
					continue
				}
				used := max(s.Time.Updated, s.Time.Viewed, s.Time.Idle, s.Time.Created)
				items = append(items, map[string]any{"id": s.ID, "title": s.Title, "directory": s.dir(), "used": used, "archived": s.Time.Archived})
				id, _ := s.Metadata[projectKey].(string)
				if p := known.find(id); p != nil {
					items[len(items)-1]["projekt"] = p.Name
				}
			}
			answer(w, 200, map[string]any{"chats": items, "projekte": e.archivedProjects(list)})
			return
		}
	case "chat/unarchive":
		err = e.oc("PATCH", "/api/session/"+url.PathEscape(req.ID), map[string]any{"archived": false}, nil)
	case "chat/archive":
		err = e.oc("PATCH", "/api/session/"+url.PathEscape(req.ID), map[string]any{"archived": true}, nil)
	case "chat/terminal", "chat/folder":
		var s ocSession
		if err = e.oc("GET", "/api/session/"+url.PathEscape(req.ID), nil, &s); err != nil {
			break
		}
		dir := s.dir()
		if !isDir(dir) {
			dir = e.home
		}
		if path == "chat/folder" {
			err = e.openURL("file://" + filepath.ToSlash(dir))
		} else {
			err = e.openTerminal(dir, "--session", s.ID)
		}
	default:
		fail(w, 404, "unbekannt")
		return
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// ---- automations ---------------------------------------------------------------------------

type ocAutomation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Directory string `json:"directory"`
	Status    string `json:"status"`
	Trigger   struct {
		Type   string          `json:"type"`
		Cron   string          `json:"cron"`
		TZ     string          `json:"tz"`
		At     string          `json:"at"`
		Every  json.RawMessage `json:"every"`
		Server string          `json:"server"`
		Event  string          `json:"event"`
	} `json:"trigger"`
	Action struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	} `json:"action"`
	NextDueAt   int64  `json:"nextDueAt"`
	LastRunAt   int64  `json:"lastRunAt"`
	RunCount    int    `json:"runCount"`
	LastOutcome string `json:"lastOutcome"`
	LastOutput  string `json:"lastOutput"` // what the last run printed – the reason of a failure
}

// automationItem is one automation of the left list.
type automationItem struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"` // active · paused · done
	Kind        string     `json:"kind"`   // cron · every · at · event
	Cron        string     `json:"cron,omitempty"`
	When        string     `json:"when,omitempty"` // at, every, or the event
	Next        int64      `json:"next,omitempty"`
	Last        int64      `json:"last,omitempty"`
	LastOutcome string     `json:"last_outcome,omitempty"`
	RunCount    int        `json:"run_count"`
	Output      string     `json:"output,omitempty"` // the last run's message, when it failed
	Agent       string     `json:"agent,omitempty"`  // managed: a specialised agent of the router
	Managed     bool       `json:"managed"`
	Execution   string     `json:"execution,omitempty"` // the user's own execution (local_agents.go)
	Wiki        string     `json:"wiki,omitempty"`      // keeps a corpus up to date (wissen.go)
	Runs        []agentRun `json:"runs"`
}

func (a *appServer) automationsView() (map[string]any, error) {
	var list []ocAutomation
	if err := a.base.oc("GET", "/api/experimental/automation", nil, &list); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range a.base.allAgents() {
		names[agentKey(d)] = d.Name
	}
	execs := map[string]localExecution{}
	if local, err := a.base.readLocal(); err == nil {
		for _, x := range local.Executions {
			execs[x.ID] = x
		}
	}
	runs := a.allRuns()
	items := []automationItem{}
	for _, x := range list {
		it := automationItem{ID: x.ID, Name: x.Name, Status: x.Status, Kind: x.Trigger.Type, Next: x.NextDueAt,
			Last: x.LastRunAt, LastOutcome: x.LastOutcome, RunCount: x.RunCount, Runs: []agentRun{}}
		if x.LastOutcome == "failed" {
			it.Output = tailText(x.LastOutput, 4000)
		}
		switch x.Trigger.Type {
		case "cron":
			it.Cron = x.Trigger.Cron
		case "at":
			it.When = x.Trigger.At
		case "every":
			var every any
			json.Unmarshal(x.Trigger.Every, &every)
			it.When = fmt.Sprint(every)
		case "event":
			it.When = x.Trigger.Server + ": " + x.Trigger.Event
		}
		if m := automationTag.FindStringSubmatch(x.Name); m != nil {
			it.Agent, it.Managed = m[1], true
			it.Name = names[m[1]]
			if it.Name == "" {
				it.Name = strings.TrimSpace(strings.TrimPrefix(automationTag.ReplaceAllString(x.Name, ""), "Brain-Agent"))
			}
			for _, r := range runs {
				if r.Agent == it.Agent && r.Execution == "" && r.Trigger != "" && r.Trigger != "manual" && r.Trigger != "test" {
					it.Runs = append(it.Runs, r)
					if len(it.Runs) == 10 {
						break
					}
				}
			}
		} else if m := wikiTag.FindStringSubmatch(x.Name); m != nil {
			it.Name = strings.TrimSpace(strings.TrimPrefix(wikiTag.ReplaceAllString(x.Name, ""), "Brain-Agent"))
			if f := strings.Fields(it.Name); len(f) >= 2 {
				it.Wiki = f[1]
			}
		} else if m := execOf(x); m != nil {
			// The user's own execution: pausable here, changed under »Meine Ausführungen«.
			it.Execution = m[1]
			it.Name = strings.TrimSpace(strings.TrimPrefix(execTag.ReplaceAllString(x.Name, ""), "Brain-Agent"))
			if ex, ok := execs[m[1]]; ok {
				it.Agent, it.Name = ex.Agent, ex.Name
			}
			for _, r := range runs {
				if r.Execution == it.Execution {
					it.Runs = append(it.Runs, r)
					if len(it.Runs) == 10 {
						break
					}
				}
			}
		}
		items = append(items, it)
	}
	return map[string]any{"automations": items}, nil
}

func (a *appServer) automationAction(w http.ResponseWriter, path string, req request) {
	var list []ocAutomation
	if err := a.base.oc("GET", "/api/experimental/automation", nil, &list); err != nil {
		fail(w, 500, err.Error())
		return
	}
	var x *ocAutomation
	for i := range list {
		if list[i].ID == req.ID {
			x = &list[i]
		}
	}
	if x == nil {
		fail(w, 404, "unbekannte Automation")
		return
	}
	m := automationTag.FindStringSubmatch(x.Name)
	switch path {
	case "automations/pause", "automations/resume":
		// The automations of the specialised agents are given centrally; only the own ones change here.
		if m != nil {
			fail(w, 403, "Diese Automation plant die IT.")
			return
		}
		if err := a.base.oc("POST", "/api/experimental/automation/"+url.PathEscape(x.ID)+"/"+strings.TrimPrefix(path, "automations/"), map[string]any{}, nil); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
	case "automations/delete":
		// The IT's automations come back from the router: not here. An own execution's automation
		// goes with its execution (else the next sync makes it anew); any other one directly.
		if m != nil {
			fail(w, 403, "Diese Automation plant die IT.")
			return
		}
		if em := execOf(*x); em != nil {
			if ex, _, _ := a.base.executionAgent(em[1]); ex != nil {
				if err := a.base.deleteExecution(ex.ID); err != nil {
					fail(w, 500, err.Error())
					return
				}
			}
		}
		if err := a.base.oc("DELETE", "/api/experimental/automation/"+url.PathEscape(x.ID), nil, nil); err != nil {
			fail(w, 500, err.Error())
			return
		}
		a.base.syncLocal()
		a.broadcast(event{"agentdefs", nil})
		answer(w, 200, map[string]bool{"ok": true})
	case "automations/run":
		// Now, by hand: a run of the agent with the values of its plan, as the schedule would start it.
		if em := execOf(*x); em != nil {
			ex, def, err := a.base.executionAgent(em[1])
			if err != nil {
				fail(w, 404, err.Error())
				return
			}
			run, err := a.startRun(*def, ex.Values, "manual", ex.ID)
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			answer(w, 200, run)
			return
		}
		if m == nil || x.Trigger.Type != "cron" {
			fail(w, 400, "Diese Automation lässt sich nicht von Hand starten.")
			return
		}
		def, err := a.base.specialAgent(m[1])
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		run, err := a.startRun(*def, def.Run.Values, "manual", "")
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, run)
	default:
		fail(w, 404, "unbekannt")
	}
}

// startRun starts a specialised agent and follows it, as from its card.
func (a *appServer) startRun(def specialAgent, values map[string]string, trigger, execution string) (*agentRun, error) {
	e := a.base
	run, err := e.startSpecialAgent(def, values, trigger)
	if err != nil {
		if def.Output.Type == "board" {
			// An evaluation shows why its last reload failed (»Letzter Fehler«).
			now := e.now()
			e.saveRun(agentRun{ID: fmt.Sprintf("fehler-%d", now.UnixNano()), Agent: agentKey(def), Name: def.Name, Title: def.Name,
				Version: def.Version, Draft: def.Draft, Scope: def.Scope, Execution: execution, Trigger: trigger, State: "failed",
				Error: err.Error(), Started: now, Finished: now, Board: true})
			a.agentsChanged()
		}
		return nil, err
	}
	run.Execution = execution
	a.runs.mu.Lock()
	a.runs.list = append(a.runs.list, run)
	if len(a.runs.list) > 20 {
		a.runs.list = a.runs.list[len(a.runs.list)-20:]
	}
	a.runs.mu.Unlock()
	e.saveRun(*run)
	a.agentsChanged()
	go e.watchRun(run, &a.runs, a.agentsChanged)
	return run, nil
}

// tailText: the end of a long output, at most limit bytes, cut at a line.
func tailText(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	return "…\n" + text
}

var execCommand = regexp.MustCompile(`\sagents\s+exec\s+([a-z0-9]+)\b`)

// execOf: the own execution an automation runs – by its name (brain-setup made it) or by its
// command (made in a chat); nil for other automations.
func execOf(x ocAutomation) []string {
	if m := execTag.FindStringSubmatch(x.Name); m != nil {
		return m
	}
	if x.Action.Type == "shell" {
		if m := execCommand.FindStringSubmatch(" " + x.Action.Command); m != nil {
			return m
		}
	}
	return nil
}
