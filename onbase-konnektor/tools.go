package main

// The tools a model gets. Descriptions are English (for the model); OnBase's names are the bank's.

import (
	"embed"
	"errors"
	"fmt"
	"math"
	"slices"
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
	bank         = bankPart(wissenFile("bank.md"))
	guide        = strings.TrimSpace(guideGeneral) + bank
	instructions = func() string {
		if s := wissenFile("instructions.txt"); s != "" {
			return s
		}
		return "OnBase is the bank's document management and workflow system (SQL Server, read-only here). A customer's documents: onbase_customer_documents; where they are in Workflow: onbase_customer_workflows; documents by type, keyword or period: onbase_search; what a document says: onbase_document_text; what waits in a queue: onbase_workflow_queue. Names of document types, keywords, workflows and queues may be partial: just try, a name that does not fit is answered with those there are. One or two calls answer most questions: stop as soon as a result holds the answer. onbase_guide says what this bank's names mean."
	}()
)

// guideFor: without free queries the guide leaves out the tables, which would only lead there.
func guideFor(c *config) string {
	if *c.OnBase.FreieAbfragen {
		return guide
	}
	tools, _, _ := strings.Cut(guideGeneral, "## The tables, for onbase_query")
	return strings.TrimSpace(tools) + "\n\nThere is no free SQL query here; where a text below names tables, use the tools." + bank
}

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

var matches = []string{"exact", "prefix", "contains", "pattern", "at_least", "at_most"}

const alsoMax = 5

func toolList(c *config) []obj {
	g := c.Grenzen
	str := func(text string) obj { return obj{"type": "string", "description": text} }
	lim := obj{"type": "integer", "minimum": 1, "maximum": g.ZeilenMax, "description": fmt.Sprintf("rows to return (default %d, at most %d)", g.Zeilen, g.ZeilenMax)}
	item := obj{"type": "integer", "description": "the document's number (itemnum)"}
	customer := str("the customer number, e.g. 100001")
	doctype := str("optional: document type, part of its name or its number")
	from, to := str("optional: document date from, YYYY-MM-DD"), str("optional: document date up to and including, YYYY-MM-DD")
	show := obj{"type": "array", "items": obj{"type": "string"}, "maxItems": showMax, "description": "optional: keywords to show as columns"}
	wf := str("the workflow's name, or part of it")
	sorted := obj{"type": "string", "enum": []string{"newest", "oldest", "stored"}, "description": "optional: by document date (default newest), or stored: last stored first"}
	skip := obj{"type": "integer", "minimum": 0, "description": "optional: rows to leave out, for the next page"}
	match := obj{"type": "string", "enum": matches, "description": "default exact; pattern: * and ?; at_least, at_most: numbers and dates"}
	value, valueTo := str("the value to look for (date YYYY-MM-DD)"), str("optional: value to value_to is a range, both included")
	also := obj{"type": "array", "maxItems": alsoMax, "description": "optional: further keywords that must match too",
		"items": obj{"type": "object", "properties": obj{"keyword": str("the keyword's name, or part of it"), "value": value, "value_to": valueTo, "match": match},
			"required": []string{"keyword", "value"}, "additionalProperties": false}}
	about := "What this bank's document types, keywords and workflows mean. Not needed before a search."
	if *c.OnBase.FreieAbfragen {
		about = "OnBase's tables (schema " + c.SQL.Schema + ") and what this bank's document types, keywords and workflows mean. Read it once before onbase_query; the other tools do not need it."
	}
	tools := []obj{
		tool("onbase_guide", "OnBase: Leitfaden", about, obj{}),
		tool("onbase_customer_documents", "OnBase: Dokumente eines Kunden", "All documents of a customer: number (itemnum), type, title, dates, and how many per type; with show also keyword values. An empty list with its note is the final answer: no other tool knows more.",
			obj{"customer": customer, "doctype": doctype, "from": from, "to": to, "show": show, "sort": sorted, "skip": skip, "limit": lim}, "customer"),
		tool("onbase_customer_overview", "OnBase: Übersicht eines Kunden", "Only how many documents a customer has per type, for customers with very many. An empty list with its note is the final answer.",
			obj{"customer": customer, "from": from, "to": to}, "customer"),
		tool("onbase_customer_workflows", "OnBase: Workflows eines Kunden", "Where a customer's documents are in Workflow: per document the queue it waits in now and since when, or that it left, start and number of steps. Every single step: onbase_document_workflow.",
			obj{"customer": customer, "doctype": doctype, "from": from, "to": to, "limit": lim}, "customer"),
		tool("onbase_search", "OnBase: Suche nach Stichwort", "Documents by keyword values (name, number, amount from … to …; several at once with also) and/or document type, customer, period. Call it straight away with the user's own words for type and keyword; no lookup first, a name that does not fit is answered with those there are. count: only how many, with show also the sum of an amount, with per for each value of a keyword (per customer, supplier …). A single hit comes with its keywords. Example: {\"doctype\": \"Garantie\", \"keyword\": \"Ablauf\", \"value\": \"2027-01-01\", \"value_to\": \"2027-03-31\", \"show\": [\"Begünstigter\"]}",
			obj{"keyword": str("the keyword's name, or part of it; left out, value is looked for in the titles"), "value": value, "value_to": valueTo, "match": match, "also": also,
				"customer": str("optional: customer number"), "doctype": doctype, "from": from, "to": to,
				"count": obj{"type": "boolean", "description": "only how many, per document type; with show also the sum of an amount"},
				"per":   str("with count: a keyword; how many per value of it, largest first"),
				"show":  show, "sort": sorted, "skip": skip, "limit": lim}),
		tool("onbase_document", "OnBase: Dokument", "One document: title, type, dates, who stored it, all its keywords with values, its files, notes and older revisions. Not needed before onbase_document_text.",
			obj{"itemnum": item}, "itemnum"),
		tool("onbase_document_workflow", "OnBase: Workflow eines Dokuments", "One document's way through Workflow: where it is now, every stay in a queue (entered, left, who moved it, hours); with actions also the newest entries of Workflow's log.",
			obj{"itemnum": item, "actions": obj{"type": "integer", "minimum": 0, "maximum": g.ZeilenMax, "description": "entries of the workflow log to add (default 0)"}}, "itemnum"),
		tool("onbase_workflows", "OnBase: Workflows", "The workflows (life cycles) with their number of queues, the documents in them now and the last entry.",
			obj{"search": str("optional: part of the workflow's name")}),
		tool("onbase_workflow_status", "OnBase: Status eines Workflows", "Per queue of a workflow: documents in it now, the longest waiting since, entries since a day and the average hours in the queue (of the documents that left it).",
			obj{"workflow": wf, "since": str("optional: start of the period, YYYY-MM-DD (default 90 days back)")}, "workflow"),
		tool("onbase_workflow_queue", "OnBase: Dokumente in einem Workflow", "The documents waiting in a workflow now, longest first, with days and who they are assigned to; optionally one queue, one customer, or only those waiting min_days or longer.",
			obj{"workflow": wf, "queue": str("optional: queue (state), part of its name"), "customer": str("optional: only this customer's documents"),
				"min_days": obj{"type": "integer", "minimum": 0, "description": "optional: waiting at least so many days"}, "limit": lim}, "workflow"),
		tool("onbase_doctypes", "OnBase: Dokumenttypen", "The list of all document types with their group and number of documents, when the user asks for it.", obj{"search": str("optional: part of the name")}),
		tool("onbase_keywords", "OnBase: Stichwörter", "The list of all keywords (or those of a document type) with their data type, when the user asks for it.",
			obj{"search": str("optional: part of the keyword's name"), "doctype": doctype}),
		tool("onbase_tables", "OnBase: Tabellen", "Tables and views of OnBase's database (schema "+c.SQL.Schema+").", obj{"search": str("optional: part of the name")}),
		tool("onbase_columns", "OnBase: Spalten", "Columns of a table with type. A column that is not listed does not exist.", obj{"table": str("table name, e.g. itemdata")}, "table"),
		tool("onbase_query", "OnBase: Abfrage", "Run one read-only T-SQL SELECT (or WITH … SELECT) on OnBase's database. Name tables with their schema ("+c.SQL.Schema+".itemdata). No ';', no comments, no SELECT … INTO, no procedures. Prefer the tools above; read onbase_guide first.",
			obj{"sql": str("T-SQL SELECT"), "limit": lim}, "sql"),
	}
	if !*c.OnBase.FreieAbfragen {
		tools = tools[:len(tools)-3] // tables, columns, query
	}
	if c.OnBase.InhalteLesen {
		tools = append(tools, tool("onbase_document_text", "OnBase: Text eines Dokuments", "What a document says: its text (PDF with text, text files, XML, HTML, Unity Forms; not scans or images). The itemnum from a list is enough.",
			obj{"itemnum": item, "page": obj{"type": "integer", "minimum": 0, "description": "only for documents with several files: which one, from 0"},
				"revision": obj{"type": "integer", "minimum": 0, "description": "optional: an older revision, 0 the first"},
				"pdf_page": obj{"type": "integer", "minimum": 1, "description": "PDF: start at this page"},
				"raw":      obj{"type": "boolean", "description": "XML/HTML as is"}}, "itemnum"))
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

// callTool runs a tool: (text, isError). open gives the caller's access.
func callTool(c *config, n string, args obj, open func() (*source, error)) (string, bool, error) {
	if n == "onbase_guide" {
		return guideFor(c), false, nil
	}
	text, err := runTool(c, n, args, open)
	var r refused
	var m missing
	var s sqlError
	switch {
	case errors.As(err, &r):
		return r.text, true, nil
	case errors.As(err, &m):
		return m.text, true, nil
	case errors.As(err, &s):
		return s.text + sqlHint(s.text), true, nil
	case err != nil:
		return "", true, err
	}
	return text, false, nil
}

func nameList(v any) ([]string, error) {
	if v == nil {
		return nil, nil
	}
	if one, ok := v.(string); ok { // a small model sends one name, or several with commas
		v = []any{}
		for _, p := range strings.Split(one, ",") {
			v = append(v.([]any), p)
		}
	}
	list, ok := v.([]any)
	if !ok {
		return nil, refused{"show is a list of keyword names."}
	}
	var out []string
	for _, x := range list {
		if t := strings.TrimSpace(fmt.Sprint(nz(x))); t != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// keywordCondition: one keyword with a value or a range, as onbase_search takes it.
type keywordCondition struct {
	keyword, value, to, match string
	guess                     bool // keyword without a value
}

func readCondition(a obj) (keywordCondition, error) {
	str := func(k string) string { return strings.TrimSpace(fmt.Sprint(nz(a[k]))) }
	k := keywordCondition{keyword: str("keyword"), value: str("value"), to: str("value_to"), match: str("match")}
	switch {
	case k.match == "" && strings.Contains(k.value, "*"):
		k.match = "pattern"
	case k.keyword != "" && k.value == "" && k.to == "":
		k.guess = true // perhaps the value itself, see wantedKeywords
	case k.keyword != "" && k.value == "":
		return k, needsValue(k.keyword)
	case k.match != "" && !slices.Contains(matches, k.match):
		return k, refused{"match is exact, prefix, contains, pattern, at_least or at_most."}
	}
	return k, nil
}

// readConditions: keyword and value, and those in also.
func readConditions(args obj) ([]keywordCondition, error) {
	var out []keywordCondition
	first, err := readCondition(args)
	if err != nil {
		return nil, err
	}
	if first.value != "" || first.guess {
		out = append(out, first)
	}
	if args["also"] == nil {
		return out, nil
	}
	list, ok := args["also"].([]any)
	if one, isOne := args["also"].(obj); isOne {
		list, ok = []any{one}, true
	}
	if !ok || len(list) > alsoMax {
		return nil, refused{fmt.Sprintf("also is a list of at most %d entries like {\"keyword\": \"…\", \"value\": \"…\"}.", alsoMax)}
	}
	for _, x := range list {
		a, _ := x.(obj)
		k, err := readCondition(a)
		if err != nil {
			return nil, err
		}
		if k.keyword == "" {
			return nil, refused{"Every entry of also needs keyword and value."}
		}
		out = append(out, k)
	}
	return out, nil
}

func whole(args obj, name string) (int, error) {
	if args[name] == nil {
		return 0, nil
	}
	n, err := number(args[name], name)
	return int(min(n, 1000000)), err
}

func runTool(c *config, n string, args obj, open func() (*source, error)) (string, error) {
	str := func(k string) string { return strings.TrimSpace(fmt.Sprint(nz(args[k]))) }
	w := c.Grenzen.ZellenBreite
	max, err := limit(args["limit"], c.Grenzen.Zeilen, c.Grenzen.ZeilenMax)
	if err != nil {
		return "", err
	}
	filter := docFilter{doctype: str("doctype"), from: str("from"), to: str("to")}
	var itemnum, page int64
	rev := latest
	var wanted []keywordCondition
	pdfPage := 1
	// checks that need no database come first, so a wrong call costs no login
	switch n {
	case "onbase_customer_documents", "onbase_customer_overview", "onbase_customer_workflows":
		if str("customer") == "" {
			return "", refused{"Give the customer number."}
		}
	case "onbase_search":
		if wanted, err = readConditions(args); err != nil {
			return "", err
		}
		if per := str("per"); per != "" {
			args["count"] = true
		}
		if len(wanted) == 0 && str("doctype") == "" && str("customer") == "" && str("from") == "" && str("to") == "" {
			return "", refused{"Give a keyword with a value, a document type, a customer or a period."}
		}
	case "onbase_document", "onbase_document_workflow", "onbase_document_text":
		if itemnum, err = number(args["itemnum"], "itemnum"); err != nil {
			return "", err
		}
		if args["page"] != nil {
			if page, err = number(args["page"], "page"); err != nil {
				return "", err
			}
		}
		if args["revision"] != nil {
			if rev, err = number(args["revision"], "revision"); err != nil {
				return "", err
			}
		}
		if args["pdf_page"] != nil {
			p, err := number(args["pdf_page"], "pdf_page")
			if err != nil {
				return "", err
			}
			pdfPage = int(min(math.MaxInt32, math.Max(1, float64(p))))
		}
	case "onbase_columns":
		if t, ok := strings.CutPrefix(strings.ToLower(str("table")), strings.ToLower(c.SQL.Schema)+"."); ok {
			args["table"] = t
		}
		if !ident.MatchString(str("table")) {
			return "", refused{"Give the table's name (letters, digits and _ only), e.g. itemdata."}
		}
	case "onbase_query":
		if _, err := readOnly(args["sql"]); err != nil {
			return "", err
		}
	}
	conds, fargs, err := filter.where()
	if err != nil {
		return "", err
	}
	skip, err := whole(args, "skip")
	if err != nil {
		return "", err
	}
	minDays, err := whole(args, "min_days")
	if err != nil {
		return "", err
	}
	if _, ok := docSorts[str("sort")]; !ok {
		return "", refused{"sort is newest, oldest or stored."}
	}
	shown, err := nameList(args["show"])
	if err != nil {
		return "", err
	}

	s, err := open()
	if err != nil {
		return "", err
	}
	defer s.q.close()
	text := func(r result, err error) (string, error) {
		if err != nil {
			return "", err
		}
		return r.text(w), nil
	}
	show, left, err := s.showKeywords(shown, filter.doctype)
	if err != nil {
		return "", err
	}

	switch n {
	case "onbase_customer_documents", "onbase_customer_overview", "onbase_customer_workflows":
		cond, cargs, err := s.customer(str("customer"))
		if err != nil {
			return "", err
		}
		all, a := append([]string{cond}, conds...), append(append([]any{}, cargs...), fargs...)
		var r result
		switch n {
		case "onbase_customer_documents":
			r, err = s.documents(docList{conds: all, args: a, max: max, skip: skip, sort: str("sort"), show: show})
			if err == nil && s.knownDoctype(r, filter.doctype) != nil { // »Schreiben« is no type, but what the titles say
				period := docFilter{from: filter.from, to: filter.to}
				c2, a2, _ := period.where()
				all, a = append([]string{cond, "i.itemname LIKE ?"}, c2...), append(append(append([]any{}, cargs...), titleLike(filter.doctype)), a2...)
				t, e := s.documents(docList{conds: all, args: a, max: max, skip: skip, sort: str("sort"), show: show})
				if e == nil && len(t.rows) > 0 {
					r, left = t, strings.TrimSpace(fmt.Sprintf("No document type is called %q: these have it in their title.\n%s", filter.doctype, left))
				}
			}
		case "onbase_customer_overview":
			r, err = s.overview(all, a)
		default:
			r, err = s.customerWorkflows(all, a, max)
		}
		if err != nil {
			return "", err
		}
		if err := s.knownDoctype(r, filter.doctype); err != nil {
			return "", err
		}
		out := r.without(docNumbers...).text(w)
		if n == "onbase_customer_documents" && filter.doctype == "" && skip == 0 && len(r.rows) > 1 {
			per, err := s.overview(all, a)
			if err != nil {
				return "", err
			}
			out += "\n\nPer document type\n" + per.without("newest", "oldest").text(w)
		}
		if left != "" {
			out += "\n\n" + left
		}
		if len(r.rows) == 0 && skip == 0 { // an empty list says what it means – »(0 rows)« alone sent the model searching on
			if note := s.emptyNote(cond, cargs); note != "" {
				out += "\n" + note
			}
		}
		return out, nil
	case "onbase_search":
		head := ""
		var used []string
		narrow := filter.doctype != "" || str("customer") != "" || filter.from != "" || len(wanted) > 1
		if len(wanted) > 0 && (wanted[0].keyword == "" || wanted[0].guess) && !narrow { // it would read every title of the archive
			all, err := s.keywordTypes(listFilter{})
			if err != nil {
				return "", err
			}
			return "", refused{fmt.Sprintf("Name the keyword that holds the value, or add a document type, a customer or a period to search the titles. Keywords: %s.", listNames(all.column("keyword")))}
		}
		count, _ := args["count"].(bool)
		per := str("per")
		if count && per == "" { // "keyword": "Filiale" without a value, counted: per Filiale
			for i, k := range wanted {
				if _, err := s.anyKeyword(k.keyword, filter.doctype); k.guess && err == nil {
					per, wanted = k.keyword, slices.Delete(slices.Clone(wanted), i, i+1)
					break
				}
			}
		}
		kws, err := s.wantedKeywords(wanted, filter.doctype)
		if err != nil {
			return "", err
		}
		plain := append([]string{}, conds...)
		plainArgs := append([]any{}, fargs...)
		for i, k := range wanted {
			kw := kws[i]
			if k.keyword == "" {
				used, conds, fargs = append(used, "title"), append(conds, "i.itemname LIKE ?"), append(fargs, titleLike(k.value))
				continue
			}
			cond, a, err := kw.between(s.schema(), k.value, k.to, k.match)
			if err != nil {
				return "", err
			}
			// a range or a part of a value: which value it is belongs into the list
			if (k.to != "" || k.match != "" && k.match != "exact") && len(show) < showMax && !slices.ContainsFunc(show, func(s keyword) bool { return s.num == kw.num }) {
				show = append(show, kw)
			}
			used, conds, fargs = append(used, kw.name), append(conds, cond), append(fargs, a...)
		}
		if len(used) > 0 {
			head = "Keyword: " + strings.Join(used, ", ") + "\n"
		}
		customer := str("customer")
		var cond string
		var cargs []any
		if customer != "" {
			if cond, cargs, err = s.customer(customer); err != nil {
				return "", err
			}
			conds, fargs = append(conds, cond), append(fargs, cargs...)
		}
		var r result
		look := func() (result, error) {
			if count {
				return s.overview(conds, fargs)
			}
			return s.documents(docList{conds: conds, args: fargs, max: max, skip: skip, sort: str("sort"), show: show})
		}
		r, err = look()
		if err == nil && len(r.rows) == 0 && skip == 0 { // »Muster« also finds »Muster GmbH«
			c2, a2, longer := s.startsWith(wanted, kws)
			if longer {
				conds, fargs = append(plain, c2...), append(plainArgs, a2...)
				if customer != "" {
					conds, fargs = append(conds, cond), append(fargs, cargs...)
				}
				if again, e := look(); e == nil && len(again.rows) > 0 {
					r, head = again, "Keyword: "+strings.Join(used, ", ")+" (starts with the value)\n"
				}
			}
		}
		if err == nil && per != "" && len(r.rows) > 0 {
			k, err := s.anyKeyword(per, filter.doctype)
			if err != nil {
				return "", err
			}
			values, amount, err := s.perValue(conds, fargs, k, show)
			if err != nil {
				return "", err
			}
			head = "Keyword: per " + k.name
			if amount != "" {
				head += ", total of " + amount
			}
			out := head + "\n" + values.text(w)
			if left != "" {
				out += "\n\n" + left
			}
			return out, nil
		}
		if err == nil && count && len(r.rows) > 0 {
			sums, err := s.sums(conds, fargs, show)
			if err != nil {
				return "", err
			}
			if len(sums.rows) > 0 {
				left = strings.TrimSpace("\n" + sums.text(w) + "\n" + left)
			}
		}
		if err == nil {
			err = s.knownDoctype(r, filter.doctype)
		}
		out, err := text(r.without(docNumbers...), err)
		if err == nil && len(r.rows) == 1 && skip == 0 && r.at("itemnum") >= 0 { // saves the call for the one document
			lines, _, err := keywordLines(s, toInt(r.get(r.rows[0], "itemnum")), toInt(r.get(r.rows[0], "doctype_number")))
			if err != nil {
				return "", err
			}
			out += "\n\n" + lines
		}
		if err == nil && left != "" {
			out += "\n\n" + left
		}
		if err == nil && len(r.rows) == 0 && skip == 0 && customer != "" {
			if note := s.emptyNote(cond, cargs); note != "" {
				out += "\n" + note
			}
		}
		return head + out, err
	case "onbase_document":
		return documentDetails(s, itemnum)
	case "onbase_document_workflow":
		actions := 0
		if f, ok := args["actions"].(float64); !ok || f != 0 {
			if actions, err = limit(args["actions"], 0, c.Grenzen.ZeilenMax); err != nil {
				return "", err
			}
		}
		return documentWorkflow(s, itemnum, actions)
	case "onbase_document_text":
		raw, _ := args["raw"].(bool)
		return documentText(s, itemnum, rev, page, pdfPage, raw)
	case "onbase_workflows":
		return text(s.workflows(listFilter{search: str("search")}, true))
	case "onbase_workflow_status":
		wf, err := s.resolveWorkflows(str("workflow"))
		if err != nil {
			return "", err
		}
		since, err := sinceDay(str("since"))
		if err != nil {
			return "", err
		}
		out, err := text(s.workflowStatus(wf, since))
		return fmt.Sprintf("Workflows: %s · period since %s\n%s", names(wf), since.Format("2006-01-02"), out), err
	case "onbase_workflow_queue":
		wf, err := s.resolveWorkflows(str("workflow"))
		if err != nil {
			return "", err
		}
		var extra []string
		var a []any
		if v := str("queue"); v != "" {
			if err := s.knownQueue(wf, v); err != nil {
				return "", err
			}
			extra, a = append(extra, "s.statename LIKE ?"), append(a, likeAny(v))
		}
		if v := str("customer"); v != "" {
			cond, cargs, err := s.customer(v)
			if err != nil {
				return "", err
			}
			extra, a = append(extra, cond), append(a, cargs...)
		}
		if minDays > 0 {
			extra, a = append(extra, "w.entrytime <= DATEADD(day, ?, GETDATE())"), append(a, int64(-minDays))
		}
		out, err := text(s.queueDocuments(wf, extra, a, max))
		return "Workflows: " + names(wf) + "\n" + out, err
	case "onbase_doctypes":
		r, err := s.doctypes(listFilter{search: str("search")}, nil, true)
		return text(r.without("group_number"), err)
	case "onbase_keywords":
		var r result
		if dt := str("doctype"); dt != "" {
			r, err = s.doctypeKeywords(listFilter{search: str("search")}, dt)
		} else {
			r, err = s.keywordTypes(listFilter{search: str("search")})
		}
		if err != nil {
			return "", err
		}
		if r, err = s.withGroups(r); err != nil {
			return "", err
		}
		for _, row := range r.rows { // the data type in words
			if name, ok := datatypeNames[toInt(row[2])]; ok {
				row[2] = name
			}
		}
		return r.text(w), nil
	}

	// what follows reads the database freely
	if !s.may.query() {
		return "", refused{"This user may not query OnBase's database freely. Use the other tools."}
	}
	switch n {
	case "onbase_tables":
		return text(s.run(`SELECT TABLE_NAME, TABLE_TYPE FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME LIKE ? ORDER BY TABLE_NAME`,
			[]any{s.schema(), likeAny(str("search"))}, c.Grenzen.ZeilenMax))
	case "onbase_columns":
		return text(s.run(`SELECT COLUMN_NAME, DATA_TYPE, CHARACTER_MAXIMUM_LENGTH, IS_NULLABLE FROM INFORMATION_SCHEMA.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`, []any{s.schema(), str("table")}, c.Grenzen.ZeilenMax))
	case "onbase_query":
		q, _ := readOnly(args["sql"])
		r, err := s.run(q, nil, max)
		if err != nil {
			return "", err
		}
		if secretColumn(r.cols) {
			return "", refused{"The result holds a password column, which is never read. Name the columns you need."}
		}
		return r.text(w), nil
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
