#!/usr/bin/env python3
"""Tiefenrecherche and Expertengremium: what a run costs about, and its result as a view.

    … tiefe.py kosten recherche [--teile <Rechercheure>] [--modell <id>] [--zeichen <n>]
    … tiefe.py kosten gremium [--modell <id>] [--zeichen <n>] [--experten a,b,c]
    … tiefe.py ansicht recherche|gremium <ergebnis.json | -> [teil-1.json teil-2.json …]

kosten: the options for the cost card – rough figures from the model prices in opencode.json (the
manifest writes them, US dollars per million tokens). »höchstens« is the budget: the plugin stops a
helper's tools once its session reaches it. The plugin adds --modell (the chat's model) itself.
ansicht: a brain-ansicht block (Markdown code block) from a small result, ready for the chat.
Standard library only.
"""

import argparse
import json
import math
import os
import sys
from pathlib import Path

USD_PER_EUR = 1.17          # the router's default rate (key_budget.py), as belege.py
EXPERTS = ["rhapsody-4.1", "epos-5.3", "saga-3.5"]   # the plugin's default (option »gremium«)

# Rough shape of a run: steps, mean context per step (tokens), output in all, share of fresh input
# (the rest is read from the cache), minutes.
RUNS = {
    "kompakt": {"steps": 25, "context": 40000, "output": 20000, "fresh": 0.15, "minutes": 3, "sources": 10},
    "ausfuehrlich": {"steps": 70, "context": 70000, "output": 50000, "fresh": 0.15, "minutes": 10, "sources": 30},
}
EXPERT_RUN = {"steps": 3, "output": 4000}
SYNTHESIS_OUT = 6000
CAP_FACTOR = 1.6
CAP_MIN_EUR = 0.05


def config_models(config=None):
    folders = [Path(config)] if config else []
    if os.environ.get("OPENCODE_CONFIG_DIR"):
        folders.append(Path(os.environ["OPENCODE_CONFIG_DIR"]))
    if os.environ.get("XDG_CONFIG_HOME"):
        folders.append(Path(os.environ["XDG_CONFIG_HOME"]) / "opencode")
    if os.environ.get("APPDATA"):
        folders.append(Path(os.environ["APPDATA"]) / "opencode")
    folders.append(Path.home() / ".config" / "opencode")
    for folder in folders:
        try:
            data = json.loads((folder / "opencode.json").read_text(encoding="utf-8"))
            models = data["provider"]["llmrouter"]["models"]
            if isinstance(models, dict) and models:
                return models
        except (OSError, ValueError, KeyError, TypeError):
            continue
    return {}


def find_model(models, name):
    """The entry of a model named by key, router id or display name (with or without provider)."""
    want = str(name or "").strip().lower()
    if "/" in want:
        want = want.split("/", 1)[1]
    if not want:
        return None, None
    for key, m in models.items():
        names = {key.lower(), str(m.get("id", "")).lower(), str(m.get("name", "")).lower()}
        if want in names:
            return key, m
    return None, None


def prices(entry):
    cost = (entry or {}).get("cost") or {}
    try:
        inp = float(cost.get("input", 0))
        out = float(cost.get("output", 0))
        cache = float(cost.get("cache_read", inp * 0.1))
    except (TypeError, ValueError):
        return None
    return {"input": inp, "output": out, "cache": cache}


def dearest(models):
    best = None
    for key, m in models.items():
        p = prices(m)
        if p and (best is None or p["output"] > best[1]["output"]):
            best = (key, p)
    return best or (None, {"input": 3.0, "output": 15.0, "cache": 0.3})


def run_usd(p, steps, context, output, fresh):
    tokens_in = steps * context
    return (tokens_in * fresh * p["input"] + tokens_in * (1 - fresh) * p["cache"] + output * p["output"]) / 1e6


def eur(usd):
    return usd / USD_PER_EUR


def cap(e):
    return max(CAP_MIN_EUR, math.ceil(e * CAP_FACTOR * 20) / 20)   # up to the next 5 cent


def money(e):
    return f"{e:.2f} €".replace(".", ",")


def chat_model(models, name):
    key, entry = find_model(models, name)
    if entry and prices(entry):
        return key, entry, prices(entry)
    key, p = dearest(models)
    return key, models.get(key), p


def kosten(kind, modell, zeichen, experten, config=None, teile=1):
    models = config_models(config)
    key, entry, p = chat_model(models, modell)
    shown = (entry or {}).get("name") or "das Chatmodell"
    context = max(0, int(zeichen or 0)) // 4
    lines = []
    if kind == "recherche":
        lines.append(f"Modell: {shown}")
        for name, label in (("kompakt", "Kompakt"), ("ausfuehrlich", "Ausführlich")):
            r = RUNS[name]
            e = eur(run_usd(p, r["steps"], r["context"] + context, r["output"], r["fresh"]))
            # several helpers at once share the budget; together they are quicker, not cheaper
            n = max(1, min(6, int(teile or 1)))
            each = max(0.02, math.ceil(cap(e) / n * 100) / 100)
            minutes = max(1, round(r["minutes"] * (1 if n == 1 else 1.3 / n + 0.15)))
            lines.append(f"{label}: ~{r['sources']} Quellen · ~{minutes} Min. · etwa {money(e)} · höchstens {money(each * n)} "
                         f"→ Auftragszeile{' je Rechercheur' if n > 1 else ''} »Budget: {money(each)}«")
        return "\n".join(lines)
    chosen = [x.strip() for x in (experten or ",".join(EXPERTS)).split(",") if x.strip()]
    panel, total = [], 0.0
    for name in chosen:
        k, m = find_model(models, name)
        if not m or k == key:
            continue
        pe = prices(m) or p
        usd = run_usd(pe, EXPERT_RUN["steps"], 6000 + context, EXPERT_RUN["output"], 0.5)
        panel.append((k, m.get("name") or k, eur(usd)))
        total += eur(usd)
    if len(panel) < 2:
        return "Für ein Gremium fehlen freigegebene Modelle (mindestens zwei neben dem Chatmodell)."
    total += eur(run_usd(p, 2, 8000 + context + len(panel) * EXPERT_RUN["output"], SYNTHESIS_OUT, 0.5))
    each = max(CAP_MIN_EUR / 2, math.ceil(max(x[2] for x in panel) * CAP_FACTOR * 100) / 100)
    lines.append("Experten: " + ", ".join(f"{n} (Agent gremium-{k})" for k, n, _ in panel))
    lines.append(f"Zusammenfassung: {shown}")
    lines.append(f"Starten: etwa {money(total)} · höchstens {money(cap(total))} "
                 f"→ Auftragszeile je Experte »Budget: {money(each)}«")
    return "\n".join(lines)


# ---- views -------------------------------------------------------------------------------------

TONE = {"belegt": "ok", "teilweise": "warn", "offen": "bad", "ok": "ok", "warn": "warn", "bad": "bad"}


def txt(v, n=600):
    s = " ".join(str(v or "").split())
    return s if len(s) <= n else s[: n - 1] + "…"


def view_recherche(r):
    kern = [{"aussage": txt(k.get("aussage") if isinstance(k, dict) else k, 300),
             "sicherheit": txt((k.get("sicherheit") if isinstance(k, dict) else "") or "", 40)} for k in r.get("kurzfassung", [])][:6]
    teil = [{"nr": i + 1, "frage": txt(t.get("frage"), 200), "befund": txt(t.get("befund"), 600),
             "stand": TONE.get(str(t.get("sicherheit", "")).lower(), "warn")} for i, t in enumerate(r.get("teilfragen", []))][:8]
    quellen = [{"titel": txt(q.get("titel"), 160), "art": txt(q.get("art"), 30), "datum": txt(q.get("datum"), 20),
                "wofür": txt(q.get("wofuer"), 160)} for q in r.get("quellen", [])][:60]
    offen = [{"punkt": txt(o, 300)} for o in r.get("offen", [])][:10]
    data = {
        "kern": {"columns": {"aussage": "text", "sicherheit": "text"}, "rows": kern},
        "teil": {"columns": {"nr": "number", "frage": "text", "befund": "text", "stand": "tone"}, "rows": teil},
        "quellen": {"columns": {"titel": "text", "art": "text", "datum": "text", "wofür": "text"}, "rows": quellen},
    }
    layout = [{"type": "row", "children": [
        {"type": "kpi", "label": "Teilfragen", "value": "count(teil)"},
        {"type": "kpi", "label": "Belegt", "value": "count(teil, stand = 'ok')", "tone": "ok"},
        {"type": "kpi", "label": "Offen", "value": "count(teil, stand != 'ok')", "tone": "warn"},
        {"type": "kpi", "label": "Quellen", "value": "count(quellen)"}]}]
    if r.get("frage"):
        layout.append({"type": "text", "text": "**Frage:** " + txt(r["frage"], 400)})
    layout.append({"type": "section", "title": "Kurzfassung", "children": [{"type": "list", "data": "kern", "text": "aussage", "detail": "sicherheit"}]})
    layout.append({"type": "section", "title": "Teilfragen", "children": [{"type": "table", "data": "teil", "columns": ["nr", "frage", "befund", "stand"], "sort": "nr"}]})
    if offen:
        data["offen"] = {"columns": {"punkt": "text"}, "rows": offen}
        layout.append({"type": "section", "title": "Offen und widersprüchlich", "children": [{"type": "list", "data": "offen", "text": "punkt"}]})
    layout.append({"type": "section", "title": "Quellen", "children": [{"type": "table", "data": "quellen", "columns": ["titel", "art", "datum", "wofür"]}]})
    if r.get("kosten"):
        layout.append({"type": "text", "text": "Kosten: " + txt(r["kosten"], 80) + (" · Dauer: " + txt(r["dauer"], 40) if r.get("dauer") else "")})
    return {"board": 1, "title": txt(r.get("titel") or "Tiefenrecherche", 120), "data": data, "layout": layout}


def view_gremium(r):
    meinungen = [m for m in r.get("meinungen", []) if isinstance(m, dict)][:5]
    experts = [txt(m.get("modell"), 40) or f"Experte {i + 1}" for i, m in enumerate(meinungen)]
    cols = {"punkt": "text"}
    keys = []
    for i, name in enumerate(experts):
        k = f"e{i + 1}"
        keys.append(k)
        cols[k] = "text"
    cols["einig"] = "tone"
    rows = []
    for p in r.get("positionen", [])[:12]:
        h = p.get("haltungen") or {}
        row = {"punkt": txt(p.get("punkt"), 200)}
        vals = []
        for k, name in zip(keys, experts):
            v = txt(h.get(name, "–"), 60)
            row[k] = v
            vals.append(v.lower())
        row["einig"] = "ok" if len(set(vals)) <= 1 else "warn"
        rows.append(row)
    einig = [{"punkt": txt(x, 300)} for x in r.get("einig", [])][:8]
    strittig = [{"punkt": txt(x, 300)} for x in r.get("strittig", [])][:8]
    data = {"einig": {"columns": {"punkt": "text"}, "rows": einig},
            "strittig": {"columns": {"punkt": "text"}, "rows": strittig}}
    layout = []
    if r.get("frage"):
        layout.append({"type": "text", "text": "**Frage:** " + txt(r["frage"], 400)})
    layout.append({"type": "section", "title": "Empfehlung", "children": [{"type": "text", "text": txt(r.get("empfehlung"), 1500) or "–"}]})
    layout.append({"type": "row", "children": [
        {"type": "section", "title": "Einig", "children": [{"type": "list", "data": "einig", "text": "punkt"}]},
        {"type": "section", "title": "Strittig", "children": [{"type": "list", "data": "strittig", "text": "punkt"}]}]})
    if rows:
        data["positionen"] = {"columns": cols, "rows": rows}
        layout.append({"type": "section", "title": "Positionen: " + ", ".join(f"{k[1:]} = {n}" for k, n in zip(keys, experts)),
                       "children": [{"type": "table", "data": "positionen", "columns": ["punkt", *keys, "einig"]}]})
    if meinungen:
        layout.append({"type": "section", "title": "Einzelmeinungen", "children": [{"type": "tabs", "tabs": [
            {"label": name, "children": [{"type": "text", "text": txt(m.get("text"), 3000) or "–"}]} for name, m in zip(experts, meinungen)]}]})
    foot = " · ".join(x for x in (("Kosten: " + txt(r["kosten"], 80)) if r.get("kosten") else "",
                                    ("Dauer: " + txt(r["dauer"], 40)) if r.get("dauer") else "") if x)
    if foot:
        layout.append({"type": "text", "text": foot})
    return {"board": 1, "title": txt(r.get("titel") or "Expertengremium", 120), "data": data, "layout": layout}


def read_result(file):
    """A result as a helper wrote it: JSON, perhaps inside a code block or with words around it."""
    raw = sys.stdin.read() if file == "-" else Path(file).read_text(encoding="utf-8-sig")
    for text in (raw, raw[raw.find("{"):raw.rfind("}") + 1]):
        try:
            r = json.loads(text)
            break
        except ValueError:
            r = None
    if not isinstance(r, dict):
        raise ValueError(f"{file}: kein JSON-Objekt")
    return r


PART_FIELDS = {"teilfragen", "quellen", "offen", "titel", "frage", "kurzfassung", "kosten", "dauer"}
PART_FORM = ('{"teilfragen": [{"frage", "befund", "sicherheit"}], "quellen": [{"titel", "art", "datum", "wofuer", "link"}], '
             '"offen": ["…"]}')


def part_problem(p):
    """What of a helper's file would fall away unseen (»befunde« instead of »teilfragen«, win-test Beta 305), else ""."""
    wrong = [k for k in ("teilfragen", "quellen", "offen") if p.get(k) and not isinstance(p[k], list)]
    wrong += [k for k in ("teilfragen", "quellen") if isinstance(p.get(k), list) and any(not isinstance(x, dict) for x in p[k])]
    other = [str(k) for k, v in p.items() if k not in PART_FIELDS and v and isinstance(v, (list, dict))]
    if not wrong and any(not t.get("befund") for t in p.get("teilfragen") or []):
        return "Teilfragen ohne »befund«"
    empty = not p.get("teilfragen") and (other or not (p.get("quellen") or p.get("offen")))
    if wrong:
        return "falsch aufgebaut: " + ", ".join(dict.fromkeys(wrong))
    if empty:
        return "keine »teilfragen«" + (", stattdessen: " + ", ".join(other[:6]) if other else "")
    return ""


def merged(r, parts):
    """The helpers' findings, sources and open points into the result, in the order given; every source once."""
    r.setdefault("teilfragen", [])
    r.setdefault("quellen", [])
    r.setdefault("offen", [])
    problems = []
    seen = {(str(q.get("titel")).lower(), str(q.get("link") or "")) for q in r["quellen"] if isinstance(q, dict)}
    for name in parts:
        try:
            p = read_result(name)
        except (OSError, ValueError) as e:
            r["offen"].append(f"Ein Teil der Recherche fehlt ({Path(name).name}).")
            print(f"note: {e}", file=sys.stderr)
            continue
        problem = part_problem(p)
        if problem:
            problems.append(f"{name}: {problem}")
            continue
        # a second call finds the parts already in the result
        r["teilfragen"] += [t for t in p.get("teilfragen") or [] if t not in r["teilfragen"]]
        r["offen"] += [o for o in p.get("offen") or [] if o and o not in r["offen"]]
        for q in p.get("quellen") or []:
            key = (str(q.get("titel")).lower(), str(q.get("link") or "")) if isinstance(q, dict) else None
            if key and key not in seen:
                seen.add(key)
                r["quellen"].append(q)
    if problems:
        raise ValueError("; ".join(problems) + ". Diese Inhalte würden in der Ansicht fehlen. Die Datei mit denselben Inhalten "
                         "in dieser Form schreiben und noch einmal aufrufen: " + PART_FORM)
    return r


def ansicht(kind, source, parts=()):
    r = read_result(source)
    if parts:
        r = merged(r, parts)
        if source != "-":
            Path(source).write_text(json.dumps(r, ensure_ascii=False, indent=1), encoding="utf-8")
    board = view_recherche(r) if kind == "recherche" else view_gremium(r)
    return "```brain-ansicht\n" + json.dumps(board, ensure_ascii=False) + "\n```"


def main(argv=None):
    # Windows consoles default to cp1252: »→« and »€« would end the program (win-test Beta 281)
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except Exception:
            pass
    ap = argparse.ArgumentParser(prog="tiefe.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    pk = sub.add_parser("kosten")
    pk.add_argument("art", choices=["recherche", "gremium"])
    pk.add_argument("--modell", default="")
    pk.add_argument("--zeichen", type=int, default=0, help="Länge des Chats bisher (Zeichen)")
    pk.add_argument("--experten", default="")
    pk.add_argument("--teile", type=int, default=1, help="wie viele Rechercheure gleichzeitig")
    pk.add_argument("--config", default=None)
    pa = sub.add_parser("ansicht")
    pa.add_argument("art", choices=["recherche", "gremium"])
    pa.add_argument("quelle")
    pa.add_argument("teile", nargs="*", help="die Dateien der Rechercheure")
    a = ap.parse_args(argv)
    try:
        if a.cmd == "kosten":
            print(kosten(a.art, a.modell, a.zeichen, a.experten, a.config, a.teile))
        else:
            print(ansicht(a.art, a.quelle, a.teile))
    except (OSError, ValueError) as e:
        print(f"Fehler: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
