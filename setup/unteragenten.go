package main

// Unter-Agenten of a chat (operator 22.12.2026): which ran and which run, how long, stop one, and
// tidy the finished ones away when a chat collects many. A finished one's answer stays in the chat
// (opencode writes it into the chat as the result of the step), so removing its session loses
// nothing the user reads there.

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// subKeep: finished Unter-Agenten beyond this many (newest kept) go by themselves, once they have
// been finished for subQuiet; the button »Beendete entfernen« removes all finished ones.
const subKeep = 20

var subQuiet = 10 * time.Minute

type subSession struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID"`
	Title    string `json:"title"`
	Agent    string `json:"agent"`
	Outcome  string `json:"outcome"`
	Time     struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
		Idle    int64 `json:"idle"`
	} `json:"time"`
}

type subAgent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`    // who: »Rechercheur«, »Gremium: Saga« …
	Task    string `json:"task"`    // what it was asked
	Running bool   `json:"running"` // works now
	State   string `json:"state"`   // running, done, failed, stopped
	Started int64  `json:"started"` // ms
	Ended   int64  `json:"ended,omitempty"`
	Seconds int64  `json:"seconds"`
}

var subTitleTail = regexp.MustCompile(`\s*\(@[^)]*\)\s*$`)

// subName: the agent as the user reads it.
func subName(agent string) string {
	a := strings.ToLower(strings.TrimSpace(agent))
	switch {
	case a == "pruefer":
		return "Prüfer"
	case a == "rechercheur":
		return "Rechercheur"
	case strings.HasPrefix(a, "gremium-"):
		rest := strings.TrimPrefix(a, "gremium-")
		if i := strings.IndexAny(rest, "-0123456789"); i > 0 {
			rest = rest[:i]
		}
		if rest == "" {
			return "Gremium"
		}
		return "Gremium: " + strings.ToUpper(rest[:1]) + rest[1:]
	case a == "explore":
		return "Suche"
	}
	return "Unter-Agent"
}

// subState: how an Unter-Agent stands, from opencode's outcome of its last turn.
func subState(running bool, outcome string) string {
	switch {
	case running:
		return "running"
	case outcome == "" || outcome == "succeeded":
		return "done"
	case outcome == "failed":
		return "failed"
	}
	return "stopped"
}

// subList: the chat's Unter-Agenten (also theirs), running first, then newest first.
func (e *env) subList(chat string) []subAgent {
	var active map[string]json.RawMessage
	_ = e.oc("GET", "/api/session/active", nil, &active)
	now := time.Now().UnixMilli()
	out := []subAgent{}
	seen, level := map[string]bool{chat: true}, []string{chat}
	for depth := 0; depth < childDepth && len(level) > 0; depth++ {
		var next []string
		for _, parent := range level {
			var list []subSession
			if e.oc("GET", "/api/session?limit=400&order=desc&parentID="+url.QueryEscape(parent), nil, &list) != nil {
				continue
			}
			for _, s := range list {
				if s.ParentID != parent || !chatSession.MatchString(s.ID) || seen[s.ID] {
					continue
				}
				seen[s.ID] = true
				next = append(next, s.ID)
				_, running := active[s.ID]
				one := subAgent{ID: s.ID, Name: subName(s.Agent), Task: truncate(subTitleTail.ReplaceAllString(s.Title, ""), 160),
					Running: running, Started: s.Time.Created}
				one.State = subState(running, s.Outcome)
				if running {
					one.Seconds = max(0, (now-s.Time.Created)/1000)
				} else {
					one.Ended = max(s.Time.Updated, s.Time.Idle, s.Time.Created)
					one.Seconds = max(0, (one.Ended-s.Time.Created)/1000)
				}
				out = append(out, one)
			}
		}
		level = next
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return out[i].Started > out[j].Started
	})
	return out
}

// subTidy removes finished Unter-Agenten: all of them (all), or those beyond the newest subKeep
// that have been finished for subQuiet. It returns how many went.
func (e *env) subTidy(list []subAgent, all bool) int {
	now := time.Now().UnixMilli()
	gone, kept := 0, 0
	for _, s := range list {
		if s.Running {
			continue
		}
		if !all {
			kept++
			if kept <= subKeep || now-s.Ended < subQuiet.Milliseconds() {
				continue
			}
		}
		if e.oc("DELETE", "/api/session/"+url.PathEscape(s.ID), nil, nil) == nil {
			dropTemp(s.ID)
			gone++
		}
	}
	return gone
}

// subOf: is sub an Unter-Agent of chat (at any depth)?
func subOf(list []subAgent, sub string) (subAgent, bool) {
	for _, s := range list {
		if s.ID == sub {
			return s, true
		}
	}
	return subAgent{}, false
}

// subAction: POST /api/chat/subagents {id} (list, tidies beyond subKeep), chat/subagents/stop
// {id, sub}, chat/subagents/tidy {id}.
func (a *appServer) subAction(path string, req request) (any, int, string) {
	e := a.base
	if !chatSession.MatchString(req.ID) {
		return nil, 400, "Unbekannter Chat."
	}
	list := e.subList(req.ID)
	switch path {
	case "chat/subagents":
		if e.subTidy(list, false) > 0 {
			list = e.subList(req.ID)
		}
		return map[string]any{"agents": list}, 200, ""
	case "chat/subagents/stop":
		s, ok := subOf(list, req.Sub)
		if !ok {
			return nil, 404, "Diesen Unter-Agenten gibt es in diesem Chat nicht."
		}
		if s.Running {
			if err := e.oc("POST", "/api/session/"+url.PathEscape(s.ID)+"/interrupt", map[string]any{}, nil); err != nil {
				return nil, 503, "Der Unter-Agent ließ sich nicht beenden."
			}
		}
		return map[string]any{"agents": e.subList(req.ID)}, 200, ""
	case "chat/subagents/tidy":
		n := e.subTidy(list, true)
		return map[string]any{"removed": n, "agents": e.subList(req.ID)}, 200, ""
	}
	return nil, 404, "Unbekannt."
}
