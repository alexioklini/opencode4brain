// brain-mail: the user's own mail and calendar for Brain Agent: reading (phase 1) and writing
// (phase 2: mails, replies, forwards, appointments, answers to invitations – sent at once only to
// recipients on the router's allow-list, otherwise after the user's approval in the window;
// ausgang.go, schreiben.go).
//
// One program for both systems: Outlook (classic, over its object model) on Windows, Apple Mail
// and Calendar on the Mac, and Microsoft Graph where a sign-in is set up. The skill
// »mail-kalender« tells the model how to call it through the shell. Plan and reasons:
// docs/plan-mail-kalender.md.
//
//	brain-mail pruefen
//	brain-mail zugriff [--fragen]                          (Mac: what macOS allows; --fragen asks the user)
//	brain-mail mail ordner
//	brain-mail mail suchen [--text T] [--von X] [--betreff X] [--seit D] [--bis D] [--ordner O|alle] [--ungelesen] [--markiert] [--mit-anhang] [--vorschau] [--mit-text] [--max N]
//	brain-mail mail lesen <id> [<id> …] [--max-zeichen N]
//	brain-mail mail anhang <id> --nr N
//	brain-mail mail zeigen <id> | kalender zeigen <id>      (opens it in Outlook, Mail, Calendar or the browser; zeigen.go)
//	brain-mail kalender anhaenge <id> | kalender anhang <id> --nr N   (Outlook only)
//	brain-mail kalender termine [--von D] [--bis D] [--text T] [--person X] [--kalender K] [--max N]
//	brain-mail kalender frei [--personen a@x,b@y] [--raeume r@x|alle] [--von D] [--bis D] [--dauer MIN] [--beginn HH:MM] [--ende HH:MM] [--max N]
//	brain-mail mail neu|antworten <id> [--allen]|weiterleiten <id> --datei F [--entwurf]
//	brain-mail kalender neu|aendern <id> --datei F [--entwurf]
//	brain-mail kalender antworten <id> --antwort zusage|absage|vorbehalt [--datei F] [--ohne-nachricht]
//	brain-mail kalender raeume [--text X]
//	brain-mail ausgang [zeigen|aendern|verwerfen|senden <id>]
//	brain-mail anmelden [--geraetecode] | abmelden          (only for --quelle graph)
//	brain-mail version
//	brain-mail selbsttest [--personen a@x]   (structure only: counts, field names, seconds)
//
// Every command accepts --quelle outlook|apple|graph and --ausgabe - (result on stdout instead
// of a file; for tests and checks only). Results: see output.go. Errors: one JSON line
// {"ok":false,"art":…,"fehler":"<German sentence>"} on stdout, exit code 1–4; 5 (art
// »ausgeschaltet«): no release for this call – the skill is off in the chat (freigabe.go).
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// version: set by build.mjs (-X main.version=<packages.json program.version>).
var version = "dev"

// newSource is replaced in tests.
var newSource = func(c Config) (Source, error) {
	switch c.sourceName() {
	case "graph":
		return newGraph(c, newTokenStore(c)), nil
	case "apple":
		return newApple()
	default:
		return newOutlook()
	}
}

var now = time.Now

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// args: positional words and --flags, flags anywhere (`lesen <id> --max-zeichen 2000` and the other way round).
type args struct {
	pos   []string
	flags map[string]string
}

var boolFlags = map[string]bool{"mit-text": true, "fragen": true, "ungelesen": true, "vorschau": true, "geraetecode": true, "debug": true,
	"markiert": true, "mit-anhang": true, "entwurf": true, "allen": true, "ohne-nachricht": true, "alle": true}

func parseArgs(list []string) (args, error) {
	a := args{flags: map[string]string{}}
	for i := 0; i < len(list); i++ {
		s := list[i]
		if !strings.HasPrefix(s, "--") || s == "--" {
			a.pos = append(a.pos, s)
			continue
		}
		name, value, has := strings.Cut(strings.TrimPrefix(s, "--"), "=")
		if boolFlags[name] {
			if !has {
				value = "1"
			}
		} else if !has {
			if i+1 >= len(list) {
				return a, fail("eingabe", "Bei --%s fehlt der Wert.", name)
			}
			i++
			value = list[i]
		}
		a.flags[name] = value
	}
	return a, nil
}

func (a args) str(name string) string { return strings.TrimSpace(a.flags[name]) }
func (a args) on(name string) bool    { v := a.flags[name]; return v != "" && v != "0" && v != "false" }

func (a args) num(name string, def, min, max int) (int, error) {
	v := a.str(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min {
		return 0, fail("eingabe", "--%s erwartet eine Zahl ab %d.", name, min)
	}
	if n > max {
		n = max
	}
	return n, nil
}

func (a args) day(name string) (time.Time, error) { return parseDay(a.str(name), now()) }

const usage = `Aufruf: brain-mail <Befehl> …
  pruefen
  zugriff [--fragen]   (Mac: Zugriff auf Mail und Kalender; --fragen fragt macOS jetzt)
  mail ordner
  mail suchen [--text T] [--von X] [--betreff X] [--seit D] [--bis D] [--ordner O|alle] [--ungelesen] [--markiert] [--mit-anhang] [--vorschau] [--mit-text] [--max N]
  mail lesen <id> [<id> …] [--max-zeichen N]
  mail anhang <id> --nr N
  mail zeigen <id> | kalender zeigen <id>   (öffnet die Mail oder den Termin im Programm)
  kalender anhaenge <id>
  kalender anhang <id> --nr N
  kalender termine [--von D] [--bis D] [--text T] [--person X] [--kalender K] [--max N]
  kalender frei [--personen a@x,b@y] [--raeume r@x,…|alle] [--von D] [--bis D] [--dauer MIN] [--beginn HH:MM] [--ende HH:MM]
  mail neu --datei F | mail antworten <id> --datei F [--allen] | mail weiterleiten <id> --datei F   [--entwurf]
  kalender neu --datei F | kalender aendern <id> --datei F   [--entwurf]
  kalender antworten <id> --antwort zusage|absage|vorbehalt [--datei F] [--ohne-nachricht]
  kalender raeume [--text X]   (nur Outlook)
  ausgang [--alle] | ausgang zeigen|aendern|verwerfen <id>
  anmelden [--geraetecode] | abmelden   (nur Microsoft 365 über Graph)
Datum D: JJJJ-MM-TT, heute, morgen, gestern, -7d, +14d.`

func run(list []string, stdout, stderr io.Writer) int {
	a, err := parseArgs(splitJoined(list)) // `brain-mail "kalender termine --von D"` too (joined.go)
	if err == nil {
		err = runCommand(a, stdout)
	}
	if err == nil {
		return 0
	}
	f := asFailure(err)
	fmt.Fprintf(stdout, "%s\n", failureLine(f))
	if a.on("debug") && f.Err != nil {
		fmt.Fprintf(stderr, "Ursache: %v\n", f.Err)
	}
	return f.exitCode()
}

func runCommand(a args, stdout io.Writer) error {
	if len(a.pos) == 0 || a.pos[0] == "hilfe" || a.pos[0] == "help" {
		fmt.Fprintln(stdout, usage)
		return nil
	}
	if a.pos[0] == "version" {
		fmt.Fprintln(stdout, version)
		return nil
	}
	c := loadConfig()
	if q := a.str("quelle"); q != "" {
		c.Quelle = strings.ToLower(q)
		if s := c.sourceName(); s != c.Quelle {
			return fail("eingabe", "--quelle kennt outlook, apple und graph.")
		}
	}
	w := writer{stdout: stdout, toStdout: a.str("ausgabe") == "-", dir: resultDir(), now: now}
	if dir := a.str("ausgabe"); dir != "" && dir != "-" {
		w.dir = dir
	}
	command := strings.Join(a.pos, " ")
	// Nothing of mail or calendar without the release of the one who started it (freigabe.go).
	if err := checkFreigabe(c, command, os.Getenv, now()); err != nil {
		return err
	}
	switch {
	case command == "anmelden" || command == "abmelden":
		if c.sourceName() != "graph" {
			return fail("eingabe", "Anmelden gibt es nur für Microsoft 365 (--quelle graph). Outlook und Apple Mail nutzen die Anmeldung des Programms.")
		}
		g := newGraph(c, newTokenStore(c))
		if command == "abmelden" {
			if err := g.store.Delete(); err != nil {
				return failWith(err, "fehler", "Die Anmeldung ließ sich nicht entfernen.")
			}
			return w.plain(map[string]any{"ok": true, "angemeldet": false})
		}
		if err := g.signIn(a.on("geraetecode"), stdout); err != nil {
			return err
		}
		return w.plain(map[string]any{"ok": true, "angemeldet": true})
	}
	src, err := newSource(c)
	if err != nil {
		return err
	}
	if o, ok := src.(*outlook); ok {
		o.roomList = c.Raumliste
	}
	if f := loadFence(c); f != nil { // an acceptance run: only its invented data (sperre.go)
		src = &fenced{src: src, f: *f, dir: c.Dir}
	}
	switch {
	case command == "selbsttest":
		return w.plain(selfTest(src, peopleArg(a)))

	case command == "zugriff":
		// What the system allows; --fragen: ask the user now (Brain Agent's »Zugriff erlauben«).
		// Nothing of the mailbox is read, so the fence has nothing to hold back.
		inner := src
		if f, ok := src.(*fenced); ok {
			inner = f.src
		}
		one, ok := inner.(accessSource)
		if !ok {
			return w.plain(Access{OK: true, Quelle: src.Name(), Noetig: false})
		}
		acc, err := one.Access(a.on("fragen"))
		if err != nil {
			return err
		}
		return w.plain(acc)

	case command == "pruefen":
		st, err := src.Check()
		if err != nil {
			return err
		}
		return w.plain(st)

	case command == "mail ordner":
		list, err := src.Folders()
		if err != nil {
			return err
		}
		return w.result("ordner", len(list), withHint(src, map[string]any{"quelle": src.Name(), "ordner": list}))

	case command == "mail suchen":
		q := MailQuery{Text: a.str("text"), Von: a.str("von"), Betreff: a.str("betreff"), Ordner: a.str("ordner"),
			Ungelesen: a.on("ungelesen"), Vorschau: a.on("vorschau"), Markiert: a.on("markiert"), MitAnhang: a.on("mit-anhang")}
		if (q.Markiert || q.MitAnhang) && src.Name() != "apple" {
			return fail("nicht-moeglich", "--markiert und --mit-anhang gibt es nur auf dem Mac.")
		}
		if q.Max, err = a.num("max", 20, 1, 100); err != nil {
			return err
		}
		if q.Seit, err = a.day("seit"); err != nil {
			return err
		}
		if q.Bis, err = a.day("bis"); err != nil {
			return err
		}
		if q.Seit.IsZero() {
			// Without a start only the last 30 days: a mailbox may hold a hundred thousand mails.
			q.Seit = now().AddDate(0, 0, -30)
		}
		list, err := src.SearchMail(q)
		if err != nil {
			return err
		}
		if a.on("mit-text") {
			// »what do my unread mails say«: search and texts in one step instead of one call per mail
			max, err := a.num("max-zeichen", 2000, 200, 50000)
			if err != nil {
				return err
			}
			ids := make([]string, 0, len(list))
			for _, m := range list {
				ids = append(ids, m.ID)
			}
			texts, err := readMails(src, ids, max)
			if err != nil {
				return err
			}
			return w.result("suchen", len(texts), withHint(src, map[string]any{"quelle": src.Name(), "seit": isoTime(q.Seit), "mails": texts,
				"mehr": len(list) >= q.Max}))
		}
		return w.result("suchen", len(list), withHint(src, map[string]any{"quelle": src.Name(), "seit": isoTime(q.Seit), "treffer": list,
			"mehr": len(list) >= q.Max}))

	case len(a.pos) > 3 && a.pos[0] == "mail" && a.pos[1] == "lesen":
		max, err := a.num("max-zeichen", 4000, 200, 50000)
		if err != nil {
			return err
		}
		texts, err := readMails(src, a.pos[2:], max)
		if err != nil {
			return err
		}
		return w.result("lesen", len(texts), map[string]any{"mails": texts})

	case len(a.pos) == 3 && a.pos[0] == "mail" && a.pos[1] == "lesen":
		max, err := a.num("max-zeichen", 4000, 200, 50000)
		if err != nil {
			return err
		}
		m, err := src.ReadMail(a.pos[2], max)
		if err != nil {
			return err
		}
		return w.result("lesen", 1, m)

	case len(a.pos) == 3 && (a.pos[0] == "mail" || a.pos[0] == "kalender") && a.pos[1] == "anhang":
		// into brain-mail's own folder (anhaenge.go: read back, outside data gets the full PII
		// check); --ziel of older skills is no longer followed
		nr, err := a.num("nr", 0, 1, 1000)
		if err != nil || nr == 0 {
			return fail("eingabe", "--nr nennt die Nummer des Anhangs aus »%s«.", map[string]string{"mail": "mail lesen", "kalender": "kalender anhaenge"}[a.pos[0]])
		}
		if a.pos[0] == "kalender" {
			if err := eventAttachmentsPossible(src); err != nil {
				return err
			}
		}
		answer, err := saveAttachment(src, w, a.pos[2], nr)
		if err != nil {
			return err
		}
		return w.plain(answer)

	case len(a.pos) == 3 && a.pos[0] == "kalender" && a.pos[1] == "anhaenge":
		m, err := eventAttachments(src, a.pos[2])
		if err != nil {
			return err
		}
		return w.result("anhaenge", len(m.Anhaenge), m)

	case command == "kalender termine":
		from, to, err := span(a, 7)
		if err != nil {
			return err
		}
		max, err := a.num("max", 50, 1, 200)
		if err != nil {
			return err
		}
		filter := termFilter{text: a.str("text"), person: a.str("person"), calendars: splitList(a.str("kalender"), ",")}
		ask := max
		if filter.on() {
			ask = 1000 // the filter picks from all of the span, not from the first max
		}
		list, err := src.Events(from, to, ask)
		if err != nil {
			return err
		}
		list = filter.apply(list, max)
		return w.result("termine", len(list), map[string]any{"quelle": src.Name(), "von": isoTime(from), "bis": isoTime(to),
			"termine": list, "mehr": len(list) >= max})

	case len(a.pos) == 3 && (a.pos[0] == "mail" || a.pos[0] == "kalender") && a.pos[1] == "zeigen":
		answer, err := showItem(src, a.pos[0], a.pos[2])
		if err != nil {
			return err
		}
		return w.plain(answer)

	case command == "kalender frei":
		return free(a, src, w)
	}
	if handled, err := writeCommand(a, c, src, w); handled {
		return err
	}
	return fail("eingabe", "Unbekannter Befehl »%s«. %s", command, "Hilfe: brain-mail hilfe")
}

// span: --von/--bis, by default today and the next `days` days.
func span(a args, days int) (time.Time, time.Time, error) {
	from, err := a.day("von")
	if err != nil {
		return from, from, err
	}
	to, err := a.day("bis")
	if err != nil {
		return from, to, err
	}
	if from.IsZero() {
		from, _ = parseDay("heute", now())
	}
	if to.IsZero() {
		to = from.AddDate(0, 0, days)
	} else if to.Hour() == 0 && to.Minute() == 0 {
		to = to.AddDate(0, 0, 1) // --bis 2026-12-15 means the whole of that day
	}
	if !to.After(from) {
		return from, to, fail("eingabe", "--bis liegt nicht nach --von.")
	}
	if to.Sub(from) > 92*24*time.Hour {
		return from, to, fail("eingabe", "Höchstens drei Monate auf einmal.")
	}
	return from, to, nil
}

func free(a args, src Source, w writer) error {
	from, to, err := span(a, 5)
	if err != nil {
		return err
	}
	minutes, err := a.num("dauer", 30, 5, 600)
	if err != nil {
		return err
	}
	begin, end := 8*time.Hour, 17*time.Hour
	if v := a.str("beginn"); v != "" {
		if begin, err = parseClock(v); err != nil {
			return err
		}
	}
	if v := a.str("ende"); v != "" {
		if end, err = parseClock(v); err != nil {
			return err
		}
	}
	max, err := a.num("max", 10, 1, 50)
	if err != nil {
		return err
	}
	people := peopleArg(a)
	rooms, err := roomsArg(a, src)
	if err != nil {
		return err
	}
	busy, err := src.FreeBusy(append(append([]string{}, people...), rooms...), from, to)
	if err != nil {
		return err
	}
	var lists [][]Busy
	unknown := []string{}
	for _, p := range append([]string{"ich"}, people...) {
		list, ok := busy[p]
		if !ok {
			if p != "ich" {
				unknown = append(unknown, p)
			}
			continue
		}
		lists = append(lists, list)
	}
	if len(rooms) > 0 {
		// free times in which at least one of the rooms is free too, with the rooms that are
		for _, r := range rooms {
			if _, ok := busy[r]; !ok {
				unknown = append(unknown, r)
			}
		}
		out := roomSlots(lists, rooms, busy, from, to, time.Duration(minutes)*time.Minute, begin, end, max)
		return w.result("frei", len(out), map[string]any{"quelle": src.Name(), "dauer_minuten": minutes, "personen": people,
			"raeume": rooms, "ohne_angaben": unknown, "frei": out})
	}
	slots := freeSlots(lists, from, to, time.Duration(minutes)*time.Minute, begin, end, max)
	out := []map[string]string{}
	for _, s := range slots {
		out = append(out, map[string]string{"beginn": isoTime(s.Beginn), "ende": isoTime(s.Ende)})
	}
	return w.result("frei", len(out), map[string]any{"quelle": src.Name(), "dauer_minuten": minutes, "personen": people,
		"ohne_angaben": unknown, "frei": out})
}

// roomsArg: --raeume a@x,b@y, or »alle«: the rooms of the address book (at most 30).
func roomsArg(a args, src Source) ([]string, error) {
	v := a.str("raeume")
	if v == "" {
		return nil, nil
	}
	if strings.EqualFold(v, "alle") {
		r, ok := src.(roomSource)
		if !ok {
			return nil, fail("nicht-moeglich", "Räume kennt nur Outlook unter Windows (über das Adressbuch der Organisation).")
		}
		list, err := r.Rooms("")
		if err != nil {
			return nil, err
		}
		var out []string
		for _, room := range list {
			if room.Adresse != "" && len(out) < 30 {
				out = append(out, strings.ToLower(room.Adresse))
			}
		}
		if len(out) == 0 {
			return nil, fail("nicht-gefunden", "Im Adressbuch steht keine Raumliste.")
		}
		return out, nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// withHint: the result with the source's hint for the user, when it has one (apple_daten.go).
func withHint(src Source, data map[string]any) map[string]any {
	if f, ok := src.(*fenced); ok {
		src = f.src
	}
	if n, ok := src.(noted); ok && n.Hinweis() != "" {
		data["hinweis"] = n.Hinweis()
	}
	return data
}

// termFilter: `kalender termine --text --person --kalender`, applied to what the source gave.
type termFilter struct {
	text, person string
	calendars    []string
}

func (f termFilter) on() bool { return f.text != "" || f.person != "" || len(f.calendars) > 0 }

func (f termFilter) apply(list []Event, max int) []Event {
	out := []Event{}
	for _, e := range list {
		if f.text != "" && !contains(e.Betreff+"\n"+e.Ort, f.text) {
			continue
		}
		if f.person != "" && !contains(e.Organisator+"\n"+strings.Join(e.personen, "\n"), f.person) {
			continue
		}
		if len(f.calendars) > 0 {
			hit := false
			for _, c := range f.calendars {
				hit = hit || strings.EqualFold(c, e.Kalender)
			}
			if !hit {
				continue
			}
		}
		if len(out) < max {
			out = append(out, e)
		}
	}
	return out
}

func peopleArg(a args) []string {
	var people []string
	for _, p := range strings.Split(a.str("personen"), ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			people = append(people, p)
		}
	}
	return people
}

// maxAtOnce: mails read in one command.
const maxAtOnce = 40

// readMails: several mails in one go. One that cannot be read (deleted meanwhile, protected) stands
// there with its reason and does not keep the others back; when none can be read, that is the error.
func readMails(src Source, ids []string, max int) ([]any, error) {
	if len(ids) > maxAtOnce {
		return nil, fail("eingabe", "Höchstens %d Mails auf einmal.", maxAtOnce)
	}
	out, bad := make([]any, 0, len(ids)), error(nil)
	read := 0
	for _, id := range ids {
		m, err := src.ReadMail(id, max)
		if err != nil {
			bad = err
			out = append(out, map[string]any{"id": id, "fehler": asFailure(err).Text})
			continue
		}
		read++
		out = append(out, m)
	}
	if read == 0 && bad != nil {
		return nil, bad
	}
	return out, nil
}
