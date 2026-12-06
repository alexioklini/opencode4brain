package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func problemKeys(problems []boardProblem) []string {
	keys := make([]string, 0, len(problems))
	for _, p := range problems {
		k := p.Code
		if p.At != "" {
			k += " " + p.At
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Real answers of rhapsody-4.1 and canto-4 from the model test 4.0 (purposes 1–10, invented
// bank data) stay valid.
func TestBoardRealAnswersAreValid(t *testing.T) {
	files, _ := filepath.Glob("../ansichten/test/boards/valid/*.json")
	if len(files) < 20 {
		t.Fatalf("only %d examples", len(files))
	}
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		info, problems := checkBoard(raw)
		if len(problems) > 0 {
			t.Errorf("%s: %v", filepath.Base(f), problemKeys(problems))
		}
		if info.Blocks == 0 {
			t.Errorf("%s: no blocks", filepath.Base(f))
		}
	}
}

// Each mistake is found with its code and place – the list the LLM repairs from.
func TestBoardMistakesAreFound(t *testing.T) {
	var cases []struct {
		Name  string
		Board json.RawMessage
		Want  []string
	}
	raw, _ := os.ReadFile("../ansichten/test/boards/invalid.json")
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		page := []byte(c.Board)
		var s string
		if json.Unmarshal(c.Board, &s) == nil {
			page = []byte(s) // given as text: broken JSON
		}
		_, problems := checkBoard(page)
		got := problemKeys(problems)
		want := append([]string{}, c.Want...)
		sort.Strings(want)
		if len(want) == 0 {
			want = []string{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, want)
		}
	}
}

func TestBoardDataFile(t *testing.T) {
	var spec struct {
		Board json.RawMessage
		Cases []struct {
			Name string
			Data json.RawMessage
			Want []string
		}
	}
	raw, _ := os.ReadFile("../ansichten/test/boards/data.json")
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	info, problems := checkBoard(spec.Board)
	if len(problems) > 0 {
		t.Fatal(problemKeys(problems))
	}
	for _, c := range spec.Cases {
		got := problemKeys(checkBoardData(info, c.Data))
		want := append([]string{}, c.Want...)
		sort.Strings(want)
		if len(want) == 0 {
			want = []string{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, want)
		}
	}
	big := `{"kunden": [` + strings.Repeat(`{"name":"A"},`, boardMaxRows) + `{"name":"B"}]}`
	if got := problemKeys(checkBoardData(info, []byte(big))); len(got) != 1 || !strings.HasPrefix(got[0], "too-many-rows") {
		t.Errorf("rows over the limit: %v", got)
	}
}

// The same cases run in board.js (4.2): one grammar, one result.
func TestBoardExpressions(t *testing.T) {
	var spec struct {
		Rows   map[string][]map[string]any
		Inputs map[string]any
		Cases  []struct {
			Expr string
			Want any
		}
	}
	raw, _ := os.ReadFile("../ansichten/test/boards/expressions.json")
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	// every case also passes the check
	c := &boardChecker{info: boardInfo{Datasets: map[string]map[string]string{}}, ids: map[string]string{}}
	for ds, rows := range spec.Rows {
		c.info.Datasets[ds] = map[string]string{}
		for _, r := range rows {
			for col := range r {
				c.info.Datasets[ds][col] = "text"
			}
		}
	}
	for id := range spec.Inputs {
		c.ids[id] = "test"
	}
	env := &boardEnv{Rows: spec.Rows, Inputs: spec.Inputs}
	for _, tc := range spec.Cases {
		e, err := parseBoardExpr(tc.Expr)
		if err != nil {
			t.Errorf("%s: %v", tc.Expr, err)
			continue
		}
		c.problems = nil
		c.checkExpr(e, "", "x")
		if len(c.problems) > 0 {
			t.Errorf("%s: check %v", tc.Expr, problemKeys(c.problems))
		}
		got := evalBoardExpr(e, env, nil, "")
		if !sameExprValue(got, tc.Want) {
			t.Errorf("%s = %#v, want %#v", tc.Expr, got, tc.Want)
		}
	}
}

func sameExprValue(got, want any) bool {
	g, gok := got.(float64)
	w, wok := want.(float64)
	if gok && wok {
		return math.Abs(g-w) < 1e-9*math.Max(1, math.Abs(w))
	}
	return reflect.DeepEqual(got, want)
}

// The description names every block and its example is valid; board-check answers with the
// list and an exit code, also for a reply that holds the page as a code block.
func TestBoardSchemaAndCheckCommand(t *testing.T) {
	schema := boardSchema()
	for _, b := range boardBlocks {
		if !strings.Contains(schema, "\n- "+b.Name+": ") {
			t.Errorf("schema lacks %s", b.Name)
		}
	}
	if _, problems := checkBoard(extractBoard([]byte(boardExample))); len(problems) > 0 {
		t.Errorf("example: %v", problemKeys(problems))
	}
	d := newDevice(t)
	d.expect(d.run("agents", "local", "board-schema"), exitOK)
	if !strings.Contains(d.out.String(), "## Bausteine") {
		t.Errorf("board-schema: %s", d.out.String())
	}
	d.write("Hier die Übersicht:\n\n"+boardExample+"\n\nSoll ich noch etwas ergänzen?", "tmp", "antwort.md")
	d.expect(d.run("agents", "local", "board-check", d.path("tmp", "antwort.md")), exitOK)
	if !strings.Contains(d.out.String(), `"ok": true`) {
		t.Errorf("board-check: %s", d.out.String())
	}
	d.write(`{"board":1,"title":"T","data":{"a":{"columns":{"x":"number"}}},"layout":[{"type":"kpi","label":"K","value":"sum(a.y)"}]}`, "tmp", "b.json")
	d.write(`{"a":[{"x":"eins"}]}`, "tmp", "d.json")
	d.expect(d.run("agents", "local", "board-check", d.path("tmp", "b.json")), exitProblem)
	if out := d.out.String(); !strings.Contains(out, "unknown-column a.y (layout[0].value)") {
		t.Errorf("board-check problems: %s", out)
	}
	d.write(`{"board":1,"title":"T","data":{"a":{"columns":{"x":"number"}}},"layout":[{"type":"kpi","label":"K","value":"sum(a.x)"}]}`, "tmp", "b.json")
	d.expect(d.run("agents", "local", "board-check", d.path("tmp", "b.json"), "--data", d.path("tmp", "d.json")), exitProblem)
	if out := d.out.String(); !strings.Contains(out, "bad-value a.x=eins") {
		t.Errorf("board-check data: %s", out)
	}
}
