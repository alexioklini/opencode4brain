"""Web GUI of the PII vault: watch chats, find failures, manage remembered decisions.

It is meant to be reachable from the internet, so it has its own login (a password, of which
only a salted scrypt hash is stored), cookie sessions that live in this process, a lockout
after repeated failures, and a custom header on everything that changes state. Its data routes
(/ui/api/...) accept the cookie only; the bearer token of /v1/... is neither needed nor taken.
"""
from __future__ import annotations

import hashlib
import hmac
import json
import os
import secrets
import threading
import time
import unicodedata
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit
from zoneinfo import ZoneInfo

from fastapi import APIRouter, Depends, FastAPI, HTTPException, Request
from fastapi.responses import HTMLResponse, JSONResponse, RedirectResponse, Response
from pydantic import BaseModel, Field

from . import __version__
from .vault import GLOBAL, HOWS, level

WEB = Path(__file__).resolve().parent / "web"
STATIC = {"app.js": "text/javascript; charset=utf-8", "app.css": "text/css; charset=utf-8"}
PASSWORD_FILE = "gui_password"
COOKIE = "pii_vault_gui"
LIFETIME = 12 * 3600            # a session ends 12 hours after the last thing its user did
MIN_PASSWORD = 12
MAX_FAILURES = 5                # wrong passwords from one address ...
FAILURE_WINDOW = 15 * 60        # ... within this time lock that address out
LOCKOUT = 15 * 60               # doubles with every further lockout
LOCKOUT_MAX = 12 * 3600
ALL_FAILURES = 50               # wrong passwords from all addresses together ...
ALL_WINDOW = 10 * 60            # ... within this time pause every login
ALL_LOCKOUT = 10 * 60
PROBLEMS = ("error", "rejected")
VIENNA = ZoneInfo("Europe/Vienna")
SETUP_NOTICE = "Für die Weboberfläche ist noch kein Passwort gesetzt."
CSP = ("default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; "
       "form-action 'self'; base-uri 'none'; frame-ancestors 'none'")


# ---- password ---------------------------------------------------------------------
# vault_ctl.py writes the same file with the same parameters; it cannot import this module
# because it must run with the standard library alone.

def _secret(password: str) -> bytes:
    return unicodedata.normalize("NFKC", password).encode("utf-8")


def hash_password(password: str) -> dict:
    salt = secrets.token_bytes(16)
    n, r, p = 2 ** 15, 8, 1
    digest = hashlib.scrypt(_secret(password), salt=salt, n=n, r=r, p=p, maxmem=128 * 1024 * 1024, dklen=32)
    return {"scheme": "scrypt", "n": n, "r": r, "p": p, "salt": salt.hex(), "hash": digest.hex()}


def write_password(directory: Path, password: str) -> Path:
    """Stores the salted hash, readable by the owner only. The password itself is kept nowhere."""
    directory.mkdir(parents=True, exist_ok=True)
    path = directory / PASSWORD_FILE
    temporary = directory / (PASSWORD_FILE + "." + secrets.token_hex(4))
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as handle:
        handle.write(json.dumps(hash_password(password)) + "\n")
    os.replace(temporary, path)
    os.chmod(path, 0o600)
    return path


def read_password(directory: Path) -> dict | None:
    try:
        record = json.loads((directory / PASSWORD_FILE).read_text())
        if record.get("scheme") != "scrypt":
            return None
        bytes.fromhex(record["salt"]), bytes.fromhex(record["hash"])
        int(record["n"]), int(record["r"]), int(record["p"])
        return record
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        return None


def verify_password(record: dict, password: str) -> bool:
    try:
        expected = bytes.fromhex(record["hash"])
        given = hashlib.scrypt(_secret(password), salt=bytes.fromhex(record["salt"]), n=int(record["n"]),
                               r=int(record["r"]), p=int(record["p"]), maxmem=256 * 1024 * 1024, dklen=len(expected))
    except (ValueError, KeyError, TypeError):
        return False
    return hmac.compare_digest(given, expected)


# ---- request bodies -----------------------------------------------------------------

class LoginBody(BaseModel):
    password: str = Field(max_length=1024)


class ChatBody(BaseModel):
    id: str = Field(min_length=1, max_length=200)


class DecisionFilter(BaseModel):
    scope: str = Field(default="", max_length=200)
    entity_type: str = Field(default="", max_length=64)
    q: str = Field(default="", max_length=200)


class DecisionChange(BaseModel):
    id: int
    decision: str


class DecisionRef(BaseModel):
    id: int


class TypeChange(BaseModel):
    entity_type: str = Field(min_length=1, max_length=64)
    state: str = Field(max_length=20)


# ---- helpers ------------------------------------------------------------------------

def utc_text(moment: datetime) -> str:
    """The form in which the diary stores its time stamps (UTC)."""
    return moment.astimezone(timezone.utc).strftime("%Y-%m-%d %H:%M:%S.") + f"{moment.microsecond // 1000:03d}"


def local_to_utc(value: str) -> str | None:
    """'2026-11-29T10:15' as typed into the page, meant in Vienna time."""
    try:
        return utc_text(datetime.fromisoformat(value).replace(tzinfo=VIENNA))
    except (ValueError, TypeError):
        return None


def percentile(values: list[float], share: float) -> float | None:
    if not values:
        return None
    ordered = sorted(values)
    return round(ordered[min(len(ordered) - 1, max(0, int(round(share * (len(ordered) - 1)))))], 1)


def client_address(request: Request) -> str:
    """Who is knocking, for the lockout only. Behind a tunnel the peer is the tunnel itself,
    so the address it reports is taken."""
    forwarded = request.headers.get("cf-connecting-ip") or request.headers.get("x-forwarded-for", "").split(",")[0]
    address = forwarded.strip() or (request.client.host if request.client else "") or "unbekannt"
    return address[:64]


def over_https(request: Request) -> bool:
    return request.headers.get("x-forwarded-proto", "").split(",")[0].strip().lower() == "https" \
        or request.url.scheme == "https"


class Gui:
    def __init__(self, engine, directory: Path, clock=time.time):
        self.engine = engine
        self.store = engine.store
        self.directory = directory
        self.clock = clock                  # seconds; tests move it
        self.fail_delay = 1.0               # every wrong password costs this long
        self.started = utc_text(datetime.now(timezone.utc))
        self.sessions: dict[str, dict] = {}
        self.attempts: dict[str, dict] = {}
        self.all_failures: list[float] = []
        self.all_locked_until = 0.0
        self.mutex = threading.Lock()
        self.hashing = threading.Lock()     # one scrypt at a time: it costs memory and CPU

    # ---- diary ----------------------------------------------------------------------

    def note(self, kind: str, session_id: str = "", request: Request | None = None, **data) -> None:
        request_id = getattr(request.state, "request_id", "") if request is not None else ""
        if request is not None:
            data.setdefault("address", client_address(request))
        self.store.event(kind, session_id, request_id, None, **data)

    # ---- login ----------------------------------------------------------------------

    def locked_for(self, address: str) -> float:
        now = self.clock()
        with self.mutex:
            entry = self.attempts.get(address)
            return max(0.0, (entry["until"] if entry else 0.0) - now, self.all_locked_until - now)

    def failed(self, address: str) -> tuple[int, float, float]:
        """Counts a wrong password. Returns (failures of this address, seconds it is now locked,
        seconds every login is now paused)."""
        now = self.clock()
        with self.mutex:
            if len(self.attempts) > 5000:
                for key in [k for k, e in self.attempts.items() if e["until"] <= now and now - e["seen"] > FAILURE_WINDOW]:
                    del self.attempts[key]
                for key in sorted(self.attempts, key=lambda k: self.attempts[k]["seen"])[:max(0, len(self.attempts) - 5000)]:
                    del self.attempts[key]
            entry = self.attempts.setdefault(address, {"failures": [], "lockouts": 0, "until": 0.0, "seen": now})
            if now - entry["seen"] > 24 * 3600:
                entry["lockouts"] = 0
            entry["seen"] = now
            entry["failures"] = [t for t in entry["failures"] if now - t < FAILURE_WINDOW] + [now]
            count, locked, paused = len(entry["failures"]), 0.0, 0.0
            if count >= MAX_FAILURES:
                entry["lockouts"] += 1
                locked = min(LOCKOUT * 2 ** (entry["lockouts"] - 1), LOCKOUT_MAX)
                entry["until"] = now + locked
                entry["failures"] = []
            self.all_failures = [t for t in self.all_failures if now - t < ALL_WINDOW] + [now]
            if len(self.all_failures) >= ALL_FAILURES:
                paused = ALL_LOCKOUT
                self.all_locked_until = now + paused
                self.all_failures = []
            return count, locked, paused

    def open_session(self, record: dict, address: str) -> str:
        now = self.clock()
        session_id = secrets.token_urlsafe(32)
        with self.mutex:
            for key in [k for k, s in self.sessions.items() if s["expires"] <= now]:
                del self.sessions[key]
            self.attempts.pop(address, None)
            self.sessions[session_id] = {"expires": now + LIFETIME, "stamp": record["hash"], "address": address}
        return session_id

    def session(self, request: Request) -> dict:
        """The session behind the cookie, or 401. The bearer token of the API opens nothing here."""
        record = read_password(self.directory)
        if record is None:
            raise HTTPException(status_code=503, detail=SETUP_NOTICE)
        cookie = request.cookies.get(COOKIE) or ""
        now = self.clock()
        with self.mutex:
            session = self.sessions.get(cookie)
            # A new password ends every session that was opened with the old one.
            if session is not None and (session["expires"] <= now or session["stamp"] != record["hash"]):
                del self.sessions[cookie]
                session = None
            if session is None:
                raise HTTPException(status_code=401, detail="Nicht angemeldet")
            # The page's own refreshing does not keep a forgotten tab logged in.
            if "x-pii-gui-background" not in request.headers:
                session["expires"] = now + LIFETIME
        return session

    @staticmethod
    def own_request(request: Request) -> None:
        """Against cross-site requests: a header no foreign page can send, and the page's own origin."""
        if request.headers.get("x-pii-gui") != "1":
            raise HTTPException(status_code=403, detail="Die Kopfzeile X-PII-GUI fehlt")
        origin = request.headers.get("origin")
        if origin:
            hosts = {request.headers.get(name, "").lower() for name in ("host", "x-forwarded-host")} - {""}
            if urlsplit(origin).netloc.lower() not in hosts:
                raise HTTPException(status_code=403, detail="Die Anfrage kommt von einer fremden Seite")

    def acting(self, request: Request) -> dict:
        self.own_request(request)
        return self.session(request)

    # ---- queries (read only) --------------------------------------------------------

    def rows(self, sql: str, values: tuple = ()) -> list[tuple]:
        with self.store.lock:
            return self.store.db.execute(sql, values).fetchall()

    @staticmethod
    def event_row(row: tuple) -> dict:
        try:
            data = json.loads(row[6] or "{}")
        except ValueError:
            data = {"raw": row[6]}
        return {"id": row[0], "ts": row[1], "session_id": row[2], "kind": row[3], "request_id": row[4],
                "duration_ms": row[5], "data": data if isinstance(data, dict) else {"value": data}}

    def events(self, *, kind: str = "", chat: str = "", request_id: str = "", problems: bool = False,
               no404: bool = False, since_minutes: int = 0, start: str = "", end: str = "",
               before: int = 0, after: int = 0, limit: int = 200) -> list[dict]:
        where, values = [], []
        if problems:
            where.append("kind IN (%s)" % ",".join("?" * len(PROBLEMS)))
            values += PROBLEMS
        if kind:
            where.append("kind=?")
            values.append(kind)
        if chat:
            # Failed requests are written down without their chat; the path names it for some.
            where.append("(session_id=? OR (session_id='' AND (instr(data, ?)>0 OR instr(data, ?)>0)))")
            values += [chat, '"path": "/v1/sessions/' + chat + '/', '"path": "/v1/sessions/' + chat + '"']
        if request_id:
            where.append("request_id LIKE ? ESCAPE '\\'")
            values.append(request_id.replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_") + "%")
        if no404:
            where.append("NOT (kind='rejected' AND instr(data, '\"status\": 404')>0)")
        if since_minutes > 0:
            where.append("ts>=?")
            values.append(utc_text(datetime.now(timezone.utc) - timedelta(minutes=since_minutes)))
        for column, value in (("ts>=?", local_to_utc(start) if start else None), ("ts<=?", local_to_utc(end) if end else None)):
            if value:
                where.append(column)
                values.append(value)
        if before > 0:
            where.append("id<?")
            values.append(before)
        if after > 0:
            where.append("id>?")
            values.append(after)
        sql = "SELECT id, ts, session_id, kind, request_id, duration_ms, data FROM events"
        rows = self.rows(sql + (" WHERE " + " AND ".join(where) if where else "") + " ORDER BY id DESC LIMIT ?",
                         (*values, max(1, min(int(limit), 1000))))
        return [self.event_row(row) for row in rows]

    def kinds(self) -> list[str]:
        return [row[0] for row in self.rows("SELECT DISTINCT kind FROM events ORDER BY kind")]

    def open_reviews(self) -> dict[str, dict]:
        """Open reviews by chat; counts only, their findings hold real values."""
        return {review["session_id"]: {"id": review["id"], "findings": len(review.get("items") or []),
                                       "attended": bool(review.get("attended"))}
                for review in self.engine.pending_reviews(None)}

    def chats(self, query: str = "") -> list[dict]:
        chats: dict[str, dict] = {}

        def chat(session_id: str) -> dict:
            # findings: everything found in the chat, by how it was settled (vault.HOWS);
            # placements: the most placeholders one request of the chat carried.
            return chats.setdefault(session_id, {"session_id": session_id, "findings": 0, "how": dict.fromkeys(HOWS, 0),
                                                 "placements": 0, "last_value_at": None,
                                                 "last_event_at": None, "events": 0, "errors": 0, "review": None})

        with self.store.lock:
            db = self.store.db
            for session_id, how, count, last in db.execute(
                    "SELECT session_id, how, COUNT(*), MAX(created_at) FROM findings GROUP BY session_id, how"):
                entry = chat(session_id)
                entry["findings"] += count
                entry["how"][how] = entry["how"].get(how, 0) + count
                entry["last_value_at"] = max(entry["last_value_at"] or "", last or "") or None
            for session_id, placements in db.execute("SELECT session_id, placements FROM session_counts"):
                chat(session_id)["placements"] = placements
            for session_id, count, last, errors in db.execute(
                    "SELECT session_id, COUNT(*), MAX(ts), SUM(kind IN ('error','rejected')) FROM events "
                    "WHERE session_id NOT IN ('', ?) GROUP BY session_id", (GLOBAL,)):
                entry = chat(session_id)
                entry["events"], entry["last_event_at"], entry["errors"] = count, last, int(errors or 0)
            for (data,) in db.execute("SELECT data FROM events WHERE kind IN ('error','rejected') AND session_id='' "
                                      "AND instr(data, '\"path\": \"/v1/sessions/')>0 ORDER BY id DESC LIMIT 5000"):
                try:
                    parts = str(json.loads(data).get("path", "")).split("/")
                except ValueError:
                    continue
                if len(parts) > 3 and parts[3] in chats:
                    chats[parts[3]]["errors"] += 1
        for session_id, review in self.open_reviews().items():
            chat(session_id)["review"] = review
        needle = query.strip().casefold()
        found = [entry for entry in chats.values() if needle in entry["session_id"].casefold()]
        owners = self.engine.store.owners()
        for entry in found:
            entry["owner"] = (owners.get(entry["session_id"]) or {}).get("name", "")
            entry["last_activity"] = max(entry["last_value_at"] or "", entry["last_event_at"] or "") or None
        found.sort(key=lambda entry: entry["last_activity"] or "", reverse=True)
        return found

    VALUES_SHOWN = 500
    UNMASKED_SHOWN = 50   # findings without a placeholder that are listed one by one, per type and kind

    def values(self, session_id: str, reveal: bool) -> list[dict]:
        """The findings of a chat. Without `reveal` only placeholder, type and rating leave the service.
        Values a column rule decided (a table brings thousands) are one entry per column and rating
        with their number (`count`) and the column's header (`column`, not a value; since 1.5.5,
        before per type); of the others the first VALUES_SHOWN are listed. After them
        come the findings that never got a placeholder (false positives, questions still open):
        `token` is empty, `how` says what they are; many of one kind are one entry with their number."""
        found = self.engine.findings(session_id, limit=self.VALUES_SHOWN, columns="group")
        out = [{"group": True, "count": group["count"], "entity_type": group["entity_type"], "masked": bool(group["masked"]),
                "rating": group["rating"], "token": "", "spellings": 0,
                **({"column": group["column"]["label"]} if group.get("column") else {}),
                **({"examples": list(group["examples"])} if reveal else {})}
               for group in found.get("groups", [])]
        for finding in found.get("findings", []):
            surfaces = list(finding.get("surfaces") or [])
            token = finding.get("token", "")
            tokens = [token if number == 1 else token[:-2] + f"v{number}]]" for number in range(1, len(surfaces) + 1)]
            entry = {"token": token, "entity_type": finding.get("entity_type", ""), "spellings": len(surfaces),
                     "masked": bool(finding.get("masked")), "rating": finding.get("rating", ""), "how": finding.get("how", "")}
            if reveal:
                entry["surfaces"] = [{"token": t, "text": s} for t, s in zip(tokens, surfaces)]
            out.append(entry)
        without = "FROM findings f WHERE f.session_id=? AND NOT EXISTS (SELECT 1 FROM entities e WHERE e.session_id=f.session_id " \
                  "AND e.entity_type=f.entity_type AND e.norm_key=f.norm_key)"
        order = {"open": 0, "fp_user": 1, "fp_known": 2}
        kinds = sorted(self.rows("SELECT f.entity_type, f.how, COUNT(*) " + without + " GROUP BY f.entity_type, f.how", (session_id,)),
                       key=lambda row: (order.get(row[1], 9), row[0]))
        for entity_type, how, count in kinds:
            rating = "open" if how == "open" else "false_positive"
            samples = [row[0] for row in self.rows(
                "SELECT f.sample " + without + " AND f.entity_type=? AND f.how=? ORDER BY f.rowid LIMIT ?",
                (session_id, entity_type, how, self.UNMASKED_SHOWN if count <= self.UNMASKED_SHOWN else 3))]
            if count > self.UNMASKED_SHOWN:
                out.append({"group": True, "unmasked": True, "count": count, "entity_type": entity_type, "masked": False,
                            "rating": rating, "how": how, "token": "", "spellings": 0,
                            **({"examples": [sample for sample in samples if sample]} if reveal else {})})
                continue
            for sample in samples:
                entry = {"token": "", "entity_type": entity_type, "spellings": 1, "masked": False, "rating": rating, "how": how}
                if reveal:
                    entry["surfaces"] = [{"token": "", "text": sample}]
                out.append(entry)
        return out

    def chat(self, session_id: str, reveal: bool = False) -> dict | None:
        known = self.rows("SELECT (SELECT COUNT(*) FROM entities WHERE session_id=?), "
                          "(SELECT COUNT(*) FROM events WHERE session_id=?), "
                          "(SELECT COUNT(*) FROM decisions WHERE scope_id=?), "
                          "(SELECT COUNT(*) FROM findings WHERE session_id=?), "
                          "(SELECT placements FROM session_counts WHERE session_id=?)", (session_id,) * 5)[0]
        review = self.open_reviews().get(session_id)
        if session_id == GLOBAL or (not any(known) and review is None):
            return None
        how = dict.fromkeys(HOWS, 0)
        how.update(self.rows("SELECT how, COUNT(*) FROM findings WHERE session_id=? GROUP BY how", (session_id,)))
        # A chat without findings needs no vault in memory.
        values = self.values(session_id, reveal) if known[0] or known[3] else []
        return {"session_id": session_id, "values": values, "value_count": known[0], "finding_count": known[3], "how": how,
                "placements": known[4] or 0, "revealed": reveal, "events": known[1], "decisions": known[2], "review": review}

    def decisions(self, scope: str = "", entity_type: str = "", query: str = "", reveal: bool = False) -> dict:
        """scope: '' | global | users | teams | chats | a chat's id. Each entry says whom it holds
        for (`scope`: global | team | user | chat, `name`: the team or the person) and how it came
        (`origin`: '' said by that one | bestand | rule | admin). A decision "blocked" is a derived
        rule the administration lifted."""
        where, values = [], []
        if scope == "global":
            where.append("scope_id=?")
            values.append(GLOBAL)
        elif scope in ("users", "teams"):
            where.append("scope_id LIKE ?")
            values.append(scope[:-1] + ":%")
        elif scope == "chats":
            where.append("scope_id<>? AND scope_id NOT LIKE 'user:%' AND scope_id NOT LIKE 'team:%'")
            values.append(GLOBAL)
        elif scope:
            where.append("scope_id=?")
            values.append(scope)
        if entity_type:
            where.append("entity_type=?")
            values.append(entity_type)
        rows = self.rows("SELECT rowid, scope_id, entity_type, raw_sample, decision, created_at, origin FROM decisions"
                         + (" WHERE " + " AND ".join(where) if where else "") + " ORDER BY created_at DESC, rowid DESC",
                         tuple(values))
        with self.engine.lock:
            names = self.engine.store.names()
        needle = query.strip().casefold()
        out = []
        for rowid, scope_id, etype, sample, decision, created, origin in rows:
            if needle and needle not in (sample or "").casefold():
                continue
            kind = level(scope_id)
            out.append({"id": rowid, "scope": "chat" if kind == "session" else kind,
                        "session_id": scope_id if kind == "session" else "",
                        "name": names.get(scope_id, scope_id) if kind in ("user", "team") else "", "origin": origin,
                        "entity_type": etype, "decision": decision, "created_at": created, "text": sample if reveal else None})
        types = [row[0] for row in self.rows("SELECT DISTINCT entity_type FROM decisions ORDER BY entity_type")]
        return {"decisions": out, "revealed": reveal, "types": types}

    def decision(self, rowid: int) -> dict:
        rows = self.rows("SELECT scope_id, entity_type, norm_key, raw_sample, decision, origin FROM decisions WHERE rowid=?", (rowid,))
        if not rows:
            raise HTTPException(status_code=404, detail="Diese Entscheidung gibt es nicht mehr")
        return dict(zip(("scope_id", "entity_type", "norm_key", "text", "decision", "origin"), rows[0]))

    def overview(self) -> dict:
        stats = self.engine.stats()
        since = utc_text(datetime.now(timezone.utc) - timedelta(hours=24))
        with self.store.lock:
            db = self.store.db
            last_day = dict(db.execute("SELECT kind, COUNT(*) FROM events WHERE ts>=? GROUP BY kind", (since,)).fetchall())
            events = db.execute("SELECT COUNT(*) FROM events").fetchone()[0]
            chats = db.execute("SELECT COUNT(*) FROM (SELECT session_id FROM entities UNION SELECT session_id FROM events "
                               "WHERE session_id NOT IN ('', ?))", (GLOBAL,)).fetchone()[0]
            chat_decisions = db.execute("SELECT COUNT(*) FROM decisions WHERE scope_id<>? AND scope_id NOT LIKE 'user:%' "
                                        "AND scope_id NOT LIKE 'team:%'", (GLOBAL,)).fetchone()[0]
            user_decisions = db.execute("SELECT COUNT(*) FROM decisions WHERE scope_id LIKE 'user:%'").fetchone()[0]
            team_decisions = db.execute("SELECT COUNT(*) FROM decisions WHERE scope_id LIKE 'team:%' AND decision<>'blocked'").fetchone()[0]
            column_rules = db.execute("SELECT COUNT(*) FROM column_rules").fetchone()[0]
            timings = db.execute("SELECT duration_ms, data FROM events WHERE kind='anonymize' AND ts>=? "
                                 "ORDER BY id DESC LIMIT 5000", (since,)).fetchall()
            problems = db.execute("SELECT id, ts, session_id, kind, request_id, duration_ms, data FROM events "
                                  "WHERE kind='error' ORDER BY id DESC LIMIT 5").fetchall()
        parts: dict[str, list[float]] = {"total": [], "lock_wait_ms": [], "detect_ms": [], "mask_ms": []}
        for duration, data in timings:
            if duration is not None:
                parts["total"].append(float(duration))
            try:
                facts = json.loads(data or "{}")
            except ValueError:
                continue
            for name in ("lock_wait_ms", "detect_ms", "mask_ms"):
                if isinstance(facts.get(name), (int, float)):
                    parts[name].append(float(facts[name]))
        latency = {name: {"count": len(values), "median": percentile(values, 0.5), "p95": percentile(values, 0.95),
                          "max": round(max(values), 1) if values else None} for name, values in parts.items()}
        reviews = [{"session_id": session_id, **review} for session_id, review in self.open_reviews().items()]
        return {"status": "ok", "version": __version__, "started_at": self.started,
                "chats": chats, "chats_with_values": stats.get("sessions"), "values": stats.get("entities"),
                "values_by_type": stats.get("entities_by_type") or {},
                "decisions": {**(stats.get("decisions") or {}), "chat": chat_decisions, "user": user_decisions,
                              "team": team_decisions, "columns": column_rules},
                "open_reviews": reviews, "events": events, "last_24h": last_day,
                "errors_24h": last_day.get("error", 0), "rejected_24h": last_day.get("rejected", 0),
                "latency": latency, "cache": stats.get("cache") or {},
                "last_errors": [self.event_row(row) for row in problems]}


def mount(app: FastAPI, engine, directory: Path, clock=time.time) -> Gui:
    """Adds the GUI to the service: the page under /ui/, its data under /ui/api/."""
    gui = Gui(engine, directory, clock)
    app.state.gui = gui
    signed_in = [Depends(gui.session)]
    acting = [Depends(gui.acting)]
    api = APIRouter(prefix="/ui/api")

    @app.middleware("http")
    async def headers(request: Request, call_next):
        response = await call_next(request)
        path = request.url.path
        if path == "/" or path == "/ui" or path.startswith("/ui/"):
            response.headers["Content-Security-Policy"] = CSP
            response.headers["X-Content-Type-Options"] = "nosniff"
            response.headers["X-Frame-Options"] = "DENY"
            response.headers["Referrer-Policy"] = "no-referrer"
            response.headers["Cache-Control"] = "no-store"
            response.headers["X-Robots-Tag"] = "noindex, nofollow"
            response.headers["Cross-Origin-Opener-Policy"] = "same-origin"
            response.headers["Cross-Origin-Resource-Policy"] = "same-origin"
            response.headers["Permissions-Policy"] = "camera=(), microphone=(), geolocation=()"
            if over_https(request):
                response.headers["Strict-Transport-Security"] = "max-age=31536000"
        return response

    def page(name: str, status: int = 200) -> HTMLResponse:
        return HTMLResponse((WEB / name).read_text(encoding="utf-8"), status_code=status)

    @app.get("/", include_in_schema=False)
    def root():
        return RedirectResponse("/ui/", status_code=302)

    @app.get("/ui", include_in_schema=False)
    def without_slash():
        return RedirectResponse("/ui/", status_code=302)

    @app.get("/ui/", include_in_schema=False)
    def index():
        """The page itself holds no data. Without a password it only says how to set one."""
        if read_password(directory) is None:
            return page("setup.html")
        return page("index.html")

    @app.get("/ui/static/{name}", include_in_schema=False)
    def static(name: str):
        if name not in STATIC:
            raise HTTPException(status_code=404, detail="Nicht gefunden")
        return Response((WEB / name).read_bytes(), media_type=STATIC[name])

    # ---- login ----------------------------------------------------------------------

    @api.get("/session")
    def session_state(request: Request):
        """Tells the page whether to show the login. Never an error, so it leaves no trace in the diary."""
        if read_password(directory) is None:
            return {"authenticated": False, "setup": True}
        try:
            gui.session(request)
        except HTTPException:
            return {"authenticated": False, "setup": False}
        return {"authenticated": True, "setup": False}

    @api.post("/login", dependencies=[Depends(gui.own_request)])
    def login(body: LoginBody, request: Request):
        record = read_password(directory)
        if record is None:
            raise HTTPException(status_code=503, detail=SETUP_NOTICE)
        address = client_address(request)
        wait = gui.locked_for(address)
        if wait > 0:
            return JSONResponse({"detail": "Zu viele Fehlversuche. Die Anmeldung ist vorübergehend gesperrt.",
                                 "retry_after": int(wait) + 1}, status_code=429,
                                headers={"Retry-After": str(int(wait) + 1)})
        with gui.hashing:
            correct = verify_password(record, body.password)
        if not correct:
            count, locked, paused = gui.failed(address)
            gui.note("gui_login_failed", request=request, failures=count)
            if locked or paused:
                gui.note("gui_lockout", request=request, seconds=int(max(locked, paused)),
                         scope="address" if locked else "all")
            if gui.fail_delay > 0:
                time.sleep(gui.fail_delay)
            return JSONResponse({"detail": "Das Passwort ist falsch."}, status_code=401)
        response = JSONResponse({"status": "ok"})
        response.set_cookie(COOKIE, gui.open_session(record, address), httponly=True, samesite="strict",
                            secure=over_https(request), path="/")
        gui.note("gui_login", request=request)
        return response

    @api.post("/logout", dependencies=[Depends(gui.own_request)])
    def logout(request: Request):
        with gui.mutex:
            known = gui.sessions.pop(request.cookies.get(COOKIE) or "", None)
        if known is not None:
            gui.note("gui_logout", request=request)
        response = JSONResponse({"status": "ok"})
        response.delete_cookie(COOKIE, path="/", httponly=True, samesite="strict", secure=over_https(request))
        return response

    # ---- reading --------------------------------------------------------------------

    @api.get("/overview", dependencies=signed_in)
    def overview():
        return gui.overview()

    @api.get("/chats", dependencies=signed_in)
    def chats(q: str = "", limit: int = 500):
        found = gui.chats(q)
        return {"chats": found[:max(1, min(limit, 2000))], "total": len(found)}

    @api.get("/chat", dependencies=signed_in)
    def chat(id: str):
        found = gui.chat(id)
        if found is None:
            raise HTTPException(status_code=404, detail="Diesen Chat kennt der Dienst nicht")
        return found

    @api.get("/events", dependencies=signed_in)
    def events(kind: str = "", chat: str = "", request_id: str = "", problems: bool = False, no404: bool = False,
               since_minutes: int = 0, start: str = "", end: str = "", before: int = 0, after: int = 0,
               limit: int = 200):
        for value in (start, end):
            if value and local_to_utc(value) is None:
                raise HTTPException(status_code=400, detail="Zeitangabe nicht lesbar: " + value[:40])
        return {"events": gui.events(kind=kind, chat=chat, request_id=request_id.strip(), problems=problems,
                                     no404=no404, since_minutes=since_minutes, start=start, end=end, before=before,
                                     after=after, limit=limit),
                "kinds": gui.kinds()}

    @api.get("/find", dependencies=signed_in)
    def find(q: str):
        """What a person types after being told "Vorgang abc123": a request id, or part of a chat id."""
        needle = q.strip()
        if needle.lower().startswith("vorgang"):
            needle = needle[7:].strip(" :#")
        if not needle:
            return {"query": "", "events": [], "chats": []}
        return {"query": needle, "events": gui.events(request_id=needle, limit=200), "chats": gui.chats(needle)[:50]}

    @api.get("/decisions", dependencies=signed_in)
    def decisions(scope: str = "", entity_type: str = "", q: str = ""):
        return gui.decisions(scope, entity_type, q)

    # ---- actions: cookie and header, written to the diary -----------------------------

    @api.post("/chat/reveal", dependencies=acting)
    def reveal_chat(body: ChatBody, request: Request):
        found = gui.chat(body.id, reveal=True)
        if found is None:
            raise HTTPException(status_code=404, detail="Diesen Chat kennt der Dienst nicht")
        gui.note("gui_reveal", body.id, request, what="chat", values=len(found["values"]))
        return found

    @api.post("/chat/delete", dependencies=acting)
    def delete_chat(body: ChatBody, request: Request):
        if gui.chat(body.id) is None:
            raise HTTPException(status_code=404, detail="Diesen Chat kennt der Dienst nicht")
        engine.delete_session(body.id)
        gui.note("gui_action", body.id, request, action="chat_deleted")
        return {"status": "deleted", "session_id": body.id}

    @api.post("/decisions/reveal", dependencies=acting)
    def reveal_decisions(body: DecisionFilter, request: Request):
        found = gui.decisions(body.scope, body.entity_type, body.q, reveal=True)
        gui.note("gui_reveal", "", request, what="decisions", values=len(found["decisions"]))
        return found

    def scope_name(scope_id: str) -> str:
        kind = level(scope_id)
        return "chat" if kind == "session" else kind

    @api.post("/decisions/change", dependencies=acting)
    def change_decision(body: DecisionChange, request: Request):
        if body.decision not in ("confirmed", "false_positive"):
            raise HTTPException(status_code=400, detail="unbekannte Entscheidung: " + body.decision[:40])
        row = gui.decision(body.id)
        if level(row["scope_id"]) not in ("session", "global"):
            raise HTTPException(status_code=400, detail="Die Entscheidung eines Nutzers oder Teams lässt sich hier nur löschen")
        # Through the engine, so that caches and the chats that hold the value follow. The
        # administration's word holds for all.
        engine.decide(row["scope_id"], [{"entity_type": row["entity_type"], "text": row["text"], "decision": body.decision}])
        now = gui.rows("SELECT decision FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                       (GLOBAL, row["entity_type"], row["norm_key"]))
        if not now or now[0][0] != body.decision:
            raise HTTPException(status_code=409, detail="Die Entscheidung ließ sich nicht ändern")
        gui.note("gui_action", row["scope_id"] if level(row["scope_id"]) == "session" else "", request, action="decision_changed",
                 entity_type=row["entity_type"], decision=body.decision, before=row["decision"],
                 scope=scope_name(row["scope_id"]))
        return {"status": "ok", "decision": body.decision, "scope": "global"}

    @api.post("/decisions/delete", dependencies=acting)
    def delete_decision(body: DecisionRef, request: Request):
        """A chat's decision goes together with the general one for the same value, as ever. A
        derived rule is lifted: it leaves a mark ("blocked") so that the same votes do not bring
        it back; deleting the mark lets them."""
        row = gui.decision(body.id)
        kind = level(row["scope_id"])
        if kind in ("session", "global") and row["decision"] != "blocked":
            engine.decide(row["scope_id"], [{"entity_type": row["entity_type"], "text": row["text"], "decision": "reset"}])
        else:
            engine.drop_decision(row["scope_id"], row["entity_type"], row["norm_key"])
        # What can stand there afterwards: nothing, the mark of a lifted rule, or a rule the votes brought (back).
        left = gui.rows("SELECT decision, origin FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                        (row["scope_id"], row["entity_type"], row["norm_key"]))
        lifted = bool(left) and left[0][0] == "blocked" and row["decision"] != "blocked"
        if left and tuple(left[0]) == (row["decision"], row["origin"]):
            raise HTTPException(status_code=409, detail="Die Entscheidung ließ sich nicht löschen")
        gui.note("gui_action", row["scope_id"] if kind == "session" else "", request,
                 action="rule_lifted" if lifted else "decision_deleted",
                 entity_type=row["entity_type"], before=row["decision"], scope=scope_name(row["scope_id"]))
        return {"status": "lifted" if lifted else "deleted"}

    @api.get("/column-rules", dependencies=signed_in)
    def column_rules():
        return {"rules": engine.column_rules()}

    @api.post("/column-rules/delete", dependencies=acting)
    def delete_column_rule(body: DecisionRef, request: Request):
        if not engine.drop_column_rule(body.id):
            raise HTTPException(status_code=404, detail="Diese Spaltenregel gibt es nicht mehr")
        gui.note("gui_action", "", request, action="column_rule_deleted")
        return {"status": "deleted"}

    @api.post("/column-rules/widen", dependencies=acting)
    def widen_column_rule(body: DecisionRef, request: Request):
        """A rule of one user or one chat holds for all from now on: only the administration can say that."""
        if not engine.drop_column_rule(body.id, widen=True):
            raise HTTPException(status_code=404, detail="Diese Spaltenregel gibt es nicht mehr")
        gui.note("gui_action", "", request, action="column_rule_widened")
        return {"status": "ok"}

    # ---- which types are found (1.10.0) ------------------------------------------------

    @api.get("/types", dependencies=signed_in)
    def type_settings():
        return engine.type_settings()

    @api.post("/types/change", dependencies=acting)
    def change_type(body: TypeChange, request: Request):
        """One type on, only in table columns, or off; holds at once for new requests."""
        try:
            return engine.set_type_states({body.entity_type: body.state}, by="Weboberfläche " + client_address(request),
                                          request_id=getattr(request.state, "request_id", ""))
        except ValueError as error:
            raise HTTPException(status_code=400, detail=str(error))

    app.include_router(api)
    return gui
