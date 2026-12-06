package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The table konnektoren/test/stufen-faelle.json holds for the plugin of terminal and desktop and
// for the app: the same level, the same »dabei« and the same »umschaltbar« for every skill and
// connector of a chat.
func TestLevelsAsThePluginReckons(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "konnektoren", "test", "stufen-faelle.json"))
	if err != nil {
		t.Skip("no table: ", err)
	}
	type modes struct {
		Skills     map[string]string `json:"skills"`
		Connectors map[string]string `json:"connectors"`
	}
	var table struct {
		Cases []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
			File *struct {
				modes
				Fixed    modes `json:"fixed"`
				Defaults modes `json:"defaults"`
			} `json:"file"`
			Items []struct {
				ID       string `json:"id"`
				Given    bool   `json:"given"`
				Disabled bool   `json:"disabled"`
			} `json:"items"`
			Rules  []json.RawMessage `json:"rules"`
			Expect []struct {
				ID         string `json:"id"`
				Mode       string `json:"mode"`
				On         *bool  `json:"on"`
				Switchable *bool  `json:"switchable"`
			} `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &table); err != nil || len(table.Cases) == 0 {
		t.Fatalf("table: %v", err)
	}
	for _, c := range table.Cases {
		t.Run(c.Name, func(t *testing.T) {
			a, _ := ruleApp(t)
			e := a.base
			f := newFakeCapService(t)
			// What the plugin reads as `fixed` and `defaults` of the file, the app has from the manifest.
			policy := &capabilityPolicy{Skills: map[string]capabilityRule{}, Connectors: map[string]capabilityRule{}}
			if c.File != nil {
				rules := func(into map[string]capabilityRule, defaults, fixed map[string]string) {
					for name, mode := range defaults {
						into[name] = capabilityRule{Mode: mode}
					}
					for name, mode := range fixed {
						if validMode(mode) || into[name].Mode == "" {
							into[name] = capabilityRule{Mode: mode, Fixed: true}
						}
					}
				}
				rules(policy.Skills, c.File.Defaults.Skills, c.File.Fixed.Skills)
				rules(policy.Connectors, c.File.Defaults.Connectors, c.File.Fixed.Connectors)
				stored := map[string]any{}
				if c.File.Skills != nil {
					stored["skills"] = c.File.Skills
				}
				if c.File.Connectors != nil {
					stored["connectors"] = c.File.Connectors
				}
				raw, _ := json.Marshal(stored)
				put(t, e.capPath(), string(raw))
			}
			var servers []string
			for _, item := range c.Items {
				if c.Kind == "skills" {
					put(t, filepath.Join(e.skillsDir(), item.ID, "SKILL.md"), "---\nname: "+item.ID+"\ndescription: x\n---\nText\n")
					if item.Given {
						put(t, filepath.Join(e.skillsDir(), item.ID, skillMarkers[0]), "1.0.0\n")
					}
					continue
				}
				if item.Given {
					centralConnectors[item.ID] = true
					t.Cleanup(func() { delete(centralConnectors, item.ID) })
				}
				servers = append(servers, fmt.Sprintf(`%q: {"type": "remote", "url": "https://%s.intern/x", "oauth": false, "disabled": %v}`, item.ID, strings.ReplaceAll(item.ID, "_", "-"), item.Disabled))
			}
			put(t, e.configFile(), `{"mcp": {"servers": {`+strings.Join(servers, ", ")+`}}}`)
			var rules []string
			for _, r := range c.Rules {
				rules = append(rules, string(r))
			}
			f.session("ses_1", "", rules...)
			a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: policy}}

			res, err := a.chatCaps(c.Kind, capRequest{Session: "ses_1"})
			if err != nil {
				t.Fatal(err)
			}
			items := chatItems(t, res.(map[string]any))
			level := map[string]string{}
			if c.Kind == "skills" {
				for _, s := range e.skillsView(policy) {
					level[s.ID] = s.Mode
				}
			} else {
				view, err := a.connectorsView()
				if err != nil {
					t.Fatal(err)
				}
				for _, v := range view["connectors"].([]connectorView) {
					level[v.ID] = v.Mode
				}
			}
			listed := 0
			for _, want := range c.Expect {
				if level[want.ID] != want.Mode {
					t.Errorf("%s: level %q, the table says %q", want.ID, level[want.ID], want.Mode)
				}
				item, ok := items[want.ID]
				if want.Mode == "off" {
					if ok {
						t.Errorf("%s is »Aus« and the chat lists it", want.ID)
					}
					continue
				}
				listed++
				if !ok || want.On == nil || want.Switchable == nil {
					t.Errorf("%s: not listed (%v) or the table is incomplete", want.ID, ok)
					continue
				}
				if item.On != *want.On || !item.Fixed != *want.Switchable || item.Preset != (want.Mode == "always") {
					t.Errorf("%s: on %v, switchable %v, preset %v – the table says on %v, switchable %v, level %s", want.ID, item.On, !item.Fixed, item.Preset, *want.On, *want.Switchable, want.Mode)
				}
			}
			if len(items) != listed || len(c.Expect) != len(c.Items) {
				t.Errorf("the chat lists %d, the table %d of %d", len(items), listed, len(c.Items))
			}
			if f.written() != "" {
				t.Error("reading the choice wrote the session")
			}
		})
	}
}

// What is fixed centrally is the level: a fixed »Auf Anfrage« is switched on and off in a chat
// like any other, and »Zurücksetzen« takes it back; only a fixed »Immer dabei« has the lock.
func TestFixedAskIsSwitchedInAChat(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	f := newFakeCapService(t)
	put(t, e.configFile(), ruleConfig)
	for _, id := range []string{"fest", "frage"} {
		put(t, filepath.Join(e.skillsDir(), id, "SKILL.md"), "---\nname: "+id+"\ndescription: x\n---\nText\n")
	}
	a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: &capabilityPolicy{
		Skills:     map[string]capabilityRule{"fest": {Mode: "always", Fixed: true}, "frage": {Mode: "ask", Fixed: true}},
		Connectors: map[string]capabilityRule{"kalender": {Mode: "ask", Fixed: true}, "notizen": {Mode: "always", Fixed: true}}}}}
	f.session("ses_1", "")
	for kind, names := range map[string][2]string{"skills": {"frage", "fest"}, "connectors": {"kalender", "notizen"}} {
		ask, always := names[0], names[1]
		allow := chatRule(kind, ask, "allow")
		res, err := call(kind+"/chat", `{"session": "ses_1"}`)
		if err != nil {
			t.Fatal(err)
		}
		if items := chatItems(t, res); items[ask].Fixed || items[ask].On || !items[always].Fixed || !items[always].On || res["changed"] != false {
			t.Fatalf("%s before: %+v", kind, items)
		}
		res, err = call(kind+"/chat", fmt.Sprintf(`{"session": "ses_1", "name": %q, "on": true}`, ask))
		if err != nil || !chatItems(t, res)[ask].On || res["changed"] != true || !strings.Contains(f.rules("ses_1"), allow.Action+" "+allow.Resource+" allow") {
			t.Fatalf("%s: a fixed »Auf Anfrage« was not switched on: %v %s", kind, err, f.rules("ses_1"))
		}
		_, err = call(kind+"/chat", fmt.Sprintf(`{"session": "ses_1", "name": %q, "on": false}`, always))
		wantErr(t, err, capFixed)
		res, err = call(kind+"/chat", `{"session": "ses_1", "reset": true}`)
		if err != nil || chatItems(t, res)[ask].On || res["changed"] != false || strings.Contains(f.rules("ses_1"), allow.Action+" "+allow.Resource) {
			t.Fatalf("%s: »Zurücksetzen« left the fixed »Auf Anfrage«: %v %s", kind, err, f.rules("ses_1"))
		}
		// The level itself stays fixed.
		_, err = call(kind+"/mode", fmt.Sprintf(`{"id": %q, "mode": "always"}`, ask))
		wantErr(t, err, capFixed)
	}
}

// The rules of opencode.json come first: when they cannot be written, the level is not stored.
func TestLevelNotStoredWithoutItsRules(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	put(t, e.configFile(), ruleConfig)
	put(t, filepath.Join(e.skillsDir(), "kredit", "SKILL.md"), "---\nname: kredit\ndescription: x\n---\nText\n")
	a.status = &deviceStatus{}
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "always"}`); err != nil {
		t.Fatal(err)
	}
	stored := read(t, e.capPath())
	for name, broken := range map[string]string{"a file that does not read": `{ "permissions": [`, "rules that are no list": `{"permissions": {"x": 1}, "mcp": {"servers": {"kalender": {"type": "remote", "url": "https://kalender.intern/x"}}}}`} {
		put(t, e.configFile(), broken)
		for _, mode := range []string{"off", "ask"} {
			if _, err := call("skills/mode", fmt.Sprintf(`{"id": "kredit", "mode": %q}`, mode)); err == nil {
				t.Errorf("%s: no error for %s", name, mode)
			}
			if _, err := call("connectors/mode", fmt.Sprintf(`{"id": "kalender", "mode": %q}`, mode)); err == nil {
				t.Errorf("%s: no error for the connector, %s", name, mode)
			}
		}
		if got := read(t, e.capPath()); got != stored {
			t.Errorf("%s: the level was stored:\n%s", name, got)
		}
		if read(t, e.configFile()) != broken {
			t.Errorf("%s: the file was touched", name)
		}
	}
	// The file reads again: the level is stored together with its rule.
	put(t, e.configFile(), ruleConfig)
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "ask"}`); err != nil {
		t.Fatal(err)
	}
	if e.loadLevels().Skills["kredit"] != "ask" || !strings.Contains(strings.Join(ruleList(t, e, "permissions"), "|"), "skill kredit deny") {
		t.Errorf("level %q, rules %v", e.loadLevels().Skills["kredit"], ruleList(t, e, "permissions"))
	}
	// A device without the file gets none; the level is stored all the same.
	os.Remove(e.configFile())
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "off"}`); err != nil || e.loadLevels().Skills["kredit"] != "off" || exists(e.configFile()) {
		t.Errorf("without the file: %v", err)
	}
}
