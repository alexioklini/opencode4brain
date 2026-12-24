package main

// The connector's own REST interface (rest.aktiv), beside MCP and from the same layer (source.go):
// reading only. Paths, field names and errors follow the shape of OnBase's document and workflow web
// services, as far as the database gives it, so that a program can change over later; the README lists
// what differs, openapi.json describes it.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed openapi.json
var openAPI []byte

const (
	restCore     = "/onbase/core"
	restWorkflow = "/onbase/workflow"
	restBodyMax  = 64 << 10
	idsMax       = 200 // numbers or names in one address
	queryAge     = 10 * time.Minute
	queriesEach  = 50 // open queries per caller
	queriesAll   = 5000
)

// ---- answers and errors -------------------------------------------------------------------------

type reply struct {
	status int // 0: 200
	json   any
	data   []byte // instead of json: a file
	header map[string]string
}

// problem: an error with its HTTP status.
type problem struct {
	status int
	text   string
}

func (p problem) Error() string { return p.text }

func badRequest(format string, a ...any) error { return problem{400, fmt.Sprintf(format, a...)} }

func sendProblem(w http.ResponseWriter, p problem) {
	data, _ := json.Marshal(obj{"type": "about:blank", "title": http.StatusText(p.status), "status": p.status, "detail": p.text})
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.status)
	w.Write(data)
}

var sqlState = regexp.MustCompile(`\b[0-9A-Z]{5}\b`)

// asProblem: what a program hears of an error, and what the log keeps ("" nothing). A database error's
// text can quote a value, so neither gets it.
func asProblem(ctx context.Context, err error) (problem, string) {
	var p problem
	var l loginError
	var r refused
	var m missing
	var u unreachable
	var s sqlError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return problem{504, "The database took too long. Narrow the request."}, "Zeitlimit"
	case errors.As(err, &p):
		return p, ""
	case errors.As(err, &l):
		switch l.text {
		case noLogin:
			return problem{401, "No login: send X-OnBase-User and X-OnBase-Password."}, ""
		case lockedOut:
			return problem{429, "Too many failed logins of this user. Try again in a few minutes."}, "gesperrt"
		}
		return problem{401, "The login was refused."}, "Anmeldung abgelehnt"
	case errors.As(err, &m):
		return problem{404, m.text}, ""
	case errors.As(err, &r):
		return problem{400, r.text}, ""
	case errors.As(err, &u):
		return problem{503, "OnBase's database or storage cannot be reached just now."}, "nicht erreichbar"
	case errors.As(err, &s):
		return problem{500, "The database refused the query."}, "Datenbankfehler " + sqlState.FindString(s.text)
	}
	return problem{500, "The request could not be answered."}, "Fehler"
}

// ---- the interface ------------------------------------------------------------------------------

type restCall struct {
	*source
	r      *http.Request
	who    caller
	params url.Values
	body   []byte
}

type restRoute struct {
	method, path string
	params       string // the parameters it takes, all others are refused
	do           func(*rest, *restCall) (reply, error)
}

var restRoutes = []restRoute{
	{"GET", restCore + "/openapi.json", "", func(*rest, *restCall) (reply, error) {
		return reply{data: openAPI, header: map[string]string{"Content-Type": "application/json"}}, nil
	}},
	{"GET", restCore + "/document-types", "id systemName", restDocumentTypes},
	{"GET", restCore + "/document-types/{id}", "", restDocumentTypes},
	{"GET", restCore + "/document-types/{id}/keyword-type-groups", "", restTypeKeywords},
	{"GET", restCore + "/document-type-groups", "id systemName", restDocumentTypeGroups},
	{"GET", restCore + "/document-type-groups/{id}", "", restDocumentTypeGroups},
	{"GET", restCore + "/document-type-groups/{id}/document-types", "", restGroupTypes},
	{"GET", restCore + "/keyword-types", "id systemName", restKeywordTypes},
	{"GET", restCore + "/keyword-types/{id}", "", restKeywordTypes},
	{"GET", restCore + "/keyword-type-groups", "", restKeywordGroups},
	{"GET", restCore + "/keyword-type-groups/{id}", "", restKeywordGroups},
	{"GET", restCore + "/keyword-type-groups/{id}/keyword-types", "", restGroupKeywords},
	{"GET", restCore + "/file-types", "id systemName", restFileTypes},
	{"GET", restCore + "/file-types/{id}", "", restFileTypes},
	{"POST", restCore + "/documents/queries", "", restCreateQuery},
	{"GET", restCore + "/documents/queries/{query}/results", "", restQueryResults},
	{"GET", restCore + "/documents/queries/{query}/columns", "", restQueryColumns},
	{"GET", restCore + "/documents/queries/{query}/count", "keywordTypeId", restQueryCount},
	{"GET", restCore + "/documents/queries/{query}/workflows", "", restQueryWorkflows},
	{"GET", restCore + "/documents", "id", restDocuments},
	{"GET", restCore + "/documents/{id}", "", restDocument},
	{"GET", restCore + "/documents/{id}/keywords", "", restDocumentKeywords},
	{"GET", restCore + "/documents/{id}/revisions", "", restRevisions},
	{"GET", restCore + "/documents/{id}/revisions/{revision}/renditions", "", restRenditions},
	{"GET", restCore + "/documents/{id}/revisions/{revision}/renditions/{type}/content", "pages", restContent},
	{"GET", restCore + "/documents/{id}/revisions/{revision}/text", "pages pdfPage", restText},
	{"GET", restWorkflow + "/life-cycles", "id systemName", restLifeCycles},
	{"GET", restWorkflow + "/life-cycles/{id}", "", restLifeCycles},
	{"GET", restWorkflow + "/life-cycles/{id}/status", "since", restLifeCycleStatus},
	{"GET", restWorkflow + "/queues", "id systemName lifeCycleId lifeCycleName", restQueues},
	{"GET", restWorkflow + "/queues/{id}", "", restQueues},
	{"POST", restWorkflow + "/queues/{id}/work-items", "", restQueueItems},
	{"GET", restWorkflow + "/work-items/locations", "workItemType id", restLocations},
	{"GET", restWorkflow + "/work-items/history", "workItemType id lifeCycleId queueId startDate endDate", restHistory},
	{"GET", restWorkflow + "/work-items/actions", "workItemType id maxResults", restActions},
}

type rest struct {
	s     *service
	now   func() time.Time
	salt  [32]byte
	slots chan struct{}

	mu      sync.Mutex
	minute  int64
	count   map[[32]byte]int // calls of this minute per caller
	queries map[string]*heldQuery
}

func newRest(s *service) *rest {
	x := &rest{s: s, now: time.Now, slots: make(chan struct{}, s.cfg.Rest.Gleichzeitig), count: map[[32]byte]int{}, queries: map[string]*heldQuery{}}
	rand.Read(x.salt[:])
	return x
}

func (x *rest) routes(mux *http.ServeMux) {
	for _, route := range restRoutes {
		mux.HandleFunc(route.method+" "+route.path, func(w http.ResponseWriter, r *http.Request) { x.serve(w, r, route) })
	}
	mux.HandleFunc("/onbase/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "POST" {
			w.Header().Set("Allow", "GET, POST")
			sendProblem(w, problem{405, "This interface only reads: GET, and POST for queries."})
			return
		}
		sendProblem(w, problem{404, "No such resource."})
	})
}

// key: a caller as a number of its own, the password included: nobody gets at another one's queries
// or uses up their calls with only the name.
func (x *rest) key(who caller) (k [32]byte) {
	m := hmac.New(sha256.New, x.salt[:])
	fmt.Fprintf(m, "%d:%d:%s:%s", who.person, len(who.user), who.user, who.password)
	copy(k[:], m.Sum(nil))
	return k
}

func (x *rest) tooMany(who caller) bool {
	k := x.key(who)
	x.mu.Lock()
	defer x.mu.Unlock()
	if m := x.now().Unix() / 60; m != x.minute {
		x.minute, x.count = m, map[[32]byte]int{}
	}
	x.count[k]++
	return x.count[k] > x.s.cfg.Rest.ProMinute
}

func (x *rest) serve(w http.ResponseWriter, r *http.Request, route restRoute) {
	start := x.now()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	who, status := x.s.identify(r)
	ctx, cancel := context.WithTimeout(r.Context(), callLimit(x.s.cfg))
	defer cancel()
	var out reply
	var err error
	switch {
	case status == 401:
		h.Set("WWW-Authenticate", `Bearer realm="onbase"`)
		err = problem{401, "Unknown key."}
	case status != 0:
		h.Set("Retry-After", "10")
		err = problem{503, "The user management does not answer; the key could not be checked."}
	default:
		out, err = x.run(ctx, w, r, who, route)
	}
	note := ""
	code := out.status
	if code == 0 {
		code = 200
	}
	if err != nil {
		var p problem
		p, note = asProblem(ctx, err)
		code = p.status
		if code == 429 {
			h.Set("Retry-After", "60")
		}
		sendProblem(w, p)
	} else {
		for k, v := range out.header {
			h.Set(k, v)
		}
		data := out.data
		if data == nil {
			data, _ = json.Marshal(out.json)
			h.Set("Content-Type", "application/json")
		}
		h.Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(code)
		w.Write(data)
	}
	// the route's pattern, never the address itself: numbers of documents and customers stay out of the log
	x.s.log.Printf("REST %s %s -> %d %dms %s %s", route.method, route.path, code, x.now().Sub(start).Milliseconds(), who.label(), note)
}

func (x *rest) run(ctx context.Context, w http.ResponseWriter, r *http.Request, who caller, route restRoute) (reply, error) {
	if err := x.s.admit(who); err != nil {
		return reply{}, err
	}
	if x.tooMany(who) {
		return reply{}, problem{429, "Too many requests. Try again in a minute."}
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return reply{}, badRequest("The address cannot be read.")
	}
	for k := range params {
		if !strings.Contains(" "+route.params+" ", " "+k+" ") || k == "" || strings.Contains(k, " ") {
			return reply{}, badRequest("Unknown parameter in the address. Known here: %s.", nz2(route.params, "none"))
		}
	}
	var body []byte
	if route.method == "POST" {
		if body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, restBodyMax)); err != nil {
			return reply{}, problem{413, "The request is too large."}
		}
	}
	select {
	case x.slots <- struct{}{}:
		defer func() { <-x.slots }()
	default:
		return reply{}, problem{429, "Too many requests at once. Try again shortly."}
	}
	src, err := x.s.source(ctx, who) // signs in, always: also for what needs no query
	if err != nil {
		return reply{}, err
	}
	defer src.q.close()
	return route.do(x, &restCall{src, r, who, params, body})
}

func nz2(v, other string) string {
	if v == "" {
		return other
	}
	return v
}

// ---- reading the request ------------------------------------------------------------------------

func parseID(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, badRequest("An id is a whole number.")
	}
	return n, nil
}

func parseIDs(list []string) ([]int64, error) {
	if len(list) > idsMax {
		return nil, badRequest("At most %d ids at once.", idsMax)
	}
	var out []int64
	for _, v := range list {
		n, err := parseID(v)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// filter: the entries asked for – {id} in the path, or id / systemName as parameters.
func (c *restCall) filter() (f listFilter, one bool, err error) {
	if v := c.r.PathValue("id"); v != "" {
		n, err := parseID(v)
		return listFilter{ids: []int64{n}}, true, err
	}
	if c.params.Has("id") && c.params.Has("systemName") {
		return f, false, badRequest("id and systemName cannot be used together.")
	}
	if f.ids, err = parseIDs(c.params["id"]); err != nil {
		return f, false, err
	}
	f.names = c.params["systemName"]
	if len(f.names) > idsMax {
		return f, false, badRequest("At most %d names at once.", idsMax)
	}
	return f, false, nil
}

func (c *restCall) into(v any) error {
	dec := json.NewDecoder(bytes.NewReader(c.body))
	dec.DisallowUnknownFields() // a condition this interface does not know must not go unnoticed
	if err := dec.Decode(v); err != nil {
		if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return badRequest("Unknown field %s.", f)
		}
		return badRequest("The body is no valid JSON for this request.")
	}
	if dec.More() {
		return badRequest("The body is no valid JSON for this request.")
	}
	return nil
}

// ---- writing the answer -------------------------------------------------------------------------

// list: the rows as {"items": […]}, or the single one that was asked for. moreItems: the row limit cut it.
func (c *restCall) list(r result, err error, one bool, what string, item func(row []any) obj) (reply, error) {
	if err != nil {
		return reply{}, err
	}
	if one {
		if len(r.rows) == 0 {
			return reply{}, missing{"No such " + what + "."}
		}
		return reply{json: item(r.rows[0])}, nil
	}
	items := []obj{}
	for _, row := range r.rows {
		items = append(items, item(row))
	}
	return reply{json: itemsOf(items, r.more)}, nil
}

func itemsOf(items []obj, more bool) obj {
	o := obj{"items": items}
	if more {
		o["moreItems"] = true
	}
	return o
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return cell(v, 1<<20)
}

func named(r result, row []any, name string) obj {
	n := str(r.get(row, name))
	return obj{"id": idText(r.get(row, "number")), "name": n, "systemName": n}
}

// day and moment: ISO 8601 without a time zone; nil and OnBase's empty date stay out.
func day(v any) any {
	if t, ok := v.(time.Time); ok && t.Year() >= 1970 || ok && t.Year() > 1 && t.Year() < 1964 {
		return t.Format("2006-01-02")
	}
	return nil
}

func moment(v any) any {
	if t, ok := v.(time.Time); ok && t.Year() >= 1970 || ok && t.Year() > 1 && t.Year() < 1964 {
		return t.Format("2006-01-02T15:04:05")
	}
	return nil
}

// put: a field only when it has a value.
func put(o obj, k string, v any) {
	if v != nil && v != "" {
		o[k] = v
	}
}

var restTypeNames = map[int64]string{1: "Numeric20", 2: "Alphanumeric", 3: "Currency", 4: "Date", 5: "FloatingPoint", 6: "Numeric9",
	9: "DateTime", 10: "Alphanumeric", 11: "SpecificCurrency", 12: "Alphanumeric", 13: "Alphanumeric"}

// ---- types --------------------------------------------------------------------------------------

func restDocumentTypes(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	r, err := c.doctypes(f, nil, false)
	return c.list(r, err, one, "document type", func(row []any) obj { return documentType(r, row) })
}

func documentType(r result, row []any) obj {
	o := named(r, row, "doctype")
	put(o, "documentTypeGroupId", idText(r.get(row, "group_number")))
	return o
}

func restDocumentTypeGroups(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	r, err := c.doctypeGroups(f)
	return c.list(r, err, one, "document type group", func(row []any) obj { return named(r, row, "doctype_group") })
}

func restGroupTypes(_ *rest, c *restCall) (reply, error) {
	f, _, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	if g, err := c.doctypeGroups(f); err != nil || len(g.rows) == 0 {
		return c.list(g, err, true, "document type group", nil)
	}
	r, err := c.doctypes(listFilter{}, f.ids, false)
	return c.list(r, err, false, "", func(row []any) obj { return documentType(r, row) })
}

func restKeywordTypes(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	r, err := c.keywordTypes(f)
	return c.list(r, err, one, "keyword type", func(row []any) obj {
		o, t := named(r, row, "keyword"), toInt(r.get(row, "datatype"))
		put(o, "dataType", restTypeNames[t])
		if restTypeNames[t] == "Alphanumeric" {
			o["alphanumericSettings"] = obj{"storageOptions": map[bool]string{true: "DualTable", false: "SingleTable"}[t == 2 || t == 12]}
		}
		return o
	})
}

// restTypeKeywords: all of a document type's keyword types in one group (the database layer does not
// know the keyword type groups).
func restTypeKeywords(_ *rest, c *restCall) (reply, error) {
	f, _, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	if d, err := c.doctypes(f, nil, false); err != nil || len(d.rows) == 0 {
		return c.list(d, err, true, "document type", nil)
	}
	r, err := c.doctypeKeywords(listFilter{}, idText(f.ids[0]))
	if err != nil {
		return reply{}, err
	}
	types := []obj{}
	for _, row := range r.rows {
		types = append(types, obj{"id": idText(r.get(row, "number"))})
	}
	return reply{json: itemsOf([]obj{{"keywordTypes": types}}, r.more)}, nil
}

func (c *restCall) groupTables() ([]groupTable, bool, error) {
	v := c.r.PathValue("id")
	if c.may.limited { // which groups belong to allowed types the database layer does not know
		return nil, v != "", missing{"No such keyword type group."}
	}
	if v == "" {
		return c.layout().groups, false, nil
	}
	n, err := parseID(v)
	if err != nil {
		return nil, true, err
	}
	g, ok := c.layout().group(n)
	if !ok {
		return nil, true, missing{"No such keyword type group."}
	}
	return []groupTable{g}, true, nil
}

func restKeywordGroups(_ *rest, c *restCall) (reply, error) {
	list, one, err := c.groupTables()
	if err != nil || len(list) == 0 {
		return reply{json: itemsOf([]obj{}, false)}, err
	}
	var nums []int64
	for _, g := range list {
		nums = append(nums, g.num)
	}
	names, err := c.groupNames(nums)
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for _, g := range list {
		items = append(items, obj{"id": idText(g.num), "name": names[g.num], "systemName": names[g.num],
			"storageType": map[bool]string{true: "MultiInstance", false: "SingleInstance"}[g.multi]})
	}
	if one {
		return reply{json: items[0]}, nil
	}
	return reply{json: itemsOf(items, false)}, nil
}

func restGroupKeywords(_ *rest, c *restCall) (reply, error) {
	list, _, err := c.groupTables()
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for _, n := range list[0].order() {
		items = append(items, obj{"id": idText(n)})
	}
	return reply{json: itemsOf(items, false)}, nil
}

func restFileTypes(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	r, err := c.fileTypes(f)
	return c.list(r, err, one, "file type", func(row []any) obj { return named(r, row, "file_type") })
}

// ---- the document query -------------------------------------------------------------------------

type queryKeyword struct {
	Type     string `json:"typeId"`
	Value    string `json:"value"`
	Operator string `json:"operator"`
	Relation string `json:"relation"`
}

type queryColumn struct {
	Kind    string `json:"displayColumnType"`
	Keyword string `json:"keywordTypeId"`
}

type documentQuery struct {
	Types []struct {
		Type string   `json:"type"`
		IDs  []string `json:"ids"`
	} `json:"queryType"`
	Max      int            `json:"maxResults"`
	Keywords []queryKeyword `json:"queryKeywordCollection"`
	Dates    []struct {
		Start string `json:"start"`
		End   string `json:"end"`
	} `json:"documentDateRangeCollection"`
	Columns []queryColumn `json:"userDisplayColumns"`
	// not in the original
	Customer string `json:"customerNumber"`
	Sort     string `json:"sort"`
	Skip     int    `json:"skip"`
}

// heldQuery: a query between its two calls. Only the request is kept, never a result; it ends after
// ten minutes and belongs to the caller who made it.
type heldQuery struct {
	owner [32]byte
	at    time.Time
	query documentQuery
}

var operators = map[string]string{"": "pattern", "Equal": "pattern", "Literal": "exact", "LessThan": "lt", "LessThanEqual": "at_most",
	"GreaterThan": "gt", "GreaterThanEqual": "at_least"}

// the columns a query can show besides keywords: where they come from, heading, data type
var attributes = map[string][3]string{
	"DocumentId": {"itemnum", "Document Handle", "Numeric20"}, "DocumentName": {"title", "Document Name", "Alphanumeric"},
	"DocumentDate": {"document_date", "Document Date", "Date"}, "ArchivalDate": {"stored", "Date Stored", "DateTime"},
	"AuthorId": {"stored_by_number", "Author", "Numeric20"}, "DocumentTypeName": {"doctype", "Document Type", "Alphanumeric"},
	"DocumentTypeGroup": {"group_number", "Document Type Group", "Numeric20"},
}

// conditions turns a query into the shared layer's conditions; it asks the database for the keyword types.
func (c *restCall) conditions(q documentQuery) (conds []string, args []any, show []keyword, err error) {
	var f docFilter
	if len(q.Types) == 0 && q.Customer == "" {
		return nil, nil, nil, badRequest("queryType is missing: which document types or groups to search.")
	}
	if _, ok := docSorts[q.Sort]; !ok || q.Skip < 0 {
		return nil, nil, nil, badRequest("sort is newest, oldest or stored; skip is not negative.")
	}
	var any []string
	for _, t := range q.Types {
		ids, err := parseIDs(t.IDs)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(ids) == 0 {
			return nil, nil, nil, badRequest("queryType without ids.")
		}
		f = docFilter{}
		switch t.Type {
		case "DocumentType":
			f.types = ids
		case "DocumentTypeGroup":
			f.groups = ids
		default:
			return nil, nil, nil, badRequest("queryType is DocumentType or DocumentTypeGroup; custom queries are not supported.")
		}
		one, _, _ := f.where()
		any = append(any, one...)
	}
	if len(any) > 0 {
		conds = append(conds, "("+strings.Join(any, " OR ")+")")
	}

	if len(q.Dates) > 20 || len(q.Keywords) > 20 {
		return nil, nil, nil, badRequest("At most 20 keywords and 20 date ranges.")
	}
	any = nil
	for _, d := range q.Dates {
		one, a, err := docFilter{from: d.Start, to: d.End}.where()
		if err != nil {
			return nil, nil, nil, err
		}
		if len(one) > 0 {
			any, args = append(any, "("+strings.Join(one, " AND ")+")"), append(args, a...)
		}
	}
	if len(any) > 0 {
		conds = append(conds, "("+strings.Join(any, " OR ")+")")
	}

	any = nil
	or := len(q.Keywords) > 1 && q.Keywords[1].Relation == "Or"
	for i, w := range q.Keywords {
		mode, ok := operators[w.Operator]
		if !ok {
			return nil, nil, nil, badRequest("operator is Equal, Literal, LessThan, LessThanEqual, GreaterThan or GreaterThanEqual.")
		}
		switch {
		case w.Relation != "" && w.Relation != "And" && w.Relation != "Or":
			return nil, nil, nil, badRequest("relation is And or Or.")
		case i > 0 && (w.Relation == "Or") != or:
			return nil, nil, nil, badRequest("And and Or cannot be mixed in one query.")
		}
		k, err := c.keywordByID(w.Type)
		if err != nil {
			return nil, nil, nil, err
		}
		cond, a, err := k.exists(c.schema(), w.Value, mode)
		if err != nil {
			return nil, nil, nil, err
		}
		any, args = append(any, cond), append(args, a...)
	}
	if len(any) > 0 {
		conds = append(conds, "("+strings.Join(any, map[bool]string{true: " OR ", false: " AND "}[or])+")")
	}

	if q.Customer != "" {
		cond, a, err := c.customer(q.Customer)
		if err != nil {
			return nil, nil, nil, err
		}
		conds, args = append(conds, cond), append(args, a...)
	}

	if len(q.Columns) > 20 {
		return nil, nil, nil, badRequest("At most 20 columns.")
	}
	for _, col := range q.Columns {
		if col.Kind == "Keyword" {
			k, err := c.keywordByID(col.Keyword)
			if err != nil {
				return nil, nil, nil, err
			}
			show = append(show, k)
		} else if attributes[col.Kind][0] == "" {
			return nil, nil, nil, badRequest("displayColumnType is not supported.")
		}
	}
	if len(show) > showMax {
		return nil, nil, nil, badRequest("At most %d keyword columns.", showMax)
	}
	if q.Max < 0 {
		return nil, nil, nil, badRequest("maxResults must not be negative.")
	}
	return conds, args, show, nil
}

func (c *restCall) keywordByID(id string) (keyword, error) {
	if _, err := parseID(id); err != nil {
		return keyword{}, badRequest("A keyword type's id is a whole number.")
	}
	k, err := c.keyword(id)
	var r refused
	if errors.As(err, &r) {
		return k, badRequest("No keyword type %s.", id)
	}
	return k, err
}

// restCreateQuery: two calls as in the original – and so a customer's number or name stands in a body,
// never in an address that proxies write down.
func restCreateQuery(x *rest, c *restCall) (reply, error) {
	var q documentQuery
	if err := c.into(&q); err != nil {
		return reply{}, err
	}
	if _, _, _, err := c.conditions(q); err != nil {
		return reply{}, err
	}
	if len(q.Columns) == 0 {
		q.Columns = []queryColumn{{Kind: "DocumentName"}}
	}
	b := make([]byte, 16)
	rand.Read(b)
	id, owner, now := hex.EncodeToString(b), x.key(c.who), x.now()
	x.mu.Lock()
	defer x.mu.Unlock()
	mine, oldest := 0, ""
	for k, h := range x.queries {
		if now.Sub(h.at) >= queryAge {
			delete(x.queries, k)
		} else if h.owner == owner {
			mine++
			if oldest == "" || h.at.Before(x.queries[oldest].at) {
				oldest = k
			}
		}
	}
	if mine >= queriesEach {
		delete(x.queries, oldest)
	}
	if len(x.queries) >= queriesAll {
		return reply{}, problem{429, "Too many open queries. Try again later."}
	}
	x.queries[id] = &heldQuery{owner, now, q}
	return reply{status: 201, json: obj{"id": id}, header: map[string]string{"Location": restCore + "/documents/queries/" + id + "/results"}}, nil
}

func (x *rest) held(c *restCall) (documentQuery, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	h := x.queries[c.r.PathValue("query")]
	if h == nil || h.owner != x.key(c.who) || x.now().Sub(h.at) >= queryAge {
		return documentQuery{}, missing{"No such query, or it is over ten minutes old: create it again."}
	}
	return h.query, nil
}

func restQueryResults(x *rest, c *restCall) (reply, error) {
	q, err := x.held(c)
	if err != nil {
		return reply{}, err
	}
	conds, args, show, err := c.conditions(q)
	if err != nil {
		return reply{}, err
	}
	max := q.Max
	if max == 0 {
		max = c.c.Grenzen.Zeilen
	}
	r, err := c.documents(docList{conds: conds, args: args, max: min(max, c.c.Grenzen.ZeilenMax), skip: q.Skip, sort: q.Sort, show: show})
	keywordsAt := len(r.cols) - len(show)
	out, err := c.list(r, err, false, "", func(row []any) obj {
		cols := []obj{}
		k := 0
		for i, col := range q.Columns {
			var v any
			switch col.Kind {
			case "Keyword":
				if keywordsAt+k < len(row) {
					v = row[keywordsAt+k]
				}
				k++
			case "DocumentDate":
				v = day(r.get(row, "document_date"))
			case "ArchivalDate":
				v = moment(r.get(row, "stored"))
			default:
				v = r.get(row, attributes[col.Kind][0])
			}
			values := []string{}
			if t := str(v); t != "" {
				values = append(values, t)
				if col.Kind == "Keyword" {
					values = strings.Split(t, "; ")
				}
			}
			cols = append(cols, obj{"index": strconv.Itoa(i), "values": values})
		}
		return obj{"id": idText(r.get(row, "itemnum")), "displayColumns": cols}
	})
	if err == nil && len(r.rows) == 0 && q.Skip == 0 {
		c.explain(q, out.json.(obj))
	}
	return out, err
}

// explain: why a customer has no documents here, as for the tools.
func (c *restCall) explain(q documentQuery, o obj) {
	if q.Customer == "" {
		return
	}
	if cond, a, err := c.customer(q.Customer); err == nil {
		put(o, "note", strings.TrimPrefix(c.emptyNote(cond, a), "Note: "))
	}
}

// restQueryCount: how many documents per document type, without listing them.
func restQueryCount(x *rest, c *restCall) (reply, error) {
	q, err := x.held(c)
	if err != nil {
		return reply{}, err
	}
	conds, args, show, err := c.conditions(q)
	if err != nil {
		return reply{}, err
	}
	if id := c.params.Get("keywordTypeId"); id != "" {
		k, err := c.keywordByID(id)
		if err != nil {
			return reply{}, err
		}
		r, _, err := c.perValue(conds, args, k, show)
		return c.list(r, err, false, "", func(row []any) obj {
			o := obj{"value": str(r.get(row, "value")), "itemCount": toInt(r.get(row, "documents"))}
			put(o, "sum", str(r.get(row, "total")))
			return o
		})
	}
	r, err := c.overview(conds, args)
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	total := int64(0)
	for _, row := range r.rows {
		n := toInt(r.get(row, "documents"))
		total += n
		o := obj{"documentTypeName": str(r.get(row, "doctype")), "itemCount": n}
		put(o, "newestDocumentDate", day(r.get(row, "newest")))
		put(o, "oldestDocumentDate", day(r.get(row, "oldest")))
		items = append(items, o)
	}
	out := itemsOf(items, r.more)
	out["itemCount"] = total
	if len(items) > 0 {
		sums, err := c.sums(conds, args, show)
		if err != nil {
			return reply{}, err
		}
		if len(sums.rows) > 0 {
			list := []obj{}
			for _, row := range sums.rows {
				list = append(list, obj{"keywordTypeName": str(row[0]), "sum": str(row[1]), "valueCount": toInt(row[2])})
			}
			out["sums"] = list
		}
	}
	if len(items) == 0 {
		c.explain(q, out)
	}
	return reply{json: out}, nil
}

// restQueryWorkflows: through which workflows the documents found went, and where they are now.
func restQueryWorkflows(x *rest, c *restCall) (reply, error) {
	q, err := x.held(c)
	if err != nil {
		return reply{}, err
	}
	conds, args, _, err := c.conditions(q)
	if err != nil {
		return reply{}, err
	}
	max := q.Max
	if max == 0 {
		max = c.c.Grenzen.Zeilen
	}
	r, err := c.customerWorkflows(conds, args, min(max, c.c.Grenzen.ZeilenMax))
	return c.list(r, err, false, "", func(row []any) obj {
		o := obj{"id": idText(r.get(row, "itemnum")), "name": str(r.get(row, "title")), "documentTypeName": str(r.get(row, "doctype")),
			"lifeCycleName": str(r.get(row, "workflow")), "open": str(r.get(row, "status")) == "open", "lastQueueName": str(r.get(row, "last_queue")),
			"stepCount": toInt(r.get(row, "steps"))}
		put(o, "currentQueueName", str(r.get(row, "waiting_in")))
		put(o, "startDate", moment(r.get(row, "started")))
		put(o, "lastMovementDate", moment(r.get(row, "last_movement")))
		return o
	})
}

func restQueryColumns(x *rest, c *restCall) (reply, error) {
	q, err := x.held(c)
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for i, col := range q.Columns {
		if col.Kind == "Keyword" {
			k, err := c.keywordByID(col.Keyword)
			if err != nil {
				return reply{}, err
			}
			items = append(items, obj{"index": i, "type": "Keyword", "heading": k.name, "keywordTypeId": col.Keyword})
			continue
		}
		a := attributes[col.Kind]
		items = append(items, obj{"index": i, "type": "Attribute", "heading": a[1], "dataType": a[2]})
	}
	return reply{json: itemsOf(items, false)}, nil
}

// ---- documents ----------------------------------------------------------------------------------

func documentStatus(n int64) string {
	switch n {
	case 0:
		return "Active"
	case 16:
		return "Deleted"
	}
	return "Inactive"
}

func documentObject(r result, row []any, status int64) obj {
	o := obj{"id": idText(r.get(row, "itemnum")), "typeId": idText(r.get(row, "doctype_number")), "name": str(r.get(row, "title")),
		"status": documentStatus(status)}
	put(o, "createdByUserId", idText(r.get(row, "stored_by_number")))
	put(o, "storedDate", moment(r.get(row, "stored")))
	put(o, "documentDate", day(r.get(row, "document_date")))
	return o
}

func restDocuments(_ *rest, c *restCall) (reply, error) {
	ids, err := parseIDs(c.params["id"])
	if err != nil {
		return reply{}, err
	}
	if len(ids) == 0 {
		return reply{}, badRequest("Which documents? Add id, or use documents/queries to search.")
	}
	r, err := c.documents(docList{conds: []string{inList("i.itemnum", ids)}, max: len(ids)})
	return c.list(r, err, false, "", func(row []any) obj { return documentObject(r, row, 0) })
}

func (c *restCall) one() (int64, result, []any, error) {
	id, err := parseID(c.r.PathValue("id"))
	if err != nil {
		return 0, result{}, nil, err
	}
	r, row, err := c.document(id)
	return id, r, row, err
}

func restDocument(_ *rest, c *restCall) (reply, error) {
	_, r, row, err := c.one()
	if err != nil {
		return reply{}, err
	}
	return reply{json: documentObject(r, row, toInt(r.get(row, "status")))}, nil
}

func restDocumentKeywords(_ *rest, c *restCall) (reply, error) {
	id, r, row, err := c.one()
	if err != nil {
		return reply{}, err
	}
	values, err := c.documentKeywords(id, toInt(r.get(row, "doctype_number")))
	if err != nil {
		return reply{}, err
	}
	types := []obj{}
	last := int64(-1)
	for _, v := range values {
		if v.num != last { // the values come sorted by type
			types = append(types, obj{"typeId": idText(v.num), "values": []obj{}})
			last = v.num
		}
		value := v.value
		if v.datatype == 9 {
			value = strings.Replace(value, " ", "T", 1)
		}
		t := types[len(types)-1]
		t["values"] = append(t["values"].([]obj), obj{"value": value})
	}
	items := []obj{{"keywords": types}}
	groups, err := c.documentGroups(id)
	if err != nil {
		return reply{}, err
	}
	for _, g := range groups {
		for n, row := range g.rows {
			list := []obj{}
			for i, v := range row {
				if v != "" {
					if g.keywords[i].datatype == 9 {
						v = strings.Replace(v, " ", "T", 1)
					}
					list = append(list, obj{"typeId": idText(g.keywords[i].num), "values": []obj{{"value": v}}})
				}
			}
			o := obj{"typeGroupId": idText(g.num), "keywords": list}
			if g.multi {
				o["groupId"] = idText(g.records[n])
			}
			items = append(items, o)
		}
	}
	return reply{json: itemsOf(items, false)}, nil
}

// revision: »latest« or a revision's number.
func (c *restCall) revision() (int64, error) {
	v := c.r.PathValue("revision")
	if v == "latest" {
		return latest, nil
	}
	return parseID(v)
}

func restRevisions(_ *rest, c *restCall) (reply, error) {
	id, _, _, err := c.one()
	if err != nil {
		return reply{}, err
	}
	r, err := c.revisions(id)
	return c.list(r, err, false, "", func(row []any) obj {
		n := toInt(r.get(row, "revision"))
		return obj{"id": idText(n), "revisionNumber": n}
	})
}

// restText has no counterpart in the original: the text of a file, as onbase_document_text gives it.
func restText(_ *rest, c *restCall) (reply, error) {
	if !c.c.OnBase.InhalteLesen {
		return reply{}, errContentOff
	}
	id, err := parseID(c.r.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	rev, err := c.revision()
	if err != nil {
		return reply{}, err
	}
	at := map[string]int64{"pages": 1, "pdfPage": 1}
	for k := range at {
		if c.params.Has(k) {
			if at[k], err = parseID(c.params.Get(k)); err != nil {
				return reply{}, err
			}
			at[k] = max(1, min(at[k], 1<<30))
		}
	}
	if _, _, _, err := c.one(); err != nil {
		return reply{}, err
	}
	files, err := c.files(id, rev, c.c.Grenzen.ZeilenMax)
	if err != nil {
		return reply{}, err
	}
	if at["pages"] > int64(len(files.rows)) {
		return reply{}, missing{"No such file."}
	}
	text, err := documentText(c.source, id, rev, toInt(files.get(files.rows[at["pages"]-1], "page")), int(at["pdfPage"]), false)
	if err != nil {
		var r refused
		if errors.As(err, &r) { // a scan, a protected file …: the request was right, the file has no text to give
			return reply{}, problem{422, r.text}
		}
		return reply{}, err
	}
	return reply{json: obj{"text": text}}, nil
}

var errContentOff = problem{403, "This connector does not read document files (onbase.inhalte_lesen is off)."}

func restRenditions(_ *rest, c *restCall) (reply, error) {
	id, _, _, err := c.one()
	if err != nil {
		return reply{}, err
	}
	rev, err := c.revision()
	if err != nil {
		return reply{}, err
	}
	r, err := c.files(id, rev, c.c.Grenzen.ZeilenMax)
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	at := map[string]int{}
	for _, row := range r.rows {
		t := idText(r.get(row, "file_type_number"))
		if _, ok := at[t]; !ok {
			at[t] = len(items)
			items = append(items, obj{"fileTypeId": t, "pageCount": 0, "noteCount": int64(0)})
		}
		o := items[at[t]]
		o["pageCount"] = o["pageCount"].(int) + 1
		o["noteCount"] = o["noteCount"].(int64) + toInt(r.get(row, "notes"))
	}
	return reply{json: itemsOf(items, r.more)}, nil
}

func restContent(_ *rest, c *restCall) (reply, error) {
	if !c.c.OnBase.InhalteLesen {
		return reply{}, errContentOff
	}
	id, _, _, err := c.one()
	if err != nil {
		return reply{}, err
	}
	want := c.r.PathValue("type")
	if want != "default" {
		if _, err := parseID(want); err != nil {
			return reply{}, err
		}
	}
	rev, err := c.revision()
	if err != nil {
		return reply{}, err
	}
	r, err := c.files(id, rev, c.c.Grenzen.ZeilenMax)
	if err != nil {
		return reply{}, err
	}
	var pages []int64
	for _, row := range r.rows {
		t := idText(r.get(row, "file_type_number"))
		if want == "default" { // the first file's type
			want = t
		}
		if t == want {
			pages = append(pages, toInt(r.get(row, "page")))
		}
	}
	n := 1
	switch p := c.params.Get("pages"); {
	case len(pages) == 0:
		return reply{}, missing{"No such file."}
	case c.params.Has("pages"):
		if n, err = strconv.Atoi(p); err != nil || n < 1 || n > len(pages) {
			return reply{}, missing{fmt.Sprintf("pages is one number from 1 to %d here.", len(pages))}
		}
	case len(pages) > 1:
		return reply{}, badRequest("This document consists of %d files: ask for each with pages=1 to pages=%d.", len(pages), len(pages))
	}
	f, err := c.storedFile(id, rev, pages[n-1])
	if err != nil {
		return reply{}, err
	}
	data, cut, err := f.read(c.c.OnBase.DateiMax)
	if err != nil {
		return reply{}, err
	}
	if cut {
		return reply{}, problem{413, fmt.Sprintf("The file is larger than this interface hands out (%d bytes).", c.c.OnBase.DateiMax)}
	}
	seen := http.DetectContentType(data)
	tiff := bytes.HasPrefix(data, []byte("II*\x00")) || bytes.HasPrefix(data, []byte("MM\x00*"))
	if f.compress != 0 && !tiff && !looksLikeText(decode(data)) && (seen == "application/octet-stream" || seen == "application/x-gzip") {
		return reply{}, problem{422, "The file lies compressed or encrypted on OnBase's storage and cannot be handed out."}
	}
	kind := f.mime
	if !regexp.MustCompile(`^[\w.+-]+/[\w.+-]+$`).MatchString(kind) {
		if kind = seen; tiff {
			kind = "image/tiff"
		}
	}
	return reply{data: data, header: map[string]string{"Content-Type": kind, "Content-Disposition": "attachment", "X-Item-Count": strconv.Itoa(len(pages))}}, nil
}

// ---- workflow -----------------------------------------------------------------------------------

func restLifeCycles(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	r, err := c.workflows(f, false)
	return c.list(r, err, one, "life cycle", func(row []any) obj { return named(r, row, "workflow") })
}

// restLifeCycleStatus has no counterpart in the original: per queue what waits, since when, how long it takes.
func restLifeCycleStatus(_ *rest, c *restCall) (reply, error) {
	f, _, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	since, err := sinceDay(c.params.Get("since"))
	if err != nil {
		return reply{}, err
	}
	l, err := c.workflows(f, false)
	if err != nil || len(l.rows) == 0 {
		return c.list(l, err, true, "life cycle", nil)
	}
	r, err := c.workflowStatus([]workflow{{num: f.ids[0]}}, since)
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for _, row := range r.rows {
		o := obj{"queueName": str(r.get(row, "queue")), "workItemCount": toInt(r.get(row, "in_queue_now")), "entriesSince": toInt(r.get(row, "entries_since"))}
		put(o, "oldestEntryDate", moment(r.get(row, "oldest_waiting_since")))
		if h, err := strconv.ParseFloat(str(r.get(row, "avg_hours_in_queue")), 64); err == nil {
			o["averageHours"] = h
		}
		items = append(items, o)
	}
	out := itemsOf(items, r.more)
	out["since"] = since.Format("2006-01-02")
	return reply{json: out}, nil
}

func queueObject(r result, row []any) obj {
	o := named(r, row, "queue")
	o["lifeCycleId"], o["sequence"] = idText(r.get(row, "workflow_number")), toInt(r.get(row, "sequence"))
	return o
}

func restQueues(_ *rest, c *restCall) (reply, error) {
	f, one, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	var l listFilter
	if c.params.Has("lifeCycleId") {
		if l.ids, err = parseIDs(c.params["lifeCycleId"]); err != nil {
			return reply{}, err
		}
	}
	l.names = c.params["lifeCycleName"]
	r, err := c.queues(f, l)
	return c.list(r, err, one, "queue", func(row []any) obj { return queueObject(r, row) })
}

func restQueueItems(_ *rest, c *restCall) (reply, error) {
	body := struct {
		Type   string `json:"queryType"`
		Filter bool   `json:"applyDefaultFilter"`
		Max    int    `json:"maxResults"`
		Days   int    `json:"minimumDays"` // not in the original
	}{}
	if len(bytes.TrimSpace(c.body)) > 0 {
		if err := c.into(&body); err != nil {
			return reply{}, err
		}
	}
	switch {
	case body.Type != "" && body.Type != "CurrentUserWorkItems":
		return reply{}, badRequest("queryType is CurrentUserWorkItems.")
	case body.Filter:
		return reply{}, badRequest("Filters of a queue are not supported: applyDefaultFilter is false.")
	case body.Max < 0 || body.Days < 0:
		return reply{}, badRequest("maxResults and minimumDays must not be negative.")
	}
	f, _, err := c.filter()
	if err != nil {
		return reply{}, err
	}
	q, err := c.queues(f, listFilter{})
	if err != nil || len(q.rows) == 0 {
		return c.list(q, err, true, "queue", nil)
	}
	var wf []workflow // a queue can belong to several life cycles
	for _, row := range q.rows {
		wf = append(wf, workflow{num: toInt(q.get(row, "workflow_number"))})
	}
	max := body.Max
	if max == 0 {
		max = c.c.Grenzen.Zeilen
	}
	conds, args := []string{inList("w.statenum", f.ids)}, []any(nil)
	if body.Days > 0 {
		conds, args = append(conds, "w.entrytime <= DATEADD(day, ?, GETDATE())"), []any{int64(-body.Days)}
	}
	r, err := c.queueDocuments(wf, conds, args, min(max, c.c.Grenzen.ZeilenMax))
	return c.list(r, err, false, "", func(row []any) obj {
		o := obj{"id": idText(r.get(row, "itemnum")), "workItemType": "Document"}
		put(o, "entryDate", moment(r.get(row, "in_queue_since")))
		return o
	})
}

// stays: the history of the document in ?id=, which must exist.
func (c *restCall) stays() (result, error) {
	if t := c.params.Get("workItemType"); t != "Document" {
		return result{}, badRequest("workItemType is Document.")
	}
	id, err := parseID(c.params.Get("id"))
	if err != nil {
		return result{}, err
	}
	if _, _, err := c.document(id); err != nil {
		return result{}, err
	}
	return c.history(id)
}

func stay(r result, row []any) obj {
	o := obj{"lifeCycleId": idText(r.get(row, "workflow_number")), "queueId": idText(r.get(row, "queue_number"))}
	put(o, "entryDate", moment(r.get(row, "entered")))
	put(o, "entryUserId", idText(r.get(row, "moved_in_by_number")))
	if left := moment(r.get(row, "left_at")); left != nil {
		o["exitDate"] = left
		put(o, "exitUserId", idText(r.get(row, "moved_on_by_number")))
	}
	return o
}

func restLocations(_ *rest, c *restCall) (reply, error) {
	r, err := c.stays()
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for _, row := range r.rows {
		if s := stay(r, row); s["exitDate"] == nil {
			items = append(items, obj{"lifeCycleId": s["lifeCycleId"], "queueId": s["queueId"]})
		}
	}
	return reply{json: itemsOf(items, r.more)}, nil
}

// restActions has no counterpart in the original: the newest entries of Workflow's log for a document.
func restActions(_ *rest, c *restCall) (reply, error) {
	if t := c.params.Get("workItemType"); t != "Document" {
		return reply{}, badRequest("workItemType is Document.")
	}
	id, err := parseID(c.params.Get("id"))
	if err != nil {
		return reply{}, err
	}
	n := int64(c.c.Grenzen.Zeilen)
	if c.params.Has("maxResults") {
		if n, err = parseID(c.params.Get("maxResults")); err != nil {
			return reply{}, err
		}
	}
	if _, _, err := c.document(id); err != nil {
		return reply{}, err
	}
	r, err := c.actions(id, int(max(1, min(n, int64(c.c.Grenzen.ZeilenMax)))))
	return c.list(r, err, false, "", func(row []any) obj {
		o := obj{"objectType": toInt(r.get(row, "step_type"))}
		put(o, "logDate", moment(r.get(row, "at")))
		for field, col := range map[string]string{"lifeCycleName": "workflow", "queueName": "queue", "objectName": "step", "userName": "by_user", "message": "message"} {
			put(o, field, str(r.get(row, col)))
		}
		return o
	})
}

func restHistory(_ *rest, c *restCall) (reply, error) {
	var from, to time.Time
	var err error
	if v := c.params.Get("startDate"); v != "" {
		if from, _, err = parseMoment(v); err != nil {
			return reply{}, err
		}
	}
	if v := c.params.Get("endDate"); v != "" {
		if _, to, err = parseMoment(v); err != nil {
			return reply{}, err
		}
	}
	for _, k := range []string{"lifeCycleId", "queueId"} {
		if c.params.Has(k) {
			if _, err := parseID(c.params.Get(k)); err != nil {
				return reply{}, err
			}
		}
	}
	r, err := c.stays()
	if err != nil {
		return reply{}, err
	}
	items := []obj{}
	for _, row := range r.rows {
		s := stay(r, row)
		in, _ := r.get(row, "entered").(time.Time)
		if (c.params.Has("lifeCycleId") && s["lifeCycleId"] != c.params.Get("lifeCycleId")) || (c.params.Has("queueId") && s["queueId"] != c.params.Get("queueId")) ||
			in.Before(from) || (!to.IsZero() && !in.Before(to)) {
			continue
		}
		items = append(items, s)
	}
	return reply{json: itemsOf(items, r.more)}, nil
}
