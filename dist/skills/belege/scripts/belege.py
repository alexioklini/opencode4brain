#!/usr/bin/env python3
"""Checks a report the assistant produced for figures that do not add up (Belege, standard check).

    <python of the office environment> belege.py pruefen <file> [--json <out.json>]

Formats: .xlsx/.xlsm (openpyxl), .docx (python-docx), .md, .csv. Prints a short German summary
to stdout; with --json the findings go to that file as {"datei", "befunde": [{art, text, where}]}.
Exit codes: 0 checked (with or without findings) · 2 file missing or unreadable · 3 libraries
missing · 4 format not supported.

What is checked, all by plain arithmetic (no model):
  summe     a total row or column (»Summe«, »Gesamt«, »Total«, »Insgesamt«) against the values above it
  formel    an Excel SUM formula against the value Excel stored for it
  bereich   an Excel SUM whose range stops short of numbers right above or below it
  anteile   shares (»Anteil«, »%«) that should make 100 %
  prozent   »von 100 auf 110 (+12 %)«: the stated change against the figures
  wochentag »Montag, 15.12.2026«: the weekday against the date; impossible dates
  kennzahl  the same figure named twice in a text with different values
Rounding: one unit of the last shown digit (operator's default, 21.12.2026). Only the standard
library is imported at the top: the plugin runs this with the office Python.
"""

from __future__ import annotations

import argparse
import csv
import datetime as dt
import io
import json
import re
import sys
from pathlib import Path

TOTAL = re.compile(r"^\s*(summe|gesamt|gesamtsumme|total|insgesamt|zwischensumme|summe\s+\S+)\b", re.I)
SHARE = re.compile(r"(anteil|%|prozent|quote)", re.I)
WEEKDAYS = {"montag": 0, "dienstag": 1, "mittwoch": 2, "donnerstag": 3, "freitag": 4, "samstag": 5, "sonntag": 6,
            "mo": 0, "di": 1, "mi": 2, "do": 3, "fr": 4, "sa": 5, "so": 6}
WEEKDAY_NAMES = ["Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag", "Sonntag"]
NUM = r"[+−-]?\d{1,3}(?:\.\d{3})+(?:,\d+)?|[+−-]?\d+(?:,\d+)?"
SCALES = {"mrd": 1e9, "milliarde": 1e9, "milliarden": 1e9, "mio": 1e6, "million": 1e6, "millionen": 1e6,
          "tsd": 1e3, "tausend": 1e3}
MAX_FINDINGS = 50


# ---------- numbers ----------

def parse_number(text):
    """A German (or plain) number as written → (value, decimals), else None."""
    if isinstance(text, bool) or text is None:
        return None
    if isinstance(text, (int, float)):
        return float(text), _decimals_of(text)
    t = str(text).strip().replace("−", "-").replace(" ", "").replace(" ", "")
    t = re.sub(r"(€|eur|euro|%|chf|\$)$", "", t, flags=re.I).strip()
    if not t:
        return None
    if re.fullmatch(r"[+-]?\d{1,3}(\.\d{3})+(,\d+)?", t):
        dec = len(t.split(",")[1]) if "," in t else 0
        t = t.replace(".", "").replace(",", ".")
    elif re.fullmatch(r"[+-]?\d{1,3}(,\d{3})+(\.\d+)?", t):
        dec = len(t.split(".")[1]) if "." in t else 0
        t = t.replace(",", "")
    elif re.fullmatch(r"[+-]?\d+,\d+", t):
        dec = len(t.split(",")[1])
        t = t.replace(",", ".")
    elif re.fullmatch(r"[+-]?\d+(\.\d+)?", t):
        dec = len(t.split(".")[1]) if "." in t else 0
    else:
        return None
    try:
        return float(t), dec
    except ValueError:
        return None


def _decimals_of(value):
    if isinstance(value, int) or float(value).is_integer():
        return 0
    s = repr(float(value))
    return min(4, len(s.split(".")[1])) if "." in s and "e" not in s else 2


def fmt(value, decimals=0):
    """1250.5 → »1.250,5« (German)."""
    s = f"{abs(value):,.{max(0, decimals)}f}".replace(",", "X").replace(".", ",").replace("X", ".")
    return ("-" if value < 0 else "") + s


def close(a, b, decimals):
    """Equal within one unit of the last shown digit (a figure in a text, rounded)."""
    return abs(a - b) <= 10 ** (-decimals) + 1e-9


def close_sum(a, b, decimals):
    """A total against its parts as shown: within half a unit of the last digit (a total of whole
    numbers must be exact; 1.200 for 1.200,4 is fine)."""
    return abs(a - b) <= 0.5 * 10 ** (-decimals) + 1e-9


# ---------- tables (any format) ----------

def check_table(rows, where, sheet=None, cell=None):
    """rows: list of lists of cell texts/values. Totals and shares. → findings.
    `cell(r, c)` names a cell (Excel) or None for a table of a text."""
    out = []
    if not rows:
        return out
    width = max(len(r) for r in rows)
    grid = [list(r) + [None] * (width - len(r)) for r in rows]
    label = lambda r: next((str(v) for v in grid[r] if isinstance(v, str) and v.strip() and parse_number(v) is None), "")
    place = lambda r, c: (cell(r, c) if cell else f"Zeile {r + 1}, Spalte {c + 1}")
    header = 0 if any(isinstance(v, str) and parse_number(v) is None and v.strip() for v in grid[0]) else -1
    # total rows: the values above, back to the header or the previous total
    start = header + 1
    for r in range(start, len(grid)):
        if not TOTAL.match(label(r)):
            continue
        for c in range(width):
            got = parse_number(grid[r][c])
            if got is None:
                continue
            values = [parse_number(grid[k][c]) for k in range(start, r)]
            values = [v for v in values if v is not None]
            if len(values) < 2:
                # right after another total (»Summe«, then »Gesamt«): all rows that are no total
                values = [parse_number(grid[k][c]) for k in range(header + 1, r) if not TOTAL.match(label(k))]
                values = [v for v in values if v is not None]
            if len(values) < 2:
                continue
            want = sum(v[0] for v in values)
            dec = max([got[1]] + [v[1] for v in values])
            head = str(grid[header][c]).strip() if header >= 0 and grid[header][c] is not None else ""
            if SHARE.search(head) or (sheet is not None and False):
                continue  # shares: see below
            if not close_sum(got[0], want, got[1]):
                out.append({"art": "summe", "where": _where(where, sheet, place(r, c)),
                            "text": f"{label(r) or 'Summe'} {fmt(got[0], got[1])}, gerechnet {fmt(want, dec)}"})
        start = r + 1
    # shares: a column headed »Anteil«/»%« should make 100 (or 1,0) over its rows without the total
    if header >= 0:
        for c in range(width):
            head = str(grid[header][c] or "")
            if not SHARE.search(head):
                continue
            rows_here = [r for r in range(header + 1, len(grid)) if not TOTAL.match(label(r))]
            values = [parse_number(grid[r][c]) for r in rows_here]
            values = [v for v in values if v is not None]
            if len(values) < 2:
                continue
            total = sum(v[0] for v in values)
            dec = max(v[1] for v in values)
            whole = 1.0 if all(abs(v[0]) <= 1 for v in values) and total <= 1.5 else 100.0
            unit = 10 ** (-dec) / 2
            if whole == 1.0 and dec <= 2:
                unit = 0.005
            if abs(total - whole) > unit + 1e-9:
                shown = fmt(total * (100 if whole == 1.0 else 1), max(0, dec - (2 if whole == 1.0 else 0)))
                out.append({"art": "anteile", "where": _where(where, sheet, f"Spalte »{head.strip()}«"),
                            "text": f"Anteile ergeben zusammen {shown} %, nicht 100 %"})
    return out


def _where(where, sheet, place):
    parts = [p for p in (where, f"Blatt {sheet}" if sheet else "", place) if p]
    return ", ".join(parts)


# ---------- text ----------

def check_text(text, where=""):
    """Percent changes, weekdays and dates, the same figure with different values."""
    out = []
    t = text.replace("−", "-")
    # »von 100 auf 110 (+12 %)«, »von 100 auf 110 gestiegen, ein Plus von 12 %«
    for m in re.finditer(rf"von\s+({NUM})\s*(\S*)\s+auf\s+({NUM})\s*(\S*)([^.%\n]{{0,60}}?)(?<![\d,])([+-]?\s?\d+(?:,\d+)?)\s*(%|prozent)", t, re.I):
        a, b, p = parse_number(m.group(1)), parse_number(m.group(3)), parse_number(m.group(6).replace(" ", ""))
        if not a or not b or p is None or a[0] == 0:
            continue
        stated = p[0]
        if re.search(r"(minus|rückgang|gesunken|weniger|-)", m.group(5) + m.group(6), re.I) and stated > 0:
            stated = -stated
        real = (b[0] - a[0]) / abs(a[0]) * 100
        if not close(abs(stated), abs(real), p[1]) or (stated * real < 0):
            out.append({"art": "prozent", "where": where,
                        "text": f"»{m.group(0).strip()[:120]}«: von {fmt(a[0], a[1])} auf {fmt(b[0], b[1])} sind {fmt(real, 1)} %, nicht {fmt(stated, p[1])} %"})
    # weekdays: »Montag, 15.12.2026«, »Mo., 15.12.2026«, »Montag, den 15. Dezember 2026«
    months = {"januar": 1, "februar": 2, "märz": 3, "april": 4, "mai": 5, "juni": 6, "juli": 7, "august": 8,
              "september": 9, "oktober": 10, "november": 11, "dezember": 12}
    for m in re.finditer(r"\b(montag|dienstag|mittwoch|donnerstag|freitag|samstag|sonntag|mo|di|mi|do|fr|sa|so)\b\.?,?\s*(?:den\s+)?(\d{1,2})\.\s*(?:(\d{1,2})\.|(" + "|".join(months) + r"))\s*(\d{4})", t, re.I):
        day, year = int(m.group(2)), int(m.group(5))
        month = int(m.group(3)) if m.group(3) else months[m.group(4).lower()]
        try:
            date = dt.date(year, month, day)
        except ValueError:
            out.append({"art": "datum", "where": where, "text": f"»{m.group(0)}«: dieses Datum gibt es nicht"})
            continue
        if date.weekday() != WEEKDAYS[m.group(1).lower()]:
            out.append({"art": "wochentag", "where": where,
                        "text": f"»{m.group(0)}«: der {date.strftime('%d.%m.%Y')} ist ein {WEEKDAY_NAMES[date.weekday()]}"})
    for m in re.finditer(r"\b(\d{1,2})\.(\d{1,2})\.(\d{4})\b", t):
        try:
            dt.date(int(m.group(3)), int(m.group(2)), int(m.group(1)))
        except ValueError:
            out.append({"art": "datum", "where": where, "text": f"»{m.group(0)}«: dieses Datum gibt es nicht"})
    # the same figure: »Umsatz 4,35 Mio.« here, »Umsatz von 4,53 Mio.« there
    seen = {}
    for m in re.finditer(rf"\b([A-ZÄÖÜ][\wäöüß-]{{3,}})(?:\s+(?:von|von rund|in Höhe von|beträgt|betrug|lag bei|liegt bei|:|=))?\s+({NUM})\s*(Mrd|Milliarden?|Mio|Millionen?|Tsd|Tausend)?\.?\s*(€|EUR|Euro|%)?", t):
        name, num, scale, unit = m.group(1), parse_number(m.group(2)), (m.group(3) or "").lower().rstrip("."), (m.group(4) or "").lower()
        if num is None or name.lower() in {"seite", "zeile", "blatt", "spalte", "jahr", "nummer", "nr", "kapitel", "abschnitt", "punkt", "stand"}:
            continue
        value = num[0] * SCALES.get(scale, SCALES.get(scale[:3], 1) if scale else 1)
        key = (name.lower(), "%" if unit == "%" else "")
        shown = " ".join(x for x in (m.group(2), m.group(3) and m.group(3).rstrip(".") + ".", m.group(4)) if x)
        if key in seen:
            first = seen[key]
            unit_value = SCALES.get(first[2], 1) if first[2] else 1
            if not close(first[0], value, max(first[1], num[1]) - (len(str(int(unit_value))) - 1)):
                out.append({"art": "kennzahl", "where": where,
                            "text": f"{name}: einmal {first[3]}, einmal {shown}"})
        else:
            seen[key] = (value, num[1], scale[:3] if scale else "", shown)
    return out


# ---------- formats ----------

def check_xlsx(path):
    try:
        import openpyxl
        from openpyxl.utils import get_column_letter, range_boundaries
    except ImportError:
        raise SystemExit(3)
    formulas = openpyxl.load_workbook(path, data_only=False)
    values = openpyxl.load_workbook(path, data_only=True)
    out = []
    for ws in formulas.worksheets:
        wv = values[ws.title]
        rows = []
        for r in range(1, ws.max_row + 1):
            row = []
            for c in range(1, ws.max_column + 1):
                f = ws.cell(r, c).value
                v = wv.cell(r, c).value
                row.append(v if v is not None else (None if isinstance(f, str) and f.startswith("=") else f))
            rows.append(row)
        # trailing empty rows/columns away; the grid starts at A1 (cell names stay right)
        out += check_table(rows, "", ws.title, lambda r, c: f"{get_column_letter(c + 1)}{r + 1}")
        # SUM formulas: stored value and range
        for row in ws.iter_rows():
            for cell in row:
                f = cell.value
                if not isinstance(f, str):
                    continue
                m = re.fullmatch(r"=\s*SUM\(\s*([A-Z]{1,3}\d+)\s*:\s*([A-Z]{1,3}\d+)\s*\)", f.replace("$", ""), re.I)
                if not m:
                    continue
                min_col, min_row, max_col, max_row = range_boundaries(f"{m.group(1)}:{m.group(2)}")
                nums = []
                for rr in range(min_row, max_row + 1):
                    for cc in range(min_col, max_col + 1):
                        n = parse_number(wv.cell(rr, cc).value)
                        if n is not None:
                            nums.append(n)
                stored = parse_number(wv.cell(cell.row, cell.column).value)
                name = f"{cell.column_letter}{cell.row}"
                if stored is not None and nums:
                    want = sum(n[0] for n in nums)
                    dec = max([stored[1]] + [n[1] for n in nums])
                    if abs(stored[0] - want) > 1e-6 * max(1.0, abs(want)):
                        out.append({"art": "formel", "where": _where("", ws.title, name),
                                    "text": f"gespeicherter Wert {fmt(stored[0], stored[1])}, die Formel ergibt {fmt(want, dec)}"})
                # a column range that stops short: numbers right below its end and above the formula
                if min_col == max_col and cell.column == min_col and cell.row > max_row + 1:
                    gap = [rr for rr in range(max_row + 1, cell.row) if parse_number(wv.cell(rr, min_col).value) is not None
                           or (isinstance(ws.cell(rr, min_col).value, (int, float)))]
                    if gap:
                        out.append({"art": "bereich", "where": _where("", ws.title, name),
                                    "text": f"die Summe {f} lässt {', '.join(f'{cell.column_letter}{g}' for g in gap[:5])} aus"})
                if min_col == max_col and cell.column == min_col and min_row > 1 and cell.row > max_row:
                    above = [rr for rr in range(max(1, min_row - 3), min_row) if parse_number(wv.cell(rr, min_col).value) is not None
                             and not isinstance(ws.cell(rr, 1).value, str)]
                    if above and not any(isinstance(ws.cell(rr, min_col).value, str) for rr in range(above[-1], min_row)):
                        out.append({"art": "bereich", "where": _where("", ws.title, name),
                                    "text": f"die Summe {f} beginnt nach {cell.column_letter}{above[-1]}"})
        # text cells: percent changes, weekdays
        for row in rows:
            for v in row:
                if isinstance(v, str) and len(v) > 12:
                    out += [dict(x, where=_where("", ws.title, "")) for x in check_text(v)]
    return out


def table_blocks(lines):
    """Markdown pipe tables of a text → [(first line number, rows)]."""
    blocks, cur, at = [], [], 0
    for i, line in enumerate(lines + [""]):
        if re.match(r"^\s*\|.*\|\s*$", line):
            if not cur:
                at = i
            if re.fullmatch(r"[\s|:-]+", line) and "-" in line:
                continue
            cur.append([c.strip() for c in line.strip().strip("|").split("|")])
        elif cur:
            blocks.append((at, cur))
            cur = []
    return blocks


def check_md(path):
    text = Path(path).read_text(encoding="utf-8", errors="replace")
    lines = text.splitlines()
    out = []
    for n, (at, rows) in enumerate(table_blocks(lines)):
        out += check_table(rows, f"Tabelle {n + 1} (ab Zeile {at + 1})")
    prose = "\n".join(l for l in lines if not l.strip().startswith("|"))
    out += check_text(prose)
    return out


def check_csv(path):
    raw = Path(path).read_bytes()
    try:
        text = raw.decode("utf-8-sig")
    except UnicodeDecodeError:
        text = raw.decode("cp1252", errors="replace")
    try:
        dialect = csv.Sniffer().sniff(text[:4096], delimiters=";,\t")
    except csv.Error:
        dialect = csv.excel
        dialect.delimiter = ";" if text.count(";") > text.count(",") else ","
    rows = [r for r in csv.reader(io.StringIO(text), dialect) if any(c.strip() for c in r)]
    return check_table(rows, "")


def check_docx(path):
    try:
        import docx
    except ImportError:
        raise SystemExit(3)
    d = docx.Document(path)
    out = []
    for n, table in enumerate(d.tables):
        rows = [[c.text.strip() for c in row.cells] for row in table.rows]
        out += check_table(rows, f"Tabelle {n + 1}")
    out += check_text("\n".join(p.text for p in d.paragraphs))
    return out


CHECKS = {".xlsx": check_xlsx, ".xlsm": check_xlsx, ".md": check_md, ".csv": check_csv, ".docx": check_docx}


def pruefen(path):
    p = Path(path)
    check = CHECKS.get(p.suffix.lower())
    if check is None:
        raise SystemExit(4)
    if not p.is_file():
        raise SystemExit(2)
    found, seen = [], set()
    for f in check(str(p)):
        key = (f["art"], f["where"], f["text"])
        if key not in seen:
            seen.add(key)
            found.append(f)
    return {"datei": str(p), "befunde": found[:MAX_FINDINGS]}


def summary(result):
    name = Path(result["datei"]).name
    if not result["befunde"]:
        return f"{name}: keine Auffälligkeiten"
    lines = [f"{name}: {len(result['befunde'])} " + ("Befund" if len(result["befunde"]) == 1 else "Befunde")]
    for b in result["befunde"][:10]:
        lines.append(f"- {b['where'] + ': ' if b['where'] else ''}{b['text']}")
    return "\n".join(lines)


def main(argv=None):
    ap = argparse.ArgumentParser(prog="belege.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    pp = sub.add_parser("pruefen", help="Summen, Anteile, Prozente, Daten und Kennzahlen einer Datei prüfen")
    pp.add_argument("datei")
    pp.add_argument("--json", dest="out")
    args = ap.parse_args(argv)
    try:
        result = pruefen(args.datei)
    except SystemExit:
        raise
    except Exception as error:  # unreadable file: no traceback with content
        print(f"{Path(args.datei).name}: nicht lesbar ({type(error).__name__})", file=sys.stderr)
        return 2
    if args.out:
        Path(args.out).write_text(json.dumps(result, ensure_ascii=False, indent=1), encoding="utf-8")
    print(summary(result))
    return 0


if __name__ == "__main__":
    sys.exit(main())
