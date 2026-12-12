package main

// Git Bash on Windows: opencode runs the models' shell commands in the shell its service is
// told of (SHELL first; OPENCODE_GIT_BASH_PATH alone still picks PowerShell). In Git Bash the
// models fail far fewer commands than in PowerShell 5.1, so brain-setup points the service at
// one: a Git for Windows that is there already, else its own PortableGit in <base>\git,
// installed for the user without administrator rights.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// gitVersionFile beside the own copy says which version of the manifest it is.
const gitVersionFile = ".brain-setup-version"

// gitLookup: how Git for Windows is looked for; tests put stand-ins in.
type gitLookup struct {
	getenv   func(string) string
	lookPath func(string) (string, error)
	exists   func(string) bool
}

var gitLookups = gitLookup{getenv: os.Getenv, lookPath: exec.LookPath, exists: exists}

func (e *env) gitDir() string { return filepath.Join(e.base, "git") }

func gitBashIn(dir string) string { return filepath.Join(dir, "bin", "bash.exe") }

// findGitBash: bash.exe of a Git for Windows installed by the user or the IT (the usual
// folders, then the git.exe on PATH), else the own copy (own; "" to leave it out). Only
// Windows has one; WSL's bash.exe in System32 is never taken.
func findGitBash(goos string, l gitLookup, own string) string {
	if goos != "windows" {
		return ""
	}
	var candidates []string
	for _, c := range []struct{ env, sub string }{
		{"ProgramFiles", "Git"}, {"ProgramFiles(x86)", "Git"}, {"LOCALAPPDATA", filepath.Join("Programs", "Git")},
	} {
		// Without the variable the path would be relative: never taken.
		if root := l.getenv(c.env); root != "" {
			candidates = append(candidates, gitBashIn(filepath.Join(root, c.sub)))
		}
	}
	if git, err := l.lookPath("git.exe"); err == nil && git != "" {
		// <git>\cmd\git.exe or <git>\bin\git.exe: two levels up; <git>\mingw64\bin\git.exe: three.
		up := filepath.Dir(filepath.Dir(git))
		candidates = append(candidates, gitBashIn(up), gitBashIn(filepath.Dir(up)))
	}
	if own != "" {
		candidates = append(candidates, own)
	}
	for _, c := range candidates {
		if l.exists(c) {
			return c
		}
	}
	return ""
}

// gitBash: the bash.exe the opencode service is to use; "" where there is none (or not Windows).
func (e *env) gitBash() string {
	return findGitBash(e.goos, gitLookups, gitBashIn(e.gitDir()))
}

// ownGitVersion: the version of brain-setup's own copy; "" without one that works.
func (e *env) ownGitVersion() string {
	if !gitLookups.exists(gitBashIn(e.gitDir())) {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(e.gitDir(), gitVersionFile))
	return strings.TrimSpace(string(data))
}

// git brings the own PortableGit – only where no other Git Bash is there.
func (r *runner) git() {
	e, m := r.e, r.m
	if e.goos != "windows" || m.Git == nil || findGitBash(e.goos, gitLookups, "") != "" {
		return
	}
	installed := e.ownGitVersion()
	if !m.Git.wants(installed, "minimum") {
		return
	}
	label := fmt.Sprintf("Git Bash: %s → %s", orNone(installed), m.Git.Version)
	switch {
	case r.dry:
		r.deviations = append(r.deviations, label)
	case installed != "" && r.isBusy():
		// A running session may be using the old copy: its files cannot be moved.
		r.deferred = append(r.deferred, label+busyNote)
	default:
		file, err := r.fetch(m.Git)
		if err == nil {
			err = e.installGit(file, m.Git.Version)
		}
		if err != nil {
			// Not a problem of the run: an opencode update of the same run stays (a failed
			// download must not take it back); the shell stays as it was and the next run tries again.
			r.deferred = append(r.deferred, label+" gescheitert ("+err.Error()+") – neuer Versuch beim nächsten Update")
			return
		}
		os.Remove(file)
		r.done = append(r.done, label)
	}
}

// installGit unpacks PortableGit (a 7-Zip self-extractor, zipped for the download) into a
// folder beside the target and swaps it in; the copy before is removed.
func (e *env) installGit(file, version string) error {
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(e.base, ".git-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	sfx := file
	if strings.HasSuffix(strings.ToLower(file), ".zip") {
		if sfx, err = unzipInstaller(file, work); err != nil {
			return err
		}
	}
	fresh := filepath.Join(work, "git")
	e.say("richte Git Bash ein (das dauert ein bis zwei Minuten) …")
	// -o<folder> -y: unpack there without questions; PortableGit's own post-install runs before it ends.
	if _, err := e.run(10*time.Minute, sfx, "-o"+fresh, "-y"); err != nil {
		return err
	}
	if !exists(gitBashIn(fresh)) {
		return errors.New("nach dem Entpacken fehlt bin\\bash.exe")
	}
	if err := os.WriteFile(filepath.Join(fresh, gitVersionFile), []byte(version+"\n"), 0o644); err != nil {
		return err
	}
	dir, old := e.gitDir(), filepath.Join(work, "old")
	had := exists(dir)
	if had {
		if err := renameRetry(dir, old); err != nil {
			return err
		}
	}
	if err := renameRetry(fresh, dir); err != nil {
		if had {
			os.Rename(old, dir)
		}
		return err
	}
	return nil
}

// renameRetry: on Windows a folder just written may still be held (a virus scanner, the end of
// the post-install): a few tries before giving up.
func renameRetry(from, to string) error {
	var err error
	for i := 0; i < 15; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return err
}

// serviceEnvironmentFor: what the opencode service runs with on every device – without Claude
// Code's skills, CLAUDE.md and rules (opencode loads them from ~/.claude unless told not to), so
// only the configuration brain-setup gives counts. On Windows also Git Bash as the shell (bash:
// its bash.exe; none found: as before), with MSYS_NO_PATHCONV, without which Git Bash rewrites
// arguments for Windows programs (»/v1/api« → »C:/Program Files/Git/v1/api«). On a Mac without
// Apple's developer tools a PATH with brain-setup's stand-ins first (applePath, appletools.go).
func serviceEnvironmentFor(goos, bash, applePath string) [][2]string {
	env := [][2]string{{"OPENCODE_DISABLE_CLAUDE_CODE", "1"}}
	if goos == "windows" && bash != "" {
		env = append(env, [2]string{"SHELL", bash}, [2]string{"OPENCODE_GIT_BASH_PATH", bash}, [2]string{"MSYS_NO_PATHCONV", "1"})
	}
	if goos == "darwin" && applePath != "" {
		env = append(env, [2]string{"PATH", applePath})
	}
	return env
}

// slashPath: a Windows path with forward slashes, which Git Bash, PowerShell and cmd all read
// (»C:/…«, »//server/share/…«); a backslash outside quotes is lost in bash (»C:\a\b« → »C:ab«).
func slashPath(goos, path string) string {
	if goos != "windows" {
		return path
	}
	return strings.ReplaceAll(path, `\`, "/")
}
