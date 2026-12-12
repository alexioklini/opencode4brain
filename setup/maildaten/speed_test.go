//go:build darwin && cgo

package maildaten

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// A synthetic index of 100 000 mails in 3 accounts and 40 mailboxes, 2 000 senders, 20 000
// subjects – then the searches of brain-mail must each answer within 2 s (target of the plan,
// docs/plan-mail-kalender.md). BRAIN_MAIL_SPEED_N changes the count (for a measurement).
func TestSpeedOn100kMails(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	n := 100000
	if v, err := strconv.Atoi(os.Getenv("BRAIN_MAIL_SPEED_N")); err == nil && v > 0 {
		n = v
	}
	for _, withIndexes := range []bool{true, false} {
		t.Run(fmt.Sprintf("sql-indexes=%v", withIndexes), func(t *testing.T) {
			f := newFake(t, v10)
			if !withIndexes {
				f.exec("DROP INDEX date_index")
				f.exec("DROP INDEX messages_mailbox_index")
				f.exec("DROP INDEX attachments_message_index")
			}
			start := time.Now()
			fill(t, f, n)
			t.Logf("filled %d mails in %v", n, time.Since(start).Round(time.Millisecond))
			lib := f.lib()
			now := t0 + 365*day
			for _, c := range []struct {
				name string
				q    Query
			}{
				{"inboxes, last 30 days (default)", Query{Seit: now - 30*day, Max: 20}},
				{"inboxes, everything, no hit (worst case: every row read)", Query{Seit: 0, Text: "gibt-es-nicht", Max: 20}},
				{"all folders, sender over the whole year", Query{Ordner: AllFolders, Seit: 0, Von: "sender-1999@", Max: 100}},
				{"all folders, subject word", Query{Ordner: AllFolders, Seit: 0, Betreff: "betreff 19999", Max: 100}},
				{"unread in all folders", Query{Ordner: AllFolders, Seit: 0, Ungelesen: true, Max: 100}},
				{"flagged in all folders", Query{Ordner: AllFolders, Seit: 0, Markiert: true, Max: 100}},
				{"with attachment, all folders", Query{Ordner: AllFolders, Seit: 0, MitAnhang: true, Max: 100}},
				{"last 100 mails, all folders", Query{Ordner: AllFolders, Seit: 0, Max: 100}},
				{"one folder", Query{Ordner: "Ordner 6", Seit: 0, Max: 50}},
			} {
				begin := time.Now()
				hits, err := lib.Search(c.q)
				took := time.Since(begin)
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				t.Logf("%-58s %3d hits  %v", c.name, len(hits), took.Round(time.Microsecond))
				if took > 2*time.Second {
					t.Errorf("%s took %v", c.name, took)
				}
			}
			begin := time.Now()
			boxes, err := lib.Folders("", false)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%-58s %3d boxes  %v", "mail ordner (counts and unread)", len(boxes), time.Since(begin).Round(time.Microsecond))
			if time.Since(begin) > 2*time.Second {
				t.Error("folders too slow")
			}
		})
	}
}

func fill(t *testing.T, f *fakeMail, n int) {
	t.Helper()
	if err := f.db.exec("BEGIN"); err != nil {
		t.Fatal(err)
	}
	accounts := []string{acctA, acctB, "1F2E3D4C-0000-4000-8000-00000000000C"}
	var boxes []int64
	for a, acct := range accounts {
		boxes = append(boxes, f.box("imap://"+acct+"/INBOX"))
		for i := 0; i < 13; i++ {
			boxes = append(boxes, f.box(fmt.Sprintf("imap://%s/Ordner%%20%d", acct, a*13+i)))
		}
	}
	for i := 0; i < 2000; i++ {
		f.exec("INSERT INTO addresses (ROWID, address, comment) VALUES (?, ?, ?)", i+1, fmt.Sprintf("sender-%d@example.org", i), fmt.Sprintf("Absender Nummer %d", i))
	}
	for i := 0; i < 20000; i++ {
		f.exec("INSERT INTO subjects (ROWID, subject) VALUES (?, ?)", i+1, fmt.Sprintf("Betreff %d über das Projekt", i))
	}
	ins, err := f.db.query("SELECT 1") // warm
	if err == nil {
		ins.close()
	}
	start := t0
	for i := 0; i < n; i++ {
		// a third of the mails in the inboxes, the rest spread; one per ~5 minutes over a year
		box := boxes[(i*7)%len(boxes)]
		if i%3 == 0 {
			box = boxes[(i%3)*14]
		}
		r, err := f.db.query(`INSERT INTO messages (ROWID, sender, subject_prefix, subject, date_received, mailbox, read, flagged, deleted, flags)
			VALUES (?, ?, '', ?, ?, ?, ?, ?, 0, 0)`, i+1, i%2000+1, i%20000+1, start+int64(i)*315, box, b2i(i%10 != 0), b2i(i%97 == 0))
		if err != nil {
			t.Fatal(err)
		}
		r.next()
		r.close()
		if i%50 == 0 {
			a, _ := f.db.query("INSERT INTO attachments (message, attachment_id, name) VALUES (?, '2', 'datei.pdf')", i+1)
			a.next()
			a.close()
		}
	}
	if err := f.db.exec("COMMIT"); err != nil {
		t.Fatal(err)
	}
}
