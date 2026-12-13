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
    listed = client.get("/v1/decisions", headers=ANNA, params={"limit": 50}).json()["decisions"]
    assert [(d["level"], d["origin"], d["own"]) for d in listed] == [("global", "rule", False)]   # her own is gone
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


def seed_reach(client):
    """Anna (team Buchhaltung): one decision of her chat, one of her own; one for her team, one
    for the other team, two for all (one of them on the same value as her own); one of Bert's."""
    store = client.app.state.engine.store
    mask(client, ANNA, "a1")
    mask(client, BERT, "b1")
    decide(client, ANNA, "a1", "Lukas Maier", "once", "PERSON")
    decide(client, ANNA, "a2", "LoggerFactory", "false_positive")
    decide(client, BERT, "b1", "AT611904300234573201", "confirmed", "IBAN_CODE")
    store.set_decision("team:7", "ORGANIZATION", "Müller Bau", "confirmed", "admin")
    store.set_decision("team:8", "ORGANIZATION", "Vertriebsfirma", "confirmed", "admin")
    store.set_decision(GLOBAL, "ORGANIZATION", "Österreich Werke", "false_positive", "bestand")
    store.set_decision(GLOBAL, "ORGANIZATION", "LoggerFactory", "confirmed", "admin")
    store.set_decision(GLOBAL, "PERSON", "Gesperrt", "blocked", "admin")
    store.commit()


def test_a_user_sees_what_her_teams_and_all_decided_and_can_reset_only_her_own(client):
    seed_reach(client)
    # Without `limit` (older plugins) her own ones only, as before.
    old = client.get("/v1/decisions", headers=ANNA).json()["decisions"]
    assert sorted((d["level"], d["text"], d["own"]) for d in old) == [("session", "Lukas Maier", True), ("user", "LoggerFactory", True)]
    listing = lambda who: client.get("/v1/decisions", headers=who, params={"limit": 500}).json()["decisions"]
    mine = listing(ANNA)
    # What her team and all mask stays hidden (PII of others); what they released is readable.
    assert sorted((d["level"], d["scope_id"], d["name"], d["text"] or "", d["own"], d.get("hidden", False)) for d in mine) == [
        ("global", GLOBAL, "", "", False, True), ("global", GLOBAL, "", "Österreich Werke", False, False),
        ("session", "a1", "", "Lukas Maier", True, False), ("team", "team:7", "Buchhaltung", "", False, True),
        ("user", GLOBAL, "", "LoggerFactory", True, False)]
    assert all(d["norm_key"] is None for d in mine if d.get("hidden"))
    assert set(next(d for d in mine if not d.get("hidden"))) == {
        "scope_id", "level", "name", "entity_type", "norm_key", "text", "decision", "created_at", "origin", "own"}
    assert {d["origin"] for d in mine if d["level"] == "global"} == {"admin", "bestand"}
    # Carl (the other team) sees his team's, not hers; the administration sees all, all its own.
    assert sorted((d["level"], d["name"]) for d in listing(CARL)) == [
        ("global", ""), ("global", ""), ("team", "Vertrieb")]
    every = client.get("/v1/decisions", headers=ADMIN).json()["decisions"]
    assert len(every) == 7 and all(d["own"] and d["text"] and "hidden" not in d for d in every)
    assert {d["scope_id"]: d["name"] for d in every if d["level"] == "team"} == {"team:7": "Buchhaltung", "team:8": "Vertrieb"}
    # Not hers to reset: a team or all is no chat, and resetting "all my chats" leaves them as they are.
    for session in ("team:7", "team:8", "user:2"):
        answer = client.post("/v1/decisions", headers=ANNA, json={"session_id": session, "decisions": [
            {"entity_type": "ORGANIZATION", "text": "Müller Bau", "decision": "reset"}]})
        assert answer.status_code == 400, session
    assert client.post("/v1/decisions", headers=ANNA, json={"session_id": "b1", "decisions": [
        {"entity_type": "IBAN_CODE", "text": "AT611904300234573201", "decision": "reset"}]}).status_code == 403
    for text, etype in (("Müller Bau", "ORGANIZATION"), ("Österreich Werke", "ORGANIZATION"), ("LoggerFactory", "ORGANIZATION")):
        decide(client, ANNA, GLOBAL, text, "reset", etype)
    after = listing(ANNA)
    assert sorted((d["level"], d["text"] or "") for d in after) == [
        ("global", ""), ("global", "Österreich Werke"), ("session", "Lukas Maier"), ("team", "")]
    assert len(client.get("/v1/decisions", headers=ADMIN).json()["decisions"]) == 6   # only her own went
    # Column rules: hers are own, the team's and all's hold for her too.
    store = client.app.state.engine.store
    for scope in ("user:1", "team:7", "team:8", GLOBAL):
        store.set_column_rule(scope, "PERSON", "name", "t", "Name " + scope, "Werkzeug read · kunden-" + scope, "confirmed")
    store.commit()
    assert [(r["level"], r["own"]) for r in client.get("/v1/column-rules", headers=ANNA).json()["rules"]] == [("user", True)]
    rules_of = client.get("/v1/column-rules", headers=ANNA, params={"all": 1}).json()["rules"]
    assert sorted((r["level"], r["name"], r["own"]) for r in rules_of) == [
        ("global", "", False), ("team", "Buchhaltung", False), ("user", "anna", True)]
    # The call a column came from may name someone else's values: she reads it on her own rules only.
    assert sorted((r["level"], r["source"]) for r in rules_of) == [
        ("global", None), ("team", None), ("user", "Werkzeug read · kunden-user:1")]
    assert all(r["own"] and r["source"] for r in client.get("/v1/column-rules", headers=ADMIN).json()["rules"])
    team_rule = next(r for r in rules_of if r["level"] == "team")
    assert client.delete(f"/v1/column-rules/{team_rule['id']}", headers=ANNA).status_code == 404


def test_the_list_of_decisions_is_paged_filtered_and_sorted_by_the_service(client):
    seed_reach(client)
    page = lambda who=ANNA, **params: client.get("/v1/decisions", headers=who, params=params)
    first = page(limit=2).json()
    assert first["total"] == 5 and first["counts"] == {"session": 1, "user": 1, "team": 1, "global": 2}
    assert len(first["decisions"]) == 2
    rest = page(limit=2, offset=2).json()["decisions"] + page(limit=2, offset=4).json()["decisions"]
    whole = page(limit=500).json()["decisions"]
    assert first["decisions"] + rest == whole                                 # newest first
    assert page().json()["decisions"] == [d for d in whole if d["own"]]        # without paging: her own ones only
    # Search ignores case, also beyond ASCII; counts ignore the level filter.
    found = page(limit=50, q="ÖSTERREICH").json()
    assert [d["text"] for d in found["decisions"]] == ["Österreich Werke"] and found["total"] == 1
    # A hidden value is found by no search: the list is no way to probe what others mask.
    found = page(limit=50, q="loggerfactory").json()
    assert [(d["level"], d["own"]) for d in found["decisions"]] == [("user", True)]
    assert found["total"] == 1 and found["counts"] == {"session": 0, "user": 1, "team": 0, "global": 0}
    for probe in ("müller", "mueller", "vertrieb", "österreich werke"[:3] + "x"):
        assert page(limit=50, q=probe).json()["total"] == 0, probe
    assert page(limit=50, q="loggerfactory", level="global").json()["decisions"] == []
    assert [d["text"] for d in page(ADMIN, limit=50, q="müller").json()["decisions"]] == ["Müller Bau"]   # the administration finds all
    both = page(limit=50, level=["session", "team"]).json()
    assert both == page(limit=50, level="session,team").json() and both["total"] == 2
    twice = page(limit=50, level="session,session").json()
    assert twice == page(limit=50, level=["session", "session"]).json()
    assert twice["total"] == 1 and len(twice["decisions"]) == 1
    assert {d["level"] for d in both["decisions"]} == {"session", "team"}
    assert {d["text"] for d in page(limit=50, decision="false_positive").json()["decisions"]} == {"Österreich Werke", "LoggerFactory"}
    assert {d["entity_type"] for d in page(limit=50, entity_type="PERSON").json()["decisions"]} == {"PERSON"}
    # Sorting: by reach (chat, own, team, all), by text, and the other way round.
    assert [d["level"] for d in page(limit=50, sort="reach").json()["decisions"]] == ["session", "user", "team", "global", "global"]
    assert [d["level"] for d in page(limit=50, sort="reach", order="desc").json()["decisions"]][:2] == ["global", "global"]
    texts = [d["text"] for d in page(limit=50, sort="text").json()["decisions"]]
    assert texts[:2] == [None, None] and texts[2:] == sorted(texts[2:], key=str.lower)   # hidden ones first, not in between
    assert [d["text"] for d in page(limit=50, sort="text", order="desc").json()["decisions"]][0] == "Österreich Werke"
    # The administration's view sorts teams by name (once their members were seen).
    client.get("/v1/me", headers=CARL)
    admin = [d["name"] for d in page(ADMIN, limit=50, sort="reach").json()["decisions"] if d["level"] == "team"]
    assert admin == ["Buchhaltung", "Vertrieb"]
    for wrong in ({"sort": "x"}, {"order": "up"}, {"level": "chat"}, {"decision": "blocked"}):
        assert page(limit=5, **wrong).status_code == 400, wrong
    assert page(limit=501).status_code == 422
    assert page(limit=0).json()["decisions"] == []


def test_a_user_resets_her_matching_decisions_and_only_hers(client):
    seed_reach(client)
    reset = lambda who=ANNA, **body: client.post("/v1/decisions/reset-matching", headers=who, json=body)
    assert reset(ADMIN).status_code == 403
    assert reset(level=["chat"]).status_code == 400
    # A hidden value of her team or all is found by no search, not even as `kept`.
    assert reset(q="müller").json() == {"reset": 0, "kept": 0}
    assert reset(q="österreich").json() == {"reset": 0, "kept": 1}             # released by all: readable
    assert reset(q="loggerfactory", level=["user", "user,user"]).json() == {"reset": 1, "kept": 0}   # one row, counted once
    assert finding(client, ANNA, "a1", "LoggerFactory")["reason"] == "all"         # what holds for all applies again
    assert reset(level=["session", "global"]).json() == {"reset": 1, "kept": 2}
    assert finding(client, ANNA, "a1", "Lukas Maier")["rating"] == "open"
    assert client.get("/v1/decisions", headers=ANNA).json()["decisions"] == []
    assert all(not d["own"] for d in client.get("/v1/decisions", headers=ANNA, params={"limit": 50}).json()["decisions"])
    assert len(client.get("/v1/decisions", headers=ADMIN).json()["decisions"]) == 5   # Bert's and the general ones stay


def test_a_page_of_many_decisions_answers_quickly(client):
    import time
    store = client.app.state.engine.store
    mask(client, ANNA, "a1")
    store.set_decisions(GLOBAL, "PERSON", [(f"bestand {i}", f"Bestand {i}") for i in range(20_000)], "false_positive", "bestand")
    store.set_decisions("user:1", "PERSON", [(f"eigen {i}", f"Eigen {i}") for i in range(4_000)], "confirmed")
    store.set_decisions("a1", "PERSON", [(f"chat {i}", f"Chat {i}") for i in range(1_000)], "confirmed")
    store.commit()
    for params in ({}, {"sort": "reach"}, {"sort": "text"}, {"q": "eigen 39"}, {"level": "session,user"}, {"offset": 20_000}):
        started = time.perf_counter()
        answer = client.get("/v1/decisions", headers=ANNA, params={"limit": 100, **params})
        took = time.perf_counter() - started
        assert answer.status_code == 200 and took < 0.2, (params, took)
    assert answer.json()["counts"] == {"session": 1_000, "user": 4_000, "team": 0, "global": 20_000}


def test_sorting_by_reach_without_any_team_names(client):
    """The administration before any team's members were seen, and a user without teams (ORDER BY
    must not end with a constant: SQLite takes it for a column number, HTTP 500)."""
    store = client.app.state.engine.store
    store.set_decision("team:9", "ORGANIZATION", "Irgendwas", "confirmed", "admin")
    store.set_decision(GLOBAL, "ORGANIZATION", "Allen bekannt", "false_positive", "bestand")
    store.commit()
    for order in ("asc", "desc"):
        admin = client.get("/v1/decisions", headers=ADMIN, params={"limit": 50, "sort": "reach", "order": order})
        assert admin.status_code == 200, admin.text
        assert {d["level"] for d in admin.json()["decisions"]} == {"team", "global"}
        dora = client.get("/v1/decisions", headers=DORA, params={"limit": 50, "sort": "reach", "order": order})
        assert dora.status_code == 200, dora.text
        assert [(d["level"], d["text"]) for d in dora.json()["decisions"]] == [("global", "Allen bekannt")]
        assert dora.json()["counts"] == {"session": 0, "user": 0, "team": 0, "global": 1}


def review_items(client, who, session):
    return client.get("/v1/review/pending", headers=who, params={"session_id": session}).json()["reviews"][0]["items"]


def test_a_false_positive_for_this_chat_only_is_no_vote_and_the_next_chat_asks_again(client):
    """»Nur dieser Chat« with Fehlalarm (1.8.0): readable in this chat, kept as the chat's own
    decision, asked again in the next chat; no vote, so nothing rises to the team."""
    for who, session in ((ANNA, "a1"), (BERT, "b1")):
        review = mask(client, who, session, interactive=True)["review"]
        items = review_items(client, who, session)
        decisions = [{"index": item["index"], "decision": "once_false_positive" if item["text"] == "LoggerFactory" else "once"}
                     for item in items]
        resolved = client.post(f"/v1/review/{review['id']}/resolve", headers=who, json={"decisions": decisions, "default": "once"})
        assert resolved.status_code == 200, resolved.text
        assert "prüft LoggerFactory" in mask(client, who, session)["texts"][0]
        assert finding(client, who, session, "Lukas Maier")["rating"] == "once"
    # Two of one team said Fehlalarm, each for one chat only: no rule, no decision beyond the chats.
    assert rules(client, "rule_derived") == []
    assert {d["scope_id"] for d in client.get("/v1/decisions", headers=ADMIN).json()["decisions"]} == {"a1", "b1"}
    mine = client.get("/v1/decisions", headers=ANNA).json()["decisions"]
    assert sorted((d["level"], d["text"], d["decision"]) for d in mine if d["text"] in ("Lukas Maier", "LoggerFactory")) == [
        ("session", "LoggerFactory", "false_positive"), ("session", "Lukas Maier", "confirmed")]
    # Her next chat masks it and asks about all three again.
    assert "LoggerFactory" not in mask(client, ANNA, "a2")["texts"][0]
    assert mask(client, ANNA, "a3", interactive=True)["review"]["count"] == 3
    # »In allen Chats« afterwards replaces the chat's own decision.
    decide(client, ANNA, "a1", "LoggerFactory", "confirmed")
    assert "LoggerFactory" not in mask(client, ANNA, "a1")["texts"][0]
    assert finding(client, ANNA, "a1", "LoggerFactory")["reason"] == "user"
    # A masked value of the chat's list rated so: listed as a Fehlalarm of this chat only.
    decide(client, ANNA, "a1", "LoggerFactory", "once_false_positive")
    assert "prüft LoggerFactory" in mask(client, ANNA, "a1")["texts"][0]
    assert finding(client, ANNA, "a1", "LoggerFactory") == {"rating": "once_false_positive", "reason": "chat", "by": "", "masked": False}
    assert "LoggerFactory" not in mask(client, ANNA, "a2")["texts"][0]


def test_a_column_false_positive_for_this_chat_only_is_the_column_false_positive(client):
    review = mask(client, ANNA, "a1", CSV, interactive=True)["review"]
    decisions = [{"index": item["index"], "decision": "once_false_positive"} for item in review_items(client, ANNA, "a1")]
    assert client.post(f"/v1/review/{review['id']}/resolve", headers=ANNA, json={"decisions": decisions}).status_code == 200
    assert "Huber" in mask(client, ANNA, "a1", CSV)["texts"][0]
    # Kept for the chat only, as every column Fehlalarm; the next chat asks again.
    assert sorted((r["level"], r["scope_id"], r["decision"]) for r in client.get("/v1/column-rules", headers=ANNA).json()["rules"]) == [
        ("session", "a1", "false_positive"), ("session", "a1", "false_positive")]
    assert mask(client, ANNA, "a2", CSV, interactive=True)["review"]["count"] == 2
