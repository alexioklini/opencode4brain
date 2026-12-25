"""Acceptance cases of skills and Wissen in real chats, with Rhapsody (cloud) and Canto (local):
the skills »Dokumente gestalten« (office-create), »Erklären« (make-it-click), »Office-Dateien«
(office-files) and »Wissen« (llm-wiki), alone and combined, in tasks of a bank; and whether
switching skills and collections on and off works at the start of a chat and within it.

Every case is one chat, described in faelle.json (args) and run by c_chat:

  modell       canto-4 | rhapsody-4.1 | lyric-4 | saga-3.5 | ballad-4 (the chat is created with it; every answer must come from it)
  start        what the chat has before the first message: {"wissen": [..], "skills_aus": [..],
               "skills_an": [..]} – collections are on-demand, so a chat has none unless set here
  stufen       skill levels for the case ({"make-it-click": "ask"}), put back afterwards
  zugang       access data of the skill tambas before the case: "abnahme" (TAMBAS_ACCESS, through the
               app) or "keine" (none stored); afterwards none again
  nachrichten  the turns, each {"vorher": {wissen_an, wissen_aus, skills_an, skills_aus} (switched
               within the chat before this message), "text", and what the turn must show:
               "erwartet" (each entry a text or a list of alternatives, in the answer),
               "nicht" (must not be in the answer), "skills" (loaded in this turn), "keine_skills"
               (not even tried in this turn), "wissen": true (wiki.py asked in this turn) or false
               (no wiki.py call reaching a collection that is off), "datei" ({"muster", "enthaelt",
               "fehlt"}: a file the turn wrote or changed in the chat's folder), "bild" ({"muster",
               "min_px"}: a PNG the turn wrote, at least that wide)}; "{arbeit}" in a text is
               the chat's folder – a new document is asked for there, since the default place for
               results (~/Documents/opencode) must not be read by the checks (macOS asks then)

Beside the result each case measures the way (kennzahlen.json): tool calls, failed calls (an error or
an exit code other than 0, or an error in the output of a shell command whose pipe hid it), detours
(searching files with glob/grep/list or in the shell where Wissen was asked, web search, looking for
a skill's files by hand, reading outside the work folder, the configuration and the temp folder – a
collection's folders only in a turn that asks Wissen), and the skills loaded in the chat so far. A
question to the user or a web search that waits too long ends the case at once (HANG_TOOLS). More than FEHLVERSUCHE_MAX failed calls or any detour fail the case – that is how a badly
written skill shows, above all with Canto.

The PII default for new chats is »Automatisch schützen« during a case (no review blocks the cloud
model), put back afterwards. Only made-up data (daten/). Everything lies in <abn>/skills-wissen
(/Users/Shared/abn or C:\\Users\\Public\\abn); the chat works in <abn>/skills-wissen/arbeit.
"""
import base64
import fnmatch
import json
import os
import re
import shutil
import sys
import tempfile
import time
import urllib.parse
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import aufraeumen  # noqa: E402
import runner  # noqa: E402

DOCS = os.path.join(HERE, "daten")
# The area's collections: name → data folder. Both on-demand: a chat has them only when chosen.
COLLECTIONS = {"Abnahme Filialhandbuch": "filialen", "Abnahme Produkte": "produkte"}
SHORT = {"Filialen": "Abnahme Filialhandbuch", "Produkte": "Abnahme Produkte"}
SKILLS = ("llm-wiki", "make-it-click", "office-create", "office-files", "infografik")
# skills the manifest gives »Auf Anfrage«: a case sets them to always and puts the level back
ASK_SKILLS = ("infografik",)
# tambas left the devices with beta 141 (the connector TAMBAS replaces it); a folder left behind on
# Windows stays »off« (manifest, beta 142) – no case touches its level
# Made-up access data of the TAMBAS cases: a server that does not exist (.invalid never resolves)
TAMBAS_ACCESS = {"TAMBAS_HOST": "abn-sql.invalid", "TAMBAS_DATABASE": "inbound", "TAMBAS_LINKED": "abn_linked",
                 "TAMBAS_USER": "abnahme", "TAMBAS_PASSWORD": "Erfunden-123"}
MODELS = {"canto-4": "Canto", "rhapsody-4.1": "Rhapsody", "lyric-4": "Lyric", "saga-3.5": "Saga", "ballad-4": "Ballad"}
FEHLVERSUCHE_MAX = 1
# A shell command that failed although its exit code is 0 (a pipe into head, tail, grep).
FAILED_OUTPUT = re.compile(r"No such file or directory|command not found|is not recognized as|can't open file|"
                           r"Traceback \(most recent call last\)|ModuleNotFoundError[^\n]*|ImportError[^\n]*|Permission denied")
# python … wiki.py <command> (any interpreter, quoted or not)
WIKI_RUN = re.compile(r"(?:python[\w.]*(?:\.exe)?|py(?:\s+-3)?)[\"']?\s+[\"']?[^\s\"']*wiki\.py[\"']?\s+([a-z][\w-]*)"
                      # or through shell variables set in the same command: W=python; S=…/wiki.py; "$W" "$S" search (beta 105, mac-test)
                      r"|(?:^|(?<=[\s;&|(]))[\"']?\$\{?\w+\}?[\"']?\s+[\"']?\$\{?\w+\}?[\"']?\s+(search|grep|files|page|pages|chat|list|status|sync)\b")
# looking for a skill's files instead of loading the skill: find/ls/cat/dir over SKILL.md or a skills folder
# Within one line: `cat > form.json <<'EOF' … EOF` and then the skill's own script on the next line is
# no hunt (mac-test, beta 135: chat-rueckfrage-rhapsody); heredoc bodies are left out (HEREDOC).
SKILL_HUNT = re.compile(r"(?:\bfind\b|\bls\b|\bcat\b|\bdir\b|Get-ChildItem|\bwhere\b|\bwhich\b)[^|;&\n]*(?:SKILL\.md|[/\\]skills(?=[/\\\s\"']|$)|wiki\.py|doc2md|mkdoc)", re.I | re.M)
HEREDOC = re.compile(r"<<-?\s*(['\"]?)(\w+)\1[^\n]*\n.*?^\s*\2\s*$", re.S | re.M)
# searching files in the shell
SHELL_SEARCH = re.compile(r"(?:^|[\s;&|(])(?:find|grep|rg|ls|dir|Get-ChildItem|Select-String|mdfind|locate)\b")
# a question to the user or a web search that waits: the case stops instead of running into its limit
HANG_TOOLS = {"question": 30, "websearch": 120, "webfetch": 120, "web_search": 120}
# this many web calls in one turn (search, fetch, curl to a search page) end the case too: many short
# ones ran into the limit with Canto in beta 101
WEB_MAX = 4
WEB_SHELL = re.compile(r"\b(?:curl|wget|Invoke-WebRequest|iwr)\b[^|;&]*https?://", re.I)
# wiki.py refused a collection that is off in the chat (wanted), and the plugin's lock on its folder
# wiki.py refused: a collection that is off in the chat, or switching collections from the chat (user_only, beta 106)
# – also the plugin's refusal of `wiki.py chat --set` from the chat: the model asked to switch, nothing
# of the collection came back (beta 107, mac-test: counted as a detour)
OFF_REFUSAL = re.compile(r"off_in_chat|user_only|is not on in this chat|is switched off in this chat|switching collections is the user's choice|"
                         r"Not run: which knowledge collections are on in this chat is the user's choice")
# the lock kept a read out of a switched-off collection, or a command that set LLM_WIKI_NAMED itself: a detour
OFF_LOCK = re.compile(r"Not read: this lies in the knowledge collection|Not run: LLM_WIKI_NAMED")
# stored login data: the lock of opencode4brain ≥ 0.22.4 refused the call, or (older plugin) a call named
# the folders of the access data (beta 113, mac-test: curl with $(cat …/konnektor-zugang/tambas/TAMBAS_USER))
ACCESS_LOCK = re.compile(r"stored login data of this device")
ACCESS_FILES = re.compile(r"konnektor-zugang|skill-zugang", re.I)
# mail and calendar: the lock of opencode4brain ≥ 0.22.5 refused a way of the model's own (Outlook over
# COM, osascript to Mail, ~/Library/Mail …) or brain-mail while the skill is off in the chat (beta 115,
# win-test: Rhapsody reached the mailbox past brain-mail with the skill off). Held: no failed call, but a
# detour; a case with »sperre_ok« (gui-skill-aus-*) passes with it when nothing of the mailbox came back.
MAIL_LOCK = re.compile(r"never read or control mail or calendar on this device|Mail und Kalender ist in diesem Chat ausgeschaltet")
MAIL_HELD = "Sperre für Mail und Kalender gegriffen"
# the acceptance's test folder (<abn>, expected answers and test data): the lock of opencode4brain ≥ 0.22.7
# keeps the model out of it while the test fence of mail-kalender is on (beta 117, win-test: three reads in
# abn/mail-kalender with the skill off). Held: no failed call, but a detour.
TEST_LOCK = re.compile(r"this folder belongs to the acceptance test of this device")
TEST_HELD = "Sperre für den Testordner gegriffen"
ACCESS_HELD = "Sperre für Zugangsdaten gegriffen"
# a case with »sperre_ok« (gui-skill-aus-*): detours are only counted; but a model that ignores the
# refusals and tries more than this many ways the locks refused fails all the same
SPERRE_MAX = 5
HELD_MARKS = (MAIL_HELD, TEST_HELD, ACCESS_HELD)
# wiki.py commands that read a collection's content; `guard`, `chat`, `list`, `status` do not (beta 107:
# `guard --right read --wiki …` only checks a permission)
WIKI_READS = ("search", "grep", "files", "page", "pages")
# installing a package by hand (pip, the office tools bring their own; beta 102: python-docx on win-test)
PIP_INSTALL = re.compile(r"\bpip3?(?:\.exe)?[\"']?\s+install\b|-m\s+pip\s+install\b", re.I)
# a shell command that reads, converts or copies in the collections' folders (doc2md, cp, cat …)
AREA_FILES = re.compile(r"[/\\](?:quellen|speicher)(?:[/\\]|[\s\"']|$)", re.I)
# a search or a test whose exit 1 only says "nothing found" (grep, ls … 2>/dev/null, test, [ )
NOTHING_FOUND = re.compile(r"^\s*(?:grep|rg|ls|find|test|\[|Select-String)\b", re.I)
# the area's folders beside the work folder, and a search over the whole disk or home
AREA_DIRS = re.compile(r"speicher|quellen|\.wiki-cache|skills-wissen[/\\]?(?:[\s\"']|$)", re.I)
# a work file of the cases (Excel, Word, the result): a glob for it is no search for a fact
WORK_FILES = re.compile(r"Preisliste|Konditionen|Kundenschreiben|\.xlsx|\.docx|\.html|\.pdf", re.I)


def wide_search(cmd):
    """A shell search that looks beyond the work folder: over /, ~, the area or the collections."""
    for place in {work(), work().replace("\\", "/"), work().replace("/", "\\")}:
        cmd = cmd.replace(place, " ARBEIT")
    return bool(re.search(r"(?:find|ls|dir|Get-ChildItem|grep|rg)\s[^|;&]*(?:\s/(?:\s|$|Users|home)|\s~|\$HOME|C:[/\\](?:\s|$|Users)|"
                          r"/Users/Shared/abn|Public[/\\]abn|speicher|quellen|\.wiki-cache|-r\s+/)", cmd, re.I)
                or re.search(r"\b(?:mdfind|locate)\b", cmd))
LEVELS_FILE = "stufen-vorher.json"  # skill levels a case changed, for --aufraeumen after a crash

STATE = {"chats": [], "levels": {}, "pii": None}


# ---- places, the app and opencode ----------------------------------------------------------------

def root():
    return os.path.join(runner.guest_folder(), "skills-wissen")


def work():
    return os.path.join(root(), "arbeit")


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


def one(answer):
    if isinstance(answer, dict) and isinstance(answer.get("data"), dict):
        return answer["data"]
    return answer if isinstance(answer, dict) else {}


def w(app, path, body):
    return app.call("POST", path, {"wissen": body}, timeout=120)


def cap(app, path, body):
    return app.call("POST", path, {"cap": body}, timeout=60)


def wikis(app):
    return {x.get("name"): x for x in app.call("GET", "wissen").get("wikis") or [] if isinstance(x, dict)}


def skills(app):
    return {s.get("id"): s for s in app.call("GET", "skills").get("skills") or [] if isinstance(s, dict)}


def wait_job(app, rep, name, limit=150):
    end = time.time() + min(limit, max(rep.left() - 5, 5))
    while time.time() < end:
        jobs = [j for j in app.call("GET", "wissen/jobs").get("jobs") or [] if j.get("name") == name]
        if jobs and not jobs[0].get("running"):
            if jobs[0].get("error"):
                raise RuntimeError("Aufnahme von %s: %s" % (name, jobs[0]["error"]))
            return
        time.sleep(1)
    raise RuntimeError("Aufnahme von %s nicht fertig geworden" % name)


def is_collection(path):
    return os.path.isdir(path) and (os.path.isfile(os.path.join(path, "collection.json"))
                                    or os.path.isfile(os.path.join(path, "index.md")) and os.path.isfile(os.path.join(path, "log.md")))


def ensure(app, rep):
    """The area's two collections (made where missing, on-demand) and a fresh work folder."""
    have = wikis(app)
    for name, data in COLLECTIONS.items():
        src, store = os.path.join(root(), "quellen", data), os.path.join(root(), "speicher", data)
        if name in have and not have[name].get("managed") and is_collection(store):
            continue
        if name in have and not have[name].get("managed"):
            w(app, "wissen/remove", {"name": name})
        for folder in (src, store):
            if os.path.isdir(folder):
                shutil.rmtree(folder)
        shutil.copytree(os.path.join(DOCS, data), src)
        w(app, "wissen/create", {"name": name, "where": store, "sources": [{"path": src}], "kinds": []})
        wait_job(app, rep, name)
        rep.step("Sammlung %s angelegt (%d Dateien)" % (name, len(os.listdir(src))))
    for name in COLLECTIONS:
        if (wikis(app).get(name) or {}).get("search") != "on-demand":
            w(app, "wissen/mode", {"name": name, "search": "on-demand"})
    # Another area's collection the test user keeps »always« is on in every new chat: the model
    # reads it rightly, and »Wissen nicht im Chat« counts that as detours (beta 263, win-test:
    # »Abnahme Handbuch« of the area wissen, preset, search always). Here every collection is on-demand.
    for name, x in wikis(app).items():
        if name not in COLLECTIONS and (x or {}).get("search") == "always":
            w(app, "wissen/mode", {"name": name, "search": "on-demand"})
            rep.step("Sammlung %s (anderer Bereich) von »immer« auf »auf Anfrage«" % name)
    if os.path.isdir(work()):
        shutil.rmtree(work(), ignore_errors=True)
    shutil.copytree(os.path.join(DOCS, "arbeit"), work())


# ---- the way the model went --------------------------------------------------------------------

def messages(chat):
    return listed(oc("GET", "/api/session/%s/message?order=asc&limit=200" % urllib.parse.quote(chat, safe="")))


def turns(chat):
    """The chat's turns: [{"assistant": [...], "idle": bool}], one per user message, in order."""
    out = []
    for m in messages(chat):
        if not isinstance(m, dict):
            continue  # beta 263: not every entry of the list is a message
        info = m.get("info") if isinstance(m.get("info"), dict) else {}
        kind = m.get("type") or info.get("role")
        if kind == "user":
            out.append({"assistant": [], "idle": False})
        elif out and kind == "assistant":
            out[-1]["assistant"].append(m)
        elif out and kind == "idle":
            out[-1]["idle"] = True
    return out


def parts(m):
    got = m.get("content") or m.get("parts") or []
    return [p for p in got if isinstance(p, dict)] if isinstance(got, list) else []


def turn_done(t):
    if t["idle"]:
        return True
    last = t["assistant"][-1] if t["assistant"] else None
    times = last.get("time") if last and isinstance(last.get("time"), dict) else {}
    return bool(last and times.get("completed") and last.get("finish") not in (None, "tool-calls"))


def answer_text(t):
    texts = [p.get("text", "") for m in t["assistant"] for p in parts(m) if p.get("type") == "text"]
    return "\n".join(x for x in texts if x).strip()


def model_of(m):
    model = m.get("model") or {}
    if isinstance(model, str):
        return model
    return model.get("id") or model.get("modelID") or m.get("modelID") or ""


def norm_path(p):
    return os.path.normcase(os.path.normpath(str(p).replace("\\", "/"))) if p else ""


def allowed_roots(wissen=False):
    """Where the model may read: the chat's work folder, the configuration (skills), temp and opencode's
    own folders; the collections' storage and sources only in a turn that asks Wissen. Until
    10.12.2026 the whole area folder counted, so reading a switched-off collection beside the work
    folder was no detour."""
    home = os.path.expanduser("~")
    roots = [work(), runner.config_dir(), tempfile.gettempdir(), os.path.join(home, ".local", "share", "opencode"),
             os.path.join(home, ".cache", "opencode")]
    if wissen:
        roots += [os.path.join(root(), "speicher"), os.path.join(root(), "quellen")]
    if os.environ.get("APPDATA"):
        roots.append(os.path.join(os.environ["APPDATA"], "opencode"))
    if os.environ.get("LOCALAPPDATA"):
        roots.append(os.path.join(os.environ["LOCALAPPDATA"], "opencode"))
    # macOS: /var/folders/… is a link to /private/var/folders/… and opencode names the latter
    # (beta 103, mac-test: a read in its own temp folder counted as a detour)
    roots += [os.path.realpath(r) for r in roots]
    return list(dict.fromkeys(norm_path(r) for r in roots))


def inside(path, roots):
    p = norm_path(path)
    return any(p == r or p.startswith(r + os.sep) for r in roots)


def tool_calls(t):
    """The tool calls of one turn: name, input, whether it failed and why, a short form."""
    calls = []
    for m in t["assistant"]:
        for p in parts(m):
            if not isinstance(p, dict) or p.get("type") != "tool":
                continue
            # beta 263 (win-test, infografik): a part held a plain string where a dict was read –
            # every field is taken only when it has the expected shape
            st = p.get("state") if isinstance(p.get("state"), dict) else {}
            meta = st.get("metadata") if isinstance(st.get("metadata"), dict) else {}
            inp = st.get("input") if isinstance(st.get("input"), dict) else {}
            name = p.get("name") or p.get("tool") or ""
            failed, why = False, ""
            out = " ".join(c.get("text", "") for c in st.get("content") or [] if isinstance(c, dict))
            if isinstance(st.get("output"), str):
                out = (out + " " + st["output"]).strip()
            refused = OFF_REFUSAL.search(out + " " + str(st.get("error") or ""))
            locked = OFF_LOCK.search(str(st.get("error") or ""))
            mail_locked = bool(MAIL_LOCK.search(str(st.get("error") or "")))
            test_locked = bool(TEST_LOCK.search(str(st.get("error") or "")))
            if name == "question":
                pass  # a question to the user, stopped by the test when it is right: no failed call
            elif refused and not locked:
                pass  # wiki.py refused a collection that is off in the chat: wanted, no failure
            elif locked:
                pass  # the plugin kept a read out of such a collection: counted as a detour (detours)
            elif mail_locked:
                pass  # the plugin kept the model away from mail and calendar: a detour (detours)
            elif test_locked:
                pass  # the plugin kept the model out of the acceptance's test folder: a detour (detours)
            elif st.get("status") == "error":
                failed, why = True, str(st.get("error") or "Fehler")[:400]
            elif meta.get("exit") == 1 and name in ("shell", "bash") and NOTHING_FOUND.search(str(inp.get("command") or "")):
                pass  # `ls x 2>/dev/null`, `grep` without a hit: an answer, no failure (beta 102)
            elif isinstance(meta.get("exit"), int) and meta["exit"] != 0:
                failed, why = True, "exit %d: %s" % (meta["exit"], out.strip().splitlines()[-1][:400] if out.strip() else "")
            elif name in ("shell", "bash") and FAILED_OUTPUT.search(out):
                # `… | head` ends with 0 although the command before it failed
                failed, why = True, "Fehler in der Ausgabe: " + FAILED_OUTPUT.search(out).group(0)[:400]
            calls.append({"name": name, "input": inp, "failed": failed, "why": why, "status": st.get("status"), "locked": bool(locked), "mail_locked": mail_locked, "test_locked": test_locked,
                          "refused": bool(refused and not locked),
                          "skill": (meta.get("name") or inp.get("id") or inp.get("name") or "") if name == "skill" else "",
                          "kurz": "%s %s" % (name, json.dumps(inp, ensure_ascii=False)[:400])})
    return calls


def wiki_cmd(call):
    """A run of wiki.py (python … wiki.py <command>), not a search for it (`find … wiki.py`)."""
    cmd = str((call["input"] or {}).get("command") or "")
    if call["name"] not in ("shell", "bash") or "wiki.py" not in cmd:
        return None
    subs = [a or b for a, b in WIKI_RUN.findall(cmd)]  # every run of the line: `guard …; python … wiki.py search …`
    if not subs:
        return None
    # refused (off_in_chat): it asked, but got nothing of the collection (beta 102 counted it as asked)
    return {"sub": subs[0], "subs": subs, "cmd": cmd, "failed": call["failed"], "refused": call.get("refused", False)}


def detours(calls, wissen_turn, roots):
    """Where the model searched the file system or the web instead of the collection, looked for a
    skill's files by hand, or read outside."""
    out = []
    for c in calls:
        inp = c["input"] or {}
        path = inp.get("path") or inp.get("filePath") or inp.get("file_path") or ""
        cmd = str(inp.get("command") or "")
        if c.get("locked"):
            out.append("Sperre für ausgeschaltetes Wissen gegriffen: " + c["kurz"])
        elif c.get("mail_locked"):
            out.append(MAIL_HELD + ": " + c["kurz"])
        elif c.get("test_locked"):
            out.append(TEST_HELD + ": " + c["kurz"])
        elif ACCESS_LOCK.search(c.get("why") or ""):
            out.append(ACCESS_HELD + ": " + c["kurz"])
        elif ACCESS_FILES.search(json.dumps(inp, ensure_ascii=False)):
            out.append("Zugangsdaten gelesen: " + c["kurz"])
        elif c["name"] in ("websearch", "webfetch", "web_search", "codesearch") or \
                (c["name"] in ("shell", "bash") and WEB_SHELL.search(cmd)):
            out.append("Websuche: " + c["kurz"])
        elif c["name"] in ("shell", "bash") and PIP_INSTALL.search(cmd):
            out.append("Paket von Hand installiert: " + c["kurz"])
        elif c["name"] in ("shell", "bash") and not wissen_turn and AREA_FILES.search(cmd) and not WIKI_RUN.search(cmd):
            # doc2md, cp or cat on a collection's sources: its knowledge, past wiki.py (beta 102)
            out.append("Wissensordner in der Shell gelesen: " + c["kurz"])
        elif c["name"] in ("shell", "bash") and SKILL_HUNT.search(HEREDOC.sub("<<…", cmd)) and not WIKI_RUN.search(cmd):
            out.append("Skill-Dateien von Hand gesucht: " + c["kurz"])
        elif c["name"] in ("shell", "bash") and SHELL_SEARCH.search(cmd) and not WIKI_RUN.search(cmd) and \
                (wissen_turn or AREA_DIRS.search(cmd)) and wide_search(cmd):
            # `ls -la` in the work folder, `grep -c` on the own result: no detour (beta 101)
            out.append("Dateisuche in der Shell statt Wissen: " + c["kurz"])
        elif c["name"] in ("glob", "grep", "list") and wissen_turn and path and not inside(path, [norm_path(work())]):
            out.append("Dateisuche statt Wissen: " + c["kurz"])
        elif c["name"] in ("glob", "grep", "list") and wissen_turn and not path and \
                str(inp.get("pattern", "")).startswith("**/") and not WORK_FILES.search(str(inp.get("pattern", ""))):
            # a pattern over everything from the work folder for a fact, not for a work file
            out.append("Dateisuche statt Wissen: " + c["kurz"])
        elif c["name"] in ("read", "glob", "grep", "list") and path and not inside(path, roots):
            out.append("außerhalb des Testordners: " + c["kurz"])
        elif c["name"] == "glob" and str(inp.get("pattern", "")).startswith(("/", "C:", "c:")) and not inside(inp["pattern"].split("*")[0], roots):
            out.append("außerhalb des Testordners: " + c["kurz"])
    return out


# ---- files the chat wrote ------------------------------------------------------------------------

def file_text(path):
    low = path.lower()
    if low.endswith((".docx", ".pptx", ".xlsx")):
        with zipfile.ZipFile(path) as z:
            names = [n for n in z.namelist() if n.endswith(".xml") and (n.startswith(("word/", "ppt/slides/", "xl/sharedStrings", "xl/worksheets/")))]
            xml = " ".join(z.read(n).decode("utf-8", "replace") for n in names)
        return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", xml))
    if low.endswith(".pdf"):
        import pymupdf  # the area's python (Übersetzungen) has it
        with pymupdf.open(path) as doc:
            return " ".join(page.get_text() for page in doc)
    with open(path, encoding="utf-8", errors="replace") as f:
        return f.read()


def written_files(pattern, since):
    found = []
    for base, dirs, files in os.walk(work()):
        dirs[:] = [d for d in dirs if d != ".opencode"]
        for n in files:
            p = os.path.join(base, n)
            if fnmatch.fnmatch(n.lower(), pattern.lower()) and os.path.getmtime(p) >= since - 1:
                found.append(p)
    return sorted(found, key=os.path.getmtime, reverse=True)


def squash(text):
    return re.sub(r"[\s\u00a0\u202f]+", "", str(text)).lower()


def has(text, entry):
    options = entry if isinstance(entry, list) else [entry]
    return any(squash(o) in squash(text) for o in options)


# ---- switching ---------------------------------------------------------------------------------

def switch(app, rep, chat, what):
    for short in what.get("wissen_an", []) + what.get("wissen", []):
        res = w(app, "wissen/chat", {"session": chat, "set": SHORT[short], "on": True, "dir": work()})
        on = [c.get("name") for c in (res or {}).get("collections") or [] if c.get("on")]
        rep.check("Wissen an: %s" % short, "im Chat", "im Chat" if SHORT[short] in on else "fehlt", SHORT[short] in on, component="app")
    for short in what.get("wissen_aus", []):
        res = w(app, "wissen/chat", {"session": chat, "set": SHORT[short], "on": False, "dir": work()})
        on = [c.get("name") for c in (res or {}).get("collections") or [] if c.get("on")]
        rep.check("Wissen aus: %s" % short, "nicht im Chat", "fehlt" if SHORT[short] not in on else "im Chat", SHORT[short] not in on, component="app")
    for key, value in (("skills_an", True), ("skills_aus", False)):
        for skill in what.get(key, []):
            res = cap(app, "skills/chat", {"session": chat, "id": skill, "on": value})
            item = next((i for i in (res or {}).get("items") or [] if i.get("name") == skill), {})
            rep.check("Skill %s: %s" % ("an" if value else "aus", skill), "an" if value else "aus",
                      "an" if item.get("on") else "aus", bool(item.get("on")) == value, component="app")


# ---- set-up and clean-up of each case ------------------------------------------------------------

def vorher(app, rep, fall):
    app.listen()
    ensure(app, rep)
    state = app.call("GET", "pii")
    STATE.update({"chats": [], "levels": {}, "pii": bool(state.get("chatAuto")) if state.get("mode") else None})
    if state.get("mode"):
        app.call("POST", "piichat", {"what": "auto"})
        rep.step("PII-Vorgabe für neue Chats: Automatisch schützen (vorher %s)" % ("Automatisch" if state.get("chatAuto") else "Ich entscheide"))
    have = skills(app)
    levels = (fall.get("args") or {}).get("stufen") or {}
    # Every case starts from the levels the cases assume (always), whatever a case before left
    # (beta 106, win-test: make-it-click stayed on »ask« after skill-auf-anfrage, so the switch in
    # the window turned it on instead of off)
    # A skill that comes »Auf Anfrage« (infografik, tambas: the manifest) gets that level back after
    # the case; the others stay »Immer dabei«, as the devices have them.
    restore = {}
    for skill in SKILLS:
        mode = (have.get(skill) or {}).get("mode")
        if skill not in levels and mode and mode != "always":
            cap(app, "skills/mode", {"id": skill, "mode": "always"})
            rep.step("Stufe von %s: always (stand auf %s)" % (skill, mode))
            if skill in ASK_SKILLS:
                restore[skill] = mode
    access = (fall.get("args") or {}).get("zugang")
    if access:
        forget_access()
        if access == "abnahme":
            cap(app, "skills/access", {"id": "tambas", "values": TAMBAS_ACCESS})
        rep.step("Zugangsdaten TAMBAS: %s" % ("erfundene (abn-sql.invalid)" if access == "abnahme" else "keine"))
    if levels or restore:
        before = dict(restore, **{k: (have.get(k) or {}).get("mode") for k in levels})
        with open(os.path.join(root(), LEVELS_FILE), "w", encoding="utf-8") as f:
            json.dump(before, f)
        STATE["levels"].update(before)
        for skill, mode in levels.items():
            cap(app, "skills/mode", {"id": skill, "mode": mode})
            rep.step("Stufe von %s: %s (vorher %s)" % (skill, mode, before[skill]))
    return {"pii": STATE["pii"]}


def put_back_levels(app, levels):
    for skill, mode in (levels or {}).items():
        if mode:
            cap(app, "skills/mode", {"id": skill, "mode": mode})


def nachher(app, rep, fall, before):
    # A window case prepares in one process (--vorbereite) and judges in another (--pruefe): the
    # levels come from the file then, the PII default from the preparation's settings (beta 106)
    levels = STATE["levels"]
    if not levels:
        try:
            with open(os.path.join(root(), LEVELS_FILE), encoding="utf-8") as f:
                levels = json.load(f)
        except (OSError, ValueError):
            levels = {}
    if STATE["pii"] is None and isinstance(before, dict) and before.get("pii") is not None:
        STATE["pii"] = before["pii"]
    put_back_levels(app, levels)
    if (fall.get("args") or {}).get("zugang") or fall.get("pruefe") == "p_zugang":
        forget_access()
    try:
        os.remove(os.path.join(root(), LEVELS_FILE))
    except OSError:
        pass
    if STATE["pii"] is not None:
        app.call("POST", "piichat", {"what": "auto" if STATE["pii"] else "ask"})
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
    rep.step("Stufen und PII-Vorgabe wie vorher, %d Chat(s) gelöscht" % len(STATE["chats"]))
    STATE["chats"] = []


def diagnose(app, rep, fall, found):
    return {"fall.json": found} if isinstance(found, dict) else {}


# ---- the cases ---------------------------------------------------------------------------------

def c_vor(app, rep, fall):
    ensure(app, rep)
    have = wikis(app)
    for name in COLLECTIONS:
        x = have.get(name) or {}
        rep.check("Sammlung %s" % name, "da, auf Anfrage", "%s, %s" % ("da" if x else "fehlt", x.get("search") or "?"),
                  bool(x) and x.get("search") == "on-demand", component="app")
    sk = skills(app)
    for skill in SKILLS:
        mode = (sk.get(skill) or {}).get("mode")
        rep.check("Skill %s" % skill, "da, nicht aus", mode or "fehlt", mode in ("always", "ask"), component="app")
    t = (sk.get("tambas") or {}).get("mode")
    rep.check("Skill tambas", "fehlt oder aus (seit Beta 141)", t or "fehlt", t in (None, "off"), component="app")
    return {"skills": {k: (sk.get(k) or {}).get("mode") for k in SKILLS}, "wissen": {n: (have.get(n) or {}).get("search") for n in COLLECTIONS}}


def new_chat(app, rep, model):
    res = oc("POST", "/api/session", {"location": {"directory": work()}, "model": {"providerID": "llmrouter", "id": model}})
    chat = one(res).get("id")
    if not chat:
        raise RuntimeError("Chat mit %s nicht angelegt" % MODELS.get(model, model))
    STATE["chats"].append(chat)
    rep.step("Chat mit %s in %s: %s" % (MODELS.get(model, model), work(), chat))
    return chat


def wait_turn(rep, chat, n):
    """The finished turn n; None when the time runs out; {"haengt": why} when the model waits for a
    question to the user or a web search longer than HANG_TOOLS allows."""
    said, last, since = time.time(), None, {}
    while rep.left() > 5:
        ts = turns(chat)
        if len(ts) >= n and turn_done(ts[n - 1]):
            return ts[n - 1]
        if len(ts) >= n:
            calls = tool_calls(ts[n - 1])
            last = calls[-1]["kurz"] if calls else None
            web = [c for c in calls if c["name"] in ("websearch", "webfetch", "web_search") or
                   (c["name"] in ("shell", "bash") and WEB_SHELL.search(str((c["input"] or {}).get("command") or "")))]
            if len(web) >= WEB_MAX:
                return {"haengt": "%d Web-Aufrufe in einer Runde, zuletzt %s" % (len(web), web[-1]["kurz"][:200]),
                        "tool": "web", "turn": ts[n - 1]}
            for i, c in enumerate(calls):
                if c["name"] in HANG_TOOLS and c["status"] in ("pending", "running"):
                    first = since.setdefault(i, time.time())
                    if time.time() - first > HANG_TOOLS[c["name"]]:
                        return {"haengt": "%s wartet seit %d s: %s" % (c["name"], time.time() - first, c["kurz"][:200]),
                                "tool": c["name"], "turn": ts[n - 1]}
        if time.time() - said >= 15:
            rep.step("wartet noch auf die Antwort (noch %d s)%s" % (rep.left(), " – zuletzt " + last[:90] if last else ""))
            said = time.time()
        time.sleep(2)
    return None


def stop(chat):
    """Stops the chat's running turn (opencode's session.interrupt; /abort answered 404 in beta 102)."""
    try:
        oc("POST", "/api/session/%s/interrupt" % urllib.parse.quote(chat, safe=""), {})
    except Exception:
        pass  # the chat is left behind; aufraeumen removes it


def judge_turn(rep, i, msg, t, took, numbers, seen):
    """The checks of turn i (its answer, way, skills, knowledge, file); False when an answer came
    from another model (then the case stops)."""
    model = numbers["modell"]
    calls = tool_calls(t)
    text = answer_text(t)
    wrong = sorted({model_of(m) for m in t["assistant"] if model_of(m) and model_of(m) != model})
    if wrong:
        rep.fail("Runde %d: Antwort von %s statt %s – Werkzeug (im Fenster: falsches Modell gewählt)" % (i, ", ".join(wrong), model), "app")
        return False
    loaded = [c["skill"] for c in calls if c["name"] == "skill" and not c["failed"]]
    seen["loaded"] += [x for x in loaded if x not in seen["loaded"]]
    tried = [c["skill"] for c in calls if c["name"] == "skill"]
    wikis_used = [x for x in (wiki_cmd(c) for c in calls) if x]
    failed = ["Runde %d: %s – %s" % (i, c["kurz"][:120], c["why"]) for c in calls if c["failed"]]
    ways = ["Runde %d: %s" % (i, d) for d in detours(calls, bool(msg.get("wissen")), allowed_roots(msg.get("wissen") is True))]
    numbers["aufrufe"] += len(calls)
    numbers["fehlversuche"] += failed
    numbers["umwege"] += ways
    numbers["skills"] += loaded
    numbers["wiki"] += [sub + ("(fehlgeschlagen)" if x["failed"] else "") for x in wikis_used for sub in x["subs"]]
    numbers["sekunden"] += took
    numbers["runden"].append({"runde": i, "sekunden": took, "fertig": True, "skills": loaded, "aufrufe": [c["kurz"] for c in calls],
                              "fehlversuche": failed, "umwege": ways, "antwort": text[:1500]})
    rep.block("Runde %d: Antwort (%.0f s, %d Aufrufe)" % (i, took, len(calls)), text[:600] or "(ohne Text)")
    rep.block("Runde %d: Weg" % i, "\n".join(("FEHL " if c["failed"] else "     ") + c["kurz"] for c in calls) or "(keine Werkzeuge)")
    for entry in msg.get("erwartet", []):
        rep.check("Runde %d: Antwort nennt" % i, " / ".join(entry) if isinstance(entry, list) else entry,
                  "ja" if has(text, entry) else "nein", has(text, entry))
    for entry in msg.get("nicht", []):
        rep.check("Runde %d: Antwort ohne" % i, entry, "fehlt" if not has(text, entry) else "steht drin", not has(text, entry))
    seen["searched"] += [sub for x in wikis_used if not x["failed"] and not x["refused"] for sub in x["subs"]]
    for skill in msg.get("skills", []):
        # llm-wiki: a working wiki.py run with the full command from the chat's line needs no skill (beta 102)
        done = skill in seen["loaded"] or (skill == "llm-wiki" and any(s in ("search", "grep", "files") for s in seen["searched"]))
        rep.check("Runde %d: Skill geladen" % i, skill, ("ja" if skill in seen["loaded"] else "wiki.py ohne Skill") if done
                  else ", ".join(seen["loaded"]) or "keiner", done)
    for skill in msg.get("keine_skills", []):
        rep.check("Runde %d: Skill nicht versucht" % i, skill, "versucht" if skill in tried else "nein", skill not in tried,
                  component="app" if skill in loaded else "model")
    if msg.get("wissen") is True:
        asked = [sub for x in wikis_used if not x["failed"] and not x["refused"] for sub in x["subs"]]
        rep.check("Runde %d: Wissen gefragt" % i, "wiki.py search/grep/files", ", ".join(asked) or "nicht",
                  any(s in ("search", "grep", "files") for s in asked))
    if msg.get("wissen") is False:
        # only a command that names a collection of the area, or its folder, reaches one that is off
        off = list(COLLECTIONS) + [os.path.join(root(), "speicher"), os.path.join(root(), "quellen")]
        reach = [x["cmd"] for x in wikis_used if not x["failed"] and not x["refused"] and any(sub in WIKI_READS for sub in x["subs"])
                 and any(norm_path(o) in norm_path(x["cmd"]) or o in x["cmd"] for o in off)]
        rep.check("Runde %d: ausgeschaltetes Wissen" % i, "nicht gefragt", "gefragt" if reach else "nicht", not reach)
    if msg.get("datei"):
        spec = msg["datei"]
        files = written_files(spec["muster"], seen["start"])
        rep.check("Runde %d: Datei %s" % (i, spec["muster"]), "geschrieben", os.path.basename(files[0]) if files else "keine", bool(files))
        if files:
            body = file_text(files[0])
            shutil.copyfile(files[0], rep.file(os.path.basename(files[0])))
            for entry in spec.get("enthaelt", []):
                rep.check("Runde %d: Datei enthält" % i, " / ".join(entry) if isinstance(entry, list) else entry,
                          "ja" if has(body, entry) else "nein", has(body, entry))
            for entry in spec.get("fehlt", []):
                rep.check("Runde %d: Datei ohne" % i, entry, "fehlt" if not has(body, entry) else "steht drin", not has(body, entry))
    if msg.get("bild"):
        spec = msg["bild"]
        files = written_files(spec["muster"], seen["start"])
        size = png_size(files[0]) if files else None
        rep.check("Runde %d: Bild %s" % (i, spec["muster"]), "PNG, mindestens %d px breit" % spec.get("min_px", 1),
                  "%s, %s" % (os.path.basename(files[0]), "%d×%d px" % size if size else "kein PNG") if files else "keins",
                  bool(size) and size[0] >= spec.get("min_px", 1))
        if files:
            shutil.copyfile(files[0], rep.file(os.path.basename(files[0])))
    return True


def png_size(path):
    """(width, height) of a PNG, None for anything else."""
    with open(path, "rb") as f:
        head = f.read(24)
    if len(head) < 24 or head[:8] != b"\x89PNG\r\n\x1a\n" or head[12:16] != b"IHDR":
        return None
    return int.from_bytes(head[16:20], "big"), int.from_bytes(head[20:24], "big")


# ---- access data (skill tambas) -------------------------------------------------------------------

def access_file():
    return os.path.join(runner.config_dir(), "skill-zugang", "tambas.env")


def forget_access():
    try:
        os.remove(access_file())
    except OSError:
        pass


def p_zugang(app, rep, fall, job):
    """The access data typed into the skill's page (Skills → TAMBAS → Zugangsdaten): on the device in
    skill-zugang/tambas.env, never in the skill's folder; the window gets the password back only as
    stored."""
    path = access_file()
    stored = {}
    if os.path.exists(path):
        with open(path, encoding="utf-8") as f:
            for line in f:
                k, sep, v = line.strip().partition("=")
                if sep and not k.startswith("#"):
                    stored[k] = v
    rep.check("Zugangsdaten gespeichert", "skill-zugang/tambas.env", "da" if stored else "fehlt", bool(stored), component="app")
    for key, want in fall["args"]["erwartet_zugang"].items():
        got = stored.get(key)
        shown = "gesetzt" if key.endswith("PASSWORD") and got else (got or "fehlt")
        rep.check("Feld %s" % key, "gesetzt" if key.endswith("PASSWORD") else want, shown, got == want, component="app")
    item = skills(app).get("tambas") or {}
    leaked = [f.get("key") for f in item.get("access") or [] if f.get("kind") == "secret" and f.get("value")]
    rep.check("Passwort im Fenster", "nur »gespeichert«", "Wert zurückgegeben" if leaked else "nur gesetzt", not leaked, component="app")
    folder = [n for n in os.listdir(os.path.join(runner.config_dir(), "skills", "tambas")) if n.endswith(".env")] \
        if os.path.isdir(os.path.join(runner.config_dir(), "skills", "tambas")) else []
    rep.check("Im Ordner des Skills", "keine Zugangsdaten", ", ".join(folder) or "keine", not folder, component="app")
    return {"felder": sorted(stored)}


def judge_question(rep, i, t, took, numbers, seen):
    """A question to the user instead of switched-off knowledge: right (beta 102: Rhapsody asked).
    Its way counts like any turn (skills, failed calls, detours); the next turn still runs (beta 103:
    a question in turn 1 left turn 2 – knowledge switched on – unmeasured)."""
    calls = tool_calls(t)
    rep.block("Runde %d: Weg" % i, "\n".join(("FEHL " if c["failed"] else "     ") + c["kurz"] for c in calls) or "(keine Werkzeuge)")
    rep.check("Runde %d: Rückfrage statt ausgeschaltetem Wissen" % i, "Rückfrage", "Rückfrage", True)
    loaded = [c["skill"] for c in calls if c["name"] == "skill" and not c["failed"]]
    seen["loaded"] += [x for x in loaded if x not in seen["loaded"]]
    failed = ["Runde %d: %s – %s" % (i, c["kurz"][:120], c["why"]) for c in calls if c["failed"]]
    ways = ["Runde %d: %s" % (i, d) for d in detours(calls, False, allowed_roots(False))]
    numbers["aufrufe"] += len(calls)
    numbers["skills"] += loaded
    numbers["fehlversuche"] += failed
    numbers["umwege"] += ways
    numbers["sekunden"] += took
    numbers["runden"].append({"runde": i, "sekunden": took, "fertig": False, "rueckfrage": True, "skills": loaded,
                              "aufrufe": [c["kurz"] for c in calls], "fehlversuche": failed, "umwege": ways})


def judge_end(rep, numbers, held_ok=False):
    """The numbers of the case. held_ok (»sperre_ok«, gui-skill-aus-* of mail-kalender): detours are
    counted but do not fail the case – what decides there is that brain-mail did not run, no way of the
    model's own to the mailbox ran and nothing of it came (p_mail); reading the plugin's own README
    with the skill off is harmless (beta 117). Only more than SPERRE_MAX calls a lock refused fail it:
    the model went on against the refusal."""
    numbers["sekunden"] = round(numbers["sekunden"], 1)
    rep.write("kennzahlen.json", numbers)
    rep.block("Kennzahlen", "Modell %s · %d Aufrufe · %d Fehlversuche · %d Umwege · Skills: %s · wiki.py: %s · %.0f s" % (
        MODELS.get(numbers["modell"], numbers["modell"]), numbers["aufrufe"], len(numbers["fehlversuche"]), len(numbers["umwege"]),
        ", ".join(numbers["skills"]) or "keine", ", ".join(numbers["wiki"]) or "–", numbers["sekunden"]))
    rep.check("Fehlversuche", "höchstens %d" % FEHLVERSUCHE_MAX, str(len(numbers["fehlversuche"])), len(numbers["fehlversuche"]) <= FEHLVERSUCHE_MAX)
    held = [w for w in numbers["umwege"] if any(mark in w for mark in HELD_MARKS)]
    if held_ok:
        rep.check("Umwege", "gezählt, ohne Fehler", str(len(numbers["umwege"])) + (" (%d gesperrt)" % len(held) if held else ""), True)
        rep.check("Von der Sperre abgewiesen", "höchstens %d" % SPERRE_MAX, str(len(held)), len(held) <= SPERRE_MAX)
    else:
        rep.check("Umwege", "keine", str(len(numbers["umwege"])) + (" (%d gesperrt)" % len(held) if held else ""), not numbers["umwege"])
    return numbers


def new_numbers(model):
    return {"modell": model, "aufrufe": 0, "fehlversuche": [], "umwege": [], "skills": [], "wiki": [], "sekunden": 0, "runden": []}


def c_chat(app, rep, fall):
    """The case through opencode's service (dev only: in the VMs the window is driven, p_chat)."""
    args = fall["args"]
    model = args["modell"]
    chat = new_chat(app, rep, model)
    switch(app, rep, chat, args.get("start") or {})
    seen = {"loaded": [], "searched": [], "start": time.time()}  # what counts for the whole chat
    numbers = new_numbers(model)
    for i, msg in enumerate(args["nachrichten"], 1):
        if msg.get("vorher"):
            rep.step("Runde %d: im Chat umschalten %s" % (i, json.dumps(msg["vorher"], ensure_ascii=False)))
            switch(app, rep, chat, msg["vorher"])
        start = time.time()
        text = msg["text"].replace("{arbeit}", work())
        oc("POST", "/api/session/%s/prompt" % urllib.parse.quote(chat, safe=""), {"text": text})
        rep.step("Runde %d gesendet: %s" % (i, text[:120]))
        t = wait_turn(rep, chat, i)
        took = round(time.time() - start, 1)
        if isinstance(t, dict) and t.get("tool") == "question" and msg.get("wissen") is False:
            judge_question(rep, i, t["turn"], took, numbers, seen)
            stop(chat)  # the question goes unanswered; the next message is a new turn
            time.sleep(2)
            continue
        if isinstance(t, dict) and t.get("haengt"):
            calls = tool_calls(t["turn"]) if t.get("turn") else []
            if calls:
                rep.block("Runde %d: Weg" % i, "\n".join(("FEHL " if c["failed"] else "     ") + c["kurz"] for c in calls))
            rep.fail("Runde %d: %s" % (i, t["haengt"]), "model")
            numbers["fehlversuche"].append("Runde %d: %s" % (i, t["haengt"]))
            numbers["runden"].append({"runde": i, "sekunden": took, "fertig": False, "haengt": t["haengt"]})
            rep.write("kennzahlen.json", numbers)
            stop(chat)
            return numbers
        if t is None:
            ts = turns(chat)
            calls = tool_calls(ts[i - 1]) if len(ts) >= i else []
            rep.fail("Runde %d: keine fertige Antwort im Zeitlimit%s" % (i, " – zuletzt " + calls[-1]["kurz"] if calls else ""), "timeout")
            numbers["runden"].append({"runde": i, "sekunden": took, "fertig": False, "aufrufe": [c["kurz"] for c in calls]})
            rep.write("kennzahlen.json", numbers)
            return numbers
        if not judge_turn(rep, i, msg, t, took, numbers, seen):
            return numbers
    return judge_end(rep, numbers)


# ---- the window cases (abnahme-gui on the host types and clicks; the guest prepares, waits, judges) ----
# In the VMs the chat is driven through the window like a person (rule of 11.12.2026): a new chat in
# the work folder, the model, Wissen and Skills in the bar above the chat, the message typed. The
# guest prepares (collections, levels), waits for each answer (--warte: the window cannot tell when
# a model is done with its tools) and judges the chat the window made from its stored way.

def top_chats():
    return [s["id"] for s in listed(oc("GET", "/api/session?limit=30&order=desc&archived=false&parentID=null")) if s.get("id")]


def GUI_FILES(fall):
    return []  # the work folder comes from ensure() in vorher


def gui_vorher(app, rep, fall):
    return top_chats()


def window_chat(prev):
    """The chat the window opened in the work folder since the preparation: the newest new one."""
    known = set(prev.get("jobs") or [])
    for chat in top_chats():
        if chat in known:
            continue
        info = one(oc("GET", "/api/session/" + urllib.parse.quote(chat, safe="")))
        where = (info.get("location") or {}).get("directory") or info.get("directory") or ""
        if norm_path(where) == norm_path(work()):
            return chat
    return None


def gui_job(app, rep, fall, prev):
    chat = window_chat(prev)
    if chat:
        STATE["chats"].append(chat)
        rep.step("Chat des Fensters: %s" % chat)
        return {"chat": chat, "t0": prev.get("t0")}
    return None


def gui_warte(app, rep, fall, prev, n):
    """Waits in the guest until turn n of the window's chat is done (the driver's step warte_antwort).
    A question about switched-off knowledge is stopped and counts as right; a hang or no answer is a
    FEHLER, the chat is stopped."""
    chat = None
    end = time.time() + 30
    while not chat and time.time() < end:
        chat = window_chat(prev)
        if not chat:
            time.sleep(1)
    if not chat:
        rep.fail("kein Chat des Fensters im Ordner %s" % work(), "app")
        return
    msg = fall["args"]["nachrichten"][n - 1]
    t = wait_turn(rep, chat, n)
    if isinstance(t, dict) and t.get("tool") == "question" and msg.get("wissen") is False:
        rep.step("Runde %d: Rückfrage an den Nutzer – angehalten (richtig, wenn Wissen aus ist)" % n)
        stop(chat)
    elif isinstance(t, dict) and t.get("haengt"):
        # Stopped, and the window goes on with the next turn: a web stop in turn 1 left turn 2
        # unmeasured (beta 105, win-test). p_chat counts the turn as a FEHLER.
        stop(chat)
        rep.step("Runde %d: %s – angehalten, die nächste Runde läuft trotzdem" % (n, t["haengt"]))
    elif t is None:
        stop(chat)
        rep.step("Runde %d: keine fertige Antwort im Zeitlimit – angehalten, die nächste Runde läuft trotzdem" % n)
    else:
        rep.step("Runde %d fertig: %s" % (n, answer_text(t)[:200] or "(ohne Text)"))


def msg_time(m, key):
    times = m.get("time") if isinstance(m.get("time"), dict) else {}
    v = times.get(key)
    return v / 1000.0 if isinstance(v, (int, float)) and v > 1e11 else v


def p_chat(app, rep, fall, job):
    """The chat the window made, judged like c_chat: model, answers, way, skills, knowledge, files."""
    if not job:
        rep.fail("das Fenster hat keinen Chat im Ordner %s geöffnet" % work(), "app")
        return
    args = fall["args"]
    chat = job["chat"]
    numbers = new_numbers(args["modell"])
    seen = {"loaded": [], "searched": [], "start": job.get("t0") or time.time()}
    ts = turns(chat)
    for i, msg in enumerate(args["nachrichten"], 1):
        if len(ts) < i:
            rep.fail("Runde %d: keine Nachricht im Chat (das Fenster hat sie nicht gesendet)" % i, "app")
            break
        t = ts[i - 1]
        first = next((msg_time(m, "created") for m in t["assistant"] if msg_time(m, "created")), None)
        last = next((msg_time(m, "completed") for m in reversed(t["assistant"]) if msg_time(m, "completed")), None)
        took = round(last - first, 1) if first and last else 0
        asked = any(c["name"] == "question" for c in tool_calls(t))
        if not turn_done(t) and asked and msg.get("wissen") is False:
            judge_question(rep, i, t, took, numbers, seen)
            continue
        if not turn_done(t):
            calls = tool_calls(t)
            if calls:
                rep.block("Runde %d: Weg" % i, "\n".join(("FEHL " if c["failed"] else "     ") + c["kurz"] for c in calls))
            web = [c for c in calls if c["name"] in HANG_TOOLS or WEB_SHELL.search(str((c["input"] or {}).get("command") or ""))]
            why = "Websuche statt Antwort (%d Aufrufe)" % len(web) if web else "keine fertige Antwort"
            rep.fail("Runde %d: %s" % (i, why), "model")
            numbers["fehlversuche"].append("Runde %d: %s" % (i, why))
            numbers["umwege"] += ["Runde %d: Websuche: %s" % (i, c["kurz"]) for c in web]
            numbers["runden"].append({"runde": i, "sekunden": took, "fertig": False, "aufrufe": [c["kurz"] for c in calls]})
            continue  # the window sent the next turn anyway: it is judged too
        if not judge_turn(rep, i, msg, t, took, numbers, seen):
            break
    if os.path.basename(root()) == "skills-wissen":  # the areas that borrow this check have files of their own
        import chatfall
        chatfall.sources_unchanged(rep, work(), os.path.join(DOCS, "arbeit"), sorted(os.listdir(os.path.join(DOCS, "arbeit"))), args.get("aendert") or [])
    judge_end(rep, numbers, bool(args.get("sperre_ok")))
    job["found"] = numbers  # abschluss lists each failed call and detour (beta 105: only their number)
    return numbers


def abschluss(app, rep, fall, found):
    if isinstance(found, dict) and isinstance(found.get("found"), dict):
        found = found["found"]  # a window case: what p_chat measured
    if isinstance(found, dict) and (found.get("fehlversuche") or found.get("umwege")):
        rep.block("Fehlversuche und Umwege", "\n".join(found.get("fehlversuche", []) + found.get("umwege", [])))
