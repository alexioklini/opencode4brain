package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func placesConfig(t *testing.T, e *env, folders string) {
	t.Helper()
	opt := ""
	if folders != "" {
		opt = `, "folders": ` + folders
	}
	put(t, filepath.Join(e.configDir(), "opencode.json"), `{
  // as brain-setup writes it
  "plugin": [
    {"package": "/x/.brain-setup/plugins/opencode4brain-0.34.0", "options": {"vaultURL": "http://v:8765"`+opt+`}},
    "/x/.brain-setup/plugins/opencode-wiki-2.0.14"
  ]
}`)
}

// The results and work folder of a chat as the plugin finds them: relative in a project, the
// fallback outside one, the defaults without the option; nothing is made.
func TestChatPlaces(t *testing.T) {
	e := capEnv(t)
	temp := t.TempDir()
	saved := placesTemp
	placesTemp = func() string { return temp }
	t.Cleanup(func() { placesTemp = saved })
	project := filepath.Join(e.home, "Brain Agent", "Chats", "Brief")
	os.MkdirAll(project, 0o755)

	// relative first choice in a project (the manifest's »Ergebnisse«, ».opencode/work")
	placesConfig(t, e, `{"work": ".opencode/work", "output": "Ergebnisse"}`)
	p := e.chatPlaces("ses_1", project)
	if p.Results != filepath.Join(project, "Ergebnisse") || p.Work != filepath.Join(project, ".opencode", "work", "ses_1") || p.ResultsExists || p.WorkExists {
		t.Fatalf("project, nothing yet: %+v", p)
	}
	if _, err := os.Stat(p.Results); !os.IsNotExist(err) {
		t.Fatal("the results folder was made")
	}
	os.MkdirAll(p.Results, 0o755)
	os.MkdirAll(p.Work, 0o755)
	if p = e.chatPlaces("ses_1", project); !p.ResultsExists || !p.WorkExists {
		t.Fatalf("project, both there: %+v", p)
	}

	// no project (the personal folder): the fallbacks, `~` resolved; without one the defaults
	placesConfig(t, e, `{"work": ".opencode/work", "output": "Ergebnisse", "outputFallback": "~/Documents/Berichte"}`)
	p = e.chatPlaces("ses_2", e.home)
	if p.Results != filepath.Join(e.home, "Documents", "Berichte") || p.Work != filepath.Join(temp, "opencode", "ses_2") {
		t.Fatalf("no project: %+v", p)
	}
	placesConfig(t, e, "")
	p = e.chatPlaces("ses_2", project)
	if p.Results != filepath.Join(e.home, "Documents", "opencode") || p.Work != filepath.Join(temp, "opencode", "ses_2") {
		t.Fatalf("defaults: %+v", p)
	}
	// a fallback that is no absolute path is the default
	placesConfig(t, e, `{"outputFallback": "Berichte"}`)
	if p = e.chatPlaces("ses_2", project); p.Results != filepath.Join(e.home, "Documents", "opencode") {
		t.Fatalf("relative fallback: %+v", p)
	}

	// the chat moved: the work folder the plugin noted, when the one found is not there
	placesConfig(t, e, `{"work": ".opencode/work", "output": "Ergebnisse"}`)
	old := filepath.Join(e.home, "Alt", ".opencode", "work", "ses_3")
	os.MkdirAll(old, 0o755)
	put(t, filepath.Join(e.chatFilesDir(), "ses_3.json"), `{"chat":"ses_3","arbeit":"`+filepath.ToSlash(old)+`"}`)
	if p = e.chatPlaces("ses_3", project); p.Work != old || !p.WorkExists {
		t.Fatalf("noted work folder: %+v", p)
	}

	// `folders: false`: no folders at all
	placesConfig(t, e, `false`)
	if p = e.chatPlaces("ses_1", project); p.Results != "" || p.Work != "" || p.ResultsExists || p.WorkExists {
		t.Fatalf("switched off: %+v", p)
	}
}

// What the plugin noted for the chat in this folder wins – also its fallback; a note made in
// another folder does not.
func TestChatPlacesNotedWin(t *testing.T) {
	e := capEnv(t)
	project := filepath.Join(e.home, "Projekt")
	used := filepath.Join(e.home, "Documents", "opencode")
	work := filepath.Join(e.home, "tmp", "opencode", "ses_n")
	os.MkdirAll(project, 0o755)
	os.MkdirAll(used, 0o755)
	placesConfig(t, e, `{"work": ".opencode/work", "output": "Ergebnisse"}`)
	put(t, filepath.Join(e.chatFilesDir(), "ses_n.json"), `{"chat":"ses_n","ordner":"`+filepath.ToSlash(project)+`","ergebnisordner":"`+
		filepath.ToSlash(used)+`","arbeit":"`+filepath.ToSlash(work)+`","ergebnisse":[]}`)
	p := e.chatPlaces("ses_n", project)
	if p.Results != used || !p.ResultsExists || p.Work != work || p.WorkExists {
		t.Fatalf("noted: %+v", p)
	}
	other := filepath.Join(e.home, "Anderswo")
	os.MkdirAll(other, 0o755)
	if p = e.chatPlaces("ses_n", other); p.Results != filepath.Join(other, "Ergebnisse") || p.Work != filepath.Join(other, ".opencode", "work", "ses_n") {
		t.Fatalf("noted for another folder: %+v", p)
	}
}

// Nothing noted yet: a project that cannot be written to gets the fallback, as in the plugin; the
// probe leaves nothing behind.
func TestChatPlacesUnwritableProject(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder rights as on macOS, not as root")
	}
	e := capEnv(t)
	temp := t.TempDir()
	saved := placesTemp
	placesTemp = func() string { return temp }
	t.Cleanup(func() { placesTemp = saved })
	project := filepath.Join(e.home, "Nur-lesen")
	os.MkdirAll(project, 0o755)
	placesConfig(t, e, `{"work": ".opencode/work", "output": "Ergebnisse", "outputFallback": "~/Documents/Berichte"}`)
	if p := e.chatPlaces("ses_r", project); p.Results != filepath.Join(project, "Ergebnisse") {
		t.Fatalf("writable: %+v", p)
	}
	if entries, _ := os.ReadDir(project); len(entries) != 0 {
		t.Fatalf("the probe stayed: %v", entries)
	}
	os.Chmod(project, 0o555)
	t.Cleanup(func() { os.Chmod(project, 0o755) })
	p := e.chatPlaces("ses_r", project)
	if p.Results != filepath.Join(e.home, "Documents", "Berichte") || p.Work != filepath.Join(temp, "opencode", "ses_r") {
		t.Fatalf("unwritable: %+v", p)
	}
}
