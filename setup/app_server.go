package main

// The app's own small web service on 127.0.0.1: the window shows its page, the icon in the
// menu bar or notification area asks it for the state. Every call carries a random token
// of this start; every change needs the admin key besides.

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed ui
var uiFiles embed.FS

type appServer struct {
	base   *env
	token  string
	port   int
	server *http.Server

	mu           sync.Mutex
	piiTaken     map[string]time.Time // reviews the window took to show its dialog (pii_review.go)
	status       *deviceStatus
	collecting   bool
	lastProblems string    // what log.txt last got as the window's problem
	problemAt    time.Time // when a shown problem was last looked at again (staleProblem)
	op           *operation
	listeners    map[chan event]bool

	// Called when the state changed (icon) and when the window is asked for (tray).
	onStatus func(*deviceStatus)
	onShow   func()
	// windowOpen: whether the window is up (a restart for a new version opens it again only then).
	windowOpen func() bool
	runs       agentRuns // the specialised agents started from this app
	onQuit     func()
	capLogins  map[string]bool // connectors whose sign-in with the browser runs (faehigkeiten_chat.go)
	chat       chatState       // the chats of the left list (chat.go)
	wissen     wikiJobs        // sources taken in and syncs of collections running in the background (wissen.go)
	proxy      *chatProxy      // the chat on the right (chat_proxy.go)
	boardChat  *boardChats     // views in the chats the window shows (board_chat.go)
	meeting    meetingRun      // »Besprechung mitschreiben« (besprechung.go)
}

type operation struct {
	Name    string   `json:"name"`
	Lines   []string `json:"lines"`
	Running bool     `json:"running"`
	Code    int      `json:"code"`
}

type event struct {
	Kind string `json:"kind"`
	Data any    `json:"data"`
}

func newAppServer(base *env) (*appServer, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	a := &appServer{base: base, token: hex.EncodeToString(raw), port: listener.Addr().(*net.TCPAddr).Port,
		listeners: map[chan event]bool{}}
	a.chat.parents, a.chat.fresh = map[string]string{}, map[string]bool{}
	a.boardChat = newBoardChats(a)
	if a.proxy, err = newChatProxy(a); err != nil {
		listener.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	static, _ := fs.Sub(uiFiles, "ui")
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("/board/", a.boardFile) // the renderer of the plugin opencode-ansichten (app_board.go)
	mux.HandleFunc("/", a.page)
	mux.HandleFunc("/api/", a.api)
	a.server = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go a.server.Serve(listener)
	return a, nil
}

func (a *appServer) url() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", a.port, a.token)
}

func (a *appServer) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" || r.URL.Query().Get("t") != a.token {
		http.Error(w, "not found", 404)
		return
	}
	data, _ := uiFiles.ReadFile("ui/index.html")
	data = bytes.ReplaceAll(data, []byte("{{VERSION}}"), []byte(version))
	set := a.base.loadSettings()
	data = bytes.ReplaceAll(data, []byte("{{THEME}}"), []byte(set.theme()))
	data = bytes.ReplaceAll(data, []byte("{{THINKING}}"), []byte(set.thinkingMode()))
	data = bytes.ReplaceAll(data, []byte("{{LOOK}}"), []byte(htmlEscape(a.look())))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

func answer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, message string) {
	answer(w, code, map[string]string{"error": message})
}

// ---- state ---------------------------------------------------------------------------------

// refresh collects the state anew (not while a change runs) and tells everybody.
func (a *appServer) refresh() *deviceStatus {
	a.mu.Lock()
	// Somebody is collecting already: wait for that result rather than return the old one.
	for a.collecting {
		a.mu.Unlock()
		time.Sleep(100 * time.Millisecond)
		a.mu.Lock()
	}
	if a.op != nil && a.op.Running {
		s := a.status
		a.mu.Unlock()
		return s
	}
	a.collecting = true
	a.mu.Unlock()
	quiet := a.newEnv(io.Discard)
	s := collectStatus(quiet, true)
	a.ensureTeamProjects(s.User) // a project for each team (projekte.go)
	a.mu.Lock()
	a.status, a.collecting = s, false
	// What the window shows as a problem goes into log.txt once each time it changes: the router
	// keeps only the latest state, and »Problem« right before updates could not be traced (beta 235).
	problems := ""
	if s.Overall == "problem" {
		problems = strings.Join(s.problemList(), "; ")
	}
	logIt := problems != a.lastProblems
	a.lastProblems = problems
	a.mu.Unlock()
	if logIt && problems != "" {
		a.base.say("Fenster zeigt Problem: %s", strings.ReplaceAll(addressPattern.ReplaceAllString(problems, "<Adresse>"), a.base.home, "~"))
	}
	a.broadcast(event{"status", s})
	go a.reconcileCaps(true) // what the manifest fixes holds without a click (faehigkeiten_chat.go)
	if a.onStatus != nil {
		a.onStatus(s)
	}
	go func() {
		if err := quiet.report(s); err != nil {
			quiet.log.Write([]byte("Meldung an den Router: " + err.Error() + "\n"))
		}
	}()
	return s
}

// watchAgent follows the update service: whenever it reports something new (a new state,
// waiting, updating, done, failed) the window and the icon show it at once, without
// »Prüfen«. A service that has stopped is started again.
func (a *appServer) watchAgent() {
	last, lastFiles := "", ""
	ueInstalled := a.base.uInstalled()
	lastStart := time.Time{}
	program := programStamp(a.base.appProgram())
	// Every 2 s: the first half of an update (download, program replaced, restart) is often over in a
	// few seconds – looking every 10 s, the window never showed it (beta 234, win-test: 6 s). The
	// rest (definitions, translations, the service) stays at every 10 s.
	tick := 0
	// (Beta 235: download and program replaced took 3 s on both VMs – every second, then.)
	for range time.Tick(time.Second) {
		tick++
		e := a.base
		// The update service put a new version of this program in place: the app starts anew with
		// it, or it would go on with the old window and report the old version.
		if now := programStamp(e.appProgram()); !now.IsZero() && !now.Equal(program) {
			program = now
			a.mu.Lock()
			busy := a.op != nil && a.op.Running
			a.mu.Unlock()
			if !busy {
				a.restartIfReplaced()
			}
		}
		info := e.readAgent()
		key := ""
		if info != nil {
			key = info.State + "\x00" + info.Text + "\x00" + info.LastUpdate + "\x00" + fmt.Sprint(info.Serial) +
				"\x00" + info.CheckedAt // a look that found nothing new ends »Update wird vorbereitet« (beta 244)
			if info.Notice != nil {
				key += "\x00" + info.Notice.ID // a new notice (»Chats aufgeräumt«) reaches the window at once
			}
		}
		if key != last {
			last = key
			a.broadcast(event{"agent", info})
			go a.refresh() // waits while a change of the window runs
		}
		if tick%10 != 0 {
			continue
		}
		if key == last && a.staleProblem(e.now()) {
			// A problem the window shows is looked at again after a while: one seen while opencode
			// was still starting (beta 110, mac-test after a restart) must not stay on screen.
			go a.refresh()
		}
		// New definitions from the router, runs of the automations: the window shows them.
		files := ""
		for _, f := range []string{filepath.Join(e.configDir(), agentsFile), e.runsFile(), e.localFile()} {
			if st, err := os.Stat(f); err == nil {
				files += st.ModTime().String()
			}
		}
		// The translations plugin puts its skill in place only once opencode has started it: the
		// menu entry comes then, without reopening the window (2026-12-08, beta 63).
		if now := e.uInstalled(); now != ueInstalled {
			ueInstalled = now
			a.broadcast(event{"uebersetzungen", nil})
		}
		if files != lastFiles {
			if lastFiles != "" {
				a.broadcast(event{"agentdefs", nil})
				a.resumeRuns() // a test run started in a chat (agents local test)
			}
			lastFiles = files
		}
		if !info.alive(e.now()) && exists(e.cliPath()) && time.Since(lastStart) > 5*time.Minute {
			lastStart = time.Now()
			var err error
			if e.agentInstalled() {
				err = e.startAgent()
			} else if exists(e.selfPath()) {
				err = e.ensureAgent()
			}
			if err != nil {
				e.log.Write([]byte("Update-Dienst nicht gestartet: " + err.Error() + "\n"))
			}
		}
	}
}

// problemRecheck: how long a problem stays on screen before the status is collected again.
const problemRecheck = 60 * time.Second

// staleProblem: the status shows a problem and was collected more than problemRecheck ago.
func (a *appServer) staleProblem(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status == nil || a.status.Overall != "problem" || a.collecting || (a.op != nil && a.op.Running) {
		return false
	}
	if now.Sub(a.problemAt) < problemRecheck {
		return false
	}
	a.problemAt = now
	return true
}

// refreshCosts asks the router for the costs again, without the rest of a check: the settings
// page calls it when it opens (costs per person, beta 164: right after a start the card showed
// 0 for half an hour, because the costs were only asked at the start and every 30 minutes).
func (a *appServer) refreshCosts() *deviceStatus {
	s := a.current()
	if s == nil || s.manifest == nil {
		return s
	}
	c, cerr := a.newEnv(io.Discard).fetchCosts(s.manifest)
	a.mu.Lock()
	next := *a.status
	next.Costs, next.CostsError = c, cerr
	a.status = &next
	a.mu.Unlock()
	a.broadcast(event{"status", &next})
	return &next
}

func (a *appServer) current() *deviceStatus {
	a.mu.Lock()
	s := a.status
	a.mu.Unlock()
	if s == nil {
		return a.refresh()
	}
	return s
}

func (a *appServer) newEnv(out io.Writer) *env {
	e := *a.base
	e.out, e.log = out, io.Discard
	e.in = nil
	e.interactive, e.hidden, e.gui = false, false, true
	e.adminKey = ""
	e.onProgress = func(file string, done, total int64) {
		a.broadcast(event{"progress", map[string]any{"file": file, "done": done, "total": total}})
	}
	return &e
}

// ---- events --------------------------------------------------------------------------------

func (a *appServer) broadcast(ev event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for ch := range a.listeners {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (a *appServer) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "kein Streaming")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ch := make(chan event, 256)
	a.mu.Lock()
	a.listeners[ch] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.listeners, ch)
		a.mu.Unlock()
	}()
	fmt.Fprint(w, ": hallo\n\n")
	flusher.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// lineWriter turns what a run prints into events, line by line.
type lineWriter struct {
	a    *appServer
	op   *operation
	part []byte
}

func (l *lineWriter) Write(p []byte) (int, error) {
	l.part = append(l.part, p...)
	for {
		i := bytes.IndexByte(l.part, '\n')
		if i < 0 {
			break
		}
		line := string(bytes.TrimRight(l.part[:i], "\r"))
		l.part = l.part[i+1:]
		l.a.mu.Lock()
		l.op.Lines = append(l.op.Lines, line)
		l.a.mu.Unlock()
		l.a.broadcast(event{"line", line})
	}
	return len(p), nil
}

// ---- the API -------------------------------------------------------------------------------

type request struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Force bool   `json:"force"`
	// Confirmed: the user saw that chats run and still wants the update (update-request)
	Confirmed bool              `json:"confirmed"`
	Values    map[string]string `json:"values"`
	What      string            `json:"what"`
	On        bool              `json:"on"`
	Write     bool              `json:"write"`                // chat/folders: the folder may be written
	Remove    bool              `json:"remove"`               // chat/folders: the folder goes
	Flat      bool              `json:"flat"`                 // chat/folders: without its subfolders
	Off       bool              `json:"off"`                  // chat/folders: kept in the list, not released
	Open      bool              `json:"open"`                 // chat/folders: open the released folder `dir` in Finder/Explorer
	Place     string            `json:"place"`                // chat/folders: open the chat's »results« or »work« folder (ordner_chat_orte.go)
	Files     string            `json:"files"`                // chat/move: »move« or »leave« the chat's files (chat_umzug.go); "" asks
	Delete    *chatDeleteHow    `json:"loeschen,omitempty"`   // chat/delete: what goes with the chat
	Cleanup   *cleanupSet       `json:"aufraeumen,omitempty"` // cleanup: the user's choice
	Source    string            `json:"source"`
	Channel   string            `json:"channel"`
	Dir       string            `json:"dir"`
	ID        string            `json:"id"`
	Sub       string            `json:"sub"` // an Unter-Agent of the chat (unteragenten.go)
	Title     string            `json:"title"`
	Version   int               `json:"version"`
	Note      string            `json:"note"`
	Agent     json.RawMessage   `json:"agent"`   // own agents: the draft
	Exec      json.RawMessage   `json:"exec"`    // own executions
	Router    json.RawMessage   `json:"router"`  // a call to the router (app_router.go)
	Wissen    json.RawMessage   `json:"wissen"`  // collections and the knowledge of a chat (wissen.go)
	Pii       json.RawMessage   `json:"pii"`     // a call of the PII review (pii_review.go)
	Fb        json.RawMessage   `json:"fb"`      // a call to the router's /v1/feedback (feedback.go)
	Form      json.RawMessage   `json:"form"`    // the inputs of a view in the chat (board_chat_form.go)
	Cap       json.RawMessage   `json:"cap"`     // skills and connectors (faehigkeiten.go)
	Ue        json.RawMessage   `json:"ue"`      // translations (uebersetzungen.go)
	Mail      json.RawMessage   `json:"mail"`    // a waiting draft of Mail und Kalender (mail_ausgang.go)
	Prov      json.RawMessage   `json:"prov"`    // setting the device up from the router (provision.go)
	Project   string            `json:"project"` // chat/new, chat/projekt: the project (projekte.go)
	Apply     bool              `json:"apply"`   // chat/projekt: with the project's settings
	Projekt   json.RawMessage   `json:"projekt"` // projekte/speichern
}

func (a *appServer) api(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Token")
	if token == "" {
		token = r.URL.Query().Get("t")
	}
	if token != a.token {
		fail(w, 401, "unbekannt")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	if r.Method == "GET" {
		switch path {
		case "costs":
			answer(w, 200, a.refreshCosts())
		case "neuigkeiten":
			s := a.current()
			if s == nil {
				answer(w, 200, news(nil, 0))
				return
			}
			answer(w, 200, news(s.manifest, s.Applied))
		case "status":
			if r.URL.Query().Get("refresh") != "" {
				answer(w, 200, a.refresh())
				return
			}
			answer(w, 200, a.current())
		case "events":
			a.events(w, r)
		case "sessions":
			answer(w, 200, a.base.sessionsView())
		case "agents":
			a.agentsView(w)
		case "agents/history":
			answer(w, 200, map[string]any{"runs": a.allRuns()})
		case "local":
			a.localView(w)
		case "boards":
			answer(w, 200, a.boardsView())
		case "board":
			q := r.URL.Query()
			view, err := a.boardView(q.Get("key"), q.Get("state"), q.Get("draft") != "")
			if err != nil {
				fail(w, 404, err.Error())
				return
			}
			answer(w, 200, view)
		case "board/preview":
			answer(w, 200, map[string]any{"preview": a.base.readBoardPreview()})
		case "wissen/jobs":
			answer(w, 200, map[string]any{"jobs": a.wissen.list()})
		case "wissen":
			view, err := a.wissenView()
			if err != nil {
				fail(w, 503, err.Error())
				return
			}
			answer(w, 200, view)
		case "skills":
			answer(w, 200, a.skillsView())
		case "connectors":
			view, err := a.connectorsView()
			if err != nil {
				fail(w, 503, err.Error())
				return
			}
			answer(w, 200, view)
		case "connectors/events":
			answer(w, 200, a.eventsView(r.URL.Query().Get("name")))
		case "connectors/guide":
			view, err := a.guideView(r.URL.Query().Get("name"))
			if err != nil {
				fail(w, 503, err.Error())
				return
			}
			answer(w, 200, view)
		case "chats", "automations":
			var view map[string]any
			var err error
			if path == "chats" {
				view, err = a.chatsView()
			} else {
				view, err = a.automationsView()
			}
			if err != nil {
				fail(w, 503, err.Error())
				return
			}
			answer(w, 200, view)
		case "pii":
			answer(w, 200, a.piiSettings())
		case "feedback/chat":
			// The chat as the router's feedback page takes it (feedback.go).
			a.feedbackChat(w, r.URL.Query().Get("id"))
		case "sicherheit":
			// What the locks, the check of commands and the questions did in the chat (sicherheit.go).
			view, ok := a.sicherheitView(r.URL.Query().Get("id"))
			if !ok {
				fail(w, 400, "unbekannt")
				return
			}
			answer(w, 200, view)
		case "belege":
			// The checks of the answers' claims in the chat (belege.go).
			view, ok := a.belegeView(r.URL.Query().Get("id"))
			if !ok {
				fail(w, 400, "unbekannt")
				return
			}
			answer(w, 200, view)
		case "belege/schalter":
			// »Belege automatisch prüfen« and »In diesem Chat prüfen« (belege_schalter.go).
			view, ok := a.belSwitchView(r.URL.Query().Get("id"))
			if !ok {
				fail(w, 400, "unbekannt")
				return
			}
			answer(w, 200, view)
		case "chat/usage":
			// The chat's context and cost in the title bar (chat_usage.go).
			id := r.URL.Query().Get("id")
			if !sessionPattern.MatchString(id) {
				fail(w, 400, "unbekannt")
				return
			}
			u, err := a.chatUsage(id)
			if err != nil {
				fail(w, 503, err.Error())
				return
			}
			answer(w, 200, u)
		case "pii/chat":
			// The chat's model and whether it is local (the switch in the bar is greyed out then).
			answer(w, 200, a.piiChatModel(r.URL.Query().Get("id")))
		case "pii/taken":
			// Whether the window took a review to show it (the bank QA's look at the window).
			answer(w, 200, map[string]bool{"taken": a.piiWasTaken(r.URL.Query().Get("id"))})
		case "uebersetzungen":
			answer(w, 200, a.uebersetzungenView(r.URL.Query().Get("refresh") != ""))
		case "besprechung":
			// The meeting being recorded, with its transcript so far when the page shows it.
			answer(w, 200, a.meetingView(r.URL.Query().Get("lines") != ""))
		case "chat/titles":
			// Titles of chats for the remembered PII decisions (ui/pii.js): ids separated by commas.
			answer(w, 200, map[string]any{"titles": a.base.chatTitles(strings.Split(r.URL.Query().Get("ids"), ","))})
		case "basisordner":
			answer(w, 200, a.baseView())
		case "hello":
			// The first name the empty chat greets with (hello.go): "" = without.
			answer(w, 200, map[string]string{"name": a.helloName()})
		case "look":
			// The theme (look.go): the one shown, the preset, whether it is the own choice, the list.
			answer(w, 200, a.lookView())
		case "chat":
			// Where the chat on the right is shown.
			answer(w, 200, map[string]any{"base": a.proxy.origin(), "key": a.proxy.serverKey(), "frontend": a.chatFrontend(), "choice": a.opencodeWeb()})
		case "op":
			a.mu.Lock()
			op := a.op
			a.mu.Unlock()
			answer(w, 200, op)
		default:
			// The views of a chat (board_chat.go): chat/<session>/boards.
			if id, ok := strings.CutSuffix(strings.TrimPrefix(path, "chat/"), "/boards"); ok && strings.HasPrefix(path, "chat/") {
				a.chatBoards(w, id)
				return
			}
			if a.boardShareGet(w, path, r.URL.Query()) { // board/review (app_board_central.go)
				return
			}
			fail(w, 404, "unbekannt")
		}
		return
	}
	if r.Method != "POST" {
		fail(w, 405, "nur GET und POST")
		return
	}
	if path == "uebersetzungen/live/chunk" {
		// A piece of a live recording: the body is the sound (uebersetzungen_lokal.go).
		a.uebersetzungenChunk(w, r)
		return
	}
	if path == "uebersetzungen/aufnahme" {
		// A recording of the window for »Audio«: the body is the sound, larger than a request.
		a.uebersetzungenAudio(w, r)
		return
	}
	if path == "board/excel" {
		// »Herunterladen – Als Excel« (board_export.go): the tables may be larger than a request.
		a.boardExcel(w, r)
		return
	}
	var req request
	// A feedback carries the whole chat (up to 200 messages, the router takes 20 MB): 512 KB cut it off
	// and the window said »Router nicht erreichbar: ungültige Anfrage« (bank device, 2026-12-18).
	limit := int64(512 << 10)
	if path == "feedback" {
		limit = 24 << 20
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(&req); err != nil && err != io.EOF {
		fail(w, 400, "ungültige Anfrage")
		return
	}
	// Looking and opening need no key.
	switch path {
	case "belege/schalter":
		// switch Belege for a chat ({id, on}) or »Belege automatisch prüfen« ({what: immer|recherche|aus})
		view, ok := a.belSwitchSet(req.ID, req.On, req.What)
		if !ok {
			fail(w, 400, "unbekannt")
			return
		}
		answer(w, 200, view)
		return
	case "belege/export":
		// »Als Tabelle speichern« in the popover »Belege« (belege.go): into the chat's folder.
		out, code, msg := a.belegeExport(req.ID)
		if code != 200 {
			fail(w, code, msg)
			return
		}
		answer(w, 200, out)
		return
	case "show":
		if a.onShow != nil {
			a.onShow()
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "uebersetzungen/zeigen":
		// The window with the page »Übersetzungen«.
		a.broadcast(event{"uezeigen", nil})
		if a.onShow != nil {
			a.onShow()
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "board/preview":
		// »agents local board-preview«: the window shows the preview.
		a.broadcast(event{"boardpreview", nil})
		if a.onShow != nil {
			a.onShow()
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "quit":
		answer(w, 200, map[string]bool{"ok": true})
		if a.onQuit != nil {
			go a.onQuit()
		}
		return
	case "open":
		a.open(w, req.What, req.Dir)
		return
	case "link":
		// A link clicked in the chat (embed.js): a mail or appointment of brain-mail opens in the
		// user's mail program (mail_zeigen.go); any other goes to the system.
		if isMailLink(req.What) {
			if err := showMailItem(a.base, req.What); err != nil {
				fail(w, 422, err.Error())
				return
			}
			answer(w, 200, map[string]bool{"ok": true})
			return
		}
		if !chatLink(req.What) {
			fail(w, 400, "unbekannt")
			return
		}
		if gone := linkGone(req.What); gone != nil {
			fail(w, 404, gone.Error())
			return
		}
		if err := openBrowser(a.base, req.What); err != nil {
			fail(w, 500, notOpened(req.What))
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "theme":
		// The look of the window is the user's own choice: no key.
		if req.What != "auto" && req.What != "light" && req.What != "dark" {
			fail(w, 400, "unbekannt")
			return
		}
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		set.Theme = strings.TrimPrefix(req.What, "auto")
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]string{"theme": set.theme()})
		return
	case "look":
		// The theme (look.go): the user's own choice, as light/dark; "" = the preset again.
		if req.What != "" && !knownLook(req.What) {
			fail(w, 400, "unbekannt")
			return
		}
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		set.Look = req.What
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, a.lookView())
		return
	case "cleanup", "chat/behalten", "chat/opened", "bin", "bin/restore", "bin/delete":
		// Chats aufräumen and the wastebasket (aufraeumen.go): the user's own choice, no key.
		a.cleanupCall(w, path, req)
		return
	case "thinking":
		// The model's thinking in the chat – only the newest open, all open or all closed: the
		// user's own choice, as the look.
		if req.What != "show" && req.What != "hide" && req.What != "current" {
			fail(w, 400, "unbekannt")
			return
		}
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		set.Thinking = strings.TrimSuffix(req.What, "current")
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]string{"mode": set.thinkingMode()})
		return
	case "chatfrontend":
		// Who draws the chat (chat_frontend.go): the user's own choice, as the look; "" = the manifest's.
		if req.What != frontendOwn && req.What != frontendOpencode && req.What != "" {
			fail(w, 400, "unbekannt")
			return
		}
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		set.ChatFrontend = req.What
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]string{"frontend": a.chatFrontend()})
		return
	case "piichat":
		// The PII mode of new chats: the user's own choice, as the look.
		if req.What != "auto" && req.What != "ask" {
			fail(w, 400, "unbekannt")
			return
		}
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		set.PIIChat = strings.TrimSuffix(req.What, "ask")
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"chatAuto": set.PIIChat == "auto"})
		return
	case "focus":
		if err := a.base.focusSession(req.ID); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "agents/run", "agents/permission", "agents/stop", "agents/open", "choosefile":
		a.agentAction(w, path, req)
		return
	case "local/save", "local/live", "local/offline", "local/restore", "local/delete", "local/copy", "local/adopt", "local/test",
		"exec/save", "exec/delete", "exec/run":
		// Own agents and executions are the user's – like a chat, no admin key.
		a.localAction(w, path, req)
		return
	case "wissen/suggest", "wissen/detail", "wissen/create", "wissen/source-add", "wissen/source-set", "wissen/source-remove",
		"wissen/sync", "wissen/summaries", "wissen/files", "wissen/summary", "wissen/search", "wissen/mode", "wissen/rights",
		"wissen/rename", "wissen/remove", "wissen/schedule", "wissen/description", "wissen/write", "wissen/open", "wissen/chat":
		// The user's own collections and the knowledge of a chat; wiki.py checks the rights.
		result, err := a.wissenAction(path, req.Wissen)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, result)
		return
	case "skills/mode", "skills/add", "skills/save", "skills/remove", "skills/open", "skills/edit", "skills/access", "skills/zugriff", "skills/zugriff-einstellungen",
		"connectors/mode", "connectors/add", "connectors/save", "connectors/remove", "connectors/key", "connectors/access", "connectors/reconnect",
		"skills/chat", "connectors/chat", "connectors/login", "connectors/logout":
		// The user's own skills and connectors and the level of each; what is suggested centrally
		// and whether own connectors are allowed, the manifest decides (faehigkeiten.go).
		result, err := a.capAction(path, req.Cap)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, result)
		return
	case "uebersetzungen/start", "uebersetzungen/delete", "uebersetzungen/settings", "uebersetzungen/chat", "uebersetzungen/open", "uebersetzungen/alternativen",
		"uebersetzungen/live/start", "uebersetzungen/live/stop", "uebersetzungen/cancel":
		// The user's own translations with the local models (uebersetzungen.go), like a chat: no admin key.
		a.uebersetzungenAction(w, path, req.Ue, uCleanTrace(r.Header.Get("X-Request-Id")))
		return
	case "besprechung/start", "besprechung/stop":
		// The user's own meeting transcript, like a chat: no admin key.
		a.meetingAction(w, path, req.Dir)
		return
	case "feedback":
		// A chat rated by its user, to the router: the user's own, no admin key.
		a.feedbackCall(w, req.Fb)
		return
	case "pii":
		// The review of new findings in the chat: the user's own decision, no admin key.
		a.piiCall(w, req.Pii)
		return
	case "mail":
		// A draft that waits for the user: shown, changed, sent or dropped by the user alone.
		data, err := a.base.mailOutbox(req.Mail)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, data)
		return
	case "router":
		// Handing in, the stewards' work and central runs: the user's key decides at the router.
		a.routerProxy(w, req.Router)
		return
	case "central/file":
		a.centralFile(w, req.ID)
		return
	case "board/central/sync":
		// The newest data of the central evaluations (app_board_central.go).
		a.centralBoardSync(w)
		return
	case "local/try":
		a.tryDefinition(w, req.Agent, req.Values)
		return
	case "chat/ask":
		// A row of a view asks in its chat (board_chat.go).
		a.chatAsk(w, req.ID, req.Note)
		return
	case "chat/source":
		a.chatSource(w, req.ID, req.What)
		return
	case "board/excel-open":
		a.boardExcelOpen(w, req.ID)
		return
	case "chat/form", "chat/submit", "chat/keep":
		// A form of a view in the chat: kept, sent, or saved as an evaluation (board_chat_form.go).
		a.chatForm(w, path, req)
		return
	case "chat/compact":
		// »Jetzt komprimieren« in the context popover: opencode's own compaction (chat_usage.go).
		if !sessionPattern.MatchString(req.ID) {
			fail(w, 400, "unbekannt")
			return
		}
		if err := a.chatCompact(req.ID); err != nil {
			fail(w, 503, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "chat/subagents", "chat/subagents/stop", "chat/subagents/tidy":
		out, code, msg := a.subAction(path, req)
		if msg != "" {
			fail(w, code, msg)
			return
		}
		answer(w, 200, out)
		return
	case "chat/folders":
		// The folders this chat may use besides its own (ordner_chat.go).
		a.chatFolders(w, req)
		return
	case "basisordner":
		// Where the folders of projects and chats are made (basisordner.go): the user's own choice.
		view, err := a.setBase(req.Dir)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, view)
		return
	case "projekte/optionen", "projekte/speichern", "projekte/standard", "projekte/loeschen", "projekte/ordner", "projekte/archivieren", "projekte/chats", "projekte/aus-chat", "chat/projekt":
		// Projects (projekte.go): the user's own, no key.
		a.projectAction(w, path, req)
		return
	case "chat/new", "chat/leer", "chat/discard", "chat/rename", "chat/archive", "chat/unarchive", "chat/delete", "chat/archived", "chat/terminal", "chat/folder", "chat/move", "chat/change", "chat/followup":
		a.chatAction(w, path, req)
		return
	case "automations/pause", "automations/resume", "automations/run", "automations/delete":
		a.automationAction(w, path, req)
		return
	case "choose":
		dir, err := a.base.chooseFolder()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]string{"dir": dir})
		return
	case "trigger":
		// The update service looks now instead of at its next turn.
		a.base.triggerAgent()
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "run":
		if req.Op == "update-request" {
			// Every user may ask for the update: the service brings in only the signed manifest.
			// A chat running now is asked about first – the window's status may be minutes old
			// (win-test beta 174: the sheet did not know of a running chat).
			if !req.Force && !req.Confirmed {
				if n, err := a.base.activeSessions(); err == nil && n > 0 {
					answer(w, 200, map[string]int{"running": n})
					return
				}
			}
			if err := a.base.requestUpdate(req.Force); err != nil {
				fail(w, 500, err.Error())
				return
			}
			answer(w, 200, map[string]bool{"ok": true})
			return
		}
		// »Brain Agent neu starten« for everyone (operator 2026-12-22): the opencode service anew, then
		// waiting for the plugins; a chat running now is asked about first, like the update
		if req.Op == "restart-request" {
			if !req.Confirmed {
				if n, err := a.base.activeSessions(); err == nil && n > 0 {
					answer(w, 200, map[string]int{"running": n})
					return
				}
			}
			a.start(w, "restart", "", func(e *env) int { return restartAndWait(e) })
			return
		}
		if req.Op == "check" || req.Op == "doctor" {
			a.base.triggerAgent()
			a.start(w, req.Op, "", func(e *env) int { return dispatch(e, []string{req.Op}) })
			return
		}
	case "admin":
		if a.adminHash().verify(req.Key) {
			answer(w, 200, map[string]bool{"ok": true})
		} else {
			fail(w, 403, "Der Admin-Schlüssel stimmt nicht.")
		}
		return
	}

	key := r.Header.Get("X-Admin-Key")
	if !a.adminHash().verify(key) {
		fail(w, 403, "Diese Änderung braucht den Admin-Schlüssel.")
		return
	}
	switch path {
	case "run":
		switch req.Op {
		case "update":
			args := []string{"update"}
			if req.Force {
				args = append(args, "--force")
			}
			a.start(w, "update", key, func(e *env) int { return dispatch(e, args) })
		case "install":
			args := []string{"install"}
			if req.Source != "" {
				args = append(args, "--source", req.Source)
			}
			if req.Channel != "" {
				args = append(args, "--channel", req.Channel)
			}
			autostart, values, m := req.On, req.Values, a.current().manifest
			a.start(w, "install", key, func(e *env) int {
				if m != nil {
					for _, c := range m.Config.Credentials {
						value := strings.TrimSpace(values[c.File])
						if value == "" || !plainFileName(c.File) {
							continue
						}
						if clean, problem := c.clean(value); problem != "" {
							e.say("✗ %s: %s", c.Label, problem)
							return exitProblem
						} else if err := writeAtomic(filepath.Join(e.configDir(), c.File), []byte(clean+"\n"), 0o600); err != nil {
							e.say("✗ %s nicht gespeichert: %v", c.Label, err)
							return exitProblem
						}
					}
					e.say("✓ Zugangsdaten gespeichert")
				}
				code := dispatch(e, args)
				if err := e.setAutostart(autostart); err != nil {
					e.say("✗ Start bei der Anmeldung: %v", err)
				} else if autostart {
					e.say("✓ Das Symbol startet bei der Anmeldung")
				}
				return code
			})
		case "restart":
			a.start(w, "restart", key, func(e *env) int { return restartAndWait(e) })
		case "channel":
			if !knownChannel(req.Channel) {
				fail(w, 400, "unbekannt")
				return
			}
			to := req.Channel
			a.start(w, "channel", key, func(e *env) int { return switchChannel(e, to) })
		case "removeother":
			a.start(w, "removeother", key, func(e *env) int { return removeForeign(e) })
		case "credentials":
			values := req.Values
			a.start(w, "credentials", key, func(e *env) int { return saveCredentials(e, values) })
		default:
			fail(w, 400, "unbekannter Vorgang")
		}
	case "provision/options", "provision/device":
		var p provisionRequest
		if len(req.Prov) == 0 || json.Unmarshal(req.Prov, &p) != nil {
			fail(w, 400, "Angaben fehlen")
			return
		}
		if path == "provision/options" {
			out, code, err := provisionOptions(p)
			if err != nil {
				fail(w, code, err.Error())
				return
			}
			answer(w, 200, out)
			return
		}
		values, code, err := provisionDevice(p)
		if err != nil {
			fail(w, code, err.Error())
			return
		}
		answer(w, 200, map[string]any{"values": values, "label": deviceLabel()})
	case "credentials/test":
		m := a.current().manifest
		if m == nil {
			fail(w, 503, "kein Manifest")
			return
		}
		results, problems := testCredentials(a.base, m, req.Values)
		answer(w, 200, map[string]any{"results": results, "problems": problems})
	case "autoupdate":
		defer a.base.lockSettings()()
		set := a.base.loadSettings()
		on := req.On
		set.AutoUpdate = &on
		if err := a.base.saveSettings(set); err != nil {
			fail(w, 500, err.Error())
			return
		}
		a.base.triggerAgent()
		go a.refresh()
		answer(w, 200, map[string]bool{"ok": true})
	case "autostart":
		if err := a.base.setAutostart(req.On); err != nil {
			fail(w, 500, err.Error())
			return
		}
		go a.refresh()
		answer(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 404, "unbekannt")
	}
}

func (a *appServer) adminHash() *adminHash {
	var m *manifest
	if s := a.current(); s != nil {
		m = s.manifest
	}
	return adminFor(m, a.base.loadState())
}

// start runs a change or a look in the background; its lines go to the window.
func (a *appServer) start(w http.ResponseWriter, name, adminKey string, job func(*env) int) {
	a.mu.Lock()
	if a.op != nil && a.op.Running {
		a.mu.Unlock()
		fail(w, 409, "Es läuft schon ein Vorgang.")
		return
	}
	op := &operation{Name: name, Running: true}
	a.op = op
	a.mu.Unlock()
	writer := &lineWriter{a: a, op: op}
	e := a.newEnv(writer)
	e.adminKey = adminKey
	a.broadcast(event{"op", op})
	if a.onStatus != nil {
		a.onStatus(&deviceStatus{Overall: "busy"})
	}
	go func() {
		code := func() (code int) {
			defer func() {
				if p := recover(); p != nil {
					e.say("✗ interner Fehler: %v", p)
					code = exitProblem
				}
			}()
			return job(e)
		}()
		writer.Write([]byte("\n"))
		a.mu.Lock()
		op.Running, op.Code = false, code
		a.mu.Unlock()
		a.broadcast(event{"op", op})
		a.refresh()
		if name == "update" || name == "install" {
			a.restartIfReplaced()
		}
	}()
	answer(w, 202, op)
}

// restartIfReplaced: a newer version of this program came in; the icon starts anew with it.
func (a *appServer) restartIfReplaced() {
	program := a.base.appProgram()
	out, err := exec.Command(program, "version").Output()
	if err != nil || strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "brain-setup")) == version {
		return
	}
	running, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(running); err == nil {
		running = resolved
	}
	if resolvedProgram, _ := filepath.EvalSymlinks(program); resolvedProgram != running && guiBuild == "" && a.base.goos == "windows" {
		return
	}
	a.broadcast(event{"restart", nil})
	time.Sleep(500 * time.Millisecond)
	args := []string{"app", "--replace"}
	if a.windowOpen != nil && !a.windowOpen() {
		args = append(args, "--background")
	}
	// macOS: through LaunchServices, so that Mail and Calendar still ask for »Brain Setup«
	// (place_darwin.go appRestart).
	cmd, wait := a.base.appRestart(program, args)
	hideWindow(cmd)
	// Its own process group: started by launchd (login item), this app's whole group is ended
	// with it when it quits – the new version would go with it, and no window came back
	// (2026-12-08, macOS, update to 0.20.1).
	ownGroup(cmd)
	started := cmd.Start() == nil
	if started && wait {
		started = cmd.Wait() == nil
	}
	if started && a.onQuit != nil {
		a.onQuit()
	}
}

func (a *appServer) open(w http.ResponseWriter, what, dir string) {
	e := a.base
	var err error
	if what == "cli" {
		if dir, err = e.workDir(dir); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	switch what {
	case "cli":
		err = e.openTerminal(dir)
	case "config":
		err = e.openFile(e.configFile())
	case "log":
		err = e.openFile(filepath.Join(e.base, "log.txt"))
	case "folder":
		err = e.openURL("file://" + filepath.ToSlash(e.configDir()))
	default:
		fail(w, 400, "unbekannt")
		return
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// ---- jobs ----------------------------------------------------------------------------------

// testCredentials tries entered values against the services without storing them.
func testCredentials(e *env, m *manifest, values map[string]string) ([]checkResult, map[string]string) {
	problems := map[string]string{}
	try := *e
	dir, err := os.MkdirTemp("", "brain-setup-test-")
	if err != nil {
		return nil, map[string]string{"": err.Error()}
	}
	defer os.RemoveAll(dir)
	for _, c := range m.Config.Credentials {
		value := strings.TrimSpace(values[c.File])
		if value == "" {
			value = e.credentialValue(c)
		} else if clean, problem := c.clean(value); problem != "" {
			problems[c.File] = problem
			value = e.credentialValue(c) // the others are tried with what is there
		} else {
			value = clean
		}
		if value != "" {
			os.WriteFile(filepath.Join(dir, c.File), []byte(value+"\n"), 0o600)
		}
	}
	try.configDirOverride = dir
	return try.checkServices(m), problems
}

// saveCredentials stores entered values, checks them and restarts the service so that
// opencode reads them.
func saveCredentials(e *env, values map[string]string) int {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	changed, bad := false, false
	for _, c := range m.Config.Credentials {
		value := strings.TrimSpace(values[c.File])
		if value == "" || !plainFileName(c.File) {
			continue
		}
		clean, problem := c.clean(value)
		if problem != "" {
			e.say("✗ %s: %s", c.Label, problem)
			bad = true
			continue
		}
		if clean == e.credentialValue(c) {
			continue
		}
		if err := writeAtomic(filepath.Join(e.configDir(), c.File), []byte(clean+"\n"), 0o600); err != nil {
			e.say("✗ %s nicht gespeichert: %v", c.Label, err)
			bad = true
			continue
		}
		e.say("✓ %s gespeichert", c.Label)
		changed = true
	}
	for _, r := range e.checkServices(m) {
		mark := "✓"
		if !r.ok {
			mark, bad = "✗", true
		}
		e.say("%s %s", mark, r.text)
	}
	if changed && exists(e.cliPath()) && exists(e.configFile()) {
		if code := restartAndWait(e); code != exitOK {
			return code
		}
	}
	if bad {
		return exitProblem
	}
	return exitOK
}

func restartAndWait(e *env) int {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	e.localizePlugins(m)
	// words for the person: the restart is asked for in the window (no service, no plugins)
	e.say("Brain Agent startet neu …")
	if err := e.restartService(); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	var targets []string
	for _, entry := range m.Config.Plugins {
		targets = append(targets, pluginPackage(entry))
	}
	timeout := time.Duration(m.ReadyTimeout) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	if err := e.waitReady(targets, timeout); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if err := e.waitPythonEnv(targets); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	e.say("✓ Brain Agent ist wieder bereit")
	return exitOK
}

// ---- specialised agents --------------------------------------------------------------------

func (a *appServer) agentsView(w http.ResponseWriter) {
	data, err := a.base.readAgentsData()
	if data == nil {
		data = &agentsData{}
	}
	agents := []specialAgent{}
	for _, d := range data.Agents {
		d.Key = agentKey(d)
		agents = append(agents, d)
	}
	categories := data.Categories
	if local, lerr := a.base.readLocal(); lerr == nil {
		if own := local.liveAgents(); len(own) > 0 {
			for _, d := range own {
				d.Key, d.Category = agentKey(d), localCategory
				agents = append(agents, d)
			}
			categories = append(append([]agentCategory{}, categories...), agentCategory{ID: localCategory, Name: "Meine Agenten",
				Color: "#2563eb", Description: "nur auf diesem Gerät", Position: 1 << 20})
		}
	}
	view := map[string]any{"agents": agents, "categories": categories, "fetched": data.Fetched, "runs": a.runSnapshot()}
	if err != nil {
		view["error"] = err.Error()
	}
	answer(w, 200, view)
}

func (a *appServer) agentsChanged() { a.broadcast(event{"agents", a.runSnapshot()}) }

// recentRuns: how many finished runs the start page shows; the rest is in the history.
const recentRuns = 5

// runSnapshot: what the start page shows – every run still going, then the newest finished
// ones up to recentRuns in all.
func (a *appServer) runSnapshot() []agentRun {
	out := []agentRun{}
	for _, r := range a.allRuns() {
		if r.State == "running" || r.State == "waiting" || len(out) < recentRuns {
			out = append(out, r)
		}
	}
	return out
}

// runFor finds a run: one this app follows (live), else the stored copy from runs.json – runs of
// the automations and of an earlier start of the app, which the app no longer has in memory.
func (a *appServer) runFor(id string) (*agentRun, bool) {
	if r := a.runs.find(id); r != nil {
		return r, true
	}
	for _, r := range a.base.loadRuns() {
		if r.ID == id {
			return &r, false
		}
	}
	return nil, false
}

// resumeRuns follows again the runs started from the app that were still going when it ended;
// without this they would stay »läuft« for ever. Automations follow their own runs.
func (a *appServer) resumeRuns() {
	for _, r := range a.base.loadRuns() {
		if (r.Trigger != "" && r.Trigger != "manual" && r.Trigger != "test") || (r.State != "running" && r.State != "waiting") ||
			a.runs.find(r.ID) != nil || strings.HasPrefix(r.ID, boardFetchPrefix) { // a program: resumeBoardFetches
			continue
		}
		run := r
		a.runs.mu.Lock()
		a.runs.list = append(a.runs.list, &run)
		a.runs.mu.Unlock()
		go a.base.watchRun(&run, &a.runs, a.agentsChanged)
	}
}

// allRuns: the runs of this app (live) and those of runs.json, newest first.
func (a *appServer) allRuns() []agentRun {
	live := a.runs.snapshot()
	seen := map[string]bool{}
	for _, r := range live {
		seen[r.ID] = true
	}
	for _, r := range a.base.loadRuns() {
		if !seen[r.ID] {
			live = append(live, r)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Started.After(live[j].Started) })
	return live
}

// agentAction: starting, answering a permission, stopping and opening the result need no
// admin key – they do what the user could do in opencode.
func (a *appServer) agentAction(w http.ResponseWriter, path string, req request) {
	e := a.base
	if path == "choosefile" {
		file, err := e.chooseFile()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]string{"file": file})
		return
	}
	if path == "agents/run" {
		def, err := e.findAgent(req.ID, false)
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		start := a.startRun
		if def.hasFetch() {
			start = a.startBoardFetch // an evaluation with a program: fast, no chat
		}
		run, err := start(*def, req.Values, "manual", "")
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, run)
		return
	}
	run, live := a.runFor(req.ID)
	if run == nil {
		fail(w, 404, "unbekannter Lauf")
		return
	}
	// A run nobody here follows (automation, earlier start of the app) keeps its state in runs.json.
	if !live {
		defer func() { e.saveRun(*run); a.agentsChanged() }()
	}
	var err error
	switch path {
	case "agents/permission":
		a.runs.mu.Lock()
		ask := run.Permission
		a.runs.mu.Unlock()
		if ask == nil || (req.What != "once" && req.What != "reject") {
			fail(w, 400, "keine offene Freigabe")
			return
		}
		err = e.api("session.permission.reply", map[string]string{"sessionID": run.SessionID, "requestID": ask.ID},
			map[string]string{"decision": req.What}, nil)
		if err == nil {
			a.runs.mu.Lock()
			run.Permission, run.State = nil, "running"
			a.runs.mu.Unlock()
			a.agentsChanged()
		}
	case "agents/stop":
		err = e.api("session.interrupt", map[string]string{"sessionID": run.SessionID}, map[string]any{}, nil)
		if err == nil {
			a.runs.mu.Lock()
			run.State = "stopped"
			a.runs.mu.Unlock()
			a.agentsChanged()
		}
	case "agents/open":
		switch {
		case req.What == "folder" && run.Output != "":
			err = e.revealFile(run.Output)
		case req.What == "folder":
			err = e.openURL("file://" + filepath.ToSlash(run.Directory))
		case run.Output != "" && exists(run.Output):
			err = e.openURL(fileURI(run.Output))
		default:
			err = fmt.Errorf("die Datei ist nicht da")
		}
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// programStamp: when the file behind a program path (a link on macOS) last changed.
func programStamp(path string) time.Time {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// chatLink: an address a link in the chat hands to the system – any scheme, the system decides
// what opens it (owner's decision 2026-12-13: programs are managed centrally). Only what is no
// address at all is refused: no scheme, control characters, or a scheme that means something only
// inside a page (javascript:, data:, blob:, about:).
func chatLink(address string) bool {
	if address == "" || len(address) > 8192 || strings.ContainsAny(address, "\x00\r\n") {
		return false
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "javascript", "data", "blob", "about":
		return false
	case "http", "https":
		return u.Host != ""
	}
	return u.Opaque != "" || u.Host != "" || u.Path != ""
}
