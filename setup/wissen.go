package main

// »Wissen« in the app: the collections of the plugin opencode-wiki (docs/wiki.md,
// docs/plan-wissen-vereint.md). A collection has its place and any number of sources (folders
// with filters, single files), read where they lie; its files are always listed, summaries are
// written only for the kinds or files the user chose, and only on request. The app keeps no
// logic of its own about them: everything goes through wiki.py, the copy the plugin installs for
// the agent, with --json. Summaries are written by the LLM: the app opens a chat with the task.
// Which collections a chat uses is kept per chat by wiki.py (»chat --session«).
//
// A collection can be brought up to date regularly: an opencode automation runs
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
	// After the sync, the summaries by the model: "" none, "new" files without a page, "all"
	// those and the outdated ones.
	Summarize string `json:"summarize,omitempty"`
	// The model of those summaries (wissenModels); empty: wissenModel.
	Model string `json:"model,omitempty"`
}

// wissenModels: the models a scheduled summary may use – the router's, as in opencode.json.
var wissenModels = map[string]bool{"canto-4": true, "rhapsody-4.1": true}

// wissenModel: the default, local (also for older schedules that summarise without a model).
const wissenModel = "canto-4"

// summaryModel: the model of a schedule's summaries.
func (w wikiSchedule) summaryModel() string {
	if wissenModels[w.Model] {
		return w.Model
	}
	return wissenModel
}

// wikiNamePattern: the names wiki.py takes (NAME_RE there): letters of any script, digits, spaces,
// ».«, »_«, »-«, starting with a letter or digit, not ending in a space or dot (validName).
// Combining marks are not taken (Python's \w has none): names come composed (NFC), see nfcName.
var wikiNamePattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_ .-]{0,63}$`)

func validWikiName(s string) bool {
	return wikiNamePattern.MatchString(s) && !strings.HasSuffix(s, " ") && !strings.HasSuffix(s, ".")
}

// decomposeLatin: Latin letters with an accent as macOS hands them over decomposed (»a« + U+0308
// for »ä«, from file and folder names); nfcName puts them together. golang.org/x/text is not a
// dependency of brain-setup; whatever else stays decomposed is refused by validWikiName.
var decomposeLatin = map[rune]string{
	'à': "a\u0300", 'á': "a\u0301", 'â': "a\u0302", 'ã': "a\u0303", 'ä': "a\u0308", 'å': "a\u030a", 'ǎ': "a\u030c", 'è': "e\u0300",
	'é': "e\u0301", 'ê': "e\u0302", 'ẽ': "e\u0303", 'ë': "e\u0308", 'ě': "e\u030c", 'ȩ': "e\u0327", 'ì': "i\u0300", 'í': "i\u0301",
	'î': "i\u0302", 'ĩ': "i\u0303", 'ï': "i\u0308", 'ǐ': "i\u030c", 'ò': "o\u0300", 'ó': "o\u0301", 'ô': "o\u0302", 'õ': "o\u0303",
	'ö': "o\u0308", 'ǒ': "o\u030c", 'ù': "u\u0300", 'ú': "u\u0301", 'û': "u\u0302", 'ũ': "u\u0303", 'ü': "u\u0308", 'ů': "u\u030a",
	'ǔ': "u\u030c", 'ỳ': "y\u0300", 'ý': "y\u0301", 'ŷ': "y\u0302", 'ỹ': "y\u0303", 'ÿ': "y\u0308", 'ẙ': "y\u030a", 'ć': "c\u0301",
	'ĉ': "c\u0302", 'č': "c\u030c", 'ç': "c\u0327", 'ǹ': "n\u0300", 'ń': "n\u0301", 'ñ': "n\u0303", 'ň': "n\u030c", 'ņ': "n\u0327",
	'ś': "s\u0301", 'ŝ': "s\u0302", 'š': "s\u030c", 'ş': "s\u0327", 'ź': "z\u0301", 'ẑ': "z\u0302", 'ž': "z\u030c", 'ǵ': "g\u0301",
	'ĝ': "g\u0302", 'ǧ': "g\u030c", 'ģ': "g\u0327", 'ŕ': "r\u0301", 'ř': "r\u030c", 'ŗ': "r\u0327", 'ĺ': "l\u0301", 'ľ': "l\u030c",
	'ļ': "l\u0327", 'À': "A\u0300", 'Á': "A\u0301", 'Â': "A\u0302", 'Ã': "A\u0303", 'Ä': "A\u0308", 'Å': "A\u030a", 'Ǎ': "A\u030c",
	'È': "E\u0300", 'É': "E\u0301", 'Ê': "E\u0302", 'Ẽ': "E\u0303", 'Ë': "E\u0308", 'Ě': "E\u030c", 'Ȩ': "E\u0327", 'Ì': "I\u0300",
	'Í': "I\u0301", 'Î': "I\u0302", 'Ĩ': "I\u0303", 'Ï': "I\u0308", 'Ǐ': "I\u030c", 'Ò': "O\u0300", 'Ó': "O\u0301", 'Ô': "O\u0302",
	'Õ': "O\u0303", 'Ö': "O\u0308", 'Ǒ': "O\u030c", 'Ù': "U\u0300", 'Ú': "U\u0301", 'Û': "U\u0302", 'Ũ': "U\u0303", 'Ü': "U\u0308",
	'Ů': "U\u030a", 'Ǔ': "U\u030c", 'Ỳ': "Y\u0300", 'Ý': "Y\u0301", 'Ŷ': "Y\u0302", 'Ỹ': "Y\u0303", 'Ÿ': "Y\u0308", 'Ć': "C\u0301",
	'Ĉ': "C\u0302", 'Č': "C\u030c", 'Ç': "C\u0327", 'Ǹ': "N\u0300", 'Ń': "N\u0301", 'Ñ': "N\u0303", 'Ň': "N\u030c", 'Ņ': "N\u0327",
	'Ś': "S\u0301", 'Ŝ': "S\u0302", 'Š': "S\u030c", 'Ş': "S\u0327", 'Ź': "Z\u0301", 'Ẑ': "Z\u0302", 'Ž': "Z\u030c", 'Ǵ': "G\u0301",
	'Ĝ': "G\u0302", 'Ǧ': "G\u030c", 'Ģ': "G\u0327", 'Ŕ': "R\u0301", 'Ř': "R\u030c", 'Ŗ': "R\u0327", 'Ĺ': "L\u0301", 'Ľ': "L\u030c",
	'Ļ': "L\u0327",
}

var wikiCompose = func() map[string]rune {
	m := map[string]rune{}
	for r, d := range decomposeLatin {
		m[d] = r
	}
	return m
}()

// nfcName: a name with its accents composed (NFC for Latin letters) and trimmed.
func nfcName(s string) string {
	s = strings.TrimSpace(s)
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x300 && r <= 0x36f }) {
		return s
	}
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if i+1 < len(rs) {
			if c, ok := wikiCompose[string(rs[i:i+2])]; ok {
				b.WriteRune(c)
				i++
				continue
			}
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// wikiArg: a name as one word of a shell command (quoted only where it holds a space, so the
// commands of existing automations stay as they are).
func wikiArg(name string) string {
	if strings.Contains(name, " ") {
		return quoteArg(name)
	}
	return name
}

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
		// macOS: /usr/bin/python3 is Apple's stub, which asks to install the command line tools
		// when it runs, or their Python 3.9 – never started.
		if err != nil || (runtime.GOOS == "darwin" && filepath.Dir(path) == "/usr/bin") {
			continue
		}
		check := append(append([]string{}, t[1:]...), "-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)")
		if _, err := e.run(8*time.Second, path, check...); err == nil {
			return append([]string{path}, t[1:]...), nil
		}
	}
	return nil, errWikiMissing // no Python 3.10 or newer
}

// wikiCmd prepares a call of wiki.py.
func (e *env) wikiCmd(ctx context.Context, args ...string) (*exec.Cmd, error) {
	script := e.wikiScript()
	if !exists(script) {
		return nil, errWikiMissing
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
	if head := e.headEnv(); head != "" {
		env = append(env, head) // central collections the user keeps (wissen_keep.go)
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
		return nil, errors.New("Das hat zu lange gedauert.")
	}
	if err != nil {
		// Also a wiki.py that could not be started: no OS error for the user.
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
		return errors.New(wikiFailed)
	}
	return nil
}

// wikiReasons: the fixed sentences for the reasons wiki.py gives with --json (»Fehlergründe« in
// docs/plan-wissen-vereint.md). Its own text (»error«, meant for the model) is never shown.
var wikiReasons = map[string]string{
	"unknown":       "Die Sammlung gibt es nicht mehr.",
	"exists":        "Den Namen gibt es schon.",
	"invalid_name":  "Der Name ist nicht zulässig.",
	"not_empty":     "Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen.",
	"inside_source": "Der Speicherort darf nicht in einer Quelle liegen.",
	"not_source":    "Die Quelle gibt es nicht mehr.",
	"unreachable":   "Nicht erreichbar.",
	"no_permission": "Keine Berechtigung.",
	"busy":          "Läuft gerade schon.",
}

const wikiFailed = "Das hat nicht geklappt."

// errWikiMissing: wiki.py or a Python for it is not on this machine.
var errWikiMissing = errors.New("Wissen ist noch nicht eingerichtet.")

// wikiErr: a failure of wiki.py with its reason; Error() is the sentence for the user.
type wikiErr struct{ reason string }

func (w *wikiErr) Error() string {
	if s, ok := wikiReasons[w.reason]; ok {
		return s
	}
	return wikiFailed
}

// wikiReason: the reason of an error from wiki.py, "" for others.
func wikiReason(err error) string {
	var w *wikiErr
	if errors.As(err, &w) {
		return w.reason
	}
	return ""
}

// wikiError: the reason wiki.py gave on stdout ({"error", "code", "reason"} with --json). Calls
// without --json (config, unregister) only write »wiki: …« on stderr: there the two common cases
// are recognised, everything else is »other«.
func wikiError(stderr, stdout string) error {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var x struct {
			Error  *string `json:"error"`
			Reason string  `json:"reason"`
		}
		if json.Unmarshal([]byte(line), &x) == nil && x.Error != nil {
			return &wikiErr{reason: x.Reason}
		}
	}
	all := strings.Split(strings.TrimSpace(stderr), "\n")
	last := strings.ToLower(strings.TrimSpace(all[len(all)-1]))
	switch {
	case strings.Contains(last, "permission") || strings.Contains(last, "not allowed") || strings.Contains(last, "denied"):
		return &wikiErr{reason: "no_permission"}
	case strings.Contains(last, "unknown wiki") || strings.Contains(last, "not registered") || strings.Contains(last, "no wiki named"):
		return &wikiErr{reason: "unknown"}
	}
	return &wikiErr{reason: "other"}
}

// ---- jobs: an import or a sync can take minutes; it runs in the background ----------------

type wikiJob struct {
	Name    string `json:"name"`
	What    string `json:"what"` // create | import (a source added or changed) | sync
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

var progressLine = regexp.MustCompile(`^\[\s*(\d+)/\s*(\d+)\]\s+\S+\s+(.*)$`)

// progressFile: the file of a progress line of wiki.py, »<path>[ -> text name][  !! error][  (state)]«;
// names may hold » (« themselves.
func progressFile(rest string) string {
	rest = strings.TrimSpace(rest)
	if i := strings.LastIndex(rest, "  ("); i > 0 && strings.HasSuffix(rest, ")") {
		rest = rest[:i]
	}
	if i := strings.Index(rest, "  !! "); i > 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, " -> "); i > 0 && !strings.ContainsAny(rest[i+4:], `/\`) {
		rest = rest[:i]
	}
	return filepath.Base(strings.TrimSpace(rest))
}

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
		return nil, errors.New(wikiFailed)
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New(wikiFailed)
	}
	scan := bufio.NewScanner(pipe)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		line := scan.Text()
		if m := progressLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			done, _ := strconv.Atoi(m[1])
			total, _ := strconv.Atoi(m[2])
			step(done, total, progressFile(m[3]))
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
		return errors.New(wikiReasons["busy"])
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

// wissenFilesPage: the first files of a collection shown with its page; more come with wissen/files.
const wissenFilesPage = 25

// wissenDetail: everything the page of one collection shows, in one answer.
func (a *appServer) wissenDetail(name string) (map[string]any, error) {
	e := a.base
	out := map[string]any{"name": name}
	var status map[string]any
	if err := e.wikiJSON(60*time.Second, &status, "status", "--wiki", name); err != nil {
		return nil, err
	}
	out["status"] = status
	// keep: whether this user syncs, summarises and plans it (wissen_keep.go); a central one
	// without an answer of the router is shown as read only.
	_, keeps, _ := e.wikiKeeper(name)
	out["keep"] = keeps
	var perms, sources, summaries, files any
	if e.wikiJSON(30*time.Second, &perms, "permissions", "--wiki", name) == nil {
		out["permissions"] = perms
	}
	if e.wikiJSON(60*time.Second, &sources, "sources", "--wiki", name) == nil {
		out["sources"] = sources
	}
	if e.wikiJSON(30*time.Second, &summaries, "summaries", "--wiki", name) == nil {
		out["summaries"] = summaries
	}
	if e.wikiJSON(60*time.Second, &files, "files", "--wiki", name, "--limit", strconv.Itoa(wissenFilesPage)) == nil {
		out["files"] = files
	}
	if d, err := e.readLocal(); err == nil {
		for _, s := range d.Wissen {
			if s.Name == name {
				out["schedule"] = s.Schedule
				out["summarize"] = s.Summarize
				out["model"] = s.summaryModel()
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
	if !validWikiName(s) {
		return ""
	}
	return s
}

// wikiKinds: the kinds of files wiki.py knows (one table there; docs/plan-wissen-vereint.md).
var wikiKinds = map[string]bool{"pdf": true, "word": true, "excel": true, "ppt": true, "mail": true, "text": true, "image": true, "code": true}

// wissenTypes: which kinds of files a folder source takes.
type wissenTypes struct {
	Mode  string   `json:"mode"` // all | only | except
	Kinds []string `json:"kinds"`
}

// wissenSource: a folder or a file of a collection, with the filters of a folder.
type wissenSource struct {
	Path      string       `json:"path"`
	File      bool         `json:"file"`
	Recursive *bool        `json:"recursive"`
	Exclude   []string     `json:"exclude"`
	Types     *wissenTypes `json:"types"`
	MaxSize   *float64     `json:"max_size"` // MB, 0 = no limit; with »Ändern« the value it has
}

// wissenRequest: what the page sends.
type wissenRequest struct {
	Name     string         `json:"name"`
	Folder   string         `json:"folder"`
	NewName  string         `json:"new_name"`
	Search   string         `json:"search"`
	MaxSize  *float64       `json:"max_size"` // MB, 0 = no limit
	Query    string         `json:"query"`
	Read     *bool          `json:"read"`
	Write    *bool          `json:"write"`
	Schedule *agentSchedule `json:"schedule"`
	// one line what the collection is for (wissen/description, and with a new one)
	Description string `json:"description"`
	// with the schedule: "" | "new" | "all" (wikiSchedule.Summarize)
	Summarize string   `json:"summarize"`
	Model     string   `json:"model"`
	Files     []string `json:"files"`
	// a new collection and its sources
	Where   string         `json:"where"`
	Sources []wissenSource `json:"sources"`
	Source  *wissenSource  `json:"source"`
	Kinds   []string       `json:"kinds"`
	// the file list of a collection
	Status string `json:"status"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
	File   string `json:"file"`
	// the knowledge of one chat
	Session string `json:"session"`
	Dir     string `json:"dir"`
	Set     string `json:"set"`
	On      bool   `json:"on"`
	Reset   bool   `json:"reset"`
}

var searchModes = map[string]bool{"always": true, "on-demand": true}
var fileStates = map[string]bool{"ok": true, "old": true, "miss": true, "none": true}
var sessionPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// kindList checks kinds of files and joins them for --kinds.
func kindList(kinds []string) (string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range kinds {
		k = strings.TrimSpace(k)
		if !wikiKinds[k] {
			return "", errors.New("Unbekannte Dateiart.")
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return strings.Join(out, ","), nil
}

// sourceArgs: the switches of »source add|set« for one source; the path is checked. For »set«
// (full) the whole state is sent, so that a filter can also be loosened again: wiki.py keeps what
// a call leaves out.
func sourceArgs(s wissenSource, maxSize *float64, full bool) ([]string, error) {
	p := strings.TrimSpace(s.Path)
	if !filepath.IsAbs(p) || !exists(p) {
		return nil, fmt.Errorf("Nicht gefunden: %s", p)
	}
	if s.MaxSize != nil {
		maxSize = s.MaxSize
	}
	size := func(args []string) []string {
		if maxSize != nil && *maxSize >= 0 {
			args = append(args, "--max-size", strconv.FormatFloat(*maxSize, 'f', -1, 64))
		}
		return args
	}
	args := []string{filepath.Clean(p)}
	if !isDir(p) {
		// A single file: no filters.
		return size(args), nil
	}
	recursive := s.Recursive == nil || *s.Recursive
	if !recursive {
		args = append(args, "--no-recursive")
	} else if full {
		args = append(args, "--recursive")
	}
	if full {
		args = append(args, "--clear-exclude")
	}
	for _, x := range s.Exclude {
		x = filepath.Clean(strings.TrimSpace(x))
		rel, err := filepath.Rel(args[0], x)
		if !filepath.IsAbs(x) || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("Der Ordner liegt nicht in %s.", args[0])
		}
		args = append(args, "--exclude", x)
	}
	mode := "all"
	if s.Types != nil && s.Types.Mode != "" {
		mode = s.Types.Mode
	}
	switch mode {
	case "all":
		if full {
			args = append(args, "--types", "all")
		}
	case "only", "except":
		kinds, err := kindList(s.Types.Kinds)
		if err != nil {
			return nil, err
		}
		if kinds == "" {
			return nil, errors.New("Bitte mindestens eine Dateiart wählen.")
		}
		args = append(args, "--types", mode, "--kinds", kinds)
	default:
		return nil, errors.New("Unbekannte Einstellung für die Dateiarten.")
	}
	return size(args), nil
}

// insideSource: whether the place of a collection would lie in one of its folder sources, so
// that its own files would be read again.
func insideSource(where string, sources []wissenSource) bool {
	where = filepath.Clean(where)
	for _, s := range sources {
		src := filepath.Clean(strings.TrimSpace(s.Path))
		if s.File || !isDir(src) {
			continue
		}
		if where == src {
			return true
		}
		if s.Recursive != nil && !*s.Recursive || !pathInside(src, where) {
			continue
		}
		left := false
		for _, x := range s.Exclude {
			x = filepath.Clean(strings.TrimSpace(x))
			left = left || x == where || pathInside(x, where)
		}
		if !left {
			return true
		}
	}
	return false
}

// pathInside: p lies below dir.
func pathInside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// freePlace: the default place of a new collection, a folder that is new or empty: »~/Wissen/N«,
// else »~/Wissen/N 2«, »N 3« … (LLM_WIKI_HOME stands for ~/Wissen, as in wiki.py).
func (e *env) freePlace(name string) string {
	root := os.Getenv("LLM_WIKI_HOME")
	if root == "" || !filepath.IsAbs(root) {
		root = filepath.Join(e.home, "Wissen")
	}
	for i := 1; ; i++ {
		p := filepath.Join(root, name)
		if i > 1 {
			p += " " + strconv.Itoa(i)
		}
		info, err := os.Stat(p)
		if errors.Is(err, os.ErrNotExist) {
			return p
		}
		if err == nil && info.IsDir() {
			if entries, err := os.ReadDir(p); err == nil && len(entries) == 0 {
				return p
			}
		}
		if i > 999 {
			return p
		}
	}
}

// wissenNameless: the calls that name no collection.
var wissenNameless = map[string]bool{"wissen/suggest": true, "wissen/chat": true}

func (a *appServer) wissenAction(path string, raw json.RawMessage) (any, error) {
	e := a.base
	var r wissenRequest
	if len(raw) > 0 && json.Unmarshal(raw, &r) != nil {
		return nil, errors.New("ungültige Anfrage")
	}
	r.Name, r.NewName, r.Set = nfcName(r.Name), nfcName(r.NewName), nfcName(r.Set)
	if !wissenNameless[path] && !validWikiName(r.Name) {
		return nil, errors.New(wikiReasons["invalid_name"])
	}
	ok := map[string]bool{"ok": true}
	if wikiKeepActions[path] {
		if err := e.mayKeep(r.Name); err != nil {
			return nil, err
		}
	}
	switch path {
	case "wissen/suggest":
		return map[string]string{"name": suggestWikiName(r.Folder)}, nil
	case "wissen/detail":
		return a.wissenDetail(r.Name)
	case "wissen/create":
		return ok, a.wissenCreate(r)
	case "wissen/source-add", "wissen/source-set":
		// A folder or a file more, or other filters for one: taken in (again) in the background.
		if r.Source == nil {
			return nil, errors.New("Bitte einen Ordner oder eine Datei wählen.")
		}
		verb := strings.TrimPrefix(path, "wissen/source-")
		args, err := sourceArgs(*r.Source, r.MaxSize, verb == "set")
		if err != nil {
			return nil, err
		}
		return ok, a.startWikiJob(r.Name, "import", func(step func(int, int, string)) (any, error) {
			var out any
			data, err := e.wikiProgress(4*time.Hour, step, append([]string{"source", verb, "--wiki", r.Name}, args...)...)
			if err == nil {
				json.Unmarshal(data, &out)
			}
			return out, err
		})
	case "wissen/source-remove":
		p := strings.TrimSpace(r.Folder)
		if p == "" {
			return nil, errors.New("Welche Quelle?")
		}
		if a.wissen.busy(r.Name) {
			return nil, errors.New(wikiReasons["busy"])
		}
		_, err := e.wikiCall(10*time.Minute, "source", "remove", "--wiki", r.Name, p, "--json")
		return ok, err
	case "wissen/sync":
		return ok, a.startWikiJob(r.Name, "sync", func(step func(int, int, string)) (any, error) {
			var out any
			data, err := e.wikiProgress(4*time.Hour, step, "sync", "--wiki", r.Name)
			if err == nil {
				json.Unmarshal(data, &out)
			}
			return out, err
		})
	case "wissen/summaries":
		// Which kinds of files get a summary.
		kinds, err := kindList(r.Kinds)
		if err != nil {
			return nil, err
		}
		var out any
		return out, e.wikiJSON(30*time.Second, &out, "summaries", "--wiki", r.Name, "--kinds", kinds)
	case "wissen/files":
		args := []string{"files", "--wiki", r.Name}
		if r.Status != "" {
			if !fileStates[r.Status] {
				return nil, errors.New("Unbekannter Filter.")
			}
			args = append(args, "--status", r.Status)
		}
		if q := strings.TrimSpace(r.Query); q != "" {
			args = append(args, "--query", q)
		}
		if r.Limit <= 0 || r.Limit > 500 {
			r.Limit = wissenFilesPage
		}
		args = append(args, "--limit", strconv.Itoa(r.Limit))
		if r.Offset > 0 {
			args = append(args, "--offset", strconv.Itoa(r.Offset))
		}
		var out any
		return out, e.wikiJSON(60*time.Second, &out, args...)
	case "wissen/summary":
		f := strings.TrimSpace(r.File)
		if f == "" {
			return nil, errors.New("Welche Datei?")
		}
		var out any
		return out, e.wikiJSON(60*time.Second, &out, "summary", "--wiki", r.Name, "--file", f)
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
	case "wissen/description":
		// One line what the collection is for (empty: none) – shown under its name where it is chosen.
		_, err := e.wikiCall(30*time.Second, "config", "--wiki", r.Name, "--description", oneLine(r.Description))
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
		n := r.NewName
		if !validWikiName(n) {
			return nil, errors.New(wikiReasons["invalid_name"])
		}
		if a.wissen.busy(r.Name) {
			return nil, errors.New(wikiReasons["busy"])
		}
		if _, err := e.wikiCall(5*time.Minute, "rename", r.Name, n, "--keep-folder", "--json"); err != nil {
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
			return nil, errors.New(wikiReasons["busy"])
		}
		if _, err := e.wikiCall(5*time.Minute, "unregister", r.Name); err != nil {
			return nil, err
		}
		err := e.setWikiSchedule(r.Name, nil)
		go func() { e.syncLocal(); a.broadcast(event{"wissen", nil}) }()
		return ok, err
	case "wissen/schedule":
		if r.Schedule != nil && strings.TrimSpace(r.Schedule.Cron) == "" {
			r.Schedule = nil
		}
		if r.Summarize != "" && r.Summarize != "new" && r.Summarize != "all" {
			return nil, errors.New("Unbekannte Einstellung fürs Zusammenfassen.")
		}
		if r.Model != "" && !wissenModels[r.Model] {
			return nil, errors.New("Unbekanntes Modell.")
		}
		if err := e.setWikiSchedule(r.Name, r.Schedule, r.Summarize, r.Model); err != nil {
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
		if e.openURL(fileURI(target)) != nil {
			return nil, errors.New(wikiFailed)
		}
		return ok, nil
	case "wissen/write":
		// Summaries are written by the model: a chat with the task the skill describes.
		return a.wissenChat(r)
	case "wissen/chat":
		return a.wissenOfChat(r)
	}
	return nil, errors.New("unbekannt")
}

// wissenOfChat: the collections of one chat – shown, switched on or off, or back to the preset.
func (a *appServer) wissenOfChat(r wissenRequest) (any, error) {
	if !sessionPattern.MatchString(r.Session) {
		return nil, errors.New("Welcher Chat?")
	}
	args := []string{"chat", "--session", r.Session}
	if d := strings.TrimSpace(r.Dir); d != "" {
		if !filepath.IsAbs(d) {
			return nil, errors.New("Ungültiger Ordner.")
		}
		args = append(args, "--dir", d)
	}
	switch {
	case r.Reset:
		args = append(args, "--reset")
	case r.Set != "":
		if !validWikiName(r.Set) {
			return nil, errors.New(wikiReasons["invalid_name"])
		}
		args = append(args, "--set", r.Set, map[bool]string{true: "--on", false: "--off"}[r.On])
	}
	var out any
	return out, a.base.wikiJSON(30*time.Second, &out, args...)
}

func (e *env) setWikiSchedule(name string, s *agentSchedule, summarize ...string) error {
	what, model := "", ""
	if len(summarize) > 0 && s != nil {
		what = summarize[0]
	}
	if len(summarize) > 1 && what != "" {
		model = summarize[1]
	}
	return e.changeLocal(func(d *localData) error {
		kept := []wikiSchedule{}
		for _, x := range d.Wissen {
			if x.Name != name {
				kept = append(kept, x)
			}
		}
		if s != nil {
			kept = append(kept, wikiSchedule{Name: name, Schedule: s, Summarize: what, Model: model})
		}
		d.Wissen = kept
		return nil
	})
}

// wissenCreate: the collection at its place, what gets summaries, then its sources taken in – in
// the background, with progress. Nothing is summarised here: that waits for the user. The default
// place is always a new (or empty) folder; a folder the user chose must be empty and not lie in a
// source – wiki.py init says so (not_empty), the app checks the sources before (inside_source).
func (a *appServer) wissenCreate(r wissenRequest) error {
	e := a.base
	if len(r.Sources) == 0 {
		return errors.New("Bitte mindestens eine Quelle wählen.")
	}
	all := [][]string{}
	for _, s := range r.Sources {
		args, err := sourceArgs(s, r.MaxSize, false)
		if err != nil {
			return err
		}
		all = append(all, args)
	}
	kinds, err := kindList(r.Kinds)
	if err != nil {
		return err
	}
	where := strings.TrimSpace(r.Where)
	if where == "" {
		where = e.freePlace(r.Name)
	} else if strings.HasPrefix(where, "~/") || strings.HasPrefix(where, `~\`) {
		where = filepath.Join(e.home, where[2:])
	}
	if !filepath.IsAbs(where) {
		return errors.New("Bitte einen Speicherort wählen.")
	}
	where = filepath.Clean(where)
	if insideSource(where, r.Sources) {
		return errors.New(wikiReasons["inside_source"])
	}
	var list struct {
		Wikis []struct {
			Name string `json:"name"`
		} `json:"wikis"`
	}
	if err := e.wikiJSON(60*time.Second, &list, "list"); err != nil {
		return err
	}
	for _, w := range list.Wikis {
		if w.Name == r.Name {
			return errors.New(wikiReasons["exists"])
		}
	}
	made := !exists(where)
	if err := os.MkdirAll(where, 0o755); err != nil {
		return errors.New("Der Speicherort lässt sich nicht anlegen.")
	}
	if _, err := e.wikiCall(2*time.Minute, "init", where, "--name", r.Name, "--json"); err != nil {
		if made {
			os.Remove(where) // only if still empty
		}
		return err
	}
	if d := oneLine(r.Description); d != "" {
		if _, err := e.wikiCall(30*time.Second, "config", "--wiki", r.Name, "--description", d); err != nil {
			return err
		}
	}
	if kinds != "" {
		if _, err := e.wikiCall(30*time.Second, "summaries", "--wiki", r.Name, "--kinds", kinds, "--json"); err != nil {
			return err
		}
	}
	a.broadcast(event{"wissen", nil})
	return a.startWikiJob(r.Name, "create", func(step func(int, int, string)) (any, error) {
		for _, args := range all {
			if _, err := e.wikiProgress(4*time.Hour, step, append([]string{"source", "add", "--wiki", r.Name}, args...)...); err != nil {
				return nil, err
			}
		}
		// What there is now and what waits for a summary.
		var files struct {
			Total  int            `json:"total"`
			Counts map[string]int `json:"counts"`
		}
		e.wikiJSON(60*time.Second, &files, "files", "--wiki", r.Name, "--limit", "1")
		return map[string]int{"files": files.Total, "pending": files.Counts["old"] + files.Counts["miss"]}, nil
	})
}

// wissenChatFiles: at most this many files are named in one chat that writes summaries.
const wissenChatFiles = 40

// wissenChat opens a chat in which the model writes the summaries for the files named (or all
// that wait for one) – the »Ingest« of the skill llm-wiki. In that chat exactly this collection is
// on, so that there is no doubt where the pages go; the task names it as well. Of more files than
// wissenChatFiles the first are taken; the answer says how many of how many.
func (a *appServer) wissenChat(r wissenRequest) (any, error) {
	id, files, chosen, err := a.base.startWissenChat(r.Name, r.Files, nil, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "files": files, "chosen": chosen}, nil
}

// startWissenChat: the chat that writes the summaries – for the files named, or all that wait
// for one. `meta` marks a run nobody watches (a schedule, wissenSummarize): no questions, and the
// PII protection masks new findings at once.
func (e *env) startWissenChat(name string, given []string, meta map[string]any, model string) (string, int, int, error) {
	files := []string{}
	for _, f := range given {
		if f = strings.TrimSpace(f); f != "" {
			files = append(files, f)
		}
	}
	chosen := len(files)
	var prompt string
	if len(files) > 0 {
		if len(files) > wissenChatFiles {
			files = files[:wissenChatFiles]
		}
		// Files chosen by hand are kept as »to summarise«, also outside the chosen kinds.
		pick := []string{"summaries", "--wiki", name}
		for _, f := range files {
			pick = append(pick, "--pick", f)
		}
		if _, err := e.wikiCall(30*time.Second, append(pick, "--json")...); err != nil {
			return "", 0, 0, err
		}
		prompt = fmt.Sprintf("Fasse in der Wissenssammlung „%s“ (`--wiki \"%s\"`) mit dem Skill llm-wiki (Ablauf „Ingest“) diese Dateien zusammen – neu oder erneut, wo die Datei sich geändert hat – und ergänze die betroffenen Seiten; danach `relink` und `reindex`:\n\n- %s", name, name, strings.Join(files, "\n- "))
	} else {
		prompt = fmt.Sprintf("Fasse in der Wissenssammlung „%s“ (`--wiki \"%s\"`) mit dem Skill llm-wiki (Ablauf „Ingest“) alle Dateien zusammen, die auf eine Zusammenfassung warten oder deren Zusammenfassung veraltet ist (`wiki.py pending --wiki \"%s\"`), und ergänze die betroffenen Seiten; danach `relink` und `reindex`.", name, name, name)
	}
	var session struct {
		ID string `json:"id"`
	}
	create := map[string]any{"title": "Wissen: " + name, "location": map[string]string{"directory": e.home}}
	if model != "" {
		create["model"] = e.opencodeModel(json.RawMessage(fmt.Sprintf(`{"id":%q,"providerID":"llmrouter"}`, model)))
	}
	// Building knowledge reads the sources and writes the collection wherever they lie: the folder
	// lock of a chat (src/ordner.js) does not apply to it (operator's decision 2026-12-17).
	everywhere := map[string]string{"action": "external_directory", "resource": "*", "effect": "allow"}
	create["permissions"] = []any{everywhere}
	if meta != nil {
		create["metadata"] = meta
		create["permissions"] = []any{everywhere, map[string]string{"action": "question", "resource": "*", "effect": "deny"}}
		prompt += "\n\nNiemand liest mit: frage niemanden, entscheide selbst und fasse am Ende kurz zusammen, was du getan hast."
	}
	if err := e.api("session.create", nil, create, &session); err != nil || !sessionPattern.MatchString(session.ID) {
		return "", 0, 0, errors.New(wikiFailed)
	}
	if err := e.onlyCollection(session.ID, name); err != nil {
		return "", 0, 0, err
	}
	if e.isHead(name) {
		// A central collection: the chat may write it (wiki.py chat --head).
		if _, err := e.wikiCall(30*time.Second, "chat", "--session", session.ID, "--head", name, "--json"); err != nil {
			return "", 0, 0, err
		}
	}
	if err := e.api("session.prompt", map[string]string{"sessionID": session.ID}, map[string]any{"text": prompt}, nil); err != nil {
		return "", 0, 0, errors.New(wikiFailed)
	}
	return session.ID, len(files), chosen, nil
}

// wissenSummarize: after a scheduled sync, the summaries of what waits – »new«: files without a
// page only, »all«: those and the ones whose page is older than the file. Nothing waits: no run.
// The run is kept and shown like a scheduled agent's (»Alle Läufe«), not as a chat.
func (e *env) wissenSummarize(name, what, model string, wait bool) (*agentRun, error) {
	var pending struct {
		Files []struct {
			Status   string `json:"status"`
			Original string `json:"original"`
		} `json:"files"`
	}
	if err := e.wikiJSON(2*time.Minute, &pending, "pending", "--wiki", name, "--json"); err != nil {
		return nil, err
	}
	// New ones first, then the outdated; at most wissenChatFiles a run, the rest waits for the next.
	files, old := []string{}, []string{}
	for _, f := range pending.Files {
		if f.Status == "miss" {
			files = append(files, f.Original)
		} else if what == "all" && f.Status == "old" {
			old = append(old, f.Original)
		}
	}
	files = append(files, old...)
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > wissenChatFiles {
		files = files[:wissenChatFiles]
	}
	if !wissenModels[model] {
		model = wissenModel
	}
	meta := map[string]any{"unattended": true, "view": true, "trigger": "schedule", "brainAgent": wissenRunAgent(name)}
	id, _, _, err := e.startWissenChat(name, files, meta, model)
	if err != nil {
		return nil, err
	}
	run := &agentRun{ID: id, Agent: wissenRunAgent(name), Name: "Wissen " + name, Title: "Wissen: " + name, SessionID: id,
		Trigger: "schedule", Scope: localScope, Directory: e.home, State: "running", Started: time.Now()}
	e.saveRun(*run)
	if wait {
		var runs agentRuns
		runs.list = []*agentRun{run}
		e.watchRun(run, &runs, func() {})
	}
	return run, nil
}

// wissenRunAgent: what the runs of a collection's summaries are filed under.
func wissenRunAgent(name string) string { return "wissen:" + name }

// onlyCollection: in the chat only this collection is on – it on, every other one that the
// preset switched on off (wiki.py chat).
func (e *env) onlyCollection(session, name string) error {
	var state struct {
		Collections []struct {
			Name string `json:"name"`
			On   bool   `json:"on"`
		} `json:"collections"`
	}
	base := []string{"chat", "--session", session, "--dir", e.home}
	if err := e.wikiJSON(30*time.Second, &state, append(base, "--set", name, "--on")...); err != nil {
		return err
	}
	for _, c := range state.Collections {
		if c.On && c.Name != name {
			var after any
			if err := e.wikiJSON(30*time.Second, &after, append(base, "--set", c.Name, "--off")...); err != nil {
				return err
			}
		}
	}
	return nil
}

// wissenMigrate: once at the start, older wikis and corpora become collections (wiki.py migrate,
// which does nothing the second time). Best effort: without the command nothing happens.
func (a *appServer) wissenMigrate() {
	if !exists(a.base.wikiScript()) {
		return
	}
	if _, err := a.base.wikiCall(10*time.Minute, "migrate", "--json"); err == nil {
		a.broadcast(event{"wissen", nil})
	}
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

// wissenCommand: »brain-setup wissen sync <name>« – what the automation of a collection runs.
func wissenCommand(e *env, o *options) int {
	if len(o.values) != 2 || o.values[0] != "sync" || !validWikiName(o.values[1]) {
		fmt.Fprintln(e.out, "brain-setup wissen sync <name> [--zusammenfassen=new|all [--modell=canto-4|rhapsody-4.1]]")
		return exitProblem
	}
	what := o.last("zusammenfassen")
	if what != "" && what != "new" && what != "all" {
		fmt.Fprintln(e.out, "--zusammenfassen new|all")
		return exitProblem
	}
	if m := o.last("modell"); m != "" && !wissenModels[m] {
		fmt.Fprintln(e.out, "--modell canto-4|rhapsody-4.1")
		return exitProblem
	}
	if err := e.mayKeep(o.values[1]); err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	out, err := e.wikiCall(4*time.Hour, "sync", "--wiki", o.values[1])
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	e.out.Write(out)
	if what == "" {
		return exitOK
	}
	run, err := e.wissenSummarize(o.values[1], what, o.last("modell"), true)
	switch {
	case err != nil:
		fmt.Fprintln(e.out, err)
		return exitProblem
	case run == nil:
		fmt.Fprintln(e.out, "nichts zusammenzufassen")
		return exitOK
	}
	fmt.Fprintf(e.out, "Zusammenfassen: %s %s\n", run.State, run.Error)
	return map[bool]int{true: exitOK, false: exitProblem}[run.State == "done"]
}

// oneLine: a description as one line of at most 200 characters (wiki.py DESCRIPTION_MAX).
func oneLine(text string) string {
	d := strings.Join(strings.Fields(text), " ")
	if r := []rune(d); len(r) > 200 {
		d = string(r[:200])
	}
	return d
}
