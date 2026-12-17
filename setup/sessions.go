package main

// The sessions of the start page: which Brain-Agent windows are open (opencode in a
// terminal, the desktop app), to bring one to the front, and new ones in a chosen folder.
// The background service knows the chats, not the windows; the windows come from the
// operating system (sessions_darwin.go, sessions_windows.go).

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// openSession is one open window.
type openSession struct {
	Kind      string `json:"kind"` // terminal | desktop
	ID        string `json:"id"`   // process id
	Directory string `json:"directory,omitempty"`
	Chat      string `json:"chat,omitempty"` // the newest chat in that folder
	App       string `json:"app,omitempty"`  // Terminal, iTerm2, Windows Terminal …
}

// cliSubcommands start no interface; a process with one of them is no open session.
var cliSubcommands = map[string]bool{"upgrade": true, "update": true, "uninstall": true, "acp": true, "api": true,
	"debug": true, "auth": true, "mcp": true, "plugin": true, "models": true, "stats": true, "run": true,
	"session": true, "service": true, "serve": true, "web": true, "export": true, "import": true, "github": true}

// interactiveArgs: whether the arguments after the program start the interface.
func interactiveArgs(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		return !cliSubcommands[a]
	}
	return true
}

// recentChat is a chat of the background service, reduced to what the start page needs.
type recentChat struct {
	Title     string
	Directory string
	Updated   int64
}

func (e *env) recentChats() []recentChat {
	if !exists(e.cliPath()) {
		return nil
	}
	out, err := e.run(15*time.Second, e.cliPath(), "api", "session.list")
	if err != nil {
		return nil
	}
	var answer struct {
		Data []struct {
			Title    string `json:"title"`
			ParentID string `json:"parentID"`
			Location struct {
				Directory string `json:"directory"`
			} `json:"location"`
			Directory string `json:"directory"`
			Time      struct {
				Created int64 `json:"created"`
				Updated int64 `json:"updated"`
			} `json:"time"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(out), &answer) != nil {
		return nil
	}
	var list []recentChat
	for _, s := range answer.Data {
		if s.ParentID != "" {
			continue
		}
		dir := s.Location.Directory
		if dir == "" {
			dir = s.Directory
		}
		updated := s.Time.Updated
		if updated == 0 {
			updated = s.Time.Created
		}
		list = append(list, recentChat{s.Title, dir, updated})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated > list[j].Updated })
	return list
}

// sessionsView: the open windows and the folders worked in lately (newest first).
func (e *env) sessionsView() map[string]any {
	chats := e.recentChats()
	sessions := e.terminalSessions()
	for i := range sessions {
		for _, c := range chats {
			if c.Directory != "" && samePath(c.Directory, sessions[i].Directory) {
				sessions[i].Chat = c.Title
				break
			}
		}
	}
	// On Windows the version comes without a place (the installer knows it).
	if v, place := e.desktopVersion(); v != "" && (place != "" || e.goos == "windows") && e.desktopRunning(place) {
		sessions = append(sessions, openSession{Kind: "desktop", ID: "desktop", App: "Desktop-App"})
	}
	var folders []string
	seen := map[string]bool{}
	for _, c := range chats {
		key := strings.ToLower(filepath.Clean(c.Directory))
		if c.Directory == "" || seen[key] || temporary(c.Directory) || !isDir(c.Directory) {
			continue
		}
		seen[key] = true
		folders = append(folders, c.Directory)
		if len(folders) == 8 {
			break
		}
	}
	if sessions == nil {
		sessions = []openSession{}
	}
	return map[string]any{"sessions": sessions, "folders": folders, "home": e.home}
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// temporary: a folder that only programs work in (tests, scratch), not worth offering.
func temporary(dir string) bool {
	for _, t := range []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"} {
		t = filepath.Clean(t)
		if samePath(dir, t) || strings.HasPrefix(strings.ToLower(filepath.Clean(dir)), strings.ToLower(t)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// workDir checks a folder chosen on the page; empty is the home folder.
func (e *env) workDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" || (filepath.IsAbs(dir) && filepath.Clean(dir) == filepath.Clean(e.home)) {
		return e.ownChatDir()
	}
	if !filepath.IsAbs(dir) || !isDir(dir) {
		return "", fmt.Errorf("Ordner nicht gefunden: %s", dir)
	}
	return filepath.Clean(dir), nil
}

// chatsHome: where chats without a folder of their own work – each in a new folder below it
// (operator's decision 2026-12-17: never the whole personal folder, which made every folder in it
// reachable for the chat).
func (e *env) chatsHome() string { return filepath.Join(e.home, "Brain Agent", "Chats") }

// ownChatDir makes a new, empty folder for one chat: »~/Brain Agent/Chats/2026-12-17 14.05.33«,
// with » (2)« … when that name is taken.
func (e *env) ownChatDir() (string, error) {
	base := filepath.Join(e.chatsHome(), e.now().Format("2006-01-02 15.04.05"))
	dir := base
	for n := 2; ; n++ {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", fmt.Errorf("Ordner für den Chat nicht anzulegen: %v", err)
		}
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) || n > 99 {
			return "", fmt.Errorf("Ordner für den Chat nicht anzulegen: %v", err)
		}
		dir = fmt.Sprintf("%s (%d)", base, n)
	}
}

// newDesktopSession opens a new chat in the desktop app, in the folder (opencode:// link of
// the app; it starts the app if it is not running).
func (e *env) newDesktopSession(dir string) error {
	if v, _ := e.desktopVersion(); v == "" {
		return fmt.Errorf("die Desktop-App ist nicht installiert")
	}
	return e.openURL("opencode://new-session?directory=" + url.QueryEscape(dir))
}
