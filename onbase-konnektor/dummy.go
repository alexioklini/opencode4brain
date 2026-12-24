package main

// onbase.file-access "dummy": everything runs as with real files – the way to the file is looked up in OnBase's
// database, the kind decides what comes, print runs are refused, tokens and hand-over are the real ones – but
// OnBase's storage is never touched: the files are made here, with invented content that says so.

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"html"
	"regexp"
	"strings"
)

const (
	accessYes   = "ja"
	accessNo    = "nein"
	accessDummy = "dummy"
	dummyName   = "DUMMY "
	dummyHint   = "These are test files made up by the connector, not the real document: tell the user so."
)

//go:embed dummy/seite1.tif
var dummyPage1 []byte

//go:embed dummy/seite2.tif
var dummyPage2 []byte

//go:embed dummy/seite3.tif
var dummyPage3 []byte

//go:embed dummy/foto.jpg
var dummyPhoto []byte

// dummyFrom: what a made-up file says about the real one.
type dummyFrom struct {
	itemnum, rev int64
	n, of        int
	rel          string // the path below the disk group: no server and no share, it goes to the model
}

var driveLetter = regexp.MustCompile(`^[A-Za-z]:`)

// pathKind: whether the service could open such a path at all.
func pathKind(p string) string {
	switch {
	case strings.HasPrefix(p, `\\`), strings.HasPrefix(p, "//"):
		return "Netzwerkpfad"
	case driveLetter.MatchString(p):
		return "Laufwerksbuchstabe, gilt nur auf dem Rechner, der ihn verbunden hat"
	}
	return "unbekannte Form"
}

func (f storedFile) dummyLines() []string {
	d := f.dummy
	ext, packed, rev := f.ext, "nein", "aktuell"
	if ext == "" {
		ext = "unbekannt"
	}
	if f.compress != 0 {
		packed = fmt.Sprintf("ja (Wert %d)", f.compress)
	}
	if d.rev != latest {
		rev = fmt.Sprint(d.rev)
	}
	return []string{
		"TESTDOKUMENT – frei erfundener Inhalt, kein echtes Dokument.",
		"",
		"Woher die echte Datei käme",
		fmt.Sprintf("Dokumentnummer: %d, Fassung: %s, Datei %d von %d", d.itemnum, rev, d.n, d.of),
		"Dateityp in OnBase: " + ext,
		"Ablage in OnBase: " + pathKind(f.path),
		"Pfad ab der Ablage: " + d.rel,
		"Gepackt oder verschlüsselt laut OnBase: " + packed,
		"",
		"Kreditvertrag (Muster)",
		"Kreditnehmer: Erika Mustermann, geboren am 12.08.1964",
		"Anschrift: Musterstraße 12, 1010 Wien",
		"§ 1 Kredit: Der Kreditbetrag beträgt 250.000,00 EUR.",
		"§ 2 Zinsen: Der Zinssatz beträgt 4,25 % pro Jahr, fest für zehn Jahre.",
		"§ 3 Rückzahlung: Die Laufzeit beträgt 20 Jahre, die monatliche Rate 1.548,09 EUR.",
		"§ 4 Kündigung: Der Kreditnehmer kann den Vertrag mit einer Frist von drei Monaten zum Monatsende schriftlich kündigen.",
	}
}

// dummyFile: a file of the kind OnBase names; what cannot be made here comes as PDF.
func (f storedFile) dummyFile() ([]byte, string) {
	lines := f.dummyLines()
	switch f.ext {
	case "tif", "tiff":
		return [][]byte{dummyPage1, dummyPage2, dummyPage3}[(f.dummy.n-1)%3], "tif"
	case "jpg", "jpeg", "png", "gif", "bmp":
		return dummyPhoto, "jpg"
	case "doc", "docx", "docm", "rtf", "odt":
		return dummyDocx(lines), "docx"
	case "xls", "xlsx", "xlsm":
		return dummyXlsx(lines), "xlsx"
	case "htm", "html":
		return []byte(`<!DOCTYPE html><html><head><meta charset="utf-8"></head><body><p>` + strings.Join(escaped(lines), "</p>\n<p>") + "</p></body></html>"), "html"
	case "xml":
		return []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<dokument>\n<zeile>" + strings.Join(escaped(lines), "</zeile>\n<zeile>") + "</zeile>\n</dokument>\n"), "xml"
	case "txt", "csv", "eml", "msg":
		return []byte(strings.Join(lines, "\r\n") + "\r\n"), "txt"
	}
	return dummyPDF(lines), "pdf"
}

func escaped(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = html.EscapeString(oneLine(l))
	}
	return out
}

func zipped(parts ...[2]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, _ := z.Create(p[0]) // into memory: cannot fail
		w.Write([]byte(p[1]))
	}
	z.Close()
	return b.Bytes()
}

const (
	xmlHead  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	typesNS  = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`
	relsOpen = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	relType  = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
)

func dummyDocx(lines []string) []byte {
	return zipped(
		[2]string{"[Content_Types].xml", xmlHead + typesNS + `<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		[2]string{"_rels/.rels", xmlHead + relsOpen + `<Relationship Id="rId1" Type="` + relType + `officeDocument" Target="word/document.xml"/></Relationships>`},
		[2]string{"word/document.xml", xmlHead + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t xml:space="preserve">` +
			strings.Join(escaped(lines), `</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">`) + `</w:t></w:r></w:p></w:body></w:document>`})
}

func dummyXlsx(lines []string) []byte {
	var rows strings.Builder
	for i, l := range escaped(lines) {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>%s</t></is></c></row>`, i+1, i+1, l)
	}
	return zipped(
		[2]string{"[Content_Types].xml", xmlHead + typesNS + `<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		[2]string{"_rels/.rels", xmlHead + relsOpen + `<Relationship Id="rId1" Type="` + relType + `officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		[2]string{"xl/workbook.xml", xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Test" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", xmlHead + relsOpen + `<Relationship Id="rId1" Type="` + relType + `worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		[2]string{"xl/worksheets/sheet1.xml", xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + rows.String() + `</sheetData></worksheet>`})
}

// dummyPDF: one page in Helvetica, long lines wrapped at a word.
func dummyPDF(lines []string) []byte {
	var page strings.Builder
	page.WriteString("BT /F1 11 Tf 16 TL 56 780 Td\n")
	for _, l := range lines {
		for {
			r := []rune(oneLine(l))
			cut := len(r)
			if cut > 85 {
				cut = 85
				for i := 85; i > 40; i-- {
					if r[i] == ' ' {
						cut = i
						break
					}
				}
			}
			page.WriteString("(" + pdfText(string(r[:cut])) + ") Tj T*\n")
			if cut == len(r) {
				break
			}
			l = string(r[cut:])
		}
	}
	page.WriteString("ET")
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var at []int
	for i, o := range []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", page.Len(), page.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	} {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, p := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", p)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, xref)
	return b.Bytes()
}

// pdfText: Windows-1252, as octal escapes where it is not plain ASCII.
func pdfText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteString(`\` + string(r))
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r == '–':
			b.WriteString(`\226`)
		case r == '€':
			b.WriteString(`\200`)
		case r >= 0xa0 && r <= 0xff:
			fmt.Fprintf(&b, `\%03o`, r)
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}
