package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// a stand-in for opencode with chats that move, and the window's server on it
type moveHost struct {
	t        *testing.T
	mu       sync.Mutex
	sessions map[string]map[string]any
	moves    []string
	busy     map[string]bool
	app      *appServer
	e        *env
}

func newMoveHost(t *testing.T) (*moveHost, *device) {
	d := newDevice(t)
	h := &moveHost{t: t, sessions: map[string]map[string]any{}, busy: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/api/info":
			fmt.Fprint(w, `{"data":{}}`)
		case p == "/api/session/active":
			active := map[string]any{}
			for id := range h.busy {
				active[id] = map[string]any{}
			}
			raw, _ := json.Marshal(active)
			fmt.Fprintf(w, `{"data":%s}`, raw)
		case p == "/api/session" && r.Method == "GET":
			fmt.Fprint(w, `{"data":[]}`)
		case strings.HasSuffix(p, "/move") && r.Method == "POST":
			id := strings.TrimSuffix(strings.TrimPrefix(p, "/api/session/"), "/move")
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			h.sessions[id]["directory"] = body["directory"]
			h.moves = append(h.moves, id)
			fmt.Fprint(w, `{"data":{}}`)
		case strings.HasPrefix(p, "/api/session/") && r.Method == "GET":
			s, ok := h.sessions[strings.TrimPrefix(p, "/api/session/")]
			if !ok {
				w.WriteHeader(404)
				return
			}
			raw, _ := json.Marshal(s)
			fmt.Fprintf(w, `{"data":%s}`, raw)
		case strings.HasPrefix(p, "/api/session/") && r.Method == "PATCH":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for k, v := range body {
				h.sessions[strings.TrimPrefix(p, "/api/session/")][k] = v
			}
			fmt.Fprint(w, `{"data":{}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":"x"}`, srv.URL)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	app, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	h.app, h.e = app, app.base
	placesConfig(t, h.e, `{"work": ".opencode/work", "output": "Ergebnisse"}`)
	return h, d
}

func (h *moveHost) chat(id, dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sessions[id] = map[string]any{"id": id, "directory": dir, "permissions": []any{}, "metadata": map[string]any{}}
}

// file writes a file; noted: also into the plugin's note of the chat, as chatdateien.js does
func (h *moveHost) file(id, path, text string, noted bool) {
	h.t.Helper()
	put(h.t, path, text)
	if !noted {
		return
	}
	info, _ := os.Stat(path)
	h.e.noteChat(id, func(note map[string]any) {
		list, _ := note["ergebnisse"].([]any)
		note["ergebnisse"] = append(list, map[string]any{"pfad": filepath.ToSlash(path), "angelegt": time.Now().UTC().Format(time.RFC3339),
			"groesse": info.Size(), "geaendert": info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")})
	})
}

func (h *moveHost) move(id, to, files string) (chatMoved, int, error) {
	return h.app.moveChat(id, to, files)
}

// »Mitnehmen«: only this chat's unchanged results, with their subfolders, and its work folder go;
// nothing is overwritten; the note has the new paths and the old folder; the chat moved last.
func TestChatMoveTakesFiles(t *testing.T) {
	h, d := newMoveHost(t)
	old, neu := d.path("Brain Agent", "Chats", "Alt"), d.path("Projekte", "Neu")
	os.MkdirAll(neu, 0o755)
	h.chat("s-mv", old)
	h.file("s-mv", filepath.Join(old, "Ergebnisse", "Brief.docx"), "brief", true)
	h.file("s-mv", filepath.Join(old, "Ergebnisse", "Monat", "Tabelle.xlsx"), "tabelle", true)
	h.file("s-mv", filepath.Join(old, "Ergebnisse", "Geaendert.docx"), "alt", true)
	put(t, filepath.Join(old, "Ergebnisse", "Geaendert.docx"), "vom Nutzer geändert")
	h.file("s-mv", filepath.Join(old, "Ergebnisse", "Fremd.docx"), "anderer Chat", false)
	h.file("s-mv", filepath.Join(old, ".opencode", "work", "s-mv", "skript.py"), "print(1)", false)
	h.file("s-mv", filepath.Join(neu, "Ergebnisse", "Brief.docx"), "schon da", false)
	texts := filepath.Join(old, "Ergebnisse", ".opencode", "files")
	put(t, filepath.Join(texts, "Brief.0a1b2c3d.md"), "brief")
	put(t, filepath.Join(texts, "Fremd.0a1b2c3d.md"), "anderer Chat")

	got, code, err := h.move("s-mv", neu, "")
	if err != nil || code != 200 || got.Ask == nil || got.Ask.Results != 2 || got.Ask.Work != 1 || len(h.moves) != 0 {
		t.Fatalf("asked: %+v %d %v moves %v", got, code, err, h.moves)
	}
	// not while the chat works
	h.busy["s-mv"] = true
	if _, code, err = h.move("s-mv", neu, "move"); code != 409 || err == nil || !strings.Contains(err.Error(), "sobald der Chat fertig ist") {
		t.Fatalf("busy: %d %v", code, err)
	}
	delete(h.busy, "s-mv")

	got, code, err = h.move("s-mv", neu, "move")
	if err != nil || code != 200 || got.Moved != 3 || got.Failed != 0 || got.Released != "" || len(h.moves) != 1 {
		t.Fatalf("moved: %+v %d %v", got, code, err)
	}
	for path, want := range map[string]string{
		filepath.Join(neu, "Ergebnisse", "Brief.docx"):               "schon da",
		filepath.Join(neu, "Ergebnisse", "Brief (2).docx"):           "brief",
		filepath.Join(neu, "Ergebnisse", "Monat", "Tabelle.xlsx"):    "tabelle",
		filepath.Join(neu, ".opencode", "work", "s-mv", "skript.py"): "print(1)",
		filepath.Join(old, "Ergebnisse", "Geaendert.docx"):           "vom Nutzer geändert",
		filepath.Join(old, "Ergebnisse", "Fremd.docx"):               "anderer Chat",
	} {
		if read(t, path) != want {
			t.Errorf("%s: %q", path, read(t, path))
		}
	}
	if exists(filepath.Join(old, "Ergebnisse", "Brief.docx")) || isDir(filepath.Join(old, ".opencode", "work", "s-mv")) {
		t.Error("the old files are still there")
	}
	if exists(filepath.Join(texts, "Brief.0a1b2c3d.md")) || !exists(filepath.Join(texts, "Fremd.0a1b2c3d.md")) {
		t.Error("the text of a document stays or goes with the document")
	}
	note := h.e.readChatFiles("s-mv")
	if filepath.FromSlash(note.Work) != filepath.Join(neu, ".opencode", "work", "s-mv") || len(note.Former) != 1 || filepath.FromSlash(note.Former[0]) != old {
		t.Errorf("note: %+v", note)
	}
	paths := []string{}
	for _, r := range note.Results {
		paths = append(paths, filepath.FromSlash(r.Path))
		if strings.Contains(r.Path, "/Neu/") && !chatResultUnchanged(r.Path, r.Size, r.Modified) {
			t.Errorf("moved result no longer counts as the chat's: %+v", r)
		}
	}
	if strings.Join(paths, "|") != strings.Join([]string{filepath.Join(neu, "Ergebnisse", "Brief (2).docx"), filepath.Join(neu, "Ergebnisse", "Monat", "Tabelle.xlsx"),
		filepath.Join(old, "Ergebnisse", "Geaendert.docx")}, "|") {
		t.Errorf("noted paths: %v", paths)
	}
	var raw map[string]any
	json.Unmarshal([]byte(read(t, filepath.Join(h.e.chatFilesDir(), "s-mv.json"))), &raw)
	move, _ := raw["umzug"].(map[string]any)
	if move["mitgenommen"] != true || move["ergebnisse"] != filepath.ToSlash(filepath.Join(neu, "Ergebnisse")) || move["arbeit"] != filepath.ToSlash(filepath.Join(neu, ".opencode", "work", "s-mv")) {
		t.Errorf("umzug: %v", raw["umzug"])
	}
	// without files nothing is asked
	h.chat("s-leer", old)
	if got, _, _ = h.move("s-leer", d.path("Projekte"), ""); got.Ask != nil || len(h.moves) != 2 {
		t.Errorf("no files, yet asked: %+v", got)
	}
}

// Both VMs, Beta 286: a file the chat wrote right into its own folder stayed behind without a word.
func TestChatMoveTakesFilesBesideTheResults(t *testing.T) {
	h, d := newMoveHost(t)
	neu := d.path("Projekte", "Neu")
	os.MkdirAll(neu, 0o755)
	old := filepath.Join(h.e.baseHome(), "Chats", "2026-12-23 16.00.00")
	h.chat("s-own", old)
	h.file("s-own", filepath.Join(old, "notiz.txt"), "notiz", true)
	h.file("s-own", filepath.Join(old, "Daten", "a.csv"), "1;2", true)
	h.file("s-own", filepath.Join(old, "Ergebnisse", "Brief.docx"), "brief", true)
	h.file("s-own", filepath.Join(old, "vom-nutzer.txt"), "x", false)
	if got, _, err := h.move("s-own", neu, ""); err != nil || got.Ask == nil || got.Ask.Results != 3 {
		t.Fatalf("asked: %+v %v", got, err)
	}
	if got, _, err := h.move("s-own", neu, "move"); err != nil || got.Moved != 3 || got.Failed != 0 {
		t.Fatalf("moved: %+v %v", got, err)
	}
	if read(t, filepath.Join(neu, "notiz.txt")) != "notiz" || read(t, filepath.Join(neu, "Daten", "a.csv")) != "1;2" ||
		read(t, filepath.Join(neu, "Ergebnisse", "Brief.docx")) != "brief" || read(t, filepath.Join(old, "vom-nutzer.txt")) != "x" {
		t.Error("files are not where they belong")
	}
	// a folder the user chose: a file changed there is not taken away
	chosen := d.path("Meine Akten")
	h.chat("s-user", chosen)
	h.file("s-user", filepath.Join(chosen, "liste.txt"), "geändert", true)
	if got, _, err := h.move("s-user", neu, "move"); err != nil || got.Moved != 0 || read(t, filepath.Join(chosen, "liste.txt")) != "geändert" {
		t.Errorf("the user's folder: %+v %v", got, err)
	}
}

// »Liegen lassen«: the old folder becomes a folder of the chat, read only; the files stay.
func TestChatMoveLeavesFiles(t *testing.T) {
	h, d := newMoveHost(t)
	old, neu := d.path("Brain Agent", "Chats", "Alt"), d.path("Projekte", "Neu")
	os.MkdirAll(neu, 0o755)
	h.chat("s-lv", old)
	h.file("s-lv", filepath.Join(old, "Ergebnisse", "Brief.docx"), "brief", true)
	h.busy["s-lv"] = true // leaving them goes also while the chat works
	got, code, err := h.move("s-lv", neu, "leave")
	if err != nil || code != 200 || got.Released != old || got.Moved != 0 {
		t.Fatalf("left: %+v %d %v", got, code, err)
	}
	h.mu.Lock()
	raw, _ := json.Marshal(h.sessions["s-lv"]["permissions"])
	h.mu.Unlock()
	rules := folderRules(rawRules(t, string(raw)))
	if len(rules) != 1 || rules[0].Path != old || rules[0].Write {
		t.Errorf("released: %+v", rules)
	}
	if read(t, filepath.Join(old, "Ergebnisse", "Brief.docx")) != "brief" {
		t.Error("the file moved")
	}
}

// Deleting a chat finds the work folders of every folder it worked in.
func TestChatWorkFoldersOfFormerFolders(t *testing.T) {
	h, d := newMoveHost(t)
	first, second, now := d.path("Eins"), d.path("Zwei"), d.path("Drei")
	for _, dir := range []string{first, second, now} {
		os.MkdirAll(filepath.Join(dir, ".opencode", "work", "s-del"), 0o755)
	}
	os.MkdirAll(filepath.Join(now, ".opencode", "work", "s-other"), 0o755)
	h.chat("s-del", first)
	h.move("s-del", second, "leave")
	h.move("s-del", now, "leave")
	list := h.e.readChatFiles("s-del")
	works := h.e.chatWorkFolders("s-del", now, list.Work, list.Former...)
	if len(works) != 3 {
		t.Fatalf("work folders: %v (former %v)", works, list.Former)
	}
	for _, w := range works {
		if filepath.Base(w) != "s-del" {
			t.Errorf("not this chat's: %s", w)
		}
	}
}

// What cannot be renamed is copied, checked and the original deleted; a name in use gets » (n)«.
func TestMoveFileSafe(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "a", "x.txt"), "eins")
	put(t, filepath.Join(dir, "b", "x.txt"), "da")
	put(t, filepath.Join(dir, "b", "x (2).txt"), "auch da")
	to, err := moveFileSafe(filepath.Join(dir, "a", "x.txt"), filepath.Join(dir, "b", "x.txt"))
	if err != nil || to != filepath.Join(dir, "b", "x (3).txt") || read(t, to) != "eins" || exists(filepath.Join(dir, "a", "x.txt")) {
		t.Fatalf("moved: %s %v", to, err)
	}
	put(t, filepath.Join(dir, "c.txt"), "kopie")
	if err := copyChecked(filepath.Join(dir, "c.txt"), filepath.Join(dir, "d.txt")); err != nil || read(t, filepath.Join(dir, "d.txt")) != "kopie" {
		t.Fatalf("copied: %v", err)
	}
	if err := copyChecked(filepath.Join(dir, "c.txt"), filepath.Join(dir, "d.txt")); err == nil {
		t.Error("copied over a file")
	}
}
