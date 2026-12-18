//go:build windows

package main

// Windows half of desktop_alt.go: opencode's installer (NSIS, per user) left an uninstall entry
// »OpenCode …« under HKCU (HKLM for an installation for all users), OpenCode.exe beside its
// uninstaller, shortcuts on the desktop and in the start menu and possibly an autostart value and
// the opencode:// link. The entry's own uninstaller takes most of it; what it leaves goes after.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// desktopEntry: the uninstall entry of the desktop app.
type desktopEntry struct {
	root           registry.Key
	key            string
	version        string
	location       string
	uninstall      string
	quietUninstall string
}

// desktopEntries: every uninstall entry named »OpenCode …« (not the CLI, which has none).
func desktopEntries() []desktopEntry {
	var list []desktopEntry
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		base, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := base.ReadSubKeyNames(-1)
		base.Close()
		for _, name := range names {
			path := `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + name
			k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			display, _, _ := k.GetStringValue("DisplayName")
			if !strings.HasPrefix(strings.ToLower(display), "opencode") {
				k.Close()
				continue
			}
			d := desktopEntry{root: root, key: path}
			d.version, _, _ = k.GetStringValue("DisplayVersion")
			d.location, _, _ = k.GetStringValue("InstallLocation")
			d.uninstall, _, _ = k.GetStringValue("UninstallString")
			d.quietUninstall, _, _ = k.GetStringValue("QuietUninstallString")
			k.Close()
			d.location = strings.Trim(d.location, `"`)
			if d.location == "" {
				if exe, _ := commandLine(d.uninstall); exe != "" {
					d.location = filepath.Dir(exe)
				}
			}
			list = append(list, d)
		}
	}
	return list
}

func (e *env) desktopRemovalFor() *desktopRemoval {
	entry := func(d oldDesktop) *desktopEntry {
		for _, x := range desktopEntries() {
			if x.location != "" && insideDir(d.Place, x.location) {
				return &x
			}
		}
		return nil
	}
	return &desktopRemoval{
		find: func() (oldDesktop, bool) {
			exe := e.desktopExe()
			if exe == "" {
				return oldDesktop{}, false
			}
			v, _ := e.desktopVersion()
			return oldDesktop{Version: v, Place: exe}, true
		},
		running: func(d oldDesktop) bool { return processRunning(d.Place) },
		quit:    func(d oldDesktop) error { return e.quitDesktop(d.Place) },
		remove: func(d oldDesktop) error {
			// Never the CLI (~\.opencode\bin\opencode.exe), whose name differs only in case.
			if insideDir(d.Place, filepath.Dir(e.cliPath())) {
				return fmt.Errorf("%s ist die opencode CLI, nicht die Desktop-App", d.Place)
			}
			x := entry(d)
			if x == nil {
				return fmt.Errorf("kein Deinstallationseintrag für %s", d.Place)
			}
			exe, args, err := quietUninstall(x.quietUninstall, x.uninstall)
			if err != nil {
				return err
			}
			if !exists(exe) {
				return fmt.Errorf("Deinstallationsprogramm fehlt: %s", exe)
			}
			e.logf("Desktop-App: %s %s", exe, strings.Join(args, " "))
			if _, err := e.run(5*time.Minute, exe, args...); err != nil {
				return err
			}
			// NSIS copies its uninstaller away and returns at once: wait until the program is gone.
			for i := 0; i < 240 && exists(d.Place); i++ {
				time.Sleep(500 * time.Millisecond)
			}
			if exists(d.Place) {
				return fmt.Errorf("%s ist nach der Deinstallation noch da", d.Place)
			}
			return nil
		},
		tidy: func(d oldDesktop) []string {
			var gone []string
			dir := filepath.Dir(d.Place)
			// autostart values that start the app
			if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
				names, _ := k.ReadValueNames(-1)
				for _, n := range names {
					if v, _, err := k.GetStringValue(n); err == nil && strings.Contains(strings.ToLower(v), strings.ToLower(d.Place)) {
						if k.DeleteValue(n) == nil {
							gone = append(gone, `Autostart »`+n+`«`)
						}
					}
				}
				k.Close()
			}
			// the opencode:// link, where it still names the app
			if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\opencode\shell\open\command`, registry.QUERY_VALUE); err == nil {
				v, _, _ := k.GetStringValue("")
				k.Close()
				if strings.Contains(strings.ToLower(v), strings.ToLower(d.Place)) && deleteKeyTree(registry.CURRENT_USER, `Software\Classes\opencode`) == nil {
					gone = append(gone, "Verknüpfung opencode://")
				}
			}
			// shortcuts the uninstaller left, pointing into the app's folder
			for _, p := range removeShortcutsInto(e, dir) {
				gone = append(gone, p)
			}
			// the uninstall entry itself, if the uninstaller left it
			for _, x := range desktopEntries() {
				if insideDir(d.Place, x.location) && !exists(filepath.Join(x.location, filepath.Base(d.Place))) {
					if deleteKeyTree(x.root, x.key) == nil {
						gone = append(gone, "Eintrag unter »Apps« ("+x.version+")")
					}
				}
			}
			return gone
		},
	}
}

// deleteKeyTree deletes a registry key with everything below it.
func deleteKeyTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			if err := deleteKeyTree(root, path+`\`+n); err != nil {
				return err
			}
		}
	}
	return registry.DeleteKey(root, path)
}

// removeShortcutsInto removes .lnk files on the desktop and in the start menu whose target lies
// in dir, and returns their paths.
func removeShortcutsInto(e *env, dir string) []string {
	ops := e.shortcutsFor()
	desktop, programs, err := ops.places()
	if err != nil {
		return nil
	}
	var files []string
	for _, folder := range []string{desktop, programs, filepath.Join(programs, "OpenCode")} {
		found, _ := filepath.Glob(filepath.Join(folder, "*.lnk"))
		files = append(files, found...)
	}
	var gone []string
	for f, s := range ops.read(files...) {
		if insideDir(s.Target, dir) && os.Remove(f) == nil {
			gone = append(gone, f)
		}
	}
	os.Remove(filepath.Join(programs, "OpenCode")) // only when empty
	return gone
}
