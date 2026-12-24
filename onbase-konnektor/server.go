package main

// MCP over streamable HTTP at /mcp, plus /health; like the demo bank's server, without events:
// every request stands for itself.
//
// Who calls:
//   - anmeldung »sql«: the device sends the user's own OnBase login in X-OnBase-User and
//     X-OnBase-Password (entered in Brain Agent: Konnektoren → OnBase → Zugangsdaten). The SQL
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
	noLogin   = "No OnBase login on this device. The user enters it in Brain Agent: Konnektoren → OnBase → Zugangsdaten (user and password). Tell the user; do not retry and do not look for it elsewhere."
	badLogin  = "OnBase refused the login. The user checks user and password in Brain Agent: Konnektoren → OnBase → Zugangsdaten. Tell the user; do not retry."
	lockedOut = "Too many failed OnBase logins from this user; the connector waits a few minutes before it tries again. The user checks user and password in Brain Agent: Konnektoren → OnBase → Zugangsdaten."
	failed    = "OnBase could not answer just now. Try again later."
	tooLong   = "OnBase took too long and the query was stopped. Narrow it (a customer, a period, fewer tables) – do not send the same query again."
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
	// rights: what a caller may see, for MCP and REST alike (rights.go)
	rights func(caller) (rights, error)
	known  layoutCache
	files  *deposit
	held   rightsCache
}

func newService(c *config, open opener, logger *log.Logger) *service {
	s := &service{cfg: c, open: open, log: logger, rights: everything, files: newDeposit(),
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

// loginError: the caller did not get in; the text is for the model or the program.
type loginError struct{ text string }

func (l loginError) Error() string { return l.text }

// admit: may this caller try to sign in at all? Costs no login.
func (s *service) admit(who caller) error {
	if s.cfg.SQL.Anmeldung != "sql" {
		return nil
	}
	if who.user == "" || who.password == "" {
		return loginError{noLogin}
	}
	if s.lock.locked(who.user) {
		return loginError{lockedOut}
	}
	return nil
}

// source signs the caller in and fetches the rights: the one way to the database, for MCP and REST.
func (s *service) source(ctx context.Context, who caller) (*source, error) {
	may, err := s.rights(who)
	if err != nil {
		return nil, err
	}
	q, err := s.open(ctx, s.cfg, who.user, who.password)
	if errors.Is(err, errLogin) {
		s.lock.fail(who.user)
		return nil, loginError{badLogin}
	}
	if err != nil {
		return nil, err
	}
	s.lock.ok(who.user)
	src := &source{ctx: ctx, c: s.cfg, q: q, may: may, known: &s.known, who: caller{person: who.person, user: who.user}, deposit: s.files, log: s.log}
	if err := s.limit(src, who); err != nil {
		q.close()
		return nil, err
	}
	return src, nil
}

func (s *service) call(ctx context.Context, n string, args obj, who caller) (string, bool) {
	if !knownTool(s.cfg, n) {
		return "", false
	}
	if n != "onbase_guide" {
		if err := s.admit(who); err != nil {
			return err.Error(), true
		}
	}
	// sql.abfrage_timeout holds for the whole call (several queries): then the driver cancels the query
	// at the SQL Server
	ctx, cancel := context.WithTimeout(ctx, callLimit(s.cfg))
	defer cancel()
	text, isErr, err := callTool(s.cfg, n, args, func() (*source, error) { return s.source(ctx, who) })
	var u unreachable
	var l loginError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		s.log.Printf("tools/call %s: Zeitlimit", n)
		return tooLong, true
	case errors.As(err, &l):
		return l.text, true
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

func (s *service) answer(ctx context.Context, m rpc, isModern bool, who caller) obj {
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
	info := obj{"name": "onbase", "title": "OnBase", "version": version}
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
		text, isErr := s.call(ctx, n, args, who)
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
	if s.cfg.OnBase.InhalteLesen {
		mux.HandleFunc(dateiPath, s.datei)
	}
	if s.cfg.Rest.Aktiv {
		newRest(s).routes(mux)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { send(w, 404, obj{"error": "not found"}) })
	return mux
}

// identify: who calls – the LLM router's user (with dienst.router, then required) and the OnBase login
// the device sends. status is 0, 401 (unknown key) or 503 (the router does not answer).
func (s *service) identify(r *http.Request) (who caller, status int) {
	if s.id != nil {
		auth := r.Header.Get("Authorization")
		key := ""
		if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
			key = strings.TrimSpace(auth[7:])
		}
		person, teams, err := s.id.who(key)
		if err != nil {
			return who, 503
		}
		if person == 0 {
			return who, 401
		}
		who.person, who.teams = person, teams
	}
	who.user, who.password = header(r, "X-OnBase-User"), header(r, "X-OnBase-Password")
	return who, 0
}

// label: the caller in the log, never with the password.
func (c caller) label() string {
	out := ""
	if c.person != 0 {
		out = fmt.Sprintf("router=%d", c.person)
	}
	if c.user != "" {
		out = strings.TrimSpace(out + " user=" + strings.NewReplacer("\n", " ", "\r", " ").Replace(c.user))
	}
	return out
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
	from, status := s.identify(r)
	switch status {
	case 503:
		note(503, "")
		w.Header().Set("Retry-After", "10")
		send(w, 503, obj{"error": "the user management does not answer; the key could not be checked"})
		return
	case 401:
		note(401, "")
		w.Header().Set("WWW-Authenticate", `Bearer realm="onbase"`)
		send(w, 401, obj{"error": "unauthorized"})
		return
	}
	who = from.label()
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
				out = append(out, s.answer(r.Context(), m, false, from))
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
	ans := s.answer(r.Context(), m, isModern, from)
	if res, ok := ans["result"].(obj); ok && res["isError"] == true {
		what += " (Fehler)"
	}
	note(200, what)
	send(w, 200, ans)
}
