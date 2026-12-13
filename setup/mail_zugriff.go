package main

// Skills → Mail und Kalender on a Mac: what macOS allows Brain Setup, and »Zugriff erlauben«, which
// has macOS ask now – while the user looks at the window, not in the middle of a chat. Both go
// through brain-mail (`brain-mail zugriff [--fragen]`), which runs its scripts as children of
// this app (apple_dienst_darwin.go): the same way, and the same permission, as every chat.

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

const mailSkill = "mail-kalender"

func (e *env) brainMailProgram() string {
	name := "brain-mail"
	if e.goos == "windows" {
		name += ".exe"
	}
	return filepath.Join(e.configDir(), mailSkill, "bin", name)
}

// mailAccessShown: the skill's page shows the card (macOS only: Outlook asks nothing of the kind).
func (e *env) mailAccessShown(id string) bool { return e.goos == "darwin" && id == mailSkill }

// mailAccessView: the answer for the window – one word each for Mail and the calendar, and what to do.
type mailAccessView struct {
	Mail     string `json:"mail"`
	Kalender string `json:"kalender"`
	// MailDaten: may this app read Mail's own data (Full Disk Access, apple_daten_darwin.go) –
	// erlaubt, nicht-erlaubt, fehlt, unbekannt; macOS has no question for it, only its settings
	MailDaten string `json:"mail_daten,omitempty"`
	Hinweis   string `json:"hinweis,omitempty"`
}

// fullDiskAccessSettings: System Settings → Privacy & Security → Full Disk Access.
const fullDiskAccessSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

// mailDataSettings: opens that page; the user switches »Brain Setup« on there. Without access an
// entry of an earlier build is forgotten first (apple_daten_darwin.go forgetMailData).
func (e *env) mailDataSettings() error {
	if e.mailDataState() == "nicht-erlaubt" {
		e.forgetMailData()
	}
	return openSettings(e, fullDiskAccessSettings)
}

// openSettings: opens a page of System Settings; replaced in tests.
var openSettings = func(e *env, address string) error { return e.openURL(address) }

// mailAccess: ask false only reads (Mail that is not open stays closed), ask true has macOS ask.
func (e *env) mailAccess(ask bool) (mailAccessView, error) {
	var v mailAccessView
	program := e.brainMailProgram()
	if !exists(program) {
		return v, errors.New("Mail und Kalender ist auf diesem Gerät noch nicht ganz eingerichtet. Bitte später noch einmal versuchen.")
	}
	args := []string{"zugriff", "--ausgabe", "-"}
	limit := 60 * time.Second
	if ask {
		args = append(args, "--fragen")
		limit = 200 * time.Second // macOS waits for the user's answer
	}
	// brain-mail runs only with a release (mail-kalender/brain-mail/freigabe.go): the window's is
	// for zugriff and pruefen alone, nothing of the mailbox.
	release, err := e.mailRelease("setup", limit)
	if err != nil {
		return v, errors.New("Mail und Kalender ist auf diesem Gerät noch nicht ganz eingerichtet. Bitte später noch einmal versuchen.")
	}
	out, _ := e.runEnv(limit, []string{mailReleaseEnv + "=" + release}, program, args...)
	var answer struct {
		OK       *bool  `json:"ok"`
		Mail     string `json:"mail"`
		Kalender string `json:"kalender"`
		Hinweis  string `json:"hinweis"`
		Fehler   string `json:"fehler"`
	}
	line := strings.TrimSpace(out)
	if i := strings.LastIndex(line, "\n{"); i >= 0 {
		line = line[i+1:]
	}
	if json.Unmarshal([]byte(line), &answer) != nil || answer.OK == nil {
		return v, errors.New("Der Zugriff ließ sich nicht prüfen. Bitte noch einmal versuchen.")
	}
	if !*answer.OK {
		return v, errors.New(answer.Fehler)
	}
	// the page itself is where »Zugriff erlauben« is: brain-mail's pointer to it is left out
	hint := strings.TrimSpace(strings.ReplaceAll(answer.Hinweis, "In Brain Agent unter Skills → Mail und Kalender »Zugriff erlauben« wählen.", ""))
	// tried in this process – the app whose Full Disk Access counts (never through brain-mail)
	return mailAccessView{Mail: answer.Mail, Kalender: answer.Kalender, MailDaten: e.mailDataState(), Hinweis: hint}, nil
}
