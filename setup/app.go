package main

// The app: an icon in the menu bar (macOS) or the notification area (Windows) and a
// window with the state, the costs and the wizards. Only one runs at a time; a second
// start shows the window of the first.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type appLock struct {
	PID   int    `json:"pid"`
	Port  int    `json:"port"`
	Token string `json:"token"`
}

func (e *env) appLockFile() string { return filepath.Join(e.base, "app.json") }

// knock asks a running app to show its window (or to quit); false if none answers.
func (e *env) knock(what string) bool {
	data, err := os.ReadFile(e.appLockFile())
	if err != nil {
		return false
	}
	var l appLock
	if json.Unmarshal(data, &l) != nil || l.Port == 0 {
		return false
	}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/%s", l.Port, what), bytes.NewReader([]byte("{}")))
	req.Header.Set("X-Token", l.Token)
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// window is the separate process that shows the page; the icon's process keeps it.
type windowKeeper struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	url  string
	srv  *appServer
	done chan struct{}
}

func (w *windowKeeper) show() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd != nil {
		select {
		case <-w.done:
		default:
			allowForeground()
			w.srv.broadcast(event{"focus", nil})
			return
		}
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	// The address carries the window's token: through a pipe, not as an argument – every program of the
	// user sees the arguments (`ps aux` in a chat gave it to a cloud model, mac-test, Beta 293).
	cmd := exec.Command(self, "window")
	cmd.Stdin = strings.NewReader(w.url + "\n")
	if cmd.Start() != nil {
		return
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	w.cmd, w.done = cmd, done
}

// open: the window is up now.
func (w *windowKeeper) open() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd == nil {
		return false
	}
	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

func (w *windowKeeper) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd != nil && w.cmd.Process != nil {
		w.cmd.Process.Kill()
	}
}

// runApp starts the icon and the service behind the window. --background: no window at
// the start (login); --serve: only the service, its address on standard output (tests).
func runApp(e *env, o *options) int {
	manifestFallback = true // a half-published new state is not a problem (manifest.go)
	// A second start (a click on the program while it runs in the tray) is the foreground
	// process: it lets the window that the running one opens come to the front – without it
	// Windows kept the new window behind the others (win-test, Beta 192).
	if !o.has("replace") && !o.has("serve") {
		allowForeground()
	}
	if !o.has("replace") && !o.has("serve") && e.knock("show") {
		return exitOK
	}
	if o.has("replace") {
		// Started by an older version itself (macOS): once more through LaunchServices, so that
		// Mail and Calendar ask for »Brain Setup« (place_darwin.go).
		args := []string{"app", "--replace"}
		if o.has("background") {
			args = append(args, "--background")
		}
		if e.relaunchThroughLaunchServices(args) {
			return exitOK
		}
		// The previous version hands over: give it a moment to quit.
		for i := 0; i < 20 && e.knock("quit"); i++ {
			time.Sleep(300 * time.Millisecond)
		}
	}
	defer e.openLog()()
	srv, err := newAppServer(e)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitProblem
	}
	// brain-mail's scripts for Mail and Calendar run as children of this app (macOS, apple_dienst_darwin.go)
	defer e.serveAppleZugriff()()
	srv.resumeRuns()
	go e.resumeBoardFetches() // a program of an evaluation an update cut off (board_fetch.go)
	go srv.watchReviews()
	go srv.wissenMigrate()
	if o.has("serve") {
		fmt.Println(srv.url())
		srv.refresh()
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
		return exitOK
	}
	lock, _ := json.Marshal(appLock{PID: os.Getpid(), Port: srv.port, Token: srv.token})
	writeAtomic(e.appLockFile(), lock, 0o600)
	defer os.Remove(e.appLockFile())

	keeper := &windowKeeper{url: srv.url(), srv: srv}
	srv.onShow = keeper.show
	srv.windowOpen = keeper.open
	go srv.watchAgent()
	go srv.keepHex() // Hex for meeting transcripts, hidden (besprechung.go)
	showAtStart := !o.has("background")
	runTray(e, srv, keeper, showAtStart)
	keeper.close()
	return exitOK
}

// statusLines: the short form of the state for the icon's menu.
func statusLines(s *deviceStatus) (head, cost string) {
	switch s.Overall {
	case "ok":
		head = "✓ Alles in Ordnung"
	case "update":
		head = "↓ " + s.Headline
	case "problem":
		head = "⚠ " + s.Headline
		if list := s.problemList(); len(list) > 0 {
			head = "⚠ " + truncate(list[0], 60)
		}
	case "setup":
		head = "⚠ Nicht eingerichtet"
	case "busy":
		head = "… Vorgang läuft"
	}
	if s.Costs != nil {
		today, month := dollars(s.Costs.Periods["today"].CostUSD), dollars(s.Costs.Periods["last_30_days"].CostUSD)
		// Same amounts as »Meine Kosten« in the window: the person's spending in euros while a
		// budget runs, else the key's costs in dollars.
		if t, m, ok := s.Costs.ownEuros(); ok {
			today, month = t, m
		}
		cost = fmt.Sprintf("Kosten heute %s · 30 Tage %s", today, month)
	}
	return
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ownEuros: today's and the last 30 days' spending of this person from the running budget, as
// »Meine Kosten« shows it; ok only when the budget runs and gives both.
func (c *costs) ownEuros() (today, month string, ok bool) {
	var b struct {
		State string `json:"state"`
		Me    map[string]*struct {
			SpentEUR float64 `json:"spent_eur"`
		} `json:"me"`
	}
	if len(c.Budget) == 0 || json.Unmarshal(c.Budget, &b) != nil || b.State != "running" || b.Me["today"] == nil || b.Me["last_30_days"] == nil {
		return "", "", false
	}
	return euros(b.Me["today"].SpentEUR), euros(b.Me["last_30_days"].SpentEUR), true
}

func euros(v float64) string {
	// Rounded like the window (Intl.NumberFormat: half away from zero), not Go's binary rounding.
	return strings.Replace(fmt.Sprintf("%.2f €", math.Round(v*100)/100), ".", ",", 1)
}

func dollars(v float64) string {
	return strings.Replace(fmt.Sprintf("%.2f $", v), ".", ",", 1)
}

// readWindowAddress: the one line the icon's process hands to the window – an address of this device.
func readWindowAddress(r io.Reader) string {
	line, _ := bufio.NewReader(io.LimitReader(r, 4096)).ReadString('\n')
	line = strings.TrimSpace(line)
	if u, err := url.Parse(line); err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return ""
	}
	return line
}
