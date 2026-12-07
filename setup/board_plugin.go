package main

// Evaluations (Auswertungen, docs/plan-ansichten.md): an agent with the output type board. Its page
// (the field board) is checked, and the data file of a run is checked against it, by the plugin
// opencode-ansichten – brain-setup has no checks of its own. The plugin installs the skill
// brain-ansichten with scripts/ansichten.py (the checks, »--json«) and ui/board.js, ui/board.css
// (the renderer the window loads, app_server.go). brain-setup never writes that skill.
//
// A run of an evaluation works in its working folder (the definition's directory, else an own
// folder per evaluation under ~/.brain-setup/auswertungen/<key>/arbeit) and writes daten.json there.
// At the end the file is checked against the page; valid data become a state (Stand) in
// ~/.brain-setup/auswertungen/<key>/<time>-<run>.json, of which the newest boardKeep are kept.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// errBoardMissing: the plugin opencode-ansichten (its skill) is not on this machine.
var errBoardMissing = errors.New("Ansichten sind nicht installiert.")

const (
	boardDataFile = "daten.json"
	boardPageFile = ".brain-seite.json" // the page beside the data, for the model's own check
	boardKeep     = 50                  // states kept per evaluation
)

// boardSkillDir: the skill brain-ansichten as the plugin installed it.
func (e *env) boardSkillDir() string {
	return filepath.Join(e.configDir(), "skills", "brain-ansichten")
}

func (e *env) boardScript() string {
	return filepath.Join(e.boardSkillDir(), "scripts", "ansichten.py")
}

// boardInstalled: the checks and the renderer are there.
func (e *env) boardInstalled() bool {
	return exists(e.boardScript()) && exists(filepath.Join(e.boardSkillDir(), "ui", "board.js"))
}

// boardIssue: one problem ansichten.py reports (code, detail, place).
type boardIssue struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
	At     string `json:"at"`
}

func (p boardIssue) String() string {
	s := p.Code
	if p.Detail != "" {
		s += " " + p.Detail
	}
	if p.At != "" {
		s += " (" + p.At + ")"
	}
	return s
}

// boardInfo: what a valid page holds – its datasets with their columns and types, which of them
// bring their rows in the page, the number and kinds of blocks.
type boardInfo struct {
	Datasets map[string]map[string]string `json:"datasets"`
	Inline   []string                     `json:"inline"`
	Blocks   int                          `json:"blocks"`
	Types    []string                     `json:"types"`
}

// boardTimeout: one check; a data file may hold up to 5 MB.
var boardTimeout = 60 * time.Second

// boardCheck checks a page and, with data, the data file of a run against it – through
// »ansichten.py check|check-data … --json«. err: the plugin or a Python is missing, or the check
// could not run; otherwise ok and the problems.
func (e *env) boardCheck(page []byte, data []byte) (bool, []boardIssue, *boardInfo, error) {
	script := e.boardScript()
	if !exists(script) {
		return false, nil, nil, errBoardMissing
	}
	py, err := e.wikiPython()
	if err != nil {
		return false, nil, nil, errBoardMissing
	}
	dir, err := os.MkdirTemp("", "brain-ansicht-")
	if err != nil {
		return false, nil, nil, err
	}
	defer os.RemoveAll(dir)
	pageFile := filepath.Join(dir, "seite.json")
	if err := os.WriteFile(pageFile, page, 0o600); err != nil {
		return false, nil, nil, err
	}
	args := append(append([]string{}, py[1:]...), script, "check", pageFile, "--json")
	if data != nil {
		dataFile := filepath.Join(dir, boardDataFile)
		if err := os.WriteFile(dataFile, data, 0o600); err != nil {
			return false, nil, nil, err
		}
		args = append(append([]string{}, py[1:]...), script, "check-data", pageFile, dataFile, "--json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), boardTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, py[0], args...)
	hideWindow(cmd)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return false, nil, nil, errors.New("Die Prüfung hat zu lange gedauert.")
	}
	var res struct {
		OK       bool         `json:"ok"`
		Error    string       `json:"error"`
		Problems []boardIssue `json:"problems"`
		Info     *boardInfo   `json:"info"`
	}
	if json.Unmarshal(stdout.Bytes(), &res) != nil {
		if runErr == nil {
			runErr = errors.New("keine Antwort")
		}
		return false, nil, nil, fmt.Errorf("Die Prüfung ist fehlgeschlagen: %v", runErr)
	}
	if res.Error != "" {
		return false, nil, nil, fmt.Errorf("Die Prüfung ist fehlgeschlagen: %s", res.Error)
	}
	if res.OK && len(res.Problems) > 0 {
		res.OK = false
	}
	return res.OK, res.Problems, res.Info, nil
}

// boardDataText: a problem of a data file in plain words, without codes.
func boardDataText(p boardIssue) string {
	name := p.Detail
	if i := strings.IndexAny(name, "= "); i > 0 {
		name = name[:i]
	}
	switch p.Code {
	case "missing-dataset":
		return "„" + name + "“ fehlt"
	case "unknown-dataset":
		return "„" + name + "“ gehört nicht dazu"
	case "unknown-column":
		return "Spalte „" + name + "“ gehört nicht dazu"
	case "bad-value":
		return "falscher Wert in „" + name + "“"
	case "too-many-rows":
		return "zu viele Zeilen in „" + name + "“"
	case "too-large":
		return "zu groß"
	case "json-syntax":
		return "nicht lesbar"
	case "pii-placeholder":
		return "geschützter Wert nicht ersetzt"
	}
	return "falscher Aufbau"
}

// boardDataError: the reason of a run whose data do not fit, the first three problems.
func boardDataError(problems []boardIssue) error {
	var parts []string
	for _, p := range problems {
		if t := boardDataText(p); len(parts) < 3 && !contains(parts, t) {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 {
		parts = []string{"falscher Aufbau"}
	}
	return fmt.Errorf("Die Daten passen nicht zur Seite: %s.", strings.Join(parts, "; "))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// boardPageProblems: the checks of a definition with output type board, as lines for the LLM
// (codes, places); nil when the page is fine. err: the plugin is missing.
func (e *env) boardPageProblems(def specialAgent) ([]string, error) {
	if def.Output.Type != "board" || !hasJSON(def.Board) {
		return nil, nil
	}
	ok, problems, _, err := e.boardCheck(def.Board, nil)
	if err != nil {
		return nil, err
	}
	if ok {
		return nil, nil
	}
	out := []string{}
	for _, p := range problems {
		out = append(out, p.String())
	}
	return out, nil
}

// checkAgent: checkDefinition and, for an evaluation, its page through the plugin.
func (e *env) checkAgent(def specialAgent) []string {
	problems := checkDefinition(def)
	if def.Output.Type != "board" || !hasJSON(def.Board) {
		return problems
	}
	bad, err := e.boardPageProblems(def)
	switch {
	case err != nil:
		problems = append(problems, err.Error())
	case len(bad) > 0:
		problems = append(problems, "Die Seite der KI-Applikation ist fehlerhaft.")
	}
	return problems
}

func hasJSON(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null"
}

// ---- where an evaluation keeps its things --------------------------------------------------

// boardFolder: the folder of an evaluation under ~/.brain-setup/auswertungen; the key local:x
// becomes local_x (ids have no »_«, so no router id is the same).
func (e *env) boardFolder(key string) string {
	name := strings.Replace(key, localPrefix, "local_", 1)
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, name)
	return filepath.Join(e.base, "auswertungen", name)
}

// boardState: one state of an evaluation – the data of one run.
type boardState struct {
	Agent   string          `json:"agent"`
	Run     string          `json:"run"`
	Version int             `json:"version,omitempty"`
	Draft   bool            `json:"draft,omitempty"`
	At      time.Time       `json:"at"`
	Data    json.RawMessage `json:"data,omitempty"`
	ID      string          `json:"id,omitempty"` // only in the app's list: the file's name
}

// boardStates: the states of an evaluation, newest first, without their data.
func (e *env) boardStates(key string) []boardState {
	dir := e.boardFolder(key)
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, x := range entries {
		// States are named by their time; holen.json, gemeldet.json … beside them are not states.
		if n := x.Name(); !x.IsDir() && strings.HasSuffix(n, ".json") && n[0] >= '0' && n[0] <= '9' {
			names = append(names, x.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	out := []boardState{}
	for _, n := range names {
		var s boardState
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || json.Unmarshal(data, &s) != nil {
			continue
		}
		s.Data, s.ID = nil, strings.TrimSuffix(n, ".json")
		out = append(out, s)
	}
	return out
}

// boardStateFile reads one state with its data; id as in boardStates.
func (e *env) boardStateFile(key, id string) (*boardState, error) {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, ".") {
		return nil, errors.New("Diesen Stand gibt es nicht mehr.")
	}
	data, err := os.ReadFile(filepath.Join(e.boardFolder(key), id+".json"))
	if err != nil {
		return nil, errors.New("Diesen Stand gibt es nicht mehr.")
	}
	var s boardState
	if json.Unmarshal(data, &s) != nil {
		return nil, errors.New("Diesen Stand gibt es nicht mehr.")
	}
	s.ID = id
	return &s, nil
}

// saveBoardState keeps the data of a run as a new state; the oldest beyond boardKeep go.
func (e *env) saveBoardState(run agentRun, data []byte) error {
	dir := e.boardFolder(run.Agent)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	at := e.now()
	s := boardState{Agent: run.Agent, Run: run.ID, Version: run.Version, Draft: run.Draft, At: at, Data: json.RawMessage(data)}
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	name := at.Format("20060102-150405") + "-" + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, run.ID) + ".json"
	if err := writeAtomic(filepath.Join(dir, name), text, 0o600); err != nil {
		return err
	}
	all := e.boardStates(run.Agent)
	for _, old := range all[min(len(all), boardKeep):] {
		os.Remove(filepath.Join(dir, old.ID+".json"))
	}
	return nil
}

// ---- a run ------------------------------------------------------------------------------------

// boardPrompt: what the task of an evaluation gets at its end – where the data go and in which
// form. Short and technical: it is read by the model only.
func boardPrompt(info *boardInfo, dataFile, check string) string {
	inline := map[string]bool{}
	for _, n := range info.Inline {
		inline[n] = true
	}
	var sets []string
	names := make([]string, 0, len(info.Datasets))
	for n := range info.Datasets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if inline[n] {
			continue
		}
		cols := make([]string, 0, len(info.Datasets[n]))
		for c := range info.Datasets[n] {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		parts := make([]string, len(cols))
		for i, c := range cols {
			parts[i] = c + " (" + info.Datasets[n][c] + ")"
		}
		sets = append(sets, "- "+n+": "+strings.Join(parts, ", "))
	}
	text := "\n\n---\nErgebnis: Schreibe die Daten als JSON in die Datei " + dataFile + " – " +
		`{"<datensatz>": [{"<spalte>": wert}, …]}` + " mit diesen Datensätzen und Spalten (Typ):\n" + strings.Join(sets, "\n") +
		"\nmoney, number, percent als Zahl (percent 12.5 = 12,5 %), date JJJJ-MM-TT, month JJJJ-MM, datetime JJJJ-MM-TTThh:mm, bool true/false, tone ok|warn|bad, leer: null. Nur diese Datei zählt; eine Antwort im Chat ist nicht nötig."
	if check != "" {
		text += "\nPrüfe die Datei vor dem Ende mit `" + check + "` und behebe jeden gemeldeten Fehler."
	}
	return text
}

// prepareBoardRun: before the session of an evaluation starts – the page is checked, written beside
// the data file for the model's own check, and the task gets its end. Returns the prompt's end.
func (e *env) prepareBoardRun(def specialAgent, dir string) (string, error) {
	if !hasJSON(def.Board) {
		return "", errors.New("Die Seite der KI-Applikation fehlt.")
	}
	ok, _, info, err := e.boardCheck(def.Board, nil)
	if err != nil {
		return "", err
	}
	if !ok || info == nil {
		return "", errors.New("Die Seite der KI-Applikation ist fehlerhaft.")
	}
	if err := os.WriteFile(filepath.Join(dir, boardPageFile), def.Board, 0o600); err != nil {
		return "", err
	}
	check := ""
	if py, err := e.wikiPython(); err == nil {
		var words []string
		for _, w := range append(append([]string{}, py...), e.boardScript()) {
			words = append(words, `"`+w+`"`)
		}
		check = strings.Join(words, " ") + " check-data " + boardPageFile + " " + boardDataFile
	}
	return boardPrompt(info, filepath.Join(dir, boardDataFile), check), nil
}

// finishBoardRun: at the end of a run of an evaluation, its data file checked against the page and
// kept as a state. The error is the run's reason for the user.
func (e *env) finishBoardRun(run agentRun) error {
	_, err := e.finishBoardRunReport(run)
	return err
}

// finishBoardRunReport: finishBoardRun, and the report of »Nur melden, wenn« ("" if none).
func (e *env) finishBoardRunReport(run agentRun) (string, error) {
	page, err := os.ReadFile(filepath.Join(run.Directory, boardPageFile))
	if err != nil {
		return "", errors.New("Die Seite der KI-Applikation fehlt.")
	}
	file := filepath.Join(run.Directory, boardDataFile)
	info, err := os.Stat(file)
	if err != nil || info.ModTime().Before(run.Started.Add(-2*time.Second)) {
		return "", errors.New("Die Daten fehlen.")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", errors.New("Die Daten fehlen.")
	}
	ok, problems, _, err := e.boardCheck(page, data)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", boardDataError(problems)
	}
	if err := e.saveBoardState(run, data); err != nil {
		return "", fmt.Errorf("Die Daten ließen sich nicht ablegen: %v", err)
	}
	os.Remove(filepath.Join(run.Directory, boardPageFile))
	return e.boardReport(run, page, data), nil
}

// ---- knowledge of a run -----------------------------------------------------------------------

// agentKnowledge: which collections of »Wissen« a run sees (contract v2.1): only these (default),
// or these besides the user's preset.
type agentKnowledge struct {
	Collections []string `json:"collections"`
	Only        bool     `json:"only"`
}

func (k *agentKnowledge) UnmarshalJSON(data []byte) error {
	var raw struct {
		Collections []string `json:"collections"`
		Only        *bool    `json:"only"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	k.Collections, k.Only = raw.Collections, raw.Only == nil || *raw.Only
	if k.Collections == nil {
		k.Collections = []string{}
	}
	return nil
}

// knowledgeMissing: the first chosen collection this user does not have (wiki.py list); "" if all are there.
func (e *env) knowledgeMissing(k *agentKnowledge) string {
	if k == nil || len(k.Collections) == 0 {
		return ""
	}
	var list struct {
		Wikis []struct {
			Name   string `json:"name"`
			Exists *bool  `json:"exists"`
		} `json:"wikis"`
	}
	if e.wikiJSON(60*time.Second, &list, "list") != nil {
		return k.Collections[0]
	}
	have := map[string]bool{}
	for _, w := range list.Wikis {
		have[w.Name] = w.Exists == nil || *w.Exists
	}
	for _, c := range k.Collections {
		if !have[nfcName(c)] {
			return c
		}
	}
	return ""
}

// setKnowledge sets the collections of a run's session (wiki.py chat): back to the preset, the
// chosen ones on, and with »only« every other one that is on off.
func (e *env) setKnowledge(session, dir string, k *agentKnowledge) error {
	if k == nil {
		return nil
	}
	type chatState struct {
		Collections []struct {
			Name      string `json:"name"`
			On        bool   `json:"on"`
			Reachable bool   `json:"reachable"`
		} `json:"collections"`
	}
	base := []string{"chat", "--session", session, "--dir", dir}
	var state chatState
	if err := e.wikiJSON(30*time.Second, &state, append(base, "--reset")...); err != nil {
		if len(k.Collections) == 0 {
			return nil // no Wissen on this machine, and nothing chosen
		}
		return fmt.Errorf("Sammlung „%s“ ist nicht verfügbar.", k.Collections[0])
	}
	chosen := map[string]bool{}
	for _, c := range k.Collections {
		name := nfcName(c)
		chosen[name] = true
		found := false
		for _, x := range state.Collections {
			if x.Name == name {
				found = x.Reachable
			}
		}
		if !found {
			return fmt.Errorf("Sammlung „%s“ ist nicht verfügbar.", c)
		}
		var after chatState
		if err := e.wikiJSON(30*time.Second, &after, append(base, "--set", name, "--on")...); err != nil {
			return fmt.Errorf("Sammlung „%s“ ist nicht verfügbar.", c)
		}
	}
	if !k.Only {
		return nil
	}
	for _, x := range state.Collections {
		if x.On && !chosen[x.Name] {
			var after any
			if err := e.wikiJSON(30*time.Second, &after, append(base, "--set", x.Name, "--off")...); err != nil {
				return err
			}
		}
	}
	return nil
}
