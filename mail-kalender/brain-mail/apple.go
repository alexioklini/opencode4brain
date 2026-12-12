package main

// Apple Mail and Calendar on the Mac. Mail through AppleScript (osascript): JXA reads a message
// at a time, which takes minutes on an inbox with a hundred thousand mails (measured on a Mac
// with 178 000 in the inbox: `whose` and even indexing the unified inbox ran past 2 minutes);
// AppleScript fetches a property of a range of messages (`subject of messages 1 thru 100`) in one
// Apple event, newest first. Calendar through EventKit (JXA with the ObjC bridge): Calendar's own
// AppleScript does not expand recurring events.
//
// macOS asks the user once per app: "… möchte auf »Mail« zugreifen" (Automation) and
// "… möchte auf deinen Kalender zugreifen". The app that asks is the one that started the chain –
// Brain Agent, or Terminal for opencode in a terminal. Whichever is refused gives "keine-berechtigung".
//
// The scripts answer with fields split by \x1f and records by \x1e (never in a header field –
// they are stripped from values), so no JSON has to be built in AppleScript.

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	fieldSep  = "\x1f"
	recordSep = "\x1e"
)

// runner: runs a script with osascript; replaced in tests.
type runner func(language, script string, args ...string) (string, error)

type apple struct {
	run runner
}

func (s *apple) Name() string { return "apple" }

// appleID: account, mailbox and Mail's number of a message in one opaque word.
func appleID(account, mailbox string, id int) string {
	raw := account + fieldSep + mailbox + fieldSep + strconv.Itoa(id)
	return "a1." + base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func parseAppleID(s string) (account, mailbox string, id int, err error) {
	bad := fail("eingabe", "Die Kennung »%s« stammt nicht aus »mail suchen« auf diesem Mac.", short(s))
	if !strings.HasPrefix(s, "a1.") {
		return "", "", 0, bad
	}
	raw, e := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, "a1."))
	parts := strings.Split(string(raw), fieldSep)
	if e != nil || len(parts) != 3 {
		return "", "", 0, bad
	}
	id, e = strconv.Atoi(parts[2])
	if e != nil {
		return "", "", 0, bad
	}
	return parts[0], parts[1], id, nil
}

func short(s string) string {
	if len(s) > 24 {
		return s[:24] + "…"
	}
	return s
}

// appleDate: "Y-M-D-S" (S = seconds of the day, local time), as the scripts write a date.
func appleDate(s string) time.Time {
	p := strings.Split(strings.TrimSpace(s), "-")
	if len(p) != 4 {
		return time.Time{}
	}
	n := make([]int, 4)
	for i, v := range p {
		x, err := strconv.Atoi(v)
		if err != nil {
			return time.Time{}
		}
		n[i] = x
	}
	return time.Date(n[0], time.Month(n[1]), n[2], n[3]/3600, n[3]%3600/60, n[3]%60, 0, time.Local) // wall clock, also on a day with a time change
}

func records(out string) [][]string {
	var list [][]string
	for _, r := range strings.Split(strings.TrimRight(out, "\n"), recordSep) {
		if strings.TrimSpace(r) == "" {
			continue
		}
		list = append(list, strings.Split(r, fieldSep))
	}
	return list
}

// appleFailure: what an osascript error means for the user.
func appleFailure(err error, app string) error {
	text := err.Error()
	switch {
	case strings.Contains(text, "-1743"), strings.Contains(text, "Not authorized"), strings.Contains(text, "nicht berechtigt"):
		return failWith(err, "keine-berechtigung", "Der Zugriff auf %s ist nicht erlaubt. Erlauben unter Systemeinstellungen → Datenschutz & Sicherheit → Automation (bei Brain Agent: %s einschalten).", app, app)
	case strings.Contains(text, "-600"), strings.Contains(text, "-609"), strings.Contains(text, "isn’t running"), strings.Contains(text, "not running"):
		return failWith(err, "nicht-erreichbar", "%s antwortet nicht. Bitte %s öffnen und es noch einmal versuchen.", app, app)
	case strings.Contains(text, "-1712"), strings.Contains(text, "timed out"), strings.Contains(text, "Zeitüberschreitung"):
		return failWith(err, "nicht-erreichbar", "%s hat zu lange nicht geantwortet. Weniger auf einmal suchen (--max, --seit) oder einen Ordner nennen.", app)
	case strings.Contains(text, "-1728"), strings.Contains(text, "Can’t get"), strings.Contains(text, "Can't get"):
		return failWith(err, "nicht-gefunden", "Nicht gefunden – die Mail oder der Ordner ist nicht (mehr) da.")
	case strings.Contains(text, "-10814"), strings.Contains(text, "-2700"):
		return failWith(err, "nicht-installiert", "%s ist auf diesem Mac nicht eingerichtet.", app)
	}
	return failWith(err, "fehler", "%s meldet einen Fehler.", app)
}

// ---- Mail -------------------------------------------------------------------

// The helpers every Mail script starts with: d(x) writes a date, c(x) strips the separators.
const asHelpers = `
on d(x)
	if x is missing value then return ""
	return ((year of x) as text) & "-" & (((month of x) as integer) as text) & "-" & ((day of x) as text) & "-" & ((time of x) as text)
end d
on c(x)
	if x is missing value then return ""
	set t to x as text
	set AppleScript's text item delimiters to {(ASCII character 30), (ASCII character 31)}
	set parts to text items of t
	set AppleScript's text item delimiters to " "
	set t to parts as text
	set AppleScript's text item delimiters to ""
	return t
end c
on targets(boxName)
	tell application "Mail"
		if boxName is "" then return every mailbox of inbox
		set found to {}
		repeat with a in every account
			try
				set found to found & (every mailbox of a whose name is boxName)
			end try
		end repeat
		-- a mailbox »On My Mac« (in no account), as the acceptance cases make one
		try
			repeat with mb in (every mailbox whose name is boxName)
				if my isLocal(mb) then set end of found to contents of mb
			end repeat
		end try
		return found
	end tell
end targets
on isLocal(mb)
	tell application "Mail"
		try
			get name of account of mb
			return false
		on error
			return true
		end try
	end tell
end isLocal
`

// asSearch: newest first through each target mailbox, in ranges of 100, until max hits or a mail
// older than the start. Filters (contains is not case-sensitive in AppleScript) apply here so that
// only hits leave Mail. Arguments: folder, since (Y-M-D-S), from, subject, text, unread (1/0), max.
const asSearch = asHelpers + `
on run argv
	set boxName to item 1 of argv
	set sinceText to item 2 of argv
	set wantFrom to item 3 of argv
	set wantSubject to item 4 of argv
	set wantText to item 5 of argv
	set onlyUnread to (item 6 of argv) is "1"
	set maxHits to (item 7 of argv) as integer
	set AppleScript's text item delimiters to "-"
	set p to text items of sinceText
	set AppleScript's text item delimiters to ""
	set startDate to current date
	set day of startDate to 1
	set year of startDate to (item 1 of p) as integer
	set month of startDate to (item 2 of p) as integer
	set day of startDate to (item 3 of p) as integer
	set time of startDate to (item 4 of p) as integer
	set out to {}
	set hits to 0
	set boxes to my targets(boxName)
	if (count of boxes) is 0 then return "NOBOX"
	tell application "Mail"
		repeat with mb in boxes
			set boxLabel to name of mb
			set acct to ""
			try
				set acct to name of account of mb
			end try
			set n to count of messages of mb
			set i to 1
			set older to false
			repeat while i ≤ n and hits < maxHits and not older
				set j to i + 99
				if j > n then set j to n
				set ds to date received of messages i thru j of mb
				set sj to subject of messages i thru j of mb
				set sn to sender of messages i thru j of mb
				set rs to read status of messages i thru j of mb
				set ids to id of messages i thru j of mb
				repeat with k from 1 to (count of ds)
					set dk to item k of ds
					if dk < startDate then
						set older to true
						exit repeat
					end if
					set ok to true
					if onlyUnread and (item k of rs) then set ok to false
					if ok and wantFrom is not "" and (item k of sn) does not contain wantFrom then set ok to false
					if ok and wantSubject is not "" and (item k of sj) does not contain wantSubject then set ok to false
					if ok and wantText is not "" and (item k of sj) does not contain wantText and (item k of sn) does not contain wantText then set ok to false
					if ok then
						set end of out to (my c(acct)) & (ASCII character 31) & (my c(boxLabel)) & (ASCII character 31) & ((item k of ids) as text) & (ASCII character 31) & (my d(dk)) & (ASCII character 31) & (my c(item k of sn)) & (ASCII character 31) & (my c(item k of sj)) & (ASCII character 31) & ((not (item k of rs)) as text)
						set hits to hits + 1
						if hits ≥ maxHits then exit repeat
					end if
				end repeat
				set i to j + 1
			end repeat
		end repeat
	end tell
	set AppleScript's text item delimiters to (ASCII character 30)
	set t to out as text
	set AppleScript's text item delimiters to ""
	return t
end run
`

// asMessage: one message. Arguments: account, mailbox, id, with text (1/0), max characters.
const asMessage = asHelpers + `
on run argv
	set acct to item 1 of argv
	set boxName to item 2 of argv
	set mid to (item 3 of argv) as integer
	set withText to (item 4 of argv) is "1"
	set maxChars to (item 5 of argv) as integer
	tell application "Mail"
		if acct is "" then
			set mb to mailbox boxName
		else
			set mb to mailbox boxName of account acct
		end if
		set m to first message of mb whose id is mid
		set toList to {}
		repeat with r in to recipients of m
			set end of toList to my c(address of r)
		end repeat
		set ccList to {}
		repeat with r in cc recipients of m
			set end of ccList to my c(address of r)
		end repeat
		set att to {}
		repeat with a in mail attachments of m
			set sz to 0
			try
				set sz to file size of a
			end try
			set end of att to (my c(name of a)) & "|" & (sz as text)
		end repeat
		set bodyText to ""
		set total to 0
		if withText then
			set bodyText to content of m
			set total to length of bodyText
			if total > maxChars + 200 then set bodyText to text 1 thru (maxChars + 200) of bodyText
		end if
		set AppleScript's text item delimiters to ","
		set toText to toList as text
		set ccText to ccList as text
		set AppleScript's text item delimiters to (ASCII character 29)
		set attText to att as text
		set AppleScript's text item delimiters to ""
		return (my d(date received of m)) & (ASCII character 31) & (my c(sender of m)) & (ASCII character 31) & (my c(subject of m)) & (ASCII character 31) & toText & (ASCII character 31) & ccText & (ASCII character 31) & attText & (ASCII character 31) & (total as text) & (ASCII character 31) & bodyText
	end tell
end run
`

// asAttachment: saves attachment nr of a message into a file. Arguments: account, mailbox, id, nr, target file.
const asAttachment = `
on run argv
	set acct to item 1 of argv
	set boxName to item 2 of argv
	set mid to (item 3 of argv) as integer
	set nr to (item 4 of argv) as integer
	set target to item 5 of argv
	tell application "Mail"
		if acct is "" then
			set mb to mailbox boxName
		else
			set mb to mailbox boxName of account acct
		end if
		set m to first message of mb whose id is mid
		set a to mail attachment nr of m
		save a in POSIX file target
		return name of a
	end tell
end run
`

// asFolders: account, mailbox and count of every mailbox (counts only – no message is read).
const asFolders = asHelpers + `
on run
	set out to {}
	tell application "Mail"
		repeat with a in every account
			repeat with mb in every mailbox of a
				set end of out to (my c(name of a)) & (ASCII character 31) & (my c(name of mb)) & (ASCII character 31) & ((count of messages of mb) as text)
			end repeat
		end repeat
		-- mailboxes »On My Mac« (in no account): without an account name
		repeat with mb in every mailbox
			if my isLocal(mb) then set end of out to "" & (ASCII character 31) & (my c(name of mb)) & (ASCII character 31) & ((count of messages of mb) as text)
		end repeat
	end tell
	set AppleScript's text item delimiters to (ASCII character 30)
	set t to out as text
	set AppleScript's text item delimiters to ""
	return t
end run
`

const asCheck = `
on run
	tell application "Mail"
		set na to count of every account
		set nb to 0
		repeat with a in every account
			set nb to nb + (count of every mailbox of a)
		end repeat
		return (na as text) & (ASCII character 31) & (nb as text)
	end tell
end run
`

func dayArg(t time.Time) string {
	t = t.Local()
	return fmt.Sprintf("%d-%d-%d-%d", t.Year(), int(t.Month()), t.Day(), t.Hour()*3600+t.Minute()*60+t.Second())
}

func boolArg(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (s *apple) SearchMail(q MailQuery) ([]MailItem, error) {
	out, err := s.run("AppleScript", asSearch, q.Ordner, dayArg(q.Seit), q.Von, q.Betreff, q.Text, boolArg(q.Ungelesen), strconv.Itoa(q.Max))
	if err != nil {
		return nil, appleFailure(err, "Mail")
	}
	if strings.TrimSpace(out) == "NOBOX" {
		return nil, fail("nicht-gefunden", "Einen Ordner »%s« gibt es in Mail nicht. Die Ordner zeigt »mail ordner«.", q.Ordner)
	}
	list := []MailItem{}
	for _, r := range records(out) {
		if len(r) < 7 {
			continue
		}
		id, _ := strconv.Atoi(r[2])
		t := appleDate(r[3])
		item := MailItem{ID: appleID(r[0], r[1], id), Datum: isoTime(t), Von: r[4], Betreff: r[5], Ordner: r[1], Ungelesen: r[6] == "true"}
		if !q.Bis.IsZero() && !t.Before(q.Bis) {
			continue
		}
		if q.Vorschau {
			if m, err := s.ReadMail(item.ID, 200); err == nil {
				item.Vorschau = oneLine(m.Text, 200)
				item.Anhaenge = len(m.Anhaenge)
			}
		}
		list = append(list, item)
	}
	return list, nil
}

func (s *apple) ReadMail(id string, maxChars int) (MailMessage, error) {
	account, mailbox, n, err := parseAppleID(id)
	if err != nil {
		return MailMessage{}, err
	}
	out, err := s.run("AppleScript", asMessage, account, mailbox, strconv.Itoa(n), "1", strconv.Itoa(maxChars))
	if err != nil {
		return MailMessage{}, appleFailure(err, "Mail")
	}
	return parseAppleMessage(id, out, maxChars)
}

func parseAppleMessage(id, out string, maxChars int) (MailMessage, error) {
	p := strings.SplitN(strings.TrimRight(out, "\n"), fieldSep, 8)
	if len(p) < 8 {
		return MailMessage{}, fail("fehler", "Mail hat eine unerwartete Antwort gegeben.")
	}
	m := MailMessage{ID: id, Datum: isoTime(appleDate(p[0])), Von: p[1], Betreff: p[2]}
	m.An = splitList(p[3], ",")
	m.Cc = splitList(p[4], ",")
	for i, a := range splitList(p[5], "\x1d") {
		name, size, _ := strings.Cut(a, "|")
		n, _ := strconv.ParseInt(size, 10, 64)
		m.Anhaenge = append(m.Anhaenge, Attachment{Nr: i + 1, Name: name, Groesse: n})
	}
	m.Zeichen, _ = strconv.Atoi(p[6])
	text := cleanText(p[7])
	m.Text, m.Gekuerzt = cut(text, maxChars)
	if m.Zeichen > len([]rune(p[7])) {
		m.Gekuerzt = true
	}
	return m, nil
}

func splitList(s, sep string) []string {
	var out []string
	for _, v := range strings.Split(s, sep) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (s *apple) SaveAttachment(id string, nr int, dir string) (string, error) {
	account, mailbox, n, err := parseAppleID(id)
	if err != nil {
		return "", err
	}
	m, err := s.ReadMail(id, 200)
	if err != nil {
		return "", err
	}
	if nr > len(m.Anhaenge) {
		return "", fail("nicht-gefunden", "Diese Mail hat %d Anhänge, keinen Nr. %d.", len(m.Anhaenge), nr)
	}
	target := uniquePath(dir, m.Anhaenge[nr-1].Name)
	if _, err := s.run("AppleScript", asAttachment, account, mailbox, strconv.Itoa(n), strconv.Itoa(nr), target); err != nil {
		return "", appleFailure(err, "Mail")
	}
	return target, nil
}

func (s *apple) Folders() ([]Folder, error) {
	out, err := s.run("AppleScript", asFolders)
	if err != nil {
		return nil, appleFailure(err, "Mail")
	}
	list := []Folder{}
	for _, r := range records(out) {
		if len(r) < 3 {
			continue
		}
		n, _ := strconv.Atoi(strings.TrimSpace(r[2]))
		list = append(list, Folder{Konto: r[0], Name: r[1], Anzahl: n})
	}
	return list, nil
}

func (s *apple) Check() (Status, error) {
	st := Status{Quelle: "apple"}
	out, err := s.run("AppleScript", asCheck)
	if err != nil {
		return st, appleFailure(err, "Mail")
	}
	p := strings.Split(strings.TrimSpace(out), fieldSep)
	if len(p) == 2 {
		st.Konten, _ = strconv.Atoi(p[0])
		st.Ordner, _ = strconv.Atoi(p[1])
	}
	cal, err := s.run("JavaScript", jxaCalendarStatus)
	if err == nil {
		switch strings.TrimSpace(cal) {
		case "3":
			st.Hinweis = ""
			if n, err := s.run("JavaScript", jxaCalendarCount); err == nil {
				st.Kalender, _ = strconv.Atoi(strings.TrimSpace(n))
			}
		case "0":
			st.Hinweis = "Kalender: noch nicht gefragt – beim ersten Zugriff fragt macOS."
		default:
			st.Hinweis = "Kalender: Zugriff nicht erlaubt (Systemeinstellungen → Datenschutz & Sicherheit → Kalender)."
		}
	}
	st.Bereit = st.Konten > 0
	if st.Konten == 0 {
		st.Hinweis = strings.TrimSpace("In Mail ist kein Konto eingerichtet. " + st.Hinweis)
	}
	return st, nil
}

// ---- Calendar (EventKit) -----------------------------------------------------

// Authorization: 0 not asked, 1 restricted, 2 denied, 3 full access, 4 write only.
const jxaCalendarStatus = `ObjC.import('EventKit'); String($.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent))`

const jxaCalendarCount = `ObjC.import('EventKit'); const s = $.EKEventStore.alloc.init; String(s.calendarsForEntityType($.EKEntityTypeEvent).count)`

// jxaEvents: asks for access when not asked yet (macOS shows its dialog), then the events of
// all calendars between two epoch milliseconds, recurring ones expanded by EventKit.
// Arguments: from ms, to ms, max, do-not-ask (1: never show the dialog – BRAIN_MAIL_NICHT_FRAGEN=1).
// Answer: "DENIED", "NOTASKED", or records of
// id, start ms, end ms, all-day, title, location, organizer, attendee count, availability, calendar, recurring.
const jxaEvents = `
ObjC.import('EventKit');
ObjC.import('Foundation');
function run(argv) {
	const from = Number(argv[0]), to = Number(argv[1]), max = Number(argv[2]);
	const store = $.EKEventStore.alloc.init;
	let status = $.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent);
	if (status === 0 && argv[3] !== '1') {
		let done = false;
		store.requestFullAccessToEventsWithCompletion(function (granted, error) { done = true; });
		const until = $.NSDate.dateWithTimeIntervalSinceNow(120);
		while (!done && $.NSDate.date.compare(until) < 0) {
			$.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(0.2));
		}
		status = $.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent);
	}
	if (status === 0) return 'NOTASKED';
	if (status !== 3) return 'DENIED';
	const start = $.NSDate.dateWithTimeIntervalSince1970(from / 1000);
	const end = $.NSDate.dateWithTimeIntervalSince1970(to / 1000);
	const pred = store.predicateForEventsWithStartDateEndDateCalendars(start, end, $());
	const events = store.eventsMatchingPredicate(pred);
	const clean = (v) => (v === undefined || v === null) ? '' : String(v).replace(/[\x1e\x1f]/g, ' ');
	const out = [];
	const n = Math.min(events.count, max);
	for (let i = 0; i < n; i++) {
		const e = events.objectAtIndex(i);
		const att = e.attendees;
		const org = e.organizer;
		out.push([
			clean(e.eventIdentifier.js),
			String(e.startDate.timeIntervalSince1970 * 1000),
			String(e.endDate.timeIntervalSince1970 * 1000),
			e.allDay ? '1' : '0',
			clean(e.title.js),
			clean(e.location.js),
			org.isNil() ? '' : clean(org.name.js),
			att.isNil() ? '0' : String(att.count),
			String(e.availability),
			clean(e.calendar.title.js),
			e.hasRecurrenceRules ? '1' : '0'
		].join('\x1f'));
	}
	return out.join('\x1e');
}
`

func (s *apple) Events(from, to time.Time, max int) ([]Event, error) {
	out, err := s.run("JavaScript", jxaEvents, strconv.FormatInt(from.UnixMilli(), 10), strconv.FormatInt(to.UnixMilli(), 10), strconv.Itoa(max),
		boolArg(os.Getenv("BRAIN_MAIL_NICHT_FRAGEN") == "1"))
	if err != nil {
		return nil, appleFailure(err, "Kalender")
	}
	if strings.TrimSpace(out) == "NOTASKED" {
		return nil, fail("keine-berechtigung", "Der Zugriff auf den Kalender ist noch nicht erlaubt; macOS fragt beim nächsten Zugriff.")
	}
	if strings.TrimSpace(out) == "DENIED" {
		return nil, fail("keine-berechtigung", "Der Zugriff auf den Kalender ist nicht erlaubt. Erlauben unter Systemeinstellungen → Datenschutz & Sicherheit → Kalender (Brain Agent einschalten).")
	}
	list := []Event{}
	for _, r := range records(out) {
		if len(r) < 11 {
			continue
		}
		ms := func(v string) time.Time { f, _ := strconv.ParseFloat(v, 64); return time.UnixMilli(int64(f)) }
		e := Event{ID: r[0], Beginn: isoTime(ms(r[1])), Ende: isoTime(ms(r[2])), Ganztags: r[3] == "1", Betreff: r[4], Ort: r[5],
			Organisator: r[6], Kalender: r[9], Serie: r[10] == "1"}
		e.Teilnehmer, _ = strconv.Atoi(r[7])
		e.Status = ekAvailability(r[8])
		list = append(list, e)
	}
	return list, nil
}

// EKEventAvailability: -1 not supported, 0 busy, 1 free, 2 tentative, 3 unavailable.
func ekAvailability(v string) string {
	switch v {
	case "1":
		return "frei"
	case "2":
		return "mit Vorbehalt"
	case "3":
		return "abwesend"
	}
	return "beschäftigt"
}

// FreeBusy on the Mac: only the user's own calendar (EventKit has no free/busy of others).
func (s *apple) FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error) {
	if len(people) > 0 {
		return nil, fail("nicht-moeglich", "Auf dem Mac sieht Brain Agent nur den eigenen Kalender, nicht die Zeiten anderer. Ohne --personen gibt es die eigenen freien Zeiten.")
	}
	events, err := s.Events(from, to, 1000)
	if err != nil {
		return nil, err
	}
	return map[string][]Busy{"ich": busyOf(events)}, nil
}

// busyOf: the times of events that block (not "frei", not all-day).
func busyOf(events []Event) []Busy {
	var out []Busy
	for _, e := range events {
		if e.Status == "frei" || e.Ganztags {
			continue
		}
		b, err1 := time.Parse(time.RFC3339, e.Beginn)
		en, err2 := time.Parse(time.RFC3339, e.Ende)
		if err1 == nil && err2 == nil {
			out = append(out, Busy{b, en})
		}
	}
	return out
}
