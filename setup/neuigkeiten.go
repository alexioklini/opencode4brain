package main

// Neuigkeiten: what is new for the people using Brain Agent, stand by stand, in their words
// (owner's wish 2026-12-17). The texts live in setup/neuigkeiten.json; build.mjs puts the ones up
// to the published beta into the signed manifest (`neuigkeiten`), and a promoted stable carries
// them along. The window opens them with a click on »Stand …«.

import "encoding/json"

// A point with Art "neu" is a new feature or a change of the window: told with its picture. Every
// other point is an improvement or a fix: with a picture on a card of its own, else in the list below.
type newsPoint struct {
	Title string `json:"titel"`
	Text  string `json:"text"`
	Art   string `json:"art,omitempty"`
	Image string `json:"bild,omitempty"` // a file in ui/neuigkeiten (made by tools/neuigkeiten/bilder.mjs)
	Alt   string `json:"bildtext,omitempty"` // what it shows: for those who cannot see it, and below it
	// how to get there (2 to 4 short steps) and a sentence to try in a chat (owner's wish 2026-12-25)
	Steps   []string `json:"schritte,omitempty"`
	Example string   `json:"beispiel,omitempty"`
}

type newsEntry struct {
	Beta   int64       `json:"beta"` // the beta stand that first brought it
	Date   string      `json:"datum"`
	Title  string      `json:"titel"`
	Points []newsPoint `json:"punkte"`
}

// newsVersion: what one version (a stand of stable) brought: its highlights, then the entries of the
// beta stands From..Upto (owner's wish 2026-12-24). Nr 0 is the version still being tested.
type newsVersion struct {
	Nr         int64       `json:"version,omitempty"`
	From       int64       `json:"von"`
	Upto       int64       `json:"bis,omitempty"`
	Date       string      `json:"datum,omitempty"`
	Highlights []string    `json:"highlights"`
	Entries    []newsEntry `json:"eintraege,omitempty"`
	Coming     bool        `json:"kommt,omitempty"` // the device does not have it yet
}

// newsVersions sorts the entries (newest first, `coming` of them not here yet) into their versions.
// A version the device has in part shows the rest as a block of its own before it.
func newsVersions(entries []newsEntry, coming int, known []newsVersion) []newsVersion {
	out := []newsVersion{}
	for _, v := range known {
		var here, next []newsEntry
		for i, e := range entries {
			if e.Beta < v.From || (v.Upto > 0 && e.Beta > v.Upto) {
				continue
			}
			if i < coming {
				next = append(next, e)
			} else {
				here = append(here, e)
			}
		}
		if len(next) > 0 {
			n := v
			n.Entries, n.Coming = next, true
			if len(here) > 0 {
				n.Highlights = nil
			}
			out = append(out, n)
		}
		if len(here) > 0 {
			v.Entries = here
			out = append(out, v)
		}
	}
	return out
}

// newsView: the entries this device has, newest first, and those that come with the next update.
type newsView struct {
	Entries []newsEntry `json:"eintraege"`
	Coming  int         `json:"kommt"` // how many of the first entries the device does not have yet
	Upto    int64       `json:"bis"`   // the beta stand that matches this device's state
	// Versions: the same entries, grouped for the page
	Versions []newsVersion `json:"versionen"`
}

// news: the entries of `m` up to the stand the device runs. A beta device runs beta serials; a
// stable device runs the stable serial whose manifest names its beta.
func news(m *manifest, applied int64) newsView {
	out := newsView{Entries: []newsEntry{}, Versions: []newsVersion{}}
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
	var known []newsVersion
	if len(m.NewsVersions) > 0 {
		_ = json.Unmarshal(m.NewsVersions, &known)
	}
	if len(known) == 0 { // a manifest from before beta 292: every entry stands for itself
		for _, e := range out.Entries {
			known = append(known, newsVersion{From: e.Beta, Upto: e.Beta, Date: e.Date, Highlights: []string{e.Title}})
		}
	}
	out.Versions = newsVersions(out.Entries, out.Coming, known)
	return out
}
