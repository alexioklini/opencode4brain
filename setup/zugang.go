package main

// Access data of a skill (»Zugangsdaten«): a skill that needs a server, a user or a password names
// the fields in a file zugang.json beside its SKILL.md; the user fills them in on the skill's page.
// They are kept on this device only, in <config>/skill-zugang/<skill>.env (KEY=value lines, readable
// by the user alone), never in the skill's folder – so a skill like tambas goes out like any other,
// and each device brings its own access. The skill's script reads that file; the model never sees a
// secret, and the window never gets one back (only whether it is set).
//
// zugang.json:
//   {"fields": [{"key": "TAMBAS_HOST", "label": "Server", "hint": "…", "default": "",
//                "kind": "text" | "number" | "bool" | "secret"}]}
//
// A connector that comes centrally names the same fields in the manifest (faehigkeiten.connectors.
// <name>.fields). Each value is kept as a file of its own, <config>/konnektor-zugang/<name>/<KEY>,
// so the manifest's settings of the connector take it with opencode's {file:…} (a header, an
// environment variable). Every such file exists (empty until filled): opencode does not start
// with a {file:…} that is missing.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	accessSpecFile = "zugang.json"
	accessFolder   = "skill-zugang"
	maxAccessField = 4096
	maxAccessCount = 20
)

var accessKeyRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// accessField: one field as zugang.json names it and as the window shows it.
type accessField struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Hint    string `json:"hint,omitempty"`
	Kind    string `json:"kind,omitempty"` // text (default), number, bool, secret
	Default string `json:"default,omitempty"`
	Value   string `json:"value,omitempty"` // what is stored; never for a secret
	Set     bool   `json:"set,omitempty"`   // a value is stored (for a secret the only thing told)
}

func (f accessField) secret() bool { return f.Kind == "secret" }

// readAccessSpec: the fields a skill asks for; nil without zugang.json or when it is not valid.
func readAccessSpec(dir string) []accessField {
	data, err := os.ReadFile(filepath.Join(dir, accessSpecFile))
	if err != nil {
		return nil
	}
	var spec struct {
		Fields []accessField `json:"fields"`
	}
	if json.Unmarshal(data, &spec) != nil {
		return nil
	}
	return validFields(spec.Fields)
}

// validFields: the fields with a usable key and kind, each key once.
func validFields(list []accessField) []accessField {
	out := []accessField{}
	seen := map[string]bool{}
	for _, f := range list {
		if !accessKeyRE.MatchString(f.Key) || seen[f.Key] || len(out) >= maxAccessCount {
			continue
		}
		switch f.Kind {
		case "", "text", "number", "bool", "secret":
		default:
			continue
		}
		if f.Kind == "" {
			f.Kind = "text"
		}
		if strings.TrimSpace(f.Label) == "" {
			f.Label = f.Key
		}
		f.Value, f.Set = "", false
		seen[f.Key] = true
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (e *env) accessPath(id string) string {
	return filepath.Join(e.configDir(), accessFolder, id+".env")
}

// readAccessFile: the KEY=value lines of a stored file.
func readAccessFile(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	scan := bufio.NewScanner(bytes.NewReader(data))
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && accessKeyRE.MatchString(strings.TrimSpace(k)) {
			out[strings.TrimSpace(k)] = v
		}
	}
	return out
}

// accessView: the fields with what is stored – a secret only as set or not.
func (e *env) accessView(id string, spec []accessField) []accessField {
	return fieldsView(spec, readAccessFile(e.accessPath(id)))
}

func fieldsView(spec []accessField, stored map[string]string) []accessField {
	if len(spec) == 0 {
		return nil
	}
	out := make([]accessField, 0, len(spec))
	for _, f := range spec {
		v, ok := stored[f.Key]
		f.Set = ok && v != ""
		if !f.secret() && ok {
			f.Value = v
		}
		out = append(out, f)
	}
	return out
}

// skillAccess stores the values of a skill's fields. A secret left empty keeps the stored one;
// a field the skill does not name is refused.
func (e *env) skillAccess(id string, values map[string]string) error {
	_, dir, err := e.skill(id)
	if err != nil {
		return err
	}
	spec := readAccessSpec(dir)
	if len(spec) == 0 {
		return errors.New("Dieser Skill braucht keine Zugangsdaten.")
	}
	next, err := mergeFields(spec, values, readAccessFile(e.accessPath(id)))
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Zugangsdaten des Skills " + id + " – von Brain Agent geschrieben, nur auf diesem Gerät.\n")
	for _, f := range spec {
		if v := next[f.Key]; v != "" {
			b.WriteString(f.Key + "=" + v + "\n")
		}
	}
	path := e.accessPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errors.New(capFailed)
	}
	if err := writeAtomic(path, []byte(b.String()), 0o600); err != nil {
		return errors.New(capFailed)
	}
	return nil
}

// forgetAccess removes the stored access of a skill that is gone.
func (e *env) forgetAccess(id string) {
	os.Remove(e.accessPath(id))
}

// mergeFields: the values to keep – what was given, cleaned, else what is stored; a secret left
// empty stays; a field not named is refused.
func mergeFields(spec []accessField, values, stored map[string]string) (map[string]string, error) {
	known := map[string]bool{}
	for _, f := range spec {
		known[f.Key] = true
	}
	for k := range values {
		if !known[k] {
			return nil, errors.New("Unbekanntes Feld: " + k)
		}
	}
	out := map[string]string{}
	for _, f := range spec {
		v, given := values[f.Key]
		v = strings.TrimSpace(v)
		switch {
		case f.secret() && v == "":
			v = stored[f.Key] // left empty: the stored secret stays
		case !given:
			v = stored[f.Key]
		}
		if strings.ContainsAny(v, "\r\n\x00") || len(v) > maxAccessField {
			return nil, errors.New("Ungültiger Wert für " + f.Label + ".")
		}
		if f.Kind == "bool" && v != "" {
			if v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "ja") {
				v = "1"
			} else {
				v = "0"
			}
		}
		if f.Kind == "number" && v != "" && strings.Trim(v, "0123456789") != "" {
			return nil, errors.New(f.Label + ": bitte eine Zahl eingeben.")
		}
		out[f.Key] = v
	}
	return out, nil
}

// ---- connectors --------------------------------------------------------------------------------

const connectorAccessFolder = "konnektor-zugang"

func (e *env) connectorAccessDir(name string) string {
	return filepath.Join(e.configDir(), connectorAccessFolder, name)
}

// connectorFieldsOf: the fields the manifest names for a connector.
func (p *capabilityPolicy) connectorFieldsOf(name string) []accessField {
	return validFields(p.connector(name).Fields)
}

func (e *env) readConnectorAccess(name string, spec []accessField) map[string]string {
	out := map[string]string{}
	for _, f := range spec {
		if data, err := os.ReadFile(filepath.Join(e.connectorAccessDir(name), f.Key)); err == nil {
			out[f.Key] = strings.TrimSpace(string(data))
		}
	}
	return out
}

func (e *env) connectorAccessView(name string, p *capabilityPolicy) []accessField {
	spec := p.connectorFieldsOf(name)
	return fieldsView(spec, e.readConnectorAccess(name, spec))
}

// ensureConnectorAccess makes every file the manifest's connectors name exist (empty until the
// user fills it): opencode does not read a configuration whose {file:…} is missing.
func (e *env) ensureConnectorAccess(p *capabilityPolicy) error {
	if p == nil {
		return nil
	}
	for name := range p.Connectors {
		if !capName.MatchString(name) {
			continue
		}
		for _, f := range p.connectorFieldsOf(name) {
			path := filepath.Join(e.connectorAccessDir(name), f.Key)
			if _, err := os.Stat(path); err == nil {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			value := f.Default
			if f.secret() {
				value = ""
			}
			if err := writeAtomic(path, []byte(value+"\n"), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// connectorAccess stores the values of a central connector's fields, one file each.
func (e *env) connectorAccess(name string, values map[string]string, p *capabilityPolicy) error {
	if !capName.MatchString(name) {
		return errors.New(connectorGone)
	}
	spec := p.connectorFieldsOf(name)
	if len(spec) == 0 {
		return errors.New("Dieser Konnektor braucht keine Zugangsdaten.")
	}
	next, err := mergeFields(spec, values, e.readConnectorAccess(name, spec))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.connectorAccessDir(name), 0o700); err != nil {
		return errors.New(capFailed)
	}
	for _, f := range spec {
		if err := writeAtomic(filepath.Join(e.connectorAccessDir(name), f.Key), []byte(next[f.Key]+"\n"), 0o600); err != nil {
			return errors.New(capFailed)
		}
	}
	return nil
}
