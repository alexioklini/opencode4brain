package main

// Putting programs in place: the opencode CLI, the desktop app, this program itself, the
// schedule that runs it, and messages to the user.

import (
	"archive/zip"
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

// removeLeftovers deletes files an earlier replacement had to leave behind.
func (e *env) removeLeftovers() {
	for _, pattern := range []string{e.cliPath() + ".old-*", e.selfPath() + ".old-*"} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			os.Remove(m)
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
		out, _ := e.run(30*time.Second, "tasklist", "/FI", "IMAGENAME eq OpenCode.exe", "/NH")
		return strings.Contains(strings.ToLower(out), "opencode.exe")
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
	target := e.selfPath()
	if resolved, err := filepath.EvalSymlinks(target); err == nil && resolved == self {
		return nil
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	return e.putProgram(data, target)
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

// ---- schedule ------------------------------------------------------------------------------

const (
	agentLabel = "dev.opencode4brain.setup"
	taskName   = "brain-setup"
	// Every four hours, and at login on macOS.
	intervalHours = 4
)

func (e *env) agentPlist() string {
	return filepath.Join(e.home, "Library", "LaunchAgents", agentLabel+".plist")
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func (e *env) schedule() error {
	if e.goos == "windows" {
		if os.Getenv("BRAIN_SETUP_NO_SCHEDULE") != "" {
			return nil
		}
		_, err := e.run(time.Minute, "schtasks", "/Create", "/F", "/TN", taskName, "/SC", "HOURLY", "/MO", fmt.Sprint(intervalHours),
			"/TR", fmt.Sprintf(`"%s" apply --notify`, e.selfPath()))
		return err
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>apply</string><string>--notify</string></array>
	<key>RunAtLoad</key><true/>
	<key>StartInterval</key><integer>%d</integer>
	<key>ProcessType</key><string>Background</string>
	<key>StandardOutPath</key><string>%s</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, agentLabel, xmlEscape(e.selfPath()), intervalHours*3600,
		xmlEscape(filepath.Join(e.base, "launchd.txt")), xmlEscape(filepath.Join(e.base, "launchd.txt")))
	if err := writeAtomic(e.agentPlist(), []byte(plist), 0o644); err != nil {
		return err
	}
	if os.Getenv("BRAIN_SETUP_NO_SCHEDULE") != "" {
		return nil
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	e.run(30*time.Second, "/bin/launchctl", "bootout", domain+"/"+agentLabel)
	_, err := e.run(30*time.Second, "/bin/launchctl", "bootstrap", domain, e.agentPlist())
	return err
}

func (e *env) unschedule() error {
	if e.goos == "windows" {
		if os.Getenv("BRAIN_SETUP_NO_SCHEDULE") != "" {
			return nil
		}
		_, err := e.run(time.Minute, "schtasks", "/Delete", "/F", "/TN", taskName)
		return err
	}
	if os.Getenv("BRAIN_SETUP_NO_SCHEDULE") == "" {
		e.run(30*time.Second, "/bin/launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), agentLabel))
	}
	if err := os.Remove(e.agentPlist()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// scheduled says whether the regular run is set up.
func (e *env) scheduled() bool {
	if e.goos == "windows" {
		_, err := e.run(time.Minute, "schtasks", "/Query", "/TN", taskName)
		return err == nil
	}
	if !exists(e.agentPlist()) {
		return false
	}
	if os.Getenv("BRAIN_SETUP_NO_SCHEDULE") != "" {
		return true
	}
	_, err := e.run(30*time.Second, "/bin/launchctl", "print", fmt.Sprintf("gui/%d/%s", os.Getuid(), agentLabel))
	return err == nil
}

// ---- messages to the user ------------------------------------------------------------------

func (e *env) notifyUser(message string) {
	if os.Getenv("BRAIN_SETUP_NO_NOTIFY") != "" {
		return
	}
	if e.goos == "windows" {
		os.Setenv("BRAIN_SETUP_MESSAGE", message)
		script := `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; ` +
			`$n=New-Object System.Windows.Forms.NotifyIcon; $n.Icon=[System.Drawing.SystemIcons]::Information; $n.Visible=$true; ` +
			`$n.ShowBalloonTip(10000,'opencode',$env:BRAIN_SETUP_MESSAGE,'Info'); Start-Sleep -Seconds 8; $n.Dispose()`
		e.run(time.Minute, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
		return
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(message)
	e.run(20*time.Second, "/usr/bin/osascript", "-e", fmt.Sprintf(`display notification "%s" with title "opencode"`, quoted))
}
