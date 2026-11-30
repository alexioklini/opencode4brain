import json
import os
import re
import subprocess
import sys
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from pii_vault import gui as gui_module
from pii_vault.app import create_app
from pii_vault.gui import COOKIE, LIFETIME, read_password, verify_password, write_password

ROOT = Path(__file__).resolve().parent.parent
BEARER = {"Authorization": "Bearer geheim"}
ACT = {"X-PII-GUI": "1"}
PASSWORD = "richtig-langes-passwort"
KNOWN = {"Lukas Maier": "PERSON", "lukas@example.org": "EMAIL_ADDRESS"}
READS = ["/ui/api/overview", "/ui/api/chats", "/ui/api/chat?id=s1", "/ui/api/events", "/ui/api/find?q=abc",
         "/ui/api/decisions"]


class Clock:
    def __init__(self):
        self.now = 1_000_000.0

    def __call__(self):
        return self.now


@pytest.fixture
def served(make_engine, tmp_path):
    engine = make_engine(KNOWN, grace=5)
    app = create_app(engine, token="geheim", directory=tmp_path)
    app.state.gui.fail_delay = 0
    app.state.gui.clock = Clock()
    return app


@pytest.fixture
def client(served, tmp_path):
    write_password(tmp_path, PASSWORD)
    return TestClient(served, raise_server_exceptions=False)


@pytest.fixture
def user(client):
    assert client.post("/ui/api/login", json={"password": PASSWORD}, headers=ACT).status_code == 200
    return client


def engine_of(client):
    return client.app.state.engine


def diary(client, kind=None):
    return engine_of(client).store.events(kind=kind, limit=1000)


def fill(client, session_id="s1", interactive=False):
    return client.post("/v1/anonymize", headers=BEARER, json={"session_id": session_id, "interactive": interactive, "items": [
        {"text": "Lukas Maier schreibt von lukas@example.org", "mode": "full", "source": "Eingabe"}]}).json()


# ---- no password yet ------------------------------------------------------------------

def test_without_a_password_the_gui_explains_how_to_set_one_and_shows_no_data(served, tmp_path):
    client = TestClient(served)
    fill(client)
    page = client.get("/ui/")
    assert page.status_code == 200 and "set-gui-password" in page.text and "app.js" not in page.text
    assert client.get("/", follow_redirects=False).headers["location"] == "/ui/"
    assert client.get("/ui/api/session").json() == {"authenticated": False, "setup": True}
    for path in READS:
        assert client.get(path).status_code == 503
    assert client.post("/ui/api/login", json={"password": ""}, headers=ACT).status_code == 503
    assert client.post("/ui/api/login", json={"password": PASSWORD}, headers=ACT).status_code == 503
    assert client.post("/ui/api/chat/reveal", json={"id": "s1"}, headers=ACT).status_code == 503
    assert not (tmp_path / "gui_password").exists()


def test_password_file_holds_a_salted_hash_and_is_private(tmp_path):
    path = write_password(tmp_path, PASSWORD)
    assert (path.stat().st_mode & 0o777) == 0o600
    text = path.read_text()
    assert PASSWORD not in text
    record = read_password(tmp_path)
    assert record["scheme"] == "scrypt" and len(bytes.fromhex(record["salt"])) == 16
    assert verify_password(record, PASSWORD) and not verify_password(record, PASSWORD + "x")
    write_password(tmp_path, PASSWORD)
    assert read_password(tmp_path)["hash"] != record["hash"]          # a new salt every time
    (tmp_path / "gui_password").write_text("kaputt")
    assert read_password(tmp_path) is None


def test_vault_ctl_sets_the_password_without_showing_it(tmp_path):
    home = tmp_path / "home"
    env = {**os.environ, "PII_VAULT_HOME": str(home)}
    run = lambda text: subprocess.run([sys.executable, str(ROOT / "vault_ctl.py"), "set-gui-password"], input=text,
                                      capture_output=True, text=True, env=env)
    short = run("zu kurz\n")
    assert short.returncode != 0 and not (home / "gui_password").exists()
    done = run(PASSWORD + "\n")
    assert done.returncode == 0, done.stderr
    assert PASSWORD not in done.stdout + done.stderr
    assert ((home / "gui_password").stat().st_mode & 0o777) == 0o600
    assert verify_password(read_password(home), PASSWORD)


# ---- login ----------------------------------------------------------------------------

def test_wrong_password_is_refused_and_written_down_without_the_password(client):
    answer = client.post("/ui/api/login", json={"password": "falsches-passwort"}, headers=ACT)
    assert answer.status_code == 401 and "set-cookie" not in answer.headers
    assert client.get("/ui/api/overview").status_code == 401
    failed = diary(client, "gui_login_failed")
    assert len(failed) == 1 and failed[0]["data"]["failures"] == 1
    assert "falsches-passwort" not in json.dumps(diary(client))


def test_repeated_failures_lock_the_address_out(client):
    clock = client.app.state.gui.clock
    here = {**ACT, "CF-Connecting-IP": "203.0.113.7"}
    for _ in range(gui_module.MAX_FAILURES):
        assert client.post("/ui/api/login", json={"password": "falsch"}, headers=here).status_code == 401
    locked = client.post("/ui/api/login", json={"password": PASSWORD}, headers=here)      # even the right one
    assert locked.status_code == 429 and int(locked.headers["retry-after"]) > 0
    assert "set-cookie" not in locked.headers
    lockouts = diary(client, "gui_lockout")
    assert len(lockouts) == 1 and lockouts[0]["data"]["address"] == "203.0.113.7"
    # Another address is not affected, and the lock ends by itself.
    other = TestClient(client.app)
    assert other.post("/ui/api/login", json={"password": PASSWORD}, headers={**ACT, "X-Forwarded-For": "198.51.100.9, 10.0.0.1"}).status_code == 200
    clock.now += gui_module.LOCKOUT + 1
    assert client.post("/ui/api/login", json={"password": PASSWORD}, headers=here).status_code == 200


def test_a_second_lockout_lasts_longer_and_many_addresses_pause_every_login(client):
    state = client.app.state.gui
    for _ in range(gui_module.MAX_FAILURES):
        state.failed("a")
    first = state.locked_for("a")
    state.clock.now += first + 1
    for _ in range(gui_module.MAX_FAILURES):
        state.failed("a")
    assert state.locked_for("a") == 2 * first
    assert state.locked_for("b") == 0
    for number in range(gui_module.ALL_FAILURES):
        state.failed("spoofed-" + str(number))
    assert state.locked_for("b") == gui_module.ALL_LOCKOUT


def test_login_sets_a_strict_http_only_cookie_and_secure_behind_https(client):
    plain = client.post("/ui/api/login", json={"password": PASSWORD}, headers=ACT)
    cookie = plain.headers["set-cookie"]
    assert plain.status_code == 200 and cookie.startswith(COOKIE + "=")
    assert "HttpOnly" in cookie and "SameSite=strict" in cookie and "Path=/" in cookie and "Secure" not in cookie
    assert len(client.cookies[COOKIE]) >= 40
    assert client.get("/ui/api/session").json() == {"authenticated": True, "setup": False}
    assert client.get("/ui/api/overview").status_code == 200
    tunnel = TestClient(client.app).post("/ui/api/login", json={"password": PASSWORD},
                                         headers={**ACT, "X-Forwarded-Proto": "https"})
    assert "Secure" in tunnel.headers["set-cookie"] and "max-age=" in tunnel.headers["strict-transport-security"]
    assert [event["kind"] for event in diary(client, "gui_login")] == ["gui_login", "gui_login"]
    assert PASSWORD not in json.dumps(diary(client))


def test_logout_ends_the_session_on_the_server(user):
    cookie = user.cookies[COOKIE]
    assert user.post("/ui/api/logout", headers=ACT).status_code == 200
    assert user.get("/ui/api/overview").status_code == 401
    user.cookies.set(COOKIE, cookie)                 # the old cookie is worth nothing
    assert user.get("/ui/api/overview").status_code == 401
    assert len(diary(user, "gui_logout")) == 1


def test_session_expires_on_the_server_and_only_real_use_extends_it(user):
    clock = user.app.state.gui.clock
    clock.now += LIFETIME - 60
    assert user.get("/ui/api/overview").status_code == 200           # used: twelve more hours
    clock.now += LIFETIME - 60
    assert user.get("/ui/api/overview", headers={"X-PII-GUI-Background": "1"}).status_code == 200   # refresh: no extension
    clock.now += 120
    assert user.get("/ui/api/overview", headers={"X-PII-GUI-Background": "1"}).status_code == 401
    assert user.get("/ui/api/overview").status_code == 401
    assert user.get("/ui/api/session").json()["authenticated"] is False


def test_a_new_password_ends_existing_sessions(user, tmp_path):
    write_password(tmp_path, "ein-anderes-langes-passwort")
    assert user.get("/ui/api/overview").status_code == 401
    assert user.post("/ui/api/login", json={"password": PASSWORD}, headers=ACT).status_code == 401
    assert user.post("/ui/api/login", json={"password": "ein-anderes-langes-passwort"}, headers=ACT).status_code == 200


# ---- what opens what ------------------------------------------------------------------

@pytest.mark.parametrize("path", READS)
def test_data_routes_need_the_cookie_and_refuse_the_bearer_token(client, path):
    fill(client)
    assert client.get(path).status_code == 401
    assert client.get(path, headers=BEARER).status_code == 401
    client.cookies.set(COOKIE, "erfunden")
    assert client.get(path).status_code == 401


def test_actions_refuse_the_bearer_token(client):
    fill(client)
    for path, body in [("/ui/api/chat/reveal", {"id": "s1"}), ("/ui/api/chat/delete", {"id": "s1"}),
                       ("/ui/api/decisions/reveal", {}), ("/ui/api/decisions/change", {"id": 1, "decision": "confirmed"}),
                       ("/ui/api/decisions/delete", {"id": 1})]:
        assert client.post(path, json=body, headers={**BEARER, **ACT}).status_code == 401
    assert engine_of(client).findings("s1")["findings"]


def test_the_api_refuses_the_gui_cookie(user):
    for method, path in [("get", "/v1/stats"), ("get", "/v1/sessions"), ("get", "/v1/events"), ("get", "/v1/decisions"),
                         ("get", "/v1/sessions/s1/tokens"), ("delete", "/v1/sessions/s1")]:
        assert getattr(user, method)(path).status_code == 401
        assert getattr(user, method)(path, headers=ACT).status_code == 401
    assert user.post("/v1/anonymize", json={"session_id": "s", "items": []}).status_code == 401
    assert user.get("/health").json()["status"] == "ok"
    assert user.post("/pair").status_code == 403


def test_actions_need_the_header_and_the_own_origin(user):
    fill(user)
    calls = [("/ui/api/chat/reveal", {"id": "s1"}), ("/ui/api/chat/delete", {"id": "s1"}), ("/ui/api/decisions/reveal", {}),
             ("/ui/api/decisions/change", {"id": 1, "decision": "confirmed"}), ("/ui/api/decisions/delete", {"id": 1}),
             ("/ui/api/logout", None)]
    for path, body in calls:
        assert user.post(path, json=body).status_code == 403
        assert user.post(path, json=body, headers={**ACT, "Origin": "https://boese.example"}).status_code == 403
    assert TestClient(user.app).post("/ui/api/login", json={"password": PASSWORD}).status_code == 403
    assert len(engine_of(user).findings("s1")["findings"]) == 2 and not diary(user, "gui_reveal")
    assert user.get("/ui/api/overview").status_code == 200           # still logged in
    own = {**ACT, "Origin": "http://testserver"}
    assert user.post("/ui/api/chat/reveal", json={"id": "s1"}, headers=own).status_code == 200
    tunnel = {**ACT, "Origin": "https://pii.example", "X-Forwarded-Host": "pii.example"}
    assert user.post("/ui/api/chat/reveal", json={"id": "s1"}, headers=tunnel).status_code == 200


def test_reading_changes_nothing(user):
    fill(user)
    engine = engine_of(user)
    engine.decide("GLOBAL", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "confirmed"}])
    before = (len(diary(user)), engine.global_epoch, engine.decisions(), engine.sessions())
    for path in READS + ["/ui/", "/ui/static/app.js", "/ui/static/app.css", "/ui/api/session",
                         "/ui/api/chat/delete?id=s1", "/ui/api/decisions/delete?id=1", "/ui/api/logout"]:
        user.get(path)
    after = (len([e for e in diary(user) if e["kind"] != "rejected"]), engine.global_epoch, engine.decisions(), engine.sessions())
    assert after == before
    assert user.get("/ui/api/overview").status_code == 200


# ---- the page -------------------------------------------------------------------------

def test_page_and_files_come_from_the_service_with_strict_headers(client):
    page = client.get("/ui/")
    assert page.status_code == 200 and '<script src="static/app.js" defer>' in page.text
    assert not re.search(r"https?://", page.text) and not re.search(r"<script(?![^>]*\bsrc=)", page.text)
    assert " style=" not in page.text and not re.search(r"\son\w+=", page.text)
    policy = page.headers["content-security-policy"]
    assert "default-src 'none'" in policy and "script-src 'self'" in policy and "frame-ancestors 'none'" in policy
    assert "unsafe" not in policy
    for response in (page, client.get("/ui/static/app.js"), client.get("/ui/static/app.css"), client.get("/ui/api/session"),
                     client.get("/ui/api/overview")):
        assert response.headers["x-content-type-options"] == "nosniff"
        assert response.headers["referrer-policy"] == "no-referrer"
        assert response.headers["cache-control"] == "no-store"
        assert response.headers["x-frame-options"] == "DENY"
    assert client.get("/ui/static/app.js").headers["content-type"].startswith("text/javascript")
    assert client.get("/ui/static/app.css").headers["content-type"].startswith("text/css")
    for name in ("gui.py", "..%2Fgui.py", "setup.html", "%2e%2e/app.py"):
        assert client.get("/ui/static/" + name).status_code == 404
    assert client.get("/ui", follow_redirects=False).headers["location"] == "/ui/"
    assert "content-security-policy" not in client.get("/health").headers


def test_static_files_use_nothing_from_elsewhere_and_no_markup_from_data():
    script = (ROOT / "pii_vault" / "web" / "app.js").read_text()
    style = (ROOT / "pii_vault" / "web" / "app.css").read_text()
    assert not re.search(r"https?://", script + style) and "@import" not in style and "url(" not in style
    for forbidden in ("innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "localStorage"):
        assert forbidden not in script


# ---- chats ----------------------------------------------------------------------------

def test_overview_counts_and_request_latency(user):
    fill(user)
    fill(user, "s2", interactive=True)
    engine_of(user).decide("GLOBAL", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "confirmed"}])
    user.get("/v1/stats")                                       # rejected: no token
    data = user.get("/ui/api/overview").json()
    assert data["status"] == "ok" and data["version"] and data["started_at"]
    assert data["chats"] == 2 and data["values"] == 2 and data["values_by_type"] == {"PERSON": 1, "EMAIL_ADDRESS": 1}
    assert data["decisions"]["confirmed"] == 1
    assert data["open_reviews"] == [{"session_id": "s2", "id": data["open_reviews"][0]["id"], "findings": 2, "attended": False}]
    assert data["rejected_24h"] == 1 and data["errors_24h"] == 0 and data["last_24h"]["anonymize"] == 2
    for part in ("total", "lock_wait_ms", "detect_ms", "mask_ms"):
        assert data["latency"][part]["count"] == 2
        assert 0 <= data["latency"][part]["median"] <= data["latency"][part]["p95"] <= data["latency"][part]["max"]
    assert {"detections", "masked", "hits", "misses"} <= set(data["cache"])
    assert "Lukas" not in json.dumps(data)


def test_chat_list_with_counts_review_and_search(user):
    fill(user, "ses_alpha")
    fill(user, "ses_beta", interactive=True)
    user.get("/v1/sessions/ses_alpha/tokens")                   # rejected, and the path names the chat
    data = user.get("/ui/api/chats").json()
    chats = {chat["session_id"]: chat for chat in data["chats"]}
    assert data["total"] == 2 and set(chats) == {"ses_alpha", "ses_beta"}
    assert chats["ses_alpha"]["findings"] == 2 and chats["ses_alpha"]["review"] is None and chats["ses_alpha"]["errors"] == 1
    assert chats["ses_alpha"]["how"] == {"open": 0, "auto": 2, "known": 0, "user": 0, "fp_known": 0, "fp_user": 0}
    assert chats["ses_alpha"]["placements"] == 2
    # Asked about and not decided yet: found, though nothing is masked.
    assert chats["ses_beta"]["findings"] == 2 and chats["ses_beta"]["how"]["open"] == 2 and chats["ses_beta"]["placements"] == 0
    assert chats["ses_beta"]["review"]["findings"] == 2 and chats["ses_beta"]["errors"] == 0
    assert chats["ses_alpha"]["last_activity"] and chats["ses_alpha"]["events"] >= 1
    assert [chat["session_id"] for chat in user.get("/ui/api/chats?q=BETA").json()["chats"]] == ["ses_beta"]
    assert user.get("/ui/api/chats?q=gibtsnicht").json() == {"chats": [], "total": 0}
    assert "Lukas" not in json.dumps(data)


def test_values_are_hidden_until_revealed_and_the_reveal_is_in_the_diary(user):
    fill(user)
    hidden = user.get("/ui/api/chat?id=s1")
    assert hidden.status_code == 200 and "Lukas" not in hidden.text and "example.org" not in hidden.text
    values = {value["token"]: value for value in hidden.json()["values"]}
    assert values["[[PERSON_1]]"] == {"token": "[[PERSON_1]]", "entity_type": "PERSON", "spellings": 1, "masked": True,
                                      "rating": "open", "how": "auto"}
    assert user.get("/ui/api/chat?id=s1&reveal=1").text == hidden.text      # no reveal by address
    assert not diary(user, "gui_reveal")
    shown = user.post("/ui/api/chat/reveal", json={"id": "s1"}, headers=ACT).json()
    person = next(value for value in shown["values"] if value["token"] == "[[PERSON_1]]")
    assert person["surfaces"] == [{"token": "[[PERSON_1]]", "text": "Lukas Maier"}]
    reveals = diary(user, "gui_reveal")
    assert len(reveals) == 1 and reveals[0]["session_id"] == "s1" and reveals[0]["data"]["values"] == 2
    assert reveals[0]["request_id"] and "Lukas" not in json.dumps(reveals)
    assert user.get("/ui/api/chat?id=unbekannt").status_code == 404
    assert user.post("/ui/api/chat/reveal", json={"id": "unbekannt"}, headers=ACT).status_code == 404
    assert "unbekannt" not in engine_of(user).vaults


def test_chat_timeline_shows_requests_reviews_and_made_up_placeholders(user):
    review = fill(user, "s1", interactive=True)["review"]
    user.post(f"/v1/review/{review['id']}/attend", headers=BEARER)
    user.post(f"/v1/review/{review['id']}/resolve", headers=BEARER, json={"decisions": [], "default": "confirmed"})
    user.post("/v1/deanonymize", headers=BEARER, json={"session_id": "s1", "texts": ["[[PERSON_1]] und [[PERSON_9]]"]})
    fill(user, "s2")
    events = user.get("/ui/api/events?chat=s1").json()["events"]
    kinds = [event["kind"] for event in events]
    assert set(kinds) >= {"anonymize", "review_opened", "review_attended", "review_resolved", "deanonymize"}
    assert all(event["session_id"] == "s1" for event in events)
    assert next(e for e in events if e["kind"] == "deanonymize")["data"]["unknown_placeholders"] == ["[[PERSON_9]]"]
    request = next(e for e in events if e["kind"] == "anonymize")
    assert request["duration_ms"] is not None and {"lock_wait_ms", "detect_ms", "mask_ms"} <= set(request["data"])
    only = user.get("/ui/api/events?chat=s1&kind=review_resolved").json()
    assert [e["kind"] for e in only["events"]] == ["review_resolved"] and "anonymize" in only["kinds"]
    newest = events[0]["id"]
    assert user.get(f"/ui/api/events?after={newest}&chat=s1").json()["events"] == []
    assert [e["id"] for e in user.get(f"/ui/api/events?chat=s1&before={newest}&limit=1").json()["events"]] == [events[1]["id"]]
    assert len(user.get("/ui/api/events?since_minutes=5").json()["events"]) > len(events)
    assert user.get("/ui/api/events?start=2000-01-01T00:00&end=2000-01-02T00:00").json()["events"] == []
    assert len(user.get("/ui/api/events?start=2000-01-01T00:00&end=2999-01-01T00:00&chat=s1").json()["events"]) == len(events)
    assert user.get("/ui/api/events?start=gestern").status_code == 400


def test_deleting_a_chat_goes_through_the_engine_and_is_written_down(user, monkeypatch):
    fill(user)
    fill(user, "s2")
    engine = engine_of(user)
    calls = []
    original = engine.delete_session
    monkeypatch.setattr(engine, "delete_session", lambda session_id: (calls.append(session_id), original(session_id))[1])
    assert user.post("/ui/api/chat/delete", json={"id": "s1"}, headers=ACT).json()["status"] == "deleted"
    assert calls == ["s1"]
    assert engine.findings("s1")["findings"] == [] and len(engine.findings("s2")["findings"]) == 2
    action = diary(user, "gui_action")
    assert len(action) == 1 and action[0]["session_id"] == "s1" and action[0]["data"]["action"] == "chat_deleted"
    assert user.post("/ui/api/chat/delete", json={"id": "nie-gesehen"}, headers=ACT).status_code == 404
    assert calls == ["s1"]


# ---- errors ---------------------------------------------------------------------------

def test_a_failed_request_is_found_by_the_id_the_user_was_given(user, monkeypatch):
    fill(user)
    engine = engine_of(user)

    def broken(text, mode):
        raise RuntimeError("Modell nicht geladen")

    monkeypatch.setattr(engine.detector, "analyze", broken)
    failed = user.post("/v1/anonymize", headers=BEARER, json={"session_id": "s3", "items": [{"text": "Neuer Text", "mode": "full"}]})
    assert failed.status_code == 500
    request_id = re.search(r"Vorgang (\w+)", failed.json()["detail"]).group(1)
    user.get("/v1/stats")                                        # a rejected request
    user.get("/gibt/es/nicht")                                   # an unknown address
    for query in (request_id, "Vorgang " + request_id, request_id[:6]):
        found = user.get("/ui/api/find", params={"q": query}).json()
        assert [event["request_id"] for event in found["events"]] == [request_id]
        event = found["events"][0]
        assert event["kind"] == "error" and event["data"]["path"] == "/v1/anonymize"
        assert event["data"]["error"] == "RuntimeError" and event["data"]["message"] == "Modell nicht geladen"
        assert "in broken" in event["data"]["traceback"] and "RuntimeError" in event["data"]["traceback"]
    problems = user.get("/ui/api/events?problems=1").json()["events"]
    assert [event["kind"] for event in problems] == ["rejected", "rejected", "error"]          # newest first
    assert [e["data"].get("status") for e in user.get("/ui/api/events?problems=1&no404=1").json()["events"]] == [401, None]
    assert [e["kind"] for e in user.get("/ui/api/events?problems=1&kind=error").json()["events"]] == ["error"]
    assert user.get("/ui/api/events", params={"request_id": request_id}).json()["events"][0]["kind"] == "error"
    assert user.get("/ui/api/overview").json()["last_errors"][0]["request_id"] == request_id
    assert user.get("/ui/api/overview").json()["errors_24h"] == 1
    assert user.get("/ui/api/find?q=%25").json()["events"] == []       # no wildcards from outside
    assert [chat["session_id"] for chat in user.get("/ui/api/find?q=s1").json()["chats"]] == ["s1"]


# ---- decisions ------------------------------------------------------------------------

def test_decisions_list_hides_texts_and_filters(user):
    fill(user)
    engine = engine_of(user)
    engine.decide("s1", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "confirmed"},
                         {"entity_type": "EMAIL_ADDRESS", "text": "lukas@example.org", "decision": "once"}])
    engine.decide("GLOBAL", [{"entity_type": "PERSON", "text": "Bash", "decision": "false_positive"}])
    listed = user.get("/ui/api/decisions")
    assert "Lukas" not in listed.text and "example.org" not in listed.text
    data = listed.json()
    assert len(data["decisions"]) == 3 and all(entry["text"] is None for entry in data["decisions"])
    assert data["types"] == ["EMAIL_ADDRESS", "PERSON"]
    assert [e["session_id"] for e in user.get("/ui/api/decisions?scope=chats").json()["decisions"]] == ["s1"]
    assert len(user.get("/ui/api/decisions?scope=global").json()["decisions"]) == 2
    assert [e["entity_type"] for e in user.get("/ui/api/decisions?scope=s1").json()["decisions"]] == ["EMAIL_ADDRESS"]
    assert len(user.get("/ui/api/decisions?entity_type=PERSON").json()["decisions"]) == 2
    assert [e["decision"] for e in user.get("/ui/api/decisions?q=bas").json()["decisions"]] == ["false_positive"]
    shown = user.post("/ui/api/decisions/reveal", json={"entity_type": "PERSON"}, headers=ACT).json()
    assert sorted(entry["text"] for entry in shown["decisions"]) == ["Bash", "Lukas Maier"]
    reveal = diary(user, "gui_reveal")
    assert len(reveal) == 1 and reveal[0]["data"]["what"] == "decisions" and "Lukas" not in json.dumps(reveal)


def test_changing_and_deleting_a_decision_goes_through_the_engine(user, monkeypatch):
    fill(user)
    engine = engine_of(user)
    engine.decide("s1", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "confirmed"}])
    calls = []
    original = engine.decide
    monkeypatch.setattr(engine, "decide", lambda scope, entries: (calls.append((scope, entries)), original(scope, entries))[1])
    masked = "[[PERSON_1]] schreibt von [[EMAIL_ADDRESS_1]]"
    assert fill(user)["texts"] == [masked]
    entry = user.get("/ui/api/decisions").json()["decisions"][0]
    epoch = engine.global_epoch

    assert user.post("/ui/api/decisions/change", json={"id": entry["id"], "decision": "false_positive"}, headers=ACT).status_code == 200
    assert calls == [("GLOBAL", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "false_positive"}])]
    assert engine.global_epoch > epoch                                   # cached maskings are void
    assert fill(user)["texts"] == ["Lukas Maier schreibt von [[EMAIL_ADDRESS_1]]"]
    assert user.get("/ui/api/decisions").json()["decisions"][0]["decision"] == "false_positive"

    assert user.post("/ui/api/decisions/change", json={"id": entry["id"], "decision": "confirmed"}, headers=ACT).status_code == 200
    assert fill(user)["texts"] == [masked]
    assert user.post("/ui/api/decisions/change", json={"id": entry["id"], "decision": "weg"}, headers=ACT).status_code == 400

    assert user.post("/ui/api/decisions/delete", json={"id": entry["id"]}, headers=ACT).json() == {"status": "deleted"}
    assert calls[-1] == ("GLOBAL", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "reset"}])
    assert user.get("/ui/api/decisions").json()["decisions"] == []
    assert user.post("/ui/api/decisions/delete", json={"id": entry["id"]}, headers=ACT).status_code == 404
    assert user.post("/ui/api/decisions/change", json={"id": entry["id"], "decision": "confirmed"}, headers=ACT).status_code == 404
    actions = [event["data"] for event in reversed(diary(user, "gui_action"))]
    assert [(a["action"], a.get("decision")) for a in actions] == [("decision_changed", "false_positive"),
                                                                 ("decision_changed", "confirmed"), ("decision_deleted", None)]
    assert "Lukas" not in json.dumps(actions)


def test_a_decision_for_one_chat_becomes_general_when_changed(user):
    fill(user)
    engine = engine_of(user)
    engine.decide("s1", [{"entity_type": "PERSON", "text": "Lukas Maier", "decision": "once"}])
    entry = user.get("/ui/api/decisions").json()["decisions"][0]
    assert entry["scope"] == "chat" and entry["session_id"] == "s1"
    assert user.post("/ui/api/decisions/change", json={"id": entry["id"], "decision": "false_positive"}, headers=ACT).json()["scope"] == "global"
    now = user.get("/ui/api/decisions").json()["decisions"]
    assert [(e["scope"], e["decision"]) for e in now] == [("global", "false_positive")]
    assert fill(user)["texts"] == ["Lukas Maier schreibt von [[EMAIL_ADDRESS_1]]"]


def test_a_chat_whose_findings_were_all_false_positives_shows_them(user):
    engine = engine_of(user)
    text = [{"text": "Brief an Lukas Maier, lukas@example.org", "mode": "full", "source": "Eingabe"}]
    review = engine.anonymize("ses_fp", text, True)["review"]
    engine.resolve_review(review["id"], {1: "false_positive"}, "confirmed")
    engine.anonymize("ses_fp", text, False)
    engine.anonymize("ses_later", text, False)                 # another chat: both decisions hold for it
    chats = {chat["session_id"]: chat for chat in user.get("/ui/api/chats").json()["chats"]}
    assert chats["ses_fp"]["findings"] == 2 and chats["ses_fp"]["placements"] == 1
    assert chats["ses_fp"]["how"] == {"open": 0, "auto": 0, "known": 0, "user": 1, "fp_known": 0, "fp_user": 1}
    assert chats["ses_later"]["how"] == {"open": 0, "auto": 0, "known": 1, "user": 0, "fp_known": 1, "fp_user": 0}
    hidden = user.get("/ui/api/chat?id=ses_fp")
    assert "Lukas" not in hidden.text and "example.org" not in hidden.text
    chat = hidden.json()
    assert chat["finding_count"] == 2 and chat["value_count"] == 1 and chat["placements"] == 1 and chat["how"]["fp_user"] == 1
    free = [value for value in chat["values"] if not value["token"]]
    assert len(free) == 1 and free[0]["how"] == "fp_user" and free[0]["rating"] == "false_positive" and not free[0]["masked"]
    shown = user.post("/ui/api/chat/reveal", json={"id": "ses_fp"}, headers=ACT).json()
    texts = {surface["text"] for value in shown["values"] for surface in value.get("surfaces", [])}
    assert texts == {"Lukas Maier", "lukas@example.org"}
    engine.delete_session("ses_fp")
    assert "ses_fp" not in {c["session_id"] for c in user.get("/ui/api/chats").json()["chats"] if c["findings"]}
