package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Attachments, both ways (anhaenge.go). Invented files in temporary folders only.

func putFile(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// chatFoldersOf: BRAIN_MAIL_ORDNER as the plugin signs it for the chat ses_test.
func chatFoldersOf(t *testing.T, folders ...string) {
	t.Helper()
	key, _ := hex.DecodeString(testKey)
	t.Setenv(folderEnv, folderToken(key, "ses_test", folders, now().Add(5*time.Minute).Unix()))
}

func TestAttachmentLimits(t *testing.T) {
	dir := t.TempDir()
	var lines []string
	for i := 0; i <= maxAttachments; i++ {
		lines = append(lines, "Anhang: "+putFile(t, dir, "f"+string(rune('a'+i))+".txt", "x"))
	}
	if _, err := parseDraftFile([]byte("An: a@x.example\n"+strings.Join(lines, "\n")+"\n\nText"), artMailNeu, now()); err == nil || !strings.Contains(err.Error(), "Höchstens 10") {
		t.Fatalf("eleven: %v", err)
	}
	big := filepath.Join(dir, "gross.bin")
	f, _ := os.Create(big)
	f.Truncate(maxAttachBytes + 1)
	f.Close()
	if _, err := parseDraftFile([]byte("An: a@x.example\nAnhang: "+big+"\n\nText"), artMailNeu, now()); err == nil || !strings.Contains(err.Error(), "25 MB") {
		t.Fatalf("too big: %v", err)
	}
	half := filepath.Join(dir, "halb.bin")
	f, _ = os.Create(half)
	f.Truncate(maxAttachBytes/2 + 1)
	f.Close()
	if _, err := parseDraftFile([]byte("An: a@x.example\nAnhang: "+half+"\nAnhang: "+half+"\n\nText"), artMailNeu, now()); err == nil || !strings.Contains(err.Error(), "zusammen") {
		t.Fatalf("together: %v", err)
	}
	o, err := parseDraftFile([]byte("Betreff: Termin\nBeginn: 2031-03-11 10:00\nDauer: 30\nAnhang: "+lines[0][8:]+"\n\n"), artTerminNeu, now())
	if err != nil || len(o.Anhaenge) != 1 || len(o.Anhaenge[0].Sha256) != 64 {
		t.Fatalf("an appointment takes attachments: %+v %v", o, err)
	}
}

// Allow-listed recipients get a file at once only from a folder of this chat; a file elsewhere,
// one of brain-mail's own results, or folders the model forged, make the draft wait.
func TestAttachmentDecidesDirectOrWaiting(t *testing.T) {
	listed := []allowEntry{{Art: "domain", Wert: "firma.example"}}
	chat := t.TempDir()
	elsewhere := t.TempDir()
	mail := func(file string) string {
		return draftFile(t, "An: erika@firma.example\nBetreff: Angebot\nAnhang: "+file+"\n\nAnbei.")
	}
	f := &fakeWriter{who: []string{"erika@firma.example"}}
	results := withWriter(t, f, listed, "")
	chatFoldersOf(t, chat)
	res, _ := runCLI(t, "mail", "neu", "--datei", mail(putFile(t, chat, "angebot.pdf", "%PDF erfunden")))
	if res["gesendet"] != true || len(f.delivered) != 1 || f.delivered[0].Anhaenge[0].Name != "angebot.pdf" {
		t.Fatalf("in the chat's folder: %v %+v", res, f.delivered)
	}
	for _, c := range []struct {
		file, why, pruefen string
	}{
		{putFile(t, elsewhere, "fremd.pdf", "x"), whyAttachOutside, pruefenAusserhalb},
		{putFile(t, results, "lesen-1.json", `{"text":"andere Mail"}`), whyAttachResults, pruefenErgebnisse},
	} {
		f.delivered = nil
		res, _ := runCLI(t, "mail", "neu", "--datei", mail(c.file))
		if res["freigabe"] != "wartet" || len(f.delivered) != 0 {
			t.Fatalf("%s went: %v", c.file, res)
		}
		d, _ := loadDraft(writer{dir: results, now: now}, res["entwurf"].(string))
		if d.Grund != c.why || d.Inhalt.Anhaenge[0].Pruefen != c.pruefen {
			t.Fatalf("%s: %q %+v", c.file, d.Grund, d.Inhalt.Anhaenge)
		}
	}
	// folders the model set itself: no valid signature, so no folder counts
	t.Setenv(folderEnv, strings.Replace(os.Getenv(folderEnv), ".", ".0", 1))
	f.delivered = nil
	if res, _ := runCLI(t, "mail", "neu", "--datei", mail(putFile(t, chat, "zwei.pdf", "x"))); res["freigabe"] != "wartet" {
		t.Fatalf("forged folders: %v", res)
	}
}

// What the user approved is what goes: a file changed after the look is refused; a change in the
// window keeps the reason a file had.
func TestAttachmentChangedAfterTheLook(t *testing.T) {
	f := &fakeWriter{who: []string{"fremd@other.example"}}
	results := withWriter(t, f, nil, "")
	elsewhere := t.TempDir()
	file := putFile(t, elsewhere, "vertrag.pdf", "Fassung 1")
	res, _ := runCLI(t, "mail", "neu", "--datei", draftFile(t, "An: fremd@other.example\nBetreff: Vertrag\nAnhang: "+file+"\n\nAnbei."))
	id := res["entwurf"].(string)
	w := writer{dir: results, now: now}
	grantWindow(t)
	change := draftFile(t, "An: fremd@other.example\nBetreff: Vertrag neu\nAnhang: "+file+"\n\nAnbei.")
	if _, code := runCLI(t, "ausgang", "aendern", id, "--datei", change); code != 0 {
		t.Fatal("change in the window")
	}
	d, _ := loadDraft(w, id)
	if d.Inhalt.Anhaenge[0].Pruefen != pruefenAusserhalb || d.Grund != whyAttachOutside {
		t.Fatalf("reason kept: %+v %q", d.Inhalt.Anhaenge, d.Grund)
	}
	os.WriteFile(file, []byte("Fassung 2"), 0o600)
	res, code := runCLI(t, "ausgang", "senden", id, "--hash", draftHash(d))
	if code == 0 || !strings.Contains(res["fehler"].(string), "geändert") || len(f.delivered) != 0 {
		t.Fatalf("changed file sent: %d %v", code, res)
	}
}

// fakeForward: the mail forwarded has two attachments; a saved one is a real (invented) file.
type fakeForward struct{ fakeWriter }

func (f *fakeForward) ReadMail(id string, max int) (MailMessage, error) {
	return MailMessage{ID: id, Betreff: "Kreditvertrag ABN-MK", Anhaenge: []Attachment{{Nr: 1, Name: "vertrag.pdf", Groesse: 2048}, {Nr: 2, Name: "logo.png", Groesse: 100}}}, nil
}

func (f *fakeForward) SaveAttachment(id string, nr int, dir string) (string, error) {
	p := filepath.Join(dir, []string{"", "vertrag.pdf", "logo.png"}[nr])
	return p, os.WriteFile(p, []byte("%PDF erfunden"), 0o600)
}

func withForward(t *testing.T) (*fakeForward, string) {
	t.Helper()
	f := &fakeForward{fakeWriter{who: []string{"fremd@other.example"}}}
	dir := withWriter(t, &f.fakeWriter, nil, "")
	newSource = func(Config) (Source, error) { return f, nil }
	return f, dir
}

func TestForwardKeepsTheOriginalAttachments(t *testing.T) {
	f, results := withForward(t)
	res, _ := runCLI(t, "mail", "weiterleiten", "x1", "--datei", draftFile(t, "An: fremd@other.example\nOhne-Anhang: logo.png\n\nZur Info."))
	d, _ := loadDraft(writer{dir: results, now: now}, res["entwurf"].(string))
	if len(d.Inhalt.Originale) != 2 || d.Inhalt.OhneOriginal[0] != "logo.png" {
		t.Fatalf("%+v", d.Inhalt)
	}
	if _, code := runCLI(t, "mail", "weiterleiten", "x1", "--datei", draftFile(t, "An: fremd@other.example\nOhne-Anhang: gibtsnicht.doc\n\n")); code == 0 {
		t.Fatal("an attachment the mail does not have")
	}
	if _, code := runCLI(t, "mail", "neu", "--datei", draftFile(t, "An: fremd@other.example\nOhne-Anhang: logo.png\n\n")); code == 0 {
		t.Fatal("Ohne-Anhang without a forward")
	}
	_ = f
}

// Saved attachments land in brain-mail's own folder, never where --ziel says (a chat folder would
// make the file the chat's own result, searched for known values only).
func TestSavedAttachmentGoesIntoBrainMailsFolder(t *testing.T) {
	_, results := withForward(t)
	elsewhere := t.TempDir()
	res, code := runCLI(t, "mail", "anhang", "x1", "--nr", "1", "--ziel", elsewhere)
	path, _ := res["datei"].(string)
	if code != 0 || !inside(filepath.Join(results, "anhaenge"), filepath.FromSlash(path)) || res["art"] != "pdf" || res["anhang"] != true {
		t.Fatalf("%d %v", code, res)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatal("--ziel was followed")
	}
	if _, code := runCLI(t, "mail", "anhang", "x1", "--nr", "3"); code == 0 {
		t.Fatal("no third one")
	}
	// appointments: only Outlook has attachments
	if res, code := runCLI(t, "kalender", "anhaenge", "x1"); code == 0 || res["art"] != "nicht-moeglich" {
		t.Fatalf("test source: %d %v", code, res)
	}
	if attachKind("Tabelle.XLSX") != "excel" || attachKind("scan.jpeg") != "bild" || attachKind("a.docx") != "word" || attachKind("x.csv") != "text" {
		t.Fatal("kinds")
	}
}

func TestSavedAttachmentTooBig(t *testing.T) {
	f, _ := withForward(t)
	_ = f
	old := newSource
	big := &fakeBig{fakeForward: *f}
	newSource = func(Config) (Source, error) { return big, nil }
	t.Cleanup(func() { newSource = old })
	if res, code := runCLI(t, "mail", "anhang", "x1", "--nr", "1"); code == 0 || !strings.Contains(res["fehler"].(string), "50 MB") {
		t.Fatalf("%d %v", code, res)
	}
}

type fakeBig struct{ fakeForward }

func (f *fakeBig) ReadMail(id string, max int) (MailMessage, error) {
	return MailMessage{ID: id, Anhaenge: []Attachment{{Nr: 1, Name: "film.mov", Groesse: maxSaveBytes + 1}}}, nil
}

// Outlook: own files on a new appointment, originals taken away from a forward, attachments of an
// appointment listed (an AppointmentItem has Attachments like a mail).
func TestOutlookAttachmentsOfAppointmentsAndForwards(t *testing.T) {
	o, calls, made := writableOutlook(t)
	appt := Outgoing{Art: artTerminNeu, Betreff: "Kreditausschuss", Beginn: "2031-03-11T10:00:00+01:00", Ende: "2031-03-11T11:00:00+01:00",
		Anhaenge: []Datei{{Pfad: "C:/x/agenda.docx", Name: "agenda.docx"}}}
	if _, err := o.Deliver(appt, nil); err != nil || !strings.Contains(strings.Join(*calls, ","), "Attach C:/x/agenda.docx") {
		t.Fatalf("%v %v", err, *calls)
	}
	_ = made
	deleted := []string{}
	att := func(name string) dispatch {
		a := obj(map[string]any{"FileName": name})
		a.methods["Delete"] = func(...any) (any, error) { deleted = append(deleted, name); return nil, nil }
		return a
	}
	orig, _ := call(o.ns, "GetItemFromID", strings.Repeat("O", 48))
	orig.(*fakeObj).methods["Forward"] = func(...any) (any, error) {
		fw := fakeItem(olMail, map[string]any{"Subject": "WG: Angebot ABN-MK", "Body": ""}, calls)
		fw.props["Attachments"] = collection([]dispatch{att("vertrag.pdf"), att("logo.png")}, nil)
		return fw, nil
	}
	fwd := Outgoing{Art: artMailWeiterleiten, Bezug: strings.Repeat("O", 48), An: []string{"max@partner.example"}, OhneOriginal: []string{"LOGO.png"}}
	item, err := o.buildMail(&fwd)
	if err != nil || strings.Join(deleted, ",") != "logo.png" {
		t.Fatalf("%v %v", err, deleted)
	}
	item.Release()
}

func TestAppleRefusesWhatItCannot(t *testing.T) {
	s := &apple{}
	if _, err := s.Prepare(&Outgoing{Art: artTerminNeu, Anhaenge: []Datei{{Name: "a.pdf"}}}); err == nil || asFailure(err).Kind != "nicht-moeglich" {
		t.Fatalf("event attachment: %v", err)
	}
	if _, err := s.Prepare(&Outgoing{Art: artMailWeiterleiten, OhneOriginal: []string{"a.pdf"}}); err == nil || asFailure(err).Kind != "nicht-moeglich" {
		t.Fatalf("original taken away: %v", err)
	}
	if err := eventAttachmentsPossible(s); err == nil {
		t.Fatal("EventKit has no attachments")
	}
}

// The plugin signs the chat's folders the same way (test/postfach.test.mjs, the same vector).
func TestFolderTokenVector(t *testing.T) {
	key, _ := hex.DecodeString(testKey)
	const want = "1800000000.11b35fb9b4f01b34b2223fecf869c97380c0c497870e4a2738895bd997a5c6fc.WyIvVXNlcnMvYW5uYS9Qcm9qZWt0IiwiQzpcXFVzZXJzXFxhbm5hIl0"
	if got := folderToken(key, "ses_vektor", []string{"/Users/anna/Projekt", `C:\Users\anna`}, 1800000000); got != want {
		t.Fatalf("%s", got)
	}
}
