package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// What stays of a deleted chat in opencode's database. opencode deletes the rows; their text stays in
// freed pages of opencode.db and in its write-ahead log (measured 24.12.2026: 354 places of an invented
// text after the chat was gone, none after VACUUM and an emptied log – also with the service running,
// the other chats untouched). Go has no SQLite here; the devices' Python environment has.
//
// Once after the first start with this version, then on the daily tidying after chats were deleted, and
// right after a data protection deletion. Never while a chat works (the database is locked for the
// moment it takes), and only with room for the copy SQLite makes.

const chatDBScript = `
import os, shutil, sqlite3, sys
p = sys.argv[1]
size = os.path.getsize(p) + (os.path.getsize(p + "-wal") if os.path.exists(p + "-wal") else 0)
if shutil.disk_usage(os.path.dirname(p)).free < size * 2 + 200 * 1024 * 1024:
    sys.exit("zu wenig Platz")
c = sqlite3.connect(p, timeout=15, isolation_level=None)
c.execute("VACUUM")
busy = c.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()[0]
c.close()
print("spaeter" if busy else "ok")
`

type chatDBState struct {
	Pending bool   `json:"offen"`
	Last    string `json:"zuletzt,omitempty"`
}

func (e *env) chatDBFile() string { return filepath.Join(e.base, "chat-datenbank.json") }

func (e *env) loadChatDB() chatDBState {
	s := chatDBState{Pending: true} // a device that never did it: what was deleted before
	if data, err := os.ReadFile(e.chatDBFile()); err == nil {
		s = chatDBState{}
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (e *env) saveChatDB(s chatDBState) {
	data, _ := json.Marshal(s)
	writeAtomic(e.chatDBFile(), data, 0o600)
}

// noteChatDeleted: the database has something to clear.
func (e *env) noteChatDeleted() {
	s := e.loadChatDB()
	s.Pending = true
	e.saveChatDB(s)
}

// tidyChatDB clears what deleted chats left in the database; false: nothing to do, or later.
func (e *env) tidyChatDB() (bool, error) {
	s := e.loadChatDB()
	db := filepath.Join(e.opencodeData(), "opencode.db")
	if !s.Pending || !exists(db) {
		return false, nil
	}
	var active map[string]json.RawMessage
	if err := e.oc("GET", "/api/session/active", nil, &active); err != nil || len(active) > 0 {
		return false, nil
	}
	python, err := e.uPython()
	if err != nil {
		return false, nil // the environment is not set up yet
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python[0], append(append([]string{}, python[1:]...), "-I", "-c", chatDBScript, db)...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("Chat-Datenbank nicht geräumt: %v", lastLine(string(out), err))
	}
	if strings.TrimSpace(string(out)) != "ok" {
		return false, nil // somebody still reads: next time
	}
	e.saveChatDB(chatDBState{Last: e.now().Format(time.RFC3339)})
	return true, nil
}

// chatDBTurn: the update service tries once an hour while something is pending (a chat at work puts it off).
func (a *agent) chatDBTurn(now time.Time) {
	if now.Sub(a.dbTried) < time.Hour {
		return
	}
	a.dbTried = now
	if did, err := a.e.tidyChatDB(); err != nil {
		a.e.say("%v", err)
	} else if did {
		a.e.say("Chat-Datenbank geräumt")
	}
}
