package main

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

// Every call wissenAction knows is also let through by the app's server: »wissen/description«
// was handled there but not routed, so the window's description field answered »unbekannt«
// (found while building the acceptance area »wissen«).
func TestWissenActionsAreRouted(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	quoted := regexp.MustCompile(`"(wissen/[a-z-]+)"`)
	names := func(text string) map[string]bool {
		out := map[string]bool{}
		for _, m := range quoted.FindAllStringSubmatch(text, -1) {
			out[m[1]] = true
		}
		return out
	}
	// the cases of wissenAction's switch
	body := read("wissen.go")
	start := regexp.MustCompile(`func \(a \*appServer\) wissenAction\(`).FindStringIndex(body)
	end := regexp.MustCompile(`\nfunc \(a \*appServer\) wissenOfChat\(`).FindStringIndex(body)
	if start == nil || end == nil {
		t.Fatal("wissenAction not found")
	}
	handled := map[string]bool{}
	for _, m := range regexp.MustCompile(`case ([^:]+):`).FindAllStringSubmatch(body[start[0]:end[0]], -1) {
		for n := range names(m[1]) {
			handled[n] = true
		}
	}
	// the POST route of the server that hands them to wissenAction
	server := read("app_server.go")
	route := regexp.MustCompile(`(?s)case ("wissen/suggest"[^:]*):`).FindStringSubmatch(server)
	if route == nil {
		t.Fatal("the route of wissenAction not found in app_server.go")
	}
	routed := names(route[1])
	missing := []string{}
	for n := range handled {
		if !routed[n] {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	if len(handled) < 15 || len(missing) > 0 {
		t.Errorf("handled %d, not routed: %v", len(handled), missing)
	}
}
