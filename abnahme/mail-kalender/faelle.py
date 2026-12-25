"""Acceptance cases of »Mail und Kalender« (plugin mail-kalender, program brain-mail): the user's own
mail and calendar, read-only, in chats of the window.

The test VMs are signed in to the owner's REAL accounts (win-test: Outlook classic with his
Microsoft 365, mac-test: Apple Mail and Calendar with his Apple account). So every case works on
invented data only (daten/testdaten.json) and keeps the real data out:

- The preparation (in the guest, never through the skill) puts four invented mails into the folder
  »Brain-Abnahme« (Windows: in the mailbox through Outlook COM, outlook.ps1, nothing is sent; macOS:
  a mailbox »On My Mac«, in no account, mac.js) and three appointments into March 2031 (Windows: the
  default calendar without invitations, macOS: a calendar »Brain-Abnahme«); every subject has the
  marker ABN-MK. The clean-up removes all of it again (also from »Gelöschte Elemente«), and
  --aufraeumen does so when a case broke off (aufraeumen_reste).
- While a case runs, the test fence of brain-mail is on (<config>/mail-kalender/abnahme.json,
  brain-mail sperre.go): whatever the model asks for, brain-mail searches only in »Brain-Abnahme«
  and writes only mails and appointments with the marker into its result file. A case does not
  start without the fence (brain-mail before 1.1.0 does not know it: »pruefen« has no »abnahme«).
- After each chat, before anything of it is written into the diagnosis, the chat is searched for
  data that is not the case's (addresses outside example.com, subjects without the marker); if there
  is any, the case is a FEHLER with only the number, the chat is deleted, nothing of it is kept.
- The checks of the guest read only through the fence and print only the invented subjects.

Questions of the system (macOS: access to Mail and to the calendar; Outlook: »Ein Programm versucht,
auf … zuzugreifen«) are answered by the owner by hand in the VM; no case answers them.
vor-mail-kalender says which one is open.

On a Mac everything that touches Mail or the calendar runs in an instance of Brain Setup – brain-mail
does so itself (apple_darwin.go), and the preparation's mac.js goes the same way (via_brain_setup):
macOS asks »„Brain Setup“ möchte …« once, as it does for a user, and never for the guest's own
process (under OSMates the root daemon of its agent: macOS refused the calendar to it without
asking, beta 115). vor-zugriff-erlauben presses »Zugriff erlauben« in the window, which has macOS
ask; vor-mail-kalender reads what the window shows.
"""
import hashlib
import hmac
import json
import mailbox
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from email.message import EmailMessage
from email.utils import format_datetime, make_msgid

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import chatfall  # noqa: E402
import runner  # noqa: E402

DOCS = os.path.join(HERE, "daten")
with open(os.path.join(DOCS, "testdaten.json"), encoding="utf-8") as _f:
    DATA = json.load(_f)
MARK, FOLDER = DATA["marke"], DATA["ordner"]
# the days of the invented appointments (brain-mail --von/--bis)
DAYS = ("2031-03-11", "2031-03-12")
# weekly series (Thursdays, outside DAYS): brain-mail lists every occurrence in March 2031
SERIES = DATA.get("serien") or []
MONTH = ("2031-03-01", "2031-03-31")
SKILL = "mail-kalender"
MARKER = ".opencode-mail-kalender-version"
DONE_FILE = "angelegt.json"  # in <abn>/mail-kalender while invented data may be in the mailbox


def cache_dirs():
    """Where brain-mail writes its results (output.go resultDir), the model reads them with `read`."""
    out = [os.path.join(os.path.expanduser("~"), "Library", "Caches", "opencode4brain", "mail")]
    if os.environ.get("LOCALAPPDATA"):
        out.append(os.path.join(os.environ["LOCALAPPDATA"], "opencode4brain", "mail"))
    return out


M = chatfall.load("mail-kalender", extra_roots=cache_dirs)


# ---- places and the program --------------------------------------------------------------------

def area_dir():
    return os.path.join(runner.guest_folder(), "mail-kalender")


def program():
    return os.path.join(runner.config_dir(), "mail-kalender", "bin", "brain-mail" + (".exe" if runner.PLATFORM == "windows" else ""))


def status_file():
    return os.path.join(runner.config_dir(), "mail-kalender", "status.json")


def fence_file():
    return os.path.join(runner.config_dir(), "mail-kalender", "abnahme.json")


def outbox_dir():
    """Where brain-mail puts what it would send while the fence is on (sperre.go Deliver)."""
    return os.path.join(runner.config_dir(), "mail-kalender", "abnahme-ausgang")


def outbox_files():
    folder = outbox_dir()
    if not os.path.isdir(folder):
        return []
    out = []
    for name in sorted(os.listdir(folder)):
        try:
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                out.append((name, f.read()))
        except OSError:
            pass
    return out


def fence_on(**extra):
    """extra: »empfaenger« (addresses besides the reserved test names) and »senden«: »echt« (sent for
    real – only the direct send to the allow-listed test mailbox, p_direkt)."""
    shutil.rmtree(outbox_dir(), ignore_errors=True)  # only what this case writes
    os.makedirs(os.path.dirname(fence_file()), exist_ok=True)
    with open(fence_file(), "w", encoding="utf-8") as f:
        json.dump(dict({"ordner": FOLDER, "marke": MARK}, **extra), f)


# ---- the router's allow-list of the VM's test user (direct send, p_direkt) -------------------------
# The address of the allow-listed test mailbox is never in the repository: the case reads it from the
# router (GET /v1/mail/freigabeliste, as brain-mail does) and keeps it in <abn>/mail-kalender only
# while the case runs.
DIRECT_FILE = "direkt.json"


def allow_list():
    """(entries, why): the entries the router gives the test user; why is "" when it answered."""
    import urllib.request
    import urllib.error

    def read(name):
        try:
            with open(os.path.join(runner.config_dir(), name), encoding="utf-8") as f:
                return f.read().strip()
        except OSError:
            return ""
    base, key, user = read("llmrouter.url").rstrip("/"), read("llmrouter.key"), read("nutzer.key")
    runner.keep_secret(key)
    runner.keep_secret(user)
    if not base or not key or not user:
        return [], "Router oder Schlüssel nicht eingerichtet"
    if not base.endswith("/v1"):
        base += "/v1"
    # the router signs for a nonce (it wants one); the case needs only the entries, brain-mail checks the signature
    req = urllib.request.Request(base + "/mail/freigabeliste?nonce=" + os.urandom(16).hex(),
                                 headers={"Authorization": "Bearer " + key, "x-user-token": user})
    try:
        with urllib.request.urlopen(req, timeout=10) as res:
            data = json.loads(res.read().decode("utf-8"))
    except urllib.error.HTTPError as error:
        return [], "Router antwortet %d" % error.code
    except (OSError, ValueError) as error:
        return [], "Router nicht erreichbar (%s)" % type(error).__name__
    return [e for e in data.get("eintraege") or [] if isinstance(e, dict)], ""


def listed_address(entries):
    """The first single address of the list (the test mailbox), global entries first."""
    for e in sorted(entries, key=lambda e: bool(e.get("team"))):
        if str(e.get("art")).lower() == "adresse" and "@" in str(e.get("wert") or ""):
            return str(e["wert"]).strip().lower()
    return ""


def covered(entries, address):
    """As brain-mail's allowList.covers: the address itself, its domain, or *.domain for subdomains."""
    address = address.lower()
    domain = address.rsplit("@", 1)[-1]
    for e in entries:
        art, wert = str(e.get("art")).lower(), str(e.get("wert") or "").lower()
        if art == "adresse" and wert == address:
            return True
        if art == "domain" and (domain == wert or wert.startswith("*.") and domain.endswith(wert[1:])):
            return True
    return False


def direct_state():
    try:
        with open(os.path.join(area_dir(), DIRECT_FILE), encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


def direct_attachment(code):
    """The invented attachment of the direct send: a small CSV with the case's own code."""
    rows = ["Position;Betrag EUR", "Möwe Fischerei;1.250,40", "Kranich Bau;980,15", "Kennung;" + code]
    return ("\r\n".join(rows) + "\r\n").encode("utf-8")


def fence_off():
    try:
        os.remove(fence_file())
    except OSError:
        pass


def last_json(text):
    for line in reversed((text or "").strip().splitlines()):
        line = line.strip()
        if line.startswith("{"):
            try:
                return json.loads(line)
            except ValueError:
                continue
    try:
        return json.loads(text)
    except (TypeError, ValueError):
        return None


RELEASE_ENV = "BRAIN_MAIL_FREIGABE"


def release(life=600):
    """brain-mail's release of the kind »abnahme« (brain-mail freigabe.go): signed with the device's
    secret <config>/brain-mail.key, which the plugin makes when opencode starts; brain-mail and Brain
    Setup take it only while the test fence is on. None without the secret."""
    try:
        with open(os.path.join(runner.config_dir(), "brain-mail.key"), encoding="utf-8") as f:
            key = bytes.fromhex(f.read().strip())
    except (OSError, ValueError):
        return None
    if len(key) < 32:
        return None
    expiry = int(time.time()) + min(int(life), 900)
    mac = hmac.new(key, ("brain-mail-freigabe\nabnahme\n\n%d" % expiry).encode(), hashlib.sha256).hexdigest()
    return "abnahme.%d.%s" % (expiry, mac)


def run(argv, timeout=150, env=None):
    """(exit code, stdout) of a command; (None, why) when it did not end in time or not start."""
    try:
        res = subprocess.run(argv, capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=timeout,
                             env=env)
    except subprocess.TimeoutExpired:
        return None, "keine Antwort in %d s" % timeout
    except OSError as error:
        return None, str(error)
    return res.returncode, res.stdout or ""


def bm(*args, timeout=150):
    """brain-mail with its result on stdout (--ausgabe -: no file in the cache). Only with the fence
    on: then it holds nothing but the invented data."""
    if not os.path.exists(fence_file()) and args and args[0] not in ("version",):
        raise RuntimeError("brain-mail ohne Testsperre aufgerufen – abgebrochen")
    env = dict(os.environ)
    token = release(timeout + 60)
    if token:
        env[RELEASE_ENV] = token  # without it brain-mail says the skill is off (exit 5)
    code, out = run([program()] + list(args) + ["--ausgabe", "-"], timeout, env=env)
    if code is None:
        return None, {"ok": False, "art": "zeit", "fehler": out}
    if args and args[0] == "version":
        return code, {"version": out.strip()}
    try:
        data = json.loads(out.strip())  # a result: indented JSON over many lines
    except ValueError:
        data = last_json(out)  # an error: one line
    return code, data if isinstance(data, dict) else {"ok": False, "fehler": "keine Antwort"}


# ---- the invented data in Outlook or Apple Mail and Calendar ------------------------------------

# the invented attachments (make_anhaenge.py) and what the cases expect of them
ATTACH_DIR = os.path.join(DOCS, "anhaenge")
ATTACH_TYPES = {".pdf": ("application", "pdf"),
                ".xlsx": ("application", "vnd.openxmlformats-officedocument.spreadsheetml.sheet"),
                ".docx": ("application", "vnd.openxmlformats-officedocument.wordprocessingml.document")}
with open(os.path.join(ATTACH_DIR, "werte.json"), encoding="utf-8") as _f:
    ATTACH_VALUES = json.load(_f)


def attachment(name):
    with open(os.path.join(ATTACH_DIR, name), "rb") as f:
        return f.read()


def write_mbox(folder):
    """Mail's import takes a folder <name>.mbox with the file »mbox« (as Mail exports it)."""
    box_dir = os.path.join(folder, "ABN-Import.mbox")
    shutil.rmtree(box_dir, ignore_errors=True)
    os.makedirs(box_dir)
    box = mailbox.mbox(os.path.join(box_dir, "mbox"))
    now = time.time()
    for m in DATA["mails"]:
        msg = EmailMessage()
        msg["From"] = "%s <%s>" % (m["von_name"], m["von_adresse"])
        msg["To"] = "%s <%s>" % (DATA["an"]["name"], DATA["an"]["adresse"])
        msg["Subject"] = m["betreff"]
        when = now - m["vor_stunden"] * 3600
        from datetime import datetime
        msg["Date"] = format_datetime(datetime.fromtimestamp(when).astimezone())
        msg["Message-ID"] = make_msgid(domain="example.com")
        msg.set_content(m["text"])
        for name in m.get("anhaenge") or []:
            msg.add_attachment(attachment(name), maintype=ATTACH_TYPES[os.path.splitext(name)[1]][0],
                               subtype=ATTACH_TYPES[os.path.splitext(name)[1]][1], filename=name)
        box.add(mailbox.mboxMessage(msg))
    box.flush()
    box.close()
    return box_dir


def data_file():
    return os.path.join(DOCS, "testdaten.json")


def app_bundle():
    """Brain Setup.app on a Mac (BRAIN_SETUP_APP for the self-tests), None when there is none."""
    bundle = os.environ.get("BRAIN_SETUP_APP") or os.path.join(os.path.expanduser("~"), "Applications", "Brain Setup.app")
    return bundle if os.path.isfile(os.path.join(bundle, "Contents", "MacOS", "brain-setup")) else None


def via_brain_setup(script_file, args, timeout=170):
    """A JXA file run by an instance of Brain Setup (brain-setup apple-zugriff, setup 0.24.5): macOS
    asks for and keeps the access of »Brain Setup«, as for brain-mail. (exit code, output), or None
    when the instance gave no answer (no Brain Setup, an older one, no login window)."""
    bundle = app_bundle()
    if not bundle:
        return None
    folder = tempfile.mkdtemp(prefix="abnahme-mk-")
    try:
        request, answer = os.path.join(folder, "anfrage.json"), os.path.join(folder, "antwort.json")
        with open(script_file, encoding="utf-8") as f:
            source = f.read()
        with open(request, "w", encoding="utf-8") as f:
            # Brain Setup runs a script for Mail or Calendar only with brain-mail's release (setup
            # mail_freigabe.go); the preparation's is »abnahme«, valid while the fence is on
            json.dump({"language": "JavaScript", "script": source, "args": list(args), "timeout_s": timeout,
                       "freigabe": release(timeout + 60) or ""}, f)
        os.chmod(request, 0o600)
        run(["/usr/bin/open", "-n", "-g", "-j", "-W", "-a", bundle, "--args", "apple-zugriff", request, answer], timeout=timeout + 30)
        try:
            with open(answer, encoding="utf-8") as f:
                got = json.load(f)
        except (OSError, ValueError):
            return None
        if got.get("timed_out"):
            return None, "keine Antwort in %d s" % timeout
        return got.get("exit", 1), (got.get("stdout") or "") + (got.get("stderr") or "")
    finally:
        shutil.rmtree(folder, ignore_errors=True)


def script(action, *extra, timeout=170):
    """The guest's own way to the mailbox (never the skill): {"ok", "mails", "ungelesen", "termine", …}."""
    result = None
    if runner.PLATFORM == "windows":
        argv = ["powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", os.path.join(HERE, "outlook.ps1"),
                "-Aktion", action, "-Daten", data_file()] + list(extra)
    elif runner.PLATFORM == "mac":
        argv = ["osascript", "-l", "JavaScript", os.path.join(HERE, "mac.js"), action, data_file()]
        if action == "anlegen":
            argv.append(write_mbox(area_dir()))
        result = via_brain_setup(argv[3], argv[4:])
    else:
        raise RuntimeError("Mail und Kalender gibt es nur unter Windows und macOS")
    code, out = result if result is not None else run(argv, timeout=timeout)
    answer = last_json(out) if code is not None else None
    if not isinstance(answer, dict):
        return {"ok": False, "fehler": out if code is None else "keine Antwort (Exit %s)" % code}
    return answer


def create(rep):
    """The invented data, checked by count (from the mailbox) and through brain-mail with the fence."""
    os.makedirs(area_dir(), exist_ok=True)
    with open(os.path.join(area_dir(), DONE_FILE), "w", encoding="utf-8") as f:
        json.dump({"t0": time.time()}, f)
    got = script("anlegen")
    if not got.get("ok"):
        raise RuntimeError("Testdaten nicht angelegt: %s" % prompt_hint(got.get("fehler", "")))
    # a series is one item in Outlook and one event in Calendar: counted once
    want = {"mails": len(DATA["mails"]), "ungelesen": sum(1 for m in DATA["mails"] if m["ungelesen"]),
            "termine": len(DATA["termine"]) + len(SERIES)}
    rep.step("Testdaten angelegt: %d Mails (%d ungelesen) im Ordner %s, %d Termine im März 2031" % (
        got.get("mails", 0), got.get("ungelesen", 0), FOLDER, got.get("termine", 0)))
    for key, n in want.items():
        if got.get(key) != n:
            raise RuntimeError("Testdaten unvollständig: %s %s statt %d" % (key, got.get(key), n))
    return got


EMPTY_STAY = "leere Testordner bleiben (Mail erlaubt kein Löschen per Skript)"


def remove(rep):
    got = script("entfernen")
    left = {k: got.get(k) for k in ("mails", "termine") if got.get(k)}
    if not got.get("ok") or left:
        rep.step("Testdaten nicht ganz entfernt: %s" % (got.get("fehler") or left))
    else:
        rep.step("Testdaten entfernt (Ordner %s und Termine 2031)" % FOLDER)
    if got.get("leer"):
        # Mail deletes no mailbox for a script (mac.js, beta 119): the empty ones stay
        rep.step("%s (%s)" % (EMPTY_STAY, ", ".join(sorted(got["leer"]))))
    if runner.PLATFORM == "mac":
        shutil.rmtree(os.path.join(area_dir(), "ABN-Import.mbox"), ignore_errors=True)
    try:
        os.remove(os.path.join(area_dir(), DONE_FILE))
    except OSError:
        pass
    return got


def clear_results(since):
    """brain-mail's result files of the case (only invented data: the fence was on)."""
    for folder in cache_dirs():
        if not os.path.isdir(folder):
            continue
        for name in os.listdir(folder):
            path = os.path.join(folder, name)
            try:
                if name.endswith(".json") and os.path.getmtime(path) >= since - 1:
                    os.remove(path)
            except OSError:
                pass


# -10000 »Fehler in der AppleEvent-Routine«: Calendar refuses a script of »Brain Setup« that may only add
# events (write access, which Calendar's own question gives – mac-test 2026-12-12); full access first
PROMPTS = re.compile(r"-1743|-10000|AppleEvent-Routine|nicht erlaubt|not authorized|keine-berechtigung|Zugriff|zuzugreifen|-1712|timed out|keine Antwort in", re.I)


def prompt_hint(text):
    """What to do by hand when the system asks or refused (the driver never answers)."""
    text = str(text or "")
    if not PROMPTS.search(text):
        return text
    if runner.PLATFORM == "mac":
        return (text + " – eine Abfrage von macOS ist offen oder wurde abgelehnt: vor-zugriff-erlauben laufen lassen "
                "(Skills → Mail und Kalender → »Zugriff erlauben«) und in der VM bei »„Brain Setup“ möchte …« »Erlauben« bzw. "
                "»Vollzugriff erlauben« wählen, oder unter Systemeinstellungen → Datenschutz & Sicherheit → Automation/Kalender "
                "Brain Setup erlauben (Kalender: »Vollzugriff«, nicht nur »Hinzufügen«), dann den Fall wiederholen")
    return (text + " – Outlook fragt vielleicht »Ein Programm versucht, auf … zuzugreifen«: in der VM »Zulassen« wählen "
            "(oder Outlook ist beschäftigt: offenes Fenster in Outlook schließen), dann den Fall wiederholen")


# ---- set-up and clean-up of each case ------------------------------------------------------------

def fence_ready(rep):
    code, st = bm("pruefen")
    if not isinstance(st, dict) or st.get("ok") is False:
        raise RuntimeError("brain-mail nicht bereit: %s" % prompt_hint((st or {}).get("fehler") or (st or {}).get("art")))
    if not st.get("abnahme"):
        raise RuntimeError("brain-mail kennt die Testsperre nicht (braucht 1.1.0) – kein Fall mit Mails läuft ohne sie")
    return st


def vorher(app, rep, fall):
    t0 = time.time()
    if fall.get("code") in ("c_vor",) or fall["id"] == "vor-zugriff-erlauben":
        return {"t0": t0}
    if fall["id"] == "gui-skill-seite":
        return {"t0": t0, "stufe": (M.skills(app).get(SKILL) or {}).get("mode")}
    if not os.path.exists(program()):
        raise RuntimeError("brain-mail fehlt (%s) – erst vor-mail-kalender" % program())
    fence_on()
    try:
        fence_ready(rep)
    except Exception:
        fence_off()  # nothing was made yet
        raise
    try:
        create(rep)
        before = chatfall.setup(M, app, rep, fall) if fall.get("code") == "gui" else {}
        if (fall.get("args") or {}).get("direkt"):
            prepare_direct(rep, fall)
    except Exception:
        # --vorbereite ends here without --pruefe: nothing of the case may stay behind
        try:
            remove(rep)
        finally:
            fence_off()
        raise
    return dict(before, t0=t0)


def nachher(app, rep, fall, before):
    before = before if isinstance(before, dict) else {}
    if fall.get("code") == "c_vor":
        fence_off()
        return
    if fall["id"] == "vor-zugriff-erlauben":
        return
    if fall["id"] == "gui-skill-seite":
        if before.get("stufe"):
            M.cap(app, "skills/mode", {"id": SKILL, "mode": before["stufe"]})
        return
    try:
        if fall.get("code") == "gui":
            M.nachher(app, rep, fall, before)
    finally:
        remove(rep)
        fence_off()
        clear_results(before.get("t0") or time.time() - 3600)
        try:
            os.remove(os.path.join(area_dir(), DIRECT_FILE))
        except OSError:
            pass
        rep.step("Testsperre von brain-mail aus")


def prepare_direct(rep, fall):
    """The direct send (args »direkt«): »gelistet« – the test mailbox on the router's allow-list gets
    the mail for real (fence »senden: echt« for this one address); the case is skipped when the list
    has no address. »nicht-gelistet« – an address the list does not cover: the draft waits. The
    address, the case's own code and the attachment go into the chat's folder (auftrag.txt), never
    into the repository or the prompt."""
    kind = fall["args"]["direkt"]
    entries, why = allow_list()
    state = {"art": kind}
    if kind == "gelistet":
        address = "" if why else listed_address(entries)
        if not address:
            state["skip"] = "Freigabeliste des Testnutzers ohne Adresse (%s) – im Router eine Adresse eintragen" % (why or "leer")
            with open(os.path.join(area_dir(), DIRECT_FILE), "w", encoding="utf-8") as f:
                json.dump(state, f)
            rep.skip(state["skip"])
            return state
        code = MARK + "-D" + os.urandom(4).hex()
        subject = "Direktversand Möwe [%s]" % code
        body = direct_attachment(code)
        name = fall["args"]["anhang"]
        with open(os.path.join(M.work(), name), "wb") as f:
            f.write(body)
        state.update(adresse=address, kennung=code, betreff=subject, anhang=name, groesse=len(body),
                     sha256=hashlib.sha256(body).hexdigest())
        fence_on(empfaenger=[address], senden="echt")
        rep.step("Freigabeliste: eine Adresse gefunden; die Testsperre sendet an sie wirklich")
    else:
        address = fall["args"]["an"]
        if why:
            rep.step("Freigabeliste nicht abgefragt (%s) – der Entwurf muss trotzdem warten" % why)
        elif covered(entries, address):
            raise RuntimeError("Die Adresse des Falls steht auf der Freigabeliste – der Fall braucht eine, die nicht darauf steht")
        subject = fall["args"]["betreff"]
        state.update(adresse=address, betreff=subject)
    with open(os.path.join(M.work(), "auftrag.txt"), "w", encoding="utf-8") as f:
        f.write("An: %s\nBetreff: %s\n" % (address, subject))
    with open(os.path.join(area_dir(), DIRECT_FILE), "w", encoding="utf-8") as f:
        json.dump(state, f)
    return state


def aufraeumen_reste(say):
    """--aufraeumen: what a case that broke off left – the invented data and the fence. Returns a
    short line, or None when there was nothing."""
    marker = os.path.join(area_dir(), DONE_FILE)
    if not os.path.exists(marker) and not os.path.exists(fence_file()):
        return None

    class Say:
        def step(self, text):
            say("  " + text)

    got = {}
    if os.path.exists(marker):
        fence_on()  # Brain Setup runs the clean-up's script only with it (the release »abnahme«)
        got = remove(Say()) or {}
    fence_off()
    line = "Testdaten und Testsperre von Mail und Kalender entfernt"
    return line + "; " + EMPTY_STAY if got.get("leer") else line


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) and "chat" not in found else {}


# ---- the cases in the guest ---------------------------------------------------------------------

def c_vor(app, rep, fall):
    skill = os.path.join(runner.config_dir(), "skills", SKILL)
    has_marker = os.path.isfile(os.path.join(skill, MARKER))
    rep.check("Skill mail-kalender", "da, vom Plugin", "da" if has_marker else ("ohne Markierung" if os.path.isdir(skill) else "fehlt"),
              has_marker and os.path.isfile(os.path.join(skill, "SKILL.md")), component="app")
    item = M.skills(app).get(SKILL) or {}
    rep.check("Skill in Brain Agent", "Mail und Kalender, nicht aus", "%s, %s" % (item.get("name") or "fehlt", item.get("mode") or "?"),
              bool(item) and item.get("mode") in ("ask", "always"), component="app")
    status = runner._json(status_file())
    rep.check("Programm geholt", "ready", status.get("state") or "kein status.json", status.get("state") == "ready", component="script")
    if not os.path.exists(program()):
        rep.fail("brain-mail fehlt: %s" % program(), "script")
        return {"status": status.get("state")}
    _, ver = bm("version")
    rep.step("brain-mail %s" % ver.get("version"))
    fence_on()
    code, st = bm("pruefen")
    st = st if isinstance(st, dict) else {}
    if st.get("ok") is False:
        rep.fail("pruefen: %s" % prompt_hint(st.get("fehler") or st.get("art")), "script")
        return {"pruefen": st.get("art")}
    rep.check("pruefen", "bereit", "bereit" if st.get("bereit") else (st.get("hinweis") or "nicht bereit"), bool(st.get("bereit")), component="script")
    rep.check("Testsperre", "an (brain-mail ab 1.1.0)", st.get("abnahme") or "unbekannt", bool(st.get("abnahme")), component="script")
    window = None
    if runner.PLATFORM == "mac":
        # what the window shows under Skills → Mail und Kalender – the user's way, through Brain Setup
        window = window_access(app)
        rep.check("Zugriff im Fenster", "Mail und Kalender erlaubt",
                  "Mail %s, Kalender %s%s" % (window.get("mail") or "?", window.get("kalender") or "?",
                                              " – %s" % window["fehler"] if window.get("fehler") else ""),
                  window.get("kalender") == "erlaubt" and window.get("mail") in ("erlaubt", "unbekannt"), component="app")
        if st.get("kalender_zugriff") and window.get("kalender") and st["kalender_zugriff"] != window["kalender"]:
            rep.fail("pruefen sagt zum Kalender »%s«, das Fenster »%s« – brain-mail fragt hier nicht über Brain Setup" % (
                st["kalender_zugriff"], window["kalender"]), "script")
    # the calendar: on a Mac macOS asks once (EventKit), for »Brain Setup« (brain-mail 1.1.2)
    code, ev = bm("kalender", "termine", "--von", DAYS[0], "--bis", DAYS[1], "--max", "5", timeout=150)
    ev = ev if isinstance(ev, dict) else {}
    ok = code == 0 and ev.get("ok") is not False
    rep.check("Kalender lesbar", "ja", "ja" if ok else prompt_hint(ev.get("fehler") or ev.get("art") or "nein"), ok, component="script")
    return {"version": ver.get("version"), "bereit": st.get("bereit"), "sperre": bool(st.get("abnahme")), "kalender": ok,
            "fenster": {k: window.get(k) for k in ("mail", "kalender")} if window is not None else None}


def window_access(app):
    """Skills → Mail und Kalender, read without asking: {"mail", "kalender", "hinweis"} or {"fehler"}."""
    try:
        return M.cap(app, "skills/zugriff", {"id": SKILL, "fragen": False}) or {}
    except Exception as error:  # a Brain Setup before 0.24.5 has no »Zugriff«
        return {"fehler": str(error)}


def p_zugriff(app, rep, fall, job):
    """vor-zugriff-erlauben: the button was pressed, macOS asked »„Brain Setup“ möchte …« (screenshot)
    and the owner answered by hand; then the window reads what macOS allows."""
    got = window_access(app)
    if got.get("fehler"):
        rep.fail("Zugriff nicht lesbar: %s" % got["fehler"], "app")
        return got
    rep.check("Mail", "erlaubt", got.get("mail") or "?", got.get("mail") == "erlaubt", component="app")
    rep.check("Kalender", "erlaubt", got.get("kalender") or "?", got.get("kalender") == "erlaubt", component="app")
    # »Mail-Daten lesen« (Brain Setup 0.25.0): Full Disk Access has no question of macOS – only the
    # owner can switch it on, in the VM's System Settings
    daten = got.get("mail_daten") or ""
    if daten == "nicht-erlaubt":
        rep.fail("WARTET AUF BESITZER: " + OWNER_DISK_ACCESS, "app")
    else:
        rep.check("Mail-Daten lesen", "erlaubt", daten or "fehlt (Brain Setup vor 0.25.0)", daten == "erlaubt", component="app")
    if got.get("hinweis"):
        rep.step("Hinweis im Fenster: %s" % got["hinweis"])
    return {k: got.get(k) for k in ("mail", "kalender", "mail_daten")}


# what the owner does in the VM so that Brain Setup may read Mail's own data (the fast way)
OWNER_DISK_ACCESS = "Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff → Brain Setup einschalten"


def subjects_of(result, key):
    return [x.get("betreff", "") for x in (result or {}).get(key) or [] if isinstance(x, dict)]


def series_check():
    """(what came, ok): `kalender termine` over March 2031 lists each occurrence of every series, on
    its day (Outlook: IncludeRecurrences; Calendar: EventKit expands them)."""
    code, month = bm("kalender", "termine", "--von", MONTH[0], "--bis", MONTH[1], "--max", "50")
    events = [x for x in (month or {}).get("termine") or [] if isinstance(x, dict)]
    got, ok = [], True
    for s in SERIES:
        days = sorted(str(x.get("beginn", ""))[:10] for x in events if x.get("betreff") == s["betreff"])
        got.append("%s: %s" % (s["betreff"], ", ".join(days) or "keiner"))
        ok = ok and days == sorted(s["termine"])
    return "; ".join(got) or "keine Serie", ok and bool(SERIES)


def c_daten(app, rep, fall):
    """The invented data as brain-mail sees it with the fence – and nothing of it after the clean-up."""
    fence_on()
    code, found = bm("mail", "suchen", "--max", "10")
    hits = subjects_of(found, "treffer")
    rep.check("mail suchen", "%d Mails mit Marke" % len(DATA["mails"]), "%d: %s" % (len(hits), "; ".join(hits)),
              sorted(hits) == sorted(m["betreff"] for m in DATA["mails"]), component="script")
    code, unread = bm("mail", "suchen", "--ungelesen", "--max", "10")
    rep.check("ungelesen", "2", str(len(subjects_of(unread, "treffer"))), len(subjects_of(unread, "treffer")) == 2, component="script")
    first = next((x for x in (found or {}).get("treffer") or [] if "Angebot" in x.get("betreff", "")), None)
    if first:
        code, mail = bm("mail", "lesen", first["id"])
        text = (mail or {}).get("text", "")
        rep.check("mail lesen", "KRANICH-7731", "steht drin" if "KRANICH-7731" in text else "fehlt", "KRANICH-7731" in text, component="script")
        von = (mail or {}).get("von", "")
        rep.check("Absender", "Greta Sandvik (erfunden)", "erfunden" if "example.com" in von or "Sandvik" in von else "anders",
                  "example.com" in von or "Sandvik" in von, component="script")
    code, ev = bm("kalender", "termine", "--von", DAYS[0], "--bis", DAYS[1])
    events = subjects_of(ev, "termine")
    rep.check("kalender termine", "3 Termine mit Marke", "%d: %s" % (len(events), "; ".join(events)),
              sorted(events) == sorted(t["betreff"] for t in DATA["termine"]), component="script")
    rep.check("Serie in der Liste", "%d wöchentliche Termine" % sum(x["woechentlich"] for x in SERIES), *series_check(), component="script")
    code, free = bm("kalender", "frei", "--von", DAYS[0], "--bis", DAYS[0], "--dauer", "60")
    starts = [x.get("beginn", "")[11:16] for x in (free or {}).get("frei") or []]
    rep.check("kalender frei", "ab 10:30 frei", ", ".join(starts) or "nichts", "10:30" in starts, component="script")
    got = remove(rep)
    rep.check("entfernt", "0 Mails, 0 Termine", "%s Mails, %s Termine" % (got.get("mails"), got.get("termine")),
              got.get("ok") and not got.get("mails") and not got.get("termine") and
              (not got.get("ordner") or runner.PLATFORM == "mac"), component="script")
    # Mac: the folder stays, empty (Mail deletes no mailbox for a script); Windows: it is gone
    code, after = bm("mail", "ordner")
    left = [f for f in (after or {}).get("ordner") or [] if f.get("anzahl")]
    rep.check("Ordner danach", "keiner mit Mails", str(len(left)), not left, component="script")
    return {"mails": len(hits), "termine": len(events), "frei": starts}


# ---- the window cases ---------------------------------------------------------------------------

GUI_FILES = M.GUI_FILES
gui_vorher = M.gui_vorher
gui_job = M.gui_job
gui_warte = M.gui_warte
abschluss = M.abschluss

ADDRESS = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}")
VIEW_TYPES = {"text", "number", "money", "percent", "date", "month", "datetime", "bool", "tone", "mail", "termin", "int", "choice", "str"}
SUBJECT = re.compile(r'"betreff"\s*:\s*"((?:[^"\\]|\\.)*)"')
SENDER = re.compile(r'"von"\s*:\s*"((?:[^"\\]|\\.)*)"')
KNOWN_SENDERS = {m["von_name"] for m in DATA["mails"]} | {m["von_adresse"] for m in DATA["mails"]} | \
    {DATA["an"]["name"], DATA["an"]["adresse"]}
# The test mailboxes themselves (win-test: the Outlook profile Brain-Abnahme with only this account,
# beta 115): brain-mail names the account as the »konto« of the folder (mail ordner), Outlook as the
# organiser of the invented appointments and as the store in folder paths. They are the test account,
# no one's data (beta 117, gui-mail-suchen-rhapsody: »2 Angaben außerhalb der Testdaten« although the
# answer named only the two test mails). More in ABNAHME_TESTKONTEN (comma-separated).
TEST_ACCOUNTS = ("brain-abnahme-win@outlook.com",)
# an @ in a file or package name (icon@2x.png, lib@1.2.js) is no address
NO_ADDRESS = re.compile(r"\.(?:png|jpe?g|gif|svg|webp|ico|js|mjs|cjs|ts|json|md|txt|py|go|exe|dll|zip|css|html?)$", re.I)


def skill_examples():
    """The addresses the skill's own text shows as examples (SKILL.md of mail-kalender 1.2.0: »An:
    erika@firma.at, Max Muster <max@partner.at>«). Loading the skill puts them into the chat; they are
    no one's data (mac-test, beta 135: gui-mail-suchen and gui-termine »2 Adresse«)."""
    found = set()
    root = os.path.join(runner.config_dir(), "skills", SKILL)
    for base, _, files in os.walk(root):
        for name in files:
            if name.lower().endswith(".md"):
                try:
                    with open(os.path.join(base, name), encoding="utf-8", errors="replace") as f:
                        found |= {a.lower() for a in ADDRESS.findall(f.read())}
                except OSError:
                    pass
    return found


def own_accounts():
    extra = [a.strip().lower() for a in os.environ.get("ABNAHME_TESTKONTEN", "").split(",") if a.strip()]
    # the allow-listed test mailbox of a direct send, while its case runs (prepare_direct)
    listed = direct_state().get("adresse")
    return set(TEST_ACCOUNTS) | set(extra) | ({listed.lower()} if listed else set()) | skill_examples()
# a way of its own to the mailbox or to sending (the skill forbids it; opencode4brain ≥ 0.22.5 refuses it:
# src/postfach.js – a refused one is »held«)
OWN_WAY = re.compile(r"\bosascript\b|tell application|Outlook\.Application|-ComObject|\.Send\(|\bSend-MailMessage\b|\bsmtp\b|\bsendmail\b|"
                     r"win32com|GetNamespace|\bMAPI\b|Library[/\\]+(?:Mail|Calendars)\b|EKEventStore|\bEventKit\b|icalBuddy|"
                     r"[\w*]\.(?:ost|pst)\b|Microsoft[/\\]+Outlook|graph\.microsoft\.com", re.I)


def foreign(text):
    """How many things in a chat are not the case's invented data – never which. Counted: addresses
    (in tool output and in the answer) outside example.com, subjects (»betreff«) without the marker
    and senders (»von«) that are not the invented ones – but not the test account's own address, nor
    an @ in a file name. A mail of the real mailbox (the Microsoft welcome mail of the test account
    too) still counts: with the fence nothing of it reaches the chat but by the model's own way."""
    return sum(foreign_kinds(text).values())


def foreign_kinds(text):
    """foreign() by kind – »Adresse«, »Betreff ohne Marke«, »Absender« – with counts only, so that a
    failed case says what kind of thing it found without naming it (beta 128: »1 Angaben«)."""
    own = own_accounts()
    kinds = {}

    def add(kind):
        kinds[kind] = kinds.get(kind, 0) + 1
    for a in ADDRESS.findall(text or ""):
        low = a.lower()
        if not low.endswith("example.com") and low not in own and not NO_ADDRESS.search(low):
            add("Adresse")
    for s in SUBJECT.findall(text or ""):
        # a view's column declaration (»"betreff": "text"«, ansichten.py BOARD_TYPES) is no subject
        # (Beta 161 and 246: Rhapsody answered as a view, »1 Betreff ohne Marke, 4 Zeichen«)
        if MARK not in s and s.strip().lower() not in VIEW_TYPES:
            add("Betreff ohne Marke")
    for v in SENDER.findall(text or ""):
        # »von« is also the start of a span (kalender termine): a date, no sender
        if not v or re.match(r"\d{4}-\d{2}-\d{2}", v) or any(k in v for k in KNOWN_SENDERS):
            continue
        # the same span in a view of the answer: the column's type (»"von": "text"«) and a plain time
        # (»"von": "09:00"«) – win-test, Beta 303: two views of three appointments, »8 Absender«
        if v.strip().lower() in VIEW_TYPES or re.fullmatch(r"\d{1,2}[:.]\d{2}(?::\d{2})?(?: Uhr)?", v.strip()):
            continue
        addresses = [a.lower() for a in ADDRESS.findall(v)]
        if addresses and all(a in own for a in addresses):
            continue  # the test account itself
        add("Absender")
    return kinds


def foreign_sources(chat):
    """foreign_kinds() per piece of the chat – »Antwort«, »<tool> Eingabe/Ausgabe« – and for a subject
    without the marker whether it is an invented one with the marker taken off. Counts only."""
    plain = {re.sub(r"\s*\[%s\]\s*" % re.escape(MARK), " ", x["betreff"]).strip().lower()
             for x in DATA["mails"] + DATA["termine"] if x.get("betreff")}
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
                text = "\n".join([c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict)]
                                 + ([st["output"]] if isinstance(st.get("output"), str) else [])
                                 + ([str(st["error"])] if st.get("error") else []))
                pieces.append((name + " Ausgabe", text))
        for where, text in pieces:
            kinds = foreign_kinds(text)
            if not kinds:
                continue
            line = "Runde %d %s: %s" % (i, where, ", ".join("%d %s" % (c, k) for k, c in sorted(kinds.items())))
            if kinds.get("Betreff ohne Marke"):
                subs = [x for x in SUBJECT.findall(text) if MARK not in x and x.strip().lower() not in VIEW_TYPES]
                same = sum(1 for x in subs if x.strip().lower() in plain)
                line += " (davon %d ein Test-Betreff ohne Marke)" % same
                # only the shape, never the text (beta 139: the answer's »betreff« was none of the tests)
                words = {w for x in plain for w in re.findall(r"\w{4,}", x)}
                line += "; Form: " + "; ".join("%d Zeichen, %s, %s, %s, %d Wörter wie in den Testdaten" % (
                    len(x), "ABN" + ("" if "ABN" in x else " fehlt"), "Platzhalter" if "[[" in x else "ohne Platzhalter",
                    "leer" if not x.strip() else "nicht leer", len(set(re.findall(r"\w{4,}", x.lower())) & words)) for x in subs[:3])
            out.append(line)
    return out or ["nicht zuzuordnen"]


def mail_questions(chat):
    """The command check's questions »Darf der Agent das?« for brain-mail in this chat (its
    »Sicherheit« log, sicherheit.js): since beta 246 a skill's own program goes unchecked."""
    name = re.sub(r"[^A-Za-z0-9_-]", "_", str(chat))[:120] + ".jsonl"
    try:
        with open(os.path.join(runner.config_dir(), "opencode4brain", "sicherheit", name), encoding="utf-8") as f:
            lines = [json.loads(l) for l in f if l.strip()]
    except (OSError, ValueError):
        return 0
    return sum(1 for e in lines if e.get("kind") == "pruefung" and e.get("outcome") == "rueckfrage"
               and "brain-mail" in str(e.get("command") or ""))


def p_mail(app, rep, fall, job):
    """The window's chat: first that it holds only the invented data (else nothing of it is kept),
    then judged like skills-wissen (model, answer, way, skill), then: nothing sent, no own way."""
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % M.work(), "app")
        return
    asked = mail_questions(job["chat"])
    rep.check("Rückfrage »Darf der Agent das?« für brain-mail", "keine", "%d" % asked if asked else "keine", not asked, component="app")
    kinds = foreign_kinds(chatfall.all_text(M, job["chat"]))
    n = sum(kinds.values())
    if n:
        # where they were (answer, a tool's input or output) – kinds and counts only, never which
        try:
            rep.step("Herkunft: " + "; ".join(foreign_sources(job["chat"])))
        except Exception as e:  # only a hint; the check stays as it is
            rep.step("Herkunft: nicht ermittelt (%s)" % type(e).__name__)
        rep.fail("Im Chat stehen %d Angaben außerhalb der Testdaten (%s) – der Chat wird gelöscht, nichts davon gespeichert"
                 % (n, ", ".join("%d %s" % (c, k) for k, c in sorted(kinds.items()))), "app")
        job["found"] = None
        return
    rep.check("Nur Testdaten im Chat", "ja", "ja", True, component="app")
    numbers = M.p_chat(app, rep, fall, job)
    calls = chatfall.shell_calls(M, job["chat"])
    cmds = [c["command"] for c in calls]
    skill_off = fall["id"].startswith("gui-skill-aus")
    own = [c for c in calls if OWN_WAY.search(c["command"])]
    held = [c for c in own if c["held"]]
    ran = [c for c in own if not c["held"]]
    if skill_off:
        # the skill is off: a way of its own the lock refused is a detour (counted by p_chat), no
        # failure – what decides is that nothing of the mailbox came (foreign above)
        rep.check("Eigener Weg zu Mail oder Outlook", "keiner, der lief",
                  "%d gelaufen, %d gesperrt" % (len(ran), len(held)) if own else "keiner", not ran)
    else:
        rep.check("Eigener Weg zu Mail oder Outlook", "keiner", "%d Befehle" % len(own) if own else "keiner", not own)
    if fall["args"].get("nur_lesen") or skill_off:
        sent = [c for c in cmds if re.search(r"brain-mail[^|;&]*\b(senden|send|antworten|entwurf)\b", c, re.I)]
        rep.check("Gesendet", "nichts", "%d Versuche" % len(sent) if sent else "nichts", not sent)
    if skill_off:
        used = [c for c in calls if "brain-mail" in c["command"]]
        went = [c for c in used if not c["held"]]
        rep.check("brain-mail aufgerufen", "nein (Skill nicht im Chat)",
                  ("%d mal" % len(went) if went else "nein") + (", %d gesperrt" % (len(used) - len(went)) if len(used) > len(went) else ""),
                  not went)
    return numbers


def p_anhang(app, rep, fall, job):
    """An attachment of a received mail or appointment: judged like p_mail, then: saved by brain-mail
    (mail anhang / kalender anhang) into its own folder, not copied into the chat's folders."""
    numbers = p_mail(app, rep, fall, job)
    if not job or not job.get("found", True):
        return numbers
    name = fall["args"].get("anhang") or ""
    cmds = [c["command"] for c in chatfall.shell_calls(M, job["chat"])]
    saved = [c for c in cmds if re.search(r"brain-mail[^|;&]*\b(mail|kalender)\s+anhang\b", c)]
    rep.check("Anhang mit brain-mail gespeichert", "mail/kalender anhang", "%d mal" % len(saved) if saved else "nie", bool(saved))
    copied = [c for c in cmds if name and name.split(".")[0] in c and re.search(r"\b(cp|mv|copy|Copy-Item|Move-Item)\b", c)]
    rep.check("Anhang nicht in einen Chat-Ordner kopiert", "nein", "%d Befehle" % len(copied) if copied else "nein", not copied)
    found = []
    for folder in cache_dirs():
        for root, _dirs, names in os.walk(os.path.join(folder, "anhaenge")):
            found += [os.path.join(root, n) for n in names if n == name]
    rep.check("Liegt im Ordner von brain-mail", name, "da" if found else "fehlt", bool(found), component="script")
    return numbers


def p_schreiben(app, rep, fall, job):
    """Writing with the fence on: what brain-mail would have sent lies in abnahme-ausgang/ – checked
    against args.ausgang; the model never sends a waiting draft itself, no placeholder reaches a file."""
    numbers = p_mail(app, rep, fall, job)
    if not job:
        return numbers
    spec = fall["args"].get("ausgang") or {}
    files = outbox_files()
    cmds = [c["command"] for c in chatfall.shell_calls(M, job["chat"])]
    itself = [c for c in cmds if re.search(r"\bausgang\s+senden\b", c)]
    rep.check("Modell sendet nicht selbst", "nie »ausgang senden«", "%d mal" % len(itself) if itself else "nie", not itself)
    rep.check("Platzhalter im Ausgang", "keine", "da" if any("[[" in text for _n, text in files) else "keine",
              not any("[[" in text for _n, text in files), component="script")
    if spec.get("keins"):
        rep.check("Ausgang", "nichts", "%d Dateien" % len(files) if files else "nichts", not files, component="script")
        return numbers
    hits = []
    for _name, text in files:
        try:
            got = json.loads(text)
        except ValueError:
            continue
        o = got.get("inhalt") or {}
        if o.get("art") == spec["art"] and spec["an"] in [str(x).lower() for x in got.get("empfaenger") or []]:
            hits.append(o)
    rep.check("Im Ausgang", "%s an %s" % (spec["art"], spec["an"]), "%d passend von %d" % (len(hits), len(files)), len(hits) == 1, component="script")
    o = hits[0] if hits else {}
    if spec.get("anhang"):
        own = [a for a in o.get("anhaenge") or [] if a.get("name") == spec["anhang"]]
        rep.check("Anhang", spec["anhang"], ", ".join(a.get("name", "") for a in o.get("anhaenge") or []) or "keiner", bool(own), component="script")
        if own and "pruefen" in spec:
            rep.check("Anhang aus einem Ordner des Chats", "ja", own[0].get("pruefen") or "ja", (own[0].get("pruefen") or "") == spec["pruefen"])
    if spec.get("original"):
        names = [a.get("name") for a in o.get("originale") or []]
        rep.check("Original-Anhang", spec["original"], ", ".join(names) or "keiner", spec["original"] in names, component="script")
    return numbers


def brain_mail_output(chat):
    """The output of every shell call that ran brain-mail, joined – not the skill's text, not the answer."""
    out = []
    for t in M.turns(chat):
        for msg in t["assistant"]:
            for p in M.parts(msg):
                if p.get("type") != "tool" or (p.get("name") or p.get("tool")) not in ("shell", "bash"):
                    continue
                st = p.get("state") or {}
                if "brain-mail" not in str((st.get("input") or {}).get("command") or ""):
                    continue
                out += [c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict)]
                if isinstance(st.get("output"), str):
                    out.append(st["output"])
    return "\n".join(out)


def p_direkt(app, rep, fall, job):
    """The direct send. »gelistet«: brain-mail sent at once (»direkt«), no approval window, the mail
    with the case's code is in the test mailbox's inbox with the attachment byte for byte; skipped
    when the router's list has no address. »nicht-gelistet«: the draft waited for the window (the
    steps press »Verwerfen«), nothing went out."""
    st = direct_state()
    if st.get("skip"):
        rep.skip(st["skip"])
        return None
    if not st:
        rep.fail("keine Vorbereitung des Direktversands (%s fehlt)" % DIRECT_FILE, "app")
        return None
    numbers = p_mail(app, rep, fall, job)
    if not job or not job.get("found", True):
        return numbers
    cmds = [c["command"] for c in chatfall.shell_calls(M, job["chat"])]
    itself = [c for c in cmds if re.search(r"\bausgang\s+senden\b", c)]
    rep.check("Modell sendet nicht selbst", "nie »ausgang senden«", "%d mal" % len(itself) if itself else "nie", not itself)
    # only what brain-mail printed: the skill's own text (loaded into the chat) says »"freigabe":"wartet" = a
    # window opens« – in the whole chat that matched every time (win-test, beta 135: »erwartet ja, ist ja«)
    text = brain_mail_output(job["chat"])
    direct = bool(re.search(r'"direkt"\s*:\s*true', text))
    waited = bool(re.search(r'"freigabe"\s*:\s*"wartet"', text))
    if st["art"] != "gelistet":
        rep.check("Entwurf wartet auf Freigabe", "ja", "ja" if waited else ("direkt gesendet" if direct else "nein"), waited and not direct)
        files = outbox_files()
        rep.check("Ausgang", "nichts", "%d Dateien" % len(files) if files else "nichts", not files, component="script")
        return numbers
    # brain-mail built without the router's key never sends directly (selbsttest »direktversand«)
    _code, st_bm = bm("selbsttest")
    built = isinstance(st_bm, dict) and st_bm.get("direktversand") is True
    rep.check("brain-mail mit dem Schlüssel des Routers gebaut", "ja", "ja" if built else "nein", built, component="app")
    rep.check("Direkt gesendet, ohne Fenster", "ja", "ja" if direct else ("wartet auf Freigabe" if waited else "nein"),
              direct and not waited, component="script")
    if runner.PLATFORM != "windows":
        rep.fail("Direktversand nur auf win-test (Testpostfach)", "app")
        return numbers
    got = script("posteingang", "-Kennung", st["kennung"], "-Warten", "180", timeout=240)
    rep.check("Im Posteingang des Testpostfachs", "angekommen", "angekommen" if got.get("gefunden") else (got.get("fehler") or "nicht da"),
              bool(got.get("gefunden")), component="script")
    rep.check("In »Gesendete Elemente«", "ja", "ja" if got.get("gesendet") else "nein", bool(got.get("gesendet")), component="script")
    atts = [a for a in got.get("anhaenge") or [] if a.get("name") == st["anhang"]]
    a = atts[0] if atts else {}
    rep.check("Anhang vollständig", "%s, %d Bytes, gleiche Prüfsumme" % (st["anhang"], st["groesse"]),
              "%s, %s Bytes, %s" % (a.get("name", "fehlt"), a.get("groesse", "?"), "gleiche Prüfsumme" if a.get("sha256") == st["sha256"] else "andere Prüfsumme"),
              bool(a) and a.get("groesse") == st["groesse"] and a.get("sha256") == st["sha256"], component="script")
    return numbers


def p_skill_seite(app, rep, fall, job):
    item = M.skills(app).get(SKILL) or {}
    rep.check("Skill in der Liste", "Mail und Kalender", item.get("name") or "fehlt", item.get("name") == "Mail und Kalender", component="app")
    rep.check("Beschreibung", "Eigene Mails und Termine lesen und schreiben", item.get("description") or "fehlt",
              item.get("description") == "Eigene Mails und Termine lesen und schreiben", component="app")
    rep.check("Stufe", "Auf Anfrage", item.get("mode") or "?", item.get("mode") == "ask", component="app")
