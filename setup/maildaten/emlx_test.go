//go:build darwin && cgo

package maildaten

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const plainMail = `From: =?UTF-8?Q?Anna_=C3=84rger?= <anna@example.org>
To: Max <max@icloud.example>
Subject: =?ISO-8859-1?Q?Angebot_=DCbersicht?=
Message-ID: <angebot-1@mail.example.org>
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Gr=FC=DFe aus K=F6ln,
das Angebot folgt.
`

func multipartMail(partial bool) string {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 plan"))
	attach := "Content-Type: application/pdf; name=\"plan.pdf\"\nContent-Disposition: attachment; filename=\"plan.pdf\"\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n"
	if partial {
		attach = "Content-Type: application/pdf; name=\"plan.pdf\"\nContent-Disposition: attachment; filename=\"plan.pdf\"\nContent-Transfer-Encoding: base64\nX-Apple-Content-Length: 13\n\n"
	}
	return `From: Bob <bob@example.org>
To: max@icloud.example
Cc: cc@example.org
Subject: Re: Termin
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="AAA"

--AAA
Content-Type: multipart/alternative; boundary="BBB"

--BBB
Content-Type: text/plain; charset=utf-8

Hallo Max, der Plan hängt an.
--BBB
Content-Type: text/html; charset=utf-8

<html><body><p>Hallo Max, <b>HTML</b></p></body></html>
--BBB--
--AAA
` + attach + `--AAA--
`
}

const htmlMail = `From: shop@example.org
Subject: Rechnung
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: base64

` + "PGh0bWw+PGhlYWQ+PHN0eWxlPnB7fTwvc3R5bGU+PC9oZWFkPjxib2R5PjxwPlN1bW1lOiAxMiAmZXVybzs8L3A+PGRpdj5EYW5rZSE8L2Rpdj48L2JvZHk+PC9odG1sPg==" + "\n"

func TestDigitDirs(t *testing.T) {
	for nr, want := range map[int64]string{258226: "8/5/2", 5515: "5", 92800: "2/9", 999: "", 1000: "1"} {
		if got := digitDirs(nr); got != want {
			t.Errorf("%d: %q, want %q", nr, got, want)
		}
	}
}

func TestReadMessages(t *testing.T) {
	f := sample(t, v10)
	f.file(inboxA, 1, plainMail, false)
	f.file(inboxA, 2, multipartMail(false), false)
	f.file(inboxA, 1234, htmlMail, false)
	lib := f.lib()

	m, err := lib.Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 1}, 4000)
	if err != nil {
		t.Fatal(err)
	}
	if m.Von != "Anna Ärger <anna@example.org>" || m.Betreff != "Angebot Übersicht" || !strings.HasPrefix(m.Text, "Grüße aus Köln,") ||
		m.Datum != t0 || !reflect.DeepEqual(m.An, []string{"max@icloud.example"}) || m.Kennung != "<angebot-1@mail.example.org>" {
		t.Fatalf("%+v", m)
	}
	// recipients from the index; plain text wins over html; the attachment with its size
	m, err = lib.Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 2}, 4000)
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "Hallo Max, der Plan hängt an." || !reflect.DeepEqual(m.Cc, []string{"cc@example.org"}) ||
		len(m.Anhaenge) != 1 || m.Anhaenge[0].Name != "plan.pdf" || m.Anhaenge[0].Groesse != 13 {
		t.Fatalf("%+v", m)
	}
	m, err = lib.Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 1234}, 4000)
	if err != nil || m.Text != "Summe: 12 €\n\nDanke!" {
		t.Fatalf("html: %q %v", m.Text, err)
	}
	// the text is cut after the limit (+200), the whole length counted
	long := "From: a@b.c\nSubject: lang\n\n" + strings.Repeat("Wort ", 2000) + "\n"
	f.file(inboxA, 1, long, false)
	m, _ = lib.Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 1}, 500)
	if len([]rune(m.Text)) != 700 || m.Zeichen != len(strings.TrimSpace(strings.Repeat("Wort ", 2000))) {
		t.Fatalf("%d %d", len([]rune(m.Text)), m.Zeichen)
	}
}

func TestAttachments(t *testing.T) {
	f := sample(t, v10)
	f.file(inboxA, 2, multipartMail(false), false)
	lib := f.lib()
	ref := Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 2}
	name, data, err := lib.AttachmentData(ref, 1)
	if err != nil || name != "plan.pdf" || string(data) != "%PDF-1.4 plan" {
		t.Fatalf("%q %q %v", name, data, err)
	}
	if _, _, err := lib.AttachmentData(ref, 2); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// a .partial.emlx: the content lies under Attachments/<ROWID>/<part>/
	g := sample(t, v10)
	file := g.file(inboxA, 2, multipartMail(true), true)
	att := filepath.Join(filepath.Dir(filepath.Dir(file)), "Attachments", "2", "2")
	os.MkdirAll(att, 0o700)
	os.WriteFile(filepath.Join(att, "plan.pdf"), []byte("%PDF-1.4 plan"), 0o600)
	m, err := g.lib().Read(ref, 4000)
	if err != nil || len(m.Anhaenge) != 1 || m.Anhaenge[0].Groesse != 13 {
		t.Fatalf("%+v %v", m, err)
	}
	if _, data, err := g.lib().AttachmentData(ref, 1); err != nil || string(data) != "%PDF-1.4 plan" {
		t.Fatalf("%q %v", data, err)
	}
}

// An id names its mailbox: the fence's (Brain-Abnahme without an account) reads nothing of an
// account's folder of that name, and a number of another mailbox is not read under that name.
func TestReadChecksTheMailbox(t *testing.T) {
	f := sample(t, v10)
	f.file(fenceBx, 6, "From: test@abnahme.invalid\nSubject: [ABN-MK] Testmail\n\nTest\n", false)
	f.file(trapBox, 7, "From: echt@firma.example\nSubject: [ABN-MK] echte Mail im Konto\n\nGeheim\n", false)
	lib := f.lib()
	if m, err := lib.Read(Ref{Ordner: "Brain-Abnahme", Nr: 6}, 4000); err != nil || m.Text != "Test" {
		t.Fatalf("%+v %v", m, err)
	}
	for _, ref := range []Ref{
		{Ordner: "Brain-Abnahme", Nr: 7},                 // the account's mail under the local name
		{Konto: "Firma", Ordner: "Brain-Abnahme", Nr: 6}, // the local mail as an account's
		{Ordner: "Brain-Abnahme", Nr: 1},                 // another mailbox
		{Ordner: "INBOX", Nr: 4, Konto: "iCloud"},        // deleted
		{Ordner: "INBOX", Nr: 99, Konto: "iCloud"},       // not there
	} {
		if _, err := lib.Read(ref, 4000); !errors.Is(err, ErrNotFound) {
			t.Errorf("%+v: %v", ref, err)
		}
		if _, _, err := lib.AttachmentData(ref, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("attachment %+v: %v", ref, err)
		}
	}
	// a row without its file (not downloaded): not found, nothing else of the Mail folder read
	if _, err := lib.Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 3}, 4000); err == nil {
		t.Fatal("read without a file")
	}
}

// Another layout: Messages directly in the .mbox, found by the walk through that mailbox only.
func TestReadOtherLayouts(t *testing.T) {
	f := sample(t, v10)
	dir := filepath.Join(f.mboxDir(inboxA), "Messages")
	os.MkdirAll(dir, 0o700)
	raw := "From: a@b.c\r\nSubject: Alt\r\n\r\nAlter Ort\r\n"
	os.WriteFile(filepath.Join(dir, "1.emlx"), []byte(strconv.Itoa(len(raw))+"\n"+raw), 0o600)
	if m, err := f.lib().Read(Ref{Konto: "iCloud", Ordner: "INBOX", Nr: 1}, 4000); err != nil || m.Text != "Alter Ort" {
		t.Fatalf("%+v %v", m, err)
	}
}

// macOS 27 (mac-test, 12.12.2026): a mailbox »On My Mac« has the URL local://<UUID>/<Name> and lies
// in V10/<UUID>/<Name>.mbox, not in V10/Mailboxes – Read found no file there (»nicht-gefunden«).
func TestReadLocalStoreOfMacOS27(t *testing.T) {
	const store = "CB36D163-0252-449D-8524-B7E8EEFD3A96"
	local27 := "local://" + store + "/Brain-Last"
	nested := "local://" + store + "/Importiert-2/Brain-Last-Import"
	f := sample(t, v10)
	f.add(msg{nr: 49791, url: local27, fromAddr: "test@example.com", subject: "[ABN-MK] Last", date: t0 + day})
	f.add(msg{nr: 30887, url: nested, fromAddr: "test@example.com", subject: "[ABN-MK] Import", date: t0 + day})
	write := func(rel string, nr int64, text string) {
		dir := filepath.Join(f.root, store, rel, "2680F51E-384C-42BE-9896-0522A81156BA", "Data", digitDirs(nr), "Messages")
		os.MkdirAll(dir, 0o700)
		raw := "From: test@example.com\r\nSubject: [ABN-MK] x\r\n\r\n" + text + "\r\n"
		os.WriteFile(filepath.Join(dir, strconv.FormatInt(nr, 10)+".emlx"), []byte(strconv.Itoa(len(raw))+"\n"+raw), 0o600)
	}
	write("Brain-Last.mbox", 49791, "Lastmail")
	write(filepath.Join("Importiert-2.mbox", "Brain-Last-Import.mbox"), 30887, "Importmail")
	lib := f.lib()
	hits, err := lib.Search(Query{Seit: t0 - day, Ordner: "Brain-Last", Lokal: true, Max: 5})
	if err != nil || len(hits) != 1 || hits[0].Konto != "" || hits[0].Nr != 49791 {
		t.Fatalf("search: %+v %v", hits, err)
	}
	if m, err := lib.Read(Ref{Ordner: "Brain-Last", Nr: 49791}, 4000); err != nil || m.Text != "Lastmail" {
		t.Fatalf("read: %+v %v", m, err)
	}
	if m, err := lib.Read(Ref{Ordner: "Brain-Last-Import", Nr: 30887}, 4000); err != nil || m.Text != "Importmail" {
		t.Fatalf("nested: %+v %v", m, err)
	}
	// the older place still works for a URL without a store
	f.file(fenceBx, 6, "From: test@abnahme.invalid\nSubject: [ABN-MK] Testmail\n\nTest\n", false)
	if m, err := lib.Read(Ref{Ordner: "Brain-Abnahme", Nr: 6}, 4000); err != nil || m.Text != "Test" {
		t.Fatalf("old layout: %+v %v", m, err)
	}
}
