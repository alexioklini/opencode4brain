package main

// board.go: views (Ansichten, docs/plan-ansichten.md, step 4.1) – a page of fixed building blocks
// that the app draws from JSON the LLM writes. Here: the list of blocks, the check of a page
// (checkBoard) and of a data file (checkBoardData), and the small expression language, checked
// and evaluated. board.js (4.2) evaluates the same grammar; the cases in testdata/boards hold
// for both. No code and no HTML from the LLM: only these blocks, text stays text.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	boardMaxPage      = 64 << 10  // the page without inline rows
	boardMaxInline    = 200 << 10 // the page with inline rows (views in the chat)
	boardMaxBlocks    = 40
	boardMaxDataBytes = 5 << 20
	boardMaxRows      = 50000
)

// boardField kinds: str, expr, num, int, bool, enum:a|b, dataset, colref (dataset.column, or a
// column only one dataset has), column, sortcol, columns, children, children:<block>, strlist,
// newid, objlist:k1|k2, any, template ({{id}}), ask ({column}).
type boardField struct {
	Name     string
	Kind     string
	Required bool
}

type boardBlock struct {
	Name   string
	Fields []boardField
	Doc    string
	Only   string // the block that holds it (tab in tabs …)
}

func bf(name, kind string) boardField  { return boardField{name, kind, false} }
func bfr(name, kind string) boardField { return boardField{name, kind, true} }

var boardBlocks = []boardBlock{
	{Name: "row", Fields: []boardField{bfr("children", "children")}, Doc: "Bausteine nebeneinander"},
	{Name: "grid", Fields: []boardField{bfr("children", "children"), bf("cols", "int")}, Doc: "Raster mit cols Spalten"},
	{Name: "section", Fields: []boardField{bfr("title", "str"), bfr("children", "children")}, Doc: "Abschnitt mit Titel"},
	{Name: "tabs", Fields: []boardField{bfr("tabs", "children:tab")}, Doc: "Reiter"},
	{Name: "tab", Only: "tabs", Fields: []boardField{bfr("label", "str"), bfr("children", "children")}, Doc: "ein Reiter"},
	{Name: "kpi", Fields: []boardField{bfr("label", "str"), bfr("value", "expr"), bf("format", "enum:number|money|percent"),
		bf("tone", "enum:ok|warn|bad|neutral"), bf("compare", "bool")},
		Doc: "Kennzahl; compare=true zeigt die Änderung zum vorigen Lauf"},
	{Name: "light", Fields: []boardField{bfr("label", "str"), bfr("value", "expr"), bfr("tone", "enum:ok|warn|bad")}, Doc: "Ampel"},
	{Name: "table", Fields: []boardField{bfr("data", "dataset"), bf("columns", "columns"), bf("sort", "sortcol"),
		bf("total", "columns"), bf("ask", "ask")},
		Doc: "Tabelle; sort = Spalte, mit - davor absteigend; total = Spalten mit Summenzeile; " +
			"ask = Frage an dich beim Klick auf eine Zeile, {spalte} wird ersetzt; Spalten vom Typ tone erscheinen als Ampel"},
	{Name: "list", Fields: []boardField{bfr("data", "dataset"), bfr("text", "column"), bf("detail", "column")}, Doc: "Liste"},
	{Name: "chart", Fields: []boardField{bfr("kind", "enum:bar|stacked|line|area|donut"), bfr("title", "str"), bfr("x", "colref"),
		bf("agg", "enum:sum|count|avg|min|max"), bf("y", "column"), bf("series", "column")},
		Doc: "Diagramm; gruppiert nach x, rechnet agg über Spalte y (ohne agg: sum mit y, sonst count), series teilt in Reihen"},
	{Name: "text", Fields: []boardField{bfr("text", "str")}, Doc: "Text mit einfachem Markdown"},
	{Name: "filter", Fields: []boardField{bfr("id", "newid"), bfr("label", "str"),
		bfr("kind", "enum:choice|daterange|search"), bfr("on", "colref")},
		Doc: "Filter (in filters darf type fehlen); wirkt auf alle Bausteine mit diesem Datensatz"},
	{Name: "input", Fields: []boardField{bfr("id", "newid"), bfr("label", "str"),
		bfr("kind", "enum:text|number|money|percent|date|choice|check|slider"), bf("value", "any"),
		bf("options", "strlist"), bf("min", "num"), bf("max", "num"), bf("step", "num"), bf("hint", "str")},
		Doc: "Eingabefeld; value = Vorbelegung, options bei choice, min und max bei slider"},
	{Name: "edittable", Fields: []boardField{bfr("id", "newid"), bfr("data", "dataset"), bfr("edit", "columns"),
		bf("flag", "column"), bf("note", "column")},
		Doc: "bearbeitbare Tabelle; edit = änderbare Spalten, flag = bool-Spalte für unsichere Zeilen, note = Hinweisspalte"},
	{Name: "steps", Fields: []boardField{bfr("steps", "children:step")}, Doc: "Schrittfolge (einer nach dem anderen)"},
	{Name: "step", Only: "steps", Fields: []boardField{bfr("title", "str"), bfr("children", "children")}, Doc: "ein Schritt"},
	{Name: "checklist", Fields: []boardField{bfr("id", "newid"), bfr("items", "strlist")},
		Doc: "Schrittliste zum Abwählen, alle zunächst angehakt"},
	{Name: "buttons", Fields: []boardField{bfr("buttons", "children:button")}, Doc: "Abschlussknöpfe"},
	{Name: "button", Only: "buttons", Fields: []boardField{bfr("label", "str"), bfr("action", "enum:send|cancel")},
		Doc: "Knopf; send schickt alle Eingaben als Nachricht an dich"},
	{Name: "source", Fields: []boardField{bfr("doc", "str"), bfr("page", "int"), bf("quote", "str")},
		Doc: "Fundstelle, öffnet das Dokument auf der Seite"},
	{Name: "diff", Fields: []boardField{bfr("left", "str"), bfr("right", "str"), bfr("items", "objlist:topic|left|right|changed|page")},
		Doc: "Gegenüberstellung; items: {topic, left, right, changed (bool), page}"},
	{Name: "quiz", Fields: []boardField{bfr("question", "str"), bfr("options", "strlist"), bfr("answer", "int"), bf("explain", "str")},
		Doc: "Frage mit Antworten; answer = Nummer der richtigen Antwort ab 0"},
	{Name: "letter", Fields: []boardField{bfr("title", "str"), bfr("body", "template")}, Doc: "Briefvorschau; {{id}} setzt eine Eingabe ein"},
}

var boardBlockByName = func() map[string]*boardBlock {
	m := map[string]*boardBlock{}
	for i := range boardBlocks {
		m[boardBlocks[i].Name] = &boardBlocks[i]
	}
	return m
}()

// boardTypes: the data types of columns. Numbers in money and percent are plain numbers
// (12.5 is 12,5 %); date is JJJJ-MM-TT, month JJJJ-MM, tone ok|warn|bad.
var boardTypes = []string{"text", "number", "money", "percent", "date", "month", "datetime", "bool", "tone"}

// boardProblem: one finding, e.g. unknown-column antraege.betrg (layout[1].y).
type boardProblem struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	At     string `json:"at,omitempty"`
}

func (p boardProblem) String() string {
	s := p.Code
	if p.Detail != "" {
		s += " " + p.Detail
	}
	if p.At != "" {
		s += " (" + p.At + ")"
	}
	return s
}

// boardInfo: what a valid page declares – the datasets with their columns, which of them
// bring their rows inline, and the number of blocks.
type boardInfo struct {
	Datasets map[string]map[string]string
	Inline   map[string]bool
	Blocks   int
	Types    []string
}

type boardChecker struct {
	info     boardInfo
	ids      map[string]string
	filterOn map[string]string // filter id -> its column: the same filter may stand twice
	problems []boardProblem
}

func (c *boardChecker) add(code, at, detail string, a ...any) {
	if len(a) > 0 {
		detail = fmt.Sprintf(detail, a...)
	}
	c.problems = append(c.problems, boardProblem{Code: code, Detail: detail, At: at})
}

var (
	boardNameRe   = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)
	boardColumnRe = regexp.MustCompile(`^[\p{L}\p{N}_]+$`)
)

func decodeBoardJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if rest := bytes.TrimSpace(raw[dec.InputOffset():]); len(rest) > 0 {
		return nil, fmt.Errorf("nach dem Ende des JSON kommt noch %q", shorten(string(rest), 20))
	}
	return v, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// checkBoard checks a page. No problems: the page can be drawn (with valid data).
func checkBoard(raw []byte) (boardInfo, []boardProblem) {
	c := &boardChecker{info: boardInfo{Datasets: map[string]map[string]string{}, Inline: map[string]bool{}}, ids: map[string]string{}, filterOn: map[string]string{}}
	if len(raw) > boardMaxInline {
		c.add("too-large", "", "Seite hat %d KB, erlaubt sind %d KB", len(raw)>>10, boardMaxInline>>10)
		return c.info, c.problems
	}
	v, err := decodeBoardJSON(raw)
	if err != nil {
		c.add("json-syntax", "", "%s", jsonErrorText(raw, err))
		return c.info, c.problems
	}
	doc, ok := v.(map[string]any)
	if !ok {
		c.add("type-mismatch", "", "oberste Ebene muss ein Objekt sein")
		return c.info, c.problems
	}
	for _, k := range sortedKeys(doc) {
		if !oneOf(k, "board", "title", "data", "filters", "layout") {
			c.add("unknown-field", "", "%s auf oberster Ebene", k)
		}
	}
	if n, ok := doc["board"].(json.Number); !ok || n.String() != "1" {
		c.add("bad-version", "board", "board muss 1 sein")
	}
	if s, ok := doc["title"].(string); !ok || strings.TrimSpace(s) == "" {
		c.add("missing-required", "title", "title")
	}
	c.checkData(doc["data"])
	if pageSize(doc) > boardMaxPage {
		c.add("too-large", "", "Seite ohne Datenzeilen über %d KB", boardMaxPage>>10)
	}
	c.collectIDs(doc["filters"], "filters", "filter")
	c.collectIDs(doc["layout"], "layout", "")
	switch fs := doc["filters"].(type) {
	case nil:
	case []any:
		for i, f := range fs {
			c.block(f, fmt.Sprintf("filters[%d]", i), "filters", "filter")
		}
	default:
		c.add("type-mismatch", "filters", "Liste erwartet")
	}
	switch l := doc["layout"].(type) {
	case []any:
		if len(l) == 0 {
			c.add("missing-required", "layout", "layout ist leer")
		}
		for i, b := range l {
			c.block(b, fmt.Sprintf("layout[%d]", i), "", "")
		}
	case nil:
		c.add("missing-required", "layout", "layout")
	default:
		c.add("type-mismatch", "layout", "Liste erwartet")
	}
	if c.info.Blocks > boardMaxBlocks {
		c.add("too-many-blocks", "", "%d Bausteine, erlaubt sind %d", c.info.Blocks, boardMaxBlocks)
	}
	return c.info, c.problems
}

func oneOf(s string, list ...string) bool {
	for _, x := range list {
		if s == x {
			return true
		}
	}
	return false
}

func jsonErrorText(raw []byte, err error) string {
	if se, ok := err.(*json.SyntaxError); ok {
		line, col := 1, 1
		for _, b := range raw[:min(int(se.Offset), len(raw))] {
			if b == '\n' {
				line, col = line+1, 1
			} else {
				col++
			}
		}
		return fmt.Sprintf("%s (Zeile %d, Spalte %d)", se.Error(), line, col)
	}
	return err.Error()
}

// pageSize: the page without its inline rows.
func pageSize(doc map[string]any) int {
	cp := map[string]any{}
	for k, v := range doc {
		cp[k] = v
	}
	if data, ok := doc["data"].(map[string]any); ok {
		d := map[string]any{}
		for name, ds := range data {
			if m, ok := ds.(map[string]any); ok {
				d[name] = map[string]any{"columns": m["columns"]}
			}
		}
		cp["data"] = d
	}
	b, _ := json.Marshal(cp)
	return len(b)
}

func (c *boardChecker) checkData(v any) {
	switch data := v.(type) {
	case nil:
		return
	case map[string]any:
		for _, name := range sortedKeys(data) {
			at := "data." + name
			if !boardNameRe.MatchString(name) {
				c.add("bad-name", at, "Datensatz %q: nur Buchstaben, Ziffern und _", name)
			}
			ds, ok := data[name].(map[string]any)
			if !ok {
				c.add("type-mismatch", at, "Objekt mit columns erwartet")
				continue
			}
			for _, k := range sortedKeys(ds) {
				if !oneOf(k, "columns", "rows") {
					c.add("unknown-field", at, "%s", k)
				}
			}
			cols, ok := ds["columns"].(map[string]any)
			if !ok || len(cols) == 0 {
				c.add("missing-required", at, "columns")
				continue
			}
			types := map[string]string{}
			for _, col := range sortedKeys(cols) {
				t, _ := cols[col].(string)
				if !oneOf(t, boardTypes...) {
					c.add("unknown-type", at+".columns."+col, "%v; erlaubt: %s", cols[col], strings.Join(boardTypes, ", "))
				}
				if !boardColumnRe.MatchString(col) {
					c.add("bad-name", at+".columns."+col, "Spalte %q: nur Buchstaben, Ziffern und _", col)
				}
				types[col] = t
			}
			c.info.Datasets[name] = types
			if rows, ok := ds["rows"]; ok {
				c.info.Inline[name] = true
				c.problems = append(c.problems, checkBoardRows(name, types, rows, at+".rows")...)
			}
		}
	default:
		c.add("type-mismatch", "data", "Objekt erwartet")
	}
}

// collectIDs: ids of inputs, filters, checklists and edit tables, before the blocks are
// checked – an expression may name one that comes later.
func (c *boardChecker) collectIDs(v any, at, implied string) {
	switch n := v.(type) {
	case []any:
		for i, x := range n {
			c.collectIDs(x, fmt.Sprintf("%s[%d]", at, i), implied)
		}
	case map[string]any:
		name, _ := n["type"].(string)
		if name == "" {
			name = implied
		}
		if b := boardBlockByName[name]; b != nil {
			for _, f := range b.Fields {
				if f.Kind == "newid" {
					if id, ok := n[f.Name].(string); ok && id != "" {
						if prev, dup := c.ids[id]; dup && !(name == "filter" && c.filterOn[id] == fmt.Sprint(n["on"])) {
							c.add("duplicate-id", at+".id", "%s gibt es schon (%s)", id, prev)
						} else if !dup {
							c.ids[id] = at
							if name == "filter" {
								c.filterOn[id] = fmt.Sprint(n["on"])
							}
						}
					}
				}
			}
			for _, f := range b.Fields {
				if strings.HasPrefix(f.Kind, "children") {
					want := ""
					if i := strings.IndexByte(f.Kind, ':'); i > 0 {
						want = f.Kind[i+1:]
					}
					c.collectIDs(n[f.Name], at+"."+f.Name, want)
				}
			}
		}
	}
}

func (c *boardChecker) block(v any, at, parent, implied string) {
	b, ok := v.(map[string]any)
	if !ok {
		c.add("type-mismatch", at, "Baustein muss ein Objekt sein")
		return
	}
	name := implied
	if t, has := b["type"]; has {
		s, ok := t.(string)
		if !ok {
			c.add("type-mismatch", at+".type", "Text erwartet")
			return
		}
		name = s
	}
	if name == "" {
		c.add("missing-type", at, "Baustein ohne type")
		return
	}
	spec := boardBlockByName[name]
	if spec == nil {
		c.add("unknown-block", at, "%s", name)
		return
	}
	if implied != "" && name != implied {
		c.add("misplaced", at, "hier ist nur %s erlaubt, nicht %s", implied, name)
		return
	}
	if spec.Only != "" && parent != spec.Only {
		c.add("misplaced", at, "%s steht nur in %s", name, spec.Only)
	}
	c.info.Blocks++
	c.info.Types = append(c.info.Types, name)
	known := map[string]bool{"type": true}
	for _, f := range spec.Fields {
		known[f.Name] = true
	}
	for _, k := range sortedKeys(b) {
		if !known[k] {
			c.add("unknown-field", at, "%s.%s", name, k)
		}
	}
	ds := ""
	for _, f := range spec.Fields {
		val, has := b[f.Name]
		if !has || val == nil {
			if f.Required {
				c.add("missing-required", at, "%s.%s", name, f.Name)
			}
			continue
		}
		c.value(name, f, val, at+"."+f.Name, &ds)
	}
	c.blockRules(name, b, at)
}

// blockRules: what single fields cannot say.
func (c *boardChecker) blockRules(name string, b map[string]any, at string) {
	switch name {
	case "input":
		kind, _ := b["kind"].(string)
		if opts, _ := b["options"].([]any); kind == "choice" && len(opts) == 0 {
			c.add("missing-required", at, "input.options bei kind choice")
		}
		if kind == "slider" && (b["min"] == nil || b["max"] == nil) {
			c.add("missing-required", at, "input.min und input.max bei kind slider")
		}
	case "quiz":
		opts, _ := b["options"].([]any)
		if n, ok := b["answer"].(json.Number); ok && len(opts) > 0 {
			if i, err := n.Int64(); err == nil && (i < 0 || int(i) >= len(opts)) {
				c.add("bad-value", at+".answer", "answer %d, es gibt %d Antworten (ab 0 gezählt)", i, len(opts))
			}
		}
	case "chart":
		agg, _ := b["agg"].(string)
		if b["y"] == nil && agg != "" && agg != "count" {
			c.add("missing-required", at, "chart.y bei agg %s", agg)
		}
	}
}

func isBoardInt(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	_, err := n.Int64()
	return err == nil
}

func (c *boardChecker) value(block string, f boardField, v any, at string, ds *string) {
	field := block + "." + f.Name
	kind := f.Kind
	switch {
	case kind == "str":
		if _, ok := v.(string); !ok {
			c.add("type-mismatch", at, "%s: Text erwartet", field)
		}
	case kind == "expr":
		c.checkExprValue(v, at)
	case kind == "num":
		if _, ok := v.(json.Number); !ok {
			c.add("type-mismatch", at, "%s: Zahl erwartet", field)
		}
	case kind == "int":
		if !isBoardInt(v) {
			c.add("type-mismatch", at, "%s: ganze Zahl erwartet", field)
		}
	case kind == "bool":
		if _, ok := v.(bool); !ok {
			c.add("type-mismatch", at, "%s: true oder false erwartet", field)
		}
	case kind == "any":
		if _, ok := v.([]any); ok {
			c.add("type-mismatch", at, "%s: einzelner Wert erwartet", field)
		} else if _, ok := v.(map[string]any); ok {
			c.add("type-mismatch", at, "%s: einzelner Wert erwartet", field)
		}
	case strings.HasPrefix(kind, "enum:"):
		s, _ := v.(string)
		if !oneOf(s, strings.Split(kind[5:], "|")...) {
			c.add("bad-enum", at, "%s=%v; erlaubt: %s", field, v, strings.ReplaceAll(kind[5:], "|", ", "))
		}
	case kind == "dataset":
		s, ok := v.(string)
		if !ok {
			c.add("type-mismatch", at, "%s: Name eines Datensatzes erwartet", field)
		} else if _, ok := c.info.Datasets[s]; !ok {
			c.add("unknown-dataset", at, "%s", s)
		} else {
			*ds = s
		}
	case kind == "colref":
		s, ok := v.(string)
		if !ok {
			c.add("type-mismatch", at, "%s: datensatz.spalte erwartet", field)
			return
		}
		if d, _, ok := c.column(s, "", at); ok {
			*ds = d
		}
	case kind == "column" || kind == "sortcol":
		s, ok := v.(string)
		if !ok {
			c.add("type-mismatch", at, "%s: Spalte erwartet", field)
			return
		}
		if kind == "sortcol" {
			s = strings.TrimPrefix(s, "-")
		}
		c.column(s, *ds, at)
	case kind == "columns":
		list, ok := v.([]any)
		if !ok {
			c.add("type-mismatch", at, "%s: Liste von Spalten erwartet", field)
			return
		}
		for i, x := range list {
			s, ok := x.(string)
			if !ok {
				c.add("type-mismatch", fmt.Sprintf("%s[%d]", at, i), "%s: Spalte erwartet", field)
				continue
			}
			c.column(s, *ds, fmt.Sprintf("%s[%d]", at, i))
		}
	case strings.HasPrefix(kind, "children"):
		list, ok := v.([]any)
		if !ok {
			c.add("type-mismatch", at, "%s: Liste von Bausteinen erwartet", field)
			return
		}
		want := ""
		if i := strings.IndexByte(kind, ':'); i > 0 {
			want = kind[i+1:]
		}
		for i, x := range list {
			c.block(x, fmt.Sprintf("%s[%d]", at, i), block, want)
		}
	case kind == "strlist":
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			c.add("type-mismatch", at, "%s: Liste von Texten erwartet", field)
			return
		}
		for _, x := range list {
			switch x.(type) {
			case string, json.Number:
			default:
				c.add("type-mismatch", at, "%s: Liste von Texten erwartet", field)
				return
			}
		}
	case kind == "newid":
		if s, ok := v.(string); !ok || !boardNameRe.MatchString(s) {
			c.add("bad-id", at, "%v: nur Buchstaben, Ziffern und _", v)
		}
	case strings.HasPrefix(kind, "objlist:"):
		keys := strings.Split(kind[8:], "|")
		list, ok := v.([]any)
		if !ok {
			c.add("type-mismatch", at, "%s: Liste von Objekten erwartet", field)
			return
		}
		for i, x := range list {
			o, ok := x.(map[string]any)
			if !ok {
				c.add("type-mismatch", fmt.Sprintf("%s[%d]", at, i), "Objekt erwartet")
				continue
			}
			for _, k := range sortedKeys(o) {
				if !oneOf(k, keys...) {
					c.add("unknown-field", fmt.Sprintf("%s[%d]", at, i), "%s; erlaubt: %s", k, strings.Join(keys, ", "))
				}
			}
		}
	case kind == "template":
		s, ok := v.(string)
		if !ok {
			c.add("type-mismatch", at, "%s: Text erwartet", field)
			return
		}
		for _, m := range templateRe.FindAllStringSubmatch(s, -1) {
			id := strings.TrimPrefix(strings.TrimSpace(m[1]), "$")
			if _, ok := c.ids[id]; !ok {
				c.add("unknown-input", at, "{{%s}}", m[1])
			}
		}
	case kind == "ask":
		s, ok := v.(string)
		if !ok {
			c.add("type-mismatch", at, "%s: Text erwartet", field)
			return
		}
		for _, m := range askRe.FindAllStringSubmatch(templateRe.ReplaceAllString(s, ""), -1) {
			c.column(strings.TrimSpace(m[1]), *ds, at)
		}
	}
}

var (
	templateRe = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)
	askRe      = regexp.MustCompile(`\{([^{}]+)\}`)
)

// column resolves a column: dataset.column, or a column of the block's dataset, or a column
// only one dataset has. ok: the column exists.
func (c *boardChecker) column(s, ds, at string) (string, string, bool) {
	if d, col, dotted := strings.Cut(s, "."); dotted {
		cols, ok := c.info.Datasets[d]
		switch {
		case !ok:
			c.add("unknown-dataset", at, "%s", d)
		case ds != "" && d != ds:
			c.add("unknown-column", at, "%s; der Baustein zeigt %s", s, ds)
		case cols[col] == "":
			c.add("unknown-column", at, "%s", s)
		default:
			return d, col, true
		}
		return "", "", false
	}
	if ds != "" {
		if c.info.Datasets[ds][s] == "" {
			c.add("unknown-column", at, "%s.%s", ds, s)
			return "", "", false
		}
		return ds, s, true
	}
	var found []string
	for d, cols := range c.info.Datasets {
		if cols[s] != "" {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 1:
		return found[0], s, true
	case 0:
		c.add("unknown-column", at, "%s", s)
	default:
		sort.Strings(found)
		c.add("ambiguous-column", at, "%s gibt es in %s; bitte datensatz.spalte", s, strings.Join(found, " und "))
	}
	return "", "", false
}

func (c *boardChecker) checkExprValue(v any, at string) {
	switch s := v.(type) {
	case json.Number:
		return
	case string:
		e, err := parseBoardExpr(s)
		if err != nil {
			c.add("bad-expression", at, "%s: %v", shorten(s, 60), err)
			return
		}
		c.checkExpr(e, "", at)
	default:
		c.add("type-mismatch", at, "Ausdruck erwartet")
	}
}

func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---------------------------------------------------------------- rows

var (
	dateRe     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	monthRe    = regexp.MustCompile(`^\d{4}-\d{2}$`)
	datetimeRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[T ]\d{2}:\d{2}`)
)

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// boardValueFits: does a cell fit the column type? Empty cells (null) always fit.
func boardValueFits(t string, v any) bool {
	if v == nil {
		return true
	}
	s, isStr := v.(string)
	switch t {
	case "number", "money", "percent":
		_, ok := v.(json.Number)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "date":
		return isStr && dateRe.MatchString(s) && validDate(s)
	case "month":
		return isStr && monthRe.MatchString(s) && validDate(s+"-01")
	case "datetime":
		m := datetimeRe.FindStringSubmatch(s)
		return isStr && m != nil && validDate(m[1])
	case "tone":
		return isStr && oneOf(s, "ok", "warn", "bad")
	case "text":
		_, num := v.(json.Number)
		return isStr || num
	}
	return true
}

var boardTypeHint = map[string]string{
	"number": "Zahl", "money": "Zahl", "percent": "Zahl (12.5 für 12,5 %)", "bool": "true oder false",
	"date": "JJJJ-MM-TT", "month": "JJJJ-MM", "datetime": "JJJJ-MM-TTThh:mm", "tone": "ok, warn oder bad", "text": "Text",
}

// checkBoardRows: the rows of one dataset; reports the first wrong cell only.
func checkBoardRows(name string, types map[string]string, v any, at string) []boardProblem {
	rows, ok := v.([]any)
	if !ok {
		return []boardProblem{{Code: "type-mismatch", Detail: "Liste von Zeilen erwartet", At: at}}
	}
	if len(rows) > boardMaxRows {
		return []boardProblem{{Code: "too-many-rows", Detail: fmt.Sprintf("%s hat %d Zeilen, erlaubt sind %d", name, len(rows), boardMaxRows), At: at}}
	}
	for i, r := range rows {
		row, ok := r.(map[string]any)
		if !ok {
			return []boardProblem{{Code: "type-mismatch", Detail: "Zeile muss ein Objekt sein", At: fmt.Sprintf("%s[%d]", at, i)}}
		}
		for _, k := range sortedKeys(row) {
			t, known := types[k]
			if !known {
				return []boardProblem{{Code: "unknown-column", Detail: name + "." + k, At: fmt.Sprintf("%s[%d]", at, i)}}
			}
			if !boardValueFits(t, row[k]) {
				return []boardProblem{{Code: "bad-value", Detail: fmt.Sprintf("%s.%s=%v; erwartet %s", name, k, row[k], boardTypeHint[t]),
					At: fmt.Sprintf("%s[%d]", at, i)}}
			}
		}
	}
	return nil
}

// checkBoardData checks the data file of a run against its page: an object with the rows of
// each dataset ({"antraege": [...]} or {"antraege": {"rows": [...]}}). Every dataset of the
// page without inline rows must be there.
func checkBoardData(info boardInfo, raw []byte) []boardProblem {
	if len(raw) > boardMaxDataBytes {
		return []boardProblem{{Code: "too-large", Detail: fmt.Sprintf("Datendatei hat %d MB, erlaubt sind %d MB", len(raw)>>20, boardMaxDataBytes>>20)}}
	}
	v, err := decodeBoardJSON(raw)
	if err != nil {
		return []boardProblem{{Code: "json-syntax", Detail: jsonErrorText(raw, err)}}
	}
	data, ok := v.(map[string]any)
	if !ok {
		return []boardProblem{{Code: "type-mismatch", Detail: "Datendatei muss ein Objekt sein"}}
	}
	var problems []boardProblem
	for _, name := range sortedKeys(data) {
		types, ok := info.Datasets[name]
		if !ok {
			problems = append(problems, boardProblem{Code: "unknown-dataset", Detail: name, At: name})
			continue
		}
		rows := data[name]
		if m, ok := rows.(map[string]any); ok {
			rows = m["rows"]
		}
		problems = append(problems, checkBoardRows(name, types, rows, name)...)
	}
	names := make([]string, 0, len(info.Datasets))
	for name := range info.Datasets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := data[name]; !ok && !info.Inline[name] {
			problems = append(problems, boardProblem{Code: "missing-dataset", Detail: name})
		}
	}
	return problems
}

// extractBoard: the page from a reply – the first ```brain-ansicht block, or the whole text
// when it is JSON.
func extractBoard(text []byte) []byte {
	s := string(text)
	if i := strings.Index(s, "```brain-ansicht"); i >= 0 {
		rest := s[i+len("```brain-ansicht"):]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "\n```"); end >= 0 {
			rest = rest[:end]
		}
		return []byte(rest)
	}
	return text
}

// ---------------------------------------------------------------- expressions
//
// count(ds[, bedingung]), sum|avg|min|max(ds.spalte[, bedingung]), share(ds, bedingung),
// round(x[, stellen]), rate(zins_prozent_jahr, monate, betrag), pow(a, b), if(bedingung, a, b);
// numbers, 'text', $id, true/false, + - * /, = == != < > <= >=, and, or, brackets. In a
// condition, columns of the dataset stand without it. Nothing else.

var boardFuncs = map[string][2]int{
	"count": {1, 2}, "sum": {1, 2}, "avg": {1, 2}, "min": {1, 2}, "max": {1, 2}, "share": {2, 2},
	"round": {1, 2}, "rate": {3, 3}, "pow": {2, 2}, "if": {3, 3},
}

var boardAggs = map[string]bool{"count": true, "sum": true, "avg": true, "min": true, "max": true, "share": true}

type exprNode struct {
	Op   string // num, str, var, name, call, neg, + - * /, cmp ops, and, or
	Num  float64
	Text string // str value, var id, name, function
	Args []*exprNode
}

type exprToken struct {
	kind string // num str var name op end
	text string
	num  float64
}

func lexBoardExpr(s string) ([]exprToken, error) {
	var toks []exprToken
	r := []rune(s)
	for i := 0; i < len(r); {
		ch := r[i]
		switch {
		case unicode.IsSpace(ch):
			i++
		case ch >= '0' && ch <= '9':
			j := i
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			if j+1 < len(r) && r[j] == '.' && r[j+1] >= '0' && r[j+1] <= '9' {
				j++
				for j < len(r) && r[j] >= '0' && r[j] <= '9' {
					j++
				}
			}
			n, _ := strconv.ParseFloat(string(r[i:j]), 64)
			toks = append(toks, exprToken{kind: "num", text: string(r[i:j]), num: n})
			i = j
		case ch == '\'':
			var b strings.Builder
			j := i + 1
			for ; j < len(r) && r[j] != '\''; j++ {
				if r[j] == '\\' && j+1 < len(r) {
					j++
				}
				b.WriteRune(r[j])
			}
			if j >= len(r) {
				return nil, fmt.Errorf("Text ohne schließendes '")
			}
			toks = append(toks, exprToken{kind: "str", text: b.String()})
			i = j + 1
		case ch == '$' || isNameStart(ch):
			j := i
			if ch == '$' {
				j++
			}
			start := j
			word := func() {
				for j < len(r) && (isNameStart(r[j]) || unicode.IsDigit(r[j])) {
					j++
				}
			}
			word()
			if j == start {
				return nil, fmt.Errorf("Name nach $ fehlt")
			}
			if ch != '$' && j+1 < len(r) && r[j] == '.' && (isNameStart(r[j+1]) || unicode.IsDigit(r[j+1])) {
				j++
				word()
			}
			kind := "name"
			if ch == '$' {
				kind = "var"
			}
			toks = append(toks, exprToken{kind: kind, text: string(r[start:j])})
			i = j
		default:
			two := ""
			if i+1 < len(r) {
				two = string(r[i : i+2])
			}
			if oneOf(two, "<=", ">=", "!=", "==") {
				toks = append(toks, exprToken{kind: "op", text: two})
				i += 2
			} else if strings.ContainsRune("+-*/(),=<>", ch) {
				toks = append(toks, exprToken{kind: "op", text: string(ch)})
				i++
			} else {
				return nil, fmt.Errorf("Zeichen %q ist nicht erlaubt", string(ch))
			}
		}
	}
	return append(toks, exprToken{kind: "end"}), nil
}

func isNameStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }

type exprParser struct {
	toks []exprToken
	i    int
}

func (p *exprParser) peek() exprToken { return p.toks[p.i] }
func (p *exprParser) isOp(s string) bool {
	t := p.peek()
	return t.kind == "op" && t.text == s
}
func (p *exprParser) isWord(s string) bool {
	t := p.peek()
	return t.kind == "name" && t.text == s
}

func (p *exprParser) expect(s string) error {
	if !p.isOp(s) {
		return fmt.Errorf("%s erwartet, gefunden %s", s, p.describe())
	}
	p.i++
	return nil
}

func (p *exprParser) describe() string {
	t := p.peek()
	if t.kind == "end" {
		return "Ende"
	}
	return "»" + t.text + "«"
}

// parseBoardExpr parses an expression; the check of names comes after (checkExpr).
func parseBoardExpr(s string) (*exprNode, error) {
	if strings.TrimSpace(s) == "" {
		return nil, fmt.Errorf("leer")
	}
	toks, err := lexBoardExpr(s)
	if err != nil {
		return nil, err
	}
	p := &exprParser{toks: toks}
	e, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != "end" {
		return nil, fmt.Errorf("unerwartet %s", p.describe())
	}
	return e, nil
}

func (p *exprParser) or() (*exprNode, error) {
	l, err := p.and()
	for err == nil && p.isWord("or") {
		p.i++
		var r *exprNode
		if r, err = p.and(); err == nil {
			l = &exprNode{Op: "or", Args: []*exprNode{l, r}}
		}
	}
	return l, err
}

func (p *exprParser) and() (*exprNode, error) {
	l, err := p.cmp()
	for err == nil && p.isWord("and") {
		p.i++
		var r *exprNode
		if r, err = p.cmp(); err == nil {
			l = &exprNode{Op: "and", Args: []*exprNode{l, r}}
		}
	}
	return l, err
}

func (p *exprParser) cmp() (*exprNode, error) {
	l, err := p.add()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind == "op" && oneOf(t.text, "=", "==", "!=", "<", ">", "<=", ">=") {
		p.i++
		r, err := p.add()
		if err != nil {
			return nil, err
		}
		op := t.text
		if op == "==" {
			op = "="
		}
		return &exprNode{Op: op, Args: []*exprNode{l, r}}, nil
	}
	return l, nil
}

func (p *exprParser) add() (*exprNode, error) {
	l, err := p.mul()
	for err == nil && (p.isOp("+") || p.isOp("-")) {
		op := p.peek().text
		p.i++
		var r *exprNode
		if r, err = p.mul(); err == nil {
			l = &exprNode{Op: op, Args: []*exprNode{l, r}}
		}
	}
	return l, err
}

func (p *exprParser) mul() (*exprNode, error) {
	l, err := p.unary()
	for err == nil && (p.isOp("*") || p.isOp("/")) {
		op := p.peek().text
		p.i++
		var r *exprNode
		if r, err = p.unary(); err == nil {
			l = &exprNode{Op: op, Args: []*exprNode{l, r}}
		}
	}
	return l, err
}

func (p *exprParser) unary() (*exprNode, error) {
	if p.isOp("-") {
		p.i++
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &exprNode{Op: "neg", Args: []*exprNode{e}}, nil
	}
	return p.primary()
}

func (p *exprParser) primary() (*exprNode, error) {
	t := p.peek()
	switch t.kind {
	case "num":
		p.i++
		return &exprNode{Op: "num", Num: t.num}, nil
	case "str":
		p.i++
		return &exprNode{Op: "str", Text: t.text}, nil
	case "var":
		p.i++
		return &exprNode{Op: "var", Text: t.text}, nil
	case "name":
		if t.text == "and" || t.text == "or" {
			return nil, fmt.Errorf("unerwartet »%s«", t.text)
		}
		p.i++
		if !p.isOp("(") {
			return &exprNode{Op: "name", Text: t.text}, nil
		}
		p.i++
		call := &exprNode{Op: "call", Text: t.text}
		if !p.isOp(")") {
			for {
				a, err := p.or()
				if err != nil {
					return nil, err
				}
				call.Args = append(call.Args, a)
				if !p.isOp(",") {
					break
				}
				p.i++
			}
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		return call, nil
	case "op":
		if t.text == "(" {
			p.i++
			e, err := p.or()
			if err != nil {
				return nil, err
			}
			if err := p.expect(")"); err != nil {
				return nil, err
			}
			return e, nil
		}
	}
	return nil, fmt.Errorf("unerwartet %s", p.describe())
}

// checkExpr: functions, numbers of arguments, datasets, columns and inputs. row is the dataset
// whose columns stand bare inside a condition.
func (c *boardChecker) checkExpr(e *exprNode, row, at string) {
	switch e.Op {
	case "num", "str":
	case "var":
		if _, ok := c.ids[e.Text]; !ok {
			c.add("unknown-input", at, "$%s", e.Text)
		}
	case "name":
		if e.Text == "true" || e.Text == "false" {
			return
		}
		d, col, dotted := strings.Cut(e.Text, ".")
		switch {
		case dotted && row != "" && d == row:
			if c.info.Datasets[d][col] == "" {
				c.add("unknown-column", at, "%s", e.Text)
			}
		case dotted:
			if _, ok := c.info.Datasets[d]; !ok {
				c.add("unknown-dataset", at, "%s", d)
			} else if c.info.Datasets[d][col] == "" {
				c.add("unknown-column", at, "%s", e.Text)
			}
		case row != "" && c.info.Datasets[row][e.Text] != "":
		case row != "":
			c.add("unknown-column", at, "%s.%s", row, e.Text)
		default:
			if _, ok := c.info.Datasets[e.Text]; ok {
				c.add("dataset-outside-aggregate", at, "%s ist ein Datensatz; count(%s) zählt die Zeilen", e.Text, e.Text)
			} else {
				c.add("unknown-name", at, "%s", e.Text)
			}
		}
	case "call":
		n, ok := boardFuncs[e.Text]
		if !ok {
			c.add("unknown-function", at, "%s; erlaubt: count, sum, avg, min, max, share, round, rate, pow, if", e.Text)
			return
		}
		if len(e.Args) < n[0] || len(e.Args) > n[1] {
			c.add("bad-args", at, "%s mit %d Argumenten", e.Text, len(e.Args))
			return
		}
		if !boardAggs[e.Text] {
			for _, a := range e.Args {
				c.checkExpr(a, row, at)
			}
			return
		}
		first := e.Args[0]
		if first.Op != "name" {
			c.add("bad-args", at, "%s erwartet zuerst einen Datensatz", e.Text)
			return
		}
		d, col, dotted := strings.Cut(first.Text, ".")
		if _, ok := c.info.Datasets[d]; !ok {
			c.add("unknown-dataset", at, "%s", d)
			return
		}
		if dotted && c.info.Datasets[d][col] == "" {
			c.add("unknown-column", at, "%s", first.Text)
		}
		if !dotted && !oneOf(e.Text, "count", "share") {
			c.add("bad-args", at, "%s braucht datensatz.spalte, z. B. %s(%s.betrag)", e.Text, e.Text, d)
		}
		if len(e.Args) == 2 {
			c.checkExpr(e.Args[1], d, at)
		}
	default:
		for _, a := range e.Args {
			c.checkExpr(a, row, at)
		}
	}
}

// ---------------------------------------------------------------- evaluation

// boardEnv: what an expression sees – the rows of each dataset (after the filters) and the
// values of inputs and filters by id.
type boardEnv struct {
	Rows   map[string][]map[string]any
	Inputs map[string]any
}

// exprValue normalises JSON values: numbers become float64; null stays nil.
func exprValue(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return f
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float32:
		return float64(x)
	}
	return v
}

func exprNum(v any) (float64, bool) {
	switch x := exprValue(v).(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func exprTrue(v any) bool {
	switch x := exprValue(v).(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return false
}

// evalBoardExpr evaluates; nil means "no value" (shown as –): an empty sum is 0, the average
// of nothing and a division by zero are nil.
func evalBoardExpr(e *exprNode, env *boardEnv, row map[string]any, rowDS string) any {
	switch e.Op {
	case "num":
		return e.Num
	case "str":
		return e.Text
	case "var":
		return exprValue(env.Inputs[e.Text])
	case "name":
		switch e.Text {
		case "true":
			return true
		case "false":
			return false
		}
		if row != nil {
			name := e.Text
			if d, col, dotted := strings.Cut(name, "."); dotted && d == rowDS {
				name = col
			}
			return exprValue(row[name])
		}
		if d, col, dotted := strings.Cut(e.Text, "."); dotted && len(env.Rows[d]) > 0 {
			return exprValue(env.Rows[d][0][col]) // a dataset with one row: its value
		}
		return nil
	case "neg":
		if n, ok := exprNum(evalBoardExpr(e.Args[0], env, row, rowDS)); ok {
			return -n
		}
		return nil
	case "and":
		return exprTrue(evalBoardExpr(e.Args[0], env, row, rowDS)) && exprTrue(evalBoardExpr(e.Args[1], env, row, rowDS))
	case "or":
		return exprTrue(evalBoardExpr(e.Args[0], env, row, rowDS)) || exprTrue(evalBoardExpr(e.Args[1], env, row, rowDS))
	case "+", "-", "*", "/":
		l, r := evalBoardExpr(e.Args[0], env, row, rowDS), evalBoardExpr(e.Args[1], env, row, rowDS)
		if e.Op == "+" && l != nil && r != nil {
			_, lText := l.(string)
			_, rText := r.(string)
			_, lNum := exprNum(l)
			_, rNum := exprNum(r)
			if (lText || rText) && !(lNum && rNum) {
				return exprText(l) + exprText(r)
			}
		}
		a, ok1 := exprNum(l)
		b, ok2 := exprNum(r)
		if !ok1 || !ok2 {
			return nil
		}
		switch e.Op {
		case "+":
			return a + b
		case "-":
			return a - b
		case "*":
			return a * b
		}
		if b == 0 {
			return nil
		}
		return a / b
	case "=", "!=", "<", ">", "<=", ">=":
		return exprCompare(e.Op, evalBoardExpr(e.Args[0], env, row, rowDS), evalBoardExpr(e.Args[1], env, row, rowDS))
	case "call":
		return evalBoardCall(e, env, row, rowDS)
	}
	return nil
}

func exprText(v any) string {
	switch x := exprValue(v).(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// exprCompare: numbers as numbers (a text that is a number counts as one), texts and dates as
// text, nil equals only nil.
func exprCompare(op string, l, r any) bool {
	l, r = exprValue(l), exprValue(r)
	var c int
	switch {
	case l == nil || r == nil:
		if op == "=" {
			return l == nil && r == nil
		}
		if op == "!=" {
			return (l == nil) != (r == nil)
		}
		return false
	default:
		a, ok1 := exprNum(l)
		b, ok2 := exprNum(r)
		_, lb := l.(bool)
		_, rb := r.(bool)
		switch {
		case lb || rb:
			if op != "=" && op != "!=" {
				return false
			}
			eq := exprTrue(l) == exprTrue(r) && lb == rb
			return eq == (op == "=")
		case ok1 && ok2:
			c = cmpFloat(a, b)
		default:
			c = strings.Compare(exprText(l), exprText(r))
		}
	}
	switch op {
	case "=":
		return c == 0
	case "!=":
		return c != 0
	case "<":
		return c < 0
	case ">":
		return c > 0
	case "<=":
		return c <= 0
	}
	return c >= 0
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// roundHalfAway: round(2.5) = 3, round(-2.5) = -3 – board.js does the same (not Math.round).
func roundHalfAway(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	v := x * p
	// guard against 1.005*100 = 100.49999…
	v = math.Round(v*1e9) / 1e9
	return math.Round(v) / p
}

func evalBoardCall(e *exprNode, env *boardEnv, row map[string]any, rowDS string) any {
	arg := func(i int) any { return evalBoardExpr(e.Args[i], env, row, rowDS) }
	switch e.Text {
	case "if":
		if exprTrue(arg(0)) {
			return arg(1)
		}
		return arg(2)
	case "round":
		x, ok := exprNum(arg(0))
		if !ok {
			return nil
		}
		places := 0.0
		if len(e.Args) == 2 {
			places, _ = exprNum(arg(1))
		}
		return roundHalfAway(x, int(places))
	case "pow":
		a, ok1 := exprNum(arg(0))
		b, ok2 := exprNum(arg(1))
		if !ok1 || !ok2 {
			return nil
		}
		if r := math.Pow(a, b); !math.IsNaN(r) && !math.IsInf(r, 0) {
			return r
		}
		return nil
	case "rate":
		zins, ok1 := exprNum(arg(0))
		months, ok2 := exprNum(arg(1))
		amount, ok3 := exprNum(arg(2))
		if !ok1 || !ok2 || !ok3 || months <= 0 {
			return nil
		}
		r := zins / 100 / 12
		if r == 0 {
			return amount / months
		}
		return amount * r / (1 - math.Pow(1+r, -months))
	}
	// aggregates
	if len(e.Args) == 0 || e.Args[0].Op != "name" {
		return nil
	}
	ds, col, _ := strings.Cut(e.Args[0].Text, ".")
	var vals []any
	all, matched := 0, 0
	for _, r := range env.Rows[ds] {
		all++
		if len(e.Args) == 2 && !exprTrue(evalBoardExpr(e.Args[1], env, r, ds)) {
			continue
		}
		matched++
		if col != "" {
			if v := exprValue(r[col]); v != nil && v != "" {
				vals = append(vals, v)
			}
		}
	}
	switch e.Text {
	case "count":
		if col != "" {
			return float64(len(vals))
		}
		return float64(matched)
	case "share":
		if all == 0 {
			return nil
		}
		return 100 * float64(matched) / float64(all)
	case "sum", "avg":
		sum, n := 0.0, 0
		for _, v := range vals {
			if f, ok := exprNum(v); ok {
				sum += f
				n++
			}
		}
		if e.Text == "sum" {
			return sum
		}
		if n == 0 {
			return nil
		}
		return sum / float64(n)
	case "min", "max":
		op := ">"
		if e.Text == "min" {
			op = "<"
		}
		var best any
		for _, v := range vals {
			if best == nil || exprCompare(op, v, best) {
				best = v
			}
		}
		return best
	}
	return nil
}

// ---------------------------------------------------------------- description for the LLM

var boardKindDoc = map[string]string{
	"str": "Text", "expr": "Ausdruck", "num": "Zahl", "int": "ganze Zahl", "bool": "true|false",
	"dataset": "Datensatz", "colref": "datensatz.spalte", "column": "Spalte", "sortcol": "Spalte",
	"columns": "Liste von Spalten", "children": "Liste von Bausteinen", "strlist": "Liste von Texten",
	"newid": "id", "any": "Wert", "template": "Text mit {{id}}", "ask": "Text mit {spalte}",
}

func boardKindText(kind string) string {
	switch {
	case strings.HasPrefix(kind, "enum:"):
		return kind[5:]
	case strings.HasPrefix(kind, "children:"):
		return "Liste von " + kind[9:]
	case strings.HasPrefix(kind, "objlist:"):
		return "Liste von Objekten"
	}
	return boardKindDoc[kind]
}

const boardExample = "```brain-ansicht\n" + `{"board": 1, "title": "Offene Anträge",
 "data": {"antraege": {"columns": {"kunde": "text", "betrag": "money", "status": "text", "eingang": "date"},
                       "rows": [{"kunde": "Huber", "betrag": 120000, "status": "offen", "eingang": "2026-11-28"},
                                {"kunde": "Lang", "betrag": 80000, "status": "genehmigt", "eingang": "2026-12-01"}]}},
 "filters": [{"id": "status", "label": "Status", "kind": "choice", "on": "antraege.status"}],
 "layout": [
   {"type": "row", "children": [
     {"type": "kpi", "label": "Anträge", "value": "count(antraege)"},
     {"type": "kpi", "label": "Offen", "value": "sum(antraege.betrag, status = 'offen')", "format": "money", "tone": "warn"}]},
   {"type": "chart", "kind": "bar", "title": "Volumen je Status", "x": "antraege.status", "y": "betrag"},
   {"type": "table", "data": "antraege", "columns": ["eingang", "kunde", "betrag", "status"], "sort": "-eingang"}
 ]}` + "\n```"

// boardSchema: the format as the skill and the LLM need it (agents local board-schema).
func boardSchema() string {
	var b strings.Builder
	b.WriteString(`# Ansicht (brain-ansicht), Format 1

Eine Ansicht ist JSON aus festen Bausteinen. Kein HTML, kein JavaScript, keine Bilder, keine Links.
Im Chat steht sie als Codeblock mit der Sprache brain-ansicht, die Daten stehen dann im Block (rows).

Oberste Ebene: {"board": 1, "title": Text, "data": {...}, "filters": [Filter], "layout": [Bausteine]}; filters ist optional.
- data: je Datensatz {"columns": {spalte: typ}, "rows": [{spalte: wert}]}. Ohne rows kommen die Zeilen aus der
  Datendatei des Laufs: {"datensatz": [{spalte: wert}]}.
- Datentypen: text, number, money, percent (12.5 = 12,5 %), date (JJJJ-MM-TT), month (JJJJ-MM), datetime
  (JJJJ-MM-TTThh:mm), bool, tone (ok|warn|bad). Leere Werte: null.
- Ein Baustein ist ein Objekt mit "type" und seinen Feldern: {"type": "kpi", "label": "Anträge", "value": "count(antraege)"}.
  In filters, tabs, steps und buttons darf "type" fehlen.
- Spalten: "datensatz.spalte", oder nur "spalte", wenn der Baustein einen Datensatz hat oder nur ein Datensatz sie hat.
- Eingaben, Filter, Schrittlisten und bearbeitbare Tabellen haben eine id; Ausdrücke lesen deren Wert mit $id.

## Bausteine (? = optional)
`)
	for _, bl := range boardBlocks {
		parts := make([]string, 0, len(bl.Fields))
		for _, f := range bl.Fields {
			opt := ""
			if !f.Required {
				opt = "?"
			}
			parts = append(parts, f.Name+opt+": "+boardKindText(f.Kind))
		}
		fmt.Fprintf(&b, "- %s: %s — %s\n", bl.Name, strings.Join(parts, ", "), bl.Doc)
	}
	fmt.Fprintf(&b, `
## Ausdrücke (Felder vom Typ Ausdruck)
count(ds), count(ds, bedingung); sum(ds.spalte), sum(ds.spalte, bedingung); avg, min, max wie sum;
share(ds, bedingung) = Anteil in Prozent; round(x, stellen); rate(zins_prozent_jahr, monate, betrag) = Monatsrate
einer Annuität; pow(a, b); if(bedingung, a, b). Dazu Zahlen, Text in 'einfachen Anführungszeichen', $id, true, false,
+ - * /, Vergleiche = != < > <= >=, and, or, Klammern. In einer Bedingung stehen Spalten ohne Datensatz:
count(antraege, status = 'offen'). ds.spalte allein ist der Wert der ersten Zeile (für Datensätze mit einer Zeile).
Sonst nichts:
keine Variablen, keine Schleifen.

## Grenzen
Höchstens %d Bausteine; Seite höchstens %d KB (mit Zeilen im Block %d KB); Datendatei höchstens %d MB und
%d Zeilen je Datensatz.

## Prüfen
brain-setup agents local board-check <datei> [--data <daten.json>] listet Fehler mit Code und Stelle,
z. B. unknown-column antraege.betrg (layout[1].y). Fehler beheben und erneut prüfen.

## Beispiel
%s
`, boardMaxBlocks, boardMaxPage>>10, boardMaxInline>>10, boardMaxDataBytes>>20, boardMaxRows, boardExample)
	return b.String()
}
