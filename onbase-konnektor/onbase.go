package main

// OnBase's own tables (schema hsi): documents (itemdata), document types (doctype), keyword types
// (keytypetable) and their values – one table per keyword type: keyitem<n> (single table, column by
// data type) or keyxitem<n> + keytable<n> (dual table, data type 2) – and the files (itemdatapage,
// physicalplatter, filetype). Values go to the SQL Server as parameters; table names are built only
// from keyword numbers the database itself returned.

import (
	"bytes"
	"context"
	"fmt"
	"html"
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
}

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
	case 10, 12, 13:
		return "keyvaluechar"
	}
	return ""
}

var datatypeNames = map[int64]string{1: "number (9)", 2: "text (dual table)", 3: "currency", 4: "date", 5: "float",
	6: "number (20)", 9: "date and time", 10: "text", 11: "currency (specific)", 12: "text", 13: "text"}

// source: FROM part and value expression of a keyword's values; item is the column with itemnum.
func (k keyword) source(schema string) (from, item, value string, err error) {
	if k.datatype == 2 {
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

// match: the condition on a keyword's value expression, by its data type.
func (k keyword) match(value, mode, expr string) (string, []any, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil, refused{"Give the value to look for."}
	}
	switch k.datatype {
	case 2, 10, 12, 13:
		switch mode {
		case "", "exact":
			return expr + " = ?", []any{value}, nil
		case "contains":
			return expr + " LIKE ?", []any{likeAny(value)}, nil
		case "prefix":
			return expr + " LIKE ?", []any{likeEscape.Replace(value) + "%"}, nil
		}
		return "", nil, refused{"match is exact, prefix or contains."}
	case 1, 6:
		n, err := strconv.ParseInt(strings.ReplaceAll(value, ".", ""), 10, 64)
		if err != nil {
			return "", nil, refused{fmt.Sprintf("Keyword %q holds whole numbers; %q is none.", k.name, value)}
		}
		return expr + " = ?", []any{n}, nil
	case 3, 5, 11:
		f, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
		if err != nil {
			return "", nil, refused{fmt.Sprintf("Keyword %q holds numbers; %q is none.", k.name, value)}
		}
		return expr + " = ?", []any{f}, nil
	case 4, 9:
		d, err := parseDay(value)
		if err != nil {
			return "", nil, err
		}
		return expr + " >= ? AND " + expr + " < ?", []any{d, d.AddDate(0, 0, 1)}, nil
	}
	return "", nil, refused{fmt.Sprintf("Keyword %q has data type %d, which this connector cannot search.", k.name, k.datatype)}
}

// exists: EXISTS (…) for documents i whose keyword k matches.
func (k keyword) exists(schema, value, mode string) (string, []any, error) {
	from, item, expr, err := k.source(schema)
	if err != nil {
		return "", nil, err
	}
	cond, args, err := k.match(value, mode, expr)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s = i.itemnum AND %s)", from, item, cond), args, nil
}

// docFilter: the common filters of a document list (document type, document date from/to).
type docFilter struct {
	doctype, from, to string
}

func (f docFilter) where() ([]string, []any, error) {
	var conds []string
	var args []any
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
	return fmt.Sprintf(`SELECT TOP (%[3]d) i.itemnum AS itemnum, RTRIM(d.itemtypename) AS doctype, RTRIM(i.itemname) AS title,
 i.itemdate AS document_date, i.datestored AS stored, RTRIM(f.filetypestr) AS file_type
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
OUTER APPLY (SELECT TOP 1 ft.filetypestr FROM %[1]s.itemdatapage p JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
  WHERE p.itemnum = i.itemnum AND p.docrevnum = i.maxdocrev ORDER BY p.itempagenum) f
WHERE i.status = 0 AND %[2]s
ORDER BY i.itemdate DESC, i.itemnum DESC`, schema, strings.Join(conds, " AND "), n+1)
}

// qOverview: per document type the number of documents and the newest document date.
func qOverview(schema string, conds []string) string {
	return fmt.Sprintf(`SELECT RTRIM(d.itemtypename) AS doctype, COUNT(*) AS documents, MAX(i.itemdate) AS newest, MIN(i.itemdate) AS oldest
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
WHERE i.status = 0 AND %[2]s
GROUP BY d.itemtypename ORDER BY documents DESC`, schema, strings.Join(conds, " AND "))
}

// customerCondition: the documents of a customer – any of the configured keywords holds the number.
func customerCondition(ctx context.Context, q querier, c *config, number string) (string, []any, error) {
	if len(c.OnBase.KundenKeywords) == 0 {
		return "", nil, refused{"The connector has no customer-number keyword configured (onbase.kunden_keywords). Use onbase_search with the keyword that holds the customer number, and tell the user to ask IT to configure it."}
	}
	var parts []string
	var args []any
	for _, ref := range c.OnBase.KundenKeywords {
		k, err := resolveKeyword(ctx, q, c, ref)
		if err != nil {
			return "", nil, fmt.Errorf("Einstellungen: onbase.kunden_keywords %q: %w", ref, err)
		}
		cond, a, err := k.exists(c.SQL.Schema, number, "exact")
		if err != nil {
			return "", nil, err
		}
		parts, args = append(parts, cond), append(args, a...)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// emptyNote: what an empty list of a customer means – no document at all, only inactive ones, or
// active ones the request left out (document type, period, no workflow). "" when the count fails:
// the list itself was answered. The plugin knows these sentences (INH_OUR_NOTE in src/inhalte.js).
func emptyNote(ctx context.Context, q querier, schema, cond string, args []any) string {
	_, rows, _, err := q.query(ctx, fmt.Sprintf(`SELECT CASE WHEN i.status = 0 THEN 1 ELSE 0 END AS active, COUNT(*) AS documents
FROM %[1]s.itemdata i WHERE %[2]s GROUP BY CASE WHEN i.status = 0 THEN 1 ELSE 0 END`, schema, cond), args, 2)
	if err != nil {
		return ""
	}
	var active, inactive int64
	for _, r := range rows {
		if len(r) < 2 {
			return ""
		}
		if toInt(r[0]) == 1 {
			active = toInt(r[1])
		} else {
			inactive = toInt(r[1])
		}
	}
	switch {
	case active > 0:
		return fmt.Sprintf("Note: this customer number has %d active documents, none of them matches this request.", active)
	case inactive > 0:
		return fmt.Sprintf("Note: this customer number has no active documents, only %d inactive ones (deleted or in a purge queue).", inactive)
	}
	return "Note: OnBase holds no documents for this customer number."
}

// ---- one document -------------------------------------------------------------------------------

func documentDetails(ctx context.Context, q querier, c *config, itemnum int64) (string, error) {
	s, w := c.SQL.Schema, c.Grenzen.ZellenBreite
	cols, rows, _, err := q.query(ctx, fmt.Sprintf(`SELECT i.itemnum, RTRIM(i.itemname) AS title, RTRIM(d.itemtypename) AS doctype, i.itemtypenum AS doctype_number,
 RTRIM(g.itemtypegroupname) AS doctype_group, i.itemdate AS document_date, i.datestored AS stored, RTRIM(u.username) AS stored_by,
 i.status, i.maxdocrev AS revision
FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
LEFT JOIN %[1]s.itemtypegroup g ON g.itemtypegroupnum = i.itemtypegroupnum
LEFT JOIN %[1]s.useraccount u ON u.usernum = i.usernum
WHERE i.itemnum = ?`, s), []any{itemnum}, 1)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", refused{fmt.Sprintf("No document %d.", itemnum)}
	}
	var b strings.Builder
	b.WriteString("Document\n")
	for i, col := range cols {
		fmt.Fprintf(&b, "%s\t%s\n", col, cell(rows[0][i], w))
	}
	if st := toInt(rows[0][8]); st != 0 {
		fmt.Fprintf(&b, "Note\tstatus %d: the document is not active (deleted or in a purge queue)\n", st)
	}
	doctype := toInt(rows[0][3])

	// the keywords of its document type, in their order
	_, kws, _, err := q.query(ctx, fmt.Sprintf(`SELECT x.keytypenum, RTRIM(k.keytype), k.datatype FROM %[1]s.itemtypexkeyword x
JOIN %[1]s.keytypetable k ON k.keytypenum = x.keytypenum WHERE x.itemtypenum = ? ORDER BY x.seqnum, x.keytypenum`, s), []any{doctype}, 500)
	if err != nil {
		return "", err
	}
	_, tabs, _, err := q.query(ctx, `SELECT name FROM sys.tables WHERE schema_id = SCHEMA_ID(?) AND (name LIKE 'keyitem%' OR name LIKE 'keyxitem%' OR name LIKE 'keytable%')`, []any{s}, 100000)
	if err != nil {
		return "", err
	}
	have := map[string]bool{}
	for _, t := range tabs {
		have[strings.ToLower(cell(t[0], 200))] = true
	}
	names := map[int64]string{}
	var order []int64
	var parts []string
	var args []any
	for _, r := range kws {
		k := keyword{num: toInt(r[0]), name: cell(r[1], 200), datatype: toInt(r[2])}
		need := []string{fmt.Sprintf("keyitem%d", k.num)}
		if k.datatype == 2 {
			need = []string{fmt.Sprintf("keyxitem%d", k.num), fmt.Sprintf("keytable%d", k.num)}
		}
		ok := true
		for _, t := range need {
			ok = ok && have[t]
		}
		from, item, value, err := k.source(s)
		if !ok || err != nil {
			continue
		}
		if _, seen := names[k.num]; !seen {
			order = append(order, k.num)
		}
		names[k.num] = k.name
		parts = append(parts, fmt.Sprintf("SELECT %d AS kt, %s AS v FROM %s WHERE %s = ?", k.num, k.asText(value), from, item))
		args = append(args, itemnum)
	}
	values := map[int64][]string{}
	for start := 0; start < len(parts); start += 40 { // a few dozen keywords per query
		end := min(start+40, len(parts))
		_, vr, _, err := q.query(ctx, strings.Join(parts[start:end], "\nUNION ALL\n"), args[start:end], 10000)
		if err != nil {
			return "", err
		}
		for _, r := range vr {
			if v := cell(r[1], w); v != "" && v != "NULL" {
				values[toInt(r[0])] = append(values[toInt(r[0])], v)
			}
		}
	}
	b.WriteString("\nKeywords (keyword\tvalue)\n")
	n := 0
	for _, kt := range order {
		for _, v := range values[kt] {
			fmt.Fprintf(&b, "%s\t%s\n", names[kt], v)
			n++
		}
	}
	if n == 0 {
		b.WriteString("(none)\n")
	}

	// the files of the newest revision
	cols, rows, more, err := q.query(ctx, fmt.Sprintf(`SELECT p.itempagenum AS page, RTRIM(ft.filetypestr) AS file_type, RTRIM(ft.extension) AS extension,
 p.filesize AS bytes, p.numberpages AS pages, RTRIM(dg.diskgroupname) AS disk_group
FROM %[1]s.itemdatapage p JOIN %[1]s.itemdata i ON i.itemnum = p.itemnum AND p.docrevnum = i.maxdocrev
LEFT JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
LEFT JOIN %[1]s.diskgroup dg ON dg.diskgroupnum = p.diskgroupnum
WHERE p.itemnum = ? ORDER BY p.itempagenum`, s), []any{itemnum}, 50)
	if err != nil {
		return "", err
	}
	b.WriteString("\nFiles\n")
	b.WriteString(table(cols, rows, more, w))
	if c.OnBase.InhalteLesen {
		b.WriteString("\nText of a file: onbase_document_text with itemnum and page.")
	}
	return b.String(), nil
}

// ---- a document's text --------------------------------------------------------------------------

var readFile = func(path string, max int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, max+1)
	n, err := f.Read(buf)
	for err == nil && n < len(buf) {
		var m int
		m, err = f.Read(buf[n:])
		n += m
	}
	return buf[:n], nil
}

var textTypes = map[string]bool{"txt": true, "xml": true, "htm": true, "html": true, "csv": true, "json": true, "log": true, "rtf": true, "eml": true}

var (
	tags   = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>|<[^>]+>`)
	spaces = regexp.MustCompile(`[ \t\r\f\v]+`)
	blank  = regexp.MustCompile(`\n\s*\n+`)
)

func documentText(ctx context.Context, q querier, c *config, itemnum, page int64, raw bool) (string, error) {
	if !c.OnBase.InhalteLesen {
		return "", refused{"This connector does not read document files (onbase.inhalte_lesen is off): only metadata and keywords. Tell the user to open the document in OnBase."}
	}
	s := c.SQL.Schema
	_, rows, _, err := q.query(ctx, fmt.Sprintf(`SELECT RTRIM(pp.lastuseddrive), RTRIM(p.filepath), LOWER(RTRIM(ft.extension)), LOWER(RTRIM(ft.mimetype)),
 RTRIM(ft.filetypestr), p.compressfile, p.filesize
FROM %[1]s.itemdatapage p JOIN %[1]s.itemdata i ON i.itemnum = p.itemnum AND p.docrevnum = i.maxdocrev
LEFT JOIN %[1]s.filetype ft ON ft.filetypenum = p.filetypenum
OUTER APPLY (SELECT TOP 1 x.lastuseddrive FROM %[1]s.physicalplatter x WHERE x.diskgroupnum = p.diskgroupnum
  AND x.logicalplatternum = p.logicalplatternum ORDER BY x.disksearchorder, x.physicalplatternum) pp
WHERE p.itemnum = ? AND p.itempagenum = ?`, s), []any{itemnum, page}, 1)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", refused{fmt.Sprintf("Document %d has no file with page %d (onbase_document lists its files).", itemnum, page)}
	}
	r := rows[0]
	drive, rel, ext, mime, kind := cell(r[0], 1000), cell(r[1], 1000), cell(r[2], 50), cell(r[3], 100), cell(r[4], 100)
	if drive == "NULL" || rel == "NULL" {
		return "", refused{"OnBase does not say where this file is stored."}
	}
	isText := textTypes[ext] || strings.HasPrefix(mime, "text/") || strings.Contains(mime, "xml") || strings.Contains(strings.ToLower(kind), "form") || strings.Contains(strings.ToLower(kind), "html")
	if !isText {
		return "", refused{fmt.Sprintf("The file is %s (%s, %s bytes): this connector reads only text files (txt, xml, html, Unity Forms …). Tell the user to open the document in OnBase.", kind, ext, cell(r[6], 30))}
	}
	path := strings.TrimRight(drive, `\/`) + `\` + strings.TrimLeft(rel, `\/`)
	data, err := readFile(filepath.Clean(path), c.OnBase.InhaltMax)
	if err != nil {
		return "", unreachable{"The connector cannot read the file from OnBase's storage (" + shortDiag(err.Error()) + "). Tell the user to inform IT (the service needs read rights on the disk group share)."}
	}
	cut := len(data) > c.OnBase.InhaltMax
	if cut {
		data = data[:c.OnBase.InhaltMax]
	}
	text := decode(data)
	if !looksLikeText(text) {
		// compressfile ≠ 0: OnBase may keep the file compressed or encrypted on its disk group
		return "", refused{fmt.Sprintf("The file is not plain text on OnBase's storage (compressed or encrypted, compressfile %d). Tell the user to open the document in OnBase.", toInt(r[5]))}
	}
	if !raw && (ext != "txt" && ext != "csv" && ext != "json" && ext != "log") {
		text = tags.ReplaceAllString(text, " ")
		text = html.UnescapeString(text)
		text = spaces.ReplaceAllString(text, " ")
		text = blank.ReplaceAllString(text, "\n\n")
	}
	text = strings.TrimSpace(text)
	if rs := []rune(text); len(rs) > c.Grenzen.TextMax {
		text, cut = string(rs[:c.Grenzen.TextMax]), true
	}
	if cut {
		text += "\n(… the text goes on; only the beginning is shown)"
	}
	return fmt.Sprintf("Document %d, page %d (%s)\n\n%s", itemnum, page, kind, text), nil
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
