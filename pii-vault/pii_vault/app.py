"""HTTP interface of the PII vault. Every route except /health and /pair needs a bearer token:
a user's key from the router's user management (the caller is that person and reaches the own
chats only) or the service's own token (administration: reaches everything)."""
from __future__ import annotations

import asyncio
import contextlib
import hmac
import logging
import os
import secrets
import time
import traceback
from pathlib import Path

from fastapi import Depends, FastAPI, HTTPException, Query, Request
from fastapi.concurrency import run_in_threadpool
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field

from . import __version__, gui
from . import normalize as nz
from .engine import DECISIONS, MODES, NO_RISE, Engine
from .identity import PREFIX as USER_KEY_PREFIX, Identity, Unreachable
from .vault import GLOBAL, Store, level, user_scope


class Item(BaseModel):
    text: str = ""
    mode: str = "vault"       # full: NER and patterns | fast: patterns only | vault: known values only
    source: str = ""
    format: str = ""          # json: the text is one JSON document; only its string values are masked


class ModeBody(BaseModel):
    mode: str = Field(pattern=r"^(auto|ask)$")


class AnonymizeBody(BaseModel):
    session_id: str = Field(min_length=1, max_length=200)
    items: list[Item]
    interactive: bool = True
    # »Automatisch schützen« (1.7.0): nobody is asked, every new value is masked, and a Fehlalarm
    # of a team or of all does not hold in this chat – only the owner's own decisions do.
    # auto: true/false sets it for this request (Übersetzungen, an agent run); absent: the chat's
    # own choice (PUT /v1/sessions/{id}/mode), else auto_default (the default for new chats).
    auto: bool | None = None
    auto_default: bool = False
    confidential: bool = True   # refuse requests that carry a confidentiality marking
    # Names of existing files and folders of the chat's working folder: a person, organisation
    # or place within one of them stays as it is (KeptNames). A service before 1.6.0 ignores it.
    keep: list[str] = []        # beyond KEPT_MAX names the rest is not looked at


class DeanonymizeBody(BaseModel):
    session_id: str = Field(min_length=1, max_length=200)
    texts: list[str]


class TokensBody(BaseModel):
    tokens: list[str] = Field(default=[], max_length=100000)


class PrepareItem(BaseModel):
    ref: str = Field(default="", max_length=1000)   # names the file where it is held: its pieces stay while it is
    text: str


class PrepareBody(BaseModel):
    texts: list[str] = []
    items: list[PrepareItem] = []


class ReleaseBody(BaseModel):
    refs: list[str] = []
    prefix: str = ""


class DecisionEntry(BaseModel):
    entity_type: str = Field(min_length=1, max_length=64)
    text: str = Field(min_length=1, max_length=4000)
    decision: str             # confirmed | once | false_positive | once_false_positive | reset


class DecisionBody(BaseModel):
    session_id: str = GLOBAL
    decisions: list[DecisionEntry]


class MatchingBody(BaseModel):
    """The filter of the list of decisions (GET /v1/decisions)."""
    q: str = Field("", max_length=200)
    level: list[str] = []
    decision: str = ""
    entity_type: str = Field("", max_length=64)


class ColumnBody(BaseModel):
    key: str = Field(pattern=r"^[A-Za-z0-9_-]{1,80}$")   # a group's key from the chat's findings
    decision: str             # confirmed | once | false_positive | once_false_positive


class TypeStatesBody(BaseModel):
    """PUT /v1/types: {"states": {"LOCATION": "on", "ORGANIZATION": "columns", "URL": "off"}}."""
    states: dict[str, str] = Field(max_length=100)


class ResolveEntry(BaseModel):
    index: int
    decision: str


class ResolveBody(BaseModel):
    decisions: list[ResolveEntry] = []
    default: str = "confirmed"


def home() -> Path:
    return Path(os.environ.get("PII_VAULT_HOME", "~/.pii-vault")).expanduser()


def confidential_markers() -> tuple[str, ...]:
    """PII_VAULT_CONFIDENTIAL_MARKERS: markings separated by commas; "off" switches the check off."""
    from .normalize import CONFIDENTIAL_MARKERS
    value = os.environ.get("PII_VAULT_CONFIDENTIAL_MARKERS")
    if value is None:
        return CONFIDENTIAL_MARKERS
    if value.strip().lower() in ("", "off", "aus", "0", "false"):
        return ()
    return tuple(part.strip() for part in value.split(",") if part.strip())


def load_token(directory: Path) -> str:
    """The access token; created on first start, readable by the owner only."""
    path = directory / "token"
    if path.exists():
        return path.read_text().strip()
    directory.mkdir(parents=True, exist_ok=True)
    os.chmod(directory, 0o700)
    token = secrets.token_urlsafe(32)
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as handle:
        handle.write(token + "\n")
    return token


def create_app(engine: Engine | None = None, token: str | None = None, directory: Path | None = None,
               identity: Identity | None = None) -> FastAPI:
    directory = directory or home()
    if identity is None:
        # PII_VAULT_ROUTER_URL: where the users are managed. Without it only the service's token opens.
        identity = Identity(os.environ.get("PII_VAULT_ROUTER_URL", "").strip(),
                            ttl=float(os.environ.get("PII_VAULT_IDENTITY_TTL", 120)))
    if token is None:
        token = load_token(directory)
    if engine is None:
        from .detect import Detector
        directory.mkdir(parents=True, exist_ok=True)
        db = directory / "vault.db"
        store = Store(str(db))
        os.chmod(db, 0o600)
        number = lambda name, default: float(os.environ.get(name, default))
        # Detection: in processes of their own (each loads the models, a few threads each), or
        # with PII_VAULT_DETECT_PROCESSES=0 on threads of this process.
        processes = int(number("PII_VAULT_DETECT_PROCESSES", 2))
        threads = max(1, int(number("PII_VAULT_DETECT_THREADS", 3 if processes else 4)))
        workers = None
        if processes > 0:
            from .workers import Workers
            workers = Workers(processes, threads)
        engine = Engine(store, Detector(workers=workers), grace=number("PII_VAULT_GRACE", 2),
                        grace_unattended=number("PII_VAULT_GRACE_UNATTENDED", 0.5),
                        review_timeout=number("PII_VAULT_REVIEW_TIMEOUT", 7200),
                        max_full_chars=int(number("PII_VAULT_MAX_FULL_CHARS", 400000)),
                        detect_threads=workers.slots if workers else threads,
                        cache_mb=int(number("PII_VAULT_CACHE_MB", 512)), max_chats=int(number("PII_VAULT_CHATS", 300)),
                        confidential_markers=confidential_markers(),
                        # From a user to a team to all (docs/pii-schutz.md): how many must agree, 0 = never.
                        rise_team=int(number("PII_VAULT_RISE_TEAM", 2)), rise_all=int(number("PII_VAULT_RISE_ALL", 2)),
                        no_rise=tuple(part.strip() for part in os.environ["PII_VAULT_NO_RISE"].split(",") if part.strip())
                        if "PII_VAULT_NO_RISE" in os.environ else NO_RISE)
    @contextlib.asynccontextmanager
    async def lifespan(_: FastAPI):
        # Every call is worked on in a thread of this pool; a review that is waited for holds one
        # for up to a minute. The default of 40 is too few for many users at once.
        import anyio.to_thread
        anyio.to_thread.current_default_thread_limiter().total_tokens = max(8, int(os.environ.get("PII_VAULT_THREADS", "256")))
        yield

    app = FastAPI(title="PII Vault", version=__version__, lifespan=lifespan)
    app.state.engine = engine
    # jobs of the router: delete a person, data protection search and deletion (auftraege.py)
    from .auftraege import start_from_env
    app.state.jobs = start_from_env(engine) if os.environ.get("PII_VAULT_NO_JOBS") != "1" else None
    log = logging.getLogger("pii_vault")
    engine.store.event("service_started", version=__version__)

    @app.middleware("http")
    async def diary(request: Request, call_next):
        """Every request gets an id (header x-pii-request-id). A request that fails is written
        down with its traceback, and the caller gets the id to quote."""
        request_id = secrets.token_hex(6)
        request.state.request_id = request_id
        started = time.perf_counter()
        try:
            response = await call_next(request)
        except Exception as error:  # noqa: BLE001 - the diary is the point
            duration = (time.perf_counter() - started) * 1000
            log.exception("request %s %s %s failed", request_id, request.method, request.url.path)
            try:
                engine.store.event("error", "", request_id, duration, method=request.method, path=request.url.path,
                                   error=type(error).__name__, message=str(error)[:500],
                                   traceback=traceback.format_exc()[-4000:])
            except Exception:  # noqa: BLE001
                log.exception("the error could not be written to the diary")
            return JSONResponse({"detail": f"Interner Fehler im PII-Dienst (Vorgang {request_id})"}, status_code=500,
                                headers={"x-pii-request-id": request_id})
        response.headers["x-pii-request-id"] = request_id
        if response.status_code >= 400 and request.url.path != "/pair":
            engine.store.event("rejected", "", request_id, (time.perf_counter() - started) * 1000, method=request.method,
                               path=request.url.path, status=response.status_code)
        return response

    def authorized(request: Request) -> None:
        """Sets request.state.user: None for the service's token, the person for a user's key."""
        given = request.headers.get("authorization", "")
        request.state.user = None
        if hmac.compare_digest(given.encode(), ("Bearer " + token).encode()):
            return
        key = given[7:].strip() if given[:7].lower() == "bearer " else ""
        if key.startswith(USER_KEY_PREFIX) and identity.url:
            try:
                request.state.user = identity.who(key)
            except Unreachable:
                raise HTTPException(status_code=503, detail="Die Nutzerverwaltung (LLM-Router) ist nicht erreichbar; "
                                                            "der Nutzerschlüssel konnte nicht geprüft werden")
            if request.state.user:
                engine.seen(request.state.user)
                return
        raise HTTPException(status_code=401, detail="Zugangsschlüssel fehlt oder ist falsch")

    def administrator(request: Request) -> None:
        authorized(request)
        if request.state.user is not None:
            raise HTTPException(status_code=403, detail="Nur mit dem Verwaltungsschlüssel des Dienstes")

    guard = [Depends(authorized)]
    admin = [Depends(administrator)]
    store = engine.store

    def own(request: Request, session_id: str, claim: bool = False) -> None:
        """A user reaches the own chats only. A chat belongs to the first user who works in it
        (`claim`); a chat nobody owns yet opens to a user only while nothing is stored for it."""
        user = request.state.user
        if user is None or session_id == GLOBAL:
            return
        owner = store.owner(session_id)
        if owner is None and claim:
            owner = store.claim(session_id, user["id"], user["name"])
            if owner == user["id"]:
                engine.global_epoch += 1   # what holds in this chat now includes the owner's decisions
                store.event("session_claimed", session_id, request.state.request_id, user=user["id"], name=user["name"])
        if owner != user["id"] and (owner is not None or store.holds(session_id)):
            raise HTTPException(status_code=403, detail="Dieser Chat gehört einem anderen Nutzer")

    def own_review(request: Request, review_id: str) -> None:
        session_id = engine.review_session(review_id)
        if session_id is not None:
            own(request, session_id)

    def check(condition: bool, message: str) -> None:
        if not condition:
            raise HTTPException(status_code=400, detail=message)

    @app.get("/health")
    def health():
        # `types` (1.9.0): what is not protected – `off` neither found nor masked, `column_only`
        # found only as a table column. The status of the plugin says it in words. Since 1.10.0
        # as set in the web GUI, and `states` names every type: on | columns | off (`off` leaves
        # out the optional types URL and IP_ADDRESS, off unless switched on, as before).
        return {"status": "ok", "version": __version__,
                "types": {"off": nz.off_standard(), "column_only": nz.column_only_list(), "states": nz.states()}}

    @app.get("/v1/types", dependencies=admin)
    def type_settings():
        """Which types are found and masked, with the states each can take."""
        return engine.type_settings()

    @app.put("/v1/types", dependencies=admin)
    def set_type_settings(body: TypeStatesBody, request: Request):
        """Sets some types: on (found and masked everywhere), columns (only as a table column),
        off (neither found nor masked). Holds at once for new requests."""
        try:
            return engine.set_type_states({key.strip().upper(): value for key, value in body.states.items()},
                                          by="Verwaltungsschlüssel", request_id=request.state.request_id)
        except ValueError as error:
            raise HTTPException(status_code=400, detail=str(error))

    @app.post("/pair")
    def pair():
        """Hands the token out once, to the first caller, while the file `pairing` exists.
        The installer creates that file; it is removed by this call."""
        marker = directory / "pairing"
        try:
            marker.unlink()
        except FileNotFoundError:
            raise HTTPException(status_code=403, detail="Kopplung ist nicht geöffnet")
        return {"token": token}

    @app.get("/v1/me", dependencies=guard)
    def me(request: Request):
        """Who the service takes the caller for."""
        user = request.state.user
        return {"admin": True} if user is None else {"admin": False, "user": user}

    @app.post("/v1/anonymize", dependencies=guard)
    def anonymize(body: AnonymizeBody, request: Request):
        for item in body.items:
            check(item.mode in MODES, "unbekannter Modus: " + item.mode)
            check(item.format in ("", "json"), "unbekanntes Format: " + item.format)
        check(level(body.session_id) == "session", "ungültige Chat-Kennung")
        own(request, body.session_id, claim=True)
        return engine.anonymize(body.session_id, [item.model_dump() for item in body.items], body.interactive,
                                body.confidential, request.state.request_id, body.keep, auto=body.auto,
                                auto_default=body.auto_default)

    @app.post("/v1/deanonymize", dependencies=guard)
    def deanonymize(body: DeanonymizeBody, request: Request):
        own(request, body.session_id)
        return {"texts": engine.deanonymize(body.session_id, body.texts, request.state.request_id)}

    @app.post("/v1/prepare", dependencies=guard)
    def prepare(body: PrepareBody):
        """Texts that will be read later (a project's files): searched in the background, so
        that reading them in a chat costs no search. Answers at once."""
        return engine.prepare([("", text) for text in body.texts] + [(item.ref, item.text) for item in body.items])

    @app.post("/v1/prepare/release", dependencies=guard)
    def release(body: ReleaseBody):
        """Files a wiki or a corpus no longer holds: their findings are kept like anybody's from now on."""
        check(bool(body.refs) or bool(body.prefix), "refs oder prefix fehlt")
        return {"released": engine.known.release(body.refs, body.prefix)}

    @app.get("/v1/prepare/refs", dependencies=guard)
    def held(prefix: str = ""):
        """The references whose findings are held, for a sender to compare with its files."""
        return {"refs": engine.known.refs(prefix)}

    @app.get("/v1/sessions", dependencies=guard)
    def sessions(request: Request):
        """The caller's chats; with the service's token all of them, each with its owner."""
        owners, user = store.owners(), request.state.user
        return {"sessions": [{**session, "owner": owners.get(session["session_id"])} for session in engine.sessions()
                             if user is None or (owners.get(session["session_id"]) or {}).get("id") == user["id"]]}

    @app.get("/v1/sessions/{session_id}/tokens", dependencies=guard)
    def tokens(session_id: str, request: Request):
        own(request, session_id)
        return {"tokens": engine.tokens(session_id)}

    @app.post("/v1/sessions/{session_id}/tokens", dependencies=guard)
    def tokens_of(session_id: str, body: TokensBody, request: Request):
        """Only the placeholders asked for: the ones a request to the model carried."""
        own(request, session_id)
        return {"tokens": engine.tokens(session_id, body.tokens)}

    @app.get("/v1/sessions/{session_id}/mode", dependencies=guard)
    def session_mode(session_id: str, request: Request):
        check(level(session_id) == "session", "ungültige Chat-Kennung")
        own(request, session_id)
        return engine.session_mode(session_id)

    @app.put("/v1/sessions/{session_id}/mode", dependencies=guard)
    def set_session_mode(session_id: str, body: ModeBody, request: Request):
        """»Ich entscheide« or »Automatisch schützen« for one chat (1.7.0)."""
        check(level(session_id) == "session", "ungültige Chat-Kennung")
        own(request, session_id, claim=True)
        return engine.set_session_mode(session_id, body.mode)

    @app.post("/v1/sessions/{session_id}/mode/keep", dependencies=guard)
    def keep_auto(session_id: str, request: Request):
        """»Behalten«: the chat's automatically masked values stay masked, decided »nur diesmal« (1.7.1)."""
        check(level(session_id) == "session", "ungültige Chat-Kennung")
        own(request, session_id, claim=True)
        return engine.keep_auto(session_id)

    @app.get("/v1/sessions/{session_id}/findings", dependencies=guard)
    def findings(session_id: str, request: Request, limit: int | None = None, offset: int = 0,
                 columns: str = "", type: str = "", column: str = Query("", pattern=r"^[A-Za-z0-9_-]{0,80}$")):
        own(request, session_id)
        if limit is not None and not 0 <= limit <= 5000:
            raise HTTPException(422, "limit: 0 bis 5000")
        return engine.findings(session_id, limit, max(0, offset), columns, type, column)

    @app.post("/v1/sessions/{session_id}/columns", dependencies=guard)
    def decide_column(session_id: str, body: ColumnBody, request: Request):
        """Rates a whole table column of the chat anew, as named by its group in the findings."""
        own(request, session_id)
        check(body.decision in DECISIONS, "unbekannte Entscheidung: " + body.decision)
        result = engine.decide_column(session_id, body.key, body.decision, request.state.user)
        if result is None:
            raise HTTPException(status_code=404, detail="Diese Spalte gibt es in diesem Chat nicht")
        return result

    @app.get("/v1/sessions/{session_id}/export", dependencies=guard)
    def export(session_id: str, request: Request):
        own(request, session_id)
        return engine.export(session_id)

    @app.delete("/v1/sessions/{session_id}", dependencies=guard)
    def delete_session(session_id: str, request: Request):
        own(request, session_id)
        engine.delete_session(session_id)
        return {"status": "deleted", "session_id": session_id}

    # Data protection without the router (vault_ctl.py erase-user / search), with the service's token.
    @app.post("/v1/admin/erase-user/{user_id}", dependencies=admin)
    def erase_user(user_id: int):
        from . import datenschutz
        return {"status": "ok", **datenschutz.erase_user(engine, user_id)}

    @app.post("/v1/admin/search", dependencies=admin)
    def search(body: dict):
        from . import datenschutz
        terms = body.get("begriffe") if isinstance(body, dict) else None
        check(isinstance(terms, list) and all(isinstance(t, str) for t in terms), "begriffe: eine Liste von Texten")
        return {"funde": datenschutz.search(engine, terms)}

    @app.post("/v1/sessions/purge", dependencies=admin)
    def purge(older_than_days: int = 30):
        check(older_than_days >= 0, "older_than_days darf nicht negativ sein")
        return {"status": "ok", "purged_sessions": engine.purge(older_than_days), "older_than_days": older_than_days}

    @app.get("/v1/review/pending", dependencies=guard)
    def pending(request: Request, session_id: str | None = None):
        user = request.state.user
        if session_id:
            own(request, session_id)
        mine = None if user is None else store.owned(user["id"])
        return {"reviews": [review for review in engine.pending_reviews(session_id)
                            if mine is None or review["session_id"] in mine]}

    @app.post("/v1/review/{review_id}/attend", dependencies=guard)
    def attend(review_id: str, request: Request):
        own_review(request, review_id)
        review = engine.attend_review(review_id)
        if review is None:
            raise HTTPException(status_code=404, detail="Diese Prüfung ist nicht mehr offen")
        return review

    @app.post("/v1/review/{review_id}/wait", dependencies=guard)
    async def wait(review_id: str, request: Request, timeout: float = 25.0):
        """Held until the review is over or `timeout` seconds passed ("waiting": call again).
        No thread is held meanwhile: a decision wakes the waiter, and a look at the review
        (a thread for a moment) happens only when its time can be up."""
        await run_in_threadpool(own_review, request, review_id)
        loop = asyncio.get_running_loop()
        deadline = loop.time() + max(0.0, min(timeout, 55.0))
        over = asyncio.Event()
        watcher = lambda: loop.call_soon_threadsafe(over.set)  # noqa: E731
        try:
            while True:
                state, again = await run_in_threadpool(engine.review_step, review_id)
                if state != "open":
                    return {"status": state}
                left = deadline - loop.time()
                if left <= 0:
                    return {"status": "waiting"}
                if not await run_in_threadpool(engine.watch_review, review_id, watcher):
                    continue   # it ended between the two looks
                try:
                    await asyncio.wait_for(over.wait(), min(left, again))
                except asyncio.TimeoutError:
                    pass
                engine.unwatch_review(review_id, watcher)
        finally:
            engine.unwatch_review(review_id, watcher)   # also when the caller hung up

    @app.post("/v1/review/{review_id}/resolve", dependencies=guard)
    def resolve(review_id: str, body: ResolveBody, request: Request):
        own_review(request, review_id)
        check(body.default in DECISIONS, "unbekannte Entscheidung: " + body.default)
        for entry in body.decisions:
            check(entry.decision in DECISIONS, "unbekannte Entscheidung: " + entry.decision)
        return engine.resolve_review(review_id, {entry.index: entry.decision for entry in body.decisions}, body.default,
                                     request.state.user)

    def chat_or_all(request: Request, session_id: str, claim: bool = False) -> None:
        check(session_id == GLOBAL or level(session_id) == "session", "ungültige Chat-Kennung")
        own(request, session_id, claim)

    def decision_levels(values: list[str] | None) -> list[str]:
        """`level` may repeat or be a list separated by commas."""
        out = list(dict.fromkeys(part.strip() for value in values or () for part in value.split(",") if part.strip()))
        for one in out:
            check(one in Engine.LEVELS, "unbekannte Ebene: " + one)
        return out

    def decision_filter(decision: str, entity_type: str) -> None:
        check(not decision or decision in ("confirmed", "false_positive"), "unbekannte Entscheidung: " + decision)
        check(len(entity_type) <= 64, "entity_type zu lang")

    @app.get("/v1/decisions", dependencies=guard)
    def decisions(request: Request, scope_id: str | None = None, q: str = Query("", max_length=200),
                  level: list[str] | None = Query(None), decision: str = "", entity_type: str = "",
                  sort: str = "created_at", order: str = "", limit: int | None = None, offset: int = 0):
        """With the service's token every decision. A user sees what holds for her: her chats'
        and her own ones (scope GLOBAL, level "user"; `own`: she can reset them) and those of her
        teams and for all – those only with `limit` (older plugins ask without it and would take
        them for her own). Without `limit` the whole list; with `limit` (at most 500) one page with
        `total` and `counts` per level, filtered (q, level, decision, entity_type) and sorted."""
        user = request.state.user
        if scope_id:
            chat_or_all(request, scope_id)
            if user is not None and scope_id == GLOBAL:
                scope_id = user_scope(user["id"])
        levels = decision_levels(level)
        decision_filter(decision, entity_type)
        check(sort in Engine.DECISION_SORTS, "unbekannte Sortierung: " + sort)
        check(order in ("", "asc", "desc"), "unbekannte Reihenfolge: " + order)
        if limit is not None and not 0 <= limit <= 500:
            raise HTTPException(422, "limit: 0 bis 500")
        found = engine.decisions(scope_id, user, q=q, levels=levels, decision=decision, entity_type=entity_type,
                                 sort=sort, order=order, limit=limit, offset=max(0, offset))
        return found if limit is not None else {"decisions": found}

    @app.post("/v1/decisions/reset-matching", dependencies=guard)
    def reset_matching(body: MatchingBody, request: Request):
        """A user resets her own decisions that match the list's filter (her chats', her own);
        those of her teams and for all are not hers to reset (`kept`)."""
        user = request.state.user
        if user is None:
            raise HTTPException(status_code=403, detail="Nur für Nutzer: die Verwaltung entfernt Entscheidungen einzeln")
        levels = decision_levels(body.level)
        decision_filter(body.decision, body.entity_type)
        return engine.reset_matching(user, q=body.q, levels=levels, decision=body.decision, entity_type=body.entity_type)

    @app.post("/v1/decisions", dependencies=guard)
    def decide(body: DecisionBody, request: Request):
        """A user's "confirmed" and "false_positive" hold for that user; with the service's token for all."""
        chat_or_all(request, body.session_id, claim=True)
        for entry in body.decisions:
            check(entry.decision in DECISIONS + ("reset",), "unbekannte Entscheidung: " + entry.decision)
        return engine.decide(body.session_id, [entry.model_dump() for entry in body.decisions], request.state.user)

    @app.delete("/v1/decisions", dependencies=guard)
    def reset_decision(entity_type: str, text: str, request: Request, session_id: str = GLOBAL):
        chat_or_all(request, session_id)
        return engine.decide(session_id, [{"entity_type": entity_type, "text": text, "decision": "reset"}], request.state.user)

    @app.get("/v1/column-rules", dependencies=guard)
    def column_rules(request: Request, all: bool = False):
        """Rules for whole table columns: a user's own (with `all=1` also those of her teams and
        for all), with the service's token all."""
        return {"rules": engine.column_rules(request.state.user, all)}

    @app.delete("/v1/column-rules/{rule_id}", dependencies=guard)
    def delete_column_rule(rule_id: int, request: Request):
        if not engine.drop_column_rule(rule_id, request.state.user):
            raise HTTPException(status_code=404, detail="Diese Spaltenregel gibt es nicht (mehr)")
        return {"status": "deleted"}

    @app.get("/v1/events", dependencies=guard)
    def events(request: Request, session_id: str | None = None, kind: str | None = None, before: int | None = None,
               limit: int = 200):
        """The service's diary, newest first: requests with their timings, reviews, decisions, errors.
        A user sees the diary of one own chat; the whole diary needs the service's token."""
        if request.state.user is not None:
            if not session_id:
                raise HTTPException(status_code=403, detail="Nur mit dem Verwaltungsschlüssel des Dienstes")
            own(request, session_id)
        return {"events": engine.store.events(session_id, kind, before, limit)}

    @app.get("/v1/stats", dependencies=guard)
    def stats():
        return engine.stats()

    gui.mount(app, engine, directory)
    return app
