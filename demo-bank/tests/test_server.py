"""The service over HTTP: handshake, tools, who may call, events as list, poll and stream."""
import http.client
import io
import json
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from demo_bank import __version__, server as server_modul  # noqa: E402
from demo_bank.identity import Identity  # noqa: E402
from demo_bank.pruefung import pruefe  # noqa: E402

TOKEN = "test-schluessel"
MODERN = {"MCP-Protocol-Version": "2026-07-28"}


class Dienst(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.ordner = tempfile.TemporaryDirectory()
        cls.log = io.StringIO()
        cls.gefragt = []

        def router(key):       # stands in for GET /v1/identity of the LLM router
            cls.gefragt.append(key)
            if key == "lru-router-weg":
                raise OSError("down")
            return {"user": {"id": 17, "name": "probe"}} if key == "lru-gut" else None
        cls.server, cls.dienst = server_modul.starte("127.0.0.1", 0, ordner=Path(cls.ordner.name), token=TOKEN, router="http://router.invalid",
                                                     je_minute=0, seed=3, melde=lambda text: cls.log.write(text + "\n"))
        cls.dienst.identity = Identity("http://router.invalid", ask=router)
        cls.dienst.herzschlag = 0.3
        cls.port = cls.server.server_address[1]
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()

    @classmethod
    def tearDownClass(cls):
        cls.dienst.halt.set()
        cls.server.shutdown()
        cls.server.server_close()
        cls.dienst.bank.schliesse()
        cls.ordner.cleanup()

    def http(self, method, path, body=None, headers=None, token=TOKEN):
        verbindung = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
        kopf = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream", **(headers or {})}
        if token:
            kopf["Authorization"] = "Bearer " + token
        verbindung.request(method, path, body=None if body is None else json.dumps(body), headers=kopf)
        antwort = verbindung.getresponse()
        text = antwort.read().decode()
        verbindung.close()
        return antwort.status, (json.loads(text) if text else None), dict(antwort.getheaders())

    def rpc(self, method, params=None, modern=True, **mehr):
        status, antwort, _ = self.http("POST", "/mcp", {"jsonrpc": "2.0", "id": 5, "method": method, "params": params or {}},
                                       MODERN if modern else None, **mehr)
        self.assertEqual(status, 200, antwort)
        self.assertEqual(antwort["id"], 5)
        return antwort

    def strom(self, params, method="events/stream"):
        """Opens a stream; -> (connection, function that reads the next message or None after `warte` seconds)."""
        verbindung = http.client.HTTPConnection("127.0.0.1", self.port, timeout=5)
        verbindung.request("POST", "/mcp", body=json.dumps({"jsonrpc": "2.0", "id": "abo-1", "method": method, "params": params}),
                           headers={"Authorization": "Bearer " + TOKEN, "Content-Type": "application/json", "Accept": "application/json, text/event-stream", **MODERN})
        antwort = verbindung.getresponse()
        self.addCleanup(verbindung.close)

        def lies():
            while True:
                zeile = antwort.fp.readline().decode()
                if not zeile:
                    return None
                if zeile.startswith("data: "):
                    return json.loads(zeile[6:])
        return antwort, lies

    # ---- handshake and tools ------------------------------------------------------------------

    def test_health_says_only_ok_and_version(self):
        status, antwort, _ = self.http("GET", "/health", token=None)
        self.assertEqual((status, antwort), (200, {"status": "ok", "version": __version__}))
        self.assertEqual(self.http("GET", "/mcp")[0], 405)
        self.assertEqual(self.http("GET", "/anderes")[0], 404)

    def test_modern_handshake(self):
        antwort = self.rpc("server/discover")["result"]
        self.assertIn("2026-07-28", antwort["supportedVersions"])
        self.assertIn("io.modelcontextprotocol/events", antwort["capabilities"]["extensions"])
        self.assertEqual(antwort["_meta"]["io.modelcontextprotocol/serverInfo"]["title"], "Demo-Bank")
        self.assertEqual(antwort["resultType"], "complete")
        werkzeuge = self.rpc("tools/list")["result"]
        self.assertEqual([w["name"] for w in werkzeuge["tools"]], ["describe_database", "run_sql", "customer_overview"])
        self.assertIsInstance(werkzeuge["ttlMs"], int)          # opencode 2.4.4 refuses a list without these
        self.assertIn(werkzeuge["cacheScope"], ("public", "private"))
        for w in werkzeuge["tools"]:
            self.assertEqual(w["inputSchema"]["type"], "object")
            self.assertGreater(len(w["description"]), 60)

    def test_older_handshake(self):
        antwort = self.rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "t", "version": "1"}}, modern=False)["result"]
        self.assertEqual(antwort["protocolVersion"], "2025-06-18")
        self.assertEqual(antwort["serverInfo"]["name"], "demo-bank")
        self.assertNotIn("resultType", antwort)
        self.assertEqual(self.http("POST", "/mcp", {"jsonrpc": "2.0", "method": "notifications/initialized"})[0], 202)
        self.assertNotIn("ttlMs", self.rpc("tools/list", modern=False)["result"])
        status, stapel, _ = self.http("POST", "/mcp", [{"jsonrpc": "2.0", "id": 1, "method": "ping"}, {"jsonrpc": "2.0", "id": 2, "method": "tools/list"}])
        self.assertEqual((status, [a["id"] for a in stapel]), (200, [1, 2]))

    def test_tool_calls(self):
        text = lambda antwort: antwort["result"]["content"][0]["text"]
        antwort = self.rpc("tools/call", {"name": "describe_database", "arguments": {}})
        self.assertFalse(antwort["result"]["isError"])
        self.assertIn("kunden (", text(antwort))
        antwort = self.rpc("tools/call", {"name": "run_sql", "arguments": {"query": "SELECT count(*) AS n FROM wertpapiere"}})
        self.assertEqual(text(antwort), "n\n80\n(1 row)")
        antwort = self.rpc("tools/call", {"name": "run_sql", "arguments": {"query": "UPDATE konten SET saldo_cent = 0"}})
        self.assertTrue(antwort["result"]["isError"])
        self.assertIn("read-only", text(antwort))
        self.assertIn("Kunde 100017", text(self.rpc("tools/call", {"name": "customer_overview", "arguments": {"customer": "100017"}})))
        self.assertEqual(self.rpc("tools/call", {"name": "drop_everything"})["error"]["code"], -32602)
        self.assertEqual(self.rpc("resources/list")["error"]["code"], -32601)
        self.assertEqual(self.http("POST", "/mcp", None, token=TOKEN)[0], 400)
        self.assertEqual(pruefe(self.dienst.bank.pfad), [])

    # ---- who may call -------------------------------------------------------------------------

    def test_key_is_needed(self):
        frage = {"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
        for token in (None, "falsch", "lru-unbekannt", TOKEN + "x"):
            status, antwort, kopf = self.http("POST", "/mcp", frage, token=token)
            self.assertEqual((status, antwort), (401, {"error": "unauthorized"}), token)
            self.assertIn("Bearer", kopf["WWW-Authenticate"])
        self.assertEqual(self.http("POST", "/mcp", frage, token="lru-gut")[0], 200)
        # The router's answer is remembered: the second call does not ask again.
        vorher = len(self.gefragt)
        self.assertEqual(self.http("POST", "/mcp", frage, token="lru-gut")[0], 200)
        self.assertEqual(len(self.gefragt), vorher)
        # The router does not answer and the key was never seen: 503, not 401 – the device shall try again.
        self.assertEqual(self.http("POST", "/mcp", frage, token="lru-router-weg")[0], 503)
        # A stream needs the key too.
        self.assertEqual(self.http("POST", "/mcp", {"jsonrpc": "2.0", "id": 1, "method": "events/stream", "params": {"name": "buchung.neu"}}, token="falsch")[0], 401)
        log = self.log.getvalue()
        self.assertIn("user=17", log)
        for geheim in (TOKEN, "lru-gut", "lru-unbekannt", self.dienst.steuerung):
            self.assertNotIn(geheim, log)

    def test_control_is_for_the_local_tool_only(self):
        auftrag = {"aktion": "status"}
        self.assertEqual(self.http("POST", "/steuerung", auftrag, token=TOKEN)[0], 403)        # a user's key does not open it
        self.assertEqual(self.http("POST", "/steuerung", auftrag, token=None)[0], 403)
        self.assertEqual(self.http("POST", "/steuerung", auftrag, token=self.dienst.steuerung, headers={"CF-Connecting-IP": "203.0.113.9"})[0], 403)
        self.assertEqual(self.http("POST", "/steuerung", auftrag, token=self.dienst.steuerung, headers={"X-Forwarded-For": "203.0.113.9"})[0], 403)
        status, antwort, _ = self.http("POST", "/steuerung", auftrag, token=self.dienst.steuerung)
        self.assertEqual((status, antwort["ok"], antwort["version"]), (200, True, __version__))
        self.assertFalse(self.http("POST", "/steuerung", {"aktion": "ereignis", "art": "unsinn"}, token=self.dienst.steuerung)[1]["ok"])
        self.assertEqual((Path(self.ordner.name) / "steuerung.token").stat().st_mode & 0o777, 0o600)
        # Over MCP nothing writes: there is no such tool and no such method.
        self.assertNotIn("ereignis", json.dumps(self.rpc("tools/list")["result"]["tools"]))

    # ---- events -------------------------------------------------------------------------------

    def test_events_list(self):
        antwort = self.rpc("events/list")["result"]
        self.assertEqual(len(antwort["events"]), 7)
        self.assertIsInstance(antwort["ttlMs"], int)
        self.assertIn(antwort["cacheScope"], ("public", "private"))
        for e in antwort["events"]:
            self.assertEqual(set(e), {"name", "title", "description", "delivery", "inputSchema", "payloadSchema"})

    def test_events_poll(self):
        bank = self.dienst.bank
        anfang = self.rpc("events/poll", {"name": "kurs.sprung"})["result"]
        self.assertEqual((anfang["events"], anfang["cursor"]), ([], str(bank.letztes_ereignis())))
        bank.kurs(0.4)
        bank.kurssprung()
        bank.buchung()
        antwort = self.rpc("events/poll", {"name": "kurs.sprung", "cursor": anfang["cursor"]})["result"]
        self.assertEqual(len(antwort["events"]), 1)
        ereignis = antwort["events"][0]
        self.assertEqual(ereignis["name"], "kurs.sprung")
        self.assertGreaterEqual(abs(ereignis["data"]["aenderung_prozent"]), 5)
        self.assertRegex(ereignis["timestamp"], r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$")
        self.assertEqual(antwort["cursor"], str(bank.letztes_ereignis()))
        self.assertEqual(self.rpc("events/poll", {"name": "kurs.sprung", "cursor": antwort["cursor"]})["result"]["events"], [])
        self.assertEqual(len(self.rpc("events/poll", {"name": "kurs.sprung", "cursor": anfang["cursor"], "arguments": {"ab_prozent": 0.1}})["result"]["events"]), 2)
        self.assertEqual(self.rpc("events/poll", {"name": "gibt.es.nicht"})["error"]["code"], -32023)
        self.assertEqual(self.rpc("events/poll", {"name": "buchung.gross", "arguments": {"ab_betrag_eur": "viel"}})["error"]["code"], -32602)

    def test_events_stream(self):
        bank = self.dienst.bank
        antwort, lies = self.strom({"name": "buchung.gross", "arguments": {"ab_betrag_eur": 5000}, "cursor": None})
        self.assertEqual(antwort.status, 200)
        self.assertTrue(antwort.getheader("Content-Type").startswith("text/event-stream"))
        self.assertIn("no-cache", antwort.getheader("Cache-Control"))
        aktiv = lies()
        self.assertEqual(aktiv["method"], "notifications/events/active")
        self.assertEqual(aktiv["params"]["_meta"]["io.modelcontextprotocol/subscriptionId"], "abo-1")
        self.assertEqual(aktiv["params"]["cursor"], str(bank.letztes_ereignis()))
        bank.kurssprung()                   # another kind: not for this subscriber
        bank.grosse_buchung(4000)           # under its threshold
        nummer = bank.grosse_buchung(25000)["transaktion_id"]
        beginn = time.monotonic()
        ereignis = lies()
        while ereignis["method"] == "notifications/events/heartbeat":
            ereignis = lies()
        self.assertLess(time.monotonic() - beginn, 2, "an event arrives at once")
        self.assertEqual(ereignis["method"], "notifications/events/event")
        p = ereignis["params"]
        self.assertEqual((p["name"], p["data"]["transaktion_id"], abs(p["data"]["betrag_eur"])), ("buchung.gross", nummer, 25000.0))
        self.assertEqual(p["_meta"]["io.modelcontextprotocol/subscriptionId"], "abo-1")
        self.assertEqual(p["cursor"], str(bank.letztes_ereignis()))
        # Quiet: a heartbeat keeps the line open and carries the cursor.
        herz = lies()
        self.assertEqual(herz["method"], "notifications/events/heartbeat")
        self.assertEqual(herz["params"]["cursor"], p["cursor"])
        self.assertGreaterEqual(self.dienst.stroeme, 1)
        # Coming back with the cursor from before the event: it is delivered again, nothing is lost.
        _, wieder = self.strom({"name": "buchung.gross", "cursor": aktiv["params"]["cursor"]})
        self.assertEqual(wieder()["method"], "notifications/events/active")
        self.assertEqual(wieder()["params"]["data"]["transaktion_id"], nummer)

    def test_stream_refusals_and_listen(self):
        status, antwort, _ = self.http("POST", "/mcp", {"jsonrpc": "2.0", "id": 1, "method": "events/stream", "params": {"name": "gibt.es.nicht"}}, MODERN)
        self.assertEqual((status, antwort["error"]["code"]), (200, -32023))
        status, antwort, _ = self.http("POST", "/mcp", {"jsonrpc": "2.0", "id": 1, "method": "events/stream", "params": {"name": "kunde.neu"}},
                                       {**MODERN, "Accept": "application/json"})
        self.assertEqual(antwort["error"]["code"], -32026)
        antwort, lies = self.strom({"notifications": {"toolsListChanged": True}}, method="subscriptions/listen")
        self.assertEqual(antwort.status, 200)
        bestaetigt = lies()
        self.assertEqual(bestaetigt["method"], "notifications/subscriptions/acknowledged")
        self.assertEqual(bestaetigt["params"]["notifications"], {"toolsListChanged": True})

    def test_closed_streams_are_let_go(self):
        vorher = self.dienst.stroeme
        verbindungen = []
        for _ in range(5):
            antwort, lies = self.strom({"name": "buchung.neu"})
            lies()
            verbindungen.append(antwort)
        self.assertEqual(self.dienst.stroeme, vorher + 5)
        for antwort in verbindungen:
            antwort.close()
        ende = time.monotonic() + 5
        while self.dienst.stroeme > vorher and time.monotonic() < ende:
            self.dienst.bank.buchung()
            time.sleep(0.1)
        self.assertEqual(self.dienst.stroeme, vorher)


if __name__ == "__main__":
    unittest.main()
