"""A scanned form: label and value of one row stay together (bank QA, beta 65)."""
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "skills", "uebersetzen", "scripts"))
import ue_ocr  # noqa: E402


class FormRows(unittest.TestCase):
    def test_same_row(self):
        lines = [dict(text="Geburtsdatum:", x=10, y=100, w=120, h=20), dict(text="14.02.1968", x=300, y=102, w=100, h=20),
                 dict(text="Anschrift:", x=10, y=140, w=90, h=20), dict(text="Beispielweg 12", x=300, y=141, w=130, h=20)]
        self.assertEqual([b["text"] for b in ue_ocr.paragraphs(lines)], ["Geburtsdatum: 14.02.1968", "Anschrift: Beispielweg 12"])

    def test_router_markdown(self):
        md = ("Name des Kontoinhabers:\n\nErika Musterfrau\n\nGeburtsdatum:\n\n14.02.1968\n\n"
              "| Name des Kontoinhabers: | Erika Musterfrau |\n|---|---|\n| Geburtsdatum: | 14.02.1968 |")
        self.assertEqual(ue_ocr.markdown_paragraphs(md), ["Name des Kontoinhabers: Erika Musterfrau", "Geburtsdatum: 14.02.1968"])


if __name__ == "__main__":
    unittest.main()
