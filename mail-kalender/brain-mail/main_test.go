package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSource: invented mails and appointments; records the queries.
type fakeSource struct {
	queries []MailQuery
	people  []string
	err     error
}

func (f *fakeSource) Name() string { return "test" }
func (f *fakeSource) Check() (Status, error) {
	return Status{Quelle: "test", Bereit: true, Konten: 1}, f.err
}
func (f *fakeSource) Folders() ([]Folder, error) {
	return []Folder{{Name: "Posteingang", Anzahl: 3}}, f.err
}
func (f *fakeSource) SearchMail(q MailQuery) ([]MailItem, error) {
	f.queries = append(f.queries, q)
	return []MailItem{{ID: "x1", Datum: "2026-12-10T09:00:00+01:00", Von: "Erika Muster <erika@example.com>", Betreff: "Angebot"}}, f.err
}
func (f *fakeSource) ReadMail(id string, max int) (MailMessage, error) {
	text, cutOff := cut(strings.Repeat("Erfundener Text. ", 100), max)
	return MailMessage{ID: id, Text: text, Gekuerzt: cutOff}, f.err
}
func (f *fakeSource) SaveAttachment(id string, nr int, dir string) (string, error) {
	return filepath.Join(dir, "a.pdf"), f.err
}
func (f *fakeSource) Events(from, to time.Time, max int) ([]Event, error) { return nil, f.err }
func (f *fakeSource) FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error) {
	f.people = people
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	return map[string][]Busy{
		"ich":                 {{clockOn(day, 8*time.Hour), clockOn(day, 12*time.Hour)}},
		"kollege@example.com": {{clockOn(day, 13*time.Hour), clockOn(day, 16*time.Hour)}},
	}, f.err
}

func withFake(t *testing.T, f *fakeSource) string {
	t.Helper()
	old, oldNow := newSource, now
	newSource = func(Config) (Source, error) { return f, nil }
	now = func() time.Time { return time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local) } // a Monday
	t.Cleanup(func() { newSource, now = old, oldNow })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("BRAIN_MAIL_AUSGABE", dir)
	grant(t, "chat", "ses_test", 5*time.Minute) // the skill is on in the chat (freigabe.go)
	return dir
}

func runCLI(t *testing.T, args ...string) (map[string]any, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	var line map[string]any
	if json.Unmarshal(out.Bytes(), &line) == nil {
		return line, code
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("not JSON: %q", out.String())
	}
	return line, code
}

func TestSearchWritesFileAndPrintsOnlyPath(t *testing.T) {
	f := &fakeSource{}
	dir := withFake(t, f)
	line, code := runCLI(t, "mail", "suchen", "--von", "muster", "--max", "500")
	if code != 0 || line["ok"] != true || line["anzahl"].(float64) != 1 {
		t.Fatalf("line %v code %d", line, code)
	}
	path := line["datei"].(string)
	if filepath.Dir(path) != dir {
		t.Fatalf("file %s not in %s", path, dir)
	}
	if _, has := line["treffer"]; has {
		t.Fatal("content on stdout")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v %v", info, err)
	}
	var data map[string]any
	raw, _ := os.ReadFile(path)
	_ = json.Unmarshal(raw, &data)
	if len(data["treffer"].([]any)) != 1 {
		t.Fatalf("data %s", raw)
	}
	// the address as written, not as \u003c…\u003e (a model took that for part of the address)
	if !strings.Contains(string(raw), "<erika@example.com>") || strings.Contains(string(raw), `\u003c`) {
		t.Fatalf("address escaped: %s", raw)
	}
	q := f.queries[0]
	if q.Max != 100 || q.Von != "muster" || q.Seit.IsZero() || q.Seit.After(now().AddDate(0, 0, -29)) {
		t.Fatalf("query %+v (max capped at 100, 30 days by default)", q)
	}
}

func TestOldResultsAreRemoved(t *testing.T) {
	dir := withFake(t, &fakeSource{})
	old := filepath.Join(dir, "alt-suchen.json")
	_ = os.WriteFile(old, []byte("{}"), 0o600)
	past := now().Add(-48 * time.Hour) // the test clock (withFake), not the real one
	_ = os.Chtimes(old, past, past)
	runCLI(t, "mail", "ordner")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a result older than a day stays")
	}
}

func TestReadFlagsAfterID(t *testing.T) {
	withFake(t, &fakeSource{})
	line, code := runCLI(t, "mail", "lesen", "x1", "--max-zeichen", "300", "--ausgabe", "-")
	if code != 0 || line["gekuerzt"] != true || len([]rune(line["text"].(string))) > 302 {
		t.Fatalf("line %v", line)
	}
}

func TestSeveralMailsInOneStep(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	line, code := runCLI(t, "mail", "lesen", "x1", "x2", "x3", "--max-zeichen", "300", "--ausgabe", "-")
	if mails, _ := line["mails"].([]any); code != 0 || len(mails) != 3 || mails[1].(map[string]any)["id"] != "x2" {
		t.Fatalf("three mails: %d %v", code, line)
	}
	line, code = runCLI(t, "mail", "suchen", "--ungelesen", "--mit-text", "--ausgabe", "-")
	if mails, _ := line["mails"].([]any); code != 0 || len(mails) != 1 || mails[0].(map[string]any)["text"] == "" || line["treffer"] != nil {
		t.Fatalf("search with texts: %d %v", code, line)
	}
	many := []string{"mail", "lesen"}
	for i := 0; i <= maxAtOnce; i++ {
		many = append(many, "x")
	}
	if _, code := runCLI(t, many...); code == 0 {
		t.Fatal("more than the limit")
	}
	f.err = fail("nicht-gefunden", "Diese Mail gibt es nicht.")
	if res, code := runCLI(t, "mail", "lesen", "x1", "x2"); code == 0 || res["fehler"] != "Diese Mail gibt es nicht." {
		t.Fatalf("none readable is an error: %v", res)
	}
}

func TestFreeCombinesPeople(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	line, code := runCLI(t, "kalender", "frei", "--personen", "Kollege@Example.com, unbekannt@example.com", "--dauer", "60",
		"--von", "heute", "--bis", "heute", "--ausgabe", "-")
	if code != 0 {
		t.Fatalf("code %d %v", code, line)
	}
	free := line["frei"].([]any)
	if len(free) != 2 { // 12–13 and 16–17
		t.Fatalf("free %v", free)
	}
	if strings.Join(f.people, ",") != "kollege@example.com,unbekannt@example.com" {
		t.Fatalf("people %v", f.people)
	}
	if u := line["ohne_angaben"].([]any); len(u) != 1 || u[0] != "unbekannt@example.com" {
		t.Fatalf("unknown %v", u)
	}
}

func TestErrorsAreOneGermanLine(t *testing.T) {
	withFake(t, &fakeSource{err: fail("nicht-erreichbar", "Outlook läuft nicht.")})
	line, code := runCLI(t, "mail", "ordner")
	if code != 3 || line["ok"] != false || line["art"] != "nicht-erreichbar" || line["fehler"] != "Outlook läuft nicht." {
		t.Fatalf("line %v code %d", line, code)
	}
	line, code = runCLI(t, "mail", "suchen", "--seit", "letzten Montag")
	if code != 2 || line["art"] != "eingabe" {
		t.Fatalf("code %d", code)
	}
	line, code = runCLI(t, "mail", "senden")
	if code != 2 || !strings.Contains(line["fehler"].(string), "Unbekannter Befehl") {
		t.Fatalf("no sending: %v", line)
	}
}

func TestSelfTestShowsNoContent(t *testing.T) {
	withFake(t, &fakeSource{})
	var out, errOut bytes.Buffer
	if code := run([]string{"selbsttest", "--personen", "kollege@example.com"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d", code)
	}
	for _, word := range []string{"Erika", "Angebot", "Erfundener", "example.com", "Posteingang"} {
		if strings.Contains(out.String(), word) {
			t.Fatalf("self-test shows %q: %s", word, out.String())
		}
	}
}

func TestFreeSlots(t *testing.T) {
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.Local) // Friday
	busy := [][]Busy{{{clockOn(day, 9*time.Hour), clockOn(day, 10*time.Hour)}}, {{clockOn(day, 9*time.Hour+30*time.Minute), clockOn(day, 11*time.Hour)}}}
	got := freeSlots(busy, day, day.AddDate(0, 0, 3), 30*time.Minute, 8*time.Hour, 12*time.Hour, 10)
	if len(got) != 2 || got[0].Beginn.Hour() != 8 || got[0].Ende.Hour() != 9 || got[1].Beginn.Hour() != 11 || got[1].Ende.Hour() != 12 {
		t.Fatalf("got %+v (weekend skipped)", got)
	}
}

// --bis names the last day: kalender termine --von 2031-03-11 --bis 2031-03-12 asks for the 11th and the 12th.
func TestEventsSpanIncludesLastDay(t *testing.T) {
	a, _ := parseArgs([]string{"--von", "2031-03-11", "--bis", "2031-03-12"})
	from, to, err := span(a, 7)
	if err != nil || !from.Equal(time.Date(2031, 3, 11, 0, 0, 0, 0, time.Local)) || !to.Equal(time.Date(2031, 3, 13, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("%v – %v %v", from, to, err)
	}
}

func TestParseDay(t *testing.T) {
	ref := time.Date(2026, 12, 14, 15, 0, 0, 0, time.Local)
	for in, want := range map[string]string{"heute": "2026-12-14", "-7d": "2026-12-07", "+14d": "2026-12-28", "2026-01-05": "2026-01-05", "05.01.2026": "2026-01-05"} {
		got, err := parseDay(in, ref)
		if err != nil || got.Format("2006-01-02") != want {
			t.Errorf("%s → %v %v", in, got, err)
		}
	}
}
