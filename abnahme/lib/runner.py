"""The shared part of the acceptance tests (abnahme/): the running Brain-Agent app, a report per case
with timestamps, screenshots, limits and the masking of anything that looks like a key.

Python's standard library only; PyMuPDF and PIL are used by an area where they are installed.
The app's port and token come from its lock file (~/.brain-setup/app.json); the token is never
printed – every line of a report goes through mask().
"""
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import threading
import time
import traceback
import urllib.error
import urllib.request

import modellwahl

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PLATFORM = "mac" if sys.platform == "darwin" else "windows" if os.name == "nt" else "linux"

# Bearer tokens, sk-/key-/tok- keys and long runs of letters and digits (32 and more, both in it:
# not a path, a case id or a word).
SECRET = re.compile(r"(Bearer\s+)\S+|\b(?:sk|key|tok)[-_][A-Za-z0-9_-]{8,}|\b(?=\w*\d)(?=\w*[A-Za-z])[A-Za-z0-9_+=]{32,}")
_secrets = []




def where(error):
    """» (datei.py:zeile)« of the innermost frame in the acceptance's own code: an unexpected error
    names its place in the report (beta 263: an AttributeError without it)."""
    frames = [f for f in traceback.extract_tb(error.__traceback__) if "abnahme" in f.filename.replace("\\", "/")]
    if not frames:
        return ""
    f = frames[-1]
    return " (%s:%d)" % (os.path.basename(f.filename), f.lineno)

def mask(text):
    text = str(text)
    for s in _secrets:
        if s:
            text = text.replace(s, "[…]")
    return SECRET.sub(lambda m: (m.group(1) or "") + "[…]", text)


def keep_secret(value):
    """A value (token, key) that must never appear in a report."""
    if value and value not in _secrets:
        _secrets.append(value)


# ---- the app -----------------------------------------------------------------------------------

class AppMissing(Exception):
    pass


class App:
    """The local API of the Brain-Agent app (the window's own)."""

    def __init__(self):
        self.base = os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup")
        try:
            with open(os.path.join(self.base, "app.json"), encoding="utf-8") as f:
                lock = json.load(f)
        except (OSError, ValueError):
            raise AppMissing("Brain-Agent läuft nicht (keine app.json) – bitte die App starten.")
        self.url, self.token = "http://127.0.0.1:%d/api/" % lock["port"], lock["token"]
        keep_secret(self.token)
        self.events, self.seen, self._listening = {}, threading.Condition(), False
        self.trace = ""  # the correlation id of the running case and step (X-Request-Id)

    def call(self, method, path, body=None, timeout=60):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.url + path, data=data, method=method,
                                     headers=dict({"X-Token": self.token, "Content-Type": "application/json"},
                                                  **({"X-Request-Id": self.trace} if self.trace else {})))
        try:
            with urllib.request.urlopen(req, timeout=timeout) as res:
                return json.loads(res.read().decode("utf-8") or "null")
        except urllib.error.HTTPError as error:
            try:
                message = json.loads(error.read().decode("utf-8")).get("error", "")
            except ValueError:
                message = ""
            error.close()
            raise RuntimeError(message or "HTTP %d" % error.code)
        except urllib.error.URLError:
            raise RuntimeError("Brain-Agent antwortet nicht")

    def listen(self):
        """The app's event stream: each event is kept by its kind until taken."""
        if self._listening:
            return
        self._listening = True

        def run():
            while True:
                try:
                    req = urllib.request.Request(self.url + "events", headers={"X-Token": self.token})
                    with urllib.request.urlopen(req, timeout=120) as res:
                        for raw in res:
                            line = raw.decode("utf-8", "replace").strip()
                            if line.startswith("data: "):
                                ev = json.loads(line[6:])
                                with self.seen:
                                    self.events.setdefault(ev.get("kind", ""), []).append(ev.get("data") or {})
                                    self.seen.notify_all()
                except Exception:
                    time.sleep(1)
        threading.Thread(target=run, daemon=True).start()
        time.sleep(0.5)

    def take_event(self, kind, match, timeout):
        """The first event of this kind for which match(data) holds, within timeout seconds."""
        end = time.time() + timeout
        with self.seen:
            while True:
                for i, data in enumerate(self.events.get(kind, [])):
                    if match(data):
                        return self.events[kind].pop(i)
                left = end - time.time()
                if left <= 0:
                    return None
                self.seen.wait(left)

    def log_lines(self, needle, since):
        """The app's log lines (log.txt) that contain needle or come after since (epoch seconds)."""
        lines = []
        for name in ("log.old.txt", "log.txt"):
            try:
                with open(os.path.join(self.base, name), encoding="utf-8", errors="replace") as f:
                    lines += [l.rstrip("\n") for l in f]
            except OSError:
                continue
        start = time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(since))
        return [l for l in lines if (needle and needle in l) or l[:19] >= start]


# ---- a report per case -------------------------------------------------------------------------

# The steps of every case, in this order (each printed when it begins).
PHASES = ["Vorbereitung", "Fall", "Aufräumen", "Protokoll der App", "Bildschirmfoto", "Ergebnis"]
# Where a case can fail (»Komponente« in the diagnosis).
COMPONENTS = ("app", "script", "router", "PII", "OCR", "model", "timeout")


class Report:
    """The steps of one case with time stamps; report.txt, result.json and diagnose/ in its folder."""

    def __init__(self, area, case, out, sub=""):
        self.area, self.case = area, case
        self.id = case["id"]
        self.dir = os.path.join(out, area, self.id, sub) if sub else os.path.join(out, area, self.id)
        if os.path.isdir(self.dir):
            shutil.rmtree(self.dir, ignore_errors=True)
        os.makedirs(os.path.join(self.dir, "diagnose"), exist_ok=True)
        self.limit = int(os.environ.get("ABNAHME_LIMIT_S") or case.get("limit_s") or 170)
        self.t0, self.lines, self.reasons, self.skipped = time.time(), [], [], ""
        self.since = self.t0  # a GUI case: since its preparation
        self.phases, self.at, self.times, self.app = PHASES, 0, [], None
        self.failure = None  # the first: {step, component, line, trace}
        self.shots = 0
        self.bericht = None  # lib/bericht.py: the case on its way to the router (--bericht)

    def report_to_router(self, anhang=False):
        """With --bericht (ABNAHME_BERICHT=1): announce the case to the router and send its lines
        while it runs; `anhang`: add the files to the case the host's driver reports (GUI case)."""
        import bericht
        if not bericht.enabled():
            return
        self.bericht = bericht.Bericht(self.area, self.id, anhang=anhang).start(self.case.get("title", ""),
                                                                               self.case.get("code") == "gui")
        for line in self.lines:
            self.bericht.line(line)

    def trace(self):
        """The correlation id of this case and step, sent with every call to the app."""
        return "abn-%s-%d" % (self.id, self.at)

    def phase(self, name):
        """The next of the runner's fixed steps: »Schritt 3/6: …« (for reading the output while it runs)."""
        now = time.time()
        if self.times:
            self.times[-1]["s"] = round(now - self.times[-1]["start"], 1)
        self.at = self.phases.index(name) + 1
        self.times.append({"schritt": "%d/%d" % (self.at, len(self.phases)), "name": name, "start": now})
        if self.app:
            self.app.trace = self.trace()
        self.step("Schritt %d/%d: %s · %s" % (self.at, len(self.phases), name, self.trace()))

    def _out(self, line):
        line = mask(line)
        self.lines.append(line)
        if self.bericht:
            self.bericht.line(line)
        print(line, flush=True)

    def step(self, text):
        self._out("%s  +%6.1f s  %s" % (time.strftime("%H:%M:%S"), time.time() - self.t0, text))

    def block(self, title, text):
        self.step(title + ":")
        for line in (text or "").splitlines() or ["(leer)"]:
            self._out("        | " + line)

    def _first(self, component, line):
        if self.failure is None:
            self.failure = {"schritt": "%d/%d %s" % (self.at, len(self.phases), self.phases[self.at - 1] if self.at else "Start"),
                            "komponente": component if component in COMPONENTS else "app",
                            "fehler": mask((line or "").strip().splitlines()[0] if (line or "").strip() else "?"),
                            "korrelation": self.trace()}

    def check(self, name, expected, actual, ok, component="model"):
        self.step("Prüfung %-30s erwartet: %-28s ist: %-28s %s" % (name, expected, actual, "ok" if ok else "FEHLER"))
        if not ok:
            self.reasons.append("%s (erwartet %s, ist %s)" % (name, expected, actual))
            self._first(component, "%s: erwartet %s, ist %s" % (name, expected, actual))
        return ok

    def fail(self, reason, component="app", line=None):
        self.step("FEHLER: " + reason)
        self.reasons.append(reason)
        self._first(component, line or reason)

    def skip(self, reason):
        self.step("übersprungen: " + reason)
        self.skipped = reason

    def left(self):
        return self.limit - (time.time() - self.t0)

    def file(self, name):
        return os.path.join(self.dir, name)

    def diag(self, name):
        return os.path.join(self.dir, "diagnose", name)

    def write(self, name, content):
        """A file of the diagnosis (masked)."""
        text = content if isinstance(content, str) else json.dumps(content, ensure_ascii=False, indent=2, default=str)
        with open(self.diag(name), "w", encoding="utf-8") as f:
            f.write(mask(text) + ("" if text.endswith("\n") else "\n"))

    def shot(self, name):
        """A screenshot for the diagnosis (start, a long wait, the end); quietly none where not possible."""
        self.shots += 1
        path = self.diag("%02d-%s.png" % (self.shots, name))
        if screenshot(path):
            self.step("Bildschirmfoto: %s" % path)
            return path
        return None

    def summary(self, ok):
        lines = ["Fall %s/%s – %s" % (self.area, self.id, self.case.get("title", "")),
                 "Ergebnis: %s" % ("ok" if ok else "FEHLER"),
                 "Plattform: %s · Dauer %.1f s · Zeitlimit %d s · Beginn %s" % (
                     PLATFORM, time.time() - self.t0, self.limit, time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(self.t0)))]
        if self.failure:
            f = self.failure
            lines += ["Fehlgeschlagen in Schritt: %s" % f["schritt"], "Komponente: %s" % f["komponente"],
                      "Erste Fehlerzeile: %s" % f["fehler"], "Korrelations-ID: %s" % f["korrelation"]]
            lines += ["Weitere Gründe: " + "; ".join(self.reasons[1:])] if len(self.reasons) > 1 else []
        lines.append("Schritte: " + " · ".join("%s %s %.1f s" % (t["schritt"], t["name"], t.get("s", 0)) for t in self.times))
        lines.append("Dateien: " + ", ".join(sorted(os.listdir(os.path.join(self.dir, "diagnose")))))
        return "\n".join(lines)

    def finish(self):
        self.phase("Ergebnis")
        self.times[-1]["s"] = 0.0
        ok = not self.reasons
        if not ok and self.failure:
            f = self.failure
            self.block("Diagnose", "Schritt %s · Komponente %s\nErste Fehlerzeile: %s\nKorrelations-ID: %s (in den Zeilen von App, Router und PII-Dienst)" % (
                f["schritt"], f["komponente"], f["fehler"], f["korrelation"]))
        self.write("schritte.json", [{k: v for k, v in t.items() if k != "start"} for t in self.times])
        self.write("zusammenfassung.txt", self.summary(ok))
        known = known_problem(self.case)
        if self.skipped and ok:
            result = "ERGEBNIS: ok – übersprungen: " + self.skipped
        elif not ok and known:
            result = "ERGEBNIS: bekannt – %s – %s" % (known, "; ".join(self.reasons))
        else:
            result = "ERGEBNIS: " + ("ok" if ok else "FEHLER – " + "; ".join(self.reasons))
        # the result line is the last line of the output: report.txt, result.json and the router
        # first, a note that the router got nothing before it
        result = mask(result)
        self.lines.append(result)
        seconds = round(time.time() - self.t0, 1)
        with open(self.file("report.txt"), "w", encoding="utf-8") as f:
            f.write(mask("Fall %s/%s – %s\n\n" % (self.area, self.id, self.case.get("title", ""))) + "\n".join(self.lines) + "\n")
        with open(self.file("result.json"), "w", encoding="utf-8") as f:
            json.dump({"area": self.area, "id": self.id, "title": self.case.get("title", ""), "platform": PLATFORM,
                       "ok": ok, "known": bool(known and not ok), "skipped": self.skipped, "reasons": [mask(r) for r in self.reasons],
                       "failure": self.failure, "component": (self.failure or {}).get("komponente", ""),
                       "first_error": (self.failure or {}).get("fehler", ""), "trace": "abn-%s" % self.id,
                       "seconds": seconds, "started": time.strftime("%Y-%m-%dT%H:%M:%S", time.localtime(self.t0)),
                       "files": sorted(os.listdir(self.dir))}, f, ensure_ascii=False, indent=2)
        if self.bericht:
            self._send(ok, known, seconds, result)
        print(result, flush=True)
        return 0 if ok or known else 1

    def _send(self, ok, known, seconds, result):
        """The end of the case to the router; never changes the case's result."""
        import bericht
        try:
            self.bericht.line(result)
            problem = self.bericht.finish({
                "status": bericht.status_of(ok, known, self.skipped), "seconds": seconds,
                # why the case did not apply here (router >= 0.1.298 shows it with »übersprungen«)
                "reason": mask(self.skipped) if self.skipped and ok else "",
                "reasons": [mask(r) for r in self.reasons], "component": (self.failure or {}).get("komponente", ""),
                "first_error": (self.failure or {}).get("fehler", ""), "metrics": bericht.metrics_of(self.dir),
                "title": self.case.get("title", "")}, self.dir, "gast/" if self.bericht.anhang else "")
        except Exception as error:  # the report must never fail the case
            problem = "%s: %s" % (type(error).__name__, error)
        if problem:
            print(mask("Bericht an den Router: nicht vollständig gesendet – %s" % problem), flush=True)


def known_problem(case):
    """The known problem of a case on this platform (»bekannt« in faelle.json: »mac«, »windows«,
    »alle«): its failure is reported as »bekannt« and does not hold up the release."""
    known = case.get("bekannt") or {}
    return known.get(PLATFORM) or known.get("alle") or ""


OFFICE = ("WINWORD.EXE", "EXCEL.EXE", "POWERPNT.EXE")


def close_office(run=subprocess.run):
    """Windows test VM only: ends Word, Excel and PowerPoint. A case that opens its result (»Öffnen«)
    leaves the program holding the file, and the next clean-up could not delete it (beta 241,
    win-test: WinError 32 on »Darlehensvertrag (Englisch).docx«). Returns the programs ended."""
    if PLATFORM != "windows":
        return []
    ended = []
    for name in OFFICE:
        try:
            r = run(["taskkill", "/F", "/IM", name], capture_output=True, timeout=30)
        except (OSError, subprocess.SubprocessError):
            continue
        if r.returncode == 0:
            ended.append(name)
    if ended:
        time.sleep(2)  # the handles go a moment after the process
    return ended


def screenshot(path):
    """The whole screen as PNG; False where that is not possible (then quietly nothing) and in
    the self-tests (ABNAHME_OHNE_BILD=1: not the developer's screen)."""
    if os.environ.get("ABNAHME_OHNE_BILD"):
        return False
    try:
        if sys.platform == "darwin":
            subprocess.run(["screencapture", "-x", path], timeout=30, capture_output=True)
        elif os.name == "nt":
            ps = ("Add-Type -AssemblyName System.Windows.Forms,System.Drawing;"
                  "$b=[System.Windows.Forms.SystemInformation]::VirtualScreen;"
                  "$i=New-Object System.Drawing.Bitmap $b.Width,$b.Height;"
                  "$g=[System.Drawing.Graphics]::FromImage($i);$g.CopyFromScreen($b.Left,$b.Top,0,0,$i.Size);"
                  "$i.Save('%s')" % path.replace("'", "''"))
            subprocess.run(["powershell", "-NoProfile", "-Command", ps], timeout=60, capture_output=True)
        else:
            return False
    except (OSError, subprocess.SubprocessError):
        return False
    return os.path.exists(path) and os.path.getsize(path) > 1000


# ---- what the device is ------------------------------------------------------------------------

def _json(path):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


def _run(argv, timeout=15):
    try:
        res = subprocess.run(argv, capture_output=True, text=True, timeout=timeout)
        return (res.stdout or res.stderr).strip()
    except (OSError, subprocess.SubprocessError):
        return ""


def config_dir():
    # ~/.config/opencode on Windows too: brain-setup keeps opencode.json, the keys and the skills
    # there (only python-env lies under %APPDATA%\opencode)
    base = os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config")
    return os.path.join(base, "opencode")


def versions(base, libs=()):
    """brain-setup, its channel and state, the plugins, the skills, opencode, Python and libraries –
    only names and numbers (no key, no device id)."""
    agent, state, sett = _json(os.path.join(base, "agent.json")), _json(os.path.join(base, "state.json")), _json(os.path.join(base, "settings.json"))
    out = {"brain-setup": agent.get("version", ""), "dienst": {k: agent.get(k) for k in ("state", "serial", "text") if agent.get(k)},
           "kanal": sett.get("channel", "stable"), "stand": state.get("serial"), "letzter_lauf": state.get("lastResult", ""),
           "fehlgeschlagener_stand": state.get("failedSerial")}
    plugins = os.path.join(base, "plugins")
    out["plugins"] = sorted(os.listdir(plugins)) if os.path.isdir(plugins) else []
    skills, found = os.path.join(config_dir(), "skills"), {}
    if os.path.isdir(skills):
        for name in sorted(os.listdir(skills)):
            for marker in os.listdir(os.path.join(skills, name)) if os.path.isdir(os.path.join(skills, name)) else []:
                if marker.startswith(".") and marker.endswith("-version"):
                    try:
                        with open(os.path.join(skills, name, marker), encoding="utf-8") as f:
                            found[name] = f.read().strip()
                    except OSError:
                        pass
    out["skills"] = found
    exe = shutil.which("opencode")
    out["opencode"] = _run([exe, "--version"]) if exe else ""
    out["python"] = sys.version.split()[0] + " " + sys.executable
    try:
        from importlib import metadata
        out["bibliotheken"] = {}
        for lib in libs:
            try:
                out["bibliotheken"][lib] = metadata.version(lib)
            except metadata.PackageNotFoundError:
                out["bibliotheken"][lib] = "fehlt"
    except ImportError:
        pass
    return out


def system():
    """Operating system and build, free memory and disk."""
    import platform
    out = {"system": platform.platform(), "maschine": platform.machine(), "python": platform.python_version()}
    if sys.platform == "darwin":
        out["macos"] = _run(["sw_vers"]).replace("\n", " · ")
        try:
            page = int(_run(["sysctl", "-n", "hw.pagesize"]) or 4096)
            stat = _run(["vm_stat"])
            free = sum(int(m) for m in re.findall(r"Pages (?:free|inactive|speculative):\s+(\d+)", stat))
            out["ram_frei_mb"] = free * page // (1 << 20)
            out["ram_gesamt_mb"] = int(_run(["sysctl", "-n", "hw.memsize"]) or 0) // (1 << 20)
        except ValueError:
            pass
    elif os.name == "nt":
        import ctypes

        class Mem(ctypes.Structure):
            _fields_ = [("len", ctypes.c_ulong), ("load", ctypes.c_ulong), ("total", ctypes.c_ulonglong), ("avail", ctypes.c_ulonglong),
                        ("pt", ctypes.c_ulonglong), ("pa", ctypes.c_ulonglong), ("vt", ctypes.c_ulonglong), ("va", ctypes.c_ulonglong), ("ve", ctypes.c_ulonglong)]
        m = Mem()
        m.len = ctypes.sizeof(Mem)
        if ctypes.windll.kernel32.GlobalMemoryStatusEx(ctypes.byref(m)):
            out["ram_frei_mb"], out["ram_gesamt_mb"] = m.avail // (1 << 20), m.total // (1 << 20)
        out["windows"] = platform.version()
    try:
        disk = shutil.disk_usage(os.path.expanduser("~"))
        out["platte_frei_gb"], out["platte_gesamt_gb"] = round(disk.free / (1 << 30), 1), round(disk.total / (1 << 30), 1)
    except OSError:
        pass
    return out


# ---- areas and cases ---------------------------------------------------------------------------

def areas():
    with open(os.path.join(ROOT, "bereiche.json"), encoding="utf-8") as f:
        return json.load(f)


def load_area(name):
    """The cases of an area (faelle.json, in run order) and its code (faelle.py)."""
    if not re.fullmatch(r"[a-z0-9-]+", name or "") or name not in areas()["bereiche"]:
        raise KeyError("Unbekannter Bereich „%s“ – die Bereiche stehen in abnahme/bereiche.json." % name)
    folder = os.path.join(ROOT, name)
    with open(os.path.join(folder, "faelle.json"), encoding="utf-8") as f:
        cases = json.load(f)["faelle"]
    spec = importlib.util.spec_from_file_location("abnahme_" + name.replace("-", "_"), os.path.join(folder, "faelle.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return cases, module


def short_cases(name, cases):
    """The cases of the short acceptance before a release (bereiche.json »kurz«), in run order."""
    wanted = areas()["bereiche"][name].get("kurz") or []
    if not wanted:
        raise KeyError("Bereich „%s“ hat keine kurze Abnahme (»kurz« in abnahme/bereiche.json)." % name)
    return [c for c in cases if c["id"] in wanted]


def for_here(case):
    return case.get("platforms", "both") in ("both", PLATFORM)


def collect(app, rep, module, case, found):
    """The diagnosis every case leaves, failed or not (diagnose/)."""
    base = app.base if app else (os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup"))
    try:
        rep.write("versionen.json", versions(base, getattr(module, "LIBS", ())))
    except Exception as error:
        rep.write("versionen.json", {"fehler": str(error)})
    try:
        rep.write("system.json", system())
    except Exception as error:
        rep.write("system.json", {"fehler": str(error)})
    if app:
        lines = app.log_lines("abn-%s-" % rep.id, rep.since - 2)
        rep.write("app-log.txt", "\n".join(lines) or "(keine Zeilen)")
        try:
            for name, content in (getattr(module, "diagnose", lambda *a: {})(app, rep, case, found) or {}).items():
                rep.write(name, content)
        except Exception as error:
            rep.write("bereich-fehler.txt", "%s: %s" % (type(error).__name__, error))


def pii_types(rep, case):
    """The PII service's type states for a case that goes through it (lib/pii_arten.py): noted in
    the log; a skip reason when the case needs a type that is switched off (`pii_arten`)."""
    if not case.get("pii_arten") and "pii" not in case.get("requires", []):
        return None
    import pii_arten
    return pii_arten.of(rep).skip_reason(case.get("pii_arten"))


def no_default_project(app, rep, area):
    """»Neuer Chat« starts in the project of the test user's team since Beta 284; every area but
    »projekte« expects a chat with its own folder and general settings."""
    if area == "projekte":
        return
    try:
        if (app.call("GET", "chats") or {}).get("standard"):
            app.call("POST", "projekte/standard", {"id": ""})
            rep.step("Standardprojekt des Testnutzers ausgeschaltet")
    except Exception as error:
        rep.step("Standardprojekt nicht geprüft: %s" % error)


def run_case(area, case, module, out, without=()):
    """Exactly one case: the area's set-up, the case, its clean-up, a screenshot, the result."""
    written, case = case, modellwahl.jetzt(case)
    rep = Report(area, case, out)
    if case.get("code") != "gui":  # a GUI case is reported by the host's driver (abnahme-gui)
        rep.report_to_router()
    rep.step("Fall %s/%s – %s" % (area, case["id"], case.get("title", "")))
    if case.get("expected"):
        rep.step("Erwartet: " + case["expected"])
    if not for_here(case):
        rep.skip("nur für %s" % case.get("platforms"))
        return rep.finish()
    if case.get("code") == "gui":
        rep.fail("GUI-Fall: er bedient das Fenster und läuft mit abnahme-gui vom Host (abnahme/README.md)", "app")
        return rep.finish()
    missing = [r for r in case.get("requires", []) if r in without]
    if missing:
        rep.skip("braucht %s" % ", ".join(missing))
        return rep.finish()
    modellwahl.melde(rep, case, written)
    if modellwahl.gesperrt(case):
        rep.fail(modellwahl.gesperrt(case), "model")
        return rep.finish()
    off = pii_types(rep, case)
    if off:
        rep.skip(off)
        return rep.finish()
    app = None
    try:
        app = App()
    except AppMissing as error:
        rep.fail(str(error), "app")
        collect(None, rep, module, case, None)
        return rep.finish()
    rep.app = app
    fn = getattr(module, case["code"], None)
    if fn is None:
        rep.fail("kein Code „%s“ in %s/faelle.py" % (case["code"], area), "app")
        return rep.finish()
    state, found = None, None
    try:
        rep.phase("Vorbereitung")
        rep.shot("start")
        no_default_project(app, rep, area)
        state = getattr(module, "vorher", lambda *a: None)(app, rep, case)
        rep.phase("Fall")
        found = fn(app, rep, case)
    except Exception as error:  # the report has to be written in any case
        rep.fail("%s: %s%s" % (type(error).__name__, error, where(error)), "app")
    finally:
        rep.phase("Aufräumen")
        try:
            getattr(module, "nachher", lambda *a: None)(app, rep, case, state)
        except Exception as error:
            rep.step("Aufräumen unvollständig: %s" % error)
    rep.phase("Protokoll der App")
    try:
        getattr(module, "abschluss", lambda *a: None)(app, rep, case, found)
    except Exception as error:
        rep.step("Abschluss unvollständig: %s" % error)
    collect(app, rep, module, case, found)
    rep.phase("Bildschirmfoto")
    if not case.get("screenshot", True):
        rep.step("im Fall selbst")
    elif screenshot(rep.file("screenshot.png")):
        rep.step("Bildschirmfoto: %s" % rep.file("screenshot.png"))
    else:
        rep.step("nicht möglich – übersprungen")
    return rep.finish()


def summary_of(out, area, case_id):
    """The summary of a case that ran (diagnose/zusammenfassung.txt), for a short query."""
    folder = os.path.join(out, area, case_id)
    path = os.path.join(folder, "diagnose", "zusammenfassung.txt")
    try:
        with open(path, encoding="utf-8") as f:
            text = f.read().rstrip()
    except OSError:
        return None
    last = ""
    try:
        with open(os.path.join(folder, "report.txt"), encoding="utf-8") as f:
            last = [l for l in f.read().splitlines() if l.startswith("ERGEBNIS:")][-1]
    except (OSError, IndexError):
        pass
    return text + "\nOrdner: " + folder + ("\n" + last if last else "")


# ---- GUI cases: the guest's part (abnahme-gui drives the window from the host) ------------------
# The host's driver (abnahme/gui) calls in the guest: --vorbereite (settings, PII decisions, the
# files in the shared folder, which jobs exist), then operates the window, then --pruefe (the job
# the window started, checked like the API cases, the clean-up and the diagnosis).

GUEST_FOLDER = {"mac": "/Users/Shared/abn", "windows": "C:\\Users\\Public\\abn"}


def guest_folder():
    return os.environ.get("ABNAHME_GAST_ORDNER") or GUEST_FOLDER.get(PLATFORM, os.path.join(os.path.expanduser("~"), "abn"))


def _state_file(out, area, case_id):
    return os.path.join(out, area, case_id, "gast-vorher.json")


def prepare_gui(area, case, module, out):
    written, case = case, modellwahl.jetzt(case)
    rep = Report(area, case, out, sub="vorbereitung")
    # the host's driver reads the beta serial from this line (the run it reports the case to)
    import bericht
    rep.step("Stand: %s %s" % bericht.stand())
    modellwahl.melde(rep, case, written)
    if modellwahl.gesperrt(case):
        rep.fail(modellwahl.gesperrt(case), "model")
        return rep.finish()
    off = pii_types(rep, case)
    if off:   # the host's driver reads »übersprungen« and does nothing in the window
        rep.skip(off)
        return rep.finish()
    try:
        app = App()
    except AppMissing as error:
        rep.fail(str(error), "app")
        return rep.finish()
    rep.app = app
    rep.phase("Vorbereitung")
    try:
        no_default_project(app, rep, area)
        before = getattr(module, "vorher", lambda *a: None)(app, rep, case)
        folder = guest_folder()
        os.makedirs(folder, exist_ok=True)
        for name in getattr(module, "GUI_FILES", lambda f: [])(case):
            shutil.copyfile(os.path.join(module.DOCS, name), os.path.join(folder, name))
            rep.step("Datei bereit: %s" % os.path.join(folder, name))
        known = getattr(module, "gui_vorher", lambda *a: [])(app, rep, case)
        with open(_state_file(out, area, case["id"]), "w", encoding="utf-8") as f:
            json.dump({"settings": before, "jobs": known, "t0": time.time(), "modell": modellwahl.modell_von(case)}, f)
    except Exception as error:
        rep.fail("%s: %s%s" % (type(error).__name__, error, where(error)), "app")
    return rep.finish()


def _as_prepared(area, case, out):
    """The case with the model --vorbereite chose for it (lib/modellwahl.py)."""
    if modellwahl.vergleich():
        return modellwahl.umstellen(case, modellwahl.vergleich())
    return modellwahl.mit(case, _json(_state_file(out, area, case["id"])).get("modell"))


def check_gui(area, case, module, out):
    case = _as_prepared(area, case, out)
    rep = Report(area, case, out, sub="pruefung")
    rep.report_to_router(anhang=True)  # with --bericht: the files under gast/ of the host's case
    try:
        app = App()
    except AppMissing as error:
        rep.fail(str(error), "app")
        return rep.finish()
    rep.app = app
    prev = _json(_state_file(out, area, case["id"]))
    if not prev:
        rep.fail("keine Vorbereitung (--vorbereite) für diesen Fall in %s" % out, "app")
        return rep.finish()
    rep.since = prev.get("t0") or rep.t0
    pii_types(rep, case)
    job = None
    try:
        rep.phase("Vorbereitung")
        rep.phase("Fall")
        job = getattr(module, "gui_job", lambda *a: None)(app, rep, case, prev)
        check = getattr(module, case.get("pruefe") or "", None)
        if check is None:
            rep.fail("keine Prüfung „%s“ in %s/faelle.py" % (case.get("pruefe"), area), "app")
        else:
            check(app, rep, case, job)
            modellwahl.pruefe_antworten(module, rep, case, job)
    except Exception as error:
        rep.fail("%s: %s%s" % (type(error).__name__, error, where(error)), "app")
    finally:
        modellwahl.sichere(module, app, rep, case, prev)  # only with --vergleich
        rep.phase("Aufräumen")
        try:
            getattr(module, "nachher", lambda *a: None)(app, rep, case, prev.get("settings"))
        except Exception as error:
            rep.step("Aufräumen unvollständig: %s" % error)
    rep.phase("Protokoll der App")
    try:
        getattr(module, "abschluss", lambda *a: None)(app, rep, dict(case, screenshot=False), job)
    except Exception as error:
        rep.step("Abschluss unvollständig: %s" % error)
    collect(app, rep, module, case, job)
    rep.phase("Bildschirmfoto")
    rep.step("macht der Treiber auf dem Host")
    return rep.finish()


def wait_gui(area, case, module, out, n):
    """A step of the host's driver (warte_antwort): waits in the guest until the answer of turn n of
    what the window started is done (the window cannot tell when a model has finished its tools)."""
    case = _as_prepared(area, case, out)
    rep = Report(area, case, out, sub="warten-%d" % n)
    try:
        app = App()
    except AppMissing as error:
        rep.fail(str(error), "app")
        return rep.finish()
    rep.app = app
    prev = _json(_state_file(out, area, case["id"]))
    if not prev:
        rep.fail("keine Vorbereitung (--vorbereite) für diesen Fall in %s" % out, "app")
        return rep.finish()
    rep.phase("Fall")
    try:
        getattr(module, "gui_warte")(app, rep, case, prev, n)
    except Exception as error:
        rep.fail("%s: %s%s" % (type(error).__name__, error, where(error)), "app")
    return rep.finish()


WINDOW_TITLES = ("Brain-Agent", "Brain Agent")


def _front_windows():
    """Windows: Brain Agent's window in front of every other (beta 117, gui-skill-seite: the window
    of Outlook, which the preparation of mail-kalender starts over COM, lay above it). The app's own
    SetForegroundWindow is refused while another program has the focus; this process runs in the
    desktop session (osmates vm exec --desktop) and joins the input of the window in front, so it may.
    True when Brain Agent is in front afterwards."""
    import ctypes
    from ctypes import wintypes
    user32, kernel32 = ctypes.windll.user32, ctypes.windll.kernel32
    found = []

    @ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
    def each(hwnd, _):
        if user32.IsWindowVisible(hwnd):
            buf = ctypes.create_unicode_buffer(256)
            user32.GetWindowTextW(hwnd, buf, 256)
            if any(t in buf.value for t in WINDOW_TITLES):
                found.append(hwnd)
        return True

    user32.EnumWindows(each, 0)
    if not found:
        return False
    hwnd = found[0]
    if user32.IsIconic(hwnd):
        user32.ShowWindow(hwnd, 9)  # SW_RESTORE
    for attempt in range(2):
        front = user32.GetForegroundWindow()
        if front == hwnd:
            return True
        theirs = user32.GetWindowThreadProcessId(front, None) if front else 0
        mine = kernel32.GetCurrentThreadId()
        joined = bool(theirs) and theirs != mine and user32.AttachThreadInput(mine, theirs, True)
        if attempt:
            # the second way: a key of this process (Alt) counts as the user's last input
            user32.keybd_event(0x12, 0, 0, 0)
            user32.keybd_event(0x12, 0, 2, 0)
        user32.BringWindowToTop(hwnd)
        user32.SetForegroundWindow(hwnd)
        if joined:
            user32.AttachThreadInput(mine, theirs, False)
        time.sleep(0.3)
    return user32.GetForegroundWindow() == hwnd


def show_window(page=True):
    """The window in front (Windows: checked); page=True also opens the page »Übersetzungen«
    (step »fenster«), page=False keeps the page (step »vorn«)."""
    App().call("POST", "uebersetzungen/zeigen" if page else "show", {})
    if PLATFORM == "windows":
        time.sleep(0.5)
        try:
            front = _front_windows()
        except Exception as error:  # noqa: BLE001 – the steps after it say whether the window is there
            front = "nicht prüfbar (%s)" % error
        print("Brain Agent vorn: %s" % ({True: "ja", False: "nein"}.get(front, front)))
    print("ERGEBNIS: ok")
    return 0
