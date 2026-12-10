package main

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Who keeps a collection – syncs it, summarises it, plans both and writes its description:
//   - an own collection: the user of this device;
//   - a team collection: the team's Verantwortliche (router scope "team:<id>", the team id from
//     the central list: `team` of the entry or of its list, wiki.py list/status);
//   - a collection for everyone: the Verantwortliche of "global".
// The Verantwortliche are the router's (GET /me → steward). Everyone else reads only. The
// collections lie on a share the heads set up themselves; nothing here checks it.

// wikiKeepActions: what only the keeper may do.
var wikiKeepActions = map[string]bool{
	"wissen/sync": true, "wissen/summaries": true, "wissen/write": true, "wissen/schedule": true, "wissen/description": true,
}

const wikiNotKeeper = "Diese Sammlung pflegen nur ihre Verantwortlichen."
const wikiKeeperUnknown = "Der Router ist gerade nicht erreichbar – zentrale Sammlungen lassen sich jetzt nicht pflegen."

// stewardScopes: the scopes the user is head of, from the router; asked at most once a minute.
var stewardScopes = func(e *env) ([]string, error) {
	status, data, err := e.routerCall("GET", "/me", "", nil)
	if err != nil || status >= 500 {
		return nil, errors.New(wikiKeeperUnknown)
	}
	var me struct {
		Steward []string `json:"steward"`
	}
	if status == 404 {
		return nil, nil // a router before the scopes: nobody is head
	}
	if status >= 300 || json.Unmarshal(data, &me) != nil {
		return nil, errors.New(wikiKeeperUnknown)
	}
	return me.Steward, nil
}

var keepCache struct {
	sync.Mutex
	at     map[string]time.Time
	scopes map[string][]string
	heads  map[string]map[string]bool // home → central collections this user keeps (LLM_WIKI_HEAD)
}

func (e *env) headScopes() ([]string, error) {
	keepCache.Lock()
	if at, ok := keepCache.at[e.home]; ok && time.Since(at) < time.Minute {
		s := keepCache.scopes[e.home]
		keepCache.Unlock()
		return s, nil
	}
	keepCache.Unlock()
	s, err := stewardScopes(e)
	if err != nil {
		return nil, err
	}
	keepCache.Lock()
	if keepCache.at == nil {
		keepCache.at, keepCache.scopes = map[string]time.Time{}, map[string][]string{}
	}
	keepCache.at[e.home], keepCache.scopes[e.home] = time.Now(), s
	keepCache.Unlock()
	return s, nil
}

// wikiEntry: what the list says about a collection's origin.
type wikiEntry struct {
	Name    string `json:"name"`
	Scope   string `json:"scope"`
	Team    string `json:"team"`
	Managed bool   `json:"managed"`
}

// keeperScope: the router scope whose heads keep a central collection ("" for none known).
func (w wikiEntry) keeperScope() string {
	switch {
	case w.Scope == "global":
		return "global"
	case w.Scope == "team" && w.Team != "":
		return "team:" + w.Team
	}
	return ""
}

// wikiKeeper: whether the user keeps the collection. An own one always; a central one when the
// router says the user is head of its scope (an error: the router could not be asked).
func (e *env) wikiKeeper(name string) (managed, keeps bool, err error) {
	var list struct {
		Wikis []wikiEntry `json:"wikis"`
	}
	if err := e.wikiJSON(60*time.Second, &list, "list"); err != nil {
		return false, false, err
	}
	for _, w := range list.Wikis {
		if w.Name == name {
			return e.keeps(w)
		}
	}
	return false, false, errors.New(wikiReasons["unknown"])
}

func (e *env) keeps(w wikiEntry) (managed, keeps bool, err error) {
	if !w.Managed {
		return false, true, nil
	}
	scope := w.keeperScope()
	if scope == "" {
		return true, false, nil
	}
	scopes, err := e.headScopes()
	if err != nil {
		return true, false, err
	}
	for _, s := range scopes {
		if s == scope {
			e.markHead(w.Name)
			return true, true, nil
		}
	}
	return true, false, nil
}

// mayKeep: nil when the user may keep the collection, else the sentence why not.
func (e *env) mayKeep(name string) error {
	managed, keeps, err := e.wikiKeeper(name)
	switch {
	case err != nil:
		return err
	case managed && !keeps:
		return errors.New(wikiNotKeeper)
	}
	return nil
}

// markHead: from now on this process tells wiki.py (LLM_WIKI_HEAD) that the user keeps it.
func (e *env) markHead(name string) {
	keepCache.Lock()
	defer keepCache.Unlock()
	if keepCache.heads == nil {
		keepCache.heads = map[string]map[string]bool{}
	}
	if keepCache.heads[e.home] == nil {
		keepCache.heads[e.home] = map[string]bool{}
	}
	keepCache.heads[e.home][name] = true
}

func (e *env) isHead(name string) bool {
	keepCache.Lock()
	defer keepCache.Unlock()
	return keepCache.heads[e.home][name]
}

// headEnv: the LLM_WIKI_HEAD line for wiki.py ("" when the user keeps no central collection).
func (e *env) headEnv() string {
	keepCache.Lock()
	defer keepCache.Unlock()
	names := []string{}
	for n := range keepCache.heads[e.home] {
		names = append(names, n)
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return "LLM_WIKI_HEAD=" + strings.Join(names, ",")
}
