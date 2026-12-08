"""Speech to text (ue_sprache.py) without Whisper: a stand-in model shows what it was asked for.

    python -m unittest test_sprache
"""
import io
import json
import os
import sys
import unittest
from types import SimpleNamespace

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "skills", "uebersetzen", "scripts"))
import ue_sprache  # noqa: E402

try:
    import numpy  # noqa: F401
    NUMPY = True
except ImportError:
    NUMPY = False


class FakeModel:
    """Says the fictitious voice message; finds German only surely in a long enough piece."""

    def __init__(self):
        self.asked, self.sure = [], []

    def transcribe(self, audio, language=None, **options):
        self.asked.append(language)
        seconds = len(audio) / ue_sprache.RATE if not isinstance(audio, str) else 11.0
        sure = 0.95 if seconds >= 4 else 0.4
        found = language or ("de" if seconds >= 4 else "en")
        self.sure.append(sure >= ue_sprache.SURE and seconds >= ue_sprache.SURE_S)
        text = "Der Sollzins steigt zum 1. April auf 11,25%." if found == "de" else "The rate increasing to 1. April on 11,25%."
        segment = SimpleNamespace(start=0.0, end=max(seconds - 0.1, 0.1), text=" " + text)
        return iter([segment]), SimpleNamespace(language=found, language_probability=sure, duration=seconds)


class Run:
    def __init__(self, model):
        self.model, self.out = model, io.StringIO()

    def __enter__(self):
        self.load, self.stdout = ue_sprache.load, sys.stdout
        ue_sprache.load = lambda folder, threads: (self.model, 0.0)
        sys.stdout = self.out
        return self

    def __exit__(self, *exc):
        ue_sprache.load, sys.stdout = self.load, self.stdout

    def events(self):
        return [json.loads(l) for l in self.out.getvalue().splitlines()]


def pcm(seconds):
    return io.BytesIO(b"\x00\x00" * int(seconds * ue_sprache.RATE))


class Tidy(unittest.TestCase):
    def test_percent_in_german(self):
        self.assertEqual(ue_sprache.tidy(" Der Sollzins steigt auf 11,25%.", "de"), "Der Sollzins steigt auf 11,25 %.")
        self.assertEqual(ue_sprache.tidy("auf 11,25 Prozent.", "de"), "auf 11,25 %.")
        self.assertEqual(ue_sprache.tidy("auf 11,25 % p.a.", "de"), "auf 11,25 % p.a.")
        self.assertEqual(ue_sprache.tidy("Prozentrechnung mit 5 Prozentpunkten", "de"), "Prozentrechnung mit 5 Prozentpunkten")

    def test_other_languages_untouched(self):
        self.assertEqual(ue_sprache.tidy("rises to 11.25%.", "en"), "rises to 11.25%.")
        self.assertEqual(ue_sprache.tidy("11,25%", None), "11,25%")


class Language(unittest.TestCase):
    def test_given_language_wins(self):
        self.assertEqual(ue_sprache.settled("de", None, 0), "de")

    def test_short_or_unsure_pieces_do_not_settle(self):
        self.assertIsNone(ue_sprache.settled(None, SimpleNamespace(language="en", language_probability=0.99), 2.0))
        self.assertIsNone(ue_sprache.settled(None, SimpleNamespace(language="en", language_probability=0.4), 10.0))
        self.assertEqual(ue_sprache.settled(None, SimpleNamespace(language="de", language_probability=0.9), 6.0), "de")

    def test_file_passes_the_language_and_tidies(self):
        model = FakeModel()
        with Run(model) as r:
            ue_sprache.file_job("Sprachnachricht.wav", "modell", {"sprache": "de", "threads": 1, "begriffe": None})
        self.assertEqual(model.asked, ["de"])
        done = r.events()[-1]
        self.assertEqual(done["sprache"], "de")
        self.assertIn("auf 11,25 %.", done["text"])

    @unittest.skipUnless(NUMPY, "numpy is needed")
    def test_recording_given_language_for_every_piece(self):
        model = FakeModel()
        with Run(model) as r:
            ue_sprache.live_job("modell", {"sprache": "de", "threads": 1, "begriffe": None}, stream=pcm(3))
        self.assertTrue(model.asked and all(l == "de" for l in model.asked), model.asked)
        self.assertEqual(r.events()[-1]["sprache"], "de")

    @unittest.skipUnless(NUMPY, "numpy is needed")
    def test_recording_holds_the_language_once_sure(self):
        model = FakeModel()
        with Run(model) as r:
            ue_sprache.live_job("modell", {"sprache": None, "threads": 1, "begriffe": None}, stream=pcm(30))
        self.assertIsNone(model.asked[0])
        first = model.sure.index(True)  # after the first sure answer every piece is asked in German
        self.assertTrue(all(l == "de" for l in model.asked[first + 1:]), model.asked)
        self.assertTrue(all(l is None for l in model.asked[:first + 1]), model.asked)
        self.assertEqual(r.events()[-1]["sprache"], "de")


if __name__ == "__main__":
    unittest.main()
