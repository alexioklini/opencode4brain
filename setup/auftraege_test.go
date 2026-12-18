package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A deleted person: the router's job takes every chat for good, the wastebasket, the notes and
// the user key; the router hears »in-arbeit« and then »beantwortet« with the counts.
func TestJobEraseUser(t *testing.T) {
	w := newDeleteWorld(t)
	e := w.srv.base
	os.MkdirAll(filepath.Join(e.binDir(), "2026-12-17", "x"), 0o700)
	os.WriteFile(filepath.Join(e.binDir(), "2026-12-17", "x", "liste.json"), []byte(`{}`), 0o600)
	os.WriteFile(filepath.Join(e.configDir(), "nutzer.key"), []byte("geheim\n"), 0o600)
	os.WriteFile(e.keptFile(), []byte(`["ses_alt"]`), 0o600)
	os.MkdirAll(e.secDir(), 0o700)
	os.WriteFile(e.secFile("ses_weg"), []byte(`{"kind":"sperre"}`+"\n"), 0o600) // a chat deleted past Brain

	var mu sync.Mutex
	var answers []string
	router := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/devices/jobs":
			fmt.Fprint(rw, `{"auftraege":[{"id":"j1","art":"nutzer-loeschen","nutzlast":{"user_id":7,"ergebnisse":false}},{"id":"j2","art":"dsgvo-suche","nutzlast":{}}]}`)
		case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/v1/devices/jobs/"):
			body, _ := io.ReadAll(r.Body)
			answers = append(answers, strings.TrimPrefix(r.URL.Path, "/v1/devices/jobs/")+" "+r.URL.Query().Get("device_id")+" "+string(body))
			fmt.Fprint(rw, `{"ok":true}`)
		default:
			rw.WriteHeader(404)
		}
	}))
	defer router.Close()
	os.WriteFile(filepath.Join(e.configDir(), "llmrouter.url"), []byte(router.URL+"\n"), 0o600)
	os.WriteFile(filepath.Join(e.configDir(), "llmrouter.key"), []byte("lr-x\n"), 0o600)
	call := &serviceCall{URLFile: "llmrouter.url", KeyFile: "llmrouter.key", Path: "/v1/devices/command"}
	a := &agent{e: e, jobs: newJobRunner()}
	var list struct {
		Jobs []deviceJob `json:"auftraege"`
	}
	if err := e.call(&serviceCall{URLFile: "llmrouter.url", KeyFile: "llmrouter.key", Path: "/v1/devices/jobs"}, "GET", "", nil, &list); err != nil || len(list.Jobs) != 2 {
		t.Fatalf("jobs: %v %+v", err, list)
	}
	jc := *call
	jc.Path = "/v1/devices/jobs"
	for _, j := range list.Jobs {
		a.jobs.running[j.ID] = true
		a.runJob(jc, "dev-1", j)
	}
	if len(w.deleted) != 2 {
		t.Errorf("chats deleted: %v", w.deleted)
	}
	for _, p := range []string{e.binDir(), filepath.Join(e.configDir(), "nutzer.key"), e.keptFile(), e.secDir()} {
		if exists(p) {
			t.Errorf("still there: %s", p)
		}
	}
	got := strings.Join(answers, "\n")
	if !strings.Contains(got, `j1 dev-1 {"detail":"","stand":"in-arbeit"}`) ||
		!strings.Contains(got, `"ergebnis":{"chats":2,"arbeitsdateien":0,"ergebnisse":0,"papierkorb":true}`) ||
		!strings.Contains(got, `"stand":"beantwortet"`) ||
		!strings.Contains(got, `j2 dev-1 {"detail":"Anfrage unvollständig","stand":"fehler"}`) {
		t.Errorf("answers:\n%s", got)
	}
	if len(a.jobs.running) != 0 {
		t.Errorf("still marked running: %v", a.jobs.running)
	}
	a.jobNotes()
	if n := a.info.Notice; n == nil || n.Kind != "cleanup" || n.Title != "Daten gelöscht" {
		t.Errorf("notice: %+v", a.info.Notice)
	}
	// a job without a person does nothing
	if _, err := e.jobEraseUser(json.RawMessage(`{}`)); err == nil {
		t.Error("no person, no deletion")
	}
}

func TestJobsCallBesideCommands(t *testing.T) {
	m := &manifest{Report: &serviceCall{URLFile: "llmrouter.url", KeyFile: "llmrouter.key", Path: "/v1/devices/report"}}
	if c := jobsCall(m); c == nil || c.Path != "/v1/devices/jobs" {
		t.Fatalf("%+v", c)
	}
	if jobsCall(nil) != nil {
		t.Fatal("no manifest, no jobs")
	}
}
