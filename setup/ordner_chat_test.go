package main

import (
	"encoding/json"
	"testing"
)

// The added folders of a chat are two rules each; other rules stay; changing one replaces it.
func TestChatFolderRules(t *testing.T) {
	other := json.RawMessage(`{"action":"skill","resource":"office-files","effect":"deny"}`)
	rules := withFolder([]json.RawMessage{other}, "/Users/anna/Akten", true, false, false)
	rules = withFolder(rules, "/Users/anna/Vorlagen", false, true, false)
	got := folderRules(rules)
	if len(got) != 2 || got[0].Path != "/Users/anna/Akten" || !got[0].Write || got[1].Path != "/Users/anna/Vorlagen" || got[1].Write || !got[1].Flat || got[0].Flat {
		t.Fatalf("folders: %+v", got)
	}
	rules = withFolder(rules, "/Users/anna/Akten", false, false, false) // now read-only
	rules = withFolder(rules, "/Users/anna/Vorlagen", false, false, true)
	got = folderRules(rules)
	if len(got) != 1 || got[0].Write || string(rules[0]) != string(other) || len(rules) != 3 {
		t.Fatalf("after change: %+v %s", got, rules)
	}
}
