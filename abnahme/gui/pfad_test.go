package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func ctl(depth int, role, name, value string, x, y int) element {
	e := element{Depth: depth, Role: role, Name: name, Value: value}
	if depth == 0 {
		e.App = "brain-setup-app.exe"
		return e
	}
	e.Box = &struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}{X: x, Y: y, Width: 80, Height: 20}
	return e
}

// the dialog as win-test lists it (Beta 301): the name's field with its value, »Open« and »Cancel«
func dialogElements() []element {
	return []element{ctl(0, "dialog", fileDialog, "", 0, 0), ctl(1, "combobox", "File name:", "", 500, 700), ctl(2, "textbox", "File name:", "{field}", 500, 700),
		ctl(1, "button", "Open", "", 1000, 740), ctl(1, "button", "Cancel", "", 1100, 740), ctl(0, "window", "Brain-Agent", "", 0, 0)}
}

func messageElements() []element {
	return append([]element{ctl(0, "dialog", fileDialog, "", 0, 0), ctl(1, "button", "OK", "", 1050, 440), ctl(2, "button", "Close", "", 1100, 330)}, dialogElements()...)
}

func fileState() fakeState {
	st := screens()
	st.Screens["message"] = append(slices.Clone(st.Screens["dialog"]), textBox{Text: "File not found.", X: 820, Y: 380, Width: 90, Height: 16})
	st.ElementsOn = map[string][]element{"dialog": dialogElements(), "message": messageElements()}
	st.On["click:OK"], st.On["click:Cancel"] = "dialog", "done"
	return st
}

const typed = `type C:\Users\Public\abn\Darlehensvertrag.docx`

func TestGUIFileNameReadBackBeforeOpen(t *testing.T) {
	for _, mangled := range []int{0, 1, 2} {
		st := fileState()
		st.Mangle = 0
		cases := strings.Replace(caseJSON, `{"tippe": "{text}"},`, "", 1)
		dir, state := setup(t, st, cases)
		if mangled > 0 { // the letters get lost in the dialog only
			st.Mangle = mangled
			dir, state = setup(t, st, cases)
		}
		out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
		got := calls(t, state)
		n := 0
		for _, c := range got {
			if c == typed {
				n++
			}
		}
		if code != 0 || n != mangled+1 {
			t.Fatalf("%d lost: exit %d, typed %d times\n%s", mangled, code, n, out)
		}
		if mangled > 0 && !strings.Contains(out, "statt „C:\\Users\\Public\\abn\\Darlehensvertrag.docx“") {
			t.Error("the report does not name the wrong path:\n" + out)
		}
		if mangled > 0 && !slices.Contains(got, "key ctrl+a") {
			t.Error("typed again without selecting the wrong path")
		}
	}
}

// Wrong three times: nothing is opened, the dialog goes, the case fails.
func TestGUIFileNameNeverRight(t *testing.T) {
	st := fileState()
	st.Mangle = 9
	dir, state := setup(t, st, strings.Replace(caseJSON, `{"tippe": "{text}"},`, "", 1))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	got := calls(t, state)
	if code != 1 || !strings.Contains(out, "auch nach dreimal Tippen (nichts geöffnet)") {
		t.Fatalf("%d\n%s", code, out)
	}
	if slices.Contains(got, "key return") {
		t.Error("return pressed with a wrong path")
	}
	if !strings.Contains(strings.Join(got, "\n"), "click 1140 750") {
		t.Error("the dialog stayed open")
	}
}

// »File not found«: the message goes with »OK«, the dialog with »Cancel«, the case fails with the reason.
func TestGUIFileDialogRefuses(t *testing.T) {
	st := fileState()
	st.On["key:return"] = "message"
	dir, state := setup(t, st, strings.Replace(caseJSON, `{"tippe": "{text}"},`, "", 1))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	got := strings.Join(calls(t, state), "\n")
	if code != 1 || !strings.Contains(out, "der Dateidialog nahm „C:\\Users\\Public\\abn\\Darlehensvertrag.docx“ nicht an") {
		t.Fatalf("%d\n%s", code, out)
	}
	ok, cancel := strings.Index(got, "click 1090 450"), strings.Index(got, "click 1140 750")
	if ok < 0 || cancel < ok {
		t.Errorf("»OK« at %d, then »Cancel« at %d:\n%s", ok, cancel, got)
	}
}

// What an earlier case left open goes before the first step, also when Escape does not reach it.
func TestGUIStartStateClosesTheMessage(t *testing.T) {
	st := fileState()
	st.Screen = "message"
	st.On["click:Cancel"] = "start"
	dir, _ := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 0 || !strings.Contains(out, "noch offen von einem früheren Fall") || !strings.Contains(out, "offener Dialog: »OK«") || !strings.Contains(out, "offener Dialog: »Abbrechen«") {
		t.Fatalf("%d\n%s", code, out)
	}
}

// A dialog nothing closes: the case does not start.
func TestGUIStartStateGivesUp(t *testing.T) {
	st := fileState()
	st.Screen = "message"
	delete(st.On, "click:OK")
	dir, _ := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "(Ausgangslage): „Datei für Brain-Agent wählen“ eines früheren Falls lässt sich nicht schließen") {
		t.Fatalf("%d\n%s", code, out)
	}
}

// The guest says the case runs with Lyric: title, texts and the click in the model menu follow, the ID not.
func TestGUIModelTheGuestChose(t *testing.T) {
	st := screens()
	st.Screens["start"] = append(st.Screens["start"], textBox{Text: "Lyric", X: 900, Y: 800, Width: 60, Height: 20})
	st.Model = "Modellwechsel: rhapsody-4.1 Rhapsody -> lyric-4 Lyric"
	cases := `{"faelle": [{"id": "x-rhapsody", "title": "X (Rhapsody)", "platforms": "both", "limit_s": 60, "expected": "", "code": "gui", "pruefe": "p",
	  "komplex": true, "args": {"modell": "rhapsody-4.1"}, "schritte": [{"modell": "Rhapsody"}]}]}`
	dir, state := setup(t, st, cases)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/x-rhapsody")
	if code != 0 || !strings.Contains(out, "schon gewählt: Lyric") || strings.Contains(out, "gewählt: Rhapsody") {
		t.Fatalf("%d\n%s", code, out)
	}
	if !strings.Contains(strings.Join(calls(t, state), "\n"), "uebersetzungen/x-rhapsody") {
		t.Error("the ID changed")
	}
	c := caseDef{ID: "x-rhapsody", Title: "X (Rhapsody)", Args: map[string]any{"modell": "rhapsody-4.1"}}.withModel("rhapsody-4.1", "Rhapsody", "lyric-4", "Lyric")
	if c.ID != "x-rhapsody" || c.Title != "X (Lyric)" || c.Args["modell"] != "lyric-4" {
		t.Errorf("%+v", c)
	}
}

// --vergleich reaches the guest with every call for the case, not with --zeigen; only cases of vergleich.json.
func TestGUIComparisonOfModels(t *testing.T) {
	st := screens()
	st.Screens["start"] = append(st.Screens["start"], textBox{Text: "Ballad", X: 900, Y: 800, Width: 60, Height: 20})
	st.Model = "Modellwechsel: rhapsody-4.1 Rhapsody -> ballad-4 Ballad"
	cases := `{"faelle": [{"id": "x-rhapsody", "title": "X (Rhapsody)", "platforms": "both", "limit_s": 60, "expected": "", "code": "gui", "pruefe": "p",
	  "args": {"modell": "rhapsody-4.1"}, "schritte": [{"modell": "Rhapsody"}]}]}`
	dir, state := setup(t, st, cases)
	args := []string{"--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/x-rhapsody", "--vergleich", "ballad"}
	if out, code := drive(t, dir, args...); code != 1 || !strings.Contains(out, "vergleich.json") {
		t.Fatalf("a case outside the list ran: %d\n%s", code, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "faelle", "vergleich.json"), []byte(`{"alltag": ["uebersetzungen/x-rhapsody"], "komplex": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := drive(t, dir, args...)
	if code != 0 || !strings.Contains(out, "schon gewählt: Ballad") {
		t.Fatalf("%d\n%s", code, out)
	}
	for _, c := range calls(t, state) {
		if !strings.Contains(c, "abnahme.py") {
			continue
		}
		forCase := strings.Contains(c, "--vorbereite") || strings.Contains(c, "--pruefe") || strings.Contains(c, "--warte")
		if strings.Contains(c, "--vergleich") != forCase {
			t.Error(c)
		}
	}
	d := &driver{id: "x-rhapsody", compare: "ballad", suite: "modellvergleich-ballad"}
	if d.reportCase() != "x" || d.reportArea() != "modellvergleich-ballad" {
		t.Error(d.reportCase(), d.reportArea())
	}
}

func TestHeadingReadWithAnO(t *testing.T) {
	for in, want := range map[string]string{"Ouellen": "Quellen", "• Ouellen:": "• Quellen:", "»Ouartal« und Ouote": "»Quartal« und Quote", "Outlook-Dateien": "Outlook-Dateien",
		"ohne Quellen": "ohne Quellen", "Bouelle": "Bouelle"} {
		if got := readQ(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	st := screens()
	st.Screens["start"] = append(st.Screens["start"], textBox{Text: "Ouellen", X: 737, Y: 512, Width: 61, Height: 14})
	cases := `{"faelle": [{"id": "x", "title": "X", "platforms": "both", "limit_s": 60, "expected": "", "code": "gui", "pruefe": "p", "schritte": [{"klicke": "Quellen", "letztes": true, "wort": true}]}]}`
	dir, state := setup(t, st, cases)
	if out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/x"); code != 0 || !strings.Contains(strings.Join(calls(t, state), "\n"), "click 767 519") {
		t.Fatalf("%d\n%s", code, out)
	}
}
