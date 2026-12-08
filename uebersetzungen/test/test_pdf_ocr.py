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


@unittest.skipUnless(LIBS and SYSTEM_TTF, "PyMuPDF, Pillow, reportlab and a TrueType font are needed")
class SoftHyphens(unittest.TestCase):
    """beta 71: »KD-4711-0815« came out of the translated PDF as »KD\u00ad4711\u00ad0815«."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.dir)

    def test_font_without_the_twin_of_the_hyphen(self):
        from fontTools.ttLib import TTFont
        import io
        cmap = TTFont(io.BytesIO(ue_pdf.clean(open(SYSTEM_TTF, "rb").read())))["cmap"].getBestCmap()
        self.assertIn(0x2D, cmap)
        self.assertNotIn(0xAD, cmap)
        self.assertNotIn(0xA0, cmap)

    def test_written_hyphens_read_back_as_hyphens(self):
        doc = fitz.open()
        page = doc.new_page()
        pix = fitz.Pixmap(fitz.csRGB, fitz.IRect(0, 0, 600, 800), False)
        pix.clear_with(255)
        ue_pdf.scan_block(page, pix, {"bbox": [50, 50, 400, 100], "new": "Customer number: KD-4711-0815", "size": 11})
        out = os.path.join(self.dir, "a.pdf")
        doc.subset_fonts()
        doc.save(out)
        doc.close()
        doc = fitz.open(out)
        text = doc[0].get_text()
        doc.close()
        self.assertIn("KD-4711-0815", text)
        self.assertNotIn("\u00ad", text)

    def test_soft_hyphen_in_a_pdf_is_read_as_hyphen(self):
        src = os.path.join(self.dir, "Weich.pdf")
        doc = fitz.open()
        page = doc.new_page()
        page.insert_font(fontname="F", fontfile=SYSTEM_TTF)
        page.insert_text((50, 100), "Kundennummer KD\u00ad4711\u00ad0815", fontname="F", fontsize=11)
        page.insert_text((50, 114), "der Kredit\u00ad", fontname="F", fontsize=11)
        page.insert_text((50, 128), "rahmen steigt", fontname="F", fontsize=11)
        doc.save(src)
        doc.close()
        found = " ".join(b["text"] for b in ue_pdf.blocks(src))
        self.assertNotIn("\u00ad", found)
        self.assertIn("KD-4711-0815", found)
        self.assertIn("Kreditrahmen", found)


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

    def test_form_rows_are_one_piece_each(self):
        # beta 71: value boxes start higher than their labels; each row is one piece, label first
        ue_ocr.recognize = lambda path, languages=None: {"engine": "windows", "width": 800, "height": 600, "lines": [
            {"text": "Erika Musterfrau", "x": 400, "y": 96, "w": 200, "h": 26, "conf": 1, "tight": True},
            {"text": "Name des Kontoinhabers:", "x": 100, "y": 100, "w": 260, "h": 22, "conf": 1, "tight": True},
            {"text": "Hamburg, 15.02.2027", "x": 300, "y": 196, "w": 220, "h": 24, "conf": 1, "tight": True},
            {"text": "Ort, Datum:", "x": 100, "y": 200, "w": 150, "h": 24, "conf": 1, "tight": True}]}
        run("extract", self.png, self.work)
        self.assertEqual([p["text"] for p in pieces(self.work)], ["Name des Kontoinhabers: Erika Musterfrau", "Ort, Datum: Hamburg, 15.02.2027"])

    def test_paragraphs_from_lines(self):
        lines = [{"text": "Erste Zeile mit Tren-", "x": 10, "y": 10, "w": 300, "h": 20},
                 {"text": "nung und mehr", "x": 10, "y": 34, "w": 200, "h": 20},
                 {"text": "Neuer Absatz", "x": 10, "y": 120, "w": 200, "h": 20}]
        self.assertEqual([b["text"] for b in self.recognize.__globals__["paragraphs"](lines)],
                         ["Erste Zeile mit Trennung und mehr", "Neuer Absatz"])


class FakeRouter:
    """A stand-in for the router's apple-vision-ocr: answers Markdown, remembers what it got."""

    def __init__(self, markdown, status=200):
        import http.server
        import threading
        outer = self
        self.seen = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                outer.seen.append((self.path, self.headers.get("Authorization"), body))
                answer = json.dumps({"choices": [{"message": {"role": "assistant", "content": markdown}}]}).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(answer)))
                self.end_headers()
                self.wfile.write(answer)

            def log_message(self, *args):
                pass

        self.server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = "http://127.0.0.1:%d/v1" % self.server.server_port

    def close(self):
        self.server.shutdown()
        self.server.server_close()


MD = "# Kontoeröffnung\n\nName des **Kontoinhabers**: Erika Musterfrau\n\n| Feld | Wert |\n|---|---|\n| IBAN | DE02 1203 0000 0000 2020 51 |\n\n---\n\n- Unterschrift"


@unittest.skipUnless(LIBS, "PyMuPDF, Pillow and reportlab are needed")
class RouterOcr(unittest.TestCase):
    """A Mac whose Vision finds nothing (no Apple text models): the router's apple-vision-ocr."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.work = os.path.join(self.dir, "arbeit")
        self.router = FakeRouter(MD)
        self.env = dict(os.environ)
        os.environ.update(UEBERSETZEN_ROUTER_URL=self.router.url, UEBERSETZEN_ROUTER_KEY="geheim-123")
        self.vision, self.platform = ue_ocr._vision, ue_ocr.sys.platform
        ue_ocr._vision = lambda path: (_ for _ in ()).throw(ue_ocr.OcrError("Das Bild lässt sich nicht lesen."))
        ue_ocr.sys.platform = "darwin"
        os.environ["UEBERSETZEN_TESSERACT"] = "/nicht/da"
        img = Image.new("RGB", (800, 600), (250, 250, 250))
        ImageDraw.Draw(img).rectangle((100, 100, 500, 130), fill=(10, 10, 10))
        self.png = os.path.join(self.dir, "Formular.png")
        img.save(self.png)

    def tearDown(self):
        ue_ocr._vision, ue_ocr.sys.platform = self.vision, self.platform
        os.environ.clear()
        os.environ.update(self.env)
        self.router.close()
        shutil.rmtree(self.dir)

    def test_markdown_paragraphs(self):
        self.assertEqual(ue_ocr.markdown_paragraphs(MD),
                         ["Kontoeröffnung", "Name des Kontoinhabers: Erika Musterfrau", "Feld | Wert",
                          "IBAN | DE02 1203 0000 0000 2020 51", "Unterschrift"])

    def test_vision_fails_router_reads_and_page_is_rewritten(self):
        found = ue_ocr.recognize(self.png)
        self.assertEqual(found["engine"], "router")
        path, auth, body = self.router.seen[0]
        self.assertEqual(path, "/v1/chat/completions")
        self.assertEqual(auth, "Bearer geheim-123")
        self.assertEqual(body["model"], "apple-vision-ocr")
        self.assertTrue(body["messages"][0]["content"][0]["image_url"]["url"].startswith("data:image/png;base64,"))
        run("extract", self.png, self.work)
        self.assertNotIn("geheim-123", "".join(open(os.path.join(self.work, n), encoding="utf-8", errors="ignore").read()
                                              for n in os.listdir(self.work) if n.endswith(".json")))
        self.assertEqual(len(pieces(self.work)), 5)
        translate(self.work, lambda p: "EN " + p["text"])
        pdf = os.path.join(self.dir, "Formular (Englisch).pdf")
        run("apply", self.png, self.work, pdf)
        doc = fitz.open(pdf)
        self.assertIn("EN Name des Kontoinhabers: Erika Musterfrau", doc[0].get_text().replace("\n", " "))
        doc.close()
        out = os.path.join(self.dir, "Formular (Englisch).png")
        run("apply", self.png, self.work, out)
        self.assertEqual(Image.open(out).size, (800, 600))

    def test_key_from_opencode_json(self):
        del os.environ["UEBERSETZEN_ROUTER_URL"], os.environ["UEBERSETZEN_ROUTER_KEY"]
        conf = os.path.join(self.dir, "xdg", "opencode")
        os.makedirs(conf)
        json.dump({"provider": {"llmrouter": {"options": {"baseURL": "{file:llmrouter.url}", "apiKey": "{file:llmrouter.key}"}}}},
                  open(os.path.join(conf, "opencode.json"), "w"))
        open(os.path.join(conf, "llmrouter.url"), "w").write(self.router.url + "/\n")
        open(os.path.join(conf, "llmrouter.key"), "w").write("geheim-456\n")
        os.environ["XDG_CONFIG_HOME"] = os.path.join(self.dir, "xdg")
        self.assertEqual(ue_ocr.router_access(), (self.router.url, "geheim-456"))

    def test_router_refuses_in_plain_words(self):
        self.router.close()
        self.router = FakeRouter("", status=403)
        os.environ["UEBERSETZEN_ROUTER_URL"] = self.router.url
        with self.assertRaises(ue_ocr.OcrError) as caught:
            ue_ocr.recognize(self.png)
        self.assertIn("nicht freigegeben", str(caught.exception))
        self.assertNotIn("geheim", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
