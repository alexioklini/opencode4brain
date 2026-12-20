package main

import (
	"os"
	"path/filepath"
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
