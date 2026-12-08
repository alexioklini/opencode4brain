"""Which text recognition reads a picture on Windows: Windows OCR only with the text's language,
else the router (in the company network), else Tesseract. Engines are stand-ins; no winrt needed.

    python -m unittest test_ocr_engines
"""
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "skills", "uebersetzen", "scripts"))
sys.path.insert(0, HERE)
import ue_ocr  # noqa: E402
from test_pdf_ocr import FakeRouter  # noqa: E402

PNG = b"\x89PNG\r\n\x1a\n" + b"\x00" * 32  # the router stand-in does not look at it


class Language:
    def __init__(self, code):
        self.code = code


def ocr_engine(installed):
    class OcrEngine:
        created = []

        @staticmethod
        def is_language_supported(lang):
            return lang.code in installed

        @classmethod
        def try_create_from_language(cls, lang):
            cls.created.append(lang.code)
            return "engine-" + lang.code

        @staticmethod
        def try_create_from_user_profile_languages():
            raise AssertionError("the profile's languages are not used")
    return OcrEngine


class WindowsLanguage(unittest.TestCase):
    def test_engine_for_the_texts_language(self):
        engine = ocr_engine({"de-DE", "en-US"})
        self.assertEqual(ue_ocr.windows_engine(engine, Language, ["de-DE", "en-US"]), "engine-de-DE")

    def test_missing_language_is_not_replaced_by_another(self):
        # an English-only Windows read the German form badly (»Ort, Datum« → »on, Date:«, beta 71)
        engine = ocr_engine({"en-US"})
        with self.assertRaises(ue_ocr.OcrError) as caught:
            ue_ocr.windows_engine(engine, Language, ["de-DE", "en-US"])
        self.assertIn("de-DE", str(caught.exception))
        self.assertEqual(engine.created, [])


class Order(unittest.TestCase):
    """On Windows: windows → router → tesseract; the router as on the Mac."""

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.png = os.path.join(self.dir, "Formular.png")
        open(self.png, "wb").write(PNG)
        self.router = FakeRouter("Ort, Datum:\n\nHamburg, 15.02.2027")
        self.env = dict(os.environ)
        for name in ("UEBERSETZEN_OCR", "XDG_CONFIG_HOME"):
            os.environ.pop(name, None)
        os.environ.update(UEBERSETZEN_ROUTER_URL=self.router.url, UEBERSETZEN_ROUTER_KEY="geheim-789",
                          UEBERSETZEN_TESSERACT=os.path.join(self.dir, "kein-tesseract"))
        # sys.platform stays: the router no longer asks for it (and urllib's ssl breaks with »win32«)
        self.saved = (ue_ocr._vision, ue_ocr._windows, ue_ocr.on_windows)
        ue_ocr._vision = lambda path: (_ for _ in ()).throw(ue_ocr.OcrError("vision"))  # not a Mac
        ue_ocr.on_windows = lambda: True

    def tearDown(self):
        ue_ocr._vision, ue_ocr._windows, ue_ocr.on_windows = self.saved
        os.environ.clear()
        os.environ.update(self.env)
        self.router.close()
        shutil.rmtree(self.dir)

    def windows(self, outcome):
        def run(path, languages):
            if isinstance(outcome, Exception):
                raise outcome
            return outcome
        ue_ocr._windows = run

    def test_windows_ocr_first(self):
        self.windows({"engine": "windows", "width": 10, "height": 10,
                      "lines": [{"text": "Ort, Datum:", "x": 0, "y": 0, "w": 5, "h": 2, "conf": 1, "tight": True}]})
        self.assertEqual(ue_ocr.recognize(self.png)["engine"], "windows")
        self.assertEqual(self.router.seen, [])

    def test_router_when_winrt_is_missing(self):
        # without winrt the real _windows says only »windows«; on this test machine there is no winrt either
        ue_ocr._windows = self.saved[1]
        found = ue_ocr.recognize(self.png)
        self.assertEqual(found["engine"], "router")
        self.assertEqual(found["paragraphs"], ["Ort, Datum: Hamburg, 15.02.2027"])
        path, auth, body = self.router.seen[0]
        self.assertEqual((path, auth, body["model"]), ("/v1/chat/completions", "Bearer geheim-789", "apple-vision-ocr"))

    def test_router_when_the_language_is_missing(self):
        self.windows(ue_ocr.OcrError("Für diese Sprache (de-DE) fehlt unter Windows die Texterkennung (Einstellungen → Sprache)."))
        self.assertEqual(ue_ocr.recognize(self.png)["engine"], "router")

    def test_router_when_windows_ocr_fails_or_finds_nothing(self):
        self.windows(ue_ocr.OcrError("Die Texterkennung von Windows hat nicht geklappt."))
        self.assertEqual(ue_ocr.recognize(self.png)["engine"], "router")
        self.windows({"engine": "windows", "width": 10, "height": 10, "lines": []})
        self.assertEqual(ue_ocr.recognize(self.png)["engine"], "router")

    def test_tesseract_after_the_router(self):
        self.windows(ue_ocr.OcrError("windows"))
        self.router.close()
        self.router = FakeRouter("", status=503)
        os.environ["UEBERSETZEN_ROUTER_URL"] = self.router.url
        calls = []
        saved = ue_ocr._tesseract
        ue_ocr._tesseract = lambda path, languages: calls.append(path) or {
            "engine": "tesseract", "width": 1, "height": 1, "lines": [{"text": "x", "x": 0, "y": 0, "w": 1, "h": 1, "conf": 1}]}
        try:
            self.assertEqual(ue_ocr.recognize(self.png)["engine"], "tesseract")
        finally:
            ue_ocr._tesseract = saved
        self.assertEqual(calls, [self.png])

    def test_plain_words_when_nothing_reads_it(self):
        # language missing, router not reachable, no Tesseract: the user learns about the language
        self.windows(ue_ocr.OcrError("Für diese Sprache (de-DE) fehlt unter Windows die Texterkennung (Einstellungen → Sprache)."))
        del os.environ["UEBERSETZEN_ROUTER_URL"], os.environ["UEBERSETZEN_ROUTER_KEY"]
        os.environ["XDG_CONFIG_HOME"] = os.path.join(self.dir, "leer")
        with self.assertRaises(ue_ocr.OcrError) as caught:
            ue_ocr.recognize(self.png)
        self.assertIn("fehlt unter Windows", str(caught.exception))

    def test_router_found_in_the_home_config_as_on_windows(self):
        # Windows: ~/.config/opencode under the user's profile, files written with a BOM and CRLF
        self.windows(ue_ocr.OcrError("windows"))
        del os.environ["UEBERSETZEN_ROUTER_URL"], os.environ["UEBERSETZEN_ROUTER_KEY"]
        home = os.path.join(self.dir, "Benutzer")
        conf = os.path.join(home, ".config", "opencode")
        os.makedirs(conf)
        with open(os.path.join(conf, "opencode.json"), "w", encoding="utf-8-sig") as handle:
            json.dump({"provider": {"llmrouter": {"options": {"baseURL": "{file:llmrouter.url}", "apiKey": "{file:llmrouter.key}"}}}}, handle)
        with open(os.path.join(conf, "llmrouter.url"), "w", encoding="utf-8-sig", newline="") as handle:
            handle.write(self.router.url + "\r\n")
        with open(os.path.join(conf, "llmrouter.key"), "w", encoding="utf-8-sig", newline="") as handle:
            handle.write("geheim-win\r\n")
        os.environ["HOME"] = os.environ["USERPROFILE"] = home
        self.assertEqual(ue_ocr.router_access(), (self.router.url, "geheim-win"))
        self.assertEqual(ue_ocr.recognize(self.png)["engine"], "router")
        self.assertEqual(self.router.seen[-1][1], "Bearer geheim-win")


if __name__ == "__main__":
    unittest.main()
