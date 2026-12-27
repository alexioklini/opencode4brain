package main

// The second reading (neulesen.go): a word the recognition missed is found after one notch of the wheel
// and noted; one that is not there stays red, and so does one that only came in with the wheel.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// win-test, Beta 316, tiefe-kompakt: the lines around the heading that was not read
func answer(dy int, extra ...textBox) []textBox {
	return append([]textBox{
		{Text: "Neuer Chat", X: 321, Y: 175, Width: 73, Height: 14}, // the list on the left does not move
		{Text: "Kein Projekt", X: 578, Y: 100, Width: 106, Height: 17},
		{Text: "bericht.docx nennt nur den Sitzungstermin. Offen bleibt, welcher Wert stimmt und", X: 737, Y: 476 + dy, Width: 670, Height: 17},
		{Text: "woraus sich die Summe 1.830 ergibt.", X: 737, Y: 503 + dy, Width: 242, Height: 17},
		{Text: "• quartalsbericht.pdf, S. 1-3 (Abschnitte »1. Ergebnis«, »2. Ausblick«)", X: 742, Y: 574 + dy, Width: 603, Height: 17},
		{Text: "Beliebige Frage stellen ...", X: 737, Y: 749, Width: 170, Height: 17}, // nor does the input
	}, extra...)
}

func heading(text string, y int) textBox {
	return textBox{Text: text, X: 739, Y: y, Width: 55, Height: 14}
}

const clickSources = `[{"klicke": "Quellen", "letztes": true, "wort": true, "oder": ["Auf Wunsch"], "max_s": 0.2}]`

func again(t *testing.T, st fakeState, steps string) (string, int, []string, string) {
	t.Helper()
	dir, state := setup(t, st, oneCase(steps))
	out, code := drive(t, dir, "--vm", "win-test", "--plattform", "windows", "--fall", "uebersetzungen/gui-probe")
	return out, code, calls(t, state), filepath.Join(dir, "aus", "uebersetzungen", "gui-probe")
}

func scrolls(calls []string) (n []string) {
	for _, c := range calls {
		if strings.HasPrefix(c, "scroll ") {
			n = append(n, strings.TrimPrefix(c, "scroll "))
		}
	}
	return n
}

func files(t *testing.T, dir, part string) (n int) {
	t.Helper()
	list, _ := os.ReadDir(dir)
	for _, f := range list {
		if strings.Contains(f.Name(), part) {
			n++
		}
	}
	return n
}

func TestReadAgainFindsTheWordAndSaysSo(t *testing.T) {
	for name, c := range map[string]struct {
		on    map[string]string
		wheel []string
	}{
		"first":                           {map[string]string{"scroll:-1": "read"}, []string{"-1"}},
		"second":                          {map[string]string{"scroll:-1": "missed", "missed>scroll:-1": "read"}, []string{"-1", "-1"}},
		"at the page's top the other way": {map[string]string{"scroll:1": "read"}, []string{"-1", "1"}},
	} {
		st := fakeState{On: c.on, Screens: map[string][]textBox{"start": answer(0), "missed": answer(20), "read": answer(40, heading("Quellen", 580))}}
		out, code, got, dir := again(t, st, clickSources)
		if code != 0 || !strings.Contains(out, "VERMERK: „Quellen“ erst beim neuen Lesen gefunden") {
			t.Errorf("%s: %d\n%s", name, code, out)
		}
		if !slices.Equal(scrolls(got), c.wheel) {
			t.Errorf("%s: wheel %v, want %v", name, scrolls(got), c.wheel)
		}
		if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "click 766 587 ") }) {
			t.Errorf("%s: not clicked where the word now stands: %v", name, got)
		}
		if n := files(t, dir, "neu-lesen-"); n != 2*(len(c.wheel)+1) { // a picture and its text each time
			t.Errorf("%s: %d files of the second reading", name, n)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "ergebnis.json")); !strings.Contains(string(data), "erst beim neuen Lesen gefunden") {
			t.Errorf("%s: no note in ergebnis.json: %s", name, data)
		}
	}
}

func TestReadAgainStaysRed(t *testing.T) {
	for name, moved := range map[string][]textBox{
		"never there":                    answer(40),
		"another word":                   answer(40, heading("Quellenangabe", 580)),
		"read only roughly":              answer(40, heading("Queilen", 580)),
		"another case":                   answer(40, heading("quellen", 580)),
		"came in below the bar":          answer(40, heading("Quellen", 130)),
		"came in just above the input":   answer(-40, heading("Quellen", 720)),
		"on the left, beside the answer": answer(40, textBox{Text: "Quellen", X: 321, Y: 580, Width: 55, Height: 14}),
	} {
		st := fakeState{Screens: map[string][]textBox{"start": answer(0), "moved": moved}, On: map[string]string{"scroll:-1": "moved", "scroll:1": "moved"}}
		out, code, got, dir := again(t, st, clickSources)
		if code != 1 || !strings.Contains(out, "„Auf Wunsch“ nicht gefunden") || strings.Contains(out, "VERMERK") {
			t.Errorf("%s: %d\n%s", name, code, out)
		}
		if len(scrolls(got)) != 2 {
			t.Errorf("%s: read again %d times, want 2", name, len(scrolls(got)))
		}
		if strings.Contains(strings.Join(got, "\n"), "click ") {
			t.Errorf("%s: something was clicked: %v", name, got)
		}
		if n := files(t, dir, "neu-lesen-"); n != 6 {
			t.Errorf("%s: %d files of the second reading, want 3 pictures with their text", name, n)
		}
	}
}

func TestReadAgainForACheckPutsThePageBack(t *testing.T) {
	st := fakeState{Screens: map[string][]textBox{"start": answer(0), "read": answer(40, heading("Quellen", 580))}, On: map[string]string{"scroll:-1": "read", "scroll:1": "start"}}
	for _, step := range []string{`[{"pruefe_text": "Quellen", "max_s": 0.2}]`, `[{"warte_auf_text": "Quellen", "max_s": 0.2}]`} {
		out, code, got, _ := again(t, st, step)
		if code != 0 || !strings.Contains(out, "VERMERK: „Quellen“") || !slices.Equal(scrolls(got), []string{"-1", "1"}) {
			t.Errorf("%s: %d, wheel %v\n%s", step, code, scrolls(got), out)
		}
	}
}

// What must not be there is looked at once, as before; nor is anything moved in a menu, for a step that
// may fail, or when the word was read at once.
func TestReadAgainOnlyForAnExpectedWord(t *testing.T) {
	hidden := fakeState{Screens: map[string][]textBox{"start": answer(0), "read": answer(40, heading("Quellen", 580))}, On: map[string]string{"scroll:-1": "read"}}
	shown := fakeState{Screens: map[string][]textBox{"start": answer(0, heading("Quellen", 540))}}
	for _, c := range []struct {
		st    fakeState
		steps string
		code  int
	}{
		{hidden, `[{"pruefe_nicht": "Quellen"}]`, 0},
		{shown, `[{"pruefe_nicht": "Quellen"}]`, 1},
		{hidden, `[{"warte_bis_weg": "Quellen", "max_s": 0.2}]`, 0},
		{shown, `[{"warte_bis_weg": "Quellen", "max_s": 0.2}]`, 1},
		{shown, clickSources, 0},
		{shown, `[{"pruefe_text": "Quellen", "max_s": 0.2}]`, 0},
		{hidden, `[{"klicke": "Quellen", "optional": true, "max_s": 0.2}]`, 0},
		{hidden, `[{"klicke": "Quellen", "linkes": true, "max_s": 0.2}]`, 1},
		{hidden, `[{"klicke": "Quellen", "rolle": "Auswahl", "max_s": 0.2}]`, 1},
	} {
		out, code, got, _ := again(t, c.st, c.steps)
		if code != c.code || len(scrolls(got)) != 0 || strings.Contains(out, "VERMERK") {
			t.Errorf("%s: %d, want %d, wheel %v\n%s", c.steps, code, c.code, scrolls(got), out)
		}
	}
}
