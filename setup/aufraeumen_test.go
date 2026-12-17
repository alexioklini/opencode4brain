package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPeriodsByTheCalendar(t *testing.T) {
	base := time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	for p, want := range map[string]time.Time{
		"30d": base.AddDate(0, 0, 30), "2w": base.AddDate(0, 0, 14), "3m": base.AddDate(0, 3, 0), "1y": base.AddDate(1, 0, 0),
		"5min": base.Add(5 * time.Minute),
	} {
		if got, ok := addPeriod(base, p); !ok || !got.Equal(want) {
			t.Errorf("%s: %v %v", p, got, ok)
		}
	}
	for _, p := range []string{"", "nie", "0d", "x", "3 Monate"} {
		if _, ok := addPeriod(base, p); ok {
			t.Errorf("%q counted as a period", p)
		}
	}
	if !longer("nie", "1y") || !longer("1y", "3m") || longer("30d", "3m") || longer("3m", "nie") {
		t.Error("longer")
	}
}

func TestCleanupRuleUserManifestAndLimits(t *testing.T) {
	m := &retention{Chats: "30d", Arbeitsdateien: "loeschen", Ergebnisse: "behalten", PapierkorbTage: 30}
	if r := cleanupRuleOf(nil, &settings{}); r.Period != "" || !r.Work || r.Results || r.BinDays != 30 {
		t.Errorf("no block: nothing goes by itself: %+v", r)
	}
	if r := cleanupRuleOf(m, &settings{}); r.Period != "30d" || r.Own || !r.Work || r.Results {
		t.Errorf("manifest: %+v", r)
	}
	if r := cleanupRuleOf(m, &settings{ChatRetention: "nie", ChatResults: "loeschen"}); r.Period != "nie" || !r.Own || !r.Results {
		t.Errorf("own choice, »nie« allowed: %+v", r)
	}
	limited := *m
	limited.Hoechstens = "1y"
	if r := cleanupRuleOf(&limited, &settings{ChatRetention: "nie"}); r.Period != "1y" {
		t.Errorf("at most a year: %+v", r)
	}
	fixed := *m
	fixed.Festgelegt = true
	if r := cleanupRuleOf(&fixed, &settings{ChatRetention: "nie", ChatWork: "behalten"}); r.Period != "30d" || !r.Work || !r.Fixed {
		t.Errorf("fixed by the administration: %+v", r)
	}
}

func TestPlanCleanupNoticeKeepAndClock(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	day := func(n int) int64 { return now.AddDate(0, 0, -n).UnixMilli() }
	chat := func(id string, used int64) ocSession {
		s := ocSession{ID: id, Title: id}
		s.Time.Created, s.Time.Updated = used, used
		return s
	}
	setup := chat("ses_setup", day(90))
	setup.Metadata = map[string]any{"setup": true}
	chats := []ocSession{chat("ses_alt", day(90)), chat("ses_bald", day(25)), chat("ses_neu", day(2)), chat("ses_halt", day(90)),
		chat("ses_zukunft", now.Add(48*time.Hour).UnixMilli()), setup}
	if err := e.setKept("ses_halt", true); err != nil {
		t.Fatal(err)
	}
	rule := cleanupRule{Period: "30d"}
	c := cleanupState{Noticed: map[string]string{}}
	due, soon := e.planCleanup(chats, rule, &c, now)
	// the first day with the period: nothing goes, the old one is announced for in 7 days
	if len(due) != 0 || len(soon) != 2 || soon[0].ID != "ses_alt" || !soon[0].Due.Equal(now.Add(cleanupNotice)) {
		t.Fatalf("first day: due %v soon %+v", due, soon)
	}
	// 7 days later the old chat goes; the one due soon too once its 30 days are over (day 32)
	due, soon = e.planCleanup(chats, rule, &c, now.Add(cleanupNotice))
	if len(due) != 2 {
		t.Fatalf("a week later: due %+v soon %+v", due, soon)
	}
	// used meanwhile (the window opened it): it drops out
	e.chatOpened("ses_bald")
	c2 := cleanupState{Noticed: map[string]string{}}
	if due, soon := e.planCleanup([]ocSession{chat("ses_bald", day(25))}, rule, &c2, time.Now()); len(due)+len(soon) != 0 {
		t.Errorf("opened chat still due: %v %v", due, soon)
	}
	// »nie«: nothing
	if due, soon := e.planCleanup(chats, cleanupRule{Period: "nie"}, &c, now.AddDate(1, 0, 0)); len(due)+len(soon) != 0 {
		t.Errorf("nie: %v %v", due, soon)
	}
}

func TestCleanupRunDeletesDueChatsIntoTheBin(t *testing.T) {
	w := newDeleteWorld(t)
	w.files(t)
	e := w.srv.base
	// the chat was announced 8 days ago; the archive list of the stand-in holds two more
	old := e.now().AddDate(0, 0, -8).Format(time.RFC3339)
	e.saveCleanup(cleanupState{Noticed: map[string]string{"ses_alt": old}})
	m := &manifest{Aufbewahrung: &retention{Chats: "30d"}}
	deleted, _, err := e.cleanup(m)
	if err != nil {
		t.Fatal(err)
	}
	// ses_alt (used 1970) goes; ses_offen was not announced before: only announced
	if deleted != 1 || len(w.deleted) != 1 || w.deleted[0] != "ses_alt" {
		t.Errorf("deleted %d: %v", deleted, w.deleted)
	}
	if c := e.loadCleanup(); c.Noticed["ses_offen"] == "" || c.Noticed["ses_alt"] != "" {
		t.Errorf("noticed: %v", c.Noticed)
	}
	// without the block nothing goes
	w.deleted = nil
	e.saveCleanup(cleanupState{Noticed: map[string]string{"ses_offen": old}})
	if n, _, _ := e.cleanup(&manifest{}); n != 0 || len(w.deleted) != 0 {
		t.Errorf("without a period: %d %v", n, w.deleted)
	}
}

func TestBinTidyListRestoreDelete(t *testing.T) {
	d := newDevice(t)
	e := d.env()
	now := time.Now()
	oldDay := filepath.Join(e.binDir(), now.AddDate(0, 0, -40).Format("2006-01-02"), "101010-1")
	os.MkdirAll(oldDay, 0o700)
	os.WriteFile(filepath.Join(oldDay, "liste.json"), []byte(`{"zeit":"2026-01-01T00:00:00Z","dateien":[]}`), 0o600)
	// a file entry as the plugin writes it (rueckfrage.js)
	place := filepath.Join(d.home, "Akten", "Brief.docx")
	os.MkdirAll(filepath.Dir(place), 0o755)
	entry := filepath.Join(e.binDir(), now.Format("2006-01-02"), "120000-1")
	os.MkdirAll(entry, 0o700)
	os.WriteFile(filepath.Join(entry, "1-Brief.docx"), []byte("alt"), 0o600)
	list, _ := json.Marshal(map[string]any{"zeit": now.UTC().Format(time.RFC3339), "chat": "ses_x", "befehl": "rm Brief.docx",
		"dateien": []map[string]string{{"datei": "1-Brief.docx", "ort": filepath.ToSlash(place)}}})
	os.WriteFile(filepath.Join(entry, "liste.json"), list, 0o600)
	e.tidyBin(30, now)
	if exists(oldDay) || !exists(entry) {
		t.Fatal("tidy: old day stays or today's went")
	}
	items := e.binList()
	if len(items) != 1 || items[0].Kind != "dateien" || items[0].Places[0] != filepath.ToSlash(place) {
		t.Fatalf("list: %+v", items)
	}
	// the place is taken by now: restored under a new name
	os.WriteFile(place, []byte("neu"), 0o644)
	if _, err := e.binRestore(items[0].Path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(filepath.Dir(place), "Brief (wiederhergestellt).docx")); string(data) != "alt" || exists(entry) {
		t.Errorf("restore: %q", data)
	}
	if _, err := e.binRestore("../../etc"); err == nil {
		t.Error("odd path accepted")
	}
	if err := e.binDelete("2026-01-01/../../x"); err == nil {
		t.Error("odd path accepted")
	}
}

func TestPruneChatFiles(t *testing.T) {
	e := &env{base: t.TempDir()}
	dir := e.chatFilesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	for _, id := range []string{"ses_kept", "ses_gone", "ses_new"} {
		f := filepath.Join(dir, id+".json")
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if id != "ses_new" {
			_ = os.Chtimes(f, old, old)
		}
	}
	e.pruneChatFiles([]ocSession{{ID: "ses_kept"}}, now)
	for id, want := range map[string]bool{"ses_kept": true, "ses_gone": false, "ses_new": true} {
		if got := exists(filepath.Join(dir, id+".json")); got != want {
			t.Errorf("%s: exists=%v, want %v", id, got, want)
		}
	}
}
