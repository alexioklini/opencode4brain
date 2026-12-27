"""Self-tests of --aufraeumen against a stand-in app, PII service and opencode service (made-up data).

    python3 -m unittest discover -s abnahme/test
"""
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
from contextlib import redirect_stdout

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
import aufraeumen  # noqa: E402
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

PII_URL, OC_URL = "http://pii.test", "http://127.0.0.1:4096"
USER_KEY, OC_PASSWORD = "nk_geheimer-nutzerschluessel-1", "oc-passwort-geheim-2"


class World:
    """The state of a made-up VM: what the app, the PII service and opencode hold."""

    def __init__(self, name="abnahme-mac", router_name=None):
        self.name, self.router_name = name, router_name or name
        self.jobs = [{"id": "20261208-101010-aaaaaa", "kind": "text", "state": "done", "title": "Kontoauszug"},
                     {"id": "20261208-101011-bbbbbb", "kind": "dokument", "state": "running", "title": "Vertrag"}]
        self.wikis = [{"name": "testakten", "managed": False, "path": "/nirgends/testakten"},
                      {"name": "it-handbuch", "managed": True, "path": "/zentral/it"}]
        self.local = {"agents": [{"id": "a1", "draft": {"name": "Prüfer", "output": {"type": "text"}}},
                                 {"id": "b1", "draft": {"name": "Übersicht"}, "live": {"name": "Übersicht", "output": {"type": "board"}}}],
                      "executions": [{"id": "x1", "agent": "local:a1"}, {"id": "x2", "agent": "kyc"}]}
        self.router_agents = [{"key": "kyc", "name": "KYC", "scope": "global", "output": {"type": "text"}}]
        self.automations = [{"id": "au1", "name": "Täglich", "managed": False},
                            {"id": "au2", "name": "IT-Bericht", "managed": True}]
        self.submissions = [{"id": 7, "name": "Prüfer", "state": "open"}, {"id": 6, "name": "Alt", "state": "approved"}]
        self.sessions = {"ses_1": {"id": "ses_1", "title": "Chat eins"}, "ses_2": {"id": "ses_2", "title": "Chat zwei"}}
        self.pii_sessions = ["ses_1", "uebersetzung-20261208-101010-aaaaaa"]
        self.reviews = [{"id": "rv1", "session_id": "ses_1"}]
        self.decisions = [{"entity_type": "PERSON", "level": "user", "text": "Erika Musterfrau"}]
        self.rules = [{"id": 3, "own": True}, {"id": 4, "own": False}]
        self.app_calls, self.deleted = [], []
        self.stuck = set()  # what refuses to go (a delete that answers ok but keeps it)

    # -- the app
    def call(self, method, path, body=None, timeout=60):
        self.app_calls.append((method, path))
        if method == "GET":
            return {"uebersetzungen": lambda: {"jobs": [dict(j) for j in self.jobs]},
                    "wissen": lambda: {"wikis": list(self.wikis)},
                    "local": lambda: {"agents": list(self.local["agents"]), "executions": list(self.local["executions"])},
                    "agents": lambda: {"agents": self.router_agents + [{"key": "local:" + a["id"], "scope": "local"} for a in self.local["agents"]]},
                    "automations": lambda: {"automations": list(self.automations)}}[path]()
        if path == "router":
            r = body["router"]
            if r["path"] == "/me":
                return {"user": {"id": 9, "name": self.router_name}}
            if r["path"] == "/submissions/mine":
                return {"submissions": list(self.submissions)}
            if r["path"] == "/shares":
                return {"incoming": [{"from_name": "Kollege", "name": "Geteilt"}], "sent": []}
            sid = int(r["path"].split("/")[2])
            for s in self.submissions:
                if s["id"] == sid:
                    s["state"] = "withdrawn"
            return {}
        self.deleted.append(path)
        if path == "uebersetzungen/cancel":
            for j in self.jobs:
                if j["id"] == body["ue"]["id"]:
                    j["state"] = "cancelled"
        elif path == "uebersetzungen/delete":
            self.jobs = [j for j in self.jobs if j["id"] != body["ue"]["id"]]
        elif path == "wissen/remove":
            self.wikis = [w for w in self.wikis if w["name"] != body["wissen"]["name"]]
        elif path == "local/delete":
            self.local["agents"] = [a for a in self.local["agents"] if a["id"] != body["id"]]
            self.local["executions"] = [x for x in self.local["executions"] if x["agent"] != "local:" + body["id"]]
        elif path == "exec/delete":
            self.local["executions"] = [x for x in self.local["executions"] if x["id"] != body["id"]]
        elif path == "automations/delete":
            if body["id"] not in self.stuck:
                self.automations = [x for x in self.automations if x["id"] != body["id"]]
        return {"ok": True}

    # -- PII service and opencode service
    def http(self, method, url, headers=None, body=None, timeout=30):
        if url.startswith(PII_URL):
            assert headers["Authorization"] == "Bearer " + USER_KEY
            path = url[len(PII_URL):]
            if path == "/v1/me":
                if self.name is None:
                    raise aufraeumen.Unreachable("Verbindung abgelehnt")
                return 200, {"admin": False, "user": {"id": 9, "name": self.name}}
            if method == "GET" and path == "/v1/review/pending":
                return 200, {"reviews": list(self.reviews)}
            if path.startswith("/v1/review/"):
                self.reviews = [r for r in self.reviews if r["id"] != path.split("/")[3]]
                return 200, {"status": "resolved"}
            if method == "GET" and path == "/v1/sessions":
                return 200, {"sessions": [{"session_id": s} for s in self.pii_sessions]}
            if method == "DELETE" and path.startswith("/v1/sessions/"):
                sid = path.rsplit("/", 1)[1]
                self.pii_sessions = [s for s in self.pii_sessions if s != sid]
                return 200, {"status": "deleted"}
            if path == "/v1/decisions/reset-matching":
                n, self.decisions = len(self.decisions), []
                return 200, {"reset": n, "kept": 0}
            if path.startswith("/v1/decisions?"):
                mine = [] if "level=team" in path else self.decisions
                return 200, {"decisions": mine, "total": len(mine) if "level=team" not in path else 2}
            if method == "GET" and path == "/v1/column-rules":
                return 200, {"rules": list(self.rules)}
            if method == "DELETE" and path.startswith("/v1/column-rules/"):
                self.rules = [r for r in self.rules if str(r["id"]) != path.rsplit("/", 1)[1]]
                return 200, {"status": "deleted"}
            raise AssertionError("PII " + method + " " + path)
        assert url.startswith(OC_URL) and headers["Authorization"].startswith("Basic ")
        path = url[len(OC_URL):]
        if method == "GET":
            return 200, {"data": [] if "archived=true" in path else list(self.sessions.values())}
        if path.rsplit("/", 1)[1] not in self.stuck:
            self.sessions.pop(path.rsplit("/", 1)[1], None)
        return 200, {"data": True}


class Cleanup(unittest.TestCase):
    def setUp(self):
        self.out = tempfile.mkdtemp()
        self.guest = os.path.join(self.out, "gast")
        os.makedirs(self.guest)
        self.old = {k: os.environ.get(k) for k in ("ABNAHME_ORDNER_LISTE", "XDG_STATE_HOME")}
        os.environ["ABNAHME_ORDNER_LISTE"] = os.path.join(self.out, "ordner.json")
        os.environ["XDG_STATE_HOME"] = os.path.join(self.out, "state")

    def tearDown(self):
        for k, v in self.old.items():
            os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v)
        shutil.rmtree(self.out, ignore_errors=True)

    def opencode_started(self, run):
        folder = os.path.join(self.out, "state", "opencode")
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, "service.json"), "w") as f:
            json.dump({"url": OC_URL, "id": run}, f)

    def run_with(self, world, platform="mac", config=None):
        dev = aufraeumen.Device(http=world.http, pii_url=PII_URL, pii_key=USER_KEY, oc_url=OC_URL, oc_password=OC_PASSWORD)
        lines = []
        c = aufraeumen.Cleanup(lambda: world, dev, self.out, platform=platform, sleep=lambda s: None,
                               guest=self.guest, say=lines.append, config=config or os.path.join(self.out, "config"),
                               chats_home=os.path.join(self.out, "Chats"))
        code = c.run()
        with open(os.path.join(self.out, "aufraeumen", "bericht.txt"), encoding="utf-8") as f:
            report = f.read()
        return code, lines, report

    def test_wrong_user_deletes_nothing(self):
        for name, platform in (("alexander", "mac"), ("abnahme-win", "mac"), ("abnahme-mac", "windows")):
            world = World(name=name)
            code, lines, report = self.run_with(world, platform)
            self.assertEqual(code, 3, name)
            self.assertEqual(lines[-1], "AUFRÄUMEN: FEHLER – falscher Nutzer: %s" % name)
            self.assertEqual(world.app_calls, [], "the app is not even asked")
            self.assertEqual(len(world.sessions), 2)
            self.assertEqual(len(world.decisions), 1)
            self.assertIn("falscher Nutzer: " + name, report)

    def test_no_identity_deletes_nothing(self):
        world = World(name=None)
        code, lines, _ = self.run_with(world)
        self.assertEqual(code, 3)
        self.assertIn("/v1/me", lines[-1])
        self.assertEqual(world.app_calls, [])

    def test_router_names_another_user(self):
        world = World(router_name="jemand-anderes")
        code, lines, _ = self.run_with(world)
        self.assertEqual(code, 3)
        self.assertIn("falscher Nutzer: jemand-anderes", lines[-1])
        self.assertEqual(world.deleted, [])
        self.assertEqual(len(world.sessions), 2)

    def test_everything_goes(self):
        world = World()
        result = os.path.join(self.guest, "vertrag-en.docx")
        with open(result, "w") as f:
            f.write("x")
        world.jobs[1]["output"] = result
        with redirect_stdout(io.StringIO()):
            code, lines, report = self.run_with(world)
        self.assertEqual(code, 0, "\n".join(lines))
        self.assertEqual(lines[-1], "AUFRÄUMEN: ok")
        for want in ("Chats: 2 gelöscht, 0 übrig", "Übersetzungen: 2 gelöscht, 0 übrig", "Agenten: 1 gelöscht, 0 übrig",
                     "KI-Applikationen: 1 gelöscht, 0 übrig", "Automationen: 1 gelöscht, 0 übrig", "Wissen: 1 gelöscht, 0 übrig",
                     "Einreichungen: 1 gelöscht, 0 übrig", "PII-Chats: 2 gelöscht, 0 übrig", "PII-Entscheidungen: 1 gelöscht, 0 übrig",
                     "PII-Spaltenregeln: 1 gelöscht, 0 übrig", "PII-Prüfungen: 1 gelöscht, 0 übrig"):
            self.assertTrue(any(l.startswith(want) for l in lines), want + "\n" + "\n".join(lines))
        self.assertFalse(os.path.exists(result))
        # what is not this user's stays and is named
        self.assertEqual([w["name"] for w in world.wikis], ["it-handbuch"])
        self.assertEqual([x["id"] for x in world.automations], ["au2"])
        self.assertEqual([r["id"] for r in world.rules], [4])
        self.assertIn("IT-Bericht", report)
        self.assertIn("2 von Teams oder für alle", report)
        self.assertIn("uebersetzungen/cancel", world.deleted)
        # never a key, a password or a PII value
        for secret in (USER_KEY, OC_PASSWORD, "Erika Musterfrau"):
            self.assertNotIn(secret, report)
            self.assertNotIn(secret, "\n".join(lines))

    def test_chat_folders_go_once_no_chat_is_left(self):
        home = os.path.join(self.out, "Chats")
        for name in ("2026-12-25 10.06.20", "2026-12-25 10.06.20 (2)", "Eigenes"):
            os.makedirs(os.path.join(home, name, ".opencode"))
        with open(os.path.join(home, "2026-12-25 10.06.20", "bericht.md"), "w") as f:
            f.write("x")
        world = World()
        world.stuck.add("ses_1")
        self.run_with(world)
        self.assertEqual(len(os.listdir(home)), 3, "a chat is left: its folder may be one of these")
        code, lines, _ = self.run_with(World())
        self.assertEqual(code, 0, "\n".join(lines))
        self.assertEqual(os.listdir(home), ["Eigenes"])
        self.assertTrue(any(l.startswith("Chat-Ordner: 2 gelöscht, 0 übrig") for l in lines))

    def test_windows_empties_watched_folders_and_removes_them_after_the_next_start(self):
        home = os.path.join(self.out, "Chats")
        chat, work = os.path.join(home, "2026-12-25 10.06.20"), os.path.join(self.guest, "belege", "arbeit")
        for folder in (chat, work, os.path.join(home, "Eigenes")):
            os.makedirs(folder)
            with open(os.path.join(folder, "bericht.md"), "w") as f:
                f.write("x")
        self.opencode_started("lauf-1")
        win = lambda: World(name="abnahme-win")
        code, lines, _ = self.run_with(win(), platform="windows")
        self.assertEqual(code, 0, "\n".join(lines))
        self.assertEqual((os.listdir(chat), os.listdir(work)), ([], []))
        self.assertEqual(os.listdir(os.path.join(home, "Eigenes")), ["bericht.md"])
        self.assertTrue(any("1 leere warten auf den nächsten Start von opencode" in l for l in lines), "\n".join(lines))
        self.opencode_started("lauf-2")
        code, lines, _ = self.run_with(win(), platform="windows")
        self.assertEqual(code, 0, "\n".join(lines))
        self.assertTrue(any(l.startswith("Ordner früherer Läufe: 2 gelöscht") for l in lines), "\n".join(lines))
        self.assertEqual((os.listdir(home), os.listdir(self.guest)), (["Eigenes"], []))

    def test_busy_file_is_tried_again(self):
        # Windows: a file the app still holds cannot be deleted for a moment
        path = os.path.join(self.guest, "belegt.docx")
        with open(path, "w") as f:
            f.write("x")
        c = aufraeumen.Cleanup(lambda: None, None, self.out, sleep=lambda s: None, guest=self.guest, say=lambda l: None,
                               config=os.path.join(self.out, "config"))
        real, calls = os.remove, []

        def busy(p):
            calls.append(p)
            if len(calls) < 3:
                raise PermissionError(32, "being used by another process")
            real(p)
        aufraeumen.os.remove = busy
        try:
            c._remove(path)
        finally:
            aufraeumen.os.remove = real
        self.assertEqual(len(calls), 3)
        self.assertFalse(os.path.exists(path))
        # still busy after the last try: the error goes on
        with open(path, "w") as f:
            f.write("x")
        aufraeumen.os.remove = lambda p: (_ for _ in ()).throw(PermissionError(32, "busy"))
        try:
            with self.assertRaises(PermissionError):
                c._remove(path, tries=2)
        finally:
            aufraeumen.os.remove = real

    def test_something_left_fails_with_a_list(self):
        world = World()
        world.stuck.add("au1")
        code, lines, report = self.run_with(world)
        self.assertEqual(code, 1)
        self.assertTrue(lines[-1].startswith("AUFRÄUMEN: FEHLER – übrig: Automationen: Täglich"), lines[-1])
        self.assertIn("Automationen: 1 gelöscht, 1 übrig", report)
        self.assertIn("  übrig Automationen: Täglich", lines)

    def test_command_line_guard(self):
        """--aufraeumen without a reachable PII service: exit 3, nothing touched."""
        cfg = os.path.join(self.out, "cfg")
        os.makedirs(os.path.join(cfg, "opencode"))
        with open(os.path.join(cfg, "opencode", "piivault.url"), "w") as f:
            f.write("http://127.0.0.1:9")
        with open(os.path.join(cfg, "opencode", "nutzer.key"), "w") as f:
            f.write(USER_KEY)
        import subprocess
        env = dict(os.environ, XDG_CONFIG_HOME=cfg, BRAIN_SETUP_HOME=self.out, ABNAHME_GAST_ORDNER=self.guest)
        res = subprocess.run([sys.executable, os.path.join(ROOT, "abnahme.py"), "--aufraeumen", "--aus", self.out],
                             env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(res.returncode, 3, res.stdout + res.stderr)
        self.assertTrue(res.stdout.strip().splitlines()[-1].startswith("AUFRÄUMEN: FEHLER – PII-Dienst /v1/me"))
        self.assertNotIn(USER_KEY, res.stdout)


if __name__ == "__main__":
    unittest.main()


class CloseOfficeTest(unittest.TestCase):
    """beta 241, win-test: Word held the translated document, the clean-up failed (WinError 32)."""

    def test_only_on_windows_and_only_the_office_programs(self):
        calls = []

        class Done:
            def __init__(self, code):
                self.returncode = code

        def run(cmd, **kw):
            calls.append(cmd)
            return Done(0 if cmd[-1] == "WINWORD.EXE" else 128)

        old, runner.PLATFORM = runner.PLATFORM, "mac"
        try:
            self.assertEqual(runner.close_office(run), [])
            self.assertEqual(calls, [])
            runner.PLATFORM = "windows"
            sleep, runner.time.sleep = runner.time.sleep, lambda s: None
            try:
                self.assertEqual(runner.close_office(run), ["WINWORD.EXE"])
            finally:
                runner.time.sleep = sleep
        finally:
            runner.PLATFORM = old
        self.assertEqual([c[-1] for c in calls], ["WINWORD.EXE", "EXCEL.EXE", "POWERPNT.EXE"])
        self.assertTrue(all(c[:3] == ["taskkill", "/F", "/IM"] for c in calls))
