package main

// Reading and changing a JSON file with comments (JSONC) in place: a change replaces only the
// characters of the value it concerns, so comments, key order and layout of everything else
// stay exactly as the user wrote them.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

type node struct {
	kind    byte // 'o' object, 'a' array, 'v' anything else
	start   int  // first character of the value
	end     int  // one past its last character
	members []member
	elems   []*node
	// For objects and arrays: one past the last character that belongs to the last entry
	// (its value, or the trailing comma after it); the opening bracket's end if empty.
	tail          int
	trailingComma bool
	comma         int // one past the comma that follows this value inside its parent, 0 if none
}

type member struct {
	key      string
	keyStart int
	val      *node
}

type parser struct {
	text string
	pos  int
}

type syntaxError struct {
	pos int
	msg string
}

func (e *syntaxError) Error() string { return e.msg }

// describeSyntaxError turns a position into "Zeile 12, Spalte 5: …".
func describeSyntaxError(text string, err error) string {
	se, ok := err.(*syntaxError)
	if !ok {
		return err.Error()
	}
	pos := se.pos
	if pos > len(text) {
		pos = len(text)
	}
	line := 1 + strings.Count(text[:pos], "\n")
	col := pos - strings.LastIndex(text[:pos], "\n")
	return fmt.Sprintf("Zeile %d, Spalte %d: %s", line, col, se.msg)
}

func parseJSONC(text string) (*node, error) {
	p := &parser{text: text}
	if strings.HasPrefix(text, "\ufeff") {
		p.pos = len("\ufeff")
	}
	if err := p.skip(); err != nil {
		return nil, err
	}
	n, err := p.value()
	if err != nil {
		return nil, err
	}
	if err := p.skip(); err != nil {
		return nil, err
	}
	if p.pos < len(p.text) {
		return nil, &syntaxError{p.pos, "unerwarteter Text nach dem Ende"}
	}
	return n, nil
}

// skip moves over whitespace and comments.
func (p *parser) skip() error {
	for p.pos < len(p.text) {
		c := p.text[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.pos++
		case strings.HasPrefix(p.text[p.pos:], "//"):
			i := strings.IndexByte(p.text[p.pos:], '\n')
			if i < 0 {
				p.pos = len(p.text)
			} else {
				p.pos += i
			}
		case strings.HasPrefix(p.text[p.pos:], "/*"):
			i := strings.Index(p.text[p.pos+2:], "*/")
			if i < 0 {
				return &syntaxError{p.pos, "Kommentar ohne Ende"}
			}
			p.pos += i + 4
		default:
			return nil
		}
	}
	return nil
}

func (p *parser) value() (*node, error) {
	if p.pos >= len(p.text) {
		return nil, &syntaxError{p.pos, "Wert fehlt"}
	}
	switch p.text[p.pos] {
	case '{':
		return p.object()
	case '[':
		return p.array()
	case '"':
		start := p.pos
		if _, err := p.str(); err != nil {
			return nil, err
		}
		return &node{kind: 'v', start: start, end: p.pos}, nil
	}
	start := p.pos
	for p.pos < len(p.text) && !strings.ContainsRune(" \t\r\n,]}/", rune(p.text[p.pos])) {
		p.pos++
	}
	var probe any
	if p.pos == start || json.Unmarshal([]byte(p.text[start:p.pos]), &probe) != nil {
		return nil, &syntaxError{start, "ungültiger Wert"}
	}
	return &node{kind: 'v', start: start, end: p.pos}, nil
}

func (p *parser) str() (string, error) {
	start := p.pos
	p.pos++
	for p.pos < len(p.text) {
		switch p.text[p.pos] {
		case '\\':
			p.pos += 2
			continue
		case '\n':
			return "", &syntaxError{start, "Zeichenkette ohne Ende"}
		case '"':
			p.pos++
			var s string
			if err := json.Unmarshal([]byte(p.text[start:p.pos]), &s); err != nil {
				return "", &syntaxError{start, "ungültige Zeichenkette"}
			}
			return s, nil
		}
		p.pos++
	}
	return "", &syntaxError{start, "Zeichenkette ohne Ende"}
}

func (p *parser) object() (*node, error) {
	n := &node{kind: 'o', start: p.pos}
	p.pos++
	n.tail = p.pos
	for {
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.pos >= len(p.text) {
			return nil, &syntaxError{n.start, "Klammer { wird nicht geschlossen"}
		}
		if p.text[p.pos] == '}' {
			p.pos++
			n.end = p.pos
			return n, nil
		}
		if len(n.members) > 0 && !n.trailingComma {
			return nil, &syntaxError{n.tail, "Komma fehlt"}
		}
		if p.text[p.pos] != '"' {
			return nil, &syntaxError{p.pos, "Schlüssel in Anführungszeichen erwartet"}
		}
		keyStart := p.pos
		key, err := p.str()
		if err != nil {
			return nil, err
		}
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.pos >= len(p.text) || p.text[p.pos] != ':' {
			return nil, &syntaxError{p.pos, "Doppelpunkt erwartet"}
		}
		p.pos++
		if err := p.skip(); err != nil {
			return nil, err
		}
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		n.members = append(n.members, member{key, keyStart, val})
		n.tail, n.trailingComma = val.end, false
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.pos < len(p.text) && p.text[p.pos] == ',' {
			p.pos++
			n.tail, n.trailingComma, val.comma = p.pos, true, p.pos
		}
	}
}

func (p *parser) array() (*node, error) {
	n := &node{kind: 'a', start: p.pos}
	p.pos++
	n.tail = p.pos
	for {
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.pos >= len(p.text) {
			return nil, &syntaxError{n.start, "Klammer [ wird nicht geschlossen"}
		}
		if p.text[p.pos] == ']' {
			p.pos++
			n.end = p.pos
			return n, nil
		}
		if len(n.elems) > 0 && !n.trailingComma {
			return nil, &syntaxError{n.tail, "Komma fehlt"}
		}
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		n.elems = append(n.elems, val)
		n.tail, n.trailingComma = val.end, false
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.pos < len(p.text) && p.text[p.pos] == ',' {
			p.pos++
			n.tail, n.trailingComma, val.comma = p.pos, true, p.pos
		}
	}
}

func (n *node) get(key string) *node {
	if n == nil || n.kind != 'o' {
		return nil
	}
	// The last one wins, as in every JSON reader.
	for i := len(n.members) - 1; i >= 0; i-- {
		if n.members[i].key == key {
			return n.members[i].val
		}
	}
	return nil
}

// plainJSON writes a node as strict JSON: no comments, no trailing commas.
func plainJSON(text string, n *node, out *bytes.Buffer) {
	switch n.kind {
	case 'o':
		out.WriteByte('{')
		for i, m := range n.members {
			if i > 0 {
				out.WriteByte(',')
			}
			k, _ := json.Marshal(m.key)
			out.Write(k)
			out.WriteByte(':')
			plainJSON(text, m.val, out)
		}
		out.WriteByte('}')
	case 'a':
		out.WriteByte('[')
		for i, e := range n.elems {
			if i > 0 {
				out.WriteByte(',')
			}
			plainJSON(text, e, out)
		}
		out.WriteByte(']')
	default:
		out.WriteString(text[n.start:n.end])
	}
}

func nodeJSON(text string, n *node) []byte {
	var out bytes.Buffer
	plainJSON(text, n, &out)
	return out.Bytes()
}

// sameJSON compares two JSON texts by meaning (key order and layout do not count).
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// sameJSONInOrder: sameJSON, and every object has its keys in the same order. The manifest's order
// of the models is the order of the chat's model choice (model_order.go): an update that only
// reorders them must still be written (beta 161, mac-test: opencode.json kept the old order).
func sameJSONInOrder(a, b []byte) bool {
	if !sameJSON(a, b) {
		return false
	}
	ta, tb := jsonTokens(a), jsonTokens(b)
	if ta == nil || tb == nil || len(ta) != len(tb) {
		return false
	}
	for i := range ta {
		if ta[i] != tb[i] {
			return false
		}
	}
	return true
}

// jsonTokens: the tokens of a JSON text as text, in order (nil when it is not JSON).
func jsonTokens(data []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out []string
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			return nil
		}
		out = append(out, fmt.Sprintf("%T:%v", t, t))
	}
}

// document is a JSONC text that is parsed again after every change, so positions are
// always those of the text as it now stands.
type document struct {
	text   string
	root   *node
	indent string
	eol    string
}

func openDocument(text string) (*document, error) {
	root, err := parseJSONC(text)
	if err != nil {
		return nil, err
	}
	if root.kind != 'o' {
		return nil, &syntaxError{root.start, "die Datei muss ein Objekt { … } sein"}
	}
	d := &document{text: text, root: root, indent: "  ", eol: "\n"}
	if strings.Contains(text, "\r\n") {
		d.eol = "\r\n"
	}
	// The indent of the file is that of its first member.
	if len(root.members) > 0 {
		at := root.members[0].keyStart
		lineStart := strings.LastIndex(text[:at], "\n") + 1
		if lead := text[lineStart:at]; lead != "" && strings.TrimLeft(lead, " \t") == "" {
			d.indent = lead
		}
	}
	return d, nil
}

func (d *document) splice(start, end int, with string) error {
	text := d.text[:start] + with + d.text[end:]
	root, err := parseJSONC(text)
	if err != nil {
		return fmt.Errorf("interner Fehler beim Ändern: %s", describeSyntaxError(text, err))
	}
	d.text, d.root = text, root
	return nil
}

// format lays a JSON value out as it stands at the given depth of the file.
func (d *document) format(value []byte, depth int) string {
	var out bytes.Buffer
	if err := json.Indent(&out, value, strings.Repeat(d.indent, depth), d.indent); err != nil {
		return string(value)
	}
	return strings.ReplaceAll(out.String(), "\n", d.eol)
}

// lookup follows keys through objects; nil if the way does not exist.
func (d *document) lookup(path []string) *node {
	n := d.root
	for _, key := range path {
		if n = n.get(key); n == nil {
			return nil
		}
	}
	return n
}

// value returns what stands at a path as strict JSON, or nil.
func (d *document) value(path []string) []byte {
	n := d.lookup(path)
	if n == nil {
		return nil
	}
	return nodeJSON(d.text, n)
}

// set puts a value at a path, creating the objects on the way. It reports whether the
// text changed; an equal value (by meaning) is left as the user wrote it.
func (d *document) set(path []string, value []byte) (bool, error) {
	if len(path) == 0 {
		return false, fmt.Errorf("leerer Pfad")
	}
	n := d.root
	for i, key := range path {
		next := n.get(key)
		last := i == len(path)-1
		if next == nil {
			// Build the rest of the way as one nested value and add it here.
			rest := value
			for j := len(path) - 1; j > i; j-- {
				k, _ := json.Marshal(path[j])
				rest = []byte("{" + string(k) + ":" + string(rest) + "}")
			}
			return true, d.addMember(n, key, rest, i+1)
		}
		if last {
			if sameJSONInOrder(nodeJSON(d.text, next), value) {
				return false, nil
			}
			return true, d.splice(next.start, next.end, d.format(value, i+1))
		}
		if next.kind != 'o' {
			return false, fmt.Errorf("%q ist kein Objekt", strings.Join(path[:i+1], "/"))
		}
		n = next
	}
	return false, nil
}

func (d *document) addMember(obj *node, key string, value []byte, depth int) error {
	k, _ := json.Marshal(key)
	return d.addEntry(obj, len(obj.members) == 0, string(k)+": "+d.format(value, depth), depth)
}

// addEntry appends an entry to an object or array, after whatever closes the last one.
func (d *document) addEntry(n *node, empty bool, entry string, depth int) error {
	inner := d.eol + strings.Repeat(d.indent, depth)
	outer := d.eol + strings.Repeat(d.indent, depth-1)
	if empty {
		// Nothing but the brackets (and perhaps a comment) so far.
		rest := d.text[n.tail : n.end-1]
		if strings.TrimSpace(rest) == "" {
			return d.splice(n.tail, n.end-1, inner+entry+outer)
		}
		return d.splice(n.end-1, n.end-1, inner+entry+outer)
	}
	if n.trailingComma {
		return d.splice(n.tail, n.tail, inner+entry+",")
	}
	return d.splice(n.tail, n.tail, ","+inner+entry)
}

// replaceElem replaces one element of an array.
func (d *document) replaceElem(arr *node, i int, value []byte, depth int) error {
	e := arr.elems[i]
	return d.splice(e.start, e.end, d.format(value, depth))
}

func (d *document) appendElem(arr *node, value []byte, depth int) error {
	return d.addEntry(arr, len(arr.elems) == 0, d.format(value, depth), depth)
}

// removeElem takes one element out of an array, with the comma that belonged to it.
func (d *document) removeElem(arr *node, i int) error {
	e := arr.elems[i]
	// The space in front of it (its line break and indent) goes with it.
	lead := e.start
	for lead > arr.start+1 && strings.ContainsRune(" \t\r\n", rune(d.text[lead-1])) {
		lead--
	}
	switch {
	case e.comma > 0:
		return d.splice(lead, e.comma, "")
	case i > 0:
		// The last of several, without a comma of its own: the one before loses its comma.
		return d.splice(arr.elems[i-1].end, e.end, "")
	}
	return d.splice(lead, e.end, "")
}

// remove takes the member at a path out of its object, with the comma that belonged to it.
// It reports whether there was one.
func (d *document) remove(path []string) (bool, error) {
	if len(path) == 0 {
		return false, fmt.Errorf("leerer Pfad")
	}
	key, found := path[len(path)-1], false
	for {
		obj := d.lookup(path[:len(path)-1])
		at := -1
		if obj != nil && obj.kind == 'o' {
			for i, m := range obj.members {
				if m.key == key {
					at = i
				}
			}
		}
		if at < 0 {
			return found, nil // a key written twice went twice
		}
		m := obj.members[at]
		// The space in front of it (its line break and indent) goes with it.
		lead := m.keyStart
		for lead > obj.start+1 && strings.ContainsRune(" \t\r\n", rune(d.text[lead-1])) {
			lead--
		}
		var err error
		switch {
		case m.val.comma > 0:
			end := m.val.comma
			for lead == m.keyStart && end < len(d.text) && (d.text[end] == ' ' || d.text[end] == '\t') {
				end++ // on one line with the bracket: the blank after its comma goes instead
			}
			err = d.splice(lead, end, "")
		case at > 0:
			// The last of several, without a comma of its own: the one before loses its comma.
			err = d.splice(obj.members[at-1].val.end, m.val.end, "")
		default:
			err = d.splice(lead, m.val.end, "")
		}
		if err != nil {
			return found, err
		}
		found = true
	}
}
