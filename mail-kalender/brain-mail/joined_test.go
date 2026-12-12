package main

import (
	"reflect"
	"testing"
	"time"
)

func TestSplitJoined(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"kalender termine --von 2031-03-11 --bis 2031-03-12"}, []string{"kalender", "termine", "--von", "2031-03-11", "--bis", "2031-03-12"}},
		{[]string{`mail suchen --text "Angebot Mai" --max 5`}, []string{"mail", "suchen", "--text", "Angebot Mai", "--max", "5"}},
		{[]string{`mail suchen --betreff 'Mo''s Plan'`}, []string{"mail", "suchen", "--betreff", "Mos Plan"}},
		{[]string{`mail suchen --text "sag \"ja\""`}, []string{"mail", "suchen", "--text", `sag "ja"`}},
		{[]string{`mail suchen --text ""`}, []string{"mail", "suchen", "--text", ""}},
		{[]string{"brain-mail kalender termine"}, []string{"kalender", "termine"}},
		{[]string{"Brain-Mail.exe  mail\tordner "}, []string{"mail", "ordner"}},
		{[]string{`mail anhang x1 --nr 1 --ziel C:\Users\a\Ergebnisse`}, []string{"mail", "anhang", "x1", "--nr", "1", "--ziel", `C:\Users\a\Ergebnisse`}},
		// left as they are
		{[]string{"kalender", "termine"}, []string{"kalender", "termine"}},
		{[]string{"kalender"}, []string{"kalender"}},
		{[]string{"rm -rf /"}, []string{"rm -rf /"}},
		{[]string{"brain-mail"}, []string{"brain-mail"}},
		{[]string{"brain-mail rm x"}, []string{"brain-mail rm x"}},
		{[]string{`mail suchen --text "offen`}, []string{`mail suchen --text "offen`}},
		{[]string{"mail suchen", "--text", "x"}, []string{"mail suchen", "--text", "x"}},
		{nil, nil},
	}
	for _, c := range cases {
		if got := splitJoined(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitJoined(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Canto 4 on beta 119: `brain-mail "kalender termine --von … --bis …"` works like separate words.
func TestJoinedArgumentRuns(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	line, code := runCLI(t, `mail suchen --von muster --max 5`)
	if code != 0 || line["ok"] != true || len(f.queries) != 1 || f.queries[0].Von != "muster" || f.queries[0].Max != 5 {
		t.Fatalf("line %v code %d queries %+v", line, code, f.queries)
	}
	if line, code := runCLI(t, "brain-mail kalender termine --von 2026-12-15 --bis 2026-12-16"); code != 0 || line["ok"] != true {
		t.Fatalf("termine: line %v code %d", line, code)
	}
}

// Joining changes nothing about the release: the window's release still reads no mail.
func TestJoinedArgumentKeepsRelease(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	grant(t, "setup", "", 2*time.Minute)
	if _, code := runCLI(t, "pruefen --ausgabe -"); code != 0 {
		t.Fatal("pruefen for the window")
	}
	refusedOff(t, "joined mail suchen", "mail suchen --text x")
	refusedOff(t, "joined kalender termine", "brain-mail kalender termine")
	t.Setenv(freigabeEnv, "")
	refusedOff(t, "no release", "kalender termine --von heute")
	if len(f.queries) != 0 {
		t.Fatal("asked")
	}
}
