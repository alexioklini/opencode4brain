package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMailLinkParsed(t *testing.T) {
	for link, want := range map[string]string{
		"brain-mail:mail/a1.QXJiZWl0":       "mail a1.QXJiZWl0",
		"brain-mail://mail/00000000AF12":    "mail 00000000AF12",
		"BRAIN-MAIL:termin/6C1E:AB/CD@x.de": "kalender 6C1E:AB/CD@x.de",
		"brain-mail:kalender/g1.abc_-":      "kalender g1.abc_-",
		"brain-mail:termin/6C1E%3AAB":       "kalender 6C1E:AB",
	} {
		kind, id, err := parseMailLink(link)
		if err != nil || kind+" "+id != want {
			t.Errorf("%s → %s %s %v", link, kind, id, err)
		}
	}
	for _, bad := range []string{"brain-mail:", "brain-mail:mail", "brain-mail:mail/", "brain-mail:datei/x", "brain-mail:mail/a b",
		"brain-mail:mail/x;rm", "brain-mail:mail/--quelle", "brain-mail:mail/%2Dx", "brain-mail:mail/a%20b", "brain-mail:mail/" + strings.Repeat("a", 2049), "https://example.com/mail/x"} {
		if _, _, err := parseMailLink(bad); err == nil {
			t.Errorf("taken: %q", bad)
		}
	}
}

// A click runs brain-mail (a stand-in here, never the real one) with the window's release »fenster«.
func TestMailItemOpensWithTheWindowsRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	e := capEnv(t)
	if err := showMailItem(e, "brain-mail:mail/a1.x"); err == nil || !strings.Contains(err.Error(), "nicht installiert") {
		t.Fatalf("without brain-mail: %v", err)
	}
	program := e.brainMailProgram()
	log := filepath.Join(t.TempDir(), "calls.txt")
	put(t, program, `#!/bin/sh
echo "${BRAIN_MAIL_FREIGABE%%.*} $*" >> `+log+`
case "$3" in
  weg) echo '{"ok":false,"art":"nicht-gefunden","fehler":"Nicht gefunden – die Mail ist nicht (mehr) da."}'; exit 3 ;;
  *) echo '{"ok":true,"geoeffnet":"'$1'"}' ;;
esac
`)
	os.Chmod(program, 0o755)
	if err := showMailItem(e, "brain-mail:mail/a1.QXJi"); err != nil {
		t.Fatal(err)
	}
	if err := showMailItem(e, "brain-mail:termin/E1:U2"); err != nil {
		t.Fatal(err)
	}
	if err := showMailItem(e, "brain-mail:mail/weg"); err == nil || !strings.Contains(err.Error(), "nicht (mehr) da") {
		t.Fatalf("gone: %v", err)
	}
	data, _ := os.ReadFile(log)
	want := "fenster mail zeigen a1.QXJi --ausgabe -\nfenster kalender zeigen E1:U2 --ausgabe -\nfenster mail zeigen weg --ausgabe -"
	if strings.TrimSpace(string(data)) != want {
		t.Fatalf("calls:\n%s", data)
	}
}

// The chat's link and a view's cell reach it; the answer says why it did not open.
func TestMailLinkFromTheChatAndAView(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	before, beforeBrowser := showMailItem, openBrowser
	showMailItem = func(_ *env, link string) error {
		shown = append(shown, link)
		if strings.HasSuffix(link, "/weg") {
			return fmt.Errorf("Nicht gefunden – die Mail ist nicht (mehr) da.")
		}
		return nil
	}
	openBrowser = func(*env, string) error { t.Error("a mail link went to the system"); return nil }
	t.Cleanup(func() { showMailItem, openBrowser = before, beforeBrowser })
	call := func(path, body string) int {
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/%s", srv.port, path), strings.NewReader(body))
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := call("link", `{"what":"brain-mail:mail/a1.QXJi"}`); code != 200 {
		t.Fatalf("link: %d", code)
	}
	if code := call("link", `{"what":"brain-mail:mail/weg"}`); code != 422 {
		t.Fatalf("gone: %d", code)
	}
	if code := call("chat/source", `{"id":"ses_1","what":"brain-mail:termin/E1:U2"}`); code != 200 {
		t.Fatalf("source: %d", code)
	}
	if strings.Join(shown, "|") != "brain-mail:mail/a1.QXJi|brain-mail:mail/weg|brain-mail:termin/E1:U2" {
		t.Fatalf("shown %v", shown)
	}
}
