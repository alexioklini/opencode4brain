package main

// Sharing evaluations (step 4.6b, docs/plan-ansichten.md »Teilen«):
//
//   - Before an evaluation goes to the router for a team or for everyone (handed in, approved,
//     switched on by a steward), this device checks it: the page through the plugin, and that no
//     chosen collection of »Wissen« is private to the one who checks (wiki.py list: scope private).
//   - The review shows the page with the data of the steward's newest try (board/review).
//   - Central evaluations: a runner keeps the data of each run as the run's file daten.json
//     (runner.go); the device lists the central runs (GET /v1/agents/central/runs), fetches the data
//     of the newest ones through the router (…/file) and keeps them as states of the key
//     central:<id> (folder auswertungen/central_<id>). Such an evaluation shows under »Zentral«
//     instead of its team or global tile. Nothing of a state goes to the router.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const centralBoardPrefix = "central:"

// ---- the checks before sharing --------------------------------------------------------------

var (
	shareApprovePath = regexp.MustCompile(`^/manage/submissions/(\d+)/approve$`)
	sharePublishPath = regexp.MustCompile(`^/manage/agents/([a-z0-9-]{1,40})/publish$`)
)

// shareProblems: the problems of an evaluation that is about to be shared by this router call;
// nil for every other call. Handing in checks the definition sent; approving and switching on
// fetch the definition from the router first (a failure there is left to the router's answer).
func (e *env) shareProblems(method, path string, body []byte) []string {
	if method != "POST" {
		return nil
	}
	var def specialAgent
	approve := false
	switch {
	case path == "/submissions":
		var sub struct {
			Definition specialAgent `json:"definition"`
		}
		if json.Unmarshal(body, &sub) != nil {
			return nil
		}
		def = sub.Definition
	case shareApprovePath.MatchString(path):
		id, _ := strconv.Atoi(shareApprovePath.FindStringSubmatch(path)[1])
		status, data, err := e.routerCall("GET", "/manage", "", nil)
		if err != nil || status != 200 {
			return nil
		}
		var manage struct {
			Submissions []struct {
				ID         int          `json:"id"`
				Definition specialAgent `json:"definition"`
			} `json:"submissions"`
		}
		json.Unmarshal(data, &manage)
		for _, s := range manage.Submissions {
			if s.ID == id {
				def = s.Definition
			}
		}
		approve = true
	case sharePublishPath.MatchString(path):
		status, data, err := e.routerCall("GET", "/manage/agents/"+sharePublishPath.FindStringSubmatch(path)[1], "", nil)
		if err != nil || status != 200 {
			return nil
		}
		var agent struct {
			Draft specialAgent `json:"draft"`
		}
		json.Unmarshal(data, &agent)
		def = agent.Draft
		approve = true
	default:
		return nil
	}
	return e.boardShareProblems(def, approve)
}

// boardShareProblems: an evaluation for a team or for everyone – its page must be valid, and every
// chosen collection seen by the others: a private one is refused. Handing in also refuses one the
// author does not have; approving does not (a steward need not have every team's collections).
func (e *env) boardShareProblems(def specialAgent, approve bool) []string {
	if def.Output.Type != "board" {
		return nil
	}
	var out []string
	if !hasJSON(def.Board) {
		out = append(out, "Die Seite der KI-Applikation fehlt.")
	} else if ok, _, _, err := e.boardCheck(def.Board, nil); err != nil {
		out = append(out, err.Error())
	} else if !ok {
		out = append(out, "Die Seite der KI-Applikation ist fehlerhaft.")
	}
	// the collections of the page's own knowledge and of its capabilities (contract 2.2): a private
	// one in either is seen by nobody else
	var chosen []string
	if def.Knowledge != nil {
		chosen = append(chosen, def.Knowledge.Collections...)
	}
	if def.Capabilities != nil {
		for _, c := range def.Capabilities.Knowledge {
			if !slices.Contains(chosen, c) {
				chosen = append(chosen, c)
			}
		}
	}
	if len(chosen) == 0 {
		return out
	}
	var list struct {
		Wikis []struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"wikis"`
	}
	if e.wikiJSON(60*time.Second, &list, "list") != nil {
		if !approve {
			out = append(out, fmt.Sprintf("Die Sammlung „%s“ ist nicht verfügbar.", chosen[0]))
		}
		return out
	}
	scope := map[string]string{}
	for _, w := range list.Wikis {
		scope[w.Name] = w.Scope
		if w.Scope == "" {
			scope[w.Name] = "private"
		}
	}
	for _, c := range chosen {
		s, ok := scope[nfcName(c)]
		switch {
		case !ok && !approve:
			out = append(out, fmt.Sprintf("Die Sammlung „%s“ ist nicht verfügbar.", c))
		case ok && s == "private":
			out = append(out, fmt.Sprintf("Die Sammlung „%s“ sehen andere nicht.", c))
		}
	}
	return out
}

// ---- the review: the page with the data of the newest try --------------------------------------

var reviewID = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// boardReview: the data of the newest try of an evaluation that is handed in (local/try keeps them
// under the agent's id, as a test); nil when it was not tried here.
func (e *env) boardReview(id string) (json.RawMessage, error) {
	if !reviewID.MatchString(id) {
		return nil, errors.New("unbekannt")
	}
	for _, s := range e.boardStates(id) {
		if !s.Draft {
			continue
		}
		full, err := e.boardStateFile(id, s.ID)
		if err != nil {
			return nil, nil
		}
		return full.Data, nil
	}
	return nil, nil
}

// ---- central evaluations on the device ----------------------------------------------------------

// centralBoardRun: a central run as the router lists it.
type centralBoardRun struct {
	ID       int    `json:"id"`
	AgentID  string `json:"agent_id"`
	Version  int    `json:"version,omitempty"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
	Started  string `json:"started,omitempty"`
	Finished string `json:"finished,omitempty"`
	HasFile  bool   `json:"has_file,omitempty"`
	FileName string `json:"file_name,omitempty"`
}

// centralBoardIndex (auswertungen/zentral.json): per evaluation its central runs, newest first,
// and the runs whose data did not fit the page (not fetched again).
type centralBoardIndex struct {
	At   time.Time                    `json:"at"`
	Runs map[string][]centralBoardRun `json:"runs"`
	Bad  map[string]string            `json:"bad,omitempty"`
}

// centralFetchMax: how many data files one refresh fetches per evaluation.
const centralFetchMax = 10

var centralBoardMu sync.Mutex

func (e *env) centralIndexFile() string { return filepath.Join(e.base, "auswertungen", "zentral.json") }

func (e *env) readCentralIndex() *centralBoardIndex {
	idx := &centralBoardIndex{Runs: map[string][]centralBoardRun{}, Bad: map[string]string{}}
	if data, err := os.ReadFile(e.centralIndexFile()); err == nil {
		json.Unmarshal(data, idx)
	}
	if idx.Runs == nil {
		idx.Runs = map[string][]centralBoardRun{}
	}
	if idx.Bad == nil {
		idx.Bad = map[string]string{}
	}
	return idx
}

// routerBoards: the evaluations of the router this user has, by id.
func (e *env) routerBoards() map[string]specialAgent {
	out := map[string]specialAgent{}
	for _, d := range e.boardAgents() {
		if d.Scope != localScope {
			out[d.ID] = d
		}
	}
	return out
}

func centralStateName(r centralBoardRun, at time.Time) string {
	return at.Local().Format("20060102-150405") + "-z" + strconv.Itoa(r.ID)
}

func runTime(r centralBoardRun) time.Time {
	for _, s := range []string{r.Finished, r.Started} {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// syncCentralBoards: the central runs from the router, and the data of the newest finished runs
// of each central evaluation as states. changed: something the window shows is new.
func (e *env) syncCentralBoards() (bool, error) {
	centralBoardMu.Lock()
	defer centralBoardMu.Unlock()
	status, data, err := e.routerCall("GET", "/central/runs", "limit=200", nil)
	if err != nil {
		return false, errors.New("Der Router ist gerade nicht erreichbar.")
	}
	if status != 200 {
		return false, errors.New(shortBody(data))
	}
	var got struct {
		Runs []centralBoardRun `json:"runs"`
	}
	if json.Unmarshal(data, &got) != nil {
		return false, errors.New("Der Router ist gerade nicht erreichbar.")
	}
	boards := e.routerBoards()
	old := e.readCentralIndex()
	idx := &centralBoardIndex{At: e.now(), Runs: map[string][]centralBoardRun{}, Bad: old.Bad}
	for _, r := range got.Runs {
		if _, ok := boards[r.AgentID]; ok && len(idx.Runs[r.AgentID]) < 200 {
			idx.Runs[r.AgentID] = append(idx.Runs[r.AgentID], r)
		}
	}
	changed := false
	for id, runs := range idx.Runs {
		sort.SliceStable(runs, func(i, j int) bool { return runs[i].ID > runs[j].ID })
		key := centralBoardPrefix + id
		have := map[string]bool{}
		for _, s := range e.boardStates(key) {
			have[s.ID[strings.LastIndex(s.ID, "-")+1:]] = true
		}
		fetched := 0
		for _, r := range runs {
			name := "z" + strconv.Itoa(r.ID)
			if r.State != "done" || !r.HasFile || r.FileName != boardDataFile || have[name] || idx.Bad[strconv.Itoa(r.ID)] != "" {
				continue
			}
			if fetched >= centralFetchMax || fetched >= boardKeep {
				break
			}
			fetched++
			if err := e.fetchCentralState(boards[id], key, r); err != nil {
				idx.Bad[strconv.Itoa(r.ID)] = err.Error()
			}
			changed = true
		}
		all := e.boardStates(key)
		for _, s := range all[min(len(all), boardKeep):] {
			os.Remove(filepath.Join(e.boardFolder(key), s.ID+".json"))
		}
	}
	before, _ := json.Marshal(old.Runs)
	after, _ := json.Marshal(idx.Runs)
	if string(before) != string(after) {
		changed = true
	}
	text, _ := json.Marshal(idx)
	os.MkdirAll(filepath.Dir(e.centralIndexFile()), 0o700)
	if err := writeAtomic(e.centralIndexFile(), text, 0o600); err != nil {
		return changed, err
	}
	return changed, nil
}

// fetchCentralState: the data of one central run through the router, checked against the page and
// kept as a state. An error is the reason the data are not shown.
func (e *env) fetchCentralState(def specialAgent, key string, r centralBoardRun) error {
	res, status, err := e.centralFileResponse(strconv.Itoa(r.ID))
	if err != nil {
		if status == 502 || status == 503 {
			return nil // not reachable now: tried again next time
		}
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 5<<20+1))
	if err != nil {
		return nil
	}
	if len(data) > 5<<20 {
		return errors.New("Die Daten sind zu groß.")
	}
	ok, problems, _, err := e.boardCheck(def.Board, data)
	if err != nil {
		return nil // no plugin here: tried again once it is there
	}
	if !ok {
		return boardDataError(problems)
	}
	at := runTime(r)
	if at.IsZero() {
		at = e.now()
	}
	s := boardState{Agent: key, Run: "zentral-" + strconv.Itoa(r.ID), Version: r.Version, At: at, Data: json.RawMessage(data)}
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := e.boardFolder(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	return writeAtomic(filepath.Join(dir, centralStateName(r, at)+".json"), text, 0o600)
}

// centralBoardInfo: whether a central evaluation runs now, and why its newest run brought nothing.
func (e *env) centralBoardInfo(idx *centralBoardIndex, id string, newest *time.Time) (running bool, errText string, errAt *time.Time) {
	runs := idx.Runs[id]
	if len(runs) == 0 {
		return false, "", nil
	}
	r := runs[0]
	running = r.State == "queued" || r.State == "running"
	at := runTime(r)
	later := newest == nil || at.After(*newest)
	switch {
	case r.State == "failed" && later:
		errText = r.Error
		if errText == "" {
			errText = "Fehlgeschlagen."
		}
	case r.State == "done" && idx.Bad[strconv.Itoa(r.ID)] != "":
		errText = idx.Bad[strconv.Itoa(r.ID)]
	}
	if errText != "" {
		errAt = &at
	}
	return running, errText, errAt
}

// centralBoardCards: the tiles with the central evaluations in place of their team or global tile.
func (a *appServer) centralBoardCards(cards []boardCard) []boardCard {
	e := a.base
	idx := e.readCentralIndex()
	if len(idx.Runs) == 0 {
		return cards
	}
	boards := e.routerBoards()
	out := []boardCard{}
	for _, c := range cards {
		if _, central := idx.Runs[c.Key]; !central || c.Scope == localScope {
			out = append(out, c)
		}
	}
	ids := make([]string, 0, len(idx.Runs))
	for id := range idx.Runs {
		if _, ok := boards[id]; ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		d := boards[id]
		key := centralBoardPrefix + id
		c := boardCard{Key: key, Name: d.Name, Description: d.Description, Icon: d.Icon, Scope: "central", Category: d.Category}
		if states := e.boardStates(key); len(states) > 0 {
			c.At = &states[0].At
		}
		c.Running, c.Error, c.ErrorAt = e.centralBoardInfo(idx, id, c.At)
		out = append(out, c)
	}
	return out
}

// centralBoardView: one central evaluation as boardView answers for the others; id: the agent's
// id at the router (for »Neu laden« of a steward).
func (a *appServer) centralBoardView(key, stateID string) (map[string]any, error) {
	e := a.base
	id := strings.TrimPrefix(key, centralBoardPrefix)
	def, ok := e.routerBoards()[id]
	if !ok {
		return nil, errors.New("Diese KI-Applikation gibt es nicht mehr.")
	}
	def.Key = key
	list := e.boardStates(key)
	out := map[string]any{"agent": def, "states": list, "installed": e.boardInstalled(), "central": true}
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
	var newest *time.Time
	if len(list) > 0 {
		newest = &list[0].At
	}
	if pick >= 0 {
		if s, err := e.boardStateFile(key, list[pick].ID); err == nil {
			out["state"] = s
		}
		if pick+1 < len(list) {
			if s, err := e.boardStateFile(key, list[pick+1].ID); err == nil {
				out["previous"] = s.Data
			}
		}
	}
	running, errText, errAt := e.centralBoardInfo(e.readCentralIndex(), id, newest)
	out["running"] = running
	if errText != "" {
		out["error"], out["error_at"] = errText, errAt
	}
	return out, nil
}

// ---- the window's routes -----------------------------------------------------------------------

// boardShareGet answers GET board/review?id=… (the data of the newest try); false: not its path.
func (a *appServer) boardShareGet(w http.ResponseWriter, path string, q url.Values) bool {
	if path != "board/review" {
		return false
	}
	data, err := a.base.boardReview(q.Get("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return true
	}
	answer(w, 200, map[string]any{"data": data})
	return true
}

// centralBoardSync answers POST board/central/sync: the newest central data.
func (a *appServer) centralBoardSync(w http.ResponseWriter) {
	changed, err := a.base.syncCentralBoards()
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"changed": changed})
}
