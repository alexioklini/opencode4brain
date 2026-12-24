#!/usr/bin/env python3
"""Checks a report the assistant produced for figures that do not add up (Belege, standard check).

    <python of the office environment> belege.py pruefen <file> [--json <out.json>]
    … belege.py annotieren <file> --befunde <findings.json> [--ausgabe <copy>]
    … belege.py bericht <draft.md> [--ordner <chat folder>]
    … belege.py schaetzung --zeichen <n> [<file> …]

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

The detailed check (agent »Prüfer«, docs/plan-belege-pruefen.md phase 2) adds:
  annotieren  a copy »<Name> (geprüft).xlsx/.docx« beside the original (in the chat's folder when
              the original lies elsewhere) with the findings as cell comments and a fill colour
              (xlsx), Word comments (docx; python-docx ≥ 1.2, else a highlighted note), PowerPoint
              slide comments (pptx; classic comment parts written by hand, author »Brain Agent«) or
              sticky notes with the `suche` text highlighted (pdf; pypdf, pdfplumber finds the text);
              for .md and .csv a side file »<Name> (Prüfhinweise).md«. The original is never written.
              A finding without a place: a sheet/section »Prüfhinweise«, slide 1 or page 1.
  bericht     the report drafted in .opencode/work/belege as »Prüfbericht <date>.md« in the chat's folder
  schaetzung  what a detailed check costs about (prices of Lyric in opencode.json; same formula as
              belDetailCents in src/core.js)
A finding may carry a place for the copy: blatt + zelle (xlsx), tabelle + zeile + spalte (docx,
0-based), folie (pptx) or seite (pdf), 1-based as doc2md counts (»Folie 2«, »S. 3«; also read from
where/stelle), suche (a text of the document to put the note on).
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

def check_table(rows, where, sheet=None, cell=None, formula=None):
    """rows: list of lists of cell texts/values. Totals and shares. → findings.
    `cell(r, c)` names a cell (Excel) or None for a table of a text."""
    out = []
    if not rows:
        return out
    width = max(len(r) for r in rows)
    grid = [list(r) + [None] * (width - len(r)) for r in rows]
    label = lambda r: next((str(v) for v in grid[r] if isinstance(v, str) and v.strip() and parse_number(v) is None), "")
    place = lambda r, c: (cell(r, c) if cell else f"Zeile {r + 1}, Spalte {c + 1}")

    def at(r, c):
        # the place of a finding for the annotated copy (annotieren)
        if cell:
            return {"blatt": sheet, "zelle": cell(r, c)} if sheet else {"zelle": cell(r, c)}
        return {"zeile": r, "spalte": c}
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
            # the block right above only: an empty row or a heading ends it (win-test, Beta 289: key
            # figures at the top of the sheet were added to a total further down)
            # a formula that adds nothing up is right by itself: »=E19« (the rest at the end), »=C27/B27« (a
            # rate) – only typed figures and sums are checked against the rows (Beta 290)
            f = formula(r, c) if formula else None
            if isinstance(f, str) and f.startswith("=") and not re.search(r"\b(SUM|SUBTOTAL|AGGREGATE)\(", f, re.I) and not re.fullmatch(r"=[\s$A-Z0-9+]*\+[\s$A-Z0-9+]*", f):
                continue
            values = []
            for k in range(r - 1, start - 1, -1):
                v = parse_number(grid[k][c])
                if v is not None:
                    values.append(v)
                elif len(values) > 1 and (all(x in (None, "") for x in grid[k]) or (isinstance(grid[k][c], str) and re.search(r"[^\W\d_]{2}", grid[k][c]))):
                    break
            if len(values) < 2:
                # right after another total (»Summe«, then »Gesamt«): all rows that are no total
                values = [parse_number(grid[k][c]) for k in range(header + 1, r) if not TOTAL.match(label(k))]
                values = [v for v in values if v is not None]
            if len(values) < 2:
                continue
            want = sum(v[0] for v in values)
            dec = max([got[1]] + [v[1] for v in values])
            # the heading of this block: the nearest text above in the column (a sheet may hold several
            # tables; the rate below a second table was added up, both VMs, Beta 290)
            head = next((str(grid[k][c]).strip() for k in range(r - 1, -1, -1) if isinstance(grid[k][c], str) and parse_number(grid[k][c]) is None
                         and grid[k][c].strip()), "")
            if SHARE.search(head) or re.search(r"\b(durchschnitt|schnitt|mittelwert|zinssatz|satz|kurs|preis|marge|rendite)|\b(je|pro)\b", head, re.I):
                continue  # rates, averages and prices are not added up; shares: see below
            if not close_sum(got[0], want, got[1]):
                out.append({"art": "summe", "where": _where(where, sheet, place(r, c)), **at(r, c),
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
            # »Quote« or »%« alone are mostly rates of their own (mac-test, Beta 289: one per month, 173 %
            # together): only a near miss of 100 is a finding; a column »Anteil« always
            near = total if total > 1.5 else total * 100
            if not re.search("anteil", head, re.I) and not 85 <= near <= 115:
                continue
            whole = 1.0 if all(abs(v[0]) <= 1 for v in values) and total <= 1.5 else 100.0
            unit = 10 ** (-dec) / 2
            if whole == 1.0 and dec <= 2:
                unit = 0.005
            if abs(total - whole) > unit + 1e-9:
                shown = fmt(total * (100 if whole == 1.0 else 1), max(0, dec - (2 if whole == 1.0 else 0)))
                out.append({"art": "anteile", "where": _where(where, sheet, f"Spalte »{head.strip()}«"), **at(header, c),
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
        out += check_table(rows, "", ws.title, lambda r, c: f"{get_column_letter(c + 1)}{r + 1}", lambda r, c: ws.cell(r + 1, c + 1).value)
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
                        out.append({"art": "formel", "where": _where("", ws.title, name), "blatt": ws.title, "zelle": name,
                                    "text": f"gespeicherter Wert {fmt(stored[0], stored[1])}, die Formel ergibt {fmt(want, dec)}"})
                # a column range that stops short: numbers right below its end and above the formula
                if min_col == max_col and cell.column == min_col and cell.row > max_row + 1:
                    gap = [rr for rr in range(max_row + 1, cell.row) if parse_number(wv.cell(rr, min_col).value) is not None
                           or (isinstance(ws.cell(rr, min_col).value, (int, float)))]
                    if gap:
                        out.append({"art": "bereich", "where": _where("", ws.title, name), "blatt": ws.title, "zelle": name,
                                    "text": f"die Summe {f} lässt {', '.join(f'{cell.column_letter}{g}' for g in gap[:5])} aus"})
                if min_col == max_col and cell.column == min_col and min_row > 1 and cell.row > max_row:
                    above = [rr for rr in range(max(1, min_row - 3), min_row) if parse_number(wv.cell(rr, min_col).value) is not None
                             and not isinstance(ws.cell(rr, 1).value, str)]
                    if above and not any(isinstance(ws.cell(rr, min_col).value, str) for rr in range(above[-1], min_row)):
                        out.append({"art": "bereich", "where": _where("", ws.title, name), "blatt": ws.title, "zelle": name,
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
        out += [dict(f, tabelle=n) if "zeile" in f else f for f in check_table(rows, f"Tabelle {n + 1}")]
    for f in check_text("\n".join(p.text for p in d.paragraphs)):
        quoted = re.search(r"»([^«]{4,})«", f["text"])
        out.append(dict(f, suche=quoted.group(1)) if quoted else f)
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


MAX_CELLS = 200
UNIT_IN_LABEL = re.compile(r"(?<![\w])(?:Tsd\.|Mio\.|Mrd\.|Tausend|Millionen|Milliarden|€|EUR|Euro)(?![\w])", re.I)


def _label(v):
    return isinstance(v, str) and v.strip() and parse_number(v) is None


def zellen(path):
    """The numbers of a workbook as claims for the standard check (src/belege.js): per numeric cell
    its row label (the first text cell left of it), its column header (the first text cell above
    it) and the value as shown – »Umsatz Q3 2026: 4,35«, at »Blatt!B6«. A cell without either label
    is left out; a formula without a stored value too (the sums are checked by pruefen)."""
    try:
        import datetime
        import openpyxl
    except ImportError:
        raise SystemExit(3)
    p = Path(path)
    if p.suffix.lower() not in (".xlsx", ".xlsm"):
        raise SystemExit(4)
    if not p.is_file():
        raise SystemExit(2)
    wb = openpyxl.load_workbook(str(p), data_only=True)
    out = []
    for ws in wb.worksheets:
        grid = {(c.row, c.column): c for row in ws.iter_rows() for c in row}
        for (r, col), cell in sorted(grid.items()):
            v = cell.value
            if isinstance(v, bool) or not isinstance(v, (int, float)) or isinstance(v, (datetime.date, datetime.datetime)):
                continue
            left = next((grid[(r, c)].value.strip() for c in range(col - 1, 0, -1) if (r, c) in grid and _label(grid[(r, c)].value)), "")
            above = next((grid[(rr, col)].value.strip() for rr in range(r - 1, 0, -1) if (rr, col) in grid and _label(grid[(rr, col)].value)), "")
            if not left and not above:
                continue
            fmt_code = str(cell.number_format or "")
            if "%" in fmt_code:
                dec = len(fmt_code.split(".")[1].rstrip("%")) if "." in fmt_code else 0
                shown = fmt(v * 100, dec) + " %"
            else:
                shown = fmt(v, _decimals_of(v) if not float(v).is_integer() else 0)
            # a scale or currency in a title (»Betrag (Tsd. €)«, »Umsatz Mio. Euro«) goes after the value,
            # as a text would write it (»1.200 Tsd. €«): the check compares figures with their unit
            unit = []
            parts = []
            for t in (left, above):
                if not t:
                    continue
                for m in UNIT_IN_LABEL.finditer(t):
                    if m.group(0).strip() not in unit:
                        unit.append(m.group(0).strip())
                t = re.sub(r"\(\s*\)", "", UNIT_IN_LABEL.sub(" ", t))
                t = re.sub(r"\s+", " ", t).strip(" ,;:-")
                if t:
                    parts.append(t)
            if unit and "%" not in shown:
                shown += " " + " ".join(unit)
            label = " ".join(parts) or (left or above)
            out.append({"text": f"{label}: {shown}", "blatt": ws.title, "zelle": f"{cell.column_letter}{r}"})
            if len(out) >= MAX_CELLS:
                return {"datei": str(p), "zellen": out}
    return {"datei": str(p), "zellen": out}


def summary(result):
    name = Path(result["datei"]).name
    if not result["befunde"]:
        return f"{name}: keine Auffälligkeiten"
    lines = [f"{name}: {len(result['befunde'])} " + ("Befund" if len(result["befunde"]) == 1 else "Befunde")]
    for b in result["befunde"][:10]:
        lines.append(f"- {b['where'] + ': ' if b['where'] else ''}{b['text']}")
    return "\n".join(lines)


# ---------- detailed check: annotated copy, report, cost ----------

FILL_WARN = "FFF2CC"     # light yellow
FILL_BAD = "F8CBAD"      # light red: sums and formulas
BAD = {"summe", "formel", "bereich", "anteile", "prozent", "kennzahl", "widerspruch"}


def copy_name(path, folder=None):
    """»Bericht.xlsx« → »Bericht (geprüft).xlsx« beside it (or in `folder`); .md/.csv → a side file
    »Bericht (Prüfhinweise).md«; a number is added rather than overwrite anything."""
    p = Path(path)
    where = Path(folder) if folder else p.parent
    if p.suffix.lower() in (".md", ".csv"):
        stem, suffix = f"{p.stem} (Prüfhinweise)", ".md"
    else:
        stem, suffix = f"{p.stem} (geprüft)", p.suffix
    out = where / f"{stem}{suffix}"
    n = 2
    while out.exists():
        out = where / f"{stem} {n}{suffix}"
        n += 1
    return out


def _note(b):
    return f"Prüfung: {b.get('text', '')}".strip()


def annotate_xlsx(path, findings, out):
    try:
        import openpyxl
        from openpyxl.comments import Comment
        from openpyxl.styles import PatternFill
    except ImportError:
        raise SystemExit(3)
    keep_vba = Path(path).suffix.lower() == ".xlsm"
    wb = openpyxl.load_workbook(path, keep_vba=keep_vba)
    placed, rest = 0, []
    for b in findings:
        sheet = b.get("blatt") or (wb.worksheets[0].title if wb.worksheets else None)
        zelle = str(b.get("zelle") or "")
        if sheet not in wb.sheetnames or not re.fullmatch(r"[A-Z]{1,3}\d+", zelle):
            rest.append(b)
            continue
        c = wb[sheet][zelle]
        old = c.comment.text + "\n" if c.comment else ""
        c.comment = Comment(old + _note(b), "Brain Agent")
        color = FILL_BAD if b.get("art") in BAD else FILL_WARN
        c.fill = PatternFill(start_color=color, end_color=color, fill_type="solid")
        placed += 1
    if rest:
        # findings without a cell: a sheet of their own at the end
        ws = wb.create_sheet("Prüfhinweise")
        ws.append(["Stelle", "Hinweis"])
        for b in rest:
            ws.append([b.get("where", ""), b.get("text", "")])
    wb.save(out)
    return placed, len(rest)


def _docx_has_comments():
    try:
        from docx.document import Document
        return hasattr(Document, "add_comment")
    except ImportError:
        return False


def annotate_docx(path, findings, out, comments=None):
    try:
        import docx
        from docx.enum.text import WD_COLOR_INDEX
    except ImportError:
        raise SystemExit(3)
    d = docx.Document(path)
    comments = _docx_has_comments() if comments is None else comments
    placed, rest = 0, []

    def paragraph_for(b):
        if "tabelle" in b and "zeile" in b and "spalte" in b:
            try:
                cell = d.tables[int(b["tabelle"])].rows[int(b["zeile"])].cells[int(b["spalte"])]
                return cell.paragraphs[0] if cell.paragraphs else None
            except (IndexError, ValueError, TypeError):
                return None
        needle = str(b.get("suche") or "").strip()
        if needle:
            for p in d.paragraphs:
                if needle in p.text:
                    return p
            for t in d.tables:
                for row in t.rows:
                    for cell in row.cells:
                        for p in cell.paragraphs:
                            if needle in p.text:
                                return p
        return None

    for b in findings:
        p = paragraph_for(b)
        if p is None:
            rest.append(b)
            continue
        if not p.runs:
            p.add_run("")
        if comments:
            d.add_comment(p.runs, text=_note(b), author="Brain Agent", initials="BA")
        else:
            note = p.add_run(f" [{_note(b)}]")
            note.font.highlight_color = WD_COLOR_INDEX.YELLOW
        placed += 1
    if rest:
        d.add_heading("Prüfhinweise", level=2)
        for b in rest:
            line = d.add_paragraph(f"{b.get('where') + ': ' if b.get('where') else ''}{b.get('text', '')}")
            for r in line.runs:
                r.font.highlight_color = WD_COLOR_INDEX.YELLOW
    d.save(out)
    return placed, len(rest)


def annotate_text(path, findings, out):
    lines = [f"# Prüfhinweise zu {Path(path).name}", "",
             f"Die Datei selbst ist unverändert. {len(findings)} " + ("Hinweis" if len(findings) == 1 else "Hinweise") + ":", ""]
    for b in findings:
        lines.append(f"- {b.get('where') + ': ' if b.get('where') else ''}{b.get('text', '')}")
    Path(out).write_text("\n".join(lines) + "\n", encoding="utf-8")
    return 0, len(findings)


def _place_number(b, key, words):
    """A 1-based slide or page: `key` (folie/seite), else »Folie 3« / »S. 3« / »Seite 3« in where or stelle."""
    try:
        n = int(b.get(key))
        return n if n >= 1 else None
    except (TypeError, ValueError):
        pass
    for text in (b.get("stelle"), b.get("where")):
        m = re.search(rf"\b(?:{words})\s*(\d+)\b", str(text or ""))
        if m:
            return int(m.group(1))
    return None


def _unplaced_note(b):
    where = str(b.get("where") or b.get("stelle") or "").strip()
    return _note(b) + (f" (Stelle: {where})" if where else "")


# PowerPoint's classic comments (shown by PowerPoint 2016+, which converts them, and by LibreOffice):
# ppt/commentAuthors.xml beside the presentation, ppt/comments/commentN.xml per slide.
P_NS = "http://schemas.openxmlformats.org/presentationml/2006/main"
CT_PPT_AUTHORS = "application/vnd.openxmlformats-officedocument.presentationml.commentAuthors+xml"
CT_PPT_COMMENTS = "application/vnd.openxmlformats-officedocument.presentationml.comments+xml"
EMU_PER_MASTER = 1587.5   # comment positions are in master units, 576 per inch


def _pptx_shape_texts(shapes):
    from pptx.enum.shapes import MSO_SHAPE_TYPE
    for shape in shapes:
        if shape.shape_type == MSO_SHAPE_TYPE.GROUP:
            yield from _pptx_shape_texts(shape.shapes)
            continue
        texts = []
        if getattr(shape, "has_text_frame", False) and shape.has_text_frame:
            texts.append(shape.text_frame.text)
        if getattr(shape, "has_table", False) and shape.has_table:
            texts += [c.text for row in shape.table.rows for c in row.cells]
        if texts:
            yield shape, "\n".join(texts)


def annotate_pptx(path, findings, out):
    try:
        from lxml import etree
        from pptx import Presentation
        from pptx.opc.constants import RELATIONSHIP_TYPE as RT
        from pptx.opc.package import Part
    except ImportError:
        raise SystemExit(3)
    prs = Presentation(path)
    slides = list(prs.slides)
    if not slides:
        raise ValueError("no slides")
    package = prs.part.package
    nsmap = {"p": P_NS}

    # the author »Brain Agent« (an existing author list gets it added)
    try:
        authors_part = prs.part.part_related_by(RT.COMMENT_AUTHORS)
        authors = etree.fromstring(authors_part.blob)
    except KeyError:
        authors_part = None
        authors = etree.Element(f"{{{P_NS}}}cmAuthorLst", nsmap=nsmap)
    me = next((a for a in authors.findall(f"{{{P_NS}}}cmAuthor") if a.get("name") == "Brain Agent"), None)
    if me is None:
        ids = [int(a.get("id", "0")) for a in authors.findall(f"{{{P_NS}}}cmAuthor")]
        me = etree.SubElement(authors, f"{{{P_NS}}}cmAuthor", id=str(max(ids) + 1 if ids else 0),
                              name="Brain Agent", initials="BA", lastIdx="0", clrIdx=str(len(ids) % 8))
    author_id = me.get("id")
    last = int(me.get("lastIdx", "0"))
    now = dt.datetime.now().strftime("%Y-%m-%dT%H:%M:%S.000")

    def find(needle):
        needle = re.sub(r"\s+", " ", needle).strip().lower()
        for i, slide in enumerate(slides):
            for shape, text in _pptx_shape_texts(slide.shapes):
                if needle in re.sub(r"\s+", " ", text).lower():
                    return i, shape
        return None, None

    per_slide = {}
    placed = rest = 0
    for b in findings:
        index, shape = None, None
        n = _place_number(b, "folie", "Folie|Slide")
        needle = str(b.get("suche") or "").strip()
        if n is not None and n <= len(slides):
            index = n - 1
            if needle:
                for s, text in _pptx_shape_texts(slides[index].shapes):
                    if re.sub(r"\s+", " ", needle).lower() in re.sub(r"\s+", " ", text).lower():
                        shape = s
                        break
        elif needle:
            index, shape = find(needle)
        if index is None:
            index, text = 0, _unplaced_note(b)
            rest += 1
        else:
            text = _note(b)
            placed += 1
        per_slide.setdefault(index, []).append((text, shape))

    for index, notes in sorted(per_slide.items()):
        slide_part = slides[index].part
        try:
            part = slide_part.part_related_by(RT.COMMENTS)
            root = etree.fromstring(part.blob)
        except KeyError:
            part = None
            root = etree.Element(f"{{{P_NS}}}cmLst", nsmap=nsmap)
        for k, (text, shape) in enumerate(notes):
            last += 1
            cm = etree.SubElement(root, f"{{{P_NS}}}cm", authorId=author_id, dt=now, idx=str(last))
            if shape is not None and shape.left is not None and shape.top is not None:
                x, y = (int(shape.left) + int(shape.width or 0)) / EMU_PER_MASTER, int(shape.top) / EMU_PER_MASTER
            else:
                x, y = 10, 10
            etree.SubElement(cm, f"{{{P_NS}}}pos", x=str(int(x)), y=str(int(y) + 10 * k))
            etree.SubElement(cm, f"{{{P_NS}}}text").text = text
        blob = etree.tostring(root, xml_declaration=True, encoding="UTF-8", standalone=True)
        if part is None:
            part = Part(package.next_partname("/ppt/comments/comment%d.xml"), CT_PPT_COMMENTS, package, blob)
            slide_part.relate_to(part, RT.COMMENTS)
        else:
            part._blob = blob
    me.set("lastIdx", str(last))
    blob = etree.tostring(authors, xml_declaration=True, encoding="UTF-8", standalone=True)
    if authors_part is None:
        from pptx.opc.packuri import PackURI
        authors_part = Part(PackURI("/ppt/commentAuthors.xml"), CT_PPT_AUTHORS, package, blob)
        prs.part.relate_to(authors_part, RT.COMMENT_AUTHORS)
    else:
        authors_part._blob = blob
    prs.save(out)
    return placed, rest


def _pdf_hits(path, needle, pages):
    """Where `needle` stands on the given pages (0-based): [(page, x0, top, x1, bottom)] in pdfplumber's
    coordinates (from the page's top); none without pdfplumber."""
    try:
        import pdfplumber
    except ImportError:
        return []
    words = [re.escape(w) for w in needle.split()]
    if not words:
        return []
    pattern = r"\s*".join(words)
    with pdfplumber.open(path) as pdf:
        for i in pages:
            if i >= len(pdf.pages):
                continue
            try:
                found = pdf.pages[i].search(pattern, regex=True, case=False, return_chars=False)
            except Exception:
                found = []
            if found:
                h = found[0]
                return [(i, h["x0"], h["top"], h["x1"], h["bottom"])]
    return []


def annotate_pdf(path, findings, out):
    """Each finding as a sticky note (author »Brain Agent«) on its page, the `suche` text highlighted
    (pypdf to write, pdfplumber to find the text – both in the office environment)."""
    try:
        from pypdf import PdfReader, PdfWriter
        from pypdf.annotations import Highlight, Text
        from pypdf.generic import ArrayObject, FloatObject, NameObject, TextStringObject
    except ImportError:
        raise SystemExit(3)
    reader = PdfReader(path)
    if reader.is_encrypted:
        reader.decrypt("")
    writer = PdfWriter(clone_from=reader)
    count = len(writer.pages)
    if not count:
        raise ValueError("no pages")
    stamp = dt.datetime.now().strftime("D:%Y%m%d%H%M%S")
    free = {}   # page → how many notes stand at its left edge already
    placed = rest = 0

    def mark(annotation, text):
        annotation[NameObject("/T")] = TextStringObject("Brain Agent")
        annotation[NameObject("/Contents")] = TextStringObject(text)
        annotation[NameObject("/M")] = TextStringObject(stamp)
        return annotation

    for b in findings:
        n = _place_number(b, "seite", "S\\.|Seite|Page")
        needle = str(b.get("suche") or "").strip()
        page = n - 1 if n is not None and n <= count else None
        hit = None
        if needle:
            found = _pdf_hits(path, needle, [page] if page is not None else range(count))
            if found:
                hit = found[0]
                page = hit[0]
        text = _note(b)
        if page is None:
            page, text = 0, _unplaced_note(b)
            rest += 1
        else:
            placed += 1
        box = writer.pages[page].mediabox
        left, bottom, right, top = float(box.left), float(box.bottom), float(box.right), float(box.top)
        if hit:
            _, x0, t, x1, btm = hit
            y_top, y_bottom = top - t, top - btm
            xa, xb = left + x0, left + x1
            quad = ArrayObject([FloatObject(v) for v in (xa, y_top, xb, y_top, xa, y_bottom, xb, y_bottom)])
            writer.add_annotation(page, mark(Highlight(rect=(xa, y_bottom, xb, y_top), quad_points=quad,
                                                       highlight_color="ffff00", printing=True), text))
            nx = min(xb + 4, right - 24)
            rect = (nx, y_top - 20, nx + 20, y_top)
        else:
            k = free.get(page, 0)
            free[page] = k + 1
            y = max(bottom + 24, top - 30 - 26 * k)
            rect = (left + 8, y - 20, left + 28, y)
        note = mark(Text(rect=rect, text=text, open=False), text)
        note[NameObject("/Name")] = NameObject("/Comment")
        writer.add_annotation(page, note)
    with open(out, "wb") as fh:
        writer.write(fh)
    return placed, rest


def annotieren(path, findings, out=None, folder=None):
    p = Path(path)
    if not p.is_file():
        raise SystemExit(2)
    kind = p.suffix.lower()
    if kind not in (".xlsx", ".xlsm", ".docx", ".pptx", ".pdf", ".md", ".csv"):
        raise SystemExit(4)
    if folder is None:
        here = Path.cwd().resolve()
        # beside the original inside the chat's folder; an original elsewhere: the copy in the chat's folder
        folder = p.parent if here == p.resolve().parent or here in p.resolve().parents else here
    target = Path(out) if out else copy_name(p, folder)
    if target.resolve() == p.resolve():
        raise SystemExit(5)  # never the original
    findings = [b for b in findings if isinstance(b, dict) and b.get("text")]
    if kind in (".xlsx", ".xlsm"):
        placed, rest = annotate_xlsx(str(p), findings, str(target))
    elif kind == ".docx":
        placed, rest = annotate_docx(str(p), findings, str(target))
    elif kind == ".pptx":
        placed, rest = annotate_pptx(str(p), findings, str(target))
    elif kind == ".pdf":
        placed, rest = annotate_pdf(str(p), findings, str(target))
    else:
        placed, rest = annotate_text(str(p), findings, str(target))
    return {"kopie": str(target), "angebracht": placed, "ohne_stelle": rest}


def bericht(draft, folder=None, today=None):
    text = Path(draft).read_text(encoding="utf-8")
    where = Path(folder) if folder else Path.cwd()
    day = (today or dt.date.today()).strftime("%d.%m.%Y")
    out = where / f"Prüfbericht {day}.md"
    n = 2
    while out.exists():
        out = where / f"Prüfbericht {day} ({n}).md"
        n += 1
    out.write_text(text if text.endswith("\n") else text + "\n", encoding="utf-8")
    return out


# The cost of a detailed check, the same formula as belDetailCents (src/core.js): the Prüfer reads
# the material about three times (its rounds), plus its instructions and tools; it writes ~3000 tokens.
CHARS_PER_TOKEN = 3
DETAIL_ROUNDS = 3
DETAIL_FIXED_IN = 8000
DETAIL_OUT = 3000
DETAIL_EXTRA_USD = 0.0002      # Clef/Decision for the second opinion
USD_PER_EUR = 1.17             # the router's default rate (key_budget.py)
LYRIC = {"input": 0.064, "output": 0.386}   # US dollars per million, the manifest's (stable 105)


def cents(chars, prices=None, rate=USD_PER_EUR):
    prices = prices or LYRIC
    tokens = -(-max(0, int(chars)) // CHARS_PER_TOKEN)
    usd = ((tokens * DETAIL_ROUNDS + DETAIL_FIXED_IN) * float(prices.get("input", 0))
           + DETAIL_OUT * float(prices.get("output", 0))) / 1e6 + DETAIL_EXTRA_USD
    return usd / (rate or USD_PER_EUR) * 100


def cent_text(value):
    if value < 0.1:
        return "weniger als 0,1 ct"
    if value < 10:
        return f"etwa {value:.1f} ct".replace(".", ",")
    if value < 100:
        return f"etwa {round(value)} ct"
    return f"etwa {value / 100:.2f} €".replace(".", ",")


def lyric_prices(config=None):
    """Lyric's prices from opencode.json (the manifest writes them); none → the defaults."""
    import os
    folders = [Path(config)] if config else []
    if os.environ.get("XDG_CONFIG_HOME"):
        folders.append(Path(os.environ["XDG_CONFIG_HOME"]) / "opencode")
    if os.environ.get("APPDATA"):
        folders.append(Path(os.environ["APPDATA"]) / "opencode")
    folders.append(Path.home() / ".config" / "opencode")
    for folder in folders:
        try:
            data = json.loads((folder / "opencode.json").read_text(encoding="utf-8"))
            cost = data["provider"]["llmrouter"]["models"]["lyric-4"]["cost"]
            return {"input": float(cost["input"]), "output": float(cost["output"])}
        except (OSError, ValueError, KeyError, TypeError):
            continue
    return dict(LYRIC)


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):      # a name outside Windows' code page must not end the run
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    ap = argparse.ArgumentParser(prog="belege.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    pp = sub.add_parser("pruefen", help="Summen, Anteile, Prozente, Daten und Kennzahlen einer Datei prüfen")
    pp.add_argument("datei")
    pp.add_argument("--json", dest="out")
    pa = sub.add_parser("annotieren", help="Kopie mit den Befunden als Kommentare (xlsx, docx, pptx, pdf) oder Hinweisdatei (md, csv)")
    pa.add_argument("datei")
    pa.add_argument("--befunde", required=True, help="JSON: {\"befunde\": [...]} oder eine Liste")
    pa.add_argument("--ausgabe")
    pb = sub.add_parser("bericht", help="den Entwurf als »Prüfbericht <Datum>.md« in den Ordner des Chats legen")
    pb.add_argument("entwurf")
    pb.add_argument("--ordner")
    pz = sub.add_parser("zellen", help="die Zahlen einer Tabelle mit Zeilen- und Spaltentitel (für die Standard-Prüfung)")
    pz.add_argument("datei")
    pz.add_argument("--json", dest="out", required=True)
    ps = sub.add_parser("schaetzung", help="was eine gründliche Prüfung etwa kostet")
    ps.add_argument("--zeichen", type=int, default=0, help="Länge der Antwort")
    ps.add_argument("dateien", nargs="*")
    args = ap.parse_args(argv)
    if args.cmd == "annotieren":
        try:
            data = json.loads(Path(args.befunde).read_text(encoding="utf-8"))
        except (OSError, ValueError):
            print("Befunde nicht lesbar", file=sys.stderr)
            return 2
        findings = data.get("befunde", []) if isinstance(data, dict) else data
        try:
            done = annotieren(args.datei, findings if isinstance(findings, list) else [], args.ausgabe)
        except SystemExit:
            raise
        except Exception as error:
            print(f"{Path(args.datei).name}: nicht lesbar ({type(error).__name__})", file=sys.stderr)
            return 2
        print(f"Kopie: {done['kopie']} ({done['angebracht']} an ihrer Stelle, {done['ohne_stelle']} gesammelt)")
        return 0
    if args.cmd == "bericht":
        try:
            out = bericht(args.entwurf, args.ordner)
        except OSError as error:
            print(f"Bericht nicht geschrieben ({type(error).__name__})", file=sys.stderr)
            return 2
        print(f"Bericht: {out}")
        return 0
    if args.cmd == "zellen":
        try:
            result = zellen(args.datei)
        except SystemExit as stop:
            return stop.code if isinstance(stop.code, int) else 2
        except Exception as error:
            print(f"{Path(args.datei).name}: nicht lesbar ({type(error).__name__})", file=sys.stderr)
            return 2
        Path(args.out).write_text(json.dumps(result, ensure_ascii=False), encoding="utf-8")
        print(f"{len(result['zellen'])} Zahlen")
        return 0
    if args.cmd == "schaetzung":
        chars = args.zeichen
        for f in args.dateien:
            try:
                chars += Path(f).stat().st_size
            except OSError:
                pass
        value = cents(chars, lyric_prices())
        print(f"Gründlich prüfen kostet {cent_text(value)}.")
        return 0
    try:
        result = pruefen(args.datei)
    except SystemExit as stop:
        # said in words: a silent exit code made the Prüfer try ls, echo and 2>&1 (Beta 257 win)
        name = Path(args.datei).name
        if stop.code == 4:
            print(f"{name}: wird nicht nachgerechnet (nur .xlsx, .xlsm, .docx, .md, .csv). "
                  "Ein PDF oder eine andere Datei liest du mit read und prüfst sie selbst.")
            return 4
        if stop.code == 2:
            print(f"{name}: nicht gefunden – den Pfad mit glob suchen.")
            return 2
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
