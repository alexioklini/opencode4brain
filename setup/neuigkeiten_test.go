package main

import (
	"encoding/json"
	"fmt"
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

// By version (owner's wish 2026-12-24): what a device has in part splits, the rest stays together.
func TestNewsByVersion(t *testing.T) {
	entries, _ := json.Marshal([]newsEntry{{Beta: 192}, {Beta: 191}, {Beta: 190}, {Beta: 185}, {Beta: 170}})
	versions, _ := json.Marshal([]newsVersion{{From: 191, Highlights: []string{"neu"}}, {Nr: 90, From: 186, Upto: 190, Highlights: []string{"b"}}, {Nr: 89, From: 180, Upto: 185, Highlights: []string{"a"}}})
	show := func(v newsView) string {
		out := ""
		for _, x := range v.Versions {
			out += fmt.Sprintf("%d:%d:%v:%d ", x.Nr, len(x.Entries), x.Coming, len(x.Highlights))
		}
		return out
	}
	beta := &manifest{Channel: "beta", Serial: 192, Neuigkeiten: entries, NewsVersions: versions}
	for applied, want := range map[int64]string{192: "0:2:false:1 90:1:false:1 89:1:false:1 ", 191: "0:1:true:0 0:1:false:1 90:1:false:1 89:1:false:1 ", 190: "0:2:true:1 90:1:false:1 89:1:false:1 "} {
		if got := show(news(beta, applied)); got != want {
			t.Errorf("beta %d: %q, want %q", applied, got, want)
		}
	}
	stable := &manifest{Channel: "stable", Serial: 90, Beta: 190, Neuigkeiten: entries, NewsVersions: versions}
	if got := show(news(stable, 90)); got != "90:1:false:1 89:1:false:1 " {
		t.Errorf("stable: %q", got)
	}
	if got := show(news(&manifest{Channel: "beta", Serial: 192, Neuigkeiten: entries}, 192)); strings.Count(got, ":1:false:1") != 5 {
		t.Errorf("a manifest without versions: %q", got)
	}
}

func TestNewsFileReadsAndIsWrittenForPeople(t *testing.T) {
	raw, err := os.ReadFile("neuigkeiten.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Eintraege []newsEntry   `json:"eintraege"`
		Versionen []newsVersion `json:"versionen"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Eintraege) == 0 {
		t.Fatalf("neuigkeiten.json: %v", err)
	}
	// the versions follow each other without a gap or an overlap, each with its highlights; only the
	// first may still be without a number
	for i, v := range f.Versionen {
		if len(v.Highlights) == 0 || len(v.Highlights) > 5 || (i > 0 && (v.Nr == 0 || v.Upto < v.From || v.Date == "" || v.Upto+1 != f.Versionen[i-1].From)) {
			t.Fatalf("version %d (%d–%d): incomplete, or not next to the one before", v.Nr, v.From, v.Upto)
		}
		for _, h := range v.Highlights {
			if len([]rune(h)) > 110 {
				t.Fatalf("version %d: a highlight is one short sentence: %s", v.Nr, h)
			}
		}
	}
	pictures := map[string]bool{}
	for _, e := range f.Eintraege {
		if e.Beta == 0 || e.Date == "" || e.Title == "" || len(e.Points) == 0 {
			t.Fatalf("incomplete entry %+v", e)
		}
		for _, p := range e.Points {
			// what is new is shown: the picture is there, with a text for those who cannot see it
			if (p.Art == "neu" && p.Image == "") || (p.Image != "") != (p.Alt != "") || (p.Art != "" && p.Art != "neu") {
				t.Fatalf("entry %d, %s: art, bild and bildtext belong together", e.Beta, p.Title)
			}
			if (len(p.Steps) > 0 || p.Example != "") && p.Image == "" || len(p.Steps) == 1 || len(p.Steps) > 4 {
				t.Fatalf("entry %d, %s: 2 to 4 steps, and only beside a picture", e.Beta, p.Title)
			}
			if p.Image != "" {
				// one picture per feature, one feature per picture
				if pictures[p.Image] {
					t.Fatalf("entry %d: %s is shown twice", e.Beta, p.Image)
				}
				pictures[p.Image] = true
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
