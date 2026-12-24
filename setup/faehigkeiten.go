package main

// »Skills« and »Konnektoren« in the Brain-Agent app (docs/plan-skills-konnektoren.md, wave 1):
// what is there, where it comes from, its level, and the management of the user's own ones.
//
//   - A skill is a folder with SKILL.md in <configDir>/skills. It is »vorgegeben« when one of our
//     plugins or this program wrote it (their marker files, skillMark), else the user's own.
//   - A connector is an MCP server in opencode.json. opencode 2.4.4 reads mcp.servers.<name>
//     ({type: "remote", url, headers, oauth} or {type: "local", command, environment}, switched off
//     with disabled: true) and still takes the older mcp.<name> with enabled. New entries are
//     written in the current form; an entry that is there is changed where it stands.
//   - The level of each (off · ask · always) lies in <configDir>/brain-faehigkeiten.json; the
//     manifest may fix one (faehigkeiten) and decides whether own connectors are allowed.
//
// What a level does in opencode.json, the choice per chat and signing in with the browser:
// faehigkeiten_chat.go (wave 2a). The events of a connector: faehigkeiten_events.go (wave 2b).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	capFile            = "brain-faehigkeiten.json"
	skillTrash         = "skills-entfernt"
	connectorBackup    = ".vor-konnektor-"
	ownConnectorsEnv   = "BRAIN_SETUP_OWN_CONNECTORS" // development and tests: own connectors allowed
	connectorKeyEnv    = "API_KEY"                    // how a program on this device gets its key
	capFailed          = "Das hat nicht geklappt."
	skillGone          = "Diesen Skill gibt es nicht mehr."
	connectorGone      = "Diesen Konnektor gibt es nicht mehr."
	connectorForbidden = "Eigene Konnektoren sind auf diesem Gerät nicht erlaubt."
	connectorAlike     = "Diesen Namen gibt es schon so ähnlich. Bitte einen anderen wählen."
	maxSkillBytes      = 100 << 20
	maxSkillFiles      = 5000
	maxSkillText       = 64 << 10
)

var (
	capName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// The marker files our plugins write beside a skill they copied; the first line is the version
	// (src/office.js, wiki/server.js, ansichten/server.js, make-it-click/server.js, uebersetzungen/server.js,
	// mail-kalender/server.js, tambas/server.js).
	skillMarkers = []string{".opencode4brain-version", ".opencode-wiki-version", ".opencode-ansichten-version", ".opencode-make-it-click-version", ".opencode-uebersetzungen-version", ".opencode-mail-kalender-version", ".opencode-tambas-version"}
	skillMarkRE  = regexp.MustCompile(regexp.QuoteMeta(skillMark) + ` (\S+)`)
	// The connectors that come centrally. None yet: the central list (plugin konnektoren/) fills it.
	centralConnectors = map[string]bool{}
	// What the skills that come with the plugins are called in the window, and their one line.
	givenSkillNames = map[string][2]string{
		"office-files":    {"Office-Dateien", "Word, Excel, PowerPoint, PDF lesen und ändern"},
		"office-create":   {"Dokumente gestalten", "Neue Dokumente im Layout der Bank"},
		"excel":           {"Excel", "Tabellen erstellen, auswerten, vergleichen"},
		"llm-wiki":        {"Wissen", "Sammlungen durchsuchen und ergänzen"},
		"brain-ansichten": {"Ansichten", "KI-Applikationen und Rückfragen"},
		"make-it-click":   {"Erklären", "Klare Texte, Diagramme, Erklärvideos"},
		"brain-agenten":   {"Agenten", "Agenten anlegen und ändern"},
		"uebersetzen":     {"Übersetzen", "Dateien übersetzen, Layout bleibt"},
		"infografik":      {"Infografik", "Grafiken und Diagramme als Datei"},
		"recherche":       {"Recherche mit Belegen", "Antworten und Berichte mit Quellenangaben"},
		"tiefenrecherche": {"Tiefenrecherche", "Gründliche Recherche mit Kostenrahmen"},
		"gremium":         {"Expertengremium", "Mehrere Modelle beraten, eines fasst zusammen"},
		"tambas":          {"TAMBAS", "Kernbank abfragen, nur lesen"},
		"mail-kalender":   {"Mail und Kalender", "Eigene Mails und Termine lesen und schreiben"},
		"belege":          {"Belege gründlich prüfen", "Zahlen und Quellen genau nachrechnen"},
	}
	capMu sync.Mutex // one change at a time
)

// ---- what the manifest says ------------------------------------------------------------------

// capabilityRule: a level the manifest suggests. The user may always change it; an older
// »fixed« in the manifest is read over.
type capabilityRule struct {
	Mode string `json:"mode,omitempty"`
	// A connector that comes centrally: what it is called in the window, and its one line.
	// opencode.json has no place for either.
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Access data each device fills in (zugang.go): files the connector's settings take with {file:…}.
	Fields []accessField `json:"fields,omitempty"`
}

type capabilityPolicy struct {
	Skills        map[string]capabilityRule `json:"skills,omitempty"`
	Connectors    map[string]capabilityRule `json:"connectors,omitempty"`
	OwnConnectors bool                      `json:"own_connectors,omitempty"`
}

func (p *capabilityPolicy) skill(name string) capabilityRule {
	if p == nil {
		return capabilityRule{}
	}
	return p.Skills[name]
}

func (p *capabilityPolicy) connector(name string) capabilityRule {
	if p == nil {
		return capabilityRule{}
	}
	return p.Connectors[name]
}

func (p *capabilityPolicy) ownConnectors() bool {
	return os.Getenv(ownConnectorsEnv) == "1" || (p != nil && p.OwnConnectors)
}

func (p *capabilityPolicy) givenConnector(name string) bool {
	if centralConnectors[name] {
		return true
	}
	if p == nil {
		return false
	}
	_, ok := p.Connectors[name]
	return ok
}

func validMode(m string) bool { return m == "off" || m == "ask" || m == "always" }

// level: the user's, else the manifest's default, else by origin.
func level(rule capabilityRule, stored string, given bool) string {
	switch {
	case validMode(stored):
		return stored
	case validMode(rule.Mode):
		return rule.Mode
	case given:
		return "always"
	}
	return "ask"
}

// ---- the levels file -------------------------------------------------------------------------

// connectorInfo: what opencode.json has no place for.
type connectorInfo struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Auth        string `json:"auth,omitempty"` // login · key · none
}

type capLevels struct {
	Skills     map[string]string
	Connectors map[string]string
	Info       map[string]connectorInfo
	rest       map[string]json.RawMessage // what later versions keep there
}

func (e *env) capPath() string { return filepath.Join(e.configDir(), capFile) }

func (e *env) loadLevels() *capLevels {
	l := &capLevels{Skills: map[string]string{}, Connectors: map[string]string{}, Info: map[string]connectorInfo{}, rest: map[string]json.RawMessage{}}
	data, err := os.ReadFile(e.capPath())
	if err != nil || json.Unmarshal(data, &l.rest) != nil {
		l.rest = map[string]json.RawMessage{}
		return l
	}
	json.Unmarshal(l.rest["skills"], &l.Skills)
	json.Unmarshal(l.rest["connectors"], &l.Connectors)
	json.Unmarshal(l.rest["connector_info"], &l.Info)
	if l.Skills == nil {
		l.Skills = map[string]string{}
	}
	if l.Connectors == nil {
		l.Connectors = map[string]string{}
	}
	if l.Info == nil {
		l.Info = map[string]connectorInfo{}
	}
	return l
}

func (e *env) saveLevels(l *capLevels) error {
	out := map[string]any{}
	for k, v := range l.rest {
		out[k] = v
	}
	out["skills"], out["connectors"] = l.Skills, l.Connectors
	delete(out, "connector_info")
	if len(l.Info) > 0 {
		out["connector_info"] = l.Info
	}
	err := writeJSON(e.capPath(), out) // beside the file, then moved into place
	if err != nil {
		fmt.Fprintf(e.log, "%s %s nicht geschrieben: %v\n", e.now().Format("2006-01-02 15:04:05"), filepath.Base(e.capPath()), err)
	}
	return err
}

// ---- skills ----------------------------------------------------------------------------------

type skillView struct {
	ID          string `json:"id"` // the folder
	Name        string `json:"name"`
	Description string `json:"description"`
	Given       bool   `json:"given"`
	Version     string `json:"version,omitempty"`
	Mode        string `json:"mode"`
	Dir         string `json:"dir,omitempty"` // own skills only
	Text        string `json:"text"`
	// Access data the skill asks for (zugang.go): the fields, secrets only as set or not.
	Access []accessField `json:"access,omitempty"`
	// macOS asks before Mail and the calendar may be read: the page offers »Zugriff erlauben« (mail_zugriff.go).
	Zugriff bool `json:"zugriff,omitempty"`
}

func (e *env) skillsDir() string { return filepath.Join(e.configDir(), "skills") }

// frontmatter splits SKILL.md into the lines of its head (between the --- lines) and the rest.
func frontmatter(text string) (head []string, body string, ok bool) {
	lines := strings.SplitAfter(strings.TrimPrefix(text, "\xef\xbb\xbf"), "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r\n \t") != "---" {
		return nil, text, false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r\n \t") == "---" {
			return lines[1:i], strings.Join(lines[i+1:], ""), true
		}
	}
	return nil, text, false
}

// frontSpan: the lines of a key in the head – its own and the indented ones that continue it.
func frontSpan(head []string, key string) (from, to int) {
	for i, line := range head {
		if !strings.HasPrefix(line, key+":") {
			continue
		}
		j := i + 1
		for j < len(head) && (strings.TrimSpace(head[j]) == "" || head[j][0] == ' ' || head[j][0] == '\t') {
			j++
		}
		for j > i+1 && strings.TrimSpace(head[j-1]) == "" {
			j--
		}
		return i, j
	}
	return -1, -1
}

// frontValue reads a plain, quoted or folded value; nothing more of YAML is needed here.
func frontValue(head []string, key string) string {
	from, to := frontSpan(head, key)
	if from < 0 {
		return ""
	}
	first := strings.TrimSpace(strings.TrimPrefix(head[from], key+":"))
	var more []string
	for _, line := range head[from+1 : to] {
		more = append(more, strings.TrimSpace(line))
	}
	if first == "" || first[0] == '>' || first[0] == '|' {
		sep := " "
		if strings.HasPrefix(first, "|") {
			sep = "\n"
		}
		return strings.TrimSpace(strings.Join(more, sep))
	}
	value := strings.TrimSpace(strings.Join(append([]string{first}, more...), " "))
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		var s string
		if json.Unmarshal([]byte(value), &s) == nil {
			return s
		}
		return value[1 : len(value)-1]
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	return value
}

var plainScalar = regexp.MustCompile(`^[\pL\pN][\pL\pN ._/()+-]*$`)

// setFront writes a key of the head (adding the head when there is none) and leaves the rest.
func setFront(text, key, value string) string {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	scalar := value
	if !plainScalar.MatchString(value) || strings.HasSuffix(value, " ") {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.Encode(value)
		scalar = strings.TrimSpace(b.String())
	}
	line := key + ": " + scalar + eol
	head, body, ok := frontmatter(text)
	if !ok {
		return "---" + eol + line + "---" + eol + eol + strings.TrimPrefix(text, "\xef\xbb\xbf")
	}
	if from, to := frontSpan(head, key); from >= 0 {
		head = append(append(append([]string{}, head[:from]...), line), head[to:]...)
	} else {
		head = append(head, line)
	}
	return "---" + eol + strings.Join(head, "") + "---" + eol + body
}

// readSkill reads the folder of one skill; ok is false where SKILL.md is missing.
func readSkill(dir string) (s skillView, ok bool) {
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return s, false
	}
	text := string(data)
	head, body, _ := frontmatter(text)
	s.ID = filepath.Base(dir)
	s.Name, s.Description = frontValue(head, "name"), frontValue(head, "description")
	if s.Name == "" {
		s.Name = s.ID
	}
	for _, marker := range skillMarkers {
		if m, err := os.ReadFile(filepath.Join(dir, marker)); err == nil {
			s.Given = true
			s.Version = strings.TrimSpace(strings.SplitN(string(m), "\n", 2)[0])
			break
		}
	}
	if m := skillMarkRE.FindStringSubmatch(text); m != nil {
		s.Given, s.Version = true, m[1]
		body = strings.TrimLeft(strings.Replace(body, m[0], "", 1), "\r\n")
		if i := strings.Index(body, "-->"); i >= 0 && strings.HasPrefix(strings.TrimSpace(body), "–") {
			body = body[i+3:] // the rest of this program's marker line
		}
	}
	if title, ok := givenSkillNames[s.ID]; ok && s.Given {
		s.Name, s.Description = title[0], title[1]
	}
	body = strings.TrimSpace(body)
	if len(body) > maxSkillText {
		body = strings.ToValidUTF8(body[:maxSkillText], "") + " …"
	}
	s.Text = body
	return s, true
}

func (e *env) skillsView(p *capabilityPolicy) []skillView { return e.skillList(p, e.loadLevels()) }

func (e *env) skillList(p *capabilityPolicy, levels *capLevels) []skillView {
	list := []skillView{}
	entries, _ := os.ReadDir(e.skillsDir())
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(e.skillsDir(), entry.Name())
		s, ok := readSkill(dir)
		if !ok {
			continue
		}
		s.Mode = level(p.skill(s.ID), levels.Skills[s.ID], s.Given)
		s.Access = e.accessView(s.ID, readAccessSpec(dir))
		s.Zugriff = e.mailAccessShown(s.ID)
		if !s.Given {
			s.Dir = dir
		}
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list
}

// skill finds one by its folder name.
func (e *env) skill(id string) (skillView, string, error) {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return skillView{}, "", errors.New(skillGone)
	}
	dir := filepath.Join(e.skillsDir(), id)
	s, ok := readSkill(dir)
	if !ok {
		return s, "", errors.New(skillGone)
	}
	return s, dir, nil
}

func (e *env) ownSkill(id string) (skillView, string, error) {
	s, dir, err := e.skill(id)
	if err == nil && s.Given {
		err = errors.New("Vorgegebene Skills lassen sich nicht ändern.")
	}
	return s, dir, err
}

// skillMode stores the level of a skill. The rules of opencode.json come first: when they cannot
// be written, the level is not stored either.
func (e *env) skillMode(id, mode string, p *capabilityPolicy) error {
	if !validMode(mode) {
		return errors.New(capFailed)
	}
	if _, _, err := e.skill(id); err != nil {
		return err
	}
	levels := e.loadLevels()
	levels.Skills[id] = mode
	if exists(e.configFile()) { // a device without the file gets none (syncCaps)
		if err := e.changeConfig(func(d *document) error { return e.applyCaps(d, p, levels, nil, nil) }); err != nil {
			return err
		}
	}
	return e.saveLevels(levels)
}

// slug: a name of a–z, 0–9 and hyphens out of whatever was typed.
func slug(text string) string {
	text = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(strings.ToLower(nfcName(text)))
	var b strings.Builder
	for _, r := range text {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "-")
	}
	return out
}

// skillAdd takes a folder with SKILL.md in as an own skill: a copy, never over one that is there.
func (e *env) skillAdd(folder string) (string, error) {
	folder = filepath.Clean(strings.TrimSpace(folder))
	if !filepath.IsAbs(folder) {
		return "", errors.New("Bitte einen Ordner wählen.")
	}
	data, err := os.ReadFile(filepath.Join(folder, "SKILL.md"))
	if err != nil {
		return "", errors.New("In diesem Ordner liegt kein Skill.")
	}
	skills := e.skillsDir()
	if rel, err := filepath.Rel(skills, folder); err == nil && !strings.HasPrefix(rel, "..") {
		return "", errors.New("Diesen Skill gibt es schon.")
	}
	if rel, err := filepath.Rel(folder, skills); err == nil && !strings.HasPrefix(rel, "..") {
		return "", errors.New("Dieser Ordner lässt sich nicht aufnehmen.")
	}
	head, _, _ := frontmatter(string(data))
	name := frontValue(head, "name")
	if !capName.MatchString(name) {
		if name = slug(name); name == "" {
			name = slug(filepath.Base(folder))
		}
	}
	if !capName.MatchString(name) {
		return "", errors.New("Der Name darf nur Kleinbuchstaben, Ziffern und Bindestriche enthalten.")
	}
	target := filepath.Join(skills, name)
	if exists(target) {
		return "", errors.New("Einen Skill mit diesem Namen gibt es schon.")
	}
	temp := fmt.Sprintf("%s.%d.tmp", target, os.Getpid())
	os.RemoveAll(temp)
	defer os.RemoveAll(temp)
	if err := copySkill(folder, temp); err != nil {
		return "", err
	}
	// The name opencode reads is the one of the folder.
	if frontValue(head, "name") != name {
		if err := os.WriteFile(filepath.Join(temp, "SKILL.md"), []byte(setFront(string(data), "name", name)), 0o644); err != nil {
			return "", errors.New(capFailed)
		}
	}
	if err := os.Rename(temp, target); err != nil {
		return "", errors.New(capFailed)
	}
	return name, nil
}

// copySkill copies files and folders; links and our plugins' marker files stay behind.
func copySkill(from, to string) error {
	var size int64
	files := 0
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dest := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		for _, marker := range skillMarkers {
			if d.Name() == marker {
				return nil
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if files, size = files+1, size+info.Size(); files > maxSkillFiles || size > maxSkillBytes {
			return errTooLarge
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, info.Mode().Perm()|0o600)
	})
	if err == errTooLarge {
		return err
	}
	if err != nil {
		return errors.New("Der Ordner ist nicht lesbar.")
	}
	return nil
}

var errTooLarge = errors.New("Der Ordner ist zu groß.")

// skillSave changes name and description of an own skill; it answers with the (new) folder name.
func (e *env) skillSave(id, name string, description *string) (string, error) {
	_, dir, err := e.ownSkill(id)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = id
	}
	if name != id {
		if !capName.MatchString(name) {
			return "", errors.New("Der Name darf nur Kleinbuchstaben, Ziffern und Bindestriche enthalten.")
		}
		if exists(filepath.Join(e.skillsDir(), name)) {
			return "", errors.New("Einen Skill mit diesem Namen gibt es schon.")
		}
	}
	file := filepath.Join(dir, "SKILL.md")
	data, err := os.ReadFile(file)
	if err != nil {
		return "", errors.New(skillGone)
	}
	text := string(data)
	head, _, _ := frontmatter(text)
	if frontValue(head, "name") != name {
		text = setFront(text, "name", name)
	}
	if description != nil {
		d := strings.Join(strings.Fields(*description), " ")
		if d == "" {
			return "", errors.New("Bitte eine Beschreibung eingeben.")
		}
		if frontValue(head, "description") != d {
			text = setFront(text, "description", d)
		}
	}
	if text != string(data) {
		if err := writeAtomic(file, []byte(text), 0o644); err != nil {
			return "", errors.New(capFailed)
		}
	}
	if name != id {
		if err := os.Rename(dir, filepath.Join(e.skillsDir(), name)); err != nil {
			return "", errors.New(capFailed)
		}
		levels := e.loadLevels()
		if mode, ok := levels.Skills[id]; ok {
			delete(levels.Skills, id)
			levels.Skills[name] = mode
			e.saveLevels(levels)
		}
	}
	return name, nil
}

// skillRemove moves an own skill aside (skills-entfernt/<name>-<time>); nothing is deleted.
func (e *env) skillRemove(id string) error {
	s, dir, err := e.skill(id)
	if err != nil {
		return err
	}
	if s.Given {
		return errors.New("Vorgegebene Skills lassen sich nicht entfernen.")
	}
	trash := filepath.Join(e.configDir(), skillTrash)
	if err := os.MkdirAll(trash, 0o755); err != nil {
		return errors.New(capFailed)
	}
	target := filepath.Join(trash, id+"-"+e.now().Format("20060102-150405"))
	for i := 2; exists(target); i++ {
		target = filepath.Join(trash, fmt.Sprintf("%s-%s-%d", id, e.now().Format("20060102-150405"), i))
	}
	if err := os.Rename(dir, target); err != nil {
		return errors.New(capFailed)
	}
	levels := e.loadLevels()
	delete(levels.Skills, id)
	e.saveLevels(levels)
	e.forgetAccess(id)
	return nil
}

// ---- connectors: reading opencode.json -------------------------------------------------------

type connectorView struct {
	ID          string        `json:"id"` // the key in opencode.json
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Given       bool          `json:"given"`
	Mode        string        `json:"mode"`
	Local       bool          `json:"local"`   // a program on this device, else an address in the net
	Address     string        `json:"address"` // the address, or the program with its arguments
	Auth        string        `json:"auth"`    // login · key · none
	HasKey      bool          `json:"has_key"`
	State       string        `json:"state"` // ok · login · err · wait · off · "" (not known)
	Editable    bool          `json:"editable"`
	Access      []accessField `json:"access,omitempty"` // fields the manifest names (zugang.go)
}

// connectorEntry: one MCP server as it stands in opencode.json.
type connectorEntry struct {
	name   string
	path   []string // mcp/servers/<name>, or mcp/<name> for the older form
	legacy bool
	raw    map[string]json.RawMessage
}

func (c connectorEntry) str(key string) string {
	var s string
	json.Unmarshal(c.raw[key], &s)
	return s
}

func (c connectorEntry) local() bool { return c.str("type") == "local" }

func (c connectorEntry) disabled() bool {
	var b bool
	if c.legacy {
		return json.Unmarshal(c.raw["enabled"], &b) == nil && len(c.raw["enabled"]) > 0 && !b
	}
	json.Unmarshal(c.raw["disabled"], &b)
	return b
}

func (c connectorEntry) address() string {
	if !c.local() {
		return c.str("url")
	}
	var command []string
	json.Unmarshal(c.raw["command"], &command)
	return joinCommand(command)
}

func isServer(raw map[string]json.RawMessage) bool {
	var t string
	json.Unmarshal(raw["type"], &t)
	return t == "local" || t == "remote"
}

// configConnectors lists the servers of the file as opencode 2.4.4 reads them: mcp.servers.<name>,
// and mcp.<name> of the older form (»servers« and »timeout« are no names unless they are servers).
func configConnectors(d *document) []connectorEntry {
	mcp := d.lookup([]string{"mcp"})
	if mcp == nil || mcp.kind != 'o' {
		return nil
	}
	object := func(n *node) map[string]json.RawMessage {
		var raw map[string]json.RawMessage
		if n == nil || n.kind != 'o' || json.Unmarshal(nodeJSON(d.text, n), &raw) != nil {
			return nil
		}
		return raw
	}
	byName := map[string]connectorEntry{}
	var order []string
	add := func(c connectorEntry) {
		if _, ok := byName[c.name]; !ok {
			order = append(order, c.name)
		}
		byName[c.name] = c
	}
	var servers *node
	for _, m := range mcp.members {
		raw := object(m.val)
		if isServer(raw) {
			add(connectorEntry{name: m.key, path: []string{"mcp", m.key}, legacy: true, raw: raw})
		} else if m.key == "servers" {
			servers = m.val
		}
	}
	if servers != nil && servers.kind == 'o' {
		for _, m := range servers.members {
			if raw := object(m.val); isServer(raw) {
				add(connectorEntry{name: m.key, path: []string{"mcp", "servers", m.key}, raw: raw}) // wins over the older form
			}
		}
	}
	list := make([]connectorEntry, 0, len(order))
	for _, name := range order {
		list = append(list, byName[name])
	}
	return list
}

func (e *env) readConnectors() ([]connectorEntry, error) {
	data, err := os.ReadFile(e.configFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(capFailed)
	}
	d, err := openDocument(string(data))
	if err != nil {
		return nil, errors.New("Die Einstellungen sind gerade nicht lesbar.")
	}
	return configConnectors(d), nil
}

func connectorKeyFile(name string) string { return "konnektor-" + name + ".key" }
func connectorKeyRef(name string) string  { return "{file:" + connectorKeyFile(name) + "}" }

// auth: as stored with the connector, else as the entry tells.
func (c connectorEntry) auth(info connectorInfo) string {
	if c.local() {
		var env map[string]string
		json.Unmarshal(c.raw["environment"], &env)
		if env[connectorKeyEnv] == connectorKeyRef(c.name) {
			return "key"
		}
		return "none"
	}
	var headers map[string]string
	json.Unmarshal(c.raw["headers"], &headers)
	if strings.Contains(headers["Authorization"], connectorKeyRef(c.name)) {
		return "key"
	}
	if info.Auth == "login" || info.Auth == "none" {
		return info.Auth
	}
	if string(bytes.TrimSpace(c.raw["oauth"])) == "false" || len(headers) > 0 {
		return "none"
	}
	return "login"
}

// connectorLevel: the file decides whether a connector is off; the level says how it takes part
// when on. Without a level a connector is »Auf Anfrage«, wherever it comes from – so the plugin
// konnektoren/ (terminal), which cannot read the manifest, reckons the same.
func connectorLevel(c connectorEntry, p *capabilityPolicy, levels *capLevels) string {
	stored := levels.Connectors[c.name]
	if c.disabled() {
		stored = "off"
	} else if stored == "off" {
		stored = ""
	}
	return level(p.connector(c.name), stored, false)
}

// mcpServer: one connector as the running service tells it (GET /api/mcp answers {location,
// data: [{name, status: {status, error?}, title?, integrationID?}]}).
type mcpServer struct {
	Name   string `json:"name"`
	Status struct {
		Status string `json:"status"`
	} `json:"status"`
	IntegrationID string `json:"integrationID"`
}

func (e *env) mcpList() ([]mcpServer, error) {
	var list []mcpServer
	err := e.oc("GET", "/api/mcp", nil, &list)
	return list, err
}

// connectorStates asks the running service: name → connected · pending · disabled · failed ·
// needs_auth. nil when it does not answer. A variable so that tests need no service.
var connectorStates = func(e *env) map[string]string {
	list, err := e.mcpList()
	if err != nil {
		return nil
	}
	states := map[string]string{}
	for _, s := range list {
		states[s.Name] = s.Status.Status
	}
	return states
}

var connectorStateWord = map[string]string{"connected": "ok", "needs_auth": "login", "failed": "err", "disabled": "off", "pending": "wait"}

func (e *env) connectorsView(p *capabilityPolicy, states map[string]string) ([]connectorView, error) {
	entries, err := e.readConnectors()
	if err != nil {
		return nil, err
	}
	levels := e.loadLevels()
	list := []connectorView{}
	for _, c := range entries {
		info := levels.Info[c.name]
		v := connectorView{ID: c.name, Name: info.Title, Description: info.Description, Given: p.givenConnector(c.name),
			Local: c.local(), Address: c.address(), Auth: c.auth(info)}
		if rule := p.connector(c.name); strings.TrimSpace(rule.Name) != "" { // named centrally
			v.Name, v.Description = strings.TrimSpace(rule.Name), strings.TrimSpace(rule.Description)
		}
		if v.Name == "" {
			v.Name = c.name
		}
		v.Mode = connectorLevel(c, p, levels)
		if v.Auth == "key" {
			data, _ := os.ReadFile(filepath.Join(e.configDir(), connectorKeyFile(c.name)))
			v.HasKey = strings.TrimSpace(string(data)) != ""
		}
		if v.Mode == "off" {
			v.State = "off"
		} else {
			v.State = connectorStateWord[states[c.name]]
		}
		v.Editable = !v.Given && p.ownConnectors()
		v.Access = e.connectorAccessView(c.name, p)
		list = append(list, v)
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, nil
}

// ---- connectors: changing opencode.json ------------------------------------------------------

// changeConfig changes opencode.json in place: a copy first, then the file written and read
// again; a file that does not read goes back to the copy.
func (e *env) changeConfig(change func(d *document) error) error {
	capMu.Lock()
	defer capMu.Unlock()
	unlock, err := e.lock()
	if err != nil {
		return errors.New("Gerade läuft eine Aktualisierung. Bitte gleich noch einmal versuchen.")
	}
	defer unlock()
	file := e.configFile()
	data, err := os.ReadFile(file)
	had := err == nil
	if err != nil && !os.IsNotExist(err) {
		return errors.New(capFailed)
	}
	text := string(data)
	if !had {
		text = "{\n}\n"
	}
	d, err := openDocument(text)
	if err != nil {
		return errors.New("Die Einstellungen sind gerade nicht lesbar.")
	}
	if err := change(d); err != nil {
		return err
	}
	if d.text == text {
		return nil
	}
	if _, err := openDocument(d.text); err != nil {
		return errors.New(capFailed)
	}
	if had {
		backup := fmt.Sprintf("%s%s%s", file, connectorBackup, e.now().Format("20060102-150405.000"))
		if err := os.WriteFile(backup, data, 0o600); err != nil {
			return errors.New(capFailed)
		}
		pruneCopies(file + connectorBackup + "*")
	}
	if err := writeAtomic(file, []byte(d.text), 0o600); err != nil {
		fmt.Fprintf(e.log, "%s %s nicht geschrieben: %v\n", e.now().Format("2006-01-02 15:04:05"), filepath.Base(file), err)
		return errors.New(capFailed)
	}
	written, err := os.ReadFile(file)
	if err == nil {
		_, err = openDocument(string(written))
	}
	if err != nil {
		if had {
			writeAtomic(file, data, 0o600)
		} else {
			os.Remove(file)
		}
		return errors.New(capFailed)
	}
	return nil
}

// pruneCopies keeps the newest keepBackups files of a pattern (the names carry the time).
func pruneCopies(pattern string) {
	matches, _ := filepath.Glob(pattern)
	sort.Strings(matches)
	for i := 0; i < len(matches)-keepBackups; i++ {
		os.Remove(matches[i])
	}
}

func findConnector(d *document, name string) (connectorEntry, bool) {
	for _, c := range configConnectors(d) {
		if c.name == name {
			return c, true
		}
	}
	return connectorEntry{}, false
}

type connectorFields struct {
	Name        string `json:"title"`
	Description string `json:"description"`
	Local       bool   `json:"local"`
	Address     string `json:"address"`
	Auth        string `json:"auth"`
}

// clean checks what was typed; the command of a program comes back in its parts.
func (f *connectorFields) clean() ([]string, error) {
	f.Name = strings.Join(strings.Fields(nfcName(f.Name)), " ")
	f.Description = strings.Join(strings.Fields(f.Description), " ")
	f.Address = strings.TrimSpace(f.Address)
	if f.Name == "" {
		return nil, errors.New("Bitte einen Namen eingeben.")
	}
	if len([]rune(f.Name)) > 60 {
		return nil, errors.New("Der Name ist zu lang.")
	}
	if f.Auth != "login" && f.Auth != "key" && f.Auth != "none" {
		return nil, errors.New(capFailed)
	}
	if f.Local {
		command := splitCommand(f.Address)
		if len(command) == 0 {
			return nil, errors.New("Bitte ein Programm eingeben.")
		}
		if f.Auth == "login" {
			f.Auth = "none" // a program has no sign-in with the browser
		}
		return command, nil
	}
	u, err := url.Parse(f.Address)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.ContainsAny(f.Address, " \t\r\n{}") {
		return nil, errors.New("Bitte eine Adresse eingeben, die mit https:// beginnt.")
	}
	return nil, nil
}

// splitCommand: the parts of a command line; quotes keep blanks together.
func splitCommand(line string) []string {
	var parts []string
	var b strings.Builder
	quote, open := rune(0), false
	for _, r := range strings.TrimSpace(line) {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, open = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if open {
				parts, open = append(parts, b.String()), false
				b.Reset()
			}
		default:
			b.WriteRune(r)
			open = true
		}
	}
	if open {
		parts = append(parts, b.String())
	}
	return parts
}

func joinCommand(parts []string) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		switch {
		case p != "" && !strings.ContainsAny(p, " \t\"'"):
			out[i] = p
		case !strings.Contains(p, `"`):
			out[i] = `"` + p + `"`
		default:
			out[i] = "'" + p + "'"
		}
	}
	return strings.Join(out, " ")
}

func quoted(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

// writeConnector puts type, address and sign-in of an entry in place, member by member, so that
// whatever else stands there (and every comment) stays. The key itself is never written here:
// the entry refers to its file.
func writeConnector(d *document, path []string, name string, f connectorFields, command []string) error {
	at := func(key ...string) []string { return append(append([]string{}, path...), key...) }
	set := func(value any, key ...string) error {
		_, err := d.set(at(key...), quoted(value))
		return err
	}
	drop := func(key ...string) error {
		_, err := d.remove(at(key...))
		return err
	}
	// dropRef removes our reference from headers or environment, and the object when it is empty.
	dropRef := func(object, key string) error {
		value, _ := json.Marshal("")
		if raw := d.value(at(object, key)); raw != nil {
			value = raw
		}
		if strings.Contains(string(value), connectorKeyRef(name)) {
			if err := drop(object, key); err != nil {
				return err
			}
		}
		if n := d.lookup(at(object)); n != nil && n.kind == 'o' && len(n.members) == 0 {
			return drop(object)
		}
		return nil
	}
	ref := connectorKeyRef(name)
	var steps []error
	// Never without code mode: its tools would stand in every request, and each switch in a chat
	// would change the beginning of the conversation (docs/plan-skills-konnektoren-0-ergebnis.md, 7).
	if string(d.value(at("codemode"))) == "false" {
		steps = append(steps, drop("codemode"))
	}
	if f.Local {
		steps = append(steps, set("local", "type"), drop("url"), drop("headers"), drop("oauth"), set(command, "command"))
		if f.Auth == "key" {
			steps = append(steps, set(ref, "environment", connectorKeyEnv))
		} else {
			steps = append(steps, dropRef("environment", connectorKeyEnv))
		}
	} else {
		steps = append(steps, set("remote", "type"), drop("command"), drop("cwd"), drop("environment"), set(f.Address, "url"))
		switch f.Auth {
		case "key":
			steps = append(steps, set("Bearer "+ref, "headers", "Authorization"), set(false, "oauth"))
		case "none":
			steps = append(steps, dropRef("headers", "Authorization"), set(false, "oauth"))
		default:
			steps = append(steps, dropRef("headers", "Authorization"))
			if string(d.value(at("oauth"))) == "false" {
				steps = append(steps, drop("oauth")) // opencode finds the sign-in by itself
			}
		}
	}
	for _, err := range steps {
		if err != nil {
			return errors.New(capFailed)
		}
	}
	return nil
}

// connectorAdd writes a new own connector and answers with its key in the file.
func (e *env) connectorAdd(f connectorFields, p *capabilityPolicy) (string, error) {
	if !p.ownConnectors() {
		return "", errors.New(connectorForbidden)
	}
	command, err := f.clean()
	if err != nil {
		return "", err
	}
	name := ""
	levels := e.loadLevels()
	err = e.changeConfig(func(d *document) error {
		if mcp := d.lookup([]string{"mcp"}); mcp != nil && mcp.kind != 'o' {
			return errors.New(capFailed)
		}
		if servers := d.lookup([]string{"mcp", "servers"}); servers != nil && (servers.kind != 'o' || servers.get("type") != nil) {
			return errors.New(capFailed)
		}
		taken := map[string]bool{"servers": true, "timeout": true}
		for _, c := range configConnectors(d) {
			taken[c.name] = true
		}
		base := slug(f.Name)
		if base == "" {
			base = "konnektor"
		}
		name = base
		for i := 2; taken[name] || p.givenConnector(name); i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		// A rule for »<name>_*« must not meet another connector (faehigkeiten_chat.go).
		for other := range taken {
			if strings.HasPrefix(other, name+"_") || strings.HasPrefix(name, other+"_") {
				return errors.New(connectorAlike)
			}
		}
		path := []string{"mcp", "servers", name}
		if _, err := d.set(path, []byte(`{}`)); err != nil {
			return errors.New(capFailed)
		}
		if err := writeConnector(d, path, name, f, command); err != nil {
			return err
		}
		delete(levels.Connectors, name)
		return e.applyCaps(d, p, levels, nil, nil)
	})
	if err != nil {
		return "", err
	}
	levels.Info[name] = connectorInfo{Title: f.Name, Description: f.Description, Auth: f.Auth}
	delete(levels.Connectors, name)
	os.Remove(filepath.Join(e.configDir(), connectorKeyFile(name))) // none of an earlier one of this name
	return name, e.saveLevels(levels)
}

// ownConnector: the entry, when the user may change it.
func ownConnector(d *document, name string, p *capabilityPolicy) (connectorEntry, error) {
	if !p.ownConnectors() {
		return connectorEntry{}, errors.New(connectorForbidden)
	}
	c, ok := findConnector(d, name)
	if !ok {
		return c, errors.New(connectorGone)
	}
	if p.givenConnector(name) {
		return c, errors.New("Vorgegebene Konnektoren lassen sich nicht ändern.")
	}
	return c, nil
}

func (e *env) connectorSave(name string, f connectorFields, p *capabilityPolicy) error {
	command, err := f.clean()
	if err != nil {
		return err
	}
	err = e.changeConfig(func(d *document) error {
		c, err := ownConnector(d, name, p)
		if err != nil {
			return err
		}
		return writeConnector(d, c.path, name, f, command)
	})
	if err != nil {
		return err
	}
	if f.Auth != "key" {
		os.Remove(filepath.Join(e.configDir(), connectorKeyFile(name)))
	}
	levels := e.loadLevels()
	levels.Info[name] = connectorInfo{Title: f.Name, Description: f.Description, Auth: f.Auth}
	return e.saveLevels(levels)
}

func (e *env) connectorRemove(name string, p *capabilityPolicy) error {
	levels := e.loadLevels()
	delete(levels.Info, name)
	delete(levels.Connectors, name)
	err := e.changeConfig(func(d *document) error {
		c, err := ownConnector(d, name, p)
		if err != nil {
			return err
		}
		if _, err := d.remove(c.path); err != nil {
			return errors.New(capFailed)
		}
		if _, still := findConnector(d, name); still { // it stood there in both forms
			d.remove([]string{"mcp", name})
		}
		// The last one of mcp.servers: the empty object goes too, unless a comment stands in it.
		if n := d.lookup([]string{"mcp", "servers"}); n != nil && n.kind == 'o' && len(n.members) == 0 && strings.TrimSpace(d.text[n.start+1:n.end-1]) == "" {
			d.remove([]string{"mcp", "servers"})
		}
		return e.applyCaps(d, p, levels, nil, []string{name})
	})
	if err != nil {
		return err
	}
	os.Remove(filepath.Join(e.configDir(), connectorKeyFile(name)))
	return e.saveLevels(levels)
}

// connectorMode stores the level; »Aus« also switches the entry off in opencode.json
// (disabled: true, in the older form enabled: false), every other level switches it on. The
// rules of the file follow in the same change (applyCaps).
func (e *env) connectorMode(name, mode string, p *capabilityPolicy) error {
	if !validMode(mode) {
		return errors.New(capFailed)
	}
	levels := e.loadLevels()
	levels.Connectors[name] = mode
	err := e.changeConfig(func(d *document) error {
		c, ok := findConnector(d, name)
		if !ok {
			return errors.New(connectorGone)
		}
		if err := setDisabled(d, c, mode == "off"); err != nil {
			return err
		}
		return e.applyCaps(d, p, levels, nil, nil)
	})
	if err != nil {
		return err
	}
	return e.saveLevels(levels)
}

func setDisabled(d *document, c connectorEntry, off bool) error {
	key, value := "disabled", off
	if c.legacy {
		key, value = "enabled", !off
	}
	if _, err := d.set(append(append([]string{}, c.path...), key), quoted(value)); err != nil {
		return errors.New(capFailed)
	}
	return nil
}

// connectorKey stores the key of an own connector in a file of its own (as the access data of
// credentials.go); opencode.json only refers to it.
func (e *env) connectorKey(name, key string, p *capabilityPolicy) error {
	if !p.ownConnectors() {
		return errors.New(connectorForbidden)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("Bitte einen Schlüssel eingeben.")
	}
	if strings.ContainsAny(key, "\r\n") || len(key) > 8192 {
		return errors.New("Der Schlüssel ist ungültig.")
	}
	entries, err := e.readConnectors()
	if err != nil {
		return err
	}
	for _, c := range entries {
		if c.name != name {
			continue
		}
		if p.givenConnector(name) {
			return errors.New("Vorgegebene Konnektoren lassen sich nicht ändern.")
		}
		if c.auth(e.loadLevels().Info[name]) != "key" || !plainFileName(connectorKeyFile(name)) {
			return errors.New("Für diesen Konnektor ist kein Schlüssel vorgesehen.")
		}
		if err := writeAtomic(filepath.Join(e.configDir(), connectorKeyFile(name)), []byte(key+"\n"), 0o600); err != nil {
			return errors.New(capFailed)
		}
		return nil
	}
	return errors.New(connectorGone)
}

// ---- the app ---------------------------------------------------------------------------------

// capPolicy: what the manifest the app last read says; nothing is asked anew for it.
// capPolicy: the manifest's defaults; while the app has no manifest (just started, the router
// not reached) the ones noted last time – without, every skill that comes with the device counted
// as »Immer dabei«, and a skill the manifest turns off (tambas) came on (win-test, Beta 199)
func (a *appServer) capPolicy() *capabilityPolicy {
	a.mu.Lock()
	var p *capabilityPolicy
	known := a.status != nil && a.status.manifest != nil
	if known {
		p = a.status.manifest.Faehigkeiten
	}
	a.mu.Unlock()
	if !known {
		return a.base.notedPolicy()
	}
	return p
}

func (a *appServer) skillsView() map[string]any {
	a.reconcileCaps(false)
	return map[string]any{"skills": a.base.skillsView(a.capPolicy())}
}

func (a *appServer) connectorsView() (map[string]any, error) {
	a.reconcileCaps(false)
	p := a.capPolicy()
	entries, err := a.base.readConnectors()
	if err != nil {
		return nil, err
	}
	var states map[string]string
	if len(entries) > 0 { // nothing to ask the service about otherwise
		states = connectorStates(a.base)
	}
	list, err := a.base.connectorsView(p, states)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Mode != "off" && a.loginRunning(list[i].ID) {
			list[i].State = "wait"
		}
	}
	return map[string]any{"connectors": list, "may_add": p.ownConnectors()}, nil
}

type capRequest struct {
	ID          string            `json:"id"`
	Mode        string            `json:"mode"`
	Folder      string            `json:"folder"`
	Name        string            `json:"name"` // a skill's new name
	Description *string           `json:"description"`
	Key         string            `json:"key"`
	Session     string            `json:"session"` // the choice of a chat (faehigkeiten_chat.go)
	On          *bool             `json:"on"`
	Reset       bool              `json:"reset"`
	Values      map[string]string `json:"values"` // a skill's access data (skills/access)
	Fragen      bool              `json:"fragen"` // skills/zugriff: have macOS ask now
	connectorFields
}

// capAction: POST /api/skills/<what> and /api/connectors/<what> with {"cap": {…}}. Whatever
// changed is told to the window (event »faehigkeiten«), which loads both lists anew.
func (a *appServer) capAction(path string, raw json.RawMessage) (any, error) {
	e, p := a.base, a.capPolicy()
	var r capRequest
	if len(raw) > 0 && json.Unmarshal(raw, &r) != nil {
		return nil, errors.New("ungültige Anfrage")
	}
	if r.Description != nil {
		r.connectorFields.Description = *r.Description
	}
	ok := map[string]any{"ok": true}
	changed := func(id string, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(path, "connectors/") {
			forgetEvents()
			// An agent that starts on an event of this connector follows (agents_sync.go).
			if (path == "connectors/mode" || path == "connectors/remove") && e.eventUses(r.ID) {
				go func() { e.syncLocal(); a.broadcast(event{"agentdefs", nil}) }()
			}
		}
		a.broadcast(event{"faehigkeiten", nil})
		if id != "" {
			ok["id"] = id
		}
		return ok, nil
	}
	// A skill changed: the rules of opencode.json follow (gone: names that are no more).
	skill := func(id string, err error, gone ...string) (any, error) {
		if err == nil {
			_, err = e.syncCaps(p, gone, nil)
		}
		return changed(id, err)
	}
	switch path {
	case "skills/mode":
		return skill("", e.skillMode(r.ID, r.Mode, p))
	case "skills/add":
		id, err := e.skillAdd(r.Folder)
		return skill(id, err)
	case "skills/save":
		id, err := e.skillSave(r.ID, r.Name, r.Description)
		if id != r.ID {
			return skill(id, err, r.ID)
		}
		return skill(id, err)
	case "skills/remove":
		return skill("", e.skillRemove(r.ID), r.ID)
	case "skills/access":
		return changed("", e.skillAccess(r.ID, r.Values))
	case "skills/zugriff":
		if !e.mailAccessShown(r.ID) {
			return nil, errors.New("unbekannt")
		}
		return e.mailAccess(r.Fragen)
	case "skills/zugriff-einstellungen":
		if !e.mailAccessShown(r.ID) {
			return nil, errors.New("unbekannt")
		}
		return ok, e.mailDataSettings()
	case "skills/chat", "connectors/chat":
		return a.chatCaps(strings.TrimSuffix(path, "/chat"), r)
	case "connectors/login":
		return ok, a.connectorLogin(r.ID)
	case "connectors/logout":
		return changed("", a.connectorLogout(r.ID))
	case "skills/open", "skills/edit":
		_, dir, err := e.ownSkill(r.ID)
		if err != nil {
			return nil, err
		}
		if path == "skills/open" {
			err = e.openURL(fileURI(dir))
		} else {
			err = e.openFile(filepath.Join(dir, "SKILL.md"))
		}
		if err != nil {
			return nil, errors.New(capFailed)
		}
		return ok, nil
	case "connectors/mode":
		return changed("", e.connectorMode(r.ID, r.Mode, p))
	case "connectors/add":
		return changed(e.connectorAdd(r.connectorFields, p))
	case "connectors/save":
		return changed(r.ID, e.connectorSave(r.ID, r.connectorFields, p))
	case "connectors/remove":
		return changed("", e.connectorRemove(r.ID, p))
	case "connectors/key":
		return changed("", e.connectorKey(r.ID, r.Key, p))
	case "connectors/access":
		return changed("", e.connectorAccess(r.ID, r.Values, p))
	case "connectors/reconnect":
		return changed("", a.connectorReconnect(r.ID))
	}
	return nil, errors.New("unbekannt")
}
