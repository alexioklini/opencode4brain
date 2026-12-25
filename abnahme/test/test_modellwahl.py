"""lib/modellwahl.py: Lyric in the tests, Rhapsody only for complex cases and never in its expensive hours."""
import calendar
import glob
import io
import json
import os
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stdout
from unittest import mock

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
os.environ["ABNAHME_OHNE_BILD"] = "1"
import modellwahl as W  # noqa: E402
import runner  # noqa: E402


def utc(text):
    return calendar.timegm(time.strptime(text, "%Y-%m-%d %H:%M:%S"))


COMPLEX = {"id": "x-rhapsody", "title": "X (Rhapsody)", "komplex": True, "code": "gui", "expected": "kein gremium-rhapsody-4.1",
           "args": {"modell": "rhapsody-4.1"}, "schritte": [{"modell": "Rhapsody"}, {"nachricht": "Hallo"}]}


class Hours(unittest.TestCase):
    def test_borders(self):  # 2026-12-28 is a Monday
        for at, want in (("05:59:59", False), ("06:00:00", True), ("09:59:59", True), ("10:00:00", False)):
            self.assertEqual(W.teuer(utc("2026-12-28 " + at)), want, at)

    def test_weekend(self):
        for day, want in (("2026-12-25", True), ("2026-12-26", False), ("2026-12-27", False), ("2026-12-28", True)):
            self.assertEqual(W.teuer(utc(day + " 08:00:00")), want, day)

    @unittest.skipUnless(hasattr(time, "tzset"), "needs tzset")
    def test_summer_time_and_the_devices_zone_change_nothing(self):
        before = os.environ.get("TZ")
        try:
            for zone in ("Europe/Vienna", "America/New_York", "UTC"):
                os.environ["TZ"] = zone
                time.tzset()
                for day in ("2026-07-06", "2026-12-28"):  # Mondays, summer and winter
                    got = [W.teuer(utc("%s %02d:00:00" % (day, h))) for h in (5, 6, 9, 10)]
                    self.assertEqual(got, [False, True, True, False], (zone, day))
        finally:
            os.environ.pop("TZ", None) if before is None else os.environ.__setitem__("TZ", before)
            time.tzset()


class Case(unittest.TestCase):
    cheap, dear = utc("2026-12-28 05:00:00"), utc("2026-12-28 07:00:00")

    def test_complex_case_switches_everywhere_but_in_its_id(self):
        self.assertIs(W.jetzt(COMPLEX, self.cheap), COMPLEX)
        c = W.jetzt(COMPLEX, self.dear)
        self.assertEqual((c["id"], c["title"], c["args"]["modell"], c["schritte"][0]["modell"], c["expected"]),
                         ("x-rhapsody", "X (Lyric)", "lyric-4", "Lyric", "kein gremium-lyric-4"))
        self.assertEqual(COMPLEX["title"], "X (Rhapsody)")  # the case as written stays

    def test_other_cases_stay(self):
        for model in ("canto-4", "lyric-4"):
            c = {"id": "y", "args": {"modell": model}}
            self.assertIs(W.jetzt(c, self.dear), c)

    def test_a_case_that_always_asks_rhapsody_does_not_start(self):
        c = {"id": "z", "nur_rhapsody": "die Seite bietet nur Rhapsody an"}
        self.assertEqual(W.gesperrt(c, self.cheap), "")
        self.assertIn("nur Rhapsody", W.gesperrt(c, self.dear))
        # the reason keeps its words also when the case itself switches
        self.assertIn("nur Rhapsody", W.gesperrt(W.jetzt(dict(c, komplex=True), self.dear), self.dear))

    def test_its_api_case_fails_and_is_never_skipped(self):
        class Module:
            @staticmethod
            def c_x(app, rep, fall):
                raise AssertionError("started")
        out = io.StringIO()
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(W, "teuer", return_value=True), redirect_stdout(out):
            code = runner.run_case("uebersetzungen", {"id": "z", "code": "c_x", "nur_rhapsody": "die Seite bietet nur Rhapsody an"}, Module, tmp)
        self.assertEqual(code, 1)
        self.assertIn("ERGEBNIS: FEHLER – teure Zeit von Rhapsody", out.getvalue())


class Window(unittest.TestCase):
    """--vorbereite decides once; --warte and --pruefe keep it, also over 06:00 or 10:00."""

    def test_decided_once(self):
        seen = []

        class Module:
            @staticmethod
            def p(app, rep, fall, job):
                seen.append(fall["args"]["modell"])

            @staticmethod
            def gui_warte(app, rep, fall, prev, n):
                seen.append(fall["args"]["modell"])
        case = dict(COMPLEX, pruefe="p")
        app = mock.Mock(base="/nirgends")
        app.log_lines.return_value = []
        app.call.return_value = {}
        for first, model in ((True, "lyric-4"), (False, "rhapsody-4.1")):
            del seen[:]
            out = io.StringIO()
            with tempfile.TemporaryDirectory() as tmp, mock.patch.object(runner, "App", return_value=app), \
                    mock.patch.dict(os.environ, {"ABNAHME_GAST_ORDNER": os.path.join(tmp, "abn")}), redirect_stdout(out):
                with mock.patch.object(W, "teuer", return_value=first):
                    runner.prepare_gui("belege", case, Module, tmp)
                with mock.patch.object(W, "teuer", return_value=not first):
                    runner.wait_gui("belege", case, Module, tmp, 1)
                    runner.check_gui("belege", case, Module, tmp)
            self.assertEqual(seen, [model, model], out.getvalue())
            # the line the host's driver reads (gui/main.go modelLine)
            self.assertEqual("Modellwechsel: rhapsody-4.1 Rhapsody -> lyric-4 Lyric" in out.getvalue(), first)

    def test_an_answer_of_another_model_fails(self):
        class Module:
            turns = staticmethod(lambda chat: [{"assistant": [{"m": "rhapsody-4.1"}, {"m": ""}]}])
            model_of = staticmethod(lambda m: m["m"])
        for want, ok in (("rhapsody-4.1", True), ("lyric-4", False)):
            rep = mock.Mock()
            W.pruefe_antworten(Module, rep, {"args": {"modell": want}}, {"chat": "ses_1"})
            self.assertEqual(rep.check.call_args[0][3], ok)
        rep = mock.Mock()
        W.pruefe_antworten(Module, rep, {"args": {"modell": "lyric-4"}}, {"chats": ["ses_1", "ses_2"]})
        self.assertFalse(rep.check.call_args[0][3])


class ApiChat(unittest.TestCase):
    def test_model_is_set_and_read_back(self):
        calls = []

        def oc(method, path, body=None):
            calls.append((method, path, body))
            return {"data": {"id": "ses_1", "model": {"id": "lyric-4", "providerID": "llmrouter"}}}
        self.assertEqual(W.setze(oc, "ses_1"), "lyric-4")
        self.assertEqual(calls[0], ("POST", "/api/session/ses_1/model", {"model": {"id": "lyric-4", "providerID": "llmrouter"}}))

    def test_not_taken_is_an_error(self):
        with self.assertRaises(RuntimeError):
            W.setze(lambda *a, **k: {"data": {"model": {"id": "rhapsody-4.1"}}}, "ses_1")


class Sources(unittest.TestCase):
    def test_only_what_the_case_asks_to_change_may_change(self):
        import chatfall
        with tempfile.TemporaryDirectory() as tmp:
            for folder, text in (("vorlage", "a"), ("arbeit", "b")):
                os.makedirs(os.path.join(tmp, folder))
                with open(os.path.join(tmp, folder, "x.docx"), "w", encoding="utf-8") as f:
                    f.write(text)
            for changes, ok in (((), False), (["x.docx"], True)):
                rep = mock.Mock()
                chatfall.sources_unchanged(rep, os.path.join(tmp, "arbeit"), os.path.join(tmp, "vorlage"), ["x.docx"], changes)
                self.assertEqual(rep.check.call_args[0][3], ok)


class Shipped(unittest.TestCase):
    KOMPLEX = {"tiefe-kompakt", "gremium", "knopf-gruendlich", "bericht-viele", "recherche-datei", "gui-kundengespraech-rhapsody",
               "chat-portfolio-dashboard-rhapsody", "chat-csv-chaos-rhapsody", "chat-python-zinsen-rhapsody",
               "kombi-wissen-dokument-word-rhapsody", "kombi-wissen-excel-vergleich-rhapsody", "kombi-wissen-erklaeren-html-rhapsody"}

    def cases(self):
        for path in sorted(glob.glob(os.path.join(ROOT, "*", "faelle.json"))):
            with open(path, encoding="utf-8") as f:
                for c in json.load(f)["faelle"]:
                    yield os.path.basename(os.path.dirname(path)), c

    def test_only_the_operators_list_is_complex(self):
        self.assertEqual({c["id"] for _, c in self.cases() if c.get("komplex")}, self.KOMPLEX)

    def test_rhapsody_only_with_a_reason(self):
        for area, c in self.cases():
            text = json.dumps(dict(c, id=""), ensure_ascii=False)
            if "hapsody" in text:
                self.assertTrue(c.get("komplex") or c.get("nur_rhapsody") or c.get("modell_fest"), "%s/%s" % (area, c["id"]))
            if W.modell_von(c) == W.KOMPLEX:
                self.assertTrue(c.get("komplex"), c["id"])

    def test_no_rhapsody_left_in_the_expensive_hours(self):
        for area, c in self.cases():
            now = W.jetzt(c, utc("2026-12-28 07:00:00"))
            self.assertNotEqual(W.modell_von(now), W.KOMPLEX, c["id"])
            self.assertNotIn("Rhapsody", [s.get("modell") for s in now.get("schritte") or []], c["id"])

    def test_the_title_names_the_model_of_a_window_chat(self):
        import chatfall
        for area, c in self.cases():
            model = (c.get("args") or {}).get("modell")
            if c.get("code") == "gui" and model in chatfall.MODEL_NAME and (c["args"].get("nachrichten")):
                self.assertIn(chatfall.MODEL_NAME[model], c["title"], "%s/%s" % (area, c["id"]))
                self.assertIn({"modell": chatfall.MODEL_NAME[model]}, c["schritte"], c["id"])


if __name__ == "__main__":
    unittest.main()
