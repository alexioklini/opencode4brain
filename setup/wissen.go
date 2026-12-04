package main

// »Wissen« in the app: the wikis and corpora of the plugin opencode-wiki (docs/wiki.md). The app
// keeps no logic of its own about them: everything goes through wiki.py, the copy the plugin
// installs for the agent, with --json. What the LLM does in a chat with /wiki and the skill, the
// app does with buttons – on the same files. Writing pages stays with the LLM: the app opens a chat.
//
// A corpus can be brought up to date regularly: an opencode automation runs
// »brain-setup wissen sync <name>« on a schedule (no model, no chat; agents_sync.go keeps it).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// wikiSchedule: a corpus kept up to date on a schedule, kept in the file of own agents.
type wikiSchedule struct {
	Name     string         `json:"name"`
	Schedule *agentSchedule `json:"schedule"`
}

var wikiNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// wikiTag marks the automation that keeps a corpus up to date: »(brain-wiki <hash>@s)«.
var wikiTag = regexp.MustCompile(`\(brain-wiki ([a-z0-9]+)@([0-9a-z-]+)\)$`)

func wikiAutomationName(name string) string {
	h := fnv.New32a()
	h.Write([]byte(name))
	return fmt.Sprintf("Brain-Agent Wissen %s abgleichen (brain-wiki %08x@s)", name, h.Sum32())
}

// wikiScript: wiki.py as the plugin installed it for the agent.
func (e *env) wikiScript() string {
	return filepath.Join(e.configDir(), "skills", "llm-wiki", "scripts", "wiki.py")
}

// wikiPython: the interpreter of the shared Python environment of opencode4brain, else a Python
// 3.10 or newer from the search path.
func (e *env) wikiPython() ([]string, error) {
	base := filepath.Join(e.configDir(), "python-env")
	if runtime.GOOS == "windows" && os.Getenv("APPDATA") != "" && e.configDirOverride == "" {
		base = filepath.Join(os.Getenv("APPDATA"), "opencode", "python-env")
	}
	venv := filepath.Join(base, "venv", "bin", "python")
	if runtime.GOOS == "windows" {
		venv = filepath.Join(base, "venv", "Scripts", "python.exe")
	}
	if exists(venv) {
		return []string{venv}, nil
	}
	tries := [][]string{{"python3"}, {"python"}}
	if runtime.GOOS == "windows" {
		tries = [][]string{{"python"}, {"py", "-3"}, {"python3"}}
	}
	for _, t := range tries {
		path, err := exec.LookPath(t[0])
		if err != nil {
			for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(e.home, ".local", "bin")} {
				if p := filepath.Join(dir, t[0]); runtime.GOOS != "windows" && exists(p) {
					path, err = p, nil
					break
				}
			}
		}
		if err != nil {
			continue
		}
		check := append(append([]string{}, t[1:]...), "-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)")
		if _, err := e.run(8*time.Second, path, check...); err == nil {
			return append([]string{path}, t[1:]...), nil
		}
	}
	return nil, errors.New("Für „Wissen“ fehlt Python 3.10 oder neuer auf diesem Rechner.")
}

// wikiCmd prepares a call of wiki.py.
func (e *env) wikiCmd(ctx context.Context, args ...string) (*exec.Cmd, error) {
	script := e.wikiScript()
	if !exists(script) {
		return nil, errors.New("Das Wiki ist auf diesem Rechner noch nicht eingerichtet. Bitte die Desktop-App einmal starten und danach erneut versuchen.")
	}
	py, err := e.wikiPython()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, py[0], append(append(py[1:], script), args...)...)
	hideWindow(cmd)
	cmd.Dir = e.home
	env := append(os.Environ(), "PYTHONUTF8=1")
	if e.configDirOverride != "" {
		env = append(env, "LLM_WIKI_REGISTRY="+filepath.Join(e.configDir(), "llm-wiki.json"))
	}
	cmd.Env = env
	return cmd, nil
}

// wikiCall runs wiki.py and returns its standard output. A failure carries wiki.py's own last
// line (»wiki: …«), without the prefix.
func (e *env) wikiCall(timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd, err := e.wikiCmd(ctx, args...)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("Das Wiki hat nicht rechtzeitig geantwortet.")
	}
	if err != nil {
		return nil, wikiError(stderr.String(), stdout.String())
	}
	return stdout.Bytes(), nil
}

func (e *env) wikiJSON(timeout time.Duration, out any, args ...string) error {
	data, err := e.wikiCall(timeout, append(args, "--json")...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("Unerwartete Antwort des Wikis: %v", err)
	}
	return nil
}

// wikiError: the last line wiki.py printed, in a form for the user.
func wikiError(stderr, stdout string) error {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		lines = strings.Split(strings.TrimSpace(stdout), "\n")
		last = strings.TrimSpace(lines[len(lines)-1])
	}
	last = strings.TrimPrefix(strings.TrimPrefix(last, "wiki: "), "error: ")
	switch {
	case last == "":
		return errors.New("Das Wiki meldet einen Fehler.")
	case strings.Contains(last, "permission") || strings.Contains(last, "not allowed") || strings.Contains(last, "denied"):
		return errors.New("Dafür fehlt dir hier das Recht.")
	case strings.Contains(last, "unknown wiki") || strings.Contains(last, "not registered") || strings.Contains(last, "no wiki named"):
		return errors.New("Diesen Eintrag gibt es nicht mehr.")
	}
	if len(last) > 300 {
		last = last[:300] + "…"
	}
	return errors.New(last)
}

// ---- jobs: an import or a sync can take minutes; it runs in the background ----------------

type wikiJob struct {
	Name    string `json:"name"`
	What    string `json:"what"` // create | import | sync
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	File    string `json:"file,omitempty"`
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
	Result  any    `json:"result,omitempty"`
	Ended   string `json:"ended,omitempty"`
}

type wikiJobs struct {
	mu   sync.Mutex
	jobs map[string]*wikiJob
}

func (j *wikiJobs) list() []wikiJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := []wikiJob{}
	for _, x := range j.jobs {
		out = append(out, *x)
	}
	return out
}

func (j *wikiJobs) busy(name string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	x := j.jobs[name]
	return x != nil && x.Running
}

var progressLine = regexp.MustCompile(`^\[\s*(\d+)/\s*(\d+)\]\s+\S+\s+(.*?)(\s+\(.*\))?$`)

// wikiProgress runs wiki.py with -v and reports »[ n/ total] what file« lines as it goes.
func (e *env) wikiProgress(timeout time.Duration, step func(done, total int, file string), args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd, err := e.wikiCmd(ctx, append(args, "--json", "-v")...)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	var tail []string
	cmd.Stdout = &stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	scan := bufio.NewScanner(pipe)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		line := scan.Text()
		if m := progressLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			done, _ := strconv.Atoi(m[1])
			total, _ := strconv.Atoi(m[2])
			step(done, total, filepath.Base(strings.TrimSpace(m[3])))
			continue
		}
		tail = append(tail, line)
		if len(tail) > 20 {
			tail = tail[1:]
		}
	}
	io.Copy(io.Discard, pipe)
	err = cmd.Wait()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("Das Aufnehmen hat zu lange gedauert und wurde abgebrochen.")
	}
	if err != nil {
		return nil, wikiError(strings.Join(tail, "\n"), stdout.String())
	}
	return stdout.Bytes(), nil
}

// startWikiJob runs work in the background under the name; one job per name at a time.
func (a *appServer) startWikiJob(name, what string, work func(step func(done, total int, file string)) (any, error)) error {
	j := &a.wissen
	j.mu.Lock()
	if j.jobs == nil {
		j.jobs = map[string]*wikiJob{}
	}
	if x := j.jobs[name]; x != nil && x.Running {
		j.mu.Unlock()
		return errors.New("Dafür läuft gerade schon etwas.")
	}
	job := &wikiJob{Name: name, What: what, Running: true}
	j.jobs[name] = job
	j.mu.Unlock()
	a.broadcast(event{"wissen", nil})
	go func() {
		last := time.Time{}
		result, err := work(func(done, total int, file string) {
			j.mu.Lock()
			job.Done, job.Total, job.File = done, total, file
			j.mu.Unlock()
			if time.Since(last) > 700*time.Millisecond {
				last = time.Now()
				a.broadcast(event{"wissen", nil})
			}
		})
		j.mu.Lock()
		job.Running, job.Result, job.Ended = false, result, time.Now().Format(time.RFC3339)
		if err != nil {
			job.Error = err.Error()
		}
		j.mu.Unlock()
		a.broadcast(event{"wissen", nil})
	}()
	return nil
}

// ---- what the app shows ----------------------------------------------------------------------

func (a *appServer) wissenView() (map[string]any, error) {
	e := a.base
	var list map[string]any
	if err := e.wikiJSON(60*time.Second, &list, "list"); err != nil {
		return nil, err
	}
	scheds := map[string]*agentSchedule{}
	if d, err := e.readLocal(); err == nil {
		for _, s := range d.Wissen {
			scheds[s.Name] = s.Schedule
		}
	}
	list["schedules"] = scheds
	list["jobs"] = a.wissen.list()
	return list, nil
}

// wissenDetail: everything the page of one wiki or corpus shows, in one answer.
func (a *appServer) wissenDetail(name string) (map[string]any, error) {
	e := a.base
	if !wikiNamePattern.MatchString(name) {
		return nil, errors.New("Ungültiger Name.")
	}
	out := map[string]any{"name": name}
	var status map[string]any
	if err := e.wikiJSON(60*time.Second, &status, "status", "--wiki", name); err != nil {
		return nil, err
	}
	out["status"] = status
	var perms any
	if e.wikiJSON(30*time.Second, &perms, "permissions", "--wiki", name) == nil {
		out["permissions"] = perms
	}
	if status["kind"] == "corpus" {
		var sources, files any
		var unreadable []map[string]any
		if err := e.wikiJSON(60*time.Second, &sources, "sources", "--wiki", name); err == nil {
			out["sources"] = sources
		}
		if err := e.wikiJSON(60*time.Second, &files, "files", "--wiki", name, "--limit", "500"); err == nil {
			out["files"] = files
		}
		if err := e.wikiJSON(60*time.Second, &unreadable, "files", "--wiki", name, "--unreadable"); err == nil {
			out["unreadable"] = unreadable
		}
	} else {
		var pending any
		if err := e.wikiJSON(60*time.Second, &pending, "pending", "--wiki", name); err == nil {
			out["pending"] = pending
		}
	}
	if d, err := e.readLocal(); err == nil {
		for _, s := range d.Wissen {
			if s.Name == name {
				out["schedule"] = s.Schedule
			}
		}
	}
	return out, nil
}

// suggestWikiName: a name from a folder: »Akten Müller & Co« → »akten-mueller-co«.
func suggestWikiName(folder string) string {
	trimmed := strings.TrimRight(folder, `/\`)
	base := strings.ToLower(trimmed[strings.LastIndexAny(trimmed, `/\`)+1:])
	base = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(base)
	var b strings.Builder
	dash := false
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-._")
	if len(s) > 64 {
		s = strings.Trim(s[:64], "-._")
	}
	if !wikiNamePattern.MatchString(s) {
		return ""
	}
	return s
}

// wissenRequest: what the page sends.
type wissenRequest struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind"` // corpus | wiki
	Folder   string         `json:"folder"`
	Folders  []string       `json:"folders"`
	NewName  string         `json:"new_name"`
	Search   string         `json:"search"`
	MaxSize  float64        `json:"max_size"`
	Query    string         `json:"query"`
	Read     *bool          `json:"read"`
	Write    *bool          `json:"write"`
	Schedule *agentSchedule `json:"schedule"`
	Files    []string       `json:"files"`
}

var searchModes = map[string]bool{"always": true, "on-demand": true, "active": true}

func (a *appServer) wissenAction(path string, raw json.RawMessage) (any, error) {
	e := a.base
	var r wissenRequest
	if len(raw) > 0 && json.Unmarshal(raw, &r) != nil {
		return nil, errors.New("ungültige Anfrage")
	}
	r.Name = strings.TrimSpace(r.Name)
	if path != "wissen/suggest" && !wikiNamePattern.MatchString(r.Name) {
		return nil, errors.New("Der Name darf Buchstaben, Ziffern, Punkt, Unterstrich und Bindestrich enthalten und muss mit einem Buchstaben oder einer Ziffer beginnen.")
	}
	ok := map[string]bool{"ok": true}
	switch path {
	case "wissen/suggest":
		return map[string]string{"name": suggestWikiName(r.Folder)}, nil
	case "wissen/detail":
		return a.wissenDetail(r.Name)
	case "wissen/create":
		return ok, a.wissenCreate(r)
	case "wissen/import":
		// Another folder (or files) into a corpus or a wiki.
		folders := append(append([]string{}, r.Folders...), r.Files...)
		if r.Folder != "" {
			folders = append(folders, r.Folder)
		}
		if len(folders) == 0 {
			return nil, errors.New("Bitte einen Ordner wählen.")
		}
		for _, f := range folders {
			if !filepath.IsAbs(f) || !exists(f) {
				return nil, fmt.Errorf("Nicht gefunden: %s", f)
			}
		}
		return ok, a.startWikiJob(r.Name, "import", func(step func(int, int, string)) (any, error) {
			var last any
			for _, f := range folders {
				args := []string{"import", f, "--wiki", r.Name}
				if r.MaxSize > 0 {
					args = append(args, "--max-size", strconv.FormatFloat(r.MaxSize, 'f', -1, 64))
				}
				data, err := e.wikiProgress(4*time.Hour, step, args...)
				if err != nil {
					return nil, err
				}
				json.Unmarshal(data, &last)
			}
			return last, nil
		})
	case "wissen/sync":
		return ok, a.startWikiJob(r.Name, "sync", func(step func(int, int, string)) (any, error) {
			var out any
			data, err := e.wikiProgress(4*time.Hour, step, "sync", "--wiki", r.Name)
			if err == nil {
				json.Unmarshal(data, &out)
			}
			return out, err
		})
	case "wissen/drop":
		if r.Folder == "" {
			return nil, errors.New("Welcher Ordner?")
		}
		if a.wissen.busy(r.Name) {
			return nil, errors.New("Dafür läuft gerade schon etwas.")
		}
		_, err := e.wikiCall(10*time.Minute, "sync", "--wiki", r.Name, "--drop", r.Folder, "--no-pii")
		return ok, err
	case "wissen/search":
		q := strings.TrimSpace(r.Query)
		if q == "" {
			return map[string]any{"results": []any{}}, nil
		}
		var out any
		return out, e.wikiJSON(60*time.Second, &out, "search", q, "--wiki", r.Name, "--limit", "10")
	case "wissen/mode":
		if !searchModes[r.Search] {
			return nil, errors.New("Unbekannte Einstellung.")
		}
		_, err := e.wikiCall(30*time.Second, "config", "--wiki", r.Name, "--search", r.Search)
		return ok, err
	case "wissen/use":
		_, err := e.wikiCall(30*time.Second, "use", r.Name)
		return ok, err
	case "wissen/rights":
		args := []string{"config", "--wiki", r.Name}
		if r.Read != nil {
			args = append(args, map[bool]string{true: "--read", false: "--no-read"}[*r.Read])
		}
		if r.Write != nil {
			args = append(args, map[bool]string{true: "--write", false: "--no-write"}[*r.Write])
		}
		_, err := e.wikiCall(30*time.Second, args...)
		return ok, err
	case "wissen/rename":
		n := strings.TrimSpace(r.NewName)
		if !wikiNamePattern.MatchString(n) {
			return nil, errors.New("Der neue Name darf Buchstaben, Ziffern, Punkt, Unterstrich und Bindestrich enthalten.")
		}
		if a.wissen.busy(r.Name) {
			return nil, errors.New("Dafür läuft gerade schon etwas.")
		}
		if _, err := e.wikiCall(5*time.Minute, "rename", r.Name, n, "--keep-folder"); err != nil {
			return nil, err
		}
		err := e.changeLocal(func(d *localData) error {
			for i := range d.Wissen {
				if d.Wissen[i].Name == r.Name {
					d.Wissen[i].Name = n
				}
			}
			return nil
		})
		go func() { e.syncLocal(); a.broadcast(event{"wissen", nil}) }()
		return map[string]string{"name": n}, err
	case "wissen/remove":
		// Off the own list; the folder and its files stay.
		if a.wissen.busy(r.Name) {
			return nil, errors.New("Dafür läuft gerade schon etwas.")
		}
		if _, err := e.wikiCall(5*time.Minute, "unregister", r.Name); err != nil {
			return nil, err
		}
		err := e.setWikiSchedule(r.Name, nil)
		go func() { e.syncLocal(); a.broadcast(event{"wissen", nil}) }()
		return ok, err
	case "wissen/lint":
		var out any
		return out, e.wikiJSON(2*time.Minute, &out, "lint", "--wiki", r.Name, "--max-items", "50")
	case "wissen/schedule":
		if r.Schedule != nil && strings.TrimSpace(r.Schedule.Cron) == "" {
			r.Schedule = nil
		}
		if err := e.setWikiSchedule(r.Name, r.Schedule); err != nil {
			return nil, err
		}
		go func() { e.syncLocal(); a.broadcast(event{"wissen", nil}) }()
		return ok, nil
	case "wissen/open":
		// An original, a text or a folder of an entry, in the program the system has for it.
		target := strings.TrimSpace(r.Folder)
		if strings.HasPrefix(target, "file://") {
			target = fileURLPath(target)
		}
		if !filepath.IsAbs(target) || !exists(target) {
			return nil, errors.New("Die Datei ist gerade nicht erreichbar.")
		}
		return ok, e.openURL(fileURI(target))
	case "wissen/write":
		// Pages are written by the model: a chat with the task the skill describes.
		return a.wissenChat(r)
	}
	return nil, errors.New("unbekannt")
}

func (e *env) setWikiSchedule(name string, s *agentSchedule) error {
	return e.changeLocal(func(d *localData) error {
		kept := []wikiSchedule{}
		for _, x := range d.Wissen {
			if x.Name != name {
				kept = append(kept, x)
			}
		}
		if s != nil {
			kept = append(kept, wikiSchedule{Name: name, Schedule: s})
		}
		d.Wissen = kept
		return nil
	})
}

// wissenCreate: a corpus is taken in at once (no model); a wiki gets its folders and is entered.
func (a *appServer) wissenCreate(r wissenRequest) error {
	e := a.base
	folder := strings.TrimSpace(r.Folder)
	if !filepath.IsAbs(folder) {
		return errors.New("Bitte einen Ordner wählen.")
	}
	if r.Search != "" && !searchModes[r.Search] {
		return errors.New("Unbekannte Einstellung für die Suche.")
	}
	var list struct {
		Wikis []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"wikis"`
	}
	if err := e.wikiJSON(60*time.Second, &list, "list"); err != nil {
		return err
	}
	for _, w := range list.Wikis {
		if w.Name == r.Name {
			return fmt.Errorf("Den Namen „%s“ gibt es schon.", r.Name)
		}
	}
	search := r.Search
	if search == "" {
		search = "active"
	}
	if r.Kind == "wiki" {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return fmt.Errorf("Der Ordner lässt sich nicht anlegen: %v", err)
		}
		_, err := e.wikiCall(2*time.Minute, "init", folder, "--name", r.Name, "--search", search, "--json")
		if err == nil {
			a.broadcast(event{"wissen", nil})
		}
		return err
	}
	st, err := os.Stat(folder)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("Kein Ordner: %s", folder)
	}
	extra := []string{}
	for _, f := range r.Folders {
		if f = strings.TrimSpace(f); f != "" {
			if !filepath.IsAbs(f) || !isDir(f) {
				return fmt.Errorf("Kein Ordner: %s", f)
			}
			extra = append(extra, f)
		}
	}
	if _, err := e.wikiCall(2*time.Minute, "init", filepath.Join(folder, ".wiki"), "--corpus", "--name", r.Name, "--search", search, "--json"); err != nil {
		return err
	}
	return a.startWikiJob(r.Name, "create", func(step func(int, int, string)) (any, error) {
		var last any
		for _, f := range append([]string{folder}, extra...) {
			args := []string{"import", f, "--wiki", r.Name}
			if r.MaxSize > 0 {
				args = append(args, "--max-size", strconv.FormatFloat(r.MaxSize, 'f', -1, 64))
			}
			data, err := e.wikiProgress(4*time.Hour, step, args...)
			if err != nil {
				return nil, err
			}
			json.Unmarshal(data, &last)
		}
		return last, nil
	})
}

// wissenChat opens a chat in which the model writes the pages for the files named (or all an
// import left without a page) – the »Ingest« of the skill llm-wiki.
func (a *appServer) wissenChat(r wissenRequest) (any, error) {
	e := a.base
	files := []string{}
	for _, f := range r.Files {
		if f = strings.TrimSpace(f); f != "" {
			files = append(files, f)
		}
	}
	var prompt string
	switch {
	case r.Query == "lint":
		prompt = fmt.Sprintf("Prüfe das Wiki „%s“ mit dem Skill llm-wiki (`wiki.py lint --wiki %s`) und behebe, was die Prüfung findet: kaputte Verweise, Seiten ohne Verweis darauf, fehlende Angaben im Kopf. Sag mir am Ende in wenigen Sätzen, was du geändert hast.", r.Name, r.Name)
	case len(files) > 0:
		if len(files) > 40 {
			files = files[:40]
		}
		prompt = fmt.Sprintf("Schreibe im Wiki „%s“ mit dem Skill llm-wiki (Ablauf „Ingest“) die Quellenseiten für diese bereits aufgenommenen Dateien und ergänze die betroffenen Seiten; danach `relink` und `reindex`:\n\n- %s", r.Name, strings.Join(files, "\n- "))
	default:
		prompt = fmt.Sprintf("Schreibe im Wiki „%s“ mit dem Skill llm-wiki (Ablauf „Ingest“) die Quellenseiten für alle aufgenommenen Dateien, die noch keine Seite haben (`wiki.py pending --wiki %s`); danach `relink` und `reindex`.", r.Name, r.Name)
	}
	var session struct {
		ID string `json:"id"`
	}
	create := map[string]any{"title": "Wissen: " + r.Name, "location": map[string]string{"directory": e.home}}
	if err := e.api("session.create", nil, create, &session); err != nil {
		return nil, err
	}
	if err := e.api("session.prompt", map[string]string{"sessionID": session.ID}, map[string]any{"text": prompt}, nil); err != nil {
		return nil, err
	}
	return map[string]string{"id": session.ID}, nil
}

// fileURLPath: the path of a file:// link as wiki.py writes it.
func fileURLPath(link string) string {
	if u, err := url.Parse(link); err == nil && u.Scheme == "file" {
		p := u.Path
		if u.Host != "" { // a share: file://server/share/…
			return `\\` + u.Host + filepath.FromSlash(p)
		}
		if runtime.GOOS == "windows" {
			p = strings.TrimPrefix(p, "/")
		}
		return filepath.FromSlash(p)
	}
	return link
}

// wissenCommand: »brain-setup wissen sync <name>« – what the automation of a corpus runs.
func wissenCommand(e *env, o *options) int {
	if len(o.values) != 2 || o.values[0] != "sync" || !wikiNamePattern.MatchString(o.values[1]) {
		fmt.Fprintln(e.out, "brain-setup wissen sync <name>")
		return exitProblem
	}
	out, err := e.wikiCall(4*time.Hour, "sync", "--wiki", o.values[1])
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	e.out.Write(out)
	return exitOK
}
