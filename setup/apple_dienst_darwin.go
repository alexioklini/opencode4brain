//go:build darwin

package main

// The resident way for brain-mail's scripts (Mail and Calendar on the Mac): the menu bar app,
// which runs from login on, takes each script over a Unix socket only this user can reach and
// runs osascript as its own child. macOS attributes an access to the responsible process of a
// chain; the app is responsible for itself (started by launchd at login, by LaunchServices, or
// anew after an update – measured 2026-12-12) and its binary is the executable of Brain
// Setup.app, so macOS asks and remembers »Brain Setup« – in milliseconds, without starting an
// instance per script (apple_zugriff.go, now the fallback).
//
// Format: brain-mail writes one JSON request (appleRequest) and reads one JSON answer
// (appleAnswer) on the same connection. Counterpart: mail-kalender/brain-mail/apple_darwin.go.
//
// Who may ask: the socket lies in a folder of mode 0700 and is 0600 itself; on top of that the
// peer's user (LOCAL_PEERCRED) must be this user; no TCP port, nothing for other users. And a
// request carries brain-mail's release (mail_freigabe.go): a process of this user could run
// osascript itself, but not with the access macOS gave »Brain Setup« – without the release, a
// script the model wrote in a chat where the skill is off would get that access here.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	appleSocketDir  = "zugriff"
	appleSocketName = "apple.sock"
	// appleParallel: scripts at once (several chats); further ones wait their turn. Mail answers
	// one Apple event after the other anyway.
	appleParallel = 4
	// appleMaxRequest: a script with its arguments (a draft's text) – far below this.
	appleMaxRequest = 16 << 20
)

func (e *env) appleSocket() string {
	return filepath.Join(e.base, appleSocketDir, appleSocketName)
}

// serveAppleZugriff listens until the returned stop is called; a socket it cannot make is
// logged and leaves brain-mail to its fallback.
func (e *env) serveAppleZugriff() (stop func()) {
	l, err := listenAppleSocket(e.appleSocket())
	if err != nil {
		if e.log != nil {
			fmt.Fprintln(e.log, "Mail und Kalender: kein Dienst für brain-mail:", err)
		}
		return func() {}
	}
	path := e.appleSocket()
	mine, _ := os.Stat(path)
	slots := make(chan struct{}, appleParallel)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go e.serveAppleConn(c.(*net.UnixConn), slots)
		}
	}()
	return func() {
		l.Close()
		// only the own socket: a newer app (after an update) may have made its own in the meantime
		if now, err := os.Stat(path); err == nil && mine != nil && os.SameFile(mine, now) {
			os.Remove(path)
		}
	}
}

func listenAppleSocket(path string) (*net.UnixListener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	// a socket of an app that ended (or is handing over after an update): this one takes over
	os.Remove(path)
	// no umask here (it is the whole process's): the folder of mode 0700 is what keeps others out
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(false) // stop removes it, and only its own
	os.Chmod(path, 0o600)
	return l, nil
}

// samePeerUser: the process at the other end runs as this user.
func samePeerUser(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		ok = err == nil && int(cred.Uid) == os.Getuid()
	})
	return ok
}

func (e *env) serveAppleConn(c *net.UnixConn, slots chan struct{}) {
	defer c.Close()
	if !samePeerUser(c) {
		return
	}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var raw json.RawMessage
	if json.NewDecoder(io.LimitReader(c, appleMaxRequest)).Decode(&raw) != nil {
		return
	}
	r, err := checkAppleRequest(raw)
	if err != nil {
		json.NewEncoder(c).Encode(appleAnswer{Stderr: err.Error(), Exit: 2})
		return
	}
	// only with brain-mail's release (mail_freigabe.go): not for a script of the model's own
	if !e.mailReleaseValid(r.Freigabe, r.Sitzung) {
		json.NewEncoder(c).Encode(appleAnswer{Stderr: mailReleaseOff, Exit: 5})
		return
	}
	// brain-mail closes the connection when it gives up (or is ended): the script ends with it
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.SetReadDeadline(time.Time{})
	go func() {
		io.Copy(io.Discard, c)
		cancel()
	}()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return
	}
	var a appleAnswer
	if r.Kind != "" {
		a = e.appleData(r) // Mail's data and EventKit in this process (apple_daten_darwin.go)
	} else {
		a = runAppleScriptCtx(ctx, r)
	}
	<-slots
	if ctx.Err() != nil {
		return
	}
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	json.NewEncoder(c).Encode(a)
}
