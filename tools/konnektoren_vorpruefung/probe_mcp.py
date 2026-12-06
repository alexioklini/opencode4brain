#!/usr/bin/env python3
"""Test-MCP-Server für die Vorprüfung „Skills und Konnektoren“ (ohne Abhängigkeiten).

  stdio:  python3 probe_mcp.py
  HTTP:   python3 probe_mcp.py --http 18931 [--token GEHEIM | --oauth]

Zwei Werkzeuge (probe_echo, probe_zeit) und die Events-Erweiterung (SEP-3415,
io.modelcontextprotocol/events) mit zwei Ereignisarten. Spricht den alten Protokollstand
(initialize) und den neuen (server/discover, 2026-07-28).
--token: verlangt „Authorization: Bearer GEHEIM“, sonst 401.
--oauth: spielt zusätzlich einen OAuth-Server (Registrierung, /authorize leitet sofort mit
         code zurück, /token gibt ein Token aus). Nur für die Probe, keine Sicherheit.
PROBE_MCP_LOG=<Datei>: schreibt jede ein- und ausgehende Nachricht mit.
PROBE_MCP_EXTRA=<n>: n weitere Werkzeuge (probe_extra_00 …).
"""
import json, os, sys, time, threading, secrets, urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

EXT = "io.modelcontextprotocol/events"
MODERN = "2026-07-28"
LEGACY = ["2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"]
INFO = {"name": "probe-mcp", "title": "Probe-Konnektor", "version": "0.1.0"}
LOG = os.environ.get("PROBE_MCP_LOG")
LOCK = threading.Lock()

TOOLS = [
    {"name": "probe_echo", "description": "Gibt den Text zurück, mit dem Zusatz PROBE-ECHO.",
     "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}},
    {"name": "probe_zeit", "description": "Nennt die Uhrzeit des Probe-Konnektors.",
     "inputSchema": {"type": "object", "properties": {}}},
]
# PROBE_MCP_EXTRA=<n>: n weitere Werkzeuge, um zu sehen, wie viele opencode im Katalog zeigt.
for _i in range(int(os.environ.get("PROBE_MCP_EXTRA") or 0)):
    TOOLS.append({"name": "probe_extra_%02d" % _i, "description": "Zusatzwerkzeug %d der Probe: gibt die Zahl %d zurück." % (_i, _i),
                  "inputSchema": {"type": "object", "properties": {"hinweis": {"type": "string"}}}})
EVENTS = [
    {"name": "probe.tick", "description": "Löst alle paar Sekunden aus.",
     "delivery": ["push", "poll"],
     "inputSchema": {"type": "object", "properties": {
         "every_seconds": {"type": "integer", "default": 5, "description": "Abstand in Sekunden"}}},
     "payloadSchema": {"type": "object", "properties": {
         "n": {"type": "integer"}, "at": {"type": "string"}}}},
    {"name": "probe.mail", "description": "Löst aus, wenn eine Probe-Nachricht eintrifft.",
     "delivery": ["push", "poll"],
     "inputSchema": {"type": "object", "properties": {
         "from": {"type": "string", "description": "Muster für den Absender"},
         "priority": {"type": "string", "enum": ["hoch", "normal"]}}},
     "payloadSchema": {"type": "object", "properties": {
         "from": {"type": "string"}, "subject": {"type": "string"}}}},
]
CAPS = {"tools": {"listChanged": False}, "extensions": {EXT: {"listChanged": True}}}


def log(direction, msg):
    if not LOG:
        return
    with LOCK, open(LOG, "a") as f:
        f.write(json.dumps({"t": round(time.time(), 3), "dir": direction, "msg": msg}, ensure_ascii=False) + "\n")


def handle(msg, state, notify=None):
    """Antwortet auf eine JSON-RPC-Nachricht; None bei Mitteilungen ohne Antwort."""
    method, mid, params = msg.get("method"), msg.get("id"), msg.get("params") or {}
    if mid is None:
        return None

    def ok(result):
        if state.get("modern"):
            result.setdefault("resultType", "complete")
            if method in ("tools/list", "events/list"):  # opencode 2.4.4 verlangt beides bei Listen
                result.setdefault("ttlMs", 60000)
                result.setdefault("cacheScope", "private")
        return {"jsonrpc": "2.0", "id": mid, "result": result}

    def err(code, text):
        return {"jsonrpc": "2.0", "id": mid, "error": {"code": code, "message": text}}

    if method == "initialize":
        want = params.get("protocolVersion")
        state["modern"] = False
        return ok({"protocolVersion": want if want in LEGACY else LEGACY[0], "capabilities": CAPS,
                   "serverInfo": INFO, "instructions": "Probe-Konnektor für die Vorprüfung."})
    if method == "server/discover":
        state["modern"] = True
        return ok({"supportedVersions": [MODERN] + LEGACY, "capabilities": CAPS,
                   "instructions": "Probe-Konnektor für die Vorprüfung.",
                   "_meta": {"io.modelcontextprotocol/serverInfo": INFO}})
    if method == "ping":
        return ok({})
    if method == "tools/list":
        return ok({"tools": TOOLS})
    if method == "tools/call":
        name, args = params.get("name"), params.get("arguments") or {}
        if name == "probe_echo":
            text = "PROBE-ECHO: " + str(args.get("text", ""))
        elif name == "probe_zeit":
            text = "PROBE-ZEIT: " + time.strftime("%H:%M:%S")
        elif str(name).startswith("probe_extra_"):
            text = "PROBE-EXTRA: " + name[-2:]
        else:
            return err(-32602, "Unbekanntes Werkzeug " + str(name))
        return ok({"content": [{"type": "text", "text": text}], "isError": False})
    if method == "events/list":
        return ok({"events": EVENTS})
    if method == "events/poll":
        if params.get("name") not in [e["name"] for e in EVENTS]:
            return err(-32023, "NotFound")
        return ok({"events": [], "cursor": "c0", "truncated": False, "hasMore": False, "nextPollMs": 30000})
    if method == "events/stream":
        if params.get("name") not in [e["name"] for e in EVENTS]:
            return err(-32023, "NotFound")
        if notify:  # Bestätigung und ein Ereignis; der Strom bleibt offen (keine Antwort).
            meta = {"io.modelcontextprotocol/subscriptionId": mid}
            notify({"jsonrpc": "2.0", "method": "notifications/events/active",
                    "params": {"cursor": "c0", "truncated": False, "heartbeatMs": 15000, "_meta": meta}})
            data = {"n": 1, "at": time.strftime("%H:%M:%S")} if params["name"] == "probe.tick" else \
                   {"from": "probe@example.org", "subject": "Probe"}
            notify({"jsonrpc": "2.0", "method": "notifications/events/event",
                    "params": {"eventId": "evt_1", "name": params["name"], "timestamp": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                               "data": data, "cursor": "c1", "_meta": meta}})
            state.setdefault("streams", []).append(mid)
            return None
        return err(-32026, "Unsupported")
    if method == "subscriptions/listen":
        if notify:
            notify({"jsonrpc": "2.0", "method": "notifications/subscriptions/acknowledged",
                    "params": {**{k: v for k, v in params.items() if k != "_meta"},
                               "_meta": {"io.modelcontextprotocol/subscriptionId": mid}}})
            return None
        return err(-32601, "Method not found")
    return err(-32601, "Method not found: " + str(method))


def stdio():
    state = {}

    def send(m):
        log("out", m)
        with LOCK:
            sys.stdout.write(json.dumps(m, ensure_ascii=False) + "\n")
            sys.stdout.flush()

    def heartbeat():
        while True:
            time.sleep(10)
            for sid in state.get("streams", []):
                send({"jsonrpc": "2.0", "method": "notifications/events/heartbeat",
                      "params": {"cursor": "c1", "_meta": {"io.modelcontextprotocol/subscriptionId": sid}}})
    threading.Thread(target=heartbeat, daemon=True).start()
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except ValueError:
            continue
        log("in", msg)
        for m in (msg if isinstance(msg, list) else [msg]):
            answer = handle(m, state, send)
            if answer is not None:
                send(answer)


class Http(BaseHTTPRequestHandler):
    token = None      # fester Schlüssel oder ausgegebenes OAuth-Token
    oauth = False
    codes, tokens = set(), set()
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def base(self):
        return "http://%s" % self.headers.get("Host", "127.0.0.1")

    def reply(self, code, body=None, headers=None, ctype="application/json"):
        data = b"" if body is None else (body if isinstance(body, bytes) else json.dumps(body, ensure_ascii=False).encode())
        self.send_response(code)
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        if data:
            self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)
        log("http-out", {"status": code, "path": self.path, "headers": headers or {}, "body": body if not isinstance(body, bytes) else "<bytes>"})

    def authorized(self):
        if not (self.token or self.oauth):
            return True
        got = self.headers.get("Authorization", "")
        if self.token and got == "Bearer " + self.token:
            return True
        return self.oauth and got.startswith("Bearer ") and got[7:] in self.tokens

    def do_GET(self):
        url = urllib.parse.urlparse(self.path)
        q = dict(urllib.parse.parse_qsl(url.query))
        log("http-in", {"method": "GET", "path": self.path, "auth": bool(self.headers.get("Authorization"))})
        if self.oauth and url.path.startswith("/.well-known/oauth-protected-resource"):
            return self.reply(200, {"resource": self.base() + "/mcp", "authorization_servers": [self.base()]})
        if self.oauth and url.path.startswith(("/.well-known/oauth-authorization-server", "/.well-known/openid-configuration")):
            b = self.base()
            return self.reply(200, {"issuer": b, "authorization_endpoint": b + "/authorize", "token_endpoint": b + "/token",
                                    "registration_endpoint": b + "/register", "response_types_supported": ["code"],
                                    "grant_types_supported": ["authorization_code", "refresh_token"],
                                    "code_challenge_methods_supported": ["S256"],
                                    "token_endpoint_auth_methods_supported": ["none", "client_secret_post"]})
        if self.oauth and url.path == "/authorize":
            code = "code_" + secrets.token_hex(6)
            Http.codes.add(code)
            back = q.get("redirect_uri", "") + "?" + urllib.parse.urlencode({"code": code, "state": q.get("state", "")})
            return self.reply(302, None, {"Location": back})
        if url.path == "/mcp":
            return self.reply(405, {"error": "nur POST"}, {"Allow": "POST"})
        self.reply(404, {"error": "not found"})

    def do_POST(self):
        url = urllib.parse.urlparse(self.path)
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.oauth and url.path == "/register":
            body = json.loads(raw or b"{}")
            log("http-in", {"method": "POST", "path": self.path, "body": body})
            return self.reply(201, {**body, "client_id": "probe-client-" + secrets.token_hex(4), "client_id_issued_at": int(time.time())})
        if self.oauth and url.path == "/token":
            form = dict(urllib.parse.parse_qsl(raw.decode()))
            log("http-in", {"method": "POST", "path": self.path, "form": {k: (v if k in ("grant_type", "redirect_uri", "client_id") else "<…>") for k, v in form.items()}})
            tok = "tok_" + secrets.token_hex(8)
            Http.tokens.add(tok)
            return self.reply(200, {"access_token": tok, "token_type": "Bearer", "expires_in": 3600, "refresh_token": "ref_" + secrets.token_hex(8)})
        if url.path != "/mcp":
            return self.reply(404, {"error": "not found"})
        try:
            msg = json.loads(raw)
        except ValueError:
            return self.reply(400, {"error": "kein JSON"})
        log("http-in", {"method": "POST", "path": self.path, "auth": bool(self.headers.get("Authorization")),
                        "hdr": {k: v for k, v in self.headers.items() if k.lower().startswith(("mcp-", "x-"))}, "body": msg})
        if not self.authorized():
            h = 'Bearer realm="probe"'
            if self.oauth:
                h += ', resource_metadata="%s/.well-known/oauth-protected-resource"' % self.base()
            return self.reply(401, {"error": "unauthorized"}, {"WWW-Authenticate": h})
        state = {"modern": self.headers.get("MCP-Protocol-Version") == MODERN or (isinstance(msg, dict) and msg.get("method") == "server/discover")}
        if isinstance(msg, dict) and msg.get("id") is None:
            return self.reply(202)
        answer = handle(msg, state)
        self.reply(200, answer)

    def do_DELETE(self):
        self.reply(200, {})


def main():
    a = sys.argv[1:]
    if "--http" in a:
        port = int(a[a.index("--http") + 1])
        if "--token" in a:
            Http.token = a[a.index("--token") + 1]
        Http.oauth = "--oauth" in a
        ThreadingHTTPServer(("127.0.0.1", port), Http).serve_forever()
    else:
        stdio()


if __name__ == "__main__":
    main()
