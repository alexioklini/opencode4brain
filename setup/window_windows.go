//go:build windows

package main

import (
	"os"
	"path/filepath"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

const trayUsesTemplate = false

var (
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procSystemParametersInfo     = user32.NewProc("SystemParametersInfoW")
)

// screenWorkArea: the free part of the screen (without the taskbar).
func screenWorkArea() (int, int) {
	var r struct{ Left, Top, Right, Bottom int32 }
	const spiGetWorkArea = 0x0030
	if ok, _, _ := procSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ok == 0 {
		return 0, 0
	}
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}

// allowForeground lets the window's process come to the front when the icon asks it to.
func allowForeground() { procAllowSetForegroundWindow.Call(uintptr(0xFFFFFFFF)) } // ASFW_ANY

func runWindow(e *env, url string) int {
	width, height := windowSize(screenWorkArea())
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(e.base, "webview"),
		// IconId: the app icon in the program's resources (winres.go, group icon 1); without it the
		// title bar shows the Windows default.
		WindowOptions: webview2.WindowOptions{Title: "Brain-Agent", Width: uint(width), Height: uint(height), Center: true, IconId: 1},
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
	// brainForeground: the page calls it before a request the user started (app.js api), while this
	// window holds the foreground; the Explorer, browser or Outlook the service opens may then come
	// in front of it (place_windows.go startInFront).
	w.Bind("brainForeground", func() { allowForeground() })
	// brainChoose("folder"|"file") → the chosen path, "" when cancelled (choose_windows.go).
	w.Bind("brainChoose", func(kind string) (string, error) {
		return chooseInWindow(uintptr(w.Window()), kind == "folder")
	})
	w.Navigate(url)
	w.Run()
	_ = os.Getpid
	return exitOK
}
