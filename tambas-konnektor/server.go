package main

// MCP over streamable HTTP at /mcp, plus /health; like the demo bank's server, without events:
// every request stands for itself.
//
// Who calls:
//   - anmeldung »sql«: the device sends the user's own TAMBAS login in X-Tambas-User and
//     X-Tambas-Password (entered in Brain Agent: Konnektoren → TAMBAS → Zugangsdaten). The SQL
//     Server checks it and applies that person's rights. Without a login the tools say so;
//     listing them works.
//   - dienst.router set (required with »windows«): every request also needs the user's router key.
// The password is never logged or kept; the login name is logged with each call.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	modern    = "2026-07-28"
	bodyMax   = 1 << 20
	noLogin   = "No TAMBAS login on this device. The user enters it in Brain Agent: Konnektoren → TAMBAS → Zugangsdaten (user and password). Tell the user; do not retry and do not look for it elsewhere."
	badLogin  = "TAMBAS refused the login. The user checks user and password in Brain Agent: Konnektoren → TAMBAS → Zugangsdaten. Tell the user; do not retry."
	lockedOut = "Too many failed TAMBAS logins from this user; the connector waits a few minutes before it tries again. The user checks user and password in Brain Agent: Konnektoren → TAMBAS → Zugangsdaten."
	failed    = "TAMBAS could not answer just now. Try again later."
	tooLong   = "TAMBAS took too long and the query was stopped. Narrow it (a customer, a period, fewer tables) – do not send the same query again."
)

var legacy = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// lockout: after a few failed logins of one user the service stops trying for a while, so a wrong
// saved password does not lock the account at the SQL Server.
type lockout struct {
	tries  int
	window time.Duration
	now    func() time.Time
	mu     sync.Mutex
	fails  map[string][]time.Time
}

func (l *lockout) locked(user string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	k, now := strings.ToLower(user), l.now()
	var keep []time.Time
	for _, t := range l.fails[k] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	l.fails[k] = keep
	return len(keep) >= l.tries
}

func (l *lockout) fail(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := strings.ToLower(user)
	l.fails[k] = append(l.fails[k], l.now())
}

func (l *lockout) ok(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, strings.ToLower(user))
}

type service struct {
	cfg  *config
	open opener
	id   *identity
	lock *lockout
	log  *log.Logger
}

func newService(c *config, open opener, logger *log.Logger) *service {
	s := &service{cfg: c, open: open, log: logger,
		lock: &lockout{tries: c.Grenzen.SperreVersuche, window: time.Duration(c.Grenzen.SperreSekunden) * time.Second, now: time.Now, fails: map[string][]time.Time{}}}
	if c.Dienst.Router != "" {
		s.id = newIdentity(c.Dienst.Router)
	}
	return s
}

// callLimit: how long one tool call may take, signing in included.
var callLimit = func(c *config) time.Duration {
	return time.Duration(c.SQL.AnmeldeTimeout+c.SQL.AbfrageTimeout) * time.Second
}

func (s *service) call(ctx context.Context, n string, args obj, user, password string) (string, bool) {
	if !knownTool(s.cfg, n) {
		return "", false
	}
	if n != "tambas_guide" && n != "tambas_wissen" && s.cfg.SQL.Anmeldung == "sql" {
		if user == "" || password == "" {
			return noLogin, true
		}
		if s.lock.locked(user) {
			return lockedOut, true
		}
	}
	// sql.abfrage_timeout holds for the whole call (several queries): then the driver cancels the query
	// at the SQL Server
	ctx, cancel := context.WithTimeout(ctx, callLimit(s.cfg))
	defer cancel()
	open := func() (querier, error) {
		q, err := s.open(ctx, s.cfg, user, password)
		if errors.Is(err, errLogin) {
			s.lock.fail(user)
		} else if err == nil {
			s.lock.ok(user)
		}
		return q, err
	}
	text, isErr, err := callTool(ctx, s.cfg, n, args, open)
	var u unreachable
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		s.log.Printf("tools/call %s: Zeitlimit", n)
		return tooLong, true
	case errors.Is(err, errLogin):
		return badLogin, true
	case errors.As(err, &u):
		return u.text, true
	case err != nil:
		s.log.Printf("tools/call %s: %v", n, err)
		return failed, true
	}
	return text, isErr
}

type rpc struct {
	ID     any    `json:"id"`
	Method string `json:"method"`
	Params obj    `json:"params"`
}

func (s *service) answer(ctx context.Context, m rpc, isModern bool, user, password string) obj {
	ok := func(r obj) obj {
		if isModern {
			r["resultType"] = "complete"
			if m.Method == "tools/list" { // opencode 2.4.4 wants both in lists
				r["ttlMs"], r["cacheScope"] = 300000, "public"
			}
		}
		return obj{"jsonrpc": "2.0", "id": m.ID, "result": r}
	}
	fail := func(code int, text string) obj {
		return obj{"jsonrpc": "2.0", "id": m.ID, "error": obj{"code": code, "message": text}}
	}
	info := obj{"name": "tambas", "title": "TAMBAS", "version": version}
	caps := obj{"tools": obj{"listChanged": false}}
	switch m.Method {
	case "initialize":
		want, _ := m.Params["protocolVersion"].(string)
		pv := legacy[0]
		for _, v := range legacy {
			if v == want {
				pv = want
			}
		}
		return ok(obj{"protocolVersion": pv, "capabilities": caps, "serverInfo": info, "instructions": instructions})
	case "server/discover":
		return ok(obj{"supportedVersions": append([]string{modern}, legacy...), "capabilities": caps, "instructions": instructions,
			"_meta": obj{"io.modelcontextprotocol/serverInfo": info}})
	case "ping":
		return ok(obj{})
	case "tools/list":
		return ok(obj{"tools": toolList(s.cfg)})
	case "tools/call":
		n, _ := m.Params["name"].(string)
		args, isObj := m.Params["arguments"].(map[string]any)
		if m.Params["arguments"] != nil && !isObj {
			return fail(-32602, "arguments must be an object")
		}
		if !knownTool(s.cfg, n) {
			names := []string{}
			for _, t := range toolList(s.cfg) {
				names = append(names, t["name"].(string))
			}
			return fail(-32602, fmt.Sprintf("Unknown tool %q. Tools: %s", n, strings.Join(names, ", ")))
		}
		text, isErr := s.call(ctx, n, args, user, password)
		return ok(obj{"content": []obj{{"type": "text", "text": text}}, "isError": isErr})
	}
	return fail(-32601, "Method not found: "+m.Method)
}

// header: Go keeps header bytes as they came; a device sending Latin-1 (Node's fetch for ä, ö, ü)
// is turned into UTF-8 here.
func header(r *http.Request, k string) string {
	v := strings.TrimSpace(r.Header.Get(k))
	if utf8.ValidString(v) {
		return v
	}
	b := []rune{}
	for i := 0; i < len(v); i++ {
		b = append(b, rune(v[i]))
	}
	return string(b)
}

func send(w http.ResponseWriter, status int, body any) {
	if body == nil {
		w.WriteHeader(status)
		return
	}
	data, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(data)
}

func (s *service) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, obj{"status": "ok", "version": version})
	})
	mux.HandleFunc("/mcp", s.mcp)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { send(w, 404, obj{"error": "not found"}) })
	return mux
}

func (s *service) mcp(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	who := ""
	note := func(status int, what string) {
		s.log.Printf("%s /mcp %s -> %d %dms %s", r.Method, what, status, time.Since(start).Milliseconds(), who)
	}
	switch r.Method {
	case "DELETE":
		send(w, 200, obj{})
		return
	case "POST":
	default:
		w.Header().Set("Allow", "POST")
		send(w, 405, obj{"error": "POST only"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, bodyMax+1))
	if err != nil || len(raw) > bodyMax {
		send(w, 413, obj{"error": "request too large"})
		return
	}
	if s.id != nil {
		auth := r.Header.Get("Authorization")
		key := ""
		if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
			key = strings.TrimSpace(auth[7:])
		}
		person, err := s.id.who(key)
		if err != nil {
			note(503, "")
			w.Header().Set("Retry-After", "10")
			send(w, 503, obj{"error": "the user management does not answer; the key could not be checked"})
			return
		}
		if person == 0 {
			note(401, "")
			w.Header().Set("WWW-Authenticate", `Bearer realm="tambas"`)
			send(w, 401, obj{"error": "unauthorized"})
			return
		}
		who = fmt.Sprintf("router=%d", person)
	}
	user, password := header(r, "X-Tambas-User"), header(r, "X-Tambas-Password")
	if user != "" {
		who = strings.TrimSpace(who + " user=" + user)
	}
	isModern := r.Header.Get("MCP-Protocol-Version") == modern
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") { // a batch, as older clients may send it
		var batch []rpc
		if json.Unmarshal(raw, &batch) != nil {
			send(w, 400, obj{"jsonrpc": "2.0", "id": nil, "error": obj{"code": -32700, "message": "Parse error"}})
			return
		}
		out := []obj{}
		for _, m := range batch {
			if m.ID != nil {
				out = append(out, s.answer(r.Context(), m, false, user, password))
			}
		}
		if len(out) == 0 {
			send(w, 202, nil)
			return
		}
		send(w, 200, out)
		return
	}
	var m rpc
	if err := json.Unmarshal(raw, &m); err != nil {
		send(w, 400, obj{"jsonrpc": "2.0", "id": nil, "error": obj{"code": -32700, "message": "Parse error"}})
		return
	}
	if m.ID == nil {
		send(w, 202, nil)
		return
	}
	if m.Params == nil {
		m.Params = obj{}
	}
	if meta, ok := m.Params["_meta"].(map[string]any); ok && meta["io.modelcontextprotocol/protocolVersion"] == modern {
		isModern = true
	}
	if m.Method == "server/discover" {
		isModern = true
	}
	what := m.Method
	if m.Method == "tools/call" {
		what += fmt.Sprint(" ", m.Params["name"])
	}
	ans := s.answer(r.Context(), m, isModern, user, password)
	if res, ok := ans["result"].(obj); ok && res["isError"] == true {
		what += " (Fehler)"
	}
	note(200, what)
	send(w, 200, ans)
}
