package main

// Hex (anomalyco, MIT): speech to text on the device, for meeting transcripts with the computer's
// own sound – the other side of a Teams or Zoom call (docs/plan-hex.md). brain-setup brings its
// own copy into <base>/hex, without Hex's installer: no entry in the start menu, under »Apps« or
// in Launchpad. The app's service starts it hidden and keeps it running (besprechung.go) and sets
// it up so nothing of it is seen or heard: no shortcuts, no tones, no indicator, no notes by a
// model of its own (that would pass the PII protection), no meeting it offers by itself.

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const hexVersionFile = ".brain-setup-version"

// hexModel: the speech model, German and 24 other languages, found by itself (measured 15.12.2026:
// 7 % word errors, half of Whisper small's).
const hexModel = "parakeet_v3"

func (e *env) hexDir() string { return filepath.Join(e.base, "hex") }

// hexApp: the bundle on a Mac.
func (e *env) hexApp() string { return filepath.Join(e.hexDir(), "Hex.app") }

// hexCLI: the command line program that drives the running Hex.
func (e *env) hexCLI() string {
	if e.goos == "windows" {
		return filepath.Join(e.hexDir(), "hex.com")
	}
	return filepath.Join(e.hexApp(), "Contents", "MacOS", "hex")
}

// hexProgram: what runs as the resident Hex (on Windows the window program beside the CLI).
func (e *env) hexProgram() string {
	if e.goos == "windows" {
		return filepath.Join(e.hexDir(), "hex.exe")
	}
	return e.hexCLI()
}

// hexInstalled: brain-setup's copy is there and works.
func (e *env) hexInstalled() bool {
	return exists(e.hexCLI()) && exists(e.hexProgram())
}

// ownHexVersion: the version of the copy; "" without one.
func (e *env) ownHexVersion() string {
	if !e.hexInstalled() {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(e.hexDir(), hexVersionFile))
	return strings.TrimSpace(string(data))
}

// hex brings Hex where the manifest has it for this platform (Apple silicon, Windows).
func (r *runner) hex() {
	e, m := r.e, r.m
	if m.Hex == nil {
		return
	}
	if _, ok := m.Hex.Files[e.platform()]; !ok {
		return
	}
	installed := e.ownHexVersion()
	if !m.Hex.wants(installed, "exact") {
		return
	}
	label := fmt.Sprintf("Spracherkennung: %s → %s", orNone(installed), m.Hex.Version)
	switch {
	case r.dry:
		r.deviations = append(r.deviations, label)
	case installed != "" && e.hexRecording():
		// A meeting is being recorded: never cut it off.
		r.deferred = append(r.deferred, label+" – nach der laufenden Besprechung")
	default:
		file, err := r.fetch(m.Hex)
		if err == nil {
			err = e.installHex(file, m.Hex.Version)
		}
		if err != nil {
			r.deferred = append(r.deferred, label+" gescheitert ("+err.Error()+") – neuer Versuch beim nächsten Update")
			return
		}
		os.Remove(file)
		r.done = append(r.done, label)
	}
}

// installHex unpacks the copy beside the target and swaps it in; a running Hex is ended first
// (the app's service starts the new one within half a minute).
func (e *env) installHex(file, version string) error {
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(e.base, ".hex-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	fresh := filepath.Join(work, "hex")
	if err := os.MkdirAll(fresh, 0o755); err != nil {
		return err
	}
	if e.goos == "darwin" {
		// ditto keeps the bundle's links and signature as they were signed.
		if _, err := e.run(5*time.Minute, "/usr/bin/ditto", "-x", "-k", file, fresh); err != nil {
			return err
		}
		if !exists(filepath.Join(fresh, "Hex.app", "Contents", "MacOS", "hex")) {
			return errors.New("nach dem Entpacken fehlt Hex.app")
		}
	} else {
		if err := unzipAll(file, fresh); err != nil {
			return err
		}
		for _, n := range []string{"hex.exe", "hex.com"} {
			if !exists(filepath.Join(fresh, n)) {
				return errors.New("nach dem Entpacken fehlt " + n)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(fresh, hexVersionFile), []byte(version+"\n"), 0o644); err != nil {
		return err
	}
	dir, old := e.hexDir(), filepath.Join(work, "old")
	had := exists(dir)
	if had {
		e.hexQuit()
		// The meetings Hex keeps for the app (meetings.output_folder) and the marks stay.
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
	if had {
		if keep := filepath.Join(old, "meetings"); exists(keep) {
			os.Rename(keep, filepath.Join(dir, "meetings"))
		}
	}
	return nil
}

// ---- talking to the running Hex ------------------------------------------------------------------

// hexCall runs the CLI with --json and decodes its reply into out (nil: only the exit counts).
// Exit code 3: Hex is not running.
func (e *env) hexCall(timeout time.Duration, out any, args ...string) error {
	if !e.hexInstalled() {
		return errHexMissing
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.hexCLI(), append(args, "--json")...)
	hideWindow(cmd)
	data, err := cmd.Output()
	var reply struct {
		Status  string `json:"status"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	json.Unmarshal(data, &reply)
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("Spracherkennung antwortet nicht")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 || reply.Code == "not-running" {
		return errHexNotRunning
	}
	if err != nil || reply.Status == "error" {
		if reply.Message != "" {
			return errors.New(reply.Message)
		}
		if err != nil {
			return err
		}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

var (
	errHexMissing    = errors.New("Die Spracherkennung ist auf diesem Gerät nicht eingerichtet.")
	errHexNotRunning = errors.New("Die Spracherkennung startet gerade – bitte gleich noch einmal.")
)

// hexStatus: what `hex status --json` says, as far as the app needs it.
type hexStatus struct {
	PID     int `json:"pid"`
	Meeting struct {
		State   string  `json:"state"` // idle, recording, transcribing
		ID      *string `json:"id"`
		Title   *string `json:"title"`
		Elapsed *int    `json:"elapsed_seconds"`
	} `json:"meeting"`
	Model struct {
		ID         string  `json:"id"`
		Installed  bool    `json:"installed"`
		Preparing  any     `json:"preparing"`
		Downloaded int64   `json:"downloaded_bytes"`
		Error      *string `json:"error"`
	} `json:"model"`
	Permissions struct {
		Microphone string `json:"microphone"`
	} `json:"permissions"`
	Window struct {
		Open bool `json:"open"`
	} `json:"window"`
}

func (e *env) hexStatus() (hexStatus, error) {
	var st hexStatus
	err := e.hexCall(10*time.Second, &st, "status")
	return st, err
}

// hexRecording: a meeting is being recorded or transcribed right now.
func (e *env) hexRecording() bool {
	st, err := e.hexStatus()
	return err == nil && st.Meeting.State != "" && st.Meeting.State != "idle"
}

func (e *env) hexQuit() {
	if e.hexCall(15*time.Second, nil, "quit") == nil {
		for i := 0; i < 20; i++ {
			if _, err := e.hexStatus(); errors.Is(err, errHexNotRunning) {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// hexSettings: what brain-setup sets in Hex. Its dictation shortcut cannot be switched off: it
// goes to a chord nobody presses (left Option/Alt alone would start Hex's own dictation with its
// own display); no tones, no indicator, no history, meetings only when the app starts them, no
// notes or titles by a model, the audio gone after a day and the meetings after a week – the
// transcript the user keeps is the one in the chat's folder. On a Mac the menu bar icon only
// while a meeting records, without its timer.
func (e *env) hexSettings() [][2]string {
	list := [][2]string{
		{"dictation_hotkey", "control+option+shift+f19"}, {"paste_last_hotkey", "none"},
		{"capture.enabled", "off"},
		{"sound_effects", "off"}, {"indicator_position", "hidden"}, {"history_retention", "off"},
		{"meetings.enabled", "on"}, {"meetings.default_policy", "never_offer"}, {"meetings.summaries", "off"},
		{"meetings.show_recording_indicator", "off"}, {"meetings.speaker_names", "off"},
		{"meetings.stop_when_call_ends", "off"},
		{"meetings.audio_retention", "day"}, {"meetings.retention", "week"},
		{"meetings.output_folder", filepath.Join(e.hexDir(), "meetings")},
	}
	if e.goos == "windows" {
		// The listener for the shortcuts stays off: Hex only records when the app says so.
		list = append(list, [2]string{"enable_on_launch", "off"})
	} else {
		list = append(list, [2]string{"labs.hide_menu_bar_icon", "on"}, [2]string{"labs.hide_meeting_menu_bar_timer", "on"})
	}
	return list
}

// hexSettingsMark: which settings and which version were applied (beside the copy).
func (e *env) hexSettingsMark() string {
	data, _ := json.Marshal(e.hexSettings())
	return e.ownHexVersion() + "\n" + string(data)
}

// hexConfigure applies the settings once per version of the copy and of the list, then the model.
func (e *env) hexConfigure() error {
	mark := filepath.Join(e.hexDir(), ".brain-setup-settings")
	if data, _ := os.ReadFile(mark); string(data) != e.hexSettingsMark() {
		var failed []string
		for _, s := range e.hexSettings() {
			if err := e.hexCall(15*time.Second, nil, "settings", "set", s[0], s[1]); err != nil {
				if errors.Is(err, errHexNotRunning) {
					return err
				}
				failed = append(failed, s[0]+": "+err.Error())
			}
		}
		e.hexCall(10*time.Second, nil, "launch-at-login", "off")
		if len(failed) > 0 {
			return errors.New("Einstellungen: " + strings.Join(failed, "; "))
		}
		os.WriteFile(mark, []byte(e.hexSettingsMark()), 0o644)
	}
	st, err := e.hexStatus()
	if err != nil {
		return err
	}
	if st.Model.ID != hexModel || !st.Model.Installed {
		if st.Model.Preparing == nil {
			// Downloads the model (739 MB) and switches to it once it is there.
			return e.hexCall(30*time.Second, nil, "model", "install", hexModel)
		}
	}
	if st.Window.Open {
		e.hexCall(10*time.Second, nil, "window", "close")
	}
	return nil
}

// unzipAll: the flat files of a zip (Hex for Windows: hex.exe and hex.com) into dir.
func unzipAll(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		name := filepath.Base(f.Name)
		if f.FileInfo().IsDir() || name == "." || strings.HasPrefix(name, ".") {
			continue
		}
		if err := extract(f, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
