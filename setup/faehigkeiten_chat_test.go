package main

import (
	"bytes"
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

// ruleConfig: an opencode.json with comments, rules of somebody else and two connectors.
const ruleConfig = `{
  // Kommentar oben
  "model": "llmrouter/canto-4",
  "permissions": [
    {"action": "shell", "resource": "rm *", "effect": "deny"}, // fremd
    {"action": "skill", "resource": "fremder-skill", "effect": "deny"}
  ],
  "policies": [
    {"action": "provider.use", "resource": "anderer", "effect": "deny"}
  ],
  "mcp": {
    "servers": {
      // die Termine
      "kalender": {"type": "remote", "url": "https://kalender.intern/x", "oauth": false},
      "notizen": {"type": "local", "command": ["notizen-dienst"]}
    }
  }
}
`

func ruleApp(t *testing.T) (*appServer, func(path, body string) (map[string]any, error)) {
	t.Helper()
	e := capEnv(t)
	t.Setenv(ownConnectorsEnv, "1")
	before := connectorStates
	connectorStates = func(*env) map[string]string { return nil }
	t.Cleanup(func() { connectorStates = before })
	a := &appServer{base: e, listeners: map[chan event]bool{}}
	return a, func(path, body string) (map[string]any, error) {
		res, err := a.capAction(path, json.RawMessage(body))
		if err != nil {
			return nil, err
		}
		return res.(map[string]any), nil
	}
}

func ruleList(t *testing.T, e *env, list string) []string {
	t.Helper()
	var out []string
	rules, _ := strictConfig(t, e)[list].([]any)
	for _, r := range rules {
		m := r.(map[string]any)
		out = append(out, fmt.Sprint(m["action"], " ", m["resource"], " ", m["effect"]))
	}
	return out
}

func copies(t *testing.T, e *env) int {
	t.Helper()
	list, _ := filepath.Glob(e.configFile() + connectorBackup + "*")
	return len(list)
}

func TestLevelsBecomeRules(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	put(t, e.configFile(), ruleConfig)
	put(t, filepath.Join(e.skillsDir(), "office-files", "SKILL.md"), "---\nname: office-files\ndescription: x\n---\nText\n")
	put(t, filepath.Join(e.skillsDir(), "office-files", ".opencode4brain-version"), "0.19.1\n")
	put(t, filepath.Join(e.skillsDir(), "kredit", "SKILL.md"), "---\nname: kredit\ndescription: x\n---\nText\n")
	same := func(what string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("%s:\n got %q\nwant %q\n%s", what, got, want, read(t, e.configFile()))
		}
	}
	const shell, foreign, provider = "shell rm * deny", "skill fremder-skill deny", "provider.use anderer deny"

	// Before the app knows its state nothing is touched.
	a.skillsView()
	if read(t, e.configFile()) != ruleConfig {
		t.Fatal("the file changed before the state was known")
	}
	// The defaults hold without a click: what comes with the plugins »Immer dabei« (no rule), own
	// skills and connectors »Auf Anfrage« (deny in permissions). Rules of others keep their place.
	a.status = &deviceStatus{}
	a.skillsView()
	same("defaults", ruleList(t, e, "permissions"), shell, foreign, "kalender_* * deny", "notizen_* * deny", "skill kredit deny")
	same("defaults, policies", ruleList(t, e, "policies"), provider)
	text := read(t, e.configFile())
	for _, part := range []string{"// Kommentar oben", "// fremd", "// die Termine", `"model": "llmrouter/canto-4"`} {
		if !strings.Contains(text, part) {
			t.Errorf("%q went:\n%s", part, text)
		}
	}
	// Loading the lists again writes nothing: no new copy, the same file.
	n, info := copies(t, e), stat(t, e.configFile())
	a.skillsView()
	if _, err := a.connectorsView(); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.syncCaps(nil, nil, nil); changed || err != nil || copies(t, e) != n || !stat(t, e.configFile()).ModTime().Equal(info.ModTime()) || read(t, e.configFile()) != text {
		t.Fatalf("written without a change: %v %v", changed, err)
	}

	// »Aus«: a policy, and no rule in permissions any more.
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	same("skill off", ruleList(t, e, "permissions"), shell, foreign, "kalender_* * deny", "notizen_* * deny")
	same("skill off, policies", ruleList(t, e, "policies"), provider, "skill.use kredit deny")
	// »Immer dabei«: no rule at all.
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "always"}`); err != nil {
		t.Fatal(err)
	}
	same("skill always", ruleList(t, e, "permissions"), shell, foreign, "kalender_* * deny", "notizen_* * deny")
	same("skill always, policies", ruleList(t, e, "policies"), provider)
	// A given skill set to »Auf Anfrage«.
	if _, err := call("skills/mode", `{"id": "office-files", "mode": "ask"}`); err != nil {
		t.Fatal(err)
	}
	same("given skill ask", ruleList(t, e, "permissions"), shell, foreign, "kalender_* * deny", "notizen_* * deny", "skill office-files deny")

	// A connector: »Aus« switches it off as well; »Immer dabei« leaves nothing.
	if _, err := call("connectors/mode", `{"id": "kalender", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	same("connector off", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny")
	same("connector off, policies", ruleList(t, e, "policies"), provider, "mcp.use kalender deny")
	if server(t, e, "kalender")["disabled"] != true {
		t.Error("»Aus« did not switch the connector off")
	}
	if _, err := call("connectors/mode", `{"id": "kalender", "mode": "always"}`); err != nil {
		t.Fatal(err)
	}
	same("connector always", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny")
	same("connector always, policies", ruleList(t, e, "policies"), provider)
	if server(t, e, "kalender")["disabled"] != false {
		t.Error("»Immer dabei« left the connector off")
	}
	if _, err := call("connectors/mode", `{"id": "kalender", "mode": "ask"}`); err != nil {
		t.Fatal(err)
	}
	same("connector ask", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny")

	// Adding: an own connector starts »Auf Anfrage«; never with codemode: false.
	res, err := call("connectors/add", `{"title": "Tickets", "address": "https://tickets.intern/x", "auth": "none"}`)
	if err != nil || res["id"] != "tickets" {
		t.Fatalf("add: %v %v", res, err)
	}
	same("added", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny", "tickets_* * deny")
	if _, has := server(t, e, "tickets")["codemode"]; has {
		t.Error("a connector was written with codemode")
	}
	// Removing takes its rules along – also the policy of one that was off.
	if _, err := call("connectors/mode", `{"id": "tickets", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call("connectors/remove", `{"id": "tickets"}`); err != nil {
		t.Fatal(err)
	}
	same("removed", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny")
	same("removed, policies", ruleList(t, e, "policies"), provider)

	// A new skill starts »Auf Anfrage«; renamed, its rule follows; removed, the rule goes.
	folder := filepath.Join(t.TempDir(), "Voten")
	put(t, filepath.Join(folder, "SKILL.md"), "---\nname: voten\ndescription: x\n---\nText\n")
	if _, err := call("skills/add", `{"folder": `+string(quoted(folder))+`}`); err != nil {
		t.Fatal(err)
	}
	same("skill added", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny", "skill voten deny")
	if _, err := call("skills/save", `{"id": "voten", "name": "votum", "description": "x"}`); err != nil {
		t.Fatal(err)
	}
	same("skill renamed", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny", "skill votum deny")
	if _, err := call("skills/remove", `{"id": "votum"}`); err != nil {
		t.Fatal(err)
	}
	same("skill removed", ruleList(t, e, "permissions"), shell, foreign, "notizen_* * deny", "skill office-files deny", "kalender_* * deny")
	if text := read(t, e.configFile()); !strings.Contains(text, "// Kommentar oben") || !strings.Contains(text, "// fremd") || !strings.Contains(text, "// die Termine") {
		t.Errorf("a comment went:\n%s", text)
	}

	// What the manifest suggests is a default: a suggested »Aus« switches a connector without a
	// level of the user off without a click; a level the user chose stays (an old »fixed« alike).
	a.status = &deviceStatus{manifest: &manifest{}}
	if err := json.Unmarshal([]byte(`{"faehigkeiten": {"own_connectors": true, "connectors": {"notizen": {"mode": "off", "fixed": true}},
		"skills": {"kredit": {"mode": "ask", "fixed": true}}}}`), a.status.manifest); err != nil {
		t.Fatal(err)
	}
	a.skillsView()
	same("default", ruleList(t, e, "permissions"), shell, foreign, "skill office-files deny", "kalender_* * deny")
	same("default, policies", ruleList(t, e, "policies"), provider, "mcp.use notizen deny")
	if server(t, e, "notizen")["disabled"] != true {
		t.Error("a connector suggested »Aus« stayed on")
	}
	// The user changes both anyway.
	if _, err := call("connectors/mode", `{"id": "notizen", "mode": "ask"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	a.skillsView()
	same("overridden", ruleList(t, e, "permissions"), shell, foreign, "skill office-files deny", "kalender_* * deny", "notizen_* * deny")
	same("overridden, policies", ruleList(t, e, "policies"), provider, "skill.use kredit deny")
	if server(t, e, "notizen")["disabled"] != false {
		t.Error("the user's »Auf Anfrage« left the connector off")
	}
}

func stat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestRulesOfAFileWithoutAny(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	a.status = &deviceStatus{}
	// No file: none is made.
	put(t, filepath.Join(e.skillsDir(), "kredit", "SKILL.md"), "---\nname: kredit\ndescription: x\n---\nText\n")
	a.skillsView()
	if exists(e.configFile()) {
		t.Fatal("a file was made")
	}
	// The lists are made when needed, and go again with our last rule.
	put(t, e.configFile(), "{\n  \"model\": \"x\"\n}\n")
	a.skillsView()
	if got := ruleList(t, e, "permissions"); len(got) != 1 || got[0] != "skill kredit deny" {
		t.Fatalf("permissions: %q", got)
	}
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	conf := strictConfig(t, e)
	if _, has := conf["permissions"]; has || len(ruleList(t, e, "policies")) != 1 {
		t.Fatalf("after off: %v", conf)
	}
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "always"}`); err != nil {
		t.Fatal(err)
	}
	if got := read(t, e.configFile()); got != "{\n  \"model\": \"x\"\n}\n" {
		t.Fatalf("the file is not as it was:\n%s", got)
	}
	// A list that is no list is left alone.
	put(t, e.configFile(), "{\n  \"permissions\": {\"skill\": \"ask\"}\n}\n")
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "ask"}`); err == nil {
		t.Error("a list of another shape was changed")
	}
}

func TestConnectorNamesDoNotMeet(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	put(t, e.configFile(), `{"mcp": {"servers": {"kalender_alt": {"type": "local", "command": ["x"]}, "post": {"type": "local", "command": ["y"]}}}}`)
	// »kalender_*« would meet »kalender_alt«.
	_, err := call("connectors/add", `{"title": "Kalender", "address": "https://kalender.intern/x", "auth": "none"}`)
	wantErr(t, err, connectorAlike)
	if _, err := call("connectors/add", `{"title": "Post", "address": "https://post.intern/x", "auth": "none"}`); err != nil {
		t.Fatalf("a name taken gets a number: %v", err)
	}
	if server(t, e, "post-2") == nil {
		t.Error("post-2 is missing")
	}
}

// ---- the choice of a chat --------------------------------------------------------------------

// fakeCapService stands in for the service: sessions with rules, connectors, a sign-in.
type fakeCapService struct {
	*httptest.Server
	mu       sync.Mutex
	sessions map[string]*sessionRules
	patches  []string // session ids, in the order they were written
	mcp      string   // the answer of GET /api/mcp
	attempt  string   // the state of the sign-in
	creds    []string // ids of the access data kept
	calls    []string
	asked    int    // how often the state of the attempt was asked
	broken   string // a session that cannot be written
	credURL  string // the address the access data are kept for (else the one of »kalender«)
}

const fakeToken = "tok-GEHEIM-4711"

func newFakeCapService(t *testing.T) *fakeCapService {
	f := &fakeCapService{sessions: map[string]*sessionRules{}, mcp: `[]`, attempt: "pending"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "opencode" || pass != fakePassword {
			w.WriteHeader(401)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		data := func(v any) {
			raw, _ := json.Marshal(v)
			fmt.Fprintf(w, `{"data":%s}`, raw)
		}
		path := r.URL.Path
		f.calls = append(f.calls, r.Method+" "+path)
		switch {
		case path == "/api/info":
			data(map[string]any{})
		case path == "/api/session" && r.Method == "GET":
			list := []*sessionRules{}
			for _, s := range f.sessions { // the filter is not trusted: everything comes back
				list = append(list, s)
			}
			data(list)
		case strings.HasPrefix(path, "/api/session/"):
			s := f.sessions[strings.TrimPrefix(path, "/api/session/")]
			if s == nil || (r.Method == "PATCH" && s.ID == f.broken) {
				w.WriteHeader(404)
				return
			}
			if r.Method == "PATCH" {
				var body struct {
					Permissions *[]json.RawMessage `json:"permissions"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Permissions == nil {
					w.WriteHeader(400)
					return
				}
				s.Permissions = *body.Permissions
				f.patches = append(f.patches, s.ID)
				w.WriteHeader(204)
				return
			}
			data(s)
		case path == "/api/mcp":
			fmt.Fprintf(w, `{"data":%s}`, f.mcp)
		case path == "/api/integration/mcp_k1/connect/oauth" && r.Method == "POST":
			data(map[string]any{"attemptID": "con_1", "url": "https://anmeldung.intern/authorize?state=abc", "mode": "auto"})
		case path == "/api/integration/mcp_k1/connect/oauth/con_1" && r.Method == "GET":
			f.asked++
			data(map[string]any{"status": f.attempt})
		case path == "/api/integration/mcp_k1/connect/oauth/con_1" && r.Method == "DELETE":
			w.WriteHeader(204)
		case path == "/api/credential" && r.Method == "GET":
			list := []map[string]any{{"id": "cred_fremd", "integrationID": "mcp_anderer", "value": map[string]string{"access": fakeToken + "-fremd"}}}
			at := "https://kalender.intern/x"
			if f.credURL != "" {
				at = f.credURL
			}
			for _, id := range f.creds {
				list = append(list, map[string]any{"id": id, "integrationID": "mcp_k1",
					"value": map[string]string{"access": fakeToken, "refresh": fakeToken + "-r"}, "metadata": map[string]string{"serverUrl": at}})
			}
			data(list)
		case strings.HasPrefix(path, "/api/credential/") && r.Method == "DELETE":
			id := strings.TrimPrefix(path, "/api/credential/")
			kept := f.creds[:0]
			for _, c := range f.creds {
				if c != id {
					kept = append(kept, c)
				}
			}
			f.creds = kept
			w.WriteHeader(204)
		case strings.HasPrefix(path, "/api/experimental/mcp/") && r.Method == "POST":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	put(t, filepath.Join(state, "opencode", "service.json"), fmt.Sprintf(`{"url":%q,"password":%q}`, f.URL, fakePassword))
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	return f
}

func (f *fakeCapService) session(id, parent string, rules ...string) {
	s := &sessionRules{ID: id, ParentID: parent}
	for _, r := range rules {
		s.Permissions = append(s.Permissions, json.RawMessage(r))
	}
	f.mu.Lock()
	f.sessions[id] = s
	f.mu.Unlock()
}

func (f *fakeCapService) rules(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, raw := range f.sessions[id].Permissions {
		var r capRule
		json.Unmarshal(raw, &r)
		out = append(out, r.Action+" "+r.Resource+" "+r.Effect)
	}
	return strings.Join(out, "|")
}

func (f *fakeCapService) written() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := strings.Join(f.patches, ",")
	f.patches = nil
	return out
}

func chatItems(t *testing.T, res map[string]any) map[string]chatCap {
	t.Helper()
	out := map[string]chatCap{}
	for _, item := range res["items"].([]chatCap) {
		out[item.Name] = item
	}
	return out
}

func TestSkillsOfAChat(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	f := newFakeCapService(t)
	put(t, e.configFile(), "{\n}\n")
	for _, id := range []string{"office-files", "llm-wiki"} {
		put(t, filepath.Join(e.skillsDir(), id, "SKILL.md"), "---\nname: "+id+"\ndescription: English text\n---\nText\n")
		put(t, filepath.Join(e.skillsDir(), id, ".opencode4brain-version"), "0.19.1\n")
	}
	for _, id := range []string{"kredit", "aus", "fest"} {
		put(t, filepath.Join(e.skillsDir(), id, "SKILL.md"), "---\nname: "+id+"\ndescription: Eigene "+id+"\n---\nText\n")
	}
	levels := e.loadLevels()
	levels.Skills["aus"] = "off"
	if err := e.saveLevels(levels); err != nil {
		t.Fatal(err)
	}
	a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: &capabilityPolicy{Skills: map[string]capabilityRule{"fest": {Mode: "always"}}}}}
	const foreign = `{"action":"question","resource":"*","effect":"deny"}`
	f.session("s1", "", foreign)
	f.session("kind", "s1")
	f.session("enkel", "kind", `{"action":"skill","resource":"kredit","effect":"deny"}`)
	f.session("anderer", "")
	f.session("fremdes-kind", "anderer")

	// What the chat uses: everything that is not »Aus«, with the names of the window.
	res, err := call("skills/chat", `{"session": "s1"}`)
	if err != nil {
		t.Fatal(err)
	}
	items := chatItems(t, res)
	if len(items) != 4 || items["aus"].Name != "" {
		t.Fatalf("items: %+v", items)
	}
	if o := items["office-files"]; o.Title != "Office-Dateien" || o.Description != "Word, Excel, PowerPoint, PDF lesen und ändern" || !o.On || !o.Preset {
		t.Errorf("a given skill: %+v", o)
	}
	if k := items["kredit"]; k.Title != "kredit" || k.Description != "Eigene kredit" || k.On || k.Preset {
		t.Errorf("an own skill: %+v", k)
	}
	if !items["fest"].Preset || !items["fest"].On || res["changed"] != false || f.written() != "" {
		t.Errorf("at the start: %+v changed=%v", items["fest"], res["changed"])
	}

	// Switching an »Auf Anfrage« skill on: allow in the session and in those of its subagents;
	// rules of others stay, other chats are not touched.
	res, err = call("skills/chat", `{"session": "s1", "name": "kredit", "on": true}`)
	if err != nil || !chatItems(t, res)["kredit"].On || res["changed"] != true {
		t.Fatalf("on: %v %v", res, err)
	}
	if got := f.rules("s1"); got != "question * deny|skill kredit allow" {
		t.Errorf("s1: %s", got)
	}
	if f.rules("kind") != "skill kredit allow" || f.rules("enkel") != "skill kredit allow" || f.rules("anderer") != "" || f.rules("fremdes-kind") != "" {
		t.Errorf("subagents: %q %q, others: %q %q", f.rules("kind"), f.rules("enkel"), f.rules("anderer"), f.rules("fremdes-kind"))
	}
	if got := f.written(); got != "s1,kind,enkel" {
		t.Errorf("written: %s", got)
	}
	// The same again: nothing is sent (the beginning of the conversation is not to be touched).
	if _, err = call("skills/chat", `{"session": "s1", "name": "kredit", "on": true}`); err != nil || f.written() != "" {
		t.Errorf("the same again was written: %v", err)
	}
	// Switching an »Immer dabei« skill off: deny.
	res, err = call("skills/chat", `{"session": "s1", "name": "office-files", "on": false}`)
	if err != nil || chatItems(t, res)["office-files"].On {
		t.Fatalf("off: %v %v", res, err)
	}
	if got := f.rules("s1"); got != "question * deny|skill kredit allow|skill office-files deny" {
		t.Errorf("s1: %s", got)
	}
	// Back to what the level says: the rule goes, the opposite is not written.
	res, err = call("skills/chat", `{"session": "s1", "name": "kredit", "on": false}`)
	if err != nil || chatItems(t, res)["kredit"].On || res["changed"] != true {
		t.Fatalf("back: %v %v", res, err)
	}
	if got := f.rules("s1"); got != "question * deny|skill office-files deny" {
		t.Errorf("s1: %s", got)
	}
	if f.rules("kind") != "skill office-files deny" || f.rules("enkel") != "skill office-files deny" {
		t.Errorf("subagents: %q %q", f.rules("kind"), f.rules("enkel"))
	}
	// »Immer dabei« from the manifest is switched off and on again like any other.
	res, err = call("skills/chat", `{"session": "s1", "name": "fest", "on": false}`)
	if err != nil || chatItems(t, res)["fest"].On || f.rules("s1") != "question * deny|skill office-files deny|skill fest deny" {
		t.Fatalf("manifest »Immer dabei« off: %v %v %q", res, err, f.rules("s1"))
	}
	res, err = call("skills/chat", `{"session": "s1", "name": "fest", "on": true}`)
	if err != nil || !chatItems(t, res)["fest"].On || f.rules("s1") != "question * deny|skill office-files deny" {
		t.Fatalf("manifest »Immer dabei« on again: %v %v %q", res, err, f.rules("s1"))
	}
	// One that is »Aus« is not there: it cannot be switched on.
	f.written()
	_, err = call("skills/chat", `{"session": "s1", "name": "aus", "on": true}`)
	wantErr(t, err, skillGone)
	if f.written() != "" {
		t.Error("a refused switch was written")
	}
	// »Zurücksetzen«: all of ours go, here and in the subagents.
	call("skills/chat", `{"session": "s1", "name": "kredit", "on": true}`)
	res, err = call("skills/chat", `{"session": "s1", "reset": true}`)
	if err != nil || res["changed"] != false || !chatItems(t, res)["office-files"].On || chatItems(t, res)["kredit"].On {
		t.Fatalf("reset: %v %v", res, err)
	}
	if f.rules("s1") != "question * deny" || f.rules("kind") != "" || f.rules("enkel") != "" {
		t.Errorf("after reset: %q %q %q", f.rules("s1"), f.rules("kind"), f.rules("enkel"))
	}
	// Subagents of every depth follow; one that fails leaves the chat switched and is told.
	chain := []string{"s1", "kind", "enkel", "u3", "u4", "u5", "u6"}
	for i := 3; i < len(chain); i++ {
		f.session(chain[i], chain[i-1])
	}
	f.mu.Lock()
	f.broken = "u4"
	f.mu.Unlock()
	f.written()
	res, err = call("skills/chat", `{"session": "s1", "name": "kredit", "on": true}`)
	if err != nil || res["warning"] != childFailed || !chatItems(t, res)["kredit"].On {
		t.Fatalf("a subagent that fails: %v %v", res, err)
	}
	if got := f.written(); got != "s1,kind,enkel,u3,u5,u6" || f.rules("u6") != "skill kredit allow" || f.rules("u4") != "" {
		t.Errorf("written: %s", got)
	}
	f.mu.Lock()
	f.broken = ""
	f.mu.Unlock()
	if res, err = call("skills/chat", `{"session": "s1", "reset": true}`); err != nil || res["warning"] != nil || f.rules("u6") != "" {
		t.Fatalf("reset down the line: %v %v", res, err)
	}
	// A chat that is not there, a name that is none.
	if _, err = call("skills/chat", `{"session": "fehlt"}`); err == nil {
		t.Error("a missing chat")
	}
	if _, err = call("skills/chat", `{"session": "../s1"}`); err == nil {
		t.Error("a path as a chat")
	}
}

func TestConnectorsOfAChat(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	f := newFakeCapService(t)
	put(t, e.configFile(), `{"mcp": {"servers": {
		"kalender": {"type": "remote", "url": "https://kalender.intern/x"},
		"notizen": {"type": "local", "command": ["x"]},
		"kern": {"type": "remote", "url": "https://kern.intern/x", "oauth": false},
		"aus": {"type": "local", "command": ["y"], "disabled": true}}}}`)
	levels := e.loadLevels()
	levels.Connectors["notizen"] = "always"
	levels.Info["kalender"] = connectorInfo{Title: "Kalender der Bank"}
	if err := e.saveLevels(levels); err != nil {
		t.Fatal(err)
	}
	a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: &capabilityPolicy{OwnConnectors: true,
		Connectors: map[string]capabilityRule{"kern": {Mode: "always"}}}}}
	connectorStates = func(*env) map[string]string {
		return map[string]string{"kalender": "needs_auth", "notizen": "failed", "kern": "connected"}
	}
	f.session("s1", "", `{"action":"notizen_suche","resource":"*","effect":"deny"}`)
	f.session("kind", "s1")

	res, err := call("connectors/chat", `{"session": "s1"}`)
	if err != nil {
		t.Fatal(err)
	}
	items := chatItems(t, res)
	if len(items) != 3 || items["kalender"].Title != "Kalender der Bank" || items["kalender"].On || items["kalender"].State != "login" ||
		!items["notizen"].On || items["notizen"].State != "err" || !items["kern"].Preset || !items["kern"].On || items["kern"].State != "ok" {
		t.Fatalf("items: %+v", items)
	}
	// On: allow for the whole connector; a rule about one of its tools is not ours.
	if _, err = call("connectors/chat", `{"session": "s1", "name": "kalender", "on": true}`); err != nil {
		t.Fatal(err)
	}
	if _, err = call("connectors/chat", `{"session": "s1", "name": "notizen", "on": false}`); err != nil {
		t.Fatal(err)
	}
	if got := f.rules("s1"); got != "notizen_suche * deny|kalender_* * allow|notizen_* * deny" {
		t.Errorf("s1: %s", got)
	}
	if got := f.rules("kind"); got != "kalender_* * allow|notizen_* * deny" {
		t.Errorf("kind: %s", got)
	}
	// »Immer dabei« from the manifest: off for this chat too; »Aus« cannot be switched on.
	if _, err = call("connectors/chat", `{"session": "s1", "name": "kern", "on": false}`); err != nil {
		t.Fatal(err)
	}
	if got := f.rules("s1"); got != "notizen_suche * deny|kalender_* * allow|notizen_* * deny|kern_* * deny" {
		t.Errorf("s1: %s", got)
	}
	_, err = call("connectors/chat", `{"session": "s1", "name": "aus", "on": true}`)
	wantErr(t, err, connectorGone)
	// The skills of the chat are another matter: their reset leaves these rules.
	if _, err = call("skills/chat", `{"session": "s1", "reset": true}`); err != nil {
		t.Fatal(err)
	}
	res, err = call("connectors/chat", `{"session": "s1", "reset": true}`)
	if err != nil || res["changed"] != false || f.rules("s1") != "notizen_suche * deny" || f.rules("kind") != "" {
		t.Fatalf("reset: %v %v %q %q", res, err, f.rules("s1"), f.rules("kind"))
	}
}

// ---- signing in ------------------------------------------------------------------------------

func TestConnectorSignInAndOut(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	var log bytes.Buffer
	e.log, e.out = &log, &log
	f := newFakeCapService(t)
	f.mcp = `[{"name":"kalender","status":{"status":"needs_auth","error":"Unauthorized"},"integrationID":"mcp_k1"},{"name":"notizen","status":{"status":"pending"}}]`
	put(t, e.configFile(), `{"mcp": {"servers": {"kalender": {"type": "remote", "url": "https://kalender.intern/x"}, "notizen": {"type": "local", "command": ["x"]}}}}`)
	connectorStates = func(e *env) map[string]string {
		list, _ := e.mcpList()
		states := map[string]string{}
		for _, s := range list {
			states[s.Name] = s.Status.Status
		}
		return states
	}
	var opened []string
	beforeOpen, beforePoll := openBrowser, loginPoll
	openBrowser = func(_ *env, address string) error { opened = append(opened, address); return nil }
	loginPoll = 5 * time.Millisecond
	t.Cleanup(func() { openBrowser, loginPoll = beforeOpen, beforePoll })
	events := make(chan event, 64)
	a.listeners[events] = true
	told := func() bool {
		select {
		case ev := <-events:
			return ev.Kind == "faehigkeiten"
		case <-time.After(3 * time.Second):
			return false
		}
	}
	state := func(id string) string {
		t.Helper()
		view, err := a.connectorsView()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range view["connectors"].([]connectorView) {
			if c.ID == id {
				return c.State
			}
		}
		return "?"
	}
	answers := ""
	say := func(res map[string]any, err error) error {
		raw, _ := json.Marshal(res)
		answers += string(raw)
		if err != nil {
			answers += err.Error()
		}
		return err
	}

	if state("kalender") != "login" || state("notizen") != "wait" {
		t.Fatalf("states: %s %s", state("kalender"), state("notizen"))
	}
	// »Anmelden«: the browser opens with the address of the service; the window hears of it.
	if err := say(call("connectors/login", `{"id": "kalender"}`)); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != "https://anmeldung.intern/authorize?state=abc" || !told() {
		t.Fatalf("opened: %q", opened)
	}
	if state("kalender") != "wait" {
		t.Errorf("while signing in: %s", state("kalender"))
	}
	// A second click while it runs starts nothing.
	if err := say(call("connectors/login", `{"id": "kalender"}`)); err != nil || len(opened) != 1 {
		t.Errorf("second click: %v %q", err, opened)
	}
	// The browser is done: the state is asked until then, then the window loads anew.
	f.mu.Lock()
	f.attempt, f.creds = "complete", []string{"cred_1", "cred_2"}
	f.mcp = `[{"name":"kalender","status":{"status":"connected"},"integrationID":"mcp_k1"}]`
	f.mu.Unlock()
	if !told() || a.loginRunning("kalender") || state("kalender") != "ok" {
		t.Fatalf("after the sign-in: running=%v state=%s", a.loginRunning("kalender"), state("kalender"))
	}
	f.mu.Lock()
	asked := f.asked
	f.mu.Unlock()
	if asked == 0 {
		t.Error("the state of the sign-in was never asked")
	}
	// »Abmelden«: the access data of this connector go, those of another stay.
	if err := say(call("connectors/logout", `{"id": "kalender"}`)); err != nil || !told() {
		t.Fatalf("logout: %v", err)
	}
	f.mu.Lock()
	left, calls := len(f.creds), strings.Join(f.calls, "\n")
	f.mu.Unlock()
	if left != 0 || strings.Contains(calls, "cred_fremd") || !strings.Contains(calls, "DELETE /api/credential/cred_1") || !strings.Contains(calls, "DELETE /api/credential/cred_2") {
		t.Errorf("credentials left: %d\n%s", left, calls)
	}
	// »Erneut verbinden«.
	if err := say(call("connectors/reconnect", `{"id": "kalender"}`)); err != nil || !told() {
		t.Fatalf("reconnect: %v", err)
	}
	f.mu.Lock()
	calls = strings.Join(f.calls, "\n")
	f.mu.Unlock()
	if !strings.Contains(calls, "POST /api/experimental/mcp/kalender/disconnect\nPOST /api/experimental/mcp/kalender/connect") {
		t.Errorf("reconnect:\n%s", calls)
	}
	// No sign-in for one the service has none for, none for one that is not there.
	wantErr(t, say(call("connectors/login", `{"id": "notizen"}`)), loginFailed)
	wantErr(t, say(call("connectors/login", `{"id": "fehlt"}`)), connectorGone)
	wantErr(t, say(call("connectors/reconnect", `{"id": "fehlt"}`)), connectorGone)

	// Nothing of the access data reached the window or a log.
	view, _ := a.connectorsView()
	raw, _ := json.Marshal(view)
	for _, text := range []string{answers, string(raw), log.String()} {
		if strings.Contains(text, "GEHEIM") || strings.Contains(text, "tok-") || strings.Contains(text, "state=abc") {
			t.Errorf("access data shows: %s", text)
		}
	}
}

func TestSignInThatIsNotFinished(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	e.log, e.out = io.Discard, io.Discard
	f := newFakeCapService(t)
	f.mcp = `[{"name":"kalender","status":{"status":"needs_auth"},"integrationID":"mcp_k1"}]`
	put(t, e.configFile(), `{"mcp": {"servers": {"kalender": {"type": "remote", "url": "https://kalender.intern/x"}}}}`)
	beforeOpen, beforePoll, beforeLimit := openBrowser, loginPoll, loginLimit
	openBrowser = func(*env, string) error { return nil }
	loginPoll, loginLimit = 5*time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { openBrowser, loginPoll, loginLimit = beforeOpen, beforePoll, beforeLimit })
	if _, err := call("connectors/login", `{"id": "kalender"}`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 400 && a.loginRunning("kalender"); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	calls := strings.Join(f.calls, "\n")
	f.mu.Unlock()
	if a.loginRunning("kalender") || !strings.Contains(calls, "DELETE /api/integration/mcp_k1/connect/oauth/con_1") {
		t.Errorf("the attempt was not given up:\n%s", calls)
	}
	// A browser that does not open: the attempt is given up at once.
	openBrowser = func(*env, string) error { return fmt.Errorf("kein Browser") }
	_, err := call("connectors/login", `{"id": "kalender"}`)
	wantErr(t, err, loginFailed)
	if a.loginRunning("kalender") {
		t.Error("a sign-in runs without a browser")
	}
}

func TestMcpStatusEvent(t *testing.T) {
	if !isMcpStatusEvent([]byte(` {"type":"mcp.status.changed","data":{"server":"kalender"}}`)) {
		t.Error("the event is not seen")
	}
	for _, other := range []string{`{"type":"message.part","data":{"text":"mcp.status.changed"}}`, `mcp.status.changed`, ``} {
		if isMcpStatusEvent([]byte(other)) {
			t.Errorf("%q is taken for the event", other)
		}
	}
}

// ---- agents ----------------------------------------------------------------------------------

// A skill that is »Auf Anfrage« carries a deny in opencode.json. An agent that is to use every
// skill carries an allow in the rules of its session, and a rule of the session beats one of the
// file – so the run keeps its skills. Its rules go to the session as they are.
func TestAgentRulesKeepTheirSkills(t *testing.T) {
	const all = `{"action":"skill","resource":"*","effect":"allow"}`
	def := specialAgent{Permissions: []json.RawMessage{json.RawMessage(all), json.RawMessage(`{"action":"read","resource":"{{ordner}}/*","effect":"allow"}`)}}
	rules := runRules(def, map[string]string{"ordner": "/akten"}, nil)
	if len(rules) != 3 || string(rules[0]) != all || !strings.Contains(string(rules[1]), `"/akten/*"`) {
		t.Fatalf("rules: %s", rules)
	}
	// Nothing in the session denies a skill, and its allow is none of the rules a chat's choice
	// would take for its own (so »Zurücksetzen« in such a chat leaves it).
	names := map[string]bool{"kredit": true}
	for _, raw := range rules {
		r, ok := parseRule(raw)
		if !ok {
			t.Fatalf("not a rule: %s", raw)
		}
		if r.Action == "skill" && r.Effect == "deny" {
			t.Errorf("the session denies a skill: %s", raw)
		}
		if ruleName("skills", r, names) != "" {
			t.Errorf("taken for a rule of the chat's choice: %s", raw)
		}
	}
	if kept, changed := editRules(rules, "skills", names, nil); changed || len(kept) != 3 {
		t.Errorf("a reset touched the agent's rules: %s", kept)
	}
	// What the file gets for »Auf Anfrage« is a deny for that one skill – the rule the allow beats.
	if r := skillRule("kredit", "deny"); r.text() != `{"action": "skill", "resource": "kredit", "effect": "deny"}` {
		t.Errorf("rule of the file: %s", r.text())
	}
	if r := connectorRule("kalender", "deny"); r.Action != "kalender_*" || r.Resource != "*" {
		t.Errorf("rule of a connector: %+v", r)
	}
}

// What the manifest says stands in the levels file for the plugin of terminal and desktop, which
// cannot read the manifest; the file is written only when that differs.
func TestManifestLevelsForThePlugin(t *testing.T) {
	a, _ := ruleApp(t)
	e := a.base
	levels := e.loadLevels()
	levels.Skills["kredit"] = "always"
	if err := e.saveLevels(levels); err != nil {
		t.Fatal(err)
	}
	file := func() map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(read(t, e.capPath())), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	a.status = &deviceStatus{}
	a.skillsView()
	if m := file(); m["fixed"] != nil || m["defaults"] != nil {
		t.Fatalf("without a manifest: %v", m)
	}
	// A »fixed« part an older version wrote goes; an old »fixed« in the manifest is a default.
	put(t, e.capPath(), `{"skills": {"kredit": "always"}, "fixed": {"skills": {"office-files": "always"}}}`)
	a.status = &deviceStatus{manifest: &manifest{}}
	if err := json.Unmarshal([]byte(`{"faehigkeiten": {"skills": {"office-files": {"mode": "always", "fixed": true}, "llm-wiki": {"mode": "ask"},
		"leer": {}, "kaputt": {"mode": "x", "fixed": true}}, "connectors": {"kern": {"mode": "off", "fixed": true}, "kalender": {"mode": "always"}}}}`), a.status.manifest); err != nil {
		t.Fatal(err)
	}
	a.skillsView()
	m := file()
	raw, _ := json.Marshal(map[string]any{"fixed": m["fixed"], "defaults": m["defaults"]})
	want := `{"defaults":{"connectors":{"kalender":"always","kern":"off"},"skills":{"llm-wiki":"ask","office-files":"always"}},"fixed":null}`
	if string(raw) != want || m["skills"].(map[string]any)["kredit"] != "always" {
		t.Fatalf("levels file:\n got %s\nwant %s", raw, want)
	}
	// The same again: not written.
	info := stat(t, e.capPath())
	os.Chtimes(e.capPath(), info.ModTime().Add(-time.Hour), info.ModTime().Add(-time.Hour))
	info = stat(t, e.capPath())
	a.skillsView()
	a.connectorsView()
	if !stat(t, e.capPath()).ModTime().Equal(info.ModTime()) {
		t.Error("the levels file was written without a change")
	}
	// The manifest lets go: the notes go, the user's levels stay.
	a.status = &deviceStatus{manifest: &manifest{}}
	a.skillsView()
	if m := file(); m["fixed"] != nil || m["defaults"] != nil || m["skills"].(map[string]any)["kredit"] != "always" {
		t.Fatalf("after: %v", m)
	}
}

// Without a manifest (just started, router not reached) the levels follow the defaults noted last
// time: a skill the manifest turns off stays off, and the noted defaults are kept (win-test, Beta 199).
func TestNoManifestKeepsNotedDefaults(t *testing.T) {
	a, _ := ruleApp(t)
	e := a.base
	put(t, e.configFile(), ruleConfig)
	put(t, filepath.Join(e.skillsDir(), "tambas", "SKILL.md"), "---\nname: tambas\ndescription: x\n---\nText\n")
	put(t, filepath.Join(e.skillsDir(), "tambas", ".opencode4brain-version"), "1.0.1\n")
	p := &capabilityPolicy{Skills: map[string]capabilityRule{"tambas": {Mode: "off"}}}
	a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: p}}
	a.reconcileCaps(false)
	if s := skillByID(a.base.skillsView(a.capPolicy()), "tambas"); s == nil || s.Mode != "off" {
		t.Fatalf("with manifest: %+v", s)
	}
	a.status = &deviceStatus{}
	a.reconcileCaps(false)
	if s := skillByID(a.base.skillsView(a.capPolicy()), "tambas"); s == nil || s.Mode != "off" {
		t.Fatalf("without manifest: %+v", s)
	}
	if got := e.notedPolicy().skill("tambas").Mode; got != "off" {
		t.Errorf("noted default %q", got)
	}
}
