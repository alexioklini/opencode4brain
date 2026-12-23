"""belege.py pruefen (skills/belege/scripts): sums, formulas, ranges, shares, percent changes,
weekdays and the same figure twice, on small files written here.

Run with the Python of the office environment:
    <python-env>/venv/bin/python -m unittest test/test_belege.py
"""

from __future__ import annotations

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent.parent / "skills" / "belege" / "scripts" / "belege.py"
sys.path.insert(0, str(SCRIPT.parent))
import belege  # noqa: E402


def arts(result):
    return sorted(b["art"] for b in result["befunde"])


class Numbers(unittest.TestCase):
    def test_german_numbers(self):
        self.assertEqual(belege.parse_number("1.250"), (1250.0, 0))
        self.assertEqual(belege.parse_number("4,35"), (4.35, 2))
        self.assertEqual(belege.parse_number("1.250,5 €"), (1250.5, 1))
        self.assertEqual(belege.parse_number("-2 %"), (-2.0, 0))
        self.assertIsNone(belege.parse_number("Q1"))
        self.assertEqual(belege.fmt(1250.5, 1), "1.250,5")

    def test_rounding_one_unit_of_the_last_digit(self):
        self.assertTrue(belege.close(12, 11.5, 0))
        self.assertFalse(belege.close(12, 10.9, 0))
        self.assertTrue(belege.close(4.4, 4.35, 1))


class Files(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())

    def write(self, name, text):
        p = self.dir / name
        p.write_text(text, encoding="utf-8")
        return p

    def test_markdown_table_total_and_shares(self):
        p = self.write("bericht.md", "\n".join([
            "# Bericht", "",
            "| Bereich | Betrag | Anteil % |", "|---|---|---|",
            "| A | 500 | 40 |", "| B | 400 | 33 |", "| C | 300 | 28 |",
            "| Summe | 1.250 | 101 |", "",
            "Der Umsatz stieg von 100 auf 110 (+12 %).",
            "Die Sitzung ist am Montag, 15.12.2026.",
            "Der Umsatz lag bei 4,35 Mio. Euro. Später: Umsatz 4,53 Mio. Euro.",
        ]))
        result = belege.pruefen(p)
        self.assertEqual(arts(result), ["anteile", "kennzahl", "prozent", "summe", "wochentag"])
        texts = " | ".join(b["text"] for b in result["befunde"])
        self.assertIn("Summe 1.250, gerechnet 1.200", texts)
        self.assertIn("101 %", texts)
        self.assertIn("ist ein Dienstag", texts)
        self.assertIn("sind 10,0 %, nicht 12 %", texts)

    def test_blocks_of_one_sheet_and_rates_are_no_shares(self):
        rows = [["Kredite", None], ["Volumen", 285700], ["Mittel", 18], [None, None], ["Monat", "Anzahl"], ["Okt", 5], ["Nov", 6], ["Dez", 7], ["Gesamt", 18]]
        self.assertEqual(belege.check_table(rows, "a.xlsx"), [])
        rows[-1][1] = 19
        self.assertEqual([f["text"] for f in belege.check_table(rows, "a.xlsx")], ["Gesamt 19, gerechnet 18"])
        self.assertEqual(belege.check_table([["Monat", "Quote %"], ["Okt", 57.1], ["Nov", 58.0], ["Dez", 58.2]], "a.xlsx"), [])
        # the rate in the total row of a second table is no sum (both VMs, Beta 290)
        two = [["Region", "Betrag"], ["Ost", 5], ["West", 6], ["Summe", 11], [None, None, None, None], ["Monat", "Anfragen", "Erledigt", "Quote"],
               ["Okt", 10, 8, 0.8], ["Nov", 20, 15, 0.75], ["Dez", 30, 27, 0.9], ["Gesamt", 60, 50, 0.8333]]
        self.assertEqual(belege.check_table(two, "a.xlsx"), [])
        # the rest of a loan and other formulas that add nothing up; a wrong sum is still found
        plan = [["Jahr", "Tilgung", "Restschuld"], [1, 40, 60], [2, 60, 0], ["Gesamt", 100, 0]]
        text = {(3, 1): "=SUM(B2:B3)", (3, 2): "=C3"}
        self.assertEqual(belege.check_table(plan, "a.xlsx", None, None, lambda r, c: text.get((r, c))), [])
        plan[-1][1] = 101
        self.assertEqual(len(belege.check_table(plan, "a.xlsx", None, None, lambda r, c: text.get((r, c)))), 1)
        two[-1][1] = 61
        self.assertEqual([f["text"] for f in belege.check_table(two, "a.xlsx")], ["Gesamt 61, gerechnet 60"])
        self.assertEqual(len(belege.check_table([["Branche", "Prozent"], ["Bau", 31], ["Handel", 22], ["Rest", 45]], "a.xlsx")), 1)

    def test_correct_markdown_has_no_findings(self):
        p = self.write("ok.md", "\n".join([
            "| Bereich | Betrag | Anteil % |", "|---|---|---|",
            "| A | 500 | 41,7 |", "| B | 400 | 33,3 |", "| C | 300 | 25,0 |", "| Summe | 1.200 | 100,0 |", "",
            "Der Umsatz stieg von 100 auf 112 (+12 %). Am Dienstag, 15.12.2026, tagt der Ausschuss.",
            "Der Umsatz lag bei 4,35 Mio. Euro, der Umsatz von 4.350 Tsd. Euro ist derselbe.",
        ]))
        self.assertEqual(belege.pruefen(p)["befunde"], [])

    def test_csv(self):
        p = self.write("t.csv", "Posten;Betrag\nA;1.000,50\nB;200\nGesamt;1.300,50\n")
        result = belege.pruefen(p)
        self.assertEqual(arts(result), ["summe"])
        self.assertIn("gerechnet 1.200,50", result["befunde"][0]["text"])

    def test_impossible_date(self):
        p = self.write("d.md", "Frist ist der 31.02.2026.")
        self.assertEqual(arts(belege.pruefen(p)), ["datum"])

    def test_xlsx_formula_range_and_typed_total(self):
        import openpyxl
        wb = openpyxl.Workbook()
        ws = wb.active
        ws.title = "Q1"
        ws.append(["Posten", "Betrag"])
        for name, v in [("A", 100), ("B", 200), ("C", 300), ("D", 400)]:
            ws.append([name, v])
        ws.append(["Summe", "=SUM(B2:B4)"])    # B5 left out
        ws.append(["Gesamt", 900])             # typed, should be 1000
        p = self.dir / "planung.xlsx"
        wb.save(p)
        result = belege.pruefen(p)
        self.assertIn("bereich", arts(result))
        self.assertIn("summe", arts(result))
        bereich = next(b for b in result["befunde"] if b["art"] == "bereich")
        self.assertEqual(bereich["where"], "Blatt Q1, B6")
        summe = next(b for b in result["befunde"] if b["art"] == "summe")
        self.assertIn("Blatt Q1", summe["where"])
        self.assertIn("gerechnet 1.000", summe["text"])

    def test_xlsx_cells_as_claims_with_row_and_column_title(self):
        import openpyxl
        wb = openpyxl.Workbook()
        ws = wb.active
        ws.title = "Q3"
        ws.append(["Posten", "Umsatz 2026", "Anteil"])
        ws.append(["Kredite", 4.35, 0.485])
        ws.append(["Zinsergebnis", 1250, 0.12])
        ws.append([None, 7, None])           # no row title: the column title is enough
        ws.append([None, None, None])
        ws["E9"] = 3                         # nothing left or above: left out
        for r in (2, 3):
            ws.cell(r, 3).number_format = "0.0%"
        p = self.dir / "zahlen.xlsx"
        wb.save(p)
        got = belege.zellen(p)["zellen"]
        self.assertEqual([(c["text"], c["blatt"] + "!" + c["zelle"]) for c in got], [
            ("Kredite Umsatz 2026: 4,35", "Q3!B2"), ("Kredite Anteil: 48,5 %", "Q3!C2"),
            ("Zinsergebnis Umsatz 2026: 1.250", "Q3!B3"), ("Zinsergebnis Anteil: 12,0 %", "Q3!C3"), ("Umsatz 2026: 7", "Q3!B4")])
        # a scale or currency in a title goes after the value
        wb2 = openpyxl.Workbook()
        wb2.active.append(["Posten", "Betrag (Tsd. €)"])
        wb2.active.append(["Personal", 1200])
        wb2.save(self.dir / "einheit.xlsx")
        self.assertEqual(belege.zellen(self.dir / "einheit.xlsx")["zellen"][0]["text"], "Personal Betrag: 1.200 Tsd. €")
        out = self.dir / "z.json"
        r = subprocess.run([sys.executable, str(SCRIPT), "zellen", str(p), "--json", str(out)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(len(json.loads(out.read_text(encoding="utf-8"))["zellen"]), 5)

    def test_xlsx_stored_value_against_formula(self):
        # a cached value Excel stored that no longer fits the cells (written by hand into the XML)
        import openpyxl
        import zipfile
        wb = openpyxl.Workbook()
        ws = wb.active
        ws.append(["Posten", "Betrag"])
        ws.append(["A", 100])
        ws.append(["B", 200])
        ws.append(["Total", "=SUM(B2:B3)"])
        p = self.dir / "cache.xlsx"
        wb.save(p)
        q = self.dir / "cache2.xlsx"
        with zipfile.ZipFile(p) as zin, zipfile.ZipFile(q, "w") as zout:
            for item in zin.infolist():
                data = zin.read(item.filename)
                if item.filename == "xl/worksheets/sheet1.xml":
                    data = data.replace(b"<f>SUM(B2:B3)</f><v></v>", b"<f>SUM(B2:B3)</f><v>350</v>").replace(
                        b"<f>SUM(B2:B3)</f>", b"<f>SUM(B2:B3)</f><v>350</v>", 1) if b"<v>350</v>" not in data else data
                zout.writestr(item, data)
        result = belege.pruefen(q)
        self.assertIn("formel", arts(result))
        self.assertIn("die Formel ergibt 300", " ".join(b["text"] for b in result["befunde"]))

    def test_docx(self):
        import docx
        d = docx.Document()
        d.add_paragraph("Die Sitzung ist am Montag, 15.12.2026. Das Ergebnis stieg von 200 auf 210, ein Plus von 10 %.")
        t = d.add_table(rows=4, cols=2)
        for r, (a, b) in enumerate([("Posten", "Betrag"), ("A", "10"), ("B", "20"), ("Summe", "40")]):
            t.cell(r, 0).text, t.cell(r, 1).text = a, b
        p = self.dir / "bericht.docx"
        d.save(p)
        self.assertEqual(arts(belege.pruefen(p)), ["prozent", "summe", "wochentag"])

    def test_command_line_json_and_summary(self):
        p = self.write("x.md", "| Posten | Betrag |\n|---|---|\n| A | 1 |\n| B | 2 |\n| Summe | 4 |\n")
        out = self.dir / "out.json"
        run = subprocess.run([sys.executable, str(SCRIPT), "pruefen", str(p), "--json", str(out)], capture_output=True, text=True)
        self.assertEqual(run.returncode, 0)
        self.assertTrue(run.stdout.startswith("x.md: 1 Befund"))
        self.assertEqual(json.loads(out.read_text())["befunde"][0]["art"], "summe")
        self.assertEqual(subprocess.run([sys.executable, str(SCRIPT), "pruefen", str(self.dir / "fehlt.md")]).returncode, 2)
        done = subprocess.run([sys.executable, str(SCRIPT), "pruefen", str(self.write("a.txt", "x"))], capture_output=True, text=True)
        self.assertEqual(done.returncode, 4)
        # said in words (Beta 257 win: a silent 4 made the Prüfer try ls, echo, 2>&1)
        self.assertIn("a.txt: wird nicht nachgerechnet", done.stdout)
        self.assertIn("mit read", done.stdout)



class Detail(unittest.TestCase):
    """The detailed check: annotated copies (original untouched), the report, the cost."""

    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())

    def test_xlsx_copy_with_comments_and_fill_original_untouched(self):
        import openpyxl
        wb = openpyxl.Workbook()
        ws = wb.active
        ws.title = "Q1"
        ws.append(["Posten", "Betrag"])
        for name, v in [("A", 100), ("B", 200), ("C", 300), ("D", 400)]:
            ws.append([name, v])
        ws.append(["Summe", "=SUM(B2:B4)"])
        p = self.dir / "Planung.xlsx"
        wb.save(p)
        before = p.read_bytes()
        found = belege.pruefen(p)["befunde"] + [{"art": "einschaetzung", "text": "Plan wirkt knapp", "where": ""}]
        done = belege.annotieren(p, found, folder=self.dir)
        self.assertEqual(Path(done["kopie"]).name, "Planung (geprüft).xlsx")
        self.assertEqual(p.read_bytes(), before)
        copy = openpyxl.load_workbook(done["kopie"])
        cell = copy["Q1"]["B6"]
        self.assertIn("lässt B5 aus", cell.comment.text)
        self.assertEqual(cell.fill.start_color.rgb[-6:], belege.FILL_BAD)
        self.assertEqual(copy["Prüfhinweise"]["B2"].value, "Plan wirkt knapp")
        # again: a second copy, never over the first
        self.assertEqual(Path(belege.annotieren(p, found, folder=self.dir)["kopie"]).name, "Planung (geprüft) 2.xlsx")

    def test_docx_copy_with_word_comments(self):
        import docx
        d = docx.Document()
        d.add_paragraph("Die Sitzung ist am Montag, 15.12.2026.")
        t = d.add_table(rows=4, cols=2)
        for r, (a, b) in enumerate([("Posten", "Betrag"), ("A", "10"), ("B", "20"), ("Summe", "40")]):
            t.cell(r, 0).text, t.cell(r, 1).text = a, b
        p = self.dir / "Bericht.docx"
        d.save(p)
        found = belege.pruefen(p)["befunde"]
        self.assertTrue(all("suche" in b or "tabelle" in b for b in found))
        done = belege.annotieren(p, found, folder=self.dir)
        self.assertEqual(done["angebracht"], len(found))
        copy = docx.Document(done["kopie"])
        texts = [c.text for c in copy.comments] if hasattr(copy, "comments") else []
        self.assertTrue(any("Wochentag" in t or "Montag" in t or "Dienstag" in t for t in texts), texts)
        self.assertTrue(any("gerechnet 30" in t for t in texts), texts)
        # without comment support: a highlighted note in the text
        out = self.dir / "alt.docx"
        belege.annotate_docx(str(p), found, str(out), comments=False)
        self.assertIn("[Prüfung:", "\n".join(x.text for x in docx.Document(out).paragraphs))

    def test_pptx_copy_with_slide_comments(self):
        import zipfile
        from pptx import Presentation
        prs = Presentation()
        for title in ("Quartal Q3", "Umsatz 4,35 Mio. Euro", "Ausblick"):
            slide = prs.slides.add_slide(prs.slide_layouts[1])
            slide.shapes.title.text = title
        p = self.dir / "Vortrag.pptx"
        prs.save(p)
        before = p.read_bytes()
        found = [{"art": "kennzahl", "text": "4,53 laut Quelle", "suche": "Umsatz 4,35"},
                 {"art": "summe", "text": "Ausblick ohne Beleg", "folie": 3},
                 {"art": "einschaetzung", "text": "ohne Stelle", "where": "Abschnitt X"}]
        done = belege.annotieren(p, found, folder=self.dir)
        self.assertEqual(Path(done["kopie"]).name, "Vortrag (geprüft).pptx")
        self.assertEqual((done["angebracht"], done["ohne_stelle"]), (2, 1))
        self.assertEqual(p.read_bytes(), before)
        self.assertEqual(len(Presentation(done["kopie"]).slides), 3)   # the copy loads
        z = zipfile.ZipFile(done["kopie"])
        types = z.read("[Content_Types].xml").decode()
        self.assertIn('PartName="/ppt/commentAuthors.xml"', types)
        self.assertIn("presentationml.comments+xml", types)
        self.assertIn('name="Brain Agent" initials="BA"', z.read("ppt/commentAuthors.xml").decode())
        self.assertIn("relationships/commentAuthors", z.read("ppt/_rels/presentation.xml.rels").decode())

        def comments(n):
            rels = z.read(f"ppt/slides/_rels/slide{n}.xml.rels").decode()
            target = __import__("re").search(r'relationships/comments" Target="\.\./([^"]+)"', rels)
            return z.read("ppt/" + target.group(1)).decode() if target else ""
        self.assertIn("ohne Stelle (Stelle: Abschnitt X)", comments(1))
        self.assertIn("4,53 laut Quelle", comments(2))
        self.assertIn("Ausblick ohne Beleg", comments(3))
        self.assertNotIn("Ausblick ohne Beleg", comments(2))

    def test_pdf_copy_with_notes(self):
        try:
            import pypdf  # noqa: F401
            from reportlab.pdfgen import canvas
        except ImportError:
            self.skipTest("pypdf or reportlab missing")
        p = self.dir / "Quartalsbericht.pdf"
        c = canvas.Canvas(str(p))
        for line in ("Seite eins", "Der Umsatz lag bei 4,35 Mio. Euro.", "Ende"):
            c.drawString(72, 700, line)
            c.showPage()
        c.save()
        before = p.read_bytes()
        found = [{"art": "kennzahl", "text": "4,53 laut Tabelle", "suche": "4,35 Mio. Euro"},
                 {"art": "summe", "text": "auf Seite drei", "seite": 3},
                 {"art": "summe", "text": "aus where", "where": "Quartalsbericht.pdf, S. 3"},
                 {"art": "einschaetzung", "text": "ohne Stelle"}]
        done = belege.annotieren(p, found, folder=self.dir)
        self.assertEqual(Path(done["kopie"]).name, "Quartalsbericht (geprüft).pdf")
        self.assertEqual((done["angebracht"], done["ohne_stelle"]), (3, 1))
        self.assertEqual(p.read_bytes(), before)
        pages = pypdf.PdfReader(done["kopie"]).pages
        annots = [[a.get_object() for a in (page.get("/Annots") or [])] for page in pages]
        kinds = [sorted(str(a["/Subtype"]) for a in page) for page in annots]
        self.assertEqual(kinds, [["/Text"], ["/Highlight", "/Text"], ["/Text", "/Text"]])
        self.assertTrue(all(a["/T"] == "Brain Agent" for page in annots for a in page))
        self.assertIn("4,53 laut Tabelle", annots[1][0]["/Contents"])

    def test_md_and_csv_get_a_side_file(self):
        p = self.dir / "zahlen.csv"
        p.write_text("Posten;Betrag\nA;1\nB;2\nSumme;4\n", encoding="utf-8")
        done = belege.annotieren(p, belege.pruefen(p)["befunde"], folder=self.dir)
        self.assertEqual(Path(done["kopie"]).name, "zahlen (Prüfhinweise).md")
        self.assertIn("gerechnet 3", Path(done["kopie"]).read_text(encoding="utf-8"))
        self.assertEqual(p.read_text(encoding="utf-8"), "Posten;Betrag\nA;1\nB;2\nSumme;4\n")

    def test_report_and_cost(self):
        import datetime as dt
        draft = self.dir / "entwurf.md"
        draft.write_text("## Nachgerechnet\n", encoding="utf-8")
        day = dt.date(2026, 12, 21)
        self.assertEqual(belege.bericht(draft, self.dir, day).name, "Prüfbericht 21.12.2026.md")
        self.assertEqual(belege.bericht(draft, self.dir, day).name, "Prüfbericht 21.12.2026 (2).md")
        # the same figures as belDetailCents in src/core.js (test/belege.test.mjs)
        self.assertAlmostEqual(belege.cents(30000), 0.0, delta=10)
        self.assertEqual(round(belege.cents(30000), 4), round(((10000 * 3 + 8000) * 0.064 + 3000 * 0.386) / 1e6 * 100 / 1.17 + 0.0002 / 1.17 * 100, 4))
        self.assertEqual(belege.cent_text(0.42), "etwa 0,4 ct")
        self.assertEqual(belege.cent_text(0.05), "weniger als 0,1 ct")
        run = subprocess.run([sys.executable, str(SCRIPT), "schaetzung", "--zeichen", "3000"], capture_output=True, text=True,
                             env={"XDG_CONFIG_HOME": str(self.dir), "HOME": str(self.dir)})
        self.assertEqual(run.returncode, 0)
        self.assertRegex(run.stdout, r"^Gründlich prüfen kostet (etwa|weniger als) .* ct\.")


if __name__ == "__main__":
    unittest.main()
