package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSkillAccessIsKeptOutsideTheSkillAndNeverShown(t *testing.T) {
	e := capEnv(t)
	dir := filepath.Join(e.skillsDir(), "tambas")
	put(t, filepath.Join(dir, "SKILL.md"), "---\nname: tambas\ndescription: Kernbank\n---\n\nText\n")
	put(t, filepath.Join(dir, ".opencode4brain-version"), "0.22.0\n")
	put(t, filepath.Join(dir, accessSpecFile), `{"fields": [
		{"key": "TAMBAS_HOST", "label": "Server"},
		{"key": "TAMBAS_PORT", "label": "Port", "kind": "number", "default": "1433"},
		{"key": "TAMBAS_USE_WINDOWS_AUTH", "label": "Windows-Anmeldung", "kind": "bool"},
		{"key": "TAMBAS_PASSWORD", "label": "Passwort", "kind": "secret"},
		{"key": "bad key", "label": "x"}, {"key": "TAMBAS_X", "kind": "weird"}]}`)
	list := e.skillsView(nil)
	s := skillByID(list, "tambas")
	if s == nil || len(s.Access) != 4 || s.Access[0].Set || s.Access[1].Default != "1433" {
		t.Fatalf("view %+v", s)
	}
	if err := e.skillAccess("tambas", map[string]string{"TAMBAS_HOST": " sql01 ", "TAMBAS_PORT": "1433",
		"TAMBAS_USE_WINDOWS_AUTH": "true", "TAMBAS_PASSWORD": "geheim"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.configDir(), "skill-zugang", "tambas.env")
	text := read(t, path)
	for _, want := range []string{"TAMBAS_HOST=sql01\n", "TAMBAS_PORT=1433\n", "TAMBAS_USE_WINDOWS_AUTH=1\n", "TAMBAS_PASSWORD=geheim\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("file %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tambas.env")); err == nil {
		t.Fatal("written into the skill's folder")
	}
	// the window learns the values, a secret only as set
	s = skillByID(e.skillsView(nil), "tambas")
	if s.Access[0].Value != "sql01" || !s.Access[3].Set || s.Access[3].Value != "" {
		t.Fatalf("view %+v", s.Access)
	}
	// an empty secret keeps the stored one; a field the skill does not name is refused
	if err := e.skillAccess("tambas", map[string]string{"TAMBAS_HOST": "sql02", "TAMBAS_PASSWORD": ""}); err != nil {
		t.Fatal(err)
	}
	if text := read(t, path); !strings.Contains(text, "TAMBAS_PASSWORD=geheim") || !strings.Contains(text, "TAMBAS_HOST=sql02") {
		t.Fatalf("%q", text)
	}
	wantErr(t, e.skillAccess("tambas", map[string]string{"TAMBAS_OTHER": "x"}), "Unbekanntes Feld: TAMBAS_OTHER")
	wantErr(t, e.skillAccess("tambas", map[string]string{"TAMBAS_HOST": "a\nTAMBAS_PASSWORD=x"}), "Ungültiger Wert für Server.")
	wantErr(t, e.skillAccess("tambas", map[string]string{"TAMBAS_PORT": "14x"}), "Port: bitte eine Zahl eingeben.")
	// a skill without fields has nothing to store
	put(t, filepath.Join(e.skillsDir(), "plain", "SKILL.md"), "---\nname: plain\ndescription: x\n---\n")
	wantErr(t, e.skillAccess("plain", map[string]string{}), "Dieser Skill braucht keine Zugangsdaten.")
	if s := skillByID(e.skillsView(nil), "plain"); s == nil || s.Access != nil {
		t.Fatalf("%+v", s)
	}
}

func TestConnectorAccessFilesExistAndKeepSecrets(t *testing.T) {
	e := capEnv(t)
	p := &capabilityPolicy{Connectors: map[string]capabilityRule{"sap": {Mode: "ask", Name: "SAP", Fields: []accessField{
		{Key: "SAP_USER", Label: "Benutzer"}, {Key: "SAP_PASSWORD", Label: "Passwort", Kind: "secret"},
		{Key: "SAP_CLIENT", Label: "Mandant", Kind: "number", Default: "100"}}}}}
	if err := e.ensureConnectorAccess(p); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.configDir(), "konnektor-zugang", "sap")
	for key, want := range map[string]string{"SAP_USER": "\n", "SAP_PASSWORD": "\n", "SAP_CLIENT": "100\n"} {
		if got := read(t, filepath.Join(dir, key)); got != want {
			t.Fatalf("%s: %q", key, got)
		}
	}
	if err := e.connectorAccess("sap", map[string]string{"SAP_USER": "max", "SAP_PASSWORD": "pw"}, p); err != nil {
		t.Fatal(err)
	}
	// a second run keeps what the user entered
	if err := e.ensureConnectorAccess(p); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "SAP_USER")) != "max\n" || read(t, filepath.Join(dir, "SAP_PASSWORD")) != "pw\n" {
		t.Fatal("overwritten")
	}
	if err := e.connectorAccess("sap", map[string]string{"SAP_PASSWORD": ""}, p); err != nil || read(t, filepath.Join(dir, "SAP_PASSWORD")) != "pw\n" {
		t.Fatalf("secret not kept: %v", err)
	}
	view := e.connectorAccessView("sap", p)
	if len(view) != 3 || view[0].Value != "max" || !view[1].Set || view[1].Value != "" || view[2].Value != "100" {
		t.Fatalf("%+v", view)
	}
	wantErr(t, e.connectorAccess("andere", nil, p), "Dieser Konnektor braucht keine Zugangsdaten.")
	wantErr(t, e.connectorAccess("../x", nil, p), connectorGone)
}

func TestWriteAtomicManyAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain-faehigkeiten.json")
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		go func(i int) { errs <- writeAtomic(path, []byte(strings.Repeat("x", 1000+i)), 0o600) }(i)
	}
	for i := 0; i < 20; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err) // one shared temporary file made the others fail (beta 107, win-test)
		}
	}
	if n := len(read(t, path)); n < 1000 || n > 1019 {
		t.Fatalf("length %d", n)
	}
	left, _ := filepath.Glob(path + ".*.tmp")
	if len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
