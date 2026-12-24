package main

// Beta 219 on the VMs: text the recognition reads differently (»wanlen« for »wählen«), the file
// dialog not recognised (the path went into the file list and started renaming), and the longer
// settings page (»Ende« scrolled the cards the cases need out of view).

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opencode4brain/abnahme"
)

func TestOCRVariantsAreFound(t *testing.T) {
	line := func(s string) []textBox { return []textBox{{Text: s, X: 100, Y: 100, Width: 300, Height: 20}} }
	for _, read := range []string{
		"Datei für Brain-Agent wanlen", // win-test, beta 219
		"Datei fur Brain-Agent wählen",
		"Datei für Brain–Agent wahlen",
		"Datei  für Brain-Agent wäh1en",
		"Dateifür Brain-Agent wählen",
	} {
		if !screenHas(line(read), fileDialog) {
			t.Errorf("%q: the file dialog's title not recognised", read)
		}
	}
	for _, read := range []string{"Ordner für Brain-Agent wählen", "Datei für Brain-Agent", "Brain-Agent"} {
		if screenHas(line(read), fileDialog) {
			t.Errorf("%q taken for the file dialog", read)
		}
	}
	if !screenHas(line("Chats aufraumen"), "Chats aufräumen") || !screenHas(line("Neue Funde in neuen Cnats"), "Neue Funde in neuen Chats") {
		t.Error("umlaut or h/n not folded")
	}
	// short targets only as written; »pruefe_nicht« only as written
	if screenHas(line("Pll"), "PII") {
		t.Error("a short target folded")
	}
	if screenHasExact(line("Datei für Brain-Agent wanlen"), fileDialog) {
		t.Error("the exact check folds")
	}
	// a click finds the line as read too
	if h, ok := find(nil, line("Automatisch scnützen"), "Automatisch schützen", "", "", 0); !ok || h.y != 110 {
		t.Errorf("click on a line read differently: %v %v", h, ok)
	}
}

const pickFile = `[{"fenster": true}, {"klicke": "Datei wählen …"}, {"datei_waehlen": "{abn}{sep}Darlehensvertrag.docx"}]`

// Windows reads the title wrongly: the dialog is still recognised, the path goes into the name field.
func TestGUIFileDialogReadDifferently(t *testing.T) {
	st := screens()
	st.Screens["start"] = st.Screens["done"]
	st.Screens["dialog"] = append(append([]textBox{}, st.Screens["done"]...), textBox{Text: "Datei für Brain-Agent wanlen", X: 500, Y: 200, Width: 300, Height: 24})
	dir, state := setup(t, st, oneCase(pickFile))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "key alt+n\ntype C:") || strings.Index(got, "key alt+n") > strings.Index(got, "type C:") {
		t.Errorf("the path not typed into the name field (Alt+N first):\n%s", got)
	}
}

// Only by its name field and cancel button (the title not read at all): recognised too.
func TestGUIFileDialogByItsFieldAndButton(t *testing.T) {
	st := screens()
	st.Screens["start"] = st.Screens["done"]
	st.Screens["dialog"] = append(append([]textBox{}, st.Screens["done"]...),
		textBox{Text: "File name:", X: 300, Y: 700, Width: 80, Height: 20}, textBox{Text: "Cancel", X: 900, Y: 740, Width: 60, Height: 20})
	dir, state := setup(t, st, oneCase(pickFile))
	if out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe"); code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	if got := strings.Join(calls(t, state), "\n"); !strings.Contains(got, "type C:") {
		t.Errorf("not typed:\n%s", got)
	}
}

// No dialog recognised: nothing typed, Escape, and the step fails with the reason.
func TestGUIFileDialogNotThereTypesNothing(t *testing.T) {
	st := screens()
	st.Screens["start"] = st.Screens["done"]
	st.Screens["dialog"] = append(append([]textBox{}, st.Screens["done"]...), textBox{Text: "Darlehensvertrag.docx", X: 500, Y: 400, Width: 200, Height: 20})
	dir, state := setup(t, st, oneCase(pickFile))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "der Dateidialog öffnete sich nicht (Escape gedrückt, nichts getippt)") {
		t.Fatalf("%d\n%s", code, out)
	}
	got := calls(t, state)
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "type ") || strings.Contains(joined, "key alt+n") || strings.Contains(joined, "key return") {
		t.Errorf("typed into what was there:\n%s", joined)
	}
	click := strings.Index(joined, "click 960 880")
	if click < 0 || !strings.Contains(joined[click:], "key escape") {
		t.Errorf("no Escape after the click:\n%s", joined)
	}
}

// A card further up a long page: from the top a page at a time, not to the end.
func TestGUIScrollToACard(t *testing.T) {
	st := screens()
	top := []textBox{{Text: "Einstellungen", X: 40, Y: 300, Width: 100, Height: 20}, {Text: "Kosten", X: 400, Y: 600, Width: 80, Height: 20}}
	mid := []textBox{{Text: "Einstellungen", X: 40, Y: 300, Width: 100, Height: 20}, {Text: "Neue Funde in neuen Chats", X: 400, Y: 300, Width: 220, Height: 20},
		{Text: "Ich entscheide  Automatisch schützen", X: 400, Y: 340, Width: 320, Height: 24}}
	end := []textBox{{Text: "Einstellungen", X: 40, Y: 300, Width: 100, Height: 20}, {Text: "Theme", X: 400, Y: 300, Width: 80, Height: 20}}
	st.Screens = map[string][]textBox{"start": end, "top": top, "mid": mid, "end": end}
	// »Page Down« does nothing here (an unknown key): the space bar pages
	st.On = map[string]string{"key:home": "top", "key:space": "mid", "click:Automatisch schützen": "end"}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"scrolle_zu": "Automatisch schützen"}, {"pruefe_text": "Ich entscheide"}, {"klicke": "Automatisch schützen"}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "key home") || !strings.Contains(got, "key pagedown") || !strings.Contains(got, "key space") || strings.Contains(got, "key end") {
		t.Errorf("not paged from the top:\n%s", got)
	}
	if !strings.Contains(out, "blättere zu „Automatisch schützen“") {
		t.Errorf("step not described:\n%s", out)
	}
}

// A text that is nowhere on the page: the page's end ends the paging, the case fails, and every page
// looked at is kept as picture and text. Also when »Home« stops on its way and the text lies above
// (mac-test, Beta 297, a fault of the app): the driver must not hide that.
func TestGUIScrollToWhatIsNotThere(t *testing.T) {
	line := func(text string) []textBox { return []textBox{{Text: text, X: 400, Y: 300, Width: 220, Height: 20}} }
	st := screens()
	st.Screens = map[string][]textBox{"start": line("Quellen"), "oben": line("Kurzfassung"), "mitte": line("Teilfragen"), "ende": line("Kosten")}
	st.On = map[string]string{"key:home": "mitte", "key:pagedown": "ende"}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"scrolle_zu": "Kurzfassung"}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code == 0 || !strings.Contains(out, "„Kurzfassung“ nicht auf der Seite") {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if n := strings.Count(got, "key pagedown"); n < 2 || n > 3 || strings.Count(got, "key space") > 2 {
		t.Errorf("the page's end did not end the paging:\n%s", got)
	}
	var texts []string
	filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil && strings.Contains(filepath.Base(p), "-blaettern") {
			raw, _ := os.ReadFile(p)
			if strings.HasSuffix(p, ".txt") {
				texts = append(texts, string(raw))
			} else if len(raw) == 0 {
				t.Errorf("%s is empty", p)
			}
		}
		return nil
	})
	if all := strings.Join(texts, ""); len(texts) < 3 || !strings.Contains(texts[0], "Teilfragen") || !strings.Contains(all, "Kosten") || strings.Contains(all, "Kurzfassung") {
		t.Errorf("the pages are not kept: %q", texts)
	}
}

// The settings cases page to their card, none presses »Ende« any more.
func TestSettingsCasesPageToTheirCard(t *testing.T) {
	for _, c := range []struct{ area, id, to string }{{"pii-modus", "gui-einstellungen-vorgabe", "Automatisch schützen"}, {"loeschen", "vor-aufbewahrung", "Dabei auch löschen"}} {
		cases, _, err := loadCases(abnahme.Files, c.area)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, cd := range cases {
			if cd.ID != c.id {
				continue
			}
			found = true
			var scroll, end bool
			for _, s := range cd.Steps {
				// »rad_bis«: the mouse wheel (mac-test, beta 263: the keys did not move the settings page)
				scroll = scroll || str(s, "scrolle_zu") == c.to || str(s, "rad_bis") == c.to
				end = end || strings.EqualFold(str(s, "taste"), "end")
			}
			if !scroll || end {
				t.Errorf("%s/%s: scrolle_zu %v, Ende %v", c.area, c.id, scroll, end)
			}
		}
		if !found {
			t.Errorf("%s/%s missing", c.area, c.id)
		}
	}
}

// beta 241, mac-test: the recognition read the skills popup's row »Infografik« as »nfografik«
func TestFirstLetterDroppedBesideAnIcon(t *testing.T) {
	rows := []textBox{
		{Text: "Nicht dabei", X: 1633, Y: 1219, Width: 149, Height: 23},
		{Text: "nfografik", X: 1721, Y: 1274, Width: 135, Height: 34},
		{Text: "Grafiken und Diagramme als Datei", X: 1716, Y: 1316, Width: 395, Height: 23},
	}
	if h, ok := find(nil, rows, "Infografik", "", "rechtes", 0); !ok || h.y != 1291 {
		t.Errorf("row without its first letter not found: %v %v", h, ok)
	}
	// only a whole line: »grafik« inside another line never counts, nor a short target
	if _, ok := find(nil, []textBox{{Text: "Die nfografik-Datei", X: 1, Y: 1, Width: 100, Height: 20}}, "Infografik", "", "", 0); ok {
		t.Error("a part of a line taken")
	}
	if _, ok := find(nil, []textBox{{Text: "ission", X: 1, Y: 1, Width: 100, Height: 20}}, "Mission", "", "", 0); ok {
		t.Error("a short target taken without its first letter")
	}
}

// beta 242, win-test: the menu entry »Löschen …« was read »f Löschen ...« (its icon as a letter)
func TestMenuEntryBehindItsIcon(t *testing.T) {
	menu := []textBox{
		{Text: "/ Umbenennen ...", X: 524, Y: 604, Width: 118, Height: 20},
		{Text: "• Behalten (nicht automatisch löschen)", X: 525, Y: 749, Width: 237, Height: 14},
		{Text: "f Löschen ...", X: 524, Y: 779, Width: 88, Height: 20},
	}
	if h, ok := find(nil, menu, "Löschen …", "", "", 0); !ok || h.y != 789 {
		t.Errorf("entry behind its icon not found: %v %v", h, ok)
	}
	if h, ok := find(nil, menu[:2], "Löschen …", "", "", 0); ok {
		t.Errorf("»löschen« inside another entry taken: %v", h)
	}
}
