package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Text versions of documents: `.opencode/files/<name>.<8 hex>.md` beside the document, and what the
// excel program worked out (`<name>.werte.<8 hex>.md`). They belong to the document, and the skill's
// helper (doc2md.py, tidy) removes those of a changed or missing one the next time it works in that
// folder. In a chat's own folder there is no next time once the chat was deleted or took its files
// along: the text of a document stayed there without the document (win-test, Beta 315).

var textVersion = regexp.MustCompile(`^(.+?)(?:\.werte)?\.[0-9a-f]{8}(?:\.md(?:\.ocr|\.part)?)?$`)

// dropTextVersions removes, in a chat's own folder and below it, the text versions whose document is
// gone. In any other folder nothing: there the document may only be away for a while.
func (e *env) dropTextVersions(dir string) int {
	if !e.ownChatFolder(dir) {
		return 0
	}
	stores := []string{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == "files" && filepath.Base(filepath.Dir(path)) == ".opencode" {
			stores = append(stores, path)
			return filepath.SkipDir
		}
		return nil
	})
	n := 0
	for _, store := range stores {
		beside, err := os.ReadDir(filepath.Dir(filepath.Dir(store)))
		if err != nil {
			continue // not readable just now: nothing goes
		}
		there := map[string]bool{}
		for _, f := range beside {
			if !f.IsDir() {
				there[strings.ToLower(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())))] = true
			}
		}
		entries, err := os.ReadDir(store)
		if err != nil {
			continue
		}
		left := 0
		for _, f := range entries {
			if f.Name() == "index.json" || f.Name() == "index.json.tmp" {
				continue // the helper's list of the versions
			}
			m := textVersion.FindStringSubmatch(f.Name())
			if m == nil || there[strings.ToLower(m[1])] || os.RemoveAll(filepath.Join(store, f.Name())) != nil {
				left++
				continue
			}
			n++
		}
		if left == 0 {
			_ = os.Remove(filepath.Join(store, "index.json"))
			_ = os.Remove(filepath.Join(store, "index.json.tmp"))
		}
	}
	return n
}
