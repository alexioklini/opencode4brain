"""The rules the data must keep, as one check: for the base data and after any number of live changes."""
from __future__ import annotations

import sqlite3
from pathlib import Path

from .pruefziffern import iban_gueltig, isin_gueltig


def pruefe(pfad: Path) -> list[str]:
    """What is wrong with the database; an empty list when all rules hold."""
    db = sqlite3.connect(f"file:{Path(pfad).as_posix()}?mode=ro", uri=True)
    fehler: list[str] = []
    try:
        eins = lambda sql: db.execute(sql).fetchall()
        for zeile in eins("PRAGMA foreign_key_check")[:5]:
            fehler.append(f"foreign key: {zeile}")
        if eins("PRAGMA integrity_check") != [("ok",)]:
            fehler.append("integrity_check")
        for konto, saldo, soll in eins(
                "SELECT k.konto_id, k.saldo_cent, k.eroeffnungssaldo_cent + coalesce((SELECT sum(betrag_cent) FROM transaktionen t WHERE t.konto_id = k.konto_id), 0) "
                "FROM konten k")[:]:
            if saldo != soll:
                fehler.append(f"konto {konto}: saldo {saldo}, transactions say {soll}")
        for zeile in eins("SELECT t.transaktion_id FROM transaktionen t JOIN konten k ON k.konto_id = t.konto_id WHERE t.waehrung <> k.waehrung")[:5]:
            fehler.append(f"transaktion {zeile[0]}: currency differs from its account")
        # Trades: on a settlement account of a depot, with a security, units and the fitting sign.
        for zeile in eins("SELECT transaktion_id FROM transaktionen WHERE (art IN ('Wertpapierkauf','Wertpapierverkauf')) <> (isin IS NOT NULL AND stueck IS NOT NULL)")[:5]:
            fehler.append(f"transaktion {zeile[0]}: isin/stueck do not fit its kind")
        for zeile in eins("SELECT transaktion_id FROM transaktionen WHERE isin IS NOT NULL AND (stueck <= 0 OR (art = 'Wertpapierkauf') <> (betrag_cent < 0) "
                          "OR abs(betrag_cent) % stueck <> 0 OR konto_id NOT IN (SELECT verrechnungskonto_id FROM depots))")[:5]:
            fehler.append(f"transaktion {zeile[0]}: not a clean trade")
        gehandelt = dict(((d, i), n) for d, i, n in eins(
            "SELECT d.depot_id, t.isin, sum(CASE WHEN t.art = 'Wertpapierkauf' THEN t.stueck ELSE -t.stueck END) FROM transaktionen t "
            "JOIN depots d ON d.verrechnungskonto_id = t.konto_id WHERE t.isin IS NOT NULL GROUP BY 1, 2"))
        bestand = dict(((d, i), n) for d, i, n in eins("SELECT depot_id, isin, stueck FROM depotpositionen"))
        for schluessel in sorted(set(gehandelt) | set(bestand)):
            if gehandelt.get(schluessel, 0) != bestand.get(schluessel, 0):
                fehler.append(f"position {schluessel}: {bestand.get(schluessel, 0)} held, trades say {gehandelt.get(schluessel, 0)}")
        for zeile in eins("SELECT w.isin FROM wertpapiere w WHERE w.letzter_kurs_cent <> (SELECT kurs_cent FROM kurse k WHERE k.isin = w.isin ORDER BY datum DESC LIMIT 1) "
                          "OR w.kurs_datum <> (SELECT max(datum) FROM kurse k WHERE k.isin = w.isin)")[:5]:
            fehler.append(f"wertpapier {zeile[0]}: latest price is not the newest of kurse")
        for (text,) in eins("SELECT iban FROM konten"):
            if not iban_gueltig(text) or text[4:9] != "00000":
                fehler.append(f"iban {text}")
        for (text,) in eins("SELECT isin FROM wertpapiere"):
            if not isin_gueltig(text) or not text.startswith("QZ"):
                fehler.append(f"isin {text}")
        for zeile in eins("SELECT kundennummer FROM kunden WHERE email NOT LIKE '%@example.com' AND email NOT LIKE '%.example'")[:5]:
            fehler.append(f"kunde {zeile[0]}: e-mail outside example domains")
        for zeile in eins("SELECT kundennummer FROM kunden WHERE telefon NOT LIKE '+43 000 %' AND telefon NOT LIKE '+49 000 %'")[:5]:
            fehler.append(f"kunde {zeile[0]}: phone number could be a real one")
        for zeile in eins("SELECT konto_id FROM konten WHERE status = 'geschlossen' AND saldo_cent <> 0")[:5]:
            fehler.append(f"konto {zeile[0]}: closed with a balance")
    finally:
        db.close()
    return fehler
