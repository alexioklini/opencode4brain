//go:build darwin

package main

// macOS: the program lives in an app bundle in ~/Applications, so that the menu bar icon
// starts from Finder, Launchpad and at login; ~/.brain-setup/brain-setup points to it for
// the terminal.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	appName       = "Brain Setup"
	bundleID      = "dev.opencode4brain.setup"
	loginLabel    = "dev.opencode4brain.setup.app"
	desktopBundle = "ai.opencode.desktop"
)

func (e *env) appBundle() string { return filepath.Join(e.home, "Applications", appName+".app") }

// cliProgram is the file the terminal command leads to; ownProgram the running variant's
// place; appProgram the program the menu bar icon runs. On macOS they are one file.
func (e *env) cliProgram() string {
	return filepath.Join(e.appBundle(), "Contents", "MacOS", "brain-setup")
}
func (e *env) ownProgram() string { return e.cliProgram() }
func (e *env) appProgram() string { return e.cliProgram() }

// updateAppProgram: after the update the bundle's files of the new version, written by the new
// program itself – its signature seals its own Info.plist and icon (signing_darwin.go), which
// this older program does not know. A new program that cannot do it (never expected): this
// program writes them for the new version, and the new one corrects them at its first run.
func (e *env) updateAppProgram(m *manifest, set *settings) error {
	out, err := exec.Command(e.cliProgram(), "makebundle", e.appBundle(), e.cliProgram()).CombinedOutput()
	if err == nil {
		if note := strings.TrimSpace(string(out)); note != "" {
			e.say("%s", note)
		}
		return nil
	}
	v := version
	if m != nil && m.Setup != nil && m.Setup.Version != "" {
		v = m.Setup.Version
	}
	return e.writeBundleAs(v)
}
func (e *env) ensureCompanion(m *manifest, set *settings) error { return nil }

// linkProgram completes the bundle and points ~/.brain-setup/brain-setup at it.
func (e *env) linkProgram() error {
	if err := e.writeBundleFiles(); err != nil {
		return err
	}
	link := e.selfPath()
	if target, err := os.Readlink(link); err == nil && target == e.cliProgram() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	os.Remove(link)
	return os.Symlink(e.cliProgram(), link)
}

func (e *env) writeBundleFiles() error { return e.writeBundleAs(version) }

func (e *env) writeBundleAs(v string) error {
	note, err := writeBundleNote(e.appBundle(), v)
	if note != "" {
		e.say("%s", note)
	}
	return err
}

// makeBundle builds an app bundle around a program file (for the release; and after an update
// the new program around itself, updateAppProgram). It prints the line of the signing, if any.
func makeBundle(bundle, program, v string) error {
	if v == "" {
		v = version
	}
	inside := filepath.Join(bundle, "Contents", "MacOS", "brain-setup")
	same := false
	if a, err := filepath.EvalSymlinks(program); err == nil {
		if b, err := filepath.EvalSymlinks(inside); err == nil && a == b {
			same = true
		}
	}
	if !same {
		data, err := os.ReadFile(program)
		if err != nil {
			return err
		}
		if err := writeAtomic(inside, data, 0o755); err != nil {
			return err
		}
	}
	note, err := writeBundleNote(bundle, v)
	if note != "" {
		fmt.Println(note)
	}
	return err
}

func writeBundle(bundle, version string) error {
	_, err := writeBundleNote(bundle, version)
	return err
}

// writeBundleNote writes Info.plist, the icon and CodeResources – byte for byte as the release
// signed them for this version – and signs ad hoc only where needed (signBundle). It returns the
// line of the signing for the log.
func writeBundleNote(bundle, version string) (string, error) {
	contents := filepath.Join(bundle, "Contents")
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key><string>de</string>
	<key>CFBundleLocalizations</key><array><string>de</string></array>
	<key>CFBundleName</key><string>%s</string>
	<key>CFBundleDisplayName</key><string>%s</string>
	<key>CFBundleIdentifier</key><string>%s</string>
	<key>CFBundleExecutable</key><string>brain-setup</string>
	<key>CFBundleIconFile</key><string>AppIcon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>%s</string>
	<key>CFBundleVersion</key><string>%s</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSMicrophoneUsageDescription</key><string>Für Aufnahmen unter „Übersetzungen“.</string>
	<key>NSSpeechRecognitionUsageDescription</key><string>Aufnahmen werden auf diesem Mac in Text umgewandelt.</string>
	<key>NSAppleEventsUsageDescription</key><string>Damit Ihre Mails auf Wunsch im Chat gelesen werden können.</string>
	<key>NSCalendarsFullAccessUsageDescription</key><string>Damit Ihre Termine auf Wunsch im Chat gelesen werden können.</string>
	<key>NSCalendarsUsageDescription</key><string>Damit Ihre Termine auf Wunsch im Chat gelesen werden können.</string>
</dict>
</plist>
`, appName, appName, bundleID, version, version)
	if err := writeAtomic(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		return "", err
	}
	icon := appIconICNS()
	if err := writeAtomic(filepath.Join(contents, "Resources", "AppIcon.icns"), icon, 0o644); err != nil {
		return "", err
	}
	if err := writeAtomic(filepath.Join(contents, "_CodeSignature", "CodeResources"), codeResources(icon), 0o644); err != nil {
		return "", err
	}
	return signBundle(bundle), nil
}

// appRestart: the app anew after an update, through LaunchServices (`open -n`), not as a child of
// this process. Measured 2026-12-12 with a scratch bundle: a process the old app starts itself
// is shown as responsible for itself once the old one has ended, but its osascript children are
// then responsible only for themselves – macOS would ask »osascript« (or refuse the calendar)
// instead of »Brain Setup«. An app LaunchServices starts is responsible for itself, and so are
// its children for it (apple_dienst_darwin.go). wait: `open` returns once the app is launched.
func (e *env) appRestart(program string, args []string) (cmd *exec.Cmd, wait bool) {
	if exists(filepath.Join(e.appBundle(), "Contents", "Info.plist")) && program == e.cliProgram() {
		return exec.Command("/usr/bin/open", append([]string{"-n", "-g", "-j", "-a", e.appBundle(), "--args"}, args...)...), true
	}
	return exec.Command(program, args...), false
}

// relaunchThroughLaunchServices: an app an older version started itself after an update (its
// parent is that app, not launchd) starts once more through LaunchServices and ends – so the
// update to 0.24.6 already gives Mail and Calendar »Brain Setup«, not only the next login.
func (e *env) relaunchThroughLaunchServices(args []string) bool {
	if os.Getppid() == 1 {
		return false
	}
	running, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(running); err == nil {
		running = resolved
	}
	program, _ := filepath.EvalSymlinks(e.cliProgram())
	if program == "" || running != program {
		return false
	}
	cmd, wait := e.appRestart(e.cliProgram(), args)
	if !wait {
		return false
	}
	ownGroup(cmd)
	return cmd.Run() == nil
}

func (e *env) removeApp() {
	e.setAutostart(false)
	os.RemoveAll(e.appBundle())
}

func (e *env) loginPlist() string {
	return filepath.Join(e.home, "Library", "LaunchAgents", loginLabel+".plist")
}

func (e *env) autostartEnabled() bool { return exists(e.loginPlist()) }

// setAutostart: the menu bar icon at login. Only the icon starts; it changes nothing.
// The file is read by launchd at the next login; the icon running now stays the only one.
func (e *env) setAutostart(on bool) error {
	if !on {
		if err := os.Remove(e.loginPlist()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>app</string><string>--background</string></array>
	<key>RunAtLoad</key><true/>
	<key>AbandonProcessGroup</key><true/>
	<key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`, loginLabel, xmlEscape(e.appProgram()))
	return writeAtomic(e.loginPlist(), []byte(plist), 0o644)
}

// ---- the update service: a LaunchAgent that launchd keeps running ---------------------------

const agentLabel = "dev.opencode4brain.setup.agent"

func (e *env) agentPlist() string {
	return filepath.Join(e.home, "Library", "LaunchAgents", agentLabel+".plist")
}

func (e *env) agentInstalled() bool { return exists(e.agentPlist()) }

func (e *env) agentPlistText() string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>agent</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key>
	<dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>30</integer>
	<key>ProcessType</key><string>Background</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, agentLabel, xmlEscape(e.appProgram()), xmlEscape(filepath.Join(e.base, "agent-stderr.txt")))
}

func (e *env) launchDomain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func (e *env) agentLoaded() bool {
	return exec.Command("/bin/launchctl", "print", e.launchDomain()+"/"+agentLabel).Run() == nil
}

// ensureAgent puts the LaunchAgent in place and has launchd start it (also now, not only at
// the next login). A changed file is loaded anew.
func (e *env) ensureAgent() error {
	if os.Getenv("BRAIN_SETUP_NO_AGENT") != "" {
		return nil
	}
	if !exists(e.appProgram()) {
		return fmt.Errorf("%s fehlt", e.appProgram())
	}
	want := e.agentPlistText()
	have, _ := os.ReadFile(e.agentPlist())
	changed := string(have) != want
	if changed {
		if err := writeAtomic(e.agentPlist(), []byte(want), 0o644); err != nil {
			return err
		}
	}
	loaded := e.agentLoaded()
	if loaded && !changed {
		return nil
	}
	if loaded {
		exec.Command("/bin/launchctl", "bootout", e.launchDomain()+"/"+agentLabel).Run()
	}
	if out, err := exec.Command("/bin/launchctl", "bootstrap", e.launchDomain(), e.agentPlist()).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// startAgent: launchd starts it again (the icon's watch, when it has stopped).
func (e *env) startAgent() error {
	if !e.agentLoaded() {
		return e.ensureAgent()
	}
	return exec.Command("/bin/launchctl", "kickstart", e.launchDomain()+"/"+agentLabel).Run()
}

func (e *env) removeAgent() {
	exec.Command("/bin/launchctl", "bootout", e.launchDomain()+"/"+agentLabel).Run()
	os.Remove(e.agentPlist())
}

// restartAgentProcess ends the service so that launchd starts the new program (KeepAlive
// starts it again after an exit that is not 0).
func (e *env) restartAgentProcess() {
	os.Exit(exitRestart)
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func (e *env) osDescription() string {
	out, err := e.run(10*time.Second, "/usr/bin/sw_vers", "-productVersion")
	if err != nil {
		return "macOS " + e.goarch
	}
	arch := e.goarch
	if arch == "amd64" {
		arch = "Intel"
	}
	return "macOS " + strings.TrimSpace(out) + " (" + arch + ")"
}

// openDesktop starts the desktop app, or brings the running one to the front.
func (e *env) openDesktop() error {
	if _, place := e.desktopVersion(); place != "" {
		return exec.Command("/usr/bin/open", "-a", place).Run()
	}
	return exec.Command("/usr/bin/open", "-b", desktopBundle).Run()
}

// openTerminal opens opencode in a new Terminal window, in the folder (home when empty); args
// go to opencode (--session <id> continues a chat).
func (e *env) openTerminal(dir string, args ...string) error {
	if !exists(e.cliPath()) {
		return fmt.Errorf("die opencode CLI ist nicht installiert")
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	cd := "cd ~"
	if dir != "" {
		cd = "cd " + quote(dir)
	}
	// One script per start: two quick starts in different folders do not overwrite each other.
	script := filepath.Join(e.base, fmt.Sprintf("opencode-%d.command", time.Now().UnixNano()))
	command := quote(e.cliPath())
	for _, a := range args {
		command += " " + quote(a)
	}
	text := "#!/bin/zsh -l\nrm -f " + quote(script) + "\n" + cd + "\nexec " + command + "\n"
	if err := writeAtomic(script, []byte(text), 0o755); err != nil {
		return err
	}
	return exec.Command("/usr/bin/open", "-a", "Terminal", script).Run()
}

func (e *env) openFile(path string) error   { return exec.Command("/usr/bin/open", "-t", path).Run() }
func (e *env) openURL(address string) error { return exec.Command("/usr/bin/open", address).Run() }
