package main

// The manifest comes from the router first – fresh where GitHub's copy may be minutes old – and
// from the sources when the router has none, an invalid one or is not there.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestFromTheRouterFirst(t *testing.T) {
	d := newDevice(t)
	body := `"opencode": {"version": "2.4.3", "files": {}}, "config": {"plugins": [], "credentials": []}`
	d.publish(5, body)
	newer, _ := os.ReadFile(filepath.Join(d.source, "stable.json"))
	newerSig, _ := os.ReadFile(filepath.Join(d.source, "stable.json.sig"))
	d.publish(4, body) // the source still has the older state
	var asked []string
	broken := false
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.Header.Get("Authorization"))
		switch {
		case broken:
			w.Write([]byte("kaputt"))
		case r.URL.Path == "/v1/updates/stable.json":
			w.Write(newer)
		case r.URL.Path == "/v1/updates/stable.json.sig":
			w.Write(newerSig)
		default:
			w.WriteHeader(404)
		}
	}))
	defer router.Close()
	d.write(router.URL+"\n", ".config", "opencode", "llmrouter.url")
	d.write("lr-geraet\n", ".config", "opencode", "llmrouter.key")
	d.env()
	if _, err := newEnv(); err != nil {
		t.Fatal(err)
	}
	m, _, err := loadManifest([]string{d.source}, "stable", 0)
	if err != nil || m.Serial != 5 || m.source != d.source {
		t.Fatalf("from the router: %+v %v", m, err)
	}
	if len(asked) != 2 || !strings.HasSuffix(asked[0], "Bearer lr-geraet") {
		t.Errorf("asked: %v", asked)
	}
	broken = true
	if m, _, err := loadManifest([]string{d.source}, "stable", 0); err != nil || m.Serial != 4 {
		t.Errorf("a broken router: %+v %v", m, err)
	}
}
