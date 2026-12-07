"""Names of existing files and folders (`keep`): a name within them is not masked."""
import json

from fastapi.testclient import TestClient

from pii_vault.app import create_app
from pii_vault.vault import KeptNames

KNOWN = {"Müller": "PERSON", "AT61 1904 3002 3457 3201": "IBAN_CODE", "Huber GmbH": "ORGANIZATION"}


def anon(engine, text, keep=None, mode="full", session="s"):
    return engine.anonymize(session, [{"text": text, "mode": mode}], False, keep=keep)["texts"][0]


def test_a_name_within_a_folder_name_stays(make_engine):
    engine = make_engine(KNOWN)
    text = "Zähle die Zeilen der .txt-Dateien im Ordner 'Kunden Müller'"
    assert anon(engine, text, ["Kunden Müller", "Kunden Müller/a.txt"]) == text
    assert engine.tokens("s") == {}
    # Without the list the service does as before.
    assert anon(engine, text, session="t") == "Zähle die Zeilen der .txt-Dateien im Ordner 'Kunden [[PERSON_1]]'"


def test_the_same_name_elsewhere_in_the_text_is_masked(make_engine):
    engine = make_engine(KNOWN)
    text = "Im Ordner Kunden Müller liegt der Brief an Herrn Müller."
    assert anon(engine, text, ["Kunden Müller"]) == "Im Ordner Kunden Müller liegt der Brief an Herrn [[PERSON_1]]."


def test_other_types_within_a_file_name_are_masked(make_engine):
    engine = make_engine(KNOWN, fast={"IBAN_CODE"})
    name = "Rechnung AT61 1904 3002 3457 3201.pdf"
    assert anon(engine, "Lies " + name, [name]) == "Lies Rechnung [[IBAN_CODE_1]].pdf"


def test_a_known_value_within_a_kept_name_is_not_replaced(make_engine):
    engine = make_engine(KNOWN)
    assert anon(engine, "Herr Müller rief an") == "Herr [[PERSON_1]] rief an"
    keep = ["Kunden Müller", "notiz.txt"]
    assert anon(engine, "Lies Kunden Müller/notiz.txt für Müller", keep, mode="vault") \
        == "Lies Kunden Müller/notiz.txt für [[PERSON_1]]"
    # The same text without the list: masked everywhere, as before (no stale cache entry).
    assert anon(engine, "Lies Kunden Müller/notiz.txt für Müller", mode="vault") \
        == "Lies Kunden [[PERSON_1]]/notiz.txt für [[PERSON_1]]"
    assert anon(engine, "Lies Kunden Müller/notiz.txt für Müller", keep, mode="vault") \
        == "Lies Kunden Müller/notiz.txt für [[PERSON_1]]"


def test_an_organisation_within_a_kept_name_stays(make_engine):
    engine = make_engine(KNOWN)
    text = "Öffne Angebot Huber GmbH 2026.docx"
    assert anon(engine, text, ["Angebot Huber GmbH 2026.docx"]) == text
    assert anon(engine, "Die Huber GmbH schreibt", ["Angebot Huber GmbH 2026.docx"]) == "Die [[ORGANIZATION_1]] schreibt"


def test_a_finding_one_word_beyond_the_kept_name_belongs_to_it(make_engine):
    engine = make_engine({"Ordner 'Kunden Müller'": "ORGANIZATION", "Petra Anna Kunden Müller": "PERSON"})
    text = "Zähle die Zeilen im Ordner 'Kunden Müller'"
    assert anon(engine, text, ["Kunden Müller"]) == text
    # Two words beyond it: a name of its own.
    assert anon(engine, "Brief an Petra Anna Kunden Müller", ["Kunden Müller"]) == "Brief an [[PERSON_1]]"


def test_a_name_of_letters_only_counts_in_a_path_or_in_quotes(make_engine):
    engine = make_engine(KNOWN)
    assert anon(engine, "Herr Müller rief an", ["Müller"]) == "Herr [[PERSON_1]] rief an"
    assert anon(engine, "Lies Müller/notiz.txt", ["Müller"], mode="vault") == "Lies Müller/notiz.txt"
    assert anon(engine, 'Der Ordner "Müller" ist leer', ["Müller"], mode="vault") == 'Der Ordner "Müller" ist leer'
    assert anon(engine, "Der Ordner Müller ist leer", ["Müller"], mode="vault") == "Der Ordner [[PERSON_1]] ist leer"


def test_names_are_taken_as_written_and_whole():
    kept = KeptNames(["Kunden Müller", "ab", "123", "  ", "x/y", None, "Müller.txt"])
    assert kept.spans("Ordner Kunden Müller") == [(7, 20)]
    assert kept.spans("Ordner kunden müller") == []        # case matters
    assert kept.spans("Ordner Kunden Müllers") == []       # not within a longer word
    assert kept.spans("ab 123") == []                      # too short, no letter
    assert kept.spans("Lies Müller.txt und Kunden Müller") == [(5, 15), (20, 33)]
    assert not KeptNames([]) and not KeptNames(["ab", "12345"])


def test_a_json_value_within_a_kept_name_stays(make_engine):
    engine = make_engine(KNOWN)
    rows = [{"ordner": "Kunden Müller", "name": "Petra Müller"}, {"ordner": "Archiv", "name": "Hans Müller"}]
    text = json.dumps(rows, ensure_ascii=False)
    result = engine.anonymize("s", [{"text": text, "mode": "full", "format": "json"}], False, keep=["Kunden Müller"])
    assert json.loads(result["texts"][0]) == [{"ordner": "Kunden Müller", "name": "Petra [[PERSON_1]]"},
                                              {"ordner": "Archiv", "name": "Hans [[PERSON_1]]"}]
    result = engine.anonymize("t", [{"text": text, "mode": "full", "format": "json"}], False)
    assert json.loads(result["texts"][0])[0]["ordner"] == "Kunden [[PERSON_1]]"


def test_the_api_takes_the_list_and_works_without_it(make_engine, tmp_path):
    client = TestClient(create_app(make_engine(KNOWN), token="geheim", directory=tmp_path))
    headers = {"Authorization": "Bearer geheim"}
    body = {"session_id": "s1", "items": [{"text": "Ordner Kunden Müller", "mode": "full"}], "interactive": False}
    plain = client.post("/v1/anonymize", json=body, headers=headers)
    assert plain.status_code == 200 and plain.json()["texts"] == ["Ordner Kunden [[PERSON_1]]"]
    kept = client.post("/v1/anonymize", json={**body, "session_id": "s2", "keep": ["Kunden Müller"]}, headers=headers)
    assert kept.status_code == 200 and kept.json()["texts"] == ["Ordner Kunden Müller"]


def test_the_observed_case_with_the_real_detector(real_engine):
    text = "Zähle die Zeilen der .txt-Dateien im Ordner 'Kunden Müller'"
    masked = real_engine.anonymize("s", [{"text": text, "mode": "full"}], False)["texts"][0]
    assert "Müller" not in masked                     # as observed: the name is masked
    kept = real_engine.anonymize("t", [{"text": text, "mode": "full"}], False, keep=["Kunden Müller"])["texts"][0]
    assert kept == text
