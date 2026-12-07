#!/usr/bin/env python3
"""Probe „Der Hinweis zu Platzhaltern ist cache-stabil“ zum Wiederholen (docs/pii-schutz.md).

  python3 test/cache_probe_pii.py <leerer Scratch-Ordner> [--vergleich main]

Startet einen eigenen opencode-Dienst (eigenes HOME und eigene XDG-Ordner im Scratch-Ordner, nur
dieses Plugin aus dist/), eine Modell-Attrappe (tools/konnektoren_vorpruefung/mock_llm.py) und eine
Attrappe des PII-Dienstes (in diesem Skript: deckt genau „Lukas Maier“ als [[PERSON_7]]). Der Chat:

  Nachricht 1 ohne Wert · Nachricht 2 mit „Lukas Maier“ · Nachricht 3 · Nachricht 4

Geprüft wird an den mitgeschnittenen Anfragen: Systemtext und Werkzeuge sind in allen vier
Anfragen byte-gleich, alle früheren Nachrichten bleiben byte-gleich, und der Hinweis an das Modell
steht in der Anfrage mit dem ersten Platzhalter und danach genau einmal. Dazu:

  · ein Chat, der mit einem Wert beginnt: der Titel (eine Anfrage für sich) trägt den Hinweis
  · ein Chat mit lokalem Modell: nichts gedeckt, kein Hinweis; nach dem Wechsel auf ein
    Cloud-Modell steht der Hinweis in einer angehängten Mitteilung, nicht im Systemtext

Jede Zeile beginnt mit OK, ANDERS oder INFO; ANDERS heißt: Der Anfang bleibt nicht stabil (oder
opencode verhält sich anders als am 07.12.2026 mit 2.4.4).

  --vergleich REF   vorher derselbe Ablauf mit dem Plugin aus dem Git-Stand REF (dist/ von dort),
                    als INFO-Zeilen

Kein echter PII-Dienst, kein LLM-Router. Der Dienst des Benutzers, ~/.config/opencode und
~/.opencode werden nicht berührt. Am Ende beendet das Skript alle gestarteten Prozesse.
"""
import base64, glob, json, os, shutil, signal, subprocess, sys, threading, time, urllib.error, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
TOOLS = os.path.join(REPO, "tools", "konnektoren_vorpruefung")
OPENCODE = shutil.which("opencode") or os.path.expanduser("~/.opencode/bin/opencode")
PORT, P_MOCK, P_VAULT = 18970, 18971, 18972
U = "http://127.0.0.1:%d" % PORT
AUTH = "Basic " + base64.b64encode(b"opencode:probe").decode()
VALUE, TOKEN = "Lukas Maier", "[[PERSON_7]]"   # nicht die Nummer aus dem Beispiel im Hinweis
NOTE = "copy it exactly, character for character"   # steht nur im Hinweis (PII_MODEL_NOTE)
procs = []
anders = 0


def say(ok, text, detail=""):
    global anders
    if ok is False:
        anders += 1
    print(("INFO  " if ok is None else "OK    " if ok else "ANDERS") + " " + text + (("  | " + str(detail)[:400]) if detail else ""), flush=True)


class Vault(BaseHTTPRequestHandler):
    """Der PII-Dienst, soweit das Plugin ihn für eine Anfrage braucht."""
    protocol_version = "HTTP/1.1"
    calls = []

    def log_message(self, *a):
        pass

    def answer(self, body):
        data = json.dumps(body).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data))); self.end_headers(); self.wfile.write(data)

    def do_GET(self):
        Vault.calls.append("GET " + self.path)
        self.answer({"tokens": {TOKEN: VALUE}} if self.path.endswith("/tokens") else {"status": "ok"})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
        Vault.calls.append("POST " + self.path)
        if self.path == "/v1/anonymize":
            self.answer({"texts": [item["text"].replace(VALUE, TOKEN) for item in body["items"]], "review": None})
        elif self.path.endswith("/tokens"):
            self.answer({"tokens": {TOKEN: VALUE} if TOKEN in (body.get("tokens") or []) else {}})
        else:
            self.answer({})


def call(method, path, body=None, timeout=300):
    req = urllib.request.Request(U + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Authorization": AUTH, "content-type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            text = r.read().decode()
            return r.status, (json.loads(text) if text else None)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()[:600]


def start(args, env, log, cwd=None):
    p = subprocess.Popen(args, env=env, cwd=cwd, stdout=open(log, "w"), stderr=subprocess.STDOUT, start_new_session=True)
    procs.append(p)
    return p


def stop_all():
    for p in procs:
        try:
            os.killpg(p.pid, signal.SIGTERM)
        except (ProcessLookupError, PermissionError):
            pass
    for p in procs:
        try:
            p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            os.killpg(p.pid, signal.SIGKILL)
    del procs[:]


def raw(x):
    return json.dumps(x, sort_keys=True, ensure_ascii=False).encode()


def system_of(req):
    return raw([m for m in req["messages"] if m["role"] == "system"])


def stable(a, b):
    """Ist Anfrage a (Werkzeuge und alle Nachrichten, Systemtext zuerst) byte-gleich der Anfang von Anfrage b?"""
    return raw(a.get("tools")) == raw(b.get("tools")) and len(b["messages"]) >= len(a["messages"]) and all(
        raw(x) == raw(y) for x, y in zip(a["messages"], b["messages"]))


def same_start(a, b):
    n = next((i for i, (x, y) in enumerate(zip(a["messages"], b["messages"])) if raw(x) != raw(y)), min(len(a["messages"]), len(b["messages"])))
    return "Systemtext gleich: %s, Werkzeuge gleich: %s, gleiche Nachrichten am Anfang: %d von %d" % (
        system_of(a) == system_of(b), raw(a.get("tools")) == raw(b.get("tools")), n, len(a["messages"]))


def notes(req):
    return raw(req).decode().count(NOTE)


def where(req):
    """Wo der Hinweis und der erste Platzhalter in der Anfrage stehen: Nummer und Rolle der Nachricht."""
    spot = lambda part: next(("%d (%s)" % (i, m["role"]) for i, m in enumerate(req["messages"]) if part in raw(m).decode()), "nirgends")
    return "Hinweis in Nachricht %s, erster Platzhalter in Nachricht %s, von %d" % (spot(NOTE), spot(TOKEN), len(req["messages"]))


def run(S, plugin, label, check):
    """Ein Ablauf mit dem Plugin im Ordner `plugin`. check=True: OK/ANDERS, sonst nur INFO (Vergleichslauf)."""
    base = os.path.join(S, label)
    home = os.path.join(base, "home")
    cfg_dir = os.path.join(home, ".config", "opencode")
    for d in ("llm", "work", "hilfe", "ausgaben"):
        os.makedirs(os.path.join(base, d), exist_ok=True)
    os.makedirs(cfg_dir, exist_ok=True)
    conf = {
        "model": "probe/mock", "small_model": "probe/mock",
        "plugins": [{"package": plugin, "options": {
            "vaultURL": "http://127.0.0.1:%d" % P_VAULT, "vaultKey": "probe", "localModels": ["probe/lokal"], "office": False,
            "folders": {"work": os.path.join(base, "hilfe"), "output": os.path.join(base, "ausgaben")}}}],
        "provider": {"probe": {
            "npm": "@ai-sdk/openai-compatible", "name": "Attrappe",
            "options": {"baseURL": "http://127.0.0.1:%d/v1" % P_MOCK, "apiKey": "x"},
            "models": {name: {"name": name, "limit": {"context": 100000, "output": 8000}} for name in ("mock", "lokal")}}},
        "enabled_providers": ["probe"],
    }
    cfg_file = os.path.join(cfg_dir, "opencode.json")
    json.dump(conf, open(cfg_file, "w"), indent=2, ensure_ascii=False)
    json.load(open(cfg_file))   # Syntaxprüfung: ein Fehler schaltet die Plugins still ab
    env = dict(os.environ, HOME=home, USERPROFILE=home, OPENCODE_DISABLE_CLAUDE_CODE="1", OPENCODE_SERVER_PASSWORD="probe",
               OPENCODE4BRAIN_OFFICE="off", BRAIN_SETUP_HOME=os.path.join(home, ".brain-setup"),
               XDG_CONFIG_HOME=os.path.join(home, ".config"), XDG_DATA_HOME=os.path.join(base, "data"),
               XDG_STATE_HOME=os.path.join(base, "state"), XDG_CACHE_HOME=os.path.join(base, "cache"))
    for key in ("OPENCODE_CONFIG", "OPENCODE_SESSION_ID"):
        env.pop(key, None)
    del Vault.calls[:]
    start([sys.executable, os.path.join(TOOLS, "mock_llm.py"), str(P_MOCK), os.path.join(base, "llm")], env, os.path.join(base, "mock.log"))
    start([OPENCODE, "serve", "--port", str(PORT)], env, os.path.join(base, "serve.log"), cwd=os.path.join(base, "work"))
    for _ in range(60):
        time.sleep(0.5)
        try:
            if call("GET", "/api/session", timeout=3)[0] == 200:
                break
        except OSError:
            pass
    else:
        raise SystemExit("opencode-Dienst antwortet nicht, siehe " + os.path.join(base, "serve.log"))
    time.sleep(2)

    def reqs():
        return sorted(glob.glob(os.path.join(base, "llm", "req-*.json")))

    def session(model, title="probe"):
        st, d = call("POST", "/api/session", {**({"title": title} if title else {}), "model": {"providerID": "probe", "id": model}})
        assert st == 200, (st, d)
        return d["data"]["id"]

    def prompt(sid, text):
        """Schickt eine Nachricht, wartet auf das Ende; liefert (Hauptanfragen, Nebenanfragen wie der Titel)."""
        before = set(reqs())
        call("POST", "/api/session/%s/prompt" % sid, {"text": text})
        call("POST", "/api/experimental/session/%s/wait" % sid, {}, timeout=300)
        time.sleep(1.5)
        got = [json.load(open(f)) for f in sorted(set(reqs()) - before)]
        return [q for q in got if len(q.get("tools") or []) > 3], [q for q in got if len(q.get("tools") or []) <= 3]

    def note_ok(ok, text, detail=""):
        say(ok if check else None, ("" if check else "[%s] %s: " % (label, "ja" if ok else "NEIN")) + text, detail)

    print("== %s: %s" % (label, plugin))
    sid = session("mock")
    r1, _ = prompt(sid, "Antworte nur mit: eins")
    r2, _ = prompt(sid, "Schreib eine Zeile an %s. Antworte nur mit: zwei" % VALUE)
    r3, _ = prompt(sid, "Antworte nur mit: drei")
    r4, _ = prompt(sid, "Und noch einmal an %s. Antworte nur mit: vier" % VALUE)
    assert r1 and r2 and r3 and r4, "keine Anfragen mitgeschnitten, siehe " + os.path.join(base, "serve.log")
    all4 = [r1[0], r2[0], r3[0], r4[0]]
    note_ok(TOKEN not in raw(r1[0]).decode(), "Nachricht 1 (kein Wert): kein Platzhalter", "Hinweis %d-mal; %s" % (notes(r1[0]), where(r1[0])))
    text2 = raw(r2[0]).decode()
    note_ok(TOKEN in text2 and VALUE not in text2, "Nachricht 2: der Wert geht als Platzhalter hinaus")
    note_ok(notes(r2[0]) == 1, "Nachricht 2 (erster Platzhalter): der Hinweis steht genau einmal in dieser Anfrage", "%d-mal; %s" % (notes(r2[0]), where(r2[0])))
    note_ok(all(system_of(q) == system_of(r1[0]) for q in all4), "Systemtext in allen vier Anfragen byte-gleich",
            "gleich zu Nachricht 1: " + ", ".join("%d: %s" % (n, "ja" if system_of(q) == system_of(r1[0]) else "NEIN") for n, q in enumerate(all4, 1)))
    note_ok(all(raw(q.get("tools")) == raw(r1[0].get("tools")) for q in all4), "Werkzeuge in allen vier Anfragen byte-gleich")
    for n, (a, b) in enumerate(((r1[-1], r2[0]), (r2[-1], r3[0]), (r3[-1], r4[0])), 2):
        note_ok(stable(a, b), "Nachricht %d: alle früheren Nachrichten byte-gleich zu Nachricht %d" % (n, n - 1), same_start(a, b))
    note_ok(notes(r3[0]) == 1 and notes(r4[0]) == 1, "Nachricht 3 und 4: der Hinweis steht weiter genau einmal darin",
            "%d-mal und %d-mal; Nachricht 4: %s" % (notes(r3[0]), notes(r4[0]), where(r4[0])))
    got = call("GET", "/api/experimental/session/%s/instructions/entries" % sid)[1]
    keys = [e.get("key") for e in got.get("data", [])] if isinstance(got, dict) else got
    note_ok(keys == ["pii"], "die Sitzung hat genau einen Eintrag „pii“", keys)

    # Ein Chat, der mit einem Wert beginnt: Hauptanfrage und Titel (eine Anfrage für sich).
    sid = session("mock", None)
    main, side = prompt(sid, "Schreib eine Zeile an %s. Antworte nur mit: eins" % VALUE)
    main2, _ = prompt(sid, "Antworte nur mit: zwei")
    note_ok(bool(main) and notes(main[0]) == 1, "Chat beginnt mit einem Wert: der Hinweis steht genau einmal in der ersten Anfrage",
            where(main[0]) if main else "keine Anfrage")
    note_ok(bool(main and main2) and stable(main[-1], main2[0]) and notes(main2[0]) == 1, "… und die zweite Anfrage beginnt byte-gleich, Hinweis genau einmal",
            same_start(main[-1], main2[0]) if main and main2 else "")
    masked = [q for q in side if TOKEN in raw(q).decode()]
    note_ok(bool(masked) and all(NOTE in system_of(q).decode() and notes(q) == 1 for q in masked),
            "Titel dieses Chats (Nebenanfrage mit Platzhalter): der Hinweis steht genau einmal in ihrem Systemtext",
            "%d Nebenanfrage(n), davon %d mit Platzhalter, Hinweis je %s-mal" % (len(side), len(masked), ", ".join(str(notes(q)) for q in masked) or "–"))

    # Ein lokales Modell: nichts wird gedeckt, kein Hinweis, kein Eintrag. Dann der Wechsel auf ein Cloud-Modell.
    sid = session("lokal")
    before = len(Vault.calls)
    l1, _ = prompt(sid, "Schreib eine Zeile an %s. Antworte nur mit: eins" % VALUE)
    got = call("GET", "/api/experimental/session/%s/instructions/entries" % sid)[1]
    note_ok(bool(l1) and VALUE in raw(l1[0]).decode() and notes(l1[0]) == 0 and len(Vault.calls) == before
            and isinstance(got, dict) and not got.get("data"), "lokales Modell: Wert im Klartext, kein Hinweis, kein Eintrag, keine Frage an den PII-Dienst")
    st, d = call("POST", "/api/session/%s/model" % sid, {"model": {"providerID": "probe", "id": "mock"}})
    assert st in (200, 204), (st, d)
    l2, _ = prompt(sid, "Antworte nur mit: zwei")
    l3, _ = prompt(sid, "Antworte nur mit: drei")
    assert l1 and l2 and l3, "keine Anfragen mitgeschnitten, siehe " + os.path.join(base, "serve.log")
    text = raw(l2[0]).decode()
    # opencode nennt dem Modell im Systemtext seinen Namen: Nur der ändert sich beim Wechsel.
    same = system_of(l1[0]).replace(b"lokal", b"mock") == system_of(l2[0])
    note_ok(TOKEN in text and VALUE not in text and notes(l2[0]) == 1 and NOTE not in system_of(l2[0]).decode() and same,
            "Wechsel lokal → Cloud: Wert gedeckt, Hinweis genau einmal in einer angehängten Mitteilung, Systemtext bis auf den Modellnamen wie zuvor",
            "Hinweis %d-mal; %s; Systemtext bis auf den Modellnamen gleich: %s" % (notes(l2[0]), where(l2[0]), same))
    note_ok(stable(l2[-1], l3[0]) and notes(l3[0]) == 1, "… und die nächste Anfrage beginnt byte-gleich, Hinweis genau einmal", same_start(l2[-1], l3[0]))
    stop_all()
    time.sleep(1)


def main():
    if len(sys.argv) < 2 or sys.argv[1].startswith("-"):
        sys.exit(__doc__)
    S = os.path.abspath(sys.argv[1])
    ref = sys.argv[sys.argv.index("--vergleich") + 1] if "--vergleich" in sys.argv else None
    os.makedirs(S, exist_ok=True)
    vault = ThreadingHTTPServer(("127.0.0.1", P_VAULT), Vault)
    threading.Thread(target=vault.serve_forever, daemon=True).start()
    if ref:
        old = os.path.join(S, "plugin-" + ref.replace("/", "_"))
        shutil.rmtree(old, ignore_errors=True)
        os.makedirs(old)
        tar = subprocess.run(["git", "-C", REPO, "archive", ref, "dist"], capture_output=True, check=True).stdout
        subprocess.run(["tar", "-x", "-C", old], input=tar, check=True)
        run(S, os.path.join(old, "dist"), "alt", False)
    subprocess.run(["node", "build.mjs"], cwd=REPO, check=True, stdout=subprocess.DEVNULL)
    run(S, os.path.join(REPO, "dist"), "neu", True)
    say(None, "Abweichungen: %d" % anders)


if __name__ == "__main__":
    try:
        main()
    finally:
        stop_all()
    sys.exit(1 if anders else 0)
