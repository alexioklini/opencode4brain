#!/usr/bin/env python3
"""ansichten.py: views (Ansichten, docs/plan-ansichten.md) – the format of a page, its check
and the check of a run's data file, and the small expression language, checked and evaluated.

A port of setup/board.go (step 4.1) with the same results on the shared cases in
ansichten/test/boards; board.js evaluates the same grammar. Python 3.10+, standard library only.
In addition to Go it reports PII placeholders left standing in a page or a data file
(pii-placeholder).

    python ansichten.py schema
    python ansichten.py check <datei|-> [--data <daten.json>] [--json]
    python ansichten.py check-data <seite> <daten.json> [--json]

Exit codes: 0 valid, 1 problems found, 2 usage error or unreadable file.
"""

from __future__ import annotations

import json
import math
import re
import sys
from decimal import Decimal
from pathlib import Path

BOARD_MAX_PAGE = 64 << 10  # the page without inline rows
BOARD_MAX_INLINE = 200 << 10  # the page with inline rows (views in the chat)
BOARD_MAX_BLOCKS = 40
BOARD_MAX_DATA_BYTES = 5 << 20
BOARD_MAX_ROWS = 50000


# ---------------------------------------------------------------- JSON as Go reads it


class Num:
    """A JSON number kept as its text, like Go's json.Number (decoder with UseNumber)."""

    __slots__ = ("text",)

    def __init__(self, text: str):
        self.text = text

    def __eq__(self, other):
        return isinstance(other, Num) and other.text == self.text

    def __hash__(self):
        return hash(self.text)

    def __repr__(self):
        return "Num(%s)" % self.text


def _reject_constant(name):
    raise ValueError("invalid character %r looking for beginning of value" % name[:1])


_decoder = json.JSONDecoder(parse_int=Num, parse_float=Num, parse_constant=_reject_constant)
_JSON_SPACE = " \t\n\r"


class BoardJSONError(Exception):
    pass


def decode_board_json(raw: bytes):
    """The value of raw with numbers as Num; text after the value is an error (as in Go)."""
    text = raw.decode("utf-8", errors="replace")
    i = 0
    while i < len(text) and text[i] in _JSON_SPACE:
        i += 1
    try:
        value, end = _decoder.raw_decode(text, i)
    except json.JSONDecodeError as err:
        # the text in front of the place too: a column of one long line is not to be counted by hand
        before = " ".join(text[max(0, err.pos - 40):err.pos].split())
        raise BoardJSONError("%s (Zeile %d, Spalte %d%s)" % (err.msg, err.lineno, err.colno, ", hinter »%s«" % before if before else "")) from None
    except (ValueError, RecursionError) as err:
        raise BoardJSONError(str(err)) from None
    rest = go_trim_space(text[end:])
    if rest:
        raise BoardJSONError("nach dem Ende des JSON kommt noch %s" % go_quote(shorten(rest, 20)))
    return value


def go_marshal(v) -> str:
    """json.Marshal of Go: keys sorted, compact, <, > and & escaped, numbers as written."""
    if v is None:
        return "null"
    if v is True:
        return "true"
    if v is False:
        return "false"
    if isinstance(v, Num):
        return v.text
    if isinstance(v, str):
        return _go_string(v)
    if isinstance(v, (int, float)):
        return json.dumps(v)
    if isinstance(v, list):
        return "[" + ",".join(go_marshal(x) for x in v) + "]"
    if isinstance(v, dict):
        return "{" + ",".join(_go_string(k) + ":" + go_marshal(v[k]) for k in sorted(v)) + "}"
    return _go_string(str(v))


def _go_html_escape(s: str) -> str:
    return (s.replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
            .replace("\u2028", "\\u2028").replace("\u2029", "\\u2029"))


def _go_string(s: str) -> str:
    return _go_html_escape(json.dumps(s, ensure_ascii=False))


def go_json_indent(v) -> str:
    """json.MarshalIndent(v, "", "  ") of Go for the plain values the commands print."""
    return _go_html_escape(json.dumps(v, ensure_ascii=False, indent=2, sort_keys=True))


def utf8_len(s: str) -> int:
    return len(s.encode("utf-8", errors="surrogatepass"))


# ---------------------------------------------------------------- Go helpers

_GO_SPACE = set("\t\n\v\f\r \x85\xa0\u1680\u2028\u2029\u202f\u205f\u3000") | {chr(c) for c in range(0x2000, 0x200B)}


def go_is_space(ch: str) -> bool:
    return ch in _GO_SPACE


def go_trim_space(s: str) -> str:
    i, j = 0, len(s)
    while i < j and s[i] in _GO_SPACE:
        i += 1
    while j > i and s[j - 1] in _GO_SPACE:
        j -= 1
    return s[i:j]


def go_quote(s: str) -> str:
    return json.dumps(s, ensure_ascii=False)


def go_fmt(v) -> str:
    """fmt %v for decoded JSON values."""
    if v is None:
        return "<nil>"
    if v is True:
        return "true"
    if v is False:
        return "false"
    if isinstance(v, Num):
        return v.text
    if isinstance(v, str):
        return v
    if isinstance(v, float):
        return expr_text(v)
    if isinstance(v, list):
        return "[" + " ".join(go_fmt(x) for x in v) + "]"
    if isinstance(v, dict):
        return "map[" + " ".join("%s:%s" % (k, go_fmt(v[k])) for k in sorted(v)) + "]"
    return str(v)


_FLOAT_RE = re.compile(r"[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?")
_HEXFLOAT_RE = re.compile(r"[+-]?0[xX](?:[0-9a-fA-F]+\.?[0-9a-fA-F]*|\.[0-9a-fA-F]+)[pP][+-]?[0-9]+")
_SPECIAL_RE = re.compile(r"[+-]?(?:inf|infinity)|nan", re.IGNORECASE)


def _underscore_ok(s: str) -> bool:
    """strconv's rule: an underscore only between digits (or right after a base prefix)."""
    if s[:1] in ("+", "-"):
        s = s[1:]
    saw, i, hexa = "^", 0, False
    if len(s) >= 2 and s[0] == "0" and s[1].lower() in "box":
        i, saw, hexa = 2, "0", s[1].lower() == "x"
    for ch in s[i:]:
        if "0" <= ch <= "9" or (hexa and ch.lower() in "abcdef"):
            saw = "0"
        elif ch == "_":
            if saw != "0":
                return False
            saw = "_"
        else:
            if saw == "_":
                return False
            saw = "!"
    return saw != "_"


def go_parse_float(s: str):
    """strconv.ParseFloat(s, 64): (value, ok). Out of range is not ok (value ±Inf)."""
    if _SPECIAL_RE.fullmatch(s):
        return float(s), True
    if "_" in s:
        if not _underscore_ok(s):
            return 0.0, False
        s = s.replace("_", "")
    if _FLOAT_RE.fullmatch(s):
        f = float(s)
    elif _HEXFLOAT_RE.fullmatch(s):
        try:
            f = float.fromhex(s)
        except OverflowError:
            return (-math.inf if s.startswith("-") else math.inf), False
    else:
        return 0.0, False
    if math.isinf(f):
        return f, False
    return f, True


def go_round(x: float) -> float:
    """math.Round: half away from zero."""
    if math.isnan(x) or math.isinf(x):
        return x
    t = float(math.trunc(x))
    if abs(x - t) >= 0.5:
        t += math.copysign(1.0, x)
    return t if t != 0 else math.copysign(0.0, x)


def go_div(a: float, b: float) -> float:
    if b == 0:
        if a == 0 or math.isnan(a):
            return math.nan
        return math.copysign(math.inf, a) * math.copysign(1.0, b)
    return a / b


def _ldexp(frac: float, exp: int) -> float:
    try:
        return math.ldexp(frac, exp)
    except OverflowError:
        return math.copysign(math.inf, frac)


def go_pow(x: float, y: float) -> float:
    """math.Pow of Go (its own algorithm, not the C library's): integer powers by repeated
    squaring, so rate() gives the same last digits as in Go."""
    if y == 0 or x == 1:
        return 1.0
    if y == 1:
        return x
    if math.isnan(x) or math.isnan(y):
        return math.nan
    if x == 0:
        odd = float(y).is_integer() and abs(y) < 2 ** 53 and int(y) % 2 == 1
        if y < 0:
            if math.isinf(y):
                return math.inf
            return math.copysign(math.inf, x) if odd else math.inf
        return x if odd else 0.0
    if math.isinf(y):
        if x == -1:
            return 1.0
        return 0.0 if (abs(x) < 1) == (y > 0) else math.inf
    if math.isinf(x):
        if x < 0:
            return go_pow(1 / x, -y)  # Pow(-0, -y)
        return 0.0 if y < 0 else math.inf
    if y == 0.5:
        return math.sqrt(x) if x >= 0 else math.nan
    if y == -0.5:
        return 1 / math.sqrt(x) if x > 0 else (math.inf if x == 0 else math.nan)
    yf, yi = math.modf(abs(y))
    if yf != 0 and x < 0:
        return math.nan
    if yi >= 2.0 ** 63:
        if x == -1:
            return 1.0
        return 0.0 if (abs(x) < 1) == (y > 0) else math.inf
    a1, ae = 1.0, 0
    if yf != 0:
        if yf > 0.5:
            yf -= 1
            yi += 1
        a1 = math.exp(yf * math.log(x))
    x1, xe = math.frexp(x)
    i = int(yi)
    while i != 0:
        if xe < -(1 << 12) or (1 << 12) < xe:
            ae += xe
            break
        if i & 1 == 1:
            a1 *= x1
            ae += xe
        x1 *= x1
        xe <<= 1
        if x1 < 0.5:
            x1 += x1
            xe -= 1
        i >>= 1
    if y < 0:
        a1 = 1 / a1
        ae = -ae
    return _ldexp(a1, ae)


def shorten(s: str, n: int) -> str:
    return s if len(s) <= n else s[:n] + "…"


def sorted_keys(m: dict) -> list:
    return sorted(m)


# ---------------------------------------------------------------- blocks

# Field kinds: str, expr, num, int, bool, enum:a|b, dataset, colref (dataset.column, or a column only
# one dataset has), column, sortcol, columns, children, children:<block>, strlist, newid,
# objlist:k1|k2, any, template ({{id}}), ask ({column}).


def bf(name, kind):
    return (name, kind, False)


def bfr(name, kind):
    return (name, kind, True)


BOARD_BLOCKS = [
    {"name": "row", "fields": [bfr("children", "children")], "doc": "Bausteine nebeneinander"},
    {"name": "grid", "fields": [bfr("children", "children"), bf("cols", "int")], "doc": "Raster mit cols Spalten"},
    {"name": "section", "fields": [bfr("title", "str"), bfr("children", "children")], "doc": "Abschnitt mit Titel"},
    {"name": "tabs", "fields": [bfr("tabs", "children:tab")], "doc": "Reiter"},
    {"name": "tab", "only": "tabs", "fields": [bfr("label", "str"), bfr("children", "children")], "doc": "ein Reiter"},
    {"name": "kpi", "fields": [bfr("label", "str"), bfr("value", "expr"), bf("format", "enum:number|money|percent"),
                               bf("tone", "enum:ok|warn|bad|neutral"), bf("compare", "bool")],
     "doc": "Kennzahl; compare=true zeigt die Änderung zum vorigen Lauf"},
    {"name": "light", "fields": [bfr("label", "str"), bfr("value", "expr"), bfr("tone", "enum:ok|warn|bad")], "doc": "Ampel"},
    {"name": "table", "fields": [bfr("data", "dataset"), bf("columns", "columns"), bf("sort", "sortcol"),
                                 bf("total", "columns"), bf("ask", "ask")],
     "doc": "Tabelle; sort = Spalte, mit - davor absteigend; total = Spalten mit Summenzeile; "
            "ask = Frage an dich beim Klick auf eine Zeile, {spalte} wird ersetzt; Spalten vom Typ tone erscheinen als Ampel"},
    {"name": "list", "fields": [bfr("data", "dataset"), bfr("text", "column"), bf("detail", "column")], "doc": "Liste"},
    {"name": "chart", "fields": [bfr("kind", "enum:bar|stacked|line|area|donut"), bfr("title", "str"), bfr("x", "colref"),
                                 bf("agg", "enum:sum|count|avg|min|max"), bf("y", "column"), bf("series", "column")],
     "doc": "Diagramm; gruppiert nach x, rechnet agg über Spalte y (ohne agg: sum mit y, sonst count), series teilt in Reihen"},
    {"name": "text", "fields": [bfr("text", "str")], "doc": "Text mit einfachem Markdown"},
    {"name": "filter", "fields": [bfr("id", "newid"), bfr("label", "str"),
                                  bfr("kind", "enum:choice|daterange|search"), bfr("on", "colref")],
     "doc": "Filter (in filters darf type fehlen); wirkt auf alle Bausteine mit diesem Datensatz"},
    {"name": "input", "fields": [bfr("id", "newid"), bfr("label", "str"),
                                 bfr("kind", "enum:text|number|money|percent|date|choice|check|slider"), bf("value", "any"),
                                 bf("options", "strlist"), bf("min", "num"), bf("max", "num"), bf("step", "num"), bf("hint", "str")],
     "doc": "Eingabefeld; value = Vorbelegung, options bei choice, min und max bei slider"},
    {"name": "edittable", "fields": [bfr("id", "newid"), bfr("data", "dataset"), bfr("edit", "columns"),
                                     bf("flag", "column"), bf("note", "column")],
     "doc": "bearbeitbare Tabelle; edit = änderbare Spalten, flag = bool-Spalte für unsichere Zeilen, note = Hinweisspalte"},
    {"name": "steps", "fields": [bfr("steps", "children:step")], "doc": "Schrittfolge (einer nach dem anderen)"},
    {"name": "step", "only": "steps", "fields": [bfr("title", "str"), bfr("children", "children")], "doc": "ein Schritt"},
    {"name": "checklist", "fields": [bfr("id", "newid"), bfr("items", "strlist")],
     "doc": "Schrittliste zum Abwählen, alle zunächst angehakt"},
    {"name": "buttons", "fields": [bfr("buttons", "children:button")], "doc": "Abschlussknöpfe"},
    {"name": "button", "only": "buttons", "fields": [bfr("label", "str"), bfr("action", "enum:send|cancel")],
     "doc": "Knopf; send schickt alle Eingaben als Nachricht an dich"},
    {"name": "source", "fields": [bfr("doc", "str"), bfr("page", "int"), bf("quote", "str")],
     "doc": "Fundstelle, öffnet das Dokument auf der Seite"},
    {"name": "diff", "fields": [bfr("left", "str"), bfr("right", "str"), bfr("items", "objlist:topic|left|right|changed|page")],
     "doc": "Gegenüberstellung; items: {topic, left, right, changed (bool), page}"},
    {"name": "quiz", "fields": [bfr("question", "str"), bfr("options", "strlist"), bfr("answer", "int"), bf("explain", "str")],
     "doc": "Frage mit Antworten; answer = Nummer der richtigen Antwort ab 0"},
    {"name": "letter", "fields": [bfr("title", "str"), bfr("body", "template")], "doc": "Briefvorschau; {{id}} setzt eine Eingabe ein"},
]

BOARD_BLOCK_BY_NAME = {b["name"]: b for b in BOARD_BLOCKS}

# Column types. Numbers in money and percent are plain numbers (12.5 is 12,5 %); date is JJJJ-MM-TT,
# month JJJJ-MM, tone ok|warn|bad; mail and termin hold the id of brain-mail (mail-kalender) – the
# table shows a button that opens it in the user's mail program.
BOARD_TYPES = ["text", "number", "money", "percent", "date", "month", "datetime", "bool", "tone", "mail", "termin"]

# The ids of brain-mail: Outlook's hex EntryID, a1./g1. + base64url, EventKit's <uuid>:<uid>.
_MAIL_ID_RE = re.compile(r"[A-Za-z0-9._:@/+=%-]{1,2048}")

# A placeholder of the PII protection, e.g. [[PERSON_1]], [[IBAN_3]] or [[EMAIL_ADDRESS_2v2]].
PLACEHOLDER_RE = re.compile(r"\[\[[A-Z][A-Z_]*_[0-9]+(?:v[0-9]+)?\]\]")


class Problem:
    __slots__ = ("code", "detail", "at")

    def __init__(self, code, detail="", at=""):
        self.code, self.detail, self.at = code, detail, at

    def __str__(self):
        s = self.code
        if self.detail:
            s += " " + self.detail
        if self.at:
            s += " (" + self.at + ")"
        return s

    def as_dict(self):
        return {"code": self.code, "detail": self.detail, "at": self.at}

    def __repr__(self):
        return "Problem(%s)" % self


class Info:
    """What a page declares: datasets with their columns, which bring rows inline, the blocks."""

    def __init__(self):
        self.datasets: dict[str, dict[str, str]] = {}
        self.inline: dict[str, bool] = {}
        self.rows: dict[str, list] = {}  # the inline rows
        self.blocks = 0
        self.types: list[str] = []

    def as_dict(self):
        return {"datasets": self.datasets, "inline": sorted(self.inline), "blocks": self.blocks, "types": self.types}


def _is_name(s) -> bool:
    """^[\\p{L}_][\\p{L}\\p{N}_]*$"""
    return (isinstance(s, str) and s != "" and (s[0] == "_" or s[0].isalpha())
            and all(ch == "_" or ch.isalpha() or ch.isnumeric() for ch in s))


def _is_column_name(s) -> bool:
    """^[\\p{L}\\p{N}_]+$"""
    return isinstance(s, str) and s != "" and all(ch == "_" or ch.isalpha() or ch.isnumeric() for ch in s)


def _is_int(v) -> bool:
    if not isinstance(v, Num) or not re.fullmatch(r"-?[0-9]+", v.text):
        return False
    return -(1 << 63) <= int(v.text) < (1 << 63)


TEMPLATE_RE = re.compile(r"\{\{[\t\n\f\r ]*([^{}]*?)[\t\n\f\r ]*\}\}")
ASK_RE = re.compile(r"\{([^{}]+)\}")


class Checker:
    def __init__(self):
        self.info = Info()
        self.ids: dict[str, str] = {}
        self.filter_on: dict[str, str] = {}  # filter id -> its column: the same filter may stand twice
        self.problems: list[Problem] = []

    def add(self, code, at, detail=""):
        self.problems.append(Problem(code, detail, at))

    # -- data

    def check_data(self, v):
        if v is None:
            return
        if not isinstance(v, dict):
            self.add("type-mismatch", "data", "Objekt erwartet")
            return
        for name in sorted_keys(v):
            at = "data." + name
            if not _is_name(name):
                self.add("bad-name", at, "Datensatz %s: nur Buchstaben, Ziffern und _" % go_quote(name))
            ds = v[name]
            if not isinstance(ds, dict):
                self.add("type-mismatch", at, "Objekt mit columns erwartet")
                continue
            for k in sorted_keys(ds):
                if k not in ("columns", "rows"):
                    self.add("unknown-field", at, k)
            cols = ds.get("columns")
            if not isinstance(cols, dict) or len(cols) == 0:
                self.add("missing-required", at, "columns")
                continue
            types = {}
            for col in sorted_keys(cols):
                t = cols[col] if isinstance(cols[col], str) else ""
                if t not in BOARD_TYPES:
                    self.add("unknown-type", at + ".columns." + col, "%s; erlaubt: %s" % (go_fmt(cols[col]), ", ".join(BOARD_TYPES)))
                if not _is_column_name(col):
                    self.add("bad-name", at + ".columns." + col, "Spalte %s: nur Buchstaben, Ziffern und _" % go_quote(col))
                types[col] = t
            self.info.datasets[name] = types
            if "rows" in ds:
                self.info.inline[name] = True
                found = check_rows(name, types, ds["rows"], at + ".rows")
                self.problems.extend(found)
                if not found:
                    self.info.rows[name] = ds["rows"]

    # -- placeholders (not in Go)

    def placeholders(self, v, at):
        self.problems.extend(find_placeholders(v, at))

    # -- ids

    def collect_ids(self, v, at, implied):
        if isinstance(v, list):
            for i, x in enumerate(v):
                self.collect_ids(x, "%s[%d]" % (at, i), implied)
            return
        if not isinstance(v, dict):
            return
        name = v.get("type") if isinstance(v.get("type"), str) else ""
        if name == "":
            name = implied
        b = BOARD_BLOCK_BY_NAME.get(name)
        if b is None:
            return
        for fname, kind, _ in b["fields"]:
            if kind != "newid":
                continue
            ident = v.get(fname)
            if isinstance(ident, str) and ident != "":
                dup = ident in self.ids
                if dup and not (name == "filter" and self.filter_on.get(ident, "") == go_fmt(v.get("on"))):
                    self.add("duplicate-id", at + ".id", "%s gibt es schon (%s)" % (ident, self.ids[ident]))
                elif not dup:
                    self.ids[ident] = at
                    if name == "filter":
                        self.filter_on[ident] = go_fmt(v.get("on"))
        for fname, kind, _ in b["fields"]:
            if kind.startswith("children"):
                want = kind.split(":", 1)[1] if ":" in kind else ""
                self.collect_ids(v.get(fname), at + "." + fname, want)

    # -- blocks

    def block(self, v, at, parent, implied):
        if not isinstance(v, dict):
            self.add("type-mismatch", at, "Baustein muss ein Objekt sein")
            return
        name = implied
        if "type" in v:
            if not isinstance(v["type"], str):
                self.add("type-mismatch", at + ".type", "Text erwartet")
                return
            name = v["type"]
        if name == "":
            self.add("missing-type", at, "Baustein ohne type")
            return
        spec = BOARD_BLOCK_BY_NAME.get(name)
        if spec is None:
            self.add("unknown-block", at, name)
            return
        if implied != "" and name != implied:
            self.add("misplaced", at, "hier ist nur %s erlaubt, nicht %s" % (implied, name))
            return
        only = spec.get("only", "")
        if only and parent != only:
            self.add("misplaced", at, "%s steht nur in %s" % (name, only))
        self.info.blocks += 1
        self.info.types.append(name)
        known = {"type"} | {f[0] for f in spec["fields"]}
        for k in sorted_keys(v):
            if k not in known:
                self.add("unknown-field", at, "%s.%s" % (name, k))
        ds = [""]
        for field in spec["fields"]:
            fname, _, required = field
            val = v.get(fname)
            if val is None:
                if required:
                    self.add("missing-required", at, "%s.%s" % (name, fname))
                continue
            self.value(name, field, val, at + "." + fname, ds)
        self.block_rules(name, v, at)

    def block_rules(self, name, b, at):
        """What single fields cannot say."""
        if name == "input":
            kind = b.get("kind") if isinstance(b.get("kind"), str) else ""
            opts = b.get("options") if isinstance(b.get("options"), list) else []
            if kind == "choice" and len(opts) == 0:
                self.add("missing-required", at, "input.options bei kind choice")
            if kind == "slider" and (b.get("min") is None or b.get("max") is None):
                self.add("missing-required", at, "input.min und input.max bei kind slider")
        elif name == "quiz":
            opts = b.get("options") if isinstance(b.get("options"), list) else []
            n = b.get("answer")
            if isinstance(n, Num) and len(opts) > 0 and _is_int(n):
                i = int(n.text)
                if i < 0 or i >= len(opts):
                    self.add("bad-value", at + ".answer", "answer %d, es gibt %d Antworten (ab 0 gezählt)" % (i, len(opts)))
        elif name == "chart":
            agg = b.get("agg") if isinstance(b.get("agg"), str) else ""
            if b.get("y") is None and agg != "" and agg != "count":
                self.add("missing-required", at, "chart.y bei agg %s" % agg)
            if b.get("y") is None and agg == "":
                self.chart_of_ones(b, at)

    def chart_of_ones(self, b, at):
        """No y: the rows are counted. When every row has its own x, each bar is 1 and the numbers
        beside it are not shown (Canto, 2026-12-25: turnover per month, all bars alike)."""
        def split(ref):
            if not isinstance(ref, str):
                return "", ""
            if "." not in ref:
                having = [d for d, cols in self.info.datasets.items() if ref in cols]
                return (having[0], ref) if len(having) == 1 else ("", "")
            return tuple(ref.split(".", 1))
        ds, x = split(b.get("x"))
        series = b.get("series")
        by = [x] if series is None else [x, series.split(".")[-1] if isinstance(series, str) else ""]
        types, rows = self.info.datasets.get(ds, {}), self.info.rows.get(ds, [])
        numbers = [c for c, t in types.items() if t in ("number", "money", "percent") and c not in by]
        keys = {tuple(str(row.get(c)) for c in by) for row in rows}
        if numbers and len(rows) > 1 and len(keys) == len(rows):
            self.add("missing-required", at, "chart.y (Spalte mit Zahlen: %s); ohne y zählt chart die Zeilen, hier überall 1. Zählen gewollt: agg count" % ", ".join(numbers))

    def value(self, block, field, v, at, ds):
        fname, kind, _ = field
        full = block + "." + fname
        if kind == "str":
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: Text erwartet" % full)
        elif kind == "expr":
            self.check_expr_value(v, at)
        elif kind == "num":
            if not isinstance(v, Num):
                self.add("type-mismatch", at, "%s: Zahl erwartet" % full)
        elif kind == "int":
            if not _is_int(v):
                self.add("type-mismatch", at, "%s: ganze Zahl erwartet" % full)
        elif kind == "bool":
            if not isinstance(v, bool):
                self.add("type-mismatch", at, "%s: true oder false erwartet" % full)
        elif kind == "any":
            if isinstance(v, (list, dict)):
                self.add("type-mismatch", at, "%s: einzelner Wert erwartet" % full)
        elif kind.startswith("enum:"):
            allowed = kind[5:].split("|")
            s = v if isinstance(v, str) else ""
            if s not in allowed:
                self.add("bad-enum", at, "%s=%s; erlaubt: %s" % (full, go_fmt(v), ", ".join(allowed)))
        elif kind == "dataset":
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: Name eines Datensatzes erwartet" % full)
            elif v not in self.info.datasets:
                self.add("unknown-dataset", at, v)
            else:
                ds[0] = v
        elif kind == "colref":
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: datensatz.spalte erwartet" % full)
                return
            d, _, ok = self.column(v, "", at)
            if ok:
                ds[0] = d
        elif kind in ("column", "sortcol"):
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: Spalte erwartet" % full)
                return
            s = v[1:] if kind == "sortcol" and v.startswith("-") else v
            self.column(s, ds[0], at)
        elif kind == "columns":
            if not isinstance(v, list):
                self.add("type-mismatch", at, "%s: Liste von Spalten erwartet" % full)
                return
            for i, x in enumerate(v):
                place = "%s[%d]" % (at, i)
                if not isinstance(x, str):
                    self.add("type-mismatch", place, "%s: Spalte erwartet" % full)
                    continue
                self.column(x, ds[0], place)
        elif kind.startswith("children"):
            if not isinstance(v, list):
                self.add("type-mismatch", at, "%s: Liste von Bausteinen erwartet" % full)
                return
            want = kind.split(":", 1)[1] if ":" in kind else ""
            for i, x in enumerate(v):
                self.block(x, "%s[%d]" % (at, i), block, want)
        elif kind == "strlist":
            if not isinstance(v, list) or len(v) == 0:
                self.add("type-mismatch", at, "%s: Liste von Texten erwartet" % full)
                return
            for x in v:
                if not isinstance(x, (str, Num)):
                    self.add("type-mismatch", at, "%s: Liste von Texten erwartet" % full)
                    return
        elif kind == "newid":
            if not _is_name(v):
                self.add("bad-id", at, "%s: nur Buchstaben, Ziffern und _" % go_fmt(v))
        elif kind.startswith("objlist:"):
            keys = kind[8:].split("|")
            if not isinstance(v, list):
                self.add("type-mismatch", at, "%s: Liste von Objekten erwartet" % full)
                return
            for i, x in enumerate(v):
                place = "%s[%d]" % (at, i)
                if not isinstance(x, dict):
                    self.add("type-mismatch", place, "Objekt erwartet")
                    continue
                for k in sorted_keys(x):
                    if k not in keys:
                        self.add("unknown-field", place, "%s; erlaubt: %s" % (k, ", ".join(keys)))
        elif kind == "template":
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: Text erwartet" % full)
                return
            for m in TEMPLATE_RE.finditer(v):
                ident = go_trim_space(m.group(1))
                if ident.startswith("$"):
                    ident = ident[1:]
                if ident not in self.ids:
                    self.add("unknown-input", at, "{{%s}}" % m.group(1))
        elif kind == "ask":
            if not isinstance(v, str):
                self.add("type-mismatch", at, "%s: Text erwartet" % full)
                return
            for m in ASK_RE.finditer(TEMPLATE_RE.sub("", v)):
                self.column(go_trim_space(m.group(1)), ds[0], at)

    def column(self, s, ds, at):
        """dataset.column, or a column of the block's dataset, or a column only one dataset has."""
        if "." in s:
            d, col = s.split(".", 1)
            cols = self.info.datasets.get(d)
            if cols is None:
                self.add("unknown-dataset", at, d)
            elif ds != "" and d != ds:
                self.add("unknown-column", at, "%s; der Baustein zeigt %s" % (s, ds))
            elif cols.get(col, "") == "":
                self.add("unknown-column", at, s)
            else:
                return d, col, True
            return "", "", False
        if ds != "":
            if self.info.datasets.get(ds, {}).get(s, "") == "":
                self.add("unknown-column", at, "%s.%s" % (ds, s))
                return "", "", False
            return ds, s, True
        found = sorted(d for d, cols in self.info.datasets.items() if cols.get(s, "") != "")
        if len(found) == 1:
            return found[0], s, True
        if not found:
            self.add("unknown-column", at, s)
        else:
            self.add("ambiguous-column", at, "%s gibt es in %s; bitte datensatz.spalte" % (s, " und ".join(found)))
        return "", "", False

    def check_expr_value(self, v, at):
        if isinstance(v, Num):
            return
        if isinstance(v, str):
            try:
                e = parse_expr(v)
            except ExprError as err:
                self.add("bad-expression", at, "%s: %s" % (shorten(v, 60), err))
                return
            self.check_expr(e, "", at)
            return
        self.add("type-mismatch", at, "Ausdruck erwartet")

    def check_expr(self, e, row, at):
        """Functions, numbers of arguments, datasets, columns and inputs. row: the dataset whose
        columns stand bare inside a condition."""
        op = e.op
        if op in ("num", "str"):
            return
        if op == "var":
            if e.text not in self.ids:
                self.add("unknown-input", at, "$" + e.text)
            return
        if op == "name":
            if e.text in ("true", "false"):
                return
            dotted = "." in e.text
            d, col = e.text.split(".", 1) if dotted else (e.text, "")
            if dotted and row != "" and d == row:
                if self.info.datasets.get(d, {}).get(col, "") == "":
                    self.add("unknown-column", at, e.text)
            elif dotted:
                if d not in self.info.datasets:
                    self.add("unknown-dataset", at, d)
                elif self.info.datasets[d].get(col, "") == "":
                    self.add("unknown-column", at, e.text)
            elif row != "" and self.info.datasets.get(row, {}).get(e.text, "") != "":
                pass
            elif row != "":
                self.add("unknown-column", at, "%s.%s" % (row, e.text))
            elif e.text in self.info.datasets:
                self.add("dataset-outside-aggregate", at, "%s ist ein Datensatz; count(%s) zählt die Zeilen" % (e.text, e.text))
            else:
                self.add("unknown-name", at, e.text)
            return
        if op == "call":
            n = EXPR_FUNCS.get(e.text)
            if n is None:
                self.add("unknown-function", at, "%s; erlaubt: count, sum, avg, min, max, share, round, rate, pow, if" % e.text)
                return
            if len(e.args) < n[0] or len(e.args) > n[1]:
                self.add("bad-args", at, "%s mit %d Argumenten" % (e.text, len(e.args)))
                return
            if e.text not in EXPR_AGGS:
                for a in e.args:
                    self.check_expr(a, row, at)
                return
            first = e.args[0]
            if first.op != "name":
                self.add("bad-args", at, "%s erwartet zuerst einen Datensatz" % e.text)
                return
            dotted = "." in first.text
            d, col = first.text.split(".", 1) if dotted else (first.text, "")
            if d not in self.info.datasets:
                self.add("unknown-dataset", at, d)
                return
            if dotted and self.info.datasets[d].get(col, "") == "":
                self.add("unknown-column", at, first.text)
            if not dotted and e.text not in ("count", "share"):
                self.add("bad-args", at, "%s braucht datensatz.spalte, z. B. %s(%s.betrag)" % (e.text, e.text, d))
            if len(e.args) == 2:
                self.check_expr(e.args[1], d, at)
            return
        for a in e.args:
            self.check_expr(a, row, at)


def find_placeholders(v, at) -> list[Problem]:
    """A placeholder still standing in a text was not copied exactly by the model and so not
    turned back into the real value."""
    out: list[Problem] = []
    if isinstance(v, str):
        found = [m.group(0) for m in PLACEHOLDER_RE.finditer(v)]
        if found:
            out.append(Problem("pii-placeholder", ", ".join(found), at))
    elif isinstance(v, dict):
        for k in sorted_keys(v):
            out.extend(find_placeholders(v[k], at + "." + k if at else k))
    elif isinstance(v, list):
        for i, x in enumerate(v):
            out.extend(find_placeholders(x, "%s[%d]" % (at, i)))
    return out


def page_size(doc: dict) -> int:
    """The page without its inline rows, as Go's json.Marshal writes it."""
    cp = dict(doc)
    data = doc.get("data")
    if isinstance(data, dict):
        cp["data"] = {name: {"columns": ds.get("columns")} for name, ds in data.items() if isinstance(ds, dict)}
    return utf8_len(go_marshal(cp))


def check_board(raw: bytes) -> tuple[Info, list[Problem]]:
    """Checks a page. No problems: the page can be drawn (with valid data)."""
    c = Checker()
    if len(raw) > BOARD_MAX_INLINE:
        c.add("too-large", "", "Seite hat %d KB, erlaubt sind %d KB" % (len(raw) >> 10, BOARD_MAX_INLINE >> 10))
        return c.info, c.problems
    try:
        v = decode_board_json(raw)
    except BoardJSONError as err:
        c.add("json-syntax", "", str(err))
        return c.info, c.problems
    if not isinstance(v, dict):
        c.add("type-mismatch", "", "oberste Ebene muss ein Objekt sein")
        return c.info, c.problems
    doc = v
    for k in sorted_keys(doc):
        if k not in ("board", "title", "data", "filters", "layout"):
            c.add("unknown-field", "", "%s auf oberster Ebene" % k)
    version = doc.get("board")
    if not isinstance(version, Num) or version.text != "1":
        c.add("bad-version", "board", "board muss 1 sein")
    title = doc.get("title")
    if not isinstance(title, str) or go_trim_space(title) == "":
        c.add("missing-required", "title", "title")
    c.check_data(doc.get("data"))
    c.placeholders(doc, "")
    if page_size(doc) > BOARD_MAX_PAGE:
        c.add("too-large", "", "Seite ohne Datenzeilen über %d KB" % (BOARD_MAX_PAGE >> 10))
    c.collect_ids(doc.get("filters"), "filters", "filter")
    c.collect_ids(doc.get("layout"), "layout", "")
    filters = doc.get("filters")
    if isinstance(filters, list):
        for i, f in enumerate(filters):
            c.block(f, "filters[%d]" % i, "filters", "filter")
    elif filters is not None:
        c.add("type-mismatch", "filters", "Liste erwartet")
    layout = doc.get("layout")
    if isinstance(layout, list):
        if len(layout) == 0:
            c.add("missing-required", "layout", "layout ist leer")
        for i, b in enumerate(layout):
            c.block(b, "layout[%d]" % i, "", "")
    elif layout is None:
        c.add("missing-required", "layout", "layout")
    else:
        c.add("type-mismatch", "layout", "Liste erwartet")
    if c.info.blocks > BOARD_MAX_BLOCKS:
        c.add("too-many-blocks", "", "%d Bausteine, erlaubt sind %d" % (c.info.blocks, BOARD_MAX_BLOCKS))
    return c.info, c.problems


# ---------------------------------------------------------------- rows

_DATE_RE = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
_MONTH_RE = re.compile(r"[0-9]{4}-[0-9]{2}")
_DATETIME_RE = re.compile(r"([0-9]{4}-[0-9]{2}-[0-9]{2})[T ][0-9]{2}:[0-9]{2}")


def valid_date(s: str) -> bool:
    """time.Parse("2006-01-02", s) for a string that already looks like JJJJ-MM-TT."""
    try:
        y, m, d = int(s[0:4]), int(s[5:7]), int(s[8:10])
    except ValueError:
        return False
    if not 1 <= m <= 12:
        return False
    leap = y % 4 == 0 and (y % 100 != 0 or y % 400 == 0)
    days = [31, 29 if leap else 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1]
    return 1 <= d <= days


def value_fits(t: str, v) -> bool:
    """Does a cell fit the column type? Empty cells (null) always fit."""
    if v is None:
        return True
    s = v if isinstance(v, str) else None
    if t in ("number", "money", "percent"):
        return isinstance(v, Num)
    if t == "bool":
        return isinstance(v, bool)
    if t == "date":
        return s is not None and _DATE_RE.fullmatch(s) is not None and valid_date(s)
    if t == "month":
        return s is not None and _MONTH_RE.fullmatch(s) is not None and valid_date(s + "-01")
    if t == "datetime":
        m = _DATETIME_RE.match(s) if s is not None else None
        return m is not None and valid_date(m.group(1))
    if t == "tone":
        return s in ("ok", "warn", "bad")
    if t in ("mail", "termin"):
        return s is not None and _MAIL_ID_RE.fullmatch(s) is not None
    if t == "text":
        return s is not None or isinstance(v, Num)
    return True


TYPE_HINT = {
    "number": "Zahl", "money": "Zahl", "percent": "Zahl (12.5 für 12,5 %)", "bool": "true oder false",
    "date": "JJJJ-MM-TT", "month": "JJJJ-MM", "datetime": "JJJJ-MM-TTThh:mm", "tone": "ok, warn oder bad", "text": "Text",
    "mail": "id aus mail suchen", "termin": "id aus kalender termine",
}


def check_rows(name: str, types: dict, v, at: str) -> list[Problem]:
    """The rows of one dataset; reports the first wrong cell only."""
    if not isinstance(v, list):
        return [Problem("type-mismatch", "Liste von Zeilen erwartet", at)]
    if len(v) > BOARD_MAX_ROWS:
        return [Problem("too-many-rows", "%s hat %d Zeilen, erlaubt sind %d" % (name, len(v), BOARD_MAX_ROWS), at)]
    for i, row in enumerate(v):
        place = "%s[%d]" % (at, i)
        if not isinstance(row, dict):
            return [Problem("type-mismatch", "Zeile muss ein Objekt sein", place)]
        for k in sorted_keys(row):
            if k not in types:
                return [Problem("unknown-column", name + "." + k, place)]
            t = types[k]
            if not value_fits(t, row[k]):
                return [Problem("bad-value", "%s.%s=%s; erwartet %s" % (name, k, go_fmt(row[k]), TYPE_HINT.get(t, "")), place)]
    return []


def check_board_data(info: Info, raw: bytes) -> list[Problem]:
    """The data file of a run against its page: an object with the rows of each dataset
    ({"antraege": [...]} or {"antraege": {"rows": [...]}}). Every dataset of the page without
    inline rows must be there. Placeholders left in it count as problems too (not in Go)."""
    if len(raw) > BOARD_MAX_DATA_BYTES:
        return [Problem("too-large", "Datendatei hat %d MB, erlaubt sind %d MB" % (len(raw) >> 20, BOARD_MAX_DATA_BYTES >> 20))]
    try:
        v = decode_board_json(raw)
    except BoardJSONError as err:
        return [Problem("json-syntax", str(err))]
    if not isinstance(v, dict):
        return [Problem("type-mismatch", "Datendatei muss ein Objekt sein")]
    problems: list[Problem] = []
    for name in sorted_keys(v):
        types = info.datasets.get(name)
        if types is None:
            problems.append(Problem("unknown-dataset", name, name))
            continue
        rows = v[name]
        if isinstance(rows, dict):
            rows = rows.get("rows")
        problems.extend(check_rows(name, types, rows, name))
    for name in sorted(info.datasets):
        if name not in v and not info.inline.get(name):
            problems.append(Problem("missing-dataset", name))
    problems.extend(find_placeholders(v, ""))
    return problems


def extract_board(text: bytes) -> bytes:
    """The page from a reply: the first ```brain-ansicht block, or the whole text."""
    mark = b"```brain-ansicht"
    i = text.find(mark)
    if i < 0:
        return text
    rest = text[i + len(mark):]
    nl = rest.find(b"\n")
    if nl >= 0:
        rest = rest[nl + 1:]
    end = rest.find(b"\n```")
    if end >= 0:
        rest = rest[:end]
    return rest


# ---------------------------------------------------------------- expressions
#
# count(ds[, bedingung]), sum|avg|min|max(ds.spalte[, bedingung]), share(ds, bedingung),
# round(x[, stellen]), rate(zins_prozent_jahr, monate, betrag), pow(a, b), if(bedingung, a, b);
# numbers, 'text', $id, true/false, + - * /, = == != < > <= >=, and, or, brackets. In a condition,
# columns of the dataset stand without it. Nothing else.

EXPR_FUNCS = {"count": (1, 2), "sum": (1, 2), "avg": (1, 2), "min": (1, 2), "max": (1, 2), "share": (2, 2),
              "round": (1, 2), "rate": (3, 3), "pow": (2, 2), "if": (3, 3)}
EXPR_AGGS = {"count", "sum", "avg", "min", "max", "share"}


class ExprError(Exception):
    pass


class Node:
    __slots__ = ("op", "num", "text", "args")

    def __init__(self, op, num=0.0, text="", args=None):
        self.op, self.num, self.text, self.args = op, num, text, args or []


def _is_name_start(ch: str) -> bool:
    return ch == "_" or ch.isalpha()


def _is_word(ch: str) -> bool:
    return _is_name_start(ch) or ch.isdecimal()


def lex_expr(s: str) -> list:
    toks = []
    r = s
    i, n = 0, len(r)
    while i < n:
        ch = r[i]
        if go_is_space(ch):
            i += 1
        elif "0" <= ch <= "9":
            j = i
            while j < n and "0" <= r[j] <= "9":
                j += 1
            if j + 1 < n and r[j] == "." and "0" <= r[j + 1] <= "9":
                j += 1
                while j < n and "0" <= r[j] <= "9":
                    j += 1
            toks.append(("num", r[i:j], float(r[i:j])))
            i = j
        elif ch == "'":
            out = []
            j = i + 1
            while j < n and r[j] != "'":
                if r[j] == "\\" and j + 1 < n:
                    j += 1
                out.append(r[j])
                j += 1
            if j >= n:
                raise ExprError("Text ohne schließendes '")
            toks.append(("str", "".join(out), 0.0))
            i = j + 1
        elif ch == "$" or _is_name_start(ch):
            j = i + 1 if ch == "$" else i
            start = j
            while j < n and _is_word(r[j]):
                j += 1
            if j == start:
                raise ExprError("Name nach $ fehlt")
            if ch != "$" and j + 1 < n and r[j] == "." and _is_word(r[j + 1]):
                j += 1
                while j < n and _is_word(r[j]):
                    j += 1
            toks.append(("var" if ch == "$" else "name", r[start:j], 0.0))
            i = j
        else:
            two = r[i:i + 2] if i + 1 < n else ""
            if two in ("<=", ">=", "!=", "=="):
                toks.append(("op", two, 0.0))
                i += 2
            elif ch in "+-*/(),=<>":
                toks.append(("op", ch, 0.0))
                i += 1
            else:
                raise ExprError("Zeichen %s ist nicht erlaubt" % go_quote(ch))
    toks.append(("end", "", 0.0))
    return toks


class _Parser:
    def __init__(self, toks):
        self.toks, self.i = toks, 0

    def peek(self):
        return self.toks[self.i]

    def is_op(self, s):
        t = self.peek()
        return t[0] == "op" and t[1] == s

    def is_word(self, s):
        t = self.peek()
        return t[0] == "name" and t[1] == s

    def describe(self):
        t = self.peek()
        return "Ende" if t[0] == "end" else "»" + t[1] + "«"

    def expect(self, s):
        if not self.is_op(s):
            raise ExprError("%s erwartet, gefunden %s" % (s, self.describe()))
        self.i += 1

    def or_(self):
        left = self.and_()
        while self.is_word("or"):
            self.i += 1
            left = Node("or", args=[left, self.and_()])
        return left

    def and_(self):
        left = self.cmp()
        while self.is_word("and"):
            self.i += 1
            left = Node("and", args=[left, self.cmp()])
        return left

    def cmp(self):
        left = self.add()
        t = self.peek()
        if t[0] == "op" and t[1] in ("=", "==", "!=", "<", ">", "<=", ">="):
            self.i += 1
            right = self.add()
            return Node("=" if t[1] == "==" else t[1], args=[left, right])
        return left

    def add(self):
        left = self.mul()
        while self.is_op("+") or self.is_op("-"):
            op = self.peek()[1]
            self.i += 1
            left = Node(op, args=[left, self.mul()])
        return left

    def mul(self):
        left = self.unary()
        while self.is_op("*") or self.is_op("/"):
            op = self.peek()[1]
            self.i += 1
            left = Node(op, args=[left, self.unary()])
        return left

    def unary(self):
        if self.is_op("-"):
            self.i += 1
            return Node("neg", args=[self.unary()])
        return self.primary()

    def primary(self):
        kind, text, num = self.peek()
        if kind == "num":
            self.i += 1
            return Node("num", num=num)
        if kind == "str":
            self.i += 1
            return Node("str", text=text)
        if kind == "var":
            self.i += 1
            return Node("var", text=text)
        if kind == "name":
            if text in ("and", "or"):
                raise ExprError("unerwartet »%s«" % text)
            self.i += 1
            if not self.is_op("("):
                return Node("name", text=text)
            self.i += 1
            call = Node("call", text=text)
            if not self.is_op(")"):
                while True:
                    call.args.append(self.or_())
                    if not self.is_op(","):
                        break
                    self.i += 1
            self.expect(")")
            return call
        if kind == "op" and text == "(":
            self.i += 1
            e = self.or_()
            self.expect(")")
            return e
        raise ExprError("unerwartet %s" % self.describe())


def parse_expr(s: str) -> Node:
    """Parses an expression; the check of names comes after (Checker.check_expr)."""
    if go_trim_space(s) == "":
        raise ExprError("leer")
    p = _Parser(lex_expr(s))
    try:
        e = p.or_()
    except RecursionError:
        raise ExprError("zu tief verschachtelt") from None
    if p.peek()[0] != "end":
        raise ExprError("unerwartet %s" % p.describe())
    return e


# ---------------------------------------------------------------- evaluation


class Env:
    """What an expression sees: the rows of each dataset (after the filters) and the values of
    inputs and filters by id."""

    def __init__(self, rows=None, inputs=None):
        self.rows = rows or {}
        self.inputs = inputs or {}


def expr_value(v):
    """Numbers become float; null stays None."""
    if isinstance(v, bool):
        return v
    if isinstance(v, Num):
        f, ok = go_parse_float(v.text)
        return f if ok else None
    if isinstance(v, (int, float)):
        return float(v)
    return v


def expr_num(v):
    """(value, ok) as Go's exprNum."""
    x = expr_value(v)
    if isinstance(x, bool):
        return 0.0, False
    if isinstance(x, float):
        return x, not (math.isnan(x) or math.isinf(x))
    if isinstance(x, str):
        return go_parse_float(go_trim_space(x))
    return 0.0, False


def expr_true(v) -> bool:
    x = expr_value(v)
    if isinstance(x, bool):
        return x
    if isinstance(x, float):
        return x != 0
    if isinstance(x, str):
        return x != ""
    return False


def expr_text(v) -> str:
    x = expr_value(v)
    if x is None:
        return ""
    if isinstance(x, str):
        return x
    if isinstance(x, bool):
        return "true" if x else "false"
    if isinstance(x, float):
        if math.isnan(x):
            return "NaN"
        if math.isinf(x):
            return "+Inf" if x > 0 else "-Inf"
        s = format(Decimal(repr(x)), "f")
        if "." in s:
            s = s.rstrip("0").rstrip(".")
        return s
    return go_fmt(v)


def _cmp(a, b) -> int:
    return -1 if a < b else (1 if a > b else 0)


def expr_compare(op, left, right) -> bool:
    """Numbers as numbers (a text that is a number counts as one), texts and dates as text, None
    equals only None."""
    left, right = expr_value(left), expr_value(right)
    if left is None or right is None:
        if op == "=":
            return left is None and right is None
        if op == "!=":
            return (left is None) != (right is None)
        return False
    a, ok1 = expr_num(left)
    b, ok2 = expr_num(right)
    lb, rb = isinstance(left, bool), isinstance(right, bool)
    if lb or rb:
        if op not in ("=", "!="):
            return False
        eq = expr_true(left) == expr_true(right) and lb == rb
        return eq == (op == "=")
    if ok1 and ok2:
        c = _cmp(a, b)
    else:
        c = _cmp(expr_text(left), expr_text(right))
    return {"=": c == 0, "!=": c != 0, "<": c < 0, ">": c > 0, "<=": c <= 0}.get(op, c >= 0)


def round_half_away(x: float, places: int) -> float:
    """round(2.5) = 3, round(-2.5) = -3 – board.js does the same."""
    p = go_pow(10.0, float(places))
    v = x * p
    v = go_round(v * 1e9) / 1e9  # guard against 1.005*100 = 100.49999…
    return go_div(go_round(v), p)


def eval_expr(e: Node, env: Env, row=None, row_ds: str = ""):
    """Evaluates; None means "no value": an empty sum is 0, the average of nothing and a division
    by zero are None."""
    op = e.op
    if op == "num":
        return e.num
    if op == "str":
        return e.text
    if op == "var":
        return expr_value(env.inputs.get(e.text))
    if op == "name":
        if e.text == "true":
            return True
        if e.text == "false":
            return False
        if row is not None:
            name = e.text
            if "." in name:
                d, col = name.split(".", 1)
                if d == row_ds:
                    name = col
            return expr_value(row.get(name))
        if "." in e.text:
            d, col = e.text.split(".", 1)
            rows = env.rows.get(d) or []
            if rows:
                first = rows[0] if isinstance(rows[0], dict) else {}
                return expr_value(first.get(col))  # a dataset with one row: its value
        return None
    if op == "neg":
        n, ok = expr_num(eval_expr(e.args[0], env, row, row_ds))
        return -n if ok else None
    if op == "and":
        return expr_true(eval_expr(e.args[0], env, row, row_ds)) and expr_true(eval_expr(e.args[1], env, row, row_ds))
    if op == "or":
        return expr_true(eval_expr(e.args[0], env, row, row_ds)) or expr_true(eval_expr(e.args[1], env, row, row_ds))
    if op in ("+", "-", "*", "/"):
        left = eval_expr(e.args[0], env, row, row_ds)
        right = eval_expr(e.args[1], env, row, row_ds)
        if op == "+" and left is not None and right is not None:
            l_text, r_text = isinstance(left, str), isinstance(right, str)
            _, l_num = expr_num(left)
            _, r_num = expr_num(right)
            if (l_text or r_text) and not (l_num and r_num):
                return expr_text(left) + expr_text(right)
        a, ok1 = expr_num(left)
        b, ok2 = expr_num(right)
        if not ok1 or not ok2:
            return None
        if op == "+":
            return a + b
        if op == "-":
            return a - b
        if op == "*":
            return a * b
        if b == 0:
            return None
        return a / b
    if op in ("=", "!=", "<", ">", "<=", ">="):
        return expr_compare(op, eval_expr(e.args[0], env, row, row_ds), eval_expr(e.args[1], env, row, row_ds))
    if op == "call":
        return _eval_call(e, env, row, row_ds)
    return None


def _eval_call(e: Node, env: Env, row, row_ds):
    def arg(i):
        return eval_expr(e.args[i], env, row, row_ds)

    name = e.text
    if name == "if":
        return arg(1) if expr_true(arg(0)) else arg(2)
    if name == "round":
        x, ok = expr_num(arg(0))
        if not ok:
            return None
        places = 0.0
        if len(e.args) == 2:
            places, _ = expr_num(arg(1))
        places = int(places) if math.isfinite(places) else 0
        return round_half_away(x, places)
    if name == "pow":
        a, ok1 = expr_num(arg(0))
        b, ok2 = expr_num(arg(1))
        if not ok1 or not ok2:
            return None
        r = go_pow(a, b)
        return r if math.isfinite(r) else None
    if name == "rate":
        zins, ok1 = expr_num(arg(0))
        months, ok2 = expr_num(arg(1))
        amount, ok3 = expr_num(arg(2))
        if not ok1 or not ok2 or not ok3 or months <= 0:
            return None
        r = zins / 100 / 12
        if r == 0:
            return amount / months
        return go_div(amount * r, 1 - go_pow(1 + r, -months))
    # aggregates
    if not e.args or e.args[0].op != "name":
        return None
    text = e.args[0].text
    ds, col = text.split(".", 1) if "." in text else (text, "")
    vals = []
    total, matched = 0, 0
    for r in env.rows.get(ds) or []:
        total += 1
        if len(e.args) == 2 and not expr_true(eval_expr(e.args[1], env, r, ds)):
            continue
        matched += 1
        if col != "":
            v = expr_value(r.get(col) if isinstance(r, dict) else None)
            if v is not None and not (isinstance(v, str) and v == ""):
                vals.append(v)
    if name == "count":
        return float(len(vals)) if col != "" else float(matched)
    if name == "share":
        return None if total == 0 else 100 * float(matched) / float(total)
    if name in ("sum", "avg"):
        s, n = 0.0, 0
        for v in vals:
            f, ok = expr_num(v)
            if ok:
                s += f
                n += 1
        if name == "sum":
            return s
        return None if n == 0 else s / n
    if name in ("min", "max"):
        cmp_op = "<" if name == "min" else ">"
        best = None
        for v in vals:
            if best is None or expr_compare(cmp_op, v, best):
                best = v
        return best
    return None


# ---------------------------------------------------------------- description for the LLM

KIND_DOC = {
    "str": "Text", "expr": "Ausdruck", "num": "Zahl", "int": "ganze Zahl", "bool": "true|false",
    "dataset": "Datensatz", "colref": "datensatz.spalte", "column": "Spalte", "sortcol": "Spalte",
    "columns": "Liste von Spalten", "children": "Liste von Bausteinen", "strlist": "Liste von Texten",
    "newid": "id", "any": "Wert", "template": "Text mit {{id}}", "ask": "Text mit {spalte}",
}


def kind_text(kind: str) -> str:
    if kind.startswith("enum:"):
        return kind[5:]
    if kind.startswith("children:"):
        return "Liste von " + kind[9:]
    if kind.startswith("objlist:"):
        return "Liste von Objekten"
    return KIND_DOC.get(kind, "")


BOARD_EXAMPLE = "```brain-ansicht\n" + """{"board": 1, "title": "Offene Anträge",
 "data": {"antraege": {"columns": {"kunde": "text", "betrag": "money", "status": "text", "eingang": "date"},
                       "rows": [{"kunde": "Huber", "betrag": 120000, "status": "offen", "eingang": "2026-11-28"},
                                {"kunde": "Lang", "betrag": 80000, "status": "genehmigt", "eingang": "2026-12-01"}]}},
 "filters": [{"id": "status", "label": "Status", "kind": "choice", "on": "antraege.status"}],
 "layout": [
   {"type": "row", "children": [
     {"type": "kpi", "label": "Anträge", "value": "count(antraege)"},
     {"type": "kpi", "label": "Offen", "value": "sum(antraege.betrag, status = 'offen')", "format": "money", "tone": "warn"}]},
   {"type": "chart", "kind": "bar", "title": "Volumen je Status", "x": "antraege.status", "y": "betrag"},
   {"type": "table", "data": "antraege", "columns": ["eingang", "kunde", "betrag", "status"], "sort": "-eingang"}
 ]}""" + "\n```"


def board_schema() -> str:
    """The format as the skill and the LLM need it (Go: board-schema)."""
    out = ["""# Ansicht (brain-ansicht), Format 1

Eine Ansicht ist JSON aus festen Bausteinen. Kein HTML, kein JavaScript, keine Bilder, keine Links.
Im Chat steht sie als Codeblock mit der Sprache brain-ansicht, die Daten stehen dann im Block (rows).

Oberste Ebene: {"board": 1, "title": Text, "data": {...}, "filters": [Filter], "layout": [Bausteine]}; filters ist optional.
- data: je Datensatz {"columns": {spalte: typ}, "rows": [{spalte: wert}]}. Ohne rows kommen die Zeilen aus der
  Datendatei des Laufs: {"datensatz": [{spalte: wert}]}.
- Datentypen: text, number, money, percent (12.5 = 12,5 %), date (JJJJ-MM-TT), month (JJJJ-MM), datetime
  (JJJJ-MM-TTThh:mm), bool, tone (ok|warn|bad), mail und termin (die id aus `brain-mail mail suchen` bzw.
  `kalender termine` – die Tabelle zeigt dafür einen Knopf, der die Mail oder den Termin im Mailprogramm
  öffnet). Leere Werte: null.
- Ein Baustein ist ein Objekt mit "type" und seinen Feldern: {"type": "kpi", "label": "Anträge", "value": "count(antraege)"}.
  In filters, tabs, steps und buttons darf "type" fehlen.
- Spalten: "datensatz.spalte", oder nur "spalte", wenn der Baustein einen Datensatz hat oder nur ein Datensatz sie hat.
- Eingaben, Filter, Schrittlisten und bearbeitbare Tabellen haben eine id; Ausdrücke lesen deren Wert mit $id.

## Bausteine (? = optional)
"""]
    for bl in BOARD_BLOCKS:
        parts = [name + ("" if required else "?") + ": " + kind_text(kind) for name, kind, required in bl["fields"]]
        out.append("- %s: %s — %s\n" % (bl["name"], ", ".join(parts), bl["doc"]))
    out.append("""
## Ausdrücke (Felder vom Typ Ausdruck)
count(ds), count(ds, bedingung); sum(ds.spalte), sum(ds.spalte, bedingung); avg, min, max wie sum;
share(ds, bedingung) = Anteil in Prozent; round(x, stellen); rate(zins_prozent_jahr, monate, betrag) = Monatsrate
einer Annuität; pow(a, b); if(bedingung, a, b). Dazu Zahlen, Text in 'einfachen Anführungszeichen', $id, true, false,
+ - * /, Vergleiche = != < > <= >=, and, or, Klammern. In einer Bedingung stehen Spalten ohne Datensatz:
count(antraege, status = 'offen'). ds.spalte allein ist der Wert der ersten Zeile (für Datensätze mit einer Zeile).
Sonst nichts:
keine Variablen, keine Schleifen.

## Grenzen
Höchstens %d Bausteine; Seite höchstens %d KB (mit Zeilen im Block %d KB); Datendatei höchstens %d MB und
%d Zeilen je Datensatz.

## Prüfen
ansichten.py check <datei> [--data <daten.json>] listet Fehler mit Code und Stelle,
z. B. unknown-column antraege.betrg (layout[1].y). Fehler beheben und erneut prüfen.

## Beispiel
%s
""" % (BOARD_MAX_BLOCKS, BOARD_MAX_PAGE >> 10, BOARD_MAX_INLINE >> 10, BOARD_MAX_DATA_BYTES >> 20, BOARD_MAX_ROWS, BOARD_EXAMPLE))
    return "".join(out)


# ---------------------------------------------------------------- command line

USAGE = """Aufruf:
  ansichten.py schema
  ansichten.py check <datei|-> [--data <daten.json>] [--json]
  ansichten.py check-data <seite> <daten.json> [--json]
  ansichten.py eval <seite> <daten.json> <ausdruck> [--json]"""


def _read(name: str) -> bytes:
    if name == "-":
        return sys.stdin.buffer.read()
    return Path(name).expanduser().read_bytes()


def _write(text: str):
    sys.stdout.buffer.write((text + "\n").encode("utf-8", errors="replace"))
    sys.stdout.flush()


def run_check(page_file: str, data_file: str, as_json: bool) -> int:
    """check: the page (JSON, or a reply with a brain-ansicht block) and with a data file the data
    of a run, only when the page has no problems (as in Go)."""
    try:
        raw = _read(page_file)
    except OSError as err:
        return _report_error(str(err), as_json)
    info, problems = check_board(extract_board(raw))
    if data_file and not problems:
        try:
            data = _read(data_file)
        except OSError as err:
            return _report_error(str(err), as_json)
        problems = check_board_data(info, data)
    if as_json:
        _write(json.dumps({"ok": not problems, "problems": [p.as_dict() for p in problems], "info": info.as_dict()},
                          ensure_ascii=False, indent=2))
    elif problems:
        _write(go_json_indent({"ok": False, "problems": [str(p) for p in problems]}))
    else:
        _write(go_json_indent({"ok": True, "blocks": info.blocks}))
    return 1 if problems else 0


def run_eval(page_file: str, data_file: str, expr: str, as_json: bool) -> int:
    """eval: one expression (e.g. the value of a kpi) over all rows of a run – the page's own rows
    and those of the data file, without filters; inputs ($name) have no value. For »Nur melden,
    wenn« in brain-setup: {"ok": true, "value": 12.5} (null: no value). A broken page, data file
    or expression: {"ok": false, "error": …}, exit code 2."""
    try:
        raw, data = extract_board(_read(page_file)), _read(data_file)
    except OSError as err:
        return _report_error(str(err), as_json)
    info, problems = check_board(raw)
    if not problems:
        problems = check_board_data(info, data)
    if problems:
        return _report_error("; ".join(str(p) for p in problems[:3]), as_json)
    rows = {}
    for name, ds in (decode_board_json(raw).get("data") or {}).items():
        if isinstance(ds, dict) and isinstance(ds.get("rows"), list):
            rows[name] = ds["rows"]
    for name, v in decode_board_json(data).items():
        if isinstance(v, dict):
            v = v.get("rows")
        if isinstance(v, list):
            rows[name] = v
    try:
        e = parse_expr(expr)
    except ExprError as err:
        return _report_error("bad-expression %s" % err, as_json)
    c = Checker()
    c.info = info
    c.check_expr(e, "", "")
    bad = [p for p in c.problems if p.code != "unknown-input"]
    if bad:
        return _report_error("; ".join(str(p) for p in bad[:3]), as_json)
    value = eval_expr(e, Env(rows, {}))
    if isinstance(value, float) and (math.isnan(value) or math.isinf(value)):
        value = None
    if as_json:
        _write(json.dumps({"ok": True, "value": value}, ensure_ascii=False))
    else:
        _write("" if value is None else expr_text(value))
    return 0


def _report_error(message: str, as_json: bool) -> int:
    if as_json:
        _write(json.dumps({"ok": False, "error": message, "problems": [], "info": None}, ensure_ascii=False, indent=2))
    else:
        _write(go_json_indent({"ok": False, "error": message}))
    return 2


def main(argv=None) -> int:
    args = list(sys.argv[1:] if argv is None else argv)
    as_json = "--json" in args
    args = [a for a in args if a != "--json"]
    data_file = ""
    if "--data" in args:
        i = args.index("--data")
        if i + 1 >= len(args):
            print(USAGE, file=sys.stderr)
            return 2
        data_file = args[i + 1]
        del args[i:i + 2]
    if not args or args[0] in ("-h", "--help", "help"):
        print(USAGE, file=sys.stderr if not args else sys.stdout)
        return 2 if not args else 0
    command, rest = args[0], args[1:]
    if command == "schema" and not rest:
        sys.stdout.write(board_schema())
        return 0
    if command == "check" and len(rest) == 1:
        return run_check(rest[0], data_file, as_json)
    if command == "check-data" and len(rest) == 2 and not data_file:
        return run_check(rest[0], rest[1], as_json)
    if command == "eval" and len(rest) == 3 and not data_file:
        return run_eval(rest[0], rest[1], rest[2], as_json)
    print(USAGE, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
