package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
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

// opencode 2.5.1 keeps only data-local-link on a link to a file: embed.js makes a file address of a
// full path (Windows or Mac) and leaves a path inside the chat's folder to opencode.
func TestChatFileLinkBecomesFileAddress(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node fehlt")
	}
	src, err := os.ReadFile("ui/embed.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i, j := strings.Index(s, "function localFile"), strings.Index(s, "function linkOf")
	if i < 0 || j < i {
		t.Fatal("localFile fehlt in embed.js")
	}
	script := s[i:j] + `
for (const p of process.argv.slice(1)) console.log(String(localFile(p)))`
	out, err := exec.Command(node, "-e", script,
		"C:/Users/ak/Climcycle Lizenzvertrag_signiert.pdf", `C:\Users\ak\x.docx`, "/Users/a/Bericht #1.pdf", "berichte/x.md", "/Users/a/x.ts#L12").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "file:///C:/Users/ak/Climcycle%20Lizenzvertrag_signiert.pdf\nfile:///C:/Users/ak/x.docx\nfile:///Users/a/Bericht%20%231.pdf\nnull\nfile:///Users/a/x.ts\n"
	if string(out) != want {
		t.Fatalf("got\n%s", out)
	}
	for _, addr := range strings.Fields(strings.ReplaceAll(want, "null", "")) {
		if !chatLink(addr) {
			t.Errorf("%s must open", addr)
		}
	}
}
