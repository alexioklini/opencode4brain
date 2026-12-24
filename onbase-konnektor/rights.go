package main

// What a caller may see. One place for both ways in (MCP and REST): service.source asks for the rights
// once per call, and every query of the shared layer (source.go) carries them. Without
// zugriff in the settings everybody who gets through the sign-in sees everything; with it zugriff.go
// puts the rights of the person's teams in.

import (
	"slices"
	"strconv"
	"strings"
)

// caller: who asks, as far as the connector knows.
type caller struct {
	person         int64 // the LLM router's user, 0 without dienst.router
	user, password string
	teams          []string // the names of the person's teams, from the router
}

type rights struct {
	limited   bool // false: everything
	doctypes  []int64
	workflows []int64
	// keyed: what groups with security keywords add – these document types, but only the documents whose
	// condition holds. doctypes has the types that are free of any.
	keyed  []keyedTypes
	free   bool // onbase_query and the lists of tables and columns; only counts when limited
	closed bool // everything, but no free queries
}

type keyedTypes struct {
	doctypes []int64
	where    string // on a document's number, written %[1]s
}

// types: every document type of which the caller may see at least some documents.
func (r rights) types() []int64 {
	out := append([]int64{}, r.doctypes...)
	for _, k := range r.keyed {
		out = append(out, k.doctypes...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// of: the condition on one document, by its type and its number.
func (r rights) of(typ, item string) string {
	if len(r.keyed) == 0 {
		return inList(typ, r.doctypes)
	}
	parts := []string{inList(typ, r.doctypes)}
	for _, k := range r.keyed {
		parts = append(parts, "("+inList(typ, k.doctypes)+" AND "+strings.ReplaceAll(k.where, "%[1]s", item)+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func everything(caller) (rights, error) { return rights{}, nil }

func inList(column string, ids []int64) string {
	if len(ids) == 0 {
		return "1 = 0"
	}
	s := make([]string, len(ids))
	for i, n := range ids {
		s[i] = strconv.FormatInt(n, 10)
	}
	return column + " IN (" + strings.Join(s, ", ") + ")"
}

// The conditions hold numbers only, no parameters, so they fit into any query. "" without a limit.

func (r rights) docs(column string) string { // column: a document type's number; of a document (itemdata i) or of the type itself
	if !r.limited {
		return ""
	}
	if column == "i.itemtypenum" {
		return r.of(column, "i.itemnum")
	}
	return inList(column, r.types())
}

func (r rights) docsOf(schema, column string) string { // column: a document's number
	if !r.limited {
		return ""
	}
	return "EXISTS (SELECT 1 FROM " + schema + ".itemdata ri WHERE ri.itemnum = " + column + " AND " + r.of("ri.itemtypenum", "ri.itemnum") + ")"
}

func (r rights) flows(column string) string { // column: a workflow's number
	if !r.limited {
		return ""
	}
	return inList(column, r.workflows)
}

func (r rights) query() bool { return (!r.limited && !r.closed) || r.free }

// and joins conditions, leaving out empty ones; all of them with a leading AND.
func and(conds ...string) string {
	var b strings.Builder
	for _, c := range conds {
		c = strings.TrimPrefix(c, " AND ")
		if c != "" {
			b.WriteString(" AND " + c)
		}
	}
	return b.String()
}
