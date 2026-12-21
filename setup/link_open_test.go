package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenTargetOnlyEncodedFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Brain Agent", "Anhänge")
	_ = os.MkdirAll(dir, 0o755)
	file := filepath.Join(dir, "kunden-test (2).csv")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	encoded := "file://" + filepath.ToSlash(filepath.Dir(dir))
	// a folder, as the app opens it (»file://C:/…« unencoded): unchanged
	if got := openTarget(encoded, true); got != encoded {
		t.Fatalf("folder changed: %s", got)
	}
	// an encoded folder: unchanged too (only files become paths)
	encDir := "file://" + filepath.ToSlash(dir)
	encDir = encDir[:len("file://")] + encodePath(encDir[len("file://"):])
	if got := openTarget(encDir, true); got != encDir {
		t.Fatalf("encoded folder changed: %s", got)
	}
	// an encoded file: its path
	encFile := "file://" + encodePath(filepath.ToSlash(file))
	if got := openTarget(encFile, true); filepath.Clean(got) != filepath.Clean(file) {
		t.Fatalf("file: %s", got)
	}
	// other systems and other addresses: unchanged
	if got := openTarget(encFile, false); got != encFile {
		t.Fatal("other system changed")
	}
	if got := openTarget("https://www.oenb.at/a%20b", true); got != "https://www.oenb.at/a%20b" {
		t.Fatal("web address changed")
	}
}

func encodePath(p string) string {
	out := ""
	for _, r := range p {
		switch {
		case r == ' ':
			out += "%20"
		case r == 'ä':
			out += "%C3%A4"
		default:
			out += string(r)
		}
	}
	return out
}
