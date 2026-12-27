"""Clean-up of a test VM before a run of the acceptance tests (python abnahme.py --aufraeumen).

Each VM works as its own router test user (mac-test = abnahme-mac, win-test = abnahme-win). Before
a run everything of that user goes: chats, translations (jobs and the result files the tests made),
own agents and executions, KI-Applikationen, Wissen, automations, open hand-ins at the router, and
the user's PII data (open reviews, chats with their findings and replacements, remembered
decisions, column rules). Then every kind is listed again; whatever of the user is left is a
FEHLER with a list.

Hard guard first: the PII service's GET /v1/me with the device's user key (nutzer.key) names the
user; only abnahme-mac on macOS and abnahme-win on Windows pass (exit code 3 otherwise, nothing is
deleted). The router's /v1/agents/me, where the router knows it, has to name the same user.
What is not this user's (given by the IT, shared by colleagues, of teams or for all) stays and is
listed. No key, token or password is ever printed (runner.mask).

The ways (as the app itself does it):
  Übersetzungen     app  GET uebersetzungen · POST uebersetzungen/cancel, uebersetzungen/delete
  Wissen            app  GET wissen · POST wissen/remove (managed = central: stays); the lists of the
                    area »wissen« written back (llm-wiki.abnahme-vorher.json, lib/wissen_listen.py)
  Agenten, KI-Apps  app  GET local · POST local/delete, exec/delete
  Automationen      app  GET automations · POST automations/delete (managed = IT: stays)
  Einreichungen     app  POST router GET /submissions/mine, POST /submissions/<id>/withdraw
  Chats             opencode service (service.json, as the app's oc()): GET/DELETE /api/session
  Chat-Ordner       ~/Brain Agent/Chats/<date time>, once no chat is left: the app takes a chat's
                    folder with it, the service does not (1519 folders on mac-test, Beta 304)
                    (Windows: emptied, gone after opencode's next start – lib/ordner.py)
  PII               PII service with nutzer.key: /v1/review/pending + resolve, /v1/sessions +
                    DELETE /v1/sessions/<id>, /v1/decisions/reset-matching, /v1/column-rules
"""
import base64
import json
import os
import re
import shutil
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

import ordner
import runner
import wissen_listen

USERS = {"mac": "abnahme-mac", "windows": "abnahme-win"}
WRONG_USER = 3
CHAT_FOLDER = ordner.CHAT_FOLDER


class Unreachable(Exception):
    pass


# ---- plain HTTP (the PII service, the opencode service) -----------------------------------------

def http_json(method, url, headers=None, body=None, timeout=30):
    """(status, answer as JSON or None); Unreachable when nothing answers."""
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=dict(headers or {}))
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            raw = res.read().decode("utf-8", "replace")
            status = res.status
    except urllib.error.HTTPError as error:
        raw, status = error.read().decode("utf-8", "replace"), error.code
        error.close()
    except (urllib.error.URLError, OSError) as error:
        raise Unreachable(str(getattr(error, "reason", error)))
    try:
        return status, json.loads(raw) if raw.strip() else None
    except ValueError:
        return status, None


def _read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read().strip()
    except OSError:
        return ""


def opencode_service():
    """The background service's address and password (opencode's service.json, as the app reads it)."""
    s = ordner.service()
    if s:
        return s["url"].rstrip("/"), s.get("password", "")
    return None, None


class Device:
    """What the clean-up talks to besides the app: the PII service with the user's key and the
    opencode service. http is http_json (a stand-in in the self-tests)."""

    def __init__(self, http=http_json, pii_url=None, pii_key=None, oc_url=None, oc_password=None):
        cfg = runner.config_dir()
        self.http = http
        self.pii_url = (pii_url if pii_url is not None else _read(os.path.join(cfg, "piivault.url"))).rstrip("/")
        self.pii_key = pii_key if pii_key is not None else _read(os.path.join(cfg, "nutzer.key"))
        if oc_url is None:
            oc_url, oc_password = opencode_service()
        self.oc_url, self.oc_password = oc_url, oc_password or ""
        runner.keep_secret(self.pii_key)
        runner.keep_secret(self.oc_password)

    def pii(self, method, path, body=None):
        if not self.pii_url or not self.pii_key:
            raise Unreachable("PII-Dienst nicht eingerichtet (piivault.url / nutzer.key fehlen)")
        return self.http(method, self.pii_url + path, {"Authorization": "Bearer " + self.pii_key}, body)

    def oc(self, method, path):
        if not self.oc_url:
            raise Unreachable("Brain-Agent-Dienst läuft nicht (kein service.json)")
        auth = base64.b64encode(("opencode:" + self.oc_password).encode()).decode()
        return self.http(method, self.oc_url + path, {"Authorization": "Basic " + auth})


# ---- the clean-up ------------------------------------------------------------------------------

class Kind:
    def __init__(self, name):
        self.name, self.deleted, self.left, self.foreign, self.errors, self.note = name, 0, [], [], [], ""

    def line(self):
        text = "%s: %d gelöscht, %d übrig" % (self.name, self.deleted, len(self.left))
        if self.note:
            text += " (%s)" % self.note
        if self.foreign:
            text += " · nicht von diesem Nutzer, bleibt: %s" % ", ".join(self.foreign[:10]) + (" …" if len(self.foreign) > 10 else "")
        return text


class Cleanup:
    def __init__(self, app_factory, device, out, platform=None, sleep=time.sleep, guest=None, say=None, config=None, chats_home=None):
        self.app_factory, self.dev, self.out = app_factory, device, out
        self.config = config if config is not None else runner.config_dir()
        self.platform = platform or runner.PLATFORM
        self.sleep = sleep
        self.chats_home = chats_home or os.path.join(os.path.expanduser("~"), "Brain Agent", "Chats")
        self.guest = guest if guest is not None else runner.guest_folder()
        self.lines = []
        self.say = say or (lambda line: print(line, flush=True))
        self.kinds = {}
        self.app = None
        self.user = ""

    # -- output
    def _out(self, line):
        line = runner.mask(line)
        self.lines.append(line)
        self.say(line)

    def _write(self):
        folder = os.path.join(self.out, "aufraeumen")
        os.makedirs(folder, exist_ok=True)
        with open(os.path.join(folder, "bericht.txt"), "w", encoding="utf-8") as f:
            f.write("\n".join(self.lines) + "\n")

    def _end(self, code, reason=""):
        self._out("AUFRÄUMEN: ok" if code == 0 else "AUFRÄUMEN: FEHLER – " + reason)
        self._write()
        return code

    def kind(self, name):
        return self.kinds.setdefault(name, Kind(name))

    # -- the guard
    def identity(self):
        """The user's name, or (None, reason)."""
        try:
            status, me = self.dev.pii("GET", "/v1/me")
        except Unreachable as error:
            return None, "PII-Dienst /v1/me nicht erreichbar: %s" % error
        if status != 200 or not isinstance(me, dict):
            return None, "PII-Dienst /v1/me antwortet %s" % status
        if me.get("admin") or not isinstance(me.get("user"), dict):
            return None, "falscher Nutzer: Verwaltungsschlüssel statt Nutzerschlüssel"
        return me["user"].get("name") or "", ""

    def guard(self):
        """None when this is the right test user, else the reason (exit code 3)."""
        name, reason = self.identity()
        if name is None:
            return reason
        expected = USERS.get(self.platform)
        if name not in USERS.values() or (expected and name != expected):
            return "falscher Nutzer: %s" % (name or "(ohne Namen)")
        self.user = name
        self._out("Nutzer: %s (PII-Dienst) · Plattform %s" % (name, self.platform))
        return None

    def router_guard(self):
        """The router's word on who this is, where the router knows it (through the app)."""
        name = self.user
        try:
            me = self.app.call("POST", "router", {"router": {"method": "GET", "path": "/me"}})
        except RuntimeError as error:
            self._out("Router /me: nicht geprüft (%s)" % error)
            return None
        if not isinstance(me, dict) or me.get("old") or not isinstance(me.get("user"), dict):
            return None
        other = me["user"].get("name") or ""
        if other != name:
            return "falscher Nutzer: %s (Router) statt %s (PII-Dienst)" % (other or "(ohne Namen)", name)
        return None

    # -- run
    def run(self):
        reason = self.guard()
        if reason:
            return self._end(WRONG_USER, reason)
        try:
            self.app = self.app_factory()
        except runner.AppMissing as error:
            return self._end(1, str(error))
        reason = self.router_guard()
        if reason:
            return self._end(WRONG_USER, reason)
        self.waiting()
        self.leftovers()  # before the shared folder goes: it holds their notes
        jobs = self.translations()
        self.pii_reviews()
        self.wissen()
        self.agents()
        self.automations()
        self.submissions()
        chats = self.chats()
        self.pii_data(chats + ["uebersetzung-" + j for j in jobs])
        self.sleep(2)  # the app takes commands and automations off in the background
        self.verify()
        self.chat_folders()
        left, errors = [], []
        for k in self.kinds.values():
            self._out(k.line())
            left += ["%s: %s" % (k.name, x) for x in k.left]
            errors += ["%s: %s" % (k.name, x) for x in k.errors]
        for e in errors:
            self._out("  Fehler " + e)
        for x in left:
            self._out("  übrig " + x)
        if left or errors:
            return self._end(1, "; ".join((["übrig: " + ", ".join(left)] if left else []) + errors))
        return self._end(0)

    # -- Windows: folders of earlier runs, emptied then; they go once opencode has started anew
    #    (lib/ordner.py: removed while it watches them, opencode keeps one core busy)
    def waiting(self):
        gone, left = ordner.nachholen(self.platform, self.guest)
        if gone or left:
            k = self.kind("Ordner früherer Läufe")
            k.deleted, k.note = gone, "%d leere warten auf den nächsten Start von opencode" % left

    def _call(self, kind, what, method, path, body=None):
        try:
            return self.app.call(method, path, body)
        except RuntimeError as error:
            kind.errors.append("%s: %s" % (what, error))
            return None

    # -- what a case of an area left outside the app when it broke off: an area's faelle.py may name
    #    it in aufraeumen_reste(say) (mail-kalender: invented mails and appointments in the owner's
    #    mailbox, the fence of brain-mail; tambas: invented access data of the connector)
    def leftovers(self, areas=None):
        for area in areas if areas is not None else runner.areas()["bereiche"]:
            try:
                _, module = runner.load_area(area)
            except Exception:
                continue
            fn = getattr(module, "aufraeumen_reste", None)
            if not fn:
                continue
            k = self.kind("Reste %s" % area)
            try:
                note = fn(self._out)
            except Exception as error:
                k.errors.append("%s: %s" % (type(error).__name__, error))
                continue
            if note:
                k.deleted += 1
                k.note = note
            else:
                del self.kinds[k.name]

    # -- translations: jobs and their files in the test folders
    def _test_file(self, path):
        if not path:
            return False
        full = os.path.normcase(os.path.realpath(path))
        for folder in filter(None, (self.guest, self.out)):
            root = os.path.normcase(os.path.realpath(folder))
            if full.startswith(root + os.sep):
                return True
        return False

    def _remove(self, path, tries=5):
        """Deletes a file or folder; on Windows a file the app or the indexer still holds fails for a
        moment (PermissionError), so it is tried again a few times, half a second apart."""
        if self.platform == "windows" and os.path.isdir(path):  # chats may have worked in it or below it
            errors = []
            ordner.entferne(path, self.platform, self.guest, errors, chat=bool(CHAT_FOLDER.match(os.path.basename(path))))
            if errors:
                raise OSError("; ".join(errors))
            return
        for attempt in range(tries):
            try:
                shutil.rmtree(path) if os.path.isdir(path) else os.remove(path)
                return
            except FileNotFoundError:
                return
            except OSError:
                if attempt == tries - 1:
                    raise
                self.sleep(0.5)

    def translations(self):
        k = self.kind("Übersetzungen")
        if self.platform == "windows":  # an opened result keeps its file locked (WinError 32)
            ended = runner.close_office()
            if ended:
                self._out("Office beendet: %s" % ", ".join(ended))
        page = self._call(k, "Liste", "GET", "uebersetzungen") or {}
        jobs = page.get("jobs") or []
        running = [j["id"] for j in jobs if j.get("state") == "running"]
        for job_id in running:
            self._call(k, "abbrechen %s" % job_id, "POST", "uebersetzungen/cancel", {"ue": {"id": job_id}})
        for _ in range(15 if running else 0):
            page = self._call(k, "Liste", "GET", "uebersetzungen") or {}
            if not any(j.get("state") == "running" for j in page.get("jobs") or []):
                break
            self.sleep(1)
        files, outside = 0, []
        for j in jobs:
            for path in (j.get("output"), j.get("file") if j.get("kind") == "dokument" or j.get("kind") == "audio" else None):
                if not path or not os.path.exists(path):
                    continue
                if self._test_file(path):
                    try:
                        self._remove(path)
                        files += 1
                    except OSError as error:
                        k.errors.append("Datei %s: %s" % (path, error))
                else:
                    outside.append(path)
            if self._call(k, "löschen %s" % j["id"], "POST", "uebersetzungen/delete", {"ue": {"id": j["id"]}}) is not None:
                k.deleted += 1
        # what the GUI cases put into the shared folder
        if self.guest and os.path.isdir(self.guest):
            for name in os.listdir(self.guest):
                path = os.path.join(self.guest, name)
                try:
                    self._remove(path)
                    files += 1
                except OSError as error:
                    k.errors.append("Datei %s: %s" % (path, error))
        k.note = "%d Testdateien gelöscht" % files
        if outside:
            k.note += "; %d Dateien außerhalb der Testordner nicht angefasst: %s" % (len(outside), ", ".join(outside[:5]))
        return [j["id"] for j in jobs]

    # -- Wissen: the own collections (managed ones come from the IT); the lists of the area
    #    »wissen« (its central test collections) back as the user had them (lib/wissen_listen.py)
    def _wissen_own(self, k):
        foreign = []
        view = self._call(k, "Liste", "GET", "wissen") or {}
        for w in view.get("wikis") or []:
            if w.get("managed"):
                foreign.append(w.get("name", "?"))
                continue
            if self._call(k, "entfernen %s" % w.get("name"), "POST", "wissen/remove", {"wissen": {"name": w.get("name")}}) is not None:
                k.deleted += 1
                path = w.get("path") or ""
                if self._test_file(path) and os.path.isdir(path):
                    shutil.rmtree(path, ignore_errors=True)
        return foreign

    def wissen(self):
        k = self.kind("Wissen")
        foreign = self._wissen_own(k)
        try:
            restored = wissen_listen.restore(self.config)
        except (OSError, ValueError) as error:
            k.errors.append("Listen der Abnahme: %s" % error)
            restored = False
        if restored:
            # what the area's lists named is gone; an own entry the old file had goes like the others
            k.note = "Listen wie vor der Abnahme"
            foreign = self._wissen_own(k)
        k.foreign += foreign
        for area in ("wissen", "skills-wissen"):
            folder = os.path.join(self.guest, area) if self.guest else ""
            if area == "skills-wissen" and folder:
                self.skill_levels(folder)
            if folder and os.path.isdir(folder):
                ordner.entferne(folder, self.platform, self.guest, chat=False)

    def skill_levels(self, folder):
        """Skill levels a case of »skills-wissen« changed and could not put back (it ended hard)."""
        path = os.path.join(folder, "stufen-vorher.json")
        try:
            with open(path, encoding="utf-8") as f:
                levels = json.load(f)
        except (OSError, ValueError):
            return
        k = self.kind("Wissen")
        for skill, mode in (levels or {}).items():
            if mode:
                self._call(k, "Stufe %s" % skill, "POST", "skills/mode", {"cap": {"id": skill, "mode": mode}})

    # -- own agents, KI-Applikationen (an own agent with a board) and executions
    @staticmethod
    def _is_board(agent):
        return ((agent.get("live") or agent.get("draft") or {}).get("output") or {}).get("type") == "board"

    def agents(self):
        ka, kb, kx = self.kind("Agenten"), self.kind("KI-Applikationen"), self.kind("Ausführungen")
        local = self._call(ka, "Liste", "GET", "local") or {}
        own = set()
        for a in local.get("agents") or []:
            k = kb if self._is_board(a) else ka
            own.add("local:" + a["id"])
            if self._call(k, "löschen %s" % a["id"], "POST", "local/delete", {"id": a["id"]}) is not None:
                k.deleted += 1
        for x in local.get("executions") or []:
            if x.get("agent") in own:
                kx.deleted += 1  # went with its agent
            elif self._call(kx, "löschen %s" % x["id"], "POST", "exec/delete", {"id": x["id"]}) is not None:
                kx.deleted += 1
        view = self._call(ka, "Liste der zugewiesenen", "GET", "agents") or {}
        for a in view.get("agents") or []:
            if a.get("scope") != "local":
                (kb if (a.get("output") or {}).get("type") == "board" else ka).foreign.append(a.get("name") or a.get("key", "?"))

    # -- automations: the own ones (managed = planned by the IT)
    def automations(self):
        k = self.kind("Automationen")
        view = self._call(k, "Liste", "GET", "automations") or {}
        for x in view.get("automations") or []:
            if x.get("managed"):
                k.foreign.append(x.get("name") or x["id"])
                continue
            if self._call(k, "löschen %s" % x.get("name"), "POST", "automations/delete", {"id": x["id"]}) is not None:
                k.deleted += 1

    # -- the router: open hand-ins are withdrawn; shares from colleagues stay
    def _router(self, k, what, method, path):
        return self._call(k, what, "POST", "router", {"router": {"method": method, "path": path}})

    def submissions(self):
        k = self.kind("Einreichungen")
        mine = self._router(k, "Liste", "GET", "/submissions/mine") or {}
        for s in mine.get("submissions") or []:
            if s.get("state") == "open":
                if self._router(k, "zurückziehen %s" % s.get("name"), "POST", "/submissions/%s/withdraw" % s["id"]) is not None:
                    k.deleted += 1
        k.note = "offene zurückgezogen; der Verlauf bleibt im Router"
        shares = self._router(k, "Geteilte", "GET", "/shares") or {}
        for s in shares.get("incoming") or []:
            k.foreign.append("angeboten von %s: %s" % (s.get("from_name", "?"), s.get("name", "?")))

    # -- chats: every chat of the opencode service, archived ones too
    def _sessions(self, k):
        found = {}
        for archived in ("false", "true"):
            try:
                status, data = self.dev.oc("GET", "/api/session?limit=400&order=desc&archived=%s&parentID=null" % archived)
            except Unreachable as error:
                k.errors.append("Liste: %s" % error)
                return None
            if status != 200:
                k.errors.append("Liste: HTTP %s" % status)
                return None
            items = (data or {}).get("data") if isinstance(data, dict) else data
            for s in items or []:
                found[s["id"]] = s.get("title") or s["id"]
        return found

    def chats(self):
        k = self.kind("Chats")
        ids = []
        for _ in range(5):  # 400 at a time
            found = self._sessions(k)
            fresh = {sid: title for sid, title in (found or {}).items() if sid not in ids}
            if not fresh:
                break
            for sid, title in fresh.items():
                try:
                    status, _ = self.dev.oc("DELETE", "/api/session/" + urllib.parse.quote(sid, safe=""))
                except Unreachable as error:
                    k.errors.append("%s: %s" % (title, error))
                    return ids
                if status < 300:
                    k.deleted += 1
                    ids.append(sid)
                else:
                    k.errors.append("%s: HTTP %s" % (title, status))
            if k.errors:
                break
        return ids

    def chat_folders(self):
        """The folders the app made for chats, only when the service says that no chat is left."""
        chats = self.kind("Chats")
        if chats.left or chats.errors:
            return
        k = self.kind("Chat-Ordner")
        try:
            names = sorted(os.listdir(self.chats_home))
        except FileNotFoundError:
            return
        except OSError as error:
            k.errors.append("Liste: %s" % error)
            return
        waiting = 0
        for name in names:
            path = os.path.join(self.chats_home, name)
            if not CHAT_FOLDER.match(name) or os.path.islink(path) or not os.path.isdir(path):
                continue
            try:
                self._remove(path)
                if os.path.isdir(path):
                    waiting += 1
                else:
                    k.deleted += 1
            except OSError as error:
                k.errors.append("%s: %s" % (name, error))
        if waiting:
            k.note = "%d leere warten auf den nächsten Start von opencode" % waiting

    # -- the PII service: everything of this user
    def _pii(self, k, what, method, path, body=None):
        try:
            status, data = self.dev.pii(method, path, body)
        except Unreachable as error:
            k.errors.append("%s: %s" % (what, error))
            return None, None
        return status, data

    def pii_reviews(self):
        k = self.kind("PII-Prüfungen")
        status, data = self._pii(k, "Liste", "GET", "/v1/review/pending")
        for r in ((data or {}).get("reviews") or []) if status == 200 else []:
            # closed as »schützen«; what it remembers goes with its chat below
            s, _ = self._pii(k, "schließen", "POST", "/v1/review/%s/resolve" % r["id"], {"decisions": [], "default": "confirmed"})
            if s == 200:
                k.deleted += 1
            elif s is not None:
                k.errors.append("schließen %s: HTTP %s" % (r["id"], s))
        if status not in (200, None):
            k.errors.append("Liste: HTTP %s" % status)

    def pii_data(self, known):
        ks, kd, kc = self.kind("PII-Chats"), self.kind("PII-Entscheidungen"), self.kind("PII-Spaltenregeln")
        status, data = self._pii(ks, "Liste", "GET", "/v1/sessions")
        listed = [s["session_id"] for s in (data or {}).get("sessions") or []] if status == 200 else []
        if status not in (200, None):
            ks.errors.append("Liste: HTTP %s" % status)
        for sid in listed + [x for x in known if x not in listed]:
            s, _ = self._pii(ks, "löschen", "DELETE", "/v1/sessions/" + urllib.parse.quote(sid, safe=""))
            if s == 200 and sid in listed:
                ks.deleted += 1
            elif s == 403:
                ks.foreign.append(sid)
            elif s is not None and s != 200:
                ks.errors.append("löschen %s: HTTP %s" % (sid, s))
        # remembered decisions: her chats' and her own; those of teams and for all stay (kept)
        s, res = self._pii(kd, "zurücksetzen", "POST", "/v1/decisions/reset-matching", {"q": "", "level": ["session", "user"]})
        if s == 200:
            kd.deleted += int((res or {}).get("reset") or 0)
        elif s is not None:
            kd.errors.append("zurücksetzen: HTTP %s" % s)
        s, res = self._pii(kd, "Liste", "GET", "/v1/decisions?limit=1&level=team&level=global")
        if s == 200:
            n = int((res or {}).get("total") or 0)
            if n:
                kd.foreign.append("%d von Teams oder für alle" % n)
        s, res = self._pii(kc, "Liste", "GET", "/v1/column-rules")
        for r in ((res or {}).get("rules") or []) if s == 200 else []:
            if not r.get("own"):
                continue
            d, _ = self._pii(kc, "löschen", "DELETE", "/v1/column-rules/%s" % r["id"])
            if d == 200:
                kc.deleted += 1
            elif d is not None and d != 404:
                kc.errors.append("löschen %s: HTTP %s" % (r["id"], d))

    # -- nothing of the user left?
    def verify(self):
        def safe(fn):
            try:
                return fn()
            except (RuntimeError, Unreachable) as error:
                return ["nicht prüfbar: %s" % error]

        app = self.app
        checks = {
            "Übersetzungen": lambda: [j.get("title") or j["id"] for j in app.call("GET", "uebersetzungen").get("jobs") or []],
            "Wissen": lambda: [w["name"] for w in app.call("GET", "wissen").get("wikis") or [] if not w.get("managed")],
            "Agenten": lambda: [a.get("draft", {}).get("name") or a["id"] for a in app.call("GET", "local").get("agents") or [] if not self._is_board(a)],
            "KI-Applikationen": lambda: [a.get("draft", {}).get("name") or a["id"] for a in app.call("GET", "local").get("agents") or [] if self._is_board(a)],
            "Ausführungen": lambda: [x.get("name") or x["id"] for x in app.call("GET", "local").get("executions") or []],
            "Automationen": lambda: [x.get("name") or x["id"] for x in app.call("GET", "automations").get("automations") or [] if not x.get("managed")],
            "Einreichungen": lambda: [s.get("name") or str(s["id"]) for s in (app.call("POST", "router", {"router": {"method": "GET", "path": "/submissions/mine"}}) or {}).get("submissions") or [] if s.get("state") == "open"],
            "Chats": lambda: self._left_chats(),
            "PII-Prüfungen": lambda: [r["id"] for r in self._pii_list("/v1/review/pending", "reviews")],
            "PII-Chats": lambda: [s["session_id"] for s in self._pii_list("/v1/sessions", "sessions")],
            "PII-Entscheidungen": lambda: self._left_decisions(),
            "PII-Spaltenregeln": lambda: [str(r["id"]) for r in self._pii_list("/v1/column-rules", "rules") if r.get("own")],
        }
        for _ in range(3):
            for name, fn in checks.items():
                self.kind(name).left = safe(fn)
            if not any(k.left for k in self.kinds.values()):
                break
            self.sleep(2)

    def _left_chats(self):
        k = Kind("Chats")
        found = self._sessions(k)
        if found is None:
            raise Unreachable("; ".join(k.errors))
        return list(found.values())

    def _pii_list(self, path, key):
        status, data = self.dev.pii("GET", path)
        if status != 200:
            raise Unreachable("HTTP %s" % status)
        return (data or {}).get(key) or []

    def _left_decisions(self):
        status, data = self.dev.pii("GET", "/v1/decisions?limit=500&level=session&level=user")
        if status != 200:
            raise Unreachable("HTTP %s" % status)
        # the kind and reach only, never the value
        return ["%s (%s)" % (d.get("entity_type", ""), d.get("level", "")) for d in (data or {}).get("decisions") or []]


def main(out, app_factory=None, device=None, **kw):
    for stream in (sys.stdout,):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace", line_buffering=True)
        except (AttributeError, ValueError):
            pass
    return Cleanup(app_factory or runner.App, device or Device(), out, **kw).run()
