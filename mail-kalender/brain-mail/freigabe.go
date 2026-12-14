package main

// The release (»Freigabe«): brain-mail reads or drives nothing of mail or calendar unless the one
// who started it may. A copy of the program under another name, started by the model in a chat
// where the skill is off, is the same program and refuses the same way (the plugin's lock on the
// command text cannot see such a copy, src/postfach.js).
//
// BRAIN_MAIL_FREIGABE holds <kind>.<expiry, Unix seconds>.<HMAC-SHA256, hex> with the device's
// secret <config>/brain-mail.key (64 hex characters; the model's tools never read it: the lock on
// login data, src/zugang.js, keeps every *.key of the configuration folder). Kinds:
//
//	chat     set by the plugin opencode4brain in opencode's `shell` `create.before` for the shell
//	         commands of a chat while the skill mail-kalender takes part in it (the same rule as
//	         its lock: session rules, then opencode.json). Signed over the chat's session id, which
//	         opencode puts into OPENCODE_SESSION_ID of the same command: a token seen in one chat
//	         is nothing in another.
//	setup    brain-setup for the window's »Zugriff erlauben« (setup/mail_zugriff.go): zugriff and
//	         pruefen only, nothing of the mailbox.
//	abnahme  the acceptance's preparation (abnahme/mail-kalender): only while the test fence is on
//	         (sperre.go), so only the invented data.
//	fenster  the window's approval of a draft (terminal, desktop app, Brain Agent: the plugin's
//	         dialog, src/core.js mailOutbox, setup/mail_ausgang.go): the commands of the outbox
//	         only – and `ausgang senden` only with it, never with a chat's release. Signed without
//	         a subject; the model never has one (it cannot read the secret). Also a click on a mail
//	         or appointment in Brain Agent's window (setup/mail_zeigen.go): `mail zeigen`,
//	         `kalender zeigen` – they only bring the item to the front in the user's program.
//
// A token lives at most freigabeMax; the plugin gives each command a fresh one of five minutes.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	freigabeEnv = "BRAIN_MAIL_FREIGABE"
	freigabeMax = 15 * time.Minute
	// the plugin's sentence (src/postfach.js POST_SKILL_OFF), word for word
	// a waiting draft is sent by the user in the window (ausgang.go), not by a command of the model
	approveOnly = "Gesendet wird ein wartender Entwurf nur vom Nutzer im Fenster (Senden). Nicht noch einmal versuchen."
	freigabeAus = "Mail und Kalender ist in diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten (Skills → Mail und Kalender)."
)

func freigabeKeyPath(c Config) string { return filepath.Join(c.Dir, "brain-mail.key") }

// freigabeKey: the secret, nil when there is none or it is not one.
func freigabeKey(c Config) []byte {
	data, err := os.ReadFile(freigabeKeyPath(c))
	if err != nil {
		return nil
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) < 32 {
		return nil
	}
	return key
}

// freigabeMAC: the signature of kind, subject (the session id of a chat, else "") and expiry.
func freigabeMAC(key []byte, kind, subject string, expiry int64) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("brain-mail-freigabe\n" + kind + "\n" + subject + "\n" + strconv.FormatInt(expiry, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// freigabeKind: the kind of a valid token for this process, "" when there is none.
func freigabeKind(c Config, getenv func(string) string, at time.Time) string {
	parts := strings.Split(strings.TrimSpace(getenv(freigabeEnv)), ".")
	if len(parts) != 3 {
		return ""
	}
	kind := parts[0]
	expiry, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return ""
	}
	until := time.Unix(expiry, 0)
	if !at.Before(until) || until.Sub(at) > freigabeMax {
		return ""
	}
	subject := ""
	switch kind {
	case "chat":
		subject = strings.TrimSpace(getenv("OPENCODE_SESSION_ID"))
		if subject == "" {
			return ""
		}
	case "setup", "abnahme", "fenster":
	default:
		return ""
	}
	key := freigabeKey(c)
	if key == nil {
		return ""
	}
	if !hmac.Equal([]byte(freigabeMAC(key, kind, subject, expiry)), []byte(strings.ToLower(parts[2]))) {
		return ""
	}
	return kind
}

// checkFreigabe: nil when the command may run, else the plugin's sentence (exit code 5).
func checkFreigabe(c Config, command string, getenv func(string) string, at time.Time) error {
	// Sending what waits in the outbox is the user's click in the window, never the model's call.
	approve := strings.HasPrefix(command, "ausgang senden")
	outbox := command == "ausgang" || strings.HasPrefix(command, "ausgang ")
	shows := strings.HasPrefix(command, "mail zeigen ") || strings.HasPrefix(command, "kalender zeigen ")
	switch freigabeKind(c, getenv, at) {
	case "chat":
		if approve {
			return fail("nicht-moeglich", "%s", approveOnly)
		}
		return nil
	case "fenster":
		if outbox || shows {
			return nil
		}
	case "setup":
		if command == "zugriff" || command == "pruefen" {
			return nil
		}
	case "abnahme":
		if loadFence(c) != nil && !approve {
			return nil
		}
	}
	if approve {
		return fail("nicht-moeglich", "%s", approveOnly)
	}
	return fail("ausgeschaltet", "%s", freigabeAus)
}
