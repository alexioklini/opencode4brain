package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachmentsGoIntoTheChatFolder(t *testing.T) {
	dir := t.TempDir()
	xlsx := base64.StdEncoding.EncodeToString([]byte("PK-tabelle"))
	body, _ := json.Marshal(map[string]any{"text": "Werte die Tabelle aus", "files": []any{
		map[string]any{"name": "Kunden.xlsx", "uri": "data:application/vnd.openxmlformats-officedocument.spreadsheetml.sheet;base64," + xlsx},
		map[string]any{"name": "../../geheim/notiz.txt", "uri": "data:text/plain,hallo%20welt"},
		map[string]any{"name": "schon.pdf", "uri": "file:///tmp/schon.pdf"},
	}})
	_ = os.MkdirAll(filepath.Join(dir, anhangDir), 0o755)
	_ = os.WriteFile(filepath.Join(dir, anhangDir, "Kunden.xlsx"), []byte("alt"), 0o644)
	out, ok := withAttachments(body, func() string { return dir })
	if !ok {
		t.Fatal("not rewritten")
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	text := got["text"].(string)
	second := filepath.Join(dir, anhangDir, "Kunden (2).xlsx")
	if b, _ := os.ReadFile(second); string(b) != "PK-tabelle" {
		t.Fatalf("xlsx: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, anhangDir, "Kunden.xlsx")); string(b) != "alt" {
		t.Fatal("an earlier attachment was overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, anhangDir, "notiz.txt")); string(b) != "hallo welt" {
		t.Fatalf("txt (only its own name, no folder): %q", b)
	}
	if !strings.HasPrefix(text, "Werte die Tabelle aus\n\n<brain-anhaenge>") || !strings.Contains(text, filepath.ToSlash(second)) || !strings.HasSuffix(text, "</brain-anhaenge>") {
		t.Fatalf("text %q", text)
	}
	if len(got["files"].([]any)) != 3 {
		t.Fatal("the attachments themselves stay in the message")
	}
}

func TestNoAttachmentsNoChange(t *testing.T) {
	body := []byte(`{"text":"hallo"}`)
	if _, ok := withAttachments(body, func() string { t.Fatal("no folder needed"); return "" }); ok {
		t.Fatal("rewritten without attachments")
	}
	with := []byte(`{"text":"x","files":[{"name":"a.txt","uri":"data:text/plain,a"}]}`)
	if _, ok := withAttachments(with, func() string { return "" }); ok {
		t.Fatal("rewritten without a folder")
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{"": "Anhang", "..": "Anhang", ".env": "env", `C:\x\Bericht.docx`: "Bericht.docx", "a:b?.txt": "a_b_.txt"} {
		if got := safeName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
