package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The checks of an answer (as uebersetzen.py problems), with fictitious bank texts.
func TestUebersetzungenProblems(t *testing.T) {
	de := uOpts{To: "de", Formality: "du"}
	cases := []struct {
		o              uOpts
		source, result string
		want           string
	}{
		{uOpts{To: "en"}, "Der Sollzins beträgt 11,25 % p.a.", "The debit interest rate is [...]", "auslassung"},
		{uOpts{To: "en"}, "Siehe [...] oben.", "See [...] above.", ""},
		{uOpts{To: "en"}, "⟦1⟧Zwischen ⟦/1⟧⟦2⟧Bank⟦/2⟧", "[1]Between [1][2]bank[2]", "marken"},
		{uOpts{To: "en"}, "⟦1⟧Zwischen ⟦/1⟧⟦2⟧Bank⟦/2⟧", "⟦1⟧Between ⟦/1⟧⟦2⟧bank⟦/2⟧", ""},
		{uOpts{To: "en"}, "Siehe Fußnote [1].", "See footnote [1].", ""},
		{de, "Could you raise my overdraft?", "Kannst du meinen Dispositionskredit erhöhen? Wir melden uns bei Ihnen.", "anrede-du"},
		{de, "Thank you.", "Danke dir. Sie hat angerufen.", ""},
		{de, "Thank you.", "Vielen Dank für Ihre Nachricht.", "anrede-du"},
		{uOpts{To: "de", Formality: "sie"}, "Thank you.", "Danke für deine Nachricht.", "anrede-sie"},
		{uOpts{To: "en", Formality: "du"}, "Danke.", "Thank you for Ihre message.", "deutsch"},
		{uOpts{To: "en"}, "Sie erhöhen auf 11,25 %.", "Dear Sie, the rate rises.", "deutsch"},
		{uOpts{To: "en", Style: "formell"}, "Der Zins steigt.", "Sehr geehrter Herr,\nthe rate rises.\nMit freundlichen Grüßen", "deutsch"},
		{uOpts{To: "en"}, "Siehe Anlage.", "See the enclosure from Siemens.", ""},
		{uOpts{Kind: "verbessern"}, "Nochmals unser Bedauern.", "Nochmalmals unser Bedauern.", "tippfehler"},
		{uOpts{Kind: "verbessern"}, "Nochmals unser Bedauern.", "Nochmals unser tiefes Bedauern.", ""},
	}
	for _, c := range cases {
		if got := strings.Join(uProblems(c.o, c.source, c.result), ","); got != c.want {
			t.Errorf("%q → %q: %q, want %q", c.source, c.result, got, c.want)
		}
	}
	if !uLeftover("Zwischen der Bank", "[1]Between the bank") || uLeftover("Fußnote [1]", "footnote [1]") {
		t.Fatal("uLeftover and [n]")
	}
	if got := uNormalMarks("[1]Between [1][2]bank[/2] [3]", "⟦1⟧Zwischen ⟦/1⟧⟦2⟧Bank⟦/2⟧ [3]"); got != "⟦1⟧Between ⟦1⟧⟦2⟧bank⟦/2⟧ [3]" {
		t.Fatal(got)
	}
	if got := uNormalMarks("[1] footnote", "Fußnote ohne Marken"); got != "[1] footnote" {
		t.Fatal(got)
	}
}

// An answer with a problem gets one more try, told what was wrong; an improvement that stays wrong
// gives the text back as it was.
func TestUebersetzungenOneMoreTry(t *testing.T) {
	e, f := uTestEnv(t)
	// Apple Translation cut the text short: the language model, told, gives the whole text
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Sehr geehrte Kundin, der Sollzins LÜCKE steigt.", From: "de", To: "en"})
	if j.State != "done" || strings.Contains(j.Result, "[...]") || !strings.HasPrefix(j.Result, "LLM: ") {
		t.Fatalf("%+v", j)
	}
	// »du« asked for, »Sie« written: once more with the correction
	n := len(f.systems)
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Can you help me? ANREDE", From: "en", To: "de", Formality: "du"})
	if j.State != "done" || j.Result != "Kannst du mir helfen? ANREDE" {
		t.Fatalf("%+v", j)
	}
	last := f.systems[len(f.systems)-1]
	if len(f.systems) != n+2 || !strings.Contains(last, "nie „Sie“") || !strings.HasPrefix(last, f.systems[n][:60]) {
		t.Fatalf("%q", f.systems[n:])
	}
	if !strings.Contains(f.systems[n], "immer „du“") {
		t.Fatalf("du not asked for strongly: %q", f.systems[n])
	}
	// Still »Sie« after the retry (acceptance beta 73): the answer is rewritten in the »du« form.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Can you help me? STUR", From: "en", To: "de", Formality: "du"})
	if j.State != "done" || j.Result != "Kannst du mir helfen? STUR" {
		t.Fatalf("%+v", j)
	}
	// The first rewrite still has »Sie« (acceptance beta 96, case 16): a second, told, takes it.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Thank you for your request. Please sign. ZWEIMAL", From: "en", To: "de", Formality: "du"})
	if j.State != "done" || j.Result != "Danke für deine Anfrage. Bitte unterschreibe. ZWEIMAL" {
		t.Fatalf("%+v", j)
	}
	// the asked address is also the instruction's last sentence; the beginning stays the same
	du := uInstruction(uOpts{To: "de", From: "en", Formality: "du"}, "x")
	if !strings.Contains(du, "„Bitte unterschreibe …“") || !strings.HasSuffix(du, uFormalityLast["du"]) {
		t.Fatalf("%q", du)
	}
	if en := uInstruction(uOpts{To: "en", From: "de", Formality: "du"}, "x"); strings.Contains(en, "Zuletzt:") {
		t.Fatalf("a German reminder for an English text: %q", en)
	}
	// a typo the retry keeps: the text as it was
	j = uRunJob(t, e, uRequest{Kind: "verbessern", Text: "Nochmals unser Bedauern, es ist dumm gelaufen."})
	if j.State != "done" || j.Result != "Nochmals unser Bedauern, es ist dumm gelaufen." {
		t.Fatalf("%+v", j)
	}
	if !strings.Contains(f.systems[len(f.systems)-1], "ändere die Aussage nicht") || !strings.Contains(f.systems[len(f.systems)-1], "anderer Bedeutung") {
		t.Fatal(f.systems[len(f.systems)-1])
	}
}

// Documents: ASCII marks are read as marks; a short Excel cell goes with its context to the
// language model; a piece that failed gets more tries and the job names what stayed.
func TestUebersetzungenDocumentContextAndRetries(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, f := uTestEnv(t)
	src := filepath.Join(e.home, "Darlehensvertrag.docx")
	uWriteZip(t, src, map[string]string{"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>` +
		`<w:p><w:r><w:t xml:space="preserve">ECKIG Zwischen der </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>Musterbank Nord AG</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>VERDREHT VERLIEREN bis zum 31.03.2027</w:t></w:r></w:p>` +
		`</w:body></w:document>`})
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, From: "de", To: "en", Style: "formell"})
	if j.State != "done" || j.Note != "" {
		t.Fatalf("%+v", j)
	}
	doc := uReadZip(t, j.Output, "word/document.xml")
	if strings.Contains(doc, "[1]") || strings.Contains(doc, "⟦") || !strings.Contains(doc, "<w:t>Musterbank Nord AG</w:t>") ||
		!strings.Contains(doc, "LLM: VERDREHT VERLIEREN bis zum 31.03.2027") {
		t.Fatal(doc)
	}

	src = filepath.Join(e.home, "Preisverzeichnis.xlsx")
	uWriteZip(t, src, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="Kontoführung" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Leistung</t></is></c>` +
			`<c r="B1" t="inlineStr"><is><t>Preis</t></is></c></row></sheetData></worksheet>`,
	})
	n := len(f.calls)
	j = uRunJob(t, e, uRequest{Kind: "dokument", File: src, From: "de", To: "en"})
	if j.State != "done" {
		t.Fatalf("%+v", j)
	}
	for _, c := range f.calls[n:] {
		if c == "apple-translate" {
			t.Fatalf("a cell with context went to Apple Translation: %v", f.calls[n:])
		}
	}
	var users []string
	for _, b := range f.bodies[n:] {
		msgs := b["messages"].([]any)
		users = append(users, msgs[1].(map[string]any)["content"].(string))
	}
	cell := ""
	for _, u := range users {
		if strings.HasSuffix(u, "\n\n"+uContextText+"Leistung") {
			cell = u
		}
	}
	if !strings.HasPrefix(cell, uContextLead+"Zelle im Tabellenblatt „Kontoführung“") {
		t.Fatalf("%q", users)
	}
	if sheet := uReadZip(t, j.Output, "xl/worksheets/sheet1.xml"); strings.Contains(sheet, "Zusammenhang") {
		t.Fatal(sheet)
	}
}

// »Formell« into English names English forms and adds none (acceptance beta 75).
func TestUebersetzungenFormalHintByLanguage(t *testing.T) {
	en := uStyleHint(uOpts{Style: "formell", To: "en"})
	de := uStyleHint(uOpts{Style: "formell", To: "de"})
	if strings.Contains(en, "Sehr geehrter") || !strings.Contains(en, "Dear Mr") || !strings.Contains(en, "füge keine Anrede") {
		t.Fatal(en)
	}
	if !strings.Contains(de, "Sehr geehrter Herr") || !strings.Contains(de, "Füge keine Anrede") {
		t.Fatal(de)
	}
	if uStyleHint(uOpts{Style: "locker", To: "en"}) != uStyles["locker"] {
		t.Fatal("other styles as they are")
	}
}

// acceptance beta 90, win-test case 28: canto-4 wrote the marks with a wrong bracket (»⟦3⟩«), the
// sign came into the Word document. Such marks are taken as marks; a sign left without its mark is
// a leftover, repaired without the formatting.
func TestUebersetzungenMarksWithAWrongBracket(t *testing.T) {
	orig := "⟦1⟧Der Sollzinssatz beträgt ⟦/1⟧⟦2⟧3,85 % p.a.⟦/2⟧⟦3⟧ und ist bis zum Ende der Zinsperiode fest vereinbart.⟦/3⟧"
	answer := "The debit interest rate amounts to to 3,85 % p.a.⟦3⟩ and is firmly agreed until the end of the interest period.⟦/3⟩"
	if got := uNormalMarks(answer, orig); got != "The debit interest rate amounts to to 3,85 % p.a.⟦3⟧ and is firmly agreed until the end of the interest period.⟦/3⟧" {
		t.Fatalf("uNormalMarks: %q", got)
	}
	if got := uNormalMarks("⟨1⟩The rate ⟨/1⟩⟨2⟩3,85 %⟨/2⟩", orig); got != "⟦1⟧The rate ⟦/1⟧⟦2⟧3,85 %⟦/2⟧" {
		t.Fatalf("uNormalMarks ⟨n⟩: %q", got)
	}
	for _, broken := range []string{
		"The debit interest rate amounts to 3,85 % p.a.⟦3 and is firmly agreed.⟧",
		"The rate ⟨ is 3,85 % p.a. ⟩ and fixed.",
		"The rate is 3,85 % p.a.⟩ and fixed.",
	} {
		if !uLeftover(orig, broken) {
			t.Fatalf("not a leftover: %q", broken)
		}
		fixed, ok := uRepairLeftover(orig, broken)
		if !ok || strings.ContainsAny(fixed, "⟦⟧⟨⟩〈〉") || strings.Contains(fixed, "  ") {
			t.Fatalf("repair of %q: %q %v", broken, fixed, ok)
		}
	}
	if uLeftover(orig, uNormalMarks(answer, orig)) || uLeftover(orig, "⟦1⟧The rate ⟦/1⟧⟦2⟧3,85 %⟦/2⟧") {
		t.Fatal("whole marks are no leftover")
	}
	// a sign the original has itself stays allowed
	if uLeftover("Menge ⟨A⟩ und ⟨B⟩", "set ⟨A⟩ and ⟨B⟩") {
		t.Fatal("signs of the original")
	}
}
