package main

// The window's way to the router for what goes beyond this device (since 0.9.0): handing an own
// agent in for a team or for everyone, the stewards' work (checking, approving, editing team and
// global agents, where and when they run centrally) and the central runs with their results.
// The page names a path under /v1/agents/; the app adds the device's API key and the user's
// key, so the page itself never sees a credential. Only these paths pass.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var routerPaths = regexp.MustCompile(`^/(me|people|shares(/\d+/(accept|decline))?|submissions(/mine|/\d+/withdraw)?|manage(/agents(/[a-z0-9-]{1,40}(/(draft|publish|restore|central|run|assignment|test))?)?|/submissions/\d+/(approve|reject)|/categories)?|central/runs(/\d+/result)?)$`)

type routerRequest struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Query  string          `json:"query"`
	Body   json.RawMessage `json:"body"`
}

// routerCall sends one call to /v1/agents<path> and returns the router's status and answer.
func (e *env) routerCall(method, path, query string, body []byte) (int, []byte, error) {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		return 0, nil, err
	}
	call := agentsCall(m, path)
	if call == nil {
		return 0, nil, fmt.Errorf("Der Router ist nicht eingerichtet.")
	}
	return e.request(call, method, query, body, nil)
}

func (a *appServer) routerProxy(w http.ResponseWriter, raw json.RawMessage) {
	var req routerRequest
	if json.Unmarshal(raw, &req) != nil || !routerPaths.MatchString(req.Path) {
		fail(w, 400, "unbekannt")
		return
	}
	switch req.Method {
	case "GET", "POST", "PUT", "DELETE":
	default:
		fail(w, 400, "unbekannt")
		return
	}
	var body []byte
	if len(req.Body) > 0 && string(req.Body) != "null" {
		body = req.Body
	}
	// An evaluation handed in, approved or switched on is checked here first (app_board_central.go).
	if problems := a.base.shareProblems(req.Method, req.Path, body); len(problems) > 0 {
		fail(w, 400, strings.Join(problems, " · "))
		return
	}
	status, data, err := a.base.routerCall(req.Method, req.Path, req.Query, body)
	if err != nil {
		fail(w, 503, "Der Router ist gerade nicht erreichbar.")
		return
	}
	if status == 404 && req.Path == "/me" {
		// A router before the scopes: nobody is a steward, nothing can be handed in.
		answer(w, 200, map[string]any{"old": true})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if len(data) == 0 {
		data = []byte("{}")
	}
	w.Write(data)
	if req.Method != "GET" && status < 300 && strings.HasPrefix(req.Path, "/manage") {
		// What a steward changed reaches this device's own list at once.
		go func() {
			set, st := a.base.loadSettings(), a.base.loadState()
			if m, _, err := loadManifest(set.Sources, set.Channel, st.Serial); err == nil {
				if changed, _ := a.base.syncAgents(m, true); changed {
					a.broadcast(event{"agentdefs", nil})
				}
			}
		}()
	}
}

// centralFileResponse asks the router for the file of a central run (the router fetches it from
// the runner and passes the bytes through). The caller closes the body; another status than 200
// comes back with the router's words as err.
func (e *env) centralFileResponse(id string) (*http.Response, int, error) {
	set, st := e.loadSettings(), e.loadState()
	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	call := agentsCall(m, "/central/runs/"+id+"/file")
	if err != nil || call == nil {
		return nil, 503, errors.New("Der Router ist nicht eingerichtet.")
	}
	base := e.credentialValue(credential{File: call.URLFile})
	key := e.credentialValue(credential{File: call.KeyFile})
	req, _ := http.NewRequest("GET", strings.TrimRight(base, "/")+call.Path, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "brain-setup/"+version)
	if user := e.credentialValue(credential{File: call.UserKeyFile}); user != "" {
		req.Header.Set("x-user-token", user)
	}
	res, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return nil, 503, errors.New("Der Router ist gerade nicht erreichbar.")
	}
	if res.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		res.Body.Close()
		return nil, res.StatusCode, errors.New(shortBody(data))
	}
	return res, 200, nil
}

// centralFile fetches the file of a central run into Downloads and shows it.
func (a *appServer) centralFile(w http.ResponseWriter, id string) {
	e := a.base
	if !regexp.MustCompile(`^\d{1,12}$`).MatchString(id) {
		fail(w, 400, "unbekannt")
		return
	}
	res, status, err := e.centralFileResponse(id)
	if err != nil {
		fail(w, status, err.Error())
		return
	}
	defer res.Body.Close()
	name := "Ergebnis"
	if _, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition")); err == nil {
		if n := params["filename"]; n != "" {
			name = n
		}
	}
	name = filepath.Base(name)
	ext := filepath.Ext(name)
	stem := fileName(strings.TrimSuffix(name, ext))
	dir := filepath.Join(e.home, "Downloads")
	os.MkdirAll(dir, 0o755)
	target := filepath.Join(dir, stem+ext)
	for i := 2; exists(target); i++ {
		target = filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
	}
	f, err := os.Create(target)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 512<<20))
	f.Close()
	if err != nil {
		os.Remove(target)
		fail(w, 500, "Die Datei kam nicht vollständig an.")
		return
	}
	e.revealFile(target)
	answer(w, 200, map[string]string{"file": target})
}

// tryDefinition runs a definition that is not stored here – one handed in, or a team agent a
// steward edits – in an own chat, as a try. An evaluation with a program runs that program, without
// a chat; its data are the preview of the review (board/review).
func (a *appServer) tryDefinition(w http.ResponseWriter, raw json.RawMessage, values map[string]string) {
	var def specialAgent
	if json.Unmarshal(raw, &def) != nil || def.ID == "" {
		fail(w, 400, "ungültiger Agent")
		return
	}
	def.Draft, def.Scope, def.Key = true, "try", ""
	start := a.startRun
	if def.hasFetch() {
		start = a.startBoardFetch
	}
	run, err := start(def, values, "test", "")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	answer(w, 200, run)
}
