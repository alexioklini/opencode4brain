"""Self-tests of the area »loeschen« without the app: the cases fit the driver and the manifest, the
test switch of the automatic cases is set only on channel beta, every other chat is kept for the
case and the device is put back as it was – also by --aufraeumen after a case that broke off."""
import contextlib
import io
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
REPO = os.path.dirname(ROOT)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("loeschen")


class FakeApp:
    def __init__(self):
        self.calls, self.bin = [], []

    def call(self, method, path, body=None, timeout=60):
        self.calls.append((path, body))
        if path == "cleanup":
            return {"frist": "30d", "vorgabe": "30d", "arbeitsdateien": True, "ergebnisse": False, "papierkorbTage": 30}
        if path == "bin":
            return {"eintraege": self.bin}
        return {}


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "BRAIN_SETUP_HOME", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"),
                           "BRAIN_SETUP_HOME": os.path.join(self.tmp, "bs"), "ABNAHME_OHNE_BILD": "1"})
        os.makedirs(os.path.join(self.tmp, "bs"))
        self.saved = {k: getattr(F, k) for k in ("all_chats", "make_chat", "session", "bin_of")}

    def tearDown(self):
        for k, v in self.saved.items():
            setattr(F, k, v)
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def case(self, case_id):
        case = next(c for c in CASES if c["id"] == case_id)
        return case, runner.Report("loeschen", case, os.path.join(self.tmp, "aus"))

    def settings(self, channel):
        with open(os.path.join(self.tmp, "bs", "settings.json"), "w", encoding="utf-8") as f:
            json.dump({"channel": channel}, f)

    def stub_chats(self, existing):
        made = []
        F.all_chats = lambda: [{"id": c} for c in existing]
        F.make_chat = lambda app, rep, title, text=None, results=0: made.append(title) or {
            "id": "ses_" + title.split()[-1], "title": title, "dir": "", "results": [], "work": "", "tokens": None}
        F.session = lambda chat: None
        F.bin_of = lambda app, chat: []
        return made


class Cases(Base):
    def test_short_cases_are_there_and_checked(self):
        area = runner.areas()["bereiche"]["loeschen"]
        self.assertFalse(area["freigabe_kurz"])
        ids = [c["id"] for c in CASES]
        self.assertEqual(area["kurz"], [i for i in ids if i in area["kurz"]])
        for c in CASES:
            self.assertEqual(c["code"], "gui", c["id"])
            self.assertTrue(callable(getattr(F, c["pruefe"], None)), c["id"])

    def test_the_default_is_the_manifests(self):
        want = next(c for c in CASES if c["id"] == "vor-aufbewahrung")["args"]
        for channel in ("beta", "stable"):
            with open(os.path.join(REPO, "setup", "channels", channel + ".json"), encoding="utf-8") as f:
                block = json.load(f)["aufbewahrung"]
            self.assertEqual(block["chats"], want["vorgabe"], channel)
            self.assertEqual(block["arbeitsdateien"] == "loeschen", want["arbeitsdateien"], channel)
            self.assertEqual(block["ergebnisse"] == "loeschen", want["ergebnisse"], channel)
            self.assertEqual(block["papierkorbTage"], want["papierkorbTage"], channel)
            self.assertEqual(bool(block.get("festgelegt")), want["festgelegt"], channel)

    def test_the_window_clicks_only_the_cases_own_chats(self):
        for c in CASES:
            named = [s.get("menue_am_chat") or s.get("klicke") or s.get("warte_auf_text") or s.get("pruefe_text") for s in c["schritte"]]
            for text in named:
                if text and text.startswith("Abnahme "):
                    self.assertIn(text, F.TITLES[c["id"]], c["id"])


class Switch(Base):
    def test_only_on_beta_and_nothing_touched(self):
        self.settings("stable")
        self.stub_chats(["ses_a"])
        case, rep = self.case("auto-frist")
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(RuntimeError):
                F.vorher(FakeApp(), rep, case)
        self.assertFalse(os.path.exists(F.switch_file()))
        self.assertFalse(os.path.exists(F.backup_file()))

    def test_others_kept_and_all_put_back(self):
        self.settings("beta")
        with open(F.kept_file(), "w", encoding="utf-8") as f:
            f.write('["ses_alt"]')
        made = self.stub_chats(["ses_alt", "ses_x", "ses_y"])
        app = FakeApp()
        case, rep = self.case("auto-frist")
        with contextlib.redirect_stdout(io.StringIO()):
            state = F.vorher(app, rep, case)
        self.assertEqual(made, F.TITLES["auto-frist"])
        self.assertEqual(F.read_json(F.switch_file()), F.SWITCH["auto-frist"])
        kept = [b["id"] for p, b in app.calls if p == "chat/behalten"]
        self.assertEqual(sorted(kept), ["ses_x", "ses_y"])
        self.assertTrue(os.path.exists(F.backup_file()))
        with contextlib.redirect_stdout(io.StringIO()):
            F.nachher(app, rep, case, json.loads(json.dumps(state)))
        self.assertFalse(os.path.exists(F.switch_file()))
        self.assertEqual(F.read_raw(F.kept_file()), '["ses_alt"]')
        self.assertFalse(os.path.exists(F.backup_file()))

    def test_aufraeumen_after_a_broken_case(self):
        os.makedirs(os.path.dirname(F.backup_file()))
        with open(F.backup_file(), "w", encoding="utf-8") as f:
            json.dump({"case": "auto-behalten", "switch": None, "kept": None}, f)
        for path, text in ((F.switch_file(), '{"minuten": 2}'), (F.kept_file(), '["ses_x"]')):
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
        bin_dir = os.path.join(F.base(), "papierkorb", "2026-12-17")
        for entry, title in (("101500-1", "Abnahme Faelligchat"), ("101600-2", "Mein Chat")):
            os.makedirs(os.path.join(bin_dir, entry))
            with open(os.path.join(bin_dir, entry, "liste.json"), "w", encoding="utf-8") as f:
                json.dump({"art": "chat", "titel": title}, f)
        note = F.aufraeumen_reste(lambda line: None)
        self.assertIn("Testschalter", note)
        self.assertFalse(os.path.exists(F.switch_file()))
        self.assertFalse(os.path.exists(F.kept_file()))
        self.assertEqual(os.listdir(bin_dir), ["101600-2"])
        self.assertIsNone(F.aufraeumen_reste(lambda line: None))

    def test_a_switch_alone_goes_too(self):
        with open(F.switch_file(), "w", encoding="utf-8") as f:
            f.write('{"minuten": 2}')
        self.assertIn("entfernt", F.aufraeumen_reste(lambda line: None))
        self.assertFalse(os.path.exists(F.switch_file()))


if __name__ == "__main__":
    unittest.main()
