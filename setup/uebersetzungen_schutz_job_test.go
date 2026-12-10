package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// canto-4 is a name from opencode.json: the router's model behind it decides local or cloud, and
// the page offers it by its name.
func TestUebersetzungenModelNamesFromOpencode(t *testing.T) {
	e, f := uTestEnv(t)
	os.WriteFile(e.configFile(), []byte(`{"provider":{"llmrouter":{"models":{
		"canto-4":{"id":"qwen3.6-35b-a3b:16gb","name":"Canto 4 (Lokal)"},
		"rhapsody-4.1":{"id":"deepseek-v4","name":"Rhapsody 4.1"},
		"weg":{"id":"gibt-es-nicht"}}}}}`), 0o600)
	a := &appServer{base: e}
	view := a.uebersetzungenView(true)
	names := map[string]string{}
	for _, m := range view["models"].([]uModel) {
		names[m.ID] = m.Name
	}
	if names["canto-4"] != "Canto 4 (Lokal)" || names["qwen3.6-35b-a3b:16gb"] != "" || names["weg"] != "" {
		t.Fatalf("local: %+v", view["models"])
	}
	e.uSaveSettings(uSettings{Target: "de", TextModel: "canto-4"})
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en", Style: "formell"})
	if j.State != "done" || j.Model != "canto-4" || f.calls[len(f.calls)-1] != "qwen3.6-35b-a3b:16gb" {
		t.Fatalf("%+v %v", j, f.calls)
	}
	// rhapsody-4.1 is a cloud model: never for »Lokal« – the default (Apple) instead.
	e.uSaveSettings(uSettings{Target: "de", Model: "rhapsody-4.1"})
	if j = uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en", Style: "formell"}); j.State != "done" || j.Model != "apple-fm-system" {
		t.Fatalf("%+v", j)
	}
	// An entry whose router model is on the wrong side is not offered.
	os.MkdirAll(e.uSkillDir(), 0o755)
	os.WriteFile(filepath.Join(e.uSkillDir(), "modelle.json"), []byte(`{"lokal": [{"id": "apple", "name": "Apple", "modelle": {"uebersetzen": "apple-translate", "schreiben": "apple-fm-system"}},
		{"id": "rhapsody-4.1", "name": "falsch"}], "cloud": [{"id": "canto-4", "name": "falsch"}]}`), 0o600)
	if local, cloud := e.uChoices(); len(local) != 1 || len(cloud) != 0 {
		t.Fatalf("%+v %+v", local, cloud)
	}
	os.Remove(filepath.Join(e.uSkillDir(), "modelle.json"))
	m, err := e.uCloudModel(uSettings{CloudModel: "rhapsody-4.1"})
	if err != nil || m.target() != "deepseek-v4" || m.Local {
		t.Fatalf("%+v %v", m, err)
	}
	if m, _ = e.uCloudModel(uSettings{}); m.ID != "rhapsody-4.1" {
		t.Fatalf("default cloud model: %+v", m)
	}
}

// Numbers come back as in the original; a model that loses one gets a second try, then the job fails
// instead of handing out a wrong number. A text Apple's model refuses goes to Apple Translation.
func TestUebersetzungenNumbersAndRefusals(t *testing.T) {
	e, f := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Am 15.02.2027 sind EUR 12.345,67 fällig.", From: "de", To: "en"})
	if j.State != "done" || j.Result != "[en] Am 15.02.2027 sind EUR 12.345,67 fällig." {
		t.Fatalf("%+v", j)
	}
	if !strings.Contains(strings.Join(f.calls, ","), "apple-translate") {
		t.Fatal(f.calls)
	}
	// Apple Translation spells the placeholder its own way: the language model does it.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "VERDREHT am 15.02.2027.", From: "de", To: "en"})
	if j.State != "done" || j.Result != "LLM: VERDREHT am 15.02.2027." {
		t.Fatalf("%+v", j)
	}
	// Apple's model drops the number on every try: Canto 4 does the text (acceptance beta 78)
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "ZAHLWEG am 15.02.2027.", From: "de", To: "en", Style: "formell"})
	if j.State != "done" || j.Model != "canto-4" || !strings.Contains(j.Result, "15.02.2027") {
		t.Fatalf("%+v", j)
	}
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "ANSCHRIFT Beispielallee 1, 20095 Hamburg", From: "de", To: "en", Style: "formell"})
	if j.State != "done" || !strings.HasPrefix(j.Result, "[en] ANSCHRIFT") || !strings.Contains(j.Result, "Beispielallee 1, 20095 Hamburg") {
		t.Fatalf("%+v", j)
	}
	// Only numbers and names: nothing goes to a model.
	n := len(f.calls)
	if j = uRunJob(t, e, uRequest{Kind: "text", Text: "15.02.2027 · KD-4711-0815", From: "de", To: "en"}); j.Result != "15.02.2027 · KD-4711-0815" || len(f.calls) != n {
		t.Fatalf("%+v %v", j, f.calls[n:])
	}
}

// Whisper on Windows is told the glossary's terms and the bank's words.
func TestWhisperHearsTheTerms(t *testing.T) {
	en := &uEngine{argv: []string{"py", "ue_sprache.py"}, model: "m", terms: uSpeechTerms(uSettings{Glossary: []uTerm{{Source: "Avalkredit", Target: "guarantee credit"}, {Source: "sollzins", Target: "x"}}})}
	args := strings.Join(en.args("datei", "a.wav", "de"), "|")
	if !strings.Contains(args, "|--begriffe|Avalkredit, sollzins, Kontokorrentkredit,") || strings.Contains(args, "Sollzins") {
		t.Fatal(args)
	}
	if strings.Contains(strings.Join(en.args("live", "", "en"), "|"), "--begriffe") {
		t.Fatal("German words for English speech")
	}
}

// First the text as it is (acceptance beta 73: behind placeholders »Ihre Kontokorrentkredit«,
// »bis zum [[D1]]« → »to«): a glossary term goes already in its fixed translation, the date as it
// is; the answer counts because the date and the term are in it unchanged.
func TestUebersetzungenLiteralFirst(t *testing.T) {
	e, f := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Der Sollzins gilt bis zum 31.03.2027.", From: "de", To: "en", Style: "formell"})
	sent, _ := f.bodies[len(f.bodies)-1]["messages"].([]any)
	user, _ := sent[len(sent)-1].(map[string]any)["content"].(string)
	// values as they are (»bis zum 31.03.2027« → »by«), only the glossary term a placeholder (beta 75:
	// »Kontoführung current account« stayed half German)
	if j.State != "done" || j.Result != "LLM: Der debit interest rate gilt bis zum 31.03.2027." || user != "Der [[G1]] gilt bis zum 31.03.2027." {
		t.Fatalf("%+v\n%s", j, user)
	}
	sh := uProtect("EUR 5.000,00 am 01.04.2027 für Erika Musterfrau", uOpts{Kind: "text", To: "en"})
	lit, want := sh.literal("")
	if lit != "EUR 5.000,00 am 01.04.2027 für Erika Musterfrau" || !uKeeps("EUR 5.000,00 on 01.04.2027 for Erika Musterfrau", want) ||
		uKeeps("EUR 5,000.00 on 01.04.2027 for Erika Musterfrau", want) {
		t.Fatalf("%q %v", lit, want)
	}
}

// A stray closing bracket the original lacks is a leftover; brackets in pairs are not.
func TestUebersetzungenLeftoverBrackets(t *testing.T) {
	for _, c := range []struct {
		orig, res string
		want      bool
	}{
		{"(ich selbst).", "(I am myself]).", true},
		{"(ich selbst).", "(I am myself)).", true},
		{"(ich selbst).", "(I am myself).", false},
		{"Satz", "[en] Satz", false},
		{"Satz", "Sentence (p.a.)", false},
		{"Liste a)", "list a)", false},
	} {
		if got := uLeftover(c.orig, c.res); got != c.want {
			t.Errorf("%q → %q: %v", c.orig, c.res, got)
		}
	}
}

// An answer far longer than a short cell is about the context, not the cell: asked again without it.
func TestUebersetzungenContextEcho(t *testing.T) {
	if !uContextEcho("Kreditkarte Gold", `Cell in the spreadsheet "account maintenance"; title "price list"; column "service"`) {
		t.Fatal("echo not seen")
	}
	if uContextEcho("Kontoführung", "Account maintenance") || uContextEcho("Ein langer Satz über die Kontoführung.", "A long sentence about account maintenance.") {
		t.Fatal("a normal answer taken for an echo")
	}
	e, f := uTestEnv(t)
	n := len(f.bodies)
	out, err := e.uTranslateRaw(uModel{ID: "canto-4"}, uOpts{To: "en", context: "Zelle im Tabellenblatt „Kontoführung“"}, "ECHOZELLE")
	if err != nil || out != "LLM: ECHOZELLE" {
		t.Fatalf("%q %v", out, err)
	}
	if len(f.bodies)-n != 2 {
		t.Fatalf("calls: %d", len(f.bodies)-n)
	}
}

// Words of the original in the answer: a piece half translated (acceptance beta 75).
func TestUebersetzungenSourceLeft(t *testing.T) {
	defer func(on bool) { uSourceCheck = on }(uSourceCheck)
	uSourceCheck = true
	o := uOpts{Kind: "dokument", From: "de", To: "en", Terms: uWithBankTerms(nil)}
	for _, c := range []struct {
		src, res string
		left     bool
	}{
		{"Kontoführung Girokonto", "Kontoführung current account", true},
		{"Kontoführung Girokonto", "Account maintenance current account", false},
		{"Dispositionskredit (Aufschlag)", "arranged overdraft (Aufschlag)", true},
		{"Ausfallquote gesunken auf 0,8 %", "default rate gesunken auf 0,8 %", true},
		{"Ausfallquote gesunken auf 0,8 %", "Default rate fell to 0,8 %", false},
		{"Name des Kontoinhabers: Erika Musterfrau", "Name of the account holder: Erika Musterfrau", false},
		{"Name des Kontoinhabers: Erika Musterfrau", "Name des Kontoinhabers: Erika Musterfrau", true},
		{"Service und Status der SEPA-Lastschrift", "Service and status of the SEPA direct debit", false},
		{"Hinweise", "Hinweise", true}, // a sheet name left as it was (beta 75)
		// beta 77: no note for English words in German, amounts, an address block, place and date
		{"Limit für Online-Banking und girocard", "Limit for online banking and girocard", false},
		{"Prüfung durch Compliance beim Onboarding", "Review by Compliance during Onboarding", false},
		{"Kreditrahmen EUR 5,0 Mio.", "Credit line EUR 5,0 Mio.", false},
		{"Musterbank AG\nMusterstraße 12\n10115 Berlin\nBerlin, 01.04.2027", "Musterbank AG\nMusterstraße 12\n10115 Berlin\nBerlin, 01.04.2027", false},
	} {
		if got := uSourceLeft(o, c.src, c.res) != nil; got != c.left {
			t.Errorf("%q → %q: %v (%v)", c.src, c.res, got, uSourceLeft(o, c.src, c.res))
		}
	}
	if uSourceLeft(uOpts{Kind: "verbessern"}, "Kontoführung Girokonto", "Kontoführung Girokonto") != nil {
		t.Fatal("verbessern keeps its words")
	}
}

// A half German answer is not taken while another try gives a whole one; the job's diagnosis
// says why an answer was not taken.
func TestUebersetzungenHalfAnswerTriedAgain(t *testing.T) {
	e, f := uTestEnv(t)
	uSourceCheck = true
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Die Kontoführung HALB ist frei.", From: "de", To: "en"})
	if j.State != "done" || strings.Contains(j.Result, "Kontoführung") {
		t.Fatalf("%+v", j)
	}
	var why bool
	for _, d := range j.Diag {
		if d.Kind == "pruefung" && strings.Contains(d.Error, "Wörter des Originals") {
			why = true
		}
	}
	if !why {
		t.Fatalf("no reason in the diagnosis: %+v", j.Diag)
	}
	_ = f
}

// A value the model wrote in its own way comes back as it was (acceptance beta 77).
func TestUebersetzungenRepairValues(t *testing.T) {
	want := map[string]int{"11,25 %": 1, "31.03.2027": 1, "1.000,00": 1, "Max Beispiel": 1}
	for in, out := range map[string]string{
		"The rate is 11.25% until 31/03/2027 on 1,000.00.":              "The rate is 11,25 % until 31.03.2027 on 1.000,00.",
		"The rate is 11,25 % until 31.03.2027 on 1.000,00.":             "The rate is 11,25 % until 31.03.2027 on 1.000,00.",
		"The rate is 111.25% until March 31, 2027.":                     "The rate is 111.25% until March 31, 2027.",
		"Ask Max Beispiel: 11.25 % from 2027-03-31, 1.000,00 in total.": "Ask Max Beispiel: 11,25 % from 2027-03-31, 1.000,00 in total.",
	} {
		if got := uRepairValues(in, want); got != out {
			t.Errorf("%q → %q, want %q", in, got, out)
		}
	}
}

// Apple's models break the placeholders on every try: the text job goes to Canto 4 and says so
// (acceptance beta 78: a short letter failed as a whole).
func TestUebersetzungenAppleFailsCantoTakesOver(t *testing.T) {
	e, _ := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Der Zins APPLEBRICHT gilt bis 31.03.2027.", From: "de", To: "en"})
	if j.State != "done" || j.Model != "canto-4" || !strings.Contains(j.Result, "31.03.2027") || !strings.Contains(j.Note, "Canto 4") {
		t.Fatalf("%+v", j)
	}
}

// A piece Apple's models leave as it was goes to Canto 4 in a document, and the note says so.
func TestUebersetzungenDocumentPieceByCanto(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, _ := uTestEnv(t)
	src := filepath.Join(e.home, "Brief.docx")
	body := ""
	for _, p := range []string{"Erster Absatz", "Preis BLEIBT je Jahr"} {
		body += `<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`
	}
	uWriteZip(t, src, map[string]string{"[Content_Types].xml": "<Types/>",
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>` + body + `</w:body></w:document>`})
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, From: "de", To: "en"})
	if j.State != "done" || !strings.Contains(j.Note, "Eine Stelle hat Canto 4 übersetzt") || strings.Contains(j.Note, "Originalsprache") {
		t.Fatalf("%+v", j)
	}
	if doc := uReadZip(t, j.Output, "word/document.xml"); !strings.Contains(doc, "LLM: Preis BLEIBT je Jahr") {
		t.Fatal(doc)
	}
}

// uebersetzungenDoc: a Word document of these paragraphs, translated de → en.
func uebersetzungenDoc(t *testing.T, e *env, paras ...string) (uJob, string) {
	t.Helper()
	src := filepath.Join(e.home, "Vertrag.docx")
	body := ""
	for _, p := range paras {
		body += `<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`
	}
	uWriteZip(t, src, map[string]string{"[Content_Types].xml": "<Types/>",
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>` + body + `</w:body></w:document>`})
	j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, From: "de", To: "en"})
	if j.State != "done" {
		t.Fatalf("%+v", j)
	}
	return j, uReadZip(t, j.Output, "word/document.xml")
}

// A piece Apple's models fail outright (acceptance beta 80, cases 23/47: »Kontoführung
// Girokonto«) goes to Canto 4; the other pieces stay Apple's, and the note says so.
func TestUebersetzungenDocumentFailedPieceByCanto(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, _ := uTestEnv(t)
	j, doc := uebersetzungenDoc(t, e, "Erster Absatz", "Kontoführung APPLESCHEITERT Girokonto")
	if !strings.Contains(j.Note, "Eine Stelle hat Canto 4 übersetzt") || strings.Contains(j.Note, "unverändert") {
		t.Fatalf("%+v", j)
	}
	if !strings.Contains(doc, "LLM: Kontoführung APPLESCHEITERT") || !strings.Contains(doc, "[en] Erster Absatz") {
		t.Fatal(doc)
	}
}

// »[ ]3,85 %«: a rest of a placeholder Apple's models leave in a piece is caught; Canto 4 does it
// (acceptance beta 80, case 22: »[]3,85 %«).
func TestUebersetzungenDocumentBracketRestCaught(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	e, _ := uTestEnv(t)
	j, doc := uebersetzungenDoc(t, e, "Erster Absatz", "Der Sollzins KLAMMERREST beträgt 3,85 % p.a.")
	if strings.Contains(doc, "[ ]") || strings.Contains(doc, "[]") || !strings.Contains(doc, "3,85 % p.a.") {
		t.Fatal(doc)
	}
	if !strings.Contains(j.Note, "Canto 4") {
		t.Fatalf("%s\n%+v", doc, j.Note)
	}
}

func TestUebersetzungenLeftoverEmptyBrackets(t *testing.T) {
	for _, c := range []struct {
		orig, res string
		want      bool
	}{
		{"3,85 %", "[ ]3,85 %", true}, {"3,85 %", "⟦⟧3,85 %", true}, {"a ⟦1⟧b⟦/1⟧", "a ⟦1⟧b[/]", true},
		{"Kästchen [ ] ankreuzen", "tick the box [ ]", false}, {"3,85 %", "3,85 %", false},
	} {
		if got := uLeftover(c.orig, c.res); got != c.want {
			t.Errorf("%q → %q: %v", c.orig, c.res, got)
		}
	}
}

// A bold run in a paragraph (»beträgt **3,85 % p.a.** und ist fest«) travels with marks ⟦2⟧…⟦/2⟧.
// Apple's language model put brackets around them (»[⟦2⟧]3,85 % p.a.[⟦/2⟧ ]«): with the marks
// gone the document said »[]3,85 % p.a.[ ]« (acceptance beta 89, win-test case 22). Also the
// marks given back as »[ ]« only. The document gets no rest of a bracket, the number whole.
func TestUebersetzungenDocumentBracketsAroundMarks(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	for _, word := range []string{"KLAMMERMARKE", "MARKELEER"} {
		t.Run(word, func(t *testing.T) {
			e, _ := uTestEnv(t)
			src := filepath.Join(e.home, "Vertrag.docx")
			para := `<w:p><w:r><w:t xml:space="preserve">Der Sollzinssatz ` + word + ` beträgt </w:t></w:r>` +
				`<w:r><w:rPr><w:b/></w:rPr><w:t>3,85 % p.a.</w:t></w:r>` +
				`<w:r><w:t xml:space="preserve"> und ist fest.</w:t></w:r></w:p>`
			uWriteZip(t, src, map[string]string{"[Content_Types].xml": "<Types/>",
				"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>` + para + `</w:body></w:document>`})
			// as on win-test: Apple's language model writes it (a style asks for it), with the marks
			j := uRunJob(t, e, uRequest{Kind: "dokument", File: src, From: "de", To: "en", Style: "formell"})
			if j.State != "done" {
				t.Fatalf("%+v", j)
			}
			doc := uReadZip(t, j.Output, "word/document.xml")
			text := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(doc, "")
			if j.Model != "apple-fm-system" {
				t.Fatalf("model %s", j.Model)
			}
			if strings.Contains(text, "[]") || strings.Contains(text, "[ ]") || strings.Contains(text, "⟦") ||
				!strings.Contains(text, "3,85 % p.a.") || !strings.Contains(text, word) {
				t.Fatalf("%s\n%+v", text, j)
			}
		})
	}
}

func TestUebersetzungenLeftoverAroundMarks(t *testing.T) {
	orig := "⟦1⟧beträgt ⟦/1⟧⟦2⟧3,85 % p.a.⟦/2⟧⟦3⟧ und ist fest⟦/3⟧"
	bad := "⟦1⟧amounts to ⟦/1⟧[⟦2⟧]3,85 % p.a.[⟦/2⟧ ]⟦3⟧ and is fixed⟦/3⟧"
	if !uLeftover(orig, bad) {
		t.Fatal("brackets around marks not caught")
	}
	fixed, ok := uRepairLeftover(orig, bad)
	if !ok || fixed != "amounts to 3,85 % p.a. and is fixed" {
		t.Fatalf("%q %v", fixed, ok)
	}
	if uLeftover(orig, "⟦1⟧amounts to ⟦/1⟧⟦2⟧3,85 % p.a.⟦/2⟧⟦3⟧ and is fixed⟦/3⟧") {
		t.Fatal("a whole answer is no leftover")
	}
	// an empty bracket the original has itself is not repaired away
	if _, ok := uRepairLeftover("Kästchen [ ] ⟦1⟧x⟦/1⟧", "box [ ] [⟦1⟧]x"); ok {
		t.Fatal("repaired although the original has an empty bracket")
	}
}
