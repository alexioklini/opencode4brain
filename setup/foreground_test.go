package main

// On Windows an opened Explorer, browser or Notepad came up behind the Brain-Agent window
// (win-test, Beta 215): only a process holding the foreground may bring a window to the front.
// The openers pass the right on (startInFront), the window grants it before a request the user
// started (brainForeground). The sources are read here, so the test also guards the Windows files
// on a Mac.

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestWindowsOpenersComeToTheFront(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	place, sessions, window := read("place_windows.go"), read("sessions_windows.go"), read("window_windows.go")

	if !regexp.MustCompile(`func startInFront\(cmd \*exec\.Cmd\) error \{\s*allowForeground\(\)\s*return cmd\.Start\(\)`).MatchString(place) {
		t.Error("startInFront must call allowForeground before the program starts")
	}
	// Every program that opens a window for the user goes through startInFront.
	for _, src := range []string{place, sessions} {
		for _, m := range regexp.MustCompile(`[^\n]*exec\.Command\("(explorer\.exe|rundll32|notepad\.exe)"[^\n]*`).FindAllString(src, -1) {
			if !strings.Contains(m, "startInFront(") {
				t.Errorf("opens without passing the foreground on: %s", strings.TrimSpace(m))
			}
		}
	}
	for _, fn := range []string{"openURL", "openFile", "revealFile", "openDesktop", "openTerminal"} {
		src := place
		if fn == "revealFile" {
			src = sessions
		}
		body := funcBody(src, "func (e *env) "+fn+"(")
		if body == "" {
			t.Errorf("%s not found", fn)
			continue
		}
		if strings.Contains(body, ".Start()") || !strings.Contains(body, "startInFront(") {
			t.Errorf("%s starts its program without startInFront", fn)
		}
	}
	if !regexp.MustCompile(`w\.Bind\("brainForeground", func\(\) \{ allowForeground\(\) \}\)`).MatchString(window) {
		t.Error("the window must bind brainForeground to allowForeground")
	}

	app := read("ui/app.js")
	api := funcBody(app, "function api(")
	if !strings.Contains(api, "return inFront(method).then(") {
		t.Error("api() must ask for the foreground before its request")
	}
	in := funcBody(app, "function inFront(")
	if !strings.Contains(in, "window.brainForeground()") || !strings.Contains(in, "method === 'GET'") {
		t.Errorf("inFront: %q", in)
	}
}

// funcBody: the text of a function from its head to the first line that is only "}".
func funcBody(src, head string) string {
	i := strings.Index(src, head)
	if i < 0 {
		return ""
	}
	rest := src[i:]
	if j := strings.Index(rest, "\n}"); j >= 0 {
		return rest[:j]
	}
	return rest
}
