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
	if c.SQL.Anmeldung != "sql" || !*c.SQL.Verschluesseln || c.Grenzen.Zeilen != 200 || c.Dienst.Port != 8790 {
		t.Fatalf("%+v", c)
	}
	bad := map[string]string{
		`{"sql": {"server": "s"}}`:                                                          "linked_server",
		`{"sql": {"server": "s", "linked_server": "T;DROP"}}`:                               "Buchstaben",
		`{"sql": {"server": "s", "linked_server": "T", "anmeldung": "windows"}}`:            "router",
		`{"sql": {"server": "s", "linked_server": "T", "anmeldung": "kerberos"}}`:           "anmeldung",
		`{"sql": {"server": "s", "linked_server": "T"}, "dienst": {"tls_zertifikat": "a"}}`: "gemeinsam",
		`{"sql": {"server": "s", "linked_server": "T", "passwort": "x"}}`:                   "unknown field",
	}
	for in, want := range bad {
		if _, err := parseConfig([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := parseConfig([]byte(" \n")); err == nil || !strings.Contains(err.Error(), "leer") {
		t.Error("empty file:", err)
	}
	if _, err := parseConfig([]byte("\xef\xbb\xbf{}")); err == nil {
		t.Error("empty settings accepted")
	}
}

func TestConnString(t *testing.T) {
	c := testConfig(t, nil)
	s := connString(c, "anna", "p;w}d")
	for _, want := range []string{"DRIVER={ODBC Driver 18 for SQL Server}", "SERVER={sqlserver.bank.local,1433}", "UID={anna}", "PWD={p;w}}d}",
		"ApplicationIntent=ReadOnly", "Encrypt=yes", "TrustServerCertificate=no"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q not in %s", want, s)
		}
	}
	c.SQL.Anmeldung = "windows"
	if s := connString(c, "anna", "x"); strings.Contains(s, "UID") || !strings.Contains(s, "Trusted_Connection=yes") {
		t.Error(s)
	}
}

func TestQueries(t *testing.T) {
	if q := openquery("TAMBAS", "SELECT * FROM X WHERE A = 'B'"); q != "SELECT * FROM OPENQUERY(TAMBAS, 'SELECT * FROM X WHERE A = ''B''')" {
		t.Error(q)
	}
	for _, s := range []string{"DELETE FROM X", "SELECT 1; DELETE FROM X", "  update x set a=1", strings.Repeat("SELECT ", 2000)} {
		if _, err := readOnly(s); err == nil {
			t.Errorf("accepted %q", s[:20])
		}
	}
	if s, err := readOnly(" with a as (select 1 from x) select * from a; "); err != nil || strings.HasSuffix(s, ";") {
		t.Error(s, err)
	}
	if _, err := name("MWKS'--", "table"); err == nil {
		t.Error("bad name accepted")
	}
	if q := qTables("H010DTA", "o'k"); !strings.Contains(q, "LIKE '%O''K%'") {
		t.Error(q)
	}
}

func TestCells(t *testing.T) {
	d := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	cases := map[string]any{"NULL": nil, "ABC": "ABC   ", "-1234.56": -1234.56, "2026-11-30": d, "0x00ff": []byte{0, 255},
		"Müller": []byte("Müller  "), "≈1000000000000000": 1e15, "a b": "a\nb", "7": int64(7)}
	for want, v := range cases {
		if got := cell(v, 200); got != want {
			t.Errorf("%v: %q, want %q", v, got, want)
		}
	}
	if got := cell(strings.Repeat("x", 20), 10); got != "xxxxxxxxx…" {
		t.Error(got)
	}
	out := table([]string{"A", "B"}, [][]any{{"1", nil}}, true, 50)
	if out != "A\tB\n1\tNULL\n(1 row, more rows exist: narrow the query or raise the limit)" {
		t.Error(out)
	}
}

// ---- the service, with a database of its own ---------------------------------------------------

type fakeDB struct {
	user, password string
	asked          []string
	fail           error
	hang           bool // a query that never ends by itself
}

type fakeConn struct{ db *fakeDB }

func (f fakeConn) close() {}
func (f fakeConn) query(ctx context.Context, q string, max int) ([]string, [][]any, bool, error) {
	f.db.asked = append(f.db.asked, q)
	if f.db.hang {
		<-ctx.Done()
		return nil, nil, false, sqlError{ctx.Err().Error()}
	}
	if f.db.fail != nil {
		return nil, nil, false, f.db.fail
	}
	rows := [][]any{{"H010DTA", "Daten"}, {"H000DTA", "Personen"}, {"TAM0DTA", "Kopie"}}
	if max < len(rows) {
		return []string{"SCHEMA_NAME", "SCHEMA_TEXT"}, rows[:max], true, nil
	}
	return []string{"SCHEMA_NAME", "SCHEMA_TEXT"}, rows, false, nil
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

func startService(t *testing.T, c *config, db *fakeDB) (*service, *bytes.Buffer, string) {
	var logBuf bytes.Buffer
	s := newService(c, db.open, log.New(&logBuf, "", 0))
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	return s, &logBuf, srv.URL
}

func TestServiceWithOwnLogin(t *testing.T) {
	db := &fakeDB{user: "anna", password: "Geheim-ä1"}
	s, logs, url := startService(t, testConfig(t, nil), db)
	anon := client{t, url, nil}
	if tools := anon.call("tools/list", nil)["result"].(map[string]any)["tools"].([]any); len(tools) != 8 {
		t.Fatalf("%d tools", len(tools))
	}
	if text, isErr := anon.tool("tambas_libraries", nil); !isErr || text != noLogin {
		t.Error(text)
	}
	if text, isErr := anon.tool("tambas_guide", nil); isErr || guide != noGuide && !strings.Contains(text, "IE05") || len([]rune(text)) > 24000 {
		t.Error("guide without login (IE05, at most 24,000 characters: opencode cuts tool results at 25,600)", isErr, len([]rune(text)))
	}
	if text, isErr := anon.tool("tambas_wissen", map[string]any{"search": "KP Ertrag Kupon"}); isErr || guide != noGuide && !strings.Contains(text, "KP") {
		t.Error("tambas_wissen without login", isErr, text)
	} else if old, _ := anon.tool("tambas_wissen", map[string]any{"suche": "KP Ertrag Kupon"}); old != text {
		t.Error("the name of 1.1.0 (suche) answers otherwise")
	}
	// Node's fetch sends ä as one Latin-1 byte
	anna := client{t, url, map[string]string{"X-Tambas-User": "anna", "X-Tambas-Password": "Geheim-\xe41"}}
	text, isErr := anna.tool("tambas_libraries", map[string]any{"search": "dta"})
	if isErr || !strings.Contains(text, "H010DTA\tDaten") || !strings.Contains(db.asked[0], "OPENQUERY(TAMBAS,") || !strings.Contains(db.asked[0], "''%DTA%''") {
		t.Fatal(text, db.asked)
	}
	text, _ = anna.tool("tambas_query", map[string]any{"sql": "SELECT * FROM H010DTA.MWKS WHERE MWKSMWAR = 'B'", "limit": 2})
	if !strings.Contains(text, "(2 rows, more rows exist") {
		t.Error(text)
	}
	if text, isErr := anna.tool("tambas_query", map[string]any{"sql": "DELETE FROM H010DTA.MWKS"}); !isErr || !strings.Contains(text, "read-only") {
		t.Error(text)
	}
	if text, isErr := anna.tool("tambas_rows", map[string]any{"table": "MWKS", "where": "1=1; DROP TABLE X"}); !isErr || !strings.Contains(text, "';'") {
		t.Error(text)
	}
	db.fail = sqlError{"TAMBAS refused the query: SQL0104 Token , ungültig"}
	if text, isErr := anna.tool("tambas_count", map[string]any{"table": "MWKS"}); !isErr || !strings.Contains(text, "SQL0104") {
		t.Error(text)
	}
	db.fail = nil
	if out := anna.call("tools/call", map[string]any{"name": "drop_all"}); out["error"] == nil {
		t.Error("unknown tool answered")
	}
	// a wrong password: refused, and after five tries the service stops asking the SQL Server
	wrong := client{t, url, map[string]string{"X-Tambas-User": "Anna", "X-Tambas-Password": "falsch"}}
	asked := len(db.asked)
	for i := 0; i < 5; i++ {
		if text, _ := wrong.tool("tambas_libraries", nil); text != badLogin {
			t.Fatal(i, text)
		}
	}
	if text, _ := wrong.tool("tambas_libraries", nil); text != lockedOut {
		t.Error(text)
	}
	if text, _ := anna.tool("tambas_libraries", nil); text != lockedOut { // the same user, case ignored
		t.Error("lock is per user:", text)
	}
	s.lock.now = func() time.Time { return time.Now().Add(10 * time.Minute) }
	if text, isErr := anna.tool("tambas_libraries", nil); isErr {
		t.Error("still locked:", text)
	}
	if len(db.asked) != asked+1 {
		t.Error("asked while locked")
	}
	if strings.Contains(logs.String(), "Geheim") || strings.Contains(logs.String(), "falsch") || !strings.Contains(logs.String(), "user=anna") {
		t.Error("log:", logs.String())
	}
}

func TestServiceWithRouter(t *testing.T) {
	c := testConfig(t, func(m map[string]any) {
		m["sql"].(map[string]any)["anmeldung"] = "windows"
		m["dienst"].(map[string]any)["router"] = "https://router.invalid"
	})
	db := &fakeDB{}
	s, _, url := startService(t, c, db)
	s.id.ask = func(key string) (int64, error) {
		if key == "lru-gut" {
			return 42, nil
		}
		return 0, nil
	}
	if out := (client{t, url, nil}).call("tools/list", nil); out["status"] != float64(401) {
		t.Error(out)
	}
	if out := (client{t, url, map[string]string{"Authorization": "Bearer lru-falsch"}}).call("tools/list", nil); out["status"] != float64(401) {
		t.Error(out)
	}
	ok := client{t, url, map[string]string{"Authorization": "Bearer lru-gut"}}
	if text, isErr := ok.tool("tambas_tables", nil); isErr || !strings.Contains(text, "H010DTA") {
		t.Error(text)
	}
}

func TestManifest(t *testing.T) {
	frag, err := manifestFragment(testConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(frag)
	for _, want := range []string{`"X-Tambas-Password":"{file:konnektor-zugang/tambas/TAMBAS_PASSWORD}"`, `"kind":"secret"`,
		`tambas/url","value":"http://wpbsvr09:8790/mcp"`, `"mode":"ask"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s not in %s", want, data)
		}
	}
	if strings.Contains(string(data), "Authorization") {
		t.Error("router key without a router")
	}
}

// The connector's knowledge (wissen/, from the bank's own queries, 22.12.2026) has its own words: no
// commands of the old skill script, the guide under opencode's cut of a tool result.
func TestKnowledgeForTheConnector(t *testing.T) {
	if guide == noGuide {
		t.Skip("no private knowledge in wissen/ (TAMBAS_WISSEN)")
	}
	for _, s := range []string{guide, sectionsText, instructions} {
		for _, bad := range []string{" oq ", "--search", "--where", "SKILL.md"} {
			if strings.Contains(s, bad) {
				t.Errorf("%q in the knowledge", bad)
			}
		}
	}
	if n := len([]rune(guide)); n > 24000 {
		t.Errorf("guide has %d characters (opencode cuts at 25,600)", n)
	}
	if n := len(instructions); n > 1200 || !strings.Contains(instructions, "tambas_guide") || !strings.Contains(instructions, "tambas_wissen") {
		t.Errorf("instructions: %d characters", n)
	}
	for _, s := range sections {
		if len([]rune(s.text)) > 6500 {
			t.Errorf("section %q has %d characters", s.head, len([]rune(s.text)))
		}
	}
	if len(sections) < 100 {
		t.Errorf("%d sections", len(sections))
	}
}

func TestShowcaseSyntaxIsRefusedWithAHint(t *testing.T) {
	for _, q := range []string{
		"SELECT * FROM { oj H000DTA.KD00 K INNER JOIN H000DTA.IE05 I ON K.KDIPID = I.IEIPID }",
		"SELECT * FROM H010DTA.KP WHERE DATE(KPBUCD, YYYYMMDD) > '2024-01-01'",
	} {
		if _, err := readOnly(q); err == nil {
			t.Error("not refused:", q)
		}
	}
	if _, err := readOnly("SELECT IEKNDN FROM H000DTA.IE05 FETCH FIRST 5 ROWS ONLY"); err != nil {
		t.Error(err)
	}
}

func TestLookupFindsSectionsByHeading(t *testing.T) {
	if guide == noGuide {
		t.Skip("no private knowledge in wissen/ (TAMBAS_WISSEN)")
	}
	text := lookup("IE05 Kundennummer")
	if !strings.Contains(text, "IE05") {
		t.Fatal(text)
	}
	if len(text) > wissenMax+2000 {
		t.Error("too long", len(text))
	}
	if !strings.Contains(lookup("zzzz-nichts"), "Nothing found") {
		t.Error("no hit message")
	}
}

func TestWindows1252CellsAreText(t *testing.T) {
	if got := cell([]byte("Kapitalertragssteuer \xd6sterreich   "), 200); got != "Kapitalertragssteuer Österreich" {
		t.Errorf("%q", got)
	}
	if got := cell([]byte("Gen\xfcssscheine 5\x80"), 200); got != "Genüssscheine 5€" {
		t.Errorf("%q", got)
	}
	if got := cell([]byte{0x00, 0xff, 0x10}, 200); !strings.HasPrefix(got, "0x") {
		t.Errorf("binary as text: %q", got)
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
	_, _, url := startService(t, testConfig(t, nil), db)
	anna := client{t, url, map[string]string{"X-Tambas-User": "anna", "X-Tambas-Password": "Geheim-ä1"}}
	start := time.Now()
	if text, isErr := anna.tool("tambas_query", map[string]any{"sql": "SELECT 1 AS a FROM x.y"}); !isErr || text != tooLong {
		t.Error(text)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s", took)
	}
	if text, isErr := anna.tool("tambas_guide", nil); isErr {
		t.Error("without the database: ", text)
	}
}
