package main

// What a translation must not change (decision of 08.12.2026): amounts, percentages, dates,
// numbers, IBAN, BIC, customer and contract numbers and § references stay exactly as in the
// original, character for character, in every target language; names of people, streets and
// companies are not translated; a glossary term always becomes its fixed translation. None of this
// is left to the model: before the call each such place becomes a placeholder [[Z1]] (numbers and
// the like), [[D1]] (a date: the model has to know it is one – »bis zum [[D1]]« is »by«, »ab dem«
// is »from«), [[B1]] (an amount), [[P1]] (a percentage: »auf [[P1]]« is »to«), [[N1]] (names) or
// [[G1]] (glossary), and afterwards the original – or the glossary's
// term – is put back. A placeholder the model lost or changed is caught: the job does not hand out
// a wrong number.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

type uShield struct {
	text   string            // the text with placeholders
	values map[string]string // placeholder -> what comes back
	order  []string
	plain  string // the text without the placeholders: is anything left to translate?
}

type uSpan struct {
	start, end int
	kind       byte   // Z, N, G
	value      string // what comes back (the original, or the glossary's target)
}

var (
	uTakenRE = regexp.MustCompile(`⟦/?\d+⟧|\[\[[A-Z][A-Z_]*_\d+(?:v\d+)?\]\]`)
	// in order: the first rule that takes a place keeps it
	uFactRules = []*regexp.Regexp{
		regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`),
		regexp.MustCompile(`(?i)\bhttps?://\S+|\bwww\.\S+`),
		regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,7}(?: ?[A-Z0-9]{1,3})?\b`),
		regexp.MustCompile(`\b[A-Z]{4}(?:DE|AT|CH|FR|IT|NL|BE|LU|ES|GB|US|PL|CZ|DK|SE|NO|FI|IE|PT|LI)[A-Z0-9]{2}(?:[A-Z0-9]{3})?\b`),
		regexp.MustCompile(`\b[A-Z]{1,5}-\d{2,}(?:-\d+)*\b`),
		regexp.MustCompile(`§§?\s?\d+[a-z]?(?:\s(?:Abs\.|Absatz)\s\d+)?(?:\s(?:BGB|HGB|KWG|GwG|ZAG|AO|StGB|ZPO|UStG|EStG))?`),
		uDateRE,
		uAmountRE,
		uPercentRE,
		regexp.MustCompile(`\b\d{5}\s[A-ZÄÖÜ][a-zäöüß]+(?:[- ][A-ZÄÖÜ][a-zäöüß]+)?`), // postcode and town
	}
	uNumberRE = regexp.MustCompile(`\d+(?:[.,']\d+)*`)
	// an amount and a percentage get their own placeholder ([[B1]], [[P1]]): »auf [[P1]]« is »to«
	uAmountRE  = regexp.MustCompile(`(?:EUR|USD|CHF|GBP|€|\$)\s?\d[\d.,']*(?:\s?(?:Mio\.|Mrd\.|Tsd\.))?|\d[\d.,']*(?:\s?(?:Mio\.|Mrd\.|Tsd\.))?\s?(?:€|EUR|USD|CHF)\b`)
	uPercentRE = regexp.MustCompile(`\d[\d.,]*\s?%(?:\s?p\.\s?a\.)?`)
	// a bank's or savings bank's name (»Musterbank«, »Musterbank Nord«), not the words for one
	uBankNameRE = regexp.MustCompile(`\b[A-ZÄÖÜ][a-zäöüß]+(?:bank|sparkasse|kasse)\b(?:\s(?:Nord|Süd|Ost|West|Mitte))?`)
	uBankWords  = map[string]bool{"Hausbank": true, "Zentralbank": true, "Notenbank": true, "Großbank": true, "Direktbank": true, "Onlinebank": true,
		"Filialbank": true, "Privatbank": true, "Geschäftsbank": true, "Partnerbank": true, "Empfängerbank": true, "Absenderbank": true,
		"Kundenbank": true, "Datenbank": true, "Sitzbank": true, "Werkbank": true, "Sparkasse": true, "Krankenkasse": true, "Kasse": true,
		"Bundesbank": true, "Landesbank": true, "Förderbank": true, "Investmentbank": true, "Bausparkasse": true, "Pensionskasse": true}
	uNameRules = []*regexp.Regexp{
		// street and number
		regexp.MustCompile(`\b[A-ZÄÖÜ][a-zäöüß]+(?:[- ][A-ZÄÖÜ][a-zäöüß]+)*(?:straße|strasse|str\.|weg|allee|gasse|platz|ring|damm|ufer|chaussee|steig|pfad|markt)\s\d+\s?[a-z]?\b`),
		// a company: capitalised words before its legal form
		regexp.MustCompile(`(?:[A-ZÄÖÜ][\wäöüßÄÖÜ&.'-]*\s){1,2}(?:GmbH & Co\. KG|GmbH|gGmbH|AG|KG|KGaA|SE|OHG|eG|e\.\s?V\.|mbH|Ltd\.?|Inc\.?|LLC|PLC|S\.A\.)(?:\s|$|[,.;:)])`),
		// a known first name and the surname
		regexp.MustCompile(`\b(?:` + uFirstNames + `)\s[A-ZÄÖÜ][a-zäöüß]+(?:-[A-ZÄÖÜ][a-zäöüß]+)?`),
	}
	// after a salutation or a role: the name (the salutation itself is translated)
	uNameAfterRE = regexp.MustCompile(`\b(?:Frau|Herrn?|Hr\.|Fr\.|Dr\.|Prof\.|Mr\.?|Mrs\.?|Ms\.?|Berater(?:in)?|Ansprechpartner(?:in)?|Kundenbetreuer(?:in)?)\s((?:Dr\.\s)?[A-ZÄÖÜ][a-zäöüß]+(?:-[A-ZÄÖÜ][a-zäöüß]+)?(?:\s[A-ZÄÖÜ][a-zäöüß]{2,}(?:-[A-ZÄÖÜ][a-zäöüß]+)?)?)`)
	// a form's field for a name or an address: its value (OCR rows keep label and value together)
	uFieldRE = regexp.MustCompile(`(?m)(?:Name|Vorname|Nachname|Kontoinhaber(?:in)?|Inhaber(?:in)?|Firma|Anschrift|Adresse|Darlehensnehmer(?:in)?)[^:\n]{0,30}:[ \t]*([^\n]+?)[ \t]*$`)
	// words that start a sentence, not a name
	uNotName = map[string]bool{"Die": true, "Der": true, "Das": true, "Den": true, "Dem": true, "Des": true, "Ihre": true, "Ihr": true,
		"Unsere": true, "Unser": true, "Zwischen": true, "Bei": true, "Von": true, "Mit": true, "Für": true, "Und": true, "The": true,
		"Sehr": true, "Liebe": true, "Lieber": true, "Hallo": true, "An": true, "Zur": true, "Zum": true, "Im": true, "In": true}
	uShieldTokenRE = regexp.MustCompile(`\[\[\s*([ZNGDBP])\s*(\d+)\s*\]\]`)
	// a date also as day and month's name (»1. April«, »1. April 2027«, »April 1, 2027«)
	uDateRE = regexp.MustCompile(`\b\d{1,2}\.\d{1,2}\.(?:\d{4}|\d{2})\b|\b\d{4}-\d{2}-\d{2}\b|\b\d{1,2}:\d{2}(?:\sUhr)?` +
		`|\b\d{1,2}\.\s?(?:Januar|Jänner|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember)(?:\s\d{4})?` +
		`|\b(?:January|February|March|April|May|June|July|August|September|October|November|December)\s\d{1,2}(?:st|nd|rd|th)?(?:,\s\d{4})?\b` +
		`|\b\d{1,2}(?:st|nd|rd|th)?\s(?:January|February|March|April|May|June|July|August|September|October|November|December)(?:\s\d{4})?\b`)
)

const uFirstNames = `Anna|Andrea|Alexander|Andreas|Angelika|Birgit|Brigitte|Christian|Christina|Claudia|Daniel|Daniela|David|Elena|Elisabeth|Emma|Erika|` +
	`Eva|Felix|Florian|Frank|Gabriele|Hans|Heike|Helga|Jan|Jana|Jens|Johanna|Jonas|Julia|Jürgen|Karin|Katharina|Klaus|Laura|Lena|Lukas|Maria|` +
	`Marie|Markus|Martin|Max|Michael|Monika|Nina|Paul|Peter|Petra|Ralf|Sabine|Sandra|Sarah|Sebastian|Stefan|Stephan|Susanne|Thomas|Tobias|Ursula|` +
	`Uwe|Wolfgang|John|Jane|Mary|James|Robert|Linda|William|Elizabeth|Sophie|Leon|Lisa|Tim|Tom`

// uProtect: the text with placeholders for what must stay. Glossary terms of the target language
// only when translating.
func uProtect(text string, o uOpts) *uShield {
	var spans []uSpan
	taken := func(s, e int) bool {
		for _, x := range spans {
			if s < x.end && e > x.start {
				return true
			}
		}
		return false
	}
	add := func(s, e int, kind byte, value string) {
		if s < e && !taken(s, e) {
			spans = append(spans, uSpan{s, e, kind, value})
		}
	}
	for _, m := range uTakenRE.FindAllStringIndex(text, -1) {
		spans = append(spans, uSpan{m[0], m[1], 0, ""}) // marks and PII placeholders stay as they are
	}
	for _, re := range uFactRules {
		for _, m := range re.FindAllStringIndex(text, -1) {
			s, e := m[0], m[1]
			// not the comma or full stop after it (a sentence's end); »p.a.« and »Mio.« stay
			for e > s && (strings.ContainsRune(" ,;:)'", rune(text[e-1])) || text[e-1] == '.' && e-2 >= s && text[e-2] >= '0' && text[e-2] <= '9') {
				e--
			}
			kind := byte('Z')
			switch re {
			case uDateRE:
				kind = 'D'
			case uAmountRE:
				kind = 'B'
			case uPercentRE:
				kind = 'P'
			}
			add(s, e, kind, text[s:e])
		}
	}
	for _, m := range uFieldRE.FindAllStringSubmatchIndex(text, -1) {
		add(m[2], m[3], 'N', text[m[2]:m[3]])
	}
	for _, re := range uNameRules {
		for _, m := range re.FindAllStringIndex(text, -1) {
			s, e := m[0], m[1]
			for e > s && strings.ContainsRune(" ,;:)", rune(text[e-1])) {
				e--
			}
			// leading words of a sentence are not part of a company's name
			for {
				word := text[s:]
				if i := strings.IndexByte(word, ' '); i > 0 && uNotName[word[:i]] && s+i+1 < e {
					s += i + 1
					continue
				}
				break
			}
			add(s, e, 'N', text[s:e])
		}
	}
	for _, m := range uNameAfterRE.FindAllStringSubmatchIndex(text, -1) {
		add(m[2], m[3], 'N', text[m[2]:m[3]])
	}
	for _, m := range uBankNameRE.FindAllStringIndex(text, -1) {
		name := text[m[0]:m[1]]
		if first, _, _ := strings.Cut(name, " "); !uBankWords[first] {
			add(m[0], m[1], 'N', name)
		}
	}
	if o.Kind != "verbessern" {
		for _, t := range termsIn(uWithBankTerms(o.Terms), o.To, text) {
			for _, m := range uTermRE(t.Source).FindAllStringSubmatchIndex(text, -1) {
				add(m[2], m[3], 'G', t.Target)
			}
		}
	}
	// what is left: plain numbers
	for _, m := range uNumberRE.FindAllStringIndex(text, -1) {
		add(m[0], m[1], 'Z', text[m[0]:m[1]])
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	sh := &uShield{values: map[string]string{}}
	var b, plain strings.Builder
	at, n := 0, map[byte]int{}
	for _, x := range spans {
		b.WriteString(text[at:x.start])
		plain.WriteString(text[at:x.start])
		if x.kind == 0 {
			b.WriteString(text[x.start:x.end])
		} else {
			n[x.kind]++
			tok := fmt.Sprintf("[[%c%d]]", x.kind, n[x.kind])
			sh.values[tok] = x.value
			sh.order = append(sh.order, tok)
			b.WriteString(tok)
		}
		plain.WriteString(" ")
		at = x.end
	}
	b.WriteString(text[at:])
	plain.WriteString(text[at:])
	sh.text, sh.plain = b.String(), plain.String()
	return sh
}

// literal: the text with each glossary term replaced by its fixed translation and everything else
// as it is, and what the answer must contain unchanged (each value, name and term's translation, as
// often as in that text).
func (sh *uShield) literal(text string) (string, map[string]int) {
	out := sh.text
	for _, tok := range sh.order {
		v := sh.values[tok]
		if tok[2] == 'G' {
			out = strings.Replace(out, tok, v, 1)
		}
	}
	for _, tok := range sh.order {
		if tok[2] != 'G' {
			out = strings.Replace(out, tok, sh.values[tok], 1)
		}
	}
	want := map[string]int{}
	for _, tok := range sh.order {
		if v := sh.values[tok]; v != "" {
			want[v] = strings.Count(out, v)
		}
	}
	return out, want
}

// keepTerms: the text with values and names as they are and only the glossary terms as
// placeholders, and the shield that puts the terms' translations back. A text half in the source
// language and half in the target one (»Kontoführung current account«) the models leave as it is
// (acceptance beta 75: Apple kept »Kontoführung«, »gesunken auf«).
func (sh *uShield) keepTerms() *uShield {
	sub := &uShield{text: sh.text, values: map[string]string{}, plain: sh.plain}
	for _, tok := range sh.order {
		if tok[2] != 'G' {
			sub.text = strings.Replace(sub.text, tok, sh.values[tok], 1)
		}
	}
	for _, tok := range sh.order {
		if tok[2] == 'G' {
			sub.values[tok] = sh.values[tok]
			sub.order = append(sub.order, tok)
		}
	}
	return sub
}

// uSameWords: words of five letters and more that are the same in German and English; they may
// stay in a translation.
var uSameWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("service status online information system software hotel manager marketing budget export import premium standard material person position partner analyse normal global digital optional minimal maximal total formular adresse") {
		uSameWords[w] = true
	}
}

var uLongWordRE = regexp.MustCompile(`\pL{5,}`)

// uSourceCheck: off in tests whose stand-in models answer with the text they got.
var uSourceCheck = true

// uSourceLeft: words of the original still in the translation – a piece half translated
// (acceptance beta 75: »Kontoführung current account«, »arranged overdraft (Aufschlag)«,
// »default rate gesunken auf 0,8 %«). Only a word that looks German counts (uGermanWord): an
// English word in a German text (»Compliance«, »Limit«, »girocard«) may stay. Names, values,
// abbreviations in capitals and a line with digits the translation kept whole (an address, place
// and date) do not count (beta 77: false notes on amounts and address blocks).
func uSourceLeft(o uOpts, source, result string) []string {
	if !uSourceCheck || o.Kind == "verbessern" || (o.From != "" && o.From == o.To) {
		return nil
	}
	sh := uProtect(source, o)
	own := map[string]bool{}
	for tok, v := range sh.values {
		if tok[2] != 'G' {
			for _, w := range uLongWordRE.FindAllString(v, -1) {
				own[w] = true
			}
		}
	}
	kept := map[string]bool{}
	resultLines := map[string]bool{}
	for _, l := range strings.Split(result, "\n") {
		resultLines[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(source, "\n") {
		if l = strings.TrimSpace(l); l != "" && strings.ContainsAny(l, "0123456789") && resultLines[l] {
			for _, w := range uLongWordRE.FindAllString(l, -1) {
				kept[w] = true
			}
		}
	}
	inResult := map[string]bool{}
	for _, w := range uLongWordRE.FindAllString(result, -1) {
		inResult[w] = true
	}
	var left []string
	seen := map[string]bool{}
	for _, w := range uLongWordRE.FindAllString(sh.plain, -1) {
		// an abbreviation in capitals (IBAN, SEPA, KYC) stays in every language
		if seen[w] || own[w] || kept[w] || uSameWords[strings.ToLower(w)] || !inResult[w] || strings.ToUpper(w) == w || !uGermanWord(w) {
			continue
		}
		seen[w] = true
		left = append(left, w)
	}
	return left
}

// uGermanWord: a word of the German original that looks German, not like an English word used in
// German: an umlaut or ß, a German part (»sch«, »tz«, »konto«, »weise« …), a German ending (-ung, -keit, -heit, -lich, -isch, -ig, -en
// and others) or a past participle (ge…t).
func uGermanWord(w string) bool {
	l := strings.ToLower(w)
	if strings.ContainsAny(l, "äöüß") {
		return true
	}
	for _, part := range []string{"sch", "tz", "konto", "weise", "haber", "zahl", "kredit", "steuer", "betrag", "auftrag", "pflicht", "zeit", "nehmer", "geber"} {
		if strings.Contains(l, part) {
			return true
		}
	}
	for _, end := range []string{"ung", "ungen", "keit", "heit", "schaft", "lich", "isch", "chen", "bar", "los", "ig", "en", "lage", "zins", "frist"} {
		if strings.HasSuffix(l, end) {
			return true
		}
	}
	if strings.HasPrefix(l, "ge") && utf8.RuneCountInString(l) >= 6 && strings.HasSuffix(l, "t") {
		return true
	}
	return false
}

// uRepairValues: a value with digits the model wrote in its own way – »11.25 %« for »11,25 %«,
// »31/03/2027« for »31.03.2027«, »1000« for »1.000« – back as it was: the same digits in the same
// order, only separators and spaces between them changed (acceptance beta 77: short texts failed
// on »ein Wert fehlt«). Other forms (»March 31, 2027«) stay and the answer is not taken.
func uRepairValues(answer string, want map[string]int) string {
	for v, n := range want {
		if !strings.ContainsAny(v, "0123456789") || strings.Count(answer, v) >= n {
			continue
		}
		var pat strings.Builder
		for _, part := range uDigitPartRE.FindAllString(v, -1) {
			switch {
			case part[0] >= '0' && part[0] <= '9':
				pat.WriteString(part)
			case strings.Trim(part, " \u00a0\u202f.,/'’-%") == "":
				if strings.Contains(part, "%") {
					pat.WriteString(`[\s\x{a0}\x{202f}]?%`)
				} else {
					pat.WriteString(`[\s\x{a0}\x{202f}.,/'’-]{0,2}`)
				}
			default:
				pat.WriteString(regexp.QuoteMeta(part))
			}
		}
		re, err := regexp.Compile(pat.String())
		if err != nil {
			continue
		}
		var b strings.Builder
		at := 0
		for _, m := range re.FindAllStringIndex(answer, -1) {
			// a whole number, not a part of a longer one
			if (m[0] > 0 && uIsDigit(answer[m[0]-1])) || (m[1] < len(answer) && uIsDigit(answer[m[1]])) {
				continue
			}
			b.WriteString(answer[at:m[0]])
			b.WriteString(v)
			at = m[1]
		}
		b.WriteString(answer[at:])
		answer = b.String()
	}
	return answer
}

var uDigitPartRE = regexp.MustCompile(`\d+|\D+`)

func uIsDigit(c byte) bool { return c >= '0' && c <= '9' }

// uKeeps: every value of want is in the answer at least as often as in the text sent.
func uKeeps(answer string, want map[string]int) bool {
	for v, n := range want {
		if strings.Count(answer, v) < n {
			return false
		}
	}
	return true
}

// empty: nothing in the text a model has to translate (only numbers, names and marks).
func (sh *uShield) empty() bool {
	return !regexp.MustCompile(`\pL{2,}`).MatchString(sh.plain)
}

// restore: the originals back. False when a placeholder is missing, doubled or changed.
func (sh *uShield) restore(out string) (string, bool) {
	seen := map[string]int{}
	res := uShieldTokenRE.ReplaceAllStringFunc(out, func(t string) string {
		m := uShieldTokenRE.FindStringSubmatch(t)
		tok := "[[" + m[1] + m[2] + "]]"
		v, ok := sh.values[tok]
		if !ok {
			seen["?"]++
			return t
		}
		seen[tok]++
		return v
	})
	if seen["?"] > 0 {
		return "", false
	}
	for _, tok := range sh.order {
		if seen[tok] != 1 {
			return "", false
		}
	}
	// »11,25 % p.a.« at a sentence's end: the model adds the full stop the value already has
	for _, tok := range sh.order {
		if v := sh.values[tok]; strings.HasSuffix(v, ".") && strings.HasSuffix(v, "a.") || strings.HasSuffix(v, "Mio.") || strings.HasSuffix(v, "Mrd.") || strings.HasSuffix(v, "Tsd.") {
			res = strings.ReplaceAll(res, v+".", v)
		}
	}
	return res, true
}

// uBankGlossary: the bank's words a translation gets wrong without help (acceptance of 08.12.2026:
// »Ausfallquote« became »failure rate«, »geduldete Überziehung« »approved overdraft«); only those
// with one meaning. The user's glossary comes first.
var uBankGlossary = []uTerm{
	{"Ausfallquote", "default rate", "en"}, {"Ausfallwahrscheinlichkeit", "probability of default", "en"},
	{"geduldete Überziehung", "tolerated overdraft", "en"}, {"eingeräumte Überziehung", "arranged overdraft", "en"},
	{"Kontoführungsentgelt", "account maintenance fee", "en"}, {"Kreditrahmen", "credit limit", "en"},
	{"gewünschter Rahmen", "requested limit", "en"}, {"Verfügungsrahmen", "credit limit", "en"},
	{"Kontokorrentkredit", "overdraft facility", "en"}, {"Sollzins", "debit interest rate", "en"},
	{"wirtschaftlich Berechtigter", "beneficial owner", "en"}, {"Geldwäscheprüfung", "anti-money laundering review", "en"},
	// acceptance beta 73: Apple left both in an Excel sheet as they were
	{"Dispositionskredit", "arranged overdraft", "en"}, {"Girokonto", "current account", "en"}, {"Dauerauftrag", "standing order", "en"},
}

// uBankHints: what a language model is told about words whose translation depends on the text.
const uBankHints = " Fachbegriffe einer Bank: „Stichtag“ ist in Berichten „reporting date“, in Schreiben „effective date“;" +
	" „Rahmen“ eines Kredits ist „limit“; „Leistung“ in einem Preisverzeichnis ist „service“; „Summe“ ist „total“;" +
	" „Kontoführung“ ist „account maintenance“; „bis zum“ vor einem Datum ist „by“, „ab dem“ ist „from“ bzw. „as of“;" +
	" „zum [Datum]“ (wann etwas gilt) ist „as of [Datum]“, „auf 11,25 %“ (der neue Stand) ist „to 11,25 %“ – nie umgekehrt."

func uWithBankTerms(terms []uTerm) []uTerm {
	own := map[string]bool{}
	for _, t := range terms {
		own[strings.ToLower(strings.TrimSpace(t.Source))+"|"+t.Lang] = true
	}
	out := append([]uTerm{}, terms...)
	for _, t := range uBankGlossary {
		if !own[strings.ToLower(t.Source)+"|"+t.Lang] && !own[strings.ToLower(t.Source)+"|"] {
			out = append(out, t)
		}
	}
	return out
}

// uShieldNote: what a language model is told about the placeholders.
const uShieldNote = " Platzhalter stehen für Werte: [[Z1]] eine Zahl, [[D1]] ein Datum, [[B1]] einen Betrag, [[P1]] einen Prozentsatz, [[N1]] einen Namen, [[G1]] einen festen Begriff;" +
	" übersetze die Wörter davor passend (»bis zum [[D1]]« = »by [[D1]]«, »auf [[P1]]« = »to [[P1]]«);" +
	" übernimm jeden genau einmal, Zeichen für Zeichen, an die passende Stelle; übersetze, ändere oder erfinde keine Platzhalter."

// uFormal: »Formell« has to change an informal salutation, also when the model kept it.
var uInformalRE = regexp.MustCompile(`(?i)^(\s*)(?:hallo|hi|hey|servus|moin|guten tag)\s+(herr|frau)\s+([^\n,!]+)[,!]?`)

func uFormal(o uOpts, text string) string {
	if o.Style != "formell" || (o.Kind != "verbessern" && o.To != "de") {
		return text
	}
	return uInformalRE.ReplaceAllStringFunc(text, func(s string) string {
		m := uInformalRE.FindStringSubmatch(s)
		words := strings.Fields(m[3])
		for i, w := range words {
			r := []rune(w)
			words[i] = strings.ToUpper(string(r[:1])) + string(r[1:])
		}
		m[3] = strings.Join(words, " ")
		if strings.EqualFold(m[2], "frau") {
			return m[1] + "Sehr geehrte Frau " + m[3] + ","
		}
		return m[1] + "Sehr geehrter Herr " + m[3] + ","
	})
}

// uTermRE: a glossary term in the text, also with another ending (»der wirtschaftlich Berechtigte«
// for »wirtschaftlich Berechtigter«, »Sollzinses« for »Sollzins«).
func uTermRE(source string) *regexp.Regexp {
	words := strings.Fields(source)
	last := words[len(words)-1]
	if r := []rune(last); len(r) > 5 {
		for _, end := range []string{"er", "en", "es", "em", "e", "n", "s"} {
			if strings.HasSuffix(last, end) {
				last = strings.TrimSuffix(last, end)
				break
			}
		}
	}
	quoted := make([]string, len(words))
	for i, w := range words[:len(words)-1] {
		quoted[i] = regexp.QuoteMeta(w)
	}
	quoted[len(words)-1] = regexp.QuoteMeta(last) + `\pL{0,3}`
	return regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(` + strings.Join(quoted, `\s+`) + `)(?:[^\pL\pN]|$)`)
}
