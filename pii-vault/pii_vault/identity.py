"""Who a caller is: the user management of the LLM router is asked, the vault keeps no users.

The plugin sends the user's key (`lru-…`) as bearer token. The vault asks the router's
`GET /v1/identity` with it and remembers the answer for a short while, so a request costs no
second call. The router never calls the vault.
"""
from __future__ import annotations

import hashlib
import json
import threading
import time
import urllib.error
import urllib.request

PREFIX = "lru-"


class Unreachable(Exception):
    """The router did not answer and nothing recent enough is remembered."""


def ask_router(url: str, token: str, timeout: float = 5.0) -> dict | None:
    """The router's answer, None when it does not know the key; any other trouble raises."""
    request = urllib.request.Request(url.rstrip("/") + "/v1/identity", headers={"Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            return json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as error:
        if error.code in (401, 403):
            return None
        raise


class Identity:
    """`who(key)` -> {"id", "name", "display_name", "teams": [{"id", "name"}]} or None.

    A known person is remembered for `ttl` seconds, an unknown key for `ttl_unknown`: that long a
    change in the router (key revoked, person blocked, team changed) takes to arrive here. While
    the router does not answer, a remembered person stays valid for `stale` seconds in all, so a
    restart of the router stops nobody; after that, and for keys never seen, the caller is told."""

    def __init__(self, url: str, *, ttl: float = 120.0, ttl_unknown: float = 30.0, stale: float = 900.0,
                 ask=None, clock=time.monotonic, limit: int = 10_000):
        self.url = url
        self.ttl, self.ttl_unknown, self.stale = ttl, ttl_unknown, stale
        self.ask = ask or (lambda token: ask_router(url, token))
        self.clock = clock
        self.limit = limit
        self.lock = threading.Lock()
        self.known: dict[str, tuple[float, dict | None]] = {}

    def who(self, token: str) -> dict | None:
        if not self.url or not token.startswith(PREFIX):
            return None
        key = hashlib.sha256(token.encode()).hexdigest()   # the key itself is not kept
        now = self.clock()
        with self.lock:
            held = self.known.get(key)
        if held and now - held[0] < (self.ttl if held[1] else self.ttl_unknown):
            return held[1]
        try:
            answer = self.ask(token)
        except Exception as error:  # noqa: BLE001 - whatever the trouble, the router is of no use now
            if held and held[1] and now - held[0] < self.stale:
                return held[1]
            raise Unreachable(str(error)) from error
        person = None
        if answer and isinstance(answer.get("user"), dict) and isinstance(answer["user"].get("id"), int):
            user = answer["user"]
            person = {"id": user["id"], "name": str(user.get("name") or user["id"]),
                      "display_name": str(user.get("display_name") or user.get("name") or user["id"]),
                      "teams": [{"id": team["id"], "name": str(team.get("name") or team["id"])}
                                for team in answer.get("teams") or [] if isinstance(team.get("id"), int)]}
        with self.lock:
            if len(self.known) >= self.limit:
                self.known.clear()
            self.known[key] = (now, person)
        return person
