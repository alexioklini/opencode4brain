package main

// Writing through Outlook's object model (ausgang.go): a new mail (Application.CreateItem), a
// reply, a reply to all or a forward of a mail (MailItem.Reply/ReplyAll/Forward – Outlook quotes
// the original and keeps the attachments of a forward), an appointment or a meeting with attendees
// and rooms (AppointmentItem, MeetingStatus olMeeting, Recipient.Type olResource for a room), a
// change of an own appointment (sent to the attendees as an update when it is a meeting) and the
// answer to an invitation (AppointmentItem.Respond). Rooms come from the room lists of the address
// book (»Alle Räume« / »All Rooms« of Exchange); their free times, like those of people, from
// Recipient.FreeBusy (outlook.go).
//
// Outlook's »Object Model Guard« may ask the user »Ein Programm versucht, E-Mails in Ihrem Namen
// zu senden« on Send when the antivirus is not reported as current – that is Outlook's own
// approval on top of ours, for the user to answer.

import (
	"html"
	"regexp"
	"sort"
	"strings"
)

// Outlook's numbers for writing.
const (
	olMailItem         = 0
	olAppointmentItem  = 1
	olTo               = 1
	olCC               = 2
	olBCC              = 3
	olOrganizer        = 0
	olRequired         = 1
	olResource         = 3
	olNonMeeting       = 0
	olMeeting          = 1
	olMeetingReceived  = 3
	olDiscard          = 1
	olFormatHTML       = 2
	olMeetingTentative = 2
	olMeetingAccepted  = 3
	olMeetingDeclined  = 4
	propSMTPAddress    = "http://schemas.microsoft.com/mapi/proptag/0x39FE001E"
)

// recipientAddress: the SMTP address of a recipient (an Exchange one has an X.500 address);
// its name when none can be found – such a recipient is never on the allow-list.
func recipientAddress(r dispatch) string {
	addr := strings.TrimSpace(str(r, "Address"))
	if strings.Contains(addr, "@") && !strings.HasPrefix(strings.ToLower(addr), "/o=") {
		return strings.ToLower(addr)
	}
	if pa, err := get(r, "PropertyAccessor"); err == nil {
		v, err := pa.Call("GetProperty", propSMTPAddress)
		pa.Release()
		if s, ok := v.(string); err == nil && ok && strings.Contains(s, "@") {
			return strings.ToLower(strings.TrimSpace(s))
		}
	}
	if ae, err := get(r, "AddressEntry"); err == nil {
		defer ae.Release()
		if s := entryAddress(ae); s != "" {
			return s
		}
	}
	return strings.TrimSpace(str(r, "Name"))
}

// entryAddress: the SMTP address of an address book entry ("" when it has none).
func entryAddress(ae dispatch) string {
	if u, err := call(ae, "GetExchangeUser"); err == nil {
		s := strings.TrimSpace(str(u, "PrimarySmtpAddress"))
		u.Release()
		if s != "" {
			return strings.ToLower(s)
		}
	}
	if s := strings.TrimSpace(str(ae, "Address")); strings.Contains(s, "@") && !strings.HasPrefix(strings.ToLower(s), "/o=") {
		return strings.ToLower(s)
	}
	return ""
}

// recipientsOf: everyone the item goes to, without the organizer of a meeting.
func recipientsOf(item dispatch) []string {
	out := []string{}
	rs, err := get(item, "Recipients")
	if err != nil {
		return out
	}
	defer rs.Release()
	for i, n := 1, num(rs, "Count"); i <= n; i++ {
		r, err := call(rs, "Item", i)
		if err != nil {
			continue
		}
		if num(r, "Type") != olOrganizer || num(item, "MeetingStatus") == olNonMeeting {
			if a := recipientAddress(r); a != "" {
				out = append(out, a)
			}
		}
		r.Release()
	}
	return out
}

func (s *outlook) app() (dispatch, error) {
	a, err := get(s.ns, "Application")
	return a, outlookFailure(err)
}

// addRecipients: each person with its kind (olTo, olCC, olBCC, olRequired, olResource).
func addRecipients(item dispatch, people []string, kind int) error {
	if len(people) == 0 {
		return nil
	}
	rs, err := get(item, "Recipients")
	if err != nil {
		return outlookFailure(err)
	}
	defer rs.Release()
	for _, p := range people {
		addr := addressOf(p)
		if addr == "" {
			addr = p
		}
		r, err := call(rs, "Add", addr)
		if err != nil {
			return outlookFailure(err)
		}
		err = setProp(r, "Type", kind)
		r.Release()
		if err != nil {
			return outlookFailure(err)
		}
	}
	_, _ = rs.Call("ResolveAll")
	return nil
}

var htmlBodyTag = regexp.MustCompile(`(?i)<body[^>]*>`)

// crlf: line ends as Windows writes them.
func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

// putText: the text above what Outlook put into a reply or forward (the quoted original): into
// the HTML of an HTML mail, else in front of the plain text.
func putText(item dispatch, text string) error {
	if text == "" {
		return nil
	}
	if num(item, "BodyFormat") == olFormatHTML {
		old := str(item, "HTMLBody")
		lines := strings.Split(html.EscapeString(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
		part := `<div style="font-family:Calibri,Arial,sans-serif;font-size:11pt">` + strings.Join(lines, "<br>") + "</div><br>"
		if loc := htmlBodyTag.FindStringIndex(old); loc != nil {
			return setProp(item, "HTMLBody", old[:loc[1]]+part+old[loc[1]:])
		}
		return setProp(item, "HTMLBody", part+old)
	}
	return setProp(item, "Body", crlf(text)+"\r\n\r\n"+str(item, "Body"))
}

// buildMail: the unsaved mail of o – nothing is sent or kept yet (Close(olDiscard) drops it).
func (s *outlook) buildMail(o *Outgoing) (dispatch, error) {
	var item dispatch
	var err error
	if o.Art == artMailNeu {
		app, err := s.app()
		if err != nil {
			return nil, err
		}
		item, err = call(app, "CreateItem", olMailItem)
		app.Release()
		if err != nil {
			return nil, outlookFailure(err)
		}
	} else {
		orig, err := s.item(o.Bezug)
		if err != nil {
			return nil, err
		}
		if c := num(orig, "Class"); c != olMail && c != olMeetingRequest {
			orig.Release()
			return nil, fail("eingabe", "Die Kennung gehört zu keiner Mail.")
		}
		o.BezugBetreff = str(orig, "Subject")
		method := map[string]string{artMailAntworten: "Reply", artMailAllen: "ReplyAll", artMailWeiterleiten: "Forward"}[o.Art]
		item, err = call(orig, method)
		orig.Release()
		if err != nil {
			return nil, outlookFailure(err)
		}
	}
	discard := func(e error) (dispatch, error) { _, _ = item.Call("Close", olDiscard); item.Release(); return nil, e }
	for _, part := range []struct {
		list []string
		kind int
	}{{o.An, olTo}, {o.Cc, olCC}, {o.Bcc, olBCC}} {
		if err := addRecipients(item, part.list, part.kind); err != nil {
			return discard(err)
		}
	}
	if o.Betreff != "" {
		err = setProp(item, "Subject", o.Betreff)
	} else {
		o.Betreff = str(item, "Subject") // »AW: …«, »WG: …« as Outlook makes it
	}
	if err == nil && o.Art == artMailNeu {
		err = setProp(item, "Body", crlf(o.Text))
	} else if err == nil {
		err = putText(item, o.Text)
	}
	if err != nil {
		return discard(outlookFailure(err))
	}
	if err := dropOriginals(item, o.OhneOriginal); err != nil {
		return discard(err)
	}
	if err := addAttachments(item, o.Anhaenge); err != nil {
		return discard(err)
	}
	return item, nil
}

// addAttachments: the files of the draft, by value (Attachments.Add, as Outlook copies them).
func addAttachments(item dispatch, files []Datei) error {
	if len(files) == 0 {
		return nil
	}
	atts, err := get(item, "Attachments")
	if err != nil {
		return outlookFailure(err)
	}
	defer atts.Release()
	for _, f := range files {
		if _, err := atts.Call("Add", f.Pfad); err != nil {
			return outlookFailure(err)
		}
	}
	return nil
}

// dropOriginals: the attachments of a forwarded mail the user took away (by file name).
func dropOriginals(item dispatch, names []string) error {
	if len(names) == 0 {
		return nil
	}
	atts, err := get(item, "Attachments")
	if err != nil {
		return outlookFailure(err)
	}
	defer atts.Release()
	for i := num(atts, "Count"); i >= 1; i-- {
		at, err := call(atts, "Item", i)
		if err != nil {
			return outlookFailure(err)
		}
		name := str(at, "FileName")
		for _, n := range names {
			if strings.EqualFold(n, name) {
				if _, err := at.Call("Delete"); err != nil {
					at.Release()
					return outlookFailure(err)
				}
				break
			}
		}
		at.Release()
	}
	return nil
}

func sameRecipients(a, b []string) bool {
	norm := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, p := range list {
			if addr := addressOf(p); addr != "" {
				out = append(out, addr)
			} else {
				out = append(out, strings.ToLower(strings.TrimSpace(p)))
			}
		}
		sort.Strings(out)
		return out
	}
	x, y := norm(a), norm(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

var errOtherRecipients = fail("nicht-moeglich", "Outlook würde an andere Empfänger senden als freigegeben. Nichts gesendet – bitte den Entwurf neu anlegen.")

func (s *outlook) Prepare(o *Outgoing) ([]string, error) {
	switch o.Art {
	case artMailNeu, artMailAntworten, artMailAllen, artMailWeiterleiten:
		item, err := s.buildMail(o)
		if err != nil {
			return nil, err
		}
		who := recipientsOf(item)
		_, _ = item.Call("Close", olDiscard)
		item.Release()
		return who, nil
	case artTerminNeu:
		return people(append(append([]string{}, o.Teilnehmer...), o.Raeume...)), nil
	case artTerminAendern:
		it, err := s.ownAppointment(o)
		if err != nil {
			return nil, err
		}
		defer it.Release()
		if num(it, "MeetingStatus") != olMeeting && len(o.Teilnehmer)+len(o.Raeume) == 0 {
			return nil, nil
		}
		return people(append(append(recipientsOf(it), o.Teilnehmer...), o.Raeume...)), nil
	case artTerminAntwort:
		appt, err := s.invitation(o)
		if err != nil {
			return nil, err
		}
		defer appt.Release()
		if !o.Nachricht {
			return nil, nil
		}
		return []string{organizerOf(appt)}, nil
	}
	return nil, fail("eingabe", "Unbekannte Art »%s«.", o.Art)
}

// people: the addresses (lower case), each once.
func people(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range list {
		a := addressOf(p)
		if a == "" {
			a = strings.TrimSpace(p)
		}
		if a != "" && !seen[strings.ToLower(a)] {
			seen[strings.ToLower(a)] = true
			out = append(out, a)
		}
	}
	return out
}

// ownAppointment: the appointment of o.Bezug, when it may be changed here: not an invitation of
// someone else, not a series (a single date of it would need its own id).
func (s *outlook) ownAppointment(o *Outgoing) (dispatch, error) {
	it, err := s.item(o.Bezug)
	if err != nil {
		return nil, err
	}
	if num(it, "Class") != 26 { // olAppointment
		it.Release()
		return nil, fail("eingabe", "Die Kennung gehört zu keinem Termin aus »kalender termine«.")
	}
	if flag(it, "IsRecurring") {
		it.Release()
		return nil, fail("nicht-moeglich", "Serientermine lassen sich so noch nicht ändern – bitte in Outlook.")
	}
	if ms := num(it, "MeetingStatus"); ms != olNonMeeting && ms != olMeeting {
		it.Release()
		return nil, fail("nicht-moeglich", "Das ist eine Einladung von jemand anderem: zusagen, absagen oder mit Vorbehalt antworten (kalender antworten).")
	}
	o.BezugBetreff = str(it, "Subject")
	return it, nil
}

// invitation: the appointment of an invitation – o.Bezug may be the appointment or the mail with it.
func (s *outlook) invitation(o *Outgoing) (dispatch, error) {
	it, err := s.item(o.Bezug)
	if err != nil {
		return nil, err
	}
	if num(it, "Class") == olMeetingRequest {
		appt, err := call(it, "GetAssociatedAppointment", true)
		it.Release()
		if err != nil {
			return nil, outlookFailure(err)
		}
		it = appt
	}
	if num(it, "MeetingStatus") != olMeetingReceived {
		it.Release()
		return nil, fail("nicht-moeglich", "Das ist keine Einladung von jemand anderem – nur Einladungen lassen sich annehmen oder absagen.")
	}
	o.BezugBetreff = str(it, "Subject")
	return it, nil
}

func organizerOf(appt dispatch) string {
	if ae, err := call(appt, "GetOrganizer"); err == nil {
		a := entryAddress(ae)
		ae.Release()
		if a != "" {
			return a
		}
	}
	return strings.TrimSpace(str(appt, "Organizer"))
}

// setEvent: the fields of o that are named (all of them for a new appointment).
func setEvent(it dispatch, o Outgoing) error {
	type field struct {
		name  string
		prop  string
		value any
	}
	fields := []field{{"betreff", "Subject", o.Betreff}, {"ort", "Location", o.Ort}, {"ganztags", "AllDayEvent", o.Ganztags}}
	if o.Beginn != "" {
		fields = append(fields, field{"beginn", "Start", o.start()}, field{"ende", "End", o.end()})
	}
	for _, f := range fields {
		if !o.named(f.name) {
			continue
		}
		if err := setProp(it, f.prop, f.value); err != nil {
			return outlookFailure(err)
		}
	}
	if o.Text != "" || o.Art == artTerminNeu {
		if err := setProp(it, "Body", crlf(o.Text)); err != nil {
			return outlookFailure(err)
		}
	}
	// a change adds files; those the appointment has stay
	return addAttachments(it, o.Anhaenge)
}

func (s *outlook) Deliver(o Outgoing, expect []string) (string, error) {
	switch o.Art {
	case artMailNeu, artMailAntworten, artMailAllen, artMailWeiterleiten:
		item, err := s.buildMail(&o)
		if err != nil {
			return "", err
		}
		defer item.Release()
		if !sameRecipients(recipientsOf(item), expect) {
			_, _ = item.Call("Close", olDiscard)
			return "", errOtherRecipients
		}
		if _, err := item.Call("Send"); err != nil {
			return "", outlookFailure(err)
		}
		return "", nil
	case artTerminNeu:
		app, err := s.app()
		if err != nil {
			return "", err
		}
		it, err := call(app, "CreateItem", olAppointmentItem)
		app.Release()
		if err != nil {
			return "", outlookFailure(err)
		}
		defer it.Release()
		if err := setEvent(it, o); err != nil {
			return "", err
		}
		if len(expect) == 0 {
			if _, err := it.Call("Save"); err != nil {
				return "", outlookFailure(err)
			}
			return str(it, "EntryID"), nil
		}
		if err := setProp(it, "MeetingStatus", olMeeting); err != nil {
			return "", outlookFailure(err)
		}
		if err := addRecipients(it, o.Teilnehmer, olRequired); err != nil {
			return "", err
		}
		if err := addRecipients(it, o.Raeume, olResource); err != nil {
			return "", err
		}
		if !sameRecipients(recipientsOf(it), expect) {
			_, _ = it.Call("Close", olDiscard)
			return "", errOtherRecipients
		}
		if _, err := it.Call("Send"); err != nil {
			return "", outlookFailure(err)
		}
		return str(it, "EntryID"), nil
	case artTerminAendern:
		it, err := s.ownAppointment(&o)
		if err != nil {
			return "", err
		}
		defer it.Release()
		if err := setEvent(it, o); err != nil {
			return "", err
		}
		if len(expect) > 0 {
			if num(it, "MeetingStatus") != olMeeting {
				if err := setProp(it, "MeetingStatus", olMeeting); err != nil {
					return "", outlookFailure(err)
				}
			}
			if err := addRecipients(it, o.Teilnehmer, olRequired); err != nil {
				return "", err
			}
			if err := addRecipients(it, o.Raeume, olResource); err != nil {
				return "", err
			}
			if !sameRecipients(recipientsOf(it), expect) {
				return "", errOtherRecipients
			}
			if _, err := it.Call("Send"); err != nil { // the update to the attendees, and saved
				return "", outlookFailure(err)
			}
			return str(it, "EntryID"), nil
		}
		if _, err := it.Call("Save"); err != nil {
			return "", outlookFailure(err)
		}
		return str(it, "EntryID"), nil
	case artTerminAntwort:
		appt, err := s.invitation(&o)
		if err != nil {
			return "", err
		}
		defer appt.Release()
		if o.Nachricht && !sameRecipients([]string{organizerOf(appt)}, expect) {
			return "", errOtherRecipients
		}
		code := map[string]int{"zusage": olMeetingAccepted, "absage": olMeetingDeclined, "vorbehalt": olMeetingTentative}[o.Antwort]
		// fNoUI true: no dialog; the answer is a meeting item of its own, sent only by Send.
		m, err := call(appt, "Respond", code, true, false)
		if err != nil {
			return "", outlookFailure(err)
		}
		defer m.Release()
		if o.Nachricht {
			if o.Text != "" {
				if err := setProp(m, "Body", crlf(o.Text)); err != nil {
					return "", outlookFailure(err)
				}
			}
			if _, err := m.Call("Send"); err != nil {
				return "", outlookFailure(err)
			}
		} else {
			_, _ = m.Call("Close", olDiscard)
		}
		if code != olMeetingDeclined {
			_, _ = appt.Call("Save")
		}
		return "", nil
	}
	return "", fail("eingabe", "Unbekannte Art »%s«.", o.Art)
}

// roomListName: an address list of rooms – Exchange's »All Rooms« in the languages of Outlook,
// or the name the bank set (mail-kalender.json raumliste, MAIL_RAUMLISTE).
var roomListName = regexp.MustCompile(`(?i)\b(all rooms|alle räume|räume|raeume|rooms|besprechungsräume|meeting rooms|ressourcen|resources)\b`)

// Rooms: the entries of the room lists, filtered by text (in name or address); at most 500.
func (s *outlook) Rooms(text string) ([]Room, error) {
	lists, err := get(s.ns, "AddressLists")
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer lists.Release()
	out := []Room{}
	seen := map[string]bool{}
	wanted := strings.TrimSpace(s.roomList)
	for i, n := 1, num(lists, "Count"); i <= n && len(out) < 500; i++ {
		l, err := call(lists, "Item", i)
		if err != nil {
			continue
		}
		name := str(l, "Name")
		if (wanted != "" && !strings.EqualFold(name, wanted)) || (wanted == "" && !roomListName.MatchString(name)) {
			l.Release()
			continue
		}
		entries, err := get(l, "AddressEntries")
		if err == nil {
			for j, m := 1, num(entries, "Count"); j <= m && len(out) < 500; j++ {
				e, err := call(entries, "Item", j)
				if err != nil {
					continue
				}
				r := Room{Name: str(e, "Name"), Adresse: entryAddress(e)}
				e.Release()
				if r.Adresse == "" || seen[r.Adresse] || !contains(r.Name+"\n"+r.Adresse, text) {
					continue
				}
				seen[r.Adresse] = true
				out = append(out, r)
			}
			entries.Release()
		}
		l.Release()
	}
	if len(out) == 0 && text == "" {
		return nil, fail("nicht-gefunden", "Im Adressbuch steht keine Raumliste (in Exchange »Alle Räume«). Die IT kann sie anlegen.")
	}
	return out, nil
}
