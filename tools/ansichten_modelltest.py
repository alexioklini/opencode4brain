#!/usr/bin/env python3
"""Modelltest für Ansichten (Plan 4.0): JSON gegen OpenUI Lang.

Nur Standardbibliothek. Spricht den LLM-Router über /v1/chat/completions an.
Rohdaten gehen in --out (Vorgabe: Scratch-Ordner), nicht ins Repo.

  python3 tools/ansichten_modelltest.py run   [--models ..] [--formats json,openui] [--reps 3] [--group format,gespuer]
  python3 tools/ansichten_modelltest.py report [--out DIR]
  python3 tools/ansichten_modelltest.py prompt json|openui     # Systemprompt ausgeben
  python3 tools/ansichten_modelltest.py check json|openui DATEI  # eine Antwort prüfen
"""
import argparse, json, os, re, sys, time, threading, urllib.request, urllib.error
from concurrent.futures import ThreadPoolExecutor

HERE = os.path.dirname(os.path.abspath(__file__))
TASKDIR = os.path.join(HERE, "ansichten_modelltest", "aufgaben")
CFG = os.path.expanduser("~/.config/opencode")

MODELS = {  # Name in opencode -> Router-Modell
    "rhapsody-4.1": "deepseek/deepseek-v4.1-flash",
    "elegy-5.3": "glm-5.3-flash",
    "epos-5.3": "glm-5.3",
    "saga-3.5": "mistral-medium-3.5",
    "ballad-4": "mistral-small-latest",
    "canto-4": "qwen3.6-35b-a3b:16gb",
    "sonnet-5.5": "claude-sonnet-5-5",  # nur Vergleich
}
LOCAL = {"canto-4"}

# ---------------------------------------------------------------- Bausteine
# (Name JSON, Name OpenUI, [(feld, art, pflicht)], Beschreibung)
# Arten: str, expr, num, int, bool, enum:a|b, dataset, colref, column, columns,
#        children, children:<typ>, strlist, newid, objlist:k1|k2, any, template
BLOCKS = [
    ("row", "Row", [("children", "children", 1)], "Bausteine nebeneinander"),
    ("grid", "Grid", [("children", "children", 1), ("cols", "int", 0)], "Raster mit cols Spalten"),
    ("section", "Section", [("title", "str", 1), ("children", "children", 1)], "Abschnitt mit Titel"),
    ("tabs", "Tabs", [("tabs", "children:tab", 1)], "Reiter"),
    ("tab", "Tab", [("label", "str", 1), ("children", "children", 1)], "ein Reiter (nur in tabs)"),
    ("kpi", "Kpi", [("label", "str", 1), ("value", "expr", 1), ("format", "enum:number|money|percent", 0),
                    ("tone", "enum:ok|warn|bad|neutral", 0), ("compare", "bool", 0)],
     "Kennzahl; compare=true zeigt die Änderung zum vorigen Lauf"),
    ("light", "Light", [("label", "str", 1), ("value", "expr", 1), ("tone", "enum:ok|warn|bad", 1)], "Ampel"),
    ("table", "Table", [("data", "dataset", 1), ("columns", "columns", 0), ("sort", "sortcol", 0),
                        ("total", "columns", 0), ("ask", "str", 0)],
     "Tabelle; sort = Spalte, mit - davor absteigend; total = Spalten mit Summenzeile; "
     "ask = Frage an dich beim Klick auf eine Zeile, {spalte} wird ersetzt; Spalten vom Typ tone erscheinen als Ampel"),
    ("list", "List", [("data", "dataset", 1), ("text", "column", 1), ("detail", "column", 0)], "Liste"),
    ("chart", "Chart", [("kind", "enum:bar|stacked|line|area|donut", 1), ("title", "str", 1), ("x", "colref", 1),
                        ("agg", "enum:sum|count|avg|min|max", 1), ("y", "column", 0), ("series", "column", 0)],
     "Diagramm; gruppiert nach x, rechnet agg über Spalte y (bei count ohne y), series teilt in Reihen"),
    ("text", "Text", [("text", "str", 1)], "Text mit einfachem Markdown"),
    ("filter", "Filter", [("id", "newid", 1), ("label", "str", 1), ("kind", "enum:choice|daterange|search", 1),
                          ("on", "colref", 1)], "Filter; wirkt auf alle Bausteine mit diesem Datensatz"),
    ("input", "Input", [("id", "newid", 1), ("label", "str", 1),
                        ("kind", "enum:text|number|money|percent|date|choice|check|slider", 1), ("value", "any", 0),
                        ("options", "strlist", 0), ("min", "num", 0), ("max", "num", 0), ("step", "num", 0),
                        ("hint", "str", 0)], "Eingabefeld; value = Vorbelegung, options bei choice"),
    ("edittable", "EditTable", [("id", "newid", 1), ("data", "dataset", 1), ("edit", "columns", 1),
                                ("flag", "column", 0), ("note", "column", 0)],
     "bearbeitbare Tabelle; edit = änderbare Spalten, flag = bool-Spalte für unsichere Zeilen, note = Hinweisspalte"),
    ("steps", "Steps", [("steps", "children:step", 1)], "Schrittfolge (einer nach dem anderen)"),
    ("step", "Step", [("title", "str", 1), ("children", "children", 1)], "ein Schritt (nur in steps)"),
    ("checklist", "Checklist", [("id", "newid", 1), ("items", "strlist", 1)],
     "Schrittliste zum Abwählen, alle zunächst angehakt"),
    ("buttons", "Buttons", [("buttons", "children:button", 1)], "Abschlussknöpfe"),
    ("button", "Button", [("label", "str", 1), ("action", "enum:send|cancel", 1)],
     "Knopf (nur in buttons); send schickt alle Eingaben als Nachricht an dich"),
    ("source", "Source", [("doc", "str", 1), ("page", "int", 1), ("quote", "str", 0)],
     "Fundstelle, öffnet das Dokument auf der Seite"),
    ("diff", "Diff", [("left", "str", 1), ("right", "str", 1), ("items", "objlist:topic|left|right|changed|page", 1)],
     "Gegenüberstellung; items: {topic, left, right, changed (bool), page}"),
    ("quiz", "Quiz", [("question", "str", 1), ("options", "strlist", 1), ("answer", "int", 1), ("explain", "str", 0)],
     "Frage mit Antworten; answer = Nummer der richtigen Antwort ab 0"),
    ("letter", "Letter", [("title", "str", 1), ("body", "template", 1)], "Briefvorschau"),
]
BY_J = {b[0]: b for b in BLOCKS}
BY_O = {b[1]: b for b in BLOCKS}
TYPES = {"text", "number", "money", "percent", "date", "datetime", "bool", "tone"}
ONLY_IN = {"tab": "tabs", "step": "steps", "button": "buttons"}
MAX_BLOCKS = 40
MAX_BYTES = 64 * 1024


def _kind_doc(kind, fmt):
    if kind.startswith("enum:"):
        vals = kind[5:].split("|")
        return "|".join(vals) if fmt == "json" else "|".join('"%s"' % v for v in vals)
    m = {
        "str": "Text", "expr": "Ausdruck", "num": "Zahl", "int": "ganze Zahl", "bool": "true|false",
        "dataset": "Datensatz", "colref": "datensatz.spalte", "column": "Spalte", "columns": "Liste von Spalten",
        "sortcol": "Spalte", "children": "Liste von Bausteinen", "strlist": "Liste von Texten",
        "newid": "id" if fmt == "json" else "$name", "any": "Wert",
        "template": "Text mit {{id}}" if fmt == "json" else "Ausdruck (Text mit + und $name)",
    }
    if kind.startswith("children:"):
        t = kind.split(":")[1]
        return "Liste von %s" % (t if fmt == "json" else BY_J[t][1])
    if kind.startswith("objlist:"):
        return "Liste von Objekten"
    return m[kind]


def block_lines(fmt):
    out = []
    for jn, on, fields, desc in BLOCKS:
        parts = []
        for f, kind, req in fields:
            parts.append("%s%s: %s" % (f, "" if req else "?", _kind_doc(kind, fmt)))
        if fmt == "json":
            out.append("- %s: %s — %s" % (jn, ", ".join(parts), desc))
        else:
            out.append("- %s(%s) — %s" % (on, ", ".join(parts), desc))
    return "\n".join(out)


EXAMPLE_JSON = """```brain-ansicht
{"board": 1, "title": "Offene Anträge",
 "data": {"antraege": {"columns": {"kunde": "text", "betrag": "money", "status": "text"},
                       "rows": [{"kunde": "Huber", "betrag": 120000, "status": "offen"},
                                {"kunde": "Lang", "betrag": 80000, "status": "genehmigt"}]}},
 "layout": [
   {"type": "row", "children": [
     {"type": "kpi", "label": "Anträge", "value": "count(antraege)"},
     {"type": "kpi", "label": "Offen", "value": "sum(antraege.betrag, status = 'offen')", "format": "money", "tone": "warn"}]},
   {"type": "table", "data": "antraege", "columns": ["kunde", "betrag", "status"], "sort": "-betrag"}
 ]}
```"""

EXAMPLE_OUI = """```brain-ansicht
root = Board("Offene Anträge", [kpis, tabelle])
antraege = Data({kunde: "text", betrag: "money", status: "text"}, [
  {kunde: "Huber", betrag: 120000, status: "offen"},
  {kunde: "Lang", betrag: 80000, status: "genehmigt"}])
kpis = Row([Kpi("Anträge", @Count(antraege)), Kpi("Offen", @Sum(@Filter(antraege, "status", "==", "offen").betrag), "money", "warn")])
tabelle = Table(antraege, ["kunde", "betrag", "status"], "-betrag")
```"""

INTRO = """Du arbeitest in der Brain-Agent-App einer Bank. Statt Fließtext kannst du eine **Ansicht** liefern: \
eine Seite aus festen Bausteinen, die die App darstellt (Kennzahlen, Tabellen, Diagramme, Formulare). \
Eine Ansicht steht als Codeblock mit der Sprache `brain-ansicht` in deiner Antwort. Kein HTML, kein JavaScript, \
keine Bilder. Außerhalb des Blocks höchstens ein kurzer Satz. Daten stehen im Block selbst. \
Datentypen: text, number, money, percent, date (JJJJ-MM-TT), datetime, bool, tone (ok|warn|bad). \
Höchstens 40 Bausteine."""

FORMAT_JSON = """## Format: JSON
Oberste Ebene: {"board": 1, "title": Text, "data": {...}, "filters": [Filter], "layout": [Bausteine]} (filters optional).
- data: je Datensatz {"columns": {spalte: typ}, "rows": [{spalte: wert}]}.
- Ein Baustein ist ein Objekt mit "type" (Name des Bausteins) und seinen Feldern: \
{"type": "kpi", "label": "Anträge", "value": "count(antraege)"}. In tabs, steps und buttons darf "type" fehlen.
- Bezug auf eine Spalte: "datensatz.spalte". Eingaben, Filter, Schrittlisten und bearbeitbare Tabellen haben eine id; \
Ausdrücke lesen deren Wert mit $id.

## Bausteine (? = optional)
%s

## Ausdrücke (Text in Feldern vom Typ Ausdruck)
count(ds), count(ds, bedingung); sum(ds.spalte), sum(ds.spalte, bedingung); avg, min, max wie sum; \
share(ds, bedingung) = Anteil in Prozent; round(x, stellen); rate(zins_prozent_jahr, monate, betrag) = Monatsrate \
einer Annuität; pow(a, b); if(bedingung, a, b). Dazu Zahlen, Text in 'einfachen Anführungszeichen', $id, \
+ - * /, Vergleiche = != < > <= >=, and, or, Klammern. In einer Bedingung stehen Spalten ohne Datensatz: \
count(antraege, status = 'offen'). Sonst nichts: keine Variablen, keine Schleifen.

## Beispiel
%s"""

FORMAT_OUI = """## Format: OpenUI Lang
Jede Zeile ist `name = Ausdruck`. Einstieg ist `root = Board(title, [Bausteine], [Filter])` (Filter optional).
- Bausteine werden mit **Argumenten nach Position** aufgerufen, in der Reihenfolge der Liste unten. \
Optionale Argumente am Ende weglassen; `null` überspringt eines in der Mitte.
- Jede Zeile außer root muss von einer anderen Zeile benutzt werden, sonst wird sie nicht angezeigt.
- Datensatz: `name = Data({spalte: "typ"}, [{spalte: wert}, ...])`. `name` steht für die Zeilen, `name.spalte` für \
die Spalte als Liste. Spalten in Listen und bei sort/y/flag als Text: "betrag".
- Eingaben, Filter, Schrittlisten und bearbeitbare Tabellen bekommen als erstes Argument eine Variable `$name`; \
Ausdrücke lesen ihren Wert mit `$name`.

## Bausteine (? = optional)
%s

## Ausdrücke
@Count(liste), @Sum(liste), @Avg(liste), @Min(liste), @Max(liste), @Filter(datensatz, "spalte", op, wert) \
(op: "==", "!=", ">", "<", ">=", "<=", "contains"), @Round(x, stellen), @Rate(zins_prozent_jahr, monate, betrag) \
= Monatsrate einer Annuität, @Pow(a, b). Dazu Zahlen, Text in "…", $name, + - * / %%, == != > < >= <=, && || !, \
bedingung ? a : b, Klammern. Beispiel: @Sum(@Filter(antraege, "status", "==", "offen").betrag).

## Beispiel
%s"""

WHEN = """## Wann eine Ansicht
Liefere eine Ansicht, wenn sie dem Nutzer mehr hilft als Text: Vergleiche, Zahlen in Mengen, Übersichten mit \
vielen Zeilen, fehlende Angaben (Formular), Aktionen mit mehreren Schritten (vor dem Ausführen bestätigen lassen), \
Entwürfe mit Feldern. Kurze Antworten, Erklärungen, Ja/Nein und kurze Texte bleiben normaler Text ohne Ansicht."""


def system_prompt(fmt, gespuer=False):
    if fmt == "json":
        body = FORMAT_JSON % (block_lines("json"), EXAMPLE_JSON)
    else:
        body = FORMAT_OUI % (block_lines("openui"), EXAMPLE_OUI)
    return "\n\n".join([INTRO, body] + ([WHEN] if gespuer else []))


# ---------------------------------------------------------------- Block finden
FENCE_RE = re.compile(r"```[ \t]*([A-Za-z0-9_-]*)[^\n]*\n(.*?)(?:\n```|\Z)", re.S)


def extract(text):
    """-> (code|None, errors). Bevorzugt ```brain-ansicht."""
    blocks = FENCE_RE.findall(text or "")
    for lang, code in blocks:
        if lang == "brain-ansicht":
            return code, []
    for lang, code in blocks:
        if lang in ("json", "openui", "openui-lang", ""):
            return code, ["fence: Codeblock ohne Sprache brain-ansicht"]
    return None, []


def looks_like_view(text):
    t = text or ""
    return "```brain-ansicht" in t or bool(re.search(r'"board"\s*:\s*1|root\s*=\s*Board\(', t))


# ---------------------------------------------------------------- JSON-Ausdrücke
TOK_J = re.compile(r"\s*(?:(\d+(?:\.\d+)?)|('(?:[^'\\]|\\.)*')|(\$[A-Za-z_]\w*)|([A-Za-z_][\w]*(?:\.[A-Za-z_]\w*)?)"
                   r"|(<=|>=|!=|==|[-+*/(),=<>]))")
JFUNCS = {"count": (1, 2), "sum": (1, 2), "avg": (1, 2), "min": (1, 2), "max": (1, 2), "share": (2, 2),
          "round": (1, 2), "rate": (3, 3), "pow": (2, 2), "if": (3, 3)}


class JExpr:
    def __init__(self, s, ctx, where, errs):
        self.toks, self.i, self.ctx, self.where, self.errs = [], 0, ctx, where, errs
        pos = 0
        s = s.strip()
        while pos < len(s):
            m = TOK_J.match(s, pos)
            if not m or m.end() == pos:
                raise SyntaxError("Zeichen %r" % s[pos:pos + 10])
            pos = m.end()
            num, st, var, name, op = m.groups()
            if num: self.toks.append(("num", num))
            elif st: self.toks.append(("str", st))
            elif var: self.toks.append(("var", var[1:]))
            elif name: self.toks.append(("kw" if name in ("and", "or") else "name", name))
            elif op: self.toks.append(("op", op))
            if pos < len(s) and s[pos:].strip() == "":
                break

    def peek(self):
        return self.toks[self.i] if self.i < len(self.toks) else (None, None)

    def take(self, v=None):
        t = self.peek()
        if t[0] is None or (v is not None and t[1] != v):
            raise SyntaxError("erwartet %s" % (v or "Ausdruck"))
        self.i += 1
        return t

    def parse(self, cond_ds=None):
        self.cond_ds = cond_ds
        e = self.or_()
        if self.i != len(self.toks):
            raise SyntaxError("Rest %r" % (self.peek()[1],))
        return e

    def or_(self):
        self.and_()
        while self.peek() == ("kw", "or"):
            self.take(); self.and_()

    def and_(self):
        self.cmp()
        while self.peek() == ("kw", "and"):
            self.take(); self.cmp()

    def cmp(self):
        self.add()
        if self.peek()[0] == "op" and self.peek()[1] in ("=", "==", "!=", "<", ">", "<=", ">="):
            self.take(); self.add()

    def add(self):
        self.mul()
        while self.peek()[0] == "op" and self.peek()[1] in "+-" and self.peek()[1] in ("+", "-"):
            self.take(); self.mul()

    def mul(self):
        self.un()
        while self.peek()[0] == "op" and self.peek()[1] in ("*", "/"):
            self.take(); self.un()

    def un(self):
        if self.peek() == ("op", "-"):
            self.take()
        self.prim()

    def prim(self):
        k, v = self.peek()
        if k in ("num", "str"):
            self.take(); return
        if k == "var":
            self.take()
            if v not in self.ctx["ids"]:
                self.errs.append("unknown-input $%s (%s)" % (v, self.where))
            return
        if k == "op" and v == "(":
            self.take(); self.or_(); self.take(")"); return
        if k == "name":
            self.take()
            if self.peek() == ("op", "("):
                if v not in JFUNCS:
                    self.errs.append("unknown-function %s (%s)" % (v, self.where))
                self.take("(")
                n, ds = 0, None
                if self.peek() != ("op", ")"):
                    while True:
                        if n == 0 and v in ("count", "sum", "avg", "min", "max", "share"):
                            ds = self.dsarg(v)
                        elif n == 1 and ds is not None:
                            saved = self.cond_ds
                            self.cond_ds = ds
                            self.or_()
                            self.cond_ds = saved
                        else:
                            self.or_()
                        n += 1
                        if self.peek() == ("op", ","):
                            self.take(); continue
                        break
                self.take(")")
                lo, hi = JFUNCS.get(v, (0, 99))
                if not lo <= n <= hi:
                    self.errs.append("bad-args %s: %d Argumente (%s)" % (v, n, self.where))
                return
            self.ref(v)
            return
        raise SyntaxError("unerwartet %r" % (v,))

    def dsarg(self, fn):
        k, v = self.take()
        if k != "name":
            raise SyntaxError("%s erwartet einen Datensatz" % fn)
        data = self.ctx["data"]
        if "." in v:
            ds, col = v.split(".", 1)
            if ds not in data:
                self.errs.append("unknown-dataset %s (%s)" % (ds, self.where)); return None
            if col not in data[ds]:
                self.errs.append("unknown-column %s (%s)" % (v, self.where))
            if fn in ("count", "share"):
                pass
            return ds
        if v not in data:
            self.errs.append("unknown-dataset %s (%s)" % (v, self.where)); return None
        if fn in ("sum", "avg", "min", "max"):
            self.errs.append("bad-args %s braucht datensatz.spalte (%s)" % (fn, self.where))
        return v

    def ref(self, v):
        data = self.ctx["data"]
        if "." in v:
            ds, col = v.split(".", 1)
            if ds not in data:
                self.errs.append("unknown-dataset %s (%s)" % (ds, self.where))
            elif col not in data[ds]:
                self.errs.append("unknown-column %s (%s)" % (v, self.where))
            return
        if self.cond_ds and v in data.get(self.cond_ds, {}):
            return
        if v in ("true", "false"):
            return
        self.errs.append("unknown-name %s (%s)" % (v, self.where))


def check_jexpr(s, ctx, where, errs):
    if isinstance(s, (int, float)) and not isinstance(s, bool):
        return
    if not isinstance(s, str):
        errs.append("type-mismatch Ausdruck erwartet (%s)" % where); return
    try:
        JExpr(s, ctx, where, errs).parse()
    except SyntaxError as e:
        errs.append("bad-expression %s: %s (%s)" % (s[:60], e, where))


# ---------------------------------------------------------------- Prüfung JSON
def _rows_check(name, cols, rows, where, errs):
    if not isinstance(rows, list):
        errs.append("type-mismatch rows (%s)" % where); return
    for i, r in enumerate(rows[:2000]):
        if not isinstance(r, dict):
            errs.append("type-mismatch Zeile %d (%s)" % (i, where)); return
        for k, v in r.items():
            if k not in cols:
                errs.append("unknown-column %s.%s (%s.rows[%d])" % (name, k, where, i)); return
            t = cols[k]
            if v is None:
                continue
            ok = {"number": _isnum(v), "money": _isnum(v), "percent": _isnum(v), "bool": isinstance(v, bool),
                  "date": isinstance(v, str) and bool(re.match(r"^\d{4}-\d{2}-\d{2}$", v)),
                  "datetime": isinstance(v, str) and bool(re.match(r"^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}", v)),
                  "tone": v in ("ok", "warn", "bad"), "text": isinstance(v, (str, int, float))}.get(t, True)
            if not ok:
                errs.append("bad-value %s.%s=%r passt nicht zu %s (%s.rows[%d])" % (name, k, v, t, where, i)); return


def _isnum(v):
    return isinstance(v, (int, float)) and not isinstance(v, bool)


def check_json(code):
    errs = []
    if len(code.encode()) > MAX_BYTES:
        errs.append("too-large")
    try:
        doc = json.loads(code)
    except json.JSONDecodeError as e:
        return ["json-syntax %s (Zeile %d, Spalte %d)" % (e.msg, e.lineno, e.colno)], {"types": [], "blocks": 0}
    if not isinstance(doc, dict):
        return ["type-mismatch oberste Ebene muss ein Objekt sein"], {"types": [], "blocks": 0}
    for k in doc:
        if k not in ("board", "title", "data", "filters", "layout"):
            errs.append("unknown-field %s (oberste Ebene)" % k)
    if doc.get("board") != 1:
        errs.append("board muss 1 sein")
    if not isinstance(doc.get("title"), str):
        errs.append("missing-required title")
    data = {}
    for name, ds in (doc.get("data") or {}).items() if isinstance(doc.get("data"), dict) else []:
        where = "data.%s" % name
        if not isinstance(ds, dict) or not isinstance(ds.get("columns"), dict):
            errs.append("missing-required columns (%s)" % where); continue
        for k in ds:
            if k not in ("columns", "rows"):
                errs.append("unknown-field %s (%s)" % (k, where))
        cols = ds["columns"]
        for c, t in cols.items():
            if t not in TYPES:
                errs.append("unknown-type %s (%s.columns.%s)" % (t, where, c))
        data[name] = cols
        if "rows" in ds:
            _rows_check(name, cols, ds["rows"], where, errs)
    if "data" in doc and not isinstance(doc["data"], dict):
        errs.append("type-mismatch data muss ein Objekt sein")
    ctx = {"data": data, "ids": set(), "count": 0, "types": []}
    # ids zuerst sammeln (Bezüge dürfen vorher stehen)
    def collect(node):
        if isinstance(node, dict):
            jn = node.get("type")
            if jn in BY_J and BY_J[jn][2][0][1] == "newid" and isinstance(node.get("id"), str):
                ctx["ids"].add(node["id"])
            for v in node.values():
                collect(v)
        elif isinstance(node, list):
            for v in node:
                collect(v)
    collect(doc.get("filters")); collect(doc.get("layout"))
    filters = doc.get("filters", [])
    if not isinstance(filters, list):
        errs.append("type-mismatch filters muss eine Liste sein")
    else:
        for i, f in enumerate(filters):
            _jblock(f, "filters[%d]" % i, ctx, errs, parent="filters")
    layout = doc.get("layout")
    if not isinstance(layout, list):
        errs.append("missing-required layout")
    else:
        for i, b in enumerate(layout):
            _jblock(b, "layout[%d]" % i, ctx, errs, parent=None)
    if ctx["count"] > MAX_BLOCKS:
        errs.append("too-many-blocks %d" % ctx["count"])
    return errs, {"types": ctx["types"], "blocks": ctx["count"]}


def _jblock(b, where, ctx, errs, parent, implied=None):
    if not isinstance(b, dict):
        errs.append("type-mismatch Baustein muss ein Objekt sein (%s)" % where); return
    jn = b.get("type", implied)
    if jn is None:
        errs.append("missing-type Baustein ohne type (%s)" % where); return
    if jn not in BY_J:
        errs.append("unknown-block %s (%s)" % (jn, where)); return
    if jn in ONLY_IN and parent != ONLY_IN[jn]:
        errs.append("misplaced %s nur in %s (%s)" % (jn, ONLY_IN[jn], where))
    if parent == "filters" and jn != "filter":
        errs.append("misplaced %s in filters (%s)" % (jn, where))
    ctx["count"] += 1
    ctx["types"].append(jn)
    _, _, fields, _ = BY_J[jn]
    names = [f[0] for f in fields]
    vals = {}
    for k, v in b.items():
        if k == "type":
            continue
        if k not in names:
            errs.append("unknown-field %s.%s (%s)" % (jn, k, where)); continue
        vals[k] = v
    ds = None
    for f, kind, req in fields:
        if f not in vals or vals[f] is None:
            if req:
                errs.append("missing-required %s.%s (%s)" % (jn, f, where))
            continue
        v = vals[f]
        fw = "%s.%s" % (where, f)
        if kind == "dataset":
            if v not in ctx["data"]:
                errs.append("unknown-dataset %s (%s)" % (v, fw))
            else:
                ds = v
        _jvalue(jn, f, kind, v, fw, ctx, errs, ds)


def _jvalue(jn, f, kind, v, fw, ctx, errs, ds):
    data = ctx["data"]
    if kind == "str":
        if not isinstance(v, str): errs.append("type-mismatch %s.%s Text erwartet (%s)" % (jn, f, fw))
    elif kind == "expr":
        check_jexpr(v, ctx, fw, errs)
    elif kind in ("num", "int"):
        if not _isnum(v) or (kind == "int" and not isinstance(v, int)):
            errs.append("type-mismatch %s.%s Zahl erwartet (%s)" % (jn, f, fw))
    elif kind == "bool":
        if not isinstance(v, bool): errs.append("type-mismatch %s.%s true/false erwartet (%s)" % (jn, f, fw))
    elif kind.startswith("enum:"):
        if v not in kind[5:].split("|"):
            errs.append("bad-enum %s.%s=%r (%s)" % (jn, f, v, fw))
    elif kind == "colref":
        if not isinstance(v, str) or "." not in v:
            errs.append("type-mismatch %s.%s datensatz.spalte erwartet (%s)" % (jn, f, fw)); return
        d, c = v.split(".", 1)
        if d not in data: errs.append("unknown-dataset %s (%s)" % (d, fw))
        elif c not in data[d]: errs.append("unknown-column %s (%s)" % (v, fw))
        ctx["_lastds"] = d
    elif kind in ("column", "sortcol", "columns"):
        d = ds or ctx.get("_lastds")
        items = v if kind == "columns" else [v]
        if kind == "columns" and not isinstance(v, list):
            errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (jn, f, fw)); return
        for c in items:
            if not isinstance(c, str):
                errs.append("type-mismatch %s.%s Spaltenname erwartet (%s)" % (jn, f, fw)); continue
            c2 = c[1:] if kind == "sortcol" and c.startswith("-") else c
            if "." in c2:
                d2, c2 = c2.split(".", 1)
                if d and d2 != d:
                    errs.append("unknown-column %s.%s (%s)" % (d2, c2, fw)); continue
                d = d2
            if d in data and c2 not in data[d]:
                errs.append("unknown-column %s.%s (%s)" % (d, c2, fw))
    elif kind.startswith("children"):
        if not isinstance(v, list):
            errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (jn, f, fw)); return
        want = kind.split(":")[1] if ":" in kind else None
        for i, c in enumerate(v):
            if want and isinstance(c, dict) and c.get("type", want) != want:
                errs.append("type-mismatch %s.%s nur %s erlaubt (%s[%d])" % (jn, f, want, fw, i))
            _jblock(c, "%s[%d]" % (fw, i), ctx, errs, parent=jn, implied=want)
    elif kind == "strlist":
        if not isinstance(v, list) or not all(isinstance(x, (str, int, float)) for x in v):
            errs.append("type-mismatch %s.%s Liste von Texten erwartet (%s)" % (jn, f, fw))
    elif kind == "newid":
        if not isinstance(v, str) or not re.match(r"^[A-Za-z_]\w*$", v):
            errs.append("bad-id %r (%s)" % (v, fw))
    elif kind.startswith("objlist:"):
        keys = kind[8:].split("|")
        if not isinstance(v, list):
            errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (jn, f, fw)); return
        for i, o in enumerate(v):
            if not isinstance(o, dict):
                errs.append("type-mismatch %s.%s[%d] Objekt erwartet (%s)" % (jn, f, i, fw)); continue
            for k in o:
                if k not in keys:
                    errs.append("unknown-field %s.%s[%d].%s (%s)" % (jn, f, i, k, fw)); break
    elif kind == "template":
        if not isinstance(v, str):
            errs.append("type-mismatch %s.%s Text erwartet (%s)" % (jn, f, fw)); return
        for m in re.findall(r"\{\{\s*([^}]*?)\s*\}\}", v):
            if m.lstrip("$") not in ctx["ids"]:
                errs.append("unknown-input {{%s}} (%s)" % (m, fw))


# ---------------------------------------------------------------- OpenUI Lang
OUI_TOK = re.compile(r"""
 (?P<ws>[ \t\r]+)|(?P<nl>\n)|(?P<num>-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|
 (?P<str>"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')|(?P<state>\$[A-Za-z_]\w*)|(?P<fn>@[A-Za-z_]\w*)|
 (?P<id>[A-Za-z_]\w*)|(?P<op>==|!=|>=|<=|&&|\|\||[=><+\-*/%!?:.,()\[\]{}&|])|(?P<other>.)""", re.X | re.S)
OUI_BUILTIN = {"@Count": (1, 1), "@First": (1, 1), "@Last": (1, 1), "@Sum": (1, 1), "@Avg": (1, 1), "@Min": (1, 1),
               "@Max": (1, 1), "@Filter": (3, 4), "@Sort": (2, 3), "@Round": (1, 2), "@Abs": (1, 1),
               "@Floor": (1, 1), "@Ceil": (1, 1), "@Each": (3, 3), "@Rate": (3, 3), "@Pow": (2, 2)}


def oui_strip(code):
    out = []
    for line in code.split("\n"):
        # Kommentare außerhalb von Strings entfernen
        res, q, i = [], None, 0
        while i < len(line):
            ch = line[i]
            if q:
                res.append(ch)
                if ch == "\\" and i + 1 < len(line):
                    res.append(line[i + 1]); i += 2; continue
                if ch == q: q = None
            else:
                if ch in "\"'": q = ch
                elif ch == "#" or line.startswith("//", i): break
                res.append(ch)
            i += 1
        out.append("".join(res))
    return "\n".join(out).strip()


def oui_tokens(code):
    toks = []
    for m in OUI_TOK.finditer(code):
        k = m.lastgroup
        v = m.group()
        if k == "ws" or k == "other":
            continue
        if k == "num" and v.startswith("-") and toks and (toks[-1][0] in ("num", "str", "id", "state")
                                                           or toks[-1][1] in (")", "]")):
            toks.append(("op", "-")); toks.append(("num", v[1:])); continue
        if k == "op" and v in ("&", "|"):
            v = v * 2
        toks.append((k, v))
    return toks


def oui_statements(code):
    """Zerlegt in Anweisungen (Zeilenende bei Klammertiefe 0)."""
    toks = oui_tokens(code)
    stmts, cur, depth = [], [], 0
    for i, (k, v) in enumerate(toks):
        if k == "nl":
            nxt = next((t for t in toks[i + 1:] if t[0] != "nl"), None)
            if depth > 0 or (cur and cur[-1] == ("op", "?")) or (nxt == ("op", "?")) or (nxt == ("op", ":")):
                continue
            if cur: stmts.append(cur); cur = []
            continue
        if v in ("(", "[", "{"): depth += 1
        if v in (")", "]", "}"): depth = max(0, depth - 1)
        cur.append((k, v))
    if cur: stmts.append(cur)
    return stmts


class OParser:
    def __init__(self, toks):
        self.t, self.i = toks, 0

    def peek(self, o=0):
        j = self.i + o
        return self.t[j] if j < len(self.t) else (None, None)

    def take(self, v=None):
        t = self.peek()
        if t[0] is None or (v is not None and t[1] != v):
            raise SyntaxError("erwartet %s, gefunden %s" % (v or "Ausdruck", t[1]))
        self.i += 1
        return t

    def expr(self):
        c = self.or_()
        if self.peek() == ("op", "?"):
            self.take(); a = self.expr(); self.take(":"); b = self.expr()
            return ("tern", c, a, b)
        return c

    def _bin(self, nxt, ops):
        a = nxt()
        while self.peek()[0] == "op" and self.peek()[1] in ops:
            op = self.take()[1]; b = nxt(); a = ("bin", op, a, b)
        return a

    def or_(self): return self._bin(self.and_, ("||",))
    def and_(self): return self._bin(self.eq, ("&&",))
    def eq(self): return self._bin(self.cmp, ("==", "!="))
    def cmp(self): return self._bin(self.add, (">", "<", ">=", "<="))
    def add(self): return self._bin(self.mul, ("+", "-"))
    def mul(self): return self._bin(self.un, ("*", "/", "%"))

    def un(self):
        if self.peek() in (("op", "!"), ("op", "-")):
            op = self.take()[1]; return ("un", op, self.un())
        return self.post()

    def post(self):
        e = self.prim()
        while True:
            if self.peek() == ("op", "."):
                self.take(); k, v = self.take()
                e = ("member", e, v.strip("\"'") if k == "str" else v)
            elif self.peek() == ("op", "["):
                self.take(); ix = self.expr(); self.take("]"); e = ("index", e, ix)
            else:
                return e

    def args(self, close):
        out = []
        while self.peek() != ("op", close):
            if self.peek()[0] is None:
                raise SyntaxError("fehlende %s" % close)
            out.append(self.expr())
            if self.peek() == ("op", ","):
                self.take()
        self.take(close)
        return out

    def prim(self):
        k, v = self.peek()
        if k == "num": self.take(); return ("lit", float(v) if "." in v or "e" in v.lower() else int(v))
        if k == "str":
            self.take()
            try:
                s = json.loads(v) if v[0] == '"' else v[1:-1].replace("\\'", "'")
            except json.JSONDecodeError:
                s = v[1:-1]
            return ("lit", s)
        if k == "id" and v in ("true", "false", "null"):
            self.take(); return ("lit", {"true": True, "false": False, "null": None}[v])
        if k == "fn":
            self.take(); self.take("("); return ("fn", v, self.args(")"))
        if k == "id" and self.peek(1) == ("op", "(") and v[0].isupper():
            self.take(); self.take("("); return ("call", v, self.args(")"))
        if k == "id": self.take(); return ("ref", v)
        if k == "state": self.take(); return ("state", v)
        if v == "(":
            self.take(); e = self.expr(); self.take(")"); return e
        if v == "[":
            self.take(); return ("arr", self.args("]"))
        if v == "{":
            self.take(); items = []
            while self.peek() != ("op", "}"):
                kk, kv = self.take()
                key = json.loads(kv) if kk == "str" and kv[0] == '"' else kv.strip("'").lstrip("$")
                self.take(":"); items.append((key, self.expr()))
                if self.peek() == ("op", ","): self.take()
            self.take("}")
            return ("obj", items)
        raise SyntaxError("unerwartet %r" % (v,))


def check_openui(code):
    errs = []
    if len(code.encode()) > MAX_BYTES:
        errs.append("too-large")
    code = oui_strip(code)
    st = {}
    order = []
    for toks in oui_statements(code):
        if len(toks) < 3 or toks[1] != ("op", "=") or toks[0][0] not in ("id", "state"):
            errs.append("syntax: Zeile ohne 'name = …': %s" % " ".join(t[1] for t in toks)[:60])
            continue
        p = OParser(toks[2:])
        try:
            e = p.expr()
            if p.i != len(p.t):
                raise SyntaxError("Rest nach Ausdruck: %s" % " ".join(t[1] for t in p.t[p.i:p.i + 4]))
        except SyntaxError as ex:
            errs.append("syntax %s: %s" % (toks[0][1], ex)); continue
        st[toks[0][1]] = e
        order.append(toks[0][1])
    ctx = {"st": st, "data": {}, "ids": set(), "count": 0, "types": [], "seen": set(), "errs": errs}
    # Datensätze
    for n, e in st.items():
        if e[0] == "call" and e[1] == "Data":
            a = e[2]
            if not a or a[0][0] != "obj":
                errs.append("type-mismatch Data braucht {spalte: \"typ\"} (%s)" % n); continue
            cols = {}
            for k, v in a[0][1]:
                t = v[1] if v[0] == "lit" else None
                if t not in TYPES: errs.append("unknown-type %r (%s.%s)" % (t, n, k))
                cols[k] = t
            ctx["data"][n] = cols
            if len(a) > 1:
                rows = _olit(a[1])
                if rows is _BAD:
                    errs.append("type-mismatch Data-Zeilen müssen feste Werte sein (%s)" % n)
                else:
                    _rows_check(n, cols, rows, n, errs)
            if len(a) > 2: errs.append("excess-args Data (%s)" % n)
    # Eingaben sammeln: $name als erstes Argument
    def coll(e):
        if isinstance(e, tuple):
            if e[0] == "call" and e[1] in BY_O and BY_O[e[1]][2][0][1] == "newid" and e[2] and e[2][0][0] == "state":
                ctx["ids"].add(e[2][0][1])
            for x in e[1:]:
                if isinstance(x, (list, tuple)):
                    for y in (x if isinstance(x, list) else [x]):
                        coll(y)
        elif isinstance(e, list):
            for y in e: coll(y)
    for n, e in st.items():
        coll(e)
        if n.startswith("$"):
            ctx["ids"].add(n)
    if "root" not in st:
        errs.append("no-root: root = Board(...) fehlt")
    else:
        r = st["root"]
        if r[0] == "ref" and r[1] in st:
            r = st[r[1]]
        if not (r[0] == "call" and r[1] == "Board"):
            errs.append("no-root: root muss Board(...) sein")
        else:
            ctx["seen"].add("root")
            a = r[2]
            if len(a) < 2:
                errs.append("missing-required Board(title, [Bausteine])")
            else:
                _ostr(a[0], "Board.title", ctx)
                _ochildren(a[1], "Board", ctx, None)
                if len(a) > 2:
                    _ochildren(a[2], "Board.filters", ctx, "filters")
                if len(a) > 3:
                    errs.append("excess-args Board")
    for n in order:
        if n not in ctx["seen"] and not n.startswith("$") and n not in ctx["data"]:
            errs.append("orphan %s wird nicht verwendet und nicht angezeigt" % n)
    for n in ctx["data"]:
        if n not in ctx["seen"]:
            pass  # unbenutzter Datensatz ist harmlos
    if ctx["count"] > MAX_BLOCKS:
        errs.append("too-many-blocks %d" % ctx["count"])
    return errs, {"types": ctx["types"], "blocks": ctx["count"]}


_BAD = object()


def _olit(e):
    if e[0] == "lit": return e[1]
    if e[0] == "arr":
        out = [_olit(x) for x in e[1]]
        return _BAD if any(x is _BAD for x in out) else out
    if e[0] == "obj":
        out = {k: _olit(v) for k, v in e[1]}
        return _BAD if any(x is _BAD for x in out.values()) else out
    if e[0] == "un" and e[1] == "-" and e[2][0] == "lit" and _isnum(e[2][1]):
        return -e[2][1]
    return _BAD


def _oderef(e, ctx, where):
    seen = set()
    while e[0] == "ref":
        n = e[1]
        if n in ctx["data"]:
            ctx["seen"].add(n); return e
        if n not in ctx["st"]:
            ctx["errs"].append("unresolved %s (%s)" % (n, where)); return None
        if n in seen:
            ctx["errs"].append("cycle %s (%s)" % (n, where)); return None
        seen.add(n)
        ctx["seen"].add(n)
        e = ctx["st"][n]
    return e


def _ochildren(e, where, ctx, parent, want=None):
    e = _oderef(e, ctx, where)
    if e is None: return
    if e[0] != "arr":
        ctx["errs"].append("type-mismatch Liste von Bausteinen erwartet (%s)" % where); return
    for i, c in enumerate(e[1]):
        c2 = _oderef(c, ctx, "%s[%d]" % (where, i))
        if c2 is None: continue
        if c2[0] != "call":
            ctx["errs"].append("type-mismatch Baustein erwartet (%s[%d])" % (where, i)); continue
        if want and c2[1] != BY_J[want][1]:
            ctx["errs"].append("type-mismatch nur %s erlaubt (%s[%d])" % (BY_J[want][1], where, i))
        _ocall(c2, "%s[%d]" % (where, i), ctx, parent)


def _ocall(e, where, ctx, parent):
    errs = ctx["errs"]
    name, args = e[1], e[2]
    if name not in BY_O or name == "Board":
        errs.append("unknown-component %s (%s)" % (name, where)); return
    jn, on, fields, _ = BY_O[name]
    if jn in ONLY_IN and parent != ONLY_IN[jn]:
        errs.append("misplaced %s nur in %s (%s)" % (on, BY_J[ONLY_IN[jn]][1], where))
    if parent == "filters" and jn != "filter":
        errs.append("misplaced %s in Filtern (%s)" % (on, where))
    ctx["count"] += 1
    ctx["types"].append(jn)
    if len(args) > len(fields):
        errs.append("excess-args %s: %d statt höchstens %d (%s)" % (on, len(args), len(fields), where))
    ds = None
    for idx, (f, kind, req) in enumerate(fields):
        a = args[idx] if idx < len(args) else None
        if a is None or a == ("lit", None):
            if req: errs.append("missing-required %s.%s (%s)" % (on, f, where))
            continue
        fw = "%s.%s" % (where, f)
        if kind == "dataset":
            a2 = _oderef(a, ctx, fw)
            if a2 is None: continue
            if a2[0] == "ref" and a2[1] in ctx["data"]:
                ds = a2[1]
            else:
                errs.append("type-mismatch %s.%s Datensatz erwartet (%s)" % (on, f, fw))
            continue
        _ovalue(on, f, kind, a, fw, ctx, ds)
        if kind == "colref" and a[0] == "member" and a[1][0] == "ref":
            ds = ds or a[1][1]


def _ostr(a, fw, ctx):
    if a[0] == "lit" and not isinstance(a[1], str):
        ctx["errs"].append("type-mismatch Text erwartet (%s)" % fw)
    elif a[0] in ("call", "arr", "obj"):
        ctx["errs"].append("type-mismatch Text erwartet (%s)" % fw)
    elif a[0] != "lit":
        _oexpr(a, fw, ctx)


def _ovalue(on, f, kind, a, fw, ctx, ds):
    errs = ctx["errs"]
    if kind in ("str",):
        _ostr(a, fw, ctx)
    elif kind in ("expr", "any", "template"):
        if a[0] == "call":
            errs.append("type-mismatch %s.%s Ausdruck erwartet, kein Baustein (%s)" % (on, f, fw))
        else:
            _oexpr(a, fw, ctx)
    elif kind in ("num", "int"):
        v = _olit(a)
        if v is _BAD: _oexpr(a, fw, ctx)
        elif not _isnum(v) or (kind == "int" and not isinstance(v, int)):
            errs.append("type-mismatch %s.%s Zahl erwartet (%s)" % (on, f, fw))
    elif kind == "bool":
        if not (a[0] == "lit" and isinstance(a[1], bool)):
            errs.append("type-mismatch %s.%s true/false erwartet (%s)" % (on, f, fw))
    elif kind.startswith("enum:"):
        if not (a[0] == "lit" and a[1] in kind[5:].split("|")):
            errs.append("bad-enum %s.%s=%s (%s)" % (on, f, a[1] if a[0] == "lit" else a[0], fw))
    elif kind == "colref":
        if a[0] == "member" and a[1][0] == "ref":
            d = a[1][1]
            if d not in ctx["data"]:
                errs.append("unknown-dataset %s (%s)" % (d, fw))
            else:
                ctx["seen"].add(d)
                if a[2] not in ctx["data"][d]:
                    errs.append("unknown-column %s.%s (%s)" % (d, a[2], fw))
            ctx["_lastds"] = d
        else:
            errs.append("type-mismatch %s.%s datensatz.spalte erwartet (%s)" % (on, f, fw))
    elif kind in ("column", "sortcol", "columns"):
        d = ds or ctx.get("_lastds")
        if kind == "columns":
            a2 = _oderef(a, ctx, fw)
            if a2 is None: return
            if a2[0] != "arr":
                errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (on, f, fw)); return
            items = a2[1]
        else:
            items = [a]
        for it in items:
            if it[0] == "member" and it[1][0] == "ref" and it[1][1] in ctx["data"]:
                ctx["seen"].add(it[1][1])
                if d and it[1][1] != d or it[2] not in ctx["data"][it[1][1]]:
                    errs.append("unknown-column %s.%s (%s)" % (it[1][1], it[2], fw))
                continue
            if it[0] != "lit" or not isinstance(it[1], str):
                errs.append("type-mismatch %s.%s Spaltenname als Text erwartet (%s)" % (on, f, fw)); continue
            c = it[1][1:] if kind == "sortcol" and it[1].startswith("-") else it[1]
            if d in ctx["data"] and c not in ctx["data"][d]:
                errs.append("unknown-column %s.%s (%s)" % (d, c, fw))
    elif kind.startswith("children"):
        want = kind.split(":")[1] if ":" in kind else None
        jn = BY_O[on][0]
        _ochildren(a, fw, ctx, jn, want)
    elif kind == "strlist":
        a2 = _oderef(a, ctx, fw)
        if a2 is None: return
        if a2[0] != "arr":
            errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (on, f, fw))
        else:
            for x in a2[1]:
                if x[0] in ("call", "arr", "obj"):
                    errs.append("type-mismatch %s.%s Liste von Texten erwartet (%s)" % (on, f, fw)); break
    elif kind == "newid":
        if a[0] != "state":
            errs.append("bad-id %s.%s braucht $name (%s)" % (on, f, fw))
    elif kind.startswith("objlist:"):
        keys = kind[8:].split("|")
        a2 = _oderef(a, ctx, fw)
        if a2 is None: return
        if a2[0] != "arr":
            errs.append("type-mismatch %s.%s Liste erwartet (%s)" % (on, f, fw)); return
        for i, o in enumerate(a2[1]):
            o = _oderef(o, ctx, fw) or o
            if o[0] != "obj":
                errs.append("type-mismatch %s.%s[%d] Objekt erwartet (%s)" % (on, f, i, fw)); continue
            for k, _ in o[1]:
                if k not in keys:
                    errs.append("unknown-field %s.%s[%d].%s (%s)" % (on, f, i, k, fw)); break


def _ods(e, ctx):
    """Datensatz hinter einem Ausdruck (ref oder @Filter/@Sort darauf)."""
    if e[0] == "ref" and e[1] in ctx["data"]: return e[1]
    if e[0] == "ref" and e[1] in ctx["st"]: return _ods(ctx["st"][e[1]], ctx)
    if e[0] == "fn" and e[1] in ("@Filter", "@Sort") and e[2]: return _ods(e[2][0], ctx)
    return None


def _oexpr(e, fw, ctx, depth=0):
    errs = ctx["errs"]
    if depth > 50: return
    k = e[0]
    if k == "lit": return
    if k == "state":
        if e[1] not in ctx["ids"]:
            errs.append("unknown-state %s (%s)" % (e[1], fw))
        return
    if k == "ref":
        n = e[1]
        if n in ctx["data"]:
            ctx["seen"].add(n); return
        if n not in ctx["st"]:
            errs.append("unresolved %s (%s)" % (n, fw)); return
        if n in ctx["seen"]: return
        ctx["seen"].add(n)
        _oexpr(ctx["st"][n], fw, ctx, depth + 1)
        return
    if k == "call":
        errs.append("type-mismatch Baustein %s in Ausdruck (%s)" % (e[1], fw)); return
    if k == "fn":
        if e[1] not in OUI_BUILTIN:
            errs.append("unknown-function %s (%s)" % (e[1], fw))
        else:
            lo, hi = OUI_BUILTIN[e[1]]
            if not lo <= len(e[2]) <= hi:
                errs.append("bad-args %s: %d Argumente (%s)" % (e[1], len(e[2]), fw))
            if e[1] in ("@Filter", "@Sort") and len(e[2]) >= 2:
                d = _ods(e[2][0], ctx)
                fld = e[2][1]
                if d and fld[0] == "lit" and isinstance(fld[1], str) and fld[1] and fld[1] not in ctx["data"][d]:
                    errs.append("unknown-column %s.%s (%s)" % (d, fld[1], fw))
            if e[1] == "@Filter" and len(e[2]) >= 3:
                op = e[2][2]
                if op[0] == "lit" and op[1] not in ("==", "!=", ">", "<", ">=", "<=", "contains"):
                    errs.append("bad-enum @Filter op %r (%s)" % (op[1], fw))
        for a in e[2]:
            _oexpr(a, fw, ctx, depth + 1)
        return
    if k == "member":
        d = _ods(e[1], ctx)
        if d and e[2] not in ctx["data"][d] and e[2] != "length":
            errs.append("unknown-column %s.%s (%s)" % (d, e[2], fw))
        _oexpr(e[1], fw, ctx, depth + 1)
        return
    if k == "index":
        _oexpr(e[1], fw, ctx, depth + 1); _oexpr(e[2], fw, ctx, depth + 1); return
    if k in ("bin",):
        _oexpr(e[2], fw, ctx, depth + 1); _oexpr(e[3], fw, ctx, depth + 1); return
    if k == "un":
        _oexpr(e[2], fw, ctx, depth + 1); return
    if k == "tern":
        for x in e[1:]: _oexpr(x, fw, ctx, depth + 1)
        return
    if k == "arr":
        for x in e[1]: _oexpr(x, fw, ctx, depth + 1)
        return
    if k == "obj":
        for _, x in e[1]: _oexpr(x, fw, ctx, depth + 1)


def check(fmt, text):
    code, ferrs = extract(text)
    if code is None:
        return ["no-view: kein Codeblock brain-ansicht gefunden"], {"types": [], "blocks": 0}
    errs, info = (check_json if fmt == "json" else check_openui)(code)
    return ferrs + errs, info


# ---------------------------------------------------------------- Router
def router():
    url = open(os.path.join(CFG, "llmrouter.url")).read().strip().rstrip("/")
    key = open(os.path.join(CFG, "llmrouter.key")).read().strip()
    return url, key


def chat(model, messages, timeout=600, max_tokens=16000):
    url, key = router()
    body = json.dumps({"model": model, "messages": messages, "max_tokens": max_tokens, "stream": False}).encode()
    last = None
    for attempt in range(4):
        req = urllib.request.Request(url + "/chat/completions", data=body, method="POST",
                                     headers={"Authorization": "Bearer " + key, "Content-Type": "application/json"})
        t0 = time.time()
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                d = json.load(r)
            dt = time.time() - t0
            msg = (d.get("choices") or [{}])[0].get("message") or {}
            u = d.get("usage") or {}
            return {"text": msg.get("content") or "", "secs": round(dt, 1),
                    "pt": u.get("prompt_tokens", 0), "ct": u.get("completion_tokens", 0)}
        except urllib.error.HTTPError as e:
            last = "HTTP %d %s" % (e.code, e.read()[:200].decode("utf-8", "replace"))
            if e.code in (429, 500, 502, 503, 504):
                time.sleep(10 * (attempt + 1)); continue
            break
        except Exception as e:  # Zeitüberschreitung, Verbindung
            last = repr(e)[:200]
            time.sleep(5 * (attempt + 1))
    return {"error": last}


REPAIR = ("Die Ansicht hat Fehler:\n%s\n\nGib die vollständige, korrigierte Ansicht als Codeblock brain-ansicht "
          "zurück.")


def run_one(task, model_name, fmt, rep, gespuer):
    model = MODELS[model_name]
    msgs = [{"role": "system", "content": system_prompt(fmt, gespuer)},
            {"role": "user", "content": task["prompt"]}]
    rec = {"task": task["id"], "nr": task.get("nr"), "model": model_name, "fmt": fmt, "rep": rep,
           "group": "gespuer" if gespuer else "format", "rounds": [], "pt": 0, "ct": 0, "secs": 0.0}
    max_rounds = 0 if gespuer else 3
    for rnd in range(max_rounds + 1):
        r = chat(model, msgs)
        if "error" in r:
            rec["error"] = r["error"]; break
        rec["pt"] += r["pt"]; rec["ct"] += r["ct"]; rec["secs"] += r["secs"]
        text = r["text"]
        if gespuer:
            rec["is_view"] = looks_like_view(text)
            rec["expect"] = task["expect"]
            if not rec["is_view"]:
                rec["rounds"].append({"text": text, "errors": []}); break
        errs, info = check(fmt, text)
        fit = [t for t in task.get("must", []) if t not in info["types"]]
        rec["rounds"].append({"text": text, "errors": errs, "types": info["types"], "missing": fit})
        if not errs:
            break
        msgs += [{"role": "assistant", "content": text}, {"role": "user", "content": REPAIR % "\n".join(errs[:30])}]
    rs = rec["rounds"]
    rec["valid_first"] = bool(rs) and not rs[0]["errors"] and "error" not in rec
    rec["valid_final"] = bool(rs) and not rs[-1]["errors"] and "error" not in rec
    rec["repairs"] = max(0, len(rs) - 1)
    rec["fit"] = bool(rs) and not rs[-1].get("missing")
    return rec


def load_tasks(groups):
    out = []
    for fn in sorted(os.listdir(TASKDIR)):
        if fn.endswith(".json"):
            t = json.load(open(os.path.join(TASKDIR, fn)))
            if t["group"] in groups:
                out.append(t)
    return out


def cmd_run(a):
    os.makedirs(a.out, exist_ok=True)
    path = os.path.join(a.out, "ergebnisse.jsonl")
    done = set()
    if os.path.exists(path):
        for line in open(path):
            r = json.loads(line)
            if "error" not in r:
                done.add((r["task"], r["model"], r["fmt"], r["rep"], r["group"]))
    tasks = load_tasks(a.group.split(","))
    jobs = []
    for m in a.models.split(","):
        reps = 1 if m == "sonnet-5.5" else a.reps
        for t in tasks:
            for f in a.formats.split(","):
                for rep in range(reps):
                    g = t["group"] == "gespuer"
                    if (t["id"], m, f, rep, t["group"]) not in done:
                        jobs.append((t, m, f, rep, g))
    # abwechselnd nach Modell einreihen, damit alle Modelle gleichzeitig laufen
    by = {}
    for j in jobs:
        by.setdefault(j[1], []).append(j)
    jobs = [j for grp in zip(*[v + [None] * (max(map(len, by.values())) - len(v)) for v in by.values()]) for j in grp if j]
    print("%d Läufe offen" % len(jobs), flush=True)
    lock = threading.Lock()
    sems = {m: threading.Semaphore(1 if m in LOCAL else a.par) for m in MODELS}
    n = [0]

    def work(j):
        t, m, f, rep, g = j
        with sems[m]:
            try:
                rec = run_one(t, m, f, rep, g)
            except Exception as e:  # Prüferfehler nicht den ganzen Lauf abbrechen lassen
                rec = {"task": t["id"], "model": m, "fmt": f, "rep": rep, "group": t["group"],
                       "error": "intern: %r" % e}
        with lock:
            with open(path, "a") as fh:
                fh.write(json.dumps(rec, ensure_ascii=False) + "\n")
            n[0] += 1
            print("[%d/%d] %s %s %s #%d: %s" % (n[0], len(jobs), m, t["id"], f, rep,
                  rec.get("error") or ("ok" if rec.get("valid_final") else "fehler") +
                  (" (view)" if rec.get("is_view") else "")), flush=True)

    with ThreadPoolExecutor(max_workers=a.par * len(MODELS)) as ex:
        list(ex.map(work, jobs))


def pct(x, n):
    return "–" if not n else "%d %%" % round(100.0 * x / n)


def cmd_report(a):
    path = os.path.join(a.out, "ergebnisse.jsonl")
    recs = [json.loads(l) for l in open(path)]
    fmt_recs = [r for r in recs if r["group"] == "format"]
    gs = [r for r in recs if r["group"] == "gespuer"]
    names = [m for m in MODELS if any(r["model"] == m for r in recs)]
    out = []
    out.append("### Format: gültig beim ersten Mal / nach Reparatur (bis 3 Runden)\n")
    out.append("| Modell | JSON 1. Mal | JSON nach Rep. | OpenUI 1. Mal | OpenUI nach Rep. | JSON Ø Rep. | OpenUI Ø Rep. | Abbrüche |")
    out.append("|---|---|---|---|---|---|---|---|")
    for m in names:
        row = [m]
        reps = []
        errs = 0
        for f in ("json", "openui"):
            rs = [r for r in fmt_recs if r["model"] == m and r["fmt"] == f]
            ok = [r for r in rs if "error" not in r]
            errs += len(rs) - len(ok)
            row += [pct(sum(r["valid_first"] for r in ok), len(ok)), pct(sum(r["valid_final"] for r in ok), len(ok))]
            reps.append("%.1f" % (sum(r["repairs"] for r in ok) / len(ok)) if ok else "–")
        out.append("| %s | %s | %s | %s | %s | %s | %s | %d |" % tuple(row + reps + [errs]))
    out.append("\n### Aufwand je Aufgabe (Mittel über alle Läufe inkl. Reparatur)\n")
    out.append("| Modell | JSON Tokens aus | OpenUI Tokens aus | JSON Sek. | OpenUI Sek. | JSON passt zur Aufgabe | OpenUI passt |")
    out.append("|---|---|---|---|---|---|---|")
    for m in names:
        row = [m]
        for key in ("ct", "secs"):
            for f in ("json", "openui"):
                ok = [r for r in fmt_recs if r["model"] == m and r["fmt"] == f and "error" not in r]
                row.append("%d" % (sum(r[key] for r in ok) / len(ok)) if ok else "–")
        for f in ("json", "openui"):
            ok = [r for r in fmt_recs if r["model"] == m and r["fmt"] == f and "error" not in r and r["valid_final"]]
            row.append(pct(sum(r["fit"] for r in ok), len(ok)))
        out.append("| " + " | ".join(row) + " |")
    out.append("\n### Je Einsatzzweck: gültig nach Reparatur (alle Modelle außer Vergleich)\n")
    out.append("| Nr. | Aufgabe | JSON | OpenUI |")
    out.append("|---|---|---|---|")
    for t in load_tasks(["format"]):
        row = [str(t["nr"]), t["title"]]
        for f in ("json", "openui"):
            ok = [r for r in fmt_recs if r["task"] == t["id"] and r["fmt"] == f and "error" not in r
                  and r["model"] != "sonnet-5.5"]
            row.append(pct(sum(r["valid_final"] for r in ok), len(ok)))
        out.append("| " + " | ".join(row) + " |")
    if gs:
        out.append("\n### Gespür: richtige Wahl Ansicht/Text ohne Hinweis\n")
        out.append("| Modell | JSON richtig | OpenUI richtig | Ansicht nötig, Text geliefert | Text nötig, Ansicht geliefert | Ansichten gültig |")
        out.append("|---|---|---|---|---|---|")
        for m in names:
            row = [m]
            for f in ("json", "openui"):
                ok = [r for r in gs if r["model"] == m and r["fmt"] == f and "error" not in r]
                row.append(pct(sum((r["is_view"] == (r["expect"] == "view")) for r in ok), len(ok)))
            ok = [r for r in gs if r["model"] == m and "error" not in r]
            row.append(str(sum(1 for r in ok if r["expect"] == "view" and not r["is_view"])))
            row.append(str(sum(1 for r in ok if r["expect"] == "text" and r["is_view"])))
            vs = [r for r in ok if r["is_view"]]
            row.append(pct(sum(r["valid_final"] for r in vs), len(vs)))
            out.append("| " + " | ".join(row) + " |")
    # häufigste Fehler
    from collections import Counter
    for f in ("json", "openui"):
        c = Counter()
        for r in fmt_recs:
            if r["fmt"] == f and r["rounds"]:
                for e in r["rounds"][0]["errors"]:
                    c[e.split(" ")[0]] += 1
        out.append("\nHäufigste Fehler beim ersten Mal (%s): %s" % (f, ", ".join("%s %d" % kv for kv in c.most_common(8))))
    print("\n".join(out))


def main():
    ap = argparse.ArgumentParser()
    sp = ap.add_subparsers(dest="cmd", required=True)
    default_out = os.environ.get("ANSICHTEN_OUT", os.path.join(os.environ.get("TMPDIR", "/tmp"), "ansichten_modelltest"))
    r = sp.add_parser("run")
    r.add_argument("--models", default=",".join(MODELS))
    r.add_argument("--formats", default="json,openui")
    r.add_argument("--reps", type=int, default=3)
    r.add_argument("--group", default="format,gespuer")
    r.add_argument("--par", type=int, default=3)
    r.add_argument("--out", default=default_out)
    p = sp.add_parser("report"); p.add_argument("--out", default=default_out)
    p = sp.add_parser("prompt"); p.add_argument("fmt"); p.add_argument("--gespuer", action="store_true")
    p = sp.add_parser("check"); p.add_argument("fmt"); p.add_argument("file")
    a = ap.parse_args()
    if a.cmd == "run": cmd_run(a)
    elif a.cmd == "report": cmd_report(a)
    elif a.cmd == "prompt": print(system_prompt(a.fmt, a.gespuer))
    elif a.cmd == "check":
        errs, info = check(a.fmt, open(a.file).read())
        print("\n".join(errs) or "gültig", info)
        sys.exit(1 if errs else 0)


if __name__ == "__main__":
    main()
