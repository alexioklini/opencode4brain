package main

// The app's side of own agents and executions (local_agents.go): the editor, the switch live, the
// test run of a draft, and the executions of any agent.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
)

func (a *appServer) localView(w http.ResponseWriter) {
	e := a.base
	d, err := e.readLocal()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]any{"agents": d.Agents, "executions": d.Executions, "models": e.routerModels(), "problems": e.execProblems(),
		"board": e.boardInstalled()})
}

// routerModels: the keys of the router's models in opencode.json, for the editor's choice.
func (e *env) routerModels() []string {
	out := []string{}
	data, err := os.ReadFile(e.configFile())
	if err != nil {
		return out
	}
	doc, err := openDocument(string(data))
	if err != nil {
		return out
	}
	var models map[string]json.RawMessage
	if json.Unmarshal(doc.value([]string{"provider", "llmrouter", "models"}), &models) != nil {
		return out
	}
	for k := range models {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (a *appServer) localAction(w http.ResponseWriter, path string, req request) {
	e := a.base
	var result any = map[string]bool{"ok": true}
	var err error
	switch path {
	case "local/save":
		var def specialAgent
		if json.Unmarshal(req.Agent, &def) != nil {
			fail(w, 400, "ungültiger Agent")
			return
		}
		result, err = e.saveLocalDraft(def, "")
	case "local/live":
		result, err = e.goLive(req.ID, req.Note)
	case "local/offline":
		err = e.takeOffline(req.ID)
	case "local/restore":
		err = e.restoreVersion(req.ID, req.Version)
	case "local/delete":
		err = e.deleteLocal(req.ID)
	case "local/adopt":
		// A colleague's agent, taken from the router (shares), as an own draft.
		var def specialAgent
		if json.Unmarshal(req.Agent, &def) != nil {
			fail(w, 400, "ungültiger Agent")
			return
		}
		result, err = e.adoptShared(def, req.Note)
	case "local/copy":
		result, err = e.copyAgent(req.ID)
	case "local/test":
		// The draft as it is, in an own chat; the run is marked as a test and stays on the device.
		var def *specialAgent
		if def, err = e.findAgent(localPrefix+req.ID, true); err == nil {
			result, err = a.startRun(*def, req.Values, "test", "")
		}
	case "exec/save":
		var x localExecution
		if json.Unmarshal(req.Exec, &x) != nil {
			fail(w, 400, "ungültige Ausführung")
			return
		}
		result, err = e.saveExecution(x)
	case "exec/delete":
		err = e.deleteExecution(req.ID)
	case "exec/run":
		var x *localExecution
		var def *specialAgent
		if x, def, err = e.executionAgent(req.ID); err == nil {
			values := map[string]string{}
			for k, v := range x.Values {
				values[k] = v
			}
			for k, v := range req.Values { // a manual execution's form may change a value this once
				values[k] = v
			}
			start := a.startRun
			if def.hasFetch() {
				start = a.startBoardFetch
			}
			result, err = start(*def, values, "manual", x.ID)
		}
	}
	if err != nil {
		var p problemList
		if errors.As(err, &p) {
			answer(w, 400, map[string]any{"error": p.Error(), "problems": []string(p)})
			return
		}
		fail(w, 400, err.Error())
		return
	}
	if path != "local/test" && path != "exec/run" {
		// Commands and automations follow at once, not at the update service's next turn.
		go func() { e.syncLocal(); a.broadcast(event{"agentdefs", nil}) }()
		a.broadcast(event{"agentdefs", nil})
	}
	answer(w, 200, result)
}
