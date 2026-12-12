package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// realAndTest: a mailbox and a calendar with real-looking entries beside the marked test data.
type realAndTest struct {
	fakeSource
	read []string
}

func (r *realAndTest) Folders() ([]Folder, error) {
	return []Folder{{Name: "Posteingang", Anzahl: 900}, {Name: "Brain-Abnahme", Anzahl: 4}, {Name: "Privat", Anzahl: 12}}, nil
}

func (r *realAndTest) SearchMail(q MailQuery) ([]MailItem, error) {
	r.queries = append(r.queries, q)
	return []MailItem{
		{ID: "o1", Von: "Echte Person <echt@firma.test>", Betreff: "Gehaltsabrechnung"},
		{ID: "o2", Von: "Greta Sandvik <greta.sandvik@example.com>", Betreff: "Angebot Büroklammern [ABN-MK]"},
	}, nil
}

func (r *realAndTest) ReadMail(id string, max int) (MailMessage, error) {
	r.read = append(r.read, id)
	if id == "o1" {
		return MailMessage{ID: id, Betreff: "Gehaltsabrechnung", Text: "vertraulich"}, nil
	}
	return MailMessage{ID: id, Betreff: "Angebot Büroklammern [ABN-MK]", Text: "Stückpreis 0,42 EUR"}, nil
}

func (r *realAndTest) Events(from, to time.Time, max int) ([]Event, error) {
	day := time.Date(2031, 3, 11, 0, 0, 0, 0, time.Local)
	at := func(h, m int) string {
		return isoTime(day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute))
	}
	return []Event{
		{Beginn: at(8, 0), Ende: at(9, 0), Betreff: "Wöchentliche Runde (echte Serie)", Serie: true},
		{Beginn: at(9, 0), Ende: at(10, 30), Betreff: "Kreditausschuss Musterfiliale [ABN-MK]"},
		{Beginn: at(14, 0), Ende: at(15, 0), Betreff: "Kundentermin Seegras [ABN-MK]"},
	}, nil
}

func writeFence(t *testing.T) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode", "mail-kalender")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "abnahme.json"), []byte(`{"ordner":"Brain-Abnahme","marke":"ABN-MK"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func resultText(t *testing.T, res map[string]any) string {
	t.Helper()
	data, err := os.ReadFile(res["datei"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFenceShowsOnlyTheMarkedData(t *testing.T) {
	src := &realAndTest{}
	withFake(t, &src.fakeSource)
	newSource = func(Config) (Source, error) { return src, nil }
	writeFence(t)

	res, code := runCLI(t, "mail", "suchen", "--max", "5")
	text := resultText(t, res)
	if code != 0 || strings.Contains(text, "Gehaltsabrechnung") || !strings.Contains(text, "ABN-MK") || res["anzahl"].(float64) != 1 {
		t.Fatalf("suchen: %d %v %s", code, res, text)
	}
	if src.queries[0].Ordner != "Brain-Abnahme" {
		t.Fatalf("the search ran in %q, not in the test folder", src.queries[0].Ordner)
	}
	if res, code := runCLI(t, "mail", "suchen", "--ordner", "Privat"); code != 4 || res["art"] != "nicht-gefunden" {
		t.Fatalf("another folder: %d %v", code, res)
	}
	if res, code := runCLI(t, "mail", "lesen", "o1"); code != 4 || strings.Contains(res["fehler"].(string), "vertraulich") {
		t.Fatalf("a real mail: %d %v", code, res)
	}
	res, code = runCLI(t, "mail", "lesen", "o2")
	if code != 0 || !strings.Contains(resultText(t, res), "0,42") {
		t.Fatalf("the test mail: %d %v", code, res)
	}
	res, _ = runCLI(t, "mail", "ordner")
	if text := resultText(t, res); strings.Contains(text, "Posteingang") || strings.Contains(text, "Privat") || !strings.Contains(text, "Brain-Abnahme") {
		t.Fatalf("ordner: %s", text)
	}
	res, _ = runCLI(t, "kalender", "termine", "--von", "2031-03-11", "--bis", "2031-03-11")
	if text := resultText(t, res); strings.Contains(text, "echte Serie") || res["anzahl"].(float64) != 2 {
		t.Fatalf("termine: %v %s", res, text)
	}
	// free times from the marked appointments only: 8–9 is free although a real series lies there
	res, _ = runCLI(t, "kalender", "frei", "--von", "2031-03-11", "--bis", "2031-03-11", "--dauer", "60")
	if text := resultText(t, res); !strings.Contains(text, "T08:00:00") || !strings.Contains(text, "T10:30:00") {
		t.Fatalf("frei: %s", text)
	}
	if res, code := runCLI(t, "kalender", "frei", "--personen", "kollege@example.com"); code != 3 || res["art"] != "nicht-moeglich" {
		t.Fatalf("other people: %d %v", code, res)
	}
	res, _ = runCLI(t, "pruefen")
	if !strings.Contains(res["abnahme"].(string), "Brain-Abnahme") {
		t.Fatalf("pruefen tells nothing of the fence: %v", res)
	}
}

func TestFenceReadsNoOtherAppleMailbox(t *testing.T) {
	src := &realAndTest{}
	f := &fenced{src: src, f: fence{Ordner: "Brain-Abnahme", Marke: "ABN-MK"}}
	if _, err := f.ReadMail(appleID("iCloud", "INBOX", 7), 200); err == nil || len(src.read) != 0 {
		t.Fatalf("a mail of another mailbox was read: %v %v", err, src.read)
	}
	if _, err := f.ReadMail(appleID("", "Brain-Abnahme", 7), 200); err != nil || len(src.read) != 1 {
		t.Fatalf("the test mailbox: %v %v", err, src.read)
	}
}

func TestBrokenFenceLetsNothingThrough(t *testing.T) {
	src := &realAndTest{}
	withFake(t, &src.fakeSource)
	newSource = func(Config) (Source, error) { return src, nil }
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode", "mail-kalender")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "abnahme.json"), []byte(`{"ordner":"Brain-Abnahme","marke":""}`), 0o600)
	res, code := runCLI(t, "kalender", "termine", "--von", "2031-03-11", "--bis", "2031-03-11")
	if code != 0 || res["anzahl"].(float64) != 0 {
		t.Fatalf("an empty marker must let nothing through: %d %v", code, res)
	}
	// without the file: no fence
	os.Remove(filepath.Join(dir, "abnahme.json"))
	res, _ = runCLI(t, "kalender", "termine", "--von", "2031-03-11", "--bis", "2031-03-11")
	if res["anzahl"].(float64) != 3 {
		t.Fatalf("without the file everything: %v", res)
	}
}
