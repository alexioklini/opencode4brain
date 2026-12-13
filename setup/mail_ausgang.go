package main

// The approval of a draft of brain-mail in the window (the counterpart of src/tui.js and
// src/gui.js, core.js MAIL_EVENT): brain-mail sends at once only what reaches the user alone or
// recipients on the router's allow-list; everything else waits in its outbox. The server half
// announces a waiting draft as rpc.opencode4brain.mail {sessionID, id}; this app passes it to the
// window (followEvents, event »mail«), and the window shows it, changes it, sends or drops it here.
// brain-mail runs with a release of the kind »fenster« – the only one that sends a waiting draft,
// signed with brain-mail.key that the model's tools never read.

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const mailDraftEvent = "rpc.opencode4brain.mail"

var mailDraftID = regexp.MustCompile(`^a-[0-9a-f]{16}$`)

type mailNotice struct {
	SessionID string `json:"sessionID"`
	ID        string `json:"id"`
}

// parseMailEvent: the event of the server half, nil when it is another or not understood.
func parseMailEvent(data []byte) *mailNotice {
	var ev struct {
		Type string     `json:"type"`
		Data mailNotice `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != mailDraftEvent || ev.Data.SessionID == "" || !mailDraftID.MatchString(ev.Data.ID) {
		return nil
	}
	return &ev.Data
}

type mailRequest struct {
	Action string `json:"action"` // show, change, send, drop
	ID     string `json:"id"`
	Hash   string `json:"hash"` // send: the hash of what the window showed
	Text   string `json:"text"` // change: the draft as a file (core.js mailDraftFile)
}

// mailOutbox: runs brain-mail's outbox command for the window and gives its answer.
func (e *env) mailOutbox(raw json.RawMessage) (map[string]any, error) {
	var req mailRequest
	if json.Unmarshal(raw, &req) != nil || !mailDraftID.MatchString(req.ID) {
		return nil, errors.New("Nicht gesendet.")
	}
	program := e.brainMailProgram()
	if !exists(program) {
		return nil, errors.New("Mail und Kalender ist auf diesem Gerät nicht installiert.")
	}
	var args []string
	switch req.Action {
	case "show":
		args = []string{"ausgang", "zeigen", req.ID}
	case "drop":
		args = []string{"ausgang", "verwerfen", req.ID}
	case "send":
		args = []string{"ausgang", "senden", req.ID, "--hash", req.Hash}
	case "change":
		file, err := mailTempFile(req.Text)
		if err != nil {
			return nil, errors.New("Nicht geändert.")
		}
		defer os.Remove(file)
		if _, err := e.mailOutboxRun([]string{"ausgang", "aendern", req.ID, "--datei", file}); err != nil {
			return nil, err
		}
		args = []string{"ausgang", "zeigen", req.ID}
	default:
		return nil, errors.New("Nicht gesendet.")
	}
	return e.mailOutboxRun(args)
}

func (e *env) mailOutboxRun(args []string) (map[string]any, error) {
	limit := 5 * time.Minute // sending through Outlook or Mail may take a while
	release, err := e.mailRelease("fenster", limit)
	if err != nil {
		return nil, errors.New("Mail und Kalender ist auf diesem Gerät noch nicht eingerichtet.")
	}
	out, _ := e.runEnv(limit, []string{mailReleaseEnv + "=" + release}, e.brainMailProgram(), append(args, "--ausgabe", "-")...)
	var data map[string]any
	text := strings.TrimSpace(out)
	if json.Unmarshal([]byte(text), &data) != nil {
		if i := strings.LastIndex(text, "\n{"); i >= 0 {
			_ = json.Unmarshal([]byte(text[i+1:]), &data)
		}
	}
	if data == nil {
		return nil, errors.New("Nicht gesendet.")
	}
	if ok, _ := data["ok"].(bool); data["ok"] != nil && !ok {
		msg, _ := data["fehler"].(string)
		if msg == "" {
			msg = "Nicht gesendet."
		}
		return nil, errors.New(msg)
	}
	return data, nil
}

// mailTempFile: the changed draft for brain-mail, readable by this user alone.
func mailTempFile(text string) (string, error) {
	f, err := os.CreateTemp("", "brain-mail-*.txt")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = os.Chmod(name, 0o600)
	if _, err := f.Write(bytes.TrimPrefix([]byte(text), []byte("\uFEFF"))); err != nil {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return filepath.Clean(name), nil
}
