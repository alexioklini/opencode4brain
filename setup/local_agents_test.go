package main

// Own agents and executions: a draft goes live as a version, gets a /command, and an execution on
// a schedule becomes an opencode automation that runs »agents exec«; a router agent keeps its
// command name; runs of own agents are not reported.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnAgentGoesLive(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()

	draft := specialAgent{ID: "brief", Name: "Brief", Prompt: "Schreibe an {{name}}",
		Inputs: []agentInput{{ID: "name", Label: "Name", Type: "text", Required: true}}, Output: agentOutput{Type: "text"}}
	if _, err := e.saveLocalDraft(draft, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.findAgent("local:brief", false); err == nil {
		t.Fatal("a draft that was never live is startable")
	}
	test, err := e.findAgent("local:brief", true)
	if err != nil || !test.Draft || test.Version != 1 || agentKey(*test) != "local:brief" {
		t.Fatalf("test of the draft: %+v %v", test, err)
	}
	if _, err := e.goLive("brief", "erste"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.goLive("brief", ""); err == nil {
		t.Error("an unchanged draft went live again")
	}
	live, err := e.findAgent("local:brief", false)
	if err != nil || live.Version != 1 || live.Scope != localScope {
		t.Fatalf("live: %+v %v", live, err)
	}
	e.syncLocal()
	if cmd := d.read(".config", "opencode", "commands", "brief.md"); !strings.Contains(cmd, "Schreibe an {{name}}") {
		t.Errorf("no command for the own agent:\n%s", cmd)
	}

	// Incomplete definitions do not go live.
	bad := specialAgent{ID: "leer", Inputs: []agentInput{{ID: "1x", Type: "select"}}, Output: agentOutput{Type: "file"}}
	e.saveLocalDraft(bad, "")
	_, err = e.goLive("leer", "")
	if p, ok := err.(problemList); !ok || len(p) < 5 {
		t.Errorf("problems of an incomplete draft: %v", err)
	}

	// An execution on a schedule: an automation that runs »agents exec«.
	x, err := e.saveExecution(localExecution{Agent: "local:brief", Mode: "schedule",
		Schedule: &agentSchedule{Cron: "0 8 * * 1-5"}, Values: map[string]string{"name": "Team"}})
	if err != nil {
		t.Fatal(err)
	}
	if x.Schedule.TZ != "Europe/Vienna" || x.Name != "Brief" {
		t.Errorf("defaults of the execution: %+v", x)
	}
	if _, err := e.saveExecution(localExecution{Agent: "local:brief", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 8 * * 1-5"}}); err == nil {
		t.Error("a schedule without the required value was taken")
	}
	e.syncLocal()
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "agents exec "+x.ID+" --trigger schedule") ||
		!strings.Contains(calls, `"name":"Brain-Agent Brief (brain-exec `+x.ID+`@l1)"`) {
		t.Errorf("automation of the execution:\n%s", calls)
	}

	// The automation is there; deleting the execution deletes it.
	list, _ := json.Marshal(map[string]any{"data": []automationInfo{{ID: "aut_x", Name: "Brain-Agent Brief (brain-exec " + x.ID + "@l1)", Status: "active"}}})
	d.write(string(list), "fake", "automations")
	if err := e.deleteExecution(x.ID); err != nil {
		t.Fatal(err)
	}
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "experimental.automation.delete --param automationID=aut_x") {
		t.Errorf("automation of a deleted execution stays:\n%s", calls)
	}
}

func TestCommandNamesAndCopies(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	d.write(routerAgents, ".config", "opencode", agentsFile)
	// An own agent with the id of a router agent: the router's command stays.
	own := specialAgent{ID: "kyc", Name: "Mein KYC", Prompt: "anders", Output: agentOutput{Type: "text"}}
	e.saveLocalDraft(own, "")
	e.goLive("kyc", "")
	router, _ := e.specialAgents()
	names := []string{}
	for _, a := range e.commandAgents(router) {
		names = append(names, agentKey(a))
	}
	if strings.Join(names, ",") != "kyc,markt" {
		t.Errorf("command agents: %v", names)
	}
	// A copy of a router agent is an own draft that no longer follows.
	c, err := e.copyAgent("kyc")
	if err != nil || c.ID != "kyc-kopie" || c.From != "kyc@3" || c.Draft.Name != "KYC (Kopie)" || c.Live != nil {
		t.Fatalf("copy: %+v %v", c, err)
	}
	c2, _ := e.copyAgent("kyc")
	if c2.ID != "kyc-kopie2" {
		t.Errorf("second copy: %s", c2.ID)
	}
	// Runs of own agents stay on the device.
	e.reportRun(agentRun{Agent: "local:kyc", Scope: localScope, State: "done"})
	if strings.Contains(d.read("fake", "calls"), "/runs") {
		t.Error("an own run was reported")
	}
}

// The LLM in a chat goes the same way over »agents local«: save a draft from a file, see what
// is missing, switch it live; the skill names this program.
func TestOwnAgentsFromTheCommandLine(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	d.write(`{"id":"notiz","name":"Notiz","prompt":"","output":{"type":"text"}}`, "tmp", "a.json")
	d.expect(d.run("agents", "local", "save", d.path("tmp", "a.json")), exitOK)
	if out := d.out.String(); !strings.Contains(out, `"problems_before_live"`) || !strings.Contains(out, "Bitte beschreiben, was der Agent tun soll") {
		t.Errorf("save: %s", out)
	}
	d.expect(d.run("agents", "local", "live", "notiz"), exitProblem)
	d.write(`{"id":"notiz","name":"Notiz","prompt":"Fasse {{text}} zusammen","inputs":[{"id":"text","label":"Text","type":"textarea"}],"output":{"type":"text"}}`, "tmp", "a.json")
	d.expect(d.run("agents", "local", "save", d.path("tmp", "a.json")), exitOK)
	d.expect(d.run("agents", "local", "live", "notiz", "--note", "erste Fassung"), exitOK)
	if out := d.out.String(); !strings.Contains(out, `"version": 1`) || !strings.Contains(out, `"/notiz"`) {
		t.Errorf("live: %s", out)
	}
	d.expect(d.run("agents", "local", "list"), exitOK)
	if out := d.out.String(); !strings.Contains(out, `"state": "live v1"`) {
		t.Errorf("list: %s", out)
	}
	skill := d.read(".config", "opencode", "skills", "brain-agenten", "SKILL.md")
	if !strings.Contains(skill, skillMark) || !strings.Contains(skill, "agents local <command>") || strings.Contains(skill, "__PROGRAM__") {
		t.Errorf("skill:\n%s", skill)
	}
}

// Fixed times with different minutes: one automation per plan.
func TestExecutionAtSeveralTimes(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	e.saveLocalDraft(specialAgent{ID: "news", Name: "News", Prompt: "Schlagzeilen", Output: agentOutput{Type: "text"}}, "")
	e.goLive("news", "")
	x, err := e.saveExecution(localExecution{Agent: "local:news", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 7 * * 1-5; 30 12 * * 1-5"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.saveExecution(localExecution{Agent: "local:news", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 7 * * 1-5; kaputt"}}); err == nil {
		t.Error("a broken second plan was taken")
	}
	e.syncLocal()
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, `"name":"Brain-Agent News (brain-exec `+x.ID+`@l1)"`) || !strings.Contains(calls, `"name":"Brain-Agent News · 2 (brain-exec `+x.ID+`@l1)"`) ||
		!strings.Contains(calls, `"cron":"30 12 * * 1-5"`) || !strings.Contains(calls, `"cron":"0 7 * * 1-5"`) {
		t.Errorf("automations for two times:\n%s", calls)
	}
}

// An automation with an old command or plan is made anew; one that fits stays.
func TestStaleAutomationIsMadeAnew(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	e.saveLocalDraft(specialAgent{ID: "orf", Name: "ORF", Prompt: "Schlagzeilen", Output: agentOutput{Type: "text"}}, "")
	e.goLive("orf", "")
	x, _ := e.saveExecution(localExecution{Agent: "local:orf", Name: "ORF", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 * * * *"}})
	name := "Brain-Agent ORF (brain-exec " + x.ID + "@l1)"
	good := e.shellProgram() + " agents exec " + x.ID + " --trigger schedule"
	list := func(cron, command string) {
		data, _ := json.Marshal(map[string]any{"data": []map[string]any{{"id": "aut_1", "name": name, "status": "active",
			"trigger": map[string]string{"type": "cron", "cron": cron, "tz": "Europe/Vienna"},
			"action":  map[string]string{"type": "shell", "command": command}}}})
		d.write(string(data), "fake", "automations")
		d.write("", "fake", "calls")
	}
	list("0 * * * *", good)
	e.syncLocal()
	if calls := d.read("fake", "calls"); strings.Contains(calls, "automation.delete") || strings.Contains(calls, "automation.create") {
		t.Errorf("a fitting automation was touched:\n%s", calls)
	}
	list("0 * * * *", `"C:\alt\brain-setup.exe" agents exec `+x.ID+` --trigger schedule`)
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "automationID=aut_1") || !strings.Contains(calls, "automation.create") {
		t.Errorf("an old command stayed:\n%s", calls)
	}
	list("0 7 * * *", good)
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "automationID=aut_1") || !strings.Contains(calls, `"cron":"0 * * * *"`) {
		t.Errorf("an old plan stayed:\n%s", calls)
	}
}

// Made twice before (two syncs at once): the second automation of the same name is removed, none
// is made anew (Beta 133, Beta 277 right after an update).
func TestTwinAutomationIsRemoved(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	e.saveLocalDraft(specialAgent{ID: "orf", Name: "ORF", Prompt: "Schlagzeilen", Output: agentOutput{Type: "text"}}, "")
	e.goLive("orf", "")
	x, _ := e.saveExecution(localExecution{Agent: "local:orf", Name: "ORF", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 * * * *"}})
	name := "Brain-Agent ORF (brain-exec " + x.ID + "@l1)"
	good := e.shellProgram() + " agents exec " + x.ID + " --trigger schedule"
	one := func(id string) map[string]any {
		return map[string]any{"id": id, "name": name, "status": "active",
			"trigger": map[string]string{"type": "cron", "cron": "0 * * * *", "tz": "Europe/Vienna"},
			"action":  map[string]string{"type": "shell", "command": good}}
	}
	data, _ := json.Marshal(map[string]any{"data": []map[string]any{one("aut_1"), one("aut_2")}})
	d.write(string(data), "fake", "automations")
	d.write("", "fake", "calls")
	e.syncLocal()
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "automationID=aut_2") || strings.Contains(calls, "automationID=aut_1") || strings.Contains(calls, "automation.create") {
		t.Errorf("twin not removed or one made anew:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Join(e.base, "automations.lock")); err == nil {
		t.Error("lock left behind")
	}
}

// An agent with a working folder works there; the folder is made from the form's values.
func TestAgentWorksInItsFolder(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	def := specialAgent{ID: "akte", Name: "Akte", Prompt: "Lies die Akte", Directory: "~/Akten/{{kunde}}",
		Inputs: []agentInput{{ID: "kunde", Label: "Kunde", Type: "text", Required: true}}, Output: agentOutput{Type: "text"}}
	run, err := e.startSpecialAgent(def, map[string]string{"kunde": "Huber"}, "manual")
	if err != nil {
		t.Fatal(err)
	}
	want := d.path("Akten", "Huber")
	if run.Directory != want || !isDir(want) || !strings.Contains(d.read("fake", "calls"), want) {
		t.Errorf("directory %q, calls:\n%s", run.Directory, d.read("fake", "calls"))
	}
}

// An automation made in a chat that runs »agents exec« with an old command keeps its name and plan
// and gets a command the shell runs; other automations are left alone.
func TestChatMadeAutomationIsMended(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	old := `"C:\Users\x\.brain-setup\brain-setup.exe" agents exec x87adab4aa --trigger schedule`
	data, _ := json.Marshal(map[string]any{"data": []map[string]any{
		{"id": "aut_llm", "name": "ORF-Headlines jede Stunde", "status": "active",
			"trigger": map[string]string{"type": "cron", "cron": "0 * * * *", "tz": "Europe/Vienna"},
			"action":  map[string]string{"type": "shell", "command": old}},
		{"id": "aut_user", "name": "Backup", "status": "active", "trigger": map[string]string{"type": "cron", "cron": "0 2 * * *"},
			"action": map[string]string{"type": "shell", "command": "rsync -a a b"}}}})
	d.write(string(data), "fake", "automations")
	e.syncLocal()
	calls := d.read("fake", "calls")
	want := e.shellProgram() + " agents exec x87adab4aa --trigger schedule"
	wantJSON, _ := json.Marshal(want)
	if !strings.Contains(calls, "automationID=aut_llm") || !strings.Contains(calls, `"name":"ORF-Headlines jede Stunde"`) ||
		!strings.Contains(calls, string(wantJSON)) || !strings.Contains(calls, `"cron":"0 * * * *"`) {
		t.Errorf("not mended:\n%s", calls)
	}
	if strings.Contains(calls, "aut_user") {
		t.Errorf("a foreign automation was touched:\n%s", calls)
	}
}

// A chat-made automation for an execution brain-setup keeps is taken over: removed and made anew
// under brain-setup's name – one automation, never two.
func TestChatMadeAutomationOfAnExecutionIsTakenOver(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	e.saveLocalDraft(specialAgent{ID: "orf", Name: "ORF", Prompt: "Schlagzeilen", Output: agentOutput{Type: "text"}}, "")
	e.goLive("orf", "")
	x, _ := e.saveExecution(localExecution{Agent: "local:orf", Name: "ORF jede Stunde", Mode: "schedule", Schedule: &agentSchedule{Cron: "0 * * * *"}})
	data, _ := json.Marshal(map[string]any{"data": []map[string]any{{"id": "aut_llm", "name": "ORF jede Stunde", "status": "active",
		"trigger": map[string]string{"type": "cron", "cron": "0 * * * *"},
		"action":  map[string]string{"type": "shell", "command": `"C:\x\brain-setup.exe" agents exec ` + x.ID + ` --trigger schedule`}}}})
	d.write(string(data), "fake", "automations")
	d.write("", "fake", "calls")
	e.syncLocal()
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "automationID=aut_llm") || strings.Count(calls, "automation.create") != 1 ||
		!strings.Contains(calls, `"name":"Brain-Agent ORF jede Stunde (brain-exec `+x.ID+`@l1)"`) {
		t.Errorf("not taken over:\n%s", calls)
	}
}

// Time zones are known without the system's database (Windows has none Go reads).
func TestTimeZoneWithoutSystemDatabase(t *testing.T) {
	t.Setenv("ZONEINFO", filepath.Join(t.TempDir(), "keine.zip"))
	x := localExecution{Agent: "x", Mode: "schedule", Schedule: &agentSchedule{Cron: "*/10 * * * *", TZ: "Europe/Vienna"}}
	for _, p := range checkExecution(x, &specialAgent{}) {
		if strings.Contains(p, "Zeitzone") {
			t.Fatalf("Europe/Vienna unknown: %v", p)
		}
	}
}

// A colleague's agent becomes an own draft; shared again by the same colleague it replaces that
// draft, from another one it gets a free id.
func TestSharedAgentIsTakenAsOwnDraft(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	def := specialAgent{ID: "fristen", Name: "Fristen", Prompt: "p", Output: agentOutput{Type: "text"}, Run: agentRunMode{Mode: "schedule"}}
	l, err := e.adoptShared(def, "Anna Berger")
	if err != nil || l.ID != "fristen" || l.From != "shared:Anna Berger" || l.Live != nil || l.Draft.Run.Mode != "" {
		t.Fatalf("adopt: %+v %v", l, err)
	}
	def.Prompt = "neu"
	l2, _ := e.adoptShared(def, "Anna Berger")
	if l2.ID != "fristen" || l2.Draft.Prompt != "neu" {
		t.Errorf("again from Anna: %+v", l2)
	}
	l3, _ := e.adoptShared(def, "Bert Huber")
	if l3.ID != "fristen-2" || l3.From != "shared:Bert Huber" {
		t.Errorf("from Bert: %+v", l3)
	}
	def.ID = "../böse"
	if l4, _ := e.adoptShared(def, ""); l4.ID != "geteilt" || l4.From != "shared:Kollege" {
		t.Errorf("bad id: %+v", l4)
	}
}

func TestRouterPathsForSharingAndAssignment(t *testing.T) {
	for _, p := range []string{"/people", "/shares", "/shares/12/accept", "/shares/3/decline",
		"/manage/agents/kyc/assignment", "/manage/agents/kyc/test", "/me"} {
		if !routerPaths.MatchString(p) {
			t.Errorf("%s refused", p)
		}
	}
	for _, p := range []string{"/shares/x/accept", "/people/1", "/manage/agents/kyc/assignment/x", "/admin/agents"} {
		if routerPaths.MatchString(p) {
			t.Errorf("%s allowed", p)
		}
	}
}

// A chat (the model calls this program) cannot widen its limits through an agent it writes:
// allow for external folders, changing files or running programs is refused; ask and deny pass,
// and a right the user set in the window stays when the model saves the agent again.
func TestCommandLineCannotWidenRights(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	d.write(`{"id":"weit","name":"Weit","prompt":"x","output":{"type":"text"},"permissions":[{"action":"external_directory","resource":"*","effect":"allow"}]}`, "tmp", "a.json")
	d.expect(d.run("agents", "local", "save", d.path("tmp", "a.json")), exitProblem)
	if out := d.out.String(); !strings.Contains(out, "Was der Agent darf") {
		t.Errorf("refusal: %s", out)
	}
	d.write(`{"id":"eng","name":"Eng","prompt":"x","output":{"type":"text"},"permissions":[{"action":"external_directory","resource":"*","effect":"deny"},{"action":"websearch","resource":"*","effect":"allow"}]}`, "tmp", "b.json")
	d.expect(d.run("agents", "local", "save", d.path("tmp", "b.json")), exitOK)
	// set in the window: the stored draft gets bash allow
	var file map[string]any
	if err := json.Unmarshal([]byte(d.read(".brain-setup", "agents-local.json")), &file); err != nil {
		t.Fatal(err)
	}
	draft := file["agents"].([]any)[0].(map[string]any)["draft"].(map[string]any)
	draft["permissions"] = []any{map[string]any{"action": "bash", "resource": "*", "effect": "allow"}}
	data, _ := json.Marshal(file)
	d.write(string(data), ".brain-setup", "agents-local.json")
	d.write(`{"id":"eng","name":"Eng 2","prompt":"y","output":{"type":"text"},"permissions":[{"action":"bash","resource":"*","effect":"allow"}]}`, "tmp", "c.json")
	d.expect(d.run("agents", "local", "save", d.path("tmp", "c.json")), exitOK)
}
