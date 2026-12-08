package main

import (
	"strings"
	"testing"
	"time"
)

func TestProtectKeepsFacts(t *testing.T) {
	o := uOpts{Kind: "text", To: "en", Terms: []uTerm{{Source: "wirtschaftlich Berechtigter", Target: "beneficial owner"}, {Source: "Sollzins", Target: "debit interest rate"}}}
	cases := []struct {
		text string
		keep []string // must be placeholders (not in the text sent)
	}{
		{"Ab dem 01.04.2027 beträgt der Sollzins 11,25 % p.a. statt bisher 9,75 %.", []string{"01.04.2027", "11,25 % p.a.", "9,75 %", "Sollzins"}},
		{"Bitte überweisen Sie EUR 12.345,67 bis zum 15.02.2027 auf die IBAN DE02 1203 0000 0000 2020 51 (BIC MUSTDEHHXXX).", []string{"EUR 12.345,67", "15.02.2027", "DE02 1203 0000 0000 2020 51", "MUSTDEHHXXX"}},
		{"Kundennummer KD-4711-0815, Vertrag DV-2027-0042 gemäß § 488 BGB.", []string{"KD-4711-0815", "DV-2027-0042", "§ 488 BGB"}},
		{"Sehr geehrte Frau Musterfrau, Ihre Beraterin Erika Musterfrau, Musterweg 12, 20095 Hamburg.", []string{"Musterfrau", "Erika Musterfrau", "Musterweg 12", "20095 Hamburg"}},
		{"Die Musterbank Nord AG sitzt in der Beispielallee 1.", []string{"Musterbank Nord AG", "Beispielallee 1"}},
		{"Ich bin selbst der wirtschaftlich Berechtigte.", []string{"wirtschaftlich Berechtigte"}},
		{"Name des Kontoinhabers: Erika Musterfrau\nGeburtsdatum: 14.02.1968", []string{"Erika Musterfrau", "14.02.1968"}},
	}
	for _, c := range cases {
		sh := uProtect(c.text, o)
		for _, k := range c.keep {
			if strings.Contains(sh.text, k) {
				t.Errorf("%q: %q was sent as text: %s", c.text, k, sh.text)
			}
		}
		if strings.Contains(sh.text, "Die Musterbank") {
			t.Errorf("article in the company's name: %s", sh.text)
		}
		// back unchanged
		back, ok := sh.restore(sh.text)
		want := c.text
		for _, term := range o.Terms {
			if m := uTermRE(term.Source).FindStringSubmatchIndex(want); m != nil {
				want = want[:m[2]] + term.Target + want[m[3]:]
			}
		}
		if !ok || back != want {
			t.Errorf("restore %q: %q (%v)", want, back, ok)
		}
	}
}

// A bank's name stays a name; »p.a.« at the end gets no second full stop; bank terms of one meaning
// are fixed (the user's glossary first); a date is a date for the model.
func TestProtectBankLetter(t *testing.T) {
	sh := uProtect("Die Musterbank Nord prüft die Ausfallquote ab dem 01.04.2027 mit 11,25 % p.a.", uOpts{Kind: "text", From: "de", To: "en"})
	if !strings.Contains(sh.text, "Die [[N1]] prüft die [[G1]] ab dem [[D1]] mit [[P1]]") {
		t.Fatalf("%s %v", sh.text, sh.values)
	}
	out, ok := sh.restore("[[N1]] checks the [[G1]] from [[D1]] at [[P1]].")
	if !ok || out != "Musterbank Nord checks the default rate from 01.04.2027 at 11,25 % p.a." {
		t.Fatalf("%q %v", out, ok)
	}
	if sh := uProtect("Unsere Hausbank und die Datenbank", uOpts{Kind: "text", To: "en"}); len(sh.order) != 0 {
		t.Fatal(sh.text)
	}
	own := uProtect("Die Ausfallquote", uOpts{Kind: "text", To: "en", Terms: []uTerm{{"Ausfallquote", "loss ratio", "en"}}})
	if own.values["[[G1]]"] != "loss ratio" {
		t.Fatal(own.values)
	}
	if !uLeftover("Text", "Text []") || uLeftover("a [[x]]", "b [[x]]") {
		t.Fatal("leftovers")
	}
}

// A percentage, an amount and a date with the month's name have their own placeholders: the model
// knows »auf [[P1]]« is »to« (audio on Windows: »steigt zum 1. April auf 11,25 %« became »on 11,25%«).
func TestProtectTypedPlaceholders(t *testing.T) {
	sh := uProtect("Der Sollzins steigt zum 1. April auf 11,25 %, die Gebühr auf EUR 4,90.", uOpts{Kind: "text", From: "de", To: "en"})
	if !strings.Contains(sh.text, "steigt zum [[D1]] auf [[P1]], die Gebühr auf [[B1]].") {
		t.Fatalf("%s %v", sh.text, sh.values)
	}
	out, ok := sh.restore("The [[G1]] rises to [[P1]] on [[D1]], the fee to [[B1]].")
	if !ok || out != "The debit interest rate rises to 11,25 % on 1. April, the fee to EUR 4,90." {
		t.Fatalf("%q %v", out, ok)
	}
	for _, d := range []string{"am 1. Mai 2027", "on April 1, 2027", "by 31 March 2027", "zum 3.April"} {
		if sh := uProtect(d+" fällig", uOpts{Kind: "text", To: "en"}); !strings.Contains(sh.text, "[[D1]]") || strings.Contains(sh.text, "[[Z") {
			t.Errorf("%q: %s", d, sh.text)
		}
	}
	if !strings.Contains(uShieldNote, "[[P1]] einen Prozentsatz") || !strings.Contains(uShieldNote, "»auf [[P1]]« = »to [[P1]]«") {
		t.Fatal(uShieldNote)
	}
}

// A call that still runs is in the diagnosis with its start; when it ends, how it ended.
func TestTraceShowsRunningCalls(t *testing.T) {
	tr := &uTrace{}
	end := tr.begin(uDiag{At: time.Now(), Kind: "router", What: "POST /chat/completions"})
	if all := tr.all(); len(all) != 1 || !all[0].Running {
		t.Fatalf("%+v", all)
	}
	end(uDiag{At: time.Now(), Kind: "router", What: "POST /chat/completions", Status: 200})
	if all := tr.all(); len(all) != 1 || all[0].Running || all[0].Status != 200 {
		t.Fatalf("%+v", all)
	}
}

func TestProtectRestoreChecks(t *testing.T) {
	sh := uProtect("Am 15.02.2027 sind 11,25 % fällig.", uOpts{Kind: "text", To: "en"})
	if len(sh.order) != 2 {
		t.Fatalf("placeholders: %v (%s)", sh.order, sh.text)
	}
	if out, ok := sh.restore("On [[D1]], [[ P1 ]] are due."); !ok || out != "On 15.02.2027, 11,25 % are due." {
		t.Errorf("restore: %q %v", out, ok)
	}
	for _, bad := range []string{"On [[D1]] are due.", "On [[D1]], [[P1]] and [[P1]].", "On [[D1]], [[P3]] are due.", "On [[D1]], [[Z1]] are due."} {
		if _, ok := sh.restore(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if !uProtect("15.02.2027 · KD-4711-0815", uOpts{}).empty() {
		t.Error("only numbers: nothing to translate")
	}
	if uProtect("Hamburg, den 15.02.2027", uOpts{}).empty() {
		t.Error("a word is left to translate")
	}
}

func TestFormalSalutation(t *testing.T) {
	o := uOpts{Kind: "verbessern", Style: "formell"}
	for in, want := range map[string]string{
		"Hallo Herr Beispiel,\nanbei die Unterlagen.": "Sehr geehrter Herr Beispiel,\nanbei die Unterlagen.",
		"hallo Frau Musterfrau! Danke.":               "Sehr geehrte Frau Musterfrau, Danke.",
		"Sehr geehrter Herr Beispiel,":                "Sehr geehrter Herr Beispiel,",
		"hallo herr beispiel, sorry":                  "Sehr geehrter Herr Beispiel, sorry",
	} {
		if got := uFormal(o, in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := uFormal(uOpts{Kind: "text", To: "en", Style: "formell"}, "Hallo Herr X,"); got != "Hallo Herr X," {
		t.Errorf("not German: %q", got)
	}
}
