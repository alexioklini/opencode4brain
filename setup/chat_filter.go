package main

// Keys never reach the chat page. opencode's server answers some questions with the keys of the
// language models in plain text: /api/provider (settings.apiKey, headers with the user's token),
// /api/model, /api/model/default, /api/config (the whole opencode.json) and /api/agent
// (request.headers). The page in the frame – opencode's own interface or the app's own chat view –
// needs none of them. The chat proxy takes such fields out of exactly these answers and of the
// events about the same things (provider.*, model.*, config.*, agent.*): removed, not masked.
//
// Nothing else is touched: messages, their parts and the events of the conversation pass as they
// are – a tool call may have a field »headers«, a text may mention »lr-…«.
//
// Removed: fields named apiKey / api_key, userKey / user_key, headers, authorization,
// x-user-token (any case), and every string that is a whole key of the LLM router (lr-/lru- and at
// least 20 characters of [A-Za-z0-9_-]) – as a field it goes, in a list the entry goes.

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
	secretValue = regexp.MustCompile(`^lru?-[A-Za-z0-9_\-]{20,}$`)
	secretText  = regexp.MustCompile(`lru?-[A-Za-z0-9_\-]{20,}`)
	// the events about providers, models, the configuration and agents (the top level »type«)
	secretEvent = regexp.MustCompile(`"type"\s*:\s*"(provider|model|config|agent)\.`)
)

// secretPath: the answers that carry keys.
func secretPath(path string) bool {
	switch strings.TrimSuffix(path, "/") {
	case "/api/provider", "/api/model", "/api/model/default", "/api/config", "/api/agent":
		return true
	}
	return false
}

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

// filterJSON: the JSON text without secret fields. What is not JSON keeps only what is no key.
func filterJSON(b []byte) []byte {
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

// filterEvent: one event's JSON – filtered only when it is about providers, models, the
// configuration or agents (its own »type«, not one deeper inside).
func filterEvent(b []byte) []byte {
	if !secretEvent.Match(b) {
		return b
	}
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &head) != nil {
		return b
	}
	for _, p := range []string{"provider.", "model.", "config.", "agent."} {
		if strings.HasPrefix(head.Type, p) {
			return filterJSON(b)
		}
	}
	return b
}

// filterSecrets: the proxy's hook for answers – the answers named above whole, the event stream
// line by line; every other answer as it is.
func filterSecrets(res *http.Response) error {
	if res.Header.Get("Content-Encoding") != "" || res.Request == nil {
		return nil
	}
	ct, path := res.Header.Get("Content-Type"), res.Request.URL.Path
	switch {
	case strings.HasPrefix(ct, "text/event-stream"):
		res.Body = newEventFilter(res.Body)
		res.ContentLength = -1
		res.Header.Del("Content-Length")
	case secretPath(path):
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

// eventFilter passes an event stream on line by line, each »data:« line through filterEvent.
type eventFilter struct {
	src io.ReadCloser
	pr  *io.PipeReader
}

func newEventFilter(src io.ReadCloser) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		br := bufio.NewReaderSize(src, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				if bytes.HasPrefix(line, []byte("data:")) && secretEvent.Match(line) {
					payload := bytes.TrimSpace(line[5:])
					if out := filterEvent(payload); !bytes.Equal(out, payload) {
						line = append(append([]byte("data: "), out...), '\n')
					}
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
	return &eventFilter{src: src, pr: pr}
}

func (f *eventFilter) Read(p []byte) (int, error) { return f.pr.Read(p) }
func (f *eventFilter) Close() error {
	f.pr.Close()
	return f.src.Close()
}
