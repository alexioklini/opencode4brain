package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWissenNamesAndMessages(t *testing.T) {
	for in, want := range map[string]string{
		"/x/Akten Müller & Co": "akten-mueller-co", `C:\Daten\Prüfung 2026\`: "pruefung-2026", "/x/---": "", "/x/a.b_c": "a.b_c",
	} {
		if got := suggestWikiName(in); got != want {
			t.Errorf("suggestWikiName(%q) = %q, want %q", in, got, want)
		}
	}
	name := wikiAutomationName("akte-steiner")
	if !wikiTag.MatchString(name) || anyTag.MatchString(name) || execTag.MatchString(name) {
		t.Errorf("automation name %q", name)
	}
	if err := wikiError("Traceback …\nwiki: permission denied: write on akte\n", ""); err.Error() != "Dafür fehlt dir hier das Recht." {
		t.Errorf("permission: %v", err)
	}
	if err := wikiError("", "wiki: /x is a corpus; it has no pages"); err.Error() != "/x is a corpus; it has no pages" {
		t.Errorf("stdout: %v", err)
	}
	if p := fileURLPath("file:///Users/anna/Akte/a%20b.pdf"); p != filepath.FromSlash("/Users/anna/Akte/a b.pdf") {
		t.Errorf("file url: %q", p)
	}
}

// The app's way through wiki.py, with the real script of this repository.
func TestWissenCorpusFromTheApp(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	e := d.env()
	scripts := filepath.Join(e.configDir(), "skills", "llm-wiki", "scripts")
	os.MkdirAll(filepath.Dir(scripts), 0o755)
	src, _ := filepath.Abs("../wiki/skills/llm-wiki/scripts")
	if err := os.Symlink(src, scripts); err != nil {
		t.Fatal(err)
	}
	a := &appServer{base: e}
	call := func(path string, body map[string]any) any {
		t.Helper()
		raw, _ := json.Marshal(body)
		out, err := a.wissenAction(path, raw)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return out
	}
	wait := func(name string) wikiJob {
		t.Helper()
		for i := 0; i < 300 && a.wissen.busy(name); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		for _, j := range a.wissen.list() {
			if j.Name == name {
				return j
			}
		}
		t.Fatalf("no job for %s", name)
		return wikiJob{}
	}
	folder := d.path("Akten", "Steiner KG")
	d.write("# Kreditvertrag Steiner\n", "Akten", "Steiner KG", "vertrag.md")
	d.write("Bilanz 2025\n", "Akten", "Steiner KG", "Bilanzen", "bilanz.txt")
	mails := d.path("Mails")
	d.write("# AW: Unterlagen\n", "Mails", "mail.md")

	if got := call("wissen/suggest", map[string]any{"folder": folder}).(map[string]string)["name"]; got != "steiner-kg" {
		t.Errorf("suggest: %q", got)
	}
	call("wissen/create", map[string]any{"name": "steiner-kg", "kind": "corpus", "folder": folder, "folders": []string{mails}, "search": "active"})
	if j := wait("steiner-kg"); j.Error != "" || j.Running {
		t.Fatalf("create job: %+v", j)
	}
	if _, err := a.wissenAction("wissen/create", json.RawMessage(`{"name":"steiner-kg","kind":"corpus","folder":"`+folder+`"}`)); err == nil {
		t.Error("the same name twice")
	}
	view, err := a.wissenView()
	if err != nil {
		t.Fatal(err)
	}
	if wikis := view["wikis"].([]any); len(wikis) != 1 || wikis[0].(map[string]any)["kind"] != "corpus" {
		t.Fatalf("list: %v", view["wikis"])
	}
	det := call("wissen/detail", map[string]any{"name": "steiner-kg"}).(map[string]any)
	sources := det["sources"].(map[string]any)["sources"].([]any)
	if len(sources) != 2 || det["files"].(map[string]any)["total"].(float64) != 3 {
		t.Fatalf("detail: %v / %v", sources, det["files"])
	}
	hits := call("wissen/search", map[string]any{"name": "steiner-kg", "query": "Kreditvertrag"}).([]any)
	if len(hits) == 0 {
		t.Error("trial search found nothing")
	}
	call("wissen/mode", map[string]any{"name": "steiner-kg", "search": "always"})
	call("wissen/drop", map[string]any{"name": "steiner-kg", "folder": mails})
	det = call("wissen/detail", map[string]any{"name": "steiner-kg"}).(map[string]any)
	if n := det["files"].(map[string]any)["total"].(float64); n != 2 || det["status"].(map[string]any)["search"] != "always" {
		t.Errorf("after drop and mode: %v files, %v", n, det["status"].(map[string]any)["search"])
	}
	call("wissen/schedule", map[string]any{"name": "steiner-kg", "schedule": map[string]string{"cron": "0 7 * * 1-5"}})
	if l, _ := e.readLocal(); len(l.Wissen) != 1 || l.Wissen[0].Schedule.Cron != "0 7 * * 1-5" {
		t.Errorf("schedule: %+v", l.Wissen)
	}
	call("wissen/rename", map[string]any{"name": "steiner-kg", "new_name": "akte-steiner"})
	if l, _ := e.readLocal(); len(l.Wissen) != 1 || l.Wissen[0].Name != "akte-steiner" {
		t.Errorf("schedule after rename: %+v", l.Wissen)
	}
	call("wissen/remove", map[string]any{"name": "akte-steiner"})
	if l, _ := e.readLocal(); len(l.Wissen) != 0 {
		t.Errorf("schedule after remove: %+v", l.Wissen)
	}
	if !exists(filepath.Join(folder, "vertrag.md")) {
		t.Error("removing touched the files")
	}

	// A wiki: imports without a page; pages are left to the chat.
	call("wissen/create", map[string]any{"name": "handbuch", "kind": "wiki", "folder": d.path("wiki", "handbuch")})
	call("wissen/import", map[string]any{"name": "handbuch", "folder": mails})
	if j := wait("handbuch"); j.Error != "" {
		t.Fatalf("import: %+v", j)
	}
	det = call("wissen/detail", map[string]any{"name": "handbuch"}).(map[string]any)
	if p := det["pending"].(map[string]any); p["imported"].(float64) != 1 || len(p["pending"].([]any)) != 1 {
		t.Errorf("pending: %v", p)
	}
	if _, err := a.wissenAction("wissen/mode", json.RawMessage(`{"name":"handbuch","search":"sometimes"}`)); err == nil {
		t.Error("an unknown search mode")
	}
	if _, err := a.wissenAction("wissen/detail", json.RawMessage(`{"name":"../x"}`)); err == nil {
		t.Error("a name with a path")
	}
}

// A corpus on a schedule gets an automation that runs »wissen sync« – and loses it again.
func TestWissenScheduleBecomesAnAutomation(t *testing.T) {
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	if err := e.setWikiSchedule("akte-steiner", &agentSchedule{Cron: "0 7 * * 1-5", TZ: "Europe/Vienna"}); err != nil {
		t.Fatal(err)
	}
	e.syncLocal()
	name := wikiAutomationName("akte-steiner")
	calls := d.read("fake", "calls")
	if !strings.Contains(calls, "wissen sync akte-steiner") || !strings.Contains(calls, `"name":"`+name+`"`) {
		t.Fatalf("no automation for the corpus:\n%s", calls)
	}
	list, _ := json.Marshal(map[string]any{"data": []automationInfo{{ID: "aut_w", Name: name, Status: "active"}}})
	d.write(string(list), "fake", "automations")
	e.setWikiSchedule("akte-steiner", nil)
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "experimental.automation.delete --param automationID=aut_w") {
		t.Errorf("the automation of a corpus without schedule stays:\n%s", calls)
	}
}
