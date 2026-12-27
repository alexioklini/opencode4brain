package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// On Windows the empty folder of a deleted chat stays until opencode has started anew: removed while
// opencode watches it, opencode keeps one core busy (win-test, 27.12.2026).
func TestEmptyFolderGoesAfterTheNextStart(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	chats := `[]`
	oc := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/session" {
			fmt.Fprintf(rw, `{"data":%s}`, chats)
			return
		}
		fmt.Fprint(rw, `{"data":{}}`)
	}))
	defer oc.Close()
	service := func(id string) {
		f := e.serviceFiles()[0]
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(fmt.Sprintf(`{"id":%q,"url":%q,"password":"x"}`, id, oc.URL)), 0o600)
		forgetService(ocCached)
	}
	defer func() { forgetService(ocCached) }()
	folder := func(name string) string {
		dir := filepath.Join(d.home, "Brain Agent", "Chats", name)
		if err := os.MkdirAll(filepath.Join(dir, ".opencode", "work"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	service("lauf-1")

	e.goos = "darwin"
	mac := folder("2026-12-27 09.00.00")
	if e.dropIfEmpty(mac); isDir(mac) || len(e.loadEmptyFolders()) != 0 {
		t.Fatal("macOS: the folder goes at once, nothing is noted")
	}

	e.goos = "windows"
	empty, used, full := folder("2026-12-27 10.00.00"), folder("2026-12-27 11.00.00"), folder("2026-12-27 12.00.00")
	os.WriteFile(filepath.Join(full, "Bericht.docx"), []byte("x"), 0o644)
	for _, dir := range []string{empty, empty, used, full} {
		e.dropIfEmpty(dir)
	}
	if !isDir(empty) || len(e.loadEmptyFolders()) != 2 {
		t.Fatalf("Windows: kept and noted once: %v", e.loadEmptyFolders())
	}
	if n := e.tidyEmptyFolders(); n != 0 || !isDir(empty) {
		t.Fatal("the same run of opencode may still watch it")
	}
	os.WriteFile(filepath.Join(used, "neu.txt"), []byte("x"), 0o644) // used again meanwhile
	service("lauf-2")
	chats = fmt.Sprintf(`[{"id":"ses_neu","time":{"created":1},"location":{"directory":%q}}]`, empty)
	if n := e.tidyEmptyFolders(); n != 0 || !isDir(empty) {
		t.Fatal("a new chat works in it")
	}
	chats = `[]`
	if n := e.tidyEmptyFolders(); n != 1 || isDir(empty) || !exists(filepath.Join(used, "neu.txt")) || !isDir(full) {
		t.Fatalf("after the next start only the empty one goes: %d", n)
	}
	if exists(e.emptyFoldersFile()) {
		t.Fatal("nothing left to note")
	}

	// another folder (a work folder) is not one opencode works in: at once
	work := filepath.Join(d.home, "Kunde", ".opencode", "work", "ses_x")
	os.MkdirAll(work, 0o755)
	if e.dropIfEmpty(work); isDir(work) {
		t.Fatal("a work folder goes at once")
	}
	// a project of the same name takes the folder that is still there, no »Kredit (2)«
	first, err := e.makeProjectDir("Kredit")
	if err != nil {
		t.Fatal(err)
	}
	e.dropIfEmpty(first)
	if again, err := e.makeProjectDir("Kredit"); err != nil || again != first || len(e.loadEmptyFolders()) != 0 {
		t.Fatalf("the empty folder is used again: %q, %v", again, err)
	}
	if other, _ := e.makeProjectDir("Kredit"); other == first {
		t.Fatal("a folder in use is never taken")
	}
	// given up after 30 days
	e.saveEmptyFolders([]emptyFolder{{folder("2026-11-01 10.00.00"), "lauf-2", time.Now().Add(-31 * 24 * time.Hour).Format(time.RFC3339)}})
	if e.tidyEmptyFolders(); exists(e.emptyFoldersFile()) {
		t.Fatal("too old: no longer looked at")
	}
}
