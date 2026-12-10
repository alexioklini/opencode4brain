"""Makes the two documents of the area that are not Markdown (daten/). Run once on a developer's
computer; the files are committed, so the test machines need none of these libraries.

    python make_daten.py      (needs PyMuPDF, python-docx and openpyxl)

Everything is made up: the Musterbank Nord AG, the Filiale Seebrück and its numbers do not exist.
"""
import os

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "daten")

PDF_LINES = [
    "Notfallplan Filiale Seebrück (erfunden)",
    "",
    "Bei einem Stromausfall schließt die Filiale nach 20 Minuten.",
    "Die Notfallkennziffer der Filiale Seebrück lautet 4471-K.",
    "Sammelpunkt ist der Parkplatz am Hafenamt.",
]

DOCX_PARAGRAPHS = [
    ("Sparplan Möwe Junior (erfunden)", "Heading 1"),
    ("Der Sparplan Möwe Junior ist ein erfundenes Produkt der Musterbank Nord AG.", None),
    ("Die Mindestrate beträgt EUR 15,00 im Monat, der Bonuszins 0,65 Prozent.", None),
    ("Kündigen lässt er sich mit einer Frist von 9 Wochen.", None),
]


CONDITIONS = [("Laufzeit", "Zinssatz p. a.", "Mindestanlage"),
              ("6 Monate", "1,40 %", "EUR 2.500,00"),
              ("12 Monate", "1,85 %", "EUR 2.500,00"),
              ("24 Monate", "2,15 %", "EUR 5.000,00"),
              ("36 Monate", "2,30 %", "EUR 5.000,00")]

PRICES = [("Konto", "Kontoführung im Monat", "Karte im Jahr"),
          ("Konto Basis", "EUR 5,90", "EUR 12,00"),
          ("Konto Komfort", "EUR 8,50", "EUR 0,00")]

LETTER = [
    ("Musterbank Nord AG · Filiale Seebrück", None),
    ("Sehr geehrte Frau Musterkundin,", None),
    ("gerne bestätigen wir Ihren Beratungstermin am 12. März 2027 um 10:00 Uhr in der Filiale Seebrück.", None),
    ("Bitte bringen Sie Ihren Ausweis und die letzten drei Gehaltsnachweise mit.", None),
    ("Mit freundlichen Grüßen", None),
    ("Ihre Musterbank Nord AG", None),
]


def table(path, title, rows):
    import openpyxl
    book = openpyxl.Workbook()
    sheet = book.active
    sheet.title = title
    for row in rows:
        sheet.append(row)
    book.save(path)


def pdf(path):
    import pymupdf
    doc = pymupdf.open()
    page = doc.new_page()
    y = 72
    for line in PDF_LINES:
        page.insert_text((72, y), line, fontsize=12)
        y += 20
    doc.save(path)


def word(path, paragraphs=DOCX_PARAGRAPHS):
    import docx
    d = docx.Document()
    for text, style in paragraphs:
        d.add_paragraph(text, style=style) if style else d.add_paragraph(text)
    d.save(path)


if __name__ == "__main__":
    pdf(os.path.join(OUT, "filialen", "Notfallplan-Seebrueck.pdf"))
    word(os.path.join(OUT, "produkte", "Sparplan-Moewe-Junior.docx"))
    os.makedirs(os.path.join(OUT, "arbeit"), exist_ok=True)
    table(os.path.join(OUT, "arbeit", "Konditionen-Festgeld.xlsx"), "Festgeld", CONDITIONS)
    table(os.path.join(OUT, "arbeit", "Preisliste-Konten.xlsx"), "Konten", PRICES)
    word(os.path.join(OUT, "arbeit", "Kundenschreiben-Termin.docx"), LETTER)
