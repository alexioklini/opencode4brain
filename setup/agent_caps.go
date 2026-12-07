package main

// The capabilities of an agent (contract v2.2, docs/vorschlag-agenten-konsolidieren.md): three full
// lists – skills, connectors, collections of »Wissen«. What is in them the run uses, nothing
// else. The levels of the device only block: a chosen entry that is »Aus« here, missing, or
// waiting for a sign-in keeps the run from starting, with the reason.
//
//   - The lists become rules of the run's session, set when it is created and before the task, so
//     the start of the conversation is the same for every run (prompt cache): every skill and
//     every connector this device knows gets an allow when chosen and a deny when not – the same
//     rules as the choice of a chat (faehigkeiten_chat.go). They come after the agent's own
//     permissions and win over them (the last rule wins).
//   - Knowledge: exactly the chosen collections (wiki.py chat, »only«).
//   - An agent without capabilities (from before 2.2) runs as before: its »knowledge«, no rules.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type agentCapabilities struct {
	Skills     []string `json:"skills"`
	Connectors []string `json:"connectors"`
	Knowledge  []string `json:"knowledge"`
}

const capsListMax = 50

// cleanCaps: the lists without blanks and doubles, in their order; problems in plain words.
func cleanCaps(c *agentCapabilities) []string {
	if c == nil {
		return nil
	}
	var problems []string
	clean := func(list []string, label string) []string {
		out, seen := []string{}, map[string]bool{}
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" || seen[s] {
				continue
			}
			if len([]rune(s)) > 200 {
				problems = append(problems, "Fähigkeiten: ein Name unter „"+label+"“ ist zu lang")
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
		if len(out) > capsListMax {
			problems = append(problems, fmt.Sprintf("Fähigkeiten: höchstens %d unter „%s“", capsListMax, label))
			out = out[:capsListMax]
		}
		return out
	}
	c.Skills, c.Connectors, c.Knowledge = clean(c.Skills, "Skills"), clean(c.Connectors, "Konnektoren"), clean(c.Knowledge, "Wissen")
	return problems
}

// notedPolicy: the defaults of the manifest as notePolicy wrote them into the levels file, so
// that a run outside the app (scheduler, runner, terminal) sees the same levels as the window.
func (e *env) notedPolicy() *capabilityPolicy {
	var d struct {
		Skills     map[string]string `json:"skills"`
		Connectors map[string]string `json:"connectors"`
	}
	levels := e.loadLevels()
	if json.Unmarshal(levels.rest["defaults"], &d) != nil {
		return nil
	}
	p := &capabilityPolicy{Skills: map[string]capabilityRule{}, Connectors: map[string]capabilityRule{}}
	for k, m := range d.Skills {
		p.Skills[k] = capabilityRule{Mode: m}
	}
	for k, m := range d.Connectors {
		p.Connectors[k] = capabilityRule{Mode: m}
	}
	return p
}

// deviceCaps: the skills and connectors of this device with their level (and a connector's state).
type deviceCap struct {
	Title string
	Mode  string
	State string
}

func (e *env) deviceCaps(withStates bool) (skills, connectors map[string]deviceCap) {
	p := e.notedPolicy()
	skills, connectors = map[string]deviceCap{}, map[string]deviceCap{}
	for _, s := range e.skillsView(p) {
		skills[s.ID] = deviceCap{Title: s.Name, Mode: s.Mode}
	}
	var states map[string]string
	if withStates {
		states = connectorStates(e)
	}
	list, _ := e.connectorsView(p, states)
	for _, c := range list {
		connectors[c.ID] = deviceCap{Title: c.Name, Mode: c.Mode, State: c.State}
	}
	return skills, connectors
}

// capsProblem: why the run cannot start on this device; "" when it can.
func (e *env) capsProblem(c *agentCapabilities) string {
	if c == nil {
		return ""
	}
	skills, connectors := e.deviceCaps(len(c.Connectors) > 0)
	for _, id := range c.Skills {
		s, ok := skills[id]
		switch {
		case !ok:
			return fmt.Sprintf("Den Skill „%s“ gibt es auf diesem Gerät nicht.", id)
		case s.Mode == "off":
			return fmt.Sprintf("Braucht den Skill „%s“, der auf diesem Gerät aus ist.", s.Title)
		}
	}
	for _, id := range c.Connectors {
		k, ok := connectors[id]
		switch {
		case !ok:
			return fmt.Sprintf("Den Konnektor „%s“ gibt es auf diesem Gerät nicht.", id)
		case k.Mode == "off":
			return fmt.Sprintf("Braucht den Konnektor „%s“, der auf diesem Gerät aus ist.", k.Title)
		case k.State == "login":
			return fmt.Sprintf("„%s“ braucht eine Anmeldung.", k.Title)
		}
	}
	if missing := e.knowledgeMissing(&agentKnowledge{Collections: c.Knowledge, Only: true}); missing != "" {
		return fmt.Sprintf("Die Sammlung „%s“ gibt es auf diesem Gerät nicht.", missing)
	}
	return ""
}

// capsRules: for every skill and connector of this device an allow when chosen, else a deny.
func (e *env) capsRules(c *agentCapabilities) []json.RawMessage {
	if c == nil {
		return nil
	}
	skills, connectors := e.deviceCaps(false)
	chosen := func(list []string) map[string]bool {
		m := map[string]bool{}
		for _, s := range list {
			m[s] = true
		}
		return m
	}
	var rules []json.RawMessage
	add := func(names map[string]deviceCap, want map[string]bool, rule func(string, string) capRule) {
		for _, name := range sortedKeys(names) {
			effect := "deny"
			if want[name] {
				effect = "allow"
			}
			raw, _ := json.Marshal(rule(name, effect))
			rules = append(rules, raw)
		}
	}
	add(skills, chosen(c.Skills), skillRule)
	add(connectors, chosen(c.Connectors), connectorRule)
	return rules
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// runKnowledge: the collections a run sees – the capabilities' list (only these), else the
// knowledge of an agent from before 2.2.
func runKnowledge(def specialAgent) *agentKnowledge {
	if def.Capabilities != nil {
		return &agentKnowledge{Collections: def.Capabilities.Knowledge, Only: true}
	}
	return def.Knowledge
}
