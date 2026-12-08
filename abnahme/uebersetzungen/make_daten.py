"""Makes the sample documents of the bank QA (daten/). Run once on a developer's computer; the
files are committed, so the test machines need none of these libraries.

    python make_samples.py      (needs python-docx, openpyxl, python-pptx, reportlab, Pillow, PyMuPDF)

Everything is made up: Musterbank Nord AG, Erika Musterfrau and the account numbers do not exist.
The IBANs are the usual example IBANs with a valid check sum.
"""
import os
import re
import zipfile

import docx
import openpyxl
import pymupdf as fitz
from openpyxl.styles import Alignment, Font
from PIL import Image, ImageDraw, ImageFilter, ImageFont
from pptx import Presentation
from pptx.util import Inches
from reportlab.lib.pagesizes import A4
from reportlab.pdfgen import canvas

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "daten")


def loan_agreement(path):
    d = docx.Document()
    section = d.sections[0]
    section.header.paragraphs[0].text = "Musterbank Nord AG · Darlehensvertrag Nr. DV-2027-00418"
    section.footer.paragraphs[0].text = "Seite 1 · Vertraulich – nur für den Kunden bestimmt"
    d.add_heading("Auszug aus dem Darlehensvertrag", level=1)
    p = d.add_paragraph("Zwischen der ")
    p.add_run("Musterbank Nord AG").bold = True
    p.add_run(" (im Folgenden „Bank“) und dem Darlehensnehmer wird folgender Vertrag geschlossen.")
    d.add_heading("§ 1 Darlehensbetrag und Auszahlung", level=2)
    d.add_paragraph("Die Bank gewährt ein Darlehen über EUR 250.000,00, auszahlbar bis zum 31.03.2027.", style="List Number")
    p = d.add_paragraph("Die Auszahlung erfolgt auf das Konto mit der IBAN DE89 3704 0044 0532 0130 00, ", style="List Number")
    p.add_run("sofern alle Auszahlungsvoraussetzungen erfüllt sind").italic = True
    p.add_run(".")
    d.add_heading("§ 2 Zinsen und Konditionen", level=2)
    p = d.add_paragraph("Der Sollzins beträgt ")
    p.add_run("3,85 % p.a.").bold = True
    p.add_run(" und ist bis zum Ende der Zinsbindung fest vereinbart.")
    t = d.add_table(rows=4, cols=2)
    t.style = "Table Grid"
    for row, (a, b) in zip(t.rows, [("Kondition", "Wert"), ("Sollzins (gebunden)", "3,85 % p.a."),
                                    ("Effektiver Jahreszins", "3,92 % p.a."), ("Zinsbindung", "10 Jahre, bis 31.03.2037")]):
        row.cells[0].text, row.cells[1].text = a, b
    d.add_heading("§ 3 Kündigung", level=2)
    d.add_paragraph("Der Darlehensnehmer kann das Darlehen nach Ablauf der Zinsbindung mit einer Kündigungsfrist von drei Monaten kündigen.",
                    style="List Number")
    d.add_paragraph("Das gesetzliche Kündigungsrecht nach § 489 BGB bleibt unberührt.", style="List Number")
    tmp = path + ".tmp"
    d.save(tmp)
    add_footnote(tmp, path, "Der effektive Jahreszins enthält die Kosten der Kontoführung.", after="Effektiver Jahreszins")
    os.remove(tmp)


SECTIONS = ["Gegenstand des Vertrags", "Kreditrahmen und Inanspruchnahme", "Zinsen und Entgelte", "Sicherheiten", "Auszahlung",
            "Tilgung und Sondertilgung", "Pflichten des Kreditnehmers", "Berichte und Unterlagen", "Kündigung durch die Bank",
            "Kündigung durch den Kreditnehmer", "Verzug", "Abtretung und Aufrechnung", "Datenschutz", "Mitteilungen",
            "Schlussbestimmungen", "Gerichtsstand und anwendbares Recht"]
CLAUSES = [
    "Die Bank stellt dem Kreditnehmer einen Kreditrahmen von EUR {a}.000,00 zur Verfügung, der bis zum {d}.{m}.2028 in Anspruch genommen werden kann.",
    "Der Sollzins beträgt {p},{q} % p.a. und wird am Ende jedes Kalendervierteljahres dem Konto mit der IBAN DE89 3704 0044 0532 0130 00 belastet.",
    "Für jede Inanspruchnahme über EUR {b}.000,00 hinaus benötigt die Bank eine schriftliche Anfrage mindestens {n} Bankarbeitstage im Voraus.",
    "Der Kreditnehmer legt der Bank bis zum {d}.{m}.2027 den geprüften Jahresabschluss sowie eine aktuelle Liquiditätsplanung für {n} Monate vor.",
    "Als Sicherheit dient eine Grundschuld über EUR {a}0.000,00 auf dem Grundstück Beispielweg {n} in 20095 Hamburg, eingetragen im Grundbuch.",
    "Sondertilgungen sind einmal im Jahr bis zu {n}0 % des ursprünglichen Betrags ohne Vorfälligkeitsentschädigung zulässig.",
    "Gerät der Kreditnehmer mit einer Zahlung mehr als {n} Wochen in Verzug, kann die Bank den gesamten offenen Betrag sofort fällig stellen.",
    "Die Bereitstellungsprovision beträgt 0,{q} % pro Monat auf den nicht in Anspruch genommenen Teil des Kreditrahmens ab dem {d}.{m}.2027.",
    "Änderungen der Vermögensverhältnisse, insbesondere neue Verbindlichkeiten über EUR {b}0.000,00, teilt der Kreditnehmer der Bank unverzüglich mit.",
    "Die Bank darf die Sicherheiten freigeben, sobald ihr realisierbarer Wert die gesicherten Forderungen um mehr als {n}0 % übersteigt.",
]


def long_contract(path):
    """A made-up framework credit agreement of about 5,000 words: long enough that translating it
    with Canto 4 takes clearly more than 30 seconds (gui-laeuft, gui-abbrechen look at a running job)."""
    d = docx.Document()
    d.sections[0].header.paragraphs[0].text = "Musterbank Nord AG · Rahmenkreditvertrag Nr. RK-2027-00731"
    d.sections[0].footer.paragraphs[0].text = "Vertraulich – nur für den Kunden bestimmt"
    d.add_heading("Rahmenkreditvertrag für Firmenkunden", level=1)
    d.add_paragraph("Zwischen der Musterbank Nord AG und der Nordlicht Handels GmbH wird folgender Rahmenkreditvertrag geschlossen.")
    for i, title in enumerate(SECTIONS, 1):
        d.add_heading("§ %d %s" % (i, title), level=2)
        for k in range(9):
            n = (i * 7 + k * 3) % 9 + 2
            values = {"a": 50 + i * 10 + k, "b": 5 + (i + k) % 20, "d": "%02d" % ((i * 3 + k) % 28 + 1), "m": "%02d" % ((i + k) % 12 + 1),
                      "p": 3 + (i + k) % 6, "q": "%02d" % ((i * 11 + k * 7) % 100), "n": n}
            first = CLAUSES[(i + k) % len(CLAUSES)].format(**values)
            second = CLAUSES[(i * 2 + k + 5) % len(CLAUSES)].format(**dict(values, a=values["a"] + 5, n=n + 1))
            d.add_paragraph("%s Dies gilt für Abschnitt %d.%d dieses Vertrags. %s" % (first, i, k + 1, second), style="List Number")
    d.save(path)


def add_footnote(src, dst, text, after):
    """python-docx has no footnotes: one is put in by hand (footnotes.xml, its relation and type)."""
    W = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
    notes = ('<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
             '<w:footnotes xmlns:w="%s">'
             '<w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote>'
             '<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>'
             '<w:footnote w:id="1"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr>'
             '<w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:footnoteRef/></w:r>'
             '<w:r><w:t xml:space="preserve"> %s</w:t></w:r></w:p></w:footnote></w:footnotes>') % (W, text)
    with zipfile.ZipFile(src) as zin, zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as zout:
        for item in zin.infolist():
            data = zin.read(item.filename)
            if item.filename == "word/document.xml":
                xml = data.decode("utf-8")
                ref = '<w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:footnoteReference w:id="1"/></w:r>'
                xml = re.sub(r"(<w:t>%s</w:t></w:r>)" % re.escape(after), r"\1" + ref, xml, count=1)
                data = xml.encode("utf-8")
            elif item.filename == "word/_rels/document.xml.rels":
                data = data.replace(b"</Relationships>", b'<Relationship Id="rIdFn1" Type="http://schemas.openxmlformats.org/'
                                    b'officeDocument/2006/relationships/footnotes" Target="footnotes.xml"/></Relationships>')
            elif item.filename == "[Content_Types].xml":
                data = data.replace(b"</Types>", b'<Override PartName="/word/footnotes.xml" ContentType="application/'
                                    b'vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/></Types>')
            zout.writestr(item, data)
        zout.writestr("word/footnotes.xml", notes)


def fee_schedule(path):
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = "Kontoführung"
    ws.merge_cells("A1:D1")
    ws["A1"] = "Preis- und Leistungsverzeichnis – Girokonto"
    ws["A1"].font = Font(bold=True, size=14)
    ws["A1"].alignment = Alignment(horizontal="center")
    ws.append(["Leistung", "Preis je Monat", "Monate", "Preis je Jahr"])
    for name, price in [("Kontoführung Girokonto", 4.90), ("Debitkarte (girocard)", 1.00), ("Kreditkarte Gold", 3.50)]:
        r = ws.max_row + 1
        ws.append([name, price, 12, "=B%d*C%d" % (r, r)])
    r = ws.max_row + 1
    ws.append(["Summe", "=SUM(B3:B%d)" % (r - 1), None, "=SUM(D3:D%d)" % (r - 1)])
    for row in ws.iter_rows(min_row=3, max_row=r, min_col=2, max_col=4):
        for c in row:
            if c.column != 3:
                c.number_format = '#,##0.00 "€"'
    ws.column_dimensions["A"].width = 32
    z = wb.create_sheet("Zinsen")
    z.append(["Produkt", "Sollzins p.a.", "Gültig ab"])
    z.append(["Kontokorrentkredit", 0.1125, "01.04.2027"])
    z.append(["Geduldete Überziehung", 0.1325, "01.04.2027"])
    z.append(["Dispositionskredit (Aufschlag)", "=B3-B2", "01.04.2027"])
    for c in ("B2", "B3", "B4"):
        z[c].number_format = "0.00%"
    h = wb.create_sheet("Hinweise")
    h.merge_cells("A1:C1")
    h["A1"] = "Alle Preise verstehen sich inklusive gesetzlicher Umsatzsteuer, soweit diese anfällt."
    h["A3"] = "Stand: 31.03.2027"
    wb.save(path)


def presentation(path):
    prs = Presentation()
    s = prs.slides.add_slide(prs.slide_layouts[0])
    s.shapes.title.text = "Kreditrisiko im Firmenkundengeschäft"
    s.placeholders[1].text = "Quartalsbericht Q1 2027 · Musterbank Nord AG"
    s.notes_slide.notes_text_frame.text = "Begrüßung, Ziel der Sitzung: Freigabe der neuen Limite."
    s = prs.slides.add_slide(prs.slide_layouts[1])
    s.shapes.title.text = "Wichtigste Entwicklungen"
    body = s.placeholders[1].text_frame
    body.text = "Ausfallquote gesunken auf 0,8 %"
    for line in ["Neugeschäft: EUR 12,4 Mio.", "Drei Engagements auf der Beobachtungsliste", "Geldwäscheprüfung ohne Befund"]:
        body.add_paragraph().text = line
    s.notes_slide.notes_text_frame.text = "Die Beobachtungsliste im Detail nur auf Nachfrage erläutern."
    s = prs.slides.add_slide(prs.slide_layouts[5])
    s.shapes.title.text = "Limite nach Ratingklasse"
    rows = [("Ratingklasse", "Limit", "Auslastung"), ("1–3", "EUR 5,0 Mio.", "62 %"), ("4–6", "EUR 2,0 Mio.", "71 %"), ("7–9", "EUR 0,5 Mio.", "38 %")]
    table = s.shapes.add_table(len(rows), 3, Inches(0.8), Inches(1.8), Inches(8), Inches(2.4)).table
    for i, row in enumerate(rows):
        for k, value in enumerate(row):
            table.cell(i, k).text = value
    s.notes_slide.notes_text_frame.text = "Auslastung zum Stichtag 31.03.2027."
    prs.save(path)


def letter_pdf(path):
    c = canvas.Canvas(path, pagesize=A4)
    w, h = A4
    c.setFillColorRGB(0.05, 0.2, 0.45)
    c.rect(0, h - 70, w, 70, fill=1, stroke=0)
    c.setFillColorRGB(1, 1, 1)
    c.setFont("Helvetica-Bold", 20)
    c.drawString(50, h - 45, "Musterbank Nord AG")
    c.setFont("Helvetica", 9)
    c.drawString(50, h - 60, "Beispielallee 1 · 20095 Hamburg · BIC MUSTDEHHXXX")
    c.setFillColorRGB(0, 0, 0)
    c.setFont("Times-Roman", 11)
    y = h - 130
    for line in ["Frau Erika Musterfrau", "Beispielweg 12", "20095 Hamburg"]:
        c.drawString(50, y, line)
        y -= 14
    c.drawString(400, h - 130, "Hamburg, 15.02.2027")
    y -= 30
    c.setFont("Helvetica-Bold", 12)
    c.drawString(50, y, "Bestätigung Ihres Dauerauftrags")
    y -= 24
    c.setFont("Times-Roman", 11)
    for line in ["Sehr geehrte Frau Musterfrau,",
                 "",
                 "wir bestätigen Ihnen die Einrichtung eines Dauerauftrags über EUR 450,00 monatlich",
                 "zugunsten der IBAN DE02 1203 0000 0000 2020 51, erstmals am 01.03.2027.",
                 "Bitte prüfen Sie die Angaben und melden Sie sich bei Abweichungen innerhalb von zwei Wochen.",
                 "",
                 "Mit freundlichen Grüßen",
                 "Ihre Musterbank Nord AG"]:
        c.drawString(50, y, line)
        y -= 15
    c.setFont("Helvetica-Bold", 10)
    c.drawString(50, y - 10, "Wichtig: Dieser Brief wurde maschinell erstellt und ist ohne Unterschrift gültig.")
    c.save()


def scan(png, pdf):
    font = next((f for f in ["/System/Library/Fonts/Supplemental/Arial.ttf", "C:/Windows/Fonts/arial.ttf",
                             "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"] if os.path.exists(f)))
    big, small = ImageFont.truetype(font, 46), ImageFont.truetype(font, 30)
    img = Image.new("RGB", (1654, 1400), (247, 245, 238))
    d = ImageDraw.Draw(img)
    d.text((110, 80), "Musterbank Nord AG – Antrag auf Kontoeröffnung", font=big, fill=(20, 20, 30))
    y = 220
    for label, value in [("Name des Kontoinhabers:", "Erika Musterfrau"), ("Geburtsdatum:", "14.02.1968"),
                         ("Anschrift:", "Beispielweg 12, 20095 Hamburg"), ("Kundennummer:", "KD-4711-0815"),
                         ("Kontoart:", "Girokonto mit Kontokorrentkredit"), ("Gewünschter Rahmen:", "EUR 5.000,00")]:
        d.text((110, y), label, font=small, fill=(60, 60, 70))
        d.text((620, y), value, font=small, fill=(10, 10, 20))
        d.line((610, y + 40, 1540, y + 40), fill=(150, 150, 150), width=2)
        y += 95
    d.text((110, y + 40), "Ich bestätige, dass ich auf eigene Rechnung handle", font=small, fill=(20, 20, 30))
    d.text((110, y + 85), "(wirtschaftlich Berechtigter bin ich selbst).", font=small, fill=(20, 20, 30))
    d.text((110, y + 200), "Ort, Datum: Hamburg, 15.02.2027", font=small, fill=(20, 20, 30))
    img = img.rotate(0.6, expand=False, fillcolor=(247, 245, 238)).filter(ImageFilter.GaussianBlur(0.6))
    img.save(png, optimize=True)
    doc = fitz.open()
    page = doc.new_page(width=595, height=595 * 1400 / 1654)
    page.insert_image(page.rect, filename=png)
    doc.save(pdf, deflate=True)
    doc.close()


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    loan_agreement(os.path.join(OUT, "Darlehensvertrag.docx"))
    long_contract(os.path.join(OUT, "Rahmenvertrag-lang.docx"))
    fee_schedule(os.path.join(OUT, "Preisverzeichnis.xlsx"))
    presentation(os.path.join(OUT, "Kreditrisiko.pptx"))
    letter_pdf(os.path.join(OUT, "Dauerauftrag.pdf"))
    scan(os.path.join(OUT, "Kontoeroeffnung-Scan.png"), os.path.join(OUT, "Kontoeroeffnung-Scan.pdf"))
    for name in sorted(os.listdir(OUT)):
        print(name, os.path.getsize(os.path.join(OUT, name)))
