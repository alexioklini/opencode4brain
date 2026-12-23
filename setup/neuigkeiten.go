package main

// Neuigkeiten: what is new for the people using Brain Agent, stand by stand, in their words
// (owner's wish 2026-12-17). The texts live in setup/neuigkeiten.json; build.mjs puts the ones up
// to the published beta into the signed manifest (`neuigkeiten`), and a promoted stable carries
// them along. The window opens them with a click on »Stand …«.

import "encoding/json"

// A point with Art "neu" is a new feature or a change of the window: told with its picture. Every
// other point is an improvement or a fix and goes into the list below them.
type newsPoint struct {
	Title string `json:"titel"`
	Text  string `json:"text"`
	Art   string `json:"art,omitempty"`
	Image string `json:"bild,omitempty"` // a file in ui/neuigkeiten (made by tools/neuigkeiten/bilder.mjs)
	Alt   string `json:"bildtext,omitempty"`
}

type newsEntry struct {
	Beta   int64       `json:"beta"` // the beta stand that first brought it
	Date   string      `json:"datum"`
	Title  string      `json:"titel"`
	Points []newsPoint `json:"punkte"`
}

// newsView: the entries this device has, newest first, and those that come with the next update.
type newsView struct {
	Entries []newsEntry `json:"eintraege"`
	Coming  int         `json:"kommt"` // how many of the first entries the device does not have yet
	Upto    int64       `json:"bis"`   // the beta stand that matches this device's state
}

// news: the entries of `m` up to the stand the device runs. A beta device runs beta serials; a
// stable device runs the stable serial whose manifest names its beta.
func news(m *manifest, applied int64) newsView {
	out := newsView{Entries: []newsEntry{}}
	if m == nil {
		return out
	}
	var all []newsEntry
	if len(m.Neuigkeiten) > 0 {
		_ = json.Unmarshal(m.Neuigkeiten, &all)
	}
	have := applied
	if m.Channel != "beta" {
		// the manifest's own beta is what its serial holds; a device behind it has an older one
		have = m.Beta
		if applied < m.Serial {
			have = 0
		}
	}
	top := m.Serial
	if m.Channel != "beta" {
		top = m.Beta
	}
	for _, e := range all {
		if e.Beta > top {
			continue
		}
		if have > 0 && e.Beta > have {
			out.Coming++
		}
		out.Entries = append(out.Entries, e)
	}
	out.Upto = have
	return out
}
