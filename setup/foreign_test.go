package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An npm package found by its "bin" entry, scoped or not, and leftovers removed only
// when their package is gone.
func TestForeignNpmPackageAndShims(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	write("left-pad/package.json", `{"name":"left-pad","bin":{"left-pad":"x.js"}}`)
	write("@opencode/cli/package.json", `{"name":"@opencode/cli","bin":{"opencode":"bin/opencode"}}`)
	if got := npmPackageWithBin(root, "opencode"); got != "@opencode/cli" {
		t.Fatalf("scoped: %q", got)
	}
	os.RemoveAll(filepath.Join(root, "@opencode"))
	write("opencode-ai/package.json", `{"name":"opencode-ai","bin":"bin/opencode"}`)
	write("opencode/package.json", `{"name":"opencode","bin":"index.js"}`)
	if got := npmPackageWithBin(root, "opencode"); got != "opencode" && got != "opencode-ai" {
		t.Fatalf("plain: %q", got)
	}

	bin := t.TempDir()
	cmd := "@ECHO off\r\n\"%_prog%\"  \"%dp0%\\node_modules\\@opencode\\cli\\bin\\opencode\" %*\r\n"
	os.WriteFile(filepath.Join(bin, "opencode.cmd"), []byte(cmd), 0o644)
	os.WriteFile(filepath.Join(bin, "opencode.ps1"), []byte(`& "$basedir/node_modules/opencode-ai/bin/opencode" $args`), 0o644)
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\necho mine\n"), 0o755)
	e := &env{goos: "windows"}
	removed := e.removeShims(&foreignCLI{binDir: bin, root: root})
	// @opencode/cli is gone, opencode-ai is still installed, the third is no npm starter.
	if len(removed) != 1 || !strings.HasSuffix(removed[0], "opencode.cmd") {
		t.Fatalf("removed %v", removed)
	}
	if !exists(filepath.Join(bin, "opencode.ps1")) || !exists(filepath.Join(bin, "opencode")) {
		t.Fatal("removed too much")
	}
}

func TestDownloadMeter(t *testing.T) {
	var out bytes.Buffer
	e := &env{out: &out, interactive: true}
	m := e.meter("x.zip")
	m(50<<20, 100<<20)
	m(100<<20, 100<<20)
	if !strings.Contains(out.String(), " 50 %") || !strings.Contains(out.String(), "100 von 100 MB\n") {
		t.Fatalf("terminal: %q", out.String())
	}
	out.Reset()
	e.interactive = false
	m = e.meter("x.zip")
	m(60<<20, 100<<20)
	m(100<<20, 100<<20)
	if out.String() != "  … 25 %\n  … 50 %\n  … 75 %\n  … 100 %\n" {
		t.Fatalf("pipe: %q", out.String())
	}
	var seen []int64
	e.onProgress = func(_ string, done, _ int64) { seen = append(seen, done) }
	m = e.meter("x.zip")
	m(1, 10)
	m(2, 10) // within 250 ms: skipped
	m(-1, 10)
	if len(seen) != 2 || seen[1] != -1 {
		t.Fatalf("app: %v", seen)
	}
}
