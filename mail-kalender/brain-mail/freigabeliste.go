package main

// The central allow-list (»Freigabeliste«): who may get a mail or an invitation straight away,
// without the user approving it in the window first. Kept in the LLM router by its administrator,
// per team and for everyone; the router answers each person with the entries that hold for them
// (docs/plan-mail-schreiben.md, »Schnittstelle des Routers«):
//
//	GET <llmrouter.url>/mail/freigabeliste     Authorization: Bearer <llmrouter.key>
//	                                           x-user-token: <nutzer.key>
//	200 {"eintraege": [{"art": "domain", "wert": "firma.at"}, {"art": "adresse", "wert": "a@partner.at"}], "stand": "…"}
//
// The list is asked fresh for every send, with a short time limit, and nothing of it is kept on
// the device: a copy in a file could be changed by a script of the model. Whatever goes wrong –
// no router set up, not reachable, another answer than 200, an entry not understood – counts as an
// empty list: then everything waits for the user (fail closed).
//
// The address and keys come from opencode's configuration folder, never from the environment or
// a flag: the model starts brain-mail and could name a router of its own.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type allowEntry struct {
	Art  string `json:"art"`  // domain or adresse
	Wert string `json:"wert"` // firma.at, *.firma.at (with the domains below it), a@b.at
}

type allowList struct {
	entries []allowEntry
	// reason: why the list is empty when it could not be asked ("" when it was)
	reason string
}

// allowFetch is replaced in tests; the real one asks the router.
var allowFetch = fetchAllowList

const allowTimeout = 6 * time.Second

func fetchAllowList(c Config) allowList {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(c.Dir, name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	base, key, user := strings.TrimRight(read("llmrouter.url"), "/"), read("llmrouter.key"), read("nutzer.key")
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") || key == "" || user == "" {
		return allowList{reason: "keine-liste"}
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	req, err := http.NewRequest("GET", base+"/mail/freigabeliste", nil)
	if err != nil {
		return allowList{reason: "keine-liste"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("x-user-token", user)
	req.Header.Set("User-Agent", "brain-mail/"+version)
	res, err := (&http.Client{Timeout: allowTimeout}).Do(req)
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

func parseAllowList(data []byte) allowList {
	var answer struct {
		Eintraege []allowEntry `json:"eintraege"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return allowList{reason: "nicht-erreichbar"}
	}
	var l allowList
	for _, e := range answer.Eintraege {
		e.Art, e.Wert = strings.ToLower(strings.TrimSpace(e.Art)), strings.ToLower(strings.TrimSpace(e.Wert))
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
