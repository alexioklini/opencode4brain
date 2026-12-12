package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const (
	calStatusMark = "authorizationStatusForEntityType($.EKEntityTypeEvent))"
	accessMark    = "function mail(ask)"
)

// pruefen on a Mac: Mail's local mailboxes are enough; with the fence nothing but Mail's answer.
func TestApplePruefenReadiness(t *testing.T) {
	cases := []struct {
		name, box, answer string
		ready             bool
		hint              string
	}{
		{"account", "", rec("1", "4", "0"), true, ""},
		{"only On My Mac", "", rec("0", "0", "2"), true, "Auf meinem Mac"},
		{"nothing at all", "", rec("0", "0", "0"), false, "kein Konto"},
		{"fence, mailbox not made yet", "Brain-Abnahme", rec("0", "0", "0"), true, ""},
		{"fence, mailbox there", "Brain-Abnahme", rec("0", "1", "0"), true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls []scriptCall
			run := scripted(&calls, withAnswers(map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: answer(c.answer)}))
			st, err := (&apple{run: run}).check(c.box)
			if err != nil || st.Bereit != c.ready || st.MailZugriff != "erlaubt" || st.KalenderZugriff != "erlaubt" {
				t.Fatalf("%+v %v", st, err)
			}
			if (c.hint == "") != (st.Hinweis == "") || !strings.Contains(st.Hinweis, c.hint) {
				t.Fatalf("hint %q, want %q", st.Hinweis, c.hint)
			}
		})
	}
}

// The calendar's status in pruefen: each of EventKit's five values, said plainly.
func TestApplePruefenCalendarStates(t *testing.T) {
	for code, want := range map[string]struct{ state, text string }{
		"0": {"nicht-gefragt", "fragt beim ersten Zugriff"},
		"1": {"gesperrt", "Vorgabe"},
		"2": {"abgelehnt", "Systemeinstellungen"},
		"4": {"nur-schreiben", "Vollzugriff"},
	} {
		var calls []scriptCall
		run := scripted(&calls, map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: answer(rec("1", "3", "0")), calStatusMark: answer(code)})
		st, err := (&apple{run: run}).Check()
		if err != nil || !st.Bereit || st.KalenderZugriff != want.state || !strings.Contains(st.Hinweis, want.text) {
			t.Fatalf("%s: %+v %v", code, st, err)
		}
	}
}

// A read of the calendar: refused without the dialog is told apart from refused by the user.
func TestAppleEventsRefusals(t *testing.T) {
	cases := []struct {
		name, answer, env, text string
	}{
		{"refused at once, no dialog", rec("STATUS", "0", "2", "40"), "", "ohne zu fragen"},
		{"stayed not asked", rec("STATUS", "0", "0", "30"), "", "nicht nach dem Kalender gefragt"},
		{"refused by the user before", rec("STATUS", "2", "2", "5"), "", "Systemeinstellungen"},
		{"refused after the dialog", rec("STATUS", "0", "2", "9000"), "", "Systemeinstellungen"},
		{"write only", rec("STATUS", "4", "4", "5"), "", "Vollzugriff"},
		{"no question allowed", rec("STATUS", "0", "0", "1"), "1", "fragt beim ersten Zugriff"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("BRAIN_MAIL_NICHT_FRAGEN", c.env)
			var calls []scriptCall
			s := &apple{run: fakeRunner(&calls, map[string]string{"eventsMatchingPredicate": c.answer}, nil)}
			_, err := s.Events(time.Now(), time.Now().Add(time.Hour), 5)
			f := asFailure(err)
			if f.Kind != "keine-berechtigung" || !strings.Contains(f.Text, c.text) {
				t.Fatalf("%s: %q", f.Kind, f.Text)
			}
			if want := map[string]string{"": "0", "1": "1"}[c.env]; calls[0].args[3] != want {
				t.Fatalf("do-not-ask %q", calls[0].args[3])
			}
		})
	}
}

func TestAppleAccess(t *testing.T) {
	cases := []struct {
		name, answer    string
		ask             bool
		mail, cal, hint string
	}{
		{"all allowed", rec("0", "3", "3", "5"), false, "erlaubt", "erlaubt", ""},
		{"nothing asked yet, only read", rec("-1744", "0", "0", "1"), false, "nicht-gefragt", "nicht-gefragt", ""},
		{"Mail not open", rec("-600", "3", "3", "1"), false, "unbekannt", "erlaubt", ""},
		{"asked and allowed", rec("0", "0", "3", "4200"), true, "erlaubt", "erlaubt", ""},
		{"asked, refused without a dialog", rec("-1744", "0", "2", "20"), true, "nicht-gefragt", "abgelehnt", "ohne zu fragen"},
		{"refused before", rec("-1743", "2", "2", "3"), true, "abgelehnt", "abgelehnt", "Automation"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls []scriptCall
			s := &apple{run: scripted(&calls, map[string]func([]string) (string, error){accessMark: answer(c.answer)})}
			a, err := s.Access(c.ask)
			if err != nil || !a.OK || !a.Noetig || a.Mail != c.mail || a.Kalender != c.cal {
				t.Fatalf("%+v %v", a, err)
			}
			if (c.hint == "") != (a.Hinweis == "") || !strings.Contains(a.Hinweis, c.hint) {
				t.Fatalf("hint %q, want %q", a.Hinweis, c.hint)
			}
			if calls[0].args[0] != boolArg(c.ask) {
				t.Fatalf("args %q", calls[0].args)
			}
		})
	}
	// the dialog still open after the time-out
	s := &apple{run: scripted(new([]scriptCall), map[string]func([]string) (string, error){accessMark: failing("timed out (-1712)")})}
	if a, err := s.Access(true); err != nil || a.Mail != "frage-offen" {
		t.Fatalf("%+v %v", a, err)
	}
}

// »zugriff« through main: on a source without system dialogs it says so; the fence lets it through.
func TestZugriffCommand(t *testing.T) {
	old := newSource
	defer func() { newSource = old }()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	grant(t, "setup", "", 2*time.Minute) // brain-setup's window (setup/mail_zugriff.go)
	newSource = func(c Config) (Source, error) { return &outlook{}, nil }
	var out bytes.Buffer
	if code := run([]string{"zugriff", "--ausgabe", "-"}, &out, &out); code != 0 {
		t.Fatalf("%d %s", code, out.String())
	}
	var a Access
	if json.Unmarshal(out.Bytes(), &a) != nil || !a.OK || a.Noetig {
		t.Fatalf("%s", out.String())
	}
	newSource = func(c Config) (Source, error) {
		return &apple{run: scripted(new([]scriptCall), map[string]func([]string) (string, error){accessMark: answer(rec("0", "3", "3", "1"))})}, nil
	}
	out.Reset()
	if code := run([]string{"zugriff", "--fragen", "--ausgabe", "-"}, &out, &out); code != 0 || !strings.Contains(out.String(), `"kalender":"erlaubt"`) {
		t.Fatalf("%d %s", code, out.String())
	}
}
