package main

// Projects (operator, 2026-12-23): a named preset of everything the bar above a chat sets – the
// working folder, further folders, skills, connectors, knowledge, »DSGVO«, »Belege« – plus the
// model and how much it thinks. A new chat in a project starts with these settings and may then be
// changed like any other; changing the project later changes no chat that exists. One project may
// be the default: »Neuer Chat« then starts there. Without one, a new chat is what it always was.
//
//   - Kept in ~/.brain-setup/projekte.json, which no chat may write (src/konfig.js) – a project
//     releases folders. A file that cannot be read is never written over.
//   - A chat knows its project by the metadata of its session (brainProject); a project that is
//     gone counts as none, so deleting one touches no chat and no file.
//   - Skills, connectors and knowledge hold only what the project decides differently from the
//     general setting ({name: on}); the rest follows the general setting, also later.
//   - A new chat gets folder, rules and model with the very call that creates it, so it never
//     exists without its restrictions. Knowledge, »DSGVO« and »Belege« live elsewhere and follow
//     before the window gets the chat; what fails is said (hinweise), never swallowed.
//   - The working folder of a new project is one of its own, <base>/Projekte/<name> (basisordner.go),
//     shared by its chats or with a folder of its own in it for each chat (PerChat); made when the project is saved, it keeps its name when the project
//     gets another one, and goes with it only while nothing is in it and no chat works there.
//   - For each of their teams the user gets a project named after it (ensureTeamProjects), the first
//     one as the default, each chat with a folder of its own. Without a team there is none; deleted or archived it does not come back.
//   - Archiving a project hides it with all its chats; restoring it brings back exactly the chats that
//     went with it. Deleting takes the project alone (its chats stay) or all its chats as well, the
//     archived ones too – each into the wastebasket like any deleted chat. The folder always stays.
//   - Moving a chat into another project (chat/projekt) only files it there. With `apply` it also
//     takes the project's settings over, including the folder (chat_umzug.go asks about files).

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	projectKey     = "brainProject" // in the metadata of a chat's session
	projectMax     = 200
	projectNameMax = 80
	projectTextMax = 500
	projectGone    = "Dieses Projekt gibt es nicht mehr."
)

type projectModel struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Name       string `json:"name,omitempty"`    // the display name: finds the successor when the id is gone
	Variant    string `json:"variant,omitempty"` // how much it thinks; "" = the model's standard
}

type project struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"beschreibung,omitempty"`
	Dir         string          `json:"ordner,omitempty"` // "" = a folder for each chat below <base>/Chats
	PerChat     bool            `json:"jeChat,omitempty"` // each chat in a new folder of its own in Dir
	Folders     []chatFolder    `json:"weitere,omitempty"`
	Model       *projectModel   `json:"modell,omitempty"`
	Skills      map[string]bool `json:"skills,omitempty"`
	Connectors  map[string]bool `json:"konnektoren,omitempty"`
	Knowledge   map[string]bool `json:"wissen,omitempty"`
	PII         string          `json:"dsgvo,omitempty"`  // "" general · ask · auto
	Belege      *bool           `json:"belege,omitempty"` // nil = general
	Archived    bool            `json:"archiviert,omitempty"`
	With        []string        `json:"mitarchiviert,omitempty"` // the chats archived with it
	OwnDir      bool            `json:"projektordner,omitempty"` // asked for when saving: make the project's own folder; not kept
}

type projectData struct {
	Default  string    `json:"standard,omitempty"`
	Teams    []string  `json:"teamprojekte,omitempty"` // the teams a project was made for: once each
	Projects []project `json:"projekte"`
}

func (d *projectData) find(id string) *project {
	for i := range d.Projects {
		if id != "" && d.Projects[i].ID == id {
			return &d.Projects[i]
		}
	}
	return nil
}

// active: the projects in use – a chat of an archived one counts as one without a project.
func (d *projectData) active() *projectData {
	out := &projectData{Default: d.Default, Projects: []project{}}
	for _, p := range d.Projects {
		if !p.Archived {
			out.Projects = append(out.Projects, p)
		}
	}
	return out
}

// ---- the file ----------------------------------------------------------------------------------

var projectLock sync.Mutex

func (e *env) projectFile() string { return filepath.Join(e.base, "projekte.json") }

func (e *env) loadProjects() (*projectData, error) {
	d := &projectData{Projects: []project{}}
	raw, err := os.ReadFile(e.projectFile())
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil || json.Unmarshal(raw, d) != nil {
		return nil, errors.New("Die Projekte sind gerade nicht lesbar.")
	}
	if d.Projects == nil {
		d.Projects = []project{}
	}
	if d.active().find(d.Default) == nil {
		d.Default = ""
	}
	return d, nil
}

func (e *env) changeProjects(change func(*projectData) error) (*projectData, error) {
	projectLock.Lock()
	defer projectLock.Unlock()
	d, err := e.loadProjects()
	if err != nil {
		return nil, err
	}
	if err := change(d); err != nil {
		return nil, err
	}
	sort.SliceStable(d.Projects, func(i, j int) bool {
		return strings.ToLower(d.Projects[i].Name) < strings.ToLower(d.Projects[j].Name)
	})
	return d, writeJSON(e.projectFile(), d)
}

func (e *env) project(id string) (*project, error) {
	d, err := e.loadProjects()
	if err != nil {
		return nil, err
	}
	if p := d.active().find(id); p != nil {
		return p, nil
	}
	return nil, errors.New(projectGone)
}

var (
	folderBad      = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)
	folderReserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)
)

// projectFolderName: the project's name as a folder every system takes.
func projectFolderName(name string) string {
	name = strings.Join(strings.Fields(folderBad.ReplaceAllString(name, " ")), " ")
	name = strings.Trim(name, ". ")
	if name == "" {
		return "Projekt"
	}
	if folderReserved.MatchString(name) {
		return name + " Projekt"
	}
	return name
}

// makeProjectDir makes the project's folder; one of that name that is there already belongs to
// somebody else (»Name (2)«) – an old project's files never turn up in a new one.
func (e *env) makeProjectDir(name string) (string, error) {
	base := filepath.Join(e.projectsHome(), projectFolderName(name))
	err := os.MkdirAll(e.projectsHome(), 0o755)
	for n, dir := 2, base; err == nil && n < 100; n++ {
		if err = os.Mkdir(dir, 0o755); err == nil {
			return dir, nil
		} else if os.IsExist(err) {
			if e.takeEmptyFolder(dir) { // left of a deleted project of that name (Windows)
				return dir, nil
			}
			dir, err = fmt.Sprintf("%s (%d)", base, n), nil
		}
	}
	return "", errors.New("Der Ordner für das Projekt ließ sich nicht anlegen.")
}

// projectDirThere: the project's folder can be worked in; its own one is made again when it is gone.
func (e *env) projectDirThere(dir string) bool {
	return dir == "" || isDir(dir) || (e.ownProjectDir(dir) && os.MkdirAll(dir, 0o755) == nil)
}

// ensureTeamProjects: a project with default settings for each of the user's teams, named after it –
// once per team, also for one that comes later. A project of that name stays as it is. The very
// first one becomes the default, unless the user has one.
func (a *appServer) ensureTeamProjects(u *userInfo) {
	if u == nil {
		return // not known (router away): asked again with the next status
	}
	e := a.base
	d, err := e.loadProjects()
	if err != nil {
		return
	}
	known := func(d *projectData, team string) bool {
		for _, t := range d.Teams {
			if strings.EqualFold(t, team) {
				return true
			}
		}
		return false
	}
	missing := []string{}
	for _, t := range u.Teams {
		t = strings.Join(strings.Fields(t), " ")
		if r := []rune(t); len(r) > projectNameMax {
			t = strings.TrimSpace(string(r[:projectNameMax]))
		}
		if t != "" && !known(d, t) {
			missing = append(missing, t)
		}
	}
	if len(missing) == 0 {
		return
	}
	made := []string{}
	_, err = e.changeProjects(func(d *projectData) error {
		first := len(d.Teams) == 0
		for _, team := range missing {
			if known(d, team) { // the router names a team twice
				continue
			}
			id := ""
			for _, p := range d.Projects {
				if strings.EqualFold(p.Name, team) {
					id = p.ID
				}
			}
			if id == "" {
				dir, err := e.makeProjectDir(team)
				if err != nil {
					return err
				}
				made = append(made, dir)
				if id, err = newProjectID(); err != nil {
					return err
				}
				d.Projects = append(d.Projects, project{ID: id, Name: team, Dir: dir, PerChat: true})
			}
			d.Teams = append(d.Teams, team)
			if first && d.Default == "" && d.active().find(id) != nil {
				d.Default = id
			}
			first = false
		}
		return nil
	})
	if err != nil {
		for _, dir := range made {
			e.dropIfEmpty(dir) // may be one taken again that opencode still watches
		}
		e.say("Projekte der Teams nicht angelegt: %v", err)
	}
}

func newProjectID() (string, error) {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "prj_" + hex.EncodeToString(raw), nil
}

// checkProject: what the window sent, cleaned; folders must exist and be such as a chat may get.
func (e *env) checkProject(p *project) error {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	p.Description = strings.TrimSpace(p.Description)
	if p.Name == "" {
		return errors.New("Bitte einen Namen angeben.")
	}
	if len([]rune(p.Name)) > projectNameMax {
		return fmt.Errorf("Der Name darf höchstens %d Zeichen haben.", projectNameMax)
	}
	if len([]rune(p.Description)) > projectTextMax {
		return fmt.Errorf("Die Beschreibung darf höchstens %d Zeichen haben.", projectTextMax)
	}
	if p.OwnDir {
		p.Dir = "" // made when everything else is right (saveProject)
	}
	if p.Dir = strings.TrimSpace(p.Dir); p.Dir != "" {
		p.Dir = filepath.Clean(e.expandHome(p.Dir))
		if p.Dir == filepath.Clean(e.home) {
			p.Dir = "" // never the whole personal folder (workDir)
			p.PerChat = false
		} else if !filepath.IsAbs(p.Dir) || !e.projectDirThere(p.Dir) {
			return fmt.Errorf("Ordner nicht gefunden: %s", p.Dir)
		}
	}
	seen, folders := map[string]bool{}, []chatFolder{}
	for _, f := range p.Folders {
		f.Path = filepath.Clean(e.expandHome(strings.TrimSpace(f.Path)))
		if !filepath.IsAbs(f.Path) || !isDir(f.Path) {
			return fmt.Errorf("Ordner nicht gefunden: %s", f.Path)
		}
		if f.Path == filepath.Clean(e.home) || filepath.Dir(f.Path) == f.Path {
			return errors.New("Den ganzen persönlichen Ordner oder ein ganzes Laufwerk gibt es nicht frei – bitte einen Ordner darin wählen.")
		}
		if key := strings.ToLower(f.Path); !seen[key] {
			seen[key] = true
			folders = append(folders, f)
		}
	}
	p.Folders = folders
	if p.PII != "ask" && p.PII != "auto" {
		p.PII = ""
	}
	if p.Model != nil && (p.Model.ID == "" || p.Model.ProviderID == "") {
		p.Model = nil
	}
	return nil
}

func (a *appServer) saveProject(p project) (project, error) {
	e := a.base
	if err := e.checkProject(&p); err != nil {
		return p, err
	}
	own, made := p.OwnDir, ""
	p.OwnDir = false
	_, err := e.changeProjects(func(d *projectData) error {
		for _, other := range d.Projects {
			if other.ID != p.ID && strings.EqualFold(other.Name, p.Name) {
				if other.Archived {
					return fmt.Errorf("Ein Projekt „%s“ liegt schon im Archiv.", other.Name)
				}
				return fmt.Errorf("Ein Projekt „%s“ gibt es schon.", other.Name)
			}
		}
		p.Archived, p.With = false, nil // only projekte/archivieren sets these
		if p.ID != "" && d.active().find(p.ID) == nil {
			return errors.New(projectGone)
		}
		if p.ID == "" && len(d.Projects) >= projectMax {
			return fmt.Errorf("Mehr als %d Projekte gehen nicht.", projectMax)
		}
		if own {
			dir, err := e.makeProjectDir(p.Name)
			if err != nil {
				return err
			}
			p.Dir, made = dir, dir
		}
		if p.ID != "" {
			*d.find(p.ID) = p
			return nil
		}
		id, err := newProjectID()
		if err != nil {
			return err
		}
		p.ID = id
		d.Projects = append(d.Projects, p)
		return nil
	})
	if err != nil && made != "" {
		e.dropIfEmpty(made)
	}
	return p, err
}

// ---- models ------------------------------------------------------------------------------------

type ocModel struct {
	ID         string          `json:"id"`
	ProviderID string          `json:"providerID"`
	Name       string          `json:"name"`
	Status     string          `json:"status"`
	Enabled    *bool           `json:"enabled"`
	Variants   json.RawMessage `json:"variants"`
}

// variants: the model's levels of thinking – a list of names, of {id}, or an object by name.
func (m ocModel) variants() []string {
	out := []string{}
	add := func(v string) {
		if v != "" && v != "default" {
			out = append(out, v)
		}
	}
	var list []json.RawMessage
	var object map[string]json.RawMessage
	if json.Unmarshal(m.Variants, &list) == nil {
		for _, raw := range list {
			var name string
			var item struct{ ID, Name string }
			if json.Unmarshal(raw, &name) == nil {
				add(name)
			} else if json.Unmarshal(raw, &item) == nil {
				if item.ID == "" {
					item.ID = item.Name
				}
				add(item.ID)
			}
		}
	} else if json.Unmarshal(m.Variants, &object) == nil {
		for name := range object {
			add(name)
		}
	}
	sort.Strings(out)
	return out
}

// Variables so that tests need not wait.
var modelWait, modelTries = 700 * time.Millisecond, 4

// ocModels: the models of the service in the manifest's order. Just started it answers with an empty
// list for a moment (measured with 2.6.4): asked again, and still empty is an error, not »no models«.
func (e *env) ocModels() ([]ocModel, error) {
	out := []ocModel{}
	for try := 0; len(out) == 0; try++ {
		if try == modelTries {
			return nil, errors.New("Die Modelle sind gerade nicht lesbar.")
		}
		if try > 0 {
			time.Sleep(modelWait)
		}
		var all []ocModel
		if err := e.oc("GET", "/api/model", nil, &all); err != nil {
			return nil, err
		}
		for _, m := range all {
			if m.ID != "" && m.Status != "disabled" && m.Status != "deprecated" && (m.Enabled == nil || *m.Enabled) {
				out = append(out, m)
			}
		}
	}
	rank := map[string]int{}
	for i, name := range modelOrder(e.configFile()) {
		rank[name] = i + 1
	}
	at := func(m ocModel) int {
		if r := rank[m.ProviderID+":"+m.ID]; r > 0 {
			return r
		}
		return len(rank) + 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		if at(out[i]) != at(out[j]) {
			return at(out[i]) < at(out[j])
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

var modelVersion = regexp.MustCompile(`\s+v?\d+(?:\.\d+)*\b`)

// modelFamily: the display name without its version (»Epos 5.3« → »epos«).
func modelFamily(name string) string {
	return strings.ToLower(strings.TrimSpace(modelVersion.ReplaceAllString(name, "")))
}

// asIs: the project's model as it was stored, when the list of models is not readable.
func (m *projectModel) asIs() map[string]string {
	out := map[string]string{"id": m.ID, "providerID": m.ProviderID}
	if m.Variant != "" {
		out["variant"] = m.Variant
	}
	return out
}

// pickModel: the project's model as the device has it now – itself, else the model of the same
// family (a new version); nil with a hint when there is none.
func pickModel(want *projectModel, models []ocModel) (map[string]string, string) {
	var hit *ocModel
	for i, m := range models {
		if m.ID == want.ID && m.ProviderID == want.ProviderID {
			hit = &models[i]
			break
		}
		if hit == nil && want.Name != "" && modelFamily(m.Name) == modelFamily(want.Name) {
			hit = &models[i]
		}
	}
	if hit == nil {
		name := want.Name
		if name == "" {
			name = want.ID
		}
		return nil, fmt.Sprintf("Das Modell „%s“ gibt es nicht mehr – der Chat nimmt das Standardmodell.", name)
	}
	out := map[string]string{"id": hit.ID, "providerID": hit.ProviderID}
	for _, v := range hit.variants() {
		if v == want.Variant {
			out["variant"] = v
		}
	}
	return out, ""
}

// ---- the settings of a project on a chat ---------------------------------------------------------

// projectRules: a session's rules with the project's folders, skills and connectors in place of the
// ones the chat had; the rules of others stay. choices: the skills and connectors there are, with
// their general setting (nil when it is not known: the project's choice is then written as it is).
func projectRules(rules []json.RawMessage, p *project, choices map[string][]chatCap, names map[string]map[string]bool) []json.RawMessage {
	for _, f := range folderRules(rules) {
		rules = withFolder(rules, f.Path, false, false, true)
	}
	for _, f := range p.Folders {
		if !f.Off {
			rules = withFolder(rules, f.Path, f.Write, f.Flat, false)
		}
	}
	for _, kind := range []string{"skills", "connectors"} {
		want := p.Skills
		if kind == "connectors" {
			want = p.Connectors
		}
		known := map[string]bool{}
		for name := range names[kind] {
			known[name] = true
		}
		for name := range want {
			known[name] = true
		}
		rules, _ = editRules(rules, kind, known, nil)
		preset, listed := map[string]bool{}, choices[kind] != nil
		for _, c := range choices[kind] {
			preset[c.Name] = c.Preset
		}
		for _, name := range sortedKeys(want) {
			general, there := preset[name]
			if listed && (!there || general == want[name]) {
				continue // gone, »Aus«, or what the general setting says anyway
			}
			raw, _ := json.Marshal(chatRule(kind, name, map[bool]string{true: "allow", false: "deny"}[want[name]]))
			rules = append(rules, raw)
		}
	}
	return rules
}

// projectChoices: what the rules need to know, and a hint for what the project switches on but this
// device no longer offers. all: also when the project says nothing (to take a chat's own choice away).
func (a *appServer) projectChoices(p *project, all bool) (map[string][]chatCap, map[string]map[string]bool, []string) {
	choices, names, hints := map[string][]chatCap{}, map[string]map[string]bool{}, []string{}
	for kind, want := range map[string]map[string]bool{"skills": p.Skills, "connectors": p.Connectors} {
		if len(want) == 0 && !all {
			continue
		}
		items, known, err := a.chatChoices(kind)
		if err != nil {
			continue // the project's choice is written as it is: a lock never gets lost
		}
		choices[kind], names[kind] = items, known
		there := map[string]bool{}
		for _, c := range items {
			there[c.Name] = true
		}
		for _, name := range sortedKeys(want) {
			if want[name] && !there[name] {
				hints = append(hints, fmt.Sprintf("„%s“ gibt es nicht mehr oder ist ausgeschaltet.", name))
			}
		}
	}
	sort.Strings(hints)
	return choices, names, hints
}

func projectMeta(meta map[string]any, p *project, folders bool) map[string]any {
	out := map[string]any{}
	for k, v := range meta {
		out[k] = v
	}
	out[projectKey] = ""
	if p != nil {
		out[projectKey] = p.ID
	}
	if folders {
		off := []any{}
		for _, f := range p.Folders {
			if f.Off {
				off = append(off, map[string]any{"path": f.Path, "write": f.Write, "flat": f.Flat})
			}
		}
		if len(off) > 0 || out[foldersOffKey] != nil {
			out[foldersOffKey] = off
		}
	}
	return out
}

// ownFolders: each chat of the project gets a new folder; chatParent: below this one.
func (p *project) ownFolders() bool { return p.PerChat || p.Dir == "" }

func (e *env) chatParent(p *project) string {
	if p.Dir == "" {
		return e.chatsHome()
	}
	return p.Dir
}

// newProjectChat: an empty chat with the project's settings.
func (a *appServer) newProjectChat(id string) (string, string, []string, error) {
	e := a.base
	p, err := e.project(id)
	if err != nil {
		return "", "", nil, err
	}
	if !e.projectDirThere(p.Dir) {
		return "", "", nil, fmt.Errorf("Der Ordner des Projekts „%s“ ist nicht mehr da: %s", p.Name, p.Dir)
	}
	choices, names, hints := a.projectChoices(p, false)
	create := map[string]any{"metadata": projectMeta(nil, p, true)}
	if rules := projectRules(nil, p, choices, names); len(rules) > 0 {
		create["permissions"] = rules
	}
	if p.Model != nil {
		model, hint := p.Model.asIs(), ""
		if models, err := e.ocModels(); err == nil {
			model, hint = pickModel(p.Model, models)
		}
		if model != nil {
			create["model"] = model
		} else {
			hints = append(hints, hint)
		}
	}
	dir := p.Dir
	if p.ownFolders() {
		dir, err = e.ownChatDirIn(e.chatParent(p))
	}
	if err != nil {
		return "", "", nil, err
	}
	create["location"] = map[string]string{"directory": dir}
	var s ocSession
	if err := e.oc("POST", "/api/session", create, &s); err != nil {
		if p.ownFolders() {
			e.dropIfEmpty(dir) // the folder made for this chat, still empty
		}
		return "", "", nil, err
	}
	a.chat.mu.Lock()
	a.chat.fresh[s.ID] = true
	a.chat.mu.Unlock()
	hints = append(hints, a.projectElsewhere(s.ID, dir, p, false)...)
	return s.ID, dir, hints, nil
}

// projectElsewhere sets what a session does not hold: knowledge, »DSGVO«, »Belege«. reset: the chat
// had settings of its own – what the project leaves to the general setting goes back to it.
func (a *appServer) projectElsewhere(id, dir string, p *project, reset bool) []string {
	hints := []string{}
	if reset || len(p.Knowledge) > 0 {
		failed := false
		if reset {
			if _, err := a.wissenOfChat(wissenRequest{Session: id, Dir: dir, Reset: true}); err != nil {
				failed = len(p.Knowledge) > 0 // without knowledge on the device there is nothing to reset
			}
		}
		for _, name := range sortedKeys(p.Knowledge) {
			if _, err := a.wissenOfChat(wissenRequest{Session: id, Dir: dir, Set: name, On: p.Knowledge[name]}); err != nil {
				failed = true
			}
		}
		if failed {
			hints = append(hints, "Das Wissen des Projekts ließ sich nicht ganz einstellen – bitte oben unter »Wissen« prüfen.")
		}
	}
	if a.piiSettings()["mode"] && (p.PII != "" || reset) {
		if err := a.projectPII(id, p.PII); err != nil {
			hints = append(hints, "Die DSGVO-Einstellung des Projekts ließ sich nicht setzen – bitte oben unter »DSGVO« prüfen.")
		}
	}
	if p.Belege != nil || reset {
		general := a.base.readBelSwitch().Vorgabe != belNever
		on := general
		if p.Belege != nil {
			on = *p.Belege
		}
		if _, ok := a.belSwitchSet(id, on, ""); !ok {
			hints = append(hints, "Die Belegprüfung des Projekts ließ sich nicht setzen – bitte oben unter »Belege« prüfen.")
		}
	}
	return hints
}

// projectPII sets the chat's mode; "" (the general setting) only changes a chat that chose another.
func (a *appServer) projectPII(id, mode string) error {
	if mode == "" {
		mode = "ask"
		if a.piiSettings()["chatAuto"] {
			mode = "auto"
		}
		if now, err := a.base.chatPIIMode(id); err != nil || now == "" || now == mode {
			return err
		}
	}
	return a.base.piiService("PUT", "/v1/sessions/"+url.PathEscape(id)+"/mode", map[string]string{"mode": mode}, nil)
}

// chatPIIMode: the chat's own choice, "" when it follows the general setting.
func (e *env) chatPIIMode(id string) (string, error) {
	var res struct {
		Mode   string `json:"mode"`
		Chosen *bool  `json:"chosen"`
	}
	if err := e.piiService("GET", "/v1/sessions/"+url.PathEscape(id)+"/mode", nil, &res); err != nil {
		return "", err
	}
	if res.Chosen != nil && !*res.Chosen {
		return "", nil
	}
	return res.Mode, nil
}

// piiService: one call of this program to the PII service (the window's go through piiCall).
func (e *env) piiService(method, path string, body, out any) error {
	o := e.piiOptions()
	if o.URL == "" || o.Key == "" {
		return errors.New("Der PII-Schutz ist auf diesem Gerät nicht eingerichtet.")
	}
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequest(method, o.URL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+o.Key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return errors.New("Der PII-Dienst ist gerade nicht erreichbar.")
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("Der PII-Dienst antwortet mit %d.", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

type projectSession struct {
	ocSession
	Permissions []json.RawMessage `json:"permissions"`
	Model       *projectModel     `json:"model"`
}

// chatToProject files the chat under the project ("" = none); apply: with the project's settings.
// The answer has `ask` when the chat has files in its folder and `files` does not say what to do
// with them (as chat/move) – nothing has happened then.
func (a *appServer) chatToProject(id, to string, apply bool, files string) (map[string]any, int, error) {
	e := a.base
	if !chatSession.MatchString(id) {
		return nil, 400, errors.New("unbekannt")
	}
	var p *project
	if to != "" {
		var err error
		if p, err = e.project(to); err != nil {
			return nil, 404, err
		}
	}
	var s projectSession
	path := "/api/session/" + url.PathEscape(id)
	if err := e.oc("GET", path, nil, &s); err != nil {
		return nil, 502, err
	}
	if p == nil || !apply {
		if err := e.oc("PATCH", path, map[string]any{"metadata": projectMeta(s.Metadata, p, false)}, nil); err != nil {
			return nil, 502, err
		}
		return map[string]any{"directory": s.dir(), "hinweise": []string{}}, 200, nil
	}
	// the folder first: it may ask, or refuse while the chat works
	dir, released := s.dir(), ""
	target, own := p.Dir, p.ownFolders()
	there := dir != "" && strings.EqualFold(filepath.Clean(target), filepath.Clean(dir))
	if own { // it has one already
		there = e.ownChatFolder(dir) && strings.EqualFold(filepath.Dir(filepath.Clean(dir)), e.chatParent(p))
	}
	hints := []string{}
	if !there {
		if !e.projectDirThere(target) {
			return nil, 400, fmt.Errorf("Der Ordner des Projekts „%s“ ist nicht mehr da: %s", p.Name, target)
		}
		if own && files == "" {
			// asked before a folder is made for the chat
			if plan := e.chatMovePlan(id, dir, filepath.Join(e.chatParent(p), "neu")); len(plan.results) > 0 || plan.workFiles > 0 {
				return map[string]any{"ask": chatMoveAsk{Results: len(plan.results), Work: plan.workFiles}}, 200, nil
			}
		}
		if own {
			var err error
			if target, err = e.ownChatDirIn(e.chatParent(p)); err != nil {
				return nil, 500, err
			}
		}
		moved, code, err := a.moveChat(id, target, files)
		if err != nil {
			if own {
				e.dropIfEmpty(target)
			}
			return nil, code, err
		}
		if moved.Ask != nil {
			return map[string]any{"ask": moved.Ask}, 200, nil
		}
		dir, released = target, moved.Released
		if moved.Problem != "" {
			hints = append(hints, moved.Problem+".")
		}
	}
	choices, names, more := a.projectChoices(p, true)
	hints = append(hints, more...)
	with := *p
	if released != "" { // »Liegen lassen«: the old folder stays readable
		with.Folders = append(append([]chatFolder{}, p.Folders...), chatFolder{Path: released})
		for _, f := range p.Folders {
			if strings.EqualFold(filepath.Clean(f.Path), filepath.Clean(released)) {
				with.Folders = p.Folders
			}
		}
	}
	for _, one := range append([]string{id}, e.subSessions(id)...) {
		var t projectSession
		at := "/api/session/" + url.PathEscape(one)
		err := e.oc("GET", at, nil, &t)
		if err == nil {
			body := map[string]any{"permissions": projectRules(t.Permissions, &with, choices, names)}
			if one == id {
				body["metadata"] = projectMeta(t.Metadata, &with, true)
			}
			err = e.oc("PATCH", at, body, nil)
		}
		if err != nil && one == id {
			return nil, 502, err
		} else if err != nil {
			hints = append(hints, childFailed)
		}
	}
	if hint := a.projectModelOn(path, p); hint != "" {
		hints = append(hints, hint)
	}
	hints = append(hints, a.projectElsewhere(id, dir, p, true)...)
	return map[string]any{"directory": dir, "hinweise": hints}, 200, nil
}

// projectModelOn gives a chat the project's model, or the standard one when the project names none.
func (a *appServer) projectModelOn(path string, p *project) string {
	e := a.base
	var model map[string]string
	hint := ""
	if p.Model != nil {
		model = p.Model.asIs()
		if models, err := e.ocModels(); err == nil {
			model, hint = pickModel(p.Model, models)
		}
	}
	if model == nil {
		var def ocModel
		if e.oc("GET", "/api/model/default", nil, &def) != nil || def.ID == "" {
			return hint
		}
		model = map[string]string{"id": def.ID, "providerID": def.ProviderID}
	}
	if e.oc("POST", path+"/model", map[string]any{"model": model}, nil) != nil {
		return "Das Modell des Projekts ließ sich nicht setzen."
	}
	return hint
}

// projectFromChat: a chat's settings as a draft of a project – without a name; the window asks for
// it. A folder the chat got for itself is no choice of the user: the project gives each chat its own.
func (a *appServer) projectFromChat(id string) (*project, []string, error) {
	e := a.base
	if !chatSession.MatchString(id) {
		return nil, nil, errors.New("unbekannt")
	}
	var s projectSession
	if err := e.oc("GET", "/api/session/"+url.PathEscape(id), nil, &s); err != nil {
		return nil, nil, err
	}
	p, hints := &project{Folders: chatFolderList(s.Permissions, s.Metadata)}, []string{}
	if dir := s.dir(); e.ownChatFolder(dir) {
		p.PerChat = true
	} else if dir != "" && filepath.Clean(dir) != filepath.Clean(e.home) {
		p.Dir = dir
	}
	if s.Model != nil && s.Model.ID != "" {
		p.Model = &projectModel{ID: s.Model.ID, ProviderID: s.Model.ProviderID, Variant: strings.TrimPrefix(s.Model.Variant, "default")}
		if models, err := e.ocModels(); err == nil {
			for _, m := range models {
				if m.ID == p.Model.ID && m.ProviderID == p.Model.ProviderID {
					p.Model.Name = m.Name
				}
			}
		}
	}
	for kind, set := range map[string]*map[string]bool{"skills": &p.Skills, "connectors": &p.Connectors} {
		res, err := a.chatCaps(kind, capRequest{Session: id})
		if err != nil {
			hints = append(hints, map[string]string{"skills": "Die Skills", "connectors": "Die Konnektoren"}[kind]+" des Chats waren nicht lesbar – bitte hier wählen.")
			continue
		}
		*set = map[string]bool{}
		for _, c := range res.(map[string]any)["items"].([]chatCap) {
			if c.On != c.Preset {
				(*set)[c.Name] = c.On
			}
		}
	}
	if list, err := a.chatKnowledge(id, s.dir()); err == nil {
		p.Knowledge = map[string]bool{}
		for _, c := range list {
			if c.On != c.Preset {
				p.Knowledge[c.Name] = c.On
			}
		}
	} else if !errors.Is(err, errWikiMissing) {
		hints = append(hints, "Das Wissen des Chats war nicht lesbar – bitte hier wählen.")
	}
	if a.piiSettings()["mode"] {
		mode, err := e.chatPIIMode(id)
		if err != nil {
			hints = append(hints, "Die DSGVO-Einstellung des Chats war nicht lesbar – bitte hier wählen.")
		}
		p.PII = mode
	}
	if on, ok := e.readBelSwitch().Chats[id]; ok {
		p.Belege = &on
	}
	sort.Strings(hints)
	return p, hints, nil
}

type knowledgeItem struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	On          bool   `json:"on"`
	Preset      bool   `json:"preset"`
}

func (a *appServer) chatKnowledge(id, dir string) ([]knowledgeItem, error) {
	view, err := a.wissenOfChat(wissenRequest{Session: id, Dir: dir})
	if err != nil {
		return nil, err
	}
	var res struct {
		Collections []knowledgeItem `json:"collections"`
	}
	raw, _ := json.Marshal(view)
	return res.Collections, json.Unmarshal(raw, &res)
}

// projectOptions: what the project's page offers to choose from, each with its general setting.
func (a *appServer) projectOptions(dir string) map[string]any {
	models := []map[string]any{}
	list, err := a.base.ocModels()
	for _, m := range list {
		models = append(models, map[string]any{"id": m.ID, "providerID": m.ProviderID, "name": m.Name, "variants": m.variants()})
	}
	pii := a.piiSettings()
	out := map[string]any{"modelle": models, "dsgvo": pii["mode"], "dsgvoAuto": pii["chatAuto"], "belege": a.base.readBelSwitch().Vorgabe}
	missing := []string{}
	if err != nil {
		missing = append(missing, "Modelle")
	}
	for _, kind := range [][2]string{{"skills", "Skills"}, {"connectors", "Konnektoren"}} {
		items, _, err := a.chatChoices(kind[0])
		if err != nil {
			items, missing = []chatCap{}, append(missing, kind[1])
		}
		out[kind[0]] = items
	}
	// no chat has this name: the answer is the preset
	if !filepath.IsAbs(dir) {
		dir = ""
	}
	know, err := a.chatKnowledge("projekt-vorgabe", dir)
	if know == nil {
		know = []knowledgeItem{}
	}
	if err != nil && !errors.Is(err, errWikiMissing) {
		missing = append(missing, "Wissen")
	}
	out["wissen"], out["fehlt"] = know, missing
	return out
}

// ---- archiving and deleting a project with its chats ---------------------------------------------

// projectChats: every chat of the project, also beyond the first page: those in the list, and the
// archived ones.
func (e *env) projectChats(id string) (open, archived []ocSession, err error) {
	if id == "" {
		return nil, nil, errors.New(projectGone)
	}
	for _, kind := range []string{"false", "true"} {
		at, seen := "/api/session?limit=400&order=desc&archived="+kind+"&parentID=null", map[string]bool{}
		for at != "" {
			var page struct {
				Data   []ocSession `json:"data"`
				Cursor struct {
					Next string `json:"next"`
				} `json:"cursor"`
			}
			if err := e.ocRaw("GET", at, &page); err != nil {
				return nil, nil, err
			}
			at = ""
			for _, s := range page.Data {
				if seen[s.ID] {
					continue
				}
				seen[s.ID] = true
				if page.Cursor.Next != "" { // only while a page brings something new
					at = "/api/session?limit=400&cursor=" + url.QueryEscape(page.Cursor.Next)
				}
				if mine, _ := s.Metadata[projectKey].(string); s.ParentID != "" || mine != id {
					continue
				}
				if kind == "true" {
					archived = append(archived, s)
				} else {
					open = append(open, s)
				}
			}
		}
	}
	return open, archived, nil
}

func (a *appServer) archiveProject(id string, on bool) (map[string]any, error) {
	e := a.base
	d, err := e.loadProjects()
	if err != nil {
		return nil, err
	}
	p := d.find(id)
	if p == nil {
		return nil, errors.New(projectGone)
	}
	open, archived, err := e.projectChats(id)
	if err != nil {
		return nil, err
	}
	list, with := open, map[string]bool{}
	if !on {
		for _, one := range p.With {
			with[one] = true
		}
		list = []ocSession{}
		for _, s := range archived {
			if with[s.ID] {
				list = append(list, s)
			}
		}
	}
	went, refused := []string{}, []string{}
	for _, s := range list {
		if e.oc("PATCH", "/api/session/"+url.PathEscape(s.ID), map[string]any{"archived": on}, nil) != nil {
			refused = append(refused, s.ID)
			continue
		}
		went = append(went, s.ID)
	}
	// one that is gone meanwhile did not fail: the window discards an empty chat as it leaves it
	// (win-test, Beta 286: »1 Chat ließen sich nicht archivieren«)
	failed := 0
	if len(refused) > 0 {
		there := map[string]bool{}
		a, b, err := e.projectChats(id)
		for _, s := range append(a, b...) {
			there[s.ID] = true
		}
		for _, one := range refused {
			if err != nil || there[one] {
				failed++
			}
		}
	}
	_, err = e.changeProjects(func(d *projectData) error {
		p := d.find(id)
		if p == nil {
			return errors.New(projectGone)
		}
		if on && p.Archived {
			went = append(went, p.With...)
		}
		p.Archived, p.With = on, nil
		if on {
			p.With = went
			if d.Default == id {
				d.Default = ""
			}
		}
		return nil
	})
	return map[string]any{"chats": len(list) - len(refused), "fehler": failed}, err
}

// deleteProject: the project alone (how nil), or with all its chats as chat/delete does it. While
// one of them works nothing is deleted; when one cannot go, the project stays with it.
func (a *appServer) deleteProject(id string, how *chatDeleteHow) (map[string]any, error) {
	e := a.base
	out := map[string]any{"chats": 0, "fehler": 0, "probleme": []string{}}
	if how != nil {
		if d, err := e.loadProjects(); err != nil {
			return nil, err
		} else if d.find(id) == nil {
			return nil, errors.New(projectGone)
		}
		open, archived, err := e.projectChats(id)
		if err != nil {
			return nil, err
		}
		all, runs := append(open, archived...), a.allRuns()
		for _, s := range all {
			if e.chatBusy(s.ID, e.subSessions(s.ID), runs) != "" {
				return nil, fmt.Errorf("Der Chat „%s“ arbeitet gerade. Bitte warten, bis er fertig ist – es wurde nichts gelöscht.", projectChatTitle(s))
			}
		}
		gone, problems := 0, []string{}
		for _, s := range all {
			done, err := e.deleteChat(s.ID, *how, runs)
			if err != nil {
				problems = append(problems, fmt.Sprintf("„%s“: %v", projectChatTitle(s), err))
				continue
			}
			gone++
			for _, text := range done.Problems {
				problems = append(problems, fmt.Sprintf("„%s“: %s.", projectChatTitle(s), text))
			}
		}
		out["chats"], out["fehler"], out["probleme"] = gone, len(all)-gone, problems
		if gone < len(all) {
			return out, nil
		}
	}
	dir := ""
	_, err := e.changeProjects(func(d *projectData) error {
		kept := []project{}
		for _, p := range d.Projects {
			if p.ID != id {
				kept = append(kept, p)
			}
		}
		if p := d.find(id); p != nil && e.ownProjectDir(p.Dir) {
			dir = p.Dir
			for _, other := range kept {
				if strings.EqualFold(other.Dir, dir) {
					dir = ""
				}
			}
		}
		d.Projects = kept
		if d.Default == id {
			d.Default = ""
		}
		return nil
	})
	if err == nil && dir != "" && !e.chatsWorkIn(dir) {
		e.dropIfEmpty(dir)
	}
	return out, err
}

// chatsWorkIn: a chat – in a project or not, archived or not – has this folder or one in it; also
// when that is not known.
func (e *env) chatsWorkIn(dir string) bool {
	all, err := e.allChats()
	if err != nil || len(all) >= 400 { // allChats sees one page
		return true
	}
	at := strings.ToLower(filepath.Clean(dir))
	for _, s := range all {
		if d := strings.ToLower(filepath.Clean(s.dir())); d == at || strings.HasPrefix(d, at+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func projectChatTitle(s ocSession) string {
	if s.Title == "" {
		return "Ohne Titel"
	}
	return truncate(s.Title, 80)
}

// archivedProjects: for the page »Archiv«, with how many of the archived chats belong to each.
func (e *env) archivedProjects(chats []ocSession) []map[string]any {
	out := []map[string]any{}
	d, err := e.loadProjects()
	if err != nil {
		return out
	}
	count := map[string]int{}
	for _, s := range chats {
		id, _ := s.Metadata[projectKey].(string)
		count[id]++
	}
	for _, p := range d.Projects {
		if p.Archived {
			out = append(out, map[string]any{"id": p.ID, "name": p.Name, "beschreibung": p.Description, "chats": count[p.ID]})
		}
	}
	return out
}

// ---- the window's calls --------------------------------------------------------------------------

func (a *appServer) projectAction(w http.ResponseWriter, path string, req request) {
	e := a.base
	done := func(v any, err error) {
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		answer(w, 200, v)
	}
	switch path {
	case "projekte/optionen":
		answer(w, 200, a.projectOptions(strings.TrimSpace(req.Dir)))
	case "projekte/speichern":
		var p project
		if json.Unmarshal(req.Projekt, &p) != nil {
			fail(w, 400, "unbekannt")
			return
		}
		saved, err := a.saveProject(p)
		done(map[string]any{"projekt": saved}, err)
	case "projekte/standard":
		_, err := e.changeProjects(func(d *projectData) error {
			if req.ID != "" && d.active().find(req.ID) == nil {
				return errors.New(projectGone)
			}
			d.Default = req.ID
			return nil
		})
		done(map[string]bool{"ok": true}, err)
	case "projekte/loeschen":
		out, err := a.deleteProject(req.ID, req.Delete)
		done(out, err)
	case "projekte/archivieren":
		out, err := a.archiveProject(req.ID, req.On)
		done(out, err)
	case "projekte/chats":
		open, archived, err := e.projectChats(req.ID)
		done(map[string]int{"chats": len(open), "archiviert": len(archived)}, err)
	case "projekte/ordner":
		p, err := e.project(req.ID)
		if err == nil && (p.Dir == "" || !isDir(p.Dir)) {
			err = errors.New("Der Ordner des Projekts ist nicht mehr da.")
		}
		if err == nil {
			err = e.openURL("file://" + filepath.ToSlash(p.Dir))
		}
		done(map[string]bool{"ok": true}, err)
	case "projekte/aus-chat":
		p, hints, err := a.projectFromChat(req.ID)
		done(map[string]any{"projekt": p, "hinweise": hints}, err)
	case "chat/projekt":
		out, code, err := a.chatToProject(req.ID, req.Project, req.Apply, req.Files)
		if err != nil {
			fail(w, code, err.Error())
			return
		}
		answer(w, 200, out)
	default:
		fail(w, 404, "unbekannt")
	}
}
