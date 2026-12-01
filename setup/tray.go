//go:build darwin || windows

package main

import (
	"time"

	"fyne.io/systray"
)

func setTrayIcon(state string) {
	if state == "" {
		state = "busy"
	}
	if trayUsesTemplate {
		if state == "ok" || state == "busy" {
			systray.SetTemplateIcon(trayTemplatePNG(state), trayColorPNG(state))
		} else {
			systray.SetIcon(trayColorPNG(state))
		}
		return
	}
	systray.SetIcon(trayICO(state))
}

func runTray(e *env, srv *appServer, keeper *windowKeeper, showAtStart bool) {
	systray.Run(func() {
		setTrayIcon("busy")
		systray.SetTooltip("opencode – Zustand wird ermittelt")
		head := systray.AddMenuItem("Zustand wird ermittelt …", "")
		head.Disable()
		versions := systray.AddMenuItem("", "")
		versions.Disable()
		versions.Hide()
		cost := systray.AddMenuItem("", "")
		cost.Disable()
		cost.Hide()
		systray.AddSeparator()
		desktop := systray.AddMenuItem("opencode Desktop öffnen", "Desktop-App öffnen oder nach vorne holen")
		terminal := systray.AddMenuItem("opencode im Terminal öffnen", "opencode in einem neuen Terminalfenster")
		systray.AddSeparator()
		window := systray.AddMenuItem("Status und Wartung …", "Zustand, Kosten, Prüfen, Aktualisieren, Beheben")
		check := systray.AddMenuItem("Jetzt prüfen", "Zustand neu ermitteln")
		systray.AddSeparator()
		quit := systray.AddMenuItem("Beenden", "Symbol beenden")
		systray.SetOnTapped(keeper.show) // Windows: a click on the icon opens the window

		srv.onStatus = func(s *deviceStatus) {
			setTrayIcon(s.Overall)
			if s.Overall == "busy" {
				head.SetTitle("… Vorgang läuft")
				return
			}
			h, v, c := statusLines(s)
			head.SetTitle(h)
			systray.SetTooltip("opencode – " + strings_trim(h))
			if v != "" {
				versions.SetTitle(v)
				versions.Show()
			}
			if c != "" {
				cost.SetTitle(c)
				cost.Show()
			} else {
				cost.Hide()
			}
		}
		srv.onQuit = systray.Quit

		go func() {
			s := srv.refresh()
			if showAtStart || (s != nil && s.Overall == "setup") {
				keeper.show()
			}
			// The state is looked at again every half hour, and whenever the update service
			// reports something (watchAgent); the icon itself changes nothing.
			for range time.Tick(30 * time.Minute) {
				srv.refresh()
			}
		}()
		go func() {
			for {
				select {
				case <-desktop.ClickedCh:
					go e.openDesktop()
				case <-terminal.ClickedCh:
					go e.openTerminal()
				case <-window.ClickedCh:
					keeper.show()
				case <-check.ClickedCh:
					e.triggerAgent()
					go srv.refresh()
				case <-quit.ClickedCh:
					systray.Quit()
				}
			}
		}()
	}, func() {})
}

func strings_trim(s string) string {
	for _, prefix := range []string{"✓ ", "↓ ", "⚠ ", "… "} {
		if len(s) > len(prefix) && s[:len(prefix)] == prefix {
			return s[len(prefix):]
		}
	}
	return s
}
