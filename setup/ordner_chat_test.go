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
)

// The added folders of a chat are two rules each; other rules stay; changing one replaces it.
func TestChatFolderRules(t *testing.T) {
	other := json.RawMessage(`{"action":"skill","resource":"office-files","effect":"deny"}`)
	rules := withFolder([]json.RawMessage{other}, "/Users/anna/Akten", true, false, false)
	rules = withFolder(rules, "/Users/anna/Vorlagen", false, true, false)
	got := folderRules(rules)
	if len(got) != 2 || got[0].Path != "/Users/anna/Akten" || !got[0].Write || got[1].Path != "/Users/anna/Vorlagen" || got[1].Write || !got[1].Flat || got[0].Flat {
		t.Fatalf("folders: %+v", got)
	}
	rules = withFolder(rules, "/Users/anna/Akten", false, false, false) // now read-only
	rules = withFolder(rules, "/Users/anna/Vorlagen", false, false, true)
	got = folderRules(rules)
	if len(got) != 1 || got[0].Write || string(rules[0]) != string(other) || len(rules) != 3 {
		t.Fatalf("after change: %+v %s", got, rules)
	}
}

// A folder switched off has no rule (closed like any folder not listed) and stays in the list from
// the chat's metadata; switching it on brings back its choice.
func TestChatFolderOff(t *testing.T) {
	meta := map[string]any{"kept": true}
	if withOffFolder(meta, "/a", true, false, false) != nil {
		t.Fatal("nothing to change, yet a change")
	}
	m := withOffFolder(meta, "/a", false, true, true)
	m = roundTrip(t, m)
	if m["kept"] != true || withOffFolder(m, "/a", false, true, true) != nil {
		t.Fatalf("off: %v", m)
	}
	rules := withFolder(nil, "/b", true, false, false)
	got := chatFolderList(rules, m)
	if len(got) != 2 || got[0].Path != "/a" || !got[0].Off || got[0].Write || !got[0].Flat || got[1].Path != "/b" || got[1].Off {
		t.Fatalf("list: %+v", got)
	}
	m = roundTrip(t, withOffFolder(m, "/a", false, true, false))
	if len(offFolders(m)) != 0 || m["kept"] != true {
		t.Fatalf("on again: %v", m)
	}
}

func roundTrip(t *testing.T, m map[string]any) map[string]any {
	raw, _ := json.Marshal(m)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The window's switch »Verwenden«: off takes the folder's rules away and keeps it in the list, on
// gives them back as they were; »Nicht mehr freigeben« forgets it either way.
func TestChatFolderSwitch(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	session := map[string]any{"id": "s-ord", "permissions": []any{}, "metadata": map[string]any{"kept": true}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/info":
			fmt.Fprint(w, `{"data":{}}`)
		case r.URL.Path == "/api/session" && r.Method == "GET":
			fmt.Fprint(w, `{"data":[]}`)
		case r.URL.Path == "/api/session/s-ord" && r.Method == "GET":
			raw, _ := json.Marshal(session)
			fmt.Fprintf(w, `{"data":%s}`, raw)
		case r.URL.Path == "/api/session/s-ord" && r.Method == "PATCH":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			for k, v := range body {
				session[k] = v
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
	akten := d.path("Akten")
	os.MkdirAll(akten, 0o755)
	call := func(req request) []chatFolder {
		t.Helper()
		req.ID = "s-ord"
		rec := httptest.NewRecorder()
		app.chatFolders(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%+v: %d %s", req, rec.Code, rec.Body)
		}
		var res struct{ Folders []chatFolder }
		json.Unmarshal(rec.Body.Bytes(), &res)
		return res.Folders
	}
	rulesNow := func() string {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := json.Marshal(session["permissions"])
		return string(raw)
	}

	got := call(request{Dir: akten, Write: false, Flat: true})
	if len(got) != 1 || got[0].Off || !strings.Contains(rulesNow(), "external_directory") {
		t.Fatalf("added: %+v %s", got, rulesNow())
	}
	got = call(request{Dir: akten, Write: false, Flat: true, Off: true})
	if len(got) != 1 || !got[0].Off || got[0].Write || !got[0].Flat || strings.Contains(rulesNow(), "Akten") {
		t.Fatalf("off: %+v %s", got, rulesNow())
	}
	if got = call(request{}); len(got) != 1 || !got[0].Off {
		t.Fatalf("listed: %+v", got)
	}
	got = call(request{Dir: akten, Write: false, Flat: true})
	if len(got) != 1 || got[0].Off || folderRules(rawRules(t, rulesNow()))[0].Write || !strings.Contains(rulesNow(), "Akten/*/*") {
		t.Fatalf("on again: %+v %s", got, rulesNow())
	}
	// only a folder of the list or of a chat opens, not just any place
	privat := d.path("Privat")
	os.MkdirAll(privat, 0o755)
	rec := httptest.NewRecorder()
	app.chatFolders(rec, request{ID: "s-ord", Dir: privat, Open: true})
	if rec.Code != 400 {
		t.Errorf("opened a folder of no chat: %d", rec.Code)
	}
	// the chat's results and work folder: not there yet, nothing opens and nothing is made
	for _, place := range []string{"results", "work"} {
		rec = httptest.NewRecorder()
		app.chatFolders(rec, request{ID: "s-ord", Place: place})
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"opened":false`) {
			t.Errorf("%s not there: %d %s", place, rec.Code, rec.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(d.home, "Documents", "opencode")); !os.IsNotExist(err) {
		t.Error("the results folder was made")
	}
	rec = httptest.NewRecorder()
	app.chatFolders(rec, request{ID: "s-ord", Place: "anderswo"})
	if rec.Code != 400 {
		t.Errorf("unknown place: %d", rec.Code)
	}
	call(request{Dir: akten, Off: true})
	if got = call(request{Dir: akten, Remove: true}); len(got) != 0 {
		t.Fatalf("removed: %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if meta := session["metadata"].(map[string]any); meta["kept"] != true {
		t.Errorf("other metadata lost: %v", meta)
	}
}

func rawRules(t *testing.T, s string) []json.RawMessage {
	var out []json.RawMessage
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
