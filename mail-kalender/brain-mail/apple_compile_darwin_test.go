//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Every AppleScript brain-mail hands to osascript must compile. osacompile only translates the
// text; it sends Mail nothing and reads no mail. A script that does not compile fails as a whole,
// as asCompose did in brain-mail 1.3.0 (»with opening window false«).
func TestEveryAppleScriptCompiles(t *testing.T) {
	if _, err := exec.LookPath("osacompile"); err != nil {
		t.Skip("osacompile fehlt")
	}
	scripts := map[string]string{
		"asCompose": asCompose, "asSearch": asSearch, "asMessage": asMessage,
		"asAttachment": asAttachment, "asFolders": asFolders, "asCheck": asCheck, "asFolder": asFolder,
	}
	dir := t.TempDir()
	for name, text := range scripts {
		src := filepath.Join(dir, name+".applescript")
		if err := os.WriteFile(src, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("osacompile", "-o", filepath.Join(dir, name+".scpt"), src).CombinedOutput(); err != nil {
			t.Errorf("%s kompiliert nicht: %v\n%s", name, err, out)
		}
	}
}
