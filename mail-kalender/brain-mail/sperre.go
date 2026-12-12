package main

// The test fence (»Abnahme-Sperre«): on the test VMs Outlook and Apple Mail are signed in to the
// owner's real accounts. The acceptance cases (abnahme/mail-kalender) put invented mails into one
// folder and invented appointments into the calendar, every subject with a marker, and write
// <config>/mail-kalender/abnahme.json:
//
//	{"ordner": "Brain-Abnahme", "marke": "ABN-MK"}
//
// While that file exists, every command sees only the invented data, whatever the model asks for:
// a search runs in that folder only, a mail or an appointment without the marker in its subject is
// dropped before anything is written, »mail lesen« of another mail answers »nicht gefunden«, and
// free times come from the marked appointments alone (no other people). What brain-mail reads of
// the real mailbox on the way stays in memory; nothing of it reaches the result file. The cases
// remove the file when they are done (and abnahme.py --aufraeumen when a case broke off).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type fence struct {
	Ordner string `json:"ordner"`
	Marke  string `json:"marke"`
}

func fencePath(c Config) string { return filepath.Join(c.Dir, "mail-kalender", "abnahme.json") }

// loadFence: the fence, nil without the file. A file that is there but not readable or without a
// marker fences everything off (an empty marker would let every subject through).
func loadFence(c Config) *fence {
	data, err := os.ReadFile(fencePath(c))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return &fence{Ordner: "-", Marke: "\x00"}
	}
	var f fence
	if json.Unmarshal(data, &f) != nil || strings.TrimSpace(f.Marke) == "" || strings.TrimSpace(f.Ordner) == "" {
		return &fence{Ordner: "-", Marke: "\x00"}
	}
	f.Ordner, f.Marke = strings.TrimSpace(f.Ordner), strings.TrimSpace(f.Marke)
	return &f
}

type fenced struct {
	src Source
	f   fence
}

func (s *fenced) Name() string { return s.src.Name() }

// Hinweis: the hint of the source (apple_daten.go), through the fence.
func (s *fenced) Hinweis() string {
	if n, ok := s.src.(noted); ok {
		return n.Hinweis()
	}
	return ""
}

func (s *fenced) marked(subject string) bool { return strings.Contains(subject, s.f.Marke) }

// markedEvent: an appointment with the marker – on the Mac also only from the calendar of the
// fence's name (mac.js: »Brain-Abnahme«, the load data: »Brain-Last«). mac-test, Beta 126: endless
// weekly series of the load calendar »Brain-Last« carry the marker as well and came into the
// acceptance's March 2031. Outlook keeps the test appointments in the default calendar.
func (s *fenced) markedEvent(e Event) bool {
	if !s.marked(e.Betreff) {
		return false
	}
	return s.src == nil || s.src.Name() != "apple" || strings.EqualFold(strings.TrimSpace(e.Kalender), s.f.Ordner)
}

// Check and Folders: a source that can (Apple Mail) looks at the fenced folder alone – the
// mailboxes of the owner's real accounts are not even counted.
func (s *fenced) Check() (Status, error) {
	var st Status
	var err error
	if one, ok := s.src.(oneFolderSource); ok {
		st, err = one.CheckFolder(s.f.Ordner)
	} else {
		st, err = s.src.Check()
	}
	st.Abnahme = "nur Testdaten: Ordner " + s.f.Ordner
	return st, err
}

func (s *fenced) Folders() ([]Folder, error) {
	if one, ok := s.src.(oneFolderSource); ok {
		return one.FolderNamed(s.f.Ordner)
	}
	list, err := s.src.Folders()
	if err != nil {
		return nil, err
	}
	out := []Folder{}
	for _, f := range list {
		if strings.EqualFold(f.Name, s.f.Ordner) {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *fenced) SearchMail(q MailQuery) ([]MailItem, error) {
	if q.Ordner != "" && !strings.EqualFold(q.Ordner, s.f.Ordner) { // also »alle«
		return nil, fail("nicht-gefunden", "Auf diesem Gerät gibt es gerade nur den Ordner »%s«.", s.f.Ordner)
	}
	q.Ordner, q.Lokal = s.f.Ordner, true
	list, err := s.src.SearchMail(q)
	if err != nil {
		return nil, err
	}
	out := []MailItem{}
	for _, m := range list {
		if s.marked(m.Betreff) {
			out = append(out, m)
		}
	}
	return out, nil
}

// allowedID: an Apple id names its mailbox – one of another mailbox is not even read, nor one of
// an account's folder of the fence's name: the fence's mailbox is »On My Mac«, in no account.
func (s *fenced) allowedID(id string) bool {
	if strings.HasPrefix(id, "a1.") {
		account, mailbox, _, err := parseAppleID(id)
		return err == nil && account == "" && strings.EqualFold(mailbox, s.f.Ordner)
	}
	return true
}

func (s *fenced) ReadMail(id string, maxChars int) (MailMessage, error) {
	gone := fail("nicht-gefunden", "Nicht gefunden – die Mail ist nicht (mehr) da.")
	if !s.allowedID(id) {
		return MailMessage{}, gone
	}
	m, err := s.src.ReadMail(id, maxChars)
	if err != nil {
		return MailMessage{}, err
	}
	if !s.marked(m.Betreff) {
		return MailMessage{}, gone
	}
	return m, nil
}

func (s *fenced) SaveAttachment(id string, nr int, dir string) (string, error) {
	if _, err := s.ReadMail(id, 200); err != nil {
		return "", err
	}
	return s.src.SaveAttachment(id, nr, dir)
}

// Events: the marked ones; the source is asked for more, so that real appointments do not take
// the places of the marked ones. First only for max: the source gives its first max in order, so
// if they are all marked – or the span has fewer – the answer is the same as from 1000, without
// reading the whole span (load data, win-test 12.12.2026: a month took 2.9 s for --max 10 and 200).
func (s *fenced) Events(from, to time.Time, max int) ([]Event, error) {
	if max < 1000 {
		list, err := s.src.Events(from, to, max)
		if err != nil {
			return nil, err
		}
		all := true
		for _, e := range list {
			all = all && s.markedEvent(e)
		}
		if all || len(list) < max {
			return s.markedOnly(list, max), nil
		}
	}
	list, err := s.src.Events(from, to, 1000)
	if err != nil {
		return nil, err
	}
	return s.markedOnly(list, max), nil
}

func (s *fenced) markedOnly(list []Event, max int) []Event {
	out := []Event{}
	for _, e := range list {
		if s.markedEvent(e) && len(out) < max {
			out = append(out, e)
		}
	}
	return out
}

func (s *fenced) FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error) {
	if len(people) > 0 {
		return nil, fail("nicht-moeglich", "Auf diesem Gerät gibt es gerade nur den eigenen Testkalender, keine Zeiten anderer.")
	}
	events, err := s.Events(from, to, 1000)
	if err != nil {
		return nil, err
	}
	return map[string][]Busy{"ich": busyOf(events)}, nil
}
