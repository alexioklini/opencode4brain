"""What a user decides holds for that user; false positives rise to the team and to all by rule."""
import json

import pytest
from fastapi.testclient import TestClient

from pii_vault.app import create_app
from pii_vault.identity import Identity
from pii_vault.vault import GLOBAL, Store

ADMIN = {"Authorization": "Bearer geheim"}
ANNA, BERT, CARL, DORA = ({"Authorization": "Bearer lru-" + name} for name in ("anna", "bert", "carl", "dora"))
BOOKS, SALES = {"id": 7, "name": "Buchhaltung"}, {"id": 8, "name": "Vertrieb"}
KNOWN = {"Lukas Maier": "PERSON", "LoggerFactory": "ORGANIZATION", "AT611904300234573201": "IBAN_CODE"}
TEXT = "Lukas Maier prüft LoggerFactory, IBAN AT611904300234573201"
CSV = "Nr;Vorname;Nachname;E-Mail\n1;Anna;Huber;anna@example.at\n2;Max;Koch;max@example.at\n"


class Router:
    def __init__(self):
        self.now = 0.0
        self.people = {"lru-anna": {"user": {"id": 1, "name": "anna"}, "teams": [BOOKS]},
                       "lru-bert": {"user": {"id": 2, "name": "bert"}, "teams": [BOOKS]},
                       "lru-carl": {"user": {"id": 3, "name": "carl"}, "teams": [SALES]},
                       "lru-dora": {"user": {"id": 4, "name": "dora"}, "teams": []}}

    def ask(self, token):
        return self.people.get(token)


@pytest.fixture
def router():
    return Router()


@pytest.fixture
def client(make_engine, tmp_path, router):
    identity = Identity("http://router.test", ask=router.ask, clock=lambda: router.now)
    app = create_app(make_engine(KNOWN, grace=0.05), token="geheim", directory=tmp_path, identity=identity)
    app.state.gui.fail_delay = 0
    return TestClient(app)


def mask(client, who, session, text=TEXT, interactive=False):
    answer = client.post("/v1/anonymize", headers=who, json={
        "session_id": session, "interactive": interactive, "items": [{"text": text, "mode": "full", "source": "Werkzeug read · kunden.csv"}]})
    assert answer.status_code == 200, answer.text
    return answer.json()


def decide(client, who, session, text, decision, entity_type="ORGANIZATION"):
    answer = client.post("/v1/decisions", headers=who, json={
        "session_id": session, "decisions": [{"entity_type": entity_type, "text": text, "decision": decision}]})
    assert answer.status_code == 200, answer.text


def finding(client, who, session, text):
    found = client.get(f"/v1/sessions/{session}/findings", headers=who).json()["findings"]
    return next(({key: f[key] for key in ("rating", "reason", "by", "masked")} for f in found if f["text"] == text), None)


def rules(client, kind):
    return [event["data"] for event in reversed(client.get("/v1/events", headers=ADMIN, params={"kind": kind}).json()["events"])]


def test_a_decision_holds_for_the_user_who_takes_it(client):
    for who, session in ((ANNA, "a1"), (BERT, "b1")):
        assert "LoggerFactory" not in mask(client, who, session)["texts"][0]
    decide(client, ANNA, "a1", "LoggerFactory", "false_positive")
    decide(client, ANNA, "a1", "Lukas Maier", "confirmed", "PERSON")
    assert "prüft LoggerFactory" in mask(client, ANNA, "a1")["texts"][0]
    assert "prüft LoggerFactory" in mask(client, ANNA, "a2")["texts"][0]          # every chat of hers
    assert finding(client, ANNA, "a2", "Lukas Maier") == {"rating": "confirmed", "reason": "user", "by": "", "masked": True}
    assert mask(client, ANNA, "a2", interactive=True)["review"]["count"] == 1      # only the IBAN is open
    # Nobody else: Bert is asked about both, and his chat still masks them.
    assert "LoggerFactory" not in mask(client, BERT, "b1")["texts"][0]
    assert mask(client, BERT, "b2", interactive=True)["review"]["count"] == 3
    assert finding(client, BERT, "b1", "LoggerFactory")["rating"] == "open"
    # Each sees the own decisions only; they are named as holding in all the user's chats.
    mine = client.get("/v1/decisions", headers=ANNA).json()["decisions"]
    assert sorted((d["scope_id"], d["level"], d["text"], d["decision"]) for d in mine) == [
        (GLOBAL, "user", "LoggerFactory", "false_positive"), (GLOBAL, "user", "Lukas Maier", "confirmed")]
    assert client.get("/v1/decisions", headers=BERT).json()["decisions"] == []
    assert {d["scope_id"] for d in client.get("/v1/decisions", headers=ADMIN).json()["decisions"]} == {"user:1"}
    # Taking it back, as the plugin does it from its list.
    decide(client, ANNA, GLOBAL, "LoggerFactory", "reset")
    assert "LoggerFactory" not in mask(client, ANNA, "a2")["texts"][0]
    assert finding(client, ANNA, "a1", "LoggerFactory")["rating"] == "open"


def test_what_was_general_before_there_were_users_stays_general(tmp_path, make_engine, router):
    path = str(tmp_path / "vault.db")
    old = Store(path)
    old.db.execute("ALTER TABLE decisions DROP COLUMN origin")
    old.db.execute("INSERT INTO decisions (scope_id, entity_type, norm_key, raw_sample, decision) VALUES (?,?,?,?,?)",
                   (GLOBAL, "ORGANIZATION", "loggerfactory", "LoggerFactory", "false_positive"))
    old.db.commit()
    old.db.close()
    engine = make_engine(KNOWN)
    engine.store = Store(path)
    client = TestClient(create_app(engine, token="geheim", directory=tmp_path, identity=Identity("http://r", ask=router.ask)))
    assert "prüft LoggerFactory" in mask(client, ANNA, "a1")["texts"][0]
    assert finding(client, ANNA, "a1", "Lukas Maier")["rating"] == "open"
    assert [(d["scope_id"], d["origin"]) for d in client.get("/v1/decisions", headers=ADMIN).json()["decisions"]] == [(GLOBAL, "bestand")]
    # A user can decide otherwise for herself; the general decision stays for everybody else.
    decide(client, ANNA, "a1", "LoggerFactory", "confirmed")
    assert "LoggerFactory" not in mask(client, ANNA, "a1")["texts"][0]
    assert "prüft LoggerFactory" in mask(client, BERT, "b1")["texts"][0]


def test_two_of_one_team_make_a_rule_for_the_team(client, router):
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (CARL, "c1")):
        mask(client, who, session)
    decide(client, ANNA, "a1", "LoggerFactory", "false_positive")
    assert rules(client, "rule_derived") == []
    decide(client, BERT, "b1", "LoggerFactory", "false_positive")
    derived = rules(client, "rule_derived")
    assert derived == [{"level": "team", "team": "Buchhaltung", "scope": "team:7", "entity_type": "ORGANIZATION", "voters": [1, 2]}]
    assert "LoggerFactory" not in json.dumps(derived)
    # Not for the other team.
    assert "LoggerFactory" not in mask(client, CARL, "c1")["texts"][0]
    # A third member of the team gets it without having said anything, in a chat that held the value already.
    router.people["lru-erik"] = {"user": {"id": 5, "name": "erik"}, "teams": [SALES]}
    erik = {"Authorization": "Bearer lru-erik"}
    assert "LoggerFactory" not in mask(client, erik, "e1")["texts"][0]
    router.people["lru-erik"]["teams"] = [BOOKS]
    router.now += 200                                                             # the router is asked again
    assert "prüft LoggerFactory" in mask(client, erik, "e1")["texts"][0]
    assert finding(client, erik, "e1", "LoggerFactory") == {"rating": "false_positive", "reason": "team", "by": "Buchhaltung", "masked": False}
    # He can decide otherwise for himself, and that is a vote against: the team's rule falls.
    decide(client, erik, "e1", "LoggerFactory", "confirmed")
    assert finding(client, erik, "e1", "LoggerFactory") == {"rating": "confirmed", "reason": "user", "by": "", "masked": True}
    assert [r["scope"] for r in rules(client, "rule_withdrawn")] == ["team:7"]
    assert "prüft LoggerFactory" in mask(client, ANNA, "a1")["texts"][0]           # her own decision still holds for her
    # Without the vote against it comes back.
    decide(client, erik, "e1", "LoggerFactory", "reset")
    assert len(rules(client, "rule_derived")) == 2
    assert finding(client, erik, "e1", "LoggerFactory")["reason"] == "team"
    # One of the two takes the vote back: below the threshold, the rule falls.
    decide(client, BERT, "b1", "LoggerFactory", "reset")
    assert len(rules(client, "rule_withdrawn")) == 2
    assert "LoggerFactory" not in mask(client, erik, "e1")["texts"][0]
    assert finding(client, erik, "e1", "LoggerFactory")["rating"] == "open"


def test_two_who_share_no_team_make_a_rule_for_all(client):
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (CARL, "c1"), (DORA, "d1")):
        mask(client, who, session)
    decide(client, ANNA, "a1", "LoggerFactory", "false_positive")
    decide(client, CARL, "c1", "LoggerFactory", "false_positive")
    assert [(r["level"], r["voters"]) for r in rules(client, "rule_derived")] == [("global", [1, 3])]
    assert "prüft LoggerFactory" in mask(client, DORA, "d1")["texts"][0]
    assert finding(client, BERT, "b1", "LoggerFactory") == {"rating": "false_positive", "reason": "all", "by": "", "masked": False}
    assert "prüft LoggerFactory" in mask(client, ADMIN, "x1")["texts"][0]
    # Anybody who wants it masked stops the rule for all; she herself keeps her decision.
    decide(client, DORA, "d1", "LoggerFactory", "confirmed")
    assert [r["level"] for r in rules(client, "rule_withdrawn")] == ["global"]
    assert "LoggerFactory" not in mask(client, BERT, "b1")["texts"][0]
    assert "prüft LoggerFactory" in mask(client, CARL, "c1")["texts"][0]


def test_a_user_without_a_team_counts_as_apart_and_sensitive_types_never_rise(client):
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (DORA, "d1"), (CARL, "c1")):
        mask(client, who, session)
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (DORA, "d1")):
        decide(client, who, session, "AT611904300234573201", "false_positive", "IBAN_CODE")
    assert rules(client, "rule_derived") == []
    assert "AT611904300234573201" not in mask(client, CARL, "c1")["texts"][0]
    decide(client, BERT, "b1", "LoggerFactory", "false_positive")
    decide(client, DORA, "d1", "LoggerFactory", "false_positive")
    assert [r["level"] for r in rules(client, "rule_derived")] == ["global"]


def test_every_type_that_never_rises_is_one_the_service_finds():
    # A name in NO_RISE that no recognizer reports (a pattern's name instead of its type) protects nothing.
    from pii_vault.detect import NER_ENTITIES, OPTIONAL_ENTITIES, PATTERN_ENTITIES
    from pii_vault.engine import NO_RISE
    assert set(NO_RISE) <= set(PATTERN_ENTITIES + OPTIONAL_ENTITIES + NER_ENTITIES)
    assert "DB_URI" in NO_RISE


def test_the_administration_lifts_a_rule_and_it_stays_lifted(client, tmp_path):
    from pii_vault import gui
    gui.write_password(tmp_path, "ein langes Passwort 1")
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (CARL, "c1")):
        mask(client, who, session)
    decide(client, ANNA, "a1", "LoggerFactory", "false_positive")
    decide(client, CARL, "c1", "LoggerFactory", "false_positive")
    assert "prüft LoggerFactory" in mask(client, BERT, "b1")["texts"][0]
    assert client.post("/ui/api/login", json={"password": "ein langes Passwort 1"}, headers={"X-PII-GUI": "1"}).status_code == 200
    act = {"X-PII-GUI": "1"}
    listed = client.get("/ui/api/decisions").json()["decisions"]
    assert sorted((d["scope"], d["name"], d["origin"]) for d in listed) == [("global", "", "rule"), ("user", "anna", ""), ("user", "carl", "")]
    rule = next(d for d in listed if d["scope"] == "global")
    vote = next(d for d in listed if d["name"] == "anna")
    assert client.post("/ui/api/decisions/change", json={"id": vote["id"], "decision": "confirmed"}, headers=act).status_code == 400
    assert client.post("/ui/api/decisions/delete", json={"id": rule["id"]}, headers=act).json() == {"status": "lifted"}
    assert "LoggerFactory" not in mask(client, BERT, "b1")["texts"][0]
    # More votes do not bring it back.
    mask(client, DORA, "d1")
    decide(client, DORA, "d1", "LoggerFactory", "false_positive")
    assert "LoggerFactory" not in mask(client, BERT, "b1")["texts"][0]
    assert len(rules(client, "rule_derived")) == 1
    # Until the mark is taken away.
    mark = next(d for d in client.get("/ui/api/decisions").json()["decisions"] if d["decision"] == "blocked")
    assert client.post("/ui/api/decisions/delete", json={"id": mark["id"]}, headers=act).status_code == 200
    assert "prüft LoggerFactory" in mask(client, BERT, "b1")["texts"][0]
    # A user's vote can be deleted there as well.
    assert client.post("/ui/api/decisions/delete", json={"id": vote["id"]}, headers=act).json() == {"status": "deleted"}
    assert client.get("/v1/decisions", headers=ANNA).json()["decisions"] == []
    assert finding(client, ANNA, "a1", "LoggerFactory")["reason"] == "all"       # Carl and Dora still carry the rule


def test_a_column_rule_holds_for_the_user_and_its_values_are_no_votes(client, tmp_path):
    for who, session in ((ANNA, "a1"), (BERT, "b1")):
        review = mask(client, who, session, CSV, interactive=True)["review"]
        assert review["count"] == 2
        resolved = client.post(f"/v1/review/{review['id']}/resolve", headers=who, json={"default": "confirmed"})
        assert resolved.status_code == 200
    # Two of one team confirmed the same column: nothing rises, and no value was stored as a decision.
    assert client.get("/v1/decisions", headers=ADMIN).json()["decisions"] == []
    assert rules(client, "rule_derived") == []
    more = CSV + "3;Petra;Novak;petra@example.at\n"
    assert mask(client, ANNA, "a2", more, interactive=True)["review"] is None
    assert mask(client, CARL, "c1", more, interactive=True)["review"]["count"] == 2
    mine = client.get("/v1/column-rules", headers=ANNA).json()["rules"]
    assert sorted((r["level"], r["label"], r["entity_type"], r["decision"], r["source"]) for r in mine) == [
        ("user", "E-Mail", "EMAIL_ADDRESS", "confirmed", "Werkzeug read · kunden.csv"),
        ("user", "Vorname + Nachname", "PERSON", "confirmed", "Werkzeug read · kunden.csv")]
    assert len(client.get("/v1/column-rules", headers=ADMIN).json()["rules"]) == 4
    assert client.get("/v1/column-rules", headers=CARL).json()["rules"] == []
    # Only the own rules can be deleted.
    assert client.delete(f"/v1/column-rules/{mine[0]['id']}", headers=BERT).status_code == 404
    assert client.delete(f"/v1/column-rules/{mine[0]['id']}", headers=ANNA).status_code == 200
    assert mask(client, ANNA, "a3", more, interactive=True)["review"]["count"] == 1
    # The administration makes one hold for all.
    from pii_vault import gui
    gui.write_password(tmp_path, "ein langes Passwort 1")
    client.post("/ui/api/login", json={"password": "ein langes Passwort 1"}, headers={"X-PII-GUI": "1"})
    listed = client.get("/ui/api/column-rules").json()["rules"]
    berts = next(r for r in listed if r["name"] == "bert" and r["entity_type"] == "PERSON")
    assert client.post("/ui/api/column-rules/widen", json={"id": berts["id"]}, headers={"X-PII-GUI": "1"}).status_code == 200
    assert [item["text"] for item in client.get("/v1/review/pending", headers=CARL, params={"session_id": "c1"}).json()["reviews"][0]["items"]] \
        == ["Vorname + Nachname", "E-Mail"]
    assert mask(client, CARL, "c2", more, interactive=True)["review"]["count"] == 1


def test_scopes_are_no_chat_ids(client):
    for session in ("user:1", "team:7", GLOBAL):
        answer = client.post("/v1/anonymize", headers=ANNA, json={"session_id": session, "items": [{"text": "x", "mode": "full"}]})
        assert answer.status_code == 400
    for session in ("user:2", "team:7"):
        answer = client.post("/v1/decisions", headers=ANNA, json={
            "session_id": session, "decisions": [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "false_positive"}]})
        assert answer.status_code == 400
        assert client.get("/v1/decisions", headers=ANNA, params={"scope_id": session}).status_code == 400
