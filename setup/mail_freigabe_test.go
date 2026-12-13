package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The secret is made once, only for this user, and the window's token is of the kind »setup«,
// signed as brain-mail checks it (mail-kalender/brain-mail/freigabe_test.go TestReleaseVector).
func TestMailReleaseForTheWindow(t *testing.T) {
	e := capEnv(t)
	token, err := e.mailRelease("setup", 200*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.configDir(), mailReleaseKey)
	data, err := os.ReadFile(file)
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{64}\n$`).Match(data) {
		t.Fatalf("secret %q %v", data, err)
	}
	if info, _ := os.Stat(file); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "setup" {
		t.Fatalf("token %s", token)
	}
	expiry, _ := strconv.ParseInt(parts[1], 10, 64)
	if expiry < time.Now().Add(190*time.Second).Unix() || expiry > time.Now().Add(mailReleaseMax).Unix() {
		t.Fatalf("expiry of %s", token)
	}
	if again, _ := e.mailRelease("setup", time.Hour); again == "" {
		t.Fatal("second token")
	} else if data2, _ := os.ReadFile(file); string(data2) != string(data) {
		t.Fatal("the secret was made again")
	}
	// the vector shared with brain-mail
	os.WriteFile(file, []byte("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n"), 0o600)
	key, _ := e.mailReleaseSecret()
	if hex.EncodeToString(key) != "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff" {
		t.Fatal("secret read")
	}
	if got := mailReleaseMAC(key, "setup", 1800000000); got != "4f3ee27c2b29775219e19c15e320a3348ca2604c3cb4e2ccb4c4446afe0ddf97" {
		t.Fatalf("vector %s", got)
	}
	// a broken secret is not replaced behind the plugin's back: no token
	os.WriteFile(file, []byte("kaputt"), 0o600)
	if _, err := e.mailRelease("setup", time.Minute); err == nil {
		t.Fatal("token with a broken secret")
	}
}

// testRelease: a valid »setup« token for the scripts of the Apple tests (allowScripts).
var testRelease string

// allowScripts: the device's secret in e's configuration folder (a fresh one if it has none) and
// a token for it in testRelease.
func allowScripts(t *testing.T, e *env) {
	t.Helper()
	if e.configDirOverride == "" {
		e.configDirOverride = t.TempDir()
	}
	token, err := e.mailRelease("setup", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	testRelease = token
}

// A script for Mail or Calendar that comes to this app: only with brain-mail's release.
func TestMailReleaseValidForScripts(t *testing.T) {
	e := capEnv(t)
	put(t, filepath.Join(e.configDir(), mailReleaseKey), "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n")
	key, _ := e.mailReleaseSecret()
	at := time.Now().Add(time.Minute).Unix()
	sign := func(kind, subject string, expiry int64) string {
		return kind + "." + strconv.FormatInt(expiry, 10) + "." + mailReleaseMACFor(key, kind, subject, expiry)
	}
	// the chat's own: over its session id (as brain-mail sends it)
	if !e.mailReleaseValid(sign("chat", "ses_1", at), "ses_1") || e.mailReleaseValid(sign("chat", "ses_1", at), "ses_2") || e.mailReleaseValid(sign("chat", "", at), "") {
		t.Fatal("chat")
	}
	if mailReleaseMACFor(key, "chat", "ses_vektor", 1800000000) != "c4ed80534123f577ee4eba103931074fd2634d15c338c71d181c79908a86f70c" {
		t.Fatal("vector shared with brain-mail and the plugin")
	}
	if !e.mailReleaseValid(sign("setup", "", at), "") {
		t.Fatal("setup")
	}
	// the window's approval of a waiting draft (mail_ausgang.go)
	if !e.mailReleaseValid(sign("fenster", "", at), "") || e.mailReleaseValid(sign("fenster", "ses_1", at), "ses_1") {
		t.Fatal("fenster")
	}
	// the acceptance's only while the fence is on
	if e.mailReleaseValid(sign("abnahme", "", at), "") {
		t.Fatal("abnahme without the fence")
	}
	put(t, filepath.Join(e.configDir(), mailSkill, "abnahme.json"), `{"ordner":"Brain-Abnahme","marke":"ABN-MK"}`)
	if !e.mailReleaseValid(sign("abnahme", "", at), "") {
		t.Fatal("abnahme with the fence")
	}
	for _, bad := range []string{"", "setup", sign("setup", "", time.Now().Add(-time.Second).Unix()), sign("setup", "", time.Now().Add(time.Hour).Unix()),
		sign("wer", "", at), sign("setup", "x", at)} {
		if e.mailReleaseValid(bad, "") {
			t.Fatalf("valid: %q", bad)
		}
	}
	os.Remove(filepath.Join(e.configDir(), mailReleaseKey))
	if e.mailReleaseValid(sign("setup", "", at), "") {
		t.Fatal("without the secret")
	}
}
