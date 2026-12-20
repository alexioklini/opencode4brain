package main

// The chat's context and cost in the title bar (ui/kontext.js):
//
//   - Kontext: the tokens of the chat's newest answer step (input + output + reasoning + cache
//     read + cache write, as opencode's own TUI counts them) of the model's context limit from
//     opencode.json (provider.<p>.models.<id>.limit). The numbers are taken here: /api/provider and
//     /api/config carry the keys in clear (chat_filter.go), the window never sees those answers.
//   - The parts of the popover: »Anweisungen und Werkzeuge« = the prompt of the session's first
//     answer step without its first message; the buffer opencode keeps free before it compacts by
//     itself (opencode 2.6.4: 15 % of the limit, at least 16.000 from 32.000 on); the rest.
//   - Kosten: the router's real cost of the session (GET /v1/usage/client-sessions/<id>, router
//     branch feat/client-session-usage) where it answers, else opencode's own sum at the list
//     prices of the manifest (session.cost). The window adds the steps after »last« itself (each
//     step's cost comes with its message), and asks here again after the answer – nothing per
//     request.
//
// »Jetzt komprimieren« is opencode's own compaction (POST /api/session/<id>/compact): a model call
// of the service like any other, through the plugin's checks.

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"
)

// opencode 2.6.4 (session compaction): without a configured buffer it compacts once the context is
// past the limit less 15 % of it, less at least 16.000 tokens for limits from 32.000 on.
const (
	ocCompactShare   = 0.15
	ocCompactMin     = 16000
	ocCompactMinFrom = 2 * ocCompactMin
)

type ocTokens struct {
	Input     int64 `json:"input"`
	Output    int64 `json:"output"`
	Reasoning int64 `json:"reasoning"`
	Cache     struct {
		Read  int64 `json:"read"`
		Write int64 `json:"write"`
	} `json:"cache"`
}

func (t *ocTokens) total() int64 {
	if t == nil {
		return 0
	}
	return t.Input + t.Output + t.Reasoning + t.Cache.Read + t.Cache.Write
}
func (t *ocTokens) prompt() int64 {
	if t == nil {
		return 0
	}
	return t.Input + t.Cache.Read + t.Cache.Write
}

type ocModelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
}

// ocUsageMsg: what a message of opencode 2.6.4 says about tokens (assistant, compaction, user).
type ocUsageMsg struct {
	ID     string      `json:"id"`
	Type   string      `json:"type"`
	Status string      `json:"status"` // compaction: running · completed · failed
	Text   string      `json:"text"`   // user
	Model  *ocModelRef `json:"model"`
	Cost   float64     `json:"cost"`
	Tokens *ocTokens   `json:"tokens"`
	Time   struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

type chatUsage struct {
	Used   int64 `json:"used"`   // tokens in the context now
	Limit  int64 `json:"limit"`  // the model's context (0: unknown – no pill)
	Buffer int64 `json:"buffer"` // kept free before opencode compacts by itself
	Fixed  int64 `json:"fixed"`  // instructions and tools
	// Last: the newest answer step counted in cost/used; the window adds later steps itself.
	Last      string  `json:"last"`
	CostUSD   float64 `json:"cost_usd"`             // opencode's sum at the manifest's list prices
	RouterUSD float64 `json:"router_usd,omitempty"` // the router's real cost …
	RouterEUR float64 `json:"router_eur,omitempty"` // … in euro at the key's rate
	Router    bool    `json:"router"`               // the router answered for this chat
	Rate      float64 `json:"usd_per_eur,omitempty"`
	Compacted int64   `json:"compacted,omitempty"` // ms: the newest finished compaction
	Model     string  `json:"model"`
	Local     bool    `json:"local"` // a model on the device: no cost
	// Kinds: the chat's tokens by kind up to »last« (chat_kinds.go); Prices: the model's, for the
	// steps the window adds.
	Kinds  chatKinds `json:"kinds"`
	Prices ocPrices  `json:"prices"`
}

// compactReserve: what opencode keeps free before it compacts by itself.
func compactReserve(limit int64) int64 {
	if limit <= 0 {
		return 0
	}
	r := int64(float64(limit) * ocCompactShare)
	if limit >= ocCompactMinFrom && r < ocCompactMin {
		r = ocCompactMin
	}
	return r
}

// usageFrom reads used, last step, compaction and the fixed part from the newest messages (newest
// first) and the first ones (oldest first).
func usageFrom(newest, first []ocUsageMsg) chatUsage {
	var u chatUsage
	for _, m := range newest {
		if m.Type == "assistant" && u.Last == "" {
			u.Last = m.ID
		}
		if m.Type == "compaction" && m.Status == "completed" && u.Compacted == 0 {
			u.Compacted = m.Time.Completed
			if u.Compacted == 0 {
				u.Compacted = m.Time.Created
			}
		}
		if u.Model == "" && m.Model != nil && m.Model.ID != "" {
			u.Model = m.Model.ProviderID + "/" + m.Model.ID
		}
	}
	// The first step's prompt: instructions, tools and the first message; that message as opencode
	// counts text roughly (4 characters a token) – it is small beside the rest.
	firstText := int64(0)
	for _, m := range first {
		if m.Type == "user" && firstText == 0 {
			firstText = int64(utf8.RuneCountInString(m.Text)+3) / 4
		}
		if m.Type == "assistant" && m.Tokens.prompt() > 0 {
			u.Fixed = max(0, m.Tokens.prompt()-firstText)
			break
		}
	}
	// Used: the newest step with tokens; a compaction after it leaves the fixed part and its summary.
	for _, m := range newest {
		if m.Type == "compaction" && m.Status == "completed" {
			if m.Tokens != nil {
				u.Used = u.Fixed + m.Tokens.Output
			}
			break
		}
		if m.Type == "assistant" && m.Tokens.total() > 0 {
			u.Used = m.Tokens.total()
			break
		}
	}
	if u.Fixed > u.Used {
		u.Fixed = u.Used
	}
	return u
}

// ocModelEntry: what opencode.json says of a model (provider.<p>.models.<id>): its limit and its
// prices (US dollars per million tokens, as opencode prices a step).
type ocModelEntry struct {
	Limit struct {
		Context int64 `json:"context"`
		Input   int64 `json:"input"`
	} `json:"limit"`
	Cost map[string]float64 `json:"cost"`
}

func (e *env) modelEntry(ref string) (*ocModelEntry, bool) {
	provider, id, ok := strings.Cut(ref, "/")
	data, err := os.ReadFile(e.configFile())
	if !ok || err != nil {
		return nil, false
	}
	doc, err := openDocument(string(data))
	if err != nil {
		return nil, false
	}
	var m ocModelEntry
	if json.Unmarshal(doc.value([]string{"provider", provider, "models", id}), &m) != nil {
		return nil, false
	}
	return &m, true
}

// modelLimit: the context limit of a model in opencode.json (the smaller of input and context
// where both are named, as opencode compacts) and whether its prices are all 0 (local).
func (e *env) modelLimit(ref string) (limit int64, free bool) {
	m, ok := e.modelEntry(ref)
	if !ok {
		return 0, false
	}
	limit = m.Limit.Context
	if m.Limit.Input > 0 && (limit == 0 || m.Limit.Input < limit) {
		limit = m.Limit.Input
	}
	free = m.Cost != nil
	for _, v := range m.Cost {
		if v != 0 {
			free = false
		}
	}
	return limit, free
}

// routerSessionCall: the router's session cost beside its cost summary (manifest usage: path
// /usage/summary → /usage/client-sessions/<id>), with the same address, key and user key.
func routerSessionCall(c *serviceCall, id string) *serviceCall {
	if c == nil || !strings.HasSuffix(c.Path, "/summary") {
		return nil
	}
	next := *c
	next.Path = strings.TrimSuffix(c.Path, "/summary") + "/client-sessions/" + url.PathEscape(id)
	return &next
}

func (a *appServer) chatUsage(id string) (*chatUsage, error) {
	e := a.base
	var session struct {
		Cost   float64         `json:"cost"`
		Model  *ocModelRef     `json:"model"`
		Tokens json.RawMessage `json:"tokens"` // the chat's sum; another shape must not cost the rest
	}
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &session); err != nil {
		return nil, err
	}
	var newest, first []ocUsageMsg
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id)+"/message?order=desc&limit=100", nil, &newest); err != nil {
		return nil, err
	}
	e.oc("GET", "/api/session/"+url.PathEscape(id)+"/message?order=asc&limit=10", nil, &first)
	u := usageFrom(newest, first)
	u.CostUSD = session.Cost
	if session.Model != nil && session.Model.ID != "" {
		u.Model = session.Model.ProviderID + "/" + session.Model.ID
	}
	limit, free := e.modelLimit(u.Model)
	u.Limit, u.Buffer = limit, compactReserve(limit)
	u.Local = free || piiLocalModel(u.Model, e.piiOptions().Local)
	var sum *ocTokens
	if json.Unmarshal(session.Tokens, &sum) != nil {
		sum = nil
	}
	u.Kinds = kindsFrom(newest, sum, u.Model, e.modelPrices)
	if !u.Local {
		u.Prices = e.modelPrices(u.Model)
	}
	if s := a.current(); !u.Local && s != nil && s.manifest != nil {
		if c := routerSessionCall(s.manifest.Usage, id); c != nil {
			var r struct {
				Totals struct {
					CostUSD float64 `json:"cost_usd"`
				} `json:"totals"`
				CostEUR float64 `json:"cost_eur"`
				Rate    float64 `json:"usd_per_eur"`
			}
			// a router without the address (before feat/client-session-usage) says 404: opencode's sum
			if e.call(c, "GET", "", nil, &r) == nil && r.Rate > 0 {
				u.Router, u.RouterUSD, u.RouterEUR, u.Rate = true, r.Totals.CostUSD, r.CostEUR, r.Rate
			}
		}
	}
	return &u, nil
}

// chatCompact: opencode's own compaction of the chat; it runs before the chat's next model call.
func (a *appServer) chatCompact(id string) error {
	return a.base.oc("POST", "/api/session/"+url.PathEscape(id)+"/compact", map[string]any{}, nil)
}
