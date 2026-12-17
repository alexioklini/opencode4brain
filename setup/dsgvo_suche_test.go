package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDsgvoFoldAndCount(t *testing.T) {
	terms := dsgvoTerms([]string{"Jürgen Müller", "AT61 1904 3002 3457 3201", "ab"})
	if len(terms) != 2 {
		t.Fatalf("terms: %+v", terms)
	}
	text := "Brief an JUERGEN   mueller wegen IBAN AT 611904300234573201 und Jürgen Müller"
	hits := hitsIn(terms, text)
	if hits[0] != 2 || hits[1] != 1 {
		t.Fatalf("hits: %v", hits)
	}
	got := snippets(terms, text, 3)
	if len(got) == 0 || !strings.Contains(got[0], "[Begriff 1]") || strings.Contains(strings.ToLower(got[0]), "mueller") {
		t.Fatalf("snippets: %q", got)
	}
}

func TestDsgvoReadText(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bild.png")
	os.WriteFile(bin, []byte{0x89, 'P', 'N', 'G', 0, 0, 1}, 0o644)
	if _, ok := readText(bin); ok {
		t.Error("binary read as text")
	}
	txt := filepath.Join(dir, "notiz")
	os.WriteFile(txt, []byte("Frau Muster"), 0o644)
	if s, ok := readText(txt); !ok || s != "Frau Muster" {
		t.Errorf("text: %q %v", s, ok)
	}
}

// Search, delete and close on a device: the chat with »Hallo«, a work file, a result, an own
// document in the chat's folder (reported only) and an entry of the wastebasket.
func TestDsgvoSearchDeleteClose(t *testing.T) {
	w := newDeleteWorld(t)
	e := w.srv.base
	// the world lists ses_alt and ses_offen; give ses_alt a folder with files
	work, made, _, own := w.files(t)
	made = filepath.Join(filepath.Dir(made), "Brief.txt") // a plain text: the stand-in's .docx is no zip
	os.WriteFile(made, []byte("Brief an Frau Muster"), 0o644)
	// ses_alt (listed by the stand-in) made the result and owns a work folder
	work = filepath.Join(w.chatDir, ".opencode", "work", "ses_alt")
	os.MkdirAll(work, 0o755)
	note, _ := json.Marshal(map[string]any{"chat": "ses_alt", "arbeit": filepath.ToSlash(work),
		"ergebnisse": []any{map[string]any{"pfad": filepath.ToSlash(made)}}})
	if err := os.WriteFile(filepath.Join(e.chatFilesDir(), "ses_alt.json"), note, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := e.readChatFiles("ses_alt"); len(got.Results) != 1 {
		t.Fatalf("note: %+v", got)
	}
	os.WriteFile(filepath.Join(work, "auszug.txt"), []byte("Frau Muster"), 0o644)
	os.WriteFile(own, []byte("Notiz zu Frau Muster"), 0o644)
	entry := filepath.Join(e.binDir(), "2026-12-17", "1000-1")
	os.MkdirAll(entry, 0o700)
	os.WriteFile(filepath.Join(entry, "chat.json"), []byte(`{"text":"Frau Muster"}`), 0o600)

	load, _ := json.Marshal(map[string]any{"anfrage": 7, "begriffe": []string{"Frau Muster", "Hallo"}})
	r, err := e.jobDsgvoSearch(load)
	if err != nil || !r.Done {
		t.Fatalf("search: %v %+v", err, r)
	}
	res := r.Result.(dsgvoSearchResult)
	kinds := map[string]dsgvoFind{}
	for _, f := range res.Finds {
		kinds[f.Kind] = f
		if strings.Contains(f.Place, "ses_") {
			t.Errorf("an id in the report: %+v", f)
		}
	}
	if kinds["chat"].Hits["Hallo"] == 0 || kinds["papierkorb"].Hits["Frau Muster"] != 1 ||
		kinds["ergebnis"].Hits["Frau Muster"] != 1 || kinds["arbeitsdatei"].Hits["Frau Muster"] != 1 {
		t.Errorf("finds: %+v", res.Finds)
	}
	if !exists(e.dsgvoFile(7)) {
		t.Fatal("no list kept")
	}
	if data, _ := os.ReadFile(e.dsgvoFile(7)); strings.Contains(string(data), "Muster") {
		t.Error("the terms are on disk")
	}
	// delete everything found
	var nrs []int
	for _, f := range res.Finds {
		nrs = append(nrs, f.Nr)
	}
	del, _ := json.Marshal(map[string]any{"anfrage": 7, "funde": nrs, "begriffe": []string{"Frau Muster", "Hallo"}})
	d, err := e.jobDsgvoDelete(del)
	if err != nil || !d.Done {
		t.Fatalf("delete: %v %+v", err, d)
	}
	states := d.Result.(dsgvoDeleteResult).Finds
	for _, f := range res.Finds {
		want := "geloescht"
		if !f.Deletable {
			want = "nur-von-hand"
		}
		if f.Kind == "chat" {
			continue // the stand-in for opencode keeps its chats
		}
		if got := states[itoa(f.Nr)]; got != want {
			t.Errorf("%s %s: %s, want %s", f.Kind, f.Place, got, want)
		}
	}
	if exists(entry) || !exists(own) || exists(made) {
		t.Errorf("wastebasket entry %v, own document %v", exists(entry), exists(own))
	}
	c, _ := json.Marshal(map[string]any{"anfrage": 7})
	if _, err := e.jobDsgvoClose(c); err != nil || exists(e.dsgvoFile(7)) {
		t.Fatalf("close: %v", err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
