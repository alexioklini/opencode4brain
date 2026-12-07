"""The events of the connector (MCP extension io.modelcontextprotocol/events, SEP-3415).

The bank writes down what happens as rows of the table `ereignisse` (art, daten). An event type
is a view on those rows: which kind of row it is about, which filters a subscriber may set, and
what the subscriber gets. Titles and descriptions are German: Brain-Agent shows them as they are.
"""
from __future__ import annotations

import json

BUCHUNGSARTEN = ["Überweisung", "Lastschrift", "Kartenzahlung", "Wertpapierkauf", "Wertpapierverkauf", "Zinsen", "Gebühr"]
KONTOARTEN = ["Giro", "Spar", "Depotverrechnung", "Kredit"]
GROSS_AB_EUR = 10000
SPRUNG_AB_PROZENT = 5


def _objekt(**felder) -> dict:
    return {"type": "object", "properties": felder, "additionalProperties": False}


_BUCHUNG = _objekt(transaktion_id={"type": "integer"}, konto_id={"type": "integer"}, kundennummer={"type": "integer"},
                   buchungsdatum={"type": "string"}, betrag_eur={"type": "number"}, waehrung={"type": "string"},
                   art={"type": "string"}, gegenpartei={"type": "string"})

# name -> (kind of row, list entry). The order is the order on the page.
ARTEN = [
    ("buchung", {
        "name": "buchung.neu", "title": "Neue Buchung",
        "description": "Auf einem Konto wird etwas gebucht.",
        "inputSchema": _objekt(art={"type": "string", "title": "Art der Buchung", "enum": BUCHUNGSARTEN}),
        "payloadSchema": _BUCHUNG}),
    ("buchung", {
        "name": "buchung.gross", "title": "Große Buchung",
        "description": f"Eine Buchung ab {GROSS_AB_EUR:,} Euro oder ab dem gewählten Betrag.".replace(",", "."),
        "inputSchema": _objekt(ab_betrag_eur={"type": "number", "title": "Ab Betrag in Euro", "minimum": 0, "default": GROSS_AB_EUR}),
        "payloadSchema": _BUCHUNG}),
    ("ueberziehung", {
        "name": "konto.ueberzogen", "title": "Konto überzogen",
        "description": "Ein Girokonto rutscht ins Minus.",
        "inputSchema": _objekt(nur_ueber_rahmen={"type": "boolean", "title": "Nur über dem Überziehungsrahmen"}),
        "payloadSchema": _objekt(konto_id={"type": "integer"}, kundennummer={"type": "integer"}, saldo_eur={"type": "number"},
                                 dispo_limit_eur={"type": "number"}, ueber_rahmen={"type": "boolean"}, transaktion_id={"type": "integer"})}),
    ("kunde_geaendert", {
        "name": "kunde.geaendert", "title": "Kundendaten geändert",
        "description": "Adresse, Telefon oder Betreuer eines Kunden ändern sich.",
        "inputSchema": _objekt(),
        "payloadSchema": _objekt(kundennummer={"type": "integer"}, felder={"type": "array", "items": {"type": "string"}})}),
    ("kunde_neu", {
        "name": "kunde.neu", "title": "Neuer Kunde",
        "description": "Ein neuer Kunde wird angelegt.",
        "inputSchema": _objekt(),
        "payloadSchema": _objekt(kundennummer={"type": "integer"}, kundenbetreuer={"type": "string"}, konto_id={"type": "integer"})}),
    ("konto_neu", {
        "name": "konto.neu", "title": "Neues Konto",
        "description": "Für einen Kunden wird ein Konto eröffnet.",
        "inputSchema": _objekt(art={"type": "string", "title": "Art des Kontos", "enum": KONTOARTEN}),
        "payloadSchema": _objekt(konto_id={"type": "integer"}, kundennummer={"type": "integer"}, art={"type": "string"})}),
    ("kurs", {
        "name": "kurs.sprung", "title": "Kurs stark verändert",
        "description": f"Der Kurs eines Wertpapiers ändert sich um mindestens {SPRUNG_AB_PROZENT} Prozent oder um den gewählten Wert.",
        "inputSchema": _objekt(ab_prozent={"type": "number", "title": "Ab Änderung in Prozent", "minimum": 0, "default": SPRUNG_AB_PROZENT}),
        "payloadSchema": _objekt(isin={"type": "string"}, name={"type": "string"}, kurs_alt_eur={"type": "number"},
                                 kurs_neu_eur={"type": "number"}, aenderung_prozent={"type": "number"})}),
]
ZEILENART = {eintrag["name"]: art for art, eintrag in ARTEN}
LISTE = [{**eintrag, "delivery": ["push", "poll"]} for _, eintrag in ARTEN]


def _zahl(wert, sonst: float) -> float:
    try:
        return float(wert)
    except (TypeError, ValueError):
        return sonst


def pruefe_filter(name: str, filter_: dict | None) -> str | None:
    """None when the filters fit the event type, else what is wrong."""
    schema = next(e["inputSchema"] for _, e in ARTEN if e["name"] == name)["properties"]
    for feld, wert in (filter_ or {}).items():
        if feld not in schema:
            return f"unknown argument {feld!r}"
        soll = schema[feld]
        if "enum" in soll and wert not in soll["enum"]:
            return f"{feld} must be one of {', '.join(soll['enum'])}"
        if soll["type"] == "number" and (isinstance(wert, bool) or not isinstance(wert, (int, float)) or wert < 0):
            return f"{feld} must be a number, 0 or more"
        if soll["type"] == "boolean" and not isinstance(wert, bool):
            return f"{feld} must be true or false"
    return None


def passt(name: str, filter_: dict | None, art: str, daten: dict) -> bool:
    """Whether a row of the table is an event of this type for a subscriber with these filters."""
    if ZEILENART.get(name) != art:
        return False
    f = filter_ or {}
    if name == "buchung.neu":
        return not f.get("art") or f["art"] == daten.get("art")
    if name == "buchung.gross":
        return abs(daten.get("betrag_eur", 0)) >= _zahl(f.get("ab_betrag_eur"), GROSS_AB_EUR)
    if name == "konto.ueberzogen":
        return not f.get("nur_ueber_rahmen") or bool(daten.get("ueber_rahmen"))
    if name == "konto.neu":
        return not f.get("art") or f["art"] == daten.get("art")
    if name == "kurs.sprung":
        return abs(daten.get("aenderung_prozent", 0)) >= _zahl(f.get("ab_prozent"), SPRUNG_AB_PROZENT)
    return True


def nachricht(name: str, zeile: tuple) -> dict:
    """The parameters of notifications/events/event for a row (ereignis_id, zeitpunkt, art, daten)."""
    nummer, zeitpunkt, _, daten = zeile
    return {"eventId": f"{name}-{nummer}", "name": name, "timestamp": zeitpunkt,
            "data": json.loads(daten) if isinstance(daten, str) else daten, "cursor": str(nummer)}
