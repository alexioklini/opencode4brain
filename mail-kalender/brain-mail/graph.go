package main

// Microsoft Graph: mail and calendar of a Microsoft 365 account straight from Microsoft, without
// Outlook. Needs an app registration in the bank's Entra ID (tenant and client id come from the
// manifest, see config.go) with the delegated permissions User.Read, Mail.Read, Calendars.Read
// and offline_access, granted by an administrator for everyone. The user signs in once in the
// browser (`brain-mail anmelden`); on a device joined to Entra ID the browser usually does that
// without asking (single sign-on). The refresh token stays on the device (token.go).

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const graphScopes = "offline_access User.Read Mail.Read Calendars.Read"

type token struct {
	Access  string    `json:"access_token"`
	Refresh string    `json:"refresh_token"`
	Expires time.Time `json:"expires"`
}

// tokenStore: where the sign-in is kept (Windows: DPAPI of the user; elsewhere a file only the
// user may read). Never in the manifest, the access data or a log.
type tokenStore interface {
	Load() (token, error)
	Save(token) error
	Delete() error
}

type graph struct {
	cfg    Config
	store  tokenStore
	client *http.Client
	api    string // https://graph.microsoft.com/v1.0
	login  string // https://login.microsoftonline.com
	open   func(url string) error
}

func newGraph(c Config, store tokenStore) *graph {
	return &graph{cfg: c, store: store, client: &http.Client{Timeout: 60 * time.Second},
		api: "https://graph.microsoft.com/v1.0", login: "https://login.microsoftonline.com", open: openBrowser}
}

func (g *graph) Name() string { return "graph" }

func (g *graph) endpoint(kind string) string {
	return fmt.Sprintf("%s/%s/oauth2/v2.0/%s", g.login, url.PathEscape(g.cfg.GraphTenant), kind)
}

func (g *graph) tokenRequest(form url.Values) (token, error) {
	form.Set("client_id", g.cfg.GraphClientID)
	resp, err := g.client.PostForm(g.endpoint("token"), form)
	if err != nil {
		return token{}, failWith(err, "nicht-erreichbar", "Microsoft 365 ist nicht erreichbar (Netz oder Proxy).")
	}
	defer resp.Body.Close()
	var body struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		ExpiresIn int    `json:"expires_in"`
		Error     string `json:"error"`
		Desc      string `json:"error_description"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body)
	if body.Error != "" || body.Access == "" {
		return token{Refresh: body.Error}, graphAuthFailure(body.Error, body.Desc)
	}
	return token{Access: body.Access, Refresh: body.Refresh, Expires: time.Now().Add(time.Duration(body.ExpiresIn-60) * time.Second)}, nil
}

// graphAuthFailure: the sign-in errors a user can do something about (AADSTS codes in the description).
func graphAuthFailure(code, desc string) error {
	err := fmt.Errorf("%s: %s", code, firstLine(desc))
	switch {
	case strings.Contains(desc, "AADSTS65001"), strings.Contains(desc, "AADSTS90094"), strings.Contains(desc, "AADSTS90008"):
		return failWith(err, "keine-berechtigung", "Die Freigabe für Mail und Kalender fehlt. Die IT muss sie für Brain Agent erteilen (Administrator-Zustimmung).")
	case strings.Contains(desc, "AADSTS53003"), strings.Contains(desc, "AADSTS50158"):
		return failWith(err, "keine-berechtigung", "Eine Richtlinie der Bank verhindert die Anmeldung von diesem Gerät.")
	case strings.Contains(desc, "AADSTS700016"):
		return failWith(err, "keine-berechtigung", "Brain Agent ist bei Microsoft 365 dieser Bank nicht eingetragen (App-Registrierung fehlt).")
	case code == "invalid_grant":
		return failWith(err, "nicht-angemeldet", "Die Anmeldung ist abgelaufen. Bitte neu anmelden: brain-mail anmelden.")
	case code == "authorization_pending", code == "slow_down":
		return failWith(err, "nicht-angemeldet", "Die Anmeldung ist noch nicht abgeschlossen.")
	}
	return failWith(err, "nicht-angemeldet", "Die Anmeldung bei Microsoft 365 hat nicht geklappt.")
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	s, _, _ = strings.Cut(s, "\r")
	return s
}

// accessToken: the stored one while valid, else a new one from the refresh token.
func (g *graph) accessToken() (string, error) {
	t, err := g.store.Load()
	if err != nil || t.Refresh == "" {
		return "", fail("nicht-angemeldet", "Nicht bei Microsoft 365 angemeldet. Bitte einmal anmelden: brain-mail anmelden.")
	}
	if t.Access != "" && time.Now().Before(t.Expires) {
		return t.Access, nil
	}
	n, err := g.tokenRequest(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}, "scope": {graphScopes}})
	if err != nil {
		return "", err
	}
	if n.Refresh == "" {
		n.Refresh = t.Refresh
	}
	if err := g.store.Save(n); err != nil {
		return "", failWith(err, "fehler", "Die Anmeldung lässt sich nicht speichern.")
	}
	return n.Access, nil
}

// signIn: in the browser with PKCE and a loopback address (single sign-on on an Entra-joined
// device), or with a device code when no browser can be opened. Prints only what the user must do.
func (g *graph) signIn(deviceCode bool, out io.Writer) error {
	var t token
	var err error
	if deviceCode {
		t, err = g.deviceCodeFlow(out)
	} else {
		t, err = g.browserFlow(out)
	}
	if err != nil {
		return err
	}
	if err := g.store.Save(t); err != nil {
		return failWith(err, "fehler", "Die Anmeldung lässt sich nicht speichern.")
	}
	return nil
}

func randomWord(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (g *graph) browserFlow(out io.Writer) (token, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return token{}, failWith(err, "fehler", "Die Anmeldung im Browser lässt sich nicht starten.")
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://localhost:%d/", ln.Addr().(*net.TCPAddr).Port)
	verifier, state := randomWord(48), randomWord(16)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {g.cfg.GraphClientID}, "response_type": {"code"}, "redirect_uri": {redirect},
		"scope": {graphScopes}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"}, "prompt": {"select_account"}}
	link := g.endpoint("authorize") + "?" + q.Encode()
	codes := make(chan url.Values, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><meta charset=utf-8><title>Brain Agent</title><p style='font-family:sans-serif'>Angemeldet. Dieses Fenster kann geschlossen werden.</p>")
		select {
		case codes <- r.URL.Query():
		default:
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	if err := g.open(link); err != nil {
		fmt.Fprintf(out, "Bitte diese Adresse im Browser öffnen:\n%s\n", link)
	}
	select {
	case v := <-codes:
		if v.Get("state") != state {
			return token{}, fail("nicht-angemeldet", "Die Anmeldung wurde abgebrochen.")
		}
		if e := v.Get("error"); e != "" {
			return token{}, graphAuthFailure(e, v.Get("error_description"))
		}
		return g.tokenRequest(url.Values{"grant_type": {"authorization_code"}, "code": {v.Get("code")}, "redirect_uri": {redirect},
			"code_verifier": {verifier}, "scope": {graphScopes}})
	case <-time.After(5 * time.Minute):
		return token{}, fail("nicht-angemeldet", "Die Anmeldung wurde nicht innerhalb von 5 Minuten abgeschlossen.")
	}
}

func (g *graph) deviceCodeFlow(out io.Writer) (token, error) {
	resp, err := g.client.PostForm(g.endpoint("devicecode"), url.Values{"client_id": {g.cfg.GraphClientID}, "scope": {graphScopes}})
	if err != nil {
		return token{}, failWith(err, "nicht-erreichbar", "Microsoft 365 ist nicht erreichbar (Netz oder Proxy).")
	}
	defer resp.Body.Close()
	var dc struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URI        string `json:"verification_uri"`
		Interval   int    `json:"interval"`
		ExpiresIn  int    `json:"expires_in"`
		Error      string `json:"error"`
		Desc       string `json:"error_description"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&dc)
	if dc.DeviceCode == "" {
		return token{}, graphAuthFailure(dc.Error, dc.Desc)
	}
	fmt.Fprintf(out, "Bitte %s öffnen und den Code %s eingeben.\n", dc.URI, dc.UserCode)
	if dc.Interval < 1 {
		dc.Interval = 5
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(time.Duration(dc.Interval) * time.Second)
		t, err := g.tokenRequest(url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {dc.DeviceCode}})
		if err == nil {
			return t, nil
		}
		if t.Refresh != "authorization_pending" && t.Refresh != "slow_down" {
			return token{}, err
		}
	}
	return token{}, fail("nicht-angemeldet", "Der Code ist abgelaufen. Bitte noch einmal anmelden.")
}

func openBrowser(link string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", link).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	}
	return exec.Command("xdg-open", link).Start()
}

// get: a Graph call; v receives the JSON. Prefer headers ask for text bodies and UTC times.
func (g *graph) do(method, path string, body any, v any) error {
	access, err := g.accessToken()
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	target := path
	if !strings.HasPrefix(path, "https://") {
		target = g.api + path
	}
	req, _ := http.NewRequest(method, target, reader)
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Prefer", `outlook.body-content-type="text", outlook.timezone="UTC"`)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return failWith(err, "nicht-erreichbar", "Microsoft 365 ist nicht erreichbar (Netz oder Proxy).")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&e)
		cause := fmt.Errorf("HTTP %d %s", resp.StatusCode, e.Error.Code)
		switch resp.StatusCode {
		case 401:
			return failWith(cause, "nicht-angemeldet", "Die Anmeldung bei Microsoft 365 gilt nicht mehr. Bitte neu anmelden: brain-mail anmelden.")
		case 403:
			return failWith(cause, "keine-berechtigung", "Microsoft 365 erlaubt diesen Zugriff nicht (Freigabe der IT fehlt).")
		case 404:
			return failWith(cause, "nicht-gefunden", "Nicht gefunden – die Mail oder der Ordner ist nicht (mehr) da.")
		case 429, 503, 504:
			return failWith(cause, "nicht-erreichbar", "Microsoft 365 ist gerade überlastet. Bitte gleich noch einmal versuchen.")
		}
		return failWith(cause, "fehler", "Microsoft 365 meldet einen Fehler.")
	}
	if v == nil {
		return nil
	}
	if w, ok := v.(io.Writer); ok {
		_, err = io.Copy(w, io.LimitReader(resp.Body, 200<<20))
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 20<<20)).Decode(v)
}

func (g *graph) Check() (Status, error) {
	st := Status{Quelle: "graph"}
	var me struct {
		ID string `json:"id"`
	}
	if err := g.do("GET", "/me?$select=id", nil, &me); err != nil {
		return st, err
	}
	folders, err := g.Folders()
	if err != nil {
		return st, err
	}
	var cals struct {
		Value []struct{} `json:"value"`
	}
	if err := g.do("GET", "/me/calendars?$select=id&$top=50", nil, &cals); err == nil {
		st.Kalender = len(cals.Value)
	}
	st.Konten, st.Ordner, st.Bereit = 1, len(folders), true
	return st, nil
}

type graphFolder struct {
	ID    string `json:"id"`
	Name  string `json:"displayName"`
	Total int    `json:"totalItemCount"`
}

func (g *graph) Folders() ([]Folder, error) {
	var res struct {
		Value []graphFolder `json:"value"`
	}
	if err := g.do("GET", "/me/mailFolders?$top=100&$select=id,displayName,totalItemCount", nil, &res); err != nil {
		return nil, err
	}
	list := []Folder{}
	for _, f := range res.Value {
		list = append(list, Folder{Name: f.Name, Anzahl: f.Total})
	}
	return list, nil
}

// folderPath: a well-known folder by its German or English name, else one of that display name.
func (g *graph) folderPath(name string) (string, error) {
	known := map[string]string{"": "inbox", "posteingang": "inbox", "inbox": "inbox", "gesendet": "sentitems", "gesendete elemente": "sentitems",
		"sent": "sentitems", "sent items": "sentitems", "entwürfe": "drafts", "drafts": "drafts", "gelöscht": "deleteditems",
		"gelöschte elemente": "deleteditems", "deleted items": "deleteditems", "archiv": "archive", "archive": "archive"}
	if w, ok := known[strings.ToLower(strings.TrimSpace(name))]; ok {
		return "/me/mailFolders/" + w, nil
	}
	var res struct {
		Value []graphFolder `json:"value"`
	}
	filter := url.QueryEscape(fmt.Sprintf("displayName eq '%s'", strings.ReplaceAll(name, "'", "''")))
	if err := g.do("GET", "/me/mailFolders?$top=5&$select=id&includeHiddenFolders=false&$filter="+filter, nil, &res); err != nil {
		return "", err
	}
	if len(res.Value) == 0 {
		return "", fail("nicht-gefunden", "Einen Ordner »%s« gibt es nicht. Die Ordner zeigt »mail ordner«.", name)
	}
	return "/me/mailFolders/" + url.PathEscape(res.Value[0].ID), nil
}

type graphAddress struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

type graphMessage struct {
	ID             string         `json:"id"`
	Received       time.Time      `json:"receivedDateTime"`
	From           *graphAddress  `json:"from"`
	To             []graphAddress `json:"toRecipients"`
	Cc             []graphAddress `json:"ccRecipients"`
	Subject        string         `json:"subject"`
	IsRead         bool           `json:"isRead"`
	HasAttachments bool           `json:"hasAttachments"`
	Preview        string         `json:"bodyPreview"`
	Body           struct {
		Content string `json:"content"`
	} `json:"body"`
}

func (a *graphAddress) text() string {
	if a == nil {
		return ""
	}
	return sender(a.EmailAddress.Name, a.EmailAddress.Address)
}

// graphID: Graph's ids hold "/", "+" and "=", which a shell or a path does not like.
func graphID(id string) string {
	return "g1." + base64.RawURLEncoding.EncodeToString([]byte(id))
}

func parseGraphID(s string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, "g1."))
	if !strings.HasPrefix(s, "g1.") || err != nil || len(raw) == 0 {
		return "", fail("eingabe", "Die Kennung »%s« stammt nicht aus »mail suchen« mit Microsoft 365.", short(s))
	}
	return string(raw), nil
}

// SearchMail: the date range in Graph's filter (newest first), the rest checked here – Graph
// rejects contains() on subject together with an order. At most 500 mails are looked at.
func (g *graph) SearchMail(q MailQuery) ([]MailItem, error) {
	base, err := g.folderPath(q.Ordner)
	if err != nil {
		return nil, err
	}
	filter := "receivedDateTime ge " + q.Seit.UTC().Format(time.RFC3339)
	if !q.Bis.IsZero() {
		filter += " and receivedDateTime lt " + q.Bis.UTC().Format(time.RFC3339)
	}
	if q.Ungelesen {
		filter += " and isRead eq false"
	}
	page := 50
	if q.Von == "" && q.Betreff == "" && q.Text == "" && q.Max < page {
		page = q.Max
	}
	next := fmt.Sprintf("%s/messages?$top=%d&$orderby=receivedDateTime%%20desc&$select=id,receivedDateTime,from,subject,isRead,hasAttachments,bodyPreview&$filter=%s",
		base, page, url.QueryEscape(filter))
	list := []MailItem{}
	for seen := 0; next != "" && len(list) < q.Max && seen < 500; {
		var res struct {
			Value []graphMessage `json:"value"`
			Next  string         `json:"@odata.nextLink"`
		}
		if err := g.do("GET", next, nil, &res); err != nil {
			return nil, err
		}
		for _, m := range res.Value {
			seen++
			item := MailItem{ID: graphID(m.ID), Datum: isoTime(m.Received), Von: m.From.text(), Betreff: m.Subject, Ungelesen: !m.IsRead}
			if m.HasAttachments {
				item.Anhaenge = 1 // Graph tells only whether; `mail lesen` lists them
			}
			probe := item
			probe.Vorschau = m.Preview
			if !q.matches(probe, m.Received) {
				continue
			}
			if q.Vorschau {
				item.Vorschau = oneLine(m.Preview, 200)
			}
			list = append(list, item)
			if len(list) >= q.Max {
				break
			}
		}
		next = res.Next
	}
	return list, nil
}

func (g *graph) ReadMail(id string, maxChars int) (MailMessage, error) {
	raw, err := parseGraphID(id)
	if err != nil {
		return MailMessage{}, err
	}
	var m graphMessage
	if err := g.do("GET", "/me/messages/"+url.PathEscape(raw)+"?$select=id,receivedDateTime,from,toRecipients,ccRecipients,subject,body,hasAttachments", nil, &m); err != nil {
		return MailMessage{}, err
	}
	out := MailMessage{ID: id, Datum: isoTime(m.Received), Von: m.From.text(), Betreff: m.Subject}
	for _, a := range m.To {
		out.An = append(out.An, a.text())
	}
	for _, a := range m.Cc {
		out.Cc = append(out.Cc, a.text())
	}
	body := cleanText(m.Body.Content)
	out.Zeichen = len([]rune(body))
	out.Text, out.Gekuerzt = cut(body, maxChars)
	if m.HasAttachments {
		atts, err := g.attachments(raw)
		if err != nil {
			return out, err
		}
		for i, a := range atts {
			out.Anhaenge = append(out.Anhaenge, Attachment{Nr: i + 1, Name: a.Name, Groesse: a.Size})
		}
	}
	return out, nil
}

type graphAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (g *graph) attachments(raw string) ([]graphAttachment, error) {
	var res struct {
		Value []graphAttachment `json:"value"`
	}
	err := g.do("GET", "/me/messages/"+url.PathEscape(raw)+"/attachments?$select=id,name,size", nil, &res)
	return res.Value, err
}

func (g *graph) SaveAttachment(id string, nr int, dir string) (string, error) {
	raw, err := parseGraphID(id)
	if err != nil {
		return "", err
	}
	atts, err := g.attachments(raw)
	if err != nil {
		return "", err
	}
	if nr > len(atts) {
		return "", fail("nicht-gefunden", "Diese Mail hat %d Anhänge, keinen Nr. %d.", len(atts), nr)
	}
	target := uniquePath(dir, atts[nr-1].Name)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", failWith(err, "fehler", "Der Anhang lässt sich in %s nicht speichern.", filepath.Dir(target))
	}
	err = g.do("GET", "/me/messages/"+url.PathEscape(raw)+"/attachments/"+url.PathEscape(atts[nr-1].ID)+"/$value", nil, f)
	f.Close()
	if err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}

type graphTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

func (t graphTime) time() time.Time {
	v, err := time.Parse("2006-01-02T15:04:05.9999999", t.DateTime)
	if err != nil {
		return time.Time{}
	}
	return v // UTC, as asked for in the Prefer header
}

func (g *graph) Events(from, to time.Time, max int) ([]Event, error) {
	var res struct {
		Value []struct {
			ID       string    `json:"id"`
			Subject  string    `json:"subject"`
			Start    graphTime `json:"start"`
			End      graphTime `json:"end"`
			AllDay   bool      `json:"isAllDay"`
			ShowAs   string    `json:"showAs"`
			Type     string    `json:"type"`
			Location struct {
				DisplayName string `json:"displayName"`
			} `json:"location"`
			Organizer *graphAddress `json:"organizer"`
			Attendees []struct{}    `json:"attendees"`
		} `json:"value"`
	}
	path := fmt.Sprintf("/me/calendarView?startDateTime=%s&endDateTime=%s&$top=%d&$orderby=start/dateTime&$select=id,subject,start,end,isAllDay,showAs,type,location,organizer,attendees",
		url.QueryEscape(from.UTC().Format(time.RFC3339)), url.QueryEscape(to.UTC().Format(time.RFC3339)), max)
	if err := g.do("GET", path, nil, &res); err != nil {
		return nil, err
	}
	list := []Event{}
	for _, e := range res.Value {
		list = append(list, Event{ID: graphID(e.ID), Beginn: isoTime(e.Start.time()), Ende: isoTime(e.End.time()), Ganztags: e.AllDay,
			Betreff: e.Subject, Ort: e.Location.DisplayName, Organisator: e.Organizer.text(), Teilnehmer: len(e.Attendees),
			Status: graphShowAs(e.ShowAs), Serie: e.Type == "occurrence" || e.Type == "exception"})
	}
	return list, nil
}

func graphShowAs(s string) string {
	switch s {
	case "free":
		return "frei"
	case "tentative":
		return "mit Vorbehalt"
	case "oof":
		return "abwesend"
	case "workingElsewhere":
		return "woanders tätig"
	}
	return "beschäftigt"
}

// FreeBusy: own times from the calendar view, the others' from getSchedule (work accounts only).
func (g *graph) FreeBusy(people []string, from, to time.Time) (map[string][]Busy, error) {
	events, err := g.Events(from, to, 200)
	if err != nil {
		return nil, err
	}
	out := map[string][]Busy{"ich": busyOf(events)}
	if len(people) == 0 {
		return out, nil
	}
	req := map[string]any{"schedules": people, "availabilityViewInterval": 30,
		"startTime": graphTime{from.UTC().Format("2006-01-02T15:04:05"), "UTC"},
		"endTime":   graphTime{to.UTC().Format("2006-01-02T15:04:05"), "UTC"}}
	var res struct {
		Value []struct {
			ID    string `json:"scheduleId"`
			Items []struct {
				Status string    `json:"status"`
				Start  graphTime `json:"start"`
				End    graphTime `json:"end"`
			} `json:"scheduleItems"`
			Error *struct{} `json:"error"`
		} `json:"value"`
	}
	if err := g.do("POST", "/me/calendar/getSchedule", req, &res); err != nil {
		return nil, err
	}
	for _, s := range res.Value {
		if s.Error != nil {
			continue
		}
		list := []Busy{}
		for _, it := range s.Items {
			if it.Status == "free" || it.Status == "workingElsewhere" {
				continue
			}
			list = append(list, Busy{it.Start.time().Local(), it.End.time().Local()})
		}
		out[strings.ToLower(s.ID)] = list
	}
	return out, nil
}
