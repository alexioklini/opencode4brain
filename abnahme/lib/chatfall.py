"""Window chats of an area other than skills-wissen (tambas, mail-kalender): the same way of
judging as skills-wissen/faelle.py – the window's chat (gui_job, gui_warte), the model of every
answer, the way with its failed calls and detours (p_chat) – but in the area's own work folder
<abn>/<area>/arbeit and without the collections of skills-wissen.

    M = chatfall.load("mail-kalender", extra_roots=lambda: [cache folder])
    chatfall.setup(M, app, rep, fall)    # in vorher: work folder, PII »Automatisch schützen«, levels
    M.nachher(app, rep, fall, before)    # levels and PII default back, the chats deleted

The module is a private copy of skills-wissen/faelle.py with root() set to the area's folder, so
the cases of skills-wissen are not touched.
"""
import importlib.util
import json
import os
import shutil

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
import runner  # noqa: E402


def load(area, extra_roots=lambda: []):
    spec = importlib.util.spec_from_file_location("abnahme_chat_" + area.replace("-", "_"),
                                                  os.path.join(ROOT, "skills-wissen", "faelle.py"))
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    m.root = lambda: os.path.join(runner.guest_folder(), area)
    base = m.allowed_roots

    def allowed_roots(wissen=False):
        # no collections here: a turn never reads a collection's folders
        extra = []
        for p in extra_roots() or []:
            extra += [m.norm_path(p), m.norm_path(os.path.realpath(p))]
        return list(dict.fromkeys(base(False) + extra))

    m.allowed_roots = allowed_roots
    return m


def setup(m, app, rep, fall):
    """A fresh work folder, the PII default »Automatisch schützen« (no review stops the cloud
    model), the skill levels of the case (args »stufen«; the old ones in a file for --aufraeumen)."""
    os.makedirs(m.root(), exist_ok=True)
    if os.path.isdir(m.work()):
        shutil.rmtree(m.work(), ignore_errors=True)
    os.makedirs(m.work(), exist_ok=True)
    state = app.call("GET", "pii")
    m.STATE.update({"chats": [], "levels": {}, "pii": bool(state.get("chatAuto")) if state.get("mode") else None})
    if state.get("mode"):
        app.call("POST", "piichat", {"what": "auto"})
        rep.step("PII-Vorgabe für neue Chats: Automatisch schützen (vorher %s)" % ("Automatisch" if state.get("chatAuto") else "Ich entscheide"))
    levels = (fall.get("args") or {}).get("stufen") or {}
    if levels:
        have = m.skills(app)
        missing = [k for k in levels if k not in have]
        if missing:
            raise RuntimeError("Skill fehlt auf diesem Gerät: %s" % ", ".join(missing))
        before = {k: (have.get(k) or {}).get("mode") for k in levels}
        with open(os.path.join(m.root(), m.LEVELS_FILE), "w", encoding="utf-8") as f:
            json.dump(before, f)
        m.STATE["levels"].update(before)
        for skill, mode in levels.items():
            m.cap(app, "skills/mode", {"id": skill, "mode": mode})
            rep.step("Stufe von %s: %s (vorher %s)" % (skill, mode, before[skill]))
    return {"pii": m.STATE["pii"]}


def all_text(m, chat):
    """Everything of the chat that came from tools or the model: answers, tool inputs and outputs –
    for the check that a chat holds nothing but the case's data."""
    out = []
    for t in m.turns(chat):
        out.append(m.answer_text(t))
        for msg in t["assistant"]:
            for p in m.parts(msg):
                if p.get("type") != "tool":
                    continue
                st = p.get("state") or {}
                out.append(json.dumps(st.get("input") or {}, ensure_ascii=False))
                out += [c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict)]
                if isinstance(st.get("output"), str):
                    out.append(st["output"])
                if st.get("error"):
                    out.append(str(st["error"]))
    return "\n".join(x for x in out if x)


def sources_unchanged(rep, work, shipped, names, changes=()):
    """The user's own files after the chat: byte for byte as the case laid them there. `changes`: those
    the case asks to change. A program that writes the new file over the one it reads from left the
    folder with half the data, and the case passed (mac-test, Beta 302: planung.xlsx)."""
    bad = []
    for name in names:
        if name in changes:
            continue
        try:
            with open(os.path.join(shipped, name), "rb") as a, open(os.path.join(work, name), "rb") as b:
                if a.read() != b.read():
                    bad.append(name + " geändert")
        except OSError:
            bad.append(name + " fehlt")
    rep.check("Vorlagen des Nutzers", "Byte für Byte unverändert", ", ".join(bad) or "unverändert", not bad, component="model")


def shell_commands(m, chat):
    """Every shell command of the chat, in order."""
    return [c["command"] for c in shell_calls(m, chat)]


def shell_calls(m, chat):
    """Every shell command of the chat, in order, with »held«: the lock of opencode4brain on mail and
    calendar (or on the test folder) refused it (it did not run)."""
    out = []
    for t in m.turns(chat):
        for c in m.tool_calls(t):
            if c["name"] in ("shell", "bash"):
                out.append({"command": str((c["input"] or {}).get("command") or ""), "held": bool(c.get("mail_locked") or c.get("test_locked"))})
    return out


# ---- the steps of a window chat (make_faelle.py of tambas and mail-kalender) ------------------------
# What the bar above the chat shows (setup/ui: »Skills in diesem Chat«, »Konnektoren in diesem Chat«)
SKILL_TITLE = {"mail-kalender": "Mail und Kalender", "tambas": "TAMBAS", "make-it-click": "Erklären",
               "office-files": "Office-Dateien", "office-create": "Dokumente gestalten", "infografik": "Infografik"}
CONNECTOR_TITLE = {"tambas": "TAMBAS", "demo-bank": "Demo-Bank"}
MODEL_NAME = {"rhapsody-4.1": "Rhapsody", "canto-4": "Canto", "lyric-4": "Lyric", "saga-3.5": "Saga", "ballad-4": "Ballad"}


def switches(what):
    """Clicks in the bar above the chat: each skill or connector in its window, then Escape."""
    steps = []
    for key, button, titles in (("skills", "Skills", SKILL_TITLE), ("konnektoren", "Konnektoren", CONNECTOR_TITLE)):
        names = what.get(key + "_an", []) + what.get(key + "_aus", [])
        if names:
            steps.append({"klicke": button, "rechtes": True, "wort": True, "merke": True})
            for x in names:
                # beta 262: with the skill »belege« the list is longer than a small window – the
                # popover scrolls by itself, the mouse wheel over the first skill's line
                if key == "skills":
                    steps.append({"rad_bis": titles[x], "an": "Agenten anlegen und ändern"})
                steps.append({"klicke": titles[x], "rechtes": True, "neu": True})
            steps.append({"taste": "escape"})
    return steps


def window_steps(args):
    """The chat as a person has it in the window (as skills-wissen/make_faelle.py): a new chat, its
    folder »arbeit« through »Anderer Ordner …«, the model, skills and connectors in the bar, each
    message typed and sent; the guest waits for each answer (warte_antwort)."""
    steps = [{"fenster": True}, {"klicke": "Neuer Chat", "linkes": True}, {"warte": 6},
             {"klicke": "{heute}", "nr": 1, "rechtes": True, "oder": ["Persönlicher Ordner"]}, {"klicke": "Anderer Ordner"},
             {"ordner_waehlen": "{arbeit}"}, {"pruefe_text": "arbeit", "max_s": 10},
             {"modell": MODEL_NAME[args["modell"]]}]
    steps += switches(args.get("start") or {})
    for n, msg in enumerate(args["nachrichten"], 1):
        if n > 1:
            steps += switches(msg.get("vorher") or {})
        steps += [{"nachricht": msg["text"]}, {"warte_antwort": n}, {"screenshot": "antwort-%d" % n}]
    return steps


def write_cases(path, cases):
    with open(path, "w", encoding="utf-8") as f:
        f.write('{"faelle": [\n' + ",\n".join("  " + json.dumps(c, ensure_ascii=False) for c in cases) + "\n]}\n")
