package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeGraph(t *testing.T, handler http.HandlerFunc) (*graph, *memStore) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	store := &memStore{t: token{Access: "alt", Refresh: "r1", Expires: time.Now().Add(-time.Minute)}}
	g := newGraph(Config{GraphTenant: "organizations", GraphClientID: "test-client"}, store)
	g.api, g.login = srv.URL+"/v1.0", srv.URL
	return g, store
}

func TestGraphRefreshesAndFiltersByDate(t *testing.T) {
	var seen []string
	g, store := fakeGraph(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/organizations/oauth2/v2.0/token":
			_ = r.ParseForm()
			if r.Form.Get("refresh_token") != "r1" || r.Form.Get("client_id") != "test-client" || !strings.Contains(r.Form.Get("scope"), "Mail.Read") {
				t.Errorf("token form %v", r.Form)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "neu", "refresh_token": "r2", "expires_in": 3600})
		case r.URL.Path == "/v1.0/me/mailFolders/inbox/messages":
			if r.Header.Get("Authorization") != "Bearer neu" {
				t.Errorf("auth %q", r.Header.Get("Authorization"))
			}
			if f := r.URL.Query().Get("$filter"); !strings.HasPrefix(f, "receivedDateTime ge 2026-11-") {
				t.Errorf("filter %q", f)
			}
			_, _ = io.WriteString(w, `{"value":[
				{"id":"AAMk/1+x=","receivedDateTime":"2026-12-10T08:00:00Z","subject":"Angebot Musterbau","isRead":false,"hasAttachments":true,"bodyPreview":"erfunden","from":{"emailAddress":{"name":"Erika Muster","address":"erika@example.com"}}},
				{"id":"AAMk2","receivedDateTime":"2026-12-09T08:00:00Z","subject":"Anderes","isRead":true,"from":{"emailAddress":{"name":"Max Beispiel","address":"max@example.org"}}}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	list, err := g.SearchMail(MailQuery{Von: "muster", Seit: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), Max: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Von != "Erika Muster <erika@example.com>" || list[0].Anhaenge != 1 || !list[0].Ungelesen {
		t.Fatalf("list %+v", list)
	}
	raw, err := parseGraphID(list[0].ID)
	if err != nil || raw != "AAMk/1+x=" || strings.ContainsAny(list[0].ID, "/+=") {
		t.Fatalf("id %s → %s %v", list[0].ID, raw, err)
	}
	if store.t.Refresh != "r2" || store.saved != 1 {
		t.Fatalf("store %+v", store)
	}
}

func TestGraphNotSignedIn(t *testing.T) {
	g, store := fakeGraph(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	store.t = token{}
	if _, err := g.Folders(); asFailure(err).Kind != "nicht-angemeldet" {
		t.Fatal(err)
	}
}

func TestGraphConsentMissing(t *testing.T) {
	g, _ := fakeGraph(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"AADSTS65001: The user or administrator has not consented."}`)
	})
	_, err := g.Folders()
	if f := asFailure(err); f.Kind != "keine-berechtigung" || !strings.Contains(f.Text, "Administrator") {
		t.Fatal(err)
	}
}

func TestGraphFreeBusyOfOthers(t *testing.T) {
	g, store := fakeGraph(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me/calendarView":
			_, _ = io.WriteString(w, `{"value":[{"id":"e1","subject":"Kreditausschuss","start":{"dateTime":"2026-12-14T09:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-12-14T10:00:00.0000000","timeZone":"UTC"},"showAs":"busy","type":"occurrence","attendees":[{},{}]}]}`)
		case "/v1.0/me/calendar/getSchedule":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["availabilityViewInterval"].(float64) != 30 {
				t.Errorf("body %v", body)
			}
			_, _ = io.WriteString(w, `{"value":[{"scheduleId":"Kollege@Example.com","scheduleItems":[{"status":"busy","start":{"dateTime":"2026-12-14T12:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-12-14T13:00:00.0000000","timeZone":"UTC"}},{"status":"free","start":{"dateTime":"2026-12-14T14:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-12-14T15:00:00.0000000","timeZone":"UTC"}}]}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	store.t = token{Access: "ok", Refresh: "r", Expires: time.Now().Add(time.Hour)}
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	got, err := g.FreeBusy([]string{"kollege@example.com"}, from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(got["ich"]) != 1 || len(got["kollege@example.com"]) != 1 || got["kollege@example.com"][0].Beginn.UTC().Hour() != 12 {
		t.Fatalf("got %+v", got)
	}
}
