package main

import (
	"encoding/json"
	"fmt"
	"io"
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

// A stand-in for opencode's background service: sessions in every state, and a page.
type fakeOcService struct {
	*httptest.Server
	mu      sync.Mutex
	created []string // directories of created sessions
	deleted []string
	seen    http.Header // headers of the last /api/echo
	moved   []string    // session → directory of /move
}

const fakePassword = "pw-123"

func newFakeOcService(t *testing.T, d *device) *fakeOcService {
	f := &fakeOcService{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "opencode" || pass != fakePassword {
			w.WriteHeader(401)
			return
		}
		data := func(v string) { fmt.Fprintf(w, `{"data":%s}`, v) }
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><html><head><title>x</title></head><body>opencode</body></html>`)
		case r.URL.Path == "/api/info":
			data(`{}`)
		case r.URL.Path == "/api/echo":
			f.mu.Lock()
			f.seen = r.Header.Clone()
			f.mu.Unlock()
			data(`{}`)
		case r.URL.Path == "/api/session" && r.Method == "GET":
			now := int64(1_800_000_000_000)
			data(fmt.Sprintf(`[
				{"id":"s-idle","title":"Gelesen","time":{"created":%[1]d,"updated":%[1]d,"idle":%[1]d,"viewed":%[1]d},"location":{"directory":%[2]q}},
				{"id":"s-busy","title":"Läuft","time":{"created":%[1]d,"updated":%[3]d}},
				{"id":"s-wait","title":"Wartet","time":{"created":%[1]d,"updated":%[1]d}},
				{"id":"s-failed","title":"Kaputt","outcome":"failed","time":{"created":%[1]d,"updated":%[1]d,"idle":%[1]d,"viewed":1}},
				{"id":"s-held","title":"Nicht ausgeführt","outcome":"failed","time":{"created":%[1]d,"updated":%[1]d,"idle":%[1]d,"viewed":1}},
				{"id":"s-agent","title":"KYC Muster","metadata":{"brainAgent":"kyc","trigger":"schedule"},"time":{"created":%[1]d,"updated":%[1]d}},
				{"id":"s-setup","title":"Einrichtung","metadata":{"setup":true},"time":{"created":%[1]d,"updated":%[1]d}},
				{"id":"s-old","title":"Archiviert","time":{"created":1,"updated":1,"archived":5}}
			]`, now, d.home, now+5))
		case r.URL.Path == "/api/session" && r.Method == "POST":
			var body struct {
				Location struct {
					Directory string `json:"directory"`
				} `json:"location"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.created = append(f.created, body.Location.Directory)
			f.mu.Unlock()
			data(`{"id":"s-new"}`)
		case r.URL.Path == "/api/session/active":
			data(`{"s-busy":{"type":"running"},"s-wait-child":{"type":"running"}}`)
		case r.URL.Path == "/api/session/s-idle" && r.Method == "GET":
			data(`{"id":"s-idle","title":"Gelesen"}`)
		case r.URL.Path == "/api/session/s-wait-child":
			data(`{"id":"s-wait-child","parentID":"s-wait"}`)
		case r.URL.Path == "/api/session/s-wait-child/permission":
			data(`[{"action":"webfetch","resources":["handelsregister.example"]}]`)
		case strings.HasSuffix(r.URL.Path, "/permission"), strings.HasSuffix(r.URL.Path, "/form"), strings.HasSuffix(r.URL.Path, "/message"):
			data(`[]`)
		case strings.HasSuffix(r.URL.Path, "/move") && r.Method == "POST":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.moved = append(f.moved, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/session/"), "/move")+" → "+fmt.Sprint(body["directory"])+" "+fmt.Sprint(body["delivery"]))
			f.mu.Unlock()
			w.WriteHeader(204)
		case r.URL.Path == "/api/experimental/automation":
			data(`[{"id":"aut_1","name":"ORF-Headlines jede Stunde","status":"active","trigger":{"type":"cron","cron":"0 * * * *"},
			  "lastOutcome":"failed","lastOutput":"starte …\nunbekannter eigener Agent \"orf\""},
			 {"id":"aut_2","name":"Ruhig","status":"active","trigger":{"type":"cron","cron":"0 7 * * *"},"lastOutcome":"fired","lastOutput":"alles gut"},
			 {"id":"aut_it","name":"Brain-Agent KYC (brain-agent kyc@3)","status":"active","trigger":{"type":"cron","cron":"0 6 * * *"}}]`)
		case strings.HasPrefix(r.URL.Path, "/api/experimental/automation/") && r.Method == "DELETE":
			f.mu.Lock()
			f.deleted = append(f.deleted, strings.TrimPrefix(r.URL.Path, "/api/experimental/automation/"))
			f.mu.Unlock()
			w.WriteHeader(204)
		case r.URL.Path == "/api/session/s-new" && r.Method == "GET":
			f.mu.Lock()
			dir := f.created[len(f.created)-1]
			f.mu.Unlock()
			data(fmt.Sprintf(`{"id":"s-new","location":{"directory":%q}}`, dir))
		case r.URL.Path == "/api/session/s-new" && r.Method == "DELETE":
			f.mu.Lock()
			f.deleted = append(f.deleted, "s-new")
			f.mu.Unlock()
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":%q}`, f.URL, fakePassword)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	return f
}

func TestChatsListStatesAndHidesSetupAndArchived(t *testing.T) {
	d := newDevice(t)
	newFakeOcService(t, d)
	// »Nicht ausführen« on the check's question ended s-held (opencode: failed) – no failure in the list
	held := d.env().secFile("s-held")
	os.MkdirAll(filepath.Dir(held), 0o755)
	os.WriteFile(held, []byte(`{"at":"`+time.UnixMilli(1_800_000_000_000-200).UTC().Format(time.RFC3339Nano)+`","kind":"rueckfrage","lock":"auftrag","reply":"nein"}`+"\n"), 0o600)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	view, err := srv.chatsView()
	if err != nil {
		t.Fatal(err)
	}
	chats := view["chats"].([]*chatItem)
	got := map[string]*chatItem{}
	var order []string
	for _, c := range chats {
		got[c.ID] = c
		order = append(order, c.ID)
	}
	if got["s-setup"] != nil || got["s-old"] != nil {
		t.Errorf("setup or archived session listed: %v", order)
	}
	if order[0] != "s-busy" {
		t.Errorf("newest change first: %v", order)
	}
	want := map[string]string{"s-idle": "idle", "s-busy": "busy", "s-wait": "waiting", "s-failed": "failed", "s-held": "idle", "s-agent": "idle"}
	for id, st := range want {
		if got[id] == nil || got[id].State != st {
			t.Errorf("%s: want %s, got %+v", id, st, got[id])
		}
	}
	if !strings.Contains(got["s-wait"].Ask, "webfetch") || !strings.Contains(got["s-wait"].Ask, "handelsregister.example") {
		t.Errorf("a permission of a sub-session belongs to its chat: %q", got["s-wait"].Ask)
	}
	if !got["s-failed"].Unread || got["s-idle"].Unread {
		t.Errorf("unread: failed %v, idle %v", got["s-failed"].Unread, got["s-idle"].Unread)
	}
	// opened in Brain Agent's window after its last answer: read (its own chat view tells opencode nothing)
	if err := writeJSON(srv.base.openedFile(), map[string]int64{"s-failed": 1_800_000_000_001}); err != nil {
		t.Fatal(err)
	}
	again, err := srv.chatsView()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range again["chats"].([]*chatItem) {
		if c.ID == "s-failed" && c.Unread {
			t.Errorf("opened in the window after the answer: still unread")
		}
	}
	if got["s-agent"].Agent != "kyc" || got["s-agent"].Trigger != "schedule" {
		t.Errorf("agent run: %+v", got["s-agent"])
	}
	// The test's home lies in a temporary folder: such folders are not offered for a new chat.
	if folders := view["folders"].([]string); len(folders) != 0 {
		t.Errorf("temporary folder offered: %v", folders)
	}
}

func TestNewChatIsDiscardedWhenLeftEmpty(t *testing.T) {
	d := newDevice(t)
	f := newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := srv.newChat("")
	if err != nil || id != "s-new" {
		t.Fatalf("new chat: %q %v", id, err)
	}
	// no folder chosen: a new folder of its own, never the whole personal folder
	if len(f.created) != 1 || filepath.Dir(f.created[0]) != filepath.Join(d.home, "Brain Agent", "Chats") || !isDir(f.created[0]) {
		t.Errorf("an empty folder is a folder of the chat's own: %v", f.created)
	}
	// A chat the app did not open stays, whatever happens.
	if err := srv.discardChat("s-idle"); err != nil || len(f.deleted) != 0 {
		t.Errorf("foreign chat touched: %v %v", err, f.deleted)
	}
	if err := srv.discardChat(id); err != nil || len(f.deleted) != 1 {
		t.Errorf("empty new chat not removed: %v %v", err, f.deleted)
	}
	if isDir(f.created[0]) {
		t.Error("macOS: its empty folder goes at once")
	}
	// Windows: opencode watches the folder; it stays, noted, until opencode has started anew
	// (win-test, Beta 314: »Neuer Chat« and back kept one core busy)
	srv.base.goos = "windows"
	if id, _, err = srv.newChat(""); err != nil {
		t.Fatal(err)
	}
	dir := f.created[1]
	if err := srv.discardChat(id); err != nil || len(f.deleted) != 2 {
		t.Errorf("empty new chat not removed: %v %v", err, f.deleted)
	}
	if noted := srv.base.loadEmptyFolders(); !isDir(dir) || len(noted) != 1 || noted[0].Dir != dir {
		t.Errorf("Windows: the folder stays for now and is noted: %v", noted)
	}
}

func TestChatProxyLetsOnlyTheWindowInAndSignsIn(t *testing.T) {
	d := newDevice(t)
	f := newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	p := srv.proxy
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, header map[string]string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", p.origin()+path, nil)
		for k, v := range header {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		res, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res, string(body)
	}

	if res, _ := get("/", nil); res.StatusCode != 403 {
		t.Errorf("without the cookie: %d", res.StatusCode)
	}
	if res, _ := get("/__brain/enter?t=wrong&to=/", nil); res.StatusCode != 403 || res.Header.Get("Set-Cookie") != "" {
		t.Errorf("wrong token: %d %q", res.StatusCode, res.Header.Get("Set-Cookie"))
	}
	res, _ := get("/__brain/enter?t="+srv.token+"&to=//evil.example/", nil)
	if res.StatusCode != 302 || res.Header.Get("Location") != "/" {
		t.Errorf("enter must stay on the proxy: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// the app's own chat view is a page of the proxy that the frame may enter on; no other is
	for to, want := range map[string]string{"/__brain/chat?session=ses_1": "/__brain/chat?session=ses_1",
		"/__brain/chat": "/__brain/chat", "/__brain/enter?t=x": "/", "/__brain/chatx": "/"} {
		if r, _ := get("/__brain/enter?t="+srv.token+"&to="+url.QueryEscape(to), nil); r.StatusCode != 302 || r.Header.Get("Location") != want {
			t.Errorf("enter to %s: %d %q", to, r.StatusCode, r.Header.Get("Location"))
		}
	}
	var cookie string
	for _, c := range res.Cookies() {
		if c.Name == chatCookie {
			cookie = c.Name + "=" + c.Value
			if !c.HttpOnly {
				t.Error("cookie readable by scripts")
			}
		}
	}
	if cookie == "" {
		t.Fatal("no cookie")
	}
	if res, _ := get("/", map[string]string{"Cookie": cookie, "Host": "evil.example:80"}); res.StatusCode != 403 {
		t.Errorf("another host name: %d", res.StatusCode)
	}
	res, body := get("/", map[string]string{"Cookie": cookie})
	if res.StatusCode != 200 || !strings.Contains(body, `<script src="/__brain/embed.js"></script></head>`) || !strings.Contains(body, "/__brain/embed.css") {
		t.Errorf("page without the app's script: %d %s", res.StatusCode, body)
	}
	get("/api/echo", map[string]string{"Cookie": cookie, "Origin": p.origin()})
	if f.seen.Get("Cookie") != "" || f.seen.Get("Origin") != f.URL {
		t.Errorf("forwarded headers: cookie %q origin %q", f.seen.Get("Cookie"), f.seen.Get("Origin"))
	}
	// uncompressed, also from opencode 2.6.4 (which gzips /api/event when asked): else no filtering
	if f.seen.Get("Accept-Encoding") != "identity" {
		t.Errorf("Accept-Encoding to the service: %q", f.seen.Get("Accept-Encoding"))
	}
	_, js := get("/__brain/embed.js", nil)
	if !strings.Contains(js, fmt.Sprintf("'http://127.0.0.1:%d'", srv.port)) {
		t.Error("embed.js does not know the window")
	}
	if strings.Contains(js, "{{MODEL_ORDER}}") || !strings.Contains(js, "var MODEL_ORDER = [") {
		t.Error("embed.js without the model order")
	}
	// opencode 2.5.1's own workings stay out of the chat: the model and agent separators, the
	// group »Aktualisierungen« of nothing but notices, and the choice of a model variant.
	_, css := get("/__brain/embed.css", map[string]string{"Cookie": cookie})
	for _, rule := range []string{`[data-type="model-switched"]`, `[data-type="agent-switched"]`, `[data-notices-only]`,
		`button[aria-label="Modellvariante auswählen"]`, `button[aria-label="Choose model variant"]`, `.composer-variant-default`} {
		if !strings.Contains(css, rule) {
			t.Errorf("embed.css does not hide %s", rule)
		}
	}
	if !strings.Contains(css, "display: none !important;\n}") {
		t.Error("the rule for opencode's own workings does not hide")
	}
}

// A failed automation brings its reason; a good one none.
func TestFailedAutomationShowsItsReason(t *testing.T) {
	d := newDevice(t)
	newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	view, err := srv.automationsView()
	if err != nil {
		t.Fatal(err)
	}
	items := view["automations"].([]automationItem)
	if len(items) != 3 || !strings.Contains(items[0].Output, "unbekannter eigener Agent") || items[1].Output != "" {
		t.Fatalf("automations: %+v", items)
	}
}

// A chat moves to another folder; one that does not exist is refused.
func TestChatMovesToAnotherFolder(t *testing.T) {
	d := newDevice(t)
	f := newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	target := d.path("Projekte")
	os.MkdirAll(target, 0o755)
	rec := httptest.NewRecorder()
	srv.chatAction(rec, "chat/move", request{ID: "s-idle", Dir: target})
	if rec.Code != 200 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	srv.chatAction(rec, "chat/move", request{ID: "s-idle", Dir: d.path("gibt-es-nicht")})
	if rec.Code == 200 {
		t.Error("moved to a folder that does not exist")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.moved) != 1 || f.moved[0] != "s-idle → "+target+" queue" {
		t.Errorf("moves: %v", f.moved)
	}
}

// An automation made by hand or in a chat is deleted; one the IT plans is not.
func TestDeleteAutomation(t *testing.T) {
	d := newDevice(t)
	f := newFakeOcService(t, d)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.automationAction(rec, "automations/delete", request{ID: "aut_it"})
	if rec.Code != 403 {
		t.Errorf("the IT's automation: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.automationAction(rec, "automations/delete", request{ID: "aut_2"})
	if rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Join(f.deleted, ",") != "aut_2" {
		t.Errorf("deleted: %v", f.deleted)
	}
}

// The titles of chats for the remembered PII decisions: known ones by id, the rest left out.
func TestChatTitlesById(t *testing.T) {
	d := newDevice(t)
	newFakeOcService(t, d)
	titles := d.env().chatTitles([]string{"s-idle", "s-wait-child", "unbekannt", "../x"})
	if len(titles) != 2 || titles["s-idle"] != "Gelesen" || titles["s-wait-child"] != "" {
		t.Errorf("titles: %v", titles)
	}
}

func TestPlainTitle(t *testing.T) {
	for in, want := range map[string]string{"Title: Kreditantrag": "Kreditantrag", "**Tilgungsplan 2026**": "Tilgungsplan 2026", "**Titel:** Bericht": "Bericht",
		"# Umsatz": "Umsatz", "\"Zitat\"": "Zitat", "Bericht **neu**": "Bericht **neu**", "Titelverteidigung im Verein": "Titelverteidigung im Verein", "Title:": "Title:", "": "", "A \"B\"": "A \"B\""} {
		if got := plainTitle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
