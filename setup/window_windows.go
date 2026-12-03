//go:build windows

package main

import (
	"os"
	"path/filepath"

	webview2 "github.com/jchv/go-webview2"
)

const trayUsesTemplate = false

var procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")

// allowForeground lets the window's process come to the front when the icon asks it to.
func allowForeground() { procAllowSetForegroundWindow.Call(uintptr(0xFFFFFFFF)) } // ASFW_ANY

func runWindow(e *env, url string) int {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(e.base, "webview"),
		// IconId: the app icon in the program's resources (winres.go, group icon 1); without it the
		// title bar shows the Windows default.
		WindowOptions: webview2.WindowOptions{Title: "Brain-Agent", Width: 1060, Height: 800, Center: true, IconId: 1},
	})
	if w == nil {
		// Without the WebView2 runtime the page opens in the browser.
		e.openURL(url)
		return exitOK
	}
	defer w.Destroy()
	w.SetSize(760, 560, webview2.HintMin)
	w.Bind("brainFocus", func() {
		w.Dispatch(func() { focusWindow(uintptr(w.Window())) })
	})
	// brainChoose("folder"|"file") → the chosen path, "" when cancelled (choose_windows.go).
	w.Bind("brainChoose", func(kind string) (string, error) {
		return chooseInWindow(uintptr(w.Window()), kind == "folder")
	})
	w.Navigate(url)
	w.Run()
	_ = os.Getpid
	return exitOK
}
