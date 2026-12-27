"""skills/excel/scripts/excel.py: formulas for Excel and their values, tables from every source, changes, errors.

Run with the office Python: ~/.config/opencode/python-env/venv/bin/python test/test_excel.py
"""
import datetime as dt
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import openpyxl

SKILL = Path(__file__).resolve().parent.parent / "skills" / "excel"
SCRIPT = SKILL / "scripts" / "excel.py"
sys.path.insert(0, str(SCRIPT.parent))
import excel  # noqa: E402


class Case(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def run_spec(self, spec, ok=True):
        (self.dir / "s.json").write_text(json.dumps(spec), encoding="utf-8")
        r = subprocess.run([sys.executable, str(SCRIPT), "s.json"], cwd=self.dir, capture_output=True, text=True, encoding="utf-8")
        self.assertEqual(r.returncode == 0, ok, r.stdout + r.stderr)
        self.assertNotIn("Traceback", r.stderr)
        return r.stdout if ok else r.stderr

    def values(self, name, sheet=None):
        wb = openpyxl.load_workbook(self.dir / name, data_only=True)
        return [[c.value for c in r] for r in (wb[sheet] if sheet else wb.active).iter_rows()]

    def formulas(self, name, sheet=None):
        wb = openpyxl.load_workbook(self.dir / name)
        return [[c.value for c in r] for r in (wb[sheet] if sheet else wb.active).iter_rows()]

    def make(self, name, rows):
        wb = openpyxl.Workbook()
        for r in rows:
            wb.active.append(r)
        wb.save(self.dir / name)


class TotalRow(Case):
    def spec(self, **k):
        return {"datei": "neu.xlsx", "blaetter": [{"name": "Neu", "tabelle": {"aus": "planung.xlsx", **k}}]}

    def test_a_copy_keeps_the_total_row_of_its_file(self):
        self.make("planung.xlsx", [["Posten", "Betrag", "Anzahl", "Anteil"], ["A", 10, 1, 0.5], ["B", 20, 2, 0.51], ["Gesamt", 35, 3, 1]])
        self.assertNotIn("nicht übernommen", self.run_spec(self.spec()))
        self.assertEqual(self.values("neu.xlsx")[-1], ["Gesamt", 35, 3, 1])
        self.assertEqual(self.formulas("neu.xlsx")[-1], ["Gesamt", 35, "=SUM($C$2:$C$3)", 1])     # a wrong sum stays as it is

    def test_a_total_row_that_was_left_out_is_named(self):
        self.make("planung.xlsx", [["Posten", "Betrag"], ["A", 10], ["B", 20], ["Summe", 30]])
        self.assertIn("nicht übernommen aus planung.xlsx: die Summenzeile der Vorlage (Tabelle Neu hat keine)", self.run_spec(self.spec(wenn="[Betrag]>10")))
        self.assertEqual(len(self.values("neu.xlsx")), 2)
        self.assertNotIn("nicht übernommen", self.run_spec(self.spec(wenn="[Betrag]>10", summe=["Betrag"])))
        self.make("planung.xlsx", [["Posten", "Betrag"], ["A", 10], ["B", 20]])
        self.assertNotIn("nicht übernommen", self.run_spec(self.spec()))
        self.assertEqual(len(self.values("neu.xlsx")), 3)

    def test_all_sheets_of_a_file(self):
        self.make("planung.xlsx", [["Posten", "Betrag"], ["A", 10], ["Summe", 35]])
        self.run_spec(self.spec(blatt="*"))
        self.assertEqual(self.values("neu.xlsx"), [["Posten", "Betrag"], ["A", 10], ["Summe", 35]])     # one sheet: a plain copy
        wb = openpyxl.load_workbook(self.dir / "planung.xlsx")
        for row in (["Posten", "Betrag"], ["B", 20], ["Summe", 20]):
            (wb["Zwei"] if "Zwei" in wb.sheetnames else wb.create_sheet("Zwei")).append(row)
        wb.save(self.dir / "planung.xlsx")
        self.assertIn("nicht übernommen aus planung.xlsx", self.run_spec(self.spec(blatt="*")))
        self.assertEqual([r[:2] for r in self.values("neu.xlsx")], [["Posten", "Betrag"], ["A", 10], ["B", 20]])

    def test_figures_beside_a_copy_do_not_count_its_total_row(self):
        self.make("planung.xlsx", [["Posten", "Betrag"], ["A", 10], ["B", 20], ["Summe", 35]])
        s = self.spec()
        s["blaetter"].append({"name": "Aus", "ergebnisse": [["Alles", "=SUM(Neu[Betrag])"], ["Zahl", "=COUNT(Neu[Betrag])"]]})
        out = self.run_spec(s)
        self.assertIn("Alles = 30", out)
        self.assertIn("Zahl = 2", out)

    def test_the_file_it_reads_is_never_written_over(self):
        self.make("planung.xlsx", [["Posten", "Betrag"], ["A", 10], ["B", 20]])
        before = (self.dir / "planung.xlsx").read_bytes()
        for name in ("planung.xlsx", "planung", "./planung.xlsx"):
            self.assertIn("ist die Vorlage", self.run_spec({**self.spec(), "datei": name}, ok=False))
            self.assertEqual((self.dir / "planung.xlsx").read_bytes(), before)
        self.assertEqual([f.name for f in self.dir.glob(".*.neu")], [])
        self.run_spec(self.spec())
        self.run_spec(self.spec())                                       # its own result again: fine


class Values(unittest.TestCase):
    def test_functions_give_what_excel_gives(self):
        book = excel.Book({}, Path("."))
        book.names = {"zins": {"wert": 0.036}}
        for text, want in {"-PMT(0.036/12,180,120000)": 863.7641, "-2^2": 4, "2+3*4^2": 50, "ROUND(2.5,0)": 3, "ROUND(-2.5,0)": -3, "ROUNDUP(13/12,0)": 2, "10%": 0.1, "zins*100": 3.6,
                           "MOD(-3,2)": 1, "IF(1>2,1,0)": 0, "IFERROR(1/0,7)": 7, "YEAR(EDATE(DATE(2027,1,31),1))*100+DAY(EDATE(DATE(2027,1,31),1))": 202728, "EOMONTH(DATE(2028,1,5),1)": 46812,
                           "IPMT(0.01,1,12,-1000)+PPMT(0.01,1,12,-1000)-PMT(0.01,12,-1000)": 0, "NPER(0.01,-100,1000)": 10.5886, "RATE(180,-863.7641,120000)*12": 0.036, "PV(0.05,10,-100)": 772.1735,
                           "FV(0.05,10,-100)": 1257.7893, "WENN(1=1;5;6)": 5, "'a'&'b'='AB'": True, "LEN('Bär')": 3, "WEEKDAY(DATE(2026,12,24),2)": 4}.items():
            got = book.compute(excel.parse(text), None, 0)
            self.assertAlmostEqual(got, want, 3, text)
        self.assertEqual(book.compute(excel.parse("1/0"), None, 0), "#DIV/0!")

    def test_criteria(self):
        v = ["Bau", "bau", "Handel", None, 5, 7.5]
        for crit, want in (("Bau", [0, 1]), ("<>Bau", [2, 3, 4, 5]), (">=5", [4, 5]), ("H*", [2]), (5, [4]), ("", [3])):
            self.assertEqual(excel.matching(v, crit), want, crit)

    def test_german_text_becomes_a_value(self):
        for text, want in (("120.000 €", 120000), ("3,6 %", 0.036), ("1.234,5", 1234.5), ("15.1.2027", excel.serial(dt.date(2027, 1, 15))), ("K-1001", "K-1001"), ("2027", "2027"), ("0664 123", "0664 123")):
            got = excel.read_value(text)
            self.assertAlmostEqual(got, want) if isinstance(want, (int, float)) else self.assertEqual(got, want)


class Build(Case):
    def test_every_example_of_the_skill_builds(self):
        self.make("vertraege.xlsx", [["Vertragsnr", "Region", "Volumen"], [1, "Ost", 100], [2, "West", 300], [3, "Ost", 50]])
        self.make("liste_alt.xlsx", [["Nr", "Name", "Betrag"], [1, "A", 10], [2, "B", 20], [4, "D", 40]])
        self.make("liste_neu.xlsx", [["Nr", "Name", "Betrag"], [1, "A", 10], [2, "B", 25], [3, "C", 30]])
        self.make("liste.xlsx", [["Kunde", "Betrag", "Zinssatz", "Rating", "Status"], ["Beispiel KG", 80000, 0.03, 5, "offen"], ["X", 1, 0.03, 1, "storniert"]])
        text = (SKILL / "SKILL.md").read_text(encoding="utf-8")
        blocks = [json.loads(b.split("```")[0]) for b in text.split("```json\n")[1:]]
        self.assertEqual(len(blocks), 5)
        for spec in blocks:
            self.assertIn("ok: ", self.run_spec(spec))
        self.assertEqual(self.values("auswertung.xlsx", "Übersicht")[5:9], [["Region", "Anzahl", "Volumen", "Anteil"], ["West", 1, 300, 2 / 3], ["Ost", 2, 150, 1 / 3], ["Summe", 3, 450, 1]])
        self.assertEqual([r[1] for r in self.values("abgleich.xlsx", "Zusammenfassung")], [1, 1, 1])
        self.assertEqual(self.values("abgleich.xlsx", "Geändert")[1], [2, "B", 25, 20, 5])
        self.assertEqual(self.values("planung.xlsx", "Basis")[1], ["Umsatz", 900000, 927000, 954810])
        self.assertEqual(self.values("liste-neu.xlsx"), [["Kunde", "Betrag", "Zinssatz", "Rating", "Status", "Zinsen"], ["Beispiel KG", 95000, 0.03, 5, "offen", 2850], ["Neu GmbH", 10000, None, None, None, 0], ["Summe", 105000, None, None, None, 2850]])

    def test_loan_plan_formulas_and_results(self):
        out = self.run_spec({"datei": "t.xlsx", "blaetter": [{"name": "Plan", "eingaben": [["Betrag", 120000, "eur"], ["Zins", "3,6 %", "prozent"], ["Jahre", 15]],
                             "ergebnisse": [["Rate", "=-PMT(zins/12,jahre*12,betrag)", "eur"], ["Zinsen gesamt", "=SUM(Plan[Zinsen])", "eur"]],
                             "tabelle": {"zeilen": "=jahre*12", "spalten": [["Monat", "=NR"], ["Zinsen", "=VOR[Rest;betrag]*zins/12", "eur"], ["Rest", "=VOR[Rest;betrag]+[Zinsen]-rate", "eur"]]}}]})
        self.assertIn("Rate = 863,76 €", out)
        self.assertIn("Zinsen gesamt = 35.477,53 €", out)
        f = self.formulas("t.xlsx")
        self.assertEqual(f[8][:3], [1, "=betrag*zins/12", "=betrag+B9-rate"])
        self.assertEqual(f[9][:3], [2, "=C9*zins/12", "=C9+B10-rate"])
        self.assertAlmostEqual(self.values("t.xlsx")[187][2], 0, 4)

    def test_what_models_write_by_themselves(self):
        self.make("jan.xlsx", [["Filiale", "Umsatz"], ["Wien", 10], ["Graz", 5]])
        self.make("feb.xlsx", [["Filiale", "Umsatz", "Kosten"], ["Wien", 12, 3]])
        self.run_spec({"datei": "a.xlsx", "blaetter": [
            {"name": "Eins", "ergebnisse": [["Ergebnis", "=SUM(Alle[Umsatz])"]]}, {"name": "Zwei", "eingaben": [["Jahr", 2028, "jahr", "zieljahr"]], "ergebnisse": [["Ergebnis", "=Plan[Wert;zieljahr]"]]},
            {"name": "Alle", "tabelle": {"aus": ["jan.xlsx", "feb.xlsx"]}}, {"name": "Plan", "tabelle": {"daten": [2027, 2028], "spalten": [["Jahr"], ["Wert", "=[Jahr]*2"]]}},
            {"name": "V", "tabelle": {"daten": [2028, 2027], "spalten": [["Jahr"], ["W", "=Plan[Wert;[Jahr]]"], ["X", "=XLOOKUP([Jahr],Plan[Jahr],Plan[Wert],0)"]]}}]})
        self.assertEqual(self.values("a.xlsx", "Eins"), [["Ergebnis", 27]])
        self.assertEqual(self.values("a.xlsx", "Zwei")[-1], ["Ergebnis", 4056])
        self.assertEqual(self.values("a.xlsx", "Alle"), [["Filiale", "Umsatz", "Kosten", "Quelle"], ["Wien", 10, None, "jan"], ["Graz", 5, None, "jan"], ["Wien", 12, 3, "feb"]])
        self.assertEqual(self.values("a.xlsx", "V")[1:], [[2028, 4056, 4056], [2027, 4054, 4054]])
        self.assertEqual(self.formulas("a.xlsx", "V")[1][2], "=IFERROR(INDEX('Plan'!$B$2:$B$3,MATCH(A2,'Plan'!$A$2:$A$3,0)),0)")

    def test_a_file_called_like_a_table_texts_with_figures_and_sorting(self):
        self.make("kredite.xlsx", [["Kunde", "Betrag"], ["A", 1], ["B", 3]])
        self.run_spec({"datei": "n.xlsx", "blaetter": [{"name": "T", "ergebnisse": [["Summe", "=SUM(Kredite[Betrag])"]],
            "tabelle": {"daten": [["Beleihung", "68 %", "4,1 %", "1.1.2027"], ["Kündigung", "3 Monate", "5 %", "2.1.2027"]], "spalten": ["Punkt", "Wert", "Zins", "Ab"], "sortiert": "-[Zins]"}},
            {"name": "Top", "tabelle": {"aus": "Kredite", "sortiert": "Betrag desc", "hoechstens": 1}}]})
        rows = self.values("n.xlsx", "T")
        self.assertEqual(rows[0][:2], ["Summe", 4])
        self.assertEqual([r[:3] for r in rows[3:]], [["Kündigung", "3 Monate", 0.05], ["Beleihung", "68 %", 0.041]])
        self.assertEqual(rows[3][3], dt.datetime(2027, 1, 2))
        self.assertEqual(self.values("n.xlsx", "Top")[1], ["B", 3])

    def test_bars_start_at_zero(self):
        import zipfile
        spec = lambda values: {"datei": "z.xlsx", "blaetter": [{"name": "A", "tabelle": {"daten": values, "spalten": ["N", "W"]}, "diagramm": {"art": "balken", "x": "N", "y": ["W"]}}]}
        for values, want in (([["a", 90], ["b", 100]], True), ([["a", -5], ["b", 100]], False), ([["a", 20], ["b", 100]], False)):
            self.run_spec(spec(values))
            self.assertEqual('<c:min val="0"/>' in zipfile.ZipFile(self.dir / "z.xlsx").read("xl/charts/chart1.xml").decode(), want)

    def test_forgotten_and_extra_brackets(self):
        good = json.dumps({"datei": "g.xlsx", "blaetter": [{"name": "A]}", "tabelle": {"daten": [["x", 1], ["y", 2]], "spalten": ["N", "W"], "summe": ["W"]}}]})
        for bad in (good.replace(']], "spalten"', '], "spalten"'), good[:-3], good + "}", good.replace('"summe": ["W"]}', '"summe": ["W"], }'), good.replace('["W"]}}]', '["W"]}]')):
            (self.dir / "s.json").write_text(bad, encoding="utf-8")
            r = subprocess.run([sys.executable, str(SCRIPT), "s.json"], cwd=self.dir, capture_output=True, text=True, encoding="utf-8")
            self.assertEqual(r.returncode, 0, bad + r.stderr)
            self.assertIn("Klammer", r.stdout)
            self.assertEqual(self.values("g.xlsx")[-1], ["Summe", 3])

    def test_helper_files_stay_out_of_the_results(self):
        (self.dir / "s.json").write_text(json.dumps({"datei": "h.xlsx", "blaetter": [{"name": "A", "tabelle": {"daten": [["x", 1]], "spalten": ["N", "W"]}}]}), encoding="utf-8")
        subprocess.run([sys.executable, str(SCRIPT), "s.json", "--out", "Ergebnisse"], cwd=self.dir, check=True, capture_output=True)
        self.assertEqual([p.name for p in (self.dir / "Ergebnisse").iterdir()], ["h.xlsx"])
        self.assertTrue(list((self.dir / ".opencode" / "files").glob("h.werte.*.md")))

    def test_cross_table(self):
        self.make("d.xlsx", [["Branche", "Rating", "Betrag"], ["Bau", 1, 5000], ["Bau", 2, 7000], ["Handel", 1, 1000], ["Bau", 1, 500]])
        out = self.run_spec({"datei": "k.xlsx", "blaetter": [{"name": "K", "tabelle": {"kreuz": {"aus": "D", "zeilen": "Branche", "spalten": "Rating", "wert": "Betrag", "teiler": 1000}, "hervorheben": [{"wenn": ">=5", "farbe": "gelb"}]}},
                             {"name": "D", "tabelle": {"aus": "d.xlsx"}}]})
        self.assertEqual(self.values("k.xlsx", "K"), [["Branche", "Rating 1", "Rating 2", "Gesamt"], ["Bau", 5.5, 7, 12.5], ["Handel", 1, 0, 1], ["Summe", 6.5, 7, 13.5]])
        self.assertIn("2 hervorgehoben", out)

    def test_text_of_the_user_stays_out_of_the_output(self):
        out = self.run_spec({"datei": "l.xlsx", "blaetter": [{"name": "L", "tabelle": {"daten": [["Muster GmbH", "120.000 €"]], "spalten": [["Kunde"], ["Betrag", "eur"]], "summe": ["Betrag"]}}]})
        self.assertNotIn("Muster", out)
        side = next((self.dir / ".opencode" / "files").glob("l.werte.*.md"))
        self.assertIn("| Muster GmbH | 120.000,00 € |", side.read_text(encoding="utf-8"))

    def test_errors_name_the_place_and_write_nothing(self):
        sheet = lambda **k: {"datei": "x.xlsx", "blaetter": [{"name": "A", **k}]}
        table = lambda *c, **k: sheet(tabelle={"zeilen": 3, "spalten": [["N", "=NR"], *c], **k})
        for spec, want in ((table(["K", "=[M]*2"]), 'keine Spalte "M"'), (table(["K", "=VOR[K]+1"]), "VOR[K;Anfangswert]"), (table(["K", "=[K]"]), "rechnet mit sich selbst"),
                           (table(["K", "=SUM(A1:B9)"]), "Tabelle[Spalte]"), (table(["K", "=zins"]), "keine Eingabe"), (table(["K", "=FOO(1)"]), "FOO"), (table(farbe=1), '"farbe" gibt es nicht'),
                           (sheet(eingaben=[["Zins", 3.6, "prozent"]]), "3,6 %"), (sheet(tabelle={"aus": "weg.xlsx"}), "weg.xlsx"), (table(["K", "=SUM([N]*2)"]), ""), ({"datei": "x"}, "blaetter")):
            if want:
                self.assertIn(want, self.run_spec(spec, ok=False))
                self.assertFalse((self.dir / "x.xlsx").exists())
        self.assertIn("#DIV/0!", self.run_spec(table(["K", "=1/([N]-2)"])))


class Analyse(Case):
    def test_groups_dates_and_comparison(self):
        head = ["Nr", "Branche", "Rating", "Betrag", "Zins", "Ende"]
        rows = [[f"K{i}", "Bau" if i % 2 else "Handel", i % 3 + 1, 1000 * i, 0.03, dt.date(2027 + i % 2, 5, 1)] for i in range(1, 13)]
        self.make("neu.xlsx", [head] + rows + [["Summe", None, None, "=SUM(D2:D13)", None, None]])
        old = [list(r) for r in rows[1:]] + [["K99", "Bau", 1, 500, 0.03, dt.date(2027, 1, 1)]]
        old[0][3] += 1
        self.make("alt.xlsx", [head] + old)
        r = subprocess.run([sys.executable, str(SCRIPT), "--analyse", "neu.xlsx", "alt.xlsx", "--wenn", "[Rating]>=3", "--wenn", "YEAR([Ende])=2027"], cwd=self.dir, capture_output=True, text=True, encoding="utf-8")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertNotIn("Bau", r.stdout, "contents only in the file that `read` checks")
        text = next((self.dir / ".opencode" / "files").glob("neu.werte.*.md")).read_text(encoding="utf-8")
        for want in ("12 Zeilen · Summe Betrag: 78.000", "| Handel | 6 | 42.000 | 53,85 % |", "| 2028 | 6 | 36.000 | 46,15 % |", "## Neu: 1 · 1.000", "## Ende 2027, einzeln (6)", "## [Rating]>=3: 4 von 12 Zeilen · Betrag 26.000 (33,33 %)", "## YEAR([Ende])=2027: 6 von 12", "## Entfallen: 1 · 500", "| K2 | Betrag | 2001 | 2000 | -1 |"):
            self.assertIn(want, text)

    def test_a_total_row_is_named_and_compared(self):
        run = lambda *a: subprocess.run([sys.executable, str(SCRIPT), *a], cwd=self.dir, capture_output=True, text=True, encoding="utf-8")
        text = lambda name: next((self.dir / ".opencode" / "files").glob(name + ".werte.*.md")).read_text(encoding="utf-8")
        rows = [["Posten", "Betrag"], ["A", 10], ["B", 20]]
        self.make("falsch.xlsx", rows + [["Summe", 35]])
        said = run("--info", "falsch.xlsx").stdout
        self.assertIn("2 Zeilen (ohne die Summenzeile darunter)", said)
        self.assertNotIn("35", said, "structure only")
        said = run("--analyse", "falsch.xlsx").stdout
        self.assertIn("ok: 2 Zeilen ausgewertet (ohne die Summenzeile darunter)", said)
        self.assertNotIn("35", said, "contents only in the file that `read` checks")
        self.assertIn("Summenzeile der Datei (nicht mitgezählt): Posten: Summe · Betrag: 35", text("falsch"))
        self.assertIn("Achtung: In der Summenzeile der Datei steht für Betrag 35, die Zeilen ergeben 30", text("falsch"))
        self.make("cent.xlsx", rows + [["Summe", 30.25]])
        run("--analyse", "cent.xlsx")
        self.assertIn("Betrag 30,25, die Zeilen ergeben 30,00", text("cent"))
        self.make("richtig.xlsx", rows + [["Summe", 30]])
        run("--analyse", "richtig.xlsx")
        self.assertIn("nicht mitgezählt", text("richtig"))
        self.assertNotIn("Achtung", text("richtig"))
        self.make("ohne.xlsx", rows)
        self.assertNotIn("Summenzeile", run("--info", "ohne.xlsx").stdout + run("--analyse", "ohne.xlsx").stdout + text("ohne"))

    def test_other_amount_and_unreadable(self):
        self.make("a.xlsx", [["X", "Menge", "Preis"], ["a", 1, 10], ["b", 2, 5]])
        run = lambda *a: subprocess.run([sys.executable, str(SCRIPT), "--analyse", *a], cwd=self.dir, capture_output=True, text=True, encoding="utf-8")
        self.assertEqual(run("a.xlsx", "--betrag", "Menge").returncode, 0)
        self.assertIn('"Preis"', run("a.xlsx", "--betrag", "Preise").stderr)
        self.assertIn("gibt es nicht", run("weg.xlsx").stderr)


class Change(Case):
    def test_total_moves_and_other_sheets_stay(self):
        wb = openpyxl.Workbook()
        for r in (["Kunde", "Betrag"], ["A", 10], ["B", 20], ["Summe", "=SUM(B2:B3)"]):
            wb.active.append(r)
        wb.create_sheet("Notiz")["A1"] = "bleibt"
        wb.save(self.dir / "q.xlsx")
        self.run_spec({"aendern": "q.xlsx", "datei": "n.xlsx", "neue_zeilen": [{"Kunde": "C", "Betrag": 5}], "setzen": [{"wenn": "[Kunde]='A'", "Betrag": 11}]})
        self.assertEqual(self.formulas("n.xlsx"), [["Kunde", "Betrag"], ["A", 11], ["B", 20], ["C", 5], ["Summe", "=SUM(B2:B4)"]])
        self.assertEqual(self.values("n.xlsx")[4], ["Summe", 36])
        self.assertEqual(self.values("n.xlsx", "Notiz"), [["bleibt"]])
        self.assertEqual(self.values("q.xlsx")[1], ["A", 10], "the original stays")

    def test_refuses_what_it_cannot_do_safely(self):
        self.make("q.xlsx", [["Kunde", "Betrag", "Doppelt"], ["A", 10, "=B2*2"], ["B", 20, "=B3*2"]])
        self.assertIn("Formeln in den Datenzeilen", self.run_spec({"aendern": "q.xlsx", "datei": "n.xlsx", "loeschen": "[Kunde]='A'"}, ok=False))
        self.assertIn("denselben Namen", self.run_spec({"aendern": "q.xlsx", "datei": "q.xlsx", "summe": ["Betrag"]}, ok=False))


if __name__ == "__main__":
    unittest.main()
