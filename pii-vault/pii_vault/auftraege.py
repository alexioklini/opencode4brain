"""Jobs from the LLM router (docs/plan-loeschen-dsgvo.md, stage 4). The router never calls the PII
service; the service fetches its jobs, as the devices do:

    GET  {PII_VAULT_ROUTER_URL}/v1/pii/auftraege            → {"auftraege": [{id, art, nutzlast}]}
    POST {PII_VAULT_ROUTER_URL}/v1/pii/auftraege/{id}       ← {stand, ergebnis, detail}

with the key PII_VAULT_ROUTER_TOKEN (»Zugang für den PII-Dienst« in the router). Kinds:
    nutzer-loeschen  {user_id}                  → erase_user
    dsgvo-suche      {begriffe: [..]}           → search (places only, no values)
    dsgvo-loeschen   {funde: [{art, ref}, ..]}  → erase_hits
Without the key nothing is fetched and the service works as before. A job that fails is answered
with stand »fehler« and its reason (no values in it).
"""

from __future__ import annotations

import json
import logging
import os
import threading
import urllib.error
import urllib.request

from . import datenschutz

log = logging.getLogger("pii_vault")


def handle(engine, job: dict) -> dict:
    kind, load = job.get("art"), job.get("nutzlast") or {}
    if kind == "nutzer-loeschen":
        return datenschutz.erase_user(engine, int(load["user_id"]))
    if kind == "dsgvo-suche":
        return {"funde": datenschutz.search(engine, list(load.get("begriffe") or []))}
    if kind == "dsgvo-loeschen":
        done = datenschutz.erase_hits(engine, list(load.get("funde") or []))
        # the check afterwards: the same terms once more over what is left
        left = datenschutz.search(engine, list(load.get("begriffe") or [])) if load.get("begriffe") else []
        return {"geloescht": done, "rest": len(left)}
    raise ValueError("unbekannte Art: " + str(kind))


class Jobs:
    def __init__(self, engine, url: str, token: str, every: float = 60.0, opener=None):
        self.engine, self.url, self.token, self.every = engine, url.rstrip("/"), token, every
        self.open = opener or urllib.request.urlopen
        self.stop = threading.Event()
        self.last_ok = ""

    def _call(self, method: str, path: str, body: dict | None = None) -> dict:
        data = None if body is None else json.dumps(body).encode("utf-8")
        req = urllib.request.Request(self.url + path, data=data, method=method,
                                     headers={"Authorization": "Bearer " + self.token, "Content-Type": "application/json"})
        with self.open(req, timeout=30) as res:
            raw = res.read()
        return json.loads(raw or b"{}")

    def once(self) -> int:
        """Fetches and works off the waiting jobs; returns how many were answered."""
        try:
            jobs = self._call("GET", "/v1/pii/auftraege").get("auftraege") or []
        except urllib.error.HTTPError as err:
            if err.code == 404:
                return 0   # a router without the channel: quiet
            log.warning("Aufträge vom Router: HTTP %s", err.code)
            return 0
        except (OSError, ValueError) as err:
            log.warning("Aufträge vom Router nicht erreichbar: %s", err)
            return 0
        done = 0
        for job in jobs:
            job_id = str(job.get("id") or "")
            if not job_id or "/" in job_id:
                continue
            try:
                answer = {"stand": "beantwortet", "ergebnis": handle(self.engine, job)}
            except Exception as err:  # noqa: BLE001 - the router hears of every failure
                log.exception("Auftrag %s (%s) gescheitert", job_id, job.get("art"))
                answer = {"stand": "fehler", "detail": type(err).__name__ + ": " + str(err)[:300]}
            try:
                self._call("POST", "/v1/pii/auftraege/" + job_id, answer)
                done += 1
            except (OSError, ValueError) as err:
                log.warning("Antwort auf Auftrag %s nicht angekommen: %s", job_id, err)
        return done

    def run(self) -> None:
        while not self.stop.wait(self.every):
            self.once()

    def start(self) -> threading.Thread:
        thread = threading.Thread(target=self.run, name="pii-auftraege", daemon=True)
        thread.start()
        return thread


def start_from_env(engine) -> Jobs | None:
    url, token = os.environ.get("PII_VAULT_ROUTER_URL", "").strip(), os.environ.get("PII_VAULT_ROUTER_TOKEN", "").strip()
    if not url or not token:
        return None
    jobs = Jobs(engine, url, token, every=float(os.environ.get("PII_VAULT_JOBS_EVERY", 60)))
    jobs.start()
    return jobs
