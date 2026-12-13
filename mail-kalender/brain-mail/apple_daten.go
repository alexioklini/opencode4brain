package main

// The fast way on the Mac (Brain Setup 0.25.0 or later): instead of an AppleScript that asks Mail
// one Apple event after the other – minutes on a large mailbox – brain-mail asks Brain Setup for
// a read of Mail's own data (its index »Envelope Index« and the .emlx files) and of the calendar
// through EventKit (setup/apple_daten_darwin.go, setup/maildaten, setup/kalender_darwin.go). The
// reads happen in the app: ~/Library/Mail opens only with Full Disk Access, which macOS gives to
// »Brain Setup« (Skills → Mail und Kalender → »Mail-Daten lesen«), not to brain-mail.
//
// Same commands, same answers. When the way is not there – no Full Disk Access, an older Brain
// Setup, an index of a macOS that is not understood – the scripts of apple.go run as before;
// without Full Disk Access the answer says how to switch it on (Hinweis).

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// dataAsker: one request of a kind to Brain Setup; nil when there is no such way (tests, BRAIN_MAIL_DIREKT).
type dataAsker func(kind string, body any) (string, error)

var (
	errDataNone       = errors.New("Mail-Daten: nicht verfügbar")
	errDataNoAccess   = errors.New("Mail-Daten: kein Festplattenvollzugriff")
	errDataNoCalendar = errors.New("Kalender: kein Vollzugriff")
)

const (
	hintMailData   = "Große Postfächer gehen viel schneller mit »Mail-Daten lesen«: Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff → Brain Setup einschalten."
	tooBigMailData = "Das Postfach ist für die Suche ohne »Mail-Daten lesen« zu groß: Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff → Brain Setup einschalten, danach Brain Setup neu starten."
	onlyMailData   = "Das geht auf dem Mac nur mit »Mail-Daten lesen«: Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff → Brain Setup einschalten."
)

// AllFolders: `--ordner alle` – every mailbox of every account (Mac with »Mail-Daten lesen«).
const AllFolders = "alle"

// noted: a source whose last answer comes with a hint for the user (main.go puts it into the result).
type noted interface{ Hinweis() string }

func (s *apple) Hinweis() string { return s.hint }

// scriptWay: err says the scripts take over; without Full Disk Access the answer gets the hint.
func (s *apple) scriptWay(err error) bool {
	switch {
	case errors.Is(err, errDataNoAccess):
		s.hint = hintMailData
		return true
	case errors.Is(err, errDataNone):
		return true
	}
	return false
}

type dataHit struct {
	Konto     string `json:"konto"`
	Ordner    string `json:"ordner"`
	Nr        int    `json:"nr"`
	Datum     int64  `json:"datum"`
	Von       string `json:"von"`
	Betreff   string `json:"betreff"`
	Ungelesen bool   `json:"ungelesen"`
}

func (s *apple) searchData(q MailQuery) ([]MailItem, error) {
	body := map[string]any{"ordner": q.Ordner, "lokal": q.Lokal && q.Ordner != "", "seit": q.Seit.Unix(), "von": q.Von, "betreff": q.Betreff,
		"text": q.Text, "ungelesen": q.Ungelesen, "markiert": q.Markiert, "mit_anhang": q.MitAnhang, "max": q.Max}
	if q.Seit.IsZero() {
		body["seit"] = 0
	}
	if !q.Bis.IsZero() {
		body["bis"] = q.Bis.Unix()
	}
	out, err := s.data("mail-suchen", body)
	if err != nil {
		return nil, err
	}
	var hits []dataHit
	if json.Unmarshal([]byte(out), &hits) != nil {
		return nil, errDataNone
	}
	list := []MailItem{}
	for _, h := range hits {
		item := MailItem{ID: appleID(h.Konto, h.Ordner, h.Nr), Datum: isoTime(time.Unix(h.Datum, 0)), Von: h.Von, Betreff: h.Betreff,
			Ordner: h.Ordner, Ungelesen: h.Ungelesen}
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

type dataMessage struct {
	Datum    int64    `json:"datum"`
	Von      string   `json:"von"`
	Betreff  string   `json:"betreff"`
	An       []string `json:"an"`
	Cc       []string `json:"cc"`
	Text     string   `json:"text"`
	Zeichen  int      `json:"zeichen"`
	Anhaenge []struct {
		Name    string `json:"name"`
		Groesse int64  `json:"groesse"`
	} `json:"anhaenge"`
}

func dataRef(account, mailbox string, n int) map[string]any {
	return map[string]any{"konto": account, "ordner": mailbox, "nr": n}
}

func (s *apple) readData(id, account, mailbox string, n, maxChars int) (MailMessage, error) {
	out, err := s.data("mail-lesen", map[string]any{"ref": dataRef(account, mailbox, n), "max_zeichen": maxChars})
	if err != nil {
		return MailMessage{}, err
	}
	var d dataMessage
	if json.Unmarshal([]byte(out), &d) != nil {
		return MailMessage{}, errDataNone
	}
	m := MailMessage{ID: id, Datum: isoTime(time.Unix(d.Datum, 0)), Von: d.Von, Betreff: d.Betreff, An: d.An, Cc: d.Cc, Zeichen: d.Zeichen}
	for i, a := range d.Anhaenge {
		m.Anhaenge = append(m.Anhaenge, Attachment{Nr: i + 1, Name: a.Name, Groesse: a.Groesse})
	}
	m.Text, m.Gekuerzt = cut(cleanText(d.Text), maxChars)
	if m.Zeichen > len([]rune(d.Text)) {
		m.Gekuerzt = true
	}
	return m, nil
}

func (s *apple) attachmentData(account, mailbox string, n, nr int, dir string) (string, error) {
	out, err := s.data("mail-anhang", map[string]any{"ref": dataRef(account, mailbox, n), "nr": nr})
	if err != nil {
		return "", err
	}
	var a struct {
		Name  string `json:"name"`
		Daten string `json:"daten"`
	}
	if json.Unmarshal([]byte(out), &a) != nil {
		return "", errDataNone
	}
	data, err := base64.StdEncoding.DecodeString(a.Daten)
	if err != nil {
		return "", errDataNone
	}
	target := uniquePath(dir, a.Name)
	if err := os.WriteFile(target, data, 0o600); err != nil {
		return "", failWith(err, "fehler", "Der Anhang lässt sich nicht in %s speichern.", dir)
	}
	return target, nil
}

func (s *apple) foldersData(name string, local bool) ([]Folder, error) {
	out, err := s.data("mail-ordner", map[string]any{"ordner": name, "lokal": local})
	if err != nil {
		return nil, err
	}
	list := []Folder{}
	if json.Unmarshal([]byte(out), &list) != nil {
		return nil, errDataNone
	}
	return list, nil
}

// mailDataState: »erlaubt«, »nicht-erlaubt«, »fehlt«, »unbekannt« – "" without the way (older Brain Setup).
func (s *apple) mailDataState() string {
	if s.data == nil {
		return ""
	}
	out, err := s.data("mail-daten", map[string]any{})
	if err != nil {
		return ""
	}
	var a struct {
		Zustand string `json:"zustand"`
	}
	json.Unmarshal([]byte(out), &a)
	return a.Zustand
}

// calendarData: status and number of calendars from EventKit in Brain Setup; ok false: the scripts.
func (s *apple) calendarData() (status string, count int, ok bool) {
	if s.data == nil {
		return "", 0, false
	}
	out, err := s.data("kalender-status", map[string]any{})
	if err != nil {
		return "", 0, false
	}
	var a struct {
		Status   int `json:"status"`
		Kalender int `json:"kalender"`
	}
	if json.Unmarshal([]byte(out), &a) != nil {
		return "", 0, false
	}
	return strconv.Itoa(a.Status), a.Kalender, true
}

// eventRecords: the records of jxaEvents and of EventKit in Brain Setup (the same fields; the
// twelfth, attendees as name|address split by \x1d, only from EventKit), sorted by start.
func eventRecords(out string, max int) []Event {
	list := []Event{}
	for _, r := range records(out) {
		if len(r) < 11 {
			continue
		}
		ms := func(v string) time.Time { f, _ := strconv.ParseFloat(v, 64); return time.UnixMilli(int64(f)) }
		e := Event{ID: r[0], Beginn: isoTime(ms(r[1])), Ende: isoTime(ms(r[2])), Ganztags: r[3] == "1", Betreff: r[4], Ort: r[5],
			Organisator: r[6], Kalender: r[9], Serie: r[10] == "1", start: ms(r[1])}
		e.Teilnehmer, _ = strconv.Atoi(r[7])
		e.Status = ekAvailability(r[8])
		if len(r) > 11 {
			for _, p := range splitList(r[11], "\x1d") {
				name, addr, _ := strings.Cut(p, "|")
				e.personen = append(e.personen, sender(name, addr))
			}
		}
		list = append(list, e)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].start.Before(list[j].start) })
	if max > 0 && len(list) > max {
		list = list[:max]
	}
	return list
}
