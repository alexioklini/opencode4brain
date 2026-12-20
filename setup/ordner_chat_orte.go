package main

// The two folders of a chat the folder menu opens besides the chat's own (»Ergebnisse öffnen«,
// »Arbeitsdateien öffnen«): where the model puts results for the user and the chat's own folder of
// helper files. Found as the plugin finds them (src/server.js, »Where the model puts files«) from
// its option `folders` in opencode.json – nothing is made here: a folder that is not there yet is
// shown greyed out (»noch keine«) and does not open.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// chatPlaces: the chat's results folder and its work folder, and whether they are there.
type chatPlaces struct {
	Results       string `json:"results"`
	Work          string `json:"work"`
	ResultsExists bool   `json:"resultsExists"`
	WorkExists    bool   `json:"workExists"`
}

// placesTemp: the plugin's os.tmpdir() (a variable for the tests).
var placesTemp = os.TempDir

var placesChatSafe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// folderOptions: the plugin's option `folders` – nil when it is `false` (the plugin then puts no
// files anywhere), empty when it is left out (the defaults).
func (e *env) folderOptions() map[string]string {
	text, options, dir := e.pluginOptions()
	out := map[string]string{}
	if options == nil {
		return out
	}
	n := options.get("folders")
	if n == nil {
		return out
	}
	if strings.TrimSpace(text[n.start:n.end]) == "false" {
		return nil
	}
	for _, key := range []string{"work", "output", "workFallback", "outputFallback"} {
		var s string
		if v := n.get(key); v != nil && json.Unmarshal(nodeJSON(text, v), &s) == nil {
			out[key] = e.substitute(s, dir)
		}
	}
	return out
}

// chatPlaces finds the folders of the chat `id` that works in `directory`, as the plugin does:
//
//	results  folders.output (relative: in the chat's directory, not when the chat runs in no
//	         project), else folders.outputFallback, else ~/Documents/opencode
//	work     folders.work the same way (else <temp>/opencode), one folder per chat below it
//
// The fallback is also taken when the first choice cannot be written to (tried with a probe file,
// placeWritable). The folders the plugin noted for the chat (~/.brain-setup/chats/<id>.json
// `ergebnisordner`, `arbeit`, noted with `ordner`) win when they were noted for this folder; a noted
// work folder of another folder only when the one found is not there (the chat moved since).
func (e *env) chatPlaces(id, directory string) chatPlaces {
	p := e.chatPlacesIn(id, directory)
	if p.Results == "" && p.Work == "" {
		return p // `folders: false`
	}
	chat := placesChatSafe.ReplaceAllString(id, "_")
	note := e.readChatFiles(id)
	clean := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return ""
		}
		if c := filepath.Clean(filepath.FromSlash(s)); filepath.IsAbs(c) {
			return c
		}
		return ""
	}
	// What the plugin used for this chat in this folder wins (also a fallback it took because the
	// project could not be written to): it notes both whenever it finds them (src/server.js folders).
	if folder := clean(note.Folder); folder != "" && strings.EqualFold(folder, filepath.Clean(directory)) {
		if r := clean(note.ResultsDir); r != "" {
			p.Results = r
		}
		if w := clean(note.Work); w != "" && filepath.Base(w) == chat {
			p.Work = w
		}
	} else if w := clean(note.Work); p.Work != "" && !isDir(p.Work) && w != "" && filepath.Base(w) == chat && isDir(w) {
		p.Work = w // noted for another folder (the chat moved since)
	}
	p.ResultsExists, p.WorkExists = isDir(p.Results), isDir(p.Work)
	return p
}

// chatPlacesIn: the folders of the chat `id` were it working in `directory` (without the noted work
// folder) – also for a folder it worked in before or moves to (chat_umzug.go).
func (e *env) chatPlacesIn(id, directory string) chatPlaces {
	var p chatPlaces
	o := e.folderOptions()
	if o == nil {
		return p
	}
	chat := placesChatSafe.ReplaceAllString(id, "_")
	p.Results = e.placeChoose(o["output"], e.placeFixed(o["outputFallback"], filepath.Join(e.home, "Documents", "opencode")), directory, "")
	base := e.placeChoose(o["work"], e.placeFixed(o["workFallback"], filepath.Join(placesTemp(), "opencode")), directory, chat)
	p.Work = filepath.Join(base, chat)
	p.ResultsExists, p.WorkExists = isDir(p.Results), isDir(p.Work)
	return p
}

// placeTilde: `~` and `~/…` in the user's home (the plugin's tilde).
func (e *env) placeTilde(value string) string {
	text := strings.TrimSpace(value)
	if text == "~" || strings.HasPrefix(text, "~/") || strings.HasPrefix(text, `~\`) {
		return e.expandHome(text)
	}
	return text
}

// placeFixed: a fallback is an absolute path; anything else is the default.
func (e *env) placeFixed(value, standard string) string {
	if t := e.placeTilde(value); t != "" && filepath.IsAbs(t) {
		return filepath.Clean(t)
	}
	return standard
}

// placeNoProject: the chat runs in no project – no directory, a drive root or the user's home.
func (e *env) placeNoProject(directory string) bool {
	if strings.TrimSpace(directory) == "" {
		return true
	}
	dir, err := filepath.Abs(directory)
	if err != nil {
		return true
	}
	return filepath.Dir(dir) == dir || strings.EqualFold(dir, filepath.Clean(e.home))
}

// placeChoose: the first choice when it can be used, else the fallback (the plugin's choose). A
// first choice that is not there yet counts as usable while the chat's directory is there (the
// plugin makes it with the chat's next message).
func (e *env) placeChoose(first, fallback, directory, below string) string {
	wanted := e.placeTilde(first)
	if wanted == "" || (!filepath.IsAbs(wanted) && e.placeNoProject(directory)) {
		return fallback
	}
	folder := filepath.Clean(wanted)
	if !filepath.IsAbs(wanted) {
		folder = filepath.Join(directory, wanted)
	}
	if placeWritable(filepath.Join(folder, below)) {
		return folder
	}
	return fallback
}

// placeWritable: a file can be put into `folder` – tried like the plugin's canWrite, but without
// making the folder: a probe file is written into it, or, while it is not there, into the nearest
// folder above it that is (the plugin makes the rest), and removed at once.
func placeWritable(folder string) bool {
	p := filepath.Clean(folder)
	for {
		if _, err := os.Lstat(p); err == nil {
			break
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
	if !isDir(p) {
		return false
	}
	f, err := os.CreateTemp(p, ".brain-setup-probe-*.tmp")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	return os.Remove(name) == nil
}
