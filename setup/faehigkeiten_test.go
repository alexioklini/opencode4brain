package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// capEnv: an env whose configuration folder and own folder lie in a temporary folder.
func capEnv(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	t.Setenv(ownConnectorsEnv, "")
	return &env{home: home, base: filepath.Join(home, "base"), configDirOverride: filepath.Join(home, "cfg"),
		out: io.Discard, log: io.Discard, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantErr(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || err.Error() != text {
		t.Fatalf("error %v, want %q", err, text)
	}
}

func skillByID(list []skillView, id string) *skillView {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func TestSkillsListAndOrigin(t *testing.T) {
	e := capEnv(t)
	skills := e.skillsDir()
	put(t, filepath.Join(skills, "office-files", "SKILL.md"), "---\nname: office-files\ndescription: Read and change PDF files\n---\n\n# Office\n\nText.\n")
	put(t, filepath.Join(skills, "office-files", ".opencode4brain-version"), "0.19.1\n/x/python-env\n")
	put(t, filepath.Join(skills, "llm-wiki", "SKILL.md"), "---\nname: llm-wiki\ndescription: \"Wissen: suchen\"\n---\nWiki.\n")
	put(t, filepath.Join(skills, "llm-wiki", ".opencode-wiki-version"), "2.0.0\n")
	put(t, filepath.Join(skills, "brain-agenten", "SKILL.md"),
		"---\nname: brain-agenten\ndescription: Own agents\n---\n"+skillMark+" 0.16.1 – wird von brain-setup geschrieben -->\n\n# Own specialised agents\n")
	put(t, filepath.Join(skills, "kredit", "SKILL.md"), "---\r\nname: kredit\r\ndescription: >\r\n  Eigene Prüfliste\r\n  für Voten\r\nlicense: MIT\r\n---\r\n\r\nPrüfe jedes Votum.\r\n")
	put(t, filepath.Join(skills, "ohne-kopf", "SKILL.md"), "Nur Text.\n")
	put(t, filepath.Join(skills, "leer", "notiz.txt"), "kein Skill")
	put(t, filepath.Join(skills, "datei.md"), "kein Ordner")

	list := e.skillsView(nil)
	if len(list) != 5 {
		t.Fatalf("%d skills: %+v", len(list), list)
	}
	for id, want := range map[string]skillView{
		"office-files":  {Name: "Office-Dateien", Description: "Word, Excel, PowerPoint, PDF lesen und ändern", Given: true, Version: "0.19.1", Mode: "always", Text: "# Office\n\nText."},
		"llm-wiki":      {Name: "Wissen", Description: "Sammlungen durchsuchen und ergänzen", Given: true, Version: "2.0.0", Mode: "always", Text: "Wiki."},
		"brain-agenten": {Name: "Agenten", Description: "Agenten anlegen und ändern", Given: true, Version: "0.16.1", Mode: "always", Text: "# Own specialised agents"},
		"kredit":        {Name: "kredit", Description: "Eigene Prüfliste für Voten", Mode: "ask", Dir: filepath.Join(skills, "kredit"), Text: "Prüfe jedes Votum."},
		"ohne-kopf":     {Name: "ohne-kopf", Mode: "ask", Dir: filepath.Join(skills, "ohne-kopf"), Text: "Nur Text."},
	} {
		got := skillByID(list, id)
		if got == nil {
			t.Fatalf("%s is missing", id)
		}
		want.ID = id
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", id, *got, want)
		}
	}
	// A skill of a plugin's name the user made himself is his own (no marker) and keeps its words.
	put(t, filepath.Join(skills, "make-it-click", "SKILL.md"), "---\nname: make-it-click\ndescription: mine\n---\nx\n")
	if s := skillByID(e.skillsView(nil), "make-it-click"); s == nil || s.Given || s.Mode != "ask" || s.Name != "make-it-click" || s.Description != "mine" {
		t.Errorf("own skill of a known name: %+v", s)
	}
}

func TestSkillFrontmatter(t *testing.T) {
	text := "---\nname: alt\ndescription: |\n  Zeile 1\n  Zeile 2\n\nlicense: MIT\n---\nText\n"
	head, body, ok := frontmatter(text)
	if !ok || body != "Text\n" || frontValue(head, "description") != "Zeile 1\nZeile 2" || frontValue(head, "license") != "MIT" {
		t.Fatalf("frontmatter: %q %q %v", head, body, ok)
	}
	out := setFront(setFront(text, "description", `Sagt: "ja" & <nein>`), "name", "neu")
	head, body, _ = frontmatter(out)
	if frontValue(head, "name") != "neu" || frontValue(head, "description") != `Sagt: "ja" & <nein>` || frontValue(head, "license") != "MIT" || body != "Text\n" {
		t.Errorf("setFront:\n%s", out)
	}
	if strings.Contains(out, "Zeile 1") || !strings.Contains(out, "\n\nlicense: MIT\n") {
		t.Errorf("the old value stays, or the blank line went:\n%s", out)
	}
	// No head yet: one is written, the text stays.
	head, body, ok = frontmatter(setFront("Nur Text.\n", "name", "x"))
	if !ok || frontValue(head, "name") != "x" || strings.TrimSpace(body) != "Nur Text." {
		t.Errorf("new head: %q %q", head, body)
	}
	if got := frontValue([]string{"name: 'it''s'\n"}, "name"); got != "it's" {
		t.Errorf("single quotes: %q", got)
	}
}

func TestLevelsReadWrite(t *testing.T) {
	e := capEnv(t)
	skills := e.skillsDir()
	put(t, filepath.Join(skills, "office-files", "SKILL.md"), "---\nname: office-files\ndescription: x\n---\n")
	put(t, filepath.Join(skills, "office-files", ".opencode4brain-version"), "0.19.1\n")
	put(t, filepath.Join(skills, "llm-wiki", "SKILL.md"), "---\nname: llm-wiki\ndescription: x\n---\n")
	put(t, filepath.Join(skills, "llm-wiki", ".opencode-wiki-version"), "2.0.0\n")
	put(t, filepath.Join(skills, "kredit", "SKILL.md"), "---\nname: kredit\ndescription: x\n---\n")
	// What a later version keeps in the file stays.
	put(t, e.capPath(), `{"skills": {"kredit": "always", "weg": "kaputt"}, "spaeter": {"x": 1}}`)

	if s := skillByID(e.skillsView(nil), "kredit"); s.Mode != "always" {
		t.Errorf("stored level: %+v", s)
	}
	if err := e.skillMode("office-files", "off", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.skillMode("kredit", "ask", nil); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.skillMode("kredit", "manchmal", nil), capFailed)
	wantErr(t, e.skillMode("fehlt", "off", nil), skillGone)
	wantErr(t, e.skillMode("../kredit", "off", nil), skillGone)
	var file map[string]json.RawMessage
	if err := json.Unmarshal([]byte(read(t, e.capPath())), &file); err != nil {
		t.Fatal(err)
	}
	var stored map[string]string
	json.Unmarshal(file["skills"], &stored)
	if stored["office-files"] != "off" || stored["kredit"] != "ask" || string(file["spaeter"]) != `{"x":1}` && !strings.Contains(string(file["spaeter"]), `"x": 1`) {
		t.Errorf("file: %s", read(t, e.capPath()))
	}
	if string(file["connectors"]) != "{}" {
		t.Errorf("connectors: %s", file["connectors"])
	}
	if left, _ := filepath.Glob(e.capPath() + ".*"); len(left) != 0 {
		t.Errorf("left beside the file: %v", left)
	}

	// The manifest gives defaults only: they hold until the user chooses; an old »fixed« is read
	// as a default.
	m := &manifest{}
	if err := json.Unmarshal([]byte(`{"schema": 1, "faehigkeiten": {"skills": {"office-files": {"mode": "always", "fixed": true},
		"llm-wiki": {"mode": "ask"}, "kredit": {"fixed": true}}, "own_connectors": true}}`), m); err != nil {
		t.Fatal(err)
	}
	p := m.Faehigkeiten
	if p == nil || !p.ownConnectors() {
		t.Fatalf("policy: %+v", p)
	}
	list := e.skillsView(p)
	if s := skillByID(list, "office-files"); s.Mode != "off" { // the user's »Aus« from above
		t.Errorf("the user's level under an old fixed: %+v", s)
	}
	if s := skillByID(list, "llm-wiki"); s.Mode != "ask" {
		t.Errorf("default of the manifest: %+v", s)
	}
	if s := skillByID(list, "kredit"); s.Mode != "ask" { // fixed without a level says nothing
		t.Errorf("fixed without mode: %+v", s)
	}
	if err := e.skillMode("office-files", "ask", p); err != nil {
		t.Fatal(err)
	}
	if s := skillByID(e.skillsView(p), "office-files"); s.Mode != "ask" {
		t.Errorf("the user's choice over an old fixed: %+v", s)
	}
	if err := e.skillMode("llm-wiki", "always", p); err != nil {
		t.Fatal(err)
	}
	if s := skillByID(e.skillsView(p), "llm-wiki"); s.Mode != "always" {
		t.Errorf("the user's choice over the default: %+v", s)
	}
	// Without the manifest nothing is fixed, and own connectors are not allowed.
	if (*capabilityPolicy)(nil).ownConnectors() || (&capabilityPolicy{}).ownConnectors() {
		t.Error("own connectors allowed without the manifest saying so")
	}
	// A broken file is no reason to fail.
	put(t, e.capPath(), "{kaputt")
	if s := skillByID(e.skillsView(nil), "kredit"); s.Mode != "ask" {
		t.Errorf("broken file: %+v", s)
	}
}

func TestSkillAddSaveRemove(t *testing.T) {
	e := capEnv(t)
	e.now = func() time.Time { return time.Date(2026, 12, 6, 10, 30, 0, 0, time.UTC) }
	src := filepath.Join(t.TempDir(), "Mein Skill")
	put(t, filepath.Join(src, "SKILL.md"), "---\nname: Kreditvotum prüfen\ndescription: Eigene Prüfliste für Voten\n---\n\nPrüfe jedes Votum.\n")
	put(t, filepath.Join(src, "scripts", "pruefen.py"), "print(1)\n")
	put(t, filepath.Join(src, ".opencode4brain-version"), "9.9.9\n") // never taken along
	put(t, filepath.Join(e.skillsDir(), "office-files", "SKILL.md"), "---\nname: office-files\ndescription: x\n---\n")
	put(t, filepath.Join(e.skillsDir(), "office-files", ".opencode4brain-version"), "0.19.1\n")

	name, err := e.skillAdd(src)
	if err != nil || name != "kreditvotum-pruefen" {
		t.Fatalf("add: %q %v", name, err)
	}
	dir := filepath.Join(e.skillsDir(), name)
	if read(t, filepath.Join(dir, "scripts", "pruefen.py")) != "print(1)\n" || exists(filepath.Join(dir, ".opencode4brain-version")) {
		t.Error("the copy is not what it should be")
	}
	s := skillByID(e.skillsView(nil), name)
	if s == nil || s.Given || s.Name != name || s.Description != "Eigene Prüfliste für Voten" || s.Mode != "ask" || s.Text != "Prüfe jedes Votum." {
		t.Fatalf("added: %+v", s)
	}
	if !strings.Contains(read(t, filepath.Join(src, "SKILL.md")), "name: Kreditvotum prüfen") {
		t.Error("the user's folder was changed")
	}
	_, err = e.skillAdd(src)
	wantErr(t, err, "Einen Skill mit diesem Namen gibt es schon.")
	_, err = e.skillAdd(t.TempDir())
	wantErr(t, err, "In diesem Ordner liegt kein Skill.")
	_, err = e.skillAdd(dir)
	wantErr(t, err, "Diesen Skill gibt es schon.")
	_, err = e.skillAdd("relativ")
	wantErr(t, err, "Bitte einen Ordner wählen.")
	// Without a name in the file the folder gives it.
	other := filepath.Join(t.TempDir(), "Protokoll Stil")
	put(t, filepath.Join(other, "SKILL.md"), "Schreibe Protokolle knapp.\n")
	if name, err := e.skillAdd(other); err != nil || name != "protokoll-stil" {
		t.Fatalf("add without head: %q %v", name, err)
	} else if s := skillByID(e.skillsView(nil), name); s.Name != name || s.Text != "Schreibe Protokolle knapp." {
		t.Errorf("added without head: %+v", s)
	}
	if left, _ := filepath.Glob(filepath.Join(e.skillsDir(), "*.tmp")); len(left) != 0 {
		t.Errorf("left: %v", left)
	}

	// Name and description.
	if err := e.skillMode(name, "always", nil); err != nil {
		t.Fatal(err)
	}
	text := "Voten prüfen: kurz"
	id, err := e.skillSave(name, "votum", &text)
	if err != nil || id != "votum" {
		t.Fatalf("save: %q %v", id, err)
	}
	s = skillByID(e.skillsView(nil), "votum")
	if s == nil || s.Name != "votum" || s.Description != text || s.Mode != "always" || exists(dir) {
		t.Fatalf("saved: %+v", s)
	}
	_, err = e.skillSave("votum", "Mit Leerzeichen", nil)
	wantErr(t, err, "Der Name darf nur Kleinbuchstaben, Ziffern und Bindestriche enthalten.")
	_, err = e.skillSave("votum", "protokoll-stil", nil)
	wantErr(t, err, "Einen Skill mit diesem Namen gibt es schon.")
	_, err = e.skillSave("office-files", "anders", nil)
	wantErr(t, err, "Vorgegebene Skills lassen sich nicht ändern.")
	if _, err := e.skillSave("votum", "votum", nil); err != nil { // nothing changed
		t.Fatal(err)
	}

	// Removing moves aside; what came centrally stays.
	wantErr(t, e.skillRemove("office-files"), "Vorgegebene Skills lassen sich nicht entfernen.")
	if err := e.skillRemove("votum"); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(e.configDir(), skillTrash, "votum-20261206-103000")
	if exists(filepath.Join(e.skillsDir(), "votum")) || !exists(filepath.Join(trash, "SKILL.md")) || !exists(filepath.Join(trash, "scripts", "pruefen.py")) {
		t.Error("not moved aside")
	}
	if skillByID(e.skillsView(nil), "votum") != nil || strings.Contains(read(t, e.capPath()), "votum") {
		t.Error("still listed, or its level stays")
	}
	wantErr(t, e.skillRemove("votum"), skillGone)
}

const capConfig = `{
  // Kommentar oben
  "$schema": "https://opencode.ai/config.json",
  "plugin": ["git+https://example.org/pii.git#v1"], // bleibt
  "mcp": {
    // alter Eintrag
    "alt": { "type": "local", "command": ["alt-dienst", "--mit leer"], "enabled": true, "timeout": 9000 },
    "timeout": { "startup": 1000 }
  },
  "model": "llmrouter/canto-4",
}
`

func connByID(t *testing.T, e *env, p *capabilityPolicy, states map[string]string, id string) *connectorView {
	t.Helper()
	list, err := e.connectorsView(p, states)
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// strictConfig: the file as plain JSON, as opencode reads it.
func strictConfig(t *testing.T, e *env) map[string]any {
	t.Helper()
	d, err := openDocument(read(t, e.configFile()))
	if err != nil {
		t.Fatalf("the file does not read: %v\n%s", err, read(t, e.configFile()))
	}
	var v map[string]any
	if err := json.Unmarshal(nodeJSON(d.text, d.root), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func server(t *testing.T, e *env, name string) map[string]any {
	t.Helper()
	mcp, _ := strictConfig(t, e)["mcp"].(map[string]any)
	servers, _ := mcp["servers"].(map[string]any)
	s, _ := servers[name].(map[string]any)
	return s
}

func TestConnectorsOwnNotAllowed(t *testing.T) {
	e := capEnv(t)
	put(t, e.configFile(), capConfig)
	f := connectorFields{Name: "Kalender", Address: "https://kalender.intern/verbinden", Auth: "none"}
	_, err := e.connectorAdd(f, nil)
	wantErr(t, err, connectorForbidden)
	_, err = e.connectorAdd(f, &capabilityPolicy{})
	wantErr(t, err, connectorForbidden)
	wantErr(t, e.connectorSave("alt", f, nil), connectorForbidden)
	wantErr(t, e.connectorRemove("alt", nil), connectorForbidden)
	wantErr(t, e.connectorKey("alt", "geheim", nil), connectorForbidden)
	if read(t, e.configFile()) != capConfig {
		t.Error("the file was changed")
	}
	if copies, _ := filepath.Glob(e.configFile() + connectorBackup + "*"); len(copies) != 0 {
		t.Errorf("copies without a change: %v", copies)
	}
	// What is there is shown, as the user's own, but not to be changed; its level is his.
	c := connByID(t, e, nil, nil, "alt")
	if c == nil || c.Given || c.Editable || !c.Local || c.Address != `alt-dienst "--mit leer"` || c.Mode != "ask" || c.Auth != "none" || c.State != "" {
		t.Fatalf("listed: %+v", c)
	}
	if err := e.connectorMode("alt", "off", nil); err != nil {
		t.Fatal(err)
	}
	// The manifest allows it.
	if name, err := e.connectorAdd(f, &capabilityPolicy{OwnConnectors: true}); err != nil || name != "kalender" {
		t.Fatalf("allowed by the manifest: %q %v", name, err)
	}
}

func TestConnectorsAddChangeRemove(t *testing.T) {
	e := capEnv(t)
	t.Setenv(ownConnectorsEnv, "1")
	put(t, e.configFile(), capConfig)
	kept := func(what string) {
		t.Helper()
		text := read(t, e.configFile())
		for _, part := range []string{"// Kommentar oben", `"plugin": ["git+https://example.org/pii.git#v1"], // bleibt`, "// alter Eintrag",
			`"timeout": { "startup": 1000 }`, `"model": "llmrouter/canto-4",`, `"$schema": "https://opencode.ai/config.json"`} {
			if !strings.Contains(text, part) {
				t.Fatalf("%s: %q went:\n%s", what, part, text)
			}
		}
		if strings.Index(text, `"$schema"`) > strings.Index(text, `"plugin"`) || strings.Index(text, `"mcp"`) > strings.Index(text, `"model"`) {
			t.Fatalf("%s: the order changed:\n%s", what, text)
		}
		strictConfig(t, e)
	}

	// Adding: an address in the net with a key.
	name, err := e.connectorAdd(connectorFields{Name: " Kalender ", Description: "Termine lesen", Address: "https://kalender.intern/verbinden", Auth: "key"}, nil)
	if err != nil || name != "kalender" {
		t.Fatalf("add: %q %v", name, err)
	}
	kept("add")
	s := server(t, e, "kalender")
	headers, _ := s["headers"].(map[string]any)
	if s["type"] != "remote" || s["url"] != "https://kalender.intern/verbinden" || headers["Authorization"] != "Bearer {file:konnektor-kalender.key}" || s["oauth"] != false || len(s) != 4 {
		t.Fatalf("entry: %v", s)
	}
	if copies, _ := filepath.Glob(e.configFile() + connectorBackup + "*"); len(copies) != 1 || read(t, copies[0]) != capConfig {
		t.Errorf("the copy before the change: %v", copies)
	}
	c := connByID(t, e, nil, map[string]string{"kalender": "needs_auth", "alt": "failed"}, "kalender")
	if c == nil || c.Name != "Kalender" || c.Description != "Termine lesen" || c.Given || !c.Editable || c.Local || c.Auth != "key" || c.HasKey || c.Mode != "ask" || c.State != "login" {
		t.Fatalf("view: %+v", c)
	}
	if a := connByID(t, e, nil, map[string]string{"kalender": "connected", "alt": "failed"}, "alt"); a.State != "err" || a.Name != "alt" {
		t.Errorf("state of the other: %+v", a)
	}

	// The key: a file of its own, never in opencode.json.
	wantErr(t, e.connectorKey("kalender", "  ", nil), "Bitte einen Schlüssel eingeben.")
	wantErr(t, e.connectorKey("alt", "geheim", nil), "Für diesen Konnektor ist kein Schlüssel vorgesehen.")
	wantErr(t, e.connectorKey("fehlt", "geheim", nil), connectorGone)
	if err := e.connectorKey("kalender", " sk-geheim-123 ", nil); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(e.configDir(), "konnektor-kalender.key")
	if read(t, keyFile) != "sk-geheim-123\n" {
		t.Errorf("key file: %q", read(t, keyFile))
	}
	if info, _ := os.Stat(keyFile); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode of the key file: %v", info.Mode())
	}
	for _, f := range []string{e.configFile(), e.capPath()} {
		if strings.Contains(read(t, f), "sk-geheim") {
			t.Errorf("the key stands in %s", f)
		}
	}
	if c := connByID(t, e, nil, map[string]string{"kalender": "connected"}, "kalender"); !c.HasKey || c.State != "ok" {
		t.Errorf("with key: %+v", c)
	}
	// A second one of the same name gets its own.
	if name, err := e.connectorAdd(connectorFields{Name: "Kalender", Address: "https://k2.intern/x", Auth: "login"}, nil); err != nil || name != "kalender-2" {
		t.Fatalf("second: %q %v", name, err)
	} else if s := server(t, e, name); len(s) != 2 || s["url"] != "https://k2.intern/x" {
		t.Errorf("sign-in with the browser writes nothing more: %v", s)
	} else if c := connByID(t, e, nil, nil, name); c.Auth != "login" {
		t.Errorf("auth: %+v", c)
	}

	// The level: »Aus« switches the entry off, every other level on.
	if err := e.connectorMode("kalender", "off", nil); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "kalender"); s["disabled"] != true {
		t.Errorf("off: %v", s)
	}
	if c := connByID(t, e, nil, map[string]string{"kalender": "connected"}, "kalender"); c.Mode != "off" || c.State != "off" {
		t.Errorf("off: %+v", c)
	}
	if err := e.connectorMode("kalender", "always", nil); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "kalender"); s["disabled"] != false {
		t.Errorf("on again: %v", s)
	}
	if c := connByID(t, e, nil, nil, "kalender"); c.Mode != "always" {
		t.Errorf("always: %+v", c)
	}
	// The older form keeps its place and its own switch.
	if err := e.connectorMode("alt", "off", nil); err != nil {
		t.Fatal(err)
	}
	mcp := strictConfig(t, e)["mcp"].(map[string]any)
	if alt := mcp["alt"].(map[string]any); alt["enabled"] != false || alt["timeout"] != float64(9000) || alt["disabled"] != nil {
		t.Errorf("older form off: %v", alt)
	}
	if c := connByID(t, e, nil, nil, "alt"); c.Mode != "off" {
		t.Errorf("older form: %+v", c)
	}
	if err := e.connectorMode("alt", "ask", nil); err != nil {
		t.Fatal(err)
	}
	if alt := strictConfig(t, e)["mcp"].(map[string]any)["alt"].(map[string]any); alt["enabled"] != true {
		t.Errorf("older form on: %v", alt)
	}
	wantErr(t, e.connectorMode("fehlt", "off", nil), connectorGone)
	kept("mode")

	// Changing: now a program on this device with a key, then without; what else stood in the
	// entry stays – but for codemode: false, with which every switch in a chat would cost the cache.
	text := strings.Replace(read(t, e.configFile()), `"type": "remote",`, `"type": "remote", // die Art`+"\n      \"codemode\": false,", 1)
	put(t, e.configFile(), text)
	err = e.connectorSave("kalender", connectorFields{Name: "Notizen", Local: true, Address: `notizen-dienst --ordner "Meine Notizen"`, Auth: "key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	kept("save")
	s = server(t, e, "kalender")
	env, _ := s["environment"].(map[string]any)
	if s["type"] != "local" || len(s["command"].([]any)) != 3 || s["command"].([]any)[2] != "Meine Notizen" || env["API_KEY"] != "{file:konnektor-kalender.key}" ||
		s["url"] != nil || s["headers"] != nil || s["oauth"] != nil || s["codemode"] != nil || s["disabled"] != false {
		t.Fatalf("as a program: %v", s)
	}
	if !strings.Contains(read(t, e.configFile()), "// die Art") || !exists(keyFile) {
		t.Error("a comment inside the entry went, or the key did")
	}
	c = connByID(t, e, nil, nil, "kalender")
	if c.Name != "Notizen" || !c.Local || c.Address != `notizen-dienst --ordner "Meine Notizen"` || c.Auth != "key" || !c.HasKey || c.Mode != "always" {
		t.Fatalf("view of the program: %+v", c)
	}
	if err := e.connectorSave("kalender", connectorFields{Name: "Notizen", Local: true, Address: "notizen-dienst", Auth: "login"}, nil); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "kalender"); s["environment"] != nil || len(s["command"].([]any)) != 1 || exists(keyFile) {
		t.Errorf("without key: %v", s)
	}
	if c := connByID(t, e, nil, nil, "kalender"); c.Auth != "none" {
		t.Errorf("a program has no sign-in with the browser: %+v", c)
	}
	// And back to an address without sign-in.
	if err := e.connectorSave("kalender", connectorFields{Name: "Notizen", Address: "http://localhost:8080/x", Auth: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	if s := server(t, e, "kalender"); s["type"] != "remote" || s["command"] != nil || s["oauth"] != false || s["url"] != "http://localhost:8080/x" {
		t.Errorf("back: %v", s)
	}
	wantErr(t, e.connectorSave("kalender", connectorFields{Name: "", Address: "https://x.y", Auth: "none"}, nil), "Bitte einen Namen eingeben.")
	wantErr(t, e.connectorSave("kalender", connectorFields{Name: "x", Address: "kalender.intern", Auth: "none"}, nil), "Bitte eine Adresse eingeben, die mit https:// beginnt.")
	wantErr(t, e.connectorSave("kalender", connectorFields{Name: "x", Local: true, Address: "  ", Auth: "none"}, nil), "Bitte ein Programm eingeben.")
	wantErr(t, e.connectorSave("fehlt", connectorFields{Name: "x", Address: "https://x.y", Auth: "none"}, nil), connectorGone)

	// What comes centrally: only its level, which the manifest suggests and the user changes.
	p := &capabilityPolicy{Connectors: map[string]capabilityRule{"alt": {Mode: "always"}, "kalender-2": {}}}
	if c := connByID(t, e, p, nil, "alt"); !c.Given || c.Mode != "ask" || c.Editable { // the user's level from above
		t.Errorf("given with a default: %+v", c)
	}
	if err := e.connectorMode("alt", "off", p); err != nil {
		t.Fatal(err)
	}
	if c := connByID(t, e, p, nil, "alt"); c.Mode != "off" {
		t.Errorf("the user's »Aus« over the default: %+v", c)
	}
	if err := e.connectorMode("alt", "always", p); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.connectorSave("kalender-2", connectorFields{Name: "x", Address: "https://x.y", Auth: "none"}, p), "Vorgegebene Konnektoren lassen sich nicht ändern.")
	wantErr(t, e.connectorRemove("kalender-2", p), "Vorgegebene Konnektoren lassen sich nicht ändern.")
	if c := connByID(t, e, p, nil, "kalender-2"); !c.Given || c.Mode != "ask" { // a connector without a level is »Auf Anfrage«
		t.Errorf("given, level free: %+v", c)
	}
	if err := e.connectorMode("kalender-2", "ask", p); err != nil {
		t.Fatal(err)
	}

	// Removing.
	if err := e.connectorRemove("kalender", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.connectorRemove("kalender-2", nil); err != nil {
		t.Fatal(err)
	}
	kept("remove")
	if server(t, e, "kalender") != nil || server(t, e, "kalender-2") != nil || strings.Contains(read(t, e.capPath()), "Notizen") {
		t.Errorf("still there:\n%s\n%s", read(t, e.configFile()), read(t, e.capPath()))
	}
	if list, _ := e.connectorsView(nil, nil); len(list) != 1 || list[0].ID != "alt" {
		t.Errorf("left: %+v", list)
	}
	if err := e.connectorRemove("alt", nil); err != nil {
		t.Fatal(err)
	}
	if text := read(t, e.configFile()); strings.Contains(text, "alt-dienst") || !strings.Contains(text, `"timeout": { "startup": 1000 }`) {
		t.Errorf("the older form:\n%s", text)
	}
	kept("remove the older one")
	if copies, _ := filepath.Glob(e.configFile() + connectorBackup + "*"); len(copies) != keepBackups {
		t.Errorf("%d copies kept", len(copies))
	}
	if exists(filepath.Join(e.base, "lock")) {
		t.Error("the lock stays")
	}
}

func TestConnectorsConfigEdges(t *testing.T) {
	e := capEnv(t)
	t.Setenv(ownConnectorsEnv, "1")
	f := connectorFields{Name: "Tickets & Aufträge", Address: "https://tickets.intern/verbinden", Auth: "none"}
	// No file yet: nothing listed; adding writes one.
	if list, err := e.connectorsView(nil, nil); err != nil || len(list) != 0 {
		t.Fatalf("no file: %v %v", list, err)
	}
	name, err := e.connectorAdd(f, nil)
	if err != nil || name != "tickets-auftraege" {
		t.Fatalf("add: %q %v", name, err)
	}
	if s := server(t, e, name); s["oauth"] != false || s["type"] != "remote" {
		t.Errorf("entry: %v", s)
	}
	// A file that does not read is left alone.
	put(t, e.configFile(), "{ \"mcp\": { kaputt")
	_, err = e.connectorAdd(f, nil)
	wantErr(t, err, "Die Einstellungen sind gerade nicht lesbar.")
	if _, err := e.connectorsView(nil, nil); err == nil {
		t.Error("a broken file lists")
	}
	if read(t, e.configFile()) != "{ \"mcp\": { kaputt" {
		t.Error("the broken file was changed")
	}
	// Another run holds the lock.
	put(t, e.configFile(), "{}\n")
	unlock, err := e.lock()
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.connectorAdd(f, nil)
	wantErr(t, err, "Gerade läuft eine Aktualisierung. Bitte gleich noch einmal versuchen.")
	unlock()
	// opencode.jsonc, the current form beside the older one, »servers« as a name of the older form.
	os.Remove(e.configFile())
	put(t, filepath.Join(e.configDir(), "opencode.jsonc"), `{"mcp": {"servers": {"type": "remote", "url": "https://alt.intern"}, "nur-schalter": {"enabled": false},
		"doppelt": {"type": "remote", "url": "https://alt.intern/d"}}}`)
	if list, _ := e.connectorsView(nil, nil); len(list) != 2 {
		t.Fatalf("older form named servers: %+v", list)
	}
	_, err = e.connectorAdd(f, nil)
	wantErr(t, err, capFailed) // mcp.servers is taken by a server of that name
	put(t, filepath.Join(e.configDir(), "opencode.jsonc"), `{"mcp": {"doppelt": {"type": "remote", "url": "https://alt.intern/d"},
		"servers": {"doppelt": {"type": "local", "command": ["neu"], "disabled": true}}}}`)
	list, _ := e.connectorsView(nil, nil)
	if len(list) != 1 || !list[0].Local || list[0].Mode != "off" {
		t.Fatalf("the current form wins: %+v", list)
	}
	if err := e.connectorRemove("doppelt", nil); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.connectorsView(nil, nil); len(list) != 0 {
		t.Errorf("both forms go: %s", read(t, e.configFile()))
	}
}

func TestCommandParts(t *testing.T) {
	for line, want := range map[string][]string{
		`notizen-dienst`:                     {"notizen-dienst"},
		`  a   b  `:                          {"a", "b"},
		`"C:\Program Files\x.exe" --o 'a b'`: {`C:\Program Files\x.exe`, "--o", "a b"},
		`x ""`:                               {"x", ""},
		``:                                   nil,
	} {
		got := splitCommand(line)
		if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
			t.Errorf("splitCommand(%q) = %q", line, got)
		}
		if again := splitCommand(joinCommand(got)); strings.Join(again, "|") != strings.Join(got, "|") || len(again) != len(got) {
			t.Errorf("joinCommand(%q) = %q", got, joinCommand(got))
		}
	}
}

func TestDocumentRemove(t *testing.T) {
	for _, c := range []struct{ text, path, want string }{
		{`{"a": 1, "b": 2, "c": 3}`, "a", `{"b": 2, "c": 3}`},
		{`{"a": 1, "b": 2, "c": 3}`, "b", `{"a": 1, "c": 3}`},
		{`{"a": 1, "b": 2, "c": 3}`, "c", `{"a": 1, "b": 2}`},
		{`{"a": 1}`, "a", `{}`},
		{"{\n  \"a\": 1, // eins\n  \"b\": {\"x\": [1, 2]},\n}", "b", "{\n  \"a\": 1, // eins\n}"},
		{"{\n  // oben\n  \"a\": 1,\n  \"b\": 2\n}", "b", "{\n  // oben\n  \"a\": 1\n}"},
		{`{"o": {"a": 1, "b": 2}}`, "o/b", `{"o": {"a": 1}}`},
		{`{"a": 1, "a": 2, "b": 3}`, "a", `{"b": 3}`},
		{`{"a": 1}`, "fehlt", `{"a": 1}`},
		{`{"a": 1}`, "a/b", `{"a": 1}`},
	} {
		d, err := openDocument(c.text)
		if err != nil {
			t.Fatal(err)
		}
		found, err := d.remove(strings.Split(c.path, "/"))
		if err != nil || d.text != c.want || found != (c.text != c.want) {
			t.Errorf("remove %s from %s: %q %v %v", c.path, c.text, d.text, found, err)
		}
	}
}

func TestCapRoutes(t *testing.T) {
	e := capEnv(t)
	t.Setenv(ownConnectorsEnv, "1")
	put(t, e.configFile(), capConfig)
	put(t, filepath.Join(e.skillsDir(), "kredit", "SKILL.md"), "---\nname: kredit\ndescription: x\n---\nText\n")
	asked := 0
	before := connectorStates
	connectorStates = func(*env) map[string]string { asked++; return map[string]string{"alt": "connected"} }
	defer func() { connectorStates = before }()
	a := &appServer{base: e, listeners: map[chan event]bool{}}
	events := make(chan event, 16)
	a.listeners[events] = true
	told := func() int {
		n := 0
		for {
			select {
			case ev := <-events:
				if ev.Kind == "faehigkeiten" {
					n++
				}
			default:
				return n
			}
		}
	}
	call := func(path, body string) (map[string]any, error) {
		res, err := a.capAction(path, json.RawMessage(body))
		if err != nil {
			return nil, err
		}
		return res.(map[string]any), nil
	}

	if view := a.skillsView()["skills"].([]skillView); len(view) != 1 || view[0].Mode != "ask" {
		t.Fatalf("skills: %+v", view)
	}
	if _, err := call("skills/mode", `{"id": "kredit", "mode": "always"}`); err != nil || told() != 1 {
		t.Fatalf("mode: %v", err)
	}
	desc := `{"id": "kredit", "name": "kredit", "description": "Neue Beschreibung"}`
	if res, err := call("skills/save", desc); err != nil || res["id"] != "kredit" || told() != 1 {
		t.Fatalf("save: %v %v", res, err)
	}
	if view := a.skillsView()["skills"].([]skillView); view[0].Mode != "always" || view[0].Description != "Neue Beschreibung" {
		t.Errorf("skills after: %+v", view)
	}
	if _, err := call("skills/mode", `{"id": "fehlt", "mode": "off"}`); err == nil || told() != 0 {
		t.Errorf("a failure tells nobody: %v", err)
	}

	view, err := a.connectorsView()
	if err != nil || view["may_add"] != true || asked != 1 {
		t.Fatalf("connectors: %v %v", view, err)
	}
	if list := view["connectors"].([]connectorView); len(list) != 1 || list[0].State != "ok" {
		t.Fatalf("connectors: %+v", list)
	}
	res, err := call("connectors/add", `{"title": "Kalender", "description": "Termine", "local": false, "address": "https://kalender.intern/x", "auth": "key"}`)
	if err != nil || res["id"] != "kalender" || told() != 1 {
		t.Fatalf("add: %v %v", res, err)
	}
	if _, err := call("connectors/key", `{"id": "kalender", "key": "geheim"}`); err != nil || told() != 1 {
		t.Fatalf("key: %v", err)
	}
	if _, err := call("connectors/save", `{"id": "kalender", "title": "Termine", "description": "", "address": "https://kalender.intern/y", "auth": "none"}`); err != nil {
		t.Fatalf("save: %v", err)
	}
	if c := connByID(t, e, nil, nil, "kalender"); c.Name != "Termine" || c.Description != "" || c.Address != "https://kalender.intern/y" || c.Auth != "none" {
		t.Errorf("saved: %+v", c)
	}
	if _, err := call("connectors/mode", `{"id": "kalender", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
	told()
	if _, err := call("connectors/remove", `{"id": "kalender"}`); err != nil || told() != 1 {
		t.Fatalf("remove: %v", err)
	}
	if _, err := call("connectors/unbekannt", `{}`); err == nil {
		t.Error("unknown route")
	}
	// Without the permission the window is told so, and »Neu« is not offered.
	t.Setenv(ownConnectorsEnv, "")
	if view, _ := a.connectorsView(); view["may_add"] != false {
		t.Errorf("may_add: %v", view["may_add"])
	}
	_, err = call("connectors/add", `{"title": "Kalender", "address": "https://kalender.intern/x", "auth": "none"}`)
	wantErr(t, err, connectorForbidden)
	// The manifest the app holds decides.
	a.status = &deviceStatus{manifest: &manifest{Faehigkeiten: &capabilityPolicy{OwnConnectors: true,
		Skills: map[string]capabilityRule{"kredit": {Mode: "off"}}}}}
	if view, _ := a.connectorsView(); view["may_add"] != true {
		t.Errorf("may_add with the manifest: %v", view["may_add"])
	}
	if view := a.skillsView()["skills"].([]skillView); view[0].Mode != "always" {
		t.Errorf("the user's level gave way to the manifest: %+v", view)
	}
	if _, err = call("skills/mode", `{"id": "kredit", "mode": "off"}`); err != nil {
		t.Fatal(err)
	}
}
