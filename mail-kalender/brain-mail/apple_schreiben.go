package main

// Writing on the Mac (ausgang.go). Mail through AppleScript, run by Brain Setup like every other
// script (apple_darwin.go): a new outgoing message, `reply` (also to all) or `forward` of a
// message, its recipients, subject, text and attachments, then `send`. Calendar through EventKit
// (JXA): a new appointment or a change of an own one.
//
// What EventKit cannot do, and so brain-mail does not either (docs/plan-mail-schreiben.md):
//   - invite others: EKEvent.attendees is read-only in Apple's public API – an appointment with
//     attendees or rooms is refused on the Mac;
//   - answer an invitation (accept, decline, tentative): EKParticipant has no way to answer;
//   - change an appointment with attendees (the server would tell them without our approval) or
//     a series (an occurrence would need its own date);
//   - free times of others and rooms (no free/busy in EventKit) – as before, own calendar only.

import (
	"strconv"
	"strings"
)

const listSep = "\x1d"

// asCompose: a new message, or a reply / reply to all / forward of one; recipients, subject, text
// (in front of the quoted original of a reply), attachments. Arguments: mode (neu, antworten,
// allen, weiterleiten), account, mailbox, id, subject, text, to, cc, bcc, attachments (lists split
// by \x1d), expected recipients, send (1) or only look (0). Looking answers the subject and every
// recipient and deletes the message again; sending first compares the recipients with the
// expected ones (text comparison in AppleScript ignores case) and answers SENT, or DIFF and sends
// nothing.
const asCompose = `
on parts(t)
	if t is "" then return {}
	set AppleScript's text item delimiters to (ASCII character 29)
	set l to text items of t
	set AppleScript's text item delimiters to ""
	return l
end parts

on run argv
	set mode to item 1 of argv
	set acct to item 2 of argv
	set boxName to item 3 of argv
	set mid to item 4 of argv
	set subj to item 5 of argv
	set bodyText to item 6 of argv
	set toL to my parts(item 7 of argv)
	set ccL to my parts(item 8 of argv)
	set bccL to my parts(item 9 of argv)
	set attL to my parts(item 10 of argv)
	set expectL to my parts(item 11 of argv)
	set doSend to (item 12 of argv) is "1"
	tell application "Mail"
		if mode is "neu" then
			set m to make new outgoing message with properties {visible:false}
		else
			if acct is "" then
				set mb to mailbox boxName
			else
				set mb to mailbox boxName of account acct
			end if
			set orig to first message of mb whose id is (mid as integer)
			if mode is "weiterleiten" then
				set m to forward orig with opening window false
			else if mode is "allen" then
				set m to reply orig with opening window false and reply to all
			else
				set m to reply orig with opening window false
			end if
		end if
		tell m
			repeat with a in toL
				make new to recipient at end of to recipients with properties {address:(a as text)}
			end repeat
			repeat with a in ccL
				make new cc recipient at end of cc recipients with properties {address:(a as text)}
			end repeat
			repeat with a in bccL
				make new bcc recipient at end of bcc recipients with properties {address:(a as text)}
			end repeat
		end tell
		if subj is not "" then set subject of m to subj
		set got to {}
		repeat with r in to recipients of m
			set end of got to (address of r as text)
		end repeat
		repeat with r in cc recipients of m
			set end of got to (address of r as text)
		end repeat
		repeat with r in bcc recipients of m
			set end of got to (address of r as text)
		end repeat
		if not doSend then
			set s to subject of m
			delete m
			set AppleScript's text item delimiters to (ASCII character 29)
			set gotText to got as text
			set AppleScript's text item delimiters to ""
			return s & (ASCII character 31) & gotText
		end if
		set same to (count of got) is (count of expectL)
		repeat with a in got
			if expectL does not contain (a as text) then set same to false
		end repeat
		if not same then
			delete m
			return "DIFF"
		end if
		if mode is "neu" then
			set content of m to bodyText
		else if bodyText is not "" then
			set content of m to bodyText & return & return & (content of m)
		end if
		repeat with p in attL
			tell content of m
				make new attachment with properties {file name:((POSIX file (p as text)) as alias)} at after the last paragraph
			end tell
		end repeat
		send m
		return "SENT"
	end tell
end run
`

// jxaSaveEvent: a new appointment (id empty) or a change of the fields named; check (1): only
// whether the appointment may be changed here, with its title and calendar. Arguments: id, title,
// start ms, end ms, all day (1/0), location, notes, calendar name, named fields (comma
// separated), check. Answer: OK, id (or title, calendar); STATUS, status; NOTFOUND; SERIE;
// TEILNEHMER; NURLESEN; NOCAL; ERR, text.
const jxaSaveEvent = `
ObjC.import('EventKit');
ObjC.import('Foundation');
function run(argv) {
	const id = argv[0], fields = argv[8].split(','), check = argv[9] === '1';
	const store = $.EKEventStore.alloc.init;
	const st = Number($.EKEventStore.authorizationStatusForEntityType($.EKEntityTypeEvent));
	if (st !== 3) return 'STATUS\x1f' + st;
	const clean = (v) => (v === undefined || v === null) ? '' : String(v).replace(/[\x1e\x1f]/g, ' ');
	let e;
	if (id) {
		e = store.eventWithIdentifier($(id));
		if (!e || e.isNil()) return 'NOTFOUND';
		if (e.hasRecurrenceRules) return 'SERIE';
		if (!e.attendees.isNil() && e.attendees.count > 0) return 'TEILNEHMER';
		if (!e.calendar.allowsContentModifications) return 'NURLESEN';
		if (check) return ['OK', clean(e.title.js), clean(e.calendar.title.js)].join('\x1f');
	} else {
		e = $.EKEvent.eventWithEventStore(store);
	}
	const has = (f) => !id || fields.indexOf(f) >= 0;
	if (has('betreff')) e.title = $(argv[1]);
	if (has('beginn')) e.startDate = $.NSDate.dateWithTimeIntervalSince1970(Number(argv[2]) / 1000);
	if (has('ende')) e.endDate = $.NSDate.dateWithTimeIntervalSince1970(Number(argv[3]) / 1000);
	if (has('ganztags')) e.allDay = argv[4] === '1';
	if (has('ort')) e.location = $(argv[5]);
	if (has('text')) e.notes = $(argv[6]);
	if (!id || has('kalender')) {
		let cal = store.defaultCalendarForNewEvents;
		if (argv[7]) {
			cal = null;
			const all = store.calendarsForEntityType($.EKEntityTypeEvent);
			for (let i = 0; i < all.count; i++) {
				const c = all.objectAtIndex(i);
				if (String(c.title.js) === argv[7] && c.allowsContentModifications) { cal = c; break; }
			}
			if (!cal) return 'NOCAL';
		}
		if (!cal || cal.isNil()) return 'NOCAL';
		e.calendar = cal;
	}
	const err = Ref();
	if (!store.saveEventSpanCommitError(e, $.EKSpanThisEvent, true, err)) {
		const x = err[0];
		return 'ERR\x1f' + (x && !x.isNil() ? clean(x.localizedDescription.js) : '');
	}
	return 'OK\x1f' + clean(e.eventIdentifier.js);
}
`

func eventArgs(o Outgoing, id string, check bool) []string {
	fields := append([]string{}, o.Felder...)
	if o.Text != "" || o.Art == artTerminNeu {
		fields = append(fields, "text")
	}
	ms := func(s string) string {
		if s == "" {
			return "0"
		}
		t, _ := timeOf(s)
		return strconv.FormatInt(t.UnixMilli(), 10)
	}
	return []string{id, o.Betreff, ms(o.Beginn), ms(o.Ende), boolArg(o.Ganztags), o.Ort, o.Text, o.Kalender, strings.Join(fields, ","), boolArg(check)}
}

// eventAnswer: what jxaSaveEvent said, as an error for the user.
func eventAnswer(out string) ([]string, error) {
	f := strings.Split(strings.TrimSpace(out), fieldSep)
	switch f[0] {
	case "OK":
		return f[1:], nil
	case "STATUS":
		return nil, fail("keine-berechtigung", "%s", calendarText(strings.Join(f[1:], ""), false))
	case "NOTFOUND":
		return nil, fail("nicht-gefunden", "Diesen Termin gibt es nicht (mehr).")
	case "SERIE":
		return nil, fail("nicht-moeglich", "Serientermine lassen sich auf dem Mac so nicht ändern – bitte im Kalender.")
	case "TEILNEHMER":
		return nil, fail("nicht-moeglich", "Termine mit Teilnehmern lassen sich auf dem Mac nicht über Brain Agent ändern – bitte im Kalender.")
	case "NURLESEN":
		return nil, fail("nicht-moeglich", "Dieser Kalender lässt sich nicht ändern.")
	case "NOCAL":
		return nil, fail("nicht-gefunden", "Diesen Kalender gibt es nicht, oder er lässt sich nicht ändern. Die Kalender zeigt »kalender termine« (Feld kalender).")
	}
	text := ""
	if len(f) > 1 {
		text = f[1]
	}
	return nil, fail("fehler", "Der Kalender hat den Termin nicht gespeichert. %s", text)
}

func composeMode(art string) string {
	return map[string]string{artMailNeu: "neu", artMailAntworten: "antworten", artMailAllen: "allen", artMailWeiterleiten: "weiterleiten"}[art]
}

func (s *apple) compose(o Outgoing, expect []string, send bool) (string, error) {
	account, mailbox, n := "", "", 0
	if o.Art != artMailNeu {
		var err error
		if account, mailbox, n, err = parseAppleID(o.Bezug); err != nil {
			return "", err
		}
	}
	addr := func(list []string) string {
		out := make([]string, 0, len(list))
		for _, p := range list {
			if a := addressOf(p); a != "" {
				out = append(out, a)
			}
		}
		return strings.Join(out, listSep)
	}
	var files []string
	for _, f := range o.Anhaenge {
		files = append(files, f.Pfad)
	}
	out, err := s.run("AppleScript", asCompose, composeMode(o.Art), account, mailbox, strconv.Itoa(n), o.Betreff, o.Text,
		addr(o.An), addr(o.Cc), addr(o.Bcc), strings.Join(files, listSep), strings.Join(expect, listSep), boolArg(send))
	if err != nil {
		return "", s.mailFailure(err)
	}
	return strings.TrimSpace(out), nil
}

func (s *apple) Prepare(o *Outgoing) ([]string, error) {
	if len(o.OhneOriginal) > 0 {
		return nil, fail("nicht-moeglich", "Apple Mail leitet eine Mail mit allen ihren Anhängen weiter; einzelne lassen sich hier nicht wegnehmen.")
	}
	if !o.isMail() && len(o.Anhaenge) > 0 {
		return nil, fail("nicht-moeglich", "Der Kalender auf dem Mac nimmt keine Anhänge an Terminen an.")
	}
	switch o.Art {
	case artMailNeu, artMailAntworten, artMailAllen, artMailWeiterleiten:
		if o.Art != artMailNeu {
			if m, err := s.ReadMail(o.Bezug, 200); err == nil {
				o.BezugBetreff = m.Betreff
			} else {
				return nil, err
			}
		}
		out, err := s.compose(*o, nil, false)
		if err != nil {
			return nil, err
		}
		subject, list, _ := strings.Cut(out, fieldSep)
		if o.Betreff == "" {
			o.Betreff = subject
		}
		return people(splitList(list, listSep)), nil
	case artTerminNeu:
		if len(o.Teilnehmer)+len(o.Raeume) > 0 {
			return nil, fail("nicht-moeglich", "Einladungen an andere gehen auf dem Mac nicht über den Kalender (Apple erlaubt Programmen keine Teilnehmer). Ein eigener Termin ohne Teilnehmer geht.")
		}
		return nil, nil
	case artTerminAendern:
		if len(o.Teilnehmer)+len(o.Raeume) > 0 {
			return nil, fail("nicht-moeglich", "Teilnehmer lassen sich auf dem Mac nicht über Brain Agent einladen.")
		}
		out, err := s.run("JavaScript", jxaSaveEvent, eventArgs(*o, o.Bezug, true)...)
		if err != nil {
			return nil, appleFailure(err, "Kalender")
		}
		f, err := eventAnswer(out)
		if err != nil {
			return nil, err
		}
		if len(f) > 0 {
			o.BezugBetreff = f[0]
		}
		if len(f) > 1 && o.Kalender == "" {
			o.Kalender = f[1]
		}
		return nil, nil
	case artTerminAntwort:
		return nil, fail("nicht-moeglich", "Auf dem Mac lassen sich Einladungen nicht über Brain Agent annehmen oder absagen (Apple erlaubt es Programmen nicht) – bitte im Kalender antworten.")
	}
	return nil, fail("eingabe", "Unbekannte Art »%s«.", o.Art)
}

func (s *apple) Deliver(o Outgoing, expect []string) (string, error) {
	switch o.Art {
	case artMailNeu, artMailAntworten, artMailAllen, artMailWeiterleiten:
		out, err := s.compose(o, expect, true)
		if err != nil {
			return "", err
		}
		switch out {
		case "SENT":
			return "", nil
		case "DIFF":
			return "", fail("nicht-moeglich", "Mail würde an andere Empfänger senden als freigegeben. Nichts gesendet – bitte den Entwurf neu anlegen.")
		}
		return "", fail("fehler", "Mail hat die Nachricht nicht gesendet.")
	case artTerminNeu, artTerminAendern:
		id := ""
		if o.Art == artTerminAendern {
			id = o.Bezug
		}
		out, err := s.run("JavaScript", jxaSaveEvent, eventArgs(o, id, false)...)
		if err != nil {
			return "", appleFailure(err, "Kalender")
		}
		f, err := eventAnswer(out)
		if err != nil {
			return "", err
		}
		if len(f) > 0 {
			return f[0], nil
		}
		return "", nil
	}
	return "", fail("nicht-moeglich", "Das geht auf dem Mac nicht.")
}
