package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// canto-4 is a name from opencode.json: the router's model behind it decides local or cloud, and
// the page offers it by its name.
func TestUebersetzungenModelNamesFromOpencode(t *testing.T) {
	e, f := uTestEnv(t)
	os.WriteFile(e.configFile(), []byte(`{"provider":{"llmrouter":{"models":{
		"canto-4":{"id":"qwen3.6-35b-a3b:16gb","name":"Canto 4 (Lokal)"},
		"rhapsody-4.1":{"id":"deepseek-v4","name":"Rhapsody 4.1"},
		"weg":{"id":"gibt-es-nicht"}}}}}`), 0o600)
	a := &appServer{base: e}
	view := a.uebersetzungenView(true)
	names := map[string]string{}
	for _, m := range view["models"].([]uModel) {
		names[m.ID] = m.Name
	}
	if names["canto-4"] != "Canto 4 (Lokal)" || names["qwen3.6-35b-a3b:16gb"] != "" || names["weg"] != "" {
		t.Fatalf("local: %+v", view["models"])
	}
	e.uSaveSettings(uSettings{Target: "de", TextModel: "canto-4"})
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en", Style: "formell"})
	if j.State != "done" || j.Model != "canto-4" || f.calls[len(f.calls)-1] != "qwen3.6-35b-a3b:16gb" {
		t.Fatalf("%+v %v", j, f.calls)
	}
	// rhapsody-4.1 is a cloud model: never for »Lokal« – the default (Apple) instead.
	e.uSaveSettings(uSettings{Target: "de", Model: "rhapsody-4.1"})
	if j = uRunJob(t, e, uRequest{Kind: "text", Text: "Hallo", To: "en", Style: "formell"}); j.State != "done" || j.Model != "apple-fm-system" {
		t.Fatalf("%+v", j)
	}
	// An entry whose router model is on the wrong side is not offered.
	os.MkdirAll(e.uSkillDir(), 0o755)
	os.WriteFile(filepath.Join(e.uSkillDir(), "modelle.json"), []byte(`{"lokal": [{"id": "apple", "name": "Apple", "modelle": {"uebersetzen": "apple-translate", "schreiben": "apple-fm-system"}},
		{"id": "rhapsody-4.1", "name": "falsch"}], "cloud": [{"id": "canto-4", "name": "falsch"}]}`), 0o600)
	if local, cloud := e.uChoices(); len(local) != 1 || len(cloud) != 0 {
		t.Fatalf("%+v %+v", local, cloud)
	}
	os.Remove(filepath.Join(e.uSkillDir(), "modelle.json"))
	m, err := e.uCloudModel(uSettings{CloudModel: "rhapsody-4.1"})
	if err != nil || m.target() != "deepseek-v4" || m.Local {
		t.Fatalf("%+v %v", m, err)
	}
	if m, _ = e.uCloudModel(uSettings{}); m.ID != "rhapsody-4.1" {
		t.Fatalf("default cloud model: %+v", m)
	}
}

// Numbers come back as in the original; a model that loses one gets a second try, then the job fails
// instead of handing out a wrong number. A text Apple's model refuses goes to Apple Translation.
func TestUebersetzungenNumbersAndRefusals(t *testing.T) {
	e, f := uTestEnv(t)
	j := uRunJob(t, e, uRequest{Kind: "text", Text: "Am 15.02.2027 sind EUR 12.345,67 fällig.", From: "de", To: "en"})
	if j.State != "done" || j.Result != "[en] Am 15.02.2027 sind EUR 12.345,67 fällig." {
		t.Fatalf("%+v", j)
	}
	if !strings.Contains(strings.Join(f.calls, ","), "apple-translate") {
		t.Fatal(f.calls)
	}
	// Apple Translation spells the placeholder its own way: the language model does it.
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "VERDREHT am 15.02.2027.", From: "de", To: "en"})
	if j.State != "done" || j.Result != "LLM: VERDREHT am 15.02.2027." {
		t.Fatalf("%+v", j)
	}
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "ZAHLWEG am 15.02.2027.", From: "de", To: "en", Style: "formell"})
	if j.State != "failed" || !strings.Contains(j.Error, "nicht unverändert") {
		t.Fatalf("%+v", j)
	}
	j = uRunJob(t, e, uRequest{Kind: "text", Text: "ANSCHRIFT Beispielallee 1, 20095 Hamburg", From: "de", To: "en", Style: "formell"})
	if j.State != "done" || !strings.HasPrefix(j.Result, "[en] ANSCHRIFT") || !strings.Contains(j.Result, "Beispielallee 1, 20095 Hamburg") {
		t.Fatalf("%+v", j)
	}
	// Only numbers and names: nothing goes to a model.
	n := len(f.calls)
	if j = uRunJob(t, e, uRequest{Kind: "text", Text: "15.02.2027 · KD-4711-0815", From: "de", To: "en"}); j.Result != "15.02.2027 · KD-4711-0815" || len(f.calls) != n {
		t.Fatalf("%+v %v", j, f.calls[n:])
	}
}

// Whisper on Windows is told the glossary's terms and the bank's words.
func TestWhisperHearsTheTerms(t *testing.T) {
	en := &uEngine{argv: []string{"py", "ue_sprache.py"}, model: "m", terms: uSpeechTerms(uSettings{Glossary: []uTerm{{Source: "Avalkredit", Target: "guarantee credit"}, {Source: "sollzins", Target: "x"}}})}
	args := strings.Join(en.args("datei", "a.wav", "de"), "|")
	if !strings.Contains(args, "|--begriffe|Avalkredit, sollzins, Kontokorrentkredit,") || strings.Contains(args, "Sollzins") {
		t.Fatal(args)
	}
	if strings.Contains(strings.Join(en.args("live", "", "en"), "|"), "--begriffe") {
		t.Fatal("German words for English speech")
	}
}
