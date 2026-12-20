package main

// The chat's tokens by kind in the »Kontext« popover (ui/kontext.js, below »Kosten dieses Chats«):
// »Eingabe«, »Denken«, »Ausgabe«, »Zwischenspeicher« and what was newly stored there, summed over
// all answer steps of the chat, each at the manifest prices of its step's model (opencode.json
// provider.<p>.models.<id>.cost: input, output, cache_read, cache_write; reasoning at its own price
// where named, else at output's – as opencode prices a step).
//
// Only this chat: a sub-chat (a task of an agent) is a session of its own in opencode, as it is in
// session.cost and in the router's cost of the chat. The sum of the kinds is the list price; the
// amount of »Kosten dieses Chats« is the router's real one where it answers – the two may differ.

// ocPrices: a model's prices per kind of token, US dollars per million.
type ocPrices struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	Reasoning  float64 `json:"reasoning"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

func (e *env) modelPrices(ref string) ocPrices {
	m, ok := e.modelEntry(ref)
	if !ok {
		return ocPrices{}
	}
	p := ocPrices{Input: m.Cost["input"], Output: m.Cost["output"], CacheRead: m.Cost["cache_read"], CacheWrite: m.Cost["cache_write"]}
	p.Reasoning = p.Output
	if v, ok := m.Cost["reasoning"]; ok {
		p.Reasoning = v
	}
	return p
}

// kindSum: the tokens of one kind and what they cost (US dollars).
type kindSum struct {
	Tokens int64   `json:"tokens"`
	USD    float64 `json:"usd"`
}

type chatKinds struct {
	Input      kindSum `json:"input"`
	Reasoning  kindSum `json:"reasoning"`
	Output     kindSum `json:"output"`
	CacheRead  kindSum `json:"cache_read"`
	CacheWrite kindSum `json:"cache_write"`
}

func (k *chatKinds) add(t *ocTokens, p ocPrices) {
	if t == nil {
		return
	}
	put := func(s *kindSum, n int64, price float64) {
		if n > 0 {
			s.Tokens += n
			s.USD += float64(n) * price / 1e6
		}
	}
	put(&k.Input, t.Input, p.Input)
	put(&k.Reasoning, t.Reasoning, p.Reasoning)
	put(&k.Output, t.Output, p.Output)
	put(&k.CacheRead, t.Cache.Read, p.CacheRead)
	put(&k.CacheWrite, t.Cache.Write, p.CacheWrite)
}

// kindsFrom: the steps read (answer steps and compactions, each at its model's prices) and, where
// the session counts more than those (a chat longer than the page of messages read), the rest at
// the prices of the session's model – no further request.
func kindsFrom(msgs []ocUsageMsg, session *ocTokens, model string, prices func(string) ocPrices) chatKinds {
	var k chatKinds
	known := map[string]ocPrices{}
	price := func(ref string) ocPrices {
		p, ok := known[ref]
		if !ok {
			p = prices(ref)
			known[ref] = p
		}
		return p
	}
	var seen ocTokens
	for _, m := range msgs {
		if (m.Type != "assistant" && m.Type != "compaction") || m.Tokens == nil {
			continue
		}
		ref := model
		if m.Model != nil && m.Model.ID != "" {
			ref = m.Model.ProviderID + "/" + m.Model.ID
		}
		k.add(m.Tokens, price(ref))
		seen.Input += m.Tokens.Input
		seen.Output += m.Tokens.Output
		seen.Reasoning += m.Tokens.Reasoning
		seen.Cache.Read += m.Tokens.Cache.Read
		seen.Cache.Write += m.Tokens.Cache.Write
	}
	if session != nil {
		rest := ocTokens{
			Input:     session.Input - seen.Input,
			Output:    session.Output - seen.Output,
			Reasoning: session.Reasoning - seen.Reasoning,
		}
		rest.Cache.Read = session.Cache.Read - seen.Cache.Read
		rest.Cache.Write = session.Cache.Write - seen.Cache.Write
		k.add(&rest, price(model))
	}
	return k
}
