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

const brokenPage = `{"board": 2, "title": "Kaputt"}`

const formPage = `{"board": 1, "title": "Kreditanfrage Steiner KG", "layout": [
 {"type": "input", "id": "kunde", "label": "Kunde", "kind": "text", "value": "Steiner KG"},
 {"type": "input", "id": "betrag", "label": "Betrag", "kind": "money", "value": 250000},
 {"type": "input", "id": "zins", "label": "Zins", "kind": "percent"},
 {"type": "input", "id": "termin", "label": "Auszahlung", "kind": "date"},
 {"type": "input", "id": "eilig", "label": "Eilig", "kind": "check"},
 {"type": "checklist", "id": "schritte", "items": ["Prüfen", "Anlegen", "Melden"]},
 {"type": "buttons", "buttons": [{"label": "Kreditanfrage abschicken", "action": "send"}, {"label": "Abbrechen", "action": "cancel"}]}]}`

// repairs records what goes back to the model.
type repairLog struct {
	mu   sync.Mutex
	sent []string
	fail bool
}

func (r *repairLog) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.sent...)
}

func withRepairs(f *fakeBoardChats) *repairLog {
	r := &repairLog{}
	f.repair = func(session, text string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.fail {
			return fmt.Errorf("weg")
		}
		r.sent = append(r.sent, session+": "+text)
		return nil
	}
	return r
}

// answerTurn: one answer streamed in a chat and the end of its turn.
func answerTurn(t *testing.T, f *fakeBoardChats, session, message, text string) {
	t.Helper()
	f.send(t, "session.execution.started", map[string]any{"sessionID": session})
	f.pending.Wait()
	f.send(t, "session.text.started", textEvent(session, message, 0, nil))
	f.send(t, "session.text.delta", textEvent(session, message, 0, map[string]any{"delta": text}))
	f.send(t, "session.text.ended", textEvent(session, message, 0, map[string]any{"text": text}))
	f.pending.Wait()
	f.send(t, "session.execution.succeeded", map[string]any{"sessionID": session})
	f.pending.Wait()
}

func block(page string) string { return "Hier:\n```brain-ansicht\n" + page + "\n```\n" }

// A broken view goes back to the model with its problems, hidden; the answers to the repairs
// belong to the same chain, which ends after 3 rounds even if the answers stay broken.
func TestBoardChatRepairEndsAfterThreeRounds(t *testing.T) {
	f := newFakeBoardChats()
	r := withRepairs(f)
	f.show("ses_1")
	f.pending.Wait()
	// While it streams and before the turn ends: »Wird korrigiert …« already.
	f.send(t, "session.text.started", textEvent("ses_1", "msg_1", 0, nil))
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_1", 0, map[string]any{"text": block(brokenPage)}))
	f.pending.Wait()
	if v := f.views("ses_1"); len(v) != 1 || v[0].OK || !v[0].Fixing || len(r.list()) != 0 {
		t.Fatalf("before the end of the turn: %+v %q", v, r.list())
	}
	f.send(t, "session.execution.succeeded", map[string]any{"sessionID": "ses_1"})
	f.pending.Wait()
	sent := r.list()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "ses_1: ") || !strings.Contains(sent[0], "- board must be 1 (board)") ||
		!strings.Contains(sent[0], "Kaputt:") || !strings.Contains(sent[0], "round 1 of 3") {
		t.Fatalf("repair: %q", sent)
	}
	for i, id := range []string{"msg_2", "msg_3"} {
		answerTurn(t, f, "ses_1", id, block(brokenPage))
		if n := len(r.list()); n != i+2 {
			t.Fatalf("round %d: %d repairs", i+2, n)
		}
	}
	if !strings.Contains(r.list()[2], "round 3 of 3") {
		t.Errorf("third: %q", r.list()[2])
	}
	// The answer to the third repair is broken again: no fourth, and the views no longer wait.
	answerTurn(t, f, "ses_1", "msg_4", block(brokenPage))
	if n := len(r.list()); n != 3 {
		t.Fatalf("after three rounds: %d repairs", n)
	}
	for _, v := range f.views("ses_1") {
		if v.Fixing || v.OK {
			t.Errorf("still fixing: %+v", v)
		}
	}
	// Another answer the user asked for is a chain of its own.
	f.mu.Lock()
	f.sessions["ses_1"].awaiting = ""
	f.mu.Unlock()
	answerTurn(t, f, "ses_1", "msg_5", block(brokenPage))
	if n := len(r.list()); n != 4 {
		t.Errorf("a new chain: %d repairs", n)
	}
}

// A repair whose answer checks ends the chain; the broken view gives way to it.
func TestBoardChatRepairThatChecksEnds(t *testing.T) {
	f := newFakeBoardChats()
	r := withRepairs(f)
	f.show("ses_1")
	f.pending.Wait()
	answerTurn(t, f, "ses_1", "msg_1", block(brokenPage))
	answerTurn(t, f, "ses_1", "msg_2", block(chatPage))
	if n := len(r.list()); n != 1 {
		t.Fatalf("repairs: %d", n)
	}
	v := f.views("ses_1")
	if len(v) != 1 || !v[0].OK || v[0].Message != "msg_2" || v[0].Fixing {
		t.Fatalf("views: %+v", v)
	}
	// An answer with no view at all ends a chain too; a repair that could not be sent does not wait.
	answerTurn(t, f, "ses_1", "msg_3", block(brokenPage))
	answerTurn(t, f, "ses_1", "msg_4", "Das geht so nicht.")
	if v := f.views("ses_1"); len(v) != 2 || v[1].Fixing {
		t.Errorf("after a text answer: %+v", v)
	}
	r.mu.Lock()
	r.fail = true
	r.mu.Unlock()
	answerTurn(t, f, "ses_1", "msg_5", block(brokenPage))
	if v := f.views("ses_1"); v[len(v)-1].Fixing {
		t.Errorf("failed repair still waits: %+v", v)
	}
}

// Answers looked through when a chat is opened are never repaired; a turn that brings no answer to
// the repair stops the waiting; no more than boardRepairHour repairs an hour.
func TestBoardChatRepairOnlyLiveAndLimited(t *testing.T) {
	f := newFakeBoardChats()
	r := withRepairs(f)
	f.answers = []boardChatAnswer{answer1("msg_0", block(brokenPage))}
	f.show("ses_1")
	f.pending.Wait()
	f.send(t, "session.execution.succeeded", map[string]any{"sessionID": "ses_1"})
	f.pending.Wait()
	if v := f.views("ses_1"); len(v) != 1 || v[0].Fixing || len(r.list()) != 0 {
		t.Fatalf("old answer: %+v %q", v, r.list())
	}
	answerTurn(t, f, "ses_1", "msg_1", block(brokenPage))
	f.send(t, "session.execution.failed", map[string]any{"sessionID": "ses_1"})
	f.pending.Wait()
	if v := f.views("ses_1"); v[len(v)-1].Fixing {
		t.Errorf("unanswered repair still waits: %+v", v)
	}
	f.mu.Lock()
	s := f.sessions["ses_1"]
	for len(s.sent) < boardRepairHour {
		s.sent = append(s.sent, f.now())
	}
	f.mu.Unlock()
	before := len(r.list())
	answerTurn(t, f, "ses_1", "msg_9", block(`{"board": 3}`))
	if len(r.list()) != before {
		t.Errorf("over the hourly limit: %q", r.list())
	}
	// At most 10 problems are named.
	var bad []*boardChatView
	for i := 0; i < 3; i++ {
		v := &boardChatView{Title: fmt.Sprint("V", i)}
		for j := 0; j < 5; j++ {
			v.issues = append(v.issues, boardIssue{Code: "x", Detail: fmt.Sprint(j)})
		}
		bad = append(bad, v)
	}
	if text := repairText(bad, 1); strings.Count(text, "\n- x") != boardRepairIssues || !strings.Contains(text, "- …") {
		t.Errorf("issues: %q", text)
	}
}

// The chat of an agent run is followed without the window: its broken view is repaired, and a form
// at its end makes it »braucht dich«.
func TestBoardChatAgentRunRepairAndForm(t *testing.T) {
	f := newFakeBoardChats()
	r := withRepairs(f)
	f.forms.dir = t.TempDir()
	f.isRun = func(id string) bool { return id == "ses_run" }
	answerTurn(t, f, "ses_other", "msg_x", block(brokenPage))
	answerTurn(t, f, "ses_run", "msg_1", block(brokenPage))
	if sent := r.list(); len(sent) != 1 || !strings.HasPrefix(sent[0], "ses_run: ") {
		t.Fatalf("repairs: %q", sent)
	}
	answerTurn(t, f, "ses_run", "msg_2", block(formPage))
	if !f.formOpen("ses_run") || f.formOpen("ses_other") {
		t.Fatal("the run's form is not waiting")
	}
	// Kept on the device: after a restart the chat still waits.
	g := newFakeBoardChats()
	g.forms.dir = f.forms.dir
	if !g.formOpen("ses_run") {
		t.Error("lost after a restart")
	}
	// A newer answer without the form: nothing waits any more.
	answerTurn(t, f, "ses_run", "msg_3", "Erledigt.")
	if f.formOpen("ses_run") {
		t.Error("an older form still waits")
	}
}

func TestFormMessage(t *testing.T) {
	values := `{"kunde": "Steiner KG", "betrag": 250000, "zins": 3.8, "termin": "2027-03-01", "eilig": true,
		"schritte": ["Prüfen", "Melden"], "fremd": "x"}`
	shown, model, err := formMessage(json.RawMessage(formPage), "Kreditanfrage abschicken", json.RawMessage(values))
	want := "Kreditanfrage abschicken – Kunde: Steiner KG · Betrag: 250.000 € · Zins: 3,8 % · Auszahlung: 01.03.2027 · Eilig: ja · Ausgewählt: Prüfen, Melden"
	if err != nil || shown != want {
		t.Fatalf("shown: %q %v", shown, err)
	}
	head, js, _ := strings.Cut(model, "\n\n")
	var payload map[string]any
	if head != want || json.Unmarshal([]byte(js), &payload) != nil || payload["ansicht"] != "Kreditanfrage Steiner KG" ||
		payload["knopf"] != "Kreditanfrage abschicken" || payload["aktion"] != "send" {
		t.Fatalf("model: %q", model)
	}
	werte := payload["werte"].(map[string]any)
	if werte["betrag"] != float64(250000) || werte["fremd"] != nil || len(werte["schritte"].([]any)) != 2 {
		t.Errorf("werte: %v", werte)
	}
	if shown, _, _ := formMessage(json.RawMessage(formPage), "Abbrechen", json.RawMessage(values)); shown != "Abbrechen" {
		t.Errorf("cancel: %q", shown)
	}
	if _, _, err := formMessage(json.RawMessage(formPage), "Löschen", nil); err == nil {
		t.Error("unknown button passed")
	}
	for in, want := range map[float64]string{1234567.5: "1.234.567,5", -0.25: "-0,25", 1000: "1.000", 0: "0"} {
		if got := formNumber(in, -1); got != want {
			t.Errorf("%v: %q", in, got)
		}
	}
	if got := formValue(1234.5, "money"); got != "1.234,50 €" {
		t.Errorf("money: %q", got)
	}
	rows := []map[string]any{{"a": "x", "b": float64(1)}, {"a": "y", "b": float64(2)}}
	var edited any
	json.Unmarshal([]byte(`[{"a": "x", "b": 1}, {"a": "z", "b": 2}]`), &edited)
	if got := tableChanges(rows, edited); got != "1 Zeile geändert" {
		t.Errorf("table: %q", got)
	}
}

// The way back over the app's calls: inputs kept on the device and back after a restart, one send
// with the line and the values, a second refused, the chat no longer waiting; »Als Auswertung
// speichern« once.
func TestBoardChatFormAPI(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	var prompts []map[string]any
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/info":
			fmt.Fprint(w, `{"data":{}}`)
		case r.URL.Path == "/api/session/ses_1/prompt" && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			var m map[string]any
			json.Unmarshal(body, &m)
			mu.Lock()
			prompts = append(prompts, m)
			mu.Unlock()
			fmt.Fprint(w, `{"data":{}}`)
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
	installFakeAnsichten(d)

	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	both := []boardChatAnswer{answer1("msg_2", block(chatPage)), answer1("msg_1", block(formPage))}
	onlyForm := []boardChatAnswer{answer1("msg_1", block(formPage))}
	start := func(answers []boardChatAnswer) *fakeBoardChats {
		f := newFakeBoardChats()
		f.forms.dir = dir
		f.answers = answers
		srv.boardChat = f.boardChats
		return f
	}
	f := start(both)
	call := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/api/%s", srv.port, path), strings.NewReader(body))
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
	boards := func() []map[string]any {
		call("GET", "chat/ses_1/boards", "")
		f.pending.Wait()
		_, out := call("GET", "chat/ses_1/boards", "")
		var list []map[string]any
		for _, x := range out["boards"].([]any) {
			list = append(list, x.(map[string]any))
		}
		return list
	}
	list := boards()
	if len(list) != 2 || list[0]["kind"] != "form" || list[1]["kind"] != "data" {
		t.Fatalf("boards: %v", list)
	}
	// The newest answer holds data, not the form: nothing waits. With the form newest, it does.
	items := []*chatItem{{ID: "ses_1", State: "idle"}}
	srv.formsWaiting(items)
	if items[0].State != "idle" {
		t.Errorf("waits for an older form: %+v", items[0])
	}
	f = start(onlyForm)
	boards()
	srv.formsWaiting(items)
	if items[0].State != "waiting" || items[0].Ask != "Rückfrage" {
		t.Errorf("not waiting: %+v", items[0])
	}

	// Typed values are kept and come back after a restart.
	if code, out := call("POST", "chat/form", `{"id":"ses_1","what":"msg_1#0","form":{"values":{"kunde":"Steiner KG","betrag":300000},"steps":{}}}`); code != 200 {
		t.Fatalf("form: %d %v", code, out)
	}
	f = start(onlyForm)
	list = boards()
	form, _ := list[0]["form"].(map[string]any)
	if values, _ := form["values"].(map[string]any); values["betrag"] != float64(300000) {
		t.Fatalf("after a restart: %v", list[0])
	}

	// Sent once: the line for the user, the values for the model; queued.
	body := `{"id":"ses_1","what":"msg_1#0","form":{"button":{"label":"Kreditanfrage abschicken","action":"send"},"values":{"kunde":"Steiner KG","betrag":300000,"schritte":["Prüfen"]}}}`
	if code, out := call("POST", "chat/submit", body); code != 200 {
		t.Fatalf("submit: %d %v", code, out)
	}
	if code, out := call("POST", "chat/submit", body); code != 409 || out["error"] != "Schon gesendet." {
		t.Errorf("second send: %d %v", code, out)
	}
	mu.Lock()
	if len(prompts) != 1 {
		t.Fatalf("prompts: %v", prompts)
	}
	p := prompts[0]
	mu.Unlock()
	meta, _ := p["metadata"].(map[string]any)
	line := "Kreditanfrage abschicken – Kunde: Steiner KG · Betrag: 300.000 € · Ausgewählt: Prüfen"
	text, _ := p["text"].(string)
	if meta["displayText"] != line || !strings.HasPrefix(text, line+"\n\n{") || !strings.Contains(text, `"knopf":"Kreditanfrage abschicken"`) ||
		!strings.Contains(text, `"ansicht":"Kreditanfrage Steiner KG"`) || p["delivery"] != "queue" {
		t.Errorf("prompt: %v", p)
	}
	// Locked: kept inputs no longer change, the chat no longer waits – also after a restart.
	call("POST", "chat/form", `{"id":"ses_1","what":"msg_1#0","form":{"values":{"betrag":1}}}`)
	f = start(onlyForm)
	list = boards()
	form, _ = list[0]["form"].(map[string]any)
	if form["state"] != "sent" || form["button"] != "Kreditanfrage abschicken" || form["values"].(map[string]any)["betrag"] != float64(300000) {
		t.Errorf("after sending: %v", form)
	}
	// The view drawn in the chat itself (way A) learns it too: locked after the page is loaded anew.
	if r := srv.inlineView("ses_1", formPage); r.State != "ok" || r.Form == nil || r.Form.State != "sent" ||
		!strings.Contains(string(r.Form.Values), "300000") {
		t.Errorf("in the chat after sending: %+v", r)
	}
	items[0].State, items[0].Ask = "idle", ""
	srv.formsWaiting(items)
	if items[0].State != "idle" {
		t.Errorf("still waiting: %+v", items[0])
	}
	if code, _ := call("POST", "chat/submit", body); code != 409 {
		t.Errorf("send after a restart: %d", code)
	}
	if code, _ := call("POST", "chat/submit", `{"id":"ses_1","what":"msg_9#0","form":{}}`); code != 404 {
		t.Errorf("unknown view: %d", code)
	}

	// A view with data: kept as an evaluation once; a form is not.
	f = start(both)
	boards()
	if code, _ := call("POST", "chat/keep", `{"id":"ses_1","what":"msg_1#0"}`); code != 409 {
		t.Errorf("form kept: %d", code)
	}
	if code, out := call("POST", "chat/keep", `{"id":"ses_1","what":"msg_2#0"}`); code != 200 {
		t.Fatalf("keep: %d %v", code, out)
	}
	if code, _ := call("POST", "chat/keep", `{"id":"ses_1","what":"msg_2#0"}`); code != 409 {
		t.Errorf("kept twice: %d", code)
	}
	mu.Lock()
	last := prompts[len(prompts)-1]
	mu.Unlock()
	if m, _ := last["metadata"].(map[string]any); m["displayText"] != "Als KI-Applikation speichern: Fristen der nächsten Wochen" ||
		!strings.Contains(last["text"].(string), "agents local save") {
		t.Errorf("keep prompt: %v", last)
	}

	// An agent run that ended with a form while the app was not running: the chat list looks
	// through it once, then the run »braucht dich«.
	f = start(onlyForm)
	run := []*chatItem{{ID: "ses_2", State: "idle", Agent: "local:kredit", Updated: time.Now().UnixMilli()}}
	srv.formsWaiting(run)
	f.pending.Wait()
	srv.formsWaiting(run)
	if run[0].State != "waiting" || f.checks() != 1 {
		t.Errorf("unattended run: %+v (%d checks)", run[0], f.checks())
	}
	srv.formsWaiting(run)
	if f.checks() != 1 {
		t.Errorf("looked through again: %d", f.checks())
	}
}
