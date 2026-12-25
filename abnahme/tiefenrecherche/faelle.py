"""Acceptance cases of »Tiefenrecherche« and »Expertengremium« (docs/plan-tiefenrecherche-gremium.md,
Beta 281): the skills tiefenrecherche and gremium on request (/tiefenrecherche, /gremium), the cost
card (a question of the chat), the hidden helpers of the plugin (src/tiefe.js: »rechercheur« with the
chat's model, »gremium-<model>« with a fixed model, each started with »Budget: … €«), the budget
guard's line »[Kosten des Unter-Agenten: …]« under a helper's result, the views (tiefe.py ansicht)
and the button »Unter-Agenten« in the chat's title bar (setup/ui/unteragenten.js, setup/unteragenten.go).

vor-tiefe looks at the files the plugin installed. Every other case: the window opens a new chat in
<abn>/tiefenrecherche/arbeit (the invented files of daten/ copied there), picks the model, sends the
case's message and answers the cost card; the guest waits for the answer (gui_warte of skills-wissen)
and judges from the chat's stored messages (the task calls, their prompts and results), its helper
sessions, the files under .opencode/work/tiefe/ and the app's list of Unter-Agenten – not from the
model's words. Only invented data; no web.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import runner  # noqa: E402

M = chatfall.load("tiefenrecherche")
DOCS = os.path.join(HERE, "daten")
FILES = ("quartalsbericht.pdf", "bericht.docx", "notiz.md")
# the plugin's names (src/tiefe.js)
MARK = "<!-- opencode4brain: tiefe -->"
AGENT, EXPERT = "rechercheur", "gremium-"
EXPERTS = ("rhapsody-4.1", "epos-5.3", "saga-3.5")
COMMANDS = ("tiefenrecherche.md", "gremium.md")
SKILLS = ("tiefenrecherche", "gremium")
# the helper's order starts with the budget the user chose (»Budget: 0,70 €«); tiefe.js reads it
BUDGET = re.compile(r"^\s*Budget:\s*\d+(?:[.,]\d{1,2})?\s*(?:€|EUR|Euro)", re.I)
COST_LINE = "Kosten des Unter-Agenten"
VIEW = re.compile(r"```\s*brain-ansicht")
SOURCES = re.compile(r"(?im)^\s*(?:#{1,6}\s*|\*\*|__)?\s*(?:verwendete\s+)?quellen\b")
WEB_TOOLS = ("websearch", "webfetch", "web_search")


# ---- places --------------------------------------------------------------------------------------

def tiefe_dir():
    return os.path.join(M.work(), ".opencode", "work", "tiefe")


def result_file():
    return os.path.join(tiefe_dir(), "ergebnis.json")


def panel_file():
    return os.path.join(tiefe_dir(), "gremium.json")


def read_json(path):
    """(the parsed object, why not) – None when the file is missing or no JSON object."""
    if not os.path.exists(path):
        return None, "fehlt"
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError) as error:
        return None, "kein JSON: %s" % str(error)[:120]
    return (data, "") if isinstance(data, dict) else (None, "kein JSON-Objekt")


def chat_model_key(fall):
    return (fall.get("args") or {}).get("modell") or "rhapsody-4.1"


# ---- the chat's helpers --------------------------------------------------------------------------

def part_output(st):
    out = " ".join(c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict))
    if isinstance(st.get("output"), str):
        out = (out + "\n" + st["output"]).strip()
    return out


def helpers_file():
    return os.path.join(M.root(), "helfer.json")


def ran_as(chat):
    """Session -> agent of the chat's helpers, as opencode runs them. Written down when their results
    are in (gui_warte): »Beendete entfernen« deletes the sessions before the check."""
    known = (read_json(helpers_file())[0] or {}).get(chat) or {}
    return dict(known, **{s["id"]: s.get("agent") or "" for s in children(chat) if s.get("id")})


def task_calls(chat):
    """Every task call of the chat: the agent, the prompt, the result, the helper's session and the
    assistant message it came in (calls of one message ran together). The agent is the one the helper
    really ran as: opencode keeps the name the model wrote (»genannt«), also when the plugin sent the
    order to another one (»general« → »rechercheur«, plugin 0.36.43)."""
    out, real = [], ran_as(chat)
    for nr, t in enumerate(M.turns(chat), 1):
        for i, m in enumerate(t["assistant"]):
            for p in M.parts(m):
                name = p.get("name") or p.get("tool") or ""
                # opencode 2.6 calls it »subagent« (Beta 282), earlier »task«
                if p.get("type") != "tool" or name not in ("task", "subagent"):
                    continue
                st = p.get("state") if isinstance(p.get("state"), dict) else {}
                inp = st.get("input") if isinstance(st.get("input"), dict) else {}
                meta = st.get("metadata") if isinstance(st.get("metadata"), dict) else {}
                named, session = str(inp.get("subagent_type") or inp.get("agent") or ""), meta.get("sessionId") or meta.get("sessionID") or ""
                out.append({"turn": nr, "message": "%d/%d" % (nr, i), "agent": real.get(session) or named, "genannt": named,
                            "prompt": str(inp.get("prompt") or ""), "output": part_output(st), "status": st.get("status"),
                            "session": session})
    return out


def other_calls(chat, name):
    """The chat's own calls of a tool (question, skill, shell …) with their input as text."""
    out = []
    for t in M.turns(chat):
        for c in M.tool_calls(t):
            if c["name"] == name or (name == "shell" and c["name"] == "bash"):
                out.append(json.dumps(c["input"] or {}, ensure_ascii=False))
    return out


def all_answers(chat):
    return "\n".join(M.answer_text(t) for t in M.turns(chat))


def children(chat):
    """The chat's helper sessions (as setup/unteragenten.go lists them)."""
    try:
        got = M.listed(M.oc("GET", "/api/session?limit=200&order=desc&parentID=" + urllib.parse.quote(chat, safe="")))
    except RuntimeError:
        return []
    return [s for s in got if s.get("parentID") == chat]


def models(session_id):
    found = []
    for m in M.messages(session_id):
        if (m.get("type") or (m.get("info") or {}).get("role")) == "assistant":
            found.append(M.model_of(m))
    return [x for x in found if x]


def subagents(app, chat):
    """What the window's popover »Unter-Agenten« lists (POST chat/subagents)."""
    try:
        return (app.call("POST", "chat/subagents", {"id": chat}) or {}).get("agents") or []
    except RuntimeError as error:
        return [{"name": "?", "state": "Fehler: %s" % error}]


def evidence(rep, chat):
    """Raw evidence before the clean-up deletes the chat: its messages and its helpers', masked, and the
    files under .opencode/work/tiefe, in ~/abnahme-beweise/<chat>/ – never in the abn folder. Never
    changes a result."""
    try:
        out = os.path.join(os.path.expanduser("~"), "abnahme-beweise", re.sub(r"[^A-Za-z0-9_-]", "_", str(chat)))
        os.makedirs(out, exist_ok=True)
        for sid in [chat] + [s.get("id") for s in children(chat) if s.get("id")]:
            msgs = M.oc("GET", "/api/session/" + urllib.parse.quote(sid, safe="") + "/message")
            with open(os.path.join(out, "messages-%s.json" % sid), "w", encoding="utf-8") as f:
                f.write(runner.mask(json.dumps(msgs, ensure_ascii=False, indent=1)))
        parts = [os.path.join(tiefe_dir(), n) for n in sorted(os.listdir(tiefe_dir())) if n.startswith("teil-")] if os.path.isdir(tiefe_dir()) else []
        for path in [result_file(), panel_file()] + parts:
            if os.path.exists(path):
                with open(path, encoding="utf-8", errors="replace") as f:
                    text = f.read()
                with open(os.path.join(out, os.path.basename(path)), "w", encoding="utf-8") as f:
                    f.write(runner.mask(text))
        rep.step("Beweise: %s" % out)
    except Exception as error:  # evidence only
        rep.step("Beweise nicht gesichert: %s" % error)


def show_calls(rep, calls):
    lines = ["%s  %-24s %s  %s%s" % (c["message"], c["agent"] or "?", (c["prompt"].splitlines() or [""])[0][:60], c["status"] or "",
                                     "" if c.get("genannt", c["agent"]) == c["agent"] else "  (das Modell nannte »%s«)" % c["genannt"]) for c in calls]
    rep.block("Unter-Agenten im Chat (task)", runner.mask("\n".join(lines) or "(keine)"))


# ---- set-up and clean-up -------------------------------------------------------------------------

def GUI_FILES(fall):
    return []  # vorher copies the files into the chat's folder (arbeit), not into the guest folder


def vorher(app, rep, fall):
    if fall.get("code") != "gui":
        return None  # vor-tiefe only looks
    before = chatfall.setup(M, app, rep, fall)
    for name in FILES:
        shutil.copyfile(os.path.join(DOCS, name), os.path.join(M.work(), name))
    rep.step("Dateien in %s: %s" % (M.work(), ", ".join(FILES)))
    return before


def nachher(app, rep, fall, before):
    if fall.get("code") != "gui":
        return
    for chat in list(M.STATE["chats"]):
        for s in children(chat):
            try:
                M.oc("DELETE", "/api/session/" + urllib.parse.quote(s["id"], safe=""))
            except RuntimeError:
                pass
    M.nachher(app, rep, fall, before)
    shutil.rmtree(M.work(), ignore_errors=True)


def aufraeumen_reste(say):
    """--aufraeumen: the chat folder of a case that broke off (its chats go with the others)."""
    if os.path.isdir(M.work()):
        shutil.rmtree(M.work(), ignore_errors=True)
        return "Ordner %s entfernt" % M.work()
    return None


gui_vorher = M.gui_vorher
def after_results(chat):
    """A helper's result came (a message of type »synthetic« with <background-result>, which turns()
    does not count as a turn – mac-test 282) and the chat went idle after the last one."""
    state = None   # None: no result yet; False: a result, not idle since; True: idle after it
    for m in M.messages(chat):
        if not isinstance(m, dict):
            continue
        if m.get("type") == "synthetic" and "<background-result" in str(m.get("text") or ""):
            state = False
        elif m.get("type") == "idle" and state is not None:
            state = True
    return state is True


def gui_warte(app, rep, fall, prev, n):
    """As skills-wissen's, then – the helpers run in the background since opencode 2.6 (Beta 282): the
    turn ends with »läuft im Hintergrund« – until no helper of the chat runs and the turn their result
    (<background-result>) started is done."""
    M.gui_warte(app, rep, fall, prev, n)
    chat = M.window_chat(prev)
    if not chat:
        return
    seen = False
    while rep.left() > 5:
        agents = subagents(app, chat)
        seen = seen or bool(agents)
        ts = M.turns(chat)
        running = any(a.get("running") for a in agents)
        if not running and ts and M.turn_done(ts[-1]) and (not seen or after_results(chat)):
            with open(helpers_file(), "w", encoding="utf-8") as f:
                json.dump({chat: {s["id"]: s.get("agent") or "" for s in children(chat) if s.get("id")}}, f)
            if seen:
                evidence(rep, chat)  # »Beendete entfernen« deletes the helper's session before the check
                rep.step("Runde %d: Ergebnis der Helfer angekommen (%d Runden im Chat)" % (n, len(ts)))
            return
        time.sleep(3)
    rep.step("Runde %d: Ergebnis der Helfer kam nicht im Zeitlimit" % n)


gui_job = M.gui_job


def abschluss(app, rep, fall, found):
    return None


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) else {}


# ---- vor-tiefe -----------------------------------------------------------------------------------

def read_text(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except OSError:
        return None


def run_tiefe(script, *args):
    """tiefe.py with this Python (standard library only) and the device's opencode.json."""
    try:
        res = subprocess.run([sys.executable, script] + list(args) + ["--config", runner.config_dir()], capture_output=True,
                             text=True, encoding="utf-8", errors="replace", timeout=30)
        return res.returncode, (res.stdout or "") + (res.stderr or "")
    except (OSError, subprocess.TimeoutExpired) as error:
        return -1, str(error)


def c_vor(app, rep, fall):
    config = runner.config_dir()
    sk = M.skills(app)
    for skill in SKILLS:
        folder = os.path.join(config, "skills", skill)
        text = read_text(os.path.join(folder, "SKILL.md")) or ""
        rep.check("Skill %s" % skill, "SKILL.md im Ordner skills", "da" if text else "fehlt", bool(text), component="app")
        left = [x for x in ("__PYTHON__", "__TIEFE__") if x in text]
        rep.check("Skill %s: Pfade eingesetzt" % skill, "keine Platzhalter", ", ".join(left) or "eingesetzt", bool(text) and not left, component="app")
        mode = (sk.get(skill) or {}).get("mode")
        rep.check("Stufe %s" % skill, "nicht aus", mode or "fehlt", mode in ("always", "ask"), component="app")
    script = os.path.join(config, "skills", "tiefenrecherche", "scripts", "tiefe.py")
    rep.check("tiefe.py", "im Skill tiefenrecherche", "da" if os.path.exists(script) else "fehlt", os.path.exists(script), component="app")

    try:
        with open(os.path.join(config, "opencode.json"), encoding="utf-8") as f:
            known = ((json.load(f).get("provider") or {}).get("llmrouter") or {}).get("models") or {}
    except (OSError, ValueError, AttributeError):
        known = {}
    rep.check("opencode.json", "Modelle des Routers", "%d Modelle" % len(known), bool(known), component="app")
    rep.check("Modell »epos-5.3-moa«", "nicht in opencode.json", "eingetragen" if "epos-5.3-moa" in known else "nicht eingetragen",
              "epos-5.3-moa" not in known, component="app")

    agents = os.path.join(config, "agents")
    mine = read_text(os.path.join(agents, AGENT + ".md"))
    rep.check("Agent rechercheur", "mit der Markierung des Plugins", "da" if mine and MARK in mine else ("ohne Markierung" if mine else "fehlt"),
              bool(mine) and MARK in mine, component="app")
    names = sorted(n for n in os.listdir(agents) if n.startswith(EXPERT) and n.endswith(".md")) if os.path.isdir(agents) else []
    experts, bad = [], []
    for n in names:
        text = read_text(os.path.join(agents, n)) or ""
        key = n[len(EXPERT):-3]
        model = re.search(r"(?m)^model:\s*llmrouter/(\S+)\s*$", text)
        if MARK not in text or not model or model.group(1) != key or key not in known:
            bad.append(n)
        else:
            experts.append(key)
    rep.block("Experten", "\n".join(names) or "(keine)")
    rep.check("Agenten gremium-*", "jeder mit Markierung und seinem Modell aus opencode.json", ", ".join(bad) or "alle", not bad, component="app")
    others = [k for k in experts if k != "rhapsody-4.1"]
    rep.check("Experten neben Rhapsody", "mindestens zwei", ", ".join(others) or "keine", len(others) >= 2, component="app")
    for name in COMMANDS:
        text = read_text(os.path.join(config, "commands", name))
        rep.check("Befehl %s" % name[:-3], "mit der Markierung des Plugins", "da" if text and MARK in text else ("ohne Markierung" if text else "fehlt"),
                  bool(text) and MARK in text, component="app")

    if os.path.exists(script):
        code, out = run_tiefe(script, "kosten", "recherche", "--modell", "llmrouter/rhapsody-4.1")
        rep.block("tiefe.py kosten recherche", runner.mask(out[:800]))
        ok = code == 0 and "Kompakt:" in out and "Ausführlich:" in out and "Budget:" in out
        rep.check("Kostenkarte Tiefenrecherche", "Kompakt, Ausführlich, »Budget: …«", "ja" if ok else "exit %s" % code, ok, component="app")
        code, out = run_tiefe(script, "kosten", "gremium", "--modell", "llmrouter/rhapsody-4.1")
        rep.block("tiefe.py kosten gremium", runner.mask(out[:800]))
        ok = code == 0 and "Starten:" in out and "Budget:" in out and "gremium-rhapsody-4.1" not in out
        rep.check("Kostenkarte Gremium", "»Starten: …«, »Budget: …«, ohne Rhapsody als Experte", "ja" if ok else "exit %s" % code, ok, component="app")
    return {"experten": experts, "skills": {k: (sk.get(k) or {}).get("mode") for k in SKILLS}}


# ---- the checks of the chats ---------------------------------------------------------------------

def chat_of(rep, job):
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % M.work(), "app")
        return None
    return job["chat"]


def answered(rep, chat, n=1):
    """The answer of turn n with the turns its helpers' results started after it (opencode 2.6: the
    view comes in the turn of <background-result>)."""
    ts = M.turns(chat)
    text = "\n\n".join(M.answer_text(t) for t in ts[n - 1:]) if len(ts) >= n else ""
    ok = len(ts) >= n and M.turn_done(ts[-1]) and bool(text.strip())
    rep.check("Antwort %d" % n, "fertig, mit Text", "fertig" if ok else "fehlt", ok, component="model")
    return text if ok else ""


def skill_loaded(rep, chat, skill):
    loaded = [s for s in other_calls(chat, "skill") if skill in s]
    rep.check("Skill %s geladen" % skill, "ja", "ja" if loaded else "nein", bool(loaded), component="model")


def cost_card(rep, chat, header, options):
    """The question with the cost card: its header and options (as tiefe.py printed them)."""
    asked = [q for q in other_calls(chat, "question") if header in q]
    rep.check("Kostenkarte »%s«" % header, "eine Frage mit " + ", ".join(options), "gestellt" if asked else "keine",
              bool(asked) and all(o in asked[0] for o in options), component="model")
    if asked:
        rep.block("Kostenkarte", runner.mask(asked[0][:1500]))
    ran = [s for s in other_calls(chat, "shell") if "tiefe.py" in s and "kosten" in s]
    rep.check("tiefe.py kosten", "vor der Frage gerechnet", "%d Aufruf(e)" % len(ran), bool(ran), component="model")
    return bool(asked)


def budget_ok(rep, calls, who):
    bad = [c["agent"] for c in calls if not BUDGET.match(c["prompt"])]
    rep.check("Auftrag an %s" % who, "erste Zeile »Budget: x,xx €«", ", ".join(bad) or "alle", bool(calls) and not bad, component="model")
    # only for a helper that was done when its call returned: since opencode 2.6 they run in the
    # background and the answer says »bis <Budget>« (Beta 282) – noted, not judged
    missing = [c["agent"] for c in calls if COST_LINE not in c["output"]]
    rep.step("Kostenzeile »[%s: …]« unter dem Aufruf: %s" % (COST_LINE, ("fehlt bei " + ", ".join(missing)) if missing else "bei allen"))


def view_and_sources(rep, chat, text, sources=True):
    every = all_answers(chat)
    drawn = bool(VIEW.search(text) or VIEW.search(every))
    rep.check("Ansicht in der Antwort", "```brain-ansicht", "ja" if drawn else "nein", drawn, component="model")
    if sources:
        listed = bool(SOURCES.search(text))
        rep.check("Quellen am Ende", "»Quellen«", "ja" if listed else "nein", listed, component="model")


def p_kompakt(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    evidence(rep, chat)
    notes(rep, chat)
    skill_loaded(rep, chat, "tiefenrecherche")
    cost_card(rep, chat, "Tiefenrecherche", ("Umfang wählen", "Kompakt", "Ausführlich", "Abbrechen"))
    calls = task_calls(chat)
    show_calls(rep, calls)
    mine = [c for c in calls if c["agent"] == AGENT]
    rep.check("Unter-Agenten rechercheur", "1 bis 4, gleichzeitig", "%d" % len(mine), 1 <= len(mine) <= 4, component="model")
    budget_ok(rep, mine, "rechercheur")
    data, why = read_json(result_file())
    rep.check(".opencode/work/tiefe/ergebnis.json", "da, JSON mit Teilfragen und Quellen",
              why or ("ja" if data.get("teilfragen") and data.get("quellen") else "ohne Teilfragen oder Quellen"),
              bool(data) and bool(data.get("teilfragen")) and bool(data.get("quellen")), component="model")
    view_and_sources(rep, chat, text)
    kids = [s for s in children(chat) if (s.get("agent") or "") == AGENT]
    used = sorted({m for s in kids for m in models(s["id"])})
    want = chat_model_key(fall).split("-")[0]
    rep.check("Modell des Rechercheurs", "das des Chats (%s)" % want, ", ".join(used) or "keins", bool(used) and all(want in m for m in used), component="app")
    web = [c["name"] for s in kids for t in M.turns(s["id"]) for c in M.tool_calls(t) if c["name"] in WEB_TOOLS]
    rep.step("Web-Aufrufe des Rechercheurs: %d (die Frage sagt »ohne Web«)" % len(web))
    for s in kids:
        rep.step("Kosten des Rechercheurs laut opencode: %.3f $" % float(s.get("cost") or 0))
    listed = subagents(app, chat)
    names = ["%s (%s)" % (s.get("name"), s.get("state")) for s in listed]
    rep.check("Liste »Unter-Agenten«", "»Rechercheur« fertig", ", ".join(names) or "leer",
              any(s.get("name") == "Rechercheur" and s.get("state") == "done" for s in listed), component="app")
    return {"chat": chat, "unteragenten": names, "ergebnis": bool(data)}


REFUSED = re.compile(r"^\s*Fehler: .*Diese Inhalte würden in der Ansicht fehlen", re.S)  # tiefe.py part_problem, plugin 0.36.47
INTERNAL = re.compile(r"(?:teil-\d+|ergebnis|gremium)\.json|\.opencode[/\\]+work", re.I)


def notes(rep, chat):
    """Noted, never judged: whether tiefe.py refused a helper's file of another form and what the model did
    then, how full the view is, and a working file among the »Quellen« (win-test, Beta 304 and 305)."""
    outs = [part_output(p.get("state") or {}) for t in M.turns(chat) for m in t["assistant"] for p in M.parts(m)
            if p.get("type") == "tool" and "tiefe.py" in json.dumps((p.get("state") or {}).get("input") or {}, ensure_ascii=False)]
    refused = [re.sub(r"\s+", " ", o)[:300] for o in outs if REFUSED.search(o)]
    views = [valid(b.strip())[0] for b in BLOCK.findall(all_answers(chat))]
    full = [", ".join("%s %d" % (n, len(d.get("rows") or [])) for n, d in (v.get("data") or {}).items() if isinstance(d, dict)) if v else "kein gültiges JSON" for v in views]
    text = re.sub(r"```.*?```", "", all_answers(chat), flags=re.S)
    listed = INTERNAL.findall(text[text.rfind("Quellen"):]) if "Quellen" in text else []
    rep.step("TEIL: von tiefe.py zurückgewiesen %s · Ansichten: %s · interne Datei unter »Quellen«: %s" % (
        "%d Mal: %s" % (len(refused), runner.mask(refused[0])) if refused else "nein", " | ".join(full) or "keine", ", ".join(listed) or "nein"))


BLOCK = re.compile(r"```[ \t]*brain-ansicht[^\n]*\n(.*?)```", re.S)
ASKED_AGAIN = "The view (brain-ansicht) in your last answer cannot be shown"  # setup/board_chat.go, the repair round
TOKEN = re.compile(r'"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|\b(?:true|false|null)\b')


def tokens(text):
    """Every text, number and key of a page in its order, without the brackets."""
    return [json.loads(t) for t in TOKEN.findall(text)]


def shape(value):
    """The nesting alone: the keys and how many entries each list has."""
    if isinstance(value, dict):
        return {k: shape(v) for k, v in value.items()}
    return [shape(v) for v in value] if isinstance(value, list) else None


def boards_of(app, chat):
    """The views of the chat as the app shows them (ok, board), waited for while it checks them."""
    end, got = time.time() + 25, []
    while True:
        try:
            got = (app.call("GET", "chat/%s/boards" % urllib.parse.quote(chat, safe="")) or {}).get("boards") or []
        except RuntimeError:
            got = []
        if got and got[-1].get("ok") or time.time() > end:
            return got
        time.sleep(2)


def valid(text):
    try:
        return json.loads(text), ""
    except ValueError as error:
        return None, str(error)


def p_ansicht(app, rep, fall, job):
    """The view of a Tiefenrecherche as the model wrote it and as the app shows it (setup/board_mend.go,
    setup 0.42.16): wrong brackets are put right by the app, without a round of the model, and nothing
    but brackets changes. Without a wrong bracket the run says so; it then proves only the plain way."""
    chat = chat_of(rep, job)
    if not chat:
        return
    answered(rep, chat)
    evidence(rep, chat)
    notes(rep, chat)
    texts = [p.get("text", "") for t in M.turns(chat) for m in t["assistant"] for p in M.parts(m) if p.get("type") == "text"]
    raw = [b.strip() for x in texts for b in BLOCK.findall(x)]
    out = os.path.join(os.path.expanduser("~"), "abnahme-beweise", re.sub(r"[^A-Za-z0-9_-]", "_", str(chat)))
    os.makedirs(out, exist_ok=True)
    for n, block in enumerate(raw, 1):
        with open(os.path.join(out, "ansicht-roh-%d.txt" % n), "w", encoding="utf-8") as f:
            f.write(block)
    rep.check("Ansicht in der Antwort", "```brain-ansicht", "%d" % len(raw), bool(raw), component="model")
    if not raw:
        return {"chat": chat}
    page, why = valid(raw[0])
    again = sum(1 for m in M.messages(chat) if isinstance(m, dict) and ASKED_AGAIN in json.dumps(m, ensure_ascii=False))
    views = boards_of(app, chat)
    with open(os.path.join(out, "ansicht-app.json"), "w", encoding="utf-8") as f:
        json.dump(views, f, ensure_ascii=False, indent=1)
    rep.step("KLAMMER: Rohantwort %s (%d Zeichen) · Ansicht in der App %s · vom Modell nachgebessert %s" % (
        "gültiges JSON" if page is not None else "KEIN gültiges JSON: " + why, len(raw[0]),
        "sichtbar" if views and views[-1].get("ok") else "fehlt", "%d Mal" % again if again else "nein"))
    shown = views[0].get("board") if views and views[0].get("ok") else None
    rep.check("Ansicht in der App", "wird gezeigt", "ja" if shown else (views[0].get("fixing") and "wird korrigiert" or "nein") if views else "keine", bool(shown), component="app")
    rep.check("Nachbesserung durch das Modell", "keine", "%d" % again, again == 0, component="app")
    if not shown:
        return {"chat": chat, "roh": page is not None}
    rep.check("Texte und Zahlen der Ansicht", "alle wie in der Rohantwort, gleiche Folge", "%d von %d" % (
        len(tokens(json.dumps(shown, ensure_ascii=False))), len(tokens(raw[0]))),
        tokens(json.dumps(shown, ensure_ascii=False)) == tokens(raw[0]), component="app")
    # where a value belongs: the program printed the page the model copied
    printed = [valid(b.strip())[0] for t in M.turns(chat) for m in t["assistant"] for p in M.parts(m) if p.get("type") == "tool"
               for b in BLOCK.findall(part_output(p.get("state") or {}))]
    source = next((p for p in reversed(printed) if p), None)
    if page is not None:
        rep.check("Aufbau der Ansicht", "wie die Rohantwort", "gleich" if shape(shown) == shape(page) else "anders", shape(shown) == shape(page), component="app")
    elif source is not None:
        rep.check("Aufbau der Ansicht", "wie tiefe.py sie ausgab", "gleich" if shape(shown) == shape(source) else "anders", shape(shown) == shape(source), component="app")
    else:
        rep.step("Aufbau nicht vergleichbar: keine Ausgabe von tiefe.py im Chat")
    if source is not None:
        rep.step("Ansicht der App gegen die Ausgabe von tiefe.py: %s" % ("gleich" if shown == source else "Texte vom Modell geändert"))
    return {"chat": chat, "roh": page is not None, "nachgebessert": again}


def p_abbrechen(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    evidence(rep, chat)
    cost_card(rep, chat, "Tiefenrecherche", ("Umfang wählen", "Abbrechen"))
    calls = task_calls(chat)
    show_calls(rep, calls)
    rep.check("Unter-Agent rechercheur", "keiner", "%d" % len([c for c in calls if c["agent"] == AGENT]),
              not [c for c in calls if c["agent"] == AGENT], component="model")
    rep.check("ergebnis.json", "keine", "da" if os.path.exists(result_file()) else "keine", not os.path.exists(result_file()), component="model")
    kids = children(chat)
    rep.check("Sitzungen von Unter-Agenten", "keine", "%d" % len(kids), not kids, component="model")
    rep.step("Antwort: %s" % runner.mask(text[:200]))
    return {"chat": chat}


def p_gremium(app, rep, fall, job):
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    evidence(rep, chat)
    notes(rep, chat)
    skill_loaded(rep, chat, "gremium")
    cost_card(rep, chat, "Expertengremium", ("Starten", "Abbrechen"))
    calls = task_calls(chat)
    show_calls(rep, calls)
    panel = [c for c in calls if c["agent"].startswith(EXPERT)]
    together = {}
    for c in panel:
        together.setdefault(c["message"], []).append(c)
    most = max((len(v) for v in together.values()), default=0)
    rep.check("Experten parallel", "mindestens zwei task-Aufrufe in einem Schritt", "%d in einem, %d insgesamt" % (most, len(panel)), most >= 2, component="model")
    own = EXPERT + chat_model_key(fall)
    rep.check("Kein Experte mit dem Chatmodell", "kein %s" % own, "aufgerufen" if any(c["agent"] == own for c in panel) else "keiner",
              not any(c["agent"] == own for c in panel), component="model")
    budget_ok(rep, panel, "die Experten")
    data, why = read_json(panel_file())
    rep.check(".opencode/work/tiefe/gremium.json", "da, JSON mit Empfehlung und Meinungen",
              why or ("ja" if data.get("empfehlung") and data.get("meinungen") else "ohne Empfehlung oder Meinungen"),
              bool(data) and bool(data.get("empfehlung")) and bool(data.get("meinungen")), component="model")
    view_and_sources(rep, chat, text, sources=False)
    wrong = []
    for s in children(chat):
        agent = s.get("agent") or ""
        if not agent.startswith(EXPERT):
            continue
        family = agent[len(EXPERT):].split("-")[0]
        used = sorted(set(models(s["id"])))
        rep.step("%s: %s" % (agent, ", ".join(used) or "kein Modell"))
        if not used or not all(family in m for m in used):
            wrong.append(agent)
    rep.check("Modell je Experte", "das seines Agenten", ", ".join(wrong) or "alle", bool(panel) and not wrong, component="app")
    listed = subagents(app, chat)
    names = ["%s (%s)" % (s.get("name"), s.get("state")) for s in listed]
    rep.check("Liste »Unter-Agenten«", "»Gremium: …« je Experte", ", ".join(names) or "leer",
              sum(1 for s in listed if str(s.get("name") or "").startswith("Gremium: ")) >= 2, component="app")
    return {"chat": chat, "experten": [c["agent"] for c in panel], "unteragenten": names}


def p_fenster(app, rep, fall, job):
    """After »Beendete entfernen« in the window: the list is empty, the helper's session is gone, the
    chat keeps its answer and the task call with the helper's result."""
    chat = chat_of(rep, job)
    if not chat:
        return
    text = answered(rep, chat)
    evidence(rep, chat)
    notes(rep, chat)
    calls = [c for c in task_calls(chat) if c["agent"] == AGENT]
    show_calls(rep, calls)
    rep.check("Unter-Agent rechercheur", "lief", "%d" % len(calls), bool(calls), component="model")
    listed = subagents(app, chat)
    names = ["%s (%s)" % (s.get("name"), s.get("state")) for s in listed]
    rep.check("Liste nach »Beendete entfernen«", "leer", ", ".join(names) or "leer", not listed, component="app")
    kids = [s for s in children(chat) if (s.get("agent") or "") == AGENT]
    rep.check("Sitzung des Rechercheurs", "entfernt", "%d da" % len(kids) if kids else "entfernt", not kids, component="app")
    kept = bool(text.strip()) and any(c["output"] for c in calls)
    rep.check("Antwort und Ergebnis im Chat", "bleiben", "da" if kept else "fehlt", kept, component="app")
    return {"chat": chat, "unteragenten": names}
