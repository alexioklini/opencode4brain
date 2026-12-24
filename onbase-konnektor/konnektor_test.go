package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testConfig(t *testing.T, change func(m map[string]any)) *config {
	t.Helper()
	var m map[string]any
	json.Unmarshal(exampleConfig, &m)
	if o, ok := m["onbase"].(map[string]any); ok && o["freie_abfragen"] == false {
		o["freie_abfragen"] = true // most tests need all tools; TestFreeQueriesAreOff has the default
	}
	if change != nil {
		change(m)
	}
	data, _ := json.Marshal(m)
	c, err := parseConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConfig(t *testing.T) {
	c := testConfig(t, nil)
	if c.SQL.Anmeldung != "sql" || !*c.SQL.Verschluesseln || c.SQL.Schema != "hsi" || c.Grenzen.Zeilen != 200 || c.Dienst.Port != 8791 ||
		c.OnBase.InhalteLesen || len(c.OnBase.KundenKeywords) != 1 {
		t.Fatalf("%+v", c)
	}
	bad := map[string]string{
		`{"sql": {"server": "s"}}`: "datenbank",
		`{"sql": {"server": "s", "datenbank": "OnBase", "schema": "hsi;--"}}`:                "schema",
		`{"sql": {"server": "s", "datenbank": "OnBase", "anmeldung": "windows"}}`:            "router",
		`{"sql": {"server": "s", "datenbank": "OnBase", "anmeldung": "kerberos"}}`:           "anmeldung",
		`{"sql": {"server": "s", "datenbank": "OnBase"}, "dienst": {"tls_schluessel": "a"}}`: "gemeinsam",
		`{"sql": {"server": "s", "datenbank": "OnBase", "passwort": "x"}}`:                   "unknown field",
	}
	for in, want := range bad {
		if _, err := parseConfig([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := parseConfig([]byte(" \n")); err == nil || !strings.Contains(err.Error(), "leer") {
		t.Error("empty file:", err)
	}
}

func TestConnString(t *testing.T) {
	c := testConfig(t, nil)
	s := connString(c, "anna", "p;w}d")
	for _, want := range []string{"DRIVER={ODBC Driver 18 for SQL Server}", "SERVER={sqlserver.bank.local,1433}", "DATABASE={OnBase}",
		"UID={anna}", "PWD={p;w}}d}", "ApplicationIntent=ReadOnly", "Encrypt=yes"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q not in %s", want, s)
		}
	}
}

func TestReadOnly(t *testing.T) {
	for _, s := range []string{
		"DELETE FROM hsi.itemdata", "SELECT 1; DELETE FROM hsi.itemdata", "update hsi.itemdata set status=1",
		"SELECT * INTO #x FROM hsi.itemdata", "SELECT userpassword FROM hsi.useraccount", "SELECT 1 -- x",
		"SELECT * FROM OPENROWSET('a', 'b', 'c')", "WITH a AS (SELECT 1 AS x) SELECT * FROM a /* */",
		"SELECT name FROM sys.objects WHERE 1 = 1 EXEC xp_cmdshell 'dir'", strings.Repeat("SELECT ", 2000),
	} {
		if _, err := readOnly(s); err == nil {
			t.Errorf("accepted %q", s[:min(len(s), 40)])
		}
	}
	for _, s := range []string{"SELECT TOP 5 itemnum, deleteusernum FROM hsi.itemdata;", " with a as (select 1 as x) select * from a "} {
		if q, err := readOnly(s); err != nil || strings.HasSuffix(q, ";") {
			t.Error(s, err)
		}
	}
}

func TestCells(t *testing.T) {
	d := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	cases := map[string]any{"NULL": nil, "ABC": "ABC   ", "-1234.56": -1234.56, "2026-11-30": d, "Müller": []byte("Müller  "),
		"Österreich": []byte("\xd6sterreich"), "7": int64(7)}
	for want, v := range cases {
		if got := cell(v, 200); got != want {
			t.Errorf("%v: %q, want %q", v, got, want)
		}
	}
	if out := table([]string{"A", "B"}, [][]any{{"1", nil}}, true, 50); out != "A\tB\n1\tNULL\n(1 row, more rows exist: narrow the query or raise the limit)" {
		t.Error(out)
	}
}

func TestKeywordConditions(t *testing.T) {
	text := keyword{num: 777, name: "Kundennummer", datatype: 10}
	cond, args, err := text.exists("hsi", "100001", "exact")
	if err != nil || cond != "EXISTS (SELECT 1 FROM hsi.keyitem777 kv WHERE kv.itemnum = i.itemnum AND kv.keyvaluechar = ?)" || args[0] != "100001" {
		t.Error(cond, args, err)
	}
	if _, args, _ := text.exists("hsi", "50%_[x]", "contains"); args[0] != "%50[%][_][[]x]%" {
		t.Error("like escape", args)
	}
	dual := keyword{num: 2, name: "Datei", datatype: 2}
	if cond, _, err := dual.exists("hsi", "a.pdf", ""); err != nil || !strings.Contains(cond, "hsi.keyxitem2 kx JOIN hsi.keytable2 kt") {
		t.Error(cond, err)
	}
	day := keyword{num: 14, name: "Datum", datatype: 4}
	cond, args, err = day.exists("hsi", "19.11.2026", "")
	if err != nil || !strings.Contains(cond, "kv.keyvaluedate >= ? AND kv.keyvaluedate < ?") || args[0].(time.Time).Day() != 19 || args[1].(time.Time).Day() != 20 {
		t.Error(cond, args, err)
	}
	num := keyword{num: 105, name: "Nr", datatype: 6}
	if _, _, err := num.exists("hsi", "abc", ""); err == nil {
		t.Error("text for a number keyword accepted")
	}
	if _, _, err := (keyword{num: 7, name: "X", datatype: 99}).exists("hsi", "1", ""); err == nil {
		t.Error("unknown data type accepted")
	}
}

func TestQueryBuilders(t *testing.T) {
	q := qDocuments("hsi", []string{"a = ?", "b = ?"}, 10)
	for _, want := range []string{"TOP (11)", "FROM hsi.itemdata i", "WHERE i.status = 0 AND a = ? AND b = ?", "p.docrevnum = i.maxdocrev"} {
		if !strings.Contains(q, want) {
			t.Errorf("%q not in qDocuments", want)
		}
	}
	for name, q := range map[string]string{"history": qHistory("hsi", ""), "queue": qQueue("hsi", "?", nil, 5), "status": qWorkflowStatus("hsi", "?, ?", ""),
		"customer": qCustomerWorkflows("hsi", []string{"x = ?"}, "", 5), "workflows": qWorkflows("hsi", "", "", true)} {
		if !strings.Contains(q, stillOpen) || strings.Contains(q, "%!") {
			t.Errorf("%s: %s", name, q)
		}
	}
	if f, _, err := (docFilter{doctype: "185", from: "2026-01-01", to: "31.12.2026"}).where(); err != nil || len(f) != 3 || f[0] != "d.itemtypenum = ?" {
		t.Error(f, err)
	}
	if _, _, err := (docFilter{from: "gestern"}).where(); err == nil {
		t.Error("bad date accepted")
	}
}

func TestDecode(t *testing.T) {
	if got := decode([]byte{0xff, 0xfe, 'A', 0, 0xe4, 0}); got != "Aä" {
		t.Errorf("utf-16: %q", got)
	}
	if got := decode([]byte("Gr\xfc\xdfe \x80")); got != "Grüße €" {
		t.Errorf("cp1252: %q", got)
	}
	if looksLikeText(string([]byte{0x1f, 0x8b, 0x08, 0, 0, 0, 0, 0, 1, 2, 3})) {
		t.Error("gzip taken for text")
	}
}

// ---- the service, with a database of its own ---------------------------------------------------

type fakeDB struct {
	user, password string
	asked          []string
	args           [][]any
	answer         func(q string, args []any) ([]string, [][]any)
	fail           error
	hang           bool // a query that never ends by itself
}

type fakeConn struct{ db *fakeDB }

func (f fakeConn) close() {}
func (f fakeConn) query(ctx context.Context, q string, args []any, max int) ([]string, [][]any, bool, error) {
	f.db.asked, f.db.args = append(f.db.asked, q), append(f.db.args, args)
	if f.db.hang {
		<-ctx.Done()
		return nil, nil, false, sqlError{ctx.Err().Error()}
	}
	if f.db.fail != nil {
		return nil, nil, false, f.db.fail
	}
	cols, rows := []string{"N"}, [][]any{{int64(1)}}
	if f.db.answer != nil {
		cols, rows = f.db.answer(q, args)
	}
	if max < len(rows) {
		return cols, rows[:max], true, nil
	}
	return cols, rows, false, nil
}

func (f *fakeDB) open(ctx context.Context, c *config, user, password string) (querier, error) {
	if c.SQL.Anmeldung == "sql" && (user != f.user || password != f.password) {
		return nil, errLogin
	}
	return fakeConn{f}, nil
}

type client struct {
	t   *testing.T
	url string
	hdr map[string]string
}

func (c client) call(method string, params any) map[string]any {
	c.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest("POST", c.url+"/mcp", bytes.NewReader(body))
	for k, v := range c.hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return map[string]any{"status": float64(resp.StatusCode)}
	}
	json.Unmarshal(data, &out)
	return out
}

func (c client) tool(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	out := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	res, _ := out["result"].(map[string]any)
	if res == nil {
		c.t.Fatalf("%v", out)
	}
	return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"] == true
}

func startService(t *testing.T, c *config, db *fakeDB) (*bytes.Buffer, string) {
	var logBuf bytes.Buffer
	s := newService(c, db.open, log.New(&logBuf, "", 0))
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	return &logBuf, srv.URL
}

// keywordDB answers the keyword lookup with the customer-number keyword and documents otherwise.
func keywordDB() *fakeDB {
	return &fakeDB{user: "anna", password: "Geheim-ä1", answer: func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "FROM hsi.keytypetable WHERE UPPER") {
			return []string{"keytypenum", "keytype", "datatype"}, [][]any{{int64(777), "Kundennummer", int64(10)}}
		}
		return []string{"itemnum", "doctype", "title"}, [][]any{{int64(900001), "Vertrag", "Check 1"}, {int64(900002), "Vertrag", "Check 2"}}
	}}
}

func TestServiceWithOwnLogin(t *testing.T) {
	db := keywordDB()
	logs, url := startService(t, testConfig(t, nil), db)
	anon := client{t, url, nil}
	if tools := anon.call("tools/list", nil)["result"].(map[string]any)["tools"].([]any); len(tools) != 15 {
		t.Fatalf("%d tools", len(tools))
	}
	if text, isErr := anon.tool("onbase_customer_documents", map[string]any{"customer": "100001"}); !isErr || text != noLogin {
		t.Error(text)
	}
	if text, isErr := anon.tool("onbase_guide", nil); isErr || !strings.Contains(text, "exittime") || len([]rune(text)) > 24000 {
		t.Error("guide without login", isErr, len([]rune(text)))
	}
	anna := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "Geheim-ä1"}}
	text, isErr := anna.tool("onbase_customer_documents", map[string]any{"customer": "100001", "doctype": "Vertrag", "limit": 1})
	if isErr || !strings.Contains(text, "900001") || !strings.Contains(text, "more rows exist") {
		t.Fatal(text)
	}
	last := db.asked[len(db.asked)-1]
	if !strings.Contains(last, "hsi.keyitem777") || !strings.Contains(last, "TOP (2)") || db.args[len(db.args)-1][0] != "100001" {
		t.Error(last, db.args[len(db.args)-1])
	}
	if strings.Contains(logs.String(), "Geheim") || !strings.Contains(logs.String(), "user=anna") {
		t.Error("log:", logs.String())
	}
	// checks without the database cost no login
	n := len(db.asked)
	for name, args := range map[string]map[string]any{"onbase_query": {"sql": "DROP TABLE hsi.itemdata"}, "onbase_document": {"itemnum": "x"},
		"onbase_customer_documents": {"customer": ""}, "onbase_columns": {"table": "a;b"}} {
		if _, isErr := anna.tool(name, args); !isErr {
			t.Error(name, "accepted")
		}
	}
	if len(db.asked) != n {
		t.Error("refused calls reached the database")
	}
	// without inhalte_lesen the tool does not exist
	if out := anna.call("tools/call", map[string]any{"name": "onbase_document_text", "arguments": map[string]any{"itemnum": 1}}); out["error"] == nil {
		t.Error("document text without inhalte_lesen", out)
	}
}

func TestWrongLoginLocksOut(t *testing.T) {
	db := keywordDB()
	_, url := startService(t, testConfig(t, nil), db)
	bad := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "falsch"}}
	for i := 0; i < 5; i++ {
		if text, _ := bad.tool("onbase_workflows", nil); text != badLogin {
			t.Fatal(i, text)
		}
	}
	if text, _ := bad.tool("onbase_workflows", nil); text != lockedOut {
		t.Error(text)
	}
}

func TestNoCustomerKeyword(t *testing.T) {
	db := keywordDB()
	_, url := startService(t, testConfig(t, func(m map[string]any) { m["onbase"].(map[string]any)["kunden_keywords"] = []any{} }), db)
	anna := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "Geheim-ä1"}}
	if text, isErr := anna.tool("onbase_customer_workflows", map[string]any{"customer": "1"}); !isErr || !strings.Contains(text, "kunden_keywords") {
		t.Error(text)
	}
}

func TestDocumentText(t *testing.T) {
	db := &fakeDB{user: "anna", password: "pw", answer: func(q string, args []any) ([]string, [][]any) {
		return []string{"drive", "path", "ext", "mime", "kind", "compress", "size"},
			[][]any{{`\\srv\share\DATA`, `\V1\2\3.xml`, "???", "", "Unity Form", int64(2), int64(40)}}
	}}
	c := testConfig(t, func(m map[string]any) { m["onbase"].(map[string]any)["inhalte_lesen"] = true })
	old := readFile
	defer func() { readFile = old }()
	var path string
	readFile = func(p string, max int) ([]byte, error) {
		path = p
		return []byte("<form><field name=\"PEP\">GO</field><b>Embargo &amp; Sanktionen</b></form>"), nil
	}
	_, url := startService(t, c, db)
	anna := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "pw"}}
	if tools := anna.call("tools/list", nil)["result"].(map[string]any)["tools"].([]any); len(tools) != 16 {
		t.Errorf("%d tools with inhalte_lesen", len(tools))
	}
	text, isErr := anna.tool("onbase_document_text", map[string]any{"itemnum": 900001})
	if isErr || !strings.Contains(text, "GO Embargo & Sanktionen") || strings.Contains(text, "<field") || !strings.HasSuffix(path, `3.xml`) {
		t.Error(text, path)
	}
	readFile = func(string, int) ([]byte, error) { return []byte{0x1f, 0x8b, 0x08, 0, 0, 0, 1, 2, 3, 4}, nil }
	if text, isErr := anna.tool("onbase_document_text", map[string]any{"itemnum": 900001}); !isErr || !strings.Contains(text, "not plain text on") {
		t.Error(text)
	}
}

func TestManifest(t *testing.T) {
	frag, err := manifestFragment(testConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(frag)
	for _, want := range []string{`"/mcp/servers/onbase/url"`, `"X-OnBase-Password":"{file:konnektor-zugang/onbase/ONBASE_PASSWORD}"`,
		`"/mcp/servers/onbase/codemode"`, `"connectors":{"onbase"`, `"kind":"secret"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s not in %s", want, data)
		}
	}
	if strings.Contains(strings.ToLower(string(data)), "tambas") {
		t.Error("TAMBAS in the OnBase manifest")
	}
}

// onbase_query reaches neither OnBase's password hashes (also not with a star, where the word never
// appears) nor another server.
func TestQueryKeepsPasswordsAndOtherServers(t *testing.T) {
	for _, q := range []string{
		"SELECT * FROM hsi.useraccount", "SELECT TOP 5 * FROM hsi.useraccount", "SELECT TOP (5) * FROM [hsi].[useraccount]", "SELECT u.* FROM hsi.UserAccount u",
		"SELECT DISTINCT * FROM hsi.useraccount", "SELECT username, * FROM hsi.useraccount", "WITH x(a,b) AS (SELECT * FROM hsi.useraccount) SELECT a FROM x",
		"SELECT i.itemnum, g.* FROM hsi.itemdata i JOIN hsi.itemtypegroup g ON g.itemtypegroupnum = i.itemtypegroupnum",
		"SELECT userpassword FROM hsi.useraccount", "SELECT name FROM anderer.db.dbo.tabelle", "SELECT 1 FROM [srv].[db]..[t]",
	} {
		if _, err := readOnly(q); err == nil {
			t.Errorf("taken: %s", q)
		}
	}
	for _, q := range []string{
		"SELECT COUNT(*) FROM hsi.useraccount", "SELECT username FROM hsi.useraccount WHERE usernum = 1", "SELECT * FROM hsi.itemdata", "SELECT TOP 5 i.* FROM hsi.itemdata i",
		"SELECT u.username, COUNT( * ) AS n FROM hsi.itemdata i JOIN hsi.useraccount u ON u.usernum = i.usernum GROUP BY u.username",
		"SELECT itemnum FROM OnBase.hsi.itemdata WHERE itemname = 'a.b.c.d'", "SELECT usernum * 2 AS x FROM hsi.useraccount", "SELECT 1.5 AS a",
	} {
		if _, err := readOnly(q); err != nil {
			t.Errorf("refused: %s: %v", q, err)
		}
	}
	if !secretColumn([]string{"a", "UserPassword"}) || secretColumn([]string{"username"}) {
		t.Error("secretColumn")
	}
}

// One call never holds the SQL Server longer than the settings say (sql.abfrage_timeout was read but
// applied to nothing until 23.12.2026).
func TestCallHasATimeLimit(t *testing.T) {
	if got := callLimit(testConfig(t, nil)); got != 135*time.Second {
		t.Errorf("limit %s", got)
	}
	was := callLimit
	callLimit = func(*config) time.Duration { return 50 * time.Millisecond }
	defer func() { callLimit = was }()
	db := &fakeDB{user: "anna", password: "Geheim-ä1", hang: true}
	_, url := startService(t, testConfig(t, nil), db)
	anna := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "Geheim-ä1"}}
	start := time.Now()
	if text, isErr := anna.tool("onbase_query", map[string]any{"sql": "SELECT 1 AS a FROM x.y"}); !isErr || text != tooLong {
		t.Error(text)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s", took)
	}
	if text, isErr := anna.tool("onbase_guide", nil); isErr {
		t.Error("without the database: ", text)
	}
}

// Bank, 23.12.2026: »(0 rows)« alone sent the model through 90 queries for a customer OnBase does not have.
func TestEmptyCustomerListSaysWhy(t *testing.T) {
	for want, counts := range map[string][][]any{
		"Note: OnBase holds no documents for this customer number.":                                               nil,
		"Note: this customer number has no active documents, only 3 inactive ones (deleted or in a purge queue).": {{int64(0), int64(3)}},
		"Note: this customer number has 12 active documents, none of them matches this request.":                  {{int64(0), int64(3)}, {int64(1), int64(12)}},
	} {
		db := keywordDB()
		keywords := db.answer
		db.answer = func(q string, args []any) ([]string, [][]any) {
			switch {
			case strings.Contains(q, "keytypetable"):
				return keywords(q, args)
			case strings.Contains(q, "AS active"):
				if len(args) != 1 || args[0] != "100001" {
					t.Error("count with", args)
				}
				return []string{"active", "documents"}, counts
			}
			return []string{"itemnum", "doctype"}, nil
		}
		_, url := startService(t, testConfig(t, nil), db)
		anna := client{t, url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "Geheim-ä1"}}
		for _, tool := range []string{"onbase_customer_documents", "onbase_customer_overview", "onbase_customer_workflows"} {
			args := map[string]any{"customer": "100001"}
			if tool == "onbase_customer_documents" {
				args["doctype"] = "Vertrag"
			}
			if text, isErr := anna.tool(tool, args); isErr || !strings.HasSuffix(text, "(0 rows)\n"+want) {
				t.Errorf("%s: %q", tool, text)
			}
		}
	}
}

func discard() *log.Logger { return log.New(io.Discard, "", 0) }
