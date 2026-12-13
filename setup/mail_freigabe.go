package main

// brain-mail's release (mail-kalender/brain-mail/freigabe.go): brain-mail reads or drives nothing
// of mail or calendar without a token in BRAIN_MAIL_FREIGABE, signed with the device's secret
// <config>/brain-mail.key. The plugin opencode4brain gives one to the shell commands of a chat
// while the skill is on there (src/postfach.js); this app makes its own of the kind »setup« for
// the window's »Zugriff erlauben« (mail_zugriff.go) – brain-mail lets it do zugriff and pruefen,
// nothing of the mailbox. The token goes into the environment of that one call only.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	mailReleaseEnv = "BRAIN_MAIL_FREIGABE"
	mailReleaseKey = "brain-mail.key"
	mailReleaseMax = 15 * time.Minute // brain-mail takes none that lives longer
)

// mailReleaseSecret: the secret, made when there is none (64 hex characters, only for this user).
func (e *env) mailReleaseSecret() ([]byte, error) {
	file := filepath.Join(e.configDir(), mailReleaseKey)
	read := func() ([]byte, error) {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		key, err := hex.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(key) < 32 {
			return nil, errors.New("brain-mail.key ist unbrauchbar")
		}
		return key, nil
	}
	if key, err := read(); err == nil {
		return key, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	// O_EXCL: the plugin may make it at the same moment; then its secret holds
	if f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		_, werr := f.WriteString(hex.EncodeToString(fresh) + "\n")
		cerr := f.Close()
		if werr != nil || cerr != nil {
			os.Remove(file)
			return nil, errors.New("brain-mail.key ließ sich nicht schreiben")
		}
	}
	return read()
}

// mailRelease: a token of `kind` (setup) that lives as long as the call may take, at most mailReleaseMax.
func (e *env) mailRelease(kind string, life time.Duration) (string, error) {
	key, err := e.mailReleaseSecret()
	if err != nil {
		return "", err
	}
	if life <= 0 || life > mailReleaseMax {
		life = mailReleaseMax
	}
	expiry := time.Now().Add(life).Unix()
	return kind + "." + strconv.FormatInt(expiry, 10) + "." + mailReleaseMAC(key, kind, expiry), nil
}

// mailReleaseMAC: as brain-mail's freigabeMAC, without a session (only a chat's token has one).
func mailReleaseMAC(key []byte, kind string, expiry int64) string {
	return mailReleaseMACFor(key, kind, "", expiry)
}

func mailReleaseMACFor(key []byte, kind, subject string, expiry int64) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("brain-mail-freigabe\n" + kind + "\n" + subject + "\n" + strconv.FormatInt(expiry, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// mailReleaseOff: brain-mail's sentence when there is no release (freigabe.go freigabeAus).
const mailReleaseOff = "Mail und Kalender ist in diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten (Skills → Mail und Kalender)."

// mailReleaseValid: the token of a script that comes to this app for Mail or Calendar (the
// resident service and apple-zugriff): brain-mail sends the one it was started with and the
// chat's session id. Kinds as brain-mail takes them: chat (over the session), setup, fenster, abnahme
// (only while the test fence is on). Without it, a process of this user – a script the model
// wrote – could have this app run its own script with the access macOS gave »Brain Setup«.
func (e *env) mailReleaseValid(token, session string) bool {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return false
	}
	expiry, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	until := time.Unix(expiry, 0)
	if !now.Before(until) || until.Sub(now) > mailReleaseMax {
		return false
	}
	subject := ""
	switch parts[0] {
	case "chat":
		if subject = strings.TrimSpace(session); subject == "" {
			return false
		}
	case "setup":
	case "fenster": // the approval of a waiting draft in a window (mail_ausgang.go, core.js mailWindowToken)
	case "abnahme":
		if _, err := os.Stat(filepath.Join(e.configDir(), mailSkill, "abnahme.json")); err != nil {
			return false
		}
	default:
		return false
	}
	file := filepath.Join(e.configDir(), mailReleaseKey)
	data, err := os.ReadFile(file)
	if err != nil {
		return false // never made here: a token without the secret is none
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) < 32 {
		return false
	}
	return hmac.Equal([]byte(mailReleaseMACFor(key, parts[0], subject, expiry)), []byte(strings.ToLower(parts[2])))
}
