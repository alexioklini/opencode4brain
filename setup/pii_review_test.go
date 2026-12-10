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
	"testing"
	"time"
)

// The plugin's options as brain-setup writes them, with the user's key from a file.
func writePiiConfig(d *device, vaultURL, extra string) {
	d.write(`{
  // comments allowed
  "plugins": [
    {"package": "git+https://github.com/alexioklini/opencode4brain.git#v0.14.2",
     "options": {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"`+extra+`}},
    "git+https://github.com/alexioklini/opencode4brain.git#v0.14.2::path:wiki"
  ],
}`, ".config", "opencode", "opencode.json")
	d.write(vaultURL+"/\n", ".config", "opencode", "piivault.url")
	d.write("lru-user\n", ".config", "opencode", "nutzer.key")
}

func TestPiiOptionsFromOpencodeJSON(t *testing.T) {
	d := newDevice(t)
	writePiiConfig(d, "http://vault.example:8765", "")
	o := d.env().piiOptions()
	if o.URL != "http://vault.example:8765" || o.Key != "lru-user" || !o.AutoReview {
		t.Errorf("options: %+v", o)
	}
	writePiiConfig(d, "http://vault.example:8765", `, "autoReview": false`)
	if d.env().piiOptions().AutoReview {
		t.Error("autoReview false is kept")
	}
	d.write(`{"plugins": [{"package": "/opt/build/dist", "options": {"vaultURL": "http://v", "vaultKey": "tok"}}]}`, ".config", "opencode", "opencode.json")
	if o := d.env().piiOptions(); o.URL != "http://v" || o.Key != "tok" {
		t.Errorf("local build with vault options: %+v", o)
	}
	if got := piiPackageName("opencode4brain@0.14.2"); got != "opencode4brain" {
		t.Errorf("npm name: %q", got)
	}
	if got := piiPackageName("git+https://github.com/alexioklini/opencode4brain.git#v0.14.2::path:wiki"); got != "opencode4brain" {
		t.Errorf("git name: %q", got) // the wiki entry has no PII options and is passed over
	}
}

// Only the review's own routes pass, with the user's key added by the app.
func TestPiiCallPassesOnlyTheReviewWithTheUsersKey(t *testing.T) {
	d := newDevice(t)
	var seen []string
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		fmt.Fprint(w, `{"status":"resolved"}`)
	}))
	defer vault.Close()
	writePiiConfig(d, vault.URL, "")
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	if !srv.piiSettings()["review"] {
		t.Fatal("review is on")
	}
	call := func(method, path, body string) (int, map[string]any) {
		raw, _ := json.Marshal(map[string]any{"pii": map[string]string{"method": method, "path": path, "body": body}})
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/pii", srv.port), strings.NewReader(string(raw)))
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
	code, out := call("POST", "/v1/review/r-1/resolve", `{"decisions":[],"default":"once"}`)
	if code != 200 || out["status"] != float64(200) || !strings.Contains(fmt.Sprint(out["body"]), "resolved") {
		t.Fatalf("resolve: %d %v", code, out)
	}
	if len(seen) != 1 || seen[0] != `POST /v1/review/r-1/resolve Bearer lru-user {"decisions":[],"default":"once"}` {
		t.Errorf("at the vault: %q", seen)
	}
	for _, ok := range [][2]string{{"GET", "/v1/sessions/ses_1/findings?limit=100&columns=group"}, {"GET", "/v1/decisions"},
		{"GET", "/v1/decisions?limit=100&offset=200&q=M%C3%BCller%20%28x%29&level=user%2Csession&sort=reach&order=desc"},
		{"POST", "/v1/decisions/reset-matching"},
		{"GET", "/v1/column-rules?all=1"},
		// The longest search: 100 characters of three bytes each, encoded.
		{"GET", "/v1/decisions?limit=100&offset=100000&q=" + strings.Repeat("%E2%82%AC", 100) + "&level=session%2Cuser%2Cteam%2Cglobal&sort=created_at&order=desc"},
		{"GET", "/v1/column-rules"}, {"POST", "/v1/decisions"}, {"DELETE", "/v1/column-rules/7"}, {"POST", "/v1/sessions/ses_1/columns"}} {
		if code, _ := call(ok[0], ok[1], ""); code != 200 {
			t.Errorf("%s %s refused: %d", ok[0], ok[1], code)
		}
	}
	if got := seen[len(seen)-2]; !strings.HasPrefix(got, "DELETE /v1/column-rules/7 Bearer lru-user") {
		t.Errorf("at the vault: %q", got)
	}
	seen = seen[:1]
	for _, bad := range [][2]string{{"GET", "/v1/review/r-1/attend"}, {"POST", "/v1/review/../stats/attend"},
		{"POST", "/v1/sessions/x/findings"}, {"GET", "/v1/stats"}, {"GET", "/v1/sessions"}, {"DELETE", "/v1/sessions/x"},
		{"GET", "/v1/sessions/x/export"}, {"DELETE", "/v1/decisions"}, {"GET", "/v1/sessions/x/findings?a=b#c"},
		{"GET", "/v1/decisions?q=a b"}, {"GET", "/v1/decisions?q=" + strings.Repeat("a", 1300)}, {"GET", "/v1/decisions/reset-matching"}, {"POST", "/v1/decisions/x"}} {
		if code, _ := call(bad[0], bad[1], ""); code != 400 {
			t.Errorf("%s %s passed: %d", bad[0], bad[1], code)
		}
	}
	if len(seen) != 1 {
		t.Errorf("a refused call reached the vault: %q", seen)
	}
}

// The review event on opencode's stream reaches the window as "pii"; other events do not.
func TestReviewEventsReachTheWindow(t *testing.T) {
	d := newDevice(t)
	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "opencode" || pass != fakePassword || r.URL.Path != "/api/event" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"e1\",\"type\":\"server.connected\",\"data\":{}}\n\n: heartbeat\n\n")
		fmt.Fprint(w, "data: {\"id\":\"e2\",\"type\":\"session.created\",\"data\":{\"sessionID\":\"rpc.opencode4brain.review\"}}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"e3\",\"type\":\"rpc.opencode4brain.review\",\"data\":{\"sessionID\":\"ses_1\",\"reviewID\":\"r-9\",\"count\":2}}\n\n")
	}))
	defer stream.Close()
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan event, 8)
	srv.mu.Lock()
	srv.listeners[ch] = true
	srv.mu.Unlock()
	srv.followEvents(&ocService{URL: stream.URL, Password: fakePassword})
	select {
	case ev := <-ch:
		n, _ := ev.Data.(*reviewNotice)
		if ev.Kind != "pii" || n == nil || n.SessionID != "ses_1" || n.ReviewID != "r-9" || n.Count != 2 {
			t.Errorf("event: %+v %+v", ev, n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no review reached the window")
	}
	if len(ch) != 0 {
		t.Errorf("more than the review passed: %d", len(ch))
	}
}

// The window's copy of the plugin's core is generated from src/core.js (build.mjs).
func TestWindowCoreIsTheCurrentPluginCore(t *testing.T) {
	core, err := os.ReadFile(filepath.Join("..", "src", "core.js"))
	if err != nil {
		t.Skip("not in the repository")
	}
	window, err := os.ReadFile(filepath.Join("ui", "pii-core.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(window), string(core)) {
		t.Error("setup/ui/pii-core.js is older than src/core.js: run node build.mjs")
	}
}

// The switch per chat and the default for new chats: the routes pass, the default is kept in
// settings.json (read by the plugin), and the administrator's word takes the switch away.
func TestPiiModeSwitchAndDefault(t *testing.T) {
	d := newDevice(t)
	var seen []string
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+string(body))
		fmt.Fprint(w, `{"mode":"auto","chosen":true,"auto_values":0}`)
	}))
	defer vault.Close()
	writePiiConfig(d, vault.URL, "")
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	if s := srv.piiSettings(); !s["mode"] || s["chatAuto"] {
		t.Fatalf("switch offered, default »Ich entscheide«: %v", s)
	}
	post := func(path string, body any) (int, map[string]any) {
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
	for _, m := range []string{"GET", "PUT"} {
		if code, _ := post("pii", map[string]any{"pii": map[string]string{"method": m, "path": "/v1/sessions/ses_1/mode", "body": `{"mode":"auto"}`}}); code != 200 {
			t.Errorf("%s mode refused: %d", m, code)
		}
	}
	if code, _ := post("pii", map[string]any{"pii": map[string]string{"method": "PUT", "path": "/v1/sessions/../mode"}}); code != 400 {
		t.Errorf("odd path passed: %d", code)
	}
	if len(seen) != 2 || seen[1] != `PUT /v1/sessions/ses_1/mode {"mode":"auto"}` {
		t.Errorf("at the vault: %q", seen)
	}
	// »Behalten« after switching back (service 1.7.1).
	if code, _ := post("pii", map[string]any{"pii": map[string]string{"method": "POST", "path": "/v1/sessions/ses_1/mode/keep", "body": `{}`}}); code != 200 {
		t.Errorf("keep refused: %d", code)
	}
	if len(seen) != 3 || !strings.HasPrefix(seen[2], "POST /v1/sessions/ses_1/mode/keep") {
		t.Errorf("keep at the vault: %q", seen)
	}
	if code, out := post("piichat", map[string]string{"what": "auto"}); code != 200 || out["chatAuto"] != true {
		t.Fatalf("default: %d %v", code, out)
	}
	if d.env().loadSettings().PIIChat != "auto" || !srv.piiSettings()["chatAuto"] {
		t.Error("default not kept")
	}
	if code, _ := post("piichat", map[string]string{"what": "ask"}); code != 200 || d.env().loadSettings().PIIChat != "" {
		t.Error("back to »Ich entscheide«")
	}
	if code, _ := post("piichat", map[string]string{"what": "egal"}); code != 400 {
		t.Errorf("unknown accepted: %d", code)
	}
	writePiiConfig(d, vault.URL, `, "review": false`)
	if s := srv.piiSettings(); s["mode"] {
		t.Errorf("review: false takes the switch away: %v", s)
	}
}

func TestPiiMaskedEventIsPassedOn(t *testing.T) {
	if n := parseMaskedEvent([]byte(`{"type":"rpc.opencode4brain.masked","data":{"sessionID":"ses_1","count":2}}`)); n == nil || n.Count != 2 || n.SessionID != "ses_1" {
		t.Errorf("masked: %+v", n)
	}
	for _, bad := range []string{`{"type":"rpc.opencode4brain.masked","data":{"sessionID":"ses_1","count":0}}`,
		`{"type":"rpc.opencode4brain.review","data":{"sessionID":"ses_1","count":2}}`, `kaputt`} {
		if parseMaskedEvent([]byte(bad)) != nil {
			t.Errorf("taken: %s", bad)
		}
	}
}

// The chat's model decides whether the switch in its bar is greyed out: a local model of the
// plugin's localModels (also only its name) is never checked.
func TestPiiChatModelLocal(t *testing.T) {
	for raw, want := range map[string]string{`"llmrouter/canto-4"`: "llmrouter/canto-4", `{"providerID":"llmrouter","id":"canto-4"}`: "llmrouter/canto-4",
		`{"providerID":"llmrouter","modelID":"rhapsody-4.1"}`: "llmrouter/rhapsody-4.1", `null`: ""} {
		if got := piiModelName(json.RawMessage(raw)); got != want {
			t.Errorf("%s: %q", raw, got)
		}
	}
	local := []string{"llmrouter/canto-4", "qwen-lokal"}
	for name, want := range map[string]bool{"llmrouter/canto-4": true, "LLMROUTER/Canto-4": true, "other/qwen-lokal": true,
		"llmrouter/rhapsody-4.1": false, "": false} {
		if piiLocalModel(name, local) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
	d := newDevice(t)
	writePiiConfig(d, "http://v", `, "localModels": ["llmrouter/canto-4"], "plainModels": ["alt"]`)
	if o := d.env().piiOptions(); len(o.Local) != 2 || o.Local[0] != "llmrouter/canto-4" || o.Local[1] != "alt" {
		t.Errorf("local models: %v", o.Local)
	}
}
