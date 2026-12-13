"""Reporting a case to the router (lib/bericht.py, --bericht) against a stand-in router: the case is
announced, its lines, result and files arrive, keys never show; an unreachable or refusing router
changes neither the result nor the exit code and costs only a line in the output.

    python3 -m unittest discover -s abnahme/test
"""
import io
import json
import os
import shutil
import sys
import tempfile
import threading
import time
import unittest
import urllib.parse
from contextlib import redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
import bericht  # noqa: E402
import runner  # noqa: E402

# the PII service's type states for the cases (lib/pii_arten.py): its starting values, never asked
os.environ.setdefault("ABNAHME_PII_ARTEN", '{"LOCATION": "off", "ORGANIZATION": "columns"}')

API_KEY = "lr-erfundenerSchluessel0123456789abcd"
USER_KEY = "lru-erfundenerNutzer0123456789abcdefgh"


class StandIn:
    """A router that takes test reports like /v1/tests/* and remembers them."""

    def __init__(self, refuse=0):
        self.calls, self.lines, self.files, self.results, self.starts = [], [], {}, [], []
        self.refuse = refuse
        stand_in = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def _answer(self, status, body):
                data = json.dumps(body).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def _handle(self):
                length = int(self.headers.get("Content-Length") or 0)
                raw = self.rfile.read(length) if length else b""
                url = urllib.parse.urlparse(self.path)
                stand_in.calls.append((self.command, url.path, self.headers.get("Authorization"), self.headers.get("x-user-token")))
                if stand_in.refuse:
                    return self._answer(stand_in.refuse, {"error": {"message": "Dieser Nutzer darf keine Testergebnisse melden"}})
                if self.headers.get("Authorization") != "Bearer " + API_KEY or self.headers.get("x-user-token") != USER_KEY:
                    return self._answer(401, {"error": {"message": "unbekannt"}})
                if url.path == "/v1/tests/cases":
                    stand_in.starts.append(json.loads(raw))
                    return self._answer(200, {"run": 1, "case": 7, "attempt": 1})
                if url.path == "/v1/tests/cases/running":
                    stand_in.starts.append(dict(json.loads(raw), running=True))
                    return self._answer(200, {"run": 1, "case": 7})
                if url.path == "/v1/tests/cases/7/lines":
                    stand_in.lines += json.loads(raw)["lines"]
                    return self._answer(200, {"lines": len(stand_in.lines)})
                if url.path == "/v1/tests/cases/7/result":
                    stand_in.results.append(json.loads(raw))
                    return self._answer(200, {"ok": True})
                if url.path == "/v1/tests/cases/7/files":
                    name = urllib.parse.parse_qs(url.query)["name"][0]
                    stand_in.files[name] = raw
                    return self._answer(200, {"name": name, "size": len(raw)})
                return self._answer(404, {"error": {"message": "?"}})

            do_POST = do_PUT = _handle

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.url = "http://127.0.0.1:%d" % self.server.server_address[1]
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def close(self):
        self.server.shutdown()
        self.server.server_close()


class Reporting(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="abn-bericht-")
        self.out = os.path.join(self.tmp, "aus")
        self.keys = os.path.join(self.tmp, "schluessel")
        self.home = os.path.join(self.tmp, "brain-setup")
        os.makedirs(self.keys)
        os.makedirs(self.home)
        with open(os.path.join(self.home, "state.json"), "w") as f:
            json.dump({"serial": 98}, f)
        with open(os.path.join(self.home, "settings.json"), "w") as f:
            json.dump({"channel": "beta"}, f)
        self.env = {k: os.environ.get(k) for k in ("ABNAHME_BERICHT", "ABNAHME_BERICHT_ORDNER", "BRAIN_SETUP_HOME",
                                                    "ABNAHME_VM", "ABNAHME_OHNE_BILD")}
        os.environ.update(ABNAHME_BERICHT="1", ABNAHME_BERICHT_ORDNER=self.keys, BRAIN_SETUP_HOME=self.home,
                          ABNAHME_VM="mac-test", ABNAHME_OHNE_BILD="1")
        self.servers = []
        self.saved = (bericht.LINES_EVERY_S, bericht.TIMEOUT_S, bericht.MAX_FILE)
        bericht.LINES_EVERY_S = 0.05

    def tearDown(self):
        bericht.LINES_EVERY_S, bericht.TIMEOUT_S, bericht.MAX_FILE = self.saved
        for s in self.servers:
            s.close()
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def keys_for(self, url):
        for name, value in (("llmrouter.url", url + "/v1"), ("llmrouter.key", API_KEY), ("nutzer.key", USER_KEY)):
            with open(os.path.join(self.keys, name), "w") as f:
                f.write(value + "\n")

    def stand_in(self, **kw):
        s = StandIn(**kw)
        self.servers.append(s)
        self.keys_for(s.url)
        return s

    def run_case(self, case, body):
        """A case through the runner's Report, as run_case uses it (without the app)."""
        rep = runner.Report("bereich", case, self.out)
        rep.report_to_router()
        with redirect_stdout(io.StringIO()) as printed:
            rep.step("Fall bereich/%s – %s" % (case["id"], case["title"]))
            body(rep)
            code = rep.finish()
        return code, printed.getvalue(), rep

    def test_lines_result_files_and_metrics_arrive_keys_never_show(self):
        router = self.stand_in()

        def body(rep):
            rep.step("mit %s und %s im Text" % (API_KEY, USER_KEY))
            time.sleep(0.2)                         # lines go out while the case runs
            rep.check("Sprache", "en", "de", False)
            with open(rep.file("Vertrag.en.docx"), "wb") as f:
                f.write(b"PK\x03\x04 erfunden")
            rep.write("kennzahlen.json", {"modell": "canto-4", "aufrufe": 3, "fehlversuche": [], "umwege": ["x"]})
        code, printed, _ = self.run_case({"id": "fall-1", "title": "Erfundener Fall", "limit_s": 5}, body)
        self.assertEqual(code, 1)
        self.assertEqual(router.starts[0]["vm"], "mac-test")
        self.assertEqual((router.starts[0]["serial"], router.starts[0]["channel"]), ("98", "beta"))
        self.assertEqual(router.starts[0]["case"], "fall-1")
        self.assertTrue(any("Prüfung Sprache" in l for l in router.lines))
        self.assertTrue(router.lines[-1].startswith("ERGEBNIS: FEHLER"))
        result = router.results[0]
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["component"], "model")
        self.assertEqual(result["metrics"]["modell"], "canto-4")
        self.assertIn("report.txt", router.files)
        self.assertIn("result.json", router.files)
        self.assertIn("Vertrag.en.docx", router.files)
        self.assertIn("diagnose/kennzahlen.json", router.files)
        everything = printed + json.dumps(router.lines) + json.dumps(router.results) + b"".join(router.files.values()).decode("utf-8", "replace")
        for secret in (API_KEY, USER_KEY):
            self.assertNotIn(secret, everything)
        self.assertNotIn("Bericht an den Router", printed)
        self.assertTrue(printed.strip().splitlines()[-1].startswith("ERGEBNIS: FEHLER"))

    def test_known_and_skipped_go_with_their_own_status(self):
        router = self.stand_in()
        case = {"id": "fall-2", "title": "Bekannt", "limit_s": 5, "bekannt": {"alle": "Mikrofon-Abfrage"}}
        code, _, _ = self.run_case(case, lambda rep: rep.check("Zahl", "1", "2", False))
        self.assertEqual(code, 0)
        self.assertEqual(router.results[-1]["status"], "known")
        self.run_case({"id": "fall-3", "title": "Ohne Fenster", "limit_s": 5}, lambda rep: rep.skip("braucht fenster"))
        self.assertEqual(router.results[-1]["status"], "skipped")

    def test_an_unreachable_router_costs_one_line_and_no_time(self):
        self.keys_for("http://127.0.0.1:9")             # nothing listens there
        started = time.time()
        code, printed, rep = self.run_case({"id": "fall-4", "title": "Ohne Router", "limit_s": 5}, lambda rep: None)
        self.assertLess(time.time() - started, 4)
        self.assertEqual(code, 0)
        lines = printed.strip().splitlines()
        self.assertEqual(lines[-1], "ERGEBNIS: ok")
        self.assertTrue(lines[-2].startswith("Bericht an den Router: nicht vollständig gesendet – Router nicht erreichbar"))
        self.assertEqual(sum("Bericht an den Router" in l for l in lines), 1)
        with open(os.path.join(rep.dir, "report.txt"), encoding="utf-8") as f:
            self.assertEqual(f.read().strip().splitlines()[-1], "ERGEBNIS: ok")

    def test_a_refusing_router_or_missing_keys_change_nothing(self):
        self.stand_in(refuse=403)
        code, printed, _ = self.run_case({"id": "fall-5", "title": "Nicht erlaubt", "limit_s": 5}, lambda rep: None)
        self.assertEqual(code, 0)
        self.assertIn("Router antwortet 403 – Dieser Nutzer darf keine Testergebnisse melden", printed)
        for name in os.listdir(self.keys):
            os.remove(os.path.join(self.keys, name))
        code, printed, _ = self.run_case({"id": "fall-6", "title": "Ohne Schlüssel", "limit_s": 5}, lambda rep: None)
        self.assertEqual(code, 0)
        self.assertIn("nicht eingerichtet", printed)

    def test_without_the_switch_nothing_is_sent(self):
        router = self.stand_in()
        os.environ["ABNAHME_BERICHT"] = ""
        code, printed, _ = self.run_case({"id": "fall-7", "title": "Aus", "limit_s": 5}, lambda rep: None)
        self.assertEqual((code, router.calls), (0, []))
        self.assertNotIn("Bericht", printed)

    def test_a_large_file_stays_back_with_a_note(self):
        router = self.stand_in()
        bericht.MAX_FILE = 1500

        def body(rep):
            with open(rep.file("gross.pdf"), "wb") as f:
                f.write(b"x" * 5000)
        code, printed, _ = self.run_case({"id": "fall-8", "title": "Groß", "limit_s": 5}, body)
        self.assertEqual(code, 0)
        self.assertNotIn("gross.pdf", router.files)
        self.assertIn("report.txt", router.files)
        self.assertIn("nicht gesendet: gross.pdf", printed)

    def test_the_guest_part_of_a_gui_case_adds_its_files_to_the_hosts_case(self):
        router = self.stand_in()
        case = {"id": "gui-text", "title": "Text im Fenster", "limit_s": 5, "code": "gui"}
        rep = runner.Report("bereich", case, self.out, sub="pruefung")
        rep.report_to_router(anhang=True)
        with redirect_stdout(io.StringIO()) as printed:
            rep.step("Prüfung im Gast")
            code = rep.finish()
        self.assertEqual(code, 0)
        self.assertEqual(router.starts, [{"area": "bereich", "case": "gui-text", "vm": "mac-test", "running": True}])
        self.assertEqual((router.lines, router.results), ([], []))          # the host sends lines and result
        self.assertIn("gast/report.txt", router.files)
        self.assertIn("gast/diagnose/zusammenfassung.txt", router.files)
        self.assertNotIn("Bericht", printed.getvalue())

    def test_the_guest_names_its_serial_for_the_host(self):
        self.assertEqual(bericht.stand(self.home), ("beta", "98"))
        self.assertEqual(bericht.status_of(True, "", "braucht fenster"), "skipped")
        self.assertEqual(bericht.status_of(False, "x", ""), "known")


if __name__ == "__main__":
    unittest.main()
