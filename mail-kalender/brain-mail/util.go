package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	blankLines = regexp.MustCompile(`\n[ \t]*\n([ \t]*\n)+`)
	spaces     = regexp.MustCompile(`[ \t\x{00a0}]+`)
)

// cleanText: line ends as \n, no runs of blank lines or spaces, no control characters.
func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || r == 0x200b || r == 0xfeff {
			return -1
		}
		return r
	}, s)
	s = spaces.ReplaceAllString(s, " ")
	s = blankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// cut: at most max characters (runes), cut at a word end when one is near; reports whether it cut.
func cut(s string, max int) (string, bool) {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s, false
	}
	r := []rune(s)[:max]
	out := string(r)
	if i := strings.LastIndexAny(out, " \n"); i > len(out)*3/4 {
		out = out[:i]
	}
	return strings.TrimSpace(out) + " …", true
}

// oneLine: a preview – text on one line, at most n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	out, _ := cut(s, n)
	return out
}

func contains(haystack, needle string) bool {
	return needle == "" || strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

// matches: the filters a source could not apply itself (or applies only roughly).
func (q MailQuery) matches(m MailItem, t time.Time) bool {
	if !q.Seit.IsZero() && t.Before(q.Seit) {
		return false
	}
	if !q.Bis.IsZero() && !t.Before(q.Bis) {
		return false
	}
	if q.Ungelesen && !m.Ungelesen {
		return false
	}
	if !contains(m.Von, q.Von) || !contains(m.Betreff, q.Betreff) {
		return false
	}
	if q.Text != "" && !contains(m.Betreff+"\n"+m.Von+"\n"+m.Vorschau, q.Text) {
		return false
	}
	return true
}

func sender(name, address string) string {
	name, address = strings.TrimSpace(name), strings.TrimSpace(address)
	switch {
	case name == "" || strings.EqualFold(name, address):
		return address
	case address == "":
		return name
	}
	return fmt.Sprintf("%s <%s>", name, address)
}

func isoTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format(time.RFC3339)
}

// parseDay: YYYY-MM-DD (start of that day), YYYY-MM-DDTHH:MM, "heute", "morgen", or -Nd / +Nd.
func parseDay(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch s {
	case "":
		return time.Time{}, nil
	case "heute":
		return day, nil
	case "morgen":
		return day.AddDate(0, 0, 1), nil
	case "gestern":
		return day.AddDate(0, 0, -1), nil
	}
	var n int
	if _, err := fmt.Sscanf(s, "%dd", &n); err == nil && (strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+")) {
		return day.AddDate(0, 0, n), nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02", "02.01.2006"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fail("eingabe", "Datum »%s« nicht verstanden. Erwartet: JJJJ-MM-TT, heute, morgen oder -7d.", s)
}

// freeSlots: times of at least `length` between from and to, inside the working hours of each
// weekday (Monday to Friday), when nobody in busy is busy. Steps of `step` from the start of a gap.
func freeSlots(busy [][]Busy, from, to time.Time, length time.Duration, dayStart, dayEnd time.Duration, max int) []Busy {
	var all []Busy
	for _, list := range busy {
		all = append(all, list...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Beginn.Before(all[j].Beginn) })
	var out []Busy
	for day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location()); day.Before(to); day = day.AddDate(0, 0, 1) {
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		start, end := clockOn(day, dayStart), clockOn(day, dayEnd)
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		cursor := start
		for _, b := range all {
			if !b.Ende.After(cursor) || !b.Beginn.Before(end) {
				continue
			}
			if b.Beginn.Sub(cursor) >= length {
				out = append(out, Busy{cursor, b.Beginn})
			}
			if b.Ende.After(cursor) {
				cursor = b.Ende
			}
		}
		if end.Sub(cursor) >= length {
			out = append(out, Busy{cursor, end})
		}
		if max > 0 && len(out) >= max {
			return out[:max]
		}
	}
	return out
}

// parseClock: "08:30" → 8h30m.
func parseClock(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fail("eingabe", "Uhrzeit »%s« nicht verstanden. Erwartet: HH:MM.", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// clockOn: that wall-clock time on day (day.Add would be an hour off on the day of a time change).
func clockOn(day time.Time, clock time.Duration) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), int(clock/time.Hour), int(clock%time.Hour/time.Minute), 0, 0, day.Location())
}
