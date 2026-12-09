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
    assert final == {"texts": ["[[PERSON_1]] nutzt LoggerFactory"], "review": None, "confidential": [], "masked_new": 0, "auto": False}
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


def test_texts_sent_ahead_are_searched_in_the_background(real_engine):
    import time
    from fastapi.testclient import TestClient
    from pii_vault.app import create_app
    client = TestClient(create_app(real_engine, token="t"))
    auth = {"Authorization": "Bearer t"}
    text = "\n".join(f"Zeile {n}: Zuständig ist Herr Mag. Lukas Maier{n}, erreichbar unter +43 664 12345{n:02d}. " + "Gewöhnlicher Text. " * 20
                     for n in range(40))
    assert client.post("/v1/prepare", json={"texts": [text, "  "]}).status_code == 401
    assert client.post("/v1/prepare", json={"texts": [text, "  "]}, headers=auth).json()["queued"] == 1
    for _ in range(200):
        if client.get("/v1/stats", headers=auth).json()["prepare"]["waiting"] == 0 and real_engine.prepare_chars == 0:
            break
        time.sleep(0.05)
    assert real_engine.prepare_chars == 0 and client.get("/v1/stats", headers=auth).json()["known_pieces"] > 2
    # Reading the file in a chat finds every piece done.
    result = client.post("/v1/anonymize", json={"session_id": "s", "interactive": False, "items": [
        {"text": text, "mode": "full", "source": "Werkzeug read"}]}, headers=auth).json()
    assert "Lukas Maier" not in result["texts"][0] and "[[PERSON_" in result["texts"][0]
    event = [e for e in real_engine.store.events("s") if e["kind"] == "anonymize"][0]["data"]
    assert event["pieces"] == event["pieces_known"] > 2
    kinds = [e["kind"] for e in real_engine.store.events()]
    assert "prepare" in kinds and "error" not in kinds
    assert "Lukas Maier" not in str([e["data"] for e in real_engine.store.events() if e["kind"] == "prepare"])
    # Held for as long as a wiki or a corpus holds the file; everything else for 30 days.
    other = "\n".join(f"Notiz {n}: Frau Dr. Petra Steiner ruft wegen Rechnung {n} an. " + "Noch mehr Text. " * 30 for n in range(30))
    assert client.post("/v1/prepare", json={"items": [{"ref": "wiki:akte/bericht.md", "text": text},
                                                      {"ref": "wiki:akte/notiz.md", "text": other}]}, headers=auth).json()["queued"] == 2
    for _ in range(200):
        if real_engine.prepare_chars == 0 and len(client.get("/v1/prepare/refs", headers=auth).json()["refs"]) == 2:
            break
        time.sleep(0.05)
    assert client.get("/v1/prepare/refs?prefix=wiki:akte/", headers=auth).json()["refs"] == ["wiki:akte/bericht.md", "wiki:akte/notiz.md"]
    known = real_engine.known
    pieces = known.count()
    known.db.execute("UPDATE detections SET used_day = used_day - 40")
    known.db.commit()
    assert real_engine.purge(30) == 0 and known.count() == pieces, "held files keep their findings however old"
    assert client.post("/v1/prepare/release", json={"refs": ["wiki:akte/notiz.md"]}, headers=auth).json()["released"] > 0
    known.db.execute("UPDATE detections SET used_day = used_day - 40")
    known.db.commit()
    real_engine.purge(30)
    assert 0 < known.count() < pieces, "the released file's findings went, the held file's stayed"
    assert client.post("/v1/prepare/release", json={"prefix": "wiki:akte/"}, headers=auth).json()["released"] > 0
    assert client.get("/v1/prepare/refs", headers=auth).json()["refs"] == []
    assert client.post("/v1/prepare/release", json={}, headers=auth).status_code == 400


def test_a_hundred_reviews_waited_for_hold_no_threads(make_engine):
    """Every open review is waited for by a held call. With a thread each, a hundred users
    looking at their review screens would leave nothing for anybody else."""
    import asyncio
    import time
    import anyio.to_thread
    import httpx
    from pii_vault.app import create_app
    engine = make_engine({"Lukas Maier": "PERSON"}, grace=60)
    app = create_app(engine, token="t")
    auth = {"Authorization": "Bearer t"}

    async def scene():
        anyio.to_thread.current_default_thread_limiter().total_tokens = 4   # far fewer threads than waiters
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://vault", headers=auth, timeout=30) as client:
            reviews = []
            for n in range(100):
                answer = (await client.post("/v1/anonymize", json={"session_id": f"chat{n}", "interactive": True, "items": [
                    {"text": "Brief an Lukas Maier", "mode": "full", "source": "Eingabe"}]})).json()
                reviews.append(answer["review"]["id"])
                assert (await client.post(f"/v1/review/{reviews[-1]}/attend")).status_code == 200
            waits = [asyncio.create_task(client.post(f"/v1/review/{review}/wait?timeout=20")) for review in reviews]
            await asyncio.sleep(0.3)
            assert not any(task.done() for task in waits)
            started = time.perf_counter()
            assert (await client.get("/health")).json()["status"] == "ok"
            other = (await client.post("/v1/anonymize", json={"session_id": "anders", "interactive": False, "items": [
                {"text": "Hallo Lukas Maier", "mode": "full", "source": "Eingabe"}]})).json()
            assert other["texts"] == ["Hallo [[PERSON_1]]"] and time.perf_counter() - started < 1.0
            # A decision ends its wait at once, the others go on waiting.
            started = time.perf_counter()
            assert (await client.post(f"/v1/review/{reviews[7]}/resolve", json={"decisions": [], "default": "once"})).status_code == 200
            assert (await asyncio.wait_for(waits[7], 2)).json() == {"status": "resolved"} and time.perf_counter() - started < 1.0
            assert sum(task.done() for task in waits) == 1
            # Nobody at the screen of a new review: it closes by itself after the grace period.
            engine.grace = 0.3
            late = (await client.post("/v1/anonymize", json={"session_id": "allein", "interactive": True, "items": [
                {"text": "Noch ein Brief an Lukas Maier", "mode": "full", "source": "Eingabe"}]})).json()["review"]["id"]
            started = time.perf_counter()
            assert (await client.post(f"/v1/review/{late}/wait?timeout=20")).json() == {"status": "unattended"}
            assert 0.2 < time.perf_counter() - started < 1.5
            assert (await client.post("/v1/review/gibt-es-nicht/wait")).json() == {"status": "not_found"}
            assert (await client.post(f"/v1/review/{reviews[8]}/wait?timeout=0.2")).json() == {"status": "waiting"}
            for task in waits:
                task.cancel()
            await asyncio.gather(*waits, return_exceptions=True)
        assert all(not review.watchers for review in engine.reviews.values()), "a waiter that left is forgotten"

    asyncio.run(scene())
