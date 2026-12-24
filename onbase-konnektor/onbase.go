package main

// OnBase's own tables (schema hsi): documents (itemdata), document types (doctype), keyword types
// (keytypetable) and their values – one table per keyword type: keyitem<n> (single table, column by
// data type) or keyxitem<n> + keytable<n> (dual table, data type 2) – and the files (itemdatapage,
// physicalplatter, filetype). Values go to the SQL Server as parameters; table names are built only
// from keyword numbers the database itself returned.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

type keyword struct {
	num      int64
	name     string
	datatype int64
	// set by layout.placed: the keyword type groups that hold its values, and whether only they do
	groups     []groupTable
	onlyGroups bool
}

func (k keyword) isText() bool { return k.datatype == 2 || k.datatype == 10 || k.datatype > 11 }

// dual: values in keytable<n>, documents in keyxitem<n> (2; 12 the same with upper and lower case kept).
func (k keyword) dual() bool { return k.datatype == 2 || k.datatype == 12 }

// valueColumn: the column of keyitem<n> for a data type ("" for dual table or unknown).
func valueColumn(datatype int64) string {
	switch datatype {
	case 1:
		return "keyvaluebig"
	case 3, 11:
		return "keyvaluecurr"
	case 4:
		return "keyvaluedate"
	case 5:
		return "keyvaluefloat"
	case 6:
		return "keyvaluesmall"
	case 9:
		return "keyvaluetod"
	case 10, 13:
		return "keyvaluechar"
	}
	return ""
}

var datatypeNames = map[int64]string{1: "number (20)", 2: "text (dual table)", 3: "currency", 4: "date", 5: "float",
	6: "number (9)", 9: "date and time", 10: "text", 11: "currency (specific)", 12: "text (dual table)", 13: "text"}

// source: FROM part and value expression of a keyword's values; item is the column with itemnum.
func (k keyword) source(schema string) (from, item, value string, err error) {
	if k.dual() {
		return fmt.Sprintf("%[1]s.keyxitem%[2]d kx JOIN %[1]s.keytable%[2]d kt ON kt.keywordnum = kx.keywordnum", schema, k.num),
			"kx.itemnum", "kt.keyvaluechar", nil
	}
	col := valueColumn(k.datatype)
	if col == "" {
		return "", "", "", refused{fmt.Sprintf("Keyword %q has data type %d, which this connector cannot read.", k.name, k.datatype)}
	}
	return fmt.Sprintf("%s.keyitem%d kv", schema, k.num), "kv.itemnum", "kv." + col, nil
}

// asText: the value as nvarchar, for listing a document's keywords.
func (k keyword) asText(value string) string {
	switch k.datatype {
	case 4:
		return "CONVERT(nvarchar(30), " + value + ", 23)"
	case 9:
		return "CONVERT(nvarchar(30), " + value + ", 120)"
	}
	return "RTRIM(CONVERT(nvarchar(400), " + value + "))"
}

var digits = regexp.MustCompile(`^\d+$`)

// resolveKeyword: a keyword type by number or by its name (case ignored); a near miss lists candidates.
func resolveKeyword(ctx context.Context, q querier, c *config, ref string) (keyword, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return keyword{}, refused{"Name the keyword (its name as in onbase_keywords, or its number)."}
	}
	s := c.SQL.Schema
	var rows [][]any
	var err error
	if digits.MatchString(ref) {
		n, _ := strconv.ParseInt(ref, 10, 64)
		_, rows, _, err = q.query(ctx, "SELECT keytypenum, RTRIM(keytype), datatype FROM "+s+".keytypetable WHERE keytypenum = ?", []any{n}, 1)
	} else {
		_, rows, _, err = q.query(ctx, "SELECT keytypenum, RTRIM(keytype), datatype FROM "+s+".keytypetable WHERE UPPER(RTRIM(keytype)) = UPPER(?)", []any{ref}, 1)
	}
	if err != nil {
		return keyword{}, err
	}
	if len(rows) == 1 {
		return keyword{num: toInt(rows[0][0]), name: cell(rows[0][1], 200), datatype: toInt(rows[0][2])}, nil
	}
	_, cand, _, err := q.query(ctx, "SELECT TOP 10 RTRIM(keytype) FROM "+s+".keytypetable WHERE keytype LIKE ? ORDER BY keytype", []any{likeAny(ref)}, 10)
	if err != nil {
		return keyword{}, err
	}
	names := []string{}
	for _, r := range cand {
		names = append(names, "»"+cell(r[0], 200)+"«")
	}
	if len(names) == 0 {
		return keyword{}, refused{fmt.Sprintf("No keyword %q. Look it up with onbase_keywords.", ref)}
	}
	return keyword{}, refused{fmt.Sprintf("No keyword exactly %q. Similar: %s.", ref, strings.Join(names, ", "))}
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

var likeEscape = strings.NewReplacer("[", "[[]", "%", "[%]", "_", "[_]")

func likeAny(v string) string { return "%" + likeEscape.Replace(v) + "%" }

func parseDay(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	for _, f := range []string{"2006-01-02", "02.01.2006", "2.1.2006"} {
		if t, err := time.Parse(f, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, refused{fmt.Sprintf("%q is no date: write YYYY-MM-DD or DD.MM.YYYY.", v)}
}

// compare: the operators besides equality, for numbers, dates and text.
var compare = map[string]string{"lt": "<", "at_most": "<=", "gt": ">", "at_least": ">="}

// parseMoment: a day or a date with time; the first moment and the one after the last.
func parseMoment(v string) (time.Time, time.Time, error) {
	if t, err := time.Parse("2006-01-02T15:04:05", strings.TrimSpace(v)); err == nil {
		return t, t.Add(time.Second), nil
	}
	t, err := parseDay(v)
	return t, t.AddDate(0, 0, 1), err
}

var thousands = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+$`)

// parseAmount reads 1234.56 and the German ways to write it: 1.234,56, 4.000 (money: four thousand), 5000 €.
func parseAmount(v string, money bool) (float64, error) {
	v = strings.NewReplacer(" ", "", "\u00a0", "", "€", "", "EUR", "", "Euro", "", "'", "").Replace(v)
	dot, comma := strings.LastIndex(v, "."), strings.LastIndex(v, ",")
	switch {
	case comma > dot: // 1.234,56
		v = strings.Replace(strings.ReplaceAll(v, ".", ""), ",", ".", 1)
	case comma >= 0: // 1,234.56
		v = strings.ReplaceAll(v, ",", "")
	case money && thousands.MatchString(v):
		v = strings.ReplaceAll(v, ".", "")
	}
	return strconv.ParseFloat(v, 64)
}

var wildcards = strings.NewReplacer("*", "%", "?", "_")

// match: the condition on a keyword's value expression, by its data type. mode: exact (default) or a
// comparison (lt, at_most, gt, at_least); for text also prefix, contains and pattern (* any characters, ? one).
func (k keyword) match(value, mode, expr string) (string, []any, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil, refused{"Give the value to look for."}
	}
	op := compare[mode]
	if op == "" {
		op = "="
		if !k.isText() && mode != "" && mode != "exact" && mode != "pattern" {
			return "", nil, refused{fmt.Sprintf("Keyword %q holds no text: match is exact, at_least or at_most.", k.name)}
		}
	}
	switch k.datatype {
	case 2, 10, 12, 13:
		if k.datatype > 10 { // the searched column holds capitals, another one the text as written
			value = strings.ToUpper(value)
		}
		switch mode {
		case "", "exact", "lt", "at_most", "gt", "at_least":
			return expr + " " + op + " ?", []any{value}, nil
		case "contains":
			return expr + " LIKE ?", []any{likeAny(value)}, nil
		case "prefix":
			return expr + " LIKE ?", []any{likeEscape.Replace(value) + "%"}, nil
		case "pattern":
			if !strings.ContainsAny(value, "*?") {
				return expr + " = ?", []any{value}, nil
			}
			return expr + " LIKE ?", []any{wildcards.Replace(likeEscape.Replace(value))}, nil
		}
		return "", nil, refused{"match is exact, prefix, contains, pattern, at_least or at_most."}
	case 1, 6:
		n, err := strconv.ParseInt(strings.ReplaceAll(value, ".", ""), 10, 64)
		if err != nil {
			return "", nil, refused{fmt.Sprintf("Keyword %q holds whole numbers; %q is none.", k.name, value)}
		}
		return expr + " " + op + " ?", []any{n}, nil
	case 3, 5, 11:
		f, err := parseAmount(value, k.datatype != 5)
		if err != nil {
			return "", nil, refused{fmt.Sprintf("Keyword %q holds numbers; %q is none.", k.name, value)}
		}
		return expr + " " + op + " ?", []any{f}, nil
	case 4, 9:
		first, next, err := parseMoment(value)
		if err != nil {
			return "", nil, err
		}
		switch mode {
		case "lt":
			return expr + " < ?", []any{first}, nil
		case "at_least":
			return expr + " >= ?", []any{first}, nil
		case "at_most":
			return expr + " < ?", []any{next}, nil
		case "gt":
			return expr + " >= ?", []any{next}, nil
		}
		return expr + " >= ? AND " + expr + " < ?", []any{first, next}, nil
	}
	return "", nil, refused{fmt.Sprintf("Keyword %q has data type %d, which this connector cannot search.", k.name, k.datatype)}
}

// exists: EXISTS (…) for documents i whose keyword k matches, in any table that holds its values.
func (k keyword) exists(schema, value, mode string) (string, []any, error) {
	return k.between(schema, value, "", mode)
}

// between: with to, one and the same value from value up to and including to.
func (k keyword) between(schema, value, to, mode string) (string, []any, error) {
	places, err := k.places(schema)
	if err != nil {
		return "", nil, err
	}
	var parts []string
	var args []any
	for _, p := range places {
		if to != "" {
			if mode != "" && mode != "exact" && mode != "at_least" {
				return "", nil, refused{"value_to gives a range: leave match out."}
			}
			mode = "at_least"
		}
		cond, a, err := k.match(value, mode, p.value)
		if err != nil {
			return "", nil, err
		}
		if to != "" {
			end, b, err := k.match(to, "at_most", p.value)
			if err != nil {
				return "", nil, err
			}
			cond, a = cond+" AND "+end, append(a, b...)
		}
		parts, args = append(parts, fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s = i.itemnum AND %s)", p.from, p.item, cond)), append(args, a...)
	}
	if len(parts) == 1 {
		return parts[0], args, nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// docFilter: the common filters of a document list (document type, document date from/to).
type docFilter struct {
	doctype, from, to string
	types, groups     []int64 // REST: document types or groups by number
}

func (f docFilter) where() ([]string, []any, error) {
	var conds []string
	var args []any
	if len(f.types) > 0 {
		conds = append(conds, inList("i.itemtypenum", f.types))
	}
	if len(f.groups) > 0 {
		conds = append(conds, inList("d.itemtypegroupnum", f.groups))
	}
	if d := strings.TrimSpace(f.doctype); d != "" {
		if digits.MatchString(d) {
			n, _ := strconv.ParseInt(d, 10, 64)
			conds, args = append(conds, "d.itemtypenum = ?"), append(args, n)
		} else {
			conds, args = append(conds, "d.itemtypename LIKE ?"), append(args, likeAny(d))
		}
	}
	if v := strings.TrimSpace(f.from); v != "" {
		t, err := parseDay(v)
		if err != nil {
			return nil, nil, err
		}
		conds, args = append(conds, "i.itemdate >= ?"), append(args, t)
	}
	if v := strings.TrimSpace(f.to); v != "" {
		t, err := parseDay(v)
		if err != nil {
			return nil, nil, err
		}
		conds, args = append(conds, "i.itemdate < ?"), append(args, t.AddDate(0, 0, 1))
	}
	return conds, args, nil
}

// qDocuments: active documents (status 0) matching conds, newest document date first.
func qDocuments(schema string, conds []string, n int) string {
	return qDocumentPage(schema, conds, n, "", 0)
}

var docSorts = map[string]string{"": "i.itemdate DESC, i.itemnum DESC", "newest": "i.itemdate DESC, i.itemnum DESC",
	"oldest": "i.itemdate, i.itemnum", "stored": "i.datestored DESC, i.itemnum DESC"}

// qDocumentPage: the same in another order, without the first skip documents.
func qDocumentPage(schema string, conds []string, n int, sort string, skip int) string {
	top, page := fmt.Sprintf("TOP (%d) ", n+1), ""
	if skip > 0 {
		top, page = "", fmt.Sprintf(" OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", skip, n+1)
	}
	return fmt.Sprintf(`SELECT %[3]si.itemnum AS itemnum, RTRIM(d.itemtypename) AS doctype, RTRIM(i.itemname) AS title,
 i.itemdate AS document_date, i.datestored AS stored, RTRIM(f.filetypestr) AS file_type,
 i.itemtypenum AS doctype_number, i.usernum AS stored_by_number, i.itemtypegroupnum AS group_number
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
OUTER APPLY (SELECT TOP 1 ft.filetypestr FROM %[1]s.itemdatapage p JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
  WHERE p.itemnum = i.itemnum AND p.docrevnum = i.maxdocrev ORDER BY p.itempagenum) f
WHERE i.status = 0 AND %[2]s
ORDER BY %[4]s%[5]s`, schema, strings.Join(conds, " AND "), top, docSorts[sort], page)
}

// qOverview: per document type the number of documents and the newest document date.
func qOverview(schema string, conds []string) string {
	return fmt.Sprintf(`SELECT RTRIM(d.itemtypename) AS doctype, COUNT(*) AS documents, MAX(i.itemdate) AS newest, MIN(i.itemdate) AS oldest
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
WHERE i.status = 0 AND %[2]s
GROUP BY d.itemtypename ORDER BY documents DESC`, schema, strings.Join(conds, " AND "))
}

// customer: the documents of a customer – any of the configured keywords holds the number.
func (s *source) customer(number string) (string, []any, error) {
	if len(s.c.OnBase.KundenKeywords) == 0 {
		return "", nil, refused{"The connector has no customer-number keyword configured (onbase.kunden_keywords). Use onbase_search with the keyword that holds the customer number, and tell the user to ask IT to configure it."}
	}
	var parts []string
	var args []any
	for _, ref := range s.c.OnBase.KundenKeywords {
		k, err := s.keyword(ref)
		if err != nil {
			return "", nil, fmt.Errorf("Einstellungen: onbase.kunden_keywords %q: %w", ref, err)
		}
		cond, a, err := k.exists(s.schema(), number, "exact")
		if err != nil {
			return "", nil, err
		}
		parts, args = append(parts, cond), append(args, a...)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// ---- one document -------------------------------------------------------------------------------

// keywordLines: a document's keywords with their values, one per line; its groups for what else to say.
func keywordLines(s *source, itemnum, doctype int64) (string, []keywordGroup, error) {
	w := s.c.Grenzen.ZellenBreite
	var b strings.Builder
	values, err := s.documentKeywords(itemnum, doctype)
	if err != nil {
		return "", nil, err
	}
	groups, err := s.documentGroups(itemnum)
	if err != nil {
		return "", nil, err
	}
	b.WriteString("Keywords (keyword\tvalue)\n")
	written := map[string]bool{} // a table of its own and a group may both have a value
	for _, v := range values {
		written[v.name+"\t"+v.value] = true
		fmt.Fprintf(&b, "%s\t%s\n", v.name, cell(v.value, w))
	}
	n := len(values)
	for _, g := range groups {
		for _, row := range g.rows {
			for i, v := range row {
				if !g.multi && v != "" && !written[g.keywords[i].name+"\t"+v] {
					fmt.Fprintf(&b, "%s\t%s\n", g.keywords[i].name, cell(v, w))
					n++
				}
			}
		}
	}
	if n == 0 {
		b.WriteString("(none)\n")
	}
	return b.String(), groups, nil
}

func statusText(status int64) string {
	switch status {
	case 1:
		return "waits for indexing"
	case 16:
		return "deleted"
	}
	return "deleted or in a purge queue"
}

func documentDetails(s *source, itemnum int64) (string, error) {
	w := s.c.Grenzen.ZellenBreite
	doc, row, err := s.document(itemnum)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Document\n")
	for i, col := range doc.cols {
		if col != "stored_by_number" {
			fmt.Fprintf(&b, "%s\t%s\n", col, cell(row[i], w))
		}
	}
	if st := toInt(doc.get(row, "status")); st != 0 {
		fmt.Fprintf(&b, "Note\tstatus %d: the document is not active (%s)\n", st, statusText(st))
	}
	lines, groups, err := keywordLines(s, itemnum, toInt(doc.get(row, "doctype_number")))
	if err != nil {
		return "", err
	}
	b.WriteString("\n" + lines)
	for _, g := range groups {
		if g.multi {
			r := result{}
			for _, k := range g.keywords {
				r.cols = append(r.cols, k.name)
			}
			for _, row := range g.rows {
				vals := make([]any, len(row))
				for i, v := range row {
					vals[i] = v
				}
				r.rows = append(r.rows, vals)
			}
			fmt.Fprintf(&b, "\nKeyword group %s (each line belongs together)\n%s\n", g.name, r.text(w))
		}
	}
	files, err := s.files(itemnum, latest, 50)
	if err != nil {
		return "", err
	}
	b.WriteString("\nFiles\n")
	b.WriteString(files.without("file_type_number").text(w))
	if s.c.OnBase.InhalteLesen {
		b.WriteString("\nWhat it says: onbase_document_file fetches the document.")
	}
	if rev := toInt(doc.get(row, "revision")); rev > 0 {
		fmt.Fprintf(&b, "\nThis is revision %d; older ones: 0 to %d.", rev, rev-1)
	}
	return b.String(), nil
}

// ---- a document's files -------------------------------------------------------------------------

// readFile: at most max+1 bytes, so more than max means there is more. An error in the middle is one:
// half a file must never pass for a whole one.
var readFile = func(path string, max int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(max)+1))
}

// latest: a document's newest revision; the others have numbers from 0.
const latest = int64(-1)

func revision(rev int64) string {
	if rev == latest {
		return "p.docrevnum = i.maxdocrev"
	}
	return fmt.Sprintf("p.docrevnum = %d", rev)
}

// storedFile: where a file lies and what OnBase says it is.
type storedFile struct {
	path, ext, mime string
	compress        int64
	shared          bool       // other documents lie in the same file
	dummy           *dummyFrom // set: never read, a made-up file comes instead
}

// storedFiles: the files of one revision, in the order of the pages. kind: a file type's number, "default"
// the first file's; "" all pages – or, when a page is there in several formats, the first format.
func (s *source) storedFiles(itemnum, rev int64, kind string) ([]storedFile, error) {
	if !s.c.OnBase.InhalteLesen {
		return nil, errNoContent
	}
	if err := s.allowed(itemnum); err != nil {
		return nil, err
	}
	r, err := s.run(fmt.Sprintf(`SELECT RTRIM(pp.lastuseddrive) AS drive, RTRIM(p.filepath) AS path, LOWER(RTRIM(ft.extension)) AS extension,
 LOWER(RTRIM(ft.mimetype)) AS mimetype, p.compressfile AS compress, p.itempagenum AS page, p.filetypenum AS file_type_number,
 CASE WHEN EXISTS (SELECT 1 FROM %[1]s.itemdatapage o WHERE o.diskgroupnum = p.diskgroupnum AND o.logicalplatternum = p.logicalplatternum
  AND o.filepath = p.filepath AND o.itemnum <> p.itemnum) THEN 1 ELSE 0 END AS shared
FROM %[1]s.itemdatapage p JOIN %[1]s.itemdata i ON i.itemnum = p.itemnum AND %[2]s
LEFT JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
OUTER APPLY (SELECT TOP 1 x.lastuseddrive FROM %[1]s.physicalplatter x WHERE x.diskgroupnum = p.diskgroupnum
  AND x.logicalplatternum = p.logicalplatternum ORDER BY x.disksearchorder, x.physicalplatternum) pp
WHERE p.itemnum = ? ORDER BY p.itempagenum, p.filetypenum`, s.schema(), revision(rev)), []any{itemnum}, 10000)
	if err != nil {
		return nil, err
	}
	if len(r.rows) == 0 {
		return nil, missing{fmt.Sprintf("Document %d has no such file.", itemnum)}
	}
	first := idText(r.get(r.rows[0], "file_type_number"))
	if kind == "default" {
		kind = first
	}
	if kind == "" {
		pages := map[int64]bool{}
		for _, row := range r.rows {
			n := toInt(r.get(row, "page"))
			if pages[n] {
				kind = first
			}
			pages[n] = true
		}
	}
	dummy := s.c.OnBase.FileAccess == accessDummy
	var out []storedFile
	for _, row := range r.rows {
		if kind != "" && idText(r.get(row, "file_type_number")) != kind {
			continue
		}
		drive, rel := str(r.get(row, "drive")), str(r.get(row, "path"))
		if drive == "" || rel == "" { // e.g. a virtual e-form
			return nil, refused{"OnBase does not say where this file is stored. Tell the user to open the document in OnBase." + final}
		}
		out = append(out, storedFile{path: filepath.Clean(strings.TrimRight(drive, `\/`) + `\` + strings.TrimLeft(rel, `\/`)),
			ext: str(r.get(row, "extension")), mime: str(r.get(row, "mimetype")), compress: toInt(r.get(row, "compress")), shared: toInt(r.get(row, "shared")) != 0})
		if dummy {
			out[len(out)-1].dummy = &dummyFrom{itemnum: itemnum, rev: rev, n: len(out), rel: oneLine(rel)}
		}
	}
	if dummy {
		for _, f := range out {
			f.dummy.of = len(out)
			if s.log != nil { // the whole path only here, on the server: for checking it by hand
				s.log.Printf("dummy: Dokument %d, Datei %d von %d: %s (%s), Typ %q, compressfile %d, mit anderen Dokumenten geteilt %v",
					itemnum, f.dummy.n, len(out), oneLine(f.path), pathKind(f.path), f.ext, f.compress, f.shared)
			}
		}
	}
	if len(out) == 0 {
		return nil, missing{fmt.Sprintf("Document %d has no such file.", itemnum)}
	}
	return out, nil
}

var errNoContent = refused{"This connector does not read document files (onbase.file-access is off): only metadata and keywords. Tell the user to open the document in OnBase."}

// final: without it models went on searching for the text in titles and keywords (up to 16 calls, 24.12.2026).
const final = " That is the answer: do not look for its text elsewhere."

// whole: the file's bytes and its ending, found from the content.
func (f storedFile) whole(max int) (data []byte, ext string, err error) {
	if f.shared { // a print run: OnBase cuts the document out of it, the file itself holds other customers' too
		return nil, "", refused{"The file on OnBase's storage holds several documents together, so the connector does not hand it out. Tell the user to open the document in OnBase." + final}
	}
	if f.dummy != nil {
		if data, ext = f.dummyFile(); len(data) > max {
			return nil, "", f.errLarge(max)
		}
		return data, ext, nil
	}
	data, err = readFile(f.path, max)
	if err != nil {
		return nil, "", unreachable{"The connector cannot read the file from OnBase's storage (" + fileDiag(err) + "). Tell the user to inform IT (the service needs read rights on the disk group share)." + final}
	}
	if len(data) > max {
		return nil, "", f.errLarge(max)
	}
	if ext = sniff(data, f.ext); ext != "" {
		return data, ext, nil
	}
	if f.compress != 0 || len(data) == 0 || !plainExt.MatchString(f.ext) || fileKinds[f.ext] != "" { // it should be known and is not
		return nil, "", errPacked{f.compress}
	}
	return data, f.ext, nil // a format of its own
}

type errTooLarge struct{ max int }

func (e errTooLarge) Error() string {
	return fmt.Sprintf("The file is larger than the connector hands out (%d MB). Tell the user to open the document in OnBase."+final, e.max>>20)
}

func (f storedFile) errLarge(max int) error { return errTooLarge{max} }

// errPacked: OnBase may keep a file compressed or encrypted on its disk group (compressfile ≠ 0).
type errPacked struct{ compress int64 }

func (e errPacked) Error() string {
	return fmt.Sprintf("The file is not readable on OnBase's storage (compressed or encrypted, compressfile %d). Tell the user to open the document in OnBase."+final, e.compress)
}

// fileDiag: what went wrong, without the path (a share of the bank).
func fileDiag(err error) string {
	var p *os.PathError
	if errors.As(err, &p) {
		err = p.Err
	}
	return shortDiag(err.Error())
}

// looksLikeText: at most one in fifty characters a control character.
func looksLikeText(s string) bool {
	n, bad := 0, 0
	for _, r := range s {
		n++
		if r == utf8.RuneError || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') {
			bad++
		}
	}
	return n == 0 || bad*50 <= n
}

// decode: UTF-8 or UTF-16 (with BOM) or else Windows-1252.
func decode(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}):
		return string(b[3:])
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}), bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		be := b[0] == 0xfe
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if be {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			} else {
				u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
			}
		}
		return string(utf16.Decode(u))
	case utf8.Valid(b):
		return string(b)
	}
	var out strings.Builder
	for _, c := range b {
		switch {
		case c >= 0x80 && c < 0xA0 && cp1252High[c-0x80] != 0:
			out.WriteRune(cp1252High[c-0x80])
		default:
			out.WriteRune(rune(c))
		}
	}
	return out.String()
}
