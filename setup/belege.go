package main

// »Belege« under an answer (docs/plan-belege-pruefen.md phase 1): the plugin checks beside the chat
// whether an answer's claims stand in the sources it read (src/belege.js) and keeps one JSON line per
// check in <config>/opencode4brain/belege/<chat>.jsonl, like »Sicherheit« (sicherheit.go). The window
// reads it (GET /api/belege?id=<chat>) and hears of new checks (event "belege"); the chat view draws
// the button »Belege« in the title bar with its popover and a marker under each answer (ui/belege.js, ui/chatview.js). The file goes and comes with its chat like »Sicherheit«:
// into the Brain wastebasket and back, deleted with the chat, by a data protection request, and
// with the daily tidying once opencode no longer has the chat.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const belEvent = "rpc.opencode4brain.belege"

// belMax: the plugin keeps at most this many checks per chat.
const belMax = 200

// belBinName: the chat's file in its wastebasket entry.
const belBinName = "belege.jsonl"

func (e *env) belDir() string           { return filepath.Join(e.configDir(), "opencode4brain", "belege") }
func (e *env) belFile(id string) string { return filepath.Join(e.belDir(), id+".jsonl") }

// belNotice: a finished or running check of an answer, as the window takes it (event "belege").
type belNotice struct {
	SessionID string          `json:"sessionID"`
	Entry     json.RawMessage `json:"entry"`
}

func parseBelegeEvent(data []byte) *belNotice {
	var ev struct {
		Type string    `json:"type"`
		Data belNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != belEvent || ev.Data.SessionID == "" || !json.Valid(ev.Data.Entry) || !bytes.HasPrefix(bytes.TrimSpace(ev.Data.Entry), []byte("{")) {
		return nil
	}
	return &ev.Data
}

// readBelege: the chat's checks, oldest first, at most belMax; lines that are no JSON object are left out.
func (e *env) readBelege(id string) []json.RawMessage {
	out := []json.RawMessage{}
	f, err := os.Open(e.belFile(id))
	if err != nil {
		return out
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 4<<20)
	for scan.Scan() {
		line := bytes.TrimSpace(scan.Bytes())
		if len(line) == 0 || line[0] != '{' || !json.Valid(line) {
			continue
		}
		out = append(out, json.RawMessage(append([]byte(nil), line...)))
	}
	if len(out) > belMax {
		out = out[len(out)-belMax:]
	}
	return out
}

// belPrueferModel: the model of the agent »Prüfer« (»Gründlich prüfen«, src/belege.js), whose prices
// the chat view uses for the estimate before a run.
const belPrueferModel = "llmrouter/lyric-4"

// belegeView answers GET /api/belege?id=<chat>: {entries} oldest first, and the Prüfer's prices
// (US dollars per million tokens, from opencode.json as the manifest wrote them; none: absent).
func (a *appServer) belegeView(id string) (map[string]any, bool) {
	if !chatIDPattern.MatchString(id) {
		return nil, false
	}
	out := map[string]any{"entries": a.base.readBelege(id)}
	if p := a.base.modelPrices(belPrueferModel); p.Input > 0 || p.Output > 0 {
		out["preise"] = map[string]float64{"input": p.Input, "output": p.Output}
	}
	// the Prüfberichte in the chat's folder (only when the chat has checks: no request otherwise)
	if len(out["entries"].([]json.RawMessage)) > 0 {
		var s ocSession
		if a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s) == nil {
			out["berichte"] = belReports(s.dir())
		}
	}
	return out, true
}

// belReportMax: at most this many reports are named, newest first.
const belReportMax = 10

// belReports: the reports of »Gründlich prüfen« in a chat's folder (belege.py bericht writes
// »Prüfbericht <Datum>.md«, »Prüfbericht <Datum> (2).md« …), newest first.
func belReports(dir string) []map[string]string {
	out := []map[string]string{}
	if dir == "" {
		return out
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	type rep struct {
		name string
		at   int64
	}
	var found []rep
	for _, d := range list {
		n := d.Name()
		if d.IsDir() || !strings.HasPrefix(n, "Prüfbericht ") || !strings.HasSuffix(strings.ToLower(n), ".md") {
			continue
		}
		info, err := d.Info()
		if err != nil {
			continue
		}
		found = append(found, rep{n, info.ModTime().UnixNano()})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].at > found[j].at })
	for i, r := range found {
		if i == belReportMax {
			break
		}
		out = append(out, map[string]string{"path": filepath.Join(dir, r.name), "name": strings.TrimSuffix(r.name, ".md")})
	}
	return out
}

// belToBin copies the chat's file into its wastebasket entry (none: nothing to do).
func (e *env) belToBin(id, folder string) error {
	data, err := os.ReadFile(e.belFile(id))
	if err != nil {
		return nil
	}
	return os.WriteFile(filepath.Join(folder, belBinName), data, 0o600)
}

// belFromBin puts the file of a restored chat back where the plugin keeps it.
func (e *env) belFromBin(folder, id string) {
	data, err := os.ReadFile(filepath.Join(folder, belBinName))
	if err != nil || !chatIDPattern.MatchString(id) || os.MkdirAll(e.belDir(), 0o700) != nil {
		return
	}
	_ = os.WriteFile(e.belFile(id), data, 0o600)
}

// belWords: the words of the chat's »Belege« for the data protection search ("" without a file):
// claims and quotes hold the chat's real values.
func (e *env) belWords(id string) string {
	data, err := os.ReadFile(e.belFile(id))
	if err != nil {
		return ""
	}
	return secText(data)
}
