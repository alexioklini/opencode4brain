"""Self-tests of the acceptance framework without an app: every area's faelle.json fits its code and
data, the reports are written, keys are masked. The cases against a stand-in app: setup TestQABank.

    python3 -m unittest discover -s abnahme/test
"""
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

REQUIRES = {"router", "pii", "fenster"}
GUI_STEPS = {"fenster", "vorn", "klicke", "textfeld", "tippe", "taste", "datei_waehlen", "warte_auf_text", "warte_bis_weg",
             "pruefe_text", "pruefe_nicht", "pii_antwort", "screenshot", "warte", "warte_antwort", "ordner_waehlen", "modell", "nachricht", "menue_am_chat", "scrolle_zu", "rad_bis"}


class Areas(unittest.TestCase):
    def test_every_case_fits_its_code_and_data(self):
        for area in runner.areas()["bereiche"]:
            cases, module = runner.load_area(area)
            ids = [c["id"] for c in cases]
            self.assertEqual(len(ids), len(set(ids)), "ids twice in %s" % area)
            for c in cases:
                where = "%s/%s" % (area, c["id"])
                self.assertRegex(c["id"], r"^[a-z0-9-]+$", where)
                for key in ("title", "platforms", "requires", "limit_s", "expected", "code"):
                    self.assertIn(key, c, where)
                self.assertIn(c["platforms"], ("mac", "windows", "both"), where)
                for plat, why in (c.get("bekannt") or {}).items():
                    self.assertIn(plat, ("mac", "windows", "alle"), where)
                    self.assertTrue(why.strip(), where)
                # a case stays under 3 minutes; a longer one says why (»lang«) and stays under 7
                if c.get("lang"):
                    self.assertTrue(c["lang"].strip(), where)
                    # a chat in the window: the model's minutes plus about two for the window
                    self.assertLessEqual(c["limit_s"], 600 if c["code"] == "gui" else 420, where + ": even a long case stays under 7 minutes (10 in the window)")
                else:
                    self.assertLessEqual(c["limit_s"], 180, where + ": a case stays under 3 minutes")
                if c["code"] == "gui":
                    # operated in the window by abnahme-gui: steps of known kinds, a check in the guest
                    self.assertTrue(set(c["requires"]) <= REQUIRES | {"host"}, where)
                    self.assertTrue(callable(getattr(module, c.get("pruefe") or "", None)), where + ": no check " + str(c.get("pruefe")))
                    self.assertTrue(c.get("schritte"), where)
                    for s in c["schritte"]:
                        self.assertTrue(set(s) & GUI_STEPS, "%s: %s" % (where, s))
                    for name in module.GUI_FILES(c):
                        self.assertTrue(os.path.exists(os.path.join(module.DOCS, name)), where + ": " + name)
                    continue
                self.assertTrue(set(c["requires"]) <= REQUIRES, where)
                self.assertTrue(callable(getattr(module, c["code"], None)), where + ": no " + c["code"])
                if hasattr(module, "context"):
                    module.context(c)  # names only what the data has

    def test_prerequisites_come_first(self):
        for area in runner.areas()["bereiche"]:
            cases, _ = runner.load_area(area)
            first = [c["id"].startswith("vor-") for c in cases]
            self.assertEqual(first, sorted(first, reverse=True), area)

    def test_translations_offer_both_local_models_and_the_cloud(self):
        cases, _ = runner.load_area("uebersetzungen")
        models = {(c.get("args") or {}).get("modell") for c in cases}
        self.assertTrue({"apple", "canto-4"} <= models)
        self.assertTrue(any((c.get("args") or {}).get("cloud") == "rhapsody-4.1" for c in cases))
        with open(os.path.join(ROOT, "..", "uebersetzungen", "skills", "uebersetzen", "modelle.json"), encoding="utf-8") as f:
            listed = json.load(f)
        self.assertEqual([m["id"] for m in listed["lokal"]], ["apple", "canto-4"])

    def test_unknown_area(self):
        with self.assertRaises(KeyError):
            runner.load_area("../setup")


class Reports(unittest.TestCase):
    def setUp(self):
        self.out = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.out, ignore_errors=True)

    def test_report_and_result(self):
        runner.keep_secret("geheimes-token-123")
        rep = runner.Report("bereich", {"id": "fall-1", "title": "Titel", "limit_s": 5}, self.out)
        with redirect_stdout(io.StringIO()) as printed:
            rep.step("mit Token geheimes-token-123 und Bearer abc.def sowie sk-1234567890abcdef")
            rep.check("Zahl", "1", "2", False)
            code = rep.finish()
        self.assertEqual(code, 1)
        with open(os.path.join(self.out, "bereich", "fall-1", "report.txt"), encoding="utf-8") as f:
            text = f.read()
        for leaked in ("geheimes-token-123", "abc.def", "sk-1234567890abcdef"):
            self.assertNotIn(leaked, text)
            self.assertNotIn(leaked, printed.getvalue())
        self.assertTrue(text.strip().splitlines()[-1].startswith("ERGEBNIS: FEHLER – Zahl"))
        with open(os.path.join(self.out, "bereich", "fall-1", "result.json"), encoding="utf-8") as f:
            res = json.load(f)
        self.assertFalse(res["ok"])
        self.assertIn("report.txt", res["files"])

    def test_known_problem(self):
        case = {"id": "fall-2", "title": "Titel", "limit_s": 5, "bekannt": {"alle": "Mikrofon-Abfrage"}}
        rep = runner.Report("bereich", case, self.out)
        with redirect_stdout(io.StringIO()):
            rep.check("Zahl", "1", "2", False)
            code = rep.finish()
        self.assertEqual(code, 0)
        with open(os.path.join(self.out, "bereich", "fall-2", "report.txt"), encoding="utf-8") as f:
            self.assertTrue(f.read().strip().splitlines()[-1].startswith("ERGEBNIS: bekannt – Mikrofon-Abfrage – Zahl"))
        rep = runner.Report("bereich", dict(case, id="fall-3", bekannt={"nirgends": "x"}), self.out)
        with redirect_stdout(io.StringIO()):
            rep.check("Zahl", "1", "2", False)
            self.assertEqual(rep.finish(), 1)

    def test_mask_keeps_paths_ids_and_words(self):
        for keep in ("/var/folders/f0/r5pxll8x3db4ls1b06knb_jw0000gn/T/x", "doc-kontoeroeffnung-scan-png-canto4",
                     "20261208-155527-018a13", "Kontokorrentkreditvereinbarungsunterlagen"):
            self.assertEqual(runner.mask(keep), keep)
        self.assertEqual(runner.mask("a3f9c2e1b7d04f6a8e5c3b2a1f0e9d8c7b6a"), "[…]")

    def test_a_case_without_the_app(self):
        env = dict(os.environ, BRAIN_SETUP_HOME=self.out, ABNAHME_OHNE_BILD="1")
        res = subprocess.run([sys.executable, os.path.join(ROOT, "abnahme.py"), "--fall", "uebersetzungen/vor-modelle", "--aus", self.out],
                             env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(res.returncode, 1)
        self.assertIn("ERGEBNIS: FEHLER – Brain-Agent läuft nicht", res.stdout.strip().splitlines()[-1])
        self.assertTrue(os.path.exists(os.path.join(self.out, "uebersetzungen", "vor-modelle", "report.txt")))

    def test_list(self):
        res = subprocess.run([sys.executable, os.path.join(ROOT, "abnahme.py"), "--liste", "uebersetzungen"],
                             capture_output=True, text=True, timeout=60)
        self.assertEqual(res.returncode, 0)
        self.assertTrue(res.stdout.startswith("vor-modelle"))


if __name__ == "__main__":
    unittest.main()


class PiiModeArea(unittest.TestCase):
    """The PII mode cases: made-up values only, every chat case cleans up its chats."""

    def test_values_are_in_the_texts_and_made_up(self):
        _, module = runner.load_area("pii-modus")
        for value in module.DATA["werte"]:
            self.assertIn(value, module.DATA["chat"])
        self.assertIn(module.DATA["werte"][0], module.DATA["uebersetzung"])
        self.assertTrue(module.DATA["hinweis"].startswith("Erfundene"))

    def test_review_values_are_found_with_or_without_spaces(self):
        _, module = runner.load_area("pii-modus")
        self.assertEqual(module.values_in(["AT4832000000 12345864", "Johanna Beispielmayr"]),
                         ["Johanna Beispielmayr", "AT48 3200 0000 1234 5864"])

    def test_opencode_lists_with_data_and_cursor(self):
        _, module = runner.load_area("pii-modus")
        self.assertEqual(module.listed({"data": [{"id": "a"}, "x"], "cursor": "c"}), [{"id": "a"}])
        self.assertEqual(module.listed([{"id": "b"}]), [{"id": "b"}])
        self.assertEqual(module.listed(None), [])
