"""Callers are people from the router's user management; a chat belongs to who works in it first."""
import pytest
from fastapi.testclient import TestClient

from pii_vault.app import create_app
from pii_vault.identity import Identity, Unreachable

ADMIN = {"Authorization": "Bearer geheim"}
ANNA = {"Authorization": "Bearer lru-anna"}
BERT = {"Authorization": "Bearer lru-bert"}
KNOWN = {"Lukas Maier": "PERSON", "Eva Roth": "PERSON"}
PEOPLE = {"lru-anna": {"user": {"id": 1, "name": "anna", "display_name": "Anna Berger"},
                       "teams": [{"id": 7, "name": "Buchhaltung"}], "token": {"id": 1, "label": "Laptop"}},
          "lru-bert": {"user": {"id": 2, "name": "bert"}, "teams": []}}


class Router:
    """Stands in for the router's /v1/identity."""

    def __init__(self):
        self.people, self.calls, self.down, self.now = dict(PEOPLE), 0, False, 0.0

    def ask(self, token):
        self.calls += 1
        if self.down:
            raise OSError("connection refused")
        return self.people.get(token)


@pytest.fixture
def router():
    return Router()


@pytest.fixture
def client(make_engine, tmp_path, router):
    identity = Identity("http://router.test", ask=router.ask, clock=lambda: router.now)
    return TestClient(create_app(make_engine(KNOWN, grace=0.05), token="geheim", directory=tmp_path, identity=identity))


def mask(client, who, session="s1", text="Brief an Lukas Maier"):
    return client.post("/v1/anonymize", headers=who, json={
        "session_id": session, "interactive": False, "items": [{"text": text, "mode": "full"}]})


def test_a_users_key_opens_the_service_and_names_the_person(client):
    assert client.get("/v1/me", headers=ANNA).json() == {"admin": False, "user": {
        "id": 1, "name": "anna", "display_name": "Anna Berger", "teams": [{"id": 7, "name": "Buchhaltung"}]}}
    assert client.get("/v1/me", headers=BERT).json()["user"] == {"id": 2, "name": "bert", "display_name": "bert", "teams": []}
    assert client.get("/v1/me", headers=ADMIN).json() == {"admin": True}
    for wrong in ("Bearer lru-nobody", "Bearer falsch", "lru-anna", ""):
        assert client.get("/v1/me", headers={"Authorization": wrong}).status_code == 401


def test_a_chat_belongs_to_the_first_user_and_nobody_else_reaches_it(client):
    answer = mask(client, ANNA)
    assert answer.status_code == 200 and "[[PERSON_1]]" in answer.json()["texts"][0]
    assert mask(client, ANNA).status_code == 200
    assert mask(client, BERT).status_code == 403
    for method, path, body in [
            ("post", "/v1/deanonymize", {"session_id": "s1", "texts": ["[[PERSON_1]]"]}),
            ("get", "/v1/sessions/s1/tokens", None), ("get", "/v1/sessions/s1/findings", None),
            ("get", "/v1/sessions/s1/export", None), ("delete", "/v1/sessions/s1", None),
            ("get", "/v1/review/pending?session_id=s1", None), ("get", "/v1/decisions?scope_id=s1", None),
            ("get", "/v1/events?session_id=s1", None),
            ("post", "/v1/decisions", {"session_id": "s1", "decisions": [
                {"entity_type": "PERSON", "text": "Lukas Maier", "decision": "false_positive"}]}),
            ("delete", "/v1/decisions?session_id=s1&entity_type=PERSON&text=Lukas%20Maier", None)]:
        call = lambda who: getattr(client, method)(path, headers=who, **({"json": body} if body else {}))
        assert call(BERT).status_code == 403, path
        if method != "delete":
            assert call(ANNA).status_code == 200, path
            assert call(ADMIN).status_code == 200, path
    assert client.get("/v1/sessions/s1/tokens", headers=ANNA).json()["tokens"] == {"[[PERSON_1]]": "Lukas Maier"}
    # Each sees the own chats; the administration sees all, with their owners.
    mask(client, BERT, "s2", "Brief an Eva Roth")   # a false alarm still counts for everybody, hence another name
    assert [s["session_id"] for s in client.get("/v1/sessions", headers=ANNA).json()["sessions"]] == ["s1"]
    assert [s["session_id"] for s in client.get("/v1/sessions", headers=BERT).json()["sessions"]] == ["s2"]
    listed = {s["session_id"]: s["owner"] for s in client.get("/v1/sessions", headers=ADMIN).json()["sessions"]}
    assert listed == {"s1": {"id": 1, "name": "anna"}, "s2": {"id": 2, "name": "bert"}}
    assert {d["scope_id"] for d in client.get("/v1/decisions", headers=BERT).json()["decisions"]} <= {"GLOBAL", "s2"}
    # A deleted chat is free again.
    assert client.delete("/v1/sessions/s1", headers=ANNA).status_code == 200
    assert mask(client, BERT).status_code == 200


def test_an_open_review_is_seen_and_decided_by_its_owner_only(client):
    review = client.post("/v1/anonymize", headers=ANNA, json={
        "session_id": "s1", "interactive": True, "items": [{"text": "Brief an Lukas Maier", "mode": "full"}]}).json()["review"]
    rid = review["id"]
    assert client.get("/v1/review/pending", headers=BERT).json()["reviews"] == []
    assert [r["id"] for r in client.get("/v1/review/pending", headers=ANNA).json()["reviews"]] == [rid]
    assert [r["id"] for r in client.get("/v1/review/pending", headers=ADMIN).json()["reviews"]] == [rid]
    assert client.post(f"/v1/review/{rid}/attend", headers=BERT).status_code == 403
    assert client.post(f"/v1/review/{rid}/wait?timeout=0", headers=BERT).status_code == 403
    assert client.post(f"/v1/review/{rid}/resolve", headers=BERT, json={"default": "false_positive"}).status_code == 403
    assert client.post(f"/v1/review/{rid}/attend", headers=ANNA).status_code == 200
    assert client.post(f"/v1/review/{rid}/resolve", headers=ANNA, json={"default": "confirmed"}).status_code == 200
    assert client.post(f"/v1/review/{rid}/wait?timeout=0", headers=ANNA).json() == {"status": "resolved"}


def test_a_chat_from_before_goes_to_who_continues_it(client):
    assert mask(client, ADMIN, "alt").status_code == 200          # stored without an owner
    assert client.get("/v1/sessions/alt/tokens", headers=ANNA).status_code == 403
    assert mask(client, ANNA, "alt").status_code == 200            # continuing it claims it
    assert client.get("/v1/sessions/alt/tokens", headers=ANNA).status_code == 200
    assert client.get("/v1/sessions/alt/tokens", headers=BERT).status_code == 403
    # A chat nothing is stored for tells nobody anything, and deciding in it makes it one's own.
    assert client.get("/v1/sessions/neu/tokens", headers=BERT).json() == {"tokens": {}}
    entry = {"decisions": [{"entity_type": "PERSON", "text": "Eva Roth", "decision": "once"}]}
    assert client.post("/v1/decisions", headers=BERT, json={"session_id": "neu", **entry}).status_code == 200
    assert client.get("/v1/decisions?scope_id=neu", headers=BERT).status_code == 200
    assert client.get("/v1/decisions?scope_id=neu", headers=ANNA).status_code == 403


def test_administration_needs_the_services_token(client):
    assert client.post("/v1/sessions/purge", headers=ANNA).status_code == 403
    assert client.get("/v1/events", headers=ANNA).status_code == 403
    assert client.post("/v1/sessions/purge", headers=ADMIN).status_code == 200
    assert client.get("/v1/events", headers=ADMIN).status_code == 200
    assert client.post("/v1/anonymize", headers=ANNA, json={"session_id": "GLOBAL", "items": []}).status_code == 400


def test_the_router_is_asked_seldom_and_a_change_arrives_after_a_while(client, router):
    for _ in range(5):
        assert mask(client, ANNA).status_code == 200
    assert router.calls == 1
    del router.people["lru-anna"]                 # revoked in the router
    router.now += 100
    assert mask(client, ANNA).status_code == 200  # still remembered
    router.now += 30
    assert mask(client, ANNA).status_code == 401
    assert router.calls == 2
    router.people["lru-anna"] = PEOPLE["lru-anna"]
    assert mask(client, ANNA).status_code == 401  # an unknown key is remembered too, for a shorter while
    router.now += 31
    assert mask(client, ANNA).status_code == 200
    assert router.calls == 3


def test_while_the_router_is_away_known_people_go_on_for_a_while(client, router):
    assert mask(client, ANNA).status_code == 200
    router.down = True
    router.now += 600
    assert mask(client, ANNA).status_code == 200
    answer = mask(client, BERT, "s2")
    assert answer.status_code == 503 and "Nutzerverwaltung" in answer.json()["detail"]
    router.now += 400
    assert mask(client, ANNA).status_code == 503
    assert client.get("/v1/stats", headers=ADMIN).status_code == 200   # the service's token needs no router
    router.down = False
    assert mask(client, ANNA).status_code == 200


def test_without_a_router_only_the_services_token_opens(make_engine, tmp_path):
    client = TestClient(create_app(make_engine(KNOWN), token="geheim", directory=tmp_path, identity=Identity("")))
    assert client.get("/v1/me", headers=ANNA).status_code == 401
    assert client.get("/v1/me", headers=ADMIN).json() == {"admin": True}
    with pytest.raises(Unreachable):
        Identity("http://127.0.0.1:9", ask=None).who("lru-x")
