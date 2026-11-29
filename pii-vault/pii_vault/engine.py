"""What the service does with a request: detect, ask or decide, mask, turn back.

All state lives here and in SQLite; the opencode plugin keeps nothing.
"""
from __future__ import annotations

import collections
import heapq
import json
import threading
import time
import uuid
from dataclasses import dataclass, field

from . import normalize as nz
from . import structured
from .vault import GLOBAL, ORIGIN_RANK, Cache, Detections, SessionVault, Store, digest, findings_weight

MODES = ("full", "fast", "vault")
DECISIONS = ("confirmed", "once", "false_positive")


@dataclass
class Finding:
    entity_type: str
    text: str
    score: float
    context: str = ""


@dataclass
class Review:
    id: str
    session_id: str
    items: list[dict]
    created: float
    event: threading.Event = field(default_factory=threading.Event)
    state: str = "open"          # open | resolved | unattended | timeout
    attended: bool = False       # a review screen has taken it; it then waits for the decision
    # Items that stand for a whole table column: item index -> [(decision key, value)]. Kept apart
    # from `items`, which goes to the review screen: a column is shown as one line, not as its values.
    columns: dict[int, list[tuple[str, str]]] = field(default_factory=dict)
    watchers: list = field(default_factory=list)   # called when the review is over (async waiters)

    def wake(self) -> None:
        self.event.set()
        for watcher in list(self.watchers):
            try:
                watcher()
            except Exception:  # noqa: BLE001 - a waiter that is gone must not stop the others
                pass


class _Slots:
    """The few threads detection may use at once. A slot that is given back goes straight to
    whoever waits and has had the fewest turns so far (among equals: who waited longest). A
    plain semaphore would hand it back to the long text that just released it; this way a
    short input passes the documents that are being worked on piece by piece."""

    def __init__(self, count: int):
        self.lock = threading.Lock()
        self.free = count
        self.waiting: list[tuple[int, int, threading.Event]] = []
        self.arrivals = 0

    def acquire(self, turns: int) -> None:
        with self.lock:
            if self.free > 0:
                self.free -= 1
                return
            self.arrivals += 1
            ready = threading.Event()
            heapq.heappush(self.waiting, (turns, self.arrivals, ready))
        ready.wait()

    def release(self) -> None:
        with self.lock:
            if self.waiting:
                heapq.heappop(self.waiting)[2].set()
            else:
                self.free += 1


class _Gate:
    """A text's turns at the slots: taken for each piece and given back after it; adds up the waiting."""

    def __init__(self, slots: _Slots, turns: int = 0):
        self.slots = slots
        self.turns = turns
        self.waited = 0.0

    def __enter__(self):
        started = time.perf_counter()
        self.slots.acquire(self.turns)
        self.turns += 1
        self.waited += time.perf_counter() - started

    def __exit__(self, *_):
        self.slots.release()


class Engine:
    def __init__(self, store: Store, detector, *, grace: float = 2.0, grace_unattended: float = 0.5,
                 review_timeout: float = 7200.0, max_full_chars: int = 400_000, clock=time.monotonic,
                 confidential_markers=nz.CONFIDENTIAL_MARKERS, detect_threads: int = 4,
                 cache_mb: int = 512, max_chats: int = 300):
        self.store = store
        self.detector = detector
        self.grace = grace                    # how long a new review waits for a review screen to take it
        # A chat whose last review nobody took (a headless run) waits only this long from then on:
        # a screen that is there takes a review within milliseconds of its event.
        self.grace_unattended = min(grace, grace_unattended)
        self.unattended: set[str] = set()
        self.review_timeout = review_timeout
        self.max_full_chars = max_full_chars
        self.clock = clock
        # Chats in memory, the one used last at the end. More than `max_chats` and the one idle
        # longest is let go; it is read from the database again when it comes back.
        self.vaults: collections.OrderedDict[str, SessionVault] = collections.OrderedDict()
        self.max_chats = max(1, int(max_chats))
        self.cache_bytes = max(8, int(cache_mb)) * 1_000_000   # shared by the caches below
        self.reviews: dict[str, Review] = {}
        self.global_epoch = 1
        self.confidential = nz.confidential_pattern(confidential_markers or ())
        self.verify_reuse = False             # tests: mask every reused text afresh and compare
        # Detection depends on the text alone and runs outside the lock of the store, so that a
        # long text does not hold everybody else. The language models share one copy in memory
        # and gain from a few threads, not from many (measured: up to about four).
        self.detect_slots = _Slots(max(1, int(detect_threads)))
        self.cache_lock = threading.Lock()    # the caches of detection and of tables, and `running`
        self.running: dict[tuple, threading.Event] = {}   # texts being searched right now
        # findings per piece of text, kept across restarts
        self.known = Detections(store.path, memory_bytes=self.cache_bytes * 15 // 100)
        # Texts sent ahead of their use (a project's files): searched in the background, behind
        # every request that somebody waits for.
        self.prepare_queue: collections.deque[tuple[str, str]] = collections.deque()   # (reference, text)
        self.prepare_chars = 0
        self.prepare_limit = 256_000_000
        self.prepare_worker: threading.Thread | None = None
        # The caches share `cache_mb` megabytes of text, measured in characters: masked texts get
        # the most, a chat's whole history is in there; then the tables found in texts, the
        # findings per piece and the findings per whole text.
        self.detections = Cache(100_000, self.cache_bytes * 10 // 100, findings_weight)
        self.masked = Cache(500_000, self.cache_bytes * 55 // 100, lambda entry: 100 + len(entry[1]))
        # tables of a text and the types of their columns
        self.structures = Cache(20_000, self.cache_bytes * 20 // 100, lambda plan: 50 if not plan else (
            500 + 2 * (len(plan.outside) + len(plan.inside)) + 200 * len(plan.cells)
            + (sum(len(value) for _, _, value in plan.strings) if plan.strings else 0)))
        self._decision_maps: dict[tuple[str, str], tuple[int, dict]] = {}

    @property
    def lock(self):
        return self.store.lock

    def vault(self, session_id: str) -> SessionVault:
        vault = self.vaults.get(session_id)
        if vault is None:
            vault = self.vaults[session_id] = SessionVault(self.store, session_id)
            if len(self.vaults) > self.max_chats:
                held = {review.session_id for review in self.reviews.values() if review.state == "open"}
                for idle in list(self.vaults):
                    if len(self.vaults) <= self.max_chats:
                        break
                    if idle != session_id and idle not in held:
                        del self.vaults[idle]
        else:
            self.vaults.move_to_end(session_id)
        return vault

    # ---- detection --------------------------------------------------------------

    def _once(self, cache: Cache, key: tuple, work, timing: dict | None = None, keep=lambda: True):
        """What `work(gate)` gives for `key`: from the cache, from another request that is working
        on the same text right now, or worked out here. No lock is held meanwhile; `gate` is a
        slot of `detect_slots`, taken for each piece of a long text anew."""
        while True:
            with self.cache_lock:
                cached = cache.get(key)
                if cached is not None:
                    return cached
                running = self.running.get((id(cache), key))
                if running is None:
                    mine = self.running[(id(cache), key)] = threading.Event()
            if running is not None:
                running.wait()      # then take it from the cache; if the other one failed, do it here
                continue
            try:
                gate = _Gate(self.detect_slots)
                result = work(gate)
                if timing is not None:
                    timing["wait"] = timing.get("wait", 0.0) + gate.waited
                    timing["texts"] = timing.get("texts", 0) + (cache is self.detections)
                if keep():
                    with self.cache_lock:
                        cache.put(key, result)
                return result
            finally:
                with self.cache_lock:
                    self.running.pop((id(cache), key), None)
                mine.set()

    def _detect(self, text: str, mode: str, timing: dict | None = None) -> list[Finding]:
        pieces = getattr(self.detector, "takes_pieces", False)
        if mode == "full" and len(text) > self.max_full_chars and not pieces:
            mode = "fast"
        stats: dict = {}

        def work(gate):
            if pieces:
                # A text too long to search for names in one go is searched by the patterns, except
                # for the pieces whose names are known already (sent ahead, or read before).
                found = self.detector.analyze(text, mode, gate, known=self.known, full_limit=self.max_full_chars, stats=stats)
                if timing is not None:
                    timing["pieces"] = timing.get("pieces", 0) + stats.get("pieces", 0)
                    timing["pieces_known"] = timing.get("pieces_known", 0) + stats.get("pieces_known", 0)
                return found
            if getattr(self.detector, "takes_gate", False):
                return self.detector.analyze(text, mode, gate)
            with gate:
                return self.detector.analyze(text, mode)

        # A reduced search is not kept for the whole text: once its pieces are known, it is searched in full.
        return self._once(self.detections, (mode, digest(text)), work, timing, keep=lambda: not stats.get("reduced"))

    # ---- texts sent ahead ----------------------------------------------------------

    def prepare(self, items: list[tuple[str, str]]) -> dict:
        """Takes texts to search in the background: (reference, text). Nothing is masked and
        nothing is remembered of them but what their pieces hold; a later request that carries a
        piece finds it done.

        With a reference (a file of a wiki or a project corpus, named as the sender likes) the
        pieces are kept until the reference is released or sent again with another text;
        without one they are kept like any piece, 30 days after their last use."""
        if not getattr(self.detector, "takes_pieces", False):
            return {"queued": 0, "refused": len(items), "waiting": 0}
        queued = refused = 0
        with self.cache_lock:
            for ref, text in items:
                if not text or not text.strip():
                    continue
                if self.prepare_chars + len(text) > self.prepare_limit:
                    refused += 1
                    continue
                self.prepare_queue.append((ref or "", text))
                self.prepare_chars += len(text)
                queued += 1
            if queued and (self.prepare_worker is None or not self.prepare_worker.is_alive()):
                self.prepare_worker = threading.Thread(target=self._prepare, name="pii-prepare", daemon=True)
                self.prepare_worker.start()
            waiting = len(self.prepare_queue)
        return {"queued": queued, "refused": refused, "waiting": waiting}

    def _prepare(self) -> None:
        while True:
            with self.cache_lock:
                if not self.prepare_queue:
                    self.prepare_worker = None
                    return
                ref, text = self.prepare_queue.popleft()
            started = time.perf_counter()
            stats: dict = {}
            try:
                # Far behind in the queue for a slot: every piece of a request goes first.
                self.detector.analyze(text, "full", _Gate(self.detect_slots, 1_000_000_000), known=self.known, stats=stats)
                if ref:
                    self.known.set_ref(ref, stats.get("keys", []))
                self.store.event("prepare", duration_ms=(time.perf_counter() - started) * 1000, chars=len(text), held=bool(ref),
                                 pieces=stats.get("pieces", 0), pieces_known=stats.get("pieces_known", 0))
            except Exception as error:  # noqa: BLE001 - the next text is searched all the same
                self.store.event("error", path="prepare", error=type(error).__name__, message=str(error)[:500])
            finally:
                with self.cache_lock:
                    self.prepare_chars -= len(text)

    def _masked(self, vault: SessionVault, key: tuple, text: str, cells, mask) -> str:
        """A text masked once stays masked that way while no value or spelling the chat learned
        since, and no change of a value's state, can show in it. A chat's history is sent again
        with every request; only the texts a new value touches are masked anew.

        The key names the vault as loaded (`serial`): a decision that reaches into another chat
        loads that chat's vault anew, and with it everything masked for it is void."""
        cached = self.masked.get(key)
        if cached is not None:
            mark, result = cached
            if mark == len(vault.log) or vault.untouched(mark, text, cells):
                if mark != len(vault.log):
                    self.masked.put(key, (len(vault.log), result))
                if self.verify_reuse:
                    assert mask() == result, "a masked text was kept that would be masked differently now"
                return result
            self.masked.hits -= 1
            self.masked.misses += 1
        result = mask()
        # Masking can learn a new spelling: the text is valid for the state after it.
        self.masked.put(key, (len(vault.log), result))
        return result

    def _mask(self, vault: SessionVault, text: str) -> str:
        return self._masked(vault, (vault.serial, digest(text)), text, None, lambda: vault.replace(text))

    # ---- tables ------------------------------------------------------------------

    def _structure(self, text: str, mode: str, strict: bool, timing: dict | None = None) -> structured.Plan | None:
        """The tables of a text and their personal columns; like detection it depends on the
        text alone and is kept for all chats. None: nothing but plain text."""
        if mode == "full" and len(text) > self.max_full_chars:
            mode = "fast"
        def work(gate):
            with gate:   # a sample of each column goes through the detector
                return structured.analyze(text, self.detector if mode in ("full", "fast") else None, mode, strict) or False

        found = self._once(self.structures, (mode, strict, digest(text)), work, timing)
        return found or None

    def _decisions(self, session_id: str, entity_type: str) -> dict[str, tuple[str, str]]:
        """Decisions of one type for this chat, read once per state of the decisions: a column
        asks for thousands of them."""
        cached = self._decision_maps.get((session_id, entity_type))
        if cached is None or cached[0] != self.global_epoch:
            if len(self._decision_maps) > 8192:
                self._decision_maps.clear()
            cached = (self.global_epoch, self.store.decision_map(session_id, entity_type))
            self._decision_maps[(session_id, entity_type)] = cached
        return cached[1]

    def _columns(self, session_id: str, vault: SessionVault, plan: structured.Plan, source: str, interactive: bool,
                 pending: dict, covered: set) -> None:
        """Takes the values of personal columns into the vault, each by its own decision. Values
        nobody has decided yet are asked about as one item per column, or masked when nobody is asked."""
        for group in plan.groups:
            decisions = self._decisions(session_id, group.entity_type)
            waiting: list[structured.Record] = []
            masked = False
            for record in group.records:
                decision = decisions.get(record.norm_key)
                if decision and decision[0] == "false_positive":
                    continue
                entity = vault.lookup(record.surface, group.entity_type, record.norm_key, record.searchable)
                if decision:
                    origin = "confirmed" if decision[1] == "global" else "once"
                elif entity is not None and entity.origin != "auto":
                    origin = entity.origin   # another spelling of a value that was already rated in this chat
                elif interactive:
                    waiting.append(record)
                    if entity is not None:
                        covered.add(entity.key)
                        masked = True
                    continue
                else:
                    origin = "auto"
                if entity is None or ORIGIN_RANK[origin] > ORIGIN_RANK.get(entity.origin, 0) \
                        or (record.searchable and record.surface not in entity.surfaces) \
                        or any(text not in entity.surfaces for text in record.texts):
                    vault.add_record(record.surface, group.entity_type, origin, norm_key=record.norm_key,
                                     searchable=record.searchable, bound=record.bound, texts=tuple(record.texts))
            if not waiting:
                continue
            key = ("column", group.entity_type, group.label)
            item = pending.get(key)
            if item is None:
                item = pending[key] = {
                    "entity_type": group.entity_type, "text": group.label, "score": None, "context": "", "source": source,
                    "masked": False, "column": {"headers": list(group.headers), "format": group.fmt, "rows": group.rows,
                                                "count": 0, "samples": []},
                    "_values": {}}
            for record in waiting:
                item["_values"].setdefault(record.norm_key, record.surface)
            item["masked"] = item["masked"] or masked
            item["column"]["count"] = len(item["_values"])
            item["column"]["samples"] = list(item["_values"].values())[:3]
        vault.flush()

    def _mask_plan(self, vault: SessionVault, text: str, plan: structured.Plan) -> str:
        """Masks a text with tables: the cells of personal columns directly, everything else by
        the known values as in any text. A JSON document stays one: only its string values change."""
        touch = getattr(plan, "touch", None)
        if touch is None:
            # What a later value is compared with: the cells' values and spellings, and the text as
            # it is searched (the strings of a JSON document without their escapes).
            cells = set()
            for group in plan.groups:
                for record in group.records:
                    cells.add((group.entity_type, record.norm_key))
                    cells.add(record.surface.lower())
                    cells.update(spelling.lower() for spelling in record.texts)
            searched = text if plan.strings is None else text + "\n" + "\n".join(value for _, _, value in plan.strings)
            touch = plan.touch = (frozenset(cells), searched)
        return self._masked(vault, (vault.serial, digest(text), plan.mode, plan.strict), touch[1], touch[0],
                            lambda: self._mask_plan_now(vault, text, plan))

    def _mask_plan_now(self, vault: SessionVault, text: str, plan: structured.Plan) -> str:
        entities: dict[tuple[int, int], object] = {}

        def token(part: tuple) -> str | None:
            _, _, group, record, spelling = part
            if (group, record) not in entities:
                value = plan.groups[group].records[record]
                entity = vault.lookup(value.surface, plan.groups[group].entity_type, value.norm_key, value.searchable)
                entities[(group, record)] = entity if entity is not None and entity.status == "active" else None
            entity = entities[(group, record)]
            return vault.cell_token(entity, spelling) if entity is not None else None

        if plan.strings is None:
            pieces, position = [], 0
            for start, end, _, place, parts in plan.cells:
                for part in parts:
                    placeholder = token(part) if part[0] >= 0 and place else None
                    if placeholder is None:
                        continue   # no place in the text for it: left to the search for known values
                    # Written with escapes, the value is the whole cell; otherwise the part is cut out of it.
                    left, right = (start + part[0], start + part[1]) if place == 1 else (start, end)
                    if left >= position:
                        pieces.append(text[position:left])
                        pieces.append(placeholder)
                        position = right
            pieces.append(text[position:])
            result = vault.replace("".join(pieces))
        else:
            values = [value for _, _, value in plan.strings]
            for _, _, index, _, parts in plan.cells:
                value = values[index]
                for part in reversed(parts):
                    placeholder = token(part) if part[0] >= 0 else None
                    if placeholder is not None:
                        value = value[:part[0]] + placeholder + value[part[1]:]
                values[index] = value
            # One search over all string values; a value cannot reach across the separator.
            joined = vault.replace("\x00".join(values)).split("\x00") if not any("\x00" in value for value in values) else None
            if joined is None or len(joined) != len(values):
                joined = [vault.replace(value) for value in values]
            pieces, position = [], 0
            for (start, end, original), value in zip(plan.strings, joined):
                if value != original:
                    pieces.append(text[position:start])
                    # Half a surrogate pair cannot be sent as UTF-8: such a value is written with escapes.
                    pieces.append(json.dumps(value, ensure_ascii=not value.isprintable() and not value.isascii())[1:-1])
                    position = end
            pieces.append(text[position:])
            result = "".join(pieces)
        return result

    # ---- anonymize --------------------------------------------------------------

    def confidential_hits(self, items: list[dict]) -> list[dict]:
        """Markings like "Streng vertraulich" in what the user wrote, attached, or a tool read.
        One hit per source is enough to say where it came from."""
        hits: dict[str, dict] = {}
        for item in items:
            if (item.get("mode") or "vault") not in ("full", "fast"):
                continue
            source = item.get("source") or ""
            if source in hits:
                continue
            hit = nz.confidential_hit(item.get("text") or "", self.confidential)
            if hit:
                hits[source] = {**hit, "source": source}
        return list(hits.values())

    def anonymize(self, session_id: str, items: list[dict], interactive: bool, confidential: bool = True,
                  request_id: str = "") -> dict:
        """items: [{text, mode, source}]. Returns the masked texts and, when values still
        need a decision and somebody may be there to give it, a review to wait for.

        With `confidential`, a request that carries a confidentiality marking is not processed
        at all: the caller gets the hits and must not send the request to a cloud model."""
        started = time.perf_counter()
        modes: dict[str, int] = {}
        for item in items:
            modes[item.get("mode") or "vault"] = modes.get(item.get("mode") or "vault", 0) + 1
        facts = {"items": len(items), "chars": sum(len(item.get("text") or "") for item in items), "modes": modes,
                 "interactive": bool(interactive)}
        if confidential:
            hits = self.confidential_hits(items)
            if hits:
                self.store.event("confidential", session_id, request_id, (time.perf_counter() - started) * 1000, **facts,
                                 hits=[{"marker": hit["marker"], "source": hit["source"]} for hit in hits])
                return {"texts": [], "review": None, "confidential": hits}
        # What a text holds depends on the text alone: found before the lock is taken, and by
        # several requests at once.
        timing: dict = {}
        plans: list[structured.Plan | None] = []
        findings: list[list[Finding]] = []
        for item in items:
            text = item.get("text") or ""
            mode = item.get("mode") or "vault"
            strict = item.get("format") == "json"
            plan = self._structure(text, mode, strict, timing) if text and (strict or mode in ("full", "fast")) else None
            plans.append(plan)
            found_here: list[Finding] = []
            if text and mode in ("full", "fast"):
                parts = [(text, mode)]
                if plan is not None and plan.groups:
                    # Personal columns go in as a whole; around the tables the text is checked as ever,
                    # and what is left of the tables by the patterns only (no language model over cells).
                    parts = [(plan.outside, mode), (plan.inside, "fast")]
                for part, how in parts:
                    if part.strip():
                        found_here.extend(self._detect(part, how, timing))
            findings.append(found_here)
        searched = time.perf_counter()
        with self.lock, self.store.batch():
            waited = time.perf_counter()
            vault = self.vault(session_id)
            known_before = set(vault.entities)
            misses_before = self.masked.misses
            pending: dict[tuple, dict] = {}
            covered: set[tuple[str, int]] = set()   # values that are asked about as part of a column
            tables: list[dict] = []
            for item, plan, found_here in zip(items, plans, findings):
                text = item.get("text") or ""
                mode = item.get("mode") or "vault"
                if not text or mode not in ("full", "fast"):
                    continue
                if plan is not None and plan.groups:
                    self._columns(session_id, vault, plan, item.get("source") or "", interactive, pending, covered)
                if plan is not None:
                    tables.extend(plan.tables)
                # A chat's history comes again with every request. What a text holds was taken in
                # when it came first; going through it again changes nothing while no decision was
                # taken since – unless a finding of it is still waiting for one.
                applied = (digest(text), mode, self.global_epoch, bool(interactive))
                if applied in vault.applied:
                    continue
                asked = False
                for found in found_here:
                    surface = nz.collapse_space(found.text)
                    if found.entity_type == "PERSON":
                        surface = nz.strip_titles(surface) or surface
                    if nz.is_noise(surface, found.entity_type):
                        continue
                    decision = self._decisions(session_id, found.entity_type).get(nz.decision_key(surface, found.entity_type))
                    if decision and decision[0] == "false_positive":
                        continue
                    if decision:
                        vault.register(surface, found.entity_type, "confirmed" if decision[1] == "global" else "once")
                        continue
                    known = vault.find(surface, found.entity_type)
                    if known is not None and known.origin != "auto":
                        # Another spelling of a value that was already rated in this chat.
                        vault.register(surface, known.entity_type, known.origin)
                        continue
                    if interactive:
                        asked = True
                        key = (found.entity_type, nz.decision_key(surface, found.entity_type))
                        if key not in pending:
                            pending[key] = {"entity_type": found.entity_type, "text": surface,
                                            "score": round(float(found.score), 2), "context": found.context,
                                            "source": item.get("source") or "", "masked": known is not None}
                    else:
                        vault.register(surface, found.entity_type, "auto")
                if not asked:
                    if len(vault.applied) > 20000:
                        vault.applied.clear()
                    vault.applied.add(applied)
            detected = time.perf_counter()
            texts = [self._mask(vault, item.get("text") or "") if plan is None else self._mask_plan(vault, item["text"], plan)
                     for item, plan in zip(items, plans)]
            review = None
            if interactive:
                # Values masked earlier without anybody deciding are asked about as well.
                for text in texts:
                    for entity_key in vault.tokens_in(text):
                        entity = vault.entities[entity_key]
                        if entity.origin != "auto" or entity.status != "active" or entity_key in covered:
                            continue
                        key = (entity.entity_type, entity.norm_key)
                        if key not in pending:
                            pending[key] = {"entity_type": entity.entity_type, "text": entity.surfaces[0],
                                            "score": None, "context": "", "source": "", "masked": True}
                if pending:
                    review = self._open_review(session_id, list(pending.values()))
            done = time.perf_counter()
            new = [vault.entities[key] for key in vault.entities if key not in known_before]
            by_type: dict[str, int] = {}
            by_column: list[dict] = []
            for entry in pending.values():
                if "column" in entry:
                    by_column.append({"type": entry["entity_type"], "values": entry["column"]["count"]})
                else:
                    by_type[entry["entity_type"]] = by_type.get(entry["entity_type"], 0) + 1
            self.store.event(
                "anonymize", session_id, request_id, (done - started) * 1000, **facts,
                lock_wait_ms=round((waited - searched) * 1000, 1),
                detect_ms=round((searched - started + detected - waited) * 1000, 1),
                detect_wait_ms=round(timing.get("wait", 0.0) * 1000, 1),   # of detect_ms: waiting for a free detection thread
                pieces=timing.get("pieces", 0), pieces_known=timing.get("pieces_known", 0),
                mask_ms=round((done - detected) * 1000, 1),
                detected_texts=timing.get("texts", 0), masked_texts=self.masked.misses - misses_before,
                new_values=[{"token": e.token(), "origin": e.origin} for e in new[:50]], new_count=len(new),
                tables=tables[:20], pending=by_type, pending_columns=by_column, review=review["id"] if review else None,
                placeholders=sum(text.count("[[") for text in texts))
            return {"texts": texts, "review": review, "confidential": []}

    def deanonymize(self, session_id: str, texts: list[str], request_id: str = "") -> list[str]:
        started = time.perf_counter()
        with self.lock:
            vault = self.vault(session_id)
            restored = [vault.restore(text or "") for text in texts]
            left = sorted({match.group(0) for text in restored for match in nz.TOKEN_RE.finditer(text)})
            # Placeholders the model made up or changed are the usual reason for a tool call gone wrong.
            self.store.event("deanonymize", session_id, request_id, (time.perf_counter() - started) * 1000,
                             texts=len(texts), unknown_placeholders=left[:20])
            return restored

    def tokens(self, session_id: str) -> dict[str, str]:
        with self.lock:
            return self.vault(session_id).tokens()

    # ---- reviews ----------------------------------------------------------------

    def _open_review(self, session_id: str, items: list[dict]) -> dict:
        columns: dict[int, list[tuple[str, str]]] = {}
        for index, item in enumerate(items, start=1):
            item["index"] = index
            values = item.pop("_values", None)
            if values is not None:
                columns[index] = list(values.items())
        # One open review per chat: a newer request replaces the older question.
        for old in self.reviews.values():
            if old.session_id == session_id and old.state == "open":
                old.state = "unattended"
                old.wake()
        review = Review(str(uuid.uuid4()), session_id, items, self.clock(), columns=columns)
        self.reviews[review.id] = review
        self.store.event("review_opened", session_id, review=review.id, findings=len(items),
                         columns=len(columns), column_values=sum(len(values) for values in columns.values()),
                         sources=sorted({item.get("source") or "" for item in items}))
        for rid in [rid for rid, r in self.reviews.items() if r.state != "open" and self.clock() - r.created > 600]:
            del self.reviews[rid]
        return {"id": review.id, "count": len(items)}

    def pending_reviews(self, session_id: str | None) -> list[dict]:
        with self.lock:
            return [{"id": r.id, "session_id": r.session_id, "items": r.items, "attended": r.attended}
                    for r in self.reviews.values()
                    if r.state == "open" and (not session_id or r.session_id == session_id)]

    def review_session(self, review_id: str) -> str | None:
        """The chat a review belongs to; None when the review is unknown."""
        with self.lock:
            review = self.reviews.get(review_id)
            return review.session_id if review else None

    def attend_review(self, review_id: str) -> dict | None:
        """A review screen takes the review: from now on the request waits for the decision.
        Called once, when the screen opens; nobody has to keep asking."""
        with self.lock:
            review = self.reviews.get(review_id)
            if review is None or review.state != "open":
                return None
            review.attended = True
            self.unattended.discard(review.session_id)
            self.store.event("review_attended", review.session_id, review=review.id,
                             waited_ms=round((self.clock() - review.created) * 1000))
            return {"id": review.id, "session_id": review.session_id, "items": review.items}

    def review_step(self, review_id: str) -> tuple[str, float]:
        """One look at a review: closes it when its time is over, and says what it is now and
        after how many seconds it can change by time alone (a decision can end it sooner).
        States: not_found | open | resolved | unattended | timeout."""
        with self.lock:
            review = self.reviews.get(review_id)
            if review is None:
                return "not_found", 0.0
            if review.state != "open":
                return review.state, 0.0
            age = self.clock() - review.created
            grace = self.grace_unattended if review.session_id in self.unattended else self.grace
            if age > self.review_timeout:
                review.state = "timeout"
            elif not review.attended and age > grace:
                review.state = "unattended"
                self.unattended.add(review.session_id)
            if review.state != "open":
                review.wake()
                self.store.event("review_closed", review.session_id, review=review.id, reason=review.state,
                                 attended=review.attended, open_ms=round(age * 1000),
                                 waited_short=review.state == "unattended" and age < self.grace)
                return review.state, 0.0
            return "open", max(0.01, (self.review_timeout if review.attended else grace) - age + 0.005)

    def watch_review(self, review_id: str, watcher) -> bool:
        """`watcher()` is called once the review is over. False: it is over already, or unknown."""
        with self.lock:
            review = self.reviews.get(review_id)
            if review is None or review.state != "open":
                return False
            review.watchers.append(watcher)
            return True

    def unwatch_review(self, review_id: str, watcher) -> None:
        """Without the lock, so that a waiter that is cancelled can leave without waiting for it."""
        review = self.reviews.get(review_id)
        try:
            review.watchers.remove(watcher)
        except (AttributeError, ValueError):
            pass

    def wait_review(self, review_id: str, timeout: float = 25.0) -> str:
        """Blocks up to `timeout` seconds. 'waiting' means: call again. Holds a thread while it
        waits; the HTTP interface waits without one (app.py)."""
        deadline = self.clock() + timeout
        while True:
            state, again = self.review_step(review_id)
            if state != "open":
                return state
            now = self.clock()
            if now >= deadline:
                return "waiting"
            # Sleep until something can change: a decision (the event), the end of the grace period, the deadline.
            self.reviews[review_id].event.wait(max(0.01, min(0.5, deadline - now, again)))

    def resolve_review(self, review_id: str, decisions: dict[int, str], default: str = "confirmed") -> dict:
        with self.lock:
            review = self.reviews.get(review_id)
            if review is None or review.state != "open":
                return {"status": "not_found"}
            if default not in DECISIONS:
                raise ValueError("unknown default decision")
            entries, columns = [], []
            counts: dict[str, int] = {}
            for item in review.items:
                decision = decisions.get(item["index"], default)
                if decision not in DECISIONS:
                    raise ValueError("unknown decision: " + str(decision))
                counts[decision] = counts.get(decision, 0) + 1
                if item["index"] in review.columns:
                    columns.append((item["entity_type"], review.columns[item["index"]], decision))
                else:
                    entries.append({"entity_type": item["entity_type"], "text": item["text"], "decision": decision})
            # Columns first: what was said about a single value of the same request has the last word.
            for entity_type, values, decision in columns:
                self._decide_column(review.session_id, entity_type, values, decision)
            self._decide(review.session_id, entries)
            review.state = "resolved"
            review.wake()
            self.store.event("review_resolved", review.session_id, review=review.id, decisions=counts,
                             columns=[{"type": entity_type, "values": len(values), "decision": decision}
                                      for entity_type, values, decision in columns],
                             open_ms=round((self.clock() - review.created) * 1000))
            return {"status": "resolved", "count": len(review.items)}

    # ---- decisions --------------------------------------------------------------

    def _decide(self, session_id: str, entries: list[dict]) -> None:
        store = self.store
        for entry in entries:
            etype, text, decision = entry["entity_type"], entry["text"], entry["decision"]
            key = nz.decision_key(text, etype)
            if decision == "reset":
                store.delete_decision(GLOBAL, etype, text)
                if session_id != GLOBAL:
                    store.delete_decision(session_id, etype, text)
            elif decision == "once":
                store.set_decision(session_id, etype, text, "confirmed")
            elif decision in ("confirmed", "false_positive"):
                store.set_decision(GLOBAL, etype, text, decision)
                # The general decision replaces what was said for this chat only.
                if session_id != GLOBAL:
                    store.delete_decision(session_id, etype, text)
            else:
                raise ValueError("unknown decision: " + str(decision))
            if session_id != GLOBAL:
                vault = self.vault(session_id)
                if decision in ("confirmed", "once"):
                    # A value that only stands in table cells ("Max", a postal code) is not registered anew.
                    entity = vault.register(text, etype, decision) or vault.lookup(text, etype, spellings=False)
                    if entity is not None:
                        vault.set_origin(entity, decision)
                        vault.set_status(entity, "active")
                elif decision == "false_positive":
                    entity = vault.find(text, etype)
                    if entity is not None:
                        vault.set_status(entity, "released")
                elif decision == "reset":
                    entity = vault.find(text, etype)
                    if entity is not None:
                        vault.set_origin(entity, "auto")
                        vault.set_status(entity, "active")
            if decision in ("confirmed", "false_positive", "reset"):
                # The same value in other chats follows the general decision.
                status = "released" if decision == "false_positive" else "active"
                store.db.execute("UPDATE entities SET status=? WHERE entity_type=? AND norm_key=? AND session_id<>?",
                                 (status, etype, key, session_id))
                # Chats that hold this value are read anew; what was masked for them is void with that.
                for other in [sid for sid, held in self.vaults.items() if sid != session_id and (etype, key) in held.by_norm]:
                    del self.vaults[other]
        store.commit()
        self.global_epoch += 1

    def _decide_column(self, session_id: str, entity_type: str, values: list[tuple[str, str]], decision: str) -> None:
        """One decision for every value of a column; `values` are (decision key, value).

        "confirmed" and "once" are what they are for a single value. A false positive holds for
        this chat only: hundreds of names from one table do not belong on the list of values
        that are never masked anywhere."""
        store, db = self.store, self.store.db
        vault = self.vault(session_id)
        if decision == "confirmed":
            store.set_decisions(GLOBAL, entity_type, values, "confirmed")
            db.executemany("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                           [(session_id, entity_type, key) for key, _ in values])
            # The same values in other chats follow the general decision.
            db.executemany("UPDATE entities SET status='active' WHERE entity_type=? AND norm_key=? AND session_id<>?",
                           [(entity_type, key, session_id) for key, _ in values])
            for other in [sid for sid, held in self.vaults.items()
                          if sid != session_id and any((entity_type, key) in held.by_norm for key, _ in values)]:
                del self.vaults[other]
        elif decision == "once":
            store.set_decisions(session_id, entity_type, values, "confirmed")
        elif decision == "false_positive":
            store.set_decisions(session_id, entity_type, values, "false_positive")
        else:
            raise ValueError("unknown decision: " + str(decision))
        for key, _ in values:
            entity = vault.entities.get(vault.by_norm.get((entity_type, key)))
            if entity is None:
                continue
            if decision == "false_positive":
                vault.set_status(entity, "released")
            else:
                vault.set_origin(entity, decision)
                vault.set_status(entity, "active")
        self.store.commit()
        self.global_epoch += 1

    def decide(self, session_id: str, entries: list[dict]) -> dict:
        with self.lock:
            self._decide(session_id, entries)
            self.store.event("decision", session_id, decisions=[
                {"entity_type": entry["entity_type"], "decision": entry["decision"]} for entry in entries])
            return {"status": "ok", "saved": len(entries)}

    def decisions(self, scope_id: str | None = None) -> list[dict]:
        with self.lock:
            sql = "SELECT scope_id, entity_type, norm_key, raw_sample, decision, created_at FROM decisions"
            rows = self.store.db.execute(sql + (" WHERE scope_id=?" if scope_id else "") + " ORDER BY created_at DESC, rowid DESC",
                                         (scope_id,) if scope_id else ()).fetchall()
            return [{"scope_id": r[0], "entity_type": r[1], "norm_key": r[2], "text": r[3], "decision": r[4],
                     "created_at": r[5]} for r in rows]

    # ---- what a chat holds ------------------------------------------------------

    def findings(self, session_id: str) -> dict:
        """Every value of this chat with its tokens, spellings and how it is rated."""
        with self.lock:
            vault = self.vault(session_id)
            out = []
            for entity in vault.entities.values():
                scope = self.store.decision_scope(session_id, entity.entity_type, entity.surfaces[0]) if entity.surfaces else None
                if scope is None:
                    rating = "open"
                elif scope[0] == "false_positive":
                    rating = "false_positive"
                else:
                    rating = "confirmed" if scope[1] == "global" else "once"
                out.append({"entity_type": entity.entity_type, "index": entity.idx, "token": entity.token(),
                            "text": entity.surfaces[0] if entity.surfaces else "",
                            "surfaces": list(entity.surfaces), "masked": entity.status == "active",
                            "rating": rating})
            return {"session_id": session_id, "findings": out,
                    "open": sum(1 for f in out if f["rating"] == "open")}

    # ---- housekeeping -----------------------------------------------------------

    def delete_session(self, session_id: str) -> None:
        with self.lock:
            db = self.store.db
            for table in ("entities", "surfaces", "aliases"):
                db.execute(f"DELETE FROM {table} WHERE session_id=?", (session_id,))
            db.execute("DELETE FROM decisions WHERE scope_id=? AND scope_id<>?", (session_id, GLOBAL))
            db.execute("DELETE FROM session_owners WHERE session_id=?", (session_id,))
            self.store.commit()
            self.vaults.pop(session_id, None)
            self.unattended.discard(session_id)
            self.global_epoch += 1
            self.store.event("session_deleted", session_id)

    def purge(self, older_than_days: int) -> int:
        with self.lock:
            rows = self.store.db.execute(
                "SELECT session_id FROM entities GROUP BY session_id HAVING MAX(created_at) < datetime('now', ?)",
                (f"-{int(older_than_days)} days",)).fetchall()
            for (session_id,) in rows:
                self.delete_session(session_id)
            self.known.purge(older_than_days)
            self.store.db.execute("DELETE FROM events WHERE ts < datetime('now', ?)", (f"-{int(older_than_days)} days",))
            self.store.commit()
            self.store.event("purge", sessions=len(rows), older_than_days=int(older_than_days))
            return len(rows)

    def sessions(self) -> list[dict]:
        """Chats that hold values, newest first. Counts only; the values are in `export`."""
        with self.lock:
            rows = self.store.db.execute(
                "SELECT session_id, COUNT(*), MAX(created_at) FROM entities GROUP BY session_id ORDER BY MAX(created_at) DESC").fetchall()
            return [{"session_id": r[0], "entities": r[1], "last_value_at": r[2]} for r in rows]

    def stats(self) -> dict:
        with self.lock:
            db = self.store.db
            return {
                "sessions_in_memory": len(self.vaults),
                "sessions": db.execute("SELECT COUNT(DISTINCT session_id) FROM entities").fetchone()[0],
                "entities": db.execute("SELECT COUNT(*) FROM entities").fetchone()[0],
                "entities_by_type": dict(db.execute("SELECT entity_type, COUNT(*) FROM entities GROUP BY entity_type").fetchall()),
                "decisions": dict(db.execute("SELECT decision, COUNT(*) FROM decisions WHERE scope_id=? GROUP BY decision",
                                             (GLOBAL,)).fetchall()),
                "open_reviews": sum(1 for r in self.reviews.values() if r.state == "open"),
                "known_pieces": self.known.count(),
                "prepare": {"waiting": len(self.prepare_queue), "chars": self.prepare_chars},
                "cache": {"detections": len(self.detections.entries), "masked": len(self.masked.entries),
                          "structures": len(self.structures.entries), "pieces": len(self.known.recent.entries),
                          "budget_mb": self.cache_bytes // 1_000_000,
                          "used_mb": {"masked": round(self.masked.weight / 1e6, 1), "structures": round(self.structures.weight / 1e6, 1),
                                      "detections": round(self.detections.weight / 1e6, 1),
                                      "pieces": round(self.known.recent.weight / 1e6, 1)},
                          "max_chats": self.max_chats,
                          "hits": self.detections.hits + self.masked.hits,
                          "misses": self.detections.misses + self.masked.misses,
                          "decision_epoch": self.global_epoch},
            }

    def export(self, session_id: str) -> dict:
        with self.lock:
            vault = self.vault(session_id)
            by_entity: dict[tuple[str, int], list[str]] = {}
            for alias, (_, key) in vault.aliases.items():
                by_entity.setdefault(key, []).append(alias)
            return {"session_id": session_id, "entity_count": len(vault.entities), "entities": [
                {"token": e.token(), "entity_type": e.entity_type, "status": e.status, "origin": e.origin,
                 "spellings": {e.token(v): s for v, s in enumerate(e.surfaces, start=1)},
                 "aliases": sorted(by_entity.get(e.key, []))}
                for e in vault.entities.values()]}
