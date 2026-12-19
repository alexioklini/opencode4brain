package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The chat view's page and files come only with the window's cookie; the page carries what it
// needs to know (the window's address, the model order, thinking, the look) and no key.
func TestChatViewPage(t *testing.T) {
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
	for _, path := range []string{"/__brain/chat?session=ses_1", "/__brain/chatview.js", "/__brain/chatmd.js", "/__brain/chatgroups.js", "/__brain/hello.js", "/__brain/hello.css", "/__brain/chatview.css"} {
		if w := get(path, false); w.Code != 403 {
			t.Fatalf("%s without the cookie: %d", path, w.Code)
		}
		if w := get(path, true); w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	w := get("/__brain/chat?session=ses_1", true)
	body := w.Body.String()
	if strings.Contains(body, "{{") {
		t.Fatalf("placeholder left: %s", body)
	}
	at := strings.Index(body, "window.BRAIN_CHAT = ")
	end := strings.Index(body[at:], ";\n")
	var conf struct {
		Parent   string   `json:"parent"`
		Order    []string `json:"order"`
		Thinking string   `json:"thinking"`
		Scheme   string   `json:"scheme"`
	}
	if at < 0 || end < 0 || json.Unmarshal([]byte(body[at+len("window.BRAIN_CHAT = "):at+end]), &conf) != nil {
		t.Fatalf("no config in the page: %s", body)
	}
	if conf.Parent != "http://127.0.0.1:4711" || conf.Thinking != "current" || conf.Scheme != "auto" || conf.Order == nil {
		t.Fatalf("config: %+v", conf)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", w.Header())
	}
}

// Who draws the chat: with opencode 2.5 the device's choice, else the manifest's, else opencode's;
// from 2.6 on (and while the version is unknown) always the own view.
func TestChatFrontendChoice(t *testing.T) {
	d := newDevice(t)
	a := &appServer{base: d.env()}
	if f := a.chatFrontend(); f != frontendOwn || a.opencodeWeb() {
		t.Fatalf("version unknown: %s", f)
	}
	a.status = &deviceStatus{}
	a.status.CLI.Installed = "2.5.1"
	if f := a.chatFrontend(); f != frontendOpencode || !a.opencodeWeb() {
		t.Fatalf("default: %s", f)
	}
	a.status = &deviceStatus{manifest: &manifest{ChatFrontend: frontendOwn}}
	a.status.CLI.Installed = "2.5.1"
	if f := a.chatFrontend(); f != frontendOwn {
		t.Fatalf("manifest: %s", f)
	}
	set := a.base.loadSettings()
	set.ChatFrontend = frontendOpencode
	if err := a.base.saveSettings(set); err != nil {
		t.Fatal(err)
	}
	if f := a.chatFrontend(); f != frontendOpencode {
		t.Fatalf("device: %s", f)
	}
	// opencode 2.6.4: the device's old choice no longer counts, no choice is offered
	a.status.CLI.Installed = "2.6.4"
	if f := a.chatFrontend(); f != frontendOwn || a.opencodeWeb() {
		t.Fatalf("2.6.4: %s", f)
	}
}
