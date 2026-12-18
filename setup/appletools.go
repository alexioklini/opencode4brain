package main

// Macs without Apple's developer tools (Command Line Tools or Xcode) – most bank Macs. There
// /usr/bin/git, /usr/bin/python3 and a few more are only Apple's stand-ins: started, they open
// the window »Install Command Line Developer Tools« (which needs an administrator) instead of
// running. On mac-test (beta 113, 2026-12-12) it came from the model's own commands in the chat
// shell (`python3 …` beside the shared Python), opencode itself calls git for a chat folder that
// lies in a Git project, and Python scripts of the skills may call git as well.
//
// On such a Mac the opencode service gets a PATH with a folder of brain-setup's first: python3
// there starts the shared Python (python-env), the other names say in one line that the
// program is not on this Mac and end with 127 – without the window. Everything the service
// starts finds them: opencode's own git (it takes the git it finds unless that is Apple's
// /usr/bin/git), the chat shell, plugins and their scripts. A Mac with the tools is left as
// it is; once they come, the PATH goes again.

import (
	"os"
	"path/filepath"
	"strings"
)

// appleStandIns: the names in /usr/bin that only stand in for the developer tools and that a
// chat may call; python3 is handled on its own.
// strings and the binary tools came later (mac-test, beta 213: `unzip -p … | strings` opened the
// window, which then hid the app's own buttons).
var appleStandIns = []string{"git", "pip3", "xcrun", "make", "cc", "c++", "gcc", "g++", "clang", "clang++",
	"strings", "nm", "otool", "objdump", "size", "strip", "lipo", "ar", "as", "ld", "ranlib", "libtool",
	"install_name_tool", "dwarfdump", "dsymutil", "lldb", "gdb", "cpp", "m4", "flex", "lex", "bison", "yacc",
	"gperf", "ctags", "indent", "unifdef", "gcov", "swift", "swiftc", "xcodebuild"}

// appleSystemPath: the search path a program started by launchd has (brain-setup, and so the
// service), with /usr/local/bin before it as in a terminal.
const appleSystemPath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

type appleLookup struct {
	resolve func(string) (string, error) // the folder /var/db/xcode_select_link points at
	exists  func(string) bool
}

var appleLookups = appleLookup{resolve: filepath.EvalSymlinks, exists: exists}

// appleDeveloperTools: whether a real git of Apple's developer tools is there – in the folder
// chosen with xcode-select, Xcode or the Command Line Tools (what opencode looks at, too).
// Nothing is started: `xcode-select -p` itself would be harmless, `git --version` not.
func appleDeveloperTools(l appleLookup) bool {
	dirs := []string{"/Applications/Xcode.app/Contents/Developer", "/Library/Developer/CommandLineTools"}
	if dir, err := l.resolve("/var/db/xcode_select_link"); err == nil && dir != "" {
		dirs = append([]string{dir}, dirs...)
	}
	for _, dir := range dirs {
		if l.exists(filepath.Join(dir, "usr", "bin", "git")) {
			return true
		}
	}
	return false
}

// appleStandInDir: brain-setup's folder of stand-ins.
func (e *env) appleStandInDir() string { return filepath.Join(e.base, "ohne-entwicklerwerkzeuge") }

// appleServicePath: the PATH the opencode service is given on a Mac without the developer
// tools; "" elsewhere (other systems, a Mac with them).
func (e *env) appleServicePath() string {
	if e.goos != "darwin" || appleDeveloperTools(appleLookups) {
		return ""
	}
	return e.appleStandInDir() + ":" + appleSystemPath
}

// ownServicePath: a PATH of the service that brain-setup set (it starts with its folder).
func (e *env) ownServicePath(value string) bool {
	return strings.HasPrefix(value, e.appleStandInDir()+":")
}

// appleStandInFiles: name → content of every file of the folder.
func (e *env) appleStandInFiles() map[string]string {
	files := map[string]string{}
	for _, name := range appleStandIns {
		files[name] = "#!/bin/sh\n" +
			"# brain-setup: Apple's developer tools are not on this Mac; /usr/bin/" + name + " would only open\n" +
			"# the window to install them.\n" +
			"echo \"" + name + ": auf diesem Mac nicht vorhanden (Apples Entwicklerwerkzeuge sind nicht installiert). Ohne " + name + " weiterarbeiten, nicht installieren.\" >&2\n" +
			"exit 127\n"
	}
	env := filepath.Join(e.configDir(), "python-env")
	files["python3"] = "#!/bin/sh\n" +
		"# brain-setup: Apple's developer tools are not on this Mac; /usr/bin/python3 would only open\n" +
		"# the window to install them. The shared Python of brain-setup instead.\n" +
		"for p in " + shQuote(filepath.Join(env, "venv", "bin", "python")) + " " + shQuote(filepath.Join(env, "python", "bin", "python3")) + "; do\n" +
		"  if [ -x \"$p\" ]; then exec \"$p\" \"$@\"; fi\n" +
		"done\n" +
		"echo \"python3: auf diesem Mac nicht vorhanden (Apples Entwicklerwerkzeuge sind nicht installiert, Python ist noch nicht eingerichtet).\" >&2\n" +
		"exit 127\n"
	return files
}

// shQuote: a word for sh in single quotes.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appleStandInsMissing: the names whose file is missing or differs.
func (e *env) appleStandInsMissing() []string {
	var missing []string
	for _, name := range append(append([]string{}, appleStandIns...), "python3") {
		data, err := os.ReadFile(filepath.Join(e.appleStandInDir(), name))
		if err != nil || string(data) != e.appleStandInFiles()[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

// appleTools writes the folder where the service is to get it (a check only names it).
// Before the service's PATH points at it, so that it is never there without them.
func (r *runner) appleTools() {
	e := r.e
	if e.appleServicePath() == "" {
		return
	}
	missing := e.appleStandInsMissing()
	if len(missing) == 0 {
		return
	}
	label := "ohne Apples Entwicklerwerkzeuge: Stellvertreter für " + strings.Join(missing, ", ")
	if r.dry {
		r.deviations = append(r.deviations, label)
		return
	}
	files := e.appleStandInFiles()
	for _, name := range missing {
		if err := writeAtomic(filepath.Join(e.appleStandInDir(), name), []byte(files[name]), 0o755); err != nil {
			r.problems = append(r.problems, label+": "+err.Error())
			return
		}
	}
	r.done = append(r.done, label)
}
