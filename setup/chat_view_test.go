package main

// Runs that are not chats (4.3b), an evaluation in the chat (4.4b) and views in place of their
// block (4.5d, way A): the list, the archive, »Im Chat ändern«/»Im Chat nachfragen«, the proxy's
// routes for embed.js.

import (
	"encoding/json"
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

// viewService: a stand-in for the background service with runs of every kind; it keeps what was
// sent (created sessions, prompts, changes).
type viewService struct {
	*httptest.Server
	mu      sync.Mutex
	created []string
	prompts map[string][]string
	patched map[string]map[string]any
}

func newViewService(t *testing.T) *viewService {
	v := &viewService{prompts: map[string][]string{}, patched: map[string]map[string]any{}}
	v.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := func(s string) { fmt.Fprintf(w, `{"data":%s}`, s) }
		id := strings.TrimPrefix(r.URL.Path, "/api/session/")
		switch {
		case r.URL.Path == "/api/info":
			data(`{}`)
		case r.URL.Path == "/api/session" && r.Method == "GET":
			data(`[
				{"id":"s-chat","title":"Ein Chat","time":{"created":1,"updated":10}},
				{"id":"s-hand","title":"Agent von Hand","metadata":{"brainAgent":"brief","trigger":"manual"},"time":{"created":1,"updated":9}},
				{"id":"s-view","title":"Kreditanträge","metadata":{"brainAgent":"local:kredite","trigger":"manual","view":true},"time":{"created":1,"updated":8}},
				{"id":"s-plan","title":"Morgens","metadata":{"brainAgent":"kyc","trigger":"schedule","view":true},"time":{"created":1,"updated":7}},
				{"id":"s-failed","title":"Kaputt","outcome":"failed","metadata":{"view":true},"time":{"created":1,"updated":6}},
				{"id":"s-asks","title":"Wartet","metadata":{"view":true},"time":{"created":1,"updated":5}},
				{"id":"s-kept","title":"Nachgefragt","metadata":{"view":true,"kept":true},"time":{"created":1,"updated":4}}
			]`)
		case r.URL.Path == "/api/session" && r.Method == "POST":
			var body struct {
				Location struct {
					Directory string `json:"directory"`
				} `json:"location"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			v.mu.Lock()
			v.created = append(v.created, body.Location.Directory)
			v.mu.Unlock()
			data(`{"id":"s-new"}`)
		case r.URL.Path == "/api/session/active":
			data(`{"s-asks":{"type":"running"},"s-view":{"type":"running"}}`)
		case r.URL.Path == "/api/session/s-asks/permission":
			data(`[{"action":"webfetch","resources":["*"]}]`)
		case strings.HasSuffix(r.URL.Path, "/permission"), strings.HasSuffix(r.URL.Path, "/form"):
			data(`[]`)
		case strings.HasSuffix(r.URL.Path, "/prompt") && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			v.mu.Lock()
			s := strings.TrimSuffix(id, "/prompt")
			v.prompts[s] = append(v.prompts[s], string(body))
			v.mu.Unlock()
			w.WriteHeader(204)
		case r.Method == "PATCH":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			v.mu.Lock()
			v.patched[id] = body
			v.mu.Unlock()
			w.WriteHeader(204)
		case r.Method == "GET" && id == "s-run":
			data(`{"id":"s-run","time":{"created":1,"updated":1,"archived":3},"metadata":{"brainAgent":"local:kredite","view":true,"trigger":"manual"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(v.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":%q}`, v.URL, fakePassword)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	return v
}

// The list: runs of evaluations and of schedules are no chats – only while they ask, or once the
// user opened one; agents by hand and ordinary chats stay; failed runs are no chats either.
func TestChatListHidesRunsThatAreNotChats(t *testing.T) {
	d := newDevice(t)
	newViewService(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	view, err := srv.chatsView()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	got := map[string]*chatItem{}
	for _, c := range view["chats"].([]*chatItem) {
		ids = append(ids, c.ID)
		got[c.ID] = c
	}
	if strings.Join(ids, " ") != "s-chat s-hand s-asks s-kept" {
		t.Errorf("listed: %v", ids)
	}
	if c := got["s-asks"]; c == nil || c.State != "waiting" || !strings.HasPrefix(c.Ask, "Freigabe") {
		t.Errorf("a run that needs the user: %+v", c)
	}
}

func TestViewRunKinds(t *testing.T) {
	for _, c := range []struct {
		board   bool
		trigger string
		want    bool
	}{{true, "manual", true}, {true, "test", true}, {false, "schedule", true}, {false, "event", true}, {false, "manual", false}, {false, "test", false}} {
		if viewRun(c.board, c.trigger) != c.want {
			t.Errorf("viewRun(%v, %q) != %v", c.board, c.trigger, c.want)
		}
	}
	if hiddenRun(map[string]any{"view": true, "kept": true}) || !hiddenRun(map[string]any{"view": true}) || hiddenRun(nil) {
		t.Error("hiddenRun")
	}
}

// A run that is not a chat is marked when it starts and archived when it is over – unless the
// user opened it meanwhile; a run by hand is neither.
func TestViewRunsAreMarkedAndArchived(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	script := d.read(".opencode", "bin", "opencode")
	d.write(strings.Replace(script, `"api session.get") echo '{"data":{"id":"ses_run"}}' ;;`,
		`"api session.get") cat "$D/session" 2>/dev/null || echo '{"data":{"id":"ses_run"}}' ;;`, 1), ".opencode", "bin", "opencode")
	os.Chmod(d.path(".opencode", "bin", "opencode"), 0o755)
	e := d.env()
	def := specialAgent{ID: "kyc", Name: "KYC", Prompt: "p", Output: agentOutput{Type: "text"}}

	d.write("", "fake", "calls")
	run, err := e.startSpecialAgent(def, nil, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	if calls := d.read("fake", "calls"); !strings.Contains(calls, `"view":true`) {
		t.Errorf("not marked:\n%s", calls)
	}
	var runs agentRuns
	runs.list = []*agentRun{run}
	e.watchRun(run, &runs, func() {})
	if calls := d.read("fake", "calls"); run.State != "done" || !strings.Contains(calls, `session.update --param sessionID=ses_run --data {"archived":true}`) {
		t.Errorf("not archived (%s):\n%s", run.State, calls)
	}

	// Opened by the user meanwhile: stays.
	d.write(`{"data":{"id":"ses_run","metadata":{"view":true,"kept":true}}}`, "fake", "session")
	d.write("", "fake", "calls")
	e.archiveViewRun(agentRun{SessionID: "ses_run", Trigger: "event", State: "done"})
	if strings.Contains(d.read("fake", "calls"), "session.update") {
		t.Error("a run the user opened was archived")
	}

	// By hand: no mark, no archive; still running: no archive.
	d.write("", "fake", "calls")
	run, _ = e.startSpecialAgent(def, nil, "manual")
	e.archiveViewRun(agentRun{SessionID: "ses_run", Trigger: "manual", State: "done"})
	e.archiveViewRun(agentRun{SessionID: "ses_run", Board: true, State: "running"})
	if calls := d.read("fake", "calls"); strings.Contains(calls, `"view"`) || strings.Contains(calls, "session.update") {
		t.Errorf("a run by hand:\n%s", calls)
	}
}

// »Im Chat ändern« and »Im Chat nachfragen«.
func TestEvaluationInTheChat(t *testing.T) {
	d := newDevice(t)
	v := newViewService(t)
	e := d.env()
	srv, err := newAppServer(e)
	if err != nil {
		t.Fatal(err)
	}
	needPython(t)
	installFakeAnsichten(d)
	if _, err := e.saveLocalDraft(boardAgent(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive("kredite", ""); err != nil {
		t.Fatal(err)
	}
	call := func(path string, body map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/%s", srv.port, path), strings.NewReader(string(raw)))
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	// Change: a new chat with the task that names the evaluation.
	code, out := call("chat/change", map[string]any{"key": "local:kredite"})
	if code != 200 || out["id"] != "s-new" {
		t.Fatalf("change: %d %v", code, out)
	}
	v.mu.Lock()
	p := strings.Join(v.prompts["s-new"], "")
	v.mu.Unlock()
	if !strings.Contains(p, `KI-Applikation „Kreditanträge“ ändern (local:kredite)`) {
		t.Errorf("task: %s", p)
	}
	if code, _ := call("chat/change", map[string]any{"key": "local:fehlt"}); code != 400 {
		t.Errorf("unknown evaluation: %d", code)
	}

	// Ask about a state whose run had a chat: that chat, back from the archive and kept.
	e.saveRun(agentRun{ID: "s-run", Agent: "local:kredite", SessionID: "s-run", Board: true, State: "done", Started: time.Now()})
	code, out = call("chat/followup", map[string]any{"key": "local:kredite", "id": "s-run"})
	v.mu.Lock()
	patch := v.patched["s-run"]
	v.mu.Unlock()
	if code != 200 || out["id"] != "s-run" || patch["archived"] != false || patch["metadata"].(map[string]any)["kept"] != true ||
		patch["metadata"].(map[string]any)["brainAgent"] != "local:kredite" {
		t.Fatalf("followup with a chat: %d %v %v", code, out, patch)
	}

	// A state without a chat (a program): first the question, then a new chat with the cut-out.
	e.saveRun(agentRun{ID: "holen-1", Agent: "local:kredite", Board: true, State: "done", Started: time.Now(), Directory: filepath.Join(e.boardFolder("local:kredite"), "arbeit")})
	if code, out = call("chat/followup", map[string]any{"key": "local:kredite", "id": "holen-1"}); code != 200 || out["ask"] != true {
		t.Fatalf("no question: %d %v", code, out)
	}
	cut := "Filter Status: offen\n\nAntrag | Betrag\nA-1 | 1.200\n" + strings.Repeat("x", boardContextMax)
	code, out = call("chat/followup", map[string]any{"key": "local:kredite", "id": "holen-1", "note": "Warum ist A-1 so hoch?", "what": cut})
	v.mu.Lock()
	p = v.prompts["s-new"][len(v.prompts["s-new"])-1]
	created := v.created[len(v.created)-1]
	v.mu.Unlock()
	var sent struct {
		Text string `json:"text"`
	}
	json.Unmarshal([]byte(p), &sent)
	if code != 200 || out["id"] != "s-new" || !strings.HasPrefix(sent.Text, "Warum ist A-1 so hoch?\n\nZur KI-Applikation „Kreditanträge“ (local:kredite):") ||
		!strings.Contains(sent.Text, "A-1 | 1.200") || len([]rune(sent.Text)) > boardContextMax+200 {
		t.Errorf("followup without a chat: %d %v\n%.300s", code, out, sent.Text)
	}
	if filepath.Dir(created) != e.chatsHome() {
		t.Errorf("folder: %s (a folder of its own, not the personal folder)", created)
	}
	if code, _ := call("chat/followup", map[string]any{"key": "local:fehlt", "note": "x"}); code != 400 {
		t.Errorf("unknown evaluation: %d", code)
	}
}

// Way A: the proxy tells embed.js what to show for a block, and serves the renderer.
func TestInlineBoardThroughTheProxy(t *testing.T) {
	d := newDevice(t)
	newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeBoardChats()
	srv.boardChat = f.boardChats
	p := srv.proxy
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(p.origin() + "/__brain/enter?t=" + srv.token + "&to=/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	var cookie string
	for _, c := range res.Cookies() {
		cookie = c.Name + "=" + c.Value
	}
	do := func(method, path, body, cookie string) (int, string) {
		req, _ := http.NewRequest(method, p.origin()+path, strings.NewReader(body))
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	ask := func(session, text string) boardInline {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"session": session, "text": text})
		code, out := do("POST", "/__brain/board", string(body), cookie)
		var r boardInline
		if code != 200 || json.Unmarshal([]byte(out), &r) != nil {
			t.Fatalf("%d %s", code, out)
		}
		return r
	}

	// Only the window's frame.
	if code, _ := do("POST", "/__brain/board", `{"session":"ses_1","text":"x"}`, ""); code != 403 {
		t.Errorf("without the cookie: %d", code)
	}
	if code, _ := do("GET", "/__brain/board.js", "", ""); code != 403 {
		t.Errorf("renderer without the cookie: %d", code)
	}
	// No plugin: off.
	if r := ask("ses_1", chatPage); r.State != "off" {
		t.Errorf("without the plugin: %+v", r)
	}
	if code, _ := do("GET", "/__brain/board.js", "", cookie); code != 404 {
		t.Errorf("renderer without the plugin: %d", code)
	}
	installFakeAnsichten(d)
	if code, body := do("GET", "/__brain/board.js", "", cookie); code != 200 || !strings.Contains(body, "drawBoard") {
		t.Errorf("board.js: %d %s", code, body)
	}
	if code, body := do("GET", "/__brain/board.css", "", cookie); code != 200 || body != ".bb{}" {
		t.Errorf("board.css: %d %s", code, body)
	}

	// Streaming: not known yet – wait (and the chat is followed from now on).
	half := chatPage[:40]
	if r := ask("ses_1", half); r.State != "wait" {
		t.Errorf("half a block: %+v", r)
	}
	f.pending.Wait()
	// The block complete in the stream: checked, then shown with its message and number.
	broken := `{"title": "Kaputt"}`
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_1", 0, map[string]any{"text": "Hier:\n```brain-ansicht\n" + chatPage + "\n```\nUnd:\n```brain-ansicht\n" + broken + "\n```\n"}))
	f.pending.Wait()
	r := ask("ses_1", chatPage+"\n")
	if r.State != "ok" || r.Message != "msg_1" || r.Index != 0 || !strings.Contains(string(r.Board), "Fristen") || r.Own {
		t.Errorf("valid: %+v", r)
	}
	if r := ask("ses_1", broken); r.State != "invalid" || r.Index != 1 {
		t.Errorf("invalid: %+v", r)
	}
	// The page shows other values than the stream (protected values): by its unique title, drawn as shown.
	shown := strings.Replace(chatPage, "A-1", "A-7", 1)
	if r := ask("ses_1", shown); r.State != "ok" || !r.Own || !strings.Contains(string(r.Board), "A-7") {
		t.Errorf("by title: %+v", r)
	}
	if r := ask("ses_2", chatPage); r.State != "wait" {
		t.Errorf("another chat: %+v", r)
	}
	if code, _ := do("POST", "/__brain/board", `{"session":"../x","text":"x"}`, cookie); code != 400 {
		t.Errorf("bad session: %d", code)
	}
}
