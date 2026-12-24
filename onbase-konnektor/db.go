package main

// Queries on OnBase's database (SQL Server, schema hsi). Each call opens a connection with the
// caller's login and reads only (ApplicationIntent=ReadOnly; the login should have db_datareader and
// nothing more). The fixed tools pass values as ODBC parameters; only onbase_query takes SQL text.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const sqlMax = 8000

var (
	leading = regexp.MustCompile(`(?i)^\s*(SELECT|WITH)\b`)
	// what a read-only SELECT never needs: writing, running code, reaching other servers, and
	// OnBase's stored passwords (useraccount.userpassword, itemtypegroup.dmauserpassword …)
	forbidden = regexp.MustCompile(`(?i)\b(INSERT|UPDATE|DELETE|MERGE|DROP|ALTER|CREATE|TRUNCATE|GRANT|REVOKE|DENY|EXEC|EXECUTE|INTO|OPENQUERY|OPENROWSET|OPENDATASOURCE|OPENXML|BULK|SHUTDOWN|DBCC|BACKUP|RESTORE|WAITFOR|xp_\w+|sp_\w+)\b|password|connectstring`)
)

// The tables that hold passwords (as hashes) hand them out with a star, where the word »password«
// never appears in the text: there the columns must be named. COUNT(*) is no star of columns.
var (
	secretTables = regexp.MustCompile(`(?i)\b(useraccount|itemtypegroup|keywordset|lifecycle)\b`)
	countStar    = regexp.MustCompile(`(?i)\bCOUNT(_BIG)?\s*\(\s*\*\s*\)`)
	starColumns  = regexp.MustCompile(`(?i)(\b(SELECT|ALL|DISTINCT|PERCENT|TIES)\s*|,\s*|\.\s*|\bTOP\s*\(?\s*\d+\s*\)?\s*)\*`)
	// server.database.schema.table: another SQL Server through a linked server
	otherServer   = regexp.MustCompile(`(?:\[[^\]]+\]|"[^"]+"|[\w$#@]+)\s*\.\s*(?:\[[^\]]*\]|"[^"]*"|[\w$#@]*)\s*\.\s*(?:\[[^\]]*\]|"[^"]*"|[\w$#@]*)\s*\.\s*(?:\[[^\]]+\]|"[^"]+"|[\w$#@]+)`)
	stringLiteral = regexp.MustCompile(`'(?:[^']|'')*'`)
)

// refused: a request the service does not run; the text is for the model.
type refused struct{ text string }

func (r refused) Error() string { return r.text }

var errLogin = errors.New("login refused")

// unreachable: the SQL Server did not answer; the text is for the model.
type unreachable struct{ text string }

func (u unreachable) Error() string { return u.text }

// sqlError: the SQL Server refused a query; the text goes to the model, which fixes it.
type sqlError struct{ text string }

func (s sqlError) Error() string { return s.text }

func odbcValue(v string) string { return "{" + strings.ReplaceAll(v, "}", "}}") + "}" }

func connString(c *config, user, password string) string {
	s := c.SQL
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	parts := []string{
		"DRIVER=" + odbcValue(s.Treiber), "SERVER=" + odbcValue(fmt.Sprintf("%s,%d", s.Server, s.Port)),
		"DATABASE=" + odbcValue(s.Datenbank), "Encrypt=" + yes(*s.Verschluesseln),
		"TrustServerCertificate=" + yes(s.ZertVertrauen), "ApplicationIntent=ReadOnly", "APP={Brain OnBase-Konnektor}",
	}
	if s.Anmeldung == "windows" {
		parts = append(parts, "Trusted_Connection=yes")
	} else {
		parts = append(parts, "UID="+odbcValue(user), "PWD="+odbcValue(password))
	}
	return strings.Join(parts, ";") + ";"
}

// querier: one connection with one login (tests give their own).
type querier interface {
	query(ctx context.Context, q string, args []any, max int) (cols []string, rows [][]any, more bool, err error)
	close()
}

type opener func(ctx context.Context, c *config, user, password string) (querier, error)

type odbcConn struct{ db *sql.DB }

func openODBC(ctx context.Context, c *config, user, password string) (querier, error) {
	db, err := sql.Open("odbc", connString(c, user, password))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// the driver's connect does not stop on a context: wait for it at most the login timeout
	done := make(chan error, 1)
	go func() { done <- db.Ping() }()
	select {
	case err = <-done:
	case <-time.After(time.Duration(c.SQL.AnmeldeTimeout) * time.Second):
		go func() { <-done; db.Close() }()
		return nil, unreachable{"The SQL Server for OnBase does not answer. Try again later; if it persists, tell the user to inform IT."}
	case <-ctx.Done():
		go func() { <-done; db.Close() }()
		return nil, ctx.Err()
	}
	if err != nil {
		db.Close()
		text := err.Error()
		if strings.Contains(text, "28000") || strings.Contains(text, "Login failed") || strings.Contains(text, "Anmeldung") {
			return nil, errLogin
		}
		if strings.Contains(text, "IM002") { // the driver manager does not know the driver's name
			return nil, unreachable{"The connector is not set up completely (ODBC driver »" + c.SQL.Treiber + "« missing on its server). Tell the user to inform IT."}
		}
		return nil, unreachable{"The SQL Server for OnBase could not be reached (" + shortDiag(text) + "). Try again later; if it persists, tell the user to inform IT."}
	}
	return &odbcConn{db}, nil
}

func (o *odbcConn) close() { o.db.Close() }

func (o *odbcConn) query(ctx context.Context, q string, args []any, max int) ([]string, [][]any, bool, error) {
	rows, err := o.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, false, sqlError{sqlMessage(err)}
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, false, sqlError{sqlMessage(err)}
	}
	var out [][]any
	more := false
	for rows.Next() {
		if len(out) == max {
			more = true
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, false, sqlError{sqlMessage(err)}
		}
		out = append(out, vals)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, sqlError{sqlMessage(err)}
	}
	return cols, out, more, nil
}

var vendorTags = regexp.MustCompile(`\[(Microsoft|ODBC Driver[^\]]*|SQL Server|ODBC SQL Server Driver)\]`)

func sqlMessage(err error) string {
	text := strings.Join(strings.Fields(vendorTags.ReplaceAllString(err.Error(), "")), " ")
	if len(text) > 1500 {
		text = text[:1500] + "…"
	}
	return "OnBase's database refused the query: " + text
}

func shortDiag(text string) string {
	text = strings.Join(strings.Fields(vendorTags.ReplaceAllString(text, "")), " ")
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}

// readOnly: one T-SQL SELECT (or WITH … SELECT) for onbase_query.
func readOnly(v any) (string, error) {
	s := strings.TrimSpace(fmt.Sprint(nz(v)))
	s = strings.TrimSpace(strings.TrimRight(s, "; \t\r\n"))
	switch {
	case !leading.MatchString(s):
		return "", refused{"Only SELECT (or WITH … SELECT) is allowed: OnBase is read-only here."}
	case strings.Contains(s, ";"):
		return "", refused{"One statement only, without ';'."}
	case strings.Contains(s, "--") || strings.Contains(s, "/*"):
		return "", refused{"No comments (-- or /* */) in the query."}
	case len(s) > sqlMax:
		return "", refused{fmt.Sprintf("The query is longer than %d characters. Split it into several queries.", sqlMax)}
	}
	if m := forbidden.FindString(s); m != "" {
		return "", refused{fmt.Sprintf("%q is not allowed here: only plain SELECTs, no SELECT … INTO, no procedures, nothing about passwords.", m)}
	}
	bare := stringLiteral.ReplaceAllString(s, "''")
	if secretTables.MatchString(bare) && starColumns.MatchString(countStar.ReplaceAllString(bare, "")) {
		return "", refused{"useraccount, itemtypegroup, keywordset and lifecycle only with named columns, without *: they also hold passwords, which are never read. Name the columns you need (onbase_columns lists them)."}
	}
	if otherServer.MatchString(bare) {
		return "", refused{"Only OnBase's own database: no names with four parts (another server)."}
	}
	return s, nil
}

// secretColumn: a result column that is a password all the same is not handed out.
func secretColumn(cols []string) bool {
	for _, c := range cols {
		if c = strings.ToLower(c); strings.Contains(c, "password") || c == "connectstring" {
			return true
		}
	}
	return false
}

func nz(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// ---- the answer the model reads -----------------------------------------------------------------

func cell(v any, width int) string {
	var s string
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		if utf8.Valid(x) {
			s = strings.TrimRight(string(x), " ")
		} else if text, ok := cp1252(x); ok {
			// SQL Server hands CHAR/VARCHAR as Windows-1252 bytes
			s = strings.TrimRight(text, " ")
		} else {
			n := min(len(x), 32)
			s = fmt.Sprintf("0x%x", x[:n])
			if len(x) > n {
				s += "…"
			}
		}
	case string:
		s = strings.TrimRight(x, " ") // OnBase's nchar fields come padded with blanks
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
		if math.Abs(x) >= 1e15 {
			s = "≈" + s
		}
	case float32:
		s = strconv.FormatFloat(float64(x), 'f', -1, 32)
	case time.Time:
		switch {
		case x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0:
			s = x.Format("2006-01-02")
		case x.Year() <= 1 && x.Month() == 1 && x.Day() == 1:
			s = x.Format("15:04:05")
		default:
			s = x.Format("2006-01-02 15:04:05")
		}
	default:
		s = fmt.Sprint(x)
	}
	s = strings.NewReplacer("\r", "", "\n", " ", "\t", " ").Replace(s)
	if r := []rune(s); len(r) > width {
		s = string(r[:width-1]) + "…"
	}
	return s
}

// table: tab-separated header and rows, and a line with the count – compact for the model.
func table(cols []string, rows [][]any, more bool, width int) string {
	if len(cols) == 0 {
		return "No result set."
	}
	var b strings.Builder
	b.WriteString(strings.Join(cols, "\t"))
	for _, r := range rows {
		b.WriteByte('\n')
		for i, v := range r {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(cell(v, width))
		}
	}
	plural := "s"
	if len(rows) == 1 {
		plural = ""
	}
	fmt.Fprintf(&b, "\n(%d row%s", len(rows), plural)
	if more {
		b.WriteString(", more rows exist: narrow the query or raise the limit")
	}
	b.WriteString(")")
	return b.String()
}

// The characters 0x80–0x9F of Windows-1252 (0 = not defined there); 0xA0–0xFF are Latin-1.
var cp1252High = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// cp1252: bytes as Windows-1252 text; false for what is no text (control characters, undefined bytes).
func cp1252(b []byte) (string, bool) {
	var out strings.Builder
	out.Grow(len(b))
	for _, c := range b {
		switch {
		case c == '\t' || c == '\n' || c == '\r':
			out.WriteByte(c)
		case c < 0x20 || c == 0x7F:
			return "", false
		case c < 0x80:
			out.WriteByte(c)
		case c < 0xA0:
			r := cp1252High[c-0x80]
			if r == 0 {
				return "", false
			}
			out.WriteRune(r)
		default:
			out.WriteRune(rune(c))
		}
	}
	return out.String(), true
}
