package main

// The manifest comes from the router first – fresh where GitHub's copy may be minutes old – and
// from the sources when the router has none, an invalid one or is not there.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestManifestFromTheRouterFirst(t *testing.T) {
	d := newDevice(t)
	body := `"opencode": {"version": "2.4.3", "files": {}}, "config": {"plugins": [], "credentials": []}`
	d.publish(5, body)
	newer, _ := os.ReadFile(filepath.Join(d.source, "stable.json"))
	newerSig, _ := os.ReadFile(filepath.Join(d.source, "stable.json.sig"))
	d.publish(4, body) // the source still has the older state
	var asked []string
	broken := false
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.Header.Get("Authorization"))
		switch {
		case broken:
			w.Write([]byte("kaputt"))
		case r.URL.Path == "/v1/updates/stable.json":
			w.Write(newer)
		case r.URL.Path == "/v1/updates/stable.json.sig":
			w.Write(newerSig)
		default:
			w.WriteHeader(404)
		}
	}))
	defer router.Close()
	d.write(router.URL+"\n", ".config", "opencode", "llmrouter.url")
	d.write("lr-geraet\n", ".config", "opencode", "llmrouter.key")
	d.env()
	if _, err := newEnv(); err != nil {
		t.Fatal(err)
	}
	m, _, err := loadManifest([]string{d.source}, "stable", 0)
	if err != nil || m.Serial != 5 || m.source != d.source {
		t.Fatalf("from the router: %+v %v", m, err)
	}
	if len(asked) != 2 || !strings.HasSuffix(asked[0], "Bearer lr-geraet") {
		t.Errorf("asked: %v", asked)
	}
	broken = true
	if m, _, err := loadManifest([]string{d.source}, "stable", 0); err != nil || m.Serial != 4 {
		t.Errorf("a broken router: %+v %v", m, err)
	}
}

// A copy on the router that somebody forgot to renew does not hide a newer state for long.
func TestAStaleRouterCopyDoesNotHideANewerState(t *testing.T) {
	d := newDevice(t)
	body := `"opencode": {"version": "2.4.3", "files": {}}, "config": {"plugins": [], "credentials": []}`
	d.publish(4, body)
	old, _ := os.ReadFile(filepath.Join(d.source, "stable.json"))
	oldSig, _ := os.ReadFile(filepath.Join(d.source, "stable.json.sig"))
	d.publish(5, body)
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/updates/stable.json":
			w.Write(old)
		case "/v1/updates/stable.json.sig":
			w.Write(oldSig)
		default:
			w.WriteHeader(404)
		}
	}))
	defer router.Close()
	d.write(router.URL+"\n", ".config", "opencode", "llmrouter.url")
	d.write("lr-geraet\n", ".config", "opencode", "llmrouter.key")
	d.env()
	sourcesAsked = time.Time{}
	m, problems, err := loadManifest([]string{d.source}, "stable", 0)
	if err != nil || m.Serial != 5 || m.fromRouter || len(problems) != 1 {
		t.Fatalf("the newer state of the source: %+v %v %v", m, problems, err)
	}
	// Asked again within sourcesEvery: the router's copy, marked as such.
	if m, _, err := loadManifest([]string{d.source}, "stable", 0); err != nil || m.Serial != 4 || !m.fromRouter {
		t.Fatalf("between the looks at the source: %+v %v", m, err)
	}
}

// A download that stops sending is broken off instead of stalling the update service.
func TestADownloadThatHangsIsBrokenOff(t *testing.T) {
	defer func(d time.Duration) { downloadIdle = d }(downloadIdle)
	downloadIdle = 200 * time.Millisecond
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("erste Bytes"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer server.Close()
	defer close(release)
	r, err := openURL(server.URL + "/datei")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = io.ReadAll(r)
	r.Close()
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("not broken off: %v after %s", err, time.Since(start))
	}
}

// A lock left by a run whose process is gone does not hold updates up.
func TestALockOfADeadRunIsTakenOver(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	os.MkdirAll(e.base, 0o755)
	os.WriteFile(filepath.Join(e.base, "lock"), []byte("999999\n"), 0o600)
	unlock, err := e.lock()
	if err != nil {
		t.Fatalf("dead run: %v", err)
	}
	if _, err := e.lock(); err == nil {
		t.Error("a living run's lock was taken")
	}
	unlock()
}

// A new brain-setup that does not start, or is not the version it claims, is not put in place.
func TestANewProgramMustStartBeforeItReplacesTheOld(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	d := newDevice(t)
	e := d.env()
	if err := e.tryProgram([]byte("#!/bin/sh\necho brain-setup 9.9.9\n"), "9.9.9"); err != nil {
		t.Errorf("a good one: %v", err)
	}
	if err := e.tryProgram([]byte("#!/bin/sh\necho brain-setup 9.9.8\n"), "9.9.9"); err == nil {
		t.Error("the wrong version")
	}
	if err := e.tryProgram([]byte("#!/bin/sh\nexit 2\n"), "9.9.9"); err == nil {
		t.Error("one that does not start")
	}
}

// A manifest published as two files is invalid for a moment (new manifest, old signature): the
// last good one stands in for a short spell, so the window shows no »Problem« before each update.
func TestManifestHalfPublishedKeepsTheLastOne(t *testing.T) {
	d := newDevice(t)
	body := `"opencode": {"version": "2.4.3", "files": {}}, "config": {"plugins": [], "credentials": []}`
	d.publish(4, body)
	oldSig, _ := os.ReadFile(filepath.Join(d.source, "stable.json.sig"))
	d.env()
	if _, err := newEnv(); err != nil {
		t.Fatal(err)
	}
	manifestFallback = true
	defer func() { manifestFallback = false }()
	if m, _, err := loadManifest([]string{d.source}, "stable", 0); err != nil || m.Serial != 4 {
		t.Fatalf("first: %+v %v", m, err)
	}
	d.publish(5, body)
	os.WriteFile(filepath.Join(d.source, "stable.json.sig"), oldSig, 0o644) // half published
	m, problems, err := loadManifest([]string{d.source}, "stable", 0)
	if err != nil || m.Serial != 4 || len(problems) == 0 {
		t.Fatalf("half published: %+v %v %v", m, problems, err)
	}
	m.Config.Plugins = append(m.Config.Plugins, []byte(`"changed by a caller"`))
	d.publish(5, body)
	if m, _, err := loadManifest([]string{d.source}, "stable", 0); err != nil || m.Serial != 5 {
		t.Fatalf("whole again: %+v %v", m, err)
	}
	// a failure that lasts is shown
	os.WriteFile(filepath.Join(d.source, "stable.json.sig"), oldSig, 0o644)
	old := manifestHold
	manifestHold = 0
	defer func() { manifestHold = old }()
	if _, _, err := loadManifest([]string{d.source}, "stable", 0); err == nil {
		t.Fatal("a lasting failure must be an error")
	}
}
