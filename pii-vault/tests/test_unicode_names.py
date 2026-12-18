"""Names with letters outside German and with combining marks (since 1.11.1).

mac-test, beta 211: »Martina Schubertová« was found as »Martina Schubertov« – the patterns knew
only [a-zäöüßé] – and the review showed »[Martina Schubertov]á«. Text from macOS may carry »á« as
»a« + U+0301; such a mark belongs to its letter and must never be left behind or cut off."""
import unicodedata

import pytest

from pii_vault import normalize as nz
from pii_vault.detect import whole_words
from pii_vault.vault import SessionVault, Store, text_words

FORMS = ("NFC", "NFD")


def run(engine, session, text, mode="full"):
    return engine.anonymize(session, [{"text": text, "mode": mode}], False)["texts"][0]


def no_letter_next_to_a_token(masked: str) -> bool:
    """No letter or combining mark stands right before or after a token."""
    for i, ch in enumerate(masked):
        if ch == "]" and masked[i - 1] == "]" and i + 1 < len(masked):
            if masked[i + 1].isalpha() or nz.is_mark(masked[i + 1]):
                return False
        if ch == "[" and i + 1 < len(masked) and masked[i + 1] == "[" and i > 0:
            if masked[i - 1].isalpha() or nz.is_mark(masked[i - 1]):
                return False
    return True


# ---- without the models ---------------------------------------------------------

def test_whole_words_takes_combining_marks_for_every_type_and_letters_for_names():
    text = unicodedata.normalize("NFD", "an Martina Schubertová heute")
    start = text.index("Martina")
    cut = text.index("́")          # a pattern that stopped before the mark
    assert whole_words(text, start, cut, "PERSON") == (start, cut + 1)
    assert whole_words(text, start, cut, "EMAIL_ADDRESS") == (start, cut + 1)
    nfc = "an Martina Schubertová heute"
    stop = nfc.index("á")
    assert whole_words(nfc, 3, stop, "PERSON") == (3, stop + 1)
    assert whole_words(nfc, 3, stop, "PHONE_NUMBER") == (3, stop)     # codes and numbers keep their span
    assert whole_words("Anna-Lena Huber", 5, 15, "PERSON") == (5, 15)  # never across a hyphen or a space


def test_letter_classes_cover_latin_names():
    import re
    upper, lower = re.compile("[" + nz.UPPER + "]"), re.compile("[" + nz.LOWER + "]")
    for letter in "ÁČĎÉĚÍŇÓŘŠŤÚŮÝŽĐØÅŁŐŞÄÖÜẞ":
        assert upper.fullmatch(letter) and not lower.fullmatch(letter), letter
    for letter in "áčďéěíňóřšťúůýžđøåłőşäöüßệ":
        assert lower.fullmatch(letter) and not upper.fullmatch(letter), letter
    assert not upper.search("×÷0_-") and not lower.search("×÷0_-")
    assert nz.nfc("a\u0301") == "á" and nz.nfc("Müller") == "Müller"


@pytest.mark.parametrize("form", FORMS)
def test_a_known_name_is_masked_whole_in_both_spellings(form):
    vault = SessionVault(Store(), "s")
    vault.register("Martina Schubertová", "PERSON")
    text = unicodedata.normalize(form, "Bitte an Martina Schubertová senden.")
    masked = vault.replace(text)
    assert masked.startswith("Bitte an [[PERSON_1") and masked.endswith("]] senden.")
    assert no_letter_next_to_a_token(masked)
    assert vault.restore(masked) == text       # every spelling turns back exactly


def test_a_value_never_matches_in_front_of_a_combining_mark():
    vault = SessionVault(Store(), "s")
    vault.register("Schubertova", "PERSON")
    text = unicodedata.normalize("NFD", "Frau Schubertová kam")
    assert vault.replace(text) == text         # another word; before 1.11.1 »[[PERSON_1]]́«


def test_text_words_of_a_decomposed_text_include_the_composed_words():
    words, written = text_words(unicodedata.normalize("NFD", "Đorđević Schubertová"))
    assert "schubertová" in words and "Schubertová" in written


def test_the_decision_key_is_the_same_for_both_spellings():
    nfc = "Martina Schubertová"
    assert nz.decision_key(nfc, "PERSON") == nz.decision_key(unicodedata.normalize("NFD", nfc), "PERSON")


# ---- with the models --------------------------------------------------------------

CASES = [
    ("Bitte schreib an Martina Schubertová wegen des Termins.", "Martina Schubertová"),
    ("Treffen mit Đorđević Ana morgen.", "Đorđević Ana"),
    ("Herr Dr. Müller-Lüdenscheidt kommt um zehn.", "Müller-Lüdenscheidt"),
    ("Frau Øster ruft an.", "Øster"),
    ("😀🎉 Kollegin Jana Nováková und Herr Šimon Dvořák sind da.", "Jana Nováková"),
    ("😀🎉 Kollegin Jana Nováková und Herr Šimon Dvořák sind da.", "Šimon Dvořák"),
]


@pytest.mark.parametrize("form", FORMS)
@pytest.mark.parametrize("text,name", CASES)
def test_names_are_found_whole(detector, form, text, name):
    found = [f.text for f in detector.analyze(unicodedata.normalize(form, text), "full")]
    assert any(name in f for f in found), found
    # no finding starts or ends inside a word
    view = unicodedata.normalize("NFC", text)
    for f in found:
        at = view.find(f)
        assert at >= 0, f
        before, after = view[at - 1:at] if at else "", view[at + len(f):at + len(f) + 1]
        assert not (before.isalpha() or after.isalpha() or nz.is_mark(after)), f

@pytest.mark.parametrize("form", FORMS)
@pytest.mark.parametrize("text,name", CASES)
def test_names_are_masked_without_a_dangling_letter(real_engine, form, text, name):
    original = unicodedata.normalize(form, text)
    masked = run(real_engine, "s" + form, original)
    assert unicodedata.normalize("NFC", name) not in unicodedata.normalize("NFC", masked), masked
    assert no_letter_next_to_a_token(masked), masked
    assert real_engine.deanonymize("s" + form, [masked]) == [original]


def test_escaped_emoji_halves_are_one_character_in_the_detection_view():
    # Python's json.dumps writes an emoji as two escaped halves; spaCy failed on a half alone
    assert nz.detection_view('{"a": "\\ud83d\\ude00 Anna"}') == '{"a": "\U0001F600 Anna"}'
    assert nz.detection_view("x \\ud834 y") == "x � y"
    assert nz.detection_view("roh \ud83d Anna") == "roh � Anna"


@pytest.mark.parametrize("text", ['{"note": "\\ud83d\\ude00 Anna Huber ruft an"}', "x \\ud834 Anna Huber ruft an"])
def test_escaped_surrogates_do_not_stop_the_detection(detector, text):
    assert "Anna Huber" in [f.text for f in detector.analyze(text, "full")]


@pytest.mark.parametrize("text", [
    "Wir treffen uns im Café Central und besprechen das Résumé.",
    "Das ist eine naïve Annahme.",
    "Der Kunde nutzt Pokémon Go und Nescafé Gold.",
    "Herr Müller bestellt Crème brûlée im Café Sacher.",
])
def test_decomposed_text_finds_what_the_composed_text_finds(detector, text):
    # no word with an accent becomes a finding of its own; NFD reads like NFC (before 1.11.1 NFD
    # gave »Crème brûlée« as a person and »Nescafé« as a company)
    composed = sorted((f.entity_type, f.text) for f in detector.analyze(text, "full"))
    decomposed = sorted((f.entity_type, unicodedata.normalize("NFC", f.text))
                        for f in detector.analyze(unicodedata.normalize("NFD", text), "full"))
    assert composed == decomposed
    assert not any(word in f for _, f in composed for word in ("Café", "Résumé", "naïve", "Pokémon", "Nescafé", "Crème"))
