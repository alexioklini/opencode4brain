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
// for the app: the same level and the same »dabei« for every skill and connector of a chat.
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
				Defaults modes `json:"defaults"`
			} `json:"file"`
			Items []struct {
				ID       string `json:"id"`
				Given    bool   `json:"given"`
				Disabled bool   `json:"disabled"`
			} `json:"items"`
			Rules  []json.RawMessage `json:"rules"`
			Expect []struct {
				ID   string `json:"id"`
				Mode string `json:"mode"`
				On   *bool  `json:"on"`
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
			// What the plugin reads as `defaults` of the file, the app has from the manifest.
			policy := &capabilityPolicy{Skills: map[string]capabilityRule{}, Connectors: map[string]capabilityRule{}}
			if c.File != nil {
				rules := func(into map[string]capabilityRule, defaults map[string]string) {
					for name, mode := range defaults {
						into[name] = capabilityRule{Mode: mode}
					}
				}
				rules(policy.Skills, c.File.Defaults.Skills)
				rules(policy.Connectors, c.File.Defaults.Connectors)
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
				if !ok || want.On == nil {
					t.Errorf("%s: not listed (%v) or the table is incomplete", want.ID, ok)
					continue
				}
				if item.On != *want.On || item.Preset != (want.Mode == "always") {
					t.Errorf("%s: on %v, preset %v – the table says on %v, level %s", want.ID, item.On, item.Preset, *want.On, want.Mode)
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

// A level from the manifest is only a default: in a chat »Auf Anfrage« and »Immer dabei« are
// switched on and off alike and »Zurücksetzen« takes both back; on the page the user changes the
// level, also where an older manifest still says »fixed«.
func TestManifestLevelIsADefault(t *testing.T) {
	a, call := ruleApp(t)
	e := a.base
	f := newFakeCapService(t)
	put(t, e.configFile(), ruleConfig)
	for _, id := range []string{"fest", "frage"} {
		put(t, filepath.Join(e.skillsDir(), id, "SKILL.md"), "---\nname: "+id+"\ndescription: x\n---\nText\n")
	}
	a.status = &deviceStatus{manifest: &manifest{}}
	if err := json.Unmarshal([]byte(`{"faehigkeiten": {"skills": {"fest": {"mode": "always", "fixed": true}, "frage": {"mode": "ask", "fixed": true}},
		"connectors": {"kalender": {"mode": "ask", "fixed": true}, "notizen": {"mode": "always"}}}}`), a.status.manifest); err != nil {
		t.Fatal(err)
	}
	f.session("ses_1", "")
	for kind, names := range map[string][2]string{"skills": {"frage", "fest"}, "connectors": {"kalender", "notizen"}} {
		ask, always := names[0], names[1]
		allow, deny := chatRule(kind, ask, "allow"), chatRule(kind, always, "deny")
		res, err := call(kind+"/chat", `{"session": "ses_1"}`)
		if err != nil {
			t.Fatal(err)
		}
		if items := chatItems(t, res); items[ask].On || !items[always].On || res["changed"] != false {
			t.Fatalf("%s before: %+v", kind, items)
		}
		res, err = call(kind+"/chat", fmt.Sprintf(`{"session": "ses_1", "name": %q, "on": true}`, ask))
		if err != nil || !chatItems(t, res)[ask].On || res["changed"] != true || !strings.Contains(f.rules("ses_1"), allow.Action+" "+allow.Resource+" allow") {
			t.Fatalf("%s: »Auf Anfrage« was not switched on: %v %s", kind, err, f.rules("ses_1"))
		}
		res, err = call(kind+"/chat", fmt.Sprintf(`{"session": "ses_1", "name": %q, "on": false}`, always))
		if err != nil || chatItems(t, res)[always].On || !strings.Contains(f.rules("ses_1"), deny.Action+" "+deny.Resource+" deny") {
			t.Fatalf("%s: »Immer dabei« was not switched off: %v %s", kind, err, f.rules("ses_1"))
		}
		res, err = call(kind+"/chat", `{"session": "ses_1", "reset": true}`)
		if items := chatItems(t, res); err != nil || items[ask].On || !items[always].On || res["changed"] != false || f.rules("ses_1") != "" {
			t.Fatalf("%s: »Zurücksetzen« left a rule: %v %s", kind, err, f.rules("ses_1"))
		}
		// On the page the level is the user's.
		for _, mode := range []string{"off", "always", "ask"} {
			if _, err := call(kind+"/mode", fmt.Sprintf(`{"id": %q, "mode": %q}`, always, mode)); err != nil {
				t.Fatalf("%s: the level of a suggested entry was refused: %v", kind, err)
			}
		}
		res, err = call(kind+"/chat", `{"session": "ses_1"}`)
		if items := chatItems(t, res); err != nil || items[always].Preset || items[always].On {
			t.Fatalf("%s: the user's level did not hold: %+v %v", kind, items[always], err)
		}
		// »Aus« on the page: not in the chat, and it cannot be switched on there.
		if _, err := call(kind+"/mode", fmt.Sprintf(`{"id": %q, "mode": "off"}`, ask)); err != nil {
			t.Fatal(err)
		}
		f.written()
		_, err = call(kind+"/chat", fmt.Sprintf(`{"session": "ses_1", "name": %q, "on": true}`, ask))
		wantErr(t, err, map[string]string{"skills": skillGone, "connectors": connectorGone}[kind])
		if f.written() != "" {
			t.Errorf("%s: a refused switch was written", kind)
		}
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
