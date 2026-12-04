package main

// Against a real LLM router (BRAIN_E2E='{"url":…,"key":…,"anna":…,"max":…,"runner":…}', see
// docs/setup.md 14.2): Max hands an own agent in for his team, Anna (steward) approves it, sets
// it to run on the team's central computer and starts it; the computer runs it; Max sees the
// central run and its result, which the router fetches from the computer.

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func (d *device) routerDevice(url, key, user string) {
	d.t.Helper()
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}},
"config": {"plugins": [], "credentials": []},
"report": {"urlFile": "llmrouter.url", "path": "/v1/devices/report", "keyFile": "llmrouter.key", "userKeyFile": "nutzer.key"}`,
		platformKey(), d.cli("2.4.3")))
	d.write(url+"\n", ".config", "opencode", "llmrouter.url")
	d.write(key+"\n", ".config", "opencode", "llmrouter.key")
	d.write(user+"\n", ".config", "opencode", "nutzer.key")
	d.expect(d.run("update"), exitOK)
}

func call(t *testing.T, e *env, method, path string, body any, out any) int {
	t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	status, answer, err := e.routerCall(method, path, "", data)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if out != nil {
		json.Unmarshal(answer, out)
	}
	if status >= 300 {
		t.Logf("%s %s → %d %s", method, path, status, answer)
	}
	return status
}

func TestEndToEndWithTheRouter(t *testing.T) {
	raw := os.Getenv("BRAIN_E2E")
	if raw == "" {
		t.Skip("BRAIN_E2E not set")
	}
	var cfg struct {
		URL, Key, Anna, Max, Runner string
	}
	json.Unmarshal([]byte(raw), &cfg)

	max := newDevice(t)
	trusted := trustedKeys
	// More devices in one test: all sign with the first one's key.
	another := func() *device {
		d := newDevice(t)
		d.key, trustedKeys = max.key, trusted
		return d
	}
	max.routerDevice(cfg.URL, cfg.Key, cfg.Max)
	em := max.env()
	var me struct {
		Submit  []string `json:"submit"`
		Steward []string `json:"steward"`
	}
	if call(t, em, "GET", "/me", nil, &me) != 200 || len(me.Submit) != 2 || len(me.Steward) != 0 {
		t.Fatalf("max /me: %+v", me)
	}
	team := me.Submit[1]
	def := map[string]any{"id": "marktbericht", "name": "Marktbericht", "description": "Lage am Morgen",
		"inputs": []map[string]any{{"id": "region", "label": "Region", "type": "text", "required": true}},
		"prompt": "Bericht {{region}}", "output": map[string]string{"type": "text"}, "permissions": []any{}}
	var sub struct {
		ID   int    `json:"id"`
		Kind string `json:"kind"`
	}
	if call(t, em, "POST", "/submissions", map[string]any{"scope": team, "definition": def, "note": "für alle im Team"}, &sub) != 201 || sub.Kind != "new" {
		t.Fatalf("submit: %+v", sub)
	}
	if call(t, em, "GET", "/manage", nil, nil) != 403 {
		t.Error("max may manage")
	}

	anna := another()
	anna.routerDevice(cfg.URL, cfg.Key, cfg.Anna)
	ea := anna.env()
	var manage struct {
		Submissions []struct {
			ID         int            `json:"id"`
			Definition map[string]any `json:"definition"`
		} `json:"submissions"`
		Categories []struct{ ID string } `json:"categories"`
		Runners    []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"runners"`
	}
	if call(t, ea, "GET", "/manage", nil, &manage) != 200 || len(manage.Submissions) != 1 || len(manage.Runners) != 1 {
		t.Fatalf("anna /manage: %+v", manage)
	}
	if call(t, ea, "POST", fmt.Sprintf("/manage/submissions/%d/approve", sub.ID), map[string]any{"category": manage.Categories[0].ID, "note": "passt"}, nil) != 200 {
		t.Fatal("approve")
	}
	var mine struct {
		Submissions []struct{ State string } `json:"submissions"`
	}
	call(t, em, "GET", "/submissions/mine", nil, &mine)
	if len(mine.Submissions) == 0 || mine.Submissions[0].State != "approved" {
		t.Errorf("max's submission: %+v", mine)
	}
	// Max's device gets it, as a team agent.
	set, st := em.loadSettings(), em.loadState()
	m, _, _ := loadManifest(set.Sources, set.Channel, st.Serial)
	if _, err := em.syncAgents(m, true); err != nil {
		t.Fatal(err)
	}
	got, err := em.specialAgent("marktbericht")
	if err != nil || got.Scope != team || got.Version != 1 {
		t.Fatalf("on max's device: %+v %v", got, err)
	}

	// The central computer.
	runner := another()
	runner.routerDevice(cfg.URL, cfg.Key, "")
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	listen := l.Addr().String()
	l.Close()
	runner.expect(runner.run("runner", "setup", "--token", cfg.Runner, "--url", "http://"+listen, "--listen", listen), exitOK)
	er := runner.env()
	r := &centralRunner{e: er, running: map[int]bool{}}

	if s := call(t, ea, "PUT", "/manage/agents/marktbericht/central", map[string]any{"runners": []int{manage.Runners[0].ID}, "mode": "manual", "values": map[string]string{"region": "AT"}}, nil); s != 200 {
		t.Fatal("central")
	}
	var run struct {
		RunID int `json:"run_id"`
	}
	if call(t, ea, "POST", "/manage/agents/marktbericht/run", map[string]any{"runner_id": manage.Runners[0].ID, "values": map[string]string{"region": "EU"}}, &run) != 200 || run.RunID == 0 {
		t.Fatalf("run: %+v", run)
	}
	if err := r.poll(); err != nil {
		t.Fatal(err)
	}
	r.serve()
	type central struct {
		ID         int    `json:"id"`
		State      string `json:"state"`
		RunnerName string `json:"runner_name"`
	}
	var runs struct{ Runs []central }
	deadline := time.Now().Add(30 * time.Second)
	for {
		call(t, em, "GET", "/central/runs", nil, &runs)
		if (len(runs.Runs) > 0 && runs.Runs[0].State == "done") || time.Now().After(deadline) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if len(runs.Runs) != 1 || runs.Runs[0].State != "done" || runs.Runs[0].RunnerName != "Server Retail" || runs.Runs[0].ID != run.RunID {
		t.Fatalf("max's central runs: %+v", runs)
	}
	var result struct{ Text string }
	if call(t, em, "GET", fmt.Sprintf("/central/runs/%d/result", run.RunID), nil, &result) != 200 || !strings.Contains(result.Text, "Bericht fertig") {
		t.Fatalf("result: %+v", result)
	}
	if calls := runner.read("fake", "calls"); !strings.Contains(calls, "Bericht EU") {
		t.Errorf("the run's value:\n%s", calls)
	}
	var audit struct {
		Audit []struct{ Action string } `json:"audit"`
	}
	call(t, ea, "GET", "/manage", nil, &audit)
	actions := []string{}
	for _, a := range audit.Audit {
		actions = append(actions, a.Action)
	}
	for _, want := range []string{"submit", "approve", "central", "run"} {
		if !strings.Contains(strings.Join(actions, ","), want) {
			t.Errorf("audit lacks %s: %v", want, actions)
		}
	}
}

// Max shares an own agent with Anna by her name (as the LLM does with »agents local share«);
// Anna takes it as her own draft.
func TestEndToEndSharingWithAColleague(t *testing.T) {
	raw := os.Getenv("BRAIN_E2E")
	if raw == "" {
		t.Skip("BRAIN_E2E not set")
	}
	var cfg struct{ URL, Key, Anna, Max string }
	json.Unmarshal([]byte(raw), &cfg)
	max := newDevice(t)
	trusted := trustedKeys
	max.routerDevice(cfg.URL, cfg.Key, cfg.Max)
	em := max.env()
	anna := newDevice(t)
	anna.key, trustedKeys = max.key, trusted
	anna.routerDevice(cfg.URL, cfg.Key, cfg.Anna)
	ea := anna.env()
	var who struct {
		User struct {
			DisplayName string `json:"display_name"`
		} `json:"user"`
	}
	call(t, ea, "GET", "/me", nil, &who)
	em.saveLocalDraft(specialAgent{ID: "geteilt-e2e", Name: "Geteilt E2E", Prompt: "Hallo", Output: agentOutput{Type: "text"}}, "")
	res, err := em.shareLocal("geteilt-e2e", []string{who.User.DisplayName}, "zum Ausprobieren")
	if err != nil || fmt.Sprint(res["shared_with"]) != "["+who.User.DisplayName+"]" {
		t.Fatalf("share: %v %v", res, err)
	}
	if _, err := em.shareLocal("geteilt-e2e", []string{"niemand-xyz"}, ""); err == nil || !strings.Contains(err.Error(), "Niemanden") {
		t.Errorf("unknown name: %v", err)
	}
	var box struct {
		Incoming []struct {
			ID         int          `json:"id"`
			FromName   string       `json:"from_name"`
			Note       string       `json:"note"`
			Definition specialAgent `json:"definition"`
		} `json:"incoming"`
	}
	call(t, ea, "GET", "/shares", nil, &box)
	var mine *struct {
		ID         int          `json:"id"`
		FromName   string       `json:"from_name"`
		Note       string       `json:"note"`
		Definition specialAgent `json:"definition"`
	}
	for i := range box.Incoming {
		if box.Incoming[i].Definition.ID == "geteilt-e2e" {
			mine = &box.Incoming[i]
		}
	}
	if mine == nil || mine.Note != "zum Ausprobieren" {
		t.Fatalf("anna's shares: %+v", box)
	}
	var taken struct {
		Definition specialAgent `json:"definition"`
		FromName   string       `json:"from_name"`
	}
	if call(t, ea, "POST", fmt.Sprintf("/shares/%d/accept", mine.ID), nil, &taken) != 200 {
		t.Fatal("accept")
	}
	l, err := ea.adoptShared(taken.Definition, taken.FromName)
	if err != nil || l.Draft.Prompt != "Hallo" || l.Live != nil || !strings.HasPrefix(l.From, sharedFrom) {
		t.Fatalf("adopt: %+v %v", l, err)
	}
}
