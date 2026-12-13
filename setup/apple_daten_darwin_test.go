//go:build darwin

package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeMailHome: a synthetic ~/Library/Mail in a temporary home (never the real one): an index
// made with the sqlite3 of macOS, a mailbox »On My Mac« Brain-Abnahme and an account's folder of
// the same name, each with one .emlx.
func fakeMailHome(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("no sqlite3")
	}
	home := t.TempDir()
	root := filepath.Join(home, "Library", "Mail", "V10")
	os.MkdirAll(filepath.Join(root, "MailData"), 0o700)
	sql := `CREATE TABLE messages (ROWID INTEGER PRIMARY KEY, sender INTEGER, subject INTEGER, date_received INTEGER, mailbox INTEGER, read INTEGER, flagged INTEGER, deleted INTEGER);
CREATE TABLE subjects (ROWID INTEGER PRIMARY KEY, subject TEXT);
CREATE TABLE addresses (ROWID INTEGER PRIMARY KEY, address TEXT, comment TEXT);
CREATE TABLE mailboxes (ROWID INTEGER PRIMARY KEY, url TEXT);
INSERT INTO mailboxes VALUES (1, 'local:///Brain-Abnahme'), (2, 'imap://ACCT-1/Brain-Abnahme'), (3, 'imap://ACCT-1/INBOX');
INSERT INTO addresses VALUES (1, 'test@abnahme.invalid', 'Test'), (2, 'echt@firma.example', 'Echt');
INSERT INTO subjects VALUES (1, '[ABN-MK] Testmail'), (2, '[ABN-MK] echte Mail'), (3, 'ohne Marke'), (4, 'Posteingang');
INSERT INTO messages VALUES (6, 1, 1, 1765357800, 1, 0, 0, 0), (7, 2, 2, 1765357800, 2, 0, 0, 0), (8, 1, 3, 1765357700, 1, 0, 0, 0), (9, 2, 4, 1765357600, 3, 1, 1, 0);`
	cmd := exec.Command("/usr/bin/sqlite3", filepath.Join(root, "MailData", "Envelope Index"))
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	emlx := func(dir string, nr int, raw string) {
		d := filepath.Join(root, dir, "STORE-1", "Data", "Messages")
		os.MkdirAll(d, 0o700)
		os.WriteFile(filepath.Join(d, fmt.Sprintf("%d.emlx", nr)), []byte(fmt.Sprintf("%d\n%s", len(raw), raw)), 0o600)
	}
	att := base64.StdEncoding.EncodeToString([]byte("Anhang-Inhalt"))
	emlx("Mailboxes/Brain-Abnahme.mbox", 6, "From: Test <test@abnahme.invalid>\r\nSubject: [ABN-MK] Testmail\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=X\r\n\r\n--X\r\nContent-Type: text/plain\r\n\r\nErfunden\r\n--X\r\nContent-Type: text/plain; name=a.txt\r\nContent-Disposition: attachment; filename=a.txt\r\nContent-Transfer-Encoding: base64\r\n\r\n"+att+"\r\n--X--\r\n")
	emlx("ACCT-1/Brain-Abnahme.mbox", 7, "From: echt@firma.example\r\nSubject: [ABN-MK] echte Mail\r\n\r\nGeheim\r\n")
	emlx("Mailboxes/Brain-Abnahme.mbox", 8, "From: test@abnahme.invalid\r\nSubject: ohne Marke\r\n\r\nx\r\n")
	return home
}

func dataEnv(t *testing.T) (*env, string) {
	e := capEnv(t)
	e.goos, e.base = "darwin", shortBase(t)
	e.home = fakeMailHome(t)
	allowScripts(t, e)
	stop := e.serveAppleZugriff()
	t.Cleanup(stop)
	return e, e.appleSocket()
}

func dataReq(kind string, body any) appleRequest {
	raw, _ := json.Marshal(body)
	return appleRequest{Freigabe: testRelease, Kind: kind, Data: raw, Timeout: 30}
}

// brain-mail's reads of Mail's data: over the socket, only with the release, answered from the
// index and the .emlx files in this process.
func TestAppleDataReadsMailData(t *testing.T) {
	e, sock := dataEnv(t)
	a, err := askSocket(t, sock, dataReq("mail-suchen", map[string]any{"ordner": "alle", "seit": 0, "max": 10}))
	var hits []struct {
		Konto, Ordner, Betreff string
		Nr                     int
	}
	json.Unmarshal([]byte(a.Stdout), &hits)
	if err != nil || a.Exit != 0 || len(hits) != 4 || hits[0].Nr == 9 || hits[3].Nr != 9 || hits[3].Konto != "ACCT-1" {
		t.Fatalf("%+v %v %+v", a, err, hits)
	}
	if a, _ = askSocket(t, sock, dataReq("mail-daten", map[string]any{})); a.Stdout != `{"zustand":"erlaubt"}` {
		t.Fatalf("%+v", a)
	}
	a, _ = askSocket(t, sock, dataReq("mail-lesen", map[string]any{"ref": map[string]any{"konto": "", "ordner": "Brain-Abnahme", "nr": 6}, "max_zeichen": 4000}))
	if a.Exit != 0 || !strings.Contains(a.Stdout, `"text":"Erfunden"`) || !strings.Contains(a.Stdout, `"name":"a.txt"`) {
		t.Fatalf("%+v", a)
	}
	a, _ = askSocket(t, sock, dataReq("mail-anhang", map[string]any{"ref": map[string]any{"konto": "", "ordner": "Brain-Abnahme", "nr": 6}, "nr": 1}))
	if a.Exit != 0 || !strings.Contains(a.Stdout, base64.StdEncoding.EncodeToString([]byte("Anhang-Inhalt"))) {
		t.Fatalf("%+v", a)
	}
	// without the release nothing is read; a kind that is not one of the fixed reads is refused
	req := dataReq("mail-suchen", map[string]any{"max": 1})
	req.Freigabe = ""
	if a, _ = askSocket(t, sock, req); a.Exit != 5 || a.Stdout != "" {
		t.Fatalf("without the release: %+v", a)
	}
	if a, _ = askSocket(t, sock, dataReq("datei-lesen", map[string]any{"pfad": "/etc/passwd"})); a.Exit != 2 || a.Stdout != "" {
		t.Fatalf("unknown kind: %+v", a)
	}
	// no Full Disk Access (the folder does not open), no Mail data: brain-mail takes its scripts
	mail := filepath.Join(e.home, "Library", "Mail")
	os.Chmod(mail, 0)
	a, _ = askSocket(t, sock, dataReq("mail-suchen", map[string]any{"max": 1}))
	b, _ := askSocket(t, sock, dataReq("mail-daten", map[string]any{}))
	os.Chmod(mail, 0o700)
	if a.Exit != dataNoAccess || b.Stdout != `{"zustand":"nicht-erlaubt"}` {
		t.Fatalf("%+v %+v", a, b)
	}
	os.RemoveAll(mail)
	if a, _ = askSocket(t, sock, dataReq("mail-ordner", map[string]any{})); a.Exit != dataUnreadable {
		t.Fatalf("%+v", a)
	}
}

// The test fence holds in the app as well: the mailbox »On My Mac« alone, marked mails alone –
// whatever the request asks for.
func TestAppleDataKeepsTheFence(t *testing.T) {
	e, sock := dataEnv(t)
	put(t, filepath.Join(e.configDir(), mailSkill, "abnahme.json"), `{"ordner":"Brain-Abnahme","marke":"ABN-MK"}`)
	a, _ := askSocket(t, sock, dataReq("mail-suchen", map[string]any{"seit": 0, "max": 10})) // no folder named: still only the fence's
	if a.Exit != 0 || !strings.Contains(a.Stdout, `"nr":6`) || strings.Contains(a.Stdout, `"nr":7`) || strings.Contains(a.Stdout, `"nr":8`) || strings.Contains(a.Stdout, `"nr":9`) {
		t.Fatalf("%+v", a)
	}
	if a, _ = askSocket(t, sock, dataReq("mail-suchen", map[string]any{"ordner": "alle", "seit": 0, "max": 10})); a.Exit != dataNotFound {
		t.Fatalf("%+v", a)
	}
	if a, _ = askSocket(t, sock, dataReq("mail-ordner", map[string]any{})); a.Exit != 0 || strings.Count(a.Stdout, `"name"`) != 1 || strings.Contains(a.Stdout, "ACCT") {
		t.Fatalf("%+v", a)
	}
	for _, ref := range []map[string]any{
		{"konto": "ACCT-1", "ordner": "Brain-Abnahme", "nr": 7}, // the account's folder of the same name
		{"konto": "", "ordner": "Brain-Abnahme", "nr": 7},       // its mail under the local name
		{"konto": "", "ordner": "Brain-Abnahme", "nr": 8},       // without the marker
		{"konto": "ACCT-1", "ordner": "INBOX", "nr": 9},
	} {
		if a, _ = askSocket(t, sock, dataReq("mail-lesen", map[string]any{"ref": ref, "max_zeichen": 4000})); a.Exit != dataNotFound || a.Stdout != "" {
			t.Errorf("%+v: %+v", ref, a)
		}
	}
	// appointments: the marked ones only
	old := eventKit
	t.Cleanup(func() { eventKit = old })
	eventKit.status = func() int { return 3 }
	eventKit.events = func(from, to int64) (string, bool) {
		return strings.Join([]string{
			strings.Join([]string{"e1", "1", "2", "0", "[ABN-MK] Test", "", "", "0", "0", "K", "0", ""}, "\x1f"),
			strings.Join([]string{"e2", "1", "2", "0", "Echter Termin", "", "", "0", "0", "K", "0", ""}, "\x1f"),
		}, "\x1e"), true
	}
	a, _ = askSocket(t, sock, dataReq("kalender-termine", map[string]any{"von_ms": 0, "bis_ms": 10}))
	if a.Exit != 0 || !strings.Contains(a.Stdout, "e1") || strings.Contains(a.Stdout, "e2") {
		t.Fatalf("%+v", a)
	}
}

// The calendar through EventKit in this process; without full access the status, and brain-mail's
// script asks macOS. The tests never touch the real calendar (eventKit is replaced).
func TestAppleDataCalendar(t *testing.T) {
	_, sock := dataEnv(t)
	old := eventKit
	t.Cleanup(func() { eventKit = old })
	var asked [2]int64
	eventKit.status = func() int { return 3 }
	eventKit.count = func() int { return 5 }
	eventKit.events = func(from, to int64) (string, bool) { asked = [2]int64{from, to}; return "rec", true }
	if a, _ := askSocket(t, sock, dataReq("kalender-status", map[string]any{})); a.Stdout != `{"kalender":5,"status":3}` {
		t.Fatalf("%+v", a)
	}
	if a, _ := askSocket(t, sock, dataReq("kalender-termine", map[string]any{"von_ms": 1000, "bis_ms": 2000})); a.Stdout != "rec" || asked != [2]int64{1000, 2000} {
		t.Fatalf("%+v %v", a, asked)
	}
	if a, _ := askSocket(t, sock, dataReq("kalender-termine", map[string]any{"von_ms": 2000, "bis_ms": 1000})); a.Exit != 2 {
		t.Fatalf("%+v", a)
	}
	eventKit.status = func() int { return 0 }
	eventKit.events = func(int64, int64) (string, bool) { return "", false }
	if a, _ := askSocket(t, sock, dataReq("kalender-termine", map[string]any{"von_ms": 1000, "bis_ms": 2000})); a.Exit != dataNoCalendar || a.Stderr != "0" {
		t.Fatalf("%+v", a)
	}
}

// An entry of an earlier build (ad hoc signed, before our certificate) lets the switch show »on«
// while macOS says no (the M2, 13.12.2026): »Einstellungen öffnen« forgets it first, and only then.
func TestMailDataSettingsForgetsAnOldEntryOnlyWithoutAccess(t *testing.T) {
	resets, opened := 0, ""
	oldReset, oldOpen := tccReset, openSettings
	tccReset = func() error { resets++; return nil }
	openSettings = func(_ *env, address string) error { opened = address; return nil }
	t.Cleanup(func() { tccReset, openSettings = oldReset, oldOpen })

	e := capEnv(t)
	e.goos = "darwin"
	e.home = t.TempDir()
	locked := filepath.Join(e.home, "Library", "Mail")
	os.MkdirAll(locked, 0o700)
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	if got := e.mailDataState(); got != "nicht-erlaubt" {
		t.Fatalf("state %q", got)
	}
	if err := e.mailDataSettings(); err != nil || resets != 1 || opened != fullDiskAccessSettings {
		t.Fatalf("err %v resets %d opened %q", err, resets, opened)
	}

	e.home = fakeMailHome(t)
	if err := e.mailDataSettings(); err != nil || resets != 1 {
		t.Fatalf("with access: err %v resets %d", err, resets)
	}
}
