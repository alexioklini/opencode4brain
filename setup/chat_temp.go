package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// opencode's temporary folder, <Temp>/opencode: a folder per session (<id>), and what the models put
// beside them. The chat's own folder went with it, those of its helpers did not, nor did loose files:
// 144 folders without a chat on win-test (Beta 295), rendered pages of scans among them.

func ocTemp() string { return filepath.Join(os.TempDir(), "opencode") }

var tempSession = regexp.MustCompile(`^ses_[A-Za-z0-9]{3,60}$`)

// dropTemp removes a session's own temporary folder.
func dropTemp(id string) {
	if chatIDSafe.MatchString(id) {
		_ = os.RemoveAll(filepath.Join(ocTemp(), id))
	}
}

// tempLoose: what lies beside the sessions' folders and was named, with that place, in these chats; only
// what was written since `created` (ms) – an older thing of the same name belongs to another chat.
func (e *env) tempLoose(chats []string, created int64) []string {
	entries, err := os.ReadDir(ocTemp())
	if err != nil || created <= 0 {
		return nil
	}
	names := map[string]string{} // as written in a command → path
	for _, d := range entries {
		info, err := d.Info()
		if err != nil || strings.HasPrefix(d.Name(), "ses_") || !(info.IsDir() || info.Mode().IsRegular()) || info.ModTime().UnixMilli() < created {
			continue
		}
		names[strings.ToLower(d.Name())] = filepath.Join(ocTemp(), d.Name())
	}
	if len(names) == 0 {
		return nil
	}
	found := map[string]bool{}
	base := strings.ToLower(filepath.Base(os.TempDir()))
	for _, id := range chats {
		messages, err := e.allMessages(id)
		if err != nil {
			continue
		}
		for _, m := range messages {
			text := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(string(m), `\\`, "/"), "//", "/"))
			for name, path := range names {
				if found[path] {
					continue
				}
				// …/T/opencode/x, $TMPDIR/opencode/x, %TEMP%/opencode/x, $env:TEMP/opencode/x
				for _, place := range []string{base, "tmpdir", "tmpdir}", "temp", "temp%", "temp}"} {
					if namesFile(text, place+"/opencode/"+name) {
						found[path] = true
						break
					}
				}
			}
		}
	}
	var out []string
	for path := range found {
		out = append(out, path)
	}
	return out
}

// namesFile: path stands in text and ends there (»a.png« is not »a.png2«).
func namesFile(text, path string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], path)
		if i < 0 {
			return false
		}
		end := from + i + len(path)
		if end == len(text) || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_-.", rune(text[end])) ||
			(text[end] == '.' && (end+1 == len(text) || strings.ContainsRune(` "\`, rune(text[end+1])))) {
			return true
		}
		from = end
	}
}

// tidyTemp removes session folders nobody wrote to for shellKeep whose session is gone; how many.
func (e *env) tidyTemp(now time.Time) int {
	entries, _ := os.ReadDir(ocTemp())
	n := 0
	for _, d := range entries {
		dir := filepath.Join(ocTemp(), d.Name())
		if !d.IsDir() || !tempSession.MatchString(d.Name()) || now.Sub(newestIn(dir)) <= shellKeep {
			continue
		}
		var s ocSession
		if e.oc("GET", "/api/session/"+url.PathEscape(d.Name()), nil, &s) == nil {
			continue // still there
		}
		// gone, or opencode does not answer? Only when it answers now is the first a no
		var any []ocSession
		if e.oc("GET", "/api/session?limit=1", nil, &any) != nil {
			return n
		}
		if os.RemoveAll(dir) == nil {
			n++
		}
	}
	return n
}

func newestIn(dir string) time.Time {
	var at time.Time
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info.ModTime().After(at) {
			at = info.ModTime()
		}
		return nil
	})
	return at
}
