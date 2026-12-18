package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type process struct {
	pid, ppid int
	tty, exe  string
	args      []string
}

// processes: every process with its parent, terminal, program and arguments (ps).
func processes() map[int]*process {
	list := map[int]*process{}
	out, err := exec.Command("/bin/ps", "-axww", "-o", "pid=,ppid=,tty=,comm=").Output()
	if err != nil {
		return list
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		// comm is the program's path, which may hold blanks.
		list[pid] = &process{pid: pid, ppid: ppid, tty: f[2], exe: strings.Join(f[3:], " ")}
	}
	return list
}

// terminalSessions: opencode with its interface in a terminal.
func (e *env) terminalSessions() []openSession {
	procs := processes()
	var found []openSession
	for _, p := range procs {
		if p.tty == "??" || filepath.Base(p.exe) != "opencode" {
			continue
		}
		if parent := procs[p.ppid]; parent != nil && filepath.Base(parent.exe) == "opencode" {
			continue
		}
		args := commandArgs(p.pid, p.exe)
		if !interactiveArgs(args) {
			continue
		}
		found = append(found, openSession{Kind: "terminal", ID: strconv.Itoa(p.pid), Directory: processDir(p.pid), App: hostApp(procs, p)})
	}
	return found
}

// commandArgs: the arguments after the program (ps prints them joined by blanks; the program
// path is known, so only what follows it is split).
func commandArgs(pid int, exe string) []string {
	out, err := exec.Command("/bin/ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	line := strings.TrimSpace(string(out))
	line = strings.TrimPrefix(line, exe)
	return strings.Fields(line)
}

func processDir(pid int) string {
	out, err := exec.Command("/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n/") {
			return line[1:]
		}
	}
	return ""
}

// hostApp: the app the terminal belongs to (the first ancestor inside an .app bundle).
func hostApp(procs map[int]*process, p *process) string {
	for i, cur := 0, procs[p.ppid]; cur != nil && i < 20; i, cur = i+1, procs[cur.ppid] {
		if at := strings.Index(cur.exe, ".app/Contents/MacOS/"); at >= 0 {
			return filepath.Base(cur.exe[:at])
		}
	}
	return ""
}

// focusSession brings the window of an open session to the front: Terminal and iTerm2 by
// the session's terminal (the tab is selected too), any other app as a whole.
func (e *env) focusSession(id string) error {
	pid, err := strconv.Atoi(id)
	if err != nil {
		return fmt.Errorf("unbekannte Sitzung")
	}
	procs := processes()
	p := procs[pid]
	if p == nil || filepath.Base(p.exe) != "opencode" {
		return fmt.Errorf("die Sitzung ist nicht mehr offen")
	}
	tty := "/dev/" + p.tty
	var script string
	switch app := hostApp(procs, p); app {
	case "Terminal":
		script = `tell application "Terminal"
	repeat with w in windows
		repeat with t in tabs of w
			if tty of t is "` + tty + `" then
				set selected of t to true
				set index of w to 1
				activate
				return
			end if
		end repeat
	end repeat
end tell`
	case "iTerm", "iTerm2":
		script = `tell application "iTerm2"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in sessions of t
				if tty of s is "` + tty + `" then
					select w
					tell t to select
					tell s to select
					activate
					return
				end if
			end repeat
		end repeat
	end repeat
end tell`
	case "":
		return fmt.Errorf("das Terminal dieser Sitzung ist nicht zu finden")
	default:
		return exec.Command("/usr/bin/open", "-a", app).Run()
	}
	_, err = e.run(10*time.Second, "/usr/bin/osascript", "-e", script)
	return err
}

// chooseFolder shows the system's folder dialog; "" when it was cancelled.
func (e *env) chooseFolder() (string, error) {
	out, err := e.run(10*time.Minute, "/usr/bin/osascript",
		"-e", `activate`, // the dialog in front, without control of another app
		"-e", `POSIX path of (choose folder with prompt "Arbeitsverzeichnis für Brain-Agent wählen" default location (path to home folder))`)
	if err != nil {
		if strings.Contains(err.Error(), "-128") { // cancelled
			return "", nil
		}
		return "", err
	}
	dir := strings.TrimSpace(out)
	if len(dir) > 1 {
		dir = strings.TrimRight(dir, "/")
	}
	return dir, nil
}

// chooseFile shows the system's file dialog; "" when it was cancelled.
func (e *env) chooseFile() (string, error) {
	out, err := e.run(10*time.Minute, "/usr/bin/osascript",
		"-e", `activate`,
		"-e", `POSIX path of (choose file with prompt "Datei für Brain-Agent wählen" default location (path to documents folder))`)
	if err != nil {
		if strings.Contains(err.Error(), "-128") {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// revealFile shows the file selected in the Finder.
func (e *env) revealFile(path string) error { return exec.Command("/usr/bin/open", "-R", path).Run() }

// processRunning is only asked on Windows (desktopRunning).
func processRunning(string) bool { return false }

// desktopExe is the Windows program of the desktop app; macOS finds the app by its place.
func (e *env) desktopExe() string { return "" }

// quitDesktop ends opencode's old desktop app before it is removed (desktop_alt.go): asked to end
// (SIGTERM, which an Electron app takes as »quit« – no Apple event, so no question of macOS about
// controlling another app), ended if it does not within 20 seconds.
func (e *env) quitDesktop(place string) error {
	exec.Command("/usr/bin/pkill", "-TERM", "-f", place+"/Contents/MacOS/").Run()
	for i := 0; i < 40; i++ {
		if !e.desktopRunning(place) {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	exec.Command("/usr/bin/pkill", "-f", place+"/Contents/MacOS/").Run()
	time.Sleep(time.Second)
	if e.desktopRunning(place) {
		return fmt.Errorf("die Desktop-App lässt sich nicht beenden")
	}
	return nil
}
