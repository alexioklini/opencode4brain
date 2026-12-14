package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// showFake: a source that records what it was asked to show.
type showFake struct {
	fakeSource
	shown []string
}

func (f *showFake) ShowMail(id string) error  { f.shown = append(f.shown, "mail "+id); return nil }
func (f *showFake) ShowEvent(id string) error { f.shown = append(f.shown, "kalender "+id); return nil }

func withOpened(t *testing.T) *[]string {
	t.Helper()
	var opened []string
	old := openURL
	openURL = func(link string) error { opened = append(opened, link); return nil }
	t.Cleanup(func() { openURL = old })
	return &opened
}

func TestShowFromTheChatAndTheWindow(t *testing.T) {
	f := &showFake{}
	withFake(t, &f.fakeSource)
	old := newSource
	newSource = func(Config) (Source, error) { return f, nil }
	t.Cleanup(func() { newSource = old })
	if res, code := runCLI(t, "mail", "zeigen", "abc", "--ausgabe", "-"); code != 0 || res["geoeffnet"] != "mail" {
		t.Fatalf("chat: %d %v", code, res)
	}
	// a click in Brain Agent's window: the release »fenster« – it shows, it does not read
	grant(t, "fenster", "", 2*time.Minute)
	if res, code := runCLI(t, "kalender", "zeigen", "ev1", "--ausgabe", "-"); code != 0 || res["geoeffnet"] != "kalender" {
		t.Fatalf("window: %d %v", code, res)
	}
	refusedOff(t, "the window reads no mail", "mail", "lesen", "abc")
	if strings.Join(f.shown, "|") != "mail abc|kalender ev1" {
		t.Fatalf("shown %v", f.shown)
	}
	// brain-setup's own release opens nothing
	grant(t, "setup", "", 2*time.Minute)
	refusedOff(t, "setup shows nothing", "mail", "zeigen", "abc")
}

func TestShowWithoutAWay(t *testing.T) {
	withFake(t, &fakeSource{})
	res, code := runCLI(t, "mail", "zeigen", "abc", "--ausgabe", "-")
	if code == 0 || res["art"] != "nicht-moeglich" {
		t.Fatalf("%d %v", code, res)
	}
}

func TestAppleShowMailByMessageID(t *testing.T) {
	opened := withOpened(t)
	id := appleID("Arbeit", "INBOX", 4711)
	// with »Mail-Daten lesen«: Brain Setup gives the header
	var asked []string
	s := &apple{data: func(kind string, body any) (string, error) {
		asked = append(asked, kind)
		return `{"betreff":"x","kennung":"<abc+1@mail.example.com>"}`, nil
	}}
	if err := s.ShowMail(id); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 || (*opened)[0] != "message://%3Cabc+1@mail.example.com%3E" || asked[0] != "mail-lesen" {
		t.Fatalf("opened %v asked %v", *opened, asked)
	}
	// an older Brain Setup gives none: Mail itself is asked for the Message-ID
	var calls []scriptCall
	s = &apple{data: func(string, any) (string, error) { return `{"betreff":"x"}`, nil },
		run: fakeRunner(&calls, map[string]string{"message id of": "<x@y>"}, nil)}
	if err := s.ShowMail(id); err != nil {
		t.Fatal(err)
	}
	// (the first call: Mail asked to open it, failing here)
	if len(calls) != 2 || strings.Join(calls[1].args, "|") != "Arbeit|INBOX|4711" || (*opened)[1] != "message://%3Cx@y%3E" {
		t.Fatalf("calls %+v opened %v", calls, *opened)
	}
	// not an Apple id
	if err := s.ShowMail("g1.abc"); asFailure(err).Kind != "eingabe" {
		t.Fatal(err)
	}
}

// Mail opens the message itself (its own window); message:// only when that script fails.
func TestAppleShowMailOpensTheMessageInMail(t *testing.T) {
	opened := withOpened(t)
	var calls []scriptCall
	s := &apple{run: fakeRunner(&calls, map[string]string{"open m": "geoeffnet"}, nil)}
	if err := s.ShowMail(appleID("", "Brain-Abnahme", 51525)); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || strings.Join(calls[0].args, "|") != "|Brain-Abnahme|51525" || len(*opened) != 0 {
		t.Fatalf("calls %+v opened %v", calls, *opened)
	}
	// the script fails: the Message-ID from »Mail-Daten lesen«, message://
	calls = nil
	s = &apple{run: fakeRunner(&calls, nil, errors.New("Mail got an error: Can't get message")),
		data: func(string, any) (string, error) { return `{"kennung":"<k@x>"}`, nil }}
	if err := s.ShowMail(appleID("", "Brain-Abnahme", 51525)); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 || (*opened)[0] != "message://%3Ck@x%3E" {
		t.Fatalf("opened %v", *opened)
	}
}

func TestAppleShowEvent(t *testing.T) {
	opened := withOpened(t)
	s := &apple{}
	if err := s.ShowEvent("6C1E-77:AB/CD"); err != nil {
		t.Fatal(err)
	}
	if (*opened)[0] != "ical://ekevent/6C1E-77:AB%2FCD?method=show&options=more" {
		t.Fatalf("opened %v", *opened)
	}
	if err := s.ShowEvent(appleID("", "INBOX", 1)); asFailure(err).Kind != "eingabe" {
		t.Fatal(err)
	}
}

// fakeDispatch: an Outlook item that records its calls.
type fakeDispatch struct{ calls *[]string }

func (d fakeDispatch) Get(name string, args ...any) (any, error) {
	*d.calls = append(*d.calls, name)
	if name == "GetInspector" {
		return fakeDispatch{d.calls}, nil
	}
	return nil, errors.New("none")
}
func (d fakeDispatch) Call(name string, args ...any) (any, error) {
	*d.calls = append(*d.calls, name)
	if name == "GetItemFromID" {
		return fakeDispatch{d.calls}, nil
	}
	return nil, nil
}
func (d fakeDispatch) Release() {}

func TestOutlookShowDisplaysTheItem(t *testing.T) {
	var calls []string
	s := &outlook{ns: fakeDispatch{&calls}}
	if err := s.ShowMail(strings.Repeat("0A", 35)); err != nil {
		t.Fatal(err)
	}
	var front []string
	old := bringToFront
	bringToFront = func(subject string) { front = append(front, subject) }
	t.Cleanup(func() { bringToFront = old })
	if err := s.ShowMail(strings.Repeat("0B", 35)); err != nil {
		t.Fatal(err)
	}
	// then its window in front of Brain Agent (by the subject of the item)
	if strings.Join(calls, ",") != "GetItemFromID,Display,GetInspector,Activate,Subject,GetItemFromID,Display,GetInspector,Activate,Subject" || len(front) != 1 {
		t.Fatalf("calls %v", calls)
	}
	if err := s.ShowEvent("a1.xyz"); asFailure(err).Kind != "eingabe" {
		t.Fatal(err)
	}
}

// The test fence: only the invented items are shown.
func TestFencedShowOnlyMarked(t *testing.T) {
	inner := &showFake{}
	s := &fenced{src: inner, f: fence{Marke: "[ABNAHME]", Ordner: "Abnahme"}}
	if err := s.ShowMail("x1"); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatalf("unmarked mail shown: %v", err)
	}
	if err := s.ShowEvent("ev1"); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatalf("unknown event shown: %v", err)
	}
	if len(inner.shown) != 0 {
		t.Fatal(inner.shown)
	}
}

// yearsFake: one marked appointment years ahead; it answers only a span of at most four years (EventKit).
type yearsFake struct {
	showFake
	at time.Time
}

func (f *yearsFake) Events(from, to time.Time, max int) ([]Event, error) {
	if to.Sub(from) > 4*366*24*time.Hour {
		return nil, errors.New("span too long")
	}
	if f.at.Before(from) || !f.at.Before(to) {
		return nil, nil
	}
	return []Event{{ID: "ev-2031", Betreff: "Kreditausschuss [ABNAHME]", Beginn: f.at.Format("2006-01-02T15:04")}}, nil
}

// The invented appointments lie years ahead (March 2031): the fence finds and shows them (beta 145).
func TestFencedShowsAnAppointmentYearsAhead(t *testing.T) {
	inner := &yearsFake{at: now().AddDate(5, 0, 0)}
	s := &fenced{src: inner, f: fence{Marke: "[ABNAHME]", Ordner: "Abnahme"}}
	if err := s.ShowEvent("ev-2031"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(inner.shown, ",") != "kalender ev-2031" {
		t.Fatal(inner.shown)
	}
}
