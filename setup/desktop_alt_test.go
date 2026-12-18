package main

// opencode's old desktop app is removed again (desktop_alt.go) and Windows gets »Brain Agent«
// on the desktop and in the start menu (verknuepfung.go).

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const desktopPlist = `<plist><dict><key>CFBundleIdentifier</key><string>BUNDLE</string>` +
	`<key>CFBundleShortVersionString</key><string>VERSION</string></dict></plist>`

func (d *device) desktopApp(bundle, version string) {
	d.write(strings.NewReplacer("BUNDLE", bundle, "VERSION", version).Replace(desktopPlist), "Applications", desktopApp, "Contents", "Info.plist")
	d.write("#!/bin/sh\n", "Applications", desktopApp, "Contents", "MacOS", "OpenCode")
}

// The real steps of macOS on a device in a temporary folder: the app brain-setup installed goes,
// the chats stay; the next run has nothing to do; a manifest of before with its "desktop" part
// installs nothing any more.
func TestOldDesktopAppIsRemovedChatsStay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the steps of macOS")
	}
	d := newDevice(t)
	d.desktopApp("ai.opencode.desktop", "2.5.1")
	d.write(`{"id":"ses_1","title":"Kreditakte"}`, ".local", "share", "opencode", "storage", "session", "ses_1.json")
	d.write("{}", "Library", "Application Support", "ai.opencode.desktop", "settings.json")
	zipped := d.artifact("desktop-2.5.1.zip", desktopApp+"/Contents/Info.plist", strings.NewReplacer("BUNDLE", "ai.opencode.desktop", "VERSION", "2.5.1").Replace(desktopPlist))
	d.publish(1, fmt.Sprintf(`"desktop": {"version": "2.5.1", "policy": "exact", "files": {%q: %s}}, "config": {}`, platformKey(), zipped))

	d.expect(d.run("check"), exitDeviates)
	if !strings.Contains(d.out.String(), "Desktop-App 2.5.1 wird entfernt") || !exists(d.path("Applications", desktopApp)) {
		t.Fatalf("check:\n%s", d.out.String())
	}
	d.expect(d.run("apply"), exitOK)
	if exists(d.path("Applications", desktopApp)) || !strings.Contains(d.out.String(), "Desktop-App 2.5.1 entfernt (die Chats bleiben)") {
		t.Fatalf("not removed:\n%s", d.out.String())
	}
	if d.read(".local", "share", "opencode", "storage", "session", "ses_1.json") == "" ||
		d.read("Library", "Application Support", "ai.opencode.desktop", "settings.json") == "" {
		t.Fatal("the chats or the app's settings went with it")
	}
	if left, _ := filepath.Glob(d.path("Applications", ".brain-setup-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if !strings.Contains(d.read(".brain-setup", "log.txt"), "Desktop-App 2.5.1 entfernen: "+d.path("Applications", desktopApp)) {
		t.Errorf("not logged:\n%s", d.read(".brain-setup", "log.txt"))
	}
	// idempotent: nothing to do, nothing said
	d.expect(d.run("apply"), exitOK)
	if strings.Contains(d.out.String(), "Desktop-App") {
		t.Fatalf("second run:\n%s", d.out.String())
	}
}

// What is not brain-setup's stays: a newer app the user installed himself, an app on a device set
// up with --no-desktop, something else under the same name.
func TestDesktopAppThatIsNotOursStays(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the steps of macOS")
	}
	d := newDevice(t)
	d.publish(1, `"config": {}`)

	d.desktopApp("ai.opencode.desktop", "2.6.4")
	d.expect(d.run("apply"), exitOK)
	if !exists(d.path("Applications", desktopApp)) {
		t.Fatalf("a newer app was removed:\n%s", d.out.String())
	}

	d.desktopApp("com.example.other", "1.0.0")
	if code := d.run("apply"); code == exitOK || !exists(d.path("Applications", desktopApp)) ||
		!strings.Contains(d.out.String(), "ist nicht die Desktop-App von opencode") {
		t.Fatalf("another app under the name: exit %d\n%s", code, d.out.String())
	}

	d.desktopApp("ai.opencode.desktop", "2.5.1")
	no := false
	e, _ := newEnv()
	e.saveSettings(&settings{Sources: []string{d.source}, Channel: "stable", Desktop: &no})
	d.expect(d.run("apply"), exitOK)
	if !exists(d.path("Applications", desktopApp)) {
		t.Fatalf("removed on a device set up without it:\n%s", d.out.String())
	}
}

// fakeDesktop: the steps with stand-ins, as Windows would take them.
type fakeDesktop struct {
	there, open        bool
	version            string
	quitErr, removeErr error
	steps              []string
}

func (f *fakeDesktop) ops() *desktopRemoval {
	return &desktopRemoval{
		find: func() (oldDesktop, bool) {
			return oldDesktop{Version: f.version, Place: `C:\Users\a\AppData\Local\Programs\OpenCode\OpenCode.exe`}, f.there
		},
		running: func(oldDesktop) bool { return f.open },
		quit: func(oldDesktop) error {
			f.steps = append(f.steps, "quit")
			if f.quitErr == nil {
				f.open = false
			}
			return f.quitErr
		},
		remove: func(oldDesktop) error {
			f.steps = append(f.steps, "remove")
			if f.removeErr == nil {
				f.there = false
			}
			return f.removeErr
		},
		tidy: func(oldDesktop) []string {
			f.steps = append(f.steps, "tidy")
			return []string{`C:\Users\a\Desktop\OpenCode.lnk`, "Autostart »OpenCode«"}
		},
	}
}

func fakeRunner(goos string) (*runner, *bytes.Buffer) {
	var log bytes.Buffer
	e := &env{goos: goos, out: &bytes.Buffer{}, log: &log, now: time.Now, base: `C:\Users\a\.brain-setup`, home: `C:\Users\a`}
	return &runner{e: e, set: &settings{}, st: &state{}}, &log
}

func TestOldDesktopRemovalSteps(t *testing.T) {
	// open: ended first, then removed and tidied; every step logged
	r, log := fakeRunner("windows")
	f := &fakeDesktop{there: true, open: true, version: "2.5.1"}
	r.e.desktopOps = f.ops()
	r.removeOldDesktop()
	if strings.Join(f.steps, ",") != "quit,remove,tidy" || len(r.done) != 1 || len(r.deferred)+len(r.problems) != 0 {
		t.Fatalf("steps %v, done %v, deferred %v, problems %v", f.steps, r.done, r.deferred, r.problems)
	}
	if !strings.Contains(log.String(), `Desktop-App: C:\Users\a\Desktop\OpenCode.lnk entfernt`) || !strings.Contains(log.String(), "Autostart »OpenCode« entfernt") {
		t.Errorf("log:\n%s", log.String())
	}

	// does not end: left for a later run, nothing removed, no problem (the run's CLI stays)
	r, _ = fakeRunner("windows")
	f = &fakeDesktop{there: true, open: true, version: "2.5.1", quitErr: errors.New("die Desktop-App lässt sich nicht beenden")}
	r.e.desktopOps = f.ops()
	r.removeOldDesktop()
	if strings.Join(f.steps, ",") != "quit" || len(r.deferred) != 1 || len(r.problems) != 0 {
		t.Fatalf("steps %v, deferred %v, problems %v", f.steps, r.deferred, r.problems)
	}

	// the uninstaller fails: left for a later run
	r, _ = fakeRunner("windows")
	f = &fakeDesktop{there: true, version: "2.5.1", removeErr: errors.New("kein Deinstallationseintrag")}
	r.e.desktopOps = f.ops()
	r.removeOldDesktop()
	if len(r.deferred) != 1 || !strings.Contains(r.deferred[0], "kein Deinstallationseintrag") || len(r.problems) != 0 || len(r.done) != 0 {
		t.Fatalf("deferred %v, problems %v, done %v", r.deferred, r.problems, r.done)
	}

	// a check only tells; nothing there: nothing at all; a newer one or --no-desktop: left alone
	for _, c := range []struct {
		name    string
		f       *fakeDesktop
		dry, no bool
		want    string
	}{
		{"check", &fakeDesktop{there: true, version: "2.5.1"}, true, false, "deviation"},
		{"missing", &fakeDesktop{version: "2.5.1"}, false, false, ""},
		{"newer", &fakeDesktop{there: true, version: "2.6.4"}, false, false, ""},
		{"no-desktop", &fakeDesktop{there: true, version: "2.5.1"}, false, true, ""},
	} {
		r, _ := fakeRunner("windows")
		r.dry = c.dry
		if c.no {
			no := false
			r.set.Desktop = &no
		}
		r.e.desktopOps = c.f.ops()
		r.removeOldDesktop()
		got := ""
		if len(r.deviations) > 0 {
			got = "deviation"
		}
		if got != c.want || len(c.f.steps) != 0 || len(r.done)+len(r.deferred)+len(r.problems) != 0 {
			t.Errorf("%s: %q, steps %v, done %v, deferred %v, problems %v", c.name, got, c.f.steps, r.done, r.deferred, r.problems)
		}
	}
}

func TestUninstallCommandLines(t *testing.T) {
	for _, c := range []struct{ quiet, normal, exe, args string }{
		{``, `"C:\Users\a\AppData\Local\Programs\OpenCode\Uninstall OpenCode.exe" /currentuser`, `C:\Users\a\AppData\Local\Programs\OpenCode\Uninstall OpenCode.exe`, "/currentuser /S"},
		{`"C:\P\OpenCode\Uninstall OpenCode.exe" /currentuser /S`, `"C:\P\OpenCode\Uninstall OpenCode.exe" /currentuser`, `C:\P\OpenCode\Uninstall OpenCode.exe`, "/currentuser /S"},
		{``, `C:\P\OpenCode\Uninstall OpenCode.exe /allusers`, `C:\P\OpenCode\Uninstall OpenCode.exe`, "/allusers /S"},
		{``, `"C:\P\x.exe" /S`, `C:\P\x.exe`, "/S"},
	} {
		exe, args, err := quietUninstall(c.quiet, c.normal)
		if err != nil || exe != c.exe || strings.Join(args, " ") != c.args {
			t.Errorf("%q / %q: %q %q %v", c.quiet, c.normal, exe, args, err)
		}
	}
	if _, _, err := quietUninstall("", ""); err == nil {
		t.Error("no uninstaller must be an error")
	}
	if !insideDir(`C:\Users\A\AppData\Local\Programs\OpenCode\OpenCode.exe`, `c:\users\a\appdata\local\programs\opencode`) ||
		insideDir(`C:\Users\a\.opencode\bin\opencode.exe`, `C:\Users\a\AppData\Local\Programs\OpenCode`) ||
		insideDir(`C:\P\OpenCode2\x.exe`, `C:\P\OpenCode`) {
		t.Error("insideDir")
	}
}

// fakeLinks: .lnk files in memory.
type fakeLinks struct {
	files            map[string]shortcut
	desktop, program string
	writes           int
	fail             error
}

func (f *fakeLinks) ops() *shortcutOps {
	return &shortcutOps{
		places: func() (string, string, error) { return f.desktop, f.program, nil },
		read: func(paths ...string) map[string]shortcut {
			out := map[string]shortcut{}
			for _, p := range paths {
				if s, ok := f.files[p]; ok {
					out[p] = s
				}
			}
			return out
		},
		write: func(p string, s shortcut) error {
			if f.fail != nil {
				return f.fail
			}
			f.writes++
			f.files[p] = s
			return nil
		},
	}
}

func TestBrainAgentShortcuts(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "brain-setup-app.exe")
	os.WriteFile(app, []byte("MZ"), 0o755)
	f := &fakeLinks{files: map[string]shortcut{}, desktop: `C:\Users\a\OneDrive\Desktop`, program: `C:\Users\a\AppData\Roaming\Microsoft\Windows\Start Menu\Programs`}
	menu, desk := filepath.Join(f.program, shortcutName), filepath.Join(f.desktop, shortcutName)
	st := &state{}
	run := func(dry bool) *runner {
		r, _ := fakeRunner("windows")
		r.e.base, r.st, r.dry = base, st, dry
		r.e.shortcutOps = f.ops()
		r.ensureShortcuts()
		return r
	}

	// a check changes nothing and reports nothing
	if r := run(true); f.writes != 0 || len(r.deviations) != 0 {
		t.Fatalf("check: %d writes, %v", f.writes, r.deviations)
	}
	// first run: both, pointing at the window's program, its icon and folder
	r := run(false)
	want := shortcut{Target: app, Dir: base, Icon: app + ",0", Description: "Brain Agent"}
	if f.files[menu] != want || f.files[desk] != want || len(r.done) != 2 || st.DesktopShortcut != desk {
		t.Fatalf("first run: %+v, done %v, state %q", f.files, r.done, st.DesktopShortcut)
	}
	// nothing changed: nothing written, nothing said (also with another spelling of the same path)
	f.files[menu] = shortcut{Target: strings.ToUpper(app), Dir: base, Icon: app + ", 0", Description: "Brain Agent"}
	if r := run(false); f.writes != 2 || len(r.done) != 0 {
		t.Fatalf("second run: %d writes, done %v", f.writes, r.done)
	}
	// pointing elsewhere (an older place of the program): made right
	f.files[desk] = shortcut{Target: `C:\alt\brain-setup-app.exe`, Dir: `C:\alt`, Icon: `C:\alt\brain-setup-app.exe,0`}
	if r := run(false); f.files[desk] != want || len(r.done) != 1 || !strings.Contains(r.done[0], "auf dem Desktop erneuert") {
		t.Fatalf("moved: %+v, done %v", f.files[desk], r.done)
	}
	// deleted by the user: the desktop one stays deleted, the start menu one comes back
	delete(f.files, desk)
	delete(f.files, menu)
	if r := run(false); f.files[menu] != want || len(r.done) != 1 {
		t.Fatalf("deleted: %+v, done %v", f.files, r.done)
	}
	if _, there := f.files[desk]; there {
		t.Fatal("the desktop shortcut the user deleted came back")
	}
	// cannot be written: a note, no problem of the run
	delete(f.files, menu)
	f.fail = errors.New("Zugriff verweigert")
	if r := run(false); len(r.problems)+len(r.deferred)+len(r.done) != 0 {
		t.Fatalf("failure: problems %v, deferred %v, done %v", r.problems, r.deferred, r.done)
	}
	// not on macOS; not without the window's program
	f.fail = nil
	r, _ = fakeRunner("darwin")
	r.e.base, r.st, r.e.shortcutOps = base, &state{}, f.ops()
	r.ensureShortcuts()
	os.Remove(app)
	run(false)
	if _, there := f.files[menu]; there {
		t.Fatal("made without the program, or on macOS")
	}
}

func TestSplitIconLocation(t *testing.T) {
	for in, want := range map[string]string{`C:\a b\x.exe,0`: `C:\a b\x.exe|0`, `C:\x.exe,12`: `C:\x.exe|12`, `C:\x.exe`: `C:\x.exe|0`} {
		p, n := splitIconLocation(in)
		if fmt.Sprintf("%s|%d", p, n) != want {
			t.Errorf("%q: %s|%d", in, p, n)
		}
	}
}
