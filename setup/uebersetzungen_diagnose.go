package main

// What a job did, for finding out why it failed without running it again (the acceptance tests,
// abnahme/): each call to the router and the PII service with its status and, on an error, the
// answer's error text (never a key, never the text that was sent), each run of a script with its
// exit code and the end of what it wrote to stderr, with the time each took. The job keeps it in
// »diag«. A correlation id (the app's X-Request-Id, e.g. »abn-<case>-<step>«) goes with the job to
// the router and the PII service as X-Request-Id and into the app's log lines.

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type uDiag struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"` // router, pii, script
	What   string    `json:"what"` // "POST /chat/completions", "uebersetzen.py lesen", …
	Status int       `json:"status"`
	Error  string    `json:"error,omitempty"`
	Stderr string    `json:"stderr,omitempty"`
	Ms     int64     `json:"ms"`
	// still waiting for the answer (Ms: so far)
	Running bool `json:"running,omitempty"`
}

type uTrace struct {
	id      string
	mu      sync.Mutex
	list    []uDiag
	running map[int]uDiag
	seq     int
}

const uDiagMax = 60

var uTraceID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,96}$`)

// uCleanTrace: a correlation id as it came, or "" when it is not one.
func uCleanTrace(id string) string {
	if uTraceID.MatchString(id) {
		return id
	}
	return ""
}

var uSecretish = regexp.MustCompile(`(?i)(bearer\s+)\S+|\b(sk|key|tok)[-_][A-Za-z0-9_-]{8,}`)

func uDiagText(s string, max int) string {
	s = uSecretish.ReplaceAllString(strings.TrimSpace(s), "$1[…]")
	if len(s) > max {
		s = "…" + s[len(s)-max:]
	}
	return s
}

func (t *uTrace) add(d uDiag) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	d.Error, d.Stderr = uDiagText(d.Error, 2000), uDiagText(d.Stderr, 4000)
	if len(t.list) >= uDiagMax {
		t.list = append(t.list[:1], t.list[2:]...) // keep the first and the newest
	}
	t.list = append(t.list, d)
}

// begin: a call that runs now is in the diagnosis while it runs (»läuft«, with its start); the
// function it gives replaces it with how it ended.
func (t *uTrace) begin(d uDiag) func(uDiag) {
	if t == nil {
		return func(uDiag) {}
	}
	t.mu.Lock()
	if t.running == nil {
		t.running = map[int]uDiag{}
	}
	t.seq++
	n := t.seq
	t.running[n] = d
	t.mu.Unlock()
	return func(done uDiag) {
		t.mu.Lock()
		delete(t.running, n)
		t.mu.Unlock()
		t.add(done)
	}
}

func (t *uTrace) all() []uDiag {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := append([]uDiag(nil), t.list...)
	keys := make([]int, 0, len(t.running))
	for k := range t.running {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		d := t.running[k]
		d.Running, d.Ms = true, uSince(d.At)
		out = append(out, d)
	}
	return out
}

func (t *uTrace) header() string {
	if t == nil {
		return ""
	}
	return t.id
}

// uSince: milliseconds since start.
func uSince(start time.Time) int64 { return time.Since(start).Milliseconds() }
