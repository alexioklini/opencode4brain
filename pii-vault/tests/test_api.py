import threading
import time

import pytest
from fastapi.testclient import TestClient

from pii_vault.app import create_app, load_token

AUTH = {"Authorization": "Bearer geheim"}
KNOWN = {"Lukas Maier": "PERSON", "LoggerFactory": "ORGANIZATION"}


@pytest.fixture
def client(make_engine, tmp_path):
    return TestClient(create_app(make_engine(KNOWN, grace=5), token="geheim", directory=tmp_path))


def test_health_is_open_everything_else_needs_the_token(client):
    assert client.get("/health").json()["status"] == "ok"
    for method, path in [("get", "/v1/stats"), ("get", "/v1/decisions"), ("get", "/v1/review/pending"),
                         ("get", "/v1/sessions/s/tokens"), ("get", "/v1/sessions/s/findings")]:
        assert getattr(client, method)(path).status_code == 401
        assert getattr(client, method)(path, headers={"Authorization": "Bearer falsch"}).status_code == 401
    assert client.post("/v1/anonymize", json={"session_id": "s", "items": []}).status_code == 401
    assert client.get("/v1/stats", headers=AUTH).status_code == 200


def test_pairing_hands_the_token_out_once(client, tmp_path):
    assert client.post("/pair").status_code == 403
    (tmp_path / "pairing").write_text("")
    assert client.post("/pair").json() == {"token": "geheim"}
    assert client.post("/pair").status_code == 403


def test_token_file_is_created_private(tmp_path):
    token = load_token(tmp_path / "home")
    assert len(token) >= 32 and load_token(tmp_path / "home") == token
    assert ((tmp_path / "home" / "token").stat().st_mode & 0o777) == 0o600


def test_review_roundtrip_over_http(client):
    body = {"session_id": "s", "items": [{"text": "Lukas Maier nutzt LoggerFactory", "mode": "full", "source": "Eingabe"}]}
    first = client.post("/v1/anonymize", json=body, headers=AUTH).json()
    review_id = first["review"]["id"]
    result = {}
    waiter = threading.Thread(target=lambda: result.update(
        client.post(f"/v1/review/{review_id}/wait?timeout=5", headers=AUTH).json()))
    waiter.start()
    time.sleep(0.1)
    pending = client.get("/v1/review/pending?session_id=s", headers=AUTH).json()["reviews"]
    assert [r["id"] for r in pending] == [review_id]
    taken = client.post(f"/v1/review/{review_id}/attend", headers=AUTH).json()
    assert taken["id"] == review_id and len(taken["items"]) == 2
    assert client.post("/v1/review/unknown/attend", headers=AUTH).status_code == 404
    wrong = next(item["index"] for item in pending[0]["items"] if item["text"] == "LoggerFactory")
    resolved = client.post(f"/v1/review/{review_id}/resolve", headers=AUTH,
                           json={"decisions": [{"index": wrong, "decision": "false_positive"}], "default": "confirmed"})
    assert resolved.json() == {"status": "resolved", "count": 2}
    waiter.join(3)
    assert result == {"status": "resolved"}
    final = client.post("/v1/anonymize", json={**body, "interactive": False}, headers=AUTH).json()
    assert final == {"texts": ["[[PERSON_1]] nutzt LoggerFactory"], "review": None, "confidential": []}
    marked = client.post("/v1/anonymize", headers=AUTH, json={"session_id": "s", "items": [
        {"text": "Top Secret: Lukas Maier", "mode": "full", "source": "Eingabe"}]}).json()
    assert marked == {"texts": [], "review": None, "confidential": [
        {"marker": "Top Secret", "context": "Top Secret: Lukas Maier", "source": "Eingabe"}]}
    assert client.post("/v1/deanonymize", json={"session_id": "s", "texts": ["an [[PERSON_1]]"]}, headers=AUTH).json() == \
        {"texts": ["an Lukas Maier"]}
    assert client.get("/v1/sessions/s/tokens", headers=AUTH).json() == {"tokens": {"[[PERSON_1]]": "Lukas Maier"}}
    decisions = {d["text"]: d["decision"] for d in client.get("/v1/decisions", headers=AUTH).json()["decisions"]}
    assert decisions == {"Lukas Maier": "confirmed", "LoggerFactory": "false_positive"}
    assert client.delete("/v1/decisions", params={"entity_type": "ORGANIZATION", "text": "LoggerFactory"},
                         headers=AUTH).json()["status"] == "ok"
    assert len(client.get("/v1/decisions", headers=AUTH).json()["decisions"]) == 1


def test_bad_input_is_rejected(client):
    assert client.post("/v1/anonymize", json={"session_id": "s", "items": [{"text": "x", "mode": "alles"}]},
                       headers=AUTH).status_code == 400
    assert client.post("/v1/decisions", headers=AUTH, json={"decisions": [
        {"entity_type": "PERSON", "text": "x", "decision": "vielleicht"}]}).status_code == 400
    assert client.post("/v1/review/unknown/wait", headers=AUTH).json() == {"status": "not_found"}
    assert client.post("/v1/review/unknown/resolve", json={}, headers=AUTH).json() == {"status": "not_found"}
    assert client.post("/v1/anonymize", json={"session_id": "", "items": []}, headers=AUTH).status_code == 422


def test_session_admin(client):
    client.post("/v1/anonymize", headers=AUTH,
                json={"session_id": "s", "items": [{"text": "Lukas Maier", "mode": "full"}], "interactive": False})
    assert client.get("/v1/sessions/s/findings", headers=AUTH).json()["open"] == 1
    assert client.get("/v1/sessions/s/export", headers=AUTH).json()["entity_count"] == 1
    listed = client.get("/v1/sessions", headers=AUTH).json()["sessions"]
    assert [(item["session_id"], item["entities"]) for item in listed] == [("s", 1)]
    assert client.get("/v1/stats", headers=AUTH).json()["entities"] == 1
    assert client.post("/v1/sessions/purge?older_than_days=1", headers=AUTH).json()["purged_sessions"] == 0
    assert client.delete("/v1/sessions/s", headers=AUTH).json()["status"] == "deleted"
    assert client.get("/v1/stats", headers=AUTH).json()["entities"] == 0


def test_the_diary_records_requests_reviews_decisions_and_errors_without_texts(client, monkeypatch):
    body = {"session_id": "s", "items": [{"text": "Lukas Maier nutzt LoggerFactory", "mode": "full", "source": "Eingabe"}]}
    first = client.post("/v1/anonymize", json=body, headers=AUTH)
    assert len(first.headers["x-pii-request-id"]) == 12
    review_id = first.json()["review"]["id"]
    client.post(f"/v1/review/{review_id}/attend", headers=AUTH)
    client.post(f"/v1/review/{review_id}/resolve", headers=AUTH, json={"default": "confirmed"})
    client.post("/v1/anonymize", json={**body, "interactive": False}, headers=AUTH)
    client.post("/v1/deanonymize", json={"session_id": "s", "texts": ["[[PERSON_1]] und [[PERSON_7]]"]}, headers=AUTH)
    client.post("/v1/anonymize", headers=AUTH, json={"session_id": "s", "items": [{"text": "Top Secret", "mode": "full", "source": "Werkzeug read"}]})
    events = client.get("/v1/events?session_id=s", headers=AUTH).json()["events"]
    kinds = [event["kind"] for event in reversed(events)]
    assert kinds == ["review_opened", "anonymize", "review_attended", "review_resolved", "anonymize", "deanonymize", "confidential"]
    by_kind = {event["kind"]: event for event in events}
    last = next(event for event in events if event["kind"] == "anonymize")
    assert last["data"]["items"] == 1 and last["data"]["modes"] == {"full": 1} and last["data"]["placeholders"] == 2
    assert last["duration_ms"] is not None and "detect_ms" in last["data"] and "lock_wait_ms" in last["data"]
    assert last["request_id"] and by_kind["review_resolved"]["data"]["decisions"] == {"confirmed": 2}
    assert by_kind["deanonymize"]["data"]["unknown_placeholders"] == ["[[PERSON_7]]"]
    assert by_kind["confidential"]["data"]["hits"] == [{"marker": "Top Secret", "source": "Werkzeug read"}]
    assert "Lukas" not in str(events) and "LoggerFactory" not in str(events), "the diary must not hold request texts"
    assert client.get("/v1/events?kind=review_opened&limit=1", headers=AUTH).json()["events"][0]["data"]["findings"] == 2
    assert client.get("/v1/events", headers={"Authorization": "Bearer falsch"}).status_code == 401
    assert client.get("/v1/events?kind=rejected", headers=AUTH).json()["events"][0]["data"]["status"] == 401

    # A failing request: written down with its traceback, answered with the id to quote.
    def broken(*args, **kwargs):
        raise RuntimeError("Datenbank weg")
    monkeypatch.setattr(client.app.state.engine, "deanonymize", broken)
    quiet = TestClient(client.app, raise_server_exceptions=False)
    failed = quiet.post("/v1/deanonymize", json={"session_id": "s", "texts": ["x"]}, headers=AUTH)
    assert failed.status_code == 500 and failed.headers["x-pii-request-id"] in failed.json()["detail"]
    error = client.get("/v1/events?kind=error", headers=AUTH).json()["events"][0]
    assert error["request_id"] == failed.headers["x-pii-request-id"]
    assert error["data"]["error"] == "RuntimeError" and "Datenbank weg" in error["data"]["traceback"]
    assert error["data"]["path"] == "/v1/deanonymize"
