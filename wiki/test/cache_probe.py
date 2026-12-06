#!/usr/bin/env python3
"""Probe „Wissen je Chat ist cache-stabil“ zum Wiederholen (docs/wiki.md, Abschnitt 7).

  python3 wiki/test/cache_probe.py <leerer Scratch-Ordner> [--vergleich main] [--modelle rhapsody-4.1,canto-4]

Startet einen eigenen opencode-Dienst (eigenes HOME und eigene XDG-Ordner im Scratch-Ordner, nur
dieses Plugin), eine Modell-Attrappe (tools/konnektoren_vorpruefung/mock_llm.py) und führt einen Chat:

  Auswahl „handbuch“ · Nachricht 1 · Nachricht 2 · Auswahl ändern (+ „projekt“, mit
  `wiki.py chat --session ID --set projekt --on`, wie es die App tut) · Nachricht 3 · Nachricht 4

Geprüft wird an den mitgeschnittenen Anfragen: Systemtext, Werkzeuge und alle früheren Nachrichten
von Nachricht 3 sind byte-gleich zu Nachricht 2, und die neue Auswahl steht in einer angehängten
Mitteilung. Jede Zeile beginnt mit OK, ANDERS oder INFO; ANDERS heißt: Der Anfang bleibt nicht
stabil (oder opencode verhält sich anders als am 06.12.2026 mit 2.4.4).

  --vergleich REF   vorher derselbe Ablauf mit dem Plugin aus dem Git-Stand REF (z. B. main oder
                    wiki-v2.0.0), als INFO-Zeilen. Vor Nachricht 3 liegen dann 21 Sekunden Pause
                    (das Plugin 2.0.0 ermittelt die Auswahl höchstens alle 20 Sekunden neu).
  --modelle A,B     zusätzlich echte Anfragen an den LLM-Router über einen Mitschnitt-Proxy
                    (record_proxy.py): Cache-Zähler, Dauer und bei canto die Einlesezeit je
                    Nachricht; dort liegt der Wechsel vor Nachricht 5, dazu eine Kontrolle ohne
                    Wechsel (canto-4 fällt einmal je Chat von selbst zurück). Liest dafür
                    provider.llmrouter und llmrouter.key/.url aus ~/.config/opencode (nur lesen).
  --zeichen N       Länge des Fülltexts in Nachricht 1 (Vorgabe 30000)

Der Dienst des Benutzers, ~/.config/opencode und ~/.opencode werden nicht verändert. Am Ende
beendet das Skript alle gestarteten Prozesse.
"""
import base64, glob, json, os, shutil, signal, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
TOOLS = os.path.join(REPO, "tools", "konnektoren_vorpruefung")
USER_CFG = os.path.expanduser("~/.config/opencode")
OPENCODE = shutil.which("opencode") or os.path.expanduser("~/.opencode/bin/opencode")
PORT, P_MOCK, P_PROXY = 18960, 18961, 18962
U = "http://127.0.0.1:%d" % PORT
AUTH = "Basic " + base64.b64encode(b"opencode:probe").decode()
NOTE = "Knowledge collections in this chat: "
procs = []
anders = 0


def say(ok, text, detail=""):
    global anders
    if ok is False:
        anders += 1
    print(("INFO  " if ok is None else "OK    " if ok else "ANDERS") + " " + text + (("  | " + str(detail)[:400]) if detail else ""), flush=True)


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


def stable(a, b):
    """Ist Anfrage a (Werkzeuge und alle Nachrichten, Systemtext zuerst) byte-gleich der Anfang von Anfrage b?"""
    return raw(a.get("tools")) == raw(b.get("tools")) and len(b["messages"]) >= len(a["messages"]) and all(
        raw(x) == raw(y) for x, y in zip(a["messages"], b["messages"]))


def system_text(req):
    return json.dumps([m for m in req["messages"] if m["role"] == "system"], ensure_ascii=False)


def appended(a, b):
    """Was Anfrage b nach dem Stand von a an Benutzer-Nachrichten dazubekam (ohne die Antwort des Modells)."""
    return [str(m["content"]) for m in b["messages"][len(a["messages"]):] if m["role"] == "user"]


def filler(chars):
    words = "Der Bericht nennt Fristen Zuständigkeiten Beträge und offene Punkte der Abteilungen im laufenden Jahr".split()
    out, n = [], 0
    while sum(len(w) + 1 for w in out) < chars:
        out.append(words[(n * 7 + n // 5) % len(words)] + (" %d." % n if n % 9 == 0 else ""))
        n += 1
    return " ".join(out)[:chars]


def run(S, plugin, label, models, pause, chars, check):
    """Ein Ablauf mit dem Plugin im Ordner `plugin`. check=True: OK/ANDERS, sonst nur INFO (Vergleichslauf)."""
    home = os.path.join(S, label, "home")
    cfg_dir = os.path.join(home, ".config", "opencode")
    base = os.path.join(S, label)
    for d in ("llm", "real", "work"):
        os.makedirs(os.path.join(base, d), exist_ok=True)
    os.makedirs(cfg_dir, exist_ok=True)
    conf = {"provider": {}}
    if models:
        user = json.load(open(os.path.join(USER_CFG, "opencode.json")))
        conf["provider"]["llmrouter"] = user["provider"]["llmrouter"]
        conf["provider"]["llmrouter"]["options"]["baseURL"] = "http://127.0.0.1:%d/v1" % P_PROXY
        for name in ("llmrouter.key", "llmrouter.url", "nutzer.key"):
            src, dst = os.path.join(USER_CFG, name), os.path.join(cfg_dir, name)
            if os.path.exists(src) and not os.path.lexists(dst):
                os.symlink(src, dst)
    conf["plugins"] = [plugin]
    conf["provider"]["probe"] = {
        "npm": "@ai-sdk/openai-compatible", "name": "Attrappe",
        "options": {"baseURL": "http://127.0.0.1:%d/v1" % P_MOCK, "apiKey": "x"},
        "models": {"mock": {"name": "Mock", "limit": {"context": 100000, "output": 8000}}}}
    conf["enabled_providers"] = list(conf["provider"])
    cfg_file = os.path.join(cfg_dir, "opencode.json")
    json.dump(conf, open(cfg_file, "w"), indent=2, ensure_ascii=False)
    json.load(open(cfg_file))   # Syntaxprüfung: ein Fehler schaltet die Plugins still ab
    env = dict(os.environ, HOME=home, USERPROFILE=home, OPENCODE_DISABLE_CLAUDE_CODE="1", OPENCODE_SERVER_PASSWORD="probe",
               XDG_CONFIG_HOME=os.path.join(home, ".config"), XDG_DATA_HOME=os.path.join(base, "data"),
               XDG_STATE_HOME=os.path.join(base, "state"), XDG_CACHE_HOME=os.path.join(base, "cache"),
               LLM_WIKI_REGISTRY=os.path.join(cfg_dir, "llm-wiki.json"), LLM_WIKI_CHATS=os.path.join(cfg_dir, "llm-wiki-chats"),
               LLM_WIKI_HOME=os.path.join(home, "Wissen"))
    for key in ("LLM_WIKI", "LLM_WIKI_SESSION", "LLM_WIKI_DIR", "OPENCODE_SESSION_ID", "OPENCODE_PYTHON_ENV"):
        env.pop(key, None)
    wiki_py = os.path.join(plugin, "skills", "llm-wiki", "scripts", "wiki.py")

    def wiki(*args):
        out = subprocess.run([sys.executable, wiki_py, *args, "--json"], env=env, capture_output=True, text=True, timeout=60)
        assert out.returncode == 0, (args, out.stderr[-400:])
        return json.loads(out.stdout)

    for name in ("handbuch", "projekt"):
        wiki("init", "--name", name, "--search", "on-demand", os.path.join(home, "Wissen", name))
    start([sys.executable, os.path.join(TOOLS, "mock_llm.py"), str(P_MOCK), os.path.join(base, "llm")], env, os.path.join(base, "mock.log"))
    if models:
        target = open(os.path.join(USER_CFG, "llmrouter.url")).read().strip()
        start([sys.executable, os.path.join(TOOLS, "record_proxy.py"), str(P_PROXY), target, os.path.join(base, "real")], env, os.path.join(base, "proxy.log"))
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
    time.sleep(4)   # das Plugin legt beim ersten Start Skill und Befehl ab

    def reqs(kind):
        return sorted(glob.glob(os.path.join(base, kind, "req-*.json")))

    def session(model):
        st, d = call("POST", "/api/session", {"title": "probe", "model": {"providerID": model[0], "id": model[1]}})
        assert st == 200, (st, d)
        return d["data"]["id"]

    def prompt(sid, text, kind="llm", settle=0.0):
        """Schickt eine Nachricht, wartet auf das Ende; liefert die Hauptanfragen (ohne Titel) mit ihrer Nummer."""
        before = set(reqs(kind))
        call("POST", "/api/session/%s/prompt" % sid, {"text": text})
        call("POST", "/api/experimental/session/%s/wait" % sid, {}, timeout=900)
        time.sleep(0.5 + settle)
        out = []
        for f in sorted(set(reqs(kind)) - before):
            q = json.load(open(f))
            if len(q.get("tools") or []) > 3:
                q["_usage"] = f.replace("req-", "usage-")
                out.append(q)
        return out

    def entries(sid):
        return call("GET", "/api/experimental/session/%s/instructions/entries" % sid)[1]

    def note_ok(ok, text, detail=""):
        say(ok if check else None, ("" if check else "[%s] %s: " % (label, "ja" if ok else "NEIN")) + text, detail)

    def chat(sid, kind, first, switch=True, warm=0):
        """Nachricht 1, 2 (und `warm` weitere), Auswahl ändern, noch zwei Nachrichten; liefert die Anfragen je Nachricht."""
        wiki("chat", "--session", sid, "--dir", os.path.join(base, "work"), "--set", "handbuch", "--on")
        r1 = prompt(sid, first, kind)
        r2 = prompt(sid, "Antworte nur mit: zwei", kind)
        more = [prompt(sid, "Antworte nur mit: weiter %d" % n, kind) for n in range(warm)]
        if switch:
            state = wiki("chat", "--session", sid, "--set", "projekt", "--on")   # so schaltet die App um
            assert [c["name"] for c in state["collections"] if c["on"]] == ["handbuch", "projekt"], state
        if pause:
            time.sleep(pause)
        r3 = prompt(sid, "Antworte nur mit: drei", kind)
        r4 = prompt(sid, "Antworte nur mit: vier", kind)
        return [r1, r2, *more, r3, r4]

    print("== %s: Attrappe (%s)" % (label, plugin))
    sid = session(("probe", "mock"))
    r1, r2, r3, r4 = chat(sid, "llm", "Hallo 1")
    assert r1 and r2 and r3 and r4, "keine Anfragen mitgeschnitten, siehe " + os.path.join(base, "serve.log")
    note_ok(NOTE + "handbuch (writable)." in system_text(r1[0]), "Nachricht 1: Auswahl „handbuch“ steht im Systemtext")
    note_ok(stable(r1[-1], r2[0]) and not any(NOTE in t for t in appended(r1[-1], r2[0])), "Nachricht 2 (Auswahl gleich): Anfang byte-gleich, nichts angehängt")
    new = appended(r2[-1], r3[0])
    note_ok(stable(r2[-1], r3[0]), "Nachricht 3 (Auswahl geändert): Systemtext, Werkzeuge und frühere Nachrichten byte-gleich zu Nachricht 2",
            "Systemtext gleich: %s, gleiche Nachrichten am Anfang: %d von %d" % (
                raw(r2[-1]["messages"][0]) == raw(r3[0]["messages"][0]),
                next((i for i, (x, y) in enumerate(zip(r2[-1]["messages"], r3[0]["messages"])) if raw(x) != raw(y)), len(r2[-1]["messages"])),
                len(r2[-1]["messages"])))
    hit = [t for t in new if NOTE + "handbuch (writable), projekt (writable)." in t]
    note_ok(bool(hit) and "<system-update>" in hit[0], "Nachricht 3: neue Auswahl steht in einer angehängten Mitteilung", (hit or new)[0])
    note_ok(stable(r3[-1], r4[0]) and not any(NOTE in t for t in appended(r3[-1], r4[0])), "Nachricht 4 (Auswahl gleich): Anfang byte-gleich, nichts angehängt")
    if check:
        got = entries(sid)
        say(isinstance(got, dict) and [e["key"] for e in got.get("data", [])] == ["wissen"], "die Sitzung hat genau einen Eintrag „wissen“", got)
        before = set(reqs("llm"))
        call("POST", "/api/session/%s/prompt" % sid, {"text": "CALL subagent " + json.dumps({"agent": "general", "description": "Probe", "prompt": "Sag hallo"})})
        call("POST", "/api/experimental/session/%s/wait" % sid, {}, timeout=120)
        time.sleep(3)
        child = [q for q in (json.load(open(f)) for f in sorted(set(reqs("llm")) - before)) if "You are a subagent" in json.dumps(q)]
        say(bool(child) and NOTE + "handbuch (writable), projekt (writable)." in system_text(child[0]), "Unteragent: Auswahl der Hauptsitzung steht in seinem Systemtext")
        wiki("chat", "--session", sid, "--set", "handbuch", "--off")
        wiki("chat", "--session", sid, "--set", "projekt", "--off")
        r5 = prompt(sid, "Hallo 5")
        say(stable(r4[-1], r5[0]) and any('"wissen" no longer applies' in t for t in appended(r4[-1], r5[0])), "alles abgewählt: Anfang byte-gleich, Rücknahme angehängt")

    # canto-4 fällt auch ohne jede Änderung einmal je Chat auf das Ende des Systemtexts zurück, bei der
    # Nachricht nach dem ersten Cache-Treffer (docs/plan-skills-konnektoren-0-ergebnis.md, 7 b). Deshalb
    # hier erst vier Nachrichten, dann der Wechsel vor Nachricht 5, und eine Kontrolle ohne Wechsel.
    for model, switch in [(m, w) for m in models for w in ((True, False) if check else (True,))]:
        what = "Auswahl vor Nachricht 5 geändert" if switch else "Kontrolle ohne Wechsel"
        print("== %s: echte Anfragen, %s, %s" % (label, model, what))
        sid = session(("llmrouter", model))
        rs = chat(sid, "real", "Antworte nur mit: eins. Der folgende Text ist nur Ballast%s.\n\n" % ("" if switch else " (Kontrolle)") + filler(chars), switch, 2)
        if not all(rs):
            say(None, "[%s] %s: keine Antwort mitgeschnitten (Router erreichbar?)" % (label, model), open(os.path.join(base, "serve.log")).read()[-300:])
            continue
        note_ok(stable(rs[3][-1], rs[4][0]), "%s, Nachricht 5: Anfang der echten Anfrage byte-gleich zu Nachricht 4" % model)
        for n, r in enumerate(rs, 1):
            try:
                u = json.load(open(r[0]["_usage"]))
            except (OSError, ValueError):
                u = {}
            usage = u.get("usage") or {}
            details = usage.get("prompt_tokens_details") or {}
            # first_delta_ms des Proxys taugt bei canto nicht (ein leeres erstes Stück kommt sofort):
            # dort ist kapitsa.prefill_ms die Einlesezeit, also die Zeit bis zum ersten Token.
            say(None, "[%s] %s Nachricht %d: cached_tokens %s von %s, Antwort fertig nach %s ms%s" % (
                label, model, n, details.get("cached_tokens"), usage.get("prompt_tokens"), u.get("total_ms"),
                ", Einlesen (prefill_ms) %s" % (usage.get("kapitsa") or {}).get("prefill_ms") if usage.get("kapitsa") else ""))
    stop_all()
    time.sleep(1)


def main():
    if len(sys.argv) < 2 or sys.argv[1].startswith("-"):
        sys.exit(__doc__)
    S = os.path.abspath(sys.argv[1])
    opt = lambda name, default=None: sys.argv[sys.argv.index(name) + 1] if name in sys.argv else default
    models = [m for m in (opt("--modelle") or "").split(",") if m]
    ref = opt("--vergleich")
    chars = int(opt("--zeichen", "30000"))
    os.makedirs(S, exist_ok=True)
    if ref:
        old = os.path.join(S, "plugin-" + ref.replace("/", "_"))
        shutil.rmtree(old, ignore_errors=True)
        os.makedirs(old)
        tar = subprocess.run(["git", "-C", REPO, "archive", ref, "wiki"], capture_output=True, check=True).stdout
        subprocess.run(["tar", "-x", "-C", old], input=tar, check=True)
        run(S, os.path.join(old, "wiki"), "alt", models, 21, chars, False)
    run(S, os.path.join(REPO, "wiki"), "neu", models, 21 if ref else 0, chars, True)
    say(None, "Abweichungen: %d" % anders)


if __name__ == "__main__":
    try:
        main()
    finally:
        stop_all()
    sys.exit(1 if anders else 0)
