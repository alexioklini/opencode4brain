package main

import (
	"strings"
	"testing"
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

func TestProtectRestoreChecks(t *testing.T) {
	sh := uProtect("Am 15.02.2027 sind 11,25 % fällig.", uOpts{Kind: "text", To: "en"})
	if len(sh.order) != 2 {
		t.Fatalf("placeholders: %v (%s)", sh.order, sh.text)
	}
	if out, ok := sh.restore("On [[Z1]], [[ Z2 ]] are due."); !ok || out != "On 15.02.2027, 11,25 % are due." {
		t.Errorf("restore: %q %v", out, ok)
	}
	for _, bad := range []string{"On [[Z1]] are due.", "On [[Z1]], [[Z2]] and [[Z2]].", "On [[Z1]], [[Z3]] are due."} {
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
