"""Self-tests of the area »last« (Mail und Kalender unter Last) without Outlook, Mail or the load
data: brain-mail is a stand-in, the fence a no-op. A step passes within 2 s and with the count of
mail-kalender/last/README.md, fails above the limit or with another count, runs once when it hits
brain-mail's time limit, and is skipped with what to do when the load data is not there."""
import contextlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

CASES, F = runner.load_area("last")
FOLDERS = {"ok": True, "ordner": [{"name": "Brain-Last", "mails": 20000}]}


class StandIn:
    """brain-mail: `answers` maps the first words of a call to (seconds, exit code, data)."""

    def __init__(self, answers, folders=FOLDERS):
        self.answers, self.folders, self.calls = answers, folders, []

    def __call__(self, args, timeout):
        self.calls.append(list(args))
        if args[:2] == ["mail", "ordner"]:
            return 0.1, 0, self.folders
        for key, answer in self.answers.items():
            if " ".join(args).startswith(key):
                return answer
        return 0.1, 0, {"ok": True}


class Step(unittest.TestCase):
    def setUp(self):
        self.out = tempfile.mkdtemp()
        self.saved = (F.M.bm, F.M.Fence, F.M.faelle.program, F.M.faelle.via_brain_setup)
        F.M.Fence = contextlib.nullcontext
        F.M.faelle.program = lambda: sys.executable   # a file that is there
        # never Brain Setup or Mail of the machine the tests run on (no mail tests on the dev Mac)
        self.kennung = []
        F.M.faelle.via_brain_setup = lambda script, args, timeout=0: self.kennung.append(args) or (0, '{"ok": true, "id": 4711}')

    def tearDown(self):
        F.M.bm, F.M.Fence, F.M.faelle.program, F.M.faelle.via_brain_setup = self.saved
        shutil.rmtree(self.out, ignore_errors=True)

    def run_case(self, case_id, answers, folders=FOLDERS):
        case = next(c for c in CASES if c["id"] == case_id)
        stand_in = StandIn(answers, folders)
        F.M.bm = stand_in
        rep = runner.Report("last", case, self.out)
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            getattr(F, case["code"])(None, rep, case)
            code = rep.finish()
        with open(rep.file("result.json"), encoding="utf-8") as f:
            result = json.load(f)
        return code, result, stand_in, rep

    def test_within_the_limit_and_with_the_count(self):
        hits = {"ok": True, "treffer": [{"id": "x"}] * 14}
        code, result, stand_in, rep = self.run_case("termine-tag", {"kalender termine": (0.4, 0, {"ok": True, "termine": hits["treffer"]})})
        self.assertEqual(code, 0, result["reasons"])
        self.assertEqual(len([c for c in stand_in.calls if c[0] == "kalender"]), 3)
        with open(rep.diag("kennzahlen.json"), encoding="utf-8") as f:
            numbers = json.load(f)
        self.assertEqual((numbers["median_s"], numbers["anzahl"], numbers["laeufe"]), (0.4, 14, 3))

    def test_over_the_limit_fails(self):
        code, result, _, _ = self.run_case("suchen-von", {"mail suchen": (2.4, 0, {"ok": True, "treffer": [{"id": "a"}]})})
        self.assertEqual(code, 1)
        self.assertTrue(any(r.startswith("Zeit (Median)") for r in result["reasons"]), result["reasons"])
        self.assertEqual(result["component"], "timeout")

    def test_another_count_or_no_more_fails(self):
        code, result, _, _ = self.run_case("suchen-text", {"mail suchen": (0.3, 0, {"ok": True, "treffer": [{"id": "a"}] * 2})})
        self.assertEqual(code, 1)
        self.assertIn("Treffer (erwartet 3, ist 2)", result["reasons"])
        code, result, _, _ = self.run_case("ungelesen", {"mail suchen": (0.3, 0, {"ok": True, "treffer": [{"id": "a"}] * 20})})
        self.assertEqual(code, 1)
        self.assertIn("Treffer (erwartet 20 und mehr, ist 20)", result["reasons"])
        code, result, _, _ = self.run_case("ungelesen", {"mail suchen": (0.3, 0, {"ok": True, "mehr": True, "treffer": [{"id": "a"}] * 20})})
        self.assertEqual(code, 0, result["reasons"])

    def test_at_brain_mails_time_limit_once(self):
        code, result, stand_in, _ = self.run_case("suchen-betreff", {"mail suchen": (150.2, 4, {"ok": False, "art": "zeit", "fehler": "keine Antwort"})})
        self.assertEqual(code, 1)
        self.assertEqual(len([c for c in stand_in.calls if c[:2] == ["mail", "suchen"]]), 1)
        self.assertEqual(result["component"], "timeout")

    def test_without_the_load_data_skipped_with_what_to_do(self):
        code, result, stand_in, _ = self.run_case("frei-tag", {}, folders={"ok": True, "ordner": [{"name": "Posteingang"}]})
        self.assertEqual(code, 0)
        self.assertIn("Lastdaten nicht da", result["skipped"])
        self.assertEqual([c[:2] for c in stand_in.calls], [["mail", "ordner"]])
        code, result, _, _ = self.run_case("vor-last", {"pruefen": (0.1, 0, {"ok": True, "bereit": True, "abnahme": "an"})},
                                           folders={"ok": True, "ordner": []})
        self.assertEqual(code, 0)
        self.assertIn("Lastdaten nicht da", result["skipped"])

    def test_windows_data_file_without_account_counts_as_ready(self):
        saved = runner.PLATFORM
        try:
            runner.PLATFORM = "windows"
            # what brain-mail answers: »konten« left out when 0
            pst = {"ok": True, "bereit": False, "ordner": 1, "hinweis": "In Outlook ist kein Konto eingerichtet.", "abnahme": "an"}
            code, result, _, _ = self.run_case("vor-last", {"pruefen": (0.1, 0, pst)})
            self.assertEqual(code, 0, result["reasons"])
            code, result, _, _ = self.run_case("vor-last", {"pruefen": (0.1, 0, dict(pst, ordner=0))})
            self.assertEqual(code, 1)
            runner.PLATFORM = "mac"
            code, result, _, _ = self.run_case("vor-last", {"pruefen": (0.1, 0, pst)})
            self.assertEqual(code, 1)
        finally:
            runner.PLATFORM = saved

    def test_reading_takes_the_id_of_a_search_hit(self):
        answers = {"mail suchen": (0.2, 0, {"ok": True, "treffer": [{"id": "o42"}]}),
                   "mail lesen o42": (0.3, 0, {"ok": True, "betreff": "[ABN-MK] x"})}
        code, result, stand_in, _ = self.run_case("mail-lesen", answers)
        self.assertEqual(code, 0, result["reasons"])
        self.assertEqual(sum(1 for c in stand_in.calls if c == ["mail", "lesen", "o42"]), 3)
        # no hit: a Mac asks Mail for the number of a message (mac-last.js kennung), Windows has none
        saved = runner.PLATFORM
        try:
            runner.PLATFORM = "windows"
            code, result, _, _ = self.run_case("mail-lesen", {"mail suchen": (0.2, 0, {"ok": True, "treffer": []})})
            self.assertEqual(code, 1)
            self.assertIn("keine Mail zum Lesen gefunden", result["reasons"])
            self.assertEqual(self.kennung, [])
            runner.PLATFORM = "mac"
            code, result, stand_in, _ = self.run_case("mail-lesen", {"mail suchen": (0.2, 0, {"ok": True, "treffer": []}),
                                                                     "mail lesen a1.": (0.5, 0, {"ok": True, "betreff": "x"})})
            self.assertEqual(code, 0, result["reasons"])
            self.assertEqual(self.kennung, [["kennung"]])
            self.assertTrue(any(c[:2] == ["mail", "lesen"] and c[2].startswith("a1.") for c in stand_in.calls))
        finally:
            runner.PLATFORM = saved


class Cases(unittest.TestCase):
    def test_one_case_per_step_of_the_measurement(self):
        steps = [name for name, _ in F.M.plan()]
        self.assertEqual([c["id"] for c in CASES], ["vor-last"] + steps)
        for c in CASES[1:]:
            self.assertEqual(c["args"]["grenze_s"], 2.0, c["id"])
            self.assertEqual(c["platforms"], "both")

    def test_faelle_json_is_what_make_faelle_writes(self):
        with open(os.path.join(ROOT, "last", "faelle.json"), encoding="utf-8") as f:
            before = f.read()
        tmp = tempfile.mkdtemp()
        try:
            shutil.copy(os.path.join(ROOT, "last", "make_faelle.py"), tmp)
            subprocess.run([sys.executable, os.path.join(tmp, "make_faelle.py")], check=True, capture_output=True)
            with open(os.path.join(tmp, "faelle.json"), encoding="utf-8") as f:
                self.assertEqual(f.read(), before)
        finally:
            shutil.rmtree(tmp, ignore_errors=True)

    def test_not_in_the_short_acceptance_and_no_gate(self):
        info = runner.areas()["bereiche"]["last"]
        self.assertFalse(info.get("kurz"))
        self.assertIs(info.get("freigabe_kurz"), False)


if __name__ == "__main__":
    unittest.main()
