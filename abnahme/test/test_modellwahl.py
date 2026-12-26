"""lib/modellwahl.py: Lyric in the tests, Rhapsody only for complex cases and never in its expensive hours."""
import calendar
import glob
import importlib.util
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


class Comparison(unittest.TestCase):
    """--vergleich: every case of vergleich.json with each of the three models, everything else unchanged."""

    def on(self, key):
        return mock.patch.dict(os.environ, {"ABNAHME_VERGLEICH": key})

    def listed(self):
        for name in W.vergleichsfaelle():
            area, _, id = name.partition("/")
            yield area, next(c for c in runner.load_area(area)[0] if c["id"] == id)

    def test_the_operators_cases(self):
        names = W.vergleichsfaelle()
        self.assertEqual((len(names), len(set(names))), (28, 28))
        self.assertNotIn("tiefenrecherche/gremium", names)

    def test_title_click_expected_model_change_together_the_check_stays(self):
        for area, c in self.listed():
            seen = {}
            for key, (model, name) in W.VERGLEICH.items():
                with self.on(key):
                    x = W.jetzt(c, utc("2026-12-28 05:00:00"))
                self.assertEqual((x["id"], x["pruefe"], x.get("limit_s"), W.modell_von(x)), (c["id"], c["pruefe"], c.get("limit_s"), model), c["id"])
                self.assertIn("(%s)" % name, x["title"])
                clicks = [s["modell"] for s in x["schritte"] if "modell" in s]
                self.assertEqual(clicks, [] if "app_modell" in x["args"] else [name], c["id"])
                flat = json.dumps({k: v for k, v in x.items() if k != "id"}, ensure_ascii=False)
                seen[key] = flat.replace(model, "<ID>").replace("(%s)" % name, "(<M>)")
                self.assertEqual([s for s in x["schritte"] if "nachricht" in s], [s for s in c["schritte"] if "nachricht" in s], c["id"])
                self.assertEqual(x["args"].get("nachrichten"), c["args"].get("nachrichten"), c["id"])
            self.assertEqual(len(c["schritte"]), len(json.loads(seen["ballad"])["schritte"]))

    def test_without_the_switch_the_acceptance_is_as_before(self):
        with mock.patch.dict(os.environ):
            os.environ.pop("ABNAHME_VERGLEICH", None)
            self.assertIs(W.jetzt(COMPLEX, utc("2026-12-28 05:00:00")), COMPLEX)
            self.assertEqual(W.fallname("x-rhapsody"), "x-rhapsody")
            import bericht
            self.assertEqual(bericht.suite("belege"), "belege")
            W.sichere(None, None, None, COMPLEX, None)  # touches nothing

    def test_expensive_hours(self):
        dear = utc("2026-12-28 07:00:00")
        for key, held in (("lyric", False), ("rhapsody", True), ("ballad", False)):
            with self.on(key):
                self.assertEqual(bool(W.gesperrt(COMPLEX, dear)), held, key)
                self.assertEqual(W.modell_von(W.jetzt(COMPLEX, dear)), W.VERGLEICH[key][0])

    def test_suites_no_acceptance_counts(self):
        import bericht
        with open(os.path.join(ROOT, "bereiche.json"), encoding="utf-8") as f:
            areas = json.load(f)["bereiche"]
        for key in W.VERGLEICH:
            with self.on(key), mock.patch.dict(os.environ, {"ABNAHME_KURZ": "1"}):
                name = bericht.suite("belege")
                self.assertEqual((name, bericht.planned_here(name)), ("modellvergleich-" + key, 28))
                self.assertFalse(name in areas or name.endswith("-kurz"))
                self.assertEqual(W.fallname("x-rhapsody"), "x")

    def test_unknown_model_and_foreign_case(self):
        with self.on("saga"), self.assertRaises(ValueError):
            W.vergleich()
        with self.assertRaises(ValueError):
            W.umstellen({"id": "x", "args": {"modell": "canto-4"}}, "lyric")
        spec = importlib.util.spec_from_file_location("abnahme_main", os.path.join(ROOT, "abnahme.py"))
        abnahme = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(abnahme)
        out = io.StringIO()
        with mock.patch.dict(os.environ), redirect_stdout(out):
            self.assertEqual(abnahme.main(["--vorbereite", "tiefenrecherche/gremium", "--vergleich", "lyric"]), 1)
        self.assertIn("vergleich.json", out.getvalue())

    def test_sessions_files_and_the_model_that_answered(self):
        for used, ok in ((["ballad-4"], True), (["ballad-4", "lyric-4"], False), ([], False)):
            with tempfile.TemporaryDirectory() as tmp:
                work = os.path.join(tmp, "arbeit")
                os.makedirs(work)
                with open(os.path.join(work, "bericht.docx"), "w") as f:
                    f.write("x")

                class M:
                    @staticmethod
                    def work():
                        return work

                    @staticmethod
                    def oc(method, path, body=None):
                        if "parentID=null" in path:
                            return [{"id": "ses_1", "t": 100}, {"id": "ses_alt", "t": 1}] if "archived=false" in path else []
                        if "parentID=ses_1" in path:
                            return [{"id": "ses_kind", "t": 120}]
                        return {"location": {"directory": work}}
                    listed = staticmethod(lambda x: x)
                    one = staticmethod(lambda x: x)
                    msg_time = staticmethod(lambda s, k: s["t"])
                    messages = staticmethod(lambda sid: [{"id": sid}])
                    turns = staticmethod(lambda sid: [{"assistant": [{"m": x} for x in (["lyric-4"] if sid == "ses_kind" else used)]}])
                    model_of = staticmethod(lambda m: m["m"])
                    tool_calls = staticmethod(lambda t: [{"kurz": "shell {}", "failed": True, "why": "exit 1"}])
                    answer_text = staticmethod(lambda t: "Umsatz 4,35")
                rep = mock.Mock()
                with self.on("ballad"), mock.patch.dict(os.environ, {"ABNAHME_GAST_ORDNER": os.path.join(tmp, "abn")}):
                    W.sichere(M, None, rep, COMPLEX, {"t0": 50})
                self.assertEqual((rep.check.call_args[0][0], rep.check.call_args[0][3]), ("Modell der Antworten", ok))
                out = os.path.join(tmp, "abn-vergleich", "ballad", "x")
                self.assertTrue(os.path.exists(os.path.join(out, "dateien", "0", "bericht.docx")))
                with open(os.path.join(out, "lauf.json"), encoding="utf-8") as f:
                    run = json.load(f)
                self.assertEqual([(s["sitzung"], s["fehlversuche"]) for s in run["sitzungen"]], [("ses_1", 1), ("ses_kind", 1)])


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
