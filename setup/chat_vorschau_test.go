package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type previewHost struct {
	t   *testing.T
	p   *chatProxy
	dir string
}

func newPreviewHost(t *testing.T) *previewHost {
	d := newDevice(t)
	return &previewHost{t: t, p: &chatProxy{a: &appServer{base: d.env(), port: 4711}, port: 4712, secret: "s3cret"}, dir: d.path("Brain Agent", "Chats", "Eins", "Ergebnisse")}
}

// file: written and noted as a result of the chat, as the plugin does.
func (h *previewHost) file(name, text string, noted bool) string {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	put(h.t, path, text)
	if noted {
		h.p.a.base.noteChat("ses_1", func(note map[string]any) {
			list, _ := note["ergebnisse"].([]any)
			note["ergebnisse"] = append(list, map[string]any{"pfad": filepath.ToSlash(path)})
		})
	}
	return path
}

func (h *previewHost) get(address, path string, more string) *httptest.ResponseRecorder {
	return h.send("GET", "/__brain/"+address+"?session=ses_1&path="+url.QueryEscape(path)+more, "")
}

func (h *previewHost) send(method, address, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:4712"+address, strings.NewReader(body))
	r.Host = "127.0.0.1:4712"
	r.AddCookie(&http.Cookie{Name: chatCookie, Value: "s3cret"})
	w := httptest.NewRecorder()
	h.p.ServeHTTP(w, r)
	return w
}

// Only what the chat made is listed and served: no source, no other place, no link, no cookie-less call.
func TestPreviewOnlyOwnResults(t *testing.T) {
	h := newPreviewHost(t)
	own := h.file("bild.svg", "<svg xmlns='http://www.w3.org/2000/svg'/>", true)
	other := h.file("quelle.svg", "<svg/>", false)
	exe := h.file("lauf.sh", "echo", true)
	list := func(session string, paths ...string) []previewFile {
		body, _ := json.Marshal(map[string]any{"session": session, "paths": paths})
		w := h.send("POST", "/__brain/dateien", string(body))
		var out []previewFile
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out
	}
	if got := list("ses_1", own, other, exe, "/etc/passwd", own+"/../quelle.svg", "bild.svg"); len(got) != 1 || got[0].Path != own || got[0].Kind != "bild" || got[0].Name != "bild.svg" {
		t.Fatalf("%+v", got)
	}
	if got := list("ses_2", own); len(got) != 0 {
		t.Fatalf("another chat: %+v", got)
	}
	if got := list("../ses_1", own); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	w := h.get("datei", own, "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	for _, path := range []string{other, exe, "/etc/passwd"} {
		if w := h.get("datei", path, ""); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// a page the chat made: may calculate, reaches nothing
	page := h.file("seite.html", "<h1>Kredit</h1>", true)
	if got := list("ses_1", page); len(got) != 1 || got[0].Kind != "seite" {
		t.Fatalf("%+v", got)
	}
	csp := h.get("datei", page, "").Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "form-action 'none'", "sandbox allow-scripts", "frame-ancestors http://127.0.0.1:*"} {
		if !strings.Contains(csp, want) {
			t.Errorf("page without %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "allow-same-origin") || strings.Contains(strings.Replace(csp, "http://127.0.0.1:*", "", 1), "http") {
		t.Errorf("a page reaches too far: %s", csp)
	}
	// light or dark as Brain Agent, not as the system (Safari's engine: mac-test, Beta 295)
	css := "<style>@media (prefers-color-scheme: dark){b{c:1}} @media(prefers-color-scheme:light) and (width>1px){}</style>"
	if got := string(schemeFixed([]byte(css), true)); got != "<style>@media (min-width:0px){b{c:1}} @media(max-width:0px) and (width>1px){}</style>" {
		t.Error(got)
	}
	if got := string(schemeFixed([]byte(css), false)); !strings.HasPrefix(got, "<style>@media (max-width:0px){") {
		t.Error(got)
	}
	// noted, but a link by now
	os.Remove(own)
	if err := os.Symlink(other, own); err == nil {
		if w := h.get("datei", own, ""); w.Code != 404 {
			t.Errorf("a link: %d", w.Code)
		}
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:4712/__brain/datei?session=ses_1&path="+url.QueryEscape(own), nil)
	r.Host = "127.0.0.1:4712"
	rec := httptest.NewRecorder()
	h.p.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Errorf("without the cookie: %d", rec.Code)
	}
}

func (h *previewHost) content(path, more string) previewContent {
	h.t.Helper()
	w := h.get("dateiinhalt", path, more)
	var c previewContent
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
		h.t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return c
}

func TestPreviewOfTextAndCSV(t *testing.T) {
	h := newPreviewHost(t)
	c := h.content(h.file("liste.csv", "Name;Betrag\r\nM\xfcller;1.200,50\r\n\"a;b\";\x80 5\r\n", true), "")
	if len(c.Sheets) != 1 || len(c.Sheets[0].Rows) != 3 || c.Sheets[0].Rows[1][0] != "Müller" || c.Sheets[0].Rows[2][0] != "a;b" || c.Sheets[0].Rows[2][1] != "€ 5" {
		t.Fatalf("%+v", c)
	}
	if c = h.content(h.file("lang.csv", "a,b\n"+strings.Repeat("1,2\n", 500), true), ""); len(c.Sheets[0].Rows) != previewRows || !c.Sheets[0].More {
		t.Fatalf("%d %v", len(c.Sheets[0].Rows), c.Sheets[0].More)
	}
	if c = h.content(h.file("notiz.md", "# Titel\nText", true), ""); c.Text != "# Titel\nText" || c.Plain || c.More || c.Kind != "text" {
		t.Fatalf("%+v", c)
	}
	if c = h.content(h.file("gross.txt", strings.Repeat("zeile\n", 20000), true), ""); !c.More || !c.Plain || len(c.Text) > previewText {
		t.Fatalf("%v %v %d", c.More, c.Plain, len(c.Text))
	}
	// changed since: made anew
	path := h.file("neu.txt", "eins", true)
	h.content(path, "")
	put(t, path, "zwei!")
	if c = h.content(path, ""); c.Text != "zwei!" {
		t.Fatalf("%+v", c)
	}
	// without the Python environment: a sentence, no failure
	if c = h.content(h.file("a.pdf", "%PDF-1.4", true), ""); c.Error == "" {
		t.Fatalf("%+v", c)
	}
}

// With the real shared Python environment of this device, when there is one.
func TestPreviewOfDocuments(t *testing.T) {
	home, _ := os.UserHomeDir()
	env := filepath.Join(home, ".config", "opencode", "python-env")
	python := filepath.Join(env, "venv", "bin", "python")
	if !exists(python) {
		t.Skip("no Python environment")
	}
	h := newPreviewHost(t)
	os.MkdirAll(h.dir, 0o755)
	make := `
import sys, datetime
d = sys.argv[1] + "/"
import openpyxl
b = openpyxl.Workbook(); s = b.active; s.title = "Plan"
s.append(["Monat", "Betrag", "Anteil", "Tag"]); s.append(["Jänner", 1234.5, 0.125, datetime.date(2026, 12, 23)])
s["B2"].number_format = '#,##0.00 "€"'; s["C2"].number_format = "0.0%"; b.create_sheet("Leer"); b.save(d + "plan.xlsx")
f = openpyxl.Workbook(); g = f.active; g.append([1, 2, "=A1+B1"]); f.save(d + "formel.xlsx")
import docx
w = docx.Document(); w.add_heading("Bericht", 1); w.add_paragraph("Größe & Umfang"); w.save(d + "bericht.docx")
from PIL import Image
i = Image.new("RGB", (200, 280), "white"); i.save(d + "zwei.pdf", save_all=True, append_images=[Image.new("RGB", (200, 280), "red")])
`
	if out, err := exec.Command(python, "-c", make, h.dir).CombinedOutput(); err != nil {
		t.Skipf("no sample files: %s", out)
	}
	link := filepath.Join(h.p.a.base.configDir(), "python-env")
	os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(env, link); err != nil {
		t.Skip(err)
	}
	note := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(h.dir, name))
		return h.file(name, string(data), true)
	}
	c := h.content(note("plan.xlsx"), "")
	if len(c.Sheets) != 2 || strings.Join(c.Sheets[0].Rows[1], "|") != "Jänner|1.234,50 €|12,5 %|23.12.2026" {
		t.Errorf("%+v", c)
	}
	if c = h.content(note("formel.xlsx"), ""); !c.Unset || strings.Join(c.Sheets[0].Rows[0], "|") != "1|2|ƒ" {
		t.Errorf("%+v", c)
	}
	if c = h.content(note("bericht.docx"), ""); !strings.Contains(c.Text, "# Bericht") || !strings.Contains(c.Text, "Größe") {
		t.Errorf("%+v", c)
	}
	pdf := note("zwei.pdf")
	one, two := h.content(pdf, "&seite=1"), h.content(pdf, "&seite=2")
	if one.Pages != 2 || one.PNG == "" || two.PNG == "" || one.PNG == two.PNG {
		t.Errorf("pages %d, %d and %d bytes", one.Pages, len(one.PNG), len(two.PNG))
	}
}
