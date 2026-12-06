#!/usr/bin/env python3
"""Mitschnitt-Proxy vor dem LLM-Router für die Vorprüfung (Cache-Stabilität).

  python3 record_proxy.py 18933 <Ziel-baseURL, z. B. http://router:8080/v1> <Ordner>

In der Probe-Konfiguration zeigt provider.llmrouter.options.baseURL auf http://127.0.0.1:18933/v1.
Jede Anfrage an …/chat/completions wird als req-NNN.json abgelegt (ohne Kopfzeilen, also ohne
Schlüssel), die Antwort unverändert durchgereicht. Nach usage-NNN.json kommen die „usage“ der Antwort
(Cache-Zähler, bei canto auch kapitsa.prefill_ms) und die Zeit bis zum ersten Stück der Antwort.
"""
import json, os, sys, time, itertools, urllib.request, urllib.error
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT, TARGET, OUT = int(sys.argv[1]), sys.argv[2].rstrip("/"), sys.argv[3]
N = itertools.count(1)
SKIP = {"host", "content-length", "connection", "accept-encoding", "transfer-encoding"}


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"   # Antwort endet mit dem Schließen der Verbindung: einfaches Durchreichen

    def log_message(self, *a):
        pass

    def forward(self, body):
        path = self.path[3:] if self.path.startswith("/v1") else self.path
        req = urllib.request.Request(TARGET + path, data=body, method=self.command,
                                     headers={k: v for k, v in self.headers.items() if k.lower() not in SKIP})
        try:
            return urllib.request.urlopen(req, timeout=600)
        except urllib.error.HTTPError as e:
            return e

    def relay(self, body, n=None):
        began = time.time()
        up = self.forward(body)
        first = None
        self.send_response(up.status if hasattr(up, "status") else up.code)
        for k, v in up.headers.items():
            if k.lower() not in SKIP:
                self.send_header(k, v)
        self.end_headers()
        tail = b""
        while True:
            chunk = up.read1(65536) if hasattr(up, "read1") else up.read(65536)
            if not chunk:
                break
            if first is None and b'"delta"' in chunk:
                first = round((time.time() - began) * 1000)
            self.wfile.write(chunk); self.wfile.flush()
            tail = (tail + chunk)[-20000:]
        if n is not None:
            usage = None
            for line in tail.decode("utf-8", "replace").splitlines():
                line = line[5:].strip() if line.startswith("data:") else line.strip()
                try:
                    usage = json.loads(line).get("usage") or usage
                except (ValueError, AttributeError):
                    pass
            json.dump({"usage": usage, "first_delta_ms": first, "total_ms": round((time.time() - began) * 1000)},
                      open(os.path.join(OUT, "usage-%03d.json" % n), "w"))

    def do_GET(self):
        self.relay(None)

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        n = None
        if self.path.endswith("/chat/completions"):
            n = next(N)
            try:
                json.dump(json.loads(body), open(os.path.join(OUT, "req-%03d.json" % n), "w"), indent=1, ensure_ascii=False)
            except ValueError:
                pass
        self.relay(body, n)


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    ThreadingHTTPServer(("127.0.0.1", PORT), H).serve_forever()
