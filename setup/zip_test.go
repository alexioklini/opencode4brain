package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func writeZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, body := range entries {
		e, _ := w.Create(name)
		e.Write([]byte(body))
	}
	w.Close()
	f.Close()
}

// The Windows files come zipped (firewalls refuse .exe downloads).
func TestProgramsAndInstallerFromZip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "brain-setup-cli-0.3.1-windows-x64.zip")
	writeZip(t, archive, map[string]string{"brain-setup.exe": "MZ cli", "LIESMICH.txt": "x"})
	if data, err := programFrom(archive, "brain-setup.exe"); err != nil || string(data) != "MZ cli" {
		t.Fatalf("got %q, %v", data, err)
	}
	if _, err := programFrom(archive, "brain-setup-app.exe"); err == nil {
		t.Fatal("a missing entry must be an error")
	}
	plain := filepath.Join(dir, "brain-setup-0.3.1-darwin-arm64")
	os.WriteFile(plain, []byte("macho"), 0o755)
	if data, err := programFrom(plain, "brain-setup"); err != nil || string(data) != "macho" {
		t.Fatalf("plain file: %q, %v", data, err)
	}
	installer := filepath.Join(dir, "opencode-2.4.3-desktop-win-x64.zip")
	writeZip(t, installer, map[string]string{"opencode-desktop-win-x64.exe": "MZ setup"})
	got, err := unzipInstaller(installer, t.TempDir())
	if data, _ := os.ReadFile(got); err != nil || string(data) != "MZ setup" {
		t.Fatalf("installer: %q, %v", data, err)
	}
	e := &env{goos: "windows", goarch: "amd64"}
	if e.programKey() != "windows-x64-cli" {
		t.Fatal(e.programKey())
	}
}
