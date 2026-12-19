package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The beta channel as shipped: opencode's built-in agent »Build« stays (agents that name it keep
// working) but is hidden, »Chat« with the same rights is the default; the model names carry no
// addition in brackets; the plugins are still there after the merge (a broken opencode.json would
// switch them off without a word).
func TestBetaChannelChatAgentAndPlainModelNames(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("channels", "beta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	res, err := mergeConfig("{}\n", &m, &state{})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		DefaultAgent string `json:"default_agent"`
		Agent        map[string]struct {
			Mode       string                     `json:"mode"`
			Hidden     bool                       `json:"hidden"`
			Permission map[string]json.RawMessage `json:"permission"`
		} `json:"agent"`
		Plugins  []json.RawMessage `json:"plugins"`
		Provider map[string]struct {
			Models map[string]struct {
				Name string `json:"name"`
			} `json:"models"`
		} `json:"provider"`
	}
	doc, err := openDocument(res.text)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(doc.value(nil), &cfg); err != nil {
		t.Fatalf("the merged opencode.json does not parse: %v", err)
	}
	if cfg.DefaultAgent != "Chat" {
		t.Errorf("default_agent = %q, want Chat", cfg.DefaultAgent)
	}
	if c := cfg.Agent["Chat"]; c.Mode != "primary" || c.Hidden || string(c.Permission["question"]) != `"allow"` {
		t.Errorf("agent Chat = %+v", c)
	}
	// since beta 166 the agent Chat asks before deleting and moving: everything else first, then »ask«
	var bash map[string]string
	if err := json.Unmarshal(cfg.Agent["Chat"].Permission["bash"], &bash); err != nil || bash["*"] != "allow" || bash["rm *"] != "ask" || bash["mv *"] != "ask" || bash["*Remove-Item*"] != "ask" {
		t.Errorf("agent Chat permission.bash = %v (%v)", bash, err)
	}
	if !cfg.Agent["build"].Hidden {
		t.Error("build is not hidden")
	}
	if len(cfg.Plugins) == 0 {
		t.Error("no plugins after the merge")
	}
	models := cfg.Provider["llmrouter"].Models
	if models["rhapsody-4.1"].Name != "Rhapsody" || models["canto-4"].Name != "Canto" {
		t.Errorf("names: rhapsody %q, canto %q", models["rhapsody-4.1"].Name, models["canto-4"].Name)
	}
	for id, model := range models {
		if strings.ContainsAny(model.Name, "()0123456789") {
			t.Errorf("%s is named %q – no additions in brackets, no version number", id, model.Name)
		}
	}
}
