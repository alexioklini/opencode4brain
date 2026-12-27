package main

// A chat moves to another working folder (»Als Arbeitsordner verwenden«, »Anderer Ordner …« in the
// folder menu above the chat; operator, 2026-12-20). Its results (folders.output, mostly
// <folder>/Ergebnisse) and its helper files (<folder>/.opencode/work/<id>) would stay in the old
// folder, where the folder lock no longer lets the chat in. So, when the chat has files there, the
// window asks once:
//
//	Mitnehmen      this chat's own results – the ones the plugin noted (src/chatdateien.js) and
//	               nobody changed since – go into the new results folder, with their subfolders
//	               below the old one, and its work folder into the new one. Nothing is overwritten
//	               (»Brief (2).docx«); on the same drive renamed, else copied, checked and the old
//	               one deleted. From a folder made for this chat alone also what it wrote right
//	               into it. What fails stays and is counted. The plugin's note gets the new
//	               paths (links, deletion). Not while the chat works.
//	Liegen lassen  the old folder (or, for the personal folder, the old results folder) becomes a
//	               folder of this chat, read only, so it still reads its old files.
//
// Every folder the chat worked in is remembered (`fruehereOrdner` in the note), so that deleting it
// finds every work folder (chat_loeschen.go). The plugin tells the model once where the files are
// now (`umzug` in the note, src/ordner.js).

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// chatMoved: the answer of chat/move. Ask: the chat has files and no choice came – nothing moved.
type chatMoved struct {
	Ask      *chatMoveAsk `json:"ask,omitempty"`
	Moved    int          `json:"verschoben"`
	Failed   int          `json:"fehler"`
	Released string       `json:"freigegeben,omitempty"` // »Liegen lassen«: the folder that stays readable
	Problem  string       `json:"problem,omitempty"`
}

type chatMoveAsk struct {
	Results int `json:"ergebnisse"`
	Work    int `json:"arbeitsdateien"`
}

// moveChat moves the chat `id` to `to`; files: "" (ask when there are files), "move" or "leave".
func (a *appServer) moveChat(id, to, files string) (chatMoved, int, error) {
	e := a.base
	var out chatMoved
	dir, err := e.workDir(to)
	if err != nil {
		return out, 400, err
	}
	var s struct {
		ocSession
		Permissions []json.RawMessage `json:"permissions"`
	}
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s); err != nil {
		return out, 502, err
	}
	old := s.dir()
	plan := e.chatMovePlan(id, old, dir)
	if files == "" && (len(plan.results) > 0 || plan.workFiles > 0) {
		out.Ask = &chatMoveAsk{Results: len(plan.results), Work: plan.workFiles}
		return out, 200, nil
	}
	if files == "move" && (len(plan.results) > 0 || plan.workFiles > 0) {
		if why := e.chatBusy(id, e.subSessions(id), a.allRuns()); why != "" {
			return out, 409, fmt.Errorf("Geht, sobald der Chat fertig ist.")
		}
	}
	// the chat first: when opencode does not take it, nothing else has happened
	if err := e.oc("POST", "/api/session/"+url.PathEscape(id)+"/move", map[string]any{"directory": dir, "delivery": "queue"}, nil); err != nil {
		return out, 500, err
	}
	move := map[string]any{"ordner": filepath.ToSlash(dir), "von": filepath.ToSlash(old)}
	keepOld := files == "leave"
	if files == "move" {
		moved, failed := e.chatMoveFiles(id, plan)
		out.Moved, out.Failed = moved.count, failed
		if moved.results > 0 {
			move["ergebnisse"] = filepath.ToSlash(plan.to.Results)
		}
		if moved.work > 0 {
			move["arbeit"] = filepath.ToSlash(plan.to.Work)
		}
		move["mitgenommen"] = true
		if failed > 0 {
			out.Problem = fmt.Sprintf("%d Dateien konnten nicht verschoben werden", failed)
			if failed == 1 {
				out.Problem = "1 Datei konnte nicht verschoben werden"
			}
			keepOld = true // what stayed is still read
		}
	}
	if keepOld && old != "" {
		if place := e.chatMoveKeepFolder(old, plan.from.Results, dir); place != "" {
			if _, err := e.releaseChatFolder(id, s.Permissions, place, false, false, false); err == nil {
				out.Released = place
				move["liegen"] = filepath.ToSlash(place)
			}
		}
	}
	e.noteChat(id, func(note map[string]any) {
		if old != "" && !strings.EqualFold(filepath.Clean(old), filepath.Clean(dir)) {
			former, _ := note["fruehereOrdner"].([]any)
			known := false
			for _, f := range former {
				if s, _ := f.(string); strings.EqualFold(filepath.Clean(filepath.FromSlash(s)), filepath.Clean(old)) {
					known = true
				}
			}
			if !known {
				note["fruehereOrdner"] = append(former, filepath.ToSlash(old))
			}
		}
		if files != "" {
			note["umzug"] = move
		}
		// the folders of the new place, as the plugin will find them (it notes them anew with the
		// chat's next message)
		if plan.to.Results != "" {
			note["ordner"], note["ergebnisordner"], note["arbeit"] = filepath.ToSlash(dir), filepath.ToSlash(plan.to.Results), filepath.ToSlash(plan.to.Work)
		}
	})
	return out, 200, nil
}

// chatMovePlan: what of the chat would move from `old` to `to`.
type chatMovePlanned struct {
	from, to  chatPlaces
	results   []string // the chat's own results in the old results folder, unchanged since
	work      string   // its work folder with files in it ("" when none or the same as the new one)
	workFiles int
	old, neu  string // the folders themselves: files the chat wrote right into its own old one go along
}

func (e *env) chatMovePlan(id, old, to string) chatMovePlanned {
	p := chatMovePlanned{from: e.chatPlaces(id, old), to: e.chatPlacesIn(id, to)}
	same := func(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }
	if p.from.Results != "" && p.to.Results != "" && !same(p.from.Results, p.to.Results) {
		seen := map[string]bool{}
		for _, r := range e.readChatFiles(id).Results {
			file := filepath.Clean(filepath.FromSlash(r.Path))
			k := file
			if runtime.GOOS != "linux" { // inAnyFolder compares so on macOS and Windows
				k = strings.ToLower(file)
			}
			if seen[k] || !inAnyFolder(k, []string{p.from.Results}) || (p.from.WorkExists && inAnyFolder(k, []string{p.from.Work})) {
				continue
			}
			seen[k] = true
			if chatResultUnchanged(r.Path, r.Size, r.Modified) {
				p.results = append(p.results, file)
			}
		}
	}
	// a folder made for this chat: what it wrote beside its results folder would stay there unseen and
	// without access (mac-test and win-test, Beta 286). In a folder the user chose it stays: there it
	// may be the user's own file, changed by the chat.
	if e.ownChatFolder(old) && !same(old, to) {
		p.old, p.neu = filepath.Clean(old), filepath.Clean(to)
		seen := map[string]bool{}
		for _, r := range e.readChatFiles(id).Results {
			file := filepath.Clean(filepath.FromSlash(r.Path))
			k := file
			if runtime.GOOS != "linux" {
				k = strings.ToLower(file)
			}
			if seen[k] || !inAnyFolder(k, []string{p.old}) || inAnyFolder(k, []string{filepath.Join(p.old, ".opencode")}) ||
				(p.from.Results != "" && inAnyFolder(k, []string{p.from.Results})) || (p.from.WorkExists && inAnyFolder(k, []string{p.from.Work})) {
				continue
			}
			seen[k] = true
			if chatResultUnchanged(r.Path, r.Size, r.Modified) {
				p.results = append(p.results, file)
			}
		}
	}
	if p.from.WorkExists && p.to.Work != "" && !same(p.from.Work, p.to.Work) {
		if n := countFiles(p.from.Work); n > 0 {
			p.work, p.workFiles = p.from.Work, n
		}
	}
	return p
}

type chatMoveCount struct{ count, results, work int }

// chatMoveFiles moves what the plan says and puts the new paths into the plugin's note.
func (e *env) chatMoveFiles(id string, p chatMovePlanned) (chatMoveCount, int) {
	var done chatMoveCount
	failed := 0
	renamed := map[string]string{} // old path (lower case on macOS/Windows) → new path
	key := func(p string) string {
		p = filepath.Clean(filepath.FromSlash(p))
		if runtime.GOOS != "linux" {
			p = strings.ToLower(p)
		}
		return p
	}
	for _, file := range p.results {
		base, direct := p.to.Results, false
		rel, err := filepath.Rel(p.from.Results, file)
		if (err != nil || strings.HasPrefix(rel, "..")) && p.old != "" {
			base, direct = p.neu, true
			rel, err = filepath.Rel(p.old, file)
		}
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		target, err := moveFileSafe(file, filepath.Join(base, rel))
		if err != nil {
			failed++
			continue
		}
		renamed[key(file)] = target
		done.count++
		if !direct {
			done.results++
		}
	}
	if p.work != "" {
		_ = filepath.Walk(p.work, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !info.Mode().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(p.work, path)
			target, err := moveFileSafe(path, filepath.Join(p.to.Work, rel))
			if err != nil {
				failed++
				return nil
			}
			renamed[key(path)] = target
			done.count++
			done.work++
			return nil
		})
		removeEmptyDirs(p.work)
	}
	if p.old != "" {
		e.dropTextVersions(p.old) // the text of a document that went along (textfassungen.go)
	}
	e.noteChat(id, func(note map[string]any) {
		list, _ := note["ergebnisse"].([]any)
		for _, one := range list {
			entry, _ := one.(map[string]any)
			path, _ := entry["pfad"].(string)
			if target, ok := renamed[key(path)]; ok && entry != nil {
				entry["pfad"] = filepath.ToSlash(target)
				if info, err := os.Stat(target); err == nil {
					entry["groesse"] = info.Size()
					entry["geaendert"] = info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
				}
			}
		}
		if done.work > 0 {
			note["arbeit"] = filepath.ToSlash(p.to.Work)
		}
	})
	return done, failed
}

// chatMoveKeepFolder: the folder that stays readable for »Liegen lassen« – the old folder, or, when
// that is the personal folder or a drive (never released whole), the old results folder; "" when
// none can be (or it lies in the new folder anyway).
func (e *env) chatMoveKeepFolder(old, oldResults, to string) string {
	for _, d := range []string{old, oldResults} {
		if d == "" || !isDir(d) {
			continue
		}
		d = filepath.Clean(d)
		if d == filepath.Clean(e.home) || filepath.Dir(d) == d {
			continue
		}
		k := d
		if runtime.GOOS != "linux" {
			k = strings.ToLower(d)
		}
		if strings.EqualFold(d, filepath.Clean(to)) || inAnyFolder(k, []string{to}) {
			return ""
		}
		return d
	}
	return ""
}

// noteChat changes the plugin's note of the chat (~/.brain-setup/chats/<id>.json) and keeps the
// rest of it; written as the plugin writes it (tmp + rename).
func (e *env) noteChat(id string, change func(map[string]any)) {
	if !chatIDSafe.MatchString(id) {
		return
	}
	file := filepath.Join(e.chatFilesDir(), id+".json")
	note := map[string]any{}
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &note)
	}
	if note["chat"] == nil {
		note["chat"] = id
	}
	if _, ok := note["ergebnisse"]; !ok {
		note["ergebnisse"] = []any{}
	}
	change(note)
	data, err := json.MarshalIndent(note, "", " ")
	if err != nil || os.MkdirAll(e.chatFilesDir(), 0o700) != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d.tmp", file, os.Getpid())
	if os.WriteFile(tmp, data, 0o600) == nil {
		if os.Rename(tmp, file) != nil {
			_ = os.Remove(tmp)
		}
	}
}

// moveFileSafe moves `from` to `to` without overwriting anything (»name (2).ext« …): renamed on the
// same drive, else copied, checked and the original deleted. The path it got.
func moveFileSafe(from, to string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	to = movedName(to)
	if err := os.Rename(from, to); err == nil {
		return to, nil
	}
	if err := copyChecked(from, to); err != nil {
		_ = os.Remove(to)
		return "", err
	}
	if err := os.Remove(from); err != nil {
		_ = os.Remove(to) // open elsewhere (Windows): it stays where it was, once
		return "", err
	}
	return to, nil
}

// movedName: `path`, or with » (2)«, » (3)« … before the extension when that is taken.
func movedName(path string) string {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for n := 2; ; n++ {
		next := fmt.Sprintf("%s (%d)%s", stem, n, ext)
		if _, err := os.Lstat(next); os.IsNotExist(err) {
			return next
		}
	}
}

// copyChecked copies a file with its time and checks the copy byte for byte (by its hash).
func copyChecked(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	check, err := os.Open(to)
	if err != nil {
		return err
	}
	defer check.Close()
	h2 := sha256.New()
	if _, err := io.Copy(h2, check); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), h2.Sum(nil)) {
		return fmt.Errorf("Kopie von %s weicht ab", filepath.Base(from))
	}
	return os.Chtimes(to, time.Now(), info.ModTime())
}

// removeEmptyDirs removes `dir` and the folders in it that hold no file any more.
func removeEmptyDirs(dir string) {
	var dirs []string
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // only an empty folder goes
	}
}
