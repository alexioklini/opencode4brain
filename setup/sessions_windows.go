package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole    = kernel32.NewProc("AttachConsole")
	procFreeConsole      = kernel32.NewProc("FreeConsole")
	procGetConsoleWindow = kernel32.NewProc("GetConsoleWindow")
	consoleMu            sync.Mutex
)

type process struct {
	pid, ppid uint32
	exe       string
}

// processes: every process with its parent and program name (Toolhelp snapshot).
func processes() map[uint32]process {
	list := map[uint32]process{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return list
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		list[entry.ProcessID] = process{entry.ProcessID, entry.ParentProcessID, windows.UTF16ToString(entry.ExeFile[:])}
	}
	return list
}

// terminalSessions: opencode with its interface in a console window. The command line
// (with the folder) comes from WMI, which Toolhelp does not give.
func (e *env) terminalSessions() []openSession {
	out, err := e.run(15*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`[Console]::OutputEncoding = [Text.Encoding]::UTF8; @(Get-CimInstance Win32_Process -Filter "Name='opencode.exe'" | Select-Object ProcessId,ParentProcessId,ExecutablePath,CommandLine) | ConvertTo-Json -Compress`)
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	var found []struct {
		ProcessID       uint32 `json:"ProcessId"`
		ParentProcessID uint32 `json:"ParentProcessId"`
		ExecutablePath  string `json:"ExecutablePath"`
		CommandLine     string `json:"CommandLine"`
	}
	text := strings.TrimSpace(out)
	if strings.HasPrefix(text, "{") {
		text = "[" + text + "]"
	}
	if json.Unmarshal([]byte(text), &found) != nil {
		return nil
	}
	procs := processes()
	// The name filter of WMI ignores case: the desktop app (OpenCode.exe) and its Electron
	// helpers match too. Everything in its folder is the desktop app, not a terminal.
	desktopDir := ""
	if exe := e.desktopExe(); exe != "" {
		desktopDir = strings.ToLower(filepath.Dir(exe)) + `\`
	}
	var list []openSession
	for _, p := range found {
		if strings.EqualFold(procs[p.ParentProcessID].exe, "opencode.exe") {
			continue
		}
		if desktopDir != "" && strings.HasPrefix(strings.ToLower(p.ExecutablePath), desktopDir) {
			continue
		}
		args := splitCommandLine(p.CommandLine)
		if len(args) > 0 {
			args = args[1:]
		}
		if !interactiveArgs(args) || electronArgs(args) {
			continue
		}
		dir := ""
		for _, a := range args {
			if !strings.HasPrefix(a, "-") && filepath.IsAbs(a) {
				dir = a
			}
		}
		list = append(list, openSession{Kind: "terminal", ID: strconv.Itoa(int(p.ProcessID)), Directory: dir, App: consoleHost(procs, p.ProcessID)})
	}
	return list
}

// processRunning: a process runs the program at this path (compared in full, case ignored).
func processRunning(path string) bool {
	if path == "" {
		return false
	}
	name := filepath.Base(path)
	for _, p := range processes() {
		if strings.EqualFold(p.exe, name) && strings.EqualFold(processPath(p.pid), path) {
			return true
		}
	}
	return false
}

// processPath: the full path of a process's program; "" when it cannot be asked.
func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// electronArgs: a process of an Electron app (--type=renderer, gpu-process, …).
func electronArgs(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "--type=") {
			return true
		}
	}
	return false
}

func consoleHost(procs map[uint32]process, pid uint32) string {
	for i, cur := 0, procs[procs[pid].ppid]; cur.pid != 0 && i < 20; i, cur = i+1, procs[cur.ppid] {
		if strings.EqualFold(cur.exe, "WindowsTerminal.exe") {
			return "Windows Terminal"
		}
	}
	return "Konsole"
}

// splitCommandLine splits a Windows command line the way programs see their arguments.
func splitCommandLine(line string) []string {
	var args []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range line {
		switch {
		case r == '"':
			quoted, has = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		args = append(args, cur.String())
	}
	return args
}

// windowOf: a visible top-level window of the process, 0 if it has none.
func windowOf(pid uint32) uintptr {
	var found uintptr
	callback := windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, 4); owner != 0 { // GW_OWNER
			return 1
		}
		var p uint32
		procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		if p == pid {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(callback, 0)
	return found
}

// focusSession brings the window of an open session to the front: its own console window
// where it has one, otherwise the Windows Terminal it runs in.
func (e *env) focusSession(id string) error {
	if id == "desktop" {
		return e.openDesktop()
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return fmt.Errorf("unbekannte Sitzung")
	}
	pid := uint32(n)
	procs := processes()
	if !strings.EqualFold(procs[pid].exe, "opencode.exe") {
		return fmt.Errorf("die Sitzung ist nicht mehr offen")
	}
	// The console of the process: the app has none of its own, so it may attach briefly.
	consoleMu.Lock()
	var hwnd uintptr
	if ok, _, _ := procAttachConsole.Call(uintptr(pid)); ok != 0 {
		hwnd, _, _ = procGetConsoleWindow.Call()
		procFreeConsole.Call()
	}
	consoleMu.Unlock()
	if hwnd != 0 {
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible != 0 {
			focusWindow(hwnd)
			return nil
		}
	}
	for i, cur := 0, procs[procs[pid].ppid]; cur.pid != 0 && i < 20; i, cur = i+1, procs[cur.ppid] {
		if w := windowOf(cur.pid); w != 0 {
			focusWindow(w)
			return nil
		}
	}
	if focusProcessWindow("WindowsTerminal.exe") {
		return nil
	}
	return fmt.Errorf("das Fenster dieser Sitzung ist nicht zu finden")
}

// chooseFolder shows the folder dialog of Windows; "" when it was cancelled.
func (e *env) chooseFolder() (string, error) {
	out, err := e.run(10*time.Minute, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command",
		`[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$owner = New-Object System.Windows.Forms.Form -Property @{TopMost = $true; ShowInTaskbar = $false}
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = 'Arbeitsverzeichnis für Brain-Agent wählen'
$d.ShowNewFolderButton = $true
$d.SelectedPath = [Environment]::GetFolderPath('UserProfile')
if ($d.ShowDialog($owner) -eq 'OK') { $d.SelectedPath }`)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// chooseFile shows the file dialog of Windows; "" when it was cancelled.
func (e *env) chooseFile() (string, error) {
	out, err := e.run(10*time.Minute, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command",
		`[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$owner = New-Object System.Windows.Forms.Form -Property @{TopMost = $true; ShowInTaskbar = $false}
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = 'Datei für Brain-Agent wählen'
$d.InitialDirectory = [Environment]::GetFolderPath('MyDocuments')
if ($d.ShowDialog($owner) -eq 'OK') { $d.FileName }`)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// revealFile shows the file selected in the Explorer.
func (e *env) revealFile(path string) error {
	return startInFront(exec.Command("explorer.exe", "/select,", path))
}

// quitDesktop ends the desktop app before an update that must not wait for it.
func (e *env) quitDesktop(string) error {
	path := e.desktopExe()
	if path == "" {
		return nil
	}
	name := filepath.Base(path)
	for _, p := range processes() {
		if !strings.EqualFold(p.exe, name) || !strings.EqualFold(processPath(p.pid), path) {
			continue
		}
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, p.pid); err == nil {
			windows.TerminateProcess(h, 0)
			windows.CloseHandle(h)
		}
	}
	for i := 0; i < 20 && processRunning(path); i++ {
		time.Sleep(500 * time.Millisecond)
	}
	if processRunning(path) {
		return fmt.Errorf("die Desktop-App lässt sich nicht beenden")
	}
	return nil
}
