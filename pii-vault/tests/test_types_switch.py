"""Types switched in the web GUI (1.10.0): every type on, only in table columns, or off; stored in
the vault, so that it survives a restart; at once for new requests, also in the detection
processes; nothing stored is deleted by switching."""
import sqlite3
import threading

import pytest
from fastapi.testclient import TestClient

from pii_vault import normalize as nz
from pii_vault.app import create_app
from pii_vault.engine import Engine
from pii_vault.gui import write_password
from pii_vault.vault import Store
from tests.conftest import FakeDetector

KNOWN = {"Lukas Maier": "PERSON", "Müller Bau GmbH": "ORGANIZATION", "Unterweißenbach": "LOCATION",
         "lukas@example.org": "EMAIL_ADDRESS"}
TEXT = "Lukas Maier von der Müller Bau GmbH aus Unterweißenbach, lukas@example.org."
TABLE = "Name;Firma;Notiz\nAnna Huber;Müller Bau GmbH;ok\nPeter Gruber;Alpen Holz AG;neu\n"
TABLE_KNOWN = {"Anna Huber": "PERSON", "Peter Gruber": "PERSON", "Müller Bau GmbH": "ORGANIZATION"}
BEARER = {"Authorization": "Bearer geheim"}
ACT = {"X-PII-GUI": "1"}
PASSWORD = "richtig-langes-passwort"


def build(store=None, known=KNOWN):
    engine = Engine(store or Store(":memory:"), FakeDetector(known), grace=0.05)
    engine.verify_reuse = True
    return engine


def anon(engine, session, text, mode="full", source="Werkzeug read · kunden.csv"):
    return engine.anonymize(session, [{"text": text, "mode": mode, "source": source}], False)["texts"][0]


# ---- the states -------------------------------------------------------------------------------

def test_every_type_is_listed_with_the_states_it_can_take(types_default):
    states = nz.states()
    assert list(states) == list(nz.TYPES) and len(states) == 21
    assert states["LOCATION"] == "off" and states["ORGANIZATION"] == "columns" and states["PERSON"] == "on"
    assert states["URL"] == "off" and states["IP_ADDRESS"] == "off"
    assert nz.allowed("PERSON") == ("on", "columns", "off") and nz.allowed("IBAN_CODE") == ("on", "off")
    assert nz.allowed("URL") == ("on", "off") and nz.allowed("NOPE") == ()


def test_the_tag_of_the_settings_is_that_of_1_9_0(types_default):
    assert nz.types_tag() == "|off=LOCATION|col=ORGANIZATION"
    nz.apply({"URL": "on"})
    assert nz.types_tag() == "|off=LOCATION|col=ORGANIZATION|opt=URL"


def test_the_tag_is_empty_with_every_type_on_and_the_optional_ones_off():
    assert nz.types_tag() == "" and nz.off_standard() == [] and nz.column_only_list() == []


def test_apply_changes_only_the_types_named(types_default):
    after = nz.apply({"LOCATION": "on", "EMAIL_ADDRESS": "off", "IBAN_CODE": "columns"})   # not for IBAN: ignored
    assert after["LOCATION"] == "on" and after["EMAIL_ADDRESS"] == "off" and after["IBAN_CODE"] == "on"
    assert after["ORGANIZATION"] == "columns"
    assert nz.off_standard() == ["EMAIL_ADDRESS"] and nz.column_only_list() == ["ORGANIZATION"]


def test_a_thread_works_with_the_settings_it_was_handed(types_default):
    handed = nz.current()
    nz.apply({"LOCATION": "on"})
    seen = {}

    def other():
        with nz.using(handed):
            seen["inside"] = nz.type_off("LOCATION")
        seen["after"] = nz.type_off("LOCATION")

    thread = threading.Thread(target=other)
    thread.start()
    thread.join()
    assert seen == {"inside": True, "after": False} and not nz.type_off("LOCATION")


# ---- each state in the engine -------------------------------------------------------------------

@pytest.mark.parametrize("state, text, table", [
    ("on", "[[PERSON_1]] von der [[ORGANIZATION_1]] aus Unterweißenbach, [[EMAIL_ADDRESS_1]].", True),
    ("columns", "[[PERSON_1]] von der Müller Bau GmbH aus Unterweißenbach, [[EMAIL_ADDRESS_1]].", True),
    ("off", "[[PERSON_1]] von der Müller Bau GmbH aus Unterweißenbach, [[EMAIL_ADDRESS_1]].", False),
])
def test_each_state_of_a_type(types_default, state, text, table):
    engine = build()
    engine.set_type_states({"ORGANIZATION": state})
    assert anon(engine, "s", TEXT) == text
    other = build(known=TABLE_KNOWN)
    other.set_type_states({"ORGANIZATION": state})
    masked = anon(other, "t", TABLE, mode="fast")
    assert ("Müller Bau GmbH" not in masked) is table and ("Alpen Holz AG" not in masked) is table
    assert "Anna Huber" not in masked


def test_a_pattern_type_switched_off_is_neither_found_nor_masked(types_default):
    engine = build()
    assert anon(engine, "s", TEXT).endswith("[[EMAIL_ADDRESS_1]].")
    engine.set_type_states({"EMAIL_ADDRESS": "off"})
    assert anon(engine, "s", TEXT).endswith("lukas@example.org.")
    assert anon(engine, "s", "Mail an lukas@example.org", mode="vault") == "Mail an lukas@example.org"
    assert "EMAIL_ADDRESS" not in {f["entity_type"] for f in engine.findings("s")["findings"]}
    # nothing stored is lost: the placeholder still turns back, and switched on it is masked again
    assert engine.deanonymize("s", ["[[EMAIL_ADDRESS_1]]"]) == ["lukas@example.org"]
    engine.set_type_states({"EMAIL_ADDRESS": "on"})
    assert anon(engine, "s", "Mail an lukas@example.org", mode="vault") == "Mail an [[EMAIL_ADDRESS_1]]"


def test_a_place_switched_on_is_found_and_masked_at_once_in_a_chat_that_ran_before(types_default):
    engine = build()
    assert "Unterweißenbach" in anon(engine, "s", TEXT)
    engine.set_type_states({"LOCATION": "on"})
    assert anon(engine, "s", TEXT) == "[[PERSON_1]] von der Müller Bau GmbH aus [[LOCATION_1]], [[EMAIL_ADDRESS_1]]."
    engine.set_type_states({"LOCATION": "off"})
    assert anon(engine, "s", TEXT) == "[[PERSON_1]] von der Müller Bau GmbH aus Unterweißenbach, [[EMAIL_ADDRESS_1]]."
    engine.set_type_states({"LOCATION": "on"})
    assert anon(engine, "s", "Wieder in Unterweißenbach", mode="vault") == "Wieder in [[LOCATION_1]]"


def test_a_chat_waiting_for_its_review_keeps_its_vault_until_the_review_is_over(types_default):
    engine = build()
    result = engine.anonymize("s", [{"text": TEXT, "mode": "full", "source": ""}], True)
    review = result["review"]["id"]
    engine.set_type_states({"LOCATION": "on"})
    engine.resolve_review(review, {}, "confirmed")
    assert anon(engine, "s", TEXT) == "[[PERSON_1]] von der Müller Bau GmbH aus [[LOCATION_1]], [[EMAIL_ADDRESS_1]]."


def test_unknown_types_and_states_are_refused(types_default):
    engine = build()
    with pytest.raises(ValueError):
        engine.set_type_states({"NOPE": "off"})
    with pytest.raises(ValueError):
        engine.set_type_states({"IBAN_CODE": "columns"})
    with pytest.raises(ValueError):
        engine.set_type_states({"PERSON": "vielleicht"})
    assert engine.store.type_states() == {} and nz.states()["IBAN_CODE"] == "on"


def test_every_change_is_written_to_the_diary_without_values(types_default):
    engine = build()
    engine.set_type_states({"LOCATION": "on", "PERSON": "on"}, by="Weboberfläche 10.0.0.1")   # PERSON was on already
    events = engine.store.events(kind="type_state")
    assert [(e["data"]["entity_type"], e["data"]["before"], e["data"]["after"], e["data"]["by"]) for e in events] == [
        ("LOCATION", "off", "on", "Weboberfläche 10.0.0.1")]


# ---- stored in the vault -----------------------------------------------------------------------

def test_the_states_survive_a_restart_and_the_environment_gives_only_the_start(types_default, tmp_path):
    path = str(tmp_path / "vault.db")
    first = build(Store(path))
    first.set_type_states({"LOCATION": "on", "EMAIL_ADDRESS": "off", "URL": "on"})
    assert Store(path).type_states() == {"LOCATION": "on", "EMAIL_ADDRESS": "off", "URL": "on"}
    # a new process: the starting values of the environment again, then what was stored
    nz.apply({"LOCATION": "off", "EMAIL_ADDRESS": "on", "URL": "off"})
    build(Store(path))
    states = nz.states()
    assert states["LOCATION"] == "on" and states["EMAIL_ADDRESS"] == "off" and states["URL"] == "on"
    assert states["ORGANIZATION"] == "columns"   # never set: the starting value


def test_many_requests_of_one_chat_while_types_change_leave_no_write_open(types_default, tmp_path):
    """1.8.1 failed at the second request of a chat (a write left open locked the other connection
    out): requests, switches and requests again on a database file, another connection writing between."""
    path = str(tmp_path / "vault.db")
    engine = build(Store(path))
    other = sqlite3.connect(path, timeout=0.5)
    history = []
    for turn, state in enumerate(["off", "on", "columns", "on", "off"]):
        history.append(f"Nachricht {turn}: {TEXT}")
        engine.set_type_states({"LOCATION": "on" if turn % 2 else "off", "ORGANIZATION": state}, by="test")
        assert not engine.store.db.in_transaction
        result = engine.anonymize("s", [{"text": text, "mode": "full", "source": ""} for text in history], False)
        assert all(text.startswith(f"Nachricht {n}: [[PERSON_1]]") for n, text in enumerate(result["texts"]))
        assert ("[[LOCATION_1]]" in result["texts"][-1]) is bool(turn % 2)
        assert ("[[ORGANIZATION_1]]" in result["texts"][-1]) is (state == "on")
        assert not engine.store.db.in_transaction
        other.execute("BEGIN IMMEDIATE")
        other.execute("INSERT INTO events (kind) VALUES ('probe')")
        other.commit()
    other.close()
    again = build(Store(path))
    assert nz.states()["ORGANIZATION"] == "off" and anon(again, "s", TEXT).startswith("[[PERSON_1]] von der Müller Bau GmbH")


# ---- HTTP: the API and the web GUI ----------------------------------------------------------------

@pytest.fixture
def served(types_default, tmp_path):
    app = create_app(build(), token="geheim", directory=tmp_path)
    app.state.gui.fail_delay = 0
    write_password(tmp_path, PASSWORD)
    return TestClient(app, raise_server_exceptions=False)


def test_health_reports_the_states(served):
    types = served.get("/health").json()["types"]
    assert types["off"] == ["LOCATION"] and types["column_only"] == ["ORGANIZATION"]
    assert types["states"]["URL"] == "off" and types["states"]["PERSON"] == "on" and len(types["states"]) == 21


def test_the_api_reads_and_sets_the_states_with_the_service_token_only(served):
    assert served.get("/v1/types").status_code == 401
    listed = served.get("/v1/types", headers=BEARER).json()
    assert {t["entity_type"]: t["allowed"] for t in listed["types"]}["ORGANIZATION"] == ["on", "columns", "off"]
    assert served.put("/v1/types", json={"states": {"LOCATION": "on"}}).status_code == 401
    done = served.put("/v1/types", headers=BEARER, json={"states": {"location": "on", "PHONE_NUMBER": "off"}})
    assert done.status_code == 200 and done.json()["states"]["LOCATION"] == "on"
    assert served.get("/health").json()["types"]["off"] == ["PHONE_NUMBER"]
    assert served.put("/v1/types", headers=BEARER, json={"states": {"IBAN_CODE": "columns"}}).status_code == 400
    event = served.app.state.engine.store.events(kind="type_state")[0]["data"]
    assert event["by"] == "Verwaltungsschlüssel"


def test_the_gui_reads_and_sets_the_states_after_login_with_its_header(served):
    assert served.get("/ui/api/types").status_code == 401
    assert served.post("/ui/api/login", json={"password": PASSWORD}, headers=ACT).status_code == 200
    assert served.get("/ui/api/types").json()["states"]["LOCATION"] == "off"
    assert served.post("/ui/api/types/change", json={"entity_type": "LOCATION", "state": "on"}).status_code == 403
    changed = served.post("/ui/api/types/change", json={"entity_type": "LOCATION", "state": "on"}, headers=ACT)
    assert changed.status_code == 200 and changed.json()["states"]["LOCATION"] == "on"
    assert served.get("/health").json()["types"]["off"] == []
    assert served.post("/ui/api/types/change", json={"entity_type": "IBAN_CODE", "state": "columns"}, headers=ACT).status_code == 400
    assert served.app.state.engine.store.events(kind="type_state")[0]["data"]["by"].startswith("Weboberfläche")


# ---- the detection processes ---------------------------------------------------------------------

def test_worker_processes_follow_a_switch_of_the_main_process(detector, types_default):
    from pii_vault.detect import Detector
    from pii_vault.workers import Workers
    text = "Frau Dr. Sabine Gruber von der Alpen Bau GmbH, Tel. +43 664 5550101, sabine.gruber@example.at."
    key = lambda found: sorted((f.entity_type, f.text) for f in found)  # noqa: E731
    workers = Workers(1, 2)
    try:
        remote = Detector(workers=workers)
        for changes in ({}, {"ORGANIZATION": "on"}, {"EMAIL_ADDRESS": "off", "PHONE_NUMBER": "off"}, {"PERSON": "off"}):
            nz.apply(changes)
            assert key(remote.analyze(text, "full")) == key(detector.analyze(text, "full")), changes
        found = {f.entity_type for f in remote.analyze(text, "full")}
        assert "EMAIL_ADDRESS" not in found and "PHONE_NUMBER" not in found and "PERSON" not in found
        # tables too: a firm column with the firms switched off
        table = "Vorname;Nachname;Firma\nAnna;Huber;Müller Bau GmbH\nPeter;Gruber;Alpen Holz AG\nEva;Maier;Steirer Glas KG\n"
        nz.apply({"PERSON": "on", "ORGANIZATION": "off"})
        assert {g.entity_type for g in workers.structure(table, "full", False).groups} == {"PERSON"}
        nz.apply({"ORGANIZATION": "columns"})
        assert {g.entity_type for g in workers.structure(table, "full", False).groups} == {"PERSON", "ORGANIZATION"}
    finally:
        workers.close()
