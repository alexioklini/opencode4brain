package main

// Specialised agents on a device: the router's list becomes the app's file, a command for the
// normal chat and an opencode automation per scheduled agent; nothing changes while the router
// answers 304.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestFillAndFileName(t *testing.T) {
	v := map[string]string{"vorname": "Maria", "format": "pdf"}
	if got := fill("{{vorname}} {{nachname|unbekannt}}.{{ format }}", v); got != "Maria unbekannt.pdf" {
		t.Fatalf("fill: %q", got)
	}
	if got := fileName(`KYC_Van der/Bellen: "Ö"`); got != "KYC_Van_der_Bellen_Ö" {
		t.Fatalf("fileName: %q", got)
	}
}

const routerAgents = `{"etag":"e1","categories":[{"id":"compliance","name":"Compliance","position":1}],"agents":[
 {"id":"kyc","version":3,"category":"compliance","name":"KYC","description":"Vorprüfung","prompt":"Prüfe {{vorname}}","inputs":[{"id":"vorname","label":"Vorname","type":"text","required":true}],"output":{"type":"text"}},
 {"id":"markt","version":1,"category":"compliance","name":"Marktbericht","description":"wöchentlich","prompt":"Bericht","inputs":[],"output":{"type":"text"},
  "run":{"mode":"schedule","schedule":{"cron":"0 7 * * 1","tz":"Europe/Vienna"}}}]}`

func TestAgentsComeFromTheRouter(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	var fetches []string
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/agents":
			fetches = append(fetches, r.Header.Get("If-None-Match")+"|"+r.Header.Get("x-user-token")+"|"+r.URL.Query().Get("device_id"))
			if r.Header.Get("If-None-Match") == "e1" {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			fmt.Fprint(w, routerAgents)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer router.Close()
	d.setUp(router.URL)
	// A command the user wrote with the same name as an agent stays.
	d.write("---\ndescription: mein eigener\n---\nhallo\n", ".config", "opencode", "commands", "markt.md")
	// An automation of an agent that is gone.
	d.write(`{"data":[{"id":"aut_old","name":"Brain-Agent Alt (brain-agent alt@1)","status":"active"},{"id":"aut_user","name":"Meine Erinnerung","status":"active"}]}`, "fake", "automations")

	e := d.env()
	m, _, err := loadManifest(e.loadSettings().Sources, e.loadSettings().Channel, 0)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := e.syncAgents(m, false)
	if err != nil || !changed {
		t.Fatalf("first sync: %v %v", changed, err)
	}
	defs, _ := e.specialAgents()
	if len(defs) != 2 || defs[0].ID != "kyc" || defs[0].Version != 3 || defs[1].Run.Mode != "schedule" {
		t.Fatalf("definitions: %+v", defs)
	}
	cmd := d.read(".config", "opencode", "commands", "kyc.md")
	for _, want := range []string{"description: \"KYC – Vorprüfung\"", commandMark, "question", "- Vorname (`vorname`, Pflicht)", "Prüfe {{vorname}}"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command lacks %q:\n%s", want, cmd)
		}
	}
	if got := d.read(".config", "opencode", "commands", "markt.md"); !strings.Contains(got, "mein eigener") {
		t.Errorf("the user's command was replaced: %s", got)
	}
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "experimental.automation.delete --param automationID=aut_old") || strings.Contains(calls, "aut_user") {
		t.Errorf("deleted the wrong automations:\n%s", calls)
	}
	if !strings.Contains(calls, `experimental.automation.create --data {"action":{"command":`) ||
		!strings.Contains(calls, `agents run markt --trigger schedule","type":"shell"}`) ||
		!strings.Contains(calls, `"name":"Brain-Agent Marktbericht (brain-agent markt@1)"`) ||
		!strings.Contains(calls, `"trigger":{"cron":"0 7 * * 1","type":"cron","tz":"Europe/Vienna"}`) {
		t.Errorf("schedule automation:\n%s", calls)
	}

	// Unchanged at the router: 304, nothing written.
	os.Remove(d.path(".config", "opencode", "commands", "kyc.md"))
	if changed, err := e.syncAgents(m, false); err != nil || changed {
		t.Fatalf("second sync: %v %v", changed, err)
	}
	if exists(d.path(".config", "opencode", "commands", "kyc.md")) {
		t.Error("304 wrote the commands again")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fetches) != 2 || !strings.HasPrefix(fetches[0], "||") || !strings.HasPrefix(fetches[1], "e1||") || strings.HasSuffix(fetches[0], "|") {
		t.Errorf("fetches: %q", fetches)
	}

	// The agent is taken away: its command goes, the user's stays.
	router.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"etag":"e2","categories":[],"agents":[]}`)
	})
	d.write("---\n"+commandMark+" kyc -->\n", ".config", "opencode", "commands", "kyc.md")
	if _, err := e.syncAgents(m, false); err != nil {
		t.Fatal(err)
	}
	if exists(d.path(".config", "opencode", "commands", "kyc.md")) || !exists(d.path(".config", "opencode", "commands", "markt.md")) {
		t.Error("commands after the agent was taken away")
	}
}

func TestRouterModelBecomesTheOpencodeKey(t *testing.T) {
	d := newDevice(t)
	d.write(`{
  // opencode.json with comments
  "provider": {"llmrouter": {"models": {"epos-5.3-moa": {"id": "glm-5.3"}, "epos-5.3": {"id": "glm-5.3"}, "canto-4": {"id": "qwen"}}}}
}`, ".config", "opencode", "opencode.json")
	e := d.env()
	for in, want := range map[string]string{
		`{"id":"glm-5.3","providerID":"llmrouter","variant":"high"}`: `{"id":"epos-5.3","providerID":"llmrouter","variant":"high"}`,
		`{"id":"canto-4","providerID":"llmrouter"}`:                  `{"id":"canto-4","providerID":"llmrouter"}`,
		`{"id":"unbekannt","providerID":"llmrouter"}`:                `{"id":"unbekannt","providerID":"llmrouter"}`,
	} {
		if got := string(e.opencodeModel([]byte(in))); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}
