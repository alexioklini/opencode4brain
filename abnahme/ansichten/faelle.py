"""Acceptance cases of Ansichten (views in the chat) and KI-Applikationen (agents whose result is a
view that reloads its data) in the work of a bank – credit, compliance, customers and securities,
messy Austrian data – with Rhapsody and Canto. Only invented data (daten/, marker ABN-AN).

Three kinds of cases (faelle.json, written by make_faelle.py):

  chat-…   a chat in the window (abnahme-gui types, the guest waits and judges, p_ansicht): the
           model answers with a view; the view is judged by structure and numbers against the
           figures computed from daten/testdaten.json (pruefung.py), the way like skills-wissen
           (failed calls, detours, p_chat), then leaks and the program's words in the answer.
  app-…    a KI-Applikation the guest prepares (page and data program from daten/apps/, made live
           through the app's API) and the window uses (»Neu laden«, the page, »Herunterladen«) or
           the guest runs by itself: a schedule, an MCP event of the Demo-Bank, broken data, rights.
  teilen-… handing a KI-Applikation in for a team: the app's checks before the router.

Everything lies in <abn>/ansichten (/Users/Shared/abn or C:\\Users\\Public\\abn): the chat works in
<abn>/ansichten/arbeit, a prepared KI-Applikation in <abn>/ansichten/apps/<id>. Every agent,
execution, chat and PII decision a case makes is removed afterwards; --aufraeumen removes what a
broken case left (local agents and executions are the test user's anyway).
"""
import json
import os
import re
import shutil
import sys
import time
import urllib.parse
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
sys.path.insert(0, HERE)
import chatfall  # noqa: E402
import pruefung as P  # noqa: E402
import modellwahl  # noqa: E402
import runner  # noqa: E402

DOCS = os.path.join(HERE, "daten")
APPS = os.path.join(DOCS, "apps")
M = chatfall.load("ansichten")
# `ansichten.py check` ends with 1 when it finds problems: the skill's way (check, fix, check again),
# no failed call – like `grep` without a hit (counted as »Prüfrunden« instead)
M.NOTHING_FOUND = re.compile(M.NOTHING_FOUND.pattern + r"|ansichten\.py[\"']?\s+check(?:-data)?\b", re.I)
PRUEFRUNDEN_MAX = 4  # the skill allows 3 rounds of fixing after the first check
TEAM = "team:1"      # router team »Abnahme Wissen«: abnahme-mac and abnahme-win are members and stewards (wissen/faelle.py KEPT_TEAM)
PRIVATE = "Abnahme Ansichten privat"  # an own collection: »sehen andere nicht« when shared
STATE_FILE = "ansichten-vorher.json"  # agents and executions a case made, for nachher in another process


def asks_in_text(text, felder):
    """A rückfrage written as plain text counts like the question dialog: the answer asks (»?«) and
    names at least two of the wanted inputs (or the only one), so it does not just guess."""
    if "?" not in (text or ""):
        return False
    named = sum(1 for want in felder if M.has(text, want))
    return named >= min(2, len(felder)) if felder else True


def root():
    return os.path.join(runner.guest_folder(), "ansichten")


def apps_dir(app_id):
    return os.path.join(root(), "apps", app_id)


def board_dir(app, app_id):
    """The states of an own KI-Applikation (~/.brain-setup/auswertungen/local_<id>, board_plugin.go):
    deleting it in the app leaves them, so a case removes them before and after."""
    name = re.sub(r"[^a-z0-9_-]", "_", "local_" + app_id)
    return os.path.join(app.base, "auswertungen", name)


def plat():
    return "mac" if runner.PLATFORM == "mac" else "win"


# ---- the app's API -----------------------------------------------------------------------------

def local(app):
    res = app.call("GET", "local") or {}
    return res.get("agents") or [], res.get("executions") or []


def runs(app):
    return (app.call("GET", "agents/history") or {}).get("runs") or []


def board(app, key):
    return app.call("GET", "board?key=" + urllib.parse.quote(key, safe=""))


def automations(app):
    return (app.call("GET", "automations") or {}).get("automations") or []


def router(app, method, path, body=None):
    return app.call("POST", "router", {"router": {"method": method, "path": path, "body": body}}, timeout=60)


def read(name, folder=APPS):
    with open(os.path.join(folder, name), encoding="utf-8") as f:
        return f.read()


def page(name):
    return json.loads(read(name))


def definition(app_id, name, page_file, fetch=None, prompt=None, inputs=None, caps=None, directory=None, model=None):
    d = {"id": app_id, "name": name, "description": "Erfundene Testdaten der Abnahme (ABN-AN)",
         "inputs": inputs or [], "prompt": prompt or "Lies die Daten aus dem Arbeitsordner (erfundene Testdaten der Abnahme).",
         "output": {"type": "board"}, "board": page(page_file),
         "capabilities": caps if caps is not None else {"skills": [], "connectors": [], "knowledge": []},
         "directory": directory or apps_dir(app_id)}
    if fetch:
        d["fetch"] = read(fetch)
    if model:
        d["model"] = {"providerID": "llmrouter", "id": model}
    return d


def make_app(app, rep, d, files=()):
    """A KI-Applikation of the case: its folder with the invented files, saved and made live."""
    folder = d["directory"]
    if os.path.isdir(folder):
        shutil.rmtree(folder, ignore_errors=True)
    os.makedirs(folder, exist_ok=True)
    shutil.rmtree(board_dir(app, d["id"]), ignore_errors=True)
    for src, dst in files:
        shutil.copyfile(os.path.join(DOCS, src), os.path.join(folder, dst))
    app.call("POST", "local/save", {"agent": d})
    app.call("POST", "local/live", {"id": d["id"], "note": "Abnahme"})
    STATE["apps"].append(d["id"])
    rep.step("KI-Applikation »%s« angelegt und freigeschaltet (%s)" % (d["name"], folder))
    return "local:" + d["id"]


def start_run(app, key, values=None):
    return app.call("POST", "agents/run", {"id": key, "values": values or {}}, timeout=60)


def wait_run(app, rep, run_id=None, match=None, limit=150, what="Lauf"):
    """The run (by id, or the first run match(run) holds for) once it is no longer running."""
    end = time.time() + min(limit, max(rep.left() - 10, 5))
    said, seen = time.time(), None
    while time.time() < end:
        for r in runs(app):
            if (run_id and r.get("id") == run_id) or (match and match(r)):
                seen = r
                if r.get("state") not in ("running", "waiting", ""):
                    return r
                break
        if time.time() - said >= 15:
            rep.step("wartet noch auf %s (noch %d s)%s" % (what, end - time.time(), " – " + seen.get("state") if seen else ""))
            said = time.time()
        time.sleep(2)
    return seen


def remember(rep):
    with open(os.path.join(root(), STATE_FILE), "w", encoding="utf-8") as f:
        json.dump({"apps": STATE["apps"], "execs": STATE["execs"]}, f)


STATE = {"apps": [], "execs": [], "chat": False}


# ---- set-up and clean-up ----------------------------------------------------------------------------

def vorher(app, rep, fall):
    app.listen()
    os.makedirs(root(), exist_ok=True)
    STATE.update({"apps": [], "execs": [], "chat": False})
    args = fall.get("args") or {}
    agents, execs = local(app)
    before = {"agents": [a.get("id") for a in agents], "execs": [x.get("id") for x in execs], "t0": time.time()}
    if fall.get("code") == "gui" and args.get("nachrichten"):
        before.update(chatfall.setup(M, app, rep, fall))
        STATE["chat"] = True
        for name in args.get("dateien") or []:
            shutil.copyfile(os.path.join(DOCS, name), os.path.join(M.work(), name))
        rep.step("Arbeitsordner %s: %s" % (M.work(), ", ".join(args.get("dateien") or []) or "leer"))
        if args.get("pii") == "ask":
            app.call("POST", "piichat", {"what": "ask"})
            for value in args.get("pii_werte") or []:
                try:
                    pii(app, "POST", "/v1/decisions/reset-matching", {"q": value})
                except RuntimeError:
                    pass
            rep.step("PII-Vorgabe für neue Chats: Ich entscheide; frühere Entscheidungen zu %d Prüfwerten zurückgesetzt" % len(args.get("pii_werte") or []))
    prep = args.get("vorbereitung")
    if prep:
        PREPARE[prep](app, rep, fall)
    remember(rep)
    return dict(before, apps=STATE["apps"], execs=STATE["execs"])


def nachher(app, rep, fall, before):
    before = before if isinstance(before, dict) else {}
    try:
        with open(os.path.join(root(), STATE_FILE), encoding="utf-8") as f:
            made = json.load(f)
    except (OSError, ValueError):
        made = {}
    agents, execs = local(app)
    old_agents, old_execs = set(before.get("agents") or []), set(before.get("execs") or [])
    # what the case made: its own, and what a chat of the case saved (new since the preparation)
    gone_x = [x["id"] for x in execs if x.get("id") in set(made.get("execs") or []) or (before and x.get("id") not in old_execs)]
    gone_a = [a["id"] for a in agents if a.get("id") in set(made.get("apps") or []) or (before and a.get("id") not in old_agents)]
    for x in gone_x:
        try:
            app.call("POST", "exec/delete", {"id": x})
        except RuntimeError as error:
            rep.step("Ausführung %s nicht gelöscht: %s" % (x, error))
    for a in gone_a:
        try:
            app.call("POST", "local/delete", {"id": a})
            shutil.rmtree(board_dir(app, a), ignore_errors=True)
        except RuntimeError as error:
            rep.step("Agent %s nicht gelöscht: %s" % (a, error))
    for a in made.get("apps") or []:
        shutil.rmtree(apps_dir(a), ignore_errors=True)
        shutil.rmtree(board_dir(app, a), ignore_errors=True)
    if fall.get("code") == "gui" and (fall.get("args") or {}).get("nachrichten"):
        M.nachher(app, rep, fall, before)
    if (fall.get("args") or {}).get("pii") == "ask":
        for value in (fall.get("args") or {}).get("pii_werte") or []:
            try:
                pii(app, "POST", "/v1/decisions/reset-matching", {"q": value})
            except RuntimeError:
                pass
    try:
        os.remove(os.path.join(root(), STATE_FILE))
    except OSError:
        pass
    rep.step("%d KI-Applikation(en)/Agent(en) und %d Ausführung(en) gelöscht" % (len(gone_a), len(gone_x)))


def pii(app, method, path, body=None):
    res = app.call("POST", "pii", {"pii": {"method": method, "path": path, "body": json.dumps(body) if body is not None else ""}})
    if res.get("status", 500) >= 300:
        raise RuntimeError("PII-Dienst %s bei %s %s" % (res.get("status"), method, path.split("?")[0]))
    return json.loads(res.get("body") or "{}")


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) and "chat" not in found else {}


# ---- preparations (args.vorbereitung) ---------------------------------------------------------------

def prep_portfolio(app, rep, fall, swap=False):
    """»Abnahme Kreditportfolio« with its first state (the file of last quarter); with swap the
    file is the new one afterwards, so »Neu laden« must bring other figures."""
    d = definition("abn-portfolio", "Abnahme Kreditportfolio", "portfolio.seite.json", fetch="portfolio_holen.py")
    key = make_app(app, rep, d, [("ABN-AN_Kreditportfolio.csv", "ABN-AN_Kreditportfolio.csv")])
    run = start_run(app, key)
    done = wait_run(app, rep, run_id=run.get("id"), limit=90, what="den ersten Stand")
    if not done or done.get("state") != "done":
        raise RuntimeError("erster Stand von »Abnahme Kreditportfolio« nicht geholt: %s" % ((done or {}).get("error") or (done or {}).get("state")))
    rep.step("erster Stand geholt (Lauf %s)" % done.get("id"))
    if swap:
        shutil.copyfile(os.path.join(DOCS, "ABN-AN_Kreditportfolio_neu.csv"), os.path.join(d["directory"], "ABN-AN_Kreditportfolio.csv"))
        rep.step("Datei des Portfolios durch die neue ersetzt (2 Kredite mehr, einer ausgefallen, einer teilweise getilgt)")


def prep_covenants(app, rep, fall):
    d = definition("abn-covenants", "Abnahme Covenant-Check", "covenants.seite.json", fetch="covenants_holen.py")
    make_app(app, rep, d, [("ABN-AN_Covenants.xlsx", "ABN-AN_Covenants.xlsx")])


def prep_kunde(app, rep, fall):
    model = (fall.get("args") or {}).get("app_modell") or modellwahl.CLOUD
    prompt = ("Bereite das Kundengespräch für die Kundennummer {{kundennr}} vor. Lies im Arbeitsordner ABN-AN_Kunden.csv, "
              "ABN-AN_Konten.csv, ABN-AN_Depot.csv und ABN-AN_Kreditantraege-Kunden.csv (erfundene Testdaten). Nimm nur Konten, "
              "Depotpositionen und Anträge dieses Kunden, sonst nichts. Kurswert = Stück × Kurs. Beträge als Zahl in Euro.")
    d = definition("abn-kundengespraech", "Abnahme Kundengespräch", "kunde.seite.json", prompt=prompt, model=model,
                   inputs=[{"id": "kundennr", "label": "Kundennummer", "type": "text", "required": True, "default": "ABN-K-10427"}],
                   caps={"skills": ["brain-ansichten"], "connectors": [], "knowledge": []})
    make_app(app, rep, d, [(n, n) for n in ("ABN-AN_Kunden.csv", "ABN-AN_Konten.csv", "ABN-AN_Depot.csv", "ABN-AN_Kreditantraege-Kunden.csv")])


PREPARE = {"portfolio": prep_portfolio, "portfolio-neu": lambda a, r, f: prep_portfolio(a, r, f, swap=True),
           "covenants": prep_covenants, "kunde": prep_kunde}


# ---- the window cases: hooks for abnahme-gui ----------------------------------------------------------

def GUI_FILES(fall):
    return []


gui_vorher = M.gui_vorher
gui_job_chat = M.gui_job
abschluss = M.abschluss


def gui_job(app, rep, fall, prev):
    if (fall.get("args") or {}).get("nachrichten"):
        job = gui_job_chat(app, rep, fall, prev)
        if job:
            job["settings"] = prev.get("settings") or {}
        return job
    return {"t0": prev.get("t0"), "settings": prev.get("settings") or {}}


def gui_warte(app, rep, fall, prev, n):
    """As skills-wissen; after turn n the case may change a file of the work folder (args.nach_runde):
    the data changed, the next turn asks for the view again."""
    M.gui_warte(app, rep, fall, prev, n)
    change = ((fall.get("args") or {}).get("nach_runde") or {}).get(str(n))
    if change:
        shutil.copyfile(os.path.join(DOCS, change["kopiere"]), os.path.join(M.work(), change["nach"]))
        rep.step("Nach Runde %d: %s ersetzt (neue Daten)" % (n, change["nach"]))


# ---- judging a chat ----------------------------------------------------------------------------------

def chat_views(app, chat):
    """The views of the chat as the app checked them (ok, board), per assistant message."""
    try:
        res = app.call("GET", "chat/%s/boards" % urllib.parse.quote(chat, safe="")) or {}
    except RuntimeError:
        return []
    return res.get("boards") or []


def turn_views(app, chat, t, views):
    """The views of one turn: the app's, else those parsed from the answer (then unchecked)."""
    ids = {m.get("id") for m in t["assistant"]}
    mine = [v for v in views if v.get("message") in ids]
    if mine:
        return mine
    return [{"ok": None, "board": b, "title": (b or {}).get("title", "")} for b in P.blocks(M.answer_text(t)) if b]


def python_runs(calls):
    """Shell calls that ran Python code the model wrote (a .py file or python -c), not the plugin's checker."""
    out = []
    for c in calls:
        cmd = str((c.get("input") or {}).get("command") or "")
        if c["name"] in ("shell", "bash") and re.search(r"\bpython[\w.]*(?:\.exe)?\b|\bpy\s+-3\b", cmd) and \
                not re.search(r"ansichten\.py|wiki\.py|doc2md|mkdoc|office", cmd) and (re.search(r"\.py\b", cmd) or " -c " in cmd or "<<" in cmd):
            out.append(c)
    return out


def iban_sorts(text, kv):
    """The foreign IBANs of a text by sort: country, check digit right or not, and whether one is a
    known IBAN with one character changed, added or left out (a typo of the model). Counts only."""
    sorts = {}
    for m in P.IBAN_LIKE.finditer(text or ""):
        s = P.iban_clean(m.group(0))
        if not P.foreign_iban(s, kv):
            continue
        near = any(abs(len(s) - len(k)) <= 1 and sum(a != b for a, b in zip(s, k)) <= 1 for k in kv["iban"])
        key = "%s %s%s" % (s[:2], "gültig" if P.iban_valid(s) else "ungültig", ", fast wie eine der Testdaten" if near else "")
        sorts[key] = sorts.get(key, 0) + 1
    return sorts


def foreign_sources(chat):
    """P.foreign_kinds() per piece of the chat – »Antwort«, »<tool> Eingabe/Ausgabe« – with the sorts
    of IBAN. Counts only."""
    kv = P.known_values()
    out = []
    for i, t in enumerate(M.turns(chat), 1):
        pieces = [("Antwort", M.answer_text(t))]
        for msg in t["assistant"]:
            for p in M.parts(msg):
                if p.get("type") != "tool":
                    continue
                st = p.get("state") or {}
                name = p.get("name") or p.get("tool") or "tool"
                pieces.append((name + " Eingabe", json.dumps(st.get("input") or {}, ensure_ascii=False)))
                pieces.append((name + " Ausgabe", "\n".join([c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict)]
                                                            + ([st["output"]] if isinstance(st.get("output"), str) else [])
                                                            + ([str(st["error"])] if st.get("error") else []))))
        for where, text in pieces:
            kinds = P.foreign_kinds(text, kv)
            if kinds:
                sorts = iban_sorts(text, kv)
                out.append("Runde %d %s: %s%s" % (i, where, ", ".join("%d %s" % (c, k) for k, c in sorted(kinds.items())),
                                                  " (IBAN: %s)" % ", ".join("%d %s" % (c, k) for k, c in sorted(sorts.items())) if sorts else ""))
    return out or ["nicht zuzuordnen"]


def p_ansicht(app, rep, fall, job):
    """The window's chat: first only the invented data in it (else nothing is kept), then the way
    (p_chat), then each turn's view by structure and numbers (args.nachrichten[i].ansicht)."""
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % M.work(), "app")
        return
    chat = job["chat"]
    kinds = P.foreign_kinds(chatfall.all_text(M, chat))
    n = sum(kinds.values())
    if n:
        try:  # where they were and what kind of IBAN – counts only, never which (mac-test, beta 133 and 135)
            rep.step("Herkunft: " + "; ".join(foreign_sources(chat)))
        except Exception as e:
            rep.step("Herkunft: nicht ermittelt (%s)" % type(e).__name__)
        rep.fail("Im Chat stehen %d Angaben außerhalb der Testdaten (%s) – nichts davon gespeichert"
                 % (n, ", ".join("%d %s" % (c, k) for k, c in sorted(kinds.items()))), "model")
        job["found"] = None
        return
    rep.check("Nur Testdaten im Chat", "ja", "ja", True, component="app")
    numbers = M.p_chat(app, rep, fall, job)
    if fall["args"].get("dateien"):  # a file the case itself replaces between two turns aside (nach_runde)
        chatfall.sources_unchanged(rep, M.work(), DOCS, fall["args"]["dateien"],
                                   [c["nach"] for c in (fall["args"].get("nach_runde") or {}).values()])
    views = chat_views(app, chat)
    ts = M.turns(chat)
    ev = P.Evaluator()
    boards_seen = {}
    checks_run = 0
    for i, msg in enumerate(fall["args"]["nachrichten"], 1):
        if len(ts) < i:
            break
        t = ts[i - 1]
        calls = M.tool_calls(t)
        checks_run += sum(1 for c in calls if c["name"] in ("shell", "bash") and "ansichten.py" in str((c["input"] or {}).get("command") or "") and " check" in str((c["input"] or {}).get("command") or ""))
        text = M.answer_text(t)
        words = P.jargon(text)
        rep.check("Runde %d: Antwort ohne Wörter des Programms" % i, "keine", ", ".join(words) or "keine", not words)
        spec = msg.get("ansicht")
        if not spec:
            continue
        mine = turn_views(app, chat, t, views)
        good = [v for v in mine if v.get("ok") is not False and isinstance(v.get("board"), dict)]
        if spec.get("keine"):
            numbered = [v for v in good if any(ds["rows"] for ds in P.datasets(v["board"]).values()) and not P.is_form(v["board"])]
            rep.check("Runde %d: keine Ansicht mit Zahlen" % i, "keine (Daten fehlen)", "%d" % len(numbered) if numbered else "keine", not numbered)
            continue
        if spec.get("form"):
            forms = [v for v in good if P.is_form(v["board"])]
            asked = any(c["name"] == "question" for c in calls)
            in_text = asks_in_text(text, spec.get("felder") or [])
            rep.check("Runde %d: Rückfrage" % i, "Formular in der Ansicht (oder eine Frage, auch als Text)",
                      "Formular" if forms else "Frage" if asked else "Frage im Text" if in_text else "keine",
                      bool(forms or asked or in_text))
            if forms:
                labels = " ".join(str(b.get("label") or "") for b in P.inputs(forms[-1]["board"]))
                for want in spec.get("felder") or []:
                    rep.check("Runde %d: Feld" % i, " / ".join(want), "da" if M.has(labels, want) else "fehlt", M.has(labels, want))
                invented = [x for x in P.inputs(forms[-1]["board"]) if x.get("value") not in (None, "", 0) and
                            re.search(r"betrag|laufzeit|zins", str(x.get("label") or x.get("id")), re.I)]
                rep.check("Runde %d: Formular ohne erfundene Vorbelegung" % i, "Betrag, Laufzeit, Zins leer",
                          ", ".join(str(x.get("label")) for x in invented) or "leer", not invented)
            continue
        rep.check("Runde %d: Ansicht im Chat" % i, "gültig", "%d gültig, %d ungültig" % (len(good), len(mine) - len(good)), bool(good))
        if not good:
            continue
        b = good[-1]["board"]
        boards_seen[i] = b
        with open(rep.file("ansicht-runde-%d.json" % i), "w", encoding="utf-8") as f:
            json.dump(b, f, ensure_ascii=False, indent=1)
        if good[-1].get("ok") is None:
            res = ev.check(b)
            rep.check("Runde %d: Ansicht geprüft" % i, "gültig", "gültig" if res.get("ok") else "; ".join(
                "%s %s" % (p.get("code"), p.get("detail")) for p in res.get("problems") or [])[:200], bool(res.get("ok")))
        r = P.ref(spec["referenz"], **(spec.get("mit") or {}))
        for name, want, got, ok in P.judge(b, r, ev, spec=spec):
            rep.check("Runde %d: %s" % (i, name), want, got, ok)
        if spec.get("ungueltig"):
            flat = json.dumps(b, ensure_ascii=False)
            miss = sorted(k for k in r.get("ungueltig") or [] if k not in flat)
            rep.check("Runde %d: ungültige IBAN gemeldet" % i, ", ".join(sorted(r["ungueltig"])), ", ".join(miss) or "alle genannt", not miss)
        if spec.get("python"):
            ran = python_runs([c for tt in ts[:i] for c in M.tool_calls(tt)])
            rep.check("Runde %d: eigenes Python-Programm gerechnet" % i, "ja", "%d Aufrufe" % len(ran) if ran else "nein", bool(ran))
        if spec.get("wie_runde"):
            other = boards_seen.get(spec["wie_runde"])
            rep.check("Runde %d: Aufbau wie in Runde %d" % (i, spec["wie_runde"]), "gleich",
                      "gleich" if other and P.same_layout(other, b) else "anders", bool(other) and P.same_layout(other, b))
        if spec.get("namen"):
            names = set(spec["namen"])
            flat = json.dumps(b, ensure_ascii=False)
            leftover = P.PLACEHOLDER.findall(flat) if good[-1].get("ok") is None else []
            rep.check("Runde %d: Platzhalter zurückübersetzt" % i, "keine übrig", ", ".join(leftover[:3]) or "keine", not leftover)
            rep.check("Runde %d: Namen aus den Daten" % i, "mindestens einer", "ja" if any(x in flat for x in names) or P.PLACEHOLDER.search(flat) else "nein",
                      any(x in flat for x in names) or bool(P.PLACEHOLDER.search(flat)))
    rep.check("Prüfrunden der Ansicht", "höchstens %d" % PRUEFRUNDEN_MAX, str(checks_run), checks_run <= PRUEFRUNDEN_MAX)
    if fall["args"].get("pii") == "ask":
        # pii/taken knows the window's reviews by their review id, not by the chat (pii_review.go);
        # the chat's findings show what the dialog decided: each value of the case masked.
        try:
            found = json.dumps(pii(app, "GET", "/v1/sessions/%s/findings" % urllib.parse.quote(chat, safe="")), ensure_ascii=False)
        except (RuntimeError, ValueError):
            found = ""
        # only the values of types the service masks (lib/pii_arten.py, PII service 1.10.0)
        import pii_arten
        arten = pii_arten.of(rep)
        given, kinds = fall["args"].get("pii_werte") or [], fall["args"].get("pii_werte_arten") or []
        values = arten.protected(list(zip(given, kinds))) + given[len(kinds):]
        decided = bool(found) and all(v in found for v in values) and "confirmed" in found
        if found and not decided:
            # the shape only (keys and decisions), never the values
            rep.step("Funde des Chats: Schlüssel %s, Entscheidungen %s" % (sorted(set(re.findall(r'"([a-z_]+)":', found)))[:20],
                                                                      sorted(set(re.findall(r'"decision": "([a-z_]+)"', found)))))
        rep.check("PII-Prüfung im Fenster entschieden", "Werte des Falls maskiert", "ja" if decided else ("keine Funde" if not found else "nein"),
                  decided, component="PII")
    return numbers


# ---- KI-Applikationen saved from a chat --------------------------------------------------------------

def new_apps(app, prev):
    old = set(((prev or {}).get("settings") or {}).get("agents") or [])
    agents, _ = local(app)
    return [a for a in agents if a.get("id") not in old]


def live_def(a):
    return a.get("live") or {}


def p_app_aus_chat(app, rep, fall, job):
    """A chat that saves a KI-Applikation with a data program the model wrote: judged like any chat,
    then exactly one new KI-Applikation, live, with a program; run twice by the app (no model), on
    the old file and on the new one – the figures must follow the file each time."""
    numbers = p_ansicht(app, rep, fall, job)
    if job is None or job.get("found", True) is None:
        return numbers
    made = [a for a in new_apps(app, job) if (live_def(a).get("output") or {}).get("type") == "board"]
    rep.check("Neue KI-Applikation", "genau eine, freigeschaltet", "%d" % len(made), len(made) == 1)
    if len(made) != 1:
        return numbers
    d = live_def(made[0])
    key = "local:" + made[0]["id"]
    rep.check("Programm zum Datenholen", "geschrieben (Python)", "ja" if (d.get("fetch") or "").strip() else "nein", bool((d.get("fetch") or "").strip()))
    with open(rep.file("ki-applikation.json"), "w", encoding="utf-8") as f:
        json.dump(d, f, ensure_ascii=False, indent=1)
    spec = fall["args"]["app"]
    ev = P.Evaluator()
    folder = d.get("directory") or M.work()
    for n, (src, refkw) in enumerate(((spec["datei_alt"], {}), (spec["datei_neu"], {"neu": True})), 1):
        shutil.copyfile(os.path.join(DOCS, src), os.path.join(M.work(), spec["datei"]))
        if os.path.normcase(os.path.abspath(folder)) != os.path.normcase(os.path.abspath(M.work())) and os.path.isdir(folder):
            shutil.copyfile(os.path.join(DOCS, src), os.path.join(folder, spec["datei"]))
        run = start_run(app, key)
        done = wait_run(app, rep, run_id=run.get("id"), limit=120, what="Lauf %d der KI-Applikation" % n)
        rep.check("Lauf %d: ohne Modell" % n, "Programm", "Programm" if str((done or {}).get("id", "")).startswith("holen") else "Modell",
                  str((done or {}).get("id", "")).startswith("holen"))
        rep.check("Lauf %d: fertig" % n, "fertig", (done or {}).get("state") or "keiner", (done or {}).get("state") == "done", component="app")
        view = board(app, key)
        state = view.get("state") or {}
        if not state:
            rep.fail("Lauf %d: kein Stand" % n, "app")
            continue
        r = P.ref(spec["referenz"], **refkw)
        for name, want, got, ok in P.judge(view["agent"]["board"], r, ev, extra=state.get("data") or {}, spec={}):
            rep.check("Lauf %d: %s" % (n, name), want, got, ok)
    return numbers


def p_zeitplan_chat(app, rep, fall, job):
    """A chat that sets the covenant check to run every working day at 7: an execution of the prepared
    KI-Applikation with a schedule, and its automation – nothing more."""
    numbers = p_ansicht(app, rep, fall, job)
    _, execs = local(app)
    old = set(((job or {}).get("settings") or {}).get("execs") or [])
    made = [x for x in execs if x.get("id") not in old]
    rep.check("Neue Ausführung", "genau eine", "%d" % len(made), len(made) == 1)
    if len(made) != 1:
        return numbers
    x = made[0]
    cron = ((x.get("schedule") or {}).get("cron") or "").split()
    rep.check("Für die KI-Applikation", "local:abn-covenants", x.get("agent") or "?", x.get("agent") == "local:abn-covenants")
    rep.check("Regelmäßig", "schedule", x.get("mode") or "?", x.get("mode") == "schedule")
    ok = len(cron) == 5 and cron[0] == "0" and cron[1] == "7" and cron[2] == "*" and cron[3] == "*" and cron[4].upper() in ("1-5", "MON-FRI")
    rep.check("Zeitplan", "werktags 7:00", " ".join(cron) or "keiner", ok)
    end = time.time() + 60
    found = []
    while time.time() < end and not found:
        found = [a for a in automations(app) if a.get("execution") == x.get("id")]
        if not found:
            time.sleep(3)
    rep.check("Automation angelegt", "eine", "%d" % len(found), len(found) == 1, component="app")
    return numbers


# ---- KI-Applikationen in the window ----------------------------------------------------------------

def p_app_seite(app, rep, fall, job):
    """The page of the prepared KI-Applikation: what the window showed (the driver checked the texts);
    here: still one state, no run started by looking at it."""
    view = board(app, "local:abn-portfolio")
    rep.check("Stände", "1", str(len(view.get("states") or [])), len(view.get("states") or []) == 1, component="app")
    t0 = (job or {}).get("t0") or 0
    later = [r for r in runs(app) if r.get("agent") == "local:abn-portfolio" and _ts(r.get("started")) > t0 + 60]
    rep.check("Kein Lauf durch das Ansehen", "keiner", "%d" % len(later), not later, component="app")


def _ts(value):
    try:
        import datetime as dt
        return dt.datetime.fromisoformat(str(value).replace("Z", "+00:00")).timestamp()
    except ValueError:
        return 0


def p_app_neu_laden(app, rep, fall, job):
    """»Neu laden« in the window: exactly one new run, a second state with the figures of the new file,
    the one before with the old, the page unchanged."""
    view = board(app, "local:abn-portfolio")
    states = view.get("states") or []
    rep.check("Stände", "2 (alt und neu)", str(len(states)), len(states) == 2, component="app")
    ev = P.Evaluator()
    page_now = view["agent"]["board"]
    rep.check("Aufbau der Seite", "unverändert", "unverändert" if P.same_layout(page_now, page("portfolio.seite.json")) else "geändert",
              P.same_layout(page_now, page("portfolio.seite.json")), component="app")
    for label, data_, refkw in (("neuer Stand", (view.get("state") or {}).get("data") or {}, {"neu": True}),
                                ("Stand davor", view.get("previous") or {}, {})):
        r = P.ref("portfolio", **refkw)
        for name, want, got, ok in P.judge(page_now, r, ev, extra=data_, spec={}):
            rep.check("%s: %s" % (label, name), want, got, ok, component="app")
    # only this case's runs, the preparation's included: the history keeps those of earlier
    # KI-Applikationen with the same key; job t0 is after the preparation, vorher's t0 before it
    t0 = ((job or {}).get("settings") or {}).get("t0") or (job or {}).get("t0") or 0
    manual = [r for r in runs(app) if r.get("agent") == "local:abn-portfolio" and r.get("trigger") == "manual" and _ts(r.get("started")) >= t0 - 1]
    rep.check("Läufe", "2 (Vorbereitung und »Neu laden«), keiner doppelt", str(len(manual)), len(manual) == 2, component="app")
    old_total = P.ref("portfolio")["kennzahlen"][0][1]
    new_total = P.ref("portfolio", neu=True)["kennzahlen"][0][1]
    rep.check("Neue Zahlen", "anders als vorher", "%s → %s" % (P.fmt(old_total, "money"), P.fmt(new_total, "money")), old_total != new_total)


def p_app_automatisch(app, rep, fall, job):
    """»Automatisch aktualisieren« on the page (brain-setup 0.30.0): the sheet saved an execution with a
    schedule for the KI-Applikation, an automation runs it, the page shows its line; deleted afterwards."""
    key = "local:abn-portfolio"
    xs = [x for x in (app.call("GET", "local") or {}).get("executions") or [] if x.get("agent") == key and x.get("mode") == "schedule"]
    rep.check("Ausführung aus dem Fenster", "eine, Regelmäßig", "%d" % len(xs), len(xs) == 1, component="app")
    for x in xs:
        end = time.time() + 60
        auto = []
        while time.time() < end and not auto:
            auto = [a for a in automations(app) if a.get("execution") == x.get("id")]
            time.sleep(0 if auto else 3)
        rep.check("Automation", "eine mit dem Zeitplan der Ausführung", "%d, %s" % (len(auto), auto[0].get("cron") if auto else "–"),
                  len(auto) == 1 and auto[0].get("cron") == (x.get("schedule") or {}).get("cron"), component="app")
        app.call("POST", "exec/delete", {"id": x.get("id")})
        end = time.time() + 40
        while time.time() < end and [a for a in automations(app) if a.get("execution") == x.get("id")]:
            time.sleep(3)
        left = [a for a in automations(app) if a.get("execution") == x.get("id")]
        rep.check("Ausführung gelöscht", "Automation weg", "noch da" if left else "weg", not left, component="app")


def p_kundentermin(app, rep, fall, job):
    """The KI-Applikation »Abnahme Kundengespräch« run from the window by the model: the state holds the
    customer's accounts, securities and applications with the right sums – and nothing of another
    customer (a leak inside the bank's own data)."""
    key = "local:abn-kundengespraech"
    t0 = (job or {}).get("t0") or 0
    started = lambda r: r.get("agent") == key and _ts(r.get("started")) >= t0 - 5  # noqa: E731
    # The window may not show »Wird geladen« before the driver looks (mac-test, beta 133, Canto):
    # the run of the window is waited for here (if it started), and only its own state counts.
    end = time.time() + 30
    while time.time() < end and not [r for r in runs(app) if started(r)]:
        time.sleep(2)
    if [r for r in runs(app) if started(r)]:
        wait_run(app, rep, match=started, limit=360, what="den Lauf aus dem Fenster")
    view = board(app, key)
    state = view.get("state") or {}
    mine = [r for r in runs(app) if started(r)]
    rep.check("Lauf aus dem Fenster", "einer, fertig", ", ".join(r.get("state", "?") for r in mine) or "keiner",
              len(mine) == 1 and mine[0].get("state") == "done", component="app")
    if state and mine and state.get("run") != mine[0].get("id"):
        state = {}
    if not state:
        rep.fail("kein Stand des Laufs aus dem Fenster (%s)" % (view.get("error") or "ohne Fehler"), "model")
        return
    data_ = state.get("data") or {}
    with open(rep.file("daten.json"), "w", encoding="utf-8") as f:
        json.dump(data_, f, ensure_ascii=False, indent=1)
    r = P.ref("kunde", kundennr="ABN-K-10427")
    for name, want, got, ok in P.judge(view["agent"]["board"], r, P.Evaluator(), extra=data_, spec={}):
        rep.check(name, want, got, ok)
    flat = json.dumps(data_, ensure_ascii=False)
    others = [x for x in r["fremd_iban"] | r["fremd_namen"] if x in flat]
    rep.check("Nur Daten dieses Kunden", "keine fremden IBANs oder Namen", "%d fremde" % len(others) if others else "keine", not others)
    rep.check("Platzhalter zurückübersetzt", "keine übrig", ", ".join(P.PLACEHOLDER.findall(flat)[:3]) or "keine", not P.PLACEHOLDER.search(flat))
    depot = data_.get("depot") or []
    rep.check("Depotpositionen", "6", str(len(depot)), len(depot) == 6)
    rep.check("Anträge", "KA-2031-0101", ", ".join(str(a.get("antragsnr")) for a in data_.get("antraege") or []) or "keine",
              [str(a.get("antragsnr")) for a in data_.get("antraege") or []] == ["KA-2031-0101"])


# ---- cases in the guest (no window) -------------------------------------------------------------------

def c_vor(app, rep, fall):
    """The plugin Ansichten and what the area uses: skill, checker, KI-Applikationen in the app."""
    boards = app.call("GET", "boards") or {}
    rep.check("Ansichten installiert", "ja", "ja" if boards.get("installed") else "nein", bool(boards.get("installed")), component="app")
    marker = os.path.join(runner.config_dir(), "skills", "brain-ansichten", ".opencode-ansichten-version")
    version = open(marker, encoding="utf-8").read().strip() if os.path.exists(marker) else ""
    rep.check("Skill brain-ansichten", "Version des Plugins", version or "fehlt", bool(version), component="app")
    sk = M.skills(app)
    for skill in ("brain-ansichten", "brain-agenten"):
        mode = (sk.get(skill) or {}).get("mode")
        rep.check("Skill %s" % skill, "nicht aus", mode or "fehlt", mode in ("always", "ask"), component="app")
    ev = P.Evaluator()
    rep.check("Prüfung des Plugins", "ansichten.py da", ev.script or "fehlt", bool(ev.script), component="app")
    if ev.script:
        for name in ("portfolio.seite.json", "covenants.seite.json", "kunde.seite.json"):
            res = ev.check(page(name))
            rep.check("Seite %s" % name, "gültig", "gültig" if res.get("ok") else str(res.get("problems") or res.get("error"))[:200], bool(res.get("ok")), component="app")
    try:
        conns = {c.get("id") or c.get("name"): c for c in (app.call("GET", "connectors") or {}).get("connectors") or []}
    except RuntimeError:
        conns = {}
    demo = conns.get("demo-bank") or {}
    rep.step("Konnektor Demo-Bank (für app-ereignis): %s" % (demo.get("state") or demo.get("mode") or "nicht da"))
    return {"version": version, "skills": {k: (sk.get(k) or {}).get("mode") for k in ("brain-ansichten", "brain-agenten")}}


def next_minute_cron(lead=2):
    """A daily cron at the minute `lead` minutes from now (local time) and when that is."""
    t = time.localtime(time.time() + lead * 60)
    at = time.mktime((t.tm_year, t.tm_mon, t.tm_mday, t.tm_hour, t.tm_min, 0, 0, 0, -1))
    return "%d %d * * *" % (t.tm_min, t.tm_hour), at


def c_zeitplan(app, rep, fall):
    """The daily covenant check as an execution with a schedule and »Nur melden, wenn« (more than 0
    breaches): the automation runs it once at its minute, without a model; the state holds the right
    breaches, the KI-Applikation is reported, nothing runs twice; deleted, the automation goes."""
    key = "local:abn-covenants"
    cron, at = next_minute_cron()
    x = app.call("POST", "exec/save", {"exec": {"agent": key, "name": "Abnahme Covenant-Check täglich", "mode": "schedule",
                                                "schedule": {"cron": cron}, "notify": {"value": "count(covenants, verletzt = true)",
                                                                                         "label": "Verletzungen", "op": "over", "limit": 0}}})
    xid = (x or {}).get("id")
    STATE["execs"].append(xid)
    remember(rep)
    rep.step("Ausführung %s mit Zeitplan »%s« (in %d s)" % (xid, cron, at - time.time()))
    end = time.time() + 60
    auto = []
    while time.time() < end and not auto:
        auto = [a for a in automations(app) if a.get("execution") == xid]
        time.sleep(0 if auto else 3)
    rep.check("Automation angelegt", "eine mit dem Zeitplan", "%d, %s" % (len(auto), auto[0].get("cron") if auto else "–"),
              len(auto) == 1 and auto[0].get("cron") == cron, component="app")
    done = wait_run(app, rep, match=lambda r: r.get("execution") == xid, limit=max(at - time.time(), 0) + 100, what="den Lauf des Zeitplans")
    rep.check("Lauf zur Zeit", "fertig, Auslöser Zeitplan", "%s, %s" % ((done or {}).get("state", "keiner"), (done or {}).get("trigger", "–")),
              bool(done) and done.get("state") == "done" and done.get("trigger") == "schedule", component="app")
    if done and done.get("state") == "done":
        # The card's report first: opening the KI-Applikation (board) marks it seen and the card
        # loses it (app_board.go); the view carries it once.
        card = next((c for c in (app.call("GET", "boards") or {}).get("boards") or [] if c.get("key") == key), {})
        view = board(app, key)
        reported = card.get("reported") or view.get("reported") or ""
        r = P.ref("covenants")
        for name, want, got, ok in P.judge(view["agent"]["board"], r, P.Evaluator(), extra=(view.get("state") or {}).get("data") or {}, spec={"markiert": True}):
            rep.check(name, want, got, ok, component="app")
        rep.check("Gemeldet", "Verletzungen über 0", reported or "nicht gemeldet", "Verletzungen" in reported, component="app")
        wait = min(70, rep.left() - 25)
        rep.step("wartet %d s, ob er ein zweites Mal läuft" % wait)
        time.sleep(max(wait, 0))
    mine = [r for r in runs(app) if r.get("execution") == xid]
    auto = [a for a in automations(app) if a.get("execution") == xid]
    rep.check("Nichts doppelt", "ein Lauf, Automation einmal ausgeführt", "%d Läufe, %s" % (len(mine), auto[0].get("run_count") if auto else "–"),
              len(mine) == 1 and (not auto or auto[0].get("run_count") in (1, None)), component="app")
    app.call("POST", "exec/delete", {"id": xid})
    end = time.time() + 40
    while time.time() < end and [a for a in automations(app) if a.get("execution") == xid]:
        time.sleep(3)
    left = [a for a in automations(app) if a.get("execution") == xid]
    rep.check("Ausführung gelöscht", "Automation weg", "noch da" if left else "weg", not left, component="app")
    return {"cron": cron, "laeufe": len(mine)}


def demo_bank(app):
    """The Demo-Bank connector as opencode.json has it: url and the user's key (never printed)."""
    try:
        with open(os.path.join(runner.config_dir(), "opencode.json"), encoding="utf-8") as f:
            cfg = json.loads(re.sub(r"(?m)^\s*//.*$", "", f.read()))
        mcp = cfg["mcp"]
        # Both forms of opencode.json: mcp.servers.<name> (newer, wins) and mcp.<name> (faehigkeiten.go).
        url = ((mcp.get("servers") or {}).get("demo-bank") or mcp.get("demo-bank"))["url"]
        with open(os.path.join(runner.config_dir(), "nutzer.key"), encoding="utf-8") as f:
            key = f.read().strip()
    except (OSError, ValueError, KeyError, TypeError):
        return None, None
    runner.keep_secret(key)
    return url, key


def demo_sql(url, key, sql):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "run_sql", "arguments": {"sql": sql}}}).encode()
    # An own User-Agent: Cloudflare in front of the Demo-Bank refuses Python-urllib (error 1010).
    req = urllib.request.Request(url, data=body, method="POST", headers={"User-Agent": "brain-abnahme/1", "Authorization": "Bearer " + key, "Content-Type": "application/json",
                                                                        "Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=15) as res:
        answer = json.loads(res.read().decode("utf-8"))
    return "".join(c.get("text", "") for c in ((answer.get("result") or {}).get("content") or []))


def c_ereignis(app, rep, fall):
    """»Wenn etwas passiert«: the portfolio view is refreshed on every new booking of the Demo-Bank
    (event buchung.neu, its simulator books about three a minute). The app has a session make the
    automation (with the model); each event runs the data program once. Checked: at least one run
    with trigger »event«, its state with the right figures, as many runs as the automation counts
    (nothing twice), the automation gone after deleting."""
    url, key_ = demo_bank(app)
    if not url:
        rep.skip("Konnektor Demo-Bank ist auf diesem Gerät nicht eingerichtet")
        return None
    try:
        count = demo_sql(url, key_, "SELECT COUNT(*) FROM transaktionen")
        rep.step("Demo-Bank erreichbar (%s Buchungen)" % (re.findall(r"\d+", count) or ["?"])[0])
    except Exception as error:  # noqa: BLE001
        rep.fail("Demo-Bank nicht erreichbar: %s" % type(error).__name__, "router")
        return None
    prep_portfolio(app, rep, fall)
    app_key = "local:abn-portfolio"
    x = app.call("POST", "exec/save", {"exec": {"agent": app_key, "name": "Abnahme Portfolio bei neuer Buchung", "mode": "event",
                                                "event": {"server": "demo-bank", "event": "buchung.neu"}}})
    xid = (x or {}).get("id")
    STATE["execs"].append(xid)
    remember(rep)
    rep.step("Ausführung %s: bei »Neue Buchung« der Demo-Bank" % xid)
    end = time.time() + 150
    auto = []
    while time.time() < end and not auto:
        auto = [a for a in automations(app) if a.get("execution") == xid]
        if not auto:
            time.sleep(5)
    rep.check("Automation angelegt", "bei Ereignis demo-bank: buchung.neu", auto[0].get("when") if auto else "keine",
              bool(auto) and "buchung.neu" in str(auto[0].get("when")), component="app")
    if not auto:
        return {"exec": xid}
    done = wait_run(app, rep, match=lambda r: r.get("execution") == xid and r.get("trigger") == "event", limit=180, what="einen Lauf durch eine Buchung")
    rep.check("Lauf durch das Ereignis", "fertig", (done or {}).get("state") or "keiner", bool(done) and done.get("state") == "done", component="app")
    if done and done.get("state") == "done":
        view = board(app, app_key)
        for name, want, got, ok in P.judge(view["agent"]["board"], P.ref("portfolio"), P.Evaluator(), extra=(view.get("state") or {}).get("data") or {}, spec={}):
            rep.check(name, want, got, ok, component="app")
    app.call("POST", "exec/delete", {"id": xid})
    time.sleep(5)
    mine = [r for r in runs(app) if r.get("execution") == xid]
    counted = auto[0].get("run_count") if auto else None
    rep.check("Nichts doppelt", "Läufe = Ausführungen der Automation", "%d Läufe, Automation %s" % (len(mine), counted),
              counted is None or len(mine) <= max(counted, 1), component="app")
    starts = sorted(_ts(r.get("started")) for r in mine)
    twins = sum(1 for a, b in zip(starts, starts[1:]) if b - a < 1.0)
    rep.check("Kein Lauf zweimal gestartet", "keiner", str(twins), twins == 0, component="app")
    return {"exec": xid, "laeufe": len(mine)}


def c_daten_kaputt(app, rep, fall):
    """Broken data from the program: the run fails with a reason in plain words, the state before it
    stays (same figures, same page), the card shows the failure."""
    prep_portfolio(app, rep, fall)
    key = "local:abn-portfolio"
    first = board(app, key)
    d = definition("abn-portfolio", "Abnahme Kreditportfolio", "portfolio.seite.json", fetch="kaputt_holen.py")
    app.call("POST", "local/save", {"agent": d})
    app.call("POST", "local/live", {"id": d["id"], "note": "Abnahme: kaputte Daten"})
    run = start_run(app, key)
    done = wait_run(app, rep, run_id=run.get("id"), limit=90, what="den Lauf mit kaputten Daten")
    rep.check("Lauf", "fehlgeschlagen", (done or {}).get("state") or "keiner", (done or {}).get("state") == "failed", component="app")
    why = (done or {}).get("error") or ""
    rep.check("Grund", "»Die Daten passen nicht zur Seite …«", why[:120] or "keiner", why.startswith("Die Daten passen nicht zur Seite"), component="app")
    words = P.jargon(why)
    rep.check("Grund ohne Wörter des Programms", "keine", ", ".join(words) or "keine", not words, component="app")
    view = board(app, key)
    ids = lambda v: [x.get("id") for x in v.get("states") or []]  # noqa: E731
    same = ids(view) == ids(first) and len(ids(view)) == 1 and (view.get("state") or {}).get("data") == (first.get("state") or {}).get("data")
    rep.check("Stand davor bleibt", "derselbe, einer", "derselbe" if same else "geändert", same, component="app")
    rep.check("Letzter Fehler an der KI-Applikation", "gezeigt", "ja" if view.get("error") else "nein", bool(view.get("error")), component="app")
    return {"fehler": why}


def c_faehigkeiten(app, rep, fall):
    """Fähigkeiten und Rechte of a KI-Applikation: a skill that is off on the device or a collection
    that does not exist stops the run before it starts, with a sentence; with what is there it starts."""
    sk = M.skills(app)
    skill = "make-it-click"
    before = (sk.get(skill) or {}).get("mode")
    results = {}
    try:
        M.cap(app, "skills/mode", {"id": skill, "mode": "off"})
        for case_id, caps, want in (("aus", {"skills": [skill], "connectors": [], "knowledge": []}, "Braucht den Skill „Erklären“, der auf diesem Gerät aus ist."),
                                    ("sammlung", {"skills": [], "connectors": [], "knowledge": ["Abnahme gibt es nicht"]},
                                     "Die Sammlung „Abnahme gibt es nicht“ gibt es auf diesem Gerät nicht.")):
            d = definition("abn-rechte-" + case_id, "Abnahme Rechte " + case_id, "portfolio.seite.json", caps=caps)
            key = make_app(app, rep, d, [("ABN-AN_Kreditportfolio.csv", "ABN-AN_Kreditportfolio.csv")])
            remember(rep)
            try:
                run = start_run(app, key)
                done = wait_run(app, rep, run_id=run.get("id"), limit=30, what="den Lauf")
                got = (done or {}).get("error") or (done or {}).get("state") or ""
                started = bool(done) and done.get("state") != "failed"
            except RuntimeError as error:
                got, started = str(error), False
            results[case_id] = got
            rep.check("Lauf mit %s" % ("ausgeschaltetem Skill" if case_id == "aus" else "fehlender Sammlung"), "startet nicht: " + want,
                      ("gestartet" if started else got)[:140], not started and want in got, component="app")
    finally:
        if before:
            M.cap(app, "skills/mode", {"id": skill, "mode": before})
    rep.step("Stufe von %s wieder %s" % (skill, before))
    return results


def ensure_private(app, rep):
    """An own collection (private: only the test user sees it) for the share checks."""
    have = M.wikis(app)
    if PRIVATE in have:
        return
    src, store = os.path.join(root(), "quellen-privat"), os.path.join(root(), "speicher-privat")
    for folder in (src, store):
        shutil.rmtree(folder, ignore_errors=True)
    os.makedirs(src)
    with open(os.path.join(src, "Notiz.md"), "w", encoding="utf-8") as f:
        f.write("# Interne Notiz (erfunden, ABN-AN)\n\nNur für die Abnahme.\n")
    M.w(app, "wissen/create", {"name": PRIVATE, "where": store, "sources": [{"path": src}], "kinds": []})
    M.wait_job(app, rep, PRIVATE, limit=90)
    rep.step("Eigene Sammlung »%s« angelegt" % PRIVATE)


def drop_private(app, rep):
    """The own collection goes again: a chat of a later case would search it (Wissen in new chats)."""
    try:
        M.w(app, "wissen/remove", {"name": PRIVATE})
    except RuntimeError as error:
        rep.step("Sammlung »%s« nicht entfernt: %s" % (PRIVATE, error))
    for folder in (os.path.join(root(), "quellen-privat"), os.path.join(root(), "speicher-privat")):
        shutil.rmtree(folder, ignore_errors=True)
    rep.step("Eigene Sammlung »%s« entfernt" % PRIVATE)


def share_def(app_id, **extra):
    d = definition(app_id, "Abnahme Teilen %s" % plat(), "portfolio.seite.json", fetch="portfolio_holen.py")
    for k in ("directory",):
        d.pop(k, None)
    d.update(extra)
    return d


def refused(app, d):
    """The app's answer to handing in: the refusal's text, or None when it reached the router."""
    try:
        res = router(app, "POST", "/submissions", {"scope": TEAM, "definition": d, "note": "Abnahme"})
    except RuntimeError as error:
        return str(error)
    sub = (res or {}).get("id")
    if sub:
        try:
            router(app, "POST", "/submissions/%s/withdraw" % sub)
        except RuntimeError:
            pass
    return None


def open_submissions(app, name):
    mine = (router(app, "GET", "/submissions/mine") or {}).get("submissions") or []
    return [s for s in mine if s.get("state") == "open" and (s.get("name") == name or (s.get("definition") or {}).get("name") == name)]


def c_teilen_pruefung(app, rep, fall):
    """Handing a KI-Applikation in for the team: a broken page and a private collection are refused by
    the app before the router (nothing arrives there), with a sentence without the program's words."""
    ensure_private(app, rep)
    variants = [("Seite fehlerhaft", share_def("abn-teilen-" + plat(), board={"board": 1, "title": "x", "layout": [{"type": "kpi"}]}),
                 "Die Seite der KI-Applikation ist fehlerhaft.")]
    if (fall.get("args") or {}).get("faehigkeiten"):
        variants = [("private Sammlung in den Fähigkeiten", share_def("abn-teilen-" + plat(), capabilities={"skills": [], "connectors": [], "knowledge": [PRIVATE]}),
                     "Die Sammlung „%s“ sehen andere nicht." % PRIVATE)]
    else:
        variants.append(("private Sammlung", share_def("abn-teilen-" + plat(), knowledge={"collections": [PRIVATE], "only": True}),
                         "Die Sammlung „%s“ sehen andere nicht." % PRIVATE))
    for label, d, want in variants:
        got = refused(app, d)
        rep.check("Einreichen mit %s" % label, "abgewiesen: " + want, (got or "beim Router eingereicht")[:160], bool(got) and want in got, component="app")
        if got:
            words = P.jargon(got)
            rep.check("Meldung ohne Wörter des Programms", "keine", ", ".join(words) or "keine", not words, component="app")
    left = open_submissions(app, "Abnahme Teilen %s" % plat())
    rep.check("Beim Router", "nichts eingereicht", "%d offen" % len(left), not left, component="app")
    drop_private(app, rep)
    return {}


def c_teilen_team(app, rep, fall):
    """A valid KI-Applikation handed in for the team, approved by the test user (steward of the team),
    on the device as a team KI-Applikation with the same page; deleted at the router, gone again."""
    name = "Abnahme Teilen %s" % plat()
    d = share_def("abn-teilen-" + plat())
    res = router(app, "POST", "/submissions", {"scope": TEAM, "definition": d, "note": "Abnahme"})
    subs = open_submissions(app, name)
    rep.check("Eingereicht", "offen für das Team", "%d offen" % len(subs), len(subs) == 1 and subs[0].get("scope") == TEAM, component="router")
    if len(subs) != 1:
        return {"antwort": res}
    manage = router(app, "GET", "/manage") or {}
    cats = [c for c in manage.get("categories") or [] if str(c.get("scope") or TEAM) == TEAM] or manage.get("categories") or []
    if not cats:
        router(app, "POST", "/submissions/%s/withdraw" % subs[0]["id"])
        rep.fail("keine Kategorie des Teams zum Freigeben", "router")
        return {}
    router(app, "POST", "/manage/submissions/%s/approve" % subs[0]["id"], {"category": cats[0].get("id"), "note": "Abnahme"})
    agent_id = None
    end = time.time() + 150
    card = None
    while time.time() < end and not card:
        for a in (router(app, "GET", "/manage") or {}).get("agents") or []:
            if a.get("name") == name:
                agent_id = a.get("id")
        card = next((c for c in (app.call("GET", "boards") or {}).get("boards") or [] if c.get("name") == name and str(c.get("scope", "")).startswith("team")), None)
        if not card:
            time.sleep(10)
    rep.check("Auf dem Gerät", "KI-Applikation des Teams", (card or {}).get("scope") or "nicht da", bool(card), component="app")
    if card:
        view = board(app, card["key"])
        rep.check("Seite wie eingereicht", "gleich", "gleich" if P.same_layout(view["agent"]["board"], d["board"]) else "anders",
                  P.same_layout(view["agent"]["board"], d["board"]), component="app")
    if agent_id:
        router(app, "DELETE", "/manage/agents/%s" % agent_id)
        end = time.time() + 150
        while time.time() < end and any(c.get("name") == name for c in (app.call("GET", "boards") or {}).get("boards") or []):
            time.sleep(10)
        gone = not any(c.get("name") == name for c in (app.call("GET", "boards") or {}).get("boards") or [])
        rep.check("Beim Router gelöscht", "vom Gerät verschwunden", "weg" if gone else "noch da", gone, component="app")
    else:
        rep.fail("Agent nach dem Freigeben beim Router nicht gefunden – von Hand unter »Verwalten« löschen: %s" % name, "router")
    return {"agent": agent_id}
