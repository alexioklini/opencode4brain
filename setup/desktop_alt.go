package main

// opencode's desktop app is no longer part of Brain Agent (0.36.0, opencode 2.6.4: people work in
// Brain Agent's window and, if they want, in the terminal). brain-setup installed it up to 0.35.x:
//
//   - macOS: OpenCode.app (bundle id ai.opencode.desktop) unpacked with ditto into /Applications,
//     or ~/Applications where /Applications was not writable;
//   - Windows: opencode's own installer run with /S – per user, an uninstall entry »OpenCode …«,
//     OpenCode.exe in %LOCALAPPDATA%\Programs\OpenCode, its shortcuts on the desktop and in the
//     start menu.
//
// The next run takes it off again (removeOldDesktop):
//
//   - only a version brain-setup brought (below 2.6.0, the last one shipped was 2.5.1): a newer
//     app the user installed himself stays;
//   - not on a device set up with --no-desktop: brain-setup never installed one there;
//   - an open app is ended first (its chats run in the background service and go on);
//   - Windows: the app's own uninstaller runs quietly (it also takes its shortcuts and its entry),
//     then what is left of shortcuts, autostart and the opencode:// link is tidied away;
//     macOS: the bundle goes (after its bundle id was checked);
//   - the chats stay: they live in opencode's data folder, which the app shared with the terminal
//     and Brain Agent; the app's own settings folder stays as well.
//
// Idempotent: without the app there is nothing to do and nothing is said. Each step is logged.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// desktopNotOurs: from this version on the app was never brought by brain-setup.
const desktopNotOurs = "2.6.0"

// oldDesktop is the desktop app found on the device.
type oldDesktop struct {
	Version string
	Place   string // macOS: the app bundle; Windows: OpenCode.exe
}

// desktopRemoval: the steps, by system (desktopRemovalFor); tests give their own.
type desktopRemoval struct {
	find    func() (oldDesktop, bool)
	running func(oldDesktop) bool
	quit    func(oldDesktop) error
	remove  func(oldDesktop) error
	// tidy removes what the app left (shortcuts, autostart, link handler) and names it.
	tidy func(oldDesktop) []string
}

func (e *env) desktopRemoval() *desktopRemoval {
	if e.desktopOps != nil {
		return e.desktopOps
	}
	return e.desktopRemovalFor()
}

// removeOldDesktop: the run's step (apply.go).
func (r *runner) removeOldDesktop() {
	e := r.e
	if r.set != nil && r.set.Desktop != nil && !*r.set.Desktop {
		return
	}
	ops := e.desktopRemoval()
	if ops == nil {
		return
	}
	d, ok := ops.find()
	if !ok {
		return
	}
	if d.Version != "" && compareVersions(d.Version, desktopNotOurs) >= 0 {
		e.logf("Desktop-App %s (%s) bleibt: nicht von brain-setup", d.Version, d.Place)
		return
	}
	label := "Desktop-App " + orNone(d.Version)
	if r.dry {
		r.deviations = append(r.deviations, label+" wird entfernt (die Chats bleiben)")
		return
	}
	e.logf("Desktop-App %s entfernen: %s", d.Version, d.Place)
	if ops.running(d) {
		e.say("beende die Desktop-App …")
		if err := ops.quit(d); err != nil {
			r.deferred = append(r.deferred, label+" entfernen – "+err.Error())
			return
		}
	}
	if err := ops.remove(d); err != nil {
		r.deferred = append(r.deferred, label+" entfernen gescheitert: "+err.Error())
		return
	}
	for _, t := range ops.tidy(d) {
		e.logf("Desktop-App: %s entfernt", t)
	}
	if still, there := ops.find(); there && strings.EqualFold(still.Place, d.Place) {
		r.deferred = append(r.deferred, label+" entfernen gescheitert: sie ist noch da")
		return
	}
	r.done = append(r.done, label+" entfernt (die Chats bleiben)")
}

// logf: a line for the log only (log.txt), not for the person in front of the screen.
func (e *env) logf(format string, args ...any) {
	if e.log == nil {
		return
	}
	now := time.Now
	if e.now != nil {
		now = e.now
	}
	fmt.Fprintf(e.log, "%s %s\n", now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// ---- macOS -----------------------------------------------------------------------------------

var plistBundleID = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)

// desktopBundleID reads the bundle id of an app (XML or binary property list).
func (e *env) desktopBundleID(place string) string {
	plist := filepath.Join(place, "Contents", "Info.plist")
	if data, err := os.ReadFile(plist); err == nil {
		if m := plistBundleID.FindSubmatch(data); m != nil {
			return strings.TrimSpace(string(m[1]))
		}
	}
	if out, err := e.run(20*time.Second, "/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist); err == nil {
		return strings.TrimSpace(out)
	}
	return ""
}

// darwinDesktopRemoval: OpenCode.app in one of desktopPlaces.
func (e *env) darwinDesktopRemoval() *desktopRemoval {
	return &desktopRemoval{
		find: func() (oldDesktop, bool) {
			v, place := e.desktopVersion()
			if place == "" {
				return oldDesktop{}, false
			}
			return oldDesktop{Version: v, Place: place}, true
		},
		running: func(d oldDesktop) bool { return e.desktopRunning(d.Place) },
		quit:    func(d oldDesktop) error { return e.quitDesktop(d.Place) },
		remove: func(d oldDesktop) error {
			if id := e.desktopBundleID(d.Place); id != "ai.opencode.desktop" {
				return fmt.Errorf("%s ist nicht die Desktop-App von opencode (%q)", d.Place, id)
			}
			// As the update did: the bundle steps aside (a rename of the whole bundle, which
			// macOS allows), then the aside folder goes.
			aside, err := os.MkdirTemp(filepath.Dir(d.Place), ".brain-setup-")
			if err != nil {
				return fmt.Errorf("%s lässt sich ohne Administratorrechte nicht entfernen", d.Place)
			}
			defer os.RemoveAll(aside)
			if err := os.Rename(d.Place, filepath.Join(aside, "old.app")); err != nil {
				return err
			}
			return nil
		},
		tidy: func(oldDesktop) []string { return nil },
	}
}

// commandLine splits an uninstall command of the registry: the program (quoted or up to .exe)
// and its arguments.
func commandLine(s string) (string, []string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	var exe, rest string
	if strings.HasPrefix(s, `"`) {
		end := strings.Index(s[1:], `"`)
		if end < 0 {
			return strings.Trim(s, `"`), nil
		}
		exe, rest = s[1:end+1], s[end+2:]
	} else if i := strings.Index(strings.ToLower(s), ".exe"); i >= 0 {
		exe, rest = s[:i+4], s[i+4:]
	} else {
		parts := strings.Fields(s)
		exe, rest = parts[0], strings.Join(parts[1:], " ")
	}
	return exe, strings.Fields(rest)
}

// quietUninstall: the arguments for an uninstaller of opencode's (NSIS) installer that asks
// nothing – the quiet command of the entry as it is, else the normal one with /S.
func quietUninstall(quiet, normal string) (string, []string, error) {
	if exe, args := commandLine(quiet); exe != "" {
		return exe, args, nil
	}
	exe, args := commandLine(normal)
	if exe == "" {
		return "", nil, errors.New("kein Deinstallationsprogramm eingetragen")
	}
	for _, a := range args {
		if strings.EqualFold(a, "/S") {
			return exe, args, nil
		}
	}
	return exe, append(args, "/S"), nil
}

// insideDir: whether path lies in dir (Windows: case does not matter).
func insideDir(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	p := strings.ToLower(filepath.Clean(path))
	d := strings.ToLower(filepath.Clean(dir))
	return p == d || strings.HasPrefix(p, strings.TrimSuffix(d, `\`)+`\`) || strings.HasPrefix(p, strings.TrimSuffix(d, "/")+"/")
}
