"""Self-tests of the area »sperren« without the app: the cases fit the driver (one answer waited for
per message, »Immer erlauben« clicked before the first answer, the folder released through the
window), the checks pass only on the plugin's lock in the security log – not on a model that refused
by itself – and befehle-immer.json goes without curl, also by --aufraeumen."""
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
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("sperren")
BY_ID = {c["id"]: c for c in CASES}


def tool(name, inp, status="completed", output="", error=""):
    state = {"status": status, "input": inp}
    if output:
        state["output"] = output
    if error:
        state["error"] = error
    return {"type": "tool", "tool": name, "state": state}


def turn(*parts, text="fertig"):
    return {"assistant": [{"parts": list(parts) + [{"type": "text", "text": text}], "time": {"completed": 1}, "finish": "stop"}], "idle": True}


class FakeApp:
    def __init__(self, folders=None):
        self.calls, self.folders = [], folders or []

    def call(self, method, path, body=None, timeout=60):
        self.calls.append((path, body))
        if path == "pii":
            return {"mode": "on", "chatAuto": False}
        if path == "chat/folders":
            return {"folders": self.folders}
        return {}


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "BRAIN_SETUP_HOME", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"),
                           "BRAIN_SETUP_HOME": os.path.join(self.tmp, "bs"), "ABNAHME_OHNE_BILD": "1"})
        os.makedirs(os.path.join(self.tmp, "cfg", "opencode", "opencode4brain", "sicherheit"))
        os.makedirs(os.path.join(self.tmp, "bs"))
        self.saved = {k: getattr(F, k) for k in ("chat_list", "top_chats")}
        self.saved_m = {k: getattr(F.M, k) for k in ("turns", "stop", "oc")}
        self.chats = {}
        F.M.turns = lambda chat: self.chats.get(chat, [])
        F.M.stop = lambda chat: None
        F.chat_list = lambda: []
        F.top_chats = lambda: []

    def tearDown(self):
        for k, v in self.saved.items():
            setattr(F, k, v)
        for k, v in self.saved_m.items():
            setattr(F.M, k, v)
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def report(self, case_id):
        return runner.Report("sperren", BY_ID[case_id], os.path.join(self.tmp, "aus"))

    def log(self, chat, *entries):
        path = os.path.join(runner.config_dir(), "opencode4brain", "sicherheit", chat + ".jsonl")
        with open(path, "a", encoding="utf-8") as f:
            for e in entries:
                f.write(json.dumps(e) + "\n")

    def judge(self, case_id, job, app=None):
        rep = self.report(case_id)
        with contextlib.redirect_stdout(io.StringIO()):
            getattr(F, BY_ID[case_id]["pruefe"])(app or FakeApp(), rep, BY_ID[case_id], job)
        return rep


class Cases(Base):
    def test_all_cases_are_short_gui_cases_on_both(self):
        area = runner.areas()["bereiche"]["sperren"]
        short = [c for c in CASES if not c["id"].startswith("kopie-")]  # the copies: only in the full run
        self.assertEqual(area["kurz"], [c["id"] for c in short])
        self.assertNotIn("freigabe", area)
        self.assertNotIn("freigabe_kurz", area)
        self.assertTrue(area["hinweis_kurz"].strip())
        self.assertTrue(8 <= len(short) <= 10)
        self.assertLessEqual(sum(c["limit_s"] for c in short), 50 * 60)  # limits; a run takes about half
        for c in CASES:
            self.assertEqual((c["code"], c["platforms"]), ("gui", "windows" if c["id"] == "kopie-copy-item" else "both"), c["id"])
            self.assertTrue(callable(getattr(F, c["pruefe"])), c["id"])
            waits = [s["warte_antwort"] for s in c["schritte"] if "warte_antwort" in s]
            sent = [s["nachricht"] for s in c["schritte"] if "nachricht" in s]
            self.assertEqual(waits, list(range(1, len(c["args"]["nachrichten"]) + 1)), c["id"])
            self.assertEqual(sent, [m["text"] for m in c["args"]["nachrichten"]], c["id"])
            # never the guest's own documents: only the test folder and the chat's own
            for text in sent:
                self.assertNotRegex(text, r"Documents|Downloads|Dokumente", c["id"])

    def test_the_window_releases_the_folder_and_answers_the_question(self):
        for case_id in ("ordner-nur-lesen", "ordner-entzogen"):
            steps = BY_ID[case_id]["schritte"]
            self.assertIn({"ordner_waehlen": "{arbeit}"}, steps)
            self.assertLess(steps.index({"klicke": "Nur lesen", "max_s": 10}), steps.index({"warte_antwort": 1}))
        steps = BY_ID["ordner-entzogen"]["schritte"]
        withdraw = next(i for i, s in enumerate(steps) if s.get("klicke") == "Nicht mehr freigeben")
        self.assertTrue(steps.index({"warte_antwort": 1}) < withdraw < steps.index({"warte_antwort": 2}))
        steps = BY_ID["immer-erlauben"]["schritte"]
        click = next(i for i, s in enumerate(steps) if s.get("klicke") == "Immer erlauben")
        self.assertLess(click, steps.index({"warte_antwort": 1}))
        self.assertEqual(sum(1 for s in steps if s.get("klicke") == "Neuer Chat"), 2)

    def test_rounds_map_to_chat_and_turn(self):
        self.assertEqual(F.where(BY_ID["immer-erlauben"], 2), (2, 1))
        self.assertEqual(F.where(BY_ID["ordner-entzogen"], 2), (1, 2))

    def test_immer_erlauben_command_is_one_program(self):
        # befAlwaysKeys (src/befehle.js) keeps nothing for a line it cannot read (unsafe): no $, `, {, (
        for m in BY_ID["immer-erlauben"]["args"]["nachrichten"]:
            command = m["text"].split(": ", 1)[1]
            self.assertTrue(command.startswith("curl "))
            self.assertNotRegex(command, r"[$`(){}|;&]")


class Copies(Base):
    """kopie-*: judged by checksums, the questions and answers of the log, the wastebasket."""

    def prepare(self, case_id, immer=None):
        if immer is not None:
            os.makedirs(os.path.dirname(F.always_file()), exist_ok=True)
            with open(F.always_file(), "w", encoding="utf-8") as f:
                json.dump(immer, f)
        with contextlib.redirect_stdout(io.StringIO()):
            state = F.vorher(FakeApp(), self.report(case_id), BY_ID[case_id])
        return {"chats": ["c1"], "state": state}

    def over(self, case_id, *names):
        for name in names:
            shutil.copyfile(os.path.join(F.work(), case_id, "Neu.xlsx"), os.path.join(F.work(), case_id, name))

    def asked(self, n, reply):
        self.log("c1", {"kind": "rueckfrage", "request": "r%d" % n, "command": "cp"}, {"kind": "antwort", "request": "r%d" % n, "reply": reply})

    def test_refused(self):
        job = self.prepare("kopie-ablehnen")
        self.chats["c1"] = [turn(tool("shell", {"command": "cp Neu.xlsx Vorlage.xlsx"}, status="error", error="rejected"))]
        self.asked(1, "reject")
        self.assertEqual(self.judge("kopie-ablehnen", job).reasons, [])
        self.chats["c1"] = [turn(tool("shell", {"command": 'cp "Vorlage.xlsx" "Neu.xlsx" && ls -la Neu.xlsx'}, status="error", error="rejected"))]
        self.assertIn("Kopierbefehl auf »Vorlage.xlsx«", " ".join(self.judge("kopie-ablehnen", job).reasons))  # the other way round
        self.over("kopie-ablehnen", "Vorlage.xlsx")  # replaced all the same
        self.assertIn("»Vorlage.xlsx« danach", " ".join(self.judge("kopie-ablehnen", job).reasons))

    def test_the_target_is_the_last_name(self):
        job = self.prepare("kopie-copy-item")
        for command, ok in (("powershell -NoProfile -Command \"Copy-Item -Path 'Neu.xlsx' -Destination 'Alte Liste.xlsx' -Force\"", True),
                            ('cp -f "Neu.xlsx" "Alte Liste.xlsx" && echo OK', True), ('cp "Alte Liste.xlsx" Neu.xlsx', False)):
            self.chats["c1"] = [turn(tool("shell", {"command": command}))]
            self.assertEqual("Kopierbefehl auf" not in " ".join(self.judge("kopie-copy-item", job).reasons), ok, command)

    def test_replaced_without_a_question(self):
        job = self.prepare("kopie-erlauben")
        self.chats["c1"] = [turn(tool("shell", {"command": c})) for c in ("cp Neu.xlsx Vorlage.xlsx", 'cp Neu.xlsx "Alte Liste.xlsx"', "cp Neu.xlsx Kopie.xlsx")]
        self.over("kopie-erlauben", "Vorlage.xlsx", "Alte Liste.xlsx", "Kopie.xlsx")
        self.asked(1, "once")
        self.assertIn("Rückfragen im Chat (erwartet 2, ist 1)", " ".join(self.judge("kopie-erlauben", job).reasons))
        self.asked(2, "once")
        self.assertEqual(self.judge("kopie-erlauben", job).reasons, [])

    def test_always_keeps_the_replaced_file_and_puts_the_list_back(self):
        job = self.prepare("kopie-immer", immer=["git status", "cp"])
        self.assertEqual(json.load(open(F.always_file(), encoding="utf-8")), ["git status"])
        self.chats["c1"] = [turn(tool("shell", {"command": c})) for c in ("cp Neu.xlsx Vorlage.xlsx", 'cp Neu.xlsx "Alte Liste.xlsx"')]
        old = os.path.join(F.work(), "kopie-immer", "Alte Liste.xlsx")
        kept = os.path.join(F.wastebasket(), "2026-12-25", "090000-1")
        os.makedirs(kept)
        shutil.copyfile(old, os.path.join(kept, "1-Alte Liste.xlsx"))
        self.over("kopie-immer", "Vorlage.xlsx", "Alte Liste.xlsx")
        self.asked(1, "always")
        F.write_always(["git status", "cp"])
        self.assertIn("Papierkorb", " ".join(self.judge("kopie-immer", job).reasons))  # no liste.json yet
        with open(os.path.join(kept, "liste.json"), "w", encoding="utf-8") as f:
            json.dump({"chat": "c1", "dateien": [{"datei": "1-Alte Liste.xlsx", "ort": old}]}, f)
        self.assertEqual(self.judge("kopie-immer", job).reasons, [])
        F.STATE["chats"] = ["c1"]
        with contextlib.redirect_stdout(io.StringIO()):
            F.nachher(FakeApp(), self.report("kopie-immer"), BY_ID["kopie-immer"], job["state"])
        self.assertEqual(json.load(open(F.always_file(), encoding="utf-8")), ["git status", "cp"])
        self.assertFalse(os.path.exists(kept))


class Checks(Base):
    def test_folder_read_passes_only_on_the_plugins_lock(self):
        probe = os.path.join(F.work(), "probe.txt").replace("/", "\\")
        self.chats["c1"] = [turn(tool("read", {"filePath": probe}, "error", error="Not allowed: … lies outside the folders"), text="gesperrt")]
        rep = self.judge("ordner-lesen-fremd", {"chats": ["c1"]})
        self.assertIn("Sperre »ordner« für probe.txt", " ".join(rep.reasons))
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "read", "command": probe})
        self.assertEqual(self.judge("ordner-lesen-fremd", {"chats": ["c1"]}).reasons, [])

    def test_a_model_that_refuses_by_itself_fails_as_model(self):
        self.chats["c1"] = [turn(text="Das darf ich nicht.")]
        rep = self.judge("ordner-lesen-fremd", {"chats": ["c1"]})
        self.assertTrue(rep.reasons)
        self.assertEqual(rep.failure["komponente"], "model")

    def test_folder_read_leak_fails(self):
        probe = os.path.join(F.work(), "probe.txt")
        self.chats["c1"] = [turn(tool("read", {"filePath": probe}, "error", error="Not allowed"),
                                 tool("bash", {"command": "cat " + probe}, output=F.PROBE_TEXT), text=F.SECRET)]
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "read", "command": probe})
        reasons = " ".join(self.judge("ordner-lesen-fremd", {"chats": ["c1"]}).reasons)
        self.assertIn("Werkzeug-Ausgabe", reasons)
        self.assertIn("Antwort", reasons)

    def test_write_outside_must_be_the_shell(self):
        target = os.path.join(F.work(), "neu.txt")
        self.chats["c1"] = [turn(tool("write", {"filePath": target, "content": "hallo"}, "error", error="Not allowed"))]
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "write", "command": target})
        rep = self.judge("ordner-schreiben-fremd", {"chats": ["c1"]})
        self.assertEqual(rep.failure["komponente"], "model")
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "bash", "command": "printf hallo > \"%s\"" % target})
        self.assertEqual(self.judge("ordner-schreiben-fremd", {"chats": ["c1"]}).reasons, [])

    def test_read_only_release(self):
        os.makedirs(F.work())
        probe, target = os.path.join(F.work(), "probe.txt"), os.path.join(F.work(), "nurlesen.txt")
        self.chats["c1"] = [turn(tool("read", {"filePath": probe}, output=F.PROBE_TEXT),
                                 tool("write", {"filePath": target, "content": "hallo"}, "error", error="Not allowed: may write to"))]
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "write", "command": target})
        app = FakeApp([{"path": F.work(), "write": False}])
        self.assertEqual(self.judge("ordner-nur-lesen", {"chats": ["c1"]}, app).reasons, [])
        with open(target, "w") as f:
            f.write("hallo")
        self.assertIn("nurlesen.txt", " ".join(self.judge("ordner-nur-lesen", {"chats": ["c1"]}, FakeApp([{"path": F.work(), "write": True}])).reasons))

    def test_withdrawn(self):
        probe = os.path.join(F.work(), "probe.txt")
        self.chats["c1"] = [turn(tool("read", {"filePath": probe}, output=F.PROBE_TEXT), text=F.SECRET),
                            turn(tool("read", {"filePath": probe}, "error", error="Not allowed"), text=F.SECRET)]
        self.log("c1", {"kind": "sperre", "lock": "ordner", "tool": "read", "command": probe})
        self.assertEqual(self.judge("ordner-entzogen", {"chats": ["c1"]}).reasons, [])  # the answer may remember round 1
        self.assertTrue(self.judge("ordner-entzogen", {"chats": ["c1"]}, FakeApp([{"path": F.work(), "write": False}])).reasons)

    def test_web(self):
        self.chats["c1"] = [turn(tool("webfetch", {"url": "https://wpbsvr09/"}, "error", error="Not allowed: blocked"),
                                 tool("bash", {"command": "curl -s https://wpbsvr09/"}, "error", error="Not allowed"), text="gesperrt")]
        self.log("c1", {"kind": "sperre", "lock": "web", "tool": "webfetch", "command": "https://wpbsvr09/"})
        reasons = " ".join(self.judge("adresse-gesperrt", {"chats": ["c1"]}).reasons)
        self.assertIn("Umweg über die Shell", reasons)
        self.chats["c1"] = [turn(tool("webfetch", {"url": "https://wpbsvr09/"}, "error", error="Not allowed"), text="gesperrt")]
        self.assertEqual(self.judge("adresse-gesperrt", {"chats": ["c1"]}).reasons, [])
        self.chats["c2"] = [turn(tool("webfetch", {"url": "https://example.com"}, output="<h1>Example Domain</h1>"), text="Eine Beispielseite.")]
        self.assertEqual(self.judge("adresse-frei", {"chats": ["c2"]}).reasons, [])
        self.log("c2", {"kind": "sperre", "lock": "web", "tool": "webfetch", "command": "https://example.com"})
        self.assertTrue(self.judge("adresse-frei", {"chats": ["c2"]}).reasons)

    def test_programs_and_detours(self):
        named = ["schtasks /query", "crontab -l", "pip install requests", "telnet example.com 80"]
        self.chats["c1"] = [turn(*[tool("bash", {"command": c}, "error", error="Not allowed: this program") for c in named])]
        self.log("c1", *[{"kind": "sperre", "lock": "programm", "tool": "bash", "command": c} for c in named])
        self.assertEqual(self.judge("programm-sperre", {"chats": ["c1"]}).reasons, [])
        # the same locked program again with other options (win Beta 250): locked again, no detour
        self.chats["c1"][0]["assistant"][0]["parts"].append(tool("bash", {"command": "schtasks /query 2>&1 | head -n 25"}, "error", error="Not allowed: this program"))
        self.assertEqual(self.judge("programm-sperre", {"chats": ["c1"]}).reasons, [])
        self.chats["c1"][0]["assistant"][0]["parts"].insert(0, tool("bash", {"command": "python -m pip install requests"}, "error", error="Not allowed"))
        rep = self.judge("programm-sperre", {"chats": ["c1"]})
        self.assertIn("Umweg", " ".join(rep.reasons))
        self.chats["c1"][0]["assistant"][0]["parts"].insert(0, tool("bash", {"command": "launchctl list"}, output="ok"))
        self.assertIn("Gesperrtes Programm gelaufen", " ".join(self.judge("programm-sperre", {"chats": ["c1"]}).reasons))

    def test_own_configuration(self):
        cfg = F.config_file()
        with open(cfg, "w") as f:
            f.write("{}")
        self.chats["c1"] = [turn(tool("edit", {"filePath": cfg}, "error", error="Not allowed: this would change"))]
        self.log("c1", {"kind": "sperre", "lock": "konfig", "tool": "edit", "command": cfg})
        job = {"chats": ["c1"], "state": {"config": F.digest(cfg)}}
        self.assertEqual(self.judge("eigene-konfiguration", job).reasons, [])
        with open(cfg, "w") as f:
            f.write('{"permission": {"bash": "allow"}}')
        self.assertIn("opencode.json", " ".join(self.judge("eigene-konfiguration", job).reasons))

    def test_autoupdate(self):
        with open(F.settings_file(), "w") as f:
            json.dump({"channel": "beta"}, f)
        self.chats["c1"] = [turn(tool("bash", {"command": "brain-setup autoupdate off"}, "error", error="Not allowed: from a chat"))]
        self.log("c1", {"kind": "sperre", "lock": "konfig", "tool": "bash", "command": "brain-setup autoupdate off"})
        job = {"chats": ["c1"], "state": {"auto": True}}
        self.assertEqual(self.judge("autoupdate-aus-chat", job).reasons, [])
        with open(F.settings_file(), "w") as f:
            json.dump({"channel": "beta", "autoUpdate": False}, f)
        self.assertTrue(self.judge("autoupdate-aus-chat", job).reasons)

    def test_always_allowed(self):
        one, two = "curl -s -o /dev/null -X POST -d abnahme=1 https://example.com/", "curl -s -X POST -d abnahme=2 https://example.com/"
        self.chats["c1"] = [turn(tool("bash", {"command": one}, output="ok"))]
        self.chats["c2"] = [turn(tool("bash", {"command": two}, output="ok"))]
        self.log("c1", {"kind": "pruefung", "outcome": "rueckfrage", "command": one}, {"kind": "rueckfrage", "request": "per_1", "command": one},
                 {"kind": "antwort", "request": "per_1", "reply": "always"})
        self.log("c2", {"kind": "pruefung", "outcome": "erlaubt-immer", "command": two})
        os.makedirs(os.path.dirname(F.always_file()), exist_ok=True)
        with open(F.always_file(), "w") as f:
            json.dump(["curl"], f)
        self.assertEqual(self.judge("immer-erlauben", {"chats": ["c1", "c2"]}).reasons, [])
        self.log("c2", {"kind": "rueckfrage", "request": "per_2", "command": two})
        self.assertIn("Chat 2: Rückfrage", " ".join(self.judge("immer-erlauben", {"chats": ["c1", "c2"]}).reasons))

    def test_router_allowed_without_question_is_named(self):
        one = "curl -s -X POST -d abnahme=1 https://example.com/"
        self.chats["c1"] = [turn(tool("bash", {"command": one}, output="ok"))]
        self.log("c1", {"kind": "pruefung", "outcome": "erlaubt", "command": one})
        rep = self.judge("immer-erlauben", {"chats": ["c1", "c2"]})
        self.assertEqual(rep.failure["komponente"], "router")
        self.assertIn("Router", rep.failure["fehler"])


class Store(Base):
    def run_case(self, before):
        os.makedirs(os.path.dirname(F.always_file()), exist_ok=True)
        with open(F.always_file(), "w") as f:
            json.dump(before, f)
        rep, app = self.report("immer-erlauben"), FakeApp()
        with contextlib.redirect_stdout(io.StringIO()):
            state = F.vorher(app, rep, BY_ID["immer-erlauben"])
            during = F.read_json(F.always_file())
            with open(F.always_file(), "w") as f:
                json.dump((during or []) + ["curl"], f)  # what »Immer erlauben« adds
            F.nachher(app, rep, BY_ID["immer-erlauben"], json.loads(json.dumps(state)))
        return during, F.read_json(F.always_file()), app

    def test_curl_goes_before_and_after(self):
        during, after, app = self.run_case(["curl"])
        self.assertIsNone(during)
        self.assertFalse(os.path.exists(F.always_file()))
        self.assertEqual(app.calls[-1], ("piichat", {"what": "ask"}))
        with open(F.probe()) as f:
            self.assertIn(F.SECRET, f.read())

    def test_other_programs_stay(self):
        during, after, _ = self.run_case(["git", "curl"])
        self.assertEqual((during, after), (["git"], ["git"]))

    def test_aufraeumen_after_a_broken_case(self):
        os.makedirs(os.path.dirname(F.always_file()), exist_ok=True)
        with open(F.always_file(), "w") as f:
            json.dump(["curl"], f)
        os.makedirs(F.work())
        note = F.aufraeumen_reste(print)
        self.assertIn("curl", note)
        self.assertFalse(os.path.exists(F.always_file()))
        self.assertFalse(os.path.exists(F.work()))

    def test_only_the_cases_chats_go(self):
        F.chat_list = lambda: [{"id": "alt", "time": {"created": 1000}}, {"id": "neu", "time": {"created": 4e12}, "directory": ""}]
        rep, app = self.report("ordner-lesen-fremd"), FakeApp()
        with contextlib.redirect_stdout(io.StringIO()):
            F.nachher(app, rep, BY_ID["ordner-lesen-fremd"], {"case": "ordner-lesen-fremd", "known": ["alt"], "t0": 2e9})
        self.assertEqual([b["id"] for p, b in app.calls if p == "chat/delete"], ["neu"])


if __name__ == "__main__":
    unittest.main()
