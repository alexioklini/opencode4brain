"""scripts/uebersetzen.py: pieces out, translations back, the rest of the file as it was."""

import json
import os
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
        self.assertIsNone(uebersetzen.split_marked("x⟦1⟧a⟦/1⟧", 2))
        self.assertIsNone(uebersetzen.split_marked("⟦1⟧a⟦/2⟧", 2))
        self.assertIsNone(uebersetzen.split_marked("⟦3⟧a⟦/3⟧", 2))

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


if __name__ == "__main__":
    unittest.main()
