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

// A router that knows the setup key »lre-gut«, one API key and one person.
func fakeProvisionRouter(t *testing.T) (*httptest.Server, *[]map[string]any) {
	var issued []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, basic := r.BasicAuth()
		if r.Header.Get("Authorization") != "Bearer lre-gut" && !(basic && user == "admin" && password == "geheim") {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"Einrichtungsschlüssel ungültig"}`)
			return
		}
		switch r.URL.Path {
		case "/provision/options":
			io.WriteString(w, `{"keys":[{"id":3,"name":"ar-sitzung"}],"users":[{"id":7,"name":"anna","display_name":"Anna"}],"pii_url":"https://pii.example"}`)
		case "/provision/device":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			issued = append(issued, body)
			io.WriteString(w, `{"key":"lr-neu","user_key":"lru-neu","pii_url":"https://pii.example/"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &issued
}

func TestRouterBaseTakesAddressWithOrWithoutV1(t *testing.T) {
	for in, want := range map[string]string{"https://r.example/v1/": "https://r.example", "http://r:8080": "http://r:8080", "https://r.example/v1": "https://r.example"} {
		if got, err := routerBase(in); err != nil || got != want {
			t.Errorf("%s → %q %v", in, got, err)
		}
	}
	if _, err := routerBase("r.example"); err == nil {
		t.Error("address without scheme taken")
	}
}

func TestProvisionThroughTheWindowNeedsAdminKeyAndFillsAccessData(t *testing.T) {
	router, issued := fakeProvisionRouter(t)
	d := newDevice(t)
	f := newFakeServices(t)
	d.servicesManifest(f, 1)
	t.Setenv(adminKeyEnv, "")
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", srv.port)
	call := func(path, body string, admin bool) (int, string) {
		req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
		req.Header.Set("X-Token", srv.token)
		if admin {
			req.Header.Set("X-Admin-Key", testAdminKey)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	good := `{"prov":{"router":"` + router.URL + `/v1","setup_key":"lre-gut"}}`
	if code, _ := call("/api/provision/options", good, false); code != 403 {
		t.Fatalf("options without admin key: %d", code)
	}
	if code, body := call("/api/provision/options", good, true); code != 200 || !strings.Contains(body, "ar-sitzung") || !strings.Contains(body, "Anna") {
		t.Fatalf("options: %d %s", code, body)
	}
	// a wrong setup key is the router's answer, never the 403 of a wrong admin key
	if code, body := call("/api/provision/options", `{"prov":{"router":"`+router.URL+`","setup_key":"lre-falsch"}}`, true); code != 422 || !strings.Contains(body, "ungültig") {
		t.Fatalf("wrong setup key: %d %s", code, body)
	}
	// the router's admin password opens it as well (router 0.1.318)
	if code, body := call("/api/provision/options", `{"prov":{"router":"`+router.URL+`","setup_key":"geheim"}}`, true); code != 200 || !strings.Contains(body, "ar-sitzung") {
		t.Fatalf("admin password: %d %s", code, body)
	}
	code, body := call("/api/provision/device", `{"prov":{"router":"`+router.URL+`/","setup_key":"lre-gut","key_id":3,"user_id":7}}`, true)
	if code != 200 {
		t.Fatalf("device: %d %s", code, body)
	}
	var got struct {
		Values map[string]string `json:"values"`
		Label  string            `json:"label"`
	}
	json.Unmarshal([]byte(body), &got)
	want := map[string]string{"llmrouter.url": router.URL + "/v1", "llmrouter.key": "lr-neu", "nutzer.key": "lru-neu", "piivault.url": "https://pii.example"}
	for k, v := range want {
		if got.Values[k] != v {
			t.Errorf("%s = %q, want %q", k, got.Values[k], v)
		}
	}
	if len(*issued) != 1 || (*issued)[0]["key_id"] != float64(3) || (*issued)[0]["user_id"] != float64(7) || (*issued)[0]["label"] != got.Label || got.Label == "" {
		t.Errorf("router asked with %v, label %q", *issued, got.Label)
	}
}
