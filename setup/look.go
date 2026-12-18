package main

// The theme of Brain Agent (»Einstellungen → Darstellung → Theme«, docs/plan-themes.md): colours,
// fonts and the chat's shape, beside light/dark. The themes are listed in ui/themes.json (id and
// name, in the order of the picker); their values are blocks in ui/themes.css. Which one a device
// shows: its own choice (settings.json »look«), else the manifest's »theme«, else »brain«. An id not
// (or no longer) in the list counts as not chosen.
//
// settings.json »theme« is older and keeps light/dark; that is why the theme's key there is »look«.

import (
	"encoding/json"
	"sync"
)

const lookDefault = "brain"

type lookEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var lookList = sync.OnceValue(func() []lookEntry {
	var list []lookEntry
	if data, err := uiFiles.ReadFile("ui/themes.json"); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	if len(list) == 0 {
		list = []lookEntry{{ID: lookDefault, Name: "Brain"}}
	}
	return list
})

func knownLook(id string) bool {
	for _, l := range lookList() {
		if l.ID == id {
			return true
		}
	}
	return false
}

// lookPreset: the theme of devices without an own choice – the manifest's, else »brain«.
func (a *appServer) lookPreset() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status != nil && a.status.manifest != nil && knownLook(a.status.manifest.Theme) {
		return a.status.manifest.Theme
	}
	return lookDefault
}

// look: the theme this device shows.
func (a *appServer) look() string {
	if own := a.base.loadSettings().Look; knownLook(own) {
		return own
	}
	return a.lookPreset()
}

// lookView: what »Darstellung → Theme« needs.
func (a *appServer) lookView() map[string]any {
	own := a.base.loadSettings().Look
	return map[string]any{"look": a.look(), "preset": a.lookPreset(), "own": knownLook(own), "themes": lookList()}
}
