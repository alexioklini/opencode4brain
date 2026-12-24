#!/usr/bin/env python3
"""Unit tests of opencode4brain into the router's page »Tests«, with the catalogue of every
predefined test and the acceptance protocol.

    python3 tools/testbericht.py                          every suite, then the run, the catalogue and
                                                          abnahme/protokoll.md to the router
    python3 tools/testbericht.py --suiten setup,wiki      only these (--liste names them)
    python3 tools/testbericht.py --nur-katalog            catalogue and protocol only, no tests
    python3 tools/testbericht.py --gruppe Abnahme --stand 112
                                                          the release check from the router's group
                                                          »Abnahme«: the router builds the plan »Abnahme ·
                                                          Beta 112« from the group's suites (router >=
                                                          0.1.297), then the group's unit suites run live
                                                          in it; --nur-plan only announces. --stand goes
                                                          with the unit run (router >= 0.1.299 counts it
                                                          only for the plans of that beta)
    python3 tools/testbericht.py --plan "Kurze Abnahme Beta 111" --stand 111
                                                          announce the release check from bereiche.json
                                                          (every -kurz area on every VM, all unit suites)
    python3 tools/testbericht.py --abbrechen 11 --grund "ersetzt durch Beta 126"
                                                          end an own plan: »abgebrochen« (--abschliessen
                                                          11: »abgeschlossen«); the reason shows beside
                                                          it (router >= 0.1.300)
    python3 tools/testbericht.py --trocken [--json f]     run and summarise, send nothing
    --schluessel <ordner>  (or TESTBERICHT_ORDNER)        llmrouter.url, llmrouter.key, nutzer.key;
                                                          default ~/.config/opencode (this machine's)

The router takes it only from a user an admin allowed to report tests (router: Nutzer → »Darf
Testergebnisse melden«). The keys are read from files, never taken from the command line, never
printed. Exit code: 0 all passed and sent, 1 a test failed, 3 the router got nothing.
Python's standard library only.
"""
import argparse
import glob
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TIMEOUT_S = 60 * 30          # one suite
OUTPUT_MAX = 20000           # output kept for a failed test

# Testsuiten: the areas of the acceptance (abnahme/bereiche.json) and those only unit tests have.
AREA_NAMES = {
    "uebersetzungen": "Übersetzungen", "pii-modus": "PII", "wissen": "Wissen",
    "skills-wissen": "Skills und Wissen im Chat", "agenten": "Agenten und Ansichten",
    "skills": "Skills und Konnektoren", "office": "Office und PDF", "setup": "Brain Setup",
    "abnahme": "Abnahme-Werkzeug", "plugin": "Plugin opencode4brain", "mail-kalender": "Mail und Kalender", "tambas": "TAMBAS",
    "last": "Mail und Kalender unter Last", "ansichten": "Ansichten und KI-Applikationen", "sperren": "Sperren und Selbstschutz",
}
UNIT_ONLY = {
    "agenten": "Agenten, KI-Applikationen, Ansichten, Teilen und zentrale Läufe",
    "skills": "Fähigkeiten, Skill-Stufen, Konnektoren, Erklärvideos",
    "office": "Office- und PDF-Dateien lesen, ändern und gestalten",
    "setup": "Einrichtung, Aktualisierung, Fenster und Chat von Brain Setup",
    "abnahme": "Die Abnahme selbst: Fälle, Berichte, Aufräumen, GUI-Treiber, Freigabe-Sperre",
    "plugin": "Das Plugin im Terminal und in der Desktop-App: PII-Schutz, Feedback, Oberfläche",
    "mail-kalender": "Eigene Mails und Termine lesen und schreiben: Outlook, Apple Mail und Kalender, Microsoft 365; Plugin und Programm",
    "tambas": "Kernbank TAMBAS lesen: Plugin mit dem Skill und der zentrale Konnektor",
}

# Brain Setup's Go tests by the file they live in.
SETUP_FILES = [(r"^uebersetzungen", "uebersetzungen"), (r"^wissen", "wissen"), (r"^pii", "pii-modus"),
               (r"^(agent|agents|board|local_agents|channel_agent|runner)", "agenten"),
               (r"^faehigkeiten", "skills")]


def python_of(*candidates):
    for path in candidates:
        path = os.path.expanduser(path)
        if os.path.isfile(path):
            return path
    return sys.executable


def env_python(name):
    base = os.path.join(os.path.expanduser("~"), ".config", "opencode", "python-env")
    if os.name == "nt":
        base = os.path.join(os.environ.get("APPDATA", ""), "opencode", "python-env")
    sub = os.path.join("Scripts", "python.exe") if os.name == "nt" else os.path.join("bin", "python")
    return python_of(os.path.join(base, name, "venv", sub) if name else os.path.join(base, "venv", sub))


def node_files(folder):
    return sorted(glob.glob(os.path.join(ROOT, folder, "*.test.mjs")))


# A job runs one command and gives every test its suite and area. kind: go | unittest | tap.
JOBS = [
    {"id": "setup", "title": "Brain Setup", "lang": "Go", "kind": "go", "cwd": "setup",
     "cmd": ["go", "test", "-json", "-count=1", "./..."], "env": {"BRAIN_SETUP_NO_AGENT": "1"},
     "suites": "setup"},
    {"id": "abnahme-go", "title": "Abnahme: GUI-Treiber", "lang": "Go", "kind": "go", "cwd": "abnahme",
     "cmd": ["go", "test", "-json", "-count=1", "./..."], "area": "abnahme"},
    {"id": "abnahme-python", "title": "Abnahme: Fälle, Berichte, Aufräumen", "lang": "Python", "kind": "unittest",
     "cmd": [sys.executable, "-m", "unittest", "discover", "-s", "abnahme/test", "-v"], "area": "abnahme"},
    {"id": "plugin", "title": "Plugin opencode4brain", "lang": "Node", "kind": "tap", "files": "test",
     "by_file": {"abnahme-gate": "abnahme", "office": "office", "app-pii": "pii-modus"}, "area": "plugin"},
    {"id": "office-python", "title": "Office: doc2md und mkdoc", "lang": "Python", "kind": "unittest",
     "cmd": [env_python(""), "-m", "unittest", "-v", "test/test_doc2md.py", "test/test_mkdoc.py"], "area": "office"},
    {"id": "wiki", "title": "Wiki und Wissen (Node)", "lang": "Node", "kind": "tap", "files": "wiki/test", "area": "wissen"},
    {"id": "wiki-python", "title": "Wiki und Wissen (Python)", "lang": "Python", "kind": "unittest", "cwd": "wiki",
     "cmd": [sys.executable, "-m", "unittest", "discover", "-s", "test", "-p", "test_*.py", "-v"], "area": "wissen"},
    {"id": "konnektoren", "title": "Konnektoren", "lang": "Node", "kind": "tap", "files": "konnektoren/test", "area": "skills"},
    {"id": "make-it-click", "title": "Erklären (make-it-click)", "lang": "Node", "kind": "tap", "files": "make-it-click/test",
     "area": "skills"},
    {"id": "ansichten", "title": "Ansichten (Node)", "lang": "Node", "kind": "tap", "files": "ansichten/test", "area": "agenten"},
    {"id": "ansichten-python", "title": "Ansichten (Python)", "lang": "Python", "kind": "unittest", "cwd": "ansichten",
     "cmd": [sys.executable, "-m", "unittest", "discover", "-s", "test", "-p", "test_*.py", "-v"], "area": "agenten"},
    {"id": "uebersetzungen", "title": "Übersetzungen (Node)", "lang": "Node", "kind": "tap", "files": "uebersetzungen/test",
     "area": "uebersetzungen"},
    {"id": "uebersetzungen-python", "title": "Übersetzungen (Python)", "lang": "Python", "kind": "unittest",
     "cwd": "uebersetzungen", "cmd": [env_python("uebersetzungen"), "-m", "unittest", "discover", "-s", "test", "-p",
                                      "test_*.py", "-v"], "area": "uebersetzungen"},
    {"id": "mail-kalender", "title": "Mail und Kalender (Node)", "lang": "Node", "kind": "tap", "files": "mail-kalender/test",
     "area": "mail-kalender"},
    {"id": "mail-kalender-go", "title": "Mail und Kalender: Programm brain-mail", "lang": "Go", "kind": "go",
     "cwd": "mail-kalender/brain-mail", "cmd": ["go", "test", "-json", "-count=1", "./..."], "area": "mail-kalender"},
    {"id": "tambas", "title": "TAMBAS: Plugin und Skill (Node)", "lang": "Node", "kind": "tap", "files": "tambas/test", "area": "tambas"},
    {"id": "tambas-konnektor", "title": "TAMBAS: zentraler Konnektor", "lang": "Go", "kind": "go", "cwd": "tambas-konnektor",
     "cmd": ["go", "test", "-json", "-count=1", "./..."], "area": "tambas"},
    # the PII service (Presidio) with its own virtual environment (pii-vault/README.md, »Tests«)
    {"id": "pii-vault", "title": "PII-Dienst (pii-vault)", "lang": "Python", "kind": "pytest", "cwd": "pii-vault",
     "python": os.path.join(ROOT, "pii-vault", ".venv", "Scripts" if os.name == "nt" else "bin",
                            "python.exe" if os.name == "nt" else "python"),
     "args": ["-m", "pytest", "tests", "-q", "-p", "no:cacheprovider"], "area": "pii-modus"},
]


# ---- parsers -----------------------------------------------------------------------------------

def _test(name, status, seconds=None, output="", reason=""):
    test = {"name": name, "status": status, "seconds": None if seconds is None else round(float(seconds), 3),
            "output": output[-OUTPUT_MAX:] if status == "failed" else ""}
    if status == "skipped" and reason:
        test["reason"] = reason[:300]      # why it did not run here (router >= 0.1.298 shows it)
    return test


_GO_LOCATION = re.compile(r"^\s*[\w./-]+\.go:\d+: ")


def go_skip_reason(lines):
    """The message of t.Skip(…) in a test's output: the last line that is not a RUN/SKIP/PAUSE/CONT
    marker, without its »file.go:12: « prefix."""
    for line in reversed("".join(lines).splitlines()):
        text = line.strip()
        if not text or text.startswith(("=== ", "--- SKIP", "--- PASS", "--- FAIL")):
            continue
        return _GO_LOCATION.sub("", line).strip()
    return ""


def parse_go(stdout):
    """`go test -json`: top-level tests with their status, time and output (subtests in it); a
    package that failed without a failed test (it did not build) is a test of its own."""
    tests, outputs, package_out, failed_packages = {}, {}, {}, []
    for raw in stdout.splitlines():
        try:
            ev = json.loads(raw)
        except ValueError:
            continue
        pkg, name, action = ev.get("Package", ""), ev.get("Test", ""), ev.get("Action")
        if name:
            key = (pkg, name.split("/")[0])
            if action == "output":
                outputs.setdefault(key, []).append(ev.get("Output", ""))
            elif action in ("pass", "fail", "skip") and "/" not in name:
                tests[key] = {"pass": "ok", "fail": "failed", "skip": "skipped"}[action], ev.get("Elapsed")
        else:
            if action == "output":
                package_out.setdefault(pkg, []).append(ev.get("Output", ""))
            elif action == "fail":
                failed_packages.append(pkg)
    found = [(pkg, _test(name, status, seconds, "".join(outputs.get((pkg, name), [])),
                         go_skip_reason(outputs.get((pkg, name), [])) if status == "skipped" else ""))
             for (pkg, name), (status, seconds) in tests.items()]
    for pkg in failed_packages:
        if not any(p == pkg and t["status"] == "failed" for p, t in found):
            found.append((pkg, _test("(Paket %s)" % pkg, "failed", None, "".join(package_out.get(pkg, [])))))
    return found


_UNIT_START = re.compile(r"^(\w+) \(([\w.]+)\)")
# the result follows » ... « or, when the test printed something first, stands on a line of its own
_UNIT_RESULT = re.compile(r"(?:^| \.\.\. )(ok|FAIL|ERROR|skipped.*|expected failure|unexpected success)$")
_UNIT_SECTION = re.compile(r"^(FAIL|ERROR): (\w+) \(([\w.]+)\)")


def parse_unittest(text):
    """`python -m unittest -v` (stderr): one result per test, the traceback of each failure."""
    results, order, current, reasons = {}, [], None, {}
    for line in text.splitlines():
        start = _UNIT_START.match(line)
        if start:
            current = start.group(2)
        found = _UNIT_RESULT.search(line)
        if found and current:
            word = found.group(1)
            status = {"ok": "ok", "FAIL": "failed", "ERROR": "failed", "expected failure": "ok",
                      "unexpected success": "failed"}.get(word, "skipped" if word.startswith("skipped") else "failed")
            if current not in results:
                order.append(current)
            results[current] = status
            why = re.match(r"skipped '(.*)'$", word)
            if why:
                reasons[current] = why.group(1)
            current = None
    # the sections after the run: "=====", "FAIL: name (id)", "-----", traceback, until the next
    # "=====" or the "-----" before "Ran N tests"
    outputs, section, buf = {}, None, []
    for line in text.splitlines():
        head = _UNIT_SECTION.match(line)
        if head:
            section, buf = head.group(3), []
            if section not in results:
                order.append(section)
                results[section] = "failed"
            continue
        if section is None:
            continue
        if line.startswith("=" * 70) or line.startswith("Ran "):
            while buf and (not buf[-1].strip() or buf[-1].startswith("-" * 70)):
                buf.pop()
            if buf and buf[0].startswith("-" * 70):
                buf = buf[1:]
            outputs[section] = "\n".join(buf).strip()
            section, buf = None, []
            continue
        buf.append(line)
    return [(name.split(".")[0], _test(name, results[name], None, outputs.get(name, ""), reasons.get(name, "")))
            for name in order]


_TAP_POINT = re.compile(r"^(not ok|ok) \d+ - (.*?)(?: # (SKIP|TODO)\b ?(.*))?$")


def parse_tap(text):
    """`node --test --test-reporter=tap`: the top-level tests, their time and, when failed, the
    YAML block with the error."""
    found, last, block = [], None, None
    for line in text.splitlines():
        point = _TAP_POINT.match(line)
        if point:
            status = "skipped" if point.group(3) else ("failed" if point.group(1) == "not ok" else "ok")
            last = _test(point.group(2), status, reason=(point.group(4) or "").strip() if status == "skipped" else "")
            last["_lines"] = []
            found.append(last)
            block = None
            continue
        if last is None:
            continue
        if line == "  ---":
            block = []
            continue
        if block is not None:
            if line == "  ...":
                duration = re.search(r"^\s*duration_ms: ([\d.]+)", "\n".join(block), re.M)
                if duration:
                    last["seconds"] = round(float(duration.group(1)) / 1000, 3)
                if last["status"] == "failed":
                    last["output"] = "\n".join(l[2:] for l in block)[-OUTPUT_MAX:]
                block, last = None, None
                continue
            block.append(line)
    for t in found:
        t.pop("_lines", None)
    return found


def parse_junit(path):
    """pytest's --junitxml file: one test per testcase, »module: name«, the failure text, the
    reason of a skip."""
    import xml.etree.ElementTree as ET
    try:
        root = ET.parse(path).getroot()
    except (OSError, ET.ParseError):
        return []
    found = []
    for case in root.iter("testcase"):
        module = (case.get("classname") or "").split(".")[-1]
        name = "%s: %s" % (module, case.get("name", "")) if module else case.get("name", "")
        status, output, reason = "ok", "", ""
        for child in case:
            if child.tag in ("failure", "error"):
                status = "failed"
                output = ((child.get("message") or "") + "\n" + (child.text or "")).strip()
            elif child.tag == "skipped" and status != "failed":
                status, reason = "skipped", (child.get("message") or "").strip()
        try:
            seconds = float(case.get("time")) if case.get("time") else None
        except ValueError:
            seconds = None
        found.append(_test(name, status, seconds, output, reason))
    return found


# ---- running -----------------------------------------------------------------------------------

def setup_area(test_name, index):
    file = index.get(test_name, "")
    for pattern, area in SETUP_FILES:
        if re.search(pattern, file):
            return area
    return "setup"


def setup_index():
    """Test name → the file it is defined in (Brain Setup's tests by area)."""
    index = {}
    for path in glob.glob(os.path.join(ROOT, "setup", "*_test.go")):
        with open(path, encoding="utf-8") as f:
            for name in re.findall(r"^func (Test\w+)\(", f.read(), re.M):
                index[name] = os.path.basename(path)
    return index


def run_command(cmd, cwd, env=None):
    """(exit code, stdout, stderr); exit code None when the program is missing or ran too long."""
    try:
        res = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, encoding="utf-8", errors="replace",
                             timeout=TIMEOUT_S, env=dict(os.environ, **(env or {})))
        return res.returncode, res.stdout, res.stderr
    except FileNotFoundError as error:
        return None, "", "nicht gefunden: %s" % error.filename
    except subprocess.TimeoutExpired:
        return None, "", "länger als %d Minuten" % (TIMEOUT_S // 60)


def venv_python(path):
    """A virtual environment's Python in this checkout or, from a git worktree, in the main checkout
    (the environment is not in git); None when neither has it."""
    if os.path.isfile(path):
        return path
    common = git("rev-parse", "--path-format=absolute", "--git-common-dir")
    if common:
        main = os.path.dirname(common)
        other = os.path.join(main, os.path.relpath(path, ROOT))
        if os.path.normcase(main) != os.path.normcase(ROOT) and os.path.isfile(other):
            return other
    return None


def run_job(job):
    """The suites of one job: {suite: {"area", "tests"}}, and a note when it could not run."""
    cwd = os.path.join(ROOT, job.get("cwd", ""))
    suites = {}

    def add(suite, area, test):
        suites.setdefault(suite, {"area": area, "tests": []})["tests"].append(test)

    if job["kind"] == "tap":
        files = node_files(job["files"])
        if not files:
            return suites, "keine Testdateien"
        if not shutil.which("node"):
            return suites, "node nicht gefunden"
        for path in files:
            stem = os.path.basename(path)[:-len(".test.mjs")]
            area = job.get("by_file", {}).get(stem, job["area"])
            suite = job["id"] if area == job["area"] else "%s-%s" % (job["id"], area)
            code, out, err = run_command(["node", "--test", "--test-reporter=tap", path], ROOT)
            tests = parse_tap(out)
            if not tests and code:
                tests = [_test(os.path.basename(path), "failed", None, (out + err)[-OUTPUT_MAX:])]
            for t in tests:
                t["name"] = "%s: %s" % (stem, t["name"])
                add(suite, area, t)
        return suites, ""
    if job["kind"] == "pytest":
        python = venv_python(job["python"])
        if not python:
            return suites, "%s fehlt (%s/README.md, Tests)" % (os.path.relpath(job["python"], ROOT), job["cwd"])
        import tempfile
        fd, junit = tempfile.mkstemp(suffix=".xml", prefix="testbericht-")
        os.close(fd)
        try:
            code, out, err = run_command([python] + job["args"] + ["--junitxml", junit], cwd, job.get("env"))
            if code is None:
                return suites, err
            for t in parse_junit(junit):
                add(job["id"], job["area"], t)
        finally:
            os.remove(junit)
        if not suites and code:
            add(job["id"], job["area"], _test("(Aufruf)", "failed", None, (out + err)[-OUTPUT_MAX:]))
        return suites, ""
    code, out, err = run_command(job["cmd"], cwd, job.get("env"))
    if code is None:
        return suites, err
    if job["kind"] == "go":
        index = setup_index() if job.get("suites") == "setup" else {}
        for pkg, t in parse_go(out):
            if job.get("suites") == "setup":
                area = setup_area(t["name"], index)
                add("setup" if area == "setup" else "setup-" + area, area, t)
            else:
                add(job["id"], job["area"], t)
        if not suites and code:
            add(job["id"], job.get("area", "setup"), _test("(Aufruf)", "failed", None, (out + err)[-OUTPUT_MAX:]))
    else:
        tests = parse_unittest(err + "\n" + out)
        for module, t in tests:
            add(job["id"], job["area"], t)
        if not tests and code:
            add(job["id"], job["area"], _test("(Aufruf)", "failed", None, (out + err)[-OUTPUT_MAX:]))
    return suites, ""


# ---- what goes to the router -------------------------------------------------------------------

def catalog():
    """Areas, every acceptance case and the unit suites, as the router keeps them."""
    with open(os.path.join(ROOT, "abnahme", "bereiche.json"), encoding="utf-8") as f:
        areas_file = json.load(f)
    areas, cases = {}, []
    # Two suites per area (2026-12-11): the full one, for work on a feature, and »<area>-kurz«, the
    # short acceptance (bereiche.json »kurz«, about 1 h a VM in all) that --promote stable asks for.
    for area, info in areas_file["bereiche"].items():
        name = AREA_NAMES.get(area, info.get("titel", area).split(":")[0])
        short = info.get("kurz") or []
        areas[area] = {"name": name, "title": info.get("titel", ""),
                       "release": not short and info.get("freigabe", True) is not False, "kinds": ["e2e"]}
        if short:
            areas[area + "-kurz"] = {"name": name + " (kurz)", "release": True, "kinds": ["e2e"],
                                     "title": "Kurze Abnahme vor einem Release: %d Fälle aus »%s«" % (len(short), name)}
        with open(os.path.join(ROOT, "abnahme", area, "faelle.json"), encoding="utf-8") as f:
            listed = json.load(f)["faelle"]
        for suite, chosen in ((area, listed), (area + "-kurz", [c for c in listed if c["id"] in short])):
            for case in chosen:
                cases.append({"area": suite, "id": case["id"], "title": case.get("title", ""),
                              "expected": case.get("expected", ""), "platforms": case.get("platforms", "both"),
                              "limit_s": case.get("limit_s", 0), "gui": case.get("code") == "gui",
                              "requires": case.get("requires", []), "known": case.get("bekannt") or {}})
    units = []
    for job in JOBS:
        for name, area in job_suites(job):
            title = job["title"] if name == job["id"] else "%s: %s" % (job["title"], AREA_NAMES.get(area, area))
            units.append({"name": name, "area": area, "title": title, "lang": job["lang"]})
            areas.setdefault(area, {"name": AREA_NAMES.get(area, area), "title": UNIT_ONLY.get(area, ""), "release": True,
                                    "kinds": []})
            if "unit" not in areas[area]["kinds"]:
                areas[area]["kinds"].append("unit")
    return {"vms": areas_file.get("vms", []), "areas": areas, "cases": cases, "units": units}


def plan_items(full=False):
    """What a release check runs: every acceptance area (short or full) on every VM, then the unit suites."""
    with open(os.path.join(ROOT, "abnahme", "bereiche.json"), encoding="utf-8") as f:
        areas_file = json.load(f)
    items = []
    for vm in areas_file.get("vms", []):
        for area, info in areas_file.get("bereiche", {}).items():
            if not full and not info.get("kurz"):
                continue   # no short run (e.g. last): only in the full one
            items.append({"kind": "e2e", "ref": area if full else area + "-kurz", "vm": vm})
    items += [{"kind": "unit", "ref": name, "vm": ""} for job in JOBS for name, _ in job_suites(job)]
    return items


def job_suites(job):
    """The unit suites a job reports, as (name, area)."""
    if job.get("suites") == "setup":
        return [("setup-" + a, a) for _, a in SETUP_FILES] + [("setup", "setup")]
    if job["kind"] == "tap":
        return [(job["id"], job["area"])] + [("%s-%s" % (job["id"], a), a) for a in job.get("by_file", {}).values()]
    return [(job["id"], job["area"])]


def protocol_rows(path=None, skipped=None):
    """The rows of abnahme/protokoll.md: date, serial, VM, area, result, session, note. A row whose
    serial the router does not take (»191/192«) is left out and put into `skipped`: the router refuses
    the whole upload for one such row (seen with Beta 294 to 296)."""
    path = path or os.path.join(ROOT, "abnahme", "protokoll.md")
    rows = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            if not re.match(r"^\|\s*\d{4}-\d{2}-\d{2}\s*\|", line):
                continue
            cells = [c.strip() for c in line.strip().strip("|").split("|")]
            if len(cells) < 6:
                continue
            if not re.match(r"^[A-Za-z0-9][A-Za-z0-9._ -]{0,99}$", cells[2]):
                continue  # a release without acceptance (VM »–«) is no result of a VM
            if not re.match(r"^[a-z0-9][a-z0-9-]{0,99}$", cells[3]):
                continue  # an area written by hand (»a,b«, »x (von Hand)«): the router takes plain names only
            if not re.match(r"^[A-Za-z0-9._-]{1,40}$", cells[1]):
                if skipped is not None:
                    skipped.append("%s · %s · %s" % (cells[0], cells[1], cells[3]))
                continue
            note = " | ".join(cells[6:]).strip()
            rows.append({"day": cells[0], "serial": cells[1], "vm": cells[2], "area": cells[3], "result": cells[4],
                         "session": cells[5], "note": "" if note in ("–", "-") else note})
    return rows


def git(*args):
    try:
        return subprocess.run(["git", *args], cwd=ROOT, capture_output=True, text=True, timeout=20).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        return ""


def versions():
    out = {"python": sys.version.split()[0]}
    for name, cmd in (("go", ["go", "version"]), ("node", ["node", "--version"])):
        code, text, _ = run_command(cmd, ROOT) if shutil.which(cmd[0]) else (None, "", "")
        if text:
            out[name] = text.strip().replace("go version ", "")
    if git("status", "--porcelain"):
        out["geaendert"] = True
    return out


class Router:
    """The router with this machine's (or the given folder's) keys; nothing of them is printed."""

    def __init__(self, folder):
        def read(name):
            try:
                with open(os.path.join(folder, name), encoding="utf-8") as f:
                    return f.read().strip()
            except OSError:
                return ""
        self.url = read("llmrouter.url").rstrip("/")
        if self.url.endswith("/v1"):
            self.url = self.url[:-3]
        self._key, self._user = read("llmrouter.key"), read("nutzer.key")

    def ready(self):
        return bool(self.url and self._key and self._user)

    def hide(self, text):
        for secret in (self._key, self._user):
            if secret:
                text = text.replace(secret, "[…]")
        return text

    def send(self, method, path, body=None):
        data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
        req = urllib.request.Request(self.url + path, data=data, method=method, headers={
            "Authorization": "Bearer " + self._key, "x-user-token": self._user, "Content-Type": "application/json",
            "User-Agent": "testbericht"})
        try:
            with urllib.request.urlopen(req, timeout=60) as res:
                return json.loads(res.read().decode("utf-8") or "null")
        except urllib.error.HTTPError as error:
            try:
                message = (json.loads(error.read().decode("utf-8")).get("error") or {}).get("message", "")
            except (ValueError, AttributeError):
                message = ""
            raise RuntimeError(self.hide("Router antwortet %d%s" % (error.code, " – " + message if message else "")))
        except (urllib.error.URLError, OSError) as error:
            raise RuntimeError(self.hide("Router nicht erreichbar (%s)" % getattr(error, "reason", error)))


def unit_refs(answer):
    """The unit suites of the router's plan answer; None when it names no items (router < 0.1.297)."""
    items = answer.get("items") if isinstance(answer, dict) else None
    if not isinstance(items, list):
        return None
    return [i["ref"] for i in items if isinstance(i, dict) and i.get("kind") == "unit" and i.get("ref")]


class Live:
    """Unit tests on the router's page while they run: the plan and the run announced first,
    then each job's suites as the job ends. A router that refuses leaves the end to send all at once.
    With `plan` (a plan already announced, e.g. from a group) no own plan is made and that one is
    not finished: its other suites run elsewhere. Without, the unit suites of the router's answer
    to the own plan are the ones announced for the run, when it names them."""

    def __init__(self, router, head, planned, plan=None, if_complete=False):
        self.router, self.head, self.planned = router, head, list(planned)
        self.run, self.plan, self.sent = None, plan, set()
        self.own_plan = plan is None
        # a router that ends a plan only on request (>= 0.1.298) says so in its answer; then the
        # group's plan is ended here when these unit tests brought its last results
        self.if_complete = bool(if_complete)

    def start(self):
        if self.own_plan:
            try:
                answer = self.router.send("POST", "/v1/tests/plans", {
                    "label": "Unit-Tests %s" % (self.head["commit"] or self.head["host"]),
                    "serial": self.head.get("serial", ""),
                    "items": [{"kind": "unit", "ref": name, "vm": ""} for name in self.planned]})
                self.plan = answer["plan"]
                refs = unit_refs(answer)
                if refs:
                    self.planned = [name for name in refs if name in self.planned]
            except (RuntimeError, KeyError, TypeError) as error:
                print("Plan nicht gesendet: %s" % error)
        try:
            self.run = self.router.send("POST", "/v1/tests/units", dict(
                self.head, suites=[], planned_suites=self.planned))["run"]
        except (RuntimeError, KeyError, TypeError) as error:
            print("Lauf nicht angekündigt (die Ergebnisse gehen am Ende): %s" % error)

    def suites(self, found):
        if not self.run or not found:
            return
        try:
            self.router.send("POST", "/v1/tests/units", dict(self.head, run=self.run, suites=[
                {"name": n, "area": s["area"], "tests": s["tests"]} for n, s in sorted(found.items())]))
            self.sent |= set(found)
        except RuntimeError as error:
            print("Zwischenstand nicht gesendet (folgt am Ende): %s" % error)

    def finish(self, report):
        lost = []
        rest = [s for s in report["suites"] if s["name"] not in self.sent]
        try:
            res = self.router.send("POST", "/v1/tests/units", dict(self.head, run=self.run, suites=rest, final=True))
            print("Unit-Tests gesendet: Lauf %s, %d Tests" % (self.run, res.get("total", res.get("tests", 0))))
        except RuntimeError as error:
            lost.append("Unit-Tests: %s" % error)
        if self.plan and self.own_plan:
            try:
                self.router.send("POST", "/v1/tests/plans/%s/finish" % self.plan, {"status": "done"})
            except RuntimeError as error:
                lost.append("Plan: %s" % error)
        elif self.plan and self.if_complete:
            try:
                answer = self.router.send("POST", "/v1/tests/plans/%s/finish" % self.plan,
                                          {"status": "done", "if_complete": True})
                if (answer or {}).get("status") == "done":
                    print("Plan %s abgeschlossen: alle Einträge haben ein Ergebnis" % self.plan)
                else:
                    print("Plan %s bleibt offen: es fehlen noch Ergebnisse" % self.plan)
            except RuntimeError as error:
                print("Plan nicht abgeschlossen: %s" % error)
        return lost


def group_plan(router, group, serial, full=False):
    """The plan from the router's group: (answer, unit suites) or (None, message). A router before
    0.1.297 does not know groups in plans: then the plan comes from bereiche.json, with a note."""
    try:
        answer = router.send("POST", "/v1/tests/plans", {"group": group, "serial": serial})
        refs = unit_refs(answer)
        if refs is not None and answer.get("plan"):
            return answer, refs
        old = "der Router nennt keine Einträge"
    except RuntimeError as error:
        text = str(error)
        if "404" in text:
            try:
                names = [g["name"] for g in router.send("GET", "/v1/tests/groups").get("items", [])]
            except (RuntimeError, AttributeError, KeyError, TypeError):
                names = None
            if names:
                hint = " (vorhanden: %s)" % ", ".join(names)
            elif names is not None:
                hint = " – erst auf der Seite »Tests« anlegen"
            else:
                hint = ""
            return None, "Gruppe »%s« gibt es im Router nicht%s" % (group, hint)
        if "items fehlt" not in text:
            return None, "Plan nicht gesendet: %s" % text
        old = "Router vor 0.1.297"
    print("Hinweis: %s – Plan stattdessen aus abnahme/bereiche.json" % old)
    items = plan_items(full=full)
    try:
        answer = router.send("POST", "/v1/tests/plans", {"label": ("%s · Beta %s" % (group, serial))[:120],
                                                         "serial": serial, "items": items})
    except RuntimeError as error:
        return None, "Plan nicht gesendet: %s" % error
    answer = dict(answer or {}, items=items)
    return answer, [i["ref"] for i in items if i["kind"] == "unit"]


def end_plan(router, plan, status, reason="", dry=False):
    """End one plan of this reporter: »abgebrochen« (aborted) or »abgeschlossen« (done), with a
    reason (router >= 0.1.300 shows it beside the plan; an older one ignores it). Exit 0 when the
    plan is ended (also when it already was), 2 for a plan that is no number, 3 when the router
    refuses or cannot be reached (404: not this reporter's plan or none)."""
    word = "abgebrochen" if status == "aborted" else "abgeschlossen"
    if not re.fullmatch(r"\d{1,9}", str(plan).strip()):
        print("Plan muss eine Nummer sein (z. B. 11)")
        return 2
    plan = str(plan).strip()
    if dry:
        print("Nichts gesendet (--trocken): Plan %s würde %s%s" % (plan, word, " – " + reason if reason else ""))
        return 0
    body = {"status": status}
    if reason:
        body["reason"] = reason[:200]
    try:
        answer = router.send("POST", "/v1/tests/plans/%s/finish" % plan, body) or {}
    except RuntimeError as error:
        print("Plan %s nicht beendet: %s" % (plan, error))
        return 3
    now = answer.get("status")
    if now == status:
        print("Plan %s %s%s" % (plan, word, " – " + reason if reason else ""))
    else:
        print("Plan %s war schon beendet (%s)" % (plan, "abgebrochen" if now == "aborted" else "abgeschlossen" if now == "done" else now))
    return 0


def summary(suites):
    lines, failed = [], 0
    for name in sorted(suites):
        tests = suites[name]["tests"]
        count = {s: sum(1 for t in tests if t["status"] == s) for s in ("ok", "failed", "skipped")}
        failed += count["failed"]
        lines.append("%-34s %4d ok  %3d fehlgeschlagen  %3d übersprungen" % (name, count["ok"], count["failed"], count["skipped"]))
        for t in tests:
            if t["status"] == "failed":
                lines.append("    FEHLER %s" % t["name"])
    return lines, failed


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace", line_buffering=True)
        except (AttributeError, ValueError):
            pass
    p = argparse.ArgumentParser(description="Unit-Tests, Katalog und Protokoll an die Seite »Tests« des Routers")
    p.add_argument("--suiten", default="", help="nur diese (Kennungen aus --liste, durch Komma getrennt)")
    p.add_argument("--liste", action="store_true", help="die Suiten zeigen")
    p.add_argument("--nur-katalog", action="store_true", help="nur Katalog und Protokoll senden, keine Tests")
    p.add_argument("--trocken", action="store_true", help="nichts senden")
    p.add_argument("--gruppe", default="", metavar="NAME",
                   help="Plan aus dieser Gruppe des Routers (z. B. Abnahme), dann ihre Unit-Suiten live darin")
    p.add_argument("--gruppe-zeigen", default="", metavar="NAME",
                   help="die Testsuiten der Router-Gruppe als JSON (was die Abnahme ausführt und --promote stable verlangt)")
    p.add_argument("--nur-plan", action="store_true", help="mit --gruppe: nur ankündigen, keine Unit-Tests")
    p.add_argument("--plan", default="", metavar="NAME",
                   help="nur ankündigen, was laufen wird: jede Kurz-Suite der Abnahme auf jeder VM und alle Unit-Suiten")
    p.add_argument("--stand", default="", help="der Beta-Stand des Plans (mit --gruppe oder --plan) und der Unit-Tests")
    p.add_argument("--voll", action="store_true", help="mit --plan: die vollen Suiten statt der kurzen")
    p.add_argument("--abbrechen", default="", metavar="PLAN",
                   help="diesen Plan (Nummer) abbrechen, z. B. weil ein neuerer Stand ihn ersetzt; nur eigene Pläne")
    p.add_argument("--abschliessen", default="", metavar="PLAN", help="diesen Plan (Nummer) abschließen; nur eigene Pläne")
    p.add_argument("--grund", default="", help="mit --abbrechen/--abschliessen: warum (z. B. »ersetzt durch Beta 126«)")
    p.add_argument("--json", default="", help="die Meldung zusätzlich in diese Datei schreiben")
    p.add_argument("--schluessel", default=os.environ.get("TESTBERICHT_ORDNER", ""),
                   help="Ordner mit llmrouter.url, llmrouter.key und nutzer.key (Vorgabe ~/.config/opencode)")
    a = p.parse_args(argv)
    if a.liste:
        for job in JOBS:
            print("%-24s %-7s %s" % (job["id"], job["lang"], job["title"]))
        return 0
    wanted = set(filter(None, a.suiten.split(",")))
    unknown = wanted - {j["id"] for j in JOBS}
    if unknown:
        print("Unbekannte Suite: %s (--liste zeigt sie)" % ", ".join(sorted(unknown)))
        return 2
    router = Router(a.schluessel or os.path.join(os.path.expanduser("~"), ".config", "opencode"))
    if not a.trocken and not router.ready():
        print("Router oder Schlüssel nicht eingerichtet (llmrouter.url, llmrouter.key, nutzer.key) – --schluessel <ordner>")
        return 3
    if a.gruppe_zeigen:
        # the one list of what the acceptance runs and what --promote stable asks for (2026-12-20):
        # the router's group, as JSON {"e2e": [...], "unit": [...]} (abnahme/gate.mjs, the test agent)
        try:
            items = router.send("GET", "/v1/tests/groups").get("items", [])
        except RuntimeError as error:
            print(str(error), file=sys.stderr)
            return 3
        group = next((g for g in items if g.get("name") == a.gruppe_zeigen), None)
        if group is None:
            print("Gruppe »%s« gibt es im Router nicht" % a.gruppe_zeigen, file=sys.stderr)
            return 2
        out = {"e2e": [], "unit": []}
        for m in group.get("members", []):
            out.setdefault(m.get("kind"), []).append(m.get("ref"))
        print(json.dumps(out, ensure_ascii=False))
        return 0
    if a.abbrechen or a.abschliessen:
        return end_plan(router, a.abbrechen or a.abschliessen, "aborted" if a.abbrechen else "done", a.grund, a.trocken)
    group_answer, group_units, cat_sent = None, None, False
    if a.gruppe:
        if not a.stand:
            print("--gruppe braucht --stand <Beta-Stand>")
            return 2
        if a.trocken:
            print("Nichts gesendet (--trocken): Plan aus der Gruppe »%s« für Beta %s" % (a.gruppe, a.stand))
            return 0
        try:
            # the router builds the plan from its catalogue: this one first
            router.send("PUT", "/v1/tests/catalog", catalog())
            cat_sent = True
        except RuntimeError as error:
            print("Katalog nicht gesendet (der Plan nimmt den alten): %s" % error)
        group_answer, group_units = group_plan(router, a.gruppe, a.stand, full=a.voll)
        if group_answer is None:
            print(group_units)
            return 2 if "gibt es im Router nicht" in group_units else 3
        print("Plan %s angekündigt: %s, %d Einträge" % (group_answer.get("plan"), group_answer.get("label") or a.gruppe,
                                                       len(group_answer["items"])))
        if a.nur_plan:
            return 0
    elif a.plan:
        if not a.stand:
            print("--plan braucht --stand <Beta-Stand>")
            return 2
        items = plan_items(full=a.voll)
        if a.trocken:
            print("Nichts gesendet (--trocken): %d Einträge" % len(items))
            return 0
        try:
            plan = router.send("POST", "/v1/tests/plans", {"label": a.plan[:120], "serial": a.stand, "items": items})
        except RuntimeError as error:
            print("Plan nicht gesendet: %s" % error)
            return 3
        print("Plan %s angekündigt: %d Einträge" % (plan.get("plan"), len(items)))
        return 0
    suites, failed, started = {}, 0, time.time()
    head = {"host": socket.gethostname().split(".")[0].lower()[:60] or "rechner",
            "platform": "mac" if sys.platform == "darwin" else "windows" if os.name == "nt" else "linux",
            "commit": git("rev-parse", "--short", "HEAD"), "branch": git("rev-parse", "--abbrev-ref", "HEAD"),
            "versions": versions()}
    if a.stand:
        # the beta these unit tests are for: the router counts the run only for that beta's plans
        # (router >= 0.1.299; an older one ignores it)
        head["serial"] = a.stand
    jobs = [j for j in JOBS if not wanted or j["id"] in wanted] if not a.nur_katalog else []
    planned = [name for j in jobs for name, _ in job_suites(j)]
    if group_answer is not None:
        # only what the group plans: the jobs that report one of its unit suites
        jobs = [j for j in jobs if any(name in group_units for name, _ in job_suites(j))]
        here = {name for j in jobs for name, _ in job_suites(j)}
        missing = [name for name in group_units if name not in here]
        if missing:
            print("Hinweis: diese Unit-Suiten der Gruppe gibt es hier nicht: %s" % ", ".join(missing))
        planned = [name for name in group_units if name in here]
    live = Live(router, head, planned, plan=group_answer.get("plan") if group_answer else None,
                if_complete=bool(group_answer and group_answer.get("if_complete"))) \
        if jobs and not a.trocken else None
    if live:
        live.start()
    for job in jobs:
        t0 = time.time()
        print("%s …" % job["id"], flush=True)
        found, note = run_job(job)
        for name, suite in found.items():
            suites.setdefault(name, {"area": suite["area"], "tests": []})["tests"] += suite["tests"]
        if live:
            live.suites({n: s for n, s in found.items()})
        print("  %s%.0f s" % ("nicht gelaufen: %s · " % note if note else "", time.time() - t0), flush=True)
    if jobs:
        lines, failed = summary(suites)
        print("\n".join(lines))
    report = dict(head, seconds=round(time.time() - started, 1),
                  suites=[{"name": n, "area": s["area"], "tests": s["tests"]} for n, s in sorted(suites.items())])
    skipped = []
    cat, rows = catalog(), protocol_rows(skipped=skipped)
    if skipped:
        print("Protokoll: %d %s ohne gültigen Stand ausgelassen (%s)" % (
            len(skipped), "Zeile" if len(skipped) == 1 else "Zeilen", "; ".join(skipped[:5])))
    if a.json:
        with open(a.json, "w", encoding="utf-8") as f:
            json.dump({"units": report, "catalog": cat, "protocol": rows}, f, ensure_ascii=False, indent=1)
    if a.trocken:
        print("Nichts gesendet (--trocken): %d Suiten, %d Fälle im Katalog, %d Zeilen im Protokoll." % (
            len(suites), len(cat["cases"]), len(rows)))
        return 1 if failed else 0
    # Each part on its own: one the router refuses must not keep the others back.
    lost = []
    try:
        if not cat_sent:
            router.send("PUT", "/v1/tests/catalog", cat)
        print("Katalog gesendet: %d Fälle, %d Unit-Suiten" % (len(cat["cases"]), len(cat["units"])))
    except RuntimeError as error:
        lost.append("Katalog: %s" % error)
    try:
        sent = router.send("POST", "/v1/tests/protocol", {"rows": rows})
        print("Protokoll gesendet: %d neu, %d aktualisiert" % (sent["added"], sent["updated"]))
    except RuntimeError as error:
        lost.append("Protokoll: %s" % error)
    if live and live.run:
        lost += live.finish(report)
    elif report["suites"]:
        try:
            run = router.send("POST", "/v1/tests/units", report)
            print("Unit-Tests gesendet: Lauf %s, %d Tests" % (run["run"], run["tests"]))
        except RuntimeError as error:
            lost.append("Unit-Tests: %s" % error)
    for text in lost:
        print("Nicht gesendet – %s" % text)
    if lost:
        return 3
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
