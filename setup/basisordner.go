package main

// The base folder (operator, 2026-12-23): where the program makes the folders of projects
// (<base>/Projekte/<name>) and of chats without a project (<base>/Chats/<time>). The user chooses it
// in the setup or the settings; not chosen it is ~/Brain Agent. Another base counts for what is made
// from then on: chats and projects with something in their folder stay where they are, so the former
// bases are remembered (a chat's own folder is still known as one). Only project folders that are
// empty and that no chat works in move along – such as those of the teams' projects right after the
// setup.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func (e *env) defaultBase() string { return filepath.Join(e.home, "Brain Agent") }

// baseHomes: the base folder now, then the former ones and the default.
func (e *env) baseHomes() []string {
	s := e.loadSettings()
	out, seen := []string{}, map[string]bool{}
	first := s.Base
	if first == "" {
		first = e.defaultBase()
	}
	for _, d := range append([]string{first, e.defaultBase()}, s.FormerBases...) {
		d = filepath.Clean(d)
		if k := strings.ToLower(d); !seen[k] {
			seen[k] = true
			out = append(out, d)
		}
	}
	return out
}

func (e *env) baseHome() string { return e.baseHomes()[0] }

// chatsHome: where chats without a project and without a chosen folder work – each in a new folder
// below it (operator's decision 2026-12-17: never the whole personal folder, which made every folder
// in it reachable for the chat).
func (e *env) chatsHome() string { return filepath.Join(e.baseHome(), "Chats") }

// projectsHome: where the projects' own folders lie.
func (e *env) projectsHome() string { return filepath.Join(e.baseHome(), "Projekte") }

// chatFolderName: the names ownChatDirIn gives (»2026-12-17 14.05.33«, »… (2)«).
var chatFolderName = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d( \(\d+\))?$`)

// ownChatFolder: this folder was made for one chat – below Chats of a base, or in a project's folder.
func (e *env) ownChatFolder(dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	up := filepath.Dir(dir)
	for _, b := range e.baseHomes() {
		if strings.EqualFold(up, filepath.Join(b, "Chats")) {
			return true
		}
	}
	if !chatFolderName.MatchString(filepath.Base(dir)) {
		return false
	}
	if e.ownProjectDir(up) {
		return true
	}
	if d, err := e.loadProjects(); err == nil {
		for _, p := range d.Projects {
			if p.PerChat && strings.EqualFold(p.Dir, up) {
				return true
			}
		}
	}
	return false
}

// ownProjectDir: this folder was made for a project (not one the user chose elsewhere).
func (e *env) ownProjectDir(dir string) bool {
	for _, b := range e.baseHomes() {
		if dir != "" && strings.EqualFold(filepath.Dir(filepath.Clean(dir)), filepath.Join(b, "Projekte")) {
			return true
		}
	}
	return false
}

// ownChatDir makes a new, empty folder for one chat: »<base>/Chats/2026-12-17 14.05.33«.
func (e *env) ownChatDir() (string, error) { return e.ownChatDirIn(e.chatsHome()) }

// ownChatDirIn makes it below `parent`, with » (2)« … when that name is taken.
func (e *env) ownChatDirIn(parent string) (string, error) {
	base := filepath.Join(parent, e.now().Format("2006-01-02 15.04.05"))
	dir := base
	for n := 2; ; n++ {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", fmt.Errorf("Der Ordner %s ist nicht erreichbar. Den Basisordner änderst du in den Einstellungen.", parent)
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

func (a *appServer) baseView() map[string]any {
	e := a.base
	now, def := e.baseHome(), filepath.Clean(e.defaultBase())
	return map[string]any{"ordner": now, "vorgabe": def, "eigen": !strings.EqualFold(now, def), "erreichbar": placeWritable(now)}
}

// setBase: the user's choice; "" = the default again.
func (a *appServer) setBase(dir string) (map[string]any, error) {
	e := a.base
	if dir = strings.TrimSpace(dir); dir != "" {
		dir = filepath.Clean(e.expandHome(dir))
		if !filepath.IsAbs(dir) || !isDir(dir) {
			return nil, fmt.Errorf("Ordner nicht gefunden: %s", dir)
		}
		low := strings.ToLower(dir) + string(filepath.Separator)
		for _, closed := range []string{e.base, e.configDir()} {
			if strings.HasPrefix(low, strings.ToLower(filepath.Clean(closed))+string(filepath.Separator)) {
				return nil, errors.New("Dieser Ordner gehört zum Programm. Bitte einen anderen wählen.")
			}
		}
		if !placeWritable(dir) {
			return nil, errors.New("In diesen Ordner darf nicht geschrieben werden. Bitte einen anderen wählen.")
		}
		if strings.EqualFold(dir, filepath.Clean(e.defaultBase())) {
			dir = ""
		}
	}
	if err := func() error {
		defer e.lockSettings()()
		s := e.loadSettings()
		if strings.EqualFold(s.Base, dir) {
			return nil
		}
		if s.Base != "" {
			kept := []string{s.Base}
			for _, f := range s.FormerBases {
				if !strings.EqualFold(f, s.Base) && !strings.EqualFold(f, dir) {
					kept = append(kept, f)
				}
			}
			s.FormerBases = kept
		}
		s.Base = dir
		return e.saveSettings(s)
	}(); err != nil {
		return nil, err
	}
	a.moveEmptyProjects()
	return a.baseView(), nil
}

// moveEmptyProjects: own project folders below a former base that nobody used yet get their place
// below the new one.
func (a *appServer) moveEmptyProjects() {
	e := a.base
	old := []string{}
	_, err := e.changeProjects(func(d *projectData) error {
		for i := range d.Projects {
			p := &d.Projects[i]
			if !e.ownProjectDir(p.Dir) || strings.EqualFold(filepath.Dir(p.Dir), e.projectsHome()) || countFiles(p.Dir) > 0 || e.chatsWorkIn(p.Dir) {
				continue
			}
			dir, err := e.makeProjectDir(p.Name)
			if err != nil {
				return err
			}
			old = append(old, p.Dir)
			p.Dir = dir
		}
		return nil
	})
	if err != nil {
		e.say("Leere Projektordner nicht umgezogen: %v", err)
		return
	}
	for _, dir := range old {
		removeIfEmpty(dir)
	}
}
