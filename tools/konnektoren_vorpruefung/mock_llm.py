#!/usr/bin/env python3
"""Attrappe eines Modells (OpenAI-kompatibel, /v1/chat/completions) für die Vorprüfung.

  python3 mock_llm.py 18932 <Ordner für Mitschnitte>

Schreibt jede Anfrage von opencode als req-NNN.json mit (Werkzeugliste, Systemtext, Nachrichten).
So sieht man ohne echtes Modell, was dem Modell angeboten wird.
Steuerung über die letzte Benutzernachricht:
  CALL <werkzeug> <json-argumente>   -> die Attrappe ruft genau dieses Werkzeug auf
  sonst                              -> antwortet „OK“
Nach einem Werkzeugergebnis antwortet sie „ERGEBNIS: <Anfang des Ergebnisses>“.
"""
import json, re, sys, time, itertools, os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

OUT = sys.argv[2] if len(sys.argv) > 2 else "."
N = itertools.count(1)


def text_of(content):
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(p.get("text", "") for p in content if isinstance(p, dict))
    return ""


class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def do_GET(self):
        body = json.dumps({"object": "list", "data": [{"id": "mock", "object": "model"}]}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)))
        n = next(N)
        with open(os.path.join(OUT, "req-%03d.json" % n), "w") as f:
            json.dump(req, f, indent=1, ensure_ascii=False)
        msgs = req.get("messages", [])
        last = msgs[-1] if msgs else {}
        call = None
        if last.get("role") == "tool":
            reply = "ERGEBNIS: " + text_of(last.get("content"))[:1500]
        else:
            user = text_of(next((m.get("content") for m in reversed(msgs) if m.get("role") == "user"), ""))
            m = re.search(r"CALL (\S+) (\{.*\})", user, re.S)
            reply = "OK"
            if m:
                call, reply = (m.group(1), m.group(2)), None
        chunks = []
        base = {"id": "mock-%d" % n, "object": "chat.completion.chunk", "created": int(time.time()), "model": req.get("model", "mock")}
        if call:
            chunks.append({**base, "choices": [{"index": 0, "delta": {"role": "assistant", "tool_calls": [
                {"index": 0, "id": "call_%d" % n, "type": "function", "function": {"name": call[0], "arguments": call[1]}}]}, "finish_reason": None}]})
            chunks.append({**base, "choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls"}]})
        else:
            chunks.append({**base, "choices": [{"index": 0, "delta": {"role": "assistant", "content": reply}, "finish_reason": None}]})
            chunks.append({**base, "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}]})
        chunks.append({**base, "choices": [], "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}})
        if req.get("stream"):
            data = "".join("data: " + json.dumps(c) + "\n\n" for c in chunks) + "data: [DONE]\n\n"
            ctype = "text/event-stream"
        else:
            msg = {"role": "assistant", "content": reply}
            if call:
                msg["tool_calls"] = [{"id": "call_%d" % n, "type": "function", "function": {"name": call[0], "arguments": call[1]}}]
            data = json.dumps({**base, "object": "chat.completion", "choices": [{"index": 0, "message": msg, "finish_reason": "tool_calls" if call else "stop"}],
                               "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}})
            ctype = "application/json"
        body = data.encode()
        self.send_response(200); self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), H).serve_forever()
