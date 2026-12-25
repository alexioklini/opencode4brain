package main

// A view whose brackets are not balanced (Lyric copying 4,000–6,000 characters printed by tiefe.py,
// win-test 2026-12-25: 2 of 3 with one bracket missing). Before the model is asked to write all of it
// again, the app puts the brackets right itself: a closing one that is missing where the next one
// proves it, one too many, those missing at the end. Only brackets, never a value, and the result
// counts only when the page then checks (boardChats.checkBlock).

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	boardLayoutKey = regexp.MustCompile(`^"layout"\s*:`)
	boardNextRow   = regexp.MustCompile(`^\s*,\s*\{`)
)

const boardMendMax = 4 // brackets put right in one view; more is no slip

// The two readings of a bracket that does not fit, tried in this order: one before it is missing (what
// was seen), or it is one too many.
const (
	boardMendMissing = 1
	boardMendExtra   = 2
)

// boardMend: the page with its brackets put right; false when it needs none or cannot be mended so.
func boardMend(block string, reading int) (string, bool) {
	if json.Valid([]byte(block)) {
		return "", false
	}
	var out strings.Builder
	var stack []byte
	fixes := 0
	inString := false
	comma := -1 // where the last comma stands in out, while only space came after it
	end := false
	for i := 0; i < len(block); i++ {
		c := block[i]
		if inString {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(block) {
				i++
				out.WriteByte(block[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		space := c == ' ' || c == '\t' || c == '\n' || c == '\r'
		if end && !space {
			// something after the page: brackets too many are left out, anything else is no slip
			if c != '}' && c != ']' {
				return "", false
			}
			fixes++
			continue
		}
		switch c {
		case '"':
			inString = true
			// "layout" stands only in the page itself: what is open further in ended before it
			if comma >= 0 && len(stack) > 1 && boardLayoutKey.MatchString(block[i:]) {
				text, closing := out.String(), ""
				for len(stack) > 1 {
					closing += string(boardCloser(stack[len(stack)-1]))
					stack = stack[:len(stack)-1]
					fixes++
				}
				out.Reset()
				out.WriteString(text[:comma] + closing + text[comma:])
			}
		case '{', '[':
			// »{"a": 1, {"b": 2}«: an object cannot follow a comma inside an object, so that one ended
			if comma >= 0 && len(stack) > 1 && stack[len(stack)-1] == '{' && stack[len(stack)-2] == '[' && c == '{' {
				text := out.String()
				out.Reset()
				out.WriteString(text[:comma] + "}" + text[comma:])
				stack = stack[:len(stack)-1]
				fixes++
			}
			stack = append(stack, c)
		case '}', ']':
			open := byte('{')
			if c == ']' {
				open = '['
			}
			at := len(stack) - 1
			for at >= 0 && stack[at] != open {
				at--
			}
			if at < 0 {
				fixes++ // closes nothing: left out
				continue
			}
			if reading == boardMendExtra && c == '}' && at < len(stack)-1 && boardNextRow.MatchString(block[i+1:]) {
				fixes++ // the list goes on with the next object: one too many
				continue
			}
			if at == 0 && len(stack) > 2 && strings.TrimSpace(block[i+1:]) != "" {
				fixes++ // would end the page in the middle of it: left out
				continue
			}
			for len(stack)-1 > at {
				out.WriteByte(boardCloser(stack[len(stack)-1]))
				stack = stack[:len(stack)-1]
				fixes++
			}
			stack = stack[:at]
			end = len(stack) == 0
		}
		if c == ',' {
			comma = out.Len()
		} else if !space {
			comma = -1
		}
		out.WriteByte(c)
	}
	if inString {
		return "", false // cut off in a text
	}
	for len(stack) > 0 {
		out.WriteByte(boardCloser(stack[len(stack)-1]))
		stack = stack[:len(stack)-1]
		fixes++
	}
	text := out.String()
	if fixes == 0 || fixes > boardMendMax || !json.Valid([]byte(text)) {
		return "", false
	}
	return text, true
}

func boardCloser(open byte) byte {
	if open == '[' {
		return ']'
	}
	return '}'
}
