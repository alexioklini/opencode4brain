package main

// Results go into a file, and the shell only gets its path and a count. The reason is the PII
// check (docs/pii-schutz.md, section 4): what a shell command prints is checked with patterns
// only, a file read with `read` fully – names included. A mail is full of names, so the skill
// lets the model read the file. The folder is the user's cache, not opencode's (whose files
// are not checked at all), readable by the user alone; files older than a day are removed.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const keepResults = 24 * time.Hour

func resultDir() string {
	if d := os.Getenv("BRAIN_MAIL_AUSGABE"); d != "" {
		return d
	}
	base, err := os.UserCacheDir() // macOS ~/Library/Caches, Windows %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "opencode4brain", "mail")
}

// slashes: a Windows path with `/`, as Git Bash and opencode's read take it.
func slashes(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return p
}

type writer struct {
	stdout   io.Writer
	toStdout bool // --ausgabe -: the result itself on stdout (tests, quick checks without names)
	dir      string
	now      func() time.Time
}

// result: writes data and prints {"ok":true,"datei":…,"anzahl":n} (or the data itself).
func (w writer) result(command string, count int, data any) error {
	return w.resultWith(command, count, data, nil)
}

// resultWith: as result, with more fields on the printed line (no user content: a state, an id).
func (w writer) resultWith(command string, count int, data any, extra map[string]any) error {
	body, err := marshalText(data, " ")
	if err != nil {
		return err
	}
	if w.toStdout {
		_, err = fmt.Fprintf(w.stdout, "%s\n", body)
		return err
	}
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return failWith(err, "fehler", "Der Ordner für Ergebnisse lässt sich nicht anlegen.")
	}
	w.cleanup()
	stamp := strings.ReplaceAll(w.now().Format("20060102-150405.000"), ".", "-")
	path := filepath.Join(w.dir, fmt.Sprintf("%s-%s-%d.json", stamp, command, os.Getpid()))
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		return failWith(err, "fehler", "Das Ergebnis lässt sich nicht speichern.")
	}
	printed := map[string]any{"ok": true, "datei": slashes(path), "anzahl": count}
	for k, v := range extra {
		printed[k] = v
	}
	line, _ := json.Marshal(printed)
	_, err = fmt.Fprintf(w.stdout, "%s\n", line)
	return err
}

// plain: a short answer without user content (status, saved attachment path) – straight to stdout.
func (w writer) plain(data any) error {
	line, err := marshalText(data, "")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w.stdout, "%s\n", line)
	return err
}

// marshalText: JSON with <, > and & as they are – json.Marshal writes them as \u003c etc., and a
// model reading the file took »\u003cname@example.com« for part of the address (win-test, Beta 122).
func marshalText(data any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(data); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func (w writer) cleanup() {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if info, err := e.Info(); err == nil && w.now().Sub(info.ModTime()) > keepResults {
			_ = os.Remove(filepath.Join(w.dir, e.Name()))
		}
	}
}

func failureLine(f *Failure) []byte {
	line, _ := json.Marshal(map[string]any{"ok": false, "art": f.Kind, "fehler": f.Text})
	return line
}
