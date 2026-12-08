"""A scanned form: label and value of one row stay together (bank QA, beta 65 and beta 71)."""
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "skills", "uebersetzen", "scripts"))
import ue_ocr  # noqa: E402


def line(text, x, y, w, h, **more):
    return dict(text=text, x=x, y=y, w=w, h=h, **more)


# Apple Vision's lines of the fictitious form »Kontoeröffnung« (pixels of the 1654 × 1400 scan): the
# value boxes are taller and start higher than their labels, the scan is a little skewed.
VISION = [
    line("Musterbank Nord AG - Antrag auf Kontoeröffnung", 96, 83, 1034, 62),
    line("Name des Kontoinhabers:", 106, 228, 349, 32), line("Geburtsdatum:", 106, 327, 202, 26),
    line("Anschrift:", 106, 420, 132, 29), line("Kundennummer:", 108, 518, 224, 27),
    line("Kontoart:", 110, 613, 121, 27), line("Gewünschter Rahmen:", 111, 706, 308, 26),
    line("Erika Musterfrau", 611, 221, 228, 38), line("14.02.1968", 612, 314, 157, 43),
    line("Beispielweg 12, 20095 Hamburg", 613, 404, 443, 53), line("KD-4711-0815", 615, 504, 200, 41),
    line("Girokonto mit Kontokorrentkredit", 620, 597, 438, 40), line("EUR 5.000,00", 618, 696, 195, 41),
    line("Ich bestätige, dass ich auf eigene Rechnung handle", 108, 830, 698, 46),
    line("(wirtschaftlich Berechtigter bin ich selbst).", 108, 878, 561, 40),
    line("Ort, Datum:", 113, 998, 160, 38), line("Hamburg, 15.02.2027", 278, 994, 290, 40),
]

FORM = ["Musterbank Nord AG - Antrag auf Kontoeröffnung", "Name des Kontoinhabers: Erika Musterfrau",
        "Geburtsdatum: 14.02.1968", "Anschrift: Beispielweg 12, 20095 Hamburg", "Kundennummer: KD-4711-0815",
        "Kontoart: Girokonto mit Kontokorrentkredit", "Gewünschter Rahmen: EUR 5.000,00",
        "Ich bestätige, dass ich auf eigene Rechnung handle (wirtschaftlich Berechtigter bin ich selbst).",
        "Ort, Datum: Hamburg, 15.02.2027"]


def tight(lines):
    """The same lines as Windows.Media.Ocr gives them: boxes around the letters only (about 60 %
    of Vision's height, in its middle), every line in the engine's order of words."""
    out = []
    for l in lines:
        h = round(l["h"] * 0.6)
        out.append(dict(l, y=l["y"] + (l["h"] - h) / 2, h=h, tight=True))
    return out


def texts(lines):
    return [b["text"] for b in ue_ocr.paragraphs(lines)]


class FormRows(unittest.TestCase):
    def test_same_row(self):
        lines = [line("Geburtsdatum:", 10, 100, 120, 20), line("14.02.1968", 300, 102, 100, 20),
                 line("Anschrift:", 10, 140, 90, 20), line("Beispielweg 12", 300, 141, 130, 20)]
        self.assertEqual(texts(lines), ["Geburtsdatum: 14.02.1968", "Anschrift: Beispielweg 12"])

    def test_value_box_higher_than_its_label(self):
        # beta 71: sorted by the top, every value came before its label and stayed alone
        self.assertEqual(texts(VISION), FORM)

    def test_windows_boxes(self):
        self.assertEqual(texts(tight(VISION)), FORM)

    def test_order_does_not_matter(self):
        self.assertEqual(texts(list(reversed(VISION))), FORM)
        self.assertEqual(texts(list(reversed(tight(VISION)))), FORM)

    def test_skewed_row_right_part_higher(self):
        # »Ort, Datum:« alone became »on, Date:«; the value higher by a few pixels on the right
        lines = [line("Ort, Datum:", 113, 1000, 160, 24, tight=True), line("Hamburg, 15.02.2027", 280, 993, 290, 25, tight=True)]
        self.assertEqual(texts(lines), ["Ort, Datum: Hamburg, 15.02.2027"])

    def test_sentence_over_two_lines_keeps_its_bracket(self):
        # tight boxes: 24 px high, 47 px apart – a gap of 23 px between the two lines
        lines = [line("Ich bestätige, dass ich auf eigene Rechnung handle", 108, 840, 698, 24, tight=True),
                 line("(wirtschaftlich Berechtigter bin ich selbst).", 108, 887, 561, 24, tight=True)]
        found = texts(lines)
        self.assertEqual(len(found), 1, found)
        self.assertEqual(found[0].count("("), found[0].count(")"))

    def test_rows_and_paragraphs_stay_apart(self):
        # a form's rows one under the other are not one paragraph, with Vision's boxes or tight ones
        for lines in (VISION, tight(VISION)):
            found = texts(lines)
            self.assertNotIn("Geburtsdatum: 14.02.1968 Anschrift", " | ".join(found))
            self.assertTrue(any(t.startswith("Ort, Datum") for t in found), found)

    def test_two_columns_without_label_stay_apart_in_order(self):
        # text in two columns far apart: not one line, left before right although the right is higher
        lines = [line("Linke Spalte", 100, 205, 200, 30), line("Rechte Spalte", 900, 200, 220, 30)]
        self.assertEqual(texts(lines), ["Linke Spalte", "Rechte Spalte"])

    def test_nothing_is_dropped(self):
        words = " ".join(l["text"] for l in VISION).split()
        self.assertEqual(sorted(" ".join(texts(VISION)).split()), sorted(words))
        self.assertEqual(sorted(" ".join(texts(tight(VISION))).split()), sorted(words))

    def test_soft_hyphens_in_recognised_text(self):
        lines = [line("Kunden­nummer: KD-4711-0815", 10, 10, 400, 20), line("Kredit­", 10, 60, 100, 20),
                 line("rahmen erhöht", 10, 84, 160, 20)]
        self.assertEqual(texts(lines), ["Kundennummer: KD-4711-0815", "Kreditrahmen erhöht"])

    def test_router_markdown(self):
        md = ("Name des Kontoinhabers:\n\nErika Musterfrau\n\nGeburtsdatum:\n\n14.02.1968\n\n"
              "| Name des Kontoinhabers: | Erika Musterfrau |\n|---|---|\n| Geburtsdatum: | 14.02.1968 |")
        self.assertEqual(ue_ocr.markdown_paragraphs(md), ["Name des Kontoinhabers: Erika Musterfrau", "Geburtsdatum: 14.02.1968"])


if __name__ == "__main__":
    unittest.main()
