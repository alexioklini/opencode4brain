package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// What the commands of a chat printed. opencode writes one file per command
// (<data>/opencode/shell/<…>/sh_….out) and leaves it there when the chat is deleted: 2463 of them on
// mac-test, the chats long gone (Beta 293). They go with their chat (deleteChat); what is older than
// shellKeep goes with the daily tidying, whatever chat it was – the text the model read stands in the
// chat itself.

const shellKeep = 7 * 24 * time.Hour

var shellID = regexp.MustCompile(`\bsh_[A-Za-z0-9]{10,60}\b`)

func (e *env) opencodeData() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "opencode")
	}
	return filepath.Join(e.home, ".local", "share", "opencode")
}

// shellOutputs: the files of the commands that the messages of these chats name.
func (e *env) shellOutputs(chats []string) []string {
	ids := map[string]bool{}
	for _, id := range chats {
		messages, err := e.allMessages(id)
		if err != nil {
			continue // the daily tidying gets them
		}
		for _, m := range messages {
			for _, one := range shellID.FindAllString(string(json.RawMessage(m)), -1) {
				ids[one] = true
			}
		}
	}
	var out []string
	for id := range ids {
		found, _ := filepath.Glob(filepath.Join(e.opencodeData(), "shell", "*", id+".out"))
		out = append(out, found...)
	}
	return out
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
