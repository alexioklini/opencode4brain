package main

// `mail zeigen <id>` and `kalender zeigen <id>`: bring one mail or appointment to the front in the
// user's own program – Outlook opens it in its window, Apple Mail and Calendar show it, Microsoft
// 365 opens it in the browser. Nothing is read out and nothing changes. Brain Agent calls it when the
// user clicks a mail or appointment in the chat or in a view (setup: link »brain-mail:mail/<id>«,
// release »fenster«); the model may call it too when the user asks to open one.

import (
	"encoding/json"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// showSource: a source that can show one item in its program.
type showSource interface {
	ShowMail(id string) error
	ShowEvent(id string) error
}

// openURL: an address handed to the system (Mail's message:, Calendar's ical:, a web page).
// Replaced in tests.
var openURL = func(link string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", link).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	}
	return exec.Command("xdg-open", link).Start()
}

func showItem(src Source, kind, id string) (map[string]any, error) {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 2048 || strings.ContainsAny(id, "\x00\r\n") {
		return nil, fail("eingabe", "Die Kennung fehlt – sie steht in »id« der Treffer von »mail suchen« oder »kalender termine«.")
	}
	s, ok := src.(showSource)
	if !ok {
		return nil, fail("nicht-moeglich", "Öffnen gibt es mit %s nicht.", sourceTitle(src.Name()))
	}
	var err error
	if kind == "mail" {
		err = s.ShowMail(id)
	} else {
		err = s.ShowEvent(id)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "geoeffnet": kind, "quelle": src.Name()}, nil
}

// ---- Apple Mail and Calendar ---------------------------------------------------------------------

// messageURL: Mail opens a message by its Message-ID header (message://%3C…%3E).
func messageURL(header string) string {
	h := strings.TrimSpace(header)
	h = strings.TrimSuffix(strings.TrimPrefix(h, "<"), ">")
	return "message://%3C" + url.PathEscape(h) + "%3E"
}

// asMessageID: the Message-ID header of one message (the script way, without »Mail-Daten lesen«).
const asMessageID = `
on run argv
	set acct to item 1 of argv
	set boxName to item 2 of argv
	set mid to (item 3 of argv) as integer
	tell application "Mail"
		if acct is "" then
			set mb to mailbox boxName
		else
			set mb to mailbox boxName of account acct
		end if
		return message id of (first message of mb whose id is mid)
	end tell
end run`

// asOpenMessage: Mail opens the message in its own window (or, where that fails, selects it in the
// viewer) and comes to the front. message:// only brought Mail forward, without the mail, for a mail in
// a mailbox »Auf meinem Mac« (mac-test, beta 145).
const asOpenMessage = `
on run argv
	set acct to item 1 of argv
	set boxName to item 2 of argv
	set mid to (item 3 of argv) as integer
	tell application "Mail"
		if acct is "" then
			set mb to mailbox boxName
		else
			set mb to mailbox boxName of account acct
		end if
		set m to first message of mb whose id is mid
		try
			open m
		on error
			if (count of message viewers) is 0 then make new message viewer
			set selected mailboxes of message viewer 1 to {mb}
			set selected messages of message viewer 1 to {m}
		end try
		activate
	end tell
	return "geoeffnet"
end run`

func (s *apple) ShowMail(id string) error {
	account, mailbox, n, err := parseAppleID(id)
	if err != nil {
		return err
	}
	if s.run != nil {
		out, err := s.run("AppleScript", asOpenMessage, account, mailbox, strconv.Itoa(n))
		if err == nil && strings.TrimSpace(out) == "geoeffnet" {
			return nil
		}
		if err != nil && timedOut(err) {
			return s.mailFailure(err)
		}
		// otherwise (no message with that id, Mail not to be steered): the way by its Message-ID
	}
	header := ""
	if s.data != nil {
		out, err := s.data("mail-lesen", map[string]any{"ref": dataRef(account, mailbox, n), "max_zeichen": 1})
		if err == nil {
			var d struct {
				Kennung string `json:"kennung"`
			}
			if json.Unmarshal([]byte(out), &d) == nil {
				header = d.Kennung
			}
		} else if !s.scriptWay(err) {
			return err
		}
	}
	if header == "" { // Brain Setup before 0.30.0 or no »Mail-Daten lesen«: ask Mail
		out, err := s.run("AppleScript", asMessageID, account, mailbox, strconv.Itoa(n))
		if err != nil {
			return s.mailFailure(err)
		}
		header = strings.TrimSpace(out)
	}
	if header == "" {
		return fail("nicht-gefunden", "Nicht gefunden – die Mail ist nicht (mehr) da.")
	}
	if err := openURL(messageURL(header)); err != nil {
		return failWith(err, "fehler", "Mail ließ sich nicht öffnen.")
	}
	return nil
}

// ShowEvent: Calendar shows an event by its EventKit identifier (the id of `kalender termine`).
func (s *apple) ShowEvent(id string) error {
	if strings.HasPrefix(id, "a1.") || strings.HasPrefix(id, "g1.") {
		return fail("eingabe", "Die Kennung »%s« ist kein Termin aus »kalender termine« auf diesem Mac.", short(id))
	}
	if err := openURL("ical://ekevent/" + url.PathEscape(id) + "?method=show&options=more"); err != nil {
		return failWith(err, "fehler", "Der Kalender ließ sich nicht öffnen.")
	}
	return nil
}

// ---- Microsoft 365 ---------------------------------------------------------------------------

func (g *graph) showLink(kind, id string) error {
	raw, err := parseGraphID(id)
	if err != nil {
		return err
	}
	var v struct {
		WebLink string `json:"webLink"`
	}
	if err := g.do("GET", "/me/"+kind+"/"+url.PathEscape(raw)+"?$select=webLink", nil, &v); err != nil {
		return err
	}
	if !strings.HasPrefix(v.WebLink, "https://") {
		return fail("nicht-gefunden", "Microsoft 365 nennt keinen Link dafür.")
	}
	if err := openURL(v.WebLink); err != nil {
		return failWith(err, "fehler", "Der Browser ließ sich nicht öffnen.")
	}
	return nil
}

func (g *graph) ShowMail(id string) error  { return g.showLink("messages", id) }
func (g *graph) ShowEvent(id string) error { return g.showLink("events", id) }

// ---- Outlook ---------------------------------------------------------------------------------

// show: Outlook opens the item in its own window (an appointment of a series asks itself whether
// the one or the series is meant).
func (s *outlook) show(id string) error {
	it, err := s.item(id)
	if err != nil {
		return err
	}
	defer it.Release()
	if _, err := it.Call("Display", false); err != nil {
		return outlookFailure(err)
	}
	if insp, err := get(it, "GetInspector"); err == nil { // a property of the item
		insp.Call("Activate")
		insp.Release()
	}
	bringToFront(str(it, "Subject"))
	return nil
}

// bringToFront: the window Outlook opened in front of every other (front_windows.go); nothing elsewhere.
var bringToFront = func(subject string) {}

func (s *outlook) ShowMail(id string) error  { return s.show(id) }
func (s *outlook) ShowEvent(id string) error { return s.show(id) }

// ---- the test fence ----------------------------------------------------------------------------

// An acceptance run shows only its invented items: a mail when it is marked, an appointment when a
// marked one from a year back to eight years ahead has its id.
const fenceShowYears = 9

func (s *fenced) ShowMail(id string) error {
	if _, err := s.ReadMail(id, 200); err != nil {
		return err
	}
	inner, ok := s.src.(showSource)
	if !ok {
		return fail("nicht-moeglich", "Öffnen gibt es mit %s nicht.", sourceTitle(s.src.Name()))
	}
	return inner.ShowMail(id)
}

func (s *fenced) ShowEvent(id string) error {
	inner, ok := s.src.(showSource)
	if !ok {
		return fail("nicht-moeglich", "Öffnen gibt es mit %s nicht.", sourceTitle(s.src.Name()))
	}
	// year by year from a year back to eight ahead: the invented appointments lie years ahead (March
	// 2031, mac-test beta 145: »nicht (mehr) da« with only the year around today), and EventKit takes
	// no span of more than four years at once
	t := now().AddDate(-1, 0, 0)
	for y := 0; y < fenceShowYears; y++ {
		list, err := s.Events(t.AddDate(y, 0, 0), t.AddDate(y+1, 0, 0), 1000)
		if err != nil {
			return err
		}
		for _, e := range list {
			if e.ID == id {
				return inner.ShowEvent(id)
			}
		}
	}
	return fail("nicht-gefunden", "Nicht gefunden – der Termin ist nicht (mehr) da.")
}
