package main

// »Sicherheit« above a chat (ui/sicherheit.js, operator's decision 2026-12-18): what the hard locks,
// the check of shell commands and the questions to the user did in the chat. The plugin keeps it
// (src/sicherheit.js) in <config>/opencode4brain/sicherheit/<chat>.jsonl, one JSON line per entry,
// commands with the placeholders of the PII vault; it tells about each new entry and about the
// checks it is running on opencode's event stream. The file goes with the chat into the Brain
// wastebasket and back (chat_loeschen.go, aufraeumen.go).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

const secSecurityEvent = "rpc.opencode4brain.security"
const secBusyEvent = "rpc.opencode4brain.busy"

// secMax: the plugin keeps at most this many entries per chat; the window gets no more.
const secMax = 500

// secBinName: the chat's file in its wastebasket entry.
const secBinName = "sicherheit.jsonl"

func (e *env) secDir() string           { return filepath.Join(e.configDir(), "opencode4brain", "sicherheit") }
func (e *env) secFile(id string) string { return filepath.Join(e.secDir(), id+".jsonl") }

// secNotice: a new entry of a chat, as the window takes it (event "sicherheit").
type secNotice struct {
	SessionID string          `json:"sessionID"`
	Entry     json.RawMessage `json:"entry"`
}

func parseSecurityEvent(data []byte) *secNotice {
	var ev struct {
		Type string    `json:"type"`
		Data secNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != secSecurityEvent || ev.Data.SessionID == "" || !json.Valid(ev.Data.Entry) || !bytes.HasPrefix(bytes.TrimSpace(ev.Data.Entry), []byte("{")) {
		return nil
	}
	return &ev.Data
}

// busyNotice: the plugin checks a command or the chat's text right now (event "pruefen").
type busyNotice struct {
	SessionID string `json:"sessionID"`
	What      string `json:"what"`
	On        bool   `json:"on"`
}

func parseBusyEvent(data []byte) *busyNotice {
	var ev struct {
		Type string     `json:"type"`
		Data busyNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != secBusyEvent || ev.Data.SessionID == "" || (ev.Data.What != "befehl" && ev.Data.What != "pii") {
		return nil
	}
	return &ev.Data
}

// readSicherheit: the chat's entries, newest first, at most secMax; lines that are no JSON object are left out.
func (e *env) readSicherheit(id string) []json.RawMessage {
	out := []json.RawMessage{}
	f, err := os.Open(e.secFile(id))
	if err != nil {
		return out
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		line := bytes.TrimSpace(scan.Bytes())
		if len(line) == 0 || line[0] != '{' || !json.Valid(line) {
			continue
		}
		out = append(out, json.RawMessage(append([]byte(nil), line...)))
	}
	if len(out) > secMax {
		out = out[len(out)-secMax:]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// sicherheitView answers GET /api/sicherheit?id=<chat>: {entries} newest first.
func (a *appServer) sicherheitView(id string) (map[string]any, bool) {
	if !chatIDPattern.MatchString(id) {
		return nil, false
	}
	return map[string]any{"entries": a.base.readSicherheit(id)}, true
}

// secToBin copies the chat's file into its wastebasket entry (a chat without one: nothing to do).
func (e *env) secToBin(id, folder string) error {
	data, err := os.ReadFile(e.secFile(id))
	if err != nil {
		return nil
	}
	return os.WriteFile(filepath.Join(folder, secBinName), data, 0o600)
}

// secFromBin puts the file of a restored chat back where the plugin keeps it.
func (e *env) secFromBin(folder, id string) {
	data, err := os.ReadFile(filepath.Join(folder, secBinName))
	if err != nil || !chatIDPattern.MatchString(id) || os.MkdirAll(e.secDir(), 0o700) != nil {
		return
	}
	_ = os.WriteFile(e.secFile(id), data, 0o600)
}
