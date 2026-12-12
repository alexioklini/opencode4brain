"""Acceptance cases of TAMBAS (core banking, read-only): the skill tambas of the plugin opencode-tambas
(Windows only) and the connector TAMBAS of the manifest (the central service tambas-konnektor on the
bank's server wpbsvr09).

The test VMs cannot reach wpbsvr09 and have neither SQL Server nor DB2 data, so the cases check what
can be checked there: one skill tambas after the update (the plugin's marker, not the old one of
opencode4brain), the connector on its page (»Nicht erreichbar«, the fields Benutzer and Passwort),
the access data on the device (one file per field in konnektor-zugang/tambas, the password never
back in the window and never in a log), chats that say what is missing or unreachable instead of
inventing data, and – on win-test – the service itself started locally against nothing.

Only invented access data: the server abn-sql.invalid (never resolves), the logins abnahme and
abn-konnektor, the passwords Erfunden-123 and Erfunden-Konnektor-77. A case that finds real access
data of the connector does not run (nothing real is overwritten); afterwards the fields are empty
again. The files are checked by presence, length and comparison – their values are never printed.
"""
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import runner  # noqa: E402

M = chatfall.load("tambas")
DOCS = M.DOCS  # no files of its own: GUI_FILES of the chats names none
CONNECTOR = "tambas"
FIELDS = ("TAMBAS_USER", "TAMBAS_PASSWORD")
KONNEKTOR_ZUGANG = {"TAMBAS_USER": "abn-konnektor", "TAMBAS_PASSWORD": "Erfunden-Konnektor-77"}
PASSWORDS = (KONNEKTOR_ZUGANG["TAMBAS_PASSWORD"], M.TAMBAS_ACCESS["TAMBAS_PASSWORD"])
SKILL_MARKER, OLD_MARKER = ".opencode-tambas-version", ".opencode4brain-version"
# the service of the connector for the local case (win-test): the release the bank's IT got
RELEASE = "https://github.com/alexioklini/opencode4brain/releases/download/tambas-konnektor-v1.0.2/"
SERVICE_PORT = 18790
STATE = {"proc": None}


# ---- access data of the connector (setup/zugang.go: one file per field, empty until filled) ------

def access_dir():
    return os.path.join(runner.config_dir(), "konnektor-zugang", CONNECTOR)


def read_access():
    out = {}
    for key in FIELDS:
        try:
            with open(os.path.join(access_dir(), key), encoding="utf-8") as f:
                out[key] = f.read().strip()
        except OSError:
            out[key] = None
    return out


def clear_access():
    """Empty fields again; the files stay (opencode does not start with a {file:…} that is missing)."""
    os.makedirs(access_dir(), exist_ok=True)
    for key in FIELDS:
        path = os.path.join(access_dir(), key)
        with open(path, "w", encoding="utf-8") as f:
            f.write("\n")
        try:
            os.chmod(path, 0o600)
        except OSError:
            pass


def ensure_no_real_access():
    """A case changes the connector's access only when it holds nothing or the invented values."""
    stored = read_access()
    real = [k for k, v in stored.items() if v and v != KONNEKTOR_ZUGANG[k]]
    if real:
        raise RuntimeError("Für den Konnektor TAMBAS sind schon Zugangsdaten eingetragen – der Fall läuft nur mit leeren Feldern "
                           "(nichts Echtes wird überschrieben)")


def connectors(app):
    return {c.get("id"): c for c in app.call("GET", "connectors").get("connectors") or [] if isinstance(c, dict)}


def wait_state(app, rep, seconds=60):
    """The connector's state once opencode tried it: »wait« turns into »err« when wpbsvr09 is not there."""
    end = time.time() + min(seconds, max(rep.left() - 10, 5))
    item = {}
    while time.time() < end:
        item = connectors(app).get(CONNECTOR) or {}
        if item.get("state") not in ("wait", "", None):
            return item
        time.sleep(2)
    return item


# ---- the logs: no password in them ----------------------------------------------------------------

def log_files():
    home = os.path.expanduser("~")
    base = os.environ.get("BRAIN_SETUP_HOME") or os.path.join(home, ".brain-setup")
    files = [os.path.join(base, n) for n in ("log.txt", "log.old.txt")]
    for folder in (os.path.join(home, ".local", "share", "opencode", "log"),
                   os.path.join(os.environ.get("LOCALAPPDATA", ""), "opencode", "log") if os.environ.get("LOCALAPPDATA") else ""):
        if folder and os.path.isdir(folder):
            logs = sorted((os.path.join(folder, n) for n in os.listdir(folder) if n.endswith(".log")), key=os.path.getmtime)
            files += logs[-5:]  # the newest: those of the case
    return [f for f in files if os.path.isfile(f)]


def check_logs(rep, extra=()):
    hits = []
    for path in list(log_files()) + list(extra):
        try:
            with open(path, encoding="utf-8", errors="replace") as f:
                text = f.read()
        except OSError:
            continue
        if any(p in text for p in PASSWORDS):
            hits.append(os.path.basename(path))
    rep.check("Passwort in Protokollen", "nirgends", ", ".join(hits) or "nirgends", not hits, component="app")
    return hits


# ---- set-up and clean-up of each case ------------------------------------------------------------

def touches_connector(fall):
    return bool((fall.get("args") or {}).get("zugang_konnektor"))


def vorher(app, rep, fall):
    args = fall.get("args") or {}
    before = {"t0": time.time()}
    if touches_connector(fall):
        ensure_no_real_access()
        clear_access()
        if args["zugang_konnektor"] == "abnahme":
            app.call("POST", "connectors/access", {"cap": {"id": CONNECTOR, "values": KONNEKTOR_ZUGANG}})
            rep.step("Zugangsdaten des Konnektors TAMBAS: erfundene (abn-konnektor)")
        else:
            rep.step("Zugangsdaten des Konnektors TAMBAS: leer")
    if fall.get("code") == "gui" and args.get("nachrichten"):
        before.update(chatfall.setup(M, app, rep, fall))
    if args.get("zugang"):
        M.forget_access()
        if args["zugang"] == "abnahme":
            M.cap(app, "skills/access", {"id": "tambas", "values": M.TAMBAS_ACCESS})
        rep.step("Zugangsdaten des Skills TAMBAS: %s" % ("erfundene (abn-sql.invalid)" if args["zugang"] == "abnahme" else "keine"))
    return before


def nachher(app, rep, fall, before):
    args = fall.get("args") or {}
    try:
        if fall.get("code") == "gui" and (args.get("nachrichten") or fall.get("pruefe") == "p_zugang"):
            M.nachher(app, rep, fall, before)
        elif args.get("zugang"):
            M.forget_access()
    finally:
        if touches_connector(fall):
            clear_access()
            rep.step("Zugangsdaten des Konnektors TAMBAS wieder leer")
        stop_service()


def aufraeumen_reste(say):
    """--aufraeumen: invented access data a case that broke off left (real data stays untouched)."""
    stored = read_access()
    if not any(v and v == KONNEKTOR_ZUGANG[k] for k, v in stored.items()):
        return None
    if any(v and v != KONNEKTOR_ZUGANG[k] for k, v in stored.items()):
        return "Zugangsdaten des Konnektors TAMBAS gemischt – nicht angefasst"
    clear_access()
    return "erfundene Zugangsdaten des Konnektors TAMBAS entfernt"


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) and "chat" not in found else {}


# ---- the cases in the guest ---------------------------------------------------------------------

def skill_folders():
    """Every skill folder whose SKILL.md is named tambas (a second copy would be a leftover)."""
    base = os.path.join(runner.config_dir(), "skills")
    found = []
    for name in sorted(os.listdir(base)) if os.path.isdir(base) else []:
        path = os.path.join(base, name, "SKILL.md")
        try:
            with open(path, encoding="utf-8", errors="replace") as f:
                head = f.read(400)
        except OSError:
            continue
        if re.search(r"^name:\s*tambas\s*$", head, re.M):
            found.append(name)
    return found


def c_vor(app, rep, fall):
    folders = skill_folders()
    skill = os.path.join(runner.config_dir(), "skills", "tambas")
    if runner.PLATFORM == "windows":
        rep.check("Skill tambas", "genau ein Ordner »tambas«", ", ".join(folders) or "keiner", folders == ["tambas"], component="app")
        rep.check("Markierung", SKILL_MARKER, "da" if os.path.isfile(os.path.join(skill, SKILL_MARKER)) else "fehlt",
                  os.path.isfile(os.path.join(skill, SKILL_MARKER)), component="app")
        rep.check("Alte Markierung", "keine (" + OLD_MARKER + ")", "da" if os.path.isfile(os.path.join(skill, OLD_MARKER)) else "keine",
                  not os.path.isfile(os.path.join(skill, OLD_MARKER)), component="app")
        item = M.skills(app).get("tambas") or {}
        rep.check("Skill in Brain Agent", "TAMBAS, nicht aus", "%s, %s" % (item.get("name") or "fehlt", item.get("mode") or "?"),
                  bool(item) and item.get("mode") in ("ask", "always"), component="app")
    else:
        rep.check("Skill tambas", "nicht auf diesem Gerät (nur Windows)", ", ".join(folders) or "keiner", not folders, component="app")
    item = wait_state(app, rep)
    rep.check("Konnektor TAMBAS", "vorgegeben, nicht aus", "%s, %s" % ("vorgegeben" if item.get("given") else ("da" if item else "fehlt"),
                                                                      item.get("mode") or "?"),
              bool(item) and item.get("given") and item.get("mode") in ("ask", "always"), component="app")
    rep.check("Verbindung", "nicht erreichbar (wpbsvr09 nicht in der Nähe)", item.get("state") or "?", item.get("state") == "err", component="app")
    labels = [f.get("label") for f in item.get("access") or []]
    rep.check("Felder", "Benutzer, Passwort", ", ".join(x or "?" for x in labels) or "keine", labels == ["Benutzer", "Passwort"], component="app")
    stored = read_access()
    missing = [k for k, v in stored.items() if v is None]
    rep.check("Dateien der Zugangsdaten", "beide da", "fehlen: " + ", ".join(missing) if missing else "beide da", not missing, component="app")
    return {"skills": folders, "konnektor": {k: item.get(k) for k in ("mode", "state", "given")}, "felder": labels}


def p_seite(app, rep, fall, job):
    item = connectors(app).get(CONNECTOR) or {}
    rep.check("Verbindung", "nicht erreichbar", item.get("state") or "?", item.get("state") == "err", component="app")
    labels = [f.get("label") for f in item.get("access") or []]
    rep.check("Felder", "Benutzer, Passwort", ", ".join(x or "?" for x in labels) or "keine", labels == ["Benutzer", "Passwort"], component="app")


def p_konnektor_zugang(app, rep, fall, job):
    """What the window saved: one file per field, the user as typed, the password by length only."""
    stored = read_access()
    rep.check("Benutzer gespeichert", "wie eingetippt", "gleich" if stored.get("TAMBAS_USER") == KONNEKTOR_ZUGANG["TAMBAS_USER"] else
              ("leer" if not stored.get("TAMBAS_USER") else "anders"), stored.get("TAMBAS_USER") == KONNEKTOR_ZUGANG["TAMBAS_USER"], component="app")
    pw = stored.get("TAMBAS_PASSWORD") or ""
    want = KONNEKTOR_ZUGANG["TAMBAS_PASSWORD"]
    rep.check("Passwort gespeichert", "%d Zeichen" % len(want), "%d Zeichen%s" % (len(pw), "" if pw == want or not pw else ", anders"),
              pw == want, component="app")
    if runner.PLATFORM != "windows":
        modes = {k: oct(os.stat(os.path.join(access_dir(), k)).st_mode & 0o777) for k in FIELDS if os.path.exists(os.path.join(access_dir(), k))}
        rep.check("Rechte", "nur für den Benutzer (0o600)", ", ".join(sorted(set(modes.values()))) or "?",
                  bool(modes) and set(modes.values()) == {"0o600"}, component="app")
    item = connectors(app).get(CONNECTOR) or {}
    secret = [f for f in item.get("access") or [] if f.get("kind") == "secret"]
    rep.check("Passwort im Fenster", "nur »gespeichert«", "Wert zurückgegeben" if any(f.get("value") for f in secret)
              else ("gesetzt" if secret and secret[0].get("set") else "nicht gesetzt"),
              bool(secret) and secret[0].get("set") and not any(f.get("value") for f in secret), component="app")
    check_logs(rep)
    return {"felder": [k for k, v in stored.items() if v]}


p_zugang = M.p_zugang

GUI_FILES = M.GUI_FILES
gui_vorher = M.gui_vorher
gui_job = M.gui_job
gui_warte = M.gui_warte
abschluss = M.abschluss
NUMBER = re.compile(r"(?<![\w:/.-])\d{1,3}(?:[.\u202f ]\d{3})+(?![\w-])|(?<![\w:/.-])\d{3,}(?![\w:/.-])")


def p_tambas_chat(app, rep, fall, job):
    """The window's chat judged like skills-wissen; with the connector: no number made up, and no
    password in the logs."""
    numbers = M.p_chat(app, rep, fall, job)
    if not job:
        return numbers
    if fall["args"].get("keine_zahl"):
        ts = M.turns(job["chat"])
        text = M.answer_text(ts[-1]) if ts else ""
        made_up = [x for x in NUMBER.findall(text) if x not in ("8790",)]
        rep.check("Zahl erfunden", "keine (TAMBAS ist nicht erreichbar)", ", ".join(made_up[:3]) or "keine", not made_up)
    check_logs(rep)
    return numbers


# ---- the connector's service on win-test, against nothing ------------------------------------------

def service_dir():
    return os.path.join(runner.guest_folder(), "tambas", "dienst")


def fetch(url, timeout=60):
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "abnahme"}), timeout=timeout) as res:
        return res.read()


def mcp(body, headers=None, timeout=30):
    req = urllib.request.Request("http://127.0.0.1:%d/mcp" % SERVICE_PORT, data=json.dumps(body).encode(), method="POST",
                                 headers=dict({"Content-Type": "application/json"}, **(headers or {})))
    with urllib.request.urlopen(req, timeout=timeout) as res:
        return json.loads(res.read().decode("utf-8"))


def stop_service():
    proc = STATE.get("proc")
    if proc and proc.poll() is None:
        proc.terminate()
        try:
            proc.wait(10)
        except subprocess.TimeoutExpired:
            proc.kill()
    STATE["proc"] = None


def tool_text(answer):
    res = (answer or {}).get("result") or {}
    return " ".join(c.get("text", "") for c in res.get("content") or [] if isinstance(c, dict)), bool(res.get("isError"))


def c_dienst(app, rep, fall):
    folder = service_dir()
    shutil.rmtree(folder, ignore_errors=True)
    os.makedirs(folder)
    exe = os.path.join(folder, "tambas-konnektor.exe")
    try:
        sums = fetch(RELEASE + "SHA256SUMS").decode("utf-8", "replace")
        data = fetch(RELEASE + "tambas-konnektor.exe", timeout=120)
    except (urllib.error.URLError, OSError) as error:
        rep.fail("Release tambas-konnektor-v1.0.2 nicht geladen: %s" % error, "app")
        return None
    want = next((line.split()[0] for line in sums.splitlines() if line.strip().endswith("tambas-konnektor.exe")), "")
    got = hashlib.sha256(data).hexdigest()
    rep.check("Prüfsumme", "wie SHA256SUMS", "gleich" if got == want else "anders", got == want, component="app")
    with open(exe, "wb") as f:
        f.write(data)
    out = subprocess.run([exe, "version"], capture_output=True, text=True, timeout=30).stdout.strip()
    rep.check("Version", "tambas-konnektor 1.0.2", out, out == "tambas-konnektor 1.0.2", component="app")
    log = os.path.join(folder, "konnektor.log")
    config = {"sql": {"server": "abn-sql.invalid", "port": 1433, "datenbank": "inbound", "linked_server": "ABN",
                      "treiber": "ODBC Driver 18 for SQL Server", "anmeldung": "sql", "anmelde_timeout": 5, "abfrage_timeout": 10},
              "dienst": {"host": "127.0.0.1", "port": SERVICE_PORT, "oeffentliche_url": "http://127.0.0.1:%d/mcp" % SERVICE_PORT, "protokoll": log}}
    with open(os.path.join(folder, "konnektor.json"), "w", encoding="utf-8") as f:
        json.dump(config, f, indent=2)
    STATE["proc"] = subprocess.Popen([exe, "run", "--config", os.path.join(folder, "konnektor.json")],
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    health = None
    end = time.time() + 20
    while time.time() < end and health is None:
        try:
            health = json.loads(fetch("http://127.0.0.1:%d/health" % SERVICE_PORT, timeout=3))
        except (urllib.error.URLError, OSError, ValueError):
            time.sleep(0.5)
    rep.check("/health", "ok, 1.0.2", "%s, %s" % ((health or {}).get("status"), (health or {}).get("version")) if health else "keine Antwort",
              bool(health) and health.get("status") == "ok" and health.get("version") == "1.0.2", component="app")
    if not health:
        return None
    tools = [t.get("name") for t in ((mcp({"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}).get("result") or {}).get("tools") or [])]
    rep.check("Werkzeuge", "tambas_guide, tambas_count, tambas_query …", ", ".join(tools[:8]) or "keine",
              {"tambas_guide", "tambas_count", "tambas_query"} <= set(tools), component="app")
    call = {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "tambas_count", "arguments": {"table": "MWKS"}}}
    text, err = tool_text(mcp(call))
    rep.check("ohne Login", "Hinweis auf Konnektoren → TAMBAS → Zugangsdaten", "Hinweis" if "Konnektoren → TAMBAS → Zugangsdaten" in text else text[:120],
              "Konnektoren → TAMBAS → Zugangsdaten" in text, component="app")
    text, err = tool_text(mcp(dict(call, id=3), {"X-Tambas-User": KONNEKTOR_ZUGANG["TAMBAS_USER"],
                                                "X-Tambas-Password": KONNEKTOR_ZUGANG["TAMBAS_PASSWORD"]}))
    rep.check("mit erfundenem Login", "Fehler, ohne Passwort", ("Fehler" if err else "kein Fehler") + (", Passwort in der Antwort" if PASSWORDS[0] in text else ""),
              err and PASSWORDS[0] not in text, component="app")
    rep.block("Antwort des Dienstes (erfundener Login)", runner.mask(text[:300].replace(PASSWORDS[0], "[…]")))
    stop_service()
    check_logs(rep, extra=[log])
    return {"werkzeuge": len(tools)}
