//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// apple-zugriff runs the script of the request with osascript and writes its outcome; a request
// that is not this user's own (a folder others can write to) is refused.
func TestAppleZugriffRunsTheRequest(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	fake := filepath.Join(dir, "osascript")
	// the fake osascript: echoes its arguments and stdin, fails on a script »FAIL«
	put(t, fake, "#!/bin/sh\nscript=$(cat)\n[ \"$script\" = FAIL ] && { echo 'Not authorized (-1743)' >&2; exit 1; }\n[ \"$script\" = SLOW ] && sleep 5\necho \"$*|$script\"\n")
	os.Chmod(fake, 0o755)
	old := osascriptPath
	osascriptPath = fake
	defer func() { osascriptPath = old }()
	cfg := t.TempDir()
	allowScripts(t, &env{configDirOverride: cfg})

	run := func(req appleRequest) (int, appleAnswer) {
		request, answer := filepath.Join(dir, "anfrage.json"), filepath.Join(dir, "antwort.json")
		data, _ := json.Marshal(req)
		os.WriteFile(request, data, 0o600)
		os.Remove(answer)
		var out bytes.Buffer
		e := &env{goos: "darwin", out: &out, configDirOverride: cfg}
		code := appleZugriffCommand(e, &options{flags: map[string][]string{}, values: []string{request, answer}})
		var a appleAnswer
		raw, _ := os.ReadFile(answer)
		json.Unmarshal(raw, &a)
		return code, a
	}
	code, a := run(appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "S", Args: []string{"1", "x y"}, Timeout: 10})
	if code != exitOK || a.Exit != 0 || strings.TrimSpace(a.Stdout) != "-l JavaScript - 1 x y|S" {
		t.Fatalf("%d %+v", code, a)
	}
	if _, a = run(appleRequest{Freigabe: testRelease, Language: "AppleScript", Script: "FAIL"}); a.Exit != 1 || !strings.Contains(a.Stderr, "-1743") {
		t.Fatalf("%+v", a)
	}
	if _, a = run(appleRequest{Freigabe: testRelease, Language: "AppleScript", Script: "SLOW", Timeout: 1}); !a.TimedOut {
		t.Fatalf("%+v", a)
	}
	// without brain-mail's release (mail_freigabe.go): the script does not run
	for _, bad := range []string{"", "setup.1.abc", "chat." + strings.SplitN(testRelease, ".", 2)[1]} {
		if code, a = run(appleRequest{Freigabe: bad, Language: "JavaScript", Script: "S"}); code != exitOK || a.Exit != 5 || a.Stdout != "" || a.Stderr != mailReleaseOff {
			t.Fatalf("release %q: %d %+v", bad, code, a)
		}
	}
	if code, _ = run(appleRequest{Freigabe: testRelease, Language: "Python", Script: "S"}); code != exitProblem {
		t.Fatal("a language other than JavaScript and AppleScript ran")
	}
	os.Chmod(dir, 0o777)
	if code, _ = run(appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "S"}); code != exitProblem {
		t.Fatal("a request in a folder others can write to ran")
	}
	os.Chmod(dir, 0o700)
	var out bytes.Buffer
	if appleZugriffCommand(&env{goos: "linux", out: &out}, &options{values: []string{"a", "b"}}) != exitProblem {
		t.Fatal("apple-zugriff outside macOS")
	}
}

// Skills → Mail und Kalender: the card only on a Mac; »Zugriff erlauben« runs brain-mail zugriff --fragen.
func TestMailAccessThroughBrainMail(t *testing.T) {
	e := capEnv(t)
	put(t, filepath.Join(e.skillsDir(), mailSkill, "SKILL.md"), "---\nname: mail-kalender\ndescription: x\n---\n")
	put(t, filepath.Join(e.skillsDir(), mailSkill, ".opencode-mail-kalender-version"), "1.0.3\n")
	e.goos = "linux"
	if s := skillByID(e.skillsView(nil), mailSkill); s == nil || s.Zugriff {
		t.Fatalf("%+v", s)
	}
	e.goos = "darwin"
	if s := skillByID(e.skillsView(nil), mailSkill); s == nil || !s.Zugriff {
		t.Fatalf("%+v", s)
	}
	wantErr(t, func() error { _, err := e.mailAccess(false); return err }(), "Mail und Kalender ist auf diesem Gerät noch nicht ganz eingerichtet. Bitte später noch einmal versuchen.")
	program := e.brainMailProgram()
	log := filepath.Join(t.TempDir(), "args")
	put(t, program, "#!/bin/sh\necho \"$* | $BRAIN_MAIL_FREIGABE\" > '"+log+"'\nif [ \"$3\" = --fragen ] || [ \"$4\" = --fragen ]; then\n"+
		"echo '{\"ok\":true,\"quelle\":\"apple\",\"noetig\":true,\"mail\":\"erlaubt\",\"kalender\":\"abgelehnt\",\"hinweis\":\"Kalender: macOS hat abgelehnt, ohne zu fragen. In Brain Agent unter Skills → Mail und Kalender »Zugriff erlauben« wählen.\"}'\n"+
		"else echo '{\"ok\":true,\"quelle\":\"apple\",\"noetig\":true,\"mail\":\"unbekannt\",\"kalender\":\"nicht-gefragt\"}'; fi\n")
	os.Chmod(program, 0o755)
	// Mail-Daten lesen: tried in this process, in the test's own home (no Mail there)
	mailDataWant := ""
	if runtime.GOOS == "darwin" {
		mailDataWant = "fehlt"
	}
	v, err := e.mailAccess(false)
	if err != nil || v.Mail != "unbekannt" || v.Kalender != "nicht-gefragt" || v.MailDaten != mailDataWant || strings.Contains(read(t, log), "--fragen") {
		t.Fatalf("%+v %v %q", v, err, read(t, log))
	}
	// with the window's release of brain-mail (mail_freigabe.go), not in this app's own environment
	if !regexp.MustCompile(`\| setup\.\d+\.[0-9a-f]{64}$`).MatchString(strings.TrimSpace(read(t, log))) || os.Getenv(mailReleaseEnv) != "" {
		t.Fatalf("release %q", read(t, log))
	}
	v, err = e.mailAccess(true)
	if err != nil || v.Kalender != "abgelehnt" || !strings.Contains(read(t, log), "--fragen") || v.Hinweis != "Kalender: macOS hat abgelehnt, ohne zu fragen." {
		t.Fatalf("%+v %v", v, err)
	}
	put(t, program, "#!/bin/sh\necho '{\"ok\":false,\"art\":\"keine-berechtigung\",\"fehler\":\"Der Zugriff auf Mail ist nicht erlaubt.\"}'\nexit 2\n")
	wantErr(t, func() error { _, err := e.mailAccess(true); return err }(), "Der Zugriff auf Mail ist nicht erlaubt.")
}
