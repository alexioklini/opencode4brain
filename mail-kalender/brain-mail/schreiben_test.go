package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeWriter: a source that writes; records what it was asked to do. Invented data only.
type fakeWriter struct {
	fakeSource
	who       []string // what Prepare answers
	prepared  []Outgoing
	delivered []Outgoing
	expected  [][]string
	err       error
}

func (f *fakeWriter) Prepare(o *Outgoing) ([]string, error) {
	f.prepared = append(f.prepared, *o)
	if o.Bezug != "" {
		o.BezugBetreff = "Angebot ABN-MK"
	}
	return f.who, f.err
}

func (f *fakeWriter) Deliver(o Outgoing, expect []string) (string, error) {
	f.delivered = append(f.delivered, o)
	f.expected = append(f.expected, expect)
	return "neu-1", f.err
}

func withWriter(t *testing.T, f *fakeWriter, list []allowEntry, reason string) string {
	t.Helper()
	old := newSource
	dir := withFake(t, &f.fakeSource)
	newSource = func(Config) (Source, error) { return f, nil }
	oldFetch := allowFetch
	allowFetch = func(Config) allowList { return allowList{entries: list, reason: reason} }
	t.Cleanup(func() { newSource, allowFetch = old, oldFetch })
	return dir
}

func draftFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mail.txt")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const newMail = "An: Erika Muster <Erika@Firma.example>, max@partner.example\nCc: chef@firma.example\nBetreff: Angebot Mai\n\nHallo Erika,\n\nanbei das Angebot.\n\nGruß\n"

func TestParseMailFile(t *testing.T) {
	o, err := parseDraftFile([]byte(newMail), artMailNeu, now())
	if err != nil {
		t.Fatal(err)
	}
	if len(o.An) != 2 || o.An[0] != "Erika Muster <erika@firma.example>" || o.An[1] != "max@partner.example" || o.Cc[0] != "chef@firma.example" {
		t.Fatalf("%+v", o)
	}
	if o.Betreff != "Angebot Mai" || o.Text != "Hallo Erika,\n\nanbei das Angebot.\n\nGruß" {
		t.Fatalf("%q %q", o.Betreff, o.Text)
	}
	// a value with quotes and a semicolon stays one person (a placeholder came back as it is)
	o, err = parseDraftFile([]byte("An: \"Muster; Erika\" <e@x.example>\nBetreff: x\n\ny"), artMailNeu, now())
	if err != nil || len(o.An) != 1 || addressOf(o.An[0]) != "e@x.example" {
		t.Fatalf("%v %+v", err, o.An)
	}
	for name, text := range map[string]string{
		"unknown header": "An: a@b.example\nGruss: x\n\nText",
		"no address":     "An: Erika Muster\nBetreff: x\n\nText",
		"no subject":     "An: a@b.example\n\nText",
		"no text":        "An: a@b.example\nBetreff: x\n\n",
		"no header":      "Hallo Erika,\n\nText",
		"event header":   "An: a@b.example\nBetreff: x\nBeginn: morgen 10:00\n\nText",
	} {
		if _, err := parseDraftFile([]byte(text), artMailNeu, now()); err == nil || asFailure(err).Kind != "eingabe" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// a reply needs neither recipients nor subject; CRLF and a BOM are fine
	o, err = parseDraftFile([]byte("\uFEFF\r\nDanke, passt.\r\n"), artMailAntworten, now())
	if err != nil || o.Text != "Danke, passt." {
		t.Fatalf("%v %q", err, o.Text)
	}
}

func TestParseEventFile(t *testing.T) {
	at := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local) // a Monday
	o, err := parseDraftFile([]byte("Betreff: Kreditausschuss\nBeginn: 2031-03-11 10:00\nDauer: 90\nOrt: Raum 1\nTeilnehmer: a@firma.example\nRäume: raum1@firma.example\n\nTagesordnung"), artTerminNeu, at)
	if err != nil {
		t.Fatal(err)
	}
	if o.start().Format("2006-01-02 15:04") != "2031-03-11 10:00" || o.end().Sub(o.start()) != 90*time.Minute || o.Raeume[0] != "raum1@firma.example" {
		t.Fatalf("%+v", o)
	}
	o, err = parseDraftFile([]byte("Betreff: Urlaub\nBeginn: morgen\nEnde: +4d\nGanztags: ja\n\n"), artTerminNeu, at)
	if err != nil || !o.Ganztags || o.start().Format("2006-01-02") != "2026-12-15" || o.end().Format("2006-01-02") != "2026-12-18" {
		t.Fatalf("%v %+v", err, o)
	}
	if _, err := parseDraftFile([]byte("Betreff: x\nBeginn: 2031-03-11 10:00\nEnde: 2031-03-11 09:00\n\n"), artTerminNeu, at); err == nil {
		t.Fatal("end before start")
	}
	if _, err := parseDraftFile([]byte("Betreff: x\n\n"), artTerminNeu, at); err == nil {
		t.Fatal("no start")
	}
	// a change names only what changes
	o, err = parseDraftFile([]byte("Ort: Raum 2\n\n"), artTerminAendern, at)
	if err != nil || strings.Join(o.Felder, ",") != "ort" || !o.named("ort") || o.named("betreff") {
		t.Fatalf("%v %+v", err, o)
	}
	o, err = parseDraftFile([]byte("Beginn: 2031-03-12 14:00\n\n"), artTerminAendern, at)
	if err != nil || strings.Join(o.Felder, ",") != "beginn,ende" {
		t.Fatalf("%v %+v", err, o.Felder)
	}
	if _, err := parseDraftFile([]byte("Ort: x\n\n"), artTerminAntwort, at); err == nil {
		t.Fatal("an answer has no headers but the text")
	}
}

func TestAllowListCovers(t *testing.T) {
	l := parseAllowList([]byte(`{"eintraege":[{"art":"domain","wert":"Firma.example"},{"art":"domain","wert":"*.bank.example"},
		{"art":"adresse","wert":"Max@Partner.example"},{"art":"domain","wert":"nonsense"},{"art":"wer","wert":"x@y.example"}]}`))
	for person, want := range map[string]bool{
		"erika@firma.example": true, "Erika Muster <ERIKA@FIRMA.EXAMPLE>": true, "x@sub.firma.example": false,
		"a@filiale.bank.example": true, "a@bank.example": false, "max@partner.example": true, "moritz@partner.example": false,
		"Erika Muster": false, "": false, "x@y.example": false, "a@firma.example.evil": false,
	} {
		if l.covers(person) != want {
			t.Fatalf("%q: %v", person, !want)
		}
	}
	if l.coversAll(nil) || !l.coversAll([]string{"a@firma.example", "max@partner.example"}) || l.coversAll([]string{"a@firma.example", "b@other.example"}) {
		t.Fatal("coversAll")
	}
	if got := parseAllowList([]byte("nicht json")); got.reason == "" || len(got.entries) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestFetchAllowListAsksTheRouterOfTheConfig(t *testing.T) {
	var seen *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		if r.URL.Path != "/v1/mail/freigabeliste" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"eintraege":[{"art":"domain","wert":"firma.example"}]}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	write := func(name, value string) { os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0o600) }
	c := Config{Dir: dir}
	if l := fetchAllowList(c); l.reason != "keine-liste" {
		t.Fatalf("without a router: %+v", l)
	}
	write("llmrouter.url", srv.URL+"/v1")
	write("llmrouter.key", "geraet")
	write("nutzer.key", "person")
	l := fetchAllowList(c)
	if l.reason != "" || !l.covers("a@firma.example") {
		t.Fatalf("%+v", l)
	}
	if seen.Header.Get("Authorization") != "Bearer geraet" || seen.Header.Get("x-user-token") != "person" {
		t.Fatal("keys")
	}
	srv.Close()
	if l := fetchAllowList(c); l.reason != "nicht-erreichbar" || l.covers("a@firma.example") {
		t.Fatalf("unreachable: %+v", l)
	}
}

func TestWriteDecides(t *testing.T) {
	listed := []allowEntry{{"domain", "firma.example"}, {"adresse", "max@partner.example"}}
	file := draftFile(t, newMail)

	// everyone on the list: sent at once
	f := &fakeWriter{who: []string{"erika@firma.example", "max@partner.example", "chef@firma.example"}}
	dir := withWriter(t, f, listed, "")
	res, code := runCLI(t, "mail", "neu", "--datei", file)
	if code != 0 || res["gesendet"] != true || res["direkt"] != true || len(f.delivered) != 1 || len(f.expected[0]) != 3 {
		t.Fatalf("%d %v %+v", code, res, f)
	}
	if list := listDrafts(writer{dir: dir, now: now}); len(list) != 1 || list[0].Status != "gesendet" {
		t.Fatalf("kept: %+v", list)
	}

	// one is not: it waits, nothing is sent
	f = &fakeWriter{who: []string{"erika@firma.example", "fremd@other.example"}}
	dir = withWriter(t, f, listed, "")
	res, code = runCLI(t, "mail", "neu", "--datei", file)
	if code != 0 || res["gesendet"] != false || res["freigabe"] != "wartet" || len(f.delivered) != 0 {
		t.Fatalf("%d %v", code, res)
	}
	id := res["entwurf"].(string)
	d, err := loadDraft(writer{dir: dir, now: now}, id)
	if err != nil || d.Status != "wartet" || d.Grund != whyNotListed || d.Sitzung != "ses_test" || d.Inhalt.Text == "" {
		t.Fatalf("%v %+v", err, d)
	}
	// the shell gets neither addresses nor text
	if b, _ := json.Marshal(res); strings.Contains(string(b), "@") || strings.Contains(string(b), "Angebot") {
		t.Fatalf("content in the output: %s", b)
	}

	// the list could not be asked: waits, with that reason
	f = &fakeWriter{who: []string{"erika@firma.example"}}
	dir = withWriter(t, f, nil, "nicht-erreichbar")
	res, _ = runCLI(t, "mail", "neu", "--datei", file)
	d, _ = loadDraft(writer{dir: dir, now: now}, res["entwurf"].(string))
	if res["freigabe"] != "wartet" || d.Grund != whyNoList || len(f.delivered) != 0 {
		t.Fatalf("%v %+v", res, d)
	}

	// --entwurf: waits even when all are listed
	f = &fakeWriter{who: []string{"erika@firma.example"}}
	withWriter(t, f, listed, "")
	if res, _ := runCLI(t, "mail", "neu", "--datei", file, "--entwurf"); res["freigabe"] != "wartet" || len(f.delivered) != 0 {
		t.Fatalf("%v", res)
	}

	// nobody else gets anything (an own appointment): done at once, without the list
	f = &fakeWriter{who: nil}
	withWriter(t, f, nil, "nicht-erreichbar")
	ev := draftFile(t, "Betreff: Zahnarzt\nBeginn: 2031-03-11 10:00\n\n")
	if res, code := runCLI(t, "kalender", "neu", "--datei", ev); code != 0 || res["erledigt"] != true || res["id"] != "neu-1" || f.expected[0] != nil {
		t.Fatalf("%d %v", code, res)
	}

	// a reply takes the id; --allen makes it a reply to all
	f = &fakeWriter{who: []string{"x@firma.example"}}
	withWriter(t, f, listed, "")
	reply := draftFile(t, "\nDanke!")
	if res, code := runCLI(t, "mail", "antworten", "m-1", "--datei", reply, "--allen"); code != 0 || res["gesendet"] != true || f.delivered[0].Art != artMailAllen || f.delivered[0].Bezug != "m-1" {
		t.Fatalf("%d %v %+v", code, res, f.delivered)
	}
	// an answer to an invitation without a file; --ohne-nachricht tells nobody
	f = &fakeWriter{}
	withWriter(t, f, nil, "")
	if res, code := runCLI(t, "kalender", "antworten", "e-1", "--antwort", "zusage", "--ohne-nachricht"); code != 0 || res["erledigt"] != true || f.prepared[0].Nachricht || f.prepared[0].Antwort != "zusage" {
		t.Fatalf("%d %v %+v", code, res, f.prepared)
	}
	if _, code := runCLI(t, "kalender", "antworten", "e-1", "--antwort", "vielleicht"); code != 2 {
		t.Fatal("unknown answer")
	}
	if _, code := runCLI(t, "mail", "neu"); code != 2 {
		t.Fatal("no file")
	}
	if _, code := runCLI(t, "mail", "antworten", "--datei", reply); code != 2 {
		t.Fatal("reply without id")
	}
}

// grantWindow: the release the window makes for the outbox (core.js mailOutbox, setup/mail_ausgang.go).
func grantWindow(t *testing.T) {
	t.Helper()
	t.Setenv(freigabeEnv, release("fenster", "", now().Add(5*time.Minute)))
}

func TestOutboxApprovalOnlyFromTheWindow(t *testing.T) {
	f := &fakeWriter{who: []string{"fremd@other.example"}}
	dir := withWriter(t, f, nil, "")
	res, _ := runCLI(t, "mail", "neu", "--datei", draftFile(t, newMail))
	id := res["entwurf"].(string)
	w := writer{dir: dir, now: now}
	d, _ := loadDraft(w, id)
	hash := draftHash(d)

	// the model's release of the chat may look, change and drop – never send
	res, code := runCLI(t, "ausgang", "senden", id, "--hash", hash)
	if code != 3 || res["fehler"] != approveOnly || len(f.delivered) != 0 {
		t.Fatalf("%d %v", code, res)
	}
	if _, code := runCLI(t, "ausgang", "zeigen", id); code != 0 {
		t.Fatal("zeigen with the chat's release")
	}
	// the window's release: the outbox only
	grantWindow(t)
	refusedOff(t, "window release for a search", "mail", "suchen")
	refusedOff(t, "window release for a new mail", "mail", "neu", "--datei", "x")
	// a hash of something else: nothing goes out
	if res, code := runCLI(t, "ausgang", "senden", id, "--hash", "0011"); code != 2 || len(f.delivered) != 0 {
		t.Fatalf("%d %v", code, res)
	}
	res, code = runCLI(t, "ausgang", "senden", id, "--hash", hash)
	if code != 0 || res["gesendet"] != true || len(f.delivered) != 1 || strings.Join(f.expected[0], ",") != "fremd@other.example" {
		t.Fatalf("%d %v %+v", code, res, f)
	}
	if d, _ := loadDraft(w, id); d.Status != "gesendet" || d.Erledigt == "" {
		t.Fatalf("%+v", d)
	}
	// once only
	if _, code := runCLI(t, "ausgang", "senden", id, "--hash", hash); code != 3 || len(f.delivered) != 1 {
		t.Fatal("sent twice")
	}
	// without any release
	t.Setenv(freigabeEnv, "")
	if res, code := runCLI(t, "ausgang", "senden", id, "--hash", hash); code != 3 || res["fehler"] != approveOnly {
		t.Fatalf("%d %v", code, res)
	}
}

func TestOutboxChangeGivesANewHash(t *testing.T) {
	f := &fakeWriter{who: []string{"fremd@other.example"}}
	dir := withWriter(t, f, nil, "")
	res, _ := runCLI(t, "mail", "neu", "--datei", draftFile(t, newMail))
	id := res["entwurf"].(string)
	w := writer{dir: dir, now: now}
	before, _ := loadDraft(w, id)
	res, code := runCLI(t, "ausgang", "aendern", id, "--datei", draftFile(t, "An: fremd@other.example\nBetreff: Angebot Juni\n\nNeuer Text"))
	if code != 0 || res["freigabe"] != "wartet" {
		t.Fatalf("%d %v", code, res)
	}
	after, _ := loadDraft(w, id)
	if after.Inhalt.Betreff != "Angebot Juni" || draftHash(after) == draftHash(before) {
		t.Fatalf("%+v", after)
	}
	grantWindow(t)
	if _, code := runCLI(t, "ausgang", "senden", id, "--hash", draftHash(before)); code != 2 || len(f.delivered) != 0 {
		t.Fatal("the old hash sent the changed draft")
	}
	// dropped: never sent
	if res, code := runCLI(t, "ausgang", "verwerfen", id); code != 0 || res["verworfen"] != true {
		t.Fatalf("%d %v", code, res)
	}
	if _, code := runCLI(t, "ausgang", "senden", id, "--hash", draftHash(after)); code != 3 || len(f.delivered) != 0 {
		t.Fatal("a dropped draft was sent")
	}
	// the list of the outbox goes into a file
	if res, code := runCLI(t, "ausgang"); code != 0 || res["datei"] == nil {
		t.Fatalf("%d %v", code, res)
	}
	if _, code := runCLI(t, "ausgang", "zeigen", "../../etc/passwd"); code != 2 {
		t.Fatal("a path as id")
	}
}

func TestOldDraftsAreRemoved(t *testing.T) {
	dir := t.TempDir()
	w := writer{dir: dir, now: now}
	d := Draft{ID: newDraftID(), Status: "wartet", Erstellt: isoTime(now()), Empfaenger: []string{}}
	if err := saveDraft(w, &d); err != nil {
		t.Fatal(err)
	}
	old := now().Add(-8 * 24 * time.Hour)
	os.Chtimes(filepath.Join(dir, "ausgang", d.ID+".json"), old, old)
	if list := listDrafts(w); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

func TestGraphCannotWriteYet(t *testing.T) {
	src := newGraph(Config{Dir: t.TempDir()}, nil)
	if _, err := outboundOf(src); err == nil || asFailure(err).Kind != "nicht-moeglich" {
		t.Fatal(err)
	}
}

func TestRoomSlots(t *testing.T) {
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	people := [][]Busy{{{at(8), at(9)}}}
	busy := map[string][]Busy{
		"raum1@firma.example": {{at(9), at(12)}},
		"raum2@firma.example": {{at(14), at(17)}},
	}
	slots := roomSlots(people, []string{"raum1@firma.example", "raum2@firma.example", "raum3@firma.example"}, busy, at(0), at(24), time.Hour, 8*time.Hour, 17*time.Hour, 10)
	got := []string{}
	for _, s := range slots {
		got = append(got, s["beginn"].(string)[11:16]+"-"+s["ende"].(string)[11:16]+" "+strings.Join(s["raeume"].([]string), "+"))
	}
	want := "09:00-14:00 raum2@firma.example|12:00-17:00 raum1@firma.example"
	if strings.Join(got, "|") != want {
		t.Fatalf("%v", got)
	}
}
