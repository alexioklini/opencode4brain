package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Invented data only: *.example domains, made-up keys and tokens.

// The vector shared with the router (llm-router tests/test_mail_sign.py): seed 00 01 … 1f.
const (
	vectorPublic    = "A6EHv/POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg="
	vectorToken     = "lru-person-erfunden"
	vectorNutzer    = "0dc63f8bc63f1a2294e43d173484746dfaca20c28a30cb9d19d7410f5c6754c4"
	vectorNonce     = "n0nce-erfunden-0123456789"
	vectorSignature = "y40DLdP/c2AJ1M43o+bwvSe0LkLvDXV0e1SS+4+QXIPL3HDco0YrEtj1712NjIHLFMvWj3qYZ72PL9Sl81KpDg=="
)

var vectorEntries = []allowEntry{{Art: "domain", Wert: "firma.example"}, {Art: "domain", Wert: "*.bank.example"},
	{Art: "adresse", Wert: "partner@kanzlei.example", Team: "7"}}

func seedKey(n byte) ed25519.PrivateKey {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i) + n
	}
	return ed25519.NewKeyFromSeed(seed)
}

func pubOf(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}

func TestSignedListVectorOfTheRouter(t *testing.T) {
	key := seedKey(0)
	if pubOf(key) != vectorPublic || userHash(vectorToken) != vectorNutzer {
		t.Fatalf("public %s, user %s", pubOf(key), userHash(vectorToken))
	}
	msg, ok := signedBytes(vectorNutzer, vectorNonce, 1800000000, 1800000300, vectorEntries)
	want := "brain-mail-freigabeliste v1\nnutzer " + vectorNutzer + "\nnonce " + vectorNonce + "\nausgestellt 1800000000\n" +
		"gueltig_bis 1800000300\ndomain\tfirma.example\t\ndomain\t*.bank.example\t\nadresse\tpartner@kanzlei.example\t7"
	if !ok || string(msg) != want {
		t.Fatalf("%q", msg)
	}
	// Ed25519 is deterministic: Go signs exactly what the router's Python signed
	if got := base64.StdEncoding.EncodeToString(ed25519.Sign(key, msg)); got != vectorSignature {
		t.Fatalf("signature %s", got)
	}
	body, _ := json.Marshal(map[string]any{"eintraege": vectorEntries, "nutzer": vectorNutzer, "nonce": vectorNonce,
		"ausgestellt": 1800000000, "gueltig_bis": 1800000300, "signatur": vectorSignature, "stand": nil, "schluessel": "5647 5AA7 5463 474C"})
	pub, _ := base64.StdEncoding.DecodeString(vectorPublic)
	entries, why := verifyAnswer(body, []ed25519.PublicKey{pub}, vectorNonce, vectorToken, time.Unix(1800000100, 0))
	if why != "" || len(entries) != 3 || entries[2].Team != "7" {
		t.Fatalf("%q %+v", why, entries)
	}
	if _, ok := signedBytes("x", "y", 1, 2, []allowEntry{{Art: "domain", Wert: "a\tb.example"}}); ok {
		t.Fatal("a tab in a value")
	}
}

// fakeRouter: answers like the router – signed with key for the nonce and the user token of the
// request, at the device's time; change alters the answer before it is sent (forging, replaying …).
type fakeRouter struct {
	srv    *httptest.Server
	mu     sync.Mutex
	key    ed25519.PrivateKey
	list   []allowEntry
	change func(a map[string]any)
	seen   []*http.Request
}

func newFakeRouter(t *testing.T, key ed25519.PrivateKey, list []allowEntry) *fakeRouter {
	t.Helper()
	f := &fakeRouter{key: key, list: list}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.seen = append(f.seen, r)
		if r.URL.Path != "/v1/mail/freigabeliste" {
			w.WriteHeader(404)
			return
		}
		f.answer(w, r.URL.Query().Get("nonce"), r.Header.Get("x-user-token"), now().Unix())
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRouter) signed(nonce, token string, issued int64) map[string]any {
	nutzer := userHash(token)
	msg, _ := signedBytes(nutzer, nonce, issued, issued+maxLifetime, f.list)
	entries := f.list
	if entries == nil {
		entries = []allowEntry{}
	}
	return map[string]any{"eintraege": entries, "nutzer": nutzer, "nonce": nonce, "ausgestellt": issued,
		"gueltig_bis": issued + maxLifetime, "signatur": base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, msg))}
}

func (f *fakeRouter) answer(w http.ResponseWriter, nonce, token string, issued int64) {
	a := f.signed(nonce, token, issued)
	if f.change != nil {
		f.change(a)
	}
	json.NewEncoder(w).Encode(a)
}

func keyFolder(t *testing.T, url string) Config {
	t.Helper()
	dir := t.TempDir()
	for name, value := range map[string]string{"llmrouter.url": url, "llmrouter.key": "geraet-erfunden", "nutzer.key": vectorToken} {
		if value != "" {
			os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0o600)
		}
	}
	return Config{Dir: dir}
}

func withKeys(t *testing.T, keys string) {
	t.Helper()
	old := listKeys
	listKeys = keys
	t.Cleanup(func() { listKeys = old })
}

var listed = []allowEntry{{Art: "domain", Wert: "firma.example"}, {Art: "adresse", Wert: "max@partner.example", Team: "7"}}

func TestSignedListOverPlainHTTP(t *testing.T) {
	key := seedKey(0)
	f := newFakeRouter(t, key, listed)
	withKeys(t, pubOf(key))
	if l := fetchAllowList(Config{Dir: t.TempDir()}); l.reason != "keine-liste" {
		t.Fatalf("without a router: %+v", l)
	}
	l := fetchAllowList(keyFolder(t, f.srv.URL+"/v1")) // http://127.0.0.1:… as on the LAN
	if l.reason != "" || !l.covers("a@firma.example") || !l.covers("max@partner.example") {
		t.Fatalf("%+v", l)
	}
	r := f.seen[0]
	if r.Header.Get("Authorization") != "Bearer geraet-erfunden" || r.Header.Get("x-user-token") != vectorToken || len(r.URL.Query().Get("nonce")) != 32 {
		t.Fatalf("request: %v %v", r.Header, r.URL)
	}
	// every request a new nonce; without /v1 and with a slash the same router
	fetchAllowList(keyFolder(t, f.srv.URL+"/"))
	if len(f.seen) != 2 || f.seen[1].URL.Query().Get("nonce") == r.URL.Query().Get("nonce") || f.seen[1].URL.Path != "/v1/mail/freigabeliste" {
		t.Fatal("nonce or path")
	}
	f.srv.Close()
	if l := fetchAllowList(keyFolder(t, f.srv.URL+"/v1")); l.reason != "nicht-erreichbar" || l.covers("a@firma.example") {
		t.Fatalf("unreachable: %+v", l)
	}
}

func TestSignedListWithoutBuiltInKeysNeverAsks(t *testing.T) {
	f := newFakeRouter(t, seedKey(0), listed)
	for _, keys := range []string{"", "kein-schluessel", base64.StdEncoding.EncodeToString([]byte("zu kurz"))} {
		withKeys(t, keys)
		if l := fetchAllowList(keyFolder(t, f.srv.URL+"/v1")); l.reason != "keine-liste" {
			t.Fatalf("%q: %+v", keys, l)
		}
	}
	if len(f.seen) != 0 {
		t.Fatal("asked without keys")
	}
	for _, raw := range []string{"ftp://router.example/v1", "https://user:pw@router.example/v1", "", "nonsense"} {
		if routerBase(raw) != "" {
			t.Fatalf("base of %q", raw)
		}
	}
}

func TestSignedListRefused(t *testing.T) {
	key, other := seedKey(0), seedKey(100)
	withKeys(t, pubOf(key))
	var captured map[string]any
	cases := map[string]func(f *fakeRouter){
		"forged signature": func(f *fakeRouter) {
			f.change = func(a map[string]any) { a["signatur"] = base64.StdEncoding.EncodeToString(make([]byte, 64)) }
		},
		"no signature": func(f *fakeRouter) { f.change = func(a map[string]any) { delete(a, "signatur") } },
		"another key":  func(f *fakeRouter) { f.key = other },
		"tampered entry": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				a["eintraege"] = []allowEntry{{Art: "domain", Wert: "other.example"}, listed[1]}
			}
		},
		"added entry": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				a["eintraege"] = append(append([]allowEntry{}, listed...), allowEntry{Art: "domain", Wert: "other.example"})
			}
		},
		"another user's list": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				b := f.signed(a["nonce"].(string), "lru-jemand-anderes", a["ausgestellt"].(int64))
				for k, v := range b {
					a[k] = v
				}
			}
		},
		"replayed answer (old nonce)": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				for k, v := range captured {
					a[k] = v
				}
			}
		},
		"expired": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				b := f.signed(a["nonce"].(string), vectorToken, now().Unix()-maxLifetime-clockSkew-1)
				for k, v := range b {
					a[k] = v
				}
			}
		},
		"from the future": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				b := f.signed(a["nonce"].(string), vectorToken, now().Unix()+clockSkew+5)
				for k, v := range b {
					a[k] = v
				}
			}
		},
		"lives longer than five minutes": func(f *fakeRouter) {
			f.change = func(a map[string]any) {
				issued := now().Unix()
				msg, _ := signedBytes(userHash(vectorToken), a["nonce"].(string), issued, issued+maxLifetime+1, listed)
				a["gueltig_bis"] = issued + maxLifetime + 1
				a["signatur"] = base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, msg))
			}
		},
		"too wide, signed right": func(f *fakeRouter) { f.list = []allowEntry{{Art: "domain", Wert: "*.com"}} },
	}
	// an answer of an earlier request, signed right but for its own nonce
	f0 := newFakeRouter(t, key, listed)
	captured = f0.signed("e1ne-alte-nonce-0123456789abcdef", vectorToken, now().Unix())
	for name, set := range cases {
		f := newFakeRouter(t, key, listed)
		set(f)
		l := fetchAllowList(keyFolder(t, f.srv.URL+"/v1"))
		if l.reason != "ungueltig" || l.covers("a@firma.example") || l.covers("x@other.example") {
			t.Fatalf("%s: %+v", name, l)
		}
	}
	// the same router without a change: fine (the cases above fail for their change only)
	if l := fetchAllowList(keyFolder(t, newFakeRouter(t, key, listed).srv.URL+"/v1")); l.reason != "" {
		t.Fatalf("unchanged: %+v", l)
	}
}

func TestSignedListClockSkew(t *testing.T) {
	key := seedKey(0)
	withKeys(t, pubOf(key))
	for _, off := range []int64{-clockSkew + 1, clockSkew - 1, -maxLifetime - clockSkew + 1} {
		f := newFakeRouter(t, key, listed)
		f.change = func(a map[string]any) {
			for k, v := range f.signed(a["nonce"].(string), vectorToken, now().Unix()+off) {
				a[k] = v
			}
		}
		if l := fetchAllowList(keyFolder(t, f.srv.URL+"/v1")); l.reason != "" {
			t.Fatalf("offset %d: %+v", off, l)
		}
	}
}

func TestSignedListKeyRotation(t *testing.T) {
	oldKey, newKey, third := seedKey(0), seedKey(1), seedKey(2)
	withKeys(t, pubOf(newKey)+","+pubOf(oldKey)+","+pubOf(third))
	for name, k := range map[string]ed25519.PrivateKey{"new": newKey, "old": oldKey} {
		if l := fetchAllowList(keyFolder(t, newFakeRouter(t, k, listed).srv.URL+"/v1")); l.reason != "" {
			t.Fatalf("%s key: %+v", name, l)
		}
	}
	// only two keys count: a third one listed is ignored
	if l := fetchAllowList(keyFolder(t, newFakeRouter(t, third, listed).srv.URL+"/v1")); l.reason != "ungueltig" {
		t.Fatalf("third key: %+v", l)
	}
	// after the change only the new one
	withKeys(t, pubOf(newKey))
	if l := fetchAllowList(keyFolder(t, newFakeRouter(t, oldKey, listed).srv.URL+"/v1")); l.reason != "ungueltig" {
		t.Fatalf("old key after rotation: %+v", l)
	}
	if n := len(publicKeys()); n != 1 {
		t.Fatal(n)
	}
}

func TestSignedListFollowsNoRedirect(t *testing.T) {
	key := seedKey(0)
	withKeys(t, pubOf(key))
	target := newFakeRouter(t, key, listed) // even one that signs right
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.srv.URL+r.URL.RequestURI(), http.StatusFound)
	}))
	defer srv.Close()
	if l := fetchAllowList(keyFolder(t, srv.URL+"/v1")); l.reason != "nicht-erreichbar" {
		t.Fatalf("redirect: %+v", l)
	}
	if len(target.seen) != 0 {
		t.Fatal("followed")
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
