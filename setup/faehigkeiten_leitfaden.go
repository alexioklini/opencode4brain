package main

// The guide of a connector, to read on its page (»Leitfaden ansehen«): what the connector tells
// the model – its instructions (initialize) and the text of its guide tool (a tool »…_guide«
// without required inputs, e.g. tambas_guide). Asked when the page wants it, kept a while.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const guideKeep = 10 * time.Minute

var (
	guideMu    sync.Mutex
	guideCache = map[string]guideEntry{}
)

type guideEntry struct {
	mark  string
	until time.Time
	view  map[string]any
}

// guideTalk: initialize (instructions), tools/list (the guide tool), tools/call (its text).
func guideTalk(call rpcCall) ([]json.RawMessage, error) {
	init, err := call("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "brain-setup", "version": version},
	})
	if err != nil {
		return nil, err
	}
	var i struct {
		Instructions string `json:"instructions"`
	}
	json.Unmarshal(init, &i)
	listed, err := call("tools/list", nil)
	if err != nil {
		return nil, err
	}
	var l struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Required []string `json:"required"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	json.Unmarshal(listed, &l)
	tool := ""
	for _, t := range l.Tools {
		if strings.HasSuffix(strings.ToLower(t.Name), "_guide") && len(t.InputSchema.Required) == 0 {
			tool = t.Name
			break
		}
	}
	text := ""
	if tool != "" {
		res, err := call("tools/call", map[string]any{"name": tool, "arguments": map[string]any{}})
		if err != nil {
			return nil, err
		}
		var r struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		json.Unmarshal(res, &r)
		if !r.IsError {
			for _, piece := range r.Content {
				if piece.Type == "text" {
					text += piece.Text
				}
			}
		}
	}
	a, _ := json.Marshal(i.Instructions)
	b, _ := json.Marshal(text)
	return []json.RawMessage{a, b}, nil
}

// guideView: GET /api/connectors/guide?name=… → {instructions, guide} (both "" when the connector
// has none), or an error the page shows.
func (a *appServer) guideView(name string) (map[string]any, error) {
	e := a.base
	entries, err := e.readConnectors()
	if err != nil {
		return nil, errors.New("Konnektoren nicht lesbar")
	}
	for _, c := range entries {
		if c.name != name {
			continue
		}
		if c.disabled() {
			return map[string]any{"instructions": "", "guide": ""}, nil
		}
		auth := c.auth(e.loadLevels().Info[c.name])
		raw, _ := json.Marshal(c.raw)
		mark, key := string(raw)+"\x00"+auth, e.configDir()+"\x00"+c.name
		guideMu.Lock()
		kept, ok := guideCache[key]
		guideMu.Unlock()
		if ok && kept.mark == mark && time.Now().Before(kept.until) {
			return kept.view, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), eventsLimit)
		defer cancel()
		var got []json.RawMessage
		if c.local() {
			got, err = e.eventsStdio(ctx, c, guideTalk)
		} else {
			got, err = e.eventsHTTP(ctx, c, auth, guideTalk)
		}
		if err != nil || len(got) != 2 {
			return nil, errors.New("Der Konnektor antwortet gerade nicht.")
		}
		var instructions, guide string
		json.Unmarshal(got[0], &instructions)
		json.Unmarshal(got[1], &guide)
		view := map[string]any{"instructions": instructions, "guide": guide}
		guideMu.Lock()
		if len(guideCache) > 50 {
			guideCache = map[string]guideEntry{}
		}
		guideCache[key] = guideEntry{mark, time.Now().Add(guideKeep), view}
		guideMu.Unlock()
		return view, nil
	}
	return nil, errors.New("Diesen Konnektor gibt es nicht.")
}

// forgetGuide: »Erneut verbinden« – the next page asks the connector again.
func forgetGuide(configDir, name string) {
	guideMu.Lock()
	delete(guideCache, configDir+"\x00"+name)
	guideMu.Unlock()
}
