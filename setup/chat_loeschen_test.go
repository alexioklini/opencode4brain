package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// A stand-in for opencode with one chat (and a sub-chat) and for the PII service.
type deleteWorld struct {
	d       *device
	srv     *appServer
	mu      sync.Mutex
	deleted []string
	pii     []string
	piiDown bool
	busy    bool
	chatDir string
}

func newDeleteWorld(t *testing.T) *deleteWorld {
	w := &deleteWorld{d: newDevice(t)}
	w.chatDir = filepath.Join(w.d.home, "Brain Agent", "Chats", "2026-12-17 10.00.00")
	oc := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		data := func(v string) { fmt.Fprintf(rw, `{"data":%s}`, v) }
		w.mu.Lock()
		defer w.mu.Unlock()
		switch {
		case r.URL.Path == "/api/info":
			data(`{}`)
		case r.URL.Path == "/api/session/active":
			if w.busy {
				data(`{"ses_kind":{"type":"running"}}`)
			} else {
				data(`{}`)
			}
		case r.URL.Path == "/api/session" && r.URL.Query().Get("parentID") == "ses_chat":
			data(`[{"id":"ses_kind","parentID":"ses_chat"}]`)
		case r.URL.Path == "/api/session" && r.URL.Query().Get("archived") == "true":
			data(`[{"id":"ses_alt","title":"Alt","time":{"created":1,"updated":2,"archived":3}},{"id":"ses_offen","title":"Offen","time":{"created":1}}]`)
		case r.URL.Path == "/api/session":
			data(`[]`)
		case r.URL.Path == "/api/session/ses_chat" && r.Method == "GET":
			data(fmt.Sprintf(`{"id":"ses_chat","title":"Brief an Frau Muster","time":{"created":1000},"location":{"directory":%q}}`, w.chatDir))
		case r.URL.Path == "/api/session/ses_weg" && r.Method == "GET":
			rw.WriteHeader(404) // deleted past Brain
		case r.URL.Path == "/api/session/ses_kind" && r.Method == "GET":
			data(`{"id":"ses_kind","parentID":"ses_chat"}`)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/session/ses_") && !strings.Contains(strings.TrimPrefix(r.URL.Path, "/api/session/"), "/"):
			data(fmt.Sprintf(`{"id":%q}`, strings.TrimPrefix(r.URL.Path, "/api/session/")))
		case strings.HasSuffix(r.URL.Path, "/message"):
			data(`[{"info":{"role":"user"},"parts":[{"type":"text","text":"Hallo"},{"type":"tool","input":{"command":"python $TMPDIR/opencode/seite1.png \"%TEMP%\\opencode\\Teile\""}},{"type":"tool","state":{"metadata":{"shellID":"sh_2942865fe001mkgLA8ilR9UqGT"}}}],"content":[{"type":"tool","name":"shell","state":{"status":"completed","metadata":{"exit":0}},"time":{"created":1797782109325,"ran":1797782109330,"completed":1797782109724}}]}]`)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/session/"):
			w.deleted = append(w.deleted, strings.TrimPrefix(r.URL.Path, "/api/session/"))
			rw.WriteHeader(204)
		default:
			rw.WriteHeader(404)
		}
	}))
	t.Cleanup(oc.Close)
	pii := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.piiDown {
			rw.WriteHeader(503)
			return
		}
		if r.Header.Get("Authorization") != "Bearer nutzer-1" {
			rw.WriteHeader(401)
			return
		}
		w.pii = append(w.pii, r.Method+" "+r.URL.Path)
		rw.WriteHeader(200)
	}))
	t.Cleanup(pii.Close)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":%q}`, oc.URL, fakePassword)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	srv, err := newAppServer(w.d.env())
	if err != nil {
		t.Fatal(err)
	}
	w.srv = srv
	cfg := srv.base.configDir()
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "opencode.json"), []byte(fmt.Sprintf(`{"plugin":[["opencode4brain",{"vaultURL":%q,"userKey":"nutzer-1"}]]}`, pii.URL)), 0o600)
	return w
}

// the chat's folder with a work folder, a result it made, one the user changed and one of the user's own
func (w *deleteWorld) files(t *testing.T) (work, made, changed, own string) {
	work = filepath.Join(w.chatDir, ".opencode", "work", "ses_chat")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "auszug.txt"), []byte("Frau Muster"), 0o644)
	out := filepath.Join(w.chatDir, "Ergebnisse")
	os.MkdirAll(out, 0o755)
	made, changed, own = filepath.Join(out, "Brief.docx"), filepath.Join(out, "Tabelle.xlsx"), filepath.Join(out, "Eigenes.txt")
	for _, f := range []string{made, changed, own} {
		os.WriteFile(f, []byte("inhalt"), 0o644)
	}
	stamp := func(f string) map[string]any {
		info, _ := os.Stat(f)
		return map[string]any{"pfad": filepath.ToSlash(f), "angelegt": info.ModTime().UTC().Format(time.RFC3339Nano), "groesse": info.Size(),
			"geaendert": info.ModTime().UTC().Format(time.RFC3339Nano)}
	}
	list := map[string]any{"chat": "ses_chat", "arbeit": filepath.ToSlash(work), "ordner": filepath.ToSlash(w.chatDir),
		"ergebnisse": []any{stamp(made), stamp(changed)}}
	data, _ := json.Marshal(list)
	os.MkdirAll(w.srv.base.chatFilesDir(), 0o700)
	os.WriteFile(filepath.Join(w.srv.base.chatFilesDir(), "ses_chat.json"), data, 0o600)
	// the user changed the table after the chat
	os.WriteFile(changed, []byte("inhalt, vom Nutzer geändert"), 0o644)
	wiki := filepath.Join(w.srv.base.configDir(), "llm-wiki-chats")
	os.MkdirAll(wiki, 0o755)
	os.WriteFile(filepath.Join(wiki, "ses_chat.json"), []byte(`{}`), 0o644)
	// the chat's »Sicherheit« (sicherheit.go)
	os.MkdirAll(w.srv.base.secDir(), 0o700)
	os.WriteFile(w.srv.base.secFile("ses_chat"), []byte(`{"kind":"sperre"}`+"\n"), 0o600)
	return
}

func TestDeleteChatWithWorkFilesIntoTheWastebasket(t *testing.T) {
	w := newDeleteWorld(t)
	work, made, changed, own := w.files(t)
	fetched := filepath.Join(w.chatDir, ".opencode", "quellen", "ses_chat", "123 Vertrag.pdf") // a connector's document (src/quellen.js)
	put(t, fetched, "%PDF")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	printed, others := filepath.Join(w.srv.base.opencodeData(), "shell", "abc", "sh_2942865fe001mkgLA8ilR9UqGT.out"), filepath.Join(w.srv.base.opencodeData(), "shell", "abc", "sh_andererChat000001.out")
	put(t, printed, "ps aux …")
	put(t, others, "anderer Chat")
	// a normal command: nothing in the chat names its file, only the time it ran
	normal := filepath.Join(w.srv.base.opencodeData(), "shell", "abc", "sh_normalerBefehl0001.out")
	put(t, normal, "Testserver")
	ran := time.UnixMilli(1797782109600)
	os.Chtimes(normal, ran, ran)
	done, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Bin: true, Work: true})
	if err != nil {
		t.Fatal(err)
	}
	if exists(fetched) {
		t.Error("a document of a connector stays")
	}
	if exists(printed) || exists(normal) || !exists(others) {
		t.Errorf("what its commands printed stays, or another chat's went: %v %v", exists(printed), exists(others))
	}
	old := w.srv.base.now().Add(-8 * 24 * time.Hour)
	os.Chtimes(others, old, old)
	if n := w.srv.base.tidyShellOutputs(w.srv.base.now()); n != 1 || exists(others) {
		t.Errorf("an old output stays: %d", n)
	}
	if len(w.deleted) != 1 || w.deleted[0] != "ses_chat" {
		t.Errorf("the chat in opencode: %v", w.deleted)
	}
	if exists(work) || done.Work != 2 {
		t.Errorf("work folder stays: %v %+v", exists(work), done)
	}
	for _, f := range []string{made, changed, own} {
		if !exists(f) {
			t.Errorf("results stay without the tick: %s", f)
		}
	}
	if strings.Join(w.pii, ",") != "DELETE /v1/sessions/ses_chat,DELETE /v1/sessions/ses_kind" && strings.Join(w.pii, ",") != "DELETE /v1/sessions/ses_kind,DELETE /v1/sessions/ses_chat" {
		t.Errorf("PII service: %v", w.pii)
	}
	if exists(filepath.Join(w.srv.base.chatFilesDir(), "ses_chat.json")) || exists(filepath.Join(w.srv.base.configDir(), "llm-wiki-chats", "ses_chat.json")) ||
		exists(w.srv.base.secFile("ses_chat")) {
		t.Error("what the device kept about the chat stays")
	}
	// the wastebasket: the chat, its sub-chat, the work folder and the list
	if done.Bin == "" || !strings.HasPrefix(done.Bin, w.srv.base.binDir()) {
		t.Fatalf("wastebasket: %q", done.Bin)
	}
	var list map[string]any
	data, _ := os.ReadFile(filepath.Join(done.Bin, "liste.json"))
	json.Unmarshal(data, &list)
	if list["art"] != "chat" || list["titel"] != "Brief an Frau Muster" || len(list["dateien"].([]any)) != 2 {
		t.Errorf("liste.json: %s", data)
	}
	for _, f := range []string{"chat.json", filepath.Join("kinder", "ses_kind.json"), filepath.Join("1-ses_chat", "auszug.txt"), secBinName} {
		if !exists(filepath.Join(done.Bin, f)) {
			t.Errorf("not in the wastebasket: %s", f)
		}
	}
	chat, _ := os.ReadFile(filepath.Join(done.Bin, "chat.json"))
	if !strings.Contains(string(chat), `"messages"`) || !strings.Contains(string(chat), "Hallo") {
		t.Errorf("chat.json: %s", chat)
	}
	// the chat's folder still holds results: it stays
	if !isDir(w.chatDir) {
		t.Error("chat's folder removed with results in it")
	}
}

func TestDeleteChatWithResultsKeepsWhatTheUserChanged(t *testing.T) {
	w := newDeleteWorld(t)
	_, made, changed, own := w.files(t)
	done, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Work: true, Results: true})
	if err != nil {
		t.Fatal(err)
	}
	if exists(made) || !exists(changed) || !exists(own) || done.Results != 1 || done.Kept != 1 || done.Bin != "" {
		t.Errorf("made %v changed %v own %v %+v", exists(made), exists(changed), exists(own), done)
	}
	if len(done.Problems) != 1 {
		t.Errorf("the user hears of the kept file: %v", done.Problems)
	}
}

func TestDeleteChatEmptiesItsOwnFolder(t *testing.T) {
	w := newDeleteWorld(t)
	_, made, changed, own := w.files(t)
	os.Remove(changed)
	os.Remove(own)
	// Finder was here: its file is none of the user's
	if err := os.WriteFile(filepath.Join(w.chatDir, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Work: true, Results: true}); err != nil {
		t.Fatal(err)
	}
	if exists(made) || isDir(w.chatDir) {
		t.Errorf("the chat's own folder stays empty: %v", isDir(w.chatDir))
	}
}

// The text of a document stayed in the chat's own folder without the document (win-test, Beta 315).
func TestDeleteChatTakesTextVersionsWithoutTheirDocument(t *testing.T) {
	w := newDeleteWorld(t)
	_, made, changed, own := w.files(t) // Brief.docx goes; Tabelle.xlsx (changed) and Eigenes.txt stay
	store := filepath.Join(w.chatDir, "Ergebnisse", ".opencode", "files")
	gone := []string{"Brief.0a1b2c3d.md", "Weg.werte.0a1b2c3d.md", filepath.Join("Mail.0a1b2c3d", "Anhang.md")}
	stay := []string{"Tabelle.0a1b2c3d.md", "Tabelle.werte.0a1b2c3d.md", "Eigenes.0a1b2c3d.md", "Notiz des Nutzers.md", "index.json"}
	for _, f := range append(append([]string{}, gone...), stay...) {
		put(t, filepath.Join(store, f), "Frau Muster")
	}
	if _, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Work: true, Results: true}); err != nil {
		t.Fatal(err)
	}
	for _, f := range gone {
		if exists(filepath.Join(store, f)) {
			t.Errorf("stays without its document: %s", f)
		}
	}
	for _, f := range stay {
		if !exists(filepath.Join(store, f)) {
			t.Errorf("removed although its document is there, or not a text version: %s", f)
		}
	}
	if exists(made) || !exists(changed) || !exists(own) {
		t.Error("a document itself")
	}
	// a folder the user chose is left alone
	kunde := filepath.Join(w.d.home, "Kunde", ".opencode", "files", "Weg.0a1b2c3d.md")
	put(t, kunde, "x")
	if n := w.srv.base.dropTextVersions(filepath.Join(w.d.home, "Kunde")); n != 0 || !exists(kunde) {
		t.Error("touched a folder of the user's")
	}
}

func TestDeleteChatEmptiesItsOwnFolderWithTextVersions(t *testing.T) {
	w := newDeleteWorld(t)
	_, _, changed, own := w.files(t)
	os.Remove(changed)
	os.Remove(own)
	put(t, filepath.Join(w.chatDir, "Ergebnisse", ".opencode", "files", "Brief.0a1b2c3d.md"), "Frau Muster")
	put(t, filepath.Join(w.chatDir, "Ergebnisse", ".opencode", "files", "index.json"), "{}")
	if _, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Work: true, Results: true}); err != nil {
		t.Fatal(err)
	}
	if isDir(w.chatDir) {
		t.Error("only text versions kept the folder")
	}
}

func TestDeleteChatNotWhileItWorks(t *testing.T) {
	w := newDeleteWorld(t)
	work, _, _, _ := w.files(t)
	w.busy = true
	if _, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Bin: true, Work: true}); err == nil || !strings.Contains(err.Error(), "arbeitet gerade") {
		t.Fatalf("busy chat: %v", err)
	}
	if len(w.deleted) != 0 || !exists(work) {
		t.Error("something went while the chat worked")
	}
	if _, err := w.srv.deleteChat("../x", chatDeleteHow{}); err == nil {
		t.Error("odd id accepted")
	}
}

func TestDeleteChatPIIServiceLater(t *testing.T) {
	w := newDeleteWorld(t)
	w.files(t)
	w.piiDown = true
	done, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Work: true})
	if err != nil || !done.PIILater {
		t.Fatalf("%v %+v", err, done)
	}
	if len(w.srv.base.readPIIPending()) != 2 {
		t.Errorf("pending: %v", w.srv.base.readPIIPending())
	}
	w.piiDown = false
	w.srv.base.flushPIIPending(w.srv.base.readPIIPending())
	if len(w.pii) != 2 || exists(w.srv.base.piiPendingFile()) {
		t.Errorf("retried: %v", w.pii)
	}
}

// What a deleted chat leaves in the database (24.12.2026): cleared with the Python of the device, the
// rest untouched, never while a chat works.
func TestDeletedChatsLeaveNothingInTheDatabase(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	w := newDeleteWorld(t)
	e := w.srv.base
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	db := filepath.Join(e.opencodeData(), "opencode.db")
	os.MkdirAll(filepath.Dir(db), 0o755)
	run := func(code string) string {
		out, err := exec.Command(py, "-c", code, db).CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run(`import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute("pragma journal_mode=wal"); c.execute("create table m(id integer, t text)")
c.executemany("insert into m values(?,?)", [(i, ("GEHEIM" if i % 2 else "bleibt") * 400) for i in range(200)]); c.commit(); c.execute("delete from m where id % 2 = 1"); c.commit(); c.close()`)
	left := func() bool { data, _ := os.ReadFile(db); return strings.Contains(string(data), "GEHEIM") }
	if !left() {
		t.Skip("this SQLite clears by itself")
	}
	venv := filepath.Join(e.uEnvDir(), "venv", "bin")
	if runtime.GOOS == "windows" {
		t.Skip("the test's Python is linked")
	}
	os.MkdirAll(venv, 0o755)
	if err := os.Symlink(py, filepath.Join(venv, "python")); err != nil {
		t.Fatal(err)
	}
	if did, err := e.tidyChatDB(); err != nil || !did {
		t.Fatalf("%v %v", did, err)
	}
	if left() || run(`import sqlite3,sys; print(sqlite3.connect(sys.argv[1]).execute("select count(*) from m where t like 'bleibt%'").fetchone()[0])`) != "100" {
		t.Fatal("text of the deleted rows stays, or others went")
	}
	if did, _ := e.tidyChatDB(); did {
		t.Error("again without a reason")
	}
	e.noteChatDeleted()
	w.busy = true
	if did, _ := e.tidyChatDB(); did {
		t.Error("while a chat works")
	}
	w.busy = false
	if did, err := e.tidyChatDB(); err != nil || !did {
		t.Errorf("after a deletion: %v %v", did, err)
	}
}

// opencode's temporary folder: the helpers' folders and the loose files a chat named go with it; folders
// whose chat is long gone with the daily tidying (win-test, Beta 295: 144 of them).
func TestDeleteChatTakesTheTemporaryFiles(t *testing.T) {
	w := newDeleteWorld(t)
	w.files(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	at := func(p ...string) string { return filepath.Join(append([]string{tmp, "opencode"}, p...)...) }
	own, child, loose, folder := at("ses_chat", "a.txt"), at("ses_kind", "b.png"), at("seite1.png"), at("Teile", "1.json")
	other, similar, gone, there := at("ses_anderer", "c.txt"), at("seite1.png2"), at("ses_weg", "d.txt"), at("ses_offen", "e.txt")
	for _, f := range []string{own, child, loose, folder, other, similar, gone, there} {
		put(t, f, "x")
	}
	if _, err := w.srv.deleteChat("ses_chat", chatDeleteHow{Bin: true, Work: true}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{own, child, loose, folder} {
		if exists(f) {
			t.Errorf("stays: %s", f)
		}
	}
	for _, f := range []string{other, similar, gone, there} {
		if !exists(f) {
			t.Errorf("went: %s", f)
		}
	}
	e := w.srv.base
	if n := e.tidyTemp(time.Now()); n != 0 {
		t.Errorf("young folders went: %d", n)
	}
	if n := e.tidyTemp(time.Now().Add(72 * time.Hour)); n != 1 {
		t.Errorf("a folder without a chat stays: %d", n)
	}
	if exists(filepath.Dir(gone)) || !exists(there) {
		t.Errorf("gone %v, there %v", exists(gone), exists(there))
	}
}
