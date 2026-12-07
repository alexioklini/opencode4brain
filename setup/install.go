package main

// Putting programs in place: the opencode CLI, the desktop app and this program itself.

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// replaceFile moves a finished file to its place. Windows does not let go of a running
// program's file but allows renaming it, so the old one steps aside and is removed later.
func (e *env) replaceFile(fresh, target string) error {
	if e.goos == "windows" && exists(target) {
		aside := fmt.Sprintf("%s.old-%d", target, e.now().UnixNano())
		if err := os.Rename(target, aside); err != nil {
			return err
		}
		if err := os.Rename(fresh, target); err != nil {
			os.Rename(aside, target)
			return err
		}
		return nil
	}
	return os.Rename(fresh, target)
}

// pluginRepo: the plugins from this repository (opencode4brain, wiki) as opencode caches them.
const pluginRepo = "alexioklini/opencode4brain"

var pluginRef = regexp.MustCompile(`alexioklini/opencode4brain(?:\.git)?#([^"'\s]+)`)

// pluginCacheDir: where opencode keeps the installed plugin packages, one folder per version
// (xdg-basedir: ~/.cache/opencode on every system unless XDG_CACHE_HOME says otherwise).
func (e *env) pluginCacheDir() string {
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "opencode", "npm")
	}
	return filepath.Join(e.home, ".cache", "opencode", "npm")
}

// prunePluginCache removes the folders opencode keeps for plugin versions of this repository
// that the configuration no longer names: opencode loads a new folder for every version and
// never deletes the old ones. Only folders whose package.json points at this repository are
// touched; nothing at all when the configuration names none (unreadable, not set up). A folder
// still in use on Windows stays and goes at the next update.
func (e *env) prunePluginCache() {
	keep := map[string]bool{}
	for _, f := range []string{e.configFile(), filepath.Join(e.configDir(), "tui.json")} {
		data, _ := os.ReadFile(f)
		for _, m := range pluginRef.FindAllStringSubmatch(string(data), -1) {
			keep[m[1]] = true
		}
	}
	if len(keep) == 0 {
		return
	}
	dirs, _ := os.ReadDir(e.pluginCacheDir())
	removed := 0
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		dir := filepath.Join(e.pluginCacheDir(), d.Name())
		refs := cachedPluginRefs(dir)
		if len(refs) == 0 {
			continue
		}
		used := false
		for _, ref := range refs {
			used = used || keep[ref]
		}
		if !used && os.RemoveAll(dir) == nil {
			removed++
		}
	}
	if removed > 0 {
		e.say("• %d alte Plugin-Versionen aus dem Cache von opencode entfernt", removed)
	}
}

// cachedPluginRefs: the git refs of this repository a cache folder holds (package.json in the
// folder or one level down); none when it holds anything else.
func cachedPluginRefs(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*", "package.json"))
	files = append(files, filepath.Join(dir, "package.json"))
	var refs []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var pkg struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if json.Unmarshal(data, &pkg) != nil {
			continue
		}
		for _, spec := range pkg.Dependencies {
			if !strings.Contains(spec, pluginRepo) {
				return nil // something else in the same folder: leave it alone
			}
			if m := pluginRef.FindStringSubmatch(spec); m != nil {
				refs = append(refs, m[1])
			}
		}
	}
	return refs
}

// removeLeftovers deletes files an earlier replacement had to leave behind.
func (e *env) removeLeftovers() {
	for _, pattern := range []string{e.cliPath() + ".old-*", e.selfPath() + ".old-*"} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			os.Remove(m)
		}
	}
	// A Git Bash installation that was broken off (gitbash.go); not one another run is at.
	matches, _ := filepath.Glob(filepath.Join(e.base, ".git-*"))
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil && time.Since(info.ModTime()) > time.Hour {
			os.RemoveAll(m)
		}
	}
}

// installCLI takes the opencode program out of the release archive into ~/.opencode/bin.
func (e *env) installCLI(archive string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	name := e.exe("opencode")
	for _, f := range z.File {
		if filepath.Base(f.Name) != name || f.FileInfo().IsDir() {
			continue
		}
		target := e.cliPath()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		fresh := fmt.Sprintf("%s.new-%d", target, os.Getpid())
		if err := extract(f, fresh); err != nil {
			os.Remove(fresh)
			return err
		}
		if err := e.replaceFile(fresh, target); err != nil {
			os.Remove(fresh)
			return err
		}
		return nil
	}
	return fmt.Errorf("%s enthält kein %s", filepath.Base(archive), name)
}

func extract(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ensureOnPath makes a freshly installed opencode findable in new terminals, the way
// opencode's own installer does it.
func (e *env) ensureOnPath() string {
	dir := filepath.Dir(e.cliPath())
	if e.goos == "windows" {
		script := `$d=$env:BRAIN_SETUP_DIR; $p=[Environment]::GetEnvironmentVariable('Path','User'); ` +
			`if(-not $p){$p=''}; if(($p -split ';') -notcontains $d){[Environment]::SetEnvironmentVariable('Path',($p.TrimEnd(';')+';'+$d).TrimStart(';'),'User'); 'added'}`
		os.Setenv("BRAIN_SETUP_DIR", dir)
		out, err := e.run(time.Minute, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		if err == nil && strings.Contains(out, "added") {
			return "Suchpfad des Nutzers um " + dir + " ergänzt (gilt in neuen Fenstern)"
		}
		return ""
	}
	rc := filepath.Join(e.home, ".zshrc")
	if shell := os.Getenv("SHELL"); strings.HasSuffix(shell, "bash") {
		rc = filepath.Join(e.home, ".bashrc")
	}
	data, _ := os.ReadFile(rc)
	if strings.Contains(string(data), ".opencode/bin") {
		return ""
	}
	f, err := os.OpenFile(rc, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return ""
	}
	defer f.Close()
	lead := "\n"
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		lead = "\n\n"
	}
	fmt.Fprintf(f, "%s# opencode\nexport PATH=\"$HOME/.opencode/bin:$PATH\"\n", lead)
	return filepath.Base(rc) + " um ~/.opencode/bin im Suchpfad ergänzt (gilt in neuen Fenstern)"
}

// ---- desktop app ---------------------------------------------------------------------------

const desktopApp = "OpenCode.app"

var plistVersion = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`)

// desktopPlaces: where the app may lie on macOS, the system's folder before the user's own.
func (e *env) desktopPlaces() []string {
	if e.apps != nil {
		return e.apps
	}
	return []string{filepath.Join("/Applications", desktopApp), filepath.Join(e.home, "Applications", desktopApp)}
}

// desktopVersion returns the installed version of the desktop app and, on macOS, where it lies.
func (e *env) desktopVersion() (string, string) {
	if e.goos == "windows" {
		script := `$k='Software\Microsoft\Windows\CurrentVersion\Uninstall\*'; ` +
			`Get-ItemProperty "HKCU:\$k","HKLM:\$k","HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*" -ErrorAction SilentlyContinue | ` +
			`Where-Object { $_.DisplayName -like 'OpenCode*' } | Select-Object -First 1 -ExpandProperty DisplayVersion`
		out, err := e.run(time.Minute, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		if err != nil {
			return "", ""
		}
		return versionPattern.FindString(out), ""
	}
	for _, place := range e.desktopPlaces() {
		plist := filepath.Join(place, "Contents", "Info.plist")
		data, err := os.ReadFile(plist)
		if err != nil {
			continue
		}
		if m := plistVersion.FindSubmatch(data); m != nil {
			return versionPattern.FindString(string(m[1])), place
		}
		// A binary property list.
		if out, err := e.run(20*time.Second, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", plist); err == nil {
			return versionPattern.FindString(out), place
		}
	}
	return "", ""
}

func (e *env) desktopRunning(place string) bool {
	if e.goos == "windows" {
		// By the full path: the name alone (OpenCode.exe) also matches the CLI (opencode.exe),
		// Windows does not tell case apart.
		return processRunning(e.desktopExe())
	}
	if place == "" {
		return false
	}
	_, err := e.run(20*time.Second, "/usr/bin/pgrep", "-f", place+"/Contents/MacOS/")
	return err == nil
}

// installDesktop installs the desktop app from the release file: on macOS the zipped app
// is unpacked and swapped in, on Windows the installer runs without questions.
func (e *env) installDesktop(file, place string) error {
	if e.goos == "windows" {
		if strings.HasSuffix(strings.ToLower(file), ".zip") {
			work, err := os.MkdirTemp(filepath.Dir(file), "desktop-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(work)
			if file, err = unzipInstaller(file, work); err != nil {
				return err
			}
		}
		e.say("installiere die Desktop-App (das dauert ein paar Minuten) …")
		_, err := e.run(15*time.Minute, file, "/S")
		return err
	}
	if place == "" {
		place = e.desktopPlaces()[0]
		if !writable(filepath.Dir(place)) {
			place = e.desktopPlaces()[1]
		}
	} else if !writable(filepath.Dir(place)) {
		return fmt.Errorf("%s lässt sich ohne Administratorrechte nicht ersetzen", place)
	}
	parent := filepath.Dir(place)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	// Unpacked beside the target, so the swap is a rename on one volume.
	work, err := os.MkdirTemp(parent, ".brain-setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	// ditto keeps what a signed app needs (links, attributes).
	if _, err := e.run(10*time.Minute, "/usr/bin/ditto", "-x", "-k", file, work); err != nil {
		return err
	}
	fresh := filepath.Join(work, desktopApp)
	if !exists(filepath.Join(fresh, "Contents", "Info.plist")) {
		return errors.New("das Archiv enthält keine " + desktopApp)
	}
	old := filepath.Join(work, "old.app")
	had := exists(place)
	if had {
		if err := os.Rename(place, old); err != nil {
			return err
		}
	}
	if err := os.Rename(fresh, place); err != nil {
		if had {
			os.Rename(old, place)
		}
		return err
	}
	return nil
}

func writable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".brain-setup-probe-")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// ---- this program --------------------------------------------------------------------------

// copySelf puts the running program to ~/.brain-setup, unless it already runs from there.
func (e *env) copySelf() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	target := e.ownProgram()
	if resolved, err := filepath.EvalSymlinks(target); err == nil && resolved == self {
		return e.linkProgram()
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := e.putProgram(data, target); err != nil {
		return err
	}
	return e.linkProgram()
}

// programFrom returns a program as loaded: the file itself, or out of a zip archive (the
// Windows files come zipped, because firewalls refuse .exe downloads) the entry named name.
func programFrom(file, name string) ([]byte, error) {
	if !strings.HasSuffix(strings.ToLower(file), ".zip") {
		return os.ReadFile(file)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	for _, f := range z.File {
		if strings.EqualFold(filepath.Base(f.Name), name) && !f.FileInfo().IsDir() {
			in, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer in.Close()
			return io.ReadAll(in)
		}
	}
	return nil, fmt.Errorf("%s enthält kein %s", filepath.Base(file), name)
}

// unzipInstaller takes the one .exe out of a zipped installer into dir.
func unzipInstaller(file, dir string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	for _, f := range z.File {
		name := filepath.Base(f.Name)
		if strings.HasSuffix(strings.ToLower(name), ".exe") && !f.FileInfo().IsDir() {
			to := filepath.Join(dir, name)
			return to, extract(f, to)
		}
	}
	return "", fmt.Errorf("%s enthält kein Installationsprogramm", filepath.Base(file))
}

// tryProgram runs a new brain-setup once (»version«) from a file of its own and checks that it
// starts and is the version it should be.
func (e *env) tryProgram(data []byte, want string) error {
	dir := filepath.Join(e.base, "downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	trial := filepath.Join(dir, e.exe(fmt.Sprintf("brain-setup-probe-%d", os.Getpid())))
	if err := os.WriteFile(trial, data, 0o755); err != nil {
		return err
	}
	defer os.Remove(trial)
	out, err := e.run(30*time.Second, trial, "version")
	if err != nil {
		return fmt.Errorf("die neue Version startet nicht: %v", err)
	}
	if !strings.Contains(out, want) {
		return fmt.Errorf("die neue Version meldet sich als %q statt %s", strings.TrimSpace(out), want)
	}
	return nil
}

func (e *env) putProgram(data []byte, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	fresh := fmt.Sprintf("%s.new-%d", target, os.Getpid())
	if err := os.WriteFile(fresh, data, 0o755); err != nil {
		return err
	}
	if err := e.replaceFile(fresh, target); err != nil {
		os.Remove(fresh)
		return err
	}
	return nil
}
