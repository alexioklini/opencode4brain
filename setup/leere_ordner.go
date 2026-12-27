package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Empty folders of deleted chats and projects on Windows. opencode watches the folder a chat works in.
// Is that folder removed there, opencode's watching never comes to rest: one core at 99 %, about 300,000
// calls a second, until opencode starts anew (win-test, 27.12.2026; opencode 2.6.4, not on macOS). It has
// no call to let go of one folder. So the files go at once as before, and the empty folder stays until
// opencode has started anew: the update service removes it then, if it is still empty and no chat works in it.

type emptyFolder struct {
	Dir     string `json:"ordner"`
	Service string `json:"dienst"` // the run of opencode that may still watch it
	At      string `json:"seit"`
}

const emptyFolderKeep = 30 * 24 * time.Hour // after that it is no longer looked at

func (e *env) emptyFoldersFile() string { return filepath.Join(e.base, "leere-ordner.json") }

func (e *env) loadEmptyFolders() []emptyFolder {
	var list []emptyFolder
	if data, err := os.ReadFile(e.emptyFoldersFile()); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	return list
}

func (e *env) saveEmptyFolders(list []emptyFolder) {
	if len(list) == 0 {
		_ = os.Remove(e.emptyFoldersFile())
		return
	}
	data, _ := json.Marshal(list)
	writeAtomic(e.emptyFoldersFile(), data, 0o600)
}

// serviceRun: which run of opencode is registered (a new one with every start); "" when none is.
func (e *env) serviceRun() string {
	if s := readServiceFile(e.serviceFiles()); s != nil {
		return s.ID
	}
	return ""
}

// dropIfEmpty removes the folder of a chat or project when nothing is left in it; on Windows later.
func (e *env) dropIfEmpty(dir string) {
	if e.goos != "windows" || !(e.ownChatFolder(dir) || e.ownProjectDir(dir)) {
		removeIfEmpty(dir)
		return
	}
	if !holdsNoFile(dir) {
		return
	}
	list := e.loadEmptyFolders()
	for i := range list {
		if strings.EqualFold(list[i].Dir, dir) {
			list[i].Service, list[i].At = e.serviceRun(), e.now().Format(time.RFC3339)
			e.saveEmptyFolders(list)
			return
		}
	}
	e.saveEmptyFolders(append(list, emptyFolder{dir, e.serviceRun(), e.now().Format(time.RFC3339)}))
}

// takeEmptyFolder: dir is one of the noted folders and still empty; it is used again and no longer noted.
func (e *env) takeEmptyFolder(dir string) bool {
	list := e.loadEmptyFolders()
	for i, f := range list {
		if strings.EqualFold(f.Dir, dir) && holdsNoFile(dir) {
			e.saveEmptyFolders(append(list[:i:i], list[i+1:]...))
			return true
		}
	}
	return false
}

// tidyEmptyFolders removes the noted folders opencode has started anew since; how many.
func (e *env) tidyEmptyFolders() int {
	list := e.loadEmptyFolders()
	run := e.serviceRun()
	if len(list) == 0 || run == "" {
		return 0
	}
	n, kept := 0, []emptyFolder{}
	for _, f := range list {
		at, err := time.Parse(time.RFC3339, f.At)
		switch {
		case err != nil || e.now().Sub(at) > emptyFolderKeep || !holdsNoFile(f.Dir):
			// gone, used again, or too old
		case f.Service == run || e.chatsWorkIn(f.Dir):
			kept = append(kept, f)
		default:
			if removeIfEmpty(f.Dir); isDir(f.Dir) {
				kept = append(kept, f)
			} else {
				n++
			}
		}
	}
	e.saveEmptyFolders(kept)
	return n
}

// emptyFoldersTurn: the update service looks every ten minutes while something is noted.
func (a *agent) emptyFoldersTurn(now time.Time) {
	if now.Sub(a.emptyTried) < 10*time.Minute || !exists(a.e.emptyFoldersFile()) {
		return
	}
	a.emptyTried = now
	if n := a.e.tidyEmptyFolders(); n > 0 {
		a.e.say("Leere Ordner gelöschter Chats entfernt: %d", n)
	}
}
