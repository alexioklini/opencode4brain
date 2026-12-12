package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeObj: an Outlook object for tests – properties, methods, and what was set.
type fakeObj struct {
	props   map[string]any
	dyn     map[string]func() any // properties that change (Table.EndOfTable)
	methods map[string]func(args ...any) (any, error)
	set     map[string]any
	calls   *[]string
	gets    *[]string
}

func obj(props map[string]any) *fakeObj {
	return &fakeObj{props: props, dyn: map[string]func() any{}, methods: map[string]func(...any) (any, error){}, set: map[string]any{}}
}

func (f *fakeObj) Get(name string, args ...any) (any, error) {
	if f.gets != nil {
		*f.gets = append(*f.gets, name)
	}
	if d, ok := f.dyn[name]; ok {
		return d(), nil
	}
	if v, ok := f.props[name]; ok {
		if e, ok := v.(error); ok {
			return nil, e
		}
		return v, nil
	}
	return nil, errors.New("unknown property " + name)
}

func (f *fakeObj) Call(name string, args ...any) (any, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, name)
	}
	if m, ok := f.methods[name]; ok {
		return m(args...)
	}
	return nil, errors.New("unknown method " + name)
}

func (f *fakeObj) Set(name string, value any) error { f.set[name] = value; return nil }
func (f *fakeObj) Release()                         {}

// collection: Items with GetFirst/GetNext, Restrict and Sort.
func collection(items []dispatch, restrict func(filter string) []dispatch) *fakeObj {
	c := obj(map[string]any{"Count": int32(len(items))})
	pos := 0
	list := items
	c.methods["Sort"] = func(args ...any) (any, error) { return nil, nil }
	c.methods["GetFirst"] = func(args ...any) (any, error) {
		pos = 0
		if len(list) == 0 {
			return nil, nil
		}
		pos = 1
		return list[0], nil
	}
	c.methods["GetNext"] = func(args ...any) (any, error) {
		if pos >= len(list) {
			return nil, nil
		}
		pos++
		return list[pos-1], nil
	}
	c.methods["Item"] = func(args ...any) (any, error) { return items[args[0].(int)-1], nil }
	c.methods["Restrict"] = func(args ...any) (any, error) {
		got := items
		if restrict != nil {
			got = restrict(args[0].(string))
		}
		return collection(got, nil), nil
	}
	return c
}

var tz = time.FixedZone("CET", 3600)

func fakeMail(id, subject, name, addr string, t time.Time, unread bool) *fakeObj {
	m := obj(map[string]any{"Class": int32(olMail), "EntryID": id, "Subject": subject, "SenderName": name,
		"SenderEmailAddress": addr, "SenderEmailType": "SMTP", "ReceivedTime": t, "UnRead": unread,
		"Body": "Hallo,\r\n\r\n\r\n\r\nein erfundener Text.  Gruß", "To": "Erika Muster; Max Beispiel", "CC": ""})
	atts := collection([]dispatch{obj(map[string]any{"FileName": "Angebot.pdf", "Size": int32(12345)})}, nil)
	m.props["Attachments"] = atts
	return m
}

func fakeOutlook(t *testing.T) (*outlook, *[]string) {
	t.Helper()
	day := time.Date(2026, 12, 10, 9, 0, 0, 0, tz)
	mails := []dispatch{
		fakeMail(strings.Repeat("A", 48), "Angebot Musterbau", "Erika Muster", "erika@example.com", day, true),
		fakeMail(strings.Repeat("B", 48), "Termin nächste Woche", "Max Beispiel", "max@example.org", day.Add(-time.Hour), false),
	}
	var filters []string
	inbox := obj(map[string]any{"Name": "Posteingang", "Items": collection(mails, func(f string) []dispatch { filters = append(filters, f); return mails })})
	root := obj(map[string]any{"Folders": collection([]dispatch{inbox}, nil)})
	inbox.props["Parent"] = root
	ev := obj(map[string]any{"EntryID": strings.Repeat("E", 48), "Start": day.Add(24 * time.Hour), "End": day.Add(25 * time.Hour),
		"AllDayEvent": false, "Subject": "Kreditausschuss", "Location": "Raum 1", "Organizer": "Erika Muster", "BusyStatus": int32(2),
		"IsRecurring": true, "Recipients": collection([]dispatch{obj(nil), obj(nil), obj(nil)}, nil)})
	calItems := collection([]dispatch{ev}, func(f string) []dispatch { filters = append(filters, f); return []dispatch{ev} })
	cal := obj(map[string]any{"Name": "Kalender", "Items": calItems})
	ns := obj(map[string]any{"Accounts": obj(map[string]any{"Count": int32(1)}), "Stores": obj(map[string]any{"Count": int32(2)}), "Offline": false})
	ns.methods["GetDefaultFolder"] = func(args ...any) (any, error) {
		switch args[0].(int) {
		case olFolderInbox:
			return inbox, nil
		case olFolderCalendar:
			return cal, nil
		}
		return nil, errors.New("0x8004010f not found")
	}
	ns.methods["GetItemFromID"] = func(args ...any) (any, error) {
		for _, m := range mails {
			if m.(*fakeObj).props["EntryID"] == args[0] {
				return m, nil
			}
		}
		return nil, errors.New("GetItemFromID: 0x8004010f The operation failed. An object could not be found.")
	}
	ns.methods["CreateRecipient"] = func(args ...any) (any, error) {
		r := obj(nil)
		r.methods["Resolve"] = func(...any) (any, error) { return args[0] != "fremd@example.net", nil }
		r.methods["FreeBusy"] = func(a ...any) (any, error) { return strings.Repeat("0", 18) + "22" + strings.Repeat("0", 28), nil }
		return r, nil
	}
	return &outlook{ns: ns}, &filters
}

func TestOutlookSearchFiltersAndFields(t *testing.T) {
	o, filters := fakeOutlook(t)
	q := MailQuery{Von: "erika", Seit: time.Date(2026, 12, 1, 0, 0, 0, 0, tz), Max: 10}
	list, err := o.SearchMail(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Betreff != "Angebot Musterbau" || list[0].Von != "Erika Muster <erika@example.com>" || !list[0].Ungelesen || list[0].Anhaenge != 1 {
		t.Fatalf("got %+v", list)
	}
	if len(*filters) != 1 || !strings.Contains((*filters)[0], `"urn:schemas:httpmail:datereceived" >= '2026-11-30 23:00'`) ||
		!strings.Contains((*filters)[0], `LIKE '%erika%'`) {
		t.Fatalf("filter %q", *filters)
	}
	if list[0].Vorschau != "" {
		t.Fatal("no preview unless asked for")
	}
}

func TestOutlookReadTruncatesAndListsAttachments(t *testing.T) {
	o, _ := fakeOutlook(t)
	m, err := o.ReadMail(strings.Repeat("A", 48), 200)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "Hallo,\n\nein erfundener Text. Gruß" || len(m.An) != 2 || len(m.Anhaenge) != 1 || m.Anhaenge[0].Name != "Angebot.pdf" || m.Anhaenge[0].Groesse != 12345 {
		t.Fatalf("got %+v", m)
	}
	if _, err := o.ReadMail(strings.Repeat("Z", 48), 200); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatalf("missing mail: %v", err)
	}
	if _, err := o.ReadMail("a1.xyz", 200); asFailure(err).Kind != "eingabe" {
		t.Fatalf("foreign id: %v", err)
	}
}

func TestOutlookEventsIncludeRecurrences(t *testing.T) {
	o, filters := fakeOutlook(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, tz)
	list, err := o.Events(from, from.AddDate(0, 0, 7), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Teilnehmer != 3 || !list[0].Serie || list[0].Status != "beschäftigt" {
		t.Fatalf("got %+v", list)
	}
	f := (*filters)[len(*filters)-1]
	if !strings.HasPrefix(f, "[Start] < '") || !strings.Contains(f, "[End] > '") {
		t.Fatalf("filter %q", f)
	}
}

func TestOutlookIncludeRecurrencesIsSetBeforeRestrict(t *testing.T) {
	o, _ := fakeOutlook(t)
	var calls []string
	cal, _ := o.ns.Call("GetDefaultFolder", olFolderCalendar)
	items := cal.(*fakeObj).props["Items"].(*fakeObj)
	items.calls = &calls
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, tz)
	if _, err := o.Events(from, from.AddDate(0, 0, 1), 5); err != nil {
		t.Fatal(err)
	}
	if items.set["IncludeRecurrences"] != true || len(calls) < 2 || calls[0] != "Sort" || calls[1] != "Restrict" {
		t.Fatalf("calls %v set %v", calls, items.set)
	}
}

func TestOutlookFreeBusyOfOthers(t *testing.T) {
	o, _ := fakeOutlook(t)
	from := time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)
	got, err := o.FreeBusy([]string{"kollege@example.com", "fremd@example.net"}, from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	b := got["kollege@example.com"]
	if len(b) != 1 || b[0].Beginn.Hour() != 9 || b[0].Ende.Hour() != 10 {
		t.Fatalf("got %+v", b)
	}
	if _, ok := got["fremd@example.net"]; ok {
		t.Fatal("an address that does not resolve has no free/busy")
	}
}

func TestOutlookFailures(t *testing.T) {
	cases := map[string]string{
		"Outlook.Application: 0x80040154 Class not registered": "nicht-installiert",
		"GetNamespace: 0x80080005 Server execution failed":     "nicht-erreichbar",
		"Body: 0x80004004 Operation aborted":                   "keine-berechtigung",
		"Items: 0x80010001 Call was rejected by callee":        "nicht-erreichbar",
	}
	for text, kind := range cases {
		if got := asFailure(outlookFailure(errors.New(text))).Kind; got != kind {
			t.Errorf("%s: %s, want %s", text, got, kind)
		}
	}
}

func TestMailFilterQuotes(t *testing.T) {
	f := mailFilter(MailQuery{Betreff: "O'Brien 100%", Ungelesen: true})
	if !strings.Contains(f, "LIKE '%O''Brien 100%'") || !strings.Contains(f, `"urn:schemas:httpmail:read" = 0`) {
		t.Fatal(f)
	}
}

func TestParseFreeBusyJoinsSteps(t *testing.T) {
	start := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)
	got := parseFreeBusy("0012004330", start, 30*time.Minute)
	if len(got) != 2 || got[0].Beginn != start.Add(time.Hour) || got[0].Ende != start.Add(2*time.Hour) ||
		got[1].Beginn != start.Add(3*time.Hour+30*time.Minute) || got[1].Ende != start.Add(4*time.Hour+30*time.Minute) {
		t.Fatalf("got %+v", got)
	}
}

func TestWinDateLayout(t *testing.T) {
	for in, want := range map[string]string{
		"dd.MM.yyyy": "02.01.2006", "d.M.yyyy": "2.1.2006", "M/d/yyyy": "1/2/2006", "yyyy-MM-dd": "2006-01-02", "dd.MM.yy": "02.01.2006",
		"HH:mm": "15:04", "H:mm": "15:04", "h:mm tt": "3:04 PM", "hh:mm:ss": "03:04:05", "dd'.'MM'.'yyyy": "02.01.2006",
		"dddd, d. MMMM yyyy": "", "MMM d, yyyy": "", "": "",
	} {
		if got := winDateLayout(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func fakeCalendar(events []dispatch, restrict func(filter string) []dispatch) (*outlook, *fakeObj) {
	items := collection(events, restrict)
	cal := obj(map[string]any{"Name": "Kalender", "Items": items})
	ns := obj(nil)
	ns.methods["GetDefaultFolder"] = func(args ...any) (any, error) { return cal, nil }
	return &outlook{ns: ns}, items
}

func fakeEvent(id, subject string, start time.Time) *fakeObj {
	return obj(map[string]any{"EntryID": id, "Start": start, "End": start.Add(time.Hour), "AllDayEvent": false, "Subject": subject,
		"Location": "", "Organizer": "", "BusyStatus": int32(2), "IsRecurring": false, "Recipients": collection(nil, nil)})
}

// A German Outlook: the Jet dates in its format; when Outlook finds nothing with them, DASL in UTC.
func TestOutlookEventsLocaleDatesThenDASL(t *testing.T) {
	old := userDateLayout
	userDateLayout = func() string { return winDateLayout("dd.MM.yyyy") + " " + winDateLayout("HH:mm") }
	t.Cleanup(func() { userDateLayout = old })
	ev := fakeEvent("E1", "[ABN-MK] Teamfrühstück", time.Date(2031, 3, 12, 8, 0, 0, 0, time.Local))
	var filters []string
	o, items := fakeCalendar([]dispatch{ev}, func(f string) []dispatch {
		filters = append(filters, f)
		if strings.HasPrefix(f, "@SQL=") {
			return []dispatch{ev}
		}
		return nil // the Jet filter as the German Outlook on win-test answered
	})
	from := time.Date(2031, 3, 11, 0, 0, 0, 0, time.Local)
	to := from.AddDate(0, 0, 2)
	list, err := o.Events(from, to, 5)
	if err != nil || len(list) != 1 || list[0].Betreff != "[ABN-MK] Teamfrühstück" {
		t.Fatalf("list %+v err %v", list, err)
	}
	if len(filters) != 2 || filters[0] != "[Start] < '13.03.2031 00:00' AND [End] > '11.03.2031 00:00'" {
		t.Fatalf("filters %q", filters)
	}
	want := `@SQL="urn:schemas:calendar:dtstart" < '` + to.UTC().Format("2006-01-02 15:04") +
		`' AND "urn:schemas:calendar:dtend" > '` + from.UTC().Format("2006-01-02 15:04") + `'`
	if filters[1] != want {
		t.Fatalf("DASL %q", filters[1])
	}
	if items.set["IncludeRecurrences"] != true {
		t.Fatal("recurrences not included")
	}
}

// What the Jet filter finds is kept; DASL is not asked then.
func TestOutlookEventsJetHitsNoDASL(t *testing.T) {
	ev := fakeEvent("E1", "Kreditausschuss", time.Date(2031, 3, 11, 9, 0, 0, 0, time.Local))
	var filters []string
	o, _ := fakeCalendar([]dispatch{ev}, func(f string) []dispatch { filters = append(filters, f); return []dispatch{ev} })
	from := time.Date(2031, 3, 11, 0, 0, 0, 0, time.Local)
	if list, err := o.Events(from, from.AddDate(0, 0, 2), 5); err != nil || len(list) != 1 || len(filters) != 1 {
		t.Fatalf("list %+v err %v filters %q", list, err, filters)
	}
}

// A filter Outlook read otherwise (another day) brings nothing of that day into the answer.
func TestOutlookEventsCheckTheSpanThemselves(t *testing.T) {
	early := fakeEvent("E0", "anderer Tag", time.Date(2030, 11, 3, 9, 0, 0, 0, time.Local))
	o, _ := fakeCalendar([]dispatch{early}, nil)
	from := time.Date(2031, 3, 11, 0, 0, 0, 0, time.Local)
	list, err := o.Events(from, from.AddDate(0, 0, 2), 5)
	if err != nil || len(list) != 0 {
		t.Fatalf("list %+v err %v", list, err)
	}
}

func TestOleDate(t *testing.T) {
	// 46000.75 = 2025-12-09 18:00; 45380.5 = 2024-03-31 12:00 (day of the time change in Europe)
	for f, want := range map[float64]string{46000.75: "2025-12-09 18:00:00", 45382.5: "2024-03-31 12:00:00", 2.25: "1900-01-01 06:00:00"} {
		if got := oleDate(f).Format("2006-01-02 15:04:05"); got != want {
			t.Errorf("%v → %s, want %s", f, got, want)
		}
	}
}
