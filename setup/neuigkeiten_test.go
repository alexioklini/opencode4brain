package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNewsUpToTheDevicesStand(t *testing.T) {
	entries, _ := json.Marshal([]newsEntry{{Beta: 187, Title: "c"}, {Beta: 186, Title: "b"}, {Beta: 184, Title: "a"}})
	beta := &manifest{Channel: "beta", Serial: 187, Neuigkeiten: entries}
	if v := news(beta, 187); len(v.Entries) != 3 || v.Coming != 0 {
		t.Fatalf("beta device on 187: %+v", v)
	}
	if v := news(beta, 186); v.Coming != 1 || v.Upto != 186 {
		t.Fatalf("beta device on 186 sees 187 as coming: %+v", v)
	}
	stable := &manifest{Channel: "stable", Serial: 90, Beta: 186, Neuigkeiten: entries}
	if v := news(stable, 90); len(v.Entries) != 2 || v.Coming != 0 {
		t.Fatalf("stable 90 = beta 186: %+v", v)
	}
	if v := news(nil, 0); v.Entries == nil {
		t.Fatal("no manifest: an empty list, not null")
	}
}

func TestNewsFileReadsAndIsWrittenForPeople(t *testing.T) {
	raw, err := os.ReadFile("neuigkeiten.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Eintraege []newsEntry `json:"eintraege"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Eintraege) == 0 {
		t.Fatalf("neuigkeiten.json: %v", err)
	}
	for _, e := range f.Eintraege {
		if e.Beta == 0 || e.Date == "" || e.Title == "" || len(e.Points) == 0 {
			t.Fatalf("incomplete entry %+v", e)
		}
		for _, p := range e.Points {
			// what is new is shown: the picture is there, with a text for those who cannot see it
			if (p.Art == "neu") != (p.Image != "") || (p.Image != "") != (p.Alt != "") || (p.Art != "" && p.Art != "neu") {
				t.Fatalf("entry %d, %s: art, bild and bildtext belong together", e.Beta, p.Title)
			}
			if p.Image != "" {
				if _, err := uiFiles.ReadFile("ui/neuigkeiten/" + p.Image); err != nil {
					t.Fatalf("entry %d, %s: %v", e.Beta, p.Title, err)
				}
			}
			for _, inner := range []string{"Plugin", "Manifest", "opencode", "brain-setup", "Router 0.", "setup 0."} {
				if strings.Contains(p.Text+p.Title, inner) {
					t.Fatalf("entry %d names an internal (%s): %s", e.Beta, inner, p.Title)
				}
			}
		}
	}
}
