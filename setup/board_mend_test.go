package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const mendPage = `{"board": 1, "title": "Kern [Teil] {A}", "data": {"q": {"columns": {"t": "text", "n": "number"}, "rows": [{"t": "a \"b\" ]", "n": 1}, {"t": "c", "n": 2}, {"t": "d", "n": 3}]}},
 "layout": [{"type": "text", "text": "x"}, {"type": "grid", "children": [{"type": "kpi", "label": "K", "value": "sum(q.n)"}, {"type": "kpi", "label": "L", "value": "count(q)"}]}, {"type": "table", "data": "q"}]}`

func brackets(s string) []int {
	var at []int
	inString := false
	for i := 0; i < len(s); i++ {
		switch {
		case inString && s[i] == '\\':
			i++
		case s[i] == '"':
			inString = !inString
		case !inString && strings.IndexByte("{}[]", s[i]) >= 0:
			at = append(at, i)
		}
	}
	return at
}

func same(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// Every closing bracket of a page left out, one at a time.
func TestBoardMendOneClosingBracketMissing(t *testing.T) {
	pages := map[string]string{"klein": mendPage}
	if p := os.Getenv("BOARD_MEND_PAGE"); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		pages["datei"] = string(raw)
	}
	for name, page := range pages {
		exact, other, none := 0, 0, 0
		for _, i := range brackets(page) {
			if page[i] != '}' && page[i] != ']' {
				continue
			}
			got, ok := boardMend(page[:i]+page[i+1:], boardMendMissing)
			switch {
			case !ok:
				none++
			case same(t, got, page):
				exact++
			default:
				other++
				if dir := os.Getenv("BOARD_MEND_OUT"); dir != "" {
					os.WriteFile(dir+"/"+name+"-"+strconv.Itoa(i)+".json", []byte(got), 0o644)
				}
			}
		}
		t.Logf("%s: %d as before, %d otherwise, %d not mended", name, exact, other, none)
		if exact*10 < (exact+other+none)*7 {
			t.Errorf("%s: too few mended", name)
		}
	}
}

func TestBoardMendOtherSlips(t *testing.T) {
	for name, broken := range map[string]string{
		"one too many at the end": mendPage + "}",
		"one too many inside":     strings.Replace(mendPage, `"n": 2}`, `"n": 2}}`, 1),
		"the last two missing":    strings.TrimSuffix(mendPage, "]}"),
	} {
		a, _ := boardMend(broken, boardMendMissing)
		b, _ := boardMend(broken, boardMendExtra)
		if !same(t, a, mendPage) && !same(t, b, mendPage) {
			t.Errorf("%s: %s\n%s", name, a, b)
		}
	}
	for name, block := range map[string]string{
		"nothing wrong":  mendPage,
		"cut in a text":  mendPage[:40],
		"no comma":       strings.Replace(mendPage, `"n": 1}, {`, `"n": 1} {`, 1),
		"text behind":    mendPage + " und",
		"no JSON at all": "Umsatz: 5",
		"empty":          "",
	} {
		for _, reading := range []int{boardMendMissing, boardMendExtra} {
			if got, ok := boardMend(block, reading); ok {
				t.Errorf("%s: %s", name, got)
			}
		}
	}
}

// Such a view is shown at once, nothing goes back to the model; a mended page that does not check does.
func TestBoardChatMendsBrackets(t *testing.T) {
	f := newFakeBoardChats()
	var asked []string
	f.repair = func(_, text string) error { asked = append(asked, text); return nil }
	f.show("ses_1")
	broken := strings.TrimSuffix(chatPage, "]}")
	f.send(t, "session.text.started", textEvent("ses_1", "msg_1", 0, nil))
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_1", 0, map[string]any{"text": "```brain-ansicht\n" + broken + "\n```"}))
	f.pending.Wait()
	f.send(t, "session.execution.succeeded", map[string]any{"sessionID": "ses_1"})
	f.pending.Wait()
	v := f.views("ses_1")
	if len(v) != 1 || !v[0].OK || !same(t, string(v[0].Board), chatPage) || v[0].Title == "" || v[0].hash != boardHash(broken) || len(asked) != 0 {
		t.Fatalf("%+v, asked %d", v, len(asked))
	}
	f.send(t, "session.text.started", textEvent("ses_1", "msg_2", 0, nil))
	f.send(t, "session.text.ended", textEvent("ses_1", "msg_2", 0, map[string]any{"text": "```brain-ansicht\n{\"board\": 2, \"title\": \"x\"\n```"}))
	f.pending.Wait()
	f.send(t, "session.execution.succeeded", map[string]any{"sessionID": "ses_1"})
	f.pending.Wait()
	if len(asked) != 1 {
		t.Errorf("a page that does not check: asked %d", len(asked))
	}
}
