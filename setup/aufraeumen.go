package main

// Chats deleted by themselves (docs/plan-loeschen-dsgvo.md, stage 3; brain-setup 0.35.0). A chat
// nobody used for the period (Einstellungen »Chats aufräumen«, the manifest's `aufbewahrung` as the
// default) goes into the wastebasket with its work files – its results stay unless the user or
// the manifest says otherwise. The update service does it once a day, not the window: it runs
// without a window too.
//
//   - Last use: the newest of opencode's updated, viewed, idle and created, and when the window
//     last showed the chat (chats-geoeffnet.json). Archived chats and the hidden runs of the
//     KI-Applikationen count alike; sub-chats go with their chat.
//   - Never without notice: a chat is deleted at the earliest 7 days after it was first seen as
//     due within 7 days (the chat list says »wird am … gelöscht«). That covers a device that was
//     off for a while, a period shortened centrally and the first day with a period at all.
//   - Not: a chat marked »Behalten« (chats-behalten.json), one that works or waits, one used in
//     the last 24 hours, one whose last use lies in the future (a wrong clock).
//   - At most 200 a day; then the wastebasket loses what is older than its days.
// Without the manifest's block and without an own setting nothing is deleted.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// retention: the manifest's block `aufbewahrung`.
type retention struct {
	Chats          string `json:"chats"`          // "<n>d|w|m|y" or "nie"
	Arbeitsdateien string `json:"arbeitsdateien"` // loeschen | behalten
	Ergebnisse     string `json:"ergebnisse"`     // behalten | loeschen
	PapierkorbTage int    `json:"papierkorbTage"`
	Hoechstens     string `json:"hoechstens"` // the longest period a user may choose ("" free, "nie" allowed)
	Festgelegt     bool   `json:"festgelegt"` // the user changes nothing
}

// cleanupRule: what holds on this device.
type cleanupRule struct {
	Period  string `json:"frist"` // "" or "nie": no deletion
	Work    bool   `json:"arbeitsdateien"`
	Results bool   `json:"ergebnisse"`
	BinDays int    `json:"papierkorbTage"`
	Fixed   bool   `json:"festgelegt"`
	Max     string `json:"hoechstens,omitempty"`
	Default string `json:"vorgabe,omitempty"` // the manifest's period, for »wie vorgegeben«
	Own     bool   `json:"eigen"`             // the user chose the period
}

const (
	cleanupNotice  = 7 * 24 * time.Hour
	cleanupRecent  = 24 * time.Hour
	cleanupMax     = 200
	cleanupBinDays = 30
)

var periodPattern = regexp.MustCompile(`^(\d{1,4})\s*(min|d|w|m|y)$`)

// addPeriod: t plus the period (months and years by the calendar); ok false for "nie" or nonsense.
func addPeriod(t time.Time, period string) (time.Time, bool) {
	m := periodPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(period)))
	if m == nil {
		return t, false
	}
	n, _ := strconv.Atoi(m[1])
	if n <= 0 {
		return t, false
	}
	switch m[2] {
	case "min":
		return t.Add(time.Duration(n) * time.Minute), true
	case "d":
		return t.AddDate(0, 0, n), true
	case "w":
		return t.AddDate(0, 0, 7*n), true
	case "m":
		return t.AddDate(0, n, 0), true
	default:
		return t.AddDate(n, 0, 0), true
	}
}

// longer: whether period a is longer than b ("nie" the longest).
func longer(a, b string) bool {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ta, oka := addPeriod(base, a)
	tb, okb := addPeriod(base, b)
	switch {
	case !okb:
		return false
	case !oka:
		return true
	}
	return ta.After(tb)
}

// cleanupRuleOf: the manifest's block and the user's settings together.
func cleanupRuleOf(r *retention, s *settings) cleanupRule {
	rule := cleanupRule{Work: true, BinDays: cleanupBinDays}
	if r != nil {
		rule.Period, rule.Default, rule.Fixed, rule.Max = r.Chats, r.Chats, r.Festgelegt, r.Hoechstens
		rule.Work = r.Arbeitsdateien != "behalten"
		rule.Results = r.Ergebnisse == "loeschen"
		if r.PapierkorbTage > 0 {
			rule.BinDays = r.PapierkorbTage
		}
	}
	if rule.Fixed || s == nil {
		return rule
	}
	if s.ChatRetention != "" {
		rule.Period, rule.Own = s.ChatRetention, true
	}
	if s.ChatWork != "" {
		rule.Work = s.ChatWork != "behalten"
	}
	if s.ChatResults != "" {
		rule.Results = s.ChatResults == "loeschen"
	}
	if rule.Max != "" && longer(rule.Period, rule.Max) {
		rule.Period = rule.Max
	}
	return rule
}

// cleanupState: ~/.brain-setup/aufraeumen.json.
type cleanupState struct {
	Next    string            `json:"next,omitempty"`
	Noticed map[string]string `json:"noticed,omitempty"` // chat → when first seen due within 7 days
	Told    string            `json:"told,omitempty"`    // the day the last notice went out
}

func (e *env) cleanupFile() string { return filepath.Join(e.base, "aufraeumen.json") }
func (e *env) keptFile() string    { return filepath.Join(e.base, "chats-behalten.json") }
func (e *env) openedFile() string  { return filepath.Join(e.base, "chats-geoeffnet.json") }

func (e *env) loadCleanup() cleanupState {
	var c cleanupState
	if data, err := os.ReadFile(e.cleanupFile()); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	if c.Noticed == nil {
		c.Noticed = map[string]string{}
	}
	return c
}

func (e *env) saveCleanup(c cleanupState) { writeJSON(e.cleanupFile(), &c) }

// keptChats: the chats marked »Behalten«.
func (e *env) keptChats() map[string]bool {
	m := map[string]bool{}
	var list []string
	if data, err := os.ReadFile(e.keptFile()); err == nil && json.Unmarshal(data, &list) == nil {
		for _, id := range list {
			m[id] = true
		}
	}
	return m
}

func (e *env) setKept(id string, keep bool) error {
	if !chatIDSafe.MatchString(id) {
		return fmt.Errorf("unbekannter Chat")
	}
	m := e.keptChats()
	if keep {
		m[id] = true
	} else {
		delete(m, id)
	}
	list := make([]string, 0, len(m))
	for k := range m {
		list = append(list, k)
	}
	sort.Strings(list)
	return writeJSON(e.keptFile(), list)
}

// chatOpened notes that the window showed the chat now.
func (e *env) chatOpened(id string) {
	if !chatIDSafe.MatchString(id) {
		return
	}
	m := e.openedChats()
	m[id] = e.now().UnixMilli()
	if len(m) > 5000 {
		// the oldest go
		type pair struct {
			id string
			at int64
		}
		var all []pair
		for k, v := range m {
			all = append(all, pair{k, v})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].at > all[j].at })
		m = map[string]int64{}
		for _, p := range all[:4000] {
			m[p.id] = p.at
		}
	}
	_ = writeJSON(e.openedFile(), m)
}

func (e *env) openedChats() map[string]int64 {
	m := map[string]int64{}
	if data, err := os.ReadFile(e.openedFile()); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

// lastUse of a chat (ms).
func lastUse(s ocSession, opened map[string]int64) int64 {
	return max(s.Time.Updated, s.Time.Viewed, s.Time.Idle, s.Time.Created, opened[s.ID])
}

// chatDue: when a chat used at `used` (ms) is due under the period; ok false when never.
func chatDue(used int64, period string) (time.Time, bool) {
	if used <= 0 {
		return time.Time{}, false
	}
	return addPeriod(time.UnixMilli(used), period)
}

// cleanupTestPeriod: on a device of the test channel ~/.brain-setup/aufraeumen-test.json may set
// the period and the notice in minutes, so the acceptance does not wait for weeks.
func (e *env) cleanupTest() (period string, notice time.Duration, ok bool) {
	if e.loadSettings().Channel != "beta" {
		return "", 0, false
	}
	var t struct {
		Minutes       int `json:"minuten"`
		NoticeMinutes int `json:"ankuendigung_minuten"`
	}
	data, err := os.ReadFile(filepath.Join(e.base, "aufraeumen-test.json"))
	if err != nil || json.Unmarshal(data, &t) != nil || t.Minutes <= 0 {
		return "", 0, false
	}
	return fmt.Sprintf("%dmin", t.Minutes), time.Duration(t.NoticeMinutes) * time.Minute, true
}

// allChats: every top chat, archived or not.
func (e *env) allChats() ([]ocSession, error) {
	var all []ocSession
	for _, archived := range []string{"false", "true"} {
		var list []ocSession
		if err := e.oc("GET", "/api/session?limit=400&order=desc&archived="+archived+"&parentID=null", nil, &list); err != nil {
			return nil, err
		}
		for _, s := range list {
			if s.ParentID == "" {
				all = append(all, s)
			}
		}
	}
	return all, nil
}

// cleanupPlan: the chats due now and those that will be within the notice, with their dates.
type cleanupItem struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Due   time.Time `json:"due"` // when it goes at the earliest
}

// planCleanup works out what goes (now) and what is announced; it updates c.Noticed.
func (e *env) planCleanup(chats []ocSession, rule cleanupRule, c *cleanupState, now time.Time) (due, soon []cleanupItem) {
	period, notice := rule.Period, cleanupNotice
	if p, n, ok := e.cleanupTest(); ok {
		period, notice = p, n
	}
	kept, opened := e.keptChats(), e.openedChats()
	seen := map[string]bool{}
	for _, s := range chats {
		if setup, _ := s.Metadata["setup"].(bool); setup || kept[s.ID] {
			continue
		}
		used := lastUse(s, opened)
		at, ok := chatDue(used, period)
		if !ok || used > now.UnixMilli() {
			continue
		}
		if now.Before(at.Add(-notice)) {
			continue
		}
		seen[s.ID] = true
		first, err := time.Parse(time.RFC3339, c.Noticed[s.ID])
		if err != nil {
			first = now
			c.Noticed[s.ID] = now.Format(time.RFC3339)
		}
		when := at
		if first.Add(notice).After(when) {
			when = first.Add(notice)
		}
		if recent := time.UnixMilli(used).Add(min(cleanupRecent, notice)); recent.After(when) {
			when = recent
		}
		item := cleanupItem{ID: s.ID, Title: s.Title, Due: when}
		if now.Before(when) {
			soon = append(soon, item)
		} else {
			due = append(due, item)
		}
	}
	for id := range c.Noticed {
		if !seen[id] {
			delete(c.Noticed, id)
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].Due.Before(due[j].Due) })
	sort.Slice(soon, func(i, j int) bool { return soon[i].Due.Before(soon[j].Due) })
	return due, soon
}

// cleanup is the daily run: delete what is due, announce what comes, empty the wastebasket.
func (e *env) cleanup(m *manifest) (deleted int, soon []cleanupItem, err error) {
	var r *retention
	if m != nil {
		r = m.Aufbewahrung
	}
	rule := cleanupRuleOf(r, e.loadSettings())
	now := e.now()
	c := e.loadCleanup()
	defer func() { e.saveCleanup(c) }()
	e.tidyBin(rule.BinDays, now)
	if n := e.tidyShellOutputs(now); n > 0 {
		e.say("Alte Befehlsausgaben entfernt: %d", n)
	}
	chats, err := e.allChats()
	if err == nil {
		if n := e.tidyTemp(now); n > 0 {
			e.say("Temporäre Ordner gelöschter Chats entfernt: %d", n)
		}
		e.pruneChatFiles(chats, now)
		e.pruneSecFiles(chats, now)
	}
	if _, _, test := e.cleanupTest(); !test {
		if _, ok := addPeriod(now, rule.Period); !ok {
			c.Noticed = map[string]string{}
			return 0, nil, nil
		}
	}
	if err != nil {
		return 0, nil, err
	}
	due, soon := e.planCleanup(chats, rule, &c, now)
	runs := e.loadRuns()
	for i, item := range due {
		if i >= cleanupMax {
			break
		}
		if _, err := e.deleteChat(item.ID, chatDeleteHow{Bin: true, Work: rule.Work, Results: rule.Results}, runs); err != nil {
			continue // working, or gone meanwhile: tomorrow again
		}
		delete(c.Noticed, item.ID)
		deleted++
	}
	return deleted, soon, nil
}

// pruneChatFiles removes the notes (chats/<id>.json: results, folders) of chats the service no
// longer has – deleted past the window (another program, the acceptance clean-up). A day old at
// least: a chat just made may not be listed yet (mac-test, Beta 187).
func (e *env) pruneChatFiles(chats []ocSession, now time.Time) {
	have := map[string]bool{}
	for _, s := range chats {
		have[s.ID] = true
	}
	files, _ := filepath.Glob(filepath.Join(e.chatFilesDir(), "*.json"))
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		if have[id] || !strings.HasPrefix(id, "ses_") {
			continue
		}
		if info, err := os.Stat(f); err == nil && now.Sub(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(f)
		}
	}
}

// tidyBin removes the day folders of the wastebasket older than days.
func (e *env) tidyBin(days int, now time.Time) {
	if days <= 0 {
		days = cleanupBinDays
	}
	names, err := os.ReadDir(e.binDir())
	if err != nil {
		return
	}
	limit := now.AddDate(0, 0, -days)
	for _, d := range names {
		day, err := time.ParseInLocation("2006-01-02", d.Name(), time.Local)
		if err == nil && d.IsDir() && day.Before(limit) {
			_ = os.RemoveAll(filepath.Join(e.binDir(), d.Name()))
		}
	}
}

// ---- the wastebasket page --------------------------------------------------------------------

// binEntry: one folder of the wastebasket.
type binEntry struct {
	Path   string   `json:"pfad"` // relative: <day>/<time>-<n>
	Kind   string   `json:"art"`  // chat | dateien
	Title  string   `json:"titel,omitempty"`
	When   string   `json:"zeit"`
	Places []string `json:"orte"`
	Chat   string   `json:"chat,omitempty"`
}

var binPath = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}/\d{6}-\d{1,3}$`)

func (e *env) binList() []binEntry {
	out := []binEntry{}
	days, _ := os.ReadDir(e.binDir())
	for _, d := range days {
		if !d.IsDir() {
			continue
		}
		items, _ := os.ReadDir(filepath.Join(e.binDir(), d.Name()))
		for _, it := range items {
			rel := d.Name() + "/" + it.Name()
			if !binPath.MatchString(rel) {
				continue
			}
			var list struct {
				Zeit    string `json:"zeit"`
				Chat    string `json:"chat"`
				Art     string `json:"art"`
				Titel   string `json:"titel"`
				Dateien []struct {
					Ort string `json:"ort"`
				} `json:"dateien"`
			}
			data, err := os.ReadFile(filepath.Join(e.binDir(), d.Name(), it.Name(), "liste.json"))
			if err != nil || json.Unmarshal(data, &list) != nil {
				continue
			}
			entry := binEntry{Path: rel, Kind: "dateien", When: list.Zeit, Chat: list.Chat, Title: list.Titel}
			if list.Art == "chat" {
				entry.Kind = "chat"
			}
			for _, f := range list.Dateien {
				entry.Places = append(entry.Places, f.Ort)
			}
			out = append(out, entry)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].When > out[j].When })
	return out
}

// binRestore puts an entry back: a chat with `opencode session import` (its sub-chats too), the
// files to their places – a place taken by now gets the file under a new name. The entry goes.
func (e *env) binRestore(rel string) (string, error) {
	if !binPath.MatchString(rel) {
		return "", fmt.Errorf("unbekannter Eintrag")
	}
	folder := filepath.Join(e.binDir(), filepath.FromSlash(rel))
	var list struct {
		Art     string `json:"art"`
		Chat    string `json:"chat"`
		Ordner  string `json:"ordner"`
		Dateien []struct {
			Datei string `json:"datei"`
			Ort   string `json:"ort"`
		} `json:"dateien"`
	}
	data, err := os.ReadFile(filepath.Join(folder, "liste.json"))
	if err != nil || json.Unmarshal(data, &list) != nil {
		return "", fmt.Errorf("Eintrag nicht lesbar")
	}
	if list.Art == "chat" {
		dir := filepath.FromSlash(list.Ordner)
		if dir == "" || !filepath.IsAbs(dir) {
			dir = e.home
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		files := []string{filepath.Join(folder, "chat.json")}
		kids, _ := filepath.Glob(filepath.Join(folder, "kinder", "*.json"))
		files = append(files, kids...)
		for _, f := range files {
			if out, err := e.run(2*time.Minute, e.cliPath(), "session", "import", "--directory", dir, f); err != nil {
				return "", fmt.Errorf("Der Chat ließ sich nicht wiederherstellen: %s", strings.TrimSpace(lastLine(out, err)))
			}
		}
		// its »Sicherheit« back where the plugin keeps it (sicherheit.go)
		e.secFromBin(folder, list.Chat)
		e.belFromBin(folder, list.Chat)
		// used now: the automatic deletion starts anew for it
		e.chatOpened(list.Chat)
	}
	restored := 0
	for _, f := range list.Dateien {
		target := filepath.FromSlash(f.Ort)
		if !filepath.IsAbs(target) {
			continue
		}
		if exists(target) {
			target = freeName(target)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			continue
		}
		if err := copyTree(filepath.Join(folder, f.Datei), target); err == nil {
			restored++
		}
	}
	_ = os.RemoveAll(folder)
	if list.Art == "chat" {
		return list.Chat, nil
	}
	return "", nil
}

// binDelete removes an entry for good.
func (e *env) binDelete(rel string) error {
	if !binPath.MatchString(rel) {
		return fmt.Errorf("unbekannter Eintrag")
	}
	return os.RemoveAll(filepath.Join(e.binDir(), filepath.FromSlash(rel)))
}

// freeName: »Brief.docx« → »Brief (wiederhergestellt).docx«, then » 2« …
func freeName(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for n := 1; n < 100; n++ {
		suffix := " (wiederhergestellt)"
		if n > 1 {
			suffix = fmt.Sprintf(" (wiederhergestellt %d)", n)
		}
		if p := base + suffix + ext; !exists(p) {
			return p
		}
	}
	return base + " (wiederhergestellt " + strconv.FormatInt(time.Now().UnixNano(), 36) + ")" + ext
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return err.Error()
}

// ---- the window --------------------------------------------------------------------------------

// cleanupSet: what the window changes (nil fields stay).
type cleanupSet struct {
	Period  *string `json:"frist,omitempty"` // "" back to the manifest's, "nie", "30d" …
	Work    *bool   `json:"arbeitsdateien,omitempty"`
	Results *bool   `json:"ergebnisse,omitempty"`
}

func (a *appServer) retentionBlock() *retention {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status == nil || a.status.manifest == nil {
		return nil
	}
	return a.status.manifest.Aufbewahrung
}

// chatDues: for the chat list, the chats with a deletion date within the notice and the kept ones.
func (a *appServer) chatDues(list []ocSession) (map[string]string, map[string]bool) {
	e := a.base
	rule := cleanupRuleOf(a.retentionBlock(), e.loadSettings())
	c := e.loadCleanup()
	_, soon := e.planCleanup(list, rule, &c, e.now())
	out := map[string]string{}
	for _, it := range soon {
		out[it.ID] = it.Due.Format(time.RFC3339)
	}
	return out, e.keptChats()
}

func (a *appServer) cleanupCall(w http.ResponseWriter, path string, req request) {
	e := a.base
	switch path {
	case "cleanup":
		if set := req.Cleanup; set != nil {
			block := a.retentionBlock()
			if block != nil && block.Festgelegt {
				fail(w, 403, "Ihre Verwaltung hat das festgelegt.")
				return
			}
			defer e.lockSettings()()
			s := e.loadSettings()
			if set.Period != nil {
				p := strings.TrimSpace(*set.Period)
				if _, ok := addPeriod(time.Now(), p); !ok && p != "" && p != "nie" {
					fail(w, 400, "Bitte eine Frist wählen.")
					return
				}
				if block != nil && block.Hoechstens != "" && longer(p, block.Hoechstens) && p != "" {
					fail(w, 400, "Ihre Verwaltung erlaubt höchstens "+periodText(block.Hoechstens)+".")
					return
				}
				s.ChatRetention = p
			}
			if set.Work != nil {
				s.ChatWork = map[bool]string{true: "loeschen", false: "behalten"}[*set.Work]
			}
			if set.Results != nil {
				s.ChatResults = map[bool]string{true: "loeschen", false: "behalten"}[*set.Results]
			}
			if err := e.saveSettings(s); err != nil {
				fail(w, 500, err.Error())
				return
			}
		}
		answer(w, 200, cleanupRuleOf(a.retentionBlock(), e.loadSettings()))
	case "chat/behalten":
		if err := e.setKept(req.ID, req.What != "off"); err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
	case "chat/opened":
		e.chatOpened(req.ID)
		answer(w, 200, map[string]bool{"ok": true})
	case "bin":
		answer(w, 200, map[string]any{"eintraege": e.binList()})
	case "bin/restore":
		id, err := e.binRestore(req.Key)
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		answer(w, 200, map[string]string{"chat": id})
	case "bin/delete":
		if err := e.binDelete(req.Key); err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
	}
}

// periodText: »30 Tage«, »3 Monate«, »nie«.
func periodText(p string) string {
	m := periodPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(p)))
	if m == nil {
		return "nie"
	}
	n, _ := strconv.Atoi(m[1])
	units := map[string][2]string{"min": {"Minute", "Minuten"}, "d": {"Tag", "Tage"}, "w": {"Woche", "Wochen"}, "m": {"Monat", "Monate"}, "y": {"Jahr", "Jahre"}}[m[2]]
	if n == 1 {
		return "1 " + units[0]
	}
	return m[1] + " " + units[1]
}
