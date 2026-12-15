package main

import (
	"os"
	"testing"
)

// The manifest names a model only by its family (Beta 157): canto-4 = »qwen3.6-35b-a3b«, which is
// no entry of the router's list. The display name finds the router's entry; local or cloud stays
// that entry's is_local (its provider), and the request goes to that entry.
func TestUebersetzungenFindsManifestModelsByDisplayName(t *testing.T) {
	e, _ := uTestEnv(t)
	os.WriteFile(e.configFile(), []byte(`{"provider": {"llmrouter": {"models": {
	  "canto-4": {"id": "qwen3.6-35b-a3b", "name": "Canto 4"},
	  "rhapsody-4.1": {"id": "deepseek-v4.1-flash", "name": "Rhapsody 4.1"}}}}}`), 0o600)
	list := []uModel{
		{ID: "qwen3.6-35b-a3b:16gb", Name: "Canto 4", Local: true},
		{ID: "cortecs/deepseek-v4.1-flash-1017", Name: "Rhapsody 4.1", Local: false},
	}
	got := map[string]uModel{}
	for _, m := range e.uAliases(list) {
		got[m.ID] = m
	}
	canto, rhapsody := got["canto-4"], got["rhapsody-4.1"]
	if !canto.Local || canto.target() != "qwen3.6-35b-a3b:16gb" || canto.Name != "Canto 4" {
		t.Fatalf("canto-4: %+v", canto)
	}
	if rhapsody.Local || rhapsody.target() != "cortecs/deepseek-v4.1-flash-1017" {
		t.Fatalf("rhapsody-4.1: %+v", rhapsody)
	}
	if !list[0].hidden || !list[1].hidden {
		t.Fatalf("router entries offered twice: %+v", list)
	}
}
