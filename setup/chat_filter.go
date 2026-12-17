package main

// Keys never reach the chat page. opencode's server answers some questions with the keys of the
// language models in plain text: GET /api/provider (settings.apiKey, headers with the user's
// token), /api/model/default, events such as provider.updated. The page in the frame – opencode's
// own interface or the app's own chat view – needs none of them. The chat proxy takes such fields
// out of every JSON answer and every event before it passes them on: removed, not masked, so
// nothing of the key is left.
//
// Removed: fields named apiKey / api_key, userKey / user_key, headers, authorization,
// x-user-token (any case), and every string that looks like a key of the LLM router (lr-…, lru-…)
// – as a field it goes, in a list the entry goes. Answers without any hint of these are passed on
// as they are, byte for byte (the check is one scan; most answers have nothing of it).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var (
	secretHint  = regexp.MustCompile(`(?i)"lru?-|api_?key|user_?key|"headers"|authorization|x-user-token`)
	secretValue = regexp.MustCompile(`^lru?-[A-Za-z0-9_\-]{12,}$`)
	secretText  = regexp.MustCompile(`lru?-[A-Za-z0-9_\-]{12,}`)
)

func secretField(name string) bool {
	switch strings.ToLower(strings.ReplaceAll(name, "_", "")) {
	case "apikey", "userkey", "headers", "authorization", "x-user-token":
		return true
	}
	return false
}

// scrub returns v without secret fields; keep is false when v itself is a key.
func scrub(v any) (out any, keep bool) {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if secretField(k) {
				delete(t, k)
				continue
			}
			if nv, ok := scrub(val); ok {
				t[k] = nv
			} else {
				delete(t, k)
			}
		}
		return t, true
	case []any:
		kept := t[:0]
		for _, val := range t {
			if nv, ok := scrub(val); ok {
				kept = append(kept, nv)
			}
		}
		return kept, true
	case string:
		return t, !secretValue.MatchString(t)
	}
	return v, true
}

// filterJSON: the JSON text without secret fields; unchanged when there is no hint of one. What is
// not JSON is passed on only when it holds no key either.
func filterJSON(b []byte) []byte {
	if !secretHint.Match(b) {
		return b
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return secretText.ReplaceAll(b, nil)
	}
	v, keep := scrub(v)
	if !keep {
		v = nil
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte("null")
	}
	return bytes.TrimRight(out.Bytes(), "\n")
}

// filterSecrets: the proxy's hook for answers – JSON whole, events line by line.
func filterSecrets(res *http.Response) error {
	ct := res.Header.Get("Content-Type")
	if res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	switch {
	case strings.HasPrefix(ct, "text/event-stream"):
		res.Body = newEventFilter(res.Body)
		res.ContentLength = -1
		res.Header.Del("Content-Length")
	case strings.HasPrefix(ct, "application/json"):
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		body = filterJSON(body)
		res.Body = io.NopCloser(bytes.NewReader(body))
		res.ContentLength = int64(len(body))
		res.Header.Set("Content-Length", strconv.Itoa(len(body)))
		res.Header.Del("ETag")
	}
	return nil
}

// eventFilter passes an event stream on line by line, each »data:« line filtered.
type eventFilter struct {
	src  io.ReadCloser
	pr   *io.PipeReader
	done chan struct{}
}

func newEventFilter(src io.ReadCloser) io.ReadCloser {
	pr, pw := io.Pipe()
	f := &eventFilter{src: src, pr: pr, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		br := bufio.NewReaderSize(src, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				if bytes.HasPrefix(line, []byte("data:")) && secretHint.Match(line) {
					payload := bytes.TrimSpace(line[5:])
					line = append(append([]byte("data: "), filterJSON(payload)...), '\n')
				}
				if _, werr := pw.Write(line); werr != nil {
					src.Close()
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					pw.Close()
				} else {
					pw.CloseWithError(err)
				}
				return
			}
		}
	}()
	return f
}

func (f *eventFilter) Read(p []byte) (int, error) { return f.pr.Read(p) }
func (f *eventFilter) Close() error {
	f.pr.Close()
	return f.src.Close()
}
