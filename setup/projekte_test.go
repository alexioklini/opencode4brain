package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// projectWorld: the app with a service that keeps its sessions, and a PII service.
type projectWorld struct {
	t        *testing.T
	d        *device
	app      *appServer
	mu       sync.Mutex
	sessions map[string]map[string]any
	calls    []string
	models   string
	mode     map[string]string
	messages map[string]string
	piiDown  bool
	pageSize int
	active   string // a chat that works
	stuck    string // a chat the service does not delete
	made     int
}

func newProjectWorld(t *testing.T) *projectWorld {
	w := &projectWorld{t: t, d: newDevice(t), sessions: map[string]map[string]any{}, mode: map[string]string{}, messages: map[string]string{},
		models: `[{"id":"canto-4","providerID":"r","name":"Canto","enabled":true},{"id":"epos-5.3","providerID":"r","name":"Epos 5.3","variants":[{"id":"low"},{"id":"high"}]}]`}
	wait := modelWait
	modelWait = time.Millisecond
	t.Cleanup(func() { modelWait = wait })
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		p := r.URL.Path
		w.calls = append(w.calls, r.Method+" "+p)
		data := func(v any) { raw, _ := json.Marshal(v); fmt.Fprintf(rw, `{"data":%s}`, raw) }
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		id := strings.Split(strings.TrimPrefix(p, "/api/session/"), "/")[0]
		s := w.sessions[id]
		switch {
		case p == "/api/info":
			data(map[string]any{})
		case p == "/api/session/active":
			data(map[string]any{w.active: map[string]any{}})
		case p == "/api/model":
			fmt.Fprintf(rw, `{"data":%s}`, w.models)
		case p == "/api/model/default":
			fmt.Fprint(rw, `{"data":{"id":"canto-4","providerID":"r"}}`)
		case p == "/api/session" && r.Method == "GET":
			// as opencode: by page, the cursor holds the whole question
			q := r.URL.Query()
			at := 0
			if c := q.Get("cursor"); c != "" {
				var old string
				fmt.Sscanf(c, "%d|%s", &at, &old)
				q, _ = url.ParseQuery(old)
			}
			list := []any{}
			for i := 1; i <= w.made+9; i++ {
				x := w.sessions[fmt.Sprintf("ses_%d", i)]
				if x == nil || (q.Get("archived") != "" && fmt.Sprint(x["archived"] == true) != q.Get("archived")) {
					continue
				}
				if parent, _ := x["parentID"].(string); parent == q.Get("parentID") || parent == "" && q.Get("parentID") == "null" {
					list = append(list, x)
				}
			}
			if kind := w.sessions["ses_kind"]; kind != nil && kind["parentID"] == q.Get("parentID") {
				list = append(list, kind)
			}
			size := w.pageSize
			if size == 0 {
				size = 400
			}
			end := min(at+size, len(list))
			raw, _ := json.Marshal(list[at:end])
			fmt.Fprintf(rw, `{"data":%s,"cursor":{"next":%q}}`, raw, fmt.Sprintf("%d|%s", end, q.Encode()))
		case p == "/api/session" && r.Method == "POST":
			w.made++
			body["id"] = fmt.Sprintf("ses_%d", w.made)
			body["time"] = map[string]any{"created": w.made}
			w.sessions[body["id"].(string)] = body
			data(body)
		case strings.HasPrefix(p, "/v1/sessions/"):
			chat := strings.Split(p, "/")[3]
			if w.piiDown {
				rw.WriteHeader(503)
				return
			}
			if r.Method == "PUT" {
				w.mode[chat], _ = body["mode"].(string)
			}
			m, chosen := w.mode[chat]
			if !chosen {
				m = "ask"
			}
			fmt.Fprintf(rw, `{"mode":%q,"chosen":%v}`, m, chosen)
		case s == nil:
			rw.WriteHeader(404)
		case strings.HasSuffix(p, "/message"):
			fmt.Fprintf(rw, `{"data":%s}`, map[bool]string{true: "[]", false: w.messages[id]}[w.messages[id] == ""])
		case strings.HasSuffix(p, "/move"):
			s["location"] = map[string]any{"directory": body["directory"]}
			rw.WriteHeader(204)
		case strings.HasSuffix(p, "/model"):
			s["model"] = body["model"]
			rw.WriteHeader(204)
		case r.Method == "PATCH":
			for k, v := range body {
				s[k] = v
			}
			if v, ok := body["archived"].(bool); ok {
				s["time"] = map[string]any{"created": 1, "archived": map[bool]int{true: 1, false: 0}[v]}
			}
			rw.WriteHeader(204)
		case r.Method == "DELETE" && id == w.stuck:
			rw.WriteHeader(500)
		case r.Method == "DELETE":
			delete(w.sessions, id)
			rw.WriteHeader(204)
		default:
			data(s)
		}
	}))
	t.Cleanup(srv.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	put(t, filepath.Join(state, "opencode", "service.json"), fmt.Sprintf(`{"url":%q,"password":"x"}`, srv.URL))
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	e := w.d.env()
	put(t, e.configFile(), fmt.Sprintf(`{"plugins":[{"package":"opencode4brain","options":{"vaultURL":%q,"userKey":"k","folders":{"work":".opencode/work","output":"Ergebnisse"}}}],"provider":{"r":{"models":{"canto-4":{},"epos-5.3":{}}}}}`, srv.URL))
	app, err := newAppServer(e)
	if err != nil {
		t.Fatal(err)
	}
	w.app = app
	return w
}

func (w *projectWorld) post(path string, body map[string]any) (int, map[string]any) {
	w.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(string(raw)))
	req.Header.Set("X-Token", w.app.token)
	rec := httptest.NewRecorder()
	w.app.api(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (w *projectWorld) ok(path string, body map[string]any) map[string]any {
	w.t.Helper()
	code, out := w.post(path, body)
	if code != 200 {
		w.t.Fatalf("%s: %d %v", path, code, out)
	}
	return out
}

func (w *projectWorld) save(p map[string]any) string {
	w.t.Helper()
	return w.ok("projekte/speichern", map[string]any{"projekt": p})["projekt"].(map[string]any)["id"].(string)
}

func (w *projectWorld) folder(parts ...string) string {
	dir := w.d.path(parts...)
	os.MkdirAll(dir, 0o755)
	return dir
}

func (w *projectWorld) text(id, key string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	raw, _ := json.Marshal(w.sessions[id][key])
	return string(raw)
}

func TestProjectsAreKept(t *testing.T) {
	w := newProjectWorld(t)
	id := w.save(map[string]any{"name": "  Kredit   Prüfung ", "ordner": w.folder("Akten")})
	if code, out := w.post("projekte/speichern", map[string]any{"projekt": map[string]any{"name": "kredit prüfung"}}); code != 400 {
		t.Fatalf("the same name twice: %d %v", code, out)
	}
	for _, bad := range []map[string]any{{"name": " "}, {"name": "x", "ordner": w.d.path("fehlt")},
		{"name": "x", "weitere": []any{map[string]any{"path": w.app.base.home}}}, {"id": "prj_weg", "name": "x"}} {
		if code, _ := w.post("projekte/speichern", map[string]any{"projekt": bad}); code != 400 {
			t.Fatalf("taken: %v", bad)
		}
	}
	w.ok("projekte/standard", map[string]any{"id": id})
	if code, _ := w.post("projekte/standard", map[string]any{"id": "prj_weg"}); code != 400 {
		t.Fatal("a default that does not exist")
	}
	view, err := w.app.chatsView()
	if err != nil || view["standard"] != id || view["projekte"].([]project)[0].Name != "Kredit Prüfung" {
		t.Fatalf("%v %v", view, err)
	}
	// deleting takes no chat along: it counts as one without a project
	chat := w.ok("chat/new", map[string]any{"project": "standard"})["id"].(string)
	w.ok("projekte/loeschen", map[string]any{"id": id})
	view, _ = w.app.chatsView()
	if items := view["chats"].([]*chatItem); len(items) != 1 || items[0].ID != chat || items[0].Project != "" || view["standard"] != "" {
		t.Fatalf("after deleting: %+v %v", items[0], view["standard"])
	}
	// an unreadable file is said and never written over; chats still start
	put(t, w.app.base.projectFile(), "{kaputt")
	if code, _ := w.post("projekte/speichern", map[string]any{"projekt": map[string]any{"name": "Neu"}}); code != 400 {
		t.Fatal("written over an unreadable file")
	}
	if raw, _ := os.ReadFile(w.app.base.projectFile()); string(raw) != "{kaputt" {
		t.Fatalf("file: %s", raw)
	}
	w.ok("chat/new", map[string]any{"project": "standard"})
	if view, err = w.app.chatsView(); err != nil || view["projekteFehler"] == nil {
		t.Fatalf("not said: %v", err)
	}
}

// A new chat in a project has folder, rules, model and thinking from the call that creates it.
func TestProjectNewChat(t *testing.T) {
	w := newProjectWorld(t)
	dir, more, off := w.folder("Akten"), w.folder("Vorlagen"), w.folder("Alt")
	id := w.save(map[string]any{"name": "Kredit", "ordner": dir, "dsgvo": "auto", "belege": false,
		"weitere":     []any{map[string]any{"path": more, "write": false, "flat": true}, map[string]any{"path": off, "write": true, "off": true}},
		"konnektoren": map[string]bool{"gibtsnicht": true}, "modell": map[string]any{"id": "epos-5.3", "providerID": "r", "name": "Epos 5.3", "variant": "high"}})
	w.calls = nil
	res := w.ok("chat/new", map[string]any{"project": id})
	chat := res["id"].(string)
	if res["directory"] != dir || res["project"] != id {
		t.Fatalf("%v", res)
	}
	if got := w.text(chat, "model"); got != `{"id":"epos-5.3","providerID":"r","variant":"high"}` {
		t.Fatalf("model: %s", got)
	}
	rules := w.text(chat, "permissions")
	if !strings.Contains(rules, "Vorlagen/*\"") || !strings.Contains(rules, `"edit"`) || strings.Contains(rules, "/Alt/") {
		t.Fatalf("rules: %s", rules)
	}
	if meta := w.text(chat, "metadata"); !strings.Contains(meta, id) || !strings.Contains(meta, "Alt") {
		t.Fatalf("metadata: %s", meta)
	}
	for _, c := range w.calls {
		if strings.HasPrefix(c, "PATCH") || strings.HasSuffix(c, "/model") && strings.HasPrefix(c, "POST") {
			t.Fatalf("set after the chat existed: %v", w.calls)
		}
	}
	if w.mode[chat] != "auto" || w.app.base.belChatChecked(w.app.base.readBelSwitch(), chat) {
		t.Fatalf("mode %q", w.mode[chat])
	}
	if h := fmt.Sprint(res["hinweise"]); !strings.Contains(h, "gibtsnicht") {
		t.Fatalf("hints: %s", h)
	}
	// changing the project later changes no chat that exists
	w.save(map[string]any{"id": id, "name": "Kredit"})
	if w.text(chat, "permissions") != rules {
		t.Fatal("the chat followed the project")
	}
	// the »DSGVO« service is away: the chat starts, and it is said
	w.piiDown = true
	w.save(map[string]any{"id": id, "name": "Kredit", "dsgvo": "ask"})
	if res = w.ok("chat/new", map[string]any{"project": id}); !strings.Contains(fmt.Sprint(res["hinweise"]), "DSGVO") {
		t.Fatalf("not said: %v", res)
	}
	// the project's folder is gone: no chat somewhere else instead
	w.save(map[string]any{"id": id, "name": "Kredit", "ordner": dir})
	os.RemoveAll(dir)
	n := len(w.sessions)
	if code, _ := w.post("chat/new", map[string]any{"project": id}); code == 200 || len(w.sessions) != n {
		t.Fatal("a chat without the project's folder")
	}
}

func TestProjectModel(t *testing.T) {
	models := []ocModel{{ID: "canto-4", ProviderID: "r", Name: "Canto"}, {ID: "epos-6", ProviderID: "r", Name: "Epos 6", Variants: json.RawMessage(`{"low":{},"max":{}}`)}}
	got, hint := pickModel(&projectModel{ID: "epos-5.3", ProviderID: "r", Name: "Epos 5.3", Variant: "low"}, models)
	if hint != "" || got["id"] != "epos-6" || got["variant"] != "low" {
		t.Fatalf("the successor: %v %q", got, hint)
	}
	if got, _ = pickModel(&projectModel{ID: "epos-6", ProviderID: "r", Variant: "high"}, models); got["variant"] != "" {
		t.Fatalf("a level the model has not: %v", got)
	}
	if got, hint = pickModel(&projectModel{ID: "saga", ProviderID: "r", Name: "Saga 3"}, models); got != nil || !strings.Contains(hint, "Saga 3") {
		t.Fatalf("gone: %v %q", got, hint)
	}
	// just started, the service names no models: the project's model is taken, not called gone
	w := newProjectWorld(t)
	w.models = "[]"
	id := w.save(map[string]any{"name": "A", "modell": map[string]any{"id": "epos-5.3", "providerID": "r", "variant": "high"}})
	res := w.ok("chat/new", map[string]any{"project": id})
	if m := w.text(res["id"].(string), "model"); !strings.Contains(m, "epos-5.3") || len(res["hinweise"].([]any)) != 0 {
		t.Fatalf("%s %v", m, res)
	}
}

// What the project locks stays locked when the list of connectors cannot be read; what the general
// setting says anyway gets no rule; rules of others stay.
func TestProjectRules(t *testing.T) {
	other := json.RawMessage(`{"action":"bash","resource":"rm *","effect":"deny"}`)
	had := []json.RawMessage{other, json.RawMessage(`{"action":"skill","resource":"alt","effect":"allow"}`)}
	had = withFolder(had, "/a/weg", true, false, false)
	p := &project{Skills: map[string]bool{"neu": true, "immer": true}, Connectors: map[string]bool{"mail": false}, Folders: []chatFolder{{Path: "/a/da", Write: true}}}
	got, _ := json.Marshal(projectRules(had, p, map[string][]chatCap{"skills": {{Name: "neu"}, {Name: "alt"}, {Name: "immer", Preset: true}}},
		map[string]map[string]bool{"skills": {"neu": true, "alt": true, "immer": true}}))
	s := string(got)
	for text, want := range map[string]bool{`rm *`: true, `"alt"`: false, `/a/weg`: false, `/a/da/*`: true, `"neu"`: true, `"immer"`: false, `"mail_*"`: true} {
		if strings.Contains(s, text) != want {
			t.Errorf("%s: want %v in %s", text, want, s)
		}
	}
}

func TestProjectMoveChat(t *testing.T) {
	w := newProjectWorld(t)
	dir := w.folder("Akten")
	id := w.save(map[string]any{"name": "Kredit", "ordner": dir, "dsgvo": "auto", "modell": map[string]any{"id": "epos-5.3", "providerID": "r"}})
	res := w.ok("chat/new", map[string]any{"project": ""})
	chat, own := res["id"].(string), res["directory"].(string)
	w.sessions[chat]["metadata"] = map[string]any{"kept": true}
	w.sessions["ses_kind"] = map[string]any{"id": "ses_kind", "parentID": chat}

	// only filed there
	w.ok("chat/projekt", map[string]any{"id": chat, "project": id})
	if m := w.text(chat, "metadata"); !strings.Contains(m, id) || !strings.Contains(m, "kept") || w.text(chat, "model") != "null" || !strings.Contains(w.text(chat, "location"), filepath.Base(own)) {
		t.Fatalf("filed: %v", w.sessions[chat])
	}
	// with its settings: the chat has a helper file, so it asks first and changes nothing
	put(t, filepath.Join(own, ".opencode", "work", chat, "notiz.txt"), "x")
	res = w.ok("chat/projekt", map[string]any{"id": chat, "project": id, "apply": true})
	if res["ask"] == nil || w.text(chat, "model") != "null" {
		t.Fatalf("not asked: %v", res)
	}
	res = w.ok("chat/projekt", map[string]any{"id": chat, "project": id, "apply": true, "files": "leave"})
	if res["directory"] != dir || !strings.Contains(w.text(chat, "model"), "epos-5.3") || w.mode[chat] != "auto" {
		t.Fatalf("taken over: %v %v", res, w.sessions[chat])
	}
	// »Liegen lassen«: the old folder stays readable, for its helpers as well
	for _, one := range []string{chat, "ses_kind"} {
		if r := w.text(one, "permissions"); !strings.Contains(r, filepath.Base(own)) || !strings.Contains(r, `"edit"`) {
			t.Fatalf("%s: %s", one, r)
		}
	}
	// a project without settings: folder of its own again, standard model, general »DSGVO«
	plain := w.save(map[string]any{"name": "Leer"})
	res = w.ok("chat/projekt", map[string]any{"id": chat, "project": plain, "apply": true, "files": "leave"})
	if filepath.Dir(res["directory"].(string)) != w.app.base.chatsHome() || !strings.Contains(w.text(chat, "model"), "canto-4") || w.mode[chat] != "ask" {
		t.Fatalf("back to standard: %v %v %v", res, w.sessions[chat], w.mode)
	}
	w.ok("chat/projekt", map[string]any{"id": chat, "project": ""})
	if view, _ := w.app.chatsView(); view["chats"].([]*chatItem)[0].Project != "" {
		t.Fatal("still in the project")
	}
}

// A chat's settings as a project, and a new chat of it: the same again.
func TestProjectFromChat(t *testing.T) {
	w := newProjectWorld(t)
	more := w.folder("Vorlagen")
	chat := w.ok("chat/new", map[string]any{"project": ""})["id"].(string)
	draft := w.ok("projekte/aus-chat", map[string]any{"id": chat})["projekt"].(map[string]any)
	if draft["ordner"] != nil || draft["dsgvo"] != nil || draft["belege"] != nil || draft["modell"] != nil {
		t.Fatalf("an untouched chat decides nothing: %v", draft)
	}
	w.ok("chat/folders", map[string]any{"id": chat, "dir": more, "write": false})
	w.sessions[chat]["model"] = map[string]any{"id": "epos-5.3", "providerID": "r", "variant": "low"}
	w.mode[chat] = "auto"
	w.app.belSwitchSet(chat, false, "")
	draft = w.ok("projekte/aus-chat", map[string]any{"id": chat})["projekt"].(map[string]any)
	draft["name"] = "Aus Chat"
	next := w.ok("chat/new", map[string]any{"project": w.save(draft)})["id"].(string)
	if w.text(next, "model") != w.text(chat, "model") || w.text(next, "permissions") != w.text(chat, "permissions") || w.mode[next] != "auto" ||
		w.app.base.belChatChecked(w.app.base.readBelSwitch(), next) {
		t.Fatalf("not the same:\n%v\n%v", w.sessions[chat], w.sessions[next])
	}
}

// An empty chat goes again although another model was set in it; one somebody wrote in stays.
func TestDiscardAfterModelSwitch(t *testing.T) {
	w := newProjectWorld(t)
	chat := w.ok("chat/new", map[string]any{})["id"].(string)
	w.messages[chat] = `[{"type":"model-switched"}]`
	if w.ok("chat/leer", map[string]any{"id": chat})["leer"] != true {
		t.Fatal("not empty")
	}
	w.ok("chat/discard", map[string]any{"id": chat})
	if w.sessions[chat] != nil {
		t.Fatal("an empty chat stayed")
	}
	chat = w.ok("chat/new", map[string]any{})["id"].(string)
	w.messages[chat] = `[{"type":"model-switched"},{"type":"user"}]`
	if w.ok("chat/leer", map[string]any{"id": chat})["leer"] != false {
		t.Fatal("empty with a message")
	}
	w.ok("chat/discard", map[string]any{"id": chat})
	if w.sessions[chat] == nil {
		t.Fatal("a chat with a message is gone")
	}
}

// The project's knowledge with the real wiki.py: switched on and off in the new chat, read back from
// a chat, and reset when a chat takes over a project that says nothing.
func TestProjectKnowledge(t *testing.T) {
	w := newProjectWorld(t)
	e := w.app.base
	real, _ := filepath.Abs(filepath.Join("..", "wiki", "skills", "llm-wiki", "scripts"))
	link := filepath.Join(e.configDir(), "skills", "llm-wiki")
	os.MkdirAll(link, 0o755)
	if err := os.Symlink(real, filepath.Join(link, "scripts")); err != nil {
		t.Skip(err)
	}
	for name, mode := range map[string]string{"Richtlinien": "on-demand", "Handbuch": "always"} {
		if _, err := e.wikiCall(time.Minute, "init", w.d.path("Wissen", name), "--name", name, "--json"); err != nil {
			t.Skipf("no Python for wiki.py: %v", err)
		}
		if _, err := e.wikiCall(time.Minute, "config", "--wiki", name, "--search", mode); err != nil {
			t.Fatal(err)
		}
	}
	on := func(chat, dir string) string {
		t.Helper()
		list, err := w.app.chatKnowledge(chat, dir)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, c := range list {
			if c.On {
				out = append(out, c.Name)
			}
		}
		return strings.Join(out, ",")
	}
	id := w.save(map[string]any{"name": "Kredit", "wissen": map[string]bool{"Richtlinien": true, "Handbuch": false}})
	res := w.ok("chat/new", map[string]any{"project": id})
	chat, dir := res["id"].(string), res["directory"].(string)
	if got := on(chat, dir); got != "Richtlinien" || len(res["hinweise"].([]any)) != 0 {
		t.Fatalf("new chat: %q %v", got, res)
	}
	draft := w.ok("projekte/aus-chat", map[string]any{"id": chat})["projekt"].(map[string]any)
	if got := fmt.Sprint(draft["wissen"]); got != "map[Handbuch:false Richtlinien:true]" {
		t.Fatalf("read back: %s", got)
	}
	opts := w.ok("projekte/optionen", map[string]any{})
	if raw, _ := json.Marshal(opts["wissen"]); !strings.Contains(string(raw), `"name":"Handbuch","on":true,"preset":true`) {
		t.Fatalf("options: %s", raw)
	}
	w.ok("chat/projekt", map[string]any{"id": chat, "project": w.save(map[string]any{"name": "Leer"}), "apply": true, "files": "leave"})
	if got := on(chat, dir); got != "Handbuch" {
		t.Fatalf("reset: %q", got)
	}
	// a collection that is gone is said
	w.save(map[string]any{"id": id, "name": "Kredit", "wissen": map[string]bool{"Weg": true}})
	if res = w.ok("chat/new", map[string]any{"project": id}); !strings.Contains(fmt.Sprint(res["hinweise"]), "Wissen") {
		t.Fatalf("not said: %v", res)
	}
}

// Archiving takes the project's chats along and brings back exactly those; the default goes.
func TestProjectArchive(t *testing.T) {
	w := newProjectWorld(t)
	id, other := w.save(map[string]any{"name": "Kredit"}), w.save(map[string]any{"name": "Andere"})
	chat := func(project string) string {
		return w.ok("chat/new", map[string]any{"project": project})["id"].(string)
	}
	a, b, early, foreign, free := chat(id), chat(id), chat(id), chat(other), chat("")
	w.ok("chat/archive", map[string]any{"id": early})
	w.ok("projekte/standard", map[string]any{"id": id})
	if res := w.ok("projekte/archivieren", map[string]any{"id": id, "on": true}); res["chats"] != 2.0 || res["fehler"] != 0.0 {
		t.Fatalf("%v", res)
	}
	hidden := func(want ...string) {
		t.Helper()
		for _, c := range []string{a, b, early, foreign, free} {
			if (w.text(c, "archived") == "true") != strings.Contains(strings.Join(want, " ")+" ", c+" ") {
				t.Fatalf("%s: archived %s, want %v", c, w.text(c, "archived"), want)
			}
		}
	}
	hidden(a, b, early)
	view, _ := w.app.chatsView()
	if view["standard"] != "" || len(view["projekte"].([]project)) != 1 {
		t.Fatalf("%v", view)
	}
	for path, body := range map[string]map[string]any{"chat/new": {"project": id}, "chat/projekt": {"id": free, "project": id}, "projekte/standard": {"id": id},
		"projekte/speichern": {"projekt": map[string]any{"name": "Kredit"}}} {
		if code, _ := w.post(path, body); code == 200 {
			t.Errorf("%s with an archived project", path)
		}
	}
	arch := w.ok("chat/archived", map[string]any{})
	if p := arch["projekte"].([]any); len(p) != 1 || p[0].(map[string]any)["chats"] != 3.0 {
		t.Fatalf("archive: %v", arch)
	}
	if res := w.ok("projekte/archivieren", map[string]any{"id": id, "on": false}); res["chats"] != 2.0 {
		t.Fatalf("%v", res)
	}
	hidden(early)
}

// Deleting: the project alone, or with every chat – also beyond the first page and the archived –,
// nothing while one works, and the project stays when a chat cannot go.
func TestProjectDelete(t *testing.T) {
	w := newProjectWorld(t)
	dir := w.folder("Akten")
	id := w.save(map[string]any{"name": "Kredit", "ordner": dir})
	put(t, filepath.Join(dir, "vertrag.pdf"), "x")
	for i := 0; i < 5; i++ {
		w.ok("chat/new", map[string]any{"project": id})
	}
	free := w.ok("chat/new", map[string]any{"project": ""})["id"].(string)
	w.ok("chat/archive", map[string]any{"id": "ses_2"})
	w.pageSize = 2
	if n := w.ok("projekte/chats", map[string]any{"id": id}); n["chats"] != 4.0 || n["archiviert"] != 1.0 {
		t.Fatalf("counted: %v", n)
	}
	all := map[string]any{"id": id, "loeschen": map[string]any{"papierkorb": false, "arbeitsdateien": true}}
	w.active = "ses_4"
	if code, out := w.post("projekte/loeschen", all); code != 400 || len(w.sessions) != 6 {
		t.Fatalf("while a chat works: %d %v, %d left", code, out, len(w.sessions))
	}
	w.active, w.stuck = "", "ses_3"
	if out := w.ok("projekte/loeschen", all); out["chats"] != 4.0 || out["fehler"] != 1.0 {
		t.Fatalf("one cannot go: %v", out)
	}
	if view, _ := w.app.chatsView(); len(view["projekte"].([]project)) != 1 {
		t.Fatal("the project went without its chat")
	}
	w.stuck = ""
	w.ok("projekte/loeschen", all)
	if view, _ := w.app.chatsView(); len(view["projekte"].([]project)) != 0 || len(w.sessions) != 1 || w.sessions[free] == nil {
		t.Fatalf("left: %v", w.sessions)
	}
	if !exists(filepath.Join(dir, "vertrag.pdf")) {
		t.Fatal("a file of the project's folder is gone")
	}
	// alone: the chat stays
	id = w.save(map[string]any{"name": "Zwei"})
	chat := w.ok("chat/new", map[string]any{"project": id})["id"].(string)
	w.ok("projekte/loeschen", map[string]any{"id": id})
	if w.sessions[chat] == nil {
		t.Fatal("the chat went with the project")
	}
}

// A project's own folder: made when it is saved, never one that is there already, kept when the
// project is renamed, made again when it is gone, gone with the project only while empty and unused.
func TestProjectOwnFolder(t *testing.T) {
	w := newProjectWorld(t)
	home := w.app.base.projectsHome()
	if name := projectFolderName(` A/B: "x" . `); name != "A B x" {
		t.Fatalf("name: %q", name)
	}
	for in, want := range map[string]string{"..": "Projekt", "con": "con Projekt", "Müller & Söhne": "Müller & Söhne"} {
		if got := projectFolderName(in); got != want {
			t.Fatalf("%q: %q", in, got)
		}
	}
	dirOf := func(id string) string {
		p, err := w.app.base.project(id)
		if err != nil {
			t.Fatal(err)
		}
		return p.Dir
	}
	put(t, filepath.Join(home, "Kredit", "alt.txt"), "von früher")
	id := w.save(map[string]any{"name": "Kredit", "projektordner": true})
	dir := dirOf(id)
	if dir != filepath.Join(home, "Kredit (2)") || !isDir(dir) {
		t.Fatalf("folder: %s", dir)
	}
	if code, _ := w.post("projekte/speichern", map[string]any{"projekt": map[string]any{"name": "kredit", "projektordner": true}}); code != 400 || exists(filepath.Join(home, "kredit (3)")) {
		t.Fatal("a refused project left a folder")
	}
	w.save(map[string]any{"id": id, "name": "Darlehen", "ordner": dir})
	if dirOf(id) != dir {
		t.Fatal("the folder changed with the name")
	}
	a := w.ok("chat/new", map[string]any{"project": id})
	b := w.ok("chat/new", map[string]any{"project": id})
	if a["directory"] != dir || b["directory"] != dir {
		t.Fatalf("not shared: %v %v", a, b)
	}
	os.RemoveAll(dir)
	w.ok("chat/new", map[string]any{"project": id})
	if !isDir(dir) {
		t.Fatal("not made again")
	}
	w.ok("projekte/loeschen", map[string]any{"id": id}) // alone: its chats go on working there
	if !isDir(dir) {
		t.Fatal("the folder of chats that stay is gone")
	}
	id = w.save(map[string]any{"name": "Leer", "projektordner": true})
	dir = dirOf(id)
	w.ok("projekte/loeschen", map[string]any{"id": id})
	if exists(dir) {
		t.Fatal("an empty folder stayed")
	}
	id = w.save(map[string]any{"name": "Voll", "projektordner": true})
	put(t, filepath.Join(dirOf(id), "vertrag.pdf"), "x")
	dir = dirOf(id)
	w.ok("projekte/loeschen", map[string]any{"id": id})
	if !exists(filepath.Join(dir, "vertrag.pdf")) {
		t.Fatal("a file is gone")
	}
}

func TestTeamProjects(t *testing.T) {
	w := newProjectWorld(t)
	names := func() string {
		d, err := w.app.base.loadProjects()
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, p := range d.Projects {
			mark := ""
			if p.ID == d.Default {
				mark = "*"
			}
			out = append(out, p.Name+mark)
		}
		return strings.Join(out, ",")
	}
	w.app.ensureTeamProjects(nil)
	w.app.ensureTeamProjects(&userInfo{Name: "anna"})
	if names() != "" || exists(w.app.base.projectFile()) {
		t.Fatalf("without a team: %s", names())
	}
	// the router names each team twice (user.teams and teams)
	u := &userInfo{Name: "anna", Teams: []string{"Risiko", "Kredit", "Risiko", "Kredit"}}
	w.app.ensureTeamProjects(u)
	w.app.ensureTeamProjects(u)
	if names() != "Kredit,Risiko*" {
		t.Fatalf("made: %s", names())
	}
	res := w.ok("chat/new", map[string]any{"project": "standard"})
	if dir := res["directory"].(string); filepath.Dir(dir) != filepath.Join(w.app.base.projectsHome(), "Risiko") || !chatFolderName.MatchString(filepath.Base(dir)) || w.text(res["id"].(string), "permissions") != "null" || w.text(res["id"].(string), "model") != "null" {
		t.Fatalf("a chat with default settings: %v", w.sessions[res["id"].(string)])
	}
	// deleted, and no default: both stay the user's choice, also when a team is added
	d, _ := w.app.base.loadProjects()
	w.ok("projekte/loeschen", map[string]any{"id": d.Default})
	w.app.ensureTeamProjects(&userInfo{Name: "anna", Teams: []string{"Risiko", "Kredit", "Recht"}})
	if names() != "Kredit,Recht" {
		t.Fatalf("later: %s", names())
	}
	// a project of that name and a default there are already
	w = newProjectWorld(t)
	id := w.save(map[string]any{"name": "Kredit", "dsgvo": "auto"})
	own := w.save(map[string]any{"name": "Meins"})
	w.ok("projekte/standard", map[string]any{"id": own})
	w.app.ensureTeamProjects(u)
	if p, _ := w.app.base.project(id); names() != "Kredit,Meins*,Risiko" || p.PII != "auto" {
		t.Fatalf("beside own ones: %s %+v", names(), p)
	}
}

// Each chat of a project with its own folder in the project's: an empty one goes with its chat, a
// chat moved there gets one, one that has it keeps it.
func TestProjectChatFolders(t *testing.T) {
	w := newProjectWorld(t)
	id := w.save(map[string]any{"name": "Team", "projektordner": true, "jeChat": true})
	p, _ := w.app.base.project(id)
	a, b := w.ok("chat/new", map[string]any{"project": id}), w.ok("chat/new", map[string]any{"project": id})
	da, db := a["directory"].(string), b["directory"].(string)
	if da == db || filepath.Dir(da) != p.Dir || filepath.Dir(db) != p.Dir || !w.app.base.ownChatFolder(da) {
		t.Fatalf("%s %s in %s", da, db, p.Dir)
	}
	w.ok("chat/discard", map[string]any{"id": b["id"]})
	if exists(db) {
		t.Fatal("the folder of an empty chat stayed")
	}
	if res := w.ok("chat/projekt", map[string]any{"id": a["id"], "project": id, "apply": true}); res["directory"] != da {
		t.Fatalf("a chat that has its folder moved: %v", res)
	}
	free := w.ok("chat/new", map[string]any{"project": ""})
	res := w.ok("chat/projekt", map[string]any{"id": free["id"], "project": id, "apply": true})
	if dir := res["directory"].(string); filepath.Dir(dir) != p.Dir || !isDir(dir) {
		t.Fatalf("moved there: %v", res)
	}
	draft := w.ok("projekte/aus-chat", map[string]any{"id": a["id"]})["projekt"].(map[string]any)
	if draft["jeChat"] != true || draft["ordner"] != nil {
		t.Fatalf("draft: %v", draft)
	}
	w.ok("projekte/loeschen", map[string]any{"id": id}) // alone: its chats work below its folder
	if !isDir(p.Dir) {
		t.Fatal("the folder of chats that stay is gone")
	}
}

func TestBaseFolder(t *testing.T) {
	w := newProjectWorld(t)
	e := w.app.base
	std := filepath.Join(e.home, "Brain Agent")
	if v := w.app.baseView(); v["ordner"] != std || v["eigen"] != false {
		t.Fatalf("default: %v", v)
	}
	w.app.ensureTeamProjects(&userInfo{Name: "anna", Teams: []string{"Kredit", "Risiko"}})
	used := w.ok("chat/new", map[string]any{"project": "standard"})["directory"].(string) // Kredit is in use
	old := w.ok("chat/new", map[string]any{"project": ""})
	other := w.folder("Laufwerk H")
	for _, bad := range []string{w.d.path("fehlt"), "relativ", e.base} {
		if code, _ := w.post("basisordner", map[string]any{"dir": bad}); code != 400 {
			t.Fatalf("taken: %s", bad)
		}
	}
	if v := w.ok("basisordner", map[string]any{"dir": other}); v["ordner"] != other || v["eigen"] != true {
		t.Fatalf("%v", v)
	}
	d, _ := e.loadProjects()
	for _, p := range d.Projects {
		want := filepath.Join(map[bool]string{true: std, false: other}[p.Name == "Kredit"], "Projekte", p.Name)
		if p.Dir != want || !isDir(p.Dir) {
			t.Fatalf("%s: %s, want %s", p.Name, p.Dir, want)
		}
	}
	if exists(filepath.Join(std, "Projekte", "Risiko")) || !isDir(used) {
		t.Fatal("the unused folder stayed, or the used one went")
	}
	// new ones there; a chat's folder below the former base is still known as its own
	if dir := w.ok("chat/new", map[string]any{"project": ""})["directory"].(string); filepath.Dir(dir) != filepath.Join(other, "Chats") {
		t.Fatalf("new chat: %s", dir)
	}
	w.ok("chat/discard", map[string]any{"id": old["id"]})
	if exists(old["directory"].(string)) {
		t.Fatal("the folder of an empty chat below the former base stayed")
	}
	// the base is away (a drive not connected): said, and nothing made elsewhere
	os.RemoveAll(other)
	put(t, other, "kein Ordner")
	if code, out := w.post("chat/new", map[string]any{"project": ""}); code == 200 || !strings.Contains(fmt.Sprint(out["error"]), "Basisordner") {
		t.Fatalf("base away: %d %v", code, out)
	}
	if v := w.ok("basisordner", map[string]any{"dir": ""}); v["ordner"] != std {
		t.Fatalf("back: %v", v)
	}
	w.ok("chat/new", map[string]any{"project": ""})
}
