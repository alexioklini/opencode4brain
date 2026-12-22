package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPythonEnvState(t *testing.T) {
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	dir := e.pythonEnvDir()
	write := func(text string) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "status.json"), []byte(text), 0o644)
	}
	if p := e.pythonEnvState(false, true, now); p != nil {
		t.Error("without opencode", p)
	}
	if p := e.pythonEnvState(true, false, now); p != nil {
		t.Error("opencode not running, nothing set up yet", p)
	}
	if p := e.pythonEnvState(true, true, now); p == nil || p.State != "missing" || p.problem() == "" {
		t.Error("never begun", p)
	}
	write(`{"state":"installing","step":"Bibliotheken","started":"2026-12-22T14:50:00Z"}`)
	if p := e.pythonEnvState(true, true, now); p.State != "installing" || p.problem() != "" {
		t.Error("installing", p)
	}
	write(`{"state":"installing","step":"Bibliotheken","started":"2026-12-22T13:00:00Z"}`)
	if p := e.pythonEnvState(true, true, now); p.State != "failed" || !strings.Contains(p.problem(), "Bibliotheken") {
		t.Error("stuck", p)
	}
	write(`{"state":"failed","error":"HTTP 403"}`)
	if p := e.pythonEnvState(true, true, now); p.State != "failed" || !strings.Contains(p.problem(), "403") {
		t.Error("failed", p)
	}
	write(`{"state":"ready"}`)
	venv := filepath.Join(dir, "venv", "bin", "python")
	if runtime.GOOS == "windows" {
		venv = filepath.Join(dir, "venv", "Scripts", "python.exe")
	}
	os.MkdirAll(filepath.Dir(venv), 0o755)
	os.WriteFile(venv, nil, 0o755)
	if p := e.pythonEnvState(true, true, now); p.State != "ready" || p.problem() != "" {
		t.Error("ready", p)
	}
}
