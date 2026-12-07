"""The base data of the demo bank: built from a fixed seed, the same every time.

Everything is invented. People are random pairs of common first and last names (pairs that
name a public figure are left out), e-mail addresses end in example.com / .example, phone
numbers carry the area code 000 (which no network has), IBANs have correct check digits and the
bank code 00000 / 00000000 (no bank), ISINs have a correct check digit and the country code QZ
(reserved for private use, so no real security can carry it).

Money is kept as whole cents (columns `…_cent`). The rules the tests hold the data to:

- konten.saldo_cent = eroeffnungssaldo_cent + sum of the account's transaktionen.betrag_cent
- a purchase or sale of a security is one transaction on the depot's settlement account with
  betrag_cent = -/+ stueck × price, and depotpositionen.stueck = purchases − sales
- wertpapiere.letzter_kurs_cent = the newest row of kurse
"""
from __future__ import annotations

import math
import os
import random
import sqlite3
from datetime import date, timedelta
from pathlib import Path

from .pruefziffern import iban, isin

STICHTAG = date(2026, 11, 30)   # the data ends here; nothing depends on today's date
MONATE = 24
SEED = 20261130
DATEN_VERSION = "1"

SCHEMA = """
CREATE TABLE meta (
    schluessel TEXT PRIMARY KEY,
    wert       TEXT NOT NULL
);
CREATE TABLE kunden (
    kundennummer   INTEGER PRIMARY KEY,
    anrede         TEXT NOT NULL,
    vorname        TEXT NOT NULL,
    nachname       TEXT NOT NULL,
    geburtsdatum   TEXT NOT NULL,
    strasse        TEXT NOT NULL,
    plz            TEXT NOT NULL,
    ort            TEXT NOT NULL,
    land           TEXT NOT NULL,
    email          TEXT NOT NULL,
    telefon        TEXT NOT NULL,
    kundenbetreuer TEXT NOT NULL,
    risikoklasse   INTEGER NOT NULL CHECK (risikoklasse BETWEEN 1 AND 5),
    kunde_seit     TEXT NOT NULL,
    geaendert_am   TEXT
);
CREATE TABLE konten (
    konto_id              INTEGER PRIMARY KEY,
    kundennummer          INTEGER NOT NULL REFERENCES kunden(kundennummer),
    iban                  TEXT NOT NULL UNIQUE,
    art                   TEXT NOT NULL CHECK (art IN ('Giro','Spar','Depotverrechnung','Kredit')),
    waehrung              TEXT NOT NULL,
    eroeffnungssaldo_cent INTEGER NOT NULL,
    saldo_cent            INTEGER NOT NULL,
    dispo_limit_cent      INTEGER NOT NULL DEFAULT 0,
    eroeffnet_am          TEXT NOT NULL,
    status                TEXT NOT NULL CHECK (status IN ('aktiv','ruhend','geschlossen'))
);
CREATE TABLE wertpapiere (
    isin              TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    art               TEXT NOT NULL CHECK (art IN ('Aktie','Anleihe','Fonds','ETF')),
    waehrung          TEXT NOT NULL,
    branche           TEXT NOT NULL,
    letzter_kurs_cent INTEGER NOT NULL,
    kurs_datum        TEXT NOT NULL
);
CREATE TABLE kurse (
    isin      TEXT NOT NULL REFERENCES wertpapiere(isin),
    datum     TEXT NOT NULL,
    kurs_cent INTEGER NOT NULL,
    PRIMARY KEY (isin, datum)
) WITHOUT ROWID;
CREATE TABLE depots (
    depot_id             INTEGER PRIMARY KEY,
    kundennummer         INTEGER NOT NULL REFERENCES kunden(kundennummer),
    depotnummer          TEXT NOT NULL UNIQUE,
    verrechnungskonto_id INTEGER NOT NULL REFERENCES konten(konto_id),
    eroeffnet_am         TEXT NOT NULL
);
CREATE TABLE depotpositionen (
    depot_id           INTEGER NOT NULL REFERENCES depots(depot_id),
    isin               TEXT NOT NULL REFERENCES wertpapiere(isin),
    stueck             INTEGER NOT NULL CHECK (stueck > 0),
    einstandskurs_cent INTEGER NOT NULL,
    PRIMARY KEY (depot_id, isin)
) WITHOUT ROWID;
CREATE TABLE transaktionen (
    transaktion_id   INTEGER PRIMARY KEY,
    konto_id         INTEGER NOT NULL REFERENCES konten(konto_id),
    buchungsdatum    TEXT NOT NULL,
    betrag_cent      INTEGER NOT NULL,
    waehrung         TEXT NOT NULL,
    art              TEXT NOT NULL CHECK (art IN ('Überweisung','Lastschrift','Kartenzahlung','Wertpapierkauf','Wertpapierverkauf','Zinsen','Gebühr')),
    gegenpartei      TEXT NOT NULL,
    verwendungszweck TEXT NOT NULL,
    isin             TEXT REFERENCES wertpapiere(isin),
    stueck           INTEGER
);
CREATE TABLE ereignisse (
    ereignis_id INTEGER PRIMARY KEY AUTOINCREMENT,
    zeitpunkt   TEXT NOT NULL,
    art         TEXT NOT NULL,
    daten       TEXT NOT NULL
);
CREATE INDEX kunden_nachname ON kunden(nachname);
CREATE INDEX konten_kunde ON konten(kundennummer);
CREATE INDEX depots_kunde ON depots(kundennummer);
CREATE INDEX transaktionen_konto ON transaktionen(konto_id, buchungsdatum);
CREATE INDEX transaktionen_datum ON transaktionen(buchungsdatum);
CREATE INDEX transaktionen_isin ON transaktionen(isin) WHERE isin IS NOT NULL;
CREATE VIEW depotbestand AS
SELECT d.depot_id, d.kundennummer, p.isin, w.name, w.art, p.stueck, p.einstandskurs_cent, w.letzter_kurs_cent,
       p.stueck * w.letzter_kurs_cent AS kurswert_cent,
       ROUND(100.0 * p.stueck * w.letzter_kurs_cent
             / SUM(p.stueck * w.letzter_kurs_cent) OVER (PARTITION BY d.depot_id), 1) AS anteil_prozent
FROM depotpositionen p JOIN depots d ON d.depot_id = p.depot_id JOIN wertpapiere w ON w.isin = p.isin;
"""

TABELLEN = ["meta", "kunden", "konten", "wertpapiere", "kurse", "depots", "depotpositionen", "transaktionen", "ereignisse"]

VORNAMEN_M = ["Lukas", "Tobias", "Florian", "Matthias", "Stefan", "Markus", "Andreas", "Johannes", "Bernhard", "Gerald",
              "Jakob", "Simon", "Fabian", "Daniel", "Martin", "Clemens", "Georg", "Rainer", "Walter", "Erwin",
              "Reinhard", "Manfred", "Norbert", "Kurt", "Helmut", "Dominik", "Philipp", "Patrick", "Gregor", "Konrad",
              "Leopold", "Ferdinand", "Emil", "Valentin", "Moritz", "Raphael", "Oskar", "Benedikt", "Lorenz", "Hannes"]
VORNAMEN_W = ["Katharina", "Julia", "Theresa", "Magdalena", "Johanna", "Sabine", "Monika", "Barbara", "Elisabeth", "Verena",
              "Christina", "Daniela", "Martina", "Birgit", "Petra", "Renate", "Ingrid", "Gertrude", "Hildegard", "Waltraud",
              "Lena", "Sophie", "Hannah", "Valentina", "Marlene", "Paula", "Emilia", "Nora", "Klara", "Miriam",
              "Cornelia", "Silvia", "Doris", "Karin", "Ursula", "Helga", "Bettina", "Nadine", "Carina", "Eva"]
NACHNAMEN = ["Aigner", "Auer", "Bachler", "Baumgartl", "Binder", "Brandstetter", "Brunnhuber", "Danninger", "Ebner", "Eder",
             "Egger", "Eichberger", "Fellner", "Fink", "Forstner", "Fuchsberger", "Gasser", "Gruber", "Haberl", "Hackl",
             "Haslinger", "Hinterleitner", "Hofstetter", "Holzer", "Huemer", "Jungwirth", "Kainz", "Kaltenegger", "Kirchmair", "Kogler",
             "Kreuzer", "Lackner", "Lechner", "Leitgeb", "Lindner", "Mayrhofer", "Moosbrugger", "Neubauer", "Oberhauser", "Ortner",
             "Pichler", "Plank", "Pointner", "Prammer", "Rainer", "Ramsauer", "Reisinger", "Riedl", "Rohrmoser", "Sattler",
             "Schachinger", "Scheiber", "Schober", "Schwaiger", "Seidl", "Sommerauer", "Stadler", "Steindl", "Stockinger", "Strasser",
             "Thalhammer", "Unterberger", "Wallner", "Weichselbaumer", "Wieser", "Wimmer", "Windhager", "Zauner", "Zehetner", "Zöchling",
             "Achleitner", "Bichler", "Dorfer", "Grabner", "Hirschmann", "Kerschbaumer", "Lettner", "Mitterer", "Pfeiffer", "Sonnleitner"]
# Pairs of the lists above that name someone widely known are not used.
NICHT_VERWENDEN = {("Christian", "Lindner"), ("Patrick", "Lindner"), ("Werner", "Kogler"), ("Barbara", "Prammer"), ("Peter", "Rainer"),
                   ("Paula", "Wimmer"), ("Martin", "Pichler"), ("Stefan", "Eder"), ("Simon", "Eder"), ("Ursula", "Strasser")}
STRASSEN = ["Lindengasse", "Hauptstraße", "Bahnhofstraße", "Kirchengasse", "Schulstraße", "Feldweg", "Wiesenweg", "Mühlgasse",
            "Birkenweg", "Am Anger", "Bergstraße", "Gartenstraße", "Sonnenhang", "Brunnengasse", "Rosenweg", "Dorfstraße",
            "Ahornweg", "Marktplatz", "Waldrandsiedlung", "Uferstraße", "Kastanienallee", "Obere Zeile", "Ringstraße", "Teichweg"]
ORTE_AT = [("1030", "Wien"), ("1070", "Wien"), ("1120", "Wien"), ("1190", "Wien"), ("1220", "Wien"), ("2340", "Mödling"),
           ("2700", "Wiener Neustadt"), ("3100", "St. Pölten"), ("3500", "Krems an der Donau"), ("4020", "Linz"), ("4040", "Linz"),
           ("4600", "Wels"), ("4400", "Steyr"), ("5020", "Salzburg"), ("5400", "Hallein"), ("6020", "Innsbruck"), ("6330", "Kufstein"),
           ("6850", "Dornbirn"), ("6900", "Bregenz"), ("7000", "Eisenstadt"), ("8010", "Graz"), ("8020", "Graz"), ("8600", "Bruck an der Mur"),
           ("8700", "Leoben"), ("9020", "Klagenfurt"), ("9500", "Villach"), ("4810", "Gmunden"), ("3300", "Amstetten")]
ORTE_DE = [("80331", "München"), ("83022", "Rosenheim"), ("94032", "Passau"), ("93047", "Regensburg"), ("88131", "Lindau"),
           ("87435", "Kempten"), ("90402", "Nürnberg"), ("70173", "Stuttgart"), ("83395", "Freilassing")]
BETREUER = ["Agnes Thalmayr", "Bruno Kienesberger", "Carola Winterauer", "Dietmar Fürlinger", "Edith Rosenlechner",
            "Ferdinand Aschauer", "Gudrun Mittendorfer", "Heribert Schönauer"]
ARBEITGEBER = ["Tauernbau AG", "Inntal Maschinen GmbH", "Alpenstrom AG", "Donaukraft Logistik GmbH", "Murwerk Stahl AG",
               "Salzachtal Pharma GmbH", "Kärntner Holzwerk Rauter GmbH", "Landesklinikum Sonnberg", "Marktgemeinde Lindenau",
               "Softwarehaus Nordlicht GmbH", "Bäckerei Sonnleitner KG", "Autohaus Kirchberger GmbH", "Hotel Seeblick Betriebs GmbH",
               "Volksschule Brunnental", "Spedition Rohrmoser GmbH", "Weingut Zöchling KG", "Elektro Haslinger GmbH"]
HAENDLER = ["Frischeck Supermarkt", "Kaufhaus Lindenhof", "Tankstelle Rasthof Süd", "Drogerie Blütenweiß", "Buchhandlung Leseratte",
            "Gasthaus Zum Goldenen Hirschen", "Apotheke Zur Linde", "Baumarkt Werkmeister", "Sporthaus Gipfelsturm", "Café Marille",
            "Modehaus Fadenlauf", "Elektromarkt Funkenflug", "Pizzeria Da Renzo", "Blumen Immergrün", "Kino Lichtspiel"]
VERSORGER = [("Energie Alpenland GmbH", "Strom und Gas"), ("Austrotel Mobilfunk GmbH", "Mobilfunk Rechnung"),
             ("Alpina Schutz Versicherung AG", "Haushaltsversicherung"), ("Stadtwerke Lindenau", "Wasser und Kanal"),
             ("Fitnessclub Kraftwerk", "Mitgliedsbeitrag")]
VERMIETER = ["Wohnbau Donautal GmbH", "Hausverwaltung Kaltenegger", "Immobilien Sonnenhang GmbH", "Genossenschaft Heimstatt"]

AKTIEN = [("Alpenstrom AG", "Energie"), ("Donaukraft AG", "Energie"), ("Tauernbau AG", "Bau"), ("Inntal Maschinen AG", "Industrie"),
          ("Murwerk Stahl AG", "Industrie"), ("Salzachtal Pharma AG", "Gesundheit"), ("Nordlicht Software AG", "Technologie"),
          ("Gipfelsturm Sport AG", "Konsum"), ("Frischeck Handels AG", "Handel"), ("Austrotel AG", "Telekommunikation"),
          ("Alpina Schutz Versicherung AG", "Finanzen"), ("Bergland Bank AG", "Finanzen"), ("Seeblick Hotels AG", "Tourismus"),
          ("Rohrmoser Logistik AG", "Transport"), ("Kirchberger Mobility AG", "Automobil"), ("Lindenhof Immobilien AG", "Immobilien"),
          ("Sonnberg Kliniken AG", "Gesundheit"), ("Funkenflug Elektronik AG", "Technologie"), ("Werkmeister Baustoffe AG", "Bau"),
          ("Marille Genuss AG", "Konsum"), ("Rauter Holz AG", "Industrie"), ("Zöchling Wein & Sekt AG", "Konsum"),
          ("Heimstatt Wohnen AG", "Immobilien"), ("Blütenweiß Drogerie AG", "Handel"), ("Kraftwerk Fitness AG", "Konsum"),
          ("Windpark Hochalm AG", "Energie"), ("Halbleiter Villach AG", "Technologie"), ("Papierfabrik Traunsee AG", "Industrie"),
          ("Medizintechnik Arlberg AG", "Gesundheit"), ("Glasfaser Pannonia AG", "Telekommunikation"), ("Wasserkraft Enns AG", "Energie"),
          ("Seilbahnen Dachsteinblick AG", "Tourismus"), ("Datenhaus Linz AG", "Technologie"), ("Agrar Marchfeld AG", "Agrar")]
ANLEIHEN = [("Alpenstrom AG 3,25 % 2029", "Energie"), ("Tauernbau AG 4,10 % 2030", "Bau"), ("Bergland Bank AG 2,75 % 2028", "Finanzen"),
            ("Austrotel AG 3,60 % 2031", "Telekommunikation"), ("Land Alpenmark 2,10 % 2033", "Öffentliche Hand"),
            ("Stadt Lindenau 1,90 % 2030", "Öffentliche Hand"), ("Donaukraft AG 3,90 % 2032", "Energie"),
            ("Lindenhof Immobilien AG 4,75 % 2029", "Immobilien"), ("Murwerk Stahl AG 5,20 % 2028", "Industrie"),
            ("Bergland Bank AG Pfandbrief 2,40 % 2034", "Finanzen"), ("Land Alpenmark 3,00 % 2040", "Öffentliche Hand"),
            ("Heimstatt Wohnen AG 3,45 % 2031", "Immobilien"), ("Windpark Hochalm AG Grüne Anleihe 4,00 % 2032", "Energie"),
            ("Rohrmoser Logistik AG 4,60 % 2029", "Transport")]
FONDS = [("Bergland Ausgewogen", "Mischfonds"), ("Bergland Ertrag Plus", "Mischfonds"), ("Bergland Aktien Europa", "Aktienfonds"),
         ("Bergland Aktien Welt", "Aktienfonds"), ("Bergland Anleihen Euro", "Rentenfonds"), ("Bergland Nachhaltig", "Mischfonds"),
         ("Donautal Dividende", "Aktienfonds"), ("Donautal Rent Kurz", "Rentenfonds"), ("Donautal Immobilien Österreich", "Immobilienfonds"),
         ("Kontor Vorsorge 2040", "Mischfonds"), ("Kontor Rohstoffe", "Rohstofffonds"), ("Kontor Technologie Global", "Aktienfonds"),
         ("Hochalm Klima Aktien", "Aktienfonds"), ("Hochalm Geldmarkt Euro", "Geldmarktfonds")]
ETFS = [("Kontor ETF Aktien Welt", "Aktien Welt"), ("Kontor ETF Aktien Europa", "Aktien Europa"), ("Kontor ETF Aktien Österreich", "Aktien Österreich"),
        ("Kontor ETF Aktien USA", "Aktien USA"), ("Kontor ETF Schwellenländer", "Aktien Schwellenländer"), ("Kontor ETF Staatsanleihen Euro", "Anleihen"),
        ("Kontor ETF Unternehmensanleihen Euro", "Anleihen"), ("Kontor ETF Technologie", "Technologie"), ("Kontor ETF Gesundheit", "Gesundheit"),
        ("Kontor ETF Dividende Europa", "Aktien Europa"), ("Kontor ETF Nachhaltig Welt", "Aktien Welt"), ("Kontor ETF Gold", "Rohstoffe"),
        ("Kontor ETF Immobilien Europa", "Immobilien"), ("Kontor ETF Small Caps Europa", "Aktien Europa"), ("Kontor ETF Energie", "Energie"),
        ("Kontor ETF Geldmarkt Euro", "Geldmarkt"), ("Kontor ETF Banken Europa", "Finanzen"), ("Kontor ETF Infrastruktur Welt", "Infrastruktur")]

# The stories of the demo (docs: README.md, "Geschichten in den Daten").
K_GROSSE_UEBERWEISUNGEN = 100017
K_KLUMPEN = 100042
K_KLUMPEN_WEITERE = {100059: 0.46, 100133: 0.38}
K_UEBERZOGEN = 100088
K_UEBERZOGEN_IM_RAHMEN = [100031, 100097, 100164, 100230]
K_GEHALT_ENDET = 100123
K_GESTUECKELT = 100156
K_RUHEND_HOCH = 100201
# The simulator leaves these customers' accounts and depots alone, so the stories stay true.
GESCHICHTEN = sorted({K_GROSSE_UEBERWEISUNGEN, K_KLUMPEN, *K_KLUMPEN_WEITERE, K_UEBERZOGEN, *K_UEBERZOGEN_IM_RAHMEN,
                      K_GEHALT_ENDET, K_GESTUECKELT, K_RUHEND_HOCH})


def bankarbeitstag(d: date) -> date:
    """Bookings fall on a weekday; nothing is booked after STICHTAG."""
    while d.weekday() >= 5:
        d += timedelta(days=1)
    while d > STICHTAG or d.weekday() >= 5:
        d -= timedelta(days=1)
    return d


def monate() -> list[tuple[int, int]]:
    """The MONATE months that end with STICHTAG's month, oldest first."""
    y, m, out = STICHTAG.year, STICHTAG.month, []
    for _ in range(MONATE):
        out.append((y, m))
        y, m = (y, m - 1) if m > 1 else (y - 1, 12)
    return out[::-1]


def monatsende(y: int, m: int) -> date:
    return (date(y + (m == 12), m % 12 + 1, 1)) - timedelta(days=1)


def tag(y: int, m: int, d: int) -> date:
    return date(y, m, min(d, monatsende(y, m).day))


def ascii_name(text: str) -> str:
    for a, b in (("ä", "ae"), ("ö", "oe"), ("ü", "ue"), ("ß", "ss"), ("Ä", "Ae"), ("Ö", "Oe"), ("Ü", "Ue")):
        text = text.replace(a, b)
    return text.lower()


class Bau:
    """Builds the rows; nothing here reads the clock or depends on the order of a set."""

    def __init__(self, seed: int = SEED):
        self.rng = random.Random(seed)
        self.seed = seed
        self.monate = monate()
        self.start = date(*self.monate[0], 1)
        self.kunden: list[dict] = []
        self.konten: list[dict] = []
        self.wertpapiere: list[dict] = []
        self.kurse: dict[str, list[tuple[date, int]]] = {}
        self.depots: list[dict] = []
        self.positionen: list[dict] = []
        self.buchungen: list[dict] = []
        self.ibans: set[str] = set()
        self.profil: dict[int, dict] = {}

    # ---- securities ---------------------------------------------------------------------------

    def baue_wertpapiere(self) -> None:
        rng = self.rng
        enden = [monatsende(*self.monate[0]) - timedelta(days=monatsende(*self.monate[0]).day)] + [monatsende(y, m) for y, m in self.monate]
        nummer = 0
        for art, liste, kurs, drift, schwankung in (("Aktie", AKTIEN, (900, 26000), 0.006, 0.065), ("Anleihe", ANLEIHEN, (9100, 10700), 0.001, 0.008),
                                                    ("Fonds", FONDS, (6000, 24000), 0.004, 0.025), ("ETF", ETFS, (2500, 14000), 0.005, 0.035)):
            for name, branche in liste:
                nummer += 1
                kennung = isin("QZ", f"000DB{nummer:04d}")
                preis = float(rng.randint(*kurs))
                eigen = drift + rng.uniform(-0.006, 0.008)
                reihe = []
                for ende in enden:
                    reihe.append((ende, max(50, int(round(preis)))))
                    preis *= math.exp(rng.gauss(eigen, schwankung))
                self.kurse[kennung] = reihe
                self.wertpapiere.append({"isin": kennung, "name": name, "art": art, "waehrung": "EUR", "branche": branche,
                                         "letzter_kurs_cent": reihe[-1][1], "kurs_datum": STICHTAG.isoformat()})

    def kurs_am(self, kennung: str, d: date) -> int:
        """The price on a day: between the two month ends around it."""
        reihe = self.kurse[kennung]
        for (a, pa), (b, pb) in zip(reihe, reihe[1:]):
            if a < d <= b:
                return int(round(pa + (pb - pa) * (d - a).days / (b - a).days))
        return reihe[-1][1]

    # ---- customers ----------------------------------------------------------------------------

    def baue_kunden(self, anzahl: int = 250) -> None:
        rng = self.rng
        mails: dict[str, int] = {}
        for i in range(anzahl):
            nummer = 100001 + i
            while True:
                frau = rng.random() < 0.5
                vor, nach = rng.choice(VORNAMEN_W if frau else VORNAMEN_M), rng.choice(NACHNAMEN)
                if (vor, nach) not in NICHT_VERWENDEN:
                    break
            alter = rng.randint(21, 88)
            if nummer in (K_GROSSE_UEBERWEISUNGEN, K_UEBERZOGEN, K_GEHALT_ENDET, K_GESTUECKELT):
                alter = rng.randint(31, 54)
            geboren = date(STICHTAG.year - alter, rng.randint(1, 12), rng.randint(1, 28))
            if nummer == K_RUHEND_HOCH:
                alter, geboren = 95, date(1931, 3, 14)
            deutsch = rng.random() < 0.13
            plz, ort = rng.choice(ORTE_DE if deutsch else ORTE_AT)
            strasse = f"{rng.choice(STRASSEN)} {rng.randint(1, 96)}" + (f"/{rng.randint(1, 24)}" if rng.random() < 0.35 else "")
            lokal = f"{ascii_name(vor)}.{ascii_name(nach)}"
            mails[lokal] = mails.get(lokal, 0) + 1
            if mails[lokal] > 1:
                lokal += str(mails[lokal])
            email = lokal + ("@example.com" if rng.random() < 0.8 else "@post.example")
            telefon = f"+{'49' if deutsch else '43'} 000 {rng.randint(100, 999)} {rng.randint(1000, 9999)}"
            erwachsen = date(geboren.year + 18, geboren.month, geboren.day)
            frueh = min(max(erwachsen, date(1992, 1, 1)), self.start - timedelta(days=400))
            seit = frueh + timedelta(days=rng.randint(0, max(1, (self.start - timedelta(days=200) - frueh).days)))
            if nummer == K_RUHEND_HOCH:
                seit = date(1992, 5, 4)
            self.kunden.append({"kundennummer": nummer, "anrede": "Frau" if frau else "Herr", "vorname": vor, "nachname": nach,
                                "geburtsdatum": geboren.isoformat(), "strasse": strasse, "plz": plz, "ort": ort,
                                "land": "DE" if deutsch else "AT", "email": email, "telefon": telefon,
                                "kundenbetreuer": rng.choice(BETREUER), "risikoklasse": rng.choices([1, 2, 3, 4, 5], [18, 30, 30, 16, 6])[0],
                                "kunde_seit": seit.isoformat(), "geaendert_am": None})
            self.profil[nummer] = {"alter": alter, "seit": seit, "land": "DE" if deutsch else "AT"}

    # ---- accounts -----------------------------------------------------------------------------

    def neue_iban(self, land: str) -> str:
        while True:
            konto = self.rng.randrange(10 ** 9, 10 ** 10)
            text = iban("AT", f"00000{konto:011d}") if land == "AT" else iban("DE", f"00000000{konto:010d}")
            if text not in self.ibans:
                self.ibans.add(text)
                return text

    def fremde_iban(self) -> str:
        return self.neue_iban("AT" if self.rng.random() < 0.85 else "DE")

    def konto(self, kunde: int, art: str, *, waehrung: str = "EUR", eroeffnung: int = 0, dispo: int = 0,
              eroeffnet: date | None = None, status: str = "aktiv") -> dict:
        p = self.profil[kunde]
        if eroeffnet is None:
            eroeffnet = p["seit"] + timedelta(days=self.rng.randint(0, max(0, (self.start - timedelta(days=30) - p["seit"]).days)))
        k = {"konto_id": len(self.konten) + 1, "kundennummer": kunde, "iban": self.neue_iban(p["land"]), "art": art,
             "waehrung": waehrung, "eroeffnungssaldo_cent": eroeffnung, "saldo_cent": 0, "dispo_limit_cent": dispo,
             "eroeffnet_am": eroeffnet.isoformat(), "status": status}
        self.konten.append(k)
        return k

    def buche(self, konto: dict, d: date, betrag: int, art: str, gegenpartei: str, zweck: str, kennung: str | None = None,
              stueck: int | None = None) -> None:
        if betrag == 0:
            return
        self.buchungen.append({"konto_id": konto["konto_id"], "buchungsdatum": bankarbeitstag(d), "betrag_cent": betrag,
                               "waehrung": konto["waehrung"], "art": art, "gegenpartei": gegenpartei, "verwendungszweck": zweck,
                               "isin": kennung, "stueck": stueck, "folge": len(self.buchungen)})

    def euro(self, von: float, bis: float) -> int:
        return int(round(self.rng.uniform(von, bis) * 100))

    def baue_konten_und_buchungen(self) -> None:
        rng = self.rng
        depotkunden = set(rng.sample([k["kundennummer"] for k in self.kunden if k["risikoklasse"] >= 2], 68))
        depotkunden |= {K_KLUMPEN, *K_KLUMPEN_WEITERE}
        for kunde in self.kunden:
            nr, p = kunde["kundennummer"], self.profil[kunde["kundennummer"]]
            giro = self.konto(nr, "Giro", eroeffnet=p["seit"], dispo=rng.choice([0, 0, 100000, 200000, 300000, 500000]))
            p["giro"] = giro
            name = f"{kunde['vorname']} {kunde['nachname']}"
            geschichte = nr in (K_GROSSE_UEBERWEISUNGEN, K_UEBERZOGEN, K_GEHALT_ENDET, K_GESTUECKELT)
            if geschichte or (p["alter"] < 63 and rng.random() < 0.68):
                quelle, einkommen, zahltag = rng.choice(ARBEITGEBER), self.euro(1750, 5400), rng.choice([25, 27, 28, 30, 1])
                bezeichnung = "Gehalt"
            elif p["alter"] >= 63 and rng.random() < 0.9:
                quelle, einkommen, zahltag, bezeichnung = "Pensionskasse Alpenland", self.euro(1100, 2900), 1, "Pension"
            else:
                quelle, einkommen, zahltag, bezeichnung = None, 0, 0, ""
            basis = einkommen or 150000
            miete = int(basis * rng.uniform(0.22, 0.34)) if rng.random() < 0.30 else 0
            # What a household spends in a month leaves as one card settlement; a little stays over.
            ausgaben = rng.uniform(0.72, 0.97) - (miete / basis) if einkommen else 0
            vermieter, top = rng.choice(VERMIETER), rng.randint(1, 30)
            abos = [(v, self.euro(18, 140)) for v in VERSORGER if rng.random() < 0.05]
            spar = self.konto(nr, "Spar", eroeffnung=self.euro(800, 60000)) if rng.random() < 0.40 else None
            sparrate = self.euro(50, 500) if spar and rng.random() < 0.4 and einkommen else 0
            kredit = None
            if einkommen and bezeichnung == "Gehalt" and rng.random() < 0.13:
                kredit = self.konto(nr, "Kredit", eroeffnung=-self.euro(6000, 160000))
                kreditrate = min(int(einkommen * rng.uniform(0.08, 0.2)), -kredit["eroeffnungssaldo_cent"] // 30)
            for y, m in self.monate:
                if einkommen and not (nr == K_GEHALT_ENDET and (y, m) >= (2026, 8)):
                    if m == 1:
                        einkommen = int(einkommen * rng.uniform(1.02, 1.045))
                    self.buche(giro, tag(y, m, zahltag), einkommen, "Überweisung", quelle, f"{bezeichnung} {m:02d}/{y}")
                if miete:
                    self.buche(giro, tag(y, m, 3), -miete, "Lastschrift", vermieter, f"Miete {m:02d}/{y} Top {top}")
                if ausgaben:
                    self.buche(giro, tag(y, m, 20), -int(einkommen * ausgaben * rng.uniform(0.8, 1.2)), "Lastschrift", "Demo-Bank Kartenservice",
                               f"Kreditkartenabrechnung {m:02d}/{y}")
                for (firma, wofuer), betrag in abos:
                    self.buche(giro, tag(y, m, 12), -betrag, "Lastschrift", firma, f"{wofuer} {m:02d}/{y}")
                for _ in range(rng.choice([0, 0, 0, 1])):
                    self.buche(giro, tag(y, m, rng.randint(1, 28)), -int(basis * rng.uniform(0.003, 0.03)), "Kartenzahlung",
                               rng.choice(HAENDLER), f"Kartenzahlung Karte {giro['konto_id']:04d}")
                if rng.random() < 0.10:
                    if quelle is None or rng.random() < 0.3:
                        self.buche(giro, tag(y, m, rng.randint(1, 28)), self.euro(60, 1800), "Überweisung",
                                   f"{rng.choice(VORNAMEN_M + VORNAMEN_W)} {rng.choice(NACHNAMEN)}", rng.choice(["Rückzahlung", "Geschenk", "Anteil Urlaub", "Honorar", "Mieteinnahme"]))
                    else:
                        self.buche(giro, tag(y, m, rng.randint(1, 28)), -int(basis * rng.uniform(0.02, 0.12)), "Überweisung",
                                   rng.choice(["Tischlerei Holzwurm", "Zahnarztpraxis Dr. Edlinger", "Reisebüro Sonnenweg", "Installateur Rohrfrei GmbH",
                                               "Finanzamt Lindenau", "Fahrschule Vorfahrt"]), f"Rechnung {rng.randint(1000, 99999)}")
                if quelle is None and rng.random() < 0.6:
                    self.buche(giro, tag(y, m, rng.randint(1, 28)), self.euro(400, 2400), "Überweisung",
                               rng.choice(["Hausverwaltung Kaltenegger", "Agentur Blickfang", "Verlag Seitenwind"]), rng.choice(["Honorar", "Mieteinnahme", "Unterhalt"]))
                if m == 12:
                    self.buche(giro, monatsende(y, m), -rng.choice([3780, 4980, 6500]), "Gebühr", "Demo-Bank", f"Kontoführung {y}")
                if sparrate:
                    self.buche(giro, tag(y, m, 5), -sparrate, "Überweisung", name, "Dauerauftrag Sparen")
                    self.buche(spar, tag(y, m, 5), sparrate, "Überweisung", name, "Dauerauftrag Sparen")
                if kredit:
                    self.buche(giro, tag(y, m, 15), -kreditrate, "Lastschrift", "Demo-Bank", f"Kreditrate {m:02d}/{y}")
                    self.buche(kredit, tag(y, m, 15), kreditrate, "Überweisung", name, f"Kreditrate {m:02d}/{y}")
                    if m % 3 == 0:
                        self.buche(kredit, monatsende(y, m), -int(-kredit["eroeffnungssaldo_cent"] * rng.uniform(0.008, 0.013)), "Zinsen",
                                   "Demo-Bank", f"Sollzinsen {(m - 1) // 3 + 1}. Quartal {y}")
                if spar and m == 12:
                    self.buche(spar, monatsende(y, m), int(spar["eroeffnungssaldo_cent"] * rng.uniform(0.012, 0.022)), "Zinsen", "Demo-Bank", f"Habenzinsen {y}")
            if nr in depotkunden:
                self.baue_depot(kunde)
        self.baue_geschichten()
        self.baue_sonderkonten()

    # ---- depots -------------------------------------------------------------------------------

    def baue_depot(self, kunde: dict) -> None:
        rng, nr = self.rng, kunde["kundennummer"]
        konto = self.konto(nr, "Depotverrechnung")
        depot = {"depot_id": len(self.depots) + 1, "kundennummer": nr, "depotnummer": f"D-{700000 + len(self.depots) * 37 + rng.randint(0, 36)}",
                 "verrechnungskonto_id": konto["konto_id"], "eroeffnet_am": konto["eroeffnet_am"]}
        self.depots.append(depot)
        wert = math.exp(rng.uniform(math.log(4000), math.log(280000))) * 100
        papiere = rng.sample(self.wertpapiere, rng.randint(5, 11))
        gewichte = [0.6 + rng.random() for _ in papiere]
        klumpen = 0.78 if nr == K_KLUMPEN else K_KLUMPEN_WEITERE.get(nr)
        if klumpen:
            rest = sum(gewichte[1:])
            gewichte[0] = rest * klumpen / (1 - klumpen)
        summe, stand = sum(gewichte), 0
        tage = (STICHTAG - self.start).days
        geld: list[tuple[date, int]] = []
        for papier, gewicht in zip(papiere, gewichte):
            ziel = wert * gewicht / summe
            kaeufe = sorted(self.start + timedelta(days=rng.randint(0, tage - 40)) for _ in range(rng.randint(1, 3)))
            bestand, kosten = 0, 0
            for d in kaeufe:
                d = bankarbeitstag(d)
                kurs = self.kurs_am(papier["isin"], d)
                stueck = max(1, int(round(ziel / len(kaeufe) / kurs)))
                self.buche(konto, d, -stueck * kurs, "Wertpapierkauf", "Demo-Bank Wertpapierhandel", f"Kauf {stueck} Stk {papier['name']}", papier["isin"], stueck)
                geld.append((d, -stueck * kurs))
                bestand, kosten = bestand + stueck, kosten + stueck * kurs
            wurf = rng.random()
            if wurf < 0.25 and not (klumpen and papier is papiere[0]):
                d = bankarbeitstag(kaeufe[-1] + timedelta(days=rng.randint(5, max(6, (STICHTAG - kaeufe[-1]).days))))
                ab = bestand if wurf < 0.05 else max(1, int(bestand * rng.uniform(0.3, 0.6)))
                if ab < bestand or wurf < 0.05:
                    kurs = self.kurs_am(papier["isin"], d)
                    self.buche(konto, d, ab * kurs, "Wertpapierverkauf", "Demo-Bank Wertpapierhandel", f"Verkauf {ab} Stk {papier['name']}", papier["isin"], ab)
                    geld.append((d, ab * kurs))
                    kosten -= int(round(kosten * ab / bestand))
                    bestand -= ab
            if bestand:
                self.positionen.append({"depot_id": depot["depot_id"], "isin": papier["isin"], "stueck": bestand,
                                        "einstandskurs_cent": int(round(kosten / bestand))})
        tief = 0
        for _, betrag in sorted(geld):
            stand += betrag
            tief = min(tief, stand)
        konto["eroeffnungssaldo_cent"] = -tief + self.euro(150, 6000)

    # ---- the stories --------------------------------------------------------------------------

    def baue_geschichten(self) -> None:
        giro = lambda nr: self.profil[nr]["giro"]
        g = giro(K_GROSSE_UEBERWEISUNGEN)
        self.buche(g, date(2026, 9, 3), 18500000, "Überweisung", "Notariat Dr. Wiesinger Treuhand", "Kaufpreis Liegenschaft EZ 417")
        for d, betrag, zweck in ((date(2026, 9, 18), 4950000, "Darlehen lt. Vereinbarung"), (date(2026, 10, 9), 6200000, "Darlehen 2. Tranche"),
                                 (date(2026, 11, 13), 5800000, "Beteiligung Projekt Hafen")):
            self.buche(g, d, -betrag, "Überweisung", "Meridian Handels Ltd.", zweck)
        g = giro(K_GESTUECKELT)
        self.buche(g, date(2026, 10, 12), 8000000, "Überweisung", "Kanzlei Fuchsberger & Partner", "Auszahlung Vergleich")
        for i, betrag in enumerate((965000, 990000, 948000, 995000, 972000, 989000, 955000, 998000)):
            self.buche(g, date(2026, 10, 19) + timedelta(days=4 * i), -betrag, "Überweisung",
                       ["Orion Consult e.U.", "Bartl Edelmetalle", "Orion Consult e.U.", "Nordkap Trading", "Bartl Edelmetalle",
                        "Orion Consult e.U.", "Nordkap Trading", "Bartl Edelmetalle"][i], f"Rechnung {4410 + i * 7}")

    def baue_sonderkonten(self) -> None:
        rng = self.rng
        alle = [k["kundennummer"] for k in self.kunden]
        # Dormant: an old account with money on it and no booking for over a year.
        for i, nr in enumerate([K_RUHEND_HOCH] + rng.sample(alle, 11)):
            art = "Spar" if i < 8 else "Giro"
            p = self.profil[nr]
            alt = p["seit"] + timedelta(days=rng.randint(0, 900))
            if i == 0:
                alt = date(1994, 3, 1)
            konto = self.konto(nr, art, eroeffnung=8430000 if i == 0 else self.euro(120, 24000),
                               eroeffnet=min(alt, max(p["seit"], self.start - timedelta(days=500))), status="ruhend")
            if art == "Spar":
                self.buche(konto, date(2024, 12, 31), int(konto["eroeffnungssaldo_cent"] * 0.0125), "Zinsen", "Demo-Bank", "Habenzinsen 2024")
            elif rng.random() < 0.7:
                self.buche(konto, date(2025, rng.randint(1, 3), rng.randint(1, 28)), -self.euro(10, 90), "Lastschrift", "Austrotel Mobilfunk GmbH", "Letzte Rechnung")
        # Closed during the period: the rest went out, the balance is zero.
        for nr in rng.sample(alle, 8):
            konto = self.konto(nr, rng.choice(["Giro", "Spar"]), eroeffnung=self.euro(200, 15000), status="geschlossen")
            stand = konto["eroeffnungssaldo_cent"]
            ende = date(2025, rng.randint(2, 12), rng.randint(1, 28))
            for _ in range(rng.randint(0, 3)):
                betrag = -min(stand - 100, self.euro(20, 400))
                if betrag < 0:
                    self.buche(konto, self.start + timedelta(days=rng.randint(0, (ende - self.start).days - 3)), betrag, "Überweisung",
                               rng.choice(HAENDLER), "Rechnung")
                    stand += betrag
            self.buche(konto, ende, -stand, "Überweisung", "Eigenübertrag", "Kontoschließung Restsaldo")
        # A few accounts in another currency.
        for i, nr in enumerate(rng.sample(alle, 6)):
            konto = self.konto(nr, "Giro", waehrung="USD" if i < 4 else "CHF", eroeffnung=self.euro(2000, 60000))
            for _ in range(rng.randint(5, 14)):
                eingang = rng.random() < 0.45
                self.buche(konto, self.start + timedelta(days=rng.randint(0, (STICHTAG - self.start).days)),
                           self.euro(200, 4000) * (1 if eingang else -1) // (1 if eingang else 2), "Überweisung",
                           rng.choice(["Harbor Lane Supplies Inc.", "Alpstein Uhren AG", "Lakeside Consulting LLC", "Säntis Treuhand AG"]),
                           rng.choice(["Invoice", "Rechnung", "Honorar", "Consulting fee"]) + f" {rng.randint(100, 9999)}")

    # ---- balances -----------------------------------------------------------------------------

    def schliesse_ab(self) -> None:
        """Opening balances so that no account dips by accident, then the overdrafts on purpose."""
        rng = self.rng
        self.buchungen.sort(key=lambda b: (b["buchungsdatum"], b["folge"]))
        je_konto: dict[int, list[dict]] = {}
        for b in self.buchungen:
            je_konto.setdefault(b["konto_id"], []).append(b)
        for konto in self.konten:
            stand = tief = 0
            for b in je_konto.get(konto["konto_id"], []):
                stand += b["betrag_cent"]
                tief = min(tief, stand)
            if konto["art"] == "Giro" and konto["status"] == "aktiv":
                konto["eroeffnungssaldo_cent"] = -tief + self.euro(40, 4500)
            konto["saldo_cent"] = konto["eroeffnungssaldo_cent"] + stand
        ueberzogen = [(K_UEBERZOGEN, 234017, "Autohaus Kirchberger GmbH", "Anzahlung Gebrauchtwagen", 100000)]
        for nr in K_UEBERZOGEN_IM_RAHMEN:
            ueberzogen.append((nr, rng.randint(12000, 88000), rng.choice(["Möbelhaus Wohnwelt", "Reisebüro Sonnenweg", "Küchenstudio Maßwerk"]),
                               f"Rechnung {rng.randint(1000, 99999)}", rng.choice([150000, 200000, 300000])))
        for nr, minus, wer, zweck, dispo in ueberzogen:
            konto = self.profil[nr]["giro"]
            konto["dispo_limit_cent"] = dispo
            betrag = -(konto["saldo_cent"] + minus)
            self.buche(konto, date(2026, 11, 26), betrag, "Überweisung", wer, zweck)
            konto["saldo_cent"] += betrag
        self.buchungen.sort(key=lambda b: (b["buchungsdatum"], b["folge"]))

    def baue(self) -> "Bau":
        self.baue_wertpapiere()
        self.baue_kunden()
        self.baue_konten_und_buchungen()
        self.schliesse_ab()
        return self


def schreibe(bau: Bau, ziel: Path) -> None:
    """Writes the rows into a new SQLite file, in a fixed order, and moves it into place."""
    ziel = Path(ziel)
    ziel.parent.mkdir(parents=True, exist_ok=True)
    neu = ziel.with_name(ziel.name + ".neu")
    if neu.exists():
        neu.unlink()
    db = sqlite3.connect(neu)
    try:
        db.execute("PRAGMA journal_mode=OFF")
        db.execute("PRAGMA page_size=4096")
        db.executescript(SCHEMA)
        spalten = lambda rows: ", ".join(rows[0].keys())
        marken = lambda rows: ", ".join(":" + k for k in rows[0].keys())
        db.executemany(f"INSERT INTO kunden ({spalten(bau.kunden)}) VALUES ({marken(bau.kunden)})", bau.kunden)
        db.executemany(f"INSERT INTO konten ({spalten(bau.konten)}) VALUES ({marken(bau.konten)})", bau.konten)
        db.executemany(f"INSERT INTO wertpapiere ({spalten(bau.wertpapiere)}) VALUES ({marken(bau.wertpapiere)})", bau.wertpapiere)
        db.executemany("INSERT INTO kurse VALUES (?, ?, ?)",
                       [(k, d.isoformat(), p) for k, reihe in bau.kurse.items() for d, p in reihe])
        db.executemany(f"INSERT INTO depots ({spalten(bau.depots)}) VALUES ({marken(bau.depots)})", bau.depots)
        db.executemany(f"INSERT INTO depotpositionen ({spalten(bau.positionen)}) VALUES ({marken(bau.positionen)})", bau.positionen)
        db.executemany("INSERT INTO transaktionen (konto_id, buchungsdatum, betrag_cent, waehrung, art, gegenpartei, verwendungszweck, isin, stueck) "
                       "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
                       [(b["konto_id"], b["buchungsdatum"].isoformat(), b["betrag_cent"], b["waehrung"], b["art"], b["gegenpartei"],
                         b["verwendungszweck"], b["isin"], b["stueck"]) for b in bau.buchungen])
        meta = {"stichtag": STICHTAG.isoformat(), "zeitraum_von": bau.start.isoformat(), "daten_version": DATEN_VERSION,
                "seed": str(bau.seed), "basis_transaktionen": str(len(bau.buchungen)),
                "basis_kunden": str(bau.kunden[-1]["kundennummer"]), "basis_konten": str(len(bau.konten))}
        db.executemany("INSERT INTO meta VALUES (?, ?)", sorted(meta.items()))
        db.commit()
        db.execute("VACUUM")
        db.execute("PRAGMA foreign_keys=ON")
        fehler = db.execute("PRAGMA foreign_key_check").fetchall()
        if fehler:
            raise RuntimeError(f"foreign keys broken: {fehler[:3]}")
    finally:
        db.close()
    os.replace(neu, ziel)


def baue_basis(ziel: Path, seed: int = SEED) -> Path:
    schreibe(Bau(seed).baue(), ziel)
    return Path(ziel)
