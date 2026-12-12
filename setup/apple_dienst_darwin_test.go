//go:build darwin

package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// shortBase: a Unix socket path has at most 104 bytes – t.TempDir() under /var/folders is too long.
func shortBase(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "bs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func fakeOsascript(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "osascript")
	put(t, fake, "#!/bin/sh\nscript=$(cat)\n[ \"$script\" = FAIL ] && { echo 'Not authorized (-1743)' >&2; exit 1; }\n[ \"$script\" = SLOW ] && { sleep 3; echo slow; exit 0; }\necho \"$*|$script\"\n")
	os.Chmod(fake, 0o755)
	old := osascriptPath
	osascriptPath = fake
	t.Cleanup(func() { osascriptPath = old })
}

func askSocket(t *testing.T, path string, req any) (appleAnswer, error) {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return appleAnswer{}, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return appleAnswer{}, err
	}
	var a appleAnswer
	err = json.NewDecoder(c).Decode(&a)
	return a, err
}

// The app takes brain-mail's scripts over its socket and runs them with osascript as its child.
func TestAppleDienstRunsScripts(t *testing.T) {
	fakeOsascript(t)
	e := &env{goos: "darwin", base: shortBase(t)}
	allowScripts(t, e)
	stop := e.serveAppleZugriff()
	sock := e.appleSocket()
	info, err := os.Stat(filepath.Dir(sock))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder of the socket: %v %v", info.Mode(), err)
	}
	a, err := askSocket(t, sock, appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "S", Args: []string{"1", "x y"}, Timeout: 10})
	if err != nil || a.Exit != 0 || strings.TrimSpace(a.Stdout) != "-l JavaScript - 1 x y|S" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, _ = askSocket(t, sock, appleRequest{Freigabe: testRelease, Language: "AppleScript", Script: "FAIL"}); a.Exit != 1 || !strings.Contains(a.Stderr, "-1743") {
		t.Fatalf("%+v", a)
	}
	if a, _ = askSocket(t, sock, appleRequest{Freigabe: testRelease, Language: "AppleScript", Script: "SLOW", Timeout: 1}); !a.TimedOut {
		t.Fatalf("time limit: %+v", a)
	}
	if a, _ = askSocket(t, sock, map[string]any{"language": "Python", "script": "S"}); a.Exit != 2 || a.Stdout != "" {
		t.Fatalf("a language other than JavaScript and AppleScript: %+v", a)
	}
	// a script without brain-mail's release (one the model wrote): not run (mail_freigabe.go)
	if a, _ = askSocket(t, sock, appleRequest{Language: "JavaScript", Script: "S"}); a.Exit != 5 || a.Stdout != "" || a.Stderr != mailReleaseOff {
		t.Fatalf("without the release: %+v", a)
	}
	if a, _ = askSocket(t, sock, appleRequest{Freigabe: "chat" + strings.TrimPrefix(testRelease, "setup"), Sitzung: "ses_1", Language: "JavaScript", Script: "S"}); a.Exit != 5 {
		t.Fatalf("a forged one: %+v", a)
	}
	// several chats at once: all are answered
	var wg sync.WaitGroup
	bad := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a, err := askSocket(t, sock, appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "P"}); err != nil || !strings.HasSuffix(strings.TrimSpace(a.Stdout), "|P") {
				bad <- a.Stdout
			}
		}()
	}
	wg.Wait()
	close(bad)
	for b := range bad {
		t.Fatalf("parallel: %q", b)
	}
	stop()
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatal("the socket stayed after stop")
	}
}

// brain-mail went away (closed the connection): the script ends with it.
func TestAppleDienstEndsScriptWhenAskerLeaves(t *testing.T) {
	fakeOsascript(t)
	e := &env{goos: "darwin", base: shortBase(t)}
	allowScripts(t, e)
	defer e.serveAppleZugriff()()
	slots := cap(make(chan struct{}, appleParallel))
	start := time.Now()
	// more SLOW requests than slots, all abandoned: the slots must come free at once
	for i := 0; i < slots+1; i++ {
		c, err := net.Dial("unix", e.appleSocket())
		if err != nil {
			t.Fatal(err)
		}
		json.NewEncoder(c).Encode(appleRequest{Freigabe: testRelease, Language: "AppleScript", Script: "SLOW", Timeout: 60})
		time.Sleep(100 * time.Millisecond)
		c.Close()
	}
	time.Sleep(200 * time.Millisecond)
	a, err := askSocket(t, e.appleSocket(), appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "S"})
	if err != nil || a.Exit != 0 || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("%+v %v after %v", a, err, time.Since(start))
	}
}

// After an update the new app makes its own socket; the old one, ending, leaves it alone.
func TestAppleDienstHandover(t *testing.T) {
	fakeOsascript(t)
	e := &env{goos: "darwin", base: shortBase(t)}
	allowScripts(t, e)
	stopOld := e.serveAppleZugriff()
	stopNew := e.serveAppleZugriff()
	defer stopNew()
	stopOld()
	if a, err := askSocket(t, e.appleSocket(), appleRequest{Freigabe: testRelease, Language: "JavaScript", Script: "S"}); err != nil || a.Exit != 0 {
		t.Fatalf("the new app's socket: %+v %v", a, err)
	}
}
