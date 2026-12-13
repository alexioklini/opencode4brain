package main

// The central allow-list (»Freigabeliste«): who may get a mail or an invitation straight away,
// without the user approving it in the window first. Kept in the LLM router by its administrator,
// per team and for everyone; the router answers each person with the entries that hold for them
// (docs/plan-mail-schreiben.md §4):
//
//	GET <llmrouter.url>/mail/freigabeliste?nonce=<32 hex>   Authorization: Bearer <llmrouter.key>
//	                                                        x-user-token: <nutzer.key>
//	200 {"eintraege": [{"art": "domain", "wert": "firma.at"}, {"art": "adresse", "wert": "a@partner.at", "team": "7"}],
//	     "nutzer": "<sha256 hex of nutzer.key>", "nonce": "…", "ausgestellt": 1800000000, "gueltig_bis": 1800000300,
//	     "signatur": "<base64 Ed25519>"}
//
// The model can write llmrouter.url, the keys beside it and the environment brain-mail starts
// with, so brain-mail believes no answer for where it came from, only for its signature: the
// router signs it with a key that never leaves the router (router/mail_sign.py), brain-mail
// verifies it against the public keys built into the program (build.mjs: -X main.listKeys=…
// from BRAIN_MAIL_LISTE_SCHLUESSEL, at most two for a change of key). The answer is bound to this
// request (nonce), this person (hash of nutzer.key) and five minutes. LAN (http) and tunnel (https)
// work the same; no redirect is followed. A program built without keys never sends directly.
//
// The list is asked fresh for every send and nothing of it is kept on the device. Whatever goes
// wrong – no router, not reachable, not signed right, too wide – counts as no list: then
// everything waits for the user (fail closed).

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// listKeys: the routers' public keys (base64 of 32 bytes), comma separated, at most two; set at
// build time like version. Empty in a development build: no list, everything waits.
var listKeys = ""

// allowTLS: replaced in tests only. nil = the system's certificate check.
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
	// maxLifetime: an answer may hold at most five minutes; clockSkew: what the device's clock may
	// be off from the router's.
	maxLifetime = 300
	clockSkew   = 60
	listHeader  = "brain-mail-freigabeliste v1"
)

// publicKeys: the built-in keys, the first two that are valid.
func publicKeys() []ed25519.PublicKey {
	var out []ed25519.PublicKey
	for _, k := range strings.Split(listKeys, ",") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(k))
		if err == nil && len(raw) == ed25519.PublicKeySize {
			out = append(out, ed25519.PublicKey(raw))
		}
		if len(out) == 2 {
			break
		}
	}
	return out
}

// routerBase: <llmrouter.url> with /v1, over http or https, without user info; "" otherwise.
func routerBase(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Opaque != "" {
		return ""
	}
	base := strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base
}

var errRedirect = errors.New("keine Weiterleitung")

func userHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// signedBytes: what the router signs (router/mail_sign.py canonical) – the entries exactly as
// they came, in their order. false when a value holds a tab or a line break.
func signedBytes(nutzer, nonce string, issued, expires int64, entries []allowEntry) ([]byte, bool) {
	lines := []string{listHeader, "nutzer " + nutzer, "nonce " + nonce, fmt.Sprintf("ausgestellt %d", issued), fmt.Sprintf("gueltig_bis %d", expires)}
	for _, e := range entries {
		for _, f := range []string{e.Art, e.Wert, e.Team} {
			if strings.ContainsAny(f, "\t\n\r") {
				return nil, false
			}
		}
		lines = append(lines, e.Art+"\t"+e.Wert+"\t"+e.Team)
	}
	return []byte(strings.Join(lines, "\n")), true
}

type signedAnswer struct {
	Eintraege   []allowEntry `json:"eintraege"`
	Nutzer      string       `json:"nutzer"`
	Nonce       string       `json:"nonce"`
	Ausgestellt int64        `json:"ausgestellt"`
	GueltigBis  int64        `json:"gueltig_bis"`
	Signatur    string       `json:"signatur"`
}

// verifyAnswer: the entries of a signed answer when it is signed by one of keys, for this nonce
// and this person, and holds now; else the reason (»ungueltig«, or »nicht-erreichbar« for no JSON).
func verifyAnswer(data []byte, keys []ed25519.PublicKey, nonce, token string, now time.Time) ([]allowEntry, string) {
	var a signedAnswer
	if json.Unmarshal(data, &a) != nil {
		return nil, "nicht-erreichbar"
	}
	sig, err := base64.StdEncoding.DecodeString(a.Signatur)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, "ungueltig"
	}
	msg, ok := signedBytes(a.Nutzer, a.Nonce, a.Ausgestellt, a.GueltigBis, a.Eintraege)
	if !ok {
		return nil, "ungueltig"
	}
	good := false
	for _, k := range keys {
		if ed25519.Verify(k, msg, sig) {
			good = true
			break
		}
	}
	t := now.Unix()
	switch {
	case !good:
		return nil, "ungueltig"
	case a.Nonce != nonce: // an answer of another request (replayed)
		return nil, "ungueltig"
	case a.Nutzer != userHash(token): // another person's list
		return nil, "ungueltig"
	case a.GueltigBis <= a.Ausgestellt || a.GueltigBis-a.Ausgestellt > maxLifetime:
		return nil, "ungueltig"
	case t < a.Ausgestellt-clockSkew || t > a.GueltigBis+clockSkew:
		return nil, "ungueltig"
	}
	return a.Eintraege, ""
}

func newNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func fetchAllowList(c Config) allowList {
	keys := publicKeys()
	if len(keys) == 0 {
		return allowList{reason: "keine-liste"} // built without keys: never directly
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(c.Dir, name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	base, key, user := routerBase(read("llmrouter.url")), read("llmrouter.key"), read("nutzer.key")
	nonce := newNonce()
	if base == "" || key == "" || user == "" || nonce == "" {
		return allowList{reason: "keine-liste"}
	}
	req, err := http.NewRequest("GET", base+"/mail/freigabeliste?nonce="+nonce, nil)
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
	entries, why := verifyAnswer(data, keys, nonce, user, now())
	if why != "" {
		return allowList{reason: why}
	}
	return checkEntries(entries)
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

// parseAllowList: the entries of an answer, unsigned (tests of the width rules). Fail closed: a bare »*« or any other wildcard than a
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
	return checkEntries(answer.Eintraege)
}

// checkEntries: the width rules on the entries of a (verified) answer.
func checkEntries(entries []allowEntry) allowList {
	refused := allowList{reason: "ungueltig"}
	var l allowList
	per := map[string]int{}
	for _, e := range entries {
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
