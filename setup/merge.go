package main

// Bringing opencode.json to the wanted state without touching what belongs to the user.
// Three kinds of content: enforced settings (always set), defaults (set while the user has
// not chosen otherwise – known from what this program wrote last time) and everything else
// (never touched). Managed plugins are recognised by their package without the version.

import (
	"encoding/json"
	"fmt"
	"strings"
)

type mergeResult struct {
	text    string
	changes []string // what was changed
	notes   []string // what was deliberately left alone
	// What the state has to remember once the text is in force.
	defaults map[string]json.RawMessage
	plugins  []string
}

// parsePointer splits "/provider/llmrouter" into its keys (JSON pointer, object keys only).
func parsePointer(pointer string) ([]string, error) {
	if !strings.HasPrefix(pointer, "/") || len(pointer) < 2 {
		return nil, fmt.Errorf("ungültiger Pfad %q im Manifest", pointer)
	}
	parts := strings.Split(pointer[1:], "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

// pluginPackage returns the package of a plugin entry (a string or an object with "package").
func pluginPackage(entry []byte) string {
	var s string
	if json.Unmarshal(entry, &s) == nil {
		return s
	}
	var o struct {
		Package string `json:"package"`
	}
	if json.Unmarshal(entry, &o) == nil {
		return o.Package
	}
	return ""
}

// pluginID is the package without its version: the git ref ("#v0.12.1", kept: "::path:wiki")
// or the npm version ("name@1.2.3").
func pluginID(pkg string) string {
	if localPlugin(pkg) {
		// A folder of brain-setup's own (»…/plugins/opencode-wiki-2.0.2«): without the version.
		if m := pluginFolderVersion.FindStringSubmatch(strings.TrimRight(pkg, "/")); m != nil {
			return m[1]
		}
		return pkg
	}
	if i := strings.Index(pkg, "#"); i >= 0 {
		rest := pkg[i:]
		if j := strings.Index(rest, "::"); j >= 0 {
			return pkg[:i] + rest[j:]
		}
		return pkg[:i]
	}
	if !strings.Contains(pkg, "://") {
		if i := strings.LastIndex(pkg, "@"); i > 0 {
			return pkg[:i]
		}
	}
	return pkg
}

// brief shows a value in a report: scalars as they are, the rest only by kind.
func brief(value []byte) string {
	v := strings.TrimSpace(string(value))
	switch {
	case v == "":
		return "(nichts)"
	case v[0] == '{':
		return "(Objekt)"
	case v[0] == '[':
		return "(Liste)"
	}
	if len(v) > 80 {
		return v[:77] + "…"
	}
	return v
}

func mergeConfig(text string, m *manifest, st *state) (*mergeResult, error) {
	if strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")) == "" {
		text = "{}\n"
	}
	doc, err := openDocument(text)
	if err != nil {
		return nil, err
	}
	res := &mergeResult{defaults: map[string]json.RawMessage{}}
	for k, v := range st.Defaults {
		res.defaults[k] = v
	}

	if err := removeSettings(doc, m.Config.Remove, res); err != nil {
		return nil, err
	}
	for _, s := range m.Config.Settings {
		path, err := parsePointer(s.Path)
		if err != nil {
			return nil, err
		}
		name := strings.Join(path, ".")
		current := doc.value(path)
		if s.Mode == "default" {
			switch previous, known := st.Defaults[s.Path]; {
			case current == nil, known && sameJSON(current, previous) && !sameJSON(current, s.Value):
				if _, err := doc.set(path, s.Value); err != nil {
					return nil, err
				}
				res.changes = append(res.changes, fmt.Sprintf("%s: %s → %s", name, brief(current), brief(s.Value)))
				res.defaults[s.Path] = s.Value
			case sameJSON(current, s.Value):
				res.defaults[s.Path] = s.Value
			default:
				res.notes = append(res.notes, fmt.Sprintf("%s: eigene Einstellung %s bleibt (Vorgabe wäre %s)", name, brief(current), brief(s.Value)))
			}
			continue
		}
		changed, err := doc.set(path, s.Value)
		if err != nil {
			return nil, err
		}
		if changed {
			if current == nil {
				res.changes = append(res.changes, name+": ergänzt")
			} else {
				res.changes = append(res.changes, fmt.Sprintf("%s: auf den Soll-Stand gesetzt (war %s)", name, brief(current)))
			}
		}
	}

	if err := mergePlugins(doc, m, st, res); err != nil {
		return nil, err
	}
	res.text = doc.text
	return res, nil
}

func mergePlugins(doc *document, m *manifest, st *state, res *mergeResult) error {
	wanted := map[string]bool{}
	for _, entry := range m.Config.Plugins {
		pkg := pluginPackage(entry)
		if pkg == "" {
			return fmt.Errorf("Plugin-Eintrag ohne Paket im Manifest")
		}
		wanted[pluginID(pkg)] = true
		res.plugins = append(res.plugins, pluginID(pkg))
	}
	var retired []string
	for _, id := range st.Plugins {
		if !wanted[id] {
			retired = append(retired, id)
		}
	}
	if len(m.Config.Plugins) == 0 && len(retired) == 0 {
		return nil
	}
	path := []string{"plugins"}
	if arr := doc.lookup(path); arr == nil {
		if len(m.Config.Plugins) == 0 {
			return nil
		}
		if _, err := doc.set(path, []byte("[]")); err != nil {
			return err
		}
	} else if arr.kind != 'a' {
		return fmt.Errorf("\"plugins\" ist keine Liste")
	}
	// A plugin folder from a zip stands for the git address it replaces: an entry with that
	// address is the same plugin (a device that had it before brain-setup kept its list).
	alias := map[string]string{}
	for local, from := range m.localFrom {
		alias[pluginID(from)] = pluginID(local)
	}
	// Positions of the entries with one id, in the text as it now stands.
	find := func(id string) (*node, []int) {
		arr := doc.lookup(path)
		var at []int
		for i, e := range arr.elems {
			if pkg := pluginPackage(nodeJSON(doc.text, e)); pkg != "" {
				other := pluginID(pkg)
				if to, ok := alias[other]; ok {
					other = to
				}
				if other == id {
					at = append(at, i)
				}
			}
		}
		return arr, at
	}

	for _, entry := range m.Config.Plugins {
		pkg := pluginPackage(entry)
		id := pluginID(pkg)
		arr, at := find(id)
		if len(at) == 0 {
			if err := doc.appendElem(arr, entry, 2); err != nil {
				return err
			}
			res.changes = append(res.changes, "Plugin ergänzt: "+pkg)
			continue
		}
		if current := nodeJSON(doc.text, arr.elems[at[0]]); !sameJSON(current, entry) {
			old := pluginPackage(current)
			if err := doc.replaceElem(arr, at[0], entry, 2); err != nil {
				return err
			}
			if old != pkg {
				res.changes = append(res.changes, fmt.Sprintf("Plugin: %s → %s", old, pkg))
			} else {
				res.changes = append(res.changes, "Plugin-Optionen auf den Soll-Stand gesetzt: "+pkg)
			}
		}
		// A second entry of the same plugin (an old version left behind) goes.
		for {
			arr, at := find(id)
			if len(at) < 2 {
				break
			}
			gone := pluginPackage(nodeJSON(doc.text, arr.elems[at[len(at)-1]]))
			if err := doc.removeElem(arr, at[len(at)-1]); err != nil {
				return err
			}
			res.changes = append(res.changes, "doppelter Plugin-Eintrag entfernt: "+gone)
		}
	}
	for _, id := range retired {
		for {
			arr, at := find(id)
			if len(at) == 0 {
				break
			}
			gone := pluginPackage(nodeJSON(doc.text, arr.elems[at[0]]))
			if err := doc.removeElem(arr, at[0]); err != nil {
				return err
			}
			res.changes = append(res.changes, "Plugin entfernt (nicht mehr im Soll-Stand): "+gone)
		}
	}
	return nil
}

// removeSettings takes away what the manifest no longer brings. A connector (/mcp/servers/<name>)
// takes its rules along (permissions: ask, policies: off); an empty mcp.servers goes too.
func removeSettings(doc *document, pointers []string, res *mergeResult) error {
	for _, p := range pointers {
		path, err := parsePointer(p)
		if err != nil {
			return err
		}
		if len(path) == 0 || doc.value(path) == nil {
			continue
		}
		if _, err := doc.remove(path); err != nil {
			return err
		}
		res.changes = append(res.changes, strings.Join(path, ".")+": entfernt")
		if len(path) != 3 || path[0] != "mcp" || path[1] != "servers" {
			continue
		}
		gone := map[string]bool{path[2]: true}
		if err := syncRuleList(doc, "permissions", nil, func(r capRule) string {
			return ruleName("connectors", r, gone)
		}); err != nil {
			return err
		}
		if err := syncRuleList(doc, "policies", nil, func(r capRule) string {
			if r.Action == "mcp.use" && gone[r.Resource] {
				return r.Resource
			}
			return ""
		}); err != nil {
			return err
		}
		if n := doc.lookup([]string{"mcp", "servers"}); n != nil && n.kind == 'o' && len(n.members) == 0 && strings.TrimSpace(doc.text[n.start+1:n.end-1]) == "" {
			doc.remove([]string{"mcp", "servers"})
		}
	}
	return nil
}
