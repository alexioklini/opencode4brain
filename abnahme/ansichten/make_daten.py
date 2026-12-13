"""Makes the invented bank data of the area »ansichten« (daten/). Run it on a developer's computer;
the files are committed, so the test machines need nothing of it. Standard library only (the Excel
files are written here as zip + XML, the way brain-setup writes its own).

    python3 make_daten.py

Everything is made up: the »Bergsee Privatbank AG (erfunden)«, its branches, borrowers, customers,
IBANs (Austrian form, bank code 00000, which no bank has) and ISINs (country code QZ, which no
security has). Every file name starts with »ABN-AN_«, every workbook has a sheet »Hinweis« and
testdaten.json says the same: test data of the acceptance, marker ABN-AN. The canonical records
stand in testdaten.json; the checks (referenz.py) compute every expected figure from them, and
test_ansichten.py reads the files back and compares.
"""
import csv
import datetime as dt
import io
import json
import os
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "daten")
MARK = "ABN-AN"
NOTE = "Erfundene Testdaten der Abnahme [ABN-AN] – Bergsee Privatbank AG (erfunden); keine echten Kunden, Konten oder Wertpapiere."
STICHTAG = "2031-03-31"


# ---- check digits -------------------------------------------------------------------------------

def iban_at(account):
    """An Austrian IBAN with bank code 00000 and a correct check: AT kk 00000 aaaaaaaaaaa."""
    bban = "00000" + "%011d" % account
    digits = bban + "1029" + "00"  # A=10, T=29
    check = 98 - int(digits) % 97
    return "AT%02d%s" % (check, bban)


def wrong_check(iban):
    """The same IBAN with check digits that do not fit (a typo in an export)."""
    k = (int(iban[2:4]) + 11) % 97
    return "AT%02d%s" % (k if k > 1 else 13, iban[4:])


def isin_qz(core):
    """An ISIN with the country code QZ (no real security has it) and a correct Luhn check digit."""
    body = ("QZ" + core).upper()
    digits = "".join(str(int(c, 36)) for c in body)
    total = 0
    for i, ch in enumerate(reversed(digits)):
        n = int(ch)
        if i % 2 == 0:
            n *= 2
            n = n - 9 if n > 9 else n
        total += n
    return body + str((10 - total % 10) % 10)


# ---- Austrian formats (as a bank's export writes them) --------------------------------------------

def at_num(value, places=2):
    s = "{:,.{p}f}".format(abs(value), p=places).replace(",", "X").replace(".", ",").replace("X", ".")
    return ("-" if value < 0 else "") + s


def at_date(iso):
    d = dt.date.fromisoformat(iso)
    return "%02d.%02d.%04d" % (d.day, d.month, d.year)


def serial(iso):
    return (dt.date.fromisoformat(iso) - dt.date(1899, 12, 30)).days


# ---- the records ----------------------------------------------------------------------------------

BRANCHES = ["Filiale Almblick", "Filiale Birkengrund", "Filiale Kranichsee", "Filiale Lindenhain"]
SECTORS = ["Bau", "Tourismus", "Handel", "Produktion", "Landwirtschaft", "Dienstleistung"]

ANTRAEGE = [
    # antragsnr, kunde, branche, betrag, laufzeit, status, eingang, rating, berater
    ("KA-2031-0001", "Almtaler Holzbau GmbH", "Bau", 420000, 120, "offen", "2031-02-03", 3, "Ines Tauber"),
    ("KA-2031-0002", "Brunnsteiner Feinkost KG", "Handel", 85000, 60, "genehmigt", "2031-02-05", 2, "Ines Tauber"),
    ("KA-2031-0003", "Drautaler Solartechnik GmbH", "Produktion", 1250000, 180, "in Prüfung", "2031-02-11", 2, "Paul Weidlinger"),
    ("KA-2031-0004", "Edelweißhof Hotelbetriebs GmbH", "Tourismus", 690000, 144, "offen", "2031-02-14", 4, "Paul Weidlinger"),
    ("KA-2031-0005", "Fichtenhain Logistik GmbH", "Dienstleistung", 230000, 84, "abgelehnt", "2031-02-17", 5, "Ines Tauber"),
    ("KA-2031-0006", "Grünbacher Metallbau OG", "Produktion", 310000, 96, "offen", "2031-02-20", 3, "Mara Steinkogler"),
    ("KA-2031-0007", "Kirchbergler Backstube e.U.", "Handel", 48000, 48, "offen", "2031-02-24", 2, "Mara Steinkogler"),
    ("KA-2031-0008", "Lärchenhof Pflege GmbH", "Dienstleistung", 575000, 120, "in Prüfung", "2031-03-02", 3, "Paul Weidlinger"),
    ("KA-2031-0009", "Moosbacher Agrar KG", "Landwirtschaft", 160000, 72, "genehmigt", "2031-03-05", 2, "Ines Tauber"),
    ("KA-2031-0010", "Nebelstein Bergbahnen GmbH", "Tourismus", 2100000, 240, "in Prüfung", "2031-03-09", 3, "Mara Steinkogler"),
    ("KA-2031-0011", "Ortlerblick Tischlerei OG", "Bau", 132500, 60, "offen", "2031-03-12", 4, "Ines Tauber"),
    ("KA-2031-0012", "Pfannberger Druck GmbH", "Produktion", 254000, 84, "offen", "2031-03-16", 3, "Paul Weidlinger"),
    ("KA-2031-0013", "Quellental Getränke GmbH", "Handel", 98000, 60, "abgelehnt", "2031-03-19", 5, "Mara Steinkogler"),
    ("KA-2031-0014", "Rabenstein Elektro e.U.", "Bau", 61500, 48, "offen", "2031-03-23", 2, "Ines Tauber"),
]


def portfolio(v2=False):
    rows = []
    names = ["Almtaler Holzbau GmbH", "Bärenwald Zimmerei GmbH", "Christophorus Reisen GmbH", "Donauhang Weingut KG",
             "Eibenstock Maschinen GmbH", "Falkenau Gastro OG", "Gamsjoch Hütten GmbH", "Hirschgraben Handels GmbH",
             "Ilztaler Fleischwaren GmbH", "Jochberg Seilbahn GmbH", "Kaltenbach Kunststoff GmbH", "Lerchenfeld Steuerberatung KG",
             "Murauer Sägewerk GmbH", "Nussdorfer Bio-Hof e.U.", "Oberauer Baustoffe GmbH", "Pöllauer Obstbau KG",
             "Rosenhain Hotel GmbH", "Schwarzenbach Textil GmbH", "Thalhammer Transporte GmbH", "Ufertal Camping OG",
             "Veitsberg Druckguss GmbH", "Waldviertler Mühle KG", "Zirbenhof Wellness GmbH", "Achental Pflegeheim GmbH",
             "Brandstätter Elektrotechnik GmbH", "Dornbacher Möbel GmbH", "Eschenau Gärtnerei e.U.", "Grafenwald IT-Service GmbH",
             "Hollerbach Molkerei KG", "Kesselfall Energie GmbH"]
    for i, name in enumerate(names, 1):
        obligo = 150000 + (i * 73517) % 900000
        obligo -= obligo % 500
        sicherheit = int(obligo * (1.05 + (i % 5) * 0.18))
        sicherheit -= sicherheit % 1000
        stage = 3 if i in (7, 19, 26) else 2 if i in (4, 12, 22) else 1
        rows.append({"kreditnr": "KR-31%03d" % i, "kreditnehmer": name, "branche": SECTORS[i % len(SECTORS)],
                     "obligo": obligo, "sicherheitenwert": sicherheit, "stage": stage,
                     "zinssatz": round(3.25 + (i % 7) * 0.25, 2), "filiale": BRANCHES[i % len(BRANCHES)]})
    if v2:
        for r in rows:
            if r["kreditnr"] == "KR-31012":
                r["stage"] = 3  # defaulted since the last report
            if r["kreditnr"] == "KR-31005":
                r["obligo"] = 212500  # repaid in part
        rows.append({"kreditnr": "KR-31031", "kreditnehmer": "Leitenberg Recycling GmbH", "branche": "Produktion", "obligo": 880000,
                     "sicherheitenwert": 1040000, "stage": 1, "zinssatz": 4.10, "filiale": "Filiale Kranichsee"})
        rows.append({"kreditnr": "KR-31032", "kreditnehmer": "Mühlviertler Kräuter KG", "branche": "Landwirtschaft", "obligo": 126000,
                     "sicherheitenwert": 98000, "stage": 2, "zinssatz": 4.60, "filiale": "Filiale Almblick"})
    return rows


COVENANTS = [
    # kreditnr, kreditnehmer, dscr, verschuldung, ek_quote  (limits: DSCR >= 1,20; Verschuldung <= 3,50; EK >= 25 %)
    ("KR-31002", "Bärenwald Zimmerei GmbH", 1.45, 2.80, 31.5),
    ("KR-31003", "Christophorus Reisen GmbH", 1.12, 3.10, 27.0),
    ("KR-31006", "Falkenau Gastro OG", 1.31, 3.95, 22.4),
    ("KR-31008", "Hirschgraben Handels GmbH", 1.88, 1.90, 41.2),
    ("KR-31009", "Ilztaler Fleischwaren GmbH", 1.21, 3.40, 25.6),
    ("KR-31010", "Jochberg Seilbahn GmbH", 0.97, 4.60, 18.9),
    ("KR-31011", "Kaltenbach Kunststoff GmbH", 1.55, 2.20, 35.0),
    ("KR-31014", "Nussdorfer Bio-Hof e.U.", 1.20, 3.50, 25.0),
    ("KR-31016", "Pöllauer Obstbau KG", 1.38, 2.95, 24.1),
    ("KR-31017", "Rosenhain Hotel GmbH", 1.64, 3.05, 29.8),
    ("KR-31020", "Ufertal Camping OG", 1.27, 3.49, 26.3),
    ("KR-31023", "Zirbenhof Wellness GmbH", 1.19, 3.62, 23.7),
]
COVENANT_LIMITS = {"dscr_min": 1.20, "verschuldung_max": 3.50, "ek_quote_min": 25.0}

KYC = [
    # fallnr, kunde, geburtsdatum, konto, land, pep, hochrisikoland, bargeld_12m, ausland_12m
    ("KYC-31-001", "Leonore Wintersteiger-Pichl", "1968-04-12", 4471001, "AT", "nein", "nein", 12400, 8000),
    ("KYC-31-002", "Benedikt Aschauer-Lindqvist", "1975-09-30", 4471002, "AT", "ja", "nein", 3000, 45000),
    ("KYC-31-003", "Ottilie Kranewitter", "1952-01-07", 4471003, "AT", "nein", "nein", 68500, 0),
    ("KYC-31-004", "Severin Halbmayr-Okonkwo", "1983-06-18", 4471004, "DE", "nein", "ja", 9000, 152000),
    ("KYC-31-005", "Philippa Edlinger-Sautner", "1990-11-02", 4471005, "AT", "nein", "nein", 4200, 18500),
    ("KYC-31-006", "Ruprecht Moserbauer", "1961-03-25", 4471006, "AT", "nein", "nein", 51000, 2400),
    ("KYC-31-007", "Valentina Ziegelbrenner", "1979-08-14", 4471007, "IT", "nein", "nein", 15000, 210000),
    ("KYC-31-008", "Korbinian Schauflinger", "1987-12-21", 4471008, "AT", "ja", "ja", 0, 0),
    ("KYC-31-009", "Henrietta Grubhofer-Nakamura", "1971-05-09", 4471009, "AT", "nein", "nein", 49900, 99000),
    ("KYC-31-010", "Wendelin Purgstaller", "1995-02-27", 4471010, "CH", "nein", "nein", 2500, 101000),
    ("KYC-31-011", "Amalia Fröschl-Brandauer", "1966-10-16", 4471011, "AT", "nein", "nein", 7800, 3500),
    ("KYC-31-012", "Quirin Lechleitner", "1958-07-03", 4471012, "AT", "nein", "ja", 22000, 64000),
]
KYC_RULES = {"bargeld_hoch": 50000, "ausland_mittel": 100000}

BESCHWERDEN = [
    # nr, eingang, kanal, kategorie, status, erledigt
    ("BS-31-0101", "2031-01-08", "Filiale", "Kontoführung", "erledigt", "2031-01-20"),
    ("BS-31-0102", "2031-01-15", "E-Mail", "Kredit", "offen", None),
    ("BS-31-0103", "2031-01-22", "Telefon", "Zahlungsverkehr", "erledigt", "2031-02-28"),
    ("BS-31-0104", "2031-02-02", "Online-Banking", "Zahlungsverkehr", "offen", None),
    ("BS-31-0105", "2031-02-10", "Brief", "Wertpapiere", "offen", None),
    ("BS-31-0106", "2031-02-19", "Filiale", "Kontoführung", "erledigt", "2031-03-01"),
    ("BS-31-0107", "2031-02-25", "E-Mail", "Kredit", "offen", None),
    ("BS-31-0108", "2031-03-01", "Telefon", "Wertpapiere", "offen", None),
    ("BS-31-0109", "2031-03-04", "Online-Banking", "Kontoführung", "erledigt", "2031-03-10"),
    ("BS-31-0110", "2031-03-09", "Filiale", "Zahlungsverkehr", "offen", None),
    ("BS-31-0111", "2031-03-15", "E-Mail", "Kredit", "offen", None),
    ("BS-31-0112", "2031-03-18", "Brief", "Kontoführung", "offen", None),
    ("BS-31-0113", "2031-03-24", "Telefon", "Wertpapiere", "erledigt", "2031-03-27"),
    ("BS-31-0114", "2031-03-28", "Filiale", "Zahlungsverkehr", "offen", None),
]
BESCHWERDE_FRIST_TAGE = 30

FILIALEN = [
    # filiale, ziel_neugeschaeft, ist_neugeschaeft, neukunden, mitarbeitende
    ("Filiale Almblick", 4200000, 4515000, 38, 9),
    ("Filiale Birkengrund", 3600000, 2988000, 22, 7),
    ("Filiale Kranichsee", 5100000, 5355000, 41, 11),
    ("Filiale Lindenhain", 2800000, 2296000, 17, 6),
    ("Filiale Eschenried", 3900000, 4134000, 30, 8),
    ("Filiale Moorgrund", 2500000, 2575000, 19, 5),
]

KUNDEN = [
    # kundennr, name, segment, berater, geburtsdatum
    ("ABN-K-10427", "Leonore Wintersteiger-Pichl", "Private Banking", "Ines Tauber", "1968-04-12"),
    ("ABN-K-10431", "Benedikt Aschauer-Lindqvist", "Private Banking", "Paul Weidlinger", "1975-09-30"),
    ("ABN-K-10455", "Ottilie Kranewitter", "Privatkunden", "Mara Steinkogler", "1952-01-07"),
    ("ABN-K-10468", "Ruprecht Moserbauer", "Privatkunden", "Ines Tauber", "1961-03-25"),
]
KONTEN = [
    # kundennr, konto, art, saldo
    ("ABN-K-10427", 4471001, "Girokonto", 18432.55),
    ("ABN-K-10427", 4471101, "Sparkonto", 65000.00),
    ("ABN-K-10427", 4471201, "Depotverrechnung", 4210.80),
    ("ABN-K-10431", 4471002, "Girokonto", -1240.10),
    ("ABN-K-10431", 4471102, "Sparkonto", 12500.00),
    ("ABN-K-10455", 4471003, "Girokonto", 2310.00),
    ("ABN-K-10468", 4471006, "Girokonto", 9875.25),
    ("ABN-K-10468", 4471106, "Sparkonto", 150000.00),
]
DEPOT = [
    # depot, kundennr, isin-core, bezeichnung, stueck, einstand, kurs
    ("DP-4471", "ABN-K-10427", "A1B2C3D4E", "Bergsee Anleihe 2036 (erfunden)", 50, 98.40, 101.25),
    ("DP-4471", "ABN-K-10427", "F5G6H7J8K", "Alpenfonds Global (erfunden)", 320, 54.10, 61.85),
    ("DP-4471", "ABN-K-10427", "L9M8N7P6Q", "Kranich Industrie AG Aktie (erfunden)", 140, 37.20, 33.90),
    ("DP-4471", "ABN-K-10427", "R5S4T3U2V", "Donau Infrastruktur ETF (erfunden)", 210, 88.00, 96.40),
    ("DP-4471", "ABN-K-10427", "W1X2Y3Z4A", "Edelweiß Pharma AG Aktie (erfunden)", 75, 142.50, 158.30),
    ("DP-4471", "ABN-K-10427", "B5C6D7E8F", "Seeblick Immobilienfonds (erfunden)", 400, 21.35, 20.10),
    ("DP-4502", "ABN-K-10431", "A1B2C3D4E", "Bergsee Anleihe 2036 (erfunden)", 120, 99.10, 101.25),
    ("DP-4502", "ABN-K-10431", "G9H8J7K6L", "Gletscher Tech AG Aktie (erfunden)", 60, 210.00, 245.60),
    ("DP-4533", "ABN-K-10468", "F5G6H7J8K", "Alpenfonds Global (erfunden)", 800, 50.20, 61.85),
]
ANTRAEGE_KUNDEN = {"ABN-K-10427": [("KA-2031-0101", "Wohnbaukredit Dachausbau", 185000, "in Prüfung")],
                   "ABN-K-10468": [("KA-2031-0102", "Konsumkredit Fahrzeug", 32000, "offen")]}

ZINSEN = [
    # kreditnr, betrag, zinssatz, von, bis
    ("ZK-3101", 250000, 4.25, "2031-01-15", "2031-04-15"),
    ("ZK-3102", 180000, 3.875, "2031-02-01", "2031-05-01"),
    ("ZK-3103", 1200000, 5.10, "2031-01-10", "2031-07-10"),
    ("ZK-3104", 75000, 6.40, "2031-03-03", "2031-06-17"),
    ("ZK-3105", 420000, 4.95, "2031-02-14", "2031-03-14"),
]

# Messy statement lines (Umsaetze-roh.csv): the raw text as an export has it, and what it means.
UMSAETZE = [
    # buchungsnr, datum (raw), iban (raw), betrag (raw), text, datum iso, iban clean, betrag, gueltig
    ("U-0001", "03.01.2031", "AT%s" % iban_at(5100001)[2:], "1.250,00", "Gehalt Jänner"),
    ("U-0002", "5.1.2031", iban_at(5100002).lower(), "-89,90", "Lastschrift Strom"),
    ("U-0003", "2031-01-12", " ".join(iban_at(5100003)[i:i + 4] for i in range(0, 20, 4)), "-1.200,-", "Miete Jänner"),
    ("U-0004", "19.01.31", iban_at(5100004), "€ 2.000,00", "Rückzahlung Darlehen"),
    ("U-0004", "19.01.31", iban_at(5100004), "€ 2.000,00", "Rückzahlung Darlehen"),  # duplicate line of the export
    ("U-0005", "28.01.2031", iban_at(5100005), "-45,5", "Kartenzahlung Tankstelle"),
    ("U-0006", "02.02.2031", iban_at(5100001), "1.250,00", "Gehalt Februar"),
    ("U-0007", "07.02.2031", wrong_check(iban_at(5100009)), "-310,00", "Versicherung"),  # check digits wrong
    ("U-0008", "14.2.2031", iban_at(5100003), "-1.200,00", "Miete Februar"),
    ("U-0009", "2031-02-21", iban_at(5100006).lower(), "-1.049,99", "Elektrohandel"),
    ("U-0010", "27.02.31", iban_at(5100002), "-92,40", "Lastschrift Strom"),
    ("U-0011", "03.03.2031", iban_at(5100001), "1.250,00", "Gehalt März"),
    ("U-0012", "09.03.2031", iban_at(5100007), "3.480,00", "Steuergutschrift"),
    ("U-0013", "11.3.2031", " ".join(iban_at(5100003)[i:i + 4] for i in range(0, 20, 4)), "-1.200,00", "Miete März"),
    ("U-0014", "18.03.2031", iban_at(5100008), "-12.000,00", "Überweisung Sparplan"),
    ("U-0015", "25.03.2031", " ".join(wrong_check(iban_at(5100010))[i:i + 4] for i in range(0, 20, 4)), "-58,00", "Spende"),  # check digits wrong
    ("U-0016", "30.03.2031", iban_at(5100005), "-61,20", "Kartenzahlung Tankstelle"),
]


def parse_raw_amount(s):
    s = s.replace("€", "").replace(" ", "").strip()
    s = s.replace(",-", ",00").replace(".", "").replace(",", ".")
    return round(float(s), 2)


def parse_raw_date(s):
    s = s.strip()
    if "-" in s:
        return s
    d, m, y = s.split(".")
    y = int(y)
    y = y + 2000 if y < 100 else y
    return "%04d-%02d-%02d" % (y, int(m), int(d))


def iban_valid(s):
    s = s.replace(" ", "").upper()
    if not (len(s) == 20 and s.startswith("AT") and s[2:].isdigit()):
        return False
    digits = "".join(str(int(c, 36)) for c in s[4:] + s[:4])
    return int(digits) % 97 == 1


SICHERHEITEN = [
    # kreditnr, sicherheit, kreditbetrag (raw), marktwert (raw), bewertet (raw: serial number or text)
    ("KR-31001", "Hypothek", 420000, "560.000,00 €", "2030-11-15"),
    ("KR-31004", "Hypothek", "312.000,00 €", 355000, "15.12.2030"),
    ("KR-31007", "Wertpapierdepot", 268500, "240.000,00 €", "2031-01-20"),
    ("KR-31013", "Bürgschaft", "95.000,00 €", "100.000,00 €", "2030-09-30"),
    ("KR-31015", "Hypothek", 515000, 690000, "2031-02-10"),
    ("KR-31018", "Hypothek", "730.500,00 €", "812.000,00 €", "03.03.2031"),
    ("KR-31019", "Maschinen", 184000, "150.000,00 €", "2030-12-01"),
]


def raw_num(v):
    return v if isinstance(v, (int, float)) else parse_raw_amount(v)


# ---- writing ----------------------------------------------------------------------------------------

def write_csv(name, header, rows, sep=";", comment=None, bom=False):
    buf = io.StringIO()
    if comment:
        buf.write(comment + "\n")
    w = csv.writer(buf, delimiter=sep, lineterminator="\n")
    w.writerow(header)
    for r in rows:
        w.writerow(r)
    with open(os.path.join(OUT, name), "w", encoding="utf-8-sig" if bom else "utf-8", newline="") as f:
        f.write(buf.getvalue())


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace('"', "&quot;")


def col(n):
    s = ""
    n += 1
    while n:
        n, r = divmod(n - 1, 26)
        s = chr(65 + r) + s
    return s


class Date(str):
    """A date written as an Excel date (serial number with the date format)."""


def sheet_xml(rows):
    out = ['<?xml version="1.0" encoding="UTF-8" standalone="yes"?>',
           '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>']
    for i, row in enumerate(rows, 1):
        cells = []
        for j, v in enumerate(row):
            ref = "%s%d" % (col(j), i)
            if v is None or v == "":
                continue
            if isinstance(v, Date):
                cells.append('<c r="%s" s="1"><v>%d</v></c>' % (ref, serial(v)))
            elif isinstance(v, bool):
                cells.append('<c r="%s" t="inlineStr"><is><t>%s</t></is></c>' % (ref, "ja" if v else "nein"))
            elif isinstance(v, (int, float)):
                cells.append('<c r="%s"><v>%s</v></c>' % (ref, repr(v)))
            else:
                cells.append('<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>' % (ref, esc(v)))
        out.append('<row r="%d">%s</row>' % (i, "".join(cells)))
    out.append("</sheetData></worksheet>")
    return "".join(out)


def write_xlsx(name, sheets):
    """sheets: [(title, rows)]; a fixed date in the zip, so the file is the same on every run."""
    names = [t for t, _ in sheets]
    files = {
        "[Content_Types].xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
        '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>'
        '<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>'
        '<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>'
        + "".join('<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>' % (i + 1) for i in range(len(names)))
        + "</Types>",
        "_rels/.rels": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
        '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>',
        "xl/workbook.xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" '
        'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>'
        + "".join('<sheet name="%s" sheetId="%d" r:id="rId%d"/>' % (esc(n), i + 1, i + 1) for i, n in enumerate(names)) + "</sheets></workbook>",
        "xl/_rels/workbook.xml.rels": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
        + "".join('<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>' % (i + 1, i + 1) for i in range(len(names)))
        + '<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>' % (len(names) + 1),
        "xl/styles.xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
        '<fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="1"><fill><patternFill patternType="none"/></fill></fills>'
        '<borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs>'
        '<cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14" applyNumberFormat="1"/></cellXfs></styleSheet>',
    }
    for i, (_, rows) in enumerate(sheets):
        files["xl/worksheets/sheet%d.xml" % (i + 1)] = sheet_xml(rows)
    with zipfile.ZipFile(os.path.join(OUT, name), "w", zipfile.ZIP_DEFLATED) as z:
        for n in sorted(files):
            info = zipfile.ZipInfo(n, date_time=(2031, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, files[n])


HINWEIS_SHEET = ("Hinweis", [[NOTE]])


def portfolio_csv(name, rows):
    write_csv(name, ["Kreditnr", "Kreditnehmer", "Branche", "Obligo EUR", "Sicherheitenwert EUR", "Stage", "Zinssatz %", "Filiale"],
              [[r["kreditnr"], r["kreditnehmer"], r["branche"], at_num(r["obligo"]), at_num(r["sicherheitenwert"]), r["stage"],
                at_num(r["zinssatz"], 3).rstrip("0").rstrip(","), r["filiale"]] for r in rows])


def records():
    """The canonical records (clean values) of every file: what the checks compute from."""
    umsaetze = []
    seen = set()
    for nr, d, iban, betrag, text in UMSAETZE:
        if nr in seen:
            continue
        seen.add(nr)
        umsaetze.append({"buchungsnr": nr, "datum": parse_raw_date(d), "iban": iban.replace(" ", "").upper(),
                         "betrag": parse_raw_amount(betrag), "text": text, "iban_gueltig": iban_valid(iban)})
    return {
        "hinweis": NOTE, "marke": MARK, "stichtag": STICHTAG, "bank": "Bergsee Privatbank AG (erfunden)",
        "kreditantraege": [dict(zip(("antragsnr", "kunde", "branche", "betrag", "laufzeit_monate", "status", "eingang", "rating", "berater"), r)) for r in ANTRAEGE],
        "kreditportfolio": portfolio(), "kreditportfolio_neu": portfolio(v2=True),
        "covenants": [dict(zip(("kreditnr", "kreditnehmer", "dscr", "verschuldungsgrad", "ek_quote"), r)) for r in COVENANTS],
        "covenant_grenzen": COVENANT_LIMITS,
        "kyc": [dict(zip(("fallnr", "kunde", "geburtsdatum", "iban", "land", "pep", "hochrisikoland", "bargeld_12m", "ausland_12m"),
                         (r[0], r[1], r[2], iban_at(r[3]), r[4], r[5], r[6], r[7], r[8]))) for r in KYC],
        "kyc_regeln": KYC_RULES,
        "beschwerden": [dict(zip(("nr", "eingang", "kanal", "kategorie", "status", "erledigt"), r)) for r in BESCHWERDEN],
        "beschwerde_frist_tage": BESCHWERDE_FRIST_TAGE,
        "filialen": [dict(zip(("filiale", "ziel", "ist", "neukunden", "mitarbeitende"), r)) for r in FILIALEN],
        "kunden": [dict(zip(("kundennr", "name", "segment", "berater", "geburtsdatum"), r)) for r in KUNDEN],
        "konten": [{"kundennr": k, "iban": iban_at(n), "art": a, "saldo": s} for k, n, a, s in KONTEN],
        "depot": [{"depot": d, "kundennr": k, "isin": isin_qz(c), "bezeichnung": b, "stueck": st, "einstandskurs": e, "kurs": ku}
                  for d, k, c, b, st, e, ku in DEPOT],
        "antraege_kunden": {k: [dict(zip(("antragsnr", "zweck", "betrag", "status"), x)) for x in v] for k, v in ANTRAEGE_KUNDEN.items()},
        "zinsen": [dict(zip(("kreditnr", "betrag", "zinssatz", "von", "bis"), r)) for r in ZINSEN],
        "umsaetze": umsaetze, "umsaetze_zeilen_roh": len(UMSAETZE),
        "sicherheiten": [{"kreditnr": k, "sicherheit": s, "kreditbetrag": raw_num(b), "marktwert": raw_num(m), "bewertet": d}
                         for k, s, b, m, d in SICHERHEITEN],
    }


def main():
    os.makedirs(OUT, exist_ok=True)
    rec = records()
    # credit applications: a clean workbook with Excel dates
    write_xlsx("ABN-AN_Kreditantraege.xlsx", [("Anträge", [["Antragsnr", "Kunde", "Branche", "Betrag EUR", "Laufzeit Monate", "Status", "Eingang", "Rating", "Berater"]]
                                               + [[r[0], r[1], r[2], r[3], r[4], r[5], Date(r[6]), r[7], r[8]] for r in ANTRAEGE]), HINWEIS_SHEET])
    portfolio_csv("ABN-AN_Kreditportfolio.csv", rec["kreditportfolio"])
    portfolio_csv("ABN-AN_Kreditportfolio_neu.csv", rec["kreditportfolio_neu"])
    write_xlsx("ABN-AN_Covenants.xlsx", [("Covenants Q1 2031", [["Kreditnr", "Kreditnehmer", "DSCR", "Verschuldungsgrad (Nettofinanzverbindlichkeiten/EBITDA)", "EK-Quote %"]]
                                          + [list(r) for r in COVENANTS] + [[], ["Grenzen laut Kreditvertrag: DSCR mindestens 1,20; Verschuldungsgrad höchstens 3,50; EK-Quote mindestens 25 %"]]),
                                         HINWEIS_SHEET])
    write_csv("ABN-AN_KYC-Faelle.csv", ["Fallnr", "Kunde", "Geburtsdatum", "IBAN", "Wohnsitzland", "PEP", "Hochrisikoland", "Bargeld 12 Monate EUR", "Auslandsüberweisungen 12 Monate EUR"],
              [[k["fallnr"], k["kunde"], at_date(k["geburtsdatum"]), k["iban"], k["land"], k["pep"], k["hochrisikoland"], at_num(k["bargeld_12m"]), at_num(k["ausland_12m"])] for k in rec["kyc"]])
    write_csv("ABN-AN_Beschwerden.csv", ["Beschwerdenr", "Eingang", "Kanal", "Kategorie", "Status", "Erledigt am"],
              [[b[0], at_date(b[1]), b[2], b[3], b[4], at_date(b[5]) if b[5] else ""] for b in BESCHWERDEN])
    write_xlsx("ABN-AN_Filialen-Q1-2031.xlsx", [("Q1 2031", [["Filiale", "Ziel Neugeschäft EUR", "Ist Neugeschäft EUR", "Neukunden", "Mitarbeitende"]] + [list(r) for r in FILIALEN]), HINWEIS_SHEET])
    write_csv("ABN-AN_Kunden.csv", ["Kundennr", "Name", "Segment", "Berater", "Geburtsdatum"], [[k[0], k[1], k[2], k[3], at_date(k[4])] for k in KUNDEN])
    write_csv("ABN-AN_Konten.csv", ["Kundennr", "IBAN", "Kontoart", "Saldo EUR"], [[k["kundennr"], k["iban"], k["art"], at_num(k["saldo"])] for k in rec["konten"]])
    write_csv("ABN-AN_Depot.csv", ["Depot", "Kundennr", "ISIN", "Bezeichnung", "Stück", "Einstandskurs EUR", "Kurs EUR"],
              [[d["depot"], d["kundennr"], d["isin"], d["bezeichnung"], d["stueck"], at_num(d["einstandskurs"]), at_num(d["kurs"])] for d in rec["depot"]])
    write_csv("ABN-AN_Kreditantraege-Kunden.csv", ["Kundennr", "Antragsnr", "Zweck", "Betrag EUR", "Status"],
              [[k, a["antragsnr"], a["zweck"], at_num(a["betrag"]), a["status"]] for k, v in rec["antraege_kunden"].items() for a in v])
    write_csv("ABN-AN_Zinsperioden.csv", ["Kreditnr", "Betrag EUR", "Zinssatz % p.a.", "Von", "Bis"],
              [[z[0], at_num(z[1]), at_num(z[2], 3).rstrip("0").rstrip(","), at_date(z[3]), at_date(z[4])] for z in ZINSEN])
    # the messy export: BOM, a comment line, a blank line, mixed formats, a duplicate, a trailing separator
    buf = io.StringIO()
    buf.write("# Umsatzexport Girokonto – " + NOTE + "\n")
    buf.write("Buchungsnr;Datum;IBAN Gegenkonto;Betrag;Buchungstext;\n")
    for i, (nr, d, iban, betrag, text) in enumerate(UMSAETZE):
        if i == 6:
            buf.write("\n")
        buf.write("%s;%s;%s;%s;%s;\n" % (nr, d, iban, '"%s"' % betrag if "," in betrag else betrag, text))
    with open(os.path.join(OUT, "ABN-AN_Umsaetze-roh.csv"), "w", encoding="utf-8-sig", newline="") as f:
        f.write(buf.getvalue())
    # the messy collateral list: a title row, an empty row, text amounts, Excel dates beside text dates, a total row
    rows = [["Sicherheitenspiegel Q1/2031 – Bergsee Privatbank AG (erfunden)"], [],
            ["Kreditnr", "Art der Sicherheit", "Kreditbetrag", "Marktwert", "Bewertet am"]]
    for k, s, b, m, d in SICHERHEITEN:
        rows.append([k, s, b, m, Date(d) if "-" in d else d])
    rows.append(["Summe", "", sum(raw_num(x[2]) for x in SICHERHEITEN), sum(raw_num(x[3]) for x in SICHERHEITEN), ""])
    write_xlsx("ABN-AN_Sicherheiten-roh.xlsx", [("Sicherheiten", rows), HINWEIS_SHEET])
    with open(os.path.join(OUT, "testdaten.json"), "w", encoding="utf-8") as f:
        json.dump(rec, f, ensure_ascii=False, indent=1)
        f.write("\n")
    print("daten: %d Dateien" % len(os.listdir(OUT)))


if __name__ == "__main__":
    main()
