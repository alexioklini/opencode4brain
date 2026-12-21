package main

// Attachments of the chat view (»+«, drag and drop, paste) come as data: addresses inside the
// message. The model saw their content but no file: to work on one (a spreadsheet with Python, a
// PDF with a skill) it went looking for it on the computer – outside the chat's folder, where the
// folder lock stops it (bug report 2026-12-21). So the proxy writes each attachment into the
// chat's folder (»Anhänge/«) before the message goes on, and tells the model where it is in a
// block the chat view does not show (<brain-anhaenge>…</brain-anhaenge>).

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var promptPath = regexp.MustCompile(`^/api/session/([^/]+)/prompt$`)

const anhangDir = "Anhänge"

// maxPromptBody: 20 MB per file (chat view) as base64, several files.
const maxPromptBody = 200 << 20

// keepAttachments rewrites a prompt request in place; on any trouble the request goes on as it came.
func (p *chatProxy) keepAttachments(r *http.Request) {
	m := promptPath.FindStringSubmatch(r.URL.Path)
	if r.Method != http.MethodPost || m == nil || r.Body == nil {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxPromptBody+1))
	r.Body.Close()
	restore := func(b []byte) {
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.ContentLength = int64(len(b))
		r.Header.Set("Content-Length", strconv.Itoa(len(b)))
	}
	if err != nil || len(raw) > maxPromptBody {
		restore(raw)
		return
	}
	id, _ := url.PathUnescape(m[1])
	out, ok := withAttachments(raw, func() string {
		var s ocSession
		if p.a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s) != nil {
			return ""
		}
		return s.dir()
	})
	if !ok {
		out = raw
	}
	restore(out)
}

// withAttachments: the body with every data: attachment saved below dir() and named in the text.
func withAttachments(raw []byte, dir func() string) ([]byte, bool) {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return nil, false
	}
	files, _ := body["files"].([]any)
	var data []map[string]any
	for _, f := range files {
		if m, ok := f.(map[string]any); ok {
			if uri, _ := m["uri"].(string); strings.HasPrefix(uri, "data:") {
				data = append(data, m)
			}
		}
	}
	if len(data) == 0 {
		return nil, false
	}
	base := dir()
	if base == "" {
		return nil, false
	}
	folder := filepath.Join(base, anhangDir)
	var saved []string
	for _, f := range data {
		name, _ := f["name"].(string)
		content, err := decodeDataURI(f["uri"].(string))
		if err != nil {
			continue
		}
		if os.MkdirAll(folder, 0o755) != nil {
			return nil, false
		}
		path := freeAttachment(folder, safeName(name))
		if os.WriteFile(path, content, 0o644) != nil {
			continue
		}
		saved = append(saved, path)
	}
	if len(saved) == 0 {
		return nil, false
	}
	text, _ := body["text"].(string)
	body["text"] = text + attachmentNote(saved)
	out, err := json.Marshal(body)
	if err != nil {
		return nil, false
	}
	return out, true
}

// attachmentNote: for the model only – the chat view cuts the block off (chatview.js).
func attachmentNote(paths []string) string {
	var b strings.Builder
	b.WriteString("\n\n<brain-anhaenge>\nDie angehängten Dateien liegen im Arbeitsordner des Chats:\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "- %s\n", filepath.ToSlash(p))
	}
	b.WriteString("</brain-anhaenge>")
	return b.String()
}

func decodeDataURI(uri string) ([]byte, error) {
	head, payload, ok := strings.Cut(strings.TrimPrefix(uri, "data:"), ",")
	if !ok {
		return nil, fmt.Errorf("keine data:-Adresse")
	}
	if strings.HasSuffix(head, ";base64") {
		return base64.StdEncoding.DecodeString(payload)
	}
	s, err := url.PathUnescape(payload)
	return []byte(s), err
}

// safeName: only the file's own name – no folder, nothing hidden, nothing Windows refuses.
func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" || name == "_" {
		return "Anhang"
	}
	return name
}

// freeAttachment: »Liste.xlsx«, else »Liste (2).xlsx« … – an earlier attachment is never overwritten.
func freeAttachment(folder, name string) string {
	path := filepath.Join(folder, name)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return path
		}
		path = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, i, ext))
	}
}
