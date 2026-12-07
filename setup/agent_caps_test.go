package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// An agent's capabilities: a run does not start when a chosen skill or connector is »Aus«,
// missing or waits for a sign-in; otherwise every skill and connector of the device gets an
// allow when chosen and a deny when not, after the agent's own rules.
func TestAgentCapabilities(t *testing.T) {
	e := capEnv(t)
	before := connectorStates
	connectorStates = func(*env) map[string]string {
		return map[string]string{"kalender": "connected", "notizen": "needs_auth"}
	}
	t.Cleanup(func() { connectorStates = before })
	put(t, filepath.Join(e.skillsDir(), "office-files", "SKILL.md"), "---\nname: office-files\ndescription: Office\n---\nText.\n")
	put(t, filepath.Join(e.skillsDir(), "kredit", "SKILL.md"), "---\nname: kredit\ndescription: Kredit\n---\nText.\n")
	put(t, e.configFile(), ruleConfig)
	put(t, e.capPath(), `{"skills": {"kredit": "off"}, "connectors": {}}`)

	for _, c := range []struct {
		caps agentCapabilities
		want string
	}{
		{agentCapabilities{Skills: []string{"office-files"}, Connectors: []string{"kalender"}}, ""},
		{agentCapabilities{Skills: []string{"fehlt"}}, "Den Skill „fehlt“ gibt es auf diesem Gerät nicht."},
		{agentCapabilities{Skills: []string{"kredit"}}, "auf diesem Gerät aus"},
		{agentCapabilities{Connectors: []string{"bank"}}, "Den Konnektor „bank“ gibt es auf diesem Gerät nicht."},
		{agentCapabilities{Connectors: []string{"notizen"}}, "braucht eine Anmeldung"},
	} {
		got := e.capsProblem(&c.caps)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.caps, got, c.want)
		}
	}
	if e.capsProblem(nil) != "" {
		t.Error("an agent without capabilities is checked")
	}

	caps := &agentCapabilities{Skills: []string{"office-files"}, Connectors: []string{"kalender"}}
	def := specialAgent{Permissions: []json.RawMessage{json.RawMessage(`{"action":"skill","resource":"*","effect":"allow"}`)}}
	rules := runRules(def, nil, e.capsRules(caps))
	text := ""
	for _, r := range rules {
		text += string(r) + "\n"
	}
	for _, want := range []string{
		`{"action":"skill","resource":"office-files","effect":"allow"}`,
		`{"action":"skill","resource":"kredit","effect":"deny"}`,
		`{"action":"kalender_*","resource":"*","effect":"allow"}`,
		`{"action":"notizen_*","resource":"*","effect":"deny"}`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	// The agent's own rule comes first, so the capabilities win; nobody is asked at the end.
	if !strings.HasPrefix(text, `{"action":"skill","resource":"*","effect":"allow"}`) || !strings.Contains(string(rules[len(rules)-1]), `"question"`) {
		t.Errorf("order:\n%s", text)
	}

	// Knowledge: exactly the chosen collections; an agent from before keeps its own.
	if k := runKnowledge(specialAgent{Capabilities: &agentCapabilities{Knowledge: []string{"Verträge"}}}); !k.Only || len(k.Collections) != 1 {
		t.Errorf("knowledge: %+v", k)
	}
	old := &agentKnowledge{Collections: []string{"A"}}
	if runKnowledge(specialAgent{Knowledge: old}) != old {
		t.Error("the knowledge of an agent from before is not kept")
	}
}

func TestCleanCaps(t *testing.T) {
	c := &agentCapabilities{Skills: []string{" a ", "a", "", "b"}, Knowledge: []string{strings.Repeat("x", 201)}}
	problems := cleanCaps(c)
	if strings.Join(c.Skills, ",") != "a,b" || len(c.Knowledge) != 0 || len(problems) != 1 || c.Connectors == nil {
		t.Fatalf("%+v %v", c, problems)
	}
	var def specialAgent
	json.Unmarshal([]byte(`{"id":"x","name":"X","description":"d","prompt":"p","inputs":[],"output":{"type":"text"},"capabilities":{"skills":[],"connectors":[],"knowledge":["../böse"]}}`), &def)
	if p := strings.Join(checkDefinition(def), " "); !strings.Contains(p, "kein Name einer Sammlung") {
		t.Errorf("problems: %s", p)
	}
}
