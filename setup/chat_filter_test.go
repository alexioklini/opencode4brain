package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// made-up keys in the shape of the router's
const (
	fakeKey  = "lr-AAAAbbbbCCCCdddd1234"
	fakeUser = "lru-EEEEffffGGGGhhhh5678_xyz"
)

func upstreamAnswer(path, ct, body string) *http.Response {
	return &http.Response{Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body)),
		Request: &http.Request{URL: &url.URL{Path: path}}}
}

func passOn(t *testing.T, res *http.Response) string {
	t.Helper()
	if err := filterSecrets(res); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return string(b)
}

func TestFilterProviderAnswer(t *testing.T) {
	in := `{"data":[{"id":"llmrouter","name":"LLM Router","settings":{"apiKey":"` + fakeKey + `","baseURL":"http://router/v1"},` +
		`"headers":{"x-user-token":"` + fakeUser + `"},"options":{"api_key":"x","userKey":"y","list":["a","` + fakeUser + `"]},"cost":1.50}]}`
	for _, path := range []string{"/api/provider", "/api/model", "/api/model/default", "/api/config", "/api/agent"} {
		res := upstreamAnswer(path, "application/json", in)
		out := passOn(t, res)
		for _, bad := range []string{fakeKey, fakeUser, "apiKey", "api_key", "userKey", "headers", "x-user-token"} {
			if strings.Contains(out, bad) {
				t.Fatalf("%s: %q left in %s", path, bad, out)
			}
		}
		for _, good := range []string{`"baseURL":"http://router/v1"`, `"name":"LLM Router"`, `"list":["a"]`, `"cost":1.50`} {
			if !strings.Contains(out, good) {
				t.Fatalf("%s: %q missing in %s", path, good, out)
			}
		}
		if res.ContentLength != int64(len(out)) {
			t.Fatalf("%s: length %d for %d bytes", path, res.ContentLength, len(out))
		}
	}
}

// The conversation is never touched: a tool call with »headers«, a text that names a key.
func TestFilterLeavesConversation(t *testing.T) {
	msg := `{"data":[{"id":"msg_1","type":"assistant","content":[{"type":"text","text":"Der Schlüssel ` + fakeKey + ` ist ungültig"},` +
		`{"type":"tool","name":"webfetch","state":{"input":{"url":"https://x","headers":{"Authorization":"Bearer abc"}}}}]}],"list":["` + fakeUser + `"]}`
	for _, path := range []string{"/api/session/ses_1/message", "/api/session/ses_1/message/msg_1", "/api/session"} {
		if out := passOn(t, upstreamAnswer(path, "application/json", msg)); out != msg {
			t.Fatalf("%s changed: %s", path, out)
		}
	}
	// a key shorter than a real one is no key
	short := `{"data":{"settings":{"note":"lr-kurz"}}}`
	if out := string(filterJSON([]byte(short))); !strings.Contains(out, "lr-kurz") {
		t.Fatalf("short value removed: %s", out)
	}
}

func TestFilterEvents(t *testing.T) {
	delta := `data: {"id":"e1","type":"session.text.delta","data":{"sessionID":"ses_1","delta":"siehe ` + fakeKey + `"}}` + "\n"
	tool := `data: {"id":"e2","type":"session.tool.called","data":{"input":{"headers":{"x":"y"},"type":"provider.updated"}}}` + "\n"
	prov := `data: {"id":"e3","type":"provider.updated","data":{"settings":{"apiKey":"` + fakeKey + `"},"headers":{"x-user-token":"` + fakeUser + `"},"id":"llmrouter"}}` + "\n"
	stream := ": heartbeat\n\n" + delta + "\n" + tool + "\n" + prov + "\n"
	out := passOn(t, upstreamAnswer("/api/event", "text/event-stream", stream))
	if !strings.Contains(out, ": heartbeat\n\n"+delta+"\n"+tool+"\n") {
		t.Fatalf("conversation events changed: %s", out)
	}
	if strings.Contains(out, fakeUser) || strings.Count(out, fakeKey) != 1 || !strings.Contains(out, `"id":"llmrouter"`) {
		t.Fatalf("provider event not filtered: %s", out)
	}
}

// BRAIN_FILTER_SAMPLES=<folder>: real answers of an opencode server (<path with _>.json, e.g.
// provider.json, model_default.json), filtered here; the test prints no value, only whether a key is left.
func TestFilterRealSamples(t *testing.T) {
	dir := os.Getenv("BRAIN_FILTER_SAMPLES")
	if dir == "" {
		t.Skip("no samples")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		path := "/api/" + strings.ReplaceAll(strings.TrimSuffix(filepath.Base(f), ".json"), "_", "/")
		out := passOn(t, upstreamAnswer(path, "application/json", string(raw)))
		if secretText.MatchString(out) {
			t.Errorf("%s: a key is left", path)
		}
		var v any
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Errorf("%s: no JSON after filtering", path)
		}
		t.Logf("%s: %d → %d bytes", path, len(raw), len(out))
	}
}
