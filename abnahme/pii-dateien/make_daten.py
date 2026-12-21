"""Writes the invented files of daten/ (needs PyMuPDF, python-docx, openpyxl, python-pptx):
pii-test.pdf, pii-bild.png, kundenblatt.docx, kundenliste.xlsx, kundenfall.pptx – each with the same
invented customer »Hermine Quastenberg«, IBAN »DE89 3704 0044 0532 0130 00« (the well-known example
IBAN) and phone »+49 30 5550 1234«.

    python make_daten.py
"""
import os

import docx
import openpyxl
import pptx
import pymupdf

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "daten")
NAME, IBAN, TEL = "Hermine Quastenberg", "DE89 3704 0044 0532 0130 00", "+49 30 5550 1234"
LINES = ["Kundenblatt (frei erfunden, Testdaten)", "Kundin: " + NAME, "IBAN: " + IBAN, "Telefon: " + TEL,
         "Anliegen: Rückruf wegen Dauerauftrag über 120,00 Euro am Monatsersten."]


def main():
    os.makedirs(OUT, exist_ok=True)
    doc = pymupdf.open()
    doc.new_page().insert_text((72, 90), "\n".join(LINES[:1] + [""] + LINES[1:4] + [""] + LINES[4:]), fontsize=12)
    doc.save(os.path.join(OUT, "pii-test.pdf"))
    pic = pymupdf.open()
    pic.new_page(width=520, height=200).insert_text((20, 40), "\n".join(LINES[1:4]), fontsize=16)
    pic[0].get_pixmap(dpi=110).save(os.path.join(OUT, "pii-bild.png"))
    d = docx.Document()
    for line in LINES:
        d.add_paragraph(line)
    d.save(os.path.join(OUT, "kundenblatt.docx"))
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = "Kunden"
    ws.append(["Name", "IBAN", "Telefon", "Anliegen"])
    ws.append([NAME, IBAN, TEL, "Rückruf Dauerauftrag 120,00 Euro"])
    wb.save(os.path.join(OUT, "kundenliste.xlsx"))
    p = pptx.Presentation()
    s = p.slides.add_slide(p.slide_layouts[1])
    s.shapes.title.text = "Kundenfall (erfunden)"
    s.placeholders[1].text = "\n".join(LINES[1:])
    p.save(os.path.join(OUT, "kundenfall.pptx"))


if __name__ == "__main__":
    main()
