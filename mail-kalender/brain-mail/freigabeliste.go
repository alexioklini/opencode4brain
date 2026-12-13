package main

// The central allow-list (»Freigabeliste«): who may get a mail or an invitation straight away,
// without the user approving it in the window first. Kept in the LLM router by its administrator,
// per team and for everyone; the router answers each person with the entries that hold for them
// (docs/plan-mail-schreiben.md, »Schnittstelle des Routers«):
//
//	GET https://<router>/v1/mail/freigabeliste   Authorization: Bearer <llmrouter.key>
//	                                             x-user-token: <nutzer.key>
//	200 {"eintraege": [{"art": "domain", "wert": "firma.at"}, {"art": "adresse", "wert": "a@partner.at", "team": "7"}], "stand": "…"}
//
// The list is asked fresh for every send, with a short time limit, and nothing of it is kept on
// the device: a copy in a file could be changed by a script of the model. Whatever goes wrong –
// no router set up, not reachable, another answer than 200, a list that is too wide – counts as
// an empty list: then everything waits for the user (fail closed).
//
// Only the real router may answer: the model can write llmrouter.url, nutzer.key and the
// environment brain-mail starts with, so none of them may name the router. The permitted origins
// are built into the program (build.mjs: -X main.routerOrigins=… from BRAIN_MAIL_ROUTER);
// llmrouter.url must name one of them, over HTTPS, with the system's normal certificate check,
// and no redirect is followed. A program built without origins never sends directly.

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// routerOrigins: the routers allowed to answer, comma separated (https://host[:port]); set at
// build time like version. Empty in a development build: no list, everything waits.
var routerOrigins = ""

// allowTLS: replaced in tests only, to trust the test server's certificate. nil = the system's.
var allowTLS *tls.Config

type allowEntry struct {
	Art  string `json:"art"`            // domain or adresse
	Wert string `json:"wert"`           // firma.at, *.firma.at (with the domains below it), a@b.at
	Team string `json:"team,omitempty"` // the team whose list holds it; empty: the global list
}

type allowList struct {
	entries []allowEntry
	// reason: why the list is empty when it could not be asked ("" when it was)
	reason string
}

// allowFetch is replaced in tests; the real one asks the router.
var allowFetch = fetchAllowList

const (
	allowTimeout = 6 * time.Second
	// maxPerList: more entries in one list (the global one or one team's) and the whole answer
	// is refused. The router refuses to store more, too.
	maxPerList = 50
)

// pinnedOrigin: the origin of raw when it is HTTPS and one of routerOrigins, else "".
func pinnedOrigin(raw string) string {
	got := httpsOrigin(raw)
	if got == "" {
		return ""
	}
	for _, o := range strings.Split(routerOrigins, ",") {
		if want := httpsOrigin(o); want != "" && want == got {
			return got
		}
	}
	return ""
}

func httpsOrigin(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return ""
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if host == "" {
		return ""
	}
	if port == "" || port == "443" {
		return "https://" + host
	}
	return "https://" + host + ":" + port
}

var errRedirect = errors.New("keine Weiterleitung")

func fetchAllowList(c Config) allowList {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(c.Dir, name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	origin, key, user := pinnedOrigin(read("llmrouter.url")), read("llmrouter.key"), read("nutzer.key")
	if origin == "" || key == "" || user == "" {
		return allowList{reason: "keine-liste"}
	}
	req, err := http.NewRequest("GET", origin+"/v1/mail/freigabeliste", nil)
	if err != nil {
		return allowList{reason: "keine-liste"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("x-user-token", user)
	req.Header.Set("User-Agent", "brain-mail/"+version)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = allowTLS
	client := &http.Client{Timeout: allowTimeout, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}
	res, err := client.Do(req)
	if err != nil {
		return allowList{reason: "nicht-erreichbar"}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return allowList{reason: "nicht-erreichbar"}
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return parseAllowList(data)
}

// freeMail: providers where a domain entry would let in anyone in the world. A single address
// there is fine (art »adresse«).
var freeMail = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "outlook.de": true, "hotmail.com": true,
	"hotmail.de": true, "live.com": true, "live.de": true, "msn.com": true, "yahoo.com": true, "yahoo.de": true,
	"icloud.com": true, "me.com": true, "mac.com": true, "aol.com": true, "gmx.at": true, "gmx.de": true,
	"gmx.net": true, "gmx.com": true, "gmx.ch": true, "web.de": true, "t-online.de": true, "proton.me": true,
	"protonmail.com": true, "mail.com": true, "yandex.com": true, "mail.ru": true, "aon.at": true,
	"chello.at": true, "a1.net": true, "bluewin.ch": true, "freenet.de": true,
}

// tooWide: a domain entry that would cover the public – a public suffix (com, co.at, github.io)
// with or without »*.«, or a free mail provider.
func tooWide(wert string) bool {
	d := strings.TrimPrefix(wert, "*.")
	if suffix, _ := publicsuffix.PublicSuffix(d); suffix == d {
		return true
	}
	return freeMail[d]
}

// parseAllowList: the router's answer. Fail closed: a bare »*« or any other wildcard than a
// leading »*.«, an entry that is too wide, or more than maxPerList entries in one list refuses
// the whole answer – such a list is not what an administrator meant, or not from the router.
// Entries of an unknown kind cover nobody.
func parseAllowList(data []byte) allowList {
	var answer struct {
		Eintraege []allowEntry `json:"eintraege"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return allowList{reason: "nicht-erreichbar"}
	}
	refused := allowList{reason: "ungueltig"}
	var l allowList
	per := map[string]int{}
	for _, e := range answer.Eintraege {
		e.Art, e.Wert, e.Team = strings.ToLower(strings.TrimSpace(e.Art)), strings.ToLower(strings.TrimSpace(e.Wert)), strings.TrimSpace(e.Team)
		if per[e.Team]++; per[e.Team] > maxPerList {
			return refused
		}
		if strings.Contains(strings.TrimPrefix(e.Wert, "*."), "*") || e.Art == "adresse" && strings.Contains(e.Wert, "*") {
			return refused
		}
		if e.Art == "domain" && e.Wert != "" && tooWide(e.Wert) {
			return refused
		}
		switch {
		case e.Art == "adresse" && addressOf(e.Wert) == e.Wert && e.Wert != "":
		case e.Art == "domain" && validDomain(strings.TrimPrefix(e.Wert, "*.")):
		default:
			continue // not understood: covers nobody
		}
		l.entries = append(l.entries, e)
	}
	return l
}

func validDomain(d string) bool {
	if len(d) < 3 || !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return false
	}
	for _, r := range d {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r > 0x7f) {
			return false
		}
	}
	return true
}

// covers: the address is on the list – an entry of the address itself, of its domain, or
// »*.domain« for the domains below it (not the domain itself, which needs its own entry).
func (l allowList) covers(person string) bool {
	addr := addressOf(person)
	at := strings.LastIndex(addr, "@")
	if addr == "" || at < 1 {
		return false
	}
	domain := addr[at+1:]
	for _, e := range l.entries {
		switch e.Art {
		case "adresse":
			if e.Wert == addr {
				return true
			}
		case "domain":
			if sub, ok := strings.CutPrefix(e.Wert, "*."); ok {
				if strings.HasSuffix(domain, "."+sub) {
					return true
				}
			} else if domain == e.Wert {
				return true
			}
		}
	}
	return false
}

// coversAll: every one of people is on the list (and there is at least one).
func (l allowList) coversAll(people []string) bool {
	if len(people) == 0 {
		return false
	}
	for _, p := range people {
		if !l.covers(p) {
			return false
		}
	}
	return true
}
