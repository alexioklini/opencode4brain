package main

// The layer MCP and REST share: every question to OnBase's database with its limits, notes and rights.
// It answers with columns and rows; tools.go makes text for a model of them, rest.go JSON.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type result struct {
	cols []string
	rows [][]any
	more bool
}

func (r result) at(name string) int {
	for i, c := range r.cols {
		if c == name {
			return i
		}
	}
	return -1
}

// get: a row's value, nil when the column is not there.
func (r result) get(row []any, name string) any {
	if i := r.at(name); i >= 0 && i < len(row) {
		return row[i]
	}
	return nil
}

// without: the same without some columns (numbers a program needs and a reader does not).
func (r result) without(names ...string) result {
	skip := map[int]bool{}
	for _, n := range names {
		if i := r.at(n); i >= 0 {
			skip[i] = true
		}
	}
	keep := func(row []any) []any {
		out := make([]any, 0, len(row))
		for i, v := range row {
			if !skip[i] {
				out = append(out, v)
			}
		}
		return out
	}
	out := result{more: r.more}
	for i, c := range r.cols {
		if !skip[i] {
			out.cols = append(out.cols, c)
		}
	}
	for _, row := range r.rows {
		out.rows = append(out.rows, keep(row))
	}
	return out
}

func (r result) text(width int) string { return table(r.cols, r.rows, r.more, width) }

// source: one caller's access for one call.
type source struct {
	ctx context.Context
	c   *config
	q   querier
	may rights
	// known: the database's structure, shared by all calls
	known *layoutCache
	// who asks, and where files wait for Brain Agent
	who     caller
	deposit *deposit
	log     *log.Logger
}

func (s *source) schema() string { return s.c.SQL.Schema }

func (s *source) run(q string, args []any, max int) (result, error) {
	cols, rows, more, err := s.q.query(s.ctx, q, args, max)
	return result{cols, rows, more}, err
}

// missing: no such document (workflow, type …), or not for this caller – never told apart.
type missing struct{ text string }

func (m missing) Error() string { return m.text }

func noDocument(itemnum int64) error { return missing{fmt.Sprintf("No document %d.", itemnum)} }

// listFilter: which entries of a configuration list.
type listFilter struct {
	ids    []int64
	names  []string // exact, case ignored by the database
	search string   // part of the name
}

func (f listFilter) where(id, name string) (string, []any) {
	var args []any
	cond := ""
	if len(f.ids) > 0 {
		cond += and(inList(id, f.ids))
	}
	if len(f.names) > 0 {
		marks := make([]string, len(f.names))
		for i, n := range f.names {
			marks[i], args = "?", append(args, n)
		}
		cond += and("RTRIM(" + name + ") IN (" + strings.Join(marks, ", ") + ")")
	}
	if f.search != "" {
		cond += and(name + " LIKE ?")
		args = append(args, likeAny(f.search))
	}
	return cond, args
}

// ---- the configuration: types, keywords ---------------------------------------------------------

func (s *source) doctypes(f listFilter, groups []int64, counts bool) (result, error) {
	cond, args := f.where("d.itemtypenum", "d.itemtypename")
	if len(groups) > 0 {
		cond += and(inList("d.itemtypegroupnum", groups))
	}
	count := ""
	if counts {
		count = fmt.Sprintf(",\n (SELECT COUNT(*) FROM %s.itemdata i WHERE i.itemtypenum = d.itemtypenum AND i.status = 0%s) AS documents", s.schema(), and(s.may.docs("i.itemtypenum")))
	}
	return s.run(fmt.Sprintf(`SELECT d.itemtypenum AS number, RTRIM(d.itemtypename) AS doctype, RTRIM(g.itemtypegroupname) AS doctype_group,
 d.itemtypegroupnum AS group_number%[2]s
FROM %[1]s.doctype d LEFT JOIN %[1]s.itemtypegroup g ON g.itemtypegroupnum = d.itemtypegroupnum
WHERE 1 = 1%[3]s ORDER BY d.itemtypename`, s.schema(), count, cond+and(s.may.docs("d.itemtypenum"))), args, s.c.Grenzen.ZeilenMax)
}

func (s *source) doctypeGroups(f listFilter) (result, error) {
	cond, args := f.where("g.itemtypegroupnum", "g.itemtypegroupname")
	if own := s.may.docs("d.itemtypenum"); own != "" {
		cond += and(fmt.Sprintf("EXISTS (SELECT 1 FROM %s.doctype d WHERE d.itemtypegroupnum = g.itemtypegroupnum AND %s)", s.schema(), own))
	}
	return s.run(fmt.Sprintf(`SELECT g.itemtypegroupnum AS number, RTRIM(g.itemtypegroupname) AS doctype_group FROM %s.itemtypegroup g
WHERE 1 = 1%s ORDER BY g.itemtypegroupname`, s.schema(), cond), args, s.c.Grenzen.ZeilenMax)
}

func (s *source) keywordTypes(f listFilter) (result, error) {
	cond, args := f.where("k.keytypenum", "k.keytype")
	if own := s.may.docs("x.itemtypenum"); own != "" {
		cond += and(fmt.Sprintf("EXISTS (SELECT 1 FROM %s.itemtypexkeyword x WHERE x.keytypenum = k.keytypenum AND %s)", s.schema(), own))
	}
	return s.run(fmt.Sprintf(`SELECT k.keytypenum AS number, RTRIM(k.keytype) AS keyword, k.datatype FROM %s.keytypetable k
WHERE 1 = 1%s ORDER BY k.keytype`, s.schema(), cond), args, s.c.Grenzen.ZeilenMax)
}

// withGroups adds the keyword type groups' names to a list of keywords; without groups it stays as it is.
func (s *source) withGroups(r result) (result, error) {
	groups := s.layout().groups
	if len(groups) == 0 {
		return r, nil
	}
	in := map[int64][]int64{}
	var nums []int64
	for _, row := range r.rows {
		k := toInt(r.get(row, "number"))
		if _, seen := in[k]; seen {
			continue
		}
		for _, g := range groups {
			if _, ok := g.keywords[k]; ok {
				in[k] = append(in[k], g.num)
				nums = append(nums, g.num)
			}
		}
	}
	if len(nums) == 0 {
		return r, nil
	}
	names, err := s.groupNames(nums)
	if err != nil {
		return r, err
	}
	r.cols = append(r.cols, "keyword_group")
	for i, row := range r.rows {
		var list []string
		for _, g := range in[toInt(r.get(row, "number"))] {
			list = append(list, names[g])
		}
		r.rows[i] = append(row, strings.Join(list, ", "))
	}
	return r, nil
}

// doctypeKeywords: the keyword types of document types, in their order.
func (s *source) doctypeKeywords(f listFilter, doctype string) (result, error) {
	cond, args := f.where("k.keytypenum", "k.keytype")
	types, targs, err := docFilter{doctype: doctype}.where()
	if err != nil {
		return result{}, err
	}
	return s.run(fmt.Sprintf(`SELECT k.keytypenum AS number, RTRIM(k.keytype) AS keyword, k.datatype, RTRIM(d.itemtypename) AS doctype
FROM %[1]s.itemtypexkeyword x JOIN %[1]s.keytypetable k ON k.keytypenum = x.keytypenum JOIN %[1]s.doctype d ON d.itemtypenum = x.itemtypenum
WHERE 1 = 1%[2]s ORDER BY d.itemtypename, x.seqnum`, s.schema(), cond+and(types...)+and(s.may.docs("d.itemtypenum"))),
		append(args, targs...), s.c.Grenzen.ZeilenMax)
}

func (s *source) fileTypes(f listFilter) (result, error) {
	cond, args := f.where("ft.filetypenum", "ft.filetypestr")
	return s.run(fmt.Sprintf(`SELECT ft.filetypenum AS number, RTRIM(ft.filetypestr) AS file_type FROM %s.filetype ft
WHERE 1 = 1%s ORDER BY ft.filetypestr`, s.schema(), cond), args, s.c.Grenzen.ZeilenMax)
}

func (s *source) keyword(ref string) (keyword, error) {
	k, err := resolveKeyword(s.ctx, s.q, s.c, ref)
	var r refused
	if s.may.limited && errors.As(err, &r) { // without the similar names, which may belong to other types
		return k, refused{fmt.Sprintf("No keyword %q. Look it up with onbase_keywords.", ref)}
	}
	return s.layout().placed(k), err
}

// column: the values of one column as text.
func (r result) column(name string) []string {
	var out []string
	for _, row := range r.rows {
		if v := cell(r.get(row, name), 200); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

const namesMax = 60

func listNames(names []string) string {
	more := ""
	if len(names) > namesMax {
		names, more = names[:namesMax], fmt.Sprintf(" and %d more", len(names)-namesMax)
	}
	return "»" + strings.Join(names, "«, »") + "«" + more
}

// anyKeyword: a keyword by its name, or by a part only one has – first among those of the document type.
// What fits nothing is answered with the names there are, so the model needs no call to look them up.
func (s *source) anyKeyword(ref, doctype string) (keyword, error) {
	k, exact := s.keyword(ref)
	var r refused
	if exact == nil || !errors.As(exact, &r) || digits.MatchString(strings.TrimSpace(ref)) {
		return k, exact
	}
	ask := func(part string, inType bool) ([]string, error) {
		var l result
		var err error
		if inType {
			l, err = s.doctypeKeywords(listFilter{search: part}, doctype)
		} else {
			l, err = s.keywordTypes(listFilter{search: part})
		}
		return l.column("keyword"), err
	}
	ref = strings.TrimSpace(ref)
	places := []bool{false}
	if doctype != "" {
		places = []bool{true, false}
	}
	for _, inType := range places {
		near, err := ask(ref, inType)
		if err != nil {
			return k, err
		}
		if len(near) == 1 && len([]rune(ref)) > 2 {
			return s.keyword(near[0])
		}
		if len(near) > 1 {
			return k, refused{fmt.Sprintf("Several keywords fit %q: %s. Name one.", ref, listNames(near))}
		}
	}
	for _, inType := range places {
		all, err := ask("", inType)
		if err != nil {
			return k, err
		}
		if len(all) > 0 {
			where := "There are"
			if inType {
				where = "This document type has"
			}
			return k, refused{fmt.Sprintf("No keyword %q. %s: %s.", ref, where, listNames(all))}
		}
	}
	return k, exact
}

// knownDoctype: when a list is empty because no document type fits, the types there are.
func (s *source) knownDoctype(r result, ref string) error {
	if len(r.rows) > 0 || ref == "" {
		return nil
	}
	f := listFilter{search: ref}
	if digits.MatchString(ref) {
		n, _ := strconv.ParseInt(ref, 10, 64)
		f = listFilter{ids: []int64{n}}
	}
	if t, err := s.doctypes(f, nil, false); err != nil || len(t.rows) > 0 {
		return err
	}
	all, err := s.doctypes(listFilter{}, nil, false)
	if err != nil || len(all.rows) == 0 {
		return err
	}
	return refused{fmt.Sprintf("No document type %q. There are: %s.", ref, listNames(all.column("doctype")))}
}

func (s *source) knownQueue(wf []workflow, ref string) error {
	var ids []int64
	for _, w := range wf {
		ids = append(ids, w.num)
	}
	if q, err := s.queues(listFilter{search: ref}, listFilter{ids: ids}); err != nil || len(q.rows) > 0 {
		return err
	}
	all, err := s.queues(listFilter{}, listFilter{ids: ids})
	if err != nil || len(all.rows) == 0 {
		return err
	}
	return refused{fmt.Sprintf("No queue %q in %s. There are: %s.", ref, names(wf), listNames(all.column("queue")))}
}

const showMax = 5

// showKeywords: the keywords whose values a document list shows as columns.
var listColumns = []string{"itemnum", "doctype", "title", "document_date", "stored", "file_type"}

// showKeywords: what a list shows besides its own columns. A name that fits no keyword does not stop the
// list; left says what was left out and which names there are.
func (s *source) showKeywords(refs []string, doctype string) (out []keyword, left string, err error) {
	for _, ref := range refs {
		if slices.Contains(listColumns, strings.ToLower(ref)) {
			continue
		}
		k, err := s.anyKeyword(ref, doctype)
		var r refused
		if errors.As(err, &r) {
			left = "Not shown: " + r.text
			continue
		}
		if err != nil {
			return nil, "", err
		}
		if len(out) < showMax && !slices.ContainsFunc(out, func(o keyword) bool { return o.num == k.num }) {
			out = append(out, k)
		}
	}
	return out, left, nil
}

// wantedKeywords: the keywords of a search; all names that fit nothing are answered at once.
func (s *source) wantedKeywords(wanted []keywordCondition, doctype string) ([]keyword, error) {
	out := make([]keyword, len(wanted))
	var wrong []string
	add := func(err error) error {
		var r refused
		if errors.As(err, &r) {
			if !slices.Contains(wrong, r.text) {
				wrong = append(wrong, r.text)
			}
			return nil
		}
		return err
	}
	for i, w := range wanted {
		if w.keyword == "" {
			continue
		}
		if w.guess { // "keyword": "Muster" – a name, not a keyword: looked for in the titles
			_, err := s.anyKeyword(w.keyword, doctype)
			var r refused
			switch {
			case err == nil:
				err = add(needsValue(w.keyword))
			case errors.As(err, &r):
				wanted[i], err = keywordCondition{value: w.keyword}, nil
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		var err error
		out[i], err = s.anyKeyword(w.keyword, doctype)
		if err = add(err); err != nil {
			return nil, err
		}
	}
	if len(wrong) > 0 {
		if err := add(s.knownDoctype(result{}, doctype)); err != nil {
			return nil, err
		}
		return nil, refused{strings.Join(wrong, "\n")}
	}
	return out, nil
}

func needsValue(name string) error {
	return refused{fmt.Sprintf("%q needs a value, e.g. {\"keyword\": \"Filiale\", \"value\": \"12\"}.", name)}
}

// startsWith: the same conditions, with text that was given without match only as the beginning.
func (s *source) startsWith(wanted []keywordCondition, kws []keyword) (conds []string, args []any, longer bool) {
	for i, w := range wanted {
		if w.keyword == "" {
			conds, args = append(conds, "i.itemname LIKE ?"), append(args, titleLike(w.value))
			continue
		}
		mode := w.match
		if mode == "" && w.to == "" && kws[i].isText() && len([]rune(w.value)) > 2 && strings.ContainsFunc(w.value, unicode.IsLetter) {
			mode, longer = "prefix", true
		}
		cond, a, err := kws[i].between(s.schema(), w.value, w.to, mode)
		if err != nil {
			return nil, nil, false
		}
		conds, args = append(conds, cond), append(args, a...)
	}
	return conds, args, longer
}

func titleLike(v string) string { return "%" + wildcards.Replace(likeEscape.Replace(v)) + "%" }

// sums: the sum of the amounts (currency, floating point) the found documents have in these keywords.
func (s *source) sums(conds []string, args []any, show []keyword) (result, error) {
	out := result{cols: []string{"keyword", "sum", "values"}}
	for _, k := range show {
		if k.datatype != 3 && k.datatype != 5 { // 11 can mix currencies
			continue
		}
		places, err := k.places(s.schema())
		if err != nil {
			return out, err
		}
		var parts []string
		for _, p := range once(s.schema(), places, k) {
			parts = append(parts, fmt.Sprintf("SELECT %s AS itemnum, %s AS amount FROM %s", p.item, p.value, p.from))
		}
		r, err := s.run(fmt.Sprintf(`SELECT SUM(a.amount) AS total, COUNT(a.amount) AS n FROM (%[2]s) a WHERE a.itemnum IN (
 SELECT i.itemnum FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum WHERE i.status = 0 AND %[3]s)`,
			s.schema(), strings.Join(parts, " UNION ALL "), strings.Join(s.own(conds), " AND ")), args, 1)
		if err != nil {
			return out, err
		}
		if len(r.rows) > 0 && len(r.rows[0]) > 1 && toInt(r.rows[0][1]) > 0 {
			out.rows = append(out.rows, []any{k.name, r.rows[0][0], r.rows[0][1]})
		}
	}
	return out, nil
}

// perValue: how many of the found documents have which value of a keyword, and the sum of the first
// amount among show; largest first.
func (s *source) perValue(conds []string, args []any, per keyword, show []keyword) (result, string, error) {
	places, err := per.places(s.schema())
	if err != nil {
		return result{}, "", err
	}
	const found = " IN (SELECT itemnum FROM docs)"
	var vals, amounts []string
	for _, p := range places {
		vals = append(vals, fmt.Sprintf("SELECT DISTINCT %s AS itemnum, %s AS val FROM %s WHERE %s%s", p.item, per.asText(p.shown), p.from, p.item, found))
	}
	amount := ""
	for _, k := range show {
		if amount != "" || (k.datatype != 3 && k.datatype != 5) {
			continue
		}
		list, err := k.places(s.schema())
		if err != nil {
			return result{}, "", err
		}
		amount = k.name
		for _, p := range once(s.schema(), list, k) {
			amounts = append(amounts, fmt.Sprintf("SELECT %s AS itemnum, %s AS amount FROM %s WHERE %s%s", p.item, p.value, p.from, p.item, found))
		}
	}
	sum, join, order := "", "", "documents"
	if amount != "" {
		sum, order = ", SUM(a.amount) AS total", "total"
		join = "\nLEFT JOIN (SELECT itemnum, SUM(amount) AS amount FROM (" + strings.Join(amounts, " UNION ALL ") + ") x GROUP BY itemnum) a ON a.itemnum = v.itemnum"
	}
	max := s.c.Grenzen.Zeilen
	r, err := s.run(fmt.Sprintf(`WITH docs AS (SELECT i.itemnum FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum WHERE i.status = 0 AND %[2]s)
SELECT TOP (%[3]d) v.val AS value, COUNT(*) AS documents%[4]s
FROM (%[5]s) v%[6]s
GROUP BY v.val ORDER BY %[7]s DESC`, s.schema(), strings.Join(s.own(conds), " AND "), max+1, sum, strings.Join(vals, " UNION "), join, order), args, max)
	return r, amount, err
}

// ---- document lists -----------------------------------------------------------------------------

// Columns only a program needs.
var docNumbers = []string{"doctype_number", "stored_by_number", "group_number"}

// docList: which documents, in which order, with which keywords as columns.
type docList struct {
	conds []string
	args  []any
	max   int
	skip  int
	sort  string // newest (default), oldest, stored
	show  []keyword
}

func (s *source) documents(d docList) (result, error) {
	if _, ok := docSorts[d.sort]; !ok {
		return result{}, refused{"sort is newest, oldest or stored."}
	}
	r, err := s.run(qDocumentPage(s.schema(), s.own(d.conds), d.max, d.sort, d.skip), d.args, d.max)
	if err != nil || len(d.show) == 0 || len(r.rows) == 0 {
		return r, err
	}
	at := map[int64]int{}
	var ids []int64
	for i, row := range r.rows {
		n := toInt(r.get(row, "itemnum"))
		at[n], ids = i, append(ids, n)
	}
	for _, k := range d.show {
		places, err := k.places(s.schema())
		if err != nil {
			return r, err
		}
		r.cols = append(r.cols, k.name)
		found := make([][]string, len(r.rows))
		for _, p := range places {
			for start := 0; start < len(ids); start += 500 {
				vals, err := s.run(fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s", p.item, k.asText(p.shown), p.from,
					inList(p.item, ids[start:min(start+500, len(ids))])), nil, 20000)
				if err != nil {
					return r, err
				}
				for _, v := range vals.rows {
					if i, ok := at[toInt(v[0])]; ok && v[1] != nil {
						if t := cell(v[1], 400); t != "" && !slices.Contains(found[i], t) { // a table and a group may both have it
							found[i] = append(found[i], t)
						}
					}
				}
			}
		}
		for i := range r.rows {
			r.rows[i] = append(r.rows[i], strings.Join(found[i], "; "))
		}
	}
	return r, nil
}

// own: the conditions on documents i with those of the caller's rights.
func (s *source) own(conds []string) []string {
	out := append([]string{}, conds...)
	if c := s.may.docs("i.itemtypenum"); c != "" {
		out = append(out, c)
	}
	return out
}

func (s *source) overview(conds []string, args []any) (result, error) {
	return s.run(qOverview(s.schema(), s.own(conds)), args, s.c.Grenzen.ZeilenMax)
}

func (s *source) customerWorkflows(conds []string, args []any, max int) (result, error) {
	return s.run(qCustomerWorkflows(s.schema(), s.own(conds), and(s.may.flows("w.lcnum"), s.layout().documentsOnly("w")), max), args, max)
}

// emptyNote: what an empty list of a customer means – no document at all, only inactive ones, or
// active ones the request left out (document type, period, no workflow). "" when the count fails:
// the list itself was answered. The plugin knows these sentences (INH_OUR_NOTE in src/inhalte.js).
func (s *source) emptyNote(cond string, args []any) string {
	r, err := s.run(fmt.Sprintf(`SELECT CASE WHEN i.status = 0 THEN 1 ELSE 0 END AS active, COUNT(*) AS documents
FROM %[1]s.itemdata i WHERE %[2]s GROUP BY CASE WHEN i.status = 0 THEN 1 ELSE 0 END`, s.schema(), cond+and(s.may.docs("i.itemtypenum"))), args, 2)
	if err != nil {
		return ""
	}
	var active, inactive int64
	for _, row := range r.rows {
		if len(row) < 2 {
			return ""
		}
		if toInt(row[0]) == 1 {
			active = toInt(row[1])
		} else {
			inactive = toInt(row[1])
		}
	}
	switch {
	case active > 0:
		return fmt.Sprintf("Note: this customer number has %d active documents, none of them matches this request.", active)
	case s.may.limited: // it does not say whether there are others
		return "Note: this user may see no documents for this customer number."
	case inactive > 0:
		return fmt.Sprintf("Note: this customer number has no active documents, only %d inactive ones (deleted or in a purge queue).", inactive)
	}
	return "Note: OnBase holds no documents for this customer number."
}

// ---- one document -------------------------------------------------------------------------------

// document: its row; missing when there is none.
func (s *source) document(itemnum int64) (result, []any, error) {
	r, err := s.run(fmt.Sprintf(`SELECT i.itemnum, RTRIM(i.itemname) AS title, RTRIM(d.itemtypename) AS doctype, i.itemtypenum AS doctype_number,
 RTRIM(g.itemtypegroupname) AS doctype_group, i.itemdate AS document_date, i.datestored AS stored, RTRIM(u.username) AS stored_by,
 i.status, i.maxdocrev AS revision, i.usernum AS stored_by_number
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
LEFT JOIN %[1]s.itemtypegroup g ON g.itemtypegroupnum = i.itemtypegroupnum
LEFT JOIN %[1]s.useraccount u ON u.usernum = i.usernum
WHERE i.itemnum = ?%[2]s`, s.schema(), and(s.may.docs("i.itemtypenum"))), []any{itemnum}, 1)
	if err != nil {
		return r, nil, err
	}
	if len(r.rows) == 0 {
		return r, nil, noDocument(itemnum)
	}
	return r, r.rows[0], nil
}

// allowed: with limited rights a document's parts are read only after the document itself was found.
func (s *source) allowed(itemnum int64) error {
	if !s.may.limited {
		return nil
	}
	_, _, err := s.document(itemnum)
	return err
}

type keywordValue struct {
	keyword
	value string
}

// documentKeywords: a document's keyword values in the order of its document type.
func (s *source) documentKeywords(itemnum, doctype int64) ([]keywordValue, error) {
	r, err := s.run(fmt.Sprintf(`SELECT x.keytypenum, RTRIM(k.keytype), k.datatype FROM %[1]s.itemtypexkeyword x
JOIN %[1]s.keytypetable k ON k.keytypenum = x.keytypenum WHERE x.itemtypenum = ? ORDER BY x.seqnum, x.keytypenum`, s.schema()), []any{doctype}, 500)
	if err != nil {
		return nil, err
	}
	l := s.layout()
	var order []keyword
	seen := map[int64]bool{}
	var parts []string
	var args []any
	for _, row := range r.rows {
		k := keyword{num: toInt(row[0]), name: cell(row[1], 200), datatype: toInt(row[2])}
		if seen[k.num] {
			continue
		}
		own := []string{fmt.Sprintf("keyitem%d", k.num)}
		if k.dual() {
			own = []string{fmt.Sprintf("keyxitem%d", k.num), fmt.Sprintf("keytable%d", k.num)}
		}
		ok := true
		for _, t := range own {
			ok = ok && l.has(t)
		}
		places, err := k.places(s.schema()) // groups come with documentGroups
		if !ok || err != nil {
			continue
		}
		p := places[0]
		seen[k.num] = true
		order = append(order, k)
		parts = append(parts, fmt.Sprintf("SELECT %d AS kt, %s AS v FROM %s WHERE %s = ?", k.num, k.asText(p.shown), p.from, p.item))
		args = append(args, itemnum)
	}
	values := map[int64][]string{}
	for start := 0; start < len(parts); start += 40 { // a few dozen keywords per query
		end := min(start+40, len(parts))
		vr, err := s.run(strings.Join(parts[start:end], "\nUNION ALL\n"), args[start:end], 10000)
		if err != nil {
			return nil, err
		}
		for _, row := range vr.rows {
			if v := cell(row[1], 400); v != "" && v != "NULL" {
				values[toInt(row[0])] = append(values[toInt(row[0])], v)
			}
		}
	}
	var out []keywordValue
	for _, k := range order {
		for _, v := range values[k.num] {
			out = append(out, keywordValue{k, v})
		}
	}
	return out, nil
}

// files: the files of one revision of a document.
func (s *source) files(itemnum, rev int64, max int) (result, error) {
	return s.run(fmt.Sprintf(`SELECT p.itempagenum AS page, RTRIM(ft.filetypestr) AS file_type, RTRIM(ft.extension) AS extension,
 p.filesize AS bytes, p.numberpages AS pages, p.numbernotes AS notes, RTRIM(dg.diskgroupname) AS disk_group, p.filetypenum AS file_type_number
FROM %[1]s.itemdatapage p JOIN %[1]s.itemdata i ON i.itemnum = p.itemnum AND %[2]s
LEFT JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
LEFT JOIN %[1]s.diskgroup dg ON dg.diskgroupnum = p.diskgroupnum
WHERE p.itemnum = ? ORDER BY p.itempagenum`, s.schema(), revision(rev)), []any{itemnum}, max)
}

// revisions: the revisions of a document that have files.
func (s *source) revisions(itemnum int64) (result, error) {
	return s.run(fmt.Sprintf(`SELECT p.docrevnum AS revision, COUNT(*) AS files FROM %s.itemdatapage p WHERE p.itemnum = ?
GROUP BY p.docrevnum ORDER BY p.docrevnum`, s.schema()), []any{itemnum}, s.c.Grenzen.ZeilenMax)
}

// ---- workflow -----------------------------------------------------------------------------------

func (s *source) workflows(f listFilter, counts bool) (result, error) {
	cond, args := f.where("l.lcnum", "l.lifecyclename")
	return s.run(qWorkflows(s.schema(), cond+and(s.may.flows("l.lcnum")), and(s.may.docsOf(s.schema(), "w.itemnum"), s.layout().documentsOnly("w")), counts), args, s.c.Grenzen.ZeilenMax)
}

func (s *source) queues(f listFilter, workflows listFilter) (result, error) {
	cond, args := f.where("s.statenum", "s.statename")
	wc, wargs := workflows.where("l.lcnum", "l.lifecyclename")
	return s.run(fmt.Sprintf(`SELECT s.statenum AS number, RTRIM(s.statename) AS queue, l.lcnum AS workflow_number, RTRIM(l.lifecyclename) AS workflow, x.seqnum AS sequence
FROM %[1]s.lcxstate x JOIN %[1]s.lcstate s ON s.statenum = x.statenum JOIN %[1]s.lifecycle l ON l.lcnum = x.lcnum
WHERE 1 = 1%[2]s ORDER BY l.lifecyclename, x.seqnum, s.statename`, s.schema(), cond+wc+and(s.may.flows("l.lcnum"))), append(args, wargs...), s.c.Grenzen.ZeilenMax)
}

func (s *source) resolveWorkflows(ref string) ([]workflow, error) {
	wf, err := resolveWorkflows(s.ctx, s.q, s.c, ref, s.may)
	var r refused
	if errors.As(err, &r) && ref != "" {
		if all, e := s.workflows(listFilter{}, false); e == nil && len(all.rows) > 0 {
			return nil, refused{fmt.Sprintf("No workflow %q. There are: %s.", ref, listNames(all.column("workflow")))}
		}
	}
	return wf, err
}

func (s *source) workflowStatus(wf []workflow, since time.Time) (result, error) {
	in, a := nums(wf)
	return s.run(qWorkflowStatus(s.schema(), in, and(s.may.docsOf(s.schema(), "w.itemnum"), s.layout().documentsOnly("w"))), append([]any{since, since, since}, a...), s.c.Grenzen.ZeilenMax)
}

// ownDocs: also only documents, no other things Workflow moves.
func (s *source) ownDocs(conds []string) []string {
	out := s.own(conds)
	if c := s.layout().documentsOnly("w"); c != "" {
		out = append(out, c)
	}
	return out
}

func (s *source) queueDocuments(wf []workflow, conds []string, args []any, max int) (result, error) {
	in, a := nums(wf)
	return s.run(qQueue(s.schema(), in, s.ownDocs(conds), max), append(a, args...), max)
}

func (s *source) history(itemnum int64) (result, error) {
	return s.run(qHistory(s.schema(), and(s.may.flows("w.lcnum"), s.layout().documentsOnly("w"))), []any{itemnum}, s.c.Grenzen.ZeilenMax)
}

func (s *source) current(itemnum int64) (result, error) {
	q, args := qCurrent(s.schema(), and(s.may.flows("x.lcnum"))), []any{itemnum}
	if s.layout().workitemlc {
		q, args = q+qCurrentUnity(s.schema(), and(s.may.flows("x.lcnum"))), append(args, itemnum)
	}
	return s.run(q, args, 50)
}

func (s *source) actions(itemnum int64, max int) (result, error) {
	return s.run(qActions(s.schema(), and(s.may.flows("t.lcnum")), max), []any{itemnum}, max)
}

// ---- values for programs ------------------------------------------------------------------------

func idText(v any) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(toInt(v), 10)
}
