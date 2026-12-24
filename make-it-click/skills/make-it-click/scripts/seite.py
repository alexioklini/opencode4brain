"""Build one self-contained, interactive HTML page from a short JSON file: sliders that calculate, a chart that
follows them, cases to click, steps, a quiz, layers to open. Layout, colours, dark mode and phones are done here.

Usage: seite.py <file.json> [--out <folder or file.html>]
       seite.py --beispiel                                   prints an example to copy

Prints "ok: <path>" and the results for the values the page opens with. An error is one line, exit code 1.
Only the standard library.
"""

import argparse
import html
import json
import math
import re
import sys
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding="utf-8", errors="backslashreplace")

EXAMPLE = {
    "titel": "Was kostet ein Kredit wirklich?",
    "antwort": "Eine längere Laufzeit senkt die Rate, erhöht aber die Zinsen, die Sie insgesamt zahlen.",
    "regler": [
        {"id": "betrag", "label": "Kreditbetrag", "min": 50000, "max": 500000, "schritt": 10000, "wert": 200000, "format": "eur0"},
        {"id": "zins", "label": "Zinssatz pro Jahr", "min": 1, "max": 8, "schritt": 0.1, "wert": 4, "format": "prozent"},
        {"id": "jahre", "label": "Laufzeit", "min": 5, "max": 35, "schritt": 1, "wert": 20, "format": "jahre"}],
    "ergebnisse": [
        {"id": "rate", "label": "Rate pro Monat", "formel": "pmt(zins, jahre*12, betrag)", "format": "eur"},
        {"id": "gesamt", "label": "Zinsen insgesamt", "formel": "rate*jahre*12 - betrag", "format": "eur0", "hinweis": "über die ganze Laufzeit"}],
    "diagramme": [{"titel": "Rate und Laufzeit", "x": "jahre", "reihen": ["rate"]}, {"titel": "Zinsen insgesamt und Laufzeit", "x": "jahre", "reihen": ["gesamt"]}],
    "faelle": [{"titel": "Kurz", "werte": {"jahre": 10}, "text": "Hohe Rate, wenig Zinsen."}, {"titel": "Lang", "werte": {"jahre": 30}, "text": "Niedrige Rate, viele Zinsen."}],
    "abschnitte": [
        {"titel": "Warum ist das so?", "text": "Zinsen zahlen Sie auf den Betrag, der noch offen ist. Bei langer Laufzeit bleibt länger viel offen.", "offen": True},
        {"titel": "So gehen Sie im Gespräch vor", "schritte": [["Rate klären", "Was kann der Kunde im Monat zahlen?"], ["Laufzeit wählen", "Die kürzeste Laufzeit, die zur Rate passt."]]},
        {"titel": "Begriffe", "tabelle": [["Begriff", "Bedeutung"], ["Annuität", "Gleich hohe Rate aus Zinsen und Tilgung"]]}],
    "quiz": [{"frage": "Was passiert, wenn die Laufzeit steigt?", "antworten": ["Die Rate sinkt", "Die Rate steigt"], "richtig": 0, "erklaerung": "Der Betrag verteilt sich auf mehr Monate."}],
    "merken": ["Kürzer ist insgesamt günstiger.", "Die Rate muss zum Haushalt passen."],
    "quelle": "Eigene Rechnung, gleich hohe Monatsraten."}

KEYS = {"seite": ("titel", "antwort", "dachzeile", "regler", "ergebnisse", "diagramm", "diagramme", "faelle", "abschnitte", "quiz", "merken", "quelle", "datei"),
        "regler": ("id", "label", "min", "max", "schritt", "wert", "format", "hinweis", "optionen"), "ergebnis": ("id", "label", "formel", "format", "hinweis"),
        "diagramm": ("titel", "x", "von", "bis", "reihen", "art", "text"), "fall": ("titel", "werte", "text"), "abschnitt": ("titel", "text", "schritte", "tabelle", "bild", "offen"),
        "quiz": ("frage", "antworten", "richtig", "erklaerung")}
FORMATS = {"eur": "€ mit Cent", "eur0": "€ ohne Cent", "prozent": "12,5 %", "zahl": "ganze Zahl", "zahl1": "eine Nachkommastelle", "zahl2": "zwei Nachkommastellen", "jahre": "Jahre", "monate": "Monate"}


class Problem(Exception):
    pass


# ---------- formulas: checked and worked out here, written as JavaScript for the page ----------

def pmt(rate, n, amount):
    """Monthly instalment: rate in percent per year, n months."""
    q = rate / 1200
    return amount / n if q == 0 else amount * q / (1 - (1 + q) ** -n)


def restschuld(rate, n, amount, after):
    q, r = rate / 1200, pmt(rate, n, amount)
    after = min(after, n)
    return amount - r * after if q == 0 else amount * (1 + q) ** after - r * ((1 + q) ** after - 1) / q


FUNCS = {"pmt": (pmt, 3, "pmt"), "restschuld": (restschuld, 4, "restschuld"), "round": (lambda x, d=0: math.floor(x * 10 ** d + 0.5) / 10 ** d, (1, 2), "runde"), "abs": (abs, 1, "Math.abs"), "min": (min, (2, 9), "Math.min"),
         "max": (max, (2, 9), "Math.max"), "sqrt": (math.sqrt, 1, "Math.sqrt"), "ln": (math.log, 1, "Math.log"), "exp": (math.exp, 1, "Math.exp"), "floor": (math.floor, 1, "Math.floor"), "ceil": (math.ceil, 1, "Math.ceil"), "if": (lambda c, a, b: a if c else b, 3, None)}
TOKEN = re.compile(r"\s*(?:(?P<num>\d+(?:\.\d+)?)|(?P<id>[^\W\d]\w*)|(?P<op><=|>=|<>|[-+*/^(),<>=]))")
LEVELS = [("=", "<>", "<", ">", "<=", ">="), ("+", "-"), ("*", "/")]


def parse(text, names):
    toks, at, src = [], 0, str(text).strip().lstrip("=")
    while at < len(src.rstrip()):
        m = TOKEN.match(src, at)
        if not m:
            raise Problem(f'in der Formel "{src}" ist "{src[at:at + 10]}" nicht lesbar')
        toks.append((m.lastgroup, m[m.lastgroup]))
        at = m.end()
    pos = 0

    def peek():
        return toks[pos][1] if pos < len(toks) else None

    def take(want=None):
        nonlocal pos
        if pos >= len(toks) or (want and toks[pos][1] != want):
            raise Problem(f'in der Formel "{src}" fehlt "{want or "etwas"}"')
        pos += 1
        return toks[pos - 1]

    def level(k):
        if k == len(LEVELS):
            return unary()
        left = level(k + 1)
        while peek() in LEVELS[k] and toks[pos][0] == "op":
            op = take()[1]
            left = ("bin", op, left, level(k + 1))
        return left

    def unary():
        if peek() == "-":
            take()
            return ("neg", unary())
        base = atom()
        if peek() == "^":
            take()
            return ("bin", "^", base, unary())
        return base

    def atom():
        kind, v = take()
        if kind == "num":
            return ("num", float(v))
        if kind == "id":
            if peek() == "(":
                f = {"rmz": "pmt", "rate": "pmt", "pow": "pow", "wenn": "if", "runden": "round"}.get(v.lower(), v.lower())
                take("(")
                args = [] if peek() == ")" else [level(0)]
                while peek() == ",":
                    take()
                    args.append(level(0))
                take(")")
                if f == "pow" and len(args) == 2:
                    return ("bin", "^", *args)
                if f not in FUNCS:
                    raise Problem(f'die Funktion {v} gibt es nicht: {", ".join(FUNCS)}')
                n = FUNCS[f][1]
                if not (n[0] <= len(args) <= n[1] if isinstance(n, tuple) else len(args) == n):
                    raise Problem(f'{v} in "{src}" braucht {n if isinstance(n, int) else f"{n[0]} bis {n[1]}"} Angaben')
                return ("fn", f, args)
            if v not in names:
                raise Problem(f'"{v}" in der Formel "{src}" ist kein Regler und kein Ergebnis davor: {", ".join(names) or "keine"}')
            return ("name", v)
        if v == "(":
            e = level(0)
            take(")")
            return e
        raise Problem(f'die Formel "{src}" ist bei "{v}" nicht lesbar')

    e = level(0)
    if pos < len(toks):
        raise Problem(f'die Formel "{src}" ist ab "{toks[pos][1]}" nicht lesbar')
    return e


def value(e, v):
    k = e[0]
    if k == "num":
        return e[1]
    if k == "name":
        return v[e[1]]
    if k == "neg":
        return -value(e[1], v)
    if k == "fn":
        if e[1] == "if":
            return value(e[2][1] if value(e[2][0], v) else e[2][2], v)
        return FUNCS[e[1]][0](*(value(a, v) for a in e[2]))
    a, b = value(e[2], v), value(e[3], v)
    return {"+": lambda: a + b, "-": lambda: a - b, "*": lambda: a * b, "/": lambda: a / b, "^": lambda: a ** b, "=": lambda: a == b, "<>": lambda: a != b, "<": lambda: a < b, ">": lambda: a > b, "<=": lambda: a <= b, ">=": lambda: a >= b}[e[1]]()


def js(e):
    k = e[0]
    if k == "num":
        return repr(e[1])
    if k == "name":
        return f"v[{json.dumps(e[1])}]"
    if k == "neg":
        return f"(-{js(e[1])})"
    if k == "fn":
        a = [js(x) for x in e[2]]
        return f"({a[0]}?{a[1]}:{a[2]})" if e[1] == "if" else f"{FUNCS[e[1]][2]}({','.join(a)})"
    return f"Math.pow({js(e[2])},{js(e[3])})" if e[1] == "^" else f"({js(e[2])}{ {'=': '===', '<>': '!=='}.get(e[1], e[1])}{js(e[3])})"


def show(x, fmt):
    digits = {"eur": 2, "zahl2": 2, "zahl1": 1, "prozent": 0 if x == int(x) else 1 if abs(x * 10 - round(x * 10)) < 1e-9 else 2}.get(fmt, 0)
    t = f"{x:,.{digits}f}".replace(",", " ").replace(".", ",").replace(" ", ".")
    return t + {"eur": " €", "eur0": " €", "prozent": " %", "jahre": " Jahre", "monate": " Monate"}.get(fmt, "")


# ---------- the page ----------

def md(text):
    """Paragraphs, lists, **bold**, *italic*."""
    out, items = [], []

    def flush():
        if items:
            out.append("<ul>" + "".join(f"<li>{x}</li>" for x in items) + "</ul>")
            items.clear()

    inline = lambda t: re.sub(r"\*(.+?)\*", r"<em>\1</em>", re.sub(r"\*\*(.+?)\*\*", r"<strong>\1</strong>", html.escape(t, quote=False)))
    for line in str(text).replace("\r", "").split("\n"):
        m = re.match(r"\s*[-*]\s+(.*)", line)
        if m:
            items.append(inline(m[1]))
        else:
            flush()
            if line.strip():
                out.append(f"<p>{inline(line.strip())}</p>")
    flush()
    return "".join(out)


def check(what, d, keys):
    if not isinstance(d, dict):
        raise Problem(f"{what}: ein Objekt mit {', '.join(keys)} erwartet")
    for k in d:
        if k not in keys:
            raise Problem(f'{what}: "{k}" gibt es nicht, nur {", ".join(keys)}')


def number(what, x):
    if isinstance(x, bool) or not isinstance(x, (int, float)):
        raise Problem(f"{what} muss eine Zahl sein")
    return x


def build(d, folder):
    check("Seite", d, KEYS["seite"])
    if not d.get("titel"):
        raise Problem("titel fehlt")
    names, ctl, res = {}, [], []
    for r in d.get("regler") or []:
        check("regler", r, KEYS["regler"])
        i = str(r.get("id") or "")
        if not re.fullmatch(r"[^\W\d]\w*", i) or i in names:
            raise Problem(f'regler: die id "{i}" fehlt, kommt doppelt vor oder hat Leerzeichen')
        lo, hi = number(f"{i}: min", r.get("min")), number(f"{i}: max", r.get("max"))
        w = number(f"{i}: wert", r.get("wert", lo))
        if not lo < hi or not lo <= w <= hi:
            raise Problem(f"{i}: min < max und der wert dazwischen, jetzt {lo}, {w}, {hi}")
        ctl.append({"id": i, "label": str(r.get("label") or i), "min": lo, "max": hi, "step": number(f"{i}: schritt", r.get("schritt") or (hi - lo) / 100), "value": w, "format": r.get("format") or "zahl", "hint": r.get("hinweis")})
        names[i] = w
    asts = {}
    for r in d.get("ergebnisse") or []:
        check("ergebnisse", r, KEYS["ergebnis"])
        i = str(r.get("id") or re.sub(r"\W+", "_", str(r.get("label") or "")).strip("_").lower())
        if not i or i in names:
            raise Problem(f'ergebnisse: die id "{i}" fehlt oder kommt doppelt vor')
        ast = parse(r.get("formel"), names)
        try:
            names[i] = value(ast, names)
        except (ZeroDivisionError, ValueError, OverflowError):
            raise Problem(f'"{r.get("formel")}" lässt sich mit den Startwerten nicht rechnen') from None
        asts[i] = ast
        res.append({"id": i, "label": str(r.get("label") or i), "format": r.get("format") or "zahl", "hint": r.get("hinweis"), "js": js(ast)})
    for x in ctl + res:
        if x["format"] not in FORMATS:
            raise Problem(f'das Format "{x["format"]}" gibt es nicht: {", ".join(FORMATS)}')
    # at both ends of every slider the page must still calculate
    for c in ctl:
        for end in ("min", "max"):
            v = {x["id"]: x["value"] for x in ctl}
            v[c["id"]] = c[end]
            for i, ast in asts.items():
                try:
                    v[i] = float(value(ast, v))
                    if not math.isfinite(v[i]):
                        raise ValueError
                except (ZeroDivisionError, ValueError, OverflowError, TypeError):
                    raise Problem(f'"{i}" lässt sich nicht rechnen, wenn "{c["label"]}" auf {c[end]} steht: Bereich des Reglers oder Formel ändern') from None
    charts = []
    for g in ([d["diagramm"]] if d.get("diagramm") else []) + list(d.get("diagramme") or []):
        check("diagramme", g, KEYS["diagramm"])
        x = next((c for c in ctl if c["id"] == g.get("x")), None)
        if x is None:
            raise Problem(f'diagramme: x muss ein Regler sein ({", ".join(c["id"] for c in ctl)}), nicht "{g.get("x")}"')
        lines = g.get("reihen") or []
        lines = [lines] if isinstance(lines, str) else lines
        for one in lines:
            if one not in asts:
                raise Problem(f'diagramme: "{one}" ist kein Ergebnis ({", ".join(asts)})')
        if not 1 <= len(lines) <= 3 or len({next(r["format"] for r in res if r["id"] == one)[:3] for one in lines}) > 1:
            raise Problem("diagramme: ein bis drei Reihen mit demselben Format; Werte sehr verschiedener Größe in zwei Diagramme")
        charts.append({"title": str(g.get("titel") or ""), "x": x["id"], "from": g.get("von", x["min"]), "to": g.get("bis", x["max"]), "lines": lines, "text": g.get("text")})
    cases = []
    for c in d.get("faelle") or []:
        check("faelle", c, KEYS["fall"])
        for i, w in (c.get("werte") or {}).items():
            s = next((x for x in ctl if x["id"] == i), None)
            if s is None or not s["min"] <= number(f"Fall {c.get('titel')}: {i}", w) <= s["max"]:
                raise Problem(f'Fall "{c.get("titel")}": {i} = {w} liegt nicht im Bereich eines Reglers')
        cases.append({"title": str(c.get("titel") or ""), "values": c.get("werte") or {}, "text": str(c.get("text") or "")})
    e = lambda t: html.escape(str(t), quote=True)
    body = [f'<header>{f"<p class=k>{e(d["dachzeile"])}</p>" if d.get("dachzeile") else ""}<h1>{e(d["titel"])}</h1>{f"<p class=lead>{e(d["antwort"])}</p>" if d.get("antwort") else ""}</header>']
    if ctl or res:
        body.append('<section class="card sim" aria-label="Rechner"><div class=ctl id=ctl></div><div class=res id=res aria-live=polite></div></section>')
    if cases:
        body.append('<section><h2>Beispiele zum Anklicken</h2><div class=cases id=cases></div></section>')
    if charts:
        body.append(f'<section class="charts{" two" if len(charts) > 1 else ""}" id=charts></section>')
    for a in d.get("abschnitte") or []:
        check("abschnitte", a, KEYS["abschnitt"])
        inner = md(a.get("text") or "")
        if a.get("schritte"):
            inner += "<ol class=steps>" + "".join(f"<li><strong>{e(s[0] if isinstance(s, list) else s)}</strong>{f'<span>{e(s[1])}</span>' if isinstance(s, list) and len(s) > 1 else ''}</li>" for s in a["schritte"]) + "</ol>"
        if a.get("tabelle"):
            t = a["tabelle"]
            inner += "<div class=tw><table><thead><tr>" + "".join(f"<th>{e(c)}</th>" for c in t[0]) + "</tr></thead><tbody>" + "".join("<tr>" + "".join(f"<td>{e(c)}</td>" for c in r) + "</tr>" for r in t[1:]) + "</tbody></table></div>"
        if a.get("bild"):
            p = Path(str(a["bild"])).expanduser()
            p = p if p.is_absolute() else folder / p
            if p.suffix.lower() != ".svg" or not p.exists():
                raise Problem(f'bild: {a["bild"]} ist keine vorhandene .svg-Datei (Skill infografik zeichnet sie)')
            svg = re.sub(r"<\?xml.*?\?>|<!DOCTYPE[^>]*>|<script\b.*?</script\s*>|\son\w+\s*=\s*(\"[^\"]*\"|'[^']*')", "", p.read_text(encoding="utf-8"), flags=re.S | re.I)
            inner += f"<div class=pic>{svg}</div>"
        body.append(f'<details class=card{" open" if a.get("offen") else ""}><summary>{e(a.get("titel") or "Mehr")}</summary><div>{inner}</div></details>')
    quiz = []
    for q in d.get("quiz") or []:
        check("quiz", q, KEYS["quiz"])
        if not isinstance(q.get("antworten"), list) or not 0 <= number("quiz: richtig", q.get("richtig")) < len(q["antworten"]):
            raise Problem("quiz: antworten ist eine Liste, richtig die Nummer der richtigen ab 0")
        quiz.append({"q": str(q.get("frage") or ""), "a": [str(a) for a in q["antworten"]], "r": q["richtig"], "e": str(q.get("erklaerung") or "")})
    if quiz:
        body.append("<section><h2>Kurz geprüft</h2><div id=quiz></div></section>")
    if d.get("merken"):
        body.append('<section class="card keep"><h2>Das bleibt</h2><ul>' + "".join(f"<li>{e(m)}</li>" for m in d["merken"]) + "</ul></section>")
    if d.get("quelle"):
        body.append(f"<footer>{e(d['quelle'])}</footer>")
    data = json.dumps({"ctl": ctl, "res": [{k: r[k] for k in ("id", "label", "format", "hint")} for r in res], "charts": charts, "cases": cases, "quiz": quiz}, ensure_ascii=False).replace("<", "\\u003c")
    calc = "function(v){" + "".join(f"v[{json.dumps(r['id'])}]={r['js']};" for r in res) + "return v}"
    page = f'<!doctype html>\n<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{e(d["titel"])}</title><style>{CSS}</style></head>\n<body><main>{"".join(body)}</main>\n<script>var D={data},CALC={calc};{SCRIPT}</script></body></html>\n'
    return page, [(r["label"], show(names[r["id"]], r["format"])) for r in res]


CSS = """:root{--bg:#f6f8fa;--card:#fff;--text:#16303f;--muted:#5b7486;--line:#d8e2ea;--navy:#123a54;--teal:#0f8b8d;--soft:#e6f3f3;--c1:#0f8b8d;--c2:#d9822b;--c3:#5b6ee1;--ok:#1d7a4a;--bad:#b3372f}
@media(prefers-color-scheme:dark){:root{--bg:#0f1a22;--card:#172530;--text:#e6eef3;--muted:#9db3c1;--line:#2b3e4b;--navy:#cfe6f3;--teal:#3cc0bd;--soft:#17363a;--c1:#3cc0bd;--c2:#f0a358;--c3:#93a1ff;--ok:#5fcf95;--bad:#ff8d84}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font:17px/1.55 system-ui,"Segoe UI","Helvetica Neue",Arial,sans-serif}main{max-width:980px;margin:0 auto;padding:36px 20px 60px;display:grid;gap:22px}main>*{min-width:0}
h1{font-size:clamp(28px,5vw,42px);line-height:1.15;margin:0;color:var(--navy);text-wrap:balance}h2{font-size:20px;margin:0 0 12px;color:var(--navy)}.lead{font-size:20px;margin:12px 0 0;max-width:46em}.k{margin:0 0 8px;color:var(--teal);font-weight:600;font-size:14px}
.card{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:22px}.sim{display:grid;grid-template-columns:1.1fr 1fr;gap:28px}.f{margin-bottom:18px}.f:last-child{margin:0}.f label{display:flex;justify-content:space-between;gap:12px;font-weight:600}.f output{color:var(--teal);font-variant-numeric:tabular-nums;white-space:nowrap}.f small{color:var(--muted)}
input[type=range]{width:100%;height:28px;margin:4px 0 0;accent-color:var(--teal);cursor:pointer}.res{display:grid;gap:12px;align-content:start}.r{background:var(--soft);border-radius:12px;padding:12px 16px}.r b{display:block;font-size:26px;line-height:1.2;font-variant-numeric:tabular-nums;color:var(--navy);overflow-wrap:anywhere}.r small{color:var(--muted);display:block}
.cases{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px}.cases button{text-align:left;font:inherit;color:inherit;background:var(--card);border:1px solid var(--line);border-radius:14px;padding:14px 16px;cursor:pointer}.cases button:hover,.cases button[aria-pressed=true]{border-color:var(--teal);box-shadow:inset 0 0 0 1px var(--teal)}.cases b{display:block}.cases span{color:var(--muted);font-size:15px}
.charts{display:grid;gap:22px}.charts.two{grid-template-columns:1fr 1fr}.charts h2{font-size:17px;margin:0 0 6px}.charts p{margin:8px 0 0;color:var(--muted);font-size:15px}svg text{fill:var(--muted);font-size:13px}svg .now{fill:var(--text);font-weight:600}.pic svg{max-width:100%;height:auto}.leg{display:flex;flex-wrap:wrap;gap:14px;font-size:14px;color:var(--muted)}.leg i{display:inline-block;width:14px;height:3px;vertical-align:middle;margin-right:6px}
summary{cursor:pointer;font-weight:600;font-size:18px;color:var(--navy)}details>div{margin-top:12px}details p{margin:0 0 10px;max-width:70ch}.steps{list-style:none;counter-reset:s;margin:0;padding:0;display:grid;gap:12px}.steps li{counter-increment:s;display:grid;grid-template-columns:36px 1fr;column-gap:12px}.steps li:before{content:counter(s);grid-row:span 2;width:32px;height:32px;border-radius:50%;background:var(--teal);color:var(--card);display:grid;place-items:center;font-weight:700}.steps span{grid-column:2;color:var(--muted)}
.tw{overflow-x:auto}table{border-collapse:collapse;width:100%;font-size:16px}th,td{text-align:left;padding:9px 12px;border-bottom:1px solid var(--line);vertical-align:top}th{color:var(--muted);font-size:14px}
.q{margin-bottom:14px}.q p{margin:0 0 10px;font-weight:600}.q button{font:inherit;color:inherit;background:var(--card);border:1px solid var(--line);border-radius:10px;padding:9px 14px;margin:0 8px 8px 0;cursor:pointer}.q .good{border-color:var(--ok);color:var(--ok)}.q .wrong{border-color:var(--bad);color:var(--bad)}.q em{font-style:normal;display:block;color:var(--muted)}
.keep ul{margin:0;padding-left:20px;display:grid;gap:6px}footer{color:var(--muted);font-size:14px}:focus-visible{outline:3px solid var(--teal);outline-offset:2px}
@media(max-width:760px){.sim,.charts.two{grid-template-columns:1fr}main{padding:24px 16px 40px}.card{padding:18px}}"""

SCRIPT = r"""
(function(){
function pmt(r,n,a){var q=r/1200;return q===0?a/n:a*q/(1-Math.pow(1+q,-n))}
function restschuld(r,n,a,m){var q=r/1200,p=pmt(r,n,a);m=Math.min(m,n);return q===0?a-p*m:a*Math.pow(1+q,m)-p*(Math.pow(1+q,m)-1)/q}
function runde(x,d){var f=Math.pow(10,d||0);return Math.floor(x*f+.5)/f}
window.pmt=pmt;window.restschuld=restschuld;window.runde=runde;
var F={};function fmt(x,f){var d=f==='eur'||f==='zahl2'?[2,2]:f==='zahl1'?[1,1]:f==='prozent'?[0,2]:[0,0],k=f+d;if(!isFinite(x))return '–';F[k]=F[k]||new Intl.NumberFormat('de-DE',{minimumFractionDigits:d[0],maximumFractionDigits:d[1]});return F[k].format(x)+({eur:' €',eur0:' €',prozent:' %',jahre:' Jahre',monate:' Monate'}[f]||'')}
function el(t,c,x){var e=document.createElement(t);if(c)e.className=c;if(x!=null)e.textContent=x;return e}
var $=function(i){return document.getElementById(i)},V={},draws=[],col=['var(--c1)','var(--c2)','var(--c3)'];
D.ctl.forEach(function(c){V[c.id]=c.value;var f=el('div','f'),l=el('label','',c.label),o=el('output'),i=el('input');i.type='range';i.id='i-'+c.id;l.htmlFor=i.id;i.min=c.min;i.max=c.max;i.step=c.step;i.value=c.value;l.appendChild(o);f.appendChild(l);f.appendChild(i);if(c.hint)f.appendChild(el('small','',c.hint));$('ctl').appendChild(f);
 i.addEventListener('input',function(){V[c.id]=Number(i.value);press(null);all()});draws.push(function(){i.value=V[c.id];var t=fmt(V[c.id],c.format);o.textContent=t;i.setAttribute('aria-valuetext',t)})});
var R={};D.res.forEach(function(r){R[r.id]=r;var b=el('div','r'),x=el('b');b.appendChild(el('span','',r.label));b.appendChild(x);if(r.hint)b.appendChild(el('small','',r.hint));$('res').appendChild(b);draws.push(function(v){x.textContent=fmt(v[r.id],r.format)})});
var btns=[];function press(k){btns.forEach(function(b,i){b.setAttribute('aria-pressed',String(i===k))})}
D.cases.forEach(function(c,k){var b=el('button');b.type='button';b.setAttribute('aria-pressed','false');b.appendChild(el('b','',c.title));b.appendChild(el('span','',c.text));b.onclick=function(){Object.keys(c.values).forEach(function(i){V[i]=c.values[i]});press(k);all()};btns.push(b);$('cases').appendChild(b)});
function s(t,a,x){var e=document.createElementNS('http://www.w3.org/2000/svg',t);for(var k in a)e.setAttribute(k,a[k]);if(x!=null)e.textContent=x;return e}
function nice(m){var p=Math.pow(10,Math.floor(Math.log10(m||1))),q=m/p;return (q<=1?1:q<=2?2:q<=2.5?2.5:q<=5?5:10)*p}
function short(x,f){return f.indexOf('eur')===0&&Math.abs(x)>=1e6?fmt(x/1e6,'zahl1').replace(',0','')+' Mio. €':fmt(x,f==='eur'?'eur0':f)}
D.charts.forEach(function(g){var box=el('div','card'),W=460,H=270,L=78,B=34,T=26;box.appendChild(el('h2','',g.title));var svg=s('svg',{viewBox:'0 0 '+W+' '+H,role:'img','aria-label':g.title,width:'100%'});box.appendChild(svg);
 if(g.lines.length>1){var lg=el('div','leg');g.lines.forEach(function(n,k){var z=el('span'),i=el('i');i.style.background=col[k];z.appendChild(i);z.appendChild(document.createTextNode(R[n].label));lg.appendChild(z)});box.appendChild(lg)}
 if(g.text)box.appendChild(el('p','',g.text));$('charts').appendChild(box);var c=D.ctl.filter(function(q){return q.id===g.x})[0];
 draws.push(function(v){svg.textContent='';var N=60,pts=[],top=0,low=0;for(var i=0;i<=N;i++){var w={};for(var k in V)w[k]=V[k];w[g.x]=g.from+(g.to-g.from)*i/N;pts.push(CALC(w))}
  g.lines.forEach(function(n){pts.forEach(function(p){if(isFinite(p[n])){top=Math.max(top,p[n]);low=Math.min(low,p[n])}})});var st=nice((top-low)/4),hi=Math.ceil(top/st)*st||1,lo=Math.floor(low/st)*st;
  var X=function(x){return L+(W-L-14)*(x-g.from)/(g.to-g.from)},Y=function(y){return T+(H-T-B)*(1-(y-lo)/(hi-lo))};
  for(var y=lo;y<=hi+st/2;y+=st){svg.appendChild(s('line',{x1:L,x2:W-14,y1:Y(y),y2:Y(y),stroke:'var(--line)'}));svg.appendChild(s('text',{x:L-8,y:Y(y)+4,'text-anchor':'end'},short(y,R[g.lines[0]].format)))}
  [0,.5,1].forEach(function(q){var x=g.from+(g.to-g.from)*q;svg.appendChild(s('text',{x:X(x),y:H-10,'text-anchor':q===0?'start':q===1?'end':'middle'},fmt(Math.round(x*10)/10,c.format)))});
  g.lines.forEach(function(n,k){svg.appendChild(s('polyline',{points:pts.map(function(p){return X(p[g.x]).toFixed(1)+','+Y(p[n]).toFixed(1)}).join(' '),fill:'none',stroke:col[k],'stroke-width':3,'stroke-linejoin':'round'}))});
  if(v[g.x]>=g.from&&v[g.x]<=g.to){var cx=X(v[g.x]);svg.appendChild(s('line',{x1:cx,x2:cx,y1:T,y2:H-B,stroke:'var(--muted)','stroke-dasharray':'4 4'}));g.lines.forEach(function(n,k){var cy=Y(v[n]);svg.appendChild(s('circle',{cx:cx,cy:cy,r:6,fill:col[k],stroke:'var(--card)','stroke-width':2}));if(k===0)svg.appendChild(s('text',{x:Math.min(Math.max(cx,L+50),W-64),y:Math.max(cy-13,14),'text-anchor':'middle','class':'now'},fmt(v[n],R[n].format)))})}})});
D.quiz.forEach(function(q){var b=el('div','card q');b.appendChild(el('p','',q.q));var out=el('em');out.setAttribute('aria-live','polite');q.a.forEach(function(a,i){var k=el('button','',a);k.type='button';k.onclick=function(){k.className=i===q.r?'good':'wrong';out.textContent=(i===q.r?'Richtig. ':'Nicht ganz. ')+(i===q.r?q.e:'')};b.appendChild(k)});b.appendChild(out);$('quiz').appendChild(b)});
function all(){var v={};for(var k in V)v[k]=V[k];CALC(v);draws.forEach(function(f){f(v)})}all();
})();"""


def balanced(text):
    """The JSON with the brackets a model forgot or wrote too often: closed where the structure asks for it."""
    out, stack, quoted, skip, comma = [], [], False, False, None
    for c in text:
        if quoted:
            out.append(c)
            quoted, skip = (True, not skip and c == "\\") if skip or c != '"' else (False, False)
            continue
        if c == '"':
            quoted = True
        elif c in "[{":
            stack.append("]" if c == "[" else "}")
        elif c in "]}":
            if c not in stack:
                continue
            while stack[-1] != c:
                out.append(stack.pop())
            stack.pop()
        elif c == ",":
            comma = len(out)
        elif c == ":" and comma is not None:                           # a name inside a list: the list ended before it
            while "}" in stack and stack[-1] == "]":
                out.insert(comma, stack.pop())
                comma += 1
        out.append(c)
    return re.sub(r",(\s*[\]}])", r"\1", "".join(out) + "".join(reversed(stack)))


def main():
    p = argparse.ArgumentParser(description="Build an interactive HTML page from a short JSON file.")
    p.add_argument("file", nargs="?")
    p.add_argument("--out")
    p.add_argument("--beispiel", action="store_true")
    a = p.parse_args()
    if a.beispiel:
        print(json.dumps(EXAMPLE, ensure_ascii=False, indent=1))
        return
    try:
        if not a.file:
            raise Problem("die JSON-Datei fehlt (ein Beispiel: --beispiel)")
        src = Path(a.file).expanduser().resolve()
        try:
            raw = src.read_text(encoding="utf-8-sig")
            d = json.loads(raw)
        except OSError:
            raise Problem(f"{src} gibt es nicht") from None
        except ValueError as x:
            try:
                d = json.loads(balanced(raw))
            except ValueError:
                d = None
            if d is None:
                raise Problem(f"{src.name} ist kein gültiges JSON: {x}") from None
        page, results = build(d, src.parent)
        parts, base = src.parts, src.parent
        if ".opencode" in parts:                    # a chat's hidden helper folder: beside its other results
            base = Path(*parts[:parts.index(".opencode")])
            base = base / "Ergebnisse" if (base / "Ergebnisse").is_dir() else base
        out = Path(a.out).expanduser() if a.out else base
        if out.suffix.lower() not in (".html", ".htm"):
            out = out / (Path(str(d.get("datei") or src.stem)).stem + ".html")
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(page, encoding="utf-8")
        print(f"ok: {out.resolve()}")
        for label, text in results:
            print(f"{label} = {text}")
    except Problem as x:
        print("error: " + str(x), file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
