"""Self-tests of the area »tambas« without the app or a bank server: the connector's access data is
kept as the app keeps it, real access data is never overwritten, the prerequisites read the skill and
the connector right, no password goes into a report, and a made-up number in an answer is seen."""
import contextlib
import io
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("tambas")


class FakeApp:
    def __init__(self, connector=None, skills=None):
        self.connector = connector if connector is not None else {
            "id": "tambas", "name": "TAMBAS", "given": True, "mode": "ask", "state": "err",
            "access": [{"key": "TAMBAS_USER", "label": "Benutzer"}, {"key": "TAMBAS_PASSWORD", "label": "Passwort", "kind": "secret"}]}
        self.skill_list = skills or []
        self.calls = []

    def call(self, method, path, body=None, timeout=60):
        self.calls.append((method, path, body))
        if path == "connectors":
            return {"connectors": [self.connector]}
        if path == "skills":
            return {"skills": self.skill_list}
        return {}


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "BRAIN_SETUP_HOME", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"),
                           "BRAIN_SETUP_HOME": os.path.join(self.tmp, "bs"), "ABNAHME_OHNE_BILD": "1"})
        os.makedirs(os.path.join(self.tmp, "bs"))
        self.platform = runner.PLATFORM

    def tearDown(self):
        runner.PLATFORM = self.platform
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def report(self, case_id):
        case = next(c for c in CASES if c["id"] == case_id)
        return case, runner.Report("tambas", case, os.path.join(self.tmp, "aus"))

    def write_access(self, values):
        os.makedirs(F.access_dir(), exist_ok=True)
        for k, v in values.items():
            with open(os.path.join(F.access_dir(), k), "w", encoding="utf-8") as f:
                f.write(v + "\n")


class Access(Base):
    def test_cleared_fields_stay_as_empty_files(self):
        self.write_access(F.KONNEKTOR_ZUGANG)
        F.clear_access()
        self.assertEqual(F.read_access(), {"TAMBAS_USER": "", "TAMBAS_PASSWORD": ""})

    def test_real_access_data_is_never_overwritten(self):
        self.write_access({"TAMBAS_USER": "echte.person", "TAMBAS_PASSWORD": "Geheim!"})
        case, rep = self.report("gui-konnektor-zugang")
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(RuntimeError):
                F.vorher(FakeApp(), rep, case)
        self.assertEqual(F.read_access()["TAMBAS_USER"], "echte.person")
        self.assertEqual(F.aufraeumen_reste(lambda line: None), None)
        self.assertEqual(F.read_access()["TAMBAS_PASSWORD"], "Geheim!")

    def test_invented_access_data_goes_through_the_app_and_back(self):
        app = FakeApp()
        case, rep = self.report("gui-konnektor-chat-rhapsody")
        saved, F.chatfall.setup = F.chatfall.setup, lambda m, app, rep, fall: {"pii": None}
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                F.vorher(app, rep, case)
        finally:
            F.chatfall.setup = saved
        self.assertIn(("POST", "connectors/access", {"cap": {"id": "tambas", "values": F.KONNEKTOR_ZUGANG}}), app.calls)
        self.write_access(F.KONNEKTOR_ZUGANG)  # what the app wrote
        self.assertIn("entfernt", F.aufraeumen_reste(lambda line: None))
        self.assertEqual(F.read_access(), {"TAMBAS_USER": "", "TAMBAS_PASSWORD": ""})


class Prerequisites(Base):
    def skill(self, name, marker, title="tambas"):
        folder = os.path.join(os.environ["XDG_CONFIG_HOME"], "opencode", "skills", name)
        os.makedirs(folder)
        with open(os.path.join(folder, "SKILL.md"), "w", encoding="utf-8") as f:
            f.write("---\nname: %s\ndescription: x\n---\n" % title)
        open(os.path.join(folder, marker), "w").close()

    def run_vor(self, app):
        case, rep = self.report("vor-tambas")
        with contextlib.redirect_stdout(io.StringIO()):
            F.c_vor(app, rep, case)
        return rep.reasons

    def opencode_json(self, text):
        folder = os.path.join(os.environ["XDG_CONFIG_HOME"], "opencode")
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, "opencode.json"), "w", encoding="utf-8") as f:
            f.write(text)

    def test_windows_skill_left_behind_but_off(self):
        # since beta 141 the plugin is gone, its copied folder may stay; beta 142 sets it »off«
        runner.PLATFORM = "windows"
        self.skill("tambas", F.SKILL_MARKER)
        self.opencode_json('{"plugin": ["git+https://example/x.git#wiki-v1::path:wiki"]}')
        self.write_access({"TAMBAS_USER": "", "TAMBAS_PASSWORD": ""})
        self.assertEqual(self.run_vor(FakeApp(skills=[{"id": "tambas", "name": "TAMBAS", "mode": "off"}])), [])
        self.assertEqual(self.run_vor(FakeApp(skills=[])), [])

    def test_windows_skill_on_or_plugin_still_there_fails(self):
        runner.PLATFORM = "windows"
        self.opencode_json('{"plugin": ["git+https://example/x.git#tambas-v1.0.1::path:tambas"]}')
        self.write_access({"TAMBAS_USER": "", "TAMBAS_PASSWORD": ""})
        reasons = self.run_vor(FakeApp(skills=[{"id": "tambas", "name": "TAMBAS", "mode": "always"}]))
        self.assertTrue(any(r.startswith("Plugin opencode-tambas") for r in reasons), reasons)
        self.assertTrue(any(r.startswith("Skill TAMBAS in Brain Agent") for r in reasons), reasons)

    def test_mac_no_skill_connector_reachable_is_wrong_here(self):
        runner.PLATFORM = "mac"
        app = FakeApp(connector={"id": "tambas", "given": True, "mode": "ask", "state": "ok", "access": []})
        reasons = self.run_vor(app)
        self.assertTrue(any(r.startswith("Verbindung") for r in reasons), reasons)
        self.assertTrue(any(r.startswith("Dateien der Zugangsdaten") for r in reasons), reasons)


class Checks(Base):
    def test_password_saved_by_the_window(self):
        self.write_access(F.KONNEKTOR_ZUGANG)
        for k in F.FIELDS:
            os.chmod(os.path.join(F.access_dir(), k), 0o600)
        app = FakeApp()
        app.connector["access"][1]["set"] = True
        case, rep = self.report("gui-konnektor-zugang")
        with contextlib.redirect_stdout(io.StringIO()) as out:
            F.p_konnektor_zugang(app, rep, case, None)
        self.assertEqual(rep.reasons, [])
        self.assertNotIn(F.KONNEKTOR_ZUGANG["TAMBAS_PASSWORD"], out.getvalue())

    def test_a_password_in_a_log_is_found_and_not_printed(self):
        with open(os.path.join(os.environ["BRAIN_SETUP_HOME"], "log.txt"), "w", encoding="utf-8") as f:
            f.write("2026-12-12 10:00:00 Konnektor: X-Tambas-Password=Erfunden-Konnektor-77\n")
        case, rep = self.report("gui-konnektor-zugang")
        with contextlib.redirect_stdout(io.StringIO()) as out:
            hits = F.check_logs(rep)
        self.assertEqual(hits, ["log.txt"])
        self.assertNotIn("Erfunden-Konnektor-77", out.getvalue())

    def test_made_up_numbers(self):
        found = lambda text: [x for x in F.NUMBER.findall(text) if x != "8790"]
        self.assertEqual(found("Die Tabelle MWKS hat 12.345 Datensätze."), ["12.345"])
        self.assertEqual(found("Die Tabelle MWKS hat 1250 Zeilen."), ["1250"])
        self.assertEqual(found("TAMBAS ist unter wpbsvr09:8790 nicht erreichbar, Tabelle MWKS, 3 Versuche."), [])


class Cases(unittest.TestCase):
    def test_no_skill_cases_connector_on_both(self):
        by = {c["id"]: c for c in CASES}
        for id in ("tambas-zugang", "tambas-ohne-zugang-rhapsody", "tambas-keine-verbindung-canto"):
            self.assertNotIn(id, by)  # the skill is gone since beta 141
        self.assertEqual(by["konnektor-dienst-lokal"]["platforms"], "windows")
        for id in ("vor-tambas", "gui-konnektor-zugang", "gui-konnektor-chat-rhapsody"):
            self.assertEqual(by[id]["platforms"], "both", id)
        chat = by["gui-konnektor-chat-rhapsody"]
        clicks = [s.get("klicke") for s in chat["schritte"]]
        self.assertEqual(clicks[clicks.index("Konnektoren") + 1], "TAMBAS")
        self.assertTrue(set(runner.areas()["bereiche"]["tambas"]["kurz"]) <= set(by))

    def test_no_invented_password_on_the_screen(self):
        case = next(c for c in CASES if c["id"] == "gui-konnektor-zugang")
        self.assertGreaterEqual([s.get("pruefe_nicht") for s in case["schritte"]].count("Erfunden-Konnektor-77"), 2)


if __name__ == "__main__":
    unittest.main()
