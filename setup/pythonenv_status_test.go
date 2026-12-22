package main

import (
	"io"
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

// brain-setup waits until the plugin's setup is through; it does not wait where the plugin is not
// configured, and a failed setup is an error.
func TestWaitPythonEnv(t *testing.T) {
	var out strings.Builder
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir(), out: &out, log: io.Discard, now: time.Now}
	saved, savedPoll := pythonWait, pythonWaitPoll
	pythonWait, pythonWaitPoll = 2*time.Second, 10*time.Millisecond
	defer func() { pythonWait, pythonWaitPoll = saved, savedPoll }()
	dir := e.pythonEnvDir()
	os.MkdirAll(dir, 0o755)
	status := filepath.Join(dir, "status.json")
	plugin := []string{"/x/.brain-setup/plugins/opencode4brain-0.36.23"}

	os.WriteFile(status, []byte(`{"state":"installing","step":"Bibliotheken werden geholt","started":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o644)
	if err := e.waitPythonEnv([]string{"/x/plugins/opencode-wiki-2.0.16"}); err != nil {
		t.Error("waited without the plugin:", err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		venv := filepath.Join(dir, "venv", "bin", "python")
		if runtime.GOOS == "windows" {
			venv = filepath.Join(dir, "venv", "Scripts", "python.exe")
		}
		os.MkdirAll(filepath.Dir(venv), 0o755)
		os.WriteFile(venv, nil, 0o755)
		os.WriteFile(status, []byte(`{"state":"ready"}`), 0o644)
	}()
	if err := e.waitPythonEnv(plugin); err != nil || !strings.Contains(out.String(), "Bibliotheken werden geholt") || !strings.Contains(out.String(), "bereit") {
		t.Errorf("err %v, said:\n%s", err, out.String())
	}
	os.WriteFile(status, []byte(`{"state":"failed","error":"HTTP 403"}`), 0o644)
	if err := e.waitPythonEnv(plugin); err == nil || !strings.Contains(err.Error(), "403") {
		t.Error("failed setup:", err)
	}
	os.WriteFile(status, []byte(`{"state":"installing","step":"Python wird entpackt","started":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o644)
	if err := e.waitPythonEnv(plugin); err == nil || !strings.Contains(err.Error(), "nicht fertig") {
		t.Error("no end:", err)
	}
}
