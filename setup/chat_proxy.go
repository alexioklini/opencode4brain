package main

// The chat on the right side of the window is opencode's own web interface of the background
// service, shown in a frame. It comes through this proxy on 127.0.0.1 (a port of its own: the
// interface needs the root of its origin):
//
//   - the proxy signs the requests in with the service's password; the page never sees it;
//   - only the app's window gets in: /__brain/enter takes the token of the app's page and sets
//     a cookie, every other request needs it; requests for another host name are refused
//     (no DNS rebinding);
//   - every page gets embed.css and embed.js: they hide opencode's tab bar, so that only the
//     session is left, and let the app's list open a session without loading the page anew;
//   - /__brain/board, board.js and board.css let embed.js draw a view in place of its block
//     (board_inline.go, way A);
//   - no key of the language models reaches the page: JSON answers and events are filtered
//     (chat_filter.go).

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const chatCookie = "brain_chat"

type chatProxy struct {
	a      *appServer
	port   int
	secret string
}

func newChatProxy(a *appServer) (*chatProxy, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &chatProxy{a: a, port: listener.Addr().(*net.TCPAddr).Port, secret: hex.EncodeToString(raw)}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	return p, nil
}

func (p *chatProxy) host() string   { return "127.0.0.1:" + strconv.Itoa(p.port) }
func (p *chatProxy) origin() string { return "http://" + p.host() }

// fontPath: a font of the themes below ui/fonts/ – a folder and a file, nothing else.
var fontPath = regexp.MustCompile(`^[a-z0-9-]+/[A-Za-z0-9._-]+\.(woff2|ttf)$`)

// serverKey: how opencode's interface names its server in addresses (/server/<key>/session/…).
func (p *chatProxy) serverKey() string {
	return base64.RawURLEncoding.EncodeToString([]byte(p.origin()))
}

func (p *chatProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != p.host() {
		http.Error(w, "unbekannt", 403)
		return
	}
	switch r.URL.Path {
	case "/__brain/enter":
		p.enter(w, r)
		return
	case "/__brain/embed.js", "/__brain/embed.css":
		p.embedFile(w, r)
		return
	case "/__brain/scheme.js":
		p.schemeFile(w)
		return
	}
	if c, err := r.Cookie(chatCookie); err != nil || c.Value != p.secret {
		p.page(w, 403, "Bitte den Chat aus dem Brain-Agent-Fenster öffnen.")
		return
	}
	// the themes' fonts (ui/fonts/<family>/<file>, fonts.css)
	if rest, ok := strings.CutPrefix(r.URL.Path, "/__brain/fonts/"); ok {
		if !fontPath.MatchString(rest) {
			http.Error(w, "unbekannt", 404)
			return
		}
		p.chatAsset(w, r)
		return
	}
	// the files a chat made, shown below its answer (chat_vorschau.go)
	if p.previewRoute(w, r, r.URL) {
		return
	}
	switch r.URL.Path {
	case "/__brain/board":
		// a view in place of its block (board_inline.go, way A)
		p.inlineBoard(w, r)
		return
	case "/__brain/chat":
		// the app's own chat view (chat_frontend.go)
		p.chatPage(w, r)
		return
	case "/__brain/chatview.js", "/__brain/chatview.css", "/__brain/chatmd.js", "/__brain/chatgroups.js", "/__brain/vorschau.js", "/__brain/hello.js", "/__brain/hello.css", "/__brain/themes.css", "/__brain/fonts.css":
		p.chatAsset(w, r)
		return
	case "/__brain/board.js", "/__brain/board.css":
		// the renderer of the plugin opencode-ansichten, as /board/ for the window (app_board.go)
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/board/" + strings.TrimPrefix(r.URL.Path, "/__brain/")
		p.a.boardFile(w, r2)
		return
	}
	// attachments into the chat's folder, so the model can work on them there (chat_anhaenge.go)
	p.keepAttachments(r)
	service, err := p.a.base.opencodeService()
	if err != nil {
		p.page(w, 502, err.Error())
		return
	}
	target, _ := url.Parse(service.URL)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Referer")
			// The page can be rewritten and the keys filtered only when it comes uncompressed; on
			// 127.0.0.1 that costs nothing. Said outright: without the header Go's transport asks for
			// gzip itself, and opencode 2.6.4 compresses /api/event when asked.
			pr.Out.Header.Set("Accept-Encoding", "identity")
			if pr.Out.Header.Get("Origin") != "" {
				pr.Out.Header.Set("Origin", service.URL)
			}
			pr.Out.SetBasicAuth("opencode", service.Password)
		},
		ModifyResponse: p.inject,
		FlushInterval:  -1, // events and answers stream through at once
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			forgetService(service)
			p.page(w, 502, "Der Brain-Agent-Dienst antwortet nicht – er wird neu gestartet. Bitte gleich noch einmal versuchen.")
		},
	}
	proxy.ServeHTTP(w, r)
}

// enter: the frame's first address; with the app's token it gets the cookie and goes on.
func (p *chatProxy) enter(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("t") != p.a.token {
		p.page(w, 403, "Bitte den Chat aus dem Brain-Agent-Fenster öffnen.")
		return
	}
	to := r.URL.Query().Get("to")
	// no other address, no page of the proxy itself – but the app's own chat view
	// (Beta 191 sent it to opencode's start page: the new view never came, win-test)
	ownView := to == "/__brain/chat" || strings.HasPrefix(to, "/__brain/chat?")
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || (strings.HasPrefix(to, "/__brain") && !ownView) || strings.ContainsAny(to, "\\\r\n") {
		to = "/"
	}
	http.SetCookie(w, &http.Cookie{Name: chatCookie, Value: p.secret, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusFound)
}

func (p *chatProxy) embedFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/__brain/")
	data, err := uiFiles.ReadFile("ui/" + name)
	if err != nil {
		http.Error(w, "unbekannt", 404)
		return
	}
	if strings.HasSuffix(name, ".js") {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		data = bytes.ReplaceAll(data, []byte("{{PARENT}}"), []byte(fmt.Sprintf("http://127.0.0.1:%d", p.a.port)))
		if bytes.Contains(data, []byte("{{MODEL_ORDER}}")) {
			order, _ := json.Marshal(modelOrder(p.a.base.configFile()))
			if string(order) == "null" {
				order = []byte("[]")
			}
			data = bytes.ReplaceAll(data, []byte("{{MODEL_ORDER}}"), order)
		}
	} else {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

// schemeFile: opencode's light or dark look as chosen in the app, set before opencode's own
// first script reads it (that is why it comes first in the page's head).
func (p *chatProxy) schemeFile(w http.ResponseWriter) {
	scheme := p.a.base.loadSettings().theme()
	if scheme == "auto" {
		scheme = "system"
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, "try{localStorage.setItem(\"opencode-color-scheme\",%q)}catch(e){}\n", scheme)
	// opencode's own words in German (»Beliebige Frage stellen, / für Befehle …« instead of »Ask anything, / for commands …«,
	// »Agenten auswählen«): since 2.5 its interface takes the language stored under this key, else the
	// browser's – in the window that is the system's, often English (beta 94, win-test). Set before
	// opencode's scripts read it (packages/app/src/runtime/i18n/language.tsx, readStoredLocale).
	fmt.Fprint(w, "try{localStorage.setItem(\"opencode.global.dat:language\",JSON.stringify({locale:\"de\"}));document.cookie=\"oc_locale=de; Path=/; Max-Age=31536000; SameSite=Lax\"}catch(e){}\n")
	// The model's thinking open or closed, as chosen under »Einstellungen → Darstellung«. opencode
	// keeps it in its settings (localStorage »settings.v3«, general.timelineDetail.thinking); the
	// frame's address changes with each start (a new port), so it is written each time, before
	// opencode reads it. embed.js changes it while the chat is open (brainThinking).
	fmt.Fprint(w, thinkingScript)
	set := p.a.base.loadSettings()
	fmt.Fprintf(w, "brainThinking(%t);window.brainThinkingCurrent=%t;\n", set.showThinking(), set.thinkingMode() == "current")
}

// thinkingScript: brainThinking(show) sets the thinking of opencode's timeline (2.5.1) to open
// (»separate«, »expanded«) or back to its default (»grouped«, »collapsed«), keeps every other part
// of its settings, and returns the new text, or "" when nothing changed. The other kinds of
// activity start from opencode's default »compact« when it has no timeline settings yet.
const thinkingScript = `function brainThinking(show){try{var K="settings.v3",s=JSON.parse(localStorage.getItem(K)||"{}")||{};` +
	`var g=s.general=s.general||{},t=g.timelineDetail;` +
	`if(!t){if(!show)return"";t=g.timelineDetail={shell:{placement:"grouped",details:"collapsed"},edit:{placement:"grouped",details:"collapsed"},` +
	`thinking:{placement:"grouped",details:"collapsed"},subagents:{placement:"separate"},notices:{placement:"grouped"},tools:{placement:"grouped"},commentary:{placement:"separate"}}}` +
	`var want=show?{placement:"separate",details:"expanded"}:{placement:"grouped",details:"collapsed"},have=t.thinking||{};` +
	`if(have.placement===want.placement&&have.details===want.details)return"";` +
	`if(!show&&have.placement==="hidden")return"";` +
	`t.thinking=want;var v=JSON.stringify(s);localStorage.setItem(K,v);return v}catch(e){return""}}
`

// inject adds the app's stylesheet and script to every page of the interface.
func (p *chatProxy) inject(res *http.Response) error {
	res.Header.Del("X-Frame-Options")
	// no key of the language models reaches the page (chat_filter.go)
	if err := filterSecrets(res); err != nil {
		return err
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	tags := []byte(`<link rel="stylesheet" href="/__brain/embed.css"><script src="/__brain/embed.js"></script>`)
	if i := bytes.Index(body, []byte("</head>")); i >= 0 {
		body = append(body[:i], append(tags, body[i:]...)...)
	}
	// The look first of all, before opencode's own scripts in the head.
	if i := bytes.Index(body, []byte("<head")); i >= 0 {
		if j := bytes.IndexByte(body[i:], '>'); j >= 0 {
			at := i + j + 1
			scheme := []byte(`<script src="/__brain/scheme.js"></script>`)
			body = append(body[:at], append(scheme, body[at:]...)...)
		}
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	res.ContentLength = int64(len(body))
	res.Header.Set("Content-Length", strconv.Itoa(len(body)))
	res.Header.Set("Cache-Control", "no-store")
	res.Header.Del("ETag")
	return nil
}

// page: a short message in the frame, in the app's look.
func (p *chatProxy) page(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><html lang="de"><meta charset="utf-8"><style>
body{margin:0;height:100vh;display:grid;place-items:center;font:14px -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;color:#75736c;background:#faf9f5}
@media(prefers-color-scheme:dark){body{background:#1f1e1d;color:#9d9b93}}
div{max-width:420px;text-align:center;padding:24px}</style><div>%s</div></html>`, htmlEscape(message))
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
