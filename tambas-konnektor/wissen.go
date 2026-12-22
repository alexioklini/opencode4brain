package main

// tambas_wissen: the searchable sections of wissen/sections.md (each starts with »## « and its
// search words). Headings weigh more than the text; the best few come back whole, the next ones
// as headings only.

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const (
	wissenWhole = 3     // sections returned whole
	wissenMore  = 8     // further headings named
	wissenMax   = 16000 // characters returned at most
)

type section struct{ head, text string }

var sections = splitSections(sectionsText)

func splitSections(s string) []section {
	var out []section
	for _, part := range strings.Split("\n"+s, "\n## ") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		head, _, _ := strings.Cut(part, "\n")
		out = append(out, section{strings.TrimSpace(head), "## " + part})
	}
	return out
}

func words(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '$' && r != '_' })
	out := f[:0]
	for _, w := range f {
		if len([]rune(w)) >= 2 {
			out = append(out, w)
		}
	}
	return out
}

func lookup(query string) string {
	q := words(query)
	if len(q) == 0 {
		return "Give words to look for, e.g. a table (KP), a business term (Ertrag, Depot) or a code table ($C)."
	}
	type hit struct {
		i     int
		score int
	}
	var hits []hit
	for i, s := range sections {
		head, body := strings.ToLower(s.head), strings.ToLower(s.text)
		headWords := map[string]bool{}
		for _, w := range words(s.head) {
			headWords[w] = true
		}
		score := 0
		for _, w := range q {
			switch {
			case headWords[w]:
				score += 20
			case strings.Contains(head, w):
				score += 8
			}
			score += min(strings.Count(body, w), 10)
		}
		if score > 0 {
			hits = append(hits, hit{i, score})
		}
	}
	if len(hits) == 0 {
		return fmt.Sprintf("Nothing found for %q. Try another word (table name, German business term) or tambas_tables / tambas_columns.", query)
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	var b strings.Builder
	n := 0
	for _, h := range hits {
		if n == wissenWhole {
			break
		}
		t := sections[h.i].text
		if b.Len()+len(t) > wissenMax && n > 0 {
			break
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(t)
		n++
	}
	if rest := hits[n:]; len(rest) > 0 {
		b.WriteString("\n\nAlso found (ask for one by its name):")
		for i, h := range rest {
			if i == wissenMore {
				break
			}
			b.WriteString("\n- " + sections[h.i].head)
		}
	}
	return b.String()
}
