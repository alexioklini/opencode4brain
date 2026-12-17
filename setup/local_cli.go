package main

// »brain-setup agents local …«: the own agents from the command line, for the LLM in an opencode
// chat (skill brain-agenten, written by syncSkill) as much as for a person. The same file and the
// same checks as the app (local_agents.go); every answer is JSON.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func localCommand(e *env, o *options) int {
	args := o.values[1:]
	out := func(v any) int {
		data, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(e.out, string(data))
		return exitOK
	}
	bad := func(err error) int {
		res := map[string]any{"ok": false, "error": err.Error()}
		if p, ok := err.(problemList); ok {
			res["problems"] = []string(p)
		}
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(e.out, string(data))
		return exitProblem
	}
	need := func(n int) bool {
		if len(args) < n+1 {
			fmt.Fprintln(e.out, localUsage)
			return false
		}
		return true
	}
	readJSON := func(file string, v any) error {
		var data []byte
		var err error
		if file == "-" {
			data, err = readAllLimited(os.Stdin)
		} else {
			data, err = os.ReadFile(e.expandHome(file))
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, v); err != nil {
			return fmt.Errorf("%s ist kein gültiges JSON: %v", file, err)
		}
		return nil
	}
	changed := func(v any) int {
		e.syncLocal()
		return out(v)
	}
	if len(args) == 0 {
		fmt.Fprintln(e.out, localUsage)
		return exitProblem
	}
	switch args[0] {
	case "board-refresh":
		// the same as »agents board-refresh«; here the own agent is meant (with or without »local:«)
		if !need(1) {
			return exitProblem
		}
		inner := *o
		inner.values = append([]string{"board-refresh", localPrefix + strings.TrimPrefix(args[1], localPrefix)}, args[2:]...)
		return agentsCommand(e, &inner)
	case "list":
		return out(e.localOverview())
	case "schema":
		fmt.Fprintln(e.out, definitionSchema)
		e.printCapNames()
		return exitOK
	case "board-preview":
		if !need(1) {
			return exitProblem
		}
		res, err := e.boardPreview(args[1], o.last("data"))
		if err != nil {
			return bad(err)
		}
		return out(res)
	case "show":
		if !need(1) {
			return exitProblem
		}
		key := args[1]
		d, err := e.readLocal()
		if err != nil {
			return bad(err)
		}
		if l := d.agent(strings.TrimPrefix(key, localPrefix)); l != nil && (strings.HasPrefix(key, localPrefix) || e.routerOnly(key) == nil) {
			def := l.Draft
			def.ID = l.ID
			versions := []int{}
			for _, v := range l.Versions {
				versions = append(versions, v.Version)
			}
			live := 0
			if l.Live != nil {
				live = l.Live.Version
			}
			res := map[string]any{"scope": "local", "draft": def, "live_version": live, "versions": versions,
				"changed": l.Live == nil || !sameDefinition(*l.Live, def), "problems": e.checkAgent(def), "from": l.From}
			if bp, _ := e.boardPageProblems(def); len(bp) > 0 {
				res["board_problems"] = bp
			}
			return out(res)
		}
		def, err := e.findAgent(key, false)
		if err != nil {
			return bad(err)
		}
		return out(map[string]any{"scope": scopeName(def.Scope), "readonly": true, "definition": def,
			"hint": "Agenten des Routers ändert hier niemand; »copy " + key + "« macht einen eigenen Entwurf daraus."})
	case "save":
		if !need(1) {
			return exitProblem
		}
		var def specialAgent
		if err := readJSON(args[1], &def); err != nil {
			return bad(err)
		}
		if err := e.guardCommandLineRights(def); err != nil {
			return bad(err)
		}
		l, err := e.saveLocalDraft(def, "")
		if err != nil {
			return bad(err)
		}
		draft := l.Draft
		draft.ID = l.ID
		res := map[string]any{"ok": true, "id": l.ID, "saved": "Entwurf", "problems_before_live": e.checkAgent(draft)}
		if bp, _ := e.boardPageProblems(draft); len(bp) > 0 {
			res["board_problems"] = bp // what ansichten.py check reports, to fix the page
		}
		return changed(res)
	case "copy":
		if !need(1) {
			return exitProblem
		}
		l, err := e.copyAgent(args[1])
		if err != nil {
			return bad(err)
		}
		return changed(map[string]any{"ok": true, "id": l.ID, "from": l.From})
	case "live":
		if !need(1) {
			return exitProblem
		}
		l, err := e.goLive(args[1], o.last("note"))
		if err != nil {
			return bad(err)
		}
		return changed(map[string]any{"ok": true, "id": l.ID, "version": l.Live.Version, "command": "/" + l.ID})
	case "offline", "delete":
		if !need(1) {
			return exitProblem
		}
		var err error
		if args[0] == "offline" {
			err = e.takeOffline(args[1])
		} else {
			err = e.deleteLocal(args[1])
		}
		if err != nil {
			return bad(err)
		}
		return changed(map[string]any{"ok": true})
	case "restore":
		if !need(2) {
			return exitProblem
		}
		v, _ := strconv.Atoi(args[2])
		if err := e.restoreVersion(args[1], v); err != nil {
			return bad(err)
		}
		return out(map[string]any{"ok": true, "draft": "Version " + args[2] + " ist jetzt der Entwurf"})
	case "test":
		// Starts the draft in an own chat and returns at once; the app follows the run.
		if !need(1) {
			return exitProblem
		}
		values := map[string]string{}
		if f := o.last("values"); f != "" {
			if err := readJSON(f, &values); err != nil {
				return bad(err)
			}
		}
		def, err := e.findAgent(localPrefix+args[1], true)
		if err != nil {
			return bad(err)
		}
		run, err := e.startSpecialAgent(*def, values, "test")
		if err != nil {
			return bad(err)
		}
		e.saveRun(*run)
		return out(map[string]any{"ok": true, "session": run.SessionID, "title": run.Title, "output": run.Output,
			"hint": "Der Testlauf arbeitet als eigener Chat; Ergebnis in der App unter »Alle Läufe«."})
	case "exec-save":
		if !need(1) {
			return exitProblem
		}
		var x localExecution
		if err := readJSON(args[1], &x); err != nil {
			return bad(err)
		}
		saved, err := e.saveExecution(x)
		if err != nil {
			return bad(err)
		}
		return changed(map[string]any{"ok": true, "execution": saved})
	case "share":
		if !need(1) || len(o.flags["to"]) == 0 {
			fmt.Fprintln(e.out, localUsage)
			return exitProblem
		}
		res, err := e.shareLocal(args[1], o.flags["to"], o.last("note"))
		if err != nil {
			return bad(err)
		}
		return out(res)
	case "exec-delete":
		if !need(1) {
			return exitProblem
		}
		if err := e.deleteExecution(args[1]); err != nil {
			return bad(err)
		}
		return changed(map[string]any{"ok": true})
	}
	fmt.Fprintln(e.out, localUsage)
	return exitProblem
}

const localUsage = `brain-setup agents local list | schema | show <id> | save <datei.json> | copy <id> | live <id> [--note text]
  | offline <id> | delete <id> | restore <id> <version> | test <id> [--values werte.json]
  | exec-save <datei.json> | exec-delete <ausführung> | share <id> --to <Name> [--to <Name>] [--note text]
  | board-preview <id> [--data <daten.json>] | board-refresh <id> [--execution <ausführung>]`

// wantsHelp: --help, -h or help anywhere among the words of the command.
func wantsHelp(o *options) bool {
	if o.has("help") {
		return true
	}
	for _, v := range o.values {
		if v == "-h" || v == "help" {
			return true
		}
	}
	return false
}

// agentKey: an agent's name as written by the model, with or without »local:«. Without it, an own
// agent of that id is meant when no agent of the router has it (the rule of »agents local show«).
func (e *env) agentKey(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, localPrefix) {
		return id
	}
	if d, err := e.readLocal(); err == nil && d.agent(id) != nil && e.routerOnly(id) == nil {
		return localPrefix + id
	}
	return id
}

// routerOnly: the router agent of that id, if there is one.
func (e *env) routerOnly(id string) *specialAgent {
	def, err := e.specialAgent(id)
	if err != nil {
		return nil
	}
	return def
}

func scopeName(scope string) string {
	if scope == "" {
		return "router"
	}
	return scope
}

// localOverview: what »list« shows – own agents with their state, the executions, and the
// router's agents by key (read-only, to copy or to execute).
func (e *env) localOverview() map[string]any {
	d, _ := e.readLocal()
	if d == nil {
		d = &localData{}
	}
	own := []map[string]any{}
	for _, l := range d.Agents {
		def := l.Draft
		def.ID = l.ID
		state := "Entwurf"
		if l.Live != nil {
			state = fmt.Sprintf("live v%d", l.Live.Version)
			if !sameDefinition(*l.Live, def) {
				state += ", Entwurf geändert"
			}
		}
		own = append(own, map[string]any{"id": l.ID, "key": localPrefix + l.ID, "name": l.Draft.Name, "state": state, "updated": l.Updated})
	}
	router := []map[string]any{}
	if defs, err := e.specialAgents(); err == nil {
		for _, a := range defs {
			router = append(router, map[string]any{"key": a.ID, "name": a.Name, "version": a.Version, "scope": scopeName(a.Scope)})
		}
	}
	return map[string]any{"own": own, "router": router, "executions": d.Executions}
}

func readAllLimited(f *os.File) ([]byte, error) {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for len(buf) < 1<<20 {
		n, err := f.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	return buf, nil
}

// ---- the skill ------------------------------------------------------------------------------

const skillMark = "<!-- brain-setup: Skill brain-agenten"

// syncSkill writes the skill that lets the LLM in a chat create and change own agents with this
// program; a skill of the same name the user made is left alone.
func (e *env) syncSkill() {
	dir := filepath.Join(e.configDir(), "skills", "brain-agenten")
	file := filepath.Join(dir, "SKILL.md")
	if data, err := os.ReadFile(file); err == nil && !strings.Contains(string(data), skillMark) {
		return
	}
	program := `"` + e.cliProgram() + `"`
	if e.goos == "windows" {
		// The model types it into opencode's shell, Git Bash: »"C:\…"« loses nothing there, but a bare
		// path with forward slashes works in every shell.
		program = e.shellProgram()
	}
	text := strings.ReplaceAll(agentSkill, "__PROGRAM__", program)
	text = strings.Replace(text, "__MARK__", skillMark+" "+version+" – wird von brain-setup geschrieben -->", 1)
	if data, err := os.ReadFile(file); err == nil && string(data) == text {
		return
	}
	os.MkdirAll(dir, 0o755)
	if err := writeAtomic(file, []byte(text), 0o644); err != nil {
		e.say("Hinweis: Skill brain-agenten: %v", err)
	}
}

const agentSkill = `---
name: brain-agenten
description: Create, change, test and switch live the user's own specialised agents (Brain-Agent "Meine Agenten") and their executions (by hand, schedule, MCP event). Use when the user says "erstelle einen Agenten", "spezialisierter Agent", "ändere meinen Agenten", "mach daraus einen Agenten", "Agent soll jeden Montag …", "Kopie des KYC-Agenten", "/command anlegen".
---
__MARK__

# Own specialised agents

A specialised agent is an input (fields) plus a prompt: the user fills in the fields (in the Brain-Agent app or as /<id> in a chat) and the prompt runs unattended in its own chat. Own agents live only on this device. Everything goes through one program – never edit its files yourself:

    __PROGRAM__ agents local <command>

Every answer is JSON. Commands: ` + "`list`" + ` (own agents, router agents, executions), ` + "`schema`" + ` (the definition format – read it before writing one), ` + "`show <id>`" + `, ` + "`save <file.json>`" + ` (stores the draft), ` + "`copy <router-id>`" + `, ` + "`test <id> [--values values.json]`" + `, ` + "`live <id> --note \"…\"`" + `, ` + "`offline <id>`" + `, ` + "`delete <id>`" + `, ` + "`restore <id> <version>`" + `, ` + "`exec-save <file.json>`" + `, ` + "`exec-delete <id>`" + `, ` + "`share <id> --to \"<name>\" [--to …] [--note \"…\"]`" + ` (hands a copy of the draft to colleagues; they take it as their own draft – only when the user asks for it, with the names the user gave).

## Creating or changing an agent

1. ` + "`list`" + `; to change one, ` + "`show <id>`" + ` and start from its ` + "`draft`" + `. Agents of the router (team, global) are read-only: ` + "`copy`" + ` makes an own draft that no longer follows the original.
2. Ask only what you cannot sensibly decide: the task, the fields the user wants to fill in each time, text or a file as result. Choose the id (a–z, 0–9, -) yourself.
3. Write the definition with the write tool into a file in a temporary folder (not into the user's documents), then ` + "`save <file>`" + `. Fix every entry of ` + "`problems_before_live`" + ` and save again.
4. Offer a test run (` + "`test`" + ` with sample values); it runs as its own chat.
5. Switch live only after the user agreed: ` + "`live <id> --note \"what changed\"`" + `. Then it is a card under "Meine Agenten" in the app and the command /<id>. A field's ` + "`id`" + ` and the agent's id stay once live.

Talk to the user in plain words: "freischalten", "ausprobieren", "regelmäßig montags um 7" – never JSON, ids, cron, MCP, version numbers or file paths of this program.

Capabilities: an agent uses exactly the skills, connectors and collections of "Wissen" in its ` + "`capabilities`" + ` – always give all three lists (` + "`schema`" + ` names what this device has). Choose what the task needs; ask the user only when it is unclear. A run does not start when one of them is switched off or missing on the device.

The prompt is the whole task for an unattended agent: nobody answers questions, so it must say what to do when something is missing. Use ` + "`{{field}}`" + ` placeholders for the form values; for a file result tell it to write exactly ` + "`{{output.file}}`" + `.

## Executions

An execution runs any agent (own or of the router) with fixed values: ` + "`{\"agent\": \"local:<id>\" or \"<router-id>\", \"name\": \"…\", \"mode\": \"manual|schedule|event\", \"schedule\": {\"cron\": \"0 7 * * 1-5\", \"tz\": \"Europe/Vienna\"}, \"event\": {\"server\": \"…\", \"event\": \"…\"}, \"values\": {…}}`" + `; for an evaluation optionally ` + "`\"notify\": {\"value\": \"<kpi expression>\", \"label\": \"<kpi label>\", \"op\": \"over|under\", \"limit\": 100}`" + ` (report only then); on a schedule or an event an evaluation reloads like »Neu laden«. Omit ` + "`id`" + ` for a new one, keep it to change one. Never create an opencode automation yourself (no automation_create, no cron): ` + "`exec-save`" + ` makes it and keeps it working. A schedule needs every required field in ` + "`values`" + `. It follows its agent: a new live version is used from the next run. Deleting asks the user first – like ` + "`delete`" + ` and ` + "`offline`" + `.
`

const definitionSchema = `Definition eines eigenen Agenten (JSON):
{
  "id": "brief-kunde",                      // a–z, 0–9, -; höchstens 40; bleibt nach dem ersten Live-Schalten
  "name": "Kundenbrief",
  "description": "Entwirft einen Brief an einen Kunden",
  "icon": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 48 48\">…</svg>",   // optional, bis 20 KB: immer viewBox 0 0 48 48, keine width/height, Motiv mittig mit Rand, als Hintergrund ein rx=\"10\" Quadrat über die ganze Fläche
  "agent": "build",                         // optional: opencode-Agent
  "model": {"id": "epos-5.3", "providerID": "llmrouter", "variant": "high"},   // optional
  "title": "Brief an {{name}}",             // Titel des Chats
  "directory": "~/Documents/Briefe/{{name}}", // optional: Arbeitsordner, in dem der Agent liest und schreibt
  "inputs": [
    {"id": "name", "label": "Name", "type": "text", "required": true, "placeholder": "", "hint": "", "default": ""},
    {"id": "anlass", "label": "Anlass", "type": "select", "options": [{"value": "geb", "label": "Geburtstag"}]},
    {"id": "ort", "label": "Ablage", "type": "folder", "default": "~/Documents/Briefe"}
  ],                                        // type: text | textarea | date | select | file | folder
  "prompt": "Schreibe einen Brief an {{name}} zum Anlass {{anlass.label}} … Speichere ihn als {{output.file}}.",
  "output": {"type": "file", "folder": "{{ort}}", "name": "Brief_{{name}}_{{date}}.docx"},   // oder {"type": "text"}; KI-Applikation: {"type": "board"} mit "board": Seite (Skill brain-ansichten)
  "capabilities": {"skills": ["office-files"], "connectors": [], "knowledge": ["Verträge"]},   // immer alle drei Listen: genau diese Skills, Konnektoren und Sammlungen nutzt ein Lauf, sonst keine (Namen unten)
  "fetch": "import json, os …",             // optional, nur KI-Applikation: Python-Programm, holt die Daten ohne Modell (Skill brain-ansichten)
  "permissions": [{"action": "websearch", "resource": "*", "effect": "allow"}]               // allow | ask | deny
}
Platzhalter: {{feld}}, {{feld|Ersatz}}, {{feld.de}} (Datum TT.MM.JJJJ), {{feld.label}} (Auswahl), {{date}}, {{date.de}},
{{time}}, {{home}}, {{output.file}}, {{output.folder}}, {{output.name}}, {{output.stem}}.
Ein Feld vom Typ file wird dem Auftrag als Datei angehängt. Rückfragen gibt es nicht: der Agent läuft unbeaufsichtigt.`

// shareLocal hands the draft of an own agent to colleagues by name (router /v1/agents/people,
// /v1/agents/shares). A name must match one person: exactly, or as the only one found.
func (e *env) shareLocal(id string, names []string, note string) (map[string]any, error) {
	d, err := e.readLocal()
	if err != nil {
		return nil, err
	}
	l := d.agent(strings.TrimPrefix(id, localPrefix))
	if l == nil {
		return nil, fmt.Errorf("Einen eigenen Agenten „%s“ gibt es nicht", id)
	}
	def := l.Draft
	def.ID, def.Scope, def.Key, def.Draft, def.Version, def.Run = l.ID, "", "", false, 0, agentRunMode{}
	type person struct {
		ID    int64    `json:"id"`
		Name  string   `json:"name"`
		Teams []string `json:"teams"`
	}
	var ids []int64
	var who []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		status, data, err := e.routerCall("GET", "/people", "q="+url.QueryEscape(name), nil)
		if err != nil {
			return nil, fmt.Errorf("Der Router ist gerade nicht erreichbar.")
		}
		if status != 200 {
			return nil, routerError(status, data)
		}
		var found struct {
			People []person `json:"people"`
		}
		json.Unmarshal(data, &found)
		var match []person
		for _, p := range found.People {
			if strings.EqualFold(p.Name, name) {
				match = []person{p}
				break
			}
		}
		if len(match) == 0 {
			match = found.People
		}
		switch len(match) {
		case 0:
			return nil, fmt.Errorf("Niemanden namens „%s“ gefunden", name)
		case 1:
			ids, who = append(ids, match[0].ID), append(who, match[0].Name)
		default:
			var some []string
			for _, p := range match {
				some = append(some, p.Name)
			}
			return nil, fmt.Errorf("„%s“ passt auf mehrere: %s", name, strings.Join(some, ", "))
		}
	}
	body, _ := json.Marshal(map[string]any{"definition": def, "user_ids": ids, "note": strings.TrimSpace(note)})
	status, data, err := e.routerCall("POST", "/shares", "", body)
	if err != nil {
		return nil, fmt.Errorf("Der Router ist gerade nicht erreichbar.")
	}
	if status >= 300 {
		return nil, routerError(status, data)
	}
	return map[string]any{"ok": true, "shared_with": who}, nil
}

// routerError: the router's German error (with its problems), or the status.
func routerError(status int, data []byte) error {
	var res struct {
		Error    any      `json:"error"`
		Problems []string `json:"problems"`
	}
	json.Unmarshal(data, &res)
	if len(res.Problems) > 0 {
		return problemList(res.Problems)
	}
	if msg, ok := res.Error.(string); ok && msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return fmt.Errorf("Der Router antwortet mit %d", status)
}

// printCapNames: what this device has to choose from for an agent's capabilities.
func (e *env) printCapNames() {
	skills, connectors := e.deviceCaps(false)
	var wikis struct {
		Wikis []struct {
			Name string `json:"name"`
		} `json:"wikis"`
	}
	e.wikiJSON(60*time.Second, &wikis, "list")
	names := func(m map[string]deviceCap) string {
		var out []string
		for _, k := range sortedKeys(m) {
			if m[k].Mode != "off" {
				out = append(out, k)
			}
		}
		return strings.Join(out, ", ")
	}
	var colls []string
	for _, w := range wikis.Wikis {
		colls = append(colls, w.Name)
	}
	fmt.Fprintf(e.out, "\nAuf diesem Gerät:\n  Skills: %s\n  Konnektoren: %s\n  Wissen: %s\n", names(skills), names(connectors), strings.Join(colls, ", "))
}

// guardedActions: the rights that decide where an agent may work and what it may change on the
// device. From the command line – that is: from a chat, whose model calls this program – none of
// them may be widened to »allow«: a chat must not loosen its own limits by way of an agent it
// writes. Narrowing (ask, deny) is fine; a rule the user already set in the window stays.
var guardedActions = map[string]bool{"external_directory": true, "edit": true, "bash": true, "shell": true, "execute": true}

const guardedRightsRefusal = "Nicht erlaubt: Rechte für Dateien ändern, Arbeiten außerhalb des Arbeitsordners und Programme ausführen setzt nur der Nutzer selbst in Brain Agent (Eigene Agenten → Was der Agent darf). Speichere den Agenten ohne diese Freigaben und sag dem Nutzer, wo er sie setzen kann."

func (e *env) guardCommandLineRights(def specialAgent) error {
	type rule struct{ Action, Resource, Effect string }
	had := map[rule]bool{}
	if d, err := e.readLocal(); err == nil {
		if l := d.agent(strings.TrimSpace(def.ID)); l != nil {
			for _, set := range []*specialAgent{&l.Draft, l.Live} {
				if set == nil {
					continue
				}
				for _, raw := range set.Permissions {
					var r rule
					if json.Unmarshal(raw, &r) == nil {
						had[r] = true
					}
				}
			}
		}
	}
	for _, raw := range def.Permissions {
		var r rule
		if json.Unmarshal(raw, &r) != nil {
			continue // checkAgent reports it
		}
		if guardedActions[r.Action] && r.Effect == "allow" && !had[r] {
			return errors.New(guardedRightsRefusal)
		}
	}
	return nil
}
