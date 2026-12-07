package main

// Forms in the chat and the way back (docs/plan-ansichten.md »Der Rückweg«, steps 4.5b and 4.5c).
// A view with inputs keeps what the user typed on the device – per chat, answer and block in
// ~/.brain-setup/ansichten-chat/<chat>.json – so that a restart or an update does not lose it
// (chat/form). A closing button sends the values to the same chat as the user's message
// (chat/submit, POST /api/session/<id>/prompt): opencode 2.4.4 shows metadata.displayText in the
// chat instead of the text, so the user reads »Weiter – Kunde: Steiner KG · Betrag: 250.000 €«
// and the model gets that line and the values as JSON ({ansicht, knopf, aktion, werte}) below it.
// A view is sent once: the state »sending« is kept before the message goes out, a second send is
// refused. The newest answer of a chat with a form not sent yet makes the chat »Braucht dich«
// (formsWaiting, also for agent runs that end with a form, Nr. 12); the message the form sends
// starts the chat again.
//
// »Als Auswertung speichern« (chat/keep): a view with data and without inputs asks the model in the
// same chat to save it as an evaluation (skills brain-ansichten and brain-agenten); once per view.

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	boardFormMax     = 256 << 10 // what the window keeps of one view
	boardFormFiles   = 500       // chats with kept forms
	boardFormDays    = 60        // a chat's forms are kept this long after their last change
	boardFormTextMax = 4000      // the line the user reads
	boardFormLook    = 5         // agent chats looked through per call of the chat list
)

// boardFormEntry: what the device keeps of one view of a chat.
type boardFormEntry struct {
	Values json.RawMessage `json:"values,omitempty"` // the inputs as the window keeps them
	Steps  json.RawMessage `json:"steps,omitempty"`  // where a sequence of steps stands
	State  string          `json:"state,omitempty"`  // "" · sending · sent
	Button string          `json:"button,omitempty"` // the label of the button that sent it
	Sent   int64           `json:"sent,omitempty"`
	Kept   bool            `json:"kept,omitempty"` // »Als Auswertung speichern« was sent
}

type boardFormFile struct {
	Views   map[string]*boardFormEntry `json:"views"`
	Open    string                     `json:"open,omitempty"` // the form the chat waits for
	Updated int64                      `json:"updated"`
}

// boardForms: the kept forms of all chats, read once from the device (guarded by boardChats.mu).
// dir empty: kept in memory only.
type boardForms struct {
	dir    string
	loaded bool
	files  map[string]*boardFormFile
	looked map[string]int64 // agent chats looked through, by their last change
}

func (f *boardForms) load() {
	if f.loaded {
		return
	}
	f.loaded = true
	f.files = map[string]*boardFormFile{}
	f.looked = map[string]int64{}
	if f.dir == "" {
		return
	}
	entries, _ := os.ReadDir(f.dir)
	old := time.Now().Add(-boardFormDays * 24 * time.Hour).UnixMilli()
	type kept struct {
		id      string
		updated int64
	}
	var list []kept
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !sessionPattern.MatchString(id) {
			continue
		}
		path := filepath.Join(f.dir, e.Name())
		data, err := os.ReadFile(path)
		var file boardFormFile
		if err != nil || json.Unmarshal(data, &file) != nil || file.Updated < old {
			os.Remove(path)
			continue
		}
		if file.Views == nil {
			file.Views = map[string]*boardFormEntry{}
		}
		for _, v := range file.Views {
			if v.State == "sending" {
				v.State = "" // the app stopped while it sent: it may be sent again
			}
		}
		f.files[id] = &file
		list = append(list, kept{id, file.Updated})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].updated > list[j].updated })
	for _, k := range list[min(len(list), boardFormFiles):] {
		delete(f.files, k.id)
		os.Remove(filepath.Join(f.dir, k.id+".json"))
	}
}

func (f *boardForms) get(session string) *boardFormFile {
	f.load()
	return f.files[session]
}

func (f *boardForms) ensure(session string) *boardFormFile {
	f.load()
	file := f.files[session]
	if file == nil {
		file = &boardFormFile{Views: map[string]*boardFormEntry{}}
		f.files[session] = file
	}
	return file
}

func (f *boardForms) entry(session, key string) *boardFormEntry {
	file := f.ensure(session)
	e := file.Views[key]
	if e == nil {
		e = &boardFormEntry{}
		file.Views[key] = e
	}
	return e
}

func (f *boardForms) save(session string) error {
	file := f.files[session]
	if file == nil {
		return nil
	}
	file.Updated = time.Now().UnixMilli()
	if f.dir == "" {
		return nil
	}
	data, _ := json.Marshal(file)
	return writeAtomic(filepath.Join(f.dir, session+".json"), data, 0o600)
}

// updateOpen: the form the chat waits for – a form not sent in its newest answer, once that answer
// is complete (c.mu held).
func (c *boardChats) updateOpen(session string, s *boardChatSession) {
	var newest string
	var at int64 = -1
	for id, m := range s.messages {
		if m.order > at || (m.order == at && id > newest) {
			newest, at = id, m.order
		}
	}
	open := ""
	if m := s.messages[newest]; m != nil && (m.ended || (!m.live && m.complete)) {
		file := c.forms.get(session)
		best := -1
		for _, v := range s.views {
			if v.Message != newest || !v.OK || v.Kind != "form" || v.gone || v.Index < best {
				continue
			}
			if file != nil {
				if e := file.Views[viewKey(v.Message, v.Index)]; e != nil && e.State != "" {
					continue
				}
			}
			best, open = v.Index, viewKey(v.Message, v.Index)
		}
	} else if newest == "" {
		return // nothing known of the chat yet
	}
	file := c.forms.get(session)
	if file == nil && open == "" {
		return
	}
	if file == nil || file.Open != open {
		c.forms.ensure(session).Open = open
		c.forms.save(session)
	}
}

// formOpen: whether the chat waits for a form.
func (c *boardChats) formOpen(session string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.forms.get(session)
	return f != nil && f.Open != ""
}

// formsWaiting: chats of the list that wait for a form »braucht dich« (chat.go chatsView). Agent
// chats changed since they were last looked at are looked through in the background – a run that
// ended while the app was not running – so that the next call of the list knows.
func (a *appServer) formsWaiting(items []*chatItem) {
	c := a.boardChat
	if c == nil || !a.base.boardInstalled() {
		return
	}
	looked := 0
	week := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	for _, it := range items {
		if it.State != "idle" {
			continue
		}
		if c.formOpen(it.ID) {
			it.State, it.Ask = "waiting", "Rückfrage"
			continue
		}
		if it.Agent == "" || it.Updated < week || looked == boardFormLook {
			continue
		}
		c.mu.Lock()
		c.forms.load()
		fresh := c.forms.looked[it.ID] != it.Updated
		if fresh {
			c.forms.looked[it.ID] = it.Updated
			c.followRun(it.ID)
			c.session(it.ID).run = true
		}
		c.mu.Unlock()
		if fresh {
			looked++
			id := it.ID
			c.pending.Add(1)
			go func() {
				defer c.pending.Done()
				c.scanSession(id)
			}()
		}
	}
}

// ---- the window's calls ----------------------------------------------------------------------------

var boardViewKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}#[0-9]{1,3}$`)

type boardFormRequest struct {
	Values json.RawMessage `json:"values"`
	Steps  json.RawMessage `json:"steps"`
	Button struct {
		Label  string `json:"label"`
		Action string `json:"action"`
	} `json:"button"`
}

// view: a view of a chat that checks, by its key (c.mu held).
func (c *boardChats) view(session, key string) *boardChatView {
	s := c.sessions[session]
	if s == nil {
		return nil
	}
	v := s.views[key]
	if v == nil || !v.OK || v.gone {
		return nil
	}
	return v
}

var (
	errFormSent = "Schon gesendet."
	errFormGone = "Die Ansicht ist nicht mehr da."
)

// chatForm: chat/form keeps the inputs, chat/submit sends them, chat/keep asks for an evaluation.
func (a *appServer) chatForm(w http.ResponseWriter, path string, req request) {
	c := a.boardChat
	session, key := req.ID, req.What
	if !sessionPattern.MatchString(session) || !boardViewKey.MatchString(key) || len(req.Form) > boardFormMax {
		fail(w, 400, "unbekannt")
		return
	}
	var form boardFormRequest
	if len(req.Form) > 0 && json.Unmarshal(req.Form, &form) != nil {
		fail(w, 400, "unbekannt")
		return
	}
	c.mu.Lock()
	v := c.view(session, key)
	if v == nil {
		c.mu.Unlock()
		fail(w, 404, errFormGone)
		return
	}
	board, title, kind := v.Board, v.Title, v.Kind
	e := c.forms.entry(session, key)
	switch path {
	case "chat/form":
		if e.State == "" && kind != "data" {
			if len(form.Values) > 0 && json.Valid(form.Values) {
				e.Values = form.Values
			}
			if len(form.Steps) > 0 && json.Valid(form.Steps) {
				e.Steps = form.Steps
			}
			c.forms.save(session)
		}
		c.mu.Unlock()
		answer(w, 200, map[string]bool{"ok": true})
		return
	case "chat/keep":
		if kind != "data" || e.Kept {
			c.mu.Unlock()
			fail(w, 409, errFormSent)
			return
		}
		e.Kept = true
		c.forms.save(session)
		c.mu.Unlock()
		err := a.base.oc("POST", "/api/session/"+url.PathEscape(session)+"/prompt", keepMessage(title), nil)
		if err != nil {
			c.mu.Lock()
			e.Kept = false
			c.forms.save(session)
			c.mu.Unlock()
			fail(w, 500, err.Error())
			return
		}
		c.tell(session)
		answer(w, 200, map[string]bool{"ok": true})
		return
	}
	// chat/submit
	if kind != "form" {
		c.mu.Unlock()
		fail(w, 400, "unbekannt")
		return
	}
	if e.State != "" {
		c.mu.Unlock()
		fail(w, 409, errFormSent)
		return
	}
	shown, model, err := formMessage(board, form.Button.Label, form.Values)
	if err != nil {
		c.mu.Unlock()
		fail(w, 400, err.Error())
		return
	}
	e.State = "sending"
	if len(form.Values) > 0 && json.Valid(form.Values) {
		e.Values = form.Values
	}
	c.forms.save(session)
	c.mu.Unlock()
	err = a.base.oc("POST", "/api/session/"+url.PathEscape(session)+"/prompt", map[string]any{
		"text": model, "delivery": "queue",
		"metadata": map[string]any{"displayText": shown, "comments": []any{}, "attachments": []any{}, "brainAnsicht": key}}, nil)
	c.mu.Lock()
	if err != nil {
		e.State = ""
	} else {
		e.State, e.Button, e.Sent = "sent", truncate(strings.TrimSpace(form.Button.Label), 80), time.Now().UnixMilli()
	}
	if s := c.sessions[session]; s != nil {
		c.updateOpen(session, s)
	}
	if f := c.forms.get(session); f != nil && f.Open == key {
		f.Open = ""
	}
	c.forms.save(session)
	c.mu.Unlock()
	c.tell(session)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// keepMessage: the request to save a view as an evaluation; the user reads one line.
func keepMessage(title string) map[string]any {
	if title == "" {
		title = "ohne Titel"
	}
	shown := "Als KI-Applikation speichern: " + title
	model := shown + "\n\nSave the view »" + title + "« from your answer above as an evaluation (KI-Applikation) that reloads its data: " +
		"follow the skill brain-ansichten (section »Saved evaluation«) and the skill brain-agenten – an own agent with output type board, " +
		"the page without rows in the field board, a prompt that fetches the data from where they came from (and a program in fetch if the " +
		"source is fixed), checked with ansichten.py, saved with `agents local save`. Ask the user only if the source of the data is unclear. " +
		"Then tell the user in one short sentence that it is saved under KI-Applikationen."
	return map[string]any{"text": model, "delivery": "queue",
		"metadata": map[string]any{"displayText": shown, "comments": []any{}, "attachments": []any{}}}
}

// ---- the message a form sends ------------------------------------------------------------------

// formField: an input of the page the readable line names.
type formField struct {
	id, label, kind, typ string
	items                []string         // checklist
	rows                 []map[string]any // edittable: the rows of the page
	set                  string
}

// formFields walks the page: its inputs, checklists and edit tables in order, its filters, and the
// labels of its closing buttons.
func formFields(page json.RawMessage) (title string, fields []formField, filters []string, buttons map[string]string, err error) {
	var root map[string]any
	if err = json.Unmarshal(page, &root); err != nil {
		return
	}
	title, _ = root["title"].(string)
	buttons = map[string]string{}
	sets, _ := root["data"].(map[string]any)
	var walk func(x any, inButtons bool)
	walk = func(x any, inButtons bool) {
		switch t := x.(type) {
		case []any:
			for _, y := range t {
				walk(y, inButtons)
			}
		case map[string]any:
			typ, _ := t["type"].(string)
			id, _ := t["id"].(string)
			label, _ := t["label"].(string)
			if typ == "button" || (inButtons && typ == "") {
				action, _ := t["action"].(string)
				if label != "" {
					buttons[label] = action
				}
				return
			}
			switch typ {
			case "input":
				kind, _ := t["kind"].(string)
				fields = append(fields, formField{id: id, label: label, kind: kind, typ: typ})
			case "checklist":
				f := formField{id: id, label: label, typ: typ}
				if items, ok := t["items"].([]any); ok {
					for _, it := range items {
						f.items = append(f.items, anyText(it))
					}
				}
				fields = append(fields, f)
			case "edittable":
				f := formField{id: id, label: label, typ: typ}
				f.set, _ = t["data"].(string)
				if ds, ok := sets[f.set].(map[string]any); ok {
					if rows, ok := ds["rows"].([]any); ok {
						for _, r := range rows {
							if m, ok := r.(map[string]any); ok {
								f.rows = append(f.rows, m)
							}
						}
					}
				}
				fields = append(fields, f)
			case "filter":
				if id != "" {
					filters = append(filters, id)
				}
			}
			for k, y := range t {
				if k == "data" || k == "rows" {
					continue
				}
				walk(y, k == "buttons")
			}
		}
	}
	walk(root["layout"], false)
	if list, ok := root["filters"].([]any); ok {
		for _, f := range list {
			if m, ok := f.(map[string]any); ok {
				if id, _ := m["id"].(string); id != "" {
					filters = append(filters, id)
				}
			}
		}
	}
	// The fields in the order of the page (a map walks in any order).
	order := map[string]int{}
	text := string(page)
	for _, f := range fields {
		order[f.id] = strings.Index(text, `"`+f.id+`"`)
	}
	sort.SliceStable(fields, func(i, j int) bool { return order[fields[i].id] < order[fields[j].id] })
	return
}

// formMessage: the line the user reads and the text the model gets for a closing button.
func formMessage(page json.RawMessage, button string, raw json.RawMessage) (string, string, error) {
	title, fields, filters, buttons, err := formFields(page)
	if err != nil {
		return "", "", err
	}
	button = strings.TrimSpace(button)
	action, ok := buttons[button]
	if !ok {
		return "", "", errUnknownButton
	}
	values := map[string]any{}
	if len(raw) > 0 {
		json.Unmarshal(raw, &values)
	}
	known := map[string]any{}
	var parts []string
	for _, f := range fields {
		v, has := values[f.id]
		if f.id == "" || !has {
			continue
		}
		v = cleanValue(v, 0)
		known[f.id] = v
		if action == "cancel" {
			continue
		}
		label := f.label
		switch f.typ {
		case "checklist":
			if label == "" {
				label = "Ausgewählt"
			}
			var kept []string
			if list, ok := v.([]any); ok {
				for _, x := range list {
					kept = append(kept, anyText(x))
				}
			}
			text := "keine"
			if len(kept) > 0 {
				text = strings.Join(kept, ", ")
			}
			parts = append(parts, label+": "+text)
		case "edittable":
			if label == "" {
				label = "Tabelle"
				if f.set != "" {
					label = "Tabelle " + f.set
				}
			}
			parts = append(parts, label+": "+tableChanges(f.rows, v))
		default:
			text := formValue(v, f.kind)
			if text == "" {
				continue
			}
			if label == "" {
				label = f.id
			}
			parts = append(parts, label+": "+text)
		}
	}
	for _, id := range filters {
		if v, ok := values[id]; ok {
			if _, dup := known[id]; !dup {
				known[id] = cleanValue(v, 0)
			}
		}
	}
	shown := button
	if len(parts) > 0 {
		shown += " – " + strings.Join(parts, " · ")
	}
	shown = truncate(strings.Join(strings.Fields(shown), " "), boardFormTextMax)
	payload := map[string]any{"ansicht": title, "knopf": button, "werte": known}
	if action != "" {
		payload["aktion"] = action
	}
	data, _ := json.Marshal(payload)
	return shown, shown + "\n\n" + string(data), nil
}

var errUnknownButton = &formError{"Diesen Knopf gibt es nicht."}

type formError struct{ s string }

func (e *formError) Error() string { return e.s }

// cleanValue: a value from the window, cut to what a form holds (texts of at most 2000 characters,
// lists of at most 5000 entries, three levels).
func cleanValue(v any, depth int) any {
	switch t := v.(type) {
	case string:
		if utf8.RuneCountInString(t) > 2000 {
			return string([]rune(t)[:2000])
		}
		return t
	case float64, bool, nil:
		return t
	case []any:
		if depth > 2 {
			return nil
		}
		out := []any{}
		for i, x := range t {
			if i == 5000 {
				break
			}
			out = append(out, cleanValue(x, depth+1))
		}
		return out
	case map[string]any:
		if depth > 2 {
			return nil
		}
		out := map[string]any{}
		for k, x := range t {
			out[truncate(k, 80)] = cleanValue(x, depth+1)
		}
		return out
	}
	return nil
}

func anyText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return formNumber(t, -1)
	case bool:
		if t {
			return "ja"
		}
		return "nein"
	case nil:
		return ""
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// formValue: a value in German, as the view shows it.
func formValue(v any, kind string) string {
	switch t := v.(type) {
	case nil:
		return ""
	case bool:
		if t {
			return "ja"
		}
		return "nein"
	case float64:
		switch kind {
		case "money":
			if t == math.Trunc(t) {
				return formNumber(t, 0) + " €"
			}
			return formNumber(t, 2) + " €"
		case "percent":
			return formNumber(t, -1) + " %"
		}
		return formNumber(t, -1)
	case string:
		t = strings.TrimSpace(t)
		if kind == "date" {
			if d, err := time.Parse("2006-01-02", t); err == nil {
				return d.Format("02.01.2006")
			}
		}
		if kind == "money" || kind == "percent" || kind == "number" || kind == "slider" {
			if n, err := strconv.ParseFloat(t, 64); err == nil {
				return formValue(n, kind)
			}
		}
		return t
	}
	return anyText(v)
}

// formNumber: 1234567.5 → 1.234.567,5; decimals -1: as needed (at most 6).
func formNumber(n float64, decimals int) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return ""
	}
	s := strconv.FormatFloat(math.Abs(n), 'f', decimals, 64)
	if decimals < 0 {
		s = strconv.FormatFloat(math.Abs(n), 'f', 6, 64)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if frac != "" {
		out += "," + frac
	}
	if n < 0 && strings.Trim(out, "0.,") != "" {
		out = "-" + out
	}
	return out
}

// tableChanges: how many rows of an edit table the user changed.
func tableChanges(rows []map[string]any, v any) string {
	list, _ := v.([]any)
	changed := 0
	for i, x := range list {
		m, _ := x.(map[string]any)
		if i >= len(rows) {
			changed++
			continue
		}
		for k, val := range m {
			a, _ := json.Marshal(val)
			b, _ := json.Marshal(rows[i][k])
			if string(a) != string(b) {
				changed++
				break
			}
		}
	}
	switch changed {
	case 0:
		return "unverändert"
	case 1:
		return "1 Zeile geändert"
	}
	return strconv.Itoa(changed) + " Zeilen geändert"
}
