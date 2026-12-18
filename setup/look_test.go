package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// »Klar«, then »Dunkel« at once (beta 219, mac-test: it came back as Graphit Dunkel): changes of
// settings.json at the same time keep each other – none reads the file before the other wrote it.
func TestLookAndSchemeAtOnceKeepBoth(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, what string) {
		req, _ := http.NewRequest("POST", strings.Replace(srv.url(), "/?t=", "/api/"+path+"?t=", 1), strings.NewReader(`{"what":"`+what+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Errorf("%s %s: %d", path, what, res.StatusCode)
		}
	}
	looks := []string{"klar", "graphit", "rund", "warm"}
	for i := 0; i < 40; i++ {
		look, scheme, thinking := looks[i%len(looks)], []string{"dark", "light"}[i%2], []string{"show", "hide"}[i%2]
		var wg sync.WaitGroup
		for _, c := range [][2]string{{"look", look}, {"theme", scheme}, {"thinking", thinking}} {
			wg.Add(1)
			go func(c [2]string) { defer wg.Done(); post(c[0], c[1]) }(c)
		}
		wg.Wait()
		if s := d.env().loadSettings(); s.Look != look || s.theme() != scheme || s.thinkingMode() != thinking {
			t.Fatalf("round %d: want %s %s %s, kept %s %s %s", i, look, scheme, thinking, s.Look, s.theme(), s.thinkingMode())
		}
	}
}

// The theme (look.go): own choice, else the manifest's, else »brain«; unknown ids count as none.
func TestLookChoiceOrder(t *testing.T) {
	d := newDevice(t)
	a := &appServer{base: d.env()}
	if got := a.look(); got != "brain" {
		t.Fatalf("default: %s", got)
	}
	a.status = &deviceStatus{manifest: &manifest{Theme: "klar"}}
	if got := a.look(); got != "klar" || a.lookPreset() != "klar" {
		t.Fatalf("manifest: %s", got)
	}
	a.status = &deviceStatus{manifest: &manifest{Theme: "lila"}}
	if got := a.look(); got != "brain" {
		t.Fatalf("unknown manifest theme: %s", got)
	}
	a.status = &deviceStatus{manifest: &manifest{Theme: "klar"}}
	set := a.base.loadSettings()
	set.Look = "warm"
	if err := a.base.saveSettings(set); err != nil {
		t.Fatal(err)
	}
	if got := a.look(); got != "warm" {
		t.Fatalf("own choice wins: %s", got)
	}
	set.Look = "gibtsnicht"
	a.base.saveSettings(set)
	if got := a.look(); got != "klar" {
		t.Fatalf("an unknown own choice falls back to the manifest's: %s", got)
	}
	// light/dark stays where it was (settings.json »theme«)
	set.Look, set.Theme = "fluent", "dark"
	a.base.saveSettings(set)
	if s := a.base.loadSettings(); s.theme() != "dark" || s.Look != "fluent" {
		t.Fatalf("theme and look mixed: %+v", s)
	}
}

// The list comes from ui/themes.json and matches the blocks of ui/themes.css.
func TestLookListMatchesThemesCSS(t *testing.T) {
	list := lookList()
	if len(list) < 5 || list[0].ID != "brain" {
		t.Fatalf("list: %+v", list)
	}
	css, err := uiFiles.ReadFile("ui/themes.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list {
		if l.Name == "" || !strings.Contains(string(css), `[data-theme="`+l.ID+`"][data-scheme="dark"]`) {
			t.Errorf("%s: no dark block or name", l.ID)
		}
	}
}

// Chosen in the window without a key, kept in settings.json, written into the window's page and
// into the chat view (data-theme and BRAIN_CHAT.look); "" goes back to the preset.
func TestLookReachesPageAndChatView(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	get := func(url string) string {
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	api := func(method, what string) (int, map[string]any) {
		var body io.Reader
		if method == "POST" {
			body = strings.NewReader(`{"what":"` + what + `"}`)
		}
		req, _ := http.NewRequest(method, strings.Replace(srv.url(), "/?t=", "/api/look?t=", 1), body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	chatPage := func() string {
		r := httptest.NewRequest("GET", "/__brain/chat?session=ses_1", nil)
		w := httptest.NewRecorder()
		srv.proxy.chatPage(w, r)
		return w.Body.String()
	}
	if page := get(srv.url()); !strings.Contains(page, `data-theme="brain"`) || !strings.Contains(page, "/static/themes.css") {
		t.Fatal("the page has no theme")
	}
	if code, res := api("GET", ""); code != 200 || res["look"] != "brain" || res["preset"] != "brain" || res["own"] != false || len(res["themes"].([]any)) < 5 {
		t.Fatalf("GET: %d %v", code, res)
	}
	if code, res := api("POST", "violett"); code != 200 || res["look"] != "violett" || res["own"] != true {
		t.Fatalf("POST: %d %v", code, res)
	}
	if d.env().loadSettings().Look != "violett" {
		t.Error("choice not kept")
	}
	if page := get(srv.url()); !strings.Contains(page, `data-theme="violett"`) {
		t.Error("the page does not open in the theme")
	}
	if c := chatPage(); !strings.Contains(c, `data-theme="violett"`) || !strings.Contains(c, `"look":"violett"`) || !strings.Contains(c, "/__brain/themes.css") {
		t.Errorf("chat view without the theme: %s", c)
	}
	if code, _ := api("POST", "lila"); code != 400 {
		t.Errorf("unknown theme accepted: %d", code)
	}
	if code, res := api("POST", ""); code != 200 || res["look"] != "brain" || d.env().loadSettings().Look != "" {
		t.Errorf("back to the preset: %d %v", code, res)
	}
}

// The chat view gets themes.css, fonts.css and the fonts behind the cookie; nothing else below fonts/.
func TestChatViewThemeFiles(t *testing.T) {
	d := newDevice(t)
	a := &appServer{base: d.env(), port: 4711, token: "tok"}
	p := &chatProxy{a: a, port: 4712, secret: "s3cret"}
	get := func(path string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:4712"+path, nil)
		r.Host = "127.0.0.1:4712"
		if cookie {
			r.AddCookie(&http.Cookie{Name: chatCookie, Value: "s3cret"})
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/__brain/themes.css", "/__brain/fonts.css", "/__brain/fonts/inter/InterVariable.woff2"} {
		if w := get(path, false); w.Code != 403 {
			t.Errorf("%s without the cookie: %d", path, w.Code)
		}
		if w := get(path, true); w.Code != 200 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := get("/__brain/fonts/inter/InterVariable.woff2", true); w.Header().Get("Content-Type") != "font/woff2" {
		t.Errorf("font type: %v", w.Header())
	}
	for _, path := range []string{"/__brain/fonts/inter/OFL.txt", "/__brain/fonts/../app.js", "/__brain/fonts/x.woff2"} {
		if w := get(path, true); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// every font file of fonts.css is there, with its licence beside it
	css, _ := uiFiles.ReadFile("ui/fonts.css")
	found := regexp.MustCompile(`url\("(fonts/[^"]+)"\)`).FindAllStringSubmatch(string(css), -1)
	if len(found) < 9 {
		t.Fatalf("fonts.css: %d files", len(found))
	}
	for _, m := range found {
		if _, err := uiFiles.ReadFile("ui/" + m[1]); err != nil {
			t.Errorf("missing %s", m[1])
		}
		dir := "ui/" + m[1][:strings.LastIndex(m[1], "/")]
		entries, _ := uiFiles.ReadDir(dir)
		licence := false
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "OFL") || strings.HasPrefix(e.Name(), "LICENSE") {
				licence = true
			}
		}
		if !licence {
			t.Errorf("%s without licence", dir)
		}
	}
}
