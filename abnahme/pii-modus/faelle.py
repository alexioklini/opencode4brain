"""Acceptance cases of the PII mode per chat (»Ich entscheide« / »Automatisch schützen«, brain-setup
0.22.0, plugin 0.21.0, PII service 1.7.0): real chats of the running app with Lyric
(lib/modellwahl.py; a cloud model, so every request goes through the PII service), the default for new
chats, the switch of one chat, the setting of Übersetzungen, and two cases in the window.

Only made-up values (daten/bank.json). Each case sets the default for new chats itself and puts it
back, resets the decisions on its values, and deletes the chats it made – in opencode and in the
PII service.
"""
import base64
import json
import os
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import aufraeumen  # noqa: E402
import modellwahl  # noqa: E402
import pii_arten  # noqa: E402

DOCS = os.path.join(HERE, "daten")
with open(os.path.join(DOCS, "bank.json"), encoding="utf-8") as _f:
    DATA = json.load(_f)

_ue = None
# What the running case made (chats to delete); vorher hands the same dict to nachher, a GUI case's
# check (same process) adds the chat the window opened.
STATE = {"chats": [], "ue": None, "chatAuto": False}


def ue():
    """The area »Übersetzungen« (its helpers for a cloud job)."""
    global _ue
    if _ue is None:
        import importlib.util
        spec = importlib.util.spec_from_file_location("abnahme_uebersetzungen_fuer_pii_modus", os.path.join(ROOT, "uebersetzungen", "faelle.py"))
        _ue = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(_ue)
    return _ue


# ---- the app, opencode and the PII service ---------------------------------------------------

def pii(app, method, path, body=None):
    """A call to the PII service through the app (the routes the window may use)."""
    res = app.call("POST", "pii", {"pii": {"method": method, "path": path, "body": json.dumps(body) if body is not None else ""}})
    if res.get("status", 500) >= 300:
        raise RuntimeError("PII-Dienst %s bei %s %s" % (res.get("status"), method, path.split("?")[0]))
    return json.loads(res.get("body") or "{}")


def oc(method, path, body=None):
    """opencode's background service (service.json), as the app talks to it."""
    url, password = aufraeumen.opencode_service()
    if not url:
        raise RuntimeError("Brain-Agent-Dienst läuft nicht (kein service.json)")
    auth = base64.b64encode(("opencode:" + (password or "")).encode()).decode()
    status, answer = aufraeumen.http_json(method, url + path, {"Authorization": "Basic " + auth}, body, timeout=60)
    if status >= 300:
        raise RuntimeError("opencode %d bei %s %s" % (status, method, path.split("?")[0]))
    return answer


def set_default(app, mode):
    return app.call("POST", "piichat", {"what": mode})


def new_chat(app, rep, made):
    res = app.call("POST", "chat/new", {"dir": ""})
    made.append(res["id"])
    rep.step("Neuer Chat %s, Modell %s" % (res["id"], modellwahl.setze(oc, res["id"])))
    return res["id"]


def send(rep, chat, text):
    oc("POST", "/api/session/" + urllib.parse.quote(chat, safe="") + "/prompt", {"text": text})
    rep.step("Nachricht gesendet (erfundene Werte)")


def listed_one(answer):
    """One object of opencode, as {"data": {...}} or plain."""
    if isinstance(answer, dict) and isinstance(answer.get("data"), dict):
        return answer["data"]
    return answer if isinstance(answer, dict) else {}


def listed(answer):
    """opencode's lists come as {"data": [...], "cursor": …} (beta 82, mac-test); a plain list as well."""
    if isinstance(answer, dict):
        answer = answer.get("data")
    return [x for x in answer or [] if isinstance(x, dict)]


def answers(chat):
    return listed(oc("GET", "/api/session/" + urllib.parse.quote(chat, safe="") + "/message?type=assistant&order=desc&limit=5"))


def wait_answer(rep, chat, count=1):
    """Until the chat has `count` finished answers of the model, within the case's limit."""
    said = time.time()
    while rep.left() > 5:
        done = [m for m in answers(chat) if (m.get("time") or {}).get("completed")]
        if len(done) >= count:
            text = " ".join(c.get("text", "") for c in (done[0].get("content") or []) if c.get("type") == "text")
            rep.step("Antwort des Modells: %s" % (text.strip()[:80] or "(ohne Text)"))
            return True
        if time.time() - said >= 15:
            rep.step("wartet noch auf die Antwort (noch %d s)" % rep.left())
            said = time.time()
        time.sleep(1)
    return False


def take_review(app, chat, timeout):
    return app.take_event("pii", lambda d: d.get("sessionID") == chat, timeout)


def decide_review(app, rep, review_id):
    """As the dialog: take the review and mask everything for this chat (»nur dieser Chat«)."""
    review = pii(app, "POST", "/v1/review/%s/attend" % review_id)
    pii(app, "POST", "/v1/review/%s/resolve" % review_id, {"decisions": [], "default": "once"})
    texts = [it.get("text", "") for it in review.get("items") or []]
    rep.step("Prüfung entschieden: %d Funde, alle nur für diesen Chat maskiert" % len(texts))
    return texts


def values_in(texts):
    joined = " ".join(texts).replace(" ", "")
    return [v for v in DATA["werte"] if v.replace(" ", "") in joined]


def preview(value):
    return value[:3] + "…"


def protected(rep, text=None):
    """The test values masked in free text under the service's type states (lib/pii_arten.py),
    those of `text` only if given; the others go out as they are, as the administration set it."""
    arten = pii_arten.of(rep)
    values = [v for v in arten.protected(DATA["arten"]) if text is None or v.replace(" ", "") in text.replace(" ", "")]
    plain = [v for v in arten.unprotected(DATA["arten"]) if text is None or v.replace(" ", "") in text.replace(" ", "")]
    if plain:
        rep.step("Ungeschützt, weil die Art aus ist: %s" % ", ".join(preview(v) for v in plain))
    return values


def at_least(values, most=2):
    """»mindestens 2 Werte« – or all there are, when types are switched off."""
    return min(most, len(values))


def mode_of(app, chat):
    return pii(app, "GET", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""))


# ---- set-up and clean-up of each case --------------------------------------------------------

def vorher(app, rep, fall):
    app.listen()
    state = app.call("GET", "pii")
    if not state.get("mode"):
        raise RuntimeError("Die App bietet den Schalter nicht an (PII-Dienst nicht eingerichtet oder von der Verwaltung festgelegt)")
    for value in DATA["werte"]:
        try:
            pii(app, "POST", "/v1/decisions/reset-matching", {"q": value})
        except RuntimeError:
            pass
    rep.step("Frühere Entscheidungen zu den Prüfwerten zurückgesetzt; Vorgabe bisher: %s" % ("Automatisch" if state.get("chatAuto") else "Ich entscheide"))
    STATE.update({"chatAuto": bool(state.get("chatAuto")), "chats": [], "ue": None})
    return {"chatAuto": STATE["chatAuto"]}


def nachher(app, rep, fall, before):
    before = before or {}
    set_default(app, "auto" if before.get("chatAuto") else "ask")
    if STATE.get("ue") is not None:
        ue().settings(app, STATE["ue"])
    dev = aufraeumen.Device()
    for chat in STATE["chats"]:
        try:
            oc("DELETE", "/api/session/" + urllib.parse.quote(chat, safe=""))
        except RuntimeError as error:
            rep.step("Chat %s nicht gelöscht: %s" % (chat, error))
        try:
            dev.pii("DELETE", "/v1/sessions/" + urllib.parse.quote(chat, safe=""))
        except aufraeumen.Unreachable:
            pass
    rep.step("Vorgabe wie vorher, %d Chat(s) des Falls gelöscht" % len(STATE["chats"]))
    STATE["chats"] = []


def diagnose(app, rep, fall, found):
    out = {"pii.json": app.call("GET", "pii")}
    if isinstance(found, dict):
        out["fall.json"] = found
    return out


# ---- the cases ---------------------------------------------------------------------------------

def c_vor(app, rep, fall):
    state = app.call("GET", "pii")
    rep.check("Schalter angeboten", "ja", "ja" if state.get("mode") else "nein", bool(state.get("mode")), component="app")
    probe = "abn-pii-modus-probe-%d" % int(time.time())
    try:
        mode = mode_of(app, probe)
    except RuntimeError as error:
        rep.check("Modus je Chat im Dienst", "ab 1.7.0", str(error), False, component="PII")
        return None
    rep.check("Neuer Chat", "Ich entscheide, nicht gewählt", "%s, %s" % (mode.get("mode"), "gewählt" if mode.get("chosen") else "nicht gewählt"),
              mode.get("mode") == "ask" and not mode.get("chosen"), component="PII")
    return mode


def c_ask(app, rep, fall):
    set_default(app, "ask")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    send(rep, chat, DATA["chat"])
    ev = take_review(app, chat, 60)
    rep.check("Prüfung", "kommt", "kommt" if ev else "nicht in 60 s", bool(ev), component="PII")
    if not ev:
        return None
    asked = values_in(decide_review(app, rep, ev["reviewID"]))
    wanted = protected(rep)
    rep.check("Werte gefragt", "alle %d" % len(wanted), "%d" % len(asked), sorted(asked) == sorted(wanted), component="PII")
    answered = wait_answer(rep, chat)
    rep.check("Antwort", "kommt", "kommt" if answered else "nicht", answered, component="model")
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 1)
    rep.check("Meldung »geschützt«", "keine", "keine" if not masked else "%s Werte" % masked.get("count"), not masked, component="app")
    return {"chat": chat}


def c_auto_default(app, rep, fall):
    set_default(app, "auto")
    rep.step("Vorgabe für neue Chats: Automatisch schützen")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    send(rep, chat, DATA["chat"])
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 60)
    count = (masked or {}).get("count", 0)
    wanted = protected(rep)
    need = at_least(wanted)
    rep.check("Meldung »n neue Werte geschützt«", "≥ %d" % need, str(count), count >= need, component="PII")
    answered = wait_answer(rep, chat)
    rep.check("Antwort ohne Rückfrage", "ja", "ja" if answered else "nein", answered, component="model")
    review = take_review(app, chat, 1)
    rep.check("Prüfung", "keine", "keine" if not review else "kam", not review, component="PII")
    if review:
        decide_review(app, rep, review["reviewID"])
    mode = mode_of(app, chat)
    rep.check("Chat im Dienst", "auto, nicht gewählt", "%s, %s" % (mode.get("mode"), "gewählt" if mode.get("chosen") else "nicht gewählt"),
              mode.get("mode") == "auto" and not mode.get("chosen"), component="PII")
    found = pii(app, "GET", "/v1/sessions/%s/findings?limit=100" % urllib.parse.quote(chat, safe=""))
    rows = found.get("findings") or []
    hit = [f for f in rows if values_in([f.get("text", "")])]
    # PII service 1.9.0: in a chat »Automatisch schützen« such a value is »automatisch geschützt«
    # (auto: true), not a question (»offen«); rating stays "open" for older clients
    auto_masked = [f for f in hit if f.get("masked") and f.get("auto") is True]
    rep.check("Werte gedeckt, automatisch geschützt", "≥ %d" % need, "%d von %d" % (len(auto_masked), len(hit)), len(auto_masked) >= need, component="PII")
    if len(wanted) < len(DATA["werte"]):
        shown = [f for f in hit if not set(values_in([f.get("text", "")])) & set(wanted)]
        rep.check("Werte einer Art, die aus ist", "kein Fund", "%d Funde" % len(shown) if shown else "kein Fund", not shown, component="PII")
    rep.check("Offen im Dienst", "0", str(max(0, (found.get("open") or 0) - (found.get("auto") or 0))),
              (found.get("open") or 0) - (found.get("auto") or 0) <= 0, component="PII")
    return {"chat": chat, "count": count, "mode": mode}


def c_auto_and_back(app, rep, fall):
    set_default(app, "ask")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    first = pii(app, "PUT", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""), {"mode": "auto"})
    rep.check("Umgeschaltet", "auto, gewählt", "%s, %s" % (first.get("mode"), "gewählt" if first.get("chosen") else "nicht gewählt"),
              first.get("mode") == "auto" and first.get("chosen"), component="PII")
    send(rep, chat, DATA["chat"])
    need = at_least(protected(rep))
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 60)
    rep.check("Automatisch geschützt", "≥ %d" % need, str((masked or {}).get("count", 0)), (masked or {}).get("count", 0) >= need, component="PII")
    if not wait_answer(rep, chat):
        rep.fail("keine Antwort des Modells", "model")
        return None
    review = take_review(app, chat, 1)
    rep.check("Prüfung im automatischen Chat", "keine", "keine" if not review else "kam", not review, component="PII")
    back = pii(app, "PUT", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""), {"mode": "ask"})
    rep.check("Zurück: automatisch geschützte Werte", "≥ %d" % need, str(back.get("auto_values")), (back.get("auto_values") or 0) >= need, component="PII")
    send(rep, chat, DATA["chat"])
    ev = take_review(app, chat, 60)
    rep.check("Nächste Nachricht: Prüfung", "kommt", "kommt" if ev else "nicht in 60 s", bool(ev), component="PII")
    if ev:
        asked = values_in(decide_review(app, rep, ev["reviewID"]))
        rep.check("Diese Werte gefragt", "≥ %d" % need, ", ".join(preview(v) for v in asked) or "keine", len(asked) >= need, component="PII")
        answered = wait_answer(rep, chat, 2)
        rep.check("Antwort", "kommt", "kommt" if answered else "nicht", answered, component="model")
    return {"chat": chat, "back": back}


def c_auto_keep(app, rep, fall):
    set_default(app, "ask")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    quoted = urllib.parse.quote(chat, safe="")
    pii(app, "PUT", "/v1/sessions/%s/mode" % quoted, {"mode": "auto"})
    send(rep, chat, DATA["chat"])
    need = at_least(protected(rep))
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 60)
    rep.check("Automatisch geschützt", "≥ %d" % need, str((masked or {}).get("count", 0)), (masked or {}).get("count", 0) >= need, component="PII")
    if not wait_answer(rep, chat):
        rep.fail("keine Antwort des Modells", "model")
        return None
    pii(app, "PUT", "/v1/sessions/%s/mode" % quoted, {"mode": "ask"})
    kept = pii(app, "POST", "/v1/sessions/%s/mode/keep" % quoted, {})
    rep.check("Behalten", "≥ %d behalten, 0 offen" % need, "%s behalten, %s offen" % (kept.get("kept"), kept.get("auto_values")),
              (kept.get("kept") or 0) >= need and kept.get("auto_values") == 0, component="PII")
    send(rep, chat, DATA["chat"])
    ev = take_review(app, chat, 30)
    rep.check("Nächste Nachricht: Prüfung", "keine", "kam" if ev else "keine", not ev, component="PII")
    if ev:
        decide_review(app, rep, ev["reviewID"])
    answered = wait_answer(rep, chat, 2)
    rep.check("Antwort", "kommt", "kommt" if answered else "nicht", answered, component="model")
    other = new_chat(app, rep, made)
    send(rep, other, DATA["chat"])
    ev2 = take_review(app, other, 60)
    rep.check("Neuer Chat: wie neu gefragt", "Prüfung kommt", "kommt" if ev2 else "nicht in 60 s", bool(ev2), component="PII")
    if ev2:
        decide_review(app, rep, ev2["reviewID"])
        wait_answer(rep, other)
    return {"chat": chat, "kept": kept}


def c_own_wins(app, rep, fall):
    set_default(app, "auto")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    own = pii(app, "PUT", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""), {"mode": "ask"})
    rep.step("Vorgabe Automatisch, dieser Chat: %s" % own.get("mode"))
    send(rep, chat, DATA["chat"])
    ev = take_review(app, chat, 60)
    rep.check("Prüfung trotz Vorgabe", "kommt", "kommt" if ev else "nicht in 60 s", bool(ev), component="PII")
    if ev:
        decide_review(app, rep, ev["reviewID"])
        wait_answer(rep, chat)
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 1)
    rep.check("Meldung »geschützt«", "keine", "keine" if not masked else "%s Werte" % masked.get("count"), not masked, component="app")
    return {"chat": chat}


def answered_by(chat):
    """The model of the chat's latest answer, as "provider/model" ("" if none)."""
    for m in answers(chat):
        info = m.get("info") if isinstance(m.get("info"), dict) else m
        model = info.get("model")
        if isinstance(model, dict):
            return "%s/%s" % (model.get("providerID", ""), model.get("id") or model.get("modelID") or "")
        if info.get("providerID") and info.get("modelID"):
            return "%s/%s" % (info["providerID"], info["modelID"])
    return ""


def c_local(app, rep, fall):
    set_default(app, "auto")
    made = STATE["chats"]
    # opencode keeps no model on a chat and ignores one on PATCH (beta 84): the chat is started with
    # Canto the way the app starts a KI-Applikation with its model (session.create with model).
    first = new_chat(app, rep, made)
    where = (listed_one(oc("GET", "/api/session/" + urllib.parse.quote(first, safe=""))).get("location") or {}).get("directory") or ""
    try:
        made_chat = oc("POST", "/api/session", {"location": {"directory": where}, "model": {"providerID": "llmrouter", "id": "canto-4"}})
    except RuntimeError as error:
        rep.fail("Chat mit Canto nicht angelegt (%s) – Werkzeug" % error, "app")
        return None
    chat = listed_one(made_chat).get("id")
    if not chat:
        rep.fail("Chat mit Canto nicht angelegt – Werkzeug", "app")
        return None
    made.append(chat)
    rep.step("Chat mit Canto: %s" % chat)
    send(rep, chat, DATA["chat"])
    answered = wait_answer(rep, chat)
    rep.check("Antwort", "kommt", "kommt" if answered else "nicht", answered, component="model")
    model = answered_by(chat)
    if model and not model.endswith("canto-4"):
        rep.fail("Die Antwort kam von %s, nicht von Canto – Werkzeug" % model, "app")
        return None
    seen = app.call("GET", "pii/chat?id=" + urllib.parse.quote(chat, safe=""))
    rep.check("App: Modell des Chats", "lokal (canto-4)", "%s, %s" % (seen.get("model") or "?", "lokal" if seen.get("local") else "nicht lokal"),
              bool(seen.get("local")), component="app")
    review = take_review(app, chat, 1)
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 1)
    rep.check("Prüfung und Meldung", "keine", "Prüfung" if review else "Meldung" if masked else "keine", not review and not masked, component="PII")
    # Findings in the service may come from the title: opencode writes it with its small model, a
    # cloud model, and that request is masked as it should be (beta 86) – not checked here.
    return {"chat": chat, "seen": seen}


def c_translation_auto(app, rep, fall):
    u = ue()
    page = u.view(app, True)
    before = page.get("settings") or {}
    STATE["ue"] = before
    clouds = page.get("cloud_models") or []
    if not clouds:
        rep.fail("kein Cloud-Modell angeboten", "app")
        return None
    values = protected(rep, DATA["uebersetzung"])
    if not values:
        rep.skip(pii_arten.of(rep).skip_reason([DATA["arten"][v] for v in DATA["arten"] if v in DATA["uebersetzung"]]) or "Art aus")
        return None
    u.settings(app, dict(before, cloud_model="rhapsody-4.1", pii_auto=True, target="en"))
    rep.step("Übersetzungen: Neue Funde bei »Cloud«: Automatisch schützen")
    u.qa_flag(app, "")
    try:
        job = u.start(app, {"kind": "text", "text": DATA["uebersetzung"], "to": "en", "where": "cloud", "model": "rhapsody-4.1"})
        session = "uebersetzung-" + job["id"]
        j = u.follow(app, rep, job["id"])
        review = app.take_event("pii", lambda d: d.get("sessionID") == session, 1)
        rep.check("Prüfung", "keine", "keine" if not review else "kam", not review, component="PII")
        rep.check("Zustand", "done", (j or {}).get("state", "?") + (" – " + j["error"] if j and j.get("error") else ""), bool(j) and j.get("state") == "done", component="app")
        if not j or j.get("state") != "done":
            return job
        sent = " ".join(s.get("sent", "") for s in u.qa_log(app, job["id"]))
        leaked = [v for v in values if v.replace(" ", "") in sent.replace(" ", "")]
        rep.check("An die Cloud", "nur Platzhalter", ", ".join(preview(v) for v in leaked) or ("Platzhalter" if "[[" in sent else "nichts gesehen"),
                  not leaked and "[[" in sent, component="PII")
        back = [v for v in values if v.replace(" ", "") not in (j.get("result") or "").replace(" ", "")]
        rep.check("Werte zurück", "alle", ("fehlt: " + ", ".join(preview(v) for v in back)) if back else "alle", not back, component="PII")
        return job
    finally:
        u.qa_flag(app)


# ---- the window (abnahme-gui on the host) ------------------------------------------------------

def GUI_FILES(fall):
    return []  # the window cases need no files

def top_chats():
    """The newest chats of opencode's service (without sub-chats), newest first."""
    return [s["id"] for s in listed(oc("GET", "/api/session?limit=20&order=desc&archived=false&parentID=null")) if s.get("id")]


def gui_vorher(app, rep, fall):
    set_default(app, "ask")
    rep.step("Vorgabe für neue Chats: Ich entscheide")
    return top_chats()


# The window cases that open a chat (judged and deleted afterwards).
CHAT_CASES = ("gui-chat-menue", "gui-automatisch-geschuetzt")


def window_chat(prev):
    """The chat the window opened: the newest one that was not there before (None if none)."""
    known = set(prev.get("jobs") or [])
    new = [c for c in top_chats() if c not in known]
    return new[0] if new else None


def gui_job(app, rep, fall, prev):
    """The chat the window opened (gui-chat-menue, gui-automatisch-geschuetzt)."""
    if fall["id"] not in CHAT_CASES:
        return None
    chat = window_chat(prev)
    if chat:
        STATE["chats"].append(chat)
        rep.step("Chat des Fensters: %s" % chat)
    return {"chat": chat} if chat else None


AUTO_FILE = "automatisch.json"  # what gui_warte saw while the chat was »Automatisch schützen«


def findings_of(app, chat):
    return pii(app, "GET", "/v1/sessions/%s/findings?limit=200" % urllib.parse.quote(chat, safe=""))


def gui_warte(app, rep, fall, prev, n):
    """The driver's step warte_antwort: waits until the window's chat has answered turn n. In
    gui-automatisch-geschuetzt it also notes how the service lists the values while the chat is still
    »Automatisch schützen« (auto flag, `open`, `auto` – service 1.9.0); p_auto_geschuetzt judges it."""
    chat = None
    end = time.time() + 30
    while not chat and time.time() < end:
        chat = window_chat(prev)
        if not chat:
            time.sleep(1)
    if not chat:
        rep.step("kein neuer Chat des Fensters")
        return
    rep.step("Chat des Fensters: %s" % chat)
    if not wait_answer(rep, chat, n):
        rep.step("Runde %d: keine fertige Antwort im Zeitlimit" % n)
    if fall["id"] != "gui-automatisch-geschuetzt":
        return
    found = findings_of(app, chat)
    rows = found.get("findings") or []
    seen = {"mode": mode_of(app, chat), "open": found.get("open"), "auto": found.get("auto"),
            "rows": [{"entity_type": f.get("entity_type"), "masked": bool(f.get("masked")), "rating": f.get("rating"),
                      "auto": f.get("auto") is True, "hash": _key(f.get("text", ""))} for f in rows]}
    review = take_review(app, chat, 1)
    seen["review"] = bool(review)
    if review:
        decide_review(app, rep, review["reviewID"])
    with open(os.path.join(os.path.dirname(rep.dir), AUTO_FILE), "w", encoding="utf-8") as f:
        json.dump(seen, f)
    rep.step("Im Dienst (noch automatisch): %d Werte, open %s, auto %s" % (len(rows), found.get("open"), found.get("auto")))


def _key(text):
    """A value only as a short hash: the stored files name no value."""
    import hashlib
    return hashlib.sha256(text.replace(" ", "").lower().encode()).hexdigest()[:12]


def p_default_auto(app, rep, fall, job):
    state = app.call("GET", "pii")
    rep.check("Vorgabe gemerkt", "Automatisch", "Automatisch" if state.get("chatAuto") else "Ich entscheide", bool(state.get("chatAuto")), component="app")


def p_chat_menu(app, rep, fall, job):
    if not job:
        rep.fail("das Fenster hat keinen neuen Chat geöffnet", "app")
        return
    mode = mode_of(app, job["chat"])
    rep.check("Chat im Dienst", "auto, gewählt", "%s, %s" % (mode.get("mode"), "gewählt" if mode.get("chosen") else "nicht gewählt"),
              mode.get("mode") == "auto" and mode.get("chosen"), component="PII")


def p_auto_geschuetzt(app, rep, fall, job):
    """gui-automatisch-geschuetzt: while »Automatisch schützen« (gui_warte's note) every value auto
    and none open; afterwards (»Ich entscheide«) the chat is ask and chosen; the place and the firm in
    free text no finding, the firms of the column »Firma« found and masked (PII service 1.9.0) – as
    far as the service's type states say so (1.10.0, lib/pii_arten.py)."""
    if not job:
        rep.fail("das Fenster hat keinen neuen Chat geöffnet", "app")
        return
    chat = job["chat"]
    data = DATA["frei_und_tabelle"]
    try:
        with open(os.path.join(os.path.dirname(rep.dir), AUTO_FILE), encoding="utf-8") as f:
            seen = json.load(f)
    except (OSError, ValueError):
        seen = None
    if seen is None:
        rep.fail("keine Notiz aus dem Warten auf die Antwort (%s)" % AUTO_FILE, "app")
        return
    # What is masked follows the type states of the service (lib/pii_arten.py); with its starting
    # values (places off, firms only in columns) these are 7 values: person, IBAN, phone, the two
    # names and the two firms of the table.
    arten = pii_arten.of(rep)
    free = protected(rep, data["text"])
    columns = [v for v, t in [(v, "PERSON") for v in data["personen_spalte"]] + [(v, "ORGANIZATION") for v in data["firmen_spalte"]]
               if arten.in_column(t)]
    firm_free = arten.in_text("ORGANIZATION")
    expected = free + columns + ([data["firma_frei"]] if firm_free else [])
    need = at_least(expected, 5)
    rep.check("Prüfung im automatischen Chat", "keine", "kam" if seen.get("review") else "keine", not seen.get("review"), component="PII")
    rows = seen.get("rows") or []
    autos = [r for r in rows if r.get("auto") and r.get("masked")]
    rep.check("Automatisch: Werte auto und gedeckt", "alle, ≥ %d" % need, "%d von %d" % (len(autos), len(rows)),
              len(rows) >= need and len(autos) == len(rows), component="PII")
    still_open = (seen.get("open") or 0) - (seen.get("auto") or 0)
    rep.check("Automatisch: offen", "0", str(still_open), still_open <= 0 and (seen.get("auto") or 0) >= need, component="PII")
    mode = mode_of(app, chat)
    rep.check("Danach im Dienst", "ask, gewählt", "%s, %s" % (mode.get("mode"), "gewählt" if mode.get("chosen") else "nicht gewählt"),
              mode.get("mode") == "ask" and mode.get("chosen"), component="PII")
    found = findings_of(app, chat)
    now = found.get("findings") or []
    texts = {_key(f.get("text", "")): f for f in now}
    rep.check("Zurück: offen", "≥ %d" % need, str(found.get("open")), (found.get("open") or 0) >= need and not found.get("auto"), component="PII")
    rep.write("werte.json", [{"entity_type": f.get("entity_type"), "masked": f.get("masked"), "rating": f.get("rating"),
                              "auto": f.get("auto")} for f in now])

    def near(value):
        # also a part of it (»Kranichsteiner« as a person would mask the firm in the text as well)
        return texts.get(_key(value)) or next((f for f in now if (f.get("text") or "").strip() and (
            value.lower() in f["text"].lower() or f["text"].strip().lower() in value.lower())), None)

    # Graz is a place everybody knows: never a finding, also with places switched on (orte.py).
    hit = near(data["ort"])
    rep.check("Ort im Text" + (" (bekannter Ort)" if arten.in_text("LOCATION") else ""), "kein Fund",
              "Fund (%s)" % hit.get("entity_type") if hit else "kein Fund", not hit, component="PII")
    hit = near(data["firma_frei"])
    if firm_free:
        rep.check("Firma im Text (Firmen an)", "ORGANIZATION, gedeckt",
                  "%s, %s" % (hit.get("entity_type"), "gedeckt" if hit.get("masked") else "nicht gedeckt") if hit else "kein Fund",
                  bool(hit) and hit.get("entity_type") == "ORGANIZATION" and bool(hit.get("masked")), component="PII")
    else:
        rep.check("Firma im Text", "kein Fund", "Fund (%s)" % hit.get("entity_type") if hit else "kein Fund", not hit, component="PII")
    for value in data["firmen_spalte"]:
        hit = texts.get(_key(value))
        if arten.in_column("ORGANIZATION"):
            rep.check("Spalte Firma: %s" % preview(value), "ORGANIZATION, gedeckt",
                      "%s, %s" % (hit.get("entity_type"), "gedeckt" if hit.get("masked") else "nicht gedeckt") if hit else "kein Fund",
                      bool(hit) and hit.get("entity_type") == "ORGANIZATION" and bool(hit.get("masked")), component="PII")
        else:
            rep.check("Spalte Firma: %s (Firmen aus)" % preview(value), "nicht als Firma gedeckt",
                      "%s, %s" % (hit.get("entity_type"), "gedeckt" if hit.get("masked") else "nicht gedeckt") if hit else "kein Fund",
                      not (hit and hit.get("entity_type") == "ORGANIZATION"), component="PII")
    joined = " ".join(f.get("text") or "" for f in now).replace(" ", "").lower()
    wanted = free + [v for v in data["personen_spalte"] if arten.in_column("PERSON")]
    people = [v for v in wanted if v.replace(" ", "").lower() not in joined]
    rep.check("Person, IBAN, Telefon, Namen der Tabelle", "gefunden" if wanted else "–",
              ("fehlt: " + ", ".join(preview(v) for v in people)) if people else "gefunden", not people, component="PII")
    plain = [v for v in DATA["werte"] + data["personen_spalte"] if v not in wanted]
    if plain:
        shown = [v for v in plain if v.replace(" ", "").lower() in joined]
        rep.check("Werte einer Art, die aus ist", "kein Fund", ("Fund: " + ", ".join(preview(v) for v in shown)) if shown else "kein Fund",
                  not shown, component="PII")
