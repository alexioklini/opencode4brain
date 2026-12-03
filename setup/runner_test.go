package main

// A central opencode instance: it fetches its agents and the runs a steward started, runs them,
// reports start and end with the router's run id, and hands the result out only with the
// router's secret.

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunnerRunsWhatTheStewardStarted(t *testing.T) {
	d := newDevice(t)
	var mu sync.Mutex
	var reports []map[string]any
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/runner/poll":
			if r.Header.Get("x-runner-token") != "lrr-test" {
				w.WriteHeader(401)
				return
			}
			commands := `[{"run_id":7,"agent_id":"markt","version":2,"values":{"region":"EU"}}]`
			if len(reports) > 0 {
				commands = `[]`
			}
			fmt.Fprintf(w, `{"runner":{"id":1,"name":"Server Retail","scope":"team:3"},"fetch_secret":"s3cret","etag":"e1",
			 "agents":[{"id":"markt","version":2,"scope":"team:3","name":"Marktbericht","description":"","prompt":"Bericht {{region}}",
			  "inputs":[{"id":"region","label":"Region","type":"text","required":true}],"output":{"type":"text"},
			  "central":{"mode":"schedule","schedule":{"cron":"0 6 * * 1-5","tz":"Europe/Vienna"},"values":{"region":"AT"}}}],
			 "commands":%s}`, commands)
		case "/v1/runner/runs":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			reports = append(reports, body)
			fmt.Fprint(w, `{"run_id":7}`)
		default:
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer router.Close()
	d.setUp(router.URL)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	listen := l.Addr().String()
	l.Close()
	d.expect(d.run("runner", "setup", "--token", "lrr-test", "--url", "http://"+listen, "--listen", listen), exitOK)
	if !strings.Contains(d.out.String(), "Server Retail") {
		t.Fatalf("setup: %s", d.out.String())
	}

	e := d.env()
	r := &centralRunner{e: e, running: map[int]bool{}}
	if err := r.poll(); err != nil {
		t.Fatal(err)
	}
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "runner run markt --trigger schedule") ||
		!strings.Contains(calls, "(brain-central markt@2)") {
		t.Errorf("schedule automation:\n%s", calls)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		mu.Lock()
		n := len(reports)
		mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	if len(reports) < 2 || reports[0]["state"] != "running" || reports[1]["state"] != "done" ||
		reports[1]["run_id"] != float64(7) || reports[1]["run_key"] != "ses_run" {
		t.Fatalf("reports: %v", reports)
	}
	mu.Unlock()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "Bericht EU") {
		t.Errorf("the steward's value did not win:\n%s", calls)
	}
	if strings.Contains(d.read(".brain-setup", "runs.json"), "ses_run") {
		t.Error("a central run went into the device's own history")
	}

	r.serve()
	get := func(secret string) (int, string) {
		for i := 0; i < 50; i++ {
			req, _ := http.NewRequest("GET", "http://"+listen+"/results/ses_run", nil)
			req.Header.Set("Authorization", "Bearer "+secret)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			data, _ := io.ReadAll(res.Body)
			res.Body.Close()
			return res.StatusCode, string(data)
		}
		return 0, ""
	}
	if code, body := get("s3cret"); code != 200 || !strings.Contains(body, "Bericht fertig") {
		t.Errorf("result: %d %s", code, body)
	}
	if code, _ := get("falsch"); code != 401 {
		t.Errorf("result without the secret: %d", code)
	}
}
