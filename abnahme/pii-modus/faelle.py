"""Acceptance cases of the PII mode per chat (»Ich entscheide« / »Automatisch schützen«, brain-setup
0.22.0, plugin 0.21.0, PII service 1.7.0): real chats of the running app with the default model
(Rhapsody 4.1, a cloud model, so every request goes through the PII service), the default for new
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
    rep.step("Neuer Chat %s" % res["id"])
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
    rep.check("Werte gefragt", "alle %d" % len(DATA["werte"]), "%d" % len(asked), len(asked) == len(DATA["werte"]), component="PII")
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
    rep.check("Meldung »n neue Werte geschützt«", "≥ 2", str(count), count >= 2, component="PII")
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
    open_masked = [f for f in hit if f.get("masked") and f.get("rating") == "open"]
    rep.check("Werte gedeckt, offen", "≥ 2", "%d von %d" % (len(open_masked), len(hit)), len(open_masked) >= 2, component="PII")
    return {"chat": chat, "count": count, "mode": mode}


def c_auto_and_back(app, rep, fall):
    set_default(app, "ask")
    made = STATE["chats"]
    chat = new_chat(app, rep, made)
    first = pii(app, "PUT", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""), {"mode": "auto"})
    rep.check("Umgeschaltet", "auto, gewählt", "%s, %s" % (first.get("mode"), "gewählt" if first.get("chosen") else "nicht gewählt"),
              first.get("mode") == "auto" and first.get("chosen"), component="PII")
    send(rep, chat, DATA["chat"])
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 60)
    rep.check("Automatisch geschützt", "≥ 2", str((masked or {}).get("count", 0)), (masked or {}).get("count", 0) >= 2, component="PII")
    if not wait_answer(rep, chat):
        rep.fail("keine Antwort des Modells", "model")
        return None
    review = take_review(app, chat, 1)
    rep.check("Prüfung im automatischen Chat", "keine", "keine" if not review else "kam", not review, component="PII")
    back = pii(app, "PUT", "/v1/sessions/%s/mode" % urllib.parse.quote(chat, safe=""), {"mode": "ask"})
    rep.check("Zurück: automatisch geschützte Werte", "≥ 2", str(back.get("auto_values")), (back.get("auto_values") or 0) >= 2, component="PII")
    send(rep, chat, DATA["chat"])
    ev = take_review(app, chat, 60)
    rep.check("Nächste Nachricht: Prüfung", "kommt", "kommt" if ev else "nicht in 60 s", bool(ev), component="PII")
    if ev:
        asked = values_in(decide_review(app, rep, ev["reviewID"]))
        rep.check("Diese Werte gefragt", "≥ 2", ", ".join(preview(v) for v in asked) or "keine", len(asked) >= 2, component="PII")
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
    masked = app.take_event("piimasked", lambda d: d.get("sessionID") == chat, 60)
    rep.check("Automatisch geschützt", "≥ 2", str((masked or {}).get("count", 0)), (masked or {}).get("count", 0) >= 2, component="PII")
    if not wait_answer(rep, chat):
        rep.fail("keine Antwort des Modells", "model")
        return None
    pii(app, "PUT", "/v1/sessions/%s/mode" % quoted, {"mode": "ask"})
    kept = pii(app, "POST", "/v1/sessions/%s/mode/keep" % quoted, {})
    rep.check("Behalten", "≥ 2 behalten, 0 offen", "%s behalten, %s offen" % (kept.get("kept"), kept.get("auto_values")),
              (kept.get("kept") or 0) >= 2 and kept.get("auto_values") == 0, component="PII")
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
    # Canto 4 the way the app starts a KI-Applikation with its model (session.create with model).
    first = new_chat(app, rep, made)
    where = (listed_one(oc("GET", "/api/session/" + urllib.parse.quote(first, safe=""))).get("location") or {}).get("directory") or ""
    try:
        made_chat = oc("POST", "/api/session", {"location": {"directory": where}, "model": {"providerID": "llmrouter", "id": "canto-4"}})
    except RuntimeError as error:
        rep.fail("Chat mit Canto 4 nicht angelegt (%s) – Werkzeug" % error, "app")
        return None
    chat = listed_one(made_chat).get("id")
    if not chat:
        rep.fail("Chat mit Canto 4 nicht angelegt – Werkzeug", "app")
        return None
    made.append(chat)
    rep.step("Chat mit Canto 4: %s" % chat)
    send(rep, chat, DATA["chat"])
    answered = wait_answer(rep, chat)
    rep.check("Antwort", "kommt", "kommt" if answered else "nicht", answered, component="model")
    model = answered_by(chat)
    if model and not model.endswith("canto-4"):
        rep.fail("Die Antwort kam von %s, nicht von Canto 4 – Werkzeug" % model, "app")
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
        leaked = [v for v in DATA["werte"] if v.replace(" ", "") in sent.replace(" ", "")]
        rep.check("An die Cloud", "nur Platzhalter", ", ".join(preview(v) for v in leaked) or ("Platzhalter" if "[[" in sent else "nichts gesehen"),
                  not leaked and "[[" in sent, component="PII")
        back = [v for v in DATA["werte"][:2] if v.replace(" ", "") not in (j.get("result") or "").replace(" ", "")]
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


def gui_job(app, rep, fall, prev):
    """The chat the window opened (gui-chat-menue): the newest one that was not there before."""
    if fall["id"] != "gui-chat-menue":
        return None
    known = set(prev.get("jobs") or [])
    new = [c for c in top_chats() if c not in known]
    if new:
        STATE["chats"].append(new[0])
        rep.step("Chat des Fensters: %s" % new[0])
    return {"chat": new[0]} if new else None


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
