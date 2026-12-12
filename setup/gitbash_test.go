package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeGit: a Windows as the lookups see it – these variables, this git.exe on PATH, these files.
func fakeGit(vars map[string]string, git string, files ...string) gitLookup {
	have := map[string]bool{}
	for _, f := range files {
		have[f] = true
	}
	return gitLookup{
		getenv: func(k string) string { return vars[k] },
		lookPath: func(string) (string, error) {
			if git == "" {
				return "", errors.New("not found")
			}
			return git, nil
		},
		exists: func(p string) bool { return have[filepath.ToSlash(p)] }, // Windows joins with `\`
	}
}

func TestFindGitBash(t *testing.T) {
	vars := map[string]string{"ProgramFiles": "C:/Program Files", "ProgramFiles(x86)": "C:/Program Files (x86)", "LOCALAPPDATA": "C:/Users/anna/AppData/Local"}
	own := "C:/Users/anna/.brain-setup/git/bin/bash.exe"
	machine := "C:/Program Files/Git/bin/bash.exe"
	for _, c := range []struct {
		name  string
		goos  string
		vars  map[string]string
		git   string
		files []string
		want  string
	}{
		{"not windows", "darwin", vars, "", []string{machine}, ""},
		{"none", "windows", vars, "", nil, ""},
		{"program files", "windows", vars, "", []string{machine, own}, machine},
		{"x86", "windows", vars, "", []string{"C:/Program Files (x86)/Git/bin/bash.exe", own}, "C:/Program Files (x86)/Git/bin/bash.exe"},
		{"for the user", "windows", vars, "", []string{"C:/Users/anna/AppData/Local/Programs/Git/bin/bash.exe"}, "C:/Users/anna/AppData/Local/Programs/Git/bin/bash.exe"},
		{"git on PATH, cmd", "windows", vars, "D:/Tools/Git/cmd/git.exe", []string{"D:/Tools/Git/bin/bash.exe", own}, "D:/Tools/Git/bin/bash.exe"},
		{"git on PATH, mingw64", "windows", vars, "D:/Tools/Git/mingw64/bin/git.exe", []string{"D:/Tools/Git/bin/bash.exe"}, "D:/Tools/Git/bin/bash.exe"},
		{"own copy last", "windows", vars, "", []string{own}, own},
		// Without the variables no relative path is ever looked at.
		{"no variables", "windows", map[string]string{}, "", []string{"Git/bin/bash.exe", "Programs/Git/bin/bash.exe"}, ""},
	} {
		if got := filepath.ToSlash(findGitBash(c.goos, fakeGit(c.vars, c.git, c.files...), own)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := findGitBash("windows", fakeGit(vars, "", own), ""); got != "" {
		t.Errorf("own copy left out: %q", got)
	}
}

func TestServiceEnvironmentPerPlatform(t *testing.T) {
	base := [][2]string{{"OPENCODE_DISABLE_CLAUDE_CODE", "1"}}
	if got := serviceEnvironmentFor("darwin", "/bin/bash", ""); !reflect.DeepEqual(got, base) {
		t.Errorf("macOS: %v", got)
	}
	if got := serviceEnvironmentFor("windows", "", "/x:/usr/bin"); !reflect.DeepEqual(got, base) {
		t.Errorf("Windows without Git Bash: %v", got)
	}
	bash := `C:\Program Files\Git\bin\bash.exe`
	want := append(base, [2]string{"SHELL", bash}, [2]string{"OPENCODE_GIT_BASH_PATH", bash}, [2]string{"MSYS_NO_PATHCONV", "1"})
	if got := serviceEnvironmentFor("windows", bash, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("Windows: %v", got)
	}
}

func TestShellProgramForms(t *testing.T) {
	none := func(string) string { return "" }
	short := func(string) string { return `C:\Users\ANNAMA~1\BRAIN-~1\BRAIN-~1.EXE` }
	for _, c := range []struct {
		name, goos, path string
		short            func(string) string
		bash             bool
		want             string
	}{
		{"macOS", "darwin", "/Users/anna/.brain-setup/brain-setup", none, false, `'/Users/anna/.brain-setup/brain-setup'`},
		{"bare", "windows", `C:\Users\anna\.brain-setup\brain-setup.exe`, none, true, `C:/Users/anna/.brain-setup/brain-setup.exe`},
		{"bare without Git Bash", "windows", `C:\Users\anna\.brain-setup\brain-setup.exe`, none, false, `C:/Users/anna/.brain-setup/brain-setup.exe`},
		{"short form", "windows", `C:\Users\Anna Maria\.brain-setup\brain-setup.exe`, short, true, `C:/Users/ANNAMA~1/BRAIN-~1/BRAIN-~1.EXE`},
		{"share", "windows", `\\server\home\anna\brain-setup.exe`, none, true, `//server/home/anna/brain-setup.exe`},
		{"bash quoted", "windows", `C:\Users\Anna Maria\.brain-setup\brain-setup.exe`, none, true, `'C:/Users/Anna Maria/.brain-setup/brain-setup.exe'`},
		{"bash quote in it", "windows", `C:\Users\O'Brien Pat\.brain-setup\brain-setup.exe`, none, true, `'C:/Users/O'\''Brien Pat/.brain-setup/brain-setup.exe'`},
		{"PowerShell", "windows", `C:\Users\Anna Maria\.brain-setup\brain-setup.exe`, none, false, `& 'C:\Users\Anna Maria\.brain-setup\brain-setup.exe'`},
	} {
		if got := shellProgramFor(c.goos, c.path, c.short, c.bash); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// What the models' own automations look like is still recognised (mendForeignCommand).
	for _, cmd := range []string{"C:/Users/anna/.brain-setup/brain-setup.exe agents exec x1 --trigger schedule",
		"'C:/Users/Anna Maria/.brain-setup/brain-setup.exe' agents exec x1 --trigger schedule"} {
		if m := ownCommand.FindStringSubmatch(cmd); m == nil || m[2] != "agents exec x1 --trigger schedule" {
			t.Errorf("not recognised: %s", cmd)
		}
	}
}

// A stand-in for PortableGit's self-extractor: »-o<folder> -y« makes <folder>\bin\bash.exe.
const fakeSFX = "#!/bin/sh\ndir=\"${1#-o}\"\n[ \"$2\" = -y ] || exit 3\nmkdir -p \"$dir/bin\" && echo bash > \"$dir/bin/bash.exe\"\n"

func TestGitInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for the self-extractor is a shell script")
	}
	saved := gitLookups
	t.Cleanup(func() { gitLookups = saved })
	gitLookups = gitLookup{getenv: func(string) string { return "" }, lookPath: func(string) (string, error) { return "", errors.New("no") }, exists: exists}

	source := t.TempDir()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "PortableGit-2.56.1.2-arm64.7z.exe", Method: zip.Deflate}
	h.SetMode(0o755)
	w, _ := z.CreateHeader(h)
	io.WriteString(w, fakeSFX)
	z.Close()
	os.MkdirAll(filepath.Join(source, "files"), 0o755)
	os.WriteFile(filepath.Join(source, "files", "PortableGit-2.56.1.2-arm64.zip"), buf.Bytes(), 0o644)
	sum := sha256.Sum256(buf.Bytes())
	m := &manifest{Git: &product{Version: "2.56.1.2", Policy: "minimum", Files: map[string]artifact{
		"windows-arm64": {File: "PortableGit-2.56.1.2-arm64.zip", SHA256: hex.EncodeToString(sum[:])}}}}

	e := &env{home: t.TempDir(), goos: "windows", goarch: "arm64", out: io.Discard, log: io.Discard, now: time.Now}
	e.base = filepath.Join(e.home, ".brain-setup")
	newRunner := func(dry bool) *runner {
		return &runner{e: e, m: m, set: &settings{Sources: []string{source}}, dry: dry, busyKnown: true}
	}

	r := newRunner(true)
	r.git()
	if want := []string{"Git Bash: nicht installiert → 2.56.1.2"}; !reflect.DeepEqual(r.deviations, want) || len(r.done) > 0 {
		t.Fatalf("check: %v / %v", r.deviations, r.done)
	}
	r = newRunner(false)
	r.git()
	if len(r.problems) > 0 || !reflect.DeepEqual(r.done, []string{"Git Bash: nicht installiert → 2.56.1.2"}) {
		t.Fatalf("install: %v / %v", r.problems, r.done)
	}
	if e.ownGitVersion() != "2.56.1.2" || e.gitBash() != gitBashIn(e.gitDir()) {
		t.Errorf("own copy: %q, bash %q", e.ownGitVersion(), e.gitBash())
	}
	if left, _ := filepath.Glob(filepath.Join(e.base, ".git-*")); len(left) > 0 {
		t.Errorf("work folder left: %v", left)
	}
	r = newRunner(false)
	r.git()
	if len(r.done)+len(r.deviations)+len(r.problems) > 0 {
		t.Errorf("at the wanted version, yet: %v %v %v", r.done, r.deviations, r.problems)
	}

	// An older own copy is replaced – not while a session runs.
	os.WriteFile(filepath.Join(e.gitDir(), gitVersionFile), []byte("2.50.0\n"), 0o644)
	os.WriteFile(filepath.Join(e.gitDir(), "old-file"), nil, 0o644)
	r = newRunner(false)
	r.busy = true
	r.git()
	if len(r.deferred) != 1 || len(r.done) > 0 {
		t.Errorf("busy: %v / %v", r.deferred, r.done)
	}
	r = newRunner(false)
	r.git()
	if !reflect.DeepEqual(r.done, []string{"Git Bash: 2.50.0 → 2.56.1.2"}) || exists(filepath.Join(e.gitDir(), "old-file")) {
		t.Errorf("update: %v %v", r.done, r.problems)
	}

	// A Git for Windows of the device's own: nothing of brain-setup's is brought.
	os.RemoveAll(e.gitDir())
	machine := filepath.Join(t.TempDir(), "Program Files")
	os.MkdirAll(filepath.Join(machine, "Git", "bin"), 0o755)
	os.WriteFile(gitBashIn(filepath.Join(machine, "Git")), nil, 0o644)
	gitLookups.getenv = func(k string) string {
		if k == "ProgramFiles" {
			return machine
		}
		return ""
	}
	r = newRunner(true)
	r.git()
	if len(r.deviations) > 0 || e.gitBash() != gitBashIn(filepath.Join(machine, "Git")) {
		t.Errorf("own Git for Windows: %v, bash %q", r.deviations, e.gitBash())
	}
	if got := serviceEnvironmentFor(e.goos, e.gitBash(), ""); len(got) != 4 || got[1][1] != e.gitBash() {
		t.Errorf("service environment: %v", got)
	}

	// macOS and Linux: never.
	e.goos = runtime.GOOS
	os.RemoveAll(machine)
	r = newRunner(true)
	r.git()
	if len(r.deviations) > 0 || !strings.HasPrefix(e.platform(), runtime.GOOS) {
		t.Errorf("not Windows: %v", r.deviations)
	}
}

func TestSlashPath(t *testing.T) {
	for in, want := range map[string]string{`C:\a\b`: "C:/a/b", `\\server\share\x`: "//server/share/x", `T:\Akten`: "T:/Akten", "C:/x": "C:/x"} {
		if got := slashPath("windows", in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if got := slashPath("darwin", `a\b`); got != `a\b` {
		t.Errorf("macOS: %s", got)
	}
}
