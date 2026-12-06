#!/usr/bin/env python3
"""Vorprüfung „Skills und Konnektoren“ (docs/plan-skills-konnektoren.md, Stufe 0) zum Wiederholen.

  python3 tools/konnektoren_vorpruefung/vorpruefung.py <Scratch-Ordner> [--modelle rhapsody-4.1,canto-4]

Startet einen eigenen opencode-Dienst mit eigener Konfiguration und eigenen Daten (XDG_* im
Scratch-Ordner), eine Modell-Attrappe (mock_llm.py), den Test-Konnektor (probe_mcp.py: stdio, HTTP
mit Schlüssel, HTTP mit OAuth) und prüft dann Punkt für Punkt. Am Ende beendet es alles wieder.
Der Dienst des Benutzers, ~/.config/opencode und ~/.opencode werden nur gelesen.

Ohne --modelle läuft alles gegen die Attrappe (keine Kosten, etwa eine Minute). Mit --modelle
laufen zusätzlich echte Anfragen über einen Mitschnitt-Proxy (record_proxy.py) an den LLM-Router;
dafür werden llmrouter.url und llmrouter.key aus ~/.config/opencode gelesen.

Jede Zeile der Ausgabe beginnt mit OK, ANDERS oder INFO. ANDERS heißt: opencode verhält sich nicht
mehr wie am 06.12.2026 mit 2.4.4 gemessen – dann docs/plan-skills-konnektoren-0-ergebnis.md prüfen.
"""
import base64, glob, hashlib, json, os, shutil, signal, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
USER_CFG = os.path.expanduser("~/.config/opencode")
PORT, P_TOKEN, P_MOCK, P_PROXY, P_OAUTH = 18940, 18941, 18942, 18943, 18944
U = "http://127.0.0.1:%d" % PORT
AUTH = "Basic " + base64.b64encode(b"opencode:probe").decode()
procs = []
anders = 0


def say(ok, text, detail=""):
    global anders
    if ok is False:
        anders += 1
    print(("INFO  " if ok is None else "OK    " if ok else "ANDERS") + " " + text + (("  | " + str(detail)[:300]) if detail else ""), flush=True)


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


def h(x):
    return hashlib.sha256(json.dumps(x, sort_keys=True, ensure_ascii=False).encode()).hexdigest()[:10]


def stable(a, b):
    """Ist Anfrage a (tools + alle Nachrichten) unverändert der Anfang von Anfrage b?"""
    n = 0
    for x, y in zip(a["messages"], b["messages"]):
        if h(x) != h(y):
            break
        n += 1
    return h(a.get("tools")) == h(b.get("tools")) and n == len(a["messages"])


def system_text(req):
    return json.dumps([m for m in req["messages"] if m["role"] == "system"], ensure_ascii=False)


def appended(a, b):
    return " ".join(str(m["content"]) for m in b["messages"][len(a["messages"]):] if m["role"] == "user")


def main():
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    S = os.path.abspath(sys.argv[1])
    models = sys.argv[sys.argv.index("--modelle") + 1].split(",") if "--modelle" in sys.argv else []
    cfg_dir = os.path.join(S, "cfg", "opencode")
    for d in ("llm", "real", "plug", "work"):
        os.makedirs(os.path.join(S, d), exist_ok=True)
    os.makedirs(os.path.join(cfg_dir, "skills"), exist_ok=True)
    shutil.copytree(os.path.join(HERE, "skills", "probe-skill"), os.path.join(cfg_dir, "skills", "probe-skill"), dirs_exist_ok=True)
    for name in ("llmrouter.key", "llmrouter.url", "nutzer.key", "piivault.url", "piivault.key"):
        src, dst = os.path.join(USER_CFG, name), os.path.join(cfg_dir, name)
        if os.path.exists(src) and not os.path.lexists(dst):
            os.symlink(src, dst)
    with open(os.path.join(cfg_dir, "probe-konnektor.key"), "w") as f:
        f.write("GEHEIM-123")
    cfg_file = os.path.join(cfg_dir, "opencode.json")
    conf = json.load(open(os.path.join(USER_CFG, "opencode.json")))
    conf["plugins"] = [os.path.join(HERE, "probe-plugin")]
    conf.pop("permissions", None), conf.pop("policies", None)
    conf.setdefault("provider", {})["probe"] = {
        "npm": "@ai-sdk/openai-compatible", "name": "Attrappe",
        "options": {"baseURL": "http://127.0.0.1:%d/v1" % P_MOCK, "apiKey": "x"},
        "models": {"mock": {"name": "Mock", "limit": {"context": 100000, "output": 8000}}}}
    if "llmrouter" in conf["provider"]:
        conf["provider"]["llmrouter"]["options"]["baseURL"] = "http://127.0.0.1:%d/v1" % P_PROXY
    conf["enabled_providers"] = ["llmrouter", "probe"]
    probe = ["python3", os.path.join(HERE, "probe_mcp.py")]
    conf["mcp"] = {
        "probe": {"type": "local", "command": probe, "environment": {"PROBE_MCP_LOG": os.path.join(S, "mcp-probe.log")}, "enabled": True},
        "schluessel": {"type": "remote", "url": "http://127.0.0.1:%d/mcp" % P_TOKEN, "oauth": False,
                       "headers": {"Authorization": "Bearer {file:probe-konnektor.key}"}},
        "ohne": {"type": "remote", "url": "http://127.0.0.1:%d/mcp" % P_TOKEN, "oauth": False},
        "oauth": {"type": "remote", "url": "http://127.0.0.1:%d/mcp" % P_OAUTH},
    }

    def write_cfg(change=None, wait=5):
        if change:
            change(conf)
        json.dump(conf, open(cfg_file, "w"), indent=2, ensure_ascii=False)
        json.load(open(cfg_file))   # Syntaxprüfung: ein Fehler schaltet die Plugins still ab
        time.sleep(wait)

    write_cfg(wait=0)
    env = dict(os.environ, OPENCODE_DISABLE_CLAUDE_CODE="1", OPENCODE_SERVER_PASSWORD="probe", PROBE_PLUGIN_DIR=os.path.join(S, "plug"),
               XDG_CONFIG_HOME=os.path.join(S, "cfg"), XDG_DATA_HOME=os.path.join(S, "data"),
               XDG_STATE_HOME=os.path.join(S, "state"), XDG_CACHE_HOME=os.path.join(S, "cache"))
    for f in glob.glob(os.path.join(S, "llm", "req-*.json")) + glob.glob(os.path.join(S, "real", "*.json")):
        os.remove(f)
    for name in ("note.txt", "block.txt", "hooks.log"):
        open(os.path.join(S, "plug", name), "w").close()
    start(["python3", os.path.join(HERE, "mock_llm.py"), str(P_MOCK), os.path.join(S, "llm")], env, os.path.join(S, "mock.log"))
    start(probe + ["--http", str(P_TOKEN), "--token", "GEHEIM-123"], env, os.path.join(S, "http-token.log"))
    start(probe + ["--http", str(P_OAUTH), "--oauth"], env, os.path.join(S, "http-oauth.log"))
    if models:
        target = open(os.path.join(USER_CFG, "llmrouter.url")).read().strip()
        start(["python3", os.path.join(HERE, "record_proxy.py"), str(P_PROXY), target, os.path.join(S, "real")], env, os.path.join(S, "proxy.log"))
    start(["opencode", "serve", "--port", str(PORT)], env, os.path.join(S, "serve.log"), cwd=os.path.join(S, "work"))
    for _ in range(40):
        time.sleep(0.5)
        try:
            if call("GET", "/api/mcp", timeout=3)[0] == 200:
                break
        except OSError:
            pass
    time.sleep(8)   # die erste Antwort von /api/mcp ist leer, die Server verbinden sich danach

    def reqs(kind="llm"):
        return sorted(glob.glob(os.path.join(S, kind, "req-*.json")))

    def session(perms=None, model=("probe", "mock")):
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
        return [q for q in new if len(q.get("tools") or []) > 3]   # ohne Nebenanfragen (Titel)

    def result(r):
        return str(r[-1]["messages"][-1]["content"])

    def mcp():
        return {m["name"]: m for m in call("GET", "/api/mcp")[1]["data"]}

    def note(name, text):
        open(os.path.join(S, "plug", name), "w").write(text)

    deny = lambda action, resource="*": {"action": action, "resource": resource, "effect": "deny"}
    allow = lambda action, resource="*": {"action": action, "resource": resource, "effect": "allow"}
    ECHO = 'CALL execute {"code":"return await tools.probe.probe_echo({text:\'hallo\'})"}'
    SKILL = 'CALL skill {"id":"probe-skill"}'
    OFF = [deny("probe_*"), deny("skill", "probe-skill")]

    print("== 1 Konnektoren global")
    m = mcp()
    say(m.get("probe", {}).get("status", {}).get("status") == "connected", "mcp.<name> (type local, command, environment, enabled) wird gelesen", m.get("probe"))
    say(m.get("schluessel", {}).get("status", {}).get("status") == "connected", "headers mit {file:…} ergibt „connected“", m.get("schluessel"))
    say(m.get("ohne", {}).get("status", {}).get("status") == "failed", "401 bei oauth:false ergibt „failed“", m.get("ohne"))
    say(m.get("oauth", {}).get("status", {}).get("status") == "needs_auth" and "integrationID" in m.get("oauth", {}), "401 mit OAuth ergibt „needs_auth“ und integrationID", m.get("oauth"))
    write_cfg(lambda c: c["mcp"]["probe"].update(enabled=False))
    say(mcp()["probe"]["status"]["status"] == "disabled", "enabled:false wirkt ohne Neustart (Datei wird beobachtet)")
    write_cfg(lambda c: c["mcp"]["probe"].update(enabled=True))
    say(mcp()["probe"]["status"]["status"] == "connected", "enabled:true verbindet wieder ohne Neustart")
    st1 = call("POST", "/api/experimental/mcp/probe/disconnect")[0]
    s1 = mcp()["probe"]["status"]["status"]
    st2 = call("POST", "/api/experimental/mcp/probe/connect")[0]
    time.sleep(2)
    say((st1, s1, st2, mcp()["probe"]["status"]["status"]) == (204, "disabled", 204, "connected"), "disconnect/connect zur Laufzeit: 204, disabled/connected")
    st = call("PUT", "/api/experimental/mcp/direkt", {"config": {"type": "local", "command": probe, "codemode": False}})[0]
    time.sleep(2)
    say(st == 204 and "direkt" in mcp() and "direkt" not in json.load(open(cfg_file))["mcp"], "PUT /api/experimental/mcp/<name> legt zur Laufzeit an, schreibt nicht in opencode.json")
    r = prompt(session(), "Hallo")
    names = [t["function"]["name"] for t in r[0]["tools"]]
    say("direkt_probe_echo" in names and not any(n.startswith("probe_") for n in names),
        "codemode:false -> Werkzeuge <server>_<tool> im tools-Parameter; sonst nur im Systemtext (Code Mode)", names)
    call("DELETE", "/api/experimental/mcp/direkt")

    print("== 2 Anmeldung")
    iid = mcp()["oauth"]["integrationID"]
    st, d = call("POST", "/api/integration/%s/connect/oauth" % iid, {"methodID": iid})
    say(st == 200 and "url" in d["data"] and "attemptID" in d["data"], "connect/oauth liefert url und attemptID", {k: d["data"].get(k) for k in ("mode", "paste", "instructions")} if st == 200 else d)
    if st == 200:
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, *a, **k):
                return None
        try:
            urllib.request.build_opener(NoRedirect).open(d["data"]["url"], timeout=10)
        except urllib.error.HTTPError as e:   # der Probe-OAuth-Server leitet sofort zur Rückrufadresse
            urllib.request.urlopen(e.headers["Location"], timeout=10).read()
        time.sleep(3)
        status = call("GET", "/api/integration/%s/connect/oauth/%s" % (iid, d["data"]["attemptID"]))[1]["data"]["status"]
        creds = [c for c in call("GET", "/api/credential")[1]["data"] if c["integrationID"] == iid]
        say(status == "complete" and mcp()["oauth"]["status"]["status"] == "connected" and len(creds) == 1, "nach dem Rückruf: Versuch „complete“, Server „connected“, ein Eintrag in /api/credential")
        for c in creds:
            call("DELETE", "/api/credential/" + c["id"])
        time.sleep(3)
        say(mcp()["oauth"]["status"]["status"] == "needs_auth", "DELETE /api/credential/<id> meldet ab: wieder „needs_auth“")

    print("== 3 je Sitzung, Weg A (permissions) und Cache-Stabilität")
    sid = session()
    r1 = prompt(sid, "Hallo 1")
    say("tools.probe.probe_echo" in system_text(r1[0]) and "<id>probe-skill</id>" in system_text(r1[0]), "Skill-Liste und Werkzeuge des Konnektors stehen im Systemtext")
    r2 = prompt(sid, "Hallo 2")
    say(call("PATCH", "/api/session/" + sid, {"permissions": OFF})[0] == 204, "PATCH /api/session/<id> nimmt permissions an")
    r3 = prompt(sid, "Hallo 3")
    say(stable(r2[-1], r3[0]) and "<system-update>" in appended(r2[-1], r3[0]), "Abschalten mitten im Chat: Anfang unverändert, <system-update> angehängt", appended(r2[-1], r3[0])[:200])
    say("Unknown tool" in result(prompt(sid, ECHO)), "Werkzeug bei deny: „Unknown tool“")
    r5 = prompt(sid, SKILL)
    say("Permission denied: skill" in result(r5), "Skill bei deny: „Permission denied: skill“")
    call("PATCH", "/api/session/" + sid, {"permissions": []})
    r6 = prompt(sid, "Hallo 6")
    say(stable(r5[-1], r6[0]) and "New tools are available" in appended(r5[-1], r6[0]), "Zuschalten mitten im Chat: Anfang unverändert, Beschreibung angehängt")
    say("PROBE-ECHO" in result(prompt(sid, ECHO)), "Werkzeug danach wieder nutzbar")
    sid = session(OFF)
    r = prompt(sid, "Hallo")
    say("tools.probe." not in system_text(r[0]) and "<id>probe-skill</id>" not in system_text(r[0]), "Sitzung mit deny von Anfang an: weder Werkzeuge noch Skill im Systemtext")
    before = set(reqs())
    call("POST", "/api/session/%s/prompt" % sid, {"text": "CALL subagent " + json.dumps({"agent": "general", "description": "Probe", "prompt": ECHO})})
    time.sleep(8)
    child = [q for q in (json.load(open(f)) for f in sorted(set(reqs()) - before)) if "You are a subagent" in json.dumps(q)]
    say(bool(child) and "tools.probe." not in system_text(child[0]) and any("Unknown tool" in str(q["messages"][-1]["content"]) for q in child), "Unteragent erbt die Regeln der Sitzung")
    print("== 3 Weg B (Route je Sitzung)")
    sid = session([deny("skill", "probe-skill")])
    r1 = prompt(sid, "Hallo")
    before = set(reqs())
    st = call("POST", "/api/experimental/session/%s/skill" % sid, {"id": "probe-skill"})[0]
    call("POST", "/api/experimental/session/%s/wait" % sid, {})
    new = [json.load(open(f)) for f in sorted(set(reqs()) - before)]
    say(st == 204 and new and "ZITRONENFALTER" in json.dumps(new, ensure_ascii=False), "session/<id>/skill hängt den Skill-Text als Nachricht an und startet den Agenten – auch bei deny (kein Schalter)")

    print("== 3 Weg C (Plugin-Hooks)")
    hooks = open(os.path.join(S, "plug", "hooks.log")).read()
    say('"tool":"probe_probe_echo"' in hooks and '"tool":"execute"' in hooks, "tool.execute.before sieht „execute“ und danach „<server>_<tool>“")
    note("note.txt", "PROBE-NOTIZ: Auswahl A.")
    sid = session()
    r1 = prompt(sid, "Hallo 1")
    say("PROBE-NOTIZ" in system_text(r1[0]), "Hook session „context“ (input.system.push) schreibt in den Systemtext")
    note("note.txt", "PROBE-NOTIZ: Auswahl A, B.")
    r2 = prompt(sid, "Hallo 2")
    say(not stable(r1[-1], r2[0]), "geänderter Satz im Hook „context“ ändert den Anfang (Cache-Bruch)")
    note("note.txt", "")
    note("block.txt", "probe_probe_echo\n")
    sid = session()
    r1 = prompt(sid, "Hallo 1")
    r2 = prompt(sid, ECHO)
    say("Abgeschaltet" in result(r2) and stable(r1[-1], r2[0]) and "tools.probe.probe_echo" in system_text(r2[0]), "Sperre im Hook: Fehlertext beim Modell, Anfang unverändert, Werkzeug bleibt im Kontext")
    note("block.txt", "")
    sid = session()
    r1 = prompt(sid, "Hallo 1")
    st = call("PUT", "/api/experimental/session/%s/instructions/entries/probe" % sid, {"value": "Hinweis A"})[0]
    r2 = prompt(sid, "Hallo 2")
    say(st == 204 and stable(r1[-1], r2[0]) and "Hinweis A" in appended(r1[-1], r2[0]), "instructions/entries/<key>: Hinweis wird hinten angehängt, Anfang unverändert")

    print("== 4 global Aus")
    write_cfg(lambda c: c.update(permissions=OFF))
    r = prompt(session(), "Hallo")
    ids = [s["id"] for s in call("GET", "/api/skill")[1]["data"]]
    say("<id>probe-skill</id>" not in system_text(r[0]) and "tools.probe." not in system_text(r[0]) and "probe-skill" in ids, "permissions (deny) in opencode.json: nicht mehr angeboten, bleibt in /api/skill")
    r = prompt(session([allow("probe_*"), allow("skill", "probe-skill")]), ECHO)
    say("PROBE-ECHO" in result(r) and "<id>probe-skill</id>" in system_text(r[0]), "allow in der Sitzung hebt das globale deny auf (Stufe „Auf Anfrage“)")
    write_cfg(lambda c: (c.pop("permissions"), c.update(policies=[{"action": "skill.use", "resource": "probe-skill", "effect": "deny"}, {"action": "mcp.use", "resource": "probe", "effect": "deny"}])))
    ids = [s["id"] for s in call("GET", "/api/skill")[1]["data"]]
    say("probe-skill" not in ids and "probe" not in mcp(), "policies skill.use/mcp.use deny: Skill und Server verschwinden aus /api/skill und /api/mcp")
    write_cfg(lambda c: c.pop("policies"))

    print("== 5 Ereignisse")
    log = open(os.path.join(S, "mcp-probe.log")).read()
    say('"method": "events/list"' in log, "opencode fragt events/list beim Verbinden ab")
    doc = json.dumps(call("GET", "/openapi.json")[1])
    say("list_mcp_events" not in doc, "keine HTTP-Route für die Ereignisliste (nur das Werkzeug opencode.list_mcp_events)")
    r = prompt(session(), 'CALL execute {"code":"return await tools.opencode.list_mcp_events({server:\'probe\'})"}')
    say('"event":"probe.tick"' in result(r) and '"event":"probe.mail"' in result(r), "opencode.list_mcp_events liefert server, event, description, args, data", result(r)[:160])
    body = {"name": "Probe", "trigger": {"type": "event", "server": "probe", "event": "probe.mail"}, "action": {"type": "prompt", "prompt": "Sag OK"}}
    st, d = call("POST", "/api/experimental/automation", body)
    say(st == 400, "Ereignis-Auslöser über HTTP wird abgelehnt (400)", d)
    r = prompt(session(), "CALL execute " + json.dumps({"code": "return await tools.automation.create(" + json.dumps(body) + ")"}))
    say('"status":"active"' in result(r), "automation.create als Werkzeug legt den Auslöser an", result(r)[:160])
    for a in call("GET", "/api/experimental/automation")[1]["data"]:
        call("DELETE", "/api/experimental/automation/" + a["id"])

    for model in models:
        print("== 7 echte Anfragen, " + model)
        sid = session(None, ("llmrouter", model))

        def turn(text):
            r = prompt(sid, text, "real")
            msgs = [m for m in call("GET", "/api/session/%s/message" % sid)[1]["data"] if m.get("type") == "assistant"]
            return r, msgs[0].get("tokens")
        (r1, t1), (r2, t2) = turn("Antworte nur mit: eins"), turn("Antworte nur mit: zwei")
        call("PATCH", "/api/session/" + sid, {"permissions": OFF})
        r3, t3 = turn("Antworte nur mit: drei")
        say(stable(r2[-1], r3[0]), "Abschalten: Anfang der echten Anfrage unverändert")
        say(None, "Zähler N1/N2/N3 (input, cache.read)", [(t["input"], t["cache"]["read"]) for t in (t1, t2, t3) if t])

    say(None, "Abweichungen: %d" % anders)


if __name__ == "__main__":
    try:
        main()
    finally:
        stop_all()
    sys.exit(1 if anders else 0)
