package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fakeApple(link string, files ...string) appleLookup {
	return appleLookup{
		resolve: func(string) (string, error) {
			if link == "" {
				return "", errors.New("no link")
			}
			return link, nil
		},
		exists: func(p string) bool {
			for _, f := range files {
				if p == f {
					return true
				}
			}
			return false
		},
	}
}

func TestAppleDeveloperTools(t *testing.T) {
	for _, c := range []struct {
		name  string
		l     appleLookup
		tools bool
	}{
		{"nothing (only Apple's stand-ins in /usr/bin)", fakeApple(""), false},
		{"Command Line Tools", fakeApple("", "/Library/Developer/CommandLineTools/usr/bin/git"), true},
		{"Xcode", fakeApple("", "/Applications/Xcode.app/Contents/Developer/usr/bin/git"), true},
		{"chosen with xcode-select", fakeApple("/Volumes/X/Xcode.app/Contents/Developer", "/Volumes/X/Xcode.app/Contents/Developer/usr/bin/git"), true},
		{"link to a folder that is gone", fakeApple("/Volumes/X/Xcode.app/Contents/Developer"), false},
	} {
		if got := appleDeveloperTools(c.l); got != c.tools {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestAppleServicePath(t *testing.T) {
	saved := appleLookups
	t.Cleanup(func() { appleLookups = saved })
	e := &env{home: t.TempDir(), goos: "darwin", out: io.Discard, log: io.Discard, now: time.Now}
	e.base = filepath.Join(e.home, ".brain-setup")

	appleLookups = fakeApple("")
	want := filepath.Join(e.base, "ohne-entwicklerwerkzeuge") + ":/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	if got := e.appleServicePath(); got != want {
		t.Fatalf("without tools: %q", got)
	}
	if !e.ownServicePath(want) || e.ownServicePath("/usr/bin:/bin") {
		t.Error("own PATH not told apart")
	}
	env := serviceEnvironmentFor("darwin", "", want)
	if !reflect.DeepEqual(env[len(env)-1], [2]string{"PATH", want}) {
		t.Errorf("service environment: %v", env)
	}
	e.goos = "windows"
	if got := e.appleServicePath(); got != "" {
		t.Errorf("Windows: %q", got)
	}
	e.goos = "darwin"
	appleLookups = fakeApple("", "/Library/Developer/CommandLineTools/usr/bin/git")
	if got := e.appleServicePath(); got != "" {
		t.Errorf("with tools: %q", got)
	}
}

// The stand-ins themselves: git and the others end with 127 and one line, python3 starts the
// shared Python – never Apple's /usr/bin/… (which would open the window).
func TestAppleStandIns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	saved := appleLookups
	t.Cleanup(func() { appleLookups = saved })
	appleLookups = fakeApple("")
	e := &env{home: t.TempDir(), goos: "darwin", out: io.Discard, log: io.Discard, now: time.Now}
	e.base = filepath.Join(e.home, ".brain-setup")
	e.configDirOverride = filepath.Join(e.home, "it's config") // a quote in the path

	r := &runner{e: e, dry: true, busyKnown: true}
	r.appleTools()
	if len(r.deviations) != 1 || !strings.Contains(r.deviations[0], "git") || exists(e.appleStandInDir()) {
		t.Fatalf("check: %v", r.deviations)
	}
	r = &runner{e: e, busyKnown: true}
	r.appleTools()
	if len(r.done) != 1 || len(r.problems) > 0 {
		t.Fatalf("write: %v %v", r.done, r.problems)
	}
	r = &runner{e: e, busyKnown: true}
	r.appleTools()
	if len(r.done)+len(r.deviations)+len(r.problems) > 0 {
		t.Errorf("again: %v %v %v", r.done, r.deviations, r.problems)
	}

	run := func(name string, args ...string) (string, int) {
		cmd := exec.Command(filepath.Join(e.appleStandInDir(), name), args...)
		cmd.Env = []string{"PATH=/nowhere"}
		out, err := cmd.CombinedOutput()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(out), code
	}
	for _, name := range appleStandIns {
		out, code := run(name, "status")
		if code != 127 || !strings.Contains(out, name+": auf diesem Mac nicht vorhanden") {
			t.Errorf("%s: %d %q", name, code, out)
		}
	}
	if out, code := run("python3", "-c", "x"); code != 127 || !strings.Contains(out, "Python ist noch nicht eingerichtet") {
		t.Errorf("python3 without python-env: %d %q", code, out)
	}
	// With the shared Python: that one, with the arguments as given.
	py := filepath.Join(e.configDir(), "python-env", "venv", "bin", "python")
	os.MkdirAll(filepath.Dir(py), 0o755)
	os.WriteFile(py, []byte("#!/bin/sh\necho \"shared $*\"\n"), 0o755)
	if out, code := run("python3", "-c", "print(1)"); code != 0 || strings.TrimSpace(out) != "shared -c print(1)" {
		t.Errorf("python3 with python-env: %d %q", code, out)
	}
	// A changed file is written anew.
	os.WriteFile(filepath.Join(e.appleStandInDir(), "git"), []byte("#!/bin/sh\n/usr/bin/git \"$@\"\n"), 0o755)
	if got := e.appleStandInsMissing(); !reflect.DeepEqual(got, []string{"git"}) {
		t.Errorf("changed: %v", got)
	}
}

// A whole run on a Mac without the developer tools: the stand-ins and the service's PATH; once the
// tools are there, the PATH goes again. A Mac with them never gets one (the other run tests).
func TestAppleServiceRun(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	d := setUp(t)
	appleLookups = fakeApple("")
	d.write("{}", "fake", "service")
	d.expect(d.run("check"), exitDeviates)
	if !strings.Contains(d.out.String(), "Stellvertreter für git") || !strings.Contains(d.out.String(), "PATH=") {
		t.Errorf("check: %s", d.out.String())
	}
	d.expect(d.run("apply"), exitOK)
	dir := d.path(".brain-setup", "ohne-entwicklerwerkzeuge")
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "service set env PATH "+dir+":/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin") || !strings.Contains(calls, "service restart") {
		t.Errorf("calls: %s", calls)
	}
	if !exists(filepath.Join(dir, "git")) || !exists(filepath.Join(dir, "python3")) {
		t.Error("stand-ins missing")
	}

	// The Command Line Tools were installed.
	appleLookups = fakeApple("", "/Library/Developer/CommandLineTools/usr/bin/git")
	os.Remove(d.path("fake", "calls"))
	d.expect(d.run("apply"), exitOK)
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "service unset env PATH") {
		t.Errorf("PATH not taken away: %s", calls)
	}
}
