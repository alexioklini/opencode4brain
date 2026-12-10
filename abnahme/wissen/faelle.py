"""Acceptance cases of Wissen (brain-setup 0.22.7, wiki 2.0.4): a description per collection,
»Automatisch aktualisieren« (sync by plan, then summarise with a chosen model), the unattended
summary run, and central collections that only their Verantwortliche keep.

The collections are the area's own and set up by every case when they are missing (ensure), all in
the test folder (`<abn>/wissen`, /Users/Shared/abn or C:\\Users\\Public\\abn):

  »Abnahme Handbuch«  own collection, 6 files (Word, PDF, Excel, CSV, JSON, YAML), summaries for
                      text files only – so nothing waits until a case adds a Markdown file
  »Abnahme Team«      central, team list with the router team »abnahme-kein-team« – the test user
                      is no Verantwortlicher there, so it is read only
  »Abnahme Alle«      central, list for everyone – read only as long as the test user is no
                      Verantwortlicher for everyone (vor-sammlungen checks this at the router)
  »Abnahme Kreditbuch« central, in the team list but with its own `"team": "1"`: the router team
                      »Abnahme Wissen« (id 1), whose Verantwortliche are abnahme-mac and abnahme-win
                      (set by the router admin) – so the test user keeps it

The central lists are named in the user's llm-wiki.json (lib/wissen_listen.py keeps the user's own
files first); --aufraeumen removes the collections and writes the files back exactly.
Only made-up content (daten/, and three documents of uebersetzungen/daten).
"""
import base64
import os
import shutil
import subprocess
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import aufraeumen  # noqa: E402
import runner  # noqa: E402
import wissen_listen  # noqa: E402

DOCS = os.path.join(HERE, "daten")
UE_DOCS = os.path.join(ROOT, "uebersetzungen", "daten")
FIXTURES = ["Darlehensvertrag.docx", "Dauerauftrag.pdf", "Preisverzeichnis.xlsx"]

OWN, TEAM, ALL, KEPT = "Abnahme Handbuch", "Abnahme Team", "Abnahme Alle", "Abnahme Kreditbuch"
TEAM_ID = "abnahme-kein-team"
# The router team »Abnahme Wissen«: the test users abnahme-mac and abnahme-win are its members and
# its Verantwortliche (router admin, 2026-12-10). Its number as the router's admin page shows it.
KEPT_TEAM = "1"
NAMES = (OWN, TEAM, ALL, KEPT)
CENTRAL = [  # name, scope, data folder, description
    (TEAM, "team", "team", "Abnahme: Regeln des Kreditteams (erfunden)"),
    (ALL, "global", "alle", "Abnahme: Hausordnung für alle (erfunden)"),
    (KEPT, "team", "kreditbuch", "Abnahme: Kreditbuch des Testteams (erfunden)"),
]
KEPT_AUTOMATION = "Brain-Agent Wissen %s abgleichen" % KEPT
DESCRIPTION = "Abnahme: erfundenes Handbuch der Musterbank Nord AG"
NOT_KEEPER = "Diese Sammlung pflegen nur ihre Verantwortlichen."
NO_ROUTER = "Der Router ist gerade nicht erreichbar"
CRON = "0 12 * * *"
AUTOMATION = "Brain-Agent Wissen %s abgleichen" % OWN
# The cases that change »Abnahme Handbuch« (description, plan): their clean-up puts both back.
RESETS = ("beschreibung-setzen", "plan-taeglich-zusammenfassen", "gui-wissen-karte", "gui-wissen-verantwortlich", "gui-wissen-plan-ein-klick")
# The cases that change »Abnahme Kreditbuch« (as its Verantwortliche): their clean-up puts it back.
KEPT_RESETS = ("zentral-verantwortlich-pflegen", "gui-wissen-verantwortlich")

# What the running case made; a GUI case's check runs in another process and gets vorher's answer.
STATE = {"chats": [], "proc": None}


# ---- places and the app ------------------------------------------------------------------------

def root():
    return os.path.join(runner.guest_folder(), "wissen")


def places():
    r = root()
    return {
        "own_src": os.path.join(r, "quellen", "handbuch"), "own_store": os.path.join(r, "speicher", "handbuch"),
        "team_src": os.path.join(r, "quellen", "team"), "team_store": os.path.join(r, "zentral", "team"),
        "alle_src": os.path.join(r, "quellen", "alle"), "alle_store": os.path.join(r, "zentral", "alle"),
        "kreditbuch_src": os.path.join(r, "quellen", "kreditbuch"), "kreditbuch_store": os.path.join(r, "zentral", "kreditbuch"),
        "team_list": os.path.join(r, "zentral", "team.json"), "alle_list": os.path.join(r, "zentral", "alle.json"),
    }


def is_collection(path):
    """A collection's folder (wiki.py is_wiki): its marker, or index.md and log.md."""
    return os.path.isdir(path) and (os.path.isfile(os.path.join(path, "collection.json")) or os.path.isfile(os.path.join(path, "corpus.json"))
                                    or os.path.isfile(os.path.join(path, "index.md")) and os.path.isfile(os.path.join(path, "log.md")))


def w(app, path, body=None):
    """A Wissen call of the app ({"wissen": {...}})."""
    return app.call("POST", path, {"wissen": body or {}}, timeout=120)


def wikis(app):
    return {x.get("name"): x for x in app.call("GET", "wissen").get("wikis") or [] if isinstance(x, dict)}


def detail(app, name):
    return w(app, "wissen/detail", {"name": name}) or {}


def wait_job(app, rep, name, limit=150):
    """Until the app's job for this collection (create, sync) has ended; its error raises."""
    end, said = time.time() + min(limit, max(rep.left() - 5, 5)), time.time()
    while time.time() < end:
        jobs = [j for j in app.call("GET", "wissen/jobs").get("jobs") or [] if j.get("name") == name]
        if jobs and not jobs[0].get("running"):
            if jobs[0].get("error"):
                raise RuntimeError("Aufnahme von %s: %s" % (name, jobs[0]["error"]))
            return jobs[0]
        if time.time() - said >= 15:
            rep.step("wartet noch auf die Aufnahme von %s (%s/%s Dateien)" % (name, (jobs or [{}])[0].get("done", "?"), (jobs or [{}])[0].get("total", "?")))
            said = time.time()
        time.sleep(1)
    raise RuntimeError("Aufnahme von %s nicht fertig geworden" % name)


def fill(folder, files):
    """The folder with exactly these files (name → source path)."""
    if os.path.isdir(folder):
        shutil.rmtree(folder)
    os.makedirs(folder)
    for name, src in files.items():
        shutil.copyfile(src, os.path.join(folder, name))


def handbook_files():
    files = {n: os.path.join(DOCS, "handbuch", n) for n in sorted(os.listdir(os.path.join(DOCS, "handbuch")))}
    files.update({n: os.path.join(UE_DOCS, n) for n in FIXTURES})
    return files


def make(app, rep, name, src, store, kinds, files):
    """A collection made the way the window makes one (wissen/create), its files taken in."""
    fill(src, files)
    if os.path.isdir(store):
        shutil.rmtree(store)
    w(app, "wissen/create", {"name": name, "where": store, "sources": [{"path": src}], "kinds": kinds})
    wait_job(app, rep, name)
    rep.step("Sammlung %s angelegt (%d Dateien)" % (name, len(files)))


def central_entries(p, names):
    out = {"team": {}, "global": {}}
    for name, scope, data, desc in CENTRAL:
        if name in names:
            out[scope][name] = {"path": p[data + "_store"], "description": desc, "search": "on-demand"}
            if name == KEPT:
                out[scope][name]["team"] = KEPT_TEAM  # the entry's team wins over the list's
    return out


def write_lists(p, names):
    entries = central_entries(p, names)
    wissen_listen.write_list(p["team_list"], "team", entries["team"], team=TEAM_ID)
    wissen_listen.write_list(p["alle_list"], "global", entries["global"])


def ensure(app, rep):
    """The three collections of the area, made where they are missing (each case calls it)."""
    p, cfg = places(), runner.config_dir()
    if wissen_listen.backup(cfg):
        rep.step("Wissen-Listen des Nutzers gesichert (%s)" % os.path.join(cfg, wissen_listen.BACKUP))
    ready = {name for name, _, data, _ in CENTRAL if is_collection(p[data + "_store"])}
    write_lists(p, ready)  # a collection still to make must not be named centrally while it is made
    if wissen_listen.add_sources(cfg, [(p["team_list"], "team"), (p["alle_list"], "global")]):
        rep.step("Zentrale Listen eingetragen: Team (%s) und für alle" % TEAM_ID)
    have = wikis(app)
    for name, scope, data, _ in CENTRAL:
        if name in ready:
            continue
        if name in have and not have[name].get("managed"):
            w(app, "wissen/remove", {"name": name})
        # made as an own collection, then taken off the own list: the folder stays and the central
        # list names it (as the IT would put a collection on the share)
        folder = os.path.join(DOCS, data)
        make(app, rep, name, p[data + "_src"], p[data + "_store"], [], {n: os.path.join(folder, n) for n in os.listdir(folder)})
        w(app, "wissen/remove", {"name": name})
    write_lists(p, {TEAM, ALL, KEPT})
    have = wikis(app)
    own = have.get(OWN)
    if not own or own.get("managed") or not is_collection(p["own_store"]):
        if own and not own.get("managed"):
            w(app, "wissen/remove", {"name": OWN})
        make(app, rep, OWN, p["own_src"], p["own_store"], ["text"], handbook_files())
    else:
        rep.step("Sammlungen der Abnahme sind da: %s" % ", ".join(NAMES))


# ---- opencode (the automations) ----------------------------------------------------------------

def oc(method, path, body=None):
    url, password = aufraeumen.opencode_service()
    if not url:
        raise RuntimeError("Brain-Agent-Dienst läuft nicht (kein service.json)")
    auth = base64.b64encode(("opencode:" + (password or "")).encode()).decode()
    status, answer = aufraeumen.http_json(method, url + path, {"Authorization": "Basic " + auth}, body, timeout=60)
    if status >= 300:
        raise RuntimeError("opencode %d bei %s %s" % (status, method, path.split("?")[0]))
    return answer


def listed(answer):
    if isinstance(answer, dict):
        answer = answer.get("data")
    return [x for x in answer or [] if isinstance(x, dict)]


def plan_automations():
    """opencode's automations of »Abnahme Handbuch« (the app names them »Brain-Agent Wissen N abgleichen (brain-wiki …)«)."""
    return [x for x in listed(oc("GET", "/api/experimental/automation")) if str(x.get("name", "")).startswith(AUTOMATION)]


def command_of(item):
    return str((item.get("action") or {}).get("command") or "")


def wait_for(rep, what, test, limit=90):
    """Until test() gives something true, at most limit seconds (and the case's time)."""
    end, said = time.time() + min(limit, max(rep.left() - 5, 1)), time.time()
    while True:
        found = test()
        if found or time.time() >= end:
            return found
        if time.time() - said >= 15:
            rep.step("wartet noch: %s" % what)
            said = time.time()
        time.sleep(2)


def cli_program(base):
    """The program the automation runs (~/.brain-setup/brain-setup, on Windows brain-setup.exe)."""
    for name in ("brain-setup.exe", "brain-setup") if os.name == "nt" else ("brain-setup",):
        path = os.path.join(base, name)
        if os.path.exists(path):
            return path
    return ""


def summary_runs(app):
    return [r for r in app.call("GET", "agents/history").get("runs") or [] if r.get("agent") == "wissen:" + OWN]


# ---- set-up and clean-up of every case ---------------------------------------------------------

def vorher(app, rep, fall):
    ensure(app, rep)
    STATE.update({"chats": [], "proc": None})
    return {"zuruecksetzen": fall["id"] in RESETS, "pflege_zuruecksetzen": fall["id"] in KEPT_RESETS}


def nachher(app, rep, fall, before):
    before = before or {}
    proc = STATE.get("proc")
    if proc is not None and proc.poll() is None:
        proc.terminate()
        rep.step("Lauf von brain-setup beendet (Zeitlimit des Falls)")
        # brain-setup only waited for the run: the chat that summarises goes on without it
        # unless it is stopped too, and the next run would find its files half done.
        for run in summary_runs(app):
            if run.get("state") == "running":
                try:
                    app.call("POST", "agents/stop", {"id": run.get("id")})
                    rep.step("Lauf %s angehalten" % run.get("name"))
                except RuntimeError as error:
                    rep.step("Lauf %s nicht angehalten: %s" % (run.get("name"), error))
    if before.get("pflege_zuruecksetzen"):
        w(app, "wissen/schedule", {"name": KEPT, "schedule": None})
        w(app, "wissen/description", {"name": KEPT, "description": ""})
        rep.step("%s: Abgleichen wieder »Von Hand«, ohne Beschreibung" % KEPT)
    if before.get("zuruecksetzen"):
        w(app, "wissen/schedule", {"name": OWN, "schedule": None})
        w(app, "wissen/description", {"name": OWN, "description": ""})
        rep.step("%s: Abgleichen wieder »Von Hand«, ohne Beschreibung" % OWN)
    for chat in STATE["chats"]:
        try:
            oc("DELETE", "/api/session/" + urllib.parse.quote(chat, safe=""))
        except RuntimeError as error:
            rep.step("Chat %s nicht gelöscht: %s" % (chat, error))
    STATE["chats"] = []


def diagnose(app, rep, fall, found):
    out = {"wissen.json": app.call("GET", "wissen")}
    try:
        out["handbuch.json"] = detail(app, OWN)
    except RuntimeError as error:
        out["handbuch.json"] = {"fehler": str(error)}
    return out


# ---- the cases ---------------------------------------------------------------------------------

def c_vor(app, rep, fall):
    have = wikis(app)
    own, team, alle = have.get(OWN) or {}, have.get(TEAM) or {}, have.get(ALL) or {}
    rep.check("Eigene Sammlung", OWN + ", eigene", "%s, %s" % (own.get("name", "fehlt"), "zentral" if own.get("managed") else "eigene"),
              bool(own) and not own.get("managed"), component="app")
    rep.check("Team-Sammlung", "zentral, Team %s" % TEAM_ID, "%s, %s %s" % ("zentral" if team.get("managed") else "nicht zentral", team.get("scope", "-"), team.get("team", "")),
              bool(team.get("managed")) and team.get("scope") == "team" and team.get("team") == TEAM_ID, component="app")
    rep.check("Sammlung für alle", "zentral, für alle", "%s, %s" % ("zentral" if alle.get("managed") else "nicht zentral", alle.get("scope", "-")),
              bool(alle.get("managed")) and alle.get("scope") == "global", component="app")
    files = w(app, "wissen/files", {"name": OWN, "limit": 1}) or {}
    counts = files.get("counts") or {}
    rep.check("Dateien im Handbuch", "6, keine wartet", "%s, %d warten" % (files.get("total"), counts.get("miss", 0) + counts.get("old", 0)),
              files.get("total") == 6 and counts.get("miss", 0) + counts.get("old", 0) == 0, component="script")
    me = app.call("POST", "router", {"router": {"method": "GET", "path": "/me"}}) or {}
    heads = me.get("steward") or []
    rep.check("Testnutzer ohne Rolle »Verantwortliche«", "nicht für alle, nicht für %s" % TEAM_ID, ", ".join(heads) or "keine",
              "global" not in heads and "team:" + TEAM_ID not in heads, component="router")
    kept = have.get(KEPT) or {}
    rep.check("Sammlung des Testteams", "zentral, Team %s" % KEPT_TEAM, "%s, %s %s" % ("zentral" if kept.get("managed") else "nicht zentral", kept.get("scope", "-"), kept.get("team", "")),
              bool(kept.get("managed")) and kept.get("scope") == "team" and str(kept.get("team")) == KEPT_TEAM, component="app")
    rep.check("Testnutzer Verantwortlicher des Testteams", "team:" + KEPT_TEAM, ", ".join(heads) or "keine",
              "team:" + KEPT_TEAM in heads, component="router")
    return {"files": files.get("total"), "steward": heads}


def c_description(app, rep, fall):
    w(app, "wissen/description", {"name": OWN, "description": DESCRIPTION})
    rep.step("Beschreibung gesetzt")
    got = ((detail(app, OWN).get("status") or {}).get("description") or "")
    rep.check("Seite der Sammlung", DESCRIPTION, got, got == DESCRIPTION, component="app")
    listed_desc = (wikis(app).get(OWN) or {}).get("description", "")
    rep.check("Liste der Sammlungen", DESCRIPTION, listed_desc, listed_desc == DESCRIPTION, component="script")
    chat = app.call("POST", "chat/new", {"dir": ""})["id"]
    STATE["chats"].append(chat)
    rows = {r.get("name"): r for r in (w(app, "wissen/chat", {"session": chat}) or {}).get("collections") or []}
    in_chat = (rows.get(OWN) or {}).get("description", "")
    rep.check("Auswahl »Wissen in diesem Chat«", DESCRIPTION, in_chat, in_chat == DESCRIPTION, component="app")
    w(app, "wissen/description", {"name": OWN, "description": ""})
    cleared = ((detail(app, OWN).get("status") or {}).get("description") or "")
    rep.check("Beschreibung entfernt", "(leer)", cleared or "(leer)", cleared == "", component="app")
    return {"chat": chat}


def c_plan(app, rep, fall):
    w(app, "wissen/schedule", {"name": OWN, "schedule": {"cron": CRON}, "summarize": "new", "model": "canto-4"})
    rep.step("Abgleichen täglich, danach neue Dateien zusammenfassen mit Canto 4")
    d = detail(app, OWN)
    plan = "%s, %s, %s" % ((d.get("schedule") or {}).get("cron"), d.get("summarize"), d.get("model"))
    rep.check("Gemerkt", "%s, new, canto-4" % CRON, plan, plan == "%s, new, canto-4" % CRON, component="app")
    want = "--zusammenfassen=new --modell=canto-4"
    found = wait_for(rep, "Automation von %s" % OWN, lambda: [x for x in plan_automations() if want in command_of(x)])
    item = (found or [{}])[0]
    rep.check("Automation", "wissen sync … %s, täglich %s" % (want, CRON),
              "%s, %s" % (command_of(item) or "keine", (item.get("trigger") or {}).get("cron", "-")),
              bool(found) and "wissen sync" in command_of(item) and (item.get("trigger") or {}).get("cron") == CRON, component="app")
    try:
        w(app, "wissen/schedule", {"name": OWN, "schedule": {"cron": CRON}, "summarize": "new", "model": "unbekannt-1"})
        rep.check("Unbekanntes Modell abgelehnt", "Unbekanntes Modell.", "angenommen", False, component="app")
    except RuntimeError as error:
        rep.check("Unbekanntes Modell abgelehnt", "Unbekanntes Modell.", str(error), str(error) == "Unbekanntes Modell.", component="app")
    w(app, "wissen/schedule", {"name": OWN, "schedule": None})
    rep.step("Abgleichen wieder »Von Hand«")
    gone = wait_for(rep, "Automation von %s weg" % OWN, lambda: not plan_automations())
    rep.check("Automation nach »Von Hand«", "keine", "keine" if gone else ", ".join(x.get("name", "?") for x in plan_automations()), bool(gone), component="app")
    return {"automation": item.get("name")}


def c_unattended(app, rep, fall):
    p = places()
    # What an earlier run of this case left (one cut off by its limit): out of the source first, so
    # the sync takes it out of the collection and the summary counts only this run's two files.
    old = [n for n in os.listdir(p["own_src"]) if n.startswith("Neu-")]
    for name in old:
        os.remove(os.path.join(p["own_src"], name))
    if old:
        rep.step("Reste eines früheren Laufs aus der Quelle genommen: %s" % ", ".join(sorted(old)))
    stamp = time.strftime("%H%M%S")
    new = ["Neu-%s-%s" % (stamp, n) for n in sorted(os.listdir(os.path.join(DOCS, "neu")))]
    for name in new:
        shutil.copyfile(os.path.join(DOCS, "neu", name.split("-", 2)[2]), os.path.join(p["own_src"], name))
    rep.step("Zwei neue Dateien in der Quelle: %s" % ", ".join(new))
    exe = cli_program(app.base)
    if not exe:
        rep.fail("brain-setup nicht gefunden in %s" % app.base, "app")
        return None
    known = {r.get("id") for r in summary_runs(app)}
    argv = [exe, "wissen", "sync", OWN, "--zusammenfassen=new", "--modell=canto-4"]
    rep.step("Wie die Automation: brain-setup wissen sync \"%s\" --zusammenfassen=new --modell=canto-4" % OWN)
    log_path = rep.file("lauf.txt")
    with open(log_path, "w", encoding="utf-8") as log:
        STATE["proc"] = subprocess.Popen(argv, stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
        said = time.time()
        while STATE["proc"].poll() is None and rep.left() > 10:
            if time.time() - said >= 15:
                run = next((r for r in summary_runs(app) if r.get("id") not in known), None)
                rep.step("wartet noch auf den Lauf (%s, noch %d s)" % (run.get("state") if run else "noch nicht gestartet", rep.left()))
                said = time.time()
            time.sleep(1)
    with open(log_path, encoding="utf-8", errors="replace") as f:
        out = f.read()
    rep.block("Ausgabe von brain-setup", out.strip()[-1500:] or "(nichts)")
    run = next((r for r in summary_runs(app) if r.get("id") not in known), None)
    if run:
        STATE.setdefault("runs", []).append(run.get("id"))
    if STATE["proc"].poll() is None:
        rep.fail("Zeitlimit: der unbeaufsichtigte Lauf (Canto 4) ist nicht fertig – Stand %s" % (run.get("state") if run else "kein Lauf"), "timeout")
        return {"run": run}
    rep.check("brain-setup beendet", "Rückgabewert 0", "Rückgabewert %d" % STATE["proc"].returncode, STATE["proc"].returncode == 0, component="app")
    rep.check("Abgeglichen und zusammengefasst", "»Zusammenfassen: done«", out.strip().splitlines()[-1] if out.strip() else "(nichts)",
              "Zusammenfassen: done" in out, component="model")
    rep.check("Lauf unter »Alle Läufe«", "Wissen %s, fertig, ohne Rückfrage" % OWN,
              "%s, %s, %s" % (run.get("name"), run.get("state"), "Rückfrage" if run.get("permission") else "ohne Rückfrage") if run else "kein Lauf",
              bool(run) and run.get("state") == "done" and not run.get("permission") and not run.get("error"), component="app")
    files = (w(app, "wissen/files", {"name": OWN, "query": "Neu-" + stamp, "limit": 10}) or {}).get("files") or []
    states = {os.path.basename(str(f.get("original", ""))): f.get("status") for f in files}
    rep.check("Zusammenfassungen der neuen Dateien", ", ".join("%s: ok" % n for n in new), ", ".join("%s: %s" % (n, states.get(n, "fehlt")) for n in new),
              all(states.get(n) == "ok" for n in new), component="model")
    return {"run": run, "dateien": states}


def c_central(app, rep, fall):
    # Only the collections the test user does not keep (the test team's own one is allowed).
    for name, scope, _, _ in [c for c in CENTRAL if c[0] != KEPT]:
        d = detail(app, name)
        status = d.get("status") or {}
        rep.check("%s: nur lesen" % name, "zentral (%s), nicht pflegbar" % scope,
                  "%s (%s), %s" % ("zentral" if status.get("managed") else "nicht zentral", status.get("scope", "-"), "pflegbar" if d.get("keep") else "nicht pflegbar"),
                  status.get("scope") == scope and not d.get("keep"), component="app")
        for path, body in (("wissen/sync", {}), ("wissen/description", {"description": "Abnahme: darf nicht gehen"}),
                           ("wissen/schedule", {"schedule": {"cron": CRON}, "summarize": "new", "model": "canto-4"})):
            try:
                w(app, path, dict(body, name=name))
                rep.check("%s: %s abgelehnt" % (name, path), NOT_KEEPER, "angenommen", False, component="app")
            except RuntimeError as error:
                text = str(error)
                rep.check("%s: %s abgelehnt" % (name, path), NOT_KEEPER, text, text == NOT_KEEPER,
                          component="router" if text.startswith(NO_ROUTER) else "app")
    return None


def c_keep(app, rep, fall):
    """The Verantwortliche of the test team keep »Abnahme Kreditbuch«: description, plan, sync."""
    d = detail(app, KEPT)
    status = d.get("status") or {}
    rep.check("%s: pflegbar" % KEPT, "zentral (team), pflegbar", "%s (%s), %s" % ("zentral" if status.get("managed") else "nicht zentral", status.get("scope", "-"), "pflegbar" if d.get("keep") else "nicht pflegbar"),
              status.get("scope") == "team" and bool(d.get("keep")), component="app" if d.get("keep") is not None else "router")
    text = "Abnahme: vom Testteam gepflegt"
    w(app, "wissen/description", {"name": KEPT, "description": text})
    got = (wikis(app).get(KEPT) or {}).get("description", "")
    rep.check("Beschreibung gesetzt", text, got, got == text, component="app")
    w(app, "wissen/description", {"name": KEPT, "description": ""})
    got = (wikis(app).get(KEPT) or {}).get("description", "")
    rep.check("Beschreibung entfernt", "(leer)", got or "(leer)", got == "", component="app")
    w(app, "wissen/schedule", {"name": KEPT, "schedule": {"cron": CRON}})
    found = wait_for(rep, "Automation von %s" % KEPT, lambda: [x for x in listed(oc("GET", "/api/experimental/automation")) if str(x.get("name", "")).startswith(KEPT_AUTOMATION)])
    rep.check("Zeitplan: Automation", "wissen sync … täglich %s" % CRON, ", ".join("%s (%s)" % (command_of(x), (x.get("trigger") or {}).get("cron", "-")) for x in found or []) or "keine",
              bool(found) and "wissen sync" in command_of(found[0]), component="app")
    w(app, "wissen/schedule", {"name": KEPT, "schedule": None})
    gone = wait_for(rep, "Automation von %s weg" % KEPT, lambda: not [x for x in listed(oc("GET", "/api/experimental/automation")) if str(x.get("name", "")).startswith(KEPT_AUTOMATION)])
    rep.check("Zeitplan entfernt", "keine Automation", "keine" if gone else "noch da", bool(gone), component="app")
    w(app, "wissen/sync", {"name": KEPT})
    job = wait_job(app, rep, KEPT)
    rep.check("Abgleichen", "fertig, ohne Fehler", "fertig" if job else "kein Lauf", bool(job), component="app")
    return {"keep": d.get("keep")}


# ---- the window --------------------------------------------------------------------------------

def GUI_FILES(fall):
    return []  # the collections are set up by vorher


def gui_vorher(app, rep, fall):
    w(app, "wissen/description", {"name": OWN, "description": DESCRIPTION})
    w(app, "wissen/schedule", {"name": OWN, "schedule": {"cron": CRON}, "summarize": "new", "model": "canto-4"})
    rep.step("%s: Beschreibung gesetzt; täglich, danach neue Dateien mit Canto 4" % OWN)
    return []


def p_keep_card(app, rep, fall, job):
    rep.check("%s pflegbar" % KEPT, "pflegbar", "pflegbar" if detail(app, KEPT).get("keep") else "nicht pflegbar",
              bool(detail(app, KEPT).get("keep")), component="app")


def p_one_click(app, rep, fall, job):
    d = detail(app, OWN)
    plan = "%s, %s" % ((d.get("schedule") or {}).get("cron"), d.get("summarize") or "-")
    rep.check("%s gespeichert" % OWN, "%s, -" % CRON, plan, plan == "%s, -" % CRON, component="app")


def p_card(app, rep, fall, job):
    d = detail(app, OWN)
    plan = "%s, %s, %s" % ((d.get("schedule") or {}).get("cron"), d.get("summarize"), d.get("model"))
    rep.check("%s unverändert" % OWN, "%s, new, canto-4" % CRON, plan, plan == "%s, new, canto-4" % CRON, component="app")
    rep.check("%s nicht pflegbar" % TEAM, "nicht pflegbar", "pflegbar" if detail(app, TEAM).get("keep") else "nicht pflegbar",
              not detail(app, TEAM).get("keep"), component="app")
