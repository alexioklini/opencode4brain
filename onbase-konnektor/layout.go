package main

// What this OnBase database has. Keywords lie in a table of their own (keyitem<n>, or keyxitem<n> with
// keytable<n>) or, when they belong to a keyword type group, as column kg<n> of the group's table:
// keygroupdata<g> with one row per document, keyrecorddata<g> with several (multi-instance group). Hyland
// documents the names in its Database Reporting Guide; which of them exist here, the database says.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type groupTable struct {
	num   int64
	multi bool
	// the keywords' numbers in the group, true: with a second column that keeps upper and lower case
	keywords map[int64]bool
}

func (g groupTable) name() string {
	if g.multi {
		return fmt.Sprintf("keyrecorddata%d", g.num)
	}
	return fmt.Sprintf("keygroupdata%d", g.num)
}

func (g groupTable) order() []int64 {
	var out []int64
	for k := range g.keywords {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

type layout struct {
	keywordTables map[string]bool // keyitem<n>, keyxitem<n>, keytable<n>; empty: not known
	groups        []groupTable
	workitemlc    bool // where Unity life cycles hold their items now
	contentType   bool // wflog says whether an entry is a document
}

// has: is there this keyword table? Without knowledge yes, then the query itself tells.
func (l layout) has(table string) bool { return len(l.keywordTables) == 0 || l.keywordTables[table] }

func (l layout) group(num int64) (groupTable, bool) {
	for _, g := range l.groups {
		if g.num == num {
			return g, true
		}
	}
	return groupTable{}, false
}

const layoutAge = time.Hour

// layoutCache: the structure is the same for every caller, so it is read once an hour.
type layoutCache struct {
	mu sync.Mutex
	at time.Time
	l  layout
}

const qLayout = `SELECT t.name, c.name FROM sys.tables t JOIN sys.columns c ON c.object_id = t.object_id
WHERE t.schema_id = SCHEMA_ID(?) AND (t.name LIKE 'keyitem%' AND c.name = 'itemnum' OR t.name LIKE 'keyxitem%' AND c.name = 'itemnum'
 OR t.name LIKE 'keytable%' AND c.name = 'keywordnum' OR t.name LIKE 'keygroupdata%' OR t.name LIKE 'keyrecorddata%'
 OR t.name = 'workitemlc' AND c.name = 'contentnum' OR t.name = 'wflog' AND c.name = 'wfcontenttype')`

var (
	keywordTable = regexp.MustCompile(`^(keyitem|keyxitem|keytable)\d+$`)
	groupName    = regexp.MustCompile(`^(keygroupdata|keyrecorddata)(\d+)$`)
	groupColumn  = regexp.MustCompile(`^(kg|kgcs)(\d+)$`)
)

func readLayout(rows [][]any) layout {
	l := layout{keywordTables: map[string]bool{}}
	groups := map[string]*groupTable{}
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		t, c := strings.ToLower(cell(row[0], 200)), strings.ToLower(cell(row[1], 200))
		switch {
		case t == "workitemlc":
			l.workitemlc = true
		case t == "wflog":
			l.contentType = true
		case keywordTable.MatchString(t):
			l.keywordTables[t] = true
		}
		m := groupName.FindStringSubmatch(t)
		k := groupColumn.FindStringSubmatch(c)
		if m == nil || k == nil {
			continue
		}
		if groups[t] == nil {
			n, _ := strconv.ParseInt(m[2], 10, 64)
			groups[t] = &groupTable{num: n, multi: m[1] == "keyrecorddata", keywords: map[int64]bool{}}
		}
		n, _ := strconv.ParseInt(k[2], 10, 64)
		groups[t].keywords[n] = groups[t].keywords[n] || k[1] == "kgcs"
	}
	for _, g := range groups {
		l.groups = append(l.groups, *g)
	}
	sort.Slice(l.groups, func(i, j int) bool { return l.groups[i].num < l.groups[j].num })
	return l
}

// layout of the database; when it cannot be read, the connector works as if there were no groups.
func (s *source) layout() layout {
	if s.known == nil {
		s.known = &layoutCache{}
	}
	s.known.mu.Lock()
	defer s.known.mu.Unlock()
	if time.Since(s.known.at) < layoutAge {
		return s.known.l
	}
	r, err := s.run(qLayout, []any{s.schema()}, 200000)
	if err != nil {
		return layout{}
	}
	s.known.l, s.known.at = readLayout(r.rows), time.Now()
	return s.known.l
}

// documentsOnly: Workflow also moves folders and WorkView objects, whose numbers can equal a document's.
func (l layout) documentsOnly(alias string) string {
	if !l.contentType {
		return ""
	}
	return alias + ".wfcontenttype NOT IN (2, 3)" // 1 document, 2 folder, 3 WorkView object; 0 in old life cycles
}

// ---- where a keyword's values are ----------------------------------------------------------------

// place: one table that holds values of a keyword.
type place struct {
	from, item, value string // value: for searching
	shown             string // value as it was written
}

// places: all tables that hold the keyword's values.
func (k keyword) places(schema string) ([]place, error) {
	var out []place
	if !k.onlyGroups {
		from, item, value, err := k.source(schema)
		if err != nil {
			return nil, err
		}
		p := place{from, item, value, value}
		switch k.datatype {
		case 12:
			p.shown = "COALESCE(kt.keyvaluecharcs, kt.keyvaluechar)"
		case 13:
			p.shown = "COALESCE(kv.keyvaluecharcs, kv.keyvaluechar)"
		}
		out = append(out, p)
	}
	for _, g := range k.groups {
		out = append(out, place{schema + "." + g.name() + " kg", "kg.itemnum", fmt.Sprintf("kg.kg%d", k.num), g.shown(k.num)})
	}
	return out, nil
}

// once: the places for adding up. OnBase may keep a value of a group in the keyword's own table as well:
// there it counts only where no group of
// the same document holds the same value, or the sum was twice the amount.
func once(schema string, places []place, k keyword) []place {
	if len(places) < 2 || k.onlyGroups {
		return places
	}
	out := append([]place(nil), places...)
	own := out[0]
	var not []string
	for _, g := range k.groups {
		not = append(not, fmt.Sprintf("SELECT 1 FROM %s.%s kg WHERE kg.itemnum = own.itemnum AND kg.kg%d = own.val", schema, g.name(), k.num))
	}
	out[0].from = fmt.Sprintf("(SELECT own.itemnum, own.val FROM (SELECT %s AS itemnum, %s AS val FROM %s) own WHERE NOT EXISTS (%s)) kv",
		own.item, own.value, own.from, strings.Join(not, ") AND NOT EXISTS ("))
	out[0].item, out[0].value, out[0].shown = "kv.itemnum", "kv.val", "kv.val"
	return out
}

func (g groupTable) shown(num int64) string {
	if g.keywords[num] {
		return fmt.Sprintf("COALESCE(kg.kgcs%[1]d, kg.kg%[1]d)", num)
	}
	return fmt.Sprintf("kg.kg%d", num)
}

// placed: the keyword with the groups it belongs to in this database.
func (l layout) placed(k keyword) keyword {
	k.groups = nil
	for _, g := range l.groups {
		if _, ok := g.keywords[k.num]; ok {
			k.groups = append(k.groups, g)
		}
	}
	own := fmt.Sprintf("keyitem%d", k.num)
	if k.dual() {
		own = fmt.Sprintf("keyxitem%d", k.num)
	}
	k.onlyGroups = len(k.groups) > 0 && !l.has(own)
	return k
}

// ---- keyword type groups -------------------------------------------------------------------------

// keywordGroup: a document's values in one keyword type group; every row is one set.
type keywordGroup struct {
	num      int64
	name     string
	multi    bool
	keywords []keyword
	records  []int64
	rows     [][]string
}

// groupNames: only the name is read – keywordset also holds connections with passwords.
func (s *source) groupNames(nums []int64) (map[int64]string, error) {
	r, err := s.run(fmt.Sprintf("SELECT ks.keysettablenum, RTRIM(ks.keysetname) FROM %s.keywordset ks WHERE %s", s.schema(), inList("ks.keysettablenum", nums)), nil, 5000)
	out := map[int64]string{}
	for _, row := range r.rows {
		if len(row) > 1 {
			out[toInt(row[0])] = cell(row[1], 200)
		}
	}
	return out, err
}

func (s *source) keywordsByNumber(nums []int64) (map[int64]keyword, error) {
	r, err := s.run(fmt.Sprintf("SELECT k.keytypenum, RTRIM(k.keytype), k.datatype FROM %s.keytypetable k WHERE %s", s.schema(), inList("k.keytypenum", nums)), nil, 5000)
	out := map[int64]keyword{}
	for _, row := range r.rows {
		if len(row) > 2 {
			out[toInt(row[0])] = keyword{num: toInt(row[0]), name: cell(row[1], 200), datatype: toInt(row[2])}
		}
	}
	return out, err
}

// documentGroups: the groups in which the document has values.
func (s *source) documentGroups(itemnum int64) ([]keywordGroup, error) {
	all := s.layout().groups
	hit := map[int64]bool{}
	for start := 0; start < len(all); start += 40 {
		var parts []string
		for _, g := range all[start:min(start+40, len(all))] {
			parts = append(parts, fmt.Sprintf("SELECT %d AS g WHERE EXISTS (SELECT 1 FROM %s.%s WHERE itemnum = %d)", g.num, s.schema(), g.name(), itemnum))
		}
		r, err := s.run(strings.Join(parts, "\nUNION ALL\n"), nil, 100)
		if err != nil {
			return nil, err
		}
		for _, row := range r.rows {
			hit[toInt(row[0])] = true
		}
	}
	if len(hit) == 0 {
		return nil, nil
	}
	var nums, kws []int64
	for _, g := range all {
		if hit[g.num] {
			nums = append(nums, g.num)
			kws = append(kws, g.order()...)
		}
	}
	names, err := s.groupNames(nums)
	if err != nil {
		return nil, err
	}
	known, err := s.keywordsByNumber(kws)
	if err != nil {
		return nil, err
	}
	var out []keywordGroup
	for _, g := range all {
		if !hit[g.num] {
			continue
		}
		o := keywordGroup{num: g.num, name: names[g.num], multi: g.multi}
		cols := []string{"0"}
		order := "kg.itemnum"
		if g.multi {
			cols[0], order = "kg.recordnum", "kg.recordnum"
		}
		for _, n := range g.order() {
			if k, ok := known[n]; ok {
				o.keywords = append(o.keywords, k)
				cols = append(cols, k.asText(g.shown(n)))
			}
		}
		r, err := s.run(fmt.Sprintf("SELECT %s FROM %s.%s kg WHERE kg.itemnum = ? ORDER BY %s", strings.Join(cols, ", "), s.schema(), g.name(), order),
			[]any{itemnum}, s.c.Grenzen.Zeilen)
		if err != nil {
			return nil, err
		}
		for _, row := range r.rows {
			vals := make([]string, len(o.keywords))
			for i := range vals {
				if i+1 < len(row) && row[i+1] != nil {
					vals[i] = cell(row[i+1], 400)
				}
			}
			o.records, o.rows = append(o.records, toInt(row[0])), append(o.rows, vals)
		}
		out = append(out, o)
	}
	return out, nil
}
