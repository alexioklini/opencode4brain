package main

// Speech to text on this device (phase 1). Nothing stays in memory between jobs: each job starts a
// short-lived process that loads the model from disk, does the job and ends; »Abbrechen« ends it at
// once. The programs and the model are on the device in advance (the plugin opencode-uebersetzungen
// puts them into python-env/uebersetzungen with the normal setup and update, checked against their
// checksums), so a recording starts at once – also in a meeting, also without network.
//
//   macOS    brain-erkennen (Apple's SpeechTranscriber on the device; no model of ours)
//   Windows  ue_sprache.py with faster-whisper (Whisper small, int8, on the CPU), threads limited
//            so the laptop stays usable; also a Mac without Apple's speech models (a virtual
//            machine) or for a language Apple does not offer (decision of 08.12.2026)
//
// Live recording: the window sends the microphone as 16 kHz PCM while it records; the process
// starts with the first press of »Aufnehmen« and takes the sound from the first moment, while its
// model loads, so nothing is lost. The sound is also kept as a WAV file of the job.
//
// Speech never goes to the router: the M4 has no speech model for files (only a realtime one).

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errCancelled = errors.New("Abgebrochen.")

const uChunkMax = 1 << 20 // one piece of a live recording (about 30 s)

// ---- running jobs: cancel ---------------------------------------------------------------------

type uRunning struct {
	ctx    context.Context
	cancel context.CancelFunc
	live   *uLive
	trace  *uTrace // its calls, also those still running (the page's diagnosis)
}

var uJobsRunning = struct {
	sync.Mutex
	m map[string]*uRunning
}{m: map[string]*uRunning{}}

// uTrack: the job's context (cancelled by »Abbrechen«) and what ends its entry.
func uTrack(id string) (context.Context, func()) {
	uJobsRunning.Lock()
	defer uJobsRunning.Unlock()
	r := uJobsRunning.m[id]
	if r == nil {
		ctx, cancel := context.WithCancel(context.Background())
		r = &uRunning{ctx: ctx, cancel: cancel}
		uJobsRunning.m[id] = r
	}
	return r.ctx, func() {
		uJobsRunning.Lock()
		delete(uJobsRunning.m, id)
		uJobsRunning.Unlock()
		r.cancel()
	}
}

// uRunningTrace: the calls of a job that runs now.
func uRunningTrace(id string) *uTrace {
	uJobsRunning.Lock()
	defer uJobsRunning.Unlock()
	if r := uJobsRunning.m[id]; r != nil {
		return r.trace
	}
	return nil
}

func uCancel(id string) bool {
	uJobsRunning.Lock()
	r := uJobsRunning.m[id]
	uJobsRunning.Unlock()
	if r == nil {
		return false
	}
	r.cancel()
	return true
}

func uCancelled(id string) bool {
	uJobsRunning.Lock()
	r := uJobsRunning.m[id]
	uJobsRunning.Unlock()
	return r != nil && r.ctx.Err() != nil
}

// ---- the engine --------------------------------------------------------------------------------

type uEngine struct {
	argv  []string // the program (and script)
	model string   // Whisper: the model folder
	apple bool
	langs map[string]bool // Apple: the locales SpeechTranscriber offers on this Mac
	terms string          // Whisper: words of the field it is told of (glossary, bank terms)
}

// uBankTerms: words of a bank Whisper gets wrong without a hint (»Kontokochentkredit«).
const uBankTerms = "Kontokorrentkredit, Sollzins, Habenzins, Dauerauftrag, Überweisung, Lastschrift, IBAN, BIC, Tilgung, Darlehen, Zinsbindung, Bürgschaft, Kreditrahmen"

// uSpeechTerms: the glossary's terms and the bank's words, for Whisper.
func uSpeechTerms(set uSettings) string {
	seen, out := map[string]bool{}, []string{}
	for _, t := range set.Glossary {
		if s := strings.TrimSpace(t.Source); s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	for _, s := range strings.Split(uBankTerms, ", ") {
		if !seen[strings.ToLower(s)] {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

// speaks: the engine can take this language ("" = not chosen: Deutsch for Apple, found by Whisper).
func (en *uEngine) speaks(from string) bool {
	if en == nil {
		return false
	}
	if !en.apple || en.langs == nil {
		return true
	}
	locale := uLocales[from]
	if locale == "" {
		locale = "de-DE"
	}
	return en.langs[locale]
}

// uAppleLangs: what »brain-erkennen sprachen« names, asked once per program file. Without Apple's
// speech models (a virtual machine has none) the list is empty: no speech on this Mac.
var uAppleLangs = struct {
	sync.Mutex
	key   string
	langs map[string]bool
}{}

func uAppleSpeech(helper string) map[string]bool {
	info, err := os.Stat(helper)
	if err != nil {
		return map[string]bool{}
	}
	key := helper + "|" + info.ModTime().String()
	uAppleLangs.Lock()
	defer uAppleLangs.Unlock()
	if uAppleLangs.key == key {
		return uAppleLangs.langs
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "sprachen")
	hideWindow(cmd)
	out, _ := cmd.Output()
	var res struct {
		Supported []string `json:"supported"`
	}
	langs := map[string]bool{}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if json.Unmarshal([]byte(lines[len(lines)-1]), &res) == nil {
		for _, l := range res.Supported {
			langs[l] = true
		}
	}
	if ctx.Err() == nil { // a slow answer is asked again next time
		uAppleLangs.key, uAppleLangs.langs = key, langs
	}
	return langs
}

// uEngineHook stands in for the engine in tests.
var uEngineHook func(e *env, set uSettings) *uEngine

// uStarted is told every process started (tests: none may stay).
var uStarted func(pid int)

func (e *env) uEnvDir() string {
	base := filepath.Join(e.configDir(), "python-env")
	if runtime.GOOS == "windows" && os.Getenv("APPDATA") != "" && e.configDirOverride == "" {
		base = filepath.Join(os.Getenv("APPDATA"), "opencode", "python-env")
	}
	return filepath.Join(base, "uebersetzungen")
}

// uSpeechEngine: the speech recognition of this device, nil when it is not (yet) there. On a Mac
// Apple's where it has speech models, else Whisper as on Windows.
func (e *env) uSpeechEngine(set uSettings) *uEngine {
	if uEngineHook != nil {
		return uEngineHook(e, set)
	}
	if runtime.GOOS == "darwin" {
		if helper := filepath.Join(e.uEnvDir(), "bin", "brain-erkennen"); exists(helper) {
			if langs := uAppleSpeech(helper); len(langs) > 0 {
				return &uEngine{argv: []string{helper}, apple: true, langs: langs}
			}
		}
	}
	return e.uWhisper(set)
}

// uSpeechFor: the engine for a language – Apple's when it speaks it, else Whisper; nil: none here.
func (e *env) uSpeechFor(set uSettings, from string) *uEngine {
	en := e.uSpeechEngine(set)
	if en.speaks(from) {
		return en
	}
	if en != nil && en.apple {
		return e.uWhisper(set)
	}
	return nil
}

// uSpeechMissing: why there is no speech recognition, for the log (never shown).
func (e *env) uSpeechMissing() string {
	dir := e.uEnvDir()
	var why []string
	if runtime.GOOS == "darwin" {
		if helper := filepath.Join(dir, "bin", "brain-erkennen"); !exists(helper) {
			why = append(why, "brain-erkennen fehlt")
		} else if len(uAppleSpeech(helper)) == 0 {
			why = append(why, "Apple: keine Sprachmodelle")
		}
	}
	for _, f := range []string{e.uWhisperPython(), filepath.Join(e.uSkillDir(), "scripts", "ue_sprache.py"), filepath.Join(dir, "modelle", "whisper-small-int8", "model.bin")} {
		if !exists(f) {
			why = append(why, filepath.Base(filepath.Dir(f))+"/"+filepath.Base(f)+" fehlt")
		}
	}
	return strings.Join(why, ", ")
}

func (e *env) uWhisperPython() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(e.uEnvDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(e.uEnvDir(), "venv", "bin", "python")
}

// uWhisper: Whisper small with faster-whisper from the plugin's environment.
func (e *env) uWhisper(set uSettings) *uEngine {
	dir := e.uEnvDir()
	py := e.uWhisperPython()
	script := filepath.Join(e.uSkillDir(), "scripts", "ue_sprache.py")
	model := filepath.Join(dir, "modelle", "whisper-small-int8")
	if exists(py) && exists(script) && exists(filepath.Join(model, "model.bin")) {
		return &uEngine{argv: []string{py, script}, model: model, terms: uSpeechTerms(set)}
	}
	return nil
}

// uThreads: physical cores − 1, so the laptop stays usable (Intel counts each core twice).
func uThreads() int {
	n := runtime.NumCPU()
	if runtime.GOARCH == "amd64" && n >= 4 {
		n /= 2
	}
	if n -= 1; n < 1 {
		n = 1
	}
	return n
}

var uLocales = map[string]string{"de": "de-DE", "en": "en-US", "fr": "fr-FR", "es": "es-ES", "it": "it-IT", "nl": "nl-NL",
	"pt": "pt-PT", "pl": "pl-PL", "cs": "cs-CZ", "hu": "hu-HU", "ru": "ru-RU", "tr": "tr-TR", "ja": "ja-JP", "zh": "zh-CN"}

func (en *uEngine) args(mode, file, from string) []string {
	out := append([]string{}, en.argv...)
	if en.apple {
		locale := uLocales[from]
		if locale == "" {
			locale = "de-DE" // Apple needs the language; Deutsch unless one is chosen
		}
		if mode == "datei" {
			return append(out, "audio", file, locale)
		}
		return append(out, "live", locale)
	}
	if mode == "datei" {
		out = append(out, "datei", file)
	} else {
		out = append(out, "live")
	}
	out = append(out, en.model, "--threads", strconv.Itoa(uThreads()))
	if from != "" {
		out = append(out, "--sprache", from)
	}
	if en.terms != "" && (from == "" || from == "de") {
		out = append(out, "--begriffe", en.terms)
	}
	return out
}

// uEv: one line of the engine (ue_sprache.py's protocol; brain-erkennen audio answers {ok, …}).
type uEv struct {
	Event    string  `json:"event"`
	Segments []uSeg  `json:"segments"`
	Text     string  `json:"text"`
	Sprache  string  `json:"sprache"`
	Language string  `json:"language"`
	Error    string  `json:"error"`
	Ok       *bool   `json:"ok"`
	Done     float64 `json:"fertig_s"`
	Total    float64 `json:"gesamt_s"`
}

type uProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan uEv
	done   chan error
	mu     sync.Mutex
	tail   []string // the last lines it wrote to stderr (not its progress)
}

func (p *uProc) stderrTail() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.tail, "\n")
}

func uEngineStart(ctx context.Context, argv []string, live bool) (*uProc, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	hideWindow(cmd)
	// Never fetch anything at run time: the model is on the device.
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "HF_HUB_OFFLINE=1", "OMP_NUM_THREADS="+strconv.Itoa(uThreads()))
	cmd.WaitDelay = 3 * time.Second
	p := &uProc{cmd: cmd, events: make(chan uEv, 64), done: make(chan error, 1)}
	var err error
	if live {
		if p.stdin, err = cmd.StdinPipe(); err != nil {
			return nil, err
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Die Spracherkennung ließ sich nicht starten.")
	}
	if uStarted != nil {
		uStarted(cmd.Process.Pid)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s := bufio.NewScanner(stdout)
		s.Buffer(make([]byte, 64<<10), 16<<20)
		for s.Scan() {
			var ev uEv
			if json.Unmarshal(s.Bytes(), &ev) != nil {
				continue
			}
			if ev.Event == "" && ev.Ok != nil {
				ev.Event = "fertig"
				if !*ev.Ok {
					ev.Event = "fehler"
				}
			}
			p.events <- ev
		}
	}()
	go func() {
		defer wg.Done()
		s := bufio.NewScanner(stderr)
		for s.Scan() {
			f := strings.Fields(s.Text())
			if len(f) == 3 && f[0] == "fortschritt" {
				done, _ := strconv.ParseFloat(f[1], 64)
				total, _ := strconv.ParseFloat(f[2], 64)
				p.events <- uEv{Event: "fortschritt", Done: done, Total: total}
				continue
			}
			p.mu.Lock()
			if p.tail = append(p.tail, s.Text()); len(p.tail) > 40 {
				p.tail = p.tail[1:]
			}
			p.mu.Unlock()
		}
	}()
	go func() {
		wg.Wait()
		close(p.events)
		p.done <- cmd.Wait()
	}()
	return p, nil
}

// uCollect reads the engine's lines until it ends; on is told each one.
func uCollect(ctx context.Context, p *uProc, on func(uEv)) (string, string, []uSeg, error) {
	var final *uEv
	var failed string
	for ev := range p.events {
		switch ev.Event {
		case "fertig":
			e := ev
			final = &e
		case "fehler":
			failed = ev.Error
		}
		if on != nil {
			on(ev)
		}
	}
	<-p.done
	if ctx.Err() != nil {
		return "", "", nil, errCancelled
	}
	if failed != "" {
		return "", "", nil, errors.New(failed)
	}
	if final == nil {
		return "", "", nil, fmt.Errorf("Die Spracherkennung hat unerwartet aufgehört.")
	}
	lang := final.Sprache
	if lang == "" {
		lang = final.Language
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		lang = lang[:i]
	}
	for i := range final.Segments {
		final.Segments[i].Text = strings.TrimSpace(final.Segments[i].Text)
	}
	return strings.TrimSpace(final.Text), lang, final.Segments, nil
}

// uTranscribeHere: an audio file to text on this device, in a process for this job only.
func (e *env) uTranscribeHere(ctx context.Context, en *uEngine, file, from string, progress func(float64)) (string, string, []uSeg, error) {
	argv := en.args("datei", file, from)
	start := time.Now()
	p, err := uEngineStart(ctx, argv, false)
	if err != nil {
		e.ueTrace.add(uDiag{At: start, Kind: "script", What: filepath.Base(argv[0]) + " datei", Status: -1, Error: err.Error()})
		return "", "", nil, err
	}
	text, lang, segs, err := uCollect(ctx, p, func(ev uEv) {
		if ev.Event == "fortschritt" && ev.Total > 0 && progress != nil {
			progress(ev.Done / ev.Total)
		}
	})
	what := filepath.Base(argv[0])
	for _, a := range argv[1:] {
		if strings.HasSuffix(a, ".py") {
			what = filepath.Base(a)
		}
	}
	d := uDiag{At: start, Kind: "script", What: what + " datei", Stderr: p.stderrTail(), Ms: uSince(start)}
	if p.cmd.ProcessState != nil {
		d.Status = p.cmd.ProcessState.ExitCode()
	}
	if err != nil {
		d.Error = err.Error()
	}
	e.ueTrace.add(d)
	return text, lang, segs, err
}

// ---- live recording ---------------------------------------------------------------------------

type uLive struct {
	mu    sync.Mutex
	proc  *uProc // nil: only recorded, turned into text by the router at the end
	wav   *os.File
	bytes int64
	ended bool
	done  chan struct{}
}

// errOnlyRecorded: the recording is in its file; the router turns it into text.
var errOnlyRecorded = errors.New("only recorded")

// uLiveStart: the process starts now, before the first sound arrives; it loads its model while the
// window already records. Without an engine (nil) the sound is only kept.
func uLiveStart(id string, en *uEngine, from, wav string) (*uLive, error) {
	f, err := os.OpenFile(wav, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	f.Write(uWavHeader(0))
	ctx, _ := uTrack(id)
	var p *uProc
	if en != nil {
		if p, err = uEngineStart(ctx, en.args("live", "", from), true); err != nil {
			f.Close()
			uCancel(id)
			return nil, err
		}
	}
	l := &uLive{proc: p, wav: f, done: make(chan struct{})}
	uJobsRunning.Lock()
	uJobsRunning.m[id].live = l
	uJobsRunning.Unlock()
	return l, nil
}

func uLiveOf(id string) *uLive {
	uJobsRunning.Lock()
	defer uJobsRunning.Unlock()
	if r := uJobsRunning.m[id]; r != nil {
		return r.live
	}
	return nil
}

func (l *uLive) write(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return fmt.Errorf("Die Aufnahme ist schon beendet.")
	}
	l.wav.Write(data)
	l.bytes += int64(len(data))
	if l.proc == nil {
		return nil
	}
	if _, err := l.proc.stdin.Write(data); err != nil {
		return fmt.Errorf("Die Spracherkennung hat aufgehört.")
	}
	return nil
}

// stop: no more sound; the process transcribes the rest and ends.
func (l *uLive) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return
	}
	l.ended = true
	if l.proc != nil {
		l.proc.stdin.Close()
	}
	l.wav.Seek(0, 0)
	l.wav.Write(uWavHeader(l.bytes))
	l.wav.Close()
	close(l.done)
}

// uWavHeader: 16 kHz, mono, 16 bit.
func uWavHeader(size int64) []byte {
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+size))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], 16000)
	binary.LittleEndian.PutUint32(h[28:], 32000)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(size))
	return h
}

// uLiveWait: the text of a live recording as it comes; final when the recording ended.
func (e *env) uLiveWait(ctx context.Context, j *uJob, save func()) (string, string, []uSeg, error) {
	l := uLiveOf(j.ID)
	if l == nil {
		return "", "", nil, fmt.Errorf("Die Aufnahme läuft nicht mehr.")
	}
	defer l.stop()
	if l.proc == nil {
		j.Phase = "Nimmt auf"
		save()
		select {
		case <-l.done:
			return "", "", nil, errOnlyRecorded
		case <-ctx.Done():
			return "", "", nil, errCancelled
		}
	}
	var done []string
	return uCollect(ctx, l.proc, func(ev uEv) {
		switch ev.Event {
		case "bereit":
			j.Phase = "Hört zu"
		case "text":
			for _, s := range ev.Segments {
				done = append(done, strings.TrimSpace(s.Text))
			}
			j.Input, j.Pending = strings.Join(done, " "), ""
		case "vorlaeufig":
			var p []string
			for _, s := range ev.Segments {
				p = append(p, strings.TrimSpace(s.Text))
			}
			j.Pending = strings.Join(p, " ")
		default:
			return
		}
		save()
	})
}

// ---- the window's calls -----------------------------------------------------------------------

// uebersetzungenLive: start, stop and cancel of a recording or a job (JSON).
func (a *appServer) uebersetzungenLive(w http.ResponseWriter, path string, r uRequest) bool {
	e := a.base
	switch path {
	case "uebersetzungen/live/start":
		set := e.uResolve(e.uLoadSettings())
		en := e.uSpeechFor(set, r.From)
		if en == nil {
			if e.log != nil {
				fmt.Fprintf(e.log, "%s Übersetzungen: keine Spracherkennung – %s\n", e.now().Format("2006-01-02 15:04:05"), e.uSpeechMissing())
			}
			fail(w, 400, uNoSpeech)
			return true
		}
		dir := filepath.Join(e.uDir(), "aufnahmen")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			fail(w, 500, err.Error())
			return true
		}
		file := filepath.Join(dir, "Aufnahme "+e.now().Format("2006-01-02 15-04-05")+".wav")
		for i := 2; exists(file); i++ {
			file = filepath.Join(dir, fmt.Sprintf("Aufnahme %s %d.wav", e.now().Format("2006-01-02 15-04-05"), i))
		}
		if err := os.WriteFile(file, uWavHeader(0), 0o600); err != nil {
			fail(w, 500, err.Error())
			return true
		}
		r.Kind, r.File, r.Live = "audio", file, false
		j, err := e.uNewJob(r)
		if err != nil {
			os.Remove(file)
			fail(w, 400, err.Error())
			return true
		}
		j.Recording = true
		if _, err := uLiveStart(j.ID, en, j.From, file); err != nil {
			os.Remove(file)
			fail(w, 500, err.Error())
			return true
		}
		e.uSave(j)
		go a.uRunJob(j)
		answer(w, 200, j)
	case "uebersetzungen/live/stop":
		if l := uLiveOf(r.ID); l != nil {
			l.stop()
		}
		answer(w, 200, map[string]bool{"ok": true})
	case "uebersetzungen/cancel":
		answer(w, 200, map[string]bool{"ok": uCancel(r.ID)})
	default:
		return false
	}
	return true
}

// uebersetzungenChunk: a piece of a live recording (the body is 16 kHz PCM).
func (a *appServer) uebersetzungenChunk(w http.ResponseWriter, r *http.Request) {
	l := uLiveOf(r.URL.Query().Get("id"))
	if l == nil {
		fail(w, 404, "Die Aufnahme läuft nicht mehr.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, uChunkMax+1))
	if err != nil || len(data) > uChunkMax {
		fail(w, 400, "Ungültiges Stück der Aufnahme.")
		return
	}
	if err := l.write(data); err != nil {
		fail(w, 409, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// uRunJob runs a job for the window: changes and a PII review of a cloud job are shown there.
func (a *appServer) uRunJob(j uJob) {
	a.base.uRunWith(j, func() { a.broadcast(event{"uebersetzungen", nil}) }, func(n reviewNotice) {
		a.broadcast(event{"pii", &n})
	})
}
