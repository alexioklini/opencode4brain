package main

// Deleting a chat completely (docs/plan-loeschen-dsgvo.md, stage 2; brain-setup 0.34.0). One
// routine for the window's »Löschen …«, the archive view and later the automatic deletion and the
// data protection deletion:
//
//  1. not while it works: running or waiting (also a sub-chat), or a specialised agent's run in it;
//  2. into the Brain wastebasket first, when asked (~/.brain-setup/papierkorb/<day>/<time>-<n>/):
//     chat.json ({info, messages} as opencode's export), its sub-chats in kinder/, the work folder
//     and the results that go – a copy that fails deletes nothing;
//  3. the work folder of the chat (<chat's folder>/.opencode/work/<id>, <Temp>/opencode/<id>);
//  4. its results, when asked: only what the plugin noted for the chat (src/chatdateien.js) and is
//     still as the chat left it – a file the user changed since stays;
//  5. the chat in opencode (with its sub-chats);
//  6. its values in the PII service (DELETE /v1/sessions/<id>, also each sub-chat); a service out of
//     reach gets it later (pii-offen.json, retried by the update service and before each deletion);
//  7. what this device kept about it (the plugin's list, the knowledge's state of the chat, its
//     »Sicherheit« – in the wastebasket entry when it went there);
//  8. a line in the log without the title.
//
// A chat's own folder (~/Brain Agent/Chats/<date>) goes with it once nothing is left in it
// (on Windows after opencode's next start, leere_ordner.go).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// chatDeleteHow: what goes with the chat.
type chatDeleteHow struct {
	Bin     bool `json:"papierkorb"`     // into the wastebasket first (30 days)
	Work    bool `json:"arbeitsdateien"` // its work folder
	Results bool `json:"ergebnisse"`     // the results it made and nobody changed since
}

// chatDeleted: what happened, for the window and the log.
type chatDeleted struct {
	Work     int      `json:"arbeitsdateien"`
	Results  int      `json:"ergebnisse"`
	Kept     int      `json:"behalten"` // results changed since, or open (Windows)
	Bin      string   `json:"papierkorb,omitempty"`
	PIILater bool     `json:"pii_spaeter,omitempty"` // the PII service was out of reach
	Sub      int      `json:"unterchats"`
	Problems []string `json:"probleme,omitempty"`
}

// chatFiles: the plugin's list of one chat (src/chatdateien.js).
type chatFiles struct {
	Chat   string `json:"chat"`
	Work   string `json:"arbeit"`
	Folder string `json:"ordner"`
	// the results folder the plugin used for the chat in `ordner` (also a fallback, ordner_chat_orte.go)
	ResultsDir string `json:"ergebnisordner"`
	// the folders the chat worked in before (Brain Setup notes them when the chat moves, chat_umzug.go)
	Former  []string `json:"fruehereOrdner"`
	Results []struct {
		Path     string `json:"pfad"`
		Born     string `json:"angelegt"`
		Size     int64  `json:"groesse"`
		Modified string `json:"geaendert"`
	} `json:"ergebnisse"`
}

var chatIDSafe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,120}$`)

func (e *env) chatFilesDir() string   { return filepath.Join(e.base, "chats") }
func (e *env) piiPendingFile() string { return filepath.Join(e.base, "pii-offen.json") }
func (e *env) binDir() string         { return filepath.Join(e.base, "papierkorb") }

func (e *env) readChatFiles(id string) chatFiles {
	var c chatFiles
	if data, err := os.ReadFile(filepath.Join(e.chatFilesDir(), id+".json")); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return c
}

// chatBusy: why the chat cannot go now ("" when it can). runs: the specialised agents' runs.
func (e *env) chatBusy(id string, sub []string, runs []agentRun) string {
	var active map[string]json.RawMessage
	_ = e.oc("GET", "/api/session/active", nil, &active)
	for _, one := range append([]string{id}, sub...) {
		if _, ok := active[one]; ok {
			return "Dieser Chat arbeitet gerade. Bitte warten, bis er fertig ist."
		}
	}
	for _, r := range runs {
		if r.SessionID == id && (r.State == "running" || r.State == "waiting") {
			return "In diesem Chat läuft gerade eine KI-Applikation. Bitte warten, bis sie fertig ist."
		}
	}
	return ""
}

// deleteChat deletes the chat `id` as `how` says (the window: its runs live and kept).
func (a *appServer) deleteChat(id string, how chatDeleteHow) (chatDeleted, error) {
	return a.base.deleteChat(id, how, a.allRuns())
}

// deleteChat deletes the chat `id` as `how` says; runs: the specialised agents' runs (the update
// service has only those kept in runs.json).
func (e *env) deleteChat(id string, how chatDeleteHow, runs []agentRun) (chatDeleted, error) {
	var out chatDeleted
	if !chatIDSafe.MatchString(id) {
		return out, fmt.Errorf("unbekannter Chat")
	}
	var s ocSession
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s); err != nil {
		return out, fmt.Errorf("Der Chat ist nicht erreichbar: %v", err)
	}
	sub := e.subSessions(id)
	out.Sub = len(sub)
	if why := e.chatBusy(id, sub, runs); why != "" {
		return out, fmt.Errorf("%s", why)
	}
	list := e.readChatFiles(id)
	dir := s.dir()
	works := e.chatWorkFolders(id, dir, list.Work, list.Former...)
	// documents a connector handed over (src/quellen.js), of the chat and its helpers
	for _, one := range append([]string{id}, sub...) {
		for _, d := range append([]string{dir}, list.Former...) {
			if q := filepath.Join(filepath.FromSlash(d), ".opencode", "quellen", one); strings.TrimSpace(d) != "" && filepath.IsAbs(q) && isDir(q) && !contains(works, q) {
				works = append(works, q)
			}
		}
	}
	// opencode's temporary folder: those of the helpers, and what the chat put beside them (chat_temp.go)
	for _, one := range sub {
		for _, w := range e.chatWorkFolders(one, dir, "", list.Former...) {
			if !contains(works, w) {
				works = append(works, w)
			}
		}
	}
	works = append(works, e.tempLoose(append([]string{id}, sub...), s.Time.Created)...)
	results := []string{}
	if how.Results {
		seen := map[string]bool{}
		for _, r := range list.Results {
			// one file once: the same file may be listed as C:\a\B.docx and c:/a/b.docx
			k := filepath.Clean(filepath.FromSlash(r.Path))
			if runtime.GOOS != "linux" { // macOS and Windows ignore case
				k = strings.ToLower(k)
			}
			if seen[k] || inAnyFolder(k, works) {
				continue // listed twice, or a file of the work folder: that goes with the folder (older lists named them)
			}
			seen[k] = true
			if chatResultUnchanged(r.Path, r.Size, r.Modified) {
				results = append(results, filepath.FromSlash(r.Path))
			} else if exists(filepath.FromSlash(r.Path)) {
				out.Kept++
			}
		}
	}
	// 2. the wastebasket first: what fails to be copied deletes nothing
	if how.Bin {
		bin, err := e.binChat(s, sub, works, results, how)
		if err != nil {
			return out, fmt.Errorf("Der Chat konnte nicht in den Papierkorb gelegt werden, es wurde nichts gelöscht: %v", err)
		}
		out.Bin = bin
	}
	outputs := e.shellOutputs(append([]string{id}, sub...))
	// 5. the chat itself (opencode deletes its sub-chats with it); before the files, so that a chat
	// that cannot go leaves its files
	if err := e.oc("DELETE", "/api/session/"+url.PathEscape(id), nil, nil); err != nil {
		if out.Bin != "" {
			_ = os.RemoveAll(out.Bin)
		}
		return out, err
	}
	e.noteChatDeleted() // its text still stands in freed pages of the database (chat_db.go)
	// 3. the work folders
	if how.Work {
		for _, w := range works {
			out.Work += countFiles(w)
			if err := os.RemoveAll(w); err != nil {
				out.Problems = append(out.Problems, "Arbeitsdateien blieben teilweise erhalten")
			}
		}
	}
	// 4. the results that nobody changed
	for _, r := range results {
		if err := os.Remove(r); err == nil {
			out.Results++
		} else if !os.IsNotExist(err) {
			out.Kept++ // open in Word (Windows) or no right
		}
	}
	if out.Kept > 0 && how.Results {
		out.Problems = append(out.Problems, fmt.Sprintf("%d Ergebnisdatei(en) wurden seit dem Chat geändert oder sind geöffnet und blieben erhalten", out.Kept))
	}
	// what its commands printed: opencode keeps a file per command and leaves it when the chat goes
	for _, f := range outputs {
		_ = os.Remove(f)
	}
	// 6. the PII service
	pending := e.readPIIPending()
	for _, one := range append([]string{id}, sub...) {
		pending[one] = e.now().Format(time.RFC3339)
	}
	e.flushPIIPending(pending)
	if _, still := e.readPIIPending()[id]; still {
		out.PIILater = true
	}
	// 7. what this device kept about the chat
	for _, one := range append([]string{id}, sub...) {
		_ = os.Remove(filepath.Join(e.chatFilesDir(), one+".json"))
		_ = os.Remove(filepath.Join(e.configDir(), "llm-wiki-chats", one+".json"))
		_ = os.Remove(e.secFile(one)) // the chat's »Sicherheit« (a copy went into the wastebasket)
		_ = os.Remove(e.belFile(one)) // and its »Belege« (belege.go)
	}
	// its own folder goes once nothing is left in it (empty folders aside)
	if e.ownChatFolder(dir) && how.Work {
		e.dropTextVersions(dir) // the text of a document that is gone (textfassungen.go)
		e.dropIfEmpty(dir)
	}
	for _, former := range list.Former { // folders of its own it worked in before it moved
		if d := filepath.Clean(filepath.FromSlash(former)); how.Work && e.ownChatFolder(d) && isDir(d) && !e.chatsWorkIn(d) {
			e.dropTextVersions(d)
			e.dropIfEmpty(d)
		}
	}
	e.say("Chat gelöscht: %d Arbeitsdateien, %d Ergebnisse, Papierkorb %s%s", out.Work, out.Results,
		map[bool]string{true: "ja", false: "nein"}[out.Bin != ""], map[bool]string{true: ", PII-Schutz später", false: ""}[out.PIILater])
	return out, nil
}

// chatWorkFolders: the chat's work folders that exist – only folders named after the chat: the one
// the plugin noted, and in the chat's folder and every folder it worked in before (`former`) the
// one the plugin's option `folders` gives and <folder>/.opencode/work/<id>, and <Temp>/opencode/<id>.
func (e *env) chatWorkFolders(id, dir, noted string, former ...string) []string {
	var out []string
	seen := map[string]bool{}
	candidates := []string{noted}
	for _, d := range append([]string{dir}, former...) {
		if strings.TrimSpace(d) == "" {
			continue
		}
		d = filepath.FromSlash(d)
		candidates = append(candidates, filepath.Join(d, ".opencode", "work", id), e.chatPlacesIn(id, d).Work)
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "opencode", id))
	for _, w := range candidates {
		if w == "" {
			continue
		}
		w = filepath.Clean(filepath.FromSlash(w))
		if filepath.Base(w) != id || !filepath.IsAbs(w) || seen[strings.ToLower(w)] || !isDir(w) {
			continue
		}
		seen[strings.ToLower(w)] = true
		out = append(out, w)
	}
	return out
}

// chatResultUnchanged: the file is there with the size and time the chat left it.
func chatResultUnchanged(path string, size int64, modified string) bool {
	info, err := os.Stat(filepath.FromSlash(path))
	if err != nil || info.IsDir() || info.Size() != size {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, modified)
	return err == nil && info.ModTime().UnixMilli() == at.UnixMilli()
}

func countFiles(dir string) int {
	n := 0
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// folderLitter: what Finder and Explorer put into a folder somebody looked at – no file of the user.
var folderLitter = map[string]bool{".ds_store": true, "desktop.ini": true, "thumbs.db": true}

// removeIfEmpty removes dir when it holds no file (only empty folders, also .opencode, and what
// Finder and Explorer leave: one .DS_Store kept the folder of a deleted chat, mac-test, Beta 304).
func removeIfEmpty(dir string) {
	if holdsNoFile(dir) {
		_ = os.RemoveAll(dir)
	}
}

// holdsNoFile: the folder is there and has only empty folders and litter in it.
func holdsNoFile(dir string) bool {
	empty := true
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && !folderLitter[strings.ToLower(info.Name())] {
			empty = false
			return filepath.SkipAll
		}
		return nil
	})
	return err == nil && empty
}

// binChat copies the chat (with sub-chats), its work folders and the results that go into a new
// folder of the wastebasket; liste.json as the plugin's (src/rueckfrage.js) with "art": "chat".
func (e *env) binChat(s ocSession, sub, works, results []string, how chatDeleteHow) (string, error) {
	now := e.now()
	day := filepath.Join(e.binDir(), now.Format("2006-01-02"))
	if err := os.MkdirAll(day, 0o700); err != nil {
		return "", err
	}
	var folder string
	for n := 1; ; n++ {
		folder = filepath.Join(day, fmt.Sprintf("%s-%d", now.Format("150405"), n))
		if err := os.Mkdir(folder, 0o700); err == nil {
			break
		} else if !os.IsExist(err) || n > 999 {
			return "", err
		}
	}
	fail := func(err error) (string, error) {
		_ = os.RemoveAll(folder)
		return "", err
	}
	if err := e.exportChat(s.ID, filepath.Join(folder, "chat.json")); err != nil {
		return fail(err)
	}
	for _, one := range sub {
		if err := os.MkdirAll(filepath.Join(folder, "kinder"), 0o700); err != nil {
			return fail(err)
		}
		if err := e.exportChat(one, filepath.Join(folder, "kinder", one+".json")); err != nil {
			return fail(err)
		}
	}
	type entry struct {
		File  string `json:"datei"`
		Place string `json:"ort"`
	}
	files := []entry{}
	n := 0
	keep := func(from string) error {
		n++
		name := fmt.Sprintf("%d-%s", n, filepath.Base(from))
		if err := copyTree(from, filepath.Join(folder, name)); err != nil {
			return err
		}
		files = append(files, entry{name, filepath.ToSlash(from)})
		return nil
	}
	if how.Work {
		for _, w := range works {
			if err := keep(w); err != nil {
				return fail(err)
			}
		}
	}
	for _, r := range results {
		if err := keep(r); err != nil {
			return fail(err)
		}
	}
	// the chat's »Sicherheit« (sicherheit.go): back with the chat, gone with the entry
	if err := e.secToBin(s.ID, folder); err != nil {
		return fail(err)
	}
	if err := e.belToBin(s.ID, folder); err != nil {
		return fail(err)
	}
	list := map[string]any{"zeit": now.UTC().Format(time.RFC3339), "chat": s.ID, "art": "chat", "titel": s.Title,
		"ordner": filepath.ToSlash(s.dir()), "unterchats": sub, "dateien": files}
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(filepath.Join(folder, "liste.json"), data, 0o600); err != nil {
		return fail(err)
	}
	return folder, nil
}

// exportChat writes {info, messages} of one chat, as `opencode export` (`opencode import` takes it back).
func (e *env) exportChat(id, file string) error {
	var info json.RawMessage
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &info); err != nil {
		return err
	}
	messages, err := e.allMessages(id)
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"info": info, "messages": messages})
	if err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o600)
}

// allMessages: every message of a chat, oldest first – opencode gives at most 200 at a time and
// a cursor to the next ones.
func (e *env) allMessages(id string) ([]json.RawMessage, error) {
	var all []json.RawMessage
	q := "/api/session/" + url.PathEscape(id) + "/message?order=asc&limit=200"
	for page := 0; page < 5000; page++ {
		var res struct {
			Data   []json.RawMessage `json:"data"`
			Cursor struct {
				Next string `json:"next"`
			} `json:"cursor"`
		}
		if err := e.ocRaw("GET", q, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Data...)
		if len(res.Data) == 0 || res.Cursor.Next == "" {
			return all, nil
		}
		q = "/api/session/" + url.PathEscape(id) + "/message?limit=200&cursor=" + url.QueryEscape(res.Cursor.Next)
	}
	return all, nil
}

// copyTree copies a file or a folder (with what is in it), keeping the times.
func copyTree(from, to string) error {
	return filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, in); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
}

// ---- the PII service: chats whose values are still to be deleted there ---------------------

func (e *env) readPIIPending() map[string]string {
	m := map[string]string{}
	if data, err := os.ReadFile(e.piiPendingFile()); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

// flushPIIPending asks the PII service to delete each chat of `pending` and keeps what did not go
// (out of reach); a chat of another person (403) or unknown there (404) is done.
func (e *env) flushPIIPending(pending map[string]string) {
	if len(pending) == 0 {
		_ = os.Remove(e.piiPendingFile())
		return
	}
	o := e.piiOptions()
	if o.URL == "" || o.Off {
		// no PII protection on this device: it holds nothing of the chats
		_ = os.Remove(e.piiPendingFile())
		return
	}
	left := map[string]string{}
	client := &http.Client{Timeout: 15 * time.Second}
	reachable := o.URL != "" && o.Key != ""
	for id, since := range pending {
		if !chatIDSafe.MatchString(id) {
			continue
		}
		if !reachable {
			left[id] = since
			continue
		}
		req, err := http.NewRequest("DELETE", o.URL+"/v1/sessions/"+url.PathEscape(id), nil)
		if err != nil {
			continue
		}
		req.Header.Set("Authorization", "Bearer "+o.Key)
		res, err := client.Do(req)
		if err != nil {
			reachable = false
			left[id] = since
			continue
		}
		res.Body.Close()
		if res.StatusCode >= 500 || res.StatusCode == 401 {
			left[id] = since
		}
	}
	// after 30 days the PII service's own tidying has removed them anyway
	for id, since := range left {
		if at, err := time.Parse(time.RFC3339, since); err == nil && e.now().Sub(at) > 30*24*time.Hour {
			delete(left, id)
		}
	}
	if len(left) == 0 {
		_ = os.Remove(e.piiPendingFile())
		return
	}
	data, _ := json.Marshal(left)
	_ = os.MkdirAll(filepath.Dir(e.piiPendingFile()), 0o700)
	_ = os.WriteFile(e.piiPendingFile(), data, 0o600)
}

// inAnyFolder: `file` (cleaned, lower case on macOS and Windows) lies in one of `folders`.
func inAnyFolder(file string, folders []string) bool {
	for _, f := range folders {
		f = filepath.Clean(f)
		if runtime.GOOS != "linux" {
			f = strings.ToLower(f)
		}
		if strings.HasPrefix(file, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
