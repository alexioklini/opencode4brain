package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps the computer's own opencode out of the tests: a folder in the search path
// that holds one is dropped, so foreignCLI does not report it as »another opencode first«.
func TestMain(m *testing.M) {
	var keep []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := exec.LookPath(filepath.Join(dir, "opencode")); err == nil && dir != "" {
			continue
		}
		keep = append(keep, dir)
	}
	os.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
	// Tests take a new state at once; TestAgentSpreadsANewStateOverTheDevices sets it.
	agentSpread, forcedSpread = 0, 0
	pluginRetryDelay = 0 // a stand-in service without plugins is not waited for
	os.Exit(m.Run())
}
