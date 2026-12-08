package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// DeepL's extras on the local models: the language is recognised, a glossary term or an address
// moves the text to the language model with the term in its instruction, alternatives come as a list.
func TestUebersetzungenGlossaryAddressDetection(t *testing.T) {
	e, f := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Guten Tag", To: "en"})
	if j.From != "de" || !j.Detected || j.Model != "apple-translate" {
		t.Fatalf("%+v", j)
	}
	e.uSaveSettings(uSettings{Target: "de", Glossary: []uTerm{{Source: "Kreditakte", Target: "loan file", Lang: "en"}, {Source: "Akte", Target: "dossier", Lang: "fr"}}})
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Die Kreditakte liegt vor.", From: "de", To: "en"})
	last := f.systems[len(f.systems)-1]
	// The term goes as a placeholder and comes back as the glossary's translation.
	if j.Model != "apple-fm-system" || !strings.Contains(last, "[[G1]]") || j.Result != "LLM: Die loan file liegt vor." || strings.Contains(last, "dossier") {
		t.Fatalf("%+v\n%s", j, last)
	}
	// Without a term in the text Apple Translation stays.
	if j = uRunJob(t, e, uRequest{Kind: "text", Text: "Guten Tag", From: "de", To: "en"}); j.Model != "apple-translate" {
		t.Fatalf("%+v", j)
	}
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "Kommen Sie?", From: "de", To: "en", Formality: "du"})
	if j.Model != "apple-fm-system" || !strings.Contains(f.systems[len(f.systems)-1], "vertraut") {
		t.Fatalf("%+v", j)
	}
	if _, err := e.uNewJob(uRequest{Kind: "text", Text: "x", To: "en", Formality: "ihr"}); err == nil {
		t.Fatal("unknown address taken")
	}
	alts, err := e.uAlternatives(e.uLoadSettings(), uOpts{Kind: "verbessern"}, "Hallo", "Hallo Frau Huber")
	if err != nil || strings.Join(alts, "|") != "Guten Tag|Grüß Gott|Servus" {
		t.Fatalf("%v %v", alts, err)
	}
}

// While typing, the next state of the text replaces the one before; one started by hand stays.
func TestUebersetzungenLiveReplaces(t *testing.T) {
	e, _ := uTestEnv(t)
	a := &appServer{base: e, listeners: map[chan event]bool{}}
	start := func(r uRequest) uJob {
		raw, _ := json.Marshal(r)
		w := httptest.NewRecorder()
		a.uebersetzungenAction(w, "uebersetzungen/start", raw, "")
		var j uJob
		json.Unmarshal(w.Body.Bytes(), &j)
		for i := 0; i < 200; i++ {
			if x, ok := e.uFind(j.ID); ok && x.State != "running" {
				return x
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("not done: %s", w.Body.String())
		return j
	}
	one := start(uRequest{Kind: "text", Text: "Gu", To: "en", Live: true})
	two := start(uRequest{Kind: "text", Text: "Guten", To: "en", Live: true, Replace: one.ID})
	if _, ok := e.uFind(one.ID); ok {
		t.Fatal("first live state kept")
	}
	three := start(uRequest{Kind: "text", Text: "Guten Tag", To: "en", Replace: two.ID})
	four := start(uRequest{Kind: "text", Text: "Guten Abend", To: "en", Live: true, Replace: three.ID})
	if _, ok := e.uFind(three.ID); !ok || four.State != "done" {
		t.Fatal("a job started by hand was replaced")
	}
}
