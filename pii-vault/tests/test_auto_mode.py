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


def plain(client, who, session, text=TEXT, **extra):
    """A chat's request as the plugin sends it: the mode is the chat's own or the default."""
    answer = client.post("/v1/anonymize", headers=who, json={
        "session_id": session, "interactive": True, **extra,
        "items": [{"text": text, "mode": "full", "source": "Werkzeug read · kunden.csv"}]})
    assert answer.status_code == 200, answer.text
    return answer.json()


def test_the_chat_keeps_its_own_choice_and_otherwise_the_default_holds(client):
    assert plain(client, ERIK, "e1", auto_default=True)["auto"] is True          # the default for new chats
    assert plain(client, ERIK, "e2")["review"] is not None                        # no default: asked
    put = client.put("/v1/sessions/e2/mode", headers=ERIK, json={"mode": "auto"})
    assert put.status_code == 200 and put.json()["mode"] == "auto" and put.json()["chosen"] is True
    assert put.json()["auto_values"] == 0
    second = plain(client, ERIK, "e2")                                            # its own choice, whatever the default
    assert second["auto"] is True and second["review"] is None and second["masked_new"] == 3
    assert plain(client, ERIK, "e2", interactive=False)["auto"] is True            # the title's request as well
    # Back to »Ich entscheide«: the values masked without a decision are named, and asked about next time.
    back = client.put("/v1/sessions/e2/mode", headers=ERIK, json={"mode": "ask"}).json()
    assert back == {"mode": "ask", "chosen": True, "auto_values": 3}
    assert plain(client, ERIK, "e2", auto_default=True)["review"]["count"] == 3
    assert client.get("/v1/sessions/e2/mode", headers=ERIK).json()["mode"] == "ask"


def test_another_users_chat_mode_is_not_reachable(client):
    plain(client, ERIK, "e1")
    assert client.put("/v1/sessions/e1/mode", headers=ANNA, json={"mode": "auto"}).status_code == 403
    assert client.get("/v1/sessions/e1/mode", headers=ANNA).status_code == 403
    assert client.put("/v1/sessions/e1/mode", headers=ERIK, json={"mode": "irgendwas"}).status_code == 422


def test_keeping_the_automatic_values_asks_nothing_again_and_remembers_nothing(client):
    """»Behalten« (1.7.1): back on »Ich entscheide«, the automatically masked values stay masked as
    decided »nur diesmal« – not asked again in this chat, and not known in another one."""
    client.put("/v1/sessions/k1/mode", headers=ERIK, json={"mode": "auto"})
    assert plain(client, ERIK, "k1")["masked_new"] == 3
    client.put("/v1/sessions/k1/mode", headers=ERIK, json={"mode": "ask"})
    kept = client.post("/v1/sessions/k1/mode/keep", headers=ERIK)
    assert kept.status_code == 200, kept.text
    assert kept.json()["kept"] == 3 and kept.json()["auto_values"] == 0
    again = plain(client, ERIK, "k1")
    assert again["review"] is None and "[[" in again["texts"][0]                     # masked, nobody asked
    assert plain(client, ERIK, "k2")["review"]["count"] == 3                         # another chat: asked as new
    assert client.post("/v1/sessions/k1/mode/keep", headers=ANNA).status_code == 403


def test_values_masked_automatically_are_no_open_question_in_an_automatic_chat(client):
    """1.9.0: in a chat »Automatisch schützen« a value masked without a decision says so (`auto`),
    and `auto` counts them; its rating stays "open" for clients that know nothing of it."""
    auto(client, ERIK, "e1")
    data = client.get("/v1/sessions/e1/findings", headers=ERIK).json()
    assert data["values"] == 3 and data["open"] == 3 and data["auto"] == 3
    assert all(f["rating"] == "open" and f["auto"] is True for f in data["findings"])
    grouped = client.get("/v1/sessions/e1/findings?limit=100&columns=group", headers=ERIK).json()
    assert grouped["auto"] == 3 and all(f.get("auto") for f in grouped["findings"])
    # one of them rated: no longer automatic
    decide(client, ERIK, "e1", "LoggerFactory", "false_positive")
    data = client.get("/v1/sessions/e1/findings", headers=ERIK).json()
    assert data["auto"] == 2 and not any(f.get("auto") for f in data["findings"] if f["text"] == "LoggerFactory")
    # back to »Ich entscheide«: they are open questions again
    assert client.put("/v1/sessions/e1/mode", headers=ERIK, json={"mode": "ask"}).status_code == 200
    data = client.get("/v1/sessions/e1/findings", headers=ERIK).json()
    assert data["auto"] == 0 and data["open"] == 2 and not any(f.get("auto") for f in data["findings"])
    assert client.get("/v1/sessions/e1/mode", headers=ERIK).json()["auto_values"] == 2


def test_an_asking_chat_has_no_automatic_values(client):
    mask(client, ERIK, "e3")
    data = client.get("/v1/sessions/e3/findings", headers=ERIK).json()
    assert data["open"] == 3 and data["auto"] == 0 and not any(f.get("auto") for f in data["findings"])
