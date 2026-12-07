#!/usr/bin/env python3
"""Probe: Spricht ein echtes opencode mit der Demo-Bank? Zum Wiederholen nach jedem opencode-Update.

  python3 demo-bank/tools/opencode_probe.py <leerer Scratch-Ordner> [--modelle rhapsody-4.1,canto-4]

Startet im Scratch-Ordner die Demo-Bank (eigener Datenordner, fester Test-Schlüssel, Simulator aus),
die Modell-Attrappe aus tools/konnektoren_vorpruefung und einen eigenen opencode-Dienst mit eigener
Konfiguration (XDG_* im Scratch-Ordner; ~/.config/opencode wird nicht angefasst). Der Konnektor steht
so in opencode.json, wie ihn das Manifest von brain-setup einträgt: mcp.servers.demo-bank mit
"Authorization": "Bearer {file:nutzer.key}". Geprüft wird: verbunden, Werkzeuge im Katalog, Aufrufe
über Code Mode, falscher Schlüssel, Ereignisliste, und ob ein Ereignis eine Automation startet.

Mit --modelle zusätzlich je eine echte Frage über den Mitschnitt-Proxy an den LLM-Router (liest
llmrouter.url und llmrouter.key aus ~/.config/opencode, nur lesend).

Jede Zeile beginnt mit OK, ANDERS oder INFO. Ports 18950–18954.
"""
import base64, glob, json, os, signal, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
BANK = os.path.dirname(HERE)
VOR = os.path.join(os.path.dirname(BANK), "tools", "konnektoren_vorpruefung")
USER_CFG = os.path.expanduser("~/.config/opencode")
P_OC, P_BANK, P_MOCK, P_PROXY = 18950, 18951, 18952, 18953
U = "http://127.0.0.1:%d" % P_OC
AUTH = "Basic " + base64.b64encode(b"opencode:probe").decode()
TOKEN = "probe-schluessel-demo-bank"
OPENCODE = os.path.expanduser("~/.opencode/bin/opencode")
procs, anders = [], 0


def say(ok, text, detail=""):
    global anders
    anders += ok is False
    print(("INFO  " if ok is None else "OK    " if ok else "ANDERS") + " " + text + (("  | " + str(detail)[:600]) if detail else ""), flush=True)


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


def main():
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    S = os.path.abspath(sys.argv[1])
    models = sys.argv[sys.argv.index("--modelle") + 1].split(",") if "--modelle" in sys.argv else []
    cfg_dir = os.path.join(S, "cfg", "opencode")
    for d in ("llm", "real", "work", "bank"):
        os.makedirs(os.path.join(S, d), exist_ok=True)
    os.makedirs(cfg_dir, exist_ok=True)
    open(os.path.join(cfg_dir, "nutzer.key"), "w").write(TOKEN + "\n")
    open(os.path.join(cfg_dir, "falsch.key"), "w").write("lru-gibt-es-nicht\n")
    conf = {"$schema": "https://opencode.ai/config.json", "model": "probe/mock", "small_model": "probe/mock",
            "provider": {"probe": {"npm": "@ai-sdk/openai-compatible", "name": "Attrappe",
                                   "options": {"baseURL": "http://127.0.0.1:%d/v1" % P_MOCK, "apiKey": "x"},
                                   "models": {"mock": {"name": "Mock", "limit": {"context": 100000, "output": 8000}}}}},
            "enabled_providers": ["probe"],
            # Exactly what the manifest of brain-setup sets (README.md), with the local address:
            "mcp": {"servers": {
                "demo-bank": {"type": "remote", "url": "http://127.0.0.1:%d/mcp" % P_BANK, "oauth": False,
                              "headers": {"Authorization": "Bearer {file:nutzer.key}"}},
                "demo-falsch": {"type": "remote", "url": "http://127.0.0.1:%d/mcp" % P_BANK, "oauth": False,
                                "headers": {"Authorization": "Bearer {file:falsch.key}"}}}}}
    if models:
        user = json.load(open(os.path.join(USER_CFG, "opencode.json")))
        router = user["provider"]["llmrouter"]
        router["options"]["baseURL"] = "http://127.0.0.1:%d/v1" % P_PROXY
        conf["provider"]["llmrouter"] = router
        conf["enabled_providers"].append("llmrouter")
        for name in ("llmrouter.key", "llmrouter.url"):
            if not os.path.lexists(os.path.join(cfg_dir, name)):
                os.symlink(os.path.join(USER_CFG, name), os.path.join(cfg_dir, name))
    json.dump(conf, open(os.path.join(cfg_dir, "opencode.json"), "w"), indent=2, ensure_ascii=False)
    env = dict(os.environ, OPENCODE_DISABLE_CLAUDE_CODE="1", OPENCODE_SERVER_PASSWORD="probe",
               XDG_CONFIG_HOME=os.path.join(S, "cfg"), XDG_DATA_HOME=os.path.join(S, "data"),
               XDG_STATE_HOME=os.path.join(S, "state"), XDG_CACHE_HOME=os.path.join(S, "cache"))
    spur = os.path.join(S, "bank-spur.jsonl")
    for f in glob.glob(os.path.join(S, "llm", "req-*.json")) + glob.glob(os.path.join(S, "real", "*.json")) + [spur]:
        if os.path.exists(f):
            os.remove(f)
    bank_env = dict(env, DEMO_BANK_HOME=os.path.join(S, "bank"), DEMO_BANK_TOKEN=TOKEN, DEMO_BANK_PRO_MINUTE="0",
                    DEMO_BANK_TRACE=spur, DEMO_BANK_PORT=str(P_BANK), PYTHONUNBUFFERED="1")
    start([sys.executable, "-m", "demo_bank", "serve", "--port", str(P_BANK)], bank_env, os.path.join(S, "bank.log"), cwd=BANK)
    start([sys.executable, os.path.join(VOR, "mock_llm.py"), str(P_MOCK), os.path.join(S, "llm")], env, os.path.join(S, "mock.log"))
    if models:
        target = open(os.path.join(USER_CFG, "llmrouter.url")).read().strip()
        start([sys.executable, os.path.join(VOR, "record_proxy.py"), str(P_PROXY), target, os.path.join(S, "real")], env, os.path.join(S, "proxy.log"))
    time.sleep(1.5)
    start([OPENCODE, "serve", "--port", str(P_OC)], env, os.path.join(S, "serve.log"), cwd=os.path.join(S, "work"))
    for _ in range(60):
        time.sleep(0.5)
        try:
            if call("GET", "/api/mcp", timeout=3)[0] == 200:
                break
        except OSError:
            pass
    time.sleep(8)

    def reqs(kind="llm"):
        return sorted(glob.glob(os.path.join(S, kind, "req-*.json")))

    def session(model=("probe", "mock"), perms=None):
        body = {"title": "probe", "model": {"providerID": model[0], "id": model[1]}}
        if perms is not None:
            body["permissions"] = perms
        st, d = call("POST", "/api/session", body)
        assert st == 200, (st, d)
        return d["data"]["id"]

    def prompt(sid, text, kind="llm"):
        before = set(reqs(kind))
        call("POST", "/api/session/%s/prompt" % sid, {"text": text})
        call("POST", "/api/experimental/session/%s/wait" % sid, {}, timeout=600)
        new = [json.load(open(f)) for f in sorted(set(reqs(kind)) - before)]
        return [q for q in new if len(q.get("tools") or []) > 3]

    def result(r):
        return str(r[-1]["messages"][-1]["content"]) if r else ""

    def execute(code):
        return result(prompt(session(), "CALL execute " + json.dumps({"code": code})))

    def spur_lines():
        return [json.loads(line) for line in open(spur)] if os.path.exists(spur) else []

    def ctl(*args):
        return subprocess.run([sys.executable, os.path.join(BANK, "demo_bank_ctl.py"), *args], env=bank_env, capture_output=True, text=True).stdout.strip()

    print("== 1 Verbindung")
    m = {x["name"]: x for x in call("GET", "/api/mcp")[1]["data"]}
    say(m.get("demo-bank", {}).get("status", {}).get("status") == "connected",
        "mcp.servers.demo-bank mit „Bearer {file:nutzer.key}“ (Datei im Konfigurationsordner): verbunden", m.get("demo-bank"))
    say(m.get("demo-falsch", {}).get("status", {}).get("status") == "failed" and "401" in json.dumps(m.get("demo-falsch")),
        "falscher Schlüssel: „failed“ mit HTTP 401", m.get("demo-falsch"))
    seen = [x["in"].get("method") for x in spur_lines() if isinstance(x.get("in"), dict)]
    say(None, "Anfragen von opencode beim Verbinden", seen)

    print("== 2 Werkzeuge über Code Mode")
    r = prompt(session(), "Hallo")
    system = "\n".join(str(q["content"]) for q in r[0]["messages"] if q["role"] == "system") if r else ""
    names = [n for n in ("describe_database", "run_sql", "customer_overview") if 'tools["demo-bank"].' + n in system]
    say(len(names) == 3, 'Katalog im Systemtext nennt die drei Werkzeuge als tools["demo-bank"].<name>', names)
    say("demo-falsch" not in system and "demo_falsch" not in system, "der Konnektor ohne Verbindung steht nicht im Katalog")
    out = execute("return await tools[\"demo-bank\"].describe_database({})")
    say("kunden (250 rows)" in out, "describe_database liefert das Schema", out[:160])
    out = execute("return await tools[\"demo-bank\"].run_sql({query: \"SELECT kundennummer, nachname FROM kunden ORDER BY kundennummer LIMIT 3\"})")
    say("100001" in out and "(3 rows)" in out, "run_sql liefert Zeilen", out[:300])
    out = execute("return await tools[\"demo-bank\"].run_sql({query: \"DELETE FROM kunden\"})")
    say("read-only" in out, "run_sql lehnt Schreiben ab, das Modell liest den Grund", out[:300])
    out = execute("return await tools[\"demo-bank\"].customer_overview({customer: '100042'})")
    say("Kunde 100042" in out, "customer_overview liefert den Überblick", out[:160])
    sid = session(perms=[{"action": "demo-bank_*", "resource": "*", "effect": "deny"}])
    r = prompt(sid, "Hallo")
    system = "\n".join(str(q["content"]) for q in r[0]["messages"] if q["role"] == "system") if r else "demo-bank"
    say('tools["demo-bank"]' not in system, "Regel „demo-bank_*“ deny (Stufe „Auf Anfrage“) nimmt den Konnektor aus dem Katalog")
    call("PATCH", "/api/session/" + sid, {"permissions": [{"action": "demo-bank_*", "resource": "*", "effect": "allow"}]})
    out = result(prompt(sid, "CALL execute " + json.dumps({"code": "return await tools[\"demo-bank\"].run_sql({query: 'SELECT count(*) AS n FROM konten'})"})))
    say("(1 row)" in out, "nach dem Zuschalten im Chat (allow) läuft der Aufruf", out[:200])

    print("== 3 Ereignisse")
    out = execute("return await tools.opencode.list_mcp_events({server:'demo-bank'})")
    say('"event":"buchung.gross"' in out.replace(" ", "") and "kurs.sprung" in out, "opencode.list_mcp_events nennt die Ereignisse der Demo-Bank", out[:300])
    spec = {"name": "Probe große Buchung", "trigger": {"type": "event", "server": "demo-bank", "event": "buchung.gross", "args": {"ab_betrag_eur": 5000}},
            "action": {"type": "prompt", "prompt": "Sag OK"}}
    out = execute("return await tools.automation.create(" + json.dumps(spec) + ")")
    say('"status":"active"' in out.replace(" ", ""), "automation.create mit Ereignis der Demo-Bank und Filter: aktiv", out[:400])
    time.sleep(3)
    streams = [x["in"] for x in spur_lines() if isinstance(x.get("in"), dict) and x["in"].get("method") in ("events/stream", "events/poll", "events/subscribe")]
    say(bool(streams), "opencode abonniert das Ereignis beim Konnektor", [(x["method"], x.get("params")) for x in streams][:3])
    before = set(reqs())
    say(None, "ctl löst aus", ctl("ereignis", "grosse-buchung"))
    started = []
    for _ in range(40):
        time.sleep(1)
        started = [q for q in (json.load(open(f)) for f in sorted(set(reqs()) - before)) if "External MCP event" in json.dumps(q)]
        if started:
            break
    text = json.dumps(started[0]["messages"][-1], ensure_ascii=False) if started else ""
    say(bool(started) and "transaktion_id" in text, "das Ereignis startet einen Lauf; das Modell bekommt die Daten des Ereignisses", text[:700])
    before = set(reqs())
    ctl("ereignis", "kurssprung")
    time.sleep(6)
    other = [q for q in (json.load(open(f)) for f in sorted(set(reqs()) - before)) if "External MCP event" in json.dumps(q)]
    say(not other, "ein anderes Ereignis (Kurssprung) startet diese Automation nicht")
    for a in call("GET", "/api/experimental/automation")[1]["data"]:
        call("DELETE", "/api/experimental/automation/" + a["id"])

    for model in models:
        print("== 4 echte Frage, " + model)
        sid = session(("llmrouter", model))
        t = time.time()
        prompt(sid, "Nutze den Konnektor Demo-Bank: Welche Kunden haben mehr als 40 % ihres Depots in einem einzigen Wertpapier? "
                    "Nenne Kundennummer, Name, Wertpapier und Anteil.", "real")
        msgs = call("GET", "/api/session/%s/message" % sid)[1]["data"]
        answer = json.dumps([x for x in msgs if x.get("type") == "assistant"], ensure_ascii=False)
        calls = [x["in"]["params"] for x in spur_lines() if isinstance(x.get("in"), dict) and x["in"].get("method") == "tools/call" and x["t"] >= t]
        say("100042" in answer and "100147" in answer, "%s findet die Klumpen-Depots (100042, 100147 …) in %d s" % (model, time.time() - t),
            {"aufrufe": [(c.get("name"), str(c.get("arguments"))[:200]) for c in calls]})
        final = [p.get("text", "") for x in msgs if x.get("type") == "assistant" for p in (x.get("parts") or x.get("content") or []) if isinstance(p, dict) and p.get("type") == "text"]
        say(None, "Antwort", (max(final, key=len) if final else answer)[:900])

    say(None, "Abweichungen: %d" % anders)


if __name__ == "__main__":
    try:
        main()
    finally:
        stop_all()
    sys.exit(1 if anders else 0)
