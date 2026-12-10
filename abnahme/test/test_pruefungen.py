"""The content checks of »Übersetzungen« against what beta 71 let through: run marks in the
document, cells left in German, a new typo, a cut text, the text of a workbook.

    python3 -m unittest discover -s abnahme/test
"""
import json
import os
import shutil
import sys
import tempfile
import unittest
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "lib"))
sys.path.insert(0, os.path.join(ROOT, "uebersetzungen"))
import faelle  # noqa: E402

try:
    import pymupdf  # noqa: F401
    HAVE_PDF = True
except ImportError:  # the system's Python: the PDFs are checked with the area's Python
    HAVE_PDF = False


def cases():
    with open(os.path.join(ROOT, "uebersetzungen", "faelle.json"), encoding="utf-8") as f:
        return {c["id"]: c for c in json.load(f)["faelle"]}


class Checks(unittest.TestCase):
    def test_run_marks_left_in_the_result(self):
        self.assertEqual(faelle.leftover_marks("Der Sollzins", "[1]The debit rate[/1][2] is[/2]"), ["[1]", "[/1]", "[2]", "[/2]"])
        self.assertEqual(faelle.leftover_marks("x", "⟦1⟧a⟦/1⟧"), ["⟦1⟧", "⟦/1⟧"])
        self.assertEqual(faelle.leftover_marks("Fußnote [1]", "footnote [1]"), [], "what the source has may stay")
        ok, note = faelle.check_text("Der Sollzins", "[1]The debit interest rate[/1]", "en")
        self.assertFalse(ok)
        self.assertIn("Marken übrig", note)

    def test_cut_text_and_new_typos(self):
        self.assertTrue(faelle.new_ellipses("Ab dem Stichtag beträgt", "From the key date the rate is [...]"))
        self.assertFalse(faelle.new_ellipses("Liste [...]", "list [...]"))
        source = "hallo herr beispiel, sorry … nochmal sorry!! gruß aus der filiale"
        self.assertEqual(faelle.new_typos(source, "Sehr geehrter Herr Beispiel, Nochmalmals bitten wir um Entschuldigung."), ["Nochmalmals"])
        self.assertEqual(faelle.new_typos("", "We are pleased to inform you that the debit interest rate will be adjusted."), [])
        self.assertEqual(faelle.new_typos("", "Die Unterlagen wurden entgegengenommen und geprüft."), [])
        ok, note = faelle.check_text(source, "Sehr geehrter Herr Beispiel, Nochmalmals Entschuldigung.", "de")
        self.assertIn("neue Tippfehler: Nochmalmals", note)

    def test_empty_brackets_left_in_the_result(self):
        # beta 89, win-test cases 22 and 45: »[]3,85 % p.a.[ ]« passed every check
        self.assertEqual(faelle.new_empty_brackets("beträgt 3,85 % p.a. und",
                                                   "amounts to []3,85 % p.a.[ ] and"), ["[]", "[ ]"])
        for rest in ("[/]", "⟦⟧", "【 】"):
            self.assertTrue(faelle.new_empty_brackets("3,85 %", rest + "3,85 %"), rest)
        self.assertEqual(faelle.new_empty_brackets("Kästchen [ ] ankreuzen", "tick the box [ ]"), [],
                         "what the source has may stay")
        self.assertEqual(faelle.new_empty_brackets("Liste [...]", "list [...]"), [])
        ok, note = faelle.check_text("Der Sollzins beträgt 3,85 % p.a.", "The debit rate is []3,85 % p.a.[ ]", "en")
        self.assertFalse(ok)
        self.assertIn("Klammerreste im Ergebnis", note)

    def test_audio_case_closes_the_microphone_prompt(self):
        last = cases()["gui-audio"]["schritte"][-1]
        self.assertEqual((last.get("klicke"), last.get("optional")), ("Nicht erlauben", True))

    def test_untranslated_phrases(self):
        self.assertEqual(faelle.remnants("Condition Sollzins (gebunden) 3,85 % p.a.", ["Sollzins (gebunden)", "Kondition"]), ["Sollzins (gebunden)"])
        # line breaks and soft hyphens of a PDF do not hide a phrase
        self.assertEqual(faelle.remnants("Place,\nDa­tum: Ort,\n Datum", ["Ort, Datum"]), ["Ort, Datum"])
        ok, note = faelle.check_text("Mit freundlichen Grüßen", "With friendly Grüßen", "en", (), ["Grüße"])
        self.assertFalse(ok)
        self.assertIn("unübersetzt: „Grüße“", note)

    def test_every_document_and_text_case_names_its_phrases(self):
        all_ = cases()
        for cid, c in all_.items():
            args = c.get("args") or {}
            if c["code"] in ("c_text", "c_document", "c_cloud_all", "c_cloud_doc") or c.get("pruefe") in ("p_text", "p_document", "p_cloud"):
                self.assertTrue(c.get("reste"), cid + ": no »reste«")
                for phrase in c["reste"]:
                    source = ""
                    if args.get("text"):
                        source = next(t["text"] for t in faelle.CASES["text"] if t["fall"] == args["text"])
                    elif args.get("dokument") or c["code"] == "c_cloud_doc":
                        doc = args.get("dokument") or faelle.CASES["cloud"]["dokument"]
                        if "Scan" in doc:
                            continue  # a picture: its text comes from the recognition of the device
                        if doc.endswith(".pdf") and not HAVE_PDF:
                            continue
                        source = faelle.structure(os.path.join(faelle.DOCS, doc))[1]
                    else:
                        source = faelle.CASES["cloud"]["text"]
                    self.assertTrue(faelle.remnants(source, [phrase]), "%s: „%s“ is not in its source" % (cid, phrase))

    def test_gui_cases_that_were_invalid(self):
        all_ = cases()
        plain = all_["gui-cloud-klartext"]
        self.assertEqual(plain["args"]["klartext"], "Max Beispiel", "the bank's name is never a finding")
        self.assertIn("Max Beispiel", faelle.CASES["persoenlich"])
        self.assertIn({"pii_antwort": "Klartext", "wert": "Max Beispiel"}, plain["schritte"])
        for cid in ("gui-laeuft", "gui-abbrechen"):
            doc = all_[cid]["args"]["dokument"]
            path = os.path.join(faelle.DOCS, doc)
            words = len(faelle.structure(path)[1].split())
            self.assertGreater(words, 4000, cid + ": the job must run clearly longer than 30 s")


class Workbook(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_xlsx_text_has_sheet_names_and_inline_strings(self):
        _, text = faelle.structure(os.path.join(faelle.DOCS, "Preisverzeichnis.xlsx"))
        for want in ("Kontoführung", "Zinsen", "Hinweise", "Geduldete Überziehung", "Stand: 31.03.2027"):
            self.assertIn(want, text)
        path = os.path.join(self.dir, "inline.xlsx")
        with zipfile.ZipFile(path, "w") as z:
            z.writestr("xl/workbook.xml", '<workbook><sheets><sheet name="Fees &amp; Charges" sheetId="1" r:id="rId1"/></sheets></workbook>')
            z.writestr("xl/worksheets/sheet1.xml", '<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Sollzins (gebunden)</t></is></c>'
                       '<c r="B1"><v>0.1125</v></c></row></sheetData></worksheet>')
        counts, text = faelle.structure(path)
        self.assertEqual(counts["Blätter"], 1)
        self.assertIn("Fees & Charges", text)
        self.assertIn("Sollzins (gebunden)", text)
        self.assertEqual(faelle.remnants(text, ["Sollzins (gebunden)"]), ["Sollzins (gebunden)"])


class GermanInOtherLanguage(unittest.TestCase):
    def test_german_forms_in_english_fail(self):
        ok, note = faelle.check_text("Der Zins steigt.", "Sehr geehrter Herr,\nthe rate rises.\nMit freundlichen Grüßen", "en")
        self.assertFalse(ok)
        self.assertIn("deutsch im Ergebnis", note)
        ok, note = faelle.check_text("Sie erhalten 11,25 %.", "Dear Sie, you get 11,25 %.", "en")
        self.assertFalse(ok)
        ok, note = faelle.check_text("Vielen Dank.", "Vielen Dank für Ihre Nachricht.", "de")
        self.assertNotIn("deutsch im Ergebnis", note)


class FailedJob(unittest.TestCase):
    """beta 77: a rejected answer (kind »pruefung«) broke the report with KeyError and hid the
    job's own message."""

    def test_rejections_are_not_the_failure(self):
        job = {"error": "Zahlen, Namen oder feste Begriffe nicht unverändert übernommen",
               "diag": [{"kind": "pruefung", "what": "wörtlich", "error": "verworfen: ein Wert fehlt"}]}
        part, line = faelle.classify(job)
        self.assertIn("nicht unverändert", line)

    def test_unknown_kind(self):
        part, line = faelle.classify({"diag": [{"kind": "neu", "what": "x", "error": "kaputt"}]})
        self.assertEqual(part, "app")


class ModelTakenOver(unittest.TestCase):
    def test_canto_counts_for_apple_only_with_its_note(self):
        note = "Apple konnte den Text nicht sicher übersetzen; übersetzt hat Canto 4."
        self.assertTrue(faelle._model_ok("apple", {"model": "apple-fm-system"}))
        self.assertTrue(faelle._model_ok("apple", {"model": "canto-4", "note": note}))
        self.assertFalse(faelle._model_ok("apple", {"model": "canto-4"}))
        self.assertFalse(faelle._model_ok("canto-4", {"model": "apple-translate", "note": note}))


if __name__ == "__main__":
    unittest.main()


class DoubleSpaces(unittest.TestCase):
    """win-test beta 94, case 28: »amounts to  3,85 % p.a.  and« – a space kept on both sides of
    a formatted run. Counted with the runs of a paragraph joined as they are."""

    def docx(self, runs):
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        path = os.path.join(d, "x.docx")
        body = "".join('<w:r><w:t xml:space="preserve">%s</w:t></w:r>' % r for r in runs)
        with zipfile.ZipFile(path, "w") as z:
            z.writestr("word/document.xml", '<w:document><w:body><w:p><w:pPr/>%s</w:p></w:body></w:document>' % body)
        return path

    def test_double_space_where_runs_meet(self):
        src = self.docx(["Der Zins beträgt ", "3,85 % p.a.", " und ist fest."])
        bad = self.docx(["The rate amounts to ", " 3,85 % p.a. ", " and is fixed."])
        good = self.docx(["The rate amounts to ", "3,85 % p.a. ", "and is fixed."])
        self.assertEqual(len(faelle.double_spaces(src, bad)), 2)
        self.assertEqual(faelle.double_spaces(src, good), [])

    def test_an_original_with_double_spaces_is_not_checked(self):
        src = self.docx(["Zins:  3,85 %"])
        self.assertEqual(faelle.double_spaces(src, self.docx(["Rate:  3,85 %"])), [])
