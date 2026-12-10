package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	// The same names as wiki.py (NAME_RE, valid_name).
	for in, want := range map[string]bool{"Projekt Kreditprozess": true, "Prüfung 2026": true, "a.b_c": true,
		" x": false, "x ": false, "x.": false, "a/b": false, "a,b": false, "_x": false, "": false} {
		if validWikiName(in) != want {
			t.Errorf("validWikiName(%q) != %v", in, want)
		}
	}
	if got := wikiArg("Projekt Kreditprozess"); runtime.GOOS != "windows" && got != "'Projekt Kreditprozess'" {
		t.Errorf("wikiArg: %s", got)
	}
	name := wikiAutomationName("akte-steiner")
	if !wikiTag.MatchString(name) || anyTag.MatchString(name) || execTag.MatchString(name) {
		t.Errorf("automation name %q", name)
	}
	// Only the fixed sentences of the reasons, never wiki.py's own text.
	for _, c := range []struct{ stderr, stdout, want string }{
		{"wiki: x\n", `{"error": "folder /x is not empty", "code": 2, "reason": "not_empty"}`, "Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen."},
		{"", "progress\n{\"error\": \"inside\", \"code\": 2, \"reason\": \"inside_source\"}\n", "Der Speicherort darf nicht in einer Quelle liegen."},
		{"", `{"error": "no such", "code": 2, "reason": "unknown"}`, "Die Sammlung gibt es nicht mehr."},
		{"", `{"error": "several", "code": 2, "reason": "several_writable"}`, "Das hat nicht geklappt."},
		{"", `{"error": "Traceback: KeyError 'x'", "code": 1}`, "Das hat nicht geklappt."},
		{"", `{"error": "x", "code": 1, "reason": "brand-new"}`, "Das hat nicht geklappt."},
		{"Traceback …\nwiki: permission denied: write on akte\n", "", "Keine Berechtigung."},
		{"wiki: unknown wiki: akte\n", "", "Die Sammlung gibt es nicht mehr."},
		{"", "wiki: /x is a corpus; it has no pages", "Das hat nicht geklappt."},
		{"", "", "Das hat nicht geklappt."},
	} {
		if err := wikiError(c.stderr, c.stdout); err.Error() != c.want {
			t.Errorf("wikiError(%q, %q) = %q, want %q", c.stderr, c.stdout, err, c.want)
		}
	}
	if r := wikiReason(wikiError("", `{"error": "x", "code": 2, "reason": "exists"}`)); r != "exists" {
		t.Errorf("reason: %q", r)
	}
	// Names come composed (macOS hands »ä« over as »a« + U+0308); what stays decomposed is refused.
	if got := nfcName(" Pru\u0308fung A\u0308rzte "); got != "Prüfung Ärzte" || !validWikiName(got) {
		t.Errorf("nfcName: %q", got)
	}
	if validWikiName("Pru\u0308fung") || validWikiName("x\u0301\u0301") {
		t.Error("a decomposed name passes")
	}
	// Progress lines: the file, also with » (« in its name.
	for in, want := range map[string]string{
		"/x/Bericht (Entwurf).pdf  (new, 0.3s)":                 "Bericht (Entwurf).pdf",
		"Akte/Brief (2).docx -> Brief (2).md  (changed, 1.0s)":  "Brief (2).docx",
		"a/kaputt (alt).pdf  !! no text (scan)  (failed, 0.1s)": "kaputt (alt).pdf",
		"b/Tabelle (neu).xlsx  (kind excel left out)":           "Tabelle (neu).xlsx",
		"d/Notiz (1).txt -> Notiz (1).txt  (new, 0.0s)":         "Notiz (1).txt",
		"c/plain.txt": "plain.txt",
	} {
		if got := progressFile(in); got != want {
			t.Errorf("progressFile(%q) = %q, want %q", in, got, want)
		}
	}
	if m := progressLine.FindStringSubmatch("[  12/ 340] markitdown /x/Bericht (Entwurf).pdf  (new, 0.3s)"); m == nil || m[1] != "12" || m[2] != "340" || progressFile(m[3]) != "Bericht (Entwurf).pdf" {
		t.Errorf("progress line: %q", m)
	}
	link, want := "file:///Users/anna/Akte/a%20b.pdf", "/Users/anna/Akte/a b.pdf"
	if runtime.GOOS == "windows" {
		link, want = "file:///C:/Users/anna/Akte/a%20b.pdf", `C:\Users\anna\Akte\a b.pdf`
	}
	if p := fileURLPath(link); p != filepath.FromSlash(want) {
		t.Errorf("file url: %q", p)
	}
	if p := fileURLPath("file://server/share/a%20b.pdf"); p != `\\server`+filepath.FromSlash("/share/a b.pdf") {
		t.Errorf("share url: %q", p)
	}
}

// fakeWiki stands in for wiki.py: it answers as the interface in docs/plan-wissen-vereint.md
// says, writes every call as a line of JSON to fake/wiki-calls and keeps its list in fake/wikis.
const fakeWiki = `import json, os, sys
D = os.path.join(os.environ["HOME"], "fake")
args = sys.argv[1:]
with open(os.path.join(D, "wiki-calls"), "a") as f:
    f.write(json.dumps(args) + "\n")
with open(os.path.join(D, "wiki-head"), "a") as f:
    f.write(os.environ.get("LLM_WIKI_HEAD", "-") + "\n")
reg = os.path.join(D, "wikis")
wikis = json.load(open(reg)) if os.path.exists(reg) else []
def val(flag):
    return args[args.index(flag) + 1] if flag in args else None
def out(x):
    print(json.dumps(x))
    sys.exit(0)
FILES = [{"name": "a.pdf", "original": "/x/a.pdf", "folder": "x", "kind": "pdf", "modified": "2026-12-01T10:00:00",
          "summarized": "2026-11-01", "page": "sources/a.md", "status": "old"}]
cmd = args[0] if args else ""
if cmd == "list":
    out({"wikis": [{"name": w["name"], "path": w["path"], "scope": w.get("scope", "private"), "kind": "collection", "files": 3, "pages": 1, "search": "always",
                    "managed": w.get("managed", False), "team": w.get("team", "")} for w in wikis]})
if cmd == "init":
    if os.listdir(args[1]):
        print(json.dumps({"error": "folder is not empty: " + args[1], "code": 2, "reason": "not_empty"}))
        sys.exit(2)
    wikis.append({"name": val("--name"), "path": args[1]})
    json.dump(wikis, open(reg, "w"))
    out({"name": val("--name"), "path": args[1]})
if cmd == "source" and args[1] in ("add", "set"):
    if "-v" in args:
        sys.stderr.write("[ 1/ 2] import " + args[4] + "\n[ 2/ 2] import " + args[4] + "\n")
    out({"imported": 2})
if cmd == "source" and args[1] == "remove":
    out({"removed": 1})
if cmd == "sources":
    out({"sources": [{"path": "/x", "file": False, "recursive": True, "exclude": [], "types": {"mode": "all", "kinds": []},
                      "max_size": 50, "files": 3, "unreadable": 0, "reachable": True}]})
if cmd == "summaries" and "--pick" in args and "/x/kaputt.pdf" in args:
    print(json.dumps({"error": "not a file of the collection", "code": 2, "reason": "other"}))
    sys.exit(2)
if cmd == "summaries":
    out({"kinds": (val("--kinds") or "pdf").split(",") if val("--kinds") != "" else [], "files": []})
if cmd == "pending":
    p = os.path.join(D, "pending")
    out({"counts": {}, "files": json.load(open(p)) if os.path.exists(p) else []})
if cmd == "files":
    out({"total": 3, "counts": {"ok": 1, "old": 1, "miss": 1, "none": 0}, "files": FILES})
if cmd == "summary":
    out(dict(FILES[0], title="A", markdown="# A\n\nText."))
if cmd == "status":
    out({"wiki": "/x", "kind": "collection", "search": "always", "counts": {"ok": 1, "old": 1, "miss": 1, "none": 0}})
if cmd == "permissions":
    out({"permissions": {"read": True, "write": True}})
if cmd == "chat":
    out({"session": val("--session"), "directory": val("--dir"), "changed": "--set" in args,
         "collections": [{"name": w["name"], "files": 3, "pages": 1, "on": True, "preset": True, "writable": True, "reachable": True} for w in wikis]})
if cmd == "search":
    out([{"type": "file", "title": "a.pdf", "path": "/x/a.pdf"}])
if cmd in ("migrate", "config", "rename", "unregister", "sync"):
    out({"migrated": []} if cmd == "migrate" else {})
sys.stderr.write("wiki: unknown command\n")
sys.exit(2)
`

// The app's way through wiki.py: which calls each button makes, against a stand-in.
func TestWissenCollectionFromTheApp(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	a := &appServer{base: e}
	calls := func() [][]string {
		var out [][]string
		for _, line := range strings.Split(strings.TrimSpace(d.read("fake", "wiki-calls")), "\n") {
			var c []string
			if json.Unmarshal([]byte(line), &c) == nil {
				out = append(out, c)
			}
		}
		os.Remove(d.path("fake", "wiki-calls"))
		return out
	}
	has := func(all [][]string, want ...string) bool {
		for _, c := range all {
			if strings.Join(c, " ") == strings.Join(want, " ") {
				return true
			}
		}
		return false
	}
	call := func(path string, body map[string]any) any {
		t.Helper()
		raw, _ := json.Marshal(body)
		out, err := a.wissenAction(path, raw)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return out
	}
	fails := func(path string, body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		if _, err := a.wissenAction(path, raw); err == nil {
			t.Errorf("%s %v: no error", path, body)
		}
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

	// Once at the start: older entries become collections.
	a.wissenMigrate()
	if c := calls(); !has(c, "migrate", "--json") {
		t.Errorf("migrate: %v", c)
	}

	folder := d.path("Akten", "Steiner KG")
	d.write("x", "Akten", "Steiner KG", "Archiv", "alt.pdf")
	d.write("x", "Mails", "mail.msg")
	single := d.path("Mails", "mail.msg")

	if got := call("wissen/suggest", map[string]any{"folder": folder}).(map[string]string)["name"]; got != "steiner-kg" {
		t.Errorf("suggest: %q", got)
	}
	fails("wissen/create", map[string]any{"name": "steiner-kg"})
	fails("wissen/create", map[string]any{"name": "steiner-kg", "sources": []map[string]any{{"path": folder, "exclude": []string{d.path("Mails")}}}})
	fails("wissen/create", map[string]any{"name": "steiner-kg", "sources": []map[string]any{{"path": folder, "types": map[string]any{"mode": "only", "kinds": []string{}}}}})
	fails("wissen/create", map[string]any{"name": "steiner-kg", "sources": []map[string]any{{"path": folder}}, "kinds": []string{"films"}})
	// A place chosen by hand: not in a source (checked by the app), empty (init says not_empty).
	failsWith := func(path string, body map[string]any, want string) {
		t.Helper()
		raw, _ := json.Marshal(body)
		if _, err := a.wissenAction(path, raw); err == nil || err.Error() != want {
			t.Errorf("%s %v: %v, want %q", path, body, err, want)
		}
	}
	failsWith("wissen/create", map[string]any{"name": "steiner-kg", "where": d.path("Akten", "Steiner KG", "Wissen"), "sources": []map[string]any{{"path": folder}}},
		"Der Speicherort darf nicht in einer Quelle liegen.")
	failsWith("wissen/create", map[string]any{"name": "steiner-kg", "where": d.path("Mails"), "sources": []map[string]any{{"path": folder}}},
		"Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen.")
	failsWith("wissen/create", map[string]any{"name": "Pru\u0308fung/1", "sources": []map[string]any{{"path": folder}}}, "Der Name ist nicht zulässig.")
	if exists(d.path("Akten", "Steiner KG", "Wissen")) {
		t.Error("a refused place was made")
	}
	// The default place is new or empty: ~/Wissen/<Name> is taken, so »<Name> 2«.
	d.write("fremd", "Wissen", "steiner-kg", "notiz.txt")
	calls()
	call("wissen/create", map[string]any{"name": "steiner-kg", "max_size": 50, "kinds": []string{"pdf"}, "sources": []map[string]any{
		{"path": folder, "recursive": true, "exclude": []string{d.path("Akten", "Steiner KG", "Archiv")}, "types": map[string]any{"mode": "only", "kinds": []string{"pdf", "word", "pdf"}}},
		{"path": single, "file": true},
	}})
	j := wait("steiner-kg")
	if j.Error != "" || j.Running || j.Total != 2 {
		t.Fatalf("create job: %+v", j)
	}
	if r, _ := json.Marshal(j.Result); string(r) != `{"files":3,"pending":2}` {
		t.Errorf("create result: %s", r)
	}
	c := calls()
	where := d.path("Wissen", "steiner-kg 2")
	for _, want := range [][]string{
		{"init", where, "--name", "steiner-kg", "--json"},
		{"summaries", "--wiki", "steiner-kg", "--kinds", "pdf", "--json"},
		{"source", "add", "--wiki", "steiner-kg", folder, "--exclude", d.path("Akten", "Steiner KG", "Archiv"), "--types", "only", "--kinds", "pdf,word", "--max-size", "50", "--json", "-v"},
		{"source", "add", "--wiki", "steiner-kg", single, "--max-size", "50", "--json", "-v"},
	} {
		if !has(c, want...) {
			t.Errorf("create: no call %v in\n%v", want, c)
		}
	}
	if !isDir(where) {
		t.Error("the place of the collection was not made")
	}
	fails("wissen/create", map[string]any{"name": "steiner-kg", "sources": []map[string]any{{"path": folder}}})

	det := call("wissen/detail", map[string]any{"name": "steiner-kg"}).(map[string]any)
	for _, k := range []string{"status", "permissions", "sources", "summaries", "files"} {
		if det[k] == nil {
			t.Errorf("detail without %s: %v", k, det)
		}
	}
	calls()
	call("wissen/files", map[string]any{"name": "steiner-kg", "status": "old", "query": " bilanz ", "offset": 50})
	fails("wissen/files", map[string]any{"name": "steiner-kg", "status": "pending"})
	call("wissen/summary", map[string]any{"name": "steiner-kg", "file": "/x/a.pdf"})
	call("wissen/summaries", map[string]any{"name": "steiner-kg", "kinds": []string{}})
	fails("wissen/summaries", map[string]any{"name": "steiner-kg", "kinds": []string{"films"}})
	call("wissen/mode", map[string]any{"name": "steiner-kg", "search": "on-demand"})
	fails("wissen/mode", map[string]any{"name": "steiner-kg", "search": "active"})
	call("wissen/source-set", map[string]any{"name": "steiner-kg", "source": map[string]any{"path": folder, "recursive": false}})
	wait("steiner-kg")
	// »Ändern« sends the whole state, so filters can be loosened again.
	call("wissen/source-set", map[string]any{"name": "steiner-kg", "source": map[string]any{"path": folder, "recursive": true,
		"exclude": []string{d.path("Akten", "Steiner KG", "Archiv")}, "types": map[string]any{"mode": "except", "kinds": []string{"code"}}, "max_size": 0}})
	wait("steiner-kg")
	call("wissen/source-remove", map[string]any{"name": "steiner-kg", "folder": single})
	c = calls()
	for _, want := range [][]string{
		{"files", "--wiki", "steiner-kg", "--status", "old", "--query", "bilanz", "--limit", "25", "--offset", "50", "--json"},
		{"summary", "--wiki", "steiner-kg", "--file", "/x/a.pdf", "--json"},
		{"summaries", "--wiki", "steiner-kg", "--kinds", "", "--json"},
		{"config", "--wiki", "steiner-kg", "--search", "on-demand"},
		{"source", "set", "--wiki", "steiner-kg", folder, "--no-recursive", "--clear-exclude", "--types", "all", "--json", "-v"},
		{"source", "set", "--wiki", "steiner-kg", folder, "--recursive", "--clear-exclude", "--exclude", d.path("Akten", "Steiner KG", "Archiv"),
			"--types", "except", "--kinds", "code", "--max-size", "0", "--json", "-v"},
		{"source", "remove", "--wiki", "steiner-kg", single, "--json"},
	} {
		if !has(c, want...) {
			t.Errorf("no call %v in\n%v", want, c)
		}
	}

	// The knowledge of a chat.
	got := call("wissen/chat", map[string]any{"session": "ses_1", "dir": folder}).(map[string]any)
	if cs := got["collections"].([]any); len(cs) != 1 || cs[0].(map[string]any)["on"] != true {
		t.Errorf("chat: %v", got)
	}
	call("wissen/chat", map[string]any{"session": "ses_1", "dir": folder, "set": "steiner-kg", "on": false})
	call("wissen/chat", map[string]any{"session": "ses_1", "reset": true})
	fails("wissen/chat", map[string]any{"session": "../x"})
	fails("wissen/chat", map[string]any{"session": "ses_1", "dir": "relativ"})
	fails("wissen/chat", map[string]any{"session": "ses_1", "set": "a/b", "on": true})
	c = calls()
	for _, want := range [][]string{
		{"chat", "--session", "ses_1", "--dir", folder, "--json"},
		{"chat", "--session", "ses_1", "--dir", folder, "--set", "steiner-kg", "--off", "--json"},
		{"chat", "--session", "ses_1", "--reset", "--json"},
	} {
		if !has(c, want...) {
			t.Errorf("no call %v in\n%v", want, c)
		}
	}

	// Summaries are written in a chat; files chosen by hand are kept as »to summarise«.
	// In that chat only this collection is on (the other one of the preset is switched off).
	d.write(`[{"name": "steiner-kg", "path": "/w/1"}, {"name": "andere", "path": "/w/2"}]`, "fake", "wikis")
	if w := call("wissen/write", map[string]any{"name": "steiner-kg", "files": []string{"/x/a.pdf"}}).(map[string]any); w["id"] != "ses_run" || w["files"] != 1 || w["chosen"] != 1 {
		t.Errorf("write: %v", w)
	}
	c = calls()
	for _, want := range [][]string{
		{"summaries", "--wiki", "steiner-kg", "--pick", "/x/a.pdf", "--json"},
		{"chat", "--session", "ses_run", "--dir", d.home, "--set", "steiner-kg", "--on", "--json"},
		{"chat", "--session", "ses_run", "--dir", d.home, "--set", "andere", "--off", "--json"},
	} {
		if !has(c, want...) {
			t.Errorf("write: no call %v in\n%v", want, c)
		}
	}
	if has(c, "chat", "--session", "ses_run", "--dir", d.home, "--set", "steiner-kg", "--off", "--json") {
		t.Errorf("write: the collection itself switched off: %v", c)
	}
	if oc := d.read("fake", "calls"); !strings.Contains(oc, "api session.prompt") || !strings.Contains(oc, "/x/a.pdf") || !strings.Contains(oc, `--wiki \"steiner-kg\"`) {
		t.Errorf("no prompt: %s", oc)
	}
	// More than 40 files: the first 40, and the answer says of how many.
	many := []string{}
	for i := 0; i < 55; i++ {
		many = append(many, fmt.Sprintf("/x/f%02d.pdf", i))
	}
	if w := call("wissen/write", map[string]any{"name": "steiner-kg", "files": many}).(map[string]any); w["files"] != 40 || w["chosen"] != 55 {
		t.Errorf("write 55: %v", w)
	}
	if c := calls(); !has(c, append([]string{"summaries", "--wiki", "steiner-kg"}, append(pickArgs(many[:40]), "--json")...)...) {
		t.Errorf("write 55: %v", c)
	}
	// A file wiki.py does not take: the chat is not opened.
	failsWith("wissen/write", map[string]any{"name": "steiner-kg", "files": []string{"/x/kaputt.pdf"}}, "Das hat nicht geklappt.")

	call("wissen/schedule", map[string]any{"name": "steiner-kg", "schedule": map[string]string{"cron": "0 12 * * *"}})
	if l, _ := e.readLocal(); len(l.Wissen) != 1 || l.Wissen[0].Schedule.Cron != "0 12 * * *" {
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
	for _, gone := range []string{"wissen/use", "wissen/import", "wissen/drop", "wissen/lint"} {
		fails(gone, map[string]any{"name": "akte-steiner"})
	}
	fails("wissen/detail", map[string]any{"name": "../x"})
}

func pickArgs(files []string) []string {
	out := []string{}
	for _, f := range files {
		out = append(out, "--pick", f)
	}
	return out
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

// The default place of a new collection is a folder that is new or empty.
func TestWissenFreePlace(t *testing.T) {
	t.Setenv("LLM_WIKI_HOME", "")
	e := &env{home: t.TempDir()}
	root := filepath.Join(e.home, "Wissen")
	if p := e.freePlace("Akte"); p != filepath.Join(root, "Akte") {
		t.Errorf("new: %s", p)
	}
	os.MkdirAll(filepath.Join(root, "Akte"), 0o755)
	if p := e.freePlace("Akte"); p != filepath.Join(root, "Akte") {
		t.Errorf("empty: %s", p)
	}
	os.WriteFile(filepath.Join(root, "Akte", "x"), nil, 0o644)
	os.MkdirAll(filepath.Join(root, "Akte 2", "y"), 0o755)
	os.WriteFile(filepath.Join(root, "Akte 3"), nil, 0o644)
	if p := e.freePlace("Akte"); p != filepath.Join(root, "Akte 4") {
		t.Errorf("taken: %s", p)
	}
	other := t.TempDir()
	t.Setenv("LLM_WIKI_HOME", other)
	if p := e.freePlace("Akte"); p != filepath.Join(other, "Akte") {
		t.Errorf("LLM_WIKI_HOME: %s", p)
	}
	// Not in a source that reads it; in an excluded folder or below a folder without subfolders it may.
	src := filepath.Join(e.home, "Akten")
	os.MkdirAll(filepath.Join(src, "Archiv"), 0o755)
	no := false
	for _, c := range []struct {
		where string
		s     wissenSource
		want  bool
	}{
		{src, wissenSource{Path: src}, true},
		{filepath.Join(src, "W"), wissenSource{Path: src}, true},
		{filepath.Join(src, "Archiv", "W"), wissenSource{Path: src, Exclude: []string{filepath.Join(src, "Archiv")}}, false},
		{filepath.Join(src, "W"), wissenSource{Path: src, Recursive: &no}, false},
		{filepath.Join(e.home, "Wissen", "A"), wissenSource{Path: src}, false},
		{filepath.Join(e.home, "Akten2"), wissenSource{Path: src}, false},
	} {
		if got := insideSource(c.where, []wissenSource{c.s}); got != c.want {
			t.Errorf("insideSource(%s, %+v) = %v", c.where, c.s, got)
		}
	}
}

// A schedule may summarise afterwards: kept with it, given to the automation, and run unattended
// only for the files of the chosen kind that wait.
func TestWissenScheduleThenSummarise(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	a := &appServer{base: e}
	d.write(`[{"name": "akte-steiner", "path": "/x"}]`, "fake", "wikis")
	raw, _ := json.Marshal(map[string]any{"name": "akte-steiner", "schedule": map[string]string{"cron": "0 12 * * *"}, "summarize": "new"})
	if _, err := a.wissenAction("wissen/schedule", raw); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.readLocal(); len(l.Wissen) != 1 || l.Wissen[0].Summarize != "new" {
		t.Fatalf("not kept: %+v", l.Wissen)
	}
	bad, _ := json.Marshal(map[string]any{"name": "akte-steiner", "schedule": map[string]string{"cron": "0 12 * * *"}, "summarize": "alles"})
	if _, err := a.wissenAction("wissen/schedule", bad); err == nil {
		t.Error("an unknown choice was taken")
	}
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "wissen sync akte-steiner --zusammenfassen=new --modell=canto-4") {
		t.Fatalf("the automation does not summarise with Canto 4 (no model chosen):\n%s", calls)
	}
	cloud, _ := json.Marshal(map[string]any{"name": "akte-steiner", "schedule": map[string]string{"cron": "0 12 * * *"}, "summarize": "all", "model": "rhapsody-4.1"})
	if _, err := a.wissenAction("wissen/schedule", cloud); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.readLocal(); l.Wissen[0].Model != "rhapsody-4.1" {
		t.Errorf("model not kept: %+v", l.Wissen)
	}
	other, _ := json.Marshal(map[string]any{"name": "akte-steiner", "schedule": map[string]string{"cron": "0 12 * * *"}, "summarize": "all", "model": "gpt-9"})
	if _, err := a.wissenAction("wissen/schedule", other); err == nil {
		t.Error("an unknown model was taken")
	}
	os.Remove(d.path("fake", "calls"))
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "--zusammenfassen=all --modell=rhapsody-4.1") {
		t.Fatalf("the automation without the model:\n%s", calls)
	}
	// »Von Hand« forgets the choice; an old schedule without it syncs only.
	e.setWikiSchedule("akte-steiner", nil, "new")
	if l, _ := e.readLocal(); len(l.Wissen) != 0 {
		t.Errorf("schedule kept: %+v", l.Wissen)
	}
	e.setWikiSchedule("akte-steiner", &agentSchedule{Cron: "0 12 * * 1"})
	os.Remove(d.path("fake", "calls"))
	e.syncLocal()
	if calls := d.read("fake", "calls"); strings.Contains(calls, "--zusammenfassen") {
		t.Errorf("summarises without being asked:\n%s", calls)
	}

	// Only an outdated file waits: »new« starts nothing, »all« does.
	d.write(`[{"status": "old", "original": "/x/a.pdf"}]`, "fake", "pending")
	os.Remove(d.path("fake", "calls"))
	if run, err := e.wissenSummarize("akte-steiner", "new", "", false); err != nil || run != nil {
		t.Fatalf("new with nothing new: %v %v", run, err)
	}
	if strings.Contains(d.read("fake", "calls"), "session.create") {
		t.Error("a chat for nothing")
	}
	d.write(`[{"status": "old", "original": "/x/a.pdf"}, {"status": "miss", "original": "/x/b.pdf"}]`, "fake", "pending")
	run, err := e.wissenSummarize("akte-steiner", "new", "", false)
	if err != nil || run == nil || run.Trigger != "schedule" || run.Scope != localScope {
		t.Fatalf("new: %+v %v", run, err)
	}
	calls := d.read("fake", "calls")
	for _, want := range []string{`"unattended":true`, `"view":true`, `"action":"question","effect":"deny"`, "/x/b.pdf", "frage niemanden"} {
		if !strings.Contains(calls, want) {
			t.Errorf("unattended run without %s:\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "/x/a.pdf") {
		t.Errorf("»new« also took the outdated file:\n%s", calls)
	}
	if runs := e.loadRuns(); len(runs) != 1 || runs[0].Name != "Wissen akte-steiner" {
		t.Errorf("run not kept: %+v", runs)
	}
	os.Remove(d.path("fake", "calls"))
	// »all«: new first, then outdated, at most 40; the model asked for, else Canto 4.
	many := []string{}
	for i := 0; i < 30; i++ {
		many = append(many, fmt.Sprintf(`{"status": "old", "original": "/x/alt%02d.pdf"}`, i))
	}
	for i := 0; i < 15; i++ {
		many = append(many, fmt.Sprintf(`{"status": "miss", "original": "/x/neu%02d.pdf"}`, i))
	}
	d.write("["+strings.Join(many, ",")+"]", "fake", "pending")
	if run, err := e.wissenSummarize("akte-steiner", "all", "rhapsody-4.1", false); err != nil || run == nil {
		t.Fatalf("all: %v %v", run, err)
	}
	calls = d.read("fake", "calls")
	if !strings.Contains(calls, `"model":{"id":"rhapsody-4.1","providerID":"llmrouter"}`) {
		t.Errorf("not with the model asked for:\n%s", calls)
	}
	if !strings.Contains(calls, "/x/neu14.pdf") || !strings.Contains(calls, "/x/alt24.pdf") || strings.Contains(calls, "/x/alt25.pdf") {
		t.Errorf("not new first and at most 40:\n%s", calls)
	}
	os.Remove(d.path("fake", "calls"))
	if run, err := e.wissenSummarize("akte-steiner", "new", "", false); err != nil || run == nil {
		t.Fatalf("new: %v %v", run, err)
	}
	if calls := d.read("fake", "calls"); !strings.Contains(calls, `"model":{"id":"canto-4","providerID":"llmrouter"}`) {
		t.Errorf("not Canto 4 by default:\n%s", calls)
	}
}

// A collection's description: one line through wiki.py config, also when it is made.
func TestWissenDescription(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	a := &appServer{base: e}
	d.write(`[{"name": "akte-steiner", "path": "/x"}]`, "fake", "wikis")
	raw, _ := json.Marshal(map[string]any{"name": "akte-steiner", "description": "  Akten der\n Kreditprüfung "})
	if _, err := a.wissenAction("wissen/description", raw); err != nil {
		t.Fatal(err)
	}
	if calls := d.read("fake", "wiki-calls"); !strings.Contains(calls, `["config", "--wiki", "akte-steiner", "--description", "Akten der Kreditpr\u00fcfung"]`) {
		t.Errorf("not as one line:\n%s", calls)
	}
	if got := []rune(oneLine(strings.Repeat("ab ", 150))); len(got) != 200 {
		t.Errorf("not cut: %d", len(got))
	}
}

// A team or global collection is kept (synced, summarised, planned, described) only by its
// Verantwortliche per the router; the others read it. The automation follows.
func TestWissenCentralKeptByItsHeads(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	e := d.env()
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	d.write(`[{"name": "handbuch", "path": "/h", "scope": "global", "managed": true},
	          {"name": "vertrieb", "path": "/v", "scope": "team", "team": "t1", "managed": true},
	          {"name": "ohne-team", "path": "/o", "scope": "team", "managed": true}]`, "fake", "wikis")
	a := &appServer{base: e}
	scopes, routerErr := []string{"team:t1"}, error(nil)
	before := stewardScopes
	stewardScopes = func(*env) ([]string, error) { return scopes, routerErr }
	reset := func() {
		keepCache.Lock()
		delete(keepCache.at, e.home)
		delete(keepCache.heads, e.home)
		keepCache.Unlock()
	}
	t.Cleanup(func() { stewardScopes = before; reset() })
	act := func(path, name string, body map[string]any) error {
		if body == nil {
			body = map[string]any{}
		}
		body["name"] = name
		raw, _ := json.Marshal(body)
		_, err := a.wissenAction(path, raw)
		return err
	}
	for _, path := range []string{"wissen/sync", "wissen/summaries", "wissen/write", "wissen/schedule", "wissen/description"} {
		if err := act(path, "handbuch", map[string]any{"kinds": []string{"pdf"}}); err == nil || err.Error() != wikiNotKeeper {
			t.Errorf("%s of a collection for everyone by a team head: %v", path, err)
		}
		if err := act(path, "ohne-team", nil); err == nil || err.Error() != wikiNotKeeper {
			t.Errorf("%s of a team collection without its team: %v", path, err)
		}
	}
	os.Remove(d.path("fake", "wiki-head"))
	if err := act("wissen/description", "vertrieb", map[string]any{"description": "Vertriebsunterlagen"}); err != nil {
		t.Fatalf("the team head: %v", err)
	}
	if heads := d.read("fake", "wiki-head"); !strings.Contains(heads, "vertrieb") {
		t.Errorf("wiki.py not told the user keeps it:\n%s", heads)
	}
	if detail, err := a.wissenDetail("handbuch"); err != nil || detail["keep"] != false {
		t.Errorf("detail of another's: %v %v", detail["keep"], err)
	}
	// The router cannot be asked: refused with a plain sentence.
	reset()
	routerErr = errors.New(wikiKeeperUnknown)
	if err := act("wissen/sync", "vertrieb", nil); err == nil || err.Error() != wikiKeeperUnknown {
		t.Errorf("without the router: %v", err)
	}
	// The plan runs on the head's device; who is no longer head loses the automation.
	reset()
	routerErr = nil
	if err := act("wissen/schedule", "vertrieb", map[string]any{"schedule": map[string]string{"cron": "0 12 * * *"}}); err != nil {
		t.Fatal(err)
	}
	e.syncLocal()
	name := wikiAutomationName("vertrieb")
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "wissen sync vertrieb") {
		t.Fatalf("no automation for the head:\n%s", calls)
	}
	list, _ := json.Marshal(map[string]any{"data": []automationInfo{{ID: "aut_v", Name: name, Status: "active"}}})
	d.write(string(list), "fake", "automations")
	reset()
	scopes = nil
	e.syncLocal()
	if calls := d.read("fake", "calls"); !strings.Contains(calls, "experimental.automation.delete --param automationID=aut_v") {
		t.Errorf("the automation stays with a former head:\n%s", calls)
	}
	// And the scheduled command itself refuses.
	var out bytes.Buffer
	e.out = &out
	if code := wissenCommand(e, &options{values: []string{"sync", "vertrieb"}, flags: map[string][]string{}}); code == exitOK || !strings.Contains(out.String(), wikiNotKeeper) {
		t.Errorf("sync by a former head: %d %s", code, out.String())
	}
}

// The automation's own command line, through the real entry: the values of --zusammenfassen
// and --modell reach the command (beta 94, mac-test: they were dropped, nothing was summarised).
func TestWissenSyncCommandLineKeepsItsValues(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	d := newDevice(t)
	d.setUp("http://127.0.0.1:1")
	d.write(fakeWiki, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
	d.write(`[{"name": "akte-steiner", "path": "/x"}]`, "fake", "wikis")
	// Only an outdated file waits: »new« has nothing to do and says so – which it only reaches
	// when the value arrived.
	d.write(`[{"status": "old", "original": "/x/a.pdf"}]`, "fake", "pending")
	for _, args := range [][]string{
		{"wissen", "sync", "akte-steiner", "--zusammenfassen=new", "--modell=canto-4"},
		{"wissen", "sync", "akte-steiner", "--zusammenfassen", "new", "--modell", "canto-4"},
	} {
		d.expect(d.run(args...), exitOK)
		if !strings.Contains(d.out.String(), "nichts zusammenzufassen") {
			t.Errorf("%v: the summary was not asked for:\n%s", args, d.out.String())
		}
	}
	// A wrong value is seen, not swallowed.
	d.expect(d.run("wissen", "sync", "akte-steiner", "--zusammenfassen=new", "--modell=gpt-9"), exitProblem)
	d.expect(d.run("wissen", "sync", "akte-steiner", "--zusammenfassen=alles"), exitProblem)
}
