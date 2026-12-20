package main

// The folders of one chat (operator's decision 2026-12-17): besides the chat's own folder, the
// user adds folders for this chat – to read only, or to read and write. They are rules of the
// opencode session, which the plugin (src/ordner.js) and opencode's file tools follow:
//
//	{action: external_directory, resource: "<folder>/*", effect: allow}     the folder may be used
//	{action: edit,               resource: "<folder>/*", effect: deny}      … but not written
//	{action: external_directory, resource: "<folder>/*/*", effect: deny}    … only its own files,
//	                                                                         not its subfolders
//
// The sessions of the chat's subagents get the same rules (they keep a copy of the rules they
// were made with, docs/ordner-regeln-messung.md).
//
// A folder switched off (»Verwenden« aus, operator 2026-12-19) stays in the chat's list but has no
// rule at all – closed like any folder not listed, for opencode and the plugin alike. Only the
// chat's own session remembers it, in its metadata (brainFoldersOff: [{path, write, flat}]), so
// that switching it on again brings back the same choice.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

type chatFolder struct {
	Path  string `json:"path"`
	Write bool   `json:"write"`
	Flat  bool   `json:"flat"`          // without its subfolders
	Off   bool   `json:"off,omitempty"` // in the list, but not released (no rule)
}

const foldersOffKey = "brainFoldersOff"

// offFolders: the folders switched off, from the chat session's metadata.
func offFolders(meta map[string]any) []chatFolder {
	out := []chatFolder{}
	list, _ := meta[foldersOffKey].([]any)
	for _, x := range list {
		m, _ := x.(map[string]any)
		p, _ := m["path"].(string)
		if p == "" {
			continue
		}
		w, _ := m["write"].(bool)
		f, _ := m["flat"].(bool)
		out = append(out, chatFolder{Path: p, Write: w, Flat: f, Off: true})
	}
	return out
}

// withOffFolder: the metadata with `dir` off (with its choice) or not; nil when nothing changes.
// The other keys stay.
func withOffFolder(meta map[string]any, dir string, write, flat, off bool) map[string]any {
	before := offFolders(meta)
	list := []any{}
	changed := false
	for _, f := range before {
		if filepath.Clean(f.Path) == dir {
			changed = changed || !off || f.Write != write || f.Flat != flat
			continue
		}
		list = append(list, map[string]any{"path": f.Path, "write": f.Write, "flat": f.Flat})
	}
	if off {
		changed = changed || len(list) == len(before)
		list = append(list, map[string]any{"path": dir, "write": write, "flat": flat})
	}
	if !changed {
		return nil
	}
	out := map[string]any{}
	for k, v := range meta {
		out[k] = v
	}
	out[foldersOffKey] = list // an empty list, not gone: a PATCH that merges keeps a missing key
	return out
}

// chatFolderList: the chat's added folders, released and switched off, by name.
func chatFolderList(rules []json.RawMessage, meta map[string]any) []chatFolder {
	out := folderRules(rules)
	seen := map[string]bool{}
	for _, f := range out {
		seen[filepath.Clean(f.Path)] = true
	}
	for _, f := range offFolders(meta) {
		if !seen[filepath.Clean(f.Path)] {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out
}

// folderRules: the chat's added folders from a session's rules.
func folderRules(rules []json.RawMessage) []chatFolder {
	allowed, readOnly, flat := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, raw := range rules {
		r, ok := parseRule(raw)
		if !ok || !strings.HasSuffix(r.Resource, "/*") || r.Resource == "/*" {
			continue
		}
		if r.Action == "external_directory" && r.Effect == "deny" && strings.HasSuffix(r.Resource, "/*/*") {
			flat[strings.TrimSuffix(r.Resource, "/*/*")] = true
			continue
		}
		dir := strings.TrimSuffix(r.Resource, "/*")
		if r.Action == "external_directory" && r.Effect == "allow" {
			allowed[dir] = true
		}
		if r.Action == "edit" && r.Effect == "deny" {
			readOnly[dir] = true
		}
	}
	out := []chatFolder{}
	for dir := range allowed {
		out = append(out, chatFolder{Path: filepath.FromSlash(dir), Write: !readOnly[dir], Flat: flat[dir]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out
}

// withFolder: the rules with `dir` set as wanted (remove: gone); the other rules stay as they are.
func withFolder(rules []json.RawMessage, dir string, write, flat, remove bool) []json.RawMessage {
	resource := filepath.ToSlash(filepath.Clean(dir)) + "/*"
	out := make([]json.RawMessage, 0, len(rules)+3)
	for _, raw := range rules {
		if r, ok := parseRule(raw); ok && ((r.Resource == resource &&
			((r.Action == "external_directory" && r.Effect == "allow") || (r.Action == "edit" && r.Effect == "deny"))) ||
			(r.Resource == resource+"/*" && r.Action == "external_directory" && r.Effect == "deny")) {
			continue
		}
		out = append(out, raw)
	}
	if remove {
		return out
	}
	add := func(action, effect string) {
		raw, _ := json.Marshal(map[string]string{"action": action, "resource": resource, "effect": effect})
		out = append(out, raw)
	}
	add("external_directory", "allow")
	if !write {
		add("edit", "deny")
	}
	if flat {
		// opencode's `*` also matches `/`: the subfolders are shut again (the last rule wins)
		raw, _ := json.Marshal(map[string]string{"action": "external_directory", "resource": resource + "/*", "effect": "deny"})
		out = append(out, raw)
	}
	return out
}

// chatFolders answers POST /api/chat/folders {id} and {id, dir, write, flat, off, remove}: the
// folders the chat may use besides its own (off: listed, but not released), after the change if one
// is asked for.
func (a *appServer) chatFolders(w http.ResponseWriter, req request) {
	e := a.base
	var s struct {
		Permissions []json.RawMessage `json:"permissions"`
		Metadata    map[string]any    `json:"metadata"`
		Location    struct {
			Directory string `json:"directory"`
		} `json:"location"`
		Directory string `json:"directory"`
	}
	if err := e.oc("GET", "/api/session/"+url.PathEscape(req.ID), nil, &s); err != nil {
		fail(w, 502, err.Error())
		return
	}
	directory := ocSession{Directory: s.Directory, Location: s.Location}.dir()
	// {id, place}: opens the chat's results or work folder; one not there yet stays shut and is not
	// made – the menu shows it greyed out, gone since then nothing opens (operator, 2026-12-20)
	if req.Place != "" {
		p := e.chatPlaces(req.ID, directory)
		dir, there := p.Results, p.ResultsExists
		if req.Place == "work" {
			dir, there = p.Work, p.WorkExists
		} else if req.Place != "results" {
			fail(w, 400, "unbekannt")
			return
		}
		if !there || !isDir(dir) {
			answer(w, 200, map[string]any{"opened": false, "places": p})
			return
		}
		if err := e.openURL("file://" + filepath.ToSlash(dir)); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]any{"opened": true, "places": p})
		return
	}
	// {id, dir, open}: shows a folder of this chat's list, or one of the working folders the menu
	// offers (a chat's folder), in Finder/Explorer – so the page cannot open just any place
	// (operator, 2026-12-18)
	if req.Open {
		dir := filepath.Clean(e.expandHome(strings.TrimSpace(req.Dir)))
		if !isDir(dir) || !a.folderOfChats(dir, chatFolderList(s.Permissions, s.Metadata)) {
			fail(w, 400, fmt.Sprintf("Ordner nicht gefunden: %s", req.Dir))
			return
		}
		if err := e.openURL("file://" + filepath.ToSlash(dir)); err != nil {
			fail(w, 500, err.Error())
			return
		}
		answer(w, 200, map[string]any{"folders": chatFolderList(s.Permissions, s.Metadata)})
		return
	}
	if strings.TrimSpace(req.Dir) != "" {
		dir := filepath.Clean(e.expandHome(strings.TrimSpace(req.Dir)))
		if !filepath.IsAbs(dir) || (!req.Remove && !isDir(dir)) {
			fail(w, 400, fmt.Sprintf("Ordner nicht gefunden: %s", req.Dir))
			return
		}
		if !req.Remove && (dir == filepath.Clean(e.home) || filepath.Dir(dir) == dir) {
			fail(w, 400, "Den ganzen persönlichen Ordner oder ein ganzes Laufwerk gibt es nicht frei – bitte einen Ordner darin wählen.")
			return
		}
		// off: the folder's rules go like with »Nicht mehr freigeben«, the chat remembers it below
		rules, err := e.releaseChatFolder(req.ID, s.Permissions, dir, req.Write, req.Flat, req.Remove || req.Off)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		s.Permissions = rules
		if meta := withOffFolder(s.Metadata, dir, req.Write, req.Flat, req.Off && !req.Remove); meta != nil {
			if err := e.oc("PATCH", "/api/session/"+url.PathEscape(req.ID), map[string]any{"metadata": meta}, nil); err != nil {
				fail(w, 502, err.Error())
				return
			}
			s.Metadata = meta
		}
	}
	answer(w, 200, map[string]any{"folders": chatFolderList(s.Permissions, s.Metadata), "places": e.chatPlaces(req.ID, directory)})
}

// releaseChatFolder sets the rules of the added folder `dir` in the chat `id` (its rules now:
// `rules`) and its sub-chats; remove takes them away. The chat's rules after it.
func (e *env) releaseChatFolder(id string, rules []json.RawMessage, dir string, write, flat, remove bool) ([]json.RawMessage, error) {
	var mine []json.RawMessage
	for _, one := range append([]string{id}, e.subSessions(id)...) {
		var t sessionRules
		if one != id {
			if e.oc("GET", "/api/session/"+url.PathEscape(one), nil, &t) != nil {
				continue
			}
		} else {
			t = sessionRules{Permissions: rules}
		}
		next := withFolder(t.Permissions, dir, write, flat, remove)
		if err := e.oc("PATCH", "/api/session/"+url.PathEscape(one), map[string]any{"permissions": next}, nil); err != nil && one == id {
			return rules, err
		}
		if one == id {
			mine = next
		}
	}
	return mine, nil
}

// folderOfChats: `dir` is in the chat's list of added folders or is the folder of a chat (the
// working folders the folder menu offers come from the chats, chatsView).
func (a *appServer) folderOfChats(dir string, list []chatFolder) bool {
	same := func(p string) bool { return p != "" && strings.EqualFold(filepath.Clean(p), dir) }
	for _, f := range list {
		if same(f.Path) {
			return true
		}
	}
	var sessions []ocSession
	if a.base.oc("GET", "/api/session?limit=400&order=desc&archived=false&parentID=null", nil, &sessions) != nil {
		return false
	}
	for _, s := range sessions {
		if same(s.dir()) {
			return true
		}
	}
	return false
}
