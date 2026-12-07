package main

// »Skills« and »Konnektoren«, wave 2a (docs/plan-skills-konnektoren.md, measured in
// docs/plan-skills-konnektoren-0-ergebnis.md): what a level does, the choice per chat, signing in.
//
//   - A level becomes rules in opencode.json. »Aus«: policies with skill.use / mcp.use and deny
//     (a connector is switched off as well). »Auf Anfrage«: permissions with deny for
//     {action: "skill", resource: <id>} or {action: "<name>_*", resource: "*"}. »Immer dabei«: no
//     rule. Only rules of this shape for names known here are ours; every other rule, the order
//     and the comments stay.
//   - The choice of a chat is nothing but the rules of its session: »Immer dabei« without a deny
//     of the session, or »Auf Anfrage« with an allow of the session (which beats the deny of the
//     file). A switch reads the session, replaces our rule for that name and writes the list back;
//     the sessions of its subagents follow, since they do not inherit a later change. opencode
//     leaves the beginning of the conversation as it is and appends a <system-update>, so the
//     cache of the model holds (cache_probe_test.go shows it against a real opencode).
//   - Signing in with the browser runs over the service: start an attempt, open its address, ask
//     until it is over. Signing out removes the access data there. No token is sent to the
//     window or written to a log; only asking a connector for its events reads one
//     (faehigkeiten_events.go).
//   - What is fixed centrally is the level. In a chat only a fixed »Immer dabei« cannot be
//     switched; a fixed »Auf Anfrage« is switched on and off like any other.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	mcpStatusEvent = "mcp.status.changed"
	loginFailed    = "Die Anmeldung ist gerade nicht möglich."
	childFailed    = "Bei einem Unteragenten hat das nicht geklappt."
	childDepth     = 6 // as the plugin konnektoren/ follows them
)

var (
	chatSession = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	capLoginMu  sync.Mutex
	// Variables so that tests neither open a browser nor wait.
	openBrowser = func(e *env, address string) error { return e.openURL(address) }
	loginPoll   = time.Second
	loginLimit  = 10 * time.Minute // as long as the service waits for the browser
)

// ---- rules -----------------------------------------------------------------------------------

type capRule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// parseRule: a rule of exactly action, resource and effect; anything else is not ours.
func parseRule(raw []byte) (capRule, bool) {
	var fields map[string]json.RawMessage
	var r capRule
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || json.Unmarshal(raw, &r) != nil {
		return r, false
	}
	return r, r.Action != "" && r.Resource != "" && r.Effect != ""
}

func (r capRule) text() string {
	return `{"action": ` + string(quoted(r.Action)) + `, "resource": ` + string(quoted(r.Resource)) + `, "effect": ` + string(quoted(r.Effect)) + `}`
}

func skillRule(id, effect string) capRule { return capRule{"skill", id, effect} }

// The action of a connector's tool is <name>_<tool>; the wildcard takes the whole connector.
func connectorRule(name, effect string) capRule { return capRule{name + "_*", "*", effect} }

// ruleName: the skill or connector a rule of a session (or of permissions in the file) is about,
// "" when it is none of ours.
func ruleName(kind string, r capRule, names map[string]bool) string {
	name := ""
	if kind == "skills" && r.Action == "skill" {
		name = r.Resource
	} else if kind == "connectors" && r.Resource == "*" && strings.HasSuffix(r.Action, "_*") {
		name = strings.TrimSuffix(r.Action, "_*")
	}
	if !names[name] {
		return ""
	}
	return name
}

// syncRuleList makes a list of rules in opencode.json (policies, permissions) say what is
// wanted: ours that are not wanted go, the missing ones are added at the end, everything else
// stays where it is. key tells which of ours an entry is ("" for a rule of somebody else).
func syncRuleList(d *document, list string, want map[string]capRule, key func(capRule) string) error {
	path := []string{list}
	n := d.lookup(path)
	if n != nil && n.kind != 'a' {
		return errors.New(capFailed)
	}
	have, removed := map[string]bool{}, false
	for i := 0; n != nil && i < len(n.elems); {
		k := ""
		if r, ok := parseRule(nodeJSON(d.text, n.elems[i])); ok && r.Effect == "deny" {
			k = key(r)
		}
		if _, wanted := want[k]; k != "" && (!wanted || have[k]) {
			if err := d.removeElem(n, i); err != nil {
				return errors.New(capFailed)
			}
			n, removed = d.lookup(path), true
			continue
		}
		if k != "" {
			have[k] = true
		}
		i++
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		if !have[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if n == nil {
			if _, err := d.set(path, []byte(`[]`)); err != nil {
				return errors.New(capFailed)
			}
			n = d.lookup(path)
		}
		if err := d.addEntry(n, len(n.elems) == 0, want[k].text(), 2); err != nil {
			return errors.New(capFailed)
		}
		n = d.lookup(path)
	}
	// Our last rule went: the empty list goes too, unless a comment stands in it.
	if removed && n != nil && len(n.elems) == 0 && strings.TrimSpace(d.text[n.start+1:n.end-1]) == "" {
		d.remove(path)
	}
	return nil
}

// applyCaps writes what the levels mean into the document: the rules, and whether a connector
// is switched off. gone names what was just removed or renamed, so that its rules go as well.
func (e *env) applyCaps(d *document, p *capabilityPolicy, levels *capLevels, goneSkills, goneConnectors []string) error {
	skills, connectors := map[string]bool{}, map[string]bool{}
	for name := range levels.Skills {
		skills[name] = true
	}
	for name := range levels.Connectors {
		connectors[name] = true
	}
	for _, name := range goneSkills {
		skills[name] = true
	}
	for _, name := range goneConnectors {
		connectors[name] = true
	}
	policies, permissions := map[string]capRule{}, map[string]capRule{}
	for _, s := range e.skillList(p, levels) {
		skills[s.ID] = true
		switch s.Mode {
		case "off":
			policies["skill "+s.ID] = capRule{"skill.use", s.ID, "deny"}
		case "ask":
			permissions["skill "+s.ID] = skillRule(s.ID, "deny")
		}
	}
	for _, c := range configConnectors(d) {
		connectors[c.name] = true
		mode, _ := connectorLevel(c, p, levels)
		if off := mode == "off"; off != c.disabled() { // a level fixed centrally
			if err := setDisabled(d, c, off); err != nil {
				return err
			}
		}
		switch mode {
		case "off":
			policies["connector "+c.name] = capRule{"mcp.use", c.name, "deny"}
		case "ask":
			permissions["connector "+c.name] = connectorRule(c.name, "deny")
		}
	}
	err := syncRuleList(d, "policies", policies, func(r capRule) string {
		switch {
		case r.Action == "skill.use" && skills[r.Resource]:
			return "skill " + r.Resource
		case r.Action == "mcp.use" && connectors[r.Resource]:
			return "connector " + r.Resource
		}
		return ""
	})
	if err != nil {
		return err
	}
	return syncRuleList(d, "permissions", permissions, func(r capRule) string {
		if name := ruleName("skills", r, skills); name != "" {
			return "skill " + name
		}
		if name := ruleName("connectors", r, connectors); name != "" {
			return "connector " + name
		}
		return ""
	})
}

// syncCaps brings opencode.json in line with the levels. Nothing is locked, copied or written
// when the file already says it; a device without the file gets none.
func (e *env) syncCaps(p *capabilityPolicy, goneSkills, goneConnectors []string) (bool, error) {
	data, err := os.ReadFile(e.configFile())
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, errors.New(capFailed)
	}
	d, err := openDocument(string(data))
	if err != nil {
		return false, errors.New("Die Einstellungen sind gerade nicht lesbar.")
	}
	if err := e.applyCaps(d, p, e.loadLevels(), goneSkills, goneConnectors); err != nil {
		return false, err
	}
	if d.text == string(data) {
		return false, nil
	}
	return true, e.changeConfig(func(d *document) error {
		return e.applyCaps(d, p, e.loadLevels(), goneSkills, goneConnectors)
	})
}

// notePolicy writes what the manifest says into the levels file, where the plugin konnektoren/
// reads it (it cannot read the manifest): fixed: {skills: {id: mode}, connectors: {name: mode}}
// for what is laid down, defaults of the same shape for what is only suggested. A connector the
// manifest names (name, description) gets them as connector_info there, where the plugin reads
// its title. Written only when it differs.
func (e *env) notePolicy(p *capabilityPolicy) {
	type modes struct {
		Skills     map[string]string `json:"skills"`
		Connectors map[string]string `json:"connectors"`
	}
	fixed, defaults := modes{map[string]string{}, map[string]string{}}, modes{map[string]string{}, map[string]string{}}
	sort := func(rules map[string]capabilityRule, f, d map[string]string) {
		for name, rule := range rules {
			if rule.fixed() {
				f[name] = rule.Mode
			} else if validMode(rule.Mode) {
				d[name] = rule.Mode
			}
		}
	}
	if p != nil {
		sort(p.Skills, fixed.Skills, defaults.Skills)
		sort(p.Connectors, fixed.Connectors, defaults.Connectors)
	}
	levels := e.loadLevels()
	changed := false
	for key, m := range map[string]modes{"fixed": fixed, "defaults": defaults} {
		var want json.RawMessage
		if len(m.Skills)+len(m.Connectors) > 0 {
			want, _ = json.Marshal(m)
		}
		have := levels.rest[key]
		if (want == nil) == (have == nil) && (want == nil || sameJSON(have, want)) {
			continue
		}
		changed = true
		if want == nil {
			delete(levels.rest, key)
		} else {
			levels.rest[key] = want
		}
	}
	if p != nil {
		for name, rule := range p.Connectors {
			title := strings.TrimSpace(rule.Name)
			if title == "" {
				continue
			}
			info := levels.Info[name]
			if info.Title != title || info.Description != strings.TrimSpace(rule.Description) {
				info.Title, info.Description = title, strings.TrimSpace(rule.Description)
				levels.Info[name], changed = info, true
			}
		}
	}
	if changed {
		e.saveLevels(levels)
	}
}

// reconcileCaps: once the app knows the manifest, and whenever a list is loaded, the file follows
// the levels – so that the defaults (what comes centrally »Immer dabei«, own ones »Auf Anfrage«)
// and what is fixed hold without a click. tell: the window loads its lists anew after a change.
func (a *appServer) reconcileCaps(tell bool) {
	a.mu.Lock()
	ready := a.status != nil && !(a.op != nil && a.op.Running)
	a.mu.Unlock()
	if !ready {
		return
	}
	a.base.notePolicy(a.capPolicy())
	if changed, _ := a.base.syncCaps(a.capPolicy(), nil, nil); changed && tell {
		a.broadcast(event{"faehigkeiten", nil})
	}
}

// ---- the choice of a chat --------------------------------------------------------------------

// chatCap: one skill or connector as a chat may use it.
type chatCap struct {
	Name        string `json:"name"` // the folder of the skill, the key of the connector
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	On          bool   `json:"on"`
	Preset      bool   `json:"preset"`          // »Immer dabei«: on unless the chat says otherwise
	Fixed       bool   `json:"fixed"`           // »Immer dabei«, fixed centrally: the chat cannot switch it
	State       string `json:"state,omitempty"` // connectors: ok · login · err · wait
}

// chatChoices lists what is not »Aus«, and every name of this kind (for the rules to tell apart).
func (a *appServer) chatChoices(kind string) ([]chatCap, map[string]bool, error) {
	e, p := a.base, a.capPolicy()
	items, names := []chatCap{}, map[string]bool{}
	if kind == "skills" {
		for _, s := range e.skillsView(p) {
			names[s.ID] = true
			if s.Mode != "off" {
				items = append(items, chatCap{Name: s.ID, Title: s.Name, Description: s.Description, Preset: s.Mode == "always", Fixed: s.Fixed && s.Mode == "always"})
			}
		}
		return items, names, nil
	}
	view, err := a.connectorsView()
	if err != nil {
		return nil, nil, err
	}
	for _, c := range view["connectors"].([]connectorView) {
		names[c.ID] = true
		if c.Mode != "off" {
			items = append(items, chatCap{Name: c.ID, Title: c.Name, Description: c.Description, Preset: c.Mode == "always", Fixed: c.Fixed && c.Mode == "always", State: c.State})
		}
	}
	return items, names, nil
}

func chatRule(kind, name, effect string) capRule {
	if kind == "skills" {
		return skillRule(name, effect)
	}
	return connectorRule(name, effect)
}

// editRules takes our rules about the given names out of the rules of a session and adds one
// (nil: none). Rules of others keep their place; a list that already says it comes back unchanged.
func editRules(rules []json.RawMessage, kind string, names map[string]bool, add *capRule) ([]json.RawMessage, bool) {
	out, ours := make([]json.RawMessage, 0, len(rules)+1), []capRule{}
	for _, raw := range rules {
		if r, ok := parseRule(raw); ok && (r.Effect == "allow" || r.Effect == "deny") && ruleName(kind, r, names) != "" {
			ours = append(ours, r)
			continue
		}
		out = append(out, raw)
	}
	if add == nil {
		return out, len(ours) > 0
	}
	if len(ours) == 1 && ours[0] == *add {
		return rules, false
	}
	raw, _ := json.Marshal(*add)
	return append(out, raw), true
}

type sessionRules struct {
	ID          string            `json:"id"`
	ParentID    string            `json:"parentID"`
	Permissions []json.RawMessage `json:"permissions"`
}

// setSessionRules changes the rules of one session; nothing is sent when nothing changes.
func (e *env) setSessionRules(id, kind string, names map[string]bool, add *capRule) ([]json.RawMessage, error) {
	var s sessionRules
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s); err != nil {
		return nil, err
	}
	rules, changed := editRules(s.Permissions, kind, names, add)
	if !changed {
		return s.Permissions, nil
	}
	return rules, e.oc("PATCH", "/api/session/"+url.PathEscape(id), map[string]any{"permissions": rules}, nil)
}

// subSessions: the sessions of the subagents of a chat, and theirs.
func (e *env) subSessions(id string) []string {
	var found []string
	seen, level := map[string]bool{id: true}, []string{id}
	for depth := 0; depth < childDepth && len(level) > 0; depth++ {
		var next []string
		for _, parent := range level {
			var list []sessionRules
			if e.oc("GET", "/api/session?limit=400&order=desc&parentID="+url.QueryEscape(parent), nil, &list) != nil {
				continue
			}
			for _, s := range list {
				if s.ParentID == parent && chatSession.MatchString(s.ID) && !seen[s.ID] {
					seen[s.ID] = true
					next, found = append(next, s.ID), append(found, s.ID)
				}
			}
		}
		level = next
	}
	return found
}

// chatCaps: POST /api/skills/chat and /api/connectors/chat with {"cap": {session, name?, on?,
// reset?}} – what this chat uses, after the change if one is asked for.
func (a *appServer) chatCaps(kind string, r capRequest) (any, error) {
	e := a.base
	if !chatSession.MatchString(r.Session) {
		return nil, errors.New(capFailed)
	}
	items, names, err := a.chatChoices(kind)
	if err != nil {
		return nil, err
	}
	target, add := map[string]bool{}, (*capRule)(nil)
	if r.ID == "" {
		r.ID = r.Name
	}
	switch {
	case r.Reset:
		// what the window lists and may switch; what is fixed is not ours to touch
		for _, item := range items {
			if !item.Fixed {
				target[item.Name] = true
			}
		}
	case r.ID != "" && r.On != nil:
		var item *chatCap
		for i := range items {
			if items[i].Name == r.ID {
				item = &items[i]
			}
		}
		if item == nil {
			return nil, errors.New(map[string]string{"skills": skillGone, "connectors": connectorGone}[kind])
		}
		if item.Fixed {
			return nil, errors.New(capFixed)
		}
		target[r.ID] = true
		// Back at what the level says: our rule goes, the opposite is not written.
		if *r.On != item.Preset {
			rule := chatRule(kind, r.ID, map[bool]string{true: "allow", false: "deny"}[*r.On])
			add = &rule
		}
	}
	rules, err := e.setSessionRules(r.Session, kind, target, add)
	if err != nil {
		return nil, errors.New(capFailed)
	}
	partial := false
	if len(target) > 0 {
		// Subagents that already run do not inherit a later change. One that fails leaves the
		// chat switched; the window says so.
		for _, child := range e.subSessions(r.Session) {
			if _, err := e.setSessionRules(child, kind, target, add); err != nil {
				partial = true
			}
		}
	}
	on := map[string]bool{}
	for _, raw := range rules {
		if rule, ok := parseRule(raw); ok {
			if name := ruleName(kind, rule, names); name != "" && (rule.Effect == "allow" || rule.Effect == "deny") {
				on[name] = rule.Effect == "allow" // the last one wins
			}
		}
	}
	ours := map[string]bool{}
	for i := range items {
		items[i].On = items[i].Preset
		if v, ok := on[items[i].Name]; ok {
			items[i].On = v
		}
		if !items[i].Fixed {
			ours[items[i].Name] = true
		}
	}
	// Is there anything to reset?
	_, changed := editRules(rules, kind, ours, nil)
	res := map[string]any{"items": items, "changed": changed}
	if partial {
		res["warning"] = childFailed
	}
	return res, nil
}

// ---- signing in ------------------------------------------------------------------------------

func (a *appServer) loginRunning(name string) bool {
	capLoginMu.Lock()
	defer capLoginMu.Unlock()
	return a.capLogins[name]
}

func (a *appServer) setLogin(name string, on bool) {
	capLoginMu.Lock()
	defer capLoginMu.Unlock()
	if a.capLogins == nil {
		a.capLogins = map[string]bool{}
	}
	if on {
		a.capLogins[name] = true
	} else {
		delete(a.capLogins, name)
	}
}

// integration: under which name the service keeps the sign-in of a connector.
func (a *appServer) integration(name string) (string, error) {
	entries, err := a.base.readConnectors()
	if err != nil {
		return "", err
	}
	known := false
	for _, c := range entries {
		known = known || c.name == name
	}
	if !known {
		return "", errors.New(connectorGone)
	}
	list, err := a.base.mcpList()
	if err != nil {
		return "", errors.New(loginFailed)
	}
	for _, s := range list {
		if s.Name == name && s.IntegrationID != "" {
			return s.IntegrationID, nil
		}
	}
	return "", errors.New(loginFailed)
}

// connectorLogin starts the sign-in with the browser and comes back at once; the window hears
// when it is over (event »faehigkeiten«).
func (a *appServer) connectorLogin(name string) error {
	e := a.base
	if a.loginRunning(name) {
		return nil
	}
	id, err := a.integration(name)
	if err != nil {
		return err
	}
	var attempt struct {
		AttemptID string `json:"attemptID"`
		URL       string `json:"url"`
	}
	base := "/api/integration/" + url.PathEscape(id) + "/connect/oauth"
	if e.oc("POST", base, map[string]string{"methodID": id}, &attempt) != nil || attempt.AttemptID == "" {
		return errors.New(loginFailed)
	}
	one := base + "/" + url.PathEscape(attempt.AttemptID)
	if u, err := url.Parse(attempt.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || openBrowser(e, attempt.URL) != nil {
		e.oc("DELETE", one, nil, nil)
		return errors.New(loginFailed)
	}
	a.setLogin(name, true)
	a.broadcast(event{"faehigkeiten", nil})
	go func() {
		over := time.Now().Add(loginLimit)
		for {
			time.Sleep(loginPoll)
			var state struct {
				Status string `json:"status"`
			}
			if e.oc("GET", one, nil, &state) != nil || state.Status != "pending" {
				break
			}
			if time.Now().After(over) {
				e.oc("DELETE", one, nil, nil)
				break
			}
		}
		a.setLogin(name, false)
		a.broadcast(event{"faehigkeiten", nil})
	}()
	return nil
}

// connectorLogout removes the access data the service keeps for this connector. Only their
// number and the name of the sign-in are read from the answer – never what they hold.
func (a *appServer) connectorLogout(name string) error {
	e := a.base
	id, err := a.integration(name)
	if err != nil {
		return err
	}
	var list []struct {
		ID            string `json:"id"`
		IntegrationID string `json:"integrationID"`
	}
	if e.oc("GET", "/api/credential", nil, &list) != nil {
		return errors.New(capFailed)
	}
	for _, c := range list {
		if c.IntegrationID == id && c.ID != "" {
			if e.oc("DELETE", "/api/credential/"+url.PathEscape(c.ID), nil, nil) != nil {
				return errors.New(capFailed)
			}
		}
	}
	return nil
}

// connectorReconnect: »Erneut verbinden«.
func (a *appServer) connectorReconnect(name string) error {
	e := a.base
	entries, err := e.readConnectors()
	if err != nil {
		return err
	}
	for _, c := range entries {
		if c.name != name {
			continue
		}
		base := "/api/experimental/mcp/" + url.PathEscape(name)
		e.oc("POST", base+"/disconnect", nil, nil)
		if e.oc("POST", base+"/connect", nil, nil) != nil {
			return errors.New("Die Verbindung kommt nicht zustande.")
		}
		return nil
	}
	return errors.New(connectorGone)
}

func isMcpStatusEvent(data []byte) bool {
	var ev struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(bytes.TrimSpace(data), &ev) == nil && ev.Type == mcpStatusEvent
}
