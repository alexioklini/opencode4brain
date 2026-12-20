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
//	work     folders.work the same way (else <temp>/opencode), one folder per chat below it; the
//	         folder the plugin noted for the chat (~/.brain-setup/chats/<id>.json `arbeit`) when the
//	         one found is not there (the chat moved to another folder since)
//
// The plugin takes the fallback also when the first choice cannot be written to; it tries that by
// writing, which is not done here: such a first choice shows as »noch keine«.
func (e *env) chatPlaces(id, directory string) chatPlaces {
	p := e.chatPlacesIn(id, directory)
	chat := placesChatSafe.ReplaceAllString(id, "_")
	if p.Work != "" && !isDir(p.Work) {
		if noted := filepath.Clean(filepath.FromSlash(e.readChatFiles(id).Work)); e.readChatFiles(id).Work != "" &&
			filepath.IsAbs(noted) && filepath.Base(noted) == chat && isDir(noted) {
			p.Work, p.WorkExists = noted, true
		}
	}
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
	if isDir(filepath.Join(folder, below)) || filepath.IsAbs(wanted) || isDir(directory) {
		return folder
	}
	return fallback
}
