package main

// The PII review in the app's own chat (since 0.12.0). The chat on the right (the app's own chat
// view, or opencode's web interface while a device has 2.5) loads no plugin GUIs: without this,
// nobody took a review there and every finding was masked without asking. So the app does what the
// desktop plugin did up to 0.32 (src/gui.js, gone with opencode's desktop app in 0.33.0):
//
//   - it listens to the background service's event stream for the plugin's review event
//     (rpc.opencode4brain.review: {sessionID, reviewID, count}) and passes it to the window;
//   - the window, when it shows that chat, takes the review and shows the dialog
//     (ui/pii.js, with the plugin's own core in ui/pii-core.js);
//   - the calls to the PII service go through the app, which adds the user's key from the
//     plugin's options in opencode.json; the page never sees it. Only the review's own
//     routes pass, and those of /pii (the button beside the chat's folder, since 0.12.0).
//
// Same flow as the terminal: whatever changes in the review has to change in both (src/tui.js,
// here and ui/pii.js).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const piiReviewEvent = "rpc.opencode4brain.review"
const piiMaskedEvent = "rpc.opencode4brain.masked"

// piiRoutes: what the window may ask of the PII service – take a review and decide it; for
// /pii the values of a chat, the user's remembered decisions and column rules. The service
// itself decides with the user's key what of it is theirs.
var piiRoutes = []struct {
	method string
	path   *regexp.Regexp
}{
	{"POST", regexp.MustCompile(`^/v1/review/[A-Za-z0-9_-]{1,80}/(attend|resolve)$`)},
	// whether the review is still waiting: the dialog closes when it was decided elsewhere
	{"POST", regexp.MustCompile(`^/v1/review/[A-Za-z0-9_-]{1,80}/wait\?timeout=\d{1,2}$`)},
	{"GET", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/findings(\?[A-Za-z0-9_=&%.-]{0,200})?$`)},
	{"POST", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/columns$`)},
	// The remembered decisions a page at a time (searched, filtered and sorted by the service), and
	// the column rules with those of teams and for all (?all=1). The search is at most 100
	// characters, up to 9 each when encoded (pii-core.js PII_SEARCH_MAX): the length is checked in
	// piiAllowed (piiMaxPath), a regexp counts to 1000 at most.
	{"GET", regexp.MustCompile(`^/v1/(decisions|column-rules)(\?[A-Za-z0-9_=&%.-]*)?$`)},
	{"POST", regexp.MustCompile(`^/v1/decisions(/reset-matching)?$`)},
	{"DELETE", regexp.MustCompile(`^/v1/column-rules/[A-Za-z0-9_-]{1,80}$`)},
	// »Ich entscheide« or »Automatisch schützen« for one chat (the switch in the chat's bar)
	{"GET", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/mode$`)},
	{"PUT", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/mode$`)},
	{"POST", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/mode/keep$`)},
	// the chat's known values, to send its feedback masked (feedback.js)
	{"GET", regexp.MustCompile(`^/v1/sessions/[A-Za-z0-9_-]{1,80}/tokens$`)},
}

// piiMaxPath: the longest path the window may send (the remembered decisions with the longest search).
const piiMaxPath = 1300

func piiAllowed(method, path string) bool {
	if len(path) > piiMaxPath {
		return false
	}
	for _, r := range piiRoutes {
		if r.method == method && r.path.MatchString(path) {
			return true
		}
	}
	return false
}

type piiOptions struct {
	URL        string
	Key        string
	AutoReview bool
	Off        bool // protect: false – no PII protection at all
	// Local: the plugin's localModels (and the older plainModels), "provider/model" or the model:
	// requests to them are neither checked nor masked, so the switch is greyed out (core.js piiLocalModel).
	Local []string
	// Fixed: the administrator decided for everybody (review: false, autoReview: false or
	// protect: false); the switch »Ich entscheide« / »Automatisch« is not offered (core.js piiModeFixed).
	Fixed bool
	// Router and RouterKey: the plugin's baseURL (without /v1) and apiKey, for /feedback (feedback.go).
	Router    string
	RouterKey string
	UserKey   string
}

// piiOptions reads the plugin's entry in opencode.json, as the plugin does (core.js,
// piiResolveOptions): vaultURL plus userKey, or vaultKey; {file:…} and {env:…} resolved.
func (e *env) piiOptions() piiOptions {
	text, options, dir := e.pluginOptions()
	if options == nil {
		return piiOptions{}
	}
	value := func(name string) string {
		n := options.get(name)
		if n == nil {
			return ""
		}
		var s string
		if json.Unmarshal(nodeJSON(text, n), &s) != nil {
			return ""
		}
		return e.substitute(s, dir)
	}
	o := piiOptions{URL: strings.TrimRight(value("vaultURL"), "/"), Key: value("userKey"), AutoReview: true,
		Router: strings.TrimSuffix(strings.TrimRight(value("baseURL"), "/"), "/v1"), RouterKey: value("apiKey"), UserKey: value("userKey")}
	if o.Key == "" {
		o.Key = value("vaultKey")
	}
	for _, key := range []string{"localModels", "plainModels"} {
		var list []string
		if n := options.get(key); n != nil && json.Unmarshal(nodeJSON(text, n), &list) == nil {
			o.Local = append(o.Local, list...)
		}
	}
	if n := options.get("autoReview"); n != nil && strings.TrimSpace(text[n.start:n.end]) == "false" {
		o.AutoReview, o.Fixed = false, true
	}
	if n := options.get("review"); n != nil && strings.TrimSpace(text[n.start:n.end]) == "false" {
		o.Fixed = true
	}
	if n := options.get("protect"); n != nil && strings.TrimSpace(text[n.start:n.end]) == "false" {
		o.AutoReview, o.Off, o.Fixed = false, true, true
	}
	return o
}

// pluginOptions finds the plugin's entry in opencode.json, as the plugin is found by opencode: the
// file's text, the node of its options (nil without an entry) and the configuration folder. Also
// for the option `folders` (ordner_chat_orte.go).
func (e *env) pluginOptions() (string, *node, string) {
	dir := e.configDir()
	for _, name := range []string{"opencode.json", "opencode.jsonc", "config.json"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		root, err := parseJSONC(string(data))
		if err != nil {
			continue
		}
		text := string(data)
		for _, key := range []string{"plugins", "plugin"} {
			list := root.get(key)
			if list == nil || list.kind != 'a' {
				continue
			}
			for _, entry := range list.elems {
				var spec string
				var options *node
				switch entry.kind {
				case 'a':
					if len(entry.elems) > 0 {
						spec = pluginPackage(nodeJSON(text, entry.elems[0]))
					}
					if len(entry.elems) > 1 {
						options = entry.elems[1]
					}
				case 'o':
					spec, options = pluginPackage(nodeJSON(text, entry)), entry.get("options")
				default:
					spec = pluginPackage(nodeJSON(text, entry))
				}
				// By its name; a plugin in a folder of another name (a local build) by its options.
				if options == nil || (piiPackageName(spec) != "opencode4brain" && options.get("vaultURL") == nil) {
					continue
				}
				return text, options, dir
			}
		}
	}
	return "", nil, dir
}

// piiPackageName: the plugin's name from its package, as core.js piiPackageName.
func piiPackageName(spec string) string {
	if i := strings.Index(spec, "#"); i >= 0 {
		spec = spec[:i]
	}
	spec = strings.TrimRight(spec, `\/`)
	parts := regexp.MustCompile(`[\\/:]`).Split(spec, -1)
	name := strings.TrimSuffix(parts[len(parts)-1], ".git")
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}
	return name
}

var substitution = regexp.MustCompile(`\{(env|file):([^}]+)\}`)

// substitute resolves {env:NAME} and {file:path} (relative to opencode's config folder).
func (e *env) substitute(value, dir string) string {
	return substitution.ReplaceAllStringFunc(value, func(m string) string {
		parts := substitution.FindStringSubmatch(m)
		name := strings.TrimSpace(parts[2])
		if parts[1] == "env" {
			return os.Getenv(name)
		}
		switch {
		case strings.HasPrefix(name, "~/") || strings.HasPrefix(name, `~\`):
			name = filepath.Join(e.home, name[2:])
		case !filepath.IsAbs(name):
			name = filepath.Join(dir, name)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return ""
		}
		return strings.TrimRight(string(data), "\r\n")
	})
}

// piiSettings: what the window needs to know (nothing secret).
func (a *appServer) piiSettings() map[string]bool {
	o := a.base.piiOptions()
	on := o.URL != "" && o.Key != "" && !o.Off
	// mode: the switch per chat is offered; chatAuto: the default for new chats is »Automatisch«.
	return map[string]bool{"review": on && o.AutoReview, "findings": on, "mode": on && !o.Fixed,
		"chatAuto": a.base.loadSettings().PIIChat == "auto"}
}

type piiRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body"`
}

// piiCall passes one call of the review to the PII service and answers {status, body}, the
// shape the plugin's vault client expects (core.js piiCaller).
func (a *appServer) piiCall(w http.ResponseWriter, raw json.RawMessage) {
	var req piiRequest
	if json.Unmarshal(raw, &req) != nil || !piiAllowed(req.Method, req.Path) {
		fail(w, 400, "unbekannt")
		return
	}
	o := a.base.piiOptions()
	if o.URL == "" || o.Key == "" {
		fail(w, 503, "Der PII-Schutz ist auf diesem Gerät nicht eingerichtet.")
		return
	}
	var body io.Reader
	if req.Body != "" {
		body = strings.NewReader(req.Body)
	}
	out, err := http.NewRequest(req.Method, o.URL+req.Path, body)
	if err != nil {
		fail(w, 400, "unbekannt")
		return
	}
	out.Header.Set("Authorization", "Bearer "+o.Key)
	if req.Body != "" {
		out.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(out)
	if err != nil {
		fail(w, 503, "Der PII-Dienst ist gerade nicht erreichbar.")
		return
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if m := piiAttendPath.FindStringSubmatch(req.Path); m != nil && res.StatusCode == 200 {
		a.mu.Lock()
		if a.piiTaken == nil {
			a.piiTaken = map[string]time.Time{}
		}
		for id, at := range a.piiTaken {
			if time.Since(at) > time.Hour {
				delete(a.piiTaken, id)
			}
		}
		a.piiTaken[m[1]] = time.Now()
		a.mu.Unlock()
	}
	answer(w, 200, map[string]any{"status": res.StatusCode, "body": string(data)})
}

var piiAttendPath = regexp.MustCompile(`^/v1/review/([A-Za-z0-9_-]{1,80})/attend$`)

func (a *appServer) piiWasTaken(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.piiTaken[id]
	return ok
}

// runningService: the background service if it runs; never starts it (the chat does that).
func (e *env) runningService() *ocService {
	ocMu.Lock()
	cached := ocCached
	ocMu.Unlock()
	if cached != nil {
		return cached
	}
	if s := readServiceFile(e.serviceFiles()); s != nil && s.alive() {
		return s
	}
	return nil
}

// watchReviews follows the service's event stream for as long as the app runs and passes each
// review to the window. A lost stream is taken up again (after 1 s, up to 15 s while the
// service is away); no polling of the PII service.
func (a *appServer) watchReviews() {
	wait := time.Second
	for {
		if s := a.base.runningService(); s != nil {
			started := time.Now()
			a.followEvents(s)
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
		}
		time.Sleep(wait)
		if wait < 15*time.Second {
			wait *= 2
		}
	}
}

func (a *appServer) followEvents(s *ocService) {
	req, err := http.NewRequest("GET", s.URL+"/api/event", nil)
	if err != nil {
		return
	}
	req.SetBasicAuth("opencode", s.Password)
	req.Header.Set("Accept", "text/event-stream")
	// Plain, as with 2.5: opencode 2.6.4 compresses the stream when asked (Go asks by itself).
	req.Header.Set("Accept-Encoding", "identity")
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return
	}
	// The same stream brings the text of the answers: views in the chat (board_chat.go).
	if a.boardChat != nil {
		a.boardChat.connected()
	}
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	for scan.Scan() {
		line := scan.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		// A connector connected, lost its connection or wants a sign-in (faehigkeiten_chat.go).
		if bytes.Contains(line, []byte(mcpStatusEvent)) && isMcpStatusEvent(bytes.TrimSpace(line[5:])) {
			forgetEvents()
			a.broadcast(event{"faehigkeiten", nil})
			continue
		}
		// A draft of Mail und Kalender waits for the user's approval (mail_ausgang.go).
		if bytes.Contains(line, []byte(mailDraftEvent)) {
			if mail := parseMailEvent(bytes.TrimSpace(line[5:])); mail != nil {
				a.broadcast(event{"mail", mail})
			}
			continue
		}
		// The chat's »Sicherheit«: a new entry, and checks running now (sicherheit.go).
		if bytes.Contains(line, []byte(secSecurityEvent)) {
			if notice := parseSecurityEvent(bytes.TrimSpace(line[5:])); notice != nil {
				a.broadcast(event{"sicherheit", notice})
			}
			continue
		}
		// »Belege« under an answer: a check finished or runs (belege.go).
		if bytes.Contains(line, []byte(belEvent)) {
			if notice := parseBelegeEvent(bytes.TrimSpace(line[5:])); notice != nil {
				a.broadcast(event{"belege", notice})
			}
			continue
		}
		if bytes.Contains(line, []byte(secBusyEvent)) {
			if notice := parseBusyEvent(bytes.TrimSpace(line[5:])); notice != nil {
				a.broadcast(event{"pruefen", notice})
			}
			continue
		}
		// »Automatisch schützen« masked new values: a short notice in the window.
		if bytes.Contains(line, []byte(piiMaskedEvent)) {
			if masked := parseMaskedEvent(bytes.TrimSpace(line[5:])); masked != nil {
				a.broadcast(event{"piimasked", masked})
			}
			continue
		}
		if !bytes.Contains(line, []byte(piiReviewEvent)) {
			if a.boardChat != nil && boardChatWanted(line) {
				a.boardChat.event(bytes.TrimSpace(line[5:]))
			}
			continue
		}
		if review := parseReviewEvent(bytes.TrimSpace(line[5:])); review != nil {
			a.broadcast(event{"pii", review})
		}
	}
}

type reviewNotice struct {
	SessionID string `json:"sessionID"`
	ReviewID  string `json:"reviewID"`
	Count     int    `json:"count"`
}

func parseReviewEvent(data []byte) *reviewNotice {
	var ev struct {
		Type string       `json:"type"`
		Data reviewNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != piiReviewEvent || ev.Data.ReviewID == "" || ev.Data.SessionID == "" {
		return nil
	}
	return &ev.Data
}

type maskedNotice struct {
	SessionID string `json:"sessionID"`
	Count     int    `json:"count"`
}

func parseMaskedEvent(data []byte) *maskedNotice {
	var ev struct {
		Type string       `json:"type"`
		Data maskedNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != piiMaskedEvent || ev.Data.SessionID == "" || ev.Data.Count <= 0 {
		return nil
	}
	return &ev.Data
}

// piiModelName: the model of a chat as "provider/model" (a string, or {providerID, id|modelID}).
func piiModelName(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name
	}
	var m struct {
		ProviderID string `json:"providerID"`
		Provider   string `json:"provider"`
		ID         string `json:"id"`
		ModelID    string `json:"modelID"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	provider, id := m.ProviderID, m.ModelID
	if provider == "" {
		provider = m.Provider
	}
	if id == "" {
		id = m.ID
	}
	if provider != "" && id != "" {
		return provider + "/" + id
	}
	return provider + id
}

// piiLocalModel: as core.js piiLocalModel – the entry itself or "…/entry".
func piiLocalModel(name string, local []string) bool {
	name = strings.ToLower(name)
	if name == "" {
		return false
	}
	for _, entry := range local {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry != "" && (name == entry || strings.HasSuffix(name, "/"+entry)) {
			return true
		}
	}
	return false
}

// piiChatModel: the model the chat's latest message ran on (opencode keeps none on the chat
// itself, beta 84) and whether it is local – the switch in the bar is greyed out then.
func (a *appServer) piiChatModel(id string) map[string]any {
	var list []struct {
		Model      json.RawMessage `json:"model"`
		ProviderID string          `json:"providerID"`
		ModelID    string          `json:"modelID"`
		Info       *struct {
			Model      json.RawMessage `json:"model"`
			ProviderID string          `json:"providerID"`
			ModelID    string          `json:"modelID"`
		} `json:"info"`
	}
	name := ""
	if id != "" && a.base.oc("GET", "/api/session/"+url.PathEscape(id)+"/message?order=desc&limit=10", nil, &list) == nil {
		for _, m := range list {
			model, provider, mid := m.Model, m.ProviderID, m.ModelID
			if m.Info != nil && len(model) == 0 && provider == "" {
				model, provider, mid = m.Info.Model, m.Info.ProviderID, m.Info.ModelID
			}
			if len(model) > 0 {
				name = piiModelName(model)
			} else if provider != "" && mid != "" {
				name = provider + "/" + mid
			}
			if name != "" {
				break
			}
		}
	}
	return map[string]any{"model": name, "local": piiLocalModel(name, a.base.piiOptions().Local)}
}
