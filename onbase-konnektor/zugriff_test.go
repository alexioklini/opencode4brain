package main

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tables for rights, with invented groups.
func rightsDB() *fakeDB {
	db := bankDB()
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		in := func(n string) bool { return strings.Contains(q, "IN ("+n) || strings.Contains(q, ", "+n) }
		switch {
		case strings.Contains(q, "FROM hsi.usergroup g"):
			return []string{"n", "g"}, [][]any{{int64(1), "gruppe_kredit  "}, {int64(2), "gruppe_wertpapier"}, {int64(3), "gruppe_geheim"}, {int64(4), "gruppe_eigene"}, {int64(5), "gruppe_unklar"}}
		case strings.Contains(q, "FROM hsi.usergroupseckeys"):
			return []string{"g", "k", "v", "f"}, [][]any{{int64(3), int64(780), "Team O'Neill  ", int64(1)}, {int64(4), int64(780), "Team A", int64(0)}, {int64(4), int64(780), "Team B", int64(0)}, {int64(5), int64(780), "X", int64(2)}}
		case strings.Contains(q, "FROM hsi.usergroupconfig"):
			var r [][]any
			if in("1") {
				r = append(r, []any{int64(185)}, []any{int64(186)})
			}
			if in("2") {
				r = append(r, []any{int64(198)})
			}
			if in("3") || in("4") {
				r = append(r, []any{int64(186)})
			}
			return []string{"n"}, r
		case strings.Contains(q, "FROM hsi.userglc"):
			return []string{"n"}, [][]any{{int64(101)}}
		case strings.Contains(q, "RTRIM(t.itemtypename) FROM hsi.doctype t"):
			return []string{"n", "t"}, [][]any{{int64(185), "AB - Vertrag"}, {int64(198), "Korrespondenz"}, {int64(199), "AB - Zusage [neu]"}}
		case strings.Contains(q, "RTRIM(l.lifecyclename) FROM hsi.lifecycle l") && !strings.Contains(q, "WHERE"):
			return []string{"n", "l"}, [][]any{{int64(101), "W1 Konto"}, {int64(102), "W2 Kredit"}}
		}
		return was(q, args)
	}
	return db
}

const kreditTeams = `{"Kredit":{"onbase_gruppen":["GRUPPE_Kredit"]},"Wertpapier":{"onbase_gruppen":["gruppe_wertpapier"]},"Namen":{"dokumenttypen":["ab - *","AB - Zusage [neu]"],"workflows":["W1*"]},
 "Geheim":{"onbase_gruppen":["gruppe_geheim","gibtsnicht"]},"Eigene":{"onbase_gruppen":["gruppe_eigene"]},"Beide":{"onbase_gruppen":["gruppe_geheim","gruppe_eigene"],"dokumenttypen":["Korrespondenz"]},"Unklar":{"onbase_gruppen":["gruppe_unklar"]},"Leitung":{"alles":true},"IT":{"alles":true,"freie_abfragen":true}}`

func rightsService(t *testing.T, mode string, teams ...string) (*service, *fakeDB, *bytes.Buffer, client) {
	t.Helper()
	c, err := parseConfig([]byte(`{"sql":{"server":"s","datenbank":"d"},"onbase":{"kunden_keywords":["Kundennummer"],"freie_abfragen":true},"rest":{"aktiv":true},
 "dienst":{"router":"http://router.test"},"zugriff":{"modus":"` + mode + `","teams":` + kreditTeams + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	db, logs := rightsDB(), &bytes.Buffer{}
	s := newService(c, db.open, discard())
	s.log.SetOutput(logs)
	s.id.ask = func(string) (int64, []string, error) { return 7, teams, nil }
	srv := httptest.NewServer(s.handler())
	t.Cleanup(srv.Close)
	h := map[string]string{"Authorization": "Bearer lru-anna"}
	for k, v := range annaHeader {
		h[k] = v
	}
	return s, db, logs, client{t, srv.URL, h}
}

func TestTeamRights(t *testing.T) {
	for _, x := range []struct {
		teams          []string
		types, flows   []int64
		everything, ok bool
	}{
		{[]string{"kredit "}, []int64{185, 186}, []int64{101}, false, true},
		{[]string{"Kredit", "Wertpapier", "Kantine"}, []int64{185, 186, 198}, []int64{101}, false, true},
		{[]string{"Namen"}, []int64{185, 199}, []int64{101}, false, true},
		{[]string{"Kredit", "Leitung"}, nil, nil, true, true},
		{[]string{"Kantine"}, nil, nil, false, false},
		{nil, nil, nil, false, false},
	} {
		s, db, _, _ := rightsService(t, "pruefen", x.teams...)
		may, named, err := s.teamRights(&source{ctx: t.Context(), c: s.cfg, q: fakeConn{db}}, x.teams)
		if err != nil || named != x.ok || may.limited == x.everything || (x.ok && !x.everything && (!slices.Equal(may.doctypes, x.types) || !slices.Equal(may.workflows, x.flows))) {
			t.Errorf("%v: %+v %v %v", x.teams, may, named, err)
		}
	}
}

// Security keywords: equal and not equal, in every table that holds the keyword; what is not understood gives nothing.
func TestSecurityKeywords(t *testing.T) {
	get := func(team string) (rights, error) {
		s, db, _, _ := rightsService(t, "pruefen", team)
		may, _, err := s.teamRights(&source{ctx: t.Context(), c: s.cfg, q: fakeConn{db}, log: s.log}, []string{team})
		return may, err
	}
	may, err := get("Geheim")
	if err != nil || len(may.doctypes) != 0 || !slices.Equal(may.types(), []int64{186}) || !strings.HasPrefix(may.keyed[0].where, "NOT (EXISTS (SELECT 1 FROM hsi.keyrecorddata32 kg WHERE kg.itemnum = %[1]s AND kg.kg780 IN (N'Team O''Neill'))") {
		t.Errorf("%+v %v", may, err)
	}
	if got := may.docs("i.itemtypenum"); !strings.HasPrefix(got, "(1 = 0 OR (i.itemtypenum IN (186) AND NOT (EXISTS (") || !strings.Contains(got, "kg.itemnum = i.itemnum") || strings.Contains(got, "%") {
		t.Error(got)
	}
	if got := may.docsOf("hsi", "w.itemnum"); !strings.Contains(got, "ri.itemtypenum IN (186)") || !strings.Contains(got, "kg.itemnum = ri.itemnum") {
		t.Error(got)
	}
	if may, err = get("Eigene"); err != nil || !strings.HasPrefix(may.keyed[0].where, "(EXISTS (") || !strings.Contains(may.keyed[0].where, "IN (N'Team A', N'Team B')") {
		t.Errorf("%+v %v", may, err)
	}
	// both groups: both restrictions; a type named in the settings is free of them
	if may, err = get("Beide"); err != nil || !slices.Equal(may.doctypes, []int64{198}) || strings.Count(may.keyed[0].where, "Team") != 3 || !strings.Contains(may.keyed[0].where, " AND NOT (") {
		t.Errorf("%+v %v", may, err)
	}
	if may, err = get("Unklar"); err == nil || !may.limited || len(may.types()) != 0 {
		t.Errorf("a flag nobody knows gives rights: %+v %v", may, err)
	}
	// where the values lie is unknown: nothing
	s, db, _, _ := rightsService(t, "pruefen", "Geheim")
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "FROM sys.tables t JOIN sys.columns") {
			return []string{"a", "b"}, nil
		}
		return was(q, args)
	}
	if _, _, err := s.teamRights(&source{ctx: t.Context(), c: s.cfg, q: fakeConn{db}}, []string{"Geheim"}); err == nil {
		t.Error("rights without knowing the tables")
	}
}

func TestTeamRightsHold(t *testing.T) {
	list := map[string]any{"customer": "100001"}
	_, db, logs, anna := rightsService(t, "pruefen", "Wertpapier")
	if text, isErr := anna.tool("onbase_customer_documents", list); isErr {
		t.Error(text)
	}
	if q, _ := db.last(t, "AS file_type,"); !strings.Contains(q, "itemtypenum IN (198)") {
		t.Error("the documents without rights", q)
	}
	if text, isErr := anna.tool("onbase_query", map[string]any{"sql": "SELECT 1 AS a FROM hsi.x"}); !isErr || !strings.Contains(text, "may not query") {
		t.Error(text)
	}
	// the second call within five minutes reads no rights again
	n := len(db.asked)
	anna.tool("onbase_customer_documents", list)
	for _, q := range db.asked[n:] {
		if strings.Contains(q, "usergroupconfig") {
			t.Error("rights read again")
		}
	}
	// no team: nothing, and no word about what there is; not over REST either
	_, db, logs, anna = rightsService(t, "pruefen", "Kantine")
	text, isErr := anna.tool("onbase_customer_documents", list)
	if !isErr || text != noTeam || !strings.Contains(logs.String(), "kein zugeordnetes Team") {
		t.Error(text, logs)
	}
	if body, code, _ := anna.ask("GET", "/onbase/core/document-types", ""); code != 403 || strings.Contains(body, "Vertrag") {
		t.Error(code, body)
	}
	if len(db.asked) != 0 {
		t.Error("asked", db.asked)
	}
	// everything, but free queries only where the settings say so
	for team, free := range map[string]bool{"Leitung": false, "IT": true} {
		_, _, _, anna = rightsService(t, "pruefen", team)
		if text, isErr := anna.tool("onbase_query", map[string]any{"sql": "SELECT 1 AS a FROM hsi.x"}); strings.Contains(text, "may not query") == free {
			t.Error(team, isErr, text)
		}
	}
}

// Rights that cannot be read are no rights.
func TestTeamRightsFailClosed(t *testing.T) {
	s, db, logs, anna := rightsService(t, "pruefen", "Kredit")
	db.fail = sqlError{"Invalid object name 'hsi.usergroupconfig'"}
	text, isErr := anna.tool("onbase_customer_documents", map[string]any{"customer": "100001"})
	if !isErr || text != rightsBroken || !strings.Contains(logs.String(), "Rechte nicht lesbar") {
		t.Error(text, logs)
	}
	if len(s.held.held) != 0 {
		t.Error("a failure is remembered")
	}
	db.fail = nil
	if text, isErr := anna.tool("onbase_customer_documents", map[string]any{"customer": "100001"}); isErr {
		t.Error(text)
	}
	s.id.ask = func(string) (int64, []string, error) { return 0, nil, errors.New("down") }
	s.id.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, code, _ := anna.ask("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != 503 {
		t.Error("router down", code)
	}
}

func TestTeamRightsOnlyLogged(t *testing.T) {
	_, db, logs, anna := rightsService(t, "protokoll", "Kantine")
	if text, isErr := anna.tool("onbase_customer_documents", map[string]any{"customer": "100001"}); isErr {
		t.Error(text)
	}
	if q, _ := db.last(t, "AS file_type,"); strings.Contains(q, "itemtypenum IN (") || !strings.Contains(logs.String(), "hätte keinen Zugriff") {
		t.Error(q, logs)
	}
	_, _, logs, anna = rightsService(t, "protokoll", "Kredit")
	anna.tool("onbase_customer_documents", map[string]any{"customer": "100001"})
	if l := logs.String(); !strings.Contains(l, "router=7") || !strings.Contains(l, "hätte 2 Dokumenttypen und 1 Workflows") || strings.Contains(l, "100001") {
		t.Error(l)
	}
}

func TestTeamSettings(t *testing.T) {
	load := func(z, router string) error {
		_, err := parseConfig([]byte(`{"sql":{"server":"s","datenbank":"d"},"dienst":{"router":"` + router + `"},"zugriff":` + z + `}`))
		return err
	}
	for z, want := range map[string]string{`{"modus":"an"}`: "modus", `{"modus":"pruefen"}`: "niemand", `{"modus":"pruefen","teams":{"A":{"freie_abfragen":true}}}`: "alles",
		`{"modus":"pruefen","teams":{"A":{},"a ":{}}}`: "doppelt", `{"modus":"pruefen","teams":{"A":{"dokumenttypen":[" "]}}}`: "kein Name", `{"modus":"pruefen","teams":{"A":{"gruppen":[]}}}`: "unknown field"} {
		if err := load(z, "http://r"); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(z, err)
		}
	}
	if err := load(`{"modus":"pruefen","teams":{"A":{"alles":true}}}`, ""); err == nil || !strings.Contains(err.Error(), "router") {
		t.Error(err)
	}
	for _, z := range []string{`{}`, `{"modus":"aus","teams":{}}`} {
		if err := load(z, ""); err != nil {
			t.Error(err)
		}
	}
}
