package main

// »Feedback« above a chat (ui/feedback.js): the chat, rated and commented by its user, goes to the
// router's feedback page – the same as /feedback in terminal and desktop (src/gui.js openFeedback).
// The window builds the payload and masks it with the plugin's core; here the chat is read from
// opencode and the call goes to the router with the plugin's keys, which never reach the window.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// feedbackMessages: at most this many of the chat's latest messages (opencode answers 200 at most).
const feedbackMessages = 200

var feedbackPaths = regexp.MustCompile(`^/v1/feedback(/mine\?limit=\d{1,3})?$`)

// feedbackChat answers {exported: {info, messages}, more, router}: the chat in the shape of
// opencode's export, which the router's page reads (llm-router router/feedback.py).
func (a *appServer) feedbackChat(w http.ResponseWriter, id string) {
	if !chatIDPattern.MatchString(id) {
		fail(w, 400, "unbekannt")
		return
	}
	var info map[string]any
	if err := a.base.oc("GET", "/api/session/"+url.PathEscape(id), nil, &info); err != nil {
		fail(w, 503, "Der Chat ist gerade nicht erreichbar.")
		return
	}
	var messages []json.RawMessage
	q := "/message?order=desc&limit=" + strconv.Itoa(feedbackMessages)
	if err := a.base.oc("GET", "/api/session/"+url.PathEscape(id)+q, nil, &messages); err != nil {
		fail(w, 503, "Der Chat ist gerade nicht erreichbar.")
		return
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	// opencode keeps no model on the chat: the one its latest message ran on (core.js feedbackModel).
	if _, ok := info["model"]; !ok {
		if name, _ := a.piiChatModel(id)["model"].(string); name != "" {
			provider, model, _ := strings.Cut(name, "/")
			info["model"] = map[string]string{"providerID": provider, "id": model}
		}
	}
	o := a.base.piiOptions()
	answer(w, 200, map[string]any{
		"exported": map[string]any{"info": info, "messages": messages},
		"more":     len(messages) >= feedbackMessages,
		"router":   o.Router != "" && o.RouterKey != "",
		"masking":  o.URL != "" && o.Key != "" && !o.Off,
	})
}

// feedbackCall passes one call to the router's /v1/feedback (sending, own feedbacks) and answers
// {status, body} as core.js piiCaller expects. The device's name and system go into the payload's
// client here, as the desktop's main process does.
func (a *appServer) feedbackCall(w http.ResponseWriter, raw json.RawMessage) {
	var req piiRequest
	if json.Unmarshal(raw, &req) != nil || !feedbackPaths.MatchString(req.Path) ||
		!((req.Method == "POST" && req.Path == "/v1/feedback") || (req.Method == "GET" && req.Path != "/v1/feedback")) {
		fail(w, 400, "unbekannt")
		return
	}
	o := a.base.piiOptions()
	if o.Router == "" || o.RouterKey == "" {
		fail(w, 503, "Der Router ist auf diesem Gerät nicht eingerichtet.")
		return
	}
	var body io.Reader
	if req.Method == "POST" {
		var payload map[string]any
		if json.Unmarshal([]byte(req.Body), &payload) != nil {
			fail(w, 400, "unbekannt")
			return
		}
		client, _ := payload["client"].(map[string]any)
		if client == nil {
			client = map[string]any{}
		}
		host, _ := os.Hostname()
		client["hostname"], client["os"], client["setup"] = host, runtime.GOOS+" "+runtime.GOARCH, version
		payload["client"] = client
		data, _ := json.Marshal(payload)
		body = strings.NewReader(string(data))
	}
	out, err := http.NewRequest(req.Method, o.Router+req.Path, body)
	if err != nil {
		fail(w, 400, "unbekannt")
		return
	}
	out.Header.Set("Authorization", "Bearer "+o.RouterKey)
	if o.UserKey != "" {
		out.Header.Set("x-user-token", o.UserKey)
	}
	if body != nil {
		out.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 60 * time.Second}).Do(out)
	if err != nil {
		fail(w, 503, "Der Router ist gerade nicht erreichbar.")
		return
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	answer(w, 200, map[string]any{"status": res.StatusCode, "body": string(data)})
}
