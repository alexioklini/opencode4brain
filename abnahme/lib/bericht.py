"""Sending a case to the router while it runs (page »Tests« of the router's admin GUI): opt-in with
`abnahme.py --bericht` or ABNAHME_BERICHT=1.

The router address and the two keys come from the files the device already has (the folder in
ABNAHME_BERICHT_ORDNER, else ~/.config/opencode): llmrouter.url, llmrouter.key (API key) and
nutzer.key (the test user's key; the router accepts it only for a user an admin allowed to report
tests). Both keys go to runner.keep_secret at once, so no report line can show them; neither is
ever printed or written.

Best effort: every call has a short timeout and runs in a background thread while the case runs;
only the end waits a little (the lines still queued, the result, the case's files within
FILES_BUDGET_S seconds). Whatever goes wrong, the case's own result stays as it is, and finish()
returns one short reason the runner prints as a single line.

Python's standard library only (the guest runs abnahme/ with the area's Python).
"""
import json
import os
import queue
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

import modellwahl
import runner

TIMEOUT_S = 5            # one call to the router
LINES_EVERY_S = 2        # lines go out in batches
FILES_BUDGET_S = 90      # all files of a case together
MAX_FILE = 15 * 1024 * 1024
VMS = {"mac": "mac-test", "windows": "win-test"}


def enabled():
    return os.environ.get("ABNAHME_BERICHT", "") not in ("", "0")


def _read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read().strip()
    except OSError:
        return ""


def credentials(folder=None):
    """(url, api key, user key) from the device's files; empty strings where one is missing."""
    folder = folder or os.environ.get("ABNAHME_BERICHT_ORDNER") or runner.config_dir()
    url = _read(os.path.join(folder, "llmrouter.url")).rstrip("/")
    key, user = _read(os.path.join(folder, "llmrouter.key")), _read(os.path.join(folder, "nutzer.key"))
    runner.keep_secret(key)
    runner.keep_secret(user)
    if url.endswith("/v1"):
        url = url[:-3]
    return url, key, user


def vm_name():
    return os.environ.get("ABNAHME_VM") or VMS.get(runner.PLATFORM, runner.PLATFORM)


def suite(area):
    """The suite a case reports to: the area, or »<area>-kurz« in the short acceptance (ABNAHME_KURZ);
    the comparison of models has suites of its own, no acceptance counts them."""
    if modellwahl.vergleich():
        return "modellvergleich-" + modellwahl.vergleich()
    return area + "-kurz" if os.environ.get("ABNAHME_KURZ") and not area.endswith("-kurz") else area


def planned_here(area):
    """How many cases the suite has on this platform: the router shows the run's total from its first
    case on (»2/3«, then »8/18« when it only counted what had reported)."""
    if modellwahl.vergleich():
        return len(modellwahl.vergleichsfaelle())
    name = area[:-len("-kurz")] if area.endswith("-kurz") else area
    try:
        cases, _ = runner.load_area(name)
        if name != area:
            cases = runner.short_cases(name, cases)
    except (KeyError, OSError, ValueError):
        return 0
    return sum(1 for c in cases if runner.for_here(c))


def stand(base=None):
    """(channel, serial) of brain-setup on this device: the beta serial a run belongs to."""
    base = base or os.environ.get("BRAIN_SETUP_HOME") or os.path.join(os.path.expanduser("~"), ".brain-setup")
    state, sett = runner._json(os.path.join(base, "state.json")), runner._json(os.path.join(base, "settings.json"))
    serial = state.get("serial")
    return sett.get("channel", "stable"), "" if serial is None else str(serial)


class Unsent(Exception):
    pass


class Bericht:
    """One case on its way to the router. `anhang`: the guest's part of a GUI case – it adds its
    files to the case the host's driver reports (gast/…), sends no lines and no result."""

    def __init__(self, area, case, anhang=False, url=None, key=None, user=None, vm=None, versions=None):
        if url is None:
            url, key, user = credentials()
        self.url, self._key, self._user = url, key, user
        self.area, self.case, self.anhang = suite(area), modellwahl.fallname(case), anhang
        self.vm = vm or vm_name()
        self.versions = versions
        self.case_row = None
        self.problem = ""
        self.lines = queue.Queue()
        self.started = threading.Event()
        self.stop = threading.Event()
        self.sender = None

    # -- calls -----------------------------------------------------------------------------------
    def _call(self, method, path, body=None, data=None, timeout=TIMEOUT_S):
        if not (self.url and self._key and self._user):
            raise Unsent("Router oder Schlüssel nicht eingerichtet (llmrouter.url, llmrouter.key, nutzer.key)")
        headers = {"Authorization": "Bearer " + self._key, "x-user-token": self._user,
                   "User-Agent": "abnahme-bericht"}
        if body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            headers["Content-Type"] = "application/json"
        elif data is not None:
            headers["Content-Type"] = "application/octet-stream"
        req = urllib.request.Request(self.url + path, data=data, method=method, headers=headers)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as res:
                return json.loads(res.read().decode("utf-8") or "null")
        except urllib.error.HTTPError as error:
            try:
                message = (json.loads(error.read().decode("utf-8")).get("error") or {}).get("message", "")
            except (ValueError, AttributeError):
                message = ""
            error.close()
            raise Unsent("Router antwortet %d%s" % (error.code, " – " + message if message else ""))
        except (urllib.error.URLError, OSError, ValueError) as error:
            raise Unsent("Router nicht erreichbar (%s)" % getattr(error, "reason", error))

    def _note(self, problem):
        if not self.problem:
            self.problem = runner.mask(str(problem))

    # -- the case --------------------------------------------------------------------------------
    def start(self, title="", gui=False):
        """In the background: announce the case as running (or find the host's), then send lines."""
        def run():
            try:
                if self.anhang:
                    found = self._call("POST", "/v1/tests/cases/running",
                                       {"area": self.area, "case": self.case, "vm": self.vm})
                else:
                    channel, serial = stand()
                    found = self._call("POST", "/v1/tests/cases", {
                        "area": self.area, "case": self.case, "vm": self.vm, "platform": runner.PLATFORM,
                        "serial": serial, "channel": channel, "title": title, "gui": gui,
                        "versions": self.versions or {}, "planned": planned_here(self.area)})
                self.case_row = found["case"]
            except (Unsent, KeyError, TypeError) as error:
                self._note(error)
            finally:
                self.started.set()
            if self.case_row is None or self.anhang:
                return
            while not self.stop.is_set():
                self.stop.wait(LINES_EVERY_S)
                self._flush()
        self.sender = threading.Thread(target=run, daemon=True)
        self.sender.start()
        return self

    def line(self, text):
        if not self.anhang:
            self.lines.put(text)

    def _flush(self):
        batch = []
        while True:
            try:
                batch.append(self.lines.get_nowait())
            except queue.Empty:
                break
        for i in range(0, len(batch), 500):
            try:
                self._call("POST", "/v1/tests/cases/%d/lines" % self.case_row, {"lines": batch[i:i + 500]})
            except Unsent as error:
                self._note(error)
                return

    def finish(self, result, folder, prefix=""):
        """The result and the files of `folder`; returns "" when everything went out, else why not."""
        self.started.wait(TIMEOUT_S + 1)
        self.stop.set()
        if self.sender is not None:
            self.sender.join(TIMEOUT_S * 2)
        if self.case_row is None:
            return self.problem or "Fall nicht angemeldet"
        if not self.anhang:
            self._flush()
            try:
                self._call("POST", "/v1/tests/cases/%d/result" % self.case_row, result)
            except Unsent as error:
                self._note(error)
                return self.problem
        skipped = self.send_files(folder, prefix)
        if skipped:
            self._note("nicht gesendet: " + ", ".join(skipped))
        return self.problem

    def send_files(self, folder, prefix=""):
        """Every file under `folder` (oldest first), each at most MAX_FILE; returns what stayed back."""
        end = time.time() + FILES_BUDGET_S
        left = []
        files = files_of(folder)
        for i, (path, name) in enumerate(files):
            if time.time() > end:
                left += [n for _, n in files[i:]]
                self._note("Zeit für die Dateien abgelaufen")
                break
            try:
                size = os.path.getsize(path)
                if size > MAX_FILE:
                    left.append("%s (%d MB)" % (name, size // (1024 * 1024)))
                    continue
                with open(path, "rb") as f:
                    data = f.read()
            except OSError:
                left.append(name)
                continue
            try:
                self._call("PUT", "/v1/tests/cases/%d/files?name=%s" % (self.case_row, urllib.parse.quote(prefix + name)),
                           data=data, timeout=max(TIMEOUT_S, 30))
            except Unsent as error:
                # a router that fails once is not asked for every further file
                left += [n for _, n in files[i:]]
                self._note(error)
                break
        return left


def files_of(folder):
    """(path, name relative to folder with /) of every file, without hidden ones."""
    found = []
    for base, dirs, files in os.walk(folder):
        dirs[:] = sorted(d for d in dirs if not d.startswith("."))
        for name in sorted(files):
            if name.startswith(".") or name == "gast-vorher.json":
                continue
            path = os.path.join(base, name)
            found.append((path, os.path.relpath(path, folder).replace(os.sep, "/")))
    return found


def status_of(ok, known, skipped):
    if skipped and ok:
        return "skipped"
    if ok:
        return "ok"
    return "known" if known else "failed"


def metrics_of(folder):
    """What an area measured besides ok/FEHLER (skills-wissen: diagnose/kennzahlen.json)."""
    data = runner._json(os.path.join(folder, "diagnose", "kennzahlen.json"))
    return data if isinstance(data, dict) else {}
