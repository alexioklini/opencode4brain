//go:build darwin

package main

func (e *env) desktopRemovalFor() *desktopRemoval { return e.darwinDesktopRemoval() }

// shortcutsFor: macOS has the app in ~/Applications (Launchpad, Spotlight) and needs no shortcuts.
func (e *env) shortcutsFor() *shortcutOps { return nil }
