package main

// The app's own chat view (ui/chatview.html, chatview.js, chatview.css, chatmd.js, chatgroups.js): in place of
// opencode's web interface, the frame shows a page of the app that talks to the opencode service
// over its API (/api/…, events from /api/event) through the same proxy – the password stays in
// the proxy, the keys are filtered (chat_filter.go). It works the same with opencode 2.5.1 and
// 2.6.x (whose own web interface needs WebAssembly JSPI, which the window does not have).
//
// Which one the window shows: with opencode 2.6 and later always the own one (opencode's web
// interface there is Rune, which the window cannot run; 0.36.0 ships 2.6.4). Before, while a
// device still has 2.5.x: the device's choice (settings.json chatFrontend), else the manifest's
// (chatFrontend), else opencode's. An unknown version counts as 2.6 – the own view runs on both.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	frontendOwn      = "eigen"
	frontendOpencode = "opencode"
)

// opencodeWebUntil: from this version on opencode's own web interface cannot be shown in the window.
const opencodeWebUntil = "2.6.0"

// opencodeWeb: opencode's own web interface can be shown – an installed opencode before 2.6.
func (a *appServer) opencodeWeb() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status != nil && a.status.CLI.Installed != "" && compareVersions(a.status.CLI.Installed, opencodeWebUntil) < 0
}

// chatFrontend: "eigen" or "opencode".
func (a *appServer) chatFrontend() string {
	if !a.opencodeWeb() {
		return frontendOwn
	}
	if f := a.base.loadSettings().ChatFrontend; f == frontendOwn || f == frontendOpencode {
		return f
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status != nil && a.status.manifest != nil && a.status.manifest.ChatFrontend == frontendOwn {
		return frontendOwn
	}
	return frontendOpencode
}

// chatPage: /__brain/chat – the page of the chat view, with what it needs to know written in.
func (p *chatProxy) chatPage(w http.ResponseWriter, r *http.Request) {
	data, err := uiFiles.ReadFile("ui/chatview.html")
	if err != nil {
		http.Error(w, "unbekannt", 404)
		return
	}
	set := p.a.base.loadSettings()
	scheme := set.theme()
	order, _ := json.Marshal(modelOrder(p.a.base.configFile()))
	if string(order) == "null" {
		order = []byte("[]")
	}
	conf, _ := json.Marshal(map[string]any{
		"parent":   fmt.Sprintf("http://127.0.0.1:%d", p.a.port),
		"order":    json.RawMessage(order),
		"thinking": set.thinkingMode(),
		"scheme":   scheme,
		"look":     p.a.look(),
		// the first name the empty chat greets with (hello.go); "" = without
		"name": p.a.helloName(),
	})
	// </script> cannot occur in JSON from json.Marshal (it writes < as <)
	data = bytes.ReplaceAll(data, []byte("{{CONFIG}}"), conf)
	data = bytes.ReplaceAll(data, []byte("{{SCHEME}}"), []byte(htmlEscape(scheme)))
	data = bytes.ReplaceAll(data, []byte("{{LOOK}}"), []byte(htmlEscape(p.a.look())))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; frame-ancestors http://127.0.0.1:*")
	w.Write(data)
}

// chatAsset: the chat view's own files (behind the cookie, like the page).
func (p *chatProxy) chatAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/__brain/")
	data, err := uiFiles.ReadFile("ui/" + name)
	if err != nil {
		http.Error(w, "unbekannt", 404)
		return
	}
	switch {
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(name, ".woff2"):
		// the themes' fonts (ui/fonts.css): they do not change within a version
		w.Header().Set("Content-Type", "font/woff2")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(data)
		return
	case strings.HasSuffix(name, ".ttf"):
		w.Header().Set("Content-Type", "font/ttf")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(data)
		return
	default:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
