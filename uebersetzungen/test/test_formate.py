"""Real files per format, made with the Office libraries of the opencode4brain Python (python-docx,
python-pptx, openpyxl, reportlab, pdfplumber, pypdf): after the translation the structure is the
same (paragraphs, tables, styles, slides, shapes, sheets, formulas, pictures, pages) and only the
text changed. Skipped where a library is missing."""

import io
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "..", "skills", "uebersetzen", "scripts", "uebersetzen.py")


def have(*modules):
    try:
        for m in modules:
            __import__(m)
        return True
    except ImportError:
        return False


def png(width=4, height=4):
    import struct
    import zlib

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    raw = b"".join(b"\x00" + b"\x80\x40\x20" * width for _ in range(height))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


PNG = png()


class Formats(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()

    def translate(self, src, target):
        work = os.path.join(self.dir, "arbeit-" + os.path.basename(target))
        res = json.loads(subprocess.run([sys.executable, SCRIPT, "extract", src, work], capture_output=True, text=True).stdout)
        self.assertTrue(res["ok"], res)
        done = {}
        for name in sorted(os.listdir(work)):
            if name.startswith("teil-"):
                with open(os.path.join(work, name), encoding="utf-8") as f:
                    for p in json.load(f):
                        # keep the marks: »EN « before every part
                        done[p["id"]] = re.sub(r"(⟦\d+⟧)", r"\1EN ", p["text"]) if "⟦" in p["text"] else "EN " + p["text"]
        with open(os.path.join(work, "uebersetzt-1.json"), "w", encoding="utf-8") as f:
            json.dump(done, f, ensure_ascii=False)
        res = json.loads(subprocess.run([sys.executable, SCRIPT, "apply", src, work, target], capture_output=True, text=True).stdout)
        self.assertTrue(res["ok"], res)
        return done

    @unittest.skipUnless(have("docx"), "python-docx")
    def test_word(self):
        import docx
        from docx.shared import Pt
        d = docx.Document()
        d.add_heading("Mietvertrag", 1)
        p = d.add_paragraph("Der Mieter ")
        r = p.add_run("zahlt pünktlich")
        r.bold = True
        p.add_run(" am Monatsersten.")
        d.add_paragraph("Erster Punkt", style="List Bullet")
        d.add_paragraph("Zweiter Punkt", style="List Number")
        t = d.add_table(rows=2, cols=2)
        t.style = "Table Grid"
        t.cell(0, 0).text, t.cell(0, 1).text, t.cell(1, 0).text, t.cell(1, 1).text = "Miete", "1.200,00 €", "Kaution", "3.600,00 €"
        d.add_picture(io.BytesIO(PNG))
        d.sections[0].header.paragraphs[0].text = "Vertraulich"
        d.sections[0].footer.paragraphs[0].text = "Seite"
        big = d.add_paragraph("Große Schrift")
        big.runs[0].font.size = Pt(18)
        src = os.path.join(self.dir, "Vertrag.docx")
        d.save(src)
        out = os.path.join(self.dir, "Vertrag (Englisch).docx")
        self.translate(src, out)
        a, b = docx.Document(src), docx.Document(out)
        self.assertEqual(len(a.paragraphs), len(b.paragraphs))
        self.assertEqual([p.style.name for p in a.paragraphs], [p.style.name for p in b.paragraphs])
        self.assertEqual(len(b.tables), 1)
        self.assertEqual(b.tables[0].style.name, "Table Grid")
        self.assertEqual(b.tables[0].cell(0, 0).text, "EN Miete")
        self.assertEqual(b.tables[0].cell(0, 1).text, "1.200,00 €")  # amounts are not touched
        self.assertEqual(len(b.inline_shapes), 1)
        self.assertEqual(b.sections[0].header.paragraphs[0].text, "EN Vertraulich")
        self.assertEqual(b.sections[0].footer.paragraphs[0].text, "EN Seite")
        runs = b.paragraphs[1].runs
        self.assertEqual([(r.text, r.bold) for r in runs], [("EN Der Mieter ", None), ("EN zahlt pünktlich", True), ("EN  am Monatsersten.", None)])
        self.assertEqual(b.paragraphs[-1].runs[0].font.size, Pt(18))
        self.assertEqual(b.paragraphs[0].text, "EN Mietvertrag")

    @unittest.skipUnless(have("pptx"), "python-pptx")
    def test_powerpoint(self):
        from pptx import Presentation
        from pptx.util import Inches
        pr = Presentation()
        s = pr.slides.add_slide(pr.slide_layouts[1])
        s.shapes.title.text = "Quartalsbericht"
        s.placeholders[1].text = "Umsatz gestiegen"
        s.notes_slide.notes_text_frame.text = "Sprechernotiz"
        s2 = pr.slides.add_slide(pr.slide_layouts[5])
        s2.shapes.title.text = "Zahlen"
        table = s2.shapes.add_table(2, 2, Inches(1), Inches(2), Inches(6), Inches(1)).table
        table.cell(0, 0).text, table.cell(0, 1).text = "Region", "Wert"
        table.cell(1, 0).text, table.cell(1, 1).text = "Nord", "42"
        s2.shapes.add_picture(io.BytesIO(PNG), Inches(1), Inches(4))
        src = os.path.join(self.dir, "Bericht.pptx")
        pr.save(src)
        out = os.path.join(self.dir, "Bericht (Englisch).pptx")
        self.translate(src, out)
        a, b = Presentation(src), Presentation(out)
        self.assertEqual(len(a.slides), len(b.slides))
        for x, y in zip(a.slides, b.slides):
            self.assertEqual([sh.shape_type for sh in x.shapes], [sh.shape_type for sh in y.shapes])
            self.assertEqual([(sh.left, sh.top, sh.width, sh.height) for sh in x.shapes], [(sh.left, sh.top, sh.width, sh.height) for sh in y.shapes])
        self.assertEqual(b.slides[0].shapes.title.text, "EN Quartalsbericht")
        self.assertEqual(b.slides[0].notes_slide.notes_text_frame.text, "EN Sprechernotiz")
        cells = [sh for sh in b.slides[1].shapes if sh.has_table][0].table
        self.assertEqual((cells.cell(0, 0).text, cells.cell(1, 1).text), ("EN Region", "42"))

    @unittest.skipUnless(have("openpyxl"), "openpyxl")
    def test_excel(self):
        import openpyxl
        from openpyxl.styles import Font
        wb = openpyxl.Workbook()
        ws = wb.active
        ws.title = "Preise"
        ws["A1"], ws["B1"] = "Artikel", "Preis"
        ws["A1"].font = Font(bold=True)
        ws["A2"], ws["B2"] = "Schraube", 0.25
        ws["A3"], ws["B3"] = "Summe", "=SUM(B2:B2)"
        ws.column_dimensions["A"].width = 30
        notes = wb.create_sheet("Hinweise")
        notes["A1"], notes["B1"] = "Preise ohne Mehrwertsteuer", "=Preise!B2*2"
        src = os.path.join(self.dir, "Preisliste.xlsx")
        wb.save(src)
        out = os.path.join(self.dir, "Preisliste (Englisch).xlsx")
        self.translate(src, out)
        b = openpyxl.load_workbook(out)
        # sheet names are translated; formulas follow them
        self.assertEqual(b.sheetnames, ["EN Preise", "EN Hinweise"])
        self.assertEqual(b["EN Hinweise"]["B1"].value, "='EN Preise'!B2*2")
        ws = b["EN Preise"]
        self.assertEqual((ws["A1"].value, ws["A1"].font.bold), ("EN Artikel", True))
        self.assertEqual((ws["B2"].value, ws["B3"].value), (0.25, "=SUM(B2:B2)"))
        self.assertEqual(ws.column_dimensions["A"].width, 30)
        self.assertEqual(b["EN Hinweise"]["A1"].value, "EN Preise ohne Mehrwertsteuer")

    @unittest.skipUnless(have("reportlab", "pdfplumber", "pypdf"), "reportlab, pdfplumber, pypdf")
    def test_pdf_stays_pdf(self):
        import pdfplumber
        from reportlab.pdfgen import canvas
        from reportlab.lib.utils import ImageReader
        src = os.path.join(self.dir, "Angebot.pdf")
        c = canvas.Canvas(src, pagesize=(595, 842))
        c.setFont("Helvetica-Bold", 20)
        c.drawString(50, 780, "Angebot")
        c.setFont("Helvetica", 11)
        c.drawString(50, 740, "Wir bieten Ihnen folgende Leistungen an.")
        c.drawString(50, 726, "Die Preise gelten bis Jahresende.")
        c.rect(50, 600, 200, 80)
        c.drawImage(ImageReader(io.BytesIO(PNG)), 300, 600, 40, 40)
        c.drawString(50, 560, "4.800,00 EUR")
        c.showPage()
        c.drawString(50, 780, "Zweite Seite")
        c.save()
        out = os.path.join(self.dir, "Angebot (Englisch).pdf")
        self.translate(src, out)
        with pdfplumber.open(src) as a, pdfplumber.open(out) as b:
            self.assertEqual(len(a.pages), len(b.pages))
            self.assertEqual(len(a.pages[0].rects), len(b.pages[0].rects))
            self.assertEqual(len(a.pages[0].images), len(b.pages[0].images))
            text = b.pages[0].extract_text()
            self.assertIn("EN Angebot", text)
            self.assertIn("EN Wir bieten Ihnen folgende Leistungen an. Die Preise gelten bis Jahresende.", " ".join(text.split("\n")))
            self.assertIn("4.800,00 EUR", text)
            self.assertNotIn("\nAngebot", "\n" + text)  # the old text is gone, not only covered
            self.assertIn("EN Zweite Seite", b.pages[1].extract_text())


if __name__ == "__main__":
    unittest.main()
