package main

// The window's side of evaluations (board_plugin.go): the list under »Auswertungen«, one
// evaluation with its states, the preview the command line asks for, and the renderer of the
// plugin opencode-ansichten (board.js, board.css), served from where the plugin installed it.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// boardUIFiles: the only files /board/ serves – never a path from the request.
var boardUIFiles = map[string]string{"board.js": "text/javascript; charset=utf-8", "board.css": "text/css; charset=utf-8"}

func (a *appServer) boardFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/board/")
	kind, ok := boardUIFiles[name]
	if !ok || r.Method != "GET" {
		http.Error(w, "not found", 404)
		return
	}
	data, err := os.ReadFile(filepath.Join(a.base.boardSkillDir(), "ui", name))
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

// boardAgents: the evaluations this user has – the router's and the own live ones.
func (e *env) boardAgents() []specialAgent {
	out := []specialAgent{}
	for _, d := range e.allAgents() {
		if d.Output.Type == "board" {
			d.Key = agentKey(d)
			out = append(out, d)
		}
	}
	return out
}

// boardCard: what a tile shows of an evaluation.
type boardCard struct {
	Key         string     `json:"key"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Icon        string     `json:"icon,omitempty"`
	Scope       string     `json:"scope,omitempty"`
	Category    string     `json:"category,omitempty"`
	At          *time.Time `json:"at,omitempty"` // the newest state
	Running     bool       `json:"running,omitempty"`
	Error       string     `json:"error,omitempty"` // the last run failed after the newest state
	ErrorAt     *time.Time `json:"error_at,omitempty"`
	Reported    string     `json:"reported,omitempty"` // »Nur melden, wenn« was met, not yet opened
}

// boardRuns: per evaluation its newest run, of the runs this app follows and runs.json.
func boardLast(runs []agentRun, key string, draft bool) (*agentRun, bool) {
	running := false
	var last *agentRun
	for i := range runs {
		r := runs[i]
		if r.Agent != key || (r.Draft && !draft) {
			continue
		}
		if r.State == "running" || r.State == "waiting" {
			running = true
		}
		if last == nil {
			last = &runs[i]
		}
	}
	return last, running
}

func (a *appServer) boardsView() map[string]any {
	e := a.base
	runs := a.allRuns()
	cards := []boardCard{}
	for _, d := range e.boardAgents() {
		c := boardCard{Key: d.Key, Name: d.Name, Description: d.Description, Icon: d.Icon, Scope: d.Scope, Category: d.Category}
		var newest *boardState
		for _, s := range e.boardStates(d.Key) {
			if !s.Draft {
				s := s
				newest = &s
				break
			}
		}
		if newest != nil {
			c.At = &newest.At
		}
		last, running := boardLast(runs, d.Key, false)
		c.Running = running
		if last != nil && last.State == "failed" && (newest == nil || last.Finished.After(newest.At)) {
			c.Error, c.ErrorAt = last.Error, &last.Finished
		}
		if r := e.boardReported(d.Key); r != nil {
			c.Reported = r.Text
		}
		cards = append(cards, c)
	}
	return map[string]any{"installed": e.boardInstalled(), "boards": a.centralBoardCards(cards)}
}

// boardView: one evaluation – its definition (with the page), the chosen state (default the
// newest) with its data, the one before it for the comparison, the list of states, whether a run
// is going and the last failure. draft: an own agent's draft, for the editor's preview; its
// states include those of test runs.
func (a *appServer) boardView(key, stateID string, draft bool) (map[string]any, error) {
	if strings.HasPrefix(key, centralBoardPrefix) {
		return a.centralBoardView(key, stateID) // app_board_central.go
	}
	e := a.base
	def, err := e.findAgent(key, draft && strings.HasPrefix(key, localPrefix))
	if err != nil {
		return nil, err
	}
	def.Key = agentKey(*def)
	if def.Output.Type != "board" && !draft {
		return nil, errors.New("Das ist keine KI-Applikation.")
	}
	list := []boardState{}
	for _, s := range e.boardStates(def.Key) {
		if draft || !s.Draft {
			list = append(list, s)
		}
	}
	out := map[string]any{"agent": def, "states": list, "installed": e.boardInstalled()}
	pick := -1
	for i, s := range list {
		if stateID == "" || s.ID == stateID {
			pick = i
			break
		}
	}
	if pick < 0 && stateID != "" {
		return nil, errors.New("Diesen Stand gibt es nicht mehr.")
	}
	if pick >= 0 {
		if s, err := e.boardStateFile(def.Key, list[pick].ID); err == nil {
			out["state"] = s
		}
		if pick+1 < len(list) {
			if s, err := e.boardStateFile(def.Key, list[pick+1].ID); err == nil {
				out["previous"] = s.Data
			}
		}
	}
	last, running := boardLast(a.allRuns(), def.Key, draft)
	out["running"] = running
	if last != nil && last.State == "failed" && (len(list) == 0 || last.Finished.After(list[0].At)) {
		out["error"] = last.Error
		out["error_at"] = last.Finished
	}
	// Opened: a report of »Nur melden, wenn« is shown once more here, then it is done.
	if r := e.boardReported(def.Key); r != nil && !draft {
		out["reported"] = r.Text
		e.boardSeen(def.Key)
	}
	return out, nil
}

// ---- the preview the command line asks for (agents local board-preview) --------------------

func (e *env) boardPreviewFile() string { return filepath.Join(e.base, "board-preview.json") }

// boardPreviewMax: a preview is shown if it is at most this old (also by an app started later).
const boardPreviewMax = 10 * time.Minute

type boardPreviewData struct {
	Key   string          `json:"key"`
	Name  string          `json:"name"`
	Board json.RawMessage `json:"board"`
	Data  json.RawMessage `json:"data,omitempty"`
	At    time.Time       `json:"at"`
}

// boardPreview: »agents local board-preview <id> [--data f]« – checks the draft's page (and the
// data file), keeps it as the preview and asks a running app to show it.
func (e *env) boardPreview(id, dataFile string) (map[string]any, error) {
	def, err := e.findAgent(localPrefix+strings.TrimPrefix(id, localPrefix), true)
	if err != nil {
		return nil, err
	}
	if !hasJSON(def.Board) {
		return nil, errors.New("Die Seite der KI-Applikation fehlt.")
	}
	var data []byte
	if dataFile != "" {
		if data, err = os.ReadFile(e.expandHome(dataFile)); err != nil {
			return nil, err
		}
	}
	ok, problems, _, err := e.boardCheck(def.Board, data)
	if err != nil {
		return nil, err
	}
	if !ok {
		list := problemList{}
		for _, p := range problems {
			list = append(list, p.String())
		}
		return nil, list
	}
	p := boardPreviewData{Key: localPrefix + def.ID, Name: def.Name, Board: def.Board, At: e.now()}
	if data != nil {
		p.Data = json.RawMessage(data)
	}
	text, _ := json.Marshal(p)
	if err := writeAtomic(e.boardPreviewFile(), text, 0o600); err != nil {
		return nil, err
	}
	shown := e.knock("board/preview")
	return map[string]any{"ok": true, "shown": shown}, nil
}

// ---- »Neu laden« of an evaluation with a program (board_fetch.go) ---------------------------

// trackRun: a run without a model in the list of this app, so the window sees it go.
func (a *appServer) trackRun(r agentRun) {
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	for _, x := range a.runs.list {
		if x.ID == r.ID {
			*x = r
			return
		}
	}
	a.runs.list = append(a.runs.list, &r)
	if len(a.runs.list) > 20 {
		a.runs.list = a.runs.list[len(a.runs.list)-20:]
	}
}

// startBoardFetch runs the program of an evaluation in the background and answers with its run at
// once; after two failures in a row a run with the model follows (startRun).
func (a *appServer) startBoardFetch(def specialAgent, values map[string]string, trigger, execution string) (*agentRun, error) {
	first, failed := make(chan agentRun, 1), make(chan error, 1)
	go func() {
		started := false
		run, fallback, err := a.base.boardFetch(def, boardFetchOptions{Execution: execution, Trigger: trigger, Values: values,
			Changed: func(r agentRun) {
				a.trackRun(r)
				if !started {
					started = true
					first <- r
				}
				a.agentsChanged()
			}})
		if err != nil {
			failed <- err
			return
		}
		if fallback {
			a.startRun(def, values, run.Trigger, execution)
		}
	}()
	select {
	case r := <-first:
		return &r, nil
	case err := <-failed:
		return nil, err
	}
}

// readBoardPreview: the preview if it is fresh.
func (e *env) readBoardPreview() *boardPreviewData {
	data, err := os.ReadFile(e.boardPreviewFile())
	if err != nil {
		return nil
	}
	var p boardPreviewData
	if json.Unmarshal(data, &p) != nil || e.now().Sub(p.At) > boardPreviewMax {
		return nil
	}
	return &p
}
