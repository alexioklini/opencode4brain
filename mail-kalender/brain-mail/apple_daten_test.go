package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type dataCall struct {
	kind string
	body map[string]any
}

// fakeData: Brain Setup's answers by kind (apple_daten.go); a kind without an answer is an error.
func fakeData(calls *[]dataCall, answers map[string]func(body map[string]any) (string, error)) dataAsker {
	return func(kind string, body any) (string, error) {
		raw, _ := json.Marshal(body)
		var m map[string]any
		json.Unmarshal(raw, &m)
		*calls = append(*calls, dataCall{kind, m})
		if f, ok := answers[kind]; ok {
			return f(m)
		}
		return "", errors.New("unexpected kind " + kind)
	}
}

func dataOut(v any) func(map[string]any) (string, error) {
	return func(map[string]any) (string, error) { raw, _ := json.Marshal(v); return string(raw), nil }
}

func dataErr(err error) func(map[string]any) (string, error) {
	return func(map[string]any) (string, error) { return "", err }
}

func TestSearchThroughMailData(t *testing.T) {
	var calls []dataCall
	var scripts []scriptCall
	day := time.Date(2026, 12, 10, 9, 30, 0, 0, time.Local)
	s := &apple{run: fakeRunner(&scripts, nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-suchen": dataOut([]map[string]any{
			{"konto": "iCloud", "ordner": "INBOX", "nr": 4711, "datum": day.Unix(), "von": "Anna <anna@example.org>", "betreff": "Angebot", "ungelesen": true},
		}),
	})}
	q := MailQuery{Text: "x", Von: "anna", Seit: day.AddDate(0, 0, -30), Bis: day.AddDate(0, 0, 1), Ungelesen: true, Markiert: true, MitAnhang: true, Max: 20}
	list, err := s.SearchMail(q)
	if err != nil || len(list) != 1 || len(scripts) != 0 {
		t.Fatalf("%+v %v scripts=%d", list, err, len(scripts))
	}
	if list[0].ID != appleID("iCloud", "INBOX", 4711) || list[0].Datum != isoTime(day) || !list[0].Ungelesen || list[0].Ordner != "INBOX" {
		t.Fatalf("%+v", list[0])
	}
	b := calls[0].body
	if b["seit"].(float64) != float64(q.Seit.Unix()) || b["bis"].(float64) != float64(q.Bis.Unix()) || b["markiert"] != true ||
		b["mit_anhang"] != true || b["lokal"] != false || b["text"] != "x" || b["max"].(float64) != 20 {
		t.Fatalf("%+v", b)
	}
	if s.Hinweis() != "" {
		t.Fatal(s.Hinweis())
	}
	if s.searchWay() != "index" {
		t.Fatal(s.searchWay())
	}
}

// Without Full Disk Access the scripts take over and the answer says how to switch it on; an
// older Brain Setup or an index not understood: the scripts, without a word.
func TestMailDataFallsBackToScripts(t *testing.T) {
	for _, c := range []struct {
		err  error
		hint bool
	}{{errDataNoAccess, true}, {errDataNone, false}} {
		var calls []dataCall
		var scripts []scriptCall
		out := rec("iCloud", "INBOX", "12", "2026-12-10-34200", "Anna", "Angebot", "false")
		s := &apple{run: fakeRunner(&scripts, map[string]string{"set maxHits": out}, nil),
			data: fakeData(&calls, map[string]func(map[string]any) (string, error){"mail-suchen": dataErr(c.err)})}
		list, err := s.SearchMail(MailQuery{Seit: time.Now().AddDate(0, 0, -30), Max: 5})
		if err != nil || len(list) != 1 || len(scripts) != 1 {
			t.Fatalf("%v: %+v %v", c.err, list, err)
		}
		if s.searchWay() != "skript" {
			t.Fatal(s.searchWay())
		}
		if got := s.Hinweis() != ""; got != c.hint || (c.hint && !strings.Contains(s.Hinweis(), "Festplattenvollzugriff → Brain Setup einschalten")) {
			t.Fatalf("%v: hint %q", c.err, s.Hinweis())
		}
		// what only the index can do is not tried with a script
		for _, q := range []MailQuery{{Markiert: true, Max: 5}, {MitAnhang: true, Max: 5}, {Ordner: "alle", Max: 5}} {
			if _, err := s.SearchMail(q); asFailure(err).Kind != "nicht-moeglich" || len(scripts) != 1 {
				t.Fatalf("%+v: %v", q, err)
			}
		}
	}
	// not found is the answer, not a reason to ask Mail again
	var calls []dataCall
	var scripts []scriptCall
	s := &apple{run: fakeRunner(&scripts, nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-lesen": dataErr(fail("nicht-gefunden", "Nicht gefunden"))})}
	if _, err := s.ReadMail(appleID("iCloud", "INBOX", 3), 4000); asFailure(err).Kind != "nicht-gefunden" || len(scripts) != 0 {
		t.Fatalf("%v %d", err, len(scripts))
	}
}

func TestReadAndAttachmentThroughMailData(t *testing.T) {
	var calls []dataCall
	long := strings.Repeat("Wort ", 300)
	s := &apple{run: fakeRunner(new([]scriptCall), nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-lesen": dataOut(map[string]any{"datum": int64(1765357800), "von": "Bob <bob@example.org>", "betreff": "Re: Termin",
			"an": []string{"max@example.org"}, "cc": []string{"cc@example.org"}, "text": long, "zeichen": 5000,
			"anhaenge": []map[string]any{{"name": "plan.pdf", "groesse": 13}}}),
		"mail-anhang": dataOut(map[string]string{"name": "plan.pdf", "daten": base64.StdEncoding.EncodeToString([]byte("%PDF"))}),
	})}
	id := appleID("", "Brain-Abnahme", 6)
	m, err := s.ReadMail(id, 200)
	if err != nil || m.ID != id || m.Von != "Bob <bob@example.org>" || len(m.An) != 1 || len(m.Cc) != 1 || !m.Gekuerzt || m.Zeichen != 5000 ||
		len([]rune(m.Text)) > 202 || len(m.Anhaenge) != 1 || m.Anhaenge[0].Nr != 1 || m.Anhaenge[0].Groesse != 13 {
		t.Fatalf("%+v %v", m, err)
	}
	ref := calls[0].body["ref"].(map[string]any)
	if ref["konto"] != "" || ref["ordner"] != "Brain-Abnahme" || ref["nr"].(float64) != 6 || calls[0].body["max_zeichen"].(float64) != 200 {
		t.Fatalf("%+v", calls[0].body)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plan.pdf"), []byte("old"), 0o600)
	path, err := s.SaveAttachment(id, 1, dir)
	if err != nil || filepath.Base(path) != "plan (2).pdf" {
		t.Fatalf("%q %v", path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "%PDF" {
		t.Fatalf("%q", data)
	}
	if _, err := s.SaveAttachment(id, 2, dir); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatal(err)
	}
}

func TestFoldersThroughMailData(t *testing.T) {
	var calls []dataCall
	s := &apple{run: fakeRunner(new([]scriptCall), nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-ordner": dataOut([]map[string]any{{"konto": "iCloud", "name": "INBOX", "anzahl": 100000, "ungelesen": 12}}),
	})}
	list, err := s.Folders()
	if err != nil || len(list) != 1 || list[0].Anzahl != 100000 || list[0].Ungelesen != 12 || list[0].Konto != "iCloud" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := s.FolderNamed("Brain-Abnahme"); err != nil || calls[1].body["ordner"] != "Brain-Abnahme" || calls[1].body["lokal"] != true {
		t.Fatalf("%+v %v", calls, err)
	}
}

// The fence through the fast way: the search asks for the mailbox »On My Mac« only, and an id of
// an account's folder of the fence's name is not even asked for.
func TestFenceThroughMailData(t *testing.T) {
	var calls []dataCall
	s := &apple{run: fakeRunner(new([]scriptCall), nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-suchen": dataOut([]map[string]any{
			{"konto": "", "ordner": "Brain-Abnahme", "nr": 6, "datum": 1765357800, "von": "t@x", "betreff": "[ABN-MK] Test"},
			{"konto": "", "ordner": "Brain-Abnahme", "nr": 7, "datum": 1765357800, "von": "t@x", "betreff": "ohne Marke"},
		}),
		"mail-lesen": dataOut(map[string]any{"betreff": "[ABN-MK] Test", "text": "x"}),
	})}
	f := &fenced{src: s, f: fence{Ordner: "Brain-Abnahme", Marke: "ABN-MK"}}
	list, err := f.SearchMail(MailQuery{Max: 5})
	if err != nil || len(list) != 1 || calls[0].body["ordner"] != "Brain-Abnahme" || calls[0].body["lokal"] != true {
		t.Fatalf("%+v %v %+v", list, err, calls)
	}
	if _, err := f.SearchMail(MailQuery{Ordner: "alle", Max: 5}); asFailure(err).Kind != "nicht-gefunden" {
		t.Fatal(err)
	}
	n := len(calls)
	if _, err := f.ReadMail(appleID("Firma", "Brain-Abnahme", 7), 4000); asFailure(err).Kind != "nicht-gefunden" || len(calls) != n {
		t.Fatalf("%v, %d calls", err, len(calls)-n)
	}
	if _, err := f.ReadMail(appleID("", "Brain-Abnahme", 6), 4000); err != nil {
		t.Fatal(err)
	}
}

func TestEventsThroughEventKit(t *testing.T) {
	var calls []dataCall
	var scripts []scriptCall
	later := rec("e2", "1765443600000", "1765447200000", "0", "Später", "", "", "0", "0", "Arbeit", "0", "")
	sooner := rec("e1", "1765357200000", "1765360800000", "0", "Planung", "Raum 1", "Chef", "2", "2", "Privat", "1",
		"Anna|mailto:anna@example.org\x1dBob|bob@example.org")
	s := &apple{run: fakeRunner(&scripts, nil, nil), data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"kalender-termine": dataOut(nil),
	})}
	s.data = fakeData(&calls, map[string]func(map[string]any) (string, error){
		"kalender-termine": func(map[string]any) (string, error) { return later + recordSep + sooner, nil },
	})
	from := time.UnixMilli(1765350000000)
	list, err := s.Events(from, from.AddDate(0, 0, 7), 50)
	if err != nil || len(list) != 2 || list[0].ID != "e1" || len(scripts) != 0 || s.calendarWay() != "eventkit" {
		t.Fatalf("%+v %v", list, err)
	}
	if e := list[0]; e.Status != "mit Vorbehalt" || !e.Serie || e.Teilnehmer != 2 || e.Kalender != "Privat" || len(e.personen) != 2 {
		t.Fatalf("%+v", e)
	}
	if calls[0].body["von_ms"].(float64) != float64(from.UnixMilli()) {
		t.Fatalf("%+v", calls[0].body)
	}
	// the filters of `kalender termine`
	for _, c := range []struct {
		f    termFilter
		want string
	}{
		{termFilter{text: "raum"}, "e1"},
		{termFilter{person: "bob@example"}, "e1"},
		{termFilter{person: "chef"}, "e1"},
		{termFilter{calendars: []string{"arbeit"}}, "e2"},
	} {
		if got := c.f.apply(list, 10); len(got) != 1 || got[0].ID != c.want {
			t.Errorf("%+v: %+v", c.f, got)
		}
	}
	// no full access in Brain Setup: the script asks macOS
	s.data = fakeData(&calls, map[string]func(map[string]any) (string, error){"kalender-termine": dataErr(errDataNoCalendar)})
	s.run = fakeRunner(&scripts, map[string]string{"eventsMatchingPredicate": rec("STATUS", "0", "2", "100")}, nil)
	if _, err := s.Events(from, from.AddDate(0, 0, 7), 50); asFailure(err).Kind != "keine-berechtigung" || len(scripts) != 1 {
		t.Fatalf("%v %d", err, len(scripts))
	}
}

func TestPruefenNamesMailData(t *testing.T) {
	var calls []dataCall
	var scripts []scriptCall
	run := scripted(&scripts, map[string]func([]string) (string, error){probeMark: answer("0"), checkMark: answer(rec("2", "31"))})
	s := &apple{run: run, data: fakeData(&calls, map[string]func(map[string]any) (string, error){
		"mail-daten":      dataOut(map[string]string{"zustand": "nicht-erlaubt"}),
		"kalender-status": dataOut(map[string]int{"status": 3, "kalender": 4}),
	})}
	st, err := s.Check()
	if err != nil || st.MailDaten != "nicht-erlaubt" || st.KalenderZugriff != "erlaubt" || st.Kalender != 4 {
		t.Fatalf("%+v %v", st, err)
	}
	for _, c := range scripts {
		if strings.Contains(c.script, "authorizationStatusForEntityType") {
			t.Fatal("the calendar was asked by script although EventKit in Brain Setup answered")
		}
	}
}

// Without Full Disk Access the search by script has a short time; a large mailbox that does not
// answer in it ends with what helps, and the long way is not tried (the M2, 13.12.2026: 122 s).
func TestSearchWithoutMailDataEndsSoonOnALargeMailbox(t *testing.T) {
	var calls []dataCall
	var long, short []scriptCall
	s := &apple{run: fakeRunner(&long, nil, nil),
		short: func(language, script string, args ...string) (string, error) {
			short = append(short, scriptCall{})
			return "", errors.New("timed out (-1712)")
		},
		data: fakeData(&calls, map[string]func(map[string]any) (string, error){"mail-suchen": dataErr(errDataNoAccess)})}
	_, err := s.SearchMail(MailQuery{Seit: time.Now().AddDate(0, 0, -30), Max: 5})
	if f := asFailure(err); f.Kind != "nicht-moeglich" || f.Text != tooBigMailData || len(short) != 1 || len(long) != 0 {
		t.Fatalf("%+v short %d long %d", f, len(short), len(long))
	}
	// an older Brain Setup (no data way): the long time as before
	s = &apple{run: fakeRunner(&long, map[string]string{"set maxHits": rec("iCloud", "INBOX", "12", "2026-12-10-34200", "Anna", "Angebot", "false")}, nil),
		short: s.short, data: fakeData(&calls, map[string]func(map[string]any) (string, error){"mail-suchen": dataErr(errDataNone)})}
	if list, err := s.SearchMail(MailQuery{Max: 5}); err != nil || len(list) != 1 || len(short) != 1 {
		t.Fatalf("%v %v short %d", list, err, len(short))
	}
}
