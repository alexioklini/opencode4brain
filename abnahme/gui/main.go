// abnahme-gui operates the Brain-Agent window of a test VM like a person, from the iMac host,
// through the osmates command line: it finds buttons, tabs and fields by their visible text (the
// guest's accessibility elements first, else the text on the screen), clicks them with the frame of
// the screenshot, types, presses keys, picks files in the system's dialog and waits for text. Each
// step is printed as it happens and leaves a screenshot. The result is checked in the guest by
// abnahme.py (--vorbereite before, --pruefe after), which reads the job the window started.
//
//	abnahme-gui --vm win-test --plattform windows --fall uebersetzungen/gui-text-apple --aus ~/abnahme-aus
//	abnahme-gui --liste uebersetzungen
//	abnahme-gui … --bericht ~/.abnahme-bericht   also to the router's page »Tests« (bericht.go)
//
// No coordinates are written down anywhere: a step names what a person reads on the screen.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"opencode4brain/abnahme"
)

type caseDef struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	Plat     string           `json:"platforms"`
	Requires []string         `json:"requires"`
	Limit    int              `json:"limit_s"`
	Expected string           `json:"expected"`
	Code     string           `json:"code"`
	Pruefe   string           `json:"pruefe"`
	Args     map[string]any   `json:"args"`
	Steps    []map[string]any `json:"schritte"`
	// Bekannt: a known problem by platform (»mac«, »windows«, »alle«): a failure of this case is
	// reported as »bekannt«, not as FEHLER, and does not hold up the release (abnahme/README.md)
	Bekannt map[string]string `json:"bekannt"`
}

// Kinds of steps (the first key of a step that is one of them).
var stepKinds = []string{"fenster", "vorn", "klicke", "textfeld", "tippe", "taste", "datei_waehlen", "warte_auf_text", "warte_bis_weg",
	"pruefe_text", "pruefe_nicht", "pii_antwort", "screenshot", "warte", "warte_antwort", "ordner_waehlen", "modell", "nachricht", "menue_am_chat", "scrolle_zu", "rad_bis"}

// models: the names the chat's model button may show (the router's names without suffixes, stable 63)
var models = []string{"Rhapsody", "Canto", "Epos", "Lyric", "Saga", "Ballad", "Elegy"}

func stepKind(s map[string]any) string {
	for _, k := range stepKinds {
		if _, ok := s[k]; ok {
			return k
		}
	}
	return ""
}

// ---- osmates -----------------------------------------------------------------------------------

type osm struct {
	bin, vm string
}

func (o osm) run(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, o.bin, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if lines := strings.Split(msg, "\n"); len(lines) > 0 {
			msg = lines[len(lines)-1]
		}
		if ctx.Err() != nil {
			msg = "nach " + timeout.String() + " ohne Antwort"
		}
		return out.String(), fmt.Errorf("osmates %s: %v %s", args[0]+" "+args[1], err, msg)
	}
	return out.String(), nil
}

var frameRE = regexp.MustCompile(`(?i)"?frame(?:Id)?"?\s*[:=]?\s*"?([A-Za-z0-9._:-]+)`)

// screenshot saves the screen and gives the frame its coordinates belong to.
func (o osm) screenshot(path string) (string, error) {
	out, err := o.run(60*time.Second, "vm", "screenshot", o.vm, "--output", path)
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	var j struct {
		FrameID string `json:"frameId"`
	}
	if json.Unmarshal([]byte(out), &j) == nil && j.FrameID != "" {
		return j.FrameID, nil
	}
	if m := frameRE.FindStringSubmatch(out); m != nil {
		return m[1], nil
	}
	if f := strings.Fields(out); len(f) > 0 {
		return f[len(f)-1], nil
	}
	return "", errors.New("osmates vm screenshot: kein Frame")
}

type textBox struct {
	Text   string `json:"text"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// textTimes: how long each look at the screen took (Bildschirmfoto + Texterkennung), for the report.
var textTimes []time.Duration

func (o osm) text() ([]textBox, error) {
	start := time.Now()
	out, err := o.run(60*time.Second, "vm", "text", o.vm, "--json")
	textTimes = append(textTimes, time.Since(start))
	if err != nil {
		return nil, err
	}
	var boxes []textBox
	if err := json.Unmarshal([]byte(out), &boxes); err != nil {
		return nil, fmt.Errorf("osmates vm text: %v", err)
	}
	for i := range boxes {
		boxes[i].Text = readQ(boxes[i].Text)
	}
	return boxes, nil
}

// readQ: win-test's text recognition reads the bold heading »Quellen« as »Ouellen« (Beta 301 and 303:
// gremium, tiefe-kompakt). No word begins with »Oue«, »Oua«, »Oui« or »Ouo«; »Outlook« stays.
var ouRE = regexp.MustCompile(`(^|[^\p{L}])Ou([aeio])`)

func readQ(line string) string { return ouRE.ReplaceAllString(line, "${1}Qu$2") }

type element struct {
	App   string `json:"app"`   // only on a window (depth 0): the program it belongs to
	Depth int    `json:"depth"` // 0 = a window; its controls follow it
	Ref   string `json:"ref"`
	Role  string `json:"role"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Box   *struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"box"`
}

func (o osm) elements() ([]element, error) {
	out, err := o.run(30*time.Second, "vm", "elements", o.vm, "--scope", "screen", "--mode", "interactive", "--json")
	if err != nil {
		return nil, err
	}
	var res struct {
		Tree struct {
			Elements []element `json:"elements"`
		} `json:"tree"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return nil, err
	}
	return ownWindows(res.Tree.Elements), nil
}

// ownWindows keeps the controls of Brain Agent's own windows (and of Hex, which records for it, and
// of the system's file dialog it opens). The list covers every window on the screen: mac-test took
// »Antworten« of Apple Mail (Beta 291) and »Abbrechen« of Apple's installer (Beta 294) for a button of
// the app behind which they stood. A list that names no program is left as it is.
func ownWindows(els []element) []element {
	named := false
	for _, e := range els {
		named = named || (e.Depth == 0 && e.App != "")
	}
	if !named {
		return els
	}
	out, own := []element{}, false
	for _, e := range els {
		if e.Depth == 0 {
			own = ownApp(e.App)
		}
		if own {
			out = append(out, e)
		}
	}
	return out
}

func ownApp(app string) bool {
	a := strings.ToLower(app)
	return strings.HasPrefix(a, "brain setup") || strings.HasPrefix(a, "brain-setup") || a == "hex" || a == "hex.exe" ||
		strings.Contains(a, "openandsavepanel") || a == "pickerhost.exe" ||
		a == "msedgewebview2.exe" // the window's own hints and lists on Windows (Beta 295, win-test)
}

// ---- finding what a person reads ---------------------------------------------------------------

// iconBefore: what stands before a menu entry's name is only its icon as the recognition reads it –
// one character and a space (beta 242, win-test: the bin before »Löschen …« was read »f«, the line
// »f Löschen ...« did not count as starting with the entry)
func iconBefore(s string) bool {
	return strings.HasSuffix(s, " ") && utf8.RuneCountInString(strings.TrimSpace(s)) == 1
}

func norm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "…"), "...")
	return strings.Join(strings.Fields(s), " ")
}

var roles = map[string][]string{
	"reiter":  {"tab", "radiobutton", "button"},
	"knopf":   {"button", "menuitem", "link"},
	"auswahl": {"combobox", "popupbutton", "menubutton", "button", "listbox"},
	"feld":    {"textbox", "textfield", "textarea", "searchbox"},
	"eintrag": {"menuitem", "option", "listitem", "row", "cell", "checkbox"},
}

type hit struct {
	x, y int
	how  string
	left int // the left edge of the element or of the word: where a row's checkbox is measured from
}

// find gives the place of target: an accessibility element with this name (and role), else a line
// of the screen's text (exact first, else the part of a longer line, by its share of the line).
func find(els []element, boxes []textBox, target, role string, pick string, nr int, below ...int) (hit, bool) {
	// »rechtes-wort«: like »rechtes«, but a line counts only with the target as a word in its own
	// case (beta 105, mac-test: »Wissen« hit the chat's line »Verschoben nach …/skills-wissen/arbeit«)
	word := pick == "rechtes-wort" || pick == "letztes-wort"
	// »letztes« with »wort«: elements too count only with the target as a word of its own. The marker
	// below an answer is an element named »… 2 ohne Quellenangabe«: it was clicked instead of the
	// heading »Quellen«, and its popover hid the answer (gremium, mac-test, Beta 296)
	wordEls := pick == "letztes-wort"
	pick = strings.TrimSuffix(pick, "-wort")
	want := norm(target)
	// a menu entry that opens a dialog (»Löschen …«): a partial hit only at the start of a name or line
	// (win-test, Beta 211: »löschen« hit »Behalten (nicht automatisch löschen)«)
	t := strings.TrimSpace(target)
	lead := strings.HasSuffix(t, "…") || strings.HasSuffix(t, "...")
	partOK := func(name string) bool {
		if lead {
			return strings.HasPrefix(name, want)
		}
		return strings.Contains(name, want)
	}
	okRole := func(r string) bool {
		if role == "" {
			return true
		}
		for _, x := range roles[strings.ToLower(role)] {
			if strings.EqualFold(r, x) {
				return true
			}
		}
		return false
	}
	var exact, part []hit
	for _, e := range els {
		if e.Box == nil || e.Box.Width == 0 || !okRole(e.Role) {
			continue
		}
		// a row of a list, never the search field that holds the same text (acceptance beta 73: the
		// driver typed the value into the review's search and clicked the field, not the row)
		if pick == "zeile" && slices.ContainsFunc(roles["feld"], func(x string) bool { return strings.EqualFold(e.Role, x) }) {
			continue
		}
		h := hit{e.Box.X + e.Box.Width/2, e.Box.Y + e.Box.Height/2, "Element " + e.Role, e.Box.X}
		if norm(e.Name) == want || (e.Value != "" && norm(e.Value) == want) {
			exact = append(exact, h)
		} else if partOK(norm(e.Name)) && (!wordEls || wordIn(e.Name, target)) {
			part = append(part, h)
		}
	}
	// »linkes«: the sidebar – elements and screen text alike, the one furthest left (beta 84, win-test:
	// the page's own button »Einstellungen« was an element, the sidebar entry only text)
	// »rechtes« likewise (beta 104, mac-test: the exact »Persönlicher Ordner« under the new chat in
	// the sidebar won over the bar above the chat, which the text recognition reads as
	// »• Persönlicher Ordner v«)
	if len(exact) == 0 || pick == "linkes" || pick == "rechtes" {
		for _, b := range boxes {
			line := norm(b.Text)
			if line == want {
				exact = append(exact, hit{b.X + b.Width/2, b.Y + b.Height/2, "Text", b.X})
			} else if i := strings.Index(line, want); i >= 0 && (!word || wordIn(b.Text, target)) && (!lead || i == 0 || iconBefore(line[:i])) {
				// the share of the line before and in the word, by characters
				n := utf8.RuneCountInString(line)
				before, w := utf8.RuneCountInString(line[:i]), utf8.RuneCountInString(want)
				x := b.X + b.Width*(2*before+w)/(2*max(n, 1))
				part = append(part, hit{x, b.Y + b.Height/2, "Text (Teil einer Zeile)", b.X + b.Width*before/max(n, 1)})
			}
		}
	}
	// nothing as written: a line as the recognition may read it (ocrFold), the middle of the line's
	// part by its share – not for a word in its own case or a menu entry's start
	if want := ocrFold(target); len(exact) == 0 && len(part) == 0 && !word && !lead && utf8.RuneCountInString(want) >= ocrFoldMin {
		for _, b := range boxes {
			line := ocrFold(b.Text)
			if i := strings.Index(line, want); i >= 0 {
				n := utf8.RuneCountInString(line)
				before, w := utf8.RuneCountInString(line[:i]), utf8.RuneCountInString(want)
				x := b.X + b.Width*(2*before+w)/(2*max(n, 1))
				part = append(part, hit{x, b.Y + b.Height/2, "Text (wie die Texterkennung ihn liest)", b.X + b.Width*before/max(n, 1)})
			}
		}
	}
	// still nothing: a whole line that is the target without its first letter – the recognition
	// drops a capital beside an icon (beta 241, mac-test: the row »Infografik« under the star of the
	// skills popup was read »nfografik«); only the whole line, so a word inside another never counts
	if want := ocrFold(target); len(exact) == 0 && len(part) == 0 && !lead && utf8.RuneCountInString(want) > ocrFoldMin+2 {
		_, size := utf8.DecodeRuneInString(want)
		for _, b := range boxes {
			if line := ocrFold(b.Text); line == want[size:] {
				part = append(part, hit{b.X + b.Width/2, b.Y + b.Height/2, "Text (erster Buchstabe nicht erkannt)", b.X})
			}
		}
	}
	if len(below) > 0 { // only what lies below this line of the screen
		keep := func(l []hit) []hit {
			return slices.DeleteFunc(l, func(h hit) bool { return h.y <= below[0] })
		}
		exact, part = keep(exact), keep(part)
	}
	list := exact
	if len(list) == 0 || pick == "linkes" || pick == "rechtes" {
		list = append(append([]hit{}, exact...), part...)
	}
	if len(list) == 0 {
		return hit{}, false
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].y != list[j].y {
			return list[i].y < list[j].y
		}
		return list[i].x < list[j].x
	})
	switch {
	case nr > 0 && nr <= len(list):
		return list[nr-1], true
	case pick == "letztes":
		return list[len(list)-1], true
	case pick == "zeile": // below the table's header the first: the row, not a context line under it (beta 78)
		return list[0], true
	case pick == "linkes":
		best := list[0]
		for _, h := range list[1:] {
			if h.left < best.left {
				best = h
			}
		}
		return best, true
	case pick == "rechtes": // a dialog in the middle, not the sidebar on the left
		best := list[0]
		for _, h := range list[1:] {
			if h.x > best.x {
				best = h
			}
		}
		return best, true
	}
	return list[0], true
}

// newText: the lines of boxes that were not on the screen in base (same text, about the same place).
func newText(boxes, base []textBox) []textBox {
	out := make([]textBox, 0, len(boxes))
	for _, b := range boxes {
		// the same line, or what is left of it beside the popup (a part of it, read anew)
		old := slices.ContainsFunc(base, func(o textBox) bool {
			if abs(o.Y-b.Y) > 16 || o.X > b.X+b.Width || b.X > o.X+o.Width {
				return false
			}
			a, c := norm(o.Text), norm(b.Text)
			return a == c || (c != "" && strings.Contains(a, c)) || (a != "" && strings.Contains(c, a))
		})
		if !old {
			out = append(out, b)
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// A question of the system (macOS: »Darf „Brain Setup“ auf dein Mikrofon zugreifen?«, Windows:
// »… auf Ihr Mikrofon zugreifen?«) takes the focus: the driver never answers it (the answer would
// stay for the app), it stops with a clear message.
// fileDialog: the title of the app's own file dialog (macOS and Windows).
const fileDialog = "Datei für Brain-Agent wählen"

// folderDialog: the same for a folder (»Anderer Ordner …« of a chat).
const folderDialog = "Ordner für Brain-Agent wählen"

// Outlook's object model guard counts too: »Ein Programm versucht, auf E-Mail-Adressinformationen
// zuzugreifen …« (mail-kalender on win-test; English: »A program is trying to access …«)
var promptRE = regexp.MustCompile(`(?i)(darf .{0,80}(zugreifen|steuern)|möchte .{0,80}(zugreifen|steuern)|would like to (access|control)|nicht erlauben|don.t allow|versucht, auf .{0,80}zuzugreifen|program is trying to access)`)

var (
	promptOwnVoice = regexp.MustCompile(`(?i)(^|[^\p{L}])(ich|wir)\s+$`)
	promptNegated  = regexp.MustCompile(`(?i)[^\p{L}](nicht|keine?[mnrs]?)[^\p{L}]`)
)

// promptStatement: a sentence of an answer in the chat, not a question of the system (win-test, Beta
// 319: »Ich darf die Seite deshalb nicht öffnen und auch nicht auf anderem Weg darauf zugreifen.« stopped
// 14 cases). Only what the system never writes: somebody speaks of himself (»ich darf …«, »wir möchten«),
// or a »darf« in the middle of a sentence that is denied and ends without a question mark. The
// system asks »Darf … zugreifen?«; its buttons (»Nicht erlauben«) and the other forms count as before.
func promptStatement(before, hit, after string) bool {
	low := strings.ToLower(hit)
	if !strings.HasPrefix(low, "darf") && !strings.HasPrefix(low, "möchte") {
		return false
	}
	if promptOwnVoice.MatchString(before) {
		return true
	}
	return strings.HasPrefix(hit, "darf") && promptNegated.MatchString(hit) && !strings.Contains(hit, "?") && !strings.HasPrefix(strings.TrimSpace(after), "?")
}

// systemPrompt: the question on the screen (its lines read as one text, the text recognition
// splits it), "" when there is none.
func systemPrompt(boxes []textBox) string {
	parts := make([]string, len(boxes))
	for i, b := range boxes {
		parts[i] = strings.TrimSpace(b.Text)
	}
	all := strings.Join(parts, " ")
	from := 0
	for {
		loc := promptRE.FindStringIndex(all[from:])
		if loc == nil {
			return ""
		}
		start, end := from+loc[0], from+loc[1]
		if !promptStatement(all[:start], all[start:end], all[end:]) {
			from = start
			break
		}
		// go on right behind its first word: a real question may begin inside the match
		_, n := utf8.DecodeRuneInString(all[start:])
		from = start + n
	}
	rest := all[from:]
	if i := strings.Index(rest, "?"); i >= 0 && i < 200 {
		return rest[:i+1]
	}
	if r := []rune(rest); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return rest
}

// Dialogs of the window that an earlier case may have left open.
// folderButtons: the button that takes the folder in the Windows dialog, German and English
var folderButtons = []string{"Ordner auswählen", "Select Folder"}

var leftOpen = []string{"Datei für Brain-Agent wählen", "Ordner für Brain-Agent wählen", "PII-Prüfung"}

func screenKey(boxes []textBox) string {
	var b strings.Builder
	for _, x := range boxes {
		fmt.Fprintf(&b, "%s|", norm(x.Text))
	}
	return b.String()
}

// screenHas: target on the screen – as written, else as the text recognition may read it (ocrFold;
// win-test beta 219: the file dialog's title »Datei für Brain-Agent wählen« came as »… wanlen«).
func screenHas(boxes []textBox, target string) bool {
	if screenHasExact(boxes, target) {
		return true
	}
	want := ocrFold(target)
	if utf8.RuneCountInString(want) < ocrFoldMin {
		return false
	}
	for _, b := range boxes {
		if strings.Contains(ocrFold(b.Text), want) {
			return true
		}
	}
	return false
}

// screenHasExact: target as written (case and spaces aside) – for »pruefe_nicht«, where a tolerant
// reading would see what is not there.
func screenHasExact(boxes []textBox, target string) bool {
	want := norm(target)
	for _, b := range boxes {
		if strings.Contains(norm(b.Text), want) {
			return true
		}
	}
	return false
}

// ocrFoldMin: shorter targets are matched only as written (»PII« must not be »Pll« by folding).
const ocrFoldMin = 6

// ocrFold: a text as the recognition confuses it, folded to one form – umlauts without dots
// (ä/a, ß/ss), h/n, i/l/1/|/!, 0/o, rn/m, every dash one, without spaces and the dots of »…«.
func ocrFold(s string) string {
	s = strings.ReplaceAll(norm(s), "rn", "m")
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'ä', 'á', 'à', 'â':
			r = 'a'
		case 'ö', 'ó', 'ò', 'ô', '0':
			r = 'o'
		case 'ü', 'ú', 'ù', 'û':
			r = 'u'
		case 'é', 'è', 'ê':
			r = 'e'
		case 'ß':
			b.WriteString("ss")
			continue
		case 'h':
			r = 'n'
		case 'i', 'í', 'ì', 'î', 'ï', '1', '|', '!':
			r = 'l'
		case '–', '—', '‑', '−':
			r = '-'
		case ' ', '…', '.', '„', '“', '"', '»', '«':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ---- the driver --------------------------------------------------------------------------------

type driver struct {
	planned  int    // the cases of the area on this platform: the run's total on the router from its first case
	compare  string // the comparison of models (--vergleich): lyric, rhapsody, ballad
	suite    string // "<area>-kurz" in the short acceptance (--kurz), else "" (the area's full suite)
	o        osm
	plat     string
	area, id string
	dir      string
	c        caseDef
	vars     map[string]string
	guest    func(args ...string) []string
	out      io.Writer
	report   *bytes.Buffer
	t0       time.Time
	deadline time.Time
	n, total int
	frame    string
	shots    int
	poll     time.Duration
	lookup   time.Duration
	pause    time.Duration
	failure  string
	// the router's page »Tests« (bericht.go), nil without --bericht; the guest names the serial
	rep             *reporter
	channel, serial string
	// the screen's text before a popup of the bar opened (step with »merke«): a row of the popup
	// (»neu«) is looked for only in text that came with it, never in the chat's text behind it
	// (beta 105, mac-test: »Abnahme Produkte« was clicked in the first answer, not in the popup)
	base []textBox
	skip []textBox
	// skipped: why the guest's preparation skipped the case (»ERGEBNIS: ok – übersprungen: …«);
	// then no step of the window runs, only the check in the guest (its clean-up)
	skipped string
	// reread: the words found only after a second reading (readAgain), for the report
	reread []string
}

// skipLine: the guest's result when its preparation skips the case (lib/runner.py Report.skip).
const skipLine = "ERGEBNIS: ok – übersprungen: "

// standLine: the guest's »Stand: beta 98« in --vorbereite (lib/runner.py prepare_gui).
var standLine = regexp.MustCompile(`Stand: ([a-z]+) (\d+)\s*$`)

// modelLine: the guest says which model runs instead of the case's (lib/modellwahl.py decides, once
// per case, by the time of day): »Modellwechsel: rhapsody-4.1 Rhapsody -> lyric-4 Lyric«.
var modelLine = regexp.MustCompile(`Modellwechsel: (\S+) (\S+) -> (\S+) (\S+)\s*$`)

// withModel: the case with another model in its title, texts, args and steps; the ID stays
// (lib/modellwahl.py mit does the same in the guest).
func (c caseDef) withModel(id, name, newID, newName string) caseDef {
	raw, err := json.Marshal(c)
	if err != nil {
		return c
	}
	var out caseDef
	if json.Unmarshal([]byte(strings.NewReplacer(id, newID, name, newName).Replace(string(raw))), &out) != nil {
		return c
	}
	out.ID = c.ID
	return out
}

func (d *driver) say(format string, args ...any) {
	line := fmt.Sprintf("%s  +%6.1f s  %s", time.Now().Format("15:04:05"), time.Since(d.t0).Seconds(), fmt.Sprintf(format, args...))
	fmt.Fprintln(d.out, line)
	d.report.WriteString(line + "\n")
	d.rep.line(line)
}

func (d *driver) left() time.Duration { return time.Until(d.deadline) }

func (d *driver) shot(name string) {
	d.shots++
	path := filepath.Join(d.dir, fmt.Sprintf("%02d-%s.png", d.shots, name))
	f, err := d.o.screenshot(path)
	if err != nil {
		d.say("  Bildschirmfoto nicht möglich: %v", err)
		return
	}
	d.frame = f
}

func (d *driver) fill(s string) string {
	for k, v := range d.vars {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

func str(s map[string]any, k string) string {
	v, _ := s[k].(string)
	return v
}

func num(s map[string]any, k string, def float64) float64 {
	if v, ok := s[k].(float64); ok {
		return v
	}
	return def
}

// others: the step's »oder« (one text or a list), what to click when the first is not there.
func others(s map[string]any) []string {
	switch v := s["oder"].(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			if t, ok := x.(string); ok && t != "" {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

func flag1(s map[string]any, k string) bool {
	v, _ := s[k].(bool)
	return v
}

// look finds target until the lookup time runs out.
func (d *driver) look(target, role, pick string, nr int, wait time.Duration) (hit, []textBox, error) {
	end := time.Now().Add(min(wait, d.left()))
	var boxes []textBox
	var lastErr error
	for {
		els, _ := d.o.elements() // where the guest gives none, the text on the screen
		if d.skip != nil {
			// only what came with the popup: its text. The elements cover every window on the
			// screen (mac-test since Beta 197: a »Löschen …« of a window behind won over the menu)
			els = nil
		}
		var err error
		boxes, err = d.o.text()
		if err != nil {
			lastErr = err
		}
		seen := boxes
		if d.skip != nil {
			seen = newText(boxes, d.skip)
		}
		if h, ok := find(els, seen, target, role, pick, nr); ok {
			return h, boxes, nil
		}
		if time.Now().After(end) {
			if lastErr != nil {
				return hit{}, boxes, fmt.Errorf("„%s“ nicht gefunden (%v)", target, lastErr)
			}
			if p := systemPrompt(boxes); p != "" {
				return hit{}, boxes, fmt.Errorf("„%s“ nicht gefunden – eine Abfrage des Systems ist offen und hat den Fokus: „%s“ (in der VM von Hand beantworten)", target, p)
			}
			return hit{}, boxes, fmt.Errorf("„%s“ nicht gefunden – nach %.0f s nicht auf dem Bildschirm", target, wait.Seconds())
		}
		time.Sleep(d.poll)
	}
}

func (d *driver) click(h hit, count int) error {
	if d.frame == "" {
		d.shot("vor-klick")
	}
	args := []string{"vm", "click", d.o.vm, strconv.Itoa(h.x), strconv.Itoa(h.y), "--frame", d.frame}
	if count > 1 {
		args = append(args, "--count", strconv.Itoa(count))
	}
	if _, err := d.o.run(30*time.Second, args...); err != nil {
		// the screen changed size or the machine started again: a new frame, once
		d.shot("neuer-frame")
		args[6] = d.frame
		if _, err := d.o.run(30*time.Second, args...); err != nil {
			return err
		}
	}
	return nil
}

func (d *driver) key(k string) error {
	_, err := d.o.run(30*time.Second, "vm", "key", d.o.vm, d.fill(k))
	return err
}

func (d *driver) typeText(text string) error {
	for i, line := range strings.Split(d.fill(text), "\n") {
		if i > 0 {
			if err := d.key("return"); err != nil {
				return err
			}
		}
		if line == "" {
			continue
		}
		for _, part := range typeParts(line) {
			if _, err := d.o.run(120*time.Second, "vm", "type", d.o.vm, part); err != nil {
				return err
			}
		}
	}
	return nil
}

// typeParts cuts a line after each backslash that is followed by n: osmates types »\n« as Return,
// and a Windows path such as C:\…\arbeit\neu.txt sent the message early (win-test, Beta 249,
// sperren/ordner-schreiben-fremd).
func typeParts(line string) []string {
	var parts []string
	for {
		i := strings.Index(line, "\\n")
		if i < 0 {
			return append(parts, line)
		}
		parts = append(parts, line[:i+1])
		line = line[i+1:]
	}
}

// countRE is the counter under the text field of »Text übersetzen« and »Text verbessern«: it is
// there whatever the field holds, its placeholder only while the field is empty.
var countRE = regexp.MustCompile(`(?:^|\s)([\dOo]+) ?Zeichen(?:\s|$)`)

// emptyRE: the counter of an empty field as the recognition reads it now and then – the lone 0 as
// another sign or not at all (mac-test, Beta 197: »die Zeichenzahl ist nicht zu sehen (erwartet 0)«)
var emptyRE = regexp.MustCompile(`^[^\d\s]? ?Zeichen$`)

func counter(boxes []textBox) (textBox, int, bool) {
	for _, b := range boxes {
		if m := countRE.FindStringSubmatch(strings.TrimSpace(b.Text)); m != nil {
			// the recognition reads a lone 0 as the letter O (acceptance beta 75: »O Zeichen«)
			n, _ := strconv.Atoi(strings.NewReplacer("O", "0", "o", "0").Replace(m[1]))
			return b, n, true
		}
	}
	for _, b := range boxes {
		if emptyRE.MatchString(strings.TrimSpace(b.Text)) {
			return b, 0, true
		}
	}
	return textBox{}, 0, false
}

// textField puts text into the text field, whatever it held before (acceptance beta 73, mac: text
// left from an earlier case hid the placeholder, the driver clicked a line of the history and the
// typing went nowhere). The field is found by its counter, which sits right below it: a click above
// the counter, all selected and deleted (the counter shows 0), typed, and the counter must show the
// length of the text.
func (d *driver) textField(text string) error {
	text = d.fill(text)
	var b textBox
	end := time.Now().Add(min(d.lookup, d.left()))
	for {
		boxes, err := d.o.text()
		var ok bool
		if err == nil {
			b, _, ok = counter(boxes)
		}
		if ok {
			break
		}
		if time.Now().After(end) {
			return fmt.Errorf("das Textfeld nicht gefunden – die Zeichenzahl darunter ist nicht auf dem Bildschirm")
		}
		time.Sleep(d.poll)
	}
	// the field is at least 200 px high and ends 10 px above the counter's bar
	h := hit{b.X + max(b.Width, 20), b.Y - 4*max(b.Height, 12), "über der Zeichenzahl", b.X}
	d.say("  Textfeld: %s bei (%d,%d)", h.how, h.x, h.y)
	if err := d.click(h, 1); err != nil {
		return err
	}
	time.Sleep(d.pause)
	if err := d.key("{alles}"); err != nil {
		return err
	}
	if err := d.key("delete"); err != nil {
		return err
	}
	if err := d.waitCount(0); err != nil {
		return fmt.Errorf("das Textfeld ließ sich nicht leeren: %v", err)
	}
	if err := d.typeText(text); err != nil {
		return err
	}
	err := d.waitCount(utf8.RuneCountInString(text))
	if err != nil && d.count() == 0 {
		// nothing arrived: the field had lost the focus between the click and the typing (mac-test,
		// Beta 191 and 194, the repetition was fine) – once more from the click
		d.say("  Textfeld leer geblieben – noch einmal")
		if err := d.click(h, 1); err != nil {
			return err
		}
		time.Sleep(2 * d.pause)
		if err := d.typeText(text); err != nil {
			return err
		}
		err = d.waitCount(utf8.RuneCountInString(text))
	}
	if err != nil {
		return fmt.Errorf("der Text kam nicht ganz ins Textfeld: %v", err)
	}
	return nil
}

// count: the counter below the text field now, -1 when it cannot be read.
func (d *driver) count() int {
	if boxes, err := d.o.text(); err == nil {
		if _, n, ok := counter(boxes); ok {
			return n
		}
	}
	return -1
}

func (d *driver) waitCount(want int) error {
	end := time.Now().Add(min(5*time.Second+d.pause, max(d.left(), time.Second)))
	got := -1
	for {
		if boxes, err := d.o.text(); err == nil {
			if _, n, ok := counter(boxes); ok {
				got = n
				if n == want {
					return nil
				}
			}
		}
		if time.Now().After(end) {
			if got < 0 {
				return fmt.Errorf("die Zeichenzahl ist nicht zu sehen (erwartet %d)", want)
			}
			return fmt.Errorf("die Zeichenzahl zeigt %d statt %d", got, want)
		}
		time.Sleep(d.poll)
	}
}

// fileDialogMarks: what else shows the system's file dialog when its title is read wrongly – its
// name field and its cancel button (German and English Windows). openPanelMarks: the macOS open
// panel of the chat's »+« (a web page's file input, Beta 258) has no title, only »Öffnen« and
// »Abbrechen«.
var fileDialogMarks = [][]string{{"Dateiname", "File name"}, {"Abbrechen", "Cancel"}}
var openPanelMarks = [][]string{{"Öffnen", "Open"}, {"Abbrechen", "Cancel"}}

// waitDialog: until the dialog with this title is open – by its title (also as the recognition
// may read it), or by the name field and the cancel button of a file dialog together.
func (d *driver) waitDialog(title string, maxS float64) error {
	wait := min(time.Duration(maxS*float64(time.Second)), d.left())
	end := time.Now().Add(wait)
	for {
		boxes, err := d.o.text()
		if err == nil && dialogOpen(boxes, title) {
			return nil
		}
		if time.Now().After(end) {
			if p := systemPrompt(boxes); err == nil && p != "" {
				return fmt.Errorf("„%s“ erschien nicht – eine Abfrage des Systems ist offen und hat den Fokus: „%s“ (in der VM von Hand beantworten)", title, p)
			}
			return fmt.Errorf("„%s“ erschien nicht in %.0f s", title, wait.Seconds())
		}
		time.Sleep(d.poll)
	}
}

func dialogOpen(boxes []textBox, title string) bool {
	if screenHas(boxes, title) {
		return true
	}
	all := func(groups [][]string) bool {
		for _, marks := range groups {
			if !slices.ContainsFunc(marks, func(m string) bool { return screenHasExact(boxes, m) }) {
				return false
			}
		}
		return true
	}
	return all(fileDialogMarks) || (title == fileDialog && all(openPanelMarks))
}

// waitText: until target (or, when it should appear, one of alts – the step's »oder«, for a
// text the recognition reads differently from run to run) is there, or gone.
func (d *driver) waitText(target string, present bool, maxS float64, alts ...string) error {
	wait := min(time.Duration(maxS*float64(time.Second)), d.left())
	end, begun, said := time.Now().Add(wait), time.Now(), time.Now()
	for {
		boxes, err := d.o.text()
		has := err == nil && screenHas(boxes, target)
		for _, alt := range alts {
			if err == nil && present && screenHas(boxes, alt) {
				has = true
			}
		}
		if err == nil && has == present {
			return nil
		}
		if time.Now().After(end) {
			if p := systemPrompt(boxes); err == nil && p != "" {
				return fmt.Errorf("„%s“ %s – eine Abfrage des Systems ist offen und hat den Fokus: „%s“ (in der VM von Hand beantworten)",
					target, map[bool]string{true: "erschien nicht", false: "blieb"}[present], p)
			}
			if present {
				return fmt.Errorf("„%s“ erschien nicht in %.0f s", target, wait.Seconds())
			}
			return fmt.Errorf("„%s“ blieb länger als %.0f s", target, wait.Seconds())
		}
		if time.Since(said) >= 15*time.Second {
			d.say("  wartet noch (%.0f s) darauf, dass „%s“ %s", time.Since(begun).Seconds(), target, map[bool]string{true: "erscheint", false: "verschwindet"}[present])
			said = time.Now()
		}
		time.Sleep(d.poll)
	}
}

func (d *driver) describe(s map[string]any) string {
	switch k := stepKind(s); k {
	case "fenster":
		return "Fenster „Übersetzungen“ nach vorn"
	case "vorn":
		return "Brain Agent nach vorn (Seite bleibt)"
	case "klicke":
		return "klicke „" + str(s, "klicke") + "“"
	case "tippe", "textfeld":
		t := d.fill(str(s, k))
		if k == "textfeld" {
			k = "ins Textfeld"
		}
		if utf8.RuneCountInString(t) > 40 {
			t = string([]rune(t)[:40]) + "…"
		}
		return k + " „" + strings.ReplaceAll(t, "\n", "⏎") + "“"
	case "taste":
		return "Taste " + d.fill(str(s, "taste"))
	case "datei_waehlen", "ordner_waehlen":
		return map[string]string{"datei_waehlen": "Datei", "ordner_waehlen": "Ordner"}[k] + " wählen " + d.fill(str(s, k))
	case "warte_auf_text":
		return "warte auf „" + str(s, k) + "“"
	case "warte_bis_weg":
		return "warte, bis „" + str(s, k) + "“ weg ist"
	case "pruefe_text":
		return "prüfe „" + str(s, k) + "“ sichtbar"
	case "pruefe_nicht":
		return "prüfe „" + str(s, k) + "“ nicht sichtbar"
	case "pii_antwort":
		return "PII-Prüfung: " + str(s, k) + map[bool]string{true: " (" + str(s, "wert") + ")", false: ""}[str(s, "wert") != ""]
	case "screenshot":
		return "Bildschirmfoto " + str(s, k)
	case "warte":
		return fmt.Sprintf("warte %.0f s", num(s, k, 1))
	case "modell":
		return "Modell " + str(s, k)
	case "nachricht":
		t := d.fill(str(s, k))
		if utf8.RuneCountInString(t) > 40 {
			t = string([]rune(t)[:40]) + "…"
		}
		return "Nachricht „" + t + "“ senden"
	case "warte_antwort":
		return fmt.Sprintf("warte im Gast auf die Antwort von Runde %.0f", num(s, k, 1))
	case "menue_am_chat":
		return "Menü »Mehr« am Chat „" + d.fill(str(s, k)) + "“"
	case "scrolle_zu":
		return "blättere zu „" + d.fill(str(s, k)) + "“"
	case "rad_bis":
		return "Mausrad über „" + d.fill(str(s, "an")) + "“ bis „" + d.fill(str(s, k)) + "“"
	}
	return "unbekannter Schritt"
}

// near: the same place, but for a few pixels of the text recognition
func near(a, b int) bool { return a-b <= 6 && b-a <= 6 }

func (d *driver) clickText(target, role string, s map[string]any) error {
	pick := ""
	if flag1(s, "letztes") {
		pick = "letztes"
		if flag1(s, "wort") {
			pick = "letztes-wort"
		}
	}
	if flag1(s, "linkes") {
		pick = "linkes"
	}
	if flag1(s, "rechtes") { // was never passed on before beta 106 (mac-test: the sidebar was hit)
		pick = "rechtes"
		if flag1(s, "wort") {
			pick = "rechtes-wort"
		}
	}
	if flag1(s, "neu") {
		if d.base == nil {
			return fmt.Errorf("„%s“: kein Popup gemerkt (Schritt mit »merke« davor)", target)
		}
		d.skip = d.base
	}
	h, boxes, err := d.look(target, role, pick, int(num(s, "nr", 0)), time.Duration(num(s, "max_s", d.lookup.Seconds())*float64(time.Second)))
	d.skip = nil
	if err != nil {
		if flag1(s, "neu") {
			return fmt.Errorf("%v (gesucht nur im Text, der mit dem Popup kam)", err)
		}
		return err
	}
	if flag1(s, "merke") {
		// The buttons above the chat move while a new chat settles (labels come and go): the place is
		// looked up again right before the click until it stays (mac-test, Beta 291: »Skills« opened
		// instead of »Wissen«).
		for try := 0; try < 5; try++ {
			time.Sleep(d.pause)
			again, now, err := d.look(target, role, pick, int(num(s, "nr", 0)), d.lookup)
			if err != nil {
				return err
			}
			still := near(again.x, h.x) && near(again.y, h.y)
			if !still {
				d.say("  gerückt: von (%d,%d) nach (%d,%d)", h.x, h.y, again.x, again.y)
			}
			h, boxes = again, now
			if still {
				break
			}
		}
		d.base = boxes
	}
	d.say("  gefunden: %s bei (%d,%d)", h.how, h.x, h.y)
	count := 1
	if flag1(s, "doppelt") {
		count = 2
	}
	opens := s["oeffnet"] // a list or menu opens: true (the screen changes) or the text it shows
	if opens == nil && strings.EqualFold(role, "auswahl") {
		opens = true
	}
	if opens == nil || opens == false {
		return d.click(h, count)
	}
	// A click can miss (win-test: ~90 px below the list): it is checked that the list opened, and
	// clicked again with a fresh screenshot (its frame) and a fresh look for the target.
	want, _ := opens.(string)
	for try := 1; ; try++ {
		before, _ := d.o.text()
		if err := d.click(h, count); err != nil {
			return err
		}
		end := time.Now().Add(min(d.lookup/5+2*d.pause, max(d.left(), time.Second))) // 6 s
		for {
			time.Sleep(d.poll)
			after, err := d.o.text()
			if err == nil && ((want != "" && screenHas(after, d.fill(want))) || (want == "" && screenKey(after) != screenKey(before))) {
				return nil
			}
			if time.Now().After(end) {
				break
			}
		}
		if try == 3 {
			return fmt.Errorf("„%s“ geklickt, aber es öffnete sich nichts (3 Versuche)", target)
		}
		d.say("  nichts geöffnet – noch einmal (Versuch %d)", try+1)
		d.shot("neu-geklickt")
		if h, _, err = d.look(target, role, pick, int(num(s, "nr", 0)), d.lookup); err != nil {
			return err
		}
		d.say("  gefunden: %s bei (%d,%d)", h.how, h.x, h.y)
	}
}

// pickRow ticks the checkbox of a row of the PII review: a row is chosen only by its checkbox
// (acceptance beta 73: a click on the value selected nothing, »Fehlalarm« then rated nothing and all
// went masked). The value is typed into the review's search, so the list holds only that row; the
// checkbox has no text the screen's recognition reads, it sits at the left of the row, between the
// left edge of the search field (the list's edge) and the value. A tick shows »1 ausgewählt«.
func (d *driver) pickRow(value string) error {
	short := min(3*time.Second, d.lookup)
	sh, _, err := d.look("Suchen", "feld", "rechtes", 0, short)
	if err != nil {
		return fmt.Errorf("die Suche der PII-Prüfung nicht gefunden: %v", err)
	}
	d.say("  „%s“ in die Suche der Prüfung bei (%d,%d)", value, sh.x, sh.y)
	if err := d.click(sh, 1); err != nil {
		return err
	}
	if err := d.typeText(value); err != nil {
		return err
	}
	time.Sleep(d.pause)
	// the row is below the search: the typed value in the search itself (mac: the exact text,
	// Windows: »T Max Beispiel« as plain text) is never the row (acceptance beta 75)
	var h hit
	end := time.Now().Add(min(d.lookup, d.left()))
	for {
		els, _ := d.o.elements()
		boxes, _ := d.o.text()
		// only in the table: below its header (»Bewertung«), not the filter line above it (mac
		// beta 77: »Alle 8 · Person 2«) nor the text at the top of the dialog (Windows beta 77)
		top := sh.y + 12
		if hd, ok := find(els, boxes, "Bewertung", "", "", 0, sh.y+12); ok {
			top = max(top, hd.y+8)
		}
		var ok bool
		if h, ok = find(els, boxes, value, "", "zeile", 0, top); ok {
			break
		}
		if time.Now().After(end) {
			return fmt.Errorf("die Zeile „%s“ in der Tabelle der Prüfung nicht gefunden", value)
		}
		time.Sleep(d.poll)
	}
	d.say("  Zeile: %s bei (%d,%d)", h.how, h.x, h.y)
	edge := sh.left
	if !strings.HasPrefix(sh.how, "Element") {
		edge -= max((h.left-sh.left)/8, 1) // the text »Suchen« starts inside the field
	}
	span := h.left - edge
	if span <= 0 {
		return fmt.Errorf("Zeile „%s“ liegt nicht rechts der Suche (%d ≤ %d)", value, h.left, edge)
	}
	for _, share := range []int{13, 8, 18, 4, 23} { // per cent of the way from the edge to the value
		box := hit{edge + span*share/100, h.y, "Kästchen der Zeile", 0}
		if err := d.click(box, 1); err != nil {
			return err
		}
		time.Sleep(d.pause)
		if boxes, err := d.o.text(); err == nil && screenHas(boxes, "1 ausgewählt") {
			d.say("  ausgewählt: Kästchen bei (%d,%d)", box.x, box.y)
			return nil
		}
	}
	return fmt.Errorf("das Kästchen der Zeile „%s“ nicht getroffen (kein „1 ausgewählt“)", value)
}

// startState: the window as a case expects it – no dialog of an earlier case open, no question
// of the system in front of it.
func (d *driver) startState() error {
	for i := 0; i < 2; i++ {
		_ = d.key("escape")
		time.Sleep(d.pause)
	}
	for try := 0; ; try++ {
		boxes, err := d.o.text()
		if err != nil {
			return nil // the steps say what is wrong
		}
		if p := systemPrompt(boxes); p != "" {
			return fmt.Errorf("eine Abfrage des Systems ist offen und hat den Fokus: „%s“ – in der VM von Hand beantworten, dann den Fall noch einmal", p)
		}
		open := ""
		for _, t := range leftOpen {
			if screenHas(boxes, t) {
				open = t
			}
		}
		if open == "" {
			return nil
		}
		if try == 3 {
			return fmt.Errorf("„%s“ eines früheren Falls lässt sich nicht schließen (Escape, »OK«, »Abbrechen«)", open)
		}
		d.say("  noch offen von einem früheren Fall: „%s“", open)
		if !d.closeDialogs() {
			_ = d.key("escape")
			time.Sleep(d.pause)
		}
	}
}

// inDialogs: the controls of the open dialogs only, not of the window behind them.
func inDialogs(els []element) [][]element {
	var out [][]element
	in := false
	for _, e := range els {
		if e.Depth == 0 {
			if in = strings.EqualFold(e.Role, "dialog") || strings.EqualFold(e.Role, "sheet"); in {
				out = append(out, nil)
			}
			continue
		}
		if in {
			out[len(out)-1] = append(out[len(out)-1], e)
		}
	}
	return out
}

func buttonOf(els []element, names ...string) (hit, bool) {
	for _, e := range els {
		if e.Box == nil || e.Box.Width == 0 || !strings.EqualFold(e.Role, "button") || !slices.Contains(names, e.Name) {
			continue
		}
		return hit{e.Box.X + e.Box.Width/2, e.Box.Y + e.Box.Height/2, "Element " + e.Role, e.Box.X}, true
	}
	return hit{}, false
}

// messageOK: the »OK« of a message that lies above the file dialog (»File not found«): a dialog with
// this button and without »Cancel«.
func messageOK(els []element) (hit, bool) {
	for _, dlg := range inDialogs(els) {
		if _, other := buttonOf(dlg, "Cancel", "Abbrechen"); other {
			continue
		}
		if h, ok := buttonOf(dlg, "OK"); ok {
			return h, true
		}
	}
	return hit{}, false
}

// closeDialogs closes what a file dialog left open with the mouse: the message with »OK« first, then
// the dialog with »Cancel«/»Abbrechen«. Escape alone does not reach them once the window behind has
// the focus (win-test, Beta 301: fifteen cases stopped at it). True when it clicked something.
func (d *driver) closeDialogs() bool {
	clicked := false
	for i := 0; i < 4; i++ {
		els, err := d.o.elements()
		if err != nil {
			return clicked
		}
		h, ok := messageOK(els)
		what := "OK"
		if !ok {
			for _, dlg := range inDialogs(els) {
				if h, ok = buttonOf(dlg, "Cancel", "Abbrechen"); ok {
					what = "Abbrechen"
					break
				}
			}
		}
		if !ok {
			return clicked
		}
		d.say("  offener Dialog: »%s«", what)
		if d.click(h, 1) != nil {
			return clicked
		}
		clicked = true
		time.Sleep(d.pause)
	}
	return clicked
}

// pathField: what stands in the dialog's path field: the exact path when it is there, else the value
// that begins like a path; "" when the dialog shows none.
func pathField(els []element, path string) string {
	found := ""
	for _, dlg := range inDialogs(els) {
		for _, e := range dlg {
			if e.Value == path {
				return path
			}
			if len(e.Value) > 3 && strings.HasPrefix(path, e.Value[:3]) && !strings.EqualFold(e.Role, "treeitem") {
				found = e.Value
			}
		}
	}
	return found
}

// typePath types a path into the open file dialog and reads it back before it is taken: a key can get
// lost (win-test, Beta 301: »Dalehensvertrag.docx«). Wrong, it is selected and typed again, three times
// in all. A dialog whose field cannot be read is taken as typed, and the report says so.
func (d *driver) typePath(path string) error {
	got := ""
	for try := 1; try <= 3; try++ {
		if try > 1 {
			if err := d.key(d.vars["alles"]); err != nil {
				return err
			}
		}
		if err := d.typeText(path); err != nil {
			return err
		}
		time.Sleep(d.pause)
		els, err := d.o.elements()
		if err == nil {
			got = pathField(els, path)
		}
		switch {
		case err != nil || got == "":
			d.say("  getippter Pfad nicht prüfbar (das Feld ist nicht lesbar)")
			return nil
		case got == path:
			return nil
		}
		d.say("  im Dialog steht „%s“ statt „%s“", got, path)
	}
	return fmt.Errorf("der Dateidialog zeigt „%s“ statt „%s“, auch nach dreimal Tippen (nichts geöffnet)", got, path)
}

func (d *driver) do(s map[string]any) error {
	switch k := stepKind(s); k {
	case "fenster":
		if err := d.guestRun("--zeigen"); err != nil {
			return err
		}
		// mac: the first click into a window that was just brought to the front can be swallowed
		// (WKWebView, no acceptsFirstMouse) – streifen-belegt after the API block clicked »Neuer
		// Chat« without effect since beta 260; give the activation a moment before the first click
		if d.plat == "mac" {
			time.Sleep(3 * time.Second)
			d.clickTitle()
		}
		return nil
	case "vorn":
		// Brain Agent in front again without changing the page: Mail, which brain-mail or the
		// preparation starts, lay over it on mac-test (beta 119, vor-zugriff-erlauben)
		return d.guestRun("--vorn")
	case "klicke":
		alts := others(s)
		if len(alts) == 0 {
			target := d.fill(str(s, k))
			if err := d.clickText(target, str(s, "rolle"), s); err != nil {
				return d.clickAgain(s, []string{target}, err)
			}
			if target == "Neuer Chat" && d.plat == "mac" {
				d.newChatAgain(s)
			}
			return nil
		}
		// »oder«: what the window shows instead (text left from an earlier case, the model
		// already chosen); each is looked for briefly, the last one with the full lookup time.
		short := map[string]any{"max_s": 3.0}
		for key, v := range s {
			if key != "max_s" {
				short[key] = v
			}
		}
		targets := append([]string{d.fill(str(s, k))}, alts...)
		var err error
		for i, t := range targets {
			opts := short
			if i == len(targets)-1 {
				opts = s
			}
			if err = d.clickText(d.fill(t), str(s, "rolle"), opts); err == nil {
				return nil
			}
		}
		return d.clickAgain(s, targets, err)
	case "tippe":
		return d.typeText(str(s, k))
	case "textfeld":
		return d.textField(str(s, k))
	case "taste":
		return d.key(str(s, k))
	case "datei_waehlen", "ordner_waehlen":
		path := d.fill(str(s, k))
		title := fileDialog
		if k == "ordner_waehlen" {
			title = folderDialog
		}
		// keys only into the file dialog: typed into the window they would press its buttons
		// (acceptance beta 73, mac: a stray »return« may have hit »Aufnehmen« – the microphone
		// question of the system came up with the dialog still open)
		if err := d.waitDialog(title, 10); err != nil {
			// not one key into what is there instead: typed into the dialog's file list the path
			// started renaming a file (win-test, beta 219) – Escape closes a dialog not recognised
			_ = d.key("escape")
			time.Sleep(d.pause)
			return fmt.Errorf("der Dateidialog öffnete sich nicht (Escape gedrückt, nichts getippt): %v", err)
		}
		if d.plat == "mac" {
			if err := d.key("cmd+shift+g"); err != nil {
				return err
			}
			time.Sleep(d.pause)
		} else if k == "datei_waehlen" {
			// Windows: into the field »Dateiname« / »File name« (Alt+N in both languages), never
			// into the file list, wherever the dialog put the focus
			if err := d.key("alt+n"); err != nil {
				return err
			}
			time.Sleep(d.pause)
		}
		if err := d.typePath(path); err != nil {
			d.closeDialogs()
			return err
		}
		if err := d.key("return"); err != nil {
			return err
		}
		if d.plat == "mac" {
			// »Gehe zu« closes with the first return, the second one opens the file – only while
			// the dialog is still there
			// (acceptance beta 75: the macOS privacy log has the microphone asked for during this
			// step – a full path in »Gehe zu« may open the file at once, the dialog was still
			// fading out, the second return hit the window's »Aufnehmen«): still there twice,
			// a moment apart, before the second return
			seen := 0
			for try := 0; try < 6 && seen < 2; try++ {
				time.Sleep(d.pause)
				boxes, err := d.o.text()
				if err != nil || !dialogOpen(boxes, title) {
					return nil
				}
				seen++
			}
			return d.key("return")
		}
		if k == "ordner_waehlen" {
			// Windows: the path and return go into the folder; »Ordner auswählen« takes it
			time.Sleep(d.pause)
			if boxes, err := d.o.text(); err == nil && screenHas(boxes, title) {
				// the button in the language of Windows (win-test is English: »Select Folder«)
				for _, name := range folderButtons {
					if screenHas(boxes, name) {
						return d.clickText(name, "knopf", map[string]any{})
					}
				}
				return d.clickText(folderButtons[0], "knopf", map[string]any{})
			}
		}
		// Windows says »File not found« in a box of its own above the dialog; left open it stopped
		// every window case after it (win-test, Beta 301)
		if k == "datei_waehlen" {
			time.Sleep(d.pause)
			if els, err := d.o.elements(); err == nil {
				if _, open := messageOK(els); open {
					d.closeDialogs()
					return fmt.Errorf("der Dateidialog nahm „%s“ nicht an (Meldung mit »OK«; Dialog geschlossen)", path)
				}
			}
		}
		return nil
	case "warte_auf_text":
		// »oder« counts here too (it was dropped: bericht-viele on mac-test waited for »xlsx« while the
		// link »Belege 40 Kennzahlen …« stood on screen, beta 263/264)
		return d.waitAgain(s, d.fill(str(s, k)), num(s, "max_s", 30))
	case "warte_bis_weg":
		return d.waitText(d.fill(str(s, k)), false, num(s, "max_s", 30))
	case "pruefe_text":
		return d.waitAgain(s, d.fill(str(s, k)), num(s, "max_s", 5))
	case "pruefe_nicht":
		time.Sleep(d.pause)
		boxes, err := d.o.text()
		if err != nil {
			return err
		}
		if screenHasExact(boxes, d.fill(str(s, k))) {
			return fmt.Errorf("„%s“ ist sichtbar, soll es nicht sein", str(s, k))
		}
		return nil
	case "pii_antwort":
		switch str(s, k) {
		case "Schützen":
			// every row is preset to »maskieren«; the main button applies them for all chats
			return d.clickText("In allen Chats", "knopf", map[string]any{})
		case "Klartext":
			if err := d.pickRow(d.fill(str(s, "wert"))); err != nil {
				return err
			}
			// the row is selected; the bar above the list rates the selection (its »Fehlalarm« comes
			// before »Alle Fehlalarm« at the bar's right end); the main button applies it for all chats
			if err := d.clickText("Fehlalarm", "knopf", map[string]any{}); err != nil {
				return err
			}
			return d.clickText("In allen Chats", "knopf", map[string]any{})
		}
		return fmt.Errorf("pii_antwort: „Schützen“ oder „Klartext“")
	case "screenshot":
		return nil // the screenshot after every step carries its name
	case "warte":
		time.Sleep(time.Duration(num(s, k, 1) * float64(time.Second)))
		return nil
	case "modell":
		return d.chooseModel(str(s, k))
	case "nachricht":
		// a click into the chat's input first: after Escape closed a window of the bar the focus is
		// not there (beta 105, win-test: the typed text went nowhere)
		if err := d.focusInput(); err != nil {
			return err
		}
		if err := d.typeText(d.fill(str(s, k))); err != nil {
			return err
		}
		time.Sleep(d.pause)
		return d.key("return")
	case "warte_antwort":
		// the window cannot tell when a model is done with its tools: the guest waits on the
		// chat the window opened (abnahme.py --warte, skills-wissen gui_warte)
		args := []string{"--warte", d.area + "/" + d.id, "--runde", strconv.Itoa(int(num(s, k, 1)))}
		var asks [][2]string
		if dlg, ok := s["dialog"].(map[string]any); ok {
			asks = append(asks, [2]string{d.fill(str(dlg, "text")), d.fill(str(dlg, "klicke"))})
		}
		if list, ok := s["dialoge"].([]any); ok {
			for _, x := range list {
				if dlg, ok := x.(map[string]any); ok {
					asks = append(asks, [2]string{d.fill(str(dlg, "text")), d.fill(str(dlg, "klicke"))})
				}
			}
		}
		if len(asks) == 0 {
			return d.guestRun(args...)
		}
		return d.waitAnswering(args, asks)
	case "menue_am_chat":
		return d.chatMenu(d.fill(str(s, k)))
	case "scrolle_zu":
		return d.scrollTo(append([]string{d.fill(str(s, k))}, others(s)...))
	case "rad_bis":
		return d.wheelTo(d.fill(str(s, k)), d.fill(str(s, "an")))
	}
	return fmt.Errorf("unbekannter Schritt %v", s)
}

// waitAnswering: the guest waits for the answer while the window looks for a question the chat
// asks on its way (beta 262: »Bevor das Bild gesendet wird«, »Bevor der Assistent das verwendet«)
// and answers it with the case's button, each time it shows (at most 5).
func (d *driver) waitAnswering(args []string, asks [][2]string) error {
	res := make(chan error, 1)
	go func() { res <- d.guestRun(args...) }()
	clicks := 0
	for {
		select {
		case err := <-res:
			if clicks == 0 {
				d.say("  keine Rückfrage unterwegs")
			}
			return err
		case <-time.After(3 * time.Second):
		}
		if clicks >= 8 {
			continue
		}
		boxes, err := d.o.text()
		if err != nil {
			continue
		}
		for _, ask := range asks {
			if !screenHas(boxes, ask[0]) {
				continue
			}
			if screenHas(boxes, "Übernehmen") {
				// several items in one question (beta 265: »Bevor es weitergeht« with two pictures, each
				// »Senden« / »Nicht senden«, then »Übernehmen«): every item answered, then confirmed
				n := 0
				for nr := 1; nr <= 6; nr++ {
					if d.clickText(ask[1], "Knopf", map[string]any{"max_s": 2.0, "nr": float64(nr)}) != nil {
						break
					}
					n++
					time.Sleep(500 * time.Millisecond)
				}
				if err := d.clickText("Übernehmen", "Knopf", map[string]any{"max_s": 5.0}); err != nil {
					d.say("  Rückfrage „%s“: %d× „%s“, „Übernehmen“ nicht geklickt: %v", ask[0], n, ask[1], err)
					continue
				}
				clicks++
				d.say("  Rückfrage „%s“ beantwortet: %d× „%s“, „Übernehmen“", ask[0], n, ask[1])
				time.Sleep(2 * time.Second)
				break
			}
			if err := d.clickText(ask[1], "Knopf", map[string]any{"max_s": 5.0}); err != nil {
				d.say("  Rückfrage „%s“ da, „%s“ nicht geklickt: %v", ask[0], ask[1], err)
				continue
			}
			clicks++
			d.say("  Rückfrage „%s“ beantwortet: „%s“", ask[0], ask[1])
			time.Sleep(2 * time.Second)
			break
		}
	}
}

// wheelTo: the mouse wheel over a text that stands in a scrolling part (the popover »Belege« of beta
// 262 scrolls by itself, keys would move the chat), a few notches at a time until the target shows.
func (d *driver) wheelTo(target, over string) error {
	if boxes, err := d.o.text(); err == nil && screenHas(boxes, target) {
		return nil
	}
	h, _, err := d.look(over, "", "", 0, 10*time.Second)
	if err != nil {
		return err
	}
	for try := 0; try < 24 && d.left() > 0; try++ { // mac-test settings: the PII card is ~46 notches down (beta 263)
		if _, err := d.o.run(30*time.Second, "vm", "scroll", d.o.vm, strconv.Itoa(h.x), strconv.Itoa(h.y), "--frame", d.frame, "--dy", "4"); err != nil {
			return err
		}
		time.Sleep(d.pause + d.poll)
		if boxes, err := d.o.text(); err == nil && screenHas(boxes, target) {
			return nil
		}
	}
	return fmt.Errorf("„%s“ nicht erreicht, auch nicht mit dem Mausrad über „%s“", target, over)
}

// scrollKeys: a page further down – Page Down, else the space bar (a page of the window with the
// focus on no button, after a click on a heading), in this order when one does not move the page.
var scrollKeys = []string{"pagedown", "space"}

// scrollTo: a text of a long page (or one of its »oder«) into view – as it is, else from the top a
// page at a time until it shows. Not »Ende«: the settings grew below the card a case needs (beta
// 219, the themes: »Neue Funde in neuen Chats« and »Chats aufräumen« went out of view above).
func (d *driver) scrollTo(targets []string) error {
	has := func(boxes []textBox) bool {
		return slices.ContainsFunc(targets, func(t string) bool { return screenHas(boxes, t) })
	}
	if boxes, err := d.o.text(); err == nil && has(boxes) {
		return nil
	}
	if err := d.key("home"); err != nil {
		return err
	}
	// each page looked at stays as evidence, picture and text: without them it could not be told why
	// »Kurzfassung« was missed (mac-test, Beta 294 to 297: »Home« stopped on its way, a fault of the app)
	page := func(n int, boxes []textBox) {
		d.shot(fmt.Sprintf("blaettern%02d", n))
		os.WriteFile(filepath.Join(d.dir, fmt.Sprintf("%02d-blaettern%02d.txt", d.shots, n)), []byte(boxLines(boxes)), 0o644)
	}
	k, last := 0, ""
	for try := 0; try < 20 && d.left() > 0; try++ {
		time.Sleep(d.pause + d.poll)
		boxes, err := d.o.text()
		if err != nil {
			return err
		}
		page(try, boxes)
		if has(boxes) {
			return nil
		}
		// the page did not move with the last key: the next kind of key, or the page's end
		if key := screenKey(boxes); key == last && try > 0 {
			if k++; k >= len(scrollKeys) {
				break
			}
		} else {
			last = key
		}
		if err := d.key(scrollKeys[k]); err != nil {
			if k++; k >= len(scrollKeys) {
				return err
			}
		}
	}
	return fmt.Errorf("„%s“ nicht auf der Seite, auch nicht beim Blättern", targets[0])
}

// chatMenu opens the menu of one chat in the sidebar as a person does: the chat clicked (the mouse
// stays on its row), then the button »Mehr« that shows only on the row under the mouse (setup/ui
// app.css .item:hover .more-btn) – the one on the chat's row (abnahme/loeschen).
func (d *driver) chatMenu(title string) error {
	h, _, err := d.look(title, "", "linkes", 0, d.lookup)
	if err != nil {
		return err
	}
	d.say("  Chat gefunden: %s bei (%d,%d)", h.how, h.x, h.y)
	// the screen before the menu: a step after it with »neu« looks only at the menu's text
	if boxes, err := d.o.text(); err == nil {
		d.base = boxes
	}
	if err := d.click(h, 1); err != nil {
		return err
	}
	end := time.Now().Add(min(d.lookup, max(d.left(), time.Second)))
	for {
		time.Sleep(d.pause)
		els, err := d.o.elements()
		if err == nil {
			if m, ok := moreOnRow(els, h.y); ok {
				d.say("  »Mehr« bei (%d,%d)", m.x, m.y)
				return d.click(m, 1)
			}
		}
		if time.Now().After(end) {
			if err != nil {
				return fmt.Errorf("Knopf »Mehr« am Chat „%s“ nicht gefunden (%v)", title, err)
			}
			return fmt.Errorf("Knopf »Mehr« am Chat „%s“ nicht gefunden", title)
		}
	}
}

// moreOnRow: the button »Mehr« whose middle lies nearest the row at y (at most 30 px away).
func moreOnRow(els []element, y int) (hit, bool) {
	best, dist := hit{}, 31
	for _, e := range els {
		if e.Box == nil || e.Box.Width == 0 || norm(e.Name) != "mehr" || !slices.ContainsFunc(roles["knopf"], func(r string) bool { return strings.EqualFold(e.Role, r) }) {
			continue
		}
		cy := e.Box.Y + e.Box.Height/2
		if dy := abs(cy - y); dy < dist {
			best, dist = hit{e.Box.X + e.Box.Width/2, cy, "Element " + e.Role, e.Box.X}, dy
		}
	}
	if dist <= 30 {
		return best, true
	}
	// A row whose accessibility merged »Mehr« into it (a button inside a button, the Mac before
	// Beta 198): the button sits at the row's right end.
	for _, e := range els {
		if e.Box == nil || e.Box.Width == 0 || !strings.HasSuffix(norm(e.Name), " mehr") {
			continue
		}
		if y >= e.Box.Y && y <= e.Box.Y+e.Box.Height {
			return hit{e.Box.X + e.Box.Width - max(e.Box.Height/3, 12), e.Box.Y + e.Box.Height/2, "Ende der Zeile " + e.Role, e.Box.X}, true
		}
	}
	return hit{}, false
}

// chooseModel chooses the chat's model and once more when the bar still shows another one: right after
// the folder was chosen the chat is drawn anew, and the list just opened went with it (mac-test, Beta
// 306 and 307: the chat ran with Rhapsody instead of Lyric).
func (d *driver) chooseModel(name string) error {
	for try := 1; ; try++ {
		if err := d.chooseModelOnce(name); err != nil {
			return err
		}
		boxes, err := d.o.text()
		if err != nil || screenHas(boxes, name) || !otherModel(boxes, name) {
			return nil // read, or not readable: the check in the guest names the model that answered
		}
		if try == 3 {
			d.say("  %s nach drei Versuchen nicht gewählt – die Prüfung im Gast sieht das Modell", name)
			return nil
		}
		d.say("  noch ein anderes Modell in der Leiste – %s wird noch einmal gewählt", name)
		time.Sleep(2 * time.Second)
	}
}

// otherModel: the screen shows a model that is not name.
func otherModel(boxes []textBox, name string) bool {
	for _, m := range models {
		if m != name && screenHas(boxes, m) {
			return true
		}
	}
	return false
}

// chooseModelOnce: the model of the new chat, chosen at the model button under the input as a person
// does – the button shows the current one; clicked, a list with a search opens; the name typed and
// taken with return; afterwards the button shows it.
func (d *driver) chooseModelOnce(name string) error {
	// Right after the folder was chosen the bar shows »Ordner: …« for a moment instead of the
	// model, and the text recognition misreads a name now and then (»Rhapsgy 4.1«): the screen is
	// read again for up to 10 s (beta 105, win-test). The bar is found by a model name or by
	// »LLM-Router« (the provider in front of it).
	var shown string
	var boxes []textBox
	for end := time.Now().Add(10 * time.Second); ; {
		var err error
		if boxes, err = d.o.text(); err != nil {
			return err
		}
		shown = ""
		for _, m := range models {
			if m != name && screenHas(boxes, m) {
				shown = m
			}
		}
		if shown != "" || screenHas(boxes, name) || time.Now().After(end) {
			break
		}
		time.Sleep(d.poll)
	}
	if shown == "" && screenHas(boxes, name) {
		d.say("  schon gewählt: %s", name)
		return nil
	}
	if shown == "" {
		if !screenHas(boxes, "LLM-Router") {
			return fmt.Errorf("kein Modell zu sehen (%s)", strings.Join(models, ", "))
		}
		shown = "LLM-Router"
	}
	if err := d.clickText(shown, "auswahl", map[string]any{"rechtes": true, "oeffnet": true}); err != nil {
		return err
	}
	time.Sleep(d.pause)
	// Since the own chat view the list has no search: typing the name sent its last word as a
	// message (mac-test, beta 226: »4« from »Lyric«). A name the list shows is clicked; only a
	// list without it gets the name typed.
	if listed, err := d.o.text(); err == nil && screenHas(listed, name) {
		if err := d.clickText(name, "", nil); err != nil {
			return err
		}
	} else {
		if err := d.typeText(name); err != nil {
			return err
		}
		time.Sleep(d.pause)
		if err := d.key("return"); err != nil {
			return err
		}
	}
	if err := d.waitText(name, true, 10); err != nil {
		// the check in the guest names the model that answered: a wrong choice fails there
		d.say("  %s nach der Wahl nicht gelesen (Texterkennung) – die Prüfung im Gast sieht das Modell", name)
	}
	return nil
}

// inputHints: the placeholder of the chat's input, empty and after the first message
var inputHints = []string{"Beliebige Frage stellen", "Folgenachricht hinzufügen"}

// focusInput clicks into the chat's input by its placeholder.
func (d *driver) focusInput() error {
	for end := time.Now().Add(d.lookup); ; {
		boxes, err := d.o.text()
		if err != nil {
			return err
		}
		for _, hint := range inputHints {
			if screenHas(boxes, hint) {
				return d.clickText(hint, "", map[string]any{"letztes": true})
			}
		}
		if time.Now().After(end) {
			return fmt.Errorf("Eingabe des Chats nicht gefunden (%s)", strings.Join(inputHints, " | "))
		}
		time.Sleep(d.poll)
	}
}

// newChatAgain: a new chat shows today's date as its folder. mac-test lost the click on »Neuer Chat«
// after the API block even after the title click (streifen-belegt, beta 260–265: the window stayed on
// »Übersetzungen«); without the date after a few seconds the click is repeated once.
func (d *driver) newChatAgain(s map[string]any) {
	today := time.Now().Format("2006-01-02")
	if d.waitText(today, true, 6) == nil {
		return
	}
	d.say("  kein neuer Chat nach dem Klick – »Neuer Chat« noch einmal")
	if err := d.clickText("Neuer Chat", str(s, "rolle"), s); err != nil {
		d.say("  zweiter Klick: %v", err)
	}
}

// clickTitle: one click on the window's title »Brain-Agent« (the topmost one on the screen; the
// sidebar has the same name lower down). The window takes the first click after it came to the
// front without passing it on (mac-test, beta 264: »Neuer Chat« did nothing even 3 s after
// --zeigen); the title bar swallows it harmlessly. Without the title nothing happens.
func (d *driver) clickTitle() {
	boxes, err := d.o.text()
	if err != nil {
		return
	}
	best := -1
	for i, b := range boxes {
		if strings.TrimSpace(b.Text) == "Brain-Agent" && (best < 0 || b.Y < boxes[best].Y) {
			best = i
		}
	}
	if best < 0 {
		d.say("  Fenstertitel nicht gefunden, kein Klick")
		return
	}
	b := boxes[best]
	if err := d.click(hit{x: b.X + b.Width/2, y: b.Y + b.Height/2, how: "Fenstertitel"}, 1); err == nil {
		d.say("  Klick auf den Fenstertitel")
		time.Sleep(time.Second)
	}
}

// guestRun: abnahme.py in the guest, as the user at the screen; its lines are shown as they come.
func (d *driver) guestRun(args ...string) error {
	argv := append([]string{"vm", "exec", "--desktop", d.o.vm, "--"}, d.guest(args...)...)
	ctx, cancel := context.WithTimeout(context.Background(), max(d.left(), 30*time.Second)+60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.o.bin, argv...)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	var last string
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 1024)
		for {
			n, err := pr.Read(tmp)
			buf = append(buf, tmp[:n]...)
			for {
				i := bytes.IndexByte(buf, '\n')
				if i < 0 {
					break
				}
				line := strings.TrimRight(string(buf[:i]), "\r")
				buf = buf[i+1:]
				d.say("  gast | %s", line)
				if m := standLine.FindStringSubmatch(line); m != nil {
					d.channel, d.serial = m[1], m[2]
				}
				if m := modelLine.FindStringSubmatch(line); m != nil && args[0] == "--vorbereite" {
					d.c = d.c.withModel(m[1], m[2], m[3], m[4])
				}
				if strings.HasPrefix(strings.TrimSpace(line), "ERGEBNIS:") {
					last = strings.TrimSpace(line)
				}
			}
			if err != nil {
				break
			}
		}
		close(done)
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	if args[0] == "--vorbereite" && strings.HasPrefix(last, skipLine) {
		d.skipped = strings.TrimPrefix(last, skipLine)
	}
	if strings.HasPrefix(last, "ERGEBNIS: FEHLER") || strings.HasPrefix(last, "ERGEBNIS: bekannt") {
		return errors.New("im Gast: " + strings.TrimPrefix(last, "ERGEBNIS: "))
	}
	if err != nil {
		return fmt.Errorf("im Gast: abnahme.py %s endete mit %v", args[0], err)
	}
	return nil
}

// boxLines: a screen's text as evidence, a line with its place each.
func boxLines(boxes []textBox) string {
	var b strings.Builder
	for _, x := range boxes {
		fmt.Fprintf(&b, "%5d %5d %5d %5d  %s\n", x.X, x.Y, x.Width, x.Height, x.Text)
	}
	return b.String()
}

func (d *driver) fail(step string, err error) {
	if d.failure == "" {
		d.failure = step + ": " + err.Error()
	}
	d.say("FEHLER in %s: %v", step, err)
	if boxes, e := d.o.text(); e == nil {
		os.WriteFile(filepath.Join(d.dir, "fehler-bildschirmtext.txt"), []byte(boxLines(boxes)), 0o644)
		d.say("  Bildschirmtext: %s", filepath.Join(d.dir, "fehler-bildschirmtext.txt"))
	}
	d.shot("fehler")
}

func (d *driver) run() int {
	steps := d.c.Steps
	d.total = len(steps) + 2
	d.say("Fall %s/%s – %s", d.area, d.id, d.c.Title)
	if d.c.Expected != "" {
		d.say("Erwartet: %s", d.c.Expected)
	}
	d.n = 1
	d.say("Schritt %d/%d: im Gast vorbereiten (Einstellungen, PII-Entscheidungen, Dateien)", d.n, d.total)
	err := d.guestRun("--vorbereite", d.area+"/"+d.id)
	steps = d.c.Steps // the guest may have chosen another model
	// the run on the router belongs to the serial the guest just named
	d.rep.start(d.reportArea(), d.reportCase(), d.c.Title, d.o.vm, d.plat, d.channel, d.serial, d.planned)
	if err != nil {
		d.fail(fmt.Sprintf("Schritt %d/%d (Vorbereitung)", d.n, d.total), err)
		return d.finish()
	}
	// what an earlier case left open (a dialog, a menu) goes first; a question of the system ends it
	if d.skipped != "" {
		d.say("übersprungen: %s – kein Schritt im Fenster", d.skipped)
		steps = nil
	} else if err := d.startState(); err != nil {
		d.fail(fmt.Sprintf("Schritt %d/%d (Ausgangslage)", d.n, d.total), err)
	} else {
		d.shot("start")
	}
	done := -1 // the last step that ran
	for i, s := range steps {
		if d.failure != "" {
			break
		}
		done = i
		d.n = i + 2
		desc := d.describe(s)
		d.say("Schritt %d/%d: %s", d.n, d.total, desc)
		var err error
		if d.left() <= 0 {
			err = fmt.Errorf("Zeitlimit %d s erreicht", d.c.Limit)
		} else {
			err = d.do(s)
		}
		name := stepKind(s)
		if n := str(s, "screenshot"); n != "" {
			name = n
		}
		if err != nil && flag1(s, "optional") {
			d.say("  nicht nötig: %v", err)
			err = nil
		}
		d.shot(fmt.Sprintf("schritt%02d-%s", d.n, name))
		if err != nil {
			d.fail(fmt.Sprintf("Schritt %d/%d (%s)", d.n, d.total, desc), err)
			break
		}
	}
	// steps marked »aufraeumen« (close a question of the system, acceptance beta 90 gui-audio:
	// »Nicht erlauben«) run after a failure in a step too – not when the start already failed (a
	// question of the system found there belongs to the person); they do not change the result
	if d.failure != "" && done >= 0 {
		for i := done + 1; i < len(steps); i++ {
			s := steps[i]
			if !flag1(s, "aufraeumen") {
				continue
			}
			d.n = i + 2
			desc := d.describe(s)
			d.say("Schritt %d/%d: %s (Aufräumen)", d.n, d.total, desc)
			if err := d.do(s); err != nil {
				d.say("  nicht nötig: %v", err)
			}
		}
	}
	// a file dialog the failed step left open goes at once: the next case finds the window as it should be
	if d.failure != "" && done >= 0 && d.closeDialogs() {
		d.say("  Dialog des gescheiterten Schritts geschlossen")
	}
	// the check in the guest also restores the settings and PII decisions: after a failure too
	d.n = d.total
	d.say("Schritt %d/%d: im Gast prüfen (Ergebnis des Auftrags, Aufräumen, Diagnose)", d.n, d.total)
	check := []string{"--pruefe", d.area + "/" + d.id}
	if d.suite != "" {
		if d.compare == "" {
			check = append(check, "--kurz") // the guest attaches its files to the case of the short suite
		}
	}
	if d.rep.started() {
		check = append(check, "--bericht") // the guest adds its files to this case (gast/…)
	}
	if err := d.guestRun(check...); err != nil && d.failure == "" {
		d.failure = fmt.Sprintf("Schritt %d/%d (Prüfung): %v", d.n, d.total, err)
		d.say("FEHLER: %v", err)
	}
	return d.finish()
}

func (d *driver) finish() int {
	result := "ERGEBNIS: ok"
	if d.skipped != "" {
		result = skipLine + d.skipped
	}
	known := d.c.known(d.plat)
	if d.failure != "" && known != "" {
		result = "ERGEBNIS: bekannt – " + known + " – " + d.failure
	} else if d.failure != "" {
		result = "ERGEBNIS: FEHLER – " + d.failure
	}
	if n := len(textTimes); n > 0 {
		var sum, top time.Duration
		for _, t := range textTimes {
			sum += t
			top = max(top, t)
		}
		d.say("Hinschauen: %d× · im Schnitt %.1f s · längstens %.1f s · Pause %.1f s · Takt %.1f s", n,
			(sum / time.Duration(n)).Seconds(), top.Seconds(), d.pause.Seconds(), d.poll.Seconds())
	}
	d.say("Dateien: %s", d.dir)
	d.report.WriteString(result + "\n")
	os.WriteFile(filepath.Join(d.dir, "bericht.txt"), d.report.Bytes(), 0o644)
	seconds := time.Since(d.t0).Seconds()
	data, _ := json.MarshalIndent(map[string]any{"area": d.area, "id": d.id, "vm": d.o.vm, "platform": d.plat, "ok": d.failure == "",
		"known": d.failure != "" && known != "", "failure": d.failure, "seconds": seconds, "started": d.t0.Format(time.RFC3339),
		"neu_gelesen": d.reread}, "", "  ")
	os.WriteFile(filepath.Join(d.dir, "ergebnis.json"), data, 0o644)
	if d.rep != nil {
		// the result line stays the last line of the output: a note about the router comes before it
		d.rep.line(result)
		status := "ok"
		if d.skipped != "" && d.failure == "" {
			status = "skipped"
		}
		if d.failure != "" && known != "" {
			status = "known"
		} else if d.failure != "" {
			status = "failed"
		}
		if problem := d.rep.finish(status, seconds, d.failure, d.dir); problem != "" {
			fmt.Fprintln(d.out, "Bericht an den Router: nicht vollständig gesendet – "+problem)
		}
	}
	fmt.Fprintln(d.out, result)
	if d.failure != "" && known == "" {
		return 1
	}
	return 0
}

// known: the known problem of the case on this platform, "" when none.
func (c caseDef) known(plat string) string {
	if k := c.Bekannt[plat]; k != "" {
		return k
	}
	return c.Bekannt["alle"]
}

// ---- cases and the guest -----------------------------------------------------------------------

func loadCases(files fs.FS, area string) ([]caseDef, map[string]any, error) {
	if !regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(area) {
		return nil, nil, fmt.Errorf("unbekannter Bereich „%s“", area)
	}
	raw, err := fs.ReadFile(files, area+"/faelle.json")
	if err != nil {
		return nil, nil, fmt.Errorf("unbekannter Bereich „%s“", area)
	}
	var doc struct {
		Faelle []caseDef `json:"faelle"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, err
	}
	var bank map[string]any
	if b, err := fs.ReadFile(files, area+"/daten/bank.json"); err == nil {
		json.Unmarshal(b, &bank)
	}
	return doc.Faelle, bank, nil
}

// textOf: the made-up text a case types (its args name it in daten/bank.json).
func textOf(bank map[string]any, args map[string]any) string {
	for _, part := range []string{"text", "verbessern"} {
		name, _ := args[part].(string)
		list, _ := bank[part].([]any)
		for _, x := range list {
			if m, _ := x.(map[string]any); m != nil && m["fall"] == name {
				t, _ := m["text"].(string)
				return t
			}
		}
	}
	return ""
}

func guestCommand(plat, python, script, out string) func(args ...string) []string {
	return func(args ...string) []string {
		args = append(append([]string{}, args...), "--aus", out)
		if python != "" && script != "" {
			return append([]string{python, script}, args...)
		}
		if plat == "windows" {
			quoted := make([]string, len(args))
			for i, a := range args {
				quoted[i] = "'" + strings.ReplaceAll(a, "'", "''") + "'"
			}
			return []string{"powershell", "-NoProfile", "-Command",
				`& "$env:APPDATA\opencode\python-env\uebersetzungen\venv\Scripts\python.exe" "$env:USERPROFILE\abnahme\abnahme.py" ` + strings.Join(quoted, " ")}
		}
		return append([]string{"/bin/sh", "-c",
			`exec "$HOME/.config/opencode/python-env/uebersetzungen/venv/bin/python" "$HOME/abnahme/abnahme.py" "$@"`, "sh"}, args...)
	}
}

func main() { os.Exit(run(os.Args[1:], os.Stdout)) }

func run(argv []string, out io.Writer) int {
	fl := flag.NewFlagSet("abnahme-gui", flag.ContinueOnError)
	fl.SetOutput(out)
	vm := fl.String("vm", "", "the test VM (osmates name), e.g. win-test")
	plat := fl.String("plattform", "", "mac or windows (the guest)")
	fall := fl.String("fall", "", "<area>/<id> of a GUI case")
	liste := fl.String("liste", "", "the GUI cases of an area")
	aus := fl.String("aus", filepath.Join(os.TempDir(), "abnahme-gui"), "folder on the host for report and screenshots")
	bin := fl.String("osmates", "/Applications/OSMates.app/Contents/Helpers/osmates", "the osmates command line")
	gPy := fl.String("gast-python", "", "Python in the guest (default: the area's environment)")
	gScript := fl.String("gast-abnahme", "", "abnahme.py in the guest (default: ~/abnahme/abnahme.py)")
	gOut := fl.String("gast-aus", "", "result folder in the guest (default: the shared folder abn-aus)")
	faelle := fl.String("faelle", "", "a folder with the cases instead of the built-in ones (development)")
	kurz := fl.Bool("kurz", false, "the case runs in the short acceptance before a release: it reports to the suite <area>-kurz")
	vergleich := fl.String("vergleich", "", "the comparison of models only (vergleich.json): lyric, rhapsody or ballad; reports to modellvergleich-<model>")
	berichtOrdner := fl.String("bericht", os.Getenv("ABNAHME_BERICHT_ORDNER"),
		"send the case to the router (page »Tests«): folder with llmrouter.url, llmrouter.key and nutzer.key of the VM's test user")
	if err := fl.Parse(argv); err != nil {
		return 2
	}
	var files fs.FS = abnahme.Files
	if *faelle != "" {
		files = os.DirFS(*faelle)
	}
	if *liste != "" {
		cases, _, err := loadCases(files, *liste)
		if err != nil {
			fmt.Fprintln(out, "ERGEBNIS: FEHLER –", err)
			return 1
		}
		for _, c := range cases {
			if c.Code == "gui" {
				fmt.Fprintf(out, "%-28s %-6s %4ds  %d Schritte  %s\n", c.ID, c.Plat, c.Limit, len(c.Steps)+2, c.Title)
			}
		}
		return 0
	}
	area, id, _ := strings.Cut(*fall, "/")
	if *vm == "" || id == "" || (*plat != "mac" && *plat != "windows") {
		fmt.Fprintln(out, "abnahme-gui --vm <name> --plattform mac|windows --fall <bereich>/<id> [--aus <ordner>]")
		return 2
	}
	cases, bank, err := loadCases(files, area)
	if err != nil {
		fmt.Fprintln(out, "ERGEBNIS: FEHLER –", err)
		return 1
	}
	var c *caseDef
	for i := range cases {
		if cases[i].ID == id && cases[i].Code == "gui" {
			c = &cases[i]
		}
	}
	if c == nil {
		fmt.Fprintf(out, "ERGEBNIS: FEHLER – kein GUI-Fall „%s“ in %s (die Fälle zeigt --liste %s)\n", id, area, area)
		return 1
	}
	if c.Plat != "both" && c.Plat != *plat {
		fmt.Fprintf(out, "ERGEBNIS: ok – übersprungen: nur für %s\n", c.Plat)
		return 0
	}
	compared := vergleichList(files)
	if *vergleich != "" && (*kurz || !slices.Contains([]string{"lyric", "rhapsody", "ballad"}, *vergleich) || !slices.Contains(compared, *fall)) {
		fmt.Fprintln(out, "ERGEBNIS: FEHLER – --vergleich lyric|rhapsody|ballad nur mit einem Fall aus vergleich.json und ohne --kurz")
		return 1
	}
	dir := filepath.Join(*aus, area, id)
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(out, "ERGEBNIS: FEHLER –", err)
		return 1
	}
	vars := map[string]string{"abn": "/Users/Shared/abn", "sep": "/", "alles": "cmd+a"}
	guestOut := "/Users/Shared/abn-aus"
	if *plat == "windows" {
		vars = map[string]string{"abn": `C:\Users\Public\abn`, "sep": `\`, "alles": "ctrl+a"}
		guestOut = `C:\Users\Public\abn-aus`
	}
	if *gOut != "" {
		guestOut = *gOut
	}
	// the work folder of the chat cases: <abn>/<area>/arbeit (skills-wissen, tambas, mail-kalender)
	vars["arbeit"] = vars["abn"] + vars["sep"] + area + vars["sep"] + "arbeit"
	// since Beta 183 a new chat gets a folder of its own, named by date and time (»2026-12-17
	// 15.02.48«): the folder button above the chat shows it instead of »Persönlicher Ordner«
	vars["heute"] = time.Now().Format("2006-01-02")
	vars["text"] = textOf(bank, c.Args)
	if cl, _ := bank["cloud"].(map[string]any); cl != nil {
		vars["cloudtext"], _ = cl["text"].(string)
	}
	limit := c.Limit
	if limit <= 0 {
		limit = 180
	}
	if s := os.Getenv("ABNAHME_LIMIT_S"); s != "" {
		limit, _ = strconv.Atoi(s)
	}
	d := &driver{o: osm{bin: *bin, vm: *vm}, plat: *plat, area: area, id: id, dir: dir, c: *c, vars: vars,
		guest: guestCommand(*plat, *gPy, *gScript, guestOut), out: out, report: &bytes.Buffer{}, t0: time.Now(),
		poll: envMS("ABNAHME_POLL_MS", 500), lookup: 15 * time.Second, pause: envMS("ABNAHME_PAUSE_MS", 500), rep: newReporter(*berichtOrdner)}
	d.deadline = d.t0.Add(time.Duration(limit) * time.Second)
	short := map[string]bool{}
	if *kurz {
		d.suite = area + "-kurz"
		for _, x := range shortList(files, area) {
			short[x] = true
		}
		if !short[id] {
			fmt.Fprintf(out, "ERGEBNIS: FEHLER – %s/%s gehört nicht zur kurzen Abnahme (»kurz« in bereiche.json)\n", area, id)
			return 1
		}
	}
	for _, x := range cases {
		if (x.Plat == "both" || x.Plat == *plat) && (!*kurz || short[x.ID]) {
			d.planned++
		}
	}
	if *vergleich != "" {
		d.compare, d.suite, d.planned = *vergleich, "modellvergleich-"+*vergleich, len(compared)
		inner := d.guest
		d.guest = func(args ...string) []string {
			if !slices.Contains([]string{"--vorbereite", "--warte", "--pruefe"}, args[0]) {
				return inner(args...) // --zeigen, --vorn: no case
			}
			return inner(append(slices.Clone(args), "--vergleich", *vergleich)...)
		}
	}
	if os.Getenv("ABNAHME_GUI_SCHNELL") != "" { // the self-test
		d.poll, d.pause, d.lookup = 20*time.Millisecond, 10*time.Millisecond, 500*time.Millisecond
	}
	return d.run()
}

// wordIn: target stands in line as a word of its own, in the same case.
func wordIn(line, target string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], target)
		if j < 0 {
			return false
		}
		j += i
		before, after := ' ', ' '
		if j > 0 {
			before, _ = utf8.DecodeLastRuneInString(line[:j])
		}
		if k := j + len(target); k < len(line) {
			after, _ = utf8.DecodeRuneInString(line[k:])
		}
		if !unicode.IsLetter(before) && !unicode.IsDigit(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) && before != '-' && after != '-' && before != '/' && after != '/' {
			return true
		}
		i = j + len(target)
	}
}

// reportArea: the suite the case reports to on the router – the area, or its short acceptance.
func (d *driver) reportArea() string {
	if d.suite != "" {
		return d.suite
	}
	return d.area
}

// reportCase: the case's name on the router – in the comparison of models without »-rhapsody«, which the
// ID says whatever model ran (lib/modellwahl.py fallname).
func (d *driver) reportCase() string {
	if d.compare != "" {
		return strings.TrimSuffix(d.id, "-rhapsody")
	}
	return d.id
}

// vergleichList: the cases of the comparison of models (vergleich.json).
func vergleichList(files fs.FS) []string {
	raw, err := fs.ReadFile(files, "vergleich.json")
	if err != nil {
		return nil
	}
	var v struct{ Alltag, Komplex []string }
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return append(v.Alltag, v.Komplex...)
}

// shortList: the cases of an area's short acceptance (bereiche.json »kurz«).
func shortList(files fs.FS, area string) []string {
	raw, err := fs.ReadFile(files, "bereiche.json")
	if err != nil {
		return nil
	}
	var b struct {
		Bereiche map[string]struct {
			Kurz []string `json:"kurz"`
		} `json:"bereiche"`
	}
	if json.Unmarshal(raw, &b) != nil {
		return nil
	}
	return b.Bereiche[area].Kurz
}

// envMS: a wait in milliseconds from the environment, else the default (1.5 s pause and 1 s
// polling until beta 133; 0.5 s each since 134 – the driver waits for what it expects anyway).
func envMS(name string, def int) time.Duration {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v >= 0 {
		return time.Duration(v) * time.Millisecond
	}
	return time.Duration(def) * time.Millisecond
}
