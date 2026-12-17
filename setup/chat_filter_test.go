package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"io"
	"net/http"
	"strings"
	"testing"
)

// made-up keys in the shape of the router's
const (
	fakeKey  = "lr-AAAAbbbbCCCCdddd1234"
	fakeUser = "lru-EEEEffffGGGGhhhh5678_xyz"
)

func TestFilterJSONRemovesKeys(t *testing.T) {
	in := `{"data":[{"id":"llmrouter","name":"LLM Router","settings":{"apiKey":"` + fakeKey + `","baseURL":"http://router/v1"},` +
		`"headers":{"x-user-token":"` + fakeUser + `"},"options":{"api_key":"x","userKey":"y","list":["a","` + fakeUser + `"]},"cost":1.50}]}`
	out := string(filterJSON([]byte(in)))
	for _, bad := range []string{fakeKey, fakeUser, "apiKey", "api_key", "userKey", "headers", "x-user-token"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in %s", bad, out)
		}
	}
	for _, good := range []string{`"baseURL":"http://router/v1"`, `"name":"LLM Router"`, `"list":["a"]`, `"cost":1.50`} {
		if !strings.Contains(out, good) {
			t.Fatalf("%q missing in %s", good, out)
		}
	}
}

func TestFilterJSONPassesOtherAnswersUnchanged(t *testing.T) {
	in := []byte(`{"data":[{"id":"msg_1","type":"assistant","content":[{"type":"text","text":"Hallo <b>"}]}],"z":1,"a":2}`)
	if out := filterJSON(in); !bytes.Equal(out, in) {
		t.Fatalf("changed: %s", out)
	}
	// a key in text that is not JSON is cut out all the same
	if out := string(filterJSON([]byte("broken apiKey " + fakeKey))); strings.Contains(out, fakeKey) {
		t.Fatalf("key left: %s", out)
	}
}

func TestFilterSecretsJSONAndEvents(t *testing.T) {
	res := &http.Response{Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"model":{"options":{"apiKey":"` + fakeKey + `"},"id":"m"}}`))}
	if err := filterSecrets(res); err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	if strings.Contains(string(body), fakeKey) || !strings.Contains(string(body), `"id":"m"`) || res.ContentLength != int64(len(body)) {
		t.Fatalf("json: %s (%d)", body, res.ContentLength)
	}

	stream := ": heartbeat\n\n" +
		`data: {"type":"session.text.delta","data":{"delta":"Hallo"}}` + "\n\n" +
		`data: {"type":"provider.updated","data":{"settings":{"apiKey":"` + fakeKey + `"},"headers":{"x-user-token":"` + fakeUser + `"},"id":"llmrouter"}}` + "\n\n"
	res = &http.Response{Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}
	if err := filterSecrets(res); err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	s := string(body)
	if strings.Contains(s, fakeKey) || strings.Contains(s, fakeUser) || strings.Contains(s, "headers") {
		t.Fatalf("events: %s", s)
	}
	if !strings.Contains(s, `data: {"type":"session.text.delta","data":{"delta":"Hallo"}}`+"\n") || !strings.Contains(s, ": heartbeat\n") || !strings.Contains(s, `"id":"llmrouter"`) {
		t.Fatalf("events changed too much: %s", s)
	}
}

// BRAIN_FILTER_SAMPLES=<folder>: real answers of an opencode server, saved as files, are filtered
// here; the test prints no value, only whether a key is left.
func TestFilterRealSamples(t *testing.T) {
	dir := os.Getenv("BRAIN_FILTER_SAMPLES")
	if dir == "" {
		t.Skip("no samples")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		out := filterJSON(raw)
		if secretText.Match(out) {
			t.Errorf("%s: a key is left", filepath.Base(f))
		}
		var v any
		if err := json.Unmarshal(out, &v); err != nil {
			t.Errorf("%s: no JSON after filtering", filepath.Base(f))
		}
		t.Logf("%s: %d → %d bytes", filepath.Base(f), len(raw), len(out))
	}
}
