package main

// The switch of »Belege«: »Belege automatisch prüfen« in the settings – »Immer«, »Bei Recherchen«
// (default: the rounds that loaded the skill recherche or belege) or »Aus« – and »In diesem Chat
// prüfen« in the popover of the title bar's button (one chat, wins over the setting). Kept in
// <config>/opencode4brain/belege-schalter.json = {"vorgabe": "immer"|"recherche"|"aus", "chats":
// {"<id>": bool}}; the plugin reads it before it checks a turn (src/server.js belChatOn). A chat that
// is off keeps its last turn unchecked; switching it on checks that turn (the window asks the
// plugin, method »belegeNachholen«).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// belSwitchMax: at most this many chats with a choice of their own; the oldest go first.
const belSwitchMax = 2000

// the values of »Belege automatisch prüfen«
const (
	belAlways   = "immer"
	belResearch = "recherche"
	belNever    = "aus"
)

type belSwitch struct {
	Vorgabe string          `json:"vorgabe"`
	Chats   map[string]bool `json:"chats"`
	// when each chat's choice was made (unix ms), for keeping the newest belSwitchMax
	Seit map[string]int64 `json:"seit,omitempty"`
}

var belSwitchLock sync.Mutex

func (e *env) belSwitchFile() string {
	return filepath.Join(e.configDir(), "opencode4brain", "belege-schalter.json")
}

// belVorgabe: a stored value as one of the three; an old true/false as »immer«/»aus«; else the default.
func belVorgabe(raw json.RawMessage) string {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		if b {
			return belAlways
		}
		return belNever
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && (s == belAlways || s == belResearch || s == belNever) {
		return s
	}
	return belResearch
}

// readBelSwitch: the switch file; none or unreadable: »Bei Recherchen«, no chat of its own.
func (e *env) readBelSwitch() belSwitch {
	s := belSwitch{Vorgabe: belResearch}
	if raw, err := os.ReadFile(e.belSwitchFile()); err == nil {
		var got struct {
			Vorgabe json.RawMessage  `json:"vorgabe"`
			Chats   map[string]bool  `json:"chats"`
			Seit    map[string]int64 `json:"seit"`
		}
		if json.Unmarshal(raw, &got) == nil {
			s.Vorgabe = belVorgabe(got.Vorgabe)
			s.Chats, s.Seit = got.Chats, got.Seit
		}
	}
	if s.Chats == nil {
		s.Chats = map[string]bool{}
	}
	if s.Seit == nil {
		s.Seit = map[string]int64{}
	}
	return s
}

// writeBelSwitch: atomically (a temporary file, then renamed).
func (e *env) writeBelSwitch(s belSwitch) error {
	file := e.belSwitchFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// belChatChecked: whether the chat is switched on (the popover's »In diesem Chat prüfen«) – its own
// choice, else the setting: »Immer« and »Bei Recherchen« on (the latter checks only the rounds that
// loaded the skill recherche or belege; the plugin decides that per round), »Aus« off.
func (e *env) belChatChecked(s belSwitch, id string) bool {
	if v, ok := s.Chats[id]; ok {
		return v
	}
	return s.Vorgabe != belNever
}

// belSwitchView: GET /api/belege/schalter?id=<chat> → {vorgabe, on, eigen (the chat has its own choice)}.
func (a *appServer) belSwitchView(id string) (map[string]any, bool) {
	if id != "" && !chatIDPattern.MatchString(id) {
		return nil, false
	}
	s := a.base.readBelSwitch()
	_, own := s.Chats[id]
	return map[string]any{"vorgabe": s.Vorgabe, "on": a.base.belChatChecked(s, id), "eigen": own && id != ""}, true
}

// belSwitchSet: POST /api/belege/schalter – {id, on} the chat; {what} the setting (immer, recherche,
// aus). A chat's choice equal to what the setting gives it is not kept (it follows the setting).
func (a *appServer) belSwitchSet(id string, on bool, what string) (map[string]any, bool) {
	if id != "" && !chatIDPattern.MatchString(id) {
		return nil, false
	}
	belSwitchLock.Lock()
	defer belSwitchLock.Unlock()
	s := a.base.readBelSwitch()
	if id == "" {
		if what != belAlways && what != belResearch && what != belNever {
			return nil, false
		}
		s.Vorgabe = what
		// a choice that now equals the setting goes
		for k, v := range s.Chats {
			if v == (what != belNever) {
				delete(s.Chats, k)
			}
		}
	} else {
		delete(s.Chats, id)
		if a.base.belChatChecked(s, id) != on {
			s.Chats[id] = on
			s.Seit[id] = time.Now().UnixMilli()
		}
	}
	if len(s.Chats) > belSwitchMax {
		ids := make([]string, 0, len(s.Chats))
		for k := range s.Chats {
			ids = append(ids, k)
		}
		sort.Slice(ids, func(i, j int) bool { return s.Seit[ids[i]] > s.Seit[ids[j]] })
		for _, k := range ids[belSwitchMax:] {
			delete(s.Chats, k)
		}
	}
	for k := range s.Seit {
		if _, ok := s.Chats[k]; !ok {
			delete(s.Seit, k)
		}
	}
	if err := a.base.writeBelSwitch(s); err != nil {
		return nil, false
	}
	return a.belSwitchView(id)
}
