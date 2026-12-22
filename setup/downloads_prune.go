package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
)

// downloadVersion: a file of the manifest named with its version (»opencode-2.6.4-darwin-arm64.zip«,
// »brain-setup-app-0.40.22-windows-x64.zip«): what is before and after the version names the file.
var downloadVersion = regexp.MustCompile(`^(.+?)-(\d+(?:\.\d+)+)(-.+|\.[a-z]+)?$`)

var manifestFileName = regexp.MustCompile(`"file":"([^"]+)"`)

// pruneDownloads tidies ~/.brain-setup/downloads after an update that went through: the files the
// manifest names stay, and of each other file the newest version before (a fallback); older
// versions go. Files without a version in their name are not touched.
func (e *env) pruneDownloads(m *manifest) {
	if m == nil {
		return
	}
	dir := filepath.Join(e.base, "downloads")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	named := map[string]bool{}
	if data, err := json.Marshal(m); err == nil {
		for _, x := range manifestFileName.FindAllStringSubmatch(string(data), -1) {
			named[x[1]] = true
		}
	}
	if len(named) == 0 {
		return
	}
	type file struct{ name, version string }
	groups := map[string][]file{}
	for _, d := range entries {
		if d.IsDir() || named[d.Name()] {
			continue
		}
		x := downloadVersion.FindStringSubmatch(d.Name())
		if x == nil {
			continue
		}
		groups[x[1]+"\x00"+x[3]] = append(groups[x[1]+"\x00"+x[3]], file{d.Name(), x[2]})
	}
	removed := 0
	for _, list := range groups {
		newest := 0
		for i, f := range list {
			if compareVersions(f.version, list[newest].version) > 0 {
				newest = i
			}
		}
		for i, f := range list {
			if i != newest && os.Remove(filepath.Join(dir, f.name)) == nil {
				removed++
			}
		}
	}
	if removed > 0 {
		e.say("• %d alte Downloads entfernt", removed)
	}
}
