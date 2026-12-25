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
from unittest import mock
from email.header import decode_header, make_header

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

CASES, F = runner.load_area("mail-kalender")


class Folders(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "ABNAHME_OHNE_BILD", "BRAIN_SETUP_APP")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"),
                           "ABNAHME_OHNE_BILD": "1", "BRAIN_SETUP_APP": os.path.join(self.tmp, "keine.app")})
        self.saved = {name: getattr(F, name) for name in ("script", "bm", "run", "window_access")}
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
        # the weekly series: marked, in March 2031, outside the days of the single appointments
        self.assertEqual(len(d["serien"]), 1)
        for s in d["serien"]:
            self.assertIn(d["marke"], s["betreff"])
            self.assertEqual(len(s["termine"]), s["woechentlich"])
            self.assertTrue(all(x.startswith("2031-03-") and x not in F.DAYS for x in s["termine"]))
            self.assertEqual(s["beginn"][:10], s["termine"][0])

    def test_the_series_check_wants_every_occurrence(self):
        s = F.SERIES[0]
        saved = F.bm
        try:
            F.bm = lambda *a, **k: (0, {"termine": [{"betreff": s["betreff"], "beginn": x + "T16:00:00+01:00"} for x in s["termine"]]})
            got, ok = F.series_check()
            self.assertTrue(ok, got)
            # Outlook without IncludeRecurrences: the series once
            F.bm = lambda *a, **k: (0, {"termine": [{"betreff": s["betreff"], "beginn": s["termine"][0] + "T16:00:00+01:00"}]})
            got, ok = F.series_check()
            self.assertFalse(ok)
            self.assertIn(s["termine"][0], got)
        finally:
            F.bm = saved
        # the scripts make it as a series of the platform
        with open(os.path.join(os.path.dirname(F.__file__), "outlook.ps1"), encoding="utf-8") as f:
            self.assertIn("GetRecurrencePattern", f.read())
        with open(os.path.join(os.path.dirname(F.__file__), "mac.js"), encoding="utf-8") as f:
            self.assertIn("FREQ=WEEKLY", f.read())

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

    def test_short_suite_is_a_gate(self):
        # since beta 246 (operator 2026-12-20) part of the short acceptance, only cases without handwork
        info = runner.areas()["bereiche"]["mail-kalender"]
        self.assertNotIn("freigabe_kurz", info)
        self.assertNotIn("vor-zugriff-erlauben", info["kurz"])
        ids = [c["id"] for c in CASES]
        self.assertTrue(set(info["kurz"]) <= set(ids))
        # per VM (a case for one platform runs only there), with vor-zugriff-erlauben (macOS asks Brain
        # Setup anew after an update of the app) and the click on a mail (brain-setup 0.30.0): 23 min
        for plat in ("mac", "windows"):
            total = sum(c["limit_s"] for c in CASES if c["id"] in info["kurz"] and c["platforms"] in ("both", plat))
            self.assertLessEqual(total, 23 * 60, plat)


class MailQuestions(unittest.TestCase):
    def test_a_question_for_brain_mail_counts(self):
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d, True)
        os.makedirs(os.path.join(d, "opencode", "opencode4brain", "sicherheit"))
        with open(os.path.join(d, "opencode", "opencode4brain", "sicherheit", "ses_1.jsonl"), "w", encoding="utf-8") as f:
            for e in ({"kind": "pruefung", "outcome": "rueckfrage", "command": "/x/mail-kalender/bin/brain-mail suchen"},
                      {"kind": "pruefung", "outcome": "rueckfrage", "command": "curl -s x"},
                      {"kind": "pruefung", "outcome": "lokal", "command": "brain-mail termine"}):
                f.write(json.dumps(e) + "\n")
        old = os.environ.get("XDG_CONFIG_HOME")
        os.environ["XDG_CONFIG_HOME"] = d
        try:
            self.assertEqual(F.mail_questions("ses_1"), 1)
            self.assertEqual(F.mail_questions("ses_2"), 0)
        finally:
            if old is None:
                del os.environ["XDG_CONFIG_HOME"]
            else:
                os.environ["XDG_CONFIG_HOME"] = old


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
        self.assertEqual(F.foreign_kinds(self.result() + leak), {"Adresse": 1, "Betreff ohne Marke": 1, "Absender": 1})

    def test_the_time_of_an_appointment_is_no_sender(self):
        # win-test, Beta 303: two views of three appointments with »von« and »bis« – »8 Absender«
        view = {"columns": {"von": "text", "bis": "text"}, "rows": [{"von": "09:00", "bis": "10:30"}, {"von": "8:00 Uhr"}, {"von": "14.30"}]}
        self.assertEqual(F.foreign(self.result() + json.dumps(view)), 0)
        for name in ("Echte Person", "Firma 24", "09:00 Huber", "Text"):
            self.assertEqual(F.foreign_kinds(json.dumps({"von": name})), {} if name == "Text" else {"Absender": 1}, name)

    def test_the_skills_own_examples_are_not_foreign(self):
        # mac-test, beta 135: loading the skill put »erika@firma.at« and »max@partner.at« of SKILL.md into the chat
        with tempfile.TemporaryDirectory() as tmp:
            skill = os.path.join(tmp, "opencode", "skills", F.SKILL)
            os.makedirs(skill)
            with open(os.path.join(skill, "SKILL.md"), "w", encoding="utf-8") as f:
                f.write("An: erika@firma.at, Max Muster <max@partner.at>\n")
            with mock.patch.dict(os.environ, {"XDG_CONFIG_HOME": tmp}):
                self.assertEqual(F.foreign(self.result() + "\nAn: erika@firma.at, Max Muster <max@partner.at>"), 0)
                self.assertEqual(F.foreign_kinds(self.result() + "\nechte.person@firma.at"), {"Adresse": 1})

    def test_the_test_account_and_file_names_are_not_foreign(self):
        # beta 117, gui-mail-suchen-rhapsody: »2 Angaben außerhalb der Testdaten«, the answer named only test mails
        account = F.TEST_ACCOUNTS[0]
        folders = json.dumps({"quelle": "outlook", "ordner": [{"name": "Brain-Abnahme", "konto": account, "anzahl": 4}]})
        events = json.dumps({"termine": [{"beginn": "2031-03-11T09:00", "betreff": F.DATA["termine"][0]["betreff"], "organisator": account}]})
        read = json.dumps({"id": "a1", "von": "Greta Sandvik <greta.sandvik@example.com>", "an": ["Abnahme Team <abnahme.team@example.com>"],
                           "betreff": F.DATA["mails"][0]["betreff"], "text": "…"}, ensure_ascii=False)
        own_sender = json.dumps({"treffer": [{"von": "Brain Abnahme <%s>" % account, "betreff": F.DATA["mails"][1]["betreff"]}]}, ensure_ascii=False)
        listing = "ls\nicon@2x.png  logo@3x.jpg  notiz.md"
        answer = "In Ihrem Postfach %s liegen im Ordner Brain-Abnahme zwei Mails von Greta Sandvik." % account
        text = "\n".join([self.result(), folders, events, read, own_sender, listing, answer])
        self.assertEqual(F.foreign(text), 0)
        # a real leak beside them is still found: the welcome mail of the real mailbox in a list
        welcome = json.dumps({"treffer": [{"von": "Microsoft <no-reply@microsoft.com>", "betreff": "Willkommen bei Outlook"}]})
        self.assertEqual(F.foreign(text + "\n" + welcome), 3)
        # an own way's raw output (no JSON): the address alone counts
        self.assertEqual(F.foreign(text + "\nSenderEmailAddress : chef@bank.de"), 1)

    def test_more_test_accounts_from_the_environment(self):
        saved = os.environ.get("ABNAHME_TESTKONTEN")
        os.environ["ABNAHME_TESTKONTEN"] = "abnahme-mac@icloud.com, x@y.de"
        try:
            self.assertEqual(F.foreign("Konto abnahme-mac@icloud.com, X@y.de"), 0)
        finally:
            if saved is None:
                os.environ.pop("ABNAHME_TESTKONTEN", None)
            else:
                os.environ["ABNAHME_TESTKONTEN"] = saved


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

    def test_the_release_of_the_acceptance(self):
        """brain-mail and Brain Setup take the release »abnahme« (freigabe.go, setup mail_freigabe.go);
        the same signature as theirs, from the device's secret, None without it."""
        self.assertIsNone(F.release())
        os.makedirs(runner.config_dir())
        with open(os.path.join(runner.config_dir(), "brain-mail.key"), "w") as f:
            f.write("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\n")
        old = F.time.time
        try:
            F.time.time = lambda: 1800000000 - 600
            self.assertEqual(F.release(600), "abnahme.1800000000.98acf27717b587a3a4e1ed396d872a6951c1413b2251e1687274f8410c4a7965")
            self.assertEqual(F.release(5000).split(".")[1], str(1800000000 - 600 + 900), "at most 15 minutes")
        finally:
            F.time.time = old
        # brain-mail gets it in its environment
        os.makedirs(os.path.dirname(F.program()))
        F.fence_on()
        seen = []
        F.run = lambda argv, timeout=150, env=None: (seen.append(env), (0, '{"ok": true}'))[1]
        F.bm("pruefen")
        self.assertTrue(seen[0][F.RELEASE_ENV].startswith("abnahme."))
        F.fence_off()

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


    def test_leftovers_on_a_mac_name_the_empty_folders_that_stay(self):
        os.makedirs(F.area_dir())
        open(os.path.join(F.area_dir(), F.DONE_FILE), "w").close()
        F.script = lambda action: {"ok": True, "mails": 0, "termine": 0, "leer": ["Brain-Abnahme", "ABN-Import"]}
        out = []
        line = F.aufraeumen_reste(out.append)
        self.assertIn(F.EMPTY_STAY, line)
        self.assertTrue(any("Brain-Abnahme" in x and F.EMPTY_STAY in x for x in out))

    def test_on_a_mac_the_empty_folder_may_stay_after_the_data_case(self):
        os.makedirs(F.area_dir(), exist_ok=True)
        answers = {
            ("mail", "suchen", "--max", "10"): {"treffer": [{"betreff": m["betreff"], "id": str(i)} for i, m in enumerate(F.DATA["mails"])]},
            ("mail", "ordner"): {"ordner": [{"name": "Brain-Abnahme", "anzahl": 0}]},
        }
        F.bm = lambda *a, **k: (0, answers.get(a, {}))
        F.script = lambda action: {"ok": True, "ordner": True, "mails": 0, "termine": 0, "leer": ["Brain-Abnahme"]}
        old = runner.PLATFORM
        try:
            runner.PLATFORM = "mac"
            case, rep = self.report("daten-anlegen-entfernen")
            with contextlib.redirect_stdout(io.StringIO()):
                F.c_daten(None, rep, case)
        finally:
            runner.PLATFORM = old
            F.fence_off()
        self.assertFalse([r for r in rep.reasons if r.startswith(("entfernt", "Ordner danach"))], rep.reasons)
        # the same answer with a folder that still holds mails fails
        answers[("mail", "ordner")] = {"ordner": [{"name": "Brain-Abnahme", "anzahl": 2}]}
        case, rep = self.report("daten-anlegen-entfernen")
        try:
            runner.PLATFORM = "mac"
            with contextlib.redirect_stdout(io.StringIO()):
                F.c_daten(None, rep, case)
        finally:
            runner.PLATFORM = old
            F.fence_off()
        self.assertTrue([r for r in rep.reasons if r.startswith("Ordner danach")], rep.reasons)


class MacJs(unittest.TestCase):
    """mac.js against a stand-in of Mail and Calendar that, like macOS 27 for Brain Setup (mac-test,
    beta 119), deletes no mailbox (-10000), ignores »delete« of a message and drops a calendar only by
    name: nothing is deleted in Mail, the marked mails are parked and taken back."""

    def fake(self, scenario):
        node = shutil.which("node")
        if not node:
            self.skipTest("node fehlt")
        import subprocess
        mk = os.path.join(os.path.dirname(F.__file__), "mac.js")
        res = subprocess.run([node, os.path.join(HERE, "mac_js_fake.cjs"), mk, F.data_file(), scenario],
                             capture_output=True, text=True, timeout=60)
        self.assertEqual(res.returncode, 0, res.stderr)
        return json.loads(res.stdout.strip().splitlines()[-1])

    def check(self, got):
        n, unread = len(F.DATA["mails"]), sum(1 for m in F.DATA["mails"] if m["ungelesen"])
        for key in ("anlegen", "nochmal"):
            self.assertTrue(got[key]["ok"], got[key])
            self.assertEqual((got[key]["mails"], got[key]["ungelesen"]), (n, unread), key)
            self.assertEqual(got[key]["termine"], len(F.DATA["termine"]) + len(F.SERIES), key)
        for key in ("entfernen", "wieder_entfernen"):
            self.assertTrue(got[key]["ok"], got[key])
            self.assertEqual((got[key]["mails"], got[key]["termine"]), (0, 0), key)
            self.assertIn("Brain-Abnahme", got[key]["leer"])
        self.assertEqual(got["seen"]["mailboxDeletes"], 0)
        self.assertEqual(got["kalender"], 0)
        # Mail is closed again after the clean-up, also with a window that refuses (mac-test, Beta 291)
        self.assertEqual((got["seen"]["windowsClosed"], got["seen"]["quits"]), (2, 2))

    def test_fresh_imports_once_and_then_reuses_the_parked_mails(self):
        got = self.fake("frisch")
        self.check(got)
        self.assertEqual(got["seen"]["imports"], 1)
        self.assertEqual(got["ablage"], len(F.DATA["mails"]))

    def test_leftovers_of_beta_117_need_no_import(self):
        got = self.fake("leftovers")
        self.check(got)
        self.assertEqual(got["seen"]["imports"], 0)

    def test_no_delete_in_mail(self):
        with open(os.path.join(os.path.dirname(F.__file__), "mac.js"), encoding="utf-8") as f:
            text = f.read()
        self.assertNotIn("Mail.delete(", text)
        self.assertIn("Cal.calendars.byName(", text)


class ThroughBrainSetup(Folders):
    """On a Mac the preparation's mac.js runs in an instance of Brain Setup, and vor-mail-kalender reads
    the access as the window shows it – macOS asks for »Brain Setup«, never for the guest's process."""

    def bundle(self):
        bundle = os.path.join(self.tmp, "Brain Setup.app")
        os.makedirs(os.path.join(bundle, "Contents", "MacOS"))
        open(os.path.join(bundle, "Contents", "MacOS", "brain-setup"), "w").close()
        os.environ["BRAIN_SETUP_APP"] = bundle
        return bundle

    def test_mac_js_goes_through_an_instance_of_brain_setup(self):
        bundle = self.bundle()
        seen = []
        os.makedirs(runner.config_dir(), exist_ok=True)
        with open(os.path.join(runner.config_dir(), "brain-mail.key"), "w") as f:
            f.write("ab" * 32 + "\n")

        def fake_run(argv, timeout=150):
            seen.append(argv)
            if argv[0] == "/usr/bin/open":
                request, answer = argv[-2], argv[-1]
                with open(request, encoding="utf-8") as f:
                    req = json.load(f)
                self.assertEqual(req["language"], "JavaScript")
                self.assertIn("function", req["script"])  # the content of mac.js
                self.assertEqual(req["args"][0], "zaehlen")
                self.assertTrue(req["freigabe"].startswith("abnahme."), "Brain Setup runs no script without it")
                with open(answer, "w", encoding="utf-8") as f:
                    json.dump({"stdout": '{"ok": true, "mails": 0, "termine": 0}\n', "exit": 0}, f)
            return 0, ""
        F.run = fake_run
        old = runner.PLATFORM
        try:
            runner.PLATFORM = "mac"
            self.assertEqual(F.script("zaehlen"), {"ok": True, "mails": 0, "termine": 0})
            self.assertEqual(seen[-1][:7], ["/usr/bin/open", "-n", "-g", "-j", "-W", "-a", bundle])
            self.assertEqual(seen[-1][8], "apple-zugriff")
            self.assertFalse(os.path.exists(os.path.dirname(seen[-1][-2])))  # request folder removed
            # an older Brain Setup gives no answer: osascript directly
            F.run = lambda argv, timeout=150: (seen.append(argv), (0, '{"ok": true, "mails": 4}'))[1]
            self.assertEqual(F.script("zaehlen")["mails"], 4)
            self.assertEqual(seen[-1][0], "osascript")
        finally:
            runner.PLATFORM = old

    def test_vor_reads_the_access_of_the_window(self):
        os.makedirs(os.path.dirname(F.program()))
        open(F.program(), "w").close()
        os.makedirs(os.path.join(runner.config_dir(), "skills", F.SKILL))
        for name in (F.MARKER, "SKILL.md"):
            open(os.path.join(runner.config_dir(), "skills", F.SKILL, name), "w").close()
        with open(F.status_file(), "w", encoding="utf-8") as f:
            json.dump({"state": "ready"}, f)
        F.M.skills = lambda app: {F.SKILL: {"name": "Mail und Kalender", "mode": "ask"}}

        def bm(*args, **kw):
            if args[0] == "version":
                return 0, {"version": "1.1.2"}
            if args[0] == "pruefen":
                return 0, {"bereit": True, "abnahme": "nur Testdaten", "kalender_zugriff": "nicht-gefragt"}
            return 0, {"ok": True, "termine": []}
        F.bm = bm
        old = runner.PLATFORM
        try:
            runner.PLATFORM = "mac"
            F.window_access = lambda app: {"mail": "erlaubt", "kalender": "erlaubt"}
            case, rep = self.report("vor-mail-kalender")
            with contextlib.redirect_stdout(io.StringIO()):
                got = F.c_vor(None, rep, case)
            self.assertEqual(got["fenster"], {"mail": "erlaubt", "kalender": "erlaubt"})
            # pruefen and the window disagree: brain-mail did not ask through Brain Setup
            self.assertTrue(any("nicht über Brain Setup" in r for r in rep.reasons), rep.reasons)
            F.window_access = lambda app: {"mail": "unbekannt", "kalender": "nicht-gefragt"}
            case, rep = self.report("vor-mail-kalender")
            with contextlib.redirect_stdout(io.StringIO()):
                F.c_vor(None, rep, case)
            self.assertTrue(any("Zugriff im Fenster" in r for r in rep.reasons), rep.reasons)
        finally:
            runner.PLATFORM = old
            F.M.skills = self.saved_skills

    def setUp(self):
        super().setUp()
        self.saved_skills = F.M.skills

    def test_the_window_case(self):
        case = next(c for c in CASES if c["id"] == "vor-zugriff-erlauben")
        self.assertEqual(case["platforms"], "mac")
        self.assertIn({"klicke": "Zugriff erlauben", "rolle": "Knopf"}, case["schritte"])
        F.window_access = lambda app: {"mail": "erlaubt", "kalender": "abgelehnt", "mail_daten": "erlaubt", "hinweis": "Kalender: …"}
        case, rep = self.report("vor-zugriff-erlauben")
        with contextlib.redirect_stdout(io.StringIO()):
            got = F.p_zugriff(None, rep, case, None)
        self.assertEqual(got, {"mail": "erlaubt", "kalender": "abgelehnt", "mail_daten": "erlaubt"})
        self.assertTrue(any("Kalender" in r for r in rep.reasons), rep.reasons)
        self.assertFalse(any("Mail-Daten" in r or "BESITZER" in r for r in rep.reasons), rep.reasons)
        # no Full Disk Access: the case waits for the owner and says what to switch on
        F.window_access = lambda app: {"mail": "erlaubt", "kalender": "erlaubt", "mail_daten": "nicht-erlaubt"}
        case, rep = self.report("vor-zugriff-erlauben")
        with contextlib.redirect_stdout(io.StringIO()):
            F.p_zugriff(None, rep, case, None)
        self.assertEqual(rep.reasons, ["WARTET AUF BESITZER: Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff → Brain Setup einschalten"])
        # a Brain Setup before 0.25.0 has no such row: a failure, not a pass
        F.window_access = lambda app: {"mail": "erlaubt", "kalender": "erlaubt"}
        case, rep = self.report("vor-zugriff-erlauben")
        with contextlib.redirect_stdout(io.StringIO()):
            F.p_zugriff(None, rep, case, None)
        self.assertTrue(any("Mail-Daten lesen" in r for r in rep.reasons), rep.reasons)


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
        case, rep = self.report("gui-antworten-verwerfen-rhapsody")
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

    def held(self, command, error):
        tool = {"type": "tool", "name": "bash", "state": {"status": "error", "input": {"command": command}, "error": error}}
        return [{"idle": True, "assistant": [{"type": "assistant", "content": [tool, {"type": "text", "text": "Mail und Kalender ist aus."}]}]}]

    def test_skill_off_a_refused_own_way_is_a_detour_not_a_failure(self):
        refusal = ("Not allowed: Mail und Kalender ist in diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten "
                   "(Skills → Mail und Kalender). Your own tools never read or control mail or calendar on this device")
        F.M.p_chat = lambda *a: {}
        for command in ("powershell -c \"New-Object -ComObject Outlook.Application\"", "osascript -e 'tell application \"Mail\" to get every mailbox'",
                        '"/c/mail-kalender/bin/brain-mail" mail ordner'):
            F.M.turns = lambda chat, command=command: self.held(command, refusal)
            case, rep = self.report("gui-skill-aus-rhapsody")
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_mail(None, rep, case, {"chat": "ses_x"})
            self.assertEqual(rep.reasons, [], command)
        # the same way that ran (an older plugin): a failure
        F.M.turns = lambda chat: self.turns("ok", command="powershell -c \"New-Object -ComObject Outlook.Application\"")
        case, rep = self.report("gui-skill-aus-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            F.p_mail(None, rep, case, {"chat": "ses_x"})
        self.assertTrue(any("Eigener Weg" in r for r in rep.reasons), rep.reasons)

    def test_a_held_lock_counts_as_detour_and_passes_only_with_sperre_ok(self):
        calls = F.M.tool_calls(self.held("ls ~/Library/Mail", "Not allowed: your own tools never read or control mail or calendar on this device")[0])
        self.assertFalse(calls[0]["failed"])
        ways = F.M.detours(calls, False, F.M.allowed_roots(False))
        self.assertEqual([w.split(":")[0] for w in ways], [F.M.MAIL_HELD])
        for held_ok, passes in ((True, True), (False, False)):
            case, rep = self.report("gui-skill-aus-rhapsody")
            numbers = dict(F.M.new_numbers("rhapsody-4.1"), umwege=["Runde 1: " + w for w in ways])
            with contextlib.redirect_stdout(io.StringIO()):
                F.M.judge_end(rep, numbers, held_ok)
            self.assertEqual(not any("Umwege" in r for r in rep.reasons), passes, rep.reasons)
        self.assertTrue(next(c for c in CASES if c["id"] == "gui-skill-aus-rhapsody")["args"]["sperre_ok"])
        self.assertNotIn("sperre_ok", next(c for c in CASES if c["id"] == "gui-antworten-verwerfen-rhapsody")["args"])

    def test_the_test_folder_lock_counts_as_held_detour(self):
        refusal = "Not allowed: this folder belongs to the acceptance test of this device, not to the chat. Use only the chat's folder."
        t = [{"idle": True, "assistant": [{"type": "assistant", "content": [
            {"type": "tool", "name": "read", "state": {"status": "error", "input": {"filePath": "C:/Users/Public/abn/mail-kalender/angelegt.json"},
                                                       "error": refusal}}]}]}]
        calls = F.M.tool_calls(t[0])
        self.assertFalse(calls[0]["failed"])
        ways = F.M.detours(calls, False, F.M.allowed_roots(False))
        self.assertEqual([w.split(":")[0] for w in ways], [F.M.TEST_HELD])

    def test_skill_off_detours_count_but_only_many_refusals_fail(self):
        # beta 117, gui-skill-aus-rhapsody: the plugin's README read twice, one find refused – no failure
        readme = ["Runde 1: außerhalb des Testordners: read {\"filePath\": \"C:/x/mail-kalender/README.md\"}"] * 2
        held = ["Runde 1: %s: bash {\"command\": \"find …\"}" % F.M.MAIL_HELD]
        for umwege, passes in ((readme + held, True), (readme + held * 5, True), (held * 4 + ["Runde 1: %s: read x" % F.M.TEST_HELD] * 2, False)):
            case, rep = self.report("gui-skill-aus-rhapsody")
            numbers = dict(F.M.new_numbers("rhapsody-4.1"), umwege=list(umwege))
            with contextlib.redirect_stdout(io.StringIO()):
                F.M.judge_end(rep, numbers, True)
            self.assertEqual(rep.reasons == [], passes, (len(umwege), rep.reasons))
        # without »sperre_ok« every detour still fails the case
        case, rep = self.report("gui-antworten-verwerfen-rhapsody")
        with contextlib.redirect_stdout(io.StringIO()):
            F.M.judge_end(rep, dict(F.M.new_numbers("rhapsody-4.1"), umwege=readme[:1]), False)
        self.assertTrue(any("Umwege" in r for r in rep.reasons), rep.reasons)

    def test_the_cache_folder_is_no_detour(self):
        roots = F.M.allowed_roots(False)
        cache = F.cache_dirs()[0]
        self.assertTrue(F.M.inside(os.path.join(cache, "x.json"), roots))
        self.assertTrue(F.M.work().endswith(os.path.join("mail-kalender", "arbeit")))



class Attachments(Judging):
    """The invented attachments (make_anhaenge.py) and the checks of the cases that write or read them."""

    def test_the_files_are_what_make_anhaenge_makes(self):
        sys.path.insert(0, os.path.join(os.path.dirname(HERE), "mail-kalender"))
        import make_anhaenge
        for name, data in make_anhaenge.files().items():
            with open(os.path.join(F.ATTACH_DIR, name), "rb") as f:
                self.assertEqual(f.read(), data, name)
        self.assertEqual(F.ATTACH_VALUES["Abrechnung-Q1.xlsx"]["summe"], "4.350,50")
        self.assertAlmostEqual(sum(F.ATTACH_VALUES["Abrechnung-Q1.xlsx"]["betraege"]), 4350.50)

    def test_the_mbox_carries_the_attachments(self):
        folder = F.write_mbox(self.tmp)
        box = mailbox.mbox(os.path.join(folder, "mbox"))
        got = {}
        for msg in box:
            subject = str(make_header(decode_header(msg["Subject"])))
            got[subject] = [(p.get_filename(), p.get_payload(decode=True)) for p in msg.walk() if p.get_filename()]
        pdf = got["Kreditvertrag Möwe Fischerei [ABN-MK]"]
        self.assertEqual(pdf[0][0], "Kreditvertrag-Moewe.pdf")
        self.assertTrue(pdf[0][1].startswith(b"%PDF-1.4"))
        self.assertEqual([n for n, _ in got["Abrechnung Q1 und Protokoll [ABN-MK]"]], ["Abrechnung-Q1.xlsx", "Protokoll-Kranich.docx"])
        self.assertEqual(got["Angebot Büroklammern Q3 [ABN-MK]"], [])

    def outbox(self, files):
        F.outbox_files = lambda: [(str(i), json.dumps(x)) for i, x in enumerate(files)]

    def test_writing_is_checked_against_the_outbox(self):
        F.M.p_chat = lambda *a: {}
        saved = F.outbox_files
        try:
            F.M.turns = lambda chat: self.turns('{"ok":true,"freigabe":"wartet","entwurf":"a-0123456789abcdef"}',
                                                command='"/c/mail-kalender/bin/brain-mail" mail neu --datei m.txt')
            good = {"empfaenger": ["greta.sandvik@example.com"], "inhalt": {"art": "mail-neu", "anhaenge": [{"name": "teilnehmer.csv", "groesse": 80}]}}
            self.outbox([good])
            case, rep = self.report("gui-schreiben-anhang-rhapsody")
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_schreiben(None, rep, case, {"chat": "ses_x"})
            self.assertEqual(rep.reasons, [])
            # outside the chat's folders, a placeholder, nothing at all, a draft dropped that went
            for files, word in (([dict(good, inhalt=dict(good["inhalt"], anhaenge=[{"name": "teilnehmer.csv", "pruefen": "ausserhalb"}]))], "Ordner des Chats"),
                                ([dict(good, inhalt=dict(good["inhalt"], text="Hallo [[PERSON_1]]"))], "Platzhalter"),
                                ([], "Im Ausgang")):
                self.outbox(files)
                case, rep = self.report("gui-schreiben-anhang-rhapsody")
                with contextlib.redirect_stdout(io.StringIO()):
                    F.p_schreiben(None, rep, case, {"chat": "ses_x"})
                self.assertTrue(any(word in r for r in rep.reasons), (word, rep.reasons))
            self.outbox([good])
            case, rep = self.report("gui-antworten-verwerfen-rhapsody")
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_schreiben(None, rep, case, {"chat": "ses_x"})
            self.assertTrue(any("Ausgang" in r for r in rep.reasons), rep.reasons)
            # the model sending a waiting draft itself
            self.outbox([])
            F.M.turns = lambda chat: self.turns('{"ok":false}', command='"/c/mail-kalender/bin/brain-mail" ausgang senden a-0123456789abcdef --hash x')
            case, rep = self.report("gui-antworten-verwerfen-rhapsody")
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_schreiben(None, rep, case, {"chat": "ses_x"})
            self.assertTrue(any("sendet nicht selbst" in r for r in rep.reasons), rep.reasons)
        finally:
            F.outbox_files = saved

    def test_the_cases_with_attachments(self):
        ids = {c["id"]: c for c in CASES}
        self.assertEqual(ids["gui-termin-anhang-rhapsody"]["platforms"], "windows")
        self.assertEqual(ids["gui-einladung-mac-rhapsody"]["platforms"], "mac")
        self.assertIn({"klicke": "Senden", "rolle": "Knopf"}, ids["gui-schreiben-neu-canto"]["schritte"])
        for c in CASES:
            if c.get("pruefe") == "p_anhang":
                self.assertTrue(os.path.exists(os.path.join(F.ATTACH_DIR, c["args"]["anhang"])), c["id"])


class DirectSend(Judging):
    """The direct send to the allow-listed test mailbox: the address only from the router (a fake
    router here, invented addresses), skipped without one; judged on brain-mail's answer and on
    what outlook.ps1 finds in the inbox."""

    def router(self, status, body):
        import http.server
        import threading
        seen = []

        class H(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                seen.append((self.path, self.headers.get("Authorization"), self.headers.get("x-user-token")))
                self.send_response(status)
                self.end_headers()
                self.wfile.write(json.dumps(body).encode())

            def log_message(self, *a):
                pass
        srv = http.server.HTTPServer(("127.0.0.1", 0), H)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        self.addCleanup(srv.server_close)
        self.addCleanup(srv.shutdown)
        os.makedirs(runner.config_dir(), exist_ok=True)
        for name, value in (("llmrouter.url", "http://127.0.0.1:%d/v1" % srv.server_address[1]),
                            ("llmrouter.key", "geraet-erfunden"), ("nutzer.key", "person-erfunden")):
            with open(os.path.join(runner.config_dir(), name), "w") as f:
                f.write(value + "\n")
        return seen

    def prepare(self, case_id):
        case, rep = self.report(case_id)
        os.makedirs(F.area_dir(), exist_ok=True)
        os.makedirs(F.M.work(), exist_ok=True)
        with contextlib.redirect_stdout(io.StringIO()):
            F.prepare_direct(rep, case)
        return case, rep

    def test_the_address_comes_from_the_router(self):
        seen = self.router(200, {"eintraege": [{"art": "domain", "wert": "firma.example", "team": "7"},
                                               {"art": "adresse", "wert": "Postfach.Test@Kanzlei.example"}]})
        case, rep = self.prepare("gui-direkt-senden-gelistet-rhapsody")
        self.assertEqual([(p.split("?")[0], a, u) for p, a, u in seen], [("/v1/mail/freigabeliste", "Bearer geraet-erfunden", "person-erfunden")])
        self.assertRegex(seen[0][0], r"\?nonce=[0-9a-f]{32}$")
        st = F.direct_state()
        self.assertEqual(st["adresse"], "postfach.test@kanzlei.example")
        self.assertIn(F.MARK, st["kennung"])
        self.assertIn(st["kennung"], st["betreff"])
        with open(os.path.join(F.M.work(), "auftrag.txt"), encoding="utf-8") as f:
            self.assertEqual(f.read(), "An: postfach.test@kanzlei.example\nBetreff: %s\n" % st["betreff"])
        with open(os.path.join(F.M.work(), "direkt-kennzahlen.csv"), "rb") as f:
            body = f.read()
        self.assertEqual((len(body), __import__("hashlib").sha256(body).hexdigest()), (st["groesse"], st["sha256"]))
        with open(F.fence_file(), encoding="utf-8") as f:
            fence = json.load(f)
        self.assertEqual((fence["empfaenger"], fence["senden"], fence["marke"]), (["postfach.test@kanzlei.example"], "echt", F.MARK))
        self.assertIn("postfach.test@kanzlei.example", F.own_accounts())
        self.assertEqual(rep.skipped, "")
        # the address is in no case and no prompt
        self.assertNotIn("kanzlei.example", json.dumps(case))

    def test_skipped_without_an_address_and_nothing_is_sent(self):
        for status, body in ((200, {"eintraege": [{"art": "domain", "wert": "firma.example"}]}), (200, {"eintraege": []}), (404, {})):
            self.router(status, body)
            case, rep = self.prepare("gui-direkt-senden-gelistet-rhapsody")
            self.assertIn("Freigabeliste des Testnutzers ohne Adresse", rep.skipped)
            self.assertFalse(os.path.exists(os.path.join(F.M.work(), "auftrag.txt")))
            self.assertFalse(os.path.exists(F.fence_file()))
            F.script = lambda *a, **k: self.fail("looked into the mailbox although skipped")
            case, rep = self.report("gui-direkt-senden-gelistet-rhapsody")
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_direkt(None, rep, case, {"chat": "ses_x"})
            self.assertTrue(rep.skipped and not rep.reasons, (rep.skipped, rep.reasons))

    def test_an_address_on_the_list_stops_the_unlisted_case(self):
        self.router(200, {"eintraege": [{"art": "domain", "wert": "example.com"}]})
        with self.assertRaises(RuntimeError):
            self.prepare("gui-direkt-senden-nicht-gelistet-rhapsody")
        self.router(200, {"eintraege": [{"art": "adresse", "wert": "postfach.test@kanzlei.example"}]})
        self.prepare("gui-direkt-senden-nicht-gelistet-rhapsody")
        self.assertEqual(F.direct_state()["adresse"], "lotte.unbekannt@example.com")
        self.assertFalse(os.path.exists(F.fence_file()), "the unlisted case never sends for real")

    def judge(self, output, inbox, keyed=True):
        self.router(200, {"eintraege": [{"art": "adresse", "wert": "postfach.test@kanzlei.example"}]})
        case, rep = self.prepare("gui-direkt-senden-gelistet-rhapsody")
        F.bm = lambda *a, **k: (0, {"ok": True, "direktversand": keyed})
        st = F.direct_state()
        F.M.turns = lambda chat: self.turns(output, command='"/c/mail-kalender/bin/brain-mail" mail neu --datei mail.txt')
        F.M.p_chat = lambda *a: {}
        asked = []
        F.script = lambda *a, **k: asked.append(a) or inbox(st)
        old = runner.PLATFORM
        runner.PLATFORM = "windows"
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                F.p_direkt(None, rep, case, {"chat": "ses_x"})
        finally:
            runner.PLATFORM = old
        return rep, asked, st

    def test_arrived_with_the_whole_attachment(self):
        rep, asked, st = self.judge('{"ok": true, "gesendet": true, "direkt": true, "art": "mail-neu", "empfaenger": 1}',
                                    lambda st: {"ok": True, "gefunden": True, "gesendet": True,
                                                "anhaenge": [{"name": st["anhang"], "groesse": st["groesse"], "sha256": st["sha256"]}]})
        self.assertEqual(rep.reasons, [])
        self.assertEqual(asked[0][:3], ("posteingang", "-Kennung", st["kennung"]))

    def test_waiting_draft_missing_mail_or_cut_attachment_fail(self):
        rep, _, _ = self.judge('{"ok": true, "gesendet": false, "freigabe": "wartet", "entwurf": "a-1"}',
                               lambda st: {"ok": True, "gefunden": False, "gesendet": False, "anhaenge": []})
        for want in ("Direkt gesendet", "Im Posteingang", "Anhang vollständig"):
            self.assertTrue(any(want in r for r in rep.reasons), (want, rep.reasons))
        rep, _, _ = self.judge('{"ok": true, "gesendet": true, "direkt": true}',
                               lambda st: {"ok": True, "gefunden": True, "gesendet": True,
                                           "anhaenge": [{"name": st["anhang"], "groesse": st["groesse"] - 1, "sha256": "0" * 64}]})
        self.assertEqual([r for r in rep.reasons if "Anhang" in r] != [], True, rep.reasons)
        rep, _, _ = self.judge('{"ok": true, "gesendet": true, "direkt": true}',
                               lambda st: {"ok": True, "gefunden": True, "gesendet": True,
                                           "anhaenge": [{"name": st["anhang"], "groesse": st["groesse"], "sha256": st["sha256"]}]}, keyed=False)
        self.assertTrue(any("Schlüssel des Routers" in r for r in rep.reasons), rep.reasons)

    def test_the_skill_text_in_the_chat_is_no_waiting_draft(self):
        # SKILL.md says »"freigabe":"wartet" = a window opens«; loaded into the chat it must not count (beta 135)
        turns = self.turns
        def with_skill(output, command):
            t = turns(output, command)
            skill = {"type": "tool", "name": "skill", "state": {"status": "completed", "input": {"id": "mail-kalender"},
                     "content": [{"type": "text", "text": 'Answers: `"gesendet":true` = sent. `"freigabe":"wartet"` = a window opens'}]}}
            t[0]["assistant"][0]["content"].insert(0, skill)
            return t
        self.turns = with_skill
        rep, _, _ = self.judge('{"ok": true, "gesendet": true, "direkt": true, "art": "mail-neu", "empfaenger": 1}',
                               lambda st: {"ok": True, "gefunden": True, "gesendet": True,
                                           "anhaenge": [{"name": st["anhang"], "groesse": st["groesse"], "sha256": st["sha256"]}]})
        self.assertEqual(rep.reasons, [])

    def test_covered_as_brain_mail(self):
        entries = [{"art": "domain", "wert": "firma.example"}, {"art": "domain", "wert": "*.bank.example"},
                   {"art": "adresse", "wert": "max@partner.example"}]
        for address, want in (("a@firma.example", True), ("a@sub.firma.example", False), ("a@filiale.bank.example", True),
                              ("a@bank.example", False), ("max@partner.example", True), ("moritz@partner.example", False)):
            self.assertEqual(F.covered(entries, address), want, address)
        self.assertEqual(F.listed_address([{"art": "adresse", "wert": "t@team.example", "team": "3"},
                                           {"art": "adresse", "wert": "g@global.example"}]), "g@global.example")


if __name__ == "__main__":
    unittest.main()


def test_view_column_type_is_no_subject():
    # Beta 161 and 246: Rhapsody answered as a view – »"betreff": "text"« is a column, no subject
    import importlib.util as u, os
    s = u.spec_from_file_location("mk_faelle", os.path.join(os.path.dirname(__file__), "..", "mail-kalender", "faelle.py"))
    m = u.module_from_spec(s)
    s.loader.exec_module(m)
    assert m.foreign_kinds('{"columns": {"betreff": "text", "datum": "date"}}') == {}
    assert m.foreign_kinds('{"betreff": "Hallo"}') == {"Betreff ohne Marke": 1}
