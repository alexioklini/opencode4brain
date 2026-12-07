"""The connector as a service: MCP over streamable HTTP at /mcp, plus /health.

Hand-written on the standard library, in the way of tools/konnektoren_vorpruefung/probe_mcp.py:
the events extension (SEP-3415) is not part of the official Python SDK (mcp 2.3.0), and opencode
2.4.4 wants `ttlMs` and `cacheScope` in list answers of protocol 2026-07-28.

- Every request stands for itself (no session): 2026-07-28 with `server/discover`, and the
  older `initialize` for other clients. Several devices at once: one thread per request.
- `events/stream` and `subscriptions/listen` answer with an event stream (text/event-stream)
  that stays open; everything else with one JSON answer.
- /mcp needs `Authorization: Bearer <key>`: the user's router key (asked at the LLM router,
  identity.py) or the static token DEMO_BANK_TOKEN (tests, local runs).
- /steuerung is for demo_bank_ctl.py on this machine: it opens only with the token the service
  writes into its data folder at every start. The service sits behind a tunnel, so the caller's
  address proves nothing; a request that carries a forwarding header is refused all the same,
  and the tunnel should pass only /mcp and /health.
"""
from __future__ import annotations

import hmac
import json
import os
import secrets
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from . import __version__, ereignisse, werkzeuge
from .bank import AUF_WUNSCH, LIVE_MAX, Bank
from .identity import PREFIX, Identity, Unreachable

EXT = "io.modelcontextprotocol/events"
SUBSCRIPTION = "io.modelcontextprotocol/subscriptionId"
MODERN = "2026-07-28"
LEGACY = ["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"]
INFO = {"name": "demo-bank", "title": "Demo-Bank", "version": __version__}
HINWEIS = ("Demo-Bank: fictitious bank data (customers, accounts, securities, depots, transactions) in German. "
           "Call describe_database first, then query with run_sql (read-only SQL). Amounts are in cents.")
CAPS = {"tools": {"listChanged": False}, "extensions": {EXT: {"listChanged": False}}}
HERZSCHLAG = 15.0
KOERPER_MAX = 1 << 20
STROEME_MAX = 400
NOT_FOUND, UNSUPPORTED, INVALID = -32023, -32026, -32602


def heim() -> Path:
    return Path(os.environ.get("DEMO_BANK_HOME", "~/.demo-bank")).expanduser()


class Dienst:
    """What the requests share: the bank, who may call, how many streams are open."""

    def __init__(self, bank: Bank, *, token: str = "", identity: Identity | None = None, steuerung: str = "", spur: str = "",
                 herzschlag: float = HERZSCHLAG, melde=print):
        self.bank, self.token, self.identity, self.steuerung = bank, token, identity, steuerung
        self.spur, self.herzschlag, self.melde = spur, herzschlag, melde
        self.sperre = threading.Lock()
        self.stroeme = 0
        self.halt = threading.Event()

    def wer(self, kopf: str) -> tuple[int, str]:
        """(200, who) · (401, "") · (503, "") for the Authorization header of a request."""
        schluessel = kopf[7:].strip() if kopf[:7].lower() == "bearer " else ""
        if not schluessel:
            return 401, ""
        if self.token and hmac.compare_digest(schluessel.encode(), self.token.encode()):
            return 200, "token"
        if self.identity and self.identity.url and schluessel.startswith(PREFIX):
            try:
                person = self.identity.who(schluessel)
            except Unreachable:
                return 503, ""
            if person is not None:
                return 200, f"user={person}"
        return 401, ""

    def spure(self, was: dict) -> None:
        """DEMO_BANK_TRACE=<file>: the messages as they come and go (never headers), for probing."""
        if self.spur:
            with self.sperre, open(self.spur, "a", encoding="utf-8") as f:
                f.write(json.dumps({"t": round(time.time(), 3), **was}, ensure_ascii=False) + "\n")


def antworte(dienst: Dienst, msg: dict, modern: bool) -> dict:
    """The answer to one JSON-RPC request that is answered at once."""
    method, mid, params = msg.get("method"), msg.get("id"), msg.get("params") or {}

    def ok(result: dict) -> dict:
        if modern:
            result.setdefault("resultType", "complete")
            if method in ("tools/list", "events/list"):      # opencode 2.4.4 wants both in lists
                result.setdefault("ttlMs", 300000)
                result.setdefault("cacheScope", "public")
        return {"jsonrpc": "2.0", "id": mid, "result": result}

    def err(code: int, text: str) -> dict:
        return {"jsonrpc": "2.0", "id": mid, "error": {"code": code, "message": text}}

    if method == "initialize":
        want = params.get("protocolVersion")
        return ok({"protocolVersion": want if want in LEGACY else LEGACY[0], "capabilities": CAPS, "serverInfo": INFO, "instructions": HINWEIS})
    if method == "server/discover":
        return ok({"supportedVersions": [MODERN] + LEGACY, "capabilities": CAPS, "instructions": HINWEIS,
                   "_meta": {"io.modelcontextprotocol/serverInfo": INFO}})
    if method == "ping":
        return ok({})
    if method == "tools/list":
        return ok({"tools": werkzeuge.WERKZEUGE})
    if method == "tools/call":
        try:
            ergebnis = werkzeuge.rufe(dienst.bank.pfad, params.get("name"), params.get("arguments") or {})
        except Exception as fehler:  # noqa: BLE001 - the model gets a sentence, the log the reason
            dienst.melde(f"tools/call {params.get('name')}: {type(fehler).__name__}: {fehler}")
            ergebnis = ("The demo bank could not answer just now. Try again.", True)
        if ergebnis is None:
            return err(INVALID, f"Unknown tool {params.get('name')!r}. Tools: " + ", ".join(w["name"] for w in werkzeuge.WERKZEUGE))
        return ok({"content": [{"type": "text", "text": ergebnis[0]}], "isError": ergebnis[1]})
    if method == "events/list":
        return ok({"events": ereignisse.LISTE})
    if method == "events/poll":
        fehler = abo_fehler(params)
        if fehler:
            return err(*fehler)
        name, filter_ = params["name"], abo_filter(params)
        stand, truncated = abo_anfang(dienst.bank, params.get("cursor"))
        zeilen = dienst.bank.ereignisse_nach(stand, 500)
        treffer = [ereignisse.nachricht(name, z) for z in zeilen if ereignisse.passt(name, filter_, z[2], json.loads(z[3]))]
        if zeilen:
            stand = zeilen[-1][0]
        return ok({"events": treffer, "cursor": str(stand), "truncated": truncated, "hasMore": len(zeilen) == 500, "nextPollMs": 15000})
    if method in ("events/stream", "subscriptions/listen"):
        return err(UNSUPPORTED, "This request is answered as an event stream: send Accept: text/event-stream.")
    return err(-32601, "Method not found: " + str(method))


def abo_filter(params: dict) -> dict:
    filter_ = params.get("arguments", params.get("args"))
    return filter_ if isinstance(filter_, dict) else {}


def abo_fehler(params: dict) -> tuple[int, str] | None:
    name = params.get("name")
    if name not in ereignisse.ZEILENART:
        return NOT_FOUND, f"Unknown event {name!r}. Events: " + ", ".join(ereignisse.ZEILENART)
    falsch = ereignisse.pruefe_filter(name, abo_filter(params))
    return (INVALID, f"Arguments of {name}: {falsch}") if falsch else None


def abo_anfang(bank: Bank, cursor) -> tuple[int, bool]:
    """Where a subscriber goes on: (number of the last event it has, whether some were lost).
    Without a cursor it starts now."""
    letztes = bank.letztes_ereignis()
    try:
        stand = int(cursor)
    except (TypeError, ValueError):
        return letztes, False
    if stand < 0 or stand > letztes:
        return letztes, False
    return stand, stand + 1 < bank.aeltestes_ereignis() and stand < letztes


class Anfrage(BaseHTTPRequestHandler):
    dienst: Dienst
    protocol_version = "HTTP/1.1"
    server_version = "demo-bank/" + __version__
    sys_version = ""

    def log_message(self, *a):   # the default writes the request line; ours follows below
        pass

    def notiere(self, status: int, was: str = "", wer: str = "") -> None:
        dauer = int((time.monotonic() - self.beginn) * 1000)
        self.dienst.melde(f"{time.strftime('%Y-%m-%d %H:%M:%S')} {self.command} {self.path.split('?')[0]} {was} -> {status} {dauer}ms {wer}".rstrip())

    def sende(self, status: int, body=None, kopf: dict | None = None) -> None:
        data = b"" if body is None else json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        for k, v in (kopf or {}).items():
            self.send_header(k, v)
        if data:
            self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def lies(self) -> bytes | None:
        try:
            laenge = int(self.headers.get("Content-Length") or 0)
        except ValueError:
            laenge = -1
        if laenge < 0 or laenge > KOERPER_MAX:
            self.close_connection = True
            self.sende(413, {"error": "request too large"})
            return None
        return self.rfile.read(laenge)

    def do_GET(self):
        self.beginn = time.monotonic()
        pfad = self.path.split("?")[0]
        if pfad == "/health":
            return self.sende(200, {"status": "ok", "version": __version__})
        if pfad == "/mcp":
            return self.sende(405, {"error": "POST only"}, {"Allow": "POST"})
        self.sende(404, {"error": "not found"})

    def do_DELETE(self):
        self.beginn = time.monotonic()
        self.sende(200 if self.path.split("?")[0] == "/mcp" else 404, {})

    def do_POST(self):
        self.beginn = time.monotonic()
        pfad = self.path.split("?")[0]
        roh = self.lies()
        if roh is None:
            return
        if pfad == "/steuerung":
            return self.steuere(roh)
        if pfad != "/mcp":
            return self.sende(404, {"error": "not found"})
        status, wer = self.dienst.wer(self.headers.get("Authorization", ""))
        if status == 401:
            self.notiere(401)
            return self.sende(401, {"error": "unauthorized"}, {"WWW-Authenticate": 'Bearer realm="demo-bank"'})
        if status == 503:
            self.notiere(503)
            return self.sende(503, {"error": "the user management does not answer; the key could not be checked"}, {"Retry-After": "10"})
        try:
            msg = json.loads(roh)
        except ValueError:
            return self.sende(400, {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "Parse error"}})
        self.dienst.spure({"in": msg, "accept": self.headers.get("Accept", ""), "version": self.headers.get("MCP-Protocol-Version", "")})
        if isinstance(msg, list):      # a batch, as older clients may send it
            antworten = [antworte(self.dienst, m, False) for m in msg if isinstance(m, dict) and m.get("id") is not None]
            return self.sende(200, antworten) if antworten else self.sende(202)
        if not isinstance(msg, dict):
            return self.sende(400, {"jsonrpc": "2.0", "id": None, "error": {"code": -32600, "message": "Invalid request"}})
        if msg.get("id") is None:
            return self.sende(202)
        params = msg.get("params") if isinstance(msg.get("params"), dict) else {}
        msg["params"] = params
        meta = params.get("_meta") if isinstance(params.get("_meta"), dict) else {}
        modern = (self.headers.get("MCP-Protocol-Version") == MODERN or msg.get("method") == "server/discover"
                  or meta.get("io.modelcontextprotocol/protocolVersion") == MODERN)
        method = str(msg.get("method"))
        was = method + (" " + str(params.get("name")) if method in ("tools/call", "events/stream", "events/poll") else "")
        if method in ("events/stream", "subscriptions/listen") and "text/event-stream" in self.headers.get("Accept", ""):
            return self.stroeme(msg, was, wer)
        antwort = antworte(self.dienst, msg, modern)
        self.dienst.spure({"out": antwort if method != "tools/call" else {"id": msg.get("id"), "result": "…"}})
        self.notiere(200, was, wer)
        self.sende(200, antwort)

    # ---- streams ------------------------------------------------------------------------------

    def schreibe(self, nachricht: dict | None) -> None:
        """One frame of the event stream; None is a comment line that only keeps the line open."""
        if nachricht is None:
            self.wfile.write(b": ping\n\n")
        else:
            self.dienst.spure({"stream": nachricht})
            self.wfile.write(b"event: message\ndata: " + json.dumps(nachricht, ensure_ascii=False).encode() + b"\n\n")
        self.wfile.flush()

    def stroeme(self, msg: dict, was: str, wer: str) -> None:
        dienst, mid, params, method = self.dienst, msg["id"], msg["params"], msg["method"]
        fehler = abo_fehler(params) if method == "events/stream" else None
        with dienst.sperre:
            voll = dienst.stroeme >= STROEME_MAX
            if not fehler and not voll:
                dienst.stroeme += 1
        if fehler or voll:
            code, text = fehler or (-32000, "Too many open streams. Try again later.")
            self.notiere(200, was + " refused", wer)
            return self.sende(200, {"jsonrpc": "2.0", "id": mid, "error": {"code": code, "message": text}})
        self.close_connection = True
        try:
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Cache-Control", "no-cache, no-transform")
            self.send_header("X-Accel-Buffering", "no")
            self.send_header("Connection", "close")
            self.end_headers()
            self.notiere(200, was + " stream opened", wer)
            meta = {SUBSCRIPTION: mid}
            if method == "subscriptions/listen":
                self.schreibe({"jsonrpc": "2.0", "method": "notifications/subscriptions/acknowledged",
                               "params": {**{k: v for k, v in params.items() if k != "_meta"}, "_meta": meta}})
                while not dienst.halt.wait(dienst.herzschlag):
                    self.schreibe(None)
                return
            name, filter_ = params["name"], abo_filter(params)
            stand, truncated = abo_anfang(dienst.bank, params.get("cursor"))
            self.schreibe({"jsonrpc": "2.0", "method": "notifications/events/active",
                           "params": {"cursor": str(stand), "truncated": truncated, "heartbeatMs": int(dienst.herzschlag * 1000), "_meta": meta}})
            zuletzt = time.monotonic()
            while not dienst.halt.is_set():
                zeilen = dienst.bank.ereignisse_nach(stand, 200)
                for zeile in zeilen:
                    stand = zeile[0]
                    if ereignisse.passt(name, filter_, zeile[2], json.loads(zeile[3])):
                        self.schreibe({"jsonrpc": "2.0", "method": "notifications/events/event",
                                       "params": {**ereignisse.nachricht(name, zeile), "_meta": meta}})
                        zuletzt = time.monotonic()
                if zeilen:
                    continue
                if time.monotonic() - zuletzt >= dienst.herzschlag:
                    self.schreibe({"jsonrpc": "2.0", "method": "notifications/events/heartbeat", "params": {"cursor": str(stand), "_meta": meta}})
                    zuletzt = time.monotonic()
                with dienst.bank.neues:
                    dienst.bank.neues.wait(min(1.0, dienst.herzschlag))
        except (BrokenPipeError, ConnectionResetError, OSError):
            pass       # the subscriber went away
        finally:
            with dienst.sperre:
                dienst.stroeme -= 1

    # ---- demo_bank_ctl.py ---------------------------------------------------------------------

    def steuere(self, roh: bytes) -> None:
        dienst = self.dienst
        gegeben = self.headers.get("Authorization", "")
        weitergeleitet = any(self.headers.get(k) for k in ("X-Forwarded-For", "Forwarded", "CF-Connecting-IP", "CF-Ray", "X-Real-IP"))
        if (weitergeleitet or not dienst.steuerung
                or not hmac.compare_digest(gegeben.encode(), ("Bearer " + dienst.steuerung).encode())):
            self.notiere(403)
            return self.sende(403, {"error": "forbidden"})
        try:
            auftrag = json.loads(roh or b"{}")
            aktion = auftrag.get("aktion")
            if aktion == "ereignis":
                ergebnis = {"ok": True, **dienst.bank.auf_wunsch(str(auftrag.get("art")))}
            elif aktion == "zuruecksetzen":
                dienst.bank.zuruecksetzen()
                ergebnis = {"ok": True}
            elif aktion == "status":
                ergebnis = {"ok": True, "version": __version__, "live_buchungen": dienst.bank.live_buchungen(),
                            "letztes_ereignis": dienst.bank.letztes_ereignis(), "offene_stroeme": dienst.stroeme}
            else:
                ergebnis = {"ok": False, "error": "aktion: ereignis | zuruecksetzen | status"}
        except ValueError as fehler:
            ergebnis = {"ok": False, "error": str(fehler), "arten": sorted(AUF_WUNSCH)}
        self.notiere(200, "steuerung")
        self.sende(200, ergebnis)


class Server(ThreadingHTTPServer):
    daemon_threads = True
    request_queue_size = 128
    allow_reuse_address = True


def starte(host: str, port: int, *, ordner: Path | None = None, token: str | None = None, router: str | None = None,
           je_minute: float | None = None, seed: int | None = None, live_max: int | None = None, melde=print) -> tuple[Server, Dienst]:
    """Builds the bank and the server; `server.serve_forever()` runs it. Settings not given come
    from the environment (DEMO_BANK_…)."""
    env = os.environ.get
    ordner = Path(ordner) if ordner else heim()
    token = env("DEMO_BANK_TOKEN", "").strip() if token is None else token
    router = env("DEMO_BANK_ROUTER_URL", "").strip() if router is None else router
    if not token and not router:
        raise SystemExit("Neither DEMO_BANK_ROUTER_URL nor DEMO_BANK_TOKEN is set: nobody could sign in. Set one of them.")
    je_minute = float(env("DEMO_BANK_PRO_MINUTE", "3")) if je_minute is None else je_minute
    if seed is None and env("DEMO_BANK_SEED"):
        seed = int(env("DEMO_BANK_SEED"))
    bank = Bank(ordner, seed=seed, live_max=int(env("DEMO_BANK_LIVE_MAX", LIVE_MAX)) if live_max is None else live_max)
    steuerung = secrets.token_urlsafe(32)
    datei = ordner / "steuerung.token"
    datei.touch(mode=0o600, exist_ok=True)
    os.chmod(datei, 0o600)
    datei.write_text(steuerung, encoding="utf-8")
    identity = Identity(router, ttl=float(env("DEMO_BANK_IDENTITY_TTL", "120"))) if router else None
    dienst = Dienst(bank, token=token, identity=identity, steuerung=steuerung, spur=env("DEMO_BANK_TRACE", ""), melde=melde)
    server = Server((host, port), type("Anfrage", (Anfrage,), {"dienst": dienst}))
    threading.Thread(target=bank.laufe, args=(je_minute, dienst.halt, melde), daemon=True, name="simulator").start()
    return server, dienst
