"""Acceptance cases of »Besprechung mitschreiben« (brain-setup 0.31.0): Hex set up hidden in
~/.brain-setup/hex, the entry under »Neuer Chat«, the question whether everybody has been told,
and a real recording of the computer's sound up to the chat that summarizes it.

The sound is daten/besprechung.wav (six German sentences, about 85 s: five of FLEURS, CC BY 4.0,
one invented bank sentence spoken with Piper), played in the guest while the window records
(warte_antwort 1 = gui_warte n=1). Its text is in daten/bank.json; the »Andere« lines of the
transcript are judged by their word error rate against it. Nothing real is recorded: the VMs have
no microphone input of their own.
"""
import json
import os
import shutil
import subprocess
import sys
import time
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
sys.path.insert(0, os.path.join(ROOT, "hex"))
import chatfall  # noqa: E402
import runner  # noqa: E402
from messen import wer  # noqa: E402

M = chatfall.load("besprechung")
DOCS = os.path.join(HERE, "daten")
CLIP = os.path.join(DOCS, "besprechung.wav")
WER_MAX = 0.25        # measured 7–8 % on the computer's sound (docs/plan-hex.md)
VERSION = "3.8.1"
PROTECTED = ("Documents", "Desktop", "Downloads", "Dokumente", "Schreibtisch")


def bank():
    with open(os.path.join(DOCS, "bank.json"), encoding="utf-8") as f:
        return json.load(f)


def GUI_FILES(fall):
    return []


# ---- Hex -------------------------------------------------------------------------------------

def hex_dir():
    return os.path.join(os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup"), "hex")


def hex_cli():
    if runner.PLATFORM == "windows":
        return os.path.join(hex_dir(), "hex.com")
    return os.path.join(hex_dir(), "Hex.app", "Contents", "MacOS", "hex")


def hexj(*args, timeout=30):
    flags = 0x08000000 if runner.PLATFORM == "windows" else 0  # CREATE_NO_WINDOW
    res = subprocess.run([hex_cli()] + list(args) + ["--json"], capture_output=True, timeout=timeout, creationflags=flags)
    try:
        return json.loads(res.stdout.decode("utf-8", "replace") or "{}")
    except ValueError:
        return {"error": (res.stdout + res.stderr).decode("utf-8", "replace")[:300], "code": res.returncode}


def meetings():
    return hexj("meetings", "list").get("meetings") or []


def view(app, lines=False):
    return app.call("GET", "besprechung" + ("?lines=1" if lines else ""))


# ---- cases -----------------------------------------------------------------------------------

def c_vor(app, rep, fall):
    folder = hex_dir()
    try:
        with open(os.path.join(folder, ".brain-setup-version"), encoding="utf-8") as f:
            have = f.read().strip()
    except OSError:
        have = ""
    rep.check("Hex in ~/.brain-setup/hex", VERSION, have or "fehlt", have == VERSION, component="app")
    rep.check("Programm", "da", "da" if os.path.exists(hex_cli()) else "fehlt", os.path.exists(hex_cli()), component="app")
    st = {}
    for _ in range(12):  # the app starts Hex within 20 s of its own start
        st = hexj("status")
        if st.get("pid"):
            break
        time.sleep(5)
    rep.check("Hex läuft", "ja", "ja (pid)" if st.get("pid") else (st.get("error") or "nein")[:80], bool(st.get("pid")), component="app")
    model = st.get("model") or {}
    rep.check("Modell", "parakeet_v3 da", "%s, %s" % (model.get("id"), "da" if model.get("installed") else "fehlt"),
              model.get("installed") is True, component="app")
    rep.check("Fenster von Hex", "zu", "offen" if (st.get("window") or {}).get("open") else "zu",
              not (st.get("window") or {}).get("open"), component="app")
    sett = hexj("settings", "list")
    flat = json.dumps(sett, ensure_ascii=False)
    for key, want in (("meetings.summaries", "false"), ("sound_effects", "false"), ("meetings.default_policy", "never_offer")):
        found = find_setting(sett, key)
        same = str(found).lower() == want or (want == "false" and str(found).lower() in ("off", "0", "no"))
        rep.check("Einstellung " + key, want.replace("false", "aus"), str(found), same, component="app")
    hotkey = str(find_setting(sett, "dictation_hotkey"))
    rep.check("Diktat-Kürzel", "mit F19", hotkey, "f19" in hotkey.lower(), component="app")
    if runner.PLATFORM == "windows":
        start = os.path.join(os.environ.get("APPDATA", ""), "Microsoft", "Windows", "Start Menu", "Programs")
        links = [os.path.join(r, n) for r, _, ns in os.walk(start) for n in ns if "hex" in n.lower()]
        rep.check("Startmenü", "kein Eintrag Hex", ", ".join(links) or "keiner", not links, component="app")
        uninstall = subprocess.run(["reg", "query", r"HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall", "/s", "/f", "Hex", "/d"],
                                   capture_output=True, creationflags=0x08000000).stdout.decode("utf-8", "replace")
        rep.check("Apps-Eintrag", "keiner", "da" if "DisplayName" in uninstall else "keiner", "DisplayName" not in uninstall, component="app")
    v = view(app)
    rep.check("Brain Agent: Besprechung", "verfügbar, bereit", "%s, %s, %s" % ("verfügbar" if v.get("available") else "nicht verfügbar",
              "bereit" if v.get("ready") else "nicht bereit", v.get("state") or "?"), v.get("available") and v.get("ready") and v.get("state") == "idle",
              component="app")
    return {"hex": have, "settings_bytes": len(flat)}


def find_setting(obj, key):
    """A value of `hex settings list --json`, flat (»a.b«) or nested."""
    if isinstance(obj, dict):
        if key in obj:
            v = obj[key]
            return v.get("value") if isinstance(v, dict) and "value" in v else v
        for k, v in obj.items():
            if isinstance(v, dict) and key.startswith(k + "."):
                found = find_setting(v, key[len(k) + 1:])
                if found is not None:
                    return found
        for v in obj.values():
            if isinstance(v, (dict, list)):
                found = find_setting(v, key)
                if found is not None:
                    return found
    if isinstance(obj, list):
        for item in obj:
            if isinstance(item, dict) and (item.get("key") == key or item.get("name") == key):
                return item.get("value")
    return None


def vorher(app, rep, fall):
    if fall.get("code") != "gui":
        return None
    v = view(app)
    if v.get("state") not in ("idle", ""):
        raise RuntimeError("es läuft schon eine Besprechung (%s)" % v.get("state"))
    if not v.get("ready"):
        raise RuntimeError("Besprechung mitschreiben ist nicht bereit (Hex/Modell)")
    return {"meetings": [m.get("id") for m in meetings()], "t0": time.time()}


def gui_vorher(app, rep, fall):
    return chat_ids()


def chat_ids():
    return [s["id"] for s in M.listed(M.oc("GET", "/api/session?limit=30&order=desc&archived=false&parentID=null")) if s.get("id")]


def gui_job(app, rep, fall, prev):
    known = set(prev.get("jobs") or [])
    new = [c for c in chat_ids() if c not in known]
    return {"before": (prev.get("settings") or {}).get("meetings") or [], "chats": new, "chat": view(app).get("chat") or (new[0] if new else "")}


def play(rep):
    if runner.PLATFORM == "windows":
        cmd = ["powershell", "-NoProfile", "-Command", "(New-Object Media.SoundPlayer '%s').PlaySync()" % CLIP.replace("'", "''")]
    else:
        cmd = ["/usr/bin/afplay", CLIP]
    t = time.time()
    res = subprocess.run(cmd, capture_output=True, timeout=180)
    rep.step("Ton abgespielt: %.0f s, Rückgabe %d" % (time.time() - t, res.returncode))
    if res.returncode:
        rep.fail("Abspielen: " + (res.stderr or res.stdout).decode("utf-8", "replace")[:200], "app")


def gui_warte(app, rep, fall, prev, n):
    if n == 1:  # recording → play the other side of the meeting
        end = time.time() + 30
        while time.time() < end and view(app).get("state") != "recording":
            time.sleep(1)
        v = view(app)
        if v.get("state") != "recording":
            rep.fail("keine Aufnahme nach 30 s (%s)" % (v.get("error") or v.get("state")), "app")
            return
        time.sleep(3)
        play(rep)
        time.sleep(4)
        lines = view(app, lines=True).get("lines") or []
        rep.step("Zeilen während der Aufnahme: %d (Andere: %d)" % (len(lines), sum(1 for l in lines if l.get("who") == "Andere")))
        return
    # n == 2: after »Stoppen« – the transcript, then the chat's answer
    end = time.time() + min(150, rep.left() - 10)
    v = {}
    while time.time() < end:
        v = view(app)
        if v.get("state") == "idle" and (v.get("chat") or v.get("error")):
            break
        time.sleep(2)
    if not v.get("chat"):
        rep.fail("kein Chat nach dem Stoppen (%s)" % (v.get("error") or v.get("state")), "app")
        return
    rep.step("Chat der Mitschrift: %s" % v["chat"])
    t = M.wait_turn(rep, v["chat"], 1)
    rep.step("Antwort %s" % ("fertig" if t and "haengt" not in t else "nicht fertig"))


def transcript_path(chat):
    """The transcript file the chat's first message names (any part, any shape of the message)."""
    import re
    for m in M.messages(chat):
        if (m.get("type") or (m.get("info") or {}).get("role")) != "user":
            continue
        found = re.findall(r"((?:/|[A-Za-z]:\\\\?)[^\n\"]*?Besprechungen[^\n\"]*?\.md)", json.dumps(m, ensure_ascii=False))
        if found:
            return found[0].replace("\\\\", "\\")
        return ""
    return ""


def p_abbrechen(app, rep, fall, job):
    v = view(app)
    rep.check("Aufnahme", "keine (abgebrochen)", v.get("state") or "?", v.get("state") == "idle", component="app")
    st = hexj("status")
    state = (st.get("meeting") or {}).get("state") or "idle"
    rep.check("Hex", "nimmt nicht auf", state, state not in ("recording", "starting"), component="app")
    new = [m.get("id") for m in meetings() if m.get("id") not in (job or {}).get("before", [])]
    rep.check("Neue Besprechung in Hex", "keine", ", ".join(new) or "keine", not new, component="app")
    rep.check("Neuer Chat", "keiner", ", ".join((job or {}).get("chats") or []) or "keiner", not (job or {}).get("chats"), component="app")
    return {}


def p_ohne_ton(app, rep, fall, job):
    """Hex keeps no recording without a spoken word (keep_or_discard): the app must notice and be free
    again, not wait half an hour for a transcript that never comes (beta 310)."""
    v = view(app)
    rep.check("Aufnahme", "zu Ende (idle)", v.get("state") or "?", v.get("state") == "idle", component="app")
    want = "In der Aufnahme wurde nichts gesprochen erkannt."
    rep.check("Hinweis", want, v.get("error") or "keiner", v.get("error") == want, component="app")
    new = [m.get("id") for m in meetings() if m.get("id") not in (job or {}).get("before", [])]
    rep.check("Neue Besprechung in Hex", "keine", ", ".join(new) or "keine", not new, component="app")
    rep.check("Neuer Chat", "keiner", ", ".join((job or {}).get("chats") or []) or "keiner", not (job or {}).get("chats"), component="app")
    return {}


def p_mitschrift(app, rep, fall, job):
    job = job or {}
    new = [m for m in meetings() if m.get("id") not in job.get("before", [])]
    rep.check("Besprechung in Hex", "eine, fertig", ", ".join("%s %s" % (m.get("id"), m.get("status")) for m in new) or "keine",
              len(new) == 1 and new[0].get("status") == "complete", component="app")
    chat = job.get("chat")
    rep.check("Chat", "geöffnet", chat or "keiner", bool(chat), component="app")
    if not chat:
        return {}
    path = transcript_path(chat)
    rep.check("Datei genannt", "Besprechungen/… Besprechung.md", os.path.basename(path) or "keine",
              "Besprechungen" in path and path.endswith(".md"), component="app")
    text = ""
    if any(os.sep + p + os.sep in path for p in PROTECTED):
        rep.step("Datei liegt in einem geschützten Ordner – Mitschrift aus Hex gelesen")
    elif path:
        try:
            with open(path, encoding="utf-8") as f:
                text = f.read()
        except OSError as error:
            rep.check("Datei", "da", str(error)[:80], False, component="app")
    if text:
        rep.check("Kopf der Datei", "Zeit, Ich/Andere, Hinweis", "ok" if "Andere" in text and "Ich" in text else "unvollständig",
                  "Andere" in text and "Ich" in text, component="app")
        blocks = [b.strip().split("\n", 1) for b in text.split("\n\n") if b.strip().startswith("**")]
        andere = " ".join(b[1] for b in blocks if len(b) == 2 and b[0].startswith("**Andere**"))
    else:
        show = hexj("meetings", "show", new[0]["id"]) if new else {}
        andere = " ".join(e.get("text", "") for e in show.get("entries") or [] if e.get("source") == "system")
    w, n = wer(bank()["text"], andere)
    rep.check("Wortfehler »Andere«", "höchstens %d %%" % (WER_MAX * 100), "%.1f %% von %d Wörtern" % (w * 100, n), w <= WER_MAX, component="model")
    ts = M.turns(chat)
    answer = M.answer_text(ts[0]) if ts else ""
    rep.check("Zusammenfassung im Chat", "eine Antwort", "%d Zeichen" % len(answer), len(answer) > 80, component="model")
    rep.check("Fenster von Hex", "zu", "offen" if (hexj("status").get("window") or {}).get("open") else "zu",
              not (hexj("status").get("window") or {}).get("open"), component="app")
    job["datei"] = path
    return {"wer": round(w, 3), "woerter": n, "antwort_zeichen": len(answer)}


def nachher(app, rep, fall, before):
    if fall.get("code") != "gui":
        return
    v = view(app)
    if v.get("state") == "recording":  # a failed case must not leave a recording running
        app.call("POST", "besprechung/stop", {})
        rep.step("laufende Aufnahme gestoppt")
    since = (before or {}).get("t0") or 0
    for chat in chat_ids():
        info = M.oc("GET", "/api/session/" + urllib.parse.quote(chat, safe=""))
        created = ((info or {}).get("time") or {}).get("created") or 0
        if created / 1000 >= since - 5:
            path = transcript_path(chat)
            M.oc("DELETE", "/api/session/" + urllib.parse.quote(chat, safe=""))
            rep.step("Chat gelöscht: %s" % chat)
            if path and "Besprechungen" in path and not any(os.sep + p + os.sep in path for p in PROTECTED):
                try:
                    os.remove(path)
                    rep.step("Mitschrift gelöscht: %s" % os.path.basename(path))
                    folder = os.path.dirname(path)
                    if not os.listdir(folder):
                        shutil.rmtree(folder, ignore_errors=True)
                except OSError:
                    pass


def abschluss(app, rep, fall, job):
    pass
