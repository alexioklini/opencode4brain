package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The files of the manifest stay, of each other file the version before; older ones go; files
// without a version stay.
func TestPruneDownloads(t *testing.T) {
	base := t.TempDir()
	e := &env{base: base, out: io.Discard, log: io.Discard, now: time.Now}
	dir := filepath.Join(base, "downloads")
	os.MkdirAll(dir, 0o755)
	names := []string{"opencode-2.6.4-darwin-arm64.zip", "opencode-2.6.3-darwin-arm64.zip", "opencode-2.6.1-darwin-arm64.zip",
		"brain-setup-0.40.22-darwin-arm64", "brain-setup-0.40.21-darwin-arm64", "brain-setup-0.40.9-darwin-arm64",
		"opencode-2.6.2-windows-x64.zip", "Hex-3.8.1-macos-arm64.zip", "nutzer.key"}
	for _, n := range names {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
	}
	m := &manifest{}
	m.Setup = &product{Files: map[string]artifact{"darwin-arm64": {File: "brain-setup-0.40.22-darwin-arm64"}}}
	m.Opencode = &product{Files: map[string]artifact{"darwin-arm64": {File: "opencode-2.6.4-darwin-arm64.zip"}}}
	e.pruneDownloads(m)
	for n, want := range map[string]bool{
		"opencode-2.6.4-darwin-arm64.zip": true, "opencode-2.6.3-darwin-arm64.zip": true, "opencode-2.6.1-darwin-arm64.zip": false,
		"brain-setup-0.40.22-darwin-arm64": true, "brain-setup-0.40.21-darwin-arm64": true, "brain-setup-0.40.9-darwin-arm64": false,
		"opencode-2.6.2-windows-x64.zip": true, "Hex-3.8.1-macos-arm64.zip": true, "nutzer.key": true,
	} {
		if got := exists(filepath.Join(dir, n)); got != want {
			t.Errorf("%s: there %v, want %v", n, got, want)
		}
	}
}
