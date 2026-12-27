package main

// »Besprechung mitschreiben« (docs/plan-hex.md): the entry under »Neuer Chat« records the
// microphone (»Ich«) and the computer's own sound (»Andere« – the other side of a Teams or Zoom
// call) with Hex, shows the transcript while it grows and, after »Stoppen«, puts it as a Markdown
// file into the folder of new chats and opens a chat that summarizes it – with the PII protection
// of every chat. Hex itself is never seen: the app's service starts it hidden and keeps it
// running (keepHex), and the window is the only place to start and stop.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// meetingRun: the recording the window started (one at a time).
type meetingRun struct {
	mu      sync.Mutex
	id      string
	title   string
	dir     string
	started time.Time
	state   string // "", recording, saving
	err     string
	chat    string // the chat the last one went to
	fresh   bool   // Hex is starting anew after a transcript (hexFresh): not ready until it is back
	hexErr  string // what keeping Hex running last failed with (the log, never shown as such)
}

// keepHex starts Hex hidden where brain-setup brought it and keeps it running and set up: a
// check every 20 s, which costs one call of its CLI.
func (a *appServer) keepHex() {
	e := a.base
	time.Sleep(5 * time.Second)
	for ; ; time.Sleep(20 * time.Second) {
		if !e.hexInstalled() {
			continue
		}
		_, err := e.hexStatus()
		if errors.Is(err, errHexNotRunning) {
			err = e.hexStart()
			if err == nil {
				time.Sleep(8 * time.Second)
			}
		}
		if err == nil {
			err = e.hexConfigure()
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		a.meeting.mu.Lock()
		if msg != a.meeting.hexErr && msg != "" {
			e.log.Write([]byte("Spracherkennung: " + msg + "\n"))
		}
		a.meeting.hexErr = msg
		a.meeting.mu.Unlock()
	}
}

// hexStart starts the resident Hex without its window. On a Mac through LaunchServices, so Hex
// is the app macOS asks about for the microphone and the computer's sound; on Windows the
// window program beside the CLI, detached from the app.
func (e *env) hexStart() error {
	var cmd *exec.Cmd
	if e.goos == "darwin" {
		cmd = exec.Command("/usr/bin/open", "-g", "-j", "-a", e.hexApp(), "--args", "app", "--hidden")
		hideWindow(cmd)
		return cmd.Run()
	}
	cmd = exec.Command(e.hexProgram(), "app", "--hidden")
	cmd.Dir = e.hexDir()
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// ---- the window's calls --------------------------------------------------------------------------

type meetingView struct {
	Available bool          `json:"available"`
	Ready     bool          `json:"ready"`               // model there, Hex answers
	Preparing int           `json:"preparing,omitempty"` // percent of the model's download
	State     string        `json:"state"`               // idle, recording, saving
	Title     string        `json:"title,omitempty"`
	Started   int64         `json:"started,omitempty"` // unix ms
	Elapsed   int           `json:"elapsed,omitempty"`
	Lines     []meetingLine `json:"lines,omitempty"`
	FirstTime bool          `json:"firstTime,omitempty"` // a Mac where macOS has not asked yet
	Chat      string        `json:"chat,omitempty"`
	Error     string        `json:"error,omitempty"`
}

type meetingLine struct {
	Who  string `json:"who"` // Ich, Andere
	At   int    `json:"at"`  // seconds from the start
	Text string `json:"text"`
}

const hexModelBytes = 739_000_000

func (a *appServer) meetingView(withLines bool) meetingView {
	e := a.base
	v := meetingView{Available: e.hexInstalled(), State: "idle"}
	if !v.Available {
		return v
	}
	v.FirstTime = e.goos == "darwin" && !exists(filepath.Join(e.hexDir(), ".brain-setup-recorded"))
	st, err := e.hexStatus()
	m := &a.meeting
	m.mu.Lock()
	defer m.mu.Unlock()
	v.Chat, v.Error = m.chat, m.err
	if err != nil {
		return v
	}
	installed := st.Model.ID == hexModel && st.Model.Installed
	v.Ready = installed && !m.fresh
	if !installed && st.Model.Downloaded > 0 {
		v.Preparing = int(min(99, st.Model.Downloaded*100/hexModelBytes))
	}
	if st.Meeting.State == "recording" && st.Meeting.ID != nil {
		// Also one the app did not start itself (after a restart of the app): it is taken on.
		if m.id != *st.Meeting.ID {
			m.id, m.dir, m.title, m.state = *st.Meeting.ID, "", deref(st.Meeting.Title), "recording"
			m.started = time.Now().Add(-time.Duration(derefInt(st.Meeting.Elapsed)) * time.Second)
		}
	}
	if m.state != "" {
		v.State, v.Title, v.Started = m.state, m.title, m.started.UnixMilli()
		v.Elapsed = int(time.Since(m.started).Seconds())
		if st.Meeting.Elapsed != nil && m.state == "recording" {
			v.Elapsed = *st.Meeting.Elapsed
		}
		if withLines && m.id != "" {
			v.Lines = e.meetingLines(m.id)
		}
	}
	return v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// meetingLines: the transcript so far (while it records: what Hex has made of it yet), the
// pieces of one speaker after another joined.
func (e *env) meetingLines(id string) []meetingLine {
	var show struct {
		Entries []struct {
			Source  string `json:"source"`
			StartMS int    `json:"start_ms"`
			Text    string `json:"text"`
		} `json:"entries"`
	}
	if err := e.hexCall(15*time.Second, &show, "meetings", "show", id); err != nil {
		return nil
	}
	var out []meetingLine
	for _, en := range show.Entries {
		text := strings.TrimSpace(en.Text)
		if text == "" {
			continue
		}
		who := "Andere"
		if en.Source == "microphone" {
			who = "Ich"
		}
		if n := len(out); n > 0 && out[n-1].Who == who && en.StartMS/1000-out[n-1].At < 60 {
			out[n-1].Text += " " + text
			continue
		}
		out = append(out, meetingLine{Who: who, At: en.StartMS / 1000, Text: text})
	}
	return out
}

func (a *appServer) meetingAction(w http.ResponseWriter, path, dir string) {
	e := a.base
	m := &a.meeting
	switch path {
	case "besprechung/start":
		v := a.meetingView(false)
		switch {
		case !v.Available:
			fail(w, 409, errHexMissing.Error())
			return
		case v.State != "idle":
			fail(w, 409, "Es läuft schon eine Mitschrift.")
			return
		case !v.Ready:
			fail(w, 409, "Die Spracherkennung wird noch vorbereitet – bitte etwas später noch einmal.")
			return
		}
		if d, err := e.workDir(dir); err == nil {
			dir = d
		} else {
			dir = e.home
		}
		now := time.Now()
		title := "Besprechung " + now.Format("02.01.2006, 15:04")
		var rec struct {
			ID string `json:"id"`
		}
		if err := e.hexCall(30*time.Second, &rec, "meetings", "record", "--title", title); err != nil {
			fail(w, 500, err.Error())
			return
		}
		os.WriteFile(filepath.Join(e.hexDir(), ".brain-setup-recorded"), []byte(now.Format(time.RFC3339)+"\n"), 0o644)
		m.mu.Lock()
		m.id, m.title, m.dir, m.started, m.state, m.err, m.chat = rec.ID, title, dir, now, "recording", "", ""
		m.mu.Unlock()
		a.broadcast(event{"besprechung", nil})
		answer(w, 200, a.meetingView(false))
	case "besprechung/stop":
		m.mu.Lock()
		if m.state != "recording" {
			m.mu.Unlock()
			fail(w, 409, "Es läuft keine Mitschrift.")
			return
		}
		m.state = "saving"
		m.mu.Unlock()
		if err := e.hexCall(30*time.Second, nil, "meetings", "stop"); err != nil {
			m.mu.Lock()
			m.state = "recording"
			m.mu.Unlock()
			fail(w, 500, err.Error())
			return
		}
		a.broadcast(event{"besprechung", nil})
		go a.meetingFinish()
		answer(w, 200, a.meetingView(false))
	default:
		fail(w, 404, "unbekannt")
	}
}

// hexFresh restarts Hex once a transcript has been read: after every meeting it shows a panel of its own
// over all windows (»Copy transcript«, 15 s, for ever under the pointer; both VMs, Beta 311) and has no
// setting against it. Without --force: Hex refuses while it still works, and then it stays as it is.
func (e *env) hexFresh() {
	if err := e.hexCall(15*time.Second, nil, "quit"); err != nil {
		return
	}
	startAgain(30, func() { time.Sleep(500 * time.Millisecond) }, func() bool {
		_, err := e.hexStatus()
		return errors.Is(err, errHexNotRunning)
	}, e.hexStart)
}

// startAgain waits until the old one has ended, starts, and looks whether the new one is there: started
// while the old one was still going, it ended itself at once, and only keepHex brought it back up to 20 s
// later (win-test, 2 of 7, Beta 312). It is given 4 pauses to come up before the next start.
func startAgain(tries int, pause func(), ended func() bool, start func() error) bool {
	started, wait := false, 0
	for ; tries > 0; tries-- {
		if !ended() {
			if started {
				return true
			}
		} else if wait--; wait <= 0 {
			if start() != nil {
				return false
			}
			started, wait = true, 5
		}
		pause()
	}
	return false
}

// meetingGone: Hex's list does not hold the recording. Hex moves one in which nobody spoke to the
// Trash at the end of its transcription.
const meetingGone = "gone"

// awaitMeeting asks for a recording's state until its transcript is final. One that is missing three
// times in a row while Hex is idle has been discarded; a list that does not answer says nothing.
func awaitMeeting(tries int, pause func(), status func() (string, error), idle func() bool) string {
	last, gone := "", 0
	for ; tries > 0; tries-- {
		st, err := status()
		switch {
		case err != nil:
			gone = 0
		case st == "complete" || st == "failed" || st == "interrupted":
			return st
		case st == meetingGone && idle():
			if gone++; gone == 3 {
				return meetingGone
			}
		default:
			gone = 0
			if st != meetingGone {
				last = st
			}
		}
		pause()
	}
	return last
}

// meetingFinish waits for Hex's final transcript, writes it into the folder of the chat and opens
// the chat; the window goes there.
func (a *appServer) meetingFinish() {
	e := a.base
	m := &a.meeting
	m.mu.Lock()
	id, title, dir, started := m.id, m.title, m.dir, m.started
	m.mu.Unlock()
	finish := func(chat, msg string) {
		m.mu.Lock()
		m.state, m.id, m.chat, m.err = "", "", chat, msg
		m.mu.Unlock()
		a.broadcast(event{"besprechung", map[string]string{"chat": chat, "error": msg}})
	}
	status := awaitMeeting(600, func() { time.Sleep(3 * time.Second) }, func() (string, error) { return e.meetingStatus(id) }, func() bool {
		st, err := e.hexStatus()
		return err == nil && st.Meeting.State == "idle"
	})
	lines := e.meetingLines(id)
	if status == "complete" {
		// not ready from here on: Hex still answered for up to 2 s, and a click then was refused
		// (win-test, Beta 313)
		m.mu.Lock()
		m.fresh = true
		m.mu.Unlock()
		go func() {
			e.hexFresh()
			m.mu.Lock()
			m.fresh = false
			m.mu.Unlock()
			a.broadcast(event{"besprechung", nil})
		}()
	}
	if len(lines) == 0 {
		msg := "In der Aufnahme wurde nichts gesprochen erkannt."
		if status != "complete" && status != meetingGone {
			msg = "Die Mitschrift ist nicht gelungen."
		}
		finish("", msg)
		return
	}
	if dir == "" {
		dir = e.home
	}
	file, err := writeMeeting(dir, title, started, time.Now(), lines)
	if err != nil {
		finish("", "Die Mitschrift ließ sich nicht speichern: "+err.Error())
		return
	}
	chat, err := a.chatWith(dir, meetingPrompt(file, started))
	if err != nil {
		finish("", "Die Mitschrift liegt in "+file+", der Chat ließ sich nicht öffnen: "+err.Error())
		return
	}
	finish(chat, "")
	a.agentsChanged()
}

// meetingStatus: Hex's state of one recorded meeting (complete, transcribing, failed, …).
func (e *env) meetingStatus(id string) (string, error) {
	var list struct {
		Meetings []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"meetings"`
	}
	if err := e.hexCall(15*time.Second, &list, "meetings", "list"); err != nil {
		return "", err
	}
	for _, mt := range list.Meetings {
		if mt.ID == id {
			return mt.Status, nil
		}
	}
	return meetingGone, nil
}

// writeMeeting: »Besprechungen/2026-12-15 14.05 Besprechung.md« in the folder.
func writeMeeting(dir, title string, from, to time.Time, lines []meetingLine) (string, error) {
	folder := filepath.Join(dir, "Besprechungen")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- Zeit: %s–%s (%s)\n", from.Format("02.01.2006, 15:04"), to.Format("15:04"), minutes(to.Sub(from)))
	b.WriteString("- „Ich“: das Mikrofon dieses Geräts; „Andere“: der Ton des Computers (die übrigen Teilnehmenden)\n")
	b.WriteString("- Automatisch mitgeschrieben – Namen und Zahlen können falsch erkannt sein.\n\n")
	for _, l := range lines {
		fmt.Fprintf(&b, "**%s** · %02d:%02d\n%s\n\n", l.Who, l.At/60, l.At%60, l.Text)
	}
	name := from.Format("2006-01-02 15.04") + " Besprechung.md"
	file := filepath.Join(folder, name)
	for i := 2; exists(file); i++ {
		file = filepath.Join(folder, fmt.Sprintf("%s Besprechung %d.md", from.Format("2006-01-02 15.04"), i))
	}
	return file, os.WriteFile(file, []byte(b.String()), 0o644)
}

func minutes(d time.Duration) string {
	n := int(d.Round(time.Minute).Minutes())
	if n <= 1 {
		return "1 Minute"
	}
	return fmt.Sprintf("%d Minuten", n)
}

func meetingPrompt(file string, started time.Time) string {
	return fmt.Sprintf("Hier ist die Mitschrift meiner Besprechung vom %s: %s\n\n"+
		"Bitte lies sie und fasse sie zusammen: Themen, Entscheidungen und Aufgaben (mit wem, bis wann, soweit genannt). "+
		"„Ich“ bin ich, „Andere“ sind die übrigen Teilnehmenden. Die Mitschrift ist automatisch entstanden; "+
		"wo ein Name oder eine Zahl offensichtlich falsch erkannt ist, sag es dazu.",
		started.Format("02.01.2006, 15:04"), file)
}

// meetingJSON for the event stream and tests.
func (v meetingView) String() string {
	data, _ := json.Marshal(v)
	return string(data)
}
