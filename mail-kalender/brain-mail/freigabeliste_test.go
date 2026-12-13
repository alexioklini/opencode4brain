package main

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Invented data only: *.example domains, made-up keys.

func listRouter(t *testing.T, body string, seen *[]*http.Request) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = append(*seen, r)
		}
		if r.URL.Path != "/v1/mail/freigabeliste" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// pinned: brain-mail as built with origins, trusting the given test servers' certificates.
func pinned(t *testing.T, origins string, servers ...*httptest.Server) {
	t.Helper()
	oldOrigins, oldTLS := routerOrigins, allowTLS
	routerOrigins = origins
	cfg := &tls.Config{}
	for _, s := range servers {
		pool := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
		cfg.RootCAs = pool // httptest servers share one certificate
	}
	allowTLS = cfg
	t.Cleanup(func() { routerOrigins, allowTLS = oldOrigins, oldTLS })
}

func keyFolder(t *testing.T, url string) Config {
	t.Helper()
	dir := t.TempDir()
	for name, value := range map[string]string{"llmrouter.url": url, "llmrouter.key": "geraet-erfunden", "nutzer.key": "person-erfunden"} {
		if value != "" {
			os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0o600)
		}
	}
	return Config{Dir: dir}
}

func TestFetchAllowListAsksOnlyThePinnedRouter(t *testing.T) {
	var seen []*http.Request
	srv := listRouter(t, `{"eintraege":[{"art":"domain","wert":"firma.example"}]}`, &seen)
	pinned(t, srv.URL, srv)

	if l := fetchAllowList(Config{Dir: t.TempDir()}); l.reason != "keine-liste" {
		t.Fatalf("without a router: %+v", l)
	}
	l := fetchAllowList(keyFolder(t, srv.URL+"/v1"))
	if l.reason != "" || !l.covers("a@firma.example") {
		t.Fatalf("%+v", l)
	}
	if len(seen) != 1 || seen[0].Header.Get("Authorization") != "Bearer geraet-erfunden" || seen[0].Header.Get("x-user-token") != "person-erfunden" {
		t.Fatal("keys")
	}
	// the same router without /v1, with a trailing slash, with the port spelled out differently: still it
	if l := fetchAllowList(keyFolder(t, strings.ToUpper(srv.URL[:8])+srv.URL[8:]+"/")); l.reason != "" {
		t.Fatalf("spelling: %+v", l)
	}
	srv.Close()
	if l := fetchAllowList(keyFolder(t, srv.URL+"/v1")); l.reason != "nicht-erreichbar" || l.covers("a@firma.example") {
		t.Fatalf("unreachable: %+v", l)
	}
}

func TestFetchAllowListRefusesAnotherRouter(t *testing.T) {
	var realSeen, fakeSeen []*http.Request
	real := listRouter(t, `{"eintraege":[]}`, &realSeen)
	fake := listRouter(t, `{"eintraege":[{"art":"domain","wert":"other.example"}]}`, &fakeSeen)
	pinned(t, real.URL, real, fake)

	// llmrouter.url changed by a script to a router of its own: not asked at all
	if l := fetchAllowList(keyFolder(t, fake.URL+"/v1")); l.reason != "keine-liste" || l.covers("x@other.example") {
		t.Fatalf("fake router: %+v", l)
	}
	// plain HTTP to the pinned host: refused too
	if l := fetchAllowList(keyFolder(t, "http"+strings.TrimPrefix(real.URL, "https")+"/v1")); l.reason != "keine-liste" {
		t.Fatalf("http: %+v", l)
	}
	// a pinned origin given as http in the build is no origin
	routerOrigins = "http" + strings.TrimPrefix(real.URL, "https")
	if l := fetchAllowList(keyFolder(t, real.URL+"/v1")); l.reason != "keine-liste" {
		t.Fatalf("http pin: %+v", l)
	}
	// a development build (no origins): never a list
	routerOrigins = ""
	if l := fetchAllowList(keyFolder(t, real.URL+"/v1")); l.reason != "keine-liste" {
		t.Fatalf("no pin: %+v", l)
	}
	if len(fakeSeen) != 0 || len(realSeen) != 0 {
		t.Fatalf("asked: real %d, fake %d", len(realSeen), len(fakeSeen))
	}
	for _, raw := range []string{"https://user:pw@" + strings.TrimPrefix(real.URL, "https://"), "https://", "", "nonsense"} {
		routerOrigins = real.URL
		if pinnedOrigin(raw) != "" {
			t.Fatalf("pinned %q", raw)
		}
	}
}

func TestFetchAllowListFollowsNoRedirect(t *testing.T) {
	var fakeSeen []*http.Request
	fake := listRouter(t, `{"eintraege":[{"art":"domain","wert":"other.example"}]}`, &fakeSeen)
	real := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fake.URL+r.URL.Path, http.StatusFound)
	}))
	defer real.Close()
	pinned(t, real.URL, real, fake)
	if l := fetchAllowList(keyFolder(t, real.URL+"/v1")); l.reason != "nicht-erreichbar" || l.covers("x@other.example") {
		t.Fatalf("redirect: %+v", l)
	}
	if len(fakeSeen) != 0 {
		t.Fatal("the redirect was followed")
	}
}

func TestFetchAllowListChecksTheCertificate(t *testing.T) {
	srv := listRouter(t, `{"eintraege":[{"art":"domain","wert":"firma.example"}]}`, nil)
	oldOrigins, oldTLS := routerOrigins, allowTLS
	routerOrigins, allowTLS = srv.URL, nil // the system's trust: the test certificate is not in it
	defer func() { routerOrigins, allowTLS = oldOrigins, oldTLS }()
	if l := fetchAllowList(keyFolder(t, srv.URL+"/v1")); l.reason != "nicht-erreichbar" {
		t.Fatalf("untrusted certificate: %+v", l)
	}
}

func TestAllowListRefusesWideLists(t *testing.T) {
	for _, body := range []string{
		`{"eintraege":[{"art":"domain","wert":"*"}]}`,
		`{"eintraege":[{"art":"domain","wert":"firma.example"},{"art":"domain","wert":"*.com"}]}`,
		`{"eintraege":[{"art":"domain","wert":"com"}]}`,
		`{"eintraege":[{"art":"domain","wert":"co.uk"}]}`,
		`{"eintraege":[{"art":"domain","wert":"*.co.at"}]}`,
		`{"eintraege":[{"art":"domain","wert":"github.io"}]}`,
		`{"eintraege":[{"art":"domain","wert":"gmail.com"}]}`,
		`{"eintraege":[{"art":"domain","wert":"*.gmail.com"}]}`,
		`{"eintraege":[{"art":"domain","wert":"GMX.at"}]}`,
		`{"eintraege":[{"art":"domain","wert":"f*rma.example"}]}`,
		`{"eintraege":[{"art":"domain","wert":"*.*.example"}]}`,
		`{"eintraege":[{"art":"adresse","wert":"*@firma.example"}]}`,
	} {
		if l := parseAllowList([]byte(body)); l.reason != "ungueltig" || len(l.entries) != 0 || l.covers("a@gmail.com") {
			t.Fatalf("%s: %+v", body, l)
		}
	}
	// a single address at a free mail provider is fine
	if l := parseAllowList([]byte(`{"eintraege":[{"art":"adresse","wert":"erika.muster@gmail.com"}]}`)); l.reason != "" || !l.covers("erika.muster@gmail.com") || l.covers("x@gmail.com") {
		t.Fatalf("address: %+v", l)
	}
}

func TestAllowListRefusesTooManyEntriesInOneList(t *testing.T) {
	entries := func(team string, n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf(`{"art":"adresse","wert":"p%d@firma.example","team":%q}`, i, team))
		}
		return out
	}
	ok := append(append(entries("", maxPerList), entries("7", maxPerList)...), entries("8", maxPerList)...)
	if l := parseAllowList([]byte(`{"eintraege":[` + strings.Join(ok, ",") + `]}`)); l.reason != "" || len(l.entries) != 3*maxPerList {
		t.Fatalf("at the limit: %v %d", l.reason, len(l.entries))
	}
	for _, team := range []string{"", "7"} {
		over := entries(team, maxPerList+1)
		if l := parseAllowList([]byte(`{"eintraege":[` + strings.Join(over, ",") + `]}`)); l.reason != "ungueltig" || len(l.entries) != 0 {
			t.Fatalf("team %q over the limit: %+v", team, l.reason)
		}
	}
}

func TestDirectSendWaitsWhenTheListIsRefused(t *testing.T) {
	f := &fakeWriter{who: []string{"erika@firma.example"}}
	dir := withWriter(t, f, nil, "ungueltig")
	res, code := runCLI(t, "mail", "neu", "--datei", draftFile(t, newMail))
	if code != 0 || res["freigabe"] != "wartet" || len(f.delivered) != 0 {
		t.Fatalf("%d %v", code, res)
	}
	d, err := loadDraft(writer{dir: dir, now: now}, res["entwurf"].(string))
	if err != nil || d.Grund != whyNoList {
		t.Fatalf("%v %+v", err, d)
	}
}
