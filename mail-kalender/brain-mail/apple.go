package main

// Apple Mail and Calendar on the Mac. Mail through AppleScript (osascript): JXA reads a message
// at a time, which takes minutes on an inbox with a hundred thousand mails (measured on a Mac
// with 178 000 in the inbox: `whose` and even indexing the unified inbox ran past 2 minutes);
// AppleScript fetches a property of a range of messages (`subject of messages 1 thru 100`) in one
// Apple event, newest first. Calendar through EventKit (JXA with the ObjC bridge): Calendar's own
// AppleScript does not expand recurring events.
//
// macOS asks the user once per app: "… möchte auf »Mail« zugreifen" (Automation) and
// "… möchte auf deinen Kalender zugreifen". The scripts run as children of Brain Setup
// (apple_darwin.go), so the app that asks is always »Brain Setup«, wherever brain-mail was started;
// without Brain Setup it is the app that started the chain. Whichever is refused gives "keine-berechtigung".
//
// The scripts answer with fields split by \x1f and records by \x1e (never in a header field –
// they are stripped from values), so no JSON has to be built in AppleScript.

import (
	"encoding/base64"
	"errors"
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
	run   runner
	quick runner // jxaMailProbe, with a shorter time-out; nil: run
	// short: a search by script while Mail's data may not be read (no Full Disk Access) – a
	// large mailbox would only make the chat wait; nil: run
	short runner
	// data: the fast way through Brain Setup (apple_daten.go); nil: scripts only
	data dataAsker
	hint string // what the last answer adds for the user (Hinweis)
	// which way the last search and the last calendar read took (selbsttest »weg«): index or
	// skript, eventkit or skript
	way, calWay string
}

func (s *apple) searchWay() string   { return s.way }
func (s *apple) calendarWay() string { return s.calWay }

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
		return failWith(err, "keine-berechtigung", "Der Zugriff auf %s ist nicht erlaubt. Erlauben unter Systemeinstellungen → Datenschutz & Sicherheit → Automation (bei Brain Setup: %s einschalten).", app, app)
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
on targets(boxName, localOnly)
	tell application "Mail"
		if boxName is "" then return every mailbox of inbox
		-- the test fence: only the mailbox »On My Mac« of that name, no account is looked into
		if localOnly then
			if exists mailbox boxName then return {mailbox boxName}
			return {}
		end if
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
// only hits leave Mail. Arguments: folder, since (Y-M-D-S), from, subject, text, unread (1/0), max,
// local only (1/0: the folder is a mailbox »On My Mac«, the accounts are not looked into).
const asSearch = asHelpers + `
on run argv
	set boxName to item 1 of argv
	set sinceText to item 2 of argv
	set wantFrom to item 3 of argv
	set wantSubject to item 4 of argv
	set wantText to item 5 of argv
	set onlyUnread to (item 6 of argv) is "1"
	set maxHits to (item 7 of argv) as integer
	set localOnly to (item 8 of argv) is "1"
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
	set boxes to my targets(boxName, localOnly)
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
				set end of out to (my c(name of a)) & (ASCII character 31) & (my c(name of mb)) & (ASCII character 31) & ((count of messages of mb) as text) & (ASCII character 31) & ((unread count of mb) as text)
			end repeat
		end repeat
		-- mailboxes »On My Mac« (in no account): without an account name
		repeat with mb in every mailbox
			if my isLocal(mb) then set end of out to "" & (ASCII character 31) & (my c(name of mb)) & (ASCII character 31) & ((count of messages of mb) as text) & (ASCII character 31) & ((unread count of mb) as text)
		end repeat
	end tell
	set AppleScript's text item delimiters to (ASCII character 30)
	set t to out as text
	set AppleScript's text item delimiters to ""
	return t
end run
`

// jxaMailProbe: before any Apple event goes to Mail – is Mail running (else it is started without
// an Apple event) and may this chain of processes send it Apple events? AEDeterminePermission…
// only reads what macOS has stored (askUserIfNeeded false), unless argument 1 is "1": then macOS
// asks the user, if it has not yet. Answer: the code (0 allowed, -1743 refused, -1744 not yet
// asked, -600 not running), "NOMAIL" (no Mail on this Mac) or "NOSTART" (Mail did not finish starting).
const jxaMailProbe = `
ObjC.import('AppKit');
ObjC.import('CoreServices');
ObjC.bindFunction('AEDeterminePermissionToAutomateTarget', ['int', ['void *', 'unsigned int', 'unsigned int', 'bool']]);
function running() {
	const a = $.NSRunningApplication.runningApplicationsWithBundleIdentifier('com.apple.mail');
	return a.count > 0 && a.objectAtIndex(0).finishedLaunching;
}
function permission(ask) {
	const d = $.NSAppleEventDescriptor.descriptorWithBundleIdentifier('com.apple.mail');
	return $.AEDeterminePermissionToAutomateTarget(d.aeDesc, 0x2a2a2a2a, 0x2a2a2a2a, ask);
}
function run(argv) {
	if (!running()) {
		if (!$.NSWorkspace.sharedWorkspace.launchApplication('Mail')) return 'NOMAIL';
		for (let i = 0; i < 100 && !running(); i++) delay(0.3);
		if (!running()) return 'NOSTART';
	}
	let r = permission(false);
	if (r === -1744 && argv[0] === '1') r = permission(true);
	return String(r);
}
`

// asCheck: a count of accounts, of their mailboxes and of the mailboxes »On My Mac« – no message
// is read; with a mailbox name (the test fence) only whether that mailbox »On My Mac« is there,
// no account is counted. Mail must answer within 20 s: a Mail that waits for a window (welcome,
// account password, privacy) answers no Apple event.
const asCheck = `
on run argv
	set boxName to item 1 of argv
	set na to 0
	set nb to 0
	set nl to 0
	with timeout of 20 seconds
		tell application "Mail"
			if boxName is "" then
				set na to count of every account
				repeat with a in every account
					set nb to nb + (count of every mailbox of a)
				end repeat
				repeat with mb in every mailbox
					try
						get name of account of mb
					on error
						set nl to nl + 1
					end try
				end repeat
			else if exists mailbox boxName then
				set nb to 1
			end if
		end tell
	end timeout
	return (na as text) & (ASCII character 31) & (nb as text) & (ASCII character 31) & (nl as text)
end run
`

// asFolder: the one mailbox »On My Mac« of that name with its count (the test fence).
const asFolder = `
on run argv
	set boxName to item 1 of argv
	with timeout of 30 seconds
		tell application "Mail"
			if not (exists mailbox boxName) then return ""
			return (name of mailbox boxName) & (ASCII character 31) & ((count of messages of mailbox boxName) as text)
		end tell
	end timeout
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
	noData := false
	if s.data != nil {
		list, err := s.searchData(q)
		if !s.scriptWay(err) {
			s.way = "index"
			return list, err
		}
		noData = errors.Is(err, errDataNoAccess)
	}
	s.way = "skript"
	if q.Markiert || q.MitAnhang || strings.EqualFold(q.Ordner, AllFolders) {
		return nil, fail("nicht-moeglich", "%s", onlyMailData)
	}
	// Without Full Disk Access the script gets a short time (since 1.2.4): a small mailbox answers
	// in it, a large one never does – 181 054 mails on the M2 (13.12.2026) ran into Mail's two
	// minutes, and the chat waited with nothing to say. Now the user hears after seconds what helps.
	run := s.run
	if noData && s.short != nil {
		run = s.short
	}
	out, err := run("AppleScript", asSearch, q.Ordner, dayArg(q.Seit), q.Von, q.Betreff, q.Text, boolArg(q.Ungelesen), strconv.Itoa(q.Max),
		boolArg(q.Lokal && q.Ordner != ""))
	if err != nil {
		if noData && timedOut(err) {
			return nil, failWith(err, "nicht-moeglich", tooBigMailData)
		}
		return nil, s.mailFailure(err)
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
	if s.data != nil {
		if m, err := s.readData(id, account, mailbox, n, maxChars); !s.scriptWay(err) {
			return m, err
		}
	}
	out, err := s.run("AppleScript", asMessage, account, mailbox, strconv.Itoa(n), "1", strconv.Itoa(maxChars))
	if err != nil {
		return MailMessage{}, s.mailFailure(err)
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
	if s.data != nil {
		if path, err := s.attachmentData(account, mailbox, n, nr, dir); !s.scriptWay(err) {
			return path, err
		}
	}
	target := uniquePath(dir, m.Anhaenge[nr-1].Name)
	if _, err := s.run("AppleScript", asAttachment, account, mailbox, strconv.Itoa(n), strconv.Itoa(nr), target); err != nil {
		return "", s.mailFailure(err)
	}
	return target, nil
}

func (s *apple) Folders() ([]Folder, error) {
	if s.data != nil {
		if list, err := s.foldersData("", false); !s.scriptWay(err) {
			return list, err
		}
	}
	out, err := s.run("AppleScript", asFolders)
	if err != nil {
		return nil, s.mailFailure(err)
	}
	list := []Folder{}
	for _, r := range records(out) {
		if len(r) < 3 {
			continue
		}
		n, _ := strconv.Atoi(strings.TrimSpace(r[2]))
		f := Folder{Konto: r[0], Name: r[1], Anzahl: n}
		if len(r) > 3 {
			f.Ungelesen, _ = strconv.Atoi(strings.TrimSpace(r[3]))
		}
		list = append(list, f)
	}
	return list, nil
}

// FolderNamed: the mailbox »On My Mac« of that name alone (test fence) – no account is looked into.
func (s *apple) FolderNamed(name string) ([]Folder, error) {
	if s.data != nil {
		if list, err := s.foldersData(name, true); !s.scriptWay(err) {
			return list, err
		}
	}
	out, err := s.run("AppleScript", asFolder, name)
	if err != nil {
		return nil, s.mailFailure(err)
	}
	list := []Folder{}
	for _, r := range records(out) {
		if len(r) == 2 {
			n, _ := strconv.Atoi(strings.TrimSpace(r[1]))
			list = append(list, Folder{Name: r[0], Anzahl: n})
		}
	}
	return list, nil
}

func (s *apple) Check() (Status, error) { return s.check("") }

// CheckFolder: as Check, but of the mailboxes only whether the one »On My Mac« is there (test fence).
func (s *apple) CheckFolder(name string) (Status, error) { return s.check(name) }

// Texts of a Mail that does not answer: which of the two it is decides what the user does.
const (
	mailAsking = "macOS fragt gerade, ob Mail gesteuert werden darf, und wartet auf eine Antwort – das Fenster »… möchte auf »Mail« zugreifen« liegt vielleicht hinter anderen Fenstern. Bitte »Erlauben« wählen und es noch einmal versuchen."
	mailWaits  = "Mail ist offen, antwortet aber nicht. Meist wartet in Mail ein Fenster auf eine Antwort (Willkommen, Kennwort eines Kontos, Schutz der E-Mail-Aktivität): bitte Mail nach vorne holen, das Fenster schließen und es noch einmal versuchen."
	mailNoAsk  = "Der Zugriff auf Mail ist noch nicht erlaubt, und macOS kann hier nicht danach fragen. " + allowInApp
)

// probe: jxaMailProbe with its own, shorter time-out; ask: macOS may show its question.
func (s *apple) probe(ask bool) (string, error) {
	run := s.quick
	if run == nil {
		run = s.run
	}
	out, err := run("JavaScript", jxaMailProbe, boolArg(ask))
	return strings.TrimSpace(out), err
}

// mailReady: Mail runs and may be asked – known before the first Apple event to Mail, which would
// otherwise wait two minutes for a Mail or a question of macOS that does not answer.
func (s *apple) mailReady() error {
	out, err := s.probe(os.Getenv("BRAIN_MAIL_NICHT_FRAGEN") != "1")
	if err != nil {
		if timedOut(err) {
			return failWith(err, "keine-berechtigung", mailAsking)
		}
		return nil // no probe on this macOS: the Apple event below tells
	}
	switch out {
	case "-1743":
		return fail("keine-berechtigung", "Der Zugriff auf Mail ist nicht erlaubt. Erlauben unter Systemeinstellungen → Datenschutz & Sicherheit → Automation (bei Brain Setup: Mail einschalten).")
	case "-1744":
		if os.Getenv("BRAIN_MAIL_NICHT_FRAGEN") == "1" {
			return fail("keine-berechtigung", "Der Zugriff auf Mail ist noch nicht erlaubt; macOS fragt beim nächsten Zugriff.")
		}
		return fail("keine-berechtigung", mailNoAsk)
	case "-600", "NOSTART":
		return fail("nicht-erreichbar", "Mail startet nicht. Bitte Mail öffnen und es noch einmal versuchen.")
	case "NOMAIL":
		return fail("nicht-installiert", "Mail ist auf diesem Mac nicht eingerichtet.")
	}
	return nil
}

func timedOut(err error) bool {
	t := err.Error()
	return strings.Contains(t, "-1712") || strings.Contains(t, "timed out") || strings.Contains(t, "Zeitüberschreitung")
}

// mailFailure: appleFailure for Mail; a time-out is told apart by asking macOS (without a question)
// whether the access is still undecided – then macOS waits for the user, otherwise Mail itself.
func (s *apple) mailFailure(err error) error {
	if !timedOut(err) {
		return appleFailure(err, "Mail")
	}
	if out, e := s.probe(false); e == nil {
		switch out {
		case "-1744":
			return failWith(err, "keine-berechtigung", mailAsking)
		case "0":
			return failWith(err, "nicht-erreichbar", "Mail hat zu lange nicht geantwortet. Weniger auf einmal suchen (--max, --seit) oder einen Ordner nennen. Wartet in Mail ein Fenster auf eine Antwort, erst dieses schließen.")
		}
	}
	return appleFailure(err, "Mail")
}

func (s *apple) check(box string) (Status, error) {
	st := Status{Quelle: "apple"}
	if err := s.mailReady(); err != nil {
		return st, err
	}
	st.MailZugriff = "erlaubt"
	out, err := s.run("AppleScript", asCheck, box)
	if err != nil {
		if timedOut(err) {
			if out, e := s.probe(false); e == nil && out == "-1744" {
				return st, failWith(err, "keine-berechtigung", mailAsking)
			}
			return st, failWith(err, "nicht-erreichbar", mailWaits)
		}
		return st, appleFailure(err, "Mail")
	}
	p := strings.Split(strings.TrimSpace(out), fieldSep)
	local := 0
	if len(p) >= 2 {
		st.Konten, _ = strconv.Atoi(p[0])
		st.Ordner, _ = strconv.Atoi(p[1])
	}
	if len(p) >= 3 {
		local, _ = strconv.Atoi(p[2])
		st.Ordner += local
	}
	var notes []string
	switch {
	case box != "":
		// The test fence: Mail answers, that is all it takes – the case puts its mailbox »On My
		// Mac« in place itself, and the owner's accounts are not looked at.
		st.Bereit = true
	case st.Konten > 0:
		st.Bereit = true
	case local > 0:
		st.Bereit = true
		notes = append(notes, "In Mail ist kein Konto eingerichtet; gelesen werden die Postfächer »Auf meinem Mac«.")
	default:
		notes = append(notes, "In Mail ist kein Konto eingerichtet.")
	}
	st.MailDaten = s.mailDataState()
	if code, n, ok := s.calendarData(); ok {
		st.KalenderZugriff = calendarState(code)
		if code == "3" {
			st.Kalender = n
		} else {
			notes = append(notes, "Kalender: "+calendarText(code, false))
		}
	} else if cal, err := s.run("JavaScript", jxaCalendarStatus); err == nil {
		code := strings.TrimSpace(cal)
		st.KalenderZugriff = calendarState(code)
		if code == "3" {
			if n, err := s.run("JavaScript", jxaCalendarCount); err == nil {
				st.Kalender, _ = strconv.Atoi(strings.TrimSpace(n))
			}
		} else {
			notes = append(notes, "Kalender: "+calendarText(code, false))
		}
	}
	st.Hinweis = strings.Join(notes, " ")
	return st, nil
}

// ---- Calendar (EventKit) -----------------------------------------------------

// Authorization (EKAuthorizationStatus): 0 not asked, 1 restricted, 2 denied, 3 full access,
// 4 write only. Asked in the same process context as every read – a child of Brain Setup
// (apple_darwin.go) – so pruefen and a read do not disagree.
const jxaCalendarStatus = `ObjC.import('EventKit'); String($.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent))`

const jxaCalendarCount = `ObjC.import('EventKit'); const s = $.EKEventStore.alloc.init; String(s.calendarsForEntityType($.EKEntityTypeEvent).count)`

// calendarState: the status as one word for the JSON answer.
func calendarState(code string) string {
	switch code {
	case "0":
		return "nicht-gefragt"
	case "1":
		return "gesperrt"
	case "2":
		return "abgelehnt"
	case "3":
		return "erlaubt"
	case "4":
		return "nur-schreiben"
	}
	return "unbekannt"
}

const allowInApp = "In Brain Agent unter Skills → Mail und Kalender »Zugriff erlauben« wählen."

// calendarText: what a status means for the user; asked: macOS was to show its question just
// now and did not (the status stayed »not asked«).
func calendarText(code string, asked bool) string {
	switch code {
	case "0":
		if asked {
			return "macOS hat hier nicht nach dem Kalender gefragt (dieses Programm darf nicht fragen). " + allowInApp
		}
		return "noch nicht erlaubt; macOS fragt beim ersten Zugriff. Oder: " + allowInApp
	case "1":
		return "Der Zugriff auf den Kalender ist auf diesem Mac durch eine Vorgabe gesperrt (Verwaltung des Geräts)."
	case "2":
		return "Der Zugriff auf den Kalender ist nicht erlaubt. Erlauben unter Systemeinstellungen → Datenschutz & Sicherheit → Kalender (bei Brain Setup »Vollzugriff«)."
	case "4":
		return "Brain Setup darf Termine nur hinzufügen, nicht lesen. Unter Systemeinstellungen → Datenschutz & Sicherheit → Kalender bei Brain Setup »Vollzugriff« wählen."
	}
	return "Der Zugriff auf den Kalender ist nicht möglich."
}

// jxaCalendarAsk: the request of jxaEvents and jxaAccess – asks for full access when not asked yet
// or when only write access is given (macOS shows its dialog; up to 2 minutes) and tells how it
// went: status before, status after, milliseconds. A request macOS refuses without asking ends at
// once.
//
// The status is a number only through Number(): JXA hands EKAuthorizationStatus over as a string
// ("0", typeof "string" – measured on mac-test, macOS 27.2.1, 2026-12-12), so `before === 0`
// was never true, the request was never sent (no TCC request with preflight=no, no dialog) and
// »Zugriff erlauben« left the calendar »not asked«; `st[1] !== 3` turned every read away as well.
const jxaCalendarAsk = `
function calendarStatus() {
	return Number($.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent));
}
function calendarAsk(store, ask) {
	const before = calendarStatus();
	const t0 = Date.now();
	if ((before === 0 || before === 4) && ask) {
		let done = false;
		store.requestFullAccessToEventsWithCompletion(function (granted, error) { done = true; });
		const until = $.NSDate.dateWithTimeIntervalSinceNow(120);
		// JXA does not always call the completion (mac-test, Beta 122: the window waited the full
		// 120 s after the answer) – the changed status is the answer as well
		while (!done && calendarStatus() === before && $.NSDate.date.compare(until) < 0) {
			$.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(0.2));
		}
	}
	const after = calendarStatus();
	return [before, after, Date.now() - t0];
}
`

// jxaEvents: the events of all calendars between two epoch milliseconds, recurring ones expanded
// by EventKit; asks first when not asked yet. Arguments: from ms, to ms, max, do-not-ask (1: never
// show the dialog – BRAIN_MAIL_NICHT_FRAGEN=1). Answer: STATUS, before, after, ms (no full
// access), or records of id, start ms, end ms, all-day, title, location, organizer, attendee
// count, availability, calendar, recurring.
const jxaEvents = `
ObjC.import('EventKit');
ObjC.import('Foundation');
` + jxaCalendarAsk + `
function run(argv) {
	const from = Number(argv[0]), to = Number(argv[1]), max = Number(argv[2]);
	const store = $.EKEventStore.alloc.init;
	const st = calendarAsk(store, argv[3] !== '1');
	if (st[1] !== 3) return ['STATUS'].concat(st).join('\x1f');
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

// silentRefusal: macOS refused within a moment, without its dialog – the program that is
// responsible here may not ask (no text for the calendar in its Info.plist, or no window).
func silentRefusal(before, after string, ms int, asked bool) bool {
	return asked && before == "0" && after == "2" && ms < 1500
}

// calendarRefusal: the error of a STATUS answer (STATUS, before, after, ms).
func calendarRefusal(fields []string, asked bool) error {
	before, after, ms := "", "", 0
	if len(fields) >= 4 {
		before, after = fields[1], fields[2]
		ms, _ = strconv.Atoi(fields[3])
	}
	if silentRefusal(before, after, ms, asked) {
		return fail("keine-berechtigung", "macOS hat den Zugriff auf den Kalender abgelehnt, ohne zu fragen (dieses Programm darf hier nicht fragen). %s", allowInApp)
	}
	return fail("keine-berechtigung", "%s", calendarText(after, asked && before == "0"))
}

func (s *apple) Events(from, to time.Time, max int) ([]Event, error) {
	if s.data != nil {
		// EventKit in Brain Setup; without full access the script below asks macOS (or tells why not)
		out, err := s.data("kalender-termine", map[string]any{"von_ms": from.UnixMilli(), "bis_ms": to.UnixMilli()})
		if err == nil {
			s.calWay = "eventkit"
			return eventRecords(out, max), nil
		}
		if !errors.Is(err, errDataNone) && !errors.Is(err, errDataNoCalendar) {
			return nil, err
		}
	}
	ask := os.Getenv("BRAIN_MAIL_NICHT_FRAGEN") != "1"
	s.calWay = "skript"
	out, err := s.run("JavaScript", jxaEvents, strconv.FormatInt(from.UnixMilli(), 10), strconv.FormatInt(to.UnixMilli(), 10), strconv.Itoa(max),
		boolArg(!ask))
	if err != nil {
		return nil, appleFailure(err, "Kalender")
	}
	if f := strings.Split(strings.TrimSpace(out), fieldSep); f[0] == "STATUS" {
		return nil, calendarRefusal(f, ask)
	}
	return eventRecords(out, max), nil
}

// ---- zugriff: what macOS allows, and asking for it --------------------------------------------

// jxaAccess: the permission for Mail (AEDeterminePermission…, as jxaMailProbe) and for the
// calendar in one run. Argument 1 "1": ask the user what is not decided yet (Mail is started for
// that); otherwise only read – a Mail that is not open is not started (answer -600).
// Answer: mail code, calendar before, calendar after, ms.
const jxaAccess = `
ObjC.import('AppKit');
ObjC.import('CoreServices');
ObjC.import('EventKit');
ObjC.import('Foundation');
ObjC.bindFunction('AEDeterminePermissionToAutomateTarget', ['int', ['void *', 'unsigned int', 'unsigned int', 'bool']]);
` + jxaCalendarAsk + `
function running() {
	const a = $.NSRunningApplication.runningApplicationsWithBundleIdentifier('com.apple.mail');
	return a.count > 0 && a.objectAtIndex(0).finishedLaunching;
}
function mail(ask) {
	if (!running()) {
		if (!ask) return '-600';
		if (!$.NSWorkspace.sharedWorkspace.launchApplication('Mail')) return 'NOMAIL';
		for (let i = 0; i < 100 && !running(); i++) delay(0.3);
		if (!running()) return 'NOSTART';
	}
	const d = $.NSAppleEventDescriptor.descriptorWithBundleIdentifier('com.apple.mail');
	let r = $.AEDeterminePermissionToAutomateTarget(d.aeDesc, 0x2a2a2a2a, 0x2a2a2a2a, false);
	if (r === -1744 && ask) r = $.AEDeterminePermissionToAutomateTarget(d.aeDesc, 0x2a2a2a2a, 0x2a2a2a2a, true);
	return String(r);
}
function run(argv) {
	const ask = argv[0] === '1';
	const m = mail(ask);
	return [m].concat(calendarAsk($.EKEventStore.alloc.init, ask)).join('\x1f');
}
`

// Access: the answer of »brain-mail zugriff«.
type Access struct {
	OK       bool   `json:"ok"`
	Quelle   string `json:"quelle"`
	Noetig   bool   `json:"noetig"` // only on a Mac does the system ask
	Mail     string `json:"mail,omitempty"`
	Kalender string `json:"kalender,omitempty"`
	// MailDaten: may Brain Setup read Mail's own data (Full Disk Access; apple_daten.go)
	MailDaten string `json:"mail_daten,omitempty"`
	Hinweis   string `json:"hinweis,omitempty"`
}

func mailState(code string) string {
	switch code {
	case "0":
		return "erlaubt"
	case "-1743":
		return "abgelehnt"
	case "-1744":
		return "nicht-gefragt"
	case "NOMAIL":
		return "fehlt"
	case "NOSTART":
		return "startet-nicht"
	}
	return "unbekannt" // -600: Mail is not open, macOS tells only for a running Mail
}

// Access reads (ask false) or asks for (ask true) the permissions for Mail and the calendar.
func (s *apple) Access(ask bool) (Access, error) {
	a := Access{OK: true, Quelle: "apple", Noetig: true}
	out, err := s.run("JavaScript", jxaAccess, boolArg(ask)) // the long time-out: the dialogs wait for the user
	if err != nil {
		if timedOut(err) {
			a.Mail, a.Kalender = "frage-offen", "frage-offen"
			a.Hinweis = "macOS wartet noch auf eine Antwort – das Fenster »„Brain Setup“ möchte …« liegt vielleicht hinter anderen Fenstern."
			return a, nil
		}
		return a, appleFailure(err, "Mail")
	}
	f := strings.Split(strings.TrimSpace(out), fieldSep)
	if len(f) < 4 {
		return a, fail("fehler", "macOS hat keine Auskunft über die Berechtigungen gegeben.")
	}
	a.Mail, a.Kalender = mailState(f[0]), calendarState(f[2])
	a.MailDaten = s.mailDataState()
	var notes []string
	switch a.Mail {
	case "abgelehnt":
		notes = append(notes, "Mail: nicht erlaubt – unter Systemeinstellungen → Datenschutz & Sicherheit → Automation bei Brain Setup »Mail« einschalten.")
	case "nicht-gefragt":
		if ask {
			notes = append(notes, "Mail: macOS hat hier nicht gefragt. Unter Systemeinstellungen → Datenschutz & Sicherheit → Automation bei Brain Setup »Mail« einschalten.")
		}
	case "fehlt":
		notes = append(notes, "Mail ist auf diesem Mac nicht eingerichtet.")
	case "startet-nicht":
		notes = append(notes, "Mail startet nicht.")
	}
	if a.Kalender != "erlaubt" && (ask || a.Kalender != "nicht-gefragt") {
		ms, _ := strconv.Atoi(f[3])
		if silentRefusal(f[1], f[2], ms, ask) {
			notes = append(notes, "Kalender: macOS hat abgelehnt, ohne zu fragen.")
		} else {
			notes = append(notes, "Kalender: "+calendarText(f[2], ask && f[1] == "0"))
		}
	}
	a.Hinweis = strings.Join(notes, " ")
	return a, nil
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
