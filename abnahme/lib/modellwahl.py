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
"""
import json
import time

CLOUD, CLOUD_NAME = "lyric-4", "Lyric"
KOMPLEX, KOMPLEX_NAME = "rhapsody-4.1", "Rhapsody"
PROVIDER = "llmrouter"
TEUER_AB, TEUER_BIS = 6, 10  # UTC, Monday to Friday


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
    return mit(fall, CLOUD) if fall.get("komplex") and teuer(now) else fall


def gesperrt(fall, now=None):
    """Why the case must not start now, "" when it may."""
    why = fall.get("nur_rhapsody")
    if not why or not teuer(now):
        return ""
    return "teure Zeit von Rhapsody (Mo–Fr %02d–%02d Uhr UTC), nicht gestartet – %s; danach noch einmal" % (TEUER_AB, TEUER_BIS, why)


def melde(rep, fall, vorher):
    """The lines of the report: the switch (read by the host's driver) and the model of the case."""
    if gesperrt(fall):
        return
    if fall is not vorher:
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
