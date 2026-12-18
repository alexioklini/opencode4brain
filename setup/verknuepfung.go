package main

// Windows: »Brain Agent« on the desktop and in the start menu (0.36.0). The shortcut starts the
// window's program, ~\.brain-setup\brain-setup-app.exe, as the icon in the notification area and
// the autostart do (without arguments it is the app; a second start brings the running window to
// the front). Its icon is the program's own, its working folder ~\.brain-setup. The app sets no
// AppUserModelID of its own, so the shortcut sets none either: Windows groups the window and a
// pinned shortcut by the program's path, which is the same.
//
//   - start menu (per user, %APPDATA%\Microsoft\Windows\Start Menu\Programs\Brain Agent.lnk):
//     made, and made again when it is missing or points elsewhere – the start menu's search and
//     »Alle Apps« find Brain Agent through it;
//   - desktop (the user's, also when OneDrive moved it): made once; later only kept right (target,
//     icon, folder). Whoever deletes it keeps it deleted (state.json desktopShortcut).
//
// Nothing twice: the same name in the same folder is replaced, not added. The run notes only a
// change (»Verknüpfung … angelegt/erneuert«). macOS has the app in ~/Applications and needs none.

import (
	"path/filepath"
	"strconv"
	"strings"
)

const shortcutName = "Brain Agent.lnk"

// shortcut: what a .lnk file says.
type shortcut struct {
	Target      string `json:"target"`
	Args        string `json:"args"`
	Dir         string `json:"dir"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
}

// same: the shortcut does what want says (paths without regard to case, as Windows).
func (s shortcut) same(want shortcut) bool {
	return strings.EqualFold(filepath.Clean(s.Target), filepath.Clean(want.Target)) &&
		strings.TrimSpace(s.Args) == strings.TrimSpace(want.Args) &&
		strings.EqualFold(filepath.Clean(s.Dir), filepath.Clean(want.Dir)) &&
		strings.EqualFold(strings.ReplaceAll(s.Icon, " ", ""), strings.ReplaceAll(want.Icon, " ", ""))
}

// shortcutOps: where the folders are, reading and writing .lnk files; by system (shortcutsFor),
// tests give their own.
type shortcutOps struct {
	places func() (desktop, programs string, err error)
	read   func(paths ...string) map[string]shortcut // missing or unreadable: not in the map
	write  func(path string, s shortcut) error
}

func (e *env) shortcuts() *shortcutOps {
	if e.shortcutOps != nil {
		return e.shortcutOps
	}
	return e.shortcutsFor()
}

// windowProgram: the window's program on Windows (place_windows.go appProgram).
func (e *env) windowProgram() string { return filepath.Join(e.base, "brain-setup-app.exe") }

// brainAgentShortcut: what the shortcut has to say on this device.
func (e *env) brainAgentShortcut() shortcut {
	exe := e.windowProgram()
	return shortcut{Target: exe, Dir: filepath.Dir(exe), Icon: exe + ",0", Description: "Brain Agent"}
}

// splitIconLocation: "C:\\x.exe,0" -> path and index.
func splitIconLocation(icon string) (string, int) {
	if i := strings.LastIndex(icon, ","); i > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(icon[i+1:])); err == nil {
			return icon[:i], n
		}
	}
	return icon, 0
}

// ensureShortcuts: the run's step (apply.go). Only with the window's program in place; a check
// changes nothing and reports nothing (a missing shortcut is no deviation of the manifest's state).
func (r *runner) ensureShortcuts() {
	e := r.e
	if r.dry || e.goos != "windows" {
		return
	}
	ops := e.shortcuts()
	if ops == nil || !exists(e.windowProgram()) {
		return
	}
	desktop, programs, err := ops.places()
	if err != nil {
		e.logf("Verknüpfungen: Ordner nicht gefunden: %v", err)
		return
	}
	want := e.brainAgentShortcut()
	type place struct {
		path, label string
		once        bool
	}
	var places []place
	if programs != "" {
		places = append(places, place{filepath.Join(programs, shortcutName), "im Startmenü", false})
	}
	if desktop != "" {
		places = append(places, place{filepath.Join(desktop, shortcutName), "auf dem Desktop", true})
	}
	paths := make([]string, len(places))
	for i, p := range places {
		paths[i] = p.path
	}
	have := ops.read(paths...)
	for _, p := range places {
		s, there := have[p.path]
		switch {
		case there && s.same(want):
			continue
		case !there && p.once && r.st != nil && r.st.DesktopShortcut != "":
			continue // made once and deleted by the user: stays deleted
		}
		if err := ops.write(p.path, want); err != nil {
			// no reason to hold the whole state back: noted, tried again in the next run
			e.say("Hinweis: Verknüpfung %s nicht angelegt (%v)", p.label, err)
			continue
		}
		if there {
			r.done = append(r.done, "Verknüpfung »Brain Agent« "+p.label+" erneuert")
		} else {
			r.done = append(r.done, "Verknüpfung »Brain Agent« "+p.label+" angelegt")
		}
		if p.once && r.st != nil {
			r.st.DesktopShortcut = p.path
		}
	}
	if r.st != nil && r.st.DesktopShortcut == "" && desktop != "" {
		if _, there := have[filepath.Join(desktop, shortcutName)]; there {
			r.st.DesktopShortcut = filepath.Join(desktop, shortcutName)
		}
	}
}
