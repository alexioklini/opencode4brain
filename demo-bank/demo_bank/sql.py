"""Reading the database for a model: one SELECT, nothing else, bounded in rows, size and time.

Three independent locks, each enough on its own:

1. the file is opened read-only (`mode=ro`) and the connection is set to `query_only`;
2. an SQLite authorizer lets only reading through – no INSERT/UPDATE/DELETE, no DDL, no ATTACH,
   no PRAGMA that changes anything, no function that touches files;
3. `execute` takes one statement, and that must start with SELECT, WITH or VALUES.

A progress handler ends a statement that runs too long (an endless recursive CTE, a huge join);
values and memory are capped; a result is cut after `zeilen_max` rows and says so.
"""
from __future__ import annotations

import re
import sqlite3
import time
from pathlib import Path

ZEILEN_MAX = 200
ZEIT_MAX = 4.0           # seconds for one statement
ABFRAGE_MAX = 8000       # characters of SQL
ZELLE_MAX = 300          # characters of one value
AUSGABE_MAX = 24000      # characters of one answer
WERT_MAX = 1_000_000     # bytes of one value inside SQLite (zeroblob, printf, group_concat …)
SPEICHER_MAX = 96 << 20

_PRAGMAS = {"table_info", "table_xinfo", "table_list", "index_list", "index_info", "index_xinfo", "foreign_key_list"}
_FUNKTIONEN_NEIN = {"load_extension", "readfile", "writefile", "edit", "fts3_tokenizer", "sqlite_compileoption_get",
                    "sqlite_compileoption_used", "zeroblob", "randomblob"}
_ANFANG = re.compile(r"^\s*(?:--[^\n]*\n\s*|/\*.*?\*/\s*)*(select|with|values)\b", re.I | re.S)


class Abgelehnt(Exception):
    """The statement is not run; the text tells the model how to put it right."""


def _erlaubt(aktion, arg1, arg2, db_name, quelle):
    if aktion in (sqlite3.SQLITE_SELECT, sqlite3.SQLITE_READ, sqlite3.SQLITE_RECURSIVE):
        return sqlite3.SQLITE_OK
    if aktion == sqlite3.SQLITE_FUNCTION:
        return sqlite3.SQLITE_DENY if str(arg2).lower() in _FUNKTIONEN_NEIN else sqlite3.SQLITE_OK
    if aktion == sqlite3.SQLITE_PRAGMA and str(arg1).lower() in _PRAGMAS and arg2 is not None:
        return sqlite3.SQLITE_OK      # pragma_table_info('kunden') and the like, inside a SELECT
    return sqlite3.SQLITE_DENY


def oeffne(pfad: Path) -> sqlite3.Connection:
    """A connection that can only read."""
    db = sqlite3.connect(f"file:{Path(pfad).as_posix()}?mode=ro", uri=True, timeout=5, check_same_thread=False)
    db.execute("PRAGMA query_only=ON")
    db.execute(f"PRAGMA hard_heap_limit={SPEICHER_MAX}")
    db.setlimit(sqlite3.SQLITE_LIMIT_LENGTH, WERT_MAX)
    db.setlimit(sqlite3.SQLITE_LIMIT_SQL_LENGTH, ABFRAGE_MAX * 4 + 200)
    db.setlimit(sqlite3.SQLITE_LIMIT_ATTACHED, 0)
    db.set_authorizer(_erlaubt)
    return db


def _zelle(wert) -> str:
    if wert is None:
        return "NULL"
    if isinstance(wert, float):
        return f"{wert:.4f}".rstrip("0").rstrip(".") if abs(wert) < 1e15 else repr(wert)
    if isinstance(wert, bytes):
        return f"<{len(wert)} bytes>"
    text = str(wert).replace("\r", " ").replace("\n", " ").replace("|", "/")
    return text if len(text) <= ZELLE_MAX else text[:ZELLE_MAX] + "…"


def _hinweis(meldung: str, db: sqlite3.Connection) -> str:
    """What helps the model to mend its statement."""
    klein = meldung.lower()
    if "not authorized" in klein or "prohibited" in klein or "readonly" in klein or "read-only" in klein:
        return "This database is read-only: one SELECT statement, nothing that writes or changes settings."
    if "interrupted" in klein:
        return (f"The statement ran longer than {ZEIT_MAX:g} seconds and was stopped. Narrow it: filter with WHERE, "
                "join on the key columns, end a recursive query with a condition.")
    try:
        if "no such table" in klein:
            namen = [r[0] for r in db.execute("SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name")]
            return "Tables: " + ", ".join(namen) + "."
        treffer = re.search(r"no such column: (?:(\w+)\.)?(\w+)", meldung)
        if treffer:
            spalte, zeilen = treffer.group(2).lower(), []
            for (tabelle,) in db.execute("SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name").fetchall():
                spalten = [r[1] for r in db.execute(f"SELECT * FROM pragma_table_info('{tabelle}')")]
                if any(spalte in s.lower() or s.lower() in spalte for s in spalten) or treffer.group(1) == tabelle:
                    zeilen.append(f"{tabelle}({', '.join(spalten)})")
            return "Columns: " + "; ".join(zeilen[:5]) + "." if zeilen else "Call describe_database for the columns."
    except sqlite3.Error:
        pass
    return "Call describe_database for tables and columns. Dialect: SQLite."


def frage(pfad: Path, abfrage: str, *, zeilen_max: int = ZEILEN_MAX, zeit_max: float = ZEIT_MAX) -> dict:
    """Runs one SELECT. -> {"spalten", "zeilen", "gekuerzt", "gesamt"}; raises Abgelehnt with a
    text for the model. `gesamt` is the number of rows of the whole result, None when counting
    them took too long."""
    if not isinstance(abfrage, str) or not abfrage.strip():
        raise Abgelehnt("No SQL given. Pass one SELECT statement in `query`.")
    abfrage = abfrage.strip().rstrip(";").strip()
    if len(abfrage) > ABFRAGE_MAX:
        raise Abgelehnt(f"The statement is longer than {ABFRAGE_MAX} characters. Shorten it.")
    if not _ANFANG.match(abfrage):
        raise Abgelehnt("Only one SELECT statement is allowed (it may start with WITH). This database is read-only.")
    db = oeffne(pfad)
    ende = time.monotonic() + zeit_max
    db.set_progress_handler(lambda: 1 if time.monotonic() > ende else 0, 2000)
    try:
        try:
            cur = db.execute(abfrage)
            spalten = [d[0] for d in cur.description or []]
            zeilen = cur.fetchmany(zeilen_max + 1)
        except sqlite3.ProgrammingError as fehler:     # more than one statement
            text = str(fehler)
            if "one statement" in text:
                raise Abgelehnt("Only one statement at a time: send a single SELECT, without a second statement after a semicolon.") from None
            raise Abgelehnt(f"SQL error: {text}. {_hinweis(text, db)}") from None
        except (sqlite3.Error, sqlite3.Warning) as fehler:
            text = str(fehler)
            raise Abgelehnt(f"SQL error: {text}. {_hinweis(text, db)}") from None
        gekuerzt = len(zeilen) > zeilen_max
        gesamt = len(zeilen)
        if gekuerzt:
            zeilen = zeilen[:zeilen_max]
            ende = time.monotonic() + min(zeit_max, 2.0)
            try:
                gesamt = db.execute(f"SELECT count(*) FROM (\n{abfrage}\n)").fetchone()[0]
            except (sqlite3.Error, sqlite3.Warning):
                gesamt = None
        return {"spalten": spalten, "zeilen": zeilen, "gekuerzt": gekuerzt, "gesamt": gesamt}
    finally:
        db.close()


def tabelle(ergebnis: dict) -> str:
    """The result as compact text: a header line, one line per row, a closing line."""
    zeilen = [" | ".join(ergebnis["spalten"])]
    laenge, gezeigt = len(zeilen[0]), 0
    for zeile in ergebnis["zeilen"]:
        text = " | ".join(_zelle(w) for w in zeile)
        if laenge + len(text) > AUSGABE_MAX:
            break
        zeilen.append(text)
        laenge += len(text) + 1
        gezeigt += 1
    if ergebnis["gekuerzt"] or gezeigt < len(ergebnis["zeilen"]):
        gesamt = ergebnis["gesamt"]
        von = f"of {gesamt}" if gesamt is not None else f"of more than {len(ergebnis['zeilen'])}"
        zeilen.append(f"({gezeigt} {von} rows shown – result truncated. Aggregate with GROUP BY / count(*), filter with WHERE, or page with LIMIT … OFFSET.)")
    else:
        zeilen.append(f"({gezeigt} row{'' if gezeigt == 1 else 's'})")
    return "\n".join(zeilen)
