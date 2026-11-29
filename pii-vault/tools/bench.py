"""Load check: N users, each a chat whose every model request sends its whole history.

    bench.py <url> <token> <users> [lines] [--profile values|prose|docs|table|all] [--turns 3]
             [--doc-kb 200] [--web-kb 40] [--rows 5000] [--think 0] [--prepare] [--timeout 300] [--no-single] [--json FILE]

Run it against a test instance (own PII_VAULT_HOME and port), never against real chats.

Profiles:
  values  every tool result brings `lines` new names and phone numbers (detection and registering)
  prose   same sizes, but nothing personal anywhere (detection only)
  docs    document analysis and web research: every turn reads a document of --doc-kb with a
          name about every 2 KB (full check) and gets a web result of --web-kb that repeats some
          of the names (known values only)
  table   a large table: every chat reads a customer list of --rows rows (three personal columns,
          so about three values per row) whose columns one rule decided. Measured are the table
          itself, the unchanged history, and the side roads a large chat makes expensive: the
          placeholders for an answer (all of them, as before service 1.4.0, against only the ones
          the request carried) and the list of values (all of them against one page with the
          column values grouped)

After each run the service's diary (GET /v1/events, kind anonymize) is read for the chats of the
run and set beside the times the clients saw: waiting for the lock, detection, masking, and what
is left over outside the engine (network, JSON, waiting for a worker thread).
"""
import argparse, json, random, re, statistics, threading, time, urllib.error, urllib.parse, urllib.request

TOKEN = re.compile(r"\[\[[A-Z_]+_\d+(?:v\d+)?\]\]")

FIRST = ["Lukas", "Anna", "Markus", "Sabine", "Georg", "Petra", "Thomas", "Maria", "Stefan", "Julia"]
LAST = ["Maier", "Berger", "Weber", "Gruber", "Steiner", "Novak", "Huber", "Wagner", "Pichler", "Moser"]
FILLER = "Dies ist ein Absatz mit gewöhnlichem Text über das Projekt, die Planung und die nächsten Schritte ohne Personenbezug. "
SYSTEM = ("You are an AI agent running in a coding harness. Use the tools. " * 400)[:26000]
CALLS = {"prompt": "neue Eingabe", "tool": "neues Werkzeugergebnis", "web": "Webergebnis",
         "repeat": "unveränderter Verlauf", "tokens": "Rückübersetzung"}
# Proposed targets of docs/plan-last.md with 70 users: (median, p95) in ms.
TARGETS = {"prompt": (300, 1500), "tool": (3000, 10000), "repeat": (100, 500), "tokens": (20, 100)}
PARTS = ("lock_wait_ms", "detect_ms", "mask_ms")


def request(args, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    r = urllib.request.Request(args.url + path, data=data, method="GET" if body is None else "POST",
                               headers={"Authorization": "Bearer " + args.token, "Content-Type": "application/json"})
    started = time.perf_counter()
    out = json.load(urllib.request.urlopen(r, timeout=args.timeout))
    return time.perf_counter() - started, out


def document(rnd, tag, turn, size):
    """Running text of `size` characters; about every 2 KB a sentence names a person and a firm."""
    parts, length, n = [], 0, 0
    while length < size:
        n += 1
        part = f"Abschnitt {n} ({tag}-{turn}). " + FILLER * 16
        first, last = rnd.choice(FIRST), rnd.choice(LAST)
        part += (f"Zuständig ist Frau Dr. {first} {last} von der {last} Bau GmbH, "
                 f"erreichbar unter +43 1 {rnd.randint(1000000, 9999999)}.\n")
        parts.append(part)
        length += len(part)
    return "".join(parts)


def script(args, profile, tag, i):
    """What one chat sends, turn by turn: (ask, document, web result or None, closing answer)."""
    rnd = random.Random(i)
    turns = []
    for turn in range(args.turns):
        name = f"{rnd.choice(FIRST)} {rnd.choice(LAST)}"
        number = rnd.randint(1000, 9999)
        web = None
        if profile == "values":
            ask = f"Bitte schreibe Herrn Mag. {name} wegen Rechnung {number} ({turn}-{tag}). "
            doc = "".join(f"Zeile {n} ({tag}-{turn}): {FILLER}Kontakt {rnd.choice(FIRST)} {rnd.choice(LAST)}, "
                          f"Tel. +43 664 {rnd.randint(1000000, 9999999)}.\n" for n in range(args.lines))
            done = f"Erledigt für {name}. "
        elif profile == "docs":
            ask = f"Bitte werte den Bericht {number} ({turn}-{tag}) aus und vergleiche ihn mit dem Web. "
            doc = document(rnd, tag, turn, args.doc_kb * 1000)
            web = "".join(f"Treffer {n} ({tag}-{turn}): {FILLER * 4}Genannt wird {rnd.choice(FIRST)} {rnd.choice(LAST)}.\n"
                          for n in range(args.web_kb * 1000 // 520 + 1))
            done = "Erledigt, der Bericht ist ausgewertet. "
        else:
            ask = f"Bitte fasse den Stand zur Rechnung {number} ({turn}-{tag}) in zwei Sätzen zusammen. "
            doc = "".join(f"Zeile {n} ({tag}-{turn}): {FILLER}Der Stand ist unverändert und mit allen abgestimmt.\n"
                          for n in range(args.lines))
            done = "Erledigt, der Stand ist zusammengefasst. "
        turns.append((ask, doc, web, done))
    return turns


def as_read(doc, tag, turn):
    """The document as the tool `read` hands it over: a line that names the file, then numbered lines."""
    lines = doc.split("\n")
    return f"Read file /projekt/{tag}-{turn}.md, lines 1-{len(lines)}\n" + "\n".join(f"{n}: {line}" for n, line in enumerate(lines, 1))


def user(args, profile, sid, i, turns, calls, failures, barrier, sizes):
    """One chat. `calls` gets (kind, seconds) in the order the calls were made."""
    rnd = random.Random(f"pause-{i}")
    tag = sid.removeprefix("bench-")
    history = [{"text": SYSTEM, "mode": "vault", "source": ""}]

    def anonymize(kind):
        if args.think:
            time.sleep(args.think * rnd.uniform(0.5, 1.5))   # the model answers, the user reads
        calls.append((kind, request(args, "/v1/anonymize", {"session_id": sid, "items": history, "interactive": False})[0]))

    barrier.wait()
    if args.think:
        time.sleep(args.think * rnd.uniform(0, 1.5))   # users do not start in the same instant
    try:
        for turn, (ask, doc, web, done) in enumerate(turns):
            history.append({"text": ask + FILLER * 3, "mode": "full", "source": "Eingabe"})
            anonymize("prompt")
            history.append({"text": "Ich lese die Datei.", "mode": "vault", "source": ""})
            history.append({"text": as_read(doc, tag, turn) if args.prepare else doc, "mode": "full", "source": "Werkzeug read"})
            sizes["tool"] = len(doc)
            anonymize("tool")
            if web is not None:
                history.append({"text": "Ich suche im Web.", "mode": "vault", "source": ""})
                history.append({"text": web, "mode": "vault", "source": "Werkzeug websearch"})
                sizes["web"] = len(web)
                anonymize("web")
            history.append({"text": done + FILLER * 5, "mode": "vault", "source": ""})
            anonymize("repeat")
            calls.append(("tokens", request(args, "/v1/deanonymize", {"session_id": sid, "texts": ["grep [[PERSON_1]] kunden.csv"]})[0]))
    except (OSError, urllib.error.URLError) as error:   # a timeout ends this chat, as it would for a user
        failures.append(f"{sid}: {type(error).__name__}: {error}")


def prepare(args, scripts):
    """Sends every document ahead, as a project's files would be, and waits until they are searched."""
    started = time.perf_counter()
    chars = 0
    for turns in scripts:
        texts = [doc for _, doc, _, _ in turns]
        chars += sum(map(len, texts))
        request(args, "/v1/prepare", {"texts": texts})
    while True:
        waiting = request(args, "/v1/stats")[1]["prepare"]
        if not waiting["waiting"] and not waiting["chars"]:
            break
        time.sleep(0.2)
    seconds = time.perf_counter() - started
    print(f"\nVorbereitet: {chars // 1000} KB in {seconds:.1f} s ({chars / 1000 / seconds:.0f} KB/s), im Hintergrund")


SYLLABLES = ["Ach", "Bern", "Dorf", "Eich", "Fried", "Gers", "Hof", "Kirch", "Lang", "Moos", "Neu", "Ober", "Pern", "Rain", "Stein", "Thal", "Unter", "Wald", "Zell", "Brand"]
ENDINGS = ["leitner", "huber", "bauer", "berger", "mayr", "egger", "stätter", "hofer", "inger", "reiter", "wieser", "lechner", "moser", "auer", "bichler", "gruber"]
TABLE_CALLS = {"prompt": "neue Eingabe", "table": "Tabelle, erstes Lesen", "repeat": "unveränderter Verlauf",
               "tokens_all": "Platzhalter: alle (bis 1.3)", "tokens_some": "Platzhalter: 20 der Anfrage",
               "findings_all": "Werte: alle (bis 1.3)", "findings_page": "Werte: Seite, Spalten als Gruppe",
               "restore": "Rückübersetzung"}


def customers(rows, tag):
    """A customer list as `read` hands it over; every row has its own surname, address and number."""
    lines = ["Kundennr;Nachname;Vorname;E-Mail;Telefon;Umsatz"]
    for n in range(rows):
        last = SYLLABLES[n % 20] + SYLLABLES[(n // 20) % 20].lower() + ENDINGS[(n // 400) % 16] + (str(n // 6400) if n >= 6400 else "")
        first = FIRST[n % 10]
        lines.append(f"{10000 + n};{last};{first};{first.lower()}.{last.lower()}@{tag}.example.at;+43 664 {1000000 + n};{n % 900 + 10},00")
    return "\n".join(lines) + "\n"


def table_user(args, sid, calls, failures, barrier, sizes):
    tag = sid.removeprefix("bench-").replace("-", "")
    source = "Werkzeug read · kunden.csv"
    history = [{"text": SYSTEM, "mode": "vault", "source": ""}]

    def timed(kind, path, body=None):
        seconds, out = request(args, path, body)
        calls.append((kind, seconds))
        return out

    def anonymize(kind, interactive=False):
        return timed(kind, "/v1/anonymize", {"session_id": sid, "items": history, "interactive": interactive})

    barrier.wait()
    try:
        history.append({"text": "Bitte lies kunden.csv und fasse die Umsätze zusammen. " + FILLER, "mode": "full", "source": "Eingabe"})
        anonymize("prompt")
        history.append({"text": "Ich lese die Datei.", "mode": "vault", "source": ""})
        table = customers(args.rows, tag)
        history.append({"text": table, "mode": "fast", "source": source})
        sizes["tool"] = len(table)
        out = anonymize("table")
        some = sorted(set(TOKEN.findall(out["texts"][-1])))[:20]
        history.append({"text": "Erledigt, die Umsätze sind zusammengefasst. " + FILLER, "mode": "vault", "source": ""})
        anonymize("repeat")
        session = "/v1/sessions/" + urllib.parse.quote(sid)
        sizes["values"] = len(timed("tokens_all", session + "/tokens")["tokens"])
        assert len(timed("tokens_some", session + "/tokens", {"tokens": some})["tokens"]) == len(some)
        timed("findings_all", session + "/findings")
        page = timed("findings_page", session + "/findings?limit=200&columns=group")
        sizes["groups"] = sum(group["count"] for group in page.get("groups", []))
        timed("restore", "/v1/deanonymize", {"session_id": sid, "texts": [f"grep {' '.join(some[:3])} kunden.csv"]})
    except (OSError, urllib.error.URLError, AssertionError, KeyError) as error:
        failures.append(f"{sid}: {type(error).__name__}: {error}")


def table_run(args, users, run_id):
    """The profile `table`. One chat first decides the columns (a rule for all), as a user would
    in the review; the measured chats then take the table in under that rule."""
    first = f"bench-{run_id}-table-rule"
    asked = request(args, "/v1/anonymize", {"session_id": first, "interactive": True, "items": [
        {"text": customers(40, "regel"), "mode": "fast", "source": "Werkzeug read · kunden.csv"}]})[1]
    if asked.get("review"):
        request(args, f"/v1/review/{asked['review']['id']}/resolve", {"decisions": [], "default": "confirmed"})
    sids = [f"bench-{run_id}-table-{users}-{i}" for i in range(users)]
    calls, failures, sizes = [[] for _ in sids], [], {}
    barrier = threading.Barrier(users)
    threads = [threading.Thread(target=table_user, args=(args, sids[i], calls[i], failures, barrier, sizes)) for i in range(users)]
    started = time.perf_counter()
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    total = time.perf_counter() - started
    print(f"\nProfil table: {users} Nutzer, Tabelle mit {args.rows} Zeilen ({sizes.get('tool', 0) // 1000} KB), "
          f"{sizes.get('values', 0)} Platzhalter je Chat, {sizes.get('groups', 0)} Werte von Spaltenregeln entschieden – "
          f"gesamt {total:.1f} s, {len(failures)} von {users} Chats abgebrochen")
    print(f"  {'Aufruf':34} {'n':>4} {'Median':>9} {'95 %':>9} {'längster':>9}")
    result = {"profile": "table", "users": users, "rows": args.rows, "sizes": sizes, "total_s": round(total, 1),
              "failed_chats": len(failures), "failures": failures[:10], "calls": {}}
    for kind, label in TABLE_CALLS.items():
        seen = spread([seconds * 1000 for own in calls for name, seconds in own if name == kind])
        result["calls"][kind] = {"client_ms": seen}
        if seen:
            print(f"  {label:34} {seen['n']:>4} {seen['median']:>6.0f} ms {seen['p95']:>6.0f} ms {seen['max']:>6.0f} ms")
    for failure in failures[:3]:
        print("  abgebrochen:", failure)
    return result


def spread(values):
    values = sorted(values)
    if not values:
        return None
    return {"n": len(values), "median": statistics.median(values), "p95": values[max(0, int(len(values) * 0.95) - 1)],
            "max": values[-1], "sum": sum(values)}


def diary(args, sid, calls):
    """The anonymize lines of one chat, oldest first, paired with the client's calls in order."""
    query = urllib.parse.urlencode({"session_id": sid, "kind": "anonymize", "limit": 1000})
    events = request(args, "/v1/events?" + query)[1]["events"][::-1]
    asked = [(kind, seconds) for kind, seconds in calls if kind != "tokens"]
    return [(kind, seconds, event) for (kind, seconds), event in zip(asked, events)]


def run(args, profile, users, run_id):
    sids = [f"bench-{run_id}-{profile}-{users}-{i}" for i in range(users)]
    calls, failures, sizes = [[] for _ in sids], [], {}
    scripts = [script(args, profile, sids[i].removeprefix("bench-"), i) for i in range(users)]
    if args.prepare:
        prepare(args, scripts)
    barrier = threading.Barrier(users)
    threads = [threading.Thread(target=user, args=(args, profile, sids[i], i, scripts[i], calls[i], failures, barrier, sizes))
               for i in range(users)]
    started = time.perf_counter()
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    total = time.perf_counter() - started

    client = {kind: [] for kind in CALLS}
    server = {kind: {name: [] for name in ("engine_ms", *PARTS, "outside_ms")} for kind in CALLS if kind != "tokens"}
    counts = {kind: {"new_values": 0, "detected_texts": 0, "masked_texts": 0} for kind in server}
    for sid, own in zip(sids, calls):
        for kind, seconds in own:
            client[kind].append(seconds * 1000)
        for kind, seconds, event in diary(args, sid, own):
            data, engine = event["data"], event["duration_ms"] or 0.0
            server[kind]["engine_ms"].append(engine)
            server[kind]["outside_ms"].append(max(0.0, seconds * 1000 - engine))
            for name in PARTS:
                server[kind][name].append(data.get(name, 0.0))
            counts[kind]["new_values"] += data.get("new_count", 0)
            counts[kind]["detected_texts"] += data.get("detected_texts", 0)
            counts[kind]["masked_texts"] += data.get("masked_texts", 0)

    size = " + ".join(f"{sizes[kind] // 1000} KB" for kind in ("tool", "web") if kind in sizes)
    print(f"\nProfil {profile}: {users} Nutzer, {args.turns} Züge, Werkzeugergebnis {size} KB – gesamt {total:.1f} s, "
          f"{len(failures)} von {users} Chats abgebrochen")
    print(f"  {'Aufruf':24} {'n':>4} {'Median':>9} {'95 %':>9} {'längster':>9}   Ziel (Median / 95 %)")
    result = {"profile": profile, "users": users, "turns": args.turns, "lines": args.lines, "sizes": sizes, "total_s": round(total, 1),
              "failed_chats": len(failures), "failures": failures[:10], "calls": {}}
    for kind, label in CALLS.items():
        seen = spread(client[kind])
        result["calls"][kind] = {"client_ms": seen, "counts": counts.get(kind)}
        if seen is None and kind == "web" and profile != "docs":
            continue
        if seen is None:
            print(f"  {label:24} {0:>4}  (kein Aufruf kam zurück)")
            continue
        goal = TARGETS.get(kind) if profile != "docs" or kind != "tool" else None   # targets are set for 20 KB
        if goal is None:
            print(f"  {label:24} {seen['n']:>4} {seen['median']:>6.0f} ms {seen['p95']:>6.0f} ms {seen['max']:>6.0f} ms   kein Zielwert")
            continue
        verdict = ""
        if users > 1 and not failures:
            verdict = "erreicht" if seen["median"] < goal[0] and seen["p95"] < goal[1] else "verfehlt"
        print(f"  {label:24} {seen['n']:>4} {seen['median']:>6.0f} ms {seen['p95']:>6.0f} ms {seen['max']:>6.0f} ms   "
              f"< {goal[0]} / < {goal[1]} ms  {verdict}")
    print(f"\n  Aus dem Protokoll des Dienstes (Median / 95 % / Summe in ms; „außerhalb“ = Zeit beim Client minus Zeit im Dienst):")
    print(f"  {'Aufruf':24} {'im Dienst':>20} {'Warten auf Sperre':>24} {'Erkennung':>22} {'Decken':>20} {'außerhalb':>20}")
    for kind, parts in server.items():
        if not parts["engine_ms"]:
            continue
        cells = []
        for name in ("engine_ms", *PARTS, "outside_ms"):
            s = spread(parts[name])
            result["calls"][kind][name] = s
            cells.append("–" if s is None else f"{s['median']:.0f} / {s['p95']:.0f} / {s['sum']:.0f}")
        print(f"  {CALLS[kind]:24} {cells[0]:>20} {cells[1]:>24} {cells[2]:>22} {cells[3]:>20} {cells[4]:>20}")
    for kind, c in counts.items():
        if not server[kind]["engine_ms"]:
            continue
        print(f"  {CALLS[kind]:24} neue Werte {c['new_values']}, neu erkannte Texte {c['detected_texts']}, neu gedeckte Texte {c['masked_texts']}")
    for failure in failures[:3]:
        print("  abgebrochen:", failure)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("url")
    parser.add_argument("token")
    parser.add_argument("users", type=int)
    parser.add_argument("lines", type=int, nargs="?", default=120, help="lines of a tool result, about 170 characters each")
    parser.add_argument("--profile", choices=("values", "prose", "docs", "table", "all"), default="values",
                        help="all: values and prose")
    parser.add_argument("--doc-kb", type=int, default=200, help="profile docs: size of the document read in a turn")
    parser.add_argument("--web-kb", type=int, default=40, help="profile docs: size of the web result of a turn")
    parser.add_argument("--rows", type=int, default=5000, help="profile table: rows of the customer list")
    parser.add_argument("--turns", type=int, default=3)
    parser.add_argument("--think", type=float, default=0, help="seconds between two requests of a chat, on average (the model's answer)")
    parser.add_argument("--prepare", action="store_true",
                        help="send the documents ahead (POST /v1/prepare) and wait; the chats then get them as `read` gives them")
    parser.add_argument("--timeout", type=float, default=300)
    parser.add_argument("--no-single", action="store_true", help="skip the run with one user")
    parser.add_argument("--json", help="write the numbers to this file")
    args = parser.parse_args()
    args.url = args.url.rstrip("/")
    run_id = f"{int(time.time()):x}"   # a second run against the same instance must not find its chats cached
    results = []
    for profile in (("values", "prose") if args.profile == "all" else (args.profile,)):
        for users in ([] if args.no_single else [1]) + [args.users]:
            results.append(table_run(args, users, run_id) if profile == "table" else run(args, profile, users, run_id))
    if args.json:
        with open(args.json, "w") as handle:
            json.dump({"stats": request(args, "/v1/stats")[1], "runs": results}, handle, indent=1, ensure_ascii=False)


if __name__ == "__main__":
    main()
