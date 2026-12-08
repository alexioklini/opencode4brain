package main

// The models the page offers come from the plugin, not from everything the router has for the key
// (decision of 08.12.2026): skills/uebersetzen/modelle.json, shipped in the signed plugin zip.
// Lokal: »Apple (auf dem M4)« – Apple Translation for a plain translation, Apple's language model
// for style, address, improving and other wordings, chosen per job – and »Canto 4 (Lokal)«;
// Cloud: »Rhapsody 4.1«. Local or cloud is still the router's is_local of the model behind an
// entry: an entry whose model is missing or on the wrong side is not offered (a line in the log).
// A setting outside the list counts as the default. Speech has no model choice.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// uSaidOnce: a hidden entry is written to the log once per start, not with every look at the page.
var uSaidOnce sync.Map

func (e *env) uSayOnce(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if _, seen := uSaidOnce.LoadOrStore(line, true); !seen {
		e.say("%s", line)
	}
}

type uChoice struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Models map[string]string `json:"modelle,omitempty"` // uebersetzen, schreiben, texterkennung → the router's model
	Local  bool              `json:"local"`
}

type uChoiceFile struct {
	Lokal []uChoice `json:"lokal"`
	Cloud []uChoice `json:"cloud"`
}

// uChoicesBuiltin: the same list, for a plugin without the file.
var uChoicesBuiltin = uChoiceFile{
	Lokal: []uChoice{
		{ID: "apple", Name: "Apple (auf dem M4)", Models: map[string]string{"uebersetzen": "apple-translate", "schreiben": "apple-fm-system", "texterkennung": "apple-vision-ocr"}},
		{ID: "canto-4", Name: "Canto 4 (Lokal)"},
	},
	Cloud: []uChoice{{ID: "rhapsody-4.1", Name: "Rhapsody 4.1"}},
}

func (e *env) uChoiceFile() uChoiceFile {
	var f uChoiceFile
	data, err := os.ReadFile(filepath.Join(e.uSkillDir(), "modelle.json"))
	if err != nil || json.Unmarshal(data, &f) != nil || len(f.Lokal) == 0 {
		return uChoicesBuiltin
	}
	return f
}

// uChoices: the entries that are there and on their side, in the file's order.
func (e *env) uChoices() (local, cloud []uChoice) {
	list, _ := e.uModelList(false)
	byID := map[string]uModel{}
	for _, m := range list {
		byID[m.ID] = m
	}
	f := e.uChoiceFile()
	check := func(c uChoice, wantLocal bool) bool {
		ids := []string{c.ID}
		if len(c.Models) > 0 {
			ids = ids[:0]
			keys := make([]string, 0, len(c.Models))
			for k := range c.Models {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				// Text recognition is optional: not every router has it.
				if k != "texterkennung" {
					ids = append(ids, c.Models[k])
				}
			}
		}
		for _, id := range ids {
			m, ok := byID[id]
			if !ok {
				e.uSayOnce("Übersetzungen: %s nicht angeboten – %s gibt es beim Router nicht", c.Name, id)
				return false
			}
			if m.Local != wantLocal {
				e.uSayOnce("Übersetzungen: %s nicht angeboten – %s ist beim Router nicht %s", c.Name, id, map[bool]string{true: "lokal", false: "Cloud"}[wantLocal])
				return false
			}
		}
		return true
	}
	for _, c := range f.Lokal {
		if check(c, true) {
			c.Local = true
			local = append(local, c)
		}
	}
	for _, c := range f.Cloud {
		if check(c, false) {
			cloud = append(cloud, c)
		}
	}
	return local, cloud
}

func uFindChoice(list []uChoice, id string) (uChoice, bool) {
	for _, c := range list {
		if c.ID == id {
			return c, true
		}
	}
	return uChoice{}, false
}

// uChosen: the settings as the page shows them – a choice of the list, else the default.
func (e *env) uChosen(set uSettings) uSettings {
	local, cloud := e.uChoices()
	if _, ok := uFindChoice(local, set.Model); !ok {
		set.Model = ""
		if _, ok := uFindChoice(local, set.TextModel); ok {
			set.Model = set.TextModel // a setting from before 0.21.3
		} else if len(local) > 0 {
			set.Model = local[0].ID
		}
	}
	if _, ok := uFindChoice(cloud, set.CloudModel); !ok {
		set.CloudModel = ""
		if len(cloud) > 0 {
			set.CloudModel = cloud[0].ID
		}
	}
	set.TextModel, set.SpeechModel = "", ""
	return set
}

// uResolve: the settings with the router's models for the work: Model translates, TextModel
// writes, CloudModel is »Cloud« ("" where the list has none: then nothing is offered).
func (e *env) uResolve(set uSettings) uSettings {
	set = e.uChosen(set)
	local, cloud := e.uChoices()
	c, ok := uFindChoice(local, set.Model)
	switch {
	case !ok:
		set.Model, set.TextModel = "", ""
	case len(c.Models) > 0:
		set.Model, set.TextModel = c.Models["uebersetzen"], c.Models["schreiben"]
	default:
		set.Model, set.TextModel = c.ID, c.ID
	}
	if _, ok := uFindChoice(cloud, set.CloudModel); !ok {
		set.CloudModel = "-" // none of the list: »Cloud« finds no model
	}
	return set
}
