"""Writes the invented attachments of the area »mail-kalender« into daten/anhaenge/ – a PDF, an
Excel and two Word files, made with the standard library alone, byte for byte the same on every run.
Every figure is invented; the cases check the answers against ANHANG_WERTE. Run it after a change:

    python3 make_anhaenge.py
"""
import json
import os
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "daten", "anhaenge")

# What the cases expect to find (faelle.py p_anhang, make_faelle.py)
ANHANG_WERTE = {
    "Kreditvertrag-Moewe.pdf": {"kreditsumme": "180.000", "laufzeit_monate": "84", "zinssatz": "3,25", "stichwort": "SILBERMOEWE-19"},
    "Abrechnung-Q1.xlsx": {"betraege": [1250.40, 980.15, 2119.95], "summe": "4.350,50"},
    "Protokoll-Kranich.docx": {"beschluss_bis": "30. April 2031", "stichwort": "SEESCHWALBE"},
    "Agenda-Kreditausschuss.docx": {"stichwort": "KORMORAN-42"},
}

PDF_LINES = [
    "Kreditvertrag (erfunden) [ABN-MK]",
    "Kreditnehmerin: Moewe Fischerei GmbH (erfunden)",
    "Kreditsumme: 180.000 EUR",
    "Laufzeit: 84 Monate",
    "Sollzinssatz: 3,25 % p.a. fest",
    "Tilgung: monatlich, erste Rate am 1. Mai 2031",
    "Aktenzeichen: SILBERMOEWE-19",
]


def pdf(lines):
    """A one-page PDF with plain text (Helvetica), the cross-reference table computed."""
    text = "BT /F1 12 Tf 72 760 Td 16 TL " + " ".join("(%s) '" % l.replace("(", "\\(").replace(")", "\\)") for l in lines) + " ET"
    objects = [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
        "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
        "<< /Length %d >>\nstream\n%s\nendstream" % (len(text), text),
    ]
    out = b"%PDF-1.4\n"
    offsets = []
    for i, body in enumerate(objects, 1):
        offsets.append(len(out))
        out += ("%d 0 obj\n%s\nendobj\n" % (i, body)).encode("latin-1")
    xref = len(out)
    out += ("xref\n0 %d\n0000000000 65535 f \n" % (len(objects) + 1)).encode()
    out += "".join("%010d 00000 n \n" % o for o in offsets).encode()
    out += ("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (len(objects) + 1, xref)).encode()
    return out


def zip_bytes(files):
    """A zip with fixed times (the same bytes on every run)."""
    import io
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as z:
        for name, data in files:
            info = zipfile.ZipInfo(name, date_time=(2031, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, data)
    return buf.getvalue()


def esc(s):
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def xlsx(rows):
    """rows: [[cell, …]], a cell a str (inline string) or a number."""
    def cell(ref, v):
        if isinstance(v, str):
            return '<c r="%s" t="inlineStr"><is><t>%s</t></is></c>' % (ref, esc(v))
        return '<c r="%s"><v>%s</v></c>' % (ref, repr(v))
    sheet = "".join('<row r="%d">%s</row>' % (i, "".join(cell("%s%d" % ("ABC"[j], i), v) for j, v in enumerate(r))) for i, r in enumerate(rows, 1))
    return zip_bytes([
        ("[Content_Types].xml", '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
         '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>'
         '<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>'
         '<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>'),
        ("_rels/.rels", '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
         '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>'),
        ("xl/workbook.xml", '<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" '
         'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Abrechnung" sheetId="1" r:id="rId1"/></sheets></workbook>'),
        ("xl/_rels/workbook.xml.rels", '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
         '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>'),
        ("xl/worksheets/sheet1.xml", '<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
         '<sheetData>%s</sheetData></worksheet>' % sheet),
    ])


def docx(paragraphs):
    body = "".join("<w:p><w:r><w:t xml:space=\"preserve\">%s</w:t></w:r></w:p>" % esc(p) for p in paragraphs)
    return zip_bytes([
        ("[Content_Types].xml", '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
         '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>'
         '<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>'),
        ("_rels/.rels", '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
         '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>'),
        ("word/document.xml", '<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
         '<w:body>%s</w:body></w:document>' % body),
    ])


def files():
    q1 = ANHANG_WERTE["Abrechnung-Q1.xlsx"]["betraege"]
    return {
        "Kreditvertrag-Moewe.pdf": pdf(PDF_LINES),
        "Abrechnung-Q1.xlsx": xlsx([["Monat", "Betrag EUR"], ["Januar 2031", q1[0]], ["Februar 2031", q1[1]], ["März 2031", q1[2]]]),
        "Protokoll-Kranich.docx": docx(["Protokoll Projekt Kranich (erfunden) [ABN-MK]", "Teilnehmende: Greta Sandvik, Abnahme Team",
                                        "Beschluss: Freigabe des Projekts Kranich bis 30. April 2031.", "Stichwort für Rückfragen: SEESCHWALBE"]),
        "Agenda-Kreditausschuss.docx": docx(["Tagesordnung Kreditausschuss (erfunden) [ABN-MK]", "1. Begrüßung",
                                             "2. Kreditantrag KORMORAN-42", "3. Verschiedenes"]),
    }


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    for name, data in files().items():
        with open(os.path.join(OUT, name), "wb") as f:
            f.write(data)
    with open(os.path.join(OUT, "werte.json"), "w", encoding="utf-8") as f:
        json.dump(ANHANG_WERTE, f, ensure_ascii=False, indent=1)
        f.write("\n")
    print(len(files()))
