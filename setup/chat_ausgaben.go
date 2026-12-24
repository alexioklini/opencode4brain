package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// What the commands of a chat printed. opencode writes one file per command
// (<data>/opencode/shell/<…>/sh_….out) and leaves it there when the chat is deleted: 2463 of them on
// mac-test, the chats long gone (Beta 293). They go with their chat (deleteChat); what is older than
// shellKeep (two days) goes with the daily tidying, whatever chat it was – the text the model read stands in the
// chat itself.

const shellKeep = 48 * time.Hour

var shellID = regexp.MustCompile(`\bsh_[A-Za-z0-9]{10,60}\b`)

func (e *env) opencodeData() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "opencode")
	}
	return filepath.Join(e.home, ".local", "share", "opencode")
}

// shellOutputs: the files of the commands of these chats. Only a command in the background names its
// file (sh_…); for the others opencode keeps no link (checked on both VMs, 24.12.2026: 0 of 17) – but
// the file was last written while the command ran, and the message holds from when to when. Another
// chat's command of the same second goes too: its text stands in that chat.
func (e *env) shellOutputs(chats []string) []string {
	ids := map[string]bool{}
	type span struct{ from, to int64 }
	var spans []span
	for _, id := range chats {
		messages, err := e.allMessages(id)
		if err != nil {
			continue // the daily tidying gets them
		}
		for _, m := range messages {
			for _, one := range shellID.FindAllString(string(m), -1) {
				ids[one] = true
			}
			var msg struct {
				Content []shellPart `json:"content"`
				Parts   []shellPart `json:"parts"`
			}
			if json.Unmarshal(m, &msg) != nil {
				continue
			}
			for _, p := range append(msg.Content, msg.Parts...) {
				if name := p.Name + p.Tool; name != "shell" && name != "bash" {
					continue
				}
				from, to := p.Time.Ran, p.Time.Completed
				if from == 0 {
					from = p.Time.Created
				}
				if from == 0 {
					continue
				}
				if to == 0 { // stopped, or still open when the chat ended
					to = from + int64(10*time.Minute/time.Millisecond)
				}
				spans = append(spans, span{from - 1000, to + 2000})
			}
		}
	}
	var out []string
	files, _ := filepath.Glob(filepath.Join(e.opencodeData(), "shell", "*", "sh_*.out"))
	for _, f := range files {
		if ids[strings.TrimSuffix(filepath.Base(f), ".out")] {
			out = append(out, f)
			continue
		}
		info, err := os.Lstat(f)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		at := info.ModTime().UnixMilli()
		for _, s := range spans {
			if at >= s.from && at <= s.to {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// shellPart: a tool call in a stored message, as opencode 2.6 keeps it.
type shellPart struct {
	Name string `json:"name"`
	Tool string `json:"tool"`
	Time struct {
		Created   int64 `json:"created"`
		Ran       int64 `json:"ran"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

// tidyShellOutputs: the outputs of commands nobody wrote to for shellKeep; how many went.
func (e *env) tidyShellOutputs(now time.Time) int {
	n := 0
	files, _ := filepath.Glob(filepath.Join(e.opencodeData(), "shell", "*", "sh_*.out"))
	for _, f := range files {
		if info, err := os.Lstat(f); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > shellKeep && os.Remove(f) == nil {
			n++
		}
	}
	return n
}
