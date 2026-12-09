package main

// »Cloud« for one translation (phase 1): the text goes to a cloud model of the router only through
// the PII protection every chat has – the same service, the same review in the window (ui/pii.js
// with ui/pii-core.js, nothing of it copied), the same placeholders. What the review lets through
// is masked, the model is told to copy placeholders unchanged, the answer must carry exactly the
// placeholders that went out, and then the real values are put back. »Lokal« (the default) sends
// nothing to the PII service: the text stays on the device or the company's own server.
//
// Speech is always turned into text locally (a recording cannot be reviewed); only the
// translation of its transcript may go to the cloud, through the same review.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The acceptance cases of »Übersetzungen« (abnahme/uebersetzungen) proves what left the device: while the file
// »qa-protokoll« lies in ~/.brain-setup/uebersetzungen/, each cloud call of a job is written to
// qa/<job>.jsonl – only the masked text that was sent and the cloud's answer, both with
// placeholders, never the real values. »platzhalter-verlieren« in the file makes the answer lose
// a placeholder, to show that the job then fails. Without the file nothing is written.
func (e *env) uQAMode() (bool, string) {
	data, err := os.ReadFile(filepath.Join(e.uDir(), "qa-protokoll"))
	if err != nil {
		return false, ""
	}
	return true, strings.TrimSpace(string(data))
}

func (e *env) uQAAnswer(g *uGuard, model, sent, answer string) string {
	on, mode := e.uQAMode()
	if !on {
		return answer
	}
	if mode == "platzhalter-verlieren" {
		if t := uToken.FindString(answer); t != "" {
			answer = strings.Replace(answer, t, "", 1)
		}
	}
	dir := filepath.Join(e.uDir(), "qa")
	if os.MkdirAll(dir, 0o700) == nil {
		line, _ := json.Marshal(map[string]string{"model": model, "sent": sent, "answer": answer})
		if f, err := os.OpenFile(filepath.Join(dir, strings.TrimPrefix(g.session, "uebersetzung-")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			f.Write(append(line, '\n'))
			f.Close()
		}
	}
	return answer
}

var uToken = regexp.MustCompile(`\[\[([A-Z][A-Z_]*?)_(\d+)(?:v(\d+))?\]\]`)

// uCloudNote: what a cloud model is told about placeholders (as PII_MODEL_NOTE in src/core.js, for a translation).
const uCloudNote = " Manche Werte sind durch Platzhalter wie [[PERSON_1]] oder [[EMAIL_ADDRESS_2v2]] ersetzt." +
	" Übernimm jeden Platzhalter genau so, Zeichen für Zeichen, an die passende Stelle der Übersetzung;" +
	" übersetze, ändere, erkläre oder erfinde keine Platzhalter."

// uGuard: the PII protection of one cloud job; its session is that of the job.
type uGuard struct {
	opts    piiOptions
	session string
	notify  func(reviewNotice) // a review is waiting: the window shows the dialog
	auto    bool               // »Automatisch schützen« (the setting of Übersetzungen): nobody is asked
	client  *http.Client
	trace   *uTrace
}

func (e *env) uNewGuard(jobID string, notify func(reviewNotice)) (*uGuard, error) {
	o := e.piiOptions()
	if o.Off || o.URL == "" || o.Key == "" {
		return nil, fmt.Errorf("Cloud-Modelle gibt es hier nur mit PII-Schutz – er ist auf diesem Gerät nicht eingerichtet. Bitte lokal übersetzen.")
	}
	return &uGuard{opts: o, session: "uebersetzung-" + jobID, notify: notify, client: &http.Client{Timeout: 60 * time.Second}, trace: e.ueTrace}, nil
}

func (g *uGuard) call(method, path string, body any, out any) error {
	data, _ := json.Marshal(body)
	req, err := http.NewRequest(method, g.opts.URL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.opts.Key)
	req.Header.Set("Content-Type", "application/json")
	if id := g.trace.header(); id != "" {
		req.Header.Set("X-Request-Id", id)
	}
	start := time.Now()
	res, err := g.client.Do(req)
	if err != nil {
		g.trace.add(uDiag{At: start, Kind: "pii", What: method + " " + uPIIPath(path), Error: err.Error(), Ms: uSince(start)})
		return fmt.Errorf("Der PII-Dienst ist gerade nicht erreichbar; es wurde nichts an die Cloud gesendet.")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	// Of an error only the service's code, never its text: it may quote what was checked.
	d := uDiag{At: start, Kind: "pii", What: method + " " + uPIIPath(path), Status: res.StatusCode, Ms: uSince(start)}
	if res.StatusCode >= 300 {
		var m struct {
			Error  any `json:"error"`
			Detail any `json:"detail"`
		}
		if json.Unmarshal(raw, &m) == nil {
			if s, ok := m.Error.(string); ok && len(s) < 80 {
				d.Error = s
			}
		}
	}
	g.trace.add(d)
	if res.StatusCode >= 300 {
		return fmt.Errorf("Der PII-Dienst hat die Prüfung abgelehnt (%d); es wurde nichts an die Cloud gesendet.", res.StatusCode)
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return fmt.Errorf("Unerwartete Antwort des PII-Dienstes; es wurde nichts an die Cloud gesendet.")
	}
	return nil
}

type uAnonymized struct {
	Texts  []string `json:"texts"`
	Review *struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	} `json:"review"`
	Confidential []struct {
		Marker string `json:"marker"`
		Source string `json:"source"`
	} `json:"confidential"`
}

// mask: the texts as they may go to the cloud. New findings are put to the user first (unless the
// plugin is set to decide alone); the job waits for the decision.
func (g *uGuard) mask(texts []string, source string) ([]string, error) {
	items := make([]map[string]string, len(texts))
	for i, t := range texts {
		items[i] = map[string]string{"text": t, "mode": "full", "source": source}
	}
	var res uAnonymized
	body := map[string]any{"session_id": g.session, "items": items, "interactive": g.opts.AutoReview && !g.auto, "confidential": true,
		"auto": g.auto}
	if err := g.call("POST", "/v1/anonymize", body, &res); err != nil {
		return nil, err
	}
	if len(res.Confidential) > 0 {
		return nil, fmt.Errorf("Streng vertraulich („%s“): nicht an die Cloud gesendet. Bitte lokal übersetzen.", res.Confidential[0].Marker)
	}
	if res.Review != nil && res.Review.ID != "" {
		if g.notify != nil {
			g.notify(reviewNotice{SessionID: g.session, ReviewID: res.Review.ID, Count: res.Review.Count})
		}
		for {
			var w struct {
				Status string `json:"status"`
			}
			if err := g.call("POST", "/v1/review/"+res.Review.ID+"/wait?timeout=25", map[string]any{}, &w); err != nil {
				return nil, err
			}
			if w.Status != "waiting" {
				break
			}
		}
		body["interactive"] = false
		res = uAnonymized{}
		if err := g.call("POST", "/v1/anonymize", body, &res); err != nil {
			return nil, err
		}
	}
	if len(res.Texts) != len(texts) {
		return nil, fmt.Errorf("Unerwartete Antwort des PII-Dienstes; es wurde nichts an die Cloud gesendet.")
	}
	return res.Texts, nil
}

func uTokensIn(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range uToken.FindAllString(text, -1) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// restore: the real values back into a translation. Every placeholder that went out has to come
// back, and no other: a lost or invented one would put a wrong or no value into the result.
func (g *uGuard) restore(sent, answer string) (string, error) {
	want, got := uTokensIn(sent), uTokensIn(answer)
	if strings.Join(want, ",") != strings.Join(got, ",") {
		return "", fmt.Errorf("Das Cloud-Modell hat geschützte Werte nicht unverändert übernommen; die Übersetzung wurde verworfen. Bitte noch einmal oder lokal übersetzen.")
	}
	if len(want) == 0 {
		return answer, nil
	}
	var res struct {
		Tokens map[string]string `json:"tokens"`
	}
	if err := g.call("POST", "/v1/sessions/"+g.session+"/tokens", map[string]any{"tokens": want}, &res); err != nil {
		return "", err
	}
	var missing bool
	out := uToken.ReplaceAllStringFunc(answer, func(t string) string {
		if v, ok := res.Tokens[t]; ok {
			return v
		}
		missing = true
		return t
	})
	if missing {
		return "", fmt.Errorf("Geschützte Werte ließen sich nicht zurücksetzen; die Übersetzung wurde verworfen.")
	}
	return out, nil
}

// uCloudModel: the chosen cloud model, else the first cloud language model of the router.
func (e *env) uCloudModel(set uSettings) (uModel, error) {
	list, err := e.uModelList(false)
	if err != nil {
		return uModel{}, err
	}
	for _, m := range list {
		if !m.Local && m.language() && (set.CloudModel == "" && !m.hidden || m.ID == set.CloudModel) {
			return m, nil
		}
	}
	if set.CloudModel != "" && set.CloudModel != "-" {
		return uModel{}, fmt.Errorf("Das gewählte Cloud-Modell „%s“ ist nicht verfügbar.", set.CloudModel)
	}
	return uModel{}, fmt.Errorf("Es ist kein Cloud-Modell verfügbar.")
}

// uCloudTranslate: one text through the protection to the cloud model and back.
func (e *env) uCloudTranslate(m uModel, o uOpts, text string) (string, error) {
	masked, err := o.guard.mask([]string{text}, "Übersetzung")
	if err != nil {
		return "", err
	}
	inner := o
	inner.guard, inner.masked = nil, true
	out, err := e.uTranslateText(m, inner, masked[0])
	if err != nil {
		return "", err
	}
	out = e.uQAAnswer(o.guard, m.ID, masked[0], out)
	return o.guard.restore(masked[0], out)
}

// uDocumentCloud: all pieces of a document are masked in one go (one review for the whole
// document), translated piece by piece and checked, then written back with the real values.
func (e *env) uDocumentCloud(j *uJob, o uOpts, work string, parts int, progress func(string)) error {
	var all [][]uPiece
	var texts []string
	for n := 1; n <= parts; n++ {
		data, err := os.ReadFile(filepath.Join(work, fmt.Sprintf("teil-%d.json", n)))
		if err != nil {
			return err
		}
		var pieces []uPiece
		if err := json.Unmarshal(data, &pieces); err != nil {
			return err
		}
		all = append(all, pieces)
		for _, p := range pieces {
			texts = append(texts, p.Text)
		}
	}
	progress("Wird auf geschützte Daten geprüft")
	masked, err := o.guard.mask(texts, filepath.Base(j.File))
	if err != nil {
		return err
	}
	m, err := e.uCloudModel(e.uResolve(e.uLoadSettings()))
	if err != nil {
		return err
	}
	j.Model = m.ID
	inner := o
	inner.guard, inner.masked = nil, true
	// the pieces go out uParallel at a time (the masking above was one call for all of them)
	results := make([]string, len(texts))
	var mu sync.Mutex
	var firstErr error
	doneN := 0
	next := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < uParallel; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range next {
				mu.Lock()
				stop := firstErr != nil
				mu.Unlock()
				if stop || uCancelled(j.ID) {
					continue
				}
				out, err := e.uTranslateText(m, inner, masked[k])
				if err == nil {
					out = e.uQAAnswer(o.guard, m.ID, masked[k], out)
					out, err = o.guard.restore(masked[k], out)
				}
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
				}
				results[k] = out
				doneN++
				progress(fmt.Sprintf("Wird übersetzt (%d von %d)", doneN, len(texts)))
				mu.Unlock()
			}
		}()
	}
	for k := range texts {
		next <- k
	}
	close(next)
	wg.Wait()
	if uCancelled(j.ID) {
		return errCancelled
	}
	if firstErr != nil {
		return firstErr
	}
	k := 0
	for n, pieces := range all {
		done := map[string]string{}
		for _, piece := range pieces {
			done[piece.ID] = results[k]
			k++
		}
		data, _ := json.Marshal(done)
		if err := os.WriteFile(filepath.Join(work, fmt.Sprintf("uebersetzt-%d.json", n+1)), data, 0o600); err != nil {
			return err
		}
	}
	progress("Dokument wird geschrieben")
	out := uOutputName(j.File, j.To)
	if _, err := e.uScriptRun(5*time.Minute, "apply", j.File, work, out); err != nil {
		return err
	}
	j.Output = out
	return nil
}

// uPIIPath: the path of a PII call without the session's id or a query.
func uPIIPath(path string) string {
	path, _, _ = strings.Cut(path, "?")
	return regexp.MustCompile(`/(sessions|review)/[^/]+`).ReplaceAllString(path, "/$1/…")
}
