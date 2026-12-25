"""Self-tests of the area »tiefenrecherche« without the app: the cases fit the driver (the cost card
answered before the answer is waited for), the short list, the precondition reads what the plugin
installs (src/tiefe.js), and the checks judge the chat's task calls (»Budget:«, the cost line, no
expert with the chat's model), the files under .opencode/work/tiefe and the list »Unter-Agenten«."""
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

CASES, F = runner.load_area("tiefenrecherche")
BY_ID = {c["id"]: c for c in CASES}
SCRIPT = os.path.join(ROOT, "..", "skills", "tiefenrecherche", "scripts", "tiefe.py")
VIEW = '```brain-ansicht\n{"board": 1}\n```\n\nKern.\n\nQuellen\n- quartalsbericht.pdf'


def tool(name, inp, output="", status="completed", **meta):
    return {"type": "tool", "name": name, "state": {"status": status, "input": inp, "output": output, "metadata": meta}}


def task(agent, prompt, output="Bericht\n\n[Kosten des Unter-Agenten: 0,12 € · Dauer: 2 Min.]", sid="k1"):
    return tool("task", {"subagent_type": agent, "prompt": prompt, "description": "x"}, output, sessionId=sid)


def msg(*parts, text=None, final=False):
    m = {"type": "assistant", "parts": list(parts) + ([{"type": "text", "text": text}] if text else []), "time": {"completed": 1},
         "finish": "stop" if final else "tool-calls"}
    return m


def turn(*msgs):
    return {"assistant": list(msgs), "idle": True}


CARD_T = tool("question", {"questions": [{"header": "Tiefenrecherche", "question": "1. Umsatz\n2. Zinsergebnis\n\nUmfang wählen",
                                          "options": [{"label": "Kompakt: ~10 Quellen"}, {"label": "Ausführlich: ~30 Quellen"}, {"label": "Abbrechen"}]}]})
CARD_G = tool("question", {"questions": [{"header": "Expertengremium", "question": "Ausbau?",
                                          "options": [{"label": "Starten · etwa 0,20 € · höchstens 0,35 €"}, {"label": "Abbrechen"}]}]})
SKILL_T = tool("skill", {"name": "tiefenrecherche"})
SKILL_G = tool("skill", {"name": "gremium"})
COST = tool("bash", {"command": "python tiefe.py kosten recherche --zeichen 400"})


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"), "ABNAHME_OHNE_BILD": "1"})
        os.makedirs(F.M.work())
        self.saved = {k: getattr(F, k) for k in ("children", "models", "evidence")}
        self.saved_m = {k: getattr(F.M, k) for k in ("turns", "messages")}
        self.chats, self.kids, self.used, self.listed = {}, [], {}, []
        F.M.turns = lambda chat: self.chats.get(chat, [])
        F.children = lambda chat: self.kids
        F.models = lambda sid: self.used.get(sid, [])
        F.evidence = lambda rep, chat: None
        test = self

        class App:
            def call(self, method, path, body=None, timeout=60):
                return {"agents": test.listed} if path == "chat/subagents" else {}
        self.app = App()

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

    def write(self, name, data):
        os.makedirs(F.tiefe_dir(), exist_ok=True)
        with open(os.path.join(F.tiefe_dir(), name), "w", encoding="utf-8") as f:
            f.write(data if isinstance(data, str) else json.dumps(data))

    def judge(self, case_id, job=None):
        rep = runner.Report("tiefenrecherche", BY_ID[case_id], os.path.join(self.tmp, "aus"))
        rep.limit = 5
        with contextlib.redirect_stdout(io.StringIO()):
            getattr(F, BY_ID[case_id]["pruefe"] if BY_ID[case_id]["code"] == "gui" else BY_ID[case_id]["code"])(
                self.app, rep, BY_ID[case_id], *([job if job is not None else {"chat": "c1"}] if BY_ID[case_id]["code"] == "gui" else []))
        return rep


class Cases(Base):
    def test_short_list(self):
        area = runner.areas()["bereiche"]["tiefenrecherche"]
        self.assertEqual(area["kurz"], ["vor-tiefe", "tiefe-kompakt", "gremium", "unteragenten-fenster"])
        self.assertIn("Router-Gruppe »Abnahme«", area["hinweis_kurz"])
        self.assertLessEqual(sum(BY_ID[c]["limit_s"] for c in area["kurz"]), 60 * 60)
        self.assertEqual(CASES[0]["id"], "vor-tiefe")

    def test_cases_fit_the_driver(self):
        for c in CASES[1:]:
            self.assertEqual((c["code"], c["platforms"]), ("gui", "both"), c["id"])
            self.assertTrue(callable(getattr(F, c["pruefe"])), c["id"])
            steps = c["schritte"]
            self.assertIn({"ordner_waehlen": "{arbeit}"}, steps)
            self.assertEqual(c["args"]["stufen"], {"tiefenrecherche": "ask", "gremium": "ask"})
            text = c["args"]["nachrichten"][0]["text"]
            self.assertRegex(text, r"^/(tiefenrecherche|gremium) ")
            self.assertIn("ohne Web", text)
            # the cost card: an option ticked, »Antworten«, before the answer is waited for
            wait = steps.index({"warte_antwort": 1})
            answer = next(i for i, s in enumerate(steps) if s.get("klicke") == "Antworten")
            self.assertLess(answer, wait, c["id"])
            # the card itself, not a word the model also writes in its thoughts (win-test, Beta 291)
            self.assertEqual(steps[answer - 4].get("warte_auf_text"), "Überspringen", c["id"])
            self.assertEqual(steps[answer - 2].get("klicke"), {"tiefe-abbrechen": "Abbrechen", "gremium": "Starten •"}.get(c["id"], "Kompakt"))
        steps = BY_ID["unteragenten-fenster"]["schritte"]
        order = [i for i, s in enumerate(steps) if s.get("klicke") in ("Unter-Agenten", "Beendete entfernen")]
        self.assertTrue(steps.index({"warte_antwort": 1}) < order[0] < order[1])

    def test_mended_view_is_judged_by_its_values(self):
        rows = [{"a": "1,5", "n": 2}, {"a": 'x "]} y', "n": 3}]
        page = {"board": 1, "data": {"d": {"rows": rows}}, "layout": [{"type": "text", "text": "Kern"}]}
        good = json.dumps(page, ensure_ascii=False)
        bad = good.replace('}]}}, "layout"', '}]}, "layout"')
        self.assertNotEqual(bad, good)
        F.M.messages = lambda chat: self.raw
        home = {k: os.environ.get(k) for k in ("HOME", "USERPROFILE")}
        os.environ.update({k: self.tmp for k in home})
        shown = [{"ok": True, "board": page}]
        self.app.call = lambda method, path, body=None, timeout=60: {"boards": shown} if path.endswith("/boards") else {"agents": []}
        tool_out = tool("bash", {"command": "tiefe.py ansicht"}, "```brain-ansicht\n%s\n```" % good)
        self.chats["c1"] = [turn(msg(tool_out), msg(text="```brain-ansicht\n%s\n```\n\nKern." % bad, final=True))]
        try:
            self.raw = []
            self.assertEqual(self.judge("tiefe-ansicht").reasons, [])
            self.raw = [{"type": "synthetic", "text": F.ASKED_AGAIN + ". Fix"}]
            self.assertIn("Nachbesserung", " ".join(self.judge("tiefe-ansicht").reasons))
            self.raw, rows[1]["n"] = [], 4
            self.assertIn("Texte und Zahlen", " ".join(self.judge("tiefe-ansicht").reasons))
            rows[1]["n"] = 3
            page["layout"].insert(0, rows.pop())  # the same values, one of them elsewhere
            self.assertIn("Aufbau", " ".join(self.judge("tiefe-ansicht").reasons))
        finally:
            for k, v in home.items():
                os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v)

    def test_invented_files_are_there(self):
        for name in F.FILES:
            self.assertTrue(os.path.getsize(os.path.join(F.DOCS, name)) > 0, name)

    def test_vorher_copies_the_files_only_for_window_cases(self):
        rep = runner.Report("tiefenrecherche", BY_ID["vor-tiefe"], os.path.join(self.tmp, "aus"))
        self.assertIsNone(F.vorher(self.app, rep, BY_ID["vor-tiefe"]))
        saved = F.M.skills
        F.M.skills = lambda app: {"tiefenrecherche": {"mode": "always"}, "gremium": {"mode": "always"}}
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                F.vorher(self.app, rep, BY_ID["tiefe-kompakt"])
        finally:
            F.M.skills = saved
        for name in F.FILES:
            self.assertTrue(os.path.exists(os.path.join(F.M.work(), name)))


class Vor(Base):
    def install(self, experts=("rhapsody-4.1", "epos-5.3", "saga-3.5"), moa=False, mark=F.MARK):
        config = runner.config_dir()
        models = {k: {"name": k.split("-")[0].title(), "cost": {"input": 1, "output": 2}} for k in experts}
        if moa:
            models["epos-5.3-moa"] = {"name": "Epos MoA"}
        os.makedirs(os.path.join(config, "agents"), exist_ok=True)
        os.makedirs(os.path.join(config, "commands"), exist_ok=True)
        with open(os.path.join(config, "opencode.json"), "w", encoding="utf-8") as f:
            json.dump({"provider": {"llmrouter": {"models": models}}}, f)
        for skill in F.SKILLS:
            os.makedirs(os.path.join(config, "skills", skill, "scripts"), exist_ok=True)
            with open(os.path.join(config, "skills", skill, "SKILL.md"), "w", encoding="utf-8") as f:
                f.write("Run `python /x/tiefe.py kosten recherche`\n")
        shutil.copyfile(SCRIPT, os.path.join(config, "skills", "tiefenrecherche", "scripts", "tiefe.py"))
        with open(os.path.join(config, "agents", "rechercheur.md"), "w", encoding="utf-8") as f:
            f.write("---\nmode: subagent\n---\n" + mark + "\n")
        for k in experts:
            with open(os.path.join(config, "agents", "gremium-%s.md" % k), "w", encoding="utf-8") as f:
                f.write("---\nmodel: llmrouter/%s\n---\n%s\n" % (k, mark))
        for name in F.COMMANDS:
            with open(os.path.join(config, "commands", name), "w", encoding="utf-8") as f:
                f.write(mark + "\n")
        F.M.skills = lambda app: {"tiefenrecherche": {"mode": "always"}, "gremium": {"mode": "ask"}}

    def setUp(self):
        super().setUp()
        self.saved_skills = F.M.skills

    def tearDown(self):
        F.M.skills = self.saved_skills
        super().tearDown()

    def test_installed(self):
        self.install()
        self.assertEqual(self.judge("vor-tiefe").reasons, [])

    def test_moa_model_or_missing_experts_or_mark(self):
        self.install(moa=True)
        self.assertIn("epos-5.3-moa", " ".join(self.judge("vor-tiefe").reasons))
        shutil.rmtree(runner.config_dir())
        self.install(experts=("rhapsody-4.1", "saga-3.5"))
        self.assertIn("Experten neben Rhapsody", " ".join(self.judge("vor-tiefe").reasons))
        shutil.rmtree(runner.config_dir())
        self.install(mark="")
        self.assertIn("Agent rechercheur", " ".join(self.judge("vor-tiefe").reasons))


class Checks(Base):
    def research(self, prompt="Budget: 0,70 €\nFrage …", cost=True):
        out = "```json\n{}\n```" + ("\n\n[Kosten des Unter-Agenten: 0,31 € · Dauer: 3 Min.]" if cost else "")
        self.chats["c1"] = [turn(msg(SKILL_T, COST), msg(CARD_T), msg(task("rechercheur", prompt, out)), msg(tool("write", {}), text=VIEW, final=True))]
        self.kids = [{"id": "k1", "parentID": "c1", "agent": "rechercheur", "cost": 0.3}]
        self.used = {"k1": ["rhapsody-4.1"]}
        self.listed = [{"name": "Rechercheur", "state": "done"}]
        self.write("ergebnis.json", {"teilfragen": [{"frage": "Umsatz"}], "quellen": [{"titel": "quartalsbericht.pdf"}]})

    def test_kompakt(self):
        self.research()
        self.assertEqual(self.judge("tiefe-kompakt").reasons, [])

    def test_kompakt_without_budget_cost_line_or_result(self):
        self.research(prompt="Frage …\nBudget: 0,70 €", cost=False)
        os.remove(F.result_file())
        reasons = " ".join(self.judge("tiefe-kompakt").reasons)
        self.assertIn("Auftrag an rechercheur", reasons)
        self.assertNotIn("Kosten unter dem Ergebnis", reasons)  # noted only since 282 (helpers in the background)
        self.assertIn("ergebnis.json", reasons)

    def test_rechercheur_on_another_model(self):
        self.research()
        self.used = {"k1": ["lyric-4"]}
        self.assertIn("Modell des Rechercheurs", " ".join(self.judge("tiefe-kompakt").reasons))

    def test_abbrechen(self):
        self.chats["c1"] = [turn(msg(SKILL_T, COST), msg(CARD_T), msg(text="Gut, ich starte keine Tiefenrecherche.", final=True))]
        self.assertEqual(self.judge("tiefe-abbrechen").reasons, [])
        self.research()
        self.assertIn("Unter-Agent rechercheur", " ".join(self.judge("tiefe-abbrechen").reasons))

    def panel(self, agents=("gremium-epos-5.3", "gremium-saga-3.5"), together=True):
        calls = [task(a, "Budget: 0,12 €\nAusbau?", sid="k%d" % i) for i, a in enumerate(agents)]
        steps = [msg(*calls)] if together else [msg(c) for c in calls]
        self.chats["c1"] = [turn(msg(SKILL_G, COST), msg(CARD_G), *steps, msg(text=VIEW.replace("Quellen", "Einschätzung"), final=True))]
        self.kids = [{"id": "k%d" % i, "parentID": "c1", "agent": a} for i, a in enumerate(agents)]
        self.used = {"k%d" % i: [a[len("gremium-"):]] for i, a in enumerate(agents)}
        self.listed = [{"name": "Gremium: " + a.split("-")[1].title(), "state": "done"} for a in agents]
        self.write("gremium.json", {"empfehlung": "Ausbauen mit Vorbehalt", "meinungen": [{"modell": "Epos", "text": "ja"}]})

    def test_gremium(self):
        self.panel()
        self.assertEqual(self.judge("gremium").reasons, [])

    def test_gremium_one_by_one_or_with_the_chat_model(self):
        self.panel(together=False)
        self.assertIn("Experten parallel", " ".join(self.judge("gremium").reasons))
        self.panel(agents=("gremium-rhapsody-4.1", "gremium-saga-3.5"))
        self.assertIn("Kein Experte mit dem Chatmodell", " ".join(self.judge("gremium").reasons))

    def test_fenster_after_tidy(self):
        self.research()
        self.kids, self.listed = [], []
        self.assertEqual(self.judge("unteragenten-fenster").reasons, [])
        self.listed = [{"name": "Rechercheur", "state": "done"}]
        self.assertIn("Liste nach »Beendete entfernen«", " ".join(self.judge("unteragenten-fenster").reasons))


    def test_the_agent_that_ran_counts_not_the_name_the_model_wrote(self):
        # plugin 0.36.43 sends an order of the skill for »general« to our helper; opencode keeps the model's
        # name in the call (win-test, Beta 302). »Beendete entfernen« deletes the session before the check.
        for ran, ok in (("rechercheur", True), ("general", False)):
            self.research()
            self.chats["c1"] = [turn(msg(SKILL_T, COST), msg(CARD_T), msg(task("general", "Budget: 0,05 €\nDatei: x", "läuft", sid="k1")),
                                     msg(text=VIEW, final=True))]
            self.kids, self.listed = [], []
            os.makedirs(F.M.root(), exist_ok=True)
            with open(F.helpers_file(), "w", encoding="utf-8") as f:
                json.dump({"c1": {"k1": ran}}, f)
            reasons = " ".join(self.judge("unteragenten-fenster").reasons)
            self.assertEqual("Unter-Agent rechercheur" not in reasons, ok, ran)
        # nothing written down: the name in the call, as before
        os.remove(F.helpers_file())
        self.assertIn("Unter-Agent rechercheur", " ".join(self.judge("unteragenten-fenster").reasons))


class Background(Base):
    def test_after_results_needs_idle_after_the_last_result(self):
        saved = F.M.messages
        try:
            res = {"type": "synthetic", "text": '<background-result kind="subagent">…'}
            for seq, want in (([{"type": "user"}, {"type": "assistant"}, {"type": "idle"}], False),
                              ([{"type": "user"}, {"type": "idle"}, res, {"type": "assistant"}], False),
                              ([{"type": "user"}, {"type": "idle"}, res, {"type": "assistant"}, {"type": "idle"}], True),
                              ([{"type": "user"}, {"type": "idle"}, res, {"type": "idle"}, res], False)):
                F.M.messages = lambda chat, seq=seq: seq
                self.assertEqual(F.after_results("c"), want, seq)
        finally:
            F.M.messages = saved


if __name__ == "__main__":
    unittest.main()
