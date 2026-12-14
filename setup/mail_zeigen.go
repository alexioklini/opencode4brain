package main

// A mail or appointment clicked in Brain Agent – a link »brain-mail:mail/<id>« or
// »brain-mail:termin/<id>« in the chat (embed.js hands it over as any link, /api/link), or a cell
// of a view's column of type mail or termin (board.js → chat/source) – opens in the user's own
// program: brain-mail `mail zeigen` / `kalender zeigen` (mail-kalender/brain-mail/zeigen.go) with
// the window's release »fenster«. It only brings the item to the front; nothing is read out and the
// model learns nothing of the click.

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

const mailLinkScheme = "brain-mail:"

// mailItemID: what an id of brain-mail is made of – Outlook's hex EntryID, »a1.«/»g1.« + base64url,
// EventKit's »<uuid>:<uid>« (an external uid may carry @ . / + = and _).
var mailItemID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+=%-]*$`) // never »-…«: no option of brain-mail

// isMailLink: a link of brain-mail, as the chat and views write it.
func isMailLink(link string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(link)), mailLinkScheme)
}

// parseMailLink: »brain-mail:mail/<id>« → mail, id; »brain-mail:termin/<id>« (or kalender/) → kalender, id.
func parseMailLink(link string) (kind, id string, err error) {
	bad := errors.New("Dieser Link nennt keine Mail und keinen Termin.")
	rest := strings.TrimSpace(link)
	if !isMailLink(rest) {
		return "", "", bad
	}
	rest = strings.TrimLeft(rest[len(mailLinkScheme):], "/")
	what, id, ok := strings.Cut(rest, "/")
	if !ok {
		return "", "", bad
	}
	switch strings.ToLower(what) {
	case "mail":
		kind = "mail"
	case "termin", "kalender":
		kind = "kalender"
	default:
		return "", "", bad
	}
	if len(id) > 2048 || !mailItemID.MatchString(id) {
		return "", "", bad
	}
	if id = unescapeID(id); !mailItemID.MatchString(id) || strings.Contains(id, "%") && id != unescapeID(id) {
		return "", "", bad
	}
	return kind, id, nil
}

// unescapeID: a link may carry the id percent-encoded (a renderer or the model did it).
func unescapeID(id string) string {
	if !strings.Contains(id, "%") {
		return id
	}
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		if id[i] == '%' && i+2 < len(id) && isHex(id[i+1]) && isHex(id[i+2]) {
			b.WriteByte(unhex(id[i+1])<<4 | unhex(id[i+2]))
			i += 2
			continue
		}
		b.WriteByte(id[i])
	}
	return b.String()
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// showMailItem opens what a link names; the error is a sentence for the user.
var showMailItem = func(e *env, link string) error {
	kind, id, err := parseMailLink(link)
	if err != nil {
		return err
	}
	if !exists(e.brainMailProgram()) {
		return errors.New("Mail und Kalender ist auf diesem Gerät nicht installiert.")
	}
	limit := time.Minute
	release, err := e.mailRelease("fenster", limit)
	if err != nil {
		return errors.New("Mail und Kalender ist auf diesem Gerät noch nicht eingerichtet.")
	}
	allowForeground() // Brain Agent holds the foreground: Outlook may bring the item up (win-test, beta 145: it opened behind)
	out, _ := e.runEnv(limit, []string{mailReleaseEnv + "=" + release}, e.brainMailProgram(), kind, "zeigen", id, "--ausgabe", "-")
	data := lastJSON(out)
	if data == nil {
		return errors.New(map[string]string{"mail": "Die Mail ließ sich nicht öffnen.", "kalender": "Der Termin ließ sich nicht öffnen."}[kind])
	}
	if ok, _ := data["ok"].(bool); !ok {
		if msg, _ := data["fehler"].(string); msg != "" {
			return errors.New(msg)
		}
		return errors.New("Ließ sich nicht öffnen.")
	}
	return nil
}

// lastJSON: the JSON answer of brain-mail – the whole output, or its last line.
func lastJSON(out string) map[string]any {
	var data map[string]any
	text := strings.TrimSpace(out)
	if json.Unmarshal([]byte(text), &data) != nil {
		data = nil
		if i := strings.LastIndex(text, "\n{"); i >= 0 {
			_ = json.Unmarshal([]byte(text[i+1:]), &data)
		}
	}
	return data
}
