"""Acceptance cases of »Chats löschen« (docs/plan-loeschen-dsgvo.md, stage 9; brain-setup 0.34.0–
0.35.x, plugin 0.30.0): the settings »Chats aufräumen« with the manifest's default, »Löschen …« at a
chat (with and without its results), the wastebasket's »Wiederherstellen«, and the automatic
deletion by the update service with the test switch (minutes instead of days, only on channel beta).

All GUI cases: the window is operated by the host's driver (abnahme/gui); the guest prepares the
chats (vorher), waits where the window cannot tell (gui_warte) and checks (p_*). The chats with
results ask Lyric for one turn through the PII service (made-up values, daten/bank.json), so
the PII service holds values of the chat that have to go with it.

The automatic cases switch the update service's test mode on (~/.brain-setup/aufraeumen-test.json)
– it applies to EVERY chat of the device: each other chat is marked »Behalten« for the case and the
list put back afterwards. What a broken-off case left (the switch, the list, its wastebasket
entries) goes with --aufraeumen (aufraeumen_reste).

Not here (by hand of the main agent, they need the router's side): the data protection search, the
data protection deletion and deleting a person (abnahme/loeschen/README.md).
"""
import json
import os
import shutil
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import aufraeumen  # noqa: E402
import chatfall  # noqa: E402
import ordner  # noqa: E402
import modellwahl  # noqa: E402
import runner  # noqa: E402

M = chatfall.load("loeschen")
DOCS = os.path.join(HERE, "daten")
with open(os.path.join(DOCS, "bank.json"), encoding="utf-8") as _f:
    BANK = json.load(_f)

# The chats of the cases, by their titles (the window's steps click them by name; --aufraeumen finds
# their wastebasket entries by them).
TITLES = {
    "gui-chat-loeschen": ["Abnahme Loeschprobe"],
    "gui-chat-loeschen-ergebnisse": ["Abnahme Ergebnisprobe"],
    "papierkorb-wiederherstellen": ["Abnahme Rueckholprobe"],
    "gui-chat-ordner": ["Abnahme Leerordner", "Abnahme Eigendatei"],
    "auto-frist": ["Abnahme Ruhechat", "Abnahme Offenchat"],
    "auto-behalten": ["Abnahme Behaltchat", "Abnahme Faelligchat"],
}
ALL_TITLES = {t for ts in TITLES.values() for t in ts}
# The test switch per case: the period and the notice in minutes (setup/aufraeumen.go cleanupTest).
SWITCH = {"auto-frist": {"minuten": 2, "ankuendigung_minuten": 1},
          "auto-behalten": {"minuten": 2, "ankuendigung_minuten": 3}}
OPENED_EVERY = 20   # s: auto-frist marks »Abnahme Offenchat« as opened, as a window that shows it
AUTO_WAIT = 330     # s: the longest the update service may take for the chat that is due


def GUI_FILES(fall):
    return []


# ---- the device ---------------------------------------------------------------------------------

def base():
    return os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup")


def switch_file():
    return os.path.join(base(), "aufraeumen-test.json")


def kept_file():
    return os.path.join(base(), "chats-behalten.json")


def note_file(chat):
    return os.path.join(base(), "chats", chat + ".json")


def backup_file():
    """What a case changed outside the app, until its clean-up put it back (--aufraeumen reads it)."""
    return os.path.join(runner.guest_folder(), "loeschen", "vorher.json")


def read_raw(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except OSError:
        return None


def write_raw(path, text):
    """The file as it was: its text, or no file (None)."""
    if text is None:
        try:
            os.remove(path)
        except FileNotFoundError:
            pass
        return
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def read_json(path, default=None):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return default


def channel():
    return (read_json(os.path.join(base(), "settings.json"), {}) or {}).get("channel") or "stable"


def session(chat):
    """The chat as opencode has it, None when it is gone."""
    try:
        return M.one(M.oc("GET", "/api/session/" + urllib.parse.quote(chat, safe="")))
    except RuntimeError as error:
        if "opencode 404" in str(error):
            return None
        raise


def all_chats():
    out = []
    for archived in ("false", "true"):
        out += M.listed(M.oc("GET", "/api/session?limit=400&order=desc&archived=%s&parentID=null" % archived))
    return [s for s in out if s.get("id") and not s.get("parentID")]


def pii_tokens(chat):
    """How many values the PII service keeps for the chat (never the values); None if out of reach."""
    try:
        status, data = aufraeumen.Device().pii("GET", "/v1/sessions/%s/tokens" % urllib.parse.quote(chat, safe=""))
    except aufraeumen.Unreachable:
        return None
    if status in (403, 404):
        return 0
    if status != 200:
        return None
    return len((data or {}).get("tokens") or {})


def bin_entries(app):
    return app.call("POST", "bin", {}).get("eintraege") or []


def bin_of(app, chat):
    return [e for e in bin_entries(app) if e.get("chat") == chat and e.get("art") == "chat"]


def rule(app):
    return app.call("POST", "cleanup", {})


def same(a, b):
    return os.path.normcase(os.path.normpath(a or "")) == os.path.normcase(os.path.normpath(b or ""))


# ---- the chats of a case ------------------------------------------------------------------------

def name(app, chat, title):
    """The case's title; opencode may give the chat its own title after the first answer, a moment
    later – so it is set again until it stays."""
    for _ in range(4):
        app.call("POST", "chat/rename", {"id": chat, "title": title})
        time.sleep(3)
        if (session(chat) or {}).get("title") == title:
            return
    raise RuntimeError("Titel „%s“ hält nicht" % title)


def make_chat(app, rep, title, text=None, results=0):
    """A chat in a folder of its own (as »Neuer Chat«), with one turn of Lyric (lib/modellwahl.py) when text
    is given, the results the plugin noted, and a file in its work folder."""
    res = app.call("POST", "chat/new", {"dir": ""})
    chat = {"id": res["id"], "dir": res.get("directory") or "", "title": title, "results": [], "tokens": None}
    rep.step("Chat „%s“: %s in %s" % (title, chat["id"], chat["dir"]))
    if text:
        rep.step("Modell des Chats: %s" % modellwahl.setze(M.oc, chat["id"]))
        M.oc("POST", "/api/session/" + urllib.parse.quote(chat["id"], safe="") + "/prompt", {"text": text})
        t = M.wait_turn(rep, chat["id"], 1)
        if not t or "haengt" in t:
            raise RuntimeError("die erste Runde des Chats ist nicht fertig geworden")
        rep.step("Antwort: %s" % (M.answer_text(t)[:60] or "(ohne Text)"))
    name(app, chat["id"], title)
    if results:
        end = time.time() + 30
        while time.time() < end:
            noted = [r.get("pfad") for r in (read_json(note_file(chat["id"]), {}) or {}).get("ergebnisse") or []]
            chat["results"] = [p for p in noted if p and os.path.basename(p).startswith("abnahme-ergebnis") and os.path.isfile(p)]
            if len(chat["results"]) >= results:
                break
            time.sleep(2)
        if len(chat["results"]) < results:
            raise RuntimeError("vermerkte Ergebnisse des Chats: %d statt %d (~/.brain-setup/chats/%s.json)" % (len(chat["results"]), results, chat["id"]))
        rep.step("Ergebnisse vermerkt: %s" % ", ".join(os.path.basename(p) for p in chat["results"]))
    noted_work = (read_json(note_file(chat["id"]), {}) or {}).get("arbeit") or ""
    work = os.path.normpath(noted_work) if noted_work and os.path.basename(os.path.normpath(noted_work)) == chat["id"] else \
        os.path.join(chat["dir"], ".opencode", "work", chat["id"])
    os.makedirs(work, exist_ok=True)
    with open(os.path.join(work, "notiz.txt"), "w", encoding="utf-8") as f:
        f.write("Arbeitsdatei der Abnahme »Chats löschen«\n")
    chat["work"] = work
    if text:
        chat["tokens"] = pii_tokens(chat["id"])
        rep.step("Werte des Chats im PII-Dienst: %s" % ("nicht erreichbar" if chat["tokens"] is None else chat["tokens"]))
    return chat


def save_backup(state):
    os.makedirs(os.path.dirname(backup_file()), exist_ok=True)
    with open(backup_file(), "w", encoding="utf-8") as f:
        json.dump(state, f)


# ---- set-up and clean-up ------------------------------------------------------------------------

def vorher(app, rep, fall):
    case = fall["id"]
    r = rule(app)
    state = {"case": case, "chats": [], "pii": None, "rule": r, "work": None, "results": None, "t0": time.time()}
    if case == "vor-aufbewahrung":
        if r.get("eigen"):
            app.call("POST", "cleanup", {"aufraeumen": {"frist": ""}})
            rep.step("eigene Frist (%s) für den Fall auf die Vorgabe gestellt" % r.get("frist"))
        return state
    if case in SWITCH:
        if channel() != "beta":
            raise RuntimeError("Der Testschalter wirkt nur auf Kanal beta (dieses Gerät: %s)" % channel())
        state["kept"], state["switch"] = read_raw(kept_file()), read_raw(switch_file())
    save_backup(state)  # from here on --aufraeumen can put it back
    try:
        prepare(app, rep, fall, state)
    except Exception:
        nachher(app, rep, fall, state)
        raise
    save_backup(state)
    return state


def prepare(app, rep, fall, state):
    case = fall["id"]
    titles = TITLES[case]
    if case in ("gui-chat-loeschen", "gui-chat-loeschen-ergebnisse", "papierkorb-wiederherstellen"):
        r = state["rule"]
        # the dialog's ticks come from the rule: work files on, results off (the manifest's default)
        if not r.get("arbeitsdateien"):
            app.call("POST", "cleanup", {"aufraeumen": {"arbeitsdateien": True}})
            state["work"] = False
        if r.get("ergebnisse"):
            app.call("POST", "cleanup", {"aufraeumen": {"ergebnisse": False}})
            state["results"] = True
        pii = app.call("GET", "pii")
        if pii.get("mode"):
            state["pii"] = bool(pii.get("chatAuto"))
            app.call("POST", "piichat", {"what": "auto"})
            rep.step("PII-Vorgabe für neue Chats: Automatisch schützen (vorher %s)" % ("Automatisch" if state["pii"] else "Ich entscheide"))
        dev = aufraeumen.Device()
        for value in BANK["werte"]:
            try:
                dev.pii("POST", "/v1/decisions/reset-matching", {"q": value})
            except aufraeumen.Unreachable:
                pass
        two = case == "gui-chat-loeschen-ergebnisse"
        chat = make_chat(app, rep, titles[0], BANK["zwei_ergebnisse" if two else "ein_ergebnis"], 2 if two else 1)
        state["chats"].append(chat)
        save_backup(state)
        if two:
            # as a person: the second result changed after the chat made it
            changed = sorted(chat["results"])[-1]
            time.sleep(1.1)
            with open(changed, "a", encoding="utf-8") as f:
                f.write("\nNachtrag von Hand.\n")
            chat["changed"] = changed
            rep.step("Ergebnis geändert wie von Hand: %s" % os.path.basename(changed))
        if case == "papierkorb-wiederherstellen":
            done = app.call("POST", "chat/delete", {"id": chat["id"], "loeschen": {"papierkorb": True, "arbeitsdateien": True, "ergebnisse": True}})
            entries = bin_of(app, chat["id"])
            if session(chat["id"]) or not entries:
                raise RuntimeError("der Chat ging nicht in den Papierkorb (%s)" % json.dumps(done, ensure_ascii=False)[:200])
            chat["bin"] = entries[0]["pfad"]
            rep.step("Chat gelöscht in den Papierkorb (%d Arbeitsdatei(en), %d Ergebnis(se)), Eintrag %s" % (
                done.get("arbeitsdateien", 0), done.get("ergebnisse", 0), chat["bin"]))
        return
    if case == "gui-chat-ordner":
        # two chats of the window without a turn: in both what Finder or Explorer leaves, in the second a file of the user too
        if not state["rule"].get("arbeitsdateien"):
            app.call("POST", "cleanup", {"aufraeumen": {"arbeitsdateien": True}})
            state["work"] = False
        for title in titles:
            chat = make_chat(app, rep, title)
            state["chats"].append(chat)
            litter = os.path.join(chat["dir"], "desktop.ini" if runner.PLATFORM == "windows" else ".DS_Store")
            open(litter, "a").close()
            if title == titles[1]:
                chat["own"] = os.path.join(chat["dir"], "eigene-notiz.txt")
                with open(chat["own"], "w", encoding="utf-8") as f:
                    f.write("Eigene Datei der Abnahme\n")
            rep.step("Ordner von „%s“: %s" % (title, ", ".join(sorted(os.listdir(chat["dir"])))))
            save_backup(state)
        return
    # the automatic cases: every other chat of the device kept for the case, then the case's chats,
    # the switch last (the update service takes it within a minute)
    others = [s["id"] for s in all_chats()]
    kept = set(json.loads(state["kept"] or "[]") or [])
    state["kept_by_case"] = [c for c in others if c not in kept]
    for chat in state["kept_by_case"]:
        app.call("POST", "chat/behalten", {"id": chat, "what": "on"})
    state["others"] = others
    rep.step("%d andere Chats des Geräts für den Fall »Behalten«" % len(state["kept_by_case"]))
    for title in titles:
        state["chats"].append(make_chat(app, rep, title))
        save_backup(state)
    write_raw(switch_file(), json.dumps(SWITCH[fall["id"]]))
    state["t_switch"] = time.time()
    rep.step("Testschalter an: %s" % json.dumps(SWITCH[fall["id"]]))


def nachher(app, rep, fall, before):
    st = before or {}
    case = fall["id"]
    if case == "vor-aufbewahrung":
        r = st.get("rule") or {}
        if r.get("eigen"):
            app.call("POST", "cleanup", {"aufraeumen": {"frist": r.get("frist") or "nie"}})
            rep.step("eigene Frist wieder: %s" % r.get("frist"))
        return
    if case in SWITCH:
        write_raw(switch_file(), st.get("switch"))   # the switch first: nothing more goes
        write_raw(kept_file(), st.get("kept"))
        rep.step("Testschalter und die Liste »Behalten« wie vorher")
    for chat in st.get("chats") or []:
        cid = chat["id"]
        if session(cid):
            try:
                app.call("POST", "chat/delete", {"id": cid, "loeschen": {"papierkorb": False, "arbeitsdateien": True, "ergebnisse": True}})
            except RuntimeError as error:
                rep.step("Chat %s nicht gelöscht: %s" % (cid, error))
                try:
                    M.oc("DELETE", "/api/session/" + urllib.parse.quote(cid, safe=""))
                except RuntimeError:
                    pass
        for e in bin_of(app, cid):
            try:
                app.call("POST", "bin/delete", {"key": e["pfad"]})
            except RuntimeError as error:
                rep.step("Papierkorb-Eintrag %s bleibt: %s" % (e["pfad"], error))
        try:
            aufraeumen.Device().pii("DELETE", "/v1/sessions/" + urllib.parse.quote(cid, safe=""))
        except aufraeumen.Unreachable:
            pass
        for path in list(chat.get("results") or []) + [chat.get("work")]:
            if path and os.path.exists(path):
                shutil.rmtree(path, ignore_errors=True) if os.path.isdir(path) else os.remove(path)
        folder = chat.get("dir")
        if chat.get("own") and os.path.isfile(chat["own"]):
            for name_ in (chat["own"], os.path.join(folder, "desktop.ini")):
                if os.path.isfile(name_):
                    os.remove(name_)
        if folder and os.path.isdir(folder) and os.path.basename(os.path.dirname(folder)) == "Chats":
            # the chat's own folder (~/Brain Agent/Chats/<date time>) when only opencode's own is left
            if all(n.startswith(".") for n in os.listdir(folder)):
                ordner.entferne(folder)
    if st.get("work") is False:
        app.call("POST", "cleanup", {"aufraeumen": {"arbeitsdateien": False}})
    if st.get("results") is True:
        app.call("POST", "cleanup", {"aufraeumen": {"ergebnisse": True}})
    if st.get("pii") is not None:
        app.call("POST", "piichat", {"what": "auto" if st["pii"] else "ask"})
    try:
        os.remove(backup_file())
    except OSError:
        pass
    rep.step("%d Chat(s) des Falls gelöscht, auch aus dem Papierkorb" % len(st.get("chats") or []))


def aufraeumen_reste(say):
    """--aufraeumen: what a broken-off case left – the test switch (it would delete every chat of the
    VM within minutes), the list »Behalten« as before the case, the case's wastebasket entries."""
    notes = []
    st = read_json(backup_file())
    if isinstance(st, dict) and st.get("case") in SWITCH:
        write_raw(switch_file(), st.get("switch"))
        write_raw(kept_file(), st.get("kept"))
        notes.append("Testschalter und Liste »Behalten« wie vor %s" % st["case"])
    if os.path.exists(switch_file()):
        os.remove(switch_file())
        notes.append("Testschalter »Chats aufräumen« entfernt")
    gone = 0
    folder = os.path.join(base(), "papierkorb")
    for day in sorted(os.listdir(folder)) if os.path.isdir(folder) else []:
        for entry in sorted(os.listdir(os.path.join(folder, day))) if os.path.isdir(os.path.join(folder, day)) else []:
            path = os.path.join(folder, day, entry)
            if (read_json(os.path.join(path, "liste.json"), {}) or {}).get("titel") in ALL_TITLES:
                shutil.rmtree(path, ignore_errors=True)
                gone += 1
    if gone:
        notes.append("%d Papierkorb-Einträge der Abnahme »loeschen« entfernt" % gone)
    if st is not None:
        try:
            os.remove(backup_file())
        except OSError:
            pass
    return "; ".join(notes) or None


# ---- the window's part --------------------------------------------------------------------------

def gui_vorher(app, rep, fall):
    return []


def gui_job(app, rep, fall, prev):
    return prev.get("settings") or {}


def by_title(job, title):
    return next((c for c in job.get("chats") or [] if c["title"] == title), None)


def gui_warte(app, rep, fall, prev, n):
    job = prev.get("settings") or {}
    case = fall["id"]
    if case == "papierkorb-wiederherstellen":
        chat = job["chats"][0]["id"]
        t = M.wait_turn(rep, chat, n)
        if not t or "haengt" in t:
            rep.fail("Runde %d des wiederhergestellten Chats nicht fertig" % n, "model")
        else:
            rep.step("Antwort: %s" % (M.answer_text(t)[:60] or "(ohne Text)"))
        return
    if case not in SWITCH:
        return
    titles = TITLES[case]
    due = by_title(job, titles[0] if case == "auto-frist" else titles[1])
    keep_open = by_title(job, titles[1]) if case == "auto-frist" else None
    end, mark, said = time.time() + min(AUTO_WAIT, max(rep.left() - 60, 30)), 0, time.time()
    while time.time() < end:
        if keep_open and time.time() - mark >= OPENED_EVERY:
            app.call("POST", "chat/opened", {"id": keep_open["id"]})
            mark = time.time()
        if not session(due["id"]) and bin_of(app, due["id"]):
            rep.step("„%s“ im Papierkorb nach %.0f s (seit dem Testschalter)" % (due["title"], time.time() - (job.get("t_switch") or job.get("t0") or time.time())))
            if keep_open:
                app.call("POST", "chat/opened", {"id": keep_open["id"]})
            return
        if time.time() - said >= 30:
            rep.step("wartet auf den Update-Dienst (noch %d s)" % (end - time.time()))
            said = time.time()
        time.sleep(3)
    rep.fail("„%s“ nach %d s nicht im Papierkorb (Update-Dienst, Testschalter)" % (due["title"], AUTO_WAIT), "app")


# ---- the checks ---------------------------------------------------------------------------------

def check_gone(app, rep, chat, work=True):
    rep.check("Chat in opencode", "gelöscht", "noch da" if session(chat["id"]) else "gelöscht", not session(chat["id"]), component="app")
    if work:
        rep.check("Arbeitsordner", "gelöscht", "noch da" if os.path.exists(chat["work"]) else "gelöscht", not os.path.exists(chat["work"]), component="app")
    entries = bin_of(app, chat["id"])
    rep.check("Papierkorb", "ein Eintrag »Chat«", "%d Einträge" % len(entries), len(entries) == 1, component="app")
    return entries[0] if entries else {}


def check_pii(rep, chat):
    before, now = chat.get("tokens"), pii_tokens(chat["id"])
    rep.check("PII-Werte vor dem Löschen", "mindestens 1", "nicht erreichbar" if before is None else str(before), bool(before), component="app")
    rep.check("PII-Werte nach dem Löschen", "keine", "nicht erreichbar" if now is None else str(now), now == 0, component="app")


def p_aufbewahrung(app, rep, fall, job):
    want, r = fall["args"], rule(app)
    rep.check("Vorgabe des Manifests", want["vorgabe"], r.get("vorgabe") or "keine", r.get("vorgabe") == want["vorgabe"], component="app")
    rep.check("Frist", "die Vorgabe", "%s%s" % (r.get("frist") or "nie", " (eigene)" if r.get("eigen") else ""),
              r.get("frist") == want["vorgabe"] and not r.get("eigen"), component="app")
    for key, label in (("arbeitsdateien", "Arbeitsdateien mitlöschen"), ("ergebnisse", "Ergebnisse mitlöschen"), ("festgelegt", "festgelegt")):
        rep.check(label, "ja" if want[key] else "nein", "ja" if r.get(key) else "nein", bool(r.get(key)) == want[key], component="app")
    rep.check("Tage im Papierkorb", str(want["papierkorbTage"]), str(r.get("papierkorbTage")), r.get("papierkorbTage") == want["papierkorbTage"], component="app")
    return {"regel": r}


def p_chat_loeschen(app, rep, fall, job):
    chat = job["chats"][0]
    check_gone(app, rep, chat)
    left = [p for p in chat["results"] if os.path.isfile(p)]
    rep.check("Ergebnis (ohne Häkchen)", "bleibt", "%d von %d da" % (len(left), len(chat["results"])), len(left) == len(chat["results"]), component="app")
    check_pii(rep, chat)
    rep.check("Vermerk des Chats", "gelöscht", "noch da" if os.path.exists(note_file(chat["id"])) else "gelöscht", not os.path.exists(note_file(chat["id"])), component="app")
    return {"chat": chat["id"]}


def p_ordner(app, rep, fall, job):
    """The folder of a deleted chat goes when only .DS_Store or desktop.ini is in it (setup 0.42.16) and
    stays with a file of the user."""
    for chat in job["chats"]:
        check_gone(app, rep, chat)
        there = os.path.isdir(chat["dir"])
        names = ", ".join(sorted(os.listdir(chat["dir"]))) if there else ""
        if chat.get("own"):
            rep.check("Ordner mit eigener Datei", "bleibt, Datei da", "da: %s" % names if there else "weg", os.path.isfile(chat["own"]), component="app")
        else:
            rep.check("Ordner nur mit Systemdatei", "gelöscht", "noch da: %s" % names if there else "gelöscht", not there, component="app")
    return {"chats": [c["id"] for c in job["chats"]]}


def p_ergebnisse(app, rep, fall, job):
    chat = job["chats"][0]
    entry = check_gone(app, rep, chat)
    changed = chat.get("changed")
    plain = [p for p in chat["results"] if not same(p, changed)]
    rep.check("Unverändertes Ergebnis", "gelöscht", ", ".join("%s %s" % (os.path.basename(p), "da" if os.path.exists(p) else "weg") for p in plain),
              bool(plain) and not any(os.path.exists(p) for p in plain), component="app")
    rep.check("Geändertes Ergebnis", "bleibt", "da" if changed and os.path.isfile(changed) else "weg", bool(changed) and os.path.isfile(changed), component="app")
    places = entry.get("orte") or []
    rep.check("Ergebnis im Papierkorb-Eintrag", "das unveränderte", ", ".join(os.path.basename(p) for p in places) or "keines",
              all(any(same(p, o) for o in places) for p in plain) and not any(same(changed, o) for o in places), component="app")
    check_pii(rep, chat)
    return {"chat": chat["id"]}


def p_wiederherstellen(app, rep, fall, job):
    chat = job["chats"][0]
    s = session(chat["id"])
    rep.check("Chat", "wieder da, gleiche Kennung", "da" if s else "fehlt", bool(s), component="app")
    ts = M.turns(chat["id"]) if s else []
    rep.check("Runden", "die erste und die neue", str(len(ts)), len(ts) >= 2 and M.turn_done(ts[0]), component="app")
    rep.check("Antwort auf die neue Nachricht", "da", (M.answer_text(ts[1])[:40] or "leer") if len(ts) >= 2 else "keine",
              len(ts) >= 2 and bool(M.answer_text(ts[1])), component="model")
    work_file = os.path.join(chat["work"], "notiz.txt")
    rep.check("Arbeitsdatei", "wieder an ihrem Ort", "da" if os.path.isfile(work_file) else "fehlt", os.path.isfile(work_file), component="app")
    back = [p for p in chat["results"] if os.path.isfile(p)]
    rep.check("Ergebnis", "wieder an seinem Ort", "%d von %d" % (len(back), len(chat["results"])), len(back) == len(chat["results"]) > 0, component="app")
    rep.check("Papierkorb-Eintrag", "weg", "noch da" if bin_of(app, chat["id"]) else "weg", not bin_of(app, chat["id"]), component="app")
    return {"chat": chat["id"], "runden": len(ts)}


def others_left(rep, job):
    have = {s["id"] for s in all_chats()}
    lost = [c for c in job.get("others") or [] if c not in have]
    rep.check("Andere Chats des Geräts", "alle noch da", "%d von %d, fehlen: %s" % (len(job.get("others") or []) - len(lost), len(job.get("others") or []), ", ".join(lost[:5]) or "keine"),
              not lost, component="app")


def p_auto_frist(app, rep, fall, job):
    rest, used = by_title(job, TITLES["auto-frist"][0]), by_title(job, TITLES["auto-frist"][1])
    check_gone(app, rep, rest)
    rep.check("Benutzter Chat", "bleibt", "da" if session(used["id"]) else "gelöscht", bool(session(used["id"])), component="app")
    others_left(rep, job)
    return {"geloescht": rest["id"], "bleibt": used["id"]}


def p_auto_behalten(app, rep, fall, job):
    keep, due = by_title(job, TITLES["auto-behalten"][0]), by_title(job, TITLES["auto-behalten"][1])
    check_gone(app, rep, due)
    rep.check("»Behalten«", "Chat bleibt", "da" if session(keep["id"]) else "gelöscht", bool(session(keep["id"])), component="app")
    kept = read_json(kept_file(), []) or []
    rep.check("chats-behalten.json", "nennt den Chat", "ja" if keep["id"] in kept else "nein", keep["id"] in kept, component="app")
    others_left(rep, job)
    return {"geloescht": due["id"], "behalten": keep["id"]}


def abschluss(app, rep, fall, found):
    pass


def diagnose(app, rep, fall, found):
    out = {"regel.json": rule(app), "papierkorb.json": bin_entries(app)}
    if isinstance(found, dict):
        out["fall.json"] = found
    return out
