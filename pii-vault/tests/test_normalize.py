import re

from pii_vault import normalize as nz


def test_titles_are_stripped_in_both_languages():
    assert nz.strip_titles("Sehr geehrter Herr Univ.-Prof. Dr. med. Lukas Maier") == "Lukas Maier"
    assert nz.strip_titles("Herrn Mag. iur. Lukas Maier") == "Lukas Maier"
    assert nz.strip_titles("Dipl.-Ing. (FH) Anna Berger, MSc") == "Anna Berger"
    assert nz.strip_titles("Dear Mrs. Sarah Jenkins, PhD") == "Sarah Jenkins"
    assert nz.strip_titles("Frau Müller") == "Müller"


def test_name_parts_keep_particles():
    assert nz.name_parts("Prof. Dr. med. Anna Berger") == ("a", "anna", "berger")
    assert nz.name_parts("Ludwig van Beethoven") == ("l", "ludwig", "van beethoven")
    assert nz.name_parts("Maier") == ("", "", "maier")


def test_surname_spellings_sound_alike():
    codes = {nz.phonetic_code(name) for name in ("Maier", "Mayer", "Meier", "Meyer")}
    assert len({code.split(":")[0] for code in codes}) == 1
    assert nz.phonetic_code("Maier").split(":")[0] != nz.phonetic_code("Berger").split(":")[0]


def test_org_core_drops_legal_forms():
    for name in ("ACME Ges.m.b.H.", "ACME GmbH", "Acme GmbH & Co KG", "ACME", "Acme Ltd."):
        assert nz.org_core(name) == "acme"
    assert nz.org_core("AG") == "ag"


def test_street_spellings_share_a_key():
    keys = {nz.street_key(s) for s in ("Mariahilfer Straße 42/3", "Mariahilfer Str. 42/3", "Mariahilferstrasse 42/3",
                                       "mariahilfer  strasse 42/3")}
    assert keys == {"mariahilferstrasse 42"}   # down to the building; the door is a spelling


def test_phone_spellings_share_one_number():
    spellings = ["+43 (0) 664 123 45 67", "0043-664/1234567", "+43 -0664 123-4567", "0664 123 45 67", "+436641234567"]
    assert {nz.canonical_phone(s) for s in spellings} == {("+436641234567", "6641234567")}
    assert nz.canonical_phone("+49 (0) 171 9876543")[0] == "+491719876543"


def test_phone_pattern_finds_unseen_spellings():
    pattern = re.compile(nz.phone_regex("6641234567"))
    for text in ("0664 / 12-34-567", "+43\n(0) 664 / 123-45-67", "0043 664 1234567", "06641234567"):
        assert pattern.search(text), text
    assert not pattern.search("Rechnung 966412345678")


def test_decision_key_covers_spellings():
    assert nz.decision_key("Herr Mag. Lukas Maier", "PERSON") == nz.decision_key("lukas maier", "PERSON")
    assert nz.decision_key("AT61 1904 3002 3457 3201", "IBAN_CODE") == "at611904300234573201"
    assert nz.decision_key("AlpenTech Ges.m.b.H.", "ORGANIZATION") == nz.decision_key("Alpentech GmbH", "ORGANIZATION")
    assert nz.decision_key("Müller", "LOCATION") == "mueller"


def test_noise_is_never_a_finding():
    assert nz.is_noise("KZ 000", "AT_DE_TAX_ID")
    assert nz.is_noise("Steuercode 20", "ORGANIZATION")
    assert nz.is_noise("Herr", "PERSON")
    assert nz.is_noise("[[PERSON_1]]", "PERSON")
    assert not nz.is_noise("Lukas Maier", "PERSON")


def test_aliases_of_a_person():
    found = dict(nz.aliases("Lukas Müller", "PERSON"))
    assert found["Müller"] is False and found["Mueller"] is False and found["MÜLLER"] is False
    assert found["L. Müller"] is False
    assert found["Lukas Mueller"] is True
    assert "Lukas Müller" not in found            # the text itself is a spelling, not an alias
    assert "müller" not in found                   # the lower-case word could be an ordinary one
    assert "Max" not in dict(nz.aliases("Max Mustermann", "PERSON"))


def test_detection_view_unwraps_structure():
    view = nz.detection_view('<Kunde><Vorname>Max</Vorname><Nachname>Maier</Nachname></Kunde>')
    assert view.split("\n") == ["Max", "Maier"]
    assert nz.detection_view('{"name": \\"Lukas Maier\\", "ort": "Wien&#228;"}').count("Lukas Maier") == 1
    assert "Schwarzenegger" in nz.detection_view("Herr Schwarzen-\negger kam")
    long_line = "Dies ist eine lange Zeile mit laufendem Text, die am Rand umbrochen wurde und bei Lukas"
    assert "Lukas Maier" in nz.detection_view(long_line + "\nMaier weitergeht.")
    assert nz.detection_view("Lukas Maier\nAnna Berger").split("\n") == ["Lukas Maier", "Anna Berger"]


def test_isin_check_digit():
    from pii_vault.detect import isin_valid
    for good in ("AT0000A0E9W5", "DE0005140008", "IE00B4L5Y983", "US0378331005", "us0378331005"):
        assert isin_valid(good), good
    for bad in ("AT0000A0E9W4", "DE0005140009", "XX12345", "ABCDEFGHIJK5"):
        assert not isin_valid(bad), bad
    assert nz.decision_key("de 0005 1400 08", "ISIN") == nz.decision_key("DE0005140008", "ISIN")


def test_file_names_are_noise_for_mail_but_addresses_are_not():
    from pii_vault import normalize as nz
    for raw in ("wappen@2x.png", "icon@3x.WEBP", "bundle@1.2.3.js", "font@2x.woff2"):
        assert nz.is_noise(raw, "EMAIL_ADDRESS"), raw
    for raw in ("anna@firma.at", "info@bank.com", "x@studio.md", "dev@python.py"):
        assert not nz.is_noise(raw, "EMAIL_ADDRESS"), raw
    assert not nz.is_noise("wappen@2x.png", "PERSON")


def test_dates_and_date_spans_are_no_phone_numbers():
    from pii_vault import normalize as nz
    for raw in ("09. – 06.01.2027", "02.01.–06.01.2027", "06.01.2027", "6.1.27", "02.01. - 06.01."):
        assert nz.is_noise(raw, "PHONE_NUMBER"), raw
    for raw in ("+43 2732 23555", "0664 1234567", "0043.662.123456", "+43.1.234.56.78", "(0662) 87 45 12"):
        assert not nz.is_noise(raw, "PHONE_NUMBER"), raw
    assert not nz.is_noise("06.01.2027", "DATE_OF_BIRTH")
