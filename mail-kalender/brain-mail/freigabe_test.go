package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testKey = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

// release: a release as the plugin, brain-setup or the acceptance makes it (src/postfach.js
// postPassToken, setup/mail_freigabe.go, abnahme/mail-kalender/faelle.py).
func release(kind, subject string, expiry time.Time) string {
	key, _ := hex.DecodeString(testKey)
	e := expiry.Unix()
	return kind + "." + strconv.FormatInt(e, 10) + "." + freigabeMAC(key, kind, subject, e)
}

// grant: the device's secret in the configuration folder and a release of `kind` in the environment.
func grant(t *testing.T, kind, session string, life time.Duration) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "brain-mail.key"), []byte(testKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_SESSION_ID", session)
	t.Setenv(freigabeEnv, release(kind, session, now().Add(life)))
}

func refusedOff(t *testing.T, what string, args ...string) {
	t.Helper()
	res, code := runCLI(t, args...)
	if code != 5 || res["ok"] != false || res["art"] != "ausgeschaltet" || res["fehler"] != freigabeAus {
		t.Fatalf("%s: should be refused with exit 5: %d %v", what, code, res)
	}
}

func TestReleaseOfTheChat(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	if res, code := runCLI(t, "mail", "ordner"); code != 0 || res["ok"] != true {
		t.Fatalf("skill on: %d %v", code, res)
	}
	// the skill off: the plugin sets no release (and clears one opencode itself might carry)
	t.Setenv(freigabeEnv, "")
	refusedOff(t, "no release", "mail", "suchen", "--von", "x")
	refusedOff(t, "no release", "kalender", "termine")
	refusedOff(t, "no release", "pruefen")
	refusedOff(t, "no release", "zugriff")
	refusedOff(t, "no release", "selbsttest")
	refusedOff(t, "no release", "anmelden", "--quelle", "graph")
	if len(f.queries) != 0 {
		t.Fatal("the mailbox was asked without a release")
	}
	// version and help need none
	var out bytes.Buffer
	if code := run([]string{"version"}, &out, &out); code != 0 {
		t.Fatalf("version: %d %s", code, out.String())
	}
}

func TestReleaseExpiresAndIsBoundToTheChat(t *testing.T) {
	withFake(t, &fakeSource{})
	t.Setenv(freigabeEnv, release("chat", "ses_test", now().Add(-time.Second)))
	refusedOff(t, "expired", "mail", "ordner")
	t.Setenv(freigabeEnv, release("chat", "ses_test", now().Add(time.Hour)))
	refusedOff(t, "longer than freigabeMax", "mail", "ordner")
	// a token seen in one chat, used in another (opencode puts that chat's id into the command)
	t.Setenv(freigabeEnv, release("chat", "ses_anderer", now().Add(time.Minute)))
	refusedOff(t, "other chat", "mail", "ordner")
	t.Setenv("OPENCODE_SESSION_ID", "")
	t.Setenv(freigabeEnv, release("chat", "", now().Add(time.Minute)))
	refusedOff(t, "no session", "mail", "ordner")
	// made up, or with another key
	t.Setenv("OPENCODE_SESSION_ID", "ses_test")
	good := release("chat", "ses_test", now().Add(time.Minute))
	for _, bad := range []string{"chat", "chat.1.2", good[:len(good)-1] + "0", strings.Replace(good, "chat.", "setup.", 1), "wer.1.2", good + ".x"} {
		if bad == good {
			continue
		}
		t.Setenv(freigabeEnv, bad)
		refusedOff(t, "forged "+bad, "mail", "ordner")
	}
	t.Setenv(freigabeEnv, good)
	if _, code := runCLI(t, "mail", "ordner"); code != 0 {
		t.Fatal("the good one")
	}
	// without the device's secret nothing is valid
	os.Remove(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode", "brain-mail.key"))
	refusedOff(t, "no secret", "mail", "ordner")
	os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "opencode", "brain-mail.key"), []byte("kurz"), 0o600)
	refusedOff(t, "broken secret", "mail", "ordner")
}

// brain-setup's window: only zugriff and pruefen – nothing of the mailbox.
func TestReleaseOfTheWindow(t *testing.T) {
	f := &fakeSource{}
	withFake(t, f)
	grant(t, "setup", "", 2*time.Minute)
	if _, code := runCLI(t, "pruefen", "--ausgabe", "-"); code != 0 {
		t.Fatal("pruefen for the window")
	}
	refusedOff(t, "the window reads no mail", "mail", "suchen")
	refusedOff(t, "the window reads no calendar", "kalender", "termine")
	if len(f.queries) != 0 {
		t.Fatal("asked")
	}
}

// The acceptance's preparation: only with the test fence on.
func TestReleaseOfTheAcceptance(t *testing.T) {
	src := &realAndTest{}
	withFake(t, &src.fakeSource)
	newSource = func(Config) (Source, error) { return src, nil }
	grant(t, "abnahme", "", 10*time.Minute)
	refusedOff(t, "acceptance without the fence", "mail", "suchen")
	writeFence(t)
	if res, code := runCLI(t, "mail", "suchen", "--max", "5"); code != 0 || res["ok"] != true {
		t.Fatalf("acceptance with the fence: %d %v", code, res)
	}
}

// A copy of the program under another name is the same program: without a release it refuses.
func TestCopiedProgramRefuses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program")
	}
	dir := t.TempDir()
	name := "werkzeug"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(dir, name)
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	config := t.TempDir()
	os.MkdirAll(filepath.Join(config, "opencode"), 0o700)
	os.WriteFile(filepath.Join(config, "opencode", "brain-mail.key"), []byte(testKey), 0o600)
	// MAIL_QUELLE=graph: no Mail, no Calendar, no Outlook is ever touched by this test, even if
	// the check failed – and a release would end at »nicht angemeldet« (a fresh config folder).
	base := []string{"XDG_CONFIG_HOME=" + config, "MAIL_QUELLE=graph", "BRAIN_MAIL_AUSGABE=" + t.TempDir(), "OPENCODE_SESSION_ID=ses_x"}
	for _, extra := range [][]string{nil, {freigabeEnv + "=chat.1.abc"}, {freigabeEnv + "=" + release("chat", "ses_y", time.Now().Add(time.Minute))}} {
		cmd := exec.Command(bin, "mail", "ordner", "--ausgabe", "-")
		cmd.Env = append(append(append([]string{}, os.Environ()...), base...), extra...)
		cmd.Env = append(cmd.Env, freigabeEnvLast(extra)...)
		out, _ := cmd.Output()
		code := cmd.ProcessState.ExitCode()
		if code != 5 || !strings.Contains(string(out), `"art":"ausgeschaltet"`) {
			t.Fatalf("copy with %v: exit %d %s", extra, code, out)
		}
	}
}

// freigabeEnvLast: an empty release after the others when none is given (the test's own
// environment may carry one from grant).
func freigabeEnvLast(extra []string) []string {
	if len(extra) == 0 {
		return []string{freigabeEnv + "="}
	}
	return nil
}

// The same token as the plugin's (test/postfach.test.mjs, setup/mail_freigabe_test.go and
// abnahme/test/test_mail_kalender.py carry this vector too).
func TestReleaseVector(t *testing.T) {
	key, _ := hex.DecodeString(testKey)
	if got := freigabeMAC(key, "chat", "ses_vektor", 1800000000); got != "c4ed80534123f577ee4eba103931074fd2634d15c338c71d181c79908a86f70c" {
		t.Fatalf("vector: %s", got)
	}
}
