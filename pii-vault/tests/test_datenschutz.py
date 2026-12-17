"""Data protection (docs/plan-loeschen-dsgvo.md, stage 4): a person deleted with all their chats and
votes (rules derived from them worked out anew), terms searched without values, hits deleted, and
the jobs fetched from the router."""
import io
import json

import pytest
from fastapi.testclient import TestClient

from pii_vault import auftraege, datenschutz
from pii_vault.app import create_app
from pii_vault.identity import Identity

ADMIN = {"Authorization": "Bearer geheim"}
ANNA, BERT, CARL = ({"Authorization": "Bearer lru-" + name} for name in ("anna", "bert", "carl"))
BOOKS = {"id": 7, "name": "Buchhaltung"}
KNOWN = {"Lukas Maier": "PERSON", "Jörg Müller": "PERSON", "LoggerFactory": "ORGANIZATION", "AT611904300234573201": "IBAN_CODE"}
TEXT = "Lukas Maier prüft LoggerFactory, IBAN AT611904300234573201"


class Router:
    def __init__(self):
        self.people = {"lru-anna": {"user": {"id": 1, "name": "anna"}, "teams": [BOOKS]},
                       "lru-bert": {"user": {"id": 2, "name": "bert"}, "teams": [BOOKS]},
                       "lru-carl": {"user": {"id": 3, "name": "carl"}, "teams": [BOOKS]}}

    def ask(self, token):
        return self.people.get(token)


@pytest.fixture
def app(make_engine, tmp_path):
    router = Router()
    identity = Identity("http://router.test", ask=router.ask, clock=lambda: 0.0)
    app = create_app(make_engine(KNOWN, grace=0.05), token="geheim", directory=tmp_path, identity=identity)
    app.state.gui.fail_delay = 0
    return app


@pytest.fixture
def client(app):
    return TestClient(app)


def mask(client, who, session, text=TEXT):
    answer = client.post("/v1/anonymize", headers=who, json={
        "session_id": session, "interactive": False, "items": [{"text": text, "mode": "full"}]})
    assert answer.status_code == 200, answer.text
    return answer.json()["texts"][0]


def decide(client, who, session, text, decision, entity_type="ORGANIZATION"):
    answer = client.post("/v1/decisions", headers=who, json={
        "session_id": session, "decisions": [{"entity_type": entity_type, "text": text, "decision": decision}]})
    assert answer.status_code == 200, answer.text


def test_search_finds_places_never_values(client, app):
    mask(client, ANNA, "a1", "Brief an Jörg Müller, IBAN AT611904300234573201")
    mask(client, BERT, "b1", "Nichts Besonderes, nur LoggerFactory")
    cache(app, "Rückruf bei Jörg Müller")
    found = client.post("/v1/admin/search", headers=ADMIN, json={"begriffe": ["joerg mueller", "AT61 1904 3002 3457 3201", "xy"]}).json()["funde"]
    chats = [f for f in found if f["art"] == "chat"]
    assert [c["chat"] for c in chats] == ["a1"] and chats[0]["besitzer"] == 1
    assert set(chats[0]["treffer"]) == {"joerg mueller", "AT61 1904 3002 3457 3201"}
    assert "Müller" not in json.dumps(found) and "1904300" not in json.dumps([{k: v for k, v in f.items() if k != "treffer"} for f in found])
    # the cache of findings holds the text too
    assert any(f["art"] == "zwischenspeicher" for f in found)
    # only the service's token
    assert client.post("/v1/admin/search", headers=ANNA, json={"begriffe": ["x"]}).status_code in (401, 403)


def cache(app, context):
    class Found:
        entity_type, text, score = "PERSON", "Jörg Müller", 0.9
    Found.context = context
    app.state.engine.known.put_many("full", [("d1", [Found()])])


def test_erase_hits_removes_chat_and_cache(client, app):
    mask(client, ANNA, "a1", "Brief an Jörg Müller")
    cache(app, "Rückruf bei Jörg Müller")
    engine = app.state.engine
    found = datenschutz.search(engine, ["Jörg Müller"])
    done = datenschutz.erase_hits(engine, found)
    assert done["chat"] == 1 and done["zwischenspeicher"] >= 1
    assert datenschutz.search(engine, ["Jörg Müller"]) == []
    # the chat's diary lines went with it
    assert all(e["kind"] == "session_deleted" for e in client.get("/v1/events", headers=ADMIN, params={"session_id": "a1"}).json()["events"])


def test_erase_user_takes_chats_votes_and_rules_derived_from_them(client, app):
    for who, session in ((ANNA, "a1"), (BERT, "b1"), (CARL, "c1")):
        mask(client, who, session)
    decide(client, ANNA, "a1", "LoggerFactory", "false_positive")
    decide(client, BERT, "b1", "LoggerFactory", "false_positive")
    # the team's rule: Carl sees the value
    assert "prüft LoggerFactory" in mask(client, CARL, "c1")
    out = client.post("/v1/admin/erase-user/1", headers=ADMIN).json()
    assert out["chats"] == 1 and out["entscheidungen"] == 1
    engine = app.state.engine
    db = engine.store.db
    assert db.execute("SELECT COUNT(*) FROM session_owners WHERE user_id=1").fetchone()[0] == 0
    assert db.execute("SELECT COUNT(*) FROM decisions WHERE scope_id='user:1'").fetchone()[0] == 0
    assert db.execute("SELECT COUNT(*) FROM people WHERE user_id=1").fetchone()[0] == 0
    # worked out anew: one vote left, below the threshold – the team rule falls, Carl's chat masks again
    assert db.execute("SELECT COUNT(*) FROM decisions WHERE scope_id='team:7'").fetchone()[0] == 0
    assert "LoggerFactory" not in mask(client, CARL, "c1")
    # no diary line names her any more
    for event in client.get("/v1/events", headers=ADMIN, params={"limit": 500}).json()["events"]:
        assert not datenschutz._names_user(json.dumps(event.get("data") or {}), 1), event


class FakeRouter:
    def __init__(self, jobs):
        self.jobs, self.answers = jobs, {}

    def open(self, req, timeout=30):
        assert req.get_header("Authorization") == "Bearer lrp-test"
        if req.get_method() == "GET":
            return io.BytesIO(json.dumps({"auftraege": self.jobs}).encode())
        self.answers[req.full_url.rsplit("/", 1)[1]] = json.loads(req.data)
        return io.BytesIO(b"{}")


def test_jobs_from_the_router(client, app):
    mask(client, ANNA, "a1", "Brief an Jörg Müller")
    router = FakeRouter([{"id": "j1", "art": "dsgvo-suche", "nutzlast": {"begriffe": ["Jörg Müller"]}},
                         {"id": "j2", "art": "gibt-es-nicht", "nutzlast": {}}])
    jobs = auftraege.Jobs(app.state.engine, "http://router.test", "lrp-test", opener=router.open)
    assert jobs.once() == 2
    assert router.answers["j1"]["stand"] == "beantwortet" and router.answers["j1"]["ergebnis"]["funde"][0]["chat"] == "a1"
    assert router.answers["j2"]["stand"] == "fehler"
    funde = router.answers["j1"]["ergebnis"]["funde"]
    router.jobs = [{"id": "j3", "art": "dsgvo-loeschen", "nutzlast": {"funde": funde, "begriffe": ["Jörg Müller"]}},
                   {"id": "j4", "art": "nutzer-loeschen", "nutzlast": {"user_id": 1}}]
    jobs.once()
    assert router.answers["j3"]["ergebnis"]["rest"] == 0
    assert router.answers["j4"]["stand"] == "beantwortet"


def test_terms_fold_umlauts_space_and_digits():
    term = datenschutz.Term("Jörg  Müller")
    assert term.count("brief an JOERG MUELLER und jörg müller") == 2
    iban = datenschutz.Term("AT61 1904 3002 3457 3201")
    assert iban.count("IBAN: AT611904300234573201") == 1
    assert datenschutz.terms_of(["ab", "", "Anna"])[0].raw == "Anna"
