//go:build darwin || windows

package main

import (
	"strings"
	"sync"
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
		handleReopen(keeper.show)
		setTrayIcon("busy")
		systray.SetTooltip("Brain-Agent – Zustand wird ermittelt")
		head := systray.AddMenuItem("Zustand wird ermittelt …", "")
		head.Disable()
		cost := systray.AddMenuItem("", "")
		cost.Disable()
		cost.Hide()
		systray.AddSeparator()
		terminal := systray.AddMenuItem("Terminal Agent öffnen", "Brain-Agent in einem neuen Terminalfenster")
		restart := systray.AddMenuItem("Brain Agent neu starten", "Startet Brain-Agent neu, zum Beispiel nach einem neuen Konnektor")
		systray.AddSeparator()
		// Checking, updating and fixing are in the window's admin tab, behind the key.
		window := systray.AddMenuItem("Fenster öffnen …", "Start, Einstellungen und Kosten, Admin-Bereich")
		systray.AddSeparator()
		quit := systray.AddMenuItem("Beenden", "Symbol beenden")
		systray.SetOnTapped(keeper.show) // Windows: a click on the icon opens the window
		// Evaluations that reported something (»Nur melden, wenn«, board_fetch.go): a line in the
		// menu and, while all else is well, the icon's badge – until they are opened.
		reported := systray.AddMenuItem("", "")
		reported.Hide()
		var overallMu sync.Mutex
		overall := "busy"
		showReports := func() {
			names := e.boardReports()
			overallMu.Lock()
			state := overall
			overallMu.Unlock()
			if len(names) == 0 {
				reported.Hide()
				if state == "ok" {
					setTrayIcon("ok")
				}
				return
			}
			reported.SetTitle(truncate("Gemeldet: "+strings.Join(names, ", "), 60))
			reported.Show()
			if state == "ok" {
				setTrayIcon("report")
			}
		}

		srv.onStatus = func(s *deviceStatus) {
			setTrayIcon(s.Overall)
			overallMu.Lock()
			overall = s.Overall
			overallMu.Unlock()
			go showReports()
			if s.Overall == "busy" {
				head.SetTitle("… Vorgang läuft")
				return
			}
			h, c := statusLines(s)
			head.SetTitle(h)
			systray.SetTooltip("Brain-Agent – " + strings_trim(h))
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
			for range time.Tick(30 * time.Second) {
				showReports()
			}
		}()
		go func() {
			for {
				select {
				case <-reported.ClickedCh:
					keeper.show()
				case <-terminal.ClickedCh:
					go e.openTerminal("")
				case <-restart.ClickedCh:
					// the window asks first (a running chat would stop); once more when it just opened
					keeper.show()
					go func() {
						srv.broadcast(event{"restart-ask", nil})
						time.Sleep(2 * time.Second)
						srv.broadcast(event{"restart-ask", nil})
					}()
				case <-window.ClickedCh:
					keeper.show()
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
