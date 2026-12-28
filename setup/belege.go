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
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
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

// belSource: a file the chat read, as the check of its answers noted it (`quellen`, and the place of a
// quote) – what a click on a citation may show (chat_vorschau.go). Any other path: false.
func (e *env) belSource(session, path string) (string, os.FileInfo, bool) {
	if !chatIDSafe.MatchString(session) || path == "" || !filepath.IsAbs(filepath.FromSlash(path)) {
		return "", nil, false
	}
	key := func(p string) string {
		p = filepath.Clean(filepath.FromSlash(p))
		if runtime.GOOS != "linux" {
			p = strings.ToLower(p)
		}
		return p
	}
	want := key(path)
	for _, line := range e.readBelege(session) {
		var one struct {
			Quellen  []string `json:"quellen"`
			Aussagen []struct {
				Zitate []struct {
					Path string `json:"path"`
				} `json:"zitate"`
			} `json:"aussagen"`
		}
		if json.Unmarshal(line, &one) != nil {
			continue
		}
		read := one.Quellen
		for _, a := range one.Aussagen {
			for _, z := range a.Zitate {
				read = append(read, z.Path)
			}
		}
		for _, p := range read {
			if p == "" || !filepath.IsAbs(filepath.FromSlash(p)) || key(p) != want {
				continue
			}
			file := filepath.Clean(filepath.FromSlash(p))
			info, err := os.Lstat(file)
			if err != nil || !info.Mode().IsRegular() {
				return "", nil, false
			}
			return file, info, true
		}
	}
	return "", nil, false
}

// belPrueferModel: the model of the agent »Prüfer« (»Gründlich prüfen«, src/belege.js), whose prices
// the chat view uses for the estimate before a run.
const belPrueferModel = "llmrouter/lyric-4"

// belPrueferNow: the Prüfer's model as the plugin wrote it into its agent file (the router sets it per
// API key since 0.1.342); belPrueferModel when the file names none.
func (e *env) belPrueferNow() string {
	b, err := os.ReadFile(filepath.Join(e.configDir(), "agents", "pruefer.md"))
	if err != nil {
		return belPrueferModel
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "model:"); ok {
			if v = strings.TrimSpace(v); strings.HasPrefix(v, "llmrouter/") {
				return v
			}
		}
	}
	return belPrueferModel
}

// belegeView answers GET /api/belege?id=<chat>: {entries} oldest first, and the Prüfer's prices
// (US dollars per million tokens, from opencode.json as the manifest wrote them; none: absent).
func (a *appServer) belegeView(id string) (map[string]any, bool) {
	if !chatIDPattern.MatchString(id) {
		return nil, false
	}
	out := map[string]any{"entries": a.base.readBelege(id)}
	if p := a.base.modelPrices(a.base.belPrueferNow()); p.Input > 0 || p.Output > 0 {
		out["preise"] = map[string]float64{"input": p.Input, "output": p.Output}
	}
	// the Prüfberichte in the chat's folder (only when the chat has checks: no request otherwise)
	// (also without checks: under »Bei Recherchen« the Prüfer's answer itself may stay unchecked)
	{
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
	type rep struct {
		path, name string
		at         int64
	}
	var found []rep
	// the chat's folder and its results folder: the Prüfer may put the report into either (win-test,
	// Beta 270: no »Prüfberichte« in the popover)
	for _, where := range []string{dir, filepath.Join(dir, "Ergebnisse")} {
		list, err := os.ReadDir(where)
		if err != nil {
			continue
		}
		for _, d := range list {
			n := d.Name()
			if d.IsDir() || !strings.HasPrefix(n, "Prüfbericht ") || !strings.HasSuffix(strings.ToLower(n), ".md") {
				continue
			}
			info, err := d.Info()
			if err != nil {
				continue
			}
			found = append(found, rep{filepath.Join(where, n), n, info.ModTime().UnixNano()})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].at > found[j].at })
	for i, r := range found {
		if i == belReportMax {
			break
		}
		out = append(out, map[string]string{"path": r.path, "name": strings.TrimSuffix(r.name, ".md"), "at": strconv.FormatInt(r.at/1e6, 10)})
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

// ---- »Als Tabelle speichern« ------------------------------------------------------------------------

// belQuote: a source's words as an entry holds them (src/belege.js).
type belQuote struct {
	Text    string `json:"text"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Page    int    `json:"page"`
	Sheet   string `json:"sheet"`
	Line    int    `json:"line"`
	Kontext string `json:"kontext"`
	Status  string `json:"status"`
	Ort     string `json:"ort"`
	Adresse string `json:"adresse"`
	Stand   string `json:"stand"`
}

type belClaim struct {
	Text   string     `json:"text"`
	Status string     `json:"status"`
	Quote  *belQuote  `json:"quote"`
	Auch   *belQuote  `json:"auch"`
	Zitate []belQuote `json:"zitate"` // the sources the answer names behind it (src/belege.js)
	Datei  string     `json:"datei"`
	Stelle string     `json:"stelle"`
}

type belEntry struct {
	Kind       string     `json:"kind"`
	At         string     `json:"at"`
	MessageID  string     `json:"messageID"`
	Status     string     `json:"status"`
	Quellenlos bool       `json:"quellenlos"`
	Art        string     `json:"art"`
	Aussagen   []belClaim `json:"aussagen"`
	Dateien    []struct {
		File    string `json:"file"`
		Status  string `json:"status"`
		Befunde []struct {
			Text  string `json:"text"`
			Where string `json:"where"`
		} `json:"befunde"`
	} `json:"dateien"`
}

// belPlace: »S. 3«, »Blatt Q1«, »Zeile 12« as the popover says it.
func belPlace(q *belQuote) string {
	if q == nil {
		return ""
	}
	parts := []string{}
	if q.Page > 0 {
		parts = append(parts, "S. "+strconv.Itoa(q.Page))
	}
	if q.Sheet != "" {
		parts = append(parts, "Blatt "+q.Sheet)
	}
	if q.Line > 0 && q.Page == 0 {
		parts = append(parts, "Zeile "+strconv.Itoa(q.Line))
	}
	return strings.Join(parts, ", ")
}

func belSourceName(q *belQuote) string {
	if q == nil {
		return ""
	}
	if q.Name != "" {
		return q.Name
	}
	return filepath.Base(q.Path)
}

var belStatusWords = map[string]string{"belegt": "belegt", "ohne": "ohne Beleg", "widerspruch": "Widerspruch", "offen": "nicht geprüft", "zitiert": "mit Quelle", "ungelesen": "Quelle nicht gelesen"}

// belTable: the chat's checks as one table – the newest check per answer, in the order of the answers;
// the values as the popover shows them (the plugin turned placeholders back before writing them).
func belTable(lines []json.RawMessage, loc *time.Location) excelTable {
	t := excelTable{Name: "Belege", Head: []string{"Antwort", "Zeit", "Aussage", "Status", "Zitat", "Quelle", "Fundstelle (S./Zeile)", "auch", "Hinweis"}}
	by := map[string]belEntry{}
	order := []string{}
	for _, raw := range lines {
		var e belEntry
		if json.Unmarshal(raw, &e) != nil || e.Kind != "pruefung" || e.MessageID == "" {
			continue
		}
		old, seen := by[e.MessageID]
		if !seen {
			order = append(order, e.MessageID)
		}
		if !seen || old.At <= e.At {
			by[e.MessageID] = e
		}
	}
	cell := func(s string) excelCell { return excelCell{T: s} }
	for n, id := range order {
		e := by[id]
		answer := "Antwort " + strconv.Itoa(n+1)
		at := ""
		if when, err := time.Parse(time.RFC3339Nano, e.At); err == nil {
			at = when.In(loc).Format("02.01.2006, 15:04")
		}
		if e.Status == "nicht-geprueft" {
			t.Rows = append(t.Rows, []excelCell{cell(answer), cell(at), cell(""), cell("nicht geprüft"), cell(""), cell(""), cell(""), cell(""), cell("")})
			continue
		}
		for _, c := range e.Aussagen {
			status := belStatusWords[c.Status]
			if status == "" {
				status = c.Status
			}
			if e.Quellenlos && c.Status == "ohne" {
				status = "ohne Quelle"
			}
			if e.Art == "zitate" && c.Status == "ohne" {
				status = "ohne Quellenangabe"
			}
			quote, source, place, also, note := "", "", "", "", []string{}
			if c.Quote == nil {
				for i := range c.Zitate {
					z := &c.Zitate[i]
					name, where := belSourceName(z), z.Ort
					if name == "" || name == "." {
						name = z.Adresse
					}
					if z.Page > 0 {
						where = belPlace(&belQuote{Page: z.Page})
					}
					if i == 0 {
						quote, source, place = z.Text, name, where
						if z.Adresse != "" {
							note = append(note, z.Adresse)
						}
						continue
					}
					if where != "" {
						name += ", " + where
					}
					note = append(note, "auch: "+name)
				}
			}
			if c.Quote != nil {
				quote, source, place = c.Quote.Text, belSourceName(c.Quote), belPlace(c.Quote)
				if c.Quote.Kontext != "" {
					note = append(note, c.Quote.Kontext)
				}
			}
			if c.Auch != nil && c.Auch.Text != "" {
				lead := "Anders in: "
				if c.Auch.Status == "belegt" {
					lead = "So steht es in: "
				}
				also = lead + "„" + c.Auch.Text + "“ – " + belSourceName(c.Auch)
				if p := belPlace(c.Auch); p != "" {
					also += ", " + p
				}
			}
			if c.Datei != "" {
				w := "in " + filepath.Base(c.Datei)
				if c.Stelle != "" {
					w += ", " + c.Stelle
				}
				note = append(note, w)
			}
			t.Rows = append(t.Rows, []excelCell{cell(answer), cell(at), cell(c.Text), cell(status), cell(quote), cell(source), cell(place), cell(also), cell(strings.Join(note, "; "))})
		}
		for _, f := range e.Dateien {
			for _, b := range f.Befunde {
				t.Rows = append(t.Rows, []excelCell{cell(answer), cell(at), cell(b.Text), cell("Befund in Datei"), cell(""), cell(filepath.Base(f.File)), cell(b.Where), cell(""), cell("")})
			}
		}
	}
	return t
}

// belegeExport answers POST /api/belege/export {id}: the chat's checks as »Belege <Chat-Titel>
// <Datum>.xlsx« in the chat's folder (Downloads without one) → {path, name}.
func (a *appServer) belegeExport(id string) (map[string]string, int, string) {
	if !chatIDPattern.MatchString(id) {
		return nil, 400, "unbekannt"
	}
	lines := a.base.readBelege(id)
	table := belTable(lines, time.Local)
	if len(table.Rows) == 0 {
		return nil, 400, "In diesem Chat wurde noch nichts geprüft."
	}
	var s ocSession
	_ = a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s)
	dir := s.dir()
	if dir == "" {
		dir = filepath.Join(a.base.home, "Downloads")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, 500, "Der Ordner des Chats ist nicht erreichbar."
	}
	title := "Belege"
	if t := strings.TrimSpace(s.Title); t != "" {
		title += " " + t
	}
	path, err := saveExcelIn(dir, title, []excelTable{table})
	if err != nil {
		return nil, 500, err.Error()
	}
	return map[string]string{"path": path, "name": filepath.Base(path)}, 200, ""
}
