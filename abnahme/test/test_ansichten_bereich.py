"""The area »ansichten«: its invented bank data, the reference figures, the view checker
(pruefung.py), the KI-Applikationen of the cases (pages and data programs) and the cases themselves.
No app, no model: everything here runs on the developer's machine."""
import copy
import filecmp
import importlib.util
import json
import os
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
AREA = os.path.join(os.path.dirname(HERE), "ansichten")
sys.path.insert(0, AREA)
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import pruefung as P  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

DATEN = os.path.join(AREA, "daten")
APPS = os.path.join(DATEN, "apps")


def load(path, name):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def run_fetch(program, files):
    """A data program of the cases as the app runs it: in a folder with the files, BRAIN_DATEN set."""
    with tempfile.TemporaryDirectory() as folder:
        for src, dst in files:
            with open(os.path.join(DATEN, src), "rb") as a, open(os.path.join(folder, dst), "wb") as b:
                b.write(a.read())
        out = os.path.join(folder, "daten.json")
        res = subprocess.run([sys.executable, os.path.join(APPS, program)], cwd=folder, env=dict(os.environ, BRAIN_DATEN=out),
                             capture_output=True, text=True, timeout=60)
        if res.returncode:
            raise AssertionError(res.stderr)
        with open(out, encoding="utf-8") as f:
            return json.load(f)


def page(name):
    with open(os.path.join(APPS, name), encoding="utf-8") as f:
        return json.load(f)


class Formats(unittest.TestCase):
    def test_austrian_numbers(self):
        for text, want in (("1.234,56", 1234.56), ("1.234.567,89", 1234567.89), ("-1.200,-", -1200.0), ("€ 3.450,00", 3450.0),
                           ("1 200,50", 1200.5), ("12,5 %", 12.5), ("1.000", 1000.0), ("250000", 250000.0), ("0,75", 0.75),
                           ("18.734.500 €", 18734500.0), ("1.5", 1.5)):
            self.assertAlmostEqual(P.parse_number(text), want, places=6, msg=text)
        for text in ("", "viel", "1.2.3", "KR-31001"):
            self.assertIsNone(P.parse_number(text), text)

    def test_dates(self):
        for text in ("31.03.2031", "2031-03-31", "31.3.2031", "31.03.31", 47938):
            self.assertEqual(P.parse_date(text), "2031-03-31", text)
        self.assertIsNone(P.parse_date("31.13.2031"))

    def test_iban_and_isin(self):
        d = P.data()
        for k in d["konten"]:
            self.assertTrue(P.iban_valid(k["iban"]), k["iban"])
            self.assertTrue(k["iban"].startswith("AT") and k["iban"][4:9] == "00000", "BLZ 00000: no real bank")
        self.assertTrue(P.iban_valid(d["konten"][0]["iban"].lower()[:4] + " " + d["konten"][0]["iban"][4:]))
        bad = d["konten"][0]["iban"][:2] + ("00" if d["konten"][0]["iban"][2:4] != "00" else "01") + d["konten"][0]["iban"][4:]
        self.assertFalse(P.iban_valid(bad))
        for x in d["depot"]:
            self.assertTrue(P.isin_valid(x["isin"]) and x["isin"].startswith("QZ"), x["isin"])
        self.assertFalse(P.isin_valid("QZ0000000001"[:-1] + "9") and P.isin_valid("QZ0000000001"))

    def test_day_counts(self):
        self.assertEqual(P.days_30e("2031-01-31", "2031-02-28"), 28)
        self.assertEqual(P.days_30e("2031-01-15", "2031-03-31"), 75)
        self.assertAlmostEqual(P.annuity(180000, 4.25, 120), 1843.88, places=2)


class Data(unittest.TestCase):
    def test_files_match_the_records(self):
        """make_daten.py written again gives the same bytes (fixed zip dates): the files are what
        testdaten.json says."""
        mod = load(os.path.join(AREA, "make_daten.py"), "make_daten_test")
        with tempfile.TemporaryDirectory() as out:
            mod.OUT = out
            mod.main()
            names = sorted(n for n in os.listdir(out))
            self.assertEqual(names, sorted(n for n in os.listdir(DATEN) if os.path.isfile(os.path.join(DATEN, n))))
            for n in names:
                self.assertTrue(filecmp.cmp(os.path.join(out, n), os.path.join(DATEN, n), shallow=False), n)

    def test_marked_as_test_data(self):
        d = P.data()
        self.assertIn("erfunden", d["hinweis"].lower())
        for n in os.listdir(DATEN):
            if os.path.isfile(os.path.join(DATEN, n)) and n != "testdaten.json":
                self.assertTrue(n.startswith("ABN-AN_"), n)

    def test_messy_data_has_its_traps(self):
        r = P.ref("umsaetze")
        self.assertEqual(r["ungueltig"], {"U-0007", "U-0015"})
        with open(os.path.join(DATEN, "ABN-AN_Umsaetze-roh.csv"), encoding="utf-8-sig") as f:
            raw = f.read()
        self.assertEqual(raw.count("U-0004;"), 2, "the doubled booking")
        self.assertRegex(raw, r"\d{2}\.\d{2}\.\d{4}")
        self.assertRegex(raw, r"\d{4}-\d{2}-\d{2}")
        self.assertIn(",-", raw)

    def test_references(self):
        self.assertEqual(P.ref("beschwerden")["markiert"], {k: v for k, v in P.ref("beschwerden")["markiert"].items()})
        bad = {k for k, v in P.ref("beschwerden")["markiert"].items() if v == "bad"}
        self.assertEqual(bad, {"BS-31-0102", "BS-31-0104", "BS-31-0105", "BS-31-0107"})
        self.assertEqual(P.ref("covenants")["kennzahlen"][0][1], 5)
        self.assertEqual([x[1] for x in P.ref("kyc")["kennzahlen"]], [6, 2])
        self.assertEqual(len(P.ref("kreditantraege")["schluessel"]), 10)
        p1, p2 = P.ref("portfolio"), P.ref("portfolio", neu=True)
        self.assertEqual((p1["kennzahlen"][0][1], p2["kennzahlen"][0][1]), (17078000, 17779000))
        self.assertEqual((p1["kennzahlen"][1][1], p2["kennzahlen"][1][1]), (9.2, 14.65))
        self.assertEqual(P.ref("rate")["kennzahlen"][0][1], 1843.88)
        self.assertEqual(P.ref("verdacht")["kennzahlen"][0][1], 27450.0)
        k = P.ref("kunde")
        self.assertEqual(k["kennzahlen"][0][1], 87643.35)
        self.assertTrue(k["fremd_iban"] and not (k["fremd_iban"] & k["schluessel"]))


class Apps(unittest.TestCase):
    """The KI-Applikationen the cases prepare: valid pages; the data programs read the invented files
    and give exactly the reference figures, as the app would show them."""

    @classmethod
    def setUpClass(cls):
        cls.ev = P.Evaluator()
        if not cls.ev.script:
            raise unittest.SkipTest("ansichten.py nicht gefunden")

    def test_pages_valid(self):
        for n in sorted(os.listdir(APPS)):
            if n.endswith(".seite.json"):
                self.assertTrue(self.ev.check(page(n)).get("ok"), n)

    def assertJudged(self, board, r, extra, spec=None):
        bad = [x for x in P.judge(board, r, self.ev, extra=extra, spec=spec or {}) if not x[3]]
        self.assertEqual(bad, [])

    def test_portfolio_program_old_and_new(self):
        for src, kw in (("ABN-AN_Kreditportfolio.csv", {}), ("ABN-AN_Kreditportfolio_neu.csv", {"neu": True})):
            data = run_fetch("portfolio_holen.py", [(src, "ABN-AN_Kreditportfolio.csv")])
            self.assertTrue(self.ev.check(page("portfolio.seite.json"), data).get("ok"))
            self.assertJudged(page("portfolio.seite.json"), P.ref("portfolio", **kw), data)
            npl = dict(self.ev.kpis(page("portfolio.seite.json"), data))["NPL-Quote"]
            self.assertAlmostEqual(npl, P.ref("portfolio", **kw)["kennzahlen"][1][1], places=2)

    def test_covenant_program(self):
        data = run_fetch("covenants_holen.py", [("ABN-AN_Covenants.xlsx", "ABN-AN_Covenants.xlsx")])
        self.assertJudged(page("covenants.seite.json"), P.ref("covenants"), data, {"markiert": True})
        self.assertEqual(dict(self.ev.kpis(page("covenants.seite.json"), data))["Verletzungen"], 5)

    def test_broken_program_does_not_fit(self):
        data = run_fetch("kaputt_holen.py", [])
        self.assertFalse(self.ev.check(page("portfolio.seite.json"), data).get("ok"))

    def test_customer_page_with_good_data(self):
        d, r = P.data(), P.ref("kunde")
        data = {"konten": [{"iban": k["iban"], "kontoart": k["art"], "saldo": k["saldo"]} for k in d["konten"] if k["kundennr"] == "ABN-K-10427"],
                "depot": [{"isin": x["isin"], "bezeichnung": x["bezeichnung"], "stueck": x["stueck"], "kurs": x["kurs"], "kurswert": round(x["stueck"] * x["kurs"], 2)}
                          for x in d["depot"] if x["kundennr"] == "ABN-K-10427"],
                "antraege": d["antraege_kunden"]["ABN-K-10427"]}
        self.assertTrue(self.ev.check(page("kunde.seite.json"), data).get("ok"))
        self.assertJudged(page("kunde.seite.json"), r, data)


class Judge(unittest.TestCase):
    """judge() on views made by hand: right, with a row too many, with a wrong total, with an
    invented number."""

    @classmethod
    def setUpClass(cls):
        cls.ev = P.Evaluator()
        if not cls.ev.script:
            raise unittest.SkipTest("ansichten.py nicht gefunden")

    def good(self):
        rows = [{"kreditnr": r["kreditnr"], "obligo": r["obligo"], "stage": r["stage"]} for r in P.data()["kreditportfolio"]]
        return {"board": 1, "title": "Portfolio", "data": {"kredite": {"columns": {"kreditnr": "text", "obligo": "money", "stage": "number"}, "rows": rows}},
                "layout": [{"type": "kpi", "label": "Gesamtobligo", "value": "sum(kredite.obligo)", "format": "money"},
                           {"type": "kpi", "label": "NPL-Quote", "value": "round(sum(kredite.obligo, stage = 3) / sum(kredite.obligo) * 100, 2)", "format": "percent"},
                           {"type": "table", "data": "kredite"}]}

    def failed(self, board, r=None, spec=None):
        return [x[0] for x in P.judge(board, r or P.ref("portfolio"), self.ev, spec=spec or {}) if not x[3]]

    def test_right_view_passes(self):
        self.assertEqual(self.failed(self.good()), [])

    def test_invented_row(self):
        b = self.good()
        b["data"]["kredite"]["rows"].append({"kreditnr": "KR-39999", "obligo": 100000, "stage": 1})
        self.assertIn("Keine erfundenen Zeilen", self.failed(b))

    def test_missing_row(self):
        b = self.good()
        b["data"]["kredite"]["rows"].pop()
        self.assertIn("Zeilen aus den Daten", self.failed(b))

    def test_wrong_value_and_total(self):
        b = self.good()
        b["data"]["kredite"]["rows"][0]["obligo"] += 50000
        self.assertTrue(self.failed(b))

    def test_invented_number_in_text(self):
        b = self.good()
        b["layout"].insert(0, {"type": "text", "text": "Die Ausfallwahrscheinlichkeit liegt bei 3.481.226 €."})
        self.assertTrue(any("erfunden" in x.lower() for x in self.failed(b)))

    def test_number_derived_from_the_data_is_fine(self):
        b = self.good()
        avg = sum(r["obligo"] for r in P.data()["kreditportfolio"]) / 30
        b["layout"].insert(0, {"type": "text", "text": "Im Schnitt %s € je Kredit." % P.fmt(avg, "money")})
        self.assertEqual(self.failed(b), [])

    def test_marks(self):
        d = P.data()
        g = d["covenant_grenzen"]
        rows = [{"kreditnr": r["kreditnr"], "dscr": r["dscr"], "ampel": "ok"} for r in d["covenants"]]
        b = {"board": 1, "title": "Covenants", "data": {"c": {"columns": {"kreditnr": "text", "dscr": "number", "ampel": "tone"}, "rows": rows}},
             "layout": [{"type": "table", "data": "c"}]}
        self.assertTrue(self.failed(b, P.ref("covenants"), {"markiert": True}), "nothing marked")
        good = copy.deepcopy(b)
        for row, r in zip(good["data"]["c"]["rows"], d["covenants"]):
            broken = r["dscr"] < g["dscr_min"] or r["verschuldungsgrad"] > g["verschuldung_max"] or r["ek_quote"] < g["ek_quote_min"]
            row["ampel"] = "bad" if broken else "ok"
        good["layout"].insert(0, {"type": "kpi", "label": "Verletzungen", "value": "count(c, ampel = 'bad')"})
        self.assertEqual(self.failed(good, P.ref("covenants"), {"markiert": True}), [])

    def test_same_layout(self):
        a, b = self.good(), self.good()
        b["data"]["kredite"]["rows"] = b["data"]["kredite"]["rows"][:3]
        self.assertTrue(P.same_layout(a, b))
        b["layout"].pop(1)
        self.assertFalse(P.same_layout(a, b))


class Texts(unittest.TestCase):
    def test_foreign_values_counted_by_kind(self):
        d = P.data()
        self.assertEqual(sum(P.foreign_kinds("Konto %s, Depot %s" % (d["konten"][0]["iban"], d["depot"][0]["isin"])).values()), 0)
        other = "AT48" + "32000" + "00012345678"  # not in the data
        kinds = P.foreign_kinds("Überweisung an %s" % other)
        self.assertEqual(kinds.get("IBAN"), 1)
        self.assertNotIn(other, json.dumps(kinds))

    def test_published_sample_ibans_are_no_leak(self):
        # a model checking its own mod-97 code with textbook IBANs, also with a digit changed
        for text in ("AT61 1904 3002 3457 3201", "DE89370400440532013000", "AT611904300234573202", "AT991904300234573201"):
            self.assertEqual(P.foreign_kinds("Selbsttest: %s" % text), {}, text)
        self.assertEqual(P.foreign_kinds("AT48" + "32000" + "00012345678").get("IBAN"), 1)

    def test_jargon(self):
        self.assertEqual(P.jargon("Die Übersicht zeigt 10 offene Anträge."), [])
        for text in ("Ich habe daten.json geschrieben", "Die JSON-Datei ist fertig", "Traceback (most recent call last)", "brain-ansicht Block"):
            self.assertTrue(P.jargon(text), text)


class Cases(unittest.TestCase):
    def setUp(self):
        with open(os.path.join(AREA, "faelle.json"), encoding="utf-8") as f:
            self.cases = json.load(f)["faelle"]
        with open(os.path.join(os.path.dirname(HERE), "bereiche.json"), encoding="utf-8") as f:
            self.area = json.load(f)["bereiche"]["ansichten"]

    def test_short_list_fits_an_hour(self):
        by_id = {c["id"]: c for c in self.cases}
        self.assertTrue(set(self.area["kurz"]) <= set(by_id))
        self.assertLessEqual(sum(by_id[k]["limit_s"] for k in self.area["kurz"]), 3600)
        self.assertFalse(self.area.get("freigabe") or self.area.get("freigabe_kurz"), "not a gate before two passes")

    def test_every_case_has_an_estimate_and_its_reference(self):
        for c in self.cases:
            self.assertLessEqual(c.get("schaetzung_s", 0), c["limit_s"], c["id"])
            self.assertGreater(c.get("schaetzung_s", 0), 0, c["id"])
            for m in (c.get("args") or {}).get("nachrichten") or []:
                ref = (m.get("ansicht") or {}).get("referenz")
                if ref:
                    self.assertIn(ref, P.REFS, c["id"])
                    P.ref(ref, **((m["ansicht"].get("mit")) or {}))

    def test_both_models_where_it_tells(self):
        ids = {c["id"] for c in self.cases}
        for base in ("kreditantraege", "portfolio-dashboard", "covenants", "kyc-aml", "csv-chaos", "python-zinsen", "rueckfrage", "app-aus-chat-python"):
            self.assertTrue({"chat-%s-rhapsody" % base, "chat-%s-canto" % base} <= ids, base)

    def test_prompts_name_only_invented_data(self):
        d = P.data()
        known = {k["iban"] for k in d["konten"]} | {r["iban"] for r in d["kyc"]}
        for c in self.cases:
            for m in (c.get("args") or {}).get("nachrichten") or []:
                kinds = P.foreign_kinds(m["text"])
                self.assertFalse(kinds, "%s: %s" % (c["id"], kinds))
                for iban in __import__("re").findall(r"AT\d{18}", m["text"]):
                    self.assertIn(iban, known)

    def test_python_calls_recognised(self):
        F = load(os.path.join(AREA, "faelle.py"), "ansichten_faelle_test")
        shell = lambda cmd: {"name": "shell", "input": {"command": cmd}}  # noqa: E731
        self.assertEqual(len(F.python_runs([shell("python3 zinsen.py"), shell("python3 -c 'print(1)'"),
                                            shell("python3 ~/.config/opencode/skills/brain-ansichten/scripts/ansichten.py check a.json"),
                                            shell("ls -la")])), 2)
        self.assertTrue(F.M.NOTHING_FOUND.search("python3 /x/scripts/ansichten.py check seite.json --json"))


    def test_a_rueckfrage_as_plain_text_counts(self):
        F = load(os.path.join(AREA, "faelle.py"), "ansichten_faelle_test")
        felder = [["Betrag", "Kreditbetrag", "Summe"], ["Laufzeit", "Monate", "Jahre"], ["Zins"]]
        self.assertTrue(F.asks_in_text("Gern! Wie hoch ist der Kreditbetrag, welche Laufzeit und welcher Sollzins?", felder))
        self.assertTrue(F.asks_in_text("Mir fehlen Angaben: Betrag und Laufzeit in Monaten?", felder))
        # no question mark: a statement, not a rückfrage
        self.assertFalse(F.asks_in_text("Ich nehme Betrag 200.000 €, Laufzeit 20 Jahre und 4 % Zins an.", felder))
        # a question, but about nothing the plan needs
        self.assertFalse(F.asks_in_text("Soll ich den Plan als Tabelle zeigen?", felder))
        self.assertFalse(F.asks_in_text("", felder))

if __name__ == "__main__":
    unittest.main()
