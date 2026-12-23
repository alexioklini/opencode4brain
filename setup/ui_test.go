package main

// The window's scripts share their functions: every name called as name(…) at the start of an
// expression must be defined in one of them, a browser builtin, or a method. A lost helper
// (choose() in 0.7.0) otherwise only shows as a button that does nothing.

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestWindowScriptsDefineWhatTheyCall(t *testing.T) {
	var all strings.Builder
	for _, f := range []string{"ui/local.js", "ui/steward.js", "ui/wissen.js", "ui/uebersetzungen.js", "ui/besprechung.js", "ui/faehigkeiten.js", "ui/agentcaps.js", "ui/boards.js", "ui/boards_central.js", "ui/boardchat.js", "ui/pii.js", "ui/mail.js", "ui/feedback.js", "ui/sicherheit.js", "ui/unteragenten.js", "ui/belege.js", "ui/projekte.js", "ui/kontext.js", "ui/leiste.js", "ui/app.js"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(data)
		all.WriteString("\n")
	}
	src := stripJS(all.String())
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`function\s+([A-Za-z_$][\w$]*)\s*\(|(?:var|let|const)\s+([A-Za-z_$][\w$]*)\s*=\s*function`).FindAllStringSubmatch(src, -1) {
		defined[m[1]+m[2]] = true
	}
	for _, m := range regexp.MustCompile(`(?:var|let|const)\s+([A-Za-z_$][\w$]*)\s*=`).FindAllStringSubmatch(src, -1) {
		defined[m[1]] = true // local helpers such as var opt = function …
	}
	// Parameters (then, reject, job …) and further names of a var list (var a = 1, fix = function …).
	for _, m := range regexp.MustCompile(`function\s*[\w$]*\s*\(([^)]*)\)`).FindAllStringSubmatch(src, -1) {
		for _, p := range strings.Split(m[1], ",") {
			defined[strings.TrimSpace(p)] = true
		}
	}
	for _, m := range regexp.MustCompile(`,\s*([A-Za-z_$][\w$]*)\s*=\s*function`).FindAllStringSubmatch(src, -1) {
		defined[m[1]] = true
	}
	builtin := map[string]bool{}
	for _, b := range strings.Fields(`if for while switch return function typeof catch Promise Number String Boolean Object Array Date Math JSON
		parseInt parseFloat isNaN isFinite encodeURIComponent decodeURIComponent setTimeout setInterval clearTimeout clearInterval fetch
		EventSource XMLHttpRequest URLSearchParams Blob MediaRecorder AudioContext Int16Array RegExp Error DOMParser XMLSerializer MutationObserver ResizeObserver Intl new delete in of
		drawBoard`) { // drawBoard: board.js of the plugin opencode-ansichten, loaded by boards.js when needed
		builtin[b] = true
	}
	missing := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:^|[^\w$.])([A-Za-z_$][\w$]*)\s*\(`).FindAllStringSubmatch(src, -1) {
		name := m[1]
		if !defined[name] && !builtin[name] {
			missing[name] = true
		}
	}
	if len(missing) > 0 {
		t.Errorf("called but not defined: %v", missing)
	}
}

// stripJS: the code without strings, regular expressions in the usual places, and comments.
func stripJS(src string) string {
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += end + 3
		case c == '\'' || c == '"' || c == '`':
			for i++; i < len(src) && src[i] != c; i++ {
				if src[i] == '\\' {
					i++
				}
			}
			b.WriteString("''")
		case c == '/' && regexStart(b.String()):
			for i++; i < len(src) && src[i] != '/' && src[i] != '\n'; i++ {
				if src[i] == '\\' {
					i++
				} else if src[i] == '[' {
					for i++; i < len(src) && src[i] != ']'; i++ {
						if src[i] == '\\' {
							i++
						}
					}
				}
			}
			b.WriteString("/r/")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// regexStart: a slash after these begins a regular expression, not a division.
func regexStart(before string) bool {
	t := strings.TrimRight(before, " \t\n")
	if t == "" {
		return true
	}
	return strings.ContainsAny(t[len(t)-1:], "(,=:[!&|?{};+-*%<>~^")
}
