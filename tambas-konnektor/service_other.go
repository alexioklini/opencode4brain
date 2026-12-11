//go:build !windows

package main

import (
	"errors"
	"path/filepath"
)

func runAsService() bool { return false }

func defaultConfigPath() string { p, _ := filepath.Abs("konnektor.json"); return p }

var errWindowsOnly = errors.New("nur unter Windows (hier: tambas-konnektor run)")

func cmdInstall([]string) error { return errWindowsOnly }
func cmdUninstall() error       { return errWindowsOnly }
func cmdControl(string) error   { return errWindowsOnly }
