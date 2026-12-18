package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// »Feedback« above a chat: only the router's /v1/feedback routes pass, with the plugin's key, the
// user's key and the device's name added by the app (the window never sees a key).
func TestFeedbackCallGoesToTheRouterWithTheKeys(t *testing.T) {
	d := newDevice(t)
	var seen []string
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization")+" "+r.Header.Get("x-user-token")+" "+string(body))
		fmt.Fprint(w, `{"ok":true,"id":7}`)
	}))
	defer router.Close()
	writePiiConfig(d, "http://vault.example", `, "baseURL": "`+router.URL+`/v1", "apiKey": "ar-key"`)
	if o := d.env().piiOptions(); o.Router != router.URL || o.RouterKey != "ar-key" || o.UserKey != "lru-user" {
		t.Fatalf("options: %+v", o)
	}
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string) (int, map[string]any) {
		raw, _ := json.Marshal(map[string]any{"fb": map[string]string{"method": method, "path": path, "body": body}})
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/feedback", srv.port), strings.NewReader(string(raw)))
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, out := call("POST", "/v1/feedback", `{"session_id":"ses_1","rating":"good","client":{"app":"brain-agent"},"transcript":{}}`)
	if code != 200 || out["status"] != float64(200) || !strings.Contains(fmt.Sprint(out["body"]), `"id":7`) {
		t.Fatalf("send: %d %v", code, out)
	}
	// a long chat: several MB pass the window's request limit (bank device, 2026-12-18)
	big := `{"session_id":"ses_2","transcript":{"messages":["` + strings.Repeat("x", 3<<20) + `"]}}`
	if code, out := call("POST", "/v1/feedback", big); code != 200 || out["status"] != float64(200) {
		t.Fatalf("a long chat: %d %v", code, out)
	}
	seen = seen[:1]
	if len(seen) != 1 || !strings.HasPrefix(seen[0], "POST /v1/feedback Bearer ar-key lru-user ") ||
		!strings.Contains(seen[0], `"app":"brain-agent"`) || !strings.Contains(seen[0], `"hostname":`) || !strings.Contains(seen[0], `"setup":`) {
		t.Errorf("at the router: %q", seen)
	}
	if code, _ := call("GET", "/v1/feedback/mine?limit=50", ""); code != 200 || !strings.HasPrefix(seen[1], "GET /v1/feedback/mine?limit=50 Bearer ar-key lru-user") {
		t.Errorf("mine: %d %q", code, seen)
	}
	for _, bad := range [][2]string{{"GET", "/v1/feedback"}, {"POST", "/v1/feedback/mine?limit=5"}, {"DELETE", "/v1/feedback"},
		{"GET", "/v1/admin/feedback"}, {"GET", "/v1/feedback/mine?limit=5&user=x"}, {"POST", "/v1/chat/completions"}} {
		if code, _ := call(bad[0], bad[1], "{}"); code != 400 {
			t.Errorf("%s %s passed: %d", bad[0], bad[1], code)
		}
	}
	if len(seen) != 2 {
		t.Errorf("refused calls reached the router: %q", seen[2:])
	}
	// Without the router's options: a plain message, nothing sent.
	writePiiConfig(d, "http://vault.example", "")
	if code, _ := call("POST", "/v1/feedback", `{}`); code != 503 {
		t.Errorf("without a router: %d", code)
	}
}

func TestFeedbackMayReadTheChatsTokens(t *testing.T) {
	if !piiAllowed("GET", "/v1/sessions/ses_1/tokens") || piiAllowed("DELETE", "/v1/sessions/ses_1/tokens") {
		t.Error("tokens: only GET")
	}
}
