package main

import (
	"encoding/json"
	"testing"
)

func TestTrayCostsInEurosWhileBudgetRuns(t *testing.T) {
	c := &costs{Periods: map[string]costPeriod{"today": {CostUSD: 0.84}, "last_30_days": {CostUSD: 1.38}}}
	if _, _, ok := c.ownEuros(); ok {
		t.Fatal("no budget: dollars stay")
	}
	c.Budget = json.RawMessage(`{"state":"running","me":{"today":{"spent_eur":0.69},"last_30_days":{"spent_eur":1.2}}}`)
	today, month, ok := c.ownEuros()
	if !ok || today != "0,69 €" || month != "1,20 €" {
		t.Fatalf("got %q %q %v", today, month, ok)
	}
	if got := euros(1.225); got != "1,23 €" {
		t.Fatalf("rounding like the window: %q", got)
	}
	c.Budget = json.RawMessage(`{"state":"none"}`)
	if _, _, ok := c.ownEuros(); ok {
		t.Fatal("budget not running: dollars stay")
	}
}
