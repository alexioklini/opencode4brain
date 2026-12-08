"""PDF fonts and text recognition with PyMuPDF (skipped where PyMuPDF, reportlab or Pillow are missing).

    python -m unittest test_pdf_ocr
"""
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "skills", "uebersetzen", "scripts"))
import uebersetzen  # noqa: E402
import ue_ocr  # noqa: E402
import ue_pdf  # noqa: E402

try:
    import pymupdf as fitz  # noqa: F401
    from PIL import Image, ImageDraw
    from reportlab.pdfgen import canvas
    LIBS = True
except ImportError:
    LIBS = False


def run(*args):
    try:
        uebersetzen.main(list(args))
    except SystemExit:
        pass


def pieces(work):
    out = []
    for name in sorted(os.listdir(work)):
        if name.startswith("teil-"):
            out += json.load(open(os.path.join(work, name), encoding="utf-8"))
    return out


def translate(work, fn):
    json.dump({p["id"]: fn(p) for p in pieces(work)}, open(os.path.join(work, "uebersetzt-1.json"), "w", encoding="utf-8"), ensure_ascii=False)


def spans(path, page=0):
    doc = fitz.open(path)
    out = [s for b in doc[page].get_text("dict")["blocks"] if b["type"] == 0 for l in b["lines"] for s in l["spans"]]
    doc.close()
    return out


SYSTEM_TTF = next((p for p in ["/System/Library/Fonts/Supplemental/Arial.ttf", "C:/Windows/Fonts/arial.ttf",
                                "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"] if os.path.exists(p)), "")


@unittest.skipUnless(LIBS, "PyMuPDF, Pillow and reportlab are needed")
class Fonts(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")

    def tearDown(self):
        shutil.rmtree(self.dir)

    def test_style_size_colour_and_untouched_amounts(self):
        src = os.path.join(self.dir, "Brief.pdf")
        c = canvas.Canvas(src, pagesize=(595, 842))
        c.setFillColorRGB(0.8, 0.1, 0.1)
        c.setFont("Times-Bold", 18)
        c.drawString(50, 780, "Angebot für Sie")
        c.setFillColorRGB(0, 0, 0)
        c.setFont("Helvetica", 11)
        c.drawString(50, 740, "Wir bieten Ihnen folgende Leistungen an.")
        c.setFont("Courier", 10)
        c.drawString(50, 700, "Kundennummer bitte angeben")
        c.drawString(50, 660, "4.800,00 EUR")
        c.save()
        run("extract", src, self.work)
        # an amount comes back as it was: its block is not written anew
        translate(self.work, lambda p: p["text"] if p["text"][:1].isdigit() else "EN " + p["text"])
        out = os.path.join(self.dir, "Brief (Englisch).pdf")
        run("apply", src, self.work, out)
        found = {s["text"].strip(): s for s in spans(out)}
        title = next(s for t, s in found.items() if t.startswith("EN Angebot"))
        self.assertTrue(title["flags"] & ue_pdf.BOLD or "bold" in title["font"].lower(), title["font"])
        self.assertTrue(title["flags"] & ue_pdf.SERIF or any(w in title["font"].lower() for w in ("times", "serif", "georgia")), title["font"])
        self.assertAlmostEqual(title["size"], 18, delta=4)
        self.assertEqual(title["color"] >> 16 & 0xFF > 150, True)  # still red
        body = next(s for t, s in found.items() if t.startswith("EN Wir"))
        self.assertFalse(body["flags"] & ue_pdf.SERIF, body["font"])
        mono = next(s for t, s in found.items() if t.startswith("EN Kunden"))
        self.assertTrue(mono["flags"] & ue_pdf.MONO or "cour" in mono["font"].lower() or "mono" in mono["font"].lower(), mono["font"])
        amount = found["4.800,00 EUR"]
        self.assertIn("Courier", amount["font"])  # not translated: the original text stays as it was
        self.assertNotIn("Wir bieten Ihnen folgende Leistungen an.", found)  # the old text is gone

    @unittest.skipUnless(SYSTEM_TTF, "no TrueType font on this machine")
    def test_embedded_font_is_used_when_it_has_the_letters(self):
        src = os.path.join(self.dir, "Eigen.pdf")
        doc = fitz.open()
        page = doc.new_page()
        page.insert_font(fontname="Hausschrift", fontfile=SYSTEM_TTF)
        page.insert_text((50, 100), "Guten Tag, liebe Kundin", fontname="Hausschrift", fontsize=12)
        doc.save(src)  # the whole font, not a subset
        doc.close()
        blocks = ue_pdf.blocks(src)
        blocks[0]["new"] = "Good day, dear customer"
        report = {}
        ue_pdf.write(src, blocks, os.path.join(self.dir, "a.pdf"), report)
        self.assertEqual(report["embedded"], 1, report)

    def test_subset_font_without_the_letters_takes_a_system_font(self):
        if not SYSTEM_TTF:
            self.skipTest("no TrueType font on this machine")
        from reportlab.pdfbase import pdfmetrics
        from reportlab.pdfbase.ttfonts import TTFont
        pdfmetrics.registerFont(TTFont("Teil", SYSTEM_TTF))
        src = os.path.join(self.dir, "Teil.pdf")
        c = canvas.Canvas(src)
        c.setFont("Teil", 12)
        c.drawString(50, 700, "Abc")  # reportlab embeds only these letters
        c.save()
        blocks = ue_pdf.blocks(src)
        blocks[0]["new"] = "Zyxwvq Ünterschrift"
        report = {}
        ue_pdf.write(src, blocks, os.path.join(self.dir, "b.pdf"), report)
        self.assertEqual(report["embedded"], 0, report)
        self.assertEqual(report["system"] + report["fallback"], 1, report)
        self.assertIn("Zyxwvq", " ".join(s["text"] for s in spans(os.path.join(self.dir, "b.pdf"))))

    def test_marks_keep_bold_inside_a_sentence(self):
        src = os.path.join(self.dir, "Fett.pdf")
        c = canvas.Canvas(src)
        t = c.beginText(50, 700)
        t.setFont("Helvetica", 12); t.textOut("Bitte ")
        t.setFont("Helvetica-Bold", 12); t.textOut("bis Freitag")
        t.setFont("Helvetica", 12); t.textOut(" antworten.")
        c.drawText(t)
        c.save()
        run("extract", src, self.work)
        p = pieces(self.work)[0]
        self.assertEqual(p["text"], "⟦1⟧Bitte⟦/1⟧ ⟦2⟧bis Freitag⟦/2⟧ ⟦3⟧antworten.⟦/3⟧")
        translate(self.work, lambda p: "⟦1⟧Please answer⟦/1⟧ ⟦2⟧by Friday⟦/2⟧ ⟦3⟧.⟦/3⟧")
        out = os.path.join(self.dir, "Fett (Englisch).pdf")
        run("apply", src, self.work, out)
        bold = [s["text"].strip() for s in spans(out) if s["flags"] & ue_pdf.BOLD or "bold" in s["font"].lower()]
        self.assertEqual(bold, ["by Friday"])


@unittest.skipUnless(LIBS, "PyMuPDF, Pillow and reportlab are needed")
class Scans(unittest.TestCase):
    """Text recognition is replaced by known lines: what is tested is what comes after it."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")
        self.recognize = ue_ocr.recognize
        ue_ocr.recognize = lambda path, languages=None: {"engine": "test", "width": 800, "height": 600, "lines": [
            {"text": "Sehr geehrte Frau Huber,", "x": 100, "y": 100, "w": 400, "h": 30, "conf": 1},
            {"text": "bitte senden Sie die Unterlagen.", "x": 100, "y": 200, "w": 500, "h": 30, "conf": 1},
            {"text": "Preis 4,90 €", "x": 100, "y": 300, "w": 300, "h": 30, "conf": 1},
            {"text": "4,90 €", "x": 600, "y": 400, "w": 100, "h": 30, "conf": 1}]}
        img = Image.new("RGB", (800, 600), (240, 236, 225))
        d = ImageDraw.Draw(img)
        for y in (100, 200, 300):
            d.rectangle((100, y + 5, 480, y + 25), fill=(20, 20, 20))
        self.png = os.path.join(self.dir, "Foto.png")
        img.save(self.png)

    def tearDown(self):
        ue_ocr.recognize = self.recognize
        shutil.rmtree(self.dir)

    def test_picture_stays_picture_and_can_be_pdf(self):
        run("extract", self.png, self.work)
        texts = [p["text"] for p in pieces(self.work)]
        self.assertEqual(texts, ["Sehr geehrte Frau Huber,", "bitte senden Sie die Unterlagen.", "Preis 4,90 €"])
        translate(self.work, lambda p: "EN " + p["text"])
        out = os.path.join(self.dir, "Foto (Englisch).png")
        run("apply", self.png, self.work, out)
        self.assertEqual(Image.open(out).size, (800, 600))
        # the old line is covered in its background colour: the black bar is gone
        self.assertGreater(sum(Image.open(out).convert("RGB").getpixel((470, 115))), 400)
        pdf = os.path.join(self.dir, "Foto (Englisch).pdf")
        run("apply", self.png, self.work, pdf)
        doc = fitz.open(pdf)
        text = doc[0].get_text()
        self.assertIn("EN Sehr geehrte Frau Huber", text)  # searchable
        self.assertEqual(len(doc[0].get_images()), 1)       # the photo stays below
        doc.close()

    def test_scanned_pdf_page_is_recognised(self):
        src = os.path.join(self.dir, "Scan.pdf")
        doc = fitz.open()
        page = doc.new_page(width=288, height=216)  # 800 × 600 px at 200 dpi
        page.insert_image(page.rect, filename=self.png)
        doc.save(src)
        doc.close()
        self.assertEqual(ue_pdf.scanned(src), [0])
        run("extract", src, self.work)
        self.assertEqual(len(pieces(self.work)), 3)
        translate(self.work, lambda p: "EN " + p["text"])
        out = os.path.join(self.dir, "Scan (Englisch).pdf")
        run("apply", src, self.work, out)
        doc = fitz.open(out)
        self.assertIn("EN bitte senden Sie die Unterlagen.", doc[0].get_text().replace("\n", " "))
        doc.close()

    def test_paragraphs_from_lines(self):
        lines = [{"text": "Erste Zeile mit Tren-", "x": 10, "y": 10, "w": 300, "h": 20},
                 {"text": "nung und mehr", "x": 10, "y": 34, "w": 200, "h": 20},
                 {"text": "Neuer Absatz", "x": 10, "y": 120, "w": 200, "h": 20}]
        self.assertEqual([b["text"] for b in self.recognize.__globals__["paragraphs"](lines)],
                         ["Erste Zeile mit Trennung und mehr", "Neuer Absatz"])


if __name__ == "__main__":
    unittest.main()
