package main

// Outlook (classic) on Windows through its object model (COM): the Outlook the user already
// runs, with its profile, its Exchange Online sign-in and its offline copy (cached mode). No
// app registration, no password, nothing for the bank's IT to approve – but Outlook's
// "Object Model Guard" may ask the user "Ein Programm versucht, auf E-Mail-Adressinformationen
// zuzugreifen …" when it reads addresses or text, unless the antivirus is reported as current
// or a policy allows it (docs/plan-mail-kalender.md, "Outlook-Sicherheitsabfrage").
//
// The logic here only knows the small interface `dispatch`; outlook_windows.go puts go-ole
// behind it, the tests a fake. So this file builds and is tested on every system.

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// dispatch: an Outlook object. Get reads a property, Call calls a method. A returned object is a
// dispatch again; scalars come as string, int32/int64, bool, float64 or time.Time.
type dispatch interface {
	Get(name string, args ...any) (any, error)
	Call(name string, args ...any) (any, error)
	Release()
}

// Outlook's numbers (OlDefaultFolders, OlObjectClass).
const (
	olFolderDeleted  = 3
	olFolderSent     = 5
	olFolderInbox    = 6
	olFolderCalendar = 9
	olFolderDrafts   = 16
	olMail           = 43
	olMeetingRequest = 53
)

type outlook struct {
	ns dispatch // the MAPI namespace
}

func (s *outlook) Name() string { return "outlook" }

func get(d dispatch, name string, args ...any) (dispatch, error) {
	v, err := d.Get(name, args...)
	if err != nil {
		return nil, err
	}
	o, ok := v.(dispatch)
	if !ok {
		return nil, fmt.Errorf("%s: kein Objekt", name)
	}
	return o, nil
}

func call(d dispatch, name string, args ...any) (dispatch, error) {
	v, err := d.Call(name, args...)
	if err != nil {
		return nil, err
	}
	o, ok := v.(dispatch)
	if !ok {
		return nil, fmt.Errorf("%s: kein Objekt", name)
	}
	return o, nil
}

func str(d dispatch, name string) string {
	v, err := d.Get(name)
	if err != nil || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func num(d dispatch, name string) int {
	v, err := d.Get(name)
	if err != nil {
		return 0
	}
	switch n := v.(type) {
	case int32:
		return int(n)
	case int64:
		return int(n)
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

func flag(d dispatch, name string) bool {
	v, err := d.Get(name)
	b, _ := v.(bool)
	return err == nil && b
}

func when(d dispatch, name string) time.Time {
	v, err := d.Get(name)
	t, _ := v.(time.Time)
	if err != nil || t.Year() >= 4500 { // Outlook's "none" is 4501-01-01
		return time.Time{}
	}
	return t
}

// comCode: what Windows answered, as the adapter wrote it into the error ("0x80040154 …").
func outlookFailure(err error) error {
	if err == nil {
		return nil
	}
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "80040154"), strings.Contains(text, "800401f3"), strings.Contains(text, "invalid class string"):
		return failWith(err, "nicht-installiert", "Outlook (klassisch) ist auf diesem Gerät nicht installiert. Das neue Outlook lässt sich nicht so ansprechen.")
	case strings.Contains(text, "80080005"):
		return failWith(err, "nicht-erreichbar", "Outlook läuft mit anderen Rechten als Brain Agent (z. B. »Als Administrator«). Outlook normal starten und es noch einmal versuchen.")
	case strings.Contains(text, "80010001"), strings.Contains(text, "8001010a"):
		return failWith(err, "nicht-erreichbar", "Outlook ist gerade beschäftigt (vielleicht ist ein Fenster oder eine Frage offen). Bitte in Outlook nachsehen und es noch einmal versuchen.")
	case strings.Contains(text, "80004004"), strings.Contains(text, "80070005"), strings.Contains(text, "access"), strings.Contains(text, "zugriff"):
		return failWith(err, "keine-berechtigung", "Outlook hat den Zugriff abgelehnt. Erscheint die Frage »Ein Programm versucht, auf … zuzugreifen«, bitte »Zulassen« wählen – sonst die IT fragen.")
	case strings.Contains(text, "8004010f"), strings.Contains(text, "not found"), strings.Contains(text, "nicht gefunden"):
		return failWith(err, "nicht-gefunden", "Nicht gefunden – die Mail ist nicht (mehr) da oder die Kennung stammt nicht von diesem Gerät.")
	}
	return failWith(err, "fehler", "Outlook meldet einen Fehler.")
}

func (s *outlook) Check() (Status, error) {
	st := Status{Quelle: "outlook"}
	accounts, err := get(s.ns, "Accounts")
	if err != nil {
		return st, outlookFailure(err)
	}
	st.Konten = num(accounts, "Count")
	accounts.Release()
	stores, err := get(s.ns, "Stores")
	if err == nil {
		st.Ordner = num(stores, "Count") // here: mailboxes and archives (stores)
		stores.Release()
	}
	if flag(s.ns, "Offline") {
		st.Hinweis = "Outlook arbeitet offline: es gilt der Stand der letzten Verbindung."
	}
	st.Bereit = st.Konten > 0
	if !st.Bereit {
		st.Hinweis = "In Outlook ist kein Konto eingerichtet."
	}
	return st, nil
}

// folder: the inbox, a default folder by its German or English name, or a folder of that name
// in the user's mailbox (searched three levels deep).
func (s *outlook) folder(name string) (dispatch, error) {
	defaults := map[string]int{"": olFolderInbox, "posteingang": olFolderInbox, "inbox": olFolderInbox,
		"gesendet": olFolderSent, "gesendete elemente": olFolderSent, "sent": olFolderSent, "sent items": olFolderSent,
		"entwürfe": olFolderDrafts, "drafts": olFolderDrafts, "gelöscht": olFolderDeleted, "gelöschte elemente": olFolderDeleted, "deleted items": olFolderDeleted}
	if n, ok := defaults[strings.ToLower(strings.TrimSpace(name))]; ok {
		f, err := call(s.ns, "GetDefaultFolder", n)
		return f, outlookFailure(err)
	}
	inbox, err := call(s.ns, "GetDefaultFolder", olFolderInbox)
	if err != nil {
		return nil, outlookFailure(err)
	}
	root, err := get(inbox, "Parent")
	inbox.Release()
	if err != nil {
		return nil, outlookFailure(err)
	}
	if f := findFolder(root, name, 3); f != nil {
		return f, nil
	}
	return nil, fail("nicht-gefunden", "Einen Ordner »%s« gibt es in Outlook nicht. Die Ordner zeigt »mail ordner«.", name)
}

func findFolder(parent dispatch, name string, depth int) dispatch {
	if depth == 0 {
		return nil
	}
	folders, err := get(parent, "Folders")
	if err != nil {
		return nil
	}
	defer folders.Release()
	n := num(folders, "Count")
	var later []dispatch
	for i := 1; i <= n; i++ {
		f, err := call(folders, "Item", i)
		if err != nil {
			continue
		}
		if strings.EqualFold(str(f, "Name"), name) {
			for _, l := range later {
				l.Release()
			}
			return f
		}
		later = append(later, f)
	}
	for _, f := range later {
		if hit := findFolder(f, name, depth-1); hit != nil {
			for _, l := range later {
				if l != hit {
					l.Release()
				}
			}
			return hit
		}
	}
	for _, l := range later {
		l.Release()
	}
	return nil
}

func (s *outlook) Folders() ([]Folder, error) {
	inbox, err := call(s.ns, "GetDefaultFolder", olFolderInbox)
	if err != nil {
		return nil, outlookFailure(err)
	}
	root, err := get(inbox, "Parent")
	inbox.Release()
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer root.Release()
	list := []Folder{}
	var walk func(d dispatch, prefix string, depth int)
	walk = func(d dispatch, prefix string, depth int) {
		folders, err := get(d, "Folders")
		if err != nil {
			return
		}
		defer folders.Release()
		for i := 1; i <= num(folders, "Count") && len(list) < 200; i++ {
			f, err := call(folders, "Item", i)
			if err != nil {
				continue
			}
			name := prefix + str(f, "Name")
			if items, err := get(f, "Items"); err == nil {
				list = append(list, Folder{Name: name, Anzahl: num(items, "Count")})
				items.Release()
			}
			if depth > 1 {
				walk(f, name+"/", depth-1)
			}
			f.Release()
		}
	}
	walk(root, "", 2)
	return list, nil
}

// daslQuote: a value inside '…' of a DASL filter.
func daslQuote(s string) string {
	s = strings.ReplaceAll(s, "'", "''")
	s = strings.ReplaceAll(s, "%", "")
	return s
}

// mailFilter: the DASL filter for Items.Restrict. Dates in DASL are UTC.
func mailFilter(q MailQuery) string {
	const (
		received = `"urn:schemas:httpmail:datereceived"`
		subject  = `"urn:schemas:httpmail:subject"`
		fromName = `"urn:schemas:httpmail:fromname"`
		fromMail = `"urn:schemas:httpmail:fromemail"`
		read     = `"urn:schemas:httpmail:read"`
	)
	var parts []string
	if !q.Seit.IsZero() {
		parts = append(parts, fmt.Sprintf("%s >= '%s'", received, q.Seit.UTC().Format("2006-01-02 15:04")))
	}
	if !q.Bis.IsZero() {
		parts = append(parts, fmt.Sprintf("%s < '%s'", received, q.Bis.UTC().Format("2006-01-02 15:04")))
	}
	if q.Betreff != "" {
		parts = append(parts, fmt.Sprintf("%s LIKE '%%%s%%'", subject, daslQuote(q.Betreff)))
	}
	if q.Von != "" {
		v := daslQuote(q.Von)
		parts = append(parts, fmt.Sprintf("(%s LIKE '%%%s%%' OR %s LIKE '%%%s%%')", fromName, v, fromMail, v))
	}
	if q.Text != "" {
		v := daslQuote(q.Text)
		parts = append(parts, fmt.Sprintf("(%s LIKE '%%%s%%' OR %s LIKE '%%%s%%' OR %s LIKE '%%%s%%')", subject, v, fromName, v, fromMail, v))
	}
	if q.Ungelesen {
		parts = append(parts, read+" = 0")
	}
	if len(parts) == 0 {
		return ""
	}
	return "@SQL=" + strings.Join(parts, " AND ")
}

// senderOf: name and SMTP address. An Exchange sender has an X.500 address ("/O=EXCHANGELABS/…");
// the SMTP address then comes from the address book (a guarded call, like the address itself).
func senderOf(item dispatch) string {
	name := str(item, "SenderName")
	addr := str(item, "SenderEmailAddress")
	if strings.EqualFold(str(item, "SenderEmailType"), "EX") || strings.HasPrefix(addr, "/") {
		addr = ""
		if s, err := get(item, "Sender"); err == nil {
			if u, err := call(s, "GetExchangeUser"); err == nil {
				addr = str(u, "PrimarySmtpAddress")
				u.Release()
			}
			s.Release()
		}
	}
	return sender(name, addr)
}

func (s *outlook) SearchMail(q MailQuery) ([]MailItem, error) {
	folder, err := s.folder(q.Ordner)
	if err != nil {
		return nil, err
	}
	defer folder.Release()
	folderName := str(folder, "Name")
	items, err := get(folder, "Items")
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer items.Release()
	if f := mailFilter(q); f != "" {
		restricted, err := call(items, "Restrict", f)
		if err != nil {
			return nil, outlookFailure(err)
		}
		items.Release()
		items = restricted
	}
	if _, err := items.Call("Sort", "[ReceivedTime]", true); err != nil {
		return nil, outlookFailure(err)
	}
	list := []MailItem{}
	item, err := call(items, "GetFirst")
	for err == nil && item != nil && len(list) < q.Max {
		class := num(item, "Class")
		if class == olMail || class == olMeetingRequest {
			t := when(item, "ReceivedTime")
			m := MailItem{ID: str(item, "EntryID"), Datum: isoTime(t), Von: senderOf(item), Betreff: str(item, "Subject"),
				Ordner: folderName, Ungelesen: flag(item, "UnRead")}
			if a, err := get(item, "Attachments"); err == nil {
				m.Anhaenge = num(a, "Count")
				a.Release()
			}
			if q.Vorschau {
				m.Vorschau = oneLine(cleanText(str(item, "Body")), 200)
			}
			if q.matches(m, t) || t.IsZero() {
				list = append(list, m)
			}
		}
		item.Release()
		item, err = call(items, "GetNext")
	}
	return list, nil
}

func (s *outlook) item(id string) (dispatch, error) {
	if len(id) < 40 || strings.HasPrefix(id, "a1.") || strings.HasPrefix(id, "g1.") {
		return nil, fail("eingabe", "Die Kennung »%s« stammt nicht aus »mail suchen« in Outlook.", short(id))
	}
	it, err := call(s.ns, "GetItemFromID", id)
	return it, outlookFailure(err)
}

func (s *outlook) ReadMail(id string, maxChars int) (MailMessage, error) {
	it, err := s.item(id)
	if err != nil {
		return MailMessage{}, err
	}
	defer it.Release()
	m := MailMessage{ID: id, Datum: isoTime(when(it, "ReceivedTime")), Von: senderOf(it), Betreff: str(it, "Subject")}
	m.An = splitList(str(it, "To"), ";")
	m.Cc = splitList(str(it, "CC"), ";")
	body := cleanText(str(it, "Body"))
	m.Zeichen = len([]rune(body))
	m.Text, m.Gekuerzt = cut(body, maxChars)
	if a, err := get(it, "Attachments"); err == nil {
		for i := 1; i <= num(a, "Count"); i++ {
			if at, err := call(a, "Item", i); err == nil {
				m.Anhaenge = append(m.Anhaenge, Attachment{Nr: i, Name: str(at, "FileName"), Groesse: int64(num(at, "Size"))})
				at.Release()
			}
		}
		a.Release()
	}
	return m, nil
}

func (s *outlook) SaveAttachment(id string, nr int, dir string) (string, error) {
	it, err := s.item(id)
	if err != nil {
		return "", err
	}
	defer it.Release()
	a, err := get(it, "Attachments")
	if err != nil {
		return "", outlookFailure(err)
	}
	defer a.Release()
	if n := num(a, "Count"); nr > n {
		return "", fail("nicht-gefunden", "Diese Mail hat %d Anhänge, keinen Nr. %d.", n, nr)
	}
	at, err := call(a, "Item", nr)
	if err != nil {
		return "", outlookFailure(err)
	}
	defer at.Release()
	target := uniquePath(dir, str(at, "FileName"))
	if _, err := at.Call("SaveAsFile", target); err != nil {
		return "", outlookFailure(err)
	}
	return target, nil
}

// The calendar filter. A Jet filter ([Start]/[End]) is what Microsoft documents together with
// IncludeRecurrences, but Outlook reads its dates in the user's regional format: a German Outlook
// did not take "2031-03-13 00:00" (win-test, Beta 113: the three appointments of March 2031 were not
// found). So the Jet dates come in the format Windows gives for the user (userDateLayout), and when
// that filter fails or finds nothing in the span, a DASL filter follows – UTC, the same in every
// language, as the mail search uses. brain-mail checks every hit against the span itself as well.

// userDateLayout: the user's short date and time as a Go layout (outlook_windows.go), "" elsewhere.
var userDateLayout = func() string { return "" }

// jetDate: a date for [Start]/[End] in Items.Restrict (local time, the user's format).
func jetDate(t time.Time) string {
	layout := userDateLayout()
	if layout == "" {
		layout = "2006-01-02 15:04"
	}
	return t.Local().Format(layout)
}

func eventFilter(from, to time.Time) string {
	return fmt.Sprintf("[Start] < '%s' AND [End] > '%s'", jetDate(to), jetDate(from))
}

// eventFilterDASL: the same span in DASL (UTC).
func eventFilterDASL(from, to time.Time) string {
	return fmt.Sprintf(`@SQL="urn:schemas:calendar:dtstart" < '%s' AND "urn:schemas:calendar:dtend" > '%s'`,
		to.UTC().Format("2006-01-02 15:04"), from.UTC().Format("2006-01-02 15:04"))
}

// winDateLayout: a Windows date or time pattern (GetLocaleInfoEx: "dd.MM.yyyy", "M/d/yyyy",
// "HH:mm", "h:mm tt") as a Go layout; "" for what has no numeric form (month or day names, eras).
func winDateLayout(p string) string {
	var b strings.Builder
	pick := func(n int, one, two string) string {
		if n == 1 {
			return one
		}
		return two
	}
	for i := 0; i < len(p); {
		c := p[i]
		n := 1
		for i+n < len(p) && p[i+n] == c {
			n++
		}
		switch c {
		case 'y':
			b.WriteString("2006") // always four digits: »yy« would leave 2031 against 1931 to the reader
		case 'M', 'd':
			if n > 2 {
				return ""
			}
			if c == 'M' {
				b.WriteString(pick(n, "1", "01"))
			} else {
				b.WriteString(pick(n, "2", "02"))
			}
		case 'H':
			b.WriteString("15")
		case 'h':
			b.WriteString(pick(n, "3", "03"))
		case 'm':
			b.WriteString(pick(n, "4", "04"))
		case 's':
			b.WriteString(pick(n, "5", "05"))
		case 't':
			b.WriteString("PM")
		case 'g':
			return ""
		case '\'':
			end := strings.IndexByte(p[i+1:], '\'')
			if end < 0 {
				return ""
			}
			lit := p[i+1 : i+1+end]
			if strings.ContainsAny(lit, "0123456789") {
				return ""
			}
			b.WriteString(lit)
			n = end + 2
		default:
			if c >= '0' && c <= '9' {
				return "" // a digit would read as part of the layout
			}
			b.WriteString(p[i : i+n])
		}
		i += n
	}
	return b.String()
}

// OlBusyStatus: 0 free, 1 tentative, 2 busy, 3 out of office, 4 working elsewhere.
func busyStatus(n int) string {
	switch n {
	case 0:
		return "frei"
	case 1:
		return "mit Vorbehalt"
	case 3:
		return "abwesend"
	case 4:
		return "woanders tätig"
	}
	return "beschäftigt"
}

func (s *outlook) Events(from, to time.Time, max int) ([]Event, error) {
	cal, err := call(s.ns, "GetDefaultFolder", olFolderCalendar)
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer cal.Release()
	calName := str(cal, "Name")
	list, err := s.eventsBy(cal, calName, eventFilter(from, to), from, to, max)
	if err == nil && len(list) > 0 {
		return list, nil
	}
	// a Jet date Outlook could not read, or read otherwise than meant: the same span in DASL
	again, err2 := s.eventsBy(cal, calName, eventFilterDASL(from, to), from, to, max)
	if err2 == nil {
		return again, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, err2
}

// eventsBy: the events of one Restrict filter that overlap [from, to), at most max.
func (s *outlook) eventsBy(cal dispatch, calName, filter string, from, to time.Time, max int) ([]Event, error) {
	// A fresh Items each time. Order matters: Sort by Start, then IncludeRecurrences, then
	// Restrict – otherwise a recurring series counts once (or without end).
	items, err := get(cal, "Items")
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer items.Release()
	if _, err := items.Call("Sort", "[Start]"); err != nil {
		return nil, outlookFailure(err)
	}
	if err := setProp(items, "IncludeRecurrences", true); err != nil {
		return nil, outlookFailure(err)
	}
	restricted, err := call(items, "Restrict", filter)
	if err != nil {
		return nil, outlookFailure(err)
	}
	defer restricted.Release()
	list := []Event{}
	item, err := call(restricted, "GetFirst")
	for err == nil && item != nil && len(list) < max {
		start, end := when(item, "Start"), when(item, "End")
		if !start.Before(to) {
			item.Release()
			break
		}
		// the span checked here too: a filter Outlook read otherwise must not bring other days
		if end.After(from) || (end.IsZero() && !start.Before(from)) {
			e := Event{ID: str(item, "EntryID"), Beginn: isoTime(start), Ende: isoTime(end), Ganztags: flag(item, "AllDayEvent"),
				Betreff: str(item, "Subject"), Ort: str(item, "Location"), Organisator: str(item, "Organizer"),
				Status: busyStatus(num(item, "BusyStatus")), Kalender: calName, Serie: flag(item, "IsRecurring")}
			if r, err := get(item, "Recipients"); err == nil {
				e.Teilnehmer = num(r, "Count")
				r.Release()
			}
			list = append(list, e)
		}
		item.Release()
		item, err = call(restricted, "GetNext")
	}
	return list, nil
}

// setter: the adapter can set a property; the fake records it.
type setter interface {
	Set(name string, value any) error
}

func setProp(d dispatch, name string, value any) error {
	s, ok := d.(setter)
	if !ok {
		return fmt.Errorf("%s lässt sich nicht setzen", name)
	}
	return s.Set(name, value)
}

// FreeBusy: own calendar from the events, others from Exchange through Recipient.FreeBusy
// (30-minute steps from midnight of the first day, one character each).
func (s *outlook) FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error) {
	events, err := s.Events(from, to, 1000)
	if err != nil {
		return nil, err
	}
	out := map[string][]Busy{"ich": busyOf(events)}
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local)
	for _, p := range people {
		r, err := call(s.ns, "CreateRecipient", p)
		if err != nil {
			continue
		}
		if ok, _ := r.Call("Resolve"); ok != true {
			r.Release()
			continue
		}
		v, err := r.Call("FreeBusy", day, 30, true)
		r.Release()
		if err != nil {
			continue // no free/busy for this person (outside the organisation, not shared)
		}
		if text, ok := v.(string); ok {
			out[p] = parseFreeBusy(text, day, 30*time.Minute)
		}
	}
	return out, nil
}

// parseFreeBusy: Outlook's string, one digit per step; everything but 0 (free) and 4 (working
// elsewhere) blocks.
func parseFreeBusy(s string, start time.Time, step time.Duration) []Busy {
	var out []Busy
	for i, c := range s {
		if c == '0' || c == '4' {
			continue
		}
		b := start.Add(time.Duration(i) * step)
		if n := len(out); n > 0 && out[n-1].Ende.Equal(b) {
			out[n-1].Ende = b.Add(step)
			continue
		}
		out = append(out, Busy{b, b.Add(step)})
	}
	return out
}

// oleDate: an OLE automation date (days since 30.12.1899, the fraction is the time of day) as
// local wall-clock time – Outlook gives local times. Decoded here and not by go-ole: go-ole makes
// it a UTC time with the local clock, and its windows/arm64 conversion passes the double in the
// wrong registers.
func oleDate(f float64) time.Time {
	whole := math.Trunc(f)
	secs := int(math.Round(math.Abs(f-whole) * 86400))
	d := time.Date(1899, 12, 30, 0, 0, 0, 0, time.Local).AddDate(0, 0, int(whole))
	return time.Date(d.Year(), d.Month(), d.Day(), secs/3600, secs%3600/60, secs%60, 0, time.Local)
}
