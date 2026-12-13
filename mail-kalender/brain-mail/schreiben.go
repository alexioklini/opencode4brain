package main

// The commands that write (ausgang.go says how a send is decided):
//
//	brain-mail mail neu --datei F [--entwurf]
//	brain-mail mail antworten <id> --datei F [--allen] [--entwurf]
//	brain-mail mail weiterleiten <id> --datei F [--entwurf]
//	brain-mail kalender neu --datei F [--entwurf]
//	brain-mail kalender aendern <id> --datei F [--entwurf]
//	brain-mail kalender antworten <id> --antwort zusage|absage|vorbehalt [--datei F] [--ohne-nachricht] [--entwurf]
//	brain-mail kalender raeume [--text X]                     (Windows: the rooms of the address book)
//	brain-mail ausgang [--alle]                               the outbox
//	brain-mail ausgang zeigen|verwerfen <id>
//	brain-mail ausgang aendern <id> --datei F
//	brain-mail ausgang senden <id> --hash H                   only the window (release »fenster«)

import (
	"os"
	"sort"
	"strings"
	"time"
)

// outbound: a source that writes. Prepare works out who would get something (addresses, lower
// case; a name where the source knows no address) and fills what the user is shown – nothing is
// changed yet. Deliver does it; expect: the recipients the user approved (nil when nobody else
// gets anything) – a source that works them out again stops when they differ.
type outbound interface {
	Prepare(o *Outgoing) ([]string, error)
	Deliver(o Outgoing, expect []string) (string, error)
}

// roomSource: a source that knows the rooms of the organisation (Outlook: the room lists of the
// address book).
type roomSource interface {
	Rooms(text string) ([]Room, error)
}

// Room: a meeting room or another resource that can be booked.
type Room struct {
	Name    string `json:"name"`
	Adresse string `json:"adresse"`
}

const (
	waitHint = "Wartet auf die Freigabe des Nutzers: er sieht Empfänger, Betreff und Text im Fenster und sendet, ändert oder verwirft dort. Nicht noch einmal senden."
	// why a draft waits, one line for the user
	whyNotListed   = "Nicht alle Empfänger stehen auf der Freigabeliste."
	whyNoList      = "Die Freigabeliste war nicht erreichbar oder nicht gültig."
	whyDraftWanted = "Als Entwurf angelegt."
)

var writeKinds = map[string]string{
	"mail neu": artMailNeu, "mail antworten": artMailAntworten, "mail weiterleiten": artMailWeiterleiten,
	"kalender neu": artTerminNeu, "kalender aendern": artTerminAendern, "kalender antworten": artTerminAntwort,
}

// writeCommand: handles the commands above; false when the command is none of them.
func writeCommand(a args, c Config, src Source, w writer) (bool, error) {
	if len(a.pos) < 2 && !(len(a.pos) == 1 && a.pos[0] == "ausgang") {
		return false, nil
	}
	if a.pos[0] == "ausgang" {
		return true, outboxCommand(a, c, src, w)
	}
	if len(a.pos) >= 2 && a.pos[0] == "kalender" && a.pos[1] == "raeume" && len(a.pos) == 2 {
		return true, rooms(a, src, w)
	}
	art, ok := writeKinds[a.pos[0]+" "+a.pos[1]]
	if !ok {
		return false, nil
	}
	o := Outgoing{Art: art}
	needsID := art != artMailNeu && art != artTerminNeu
	if needsID != (len(a.pos) == 3) {
		if needsID {
			return true, fail("eingabe", "Nach »%s %s« steht die Kennung (id) aus »mail suchen« oder »kalender termine«.", a.pos[0], a.pos[1])
		}
		return true, fail("eingabe", "»%s %s« bekommt keine Kennung, nur --datei.", a.pos[0], a.pos[1])
	}
	file := a.str("datei")
	if art == artTerminAntwort {
		o.Antwort = strings.ToLower(a.str("antwort"))
		if o.Antwort != "zusage" && o.Antwort != "absage" && o.Antwort != "vorbehalt" {
			return true, fail("eingabe", "--antwort ist zusage, absage oder vorbehalt.")
		}
		o.Nachricht = !a.on("ohne-nachricht")
	} else if file == "" {
		return true, fail("eingabe", "--datei nennt die Datei mit Kopfzeilen und Text (siehe Skill).")
	}
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return true, fail("eingabe", "Die Datei %s gibt es nicht.", file)
		}
		parsed, err := parseDraftFile(data, art, now())
		if err != nil {
			return true, err
		}
		parsed.Antwort, parsed.Nachricht = o.Antwort, o.Nachricht
		o = parsed
	}
	if needsID {
		o.Bezug = a.pos[2]
	}
	if art == artMailAntworten && a.on("allen") {
		o.Art = artMailAllen
	}
	return true, submit(o, c, src, w, a.on("entwurf"))
}

func outboundOf(src Source) (outbound, error) {
	if out, ok := src.(outbound); ok {
		return out, nil
	}
	return nil, fail("nicht-moeglich", "Schreiben geht mit %s noch nicht – nur mit Outlook unter Windows und Apple Mail auf dem Mac.", sourceTitle(src.Name()))
}

func sourceTitle(name string) string {
	switch name {
	case "graph":
		return "Microsoft 365 (Graph)"
	case "apple":
		return "Apple Mail"
	case "outlook":
		return "Outlook"
	}
	return name
}

// submit: done at once when nobody else gets anything, sent at once when the list covers every
// recipient, otherwise into the outbox to wait for the user.
func submit(o Outgoing, c Config, src Source, w writer, draftOnly bool) error {
	out, err := outboundOf(src)
	if err != nil {
		return err
	}
	if err := forwardOriginals(&o, src); err != nil {
		return err
	}
	who, err := out.Prepare(&o)
	if err != nil {
		return err
	}
	classifyAttachments(&o, chatFolders(c), w.dir, nil)
	d := Draft{ID: newDraftID(), Quelle: src.Name(), Sitzung: strings.TrimSpace(os.Getenv("OPENCODE_SESSION_ID")),
		Erstellt: isoTime(now()), Inhalt: o, Empfaenger: who}
	if d.Empfaenger == nil {
		d.Empfaenger = []string{}
	}
	if len(who) == 0 {
		// an own appointment, an answer without a message: nobody else is told anything
		return deliver(&d, out, w, nil, map[string]any{"ok": true, "erledigt": true, "art": o.Art})
	}
	if why := attachReason(o); why != "" && !draftOnly {
		d.Grund = why
	} else if !draftOnly {
		list := allowFetch(c)
		if list.coversAll(who) {
			return deliver(&d, out, w, who, map[string]any{"ok": true, "gesendet": true, "direkt": true, "art": o.Art, "empfaenger": len(who)})
		}
		d.Grund = whyNotListed
		if list.reason != "" {
			d.Grund = whyNoList
		}
	} else {
		d.Grund = whyDraftWanted
	}
	d.Status = "wartet"
	if err := saveDraft(w, &d); err != nil {
		return err
	}
	return w.plain(waiting(d))
}

func waiting(d Draft) map[string]any {
	return map[string]any{"ok": true, "gesendet": false, "freigabe": "wartet", "entwurf": d.ID, "art": d.Inhalt.Art,
		"empfaenger": len(d.Empfaenger), "hinweis": waitHint}
}

// deliver: does it and keeps the result in the outbox (what was sent, when; a failure with its reason).
func deliver(d *Draft, out outbound, w writer, expect []string, answer map[string]any) error {
	err := attachUnchanged(d.Inhalt)
	id := ""
	if err == nil {
		id, err = out.Deliver(d.Inhalt, expect)
	}
	d.Erledigt = isoTime(now())
	if err != nil {
		f := asFailure(err)
		d.Status, d.Fehler = "fehler", f.Text
		_ = saveDraft(w, d)
		return err
	}
	d.Status = "gesendet"
	if expect == nil {
		d.Status = "erledigt"
	}
	_ = saveDraft(w, d)
	if id != "" {
		answer["id"] = id
	}
	return w.plain(answer)
}

func outboxCommand(a args, c Config, src Source, w writer) error {
	if len(a.pos) == 1 {
		list := listDrafts(w)
		views := []map[string]any{}
		for _, d := range list {
			if d.Status == "wartet" || a.on("alle") || len(views) < 20 {
				views = append(views, draftView(d))
			}
		}
		return w.result("ausgang", len(views), map[string]any{"ausgang": views})
	}
	if len(a.pos) != 3 {
		return fail("eingabe", "Aufruf: brain-mail ausgang [zeigen|aendern|senden|verwerfen <id>]")
	}
	d, err := loadDraft(w, a.pos[2])
	if err != nil {
		return err
	}
	switch a.pos[1] {
	case "zeigen":
		// a waiting draft: the plugin opens the approval in the window again (core.js mailWaitingDrafts)
		var extra map[string]any
		if d.Status == "wartet" {
			extra = map[string]any{"freigabe": "wartet", "entwurf": d.ID}
		}
		return w.resultWith("ausgang", 1, draftView(d), extra)
	case "verwerfen":
		if d.Status != "wartet" {
			return fail("nicht-moeglich", "Dieser Entwurf wartet nicht mehr (%s).", d.Status)
		}
		d.Status, d.Erledigt = "verworfen", isoTime(now())
		if err := saveDraft(w, &d); err != nil {
			return err
		}
		return w.plain(map[string]any{"ok": true, "verworfen": true, "entwurf": d.ID})
	case "aendern":
		if d.Status != "wartet" {
			return fail("nicht-moeglich", "Dieser Entwurf wartet nicht mehr (%s).", d.Status)
		}
		file := a.str("datei")
		data, err := os.ReadFile(file)
		if file == "" || err != nil {
			return fail("eingabe", "--datei nennt die Datei mit dem geänderten Entwurf.")
		}
		art := d.Inhalt.Art
		if art == artMailAllen {
			art = artMailAntworten
		}
		o, err := parseDraftFile(data, art, now())
		if err != nil {
			return err
		}
		o.Art, o.Bezug, o.Antwort, o.Nachricht = d.Inhalt.Art, d.Inhalt.Bezug, d.Inhalt.Antwort, d.Inhalt.Nachricht
		if d.Quelle != src.Name() {
			return fail("nicht-moeglich", "Dieser Entwurf gehört zu %s.", sourceTitle(d.Quelle))
		}
		out, err := outboundOf(src)
		if err != nil {
			return err
		}
		if err := forwardOriginals(&o, src); err != nil {
			return err
		}
		who, err := out.Prepare(&o)
		if err != nil {
			return err
		}
		classifyAttachments(&o, chatFolders(c), w.dir, d.Inhalt.Anhaenge)
		if why := attachReason(o); why != "" {
			d.Grund = why
		}
		if who == nil {
			who = []string{}
		}
		d.Inhalt, d.Empfaenger = o, who
		if err := saveDraft(w, &d); err != nil {
			return err
		}
		return w.plain(waiting(d))
	case "senden":
		// Only the window gets here (freigabe.go: the release »fenster«), with the hash of what it showed.
		if d.Status != "wartet" {
			return fail("nicht-moeglich", "Dieser Entwurf wartet nicht mehr (%s).", d.Status)
		}
		if h := a.str("hash"); h == "" || h != draftHash(d) {
			return fail("eingabe", "Der Entwurf hat sich inzwischen geändert – bitte noch einmal ansehen.")
		}
		if d.Quelle != src.Name() {
			return fail("nicht-moeglich", "Dieser Entwurf gehört zu %s.", sourceTitle(d.Quelle))
		}
		out, err := outboundOf(src)
		if err != nil {
			return err
		}
		return deliver(&d, out, w, d.Empfaenger, map[string]any{"ok": true, "gesendet": true, "entwurf": d.ID, "art": d.Inhalt.Art,
			"empfaenger": len(d.Empfaenger)})
	}
	return fail("eingabe", "Unbekannter Befehl »ausgang %s«.", a.pos[1])
}

func rooms(a args, src Source, w writer) error {
	r, ok := src.(roomSource)
	if !ok {
		return fail("nicht-moeglich", "Räume kennt nur Outlook unter Windows (über das Adressbuch der Organisation).")
	}
	list, err := r.Rooms(a.str("text"))
	if err != nil {
		return err
	}
	return w.result("raeume", len(list), map[string]any{"quelle": src.Name(), "raeume": list})
}

// roomSlots: the free times of the people (lists) in which at least one of the rooms is free as
// well, each with the rooms that are – one room after the other, then joined by time.
func roomSlots(people [][]Busy, rooms []string, busy map[string][]Busy, from, to time.Time, length, begin, end time.Duration, max int) []map[string]any {
	type key struct{ b, e time.Time }
	found := map[key][]string{}
	for _, room := range rooms {
		list, ok := busy[room]
		if !ok {
			continue
		}
		for _, s := range freeSlots(append(append([][]Busy{}, people...), list), from, to, length, begin, end, 200) {
			k := key{s.Beginn, s.Ende}
			found[k] = append(found[k], room)
		}
	}
	keys := make([]key, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if !keys[i].b.Equal(keys[j].b) {
			return keys[i].b.Before(keys[j].b)
		}
		return keys[i].e.Before(keys[j].e)
	})
	out := []map[string]any{}
	for _, k := range keys {
		if len(out) >= max {
			break
		}
		out = append(out, map[string]any{"beginn": isoTime(k.b), "ende": isoTime(k.e), "raeume": found[k]})
	}
	return out
}
