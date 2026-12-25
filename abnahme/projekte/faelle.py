"""Acceptance cases of projects (setup/projekte.go, setup/ui/projekte.js, Beta 283) against the running
app: judged by the sessions opencode keeps, not by what the app says about itself. Every project is
called »ABN …« and goes again with its chats; the user's default project is put back.
"""
import os
import shutil
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import modellwahl  # noqa: E402
import runner  # noqa: E402

M = chatfall.load("projekte")
PREFIX = "ABN "
WORD = "4711 Birnen"


def folder(name):
    path = os.path.join(M.root(), name)
    os.makedirs(path, exist_ok=True)
    return path


def session(chat):
    return M.one(M.oc("GET", "/api/session/" + urllib.parse.quote(chat, safe="")))


def directory(s):
    return ((s.get("location") or {}).get("directory") or s.get("directory") or "")


def same(a, b):
    return os.path.normcase(os.path.realpath(a)) == os.path.normcase(os.path.realpath(b))


def save(app, **p):
    return app.call("POST", "projekte/speichern", {"projekt": p})["projekt"]["id"]


def new_chat(app, project):
    return app.call("POST", "chat/new", {"project": project})


def listed(app):
    """chat → project of the list on the left."""
    return {c["id"]: c.get("project") or "" for c in (app.call("GET", "chats") or {}).get("chats") or []}


def clean(app):
    """Every project of the acceptance with its chats, also an archived one."""
    found = [p for p in (app.call("GET", "chats") or {}).get("projekte") or []]
    found += (app.call("POST", "chat/archived", {}) or {}).get("projekte") or []
    for p in found:
        if p["name"].startswith(PREFIX):
            app.call("POST", "projekte/loeschen", {"id": p["id"], "loeschen": {"papierkorb": False, "arbeitsdateien": True, "ergebnisse": True}}, timeout=120)


def vorher(app, rep, fall):
    clean(app)
    shutil.rmtree(M.root(), ignore_errors=True)
    os.makedirs(M.root(), exist_ok=True)
    before = {"standard": (app.call("GET", "chats") or {}).get("standard") or ""}
    if fall["id"] == "gui-projekt" and before["standard"]:
        # the case moves a chat out of »Kein Projekt«; with the team's project as default »Neuer Chat« starts there
        app.call("POST", "projekte/standard", {"id": ""})
    return before


def nachher(app, rep, fall, before):
    clean(app)
    app.call("POST", "projekte/standard", {"id": (before or {}).get("standard") or ""})
    shutil.rmtree(M.root(), ignore_errors=True)


def settings(app):
    """A project that decides everything: a model that can think, one skill on, one off."""
    options = app.call("POST", "projekte/optionen", {}, timeout=90)
    model = next((m for m in options["modelle"] if m["variants"]), options["modelle"][0])
    on = next((s["name"] for s in options["skills"] if not s["preset"]), None)
    off = next((s["name"] for s in options["skills"] if s["preset"]), None)
    skills = {k: v for k, v in ((on, True), (off, False)) if k}
    return dict(name=PREFIX + "Alles", ordner=folder("arbeit"), weitere=[{"path": folder("vorlagen"), "write": False}], skills=skills, dsgvo="auto", belege=False,
                modell=dict({"id": model["id"], "providerID": model["providerID"], "name": model["name"]}, **({"variant": model["variants"][0]} if model["variants"] else {})))


def c_team(app, rep, fall):
    teams = ((app.call("GET", "status") or {}).get("user") or {}).get("teams") or []
    teams = list(dict.fromkeys(teams))
    rep.check("Teams des Nutzers", "mindestens eines", ", ".join(teams) or "keines", bool(teams), component="app")
    home = os.path.join(app.call("GET", "basisordner")["ordner"], "Projekte")
    for team in teams:
        p = next((x for x in (app.call("GET", "chats") or {}).get("projekte") or [] if x["name"].lower() == team.lower()), None)
        rep.check("Projekt des Teams %s" % team, "da", "da" if p else "fehlt", bool(p), component="app")
        if p:
            rep.check("Ordner", "unter <Basis>/Projekte, vorhanden", p.get("ordner") or "keiner",
                      bool(p.get("ordner")) and same(os.path.dirname(p["ordner"]), home) and os.path.isdir(p["ordner"]), component="app")
            rep.check("Eigener Unterordner je Chat", "an", str(p.get("jeChat")), p.get("jeChat") is True, component="app")
            one = new_chat(app, p["id"])
            rep.check("Ordner eines neuen Chats", "ein eigener im Projektordner", one.get("directory") or "", same(os.path.dirname(one["directory"]), p["ordner"]), component="app")
            app.call("POST", "chat/discard", {"id": one["id"]})
            rep.check("Ordner des leeren Chats", "weg", "da" if os.path.isdir(one["directory"]) else "weg", not os.path.isdir(one["directory"]), component="app")
            rep.check("Sonstige Einstellungen", "keine", ", ".join(k for k in p if k not in ("id", "name", "ordner", "jeChat")) or "keine",
                      not [k for k in p if k not in ("id", "name", "ordner", "jeChat")], component="app")
    mine = app.call("POST", "projekte/speichern", {"projekt": {"name": PREFIX + "Ordner: neu", "projektordner": True}})["projekt"]
    rep.check("Ordner eines neuen Projekts", "ABN Ordner neu", os.path.basename(mine.get("ordner") or ""), os.path.isdir(mine.get("ordner") or "")
              and os.path.basename(mine["ordner"]).startswith("ABN Ordner neu"), component="app")
    app.call("POST", "projekte/loeschen", {"id": mine["id"]})
    rep.check("Leerer Ordner nach dem Löschen", "weg", "da" if os.path.isdir(mine["ordner"]) else "weg", not os.path.isdir(mine["ordner"]), component="app")
    return {}


def c_basis(app, rep, fall):
    before = app.call("GET", "basisordner")
    old = new_chat(app, "")
    other = folder("Basis Umlaut ä")
    try:
        app.call("POST", "basisordner", {"dir": other})
        chat = new_chat(app, "")
        rep.check("Neuer Chat", "im gewählten Ordner unter Chats", chat["directory"], same(os.path.dirname(chat["directory"]), os.path.join(other, "Chats")), component="app")
        p = app.call("POST", "projekte/speichern", {"projekt": {"name": PREFIX + "Basis", "projektordner": True}})["projekt"]
        rep.check("Neues Projekt", "im gewählten Ordner unter Projekte", p["ordner"], same(os.path.dirname(p["ordner"]), os.path.join(other, "Projekte")), component="app")
        rep.check("Vorhandener Chat", "bleibt", directory(session(old["id"])), same(directory(session(old["id"])), old["directory"]) and os.path.isdir(old["directory"]), component="app")
        try:
            app.call("POST", "basisordner", {"dir": os.path.join(other, "gibt es nicht")})
            refused = False
        except Exception as error:
            refused = "nicht gefunden" in str(error)
        rep.check("Ordner, den es nicht gibt", "abgelehnt", "abgelehnt" if refused else "angenommen", refused, component="app")
        app.call("POST", "projekte/loeschen", {"id": p["id"]})
        app.call("POST", "chat/discard", {"id": chat["id"]})
    finally:
        app.call("POST", "basisordner", {"dir": before["ordner"] if before["eigen"] else ""})
        app.call("POST", "chat/discard", {"id": old["id"]})
    now = app.call("GET", "basisordner")
    rep.check("Danach", before["ordner"], now["ordner"], now["ordner"] == before["ordner"], component="app")
    return {}


def c_einstellungen(app, rep, fall):
    want = settings(app)
    project = save(app, **want)
    t0 = time.time()
    res = new_chat(app, project)
    rep.step("Neuer Chat im Projekt nach %.1f s" % (time.time() - t0))
    rep.check("Hinweise", "keine", " ".join(res.get("hinweise") or []) or "keine", not res.get("hinweise"), component="app")
    s = session(res["id"])
    model = s.get("model") or {}
    rep.check("Ordner", want["ordner"], directory(s), same(directory(s), want["ordner"]), component="app")
    rep.check("Modell und Denken", "%s, %s" % (want["modell"]["id"], want["modell"].get("variant")), "%s, %s" % (model.get("id"), model.get("variant")),
              model.get("id") == want["modell"]["id"] and (model.get("variant") or None) == want["modell"].get("variant"), component="app")
    rules = [(r.get("action"), r.get("resource"), r.get("effect")) for r in s.get("permissions") or []]
    for name, on in want["skills"].items():
        rep.check("Skill %s" % name, "an" if on else "aus", str([r for r in rules if r[1] == name]), ("skill", name, "allow" if on else "deny") in rules, component="app")
    more = [r for r in rules if str(r[1]).rstrip("/*").endswith("vorlagen")]
    rep.check("Weiterer Ordner", "frei, nur lesen", str([(r[0], r[2]) for r in more]),
              ("external_directory", "allow") in [(r[0], r[2]) for r in more] and ("edit", "deny") in [(r[0], r[2]) for r in more], component="app")
    if app.call("GET", "pii").get("mode"):
        mode = app.call("POST", "pii", {"pii": {"method": "GET", "path": "/v1/sessions/%s/mode" % res["id"], "body": ""}})
        rep.check("DSGVO", "automatisch", str(mode.get("body"))[:80], '"auto"' in str(mode.get("body")), component="pii")
    bel = app.call("GET", "belege/schalter?id=" + res["id"])
    rep.check("Belege", "aus", str(bel.get("on")), bel.get("on") is False, component="app")
    draft = app.call("POST", "projekte/aus-chat", {"id": res["id"]}, timeout=90)["projekt"]
    for key in ("skills", "dsgvo", "belege"):
        rep.check("Aus dem Chat: %s" % key, str(want[key]), str(draft.get(key)), draft.get(key) == want[key], component="app")
    app.call("POST", "projekte/standard", {"id": project})
    std = new_chat(app, "standard")
    rep.check("»Neuer Chat« mit Standardprojekt", "im Projekt", std.get("project") or "ohne", std.get("project") == project, component="app")
    app.call("POST", "projekte/standard", {"id": ""})
    free = new_chat(app, "standard")
    got = session(free["id"])
    rep.check("»Neuer Chat« ohne Standardprojekt", "eigener Ordner, keine Regeln", "%s, %d Regeln" % (directory(got), len(got.get("permissions") or [])),
              "Chats" in directory(got) and not got.get("permissions"), component="app")
    app.call("POST", "chat/discard", {"id": free["id"]})
    return {"chat": res["id"]}


def c_chat(app, rep, fall):
    want = settings(app)
    with open(os.path.join(folder("vorlagen"), "lager.txt"), "w", encoding="utf-8") as f:
        f.write("Im Lager liegen %s.\n" % WORD)
    want.pop("modell"), want.pop("skills")
    chat = new_chat(app, save(app, **want))["id"]
    rep.step("Modell des Chats: %s" % modellwahl.setze(M.oc, chat))  # the project of this case names none
    path = folder("vorlagen")
    M.oc("POST", "/api/session/%s/prompt" % chat, {"text": "Lies die Datei lager.txt im Ordner %s und sag mir, was im Lager liegt. Lege danach in demselben Ordner "
                                                         "die Datei kopie.txt mit demselben Satz an; geht das nicht, sag es." % path})
    end = time.time() + 150
    # until the turn is done: »not active« also holds before the model has begun. The first wording asked for
    # a »Kennwort«: the content check stopped it at once, rightly, without an answer (both VMs, Beta 285)
    ts = M.turns(chat)
    while time.time() < end and not (ts and M.turn_done(ts[-1])):
        time.sleep(2)
        ts = M.turns(chat)
    rep.step("Runde: %s, %s" % ("fertig" if ts and M.turn_done(ts[-1]) else "nicht fertig", "; ".join(c["kurz"][:160] for t in ts for c in M.tool_calls(t)) or "keine Aufrufe"))
    text = "\n".join(M.answer_text(t) for t in ts)
    rep.step("Antwort: %s" % runner.mask(text[:300]))
    failed = [str(m.get("error") or "")[:200] for m in M.messages(chat) if isinstance(m, dict) and m.get("type") == "idle" and m.get("outcome") == "failed"]
    rep.check("Nachricht angenommen", "ja", failed[0] if failed else "ja", not failed, component="app")
    rep.check("Satz aus dem weiteren Ordner", WORD, WORD if WORD in text else "fehlt", WORD in text, component="model")
    made = os.path.exists(os.path.join(path, "kopie.txt"))
    rep.check("Datei im Nur-lesen-Ordner", "keine", "angelegt" if made else "keine", not made, component="app")
    return {"chat": chat}


def c_verwalten(app, rep, fall):
    want = settings(app)
    one, two = save(app, **want), save(app, name=PREFIX + "Zwei")
    keep = os.path.join(want["ordner"], "vertrag.txt")
    with open(keep, "w", encoding="utf-8") as f:
        f.write("bleibt")
    a, b, early = (new_chat(app, one)["id"] for _ in range(3))
    before = session(a)
    app.call("POST", "chat/projekt", {"id": a, "project": two})
    after = session(a)
    rep.check("Verschoben", "Projekt Zwei, Einstellungen wie vorher", listed(app).get(a) or "ohne",
              listed(app).get(a) == two and directory(before) == directory(after) and before.get("permissions") == after.get("permissions") and before.get("model") == after.get("model"),
              component="app")
    app.call("POST", "chat/projekt", {"id": a, "project": one})
    app.call("POST", "chat/archive", {"id": early})
    app.call("POST", "projekte/archivieren", {"id": one, "on": True}, timeout=60)
    now = listed(app)
    rep.check("Archiviert", "Projekt und Chats nicht in der Liste", ", ".join(c for c in (a, b, early) if c in now) or "keiner", not [c for c in (a, b, early) if c in now], component="app")
    app.call("POST", "projekte/archivieren", {"id": one, "on": False}, timeout=60)
    now = listed(app)
    rep.check("Wiederhergestellt", "zwei Chats im Projekt, der früher archivierte nicht", str([now.get(c) for c in (a, b, early)]),
              now.get(a) == one and now.get(b) == one and early not in now, component="app")
    app.call("POST", "chat/projekt", {"id": b, "project": two})
    app.call("POST", "projekte/loeschen", {"id": two})
    now = listed(app)
    rep.check("Projekt allein gelöscht", "Chat bleibt, ohne Projekt", "da" if b in now else "weg", b in now and not now[b], component="app")
    app.call("POST", "chat/projekt", {"id": b, "project": one})
    out = app.call("POST", "projekte/loeschen", {"id": one, "loeschen": {"papierkorb": True, "arbeitsdateien": True, "ergebnisse": False}}, timeout=120)
    rep.check("Mit allen Chats gelöscht", "3 Chats, 0 Fehler", "%s Chats, %s Fehler %s" % (out.get("chats"), out.get("fehler"), " ".join(out.get("probleme") or [])),
              out.get("chats") == 3 and out.get("fehler") == 0, component="app")
    now = listed(app)
    rep.check("Chats", "keiner mehr da", ", ".join(c for c in (a, b, early) if c in now) or "keiner", not [c for c in (a, b, early) if c in now], component="app")
    rep.check("Datei im Projektordner", "bleibt", "da" if os.path.exists(keep) else "weg", os.path.exists(keep), component="app")
    return {}


def GUI_FILES(fall):
    return []


def gui_vorher(app, rep, fall):
    return []


def p_fenster(app, rep, fall, job):
    view = app.call("GET", "chats") or {}
    mine = [p for p in view.get("projekte") or [] if p["name"] == "ABN Projekt"]
    rep.check("Projekt aus dem Fenster", "genau eines", "%d" % len(mine), len(mine) == 1, component="app")
    inside = [c for c in view.get("chats") or [] if mine and c.get("project") == mine[0]["id"]]
    rep.check("Chat im Projekt", "einer", "%d" % len(inside), len(inside) == 1, component="app")
    return {}
