package main

// What the sources hand back and what goes out as JSON. Field names are German, like the
// commands, so the model reads them without a key. Only what an answer needs is in here:
// no headers, no HTML, no attachment content.

import (
	"errors"
	"fmt"
	"time"
)

// MailQuery: the filters of `mail suchen`. Empty means "no filter".
type MailQuery struct {
	Text      string // in subject or sender (sources without full-text search: subject and sender only)
	Von       string // part of the sender's name or address
	Betreff   string // part of the subject
	Seit      time.Time
	Bis       time.Time
	Ordner    string // "" = inbox
	Ungelesen bool
	Markiert  bool // only flagged mails (Mac with »Mail-Daten lesen«)
	MitAnhang bool // only mails with an attachment (Mac with »Mail-Daten lesen«)
	Max       int
	Vorschau  bool // a short start of the text with each hit
	// Lokal: Ordner is a mailbox »On My Mac« (Apple Mail) – no account is looked into (test fence)
	Lokal bool
}

// MailItem: one hit of a search.
type MailItem struct {
	ID        string `json:"id"`
	Datum     string `json:"datum"` // RFC 3339, local time
	Von       string `json:"von"`
	Betreff   string `json:"betreff"`
	Ordner    string `json:"ordner,omitempty"`
	Ungelesen bool   `json:"ungelesen,omitempty"`
	Anhaenge  int    `json:"anhaenge,omitempty"`
	Vorschau  string `json:"vorschau,omitempty"`
}

// Attachment: name and size only; the content stays in the mailbox until `mail anhang`.
type Attachment struct {
	Nr      int    `json:"nr"`
	Name    string `json:"name"`
	Groesse int64  `json:"groesse,omitempty"`
}

// MailMessage: one mail as `mail lesen` gives it.
type MailMessage struct {
	ID       string       `json:"id"`
	Datum    string       `json:"datum"`
	Von      string       `json:"von"`
	An       []string     `json:"an,omitempty"`
	Cc       []string     `json:"cc,omitempty"`
	Betreff  string       `json:"betreff"`
	Text     string       `json:"text"`
	Gekuerzt bool         `json:"gekuerzt,omitempty"`
	Zeichen  int          `json:"zeichen"` // length of the whole text
	Anhaenge []Attachment `json:"anhaenge,omitempty"`
}

// Event: one appointment.
type Event struct {
	ID          string `json:"id,omitempty"`
	Beginn      string `json:"beginn"`
	Ende        string `json:"ende"`
	Ganztags    bool   `json:"ganztags,omitempty"`
	Betreff     string `json:"betreff"`
	Ort         string `json:"ort,omitempty"`
	Organisator string `json:"organisator,omitempty"`
	Teilnehmer  int    `json:"teilnehmer,omitempty"` // a count; names only with `kalender termin`
	Status      string `json:"status,omitempty"`     // frei, mit Vorbehalt, beschäftigt, abwesend
	Kalender    string `json:"kalender,omitempty"`
	Serie       bool   `json:"serie,omitempty"`
	// for the filters of `kalender termine` (main.go), not in the answer: the attendees as
	// »Name <address>« (EventKit in Brain Setup only) and the start
	personen []string
	start    time.Time
}

// Busy: a time someone is not free, as a free/busy query gives it (no subjects).
type Busy struct {
	Beginn time.Time
	Ende   time.Time
}

// Folder: a mail folder and how many mails it holds.
type Folder struct {
	Name      string `json:"name"`
	Konto     string `json:"konto,omitempty"`
	Anzahl    int    `json:"anzahl"`
	Ungelesen int    `json:"ungelesen,omitempty"` // Mac: unread mails of the folder
}

// Status: what `pruefen` reports – never content.
type Status struct {
	Quelle   string `json:"quelle"`
	Bereit   bool   `json:"bereit"`
	Konten   int    `json:"konten,omitempty"`
	Ordner   int    `json:"ordner,omitempty"`
	Kalender int    `json:"kalender,omitempty"`
	Hinweis  string `json:"hinweis,omitempty"`
	Abnahme  string `json:"abnahme,omitempty"` // the test fence is on (sperre.go)
	// Mac only: what macOS allows (apple.go calendarState: erlaubt, nicht-gefragt, abgelehnt,
	// gesperrt, nur-schreiben).
	MailZugriff     string `json:"mail_zugriff,omitempty"`
	KalenderZugriff string `json:"kalender_zugriff,omitempty"`
	// MailDaten: Mac only – may Brain Setup read Mail's own data (the fast way, apple_daten.go):
	// erlaubt, nicht-erlaubt (no Full Disk Access), fehlt, unbekannt; empty with an older Brain Setup
	MailDaten string `json:"mail_daten,omitempty"`
}

// accessSource: a source where the system asks the user for access (Apple Mail and Calendar).
type accessSource interface {
	Access(ask bool) (Access, error)
}

// Source: one way to the user's mail and calendar (Outlook on Windows, Apple Mail and
// Calendar on the Mac, Microsoft Graph). Every method only reads.
type Source interface {
	Name() string
	Check() (Status, error)
	Folders() ([]Folder, error)
	SearchMail(q MailQuery) ([]MailItem, error)
	ReadMail(id string, maxChars int) (MailMessage, error)
	SaveAttachment(id string, nr int, dir string) (string, error)
	Events(from, to time.Time, max int) ([]Event, error)
	// FreeBusy: busy times of each address (lower case) between from and to.
	FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error)
}

// oneFolderSource: a source that can check and list a single folder without going through the
// others (Apple Mail: the fenced mailbox »On My Mac«, not the mailboxes of the owner's accounts).
type oneFolderSource interface {
	CheckFolder(name string) (Status, error)
	FolderNamed(name string) ([]Folder, error)
}

// Failure: an error with a German sentence for the user and an exit code.
// Kind lets the skill tell the cases apart without parsing the sentence.
type Failure struct {
	Kind string // nicht-installiert, nicht-erreichbar, keine-berechtigung, nicht-angemeldet, nicht-gefunden, eingabe, nicht-moeglich, ausgeschaltet, fehler
	Text string
	Err  error // the cause, for --debug only (it may hold names of folders)
}

func (f *Failure) Error() string { return f.Text }
func (f *Failure) Unwrap() error { return f.Err }

func fail(kind, text string, args ...any) *Failure {
	return &Failure{Kind: kind, Text: fmt.Sprintf(text, args...)}
}

func failWith(err error, kind, text string, args ...any) *Failure {
	return &Failure{Kind: kind, Text: fmt.Sprintf(text, args...), Err: err}
}

func asFailure(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	return &Failure{Kind: "fehler", Text: "Unerwarteter Fehler beim Lesen von Mail oder Kalender.", Err: err}
}

// exit codes: 0 fine, 2 wrong input, 3 source not there or not allowed, 4 not found, 5 no
// release (freigabe.go: the skill is off in the chat), 1 other.
func (f *Failure) exitCode() int {
	switch f.Kind {
	case "eingabe":
		return 2
	case "nicht-installiert", "nicht-erreichbar", "keine-berechtigung", "nicht-angemeldet", "nicht-moeglich":
		return 3
	case "nicht-gefunden":
		return 4
	case "ausgeschaltet":
		return 5
	}
	return 1
}
