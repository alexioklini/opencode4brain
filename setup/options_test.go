package main

import "testing"

// Every option a command line written by brain-setup itself carries keeps its value
// (automations: agents board-refresh … --execution X --trigger M; wissen sync … --zusammenfassen=…
// --modell=…), and an unlisted --name=value is never lost.
func TestParseOptionsKeepsValues(t *testing.T) {
	o, err := parseOptions([]string{"board-refresh", "local:a", "--execution", "x1", "--trigger", "schedule", "--neu=ja", "--force"},
		"trigger", "execution")
	if err != nil {
		t.Fatal(err)
	}
	if o.last("execution") != "x1" || o.last("trigger") != "schedule" || o.last("neu") != "ja" || !o.has("force") {
		t.Errorf("values lost: %+v", o.flags)
	}
	if len(o.values) != 2 {
		t.Errorf("a value became an argument: %v", o.values)
	}
}
