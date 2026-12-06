package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestExcelParse(t *testing.T) {
	for _, c := range []struct {
		in     excelCell
		num    bool
		value  float64
		format string
		text   string
	}{
		{excelCell{T: "1.234,5", N: true}, true, 1234.5, "#,##0.0", ""},
		{excelCell{T: "250.000 €", N: true}, true, 250000, `#,##0 "€"`, ""},
		{excelCell{T: "-1.234,56 €", N: true}, true, -1234.56, `#,##0.00 "€"`, ""},
		{excelCell{T: "12,5 %", N: true}, true, 0.125, "0.0%", ""},
		{excelCell{T: "7", N: true}, true, 7, "#,##0", ""},
		{excelCell{T: "–", N: true}, false, 0, "", ""},
		{excelCell{T: "k. A.", N: true}, false, 0, "", "k. A."},
		{excelCell{T: "06.12.2026"}, true, 46362, "dd.mm.yyyy", ""},
		{excelCell{T: "06.12.2026, 12:00"}, true, 46362.5, "dd.mm.yyyy hh:mm", ""},
		{excelCell{T: "12.2026"}, true, 46357, "mm.yyyy", ""},
		{excelCell{T: "31.02.2026"}, false, 0, "", "31.02.2026"},
		// Text columns keep numbers as text (postcodes, numbers of accounts).
		{excelCell{T: "01234"}, false, 0, "", "01234"},
		{excelCell{T: "1.234,5"}, false, 0, "", "1.234,5"},
		{excelCell{T: "in Ordnung"}, false, 0, "", "in Ordnung"},
	} {
		v := excelParse(c.in)
		if v.IsNum != c.num || v.Number != c.value || v.Format != c.format || v.Text != c.text {
			t.Errorf("%+v: %+v", c.in, v)
		}
	}
}

func TestExcelSheetNames(t *testing.T) {
	used := map[string]bool{}
	got := []string{
		excelSheetName("Anträge: offen/zu [neu]", 0, used),
		excelSheetName("", 1, used),
		excelSheetName("anträge  offen zu  neu", 2, used),
		excelSheetName(strings.Repeat("Sehr lang ", 6), 3, used),
	}
	want := []string{"Anträge offen zu neu", "Tabelle 2", "anträge offen zu neu (2)", "Sehr lang Sehr lang Sehr lang S"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
	if excelCol(0) != "A" || excelCol(25) != "Z" || excelCol(26) != "AA" || excelCol(701) != "ZZ" {
		t.Error("column letters")
	}
}

var exportTables = []excelTable{
	{Name: "Anträge", Head: []string{"Kunde", "Betrag", "Eingang", "Zins", "PLZ", "Status"}, Rows: [][]excelCell{
		{{T: "Steiner KG"}, {T: "250.000 €", N: true}, {T: "06.12.2026"}, {T: "3,25 %", N: true}, {T: "01234"}, {T: "in Ordnung"}},
		{{T: "Müller & Söhne <GmbH>"}, {T: "1.250,50 €", N: true}, {T: "–"}, {T: "–", N: true}, {T: "80331"}, {T: "kritisch"}},
	}, Foot: []excelCell{{T: "Summe"}, {T: "251.250,50 €", N: true}, {}, {}, {}, {}}},
	{Name: "", Head: []string{"Monat", "Anzahl"}, Rows: [][]excelCell{{{T: "11.2026"}, {T: "12", N: true}}}},
}

// The workbook: one sheet per table, numbers and dates as numbers with a format, text as text.
func TestWriteXLSX(t *testing.T) {
	var buf bytes.Buffer
	if err := writeXLSX(&buf, exportTables); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		r.Close()
		files[f.Name] = string(data)
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml",
		"xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if files[name] == "" {
			t.Fatalf("missing %s", name)
		}
	}
	if !strings.Contains(files["xl/workbook.xml"], `<sheet name="Anträge" sheetId="1"`) || !strings.Contains(files["xl/workbook.xml"], `<sheet name="Tabelle 2" sheetId="2"`) {
		t.Errorf("sheets: %s", files["xl/workbook.xml"])
	}
	s1 := files["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" t="inlineStr" s="1"><is><t xml:space="preserve">Kunde</t></is></c>`,
		`<c r="B2" s="2"><v>250000</v></c>`,
		`<c r="C2" s="3"><v>46362</v></c>`,
		`<c r="D2" s="4"><v>0.0325</v></c>`,
		`<c r="E2" t="inlineStr"><is><t xml:space="preserve">01234</t></is></c>`,
		`Müller &amp; Söhne &lt;GmbH&gt;`,
		`<c r="A4" t="inlineStr" s="1">`, // »Summe« bold
		`state="frozen"`,
	} {
		if !strings.Contains(s1, want) {
			t.Errorf("sheet1 lacks %s:\n%s", want, s1)
		}
	}
	if strings.Contains(s1, `r="C3"`) || strings.Contains(s1, `r="D3"`) {
		t.Errorf("an empty value is no cell: %s", s1)
	}
	st := files["xl/styles.xml"]
	for _, want := range []string{`formatCode="#,##0 &quot;€&quot;"`, `formatCode="dd.mm.yyyy"`, `formatCode="0.00%"`, `formatCode="mm.yyyy"`} {
		if !strings.Contains(st, want) {
			t.Errorf("styles lack %s: %s", want, st)
		}
	}
	for name, body := range files {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			if err := xmlWellFormed(body); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if err := writeXLSX(io.Discard, nil); err == nil {
		t.Error("no table, no file")
	}
	// Read back by openpyxl, where it is installed: the types Excel will see.
	py := "python3"
	if p := filepath.Join(os.Getenv("HOME"), ".config", "opencode", "python-env", "venv", "bin", "python"); exists(p) {
		py = p
	}
	if exec.Command(py, "-c", "import openpyxl").Run() != nil {
		t.Log("openpyxl not installed: read back skipped")
		return
	}
	file := filepath.Join(t.TempDir(), "t.xlsx")
	os.WriteFile(file, buf.Bytes(), 0o644)
	out, err := exec.Command(py, "-c", `import sys, openpyxl
wb = openpyxl.load_workbook(sys.argv[1])
ws = wb["Anträge"]
print(wb.sheetnames, type(ws["B2"].value).__name__, ws["B2"].number_format, ws["C2"].value.isoformat(), ws["C2"].number_format,
      ws["D2"].value, ws["E2"].value, ws["A3"].value, ws["B4"].value, ws["A1"].font.b, wb["Tabelle 2"]["A2"].value.isoformat())`, file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	want := `['Anträge', 'Tabelle 2'] int #,##0 "€" 2026-12-06T00:00:00 dd.mm.yyyy 0.0325 01234 Müller & Söhne <GmbH> 251250.5 True 2026-11-01T00:00:00`
	if strings.TrimSpace(string(out)) != want {
		t.Errorf("openpyxl:\n%s\nwant\n%s", out, want)
	}
}

func xmlWellFormed(s string) error {
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		_, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// board/excel: the file lands in Downloads under the title; »Öffnen« knows only files written here.
func TestBoardExcelAPI(t *testing.T) {
	d := newDevice(t)
	srv, err := newAppServer(d.env())
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string, body any) (int, map[string]any) {
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/%s", srv.port, path), bytes.NewReader(data))
		req.Header.Set("X-Token", srv.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if code, out := call("board/excel", map[string]any{"title": "Kredite", "tables": []any{}}); code != 400 || out["error"] != "Keine Tabelle." {
		t.Errorf("no tables: %d %v", code, out)
	}
	code, out := call("board/excel", map[string]any{"title": "Kreditanträge: Dezember", "tables": exportTables})
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	name, _ := out["name"].(string)
	if !regexp.MustCompile(`^Kreditanträge Dezember \d{4}-\d{2}-\d{2}\.xlsx$`).MatchString(name) {
		t.Errorf("name: %q", name)
	}
	if _, err := os.Stat(filepath.Join(d.home, "Downloads", name)); err != nil {
		t.Fatal(err)
	}
	_, again := call("board/excel", map[string]any{"title": "Kreditanträge: Dezember", "tables": exportTables})
	if again["name"] != strings.TrimSuffix(name, ".xlsx")+" (2).xlsx" {
		t.Errorf("second file: %v", again)
	}
	left, _ := filepath.Glob(filepath.Join(d.home, "Downloads", ".brain-*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if code, _ := call("board/excel-open", map[string]any{"id": "999"}); code != 404 {
		t.Errorf("open unknown: %d", code)
	}
	// Larger than an ordinary request (512 KB): still taken.
	big := excelTable{Name: "Viele", Head: []string{"Text"}}
	for i := 0; i < 20000; i++ {
		big.Rows = append(big.Rows, []excelCell{{T: fmt.Sprintf("Zeile %d mit etwas Text", i)}})
	}
	if code, out := call("board/excel", map[string]any{"title": "Viele", "tables": []excelTable{big}}); code != 200 {
		t.Errorf("large: %d %v", code, out)
	}
}
