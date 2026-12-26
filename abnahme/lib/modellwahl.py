"""Which cloud model a case runs with (operator, 2026-12-25): Lyric. Rhapsody (DeepSeek) only for a
really complex case (field "komplex" in faelle.json), and never in its expensive hours, Monday to
Friday 06:00 to 10:00 UTC: then these run with Lyric too. Canto cases stay with Canto.

The one place that decides. A case is written down with the model it runs with outside the expensive
hours; `jetzt` gives the case as it runs now: the same case, or a copy in which Rhapsody became Lyric
everywhere (title, expected, texts, args, steps; never its ID). A window case is decided once, by the
guest's --vorbereite, and kept for --warte and --pruefe (a case over 06:00 keeps its model); the
line »Modellwechsel: …« tells the host's driver, which changes its steps the same way
(gui/main.go withModel).

    "komplex": true               Rhapsody, in the expensive hours Lyric
    "nur_rhapsody": "<reason>"    calls Rhapsody whatever the case says (the app or the plugin chooses
                                  it): in the expensive hours it does not start and counts as FEHLER,
                                  never as passed or skipped
    "modell_fest": "<reason>"     names Rhapsody but asks no model (the list of models is the test)

The comparison of models (operator, 2026-12-26): only with --vergleich <lyric|rhapsody|ballad>
(ABNAHME_VERGLEICH) a case of vergleich.json runs with the model named there, whatever it is written
with: title, args, the click in the model menu and the model every answer must come from change
together, the check stays the same. Without the switch nothing here differs.
"""
import json
import os
import re
import shutil
import time

CLOUD, CLOUD_NAME = "lyric-4", "Lyric"
KOMPLEX, KOMPLEX_NAME = "rhapsody-4.1", "Rhapsody"
PROVIDER = "llmrouter"
TEUER_AB, TEUER_BIS = 6, 10  # UTC, Monday to Friday
VERGLEICH = {"lyric": (CLOUD, CLOUD_NAME), "rhapsody": (KOMPLEX, KOMPLEX_NAME), "ballad": ("ballad-4", "Ballad")}
VERGLEICH_DATEI = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "vergleich.json")


def vergleich():
    """The key of the comparison's model (--vergleich), "" in every other run."""
    key = os.environ.get("ABNAHME_VERGLEICH", "")
    if key and key not in VERGLEICH:
        raise ValueError("Unbekanntes Modell des Vergleichs: %s (%s)" % (key, ", ".join(VERGLEICH)))
    return key


def vergleichsfaelle():
    with open(VERGLEICH_DATEI, encoding="utf-8") as f:
        d = json.load(f)
    return d["alltag"] + d["komplex"]


def fallname(id):
    """The case's name in the report of the comparison: the ID says »-rhapsody« whatever ran."""
    return re.sub(r"-rhapsody$", "", id) if vergleich() else id


def umstellen(fall, key):
    """The case with the comparison's model `key`, from whichever model it is written with."""
    alt = next((v for v in VERGLEICH.values() if v[0] == modell_von(fall)), None)
    if alt is None:
        raise ValueError("%s nennt kein Modell des Vergleichs (%s)" % (fall.get("id"), modell_von(fall) or "keines"))
    neu = VERGLEICH[key]
    if neu == alt:
        return fall
    text = json.dumps(fall, ensure_ascii=False).replace(alt[0], neu[0]).replace(alt[1], neu[1])
    return dict(json.loads(text), id=fall["id"])


def teuer(now=None):
    """Whether `now` (epoch seconds) lies in the expensive hours. UTC throughout: summer time of the
    device changes nothing."""
    t = time.gmtime(time.time() if now is None else now)
    return t.tm_wday < 5 and TEUER_AB <= t.tm_hour < TEUER_BIS


def cloud(model, komplex=False):
    """For make_faelle.py: the model written into a case that asks for Rhapsody."""
    return CLOUD if model == KOMPLEX and not komplex else model


def modell_von(fall):
    args = fall.get("args") or {}
    return args.get("modell") or args.get("app_modell") or ""


def mit(fall, modell):
    """The case with this model instead of Rhapsody; any other model leaves it as it is."""
    if modell != CLOUD or not fall.get("komplex"):
        return fall
    text = json.dumps(fall, ensure_ascii=False).replace(KOMPLEX, CLOUD).replace(KOMPLEX_NAME, CLOUD_NAME)
    kept = {k: fall[k] for k in ("id", "nur_rhapsody") if k in fall}
    return dict(json.loads(text), **kept)


def jetzt(fall, now=None):
    if vergleich():
        return umstellen(fall, vergleich())
    return mit(fall, CLOUD) if fall.get("komplex") and teuer(now) else fall


def gesperrt(fall, now=None):
    """Why the case must not start now, "" when it may."""
    why = fall.get("nur_rhapsody")
    if vergleich() == "rhapsody":
        why = "Modellvergleich"
    if not why or not teuer(now):
        return ""
    return "teure Zeit von Rhapsody (Mo–Fr %02d–%02d Uhr UTC), nicht gestartet – %s; danach noch einmal" % (TEUER_AB, TEUER_BIS, why)


def melde(rep, fall, vorher):
    """The lines of the report: the switch (read by the host's driver) and the model of the case."""
    if gesperrt(fall):
        return
    if fall is not vorher and vergleich():
        rep.step("Modellwechsel: %s %s -> %s %s" % (next(v for v in VERGLEICH.values() if v[0] == modell_von(vorher)) + VERGLEICH[vergleich()]))
    elif fall is not vorher:
        rep.step("Teure Zeit von Rhapsody: der Fall läuft mit %s" % CLOUD_NAME)
        rep.step("Modellwechsel: %s %s -> %s %s" % (KOMPLEX, KOMPLEX_NAME, CLOUD, CLOUD_NAME))
    if modell_von(fall):
        rep.step("Modell des Falls: %s" % modell_von(fall))


def setze(oc, chat, modell=CLOUD):
    """The model of a chat the test itself makes over the API (a new chat has the app's default,
    Rhapsody), set the way the window does it (POST /api/session/<id>/model) and read back."""
    path = "/api/session/" + chat
    oc("POST", path + "/model", {"model": {"id": modell, "providerID": PROVIDER}})
    got = oc("GET", path)
    got = got.get("data", got) if isinstance(got, dict) else {}
    have = (got.get("model") or {}).get("id")
    if have != modell:
        raise RuntimeError("Modell des Chats nicht gesetzt (%s statt %s)" % (have or "keines", modell))
    return modell


def pruefe_antworten(module, rep, fall, job):
    """After the check of a window chat: the models that really answered, named in the report; another
    one than the case's is a fault of the run (the window's model button)."""
    if vergleich():
        return  # sichere() has looked at every session of the case
    want = (fall.get("args") or {}).get("modell")
    m = getattr(module, "M", module)
    chats = ([job["chat"]] if job.get("chat") else job.get("chats") or []) if isinstance(job, dict) else []
    if not want or not chats or not hasattr(m, "turns") or not hasattr(m, "model_of"):
        return
    try:
        used = sorted({m.model_of(x) for c in chats for t in m.turns(c) for x in t["assistant"] if m.model_of(x)})
    except Exception as error:  # the chat may be gone (a case that deletes it)
        rep.step("Modell der Antworten nicht lesbar: %s" % error)
        return
    if used:
        rep.check("Modell der Antworten", want, ", ".join(used), used == [want], component="app")


def sichere(module, app, rep, fall, prev):
    """The comparison only, before the clean-up deletes them: every session the case started (messages, the
    answers to read, failed calls) and the files of its folders, masked, in <shared folder>-vergleich/
    <model>/<case> – and whether every answer came from the model of the comparison. A run that cannot
    show it does not count. Nothing in it judges the answers."""
    if not vergleich():
        return
    import runner
    m = getattr(module, "M", module)
    key, want = vergleich(), VERGLEICH[vergleich()][0]
    out = os.path.join(runner.guest_folder() + "-vergleich", key, fallname(fall["id"]))
    shutil.rmtree(out, ignore_errors=True)
    os.makedirs(out, exist_ok=True)
    since = ((prev or {}).get("t0") or 0) - 5
    kept, used, folders = [], set(), [m.work()]
    try:
        # archived too: the run of a KI-Applikation is a session of its own
        found = {}
        for query in ("archived=false&parentID=null", "archived=true&parentID=null"):
            for s in m.listed(m.oc("GET", "/api/session?limit=30&order=desc&" + query)):
                if s.get("id") and (m.msg_time(s, "created") or 0) >= since:
                    found[s["id"]] = ""
        for top in list(found):
            for s in m.listed(m.oc("GET", "/api/session?limit=50&order=desc&archived=false&parentID=" + top)):
                if s.get("id"):
                    found[s["id"]] = top
        for sid, parent in found.items():
            info = m.one(m.oc("GET", "/api/session/" + sid))
            folder = (info.get("location") or {}).get("directory") or info.get("directory") or ""
            if folder and folder not in folders:
                folders.append(folder)
            messages = m.messages(sid)
            with open(os.path.join(out, "nachrichten-%s.json" % sid), "w", encoding="utf-8") as f:
                f.write(runner.mask(json.dumps(messages, ensure_ascii=False, indent=1)))
            ts = m.turns(sid)
            models = sorted({m.model_of(x) for t in ts for x in t["assistant"] if m.model_of(x)})
            if not parent:
                used |= set(models)
            calls = [c for t in ts for c in m.tool_calls(t)]
            lines = ["# %s%s" % (sid, " (Unter-Agent von %s)" % parent if parent else "")]
            for i, t in enumerate(ts, 1):
                lines += ["", "## Runde %d" % i] + [("- FEHL " if c["failed"] else "- ") + c["kurz"] + (" => " + c["why"] if c["failed"] else "") for c in m.tool_calls(t)]
                lines += ["", m.answer_text(t) or "(ohne Text)"]
            with open(os.path.join(out, "antworten-%s.md" % sid), "w", encoding="utf-8") as f:
                f.write(runner.mask("\n".join(lines)) + "\n")
            kept.append({"sitzung": sid, "unter": parent, "modelle": models, "runden": len(ts), "aufrufe": len(calls),
                         "fehlversuche": sum(1 for c in calls if c["failed"])})
        _dateien(folders, os.path.join(out, "dateien"))
    except Exception as error:
        rep.step("Vergleich: nicht alles gesichert: %s: %s" % (type(error).__name__, error))
    with open(os.path.join(out, "lauf.json"), "w", encoding="utf-8") as f:
        json.dump({"fall": fallname(fall["id"]), "modell": want, "modelle": sorted(used), "sitzungen": kept}, f, ensure_ascii=False, indent=1)
    rep.step("Vergleich: %d Sitzung(en), %d Aufrufe, %d Fehlversuche" % (len(kept), sum(k["aufrufe"] for k in kept), sum(k["fehlversuche"] for k in kept)))
    rep.check("Modell der Antworten", want, ", ".join(sorted(used)) or "nicht lesbar", used == {want}, component="app")


def _dateien(folders, out, je=5_000_000, gesamt=40_000_000):
    left = gesamt
    for i, folder in enumerate(folders):
        for base, dirs, names in os.walk(folder):
            dirs[:] = [d for d in dirs if d not in ("node_modules", "__pycache__", ".git")]
            for name in names:
                path = os.path.join(base, name)
                try:
                    size = os.path.getsize(path)
                    if size > je or size > left:
                        continue
                    to = os.path.join(out, str(i), os.path.relpath(path, folder))
                    os.makedirs(os.path.dirname(to), exist_ok=True)
                    shutil.copy2(path, to)
                    left -= size
                except OSError:
                    pass
