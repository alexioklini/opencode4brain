"""Load check: N users, each a chat whose every model request sends its whole history."""
import json, random, statistics, sys, threading, time, urllib.request
URL, TOKEN, USERS = sys.argv[1], sys.argv[2], int(sys.argv[3])
FIRST = ["Lukas","Anna","Markus","Sabine","Georg","Petra","Thomas","Maria","Stefan","Julia"]
LAST = ["Maier","Berger","Weber","Gruber","Steiner","Novak","Huber","Wagner","Pichler","Moser"]
FILLER = "Dies ist ein Absatz mit gewöhnlichem Text über das Projekt, die Planung und die nächsten Schritte ohne Personenbezug. "
SYSTEM = ("You are an AI agent running in a coding harness. Use the tools. " * 400)[:26000]
def call(path, body, timeout=300):
    r = urllib.request.Request(URL + path, data=json.dumps(body).encode(), headers={"Authorization": "Bearer " + TOKEN, "Content-Type": "application/json"}, method="POST")
    t = time.perf_counter(); out = json.load(urllib.request.urlopen(r, timeout=timeout)); return time.perf_counter() - t, out
def user(i, phase, results, barrier):
    rnd = random.Random(i); sid = f"bench-{phase}-{i}"
    history = [{"text": SYSTEM, "mode": "vault", "source": ""}]
    barrier.wait()
    for turn in range(TURNS):
        name = f"{rnd.choice(FIRST)} {rnd.choice(LAST)}"
        history.append({"text": f"Bitte schreibe Herrn Mag. {name} wegen Rechnung {rnd.randint(1000,9999)} ({turn}-{i}). " + FILLER * 3, "mode": "full", "source": "Eingabe"})
        results["prompt"].append(call("/v1/anonymize", {"session_id": sid, "items": history, "interactive": False})[0])
        history.append({"text": "Ich lese die Datei.", "mode": "vault", "source": ""})
        doc = "".join(f"Zeile {n} ({i}-{turn}): {FILLER}Kontakt {rnd.choice(FIRST)} {rnd.choice(LAST)}, Tel. +43 664 {rnd.randint(1000000,9999999)}.\n" for n in range(TOOL_LINES))
        history.append({"text": doc, "mode": "full", "source": "Werkzeug read"})
        results["tool"].append(call("/v1/anonymize", {"session_id": sid, "items": history, "interactive": False})[0])
        history.append({"text": f"Erledigt für {name}. " + FILLER * 5, "mode": "vault", "source": ""})
        results["repeat"].append(call("/v1/anonymize", {"session_id": sid, "items": history, "interactive": False})[0])
        results["tokens"].append(call("/v1/deanonymize", {"session_id": sid, "texts": ["grep [[PERSON_1]] kunden.csv"]})[0])
def run(phase, users):
    results = {"prompt": [], "tool": [], "repeat": [], "tokens": []}
    barrier = threading.Barrier(users)
    threads = [threading.Thread(target=user, args=(i, phase, results, barrier)) for i in range(users)]
    t = time.perf_counter(); [x.start() for x in threads]; [x.join() for x in threads]; total = time.perf_counter() - t
    print(f"{users:>3} Nutzer, {TURNS} Züge, Werkzeugergebnis {TOOL_LINES*170//1000} KB: gesamt {total:5.1f} s")
    for k, v in results.items():
        v.sort(); print(f"     {k:7} n={len(v):4}  median {statistics.median(v)*1000:7.0f} ms   p95 {v[int(len(v)*0.95)-1]*1000:7.0f} ms   max {v[-1]*1000:7.0f} ms")
TURNS, TOOL_LINES = 3, int(sys.argv[4]) if len(sys.argv) > 4 else 120
run("a", 1); run("b", USERS)
