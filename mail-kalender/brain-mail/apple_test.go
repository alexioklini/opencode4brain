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
	want := []string{"", "2026-12-1-30600", "muster", "", "", "1", "5", "0"}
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
	s = &apple{run: fakeRunner(&calls, map[string]string{"eventsMatchingPredicate": rec("STATUS", "2", "2", "3")}, nil)}
	if _, err := s.Events(start, start.Add(time.Hour), 10); asFailure(err).Kind != "keine-berechtigung" {
		t.Fatal(err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// scripted: answers by a marker in the script, each with its own function (or an error).
func scripted(calls *[]scriptCall, answers map[string]func(args []string) (string, error)) runner {
	return func(language, script string, args ...string) (string, error) {
		*calls = append(*calls, scriptCall{language, script, args})
		for marker, f := range answers {
			if strings.Contains(script, marker) {
				return f(args)
			}
		}
		return "", errors.New("unexpected script")
	}
}

func answer(out string) func([]string) (string, error) {
	return func([]string) (string, error) { return out, nil }
}

func failing(text string) func([]string) (string, error) {
	return func([]string) (string, error) { return "", errors.New(text) }
}

const (
	probeMark = "AEDeterminePermissionToAutomateTarget"
	checkMark = "with timeout of 20 seconds"
)

func calendarOK() map[string]func([]string) (string, error) {
	return map[string]func([]string) (string, error){"authorizationStatusForEntityType($.EKEntityTypeEvent))": answer("3"), "calendarsForEntityType": answer("2")}
}

func withAnswers(extra map[string]func([]string) (string, error)) map[string]func([]string) (string, error) {
	m := calendarOK()
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestApplePruefenAsksMacOSFirstThenMail(t *testing.T) {
	var calls []scriptCall
	run := scripted(&calls, withAnswers(map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: answer(rec("2", "31"))}))
	st, err := (&apple{run: run}).Check()
	if err != nil || !st.Bereit || st.Konten != 2 || st.Ordner != 31 || st.Kalender != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	if !strings.Contains(calls[0].script, probeMark) || calls[0].args[0] != "1" || !strings.Contains(calls[1].script, checkMark) || calls[1].args[0] != "" {
		t.Fatalf("calls %+v", calls)
	}
}

// The test fence: pruefen asks only whether the mailbox »On My Mac« is there.
func TestApplePruefenWithFenceNamesOnlyTheTestMailbox(t *testing.T) {
	var calls []scriptCall
	run := scripted(&calls, withAnswers(map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: answer(rec("1", "1"))}))
	f := &fenced{src: &apple{run: run}, f: fence{Ordner: "Brain-Abnahme", Marke: "ABN-MK"}}
	st, err := f.Check()
	if err != nil || !st.Bereit || st.Abnahme == "" {
		t.Fatalf("%+v %v", st, err)
	}
	for _, c := range calls {
		if strings.Contains(c.script, checkMark) && (len(c.args) != 1 || c.args[0] != "Brain-Abnahme") {
			t.Fatalf("check args %q", c.args)
		}
		if strings.Contains(c.script, "count of messages of mb") {
			t.Fatal("pruefen with the fence went through the mailboxes")
		}
	}
}

func TestAppleFenceSearchAndFoldersStayInTheLocalMailbox(t *testing.T) {
	var calls []scriptCall
	run := scripted(&calls, map[string]func([]string) (string, error){
		"set maxHits": answer(rec("", "Brain-Abnahme", "12", "2031-3-10-36000", "Greta Sandvik <greta@example.com>", "Angebot [ABN-MK]", "true")),
		"if not (exists mailbox boxName) then return": answer(rec("Brain-Abnahme", "4")),
	})
	f := &fenced{src: &apple{run: run}, f: fence{Ordner: "Brain-Abnahme", Marke: "ABN-MK"}}
	list, err := f.SearchMail(MailQuery{Max: 5})
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if a := calls[0].args; a[0] != "Brain-Abnahme" || a[7] != "1" {
		t.Fatalf("search args %q", a)
	}
	folders, err := f.Folders()
	if err != nil || len(folders) != 1 || folders[0].Anzahl != 4 || folders[0].Konto != "" {
		t.Fatalf("%+v %v", folders, err)
	}
	for _, c := range calls {
		if strings.Contains(c.script, "repeat with a in every account") && !strings.Contains(c.script, "set maxHits") {
			t.Fatal("the fence listed the mailboxes of the accounts")
		}
	}
	// without the fence a named folder is looked for in the accounts too
	calls = nil
	if _, err := (&apple{run: run}).SearchMail(MailQuery{Ordner: "Brain-Abnahme", Max: 5}); err != nil || calls[0].args[7] != "0" {
		t.Fatalf("%v %q", err, calls[0].args)
	}
}

func TestApplePruefenTellsWhatHolds(t *testing.T) {
	cases := []struct {
		name   string
		answer map[string]func([]string) (string, error)
		env    string
		kind   string
		text   string
		mailEv bool // an Apple event went to Mail
	}{
		{"refused", map[string]func([]string) (string, error){probeMark: answer("-1743")}, "", "keine-berechtigung", "nicht erlaubt", false},
		{"not asked, no question allowed", map[string]func([]string) (string, error){probeMark: answer("-1744")}, "1", "keine-berechtigung", "fragt beim nächsten", false},
		{"asked, still undecided", map[string]func([]string) (string, error){probeMark: answer("-1744")}, "", "keine-berechtigung", "»Zugriff erlauben«", false},
		{"question open", map[string]func([]string) (string, error){probeMark: failing("timed out (-1712)")}, "", "keine-berechtigung", "»Erlauben«", false},
		{"Mail does not start", map[string]func([]string) (string, error){probeMark: answer("NOSTART")}, "", "nicht-erreichbar", "startet nicht", false},
		{"Mail waits for a window", map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: failing("execution error: Mail got an error: AppleEvent timed out. (-1712)")}, "", "nicht-erreichbar", "Fenster", true},
		{"no probe on this macOS", map[string]func([]string) (string, error){probeMark: failing("Error: ReferenceError (-2700)"), checkMark: answer(rec("1", "3"))}, "", "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("BRAIN_MAIL_NICHT_FRAGEN", c.env)
			var calls []scriptCall
			_, err := (&apple{run: scripted(&calls, withAnswers(c.answer))}).Check()
			mailEv := false
			for _, call := range calls {
				mailEv = mailEv || strings.Contains(call.script, checkMark)
			}
			if mailEv != c.mailEv {
				t.Fatalf("Apple event to Mail: %v, want %v", mailEv, c.mailEv)
			}
			if c.kind == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			f := asFailure(err)
			if f.Kind != c.kind || !strings.Contains(f.Text, c.text) {
				t.Fatalf("%s: %q", f.Kind, f.Text)
			}
		})
	}
}

// A search that runs out of time: macOS still waiting for the user is told apart from Mail.
func TestAppleSearchTimeoutTellsWhichWaits(t *testing.T) {
	for probe, kind := range map[string]string{"-1744": "keine-berechtigung", "0": "nicht-erreichbar"} {
		var calls []scriptCall
		run := scripted(&calls, map[string]func([]string) (string, error){"set maxHits": failing("AppleEvent timed out. (-1712)"), probeMark: answer(probe)})
		_, err := (&apple{run: run}).SearchMail(MailQuery{Max: 5})
		if asFailure(err).Kind != kind {
			t.Fatalf("probe %s: %v", probe, err)
		}
		if len(calls) != 2 || calls[1].args[0] != "0" {
			t.Fatalf("the probe after a time-out must not ask: %+v", calls)
		}
	}
}

func TestAppleDateRoundTrip(t *testing.T) {
	d := time.Date(2026, 3, 29, 13, 45, 7, 0, time.Local)
	if got := appleDate(dayArg(d)); !got.Equal(d) {
		t.Fatalf("%s → %s", dayArg(d), got)
	}
}
