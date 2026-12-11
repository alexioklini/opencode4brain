package main

// The tools a model gets. Descriptions are English (for the model); TAMBAS texts are German.

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strings"
)

//go:embed wissen/katalog.md
var katalog string

//go:embed wissen/beispiele.sql
var beispiele string

const instructions = "TAMBAS is the core banking system on IBM i (DB2 for i), read-only through a SQL Server linked server. " +
	"Explore before querying: tambas_tables / tambas_columns (German field texts), never guess names; " +
	"tambas_guide has the catalogue of the main tables (MWKS, MWSA, MWPS, MWVS, BG, BGIM, KRAU), the snapshot " +
	"codes (MWAR) and runnable examples – read it once per chat. DB2 for i: FETCH FIRST n ROWS ONLY (no TOP), write ', ' " +
	"with a space in lists (the decimal separator is a comma), quote names with $ (\"MWPS$AKT\"). Filter MWAR in every " +
	"joined MAUS table and state the snapshot, currency and whether a figure is a single position or an aggregate. " +
	"The data is live: every number comes from a query of this chat. Select only the columns you need; MWPS holds " +
	"names, addresses and social-security numbers."

type obj = map[string]any

func tool(name, title, text string, props obj, required ...string) obj {
	if required == nil {
		required = []string{}
	}
	return obj{"name": name, "title": title, "description": text,
		"annotations": obj{"title": title, "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": obj{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}

func toolList(c *config) []obj {
	lib := obj{"type": "string", "description": "IBM i library (schema); default " + c.SQL.Bibliothek + " (H000DTA = person master)"}
	tab := obj{"type": "string", "description": "table name, e.g. MWKS"}
	search := obj{"type": "string", "description": "part of the name or of the German text, case ignored"}
	cond := obj{"type": "string", "description": "optional DB2 condition without WHERE, e.g. MWKSMWAR = 'B'"}
	g := c.Grenzen
	return []obj{
		tool("tambas_guide", "TAMBAS: Katalog und Beispiele", "The catalogue of the main TAMBAS tables, snapshot codes, join keys, known gaps and runnable example queries. Read it once before the first query of a chat.", obj{}),
		tool("tambas_libraries", "TAMBAS: Bibliotheken", "IBM i libraries (schemas) with their text.", obj{"search": search}),
		tool("tambas_tables", "TAMBAS: Tabellen", "Tables, physical files and views of a library with their German text.", obj{"library": lib, "search": search}),
		tool("tambas_columns", "TAMBAS: Spalten", "Columns of a table with type and German field text (COLUMN_TEXT, COLUMN_HEADING). A column that is not listed does not exist.",
			obj{"table": tab, "library": lib, "search": search}, "table"),
		tool("tambas_count", "TAMBAS: Zeilen zählen", "Number of rows of a table, optionally filtered.", obj{"table": tab, "library": lib, "where": cond}, "table"),
		tool("tambas_rows", "TAMBAS: Zeilen ansehen", "The first rows of a table with all columns (MWKS has 300: prefer tambas_query with chosen columns).",
			obj{"table": tab, "library": lib, "where": cond, "limit": obj{"type": "integer", "minimum": 1, "maximum": g.ZeilenMax, "description": "rows (default 10)"}}, "table"),
		tool("tambas_query", "TAMBAS: Abfrage", "Run one read-only DB2 for i statement (SELECT or WITH … SELECT) on TAMBAS. Write plain DB2 SQL with normal single quotes; the service wraps it in OPENQUERY. At most 7000 characters, no ';'. Numbers are exact to 15 significant digits; a value marked ≈ is larger.",
			obj{"sql": obj{"type": "string", "description": "DB2 for i SELECT"},
				"limit": obj{"type": "integer", "minimum": 1, "maximum": g.ZeilenMax, "description": fmt.Sprintf("rows to return (default %d, at most %d)", g.Zeilen, g.ZeilenMax)}}, "sql"),
	}
}

func knownTool(c *config, n string) bool {
	for _, t := range toolList(c) {
		if t["name"] == n {
			return true
		}
	}
	return false
}

func limit(v any, def, max int) (int, error) {
	if v == nil {
		return def, nil
	}
	f, ok := v.(float64) // JSON numbers
	if !ok || f != math.Trunc(f) {
		return 0, refused{"limit must be a whole number"}
	}
	return int(math.Max(1, math.Min(f, float64(max)))), nil
}

// callTool runs a tool: (text, isError). open gives the caller's connection.
func callTool(ctx context.Context, c *config, n string, args obj, open func() (querier, error)) (string, bool, error) {
	if n == "tambas_guide" {
		return katalog + "\n\n" + beispiele, false, nil
	}
	text, err := runTool(ctx, c, n, args, open)
	var r refused
	var s sqlError
	switch {
	case errors.As(err, &r):
		return r.text, true, nil
	case errors.As(err, &s):
		return s.text, true, nil
	case err != nil:
		return "", true, err
	}
	return text, false, nil
}

func runTool(ctx context.Context, c *config, n string, args obj, open func() (querier, error)) (string, error) {
	str := func(k string) string { return strings.TrimSpace(fmt.Sprint(nz(args[k]))) }
	lib := str("library")
	if lib == "" {
		lib = c.SQL.Bibliothek
	}
	lib, err := name(lib, "library")
	if err != nil {
		return "", err
	}
	max := c.Grenzen.Zeilen
	var q string
	switch n {
	case "tambas_libraries":
		q = qLibraries(str("search"))
	case "tambas_tables":
		q = qTables(lib, str("search"))
	case "tambas_columns", "tambas_count", "tambas_rows":
		t, err := name(args["table"], "table")
		if err != nil {
			return "", err
		}
		w, err := condition(args["where"])
		if err != nil {
			return "", err
		}
		switch n {
		case "tambas_columns":
			q = qColumns(lib, t, str("search"))
		case "tambas_count":
			q = qCount(lib, t, w)
		default:
			if max, err = limit(args["limit"], 10, c.Grenzen.ZeilenMax); err != nil {
				return "", err
			}
			q = qRows(lib, t, max, w)
		}
	case "tambas_query":
		if max, err = limit(args["limit"], c.Grenzen.Zeilen, c.Grenzen.ZeilenMax); err != nil {
			return "", err
		}
		if q, err = readOnly(args["sql"]); err != nil {
			return "", err
		}
	default:
		return "", refused{"unknown tool"}
	}
	conn, err := open()
	if err != nil {
		return "", err
	}
	defer conn.close()
	cols, rows, more, err := conn.query(ctx, openquery(c.SQL.LinkedServer, q), max)
	if err != nil {
		return "", err
	}
	return table(cols, rows, more, c.Grenzen.ZellenBreite), nil
}
