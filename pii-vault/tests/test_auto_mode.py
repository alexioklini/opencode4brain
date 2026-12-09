"""»Automatisch schützen« (1.7.0): nobody is asked, every new value is masked; a Fehlalarm of a
team or of all does not hold in such a chat, the owner's own decisions do; nothing automatic is
remembered beyond the chat."""
from fastapi.testclient import TestClient

from tests.test_votes import ADMIN, ANNA, BERT, BOOKS, KNOWN, TEXT, Identity, create_app, decide, finding, mask  # noqa: F401
import pytest

ERIK = {"Authorization": "Bearer lru-erik"}


class Router:
    def __init__(self):
        self.people = {"lru-anna": {"user": {"id": 1, "name": "anna"}, "teams": [BOOKS]},
                       "lru-bert": {"user": {"id": 2, "name": "bert"}, "teams": [BOOKS]},
                       "lru-erik": {"user": {"id": 5, "name": "erik"}, "teams": [BOOKS]}}

    def ask(self, token):
        return self.people.get(token)


@pytest.fixture
def client(make_engine, tmp_path):
    router = Router()
    app = create_app(make_engine(KNOWN, grace=0.05), token="geheim", directory=tmp_path,
                     identity=Identity("http://router.test", ask=router.ask, clock=lambda: 0.0))
    app.state.gui.fail_delay = 0
    return TestClient(app)


def auto(client, who, session, text=TEXT, on=True):
    answer = client.post("/v1/anonymize", headers=who, json={
        "session_id": session, "interactive": True, "auto": on,
        "items": [{"text": text, "mode": "full", "source": "Werkzeug read · kunden.csv"}]})
    assert answer.status_code == 200, answer.text
    return answer.json()


def team_rule(client):
    """Anna and Bert of one team call LoggerFactory a Fehlalarm: a rule for the team."""
    for who, session in ((ANNA, "a1"), (BERT, "b1")):
        mask(client, who, session)
        decide(client, who, session, "LoggerFactory", "false_positive")


def test_nobody_is_asked_and_the_count_says_how_many_were_masked(client):
    first = auto(client, ERIK, "e1")
    assert first["review"] is None
    assert first["masked_new"] == 3
    assert "LoggerFactory" not in first["texts"][0]
    assert auto(client, ERIK, "e1")["masked_new"] == 0          # nothing new the second time
    # Nothing of it is a decision: no other chat and nobody else learns from it.
    assert client.get("/v1/decisions", headers=ADMIN).json()["decisions"] == []
    assert mask(client, ERIK, "e2", interactive=True)["review"]["count"] == 3


def test_a_fehlalarm_of_the_team_does_not_hold_but_the_own_does(client):
    team_rule(client)
    assert "prüft LoggerFactory" in mask(client, ERIK, "e1")["texts"][0]      # asking: the team's rule holds
    assert "LoggerFactory" not in auto(client, ERIK, "e2")["texts"][0]       # automatic: masked
    decide(client, ERIK, "e2", "LoggerFactory", "false_positive")
    assert "prüft LoggerFactory" in auto(client, ERIK, "e2")["texts"][0]     # his own decision wins


def test_a_new_team_rule_does_not_unmask_in_an_automatic_chat(client):
    assert "LoggerFactory" not in auto(client, ERIK, "e1")["texts"][0]
    team_rule(client)
    assert "LoggerFactory" not in auto(client, ERIK, "e1")["texts"][0]
    assert finding(client, ERIK, "e1", "LoggerFactory")["masked"] is True


def test_switching_the_mode_applies_the_team_rule_again(client):
    team_rule(client)
    assert "prüft LoggerFactory" in mask(client, ERIK, "e1")["texts"][0]
    assert "LoggerFactory" not in auto(client, ERIK, "e1")["texts"][0]       # automatic: masked again
    assert "prüft LoggerFactory" in auto(client, ERIK, "e1", on=False)["texts"][0]   # back to asking
