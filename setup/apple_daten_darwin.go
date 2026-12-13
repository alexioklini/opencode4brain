//go:build darwin

package main

// brain-mail's fast way on the Mac: requests with a »kind« instead of a script, answered by this
// app from Mail's own data (setup/maildaten: the index »Envelope Index« and the .emlx files) and
// from EventKit (kalender_darwin.go) – milliseconds where AppleScript took minutes on a large
// mailbox. The request comes over the same socket as a script (apple_dienst_darwin.go) and needs
// the same release (mail_freigabe.go), checked before anything here runs.
//
// Why here and not in brain-mail: ~/Library/Mail opens only for a program with Full Disk Access,
// and macOS gives it to »Brain Setup«; brain-mail (and the opencode service that starts it) has
// none. The reads happen in this process, so it is Brain Setup's permission that counts – and
// only these fixed kinds can use it: no request runs a program or SQL of its own.
//
// The test fence (mail-kalender/brain-mail/sperre.go) holds here as well: while abnahme.json
// is there, a request sees the mailbox »On My Mac« of its folder alone and only mails and
// appointments with its marker – whatever brain-mail asked for.
//
// Answers: Stdout the JSON of the kind; Exit 0. 4 not found, 6 no Full Disk Access, 7 the data
// are not there or not understood (brain-mail falls back to AppleScript), 8 no full calendar
// access (brain-mail's JXA way asks macOS). Counterpart: brain-mail apple_darwin.go askData.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"opencode4brain/setup/maildaten"
)

const (
	dataNotFound   = 4
	dataNoAccess   = 6
	dataUnreadable = 7
	dataNoCalendar = 8
)

var appleDataKinds = map[string]bool{"mail-suchen": true, "mail-ordner": true, "mail-lesen": true, "mail-anhang": true,
	"mail-daten": true, "kalender-termine": true, "kalender-status": true}

// mailHome: whose ~/Library/Mail is read – this user's; replaced in tests (never the real one there).
func (e *env) mailHome() string { return e.home }

// appleFence: the test fence of brain-mail, nil when it is off; one that is there but not
// understood fences everything off (as brain-mail's loadFence).
func (e *env) appleFence() *struct{ Ordner, Marke string } {
	data, err := os.ReadFile(filepath.Join(e.configDir(), mailSkill, "abnahme.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return &struct{ Ordner, Marke string }{"-", "\x00"}
	}
	var f struct {
		Ordner string `json:"ordner"`
		Marke  string `json:"marke"`
	}
	if json.Unmarshal(data, &f) != nil || strings.TrimSpace(f.Ordner) == "" || strings.TrimSpace(f.Marke) == "" {
		return &struct{ Ordner, Marke string }{"-", "\x00"}
	}
	return &struct{ Ordner, Marke string }{strings.TrimSpace(f.Ordner), strings.TrimSpace(f.Marke)}
}

// mailDataState: Mail's data for the window's card »Mail-Daten lesen« (mail_zugriff.go).
func (e *env) mailDataState() string { return maildaten.Probe(e.mailHome()) }

// tccReset: forgets this app's Full Disk Access entry; replaced in tests (never the real one there).
var tccReset = func() error {
	return exec.Command("/usr/bin/tccutil", "reset", "SystemPolicyAllFiles", bundleID).Run()
}

// forgetMailData: without Full Disk Access, the entry macOS keeps for this app goes first (since
// 0.25.4). An entry made for an earlier build – ad hoc signed, before our certificate (0.25.3) –
// names that build's code hash: the switch in System Settings shows »on«, and macOS still says
// no (the M2, 13.12.2026: switching it off and on did nothing; only »–« and »+« helped). Without
// the entry, switching »Brain Setup« on makes a new one for our certificate, which every later
// update keeps. A read right after has macOS list the app again, switched off.
func (e *env) forgetMailData() {
	if err := tccReset(); err != nil {
		fmt.Fprintf(e.log, "Festplattenvollzugriff: alter Eintrag nicht entfernt (%v)\n", err)
		return
	}
	fmt.Fprintln(e.log, "Festplattenvollzugriff: alter Eintrag von Brain Setup entfernt")
	e.mailDataState()
}

func dataFailure(err error) appleAnswer {
	switch {
	case errors.Is(err, maildaten.ErrNotFound):
		return appleAnswer{Exit: dataNotFound, Stderr: "nicht-gefunden"}
	case errors.Is(err, maildaten.ErrNoAccess):
		return appleAnswer{Exit: dataNoAccess, Stderr: "kein Festplattenvollzugriff"}
	}
	return appleAnswer{Exit: dataUnreadable, Stderr: err.Error()}
}

func dataOK(v any) appleAnswer {
	out, err := json.Marshal(v)
	if err != nil {
		return appleAnswer{Exit: dataUnreadable, Stderr: err.Error()}
	}
	return appleAnswer{Stdout: string(out)}
}

// appleData answers one request of a kind (the release is checked already).
func (e *env) appleData(r appleRequest) appleAnswer {
	fence := e.appleFence()
	switch r.Kind {
	case "kalender-status":
		st := eventKit.status()
		n := 0
		if st == 3 {
			n = eventKit.count()
		}
		return dataOK(map[string]int{"status": st, "kalender": n})
	case "kalender-termine":
		var q struct {
			Von int64 `json:"von_ms"`
			Bis int64 `json:"bis_ms"`
		}
		if json.Unmarshal(r.Data, &q) != nil || q.Bis <= q.Von {
			return appleAnswer{Exit: 2, Stderr: "Anfrage: unvollständig"}
		}
		out, ok := eventKit.events(q.Von, q.Bis)
		if !ok {
			return appleAnswer{Exit: dataNoCalendar, Stderr: strconv.Itoa(eventKit.status())}
		}
		if fence != nil {
			var keep []string
			for _, rec := range strings.Split(out, "\x1e") {
				if f := strings.Split(rec, "\x1f"); len(f) > 4 && strings.Contains(f[4], fence.Marke) {
					keep = append(keep, rec)
				}
			}
			out = strings.Join(keep, "\x1e")
		}
		return appleAnswer{Stdout: out}
	case "mail-daten":
		return dataOK(map[string]string{"zustand": maildaten.Probe(e.mailHome())})
	}
	lib, err := maildaten.Find(e.mailHome())
	if err != nil {
		return dataFailure(err)
	}
	switch r.Kind {
	case "mail-suchen":
		var q maildaten.Query
		if json.Unmarshal(r.Data, &q) != nil {
			return appleAnswer{Exit: 2, Stderr: "Anfrage: unvollständig"}
		}
		if fence != nil {
			if q.Ordner != "" && !strings.EqualFold(q.Ordner, fence.Ordner) {
				return appleAnswer{Exit: dataNotFound, Stderr: "nicht-gefunden"}
			}
			q.Ordner, q.Lokal = fence.Ordner, true
		}
		hits, err := lib.Search(q)
		if err != nil {
			return dataFailure(err)
		}
		if fence != nil {
			keep := []maildaten.Hit{}
			for _, h := range hits {
				if strings.Contains(h.Betreff, fence.Marke) {
					keep = append(keep, h)
				}
			}
			hits = keep
		}
		return dataOK(hits)
	case "mail-ordner":
		var q struct {
			Ordner string `json:"ordner"`
			Lokal  bool   `json:"lokal"`
		}
		json.Unmarshal(r.Data, &q)
		if fence != nil {
			q.Ordner, q.Lokal = fence.Ordner, true
		}
		boxes, err := lib.Folders(q.Ordner, q.Lokal)
		if err != nil {
			return dataFailure(err)
		}
		return dataOK(boxes)
	case "mail-lesen", "mail-anhang":
		var q struct {
			Ref maildaten.Ref `json:"ref"`
			Max int           `json:"max_zeichen"`
			Nr  int           `json:"nr"`
		}
		if json.Unmarshal(r.Data, &q) != nil || q.Ref.Nr <= 0 || q.Ref.Ordner == "" {
			return appleAnswer{Exit: 2, Stderr: "Anfrage: unvollständig"}
		}
		if fence != nil && (q.Ref.Konto != "" || !strings.EqualFold(q.Ref.Ordner, fence.Ordner)) {
			return appleAnswer{Exit: dataNotFound, Stderr: "nicht-gefunden"}
		}
		m, err := lib.Read(q.Ref, q.Max)
		if err != nil {
			return dataFailure(err)
		}
		if fence != nil && !strings.Contains(m.Betreff, fence.Marke) {
			return appleAnswer{Exit: dataNotFound, Stderr: "nicht-gefunden"}
		}
		if r.Kind == "mail-lesen" {
			return dataOK(m)
		}
		name, data, err := lib.AttachmentData(q.Ref, q.Nr)
		if err != nil {
			return dataFailure(err)
		}
		return dataOK(map[string]string{"name": name, "daten": base64.StdEncoding.EncodeToString(data)})
	}
	return appleAnswer{Exit: 2, Stderr: "Anfrage: unvollständig"}
}
