"""Build or change an Excel file from a short JSON file: positions, formulas, looks and values are made here.

Usage: excel.py <file.json> [--out <folder>]     builds or changes the workbook the file describes
       excel.py --info <file.xlsx|.csv>          sheets, columns, formats and number of rows (no contents)
       excel.py --analyse <file> [<older file>]  the usual evaluations at once, into a file to read

Formulas name columns and inputs, never cells: [Spalte] (same row), VOR[Spalte;Anfang] (row before),
Tabelle[Spalte] (whole column), Tabelle[Spalte;Schlüssel] (one cell). Every formula is written for Excel
AND worked out here: previews show the value, wrong references stop the run, results are printed.
Prints "ok: <path>", then the results. An error is one line "error: ..." and exit code 1; nothing is written then.
"""

import argparse
import csv
import datetime as dt
import difflib
import hashlib
import json
import math
import os
import re
import sys
import zipfile
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding="utf-8", errors="backslashreplace")
sys.setrecursionlimit(20000)

FORMATS = {"eur": '#,##0.00 "€"', "eur0": '#,##0 "€"', "prozent": "0.00%", "prozent0": "0%", "zahl": "#,##0", "zahl2": "#,##0.00",
           "jahr": "0", "nummer": "0", "datum": "DD.MM.YYYY", "monat": "MM/YYYY", "text": "@", "": "General"}
COLOURS = {"rot": ("#F8D7DA", "#842029"), "gelb": ("#FFF3CD", "#664D03"), "gruen": ("#D1E7DD", "#0F5132"), "grün": ("#D1E7DD", "#0F5132"),
           "blau": ("#DCE9F5", "#123A54"), "grau": ("#E9ECEF", "#495057")}
ALIASES = {"prozent1": "prozent", "prozent2": "prozent", "eur2": "eur", "euro": "eur", "zahl0": "zahl", "zahl1": "zahl2", "ganzzahl": "zahl", "jahre": "zahl", "date": "datum", "standard": "", "general": ""}
CHARTS = {"saeule": ("column", None), "saule": ("column", None), "saeulen": ("column", None), "säulen": ("column", None), "bar": ("column", None), "stacked": ("column", "stacked"), "line": ("line", None), "pie": ("pie", None), "donut": ("pie", None), "säule": ("column", None), "gestapelt": ("column", "stacked"), "balken": ("bar", None),
          "linie": ("line", None), "kreis": ("pie", None), "flaeche": ("area", None), "fläche": ("area", None)}
GERMAN = {"SUMME": "SUM", "WENN": "IF", "SUMMEWENN": "SUMIF", "SUMMEWENNS": "SUMIFS", "ZÄHLENWENN": "COUNTIF", "ZÄHLENWENNS": "COUNTIFS",
          "MITTELWERT": "AVERAGE", "MITTELWERTWENN": "AVERAGEIF", "RUNDEN": "ROUND", "AUFRUNDEN": "ROUNDUP", "ABRUNDEN": "ROUNDDOWN", "HEUTE": "TODAY",
          "UND": "AND", "ODER": "OR", "NICHT": "NOT", "WENNFEHLER": "IFERROR", "ANZAHL": "COUNT", "ANZAHL2": "COUNTA", "JAHR": "YEAR", "MONAT": "MONTH",
          "TAG": "DAY", "DATUM": "DATE", "EDATUM": "EDATE", "MONATSENDE": "EOMONTH", "RMZ": "PMT", "XVERWEIS": "XLOOKUP", "SUMMENPRODUKT": "SUMPRODUCT",
          "VERGLEICH": "MATCH", "GANZZAHL": "INT", "REST": "MOD", "KÜRZEN": "TRUNC", "ZINSZ": "IPMT", "KAPZ": "PPMT", "BW": "PV", "ZW": "FV", "ZZR": "NPER", "ZINS": "RATE"}
EPOCH = dt.date(1899, 12, 30)


class Problem(Exception):
    pass


def near(word, known):
    hit = difflib.get_close_matches(str(word), [str(k) for k in known], 1, 0.5)
    return f' – meinst du "{hit[0]}"?' if hit else (": es gibt " + ", ".join(str(k) for k in list(known)[:25]) if known else "")


# ---------- values ----------

class XlError(str):
    """A value like #DIV/0!"""


def serial(v):
    if isinstance(v, dt.datetime):
        return (v.date() - EPOCH).days + (v.hour * 3600 + v.minute * 60 + v.second) / 86400
    if isinstance(v, dt.date):
        return (v - EPOCH).days
    return v


def as_date(v):
    return EPOCH + dt.timedelta(days=int(v))


def read_value(v, fmt=""):
    """A value from the JSON or a CSV: German figures, percentages and dates as text become values."""
    if isinstance(v, (dt.date, dt.datetime)):
        return serial(v)
    if not isinstance(v, str) or fmt == "text":
        return v
    t = v.strip()
    for pattern, order in ((r"(\d{4})-(\d{1,2})-(\d{1,2})(?:T.*)?", (1, 2, 3)), (r"(\d{1,2})\.(\d{1,2})\.(\d{4})", (3, 2, 1))):
        m = re.fullmatch(pattern, t)
        if m:
            try:
                return serial(dt.date(*(int(m[k]) for k in order)))
            except ValueError:
                return v
    m = re.fullmatch(r"([+-]?)(\d{1,3}(?:\.\d{3})+|\d+)(,\d+)?\s*(€|EUR|%)?", t)
    if m and (m[3] or m[4] or "." in m[2]):
        n = float(m[2].replace(".", "") + (m[3] or "").replace(",", ".")) * (-1 if m[1] == "-" else 1)
        n = round(n / 100, 12) if m[4] == "%" else n
        return int(n) if n == int(n) and not m[4] == "%" else n
    return v


def num(v):
    if isinstance(v, XlError):
        raise Err(v)
    if v is None or v == "":
        return 0
    if isinstance(v, bool):
        return int(v)
    if isinstance(v, (int, float)):
        return v
    raise Err("#VALUE!")


class Err(Exception):
    pass


def de(n, digits):
    return f"{n:,.{digits}f}".replace(",", " ").replace(".", ",").replace(" ", ".")


def show(v, fmt):
    if v is None:
        return ""
    if isinstance(v, bool):
        return "WAHR" if v else "FALSCH"
    if not isinstance(v, (int, float)):
        return str(v)
    f = FORMATS.get(fmt, fmt or "General")
    if re.search(r"[dy]", f.lower().replace('"€"', "")) and "0" not in f and "#" not in f:
        d = as_date(v)
        return d.strftime("%d.%m.%Y") if "d" in f.lower() else d.strftime("%m/%Y")
    digits = len(re.search(r"0\.(0+)", f)[1]) if re.search(r"0\.(0+)", f) else 0
    if "%" in f:
        return de(v * 100, digits) + " %"
    if f == "General":
        return de(v, 2) if v != int(v) else str(int(v))
    text = de(v, digits) if "," in f else f"{v:.{digits}f}".replace(".", ",")
    return text + (" €" if "€" in f else "")


# ---------- formulas: one parser, two outputs (Excel text, value) ----------

TOKEN = re.compile(r"""\s*(?:
  (?P<str>"(?:[^"]|"")*"|'[^']*')
 |(?P<ref>(?:[^\W\d][\w.]*)?\[(?:[^\[\]]|\[[^\[\]]*\])+\])
 |(?P<num>\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)
 |(?P<id>[^\W\d][\w.]*)
 |(?P<op><>|<=|>=|[-+*/^&=<>%(),;:!$]))""", re.X)


def tokens(text):
    out, at = [], 0
    text = text.strip()
    while at < len(text):
        m = TOKEN.match(text, at)
        if not m or m.end() == at:
            raise Problem(f'in der Formel "{text}" ist "{text[at:at + 12]}" nicht lesbar')
        out.append((m.lastgroup, m[m.lastgroup]))
        at = m.end()
    return out


def parse(text):
    """Formula text (with or without =) → tree."""
    src = str(text).strip()
    toks = tokens(src[1:] if src.startswith("=") else src)
    pos = 0

    def peek():
        return toks[pos] if pos < len(toks) else (None, None)

    def take(value=None):
        nonlocal pos
        kind, v = peek()
        if value is not None and v != value:
            raise Problem(f'in der Formel "{src}" fehlt "{value}"' + (f' vor "{v}"' if v else " am Ende"))
        pos += 1
        return kind, v

    LEVELS = [("=", "<>", "<", ">", "<=", ">="), ("&",), ("+", "-"), ("*", "/"), ("^",)]

    def binary(level):
        if level == len(LEVELS):
            return unary()
        left = binary(level + 1)
        while peek()[0] == "op" and peek()[1] in LEVELS[level]:
            op = take()[1]
            left = ("bin", op, left, binary(level + 1))
        return left

    def unary():
        if peek() in (("op", "-"), ("op", "+")):
            op = take()[1]
            return ("neg", unary()) if op == "-" else unary()
        node = atom()
        while peek() == ("op", "%"):
            take()
            node = ("pct", node)
        return node

    def atom():
        kind, v = take()
        if kind == "num":
            return ("num", float(v) if re.search(r"[.eE]", v) else int(v))
        if kind == "str":
            return ("str", v[1:-1].replace('""', '"') if v[0] == '"' else v[1:-1])
        if kind == "ref":
            table, inner = v.split("[", 1)
            col, _, extra = inner[:-1].partition(";")
            extra = extra.strip()
            if table and table.upper() != "VOR" and extra.startswith("["):      # the key is a value of this row
                return ("ref", table, col.strip().lstrip("@"), ("je", parse(extra)))
            return ("ref", table, col.strip().lstrip("@"), extra or None)
        if kind == "id":
            if peek() == ("op", "("):
                take()
                args = []
                while peek() != ("op", ")"):
                    args.append(("num", 0) if peek()[1] in (",", ";") else binary(0))
                    if peek()[1] in (",", ";"):
                        take()
                    elif peek() != ("op", ")"):
                        raise Problem(f'in der Formel "{src}" fehlt "," oder ")"' + (f' vor "{peek()[1]}"' if peek()[1] else " am Ende")
                                      + (" (Zellen wie A1:B9 nicht benutzen: Spalten beim Namen nennen, Tabelle[Spalte])" if peek()[1] in (":", "!", "$") else ""))
                take(")")
                name = GERMAN.get(v.upper(), v.upper())
                if name in ("TRUE", "FALSE"):
                    return ("bool", name == "TRUE")
                if name not in FUNCS:
                    raise Problem(f"die Funktion {v} kennt das Programm nicht{near(name, FUNCS)}")
                return ("fn", name, args)
            if v.upper() in ("TRUE", "WAHR", "FALSE", "FALSCH"):
                return ("bool", v.upper() in ("TRUE", "WAHR"))
            return ("name", v)
        if v == "(":
            node = binary(0)
            take(")")
            return ("par", node)
        raise Problem(f'die Formel "{src}" ist bei "{v or "Ende"}" nicht lesbar' + (" (Zellen wie $A$1 nicht benutzen: Spalten und Eingaben beim Namen nennen)" if v in ("$", "!", ":") else ""))

    node = binary(0)
    if pos < len(toks):
        raise Problem(f'die Formel "{src}" ist ab "{toks[pos][1]}" nicht lesbar' + (" (Zellen wie A1:B9 nicht benutzen: Spalten beim Namen nennen, Tabelle[Spalte])" if toks[pos][1] in ("$", "!", ":") else "")
                      + (" (Kommazahlen mit Punkt schreiben, Argumente mit Komma trennen)" if toks[pos][1] == "," else ""))
    return node


def flat(args):
    for a in args:
        if isinstance(a, list):
            yield from a
        else:
            yield a


def figures(args):
    for a in args:
        if isinstance(a, list):
            for v in a:
                if isinstance(v, XlError):
                    raise Err(v)
                if isinstance(v, (int, float)) and not isinstance(v, bool):
                    yield v
        else:
            yield num(a)


def same(a, b):
    if isinstance(a, str) and isinstance(b, str):
        return a.lower() == b.lower()
    return (0 if a is None and not isinstance(b, str) else a) == (0 if b is None and not isinstance(a, str) else b)


def key_of(v):
    return v.lower() if isinstance(v, str) else v


INDEX = {}


def index_of(values):
    """Positions by value of a whole column: comparing two long lists stays fast."""
    k = id(values)
    if k not in INDEX:
        at = {}
        for i, v in enumerate(values):
            at.setdefault(key_of(v), []).append(i)
        INDEX[k] = (values, at)
    return INDEX[k][1]


def matching(values, crit):
    """Positions of a column that meet an Excel criterion (5, "Bau", ">=100", "<>offen", "K*")."""
    if not isinstance(values, list):
        raise Err("#VALUE!")
    op, want = "=", crit
    if isinstance(crit, str):
        m = re.match(r"(<>|<=|>=|=|<|>)(.*)", crit, re.S)
        if m:
            op, want = m[1], m[2]
        if isinstance(want, str) and re.fullmatch(r"[+-]?\d+(\.\d+)?", want.strip()):
            want = float(want)
    if op == "=":
        if isinstance(want, str) and re.search(r"[*?]", want):
            pat = re.compile("".join(".*" if c == "*" else "." if c == "?" else re.escape(c) for c in want) + r"\Z", re.I | re.S)
            return [i for i, v in enumerate(values) if isinstance(v, str) and pat.match(v)]
        if want is None or want == "":
            return [i for i, v in enumerate(values) if v is None or v == ""]
        return index_of(values).get(key_of(want), [])
    if op == "<>":
        hit = set(index_of(values).get(key_of(want), [])) if want != "" else {i for i, v in enumerate(values) if v in (None, "")}
        return [i for i in range(len(values)) if i not in hit]
    test = {"<": lambda a: a < want, ">": lambda a: a > want, "<=": lambda a: a <= want, ">=": lambda a: a >= want}[op]
    kind = str if isinstance(want, str) else (int, float)
    return [i for i, v in enumerate(values) if isinstance(v, kind) and not isinstance(v, bool) and test(v)]


def by_criteria(pairs):
    hit = None
    for k in range(0, len(pairs), 2):
        now = matching(pairs[k], pairs[k + 1])
        hit = now if hit is None else sorted(set(hit) & set(now))
    return hit or []


def picked(values, positions):
    return [v for v in (values[i] for i in positions) if isinstance(v, (int, float)) and not isinstance(v, bool)]


def mean(v):
    v = list(v)
    if not v:
        raise Err("#DIV/0!")
    return sum(v) / len(v)


def rounded(x, digits=0, how="half"):
    f = 10 ** int(num(digits))
    y = abs(num(x)) * f
    y = math.floor(y + 0.5 + 1e-9) if how == "half" else math.ceil(y - 1e-9) if how == "up" else math.floor(y + 1e-9)
    y = y / f * (-1 if num(x) < 0 else 1)
    return int(y) if y == int(y) else y


def pmt(rate, n, pv, fv=0, due=0):
    rate, n, pv, fv = num(rate), num(n), num(pv), num(fv)
    if n == 0:
        raise Err("#NUM!")
    if rate == 0:
        return -(pv + fv) / n
    q = (1 + rate) ** n
    return -(pv * q + fv) * rate / ((q - 1) * (1 + rate * num(due)))


def fv(rate, n, pay, pv=0, due=0):
    rate, n, pay, pv = num(rate), num(n), num(pay), num(pv)
    if rate == 0:
        return -(pv + pay * n)
    q = (1 + rate) ** n
    return -(pv * q + pay * (1 + rate * num(due)) * (q - 1) / rate)


def pv(rate, n, pay, end=0, due=0):
    rate, n, pay, end = num(rate), num(n), num(pay), num(end)
    if rate == 0:
        return -(end + pay * n)
    q = (1 + rate) ** n
    return -(end + pay * (1 + rate * num(due)) * (q - 1) / rate) / q


def ipmt(rate, per, n, p, end=0, due=0):
    if num(due):
        raise Problem("IPMT und PPMT nur mit Zahlung am Ende der Periode")
    return fv(rate, num(per) - 1, pmt(rate, n, p, end), p) * num(rate)


def nper(rate, pay, p, end=0):
    rate, pay, p, end = num(rate), num(pay), num(p), num(end)
    if rate == 0:
        return -(p + end) / pay
    x = (pay - end * rate) / (pay + p * rate)
    if x <= 0:
        raise Err("#NUM!")
    return math.log(x) / math.log(1 + rate)


def root(f, low=-0.99, high=10.0):
    a, b = f(low), f(high)
    if a * b > 0:
        raise Err("#NUM!")
    for _ in range(200):
        mid = (low + high) / 2
        c = f(mid)
        if a * c <= 0:
            high = mid
        else:
            low, a = mid, c
    return (low + high) / 2


def month_add(d, n, end=False):
    d, n = as_date(num(d)), int(num(n))
    k = d.year * 12 + d.month - 1 + n
    y, m = divmod(k, 12)
    last = (dt.date(y + (m == 11), (m + 1) % 12 + 1, 1) - dt.timedelta(days=1)).day
    return serial(dt.date(y, m + 1, last if end else min(d.day, last)))


def excel_date(y, m, d):
    y, m, d = int(num(y)), int(num(m)), int(num(d))
    k = y * 12 + m - 1
    return serial(dt.date(k // 12, k % 12 + 1, 1)) + d - 1


def xlookup(v, keys, out, missing=None, *_):
    hit = index_of(keys).get(key_of(v))
    if hit:
        return out[hit[0]]
    if missing is None:
        raise Err("#N/A")
    return missing


def match(v, keys, kind=1):
    if num(kind) == 0:
        hit = index_of(keys).get(key_of(v))
        if not hit:
            raise Err("#N/A")
        return hit[0] + 1
    best = None
    for i, k in enumerate(keys):
        if isinstance(k, (int, float)) and k <= num(v):
            best = i
    if best is None:
        raise Err("#N/A")
    return best + 1


def irr(values, *_):
    values = list(figures([values]))
    return root(lambda r: sum(v / (1 + r) ** i for i, v in enumerate(values)))


def text_of(v):
    return "" if v is None else show(v, "") if isinstance(v, float) else ("WAHR" if v is True else "FALSCH" if v is False else str(v))


def div(a, b):
    if b == 0:
        raise Err("#DIV/0!")
    return a / b


def ranked(v, values, up=0):
    values = sorted(picked(values, range(len(values))), reverse=not num(up))
    if v not in values:
        raise Err("#N/A")
    return values.index(v) + 1


FUNCS = {
    "SUM": lambda *a: math.fsum(figures(a)), "AVERAGE": lambda *a: mean(figures(a)), "MIN": lambda *a: min(figures(a), default=0), "MAX": lambda *a: max(figures(a), default=0),
    "COUNT": lambda *a: sum(1 for v in flat(a) if isinstance(v, (int, float)) and not isinstance(v, bool)), "COUNTA": lambda *a: sum(1 for v in flat(a) if v not in (None, "")),
    "COUNTIF": lambda r, c: len(matching(r, c)), "COUNTIFS": lambda *a: len(by_criteria(a)),
    "SUMIF": lambda r, c, s=None: math.fsum(picked(r if s is None else s, matching(r, c))), "SUMIFS": lambda s, *a: math.fsum(picked(s, by_criteria(a))),
    "AVERAGEIF": lambda r, c, s=None: mean(picked(r if s is None else s, matching(r, c))), "AVERAGEIFS": lambda s, *a: mean(picked(s, by_criteria(a))),
    "MAXIFS": lambda s, *a: max(picked(s, by_criteria(a)), default=0), "MINIFS": lambda s, *a: min(picked(s, by_criteria(a)), default=0),
    "MEDIAN": lambda *a: (lambda v: v[len(v) // 2] if len(v) % 2 else (v[len(v) // 2 - 1] + v[len(v) // 2]) / 2)(sorted(figures(a)) or [0]),
    "STDEV": lambda *a: (lambda v: math.sqrt(div(sum((x - mean(v)) ** 2 for x in v), len(v) - 1)))(list(figures(a))),
    "LARGE": lambda r, k: sorted(figures([r]), reverse=True)[int(num(k)) - 1], "SMALL": lambda r, k: sorted(figures([r]))[int(num(k)) - 1], "RANK": ranked,
    "SUMPRODUCT": lambda *a: math.fsum(math.prod(num(v) if not isinstance(v, str) or isinstance(v, XlError) else 0 for v in row) for row in zip(*a)),
    "ROUND": rounded, "ROUNDUP": lambda x, d=0: rounded(x, d, "up"), "ROUNDDOWN": lambda x, d=0: rounded(x, d, "down"), "TRUNC": lambda x, d=0: rounded(x, d, "down"),
    "INT": lambda x: math.floor(num(x)), "MOD": lambda a, b: num(a) - num(b) * math.floor(div(num(a), num(b))), "ABS": lambda x: abs(num(x)), "SQRT": lambda x: num(x) ** 0.5,
    "POWER": lambda a, b: num(a) ** num(b), "LN": lambda x: math.log(num(x)), "EXP": lambda x: math.exp(num(x)),
    "PMT": pmt, "IPMT": ipmt, "PPMT": lambda r, per, n, p, end=0: pmt(r, n, p, end) - ipmt(r, per, n, p, end), "PV": pv, "FV": fv, "NPER": nper,
    "RATE": lambda n, pay, p, end=0, *_: root(lambda r: pv(r, n, pay, end) - num(p), -0.9, 1.0), "NPV": lambda r, *a: sum(v / (1 + num(r)) ** (i + 1) for i, v in enumerate(figures(a))), "IRR": irr,
    "XLOOKUP": xlookup, "MATCH": match, "INDEX": lambda r, k: r[int(num(k)) - 1] if 0 < num(k) <= len(r) else XlError("#REF!"),
    "DATE": excel_date, "YEAR": lambda d: as_date(num(d)).year, "MONTH": lambda d: as_date(num(d)).month, "DAY": lambda d: as_date(num(d)).day, "EDATE": month_add,
    "EOMONTH": lambda d, n: month_add(d, n, True), "TODAY": lambda: serial(dt.date.today()), "DAYS": lambda a, b: num(a) - num(b), "WEEKDAY": lambda d, kind=1: (as_date(num(d)).weekday() + (1 if num(kind) == 1 else 0)) % 7 + 1,
    "LEFT": lambda t, n=1: text_of(t)[:int(num(n))], "RIGHT": lambda t, n=1: text_of(t)[-int(num(n)):], "MID": lambda t, a, n: text_of(t)[int(num(a)) - 1:int(num(a)) - 1 + int(num(n))],
    "LEN": lambda t: len(text_of(t)), "UPPER": lambda t: text_of(t).upper(), "LOWER": lambda t: text_of(t).lower(), "TRIM": lambda t: " ".join(text_of(t).split()), "CONCAT": lambda *a: "".join(text_of(v) for v in flat(a)),
    "ISBLANK": lambda v: v is None, "NOT": lambda v: not num(v), "AND": lambda *a: all(num(v) for v in flat(a)), "OR": lambda *a: any(num(v) for v in flat(a)),
    "IF": None, "IFERROR": None,
}


# ---------- the workbook as described ----------

def letter(c):
    out = ""
    c += 1
    while c:
        c, r = divmod(c - 1, 26)
        out = chr(65 + r) + out
    return out


class Table:
    def __init__(self, book, sheet, spec):
        self.book, self.sheet, self.spec, self.name = book, sheet, spec, str(spec.get("name") or sheet)
        self.quer = bool(spec.get("quer"))
        self.cols, self.data, self.n, self.memo, self.busy = [], {}, None, {}, False
        self.top = self.left = 0        # the first heading cell, set when the sheet is laid out

    def column(self, title):
        for c in self.cols:
            if c["titel"].lower() == title.lower():
                return c
        if title.upper() == "NR":
            raise Problem("NR ohne Klammern schreiben")
        raise Problem(f'Tabelle "{self.name}" hat keine Spalte "{title}"{near(title, [c["titel"] for c in self.cols])}')

    def build(self):
        """The rows, once: from data, a file, another table, distinct values or a number of rows."""
        if self.n is not None:
            return self
        if self.busy:
            raise Problem(f'Tabelle "{self.name}" hängt von sich selbst ab')
        self.busy = True
        s = self.spec
        if s.get("kreuz"):
            self.cross(s["kreuz"])
        extra = [self.make_column(c) for c in s.get("spalten") or []]
        plain = [c for c in extra if c["ast"] is None]
        sources = [k for k in ("daten", "aus", "je", "zeilen") if s.get(k) is not None]
        if len(sources) != 1:
            raise Problem(f'Tabelle "{self.name}" braucht genau eines von daten, aus, je, zeilen' + (f" (jetzt: {', '.join(sources)})" if sources else ""))
        kind = sources[0]
        if kind == "daten":
            rows = [r if isinstance(r, list) else [r] for r in s["daten"]]
            if rows and isinstance(s["daten"][0], dict):
                rows = [[r.get(c["titel"]) for c in plain] for r in s["daten"]]
            for r in rows:
                if len(r) > len(plain):
                    raise Problem(f'Tabelle "{self.name}": eine Zeile hat {len(r)} Werte, es gibt aber {len(plain)} Spalten ohne Formel ({", ".join(c["titel"] for c in plain)})')
            self.cols, self.n = extra, len(rows)
            for k, c in enumerate(plain):
                raw = [r[k] if k < len(r) else None for r in rows]
                read = [read_value(v, c["format"]) for v in raw]
                # without a format »68 %« or »1.1.2027« becomes a value only if the whole column does
                texts = [v for v in raw if isinstance(v, str) and v.strip()]
                if not c["format"] and texts:
                    if any(isinstance(v, str) and v.strip() for v in read):
                        read = raw
                    else:
                        c["format"] = "prozent" if texts[0].strip().endswith("%") else "eur" if re.search("€|EUR", texts[0]) else "datum" if re.search(r"\d[.-]\d+[.-]\d", texts[0]) and not re.search(r"^\d{1,3}(\.\d{3})+$", texts[0].strip()) else ""
                self.data[c["titel"]] = read
        elif kind == "aus":
            other = self.book.find(s["aus"]) if isinstance(s["aus"], str) else None
            if other is not None and other is not self:
                other.build()
                base = [{**c, "ast": None} for c in other.cols]
                values = {c["titel"]: [other.value(c, i) for i in range(other.n)] for c in other.cols}
                count = other.n
            else:
                # »all sheets« of a file with one sheet is that sheet, without a column naming it
                if s.get("blatt") == "*" and isinstance(s["aus"], str) and "quelle" not in json.dumps(self.book.spec, ensure_ascii=False, default=str).lower() \
                        and len(read_sheet(source(self.book.folder, s["aus"]))[3]) < 2:
                    s["blatt"] = None
                base, values, count = load(self.book.folder, s["aus"], s.get("blatt"))
                self.take_total(base, values, count)
            if s.get("nur"):
                self.cols = base
                base = [self.column(str(t)) for t in s["nur"]]
            have = {c["titel"].lower() for c in base}
            extra = [c for c in extra if not (c["ast"] is None and c["titel"].lower() in have and not base_format(base, c))]
            for c in extra:
                if c["ast"] is None:
                    raise Problem(f'Spalte "{c["titel"]}" in "{self.name}" hat keine Formel und steht nicht in {s["aus"]}{near(c["titel"], [b["titel"] for b in base])}')
                if c["titel"].lower() in have:
                    raise Problem(f'Spalte "{c["titel"]}" gibt es in "{self.name}" schon: gib der neuen einen anderen Namen')
            self.cols, self.data, self.n = base + extra, values, count
        elif kind == "je":
            m = parse(s["je"]) if isinstance(s["je"], str) else None
            if not m or m[0] != "ref" or not m[1] or m[3]:
                raise Problem(f'Tabelle "{self.name}": je braucht die Form "Tabelle[Spalte]"')
            values = [v for v in self.book.table(m[1]).values(m[2]) if v not in (None, "")]
            seen = sorted({key_of(v): v for v in values}.values(), key=lambda v: (isinstance(v, str), v))
            first = plain[0] if plain and plain[0] is extra[0] else {"titel": m[2], "ast": None, "format": self.book.table(m[1]).column(m[2])["format"]}
            extra = [c for c in extra if c is first or c["titel"].lower() != first["titel"].lower()]     # the key listed again
            self.cols = [first] + [c for c in extra if c is not first]
            self.n, self.data = len(seen), {first["titel"]: seen}
            first["format"] = first["format"] or self.book.table(m[1]).column(m[2])["format"]
        else:
            n = s["zeilen"]
            n = self.book.compute(parse(n), None, 0) if isinstance(n, str) else n
            if not isinstance(n, (int, float)) or not 0 < n <= 100000:
                raise Problem(f'Tabelle "{self.name}": zeilen ist {n}, erlaubt sind 1 bis 100000')
            self.cols, self.n = extra, int(round(n))
        titles = [c["titel"].lower() for c in self.cols]
        for t in titles:
            if titles.count(t) > 1:
                raise Problem(f'Tabelle "{self.name}" hat die Spalte "{t}" zweimal')
        for c in self.cols:
            if c["ast"] is None and c["titel"] not in self.data:
                raise Problem(f'Spalte "{c["titel"]}" in "{self.name}" braucht eine Formel')
        if s.get("wenn"):
            cond = parse(s["wenn"])
            self.keep([i for i in range(self.n) if self.book.truth(cond, self, i)])
        if s.get("sortiert"):
            key = str(s["sortiert"]).replace("[", "").replace("]", "").strip()
            down = re.search(r"\s+(desc|absteigend)$", key, re.I)
            key = "-" + key[:down.start()].lstrip("-") if down else re.sub(r"\s+(asc|aufsteigend)$", "", key, flags=re.I)
            c = self.column(key.lstrip("-").strip())
            order = [(self.value(c, i), i) for i in range(self.n)]
            order.sort(key=lambda p: (isinstance(p[0], str), p[0] if p[0] is not None else 0) if not isinstance(p[0], str) else (True, p[0].lower()), reverse=key.startswith("-"))
            self.keep([i for _, i in order])
        if s.get("hoechstens"):
            self.keep(list(range(min(self.n, int(s["hoechstens"])))))
        self.busy = False
        return self

    def take_total(self, base, values, count):
        """A table taken over as it is (nothing chosen, sorted or added) keeps the total row of its file:
        a right sum as a formula, any other figure as it stands there (»unverändert« was said of a copy
        that had lost the row)."""
        s = self.spec
        if not isinstance(s["aus"], str) or s.get("blatt") == "*" or any(s.get(k) for k in ("nur", "wenn", "spalten", "sortiert", "hoechstens", "summe", "quer")):
            return
        rows = LEFT_OUT.get((str(source(self.book.folder, s["aus"])), s.get("blatt")), [])
        if len(rows) != 1 or len(rows[0]) != len(base):
            return
        out = []
        for c, v in zip(base, rows[0]):
            if isinstance(v, (int, float)) and not isinstance(v, bool):
                numbers = [x for x in values[c["titel"]] if isinstance(x, (int, float)) and not isinstance(x, bool)]
                right = numbers and abs(math.fsum(numbers) - v) < 0.005 and "%" not in c["format"]
                out.append((c, ("fn", "SUM", [("ref", "", c["titel"], None)]) if right else ("num", v)))
        if out:
            s["summe"], s["_summe"] = [c["titel"] for c, _ in out], out
            s["_fuss"] = {id(c): v for c, v in zip(base, rows[0]) if isinstance(v, str)}

    def cross(self, k):
        """A cross table: one row and one column per different value, with SUMIFS and a sum on the right."""
        check_keys("kreuz", k, ("aus", "zeilen", "spalten", "wert", "format", "teiler"))
        for need in ("aus", "zeilen", "spalten"):
            if not k.get(need):
                raise Problem(f'kreuz braucht "{need}"')
        src, s = self.book.table(k["aus"]), self.spec
        row, col = src.column(k["zeilen"]), src.column(k["spalten"])
        found = sorted({key_of(v): v for v in src.values(col["titel"]) if v not in (None, "")}.values(), key=lambda v: (isinstance(v, str), v))
        if len(found) > 60:
            raise Problem(f'kreuz: "{col["titel"]}" hat {len(found)} verschiedene Werte, höchstens 60 passen nebeneinander')
        ref = lambda t: ("ref", src.name, t, None)
        pairs = [ref(row["titel"]), ("ref", "", row["titel"], None), ref(col["titel"])]
        fmt, cols = k.get("format") or ("zahl" if not k.get("wert") or k.get("teiler") else src.column(k["wert"])["format"]), []
        for v in found:
            crit = pairs + [("str", v) if isinstance(v, str) else ("num", v)]
            ast = ("fn", "SUMIFS", [ref(k["wert"])] + crit) if k.get("wert") else ("fn", "COUNTIFS", crit)
            name = show(v, col["format"])
            cols.append({"titel": name if isinstance(v, str) or len(name) >= 4 else f"{col['titel']} {name}", "ast": ("bin", "/", ast, ("num", k["teiler"])) if k.get("teiler") else ast, "format": fmt})
        taken = {c["titel"].lower() for c in cols}
        cols.append({"titel": "Gesamt" if "gesamt" not in taken else "Summe je Zeile", "ast": ("fn", "SUM", [("ref", "", c["titel"], None) for c in cols]), "format": fmt})
        s["je"], s["spalten"] = f"{src.name}[{row['titel']}]", cols + list(s.get("spalten") or [])
        s.setdefault("summe", [c["titel"] for c in cols])
        del s["kreuz"]

    def keep(self, rows):
        self.data = {k: [v[i] for i in rows] for k, v in self.data.items()}
        self.n, self.memo = len(rows), {}

    def make_column(self, c):
        if isinstance(c, dict) and "ast" in c:
            return c
        if isinstance(c, str):
            c = [c]
        if isinstance(c, dict):
            c = [c.get("titel") or c.get("name"), c.get("formel"), c.get("format")]
        c = [x for x in c]
        title, rest = str(c[0]), [x for x in c[1:] if x not in (None, "")]
        formula = next((x for x in rest if isinstance(x, str) and x.lstrip().startswith("=")), None)
        fmt = next((x for x in rest if x is not formula), "")
        if formula is None and isinstance(fmt, str) and fmt.startswith("'"):      # a fixed text without =
            formula, fmt = "=" + fmt, next((x for x in rest if x is not fmt and x in FORMATS), "")
        fmt = ALIASES.get(fmt, fmt)
        if fmt and fmt not in FORMATS:
            raise Problem(f'Spalte "{title}": das Format "{fmt}" gibt es nicht{near(fmt, [f for f in FORMATS if f])} (Formeln beginnen mit =)')
        return {"titel": title, "ast": parse(formula) if formula else None, "format": fmt}

    def value(self, col, i):
        if col["ast"] is None:
            return self.data[col["titel"]][i]
        k = (col["titel"], i)
        if k in self.memo:
            if self.memo[k] is Ellipsis:
                raise Problem(f'Spalte "{col["titel"]}" in "{self.name}" rechnet mit sich selbst (für die Zeile davor: VOR[Spalte;Anfangswert])')
            return self.memo[k]
        self.memo[k] = Ellipsis
        self.memo[k] = v = self.book.compute(col["ast"], self, i)
        return v

    def values(self, title):
        self.build()
        col, k = self.column(title), ("*", title.lower())
        if k not in self.memo:
            self.memo[k] = [self.value(col, i) for i in range(self.n)]
        return self.memo[k]

    def cell(self, c, i, fix=True, of=None):
        """A1 of row i (i = n: the total row), with the sheet's name when used on another sheet."""
        k = c if isinstance(c, int) else self.cols.index(c)
        r, col = (self.top + k, self.left + 1 + i) if self.quer else (self.top + 1 + i, self.left + k)
        d = "$" if fix else ""
        a1 = f"{d}{letter(col)}{d}{r + 1}"
        return a1 if of == self.sheet else f"'{self.sheet}'!{a1}"

    def range(self, c, of=None):
        a, b = self.cell(c, 0, True, of), self.cell(c, max(0, self.n - 1), True, self.sheet)
        return f"{a}:{b}"


def base_format(base, c):
    """A listed column of the source without a formula: it only sets the format there."""
    for b in base:
        if b["titel"].lower() == c["titel"].lower():
            b["format"] = c["format"] or b["format"]
    return False


class Book:
    def __init__(self, spec, folder):
        self.spec, self.folder, self.tables, self.names = spec, folder, [], {}

    def find(self, name):
        return next((t for t in self.tables if t.name.lower() == str(name).lower()), None)

    def table(self, name):
        t = self.find(name)
        if t is None:
            raise Problem(f'es gibt keine Tabelle "{name}"{near(name, [t.name for t in self.tables])}')
        return t.build()

    def name(self, word):
        n = self.names.get(word.lower())
        if n is None:
            raise Problem(f'"{word}" ist keine Eingabe und kein Ergebnis{near(word, self.names)} (Spalten in eckigen Klammern: [{word}], Texte in einfachen Anführungszeichen: \'{word}\')')
        return n

    def lookup(self, node, table):
        """Tabelle[Spalte;Schlüssel] → (table, column, row); the row of the total is n."""
        t = self.table(node[1]) if node[1] else table
        col, key = t.column(node[2]), node[3].strip("'\"")
        if key.lower() in ("summe", "gesamt") and t.spec.get("summe"):
            return t, col, t.n
        for i, v in enumerate(t.values(t.cols[0]["titel"])):
            if show(v, t.cols[0]["format"]).lower() == key.lower() or str(v).lower() == key.lower():
                return t, col, i
        raise Problem(f'in Tabelle "{t.name}" hat keine Zeile in der ersten Spalte den Wert "{key}"')

    def keyed(self, node):
        """The key of Tabelle[Spalte;Schlüssel] when it is worked out: a column of this row or an input."""
        if isinstance(node[3], tuple):
            return node[3][1]
        return ("name", node[3]) if node[1] and str(node[3]).lower() in self.names else None

    def total(self, t, col):
        for c, ast in totals(t):
            if c is col:
                return self.compute(ast, t, None)
        raise Problem(f'Tabelle "{t.name}" hat für "{col["titel"]}" keine Summe')

    def compute(self, node, table, i):
        try:
            v = self.walk(node, table, i)
        except Err as e:
            return XlError(e.args[0])
        except (OverflowError, ZeroDivisionError, ValueError, IndexError):
            return XlError("#NUM!")
        except TypeError:
            return XlError("#VALUE!")
        return v[0] if isinstance(v, list) and len(v) == 1 else XlError("#VALUE!") if isinstance(v, list) else v

    def truth(self, node, table, i):
        v = self.compute(node, table, i)
        if isinstance(v, XlError):
            raise Problem(f'die Bedingung in "{table.name}" ergibt {v}')
        return bool(v)

    def walk(self, node, table, i):
        kind = node[0]
        if kind in ("num", "str", "bool"):
            return node[1]
        if kind == "par":
            return self.walk(node[1], table, i)
        if kind == "name":
            if node[1] == "NR" and table is not None and i is not None:
                return i + 1
            n = self.name(node[1])
            if "wert" not in n:
                if n.get("busy"):
                    raise Problem(f'"{node[1]}" rechnet mit sich selbst')
                n["busy"] = True
                n["wert"] = self.compute(n["ast"], None, 0)
            if isinstance(n["wert"], XlError):
                raise Err(n["wert"])
            return n["wert"]
        if kind == "ref":
            _, name, col, extra = node
            if name.upper() == "VOR":
                self.row_only(table, i, node)
                if i == 0:
                    if extra is None:
                        raise Problem(f'VOR[{col}] hat in der ersten Zeile von "{table.name}" keinen Vorgänger: VOR[{col};Anfangswert] schreiben')
                    return self.walk(parse(extra), table, i)
                v = table.value(table.column(col), i - 1)
            elif extra is not None and self.keyed(node):
                t = self.table(name)
                v = xlookup(self.walk(self.keyed(node), table, i), t.values(t.cols[0]["titel"]), t.values(col))
            elif extra is not None:
                t, c, row = self.lookup(node, table)
                v = self.total(t, c) if row == t.n else t.value(c, row)
            elif name:
                return self.table(name).values(col)
            elif table is not None and i is None:
                return table.values(col)                       # in a total: the whole column
            else:
                self.row_only(table, i, node)
                v = table.value(table.column(col), i)
            if isinstance(v, XlError):
                raise Err(v)
            return v
        if kind in ("neg", "pct"):
            v = self.walk(node[1], table, i)
            f = (lambda x: -num(x)) if kind == "neg" else (lambda x: num(x) / 100)
            return [f(x) for x in v] if isinstance(v, list) else f(v)
        if kind == "bin":
            a, b = self.walk(node[2], table, i), self.walk(node[3], table, i)
            if isinstance(a, list) or isinstance(b, list):
                n = len(a) if isinstance(a, list) else len(b)
                a, b = a if isinstance(a, list) else [a] * n, b if isinstance(b, list) else [b] * n
                return [operate(node[1], x, y) for x, y in zip(a, b)]
            return operate(node[1], a, b)
        name, args = node[1], node[2]
        if name == "IF":
            if len(args) < 2:
                raise Problem("IF braucht Bedingung, Wert und sonst-Wert")
            c = num(self.walk(args[0], table, i))
            return self.walk(args[1], table, i) if c else self.walk(args[2], table, i) if len(args) > 2 else False
        if name == "IFERROR":
            try:
                return self.walk(args[0], table, i)
            except (Err, ZeroDivisionError, OverflowError):
                return self.walk(args[1], table, i)
        got = [self.walk(a, table, i) for a in args]
        if name != "SUMPRODUCT" and any(isinstance(v, list) and a[0] != "ref" for v, a in zip(got, args)):
            raise Problem(f"{name} mit gerechneten Spalten geht in Excel nicht überall: SUMPRODUCT benutzen oder eine eigene Spalte anlegen")
        try:
            return FUNCS[name](*got)
        except TypeError as e:
            if "argument" in str(e):
                raise Problem(f"{name} hat zu viele oder zu wenige Angaben") from None
            raise

    @staticmethod
    def row_only(table, i, node):
        if table is None or i is None:
            raise Problem(f"[{node[2]}] gibt es nur in einer Zeile der Tabelle: für die ganze Spalte Tabelle[{node[2]}] schreiben")

    def text(self, node, table, i, sheet):
        """The same formula for Excel."""
        kind = node[0]
        t = lambda n: self.text(n, table, i, sheet)
        if kind == "num":
            return repr(node[1])
        if kind == "str":
            return '"' + node[1].replace('"', '""') + '"'
        if kind == "bool":
            return "TRUE" if node[1] else "FALSE"
        if kind == "par":
            return "(" + t(node[1]) + ")"
        if kind == "neg":
            return "-" + t(node[1])
        if kind == "pct":
            return t(node[1]) + "%"
        if kind == "bin":
            return t(node[2]) + node[1] + t(node[3])
        if kind == "name":
            return str(i + 1) if node[1] == "NR" and table is not None else self.name(node[1])["excel"]
        if kind == "ref":
            _, name, col, extra = node
            if name.upper() == "VOR":
                if i == 0:
                    first = self.text(parse(extra), table, i, sheet)
                    return first if re.fullmatch(r"[\w.$'!]+", first) else f"({first})"
                return table.cell(table.column(col), i - 1, False, sheet)
            if extra is not None and self.keyed(node):
                other = self.table(name)
                return f"INDEX({other.range(other.column(col), sheet)},MATCH({t(self.keyed(node))},{other.range(other.cols[0], sheet)},0))"
            if extra is not None:
                other, c, row = self.lookup(node, table)
                return other.cell(c, row, True, sheet)
            if name:
                other = self.table(name)
                return other.range(other.column(col), sheet)
            return table.range(table.column(col), sheet) if i is None else table.cell(table.column(col), i, False, sheet)
        if node[1] == "XLOOKUP" and len(node[2]) >= 3:                 # older Excel versions have none
            v, keys, out = (t(a) for a in node[2][:3])
            found = f"INDEX({out},MATCH({v},{keys},0))"
            return f"IFERROR({found},{t(node[2][3])})" if len(node[2]) > 3 else found
        return node[1] + "(" + ",".join(t(a) for a in node[2]) + ")"


def operate(op, a, b):
    for v in (a, b):
        if isinstance(v, XlError):
            raise Err(v)
    if op == "&":
        return text_of(a) + text_of(b)
    if op in ("=", "<>"):
        return same(a, b) == (op == "=")
    if op in ("<", ">", "<=", ">="):
        a, b = 0 if a is None else a, 0 if b is None else b
        if isinstance(a, str) != isinstance(b, str):                # Excel: text is greater than any number
            a, b = isinstance(a, str), isinstance(b, str)
        elif isinstance(a, str):
            a, b = a.lower(), b.lower()
        return {"<": a < b, ">": a > b, "<=": a <= b, ">=": a >= b}[op]
    a, b = num(a), num(b)
    return a + b if op == "+" else a - b if op == "-" else a * b if op == "*" else a ** b if op == "^" else div(a, b)


def totals(t):
    """The total row: [(column, formula)]; a name means the sum of that column."""
    if "_summe" not in t.spec:
        out = []
        for s in t.spec.get("summe") or []:
            title, formula = (s, None) if isinstance(s, str) else (s[0], s[1])
            c = t.column(title)
            out.append((c, parse(formula) if formula else ("fn", "SUM", [("ref", "", c["titel"], None)])))
        t.spec["_summe"] = out
    return t.spec["_summe"]


def foot(t, c, k):
    """The text of the total row in a column without a sum."""
    return t.spec["_fuss"].get(id(c)) if "_fuss" in t.spec else "Summe" if k == 0 else None


# ---------- reading files ----------

def source(folder, name):
    p = Path(str(name)).expanduser()
    p = p if p.is_absolute() else folder / p
    if not p.exists():
        known = [f.name for f in folder.glob("*") if f.suffix.lower() in (".xlsx", ".xlsm", ".csv")]
        raise Problem(f'die Datei "{name}" gibt es nicht in {folder}{near(p.name, known) if known else ""}')
    return p


def head_row(rows):
    """The heading: the first row with the most text cells among the first 15, followed by data."""
    best, at = 0, 0
    for i, r in enumerate(rows[:15]):
        n = sum(isinstance(v, str) and v.strip() != "" for v in r)
        if n > best and n >= 0.6 * sum(v not in (None, "") for v in r) and i + 1 < len(rows):
            best, at = n, i
    return at


def is_total(first):
    return isinstance(first, str) and re.match(r"(summe|gesamt|total)\b", first.strip(), re.I) is not None


def read_sheet(path, sheet=None):
    """(sheet name, rows of values, rows of formats, the other sheets' names)"""
    if path.suffix.lower() == ".csv":
        raw = path.read_bytes()
        try:
            text = raw.decode("utf-8-sig")
        except UnicodeDecodeError:
            text = raw.decode("cp1252")
        head = text.split("\n", 1)[0]
        sep = max(";,\t", key=head.count)
        rows = [[None if v == "" else (float(v) if re.fullmatch(r"-?\d+\.\d+", v) and sep == "," else int(v) if re.fullmatch(r"-?[1-9]\d{0,14}|0", v) else read_value(v)) for v in r] for r in csv.reader(text.splitlines(), delimiter=sep)]
        return path.stem, rows, None, []
    if path.suffix.lower() not in (".xlsx", ".xlsm"):
        raise Problem(f"{path.name}: nur .xlsx, .xlsm und .csv")
    import openpyxl
    wb = openpyxl.load_workbook(path, data_only=True)
    if sheet and sheet not in wb.sheetnames:
        raise Problem(f'{path.name} hat kein Blatt "{sheet}"{near(sheet, wb.sheetnames)}')
    ws = wb[sheet] if sheet else max((w for w in wb.worksheets if w.sheet_state == "visible"), key=lambda w: 0 if w.max_row < 2 else 1, default=wb.worksheets[0])
    grid = [[c for c in r] for r in ws.iter_rows()]
    return ws.title, [[serial(c.value) for c in r] for r in grid], [[c.number_format for c in r] for r in grid], wb.sheetnames


def load(folder, name, sheet=None):
    """Columns and values of a file; several files, or all sheets of one (blatt "*"), below each other."""
    many = [(n, sheet) for n in name] if isinstance(name, list) else None
    if sheet == "*":
        many = [(n, sh) for n in (name if isinstance(name, list) else [name]) for sh in read_sheet(source(folder, n))[3] or [None]]
    if many is None:
        return load_one(folder, name, sheet)
    cols, values, count = [], {}, 0
    label = "Quelle"
    for n, sh in many:
        c1, v1, n1 = load_one(folder, n, sh)
        for c in c1:
            if c["titel"] not in values:
                cols.append(c)
                values[c["titel"]] = [None] * count
        for c in cols:
            values[c["titel"]] += v1.get(c["titel"], [None] * n1)
        values.setdefault("\0", []).extend([Path(str(n)).stem if sheet != "*" else f"{Path(str(n)).stem} {sh}" if isinstance(name, list) else str(sh)] * n1)
        count += n1
    label = label if label not in values else "Quelle Datei"
    values[label] = values.pop("\0")
    return cols + [{"titel": label, "ast": None, "format": ""}], values, count


LOADED = {}
LEFT_OUT = {}    # (file, sheet) → its total rows, which are no records


def left_out(folder, name, sheet=None):
    """The total rows of a source, first to last: its row count is without them."""
    return LEFT_OUT.get((str(source(folder, name)), sheet), [])[::-1]


def without(totals):
    return "" if not totals else " (ohne die Summenzeile darunter)" if len(totals) == 1 else f" (ohne die {len(totals)} Summenzeilen darunter)"


def load_one(folder, name, sheet=None):
    path = source(folder, name)
    key = (str(path), sheet)
    if key not in LOADED:
        LOADED[key] = read_table(path, sheet)
    cols, values, n = LOADED[key]
    return [dict(c) for c in cols], {k: list(v) for k, v in values.items()}, n


def read_table(path, sheet=None):
    _, rows, formats, _ = read_sheet(path, sheet)
    if not rows:
        raise Problem(f"{path.name} ist leer")
    at = head_row(rows)
    head = [(k, str(v).strip()) for k, v in enumerate(rows[at]) if v not in (None, "")]
    body = [i for i in range(at + 1, len(rows)) if any(rows[i][k] not in (None, "") for k, _ in head if k < len(rows[i]))]
    while body and is_total(next((rows[body[-1]][k] for k, _ in head if k < len(rows[body[-1]]) and rows[body[-1]][k] not in (None, "")), None)):
        row = rows[body.pop()]                                              # a total row is no record
        LEFT_OUT.setdefault((str(path), sheet), []).append([row[k] if k < len(row) else None for k, _ in head])
    cols, values, seen = [], {}, {}
    for k, title in head:
        seen[title.lower()] = seen.get(title.lower(), 0) + 1
        title = title if seen[title.lower()] == 1 else f"{title} {seen[title.lower()]}"
        fmt = next((formats[i][k] for i in body if k < len(formats[i]) and rows[i][k] is not None), "") if formats else ""
        cols.append({"titel": title, "ast": None, "format": "" if fmt == "General" else fmt})
        values[title] = [rows[i][k] if k < len(rows[i]) else None for i in body]
    return cols, values, len(body)


# ---------- writing a new workbook ----------

def fmt_code(fmt):
    return FORMATS.get(fmt, fmt or "General")


def guess(v):
    return "zahl2" if isinstance(v, float) and v != int(v) else ""


def check_keys(what, spec, allowed):
    for k in spec:
        if k not in allowed and not k.startswith("_"):
            raise Problem(f'{what}: "{k}" gibt es nicht{near(k, allowed)}')


TABLE_KEYS = ("name", "daten", "aus", "blatt", "je", "kreuz", "zeilen", "spalten", "nur", "wenn", "sortiert", "hoechstens", "summe", "hervorheben", "quer", "titel")
SHEET_KEYS = ("name", "titel", "eingaben", "ergebnisse", "tabelle", "tabellen", "diagramm", "diagramme", "hinweis")


def prepare(spec, folder):
    book = Book(spec, folder)
    if not isinstance(spec.get("blaetter"), list) or not spec["blaetter"]:
        raise Problem('"blaetter" fehlt: eine Liste von Blättern, je mit name')
    used = set()
    for s in spec["blaetter"]:
        check_keys("Blatt", s, SHEET_KEYS)
        name = re.sub(r"[\[\]:*?/\\']", " ", str(s.get("name") or "Blatt")).strip()[:31]
        if name.lower() in used:
            raise Problem(f'zwei Blätter heißen "{name}"')
        used.add(name.lower())
        s["name"] = name
        s["_eingaben"], s["_ergebnisse"] = [], []
        for part in ("eingaben", "ergebnisse"):
            for e in s.get(part) or []:
                if not isinstance(e, list) or len(e) < 2:
                    raise Problem(f'{part} auf "{name}": jede Zeile ist [Beschriftung, Wert, Format, Name]')
                label, value, fmt, short = str(e[0]), e[1], (e[2] if len(e) > 2 else "") or "", (e[3] if len(e) > 3 else "") or ""
                fmt = ALIASES.get(fmt, fmt)
                if fmt not in FORMATS:
                    if not short and re.fullmatch(r"[^\W\d]\w*", str(fmt)):
                        fmt, short = "", fmt
                    else:
                        raise Problem(f'"{label}": das Format "{fmt}" gibt es nicht{near(fmt, [f for f in FORMATS if f])}')
                key = re.sub(r"\W+", "_", str(short or label)).strip("_").lower()
                key = "_" + key if re.match(r"\d", key) else key
                if key in book.names and not short:                    # »Ergebnis 2030« on three sheets: only a name given is taken at its word
                    key = next(f"{key}_{k}" for k in range(2, 999) if f"{key}_{k}" not in book.names)
                if key in book.names:
                    raise Problem(f'der Name "{key}" kommt zweimal vor (Namen gelten für die ganze Datei): gib einer Zeile als vierte Angabe einen anderen')
                n = {"label": label, "key": key, "format": fmt, "blatt": name, "excel": key + "_" if re.fullmatch(r"[a-z]{1,3}\d+|r\d*(c\d*)?|c\d*|true|false|wahr|falsch", key) else key}
                if isinstance(value, str) and value.lstrip().startswith("="):
                    n["ast"] = parse(value)
                else:
                    n["wert"] = read_value(value, fmt)
                    if fmt.startswith("prozent") and isinstance(n["wert"], (int, float)) and abs(n["wert"]) >= 2:
                        raise Problem(f'"{label}": {n["wert"]} wären {show(n["wert"], fmt)} – schreib "{str(value).replace(".", ",")} %" oder {round(n["wert"] / 100, 8)}')
                book.names[key] = n
                s["_" + part].append(n)
        lists = ([s["tabelle"]] if s.get("tabelle") else []) + list(s.get("tabellen") or [])
        s["_tabellen"] = []
        for k, t in enumerate(lists):
            check_keys(f'Tabelle auf "{name}"', t, TABLE_KEYS)
            if k and not t.get("name"):
                raise Problem(f'die zweite Tabelle auf "{name}" braucht einen name')
            tab = Table(book, name, t)
            if book.find(tab.name):
                raise Problem(f'zwei Tabellen heißen "{tab.name}"')
            book.tables.append(tab)
            s["_tabellen"].append(tab)
    # »Fällig 2027« taken from the file, but its condition names a column that only the sheet with that
    # file has (»Jahr«): take that sheet instead
    for t in book.tables:
        if not isinstance(t.spec.get("aus"), str):
            continue
        rich = next((o for o in book.tables if o is not t and o.spec.get("aus") == t.spec["aus"] and o.spec.get("spalten") and not any(o.spec.get(k) for k in ("wenn", "nur", "hoechstens"))), None)
        if rich is None:
            continue
        own = {str(c[0] if isinstance(c, list) else c.get("titel") if isinstance(c, dict) else c).lower() for c in t.spec.get("spalten") or []}
        used_here = {m.lower() for m in re.findall(r"(?<![\w])\[([^\[\];]+)", json.dumps([t.spec.get(k) for k in ("wenn", "sortiert", "spalten", "hervorheben")], ensure_ascii=False, default=str))} | {str(x).lower() for x in t.spec.get("nur") or []}
        extra = {str(c[0] if isinstance(c, list) else c.get("titel") if isinstance(c, dict) else c).lower() for c in rich.spec["spalten"]}
        if (used_here & extra) - own:
            t.spec["aus"] = rich.name
    # a table called like a file that lies there (»Kredite[Betrag]« with kredite.xlsx): that file as a sheet
    files = {p.stem.lower(): p for p in sorted(folder.glob("*")) if p.suffix.lower() in (".csv", ".xlsm", ".xlsx") and not p.name.startswith(("~", "."))}
    for name in dict.fromkeys(re.findall(r"([^\W\d][\w.]*)\[", json.dumps(spec["blaetter"], ensure_ascii=False, default=str)) + [str(t.spec[k]) if k == "aus" else str(t.spec[k].get("aus")) for t in book.tables for k in ("aus", "kreuz") if isinstance(t.spec.get(k), str if k == "aus" else dict)]):
        if name.lower() in files and book.find(name) is None and name.lower() not in used:
            s = {"name": name[:31], "_eingaben": [], "_ergebnisse": [], "tabelle": {"aus": str(files[name.lower()])}}
            s["_tabellen"] = [Table(book, s["name"], s["tabelle"])]
            book.tables += s["_tabellen"]
            spec["blaetter"].append(s)
    return book


def lay_out(book):
    for s in book.spec["blaetter"]:
        r = 2 if s.get("titel") else 0
        for part in ("_eingaben", "_ergebnisse"):
            for n in s[part]:
                n["zeile"] = r
                r += 1
            r += 1 if s[part] else 0
        for t in s["_tabellen"]:
            t.build()
            if t.spec.get("titel") or len(s["_tabellen"]) > 1:
                t.title_row = r
                r += 1
            else:
                t.title_row = None
            t.top = r
            r += (len(t.cols) if t.quer else t.n + 1 + bool(t.spec.get("summe"))) + 1
        s["_ende"] = r


def write(book, path):
    import xlsxwriter
    wb = xlsxwriter.Workbook(str(path), {"use_future_functions": True})
    cache = {}

    def look(**k):
        key = json.dumps(k, sort_keys=True)
        if key not in cache:
            cache[key] = wb.add_format({"font_name": "Calibri", "font_size": 11, "valign": "vcenter", **k})
        return cache[key]

    problems = []
    sheets = {s["name"]: wb.add_worksheet(s["name"]) for s in book.spec["blaetter"]}
    for s in book.spec["blaetter"]:
        for n in s["_eingaben"] + s["_ergebnisse"]:
            wb.define_name(n["excel"], f"='{s['name']}'!$B${n['zeile'] + 1}")
    for s in book.spec["blaetter"]:
        ws, name, width = sheets[s["name"]], s["name"], {}

        def put(r, c, v, formula=None, wide=True, **k):
            f = look(**k)
            if formula is not None:
                if isinstance(v, XlError):
                    problems.append(f"'{name}'!{letter(c)}{r + 1} ergibt {v}")
                ws.write_formula(r, c, formula, f, "" if v is None else str(v) if isinstance(v, XlError) else v)
            elif v is None or v == "":
                ws.write_blank(r, c, None, f)
            elif isinstance(v, bool):
                ws.write_boolean(r, c, v, f)
            elif isinstance(v, (int, float)):
                ws.write_number(r, c, v, f)
            else:
                ws.write_string(r, c, str(v), f)
            if wide:
                width[c] = max(width.get(c, 0), min(48, len(show(v, k.get("num_format", "")) if v is not None else "") * (1.12 if k.get("bold") else 1) + 3))

        if s.get("titel"):
            put(0, 0, str(s["titel"]), wide=False, bold=True, font_size=15, font_color="#123A54")
        for part in ("_eingaben", "_ergebnisse"):
            for n in s[part]:
                v = book.compute(("name", n["key"]), None, 0) if "ast" in n else n["wert"]
                n["wert"] = v
                n["format"] = n["format"] or guess(v)
                put(n["zeile"], 0, n["label"], bold=part == "_ergebnisse")
                extra = {"bg_color": "#FFF7D6", "border": 1, "border_color": "#E5D9A8"} if part == "_eingaben" and "ast" not in n else {"bold": True} if part == "_ergebnisse" else {}
                put(n["zeile"], 1, v, "=" + book.text(n["ast"], None, 0, name) if "ast" in n else None, num_format=fmt_code(n["format"]), **extra)
        for t in s["_tabellen"]:
            if t.title_row is not None:
                put(t.title_row, 0, str(t.spec.get("titel") or t.name), wide=False, bold=True, font_size=12, font_color="#123A54")
            place = (lambda k, i: (t.top + k, t.left + 1 + i)) if t.quer else (lambda k, i: (t.top + 1 + i, t.left + k))
            for k, c in enumerate(t.cols):
                sample = [t.value(c, i) for i in range(min(t.n, 50))]
                if not c["format"]:
                    c["format"] = "zahl2" if any(guess(v) for v in sample) else ""
                right = any(isinstance(v, (int, float)) for v in sample) and not t.quer
                year = t.quer and k == 0
                put(*((t.top + k, t.left) if t.quer else (t.top, t.left + k)), c["titel"], bold=True, **({"bg_color": "#123A54", "font_color": "#FFFFFF"} if not t.quer or k == 0 else {}),
                    **({"align": "right", "indent": 2 if t.n and len(s["_tabellen"]) == 1 and not t.quer else 0} if right else {}), **({} if t.quer else {"text_wrap": False}))
                code = fmt_code(c["format"])
                for i in range(t.n):
                    v = t.value(c, i)
                    formula = None if c["ast"] is None or c["ast"] == ("name", "NR") else "=" + book.text(c["ast"], t, i, name)
                    put(*place(k, i), v, formula, num_format=code, **({"bg_color": "#123A54", "font_color": "#FFFFFF", "bold": True, "align": "right"} if year else {}))
            sums = totals(t)
            if sums:
                have = {id(c): ast for c, ast in sums}
                for k, c in enumerate(t.cols):
                    line = {"bold": True, **({"left": 1} if t.quer else {"top": 1}), "bg_color": "#EEF3F7"}
                    if id(c) in have:
                        v = book.compute(have[id(c)], t, None)
                        put(*place(k, t.n), v, None if have[id(c)][0] == "num" else "=" + book.text(have[id(c)], t, None, name), num_format=fmt_code(c["format"]), **line)
                    else:
                        put(*place(k, t.n), foot(t, c, k), **line)
            for h in t.spec.get("hervorheben") or []:
                check_keys("hervorheben", h, ("wenn", "farbe", "spalte"))
                if h.get("farbe", "rot") not in COLOURS:
                    raise Problem(f'die Farbe "{h["farbe"]}" gibt es nicht{near(h["farbe"], COLOURS)}')
                bg, fg = COLOURS[h.get("farbe", "rot")]
                own = re.match(r"\s*(>=|<=|<>|>|<|=)\s*(-?\d+(?:\.\d+)?)\s*$", str(h["wenn"]))
                if own and t.n:                                        # »>6000«: every figure by its own value
                    names = h.get("spalte") or [c["titel"] for c in t.cols[1:] if c["ast"] is not None and c["titel"] not in ("Gesamt", "Summe je Zeile")]
                    h["_anzahl"] = 0
                    for c in (t.column(str(x)) for x in (names if isinstance(names, list) else [names])):
                        k = t.cols.index(c)
                        ws.conditional_format(*place(k, 0), *place(k, t.n - 1), {"type": "cell", "criteria": own[1], "value": float(own[2]), "format": wb.add_format({"bg_color": bg, "font_color": fg})})
                        h["_anzahl"] += sum(operate(own[1], v or 0, float(own[2])) for v in t.values(c["titel"]) if not isinstance(v, str))
                    continue
                cond = parse(h["wenn"])
                if t.n:
                    [book.truth(cond, t, i) for i in range(t.n)]
                    ks = [t.cols.index(t.column(h["spalte"]))] * 2 if h.get("spalte") else [0, len(t.cols) - 1]
                    # relative to the first cell: the running part without $, the other with
                    rel = re.sub(r"(?<![$A-Z!])([A-Z]{1,3})(\d+)(?![\d(])", r"\1$\2" if t.quer else r"$\1\2", book.text(cond, t, 0, name))
                    ws.conditional_format(*place(ks[0], 0), *place(ks[1], t.n - 1), {"type": "formula", "criteria": "=" + rel, "format": wb.add_format({"bg_color": bg, "font_color": fg})})
                    h["_anzahl"] = sum(book.truth(cond, t, i) for i in range(t.n))
        only = s["_tabellen"][0] if len(s["_tabellen"]) == 1 else None
        if only and not only.quer and only.n:
            if not s["_eingaben"] and not s["_ergebnisse"] or only.n > 25:
                ws.freeze_panes(only.top + 1, 0)
            ws.autofilter(only.top, only.left, only.top + only.n, only.left + len(only.cols) - 1)
        elif only and only.quer:
            ws.freeze_panes(0, 1)
        for c, w in width.items():
            ws.set_column(c, c, max(10, w))
        right = max([1] + [t.left + (t.n + 1 + bool(t.spec.get("summe")) if t.quer else len(t.cols)) for t in s["_tabellen"]])
        charts = ([s["diagramm"]] if s.get("diagramm") else []) + list(s.get("diagramme") or [])
        beside = not (only and only.quer) and right <= 9
        for k, d in enumerate(charts):
            chart = make_chart(wb, book, s, d)
            if beside:
                ws.insert_chart(k * 18 + (only.top if only else 0), right + 1, chart)
            else:
                ws.insert_chart(s["_ende"] + k * 18 + 1, 0, chart)
        if s.get("hinweis"):
            put(s["_ende"] + (0 if beside or not charts else len(charts) * 18 + 1), 0, str(s["hinweis"]), wide=False, italic=True, font_color="#5C8398")
        ws.hide_gridlines(2)
        ws.set_landscape()
        ws.set_paper(9)
        ws.fit_to_pages(1, 0)
    wb.close()
    return problems


def make_chart(wb, book, s, d):
    check_keys("diagramm", d, ("art", "titel", "x", "y", "aus", "format"))
    kind = str(d.get("art", "saeule")).lower()
    if kind not in CHARTS:
        raise Problem(f'das Diagramm "{kind}" gibt es nicht{near(kind, CHARTS)}')
    t = book.table(d["aus"]) if d.get("aus") else s["_tabellen"][0] if s["_tabellen"] else None
    if t is None:
        raise Problem(f'das Diagramm auf "{s["name"]}" braucht eine Tabelle: aus')
    x = t.column(str(d["x"])) if d.get("x") else t.cols[0]
    ys = d.get("y") or [c["titel"] for c in t.cols if c is not x and any(isinstance(v, (int, float)) for v in t.values(c["titel"]))][:3]
    ys = [t.column(str(y)) for y in (ys if isinstance(ys, list) else [ys])]
    base, sub = CHARTS[kind]
    chart = wb.add_chart({"type": base, **({"subtype": sub} if sub else {})})
    palette = ["#0F8B8D", "#123A54", "#F2A541", "#7A9E9F", "#B5483A", "#5C8398"]
    for k, y in enumerate(ys[:1] if base == "pie" else ys):
        series = {"name": "=" + (lambda c: f"'{t.sheet}'!${letter(t.left)}${t.top + c + 1}" if t.quer else f"'{t.sheet}'!${letter(t.left + c)}${t.top + 1}")(t.cols.index(y)),
                  "categories": "=" + t.range(x), "values": "=" + t.range(y)}
        if base == "pie":
            series["data_labels"] = {"percentage": True}
            series["points"] = [{"fill": {"color": palette[i % 6]}} for i in range(t.n)]
        elif base == "line":
            series.update(line={"color": palette[k % 6], "width": 2.25}, marker={"type": "circle", "size": 5} if t.n < 30 else {"type": "none"})
        else:
            series.update(fill={"color": palette[k % 6]}, gap=60)
        chart.add_series(series)
    chart.set_title({"name": str(d.get("titel") or s["name"]), "name_font": {"size": 13, "color": "#123A54"}, "overlay": False})
    if base != "pie":
        code = fmt_code(ys[0]["format"])
        value = {"num_format": code.replace("0.00", "0") if "€" in code else code, "major_gridlines": {"visible": True, "line": {"color": "#E3E9EE"}}, "line": {"none": True}}
        names = {"num_format": fmt_code(x["format"]), "major_gridlines": {"visible": False}, **({"interval_unit": max(1, t.n // 15)} if t.n > 20 else {})}
        if "€" in code and max((abs(v) for y in ys for v in t.values(y["titel"]) if isinstance(v, (int, float))), default=0) >= 2e6:
            value["num_format"] = '#,##0.0,," Mio. €"'                 # full figures run into each other
        # Bars and areas start at zero: cut off, a small difference looks like a big one. Excel does so by
        # itself unless all values lie close together; only then it is fixed, for a fixed zero hides bars
        # that turn negative when an input changes (win-test, Beta 293)
        shown = [v for y in ys for v in t.values(y["titel"]) if isinstance(v, (int, float))]
        if base != "line" and shown and min(shown) > 0.75 * max(shown) > 0:
            value["min"] = 0
        if base == "bar":                                              # the first row on top
            chart.set_x_axis({**value, "label_position": "high"})
            chart.set_y_axis({**names, "reverse": True})
        else:
            chart.set_y_axis(value)
            chart.set_x_axis(names)
        chart.set_legend({"none": True} if len(ys) == 1 else {"position": "bottom"})
    chart.set_size({"width": 640, "height": 340})
    return chart


# ---------- changing a workbook that exists ----------

CHANGE_KEYS = ("aendern", "datei", "blatt", "neue_spalten", "setzen", "neue_zeilen", "loeschen", "summe", "hervorheben")


def change(spec, folder, out):
    import copy
    import openpyxl
    from openpyxl.formatting.rule import FormulaRule
    from openpyxl.styles import Border, Font, PatternFill, Side
    check_keys("aendern", spec, CHANGE_KEYS)
    path = source(folder, spec["aendern"])
    if path.suffix.lower() not in (".xlsx", ".xlsm"):
        raise Problem("ändern geht nur mit .xlsx und .xlsm; eine CSV mit \"aus\" in eine neue Datei holen")
    wb = openpyxl.load_workbook(path, keep_vba=path.suffix.lower() == ".xlsm")
    title, rows, _, names = read_sheet(path, spec.get("blatt"))
    ws, at = wb[title], head_row(rows)
    cols, values, n = load(folder, path, title)
    pos = {}
    k = 0
    for c, v in enumerate(rows[at]):
        if v not in (None, ""):
            pos[cols[k]["titel"]] = c + 1
            k += 1
    first = at + 2                                                     # row 1 of the data, counted as Excel does
    last = first + n - 1
    if any(rows[i][pos[cols[0]["titel"]] - 1] in (None, "") and all(rows[i][p - 1] in (None, "") for p in pos.values()) for i in range(at + 1, at + 1 + n) if i < len(rows)):
        raise Problem(f'im Blatt "{title}" stehen Leerzeilen zwischen den Daten: dafür ein eigenes kurzes Skript schreiben (office-files)')
    total = last + 1 if last < ws.max_row and is_total(next((rows[last][p - 1] for p in pos.values() if last < len(rows) and rows[last][p - 1] not in (None, "")), None)) else None
    if total is None and any(ws.cell(last + 1, p).value not in (None, "") for p in pos.values()) and last < ws.max_row:
        raise Problem(f'unter den Daten in "{title}" steht noch etwas ab Zeile {last + 1}: dafür ein eigenes kurzes Skript schreiben (office-files)')
    book = Book(spec, folder)
    t = Table(book, title, {"name": title})
    t.cols, t.data, t.n, t.top, t.left = cols, values, n, at, 0
    book.tables.append(t)
    column_at = lambda c: pos[c["titel"]]
    t.cell = lambda c, i, fix=True, of=None: (lambda a: a if of == title else f"'{title}'!{a}")((("$" if fix else "") + letter(column_at(c) - 1) + ("$" if fix else "") + str(first + i)))
    done, right = [], max(pos.values())

    def style(src, dst):
        if src.has_style:
            dst._style = copy.copy(src._style)

    drop = []
    if spec.get("loeschen"):
        cond = parse(spec["loeschen"]["wenn"] if isinstance(spec["loeschen"], dict) else spec["loeschen"])
        drop = [i for i in range(n) if book.truth(cond, t, i)]
    if (drop or spec.get("neue_zeilen")) and any(isinstance(c.value, str) and c.value.startswith("=") for r in ws.iter_rows(min_row=first, max_row=last) for c in r):
        raise Problem("das Blatt hat Formeln in den Datenzeilen; Zeilen einfügen oder löschen würde sie verschieben: dafür ein eigenes kurzes Skript schreiben (office-files)")
    for s in spec.get("setzen") or []:
        cond = parse(s.get("wenn") or "")
        hit = [i for i in range(n) if book.truth(cond, t, i)]
        if not hit:
            raise Problem(f'keine Zeile erfüllt {s["wenn"]}')
        for key, v in s.items():
            if key == "wenn":
                continue
            c = t.column(key)
            for i in hit:
                cell = ws.cell(first + i, column_at(c))
                ast = parse(v) if isinstance(v, str) and v.startswith("=") else None
                new = book.compute(ast, t, i) if ast else read_value(v, "datum" if re.search("[dy]", c["format"].lower()) and "0" not in c["format"] else "")
                fmt = cell.number_format
                cell.value = "=" + book.text(ast, t, i, title) if ast else as_date(new) if isinstance(new, (int, float)) and re.search("[dy]", fmt.lower()) and "0" not in fmt else new
                cell.number_format = fmt
                values[c["titel"]][i] = new
        t.memo = {}
        done.append(f"{len(hit)} Zeile(n) geändert")
    if drop or spec.get("neue_zeilen"):
        sums = [ws.cell(total, p).value for p in range(1, right + 1)] if total else None
        extra = []
        for r in spec.get("neue_zeilen") or []:
            r = dict(zip([c["titel"] for c in cols], r)) if isinstance(r, list) else r
            extra.append({t.column(k)["titel"]: read_value(v) for k, v in r.items()})
        keep = [i for i in range(n) if i not in set(drop)]
        for c in cols:
            values[c["titel"]] = [values[c["titel"]][i] for i in keep] + [e.get(c["titel"]) for e in extra]
        looks = [[copy.copy(ws.cell(first + i, p)._style) for p in range(1, right + 1)] for i in keep] + [[copy.copy(ws.cell(last, p)._style) for p in range(1, right + 1)] for _ in extra]
        foot = [copy.copy(ws.cell(total, p)._style) for p in range(1, right + 1)] if total else None
        t.n, t.memo = len(keep) + len(extra), {}
        for i in range(max(n, t.n) + 1 + bool(total)):
            for p in range(1, right + 1):
                cell = ws.cell(first + i, p)
                cell.value = None
                if i < t.n:
                    cell._style = looks[i][p - 1]
                elif i == t.n and total:
                    cell._style = foot[p - 1]
                else:
                    cell._style = copy.copy(ws.cell(ws.max_row + 5, p)._style)
        for c in cols:
            for i, v in enumerate(values[c["titel"]]):
                cell = ws.cell(first + i, column_at(c))
                fmt = cell.number_format
                cell.value = as_date(v) if isinstance(v, (int, float)) and re.search("[dy]", fmt.lower()) and "0" not in fmt else v
        if total:
            old_last, total = last, first + t.n
            for p, v in enumerate(sums, 1):
                ws.cell(total, p).value = re.sub(rf"(\$?[A-Z]{{1,3}}\$?){old_last}\b", rf"\g<1>{first + t.n - 1}", v) if isinstance(v, str) and v.startswith("=") else v
        n, last = t.n, first + t.n - 1
        done += ([f"{len(drop)} Zeile(n) gelöscht"] if drop else []) + ([f"{len(extra)} Zeile(n) ergänzt"] if extra else [])
    for spec_col in spec.get("neue_spalten") or []:
        c = t.make_column(spec_col)
        if c["ast"] is None:
            raise Problem(f'die neue Spalte "{c["titel"]}" braucht eine Formel (beginnt mit =)')
        if c["titel"] in pos:
            raise Problem(f'die Spalte "{c["titel"]}" gibt es schon')
        right += 1
        pos[c["titel"]] = right
        t.cols.append(c)
        head = ws.cell(at + 1, right, c["titel"])
        style(ws.cell(at + 1, right - 1), head)
        found = [t.value(c, i) for i in range(n)]
        c["format"] = c["format"] or ("zahl2" if any(guess(v) for v in found) else "")
        for i in range(n):
            cell = ws.cell(first + i, right, "=" + book.text(c["ast"], t, i, title))
            style(ws.cell(first + i, right - 1), cell)
            cell.number_format = fmt_code(c["format"])
        if total:
            style(ws.cell(total, right - 1), ws.cell(total, right))
        ws.column_dimensions[letter(right - 1)].width = max(12, len(c["titel"]) + 3)
        if ws.auto_filter.ref:
            ws.auto_filter.ref = f"{ws.auto_filter.ref.split(':')[0]}:{letter(right - 1)}{last}"
        done.append(f'Spalte "{c["titel"]}" ergänzt')
    if spec.get("summe"):
        t.spec["summe"] = spec["summe"]
        row = total or last + 1
        if not total:
            for p in range(1, right + 1):
                cell = ws.cell(row, p)
                style(ws.cell(last, p), cell)
                cell.font = Font(name=cell.font.name, size=cell.font.size, bold=True)
                cell.border = Border(top=Side(style="thin"))
        for c, ast in totals(t):
            cell = ws.cell(row, column_at(c), "=" + book.text(ast, t, None, title))
            cell.number_format = fmt_code(c["format"])
        label = ws.cell(row, min(pos.values()))
        if label.value in (None, "") and not any(column_at(c) == min(pos.values()) for c, _ in totals(t)):
            label.value, label.number_format = "Summe", "General"
        done.append("Summenzeile " + ("ergänzt" if total else "angefügt"))
    for h in spec.get("hervorheben") or []:
        check_keys("hervorheben", h, ("wenn", "farbe", "spalte"))
        bg, fg = COLOURS.get(h.get("farbe", "rot"), COLOURS["rot"])
        cond = parse(h["wenn"])
        count = sum(book.truth(cond, t, i) for i in range(n))
        rel = re.sub(r"(?<![$A-Z!])([A-Z]{1,3})(\d+)(?![\d(])", r"$\1\2", book.text(cond, t, 0, title))
        a, b = (letter(pos[t.column(h["spalte"])["titel"]] - 1),) * 2 if h.get("spalte") else (letter(min(pos.values()) - 1), letter(right - 1))
        ws.conditional_formatting.add(f"{a}{first}:{b}{last}", FormulaRule(formula=[rel], fill=PatternFill("solid", bgColor=bg[1:]), font=Font(color=fg[1:])))
        done.append(f"{count} von {n} Zeilen hervorgehoben")
    for c in t.cols:                                                   # no ### where a figure or date does not fit
        dim = ws.column_dimensions[letter(pos[c["titel"]] - 1)]
        need = max((len(show(v, c["format"])) for v in t.values(c["titel"])[:2000] if isinstance(v, (int, float))), default=0)
        if spec.get("summe") and any(c is x for x, _ in totals(t)):
            need = max(need, len(show(book.compute(dict((id(x), a) for x, a in totals(t))[id(c)], t, None), c["format"])) + 1)
        if need + 2 > (dim.width or 8.4):
            dim.width = need + 2
    if not done:
        raise Problem("nichts zu ändern: neue_spalten, setzen, neue_zeilen, loeschen, summe oder hervorheben angeben")
    target = goal(spec, folder, out, path.stem + "-neu" + path.suffix)
    if target.resolve() == path.resolve():
        raise Problem("die neue Datei hätte denselben Namen wie das Original: gib unter datei einen anderen an")
    wb.save(target)
    # openpyxl writes formulas without their value: put ours in, so that previews show them
    fill = {}
    for c in t.cols:
        if c["ast"] is not None:
            fill.update({f"{letter(pos[c['titel']] - 1)}{first + i}": t.value(c, i) for i in range(n)})
    for c, ast in totals(t) if spec.get("summe") else []:
        fill[f"{letter(column_at(c) - 1)}{total or last + 1}"] = book.compute(ast, t, None)
    if total:                                                          # a sum that was there, over the rows as they are now
        for c in cols:
            f, col = ws.cell(total, column_at(c)).value, letter(column_at(c) - 1)
            if f"{col}{total}" not in fill and isinstance(f, str) and re.fullmatch(rf"=(SUM|SUBTOTAL\((9|109),)?\(?{col}{first}:{col}{last}\)", f.replace("$", ""), re.I):
                fill[f"{col}{total}"] = math.fsum(v for v in t.values(c["titel"]) if isinstance(v, (int, float)))
    keep_values(target, path, title, wb.sheetnames, fill, bool(drop or spec.get("neue_zeilen") or spec.get("setzen")))
    bad = [f"{a} ergibt {v}" for a, v in fill.items() if isinstance(v, XlError)]
    return target, book, t, done, bad


def keep_values(target, original, sheet, names, fill, changed):
    """The worked-out value beside every formula we wrote; formulas that were there keep their old one."""
    import openpyxl
    old = {}
    wb = openpyxl.load_workbook(original, data_only=True)
    if not changed:
        for w in wb.worksheets:
            old[w.title] = {c.coordinate: serial(c.value) for r in w.iter_rows() for c in r if c.value is not None}
    tmp = target.with_name(target.name + ".tmp")
    with zipfile.ZipFile(target) as src, zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as dst:
        for item in src.infolist():
            raw = src.read(item)
            m = re.fullmatch(r"xl/worksheets/sheet(\d+)\.xml", item.filename)
            if m and int(m[1]) <= len(names):
                name = names[int(m[1]) - 1]
                have = {**old.get(name, {}), **(fill if name == sheet else {})}

                def value(k):
                    v = have.get(k[1])
                    if v is None or v == "" or not isinstance(v, (int, float, str)):
                        return k[0]
                    kind = "b" if isinstance(v, bool) else "e" if isinstance(v, XlError) else "str" if isinstance(v, str) else "n"
                    attrs = re.sub(r'\st="[^"]*"', "", k[2])
                    text = str(int(v)) if kind == "b" else repr(v) if kind == "n" else str(v).replace("&", "&amp;").replace("<", "&lt;")
                    return f'<c r="{k[1]}"{attrs} t="{kind}">{k[3]}<v>{text}</v></c>'

                raw = re.sub(r'<c r="([A-Z]+\d+)"([^>]*)>(<f>[^<]*</f>)<v\s*/?>(?:</v>)?</c>', value, raw.decode("utf-8")).encode("utf-8")
            dst.writestr(item, raw)
    tmp.replace(target)


# ---------- results ----------

def goal(spec, folder, out, default):
    name = Path(str(spec.get("datei") or default)).expanduser()
    if name.suffix.lower() not in (".xlsx", ".xlsm"):
        name = name.with_name(name.name + ".xlsx")
    target = name if name.is_absolute() else (Path(out).expanduser() if out else folder) / name
    target.parent.mkdir(parents=True, exist_ok=True)
    return target


def table_lines(book, t, most=40):
    sums = {id(c): ast for c, ast in totals(t)}
    lines = ["| " + " | ".join(c["titel"].replace("|", "/") for c in t.cols) + " |", "|" + "---|" * len(t.cols)]
    for i in range(min(t.n, most)):
        lines.append("| " + " | ".join(show(t.value(c, i), c["format"]).replace("|", "/") for c in t.cols) + " |")
    if t.n > most:
        lines.append(f"| … {t.n - most} weitere Zeilen |")
    if sums:
        lines.append("| " + " | ".join(show(book.compute(sums[id(c)], t, None), c["format"]) if id(c) in sums else foot(t, c, k) or "" for k, c in enumerate(t.cols)) + " |")
    return lines


def report(target, book, bad, done=()):
    """What the answer needs. Texts from the user's files never go to the shell (only `read` is checked
    in full): tables with text go to a file beside the result."""
    print(f"ok: {target}")
    for d in done:
        print(d)
    long = []
    for s in book.spec.get("blaetter") or []:
        for n in s["_eingaben"] + s["_ergebnisse"]:
            if "ast" in n:
                print(f"{n['label']} = {show(n['wert'], n['format'])}")
    for t in book.tables:
        numeric = all(not isinstance(v, str) or isinstance(v, XlError) for c in t.cols for v in t.values(c["titel"]))
        marked = [f"{h['_anzahl']} hervorgehoben" for h in t.spec.get("hervorheben") or [] if "_anzahl" in h]
        print(f"Tabelle {t.name}: {t.n} Zeilen" + (", " + ", ".join(marked) if marked else "")
              + "".join(f" · Summe {c['titel']} {show(book.compute(ast, t, None), c['format'])}" for c, ast in totals(t)))
        if numeric and t.n <= 12:
            print("\n".join(table_lines(book, t)))
        elif not numeric:
            long += [f"## {t.name} ({t.n} Zeilen)", ""] + table_lines(book, t) + [""]
    if long:
        digest = hashlib.sha256(target.read_bytes()).hexdigest()[:8]      # named like doc2md's text versions, which tidies them
        here = Path.cwd().resolve()                                    # the chat's folder, not the user's folder of results
        base = here if here in target.resolve().parents else target.parent
        side = base / ".opencode" / "files" / f"{target.stem}.werte.{digest}.md"
        side.parent.mkdir(parents=True, exist_ok=True)
        side.write_text("\n".join([f"# Werte aus {target.name}", ""] + long), encoding="utf-8")
        print(f"Werte der Tabellen zum Lesen mit read: {side}")
    for t in book.tables:                                              # »unverändert übernommen« was said of a table without its total row
        names = t.spec.get("aus")
        for name in names if isinstance(names, list) else [names]:
            if isinstance(name, str) and book.find(name) in (None, t) and not t.spec.get("summe"):
                if any(path == str(source(book.folder, name)) and t.spec.get("blatt") in (sheet, "*") for path, sheet in LEFT_OUT):
                    print(f"nicht übernommen aus {Path(name).name}: die Summenzeile der Vorlage (Tabelle {t.name} hat keine)")
    for b in bad[:5]:
        print("warning: " + b)
    if len(bad) > 5:
        print(f"warning: und {len(bad) - 5} weitere Zellen mit Fehlerwert")


def info(path):
    """Structure only: names of sheets and columns, formats, number of rows."""
    _, _, _, names = read_sheet(path)
    for name in names or [None]:
        try:
            cols, values, n = load(path.parent, path, name)
        except Problem:
            print(f"Blatt {name}: leer")
            continue
        print(f"Blatt {name or path.stem}: {n} Zeilen" + without(left_out(path.parent, path, name)))
        for c in cols:
            v = [x for x in values[c["titel"]] if x not in (None, "")]
            kind = "Datum" if v and isinstance(v[0], (int, float)) and re.search("[dy]", c["format"].lower()) and "0" not in c["format"] else "Zahl" if v and all(isinstance(x, (int, float)) for x in v) else "Text"
            print(f"  [{c['titel']}] {kind}" + (f", Format {c['format']}" if kind == "Zahl" and c["format"] else "") + (f", {n - len(v)} leer" if len(v) < n else "") + (f", {len(set(map(key_of, v)))} verschiedene" if kind == "Text" else ""))


def analyse(paths, amount=None, key=None, picks=()):
    """The evaluations one usually asks for, worked out at once and written beside the file for `read`."""
    folder = Path.cwd()
    path = source(folder, paths[0])
    cols, values, n = load(folder, path)
    if not n:
        raise Problem(f"{path.name} hat keine Zeilen")
    titles = {c["titel"]: c for c in cols}
    is_date = lambda c: bool(re.search("[dy]", c["format"].lower())) and "0" not in c["format"]
    numeric = [c for c in cols if not is_date(c) and any(isinstance(v, (int, float)) for v in values[c["titel"]]) and not any(isinstance(v, str) for v in values[c["titel"]])]
    distinct = {c["titel"]: len({key_of(v) for v in values[c["titel"]] if v not in (None, "")}) for c in cols}
    percent = [c for c in numeric if "%" in c["format"]]
    groups = [c for c in cols if not is_date(c) and 1 < distinct[c["titel"]] <= (30 if c not in numeric else 12) and distinct[c["titel"]] < n * 0.7 and c not in percent]
    figures = [c for c in numeric if c not in percent and c not in groups and not re.search(r"(nr|nummer|id|plz|jahr)\.?$", c["titel"], re.I)]
    if amount:
        if amount not in titles:
            raise Problem(f'keine Spalte "{amount}"{near(amount, titles)}')
        main_col = titles[amount]
    else:
        main_col = next((c for c in figures if "€" in c["format"]), max(figures, key=lambda c: sum(num(v) for v in values[c["titel"]]), default=None))
    A = [num(v) for v in values[main_col["titel"]]] if main_col else [1] * n
    what, fa = (main_col["titel"], main_col["format"] if main_col["format"] else "zahl2" if any(guess(a) for a in A) else "zahl") if main_col else ("", "zahl")
    fa = "eur0" if "€" in fmt_code(fa) and all(a == int(a) for a in A) else fa
    whole = math.fsum(A)
    out = [f"# Analyse {path.name}", "", f"{n} Zeilen" + (f" · Summe {what}: {show(whole, fa)} · Durchschnitt {show(whole / n, fa)} · Median {show(FUNCS['MEDIAN'](A), fa)} · kleinster {show(min(A), fa)} · größter {show(max(A), fa)}" if main_col else ""), ""]
    foot = left_out(folder, path)
    for row in foot:
        out.append("Summenzeile der Datei (nicht mitgezählt): " + " · ".join(f"{c['titel']}: {show(v, c['format'])}" for c, v in zip(cols, row) if v not in (None, "")))
    said = foot[0][cols.index(main_col)] if len(foot) == 1 and main_col else None
    if isinstance(said, (int, float)) and abs(said - whole) >= 0.005:
        exact = fa if show(said, fa) != show(whole, fa) else "zahl2"
        out.append(f"Achtung: In der Summenzeile der Datei steht für {what} {show(said, exact)}, die Zeilen ergeben {show(whole, exact)}")
    weighted = lambda c, rows: (lambda w: math.fsum(num(values[c["titel"]][i]) * A[i] for i in rows) / w if w else 0)(math.fsum(A[i] for i in rows))
    for c in percent:
        v = values[c["titel"]]
        out.append(f"{c['titel']}: nach {what or 'Zeilen'} gewichtet {show(weighted(c, range(n)), 'prozent')} · einfacher Durchschnitt {show(mean(picked(v, range(n))), 'prozent')} · {show(min(picked(v, range(n))), 'prozent')} bis {show(max(picked(v, range(n))), 'prozent')}")
    empty = [f"{c['titel']} ({sum(v in (None, '') for v in values[c['titel']])})" for c in cols if any(v in (None, "") for v in values[c["titel"]])]
    ids = next((c for c in cols if c not in numeric and not is_date(c) and distinct[c["titel"]] >= n * 0.98), None)
    if empty:
        out.append("Leere Felder: " + ", ".join(empty))
    if ids and distinct[ids["titel"]] < n:
        out.append(f"Achtung: {ids['titel']} kommt nicht überall nur einmal vor ({n - distinct[ids['titel']]} doppelt)")
    line = lambda cells: "| " + " | ".join(str(x).replace("|", "/") for x in cells) + " |"

    def block(title, first, parts, order=None):
        """parts: [(label, rows)]"""
        head = [first, "Anzahl"] + ([what, "Anteil"] if main_col else ["Anteil"]) + [f"{c['titel']} (gewichtet)" for c in percent]
        out.extend(["", f"## {title}", "", line(head), "|" + "---|" * len(head)])
        for label, rows in sorted(parts, key=order) if order else parts:
            s = math.fsum(A[i] for i in rows)
            out.append(line([label, len(rows)] + ([show(s, fa), show(s / whole if whole else 0, "prozent")] if main_col else [show(len(rows) / n, "prozent")]) + [show(weighted(c, rows), "prozent") for c in percent]))

    def split(c):
        at = {}
        for i, v in enumerate(values[c["titel"]]):
            at.setdefault("(leer)" if v in (None, "") else show(v, c["format"]), []).append(i)
        return list(at.items())

    for c in groups[:6]:
        block(f"Nach {c['titel']}", c["titel"], split(c), (lambda p: p[0]) if c in numeric else lambda p: -math.fsum(A[i] for i in p[1]))
    for c in [c for c in cols if is_date(c)][:3]:
        years, quarters = {}, {}
        for i, v in enumerate(values[c["titel"]]):
            if isinstance(v, (int, float)):
                d = as_date(v)
                years.setdefault(str(d.year), []).append(i)
                quarters.setdefault(f"{d.year} Q{(d.month + 2) // 3}", []).append(i)
        block(f"Nach {c['titel']}, je Jahr", "Jahr", sorted(years.items()))
        now = dt.date.today().year
        near_years = [y for y in sorted(years) if now - 1 <= int(y) <= now + 2] or sorted(years)[:3]
        for y in [y for y in near_years if int(y) >= now and y in years][:2]:
            rows = sorted(years[y], key=lambda i: values[c["titel"]][i])
            if len(rows) <= 60:
                out += ["", f"## {c['titel']} {y}, einzeln ({len(rows)})", "", line([x["titel"] for x in cols]), "|" + "---|" * len(cols)] + [line([show(values[x["titel"]][i], x["format"]) for x in cols]) for i in rows]
        block(f"Nach {c['titel']}, je Quartal ({near_years[0]} bis {near_years[-1]})", "Quartal", sorted((q, r) for q, r in quarters.items() if q[:4] in near_years))
    if main_col:
        top = sorted(range(n), key=lambda i: -A[i])[:10]
        out += ["", f"## Die zehn größten ({show(math.fsum(A[i] for i in top) / whole if whole else 0, 'prozent')} von {what})", "", line([c["titel"] for c in cols]), "|" + "---|" * len(cols)]
        out += [line([show(values[c["titel"]][i], c["format"]) for c in cols]) for i in top]
        small = sorted(groups, key=lambda c: distinct[c["titel"]])
        if len(small) >= 2 and distinct[small[0]["titel"]] <= 12:
            r, k = (small[1], small[0])
            ks = sorted({show(v, k["format"]) for v in values[k["titel"]]})
            out += ["", f"## {r['titel']} mal {k['titel']} ({what})", "", line([r["titel"]] + [f"{k['titel']} {x}" if k in numeric else x for x in ks]), "|" + "---|" * (len(ks) + 1)]
            for label, rows in split(r):
                out.append(line([label] + [show(math.fsum(A[i] for i in rows if show(values[k["titel"]][i], k["format"]) == x), fa) for x in ks]))
    if picks:
        book = Book({}, folder)
        t = Table(book, "Liste", {"name": "Liste"})
        t.cols, t.data, t.n = cols, values, n
        book.tables.append(t)
        for cond in picks:
            ast = parse(cond)
            rows = [i for i in range(n) if book.truth(ast, t, i)]
            rows.sort(key=lambda i: -A[i])
            total = math.fsum(A[i] for i in rows)
            out += ["", f"## {cond}: {len(rows)} von {n} Zeilen" + (f" · {what} {show(total, fa)} ({show(total / whole if whole else 0, 'prozent')})" if main_col else ""), ""]
            if rows:
                out += [line([c["titel"] for c in cols]), "|" + "---|" * len(cols)] + [line([show(values[c["titel"]][i], c["format"]) for c in cols]) for i in rows[:40]] + ([f"… und {len(rows) - 40} weitere"] if len(rows) > 40 else [])
    if len(paths) > 1:
        old_path = source(folder, paths[1])
        c2, v2, n2 = load(folder, old_path)
        shared = [c for c in cols if c["titel"] in v2]
        k = titles.get(key) if key else ids if ids and ids["titel"] in v2 else next((c for c in shared if distinct[c["titel"]] == n), None)
        if k is None or k["titel"] not in v2:
            raise Problem("für den Vergleich fehlt eine Spalte, die jede Zeile eindeutig nennt: --schluessel \"Spalte\"")
        new, old = {key_of(v): i for i, v in enumerate(values[k["titel"]])}, {key_of(v): i for i, v in enumerate(v2[k["titel"]])}
        B = [num(v) for v in v2[main_col["titel"]]] if main_col and main_col["titel"] in v2 else None
        out += ["", f"# Vergleich mit {old_path.name} (nach {k['titel']})", "", f"Vorher {n2} Zeilen" + (f", {show(math.fsum(B), fa)}" if B else "") + f" · jetzt {n} Zeilen" + (f", {show(whole, fa)} · Veränderung {show(whole - math.fsum(B), fa)}" if B else "")]
        for title, at, other, cs, vs in (("Neu", new, old, cols, values), ("Entfallen", old, new, c2, v2)):
            rows = [i for v, i in at.items() if v not in other]
            total = math.fsum(num(vs[main_col["titel"]][i]) for i in rows) if B else None
            out += ["", f"## {title}: {len(rows)}" + (f" · {show(total, fa)}" if B else ""), ""]
            if rows:
                out += [line([c["titel"] for c in cs]), "|" + "---|" * len(cs)] + [line([show(vs[c["titel"]][i], c["format"]) for c in cs]) for i in rows[:60]] + ([f"… und {len(rows) - 60} weitere"] if len(rows) > 60 else [])
        changes = [(v, c, v2[c["titel"]][old[v]], values[c["titel"]][i]) for v, i in new.items() if v in old for c in shared if not same(v2[c["titel"]][old[v]], values[c["titel"]][i])]
        out += ["", f"## Geändert: {len({c[0] for c in changes})} Zeilen", ""]
        if changes:
            out += [line([k["titel"], "Spalte", "vorher", "jetzt", "Differenz"]), "|---|---|---|---|---|"]
            out += [line([values[k["titel"]][new[v]], c["titel"], show(a, c["format"]), show(b, c["format"]), show(b - a, c["format"]) if isinstance(a, (int, float)) and isinstance(b, (int, float)) and not is_date(c) else ""]) for v, c, a, b in changes[:100]] + ([f"… und {len(changes) - 100} weitere"] if len(changes) > 100 else [])
    digest = hashlib.sha256("\n".join(out).encode()).hexdigest()[:8]
    side = path.parent / ".opencode" / "files" / f"{path.stem}.werte.{digest}.md"
    side.parent.mkdir(parents=True, exist_ok=True)
    side.write_text("\n".join(out) + "\n", encoding="utf-8")
    print(f"ok: {n} Zeilen ausgewertet" + without(foot))
    print(f"Ergebnis zum Lesen mit read: {side}")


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
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("file", nargs="+")
    p.add_argument("--out")
    p.add_argument("--info", action="store_true")
    p.add_argument("--analyse", action="store_true")
    p.add_argument("--betrag")
    p.add_argument("--schluessel")
    p.add_argument("--wenn", action="append", default=[])
    args = sys.argv[1:]                                                # »--info a --info b« is fine, too
    a = p.parse_args((["--info"] if "--info" in args else []) + [x for x in args if x != "--info"])
    try:
        if a.info:
            for name in a.file:
                file = source(Path.cwd(), name)
                print(f"{file.name}:" if len(a.file) > 1 else "", end="\n" if len(a.file) > 1 else "")
                info(file)
            return None
        if a.analyse:
            return analyse(a.file[:2], a.betrag, a.schluessel, a.wenn)
        if len(a.file) > 1:
            raise Problem("eine JSON-Datei je Aufruf")
        file = Path(a.file[0]).expanduser()
        if not file.exists():
            raise Problem(f"{file} gibt es nicht")
        try:
            raw = file.read_text(encoding="utf-8-sig")
            spec = json.loads(raw)
        except json.JSONDecodeError as e:
            try:
                spec = json.loads(balanced(raw))
                print(f"note: Zeile {e.lineno}: eine Klammer fehlte oder war zu viel, ergänzt")
            except ValueError:
                spec = None
            if spec is None:
                raise Problem(f"die JSON-Datei ist in Zeile {e.lineno}, Spalte {e.colno} nicht lesbar: {e.msg} (Texte in Formeln mit einfachen Anführungszeichen: 'offen')") from None
        folder = Path.cwd()
        if not a.out and (folder / "Ergebnisse").is_dir() and ".opencode" in file.resolve().parts:
            a.out = str(folder / "Ergebnisse")                         # a chat of Brain Agent: where its results lie
        if spec.get("aendern"):
            target, book, _, done, bad = change(spec, folder, a.out)
            return report(target, book, bad, done)
        check_keys("Datei", spec, ("datei", "blaetter"))
        book = prepare(spec, folder)
        lay_out(book)
        target = goal(spec, folder, a.out, "tabelle.xlsx")
        part = target.with_name("." + target.name + ".neu")
        try:
            bad = write(book, part)
            # the user's own file under the name of the result (mac-test, Beta 302): never written over
            for path, _ in LOADED:
                if target.exists() and os.path.samefile(path, target):
                    raise Problem(f'"{target.name}" ist die Vorlage, aus der die neue Datei liest, und bleibt, wie sie ist: datei braucht einen anderen Namen')
            part.replace(target)
        finally:
            part.unlink(missing_ok=True)
        report(target, book, bad)
    except Problem as e:
        print("error: " + str(e), file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
