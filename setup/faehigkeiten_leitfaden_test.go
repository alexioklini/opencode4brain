package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A connector with instructions and a guide tool: the page gets both; one without them, nothing.
func TestGuideOfAConnector(t *testing.T) {
	e, _ := eventsEnv(t)
	withGuide := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &req)
		if r.Header.Get("X-Tambas-User") != "anna" {
			w.WriteHeader(401)
			return
		}
		res := `{}`
		switch req.Method {
		case "initialize":
			res = `{"protocolVersion":"2025-06-18","instructions":"Start at IE05."}`
		case "tools/list":
			res = `{"tools":[{"name":"tambas_query","inputSchema":{"required":["sql"]}},{"name":"tambas_guide","inputSchema":{}}]}`
			if !withGuide {
				res = `{"tools":[{"name":"tambas_query","inputSchema":{"required":["sql"]}}]}`
			}
		case "tools/call":
			if req.Params.Name != "tambas_guide" {
				t.Error("called", req.Params.Name)
			}
			res = `{"content":[{"type":"text","text":"# Leitfaden\n\nIE05 zuerst."}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, res)
	}))
	t.Cleanup(srv.Close)
	put(t, e.configFile(), fmt.Sprintf(`{"mcp": {"servers": {"tambas": {"type": "remote", "url": %q, "oauth": false, "headers": {"X-Tambas-User": "anna"}}}}}`, srv.URL+"/mcp"))
	a := &appServer{base: e, token: "tok"}
	view, err := a.guideView("tambas")
	if err != nil || view["instructions"] != "Start at IE05." || view["guide"] != "# Leitfaden\n\nIE05 zuerst." {
		t.Fatal(view, err)
	}
	withGuide = false
	guideMu.Lock()
	guideCache = map[string]guideEntry{}
	guideMu.Unlock()
	if view, err := a.guideView("tambas"); err != nil || view["guide"] != "" || view["instructions"] != "Start at IE05." {
		t.Fatal(view, err)
	}
	if _, err := a.guideView("gibtsnicht"); err == nil {
		t.Error("no error for an unknown connector")
	}
}
