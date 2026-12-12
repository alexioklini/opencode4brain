//go:build darwin && cgo

package maildaten

// Synthetic Mail data in a temporary folder: an »Envelope Index« in one of the schema variants,
// .emlx files where Mail keeps them, an accounts database. Never the real ~/Library/Mail: every
// test passes its own home folder.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type variant string

const (
	// v10: as described for macOS 13–26 – subjects/addresses joined, subject_prefix, read,
	// flagged, deleted, recipients, attachments; Unix seconds.
	v10 variant = "v10"
	// flagsOnly: no read/flagged/deleted columns, only flags; no prefix, no recipients, no
	// attachments table; seconds since 2001.
	flagsOnly variant = "flags"
	// textCols: subject and sender as text in messages (the old layout, no subjects/addresses).
	textCols variant = "text"
)

const (
	acctA = "1F2E3D4C-0000-4000-8000-00000000000A"
	acctB = "1F2E3D4C-0000-4000-8000-00000000000B"
)

type fakeMail struct {
	t       *testing.T
	home    string
	root    string
	db      *sqliteDB
	v       variant
	boxes   map[string]int64 // url → ROWID
	addrs   map[string]int64
	subjs   map[string]int64
	nextMsg int64
}

func newFake(t *testing.T, v variant) *fakeMail {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, "Library", "Mail", "V10")
	os.MkdirAll(filepath.Join(root, "MailData"), 0o700)
	// an older V folder without an index must not be taken
	os.MkdirAll(filepath.Join(home, "Library", "Mail", "V9"), 0o700)
	db, err := openReadWrite(filepath.Join(root, "MailData", "Envelope Index"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeMail{t: t, home: home, root: root, db: db, v: v, boxes: map[string]int64{}, addrs: map[string]int64{}, subjs: map[string]int64{}, nextMsg: 1}
	var ddl []string
	switch v {
	case v10:
		ddl = []string{
			`CREATE TABLE messages (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, message_id INTEGER, global_message_id INTEGER, remote_id INTEGER,
				document_id TEXT, sender INTEGER, subject_prefix TEXT, subject INTEGER, summary INTEGER, date_sent INTEGER, date_received INTEGER,
				mailbox INTEGER, remote_mailbox INTEGER, flags INTEGER, read INTEGER, flagged INTEGER, deleted INTEGER, size INTEGER, conversation_id INTEGER)`,
			`CREATE TABLE subjects (ROWID INTEGER PRIMARY KEY, subject TEXT UNIQUE)`,
			`CREATE TABLE addresses (ROWID INTEGER PRIMARY KEY, address TEXT, comment TEXT)`,
			`CREATE TABLE recipients (ROWID INTEGER PRIMARY KEY, message INTEGER, address INTEGER, type INTEGER, position INTEGER)`,
			`CREATE TABLE attachments (ROWID INTEGER PRIMARY KEY, message INTEGER, attachment_id TEXT, name TEXT)`,
			`CREATE TABLE mailboxes (ROWID INTEGER PRIMARY KEY, url TEXT UNIQUE, total_count INTEGER, unread_count INTEGER)`,
			`CREATE INDEX date_index ON messages(date_received)`,
			`CREATE INDEX messages_mailbox_index ON messages(mailbox, date_received)`,
			`CREATE INDEX attachments_message_index ON attachments(message)`,
		}
	case flagsOnly:
		ddl = []string{
			`CREATE TABLE messages (ROWID INTEGER PRIMARY KEY, sender INTEGER, subject INTEGER, date_received REAL, mailbox INTEGER, flags INTEGER)`,
			`CREATE TABLE subjects (ROWID INTEGER PRIMARY KEY, subject TEXT)`,
			`CREATE TABLE addresses (ROWID INTEGER PRIMARY KEY, address TEXT, comment TEXT)`,
			`CREATE TABLE mailboxes (ROWID INTEGER PRIMARY KEY, url TEXT)`,
		}
	case textCols:
		ddl = []string{
			`CREATE TABLE messages (ROWID INTEGER PRIMARY KEY, sender TEXT, subject TEXT, date_received INTEGER, mailbox INTEGER, read INTEGER, deleted INTEGER)`,
			`CREATE TABLE mailboxes (ROWID INTEGER PRIMARY KEY, url TEXT)`,
		}
	}
	for _, s := range ddl {
		f.exec(s)
	}
	t.Cleanup(func() { db.close() })
	return f
}

func (f *fakeMail) exec(sql string, args ...any) {
	f.t.Helper()
	r, err := f.db.query(sql, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	defer r.close()
	if _, err := r.next(); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeMail) lastID() int64 {
	r, _ := f.db.query("SELECT last_insert_rowid()")
	defer r.close()
	r.next()
	return r.int(0)
}

func (f *fakeMail) box(url string) int64 {
	if id, ok := f.boxes[url]; ok {
		return id
	}
	f.exec("INSERT INTO mailboxes (url) VALUES (?)", url)
	f.boxes[url] = f.lastID()
	return f.boxes[url]
}

func (f *fakeMail) addr(address, name string) int64 {
	key := address + "\x00" + name
	if id, ok := f.addrs[key]; ok {
		return id
	}
	f.exec("INSERT INTO addresses (address, comment) VALUES (?, ?)", address, name)
	f.addrs[key] = f.lastID()
	return f.addrs[key]
}

func (f *fakeMail) subj(s string) int64 {
	if id, ok := f.subjs[s]; ok {
		return id
	}
	f.exec("INSERT INTO subjects (subject) VALUES (?)", s)
	f.subjs[s] = f.lastID()
	return f.subjs[s]
}

type msg struct {
	url, fromAddr, fromName, prefix, subject string
	date                                     int64 // Unix seconds
	read, flagged, deleted                   bool
	to, cc                                   []string
	attachments                              []string
	nr                                       int64 // ROWID; 0: the next one
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// add: one message row (and its recipients and attachments), no file.
func (f *fakeMail) add(m msg) int64 {
	f.t.Helper()
	if m.nr == 0 {
		m.nr = f.nextMsg
	}
	if m.nr >= f.nextMsg {
		f.nextMsg = m.nr + 1
	}
	box := f.box(m.url)
	switch f.v {
	case v10:
		f.exec(`INSERT INTO messages (ROWID, sender, subject_prefix, subject, date_received, mailbox, read, flagged, deleted, flags)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, m.nr, f.addr(m.fromAddr, m.fromName), m.prefix, f.subj(m.subject), m.date, box,
			b2i(m.read), b2i(m.flagged), b2i(m.deleted), 0)
		for i, a := range m.to {
			f.exec("INSERT INTO recipients (message, address, type, position) VALUES (?, ?, 0, ?)", m.nr, f.addr(a, ""), i)
		}
		for i, a := range m.cc {
			f.exec("INSERT INTO recipients (message, address, type, position) VALUES (?, ?, 1, ?)", m.nr, f.addr(a, ""), i)
		}
		for i, a := range m.attachments {
			f.exec("INSERT INTO attachments (message, attachment_id, name) VALUES (?, ?, ?)", m.nr, strconv.Itoa(i+2), a)
		}
	case flagsOnly:
		flags := b2i(m.read) | b2i(m.deleted)<<1 | b2i(m.flagged)<<4
		f.exec("INSERT INTO messages (ROWID, sender, subject, date_received, mailbox, flags) VALUES (?, ?, ?, ?, ?, ?)",
			m.nr, f.addr(m.fromAddr, m.fromName), f.subj(m.prefix+m.subject), float64(m.date-appleEpoch), box, flags)
	case textCols:
		from := m.fromAddr
		if m.fromName != "" {
			from = m.fromName + " <" + m.fromAddr + ">"
		}
		f.exec("INSERT INTO messages (ROWID, sender, subject, date_received, mailbox, read, deleted) VALUES (?, ?, ?, ?, ?, ?, ?)",
			m.nr, from, m.prefix+m.subject, m.date, box, b2i(m.read), b2i(m.deleted))
	}
	return m.nr
}

// mboxDir: where Mail keeps a mailbox's files (index.go dir).
func (f *fakeMail) mboxDir(url string) string {
	b, ok := parseMailboxURL(url)
	if !ok {
		f.t.Fatalf("url %q", url)
	}
	ix := &index{lib: &Library{Root: f.root}}
	return ix.dir(b)
}

// file: the .emlx of message nr in the layout of V10 (store UUID, Data, reversed digits).
func (f *fakeMail) file(url string, nr int64, raw string, partial bool) string {
	f.t.Helper()
	dir := filepath.Join(f.mboxDir(url), "6B1A2C3D-1111-4222-8333-444455556666", "Data", digitDirs(nr), "Messages")
	os.MkdirAll(dir, 0o700)
	name := strconv.FormatInt(nr, 10) + ".emlx"
	if partial {
		name = strconv.FormatInt(nr, 10) + ".partial.emlx"
	}
	raw = strings.ReplaceAll(raw, "\n", "\r\n")
	data := fmt.Sprintf("%d\n%s<?xml version=\"1.0\"?>\n<plist version=\"1.0\"><dict><key>flags</key><integer>1</integer></dict></plist>\n", len(raw), raw)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// accounts: ~/Library/Accounts/Accounts4.sqlite with the names of the two accounts – A a mail
// account under a parent »iCloud«, B with its own description.
func (f *fakeMail) accounts() {
	f.t.Helper()
	dir := filepath.Join(f.home, "Library", "Accounts")
	os.MkdirAll(dir, 0o700)
	db, err := openReadWrite(filepath.Join(dir, "Accounts4.sqlite"))
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.close()
	for _, s := range []string{
		`CREATE TABLE ZACCOUNT (Z_PK INTEGER PRIMARY KEY, ZIDENTIFIER VARCHAR, ZACCOUNTDESCRIPTION VARCHAR, ZUSERNAME VARCHAR, ZPARENTACCOUNT INTEGER)`,
		`INSERT INTO ZACCOUNT VALUES (1, 'PARENT-ICLOUD', 'iCloud', 'max@icloud.example', NULL)`,
		`INSERT INTO ZACCOUNT VALUES (2, '` + strings.ToLower(acctA) + `', NULL, 'max@icloud.example', 1)`,
		`INSERT INTO ZACCOUNT VALUES (3, '` + acctB + `', 'Firma', 'max@firma.example', NULL)`,
	} {
		if err := db.exec(s); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fakeMail) lib() *Library {
	f.t.Helper()
	lib, err := Find(f.home)
	if err != nil {
		f.t.Fatal(err)
	}
	return lib
}
