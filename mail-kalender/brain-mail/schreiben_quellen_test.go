package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---- Outlook (fakes of its object model, invented data) ---------------------------------------

// fakeRecipients: Outlook's Recipients – Add records address and Type; Item gives them back.
func fakeRecipients(start ...*fakeObj) *fakeObj {
	list := append([]*fakeObj{}, start...)
	rs := obj(map[string]any{})
	rs.dyn["Count"] = func() any { return int32(len(list)) }
	rs.methods["Item"] = func(args ...any) (any, error) { return list[args[0].(int)-1], nil }
	rs.methods["Add"] = func(args ...any) (any, error) {
		r := obj(map[string]any{"Address": args[0], "Name": args[0], "Type": int32(1)})
		r.dyn["Type"] = func() any {
			if v, ok := r.set["Type"]; ok {
				return int32(v.(int))
			}
			return int32(1)
		}
		list = append(list, r)
		return r, nil
	}
	rs.methods["ResolveAll"] = func(...any) (any, error) { return true, nil }
	return rs
}

func fakeItem(class int, props map[string]any, calls *[]string) *fakeObj {
	it := obj(props)
	it.props["Class"] = int32(class)
	if _, ok := it.props["Recipients"]; !ok {
		it.props["Recipients"] = fakeRecipients()
	}
	it.props["Attachments"] = obj(nil)
	it.props["Attachments"].(*fakeObj).methods["Add"] = func(args ...any) (any, error) { *calls = append(*calls, "Attach "+args[0].(string)); return nil, nil }
	it.calls = calls
	for _, m := range []string{"Send", "Save", "Close"} {
		it.methods[m] = func(...any) (any, error) { return nil, nil }
	}
	it.props["EntryID"] = strings.Repeat("N", 48)
	return it
}

func writableOutlook(t *testing.T) (*outlook, *[]string, map[string]*fakeObj) {
	t.Helper()
	calls := &[]string{}
	made := map[string]*fakeObj{}
	exchange := obj(map[string]any{"Address": "/o=ExchangeLabs/ou=x/cn=erika", "Name": "Erika Muster", "Type": int32(1)})
	exchange.props["PropertyAccessor"] = obj(nil)
	exchange.props["PropertyAccessor"].(*fakeObj).methods["GetProperty"] = func(...any) (any, error) { return "Erika@Firma.example", nil }
	orig := fakeItem(olMail, map[string]any{"Subject": "Angebot ABN-MK"}, calls)
	orig.methods["ReplyAll"] = func(...any) (any, error) {
		r := fakeItem(olMail, map[string]any{"Subject": "AW: Angebot ABN-MK", "BodyFormat": int32(olFormatHTML),
			"HTMLBody":   "<html><body lang=de><p>alt</p></body></html>",
			"Recipients": fakeRecipients(exchange, obj(map[string]any{"Address": "max@partner.example", "Type": int32(2)}))}, calls)
		made["reply"] = r
		return r, nil
	}
	invite := fakeItem(olMeetingRequest, map[string]any{"Subject": "Kreditausschuss ABN-MK"}, calls)
	appt := fakeItem(26, map[string]any{"Subject": "Kreditausschuss ABN-MK", "MeetingStatus": int32(olMeetingReceived), "IsRecurring": false}, calls)
	invite.methods["GetAssociatedAppointment"] = func(...any) (any, error) { return appt, nil }
	appt.methods["GetOrganizer"] = func(...any) (any, error) {
		ae := obj(map[string]any{"Address": "/o=x"})
		ae.methods["GetExchangeUser"] = func(...any) (any, error) {
			return obj(map[string]any{"PrimarySmtpAddress": "Chefin@Firma.example"}), nil
		}
		return ae, nil
	}
	appt.methods["Respond"] = func(args ...any) (any, error) {
		*calls = append(*calls, "Respond "+strconv.Itoa(args[0].(int)))
		m := fakeItem(olMeetingRequest, map[string]any{}, calls)
		made["answer"] = m
		return m, nil
	}
	own := fakeItem(26, map[string]any{"Subject": "Zahnarzt", "MeetingStatus": int32(olNonMeeting), "IsRecurring": false}, calls)
	series := fakeItem(26, map[string]any{"Subject": "Jour fixe", "MeetingStatus": int32(olMeeting), "IsRecurring": true}, calls)
	items := map[string]*fakeObj{strings.Repeat("O", 48): orig, strings.Repeat("I", 48): invite, strings.Repeat("A", 48): appt,
		strings.Repeat("Z", 48): own, strings.Repeat("S", 48): series}
	app := obj(nil)
	app.methods["CreateItem"] = func(args ...any) (any, error) {
		it := fakeItem(map[int]int{olMailItem: olMail, olAppointmentItem: 26}[args[0].(int)], map[string]any{"Subject": "", "Body": "", "MeetingStatus": int32(olNonMeeting)}, calls)
		it.dyn["MeetingStatus"] = func() any {
			if v, ok := it.set["MeetingStatus"]; ok {
				return int32(v.(int))
			}
			return int32(olNonMeeting)
		}
		made["new"] = it
		return it, nil
	}
	ns := obj(map[string]any{"Application": app})
	ns.methods["GetItemFromID"] = func(args ...any) (any, error) {
		if it, ok := items[args[0].(string)]; ok {
			return it, nil
		}
		return nil, errors.New("0x8004010f not found")
	}
	rooms := obj(map[string]any{"Name": "Alle Räume"})
	entry := func(name, addr string) *fakeObj {
		e := obj(map[string]any{"Name": name, "Address": "/o=x/" + name})
		e.methods["GetExchangeUser"] = func(...any) (any, error) { return obj(map[string]any{"PrimarySmtpAddress": addr}), nil }
		return e
	}
	rooms.props["AddressEntries"] = collection([]dispatch{entry("Raum Donau", "raum.donau@firma.example"), entry("Raum Inn", "raum.inn@firma.example")}, nil)
	gal := obj(map[string]any{"Name": "Globale Adressliste", "AddressEntries": collection([]dispatch{entry("Erika Muster", "erika@firma.example")}, nil)})
	ns.props["AddressLists"] = collection([]dispatch{gal, rooms}, nil)
	return &outlook{ns: ns}, calls, made
}

func TestOutlookReplyAllRecipientsAndText(t *testing.T) {
	o, calls, made := writableOutlook(t)
	out := Outgoing{Art: artMailAllen, Bezug: strings.Repeat("O", 48), Text: "Danke <Erika> & Team!", Cc: []string{"chef@firma.example"}}
	who, err := o.Prepare(&out)
	if err != nil {
		t.Fatal(err)
	}
	// the Exchange sender as its SMTP address, the copy from the file too
	if strings.Join(who, ",") != "erika@firma.example,max@partner.example,chef@firma.example" || out.Betreff != "AW: Angebot ABN-MK" || out.BezugBetreff != "Angebot ABN-MK" {
		t.Fatalf("%v %+v", who, out)
	}
	if strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatal("Prepare sent")
	}
	if _, err := o.Deliver(out, who); err != nil {
		t.Fatal(err)
	}
	html := made["reply"].set["HTMLBody"].(string)
	if !strings.HasPrefix(html, "<html><body lang=de><div") || !strings.Contains(html, "Danke &lt;Erika&gt; &amp; Team!") || !strings.HasSuffix(html, "<p>alt</p></body></html>") {
		t.Fatalf("%q", html)
	}
	if !strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatal("not sent")
	}
	// other recipients than approved: nothing goes out
	*calls = nil
	if _, err := o.Deliver(out, []string{"erika@firma.example"}); err == nil || strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatalf("%v %v", err, *calls)
	}
}

func TestOutlookNewMailWithAttachment(t *testing.T) {
	o, calls, made := writableOutlook(t)
	out := Outgoing{Art: artMailNeu, An: []string{"Erika Muster <erika@firma.example>"}, Bcc: []string{"archiv@firma.example"}, Betreff: "Angebot",
		Text: "Zeile 1\nZeile 2", Anhaenge: []Datei{{Pfad: "C:/x/angebot.pdf", Name: "angebot.pdf"}}}
	who, err := o.Prepare(&out)
	if err != nil || strings.Join(who, ",") != "erika@firma.example,archiv@firma.example" {
		t.Fatalf("%v %v", who, err)
	}
	if _, err := o.Deliver(out, who); err != nil {
		t.Fatal(err)
	}
	m := made["new"]
	if m.set["Body"] != "Zeile 1\r\nZeile 2" || m.set["Subject"] != "Angebot" || !strings.Contains(strings.Join(*calls, ","), "Attach C:/x/angebot.pdf") {
		t.Fatalf("%+v %v", m.set, *calls)
	}
}

func TestOutlookMeetingWithRoom(t *testing.T) {
	o, calls, made := writableOutlook(t)
	start := time.Date(2031, 3, 11, 10, 0, 0, 0, time.Local)
	out := Outgoing{Art: artTerminNeu, Betreff: "Kreditausschuss", Beginn: start.Format(time.RFC3339), Ende: start.Add(time.Hour).Format(time.RFC3339),
		Teilnehmer: []string{"erika@firma.example"}, Raeume: []string{"raum.donau@firma.example"}}
	who, err := o.Prepare(&out)
	if err != nil || strings.Join(who, ",") != "erika@firma.example,raum.donau@firma.example" {
		t.Fatalf("%v %v", who, err)
	}
	if _, err := o.Deliver(out, who); err != nil {
		t.Fatal(err)
	}
	it := made["new"]
	if it.set["MeetingStatus"] != olMeeting || !it.set["Start"].(time.Time).Equal(start) {
		t.Fatalf("%+v", it.set)
	}
	rs := it.props["Recipients"].(*fakeObj)
	room, _ := rs.Call("Item", 2)
	if room.(*fakeObj).set["Type"] != olResource {
		t.Fatal("the room is no resource")
	}
	if !strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatal("no invitation")
	}
	// an own appointment: saved, nothing sent
	*calls = nil
	own := Outgoing{Art: artTerminNeu, Betreff: "Zahnarzt", Beginn: out.Beginn, Ende: out.Ende}
	if who, _ := o.Prepare(&own); len(who) != 0 {
		t.Fatal(who)
	}
	if _, err := o.Deliver(own, nil); err != nil || strings.Contains(strings.Join(*calls, ","), "Send") || !strings.Contains(strings.Join(*calls, ","), "Save") {
		t.Fatalf("%v %v", err, *calls)
	}
}

func TestOutlookAnswerInvitation(t *testing.T) {
	o, calls, made := writableOutlook(t)
	// through the mail of the invitation; the organizer is the one who gets the answer
	out := Outgoing{Art: artTerminAntwort, Bezug: strings.Repeat("I", 48), Antwort: "absage", Nachricht: true, Text: "Leider verhindert."}
	who, err := o.Prepare(&out)
	if err != nil || strings.Join(who, ",") != "chefin@firma.example" || out.BezugBetreff != "Kreditausschuss ABN-MK" {
		t.Fatalf("%v %v %+v", who, err, out)
	}
	if _, err := o.Deliver(out, who); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*calls, ","), "Respond 4") || made["answer"].set["Body"] != "Leider verhindert." {
		t.Fatalf("%v %+v", *calls, made["answer"].set)
	}
	// without a message: nobody is told
	*calls = nil
	quiet := Outgoing{Art: artTerminAntwort, Bezug: strings.Repeat("A", 48), Antwort: "zusage"}
	if who, err := o.Prepare(&quiet); err != nil || len(who) != 0 {
		t.Fatalf("%v %v", who, err)
	}
	if _, err := o.Deliver(quiet, nil); err != nil || strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatalf("%v %v", err, *calls)
	}
	// not an invitation, a series to change: refused
	if _, err := o.Prepare(&Outgoing{Art: artTerminAntwort, Bezug: strings.Repeat("Z", 48), Antwort: "zusage"}); err == nil {
		t.Fatal("own appointment answered")
	}
	if _, err := o.Prepare(&Outgoing{Art: artTerminAendern, Bezug: strings.Repeat("S", 48), Felder: []string{"ort"}}); err == nil || asFailure(err).Kind != "nicht-moeglich" {
		t.Fatal("series changed")
	}
	if _, err := o.Prepare(&Outgoing{Art: artTerminAendern, Bezug: strings.Repeat("A", 48), Felder: []string{"ort"}}); err == nil {
		t.Fatal("someone else's invitation changed")
	}
}

func TestOutlookChangeOwnAppointmentSavesOnlyTheNamedFields(t *testing.T) {
	o, calls, _ := writableOutlook(t)
	out := Outgoing{Art: artTerminAendern, Bezug: strings.Repeat("Z", 48), Ort: "Praxis 2", Felder: []string{"ort"}}
	who, err := o.Prepare(&out)
	if err != nil || len(who) != 0 {
		t.Fatalf("%v %v", who, err)
	}
	if _, err := o.Deliver(out, nil); err != nil {
		t.Fatal(err)
	}
	it, _ := o.item(strings.Repeat("Z", 48))
	set := it.(*fakeObj).set
	if set["Location"] != "Praxis 2" || len(set) != 1 || strings.Contains(strings.Join(*calls, ","), "Send") {
		t.Fatalf("%+v %v", set, *calls)
	}
}

func TestOutlookRooms(t *testing.T) {
	o, _, _ := writableOutlook(t)
	list, err := o.Rooms("")
	if err != nil || len(list) != 2 || list[0].Adresse != "raum.donau@firma.example" {
		t.Fatalf("%+v %v", list, err)
	}
	if list, _ := o.Rooms("inn"); len(list) != 1 || list[0].Name != "Raum Inn" {
		t.Fatalf("%+v", list)
	}
	o.roomList = "Konferenz"
	if _, err := o.Rooms(""); err == nil || asFailure(err).Kind != "nicht-gefunden" {
		t.Fatal("a named list that is not there")
	}
}

// ---- Apple (scripts faked) ---------------------------------------------------------------------

const composeMark = "make new outgoing message"
const saveEventMark = "saveEventSpanCommitError"

func TestAppleComposeLooksThenSendsWithTheApprovedRecipients(t *testing.T) {
	var calls []scriptCall
	run := scripted(&calls, map[string]func([]string) (string, error){
		composeMark: func(a []string) (string, error) {
			if a[11] == "0" {
				return rec("Re: Angebot", strings.Join([]string{"greta@firma.example", "Max@Partner.example"}, listSep)), nil
			}
			if a[10] != strings.Join([]string{"greta@firma.example", "max@partner.example"}, listSep) {
				return "DIFF", nil
			}
			return "SENT", nil
		},
		"set withText to": answer(rec("2031-3-10-36000", "Greta <greta@firma.example>", "Angebot", "", "", "", "5", "Hallo")),
	})
	s := &apple{run: run}
	out := Outgoing{Art: artMailAllen, Bezug: appleID("", "Brain-Abnahme", 12), Text: "Danke"}
	who, err := s.Prepare(&out)
	if err != nil || strings.Join(who, ",") != "greta@firma.example,max@partner.example" || out.Betreff != "Re: Angebot" || out.BezugBetreff != "Angebot" {
		t.Fatalf("%v %v %+v", who, err, out)
	}
	last := calls[len(calls)-1].args
	if last[0] != "allen" || last[2] != "Brain-Abnahme" || last[3] != "12" {
		t.Fatalf("%q", last)
	}
	if _, err := s.Deliver(out, who); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deliver(out, []string{"greta@firma.example"}); err == nil {
		t.Fatal("DIFF must stop the send")
	}
}

func TestAppleCalendarLimits(t *testing.T) {
	var calls []scriptCall
	run := scripted(&calls, map[string]func([]string) (string, error){
		saveEventMark: func(a []string) (string, error) {
			if a[9] == "1" {
				return rec("OK", "Zahnarzt", "Privat"), nil
			}
			return rec("OK", "EV-1"), nil
		},
	})
	s := &apple{run: run}
	for name, o := range map[string]Outgoing{
		"invite": {Art: artTerminNeu, Betreff: "x", Teilnehmer: []string{"a@firma.example"}},
		"answer": {Art: artTerminAntwort, Bezug: "EV-1", Antwort: "zusage"},
		"rooms":  {Art: artTerminAendern, Bezug: "EV-1", Raeume: []string{"r@firma.example"}},
	} {
		if _, err := s.Prepare(&o); err == nil || asFailure(err).Kind != "nicht-moeglich" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(calls) != 0 {
		t.Fatal("a script ran for what EventKit cannot do")
	}
	start := time.Date(2031, 3, 11, 10, 0, 0, 0, time.Local)
	o := Outgoing{Art: artTerminNeu, Betreff: "Zahnarzt", Beginn: start.Format(time.RFC3339), Ende: start.Add(time.Hour).Format(time.RFC3339), Kalender: "Privat"}
	if who, err := s.Prepare(&o); err != nil || len(who) != 0 {
		t.Fatalf("%v %v", who, err)
	}
	if id, err := s.Deliver(o, nil); err != nil || id != "EV-1" {
		t.Fatalf("%q %v", id, err)
	}
	a := calls[0].args
	if a[0] != "" || a[2] != strconv.FormatInt(start.UnixMilli(), 10) || a[7] != "Privat" || !strings.Contains(a[8], "text") {
		t.Fatalf("%q", a)
	}
	change := Outgoing{Art: artTerminAendern, Bezug: "EV-1", Ort: "Praxis", Felder: []string{"ort"}}
	if _, err := s.Prepare(&change); err != nil || change.BezugBetreff != "Zahnarzt" || change.Kalender != "Privat" {
		t.Fatalf("%v %+v", err, change)
	}
	for answerText, kind := range map[string]string{"SERIE": "nicht-moeglich", "TEILNEHMER": "nicht-moeglich", "NOTFOUND": "nicht-gefunden", "NOCAL": "nicht-gefunden"} {
		if _, err := eventAnswer(answerText); err == nil || asFailure(err).Kind != kind {
			t.Fatalf("%s: %v", answerText, err)
		}
	}
}

// ---- the test fence ------------------------------------------------------------------------------

func TestFenceWritesOnlyTestDataAndSendsNothing(t *testing.T) {
	dir := t.TempDir()
	inner := &fakeWriter{}
	f := &fenced{src: inner, f: fence{Ordner: "Brain-Abnahme", Marke: "ABN-MK", Empfaenger: []string{"test-postfach@osmates.example.at", "testfirma.at"}}, dir: dir}
	// a subject without the marker, a real address: refused before the source is asked
	if _, err := f.Prepare(&Outgoing{Art: artMailNeu, Betreff: "Angebot", An: []string{"a@example.com"}}); err == nil {
		t.Fatal("no marker")
	}
	inner.who = []string{"kunde@bank.at"}
	if _, err := f.Prepare(&Outgoing{Art: artMailNeu, Betreff: "Angebot ABN-MK", An: []string{"kunde@bank.at"}}); err == nil || !strings.Contains(err.Error(), "kunde@bank.at") {
		t.Fatalf("a real recipient: %v", err)
	}
	inner.who = []string{"greta@example.com", "x@testfirma.at", "test-postfach@osmates.example.at"}
	o := Outgoing{Art: artMailNeu, Betreff: "Angebot ABN-MK", An: inner.who}
	who, err := f.Prepare(&o)
	if err != nil || len(who) != 3 {
		t.Fatalf("%v %v", who, err)
	}
	// not »echt«: written into a file, the source sends nothing
	if _, err := f.Deliver(o, who); err != nil || len(inner.delivered) != 0 {
		t.Fatalf("%v %+v", err, inner.delivered)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "mail-kalender", "abnahme-ausgang", "*.json"))
	if len(files) != 1 {
		t.Fatalf("%v", files)
	}
	data, _ := os.ReadFile(files[0])
	var rec map[string]any
	if json.Unmarshal(data, &rec) != nil || len(rec["empfaenger"].([]any)) != 3 {
		t.Fatalf("%s", data)
	}
	// »echt«: the source sends
	f.f.Senden = "echt"
	if _, err := f.Deliver(o, who); err != nil || len(inner.delivered) != 1 {
		t.Fatalf("%v", err)
	}
	// own appointments are real, also without »echt«
	f.f.Senden = ""
	if _, err := f.Deliver(Outgoing{Art: artTerminNeu, Betreff: "x ABN-MK"}, nil); err != nil || len(inner.delivered) != 2 {
		t.Fatal(err)
	}
	// an answer to something unmarked: as if it were not there
	inner.who = nil
	fake := &fakeWriter{}
	g := &fenced{src: &unmarked{fake}, f: f.f, dir: dir}
	if _, err := g.Prepare(&Outgoing{Art: artTerminAntwort, Bezug: "x", Antwort: "zusage"}); err == nil || asFailure(err).Kind != "nicht-gefunden" {
		t.Fatalf("%v", err)
	}
}

// unmarked: a writer whose originals carry no marker.
type unmarked struct{ *fakeWriter }

func (u *unmarked) Prepare(o *Outgoing) ([]string, error) {
	o.BezugBetreff = "Echte Besprechung"
	return nil, nil
}

func TestFenceCommandUsesTheFence(t *testing.T) {
	f := &fakeWriter{who: []string{"kunde@bank.at"}}
	withWriter(t, f, []allowEntry{{Art: "domain", Wert: "bank.at"}}, "")
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode", "mail-kalender")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "abnahme.json"), []byte(`{"ordner":"Brain-Abnahme","marke":"ABN-MK"}`), 0o600)
	res, code := runCLI(t, "mail", "neu", "--datei", draftFile(t, "An: kunde@bank.at\nBetreff: Angebot ABN-MK\n\nText"))
	if code != 3 || len(f.delivered) != 0 {
		t.Fatalf("%d %v", code, res)
	}
}
