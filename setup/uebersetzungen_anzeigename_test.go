package main

import (
	"os"
	"testing"
)

// The manifest names a model only by the router's display name (rule 19.12.2026): canto-4 =
// »Canto«. The display name finds the router's entry for local or cloud (its provider's
// is_local); the request names the model like the manifest, and the router picks the entry the
// key allows.
func TestUebersetzungenFindsManifestModelsByDisplayName(t *testing.T) {
	e, _ := uTestEnv(t)
	os.WriteFile(e.configFile(), []byte(`{"provider": {"llmrouter": {"models": {
	  "canto-4": {"id": "Canto", "name": "Canto"},
	  "rhapsody-4.1": {"id": "Rhapsody", "name": "Rhapsody"}}}}}`), 0o600)
	list := []uModel{
		{ID: "qwen3.6-35b-a3b:16gb", Name: "Canto", Local: true},
		{ID: "cortecs/deepseek-v4.1-flash-1017", Name: "Rhapsody", Local: false},
	}
	got := map[string]uModel{}
	for _, m := range e.uAliases(list) {
		got[m.ID] = m
	}
	canto, rhapsody := got["canto-4"], got["rhapsody-4.1"]
	if !canto.Local || canto.target() != "Canto" || canto.Name != "Canto" {
		t.Fatalf("canto-4: %+v", canto)
	}
	if rhapsody.Local || rhapsody.target() != "Rhapsody" {
		t.Fatalf("rhapsody-4.1: %+v", rhapsody)
	}
	if !list[0].hidden || !list[1].hidden {
		t.Fatalf("router entries offered twice: %+v", list)
	}
}
