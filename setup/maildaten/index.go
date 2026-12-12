// Package maildaten reads Apple Mail's own data on the Mac – its SQLite index »Envelope Index«
// and the .emlx files of the messages – for brain-mail (mail-kalender/brain-mail/apple.go), read
// only. AppleScript asks Mail one Apple event at a time and runs past its 2 minutes on a mailbox
// with a hundred thousand mails; the index answers a search over all of them in milliseconds.
//
// It runs inside Brain Setup (apple_daten_darwin.go of package main): ~/Library/Mail is open only
// to a program the user has given »Festplattenvollzugriff« (Full Disk Access), and macOS grants it
// to the app, not to brain-mail or the opencode service that started it. The model's own tools
// never read ~/Library/Mail (src/postfach.js keeps the folder locked); only this package does,
// for a request that carries brain-mail's release.
//
// Mail does not document the index. What this package relies on, from public descriptions and
// checked against nothing on the developer's Mac (whose real mail is never opened):
//
//   - Place: ~/Library/Mail/V<n>/MailData/Envelope Index, the highest V<n> (V10 on macOS 13–26;
//     V2…V9 before). icloudcli internal/cli/mail_db.go (github.com/matysanchez/icloudcli,
//     Apache-2.0 – facts only, no code taken); kb-macfor-io.pages.dev/docs/communication/mail.
//   - Tables: messages (ROWID, sender → addresses.ROWID, subject → subjects.ROWID,
//     subject_prefix, date_received, mailbox → mailboxes.ROWID, read, flagged, deleted, flags),
//     subjects (subject), addresses (address, comment = display name), mailboxes (url, counts),
//     recipients (message, address, type 0 To / 1 Cc / 2 Bcc). icloudcli mail_db.go (joins
//     s.ROWID=m.subject, a.ROWID=m.sender, mb.ROWID=m.mailbox; runtime detection of read,
//     flagged, deleted, flags with flags&1 read, flags&16 flagged);
//     chrispatten.github.io/haven/reference/mail_app_cache_structure (recipients.type);
//     labs.wordtothewise.com/mailapp (»undocumented … no foreign keys«). The bits of flags are
//     those of an .emlx file's plist: 0 read, 1 deleted, 4 flagged (Library of Congress, format
//     description fdd000615 »Apple Mail emlx«).
//   - date_received: Unix seconds on V10 (claudskills.com apple-mail-query, icloudcli); some
//     descriptions name seconds since 2001 – detected per file (dateBase), so both are read right.
//   - Files: <ROWID>.emlx or <ROWID>.partial.emlx under <account-UUID>/<mailbox>.mbox/…/Data/
//     <digits of ROWID/1000, reversed, one folder each>/Messages/; the attachments of a partial
//     file under …/Attachments/<ROWID>/<part>/<name> (emlx.go).
//
// Every column is looked up when the file is opened (schema), so a macOS that renames or drops
// one gives ErrUnreadable – and brain-mail falls back to AppleScript – instead of wrong answers.
package maildaten

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var (
	// ErrNoAccess: macOS does not let this program into ~/Library/Mail (no Full Disk Access).
	ErrNoAccess = errors.New("kein Festplattenvollzugriff")
	// ErrMissing: no Mail data on this Mac (Mail never set up).
	ErrMissing = errors.New("keine Mail-Daten")
	// ErrUnreadable: the index is there but not understood (another schema, a broken file).
	ErrUnreadable = errors.New("Mail-Daten nicht lesbar")
	// ErrNoBox: no mailbox of that name in the index – AppleScript may still know it.
	ErrNoBox = errors.New("Ordner nicht im Index")
	// ErrNotFound: no such message (in that mailbox).
	ErrNotFound = errors.New("nicht gefunden")
)

// Library: the Mail data of one user.
type Library struct {
	Root  string // ~/Library/Mail/V<n>
	Index string // Root/MailData/Envelope Index
	// Accounts: ~/Library/Accounts/Accounts4.sqlite (the names of the accounts), "" when absent
	Accounts string
}

// Find: the newest V<n> under home/Library/Mail with an index.
func Find(home string) (*Library, error) {
	mail := filepath.Join(home, "Library", "Mail")
	entries, err := os.ReadDir(mail)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, ErrNoAccess
		}
		return nil, ErrMissing
	}
	best, bestN := "", -1
	for _, e := range entries {
		n, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "V"))
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "V") || err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(mail, e.Name(), "MailData", "Envelope Index")); err == nil && n > bestN {
			best, bestN = e.Name(), n
		}
	}
	if best == "" {
		return nil, ErrMissing
	}
	lib := &Library{Root: filepath.Join(mail, best)}
	lib.Index = filepath.Join(lib.Root, "MailData", "Envelope Index")
	if acc := filepath.Join(home, "Library", "Accounts", "Accounts4.sqlite"); fileExists(acc) {
		lib.Accounts = acc
	}
	return lib, nil
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func dirExists(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// ---- the index ---------------------------------------------------------------------------------

// schema: the columns this file has, and the SQL pieces that follow from them.
type schema struct {
	msg         map[string]bool
	joinSubj    bool // subjects table (else messages.subject is the text itself, as before V3)
	joinAddr    bool // addresses table (else messages.sender is the text)
	prefix      bool // messages.subject_prefix (»Re: « kept apart from the subject)
	recipients  bool
	attachments bool  // attachments table (message, name): the filter »mit Anhang«
	dateBase    int64 // added to date_received for Unix seconds: 0, or 978307200 for seconds since 2001
}

const appleEpoch = 978307200 // 2001-01-01 in Unix seconds

func (s schema) readExpr() string {
	switch {
	case s.msg["read"]:
		return "COALESCE(m.read,0)"
	case s.msg["flags"]:
		return "(COALESCE(m.flags,0) & 1)"
	}
	return "1" // unknown: every mail counts as read rather than as unread
}

func (s schema) flaggedExpr() string {
	switch {
	case s.msg["flagged"]:
		return "COALESCE(m.flagged,0)"
	case s.msg["flags"]:
		return "((COALESCE(m.flags,0) & 16) <> 0)"
	}
	return ""
}

func (s schema) liveCond() string {
	switch {
	case s.msg["deleted"]:
		return "COALESCE(m.deleted,0) = 0"
	case s.msg["flags"]:
		return "(COALESCE(m.flags,0) & 2) = 0"
	}
	return "1"
}

type index struct {
	db  *sqliteDB
	lib *Library
	sch schema
}

// openIndex: the index read-only with its schema; ErrNoAccess / ErrUnreadable otherwise.
func (lib *Library) openIndex() (*index, error) {
	f, err := os.Open(lib.Index)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, ErrNoAccess
		}
		return nil, ErrMissing
	}
	f.Close()
	db, err := openReadOnly(lib.Index)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	ix := &index{db: db, lib: lib}
	if err := ix.readSchema(); err != nil {
		db.close()
		return nil, err
	}
	return ix, nil
}

func (ix *index) close() { ix.db.close() }

func (ix *index) columns(table string) (map[string]bool, error) {
	r, err := ix.db.query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer r.close()
	cols := map[string]bool{}
	for {
		ok, err := r.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return cols, nil
		}
		cols[strings.ToLower(r.text(0))] = true
	}
}

func (ix *index) readSchema() error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", ErrUnreadable, what) }
	msg, err := ix.columns("messages")
	if err != nil {
		return bad(err.Error())
	}
	for _, c := range []string{"mailbox", "date_received", "subject", "sender"} {
		if !msg[c] {
			return bad("messages." + c + " fehlt")
		}
	}
	box, err := ix.columns("mailboxes")
	if err != nil || !box["url"] {
		return bad("mailboxes.url fehlt")
	}
	subj, _ := ix.columns("subjects")
	addr, _ := ix.columns("addresses")
	rcp, _ := ix.columns("recipients")
	att, _ := ix.columns("attachments")
	ix.sch = schema{msg: msg, joinSubj: subj["subject"], joinAddr: addr["address"], prefix: msg["subject_prefix"],
		recipients: rcp["message"] && rcp["address"] && rcp["type"], attachments: att["message"]}
	// seconds since 1970 or since 2001: a date of today is 1.7e9 in the one and 7.5e8 in the other
	r, err := ix.db.query("SELECT MAX(date_received) FROM messages")
	if err != nil {
		return bad(err.Error())
	}
	defer r.close()
	if ok, _ := r.next(); ok && !r.null(0) && r.float(0) > 0 && r.float(0) < 1e9 {
		ix.sch.dateBase = appleEpoch
	}
	return nil
}

// ---- mailboxes -----------------------------------------------------------------------------------

// mailbox: one row of mailboxes with what its URL means.
type mailbox struct {
	id    int64
	url   string
	host  string   // the folder under V<n>: the account's UUID; for »On My Mac« the UUID of the local store (macOS 27) or ""
	segs  []string // the path, unescaped: ["INBOX"], ["Projekte", "2026"]
	local bool     // »On My Mac« (Auf meinem Mac): in no account, under V<n>/<UUID> or (older) V<n>/Mailboxes
	konto string
}

func (b mailbox) name() string { return b.segs[len(b.segs)-1] }

// parseMailboxURL: imap://<UUID>/INBOX, ews://<UUID>/Inbox, imap://<UUID>/Projekte/2026 (one
// segment per level, escaped), local://<UUID>/Brain-Abnahme for a mailbox »On My Mac« (macOS 27,
// mac-test 12.12.2026; older: local:///Brain-Abnahme). A URL without a path is no mailbox (an
// account's root).
func parseMailboxURL(raw string) (mailbox, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return mailbox{}, false
	}
	var segs []string
	for _, s := range strings.Split(strings.Trim(u.EscapedPath(), "/"), "/") {
		if s == "" {
			continue
		}
		if v, err := url.PathUnescape(s); err == nil {
			s = v
		}
		segs = append(segs, s)
	}
	if len(segs) == 0 {
		return mailbox{}, false
	}
	b := mailbox{url: raw, host: u.Host, segs: segs}
	switch strings.ToLower(u.Scheme) {
	case "local", "file":
		b.local = true // the host stays: the folder of the local store (dir)
	}
	return b, true
}

// dir: the mailbox's folder on disk – V<n>/<UUID>/A.mbox/B.mbox; »On My Mac« under the UUID of
// its URL (macOS 27: V10/<UUID>/Brain-Last.mbox) or, without one or when that folder is not
// there, V<n>/Mailboxes/A.mbox (older Mail).
func (ix *index) dir(b mailbox) string {
	path := func(top string) string {
		parts := []string{ix.lib.Root, top}
		for _, s := range b.segs {
			parts = append(parts, s+".mbox")
		}
		return filepath.Join(parts...)
	}
	if !b.local {
		return path(b.host)
	}
	if b.host != "" {
		if p := path(b.host); dirExists(p) {
			return p
		}
	}
	return path("Mailboxes")
}

func (ix *index) mailboxes() ([]mailbox, error) {
	r, err := ix.db.query("SELECT ROWID, url FROM mailboxes")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	defer r.close()
	names := ix.lib.accountNames()
	var list []mailbox
	for {
		ok, err := r.next()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
		}
		if !ok {
			break
		}
		b, ok := parseMailboxURL(r.text(1))
		if !ok {
			continue
		}
		b.id = r.int(0)
		if !b.local {
			b.konto = names[strings.ToUpper(b.host)]
			if b.konto == "" {
				b.konto = b.host
			}
		}
		list = append(list, b)
	}
	return list, nil
}

// isInbox: the inbox of an account – what AppleScript's `every mailbox of inbox` takes.
func isInbox(b mailbox) bool {
	if b.local || len(b.segs) != 1 {
		return false
	}
	switch strings.ToLower(b.segs[0]) {
	case "inbox", "posteingang":
		return true
	}
	return false
}

func hasInbox(all []mailbox) bool {
	for _, b := range all {
		if isInbox(b) {
			return true
		}
	}
	return false
}

// AllFolders: the name of `--ordner alle` – every mailbox of every account and »On My Mac«.
const AllFolders = "alle"

// targets: the mailboxes a search or folder looks into. name "": the inboxes of all accounts;
// local: only the mailbox »On My Mac« of that name at the top (the test fence) – no account;
// AllFolders: all of them. A Mac without a mail account has no inbox: there name "" means the
// mailboxes »On My Mac« (mac-test, Beta 122: the search fell back to AppleScript, which answered
// »Mail meldet einen Fehler.«).
func targets(all []mailbox, name string, local bool) []mailbox {
	if name == "" && !local && !hasInbox(all) {
		name = AllFolders
	}
	var out []mailbox
	for _, b := range all {
		switch {
		case local:
			if b.local && len(b.segs) == 1 && strings.EqualFold(b.name(), name) {
				out = append(out, b)
			}
		case strings.EqualFold(name, AllFolders):
			out = append(out, b)
		case name == "":
			if isInbox(b) {
				out = append(out, b)
			}
		default:
			if strings.EqualFold(b.name(), name) {
				out = append(out, b)
			}
		}
	}
	return out
}

// ---- answers -------------------------------------------------------------------------------------

// Query: the filters of `mail suchen` (brain-mail MailQuery); times in Unix seconds, Bis 0 = open.
type Query struct {
	Ordner    string `json:"ordner,omitempty"`
	Lokal     bool   `json:"lokal,omitempty"`
	Seit      int64  `json:"seit"`
	Bis       int64  `json:"bis,omitempty"`
	Von       string `json:"von,omitempty"`
	Betreff   string `json:"betreff,omitempty"`
	Text      string `json:"text,omitempty"`
	Ungelesen bool   `json:"ungelesen,omitempty"`
	Markiert  bool   `json:"markiert,omitempty"`   // only flagged mails
	MitAnhang bool   `json:"mit_anhang,omitempty"` // only mails with an attachment
	Max       int    `json:"max"`
}

// Hit: one mail of a search. Konto "" = a mailbox »On My Mac«; Nr = messages.ROWID, the same
// number AppleScript gives as `id` (brain-mail's id names Konto, Ordner and Nr).
type Hit struct {
	Konto     string `json:"konto"`
	Ordner    string `json:"ordner"`
	Nr        int64  `json:"nr"`
	Datum     int64  `json:"datum"`
	Von       string `json:"von"`
	Betreff   string `json:"betreff"`
	Ungelesen bool   `json:"ungelesen,omitempty"`
}

// Box: a mailbox and how many mails it holds.
type Box struct {
	Konto     string `json:"konto"`
	Name      string `json:"name"`
	Anzahl    int    `json:"anzahl"`
	Ungelesen int    `json:"ungelesen"`
}

func lowerContains(haystack, needle string) bool {
	return needle == "" || strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

// senderText: as AppleScript's `sender`: »Name <address>«, or the address alone.
func senderText(name, address string) string {
	name, address = strings.TrimSpace(strings.Trim(name, `"`)), strings.TrimSpace(address)
	switch {
	case name == "" || strings.EqualFold(name, address):
		return address
	case address == "":
		return name
	}
	return name + " <" + address + ">"
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x1e || r == 0x1f {
			return ' '
		}
		return r
	}, s)
}

func idList(boxes []mailbox) (string, map[int64]mailbox) {
	ids := make([]string, len(boxes))
	byID := map[int64]mailbox{}
	for i, b := range boxes {
		ids[i] = strconv.FormatInt(b.id, 10)
		byID[b.id] = b
	}
	return strings.Join(ids, ","), byID
}

// selectMessages: the columns every row of messages is read with: ROWID, mailbox, date, read,
// subject, sender address, sender name.
func (ix *index) selectMessages() string {
	s := ix.sch
	subj, from, name, joins := "COALESCE(m.subject,'')", "COALESCE(m.sender,'')", "''", ""
	if s.joinSubj {
		subj, joins = "COALESCE(s.subject,'')", " LEFT JOIN subjects s ON s.ROWID = m.subject"
	}
	if s.prefix {
		subj = "COALESCE(m.subject_prefix,'') || " + subj
	}
	if s.joinAddr {
		from, name = "COALESCE(a.address,'')", "COALESCE(a.comment,'')"
		joins += " LEFT JOIN addresses a ON a.ROWID = m.sender"
	}
	return fmt.Sprintf("SELECT m.ROWID, m.mailbox, m.date_received, %s, %s, %s, %s FROM messages m%s",
		s.readExpr(), subj, from, name, joins)
}

// Search: newest first through the target mailboxes, until Max hits or the start. The date and
// unread filters go to SQLite; the text filters are applied here, case-insensitive also for
// umlauts (SQLite's LIKE and lower() know ASCII only), as AppleScript's `contains` is.
func (lib *Library) Search(q Query) ([]Hit, error) {
	ix, err := lib.openIndex()
	if err != nil {
		return nil, err
	}
	defer ix.close()
	all, err := ix.mailboxes()
	if err != nil {
		return nil, err
	}
	boxes := targets(all, q.Ordner, q.Lokal)
	if len(boxes) == 0 {
		return nil, ErrNoBox
	}
	if q.Max <= 0 {
		q.Max = 20
	}
	ids, byID := idList(boxes)
	where := fmt.Sprintf(" WHERE m.mailbox IN (%s) AND %s AND m.date_received >= ?", ids, ix.sch.liveCond())
	args := []any{q.Seit - ix.sch.dateBase}
	if q.Bis > 0 {
		where += " AND m.date_received < ?"
		args = append(args, q.Bis-ix.sch.dateBase)
	}
	if q.Ungelesen {
		where += " AND " + ix.sch.readExpr() + " = 0"
	}
	if q.Markiert {
		if ix.sch.flaggedExpr() == "" {
			return nil, fmt.Errorf("%w: keine Markierung im Index", ErrUnreadable)
		}
		where += " AND " + ix.sch.flaggedExpr() + " <> 0"
	}
	if q.MitAnhang {
		if !ix.sch.attachments {
			return nil, fmt.Errorf("%w: keine Anhänge im Index", ErrUnreadable)
		}
		// IN (subquery): SQLite builds its own lookup once, with or without an index on attachments
		where += " AND m.ROWID IN (SELECT message FROM attachments)"
	}
	r, err := ix.db.query(ix.selectMessages()+where+" ORDER BY m.date_received DESC", args...)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	defer r.close()
	hits := []Hit{}
	for len(hits) < q.Max {
		ok, err := r.next()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
		}
		if !ok {
			break
		}
		subject, from := clean(r.text(4)), clean(senderText(r.text(6), r.text(5)))
		if !lowerContains(from, q.Von) || !lowerContains(subject, q.Betreff) ||
			(q.Text != "" && !lowerContains(subject, q.Text) && !lowerContains(from, q.Text)) {
			continue
		}
		b := byID[r.int(1)]
		hits = append(hits, Hit{Konto: b.konto, Ordner: b.name(), Nr: r.int(0), Datum: int64(r.float(2)) + ix.sch.dateBase,
			Von: from, Betreff: subject, Ungelesen: r.int(3) == 0})
	}
	return hits, nil
}

// Folders: every mailbox with its count of mails (not deleted); name != "": only those of that
// name (local: only the one »On My Mac«, the test fence).
func (lib *Library) Folders(name string, local bool) ([]Box, error) {
	ix, err := lib.openIndex()
	if err != nil {
		return nil, err
	}
	defer ix.close()
	all, err := ix.mailboxes()
	if err != nil {
		return nil, err
	}
	boxes := all
	if name != "" {
		if boxes = targets(all, name, local); len(boxes) == 0 {
			return nil, ErrNoBox
		}
	}
	counts, unread := map[int64]int{}, map[int64]int{}
	ids, _ := idList(boxes)
	if len(boxes) > 0 {
		// one pass for all mailboxes, counts and unread together (no query per mailbox)
		r, err := ix.db.query(fmt.Sprintf("SELECT m.mailbox, COUNT(*), SUM(CASE WHEN %s = 0 THEN 1 ELSE 0 END) FROM messages m WHERE m.mailbox IN (%s) AND %s GROUP BY m.mailbox",
			ix.sch.readExpr(), ids, ix.sch.liveCond()))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
		}
		for {
			ok, err := r.next()
			if err != nil {
				r.close()
				return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
			}
			if !ok {
				break
			}
			counts[r.int(0)], unread[r.int(0)] = int(r.int(1)), int(r.int(2))
		}
		r.close()
	}
	out := []Box{}
	for _, b := range boxes {
		out = append(out, Box{Konto: b.konto, Name: b.name(), Anzahl: counts[b.id], Ungelesen: unread[b.id]})
	}
	// accounts in their order, »On My Mac« last – as Mail lists them
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Konto == "") != (out[j].Konto == "") {
			return out[j].Konto == ""
		}
		return out[i].Konto < out[j].Konto
	})
	return out, nil
}

// Probe: whether this program may read the Mail data and understands them: »erlaubt«,
// »nicht-erlaubt« (no Full Disk Access), »fehlt« (no Mail data) or »unbekannt« (not understood).
func Probe(home string) string {
	lib, err := Find(home)
	if err == nil {
		var ix *index
		if ix, err = lib.openIndex(); err == nil {
			_, err = ix.mailboxes()
			ix.close()
		}
	}
	switch {
	case err == nil:
		return "erlaubt"
	case errors.Is(err, ErrNoAccess):
		return "nicht-erlaubt"
	case errors.Is(err, ErrMissing):
		return "fehlt"
	}
	return "unbekannt"
}

// ---- one message ---------------------------------------------------------------------------------

// Ref: a message as brain-mail's id names it.
type Ref struct {
	Konto  string `json:"konto"` // "" = a mailbox »On My Mac«
	Ordner string `json:"ordner"`
	Nr     int64  `json:"nr"`
}

// locate: the message's row, checked against the mailbox the id names: the same name, and »On My
// Mac« exactly when the id has no account – an id of the test fence (Brain-Abnahme, no account)
// reads nothing of an account's mailbox of that name.
func (ix *index) locate(ref Ref) (mailbox, int64, error) {
	r, err := ix.db.query("SELECT m.mailbox, m.date_received FROM messages m WHERE m.ROWID = ? AND "+ix.sch.liveCond(), ref.Nr)
	if err != nil {
		return mailbox{}, 0, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	defer r.close()
	ok, err := r.next()
	if err != nil {
		return mailbox{}, 0, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	if !ok {
		return mailbox{}, 0, ErrNotFound
	}
	boxID, date := r.int(0), int64(r.float(1))+ix.sch.dateBase
	all, err := ix.mailboxes()
	if err != nil {
		return mailbox{}, 0, err
	}
	for _, b := range all {
		if b.id != boxID {
			continue
		}
		if !strings.EqualFold(b.name(), ref.Ordner) || b.local != (ref.Konto == "") {
			return mailbox{}, 0, ErrNotFound
		}
		return b, date, nil
	}
	return mailbox{}, 0, ErrNotFound
}

// recipientsOf: To and Cc from the index (the headers of the file are the fallback, emlx.go).
func (ix *index) recipientsOf(nr int64) (to, cc []string) {
	if !ix.sch.recipients || !ix.sch.joinAddr {
		return nil, nil
	}
	order := "r.ROWID"
	if cols, _ := ix.columns("recipients"); cols["position"] {
		order = "r.type, r.position"
	}
	r, err := ix.db.query("SELECT r.type, COALESCE(a.address,'') FROM recipients r JOIN addresses a ON a.ROWID = r.address WHERE r.message = ? ORDER BY "+order, nr)
	if err != nil {
		return nil, nil
	}
	defer r.close()
	for {
		ok, err := r.next()
		if err != nil || !ok {
			return to, cc
		}
		switch r.int(0) {
		case 0:
			to = append(to, clean(r.text(1)))
		case 1:
			cc = append(cc, clean(r.text(1)))
		}
	}
}
