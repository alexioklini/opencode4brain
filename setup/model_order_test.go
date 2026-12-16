package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The model choice follows the manifest: opencode.json keeps its order, modelOrder reads it as it
// stands (not sorted, as a map would come out).
func TestModelOrderFollowsTheFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "opencode.json")
	os.WriteFile(file, []byte(`{"$schema":"x","model":"llmrouter/rhapsody-4.1",
	  "provider":{"llmrouter":{"name":"LLM Router","options":{"baseURL":"http://r"},
	    "models":{"canto-4":{"name":"Canto 4"},"lyric-4":{"name":"Lyric 4","limit":{"context":1}},
	      "elegy-5.3":{},"ballad-4":{},"rhapsody-4.1":{"name":"Rhapsody 4.1"}}},
	    "other":{"models":{"z":{},"a":{}}}},
	  "plugin":["p"]}`), 0o644)
	want := []string{"llmrouter:canto-4", "llmrouter:lyric-4", "llmrouter:elegy-5.3", "llmrouter:ballad-4",
		"llmrouter:rhapsody-4.1", "other:z", "other:a"}
	if got := modelOrder(file); !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
	if got := modelOrder(filepath.Join(dir, "missing.json")); got != nil {
		t.Errorf("missing file: %v", got)
	}
	os.WriteFile(file, []byte(`{"provider":{"llmrouter":{"name":"x"}}}`), 0o644)
	if got := modelOrder(file); len(got) != 0 {
		t.Errorf("no models: %v", got)
	}
	os.WriteFile(file, []byte(`not json`), 0o644)
	if got := modelOrder(file); got != nil {
		t.Errorf("broken file: %v", got)
	}
}
