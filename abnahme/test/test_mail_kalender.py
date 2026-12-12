"""Self-tests of the area »mail-kalender« without Outlook, Mail or the app: the invented data is
invented, the preparation writes what Mail imports and cleans up after a failure, brain-mail is never
asked without its fence, and a chat with anything but the invented data is failed without keeping it."""
import contextlib
import email
import io
import json
import mailbox
import os
import shutil
import sys
import tempfile
import unittest
from email.header import decode_header, make_header

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("mail-kalender")


class Folders(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"),
                           "ABNAHME_OHNE_BILD": "1"})
        self.saved = {name: getattr(F, name) for name in ("script", "bm", "run")}
        self.saved_m = {name: getattr(F.M, name) for name in ("turns", "p_chat")}

    def tearDown(self):
        for name, fn in self.saved.items():
            setattr(F, name, fn)
        for name, fn in self.saved_m.items():
            setattr(F.M, name, fn)
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def report(self, case_id):
        case = next(c for c in CASES if c["id"] == case_id)
        return case, runner.Report("mail-kalender", case, os.path.join(self.tmp, "aus"))


class Data(unittest.TestCase):
    def test_only_invented_data_with_the_marker(self):
        d = F.DATA
        self.assertTrue(d["hinweis"].startswith("Erfundene"))
        for m in d["mails"]:
            self.assertIn(d["marke"], m["betreff"])
            self.assertTrue(m["von_adresse"].endswith("example.com"))
        self.assertTrue(d["an"]["adresse"].endswith("example.com"))
        for t in d["termine"]:
            self.assertIn(d["marke"], t["betreff"])
            self.assertTrue(t["beginn"].startswith("2031-") and t["ende"].startswith("2031-"))
        self.assertEqual(sum(1 for m in d["mails"] if m["ungelesen"]), 2)

    def test_every_chat_names_the_folder_or_the_days_and_switches_the_skill_on(self):
        chats = [c for c in CASES if c.get("pruefe") == "p_mail"]
        self.assertTrue(chats)
        for c in chats:
            text = " ".join(m["text"] for m in c["args"]["nachrichten"])
            self.assertTrue("Brain-Abnahme" in text or "2031" in text, c["id"])
            self.assertEqual(c["args"]["stufen"], {"mail-kalender": "ask"})
            clicks = [s.get("klicke") for s in c["schritte"]]
            self.assertEqual("Mail und Kalender" in clicks, not c["id"].startswith("gui-skill-aus"), c["id"])
            self.assertIn({"ordner_waehlen": "{arbeit}"}, c["schritte"])

    def test_short_suite_is_no_gate(self):
        info = runner.areas()["bereiche"]["mail-kalender"]
        self.assertIs(info["freigabe_kurz"], False)
        ids = [c["id"] for c in CASES]
        self.assertTrue(set(info["kurz"]) <= set(ids))
        self.assertEqual(sum(c["limit_s"] for c in CASES if c["id"] in info["kurz"]) <= 15 * 60, True)


class Foreign(unittest.TestCase):
    def result(self):
        mails = [{"id": "a1.x", "datum": "2026-12-12T09:00:00+01:00", "von": "%s <%s>" % (m["von_name"], m["von_adresse"]),
                  "betreff": m["betreff"]} for m in F.DATA["mails"]]
        events = [{"beginn": t["beginn"], "ende": t["ende"], "betreff": t["betreff"], "ort": t["ort"]} for t in F.DATA["termine"]]
        return (json.dumps({"quelle": "apple", "seit": "2026-11-12", "treffer": mails}, ensure_ascii=False, indent=1) + "\n" +
                json.dumps({"quelle": "apple", "von": "2031-03-11T00:00:00+01:00", "bis": "2031-03-13T00:00:00+01:00", "termine": events},
                           ensure_ascii=False, indent=1))

    def test_the_invented_data_is_not_foreign(self):
        self.assertEqual(F.foreign(self.result() + "\nGreta Sandvik schreibt am 12.12. über KRANICH-7731."), 0)

    def test_real_addresses_subjects_and_senders_are_counted(self):
        leak = '{"treffer": [{"von": "Echte Person <echt@firma.de>", "betreff": "Gehaltsabrechnung"}]}'
        self.assertEqual(F.foreign(self.result() + leak), 3)


class Preparation(Folders):
    def test_mbox_for_mails_import(self):
        folder = F.write_mbox(self.tmp)
        self.assertTrue(folder.endswith("ABN-Import.mbox"))
        box = mailbox.mbox(os.path.join(folder, "mbox"))
        subjects = sorted(str(make_header(decode_header(m["Subject"]))) for m in box)
        box.close()
        self.assertEqual(subjects, sorted(m["betreff"] for m in F.DATA["mails"]))
        with open(os.path.join(folder, "mbox"), encoding="utf-8", errors="replace") as f:
            self.assertTrue(f.readline().startswith("From "))

    def test_the_script_of_the_platform(self):
        seen = []
        F.run = lambda argv, timeout=150: (seen.append(argv), (0, 'x\n{"ok": true, "mails": 4}'))[1]
        old = runner.PLATFORM
        try:
            runner.PLATFORM = "windows"
            self.assertEqual(F.script("zaehlen")["mails"], 4)
            self.assertIn("outlook.ps1", " ".join(seen[-1]))
            self.assertIn("-ExecutionPolicy", seen[-1])
            runner.PLATFORM = "mac"
            F.script("anlegen")
            self.assertEqual(seen[-1][:3], ["osascript", "-l", "JavaScript"])
            self.assertTrue(seen[-1][-1].endswith("ABN-Import.mbox"))
        finally:
            runner.PLATFORM = old

    def test_brain_mail_is_never_asked_without_the_fence(self):
        with self.assertRaises(RuntimeError):
            F.bm("mail", "suchen")
        F.fence_on()
        with open(F.fence_file(), encoding="utf-8") as f:
            self.assertEqual(json.load(f), {"ordner": "Brain-Abnahme", "marke": "ABN-MK"})
        F.fence_off()
        self.assertFalse(os.path.exists(F.fence_file()))

    def test_a_failed_preparation_leaves_nothing(self):
        os.makedirs(os.path.dirname(F.program()))
        open(F.program(), "w").close()
        calls = []
        F.bm = lambda *a, **k: (0, {"bereit": True, "abnahme": "nur Testdaten: Ordner Brain-Abnahme"})
        F.script = lambda action: (calls.append(action), {"ok": action != "anlegen", "fehler": "-1743 not authorized"})[1]
        case, rep = self.report("gui-mail-suchen-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(RuntimeError) as err:
                F.vorher(None, rep, case)
        self.assertIn("Erlauben", str(err.exception))  # what to do by hand
        self.assertEqual(calls, ["anlegen", "entfernen"])
        self.assertFalse(os.path.exists(F.fence_file()))
        self.assertFalse(os.path.exists(os.path.join(F.area_dir(), F.DONE_FILE)))

    def test_no_case_without_the_fence_of_brain_mail(self):
        os.makedirs(os.path.dirname(F.program()))
        open(F.program(), "w").close()
        F.bm = lambda *a, **k: (0, {"bereit": True})  # brain-mail 1.0.0: no »abnahme«
        F.script = lambda action: self.fail("no data without the fence")
        case, rep = self.report("gui-termine-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(RuntimeError) as err:
                F.vorher(None, rep, case)
        self.assertIn("1.1.0", str(err.exception))
        self.assertFalse(os.path.exists(F.fence_file()))

    def test_leftovers_of_a_broken_case(self):
        out = []
        self.assertIsNone(F.aufraeumen_reste(out.append))
        os.makedirs(F.area_dir())
        open(os.path.join(F.area_dir(), F.DONE_FILE), "w").close()
        F.fence_on()
        calls = []
        F.script = lambda action: (calls.append(action), {"ok": True, "mails": 0, "termine": 0})[1]
        self.assertIn("entfernt", F.aufraeumen_reste(out.append))
        self.assertEqual(calls, ["entfernen"])
        self.assertFalse(os.path.exists(F.fence_file()))


class Judging(Folders):
    def turns(self, output, command='"/c/mail-kalender/bin/brain-mail" mail suchen --ordner Brain-Abnahme'):
        tool = {"type": "tool", "name": "bash", "state": {"status": "completed", "input": {"command": command},
                                                          "content": [{"type": "text", "text": output}], "metadata": {"exit": 0}}}
        return [{"idle": True, "assistant": [{"type": "assistant", "content": [tool, {"type": "text", "text": "Fertig."}]}]}]

    def test_a_chat_with_real_data_fails_and_keeps_nothing(self):
        F.M.turns = lambda chat: self.turns('{"treffer": [{"von": "Chef <chef@bank.de>", "betreff": "Vertraulich: Gehälter"}]}')
        F.M.p_chat = lambda *a: self.fail("judged although foreign data is in the chat")
        case, rep = self.report("gui-mail-suchen-rhapsody")
        job = {"chat": "ses_x"}
        with contextlib.redirect_stdout(io.StringIO()) as out:
            F.p_mail(None, rep, case, job)
            rep.finish()
        self.assertIsNone(job["found"])
        with open(rep.file("report.txt"), encoding="utf-8") as f:
            text = f.read()
        for secret in ("chef@bank.de", "Gehälter", "Chef"):
            self.assertNotIn(secret, text)
            self.assertNotIn(secret, out.getvalue())
        self.assertIn("außerhalb der Testdaten", text)
        self.assertEqual(F.diagnose(None, rep, case, job), {})

    def test_an_own_way_to_mail_fails(self):
        F.M.turns = lambda chat: self.turns("ok", command="osascript -e 'tell application \"Mail\" to send'")
        F.M.p_chat = lambda *a: {}
        case, rep = self.report("gui-nur-lesen-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            F.p_mail(None, rep, case, {"chat": "ses_x"})
        self.assertTrue(any("Eigener Weg" in r for r in rep.reasons), rep.reasons)

    def test_skill_off_calls_no_brain_mail(self):
        F.M.turns = lambda chat: self.turns("{}")
        F.M.p_chat = lambda *a: {}
        case, rep = self.report("gui-skill-aus-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            F.p_mail(None, rep, case, {"chat": "ses_x"})
        self.assertTrue(any("brain-mail aufgerufen" in r for r in rep.reasons), rep.reasons)

    def test_the_cache_folder_is_no_detour(self):
        roots = F.M.allowed_roots(False)
        cache = F.cache_dirs()[0]
        self.assertTrue(F.M.inside(os.path.join(cache, "x.json"), roots))
        self.assertTrue(F.M.work().endswith(os.path.join("mail-kalender", "arbeit")))


if __name__ == "__main__":
    unittest.main()
