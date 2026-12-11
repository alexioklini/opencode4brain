package main

// A GUI case on its way to the router (page »Tests« of the router's admin GUI), opt-in with
// --bericht <folder> or ABNAHME_BERICHT_ORDNER: the folder on the iMac host holds llmrouter.url,
// llmrouter.key (API key) and nutzer.key (a key of the VM's test user, abnahme-mac or abnahme-win,
// whom an admin allowed to report tests). The keys stay in memory; they are never printed or
// written. The driver announces the case once the guest named its beta serial (--vorbereite prints
// »Stand: beta <n>«), sends its lines every two seconds, and at the end the result and the files of
// the case folder (the screenshot after every step, bericht.txt, ergebnis.json). The guest's
// --pruefe gets --bericht too and adds its own files under gast/.
//
// Best effort: short timeouts, at most filesBudget for all files; a failure costs one line before
// the result and never changes the result or the exit code.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	reportTimeout = 5 * time.Second
	reportEvery   = 2 * time.Second
	filesBudget   = 90 * time.Second
	maxReportFile = int64(15 * 1024 * 1024)
)

type reporter struct {
	url, key, user string
	client         *http.Client
	mu             sync.Mutex
	pending        []string
	caseRow        int
	problem        string
	stop, done     chan struct{}
}

func readKeyFile(folder, name string) string {
	raw, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// newReporter: nil without a folder; a reporter that only collects a problem when files are missing.
func newReporter(folder string) *reporter {
	if folder == "" {
		return nil
	}
	r := &reporter{client: &http.Client{Timeout: reportTimeout}}
	r.url = strings.TrimSuffix(strings.TrimRight(readKeyFile(folder, "llmrouter.url"), "/"), "/v1")
	r.key, r.user = readKeyFile(folder, "llmrouter.key"), readKeyFile(folder, "nutzer.key")
	if r.url == "" || r.key == "" || r.user == "" {
		r.note(errors.New("Router oder Schlüssel nicht eingerichtet (llmrouter.url, llmrouter.key, nutzer.key)"))
	}
	return r
}

func (r *reporter) note(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.problem == "" {
		r.problem = r.hide(err.Error())
	}
}

// hide: an error text never carries a key (it should not anyway; the URL holds none).
func (r *reporter) hide(s string) string {
	for _, secret := range []string{r.key, r.user} {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[…]")
		}
	}
	return s
}

func (r *reporter) call(method, path string, body any, data []byte, timeout time.Duration, into any) error {
	if r.url == "" || r.key == "" || r.user == "" {
		return errors.New("nicht eingerichtet")
	}
	contentType := "application/octet-stream"
	if body != nil {
		data, _ = json.Marshal(body)
		contentType = "application/json"
	}
	req, err := http.NewRequest(method, r.url+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.key)
	req.Header.Set("x-user-token", r.user)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "abnahme-gui")
	client := r.client
	if timeout != reportTimeout {
		client = &http.Client{Timeout: timeout}
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Router nicht erreichbar")
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(answer, &e)
		if e.Error.Message != "" {
			return fmt.Errorf("Router antwortet %d – %s", res.StatusCode, e.Error.Message)
		}
		return fmt.Errorf("Router antwortet %d", res.StatusCode)
	}
	if into != nil {
		return json.Unmarshal(answer, into)
	}
	return nil
}

func (r *reporter) line(s string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.pending = append(r.pending, s)
	r.mu.Unlock()
}

// start announces the case; the lines so far and every later one follow in the background.
func (r *reporter) start(area, id, title, vm, plat, channel, serial string, planned int) {
	if r == nil || r.problem != "" {
		return
	}
	var found struct {
		Case int `json:"case"`
	}
	err := r.call("POST", "/v1/tests/cases", map[string]any{"area": area, "case": id, "vm": vm, "platform": plat,
		"serial": serial, "channel": channel, "title": title, "gui": true, "planned": planned}, nil, reportTimeout, &found)
	if err != nil || found.Case == 0 {
		if err == nil {
			err = errors.New("Fall nicht angemeldet")
		}
		r.note(err)
		return
	}
	r.caseRow = found.Case
	r.stop, r.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(r.done)
		for {
			select {
			case <-r.stop:
				return
			case <-time.After(reportEvery):
				r.flush()
			}
		}
	}()
}

func (r *reporter) started() bool { return r != nil && r.caseRow != 0 }

func (r *reporter) flush() {
	r.mu.Lock()
	batch := r.pending
	r.pending = nil
	r.mu.Unlock()
	for len(batch) > 0 {
		n := min(len(batch), 500)
		if err := r.call("POST", fmt.Sprintf("/v1/tests/cases/%d/lines", r.caseRow), map[string]any{"lines": batch[:n]}, nil, reportTimeout, nil); err != nil {
			r.note(err)
			return
		}
		batch = batch[n:]
	}
}

// finish sends the rest of the lines, the result and the files of dir; "" when all went out.
func (r *reporter) finish(status string, seconds float64, failure, dir string) string {
	if r == nil {
		return ""
	}
	if !r.started() {
		if r.problem == "" {
			return "Fall nicht angemeldet"
		}
		return r.problem
	}
	close(r.stop)
	<-r.done
	r.flush()
	reasons := []string{}
	if failure != "" {
		reasons = append(reasons, failure)
	}
	if err := r.call("POST", fmt.Sprintf("/v1/tests/cases/%d/result", r.caseRow), map[string]any{"status": status,
		"seconds": seconds, "reasons": reasons, "first_error": failure}, nil, reportTimeout, nil); err != nil {
		r.note(err)
		return r.problem
	}
	var left []string
	var names []string
	filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			rel, _ := filepath.Rel(dir, path)
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(names)
	end := time.Now().Add(filesBudget)
	for i, name := range names {
		if time.Now().After(end) {
			left = append(left, names[i:]...)
			r.note(errors.New("Zeit für die Dateien abgelaufen"))
			break
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		info, err := os.Stat(path)
		if err != nil {
			left = append(left, name)
			continue
		}
		if info.Size() > maxReportFile {
			left = append(left, fmt.Sprintf("%s (%d MB)", name, info.Size()>>20))
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			left = append(left, name)
			continue
		}
		if err := r.call("PUT", fmt.Sprintf("/v1/tests/cases/%d/files?name=%s", r.caseRow, url.QueryEscape(name)), nil, data, 30*time.Second, nil); err != nil {
			// a router that fails once is not asked for every further file
			left = append(left, names[i:]...)
			r.note(err)
			break
		}
	}
	if len(left) > 0 {
		r.note(errors.New("nicht gesendet: " + strings.Join(left, ", ")))
	}
	return r.problem
}
