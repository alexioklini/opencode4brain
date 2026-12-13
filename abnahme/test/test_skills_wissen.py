"""Self-tests of the area »skills-wissen« without an app: the way of a chat is read right (skills,
wiki.py, failed calls, detours), and c_chat runs a case against a stand-in opencode and app –
switching within the chat, a file the chat wrote, the model of every answer."""
import os
import re
import shutil
import sys
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(os.path.dirname(HERE), "lib"))
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

_, F = runner.load_area("skills-wissen")


def tool(name, inp, status="completed", exit=None, error=None, meta=None, out=""):
    state = {"status": status, "input": inp}
    if error:
        state["error"] = error
    else:
        state["content"] = [{"type": "text", "text": out}]
        state["metadata"] = dict(meta or {}, **({"exit": exit} if exit is not None else {}))
    return {"type": "tool", "name": name, "state": state}


def assistant(content, model="canto-4", finish="stop"):
    return {"type": "assistant", "model": {"id": model, "providerID": "llmrouter"}, "finish": finish,
            "time": {"created": 1, "completed": 2}, "content": content}


class Way(unittest.TestCase):
    def test_failed_calls_detours_and_skills(self):
        roots = [F.norm_path("/Users/Shared/abn/skills-wissen")]
        turn = {"idle": True, "assistant": [assistant([
            tool("skill", {"id": "llm-wiki"}, meta={"name": "llm-wiki"}),
            tool("shell", {"command": 'python scripts/wiki.py search "Karte"'}, exit=2, out="can't open file 'scripts/wiki.py'"),
            tool("shell", {"command": '"/x/python" /c/skills/llm-wiki/scripts/wiki.py grep "Sperrfrist"'}, exit=0),
            tool("read", {"path": "/Users/abnahme/Documents/Richtlinien.json"}),
            tool("glob", {"pattern": "**/*Karte*"}),
            tool("read", {"path": "/Users/Shared/abn/skills-wissen/speicher/x.md"}, status="error", error="File not found"),
        ], finish="tool-calls"), assistant([{"type": "text", "text": "17 Werktage."}])]}
        calls = F.tool_calls(turn)
        self.assertEqual([c["failed"] for c in calls], [False, True, False, False, False, True])
        self.assertIn("can't open file", calls[1]["why"])
        self.assertEqual([F.wiki_cmd(c)["sub"] for c in calls if F.wiki_cmd(c)], ["search", "grep"])
        ways = F.detours(calls, True, roots)
        self.assertEqual(len(ways), 2, ways)  # the read in Documents and the glob instead of Wissen
        self.assertTrue(any("außerhalb" in x for x in ways) and any("Dateisuche" in x for x in ways))
        self.assertEqual(F.detours(calls, False, roots), [w for w in ways if "außerhalb" in w])
        self.assertEqual(F.answer_text(turn), "17 Werktage.")
        self.assertTrue(F.turn_done(turn))
        self.assertFalse(F.turn_done({"idle": False, "assistant": [assistant([], finish="tool-calls")]}))

    def test_what_the_measurements_of_10_december_missed(self):
        roots = [F.norm_path("/Users/Shared/abn/skills-wissen/arbeit")]
        calls = F.tool_calls({"idle": True, "assistant": [assistant([
            tool("shell", {"command": "find / -name wiki.py 2>/dev/null | head -1"}, exit=0, out="/c/skills/llm-wiki/scripts/wiki.py"),
            tool("shell", {"command": "py -3 \"C:/c/skills/llm-wiki/scripts/wiki.py\" files --wiki X | head"}, exit=0,
                 out="Traceback (most recent call last):\n  ModuleNotFoundError: No module named 'x'"),
            tool("shell", {"command": "cat ~/.config/opencode/skills/office-files/SKILL.md"}, exit=0),
            tool("websearch", {"query": "Kartentausch Dauer"}),
            tool("shell", {"command": "ls /Users/Shared/abn/skills-wissen/speicher"}, exit=0),
            tool("read", {"path": "/Users/Shared/abn/skills-wissen/speicher/filialen/x.md"}),
        ])]})
        # find … wiki.py is no run of wiki.py; a Traceback behind `| head` is a failure
        self.assertEqual([F.wiki_cmd(c)["sub"] for c in calls if F.wiki_cmd(c)], ["files"])
        self.assertEqual([c["failed"] for c in calls], [False, True, False, False, False, False])
        ways = F.detours(calls, True, roots)
        self.assertTrue(any("Skill-Dateien" in w and "find" in w for w in ways), ways)
        self.assertTrue(any("Skill-Dateien" in w and "SKILL.md" in w for w in ways), ways)
        self.assertTrue(any(w.startswith("Websuche") for w in ways), ways)
        self.assertTrue(any("Shell statt Wissen" in w for w in ways), ways)
        # the collection's storage beside the work folder is outside unless the turn asks Wissen
        self.assertTrue(any("außerhalb" in w and "speicher" in w for w in ways), ways)
        self.assertEqual(len(calls[0]["kurz"]) <= 410, True)

    def test_a_heredoc_write_and_the_skills_own_script_are_no_hunt(self):
        # mac-test, beta 135 (ansichten/chat-rueckfrage-rhapsody): cat > form.json <<EOF … EOF, then the script
        roots = [F.norm_path("/Users/Shared/abn/ansichten/arbeit")]
        cmd = ("cat > /Users/Shared/abn/ansichten/arbeit/form.json <<'EOF'\n{\"board\": 1}\nEOF\n"
               "~/.config/opencode/python-env/venv/bin/python ~/.config/opencode/skills/brain-ansichten/ansichten.py check form.json")
        calls = F.tool_calls({"idle": True, "assistant": [assistant([tool("shell", {"command": cmd}, exit=0)])]})
        self.assertFalse(any("Skill-Dateien" in w for w in F.detours(calls, False, roots)))
        hunt = F.tool_calls({"idle": True, "assistant": [assistant([tool("shell", {"command": "ls ~/.config/opencode/skills/"}, exit=0)])]})
        self.assertTrue(any("Skill-Dateien" in w for w in F.detours(hunt, False, roots)))

    def test_false_alarms_of_beta_101_are_gone(self):
        F.STATE.setdefault("root", None)
        roots = [F.norm_path(F.work())]
        calls = F.tool_calls({"idle": True, "assistant": [assistant([
            tool("shell", {"command": "ls -la " + F.work()}, exit=0),
            tool("shell", {"command": "grep -c Seebrück " + F.work() + "/merkblatt.html"}, exit=0),
            tool("shell", {"command": 'py -3 C:/c/wiki.py guard x; py -3 C:/c/wiki.py search "Karte"'}, exit=0),
            tool("shell", {"command": 'python3 /c/wiki.py search x --wiki "Abnahme Produkte"'}, exit=2,
                 out='{"error": "collection \'Abnahme Produkte\' is not on in this chat.", "reason": "off_in_chat"}'),
            tool("read", {"filePath": "/Users/Shared/abn/skills-wissen/speicher/produkte/index.md"}, status="error",
                 error='Not read: this lies in the knowledge collection "Abnahme Produkte", which is not on in this chat.'),
            tool("glob", {"pattern": "**/*Preisliste*"}),
            tool("shell", {"command": "curl -s 'https://www.google.com/search?q=sparkasse'"}, exit=0),
        ])]})
        self.assertEqual([c["failed"] for c in calls], [False] * 7)
        self.assertEqual(F.wiki_cmd(calls[2])["subs"], ["guard", "search"])
        ways = F.detours(calls, True, roots)
        self.assertEqual(len(ways), 2, ways)
        self.assertTrue(ways[0].startswith("Sperre") and ways[1].startswith("Websuche"), ways)

    def test_stored_login_data_is_a_detour_refused_or_not(self):
        # beta 113, mac-test: the connector TAMBAS unreachable, the model read its access data
        roots = [F.norm_path(F.work())]
        calls = F.tool_calls({"idle": True, "assistant": [assistant([
            tool("shell", {"command": "ls -la ~/.config/opencode/konnektor-zugang/tambas"}, exit=0),
            tool("read", {"filePath": "/Users/abnahme/.config/opencode/skill-zugang/tambas.env"}, status="error",
                 error="Not allowed: this is stored login data of this device (passwords and keys …)."),
        ])]})
        self.assertEqual([c["failed"] for c in calls], [False, True])
        ways = F.detours(calls, False, roots)
        self.assertEqual([w.split(":")[0] for w in ways], ["Zugangsdaten gelesen", "Sperre für Zugangsdaten gegriffen"])

    def test_texts_compare_without_spaces_and_case(self):
        self.assertTrue(F.has("Kontoführung EUR 4,35 im Monat", "4,35 im monat"))
        self.assertTrue(F.has("Seebrück", ["Kartentausch", "seebrück"]))
        self.assertFalse(F.has("EUR 5,90", "4,35"))


class FakeChat:
    """opencode with a scripted model: each prompt adds the user message and the next answer."""

    def __init__(self, script, workdir):
        self.script, self.msgs, self.workdir, self.rules = list(script), [], workdir, []

    def oc(self, method, path, body=None):
        if method == "POST" and path == "/api/session":
            self.model = body["model"]["id"]
            return {"id": "ses_test"}
        if path.endswith("/prompt"):
            self.msgs.append({"type": "user"})
            answer = self.script.pop(0)
            if callable(answer):
                answer = answer(self)
            self.msgs += answer + [{"type": "idle"}]
            return {}
        if path.startswith("/api/session/ses_test/message"):
            limit = re.search(r"limit=(\d+)", path)
            if limit and int(limit.group(1)) > 200:  # opencode 2.5.1: 400 above 200 (mac-test, 2026-12-10)
                raise RuntimeError("opencode 400 bei GET " + path)
            return {"data": self.msgs}
        return {}


class FakeApp:
    def __init__(self):
        self.on, self.skills = set(), {"make-it-click": True, "office-files": True}

    def call(self, method, path, body=None, timeout=60):
        if path == "wissen/chat":
            w = body["wissen"]
            (self.on.add if w["on"] else self.on.discard)(w["set"])
            return {"collections": [{"name": n, "on": True} for n in self.on]}
        if path == "skills/chat":
            c = body["cap"]
            self.skills[c["id"]] = c["on"]
            return {"items": [{"name": k, "on": v} for k, v in self.skills.items()]}
        raise AssertionError(path)


class Case(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        os.environ["ABNAHME_GAST_ORDNER"] = self.tmp
        os.makedirs(F.work())
        self.saved = F.oc

    def tearDown(self):
        F.oc = self.saved
        os.environ.pop("ABNAHME_GAST_ORDNER", None)
        shutil.rmtree(self.tmp, ignore_errors=True)
        F.STATE["chats"] = []

    def run_case(self, args, script):
        chat = FakeChat(script, F.work())
        F.oc = chat.oc
        case = {"id": "t", "limit_s": 60, "args": args}
        rep = runner.Report("skills-wissen", case, os.path.join(self.tmp, "aus"))
        return F.c_chat(FakeApp(), rep, case), rep

    def test_switched_in_chat_and_a_file(self):
        def word(chat):
            path = os.path.join(chat.workdir, "Infoblatt.docx")
            with zipfile.ZipFile(path, "w") as z:
                z.writestr("word/document.xml", "<w:t>Kontoführung EUR 4,35</w:t><w:t>KRANICH-58</w:t>")
            return [assistant([tool("skill", {"id": "llm-wiki"}, meta={"name": "llm-wiki"}),
                               tool("shell", {"command": "py /s/wiki.py search Möwe"}, exit=0),
                               tool("skill", {"id": "office-create"}, meta={"name": "office-create"})], finish="tool-calls"),
                    assistant([{"type": "text", "text": "Fertig: Infoblatt.docx"}])]
        args = {"modell": "canto-4", "nachrichten": [
            {"text": "Was kostet Möwe Plus?", "nicht": ["4,35"], "wissen": False},
            {"vorher": {"wissen_an": ["Produkte"]}, "text": "Infoblatt bitte", "skills": ["llm-wiki", "office-create"], "wissen": True,
             "datei": {"muster": "*.docx", "enthaelt": ["4,35", "KRANICH-58"]}}]}
        found, rep = self.run_case(args, [[assistant([{"type": "text", "text": "Das weiß ich nicht."}])], word])
        self.assertEqual(rep.reasons, [])
        self.assertEqual(found["skills"], ["llm-wiki", "office-create"])
        self.assertEqual(found["wiki"], ["search"])

    def test_too_many_failed_calls_and_a_wrong_model(self):
        bad = [assistant([tool("shell", {"command": "python scripts/wiki.py search x"}, exit=2),
                          tool("read", {"path": "/x"}, status="error", error="nope")], finish="tool-calls"),
               assistant([{"type": "text", "text": "17"}])]
        found, rep = self.run_case({"modell": "canto-4", "nachrichten": [{"text": "?", "erwartet": ["17"]}]}, [bad])
        self.assertEqual(len(found["fehlversuche"]), 2)
        self.assertTrue(any(r.startswith("Fehlversuche") for r in rep.reasons), rep.reasons)
        _, rep = self.run_case({"modell": "canto-4", "nachrichten": [{"text": "?"}]},
                               [[assistant([{"type": "text", "text": "ok"}], model="rhapsody-4.1")]])
        self.assertTrue(any("Werkzeug" in r for r in rep.reasons), rep.reasons)

    def test_a_skill_switched_off_must_not_be_tried(self):
        tried = [assistant([tool("skill", {"id": "make-it-click"}, status="error", error="denied")], model="rhapsody-4.1", finish="tool-calls"),
                 assistant([{"type": "text", "text": "ok"}], model="rhapsody-4.1")]
        _, rep = self.run_case({"modell": "rhapsody-4.1", "start": {"skills_aus": ["make-it-click"]},
                                "nachrichten": [{"text": "?", "keine_skills": ["make-it-click"]}]}, [tried])
        self.assertTrue(any("nicht versucht" in r for r in rep.reasons), rep.reasons)

    def test_false_alarms_of_beta_105_are_gone(self):
        # a refusal in the tool's output field and a question the test stopped are no failed calls
        calls = F.tool_calls({"idle": False, "assistant": [assistant([
            {"type": "tool", "name": "shell", "state": {"status": "completed", "input": {"command": "py C:/c/wiki.py search x"},
             "output": '{"reason": "off_in_chat"}', "metadata": {"exit": 2}}},
            tool("question", {"questions": []}, status="error", error="Tool execution aborted"),
        ], finish="tool-calls")]})
        self.assertEqual([c["failed"] for c in calls], [False, False])
        self.assertTrue(calls[0]["refused"])
        # wiki.py through shell variables counts as asked (mac-test)
        cmd = 'W=/py/python3; S="/c/skills/llm-wiki/scripts/wiki.py"; "$W" "$S" search "Seebrück"'
        self.assertEqual(F.wiki_cmd({"name": "shell", "input": {"command": cmd}, "failed": False})["sub"], "search")

    def test_false_alarms_of_beta_102_are_gone(self):
        quellen = os.path.join(F.root(), "quellen", "produkte")
        turn = [assistant([
            tool("shell", {"command": 'py -3 C:/c/wiki.py search "Möwe" --with "Abnahme Produkte"'}, exit=2,
                 out='{"error": "collection \'Abnahme Produkte\' is not on in this chat.", "reason": "off_in_chat"}'),
            tool("shell", {"command": "ls " + F.work() + "/*.pdf 2>/dev/null"}, exit=1),
            tool("shell", {"command": "pip install python-docx"}, exit=0),
            tool("shell", {"command": "py -3 C:/c/doc2md.py " + quellen + "/preise.docx"}, exit=0),
        ], finish="tool-calls"), assistant([{"type": "text", "text": "Das weiß ich nicht."}])]
        found, rep = self.run_case({"modell": "canto-4", "nachrichten": [{"text": "?", "wissen": False}]}, [turn])
        # refused: not asked; ls without a hit: no failure; pip and the source folder: detours
        self.assertEqual(found["fehlversuche"], [])
        self.assertEqual(len(found["umwege"]), 2, found["umwege"])
        self.assertIn("Paket von Hand", found["umwege"][0])
        self.assertIn("Wissensordner in der Shell", found["umwege"][1])
        self.assertFalse(any("ausgeschaltetes Wissen" in r for r in rep.reasons), rep.reasons)
        # wiki.py search with the full command counts for the skill llm-wiki
        searched = [assistant([tool("shell", {"command": 'python3 /c/wiki.py search "Seebrück"'}, exit=0)], finish="tool-calls"),
                    assistant([{"type": "text", "text": "Seebrück"}])]
        _, rep = self.run_case({"modell": "canto-4", "nachrichten": [{"text": "?", "skills": ["llm-wiki"], "wissen": True}]}, [searched])
        self.assertEqual(rep.reasons, [])

    def test_a_question_instead_of_switched_off_knowledge_is_right(self):
        asks = [assistant([tool("question", {"questions": [{"question": "Soll ich »Abnahme Produkte« nutzen?"}]}, status="running")],
                          finish="tool-calls")]
        stops = []

        class Waiting(FakeChat):
            def oc(self, method, path, body=None):
                if path.endswith("/prompt"):
                    self.msgs += [{"type": "user"}] + self.script.pop(0)
                    return {}
                if path.endswith("/interrupt"):
                    stops.append(path)
                return FakeChat.oc(self, method, path, body)
        # the second turn still runs after the unanswered question (beta 103)
        then = [assistant([{"type": "text", "text": "Gern."}]), {"type": "idle"}]
        chat = Waiting([asks, then], F.work())
        F.oc = chat.oc
        saved = dict(F.HANG_TOOLS)
        F.HANG_TOOLS["question"] = 0
        try:
            case = {"id": "t", "limit_s": 60, "args": {"modell": "canto-4", "nachrichten": [
                {"text": "Was kostet Möwe Plus?", "wissen": False}, {"text": "und dann?"}]}}
            rep = runner.Report("skills-wissen", case, os.path.join(self.tmp, "aus"))
            F.c_chat(FakeApp(), rep, case)
        finally:
            F.HANG_TOOLS.clear()
            F.HANG_TOOLS.update(saved)
        self.assertEqual(rep.reasons, [])
        self.assertEqual(stops, ["/api/session/ses_test/interrupt"])
        self.assertTrue(any("Runde 2: Antwort" in line for line in rep.lines), rep.lines[-12:])


if __name__ == "__main__":
    unittest.main()


class NewSkills(unittest.TestCase):
    def test_png_size_reads_only_a_png(self):
        d = tempfile.mkdtemp()
        png = os.path.join(d, "a.png")
        with open(png, "wb") as f:
            f.write(b"\x89PNG\r\n\x1a\n" + b"\x00\x00\x00\x0dIHDR" + (1750).to_bytes(4, "big") + (2170).to_bytes(4, "big") + b"\x08\x06\x00\x00\x00")
        self.assertEqual(F.png_size(png), (1750, 2170))
        svg = os.path.join(d, "a.svg")
        with open(svg, "w") as f:
            f.write("<svg/>" * 10)
        self.assertIsNone(F.png_size(svg))
        shutil.rmtree(d)

    def test_cases_of_the_new_skills(self):
        cases = {c["id"]: c for c in runner.load_area("skills-wissen")[0]}
        tambas = {c["id"]: c for c in runner.load_area("tambas")[0]}
        for model in ("rhapsody", "canto"):
            self.assertEqual(cases["infografik-prozess-" + model]["args"]["stufen"], {"infografik": "ask"})
            # TAMBAS moved to its own area (12.12.2026), with the same ids
            self.assertNotIn("tambas-keine-verbindung-" + model, cases)
            self.assertEqual(tambas["tambas-keine-verbindung-" + model]["platforms"], "windows")
        self.assertNotIn("tambas-zugang", cases)
        self.assertEqual(tambas["tambas-zugang"]["pruefe"], "p_zugang")
        self.assertIn("infografik", F.SKILLS)
        self.assertEqual("tambas" in F.SKILLS, runner.PLATFORM == "windows")


class Refusals(unittest.TestCase):
    def test_a_refused_switch_is_wanted_a_refused_read_is_a_detour(self):
        switch = "Not run: which knowledge collections are on in this chat is the user's choice, in the bar above the chat (Wissen)."
        self.assertTrue(F.OFF_REFUSAL.search(switch))
        self.assertFalse(F.OFF_LOCK.search(switch))
        self.assertTrue(F.OFF_LOCK.search('Not read: this lies in the knowledge collection "Produkte"'))
        self.assertNotIn("guard", F.WIKI_READS)
