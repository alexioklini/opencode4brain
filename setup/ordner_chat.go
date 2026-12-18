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
	Flat  bool   `json:"flat"` // without its subfolders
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

// chatFolders answers POST /api/chat/folders {id} and {id, dir, write, flat, remove}: the folders the
// chat may use besides its own, after the change if one is asked for.
func (a *appServer) chatFolders(w http.ResponseWriter, req request) {
	e := a.base
	var s sessionRules
	if err := e.oc("GET", "/api/session/"+url.PathEscape(req.ID), nil, &s); err != nil {
		fail(w, 502, err.Error())
		return
	}
	// {id, dir, open}: shows a folder released to this chat in Finder/Explorer – only one of its own,
	// so the page cannot open just any place (operator, 2026-12-18)
	if req.Open {
		dir := filepath.Clean(e.expandHome(strings.TrimSpace(req.Dir)))
		for _, f := range folderRules(s.Permissions) {
			if filepath.Clean(f.Path) == dir && isDir(dir) {
				if err := e.openURL("file://" + filepath.ToSlash(dir)); err != nil {
					fail(w, 500, err.Error())
					return
				}
				answer(w, 200, map[string]any{"folders": folderRules(s.Permissions)})
				return
			}
		}
		fail(w, 400, fmt.Sprintf("Ordner nicht gefunden: %s", req.Dir))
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
		for _, id := range append([]string{req.ID}, e.subSessions(req.ID)...) {
			var t sessionRules
			if id != req.ID {
				if e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &t) != nil {
					continue
				}
			} else {
				t = s
			}
			rules := withFolder(t.Permissions, dir, req.Write, req.Flat, req.Remove)
			if err := e.oc("PATCH", "/api/session/"+url.PathEscape(id), map[string]any{"permissions": rules}, nil); err != nil && id == req.ID {
				fail(w, 502, err.Error())
				return
			}
			if id == req.ID {
				s.Permissions = rules
			}
		}
	}
	answer(w, 200, map[string]any{"folders": folderRules(s.Permissions)})
}
