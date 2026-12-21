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
        self.assertEqual(subprocess.run([sys.executable, str(SCRIPT), "pruefen", str(self.write("a.txt", "x"))]).returncode, 4)


if __name__ == "__main__":
    unittest.main()
