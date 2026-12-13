package main

// Attachments, both ways.
//
// Outgoing (mail neu/antworten/weiterleiten, kalender neu/aendern: »Anhang: <path>« in the file):
// at most maxAttachments files and maxAttachBytes together. Each is kept with its size and SHA-256:
// what the user approves is what is sent – a file changed after that is refused (attachUnchanged).
// A file goes along at once (allow-listed recipients) only when it lies in a folder of this chat;
// those come signed from the plugin in BRAIN_MAIL_ORDNER (chatFolders: the model cannot widen them,
// it does not know brain-mail.key). A file elsewhere, or one of brain-mail's own results (the
// content of other mails, saved attachments), makes the draft wait for the user, with the reason
// shown next to the file (Datei.Pruefen).
//
// Incoming (mail anhang, kalender anhang): saved into brain-mail's own folder <results>/anhaenge/…,
// never into a folder of the chat: read back, a file there is outside data and gets the full PII
// check (src/core.js piiCollect, PII_MAIL_RESULTS); a saved attachment in the chat's folder for
// results would count as the chat's own result and be searched for known values only.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	maxAttachments = 10
	maxAttachBytes = 25 << 20 // all own attachments of one mail or appointment together
	maxSaveBytes   = 50 << 20 // one attachment saved from a mail or appointment
	folderEnv      = "BRAIN_MAIL_ORDNER"

	pruefenAusserhalb = "ausserhalb"
	pruefenErgebnisse = "ergebnisse"

	whyAttachOutside = "Ein Anhang liegt nicht in den Ordnern dieses Chats."
	whyAttachResults = "Ein Anhang stammt aus den Ergebnissen von Mail und Kalender (Inhalt anderer Mails)."
)

// attachFile: one file to attach, with its real path, size and content hash.
func attachFile(p string) (Datei, error) {
	abs, _ := filepath.Abs(p)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return Datei{}, fail("eingabe", "Den Anhang %s gibt es nicht.", p)
	}
	if info.Size() > maxAttachBytes {
		return Datei{}, fail("eingabe", "Der Anhang %s ist größer als %d MB.", filepath.Base(p), maxAttachBytes>>20)
	}
	sum, err := fileSha(abs)
	if err != nil {
		return Datei{}, fail("eingabe", "Der Anhang %s lässt sich nicht lesen.", filepath.Base(p))
	}
	return Datei{Pfad: abs, Name: filepath.Base(abs), Groesse: info.Size(), Sha256: sum}, nil
}

func attachLimits(list []Datei) error {
	if len(list) > maxAttachments {
		return fail("eingabe", "Höchstens %d Anhänge, nicht %d.", maxAttachments, len(list))
	}
	var total int64
	for _, f := range list {
		total += f.Groesse
	}
	if total > maxAttachBytes {
		return fail("eingabe", "Die Anhänge sind zusammen größer als %d MB.", maxAttachBytes>>20)
	}
	return nil
}

func fileSha(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// folderToken: BRAIN_MAIL_ORDNER as the plugin makes it (src/postfach.js postFolderToken):
// <expiry>.<HMAC>.<base64url of the JSON list of folders>, signed over the chat's session.
func folderToken(key []byte, session string, folders []string, expiry int64) string {
	list, _ := json.Marshal(folders)
	b64 := base64.RawURLEncoding.EncodeToString(list)
	return strconv.FormatInt(expiry, 10) + "." + freigabeMAC(key, "ordner", session+"\n"+b64, expiry) + "." + b64
}

// chatFolders: the folders of this chat, nil when the plugin gave none or not validly.
func chatFolders(c Config) []string {
	parts := strings.SplitN(strings.TrimSpace(os.Getenv(folderEnv)), ".", 3)
	session := strings.TrimSpace(os.Getenv("OPENCODE_SESSION_ID"))
	key := freigabeKey(c)
	if len(parts) != 3 || session == "" || key == nil {
		return nil
	}
	expiry, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	until := time.Unix(expiry, 0)
	if !now().Before(until) || until.Sub(now()) > freigabeMax {
		return nil
	}
	if !hmac.Equal([]byte(freigabeMAC(key, "ordner", session+"\n"+parts[2], expiry)), []byte(strings.ToLower(parts[1]))) {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[2])
	var list []string
	if err != nil || json.Unmarshal(data, &list) != nil {
		return nil
	}
	out := []string{}
	for _, f := range list {
		if f = strings.TrimSpace(f); f != "" && filepath.IsAbs(f) {
			out = append(out, realDir(f))
		}
	}
	return out
}

func realDir(p string) string {
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// inside: p lies in root (or is it).
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// classifyAttachments: why each own attachment needs the user's look. A file the draft had
// before with the same content keeps its reason (a change in the window has no chat folders).
func classifyAttachments(o *Outgoing, roots []string, results string, before []Datei) {
	results = realDir(results)
	for i := range o.Anhaenge {
		f := &o.Anhaenge[i]
		f.Pruefen = ""
		kept := false
		for _, b := range before {
			if b.Pfad == f.Pfad && b.Sha256 == f.Sha256 {
				f.Pruefen, kept = b.Pruefen, true
				break
			}
		}
		if kept {
			continue
		}
		if inside(results, f.Pfad) {
			f.Pruefen = pruefenErgebnisse
			continue
		}
		in := false
		for _, r := range roots {
			if inside(r, f.Pfad) {
				in = true
				break
			}
		}
		if !in {
			f.Pruefen = pruefenAusserhalb
		}
	}
}

// attachReason: the reason a draft waits because of its attachments, "" when none does.
func attachReason(o Outgoing) string {
	why := ""
	for _, f := range o.Anhaenge {
		switch f.Pruefen {
		case pruefenErgebnisse:
			return whyAttachResults
		case pruefenAusserhalb:
			why = whyAttachOutside
		}
	}
	return why
}

// attachUnchanged: every own attachment is still what was approved.
func attachUnchanged(o Outgoing) error {
	for _, f := range o.Anhaenge {
		sum, err := fileSha(f.Pfad)
		if err != nil {
			return fail("eingabe", "Den Anhang %s gibt es nicht mehr.", f.Name)
		}
		if f.Sha256 != "" && sum != f.Sha256 {
			return fail("eingabe", "Der Anhang %s hat sich seit dem Entwurf geändert – bitte noch einmal ansehen.", f.Name)
		}
	}
	return nil
}

// forwardOriginals: the attachments of the mail forwarded (they go along) and those taken away.
func forwardOriginals(o *Outgoing, src Source) error {
	if o.Art != artMailWeiterleiten {
		if len(o.OhneOriginal) > 0 {
			return fail("eingabe", "»Ohne-Anhang« gibt es nur beim Weiterleiten.")
		}
		return nil
	}
	m, err := src.ReadMail(o.Bezug, 200)
	if err != nil {
		return err
	}
	o.Originale = nil
	for _, a := range m.Anhaenge {
		o.Originale = append(o.Originale, Datei{Name: a.Name, Groesse: a.Groesse})
	}
	for _, name := range o.OhneOriginal {
		found := false
		for _, a := range o.Originale {
			if strings.EqualFold(a.Name, name) {
				found = true
			}
		}
		if !found {
			return fail("eingabe", "Die weitergeleitete Mail hat keinen Anhang »%s«.", name)
		}
	}
	return nil
}

// saveDir: a new folder for one saved attachment in brain-mail's own folder.
func saveDir(w writer) (string, error) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	dir := filepath.Join(w.dir, "anhaenge", now().Format("20060102")+"-"+hex.EncodeToString(b))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", failWith(err, "fehler", "Der Ordner für Anhänge lässt sich nicht anlegen.")
	}
	return dir, nil
}

// saveAttachment: `mail anhang` and `kalender anhang` – into brain-mail's own folder, at most maxSaveBytes.
func saveAttachment(src Source, w writer, id string, nr int) (map[string]any, error) {
	if m, err := src.ReadMail(id, 200); err == nil {
		if nr > len(m.Anhaenge) {
			return nil, fail("nicht-gefunden", "Hier gibt es %d Anhänge, keinen Nr. %d.", len(m.Anhaenge), nr)
		}
		if g := m.Anhaenge[nr-1].Groesse; g > maxSaveBytes {
			return nil, fail("nicht-moeglich", "Der Anhang ist größer als %d MB und wird nicht gespeichert.", maxSaveBytes>>20)
		}
	}
	dir, err := saveDir(w)
	if err != nil {
		return nil, err
	}
	path, err := src.SaveAttachment(id, nr, dir)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fail("fehler", "Der Anhang wurde nicht gespeichert.")
	}
	if info.Size() > maxSaveBytes {
		os.RemoveAll(dir)
		return nil, fail("nicht-moeglich", "Der Anhang ist größer als %d MB und wird nicht gespeichert.", maxSaveBytes>>20)
	}
	return map[string]any{"ok": true, "datei": slashes(path), "anhang": true, "name": filepath.Base(path), "groesse": info.Size(),
		"art": attachKind(path)}, nil
}

// attachKind: how the model reads the file (the skill office-files for documents).
func attachKind(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "pdf"
	case ".docx", ".doc", ".rtf", ".odt":
		return "word"
	case ".xlsx", ".xlsm", ".xls", ".ods":
		return "excel"
	case ".pptx", ".ppt", ".odp":
		return "powerpoint"
	case ".csv", ".tsv", ".txt", ".md", ".json", ".xml", ".html", ".htm":
		return "text"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".tif", ".tiff", ".bmp":
		return "bild"
	case ".eml", ".msg":
		return "mail"
	case ".zip", ".7z", ".rar":
		return "archiv"
	}
	return "andere"
}

// eventAttachments: `kalender anhaenge <id>` – Outlook only (EventKit has no attachments).
func eventAttachments(src Source, id string) (MailMessage, error) {
	if err := eventAttachmentsPossible(src); err != nil {
		return MailMessage{}, err
	}
	m, err := src.ReadMail(id, 1) // an AppointmentItem or MeetingItem has the same Attachments
	if err != nil {
		return MailMessage{}, err
	}
	return MailMessage{ID: id, Betreff: m.Betreff, Anhaenge: m.Anhaenge}, nil
}

func eventAttachmentsPossible(src Source) error {
	switch src.Name() {
	case "outlook":
		return nil
	case "apple":
		return fail("nicht-moeglich", "Der Kalender auf dem Mac gibt Anhänge von Terminen nicht heraus.")
	}
	return fail("nicht-moeglich", "Anhänge von Terminen gibt es mit %s noch nicht – nur mit Outlook unter Windows.", sourceTitle(src.Name()))
}

func sizeText(n int64) string {
	if n >= 1<<20 {
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}
