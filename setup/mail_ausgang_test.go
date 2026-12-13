package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The event of the server half reaches the window only as it is meant: a chat and an id of the outbox.
func TestMailDraftEventIsPassedOn(t *testing.T) {
	n := parseMailEvent([]byte(`{"type":"rpc.opencode4brain.mail","data":{"sessionID":"ses_1","id":"a-0123456789abcdef"}}`))
	if n == nil || n.SessionID != "ses_1" || n.ID != "a-0123456789abcdef" {
		t.Fatalf("mail: %+v", n)
	}
	for _, bad := range []string{`{"type":"rpc.opencode4brain.mail","data":{"sessionID":"ses_1","id":"../x"}}`,
		`{"type":"rpc.opencode4brain.mail","data":{"id":"a-0123456789abcdef"}}`,
		`{"type":"rpc.opencode4brain.review","data":{"sessionID":"ses_1","id":"a-0123456789abcdef"}}`, `kaputt`} {
		if parseMailEvent([]byte(bad)) != nil {
			t.Errorf("taken: %s", bad)
		}
	}
}

// The window runs brain-mail (a stand-in here, never the real one) with its own release of the
// kind »fenster«: show, change through a file that is gone afterwards, send with the hash.
func TestMailOutboxRunsBrainMailWithTheWindowsRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	e := capEnv(t)
	program := e.brainMailProgram()
	log := filepath.Join(t.TempDir(), "calls.txt")
	put(t, program, `#!/bin/sh
echo "${BRAIN_MAIL_FREIGABE%%.*} $*" >> `+log+`
case "$2" in
  zeigen) echo '{"id":"a-0123456789abcdef","status":"wartet","hash":"h1","inhalt":{"art":"mail-neu"}}' ;;
  senden) [ "$5" = "h1" ] && echo '{"ok":true,"gesendet":true}' || { echo '{"ok":false,"fehler":"Der Entwurf wurde inzwischen geändert."}'; exit 2; } ;;
  aendern) sed 's/^/datei: /' "$5" >> `+log+`; echo '{"ok":true}' ;;
  *) echo '{"ok":true}' ;;
esac
`)
	os.Chmod(program, 0o755)
	call := func(req mailRequest) (map[string]any, error) {
		raw, _ := json.Marshal(req)
		return e.mailOutbox(raw)
	}
	if v, err := call(mailRequest{Action: "show", ID: "a-0123456789abcdef"}); err != nil || v["hash"] != "h1" {
		t.Fatalf("show %v %v", v, err)
	}
	if _, err := call(mailRequest{Action: "change", ID: "a-0123456789abcdef", Text: "Betreff: Neu\n\nText\n"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(mailRequest{Action: "send", ID: "a-0123456789abcdef", Hash: "h0"}); err == nil || !strings.Contains(err.Error(), "geändert") {
		t.Fatalf("send with an old hash: %v", err)
	}
	if _, err := call(mailRequest{Action: "send", ID: "a-0123456789abcdef", Hash: "h1"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []mailRequest{{Action: "show", ID: "../x"}, {Action: "rm", ID: "a-0123456789abcdef"}} {
		if _, err := call(bad); err == nil {
			t.Errorf("ran: %+v", bad)
		}
	}
	data, _ := os.ReadFile(log)
	var calls []string
	var file string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.HasPrefix(line, "datei: ") {
			file += strings.TrimPrefix(line, "datei: ") + "\n"
			continue
		}
		if !strings.HasPrefix(line, "fenster ausgang ") {
			t.Errorf("a call without the window's release: %q", line)
		}
		calls = append(calls, strings.Join(strings.Fields(line)[1:4], " "))
	}
	want := []string{"ausgang zeigen a-0123456789abcdef", "ausgang aendern a-0123456789abcdef", "ausgang zeigen a-0123456789abcdef",
		"ausgang senden a-0123456789abcdef", "ausgang senden a-0123456789abcdef"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %q", calls)
	}
	if file != "Betreff: Neu\n\nText\n" {
		t.Errorf("file %q", file)
	}
	// the file of the change is gone
	if matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "brain-mail-*.txt")); len(matches) > 0 {
		for _, m := range matches {
			if b, _ := os.ReadFile(m); strings.Contains(string(b), "Betreff: Neu") {
				t.Errorf("the changed draft stayed: %s", m)
			}
		}
	}
}
