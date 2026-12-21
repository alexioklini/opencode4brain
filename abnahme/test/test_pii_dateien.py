"""Self-tests of the area »pii-dateien« without the app: the cases fit the driver (files attached
through »+« before the message, the picture's question answered before the answer is waited for), the
short list holds all five, the invented files carry the three values, and the checks judge the chat's
PII findings (found and masked), the answer and the stored files – never writing a value."""
import contextlib
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, os.path.join(ROOT, "lib"))
import runner  # noqa: E402

CASES, F = runner.load_area("pii-dateien")
BY_ID = {c["id"]: c for c in CASES}
ALL = ["lesen", "anhang", "anhang-office", "bild-nein", "bild-ja"]


def done(text, calls=()):
    parts = [{"type": "tool", "tool": name, "state": {"status": "completed", "input": inp, "output": "", "metadata": {"exit": 0} if name == "bash" else {}}}
             for name, inp in calls]
    msg = {"type": "assistant", "parts": parts + [{"type": "text", "text": text}], "time": {"completed": 1}, "finish": "stop"}
    return {"assistant": [msg], "idle": True}


class App:
    """The app's PII route: the chat's findings as the service lists them."""
    def __init__(self, rows):
        self.rows = rows

    def call(self, method, path, body=None, timeout=60):
        if path == "pii" and body and "/findings" in body["pii"]["path"]:
            return {"status": 200, "body": json.dumps({"findings": self.rows})}
        return {}


def found(masked=True):
    return [{"entity_type": "PERSON", "text": "Hermine Quastenberg", "masked": masked},
            {"entity_type": "IBAN_CODE", "text": "DE89 3704 0044 0532 0130 00", "masked": True},
            {"entity_type": "PHONE_NUMBER", "text": "+49 30 5550 1234", "masked": True}]


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.env = {k: os.environ.get(k) for k in ("XDG_CONFIG_HOME", "ABNAHME_GAST_ORDNER", "ABNAHME_OHNE_BILD")}
        os.environ.update({"XDG_CONFIG_HOME": os.path.join(self.tmp, "cfg"), "ABNAHME_GAST_ORDNER": os.path.join(self.tmp, "abn"), "ABNAHME_OHNE_BILD": "1"})
        self.saved = {k: getattr(F.M, k) for k in ("turns", "messages")}
        self.chats, self.files = {}, []
        F.M.turns = lambda chat: self.chats.get(chat, [])
        F.M.messages = lambda chat: [{"type": "user", "parts": [{"type": "file", "filename": n} for n in self.files]}]

    def tearDown(self):
        for k, v in self.saved.items():
            setattr(F.M, k, v)
        for k, v in self.env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        shutil.rmtree(self.tmp, ignore_errors=True)

    def judge(self, case_id, rows=None):
        rep = runner.Report("pii-dateien", BY_ID[case_id], os.path.join(self.tmp, "aus"))
        with contextlib.redirect_stdout(io.StringIO()):
            out = getattr(F, BY_ID[case_id]["pruefe"])(App(found() if rows is None else rows), rep, BY_ID[case_id], {"chat": "c1"})
        return rep, out


class Cases(Base):
    def test_short_list_is_all_five(self):
        area = runner.areas()["bereiche"]["pii-dateien"]
        self.assertEqual(area["kurz"], ALL)
        self.assertEqual(sorted(BY_ID), sorted(ALL))
        self.assertLessEqual(sum(BY_ID[c]["limit_s"] for c in area["kurz"]), 30 * 60)

    def test_cases_fit_the_driver(self):
        for c in CASES:
            self.assertEqual((c["code"], c["platforms"], c["args"]["modell"]), ("gui", "both", "rhapsody-4.1"), c["id"])
            self.assertTrue(callable(getattr(F, c["pruefe"])), c["id"])
            steps = c["schritte"]
            self.assertIn({"ordner_waehlen": "{arbeit}"}, steps)
            message = next(i for i, s in enumerate(steps) if "nachricht" in s)
            wait = steps.index({"warte_antwort": 1})
            for name in c["args"]["anhaenge"]:
                pick = steps.index({"datei_waehlen": "{arbeit}{sep}" + name})
                self.assertEqual(steps[pick - 1].get("klicke"), "Datei anhängen", c["id"])
                self.assertLess(pick, message, c["id"])
                self.assertIn(name, F.FILES)
            self.assertNotRegex(json.dumps(c, ensure_ascii=False), r"Documents|Downloads|Dokumente")
        self.assertEqual(BY_ID["lesen"]["args"]["anhaenge"], [])
        self.assertEqual(BY_ID["anhang-office"]["args"]["anhaenge"], ["kundenblatt.docx", "kundenliste.xlsx", "kundenfall.pptx"])
        # the picture's question: answered after the message, before its answer is waited for
        for case_id, button in (("bild-nein", "Nicht senden"), ("bild-ja", "Senden")):
            steps = BY_ID[case_id]["schritte"]
            click = next(i for i, s in enumerate(steps) if s.get("klicke") == button)
            ask = next(i for i, s in enumerate(steps) if s.get("warte_auf_text") == "ungeschwärzt")
            message = next(i for i, s in enumerate(steps) if "nachricht" in s)
            self.assertTrue(message < ask < click < steps.index({"warte_antwort": 1}), case_id)

    def test_invented_files_carry_the_three_values(self):
        for name in F.FILES:
            path = os.path.join(F.DOCS, name)
            self.assertTrue(os.path.getsize(path) > 0, name)
            if name.endswith((".docx", ".xlsx", ".pptx")):
                with zipfile.ZipFile(path) as z:
                    xml = " ".join(z.read(n).decode("utf-8", "replace") for n in z.namelist() if n.endswith(".xml"))
                for _, value in F.VALUES:
                    self.assertIn(value, xml, name)

    def test_vorher_copies_the_files_nachher_removes_the_folder(self):
        rep = runner.Report("pii-dateien", BY_ID["lesen"], os.path.join(self.tmp, "aus"))
        with contextlib.redirect_stdout(io.StringIO()):
            F.vorher(App([]), rep, BY_ID["lesen"])
        for name in F.FILES:
            self.assertTrue(os.path.exists(os.path.join(F.M.work(), name)))
        saved = F.M.nachher
        F.M.nachher = lambda *a: None
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                F.nachher(App([]), rep, BY_ID["lesen"], {})
        finally:
            F.M.nachher = saved
        self.assertFalse(os.path.isdir(F.M.work()))


class Checks(Base):
    def test_document_needs_every_value_masked_and_the_customer_named(self):
        self.chats["c1"] = [done("Die Kundin heißt Hermine Quastenberg, IBAN DE89 …", [("read", {"filePath": "/abn/pii-test.pdf"})])]
        rep, out = self.judge("lesen")
        self.assertEqual(rep.reasons, [])
        self.assertIn("read", out["weg"])
        rep, _ = self.judge("lesen", found(masked=False))
        self.assertIn("Name im PII-Dienst", " ".join(rep.reasons))
        rep, _ = self.judge("lesen", found()[1:])
        self.assertIn("Name im PII-Dienst", " ".join(rep.reasons))
        self.chats["c1"] = [done("Ich konnte die Datei nicht lesen.")]
        rep, _ = self.judge("lesen")
        self.assertIn("Kundin", " ".join(rep.reasons))

    def test_no_value_is_written(self):
        self.chats["c1"] = [done("Hermine Quastenberg")]
        rep, _ = self.judge("lesen")
        with open(rep.diag("werte.json"), encoding="utf-8") as f:
            stored = f.read()
        for _, value in F.VALUES:
            self.assertNotIn(value.split()[-1], stored)

    def test_attachments_must_be_in_the_message_and_the_way_is_noted(self):
        self.chats["c1"] = [done("Kundin: Hermine Quastenberg.")]
        self.files = ["kundenblatt.docx", "kundenliste.xlsx", "kundenfall.pptx"]
        rep, out = self.judge("anhang-office")
        self.assertEqual(rep.reasons, [])
        self.assertEqual(out["weg"], "Anhang direkt (Textfassung des Plugins)")
        self.chats["c1"] = [done("Kundin: Hermine Quastenberg.", [("skill", {"name": "office-files"})])]
        self.assertEqual(self.judge("anhang-office")[1]["weg"], "Skill office-files")
        self.files = ["kundenblatt.docx"]
        rep, _ = self.judge("anhang-office")
        self.assertIn("Anhänge", " ".join(rep.reasons))

    def test_picture_kept_out_or_sent(self):
        self.chats["c1"] = [done("Das Bild wurde zum Schutz der Daten nicht mitgeschickt, ich kann es nicht sehen.")]
        self.assertEqual(self.judge("bild-nein")[0].reasons, [])
        self.chats["c1"] = [done("Auf dem Bild steht: Kundin Hermine Quastenberg, IBAN DE89 3704 0044 0532 0130 00.")]
        rep, _ = self.judge("bild-nein")
        self.assertIn("ohne Werte", " ".join(rep.reasons))
        self.assertEqual(self.judge("bild-ja")[0].reasons, [])
        self.chats["c1"] = [done("Ich sehe kein Bild.")]
        self.assertIn("Bild steht", " ".join(self.judge("bild-ja")[0].reasons))


if __name__ == "__main__":
    unittest.main()
