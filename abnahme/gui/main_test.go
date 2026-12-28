package main

// The driver against a stand-in osmates: this test binary answers as osmates when ABN_FAKE names
// its state file (screens with their text, what a click, a key or text leads to, timed changes).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"opencode4brain/abnahme"
)

type fakeState struct {
	Screen   string               `json:"screen"`
	Since    time.Time            `json:"since"`
	Screens  map[string][]textBox `json:"screens"`
	On       map[string]string    `json:"on"`
	After    map[string]fakeAfter `json:"after"`
	Calls    []string             `json:"calls"`
	ExecFail string               `json:"execFail"`
	ExecSkip string               `json:"execSkip"`
	Elements []element            `json:"elements"`
	// controls of one screen; the value »{field}« is what was typed last, »Mangle« times without its third letter
	ElementsOn map[string][]element `json:"elementsOn"`
	Field      string               `json:"field"`
	Mangle     int                  `json:"mangle"`
	Model      string               `json:"model"` // the guest's line »Modellwechsel: …«
}

type fakeAfter struct {
	S    float64 `json:"s"`
	Next string  `json:"next"`
}

func TestMain(m *testing.M) {
	if path := os.Getenv("ABN_FAKE"); path != "" {
		os.Exit(fakeOsmates(path, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeOsmates(path string, args []string) int {
	var st fakeState
	raw, _ := os.ReadFile(path)
	json.Unmarshal(raw, &st)
	defer func() {
		out, _ := json.Marshal(st)
		os.WriteFile(path, out, 0o644)
	}()
	move := func(key string) {
		next, ok := st.On[st.Screen+">"+key] // on this screen only
		if !ok {
			next, ok = st.On[key]
		}
		if ok {
			st.Screen, st.Since = next, time.Now()
		}
	}
	if a, ok := st.After[st.Screen]; ok && time.Since(st.Since).Seconds() >= a.S {
		st.Screen, st.Since = a.Next, time.Now()
	}
	if len(args) < 3 || args[0] != "vm" {
		return 64
	}
	switch args[1] {
	case "screenshot":
		os.WriteFile(args[4], bytes.Repeat([]byte("p"), 2000), 0o644)
		fmt.Printf("Saved %s\nframe f-%d\n", args[4], len(st.Calls))
		st.Calls = append(st.Calls, "screenshot")
	case "text":
		out, _ := json.Marshal(st.Screens[st.Screen])
		os.Stdout.Write(out)
	case "elements":
		if els, ok := st.ElementsOn[st.Screen]; ok {
			els = slices.Clone(els)
			for i := range els {
				els[i].Value = strings.Replace(els[i].Value, "{field}", st.Field, 1)
			}
			out, _ := json.Marshal(map[string]any{"id": "r1", "mode": "interactive", "tree": map[string]any{"elements": els}})
			os.Stdout.Write(out)
			return 0
		}
		if st.Elements == nil {
			fmt.Fprintln(os.Stderr, `{"kind":"failed","message":"no accessibility here"}`)
			return 1
		}
		out, _ := json.Marshal(map[string]any{"id": "r1", "mode": "interactive", "tree": map[string]any{"elements": st.Elements}})
		os.Stdout.Write(out)
	case "click":
		x, _ := strconv.Atoi(args[3])
		y, _ := strconv.Atoi(args[4])
		st.Calls = append(st.Calls, fmt.Sprintf("click %d %d %s", x, y, strings.Join(args[5:], " ")))
		for _, b := range st.Screens[st.Screen] {
			if x >= b.X && x <= b.X+b.Width && y >= b.Y && y <= b.Y+b.Height {
				move("click:" + b.Text)
			}
		}
		for _, e := range append(slices.Clone(st.Elements), st.ElementsOn[st.Screen]...) {
			if e.Box != nil && x >= e.Box.X && x <= e.Box.X+e.Box.Width && y >= e.Box.Y && y <= e.Box.Y+e.Box.Height {
				move("click:" + e.Name)
			}
		}
	case "type":
		st.Calls = append(st.Calls, "type "+args[3])
		if st.Field = args[3]; st.Mangle > 0 {
			st.Field, st.Mangle = args[3][:len(args[3])-7]+args[3][len(args[3])-6:], st.Mangle-1
		}
		move("type:" + args[3])
	case "key":
		st.Calls = append(st.Calls, "key "+args[3])
		move("key:" + args[3])
	case "scroll":
		dy := args[len(args)-1]
		st.Calls = append(st.Calls, "scroll "+dy)
		move("scroll:" + dy)
	case "exec":
		line := strings.Join(args[2:], " ")
		st.Calls = append(st.Calls, "exec "+line)
		switch {
		case strings.Contains(line, "--zeigen"):
			move("exec:--zeigen")
		case strings.Contains(line, "--vorn"):
			move("exec:--vorn")
		default:
			move("exec:")
		}
		if strings.Contains(line, "--vorbereite") {
			fmt.Println("09:00:00  +    0.1 s  Stand: beta 98") // the serial the host reports the case to
			if st.Model != "" {
				fmt.Println("09:00:00  +    0.1 s  " + st.Model)
			}
		}
		if st.ExecSkip != "" && strings.Contains(line, "--vorbereite") {
			fmt.Println("ERGEBNIS: ok – übersprungen: " + st.ExecSkip)
			return 0
		}
		if st.ExecFail != "" && strings.Contains(line, st.ExecFail) {
			fmt.Println("Schritt 2/6: Fall · abn-x-2")
			fmt.Println("ERGEBNIS: FEHLER – Inhalt (erwartet en, ist de)")
			return 1
		}
		fmt.Println("ERGEBNIS: ok")
	default:
		return 64
	}
	return 0
}

const caseJSON = `{"faelle": [
  {"id": "gui-probe", "title": "Probe", "platforms": "both", "requires": ["host"], "limit_s": 60, "expected": "läuft durch",
   "code": "gui", "pruefe": "p_text", "args": {"text": "Brief"}, "schritte": [
    {"fenster": true},
    {"klicke": "Übersetzungen"},
    {"klicke": "Text verbessern", "rolle": "Reiter"},
    {"klicke": "Text eingeben oder einfügen …"},
    {"taste": "{alles}"},
    {"tippe": "{text}"},
    {"klicke": "Übersetzen", "rolle": "Knopf", "letztes": true},
    {"warte_auf_text": "Läuft", "max_s": 5, "optional": true},
    {"warte_bis_weg": "Läuft", "max_s": 5},
    {"pruefe_text": "Kopieren"},
    {"pruefe_nicht": "deepseek"},
    {"klicke": "Datei wählen …"},
    {"datei_waehlen": "{abn}{sep}Darlehensvertrag.docx"},
    {"screenshot": "ende"}]}
]}`

func setup(t *testing.T, st fakeState, cases string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "faelle", "uebersetzungen", "daten"), 0o755)
	os.WriteFile(filepath.Join(dir, "faelle", "uebersetzungen", "faelle.json"), []byte(cases), 0o644)
	os.WriteFile(filepath.Join(dir, "faelle", "uebersetzungen", "daten", "bank.json"), []byte(`{"text": [{"fall": "Brief", "text": "Sehr geehrte Frau Muster,\nanbei der Vertrag."}]}`), 0o644)
	if st.Screen == "" {
		st.Screen = "start"
	}
	st.Since = time.Now()
	raw, _ := json.Marshal(st)
	state := filepath.Join(dir, "state.json")
	os.WriteFile(state, raw, 0o644)
	t.Setenv("ABN_FAKE", state)
	t.Setenv("ABNAHME_GUI_SCHNELL", "1")
	return dir, state
}

func screens() fakeState {
	page := []textBox{
		{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20},
		{Text: "Text übersetzen  Text verbessern  Audio  Dokumente  Glossar", X: 330, Y: 90, Width: 500, Height: 20},
		{Text: "Text eingeben oder einfügen …", X: 340, Y: 310, Width: 300, Height: 20},
		{Text: "Übersetzen", X: 730, Y: 790, Width: 100, Height: 26},
	}
	running := append(append([]textBox{}, page...), textBox{Text: "Läuft", X: 345, Y: 140, Width: 40, Height: 16})
	done := append(append([]textBox{}, page...), textBox{Text: "Kopieren", X: 760, Y: 870, Width: 70, Height: 20},
		textBox{Text: "Datei wählen …", X: 900, Y: 870, Width: 120, Height: 20})
	// the file dialog is open until the first return
	dialog := append(append([]textBox{}, done...), textBox{Text: fileDialog, X: 500, Y: 200, Width: 300, Height: 24})
	return fakeState{
		Screens: map[string][]textBox{"start": {{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20}}, "page": page, "running": running, "done": done, "dialog": dialog},
		On:      map[string]string{"click:Übersetzungen": "page", "click:Übersetzen": "running", "click:Datei wählen …": "dialog", "key:return": "done"},
		After:   map[string]fakeAfter{"running": {S: 0.2, Next: "done"}},
	}
}

func drive(t *testing.T, dir string, args ...string) (string, int) {
	var out bytes.Buffer
	code := run(append([]string{"--osmates", os.Args[0], "--faelle", filepath.Join(dir, "faelle"), "--aus", filepath.Join(dir, "aus")}, args...), &out)
	return out.String(), code
}

func calls(t *testing.T, state string) []string {
	var st fakeState
	raw, _ := os.ReadFile(state)
	json.Unmarshal(raw, &st)
	return st.Calls
}

func TestGUIStepsLikeAPerson(t *testing.T) {
	dir, state := setup(t, screens(), caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(out), "ERGEBNIS: ok") {
		t.Fatalf("%d\n%s", code, out)
	}
	for i := 1; i <= 16; i++ {
		if !strings.Contains(out, fmt.Sprintf("Schritt %d/16: ", i)) {
			t.Errorf("no line for step %d:\n%s", i, out)
		}
	}
	got := strings.Join(calls(t, state), "\n")
	for _, want := range []string{
		"exec --desktop mac-test -- /bin/sh -c", "--vorbereite uebersetzungen/gui-probe --aus /Users/Shared/abn-aus",
		"click 100 360 --frame f-", // »Übersetzungen«: the middle of its box, with the frame of the screenshot
		"click 543 100 --frame",    // »Text verbessern«: its part of the line
		"key cmd+a", "type Sehr geehrte Frau Muster,", "key return", "type anbei der Vertrag.",
		"click 780 803", // »Übersetzen« (the button, not the tab)
		"key cmd+shift+g", "type /Users/Shared/abn/Darlehensvertrag.docx",
		"--pruefe uebersetzungen/gui-probe",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("osmates not called with %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "click 580 100") {
		t.Error("clicked the middle of the tab line")
	}
	files, _ := os.ReadDir(filepath.Join(dir, "aus", "uebersetzungen", "gui-probe"))
	pngs := 0
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".png") {
			pngs++
		}
	}
	if pngs < 14 {
		t.Errorf("a screenshot after every step: %d", pngs)
	}
	for _, f := range []string{"bericht.txt", "ergebnis.json"} {
		if _, err := os.Stat(filepath.Join(dir, "aus", "uebersetzungen", "gui-probe", f)); err != nil {
			t.Error(err)
		}
	}
}

func TestGUIElementNotFound(t *testing.T) {
	broken := strings.Replace(caseJSON, `{"klicke": "Text verbessern", "rolle": "Reiter"}`, `{"klicke": "Gibt es nicht"}`, 1)
	dir, state := setup(t, screens(), broken)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "ERGEBNIS: FEHLER – Schritt 4/16 (klicke „Gibt es nicht“): „Gibt es nicht“ nicht gefunden") {
		t.Fatalf("%d\n%s", code, out)
	}
	text, err := os.ReadFile(filepath.Join(dir, "aus", "uebersetzungen", "gui-probe", "fehler-bildschirmtext.txt"))
	if err != nil || !strings.Contains(string(text), "Text eingeben oder einfügen") {
		t.Errorf("no screen text: %v %s", err, text)
	}
	if !strings.Contains(strings.Join(calls(t, state), "\n"), "--pruefe uebersetzungen/gui-probe") {
		t.Error("no check (and clean-up) in the guest after the failure")
	}
}

func TestGUIWaitTimesOut(t *testing.T) {
	st := screens()
	delete(st.After, "running") // the job never ends
	dir, _ := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "(warte, bis „Läuft“ weg ist): „Läuft“ blieb länger als 5 s") {
		t.Fatalf("%d\n%s", code, out)
	}
}

func TestGUIGuestCheckFails(t *testing.T) {
	st := screens()
	st.ExecFail = "--pruefe"
	dir, _ := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "gast | ERGEBNIS: FEHLER – Inhalt") || !strings.Contains(out, "ERGEBNIS: FEHLER – Schritt 16/16 (Prüfung): im Gast: FEHLER – Inhalt") {
		t.Fatalf("%d\n%s", code, out)
	}
}

// The guest's preparation skips the case (mail-kalender: the allow-list is empty): no step of the
// window, the check in the guest still runs (its clean-up), the result is »übersprungen«.
func TestGUIGuestSkipsTheCase(t *testing.T) {
	st := screens()
	st.ExecSkip = "Freigabeliste leer"
	dir, state := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(out), "ERGEBNIS: ok – übersprungen: Freigabeliste leer") {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if strings.Contains(got, "click ") || strings.Contains(got, "type ") || !strings.Contains(got, "--pruefe") {
		t.Fatalf("steps ran or no check:\n%s", got)
	}
}

func TestGUIElementsFirstAndWindows(t *testing.T) {
	st := screens()
	box := &struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}{X: 700, Y: 780, Width: 120, Height: 40}
	st.Elements = []element{{Ref: "k1", Role: "button", Name: "Übersetzen", Box: box}}
	dir, state := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	for _, want := range []string{"click 760 800", "key ctrl+a", `type C:\Users\Public\abn\Darlehensvertrag.docx`, "-- powershell -NoProfile -Command",
		`'--vorbereite' 'uebersetzungen/gui-probe' '--aus' 'C:\Users\Public\abn-aus'`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "cmd+shift+g") {
		t.Error("the Mac's »Go to folder« on Windows")
	}
	if !strings.Contains(out, "gefunden: Element button bei (760,800)") {
		t.Error(out)
	}
}

// Every GUI case that ships: known steps, a check in the guest, a text where it types one.
func TestShippedGUICases(t *testing.T) {
	entries, _ := fs.Glob(abnahme.Files, "*/faelle.json")
	n := 0
	for _, e := range entries {
		area := filepath.Dir(e)
		cases, bank, err := loadCases(abnahme.Files, area)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			if c.Code != "gui" {
				continue
			}
			n++
			if c.Pruefe == "" || c.Limit <= 0 || c.Limit > 900 || len(c.Steps) == 0 {
				t.Errorf("%s: %+v", c.ID, c)
			}
			for _, s := range c.Steps {
				if stepKind(s) == "" {
					t.Errorf("%s: unknown step %v", c.ID, s)
				}
				if v, _ := s["tippe"].(string); v == "{text}" && textOf(bank, c.Args) == "" {
					t.Errorf("%s: no text for {text}", c.ID)
				}
			}
		}
	}
	if n < 12 {
		t.Errorf("%d GUI cases", n)
	}
}

func oneCase(steps string) string {
	return `{"faelle": [{"id": "gui-probe", "title": "Probe", "platforms": "both", "requires": ["host"], "limit_s": 60,
	  "expected": "läuft durch", "code": "gui", "pruefe": "p_text", "args": {}, "schritte": ` + steps + `}]}`
}

// A question of the system in front of the window: the case stops at once and says so; the
// guest still cleans up.
func TestGUISystemPromptStops(t *testing.T) {
	st := screens()
	st.Screens["start"] = []textBox{{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20},
		{Text: "Darf „Brain Setup\" auf dein Mikrofon", X: 1381, Y: 493, Width: 484, Height: 33},
		{Text: "zugreifen?", X: 1381, Y: 525, Width: 144, Height: 29},
		{Text: "Nicht erlauben", X: 1409, Y: 656, Width: 186, Height: 29}, {Text: "Erlauben", X: 1716, Y: 656, Width: 116, Height: 23}}
	dir, state := setup(t, st, caseJSON)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "(Ausgangslage): eine Abfrage des Systems ist offen") || !strings.Contains(out, "Mikrofon zugreifen?") {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "--pruefe uebersetzungen/gui-probe") {
		t.Error("no clean-up in the guest")
	}
	if strings.Contains(got, "click") {
		t.Errorf("the driver clicked although a system question was open:\n%s", got)
	}
}

// A click on a list that opens nothing is tried again.
func TestGUIListThatDidNotOpen(t *testing.T) {
	page := []textBox{{Text: "Apple (auf dem M4)", X: 400, Y: 200, Width: 160, Height: 20}}
	st := fakeState{
		Screens: map[string][]textBox{"start": page, "missed": page,
			"list": append(append([]textBox{}, page...), textBox{Text: "Canto", X: 400, Y: 240, Width: 160, Height: 20})},
		On: map[string]string{"click:Apple (auf dem M4)": "missed"},
	}
	// the first click changes nothing on the screen; the next one opens the list
	st.After = map[string]fakeAfter{"missed": {S: 0, Next: "missed2"}}
	st.Screens["missed2"] = page
	dir, state := setup(t, st, oneCase(`[{"klicke": "Apple (auf dem M4)", "oeffnet": "Canto"}, {"klicke": "Canto"}]`))
	// a second click from »missed2« opens it
	raw, _ := os.ReadFile(state)
	var s fakeState
	json.Unmarshal(raw, &s)
	s.On["click:Apple (auf dem M4)"] = "missed"
	s.After["missed2"] = fakeAfter{S: 0, Next: "armed"}
	s.Screens["armed"] = page
	raw, _ = json.Marshal(s)
	os.WriteFile(state, raw, 0o644)
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	_ = code
	if !strings.Contains(out, "nichts geöffnet – noch einmal") {
		t.Fatalf("no second click:\n%s", out)
	}
	n := strings.Count(strings.Join(calls(t, state), "\n"), "click 480 210")
	if n < 2 {
		t.Errorf("clicked %d times", n)
	}
}

// Only controls of Brain Agent's own windows count: a button of the same name in a window behind it is
// never clicked (mac-test, Beta 294: »Abbrechen« of Apple's installer).
func TestGUIOnlyButtonsOfBrainAgent(t *testing.T) {
	at := func(x, y int) *struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	} {
		return &struct {
			X      int `json:"x"`
			Y      int `json:"y"`
			Width  int `json:"width"`
			Height int `json:"height"`
		}{x, y, 100, 20}
	}
	installer := []element{{App: "Install Command Line Developer Tools", Role: "dialog"}, {Depth: 2, Role: "button", Name: "Abbrechen", Box: at(1600, 670)}}
	brain := []element{{App: "Brain Setup", Role: "window", Name: "Brain-Agent"}, {Depth: 3, Role: "button", Name: "Abbrechen", Box: at(1500, 1040)}}
	st := fakeState{Screens: map[string][]textBox{"start": {{Text: "Sind alle informiert?", X: 1200, Y: 900, Width: 300, Height: 20}}}}
	st.Elements = append(append([]element{}, installer...), brain...)
	dir, state := setup(t, st, oneCase(`[{"klicke": "Abbrechen", "rolle": "Knopf"}]`))
	out, _ := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "click 1550 1050") || strings.Contains(got, "click 1650 680") {
		t.Fatalf("clicked the button of another program:\n%s\n%s", got, out)
	}
	if n := len(ownWindows(installer)); n != 0 {
		t.Errorf("%d controls of another program kept", n)
	}
	if n := len(ownWindows([]element{{Role: "button", Name: "Mehr"}})); n != 1 {
		t.Error("a list without programs must stay as it is")
	}
	for app, want := range map[string]bool{"brain-setup-app.exe": true, "Hex": true, "Mail": false, "TextEdit": false, "OUTLOOK.EXE": false} {
		if ownApp(app) != want {
			t.Errorf("%s: %v", app, !want)
		}
	}
}

// Beta 296, mac-test: »Quellen« (letztes) hit the marker below the answer, an element whose name ends in
// »ohne Quellenangabe«, and its popover hid the answer. As a word it is the heading – and without a
// heading nothing is hit, so the case fails. Names and places from ev-296/r/gremium.
func TestSourcesHeadingNotTheMarker(t *testing.T) {
	marker := element{Role: "combobox", Name: "Belege: 25 mit Quelle, 2 ohne Quellenangabe", Box: &struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}{X: 1175, Y: 1212, Width: 60, Height: 30}}
	count := textBox{Text: "Geprüft: 25 mit Quelle • 2 ohne Quellenangabe", X: 1153, Y: 344, Width: 595, Height: 28}
	for _, head := range []string{"Quellen", "Quellen:"} {
		h, ok := find([]element{marker}, []textBox{count, {Text: head, X: 1172, Y: 690, Width: 121, Height: 29}}, "Quellen", "", "letztes-wort", 0)
		if !ok || h.y != 690+29/2 {
			t.Errorf("%s: got %+v %v", head, h, ok)
		}
	}
	// the old way hits the marker, the new one nothing: only »ohne Quellenangabe« is on the screen
	if h, ok := find([]element{marker}, []textBox{count}, "Quellen", "", "letztes", 0); !ok || h.y != 1212+15 {
		t.Errorf("the old way no longer shows the fault: %+v %v", h, ok)
	}
	if h, ok := find([]element{marker}, []textBox{count}, "Quellen", "", "letztes-wort", 0); ok {
		t.Errorf("»ohne Quellenangabe« counts as the heading: %+v", h)
	}
	// the same through the whole driver: the case fails and nothing is clicked
	st := fakeState{Screens: map[string][]textBox{"start": {count}}, Elements: []element{marker}}
	dir, state := setup(t, st, oneCase(`[{"klicke": "Quellen", "letztes": true, "wort": true, "max_s": 1}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code == 0 || !strings.Contains(out, "„Quellen“ nicht gefunden") || strings.Contains(strings.Join(calls(t, state), "\n"), "click ") {
		t.Errorf("%d\n%s\n%v", code, out, calls(t, state))
	}
}

// The shipped steps of »bericht-viele« after »Als Tabelle speichern«: the link counts by its first line
// (mac- and win-test, Beta 296: its second line »24.xlsx« was not read), and nothing else on that screen
// does. Lines from ev-296/belege_bericht-viele and ev-296/r/bericht-viele.
func TestTableLinkOfManyFigures(t *testing.T) {
	raw, err := fs.ReadFile(abnahme.Files, "belege/faelle.json")
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	var list []any
	if json.Unmarshal(raw, &file) == nil {
		for _, v := range file {
			if l, ok := v.([]any); ok {
				list = l
			}
		}
	} else if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	var steps []map[string]any
	for _, c := range list {
		if m, _ := c.(map[string]any); m != nil && m["id"] == "bericht-viele" {
			for _, s := range m["schritte"].([]any) {
				steps = append(steps, s.(map[string]any))
			}
		}
	}
	at := slices.IndexFunc(steps, func(s map[string]any) bool { return str(s, "klicke") == "Als Tabelle speichern" })
	wait := slices.IndexFunc(steps, func(s map[string]any) bool { return str(s, "warte_auf_text") == "xlsx" })
	// between them only the way to the link: saved, and the wheel down to it (win-test, Beta 307)
	if at < 1 || wait <= at || wait > at+4 || str(steps[at-1], "warte_bis_weg") != "Belege Jahresbericht" {
		t.Fatalf("the steps around the click: %v", steps)
	}
	line := func(text string, x, y int) textBox { return textBox{Text: text, X: x, Y: y, Width: 600, Height: 29} }
	around := []textBox{line("Jahresbericht Kennzahlen ...", 307, 1188), line("• Belege", 1921, 186), line("Belege in diesem Chat", 1344, 270),
		line("In diesem Chat prüfen", 1344, 340), line("Geprüft: 40 mit Quelle", 1344, 400), line("Als Tabelle speichern", 1370, 820),
		line("Die Bank spendete 145.000 Euro an Vereine (jahresbericht.md, Abschnitt Betrieb).", 1220, 990), line("jahresbericht.md, Abschnitte Bilanz, Ertrag, Kunden", 1220, 1130)}
	link := append(slices.Clone(around), line("Belege Jahresbericht Kennzahlen abrufen 2026-12-", 1344, 883))
	short := func(m map[string]any) map[string]any { c := maps.Clone(m); c["max_s"] = 1; return c }
	run := func(start, after []textBox) (string, int) {
		part, _ := json.Marshal([]map[string]any{short(steps[at-1]), short(steps[at]), short(steps[wait])})
		st := fakeState{Screens: map[string][]textBox{"start": start, "danach": after}, On: map[string]string{"click:Als Tabelle speichern": "danach"}}
		dir, _ := setup(t, st, oneCase(string(part)))
		return drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	}
	if out, code := run(around, link); code != 0 {
		t.Errorf("the link is there: %d\n%s", code, out)
	}
	if out, code := run(around, around); code == 0 || !strings.Contains(out, "„xlsx“ erschien nicht") {
		t.Errorf("no link, but the case passes: %d\n%s", code, out)
	}
	if out, code := run(link, link); code == 0 || !strings.Contains(out, "„Belege Jahresbericht“ blieb länger") {
		t.Errorf("the text was there before the click, but the case passes: %d\n%s", code, out)
	}
}

// The bar above the chat moves after a new chat: the button is looked up again before the click. The
// fake goes on one screen with every call; for some length the bar moves right after the first look.
func TestGUIButtonOfTheBarThatMoves(t *testing.T) {
	bar := func(x int) []textBox {
		return []textBox{{Text: "Skills", X: x - 200, Y: 80, Width: 60, Height: 20}, {Text: "Wissen", X: x, Y: 80, Width: 60, Height: 20}}
	}
	moved := 0
	for n := 1; n <= 14; n++ {
		st := fakeState{
			Screens: map[string][]textBox{"moved": bar(1100),
				"skills": {{Text: "Skills in diesem Chat", X: 900, Y: 120, Width: 200, Height: 20}},
				"wissen": append(bar(1100), textBox{Text: "Handbuch", X: 1000, Y: 160, Width: 90, Height: 20})},
			On:     map[string]string{"click:Skills": "skills", "click:Wissen": "wissen"},
			After:  map[string]fakeAfter{},
			Screen: "s0",
		}
		for i := 0; i < n; i++ {
			next := fmt.Sprintf("s%d", i+1)
			if i == n-1 {
				next = "moved"
			}
			st.Screens[fmt.Sprintf("s%d", i)] = bar(900)
			st.After[fmt.Sprintf("s%d", i)] = fakeAfter{S: 0, Next: next}
		}
		dir, state := setup(t, st, oneCase(`[{"klicke": "Wissen", "rechtes": true, "wort": true, "merke": true}, {"klicke": "Handbuch", "neu": true}]`))
		out, _ := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
		if !strings.Contains(out, "gerückt: von (930,90) nach (1130,90)") {
			continue
		}
		moved++
		got := strings.Join(calls(t, state), "\n")
		if !strings.Contains(got, "click 1130 90") || strings.Contains(got, "click 930 90") {
			t.Fatalf("not clicked where the button came to rest:\n%s\n%s", got, out)
		}
		if !strings.Contains(got, "click 1045 170") {
			t.Errorf("the row of its popup was not found:\n%s\n%s", got, out)
		}
	}
	if moved == 0 {
		t.Error("the bar never moved between the look and the click")
	}
}

// The PII review shows only a few rows: a value not on the screen is found through the search.
func TestGUIPIIRowThroughTheSearch(t *testing.T) {
	review := []textBox{{Text: "Q Suchen ...", X: 246, Y: 270, Width: 169, Height: 31},
		{Text: "PII-Prüfung · 7 neue Funde", X: 700, Y: 120, Width: 300, Height: 24},
		{Text: "Suchen", X: 720, Y: 200, Width: 80, Height: 20},
		{Text: "Erika Musterfrau", X: 720, Y: 300, Width: 160, Height: 20},
		{Text: "maskieren  Fehlalarm  Auswahl aufheben  Alle maskieren  Alle Fehlalarm", X: 900, Y: 240, Width: 560, Height: 20},
		{Text: "Nur dieser Chat  In allen Chats", X: 1000, Y: 700, Width: 320, Height: 24}}
	// the value starts right of the row's checkbox; the checkbox has no text (a box only for the fake)
	filtered := append(append([]textBox{}, review[:2]...), textBox{Text: "Max Beispiel", X: 720, Y: 200, Width: 120, Height: 20},
		textBox{Text: "Max Beispiel", X: 806, Y: 300, Width: 120, Height: 20},
		textBox{Text: "Kästchen", X: 715, Y: 302, Width: 14, Height: 16}, review[4], review[5])
	selected := append(append([]textBox{}, filtered...), textBox{Text: "1 ausgewählt", X: 720, Y: 240, Width: 100, Height: 20})
	st := fakeState{Screens: map[string][]textBox{"start": {{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20}}, "review": review, "filtered": filtered, "selected": selected},
		On: map[string]string{"exec:--zeigen": "review", "type:Max Beispiel": "filtered", "click:Kästchen": "selected"}}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"pii_antwort": "Klartext", "wert": "Max Beispiel"}]`))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	for _, want := range []string{"click 760 210", "type Max Beispiel", "click 722 310"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "click 330 285") {
		t.Error("typed into the sidebar's search")
	}
	if strings.Contains(got, "click 866 310") {
		t.Error("clicked the value, not the checkbox")
	}
	if i, j := strings.Index(got, "type Max Beispiel"), strings.Index(got, "click 722 310"); i < 0 || j < i {
		t.Errorf("the row before the search:\n%s", got)
	}
}

// Text left in the field from an earlier case (no placeholder, a history line in the window): the
// field is found by its counter, emptied and typed into; the counter shows the text's length.
func TestGUITextFieldWithLeftovers(t *testing.T) {
	letter := "Sehr geehrte Frau Muster,\nanbei der Vertrag."
	n := utf8.RuneCountInString(letter)
	base := []textBox{{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20},
		{Text: "Sehr geehrte Frau Muster, anbei der Vertrag. (Verlauf)", X: 40, Y: 420, Width: 260, Height: 18}}
	with := func(extra ...textBox) []textBox { return append(append([]textBox{}, base...), extra...) }
	field := textBox{Text: "Feld", X: 330, Y: 300, Width: 500, Height: 400}
	st := fakeState{Screens: map[string][]textBox{
		"start": base,
		"old":   with(field, textBox{Text: "Dear Sir or Madam, old text", X: 340, Y: 310, Width: 300, Height: 20}, textBox{Text: "321 Zeichen", X: 340, Y: 712, Width: 90, Height: 18}),
		"empty": with(field, textBox{Text: "Text eingeben oder einfügen …", X: 340, Y: 310, Width: 300, Height: 20}, textBox{Text: "0 Zeichen", X: 340, Y: 712, Width: 70, Height: 18}),
		"typed": with(field, textBox{Text: "Sehr geehrte Frau Muster,", X: 340, Y: 310, Width: 300, Height: 20}, textBox{Text: fmt.Sprintf("%d Zeichen", n), X: 340, Y: 712, Width: 80, Height: 18}),
	}, On: map[string]string{"exec:--zeigen": "old", "key:delete": "empty", "type:anbei der Vertrag.": "typed"}}
	steps := `[{"fenster": true}, {"textfeld": "{text}"}]`
	cases := strings.Replace(oneCase(steps), `"args": {}`, `"args": {"text": "Brief"}`, 1)
	dir, state := setup(t, st, cases)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := calls(t, state)
	var clicked bool
	for _, c := range got {
		var x, y int
		if _, err := fmt.Sscanf(c, "click %d %d", &x, &y); err == nil {
			clicked = true
			if x < field.X || x > field.X+field.Width || y < field.Y || y > field.Y+field.Height {
				t.Errorf("click outside the field: %s", c)
			}
		}
	}
	if !clicked {
		t.Errorf("no click:\n%s", strings.Join(got, "\n"))
	}
	if j := strings.Join(got, "\n"); !strings.Contains(j, "key cmd+a\nkey delete") || !strings.Contains(j, "type anbei der Vertrag.") {
		t.Errorf("not emptied and typed:\n%s", j)
	}
}

// mac-test, beta 119: Mail lay over Brain Agent after »Zugriff erlauben«; the step »vorn« brings
// the window back without changing the page, and then the text is found.
func TestGUIStepVornBringsTheWindowBack(t *testing.T) {
	mail := []textBox{{Text: "Auf meinem Mac", X: 400, Y: 300, Width: 160, Height: 20}}
	front := []textBox{{Text: "Mail und Kalender", X: 600, Y: 120, Width: 200, Height: 24}, {Text: "Erlaubt", X: 700, Y: 400, Width: 80, Height: 20}}
	st := fakeState{Screens: map[string][]textBox{"start": mail, "front": front}, On: map[string]string{"exec:--vorn": "front"}}
	dir, state := setup(t, st, oneCase(`[{"vorn": true}, {"warte_auf_text": "Erlaubt", "max_s": 2}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 || !strings.Contains(out, "Brain Agent nach vorn") {
		t.Fatalf("%d\n%s", code, out)
	}
	if got := strings.Join(calls(t, state), "\n"); !strings.Contains(got, "--vorn") || strings.Contains(got, "--zeigen") {
		t.Fatalf("calls:\n%s", got)
	}
}

// Typing that goes nowhere stops the case with a clear reason instead of a later »not found«.
func TestGUITextFieldTypingLost(t *testing.T) {
	field := textBox{Text: "Feld", X: 330, Y: 300, Width: 500, Height: 400}
	empty := []textBox{{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20}, field, {Text: "0 Zeichen", X: 340, Y: 712, Width: 70, Height: 18}}
	st := fakeState{Screens: map[string][]textBox{"start": empty[:1], "empty": empty}, On: map[string]string{"exec:--zeigen": "empty"}}
	cases := strings.Replace(oneCase(`[{"fenster": true}, {"textfeld": "{text}"}]`), `"args": {}`, `"args": {"text": "Brief"}`, 1)
	dir, _ := setup(t, st, cases)
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code == 0 || !strings.Contains(out, "der Text kam nicht ganz ins Textfeld") {
		t.Fatalf("%d\n%s", code, out)
	}
}

// mac, beta 75: the typed value is the exact text of the search field, the row only a part of a
// longer line; the row below the search counts, not the search.
func TestGUIPIIRowNotTheSearchText(t *testing.T) {
	head := []textBox{{Text: "PII-Prüfung · 7 neue Funde", X: 700, Y: 120, Width: 300, Height: 24},
		{Text: "Nur dieser Chat  In allen Chats", X: 1000, Y: 700, Width: 320, Height: 24},
		{Text: "maskieren  Fehlalarm  Auswahl aufheben  Alle maskieren  Alle Fehlalarm", X: 900, Y: 240, Width: 560, Height: 20}}
	review := append(append([]textBox{}, head...), textBox{Text: "Suchen", X: 720, Y: 200, Width: 80, Height: 20})
	filtered := append(append([]textBox{}, head...), textBox{Text: "Max Beispiel", X: 720, Y: 200, Width: 120, Height: 20},
		textBox{Text: "6 Max Beispiel Übersetzung", X: 790, Y: 300, Width: 260, Height: 20},
		textBox{Text: "Kästchen", X: 715, Y: 302, Width: 14, Height: 16})
	selected := append(append([]textBox{}, filtered...), textBox{Text: "1 ausgewählt", X: 720, Y: 240, Width: 100, Height: 20})
	st := fakeState{Screens: map[string][]textBox{"start": {{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20}}, "review": review, "filtered": filtered, "selected": selected},
		On: map[string]string{"exec:--zeigen": "review", "type:Max Beispiel": "filtered", "click:Kästchen": "selected"}}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"pii_antwort": "Klartext", "wert": "Max Beispiel"}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, strings.Join(calls(t, state), "\n"))
	}
	for _, c := range calls(t, state) {
		var x, y int
		if _, err := fmt.Sscanf(c, "click %d %d", &x, &y); err == nil && y == 210 && x > 760 {
			t.Errorf("clicked in the search's line: %s", c)
		}
	}
}

func TestCounterReadsLetterO(t *testing.T) {
	for in, want := range map[string]int{"O Zeichen": 0, "0 Zeichen": 0, "1O4 Zeichen": 104, "Zeichen: 5": -1} {
		_, n, ok := counter([]textBox{{Text: in}})
		if (want < 0 && ok) || (want >= 0 && (!ok || n != want)) {
			t.Errorf("%q: %d %v", in, n, ok)
		}
	}
}

// beta 77: above the table the filter line (mac) or the dialog's text (Windows) holds the value too;
// the row is the one below the header »Bewertung«.
func TestGUIPIIRowBelowTheHeader(t *testing.T) {
	head := []textBox{{Text: "PII-Prüfung · 7 neue Funde", X: 700, Y: 120, Width: 300, Height: 24},
		{Text: "Nur dieser Chat  In allen Chats", X: 1000, Y: 700, Width: 320, Height: 24},
		{Text: "maskieren  Fehlalarm  Auswahl aufheben  Alle maskieren  Alle Fehlalarm", X: 900, Y: 240, Width: 560, Height: 20}}
	review := append(append([]textBox{}, head...), textBox{Text: "Suchen", X: 720, Y: 200, Width: 80, Height: 20})
	filtered := append(append([]textBox{}, head...), textBox{Text: "Suchen", X: 720, Y: 200, Width: 80, Height: 20},
		textBox{Text: "Alle 8  Person 2  Max Beispiel", X: 760, Y: 280, Width: 300, Height: 20},
		textBox{Text: "# Inhalt Art Bewertung", X: 760, Y: 330, Width: 400, Height: 20},
		textBox{Text: "6 Max Beispiel Übersetzung", X: 790, Y: 380, Width: 260, Height: 20},
		textBox{Text: "Kästchen", X: 715, Y: 382, Width: 14, Height: 16},
		textBox{Text: "Berater Max Beispiel oder per E-Mail an", X: 790, Y: 520, Width: 300, Height: 20})
	selected := append(append([]textBox{}, filtered...), textBox{Text: "1 ausgewählt", X: 720, Y: 240, Width: 100, Height: 20})
	st := fakeState{Screens: map[string][]textBox{"start": {{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20}}, "review": review, "filtered": filtered, "selected": selected},
		On: map[string]string{"exec:--zeigen": "review", "type:Max Beispiel": "filtered", "click:Kästchen": "selected"}}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"pii_antwort": "Klartext", "wert": "Max Beispiel"}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s", code, out, strings.Join(calls(t, state), "\n"))
	}
	for _, c := range calls(t, state) {
		var x, y int
		if _, err := fmt.Sscanf(c, "click %d %d", &x, &y); err == nil && (y > 250 && y < 340 || y > 500 && y < 600) {
			t.Errorf("clicked outside the row: %s", c)
		}
	}
}

// A known problem (»bekannt« for the platform): the failure is reported as known and the case
// does not fail; on another platform it stays FEHLER.
func TestGUIKnownProblem(t *testing.T) {
	st := screens()
	st.Screens["start"] = []textBox{{Text: "Übersetzungen", X: 40, Y: 350, Width: 120, Height: 20},
		{Text: "Darf „Brain Setup\" auf dein Mikrofon", X: 1381, Y: 493, Width: 484, Height: 33},
		{Text: "zugreifen?", X: 1381, Y: 525, Width: 144, Height: 29}}
	caseJSON := strings.Replace(oneCase(`[{"fenster": true}, {"klicke": "Übersetzungen"}]`), `"code": "gui"`, `"code": "gui", "bekannt": {"mac": "Mikrofon-Abfrage"}`, 1)
	for plat, want := range map[string]int{"mac": 0, "windows": 1} {
		dir, _ := setup(t, st, caseJSON)
		out, code := drive(t, dir, "--vm", "mac-test", "--plattform", plat, "--fall", "uebersetzungen/gui-probe")
		if code != want || (want == 0) != strings.Contains(out, "ERGEBNIS: bekannt – Mikrofon-Abfrage – ") {
			t.Fatalf("%s: %d\n%s", plat, code, out)
		}
	}
}

// A visible-text check with »oder«: the recognition reads „Apple (auf der M4)“ one run and
// „Applq (auf dem M4)“ the next (win-test, beta 80); any of the readings counts.
func TestGUICheckTextWithAlternatives(t *testing.T) {
	st := screens()
	st.Screens["page"] = append(st.Screens["page"], textBox{Text: "Applq (auf der M4)", X: 400, Y: 200, Width: 160, Height: 20})
	for steps, want := range map[string]int{
		`[{"fenster": true}, {"klicke": "Übersetzungen"}, {"pruefe_text": "Apple (auf dem M4)", "oder": ["Apple (auf", "auf der M4"]}]`: 0,
		`[{"fenster": true}, {"klicke": "Übersetzungen"}, {"pruefe_text": "Apple (auf dem M4)", "max_s": 0.2}]`:                         1,
	} {
		dir, _ := setup(t, st, oneCase(steps))
		out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
		if code != want {
			t.Fatalf("%s: %d\n%s", steps, code, out)
		}
	}
}

// A step marked »aufraeumen« runs after a failed step too (acceptance beta 90, gui-audio: the
// question about the microphone stayed open after the case had failed); not after a failed start.
func TestGUICleanUpAfterAFailure(t *testing.T) {
	steps := `[{"fenster": true}, {"klicke": "Gibt es nicht"}, {"screenshot": "ende"},
	  {"klicke": "Übersetzungen", "optional": true, "aufraeumen": true, "max_s": 2}]`
	dir, state := setup(t, screens(), oneCase(steps))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 1 || !strings.Contains(out, "ERGEBNIS: FEHLER – Schritt 3/6 (klicke „Gibt es nicht“)") || !strings.Contains(out, "(Aufräumen)") {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "click 100 360") || strings.Index(got, "click 100 360") > strings.Index(got, "--pruefe") {
		t.Errorf("no clean-up click before the check:\n%s", got)
	}
	if strings.Contains(out, "Schritt 4/6") {
		t.Errorf("a step after the failure ran:\n%s", out)
	}
}

// beta 104, mac-test: the exact »Persönlicher Ordner« under the new chat in the sidebar must not win
// over the bar above the chat, read as »• Persönlicher Ordner v«.
func TestRightPrefersTheBarOverAnExactSidebarLine(t *testing.T) {
	boxes := []textBox{
		{Text: "Persönlicher Ordner", X: 250, Y: 1180, Width: 120, Height: 20},
		{Text: "• Persönlicher Ordner v", X: 823, Y: 171, Width: 312, Height: 20},
	}
	h, ok := find(nil, boxes, "Persönlicher Ordner", "", "rechtes", 0)
	if !ok || h.x < 823 {
		t.Fatalf("got %+v %v", h, ok)
	}
	if h, _ := find(nil, boxes, "Persönlicher Ordner", "", "", 0); h.x > 400 {
		t.Fatalf("without a pick the exact line stays first: %+v", h)
	}
}

// beta 105, mac-test: »Wissen« must hit the bar's button, not the path in »Verschoben nach …/skills-wissen/arbeit«.
func TestWordSkipsAPath(t *testing.T) {
	boxes := []textBox{
		{Text: "Verschoben nach /Users/Shared/abn/skills-wissen/arbeit", X: 1540, Y: 418, Width: 698, Height: 24},
		{Text: "• Wissen O", X: 1707, Y: 176, Width: 172, Height: 29},
		{Text: "Wissen", X: 250, Y: 700, Width: 80, Height: 20},
	}
	h, ok := find(nil, boxes, "Wissen", "", "rechtes-wort", 0)
	if !ok || h.y != 176+29/2 {
		t.Fatalf("got %+v %v", h, ok)
	}
}

func TestAPopupRowIsLookedForOnlyInTextThatCameWithThePopup(t *testing.T) {
	// beta 105, mac-test: »Abnahme Produkte« was clicked in the first answer, not in the popup
	base := []textBox{
		{Text: "• Wissen O", X: 1707, Y: 176, Width: 172, Height: 29},
		{Text: "Die Sammlung Abnahme Produkte nennt 15 EUR.", X: 1500, Y: 1055, Width: 700, Height: 24},
	}
	now := []textBox{
		{Text: "• Wissen O", X: 1707, Y: 176, Width: 172, Height: 29},
		{Text: "Wissen in diesem Chat", X: 1400, Y: 420, Width: 260, Height: 24},
		{Text: "Abnahme Produkte", X: 1420, Y: 520, Width: 210, Height: 24},
		// the answer's line beside the popup, read anew in part
		{Text: "Abnahme Produkte nennt 15 EUR.", X: 1800, Y: 1058, Width: 400, Height: 24},
	}
	h, ok := find(nil, newText(now, base), "Abnahme Produkte", "", "rechtes", 0)
	if !ok || h.y != 520+24/2 {
		t.Fatalf("got %+v %v", h, ok)
	}
	if _, ok := find(nil, newText(base, base), "Abnahme Produkte", "", "rechtes", 0); ok {
		t.Fatal("a line that was there before counts")
	}
}

func TestOutlookGuardIsAQuestionOfTheSystem(t *testing.T) {
	boxes := []textBox{{Text: "Microsoft Outlook"}, {Text: "Ein Programm versucht, auf E-Mail-Adressinformationen zuzugreifen, die in Outlook"},
		{Text: "gespeichert sind. Wenn dies unerwartet ist, klicken Sie auf »Verweigern«."}}
	if p := systemPrompt(boxes); !strings.Contains(p, "versucht, auf E-Mail-Adressinformationen zuzugreifen") {
		t.Fatalf("Outlook's question not seen: %q", p)
	}
	if p := systemPrompt([]textBox{{Text: "A program is trying to access e-mail address information stored in Outlook."}}); p == "" {
		t.Fatal("the English question not seen")
	}
}

// abnahme/loeschen: »Mehr« shows only on the row under the mouse; the one on the chat's row counts,
// not that of another row or another button.
func TestChatMenuTakesMoreOnTheChatsRow(t *testing.T) {
	box := func(x, y int) *struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	} {
		return &struct {
			X      int `json:"x"`
			Y      int `json:"y"`
			Width  int `json:"width"`
			Height int `json:"height"`
		}{X: x, Y: y, Width: 24, Height: 24}
	}
	els := []element{
		{Role: "button", Name: "Mehr", Box: box(300, 188)},
		{Role: "button", Name: "Mehr", Box: box(300, 238)},
		{Role: "button", Name: "Ordner wählen", Box: box(300, 250)},
		{Role: "text", Name: "Mehr", Box: box(300, 250)},
	}
	h, ok := moreOnRow(els, 250)
	if !ok || h.y != 250 {
		t.Fatalf("got %+v %v", h, ok)
	}
	if _, ok := moreOnRow(els, 400); ok {
		t.Fatal("a button far from the row counts")
	}
}

func TestGUIChatMenuStep(t *testing.T) {
	st := screens()
	st.Screens["start"] = append(st.Screens["start"], textBox{Text: "Abnahme Löschen", X: 60, Y: 240, Width: 160, Height: 20})
	st.Elements = []element{{Role: "button", Name: "Mehr", Box: &struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}{X: 290, Y: 238, Width: 24, Height: 24}}}
	dir, state := setup(t, st, oneCase(`[{"fenster": true}, {"menue_am_chat": "Abnahme Löschen"}]`))
	out, code := drive(t, dir, "--vm", "mac-test", "--plattform", "mac", "--fall", "uebersetzungen/gui-probe")
	if code != 0 {
		t.Fatalf("%d\n%s", code, out)
	}
	got := strings.Join(calls(t, state), "\n")
	if !strings.Contains(got, "click 140 250") || !strings.Contains(got, "click 302 250") || strings.Index(got, "click 140 250") > strings.Index(got, "click 302 250") {
		t.Errorf("not the chat, then »Mehr«:\n%s", got)
	}
}

func TestCounterReadsAnEmptyFieldAsZero(t *testing.T) {
	for _, text := range []string{"0 Zeichen", "O Zeichen", "Zeichen", "© Zeichen", "0Zeichen"} {
		if _, n, ok := counter([]textBox{{Text: text}}); !ok || n != 0 {
			t.Errorf("%q: %d %v", text, n, ok)
		}
	}
	if _, n, ok := counter([]textBox{{Text: "Zeichen"}, {Text: "416 Zeichen"}}); !ok || n != 416 {
		t.Errorf("a number wins: %d %v", n, ok)
	}
	if _, _, ok := counter([]textBox{{Text: "Zeichensatz"}}); ok {
		t.Error("Zeichensatz is no counter")
	}
}

func TestMoreOnAMergedRow(t *testing.T) {
	var els []element
	if err := json.Unmarshal([]byte(`[{"role":"button","name":"Abnahme Loeschprobe 2026-12-18 08.50.47 Mehr","box":{"x":216,"y":1120,"width":538,"height":96}}]`), &els); err != nil {
		t.Fatal(err)
	}
	h, ok := moreOnRow(els, 1151)
	if !ok || h.x != 216+538-32 || h.y != 1168 {
		t.Fatalf("%+v %v", h, ok)
	}
	if _, ok := moreOnRow(els, 900); ok {
		t.Error("another row")
	}
}

func TestTypePartsCutsBackslashN(t *testing.T) {
	got := typeParts(`printf hallo > "C:\Users\Public\abn\sperren\arbeit\neu.txt"`)
	want := []string{`printf hallo > "C:\Users\Public\abn\sperren\arbeit\`, `neu.txt"`}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("typeParts = %q", got)
	}
	if got := typeParts("ohne"); len(got) != 1 || got[0] != "ohne" {
		t.Fatalf("typeParts = %q", got)
	}
}

// A chat that still shows another model after the choice: chosen again (mac-test, Beta 306 and 307).
func TestOtherModel(t *testing.T) {
	bar := func(name string) []textBox {
		return []textBox{{Text: "Chat", X: 1300, Y: 1450, Width: 60, Height: 28}, {Text: name, X: 1400, Y: 1450, Width: 100, Height: 28}, {Text: "Denken: Standard", X: 1540, Y: 1450, Width: 200, Height: 28}}
	}
	if !otherModel(bar("Rhapsody"), "Lyric") {
		t.Error("Rhapsody shows, Lyric was wanted")
	}
	if otherModel(bar("Lyric"), "Lyric") || otherModel(bar("Lyrlc"), "Lyric") {
		t.Error("the right or an unreadable name is no other model")
	}
}

// An answer in the chat that says what it may not do is no question of the system (Beta 319).
func TestSystemPromptIsNoSentenceOfTheChat(t *testing.T) {
	lines := func(s ...string) (out []textBox) {
		for _, x := range s {
			out = append(out, textBox{Text: x})
		}
		return
	}
	for _, chat := range [][]string{
		{"Die Adresse ist gesperrt – der Abruf wurde verweigert. Ich", "darf die Seite deshalb nicht öffnen und auch nicht auf anderem Weg darauf zugreifen.", "Wenn du die Seite benötigst, wende dich an die IT."},
		{"verweigert. Ich darf die Seite deshalb nicht öffnen und auch nicht auf anderem", "Weg darauf zugreifen. Kannst du sie mir kopieren?"},
		{"darf die Seite deshalb nicht öffnen und auch nicht auf anderem Weg darauf zugreifen."},
		{"Der Assistent darf auf keine fremden Ordner zugreifen."},
	} {
		if p := systemPrompt(lines(chat...)); p != "" {
			t.Errorf("taken for a question of the system: %q in %q", p, chat)
		}
	}
	chat := "Ich darf die Seite deshalb nicht öffnen und auch nicht auf anderem Weg darauf zugreifen."
	for _, ask := range [][]string{
		{"Darf „Brain Setup“ auf dein Mikrofon zugreifen?"},
		{"Darf „Brain Setup“", "auf dein Mikrofon zugreifen?", "Nicht erlauben", "Erlauben"},
		{"Darf „Brain Setup“ auf dein Mikrofon zugreifen"}, // the question mark not read
		{"Darf Brain-Agent auf Ihr Mikrofon zugreifen?", "Ja", "Nein"},
		{"Darf „Brain Setup“ nicht nur jetzt auf dein Mikrofon zugreifen"},
		{"„Brain Setup“ möchte auf deinen Kalender zugreifen."},
		{"„Brain Setup“ möchte auf Dateien in deinem Ordner „Dokumente“ zugreifen.", "Nicht erlauben", "Erlauben"},
		{"„OSMates Agent“ möchte „System Events“ steuern."},
		{"“Brain Setup” would like to access the microphone."},
		{"“Brain Setup” would like to control this computer."},
		{"Nicht erlauben"}, {"Don’t Allow"}, {"Don't Allow"},
		{"Ein Programm versucht, auf E-Mail-Adressinformationen zuzugreifen, die in Outlook gespeichert sind."},
		{"A program is trying to access e-mail address information stored in Outlook."},
	} {
		if systemPrompt(lines(ask...)) == "" {
			t.Errorf("question of the system missed: %q", ask)
		}
		// the same with that answer in the window beside it, above and below
		if systemPrompt(lines(append([]string{chat}, ask...)...)) == "" {
			t.Errorf("question missed below the answer: %q", ask)
		}
		if systemPrompt(lines(append(append([]string{}, ask...), chat)...)) == "" {
			t.Errorf("question missed above the answer: %q", ask)
		}
	}
	// right behind the answer's words, inside what the pattern takes in
	if systemPrompt(lines("Ich darf die Seite nicht öffnen.", "Darf „Brain Setup“ auf dein Mikrofon zugreifen?")) == "" {
		t.Error("question that begins inside the sentence missed")
	}
}
