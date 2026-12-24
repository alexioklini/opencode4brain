"""The parsers of tools/testbericht.py on made-up outputs of go test -json, unittest -v and
node --test TAP; catalogue and protocol from the repository; the upload against a stand-in router.

    python3 -m unittest discover -s tools/test
"""
import io
import json
import os
import sys
import tempfile
import threading
import unittest
from contextlib import redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import testbericht  # noqa: E402

GO = "\n".join(json.dumps(e) for e in [
    {"Action": "run", "Package": "p/setup", "Test": "TestWissenListe"},
    {"Action": "output", "Package": "p/setup", "Test": "TestWissenListe", "Output": "=== RUN TestWissenListe\n"},
    {"Action": "pass", "Package": "p/setup", "Test": "TestWissenListe/teil", "Elapsed": 0.01},
    {"Action": "pass", "Package": "p/setup", "Test": "TestWissenListe", "Elapsed": 0.25},
    {"Action": "output", "Package": "p/setup", "Test": "TestPIIDialog", "Output": "    pii_test.go:12: erwartet 3, ist 2\n"},
    {"Action": "fail", "Package": "p/setup", "Test": "TestPIIDialog", "Elapsed": 1.5},
    {"Action": "skip", "Package": "p/setup", "Test": "TestNurWindows", "Elapsed": 0},
    {"Action": "fail", "Package": "p/setup", "Elapsed": 2},
    {"Action": "output", "Package": "p/kaputt", "Output": "kaputt.go:3: undefined: x\n"},
    {"Action": "fail", "Package": "p/kaputt", "Elapsed": 0},
]) + "\nkein json\n"

UNITTEST = """test_a (test_x.Faelle.test_a) ... ok
test_b (test_x.Faelle.test_b)
Ein Satz zum Test. ... FAIL
test_c (test_x.Faelle.test_c) ... skipped 'nur Windows'
test_d (test_x.Faelle.test_d) ... ERROR
test_e (test_x.Faelle.test_e) ... /pfad/x.py:9: ResourceWarning: unclosed file
  data = open(x).read()
ok

======================================================================
ERROR: test_d (test_x.Faelle.test_d)
----------------------------------------------------------------------
Traceback (most recent call last):
  File "x.py", line 3, in test_d
KeyError: 'id'

======================================================================
FAIL: test_b (test_x.Faelle.test_b)
Ein Satz zum Test.
----------------------------------------------------------------------
Traceback (most recent call last):
AssertionError: 1 != 2

----------------------------------------------------------------------
Ran 4 tests in 0.010s

FAILED (failures=1, errors=1, skipped=1)
"""

TAP = """TAP version 13
# Subtest: liest die Liste
ok 1 - liest die Liste
  ---
  duration_ms: 12.5
  type: 'test'
  ...
# Subtest: zählt richtig
    # Subtest: inner
    ok 1 - inner
      ---
      duration_ms: 1
      ...
not ok 2 - zählt richtig
  ---
  duration_ms: 3
  failureType: 'testCodeFailure'
  error: 'Expected 3, got 2'
  ...
ok 3 - nur auf Windows # SKIP kein Windows
1..3
"""


class Parsers(unittest.TestCase):
    def test_go(self):
        found = {t["name"]: (pkg, t) for pkg, t in testbericht.parse_go(GO)}
        self.assertEqual(found["TestWissenListe"][1]["status"], "ok")
        self.assertEqual(found["TestWissenListe"][1]["seconds"], 0.25)
        self.assertNotIn("TestWissenListe/teil", found)
        self.assertEqual(found["TestPIIDialog"][1]["status"], "failed")
        self.assertIn("erwartet 3, ist 2", found["TestPIIDialog"][1]["output"])
        self.assertEqual(found["TestNurWindows"][1]["status"], "skipped")
        self.assertNotIn("reason", found["TestNurWindows"][1])                 # t.Skip() without a message
        self.assertNotIn("reason", found["TestWissenListe"][1])
        self.assertIn("undefined: x", found["(Paket p/kaputt)"][1]["output"])   # did not build
        self.assertNotIn("(Paket p/setup)", found)                              # its failure has a test

    def test_go_skip_reason(self):
        lines = ["=== RUN   TestQABank\n", "    qa_test.go:41: braucht BRAIN_UE_QA_PYTHON\n",
                 "--- SKIP: TestQABank (0.00s)\n"]
        self.assertEqual(testbericht.go_skip_reason(lines), "braucht BRAIN_UE_QA_PYTHON")
        self.assertEqual(testbericht.go_skip_reason(["=== RUN   TestX\n", "--- SKIP: TestX (0.00s)\n"]), "")

    def test_unittest(self):
        found = {t["name"]: t for _, t in testbericht.parse_unittest(UNITTEST)}
        self.assertEqual([found[n]["status"] for n in ("test_x.Faelle.test_a", "test_x.Faelle.test_b",
                                                      "test_x.Faelle.test_c", "test_x.Faelle.test_d")],
                         ["ok", "failed", "skipped", "failed"])
        self.assertIn("AssertionError: 1 != 2", found["test_x.Faelle.test_b"]["output"])
        self.assertNotIn("Ran 4", found["test_x.Faelle.test_b"]["output"])
        self.assertIn("KeyError: 'id'", found["test_x.Faelle.test_d"]["output"])
        self.assertNotIn("AssertionError", found["test_x.Faelle.test_d"]["output"])
        self.assertEqual(found["test_x.Faelle.test_a"]["output"], "")
        self.assertEqual(found["test_x.Faelle.test_e"]["status"], "ok")      # a warning before its result
        self.assertEqual(found["test_x.Faelle.test_c"]["reason"], "nur Windows")

    def test_tap(self):
        found = testbericht.parse_tap(TAP)
        self.assertEqual([(t["name"], t["status"]) for t in found],
                         [("liest die Liste", "ok"), ("zählt richtig", "failed"), ("nur auf Windows", "skipped")])
        self.assertEqual(found[0]["seconds"], 0.013)
        self.assertEqual(found[2]["reason"], "kein Windows")
        self.assertNotIn("reason", found[0])
        self.assertIn("Expected 3, got 2", found[1]["output"])

    def test_setup_tests_by_file(self):
        index = {"TestA": "uebersetzungen_qa_test.go", "TestB": "board_share_test.go", "TestC": "pii_review_test.go",
                 "TestD": "faehigkeiten_test.go", "TestE": "wissen_test.go", "TestF": "theme_test.go"}
        self.assertEqual([testbericht.setup_area(n, index) for n in sorted(index)],
                         ["uebersetzungen", "agenten", "pii-modus", "skills", "wissen", "setup"])


class CatalogueAndProtocol(unittest.TestCase):
    def test_catalogue_has_every_case_and_unit_suite(self):
        cat = testbericht.catalog()
        self.assertIn("uebersetzungen", cat["areas"])
        self.assertIn("unit", cat["areas"]["uebersetzungen"]["kinds"])
        self.assertTrue(any(c["gui"] for c in cat["cases"]))
        names = {u["name"] for u in cat["units"]}
        self.assertTrue({"setup", "setup-wissen", "abnahme-python", "wiki", "plugin-abnahme"} <= names)
        for u in cat["units"]:
            self.assertIn(u["area"], cat["areas"])

    def test_protocol_rows(self):
        with tempfile.NamedTemporaryFile("w", suffix=".md", delete=False, encoding="utf-8") as f:
            f.write("| Datum | Stand | VM | Bereich | Ergebnis | Vorgang | Bemerkung |\n|---|---|---|---|---|---|---|\n"
                    "| 2026-12-08 | 63 | mac-test | uebersetzungen | 7/7 ok | abc | – |\n"
                    "| 2026-12-09 | 65 | win-test | wissen | 5/6 | def | Fall x | rot |\n"
                    "| 2026-12-10 | 66 | mac-test | link-im-chat (von Hand im Fenster) | 1/1 ok | ghi | – |\n"
                    "| 2026-12-10 | 66 | – | uebersetzungen,wissen | ohne Abnahme | – | Freigabe |\n")
        try:
            rows = testbericht.protocol_rows(f.name)
        finally:
            os.remove(f.name)
        self.assertEqual(rows[0], {"day": "2026-12-08", "serial": "63", "vm": "mac-test", "area": "uebersetzungen",
                                   "result": "7/7 ok", "session": "abc", "note": ""})
        self.assertEqual(rows[1]["note"], "Fall x | rot")
        self.assertEqual(len(rows), 2)                   # areas written by hand are no rows for the router
        self.assertTrue(testbericht.protocol_rows())     # the repository's own protocol reads

    def test_protocol_rows_without_a_serial_the_router_takes(self):
        row = "| 2026-12-17 | %s | mac-test | pii-modus-kurz | 4/4 ok | s-1 | – |\n"
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "protokoll.md")
            with open(path, "w", encoding="utf-8") as f:
                f.write("".join(row % s for s in ("191", "191/192", "193", "", "r-1.2_b")))
            skipped = []
            rows = testbericht.protocol_rows(path, skipped)
            self.assertEqual([r["serial"] for r in rows], ["191", "193", "r-1.2_b"])
            self.assertEqual(skipped, ["2026-12-17 · 191/192 · pii-modus-kurz", "2026-12-17 ·  · pii-modus-kurz"])
            self.assertEqual(len(testbericht.protocol_rows(path)), 3)   # without a list: left out as well
        for r in testbericht.protocol_rows():                           # the repository's own rows all pass
            self.assertRegex(r["serial"], r"^[A-Za-z0-9._-]{1,40}$")


class Upload(unittest.TestCase):
    def test_catalogue_and_protocol_go_out_keys_never_show(self):
        got = []

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def do_PUT(self):
                self.do_POST()

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                got.append((self.command, self.path, self.headers["Authorization"], self.headers["x-user-token"], body))
                data = json.dumps({"added": len(body.get("rows", [])), "updated": 0}).encode()
                self.send_response(200)
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        folder = tempfile.mkdtemp()
        for name, value in (("llmrouter.url", "http://127.0.0.1:%d/v1" % server.server_address[1]),
                            ("llmrouter.key", "lr-erfundenerSchluessel0123456789"), ("nutzer.key", "lru-erfundenerNutzer0123456789")):
            with open(os.path.join(folder, name), "w") as f:
                f.write(value)
        try:
            with redirect_stdout(io.StringIO()) as out:
                code = testbericht.main(["--nur-katalog", "--schluessel", folder])
        finally:
            server.shutdown()
            server.server_close()
        self.assertEqual(code, 0)
        self.assertEqual([(m, p) for m, p, *_ in got], [("PUT", "/v1/tests/catalog"), ("POST", "/v1/tests/protocol")])
        self.assertEqual(got[0][2:4], ("Bearer lr-erfundenerSchluessel0123456789", "lru-erfundenerNutzer0123456789"))
        self.assertNotIn("erfunden", out.getvalue())
        with redirect_stdout(io.StringIO()) as out:
            self.assertEqual(testbericht.main(["--nur-katalog", "--schluessel", folder]), 3)  # router gone
        self.assertNotIn("erfunden", out.getvalue())


class FakeRouter:
    """A router with the group »Abnahme« (one e2e suite on two VMs, the unit suites `units`).
    `old`: a router before 0.1.297 (answers a plan with {plan} only, a group plan with 400)."""

    def __init__(self, refuse=(), old=False, units=("setup-wissen", "wiki")):
        self.calls, self.refuse, self.old, self.units = [], refuse, old, list(units)

    def send(self, method, path, body=None):
        self.calls.append((method, path, body))
        if path in self.refuse:
            raise RuntimeError("Router antwortet 400")
        if path == "/v1/tests/groups":
            return {"items": [{"id": 1, "name": "Abnahme", "members": []}]}
        if path == "/v1/tests/plans":
            if "group" in body:
                if self.old:
                    raise RuntimeError("Router antwortet 400 – items fehlt")
                if body["group"].lower() != "abnahme":
                    raise RuntimeError("Router antwortet 404 – Gruppe »%s« nicht gefunden" % body["group"])
                return {"plan": 8, "label": "Abnahme · Beta %s" % body["serial"], "group": {"id": 1, "name": "Abnahme"},
                        "items": [{"kind": "e2e", "ref": "wissen-kurz", "vm": vm} for vm in ("mac-test", "win-test")]
                        + [{"kind": "unit", "ref": u, "vm": ""} for u in self.units]}
            if self.old:
                return {"plan": 7}
            return {"plan": 7, "label": body.get("label", ""), "group": None, "items": body["items"][:1]}
        if path == "/v1/tests/units":
            return {"run": 9, "tests": 1, "total": 3}
        if path == "/v1/tests/protocol":
            return {"added": 0, "updated": 0}
        return {"ok": True}


class LiveTest(unittest.TestCase):
    HEAD = {"host": "rechner", "platform": "mac", "commit": "abc", "branch": "main", "versions": {}}

    def test_plan_run_suites_and_end(self):
        r = FakeRouter(old=True)
        live = testbericht.Live(r, self.HEAD, ["a", "b"])
        with redirect_stdout(io.StringIO()):
            live.start()
            live.suites({"a": {"area": "x", "tests": [{"name": "t", "status": "ok"}]}})
            lost = live.finish({"suites": [{"name": "a", "area": "x", "tests": []}, {"name": "b", "area": "y", "tests": []}]})
        self.assertEqual(lost, [])
        paths = [c[1] for c in r.calls]
        self.assertEqual(paths, ["/v1/tests/plans", "/v1/tests/units", "/v1/tests/units", "/v1/tests/units",
                                 "/v1/tests/plans/7/finish"])
        self.assertEqual(r.calls[0][2]["items"], [{"kind": "unit", "ref": "a", "vm": ""}, {"kind": "unit", "ref": "b", "vm": ""}])
        self.assertEqual(r.calls[1][2]["planned_suites"], ["a", "b"])
        last = r.calls[3][2]
        self.assertTrue(last["final"])
        self.assertEqual([s["name"] for s in last["suites"]], ["b"])  # a was sent already

    def test_refused_plan_still_reports(self):
        r = FakeRouter(refuse=("/v1/tests/plans",))
        live = testbericht.Live(r, self.HEAD, ["a"])
        with redirect_stdout(io.StringIO()):
            live.start()
            lost = live.finish({"suites": [{"name": "a", "area": "x", "tests": []}]})
        self.assertEqual(lost, [])
        self.assertNotIn("/v1/tests/plans/None/finish", [c[1] for c in r.calls])

    def test_the_run_announces_the_unit_suites_of_the_routers_answer(self):
        r = FakeRouter()                       # the router keeps only »a« of »a, b«
        live = testbericht.Live(r, self.HEAD, ["a", "b"])
        with redirect_stdout(io.StringIO()):
            live.start()
        self.assertEqual(r.calls[1][2]["planned_suites"], ["a"])

    def test_a_given_plan_is_neither_made_nor_finished(self):
        r = FakeRouter()
        live = testbericht.Live(r, self.HEAD, ["wiki"], plan=8)
        with redirect_stdout(io.StringIO()):
            live.start()
            lost = live.finish({"suites": [{"name": "wiki", "area": "wiki", "tests": []}]})
        self.assertEqual(lost, [])
        self.assertEqual([c[1] for c in r.calls], ["/v1/tests/units", "/v1/tests/units"])
        self.assertEqual(r.calls[0][2]["planned_suites"], ["wiki"])


class GroupPlanTest(unittest.TestCase):
    def test_the_router_builds_the_plan_from_the_group(self):
        r = FakeRouter()
        answer, units = testbericht.group_plan(r, "Abnahme", "112")
        self.assertEqual(r.calls[0], ("POST", "/v1/tests/plans", {"group": "Abnahme", "serial": "112"}))
        self.assertEqual(answer["label"], "Abnahme · Beta 112")
        self.assertEqual(units, ["setup-wissen", "wiki"])

    def test_an_older_router_gets_the_plan_from_bereiche_json(self):
        r = FakeRouter(old=True)
        with redirect_stdout(io.StringIO()) as out:
            answer, units = testbericht.group_plan(r, "Abnahme", "112")
        self.assertIn("Router vor 0.1.297", out.getvalue())
        sent = r.calls[1][2]
        self.assertEqual(sent["label"], "Abnahme · Beta 112")
        self.assertEqual(sent["items"], testbericht.plan_items())
        self.assertEqual(answer["plan"], 7)
        self.assertIn("setup", units)

    def test_an_unknown_group_names_the_ones_there_are(self):
        r = FakeRouter()
        answer, message = testbericht.group_plan(r, "Gibtsnicht", "112")
        self.assertIsNone(answer)
        self.assertIn("vorhanden: Abnahme", message)
        self.assertEqual(r.calls[1][:2], ("GET", "/v1/tests/groups"))

    def test_main_runs_only_the_groups_unit_suites_in_its_plan(self):
        r = FakeRouter()
        ran = []

        def run_job(job):
            ran.append(job["id"])
            return {name: {"area": area, "tests": [{"name": "t", "status": "ok"}]} for name, area in
                    testbericht.job_suites(job)}, ""
        saved = testbericht.Router, testbericht.run_job
        testbericht.Router, testbericht.run_job = (lambda folder: _Ready(r)), run_job
        try:
            with redirect_stdout(io.StringIO()) as out:
                code = testbericht.main(["--gruppe", "Abnahme", "--stand", "112"])
            with redirect_stdout(io.StringIO()):
                self.assertEqual(testbericht.main(["--gruppe", "Abnahme", "--stand", "113", "--nur-plan"]), 0)
            with redirect_stdout(io.StringIO()):
                self.assertEqual(testbericht.main(["--gruppe", "Abnahme"]), 2)          # no serial
        finally:
            testbericht.Router, testbericht.run_job = saved
        self.assertEqual(code, 0, out.getvalue())
        self.assertEqual(ran, ["setup", "wiki"])
        self.assertIn("Abnahme · Beta 112", out.getvalue())
        paths = [c[1] for c in r.calls]
        self.assertEqual(paths[:2], ["/v1/tests/catalog", "/v1/tests/plans"])     # catalogue first: the router plans from it
        self.assertEqual(paths.count("/v1/tests/catalog"), 2)                     # once each call of main
        self.assertNotIn("/v1/tests/plans/8/finish", paths)                       # the VMs still run their part
        units = [c[2] for c in r.calls if c[1] == "/v1/tests/units"]
        self.assertEqual(units[0]["planned_suites"], ["setup-wissen", "wiki"])
        self.assertTrue(all(u["serial"] == "112" for u in units))                # the beta goes with the unit run
        self.assertEqual(paths.count("/v1/tests/plans"), 2)                       # no own unit plan


class _Ready:
    def __init__(self, fake):
        self.fake = fake

    def ready(self):
        return True

    def send(self, method, path, body=None):
        return self.fake.send(method, path, body)


class PlanItemsTest(unittest.TestCase):
    def test_short_areas_on_each_vm_then_units(self):
        items = testbericht.plan_items()
        e2e = [i for i in items if i["kind"] == "e2e"]
        self.assertTrue(e2e and all(i["ref"].endswith("-kurz") and i["vm"] for i in e2e))
        self.assertEqual({i["vm"] for i in e2e}, {"mac-test", "win-test"})
        self.assertIn({"kind": "unit", "ref": "setup", "vm": ""}, items)
        self.assertFalse(any(i["ref"].endswith("-kurz") for i in testbericht.plan_items(full=True)))

    def test_the_load_area_is_in_the_full_run_only(self):
        self.assertNotIn("last-kurz", {i["ref"] for i in testbericht.plan_items()})
        self.assertNotIn("last", {i["ref"] for i in testbericht.plan_items()})
        full = [i for i in testbericht.plan_items(full=True) if i["ref"] == "last"]
        self.assertEqual({i["vm"] for i in full}, {"mac-test", "win-test"})
        cat = testbericht.catalog()
        self.assertEqual(cat["areas"]["last"]["name"], "Mail und Kalender unter Last")
        self.assertNotIn("last-kurz", cat["areas"])
        cases = [c for c in cat["cases"] if c["area"] == "last"]
        self.assertEqual(len(cases), 15)
        self.assertEqual(cases[0]["id"], "vor-last")


class EndPlanTest(unittest.TestCase):
    class Fake:
        def __init__(self, status="aborted", refuse=False):
            self.calls, self.status, self.refuse = [], status, refuse

        def send(self, method, path, body=None):
            self.calls.append((method, path, body))
            if self.refuse:
                raise RuntimeError("Router antwortet 404 – Plan nicht gefunden")
            return {"ok": True, "status": self.status, "complete": False}

    def test_abort_with_a_reason_and_finish(self):
        r = self.Fake()
        out = io.StringIO()
        with redirect_stdout(out):
            self.assertEqual(testbericht.end_plan(r, "11", "aborted", "ersetzt durch Beta 126"), 0)
        self.assertEqual(r.calls, [("POST", "/v1/tests/plans/11/finish", {"status": "aborted", "reason": "ersetzt durch Beta 126"})])
        self.assertIn("Plan 11 abgebrochen – ersetzt durch Beta 126", out.getvalue())
        r = self.Fake(status="done")
        with redirect_stdout(io.StringIO()):
            self.assertEqual(testbericht.end_plan(r, "12", "done"), 0)
        self.assertEqual(r.calls[0][2], {"status": "done"})

    def test_ended_before_refused_and_no_number(self):
        out = io.StringIO()
        with redirect_stdout(out):
            self.assertEqual(testbericht.end_plan(self.Fake(status="done"), "11", "aborted"), 0)
            self.assertEqual(testbericht.end_plan(self.Fake(refuse=True), "11", "aborted"), 3)
            self.assertEqual(testbericht.end_plan(self.Fake(), "../11", "aborted"), 2)
            self.assertEqual(testbericht.end_plan(self.Fake(), "11", "aborted", dry=True), 0)
        self.assertIn("schon beendet (abgeschlossen)", out.getvalue())
        self.assertIn("nicht beendet", out.getvalue())

    def test_main_takes_the_options(self):
        r = self.Fake()
        saved = testbericht.Router
        testbericht.Router = lambda folder: _Ready(r)
        try:
            with redirect_stdout(io.StringIO()):
                self.assertEqual(testbericht.main(["--abbrechen", "11", "--grund", "ersetzt durch Beta 126"]), 0)
                r.status = "done"
                self.assertEqual(testbericht.main(["--abschliessen", "12"]), 0)
        finally:
            testbericht.Router = saved
        self.assertEqual([c[1] for c in r.calls], ["/v1/tests/plans/11/finish", "/v1/tests/plans/12/finish"])
        self.assertEqual(r.calls[1][2], {"status": "done"})


JUNIT = """<?xml version="1.0" encoding="utf-8"?><testsuites><testsuite name="pytest" tests="3">
<testcase classname="tests.test_api" name="test_health" time="0.012"/>
<testcase classname="tests.test_engine" name="test_mask" time="0.5"><failure message="assert 1 == 2">Traceback …</failure></testcase>
<testcase classname="tests.test_presidio" name="test_real" time="0"><skipped type="pytest.skip" message="Modelle fehlen">x</skipped></testcase>
</testsuite></testsuites>"""


class PiiVaultTest(unittest.TestCase):
    def test_the_pii_service_is_a_unit_suite_of_its_own(self):
        job = next(j for j in testbericht.JOBS if j["id"] == "pii-vault")
        self.assertEqual(testbericht.job_suites(job), [("pii-vault", "pii-modus")])
        self.assertIn("pii-vault", {u["name"] for u in testbericht.catalog()["units"]})

    def test_junit_of_pytest(self):
        with tempfile.NamedTemporaryFile("w", suffix=".xml", delete=False, encoding="utf-8") as f:
            f.write(JUNIT)
        try:
            found = testbericht.parse_junit(f.name)
        finally:
            os.remove(f.name)
        self.assertEqual([(t["name"], t["status"]) for t in found], [
            ("test_api: test_health", "ok"), ("test_engine: test_mask", "failed"), ("test_presidio: test_real", "skipped")])
        self.assertIn("assert 1 == 2", found[1]["output"])
        self.assertEqual(found[2]["reason"], "Modelle fehlen")
        self.assertEqual(testbericht.parse_junit("/gibt/es/nicht.xml"), [])

    def test_without_its_environment_the_suite_says_what_is_missing(self):
        job = dict(next(j for j in testbericht.JOBS if j["id"] == "pii-vault"), python="/gibt/es/nicht/python")
        suites, note = testbericht.run_job(job)
        self.assertEqual(suites, {})
        self.assertIn("fehlt", note)


if __name__ == "__main__":
    unittest.main()
