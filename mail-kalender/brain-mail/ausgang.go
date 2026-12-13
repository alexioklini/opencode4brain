package main

// Writing (phase 2): new mails, replies, forwards, appointments, changes and answers to
// invitations. Nothing goes out on the model's word alone:
//
//   - Something that reaches nobody but the user (an own appointment without attendees, an answer
//     to an invitation without a message to the organizer) is done at once.
//   - Something that reaches others goes out at once only when every one of them is on the central
//     allow-list of the LLM router (freigabeliste.go) – whole domains or single addresses, kept per
//     team by the router's administrator. Otherwise, or with --entwurf, it waits in the outbox
//     (»Ausgang«) until the user sends, changes or drops it in the window (terminal, desktop app,
//     Brain Agent): the plugin opencode4brain shows recipients, subject and text there and runs
//     `brain-mail ausgang senden <id> --hash <hash>` with a release of the kind »fenster«, which
//     the model cannot make (freigabe.go). The hash binds the release to what the user saw.
//
// The model writes the mail into a file with its `write` tool (»Mail-Datei«, parseDraftFile): a
// placeholder of the PII protection is turned back there into the real value unchanged, whatever
// characters it has – a value in a shell argument would have to be quoted for the shell. The
// outbox keeps the real values on this device only (<results>/ausgang, only for this user).

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Kinds of what is written (Outgoing.Art).
const (
	artMailNeu          = "mail-neu"
	artMailAntworten    = "mail-antworten"
	artMailAllen        = "mail-allen"
	artMailWeiterleiten = "mail-weiterleiten"
	artTerminNeu        = "termin-neu"
	artTerminAendern    = "termin-aendern"
	artTerminAntwort    = "termin-antwort"
)

// Outgoing: one thing to write, as the file gave it and as the outbox keeps it.
type Outgoing struct {
	Art   string `json:"art"`
	Bezug string `json:"bezug,omitempty"` // id of the mail answered or forwarded, of the appointment changed or answered
	// BezugBetreff: the subject of the mail or appointment answered (shown to the user, worked out by the source)
	BezugBetreff string   `json:"bezug_betreff,omitempty"`
	An           []string `json:"an,omitempty"`
	Cc           []string `json:"cc,omitempty"`
	Bcc          []string `json:"bcc,omitempty"`
	Betreff      string   `json:"betreff,omitempty"`
	Text         string   `json:"text,omitempty"`
	Anhaenge     []Datei  `json:"anhaenge,omitempty"`
	// Originale: the attachments of the mail forwarded (they go along); OhneOriginal: the names of
	// those the user took away (»Ohne-Anhang: …«, Outlook only)
	Originale    []Datei  `json:"originale,omitempty"`
	OhneOriginal []string `json:"ohne_original,omitempty"`
	// appointments
	Beginn     string   `json:"beginn,omitempty"` // RFC 3339, local time
	Ende       string   `json:"ende,omitempty"`
	Ganztags   bool     `json:"ganztags,omitempty"`
	Ort        string   `json:"ort,omitempty"`
	Teilnehmer []string `json:"teilnehmer,omitempty"`
	Raeume     []string `json:"raeume,omitempty"`
	Kalender   string   `json:"kalender,omitempty"`
	// answers to invitations: zusage, absage, vorbehalt; Nachricht: the organizer is told
	Antwort   string `json:"antwort,omitempty"`
	Nachricht bool   `json:"nachricht,omitempty"`
	// set holds the fields the file of a change named (termin-aendern changes only those)
	Felder []string `json:"felder,omitempty"`
}

// Datei: a file to attach; size and content (Sha256) are part of what the user approves.
// Pruefen: why it may go only with the user's approval in the window (anhaenge.go): »ausserhalb«
// (not in a folder of this chat), »ergebnisse« (brain-mail's own files: other mails' content).
type Datei struct {
	Pfad    string `json:"pfad,omitempty"`
	Name    string `json:"name"`
	Groesse int64  `json:"groesse"`
	Sha256  string `json:"sha256,omitempty"`
	Pruefen string `json:"pruefen,omitempty"`
}

func (o Outgoing) isMail() bool { return strings.HasPrefix(o.Art, "mail-") }

func timeOf(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

func (o Outgoing) start() time.Time { t, _ := time.Parse(time.RFC3339, o.Beginn); return t }
func (o Outgoing) end() time.Time   { t, _ := time.Parse(time.RFC3339, o.Ende); return t }

func (o Outgoing) named(field string) bool {
	if o.Art != artTerminAendern {
		return true
	}
	for _, f := range o.Felder {
		if f == field {
			return true
		}
	}
	return false
}

// ---- the file the model writes ----------------------------------------------------------------

// draftKeys: the header lines of a Mail-Datei or Termin-Datei, by every name they may have.
var draftKeys = map[string]string{
	"an": "an", "to": "an", "empfänger": "an", "empfaenger": "an",
	"cc": "cc", "kopie": "cc",
	"bcc": "bcc", "blindkopie": "bcc",
	"betreff": "betreff", "subject": "betreff", "titel": "betreff",
	"anhang": "anhang", "anhänge": "anhang", "anhaenge": "anhang", "attachment": "anhang",
	"beginn": "beginn", "start": "beginn", "von": "beginn",
	"ende": "ende", "end": "ende", "bis": "ende",
	"dauer": "dauer",
	"ort":   "ort", "location": "ort",
	"teilnehmer": "teilnehmer", "attendees": "teilnehmer", "einladen": "teilnehmer",
	"räume": "raeume", "raeume": "raeume", "raum": "raeume", "rooms": "raeume", "room": "raeume", "ressourcen": "raeume",
	"ganztags": "ganztags", "ganztägig": "ganztags", "ganztaegig": "ganztags",
	"kalender":    "kalender",
	"ohne-anhang": "ohne", "ohneanhang": "ohne",
}

var headerLine = regexp.MustCompile(`^([A-Za-zÄÖÜäöü-]+)\s*:\s?(.*)$`)

// parseDraftFile: header lines (»An: …«, »Betreff: …«), a blank line, then the text. art decides
// which headers are allowed; at says how relative dates are read.
func parseDraftFile(data []byte, art string, at time.Time) (Outgoing, error) {
	o := Outgoing{Art: art}
	text := strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), "\uFEFF")
	lines := strings.Split(text, "\n")
	values := map[string][]string{}
	i := 0
	for ; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t")
		if line == "" {
			i++
			break
		}
		m := headerLine.FindStringSubmatch(line)
		if m == nil {
			return o, fail("eingabe", "Zeile %d der Datei ist keine Kopfzeile wie »Betreff: …«. Zuerst die Kopfzeilen, dann eine Leerzeile, dann der Text.", i+1)
		}
		key, ok := draftKeys[strings.ToLower(m[1])]
		if !ok {
			return o, fail("eingabe", "Die Kopfzeile »%s« gibt es nicht.", m[1])
		}
		values[key] = append(values[key], strings.TrimSpace(m[2]))
	}
	o.Text = strings.TrimRight(strings.Join(lines[min(i, len(lines)):], "\n"), " \t\n")
	mailKeys := map[string]bool{"an": true, "cc": true, "bcc": true, "betreff": true, "anhang": true, "ohne": true}
	eventKeys := map[string]bool{"betreff": true, "beginn": true, "ende": true, "dauer": true, "ort": true, "teilnehmer": true,
		"raeume": true, "ganztags": true, "kalender": true, "anhang": true}
	for key := range values {
		switch {
		case o.isMail() && !mailKeys[key]:
			return o, fail("eingabe", "»%s« gehört in eine Termin-Datei, nicht in eine Mail.", key)
		case art == artTerminAntwort && key != "betreff":
			return o, fail("eingabe", "Eine Antwort auf eine Einladung hat nur einen Text, keine Kopfzeile »%s«.", key)
		case !o.isMail() && !eventKeys[key]:
			return o, fail("eingabe", "»%s« gehört in eine Mail-Datei, nicht zu einem Termin.", key)
		}
		o.Felder = append(o.Felder, key)
	}
	sort.Strings(o.Felder)
	one := func(key string) string { return strings.TrimSpace(strings.Join(values[key], " ")) }
	people := func(key string) ([]string, error) {
		var out []string
		for _, v := range values[key] {
			list, err := parsePeople(v)
			if err != nil {
				return nil, err
			}
			out = append(out, list...)
		}
		return out, nil
	}
	var err error
	if o.An, err = people("an"); err != nil {
		return o, err
	}
	if o.Cc, err = people("cc"); err != nil {
		return o, err
	}
	if o.Bcc, err = people("bcc"); err != nil {
		return o, err
	}
	if o.Teilnehmer, err = people("teilnehmer"); err != nil {
		return o, err
	}
	if o.Raeume, err = people("raeume"); err != nil {
		return o, err
	}
	o.Betreff, o.Ort, o.Kalender = one("betreff"), one("ort"), one("kalender")
	for _, p := range values["anhang"] {
		if p == "" {
			continue
		}
		f, err := attachFile(p)
		if err != nil {
			return o, err
		}
		o.Anhaenge = append(o.Anhaenge, f)
	}
	if err := attachLimits(o.Anhaenge); err != nil {
		return o, err
	}
	for _, name := range values["ohne"] {
		if name = strings.TrimSpace(name); name != "" {
			o.OhneOriginal = append(o.OhneOriginal, name)
		}
	}
	if v := strings.ToLower(one("ganztags")); v != "" {
		o.Ganztags = v == "ja" || v == "1" || v == "true" || v == "yes"
	}
	if !o.isMail() && art != artTerminAntwort {
		if err := o.readTimes(one("beginn"), one("ende"), one("dauer"), at); err != nil {
			return o, err
		}
	}
	return o, o.check()
}

// readTimes: Beginn, Ende or Dauer (minutes) into RFC 3339; an all-day appointment by days.
func (o *Outgoing) readTimes(begin, end, minutes string, at time.Time) error {
	if begin == "" {
		if o.Art == artTerminNeu {
			return fail("eingabe", "»Beginn: JJJJ-MM-TT HH:MM« fehlt.")
		}
		if end != "" || minutes != "" {
			return fail("eingabe", "Mit »Ende« oder »Dauer« gehört auch »Beginn« in die Datei.")
		}
		return nil
	}
	b, err := parseWhen(begin, at)
	if err != nil {
		return err
	}
	var e time.Time
	switch {
	case end != "":
		if e, err = parseWhen(end, at); err != nil {
			return err
		}
		if o.Ganztags && e.Hour() == 0 && e.Minute() == 0 && !e.After(b) {
			e = e.AddDate(0, 0, 1) // »Ende: 2031-03-11« of an all-day appointment: that whole day
		}
	case minutes != "":
		n, err := strconv.Atoi(minutes)
		if err != nil || n < 5 || n > 24*60*14 {
			return fail("eingabe", "»Dauer« ist eine Zahl von Minuten (ab 5).")
		}
		e = b.Add(time.Duration(n) * time.Minute)
	case o.Ganztags:
		e = b.AddDate(0, 0, 1)
	default:
		e = b.Add(time.Hour)
	}
	if o.Ganztags {
		b = time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, b.Location())
		e = time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, e.Location())
		if !e.After(b) {
			e = b.AddDate(0, 0, 1)
		}
	}
	if !e.After(b) {
		return fail("eingabe", "Das Ende liegt nicht nach dem Beginn.")
	}
	o.Beginn, o.Ende = b.Format(time.RFC3339), e.Format(time.RFC3339)
	if o.Art == artTerminAendern {
		for _, f := range []string{"beginn", "ende"} {
			if !o.named(f) {
				o.Felder = append(o.Felder, f)
			}
		}
		sort.Strings(o.Felder)
	}
	return nil
}

// parseWhen: a day as parseDay reads it, with an optional time (»2031-03-11 10:00«, »morgen 14:30«).
func parseWhen(s string, at time.Time) (time.Time, error) {
	s = strings.TrimSpace(strings.Replace(s, "T", " ", 1))
	day, clock, _ := strings.Cut(s, " ")
	if strings.HasSuffix(strings.ToLower(s), "uhr") {
		clock = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(clock, "Uhr"), "uhr"))
	}
	d, err := parseDay(day, at)
	if err != nil || d.IsZero() {
		return time.Time{}, fail("eingabe", "Zeit »%s« nicht verstanden. Erwartet: JJJJ-MM-TT HH:MM.", s)
	}
	if clock = strings.TrimSpace(clock); clock == "" {
		return d, nil
	}
	c, err := parseClock(clock)
	if err != nil {
		return time.Time{}, err
	}
	return clockOn(d, c), nil
}

// parsePeople: »Erika Muster <erika@example.com>, max@example.org; …« – each one with an address.
func parsePeople(s string) ([]string, error) {
	var out []string
	for _, part := range splitPeople(s) {
		a, err := mail.ParseAddress(part)
		if err != nil {
			return nil, fail("eingabe", "»%s« ist keine Mail-Adresse.", part)
		}
		out = append(out, personText(a.Name, strings.ToLower(a.Address)))
	}
	return out, nil
}

// personText: »Name <address>«, the name in quotes when it holds a character that would split it.
func personText(name, addr string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, addr) {
		return addr
	}
	if strings.ContainsAny(name, ",;<>@\"()[]:\\") {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	}
	return name + " <" + addr + ">"
}

// splitPeople: at commas and semicolons outside quotes and <…>.
func splitPeople(s string) []string {
	var out []string
	var b strings.Builder
	quoted, angle := false, false
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == '<':
			angle = true
		case r == '>':
			angle = false
		case (r == ',' || r == ';') && !quoted && !angle:
			flush()
			continue
		}
		b.WriteRune(r)
	}
	flush()
	return out
}

// addressOf: the address of »Name <a@b>« or »a@b«, lower case; "" when there is none.
func addressOf(person string) string {
	if a, err := mail.ParseAddress(person); err == nil {
		return strings.ToLower(a.Address)
	}
	p := strings.ToLower(strings.TrimSpace(person))
	if strings.Count(p, "@") == 1 && !strings.ContainsAny(p, " <>/") {
		return p
	}
	return ""
}

// check: what every kind needs.
func (o Outgoing) check() error {
	switch o.Art {
	case artMailNeu:
		if len(o.An)+len(o.Cc)+len(o.Bcc) == 0 {
			return fail("eingabe", "»An: …« fehlt.")
		}
		if o.Betreff == "" {
			return fail("eingabe", "»Betreff: …« fehlt.")
		}
	case artMailWeiterleiten:
		if len(o.An)+len(o.Cc)+len(o.Bcc) == 0 {
			return fail("eingabe", "»An: …« fehlt: an wen geht die Mail weiter?")
		}
	case artTerminNeu:
		if o.Betreff == "" {
			return fail("eingabe", "»Betreff: …« fehlt.")
		}
	case artTerminAendern:
		if len(o.Felder) == 0 && o.Text == "" {
			return fail("eingabe", "Die Datei nennt nichts, was sich ändern soll.")
		}
	}
	if o.isMail() && o.Text == "" && o.Art != artMailWeiterleiten {
		return fail("eingabe", "Der Text fehlt (nach den Kopfzeilen eine Leerzeile, dann der Text).")
	}
	if len(o.An)+len(o.Cc)+len(o.Bcc)+len(o.Teilnehmer)+len(o.Raeume) > 100 {
		return fail("eingabe", "Höchstens 100 Empfänger auf einmal.")
	}
	return nil
}

// ---- the outbox -------------------------------------------------------------------------------

// Draft: one entry of the outbox.
type Draft struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"` // wartet, gesendet, erledigt, verworfen, fehler
	Quelle   string   `json:"quelle"`
	Sitzung  string   `json:"sitzung,omitempty"`
	Erstellt string   `json:"erstellt"`
	Erledigt string   `json:"erledigt,omitempty"`
	Grund    string   `json:"grund,omitempty"` // why it waits: eine Zeile für den Nutzer
	Fehler   string   `json:"fehler,omitempty"`
	Inhalt   Outgoing `json:"inhalt"`
	// Empfaenger: everyone who gets something, as the source worked it out (for a reply from the
	// original) – what the user approves
	Empfaenger []string `json:"empfaenger"`
	Hash       string   `json:"hash"`
}

const keepDrafts = 7 * 24 * time.Hour

var draftIDRe = regexp.MustCompile(`^a-[0-9a-f]{16}$`)

func outboxDir(w writer) string { return filepath.Join(w.dir, "ausgang") }

// draftHash: over everything the user approves; any change gives another.
func draftHash(d Draft) string {
	body, _ := json.Marshal(struct {
		Inhalt     Outgoing `json:"inhalt"`
		Empfaenger []string `json:"empfaenger"`
		Quelle     string   `json:"quelle"`
	}{d.Inhalt, d.Empfaenger, d.Quelle})
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:16])
}

func newDraftID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "a-" + hex.EncodeToString(b)
}

func saveDraft(w writer, d *Draft) error {
	dir := outboxDir(w)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return failWith(err, "fehler", "Der Ausgang lässt sich nicht anlegen.")
	}
	d.Hash = draftHash(*d)
	body, err := marshalText(d, " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, d.ID+".tmp")
	if err := os.WriteFile(tmp, append(body, '\n'), 0o600); err != nil {
		return failWith(err, "fehler", "Der Entwurf lässt sich nicht speichern.")
	}
	if err := os.Rename(tmp, filepath.Join(dir, d.ID+".json")); err != nil {
		os.Remove(tmp)
		return failWith(err, "fehler", "Der Entwurf lässt sich nicht speichern.")
	}
	return nil
}

func loadDraft(w writer, id string) (Draft, error) {
	var d Draft
	if !draftIDRe.MatchString(id) {
		return d, fail("eingabe", "»%s« ist keine Kennung aus dem Ausgang.", short(id))
	}
	data, err := os.ReadFile(filepath.Join(outboxDir(w), id+".json"))
	if err != nil {
		return d, fail("nicht-gefunden", "Diesen Entwurf gibt es nicht (mehr).")
	}
	if json.Unmarshal(data, &d) != nil || d.ID != id {
		return d, fail("fehler", "Der Entwurf ist beschädigt.")
	}
	return d, nil
}

// listDrafts: newest first; drafts older than keepDrafts are removed on the way.
func listDrafts(w writer) []Draft {
	entries, _ := os.ReadDir(outboxDir(w))
	out := []Draft{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		if info, err := e.Info(); err == nil && w.now().Sub(info.ModTime()) > keepDrafts {
			_ = os.Remove(filepath.Join(outboxDir(w), name))
			continue
		}
		if d, err := loadDraft(w, strings.TrimSuffix(name, ".json")); err == nil {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Erstellt > out[j].Erstellt })
	return out
}

// draftView: what the outbox shows of a draft (model and window alike): content and hash.
func draftView(d Draft) map[string]any {
	return map[string]any{"id": d.ID, "status": d.Status, "art": d.Inhalt.Art, "erstellt": d.Erstellt, "erledigt": d.Erledigt,
		"grund": d.Grund, "fehler": d.Fehler, "empfaenger": d.Empfaenger, "inhalt": d.Inhalt, "hash": draftHash(d)}
}
