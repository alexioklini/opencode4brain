"""The tools a model gets: describe the database, run a SELECT, look up one customer.

Descriptions are English (for the model), the data is German. Answers are compact text.
"""
from __future__ import annotations

import sqlite3
from pathlib import Path

from . import sql

# table -> (what it is, [(column, meaning)])
TABELLEN = [
    ("kunden", "customers", [
        ("kundennummer", "PK"), ("anrede", "Herr|Frau"), ("vorname", ""), ("nachname", ""), ("geburtsdatum", ""),
        ("strasse", ""), ("plz", ""), ("ort", ""), ("land", "AT|DE"), ("email", ""), ("telefon", ""),
        ("kundenbetreuer", "adviser, a name"), ("risikoklasse", "1 cautious … 5 speculative"), ("kunde_seit", ""),
        ("geaendert_am", "last change of these data, else NULL")]),
    ("konten", "accounts", [
        ("konto_id", "PK"), ("kundennummer", "FK kunden"), ("iban", ""), ("art", "Giro|Spar|Depotverrechnung|Kredit"),
        ("waehrung", "EUR, few USD/CHF"), ("eroeffnungssaldo_cent", "balance before the first transaction in this table"),
        ("saldo_cent", "balance now = eroeffnungssaldo_cent + sum of transaktionen; Kredit is negative; Giro below 0 = overdrawn"),
        ("dispo_limit_cent", "agreed overdraft"), ("eroeffnet_am", ""), ("status", "aktiv|ruhend (dormant)|geschlossen")]),
    ("transaktionen", "bookings on accounts", [
        ("transaktion_id", "PK, rising with time"), ("konto_id", "FK konten"), ("buchungsdatum", ""),
        ("betrag_cent", "+ in, − out"), ("waehrung", ""),
        ("art", "Überweisung|Lastschrift|Kartenzahlung|Wertpapierkauf|Wertpapierverkauf|Zinsen|Gebühr"),
        ("gegenpartei", "other side, a name"), ("verwendungszweck", "text, e.g. 'Gehalt 11/2026'"),
        ("isin", "only for Wertpapierkauf/-verkauf"), ("stueck", "units traded; price = abs(betrag_cent)/stueck")]),
    ("wertpapiere", "securities", [
        ("isin", "PK"), ("name", ""), ("art", "Aktie|Anleihe|Fonds|ETF"), ("waehrung", ""), ("branche", "sector"),
        ("letzter_kurs_cent", "latest price per unit"), ("kurs_datum", "")]),
    ("kurse", "price history, month ends", [("isin", "FK"), ("datum", ""), ("kurs_cent", "")]),
    ("depots", "securities accounts", [
        ("depot_id", "PK"), ("kundennummer", "FK kunden"), ("depotnummer", ""),
        ("verrechnungskonto_id", "FK konten: where its trades are booked"), ("eroeffnet_am", "")]),
    ("depotpositionen", "holdings", [
        ("depot_id", "FK"), ("isin", "FK"), ("stueck", "units held"), ("einstandskurs_cent", "average purchase price per unit")]),
    ("depotbestand", "VIEW: holdings valued at the latest price", [
        ("depot_id", ""), ("kundennummer", ""), ("isin", ""), ("name", ""), ("art", ""), ("stueck", ""), ("einstandskurs_cent", ""),
        ("letzter_kurs_cent", ""), ("kurswert_cent", "stueck × latest price"), ("anteil_prozent", "share of the depot's value, 0–100")]),
    ("ereignisse", "what happened lately (live part only)", [
        ("ereignis_id", "PK"), ("zeitpunkt", "UTC"), ("art", "buchung|ueberziehung|kunde_geaendert|kunde_neu|konto_neu|kurs"), ("daten", "JSON")]),
]

BEISPIELE = [
    ("Customers with more than 30 % of a depot in one security",
     "SELECT k.kundennummer, k.vorname, k.nachname, b.name, b.anteil_prozent FROM depotbestand b JOIN kunden k ON k.kundennummer = b.kundennummer "
     "WHERE b.anteil_prozent > 30 ORDER BY b.anteil_prozent DESC"),
    ("Largest outgoing transfers in the 90 days before the reference date",
     "SELECT t.buchungsdatum, o.kundennummer, t.betrag_cent / 100.0 AS betrag_eur, t.gegenpartei, t.verwendungszweck FROM transaktionen t "
     "JOIN konten o ON o.konto_id = t.konto_id WHERE t.art = 'Überweisung' AND t.betrag_cent < 0 "
     "AND t.buchungsdatum > date((SELECT wert FROM meta WHERE schluessel = 'stichtag'), '-90 days') ORDER BY t.betrag_cent LIMIT 20"),
    ("Overdrawn current accounts",
     "SELECT konto_id, kundennummer, saldo_cent / 100.0 AS saldo_eur, dispo_limit_cent / 100.0 AS dispo_eur FROM konten "
     "WHERE art = 'Giro' AND saldo_cent < 0 ORDER BY saldo_cent"),
]

WERKZEUGE = [
    {"name": "describe_database",
     "description": "Describes the demo bank's database: tables, columns and their meaning, row counts, the reference date and example queries. "
                    "Call this first, before run_sql. The data is fictitious; table and column names are German.",
     "inputSchema": {"type": "object", "properties": {}, "additionalProperties": False}},
    {"name": "run_sql",
     "description": "Runs ONE read-only SQL SELECT (SQLite dialect; WITH is allowed) on the demo bank and returns the rows as a text table "
                    f"(columns separated by ' | '). At most {sql.ZEILEN_MAX} rows come back; a longer result is cut and says how many rows there are, "
                    "so aggregate (GROUP BY, count, sum) or filter instead of fetching everything. Money columns end in _cent: divide by 100.0 for euro. "
                    "Dates are text YYYY-MM-DD. On an error the answer says what to correct.",
     "inputSchema": {"type": "object", "properties": {"query": {"type": "string", "description": "One SELECT statement."}},
                     "required": ["query"], "additionalProperties": False}},
    {"name": "customer_overview",
     "description": "Everything about one customer of the demo bank in one call: master data, accounts with balances, depot holdings with value, "
                    "and the latest bookings. Give the customer number (e.g. 100042) or a name or part of it; several matches come back as a list to choose from.",
     "inputSchema": {"type": "object", "properties": {"customer": {"type": "string", "description": "Customer number or (part of) a name."}},
                     "required": ["customer"], "additionalProperties": False}},
]


def _lese(pfad: Path) -> sqlite3.Connection:
    return sqlite3.connect(f"file:{Path(pfad).as_posix()}?mode=ro", uri=True, timeout=5)


def _euro(cent: int, waehrung: str = "EUR") -> str:
    text = f"{abs(cent) // 100:,}".replace(",", ".") + f",{abs(cent) % 100:02d}"
    return ("-" if cent < 0 else "") + text + " " + waehrung


def beschreibe(pfad: Path) -> str:
    db = _lese(pfad)
    try:
        meta = dict(db.execute("SELECT schluessel, wert FROM meta"))
        neueste = db.execute("SELECT max(buchungsdatum) FROM transaktionen").fetchone()[0]
        zeilen = [
            "Demo-Bank: fictitious bank data in SQLite. Table and column names are German. Query it with run_sql.",
            f"Reference date (Stichtag): {meta['stichtag']}. The history covers {meta['zeitraum_von']} to {meta['stichtag']}; treat the Stichtag as "
            f"\"today\" for questions like \"last 3 months\". Bookings after it are live demo data (newest booking: {neueste}).",
            "Money: whole cents in columns ending _cent (divide by 100.0 for euro). Dates: text YYYY-MM-DD.",
            "",
        ]
        for name, was, spalten in TABELLEN:
            anzahl = db.execute(f"SELECT count(*) FROM {name}").fetchone()[0]
            zeilen.append(f"{name} ({anzahl} rows) – {was}")
            zeilen.append("  " + ", ".join(s if not b else f"{s} ({b})" for s, b in spalten))
        zeilen += ["", "meta(schluessel, wert) holds 'stichtag' and 'zeitraum_von'.", "", "Examples:"]
        for titel, abfrage in BEISPIELE:
            zeilen += [f"-- {titel}", abfrage]
        return "\n".join(zeilen)
    finally:
        db.close()


def kunde(pfad: Path, suche: str) -> tuple[str, bool]:
    """-> (text, is_error)."""
    suche = (suche or "").strip()
    if not suche:
        return "Give a customer number (e.g. 100042) or a name in `customer`.", True
    db = _lese(pfad)
    try:
        if suche.isdigit():
            treffer = db.execute("SELECT kundennummer FROM kunden WHERE kundennummer = ?", (int(suche),)).fetchall()
        else:
            muster = [f"%{teil}%" for teil in suche.replace(",", " ").split()][:4]
            wo = " AND ".join("(vorname LIKE ? OR nachname LIKE ?)" for _ in muster)
            treffer = db.execute(f"SELECT kundennummer FROM kunden WHERE {wo} ORDER BY nachname, vorname LIMIT 21",
                                 [m for m in muster for _ in (0, 1)]).fetchall()
        if not treffer:
            return f"No customer matches '{suche}'. Try a part of the last name, or search with run_sql in table kunden.", True
        if len(treffer) > 1:
            marken = ",".join("?" * len(treffer[:20]))
            zeilen = [f"{n} | {v} {na} | {plz} {ort}" for n, v, na, plz, ort in db.execute(
                f"SELECT kundennummer, vorname, nachname, plz, ort FROM kunden WHERE kundennummer IN ({marken}) ORDER BY nachname, vorname",
                [t[0] for t in treffer[:20]])]
            mehr = " (more than 20, narrow the name)" if len(treffer) > 20 else ""
            return f"Several customers match '{suche}'{mehr}. Call customer_overview again with the number:\n" + "\n".join(zeilen), False
        nummer = treffer[0][0]
        k = db.execute("SELECT anrede, vorname, nachname, geburtsdatum, strasse, plz, ort, land, email, telefon, kundenbetreuer, risikoklasse, "
                       "kunde_seit, geaendert_am FROM kunden WHERE kundennummer = ?", (nummer,)).fetchone()
        zeilen = [f"Kunde {nummer}: {k[0]} {k[1]} {k[2]}, geboren {k[3]}",
                  f"Adresse: {k[4]}, {k[5]} {k[6]}, {k[7]} · {k[8]} · {k[9]}",
                  f"Kundenbetreuer: {k[10]} · Risikoklasse {k[11]} · Kunde seit {k[12]}" + (f" · Daten geändert am {k[13]}" if k[13] else ""),
                  "", "Konten (konto_id | art | iban | saldo | dispo | status):"]
        for konto, art, iban_, waehrung, saldo, dispo, status in db.execute(
                "SELECT konto_id, art, iban, waehrung, saldo_cent, dispo_limit_cent, status FROM konten WHERE kundennummer = ? ORDER BY konto_id", (nummer,)):
            zeilen.append(f"{konto} | {art} | {iban_} | {_euro(saldo, waehrung)} | {_euro(dispo, waehrung)} | {status}")
        bestand = db.execute("SELECT depot_id, isin, name, stueck, kurswert_cent, anteil_prozent FROM depotbestand WHERE kundennummer = ? "
                             "ORDER BY kurswert_cent DESC", (nummer,)).fetchall()
        if bestand:
            zeilen += ["", f"Depot {bestand[0][0]}, Wert {_euro(sum(b[4] for b in bestand))} (isin | name | stueck | kurswert | anteil):"]
            zeilen += [f"{b[1]} | {b[2]} | {b[3]} | {_euro(b[4])} | {b[5]:g} %" for b in bestand]
        zeilen += ["", "Letzte Buchungen (datum | konto_id | betrag | art | gegenpartei | verwendungszweck):"]
        for d, konto, betrag, waehrung, art, wer, zweck in db.execute(
                "SELECT t.buchungsdatum, t.konto_id, t.betrag_cent, t.waehrung, t.art, t.gegenpartei, t.verwendungszweck FROM transaktionen t "
                "JOIN konten o ON o.konto_id = t.konto_id WHERE o.kundennummer = ? ORDER BY t.transaktion_id DESC LIMIT 10", (nummer,)):
            zeilen.append(f"{d} | {konto} | {_euro(betrag, waehrung)} | {art} | {wer} | {zweck}")
        return "\n".join(zeilen), False
    finally:
        db.close()


def rufe(pfad: Path, name: str, argumente: dict) -> tuple[str, bool] | None:
    """Runs a tool. -> (text, is_error), None for a name that is no tool."""
    argumente = argumente if isinstance(argumente, dict) else {}
    if name == "describe_database":
        return beschreibe(pfad), False
    if name == "run_sql":
        abfrage = argumente.get("query") or argumente.get("sql")
        try:
            return sql.tabelle(sql.frage(pfad, abfrage)), False
        except sql.Abgelehnt as fehler:
            return str(fehler), True
    if name == "customer_overview":
        return kunde(pfad, str(argumente.get("customer") or argumente.get("kunde") or ""))
    return None
