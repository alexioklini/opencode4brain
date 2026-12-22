package main

// The tools a model gets. Descriptions are English (for the model); TAMBAS texts are German.

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"math"
	"strings"
)

// The knowledge the model gets (wissen/, built from the bank's own queries, 22.12.2026):
// guide.md through tambas_guide (under opencode's 25,600-character cut of a tool result),
// sections.md searchable through tambas_wissen, instructions.txt in every request (MCP instructions:
// opencode puts them into the system text; the tools' descriptions reach the model only with
// codemode off).
//
// The files are the bank's internal knowledge: not in the public repository (operator 22.12.2026).
// build.sh copies them from $TAMBAS_WISSEN (default ~/Documents/dev/tambas-wissen-privat) into
// wissen/ before it builds; without them the connector runs with a short guide of its own.
//
//go:embed wissen
var wissenFS embed.FS

func wissenFile(name, fallback string) string {
	if b, err := wissenFS.ReadFile("wissen/" + name); err == nil {
		return string(b)
	}
	return fallback
}

var (
	guide        = wissenFile("guide.md", noGuide)
	sectionsText = wissenFile("sections.md", "")
	instructions = strings.TrimSpace(wissenFile("instructions.txt", "TAMBAS is the bank's core banking system (DB2 for i through a SQL Server linked server, read-only). Call tambas_guide once before the first query. DB2 rules: one statement without a semicolon, FETCH FIRST n ROWS ONLY, lists as 'A', 'B', names with $ in double quotes. Select only the columns you need."))
)

const noGuide = "This build of the connector has no TAMBAS guide. Explore with tambas_libraries, tambas_tables and tambas_columns (German field texts); never guess names."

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
		tool("tambas_guide", "TAMBAS: Leitfaden", "How to work in TAMBAS: the start tables (IE05 → IPID), join paths, business terms → tables, the main tables and code tables, filters and example queries. Read it once before the first query of a chat.", obj{}),
		tool("tambas_wissen", "TAMBAS: Nachschlagen", "Look up the TAMBAS knowledge (no database call): a table, a business term (Ertrag, Kupon, Dividende, Depot, LEI …), a code table or an example query. Returns the best matching sections. Use it before exploring with tambas_columns or SELECT DISTINCT.",
			obj{"search": obj{"type": "string", "description": "words to look for, e.g. \"KP Ertrag\" or \"Kundennummer IPID\""}}, "search"),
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
		return guide, false, nil
	}
	if n == "tambas_wissen" {
		// »search« (the name a model guesses: Bank, 22.12.2026); »suche« of 1.1.0 and »query« as well
		words := args["search"]
		for _, alt := range []string{"suche", "query"} {
			if words == nil {
				words = args[alt]
			}
		}
		return lookup(fmt.Sprint(nz(words))), false, nil
	}
	text, err := runTool(ctx, c, n, args, open)
	var r refused
	var s sqlError
	switch {
	case errors.As(err, &r):
		return r.text, true, nil
	case errors.As(err, &s):
		return s.text + sqlHint(s.text), true, nil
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

// sqlHint: what the usual DB2 errors mean, after the error text.
func sqlHint(text string) string {
	switch {
	case strings.Contains(text, "SQL0104"):
		return "\nHint: an unexpected token – most often a list without a space after the comma (write ', '), a decimal comma, or Showcase syntax."
	case strings.Contains(text, "SQL0206"):
		return "\nHint: the column does not exist. Its prefix names the table (KPSTAT → KP); check the name with tambas_wissen or tambas_columns."
	case strings.Contains(text, "SQL0204"):
		return "\nHint: the table is not in that library. Main libraries: H000DTA (master data), H010DTA (bank data), TOBJ/THOBJ (codes)."
	case strings.Contains(text, "SQL0418"), strings.Contains(text, "SQL0313"):
		return "\nHint: no parameters in OPENQUERY – write the values into the SQL."
	}
	return ""
}
