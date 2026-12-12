package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

type scriptCall struct {
	language, script string
	args             []string
}

// fakeRunner answers by the script it is given.
func fakeRunner(calls *[]scriptCall, answers map[string]string, failWith error) runner {
	return func(language, script string, args ...string) (string, error) {
		*calls = append(*calls, scriptCall{language, script, args})
		if failWith != nil {
			return "", failWith
		}
		for marker, out := range answers {
			if strings.Contains(script, marker) {
				return out, nil
			}
		}
		return "", errors.New("unexpected script")
	}
}

func rec(fields ...string) string { return strings.Join(fields, fieldSep) }

func TestAppleSearchPassesFiltersAndParses(t *testing.T) {
	var calls []scriptCall
	out := strings.Join([]string{
		rec("Arbeit", "INBOX", "4711", "2026-12-10-32400", "Erika Muster <erika@example.com>", "Angebot Musterbau", "true"),
		rec("Arbeit", "INBOX", "4710", "2026-12-09-3600", "Max Beispiel <max@example.org>", "Rückfrage", "false"),
	}, recordSep)
	s := &apple{run: fakeRunner(&calls, map[string]string{"set maxHits": out}, nil)}
	q := MailQuery{Von: "muster", Seit: time.Date(2026, 12, 1, 8, 30, 0, 0, time.Local), Max: 5, Ungelesen: true}
	list, err := s.SearchMail(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].language != "AppleScript" {
		t.Fatalf("calls %+v", calls)
	}
	want := []string{"", "2026-12-1-30600", "muster", "", "", "1", "5"}
	if strings.Join(calls[0].args, "|") != strings.Join(want, "|") {
		t.Fatalf("args %q", calls[0].args)
	}
	if len(list) != 2 || list[0].Betreff != "Angebot Musterbau" || !list[0].Ungelesen || list[1].Ungelesen {
		t.Fatalf("list %+v", list)
	}
	if !strings.HasPrefix(list[0].Datum, "2026-12-10T09:00:00") {
		t.Fatalf("date %s", list[0].Datum)
	}
	acct, box, id, err := parseAppleID(list[0].ID)
	if err != nil || acct != "Arbeit" || box != "INBOX" || id != 4711 {
		t.Fatalf("id %s → %s %s %d %v", list[0].ID, acct, box, id, err)
	}
}

func TestAppleSearchUnknownFolder(t *testing.T) {
	var calls []scriptCall
	s := &apple{run: fakeRunner(&calls, map[string]string{"set maxHits": "NOBOX"}, nil)}
	_, err := s.SearchMail(MailQuery{Ordner: "Gibtsnicht", Max: 5, Seit: time.Now()})
	if asFailure(err).Kind != "nicht-gefunden" {
		t.Fatal(err)
	}
}

func TestAppleReadMessage(t *testing.T) {
	var calls []scriptCall
	body := "Sehr geehrte Frau Muster,\r\r\r\rerfundener Inhalt " + strings.Repeat("x", 500)
	out := rec("2026-12-10-32400", "Max Beispiel <max@example.org>", "Rückfrage", "erika@example.com,team@example.com", "",
		"Angebot.pdf|1200"+"\x1d"+"Bild.png|300", "620", body)
	s := &apple{run: fakeRunner(&calls, map[string]string{"set withText": out}, nil)}
	id := appleID("Arbeit", "INBOX", 4710)
	m, err := s.ReadMail(id, 200)
	if err != nil {
		t.Fatal(err)
	}
	if calls[0].args[0] != "Arbeit" || calls[0].args[2] != "4710" || calls[0].args[4] != "200" {
		t.Fatalf("args %q", calls[0].args)
	}
	if !m.Gekuerzt || m.Zeichen != 620 || len(m.An) != 2 || len(m.Anhaenge) != 2 || m.Anhaenge[1].Nr != 2 || m.Anhaenge[0].Groesse != 1200 {
		t.Fatalf("got %+v", m)
	}
	if !strings.HasPrefix(m.Text, "Sehr geehrte Frau Muster,\n\nerfundener") || len([]rune(m.Text)) > 205 {
		t.Fatalf("text %q", m.Text)
	}
}

func TestAppleFailures(t *testing.T) {
	cases := map[string]string{
		"execution error: Not authorized to send Apple events to Mail. (-1743)": "keine-berechtigung",
		"execution error: AppleEvent timed out. (-1712)":                        "nicht-erreichbar",
		"execution error: Can’t get mailbox \"X\". (-1728)":                     "nicht-gefunden",
	}
	for text, kind := range cases {
		var calls []scriptCall
		s := &apple{run: fakeRunner(&calls, nil, errors.New(text))}
		_, err := s.Folders()
		if got := asFailure(err).Kind; got != kind {
			t.Errorf("%s: %s, want %s", text, got, kind)
		}
	}
}

func TestAppleEventsAndDenied(t *testing.T) {
	var calls []scriptCall
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)
	out := rec("E1", itoa(start.UnixMilli()), itoa(start.Add(time.Hour).UnixMilli()), "0", "Kreditausschuss", "Raum 1", "Erika Muster", "3", "0", "Arbeit", "1")
	s := &apple{run: fakeRunner(&calls, map[string]string{"eventsMatchingPredicate": out}, nil)}
	list, err := s.Events(start.Add(-time.Hour), start.Add(24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if calls[0].language != "JavaScript" || len(list) != 1 || list[0].Teilnehmer != 3 || !list[0].Serie || list[0].Status != "beschäftigt" {
		t.Fatalf("got %+v", list)
	}
	fb, err := s.FreeBusy(nil, start.Add(-time.Hour), start.Add(24*time.Hour))
	if err != nil || len(fb["ich"]) != 1 {
		t.Fatalf("free/busy %+v %v", fb, err)
	}
	if _, err := s.FreeBusy([]string{"kollege@example.com"}, start, start.Add(time.Hour)); asFailure(err).Kind != "nicht-moeglich" {
		t.Fatalf("others on a Mac: %v", err)
	}
	s = &apple{run: fakeRunner(&calls, map[string]string{"eventsMatchingPredicate": "DENIED"}, nil)}
	if _, err := s.Events(start, start.Add(time.Hour), 10); asFailure(err).Kind != "keine-berechtigung" {
		t.Fatal(err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestAppleDateRoundTrip(t *testing.T) {
	d := time.Date(2026, 3, 29, 13, 45, 7, 0, time.Local)
	if got := appleDate(dayArg(d)); !got.Equal(d) {
		t.Fatalf("%s → %s", dayArg(d), got)
	}
}
