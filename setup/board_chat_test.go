package main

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

const chatPage = `{"board": 1, "title": "Fristen der nächsten Wochen", "data": {"fristen": {"columns": {"akte": "text"}, "rows": [{"akte": "A-1"}]}},
 "layout": [{"type": "table", "data": "fristen"}]}`

// fakeBoardChats: views without the plugin and the service – a page is fine with "board": 1; every
// check and every message to the window is counted.
type fakeBoardChats struct {
	*boardChats
	mu      sync.Mutex
	checked []string
	told    []string
	answers []boardChatAnswer
}

func newFakeBoardChats() *fakeBoardChats {
	f := &fakeBoardChats{boardChats: newBoardChats(nil)}
	f.check = func(page []byte) (bool, []boardIssue, *boardInfo, error) {
		f.mu.Lock()
		f.checked = append(f.checked, string(page))
		f.mu.Unlock()
		var p map[string]any
		if json.Unmarshal(page, &p) != nil {
			return false, []boardIssue{{Code: "json", Detail: "no JSON"}}, nil, nil
		}
		if p["board"] != float64(1) {
			return false, []boardIssue{{Code: "board", Detail: "must be 1", At: "board"}}, nil, nil
		}
		info := &boardInfo{Datasets: map[string]map[string]string{}}
		if sets, ok := p["data"].(map[string]any); ok {
			for k := range sets {
				info.Datasets[k] = map[string]string{}
			}
		}
		var walk func(x any)
		walk = func(x any) {
			switch t := x.(type) {
			case []any:
				for _, y := range t {
					walk(y)
				}
			case map[string]any:
				if s, ok := t["type"].(string); ok {
					info.Types = append(info.Types, s)
				}
				for k, y := range t {
					if k != "data" && k != "rows" {
						walk(y)
					}
				}
			}
		}
		walk(p["layout"])
		return true, nil, info, nil
	}
	f.fetch = func(string) ([]boardChatAnswer, error) { return f.answers, nil }
	f.notify = func(s string) { f.mu.Lock(); f.told = append(f.told, s); f.mu.Unlock() }
	n := int64(0)
	f.now = func() int64 { n++; return n }
	return f
}

func (f *fakeBoardChats) checks() int {
	f.pending.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.checked)
}

func (f *fakeBoardChats) send(t *testing.T, kind string, data map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": "evt", "type": kind, "data": data})
	f.event(raw)
}

func textEvent(session, message string, ordinal int, extra map[string]any) map[string]any {
	d := map[string]any{"sessionID": session, "assistantMessageID": message, "ordinal": ordinal}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func TestBoardBlocksOnlyWhenComplete(t *testing.T) {
	block := "```brain-ansicht\n" + chatPage + "\n```"
	cases := []struct {
		text  string
		final bool
		want  int
	}{
		{"Hier die Übersicht:\n```brain-ans", false, 0},
		{"Hier:\n```brain-ansicht\n{\"board\": 1,", false, 0},
		{"Hier:\n" + block, false, 0}, // the fence may still grow (````) or the line go on
		{"Hier:\n" + block, true, 1},
		{"Hier:\n" + block + "\n", false, 1},
		{"Hier:\n" + block + "\nNoch eine:\n" + block + "\nfertig", false, 2},
		{"```json\n{\"board\": 1}\n```\n", true, 0},             // another language
		{"text ```brain-ansicht\n{}\n```\n", true, 0},           // not at the start of a line
		{"````brain-ansicht\n{}\n```\nweiter\n````\n", true, 1}, // closed by as many backticks
		{"  ```brain-ansicht\r\n{\"a\": 1}\r\n  ```\r\n", false, 1},
	}
	for i, c := range cases {
		if got := boardBlocks(c.text, c.final); len(got) != c.want {
			t.Errorf("%d: %d blocks, want %d: %q", i, len(got), c.want, got)
		}
	}
	got := boardBlocks("a\n"+block+"\n", false)
	if len(got) != 1 || got[0] != chatPage {
		t.Errorf("content: %q", got)
	}
	if got := boardBlocks("````brain-ansicht\n{}\n```\nweiter\n````\n", true); got[0] != "{}\n```\nweiter" {
		t.Errorf("long fence: %q", got)
	}
}

// Streamed in small pieces: nothing before the closing fence, one check when it is complete, none
// again for the same version (the end of the part, the message list).
func TestBoardChatStreamChecksOnce(t *testing.T) {
	f := newFakeBoardChats()
	f.show("ses_1")
	text := "Hier die Fristen:\n```brain-ansicht\n" + chatPage + "\n```\nSag Bescheid, wenn du mehr brauchst."
	f.send(t, "session.text.started", textEvent("ses_1", "msg_1", 0, nil))
	cut := strings.Index(text, "\n```\nSag") + 4 // up to the closing fence, without its line break
	for i := 0; i < cut; i += 7 {
		f.send(t, "session.text.delta", textEvent("ses_1", "msg_1", 0, map[string]any{"delta": text[i:min(i+7, cut)]}))
	}
	if n := f.checks(); n != 0 || len(f.views("ses_1")) != 0 {
		t.Fatalf("before the block is complete: %d checks, %v", n, f.views("ses_1"))
	}
	f.send(t, "session.text.delta", textEvent("ses_1", "msg_1", 0, map[string]any{"delta": text[cut:]}))
	if n := f.checks(); n != 1 {
		t.Fatalf("complete: %d checks", n)
	}
	views := f.views("ses_1")
	if len(views) != 1 || !views[0].OK || views[0].Title != "Fristen der nächsten Wochen" || views[0].Message != "msg_1" ||
		views[0].Index != 0 || string(views[0].Board) != chatPage {
		t.Fatalf("view: %+v", views)
	}
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_1", 0, map[string]any{"text": text}))
	f.answers = []boardChatAnswer{answer1("msg_1", text)}
	f.connected() // the stream came back: the chat is looked through again
	if n := f.checks(); n != 1 {
		t.Errorf("checked again: %d", n)
	}
	f.mu.Lock()
	told := len(f.told)
	f.mu.Unlock()
	if told != 1 {
		t.Errorf("window told %d times", told)
	}
}

func answer1(id, text string) boardChatAnswer {
	var a boardChatAnswer
	json.Unmarshal([]byte(fmt.Sprintf(`{"id":%q,"type":"assistant","time":{"created":5,"completed":6},"content":[{"type":"reasoning","text":"x"},{"type":"text","text":%q}]}`, id, text)), &a)
	return a
}

// Several blocks in one answer, an invalid one, one over 200 KB; the same block in another answer
// is not checked again.
func TestBoardChatSeveralInvalidAndTooLarge(t *testing.T) {
	f := newFakeBoardChats()
	f.show("ses_1")
	big := `{"board": 1, "title": "Groß", "data": {"x": {"columns": {"a": "text"}, "rows": [` +
		strings.Repeat(`{"a": "`+strings.Repeat("x", 90)+`"},`, 2300) + `{"a": ""}]}}, "layout": []}`
	text := "Erst:\n```brain-ansicht\n" + chatPage + "\n```\nDann:\n```brain-ansicht\n{\"board\": 2, \"title\": \"Kaputt\"}\n```\n" +
		"Und:\n```brain-ansicht\n" + big + "\n```"
	f.send(t, "session.text.started", textEvent("ses_1", "msg_1", 0, nil))
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_1", 0, map[string]any{"text": text}))
	if n := f.checks(); n != 2 {
		t.Errorf("checks: %d (the large one is not checked)", n)
	}
	views := f.views("ses_1")
	if len(views) != 3 {
		t.Fatalf("views: %+v", views)
	}
	if !views[0].OK || views[1].OK || views[1].Title != "Kaputt" || views[1].Board != nil || views[2].OK || views[2].Title != "Groß" || views[2].Board != nil {
		t.Errorf("views: %+v", views)
	}
	for i, v := range views {
		if v.Index != i {
			t.Errorf("index %d: %d", i, v.Index)
		}
	}
	// The same page in the next answer: from the hash, no new check.
	f.send(t, "session.message.content.updated", map[string]any{"sessionID": "ses_1", "messageID": "msg_2",
		"content": []map[string]any{{"type": "text", "text": "Nochmal:\n```brain-ansicht\n" + chatPage + "\n```"}}})
	if n := f.checks(); n != 2 {
		t.Errorf("same page checked again: %d", n)
	}
	if views = f.views("ses_1"); len(views) != 4 || views[3].Message != "msg_2" || !views[3].OK {
		t.Errorf("newest: %+v", views)
	}
	// A chat the window does not show is not followed.
	f.send(t, "session.text.started", textEvent("ses_9", "msg_9", 0, nil))
	f.send(t, "session.text.ended", textEvent("ses_9", "msg_9", 0, map[string]any{"text": "```brain-ansicht\n{\"board\": 1, \"title\": \"Andere\"}\n```"}))
	if n := f.checks(); n != 2 || len(f.views("ses_9")) != 0 {
		t.Errorf("other chat: %d checks, %v", n, f.views("ses_9"))
	}
}

// A chat opened later: its answers from the message list; an answer still streaming completes with
// the end of its part.
func TestBoardChatLooksThroughOpenedChat(t *testing.T) {
	f := newFakeBoardChats()
	half := answer1("msg_2", "Gleich:\n```brain-ansicht\n{\"board\": 1, \"title\": \"Zwei\"")
	half.Time.Completed = 0
	f.answers = []boardChatAnswer{half, answer1("msg_1", "Alt:\n```brain-ansicht\n"+chatPage+"\n```")}
	f.show("ses_1")
	if n := f.checks(); n != 1 {
		t.Fatalf("checks: %d", n)
	}
	f.send(t, "session.text.delta", textEvent("ses_1", "msg_2", 3, map[string]any{"delta": ", \"layout\": []}\n```\n"}))
	if n := f.checks(); n != 1 {
		t.Errorf("a delta of a part not seen from its start: %d", n)
	}
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_2", 3, map[string]any{"text": "Gleich:\n```brain-ansicht\n{\"board\": 1, \"title\": \"Zwei\", \"layout\": []}\n```"}))
	n := f.checks()
	views := f.views("ses_1")
	if n != 2 || len(views) != 2 || views[0].Message != "msg_1" || views[1].Title != "Zwei" || !views[1].OK {
		t.Errorf("views: %+v", views)
	}
}

// The window's calls: the list of a chat's views, a question into the chat, a source.
func TestBoardChatAPI(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	var prompts []string
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vertrag.pdf"), []byte("%PDF"), 0o644)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/info":
			fmt.Fprint(w, `{"data":{}}`)
		case r.URL.Path == "/api/session/ses_1/prompt" && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			prompts = append(prompts, string(body))
			mu.Unlock()
			fmt.Fprint(w, `{"data":{}}`)
		case r.URL.Path == "/api/session/ses_1":
			fmt.Fprintf(w, `{"data":{"id":"ses_1","location":{"directory":%q}}}`, dir)
		default:
			w.WriteHeader(404)
		}
	}))
	defer service.Close()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":%q}`, service.URL, fakePassword)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })

	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeBoardChats()
	srv.boardChat = f.boardChats
	base := fmt.Sprintf("http://127.0.0.1:%d/api/", srv.port)
	get := func(path string) (int, map[string]any) {
		req, _ := http.NewRequest("GET", base+path, nil)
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
	post := func(path, body string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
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

	// Without the plugin: no views, the chat is not followed.
	if code, out := get("chat/ses_1/boards"); code != 200 || out["installed"] != false || len(out["boards"].([]any)) != 0 {
		t.Fatalf("without plugin: %d %v", code, out)
	}
	installFakeAnsichten(d)
	f.answers = []boardChatAnswer{answer1("msg_1", "```brain-ansicht\n"+chatPage+"\n```\n```brain-ansicht\n{\"title\": \"Kaputt\"}\n```")}
	get("chat/ses_1/boards")
	f.pending.Wait()
	code, out := get("chat/ses_1/boards")
	list, _ := out["boards"].([]any)
	if code != 200 || out["installed"] != true || len(list) != 2 {
		t.Fatalf("boards: %d %v", code, out)
	}
	first, second := list[0].(map[string]any), list[1].(map[string]any)
	if first["message"] != "msg_1" || first["index"] != float64(0) || first["ok"] != true || first["title"] != "Fristen der nächsten Wochen" || first["board"] == nil {
		t.Errorf("first: %v", first)
	}
	if second["ok"] != false || second["title"] != "Kaputt" || second["board"] != nil || second["index"] != float64(1) {
		t.Errorf("second: %v", second)
	}
	if code, _ := get("chat/a.b/boards"); code != 400 {
		t.Errorf("bad id: %d", code)
	}

	// A question goes to the chat as the user's message, queued.
	if code, out := post("chat/ask", `{"id":"ses_1","note":"  Was ist mit Akte A-1?  "}`); code != 200 {
		t.Fatalf("ask: %d %v", code, out)
	}
	mu.Lock()
	if len(prompts) != 1 || !strings.Contains(prompts[0], `"text":"Was ist mit Akte A-1?"`) || !strings.Contains(prompts[0], `"delivery":"queue"`) {
		t.Errorf("prompt: %q", prompts)
	}
	mu.Unlock()
	if code, _ := post("chat/ask", `{"id":"ses_1","note":" "}`); code != 400 {
		t.Errorf("empty question: %d", code)
	}

	// A source: relative to the chat's folder; a missing file is a short message.
	path, err := srv.sourcePath("ses_1", "vertrag.pdf")
	if err != nil || path != filepath.Join(dir, "vertrag.pdf") {
		t.Errorf("source: %q %v", path, err)
	}
	if _, err := srv.sourcePath("ses_1", "fehlt.pdf"); err == nil {
		t.Error("missing file found")
	}
	if _, err := srv.sourcePath("ses_1", "https://example.org/x.pdf"); err == nil {
		t.Error("a web address passed")
	}
	if code, out := post("chat/source", `{"id":"ses_1","what":"fehlt.pdf"}`); code != 404 || out["error"] != "Die Datei ist gerade nicht erreichbar." {
		t.Errorf("missing source: %d %v", code, out)
	}
}

// From opencode's event stream to the window: the text events of the chat shown become a view.
func TestBoardChatFromTheEventStream(t *testing.T) {
	d := newDevice(t)
	text := "Hier:\n```brain-ansicht\n" + chatPage + "\n```\n"
	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(kind string, data map[string]any) {
			raw, _ := json.Marshal(map[string]any{"id": "e", "type": kind, "data": data})
			fmt.Fprintf(w, "data: %s\n\n", raw)
		}
		ev("server.connected", map[string]any{})
		ev("session.text.started", textEvent("ses_1", "msg_1", 0, nil))
		for _, part := range []string{text[:30], text[30:]} {
			ev("session.text.delta", textEvent("ses_1", "msg_1", 0, map[string]any{"delta": part}))
		}
	}))
	defer stream.Close()
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeBoardChats()
	f.notify = func(s string) { srv.broadcast(event{boardChatEvent, map[string]string{"session": s}}) }
	srv.boardChat = f.boardChats
	f.show("ses_1")
	ch := make(chan event, 8)
	srv.mu.Lock()
	srv.listeners[ch] = true
	srv.mu.Unlock()
	srv.followEvents(&ocService{URL: stream.URL, Password: fakePassword})
	f.pending.Wait()
	select {
	case ev := <-ch:
		if m, _ := ev.Data.(map[string]string); ev.Kind != "chatboards" || m["session"] != "ses_1" {
			t.Errorf("event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the window was not told")
	}
	if v := f.views("ses_1"); len(v) != 1 || !v[0].OK || f.checks() != 1 {
		t.Errorf("views: %+v", v)
	}
}
