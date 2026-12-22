package main

import (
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

// The Unter-Agenten of a chat: listed with state and time, one stopped, the finished tidied.
func TestSubAgents(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	var deleted, stopped []string
	old := time.Now().Add(-time.Hour).UnixMilli()
	var kids []string
	kids = append(kids, fmt.Sprintf(`{"id":"ses_lauf","parentID":"ses_chat","agent":"rechercheur","title":"Marktanalyse (@rechercheur subagent)","time":{"created":%d}}`, time.Now().UnixMilli()-90000))
	now := time.Now().UnixMilli()
	kids = append(kids, fmt.Sprintf(`{"id":"ses_fehl","parentID":"ses_chat","agent":"gremium-saga","outcome":"failed","title":"Meinung","time":{"created":%d,"updated":%d}}`, now-5000, now-1000))
	for i := 0; i < subKeep+3; i++ {
		kids = append(kids, fmt.Sprintf(`{"id":"ses_alt%d","parentID":"ses_chat","agent":"general","outcome":"succeeded","title":"Teil %d","time":{"created":%d,"updated":%d}}`, i, i, old-int64(i)*1000, old-int64(i)*1000+2000))
	}
	oc := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		data := func(v string) { fmt.Fprintf(rw, `{"data":%s}`, v) }
		switch {
		case r.URL.Path == "/api/info":
			data(`{}`)
		case r.URL.Path == "/api/session/active":
			data(`{"ses_lauf":{"type":"running"}}`)
		case r.URL.Path == "/api/session" && r.URL.Query().Get("parentID") == "ses_chat":
			var left []string
			for _, k := range kids {
				gone := false
				for _, x := range deleted {
					gone = gone || strings.Contains(k, `"id":"`+x+`"`)
				}
				if !gone {
					left = append(left, k)
				}
			}
			data("[" + strings.Join(left, ",") + "]")
		case r.URL.Path == "/api/session":
			data(`[]`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/interrupt"):
			stopped = append(stopped, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/session/"), "/interrupt"))
			rw.WriteHeader(204)
		case r.Method == "DELETE":
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/api/session/"))
			rw.WriteHeader(204)
		default:
			rw.WriteHeader(404)
		}
	}))
	defer oc.Close()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	os.MkdirAll(filepath.Join(state, "opencode"), 0o755)
	os.WriteFile(filepath.Join(state, "opencode", "service.json"), []byte(fmt.Sprintf(`{"url":%q,"password":%q}`, oc.URL, fakePassword)), 0o600)
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}

	out, code, msg := srv.subAction("chat/subagents", request{ID: "ses_chat"})
	if msg != "" {
		t.Fatal(code, msg)
	}
	list := out.(map[string]any)["agents"].([]subAgent)
	if len(list) != 1+subKeep || !list[0].Running || list[0].Name != "Rechercheur" || list[0].Task != "Marktanalyse" || list[0].State != "running" {
		t.Fatalf("running first, named, without the agent tag: %+v", list[:2])
	}
	if list[1].State != "failed" || list[1].Name != "Gremium: Saga" {
		t.Fatalf("failed one: %+v", list[1])
	}
	mu.Lock()
	if len(deleted) != 4 { // the oldest beyond the newest subKeep finished
		t.Fatalf("tidied beyond %d: %v", subKeep, deleted)
	}
	mu.Unlock()

	if _, code, _ := srv.subAction("chat/subagents/stop", request{ID: "ses_chat", Sub: "ses_fremd"}); code != 404 {
		t.Fatal("a session of another chat is not stopped", code)
	}
	srv.subAction("chat/subagents/stop", request{ID: "ses_chat", Sub: "ses_lauf"})
	if len(stopped) != 1 || stopped[0] != "ses_lauf" {
		t.Fatal(stopped)
	}
	out, _, _ = srv.subAction("chat/subagents/tidy", request{ID: "ses_chat"})
	left := out.(map[string]any)["agents"].([]subAgent)
	if len(left) != 1 || left[0].ID != "ses_lauf" {
		t.Fatalf("only the running one stays: %+v", left)
	}
}
