//go:build darwin && cgo

package maildaten

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var (
	inboxA  = "imap://" + acctA + "/INBOX"
	inboxB  = "ews://" + acctB + "/Inbox"
	projekt = "imap://" + acctA + "/Projekte/2026%20Q4"
	trapBox = "imap://" + acctB + "/Brain-Abnahme" // an account's folder of the fence's name
	fenceBx = "local:///Brain-Abnahme"
	day     = int64(86400)
	t0      = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC).Unix()
)

// sample: the same mails in every variant.
func sample(t *testing.T, v variant) *fakeMail {
	f := newFake(t, v)
	f.accounts()
	f.add(msg{nr: 1, url: inboxA, fromAddr: "anna@example.org", fromName: "Anna Ärger", subject: "Angebot Übersicht", date: t0, read: true})
	f.add(msg{nr: 2, url: inboxA, fromAddr: "bob@example.org", fromName: "Bob", prefix: "Re: ", subject: "Termin", date: t0 + day, flagged: true,
		to: []string{"max@icloud.example"}, cc: []string{"cc@example.org"}, attachments: []string{"plan.pdf"}})
	f.add(msg{nr: 3, url: inboxB, fromAddr: "chef@firma.example", subject: "Quartal", date: t0 + 2*day})
	f.add(msg{nr: 4, url: inboxA, fromAddr: "spam@example.org", subject: "gelöscht", date: t0 + 3*day, deleted: true})
	f.add(msg{nr: 5, url: projekt, fromAddr: "anna@example.org", fromName: "Anna Ärger", subject: "Projekt", date: t0 + day})
	f.add(msg{nr: 6, url: fenceBx, fromAddr: "test@abnahme.invalid", subject: "[ABN-MK] Testmail", date: t0 + day})
	f.add(msg{nr: 7, url: trapBox, fromAddr: "echt@firma.example", subject: "[ABN-MK] echte Mail im Konto", date: t0 + day})
	f.add(msg{nr: 1234, url: inboxA, fromAddr: "old@example.org", subject: "Alt", date: t0 - 40*day, read: true})
	return f
}

func nrs(hits []Hit) []int64 {
	out := []int64{}
	for _, h := range hits {
		out = append(out, h.Nr)
	}
	return out
}

func TestSearchInEveryVariant(t *testing.T) {
	for _, v := range []variant{v10, flagsOnly, textCols} {
		t.Run(string(v), func(t *testing.T) {
			lib := sample(t, v).lib()
			search := func(q Query) []int64 {
				t.Helper()
				if q.Max == 0 {
					q.Max = 20
				}
				hits, err := lib.Search(q)
				if err != nil {
					t.Fatal(err)
				}
				return nrs(hits)
			}
			since := t0 - day
			cases := []struct {
				name string
				q    Query
				want []int64
			}{
				{"inboxes newest first, deleted left out", Query{Seit: since}, []int64{3, 2, 1}},
				{"since cuts the old one", Query{Seit: 0}, []int64{3, 2, 1, 1234}},
				{"bis", Query{Seit: since, Bis: t0 + 2*day}, []int64{2, 1}},
				{"max", Query{Seit: since, Max: 2}, []int64{3, 2}},
				{"unread", Query{Seit: since, Ungelesen: true}, []int64{3, 2}},
				{"von by name, umlaut in another case", Query{Seit: since, Von: "ärger"}, []int64{1}},
				{"betreff case-insensitive with umlaut", Query{Seit: since, Betreff: "übersicht"}, []int64{1}},
				{"text in subject or sender", Query{Seit: since, Text: "CHEF"}, []int64{3}},
				{"named folder (last level, escaped)", Query{Seit: since, Ordner: "2026 q4"}, []int64{5}},
				{"all folders", Query{Seit: since, Ordner: AllFolders}, []int64{3, 2, 5, 6, 7, 1}},
				{"fence: only the mailbox On My Mac", Query{Seit: since, Ordner: "Brain-Abnahme", Lokal: true}, []int64{6}},
				{"without the fence both folders of that name", Query{Seit: since, Ordner: "Brain-Abnahme"}, []int64{6, 7}},
			}
			if v != textCols {
				cases = append(cases, struct {
					name string
					q    Query
					want []int64
				}{"flagged", Query{Seit: since, Markiert: true}, []int64{2}})
			}
			for _, c := range cases {
				got := search(c.q)
				// same date: the order of 5, 6, 7 and 2 is SQLite's; compare as sets there
				if c.name == "all folders" {
					if len(got) != len(c.want) || got[0] != 3 || got[len(got)-1] != 1 {
						t.Errorf("%s: %v", c.name, got)
					}
					continue
				}
				if !reflect.DeepEqual(got, c.want) {
					t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				}
			}
			hits, _ := lib.Search(Query{Seit: since, Max: 20})
			if v != flagsOnly && hits[1].Betreff != "Re: Termin" {
				t.Errorf("prefix: %q", hits[1].Betreff)
			}
			if hits[2].Von != "Anna Ärger <anna@example.org>" || !hits[0].Ungelesen || hits[2].Ungelesen {
				t.Errorf("%+v", hits)
			}
			if hits[2].Datum != t0 {
				t.Errorf("date %d, want %d (variant reads its own epoch)", hits[2].Datum, t0)
			}
			if _, err := lib.Search(Query{Seit: since, Ordner: "Gibt es nicht"}); !errors.Is(err, ErrNoBox) {
				t.Errorf("unknown folder: %v", err)
			}
		})
	}
}

func TestSearchAccountNamesAndAttachments(t *testing.T) {
	lib := sample(t, v10).lib()
	hits, err := lib.Search(Query{Seit: t0 - day, Max: 20})
	if err != nil {
		t.Fatal(err)
	}
	// A is a mail account under the parent »iCloud« (lower-case UUID in the accounts store), B named itself
	if hits[0].Konto != "Firma" || hits[1].Konto != "iCloud" || hits[1].Ordner != "INBOX" {
		t.Fatalf("%+v", hits)
	}
	hits, _ = lib.Search(Query{Seit: t0 - day, Max: 20, MitAnhang: true})
	if !reflect.DeepEqual(nrs(hits), []int64{2}) {
		t.Fatalf("attachments: %v", nrs(hits))
	}
	// a variant without an attachments table does not guess: brain-mail falls back
	if _, err := sample(t, flagsOnly).lib().Search(Query{Seit: 0, MitAnhang: true, Max: 5}); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("%v", err)
	}
	// without the accounts store an account is named by its UUID
	f := sample(t, v10)
	os.Remove(filepath.Join(f.home, "Library", "Accounts", "Accounts4.sqlite"))
	if hits, _ := f.lib().Search(Query{Seit: t0 - day, Max: 1}); hits[0].Konto != acctB {
		t.Fatalf("%+v", hits)
	}
}

func TestFolders(t *testing.T) {
	lib := sample(t, v10).lib()
	all, err := lib.Folders("", false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Box{}
	for _, b := range all {
		got[b.Konto+"/"+b.Name] = b
	}
	if b := got["iCloud/INBOX"]; b.Anzahl != 3 || b.Ungelesen != 1 { // 1, 2, 1234 (4 deleted); 2 unread
		t.Fatalf("%+v", all)
	}
	if b := got["/Brain-Abnahme"]; b.Anzahl != 1 || all[len(all)-1].Konto != "" {
		t.Fatalf("On My Mac last: %+v", all)
	}
	one, err := lib.Folders("brain-abnahme", true)
	if err != nil || len(one) != 1 || one[0].Konto != "" || one[0].Anzahl != 1 {
		t.Fatalf("fence: %+v %v", one, err)
	}
	if _, err := lib.Folders("Projekte", true); !errors.Is(err, ErrNoBox) {
		t.Fatalf("%v", err)
	}
}

func TestProbeAndAccess(t *testing.T) {
	f := sample(t, v10)
	if s := Probe(f.home); s != "erlaubt" {
		t.Fatal(s)
	}
	if s := Probe(t.TempDir()); s != "fehlt" {
		t.Fatal(s)
	}
	// what macOS does without Full Disk Access: the folder cannot be opened
	mail := filepath.Join(f.home, "Library", "Mail")
	os.Chmod(mail, 0)
	defer os.Chmod(mail, 0o700)
	if s := Probe(f.home); s != "nicht-erlaubt" {
		t.Fatal(s)
	}
	if _, err := Find(f.home); !errors.Is(err, ErrNoAccess) {
		t.Fatal(err)
	}
	os.Chmod(mail, 0o700)
	// a schema this package does not know
	g := newFake(t, textCols)
	g.exec("DROP TABLE mailboxes")
	if s := Probe(g.home); s != "unbekannt" {
		t.Fatal(s)
	}
	if _, err := g.lib().Search(Query{Max: 1}); !errors.Is(err, ErrUnreadable) {
		t.Fatal(err)
	}
}

// The index is opened read-only: not a byte of it changes, and SQLite refuses a write.
func TestIndexIsNeverWritten(t *testing.T) {
	f := sample(t, v10)
	lib := f.lib()
	before, _ := os.ReadFile(lib.Index)
	for i := 0; i < 3; i++ {
		lib.Search(Query{Seit: 0, Max: 50})
		lib.Folders("", false)
	}
	after, _ := os.ReadFile(lib.Index)
	if string(before) != string(after) {
		t.Fatal("index changed")
	}
	db, err := openReadOnly(lib.Index)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	if err := db.exec("DELETE FROM messages"); err == nil || !strings.Contains(err.Error(), "readonly") && !strings.Contains(err.Error(), "query_only") {
		t.Fatalf("a write went through: %v", err)
	}
}

// A Mac without a mail account (only mailboxes »On My Mac«): a search without a folder looks into
// those instead of finding no inbox – the fallback to AppleScript failed there (mac-test, Beta 122).
func TestSearchWithoutAccount(t *testing.T) {
	f := newFake(t, v10)
	f.add(msg{nr: 10, url: "local://CB36D163-0252-449D-8524-B7E8EEFD3A96/Brain-Last", fromAddr: "theo@example.com", subject: "[ABN-MK] a", date: t0})
	f.add(msg{nr: 11, url: "local:///Archiv", fromAddr: "theo@example.com", subject: "[ABN-MK] b", date: t0 + day})
	hits, err := f.lib().Search(Query{Seit: t0 - day, Von: "theo", Max: 5})
	if err != nil || !reflect.DeepEqual(nrs(hits), []int64{11, 10}) {
		t.Fatalf("%v %v", nrs(hits), err)
	}
	// with an account it stays its inbox
	if hits, _ := sample(t, v10).lib().Search(Query{Seit: t0 - day, Max: 20}); !reflect.DeepEqual(nrs(hits), []int64{3, 2, 1}) {
		t.Fatalf("%v", nrs(hits))
	}
}
