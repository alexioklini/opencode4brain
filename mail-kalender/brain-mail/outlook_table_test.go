package main

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"
)

// The table path (Folder.GetTable) against the old way over Items: the same hits, the same JSON.

// tableCell: what Outlook's table gives for a column of a fake mail.
func tableCell(m *fakeObj, col string) any {
	switch col {
	case propSenderType:
		return m.props["SenderEmailType"]
	case propSenderAddr:
		return m.props["SenderEmailAddress"]
	case propHasAttach:
		a := m.props["Attachments"].(*fakeObj)
		return a.props["Count"].(int32) > 0
	case propSenderSMTP:
		return m.props["SMTP"] // nil when the mail does not carry it
	case "MessageClass":
		if c, ok := m.props["MessageClass"]; ok {
			return c
		}
		return "IPM.Note"
	}
	return m.props[col]
}

// fakeTable: Folder.GetTable over the given mails – filter recorded, columns as added, Sort and
// GetArray in steps, EndOfTable.
func fakeTable(mails []dispatch, log *[]string) func(args ...any) (any, error) {
	return func(args ...any) (any, error) {
		if len(args) > 0 {
			*log = append(*log, "GetTable "+args[0].(string))
		} else {
			*log = append(*log, "GetTable")
		}
		var cols []string
		columns := obj(nil)
		columns.methods["RemoveAll"] = func(...any) (any, error) { cols = nil; return nil, nil }
		columns.methods["Add"] = func(a ...any) (any, error) { cols = append(cols, a[0].(string)); return nil, nil }
		rows := append([]dispatch{}, mails...)
		pos := 0
		t := obj(map[string]any{"Columns": columns})
		t.dyn["EndOfTable"] = func() any { return pos >= len(rows) }
		t.methods["Sort"] = func(a ...any) (any, error) {
			*log = append(*log, "Sort "+a[0].(string))
			sort.SliceStable(rows, func(i, j int) bool {
				ti := rows[i].(*fakeObj).props["ReceivedTime"].(time.Time)
				tj := rows[j].(*fakeObj).props["ReceivedTime"].(time.Time)
				return ti.After(tj) == a[1].(bool)
			})
			return nil, nil
		}
		t.methods["GetArray"] = func(a ...any) (any, error) {
			*log = append(*log, "GetArray")
			n := a[0].(int)
			if pos >= len(rows) {
				return nil, nil
			}
			var out [][]any
			for ; pos < len(rows) && len(out) < n; pos++ {
				var r []any
				for _, c := range cols {
					r = append(r, tableCell(rows[pos].(*fakeObj), c))
				}
				out = append(out, r)
			}
			return out, nil
		}
		return t, nil
	}
}

func exchangeMail(id, subject, name string, t time.Time, smtp string) *fakeObj {
	m := fakeMail(id, subject, name, "/O=EXCHANGELABS/OU=EXCHANGE ADMINISTRATIVE GROUP/CN=RECIPIENTS/CN="+name, t, false)
	m.props["SenderEmailType"] = "EX"
	if smtp != "" {
		m.props["SMTP"] = smtp
	}
	// the address book gives the same address the mail carries (PR_SENDER_SMTP_ADDRESS)
	gal := smtp
	if gal == "" {
		gal = "gal-" + strings.ToLower(strings.Fields(name)[0]) + "@bank.example"
	}
	user := obj(map[string]any{"PrimarySmtpAddress": gal})
	snd := obj(nil)
	snd.methods["GetExchangeUser"] = func(...any) (any, error) { return user, nil }
	m.props["Sender"] = snd
	return m
}

// tableMailbox: an inbox with these mails, with (table) or without GetTable; log records the
// calls into Outlook that matter here.
func tableMailbox(mails []dispatch, table bool) (*outlook, *[]string) {
	var log []string
	// Items in the order Sort would give (newest first): the fake collection does not sort.
	sorted := append([]dispatch{}, mails...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].(*fakeObj).props["ReceivedTime"].(time.Time).After(sorted[j].(*fakeObj).props["ReceivedTime"].(time.Time))
	})
	inbox := obj(map[string]any{"Name": "Posteingang", "UnReadItemCount": int32(1),
		"Items": collection(sorted, func(f string) []dispatch { log = append(log, "Restrict "+f); return sorted })})
	if table {
		inbox.methods["GetTable"] = fakeTable(mails, &log)
	}
	ns := obj(nil)
	ns.methods["GetDefaultFolder"] = func(args ...any) (any, error) {
		log = append(log, "GetDefaultFolder")
		return inbox, nil
	}
	ns.methods["GetItemFromID"] = func(args ...any) (any, error) {
		log = append(log, "GetItemFromID")
		for _, m := range mails {
			if m.(*fakeObj).props["EntryID"] == args[0] {
				return m, nil
			}
		}
		return nil, errors.New("0x8004010f not found")
	}
	return &outlook{ns: ns}, &log
}

func testMails() []dispatch {
	day := time.Date(2026, 12, 10, 9, 0, 0, 0, tz)
	noAtt := fakeMail(strings.Repeat("C", 48), "Kurze Frage", "Max Beispiel", "max@example.org", day.Add(-2*time.Hour), false)
	noAtt.props["Attachments"] = collection(nil, nil)
	report := fakeMail(strings.Repeat("R", 48), "Unzustellbar", "Postmaster", "postmaster@example.org", day.Add(-3*time.Hour), true)
	report.props["Class"], report.props["MessageClass"] = int32(46), "REPORT.IPM.Note.NDR"
	invite := fakeMail(strings.Repeat("M", 48), "Einladung Kreditausschuss", "Erika Muster", "erika@example.com", day.Add(-4*time.Hour), true)
	invite.props["Class"], invite.props["MessageClass"] = int32(olMeetingRequest), "IPM.Schedule.Meeting.Request"
	return []dispatch{
		fakeMail(strings.Repeat("A", 48), "Angebot Musterbau", "Erika Muster", "erika@example.com", day, true),
		exchangeMail(strings.Repeat("X", 48), "Kreditantrag Musterbau", "Hans Intern", day.Add(-time.Hour), "hans.intern@bank.example"),
		noAtt, report, invite,
		exchangeMail(strings.Repeat("Y", 48), "Re: Kreditantrag", "Grete Intern", day.Add(-5*time.Hour), ""),
		exchangeMail(strings.Repeat("Z", 48), "Re: Re: Kreditantrag", "Grete Intern", day.Add(-6*time.Hour), ""),
	}
}

func TestOutlookTableSameJSONAsItems(t *testing.T) {
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, tz)
	queries := map[string]MailQuery{
		"alle":        {Seit: since, Max: 20},
		"max 2":       {Seit: since, Max: 2},
		"vorschau":    {Seit: since, Max: 20, Vorschau: true},
		"von smtp":    {Seit: since, Max: 20, Von: "hans.intern@bank"},
		"von name":    {Seit: since, Max: 20, Von: "grete"},
		"text":        {Seit: since, Max: 20, Text: "musterbau"},
		"betreff":     {Seit: since, Max: 20, Betreff: "kreditantrag"},
		"ungelesen":   {Seit: since, Max: 20, Ungelesen: true},
		"bis":         {Seit: since, Bis: time.Date(2026, 12, 10, 7, 30, 0, 0, tz), Max: 20},
		"text+schmal": {Seit: since, Max: 1, Text: "kredit"},
	}
	for name, q := range queries {
		viaTable, tlog := tableMailbox(testMails(), true)
		viaItems, ilog := tableMailbox(testMails(), false)
		a, err1 := viaTable.SearchMail(q)
		b, err2 := viaItems.SearchMail(q)
		if err1 != nil || err2 != nil {
			t.Fatalf("%s: %v / %v", name, err1, err2)
		}
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) {
			t.Errorf("%s:\ntable %s\nitems %s", name, ja, jb)
		}
		if !strings.Contains(strings.Join(*tlog, "|"), "GetArray") || strings.Contains(strings.Join(*tlog, "|"), "Restrict") {
			t.Errorf("%s: table path not taken: %v", name, *tlog)
		}
		if !strings.Contains(strings.Join(*ilog, "|"), "Restrict") {
			t.Errorf("%s: items path: %v", name, *ilog)
		}
	}
}

// Only what the table cannot give opens a mail: attachments of mails that have any, the address
// of an Exchange sender without PR_SENDER_SMTP_ADDRESS (once per sender), the text for --vorschau.
func TestOutlookTableOpensFewMails(t *testing.T) {
	o, log := tableMailbox(testMails(), true)
	list, err := o.SearchMail(MailQuery{Seit: time.Date(2026, 12, 1, 0, 0, 0, 0, tz), Max: 20})
	if err != nil || len(list) != 6 {
		t.Fatalf("list %d err %v", len(list), err)
	}
	opened := strings.Count(strings.Join(*log, "|"), "GetItemFromID")
	// A, X, M, Y, Z have an attachment; Y's mail is opened for both address and attachment, Z's
	// address comes from the cache (same sender as Y) but its attachment needs the mail.
	if opened != 5 || o.searchWay() != "tabelle" {
		t.Fatalf("opened %d mails: %v", opened, *log)
	}
	if list[1].Von != "Hans Intern <hans.intern@bank.example>" || list[4].Von != "Grete Intern <gal-grete@bank.example>" ||
		list[5].Von != "Grete Intern <gal-grete@bank.example>" {
		t.Fatalf("senders %q %q %q", list[1].Von, list[4].Von, list[5].Von)
	}
	if list[2].Anhaenge != 0 || list[0].Anhaenge != 1 {
		t.Fatalf("attachments %+v", list)
	}
	for _, m := range list {
		if m.Betreff == "Unzustellbar" {
			t.Fatal("a report is no mail")
		}
	}
	// filter, then one Sort, rows in one step
	got := strings.Join(*log, "|")
	if !strings.HasPrefix(got, "GetDefaultFolder|GetTable @SQL=") || strings.Count(got, "GetArray") != 1 || !strings.Contains(got, "Sort [ReceivedTime]") {
		t.Fatalf("calls %v", *log)
	}
}

// Without filter: GetTable without arguments; more rows than one step: GetArray again.
func TestOutlookTableSteps(t *testing.T) {
	day := time.Date(2026, 12, 10, 9, 0, 0, 0, tz)
	var mails []dispatch
	for i := 0; i < 30; i++ {
		m := fakeMail(strings.Repeat(string(rune('a'+i%26)), 40)+strings.Repeat("0", i+1), "Nr", "N", "n@example.org", day.Add(-time.Duration(i)*time.Minute), false)
		m.props["Attachments"] = collection(nil, nil)
		if i%3 == 0 {
			m.props["MessageClass"] = "IPM.Schedule.Meeting.Resp.Pos"
			m.props["Class"] = int32(56)
		}
		mails = append(mails, m)
	}
	o, log := tableMailbox(mails, true)
	list, err := o.searchTable(mustFolder(t, o), "Posteingang", MailQuery{Max: 15})
	if err != nil || len(list) != 15 {
		t.Fatalf("list %d err %v", len(list), err)
	}
	got := strings.Join(*log, "|")
	if !strings.Contains(got, "GetTable|") || strings.Count(got, "GetArray") != 2 || strings.Contains(got, "GetItemFromID") {
		t.Fatalf("calls %v", *log)
	}
	for i := 1; i < len(list); i++ {
		if list[i].Datum > list[i-1].Datum {
			t.Fatal("newest first")
		}
	}
}

func mustFolder(t *testing.T, o *outlook) dispatch {
	f, _, err := o.folder("")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// An Outlook that refuses the table, or gives it in another form: the old way, same answer.
func TestOutlookTableFallsBack(t *testing.T) {
	q := MailQuery{Seit: time.Date(2026, 12, 1, 0, 0, 0, 0, tz), Max: 20}
	want, _ := tableMailbox(testMails(), false)
	wantList, _ := want.SearchMail(q)
	wantJSON, _ := json.Marshal(wantList)

	refused, log := tableMailbox(testMails(), true)
	inbox, _ := refused.defaultFolder(olFolderInbox)
	inbox.(*fakeObj).methods["GetTable"] = func(...any) (any, error) { return nil, errors.New("GetTable: 0x80020009 Exception") }
	list, err := refused.SearchMail(q)
	got, _ := json.Marshal(list)
	if refused.searchWay() != "items" || err != nil || string(got) != string(wantJSON) || !strings.Contains(strings.Join(*log, "|"), "Restrict") {
		t.Fatalf("refused: %s err %v log %v", got, err, *log)
	}

	swapped, log := tableMailbox(testMails(), true)
	inbox, _ = swapped.defaultFolder(olFolderInbox)
	table := fakeTable(testMails(), log)
	inbox.(*fakeObj).methods["GetTable"] = func(a ...any) (any, error) {
		t, _ := table(a...)
		get := t.(*fakeObj).methods["GetArray"]
		t.(*fakeObj).methods["GetArray"] = func(a ...any) (any, error) { // rows and columns swapped
			v, err := get(a...)
			rows, _ := v.([][]any)
			if len(rows) == 0 {
				return v, err
			}
			out := make([][]any, len(rows[0]))
			for c := range out {
				for r := range rows {
					out[c] = append(out[c], rows[r][c])
				}
			}
			return out, err
		}
		return t, nil
	}
	list, err = swapped.SearchMail(q)
	got, _ = json.Marshal(list)
	if err != nil || string(got) != string(wantJSON) {
		t.Fatalf("swapped: %s err %v", got, err)
	}
}

// --ungelesen in a folder without unread mail: one call, no search.
func TestOutlookUnreadCountShortcut(t *testing.T) {
	o, log := tableMailbox(testMails(), true)
	inbox, _ := o.defaultFolder(olFolderInbox)
	inbox.(*fakeObj).props["UnReadItemCount"] = int32(0)
	list, err := o.SearchMail(MailQuery{Seit: time.Date(2026, 12, 1, 0, 0, 0, 0, tz), Max: 20, Ungelesen: true})
	if err != nil || len(list) != 0 || list == nil {
		t.Fatalf("list %v err %v", list, err)
	}
	if strings.Contains(strings.Join(*log, "|"), "GetTable") {
		t.Fatalf("searched anyway: %v", *log)
	}
}

// Default folders once per run (selbsttest asks inbox and calendar more than once).
func TestOutlookDefaultFolderOnce(t *testing.T) {
	o, log := tableMailbox(testMails(), true)
	for i := 0; i < 3; i++ {
		if _, err := o.SearchMail(MailQuery{Max: 5}); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(strings.Join(*log, "|"), "GetDefaultFolder"); n != 1 {
		t.Fatalf("GetDefaultFolder %d times", n)
	}
}

// Free/busy of one's own calendar reads only start, end, all day and busy status.
func TestOutlookFreeBusyReadsLittle(t *testing.T) {
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)
	var gets []string
	busy := fakeEvent("E1", "Kreditausschuss", day.Add(9*time.Hour))
	free := fakeEvent("E2", "Notiz", day.Add(11*time.Hour))
	free.props["BusyStatus"] = int32(0)
	allDay := fakeEvent("E3", "Urlaub", day)
	allDay.props["AllDayEvent"], allDay.props["End"], allDay.props["BusyStatus"] = true, day.AddDate(0, 0, 1), int32(3)
	for _, e := range []*fakeObj{busy, free, allDay} {
		e.gets = &gets
	}
	o, _ := fakeCalendar([]dispatch{allDay, busy, free}, nil)
	got, err := o.FreeBusy(nil, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if b := got["ich"]; len(b) != 1 || !b[0].Beginn.Equal(day.Add(9*time.Hour)) || !b[0].Ende.Equal(day.Add(10*time.Hour)) {
		t.Fatalf("busy %+v", got["ich"])
	}
	for _, g := range gets {
		if g != "Start" && g != "End" && g != "AllDayEvent" && g != "BusyStatus" {
			t.Fatalf("read %s: %v", g, gets)
		}
	}
	// and the full list still has every field
	list, err := o.Events(day, day.AddDate(0, 0, 1), 10)
	if err != nil || len(list) != 3 || list[1].Betreff != "Kreditausschuss" || list[1].Kalender != "Kalender" || list[1].ID != "E1" {
		t.Fatalf("events %+v err %v", list, err)
	}
}
