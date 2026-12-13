"""Types switched off (1.9.0): places are neither found nor masked; organisations only as a table
column (»Firma«, »Lieferant«), never in free text. Stored values stay and come back when the type
is switched on again."""
import os
import subprocess
import sys
import threading
from pathlib import Path

import pytest

from pii_vault import normalize as nz
from pii_vault.engine import Engine
from pii_vault.vault import Store
from tests.conftest import FakeDetector

ROOT = Path(__file__).resolve().parent.parent
KNOWN = {"Lukas Maier": "PERSON", "Müller Bau GmbH": "ORGANIZATION", "Unterweißenbach": "LOCATION"}
TEXT = "Lukas Maier von der Müller Bau GmbH aus Unterweißenbach hat angerufen."
TABLE = "Name;Firma;Notiz\nAnna Huber;Müller Bau GmbH;ok\nPeter Gruber;Alpen Holz AG;neu\n"


def anon(engine, session, text, mode="full", interactive=False, source="Werkzeug read · kunden.csv"):
    return engine.anonymize(session, [{"text": text, "mode": mode, "source": source}], interactive)


def build(store=None, known=KNOWN):
    engine = Engine(store or Store(":memory:"), FakeDetector(known), grace=0.05)
    engine.verify_reuse = True
    return engine


def types_on(monkeypatch):
    monkeypatch.setattr(nz, "OFF_ENTITIES", frozenset())
    monkeypatch.setattr(nz, "COLUMN_ONLY_ENTITIES", frozenset())


def types_off(monkeypatch):
    monkeypatch.setattr(nz, "OFF_ENTITIES", frozenset({"LOCATION"}))
    monkeypatch.setattr(nz, "COLUMN_ONLY_ENTITIES", frozenset({"ORGANIZATION"}))


# ---- the setting ---------------------------------------------------------------

@pytest.mark.parametrize("env, off, column_only", [
    ({}, {"LOCATION"}, {"ORGANIZATION"}),
    ({"PII_VAULT_OFF_ENTITIES": "", "PII_VAULT_COLUMN_ONLY_ENTITIES": ""}, set(), set()),
    ({"PII_VAULT_OFF_ENTITIES": "location, organization"}, {"LOCATION", "ORGANIZATION"}, set()),
])
def test_the_setting_is_read_from_the_environment(env, off, column_only):
    clean = {key: value for key, value in os.environ.items() if not key.startswith("PII_VAULT_")}
    code = "from pii_vault import normalize as nz; print(sorted(nz.OFF_ENTITIES), sorted(nz.COLUMN_ONLY_ENTITIES))"
    out = subprocess.run([sys.executable, "-c", code], cwd=ROOT, env={**clean, **env}, capture_output=True, text=True, check=True)
    assert out.stdout.strip() == f"{sorted(off)} {sorted(column_only)}"


# ---- free text -------------------------------------------------------------------

def test_by_default_places_and_firms_in_free_text_are_no_finding(types_default):
    engine = build()
    result = anon(engine, "s", TEXT, interactive=True)
    assert [item["entity_type"] for item in engine.reviews[result["review"]["id"]].items] == ["PERSON"]
    engine.resolve_review(result["review"]["id"], {}, "confirmed")
    masked = anon(engine, "s", TEXT)["texts"][0]
    assert masked == "[[PERSON_1]] von der Müller Bau GmbH aus Unterweißenbach hat angerufen."
    listed = engine.findings("s")
    assert [f["entity_type"] for f in listed["findings"]] == ["PERSON"] and listed["values"] == 1


def test_with_the_setting_empty_everything_is_as_before(monkeypatch):
    types_on(monkeypatch)
    masked = anon(build(), "s", TEXT)["texts"][0]
    assert masked == "[[PERSON_1]] von der [[ORGANIZATION_1]] aus [[LOCATION_1]] hat angerufen."


def test_values_stored_before_are_kept_but_neither_masked_nor_listed_and_come_back(monkeypatch, tmp_path):
    path = str(tmp_path / "vault.db")
    types_on(monkeypatch)
    before = build(Store(path))
    assert anon(before, "s", TEXT)["texts"][0] == "[[PERSON_1]] von der [[ORGANIZATION_1]] aus [[LOCATION_1]] hat angerufen."
    assert before.session_mode("s")["auto_values"] == 3

    types_off(monkeypatch)
    now = build(Store(path), known={"Lukas Maier": "PERSON"})   # finds nothing else any more
    assert anon(now, "s", TEXT)["texts"][0] == "[[PERSON_1]] von der Müller Bau GmbH aus Unterweißenbach hat angerufen."
    # a text of the vault (the model's reply) is masked by the known values only
    assert anon(now, "s", "Die Müller Bau GmbH in Unterweißenbach", mode="vault")["texts"][0] == \
        "Die Müller Bau GmbH in Unterweißenbach"
    assert [f["entity_type"] for f in now.findings("s")["findings"]] == ["PERSON"]
    assert now.session_mode("s")["auto_values"] == 1
    # an old placeholder still turns back
    assert now.deanonymize("s", ["[[ORGANIZATION_1]] / [[LOCATION_1]]"]) == ["Müller Bau GmbH / Unterweißenbach"]
    # a decision about such a value is kept, and changes nothing while the type is off
    now.decide("s", [{"entity_type": "LOCATION", "text": "Unterweißenbach", "decision": "confirmed"}])
    assert anon(now, "s", "Ort: Unterweißenbach", mode="vault")["texts"][0] == "Ort: Unterweißenbach"

    types_on(monkeypatch)
    again = build(Store(path))
    assert anon(again, "s", TEXT)["texts"][0] == "[[PERSON_1]] von der [[ORGANIZATION_1]] aus [[LOCATION_1]] hat angerufen."


def test_a_firm_stored_before_its_column_could_be_told_stays_masked(monkeypatch, tmp_path):
    path = str(tmp_path / "vault.db")
    types_on(monkeypatch)
    before = build(Store(path))
    anon(before, "s", TEXT)
    before.store.db.execute("UPDATE entities SET created_at='2026-12-01 10:00:00' WHERE entity_type='ORGANIZATION'")
    before.store.commit()
    types_off(monkeypatch)
    now = build(Store(path), known={"Lukas Maier": "PERSON"})
    assert anon(now, "s", "Die Müller Bau GmbH", mode="vault")["texts"][0] == "Die [[ORGANIZATION_1]]"


# ---- table columns -------------------------------------------------------------------

def test_a_firm_in_a_column_is_masked_also_where_it_comes_again_in_free_text(types_default):
    engine = build(known={"Anna Huber": "PERSON", "Peter Gruber": "PERSON", "Müller Bau GmbH": "ORGANIZATION"})
    masked = anon(engine, "s", TABLE, mode="fast")["texts"][0]
    assert "Müller Bau GmbH" not in masked and "Alpen Holz AG" not in masked and "[[ORGANIZATION_1]]" in masked
    # the same firm later in the chat, in free text and in the model's reply
    assert anon(engine, "s", "Bitte die Müller Bau GmbH anrufen.")["texts"][0] == "Bitte die [[ORGANIZATION_1]] anrufen."
    assert anon(engine, "s", "Die Müller Bau GmbH ist informiert.", mode="vault")["texts"][0] == "Die [[ORGANIZATION_1]] ist informiert."
    assert {f["entity_type"] for f in engine.findings("s")["findings"]} >= {"ORGANIZATION"}
    # another chat without the table: free text alone finds no firm
    assert anon(engine, "t", "Bitte die Müller Bau GmbH anrufen.")["texts"][0] == "Bitte die Müller Bau GmbH anrufen."


def test_a_firm_from_free_text_that_then_stands_in_a_column_is_masked_from_then_on(monkeypatch, tmp_path):
    path = str(tmp_path / "vault.db")
    types_on(monkeypatch)
    anon(build(Store(path)), "s", "Termin mit der Müller Bau GmbH.")
    types_off(monkeypatch)
    now = build(Store(path), known={"Anna Huber": "PERSON", "Peter Gruber": "PERSON"})
    assert anon(now, "s", "Die Müller Bau GmbH", mode="vault")["texts"][0] == "Die Müller Bau GmbH"
    anon(now, "s", TABLE, mode="fast")
    # the stored value is taken up with its placeholder (no second one for the same firm)
    assert anon(now, "s", "Die Müller Bau GmbH", mode="vault")["texts"][0] == "Die [[ORGANIZATION_1]]"
    again = build(Store(path), known={})
    assert anon(again, "s", "Die Müller Bau GmbH", mode="vault")["texts"][0] == "Die [[ORGANIZATION_1]]"


def test_a_place_column_alone_gets_no_type_but_next_to_its_postal_code_it_is_an_address(types_default):
    from pii_vault import structured
    alone = structured.analyze("Vorname;Nachname;Ort\nAnna;Huber;Gleisdorf\nPeter;Gruber;Weiz\n", None, "fast")
    assert [group.entity_type for group in alone.groups] == ["PERSON"]
    paired = structured.analyze("Vorname;Nachname;PLZ;Ort\nAnna;Huber;8200;Gleisdorf\nPeter;Gruber;8160;Weiz\n", None, "fast")
    assert {group.entity_type for group in paired.groups} == {"PERSON", "STREET_ADDRESS"}


# ---- the real detector -------------------------------------------------------------------

LETTER = ("Sehr geehrte Frau Dr. Sabine Gruber,\nwie mit Herrn Lukas Maier von der Müller Bau GmbH in Wien besprochen, "
          "kommt die Lieferung der Alpentech Ges.m.b.H. nach Unterweißenbach. Mit freundlichen Grüßen\nIhre Musterbank Nord AG\n"
          "Kontakt: Anna Huber, Tel. +43 664 5550139, anna.huber@example.at")


def test_the_real_detector_finds_no_firm_or_place_in_free_text_and_no_fewer_people(detector, monkeypatch):
    types_on(monkeypatch)
    before = detector.analyze(LETTER, "full")
    types_off(monkeypatch)
    after = detector.analyze(LETTER, "full")
    assert not [f for f in after if f.entity_type in ("ORGANIZATION", "LOCATION")]
    assert {f.text for f in before if f.entity_type == "PERSON"} <= {f.text for f in after if f.entity_type == "PERSON"}
    others = lambda found: {(f.entity_type, f.text) for f in found if f.entity_type not in ("ORGANIZATION", "LOCATION", "PERSON")}  # noqa: E731
    assert others(before) == others(after)
    assert ("ORGANIZATION", "Müller Bau GmbH") not in {(f.entity_type, f.text) for f in after}


def test_with_the_real_detector_a_firm_column_is_masked_and_free_text_is_not(real_engine, types_default):
    table = "Vorname;Nachname;Firma;Ort\nAnna;Huber;Müller Bau GmbH;Gleisdorf\nPeter;Gruber;Alpen Holz AG;Weiz\nEva;Maier;Steirer Glas KG;Graz\n"
    masked = anon(real_engine, "s", table, mode="full")["texts"][0]
    assert "Müller Bau GmbH" not in masked and "Alpen Holz AG" not in masked and "Gleisdorf" in masked
    free = anon(real_engine, "t", "Die Müller Bau GmbH in Gleisdorf hat geliefert.")["texts"][0]
    assert free == "Die Müller Bau GmbH in Gleisdorf hat geliefert."
    assert anon(real_engine, "s", "Die Müller Bau GmbH hat geliefert.")["texts"][0] == "Die [[ORGANIZATION_1]] hat geliefert."


# ---- several requests of one chat -------------------------------------------------------------

def test_many_requests_of_one_chat_on_a_database_file(types_default, tmp_path):
    """1.8.1 failed at the second request of a chat (a write transaction left open locked the
    detections' own connection out): several requests, a deletion and requests at once."""
    engine = build(Store(str(tmp_path / "vault.db")))
    history = []
    for turn in range(5):
        history.append(f"Nachricht {turn}: {TEXT}")
        result = engine.anonymize("s", [{"text": text, "mode": "full", "source": ""} for text in history], False)
        assert all(text.startswith(f"Nachricht {n}: [[PERSON_1]]") for n, text in enumerate(result["texts"]))
    engine.delete_session("s")
    for _ in range(3):
        assert anon(engine, "s", TEXT)["texts"][0].startswith("[[PERSON_1]] von der Müller Bau GmbH")
    errors = []

    def one(session):
        try:
            for _ in range(3):
                anon(engine, session, TEXT)
        except Exception as error:  # noqa: BLE001
            errors.append(error)

    threads = [threading.Thread(target=one, args=(f"p{n}",)) for n in range(4)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    assert not errors
    assert not engine.store.db.in_transaction and not engine.known.db.in_transaction
