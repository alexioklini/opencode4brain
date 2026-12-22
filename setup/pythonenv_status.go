package main

// The shared Python environment (python-env) the opencode4brain plugin sets up in the background at
// opencode's start: Office, PDF, TAMBAS, views, knowledge and translations run on it. When that setup
// fails nobody saw it – only the model, which then searched the disk for another Python (Bank
// WPBNB229, 22.12.2026). Its state goes into the status: the window shows it, the router gets it with
// the problems of the device.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// pythonWait: how long brain-setup waits for the environment after opencode's start, and how often
// it looks.
var pythonWait, pythonWaitPoll = 20 * time.Minute, time.Second

// usesPythonEnv: the configuration names the plugin that sets the environment up.
func usesPythonEnv(targets []string) bool {
	for _, t := range targets {
		if name := piiPackageName(t); name == "opencode4brain" || strings.HasPrefix(name, "opencode4brain-") {
			return true
		}
	}
	return false
}

// waitPythonEnv: after opencode's start, until the environment the plugin sets up is ready – a setup
// or an update is done only then (Bank, 22.12.2026: »alles in Ordnung«, and a PDF a minute later
// still found Python not ready). Nothing to wait for where the plugin sets nothing up.
func (e *env) waitPythonEnv(targets []string) error {
	if !usesPythonEnv(targets) {
		return nil
	}
	deadline := time.Now().Add(pythonWait)
	said := ""
	for {
		p := e.pythonEnvState(true, true, e.now())
		switch {
		case p == nil || p.State == "ready":
			if said != "" {
				e.say("✓ Python-Umgebung bereit")
			}
			return nil
		case p.State == "failed":
			return errors.New(p.problem())
		case p.State == "missing":
			return nil // switched off or not for this computer: the overview says so
		}
		step := p.Step
		if step == "" {
			step = "läuft"
		}
		if step != said {
			e.say("Python-Umgebung wird eingerichtet: %s …", step)
			said = step
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Python-Umgebung nach %d Minuten nicht fertig (%s)", int(pythonWait.Minutes()), step)
		}
		time.Sleep(pythonWaitPoll)
	}
}

type pythonEnvStatus struct {
	State string `json:"state"` // ready, installing, failed, missing
	Step  string `json:"step,omitempty"`
	Error string `json:"error,omitempty"`
}

// pythonEnvDir: as the plugin (office.js) and wikiPython place it.
func (e *env) pythonEnvDir() string {
	if v := os.Getenv("OPENCODE_PYTHON_ENV"); v != "" && e.configDirOverride == "" {
		return v
	}
	if runtime.GOOS == "windows" && os.Getenv("APPDATA") != "" && e.configDirOverride == "" && os.Getenv("XDG_CONFIG_HOME") == "" {
		return filepath.Join(os.Getenv("APPDATA"), "opencode", "python-env")
	}
	return filepath.Join(e.configDir(), "python-env")
}

// pythonEnvState: nil while there is nothing to say yet (no opencode, or opencode not running and
// nothing set up: the plugin starts the setup with opencode).
func (e *env) pythonEnvState(cliInstalled, serviceRunning bool, now time.Time) *pythonEnvStatus {
	if !cliInstalled {
		return nil
	}
	dir := e.pythonEnvDir()
	venv := filepath.Join(dir, "venv", "bin", "python")
	if runtime.GOOS == "windows" {
		venv = filepath.Join(dir, "venv", "Scripts", "python.exe")
	}
	var file struct {
		State   string `json:"state"`
		Step    string `json:"step"`
		Error   string `json:"error"`
		Started string `json:"started"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err == nil {
		json.Unmarshal(raw, &file)
	}
	switch file.State {
	case "failed":
		return &pythonEnvStatus{State: "failed", Error: file.Error}
	case "installing":
		// a setup that stopped half-way (opencode ended) leaves »installing« behind
		if at, err := time.Parse(time.RFC3339, file.Started); err == nil && now.Sub(at) > 45*time.Minute {
			return &pythonEnvStatus{State: "failed", Error: "Einrichtung abgebrochen bei: " + file.Step}
		}
		return &pythonEnvStatus{State: "installing", Step: file.Step}
	}
	if exists(venv) {
		return &pythonEnvStatus{State: "ready"}
	}
	if !serviceRunning {
		return nil
	}
	return &pythonEnvStatus{State: "missing"}
}

// problem: the line for the overview and the router; "" when there is none.
func (p *pythonEnvStatus) problem() string {
	if p == nil {
		return ""
	}
	switch p.State {
	case "failed":
		return "Python-Umgebung nicht eingerichtet: " + orDefault(p.Error, "ohne Angabe")
	case "missing":
		return "Python-Umgebung fehlt (Einrichtung nicht begonnen)"
	}
	return ""
}
