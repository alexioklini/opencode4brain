package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The look of the window: chosen without a key, kept in settings.json, given to the page at
// once and to opencode's interface in the frame before it draws.
func TestThemeChoiceIsKeptAndReachesPageAndChat(t *testing.T) {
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
	scheme := func() string {
		rec := httptest.NewRecorder()
		srv.proxy.schemeFile(rec)
		return rec.Body.String()
	}
	if page := get(srv.url()); !strings.Contains(page, `data-scheme-pref="auto"`) {
		t.Fatalf("default is the system's look")
	}
	if s := scheme(); !strings.Contains(s, `"system"`) {
		t.Errorf("chat follows the system by default: %s", s)
	}
	// opencode's own words in German, set before its scripts read the language (2.5.1).
	if s := scheme(); !strings.Contains(s, `localStorage.setItem("opencode.global.dat:language",JSON.stringify({locale:"de"}))`) || !strings.Contains(s, "oc_locale=de") {
		t.Errorf("opencode not set to German: %s", s)
	}
	post := func(what string) int {
		req, _ := http.NewRequest("POST", strings.Replace(srv.url(), "/?t=", "/api/theme?t=", 1), strings.NewReader(`{"what":"`+what+`"}`))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post("dark"); code != 200 {
		t.Fatalf("dark: %d", code)
	}
	if page := get(srv.url()); !strings.Contains(page, `data-scheme-pref="dark"`) {
		t.Error("the page does not open dark")
	}
	if s := scheme(); !strings.Contains(s, `"dark"`) {
		t.Errorf("chat not dark: %s", s)
	}
	if d.env().loadSettings().Theme != "dark" {
		t.Error("choice not kept")
	}
	if code := post("lila"); code != 400 {
		t.Errorf("unknown look accepted: %d", code)
	}
	if code := post("auto"); code != 200 || d.env().loadSettings().Theme != "" {
		t.Errorf("back to the system's look: %d %q", code, d.env().loadSettings().Theme)
	}
}

// The scheme script comes first in the head, before opencode's own theme script.
func TestChatPageGetsSchemeBeforeOpencodesScripts(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html><html><head lang="x"><script src="/oc-theme-preload.js"></script></head><body></body></html>`
	res := &http.Response{Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(page))}
	if err := srv.proxy.inject(res); err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	s := string(body)
	at, oc, embed := strings.Index(s, "/__brain/scheme.js"), strings.Index(s, "oc-theme-preload"), strings.Index(s, "/__brain/embed.js")
	if at < 0 || at > oc || embed < oc {
		t.Errorf("order wrong: %s", s)
	}
}

// The model's thinking in the chat: only the newest open by default, »Aufgeklappt«/»Zugeklappt« kept in settings.json and
// written into opencode's settings before its scripts read them; only the thinking changes.
func TestThinkingChoiceIsKeptAndReachesChat(t *testing.T) {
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
	scheme := func() string {
		rec := httptest.NewRecorder()
		srv.proxy.schemeFile(rec)
		return rec.Body.String()
	}
	post := func(what string) int {
		req, _ := http.NewRequest("POST", strings.Replace(srv.url(), "/?t=", "/api/thinking?t=", 1), strings.NewReader(`{"what":"`+what+`"}`))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	// the default since 0.32.0: only the newest open – opencode draws all open, embed.js closes the rest
	if page := get(srv.url()); !strings.Contains(page, `data-thinking="current"`) {
		t.Fatal("default is only the newest open")
	}
	if s := scheme(); !strings.Contains(s, "function brainThinking(") || !strings.Contains(s, "brainThinking(true);window.brainThinkingCurrent=true;") {
		t.Errorf("chat not told newest open: %s", s)
	}
	if code := post("show"); code != 200 || d.env().loadSettings().Thinking != "show" {
		t.Fatalf("show: %d %q", code, d.env().loadSettings().Thinking)
	}
	if page := get(srv.url()); !strings.Contains(page, `data-thinking="show"`) {
		t.Error("the page does not know the choice")
	}
	if s := scheme(); !strings.Contains(s, "brainThinking(true);window.brainThinkingCurrent=false;") {
		t.Errorf("chat not told open: %s", s)
	}
	if code := post("offen"); code != 400 {
		t.Errorf("unknown choice accepted: %d", code)
	}
	if code := post("hide"); code != 200 || d.env().loadSettings().Thinking != "hide" {
		t.Errorf("closed: %d %q", code, d.env().loadSettings().Thinking)
	}
	if s := scheme(); !strings.Contains(s, "brainThinking(false);window.brainThinkingCurrent=false;") {
		t.Errorf("chat not told closed: %s", s)
	}
	if code := post("current"); code != 200 || d.env().loadSettings().Thinking != "" {
		t.Errorf("back to the default: %d %q", code, d.env().loadSettings().Thinking)
	}
}

// »Aktualisieren« for everyone: no admin key; a running chat is asked about first, then the wish.
func TestUpdateRequestNeedsNoKeyAndAsksAboutRunningChats(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:9")
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string) string {
		req, _ := http.NewRequest("POST", strings.Replace(srv.url(), "/?t=", "/api/run?t=", 1), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("HTTP %d: %s", res.StatusCode, data)
		}
		return string(data)
	}
	d.write(`{"data":{"ses_1":{}}}`, "fake", "active")
	if got := post(`{"op":"update-request"}`); !strings.Contains(got, `"running":1`) || exists(d.env().updateWishFile()) {
		t.Fatalf("running chat not asked about: %s", got)
	}
	post(`{"op":"update-request","confirmed":true}`)
	if !exists(d.env().updateWishFile()) {
		t.Fatal("no wish after confirming")
	}
	os.Remove(d.env().updateWishFile())
	d.write(`{"data":{}}`, "fake", "active")
	post(`{"op":"update-request"}`)
	if wished, force := d.env().takeUpdateWish(); !wished || force {
		t.Fatalf("wish %v force %v", wished, force)
	}
}
