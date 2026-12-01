package main

// Another opencode ahead of ours on the search path – mostly an earlier "npm install -g"
// (@opencode/cli, opencode-ai). Typing "opencode" then starts that one, in another version
// and outside of brain-setup. An npm installation can be removed here, with the admin key.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type foreignCLI struct {
	Path    string `json:"path"`
	Manager string `json:"manager,omitempty"` // "npm" when npm put it there
	Package string `json:"package,omitempty"` // the npm package; empty for leftovers without one
	binDir  string
	root    string
}

func (f *foreignCLI) describe() string {
	switch {
	case f.Manager == "npm" && f.Package != "":
		return fmt.Sprintf("im Suchpfad steht ein anderes opencode zuerst: %s (npm-Paket %s)", f.Path, f.Package)
	case f.Manager == "npm":
		return fmt.Sprintf("im Suchpfad steht ein anderes opencode zuerst: %s (Rest einer npm-Installation)", f.Path)
	}
	return fmt.Sprintf("im Suchpfad steht ein anderes opencode zuerst: %s", f.Path)
}

func (e *env) samePath(a, b string) bool {
	if e.goos == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// foreignCLI returns the opencode the search path finds first when it is not ours.
func (e *env) foreignCLI() *foreignCLI {
	found, err := exec.LookPath("opencode")
	if err != nil {
		return nil
	}
	resolved, _ := filepath.EvalSymlinks(found)
	managed, _ := filepath.EvalSymlinks(e.cliPath())
	if resolved == "" {
		resolved = found
	}
	if managed != "" && e.samePath(resolved, managed) {
		return nil
	}
	f := &foreignCLI{Path: found}
	e.recognizeNpm(f)
	return f
}

// recognizeNpm: is the file in npm's global folder, and which package put it there?
func (e *env) recognizeNpm(f *foreignCLI) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return
	}
	prefix, err := e.run(30*time.Second, npm, "prefix", "-g")
	if err != nil {
		return
	}
	prefix = strings.TrimSpace(prefix)
	bin := prefix
	if e.goos != "windows" {
		bin = filepath.Join(prefix, "bin")
	}
	if !e.samePath(filepath.Dir(f.Path), bin) {
		return
	}
	f.Manager, f.binDir = "npm", bin
	root, err := e.run(30*time.Second, npm, "root", "-g")
	if err != nil {
		return
	}
	f.root = strings.TrimSpace(root)
	f.Package = npmPackageWithBin(f.root, "opencode")
}

// npmPackageWithBin finds the installed global package that provides the command name.
func npmPackageWithBin(root, name string) string {
	var candidates []string
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.HasPrefix(entry.Name(), "@") {
			scoped, _ := os.ReadDir(filepath.Join(root, entry.Name()))
			for _, s := range scoped {
				candidates = append(candidates, entry.Name()+"/"+s.Name())
			}
			continue
		}
		candidates = append(candidates, entry.Name())
	}
	for _, pkg := range candidates {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pkg), "package.json"))
		if err != nil {
			continue
		}
		var meta struct {
			Name string          `json:"name"`
			Bin  json.RawMessage `json:"bin"`
		}
		if json.Unmarshal(data, &meta) != nil || len(meta.Bin) == 0 {
			continue
		}
		var bins map[string]string
		if json.Unmarshal(meta.Bin, &bins) == nil {
			if _, ok := bins[name]; ok {
				return pkg
			}
			continue
		}
		// "bin": "path" means a command named like the package (without the scope).
		var single string
		if json.Unmarshal(meta.Bin, &single) == nil && pkg[strings.LastIndex(pkg, "/")+1:] == name {
			return pkg
		}
	}
	return ""
}

var shimTarget = regexp.MustCompile(`(?i)node_modules[\\/]+((?:@[^\\/"']+[\\/]+)?[^\\/"']+)`)

// removeShims deletes npm's starters for opencode in its folder when the package they
// start is gone – leftovers of an uninstall that did not clean up.
func (e *env) removeShims(f *foreignCLI) []string {
	var removed []string
	for _, name := range []string{"opencode", "opencode.cmd", "opencode.ps1"} {
		p := filepath.Join(f.binDir, name)
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		var pkg string
		if info.Mode()&os.ModeSymlink != 0 {
			// Unix: a link into node_modules; gone when its target is gone.
			if _, err := os.Stat(p); err == nil {
				continue
			}
			pkg = "?"
		} else {
			data, err := os.ReadFile(p)
			if err != nil || len(data) > 64<<10 {
				continue
			}
			m := shimTarget.FindSubmatch(data)
			if m == nil {
				continue // not an npm starter: left alone
			}
			pkg = strings.ReplaceAll(string(m[1]), `\`, "/")
			if f.root != "" && exists(filepath.Join(f.root, filepath.FromSlash(pkg))) {
				continue // the package is still there
			}
		}
		if os.Remove(p) == nil {
			removed = append(removed, p)
		}
	}
	return removed
}

// removeForeign takes an npm installation of opencode away: the package with npm, then
// what npm left behind. Other kinds of installation are only named.
func removeForeign(e *env) int {
	set, st := e.loadSettings(), e.loadState()
	m, _, _ := loadManifest(set.Sources, set.Channel, st.Serial)
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	f := e.foreignCLI()
	if f == nil {
		e.say("✓ Im Suchpfad steht kein anderes opencode vor %s", e.cliPath())
		return exitOK
	}
	e.say("• %s", f.describe())
	if f.Manager != "npm" {
		e.say("✗ Diese Installation stammt nicht von npm; bitte mit dem Programm entfernen, mit dem sie installiert wurde, oder die Datei löschen.")
		return exitProblem
	}
	if f.Package != "" {
		npm, _ := exec.LookPath("npm")
		e.say("entferne das npm-Paket %s …", f.Package)
		if _, err := e.run(5*time.Minute, npm, "uninstall", "-g", f.Package); err != nil {
			e.say("✗ %v", err)
			return exitProblem
		}
		e.say("✓ npm-Paket %s entfernt", f.Package)
	}
	for _, p := range e.removeShims(f) {
		e.say("✓ Rest entfernt: %s", p)
	}
	if left := e.foreignCLI(); left != nil {
		e.say("✗ %s", left.describe())
		return exitProblem
	}
	e.say("✓ »opencode« startet jetzt %s (in neuen Terminal-Fenstern)", e.cliPath())
	return exitOK
}
