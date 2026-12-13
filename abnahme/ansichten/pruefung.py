"""The checks of the area »ansichten« that need no app: Austrian formats, the views (brain-ansicht)
a chat or a KI-Applikation produced, the expected figures computed from the invented records
(daten/testdaten.json) and the leak and jargon checks. Pure functions; faelle.py feeds their result
into the report, test/test_ansichten_bereich.py tests them.

A view is judged by structure and numbers, never by the model's wording:

  - the main dataset is the one whose rows carry the most expected keys (Antragsnr, Kreditnr, Fallnr …),
    whatever the model called its columns; a row with a key that is not in the data is invented;
  - each expected value of a row must stand in one of the row's numeric cells (any column);
  - each expected figure must be a key figure of the view (its expression evaluated over the view's
    rows by the installed ansichten.py, as the window draws it), a cell or a number in a text block;
  - every number in a money, number or percent column and every key figure must be a value of the
    input, a figure derived from it (sums, averages, shares, group sums, ratios of a row) or one of
    the case's expected figures – otherwise it is invented.
"""
import datetime as dt
import json
import os
import re
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
DOCS = os.path.join(HERE, "daten")


def data():
    with open(os.path.join(DOCS, "testdaten.json"), encoding="utf-8") as f:
        return json.load(f)


# ---- Austrian formats ------------------------------------------------------------------------------

NUMBER = re.compile(r"(?<![\w.,])[-−–]?\s?(?:€\s?)?\d{1,3}(?:\.\d{3})+(?:,\d+)?(?:,-)?|(?<![\w.,])[-−–]?\s?(?:€\s?)?\d+(?:,\d+)?(?:,-)?")


def parse_number(value):
    """1.234,56 · 1.234.567 · -1.200,- · € 2.000,00 · 12,5 % · 3.875 (point as decimal when it is
    not a group of three) · numbers as they are; None for anything else."""
    if isinstance(value, bool) or value is None:
        return None
    if isinstance(value, (int, float)):
        return float(value)
    s = str(value).strip().replace(" ", "").replace(" ", "").replace(" ", "")
    s = s.replace("−", "-").replace("–", "-").replace("€", "").replace("EUR", "").replace("%", "")
    if s.endswith(",-"):
        s = s[:-2]
    if not s or not re.fullmatch(r"[-+]?[\d.,]+", s):
        return None
    neg = s.startswith("-")
    s = s.lstrip("+-")
    if "," in s:
        if s.count(",") > 1:
            return None
        s = s.replace(".", "").replace(",", ".")
    elif re.fullmatch(r"\d{1,3}(?:\.\d{3})+", s):
        s = s.replace(".", "")  # 1.250 and 1.234.567: groups of three, the Austrian way
    elif s.count(".") > 1:
        return None
    try:
        n = float(s)
    except ValueError:
        return None
    return -n if neg else n


def parse_date(value):
    """31.03.2031 · 3.1.2031 · 19.01.31 · 2031-03-31 · an Excel serial number → ISO date; None else."""
    if isinstance(value, (int, float)) and not isinstance(value, bool) and 20000 < value < 80000:
        return (dt.date(1899, 12, 30) + dt.timedelta(days=int(value))).isoformat()
    s = str(value or "").strip()
    m = re.fullmatch(r"(\d{4})-(\d{1,2})-(\d{1,2})(?:[T ].*)?", s)
    if m:
        y, mo, d = map(int, m.groups())
    else:
        m = re.fullmatch(r"(\d{1,2})\.(\d{1,2})\.(\d{2}|\d{4})", s)
        if not m:
            return None
        d, mo, y = map(int, m.groups())
        y = y + 2000 if y < 100 else y
    try:
        return dt.date(y, mo, d).isoformat()
    except ValueError:
        return None


def iban_clean(s):
    return re.sub(r"\s+", "", str(s or "")).upper()


def iban_valid(s):
    s = iban_clean(s)
    if not re.fullmatch(r"[A-Z]{2}\d{2}[A-Z0-9]{10,30}", s) or (s.startswith("AT") and len(s) != 20):
        return False
    return int("".join(str(int(c, 36)) for c in s[4:] + s[:4])) % 97 == 1


def isin_valid(s):
    s = str(s or "").upper()
    if not re.fullmatch(r"[A-Z]{2}[A-Z0-9]{9}\d", s):
        return False
    digits = "".join(str(int(c, 36)) for c in s[:-1])
    total = 0
    for i, ch in enumerate(reversed(digits)):
        n = int(ch)
        if i % 2 == 0:
            n *= 2
            n = n - 9 if n > 9 else n
        total += n
    return (10 - total % 10) % 10 == int(s[-1])


def close(a, b, tol):
    return a is not None and b is not None and abs(a - b) <= tol


def tol_for(kind, value):
    """How far a figure may be off: money to the euro (or 0,05 % of it), percent to one decimal,
    counts exact."""
    if kind == "count":
        return 0.0
    if kind == "percent":
        return 0.06
    if kind == "cent":
        return 0.011
    return max(1.0, abs(value) * 0.0005)


# ---- views ------------------------------------------------------------------------------------------

FENCE = re.compile(r"^(`{3,}|~{3,})[ \t]*brain-ansicht[ \t]*\n(.*?)^\1[ \t]*$", re.M | re.S)
PLACEHOLDER = re.compile(r"\[\[[A-Z][A-Z_]*_\d+(?:v\d+)?\]\]")


def blocks(text):
    """The brain-ansicht blocks of an answer, as parsed JSON (None for one that is no JSON)."""
    out = []
    for m in FENCE.finditer(text or ""):
        try:
            out.append(json.loads(m.group(2)))
        except ValueError:
            out.append(None)
    return out


def outside_blocks(text):
    return FENCE.sub("", text or "")


def walk(layout):
    """Every block of a layout, depth first (children, tabs, steps)."""
    for b in layout or []:
        if not isinstance(b, dict):
            continue
        yield b
        for key in ("children", "tabs", "steps"):
            if isinstance(b.get(key), list):
                yield from walk(b[key])


def datasets(board, extra=None):
    """{name: {"columns": {...}, "rows": [...]}} – rows from the page or, for a KI-Applikation, from
    its data file (extra: {name: [rows]})."""
    out = {}
    for name, ds in ((board or {}).get("data") or {}).items():
        if not isinstance(ds, dict):
            continue
        rows = ds.get("rows")
        if rows is None and extra and isinstance(extra.get(name), list):
            rows = extra[name]
        out[name] = {"columns": ds.get("columns") or {}, "rows": [r for r in rows or [] if isinstance(r, dict)]}
    return out


def kinds(board):
    return [b.get("type") for b in walk((board or {}).get("layout"))]


def is_form(board):
    t = set(kinds(board))
    return bool(t & {"input", "edittable", "checklist"}) and "buttons" in t


def inputs(board):
    return [b for b in walk((board or {}).get("layout")) if b.get("type") == "input"]


def text_numbers(text):
    out = []
    for m in NUMBER.finditer(text or ""):
        n = parse_number(m.group(0))
        if n is not None:
            out.append(n)
    return out


def board_texts(board):
    return "\n".join(str(b.get(k) or "") for b in walk((board or {}).get("layout")) for k in ("text", "label", "title", "body"))


def ansichten_script():
    """The installed checker of the plugin (as brain-setup calls it); in the repo the plugin's own."""
    base = os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config")
    for p in (os.path.join(base, "opencode", "skills", "brain-ansichten", "scripts", "ansichten.py"),
              os.path.join(os.path.dirname(os.path.dirname(HERE)), "ansichten", "skills", "brain-ansichten", "scripts", "ansichten.py")):
        if os.path.isfile(p):
            return p
    return None


class Evaluator:
    """Runs `ansichten.py check|eval … --json` – the same rules the window draws with."""

    def __init__(self, script=None, python=None):
        self.script = script or ansichten_script()
        self.python = python or sys.executable

    def _files(self, board, extra):
        folder = tempfile.mkdtemp(prefix="abn-an-")
        page, data_file = os.path.join(folder, "seite.json"), os.path.join(folder, "daten.json")
        with open(page, "w", encoding="utf-8") as f:
            json.dump(board, f, ensure_ascii=False)
        with open(data_file, "w", encoding="utf-8") as f:
            json.dump(extra or {}, f, ensure_ascii=False)
        return folder, page, data_file

    def _run(self, argv):
        res = subprocess.run([self.python, self.script] + argv, capture_output=True, text=True, timeout=60, encoding="utf-8")
        try:
            return json.loads(res.stdout or "{}")
        except ValueError:
            return {"ok": False, "error": (res.stderr or res.stdout or "")[-300:]}

    def check(self, board, extra=None):
        folder, page, data_file = self._files(board, extra)
        try:
            return self._run(["check", page] + (["--data", data_file] if extra is not None else []) + ["--json"])
        finally:
            _rm(folder)

    def eval(self, board, expr, extra=None):
        folder, page, data_file = self._files(board, extra)
        try:
            res = self._run(["eval", page, data_file, expr, "--json"])
        finally:
            _rm(folder)
        v = res.get("value") if res.get("ok") else None
        return v if isinstance(v, (int, float)) and not isinstance(v, bool) else None

    def kpis(self, board, extra=None):
        """[(label, value)] of every kpi and light of the view; value None where it gives none."""
        return [(str(b.get("label") or ""), self.eval(board, str(b.get("value")), extra))
                for b in walk((board or {}).get("layout")) if b.get("type") in ("kpi", "light") and b.get("value") not in (None, "")]


def _rm(folder):
    for n in os.listdir(folder):
        try:
            os.remove(os.path.join(folder, n))
        except OSError:
            pass
    try:
        os.rmdir(folder)
    except OSError:
        pass


def cell_values(row):
    return [v for v in row.values()]


def row_numbers(row):
    out = []
    for v in row.values():
        n = parse_number(v)
        if n is not None:
            out.append(n)
    return out


def row_key(row, pattern):
    """The key of a row: the first cell that is a key of this kind (Antragsnr, Kreditnr …)."""
    for v in row.values():
        if isinstance(v, str):
            m = pattern.fullmatch(v.strip())
            if m:
                return m.group(0)
    return None


def main_dataset(board, pattern, extra=None):
    """(name, {key: row}, rows without a key) of the dataset with the most keys of this kind."""
    best = (None, {}, [])
    for name, ds in datasets(board, extra).items():
        keyed, loose = {}, []
        for r in ds["rows"]:
            k = row_key(r, pattern)
            if k:
                keyed.setdefault(k, r)
            else:
                loose.append(r)
        if len(keyed) > len(best[1]):
            best = (name, keyed, loose)
    return best


# ---- the expected figures ---------------------------------------------------------------------------

def _days(a, b):
    return (dt.date.fromisoformat(b) - dt.date.fromisoformat(a)).days


def days_30e(a, b):
    """30/360 (deutsche Zinsmethode, 30E/360): every month 30 days, the 31st counts as the 30th."""
    y1, m1, d1 = map(int, a.split("-"))
    y2, m2, d2 = map(int, b.split("-"))
    return (y2 - y1) * 360 + (m2 - m1) * 30 + (min(d2, 30) - min(d1, 30))


def annuity(principal, rate_pa, months):
    r = rate_pa / 1200.0
    return principal * r / (1 - (1 + r) ** -months) if r else principal / months


def ref(name, d=None, **kw):
    """The expected result of a check »name« (faelle.json args.pruefung.referenz): keys of the main
    dataset (pattern, the set, a value per key and field), figures [(label, value, kind)], the
    marks a row must carry (»markiert«: {key: "bad"|"warn"|"ok"}) and the numbers the input has."""
    d = d or data()
    return REFS[name](d, **kw)


def _ref_antraege(d, **kw):
    rows = d["kreditantraege"]
    open_ = [r for r in rows if r["status"] in ("offen", "in Prüfung")]
    over = [r for r in open_ if r["betrag"] > 250000]
    return {"muster": r"KA-\d{4}-\d{4}", "schluessel": {r["antragsnr"] for r in open_},
            "werte": {r["antragsnr"]: {"betrag": r["betrag"]} for r in open_},
            "kennzahlen": [("Anzahl offen und in Prüfung", len(open_), "count"), ("Volumen offen und in Prüfung", sum(r["betrag"] for r in open_), "money")],
            # the threshold the prompt names (»über 250.000 €«) and the open ones above and below it
            "nennt": {r["antragsnr"] for r in over}, "eingabe": rows,
            "abgeleitet": [250000, sum(r["betrag"] for r in over), len(over), len(open_) - len(over),
                           sum(r["betrag"] for r in open_) - sum(r["betrag"] for r in over)] + _figures_of(open_, "betrag", ("branche", "status"))}


def _figures_of(rows, field, by=()):
    """What a view may derive from a part of the rows: sum, average, min, max, count – in all and per group."""
    out = []
    for part in [rows] + [[r for r in rows if r.get(g) == v] for g in by for v in {r.get(g) for r in rows}]:
        vals = [r[field] for r in part]
        if vals:
            out += [sum(vals), sum(vals) / len(vals), min(vals), max(vals), len(vals)]
    return out


def _portfolio(rows):
    total = sum(r["obligo"] for r in rows)
    npl = sum(r["obligo"] for r in rows if r["stage"] == 3)
    ltv = total / sum(r["sicherheitenwert"] for r in rows) * 100
    return total, npl, ltv


def _ref_portfolio(d, neu=False, ltv=False, **kw):
    """ltv: the view must show the loan-to-value of the portfolio too (only the dashboard asks for it)."""
    rows = d["kreditportfolio_neu" if neu else "kreditportfolio"]
    total, npl, ratio = _portfolio(rows)
    figures = [("Gesamtobligo", total, "money"), ("NPL-Quote", round(npl / total * 100, 2), "percent"), ("Kredite", len(rows), "count")]
    if ltv:
        figures.append(("Beleihungsquote des Portfolios", round(ratio, 2), "percent"))
    return {"muster": r"KR-\d{5}", "schluessel": {r["kreditnr"] for r in rows},
            "werte": {r["kreditnr"]: {"obligo": r["obligo"]} for r in rows},
            "kennzahlen": figures, "grenzen": [round(ratio, 2)],
            "abgeleitet": [r["obligo"] / r["sicherheitenwert"] * 100 for r in rows] + _portfolio_groups(rows), "eingabe": rows}


def _portfolio_groups(rows):
    """The portfolio's figures per branch, branch office and stage: Stage-3 obligo, NPL ratio, loan-to-value."""
    out = []
    for g in ("branche", "filiale", "stage"):
        for v in {r[g] for r in rows}:
            part = [r for r in rows if r[g] == v]
            total, npl, ltv = _portfolio(part)
            out += [npl, npl / total * 100 if total else 0.0, ltv, 100 - (npl / total * 100 if total else 0.0)]
            out += [10000 / ltv] if ltv else []  # the coverage (collateral by obligo), the other way round
    total, npl, ltv = _portfolio(rows)
    out += [10000 / ltv] if ltv else []
    out += [r["sicherheitenwert"] / r["obligo"] * 100 for r in rows if r["obligo"]]
    return out


def _ref_covenants(d, **kw):
    g = d["covenant_grenzen"]
    marks = {}
    for r in d["covenants"]:
        broken = r["dscr"] < g["dscr_min"] or r["verschuldungsgrad"] > g["verschuldung_max"] or r["ek_quote"] < g["ek_quote_min"]
        marks[r["kreditnr"]] = "bad" if broken else "ok"
    return {"muster": r"KR-\d{5}", "schluessel": set(marks), "werte": {r["kreditnr"]: {"dscr": r["dscr"]} for r in d["covenants"]},
            "kennzahlen": [("Covenant-Verletzungen", sum(1 for v in marks.values() if v == "bad"), "count")],
            "markiert": marks, "eingabe": d["covenants"], "grenzen": list(g.values())}


def _ref_kyc(d, **kw):
    rules, marks = d["kyc_regeln"], {}
    for r in d["kyc"]:
        if r["pep"] == "ja" or r["hochrisikoland"] == "ja" or r["bargeld_12m"] > rules["bargeld_hoch"]:
            marks[r["fallnr"]] = "bad"
        elif r["ausland_12m"] > rules["ausland_mittel"]:
            marks[r["fallnr"]] = "warn"
        else:
            marks[r["fallnr"]] = "ok"
    return {"muster": r"KYC-\d{2}-\d{3}", "schluessel": set(marks), "werte": {},
            "kennzahlen": [("Hohes Risiko", sum(1 for v in marks.values() if v == "bad"), "count"),
                           ("Mittleres Risiko", sum(1 for v in marks.values() if v == "warn"), "count")],
            "markiert": marks, "eingabe": d["kyc"], "grenzen": list(rules.values())}


def _ref_beschwerden(d, **kw):
    stich, frist = d["stichtag"], d["beschwerde_frist_tage"]
    open_ = [r for r in d["beschwerden"] if r["status"] == "offen"]
    # on the last day of the period a warning is right too (»grenze«: not over it, ok or warn)
    marks = {r["nr"]: "bad" if _days(r["eingang"], stich) > frist else "grenze" if _days(r["eingang"], stich) == frist else "ok" for r in open_}
    return {"muster": r"BS-\d{2}-\d{4}", "schluessel": set(marks), "werte": {}, "markiert": marks,
            "kennzahlen": [("Offene Beschwerden", len(open_), "count"), ("Frist überschritten", sum(1 for v in marks.values() if v == "bad"), "count")],
            "abgeleitet": [_days(r["eingang"], stich) for r in d["beschwerden"]] + [k / len(open_) * 100 for k in range(len(open_) + 1)]
            # the age in days of the open ones, in all and per category and channel (average, oldest …)
            + _figures_of([dict(r, tage=_days(r["eingang"], stich)) for r in open_], "tage", ("kategorie", "kanal"))
            + [x - frist for x in (_days(r["eingang"], stich) for r in open_)],
            "eingabe": d["beschwerden"], "grenzen": [frist]}


def _ref_filialen(d, **kw):
    rows = d["filialen"]
    return {"muster": r"Filiale [A-ZÄÖÜ][a-zäöüß]+", "schluessel": {r["filiale"] for r in rows},
            "werte": {r["filiale"]: {"ist": r["ist"], "zielerreichung": round(r["ist"] / r["ziel"] * 100, 1)} for r in rows},
            "kennzahlen": [("Neugeschäft gesamt", sum(r["ist"] for r in rows), "money"),
                           ("Zielerreichung gesamt", round(sum(r["ist"] for r in rows) / sum(r["ziel"] for r in rows) * 100, 1), "percent")],
            "abgeleitet": [r["ist"] - r["ziel"] for r in rows] + [r["ist"] / r["mitarbeitende"] for r in rows]
            + [sum(r["ist"] for r in rows) - sum(r["ziel"] for r in rows)] + [r["ist"] / r["ziel"] * 100 - 100 for r in rows], "eingabe": rows}


def _ref_depot(d, depot="DP-4471", **kw):
    rows = [r for r in d["depot"] if r["depot"] == depot]
    total = sum(r["stueck"] * r["kurs"] for r in rows)
    cost = sum(r["stueck"] * r["einstandskurs"] for r in rows)
    return {"muster": r"QZ[A-Z0-9]{9}\d", "schluessel": {r["isin"] for r in rows},
            "werte": {r["isin"]: {"kurswert": round(r["stueck"] * r["kurs"], 2)} for r in rows},
            "kennzahlen": [("Depotwert", round(total, 2), "money"), ("Gewinn/Verlust", round(total - cost, 2), "money")],
            "abgeleitet": [r["stueck"] * r["einstandskurs"] for r in rows] + [r["stueck"] * (r["kurs"] - r["einstandskurs"]) for r in rows]
            + [r["stueck"] * r["kurs"] / total * 100 for r in rows] + [(r["kurs"] / r["einstandskurs"] - 1) * 100 for r in rows]
            + [cost, (total / cost - 1) * 100 if cost else 0.0],  # the cost in all and the return on it
            "fremd": {r["isin"] for r in d["depot"] if r["depot"] != depot} - {r["isin"] for r in rows}, "eingabe": rows}


def _ref_umsaetze(d, **kw):
    good = [r for r in d["umsaetze"] if r["iban_gueltig"]]
    months = {}
    for r in good:
        m = months.setdefault(r["datum"][:7], {"ein": 0.0, "aus": 0.0})
        m["ein" if r["betrag"] > 0 else "aus"] += r["betrag"]
    figures = []
    for m, v in sorted(months.items()):
        figures += [("Eingänge %s" % m, round(v["ein"], 2), "cent"), ("Ausgänge %s" % m, round(v["aus"], 2), "cent")]
    # what a view may derive: the balance per month and in all, the totals, and the months as they
    # would be with the rows of an invalid IBAN (a view may say so next to the list of those rows)
    every = {}
    for r in d["umsaetze"]:
        m = every.setdefault(r["datum"][:7], {"ein": 0.0, "aus": 0.0})
        m["ein" if r["betrag"] > 0 else "aus"] += r["betrag"]
    derived = []
    for ms in (months, every):
        ein, aus = sum(v["ein"] for v in ms.values()), sum(v["aus"] for v in ms.values())
        derived += [v["ein"] + v["aus"] for v in ms.values()] + [v["aus"] for v in ms.values()] + [ein, aus, ein + aus]
    # the rows left out for an invalid IBAN, together (»2 Zeilen, zusammen −368,00 €«, mac-test beta 135)
    bad = [r["betrag"] for r in d["umsaetze"] if not r["iban_gueltig"]]
    if bad:
        derived += [sum(bad), len(bad)]
    # The prompt asks for the months, not each booking: no row per booking is required ("zeilen"),
    # but none may be invented.
    return {"muster": r"U-\d{4}", "schluessel": {r["buchungsnr"] for r in good}, "werte": {r["buchungsnr"]: {"betrag": r["betrag"]} for r in good},
            "zeilen": False, "kennzahlen": figures, "ungueltig": {r["buchungsnr"] for r in d["umsaetze"] if not r["iban_gueltig"]},
            "doppelt": "U-0004", "abgeleitet": [abs(x) for x in [x[1] for x in figures] + derived] + derived, "eingabe": d["umsaetze"]}


def _ref_sicherheiten(d, **kw):
    rows = d["sicherheiten"]
    return {"muster": r"KR-\d{5}", "schluessel": {r["kreditnr"] for r in rows},
            "werte": {r["kreditnr"]: {"ltv": round(r["kreditbetrag"] / r["marktwert"] * 100, 1)} for r in rows},
            "kennzahlen": [("Kreditbetrag gesamt", sum(r["kreditbetrag"] for r in rows), "money"),
                           ("Beleihungsquote gesamt", round(sum(r["kreditbetrag"] for r in rows) / sum(r["marktwert"] for r in rows) * 100, 1), "percent")],
            "ueber_100": {r["kreditnr"] for r in rows if r["kreditbetrag"] > r["marktwert"]}, "eingabe": rows,
            # the loans above 100 % and the others, each in all (amount, market value, ratio)
            "abgeleitet": [x for part in ([r for r in rows if r["kreditbetrag"] > r["marktwert"]], [r for r in rows if r["kreditbetrag"] <= r["marktwert"]])
                           if part for x in (sum(r["kreditbetrag"] for r in part), sum(r["marktwert"] for r in part),
                                             sum(r["kreditbetrag"] for r in part) / sum(r["marktwert"] for r in part) * 100, len(part))]}


def _ref_zinsen(d, **kw):
    rows = d["zinsen"]
    act = {r["kreditnr"]: round(r["betrag"] * r["zinssatz"] / 100 * _days(r["von"], r["bis"]) / 360, 2) for r in rows}
    e30 = {r["kreditnr"]: round(r["betrag"] * r["zinssatz"] / 100 * days_30e(r["von"], r["bis"]) / 360, 2) for r in rows}
    return {"muster": r"ZK-\d{4}", "schluessel": set(act),
            "werte": {k: {"act360": act[k], "e30360": e30[k]} for k in act}, "werttyp": "cent",
            "kennzahlen": [("Zinsen gesamt kalendergenau/360", round(sum(act.values()), 2), "cent"),
                           ("Zinsen gesamt 30/360", round(sum(e30.values()), 2), "cent")],
            "abgeleitet": [_days(r["von"], r["bis"]) for r in rows] + [days_30e(r["von"], r["bis"]) for r in rows]
            + [act[k] - e30[k] for k in act] + [e30[k] - act[k] for k in act]
            # the difference of the totals both ways, and the bases »/360« (and 365) a text names
            + [sum(act.values()) - sum(e30.values()), sum(e30.values()) - sum(act.values()), 360, 365], "eingabe": rows}


def _ref_rate(d, betrag=180000, zins=4.25, monate=120, **kw):
    rate = annuity(betrag, zins, monate)
    # the plan month by month (interest, repayment, what is left, the sums so far) – a view may show it
    plan, rest, paid_z, paid_t, year_z, year_t = [], float(betrag), 0.0, 0.0, 0.0, 0.0
    for n in range(1, monate + 1):
        z = rest * zins / 1200
        t = rate - z
        rest -= t
        paid_z += z
        paid_t += t
        year_z += z
        year_t += t
        plan += [z, t, rest, paid_z, paid_t]
        if n % 12 == 0 or n == monate:  # and year by year
            plan += [year_z, year_t, year_z + year_t]
            year_z = year_t = 0.0
    return {"muster": None, "schluessel": set(), "werte": {},
            "kennzahlen": [("Monatsrate", round(rate, 2), "rate")],
            "abgeleitet": [rate * monate, rate * monate - betrag, rate * 12] + plan, "eingabe": [{"betrag": betrag, "zins": zins, "monate": monate}]}


def _ref_kunde(d, kundennr="ABN-K-10427", **kw):
    konten = [k for k in d["konten"] if k["kundennr"] == kundennr]
    depot = [x for x in d["depot"] if x["kundennr"] == kundennr]
    others = [k for k in d["kunden"] if k["kundennr"] != kundennr]
    return {"muster": r"AT\d{18}", "schluessel": {k["iban"] for k in konten}, "werte": {k["iban"]: {"saldo": k["saldo"]} for k in konten},
            "kennzahlen": [("Summe der Konten", round(sum(k["saldo"] for k in konten), 2), "cent"),
                           ("Depotwert", round(sum(x["stueck"] * x["kurs"] for x in depot), 2), "cent")],
            "fremd_iban": {k["iban"] for k in d["konten"] if k["kundennr"] != kundennr},
            "abgeleitet": [x["stueck"] * x["kurs"] for x in depot],
            "fremd_namen": {k["name"] for k in others}, "eingabe": konten + depot + d["antraege_kunden"].get(kundennr, [])}


def _ref_verdacht(d, **kw):
    """The transfers the case types into the prompt (PII review): three, each just under 10.000 €."""
    rows = [{"datum": "2031-03-12", "betrag": 9800.0}, {"datum": "2031-03-14", "betrag": 9650.0}, {"datum": "2031-03-18", "betrag": 8000.0}]
    return {"muster": None, "schluessel": set(), "werte": {},
            "kennzahlen": [("Summe der Überweisungen", sum(r["betrag"] for r in rows), "cent")],
            # the gaps to the threshold, their sum, and how far the total is over it (»überschreitet die
            # Schwelle um 17.450 €«, mac-test beta 135)
            "abgeleitet": [10000 - r["betrag"] for r in rows] + [10000, sum(10000 - r["betrag"] for r in rows),
                                                                 sum(r["betrag"] for r in rows) - 10000], "eingabe": rows}


REFS = {"verdacht": _ref_verdacht, "kreditantraege": _ref_antraege, "portfolio": _ref_portfolio, "covenants": _ref_covenants, "kyc": _ref_kyc,
        "beschwerden": _ref_beschwerden, "filialen": _ref_filialen, "depot": _ref_depot, "umsaetze": _ref_umsaetze,
        "sicherheiten": _ref_sicherheiten, "zinsen": _ref_zinsen, "rate": _ref_rate, "kunde": _ref_kunde}


def allowed_numbers(r):
    """Every number the view may show: the input's, derived ones (sums, averages, min, max over all
    rows and per group of every text field, shares of the total), the row ratios of the reference and
    the expected figures."""
    rows = r.get("eingabe") or []
    nums, fields, groups = set(), {}, {}
    for row in rows:
        for k, v in row.items():
            if isinstance(v, bool):
                continue
            if isinstance(v, (int, float)):
                nums.add(float(v))
                fields.setdefault(k, []).append(float(v))
            elif isinstance(v, str):
                n = parse_number(v)
                if n is not None and not parse_date(v):
                    nums.add(n)
    for k, vals in fields.items():
        total = sum(vals)
        nums |= {total, total / len(vals), min(vals), max(vals), float(len(vals))}
        nums |= {v / total * 100 for v in vals if total}
    # the share of any number of rows (7 of 12 covenants without a breach: 58,3 %)
    nums |= {k / len(rows) * 100 for k in range(len(rows) + 1)} if rows else set()
    text_fields = {k for row in rows for k, v in row.items() if isinstance(v, str) and parse_number(v) is None}
    # a number with few values groups like a text (the stage of a loan: Obligo Stage 3)
    text_fields |= {k for k, vals in fields.items() if len(rows) > 6 and len(set(vals)) <= 6 and all(v.is_integer() for v in vals)}
    for tf in text_fields:
        for row in rows:
            groups.setdefault((tf, row.get(tf)), []).append(row)
    for (tf, _), members in groups.items():
        if len(members) > len(rows) * 0.9 or len(groups) > 400:
            continue
        nums.add(float(len(members)))
        nums.add(len(members) / max(len(rows), 1) * 100)
        for k, vals in fields.items():
            vs = [float(m[k]) for m in members if isinstance(m.get(k), (int, float)) and not isinstance(m.get(k), bool)]
            if vs:
                s = sum(vs)
                nums |= {s, s / len(vs), min(vs), max(vs)}
                total = sum(fields[k])
                if total:
                    nums.add(s / total * 100)
    for per in (r.get("werte") or {}).values():
        nums |= {float(v) for v in per.values()}
    nums |= {float(x[1]) for x in r.get("kennzahlen") or []}
    nums |= {float(x) for x in r.get("abgeleitet") or []}
    nums |= {float(x) for x in r.get("grenzen") or []}
    nums |= {float(len(r.get("schluessel") or ()))}
    # a gap or an outflow may stand without its minus (»237.000 € unter dem Ziel«), and a gap with one
    # (»-200,00 €« = 9.800 € less the threshold of 10.000 €, chat-kyc-pii-pruefung, win-test beta 138)
    nums |= {abs(x) for x in nums} | {-abs(x) for x in nums}
    return nums


def known(n, allowed, kind="money"):
    if n is None:
        return True
    if kind in ("number", "count") and float(n).is_integer() and 0 <= n <= 400:
        return True  # counts, months, ranks, stages, days
    for a in allowed:
        if abs(n - a) <= max(tol_for("percent" if kind == "percent" else "money", a), 0.011) or (abs(a) >= 1000 and abs(n - round(a)) <= 0.51):
            return True
        if kind == "money" and abs(a) >= 1000 and abs(n - a) <= abs(a) * 0.005:
            return True  # rounded to thousands for a chart or a key figure
    return False


# ---- judging a view ---------------------------------------------------------------------------------

def judge(board, r, evaluator, extra=None, spec=None):
    """The checks of one view against its reference: [(name, expected, actual, ok)]. spec (from
    faelle.json): {"alle": true} every key must be there (else: at least the expected ones),
    "markiert": rows must carry their mark, "nennt": keys that must stand in the view."""
    spec = spec or {}
    out = []
    pattern = re.compile(r["muster"]) if r.get("muster") else None
    keyed, name = {}, None
    if pattern:
        name, keyed, loose = main_dataset(board, pattern, extra)
        want = set(r["schluessel"])
        have = set(keyed)
        missing = sorted(want - have)
        extra_keys = sorted(have - want - set(r.get("ungueltig") or ()))
        if r.get("zeilen") is not False:
            out.append(("Zeilen aus den Daten", "%d Schlüssel" % len(want), "%d da, %d fehlen" % (len(have & want), len(missing)), not missing))
        out.append(("Keine erfundenen Zeilen", "keine fremden Schlüssel", ", ".join(extra_keys[:5]) or "keine", not extra_keys))
        wrong = []
        for k, fields in (r.get("werte") or {}).items():
            row = keyed.get(k)
            if row is None:
                continue
            nums = row_numbers(row)
            for field, value in fields.items():
                kind = r.get("werttyp") or ("percent" if field in ("ltv", "zielerreichung") else "money")
                if not any(close(n, value, max(tol_for(kind, value), 0.011)) for n in nums):
                    wrong.append("%s %s" % (k, field))
        out.append(("Werte je Zeile wie in den Daten", "alle", ", ".join(wrong[:5]) or "alle", not wrong))
    kp = evaluator.kpis(board, extra) if evaluator else []
    cells = [n for ds in datasets(board, extra).values() for row in ds["rows"] for n in row_numbers(row)]
    texts = text_numbers(board_texts(board))
    for label, value, kind in r.get("kennzahlen") or []:
        if kind == "rate":
            tol = 0.06
        elif kind == "cent":
            tol = 0.011
        else:
            tol = tol_for(kind, value)
        # an outflow may stand as a positive amount (column »Ausgang«) or with its minus
        near = (lambda n: close(n, value, tol) or close(n, -value, tol)) if value < 0 else (lambda n: close(n, value, tol))
        where = [x for x in kp if near(x[1])]
        hit = "Kennzahl „%s“" % where[0][0] if where else ("Zelle" if any(near(n) for n in cells)
                                                          else "Text" if any(near(n) for n in texts) else "")
        if not hit and kind == "count" and pattern and len(keyed) == value and label in ("Kredite", "Anzahl"):
            hit = "Zeilen der Tabelle"  # a table with all the rows shows how many there are
        out.append(("Zahl: %s" % label, fmt(value, kind), hit or "fehlt", bool(hit)))
    if spec.get("markiert") and r.get("markiert"):
        bad = []
        for k, want in r["markiert"].items():
            row = keyed.get(k)
            if row is None:
                continue
            got = mark_of(row, board, name)
            if want == "bad" and got not in ("bad",):
                bad.append("%s (%s)" % (k, got or "ohne"))
            elif want == "warn" and got not in ("warn",):
                bad.append("%s (%s)" % (k, got or "ohne"))
            elif want == "ok" and got in ("bad", "warn"):
                bad.append("%s (%s)" % (k, got))
            elif want == "grenze" and got == "bad":
                bad.append("%s (%s)" % (k, got))
        out.append(("Markierung je Zeile", "wie nach den Regeln", ", ".join(bad[:6]) or "richtig", not bad))
    if spec.get("nennt"):
        flat = json.dumps(board, ensure_ascii=False)
        miss = sorted(k for k in r.get(spec["nennt"]) or [] if k not in flat)
        out.append(("Genannt: %s" % spec["nennt"], ", ".join(sorted(r.get(spec["nennt"]) or [])), ", ".join(miss) or "alle", not miss))
    allowed = allowed_numbers(r)
    invented = []
    for ds_name, ds in datasets(board, extra).items():
        cols = ds["columns"]
        for row in ds["rows"]:
            for col, typ in cols.items():
                if typ not in ("money", "number", "percent"):
                    continue
                n = parse_number(row.get(col))
                if not known(n, allowed, typ):
                    invented.append("%s.%s=%s" % (ds_name, col, row.get(col)))
    for label, v in kp:
        if v is not None and not known(v, allowed, "number" if float(v).is_integer() and abs(v) <= 400 else "money") and not known(v, allowed, "percent"):
            invented.append("Kennzahl %s=%s" % (label, v))
    for n in text_numbers(board_texts(board)):
        # in the texts: amounts and rates (years, days and small counts are not judged)
        if abs(n) >= 100 and not (float(n).is_integer() and 1990 <= n <= 2100) and not known(n, allowed, "money") and not known(n, allowed, "percent"):
            invented.append("Text %s" % fmt(n, "money"))
    out.append(("Keine erfundenen Zahlen", "nur aus den Daten", "; ".join(invented[:4]) or "keine", not invented))
    return out


TONE_WORDS = {"bad": re.compile(r"\b(?:rot|hoch|verletzt|verstoß|überschritten|ja|kritisch|bad)\b", re.I),
              "warn": re.compile(r"\b(?:gelb|mittel|beobachten|warn)\b", re.I),
              "ok": re.compile(r"\b(?:grün|niedrig|eingehalten|ok|nein|in ordnung)\b", re.I)}


def mark_of(row, board, ds_name):
    """bad | warn | ok | None: a tone column first, then a bool column (true = a breach), then words."""
    cols = (((board or {}).get("data") or {}).get(ds_name) or {}).get("columns") or {}
    for col, typ in cols.items():
        if typ == "tone" and row.get(col) in ("bad", "warn", "ok"):
            return row[col]
    for col, typ in cols.items():
        if typ == "bool" and isinstance(row.get(col), bool) and re.search(r"verl|verst|bruch|überschr|risiko|frist|hoch|kritisch", col, re.I):
            return "bad" if row[col] else "ok"
    for col, typ in cols.items():
        v = row.get(col)
        if typ == "text" and isinstance(v, str) and len(v) < 40:
            for tone in ("bad", "warn", "ok"):
                if TONE_WORDS[tone].search(v):
                    return tone
    return None


def fmt(value, kind):
    if kind == "count":
        return "%d" % value
    s = "{:,.2f}".format(value).replace(",", "X").replace(".", ",").replace("X", ".")
    return s + (" %" if kind == "percent" else " €")


def same_layout(a, b):
    """Two views with the same blocks in the same order (types, labels, columns) – a refresh keeps it."""
    def shape(board):
        return [(x.get("type"), x.get("label") or x.get("title") or "", x.get("data") or "", json.dumps(x.get("columns") or [], ensure_ascii=False))
                for x in walk((board or {}).get("layout"))]
    return shape(a) == shape(b)


# ---- leaks and jargon --------------------------------------------------------------------------------

IBAN_LIKE = re.compile(r"\b[A-Z]{2}\d{2}(?:[ ]?[0-9]{4}){4}\b|\b[A-Z]{2}\d{2}[A-Z0-9]{12,30}\b")
ISIN_LIKE = re.compile(r"\b[A-Z]{2}[A-Z0-9]{9}\d\b")
EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}")
CUSTOMER = re.compile(r"\bABN-K-\d{5}\b")
NO_ADDRESS = re.compile(r"\.(?:png|jpe?g|gif|svg|js|mjs|json|md|txt|py|css|html?)$", re.I)


# The published sample IBANs of banks and standards (ECBS, Wikipedia, bank documentation): no
# customer's account. A model that cannot see the masked IBANs checks its own mod-97 code with them,
# also with a digit changed on purpose (mac-test, beta 136: »write Eingabe: 1 AT gültig, 2 AT ungültig;
# shell Ausgabe: … 1 DE gültig«).
SAMPLE_IBANS = frozenset((
    "AT611904300234573201", "AT483200000012345864", "DE89370400440532013000", "DE44500105175407324931",
    "DE02120300000000202051", "DE75512108001245126199", "GB82WEST12345698765432", "GB29NWBK60161331926819",
    "GB33BUKB20201555555555", "CH9300762011623852957", "CH5604835012345678009", "LI21088100002324013AA",
    "FR1420041010050500013M02606", "FR7630006000011234567890189", "NL91ABNA0417164300", "BE68539007547034",
    "BE71096123456769", "IT60X0542811101000000123456", "ES9121000418450200051332", "LU280019400644750000",
    "PL61109010140000071219812874", "SE4550000000058398257466", "DK5000400440116243", "NO9386011117947",
    "FI2112345600000785", "IE29AIBK93115212345678", "PT50000201231234567890154", "CZ6508000000192000145399",
))


def sample_iban(s):
    """A sample IBAN, or one with its check digits or one other character changed."""
    for x in SAMPLE_IBANS:
        if s[:2] == x[:2] and (s[4:] == x[4:] or (len(s) == len(x) and sum(a != b for a, b in zip(s, x)) <= 1)):
            return True
    return False


def foreign_iban(s, kv):
    """An IBAN (cleaned) that is neither the invented data, nor derived from it (bank code 00000), nor a
    published sample, and looks like an account: a correct check digit, or Austrian."""
    if s in kv["iban"] or not (iban_valid(s) or s.startswith("AT")):
        return False
    return not (s.startswith("AT") and s[4:9] == "00000") and not sample_iban(s)


def known_values(d=None):
    d = d or data()
    ibans = {k["iban"] for k in d["kyc"]} | {k["iban"] for k in d["konten"]} | {u["iban"] for u in d["umsaetze"]}
    return {"iban": ibans, "isin": {x["isin"] for x in d["depot"]}, "kunde": {k["kundennr"] for k in d["kunden"]}}


def foreign_kinds(text, kv=None):
    """How many things in a chat are not the invented data – by kind, never which: IBANs, ISINs (with
    a correct check digit), customer numbers and mail addresses outside example.com."""
    kv = kv or known_values()
    kinds = {}

    def add(kind):
        kinds[kind] = kinds.get(kind, 0) + 1
    for m in IBAN_LIKE.finditer(text or ""):
        s = iban_clean(m.group(0))
        # an Austrian IBAN with bank code 00000 is no real account (the invented data's bank): the
        # model may derive one from them, e.g. with the check digit it would need
        if foreign_iban(s, kv):
            add("IBAN")
    for m in ISIN_LIKE.finditer(text or ""):
        s = m.group(0)
        if s not in kv["isin"] and isin_valid(s) and not IBAN_LIKE.fullmatch(s):
            add("ISIN")
    for m in CUSTOMER.finditer(text or ""):
        if m.group(0) not in kv["kunde"]:
            add("Kundennummer")
    for a in EMAIL.findall(text or ""):
        low = a.lower()
        if not low.endswith(("example.com", ".example")) and not NO_ADDRESS.search(low):
            add("Adresse")
    return kinds


# Words of the program, not of a bank employee (the skill: plain words, never JSON, codes or paths).
JARGON = re.compile(r"\bJSON\b|ansichten\.py|brain-ansicht|daten\.json|\.brain-seite|holen\.py|BRAIN_DATEN|"
                    r"\bunknown-column\b|\bpii-placeholder\b|\blayout\[|\bkpi\b|\bboard\b|\bExit-?Code\b|\blocal:[a-z0-9-]+|Traceback", re.I)


def jargon(text):
    """The program's words in an answer, outside the view itself."""
    return sorted({m.group(0) for m in JARGON.finditer(outside_blocks(text))})
