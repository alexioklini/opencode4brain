package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestChatLinkAnyKindTheSystemDecides(t *testing.T) {
	for _, ok := range []string{"https://www.oenb.at/zinsen", "http://example.com/a?b=c", "mailto:info@example.com", "tel:+4312345",
		"file:///Users/a/Bericht.pdf", "smb://server/share", "msteams:/l/chat/0/0", "x-apple.systempreferences:com.apple.preference.security"} {
		if !chatLink(ok) {
			t.Errorf("%s should open", ok)
		}
	}
	for _, bad := range []string{"", "javascript:alert(1)", "data:text/html,x", "about:blank", "https://", "mailto:",
		"https://a.example/\nzweite", "/relative/path"} {
		if chatLink(bad) {
			t.Errorf("%q must not open", bad)
		}
	}
}

func TestALinkClickedInTheChatOpensInTheBrowser(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	before := openBrowser
	openBrowser = func(_ *env, address string) error { opened = append(opened, address); return nil }
	t.Cleanup(func() { openBrowser = before })
	call := func(body string) int {
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/link", srv.port), strings.NewReader(body))
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := call(`{"what":"https://www.oenb.at/zinsen"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	if code := call(`{"what":"javascript:alert(1)"}`); code != 400 {
		t.Fatalf("javascript: status %d", code)
	}
	if len(opened) != 1 || opened[0] != "https://www.oenb.at/zinsen" {
		t.Fatalf("opened %v", opened)
	}
}
