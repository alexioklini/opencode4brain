package main

// Data protection requests on this device (docs/plan-loeschen-dsgvo.md, stages 7 and 8; the
// contract with the router: docs/dsgvo-auftraege-vertrag.md). Jobs come over auftraege.go:
//
//   dsgvo-suche     searches chats (all messages, tool calls and outputs, sub-chats, their
//                   »Sicherheit«; such a file without its chat as a find of its own), the chats'
//                   work folders and results, the other files in their folders (reported only),
//                   knowledge collections (reported only), the wastebasket and the analyses. Only
//                   the places go to the router – what, where, when, how many hits per term;
//                   with »ausschnitte« up to three short pieces, the term as [Begriff n] and the
//                   rest masked by the PII service (none without it). The device keeps number →
//                   place in ~/.brain-setup/dsgvo/<request>.json.
//   dsgvo-loeschen  deletes the chosen finds for good (a chat as a whole, no wastebasket), only if
//                   unchanged since the search, and checks afterwards.
//   dsgvo-abschluss forgets the list.
//
// The search terms are never written to the log or to disk.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	dsgvoFileMax    = 50 << 20
	dsgvoTimeLimit  = 30 * time.Minute
	dsgvoSnippetMax = 3
	dsgvoSnippetPad = 60
	dsgvoDirDepth   = 6
	dsgvoFileCount  = 20000
)

func (e *env) dsgvoDir() string { return filepath.Join(e.base, "dsgvo") }

// ---- comparing --------------------------------------------------------------------------

type dsgvoTerm struct {
	Raw, Folded, Digits string
}

var foldPairs = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "à", "a", "á", "a", "â", "a",
	"ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e", "ì", "i", "í", "i", "î", "i", "ï", "i", "ñ", "n",
	"ò", "o", "ó", "o", "ô", "o", "ù", "u", "ú", "u", "û", "u", "ý", "y", "š", "s", "ž", "z", "č", "c",
	"ć", "c", "đ", "d", "ł", "l", "ø", "o", "å", "a", "æ", "ae", "œ", "oe")

var spaces = regexp.MustCompile(`\s+`)

// foldText: lower case, umlauts and accents spelled out, white space as one blank – the same
// rule as the PII service and the router (»Müller« finds »MUELLER«, »mueller«).
func foldText(s string) string {
	s = strings.ToLower(s)
	s = foldPairs.Replace(s)
	return spaces.ReplaceAllString(s, " ")
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// dsgvoTerms: 3 characters at least (folded), at most 50 terms; one with 6 digits or more is also
// found by its digits alone (IBAN, phone, account written with other gaps).
func dsgvoTerms(raw []string) []dsgvoTerm {
	var out []dsgvoTerm
	for _, r := range raw {
		t := dsgvoTerm{Raw: r, Folded: strings.TrimSpace(foldText(r))}
		if d := onlyDigits(r); len(d) >= 6 {
			t.Digits = d
		}
		if len([]rune(t.Folded)) >= 3 || t.Digits != "" {
			out = append(out, t)
		}
		if len(out) == 50 {
			break
		}
	}
	return out
}

// hitsIn counts each term in a text; the keys are the positions in terms.
func hitsIn(terms []dsgvoTerm, text string) map[int]int {
	folded := foldText(text)
	var digits string
	found := map[int]int{}
	for i, t := range terms {
		n := 0
		if t.Folded != "" {
			n = strings.Count(folded, t.Folded)
		}
		if t.Digits != "" {
			if digits == "" {
				digits = onlyDigits(text)
			}
			if d := strings.Count(digits, t.Digits); d > n {
				n = d
			}
		}
		if n > 0 {
			found[i] = n
		}
	}
	return found
}

func addHits(into, more map[int]int) {
	for k, v := range more {
		into[k] += v
	}
}

// snippets: up to three pieces around the hits, the terms as [Begriff n] (of the folded text).
func snippets(terms []dsgvoTerm, text string, room int) []string {
	folded := foldText(text)
	var out []string
	for _, t := range terms {
		if t.Folded == "" {
			continue
		}
		from := 0
		for len(out) < room {
			at := strings.Index(folded[from:], t.Folded)
			if at < 0 {
				break
			}
			at += from
			start, end := at-dsgvoSnippetPad, at+len(t.Folded)+dsgvoSnippetPad
			if start < 0 {
				start = 0
			}
			if end > len(folded) {
				end = len(folded)
			}
			piece := strings.ToValidUTF8(folded[start:end], "")
			for j, other := range terms {
				if other.Folded != "" {
					piece = strings.ReplaceAll(piece, other.Folded, "[Begriff "+strconv.Itoa(j+1)+"]")
				}
			}
			out = append(out, "… "+strings.TrimSpace(piece)+" …")
			from = at + len(t.Folded)
		}
	}
	return out
}

// ---- what the device keeps --------------------------------------------------------------

type dsgvoPlace struct {
	Kind      string `json:"art"`
	Chat      string `json:"chat,omitempty"`
	Path      string `json:"pfad,omitempty"`
	Size      int64  `json:"groesse,omitempty"`
	Modified  int64  `json:"geaendert,omitempty"` // file: mod time (ns); chat: time.updated
	Deletable bool   `json:"loeschbar"`
	State     string `json:"stand,omitempty"` // after a deletion
}

type dsgvoList struct {
	Places map[string]dsgvoPlace `json:"funde"`
}

func (e *env) dsgvoFile(request int) string {
	return filepath.Join(e.dsgvoDir(), strconv.Itoa(request)+".json")
}

func (e *env) loadDsgvo(request int) (dsgvoList, error) {
	var l dsgvoList
	data, err := os.ReadFile(e.dsgvoFile(request))
	if err != nil {
		return l, err
	}
	err = json.Unmarshal(data, &l)
	return l, err
}

func (e *env) saveDsgvo(request int, l dsgvoList) error {
	if err := os.MkdirAll(e.dsgvoDir(), 0o700); err != nil {
		return err
	}
	data, _ := json.Marshal(l)
	return os.WriteFile(e.dsgvoFile(request), data, 0o600)
}

// ---- the search -------------------------------------------------------------------------

type dsgvoLoad struct {
	Request  int      `json:"anfrage"`
	Terms    []string `json:"begriffe"`
	Snippets bool     `json:"ausschnitte"`
	Finds    []int    `json:"funde"`
}

type dsgvoFind struct {
	Nr        int            `json:"nr"`
	Kind      string         `json:"art"`
	Place     string         `json:"ort"`
	Date      string         `json:"datum,omitempty"`
	Hits      map[string]int `json:"treffer"`
	Deletable bool           `json:"loeschbar"`
	Snippets  []string       `json:"ausschnitte,omitempty"`
}

type dsgvoSearchResult struct {
	Finds    []dsgvoFind `json:"funde"`
	Skipped  []string    `json:"nicht_durchsucht,omitempty"`
	Duration int         `json:"dauer_s"`
}

// dsgvoSearcher: one search; the PII service masks the pieces under a chat of its own that is
// deleted at the end.
type dsgvoSearcher struct {
	e        *env
	terms    []dsgvoTerm
	snippets bool
	deadline time.Time
	result   dsgvoSearchResult
	list     dsgvoList
	seen     map[string]bool
	skipped  map[string]int
	titles   map[string]string // chat id → title
	workOf   map[string]string // work folder → chat id
	chats    map[string]bool   // the chats searched, sub-chats too
	masker   *dsgvoMasker
}

// label: where a file lies, as a person reads it – no folders of Brain's own, no chat ids.
func (s *dsgvoSearcher) label(p, kind string) string {
	switch kind {
	case "arbeitsdatei":
		for w, id := range s.workOf {
			if t := s.titles[id]; t != "" && pathInside(w, p) {
				return filepath.Base(p) + " – Arbeitsdatei des Chats „" + t + "“"
			}
		}
		return filepath.Base(p) + " – Arbeitsdatei eines Chats"
	case "papierkorb":
		if rel, err := filepath.Rel(s.e.binDir(), p); err == nil {
			if day, err := time.Parse("2006-01-02", strings.Split(filepath.ToSlash(rel), "/")[0]); err == nil {
				return filepath.Base(p) + " – im Papierkorb seit " + day.Format("02.01.2006")
			}
		}
		return filepath.Base(p) + " – im Papierkorb"
	case "auswertung":
		return filepath.Base(p) + " – Auswertung"
	}
	return s.home(p)
}

func (s *dsgvoSearcher) home(p string) string {
	if rel, err := filepath.Rel(s.e.home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(filepath.Join("~", rel))
	}
	return p
}

func (s *dsgvoSearcher) add(place dsgvoPlace, label string, when time.Time, hits map[int]int, text string) {
	nr := len(s.list.Places) + 1
	f := dsgvoFind{Nr: nr, Kind: place.Kind, Place: label, Hits: map[string]int{}, Deletable: place.Deletable}
	if !when.IsZero() {
		f.Date = when.UTC().Format(time.RFC3339)
	}
	for i, n := range hits {
		f.Hits[s.terms[i].Raw] = n
	}
	if s.snippets && s.masker != nil {
		f.Snippets = s.masker.mask(snippets(s.terms, text, dsgvoSnippetMax))
	}
	s.list.Places[strconv.Itoa(nr)] = place
	s.result.Finds = append(s.result.Finds, f)
}

func (e *env) jobDsgvoSearch(raw json.RawMessage) (jobResult, error) {
	var load dsgvoLoad
	if err := json.Unmarshal(raw, &load); err != nil || load.Request <= 0 {
		return jobResult{}, fmt.Errorf("Anfrage unvollständig")
	}
	terms := dsgvoTerms(load.Terms)
	if len(terms) == 0 {
		return jobResult{}, fmt.Errorf("keine gültigen Suchbegriffe")
	}
	start := e.now()
	s := &dsgvoSearcher{e: e, terms: terms, snippets: load.Snippets, deadline: time.Now().Add(dsgvoTimeLimit),
		list: dsgvoList{Places: map[string]dsgvoPlace{}}, seen: map[string]bool{}, skipped: map[string]int{},
		titles: map[string]string{}, workOf: map[string]string{}, chats: map[string]bool{}}
	if load.Snippets {
		s.masker = e.newDsgvoMasker(load.Request)
		defer s.masker.close()
	}
	chats, err := e.allChats()
	if err != nil {
		return jobResult{}, fmt.Errorf("Die Chats sind nicht erreichbar: %v", err)
	}
	s.searchChats(chats)
	s.searchFiles(chats)
	if err := e.saveDsgvo(load.Request, s.list); err != nil {
		return jobResult{}, fmt.Errorf("Fundliste nicht gespeichert: %v", err)
	}
	for what, n := range s.skipped {
		s.result.Skipped = append(s.result.Skipped, fmt.Sprintf("%d %s", n, what))
	}
	sort.Strings(s.result.Skipped)
	s.result.Duration = int(e.now().Sub(start).Seconds())
	e.say("Datenschutz-Anfrage %d: gesucht, %d Fundstellen", load.Request, len(s.result.Finds))
	return jobResult{Done: true, Result: s.result, Detail: fmt.Sprintf("%d Fundstellen", len(s.result.Finds)),
		Outcome: &jobOutcome{Kind: "cleanup", Title: "Datenschutz-Anfrage",
			Message: "Ihre Verwaltung hat für eine Datenschutz-Anfrage auf diesem Gerät gesucht."}}, nil
}

var internalID = regexp.MustCompile(`^(ses|msg|prt|call|toolu|tool)_[A-Za-z0-9]+$`)

// chatText: the title and every string of every message (text, tool input and output).
func (e *env) chatText(id string) string {
	msgs, err := e.allMessages(id)
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if internalID.MatchString(x) {
				return
			}
			b.WriteString(x)
			b.WriteByte('\n')
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			for k, y := range x {
				// ids, times and where things lie are not what a person wrote (Beta 192: a
				// message id stood in the pieces)
				if k == "id" || strings.HasSuffix(k, "ID") || k == "time" || k == "location" || k == "path" {
					continue
				}
				walk(y)
			}
		}
	}
	for _, m := range msgs {
		var v any
		if json.Unmarshal(m, &v) == nil {
			walk(v)
		}
	}
	return b.String()
}

func (s *dsgvoSearcher) searchChats(chats []ocSession) {
	for _, c := range chats {
		// with its »Sicherheit« (sicherheit.go): it goes with the chat
		text := c.Title + "\n" + s.e.chatText(c.ID) + "\n" + s.e.secWords(c.ID) + "\n" + s.e.belWords(c.ID)
		s.chats[c.ID] = true
		for _, sub := range s.e.subSessions(c.ID) {
			text += "\n" + s.e.chatText(sub) + "\n" + s.e.secWords(sub) + "\n" + s.e.belWords(sub)
			s.chats[sub] = true
		}
		hits := hitsIn(s.terms, text)
		if len(hits) == 0 {
			continue
		}
		title := strings.TrimSpace(c.Title)
		if title == "" {
			title = "Chat ohne Titel"
		}
		s.add(dsgvoPlace{Kind: "chat", Chat: c.ID, Modified: c.Time.Updated, Deletable: true},
			title, time.UnixMilli(c.Time.Updated), hits, text)
	}
}

// searchFiles: the files of the chats and the device's own places, each file once.
func (s *dsgvoSearcher) searchFiles(chats []ocSession) {
	e := s.e
	for _, c := range chats {
		list := e.readChatFiles(c.ID)
		dir := c.dir()
		s.titles[c.ID] = strings.TrimSpace(c.Title)
		for _, w := range e.chatWorkFolders(c.ID, dir, list.Work, list.Former...) {
			s.workOf[filepath.Clean(w)] = c.ID
			s.walk(w, "arbeitsdatei", true)
		}
		for _, r := range list.Results {
			s.file(filepath.FromSlash(r.Path), "ergebnis", true)
		}
		// the user's own files in the chat's folder: reported, never deleted (not the home
		// folder as a whole, nor a drive)
		if dir != "" && dir != e.home && filepath.Dir(dir) != dir && exists(dir) {
			s.walk(dir, "", false)
		}
	}
	s.searchSecOrphans()
	s.searchBin()
	s.walk(filepath.Join(e.base, "auswertungen"), "auswertung", true)
	wiki := os.Getenv("LLM_WIKI_HOME")
	if wiki == "" || !filepath.IsAbs(wiki) {
		wiki = filepath.Join(e.home, "Wissen")
	}
	s.walk(wiki, "wissen", false)
}

// searchSecOrphans: a »Sicherheit« file whose chat was not searched (deleted past Brain, or not
// listed) is a find of its own; the daily tidying would remove it later.
func (s *dsgvoSearcher) searchSecOrphans() {
	for _, id := range s.e.secOrphans(s.chats) {
		p := s.e.secFile(id)
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() > dsgvoFileMax {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := secText(data)
		hits := hitsIn(s.terms, text)
		if len(hits) == 0 {
			continue
		}
		label := "Verlauf »Sicherheit« eines Chats"
		if s.e.sessionGone(id) {
			label = "Verlauf »Sicherheit« eines gelöschten Chats"
		}
		s.add(dsgvoPlace{Kind: "sicherheit", Path: p, Size: info.Size(), Modified: info.ModTime().UnixNano(), Deletable: true},
			label, info.ModTime(), hits, text)
	}
	// the same for a chat's »Belege« (belege.go): claims and quotes hold its real values
	files, _ := filepath.Glob(filepath.Join(s.e.belDir(), "*.jsonl"))
	for _, p := range files {
		id := strings.TrimSuffix(filepath.Base(p), ".jsonl")
		if s.chats[id] || !chatIDPattern.MatchString(id) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() > dsgvoFileMax {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := secText(data)
		hits := hitsIn(s.terms, text)
		if len(hits) == 0 {
			continue
		}
		label := "Belege eines Chats"
		if s.e.sessionGone(id) {
			label = "Belege eines gelöschten Chats"
		}
		s.add(dsgvoPlace{Kind: "sicherheit", Path: p, Size: info.Size(), Modified: info.ModTime().UnixNano(), Deletable: true},
			label, info.ModTime(), hits, text)
	}
}

// searchBin: each entry of the wastebasket (<day>/<entry>) is one find – a deleted chat or files
// – named by what it was, not by the files Brain keeps it in.
func (s *dsgvoSearcher) searchBin() {
	days, _ := os.ReadDir(s.e.binDir())
	for _, day := range days {
		if !day.IsDir() {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(s.e.binDir(), day.Name()))
		for _, entry := range entries {
			if !entry.IsDir() || time.Now().After(s.deadline) {
				continue
			}
			dir := filepath.Join(s.e.binDir(), day.Name(), entry.Name())
			var text strings.Builder
			size, newest := treeStamp(dir)
			_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				info, err := d.Info()
				if err != nil || info.Size() > dsgvoFileMax {
					return nil
				}
				if filepath.Base(p) == secBinName && filepath.Dir(p) == dir {
					// the chat's »Sicherheit«: the words of its entries
					if data, err := os.ReadFile(p); err == nil {
						text.WriteString(secText(data))
					}
					return nil
				}
				if strings.HasSuffix(p, ".json") {
					// an exported chat or the entry's list: the words in it, not its ids
					var v any
					if data, err := os.ReadFile(p); err == nil && json.Unmarshal(data, &v) == nil {
						text.WriteString(jsonWords(v))
						return nil
					}
				}
				if t, ok := readText(p); ok {
					text.WriteString(t)
					text.WriteByte('\n')
				}
				return nil
			})
			hits := hitsIn(s.terms, text.String())
			if len(hits) == 0 {
				continue
			}
			var list struct {
				Title string `json:"titel"`
				Kind  string `json:"art"`
			}
			if data, err := os.ReadFile(filepath.Join(dir, "liste.json")); err == nil {
				_ = json.Unmarshal(data, &list)
			}
			label := "Gelöschte Dateien"
			if strings.TrimSpace(list.Title) != "" {
				label = "Chat „" + strings.TrimSpace(list.Title) + "“"
			}
			when := time.Unix(0, newest)
			if d, err := time.Parse("2006-01-02", day.Name()); err == nil {
				label += " – im Papierkorb seit " + d.Format("02.01.2006")
			}
			s.add(dsgvoPlace{Kind: "papierkorb", Path: dir, Size: size, Modified: newest, Deletable: true},
				label, when, hits, text.String())
		}
	}
}

// treeStamp: the size of all files below dir and the newest change among them.
func treeStamp(dir string) (size, newest int64) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			size += info.Size()
			if m := info.ModTime().UnixNano(); m > newest {
				newest = m
			}
		}
		return nil
	})
	return
}

// jsonWords: every string of a JSON value but ids, times and places (as in chatText).
func jsonWords(v any) string {
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if !internalID.MatchString(x) {
				b.WriteString(x)
				b.WriteByte('\n')
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			for k, y := range x {
				if k == "id" || strings.HasSuffix(k, "ID") || k == "time" || k == "location" || k == "path" ||
					k == "woher" || k == "ordner" || k == "pfad" {
					continue
				}
				walk(y)
			}
		}
	}
	walk(v)
	return b.String()
}

var dsgvoSkipDirs = map[string]bool{".git": true, "node_modules": true, ".venv": true, "__pycache__": true, ".Trash": true}

// walk searches a folder; kind "" names each file by where it lies in a chat's folder.
func (s *dsgvoSearcher) walk(root, kind string, deletable bool) {
	if !exists(root) {
		return
	}
	base := strings.Count(filepath.Clean(root), string(filepath.Separator))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if time.Now().After(s.deadline) {
			s.skipped["Orte wegen der Zeitgrenze"]++
			return filepath.SkipAll
		}
		if d.IsDir() {
			if p != root && (dsgvoSkipDirs[d.Name()] || strings.Count(filepath.Clean(p), string(filepath.Separator))-base > dsgvoDirDepth) {
				return filepath.SkipDir
			}
			// a chat's work folders are searched with the chat
			if kind == "" && d.Name() == "work" && filepath.Base(filepath.Dir(p)) == ".opencode" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		k, del := kind, deletable
		if kind == "" {
			k, del = "dokument", false
			if filepath.Base(filepath.Dir(p)) == "files" && filepath.Base(filepath.Dir(filepath.Dir(p))) == ".opencode" {
				k = "textfassung"
			}
		}
		s.file(p, k, del)
		return nil
	})
}

func (s *dsgvoSearcher) file(p, kind string, deletable bool) {
	key := strings.ToLower(filepath.Clean(p))
	if s.seen[key] || len(s.seen) >= dsgvoFileCount {
		return
	}
	s.seen[key] = true
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if info.Size() > dsgvoFileMax {
		s.skipped["Dateien zu groß"]++
		return
	}
	s.e.waitWhileChatsWork(s.deadline)
	text, ok := readText(p)
	if !ok {
		if strings.EqualFold(filepath.Ext(p), ".pdf") {
			s.skipped["PDF ohne Textfassung"]++
		}
		return
	}
	hits := hitsIn(s.terms, filepath.Base(p)+"\n"+text)
	if len(hits) == 0 {
		return
	}
	s.add(dsgvoPlace{Kind: kind, Path: p, Size: info.Size(), Modified: info.ModTime().UnixNano(), Deletable: deletable},
		s.label(p, kind), info.ModTime(), hits, text)
}

// waitWhileChatsWork: a search gives way to a chat at work (up to the time limit).
func (e *env) waitWhileChatsWork(deadline time.Time) {
	for time.Now().Before(deadline) {
		var active map[string]json.RawMessage
		if e.oc("GET", "/api/session/active", nil, &active) != nil || len(active) == 0 {
			return
		}
		time.Sleep(10 * time.Second)
	}
}

var textExt = map[string]bool{".txt": true, ".md": true, ".csv": true, ".tsv": true, ".json": true, ".jsonl": true,
	".html": true, ".htm": true, ".xml": true, ".eml": true, ".rtf": true, ".log": true, ".yaml": true, ".yml": true,
	".ics": true, ".vcf": true, ".js": true, ".py": true, ".sql": true, ".ini": true, ".toml": true}

var officeParts = map[string]*regexp.Regexp{
	".docx": regexp.MustCompile(`^word/(document|header\d*|footer\d*|footnotes|endnotes|comments)\.xml$`),
	".xlsx": regexp.MustCompile(`^xl/(sharedStrings|worksheets/sheet\d+)\.xml$`),
	".pptx": regexp.MustCompile(`^ppt/(slides/slide\d+|notesSlides/notesSlide\d+)\.xml$`),
	".odt":  regexp.MustCompile(`^content\.xml$`), ".ods": regexp.MustCompile(`^content\.xml$`),
	".odp": regexp.MustCompile(`^content\.xml$`),
}

var xmlTag = regexp.MustCompile(`<[^>]*>`)

// readText: the text of a file Brain can read without other programs: plain text, Office and
// OpenDocument files (their XML); PDF only through its text version (.opencode/files).
func readText(p string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(p))
	if re, ok := officeParts[ext]; ok {
		z, err := zip.OpenReader(p)
		if err != nil {
			return "", false
		}
		defer z.Close()
		var b strings.Builder
		for _, f := range z.File {
			if !re.MatchString(f.Name) {
				continue
			}
			r, err := f.Open()
			if err != nil {
				continue
			}
			data, _ := io.ReadAll(io.LimitReader(r, dsgvoFileMax))
			r.Close()
			b.WriteString(xmlUnescape(xmlTag.ReplaceAllString(string(data), " ")))
			b.WriteByte('\n')
		}
		return b.String(), true
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	if !textExt[ext] {
		head := data
		if len(head) > 1024 {
			head = head[:1024]
		}
		if bytes.IndexByte(head, 0) >= 0 || ext == ".pdf" {
			return "", false
		}
		printable := 0
		for _, r := range string(head) {
			if unicode.IsPrint(r) || unicode.IsSpace(r) {
				printable++
			}
		}
		if len(head) > 0 && printable*10 < len([]rune(string(head)))*9 {
			return "", false
		}
	}
	return string(data), true
}

var xmlEntities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")

func xmlUnescape(s string) string { return xmlEntities.Replace(s) }

// ---- masking the pieces ------------------------------------------------------------------

type dsgvoMasker struct {
	e       *env
	session string
	url     string
	key     string
}

func (e *env) newDsgvoMasker(request int) *dsgvoMasker {
	o := e.piiOptions()
	if o.URL == "" || o.Key == "" || o.Off {
		return nil
	}
	return &dsgvoMasker{e: e, session: fmt.Sprintf("ses_dsgvo%d%d", request, time.Now().UnixNano()%1e6), url: o.URL, key: o.Key}
}

// mask: the pieces as the PII service masks them; nothing when it cannot.
func (m *dsgvoMasker) mask(pieces []string) []string {
	if m == nil || len(pieces) == 0 {
		return nil
	}
	items := make([]map[string]string, len(pieces))
	for i, p := range pieces {
		items[i] = map[string]string{"text": p, "mode": "full"}
	}
	body, _ := json.Marshal(map[string]any{"session_id": m.session, "items": items, "interactive": false, "auto": true, "confidential": false})
	req, err := http.NewRequest("POST", m.url+"/v1/anonymize", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var out struct {
		Texts []string `json:"texts"`
	}
	if res.StatusCode >= 300 || json.NewDecoder(res.Body).Decode(&out) != nil || len(out.Texts) != len(pieces) {
		return nil
	}
	return out.Texts
}

func (m *dsgvoMasker) close() {
	if m == nil {
		return
	}
	m.e.flushPIIPending(map[string]string{m.session: m.e.now().Format(time.RFC3339)})
}

// ---- deleting ---------------------------------------------------------------------------

type dsgvoDeleteResult struct {
	Finds map[string]string `json:"funde"`
	Open  int               `json:"offen"`
}

func (e *env) jobDsgvoDelete(raw json.RawMessage) (jobResult, error) {
	var load dsgvoLoad
	if err := json.Unmarshal(raw, &load); err != nil || load.Request <= 0 {
		return jobResult{}, fmt.Errorf("Anfrage unvollständig")
	}
	list, err := e.loadDsgvo(load.Request)
	if err != nil {
		return jobResult{}, fmt.Errorf("Zu dieser Anfrage gibt es hier keine Fundliste")
	}
	out := dsgvoDeleteResult{Finds: map[string]string{}}
	runs := e.loadRuns()
	terms := dsgvoTerms(load.Terms)
	// files first, chats last: a chat takes its work folder along, its files would then be
	// »schon weg« instead of deleted (win-test, Beta 192)
	finds := append([]int(nil), load.Finds...)
	sort.SliceStable(finds, func(i, j int) bool {
		return list.Places[strconv.Itoa(finds[i])].Kind != "chat" && list.Places[strconv.Itoa(finds[j])].Kind == "chat"
	})
	for _, nr := range finds {
		k := strconv.Itoa(nr)
		p, ok := list.Places[k]
		if !ok {
			out.Finds[k] = "fehlt"
			continue
		}
		if p.State == "geloescht" || p.State == "rest" {
			out.Finds[k] = p.State // done on an earlier round
			continue
		}
		state := e.dsgvoDeleteOne(&p, runs, terms)
		p.State = state
		list.Places[k] = p
		out.Finds[k] = state
		if state == "wartet" {
			out.Open++
		}
	}
	_ = e.saveDsgvo(load.Request, list)
	if out.Open > 0 {
		return jobResult{Detail: fmt.Sprintf("%d Chats arbeiten noch", out.Open)}, nil
	}
	if _, err := e.tidyChatDB(); err != nil { // else the update service does, within the hour
		e.say("%v", err)
	}
	e.say("Datenschutz-Anfrage %d: %d Fundstellen bearbeitet", load.Request, len(out.Finds))
	return jobResult{Done: true, Result: out, Detail: fmt.Sprintf("%d Fundstellen bearbeitet", len(out.Finds)),
		Outcome: &jobOutcome{Kind: "cleanup", Title: "Datenschutz-Anfrage",
			Message: "Ihre Verwaltung hat auf diesem Gerät Daten für eine Datenschutz-Anfrage gelöscht."}}, nil
}

// dsgvoDeleteOne deletes one find if it is still what was found, and checks afterwards.
func (e *env) dsgvoDeleteOne(p *dsgvoPlace, runs []agentRun, terms []dsgvoTerm) string {
	if !p.Deletable {
		return "nur-von-hand"
	}
	if p.Kind == "chat" {
		var s ocSession
		if err := e.oc("GET", "/api/session/"+p.Chat, nil, &s); err != nil {
			if e.sessionGone(p.Chat) {
				return "fehlt"
			}
			return "fehler"
		}
		if s.Time.Updated != p.Modified {
			return "geaendert"
		}
		if why := e.chatBusy(p.Chat, e.subSessions(p.Chat), runs); why != "" {
			return "wartet"
		}
		if _, err := e.deleteChat(p.Chat, chatDeleteHow{Work: true}, runs); err != nil {
			return "fehler"
		}
		if !e.sessionGone(p.Chat) || exists(e.secFile(p.Chat)) || exists(e.belFile(p.Chat)) {
			return "rest"
		}
		return "geloescht"
	}
	info, err := os.Stat(p.Path)
	if err != nil {
		return "fehlt"
	}
	if info.IsDir() {
		// an entry of the wastebasket: the same files as at the search
		if size, newest := treeStamp(p.Path); size != p.Size || newest != p.Modified {
			return "geaendert"
		}
	} else if info.Size() != p.Size || info.ModTime().UnixNano() != p.Modified {
		return "geaendert"
	}
	target := p.Path
	if p.Kind == "papierkorb" {
		// the whole entry of the wastebasket (<day>/<entry>) goes: it is one deleted thing
		if rel, err := filepath.Rel(e.binDir(), p.Path); err == nil {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) >= 2 {
				target = filepath.Join(e.binDir(), parts[0], parts[1])
			}
		}
		if err := os.RemoveAll(target); err != nil {
			return "fehler"
		}
	} else if err := os.Remove(target); err != nil {
		return "fehler" // open in Word (Windows), or no right
	} else if p.Kind == "arbeitsdatei" || p.Kind == "ergebnis" {
		removeIfEmpty(filepath.Dir(target)) // no empty work or result folder left behind (win-test, Beta 192)
	}
	if exists(p.Path) {
		if text, ok := readText(p.Path); ok && len(hitsIn(terms, text)) > 0 {
			return "rest"
		}
	}
	return "geloescht"
}

func (e *env) jobDsgvoClose(raw json.RawMessage) (jobResult, error) {
	var load dsgvoLoad
	if err := json.Unmarshal(raw, &load); err != nil || load.Request <= 0 {
		return jobResult{}, fmt.Errorf("Anfrage unvollständig")
	}
	if err := os.Remove(e.dsgvoFile(load.Request)); err != nil && !os.IsNotExist(err) {
		return jobResult{}, err
	}
	e.say("Datenschutz-Anfrage %d: abgeschlossen, Fundliste gelöscht", load.Request)
	return jobResult{Done: true, Result: map[string]bool{"ok": true}}, nil
}
