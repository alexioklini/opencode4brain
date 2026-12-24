"""scripts/uebersetzen.py: pieces out, translations back, the rest of the file as it was."""

import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "..", "skills", "uebersetzen", "scripts", "uebersetzen.py")
sys.path.insert(0, os.path.dirname(SCRIPT))
import uebersetzen  # noqa: E402


def run(*args):
    done = subprocess.run([sys.executable, SCRIPT, *args], capture_output=True, text=True)
    return json.loads(done.stdout)


def make_zip(path, members):
    with zipfile.ZipFile(path, "w") as z:
        for name, content in members.items():
            z.writestr(name, content)


def member(path, name):
    with zipfile.ZipFile(path) as z:
        return z.read(name).decode("utf-8")


def pieces(work):
    out = []
    for name in sorted(os.listdir(work)):
        if name.startswith("teil-"):
            with open(os.path.join(work, name), encoding="utf-8") as f:
                out += json.load(f)
    return out


def translate_all(work, fn):
    with open(os.path.join(work, "uebersetzt-1.json"), "w", encoding="utf-8") as f:
        json.dump({p["id"]: fn(p) for p in pieces(work)}, f, ensure_ascii=False)


DOCX = (
    '<?xml version="1.0"?><w:document xmlns:w="w" xmlns:mc="mc" mc:Ignorable="w14"><w:body>'
    '<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Sehr</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve"> geehrte</w:t></w:r>'
    '<w:r><w:t xml:space="preserve"> Frau Huber &amp; Co</w:t></w:r></w:p>'
    '<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Zelle</w:t></w:r></w:p></w:tc></w:tr></w:tbl>'
    "<w:p/><w:p><w:r><w:t> </w:t></w:r></w:p></w:body></w:document>"
)


class Office(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")

    def test_docx_parts_with_marks_keep_their_formatting(self):
        src = os.path.join(self.dir, "brief.docx")
        make_zip(src, {"[Content_Types].xml": "<Types/>", "word/document.xml": DOCX, "word/media/bild.png": "PNG"})
        res = run("extract", src, self.work)
        self.assertTrue(res["ok"])
        self.assertEqual(res["pieces"], 2)  # empty paragraphs are no pieces
        first = pieces(self.work)[0]
        # Neighbouring runs with the same formatting are one part.
        self.assertEqual(first["text"], "⟦1⟧Sehr geehrte⟦/1⟧⟦2⟧ Frau Huber & Co⟦/2⟧")
        self.assertEqual(first["plain"], "Sehr geehrte Frau Huber & Co")
        self.assertFalse(run("check", self.work)["ok"])
        translate_all(self.work, lambda p: "⟦1⟧Dear⟦/1⟧⟦2⟧ Ms Huber & Co⟦/2⟧" if "⟦" in p["text"] else "Cell")
        self.assertTrue(run("check", self.work)["ok"])
        out = os.path.join(self.dir, "letter.docx")
        self.assertTrue(run("apply", src, self.work, out)["ok"])
        doc = member(out, "word/document.xml")
        self.assertIn("<w:t>Dear</w:t>", doc)
        self.assertIn('<w:t xml:space="preserve"> Ms Huber &amp; Co</w:t>', doc)
        self.assertIn("<w:t>Cell</w:t>", doc)
        self.assertIn('mc:Ignorable="w14"', doc)
        self.assertEqual(member(out, "word/media/bild.png"), "PNG")
        # Never over a file.
        self.assertFalse(run("apply", src, self.work, out)["ok"])

    def test_the_same_words_are_translated_once(self):
        src = os.path.join(self.dir, "a.md")
        with open(src, "w", encoding="utf-8") as f:
            f.write("Gleicher Satz.\n\nAnderer Satz.\n\nGleicher Satz.\n")
        self.assertEqual(run("extract", src, self.work)["pieces"], 2)
        translate_all(self.work, lambda p: "EN " + p["plain"])
        self.assertTrue(run("check", self.work)["ok"])
        out = os.path.join(self.dir, "b.md")
        self.assertTrue(run("apply", src, self.work, out)["ok"])
        with open(out, encoding="utf-8") as f:
            self.assertEqual(f.read(), "EN Gleicher Satz.\n\nEN Anderer Satz.\n\nEN Gleicher Satz.\n")

    def test_translation_without_marks_goes_into_the_first_part(self):
        src = os.path.join(self.dir, "brief.docx")
        make_zip(src, {"word/document.xml": DOCX})
        run("extract", src, self.work)
        translate_all(self.work, lambda p: "Dear Ms Huber" if "⟦" in p["text"] else "Cell")
        out = os.path.join(self.dir, "out.docx")
        run("apply", src, self.work, out)
        doc = member(out, "word/document.xml")
        self.assertIn("<w:t>Dear Ms Huber</w:t>", doc)
        self.assertIn('<w:t xml:space="preserve"></w:t>', doc)

    def test_marks_must_fit(self):
        self.assertEqual(uebersetzen.split_marked("⟦1⟧a⟦/1⟧⟦2⟧b⟦/2⟧", 2), ["a", "b"])
        self.assertEqual(uebersetzen.split_marked("⟦2⟧b⟦/2⟧⟦1⟧a⟦/1⟧", 2), ["a", "b"])
        # what models do: text before the first part, a wrong or missing closing mark, a closer repeated
        self.assertEqual(uebersetzen.split_marked("x⟦1⟧a⟦/1⟧", 2), ["xa", ""])
        self.assertEqual(uebersetzen.split_marked("⟦1⟧a⟦/2⟧", 2), ["a", ""])
        self.assertEqual(uebersetzen.split_marked("⟦1⟧a⟦1⟧⟦2⟧b⟦2⟧", 2), ["a", "b"])
        self.assertEqual(uebersetzen.split_marked("⟦1⟧a⟦2⟧b", 2), ["a", "b"])
        self.assertIsNone(uebersetzen.split_marked("⟦3⟧a⟦/3⟧", 2))  # a part the original lacks
        self.assertIsNone(uebersetzen.split_marked("ohne Marken", 2))

    def test_pptx_and_xlsx(self):
        src = os.path.join(self.dir, "folien.pptx")
        make_zip(src, {
            "ppt/slides/slide2.xml": '<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:rPr lang="de"/><a:t>Folie zwei</a:t></a:r></a:p></p:sld>',
            "ppt/slides/slide10.xml": '<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>Folie zehn</a:t></a:r></a:p></p:sld>',
            "ppt/slideMasters/slideMaster1.xml": '<a:p><a:r><a:t>Master</a:t></a:r></a:p>',
        })
        run("extract", src, self.work)
        self.assertEqual([p["plain"] for p in pieces(self.work)], ["Folie zwei", "Folie zehn"])  # in slide order
        translate_all(self.work, lambda p: p["plain"].upper())
        out = os.path.join(self.dir, "slides.pptx")
        self.assertTrue(run("apply", src, self.work, out)["ok"])
        self.assertIn("<a:t>FOLIE ZWEI</a:t>", member(out, "ppt/slides/slide2.xml"))
        self.assertIn('<a:rPr lang="de"/>', member(out, "ppt/slides/slide2.xml"))
        self.assertIn("<a:t>Master</a:t>", member(out, "ppt/slideMasters/slideMaster1.xml"))

        src = os.path.join(self.dir, "tabelle.xlsx")
        make_zip(src, {"xl/sharedStrings.xml": '<sst><si><t>Name</t></si><si><r><rPr><b/></rPr><t>Fett</t></r><r><t> normal</t></r></si></sst>'})
        work = os.path.join(self.dir, "x")
        run("extract", src, work)
        self.assertEqual([p["text"] for p in pieces(work)], ["Name", "⟦1⟧Fett⟦/1⟧⟦2⟧ normal⟦/2⟧"])
        self.work = work
        translate_all(work, lambda p: "Nom" if p["text"] == "Name" else "⟦1⟧Gras⟦/1⟧⟦2⟧ normal⟦/2⟧")
        out = os.path.join(self.dir, "table.xlsx")
        self.assertTrue(run("apply", src, work, out)["ok"])
        self.assertIn("<t>Nom</t>", member(out, "xl/sharedStrings.xml"))
        self.assertIn("<t>Gras</t>", member(out, "xl/sharedStrings.xml"))

    def test_text_keeps_its_blank_lines_and_parts_are_cut(self):
        src = os.path.join(self.dir, "notiz.md")
        with open(src, "w", encoding="utf-8") as f:
            f.write("# Titel\n\nErster Absatz\nzweite Zeile\n\n\n- Punkt\n")
        run("extract", src, self.work)
        translate_all(self.work, lambda p: p["text"].upper())
        out = os.path.join(self.dir, "note.md")
        run("apply", src, self.work, out)
        with open(out, encoding="utf-8") as f:
            self.assertEqual(f.read(), "# TITEL\n\nERSTER ABSATZ\nZWEITE ZEILE\n\n\n- PUNKT\n")
        src = os.path.join(self.dir, "lang.txt")
        with open(src, "w", encoding="utf-8") as f:
            f.write("\n\n".join("Absatz %d" % n for n in range(95)))
        res = run("extract", src, os.path.join(self.dir, "lang"))
        self.assertEqual((res["parts"], res["pieces"]), (3, 95))

    def test_refusals_in_plain_words(self):
        self.assertIn("Dateiformat", run("extract", os.path.join(self.dir, "a.exe"), self.work)["error"])
        bad = os.path.join(self.dir, "kaputt.docx")
        with open(bad, "w") as f:
            f.write("kein zip")
        self.assertIn("beschädigt", run("extract", bad, self.work)["error"])
        evil = os.path.join(self.dir, "evil.docx")
        make_zip(evil, {"../x.xml": "x", "word/document.xml": DOCX})
        self.assertIn("ungültige Pfade", run("extract", evil, self.work)["error"])

    def test_pdf_blocks_and_word_copy(self):
        # The PDF library is replaced here: lines with their places become blocks (the path without PyMuPDF).
        original, lib = uebersetzen.pdf_lines, uebersetzen.pymupdf
        uebersetzen.pymupdf = lambda: None
        line = lambda text, top, size=11, x0=50: {"text": text, "x0": x0, "x1": 300, "top": top, "bottom": top + size,
                                                  "size": size, "bold": False, "color": []}
        uebersetzen.pdf_lines = lambda path: [{"width": 595, "height": 842, "lines": [
            line("Titel", 40, 20), line("Erste Zeile mit Tren-", 80), line("nung weiter", 92), line("12.500,00", 200),
            line("Zweiter Absatz", 240)]}]
        try:
            src = os.path.join(self.dir, "brief.pdf")
            open(src, "wb").close()
            uebersetzen.extract(src, self.work)
            self.assertEqual([p["text"] for p in pieces(self.work)], ["Titel", "Erste Zeile mit Trennung weiter", "Zweiter Absatz"])
            translate_all(self.work, lambda p: p["text"] + " <EN>")
            with self.assertRaises(uebersetzen.Problem):
                uebersetzen.apply(src, self.work, os.path.join(self.dir, "brief.txt"))
            out = os.path.join(self.dir, "brief (Englisch).docx")
            uebersetzen.apply(src, self.work, out)
            doc = member(out, "word/document.xml")
            self.assertIn("Zweiter Absatz &lt;EN&gt;", doc)
            self.assertIn("12.500,00<", doc)  # a number is no piece and stays
        finally:
            uebersetzen.pdf_lines, uebersetzen.pymupdf = original, lib

    def test_nothing_to_translate_is_not_asked(self):
        for plain in ["12.500,00 €", "https://example.org/a?b=1", "max@example.com", "2026-12-08", " - "]:
            self.assertFalse(uebersetzen.translatable(plain), plain)
        for plain in ["Seite 3", "Hallo", "E-Mail: max@example.com"]:
            self.assertTrue(uebersetzen.translatable(plain), plain)

    def test_slides_whose_text_grew_shrink_to_fit(self):
        src = os.path.join(self.dir, "f.pptx")
        make_zip(src, {"ppt/slides/slide1.xml": '<p:sld xmlns:a="a" xmlns:p="p"><p:sp><p:txBody><a:bodyPr wrap="square"/><a:p><a:r><a:t>Kurz</a:t></a:r></a:p></p:txBody></p:sp>'
                       '<p:sp><p:txBody><a:bodyPr><a:noAutofit/></a:bodyPr><a:p><a:r><a:t>Fest</a:t></a:r></a:p></p:txBody></p:sp></p:sld>'})
        run("extract", src, self.work)
        translate_all(self.work, lambda p: "A much longer translation" if p["plain"] == "Kurz" else "Fixed")
        out = os.path.join(self.dir, "g.pptx")
        run("apply", src, self.work, out)
        xml = member(out, "ppt/slides/slide1.xml")
        self.assertIn('<a:bodyPr wrap="square"><a:normAutofit/></a:bodyPr>', xml)
        self.assertIn("<a:bodyPr><a:noAutofit/></a:bodyPr>", xml)  # the author's choice stays
        self.assertEqual(xml.count("normAutofit"), 1)


LOAN = (  # fictitious loan contract: one paragraph in three runs, a footnote mark »[1]« in the text
    '<?xml version="1.0"?><w:document xmlns:w="w"><w:body>'
    '<w:p><w:r><w:t xml:space="preserve">Zwischen der </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>Musterbank Nord AG</w:t></w:r>'
    '<w:r><w:t xml:space="preserve"> und dem Darlehensnehmer wird folgender Vertrag geschlossen.</w:t></w:r></w:p>'
    '<w:p><w:r><w:t xml:space="preserve">Sollzins [1] </w:t></w:r><w:r><w:rPr><w:i/></w:rPr><w:t>gebunden</w:t></w:r></w:p>'
    '<w:p><w:r><w:t>Sollzins (gebunden)</w:t></w:r></w:p>'
    '<w:p><w:r><w:t>Musterbank Nord AG</w:t></w:r></w:p>'
    "</w:body></w:document>"
)


class Marks(unittest.TestCase):
    """Marks a model wrote in its own way (canto-4: »[1]…[/1]«) never reach the document."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")
        self.src = os.path.join(self.dir, "Darlehensvertrag.docx")
        make_zip(self.src, {"word/document.xml": LOAN})
        run("extract", self.src, self.work)

    def apply_with(self, first, second="⟦1⟧Debit interest [1] ⟦/1⟧⟦2⟧fixed⟦/2⟧", third="Debit interest (fixed)"):
        answers = {"word/document.xml#0": first, "word/document.xml#1": second, "word/document.xml#2": third,
                   "word/document.xml#3": "Musterbank Nord AG"}
        with open(os.path.join(self.work, "uebersetzt-1.json"), "w", encoding="utf-8") as f:
            json.dump(answers, f, ensure_ascii=False)
        out = os.path.join(self.dir, "Loan %d.docx" % len(os.listdir(self.dir)))
        res = run("apply", self.src, self.work, out)
        self.assertTrue(res["ok"], res)
        doc = member(out, "word/document.xml")
        texts = re.findall(r"<w:t[^>]*>([^<]*)</w:t>", doc)
        return texts, res

    def test_ascii_marks_keep_the_runs(self):
        texts, _ = self.apply_with("[1]Between [/1][2]Musterbank Nord AG[/2][3] and the borrower the following contract is concluded.[/3]")
        self.assertEqual(texts[:3], ["Between ", "Musterbank Nord AG", " and the borrower the following contract is concluded."])
        self.assertEqual(texts[3:5], ["Debit interest [1] ", "fixed"])  # the footnote mark of the original stays

    def test_closers_without_slash_and_other_brackets(self):
        texts, _ = self.apply_with("[1]Between [1][2]Musterbank Nord AG[2][3] and the borrower.[3]")
        self.assertEqual(texts[:3], ["Between ", "Musterbank Nord AG", " and the borrower."])
        texts, _ = self.apply_with("【1】Between 【/1】【2】Musterbank Nord AG【/2】【3】 and the borrower.【/3】")
        self.assertEqual(texts[:3], ["Between ", "Musterbank Nord AG", " and the borrower."])
        texts, _ = self.apply_with("⟦ 1 ⟧Between ⟦ /1 ⟧⟦2⟧Musterbank Nord AG⟦/2⟧ and the borrower.")
        self.assertEqual(texts[:3], ["Between ", "Musterbank Nord AG and the borrower.", ""])

    def test_marks_that_do_not_fit_go_into_the_first_run_without_marks(self):
        texts, _ = self.apply_with("⟦7⟧Between Musterbank Nord AG⟦/7⟧ and [9] the borrower.")
        self.assertEqual(texts[:3], ["Between Musterbank Nord AG and the borrower.", "", ""])
        for t in texts:
            self.assertNotRegex(t, r"⟦|【|\[\d\]$|\[/\d\]")

    def test_marks_with_a_wrong_bracket(self):
        # acceptance beta 90, win-test case 28 (canto-4): »⟦3⟩…⟦/3⟩« reached the Word document
        texts, _ = self.apply_with("The debit interest rate amounts to 3,85 % p.a.⟦3⟩ and is firmly agreed until the end of the interest period.⟦/3⟩")
        for variant in ("⟨1⟩Between ⟨/1⟩⟨2⟩Musterbank Nord AG⟨/2⟩⟨3⟩ and the borrower.⟨/3⟩",
                        "Between ⟦ Musterbank Nord AG ⟩ and the borrower.⟧"):
            more, _ = self.apply_with(variant)
            texts += more
        self.assertEqual("".join(texts[0:3]), "The debit interest rate amounts to 3,85 % p.a. and is firmly agreed until the end of the interest period.")
        for t in texts:
            self.assertNotRegex(t, r"[⟦⟧⟨⟩〈〉]|\S  \S")
        self.assertIn("Musterbank Nord AG", texts)
        self.assertIn("Between Musterbank Nord AG and the borrower.", texts)

    def test_one_space_where_runs_meet(self):
        # win-test beta 94, case 28 (canto-4): a space on both sides of each mark gave
        # »amounts to  3,85 % p.a.  and« in the Word document
        texts, _ = self.apply_with("⟦1⟧The rate amounts to ⟦/1⟧⟦2⟧ 3,85 % p.a. ⟦/2⟧⟦3⟧ and is fixed.⟦/3⟧")
        self.assertEqual("".join(texts[0:3]), "The rate amounts to 3,85 % p.a. and is fixed.")
        self.assertEqual(texts[1], "3,85 % p.a. ")  # the bold run keeps its text, the space stays before
        self.assertNotIn("  ", "".join(texts[0:3]))

    def test_unchanged_places_are_named_for_the_user(self):
        _, res = self.apply_with("Between Musterbank Nord AG and the borrower.", third="Sollzins (gebunden)")
        self.assertEqual(res["unchanged"], ["word/document.xml#2"])  # not the bare company name
        self.assertEqual(res["note"], "Diese Stelle ist noch in der Originalsprache: „Sollzins (gebunden)“.")
        _, res = self.apply_with("Between Musterbank Nord AG and the borrower.")
        self.assertNotIn("note", res)

    def test_no_note_for_amounts_english_words_and_addresses(self):
        # acceptance beta 78: these pieces stay as they are in every language
        def named(plain):
            pieces = {"x": {"text": plain, "plain": plain}}
            return uebersetzen.unchanged(["x"], pieces, {"x": plain}) != []
        for plain in ("EUR 5,0 Mio.", "Limit", "Beispielallee 1 · 20095 Hamburg · BIC.", "Hamburg, 15.02.2027",
                      "Frau Erika Musterfrau Beispielweg 12", "Musterbank Nord AG"):
            self.assertFalse(named(plain), plain)
        for plain in ("Kontoführung Girokonto", "Preis je Jahr", "Hinweise", "Sollzins (gebunden)"):
            self.assertTrue(named(plain), plain)

    def test_text_files_lose_stray_marks(self):
        src = os.path.join(self.dir, "brief.txt")
        with open(src, "w", encoding="utf-8") as f:
            f.write("Hallo Erika,\n\nsiehe Anlage [1].")
        work = os.path.join(self.dir, "t")
        run("extract", src, work)
        with open(os.path.join(work, "uebersetzt-1.json"), "w", encoding="utf-8") as f:
            json.dump({"t#0": "[1]Hello Erika,[/1]", "t#1": "see attachment [1]."}, f)
        out = os.path.join(self.dir, "letter.txt")
        run("apply", src, work, out)
        with open(out, encoding="utf-8") as f:
            self.assertEqual(f.read(), "Hello Erika,\n\nsee attachment [1].")


WORKBOOK = ('<workbook xmlns="m" xmlns:r="r"><sheets><sheet name="Kontoführung" sheetId="1" r:id="rId1"/>'
            '<sheet name="Zinsen" sheetId="2" r:id="rId2"/><sheet name="Hinweise" sheetId="3" r:id="rId3"/></sheets>'
            '<definedNames><definedName name="_xlnm.Print_Area" localSheetId="0">Kontoführung!$A$1:$D$6</definedName>'
            '<definedName name="Satz">\'Zinsen\'!$B$2</definedName></definedNames></workbook>')
RELS = ('<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="worksheets/sheet2.xml"/>'
        '<Relationship Id="rId3" Target="/xl/worksheets/sheet3.xml"/></Relationships>')
SHEET1 = ('<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Preis- und Leistungsverzeichnis</t></is></c></row>'
          '<row r="2"><c r="A2" t="inlineStr"><is><t>Leistung</t></is></c><c r="B2" t="s"><v>0</v></c></row>'
          '<row r="3"><c r="A3" t="s"><v>1</v></c><c r="B3"><f>Zinsen!B2*12+\'Zinsen\'!B3&amp;"Zinsen!A1"</f></c></row></sheetData>'
          '<hyperlinks><hyperlink ref="A3" location="\'Zinsen\'!A1"/></hyperlinks></worksheet>')
SHEET2 = '<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>1</v></c><c r="B1"><f>SUM([1]Zinsen!A1:A2)</f></c></row></sheetData></worksheet>'
SHARED = '<sst><si><t>Preis je Monat</t></si><si><t>Dispositionskredit</t></si></sst>'
APP = '<Properties><TitlesOfParts><vt:vector><vt:lpstr>Kontoführung</vt:lpstr><vt:lpstr>Zinsen</vt:lpstr><vt:lpstr>Hinweise</vt:lpstr></vt:vector></TitlesOfParts></Properties>'


class Excel(unittest.TestCase):
    """A fictitious price list of a bank: sheet names are translated, short cells have context."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")
        self.src = os.path.join(self.dir, "Preisverzeichnis.xlsx")
        make_zip(self.src, {"xl/workbook.xml": WORKBOOK, "xl/_rels/workbook.xml.rels": RELS, "xl/sharedStrings.xml": SHARED,
                            "xl/worksheets/sheet1.xml": SHEET1, "xl/worksheets/sheet2.xml": SHEET2,
                            "xl/worksheets/sheet3.xml": "<worksheet><sheetData/></worksheet>", "docProps/app.xml": APP})
        run("extract", self.src, self.work)
        self.pieces = {p["id"]: p for p in pieces(self.work)}

    def test_short_cells_say_what_they_are_about(self):
        leistung = self.pieces["xl/worksheets/sheet1.xml#1"]
        self.assertEqual(leistung["plain"], "Leistung")
        self.assertIn("Preis- und Leistungsverzeichnis", leistung["context"])
        self.assertIn("Spaltenköpfe: Leistung | Preis je Monat", leistung["context"])
        # a shared text gets the place of its first use: below »Leistung«
        self.assertIn("Spalte „Leistung“", self.pieces["xl/sharedStrings.xml#1"]["context"])
        self.assertIn("„Kontoführung“", self.pieces["xl/sharedStrings.xml#1"]["context"])
        self.assertEqual(self.pieces["xl/workbook.xml#blatt1"]["plain"], "Zinsen")

    def test_sheet_names_are_translated_and_references_follow(self):
        names = {"xl/workbook.xml#blatt0": "Account [management]: fees/charges and more",
                 "xl/workbook.xml#blatt1": "Interest", "xl/workbook.xml#blatt2": "interest"}
        with open(os.path.join(self.work, "uebersetzt-1.json"), "w", encoding="utf-8") as f:
            json.dump({k: names.get(k, p["text"] + " EN") for k, p in self.pieces.items()}, f, ensure_ascii=False)
        out = os.path.join(self.dir, "Price list.xlsx")
        self.assertTrue(run("apply", self.src, self.work, out)["ok"])
        wb = member(out, "xl/workbook.xml")
        sheets = re.findall(r'<sheet name="([^"]*)"', wb)
        self.assertEqual(sheets, ["Account management fees charges", "Interest", "interest (2)"])
        for name in sheets:
            self.assertLessEqual(len(name), 31)
            self.assertNotRegex(name, r"[\[\]:*?/\\]")
        self.assertIn(">'Account management fees charges'!$A$1:$D$6<", wb)
        self.assertIn(">'Interest'!$B$2<", wb)
        s1 = member(out, "xl/worksheets/sheet1.xml")
        self.assertIn("<f>'Interest'!B2*12+'Interest'!B3&amp;\"Zinsen!A1\"</f>", s1)  # not inside a text
        self.assertIn('location="\'Interest\'!A1"', s1)
        self.assertIn("[1]Zinsen!A1", member(out, "xl/worksheets/sheet2.xml"))  # another workbook's sheet
        self.assertIn("<vt:lpstr>Interest</vt:lpstr>", member(out, "docProps/app.xml"))

    def test_sheet_names_left_as_they_were_change_nothing(self):
        translate_all(self.work, lambda p: p["text"] if "#blatt" in p["id"] else p["text"] + " EN")
        out = os.path.join(self.dir, "same.xlsx")
        res = run("apply", self.src, self.work, out)
        self.assertEqual(member(out, "xl/workbook.xml"), WORKBOOK)
        self.assertIn("„Kontoführung“", res["note"])


class Checks(unittest.TestCase):
    """What is wrong with a model's answer (bank texts, fictitious)."""

    def test_gap_marks_and_typos(self):
        p = uebersetzen.problems
        self.assertEqual(p("Der Sollzins beträgt 11,25 % p.a.", "The debit interest rate is [...]"), ["auslassung"])
        self.assertEqual(p("Siehe [...] oben.", "See [...] above."), [])
        self.assertEqual(p("Zwischen der Bank", "[1]Between the bank[/1]"), ["marken"])
        self.assertEqual(p("Siehe Fußnote [1].", "See footnote [1]."), [])
        self.assertEqual(p("⟦1⟧Zwischen ⟦/1⟧⟦2⟧Bank⟦/2⟧", "⟦1⟧Between ⟦/1⟧⟦2⟧bank⟦/2⟧"), [])
        self.assertEqual(p("⟦1⟧Zwischen ⟦/1⟧⟦2⟧Bank⟦/2⟧", "[1]Between [1][2]bank[2]"), ["marken"])
        self.assertEqual(p("Nochmals unser Bedauern, es ist so blöd gelaufen.", "Nochmalmals unser Bedauern.", kind="verbessern"), ["tippfehler"])
        self.assertEqual(p("Nochmals unser Bedauern.", "Nochmals unser tiefes Bedauern.", kind="verbessern"), [])

    def test_address_form(self):
        p = uebersetzen.problems
        self.assertEqual(p("Could you raise my overdraft?", "Können Sie meinen Dispositionskredit erhöhen? Wir melden uns bei Ihnen.", to="de", formality="du"), ["anrede"])
        self.assertEqual(p("Thank you.", "Danke dir. Sie hat angerufen.", to="de", formality="du"), [])  # »Sie« at the start: she
        self.assertEqual(p("Thank you.", "Vielen Dank für Ihre Nachricht.", to="de", formality="du"), ["anrede"])
        self.assertEqual(p("Thank you.", "Danke für deine Nachricht.", to="de", formality="sie"), ["anrede"])
        self.assertEqual(p("Thank you.", "Vielen Dank für Ihre Nachricht.", to="en", formality="du"), [])

    def test_command(self):
        done = subprocess.run([sys.executable, SCRIPT, "pruefe"], input=json.dumps({"source": "Hallo", "result": "Hallo [...]"}),
                              capture_output=True, text=True)
        self.assertEqual(json.loads(done.stdout), {"ok": True, "problems": ["auslassung"]})


if __name__ == "__main__":
    unittest.main()
