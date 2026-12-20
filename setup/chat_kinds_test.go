package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Prices per kind from opencode.json; reasoning at output's price unless named.
func TestModelPrices(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	os.MkdirAll(e.configDir(), 0o755)
	os.WriteFile(filepath.Join(e.configDir(), "opencode.json"), []byte(`{"provider":{"llmrouter":{"models":{
		"rhapsody-4.1":{"cost":{"input":0.28,"output":0.42,"cache_read":0.028,"cache_write":0.3}},
		"elegy-4":{"cost":{"input":1,"output":4,"reasoning":2}}}}}}`), 0o644)
	p := e.modelPrices("llmrouter/rhapsody-4.1")
	if p.Input != 0.28 || p.Output != 0.42 || p.Reasoning != 0.42 || p.CacheRead != 0.028 || p.CacheWrite != 0.3 {
		t.Fatalf("%+v", p)
	}
	if p := e.modelPrices("llmrouter/elegy-4"); p.Reasoning != 2 || p.Output != 4 {
		t.Fatalf("%+v", p)
	}
	if p := e.modelPrices("llmrouter/unbekannt"); p != (ocPrices{}) {
		t.Fatalf("%+v", p)
	}
}

// Every step at its own model's prices; what the session counts beyond the steps read at the
// session model's prices; compactions count, user messages do not.
func TestKindsFrom(t *testing.T) {
	msgs := usageMsgs(t, `[
		{"id":"m3","type":"assistant","model":{"id":"b","providerID":"p"},"tokens":{"input":1000,"output":200,"reasoning":100,"cache":{"read":9000,"write":0}}},
		{"id":"m2","type":"user","text":"hallo"},
		{"id":"m1","type":"assistant","model":{"id":"a","providerID":"p"},"tokens":{"input":2000,"output":300,"reasoning":0,"cache":{"read":0,"write":500}}},
		{"id":"m0","type":"compaction","status":"completed","tokens":{"input":100,"output":50,"reasoning":0,"cache":{"read":0,"write":0}}}]`)
	prices := map[string]ocPrices{
		"p/a": {Input: 1, Output: 2, Reasoning: 2, CacheRead: 0.1, CacheWrite: 1.25},
		"p/b": {Input: 10, Output: 20, Reasoning: 30, CacheRead: 1, CacheWrite: 12.5},
	}
	session := &ocTokens{Input: 4100, Output: 550, Reasoning: 100}
	session.Cache.Read, session.Cache.Write = 9000, 500
	k := kindsFrom(msgs, session, "p/a", func(r string) ocPrices { return prices[r] })
	// input: 1000 (b) + 2000 (a) + 100 (compaction, session model a) + 1000 rest (a)
	if k.Input.Tokens != 4100 || !near(k.Input.USD, (1000*10+2000*1+100*1+1000*1)/1e6) {
		t.Fatalf("input %+v", k.Input)
	}
	if k.Output.Tokens != 550 || !near(k.Output.USD, (200*20+300*2+50*2)/1e6) {
		t.Fatalf("output %+v", k.Output)
	}
	if k.Reasoning.Tokens != 100 || !near(k.Reasoning.USD, 100*30/1e6) {
		t.Fatalf("reasoning %+v", k.Reasoning)
	}
	if k.CacheRead.Tokens != 9000 || !near(k.CacheRead.USD, 9000*1/1e6) || k.CacheWrite.Tokens != 500 || !near(k.CacheWrite.USD, 500*1.25/1e6) {
		t.Fatalf("cache %+v %+v", k.CacheRead, k.CacheWrite)
	}
	// without the session's sum: the steps read only; a smaller sum never subtracts
	if k := kindsFrom(msgs, nil, "p/a", func(r string) ocPrices { return prices[r] }); k.Input.Tokens != 3100 {
		t.Fatal(k.Input)
	}
	if k := kindsFrom(msgs, &ocTokens{Input: 10}, "p/a", func(r string) ocPrices { return prices[r] }); k.Input.Tokens != 3100 {
		t.Fatal(k.Input)
	}
}
