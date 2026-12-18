//go:build windows

package main

// Windows: two programs in ~/.brain-setup, brain-setup.exe for the console and
// brain-setup-app.exe (no console window) for the icon in the notification area.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (e *env) cliProgram() string { return e.selfPath() }
func (e *env) appProgram() string { return filepath.Join(e.base, "brain-setup-app.exe") }
func (e *env) ownProgram() string {
	if guiBuild != "" {
		return e.appProgram()
	}
	return e.cliProgram()
}

// updateAppProgram fetches the app's program of the manifest's version.
func (e *env) updateAppProgram(m *manifest, set *settings) error {
	return e.fetchProgram(m, set, e.platform()+"-app", e.appProgram())
}

func (e *env) fetchProgram(m *manifest, set *settings, key, path string) error {
	if m == nil || m.Setup == nil {
		return nil
	}
	a, ok := m.Setup.Files[key]
	if !ok {
		return nil
	}
	file, err := e.fetch(a, set.Sources, filepath.Join(e.base, "downloads"))
	if err != nil {
		return err
	}
	data, err := programFrom(file, filepath.Base(path))
	os.Remove(file)
	if err != nil {
		return err
	}
	return e.putProgram(data, path)
}

// ensureCompanion puts the other variant beside the running one at the installation.
func (e *env) ensureCompanion(m *manifest, set *settings) error {
	if m == nil || m.Setup == nil || m.Setup.Version != version {
		return nil // an update of this program brings both
	}
	if guiBuild != "" && !exists(e.cliProgram()) {
		return e.fetchProgram(m, set, e.programKey(), e.cliProgram())
	}
	if guiBuild == "" && !exists(e.appProgram()) {
		return e.updateAppProgram(m, set)
	}
	return nil
}

func (e *env) linkProgram() error { return nil }

func (e *env) removeApp() { e.setAutostart(false) }

func (e *env) autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("brain-setup")
	return err == nil
}

func (e *env) setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("brain-setup"); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	return k.SetStringValue("brain-setup", `"`+e.appProgram()+`" app --background`)
}

// ---- the update service --------------------------------------------------------------------
// A Windows service would need administrator rights and run as SYSTEM in another session,
// away from the user's opencode. The service therefore runs as the user: started at every
// login from the Run key, and again by the icon if it stopped.

const agentRunValue = "brain-setup-agent"

func (e *env) agentInstalled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(agentRunValue)
	return err == nil
}

func (e *env) ensureAgent() error {
	if os.Getenv("BRAIN_SETUP_NO_AGENT") != "" {
		return nil
	}
	if !exists(e.appProgram()) {
		return fmt.Errorf("%s fehlt", e.appProgram())
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	want := `"` + e.appProgram() + `" agent`
	if have, _, err := k.GetStringValue(agentRunValue); err != nil || have != want {
		err = k.SetStringValue(agentRunValue, want)
		k.Close()
		if err != nil {
			return err
		}
	} else {
		k.Close()
	}
	if !e.readAgent().alive(e.now()) {
		return e.startAgent()
	}
	return nil
}

// startAgent starts the service on its own, without a window.
func (e *env) startAgent() error {
	return e.spawnAgent("agent")
}

func (e *env) spawnAgent(args ...string) error {
	cmd := exec.Command(e.appProgram(), args...)
	cmd.Dir = e.base
	cmd.Env = withoutReexec(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func (e *env) removeAgent() {
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		k.DeleteValue(agentRunValue)
		k.Close()
	}
	if a := e.readAgent(); a.alive(e.now()) {
		if p, err := os.FindProcess(a.PID); err == nil {
			p.Kill()
		}
	}
}

// restartAgentProcess starts the new program and ends this one.
func (e *env) restartAgentProcess() {
	e.spawnAgent("agent", "--replace")
	os.Exit(0)
}

func (e *env) osDescription() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return "Windows " + e.goarch
	}
	defer k.Close()
	name, _, _ := k.GetStringValue("ProductName")
	display, _, _ := k.GetStringValue("DisplayVersion")
	build, _, _ := k.GetStringValue("CurrentBuild")
	// Windows 11 still calls itself Windows 10 here; the build number tells.
	var n int
	fmt.Sscan(build, &n)
	if n >= 22000 {
		name = strings.Replace(name, "Windows 10", "Windows 11", 1)
	}
	arch := e.goarch
	if arch == "amd64" {
		arch = "x64"
	}
	return strings.TrimSpace(name + " " + display + " (" + arch + ")")
}

// desktopExe finds OpenCode.exe: from the uninstall entry, else the usual place.
func (e *env) desktopExe() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		base, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := base.ReadSubKeyNames(-1)
		base.Close()
		for _, name := range names {
			k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			display, _, _ := k.GetStringValue("DisplayName")
			location, _, _ := k.GetStringValue("InstallLocation")
			icon, _, _ := k.GetStringValue("DisplayIcon")
			k.Close()
			if !strings.HasPrefix(strings.ToLower(display), "opencode") {
				continue
			}
			if location != "" {
				for _, exe := range []string{"OpenCode.exe", "opencode.exe"} {
					if p := filepath.Join(strings.Trim(location, `"`), exe); exists(p) {
						return p
					}
				}
			}
			if icon != "" {
				p := strings.Trim(strings.Split(icon, ",")[0], `"`)
				if strings.HasSuffix(strings.ToLower(p), ".exe") && exists(p) {
					return p
				}
			}
		}
	}
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenCode", "OpenCode.exe")
	if exists(p) {
		return p
	}
	return ""
}

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procGetWindow           = user32.NewProc("GetWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procIsIconic            = user32.NewProc("IsIconic")
)

// focusProcessWindow brings the main window of a running program to the front.
func focusProcessWindow(exe string) bool {
	full := ""
	if filepath.IsAbs(exe) {
		full = exe // the desktop app: OpenCode.exe and the CLI opencode.exe differ only in case
	}
	exe = strings.ToLower(filepath.Base(exe))
	var found uintptr
	callback := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, 4); owner != 0 { // GW_OWNER
			return 1
		}
		var pid uint32
		procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 1
		}
		defer windows.CloseHandle(h)
		buf := make([]uint16, windows.MAX_PATH)
		size := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
			return 1
		}
		path := windows.UTF16ToString(buf[:size])
		if strings.ToLower(filepath.Base(path)) == exe && (full == "" || strings.EqualFold(path, full)) {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(callback, 0)
	if found == 0 {
		return false
	}
	focusWindow(found)
	return true
}

func focusWindow(hwnd uintptr) {
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
	}
	procSetForegroundWindow.Call(hwnd)
}

func (e *env) openDesktop() error {
	exe := e.desktopExe()
	if exe == "" {
		return fmt.Errorf("die Desktop-App ist nicht installiert")
	}
	if focusProcessWindow(exe) {
		return nil
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return startInFront(cmd)
}

// openTerminal opens opencode in a new window: Windows Terminal where it is installed,
// otherwise a console window.
// The folder is also given as argument, so the session list finds it in the command line.
func (e *env) openTerminal(dir string, args ...string) error {
	if !exists(e.cliPath()) {
		return fmt.Errorf("die opencode CLI ist nicht installiert")
	}
	if dir == "" {
		dir = e.home
	}
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		cmd := exec.Command(wt, append([]string{"-w", "new", "-d", dir, e.cliPath(), dir}, args...)...)
		return startInFront(cmd)
	}
	cmd := exec.Command(e.cliPath(), append([]string{dir}, args...)...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010} // CREATE_NEW_CONSOLE
	return startInFront(cmd)
}

func (e *env) openFile(path string) error {
	return startInFront(exec.Command("notepad.exe", path))
}

func (e *env) openURL(address string) error {
	return startInFront(exec.Command("rundll32", "url.dll,FileProtocolHandler", address))
}

// startInFront starts a program whose window the user asked for (Explorer, the browser, Notepad …)
// so that it may come in front of Brain-Agent. Windows lets only a process that holds the
// foreground bring a window to the front; the Explorer even hands the folder to the running shell
// process, which this one did not start. allowForeground (ASFW_ANY) passes the right on – it takes
// effect when this process holds it (a click on the tray icon); a click in the window grants it
// from the window process (brainForeground, window_windows.go) before the page asks for the
// opening. Without both the Explorer opened behind the window (win-test, Beta 215).
func startInFront(cmd *exec.Cmd) error {
	allowForeground()
	return cmd.Start()
}
