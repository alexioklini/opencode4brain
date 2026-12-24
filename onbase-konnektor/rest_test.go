package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for the program when readPDF starts it.
func TestMain(m *testing.M) {
	if os.Getenv("ONBASE_TEST_PDF") == "1" {
		if cmdPDF(os.Args[2:], os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	real := pdfCommand
	pdfCommand = func(ctx context.Context, args ...string) (*exec.Cmd, error) {
		cmd, err := real(ctx, args...)
		if err == nil {
			cmd.Env = append(os.Environ(), "ONBASE_TEST_PDF=1")
		}
		return cmd, err
	}
	os.Exit(m.Run())
}

var (
	day1 = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	at10 = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	at11 = time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC)
)

// bankDB answers like a small OnBase: document 900001 (contract, revision 1, in a workflow) with its
// keywords, a group and a multi-instance group.
func bankDB() *fakeDB {
	db := &fakeDB{user: "anna", password: "Geheim-ä1"}
	db.answer = func(q string, args []any) ([]string, [][]any) {
		has := func(s string) bool { return strings.Contains(q, s) }
		first := func() any {
			if len(args) > 0 {
				return args[0]
			}
			return nil
		}
		switch {
		case has("FROM sys.tables t JOIN sys.columns"):
			return []string{"name", "name"}, [][]any{{"keyitem777", "itemnum"}, {"keyxitem12", "itemnum"}, {"keytable12", "keywordnum"},
				{"keygroupdata31", "itemnum"}, {"keygroupdata31", "kg778"}, {"keyrecorddata32", "recordnum"}, {"keyrecorddata32", "kg779"}, {"keyrecorddata32", "kg780"},
				{"keyrecorddata32", "kgcs780"}, {"workitemlc", "contentnum"}, {"wflog", "wfcontenttype"}}
		case has("FROM hsi.keytypetable WHERE"):
			all := [][]any{{int64(777), "Kundennummer", int64(10)}, {int64(778), "Betrag", int64(3)}, {int64(779), "Fällig", int64(4)}, {int64(780), "ISIN", int64(13)}, {int64(12), "Bemerkung", int64(12)}}
			for _, row := range all {
				if first() == row[0] || first() == row[1] {
					return []string{"keytypenum", "keytype", "datatype"}, [][]any{row}
				}
			}
			return []string{"keytypenum", "keytype", "datatype"}, nil
		case has("RTRIM(k.keytype), k.datatype FROM hsi.keytypetable k WHERE"):
			return []string{"n", "k", "d"}, [][]any{{int64(778), "Betrag", int64(3)}, {int64(779), "Fällig", int64(4)}, {int64(780), "ISIN", int64(13)}}
		case has("AS keyword, k.datatype FROM hsi.keytypetable k"):
			return []string{"number", "keyword", "datatype"}, [][]any{{int64(778), "Betrag", int64(3)}, {int64(777), "Kundennummer", int64(10)}}
		case has("AS keyword, k.datatype, RTRIM(d.itemtypename)"):
			return []string{"number", "keyword", "datatype", "doctype"}, [][]any{{int64(777), "Kundennummer", int64(10), "Vertrag"}}
		case has("FROM hsi.keywordset"):
			return []string{"n", "name"}, [][]any{{int64(31), "Konditionen"}, {int64(32), "Positionen"}}
		case has("AS g WHERE EXISTS"):
			return []string{"g"}, [][]any{{int64(31)}, {int64(32)}}
		case has("FROM hsi.keygroupdata31 kg WHERE kg.itemnum = ?"):
			return []string{"r", "a"}, [][]any{{int64(0), "1500.00"}}
		case has("FROM hsi.keyrecorddata32 kg WHERE kg.itemnum = ?"):
			return []string{"r", "a", "b"}, [][]any{{int64(1), "2026-12-01", "AT0000A1"}, {int64(2), "2027-01-01", "AT0000B2"}}
		case has("SELECT kv.itemnum, ") && has(" IN ("):
			return []string{"itemnum", "v"}, [][]any{{int64(900001), "100001"}, {int64(900001), "100002"}}
		case has("SELECT kg.itemnum, "):
			return []string{"itemnum", "v"}, [][]any{{int64(900001), "1500.00"}}
		case has("AS active"):
			return []string{"active", "documents"}, [][]any{{int64(1), int64(4)}}
		case has("WITH docs AS (SELECT i.itemnum FROM"):
			return []string{"value", "documents", "total"}, [][]any{{"100001", int64(2), "3000.00"}, {"100002", int64(1), "1500.50"}}
		case has("AS total, COUNT("):
			return []string{"total", "n"}, [][]any{{"4500.50", int64(3)}}
		case has("COUNT(*) AS documents, MAX"):
			return []string{"doctype", "documents", "newest", "oldest"}, [][]any{{"Vertrag", int64(3), day1, day1}, {"Ausweis", int64(2), day1, day1}}
		case has("i.usernum AS stored_by_number\nFROM") || has("AS stored_by_number\nFROM hsi.itemdata i JOIN hsi.doctype d ON d.itemtypenum = i.itemtypenum\nLEFT JOIN"):
			cols := []string{"itemnum", "title", "doctype", "doctype_number", "doctype_group", "document_date", "stored", "stored_by", "status", "revision", "stored_by_number"}
			if first() != int64(900001) && first() != int64(900016) {
				return cols, nil
			}
			status := int64(0)
			if first() == int64(900016) {
				status = 16
			}
			return cols, [][]any{{first(), "Depotvertrag Muster  ", "Vertrag", int64(185), "Kunden", day1, at10, "MAIER", status, int64(1), int64(7)}}
		case has("FROM hsi.itemdata i JOIN hsi.doctype d") && has("AS file_type,"):
			return []string{"itemnum", "doctype", "title", "document_date", "stored", "file_type", "doctype_number", "stored_by_number", "group_number"},
				[][]any{{int64(900001), "Vertrag", "Depotvertrag Muster", day1, at10, "PDF", int64(185), int64(7), int64(3)}}
		case has("FROM hsi.itemtypexkeyword x\n"):
			return []string{"n", "k", "d"}, [][]any{{int64(777), "Kundennummer", int64(10)}, {int64(12), "Bemerkung", int64(12)}, {int64(778), "Betrag", int64(3)}}
		case has(" AS kt, "):
			return []string{"kt", "v"}, [][]any{{int64(777), "100001"}, {int64(777), "100002"}, {int64(12), "Wie besprochen"}}
		case has("AS notes"):
			cols := []string{"page", "file_type", "extension", "bytes", "pages", "notes", "disk_group", "file_type_number"}
			if has("p.docrevnum = 0") {
				return cols, [][]any{{int64(0), "PDF", "pdf", int64(9), int64(1), int64(0), "DG", int64(16)}, {int64(1), "PDF", "pdf", int64(9), int64(1), int64(2), "DG", int64(16)}}
			}
			return cols, [][]any{{int64(0), "PDF", "pdf", int64(9), int64(1), int64(1), "DG", int64(16)}}
		case has("AS files FROM"):
			return []string{"revision", "files"}, [][]any{{int64(0), int64(2)}, {int64(1), int64(1)}}
		case has("pp.lastuseddrive"):
			return []string{"drive", "path", "ext", "mime", "kind", "compress", "size"}, [][]any{{`\\srv\share\DATA`, `\V1\2\3.pdf`, "pdf", "application/pdf", "PDF", int64(0), int64(40)}}
		case has("FROM hsi.wflog w JOIN hsi.lifecycle"):
			return []string{"workflow", "queue", "entered", "entered_by", "left_at", "left_by", "next_queue", "hours", "workflow_number", "queue_number", "moved_in_by_number", "moved_on_by_number"},
				[][]any{{"Kontoeröffnung", "Prüfung", at10, "MAIER", at11, "HUBER", "Freigabe", "1.5", int64(101), int64(201), int64(7), int64(8)},
					{"Kontoeröffnung", "Freigabe", at11, "HUBER", nil, nil, "(still here)", "3.0", int64(101), int64(202), int64(8), int64(0)}}
		case has("FROM hsi.itemlc x") && !has("days_waiting"):
			return []string{"workflow", "queue", "since"}, [][]any{{"Kontoeröffnung", "Freigabe", at11}}
		case has("days_waiting"):
			return []string{"itemnum", "doctype", "title", "workflow", "queue", "in_queue_since"}, [][]any{{int64(900001), "Vertrag", "Depotvertrag Muster", "Kontoeröffnung", "Freigabe", at11}}
		case has("WITH docs AS"):
			return []string{"itemnum", "doctype", "title", "workflow", "status", "waiting_in", "last_queue", "started", "last_movement", "steps"},
				[][]any{{int64(900001), "Vertrag", "Depotvertrag Muster", "Kontoeröffnung", "open", "Freigabe", "Freigabe", at10, at11, int64(2)}}
		case has("avg_hours_in_queue"):
			return []string{"workflow", "queue", "in_queue_now", "oldest_waiting_since", "entries_since", "avg_hours_in_queue"}, [][]any{{"Kontoeröffnung", "Prüfung", int64(0), nil, int64(4), []byte("1.5")}}
		case has("wftransactionlog"):
			return []string{"at", "workflow", "queue", "step", "step_type", "by_user", "message"}, [][]any{{at10, "Kontoeröffnung", "Prüfung", "Mail senden", int64(32), "MAIER", nil}}
		case has("x.seqnum AS sequence"):
			return []string{"number", "queue", "workflow_number", "workflow", "sequence"}, [][]any{{int64(202), "Freigabe", int64(101), "Kontoeröffnung", int64(2)}}
		case has("FROM hsi.lifecycle"):
			if first() == int64(5) || has("IN (5)") {
				return []string{"number", "workflow"}, nil
			}
			return []string{"number", "workflow"}, [][]any{{int64(101), "Kontoeröffnung"}}
		case has("AS doctype_group,\n d.itemtypegroupnum"):
			return []string{"number", "doctype", "doctype_group", "group_number"}, [][]any{{int64(185), "Vertrag", "Kunden", int64(3)}}
		case has("FROM hsi.itemtypegroup g\n"):
			return []string{"number", "doctype_group"}, [][]any{{int64(3), "Kunden"}}
		case has("FROM hsi.filetype ft\n"):
			return []string{"number", "file_type"}, [][]any{{int64(16), "PDF"}}
		}
		return []string{"N"}, [][]any{{int64(1)}}
	}
	return db
}

func (f *fakeDB) last(t *testing.T, part string) (string, []any) {
	t.Helper()
	for i := len(f.asked) - 1; i >= 0; i-- {
		if strings.Contains(f.asked[i], part) {
			return f.asked[i], f.args[i]
		}
	}
	t.Fatalf("no query with %q", part)
	return "", nil
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%q not in:\n%s", w, text)
		}
	}
}

func withRest(change func(m map[string]any)) func(m map[string]any) {
	return func(m map[string]any) {
		m["rest"].(map[string]any)["aktiv"] = true
		m["onbase"].(map[string]any)["inhalte_lesen"] = true
		if change != nil {
			change(m)
		}
	}
}

// ask: one REST call; the answer's body as text, its status and headers.
func (c client) ask(method, path, body string) (string, int, http.Header) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.url+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	for k, v := range c.hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return string(data), resp.StatusCode, resp.Header
}

var annaHeader = map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "Geheim-ä1"}

func startRest(t *testing.T, change func(m map[string]any)) (*fakeDB, *bytes.Buffer, client) {
	db := bankDB()
	logs, url := startService(t, testConfig(t, withRest(change)), db)
	return db, logs, client{t, url, annaHeader}
}

// rawPDF puts objects 1, 2, … (1 the catalogue) into a valid file.
func rawPDF(objects ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var at []int
	for i, o := range objects {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, x)
	return b.Bytes()
}

func stream(s string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s)
}

// testPDF: two lines of text per page ("" an empty page).
func testPDF(pages ...string) []byte {
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 4+2*i)
	}
	o := []string{"<< /Type /Catalog /Pages 2 0 R >>", fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	for i, p := range pages {
		s := ""
		if p != "" {
			s = "BT /F1 12 Tf 50 700 Td (" + p + ") Tj 0 -20 Td (Zeile zwei) Tj ET"
		}
		o = append(o, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i), stream(s))
	}
	return rawPDF(o...)
}

// Word and browsers write composite fonts, two bytes per character with widths of their own: letters
// moved closer together stay one word, a gap without a blank still parts two, a column gets a tab.
func TestPDFCompositeFont(t *testing.T) {
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfrange <0041> <007A> <0041> endbfrange endcmap end end"
	data := rawPDF("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [4 0 R] /Count 1 >>",
		"<< /Type /Font /Subtype /Type0 /BaseFont /AAAAAA+X /Encoding /Identity-H /DescendantFonts [6 0 R] /ToUnicode 7 0 R >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> /XObject << /X 8 0 R >> >> /Contents 5 0 R >>",
		stream("BT /F1 12 Tf 50 700 Td [<0056> 80 <00650072> -300 <00490068> -4000 <0041>] TJ ET /X Do"),
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /AAAAAA+X /DW 500 /W [65 [660] 86 86 670 101 [560]] >>", stream(cmap),
		"<< /Type /XObject /Subtype /Form /BBox [0 0 595 842] /Matrix [1 0 0 1 0 -50] /Resources << /Font << /F1 3 0 R >> >> /Length 45 >>\nstream\nBT /F1 12 Tf 50 700 Td <0056006500720065> Tj ET\nendstream")
	ans, err := readPDF(t.Context(), data, 1, 1000)
	if err != nil || len(ans.Texts) != 1 || ans.Texts[0] != "Ver Ih\tA\nVere" {
		t.Errorf("%q %v", ans.Texts, err)
	}
}

func setFile(t *testing.T, data []byte) {
	old := readFile
	t.Cleanup(func() { readFile = old })
	readFile = func(_ string, max int) ([]byte, error) { return data[:min(len(data), max+1)], nil }
}

// ---- the tools ----------------------------------------------------------------------------------

func TestSearchWithSeveralKeywords(t *testing.T) {
	db, _, anna := startRest(t, nil)
	args := map[string]any{"keyword": "Betrag", "value": "1.000", "value_to": "2.000,50 €", "doctype": "Vertrag",
		"also": []any{map[string]any{"keyword": "ISIN", "value": "at0000*"}}, "customer": "100001", "sort": "oldest", "skip": 200, "show": "Kundennummer, Betrag, title"}
	text, isErr := anna.tool("onbase_search", args)
	if isErr {
		t.Fatal(text)
	}
	contains(t, text, "Keyword: Betrag, ISIN\nitemnum\tdoctype\ttitle\tdocument_date\tstored\tfile_type\tKundennummer\tBetrag\tISIN\n900001", "\t100001; 100002\t1500.00\t1500.00\n(1 row)")
	q, a := db.last(t, "OUTER APPLY (SELECT TOP 1 ft.filetypestr")
	contains(t, q, "EXISTS (SELECT 1 FROM hsi.keygroupdata31 kg WHERE kg.itemnum = i.itemnum AND kg.kg778 >= ? AND kg.kg778 <= ?)",
		"EXISTS (SELECT 1 FROM hsi.keyrecorddata32 kg WHERE kg.itemnum = i.itemnum AND kg.kg780 LIKE ?)", "hsi.keyitem777 kv", "d.itemtypename LIKE ?",
		"ORDER BY i.itemdate, i.itemnum OFFSET 200 ROWS FETCH NEXT 201 ROWS ONLY")
	if strings.Contains(q, "TOP (") || strings.Count(q, "?") != len(a) || fmt.Sprint(a) != "[%Vertrag% 1000 2000.5 AT0000% 100001]" {
		t.Error(a, q)
	}
	args["count"] = true
	text, _ = anna.tool("onbase_search", args)
	contains(t, text, "Keyword: Betrag, ISIN\ndoctype\tdocuments\tnewest\toldest\nVertrag\t3\t", "keyword\tsum\tvalues\nBetrag\t4500.50\t3\n(1 row)")
	if q, a := db.last(t, "AS total"); strings.Count(q, "?") != len(a) || !strings.Contains(q, "SUM(kg.kg778)") {
		t.Error(a, q)
	}

	for _, args := range []map[string]any{{"per": "Kundennummer"}, {"keyword": "Kundennummer", "count": true}} {
		args["doctype"], args["show"] = "Vertrag", []any{"Betrag"}
		text, _ = anna.tool("onbase_search", args)
		contains(t, text, "Keyword: per Kundennummer, total of Betrag\nvalue\tdocuments\ttotal\n100001\t2\t3000.00\n100002\t1\t1500.50\n(2 rows)")
	}
	n := len(db.asked)
	for want, args := range map[string]map[string]any{
		"Give a keyword": {}, "needs a value": {"keyword": "x", "value_to": "9"}, "match is": {"keyword": "x", "value": "1", "match": "fuzzy"},
		"also is a list": {"also": "x"}, "Every entry of also": {"also": []any{map[string]any{}}}, "sort is": {"doctype": "x", "sort": "title"}, "skip must": {"doctype": "x", "skip": "a"}} {
		if text, isErr := anna.tool("onbase_search", args); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %s", want, text)
		}
	}
	if len(db.asked) != n {
		t.Error("refused calls reached the database")
	}
}

// Data type 12 is the dual table with capitals to search and a second column as written (Hyland's
// Database Reporting Guide); until 1.0.2 it was looked for in keyitem<n>, which does not exist then.
func TestMixedCaseKeyword(t *testing.T) {
	k := keyword{num: 12, name: "Bemerkung", datatype: 12}
	cond, args, err := k.exists("hsi", "Müller", "")
	if err != nil || !strings.Contains(cond, "hsi.keyxitem12 kx JOIN hsi.keytable12 kt") || args[0] != "MÜLLER" {
		t.Error(cond, args, err)
	}
	if p, _ := k.places("hsi"); p[0].shown != "COALESCE(kt.keyvaluecharcs, kt.keyvaluechar)" {
		t.Error(p)
	}
}

func TestDocumentWithGroups(t *testing.T) {
	db, _, anna := startRest(t, nil)
	text, _ := anna.tool("onbase_document", map[string]any{"itemnum": 900001})
	contains(t, text, "Kundennummer\t100001\nKundennummer\t100002\nBemerkung\tWie besprochen\nBetrag\t1500.00\n",
		"Keyword group Positionen (each line belongs together)\nFällig\tISIN\n2026-12-01\tAT0000A1\n2027-01-01\tAT0000B2\n(2 rows)", "notes\tdisk_group", "This is revision 1; older ones: 0 to 0.")
	if q, _ := db.last(t, " AS kt, "); strings.Contains(q, "keyitem778") { // Betrag has no table of its own here
		t.Error(q)
	}
	text, _ = anna.tool("onbase_keywords", nil)
	contains(t, text, "number\tkeyword\tdatatype\tkeyword_group\n778\tBetrag\tcurrency\tKonditionen\n777\tKundennummer\ttext\t\n")
	text, _ = anna.tool("onbase_document_workflow", map[string]any{"itemnum": 900001})
	contains(t, text, "workflow\tqueue\tentered\tentered_by\tleft_at\tleft_by\tnext_queue\thours\n", "Kontoeröffnung\tFreigabe\t2026-11-02 11:30:00\tHUBER\tNULL\tNULL\t(still here)\t3.0")
	q, a := db.last(t, "FROM hsi.itemlc x")
	contains(t, q, "UNION ALL", "hsi.workitemlc x", "x.wfcontenttype = 1 AND x.contentnum = ?")
	if len(a) != 2 {
		t.Error(a)
	}
	anna.tool("onbase_workflow_queue", map[string]any{"workflow": "Konto", "min_days": 5, "queue": "frei"})
	q, a = db.last(t, "days_waiting")
	contains(t, q, "w.entrytime <= DATEADD(day, ?, GETDATE())", "w.wfcontenttype NOT IN (2, 3)")
	if strings.Count(q, "?") != len(a) || a[len(a)-1] != int64(-5) {
		t.Error(a, q)
	}
}

// Measured 24.12.2026 with three models: they looked types and keywords up before every search. A part of a
// name is enough when only one fits, and what fits nothing is answered with the names there are.
func TestNamesMayBePartial(t *testing.T) {
	db := bankDB()
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "k.keytype LIKE ?") {
			var out [][]any
			for _, row := range [][]any{{int64(778), "Betrag", int64(3)}, {int64(777), "Kundennummer", int64(10)}, {int64(781), "Kundenname", int64(10)}} {
				if part := strings.ToLower(strings.Trim(args[0].(string), "%")); strings.Contains(strings.ToLower(row[1].(string)), part) {
					out = append(out, row)
				}
			}
			return []string{"number", "keyword", "datatype"}, out
		}
		if strings.Contains(q, "d.itemtypename LIKE ?") && args[len(args)-1] == "%invoice%" || strings.Contains(q, "s.statename LIKE ?") {
			return []string{"number"}, nil
		}
		return was(q, args)
	}
	_, url := startService(t, testConfig(t, nil), db)
	anna := client{t, url, annaHeader}
	text, isErr := anna.tool("onbase_search", map[string]any{"keyword": "nummer", "value": "100001"})
	if isErr {
		t.Error(text)
	}
	contains(t, text, "Keyword: Kundennummer\n", "(1 row)\n\nKeywords (keyword\tvalue)\nKundennummer\t100001\n")
	for _, x := range []struct {
		tool, want string
		args       map[string]any
	}{
		{"onbase_search", "Several keywords fit \"kunden\": »Kundennummer«, »Kundenname«. Name one.", map[string]any{"keyword": "kunden", "value": "x"}},
		{"onbase_search", "No keyword \"vendor\". There are: »Betrag«, »Kundennummer«.", map[string]any{"keyword": "vendor", "value": "x"}},
		{"onbase_search", "No keyword \"costcenter\". There are: »Betrag«, »Kundennummer«.\nNo document type \"invoice\". There are: »Vertrag«.", map[string]any{"keyword": "costcenter", "value": "1", "doctype": "invoice"}},
		{"onbase_search", "No document type \"invoice\". There are: »Vertrag«.", map[string]any{"doctype": "invoice"}},
		{"onbase_workflow_queue", "No queue \"approval\" in Kontoeröffnung. There are: »Freigabe«.", map[string]any{"workflow": "Konto", "queue": "approval"}},
	} {
		if text, isErr := anna.tool(x.tool, x.args); !isErr || text != x.want {
			t.Errorf("%s\n%s", text, x.want)
		}
	}
	text, isErr = anna.tool("onbase_search", map[string]any{"value": "Muster", "doctype": "Vertrag", "show": []any{"costcenter", "Betrag"}})
	if isErr {
		t.Error(text)
	}
	contains(t, text, "Keyword: title\n", "\tBetrag\n900001", "Not shown: No keyword \"costcenter\". This document type has: »Kundennummer«.")
	if q, a := db.last(t, "i.itemname LIKE ?"); a[len(a)-1] != "%Muster%" {
		t.Error(a, q)
	}
	text, _ = anna.tool("onbase_customer_documents", map[string]any{"customer": "1", "doctype": "invoice"})
	contains(t, text, "900001", "No document type is called \"invoice\": these have it in their title.")
	if text, _ = anna.tool("onbase_search", map[string]any{"value": "Muster"}); !strings.HasSuffix(text, "Keywords: »Betrag«, »Kundennummer«.") {
		t.Error(text)
	}
	// a name in the place of the keyword, and a value that is only the beginning
	text, _ = anna.tool("onbase_search", map[string]any{"keyword": "Muster GmbH", "doctype": "Vertrag"})
	contains(t, text, "Keyword: title\n")
	if text, _ = anna.tool("onbase_search", map[string]any{"keyword": "Betrag", "doctype": "Vertrag"}); !strings.Contains(text, "needs a value") {
		t.Error(text)
	}
	partial := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "AS file_type,") && !strings.Contains(q, "LIKE") {
			return []string{"itemnum"}, nil
		}
		return partial(q, args)
	}
	text, _ = anna.tool("onbase_search", map[string]any{"keyword": "Kundennummer", "value": "Muster"})
	contains(t, text, "Keyword: Kundennummer (starts with the value)\n", "900001")
	if text, _ = anna.tool("onbase_search", map[string]any{"keyword": "Kundennummer", "value": "Muster", "match": "exact"}); !strings.Contains(text, "(0 rows)") {
		t.Error(text)
	}
	db.answer = partial
	if text, isErr := anna.tool("onbase_columns", map[string]any{"table": "hsi.itemdata"}); isErr {
		t.Error(text)
	}
}

func TestFreeQueriesAreOff(t *testing.T) {
	if c, err := parseConfig([]byte(`{"sql": {"server": "s", "datenbank": "OnBase"}}`)); err != nil || *c.OnBase.FreieAbfragen {
		t.Error("on by default", err)
	}
	_, _, anna := startRest(t, func(m map[string]any) { m["onbase"].(map[string]any)["freie_abfragen"] = false })
	if text, _ := anna.tool("onbase_guide", nil); strings.Contains(text, "hsi.") && wissenFile("bank.md") == "" || !strings.Contains(text, "no free SQL") {
		t.Error(text)
	}
	data, _ := json.Marshal(anna.call("tools/list", nil))
	if n := strings.Count(string(data), `"inputSchema"`); n != 13 || strings.Contains(string(data), `"onbase_query"`) {
		t.Error(n)
	}
	if out := anna.call("tools/call", map[string]any{"name": "onbase_query", "arguments": map[string]any{"sql": "SELECT 1 AS a FROM hsi.x"}}); out["error"] == nil {
		t.Error("onbase_query although off")
	}
}

func TestPDFText(t *testing.T) {
	db, _, anna := startRest(t, func(m map[string]any) { m["grenzen"].(map[string]any)["text_max"] = 160 })
	read := func(data []byte, args map[string]any) (string, bool) {
		setFile(t, data)
		a := map[string]any{"itemnum": 900001}
		for k, v := range args {
			a[k] = v
		}
		return anna.tool("onbase_document_text", a)
	}
	long := strings.TrimSpace(strings.Repeat("Wort ", 25))
	text, isErr := read(testPDF("Vertrag mit Anna Muster", long, "Schluss"), nil)
	if isErr || text != "Document 900001, page 0 (PDF, PDF pages 1–1 of 3)\n\nVertrag mit Anna Muster\nZeile zwei\n(… the PDF goes on: call again with pdf_page 2)" {
		t.Error(text)
	}
	text, _ = read(testPDF("a", long, "Schluss"), map[string]any{"pdf_page": 2, "revision": 0})
	contains(t, text, "Document 900001, revision 0, page 0 (PDF, PDF pages 2–3 of 3)", "Schluss\nZeile zwei")
	if q, _ := db.last(t, "pp.lastuseddrive"); !strings.Contains(q, "p.docrevnum = 0") {
		t.Error(q)
	}
	for want, x := range map[string][]byte{"probably a scan": testPDF("", ""), "protected or damaged": []byte("%PDF-1.4 kaputt"), "not a readable PDF": {0x1f, 0x8b, 8, 0, 1},
		"has only 1 pages": testPDF("a")} {
		a := map[string]any{}
		if strings.HasPrefix(want, "has") {
			a["pdf_page"] = 9
		}
		if text, isErr := read(x, a); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %s", want, text)
		}
	}
}

func TestKeywordsetHoldsPasswords(t *testing.T) {
	for _, q := range []string{"SELECT * FROM hsi.keywordset", "SELECT connectstring FROM hsi.keywordset", "SELECT l.* FROM hsi.lifecycle l"} {
		if _, err := readOnly(q); err == nil {
			t.Error("taken:", q)
		}
	}
	if !secretColumn([]string{"ConnectString"}) {
		t.Error("connectstring handed out")
	}
}

// ---- REST ---------------------------------------------------------------------------------------

func TestRestIsOffByDefault(t *testing.T) {
	db := bankDB()
	_, url := startService(t, testConfig(t, nil), db)
	if _, code, _ := (client{t, url, annaHeader}).ask("GET", "/onbase/core/document-types", ""); code != 404 || len(db.asked) != 0 {
		t.Error(code)
	}
}

func TestRestReads(t *testing.T) {
	db, logs, anna := startRest(t, nil)
	for _, x := range []struct{ path, want string }{
		{"/onbase/core/document-types", `{"items":[{"documentTypeGroupId":"3","id":"185","name":"Vertrag","systemName":"Vertrag"}]}`},
		{"/onbase/core/document-types/185", `{"documentTypeGroupId":"3","id":"185","name":"Vertrag","systemName":"Vertrag"}`},
		{"/onbase/core/document-types/185/keyword-type-groups", `{"items":[{"keywordTypes":[{"id":"777"}]}]}`},
		{"/onbase/core/document-type-groups", `{"items":[{"id":"3","name":"Kunden","systemName":"Kunden"}]}`},
		{"/onbase/core/document-type-groups/3/document-types", `{"items":[{"documentTypeGroupId":"3","id":"185","name":"Vertrag","systemName":"Vertrag"}]}`},
		{"/onbase/core/keyword-types", `{"items":[{"dataType":"Currency","id":"778","name":"Betrag","systemName":"Betrag"},{"alphanumericSettings":{"storageOptions":"SingleTable"},"dataType":"Alphanumeric","id":"777","name":"Kundennummer","systemName":"Kundennummer"}]}`},
		{"/onbase/core/keyword-type-groups", `{"items":[{"id":"31","name":"Konditionen","storageType":"SingleInstance","systemName":"Konditionen"},{"id":"32","name":"Positionen","storageType":"MultiInstance","systemName":"Positionen"}]}`},
		{"/onbase/core/keyword-type-groups/32/keyword-types", `{"items":[{"id":"779"},{"id":"780"}]}`},
		{"/onbase/core/file-types?id=16", `{"items":[{"id":"16","name":"PDF","systemName":"PDF"}]}`},
		{"/onbase/core/documents?id=900001&id=5", `{"items":[{"createdByUserId":"7","documentDate":"2026-11-02","id":"900001","name":"Depotvertrag Muster","status":"Active","storedDate":"2026-11-02T10:00:00","typeId":"185"}]}`},
		{"/onbase/core/documents/900016", `{"createdByUserId":"7","documentDate":"2026-11-02","id":"900016","name":"Depotvertrag Muster","status":"Deleted","storedDate":"2026-11-02T10:00:00","typeId":"185"}`},
		{"/onbase/core/documents/900001/keywords", `{"items":[{"keywords":[{"typeId":"777","values":[{"value":"100001"},{"value":"100002"}]},{"typeId":"12","values":[{"value":"Wie besprochen"}]}]},{"keywords":[{"typeId":"778","values":[{"value":"1500.00"}]}],"typeGroupId":"31"},{"groupId":"1","keywords":[{"typeId":"779","values":[{"value":"2026-12-01"}]},{"typeId":"780","values":[{"value":"AT0000A1"}]}],"typeGroupId":"32"},{"groupId":"2","keywords":[{"typeId":"779","values":[{"value":"2027-01-01"}]},{"typeId":"780","values":[{"value":"AT0000B2"}]}],"typeGroupId":"32"}]}`},
		{"/onbase/core/documents/900001/revisions", `{"items":[{"id":"0","revisionNumber":0},{"id":"1","revisionNumber":1}]}`},
		{"/onbase/core/documents/900001/revisions/0/renditions", `{"items":[{"fileTypeId":"16","noteCount":2,"pageCount":2}]}`},
		{"/onbase/workflow/life-cycles/101", `{"id":"101","name":"Kontoeröffnung","systemName":"Kontoeröffnung"}`},
		{"/onbase/workflow/life-cycles/101/status?since=2026-10-01", `{"items":[{"averageHours":1.5,"entriesSince":4,"queueName":"Prüfung","workItemCount":0}],"since":"2026-10-01"}`},
		{"/onbase/workflow/queues?lifeCycleId=101", `{"items":[{"id":"202","lifeCycleId":"101","name":"Freigabe","sequence":2,"systemName":"Freigabe"}]}`},
		{"/onbase/workflow/work-items/locations?workItemType=Document&id=900001", `{"items":[{"lifeCycleId":"101","queueId":"202"}]}`},
		{"/onbase/workflow/work-items/history?workItemType=Document&id=900001&queueId=201", `{"items":[{"entryDate":"2026-11-02T10:00:00","entryUserId":"7","exitDate":"2026-11-02T11:30:00","exitUserId":"8","lifeCycleId":"101","queueId":"201"}]}`},
		{"/onbase/workflow/work-items/history?workItemType=Document&id=900001&startDate=2026-11-03", `{"items":[]}`},
		{"/onbase/workflow/work-items/actions?workItemType=Document&id=900001", `{"items":[{"lifeCycleName":"Kontoeröffnung","logDate":"2026-11-02T10:00:00","objectName":"Mail senden","objectType":32,"queueName":"Prüfung","userName":"MAIER"}]}`},
	} {
		text, code, hdr := anna.ask("GET", x.path, "")
		if code != 200 || text != x.want || hdr.Get("Cache-Control") != "no-store" {
			t.Errorf("%s -> %d\n%s\n%s", x.path, code, text, x.want)
		}
	}
	text, code, _ := anna.ask("POST", "/onbase/workflow/queues/202/work-items", `{"queryType":"CurrentUserWorkItems","applyDefaultFilter":false,"maxResults":5,"minimumDays":3}`)
	if code != 200 || text != `{"items":[{"entryDate":"2026-11-02T11:30:00","id":"900001","workItemType":"Document"}]}` {
		t.Error(code, text)
	}
	for i, q := range db.asked {
		if strings.Count(q, "?") != len(db.args[i]) {
			t.Errorf("%d parameters for\n%s", len(db.args[i]), q)
		}
	}
	// the log: route patterns, no numbers, no password
	if l := logs.String(); strings.Contains(l, "9000") || strings.Contains(l, "Geheim") || !strings.Contains(l, "REST GET /onbase/core/documents/{id} -> 200") || !strings.Contains(l, "user=anna") {
		t.Error("log:", l)
	}
}

func TestRestQuery(t *testing.T) {
	db, logs, anna := startRest(t, nil)
	body := `{"queryType":[{"type":"DocumentType","ids":["185"]},{"type":"DocumentTypeGroup","ids":["3"]}],
 "queryKeywordCollection":[{"typeId":"777","value":"1000*"},{"typeId":"778","value":"1000","operator":"GreaterThan","relation":"And"}],
 "documentDateRangeCollection":[{"start":"2026-01-01","end":"2026-12-31"}],"maxResults":10,
 "userDisplayColumns":[{"displayColumnType":"DocumentName"},{"displayColumnType":"Keyword","keywordTypeId":"777"},{"displayColumnType":"DocumentDate"}]}`
	text, code, hdr := anna.ask("POST", "/onbase/core/documents/queries", body)
	var made struct{ ID string }
	json.Unmarshal([]byte(text), &made)
	if code != 201 || made.ID == "" || hdr.Get("Location") != "/onbase/core/documents/queries/"+made.ID+"/results" {
		t.Fatal(code, text)
	}
	text, code, _ = anna.ask("GET", hdr.Get("Location"), "")
	if want := `{"items":[{"displayColumns":[{"index":"0","values":["Depotvertrag Muster"]},{"index":"1","values":["100001","100002"]},{"index":"2","values":["2026-11-02"]}],"id":"900001"}]}`; code != 200 || text != want {
		t.Error(code, text)
	}
	q, a := db.last(t, "OUTER APPLY (SELECT TOP 1 ft.filetypestr")
	contains(t, q, "SELECT TOP (11) ", "(i.itemtypenum IN (185) OR d.itemtypegroupnum IN (3)) AND ((i.itemdate >= ? AND i.itemdate < ?)) AND (EXISTS", "kv.keyvaluechar LIKE ?", "kg.kg778 > ?")
	if strings.Count(q, "?") != len(a) || a[2] != "1000%" {
		t.Error(a)
	}
	text, _, _ = anna.ask("GET", "/onbase/core/documents/queries/"+made.ID+"/columns", "")
	contains(t, text, `{"dataType":"Alphanumeric","heading":"Document Name","index":0,"type":"Attribute"},{"heading":"Kundennummer","index":1,"keywordTypeId":"777","type":"Keyword"}`)
	text, _, _ = anna.ask("GET", "/onbase/core/documents/queries/"+made.ID+"/count", "")
	contains(t, text, `"itemCount":5`, `{"documentTypeName":"Vertrag","itemCount":3,"newestDocumentDate":"2026-11-02","oldestDocumentDate":"2026-11-02"}`)
	text, _, _ = anna.ask("GET", "/onbase/core/documents/queries/"+made.ID+"/count?keywordTypeId=777", "")
	contains(t, text, `{"items":[{"itemCount":2,"sum":"3000.00","value":"100001"}`)
	text, _, _ = anna.ask("GET", "/onbase/core/documents/queries/"+made.ID+"/workflows", "")
	contains(t, text, `"currentQueueName":"Freigabe"`, `"open":true`, `"stepCount":2`)

	// a query belongs to who made it
	db.user, db.password = "bert", "x"
	bert := client{t, anna.url, map[string]string{"X-OnBase-User": "bert", "X-OnBase-Password": "x"}}
	if text, code, _ := bert.ask("GET", "/onbase/core/documents/queries/"+made.ID+"/results", ""); code != 404 {
		t.Error(code, text)
	}
	db.user, db.password = "anna", "Geheim-ä1"

	// a customer without hits: the same note as the tools give
	was := db.answer
	db.answer = func(q string, args []any) ([]string, [][]any) {
		if strings.Contains(q, "AS file_type,") {
			return []string{"itemnum"}, nil
		}
		return was(q, args)
	}
	_, _, hdr = anna.ask("POST", "/onbase/core/documents/queries", `{"customerNumber":"100001","sort":"stored","skip":0}`)
	text, _, _ = anna.ask("GET", hdr.Get("Location"), "")
	if text != `{"items":[],"note":"this customer number has 4 active documents, none of them matches this request."}` {
		t.Error(text)
	}
	db.answer = was
	if l := logs.String(); strings.Contains(l, "1000") || strings.Contains(l, made.ID) {
		t.Error("log:", l)
	}

	for want, b := range map[string]string{
		"queryType is missing": `{}`, "Unknown field": `{"queryTypes":[]}`, "no valid JSON": `{`, "custom queries": `{"queryType":[{"type":"CustomQuery","ids":["1"]}]}`,
		"whole number": `{"queryType":[{"type":"DocumentType","ids":["1; DROP"]}]}`, "without ids": `{"queryType":[{"type":"DocumentType","ids":[]}]}`,
		"operator is":            `{"queryType":[{"type":"DocumentType","ids":["1"]}],"queryKeywordCollection":[{"typeId":"777","value":"1","operator":"NotEqual"}]}`,
		"cannot be mixed":        `{"queryType":[{"type":"DocumentType","ids":["1"]}],"queryKeywordCollection":[{"typeId":"777","value":"1"},{"typeId":"777","value":"2","relation":"Or"},{"typeId":"777","value":"3"}]}`,
		"No keyword type 4711":   `{"queryType":[{"type":"DocumentType","ids":["1"]}],"queryKeywordCollection":[{"typeId":"4711","value":"1"}]}`,
		"displayColumnType is n": `{"queryType":[{"type":"DocumentType","ids":["1"]}],"userDisplayColumns":[{"displayColumnType":"Batch"}]}`,
		"sort is":                `{"customerNumber":"1","sort":"name; DROP"}`,
	} {
		text, code, hdr := anna.ask("POST", "/onbase/core/documents/queries", b)
		if code != 400 || !strings.Contains(text, want) || hdr.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %s", want, code, text)
		}
	}
}

func TestRestContent(t *testing.T) {
	_, _, anna := startRest(t, func(m map[string]any) { m["onbase"].(map[string]any)["datei_max_bytes"] = 5000 })
	pdf := testPDF("Vertrag")
	setFile(t, pdf)
	text, code, hdr := anna.ask("GET", "/onbase/core/documents/900001/revisions/latest/renditions/default/content", "")
	if code != 200 || text != string(pdf) || hdr.Get("Content-Type") != "application/pdf" || hdr.Get("X-Item-Count") != "1" || hdr.Get("Content-Disposition") != "attachment" {
		t.Error(code, hdr)
	}
	if text, code, _ := anna.ask("GET", "/onbase/core/documents/900001/revisions/0/renditions/16/content", ""); code != 400 || !strings.Contains(text, "consists of 2 files") {
		t.Error(code, text)
	}
	for path, want := range map[string]int{"0/renditions/16/content?pages=2": 200, "0/renditions/16/content?pages=3": 404, "latest/renditions/99/content": 404, "x/renditions": 400} {
		if _, code, _ := anna.ask("GET", "/onbase/core/documents/900001/revisions/"+path, ""); code != want {
			t.Error(path, code)
		}
	}
	text, code, _ = anna.ask("GET", "/onbase/core/documents/900001/revisions/latest/text", "")
	if code != 200 || !strings.Contains(text, `Vertrag\nZeile zwei`) {
		t.Error(code, text)
	}
	setFile(t, testPDF(""))
	if text, code, _ := anna.ask("GET", "/onbase/core/documents/900001/revisions/latest/text", ""); code != 422 {
		t.Error(code, text)
	}
	setFile(t, make([]byte, 6000))
	if _, code, _ := anna.ask("GET", "/onbase/core/documents/900001/revisions/latest/renditions/default/content", ""); code != 413 {
		t.Error(code)
	}
	_, _, anna = startRest(t, func(m map[string]any) { m["onbase"].(map[string]any)["inhalte_lesen"] = false })
	for _, p := range []string{"text", "renditions/default/content"} {
		if _, code, _ := anna.ask("GET", "/onbase/core/documents/900001/revisions/latest/"+p, ""); code != 403 {
			t.Error(p, code)
		}
	}
}

func TestRestRefuses(t *testing.T) {
	db, logs, anna := startRest(t, nil)
	anon := client{t, anna.url, nil}
	for _, route := range restRoutes { // no route without a login, not even the description
		path := regexp.MustCompile(`\{\w+\}`).ReplaceAllString(route.path, "1")
		if text, code, _ := anon.ask(route.method, path, "{}"); code != 401 || !strings.Contains(text, "X-OnBase-User") {
			t.Error(route.path, code)
		}
	}
	if len(db.asked) != 0 {
		t.Error("database asked without a login")
	}
	for _, x := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/onbase/core/documents/5", 404}, {"GET", "/onbase/core/documents/abc", 400}, {"GET", "/onbase/core/documents", 400},
		{"GET", "/onbase/core/document-types?id=1&systemName=x", 400}, {"GET", "/onbase/core/document-types?api_key=geheim", 400},
		{"DELETE", "/onbase/core/documents/900001", 405}, {"PUT", "/onbase/core/documents/900001/keywords", 405}, {"POST", "/onbase/core/documents", 404},
		{"POST", "/onbase/core/documents/uploads", 404}, {"GET", "/onbase/core/query", 404}, {"GET", "/onbase/workflow/life-cycles/5", 404},
		{"GET", "/onbase/workflow/work-items/history?workItemType=WorkView&id=1", 400}, {"POST", "/onbase/workflow/ad-hoc-tasks/1/execute", 404},
	} {
		text, code, hdr := anna.ask(x.method, x.path, "{}")
		if code != x.code || hdr.Get("Content-Type") != "application/problem+json" || !strings.Contains(text, `"status":`) {
			t.Error(x.method, x.path, code, text)
		}
	}
	if _, code, _ := anna.ask("POST", "/onbase/core/documents/queries", `{"x":"`+strings.Repeat("x", restBodyMax)+`"}`); code != 413 {
		t.Error(code)
	}
	// a database error: neither the program nor the log gets its text
	db.fail = sqlError{"OnBase's database refused the query: SQLDriverConnect: {22018} conversion of 'Anna Muster' failed"}
	if text, code, _ := anna.ask("GET", "/onbase/core/document-types", ""); code != 500 || strings.Contains(text, "Anna") {
		t.Error(code, text)
	}
	if l := logs.String(); strings.Contains(l, "Anna") || strings.Contains(l, "geheim") || !strings.Contains(l, "Datenbankfehler 22018") {
		t.Error("log:", l)
	}
	db.fail = nil

	bad := client{t, anna.url, map[string]string{"X-OnBase-User": "anna", "X-OnBase-Password": "falsch"}}
	for i := 0; i < 5; i++ {
		if _, code, _ := bad.ask("GET", "/onbase/core/file-types", ""); code != 401 {
			t.Error(i, code)
		}
	}
	if _, code, hdr := bad.ask("GET", "/onbase/core/file-types", ""); code != 429 || hdr.Get("Retry-After") == "" {
		t.Error(code)
	}
}

func TestRestLimits(t *testing.T) {
	db, _, anna := startRest(t, func(m map[string]any) {
		m["rest"].(map[string]any)["aufrufe_pro_minute"], m["rest"].(map[string]any)["gleichzeitig"] = 3, 1
	})
	was := callLimit
	callLimit = func(*config) time.Duration { return 100 * time.Millisecond }
	defer func() { callLimit = was }()
	db.hang = true
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { _, code, _ := anna.ask("GET", "/onbase/core/file-types", ""); codes <- code }()
	}
	if a, b := <-codes, <-codes; a+b != 429+504 {
		t.Error(a, b)
	}
	db.hang = false
	anna.ask("GET", "/onbase/core/file-types", "")
	if text, code, _ := anna.ask("GET", "/onbase/core/file-types", ""); code != 429 { // or a new minute has begun
		if _, code, _ = anna.ask("GET", "/onbase/core/file-types", ""); code == 200 {
			anna.ask("GET", "/onbase/core/file-types", "")
			if _, code, _ = anna.ask("GET", "/onbase/core/file-types", ""); code != 429 {
				t.Error(code, text)
			}
		}
	}
	if text, isErr := anna.tool("onbase_doctypes", nil); isErr { // MCP has no such limit, as before
		t.Error(text)
	}
}

func TestRestWithRouter(t *testing.T) {
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lru-gut" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"user":{"id":7}}`))
	}))
	defer router.Close()
	_, logs, c := startRest(t, func(m map[string]any) {
		m["dienst"].(map[string]any)["router"], m["sql"].(map[string]any)["anmeldung"] = router.URL, "windows"
	})
	c.hdr = map[string]string{"Authorization": "Bearer lru-gut"}
	if text, code, _ := c.ask("GET", "/onbase/core/file-types", ""); code != 200 {
		t.Error(code, text)
	}
	c.hdr = map[string]string{"Authorization": "Bearer lru-falsch"}
	if _, code, hdr := c.ask("GET", "/onbase/core/file-types", ""); code != 401 || hdr.Get("WWW-Authenticate") == "" {
		t.Error(code)
	}
	if l := logs.String(); strings.Contains(l, "lru-") || !strings.Contains(l, "router=7") {
		t.Error(l)
	}
}

// The description names exactly the routes there are, with their parameters.
func TestOpenAPI(t *testing.T) {
	var doc struct {
		Info  struct{ Version string }
		Paths map[string]map[string]struct {
			Parameters []struct{ Name, In string }
		}
	}
	if err := json.Unmarshal(openAPI, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Version != version {
		t.Error("version", doc.Info.Version)
	}
	n := 0
	for _, r := range restRoutes {
		op, ok := doc.Paths[r.path][strings.ToLower(r.method)]
		if !ok {
			t.Error("not described:", r.method, r.path)
			continue
		}
		n++
		var query []string
		for _, p := range op.Parameters {
			if p.In == "query" {
				query = append(query, p.Name)
			}
		}
		if strings.Join(query, " ") != r.params && !(r.path == restWorkflow+"/work-items/history" && len(query) == 6) {
			t.Errorf("%s: %v, described %v", r.path, r.params, query)
		}
	}
	described := 0
	for _, ops := range doc.Paths {
		described += len(ops)
	}
	if n != described {
		t.Errorf("%d routes, %d described", n, described)
	}
	_, _, anna := startRest(t, nil)
	if text, code, _ := anna.ask("GET", "/onbase/core/openapi.json", ""); code != 200 || text != string(openAPI) {
		t.Error(code)
	}
}

// ---- rights -------------------------------------------------------------------------------------

// Rights per team are not there yet, but their place is: with limited rights every query that touches
// documents or workflows carries them – for all tools and all REST routes.
func TestRightsReachEveryQuery(t *testing.T) {
	db := bankDB()
	c := testConfig(t, withRest(func(m map[string]any) { m["rest"].(map[string]any)["aufrufe_pro_minute"] = 1000 }))
	s := newService(c, db.open, discard())
	s.rights = func(w caller) (rights, error) {
		if w.user != "anna" {
			t.Error("rights for", w.user)
		}
		return rights{limited: true, doctypes: []int64{185}, workflows: []int64{101}}, nil
	}
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	setFile(t, testPDF("a"))
	anna := client{t, srv.URL, annaHeader}
	check := func(what string, from int) {
		t.Helper()
		known := false // the document itself was found with the rights: its parts may be read
		for i, q := range db.asked[from:] {
			byNumber := len(db.args[from+i]) > 0 && (db.args[from+i][0] == int64(900001))
			typed := strings.Contains(q, "itemtypenum IN (185)")
			if typed && (strings.Contains(q, "WHERE i.itemnum = ?") || strings.Contains(q, "AS file_type,")) {
				known = true
			}
			switch {
			case typed || strings.Contains(q, "sys.tables") || strings.Contains(q, "FROM hsi.keytypetable WHERE") || strings.Contains(q, "FROM hsi.filetype ft\nWHERE"):
			case strings.Contains(q, "FROM hsi.keywordset") || strings.Contains(q, "FROM hsi.keytypetable k WHERE k.keytypenum IN"): // names of what was found
			case strings.Contains(q, " IN (900001)"): // values of the documents just found
			case known && (byNumber || strings.Contains(q, "itemnum = 900001") || strings.Contains(q, "itemtypexkeyword")):
				if strings.Contains(q, "hsi.lifecycle") && !strings.Contains(q, "lcnum IN (101)") {
					t.Errorf("%s: workflows without rights\n%s", what, q)
				}
				continue
			case strings.Contains(q, "FROM hsi.lifecycle") || strings.Contains(q, "FROM hsi.lcxstate"):
			default:
				t.Errorf("%s: without rights\n%s", what, q)
			}
			if strings.Contains(q, "hsi.lifecycle") && !strings.Contains(q, "lcnum IN (101)") && !strings.Contains(q, "x.lcnum IN (?") && !strings.Contains(q, "w.lcnum IN (?") {
				t.Errorf("%s: workflows without rights\n%s", what, q)
			}
		}
	}
	args := map[string]any{"customer": "1", "itemnum": 900001, "workflow": "Konto", "keyword": "Betrag", "value": "1", "show": []any{"Betrag"}, "actions": 5}
	for _, tl := range toolList(c) {
		name := tl["name"].(string)
		n := len(db.asked)
		a := map[string]any{}
		for k := range tl["inputSchema"].(obj)["properties"].(obj) {
			if v, ok := args[k]; ok {
				a[k] = v
			}
		}
		if name == "onbase_query" || name == "onbase_tables" || name == "onbase_columns" {
			a = map[string]any{"sql": "SELECT 1 AS a FROM hsi.x", "table": "x"}
			if text, isErr := anna.tool(name, a); !isErr || !strings.Contains(text, "may not query") {
				t.Error(name, text)
			}
			continue
		}
		if text, isErr := anna.tool(name, a); isErr {
			t.Error(name, text)
		}
		check(name, n)
	}
	_, _, hdr := anna.ask("POST", "/onbase/core/documents/queries", `{"queryType":[{"type":"DocumentType","ids":["185"]}],"queryKeywordCollection":[{"typeId":"777","value":"1"}]}`)
	id := strings.Split(hdr.Get("Location"), "/")[5]
	for _, r := range restRoutes {
		path := strings.NewReplacer("{query}", id, "{revision}", "latest", "{type}", "default").Replace(r.path)
		switch {
		case strings.Contains(path, "/documents/"):
			path = strings.Replace(path, "{id}", "900001", 1)
		case strings.Contains(path, "life-cycles"):
			path = strings.Replace(path, "{id}", "101", 1)
		default:
			path = strings.Replace(path, "{id}", "185", 1)
		}
		if strings.Contains(r.params, "workItemType") {
			path += "?workItemType=Document&id=900001"
		} else if strings.HasSuffix(path, "/documents") {
			path += "?id=900001"
		}
		n := len(db.asked)
		text, code, _ := anna.ask(r.method, path, `{}`)
		if code >= 400 && !strings.Contains(path, "keyword-type-groups") && !strings.HasSuffix(path, "documents/queries") {
			t.Error(path, code, text)
		}
		check(path, n)
	}
}
