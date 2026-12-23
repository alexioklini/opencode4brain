package main

// The tools a model gets. Descriptions are English (for the model); OnBase's names are the bank's.

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The guide: guide.md (OnBase's schema in general, public), followed by wissen/bank.md when the build
// has it – the bank's own document types, keywords and workflows are internal and not in the public
// repository; build.sh copies them from $ONBASE_WISSEN into wissen/ (gitignored).
//
//go:embed guide.md
var guideGeneral string

//go:embed wissen
var wissenFS embed.FS

func wissenFile(name string) string {
	b, err := wissenFS.ReadFile("wissen/" + name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

var (
	guide        = strings.TrimSpace(guideGeneral) + bankPart(wissenFile("bank.md"))
	instructions = func() string {
		if s := wissenFile("instructions.txt"); s != "" {
			return s
		}
		return "OnBase is the bank's document management and workflow system (SQL Server, read-only here). For a customer's documents use onbase_customer_documents / onbase_customer_overview, for their workflows onbase_customer_workflows; for one document onbase_document and onbase_document_workflow; for a workflow's queues onbase_workflow_status and onbase_workflow_queue. Read onbase_guide once before writing onbase_query. Never guess keyword or workflow names: look them up (onbase_keywords, onbase_workflows)."
	}()
)

func bankPart(s string) string {
	if s == "" {
		return ""
	}
	return "\n\n# This bank's OnBase\n\n" + s
}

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
	g := c.Grenzen
	str := func(text string) obj { return obj{"type": "string", "description": text} }
	lim := obj{"type": "integer", "minimum": 1, "maximum": g.ZeilenMax, "description": fmt.Sprintf("rows to return (default %d, at most %d)", g.Zeilen, g.ZeilenMax)}
	item := obj{"type": "integer", "description": "the document's number (itemnum)"}
	customer := str("the customer number, e.g. 100001")
	doctype := str("optional: document type, part of its name or its number")
	from, to := str("optional: document date from, YYYY-MM-DD"), str("optional: document date up to and including, YYYY-MM-DD")
	wf := str("workflow (life cycle): its name, part of it, or its number (onbase_workflows)")
	tools := []obj{
		tool("onbase_guide", "OnBase: Leitfaden", "How OnBase stores documents, keywords, files and workflows (schema hsi), and this bank's document types, keywords and workflows when the build has them. Read it once before onbase_query.", obj{}),
		tool("onbase_customer_documents", "OnBase: Dokumente eines Kunden", "The documents of a customer (by customer number), newest document date first: number (itemnum), document type, title, dates, file type.",
			obj{"customer": customer, "doctype": doctype, "from": from, "to": to, "limit": lim}, "customer"),
		tool("onbase_customer_overview", "OnBase: Übersicht eines Kunden", "Per document type the number of a customer's documents and their oldest and newest document date.",
			obj{"customer": customer, "from": from, "to": to}, "customer"),
		tool("onbase_customer_workflows", "OnBase: Workflows eines Kunden", "Which workflows a customer's documents went through and how: per document and workflow its status (open or left), the queue it waits in now, the last queue reached, start, last movement and number of steps. Follow up with onbase_document_workflow for one document's full way.",
			obj{"customer": customer, "doctype": doctype, "from": from, "to": to, "limit": lim}, "customer"),
		tool("onbase_search", "OnBase: Suche nach Stichwort", "Documents whose keyword has a value, e.g. a name, a LEI, an account number. Text keywords: match exact (default), prefix or contains; number and date keywords: exact (date YYYY-MM-DD).",
			obj{"keyword": str("keyword name as in onbase_keywords, or its number"), "value": str("the value to look for"),
				"match":   obj{"type": "string", "enum": []string{"exact", "prefix", "contains"}, "description": "for text keywords (default exact)"},
				"doctype": doctype, "from": from, "to": to, "limit": lim}, "keyword", "value"),
		tool("onbase_document", "OnBase: Dokument", "One document: title, type, dates, who stored it, all its keywords with values, and its files (pages, type, size).",
			obj{"itemnum": item}, "itemnum"),
		tool("onbase_document_workflow", "OnBase: Workflow eines Dokuments", "One document's way through Workflow: where it is now, every stay in a queue (entered, left, next queue, who moved it, hours), and optionally the newest entries of Workflow's log (actions, rules, tasks).",
			obj{"itemnum": item, "actions": obj{"type": "integer", "minimum": 0, "maximum": g.ZeilenMax, "description": "entries of the workflow log to add (default 0)"}}, "itemnum"),
		tool("onbase_workflows", "OnBase: Workflows", "The workflows (life cycles) with their number of queues, the documents in them now and the last entry.",
			obj{"search": str("optional: part of the workflow's name")}),
		tool("onbase_workflow_status", "OnBase: Status eines Workflows", "Per queue of a workflow: documents in it now, the longest waiting since, entries since a day and the average hours in the queue (of the documents that left it).",
			obj{"workflow": wf, "since": str("optional: start of the period, YYYY-MM-DD (default 90 days back)")}, "workflow"),
		tool("onbase_workflow_queue", "OnBase: Dokumente in einem Workflow", "The documents in a workflow's queues now, longest waiting first; optionally one queue or one customer.",
			obj{"workflow": wf, "queue": str("optional: queue (state), part of its name"), "customer": str("optional: only this customer's documents"), "limit": lim}, "workflow"),
		tool("onbase_doctypes", "OnBase: Dokumenttypen", "Document types with their group and number of active documents.", obj{"search": str("optional: part of the name")}),
		tool("onbase_keywords", "OnBase: Stichwörter", "Keyword types with number and data type; with doctype only those of that document type, in their order.",
			obj{"search": str("optional: part of the keyword's name"), "doctype": doctype}),
		tool("onbase_tables", "OnBase: Tabellen", "Tables and views of OnBase's database (schema "+c.SQL.Schema+").", obj{"search": str("optional: part of the name")}),
		tool("onbase_columns", "OnBase: Spalten", "Columns of a table with type. A column that is not listed does not exist.", obj{"table": str("table name, e.g. itemdata")}, "table"),
		tool("onbase_query", "OnBase: Abfrage", "Run one read-only T-SQL SELECT (or WITH … SELECT) on OnBase's database. Name tables with their schema ("+c.SQL.Schema+".itemdata). No ';', no comments, no SELECT … INTO, no procedures. Prefer the tools above; read onbase_guide first.",
			obj{"sql": str("T-SQL SELECT"), "limit": lim}, "sql"),
	}
	if c.OnBase.InhalteLesen {
		tools = append(tools, tool("onbase_document_text", "OnBase: Text eines Dokuments", "The text of one file of a document (text files, XML, HTML, Unity Forms; not PDF or images), cut to a few thousand characters.",
			obj{"itemnum": item, "page": obj{"type": "integer", "minimum": 0, "description": "the file's page as in onbase_document (default 0)"},
				"raw": obj{"type": "boolean", "description": "XML/HTML as is instead of the text only (default false)"}}, "itemnum"))
	}
	return tools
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

func number(v any, what string) (int64, error) {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && x >= 0 {
			return int64(x), nil
		}
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && n >= 0 {
			return n, nil
		}
	}
	return 0, refused{what + " must be a whole number"}
}

// callTool runs a tool: (text, isError). open gives the caller's connection.
func callTool(ctx context.Context, c *config, n string, args obj, open func() (querier, error)) (string, bool, error) {
	if n == "onbase_guide" {
		return guide, false, nil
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
	s, w := c.SQL.Schema, c.Grenzen.ZellenBreite
	max, err := limit(args["limit"], c.Grenzen.Zeilen, c.Grenzen.ZeilenMax)
	if err != nil {
		return "", err
	}
	filter := docFilter{doctype: str("doctype"), from: str("from"), to: str("to")}
	// checks that need no database come first, so a wrong call costs no login
	switch n {
	case "onbase_customer_documents", "onbase_customer_overview", "onbase_customer_workflows":
		if str("customer") == "" {
			return "", refused{"Give the customer number."}
		}
	case "onbase_document", "onbase_document_workflow", "onbase_document_text":
		if _, err := number(args["itemnum"], "itemnum"); err != nil {
			return "", err
		}
	case "onbase_columns":
		if !ident.MatchString(str("table")) {
			return "", refused{"Give the table's name (letters, digits and _ only), e.g. itemdata."}
		}
	case "onbase_query":
		if _, err := readOnly(args["sql"]); err != nil {
			return "", err
		}
	}
	if _, _, err := filter.where(); err != nil {
		return "", err
	}

	conn, err := open()
	if err != nil {
		return "", err
	}
	defer conn.close()
	run := func(q string, a []any, max int) (string, error) {
		cols, rows, more, err := conn.query(ctx, q, a, max)
		if err != nil {
			return "", err
		}
		return table(cols, rows, more, w), nil
	}
	conds, fargs, _ := filter.where()

	switch n {
	case "onbase_customer_documents", "onbase_customer_overview", "onbase_customer_workflows":
		cond, cargs, err := customerCondition(ctx, conn, c, str("customer"))
		if err != nil {
			return "", err
		}
		all, a := append([]string{cond}, conds...), append(append([]any{}, cargs...), fargs...)
		// an empty list says what it means – »(0 rows)« alone sent the model searching on
		run := func(q string, a []any, max int) (string, error) {
			cols, rows, more, err := conn.query(ctx, q, a, max)
			if err != nil {
				return "", err
			}
			text := table(cols, rows, more, w)
			if len(rows) == 0 {
				if note := emptyNote(ctx, conn, s, cond, cargs); note != "" {
					text += "\n" + note
				}
			}
			return text, nil
		}
		switch n {
		case "onbase_customer_documents":
			return run(qDocuments(s, all, max), a, max)
		case "onbase_customer_overview":
			return run(qOverview(s, all), a, c.Grenzen.ZeilenMax)
		default:
			return run(qCustomerWorkflows(s, all, max), a, max)
		}
	case "onbase_search":
		k, err := resolveKeyword(ctx, conn, c, str("keyword"))
		if err != nil {
			return "", err
		}
		cond, a, err := k.exists(s, str("value"), str("match"))
		if err != nil {
			return "", err
		}
		text, err := run(qDocuments(s, append([]string{cond}, conds...), max), append(a, fargs...), max)
		return "Keyword: " + k.name + "\n" + text, err
	case "onbase_document":
		id, _ := number(args["itemnum"], "itemnum")
		return documentDetails(ctx, conn, c, id)
	case "onbase_document_workflow":
		id, _ := number(args["itemnum"], "itemnum")
		actions := 0
		if f, ok := args["actions"].(float64); !ok || f != 0 {
			if actions, err = limit(args["actions"], 0, c.Grenzen.ZeilenMax); err != nil {
				return "", err
			}
		}
		return documentWorkflow(ctx, conn, c, id, actions)
	case "onbase_document_text":
		id, _ := number(args["itemnum"], "itemnum")
		page := int64(0)
		if args["page"] != nil {
			if page, err = number(args["page"], "page"); err != nil {
				return "", err
			}
		}
		raw, _ := args["raw"].(bool)
		return documentText(ctx, conn, c, id, page, raw)
	case "onbase_workflows":
		if v := str("search"); v != "" {
			return run(qWorkflows(s, true), []any{likeAny(v)}, c.Grenzen.ZeilenMax)
		}
		return run(qWorkflows(s, false), nil, c.Grenzen.ZeilenMax)
	case "onbase_workflow_status":
		wf, err := resolveWorkflows(ctx, conn, c, str("workflow"))
		if err != nil {
			return "", err
		}
		since, err := sinceDay(str("since"))
		if err != nil {
			return "", err
		}
		in, a := nums(wf)
		text, err := run(qWorkflowStatus(s, in), append([]any{since, since, since}, a...), c.Grenzen.ZeilenMax)
		return fmt.Sprintf("Workflows: %s · period since %s\n%s", names(wf), since.Format("2006-01-02"), text), err
	case "onbase_workflow_queue":
		wf, err := resolveWorkflows(ctx, conn, c, str("workflow"))
		if err != nil {
			return "", err
		}
		in, a := nums(wf)
		var extra []string
		if v := str("queue"); v != "" {
			extra, a = append(extra, "s.statename LIKE ?"), append(a, likeAny(v))
		}
		if v := str("customer"); v != "" {
			cond, cargs, err := customerCondition(ctx, conn, c, v)
			if err != nil {
				return "", err
			}
			extra, a = append(extra, cond), append(a, cargs...)
		}
		text, err := run(qQueue(s, in, extra, max), a, max)
		return "Workflows: " + names(wf) + "\n" + text, err
	case "onbase_doctypes":
		q := fmt.Sprintf(`SELECT d.itemtypenum AS number, RTRIM(d.itemtypename) AS doctype, RTRIM(g.itemtypegroupname) AS doctype_group,
 (SELECT COUNT(*) FROM %[1]s.itemdata i WHERE i.itemtypenum = d.itemtypenum AND i.status = 0) AS documents
FROM %[1]s.doctype d LEFT JOIN %[1]s.itemtypegroup g ON g.itemtypegroupnum = d.itemtypegroupnum
WHERE d.itemtypename LIKE ? ORDER BY d.itemtypename`, s)
		return run(q, []any{likeAny(str("search"))}, c.Grenzen.ZeilenMax)
	case "onbase_keywords":
		var q string
		a := []any{likeAny(str("search"))}
		if dt := str("doctype"); dt != "" {
			cond, dargs, _ := docFilter{doctype: dt}.where()
			q = fmt.Sprintf(`SELECT k.keytypenum AS number, RTRIM(k.keytype) AS keyword, k.datatype, RTRIM(d.itemtypename) AS doctype
FROM %[1]s.itemtypexkeyword x JOIN %[1]s.keytypetable k ON k.keytypenum = x.keytypenum JOIN %[1]s.doctype d ON d.itemtypenum = x.itemtypenum
WHERE k.keytype LIKE ? AND %[2]s ORDER BY d.itemtypename, x.seqnum`, s, cond[0])
			a = append(a, dargs...)
		} else {
			q = fmt.Sprintf(`SELECT k.keytypenum AS number, RTRIM(k.keytype) AS keyword, k.datatype FROM %s.keytypetable k
WHERE k.keytype LIKE ? ORDER BY k.keytype`, s)
		}
		cols, rows, more, err := conn.query(ctx, q, a, c.Grenzen.ZeilenMax)
		if err != nil {
			return "", err
		}
		for _, r := range rows { // the data type in words
			if name, ok := datatypeNames[toInt(r[2])]; ok {
				r[2] = name
			}
		}
		return table(cols, rows, more, w), nil
	case "onbase_tables":
		return run(`SELECT TABLE_NAME, TABLE_TYPE FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME LIKE ? ORDER BY TABLE_NAME`,
			[]any{s, likeAny(str("search"))}, c.Grenzen.ZeilenMax)
	case "onbase_columns":
		return run(`SELECT COLUMN_NAME, DATA_TYPE, CHARACTER_MAXIMUM_LENGTH, IS_NULLABLE FROM INFORMATION_SCHEMA.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`, []any{s, str("table")}, c.Grenzen.ZeilenMax)
	case "onbase_query":
		q, _ := readOnly(args["sql"])
		cols, rows, more, err := conn.query(ctx, q, nil, max)
		if err != nil {
			return "", err
		}
		if secretColumn(cols) {
			return "", refused{"The result holds a password column, which is never read. Name the columns you need."}
		}
		return table(cols, rows, more, w), nil
	}
	return "", refused{"unknown tool"}
}

// sqlHint: what the usual SQL Server errors mean, after the error text.
func sqlHint(text string) string {
	switch {
	case strings.Contains(text, "Invalid object name"):
		return "\nHint: the table does not exist – name it with its schema (hsi.itemdata); find it with onbase_tables."
	case strings.Contains(text, "Invalid column name"):
		return "\nHint: the column does not exist; check it with onbase_columns."
	case strings.Contains(text, "timeout") || strings.Contains(text, "HYT00"):
		return "\nHint: the query took too long; narrow it (a customer, a document type, a period) or use the tools above."
	}
	return ""
}
