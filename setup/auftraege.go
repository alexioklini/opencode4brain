package main

// Jobs from the router (docs/plan-loeschen-dsgvo.md, stage 6): a channel of its own beside the
// forced update – an older brain-setup takes every command that is not »update« as taken back,
// so new kinds never go there.
//
// Every minute, next to the command, the update service fetches its open jobs
// (GET /v1/devices/jobs?device_id=) and answers each (POST /v1/devices/jobs/<id>): »in-arbeit«
// at the start and every five minutes, then »beantwortet« or »fehler«. Each job runs on a thread
// of its own; one the router hands out again (no word for 15 minutes) is not started twice. A job
// not done yet (a chat works) stays »in-arbeit« without a final answer: the router hands it out
// again and it is tried anew. An older router without the path answers 404: nothing happens.
//
// Kinds: nutzer-loeschen (the person of this device was deleted at the router: their chats,
// work folders, wastebasket, notes and user key go for good; results stay unless the job says
// otherwise). dsgvo-suche, dsgvo-loeschen, dsgvo-abschluss: dsgvo_suche.go (stages 7 and 8).

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const jobBeat = 5 * time.Minute

type deviceJob struct {
	ID       string          `json:"id"`
	Kind     string          `json:"art"`
	Load     json.RawMessage `json:"nutzlast"`
	Deadline string          `json:"frist"`
}

// jobOutcome: what a job leaves for the update service's own loop (a note in the window).
type jobOutcome struct {
	Kind, Title, Message string
}

// jobResult: the job is through (its answer is final) or must be tried again later.
type jobResult struct {
	Done    bool
	Result  any
	Detail  string
	Outcome *jobOutcome
}

type jobRunner struct {
	mu      sync.Mutex
	running map[string]bool
	out     chan jobOutcome
}

func newJobRunner() *jobRunner {
	return &jobRunner{running: map[string]bool{}, out: make(chan jobOutcome, 8)}
}

// jobsCall: the router's address for jobs, beside the one for commands.
func jobsCall(m *manifest) *serviceCall {
	c := commandCall(m)
	if c == nil {
		return nil
	}
	c.Path = strings.TrimSuffix(c.Path, "/command") + "/jobs"
	return c
}

// pollJobs fetches the open jobs and starts those not running yet.
func (a *agent) pollJobs() {
	e := a.e
	call := jobsCall(a.m)
	st := e.loadState()
	if call == nil || st.DeviceID == "" || a.info.State == "updating" {
		return
	}
	if a.jobs == nil {
		a.jobs = newJobRunner()
	}
	var answer struct {
		Jobs []deviceJob `json:"auftraege"`
	}
	if err := e.call(call, "GET", "device_id="+url.QueryEscape(st.DeviceID), nil, &answer); err != nil {
		return // an older router knows no jobs
	}
	for _, j := range answer.Jobs {
		a.jobs.mu.Lock()
		busy := a.jobs.running[j.ID]
		if !busy {
			a.jobs.running[j.ID] = true
		}
		a.jobs.mu.Unlock()
		if busy {
			continue
		}
		go a.runJob(*call, st.DeviceID, j)
	}
}

// jobNotes: what finished jobs left for the window; called from the loop.
func (a *agent) jobNotes() {
	if a.jobs == nil {
		return
	}
	for {
		select {
		case o := <-a.jobs.out:
			a.notice(o.Kind, o.Kind+"-"+a.e.now().Format("20060102150405"), o.Title, o.Message)
		default:
			return
		}
	}
}

func (a *agent) runJob(call serviceCall, device string, j deviceJob) {
	e := a.e
	defer func() {
		a.jobs.mu.Lock()
		delete(a.jobs.running, j.ID)
		a.jobs.mu.Unlock()
	}()
	answer := func(state, detail string, result any) {
		body := map[string]any{"stand": state, "detail": truncate(detail, 400)}
		if result != nil {
			body["ergebnis"] = result
		}
		data, _ := json.Marshal(body)
		c := call
		c.Path += "/" + url.PathEscape(j.ID)
		if err := e.call(&c, "POST", "device_id="+url.QueryEscape(device), data, nil); err != nil {
			e.say("Auftrag %s: Antwort an den Router ging nicht: %v", j.ID, err)
		}
	}
	answer("in-arbeit", "", nil)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(jobBeat)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				answer("in-arbeit", "", nil)
			}
		}
	}()
	var r jobResult
	var err error
	switch j.Kind {
	case "nutzer-loeschen":
		r, err = e.jobEraseUser(j.Load)
	case "dsgvo-suche":
		r, err = e.jobDsgvoSearch(j.Load)
	case "dsgvo-loeschen":
		r, err = e.jobDsgvoDelete(j.Load)
	case "dsgvo-abschluss":
		r, err = e.jobDsgvoClose(j.Load)
	default:
		// a kind this version does not know yet: the router learns it at once
		answer("fehler", "Auf diesem Gerät noch nicht möglich (Brain Setup "+version+")", nil)
		return
	}
	switch {
	case err != nil:
		e.say("Auftrag %s (%s): %v", j.ID, j.Kind, err)
		answer("fehler", err.Error(), r.Result)
	case !r.Done:
		answer("in-arbeit", r.Detail, nil) // tried again when the router hands it out again
	default:
		e.say("Auftrag %s (%s) erledigt", j.ID, j.Kind)
		answer("beantwortet", r.Detail, r.Result)
		if r.Outcome != nil && a.jobs != nil {
			select {
			case a.jobs.out <- *r.Outcome:
			default:
			}
		}
	}
}

// ---- nutzer-loeschen ----------------------------------------------------------------------

type eraseUserLoad struct {
	UserID  int  `json:"user_id"`
	Results bool `json:"ergebnisse"`
}

type eraseUserResult struct {
	Chats    int      `json:"chats"`
	Work     int      `json:"arbeitsdateien"`
	Results  int      `json:"ergebnisse"`
	Bin      bool     `json:"papierkorb"`
	Problems []string `json:"probleme,omitempty"`
}

// jobEraseUser deletes, for good, what this device holds of its deleted person: every chat with
// its work folders (results only if asked), the wastebasket, the notes about chats, chats kept,
// the knowledge picked per chat, the chats' »Sicherheit« and the user key. A chat that works waits: the job comes again.
// Knowledge collections are left: they may be shared with others (stage 7 reports them).
func (e *env) jobEraseUser(raw json.RawMessage) (jobResult, error) {
	var load eraseUserLoad
	if err := json.Unmarshal(raw, &load); err != nil || load.UserID <= 0 {
		return jobResult{}, fmt.Errorf("Auftrag ohne Person")
	}
	chats, err := e.allChats()
	if err != nil {
		return jobResult{}, fmt.Errorf("Die Chats sind nicht erreichbar: %v", err)
	}
	out := eraseUserResult{}
	waiting := 0
	runs := e.loadRuns()
	for _, s := range chats {
		got, err := e.deleteChat(s.ID, chatDeleteHow{Work: true, Results: load.Results}, runs)
		if err != nil {
			if why := e.chatBusy(s.ID, nil, runs); why != "" {
				waiting++
				continue
			}
			out.Problems = append(out.Problems, truncate(err.Error(), 160))
			continue
		}
		out.Chats++
		out.Work += got.Work
		out.Results += got.Results
	}
	if waiting > 0 {
		return jobResult{Detail: fmt.Sprintf("%d Chats arbeiten noch, %d gelöscht", waiting, out.Chats)}, nil
	}
	if exists(e.binDir()) {
		if err := os.RemoveAll(e.binDir()); err != nil {
			out.Problems = append(out.Problems, "Papierkorb blieb teilweise erhalten")
		}
		out.Bin = true
	}
	// also the »Sicherheit« of chats deleted past Brain (sicherheit.go)
	for _, p := range []string{e.chatFilesDir(), filepath.Join(e.configDir(), "llm-wiki-chats"), e.secDir(), e.belDir()} {
		_ = os.RemoveAll(p)
	}
	for _, f := range []string{e.keptFile(), filepath.Join(e.configDir(), "nutzer.key")} {
		_ = os.Remove(f)
	}
	e.say("Person gelöscht (Auftrag des Routers): %d Chats, %d Arbeitsdateien, %d Ergebnisse", out.Chats, out.Work, out.Results)
	return jobResult{
		Done: true, Result: out, Detail: fmt.Sprintf("%d Chats gelöscht", out.Chats),
		Outcome: &jobOutcome{Kind: "cleanup", Title: "Daten gelöscht",
			Message: "Ihre Verwaltung hat Ihre Chats und Arbeitsdateien auf diesem Gerät gelöscht."},
	}, nil
}
