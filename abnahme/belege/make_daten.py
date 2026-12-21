"""Makes the invented documents of the area »belege« (daten/). Run once on a developer's computer;
the files are committed, so the test machines need none of these libraries.

    python make_daten.py      (needs openpyxl, python-docx and PyMuPDF)

Everything is made up: Musterbank Nord AG, Hans Peter Wimmer and every number. The mistakes are on
purpose (docs/plan-belege-pruefen.md, section 9): planung.xlsx has a fixed wrong sum and shares of
101 %, bericht.docx says 4,53 Mio. where the report says 4,35 Mio., »Montag, 15.12.2026« (a
Tuesday), +12 % for 100 → 110 and »deutlich gestiegen« for −2 %.
"""
import os

import docx
import openpyxl
import pymupdf

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "daten")

# The quarterly report: three pages, hyphenated words at line ends (the check must find »Zins-
# ergebnis« as one word), the invented person on page 2, the revenue on page 2.
PAGES = [
    ["Musterbank Nord AG", "Quartalsbericht Q3 2026", "",
     "Der Bericht fasst das dritte Quartal 2026 zusammen. Alle Angaben in Euro, soweit",
     "nicht anders genannt. Grundlage sind die Zahlen der Finanzabteilung vom 6. Oktober",
     "2026."],
    ["1. Ergebnis", "",
     "Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro, nach 3,90 Mio. Euro im",
     "Vorjahresquartal. Das Zins-",
     "ergebnis lag bei 1.250 Tsd. Euro, das Provisionsergebnis bei 480 Tsd. Euro.",
     "Die Kosten der Refinanzierung stiegen deutlich an.", "",
     "Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.",
     "Die Filiale Graz beschäftigt 14 Mitarbeitende; ein Abbau von Stellen ist nicht vorgesehen."],
    ["2. Ausblick", "",
     "Die nächste Prüfung durch die Revision findet am 15. März 2027 statt.",
     "Für das Vorhaben »Digitale Kreditakte« genehmigte der Vorstand ein Budget von 250.000",
     "Euro. Projektstart ist der 1. März 2027."],
]


def report(path):
    doc = pymupdf.open()
    for lines in PAGES:
        page = doc.new_page()
        y = 72
        for line in lines:
            page.insert_text((72, y), line, fontsize=11, fontname="helv")
            y += 18
    doc.save(path)


def planning(path):
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = "Planung 2027"
    ws.append(["Posten", "Betrag (Tsd. €)", "Anteil"])
    rows = [("Personal", 1200, 0.48), ("Miete", 300, 0.12), ("IT", 450, 0.18), ("Reisen", 150, 0.06), ("Sonstiges", 400, 0.17)]
    for row in rows:
        ws.append(list(row))
    ws.append(["Summe", 2600, "=SUM(C2:C6)"])   # 2.500 is right; the shares add up to 101 %
    for r in range(2, 8):
        ws.cell(r, 3).number_format = "0%"
    wb.save(path)


def text_report(path):
    d = docx.Document()
    d.add_heading("Bericht an den Vorstand – Q3 2026", 1)
    d.add_paragraph("Im dritten Quartal stieg der Umsatz auf 4,53 Mio. Euro. Die Sitzung des Vorstands ist am "
                    "Montag, 15.12.2026.")
    d.add_paragraph("Die Zahl der Neukunden stieg von 100 auf 110 (+12 %). Das Einlagenvolumen ist deutlich "
                    "gestiegen: von 820 Mio. Euro auf 804 Mio. Euro.")
    t = d.add_table(rows=4, cols=2)
    for r, (a, b) in enumerate([("Posten", "Betrag"), ("Zinsergebnis", "1.250"), ("Provisionsergebnis", "480"), ("Summe", "1.830")]):
        t.cell(r, 0).text, t.cell(r, 1).text = a, b
    d.save(path)


NOTE = """# Notiz zur Sitzung

- Umsatz Q3 laut Quartalsbericht: 4,35 Mio. Euro
- Ansprechpartner Finanzen: Hans Peter Wimmer
- Nächste Revision: 15. März 2027
"""


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    report(os.path.join(OUT, "quartalsbericht.pdf"))
    planning(os.path.join(OUT, "planung.xlsx"))
    text_report(os.path.join(OUT, "bericht.docx"))
    with open(os.path.join(OUT, "notiz.md"), "w", encoding="utf-8") as f:
        f.write(NOTE)
    print(sorted(os.listdir(OUT)))
