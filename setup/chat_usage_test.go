package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func usageMsgs(t *testing.T, raw string) []ocUsageMsg {
	t.Helper()
	var list []ocUsageMsg
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// The context as opencode's TUI counts it: the newest step with tokens, all five kinds.
func TestChatUsageNewestStep(t *testing.T) {
	newest := usageMsgs(t, `[
		{"id":"m9","type":"idle"},
		{"id":"m8","type":"assistant","model":{"id":"rhapsody-4.1","providerID":"llmrouter"},"cost":0.001,
		 "tokens":{"input":1003,"output":302,"reasoning":457,"cache":{"read":58624,"write":10}}},
		{"id":"m7","type":"assistant","tokens":{"input":5,"output":5,"reasoning":0,"cache":{"read":5,"write":0}}}]`)
	first := usageMsgs(t, `[
		{"id":"m1","type":"agent-switched"},
		{"id":"m2","type":"user","text":"12345678"},
		{"id":"m3","type":"assistant","tokens":{"input":2000,"output":50,"reasoning":0,"cache":{"read":10000,"write":0}}}]`)
	u := usageFrom(newest, first)
	if u.Used != 1003+302+457+58624+10 || u.Last != "m8" || u.Model != "llmrouter/rhapsody-4.1" {
		t.Fatalf("%+v", u)
	}
	// the first prompt without its message (8 characters ≈ 2 tokens)
	if u.Fixed != 12000-2 || u.Compacted != 0 {
		t.Fatalf("fixed %d", u.Fixed)
	}
}

// After a compaction: the fixed part and the summary, and when it was.
func TestChatUsageAfterCompaction(t *testing.T) {
	newest := usageMsgs(t, `[
		{"id":"m9","type":"compaction","status":"completed","time":{"created":100,"completed":150},
		 "tokens":{"input":90000,"output":3000,"reasoning":0,"cache":{"read":0,"write":0}}},
		{"id":"m8","type":"assistant","tokens":{"input":90000,"output":10,"reasoning":0,"cache":{"read":0,"write":0}}}]`)
	first := usageMsgs(t, `[{"id":"m3","type":"assistant","tokens":{"input":12000,"output":5,"reasoning":0,"cache":{"read":0,"write":0}}}]`)
	u := usageFrom(newest, first)
	if u.Used != 15000 || u.Compacted != 150 || u.Fixed != 12000 {
		t.Fatalf("%+v", u)
	}
	// a new chat: nothing yet
	if u := usageFrom(nil, nil); u.Used != 0 || u.Fixed != 0 || u.Last != "" {
		t.Fatalf("%+v", u)
	}
}

// opencode 2.6.4 keeps 15 % free, at least 16.000 from a limit of 32.000 on.
func TestCompactReserve(t *testing.T) {
	for limit, want := range map[int64]int64{0: 0, 20000: 3000, 32000: 16000, 100000: 16000, 128000: 19200, 1024000: 153600} {
		if got := compactReserve(limit); got != want {
			t.Errorf("%d: %d, want %d", limit, got, want)
		}
	}
}

func TestModelLimitFromConfig(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	os.MkdirAll(e.configDir(), 0o755)
	os.WriteFile(filepath.Join(e.configDir(), "opencode.json"), []byte(`{"provider":{
		"llmrouter":{"options":{"apiKey":"lr-secret"},"models":{
			"rhapsody-4.1":{"limit":{"context":1024000,"output":131072},"cost":{"input":0.15,"output":0.6}},
			"canto-4":{"limit":{"context":100000,"input":90000},"cost":{"input":0,"output":0}}}}}}`), 0o644)
	if limit, free := e.modelLimit("llmrouter/rhapsody-4.1"); limit != 1024000 || free {
		t.Fatal(limit, free)
	}
	if limit, free := e.modelLimit("llmrouter/canto-4"); limit != 90000 || !free {
		t.Fatal(limit, free)
	}
	if limit, _ := e.modelLimit("llmrouter/unbekannt"); limit != 0 {
		t.Fatal(limit)
	}
}

// The router's session cost sits beside its cost summary, with the same address and keys.
func TestRouterSessionCall(t *testing.T) {
	c := routerSessionCall(&serviceCall{URLFile: "llmrouter.url", Path: "/usage/summary", KeyFile: "llmrouter.key", UserKeyFile: "nutzer.key"}, "ses_abc")
	if c == nil || c.Path != "/usage/client-sessions/ses_abc" || c.KeyFile != "llmrouter.key" || c.UserKeyFile != "nutzer.key" {
		t.Fatalf("%+v", c)
	}
	if routerSessionCall(&serviceCall{Path: "/v1/me"}, "x") != nil || routerSessionCall(nil, "x") != nil {
		t.Fatal("only beside the summary")
	}
}
