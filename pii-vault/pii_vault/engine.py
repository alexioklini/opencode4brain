"""What the service does with a request: detect, ask or decide, mask, turn back.

All state lives here and in SQLite; the opencode plugin keeps nothing.
"""
from __future__ import annotations

import functools
import collections
import heapq
import json
import re
import threading
import time
import uuid
from dataclasses import dataclass, field

from . import normalize as nz
from . import structured
from .vault import (GLOBAL, KEPT_TYPES, ORIGIN_RANK, TEAM, USER, Cache, Detections, KeptNames, SessionVault, Store,
                    covered, digest, findings_weight, level, team_scope, user_scope, within)

MODES = ("full", "fast", "vault")
# "once" masks in this chat only, "once_false_positive" leaves a value readable in this chat only
# (1.8.0): both are kept for the chat (a decision of scope session) and asked again in the next one;
# neither counts as a vote.
DECISIONS = ("confirmed", "once", "false_positive", "once_false_positive")
CHAT_ONLY = ("once", "once_false_positive")


def column_key(entity_type: str, header: str, mark: str) -> str:
    """A table column as the chat's list names it: short, the same for the same column."""
    return digest("\x00".join((entity_type, header, mark)))[:16]
# A false positive for these never rises from a user to a team or to all, however many say so:
# what they hold opens something, or names exactly one person.
NO_RISE = ("API_KEY", "DB_URI","IBAN_CODE", "BIC_CODE", "CREDIT_CARD", "PASSPORT_ID", "AT_SVNR", "AT_DE_TAX_ID")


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
    # item index -> (header, table mark, label, source): what a rule for the column is known by
    column_keys: dict[int, tuple[str, str, str, str]] = field(default_factory=dict)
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
                 cache_mb: int = 512, max_chats: int = 300, rise_team: int = 2, rise_all: int = 2,
                 no_rise=NO_RISE):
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
        # From a user to a team to all: so many users of one team, or so many who share no team,
        # must call a value a false positive (0: never).
        self.rise_team, self.rise_all = int(rise_team), int(rise_all)
        self.no_rise = frozenset(no_rise or ())
        self.people: dict[int, tuple] = {}    # user id -> name and teams as last seen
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
        # Names of files and folders (`keep` of a request): the list as sent, and where its names
        # stand in a text.
        self.kept_lists = Cache(16)
        self.kept_spans = Cache(50_000)
        # Which types are found (1.10.0): what the administration stored holds over the starting
        # values of the environment.
        stored = store.type_states()
        if stored:
            nz.apply(stored)

    @property
    def lock(self):
        return self.store.lock

    def vault(self, session_id: str) -> SessionVault:
        vault = self.vaults.get(session_id)
        if vault is not None and vault.types != nz.types_tag() and not any(
                review.session_id == session_id and review.state == "open" for review in self.reviews.values()):
            # The types were switched since this chat was read (1.10.0): read anew, so that values
            # of a type switched off are hidden and those of one switched on come back. A chat
            # waiting for a review keeps its vault until the review is over.
            del self.vaults[session_id]
            vault = None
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

        types = nz.current()

        def work(gate):
            # Free text: types switched off, or found only as a table column, are no finding (1.9.0).
            # The settings of the moment the request came hold for all of its search (1.10.0).
            with nz.using(types):
                return [found for found in search(gate) if not nz.free_text_off(found.entity_type)]

        def search(gate):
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
        return self._once(self.detections, (mode, digest(text), nz.tag_of(types)), work, timing,
                          keep=lambda: not stats.get("reduced"))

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

    def _mask(self, vault: SessionVault, text: str, keep: KeptNames | None = None, mark: tuple = ()) -> str:
        key = (vault.serial, digest(text)) + ((mark,) if mark else ())
        return self._masked(vault, key, text, None, lambda: vault.replace(text, keep))

    # ---- names of files and folders ---------------------------------------------------

    def _kept(self, names) -> KeptNames | None:
        """The names of a request's `keep`, made ready once for as long as the list stays the same."""
        if not names:
            return None
        key = (digest("\x00".join(name if isinstance(name, str) else "" for name in names)),)
        with self.cache_lock:
            kept = self.kept_lists.get(key)
            if kept is None:
                kept = KeptNames(names)
                self.kept_lists.put(key, kept)
        return kept or None

    def _kept_spans(self, keep: KeptNames | None, text: str) -> tuple:
        """Where the kept names stand in a text; () for none. Part of what a masked text is kept by."""
        if keep is None or not text:
            return ()
        key = (keep.id, digest(text))
        with self.cache_lock:
            spans = self.kept_spans.get(key)
        if spans is None:
            spans = tuple(keep.spans(text))
            with self.cache_lock:
                self.kept_spans.put(key, spans)
        return spans

    @staticmethod
    def _only_kept(text: str, spans: tuple, surface: str) -> bool:
        """Whether a name found in the text stands there only as part of names of files and
        folders (vault.covered): wherever it stands (in any case, to be on the safe side)."""
        words = [word for word in surface.split() if word]
        if not spans or not words:
            return False
        pattern = re.compile((r"(?<!\w)" if re.match(r"\w", words[0]) else "") + r"\s+".join(re.escape(word) for word in words)
                             + (r"(?!\w)" if re.search(r"\w$", words[-1]) else ""), re.IGNORECASE)
        seen = False
        for match in pattern.finditer(text):
            if not covered(spans, text, match.start(), match.end()):
                return False
            seen = True
        return seen

    # ---- tables ------------------------------------------------------------------

    def _structure(self, text: str, mode: str, strict: bool, timing: dict | None = None) -> structured.Plan | None:
        """The tables of a text and their personal columns; like detection it depends on the
        text alone and is kept for all chats. None: nothing but plain text."""
        if mode == "full" and len(text) > self.max_full_chars:
            mode = "fast"
        types = nz.current()

        def work(gate):
            with gate, nz.using(types):   # a sample of each column goes through the detector
                # A large table takes a processor for a good part of a second. With detection
                # processes it is analysed there, beside this process instead of inside it:
                # several users reading tables in the same moment then do not wait in one line.
                workers = getattr(self.detector, "workers", None)
                if workers is not None and mode in ("full", "fast") and len(text) >= self.STRUCTURE_ELSEWHERE:
                    return workers.structure(text, mode, strict) or False
                return structured.analyze(text, self.detector if mode in ("full", "fast") else None, mode, strict) or False

        found = self._once(self.structures, (mode, strict, digest(text), nz.tag_of(types)), work, timing)
        return found or None

    def _decisions(self, session_id: str, entity_type: str) -> dict[str, tuple[str, str]]:
        """Decisions of one type for this chat, read once per state of the decisions: a column
        asks for thousands of them."""
        cached = self._decision_maps.get((session_id, entity_type))
        if cached is None or cached[0] != self.global_epoch:
            if len(self._decision_maps) > 8192:
                self._decision_maps.clear()
            cached = (self.global_epoch, self.store.decision_map(self.store.scopes(session_id), entity_type))
            self._decision_maps[(session_id, entity_type)] = cached
        return cached[1]

    def _column_rules(self, session_id: str) -> dict[tuple[str, str, str], tuple[str, str]]:
        cached = self._decision_maps.get((session_id, "\x00columns"))
        if cached is None or cached[0] != self.global_epoch:
            cached = (self.global_epoch, self.store.column_rules(self.store.scopes(session_id)))
            self._decision_maps[(session_id, "\x00columns")] = cached
        return cached[1]

    def _columns(self, session_id: str, vault: SessionVault, plan: structured.Plan, source: str, interactive: bool,
                 pending: dict, covered: set, auto: bool = False) -> None:
        """Takes the values of personal columns into the vault: each by its own decision, else by
        the rule for its column. Columns nobody has decided yet are asked about as one item each,
        or masked when nobody is asked."""
        rules = self._column_rules(session_id)
        for group in plan.groups:
            self._note_members(session_id, vault, group, source)
            decisions = self._decisions(session_id, group.entity_type)
            rule = self._held(rules.get((group.entity_type, group.header, group.table)), auto)
            waiting: list[structured.Record] = []
            masked = False
            for record in group.records:
                decision = self._held(decisions.get(record.norm_key), auto)
                if decision and decision[0] == "false_positive":
                    vault.note(group.entity_type, record.norm_key, "fp_known", record.surface)
                    continue
                entity = vault.lookup(record.surface, group.entity_type, record.norm_key, record.searchable)
                if decision is None and rule is not None:
                    if rule[0] == "false_positive":
                        vault.waived.add((group.entity_type, record.norm_key))
                        vault.note(group.entity_type, record.norm_key, "fp_known", record.surface)
                        continue
                    decision = rule
                if decision:
                    origin = "confirmed" if decision[1] != "session" else "once"
                elif entity is not None and entity.origin != "auto":
                    origin = entity.origin   # another spelling of a value that was already rated in this chat
                elif interactive:
                    waiting.append(record)
                    if entity is not None:
                        covered.add(entity.key)
                        masked = True
                    else:
                        vault.note(group.entity_type, record.norm_key, "open", record.surface)
                    continue
                else:
                    origin = "auto"
                if entity is None or ORIGIN_RANK[origin] > ORIGIN_RANK.get(entity.origin, 0) \
                        or (record.searchable and record.surface not in entity.surfaces) \
                        or any(text not in entity.surfaces for text in record.texts):
                    entity = vault.add_record(record.surface, group.entity_type, origin, norm_key=record.norm_key,
                                              searchable=record.searchable, bound=record.bound, texts=tuple(record.texts),
                                              aliases=getattr(record, "aliases", None))
                vault.note(entity.entity_type, entity.norm_key, "auto" if origin == "auto" else "known")
            if not waiting:
                continue
            key = ("column", group.entity_type, group.header, group.table)
            item = pending.get(key)
            if item is None:
                item = pending[key] = {
                    "entity_type": group.entity_type, "text": group.label, "score": None, "context": "", "source": source,
                    "masked": False, "column": {"headers": list(group.headers), "format": group.fmt, "rows": group.rows,
                                                "count": 0, "samples": []},
                    "_values": {}, "_rule": (group.header, group.table, group.label, source)}
            for record in waiting:
                item["_values"].setdefault(record.norm_key, record.surface)
            item["masked"] = item["masked"] or masked
            item["column"]["count"] = len(item["_values"])
            item["column"]["samples"] = list(item["_values"].values())[:3]
        vault.flush()

    def _note_members(self, session_id: str, vault: SessionVault, group: structured.Group, source: str) -> None:
        """Notes which column the values of `group` came from; a value keeps the first column it
        stood in. Only values not noted before are written: the same table comes with every request."""
        if vault.members is None:
            vault.members = set(self.store.db.execute(
                "SELECT entity_type, norm_key FROM column_members WHERE session_id=?", (session_id,)))
        new = [record.norm_key for record in group.records if (group.entity_type, record.norm_key) not in vault.members]
        if not new:
            return
        vault.members.update((group.entity_type, key) for key in new)
        self.store.db.executemany(
            "INSERT OR IGNORE INTO column_members (session_id, entity_type, norm_key, header, table_mark, label, source) "
            "VALUES (?,?,?,?,?,?,?)",
            [(session_id, group.entity_type, key, group.header, group.table, group.label, source) for key in new])

    def _mask_plan(self, vault: SessionVault, text: str, plan: structured.Plan, keep: KeptNames | None = None,
                   mark: tuple = ()) -> str:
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
        key = (vault.serial, digest(text), plan.mode, plan.strict) + ((mark,) if mark else ())
        return self._masked(vault, key, touch[1], touch[0], lambda: self._mask_plan_now(vault, text, plan, keep, mark))

    def _mask_plan_now(self, vault: SessionVault, text: str, plan: structured.Plan, keep: KeptNames | None = None,
                       mark: tuple = ()) -> str:
        entities: dict[tuple[int, int], object] = {}

        def kept(part: tuple, spans, left: int, right: int) -> bool:
            # A name within the name of a file or folder stays, in a cell as anywhere.
            return bool(spans) and plan.groups[part[2]].entity_type in KEPT_TYPES and within(spans, left, right)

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
                    if kept(part, mark, left, right):
                        continue
                    if left >= position:
                        pieces.append(text[position:left])
                        pieces.append(placeholder)
                        position = right
            pieces.append(text[position:])
            result = vault.replace("".join(pieces), keep)
        else:
            values = [value for _, _, value in plan.strings]
            for _, _, index, _, parts in plan.cells:
                value = values[index]
                spans = keep.spans(value) if keep and mark else []
                for part in reversed(parts):
                    if part[0] >= 0 and kept(part, spans, part[0], part[1]):
                        continue
                    placeholder = token(part) if part[0] >= 0 else None
                    if placeholder is not None:
                        value = value[:part[0]] + placeholder + value[part[1]:]
                values[index] = value
            # One search over all string values; a value cannot reach across the separator.
            joined = vault.replace("\x00".join(values), keep).split("\x00") if not any("\x00" in value for value in values) else None
            if joined is None or len(joined) != len(values):
                joined = [vault.replace(value, keep) for value in values]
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
                  request_id: str = "", keep: list[str] | None = None, auto: bool | None = False,
                  auto_default: bool = False) -> dict:
        """items: [{text, mode, source}]. Returns the masked texts and, when values still
        need a decision and somebody may be there to give it, a review to wait for.

        `keep`: names of existing files and folders (KeptNames). A person, organisation or place
        that stands only within one of them is not taken as a value, and no known one is masked
        within them.

        With `confidential`, a request that carries a confidentiality marking is not processed
        at all: the caller gets the hits and must not send the request to a cloud model.

        `auto` (»Automatisch schützen«): nobody is asked; a Fehlalarm of a team or of all does not
        hold in this chat, the owner's own decisions do. None: the chat's own choice, else
        `auto_default`. The answer says `auto` and, in `masked_new`, how many values were masked
        without a decision in this request. Nothing of it is remembered beyond the chat."""
        if auto is None:
            mode, chosen = self.store.session_mode(session_id)
            auto = mode if chosen else bool(auto_default)
        auto = bool(auto)
        if auto:
            interactive = False
        started = time.perf_counter()
        rescan = self._seen(session_id)
        if rescan:
            # the chat's values were deleted: everything it sends is searched in full once
            items = [{**item, "mode": "full"} for item in items]
        modes: dict[str, int] = {}
        for item in items:
            modes[item.get("mode") or "vault"] = modes.get(item.get("mode") or "vault", 0) + 1
        facts = {"items": len(items), "chars": sum(len(item.get("text") or "") for item in items), "modes": modes,
                 "interactive": bool(interactive), "auto": bool(auto), "rescan": rescan}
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
        kept = self._kept(keep)
        marks = [self._kept_spans(kept, item.get("text") or "") for item in items]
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
            if self.store.set_auto_mode(session_id, auto):
                self._apply_mode(session_id, auto)
            vault = self.vault(session_id)
            known_before = set(vault.entities)
            misses_before = self.masked.misses
            pending: dict[tuple, dict] = {}
            covered: set[tuple[str, int]] = set()   # values that are asked about as part of a column
            tables: list[dict] = []
            # The columns of every text first: a value of a column that was called a false
            # positive is not asked about where it stands alone, in whatever order the texts come.
            asked_columns: dict[tuple, dict] = {}
            first_in: list[list[tuple]] = []        # per text: the columns it is the first to ask about
            for item, plan in zip(items, plans):
                before = len(asked_columns)
                if plan is not None and plan.groups and item.get("text") and (item.get("mode") or "vault") in ("full", "fast"):
                    self._columns(session_id, vault, plan, item.get("source") or "", interactive, asked_columns, covered, auto)
                first_in.append(list(asked_columns)[before:])
            for item, plan, found_here, columns_here, mark in zip(items, plans, findings, first_in, marks):
                for key in columns_here:
                    pending[key] = asked_columns[key]
                text = item.get("text") or ""
                mode = item.get("mode") or "vault"
                if not text or mode not in ("full", "fast"):
                    continue
                if plan is not None:
                    tables.extend(plan.tables)
                # A chat's history comes again with every request. What a text holds was taken in
                # when it came first; going through it again changes nothing while no decision was
                # taken since – unless a finding of it is still waiting for one.
                applied = (digest(text), mode, self.global_epoch, bool(interactive), bool(auto)) + ((mark,) if mark else ())
                if applied in vault.applied:
                    continue
                asked = False
                for found in found_here:
                    surface = nz.collapse_space(found.text)
                    if found.entity_type == "PERSON":
                        surface = nz.strip_titles(surface) or surface
                    if nz.is_noise(surface, found.entity_type):
                        continue
                    if mark and found.entity_type in KEPT_TYPES and self._only_kept(text, mark, surface):
                        continue   # part of the name of a file or folder, nowhere else
                    found_key = nz.decision_key(surface, found.entity_type)
                    decision = self._held(self._decisions(session_id, found.entity_type).get(found_key), auto)
                    if decision and decision[0] == "false_positive":
                        known = None if (found.entity_type, found_key) in vault.noted else vault.lookup(surface, found.entity_type)
                        vault.note(*((known.entity_type, known.norm_key) if known else (found.entity_type, found_key)),
                                   "fp_known", surface)
                        continue
                    if decision:
                        entity = vault.register(surface, found.entity_type, "confirmed" if decision[1] != "session" else "once")
                        if entity is not None:
                            vault.note(entity.entity_type, entity.norm_key, "known")
                        continue
                    if (found.entity_type, found_key) in vault.waived:
                        continue   # a value of a column that is a false positive in this chat
                    known = vault.find(surface, found.entity_type)
                    if known is not None and known.origin != "auto":
                        # Another spelling of a value that was already rated in this chat.
                        vault.register(surface, known.entity_type, known.origin)
                        vault.note(known.entity_type, known.norm_key, "known")
                        continue
                    if interactive:
                        asked = True
                        key = (found.entity_type, found_key)
                        if key not in pending:
                            pending[key] = {"entity_type": found.entity_type, "text": surface,
                                            "score": round(float(found.score), 2), "context": found.context,
                                            "source": item.get("source") or "", "masked": known is not None}
                        vault.note(*((known.entity_type, known.norm_key) if known else key), "open", surface)
                    else:
                        entity = vault.register(surface, found.entity_type, "auto")
                        if entity is not None:
                            vault.note(entity.entity_type, entity.norm_key, "auto")
                            if entity.norm_key != found_key:
                                vault.forget(found.entity_type, found_key)   # it was asked about under its own spelling
                if not asked:
                    if len(vault.applied) > 20000:
                        vault.applied.clear()
                    vault.applied.add(applied)
            detected = time.perf_counter()
            texts = [self._mask(vault, item.get("text") or "", kept if mark else None, mark) if plan is None
                     else self._mask_plan(vault, item["text"], plan, kept if mark else None, mark)
                     for item, plan, mark in zip(items, plans, marks)]
            review = None
            if interactive:
                # Values masked earlier without anybody deciding are asked about as well.
                for text in texts:
                    for entity_key in vault.tokens_in(text):
                        entity = vault.entities[entity_key]
                        if entity.origin != "auto" or entity.status != "active" or entity_key in covered \
                                or entity_key in vault.hidden:
                            continue
                        key = (entity.entity_type, entity.norm_key)
                        if key not in pending:
                            pending[key] = {"entity_type": entity.entity_type, "text": entity.surfaces[0],
                                            "score": None, "context": "", "source": "", "masked": True}
                if pending:
                    review = self._open_review(session_id, list(pending.values()))
            done = time.perf_counter()
            new = [vault.entities[key] for key in vault.entities if key not in known_before]
            placeholders = sum(text.count("[[") for text in texts)
            vault.placed(placeholders)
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
                placeholders=placeholders)
            masked_new = sum(1 for e in new if e.origin == "auto")
            return {"texts": texts, "review": review, "confidential": [], "masked_new": masked_new, "auto": auto}

    def session_mode(self, session_id: str) -> dict:
        """The chat's mode for the switch: {mode: "auto"|"ask", chosen, auto_values: values masked
        without a decision that are still masked}."""
        with self.lock:
            auto, chosen = self.store.session_mode(session_id)
            vault = self.vault(session_id)
            # values of a type switched off (vault.hidden) are not masked and not counted
            left = sum(1 for entity in vault.entities.values()
                       if entity.origin == "auto" and entity.status == "active" and entity.key not in vault.hidden)
            return {"mode": "auto" if auto else "ask", "chosen": chosen, "auto_values": left}

    def set_session_mode(self, session_id: str, mode: str) -> dict:
        """The user's choice for one chat; holds from the next request on (and at once for the
        values a Fehlalarm of a team or of all concerns)."""
        with self.lock, self.store.batch():
            auto = mode == "auto"
            if self.store.set_auto_mode(session_id, auto, chosen=True):
                self._apply_mode(session_id, auto)
            self.store.event("session_mode", session_id, "", 0.0, mode=mode)
        return self.session_mode(session_id)

    def keep_auto(self, session_id: str) -> dict:
        """»Behalten« after switching back to »Ich entscheide« (1.7.1): the values this chat masked
        without anybody deciding stay masked as decided »nur diesmal« – not asked again here, and,
        like every chat-only decision, never remembered beyond this chat."""
        with self.lock, self.store.batch():
            vault = self.vault(session_id)
            kept = 0
            for entity in list(vault.entities.values()):
                if entity.origin != "auto" or entity.status != "active" or entity.key in vault.hidden:
                    continue
                vault.set_origin(entity, "once")
                vault.note(entity.entity_type, entity.norm_key, "user", entity.surfaces[0] if entity.surfaces else "", decided=True)
                kept += 1
            self.store.event("keep_auto", session_id, "", 0.0, kept=kept)
        return {**self.session_mode(session_id), "kept": kept}

    @staticmethod
    def _held(decision, auto: bool):
        """The decision that holds in a chat: in the mode »Automatisch schützen« a Fehlalarm of a
        team or of all does not (the value is masked), the owner's and the chat's own do."""
        if auto and decision and decision[0] == "false_positive" and decision[1] in ("global", "team"):
            return None
        return decision

    def _apply_mode(self, session_id: str, auto: bool) -> None:
        """The chat's mode changed: values released by a Fehlalarm of a team or of all are masked
        again (automatic) or released again (asking). The chat's vault is read anew."""
        db = self.store.db
        scopes = self.store.scopes(session_id)
        rows = db.execute("SELECT entity_type, norm_key, status FROM entities WHERE session_id=?", (session_id,)).fetchall()
        for etype, key, status in rows:
            found = self.store.effective(scopes, etype, key)
            if not found or found[0] != "false_positive" or found[1] not in ("global", "team"):
                continue
            want = "active" if auto else "released"
            if status != want:
                db.execute("UPDATE entities SET status=? WHERE session_id=? AND entity_type=? AND norm_key=?",
                           (want, session_id, etype, key))
                self._renote(session_id, etype, key, None if auto else found)
        self.vaults.pop(session_id, None)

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

    def tokens(self, session_id: str, only=None) -> dict[str, str]:
        with self.lock:
            return self.vault(session_id).tokens(only)

    # ---- reviews ----------------------------------------------------------------

    def _open_review(self, session_id: str, items: list[dict]) -> dict:
        columns: dict[int, list[tuple[str, str]]] = {}
        keys: dict[int, tuple] = {}
        for index, item in enumerate(items, start=1):
            item["index"] = index
            values = item.pop("_values", None)
            rule = item.pop("_rule", None)
            if values is not None:
                columns[index] = list(values.items())
                keys[index] = rule
        # One open review per chat: a newer request replaces the older question.
        for old in self.reviews.values():
            if old.session_id == session_id and old.state == "open":
                old.state = "unattended"
                old.wake()
        review = Review(str(uuid.uuid4()), session_id, items, self.clock(), columns=columns, column_keys=keys)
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

    def resolve_review(self, review_id: str, decisions: dict[int, str], default: str = "confirmed",
                       user: dict | None = None) -> dict:
        """`user`: who decides; None is the administration, whose word holds for all."""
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
                    columns.append((item["entity_type"], review.columns[item["index"]], decision,
                                    review.column_keys.get(item["index"])))
                else:
                    entries.append({"entity_type": item["entity_type"], "text": item["text"], "decision": decision})
            # Columns first: what was said about a single value of the same request has the last word.
            for entity_type, values, decision, rule in columns:
                self._decide_column(review.session_id, entity_type, values, decision, rule, user)
            self._decide(review.session_id, entries, user)
            review.state = "resolved"
            review.wake()
            self.store.event("review_resolved", review.session_id, review=review.id, decisions=counts,
                             columns=[{"type": entity_type, "values": len(values), "decision": decision}
                                      for entity_type, values, decision, _ in columns],
                             open_ms=round((self.clock() - review.created) * 1000))
            return {"status": "resolved", "count": len(review.items)}

    # ---- decisions --------------------------------------------------------------

    def seen(self, user: dict) -> None:
        """A caller as the router named them. When the teams changed, what the user's votes add up
        to is worked out anew."""
        mark = (user.get("name"), user.get("display_name"), tuple(sorted(team["id"] for team in user.get("teams") or [])))
        if self.people.get(user["id"]) == mark:
            return
        with self.lock:
            moved = self.store.see(user)
            if moved or user["id"] not in self.people:
                db, mine = self.store.db, user_scope(user["id"])
                for etype, key in db.execute("SELECT entity_type, norm_key FROM decisions WHERE scope_id=?", (mine,)).fetchall():
                    self._follow(etype, key, "", self._derive(etype, key))
                # The user's chats follow the rules of the teams joined and stop following those of the teams left.
                for team in moved:
                    for etype, key in db.execute("SELECT entity_type, norm_key FROM decisions WHERE scope_id=?",
                                                 (team_scope(team),)).fetchall():
                        self._follow(etype, key, "", {mine})
                self.store.commit()
                self.global_epoch += 1
            self.people[user["id"]] = mark

    def _derive(self, etype: str, key: str) -> set[str]:
        """Works out what the users' votes on one value add up to, and returns the scopes whose
        rule came or went. Only false positives rise: for a team when `rise_team` of its members
        say so and none of them wants the value masked; for all when `rise_all` users who share no
        team say so and nobody wants it masked. A rule the administration lifted stays lifted."""
        db = self.store.db
        votes: dict[int, str] = {}
        sample = ""
        for scope, decision, raw in db.execute(
                "SELECT scope_id, decision, raw_sample FROM decisions WHERE entity_type=? AND norm_key=? AND scope_id LIKE 'user:%'",
                (etype, key)):
            votes[int(scope[len(USER):])] = decision
            sample = raw
        teams = {user: {team["id"] for team in self.store.teams(user)} for user in votes}
        free = [user for user, decision in votes.items() if decision == "false_positive"]
        mask = [user for user, decision in votes.items() if decision == "confirmed"]
        wanted: dict[str, list[int]] = {}
        if etype not in self.no_rise:
            if self.rise_team > 0:
                for team in sorted(set().union(*teams.values()) if teams else ()):
                    members = [user for user in free if team in teams[user]]
                    if len(members) >= self.rise_team and not any(team in teams[user] for user in mask):
                        wanted[team_scope(team)] = members
            if self.rise_all > 0 and not mask:
                apart = self._apart(sorted(free), teams, self.rise_all)
                if apart:
                    wanted[GLOBAL] = apart
        held = {scope: (decision, origin) for scope, decision, origin in db.execute(
            "SELECT scope_id, decision, origin FROM decisions WHERE entity_type=? AND norm_key=? "
            "AND (scope_id=? OR scope_id LIKE 'team:%')", (etype, key, GLOBAL))}
        changed: set[str] = set()
        names = None
        for scope, (decision, origin) in held.items():
            if origin == "rule" and scope not in wanted:
                db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?", (scope, etype, key))
                changed.add(scope)
                names = names or self.store.names()
                self.store.event("rule_withdrawn", level=level(scope), team=names.get(scope, "") if scope != GLOBAL else "",
                                 scope=scope, entity_type=etype, votes_free=sorted(free), votes_mask=sorted(mask))
        for scope, voters in wanted.items():
            if scope in held:
                continue   # derived already, set by hand, from before, or lifted
            self.store.set_decisions(scope, etype, [(key, sample)], "false_positive", "rule")
            changed.add(scope)
            names = names or self.store.names()
            self.store.event("rule_derived", level=level(scope), team=names.get(scope, "") if scope != GLOBAL else "",
                             scope=scope, entity_type=etype, voters=sorted(voters))
        return changed

    @staticmethod
    def _apart(users: list[int], teams: dict[int, set[int]], count: int) -> list[int] | None:
        """`count` users no two of whom share a team (a user without a team shares none), or None."""
        def pick(chosen: list[int], rest: list[int]) -> list[int] | None:
            if len(chosen) >= count:
                return chosen
            for position, user in enumerate(rest):
                if all(not (teams[user] & teams[other]) for other in chosen):
                    found = pick(chosen + [user], rest[position + 1:])
                    if found:
                        return found
            return None
        return pick([], users[:40])

    def _follow(self, etype: str, key: str, session_id: str, changed: set[str]) -> None:
        """The same value in the other chats these scopes reach follows what holds for it now."""
        if not changed:
            return
        db = self.store.db
        for (other,) in db.execute("SELECT DISTINCT session_id FROM entities WHERE entity_type=? AND norm_key=? AND session_id<>?",
                                   (etype, key, session_id)).fetchall():
            scopes = self.store.scopes(other)
            if not changed.intersection(scopes):
                continue
            found = self.store.effective(scopes, etype, key)
            if found and found[0] == "false_positive" and found[1] in ("global", "team") and self.store.auto_mode(other):
                continue   # a chat in the mode »Automatisch schützen« keeps it masked
            status = "released" if found and found[0] == "false_positive" else "active"
            moved = db.execute("UPDATE entities SET status=? WHERE session_id=? AND entity_type=? AND norm_key=? AND status<>?",
                               (status, other, etype, key, status)).rowcount
            # A chat that holds this value is read anew; what was masked for it is void with that.
            if moved:
                self.vaults.pop(other, None)
                self._renote(other, etype, key, found)

    def _drop(self, scope: str, etype: str, key: str, sample: str = "") -> set[str]:
        """Takes one decision away. A derived rule leaves a mark, so that the same votes do not
        bring it back; taking the mark away lets the votes speak again."""
        db = self.store.db
        row = db.execute("SELECT decision, origin, raw_sample FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                         (scope, etype, key)).fetchone()
        if row is None:
            return set()
        db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?", (scope, etype, key))
        if row[1] == "rule":
            self.store.set_decisions(scope, etype, [(key, row[2] or sample)], "blocked", "admin")
            self.store.event("rule_lifted", level=level(scope), scope=scope, entity_type=etype)
        return {scope}

    def _decide(self, session_id: str, entries: list[dict], user: dict | None = None) -> None:
        """What a user says holds for that user (and counts as a vote); what the administration
        says (`user` None) holds for all. "once" and "once_false_positive" hold for the chat:
        kept as a decision of the chat (the narrowest scope, it wins there), no vote, nothing
        derived, no other chat follows."""
        store = self.store
        mine = user_scope(user["id"]) if user else GLOBAL
        origin = "" if user else "admin"
        for entry in entries:
            etype, text, decision = entry["entity_type"], entry["text"], entry["decision"]
            key = nz.decision_key(text, etype)
            changed = {session_id}
            if decision == "reset":
                changed |= self._drop(mine, etype, key, text) if not user else {mine}
                if user:
                    store.delete_decision(mine, etype, text)
                if session_id != GLOBAL:
                    store.delete_decision(session_id, etype, text)
            elif decision == "once":
                store.set_decision(session_id, etype, text, "confirmed")
            elif decision == "once_false_positive":
                store.set_decision(session_id, etype, text, "false_positive")
            elif decision in ("confirmed", "false_positive"):
                store.set_decision(mine, etype, text, decision, origin)
                changed.add(mine)
                # The wider decision replaces what was said for this chat only.
                if session_id != GLOBAL:
                    store.delete_decision(session_id, etype, text)
            else:
                raise ValueError("unknown decision: " + str(decision))
            if user and decision not in CHAT_ONLY:
                changed |= self._derive(etype, key)
            if session_id != GLOBAL:
                vault = self.vault(session_id)
                if decision in ("confirmed", "once"):
                    # A value that only stands in table cells ("Max", a postal code) is not registered anew.
                    entity = vault.register(text, etype, decision) or vault.lookup(text, etype, spellings=False)
                    if entity is not None:
                        vault.set_origin(entity, decision)
                        vault.set_status(entity, "active")
                        vault.note(entity.entity_type, entity.norm_key, "user", decided=True)
                        if (entity.entity_type, entity.norm_key) != (etype, key):
                            vault.forget(etype, key)
                elif decision in ("false_positive", "once_false_positive"):
                    entity = vault.find(text, etype)
                    if entity is not None:
                        vault.set_status(entity, "released")
                    vault.note(*((entity.entity_type, entity.norm_key) if entity else (etype, key)), "fp_user", text, decided=True)
                elif decision == "reset":
                    entity = vault.find(text, etype)
                    if entity is not None:
                        # What still holds for the value from further out (a team, all) applies again.
                        found = store.effective(store.scopes(session_id), etype, key)
                        vault.set_origin(entity, "confirmed" if found and found[0] == "confirmed" else "auto")
                        vault.set_status(entity, "released" if found and found[0] == "false_positive" else "active")
                        vault.note(entity.entity_type, entity.norm_key, "fp_known" if entity.status == "released"
                                   else "known" if found else "auto", decided=True)
                    else:
                        vault.forget(etype, key)
            if decision not in CHAT_ONLY:
                self._follow(etype, key, session_id, changed)
        store.commit()
        self.global_epoch += 1

    def _decide_column(self, session_id: str, entity_type: str, values: list[tuple[str, str]], decision: str,
                       rule: tuple[str, str, str, str] | None = None, user: dict | None = None) -> None:
        """One decision for a whole column; `values` are (decision key, value) of the column as
        it stands in this chat. What is kept is one rule for the column (known again by its
        header and the headers of its table), not a decision per value: new rows of the same
        table follow it, and the values do not count as votes.

        "confirmed" holds for the user (for all when the administration decides), "once" and a
        false positive for this chat only: a column false positive ("false_positive" or
        "once_false_positive", the same here) never goes beyond the chat."""
        store = self.store
        vault = self.vault(session_id)
        if decision not in DECISIONS:
            raise ValueError("unknown decision: " + str(decision))
        if decision == "once_false_positive":
            decision = "false_positive"
        if rule is not None:
            header, mark, label, source = rule
            scope = session_id if decision != "confirmed" else user_scope(user["id"]) if user else GLOBAL
            store.set_column_rule(scope, entity_type, header, mark, label, source,
                                  "false_positive" if decision == "false_positive" else "confirmed", "" if user else "admin")
            if scope != session_id:
                store.db.execute("DELETE FROM column_rules WHERE scope_id=? AND entity_type=? AND header=? AND table_mark=?",
                                 (session_id, entity_type, header, mark))
        for key, value in values:
            if decision == "false_positive":
                vault.waived.add((entity_type, key))
            else:
                vault.waived.discard((entity_type, key))
            vault.note(entity_type, key, "fp_user" if decision == "false_positive" else "user", value, decided=True)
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

    def decide(self, session_id: str, entries: list[dict], user: dict | None = None) -> dict:
        with self.lock:
            self._decide(session_id, entries, user)
            self.store.event("decision", session_id, user=user["id"] if user else None, decisions=[
                {"entity_type": entry["entity_type"], "decision": entry["decision"]} for entry in entries])
            return {"status": "ok", "saved": len(entries)}

    def decide_column(self, session_id: str, key: str, decision: str, user: dict | None = None) -> dict | None:
        """Rates a whole column of this chat anew (`key` as `findings` names its group).
        None when the chat has no such column."""
        with self.lock:
            columns: dict[tuple, list[str]] = {}
            for etype, norm_key, header, mark, label, source in self.store.db.execute(
                    "SELECT entity_type, norm_key, header, table_mark, label, source FROM column_members WHERE session_id=?",
                    (session_id,)):
                if column_key(etype, header, mark) == key:
                    columns.setdefault((etype, header, mark, label, source), []).append(norm_key)
            if not columns:
                return None
            vault = self.vault(session_id)
            count = 0
            for (etype, header, mark, label, source), keys in columns.items():
                values = []
                for norm_key in keys:
                    entity = vault.entities.get(vault.by_norm.get((etype, norm_key)))
                    values.append((norm_key, entity.surfaces[0] if entity is not None and entity.surfaces else ""))
                self._decide_column(session_id, etype, values, decision, (header, mark, label, source), user)
                count += len(values)
            self.store.event("decision", session_id, user=user["id"] if user else None,
                             decisions=[{"entity_type": etype, "decision": decision} for etype, *_ in columns],
                             column=key, values=count)
            return {"status": "ok", "values": count}

    def _renote(self, session_id: str, etype: str, key: str, found) -> None:
        """A value of a chat whose treatment changed by a decision taken elsewhere: its finding
        says so, unless somebody decided about it in that chat. The chat's vault is read anew."""
        how = "fp_known" if found and found[0] == "false_positive" else "known" if found else "auto"
        self.store.db.execute(
            "UPDATE findings SET how=? WHERE session_id=? AND entity_type=? AND norm_key=? AND how NOT IN ('user','fp_user')",
            (how, session_id, etype, key))

    def drop_decision(self, scope_id: str, entity_type: str, key: str) -> None:
        """The administration takes one decision away, whoever it holds for."""
        with self.lock:
            changed = self._drop(scope_id, entity_type, key)
            changed |= self._derive(entity_type, key)
            if level(scope_id) == "session" and scope_id in self.vaults:
                self.vaults.pop(scope_id)
                found = self.store.effective(self.store.scopes(scope_id), entity_type, key)
                self.store.db.execute("UPDATE entities SET status=? WHERE session_id=? AND entity_type=? AND norm_key=?",
                                      ("released" if found and found[0] == "false_positive" else "active", scope_id, entity_type, key))
                self.store.db.execute(
                    "UPDATE findings SET how=? WHERE session_id=? AND entity_type=? AND norm_key=?",
                    ("fp_known" if found and found[0] == "false_positive" else "known" if found else "auto",
                     scope_id, entity_type, key))
                self.store.db.execute(
                    "DELETE FROM findings WHERE session_id=? AND entity_type=? AND norm_key=? AND NOT EXISTS ("
                    "SELECT 1 FROM entities e WHERE e.session_id=findings.session_id AND e.entity_type=findings.entity_type "
                    "AND e.norm_key=findings.norm_key)", (scope_id, entity_type, key))
            self._follow(entity_type, key, "", changed)
            self.store.commit()
            self.global_epoch += 1

    LEVELS = ("session", "user", "team", "global")
    DECISION_SORTS = ("text", "entity_type", "decision", "reach", "created_at")

    def _team_names(self, user: dict | None) -> dict[str, str]:
        """team scope -> name: a user's teams as the router named them, all known for the administration."""
        if user is None:
            return {scope: name for scope, name in self.store.names().items() if level(scope) == "team"}
        teams = user.get("teams")
        if teams is None:
            teams = self.store.teams(user["id"])
        return {team_scope(team["id"]): team.get("name") or "" for team in teams}

    def _decision_filter(self, user: dict | None, teams: dict[str, str], scope_id: str | None, q: str,
                         decision: str, entity_type: str) -> tuple[str, list, dict[str, tuple[str, list]]]:
        """WHERE clause (without the levels) and, per level, the clause that selects it. For a user
        the levels are what reaches her: her chats, herself, her teams, all. `q` finds for a user
        only what she may read: her own ones and what her teams and all released (not PII); the
        values her teams and all mask are hidden from her (`_HIDDEN`) and found by no search."""
        where, args = ["decision<>'blocked'"], []
        if scope_id:
            where.append("scope_id=?")
            args.append(scope_id)
        parts = self._decision_parts(user, teams)
        if q:
            match = "(instr(fold(raw_sample), ?) > 0 OR instr(norm_key, ?) > 0)"
            if user is None:
                where.append(match)
                args += [q.casefold(), q.casefold()]
            else:
                where.append(f"({match} AND ({parts['session'][0]} OR {parts['user'][0]} OR decision='false_positive'))")
                args += [q.casefold(), q.casefold()] + parts["session"][1] + parts["user"][1]
        if decision:
            where.append("decision=?")
            args.append(decision)
        if entity_type:
            where.append("entity_type=?")
            args.append(entity_type)
        return " AND ".join(where), args, parts

    @staticmethod
    def _decision_parts(user: dict | None, teams: dict[str, str]) -> dict[str, tuple[str, list]]:
        """Per level the clause that selects its decisions."""
        # scope ids of users and teams start with "user:" / "team:"; ";" follows ":" (a range the index serves).
        if user is None:
            parts = {"global": ("scope_id=?", [GLOBAL]),
                     "user": ("(scope_id>=? AND scope_id<?)", [USER, USER[:-1] + ";"]),
                     "team": ("(scope_id>=? AND scope_id<?)", [TEAM, TEAM[:-1] + ";"]),
                     "session": ("(scope_id<>? AND NOT (scope_id>=? AND scope_id<?) AND NOT (scope_id>=? AND scope_id<?))",
                                 [GLOBAL, USER, USER[:-1] + ";", TEAM, TEAM[:-1] + ";"])}
        else:
            parts = {"session": ("scope_id IN (SELECT session_id FROM session_owners WHERE user_id=?)", [user["id"]]),
                     "user": ("scope_id=?", [user_scope(user["id"])]),
                     "team": ("scope_id IN (%s)" % ",".join("?" * len(teams)), list(teams)) if teams else ("0", []),
                     "global": ("scope_id=?", [GLOBAL])}
        return parts

    def decisions(self, scope_id: str | None = None, user: dict | None = None, *, q: str = "", levels=(),
                  decision: str = "", entity_type: str = "", sort: str = "created_at", order: str = "",
                  limit: int | None = None, offset: int = 0):
        """The remembered decisions. The administration sees every one. A user sees what holds
        for her: those of her chats (level session) and those for her in every chat (level user,
        shown with scope GLOBAL, as the plugin names "all my chats") – `own`, she can reset them –
        and those of her teams and for all, which she cannot.

        Without `limit` the whole list as before paging (for a user her own ones only, as older
        plugins expect). With `limit` one page, filtered and
        sorted by the service: {"decisions", "total", "counts"}; `counts` per level ignore `levels`.
        `sort`: text | entity_type | decision | reach (session, user, team, all; teams by name) |
        created_at; `order` asc | desc (desc for created_at, asc otherwise)."""
        if sort not in self.DECISION_SORTS:
            raise ValueError("unknown sort: " + str(sort))
        order = (order or ("desc" if sort == "created_at" else "asc")).lower()
        if order not in ("asc", "desc"):
            raise ValueError("unknown order: " + str(order))
        levels = list(dict.fromkeys(one for one in levels if one)) or list(self.LEVELS)
        if user is not None and limit is None:
            # The whole list is what older plugins ask for: they would show the decisions of the
            # teams and for all (scope GLOBAL) as the user's own. They get her own ones only.
            levels = [one for one in levels if one in ("session", "user")] or ["0"]
        with self.lock:
            teams = self._team_names(user)
            where, args, parts = self._decision_filter(user, teams, scope_id, q, decision, entity_type)
            parts["0"] = ("0", [])
            chosen = " OR ".join(parts[one][0] for one in levels)
            chosen_args = [arg for one in levels for arg in parts[one][1]]
            rank = "CASE " + " ".join(f"WHEN {parts[one][0]} THEN {i}" for i, one in enumerate(self.LEVELS)) + " END"
            rank_args = [arg for one in self.LEVELS for arg in parts[one][1]]
            direction = order.upper()
            if sort == "reach":
                ordered = sorted(teams.items(), key=lambda item: item[1].casefold())
                # Teams by name; one whose name is not known (yet) after them.
                by_name = ("CASE scope_id " + " ".join("WHEN ? THEN ?" for _ in ordered) + f" ELSE {len(ordered)} END") if ordered else "NULL"
                order_sql = f"{rank} {direction}, {by_name} ASC, created_at DESC, rowid DESC"
                order_args = rank_args + [value for pair in ((scope, i) for i, (scope, _) in enumerate(ordered)) for value in pair]
            else:
                column = {"text": "raw_sample COLLATE NOCASE", "entity_type": "entity_type", "decision": "decision",
                          "created_at": "created_at"}[sort]
                order_args = []
                if sort == "text" and user is not None:
                    # Hidden values have no place among the others: their position would tell them.
                    hidden = f"(decision='confirmed' AND ({parts['team'][0]} OR {parts['global'][0]}))"
                    column = f"(CASE WHEN {hidden} THEN NULL ELSE raw_sample END) COLLATE NOCASE"
                    order_args = parts["team"][1] + parts["global"][1]
                order_sql = f"{column} {direction}, created_at DESC, rowid DESC"
            sql = (f"SELECT scope_id, entity_type, norm_key, raw_sample, decision, created_at, origin FROM decisions "
                   f"WHERE {where} AND ({chosen}) ORDER BY {order_sql}")
            page_args = args + chosen_args + order_args
            if limit is not None:
                sql += " LIMIT ? OFFSET ?"
                page_args += [int(limit), max(0, int(offset))]
            names = teams if user is not None else self.store.names()
            out = []
            for r in self.store.db.execute(sql, page_args):
                kind = level(r[0])
                own = user is None or kind in ("session", "user")
                entry = {"scope_id": GLOBAL if user is not None and kind == "user" else r[0], "level": kind,
                         "name": names.get(r[0], "") if kind == "team" else "",
                         "entity_type": r[1], "norm_key": r[2], "text": r[3], "decision": r[4], "created_at": r[5],
                         "origin": r[6], "own": own}
                if not own and r[4] == "confirmed":
                    # What her teams or all mask is PII: she learns that it holds, not the value.
                    entry.update(text=None, norm_key=None, hidden=True)
                out.append(entry)
            if limit is None:
                return out
            counts = dict.fromkeys(self.LEVELS, 0)
            for kind, count in self.store.db.execute(
                    f"SELECT {rank}, COUNT(*) FROM decisions WHERE {where} AND ({' OR '.join(parts[one][0] for one in self.LEVELS)}) "
                    f"GROUP BY 1", rank_args + args + [arg for one in self.LEVELS for arg in parts[one][1]]):
                if kind is not None:
                    counts[self.LEVELS[kind]] = count
            return {"decisions": out, "total": sum(counts[one] for one in levels), "counts": counts}

    def reset_matching(self, user: dict, *, q: str = "", levels=(), decision: str = "", entity_type: str = "") -> dict:
        """Resets a user's own decisions (her chats', her own) that match the filter of the list;
        those of her teams and for all stay, they are counted as `kept`."""
        levels = list(dict.fromkeys(one for one in levels if one)) or list(self.LEVELS)
        with self.lock:
            teams = self._team_names(user)
            where, args, parts = self._decision_filter(user, teams, None, q, decision, entity_type)
            rows = []
            kept = 0
            for one in levels:
                clause, extra = parts[one]
                found = self.store.db.execute(
                    f"SELECT scope_id, entity_type, norm_key, raw_sample FROM decisions WHERE {where} AND {clause}",
                    args + extra).fetchall()
                if one in ("session", "user"):
                    rows += found
                else:
                    kept += len(found)
            done = 0
            with self.store.batch():
                for scope, etype, key, text in dict.fromkeys(rows):
                    done += self._reset_one(scope, etype, key, text)
            self.global_epoch += 1
            self.store.event("decisions_reset", user=user["id"], reset=done, kept=kept,
                             levels=sorted(levels), filtered=bool(q or decision or entity_type))
            return {"reset": done, "kept": kept}

    def _reset_one(self, scope: str, etype: str, key: str, text: str) -> int:
        """One own decision of a user away (as "reset" in `_decide`, but only this scope's):
        what holds from further out applies again. Returns the rows deleted."""
        store = self.store
        deleted = store.db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                                   (scope, etype, key)).rowcount
        if not deleted:
            return 0
        changed = {scope}
        session = ""
        if level(scope) == "user":
            changed |= self._derive(etype, key)   # her vote is gone
        else:
            session = scope
            vault = self.vault(scope)
            entity = vault.find(text, etype) if text else None
            if entity is None:
                entity = vault.entities.get(vault.by_norm.get((etype, key)))
            if entity is not None:
                found = store.effective(store.scopes(scope), etype, key)
                vault.set_origin(entity, "confirmed" if found and found[0] == "confirmed" else "auto")
                vault.set_status(entity, "released" if found and found[0] == "false_positive" else "active")
                vault.note(entity.entity_type, entity.norm_key, "fp_known" if entity.status == "released"
                           else "known" if found else "auto", decided=True)
            else:
                vault.forget(etype, key)
        self._follow(etype, key, session, changed)
        return deleted

    def column_rules(self, user: dict | None = None, wide: bool = False) -> list[dict]:
        """Rules for whole columns: all of them for the administration; for a user her own (`own`),
        with `wide` also those of her teams and for all, which hold for her as well."""
        with self.lock:
            if user is None:
                reach = None
            else:
                reach = self.store.owned(user["id"]) | {user_scope(user["id"])}
                if wide:
                    reach |= {GLOBAL} | set(self._team_names(user))
            mine = None if user is None else self.store.owned(user["id"]) | {user_scope(user["id"])}
            names = self.store.names()
            if user is not None:
                names.update(self._team_names(user))
            # `source` (file, command, search of the call the column came from) can carry values of
            # someone else's chat: a user reads it on her own rules only.
            return [{"id": r[0], "level": level(r[1]), "scope_id": r[1], "name": names.get(r[1], ""), "entity_type": r[2],
                     "label": r[3], "source": r[4] if mine is None or r[1] in mine else None, "decision": r[5],
                     "origin": r[6], "created_at": r[7], "own": mine is None or r[1] in mine}
                    for r in self.store.db.execute(
                        "SELECT id, scope_id, entity_type, label, source, decision, origin, created_at FROM column_rules "
                        "ORDER BY created_at DESC, id DESC")
                    if reach is None or r[1] in reach]

    def drop_column_rule(self, rule_id: int, user: dict | None = None, widen: bool = False) -> bool:
        """Takes a rule away; with `widen` (administration only) it holds for all from now on.
        Values of the column that are in chats already stay as they are."""
        with self.lock:
            row = self.store.db.execute("SELECT scope_id, entity_type FROM column_rules WHERE id=?", (rule_id,)).fetchone()
            if row is None or (user is not None and row[0] not in self.store.owned(user["id"]) | {user_scope(user["id"])}):
                return False
            if widen:
                self.store.db.execute("DELETE FROM column_rules WHERE scope_id=? AND (entity_type, header, table_mark) = "
                                      "(SELECT entity_type, header, table_mark FROM column_rules WHERE id=?)", (GLOBAL, rule_id))
                self.store.db.execute("UPDATE column_rules SET scope_id=?, origin='admin' WHERE id=?", (GLOBAL, rule_id))
            else:
                self.store.db.execute("DELETE FROM column_rules WHERE id=?", (rule_id,))
            self.store.commit()
            self.global_epoch += 1
            self.store.event("column_rule_widened" if widen else "column_rule_deleted", level=level(row[0]),
                             entity_type=row[1], user=user["id"] if user else None)
            return True

    # ---- what a chat holds ------------------------------------------------------

    STRUCTURE_ELSEWHERE = 20_000   # characters from which a text's tables are analysed in a detection process

    RATING_ORDER = {"open": 0, "confirmed": 1, "once": 2, "false_positive": 3, "once_false_positive": 4}

    def findings(self, session_id: str, limit: int | None = None, offset: int = 0, columns: str = "",
                 entity_type: str = "", column: str = "") -> dict:
        """The values of this chat with their tokens, spellings and how they are rated.

        Without arguments: every value, as always. A chat that took in a large table holds
        thousands of values that one column rule decided; for those there is
          columns="group"  they are left out of `findings` and counted in `groups`, one entry
                           per table column and rating with a few examples (values from before
                           columns were noted: per type and rating, without `column`),
          columns="only"   only they are listed (with `column`: of that group's column, else
                           with `entity_type`: of that type),
          limit, offset    one page of the list, sorted: undecided first, then by type.
        `total` is the length of the list before the page was cut, `values` and `open` count
        the whole chat.

        In a chat »Automatisch schützen« (1.9.0) a value masked without a decision carries
        `auto: true` (a group of them too), and `auto` counts them: it is no question to answer.
        Its rating stays "open" and `open` counts it, as before, for clients that know nothing of it.
        """
        with self.lock:
            vault = self.vault(session_id)
            scopes = self.store.scopes(session_id)
            auto_chat = self.store.session_mode(session_id)[0]
            names = None
            out = []
            # A chat with a table holds thousands of values: their decisions are read at once,
            # the key of a value (a parsed phone number, a folded name) is remembered in normalize.
            if len(vault.entities) > 200:
                effective = self.store.effective_all(scopes)
            else:
                effective = lambda entity_type, key: self.store.effective(scopes, entity_type, key)
            # The column each value of a table came from, for the groups.
            members = {} if columns not in ("group", "only") else {
                (row[0], row[1]): row[2:] for row in self.store.db.execute(
                    "SELECT entity_type, norm_key, header, table_mark, label, source FROM column_members WHERE session_id=?",
                    (session_id,))}
            homes: dict[int, tuple] = {}
            # `order`: where the value first came up in the chat (the vault keeps them in that order),
            # so a list sorted otherwise can be put back in the chat's order.
            for order, entity in enumerate(vault.entities.values(), 1):
                if entity.key in vault.hidden:
                    continue   # a type switched off (1.9.0): neither masked nor listed
                scope = effective(entity.entity_type, nz.decision_key(entity.surfaces[0], entity.entity_type)) \
                    if entity.surfaces else None
                # Why it is treated this way: chat | user | team | all (the decision that holds), or
                # column (the rule for its column); `by` names the team, `origin` how the rule came.
                reason, by, origin = "", "", ""
                if scope is not None:
                    # A chat's own decision: "once" (masked) or "once_false_positive" (readable), this chat only.
                    rating = ("once_false_positive" if scope[1] == "session" else "false_positive") if scope[0] == "false_positive" \
                        else "confirmed" if scope[1] != "session" else "once"
                    reason = {"session": "chat", "global": "all"}.get(scope[1], scope[1])
                    origin = scope[3]
                    if scope[1] == "team":
                        names = names or self.store.names()
                        by = names.get(scope[2], "")
                elif entity.status == "released":
                    rating, reason = "false_positive", "column"
                elif entity.origin != "auto":
                    rating, reason = entity.origin, "column"
                else:
                    rating = "open"
                if reason == "column" and members:
                    home = members.get((entity.entity_type, entity.norm_key))
                    if home is None and entity.surfaces:
                        home = members.get((entity.entity_type, nz.decision_key(entity.surfaces[0], entity.entity_type)))
                    if home is not None:
                        homes[len(out)] = home
                out.append({"entity_type": entity.entity_type, "index": entity.idx, "order": order, "token": entity.token(),
                            "text": entity.surfaces[0] if entity.surfaces else "",
                            "surfaces": list(entity.surfaces), "masked": entity.status == "active",
                            "rating": rating, "reason": reason, "by": by, "origin": origin,
                            "how": vault.noted.get((entity.entity_type, entity.norm_key), "")})
                if auto_chat and rating == "open":
                    out[-1]["auto"] = True
            result = {"session_id": session_id, "values": len(out),
                      "open": sum(1 for f in out if f["rating"] == "open"),
                      "auto": sum(1 for f in out if f.get("auto"))}
            if columns in ("group", "only"):
                # A group's `key`: its column's (column_key), or the type for values without a column.
                keyed = []
                for position, f in enumerate(out):
                    if f["reason"] == "column":
                        home = homes.get(position)
                        keyed.append((f, home, column_key(f["entity_type"], home[0], home[1]) if home else f["entity_type"]))
                # Values of a column that was called a false positive before any of them got a
                # placeholder: no value of the vault, only a finding. They are listed with their
                # column, so that it can be rated anew; `values` does not count them (no placeholder).
                for etype, norm_key, header, mark, label, source, sample, how in self.store.db.execute(
                        "SELECT m.entity_type, m.norm_key, m.header, m.table_mark, m.label, m.source, f.sample, f.how "
                        "FROM column_members m JOIN findings f ON f.session_id=m.session_id AND f.entity_type=m.entity_type "
                        "AND f.norm_key=m.norm_key WHERE m.session_id=? AND f.how IN ('fp_user','fp_known') ORDER BY m.rowid", (session_id,)):
                    if (etype, norm_key) in vault.by_norm or effective(etype, norm_key) is not None or nz.type_off(etype):
                        continue   # a value of the vault, or one rated on its own, or of a type switched off
                    f = {"entity_type": etype, "index": 0, "order": len(out) + len(keyed) + 1, "token": "", "text": sample,
                         "surfaces": [sample] if sample else [], "masked": False, "rating": "false_positive",
                         "reason": "column", "by": "", "origin": "", "how": how}
                    keyed.append((f, (header, mark, label, source), column_key(etype, header, mark)))
                if columns == "group":
                    groups: dict[tuple[str, str], dict] = {}
                    for f, home, key in keyed:
                        group = groups.get((key, f["rating"]))
                        if group is None:
                            group = groups[(key, f["rating"])] = {
                                "key": key, "entity_type": f["entity_type"], "rating": f["rating"], "masked": f["masked"],
                                "count": 0, "examples": []}
                            if f.get("auto"):
                                group["auto"] = True
                            if home is not None:
                                group["column"] = {"label": home[2], "source": home[3]}
                        group["count"] += 1
                        if len(group["examples"]) < 3 and f["text"]:
                            group["examples"].append(f["text"])
                    result["groups"] = sorted(groups.values(), key=lambda g: (
                        g["column"]["label"] if "column" in g else g["entity_type"], self.RATING_ORDER.get(g["rating"], 9), g["key"]))
                    out = [f for f in out if f["reason"] != "column"]
                elif column:
                    out = [f for f, _, key in keyed if key == column]
                else:
                    out = [f for f, _, _ in keyed if not entity_type or f["entity_type"] == entity_type]
            if limit is not None or columns:
                out.sort(key=lambda f: (self.RATING_ORDER.get(f["rating"], 9), f["entity_type"], f["index"]))
            result["total"] = len(out)
            if limit is not None:
                start = max(0, int(offset))
                out = out[start:start + max(0, int(limit))]
                result["offset"], result["limit"] = start, max(0, int(limit))
            result["findings"] = out
            return result

    # ---- housekeeping -----------------------------------------------------------

    def _seen(self, session_id: str) -> bool:
        """Notes the day of this request for the chat (once a day) and says whether the chat's
        values were deleted since its last request; the mark goes with this request."""
        if not session_id:
            return False
        today = time.strftime("%Y-%m-%d")
        seen = getattr(self, "_seen_days", None)
        if seen is None:
            seen = self._seen_days = {}
        forgotten = False
        with self.lock:
            db = self.store.db
            # Read first: a DELETE that matches nothing still opens a write transaction in sqlite3,
            # and left open it locks the detections' own connection out (1.8.1, »database is locked«).
            forgotten = db.execute("SELECT 1 FROM session_forgotten WHERE session_id=?", (session_id,)).fetchone() is not None
            if forgotten or seen.get(session_id) != today:
                if forgotten:
                    db.execute("DELETE FROM session_forgotten WHERE session_id=?", (session_id,))
                db.execute("INSERT INTO session_seen (session_id, last_used) VALUES (?, datetime('now')) "
                           "ON CONFLICT(session_id) DO UPDATE SET last_used=excluded.last_used", (session_id,))
                self.store.commit()
                if len(seen) > 20000:
                    seen.clear()
                seen[session_id] = today
            if forgotten:
                self.store.event("rescan", session_id)
        return forgotten

    def delete_session(self, session_id: str) -> None:
        with self.lock:
            db = self.store.db
            for table in ("entities", "surfaces", "aliases", "findings", "session_counts", "column_members"):
                db.execute(f"DELETE FROM {table} WHERE session_id=?", (session_id,))
            if level(session_id) == "session":
                db.execute("DELETE FROM decisions WHERE scope_id=?", (session_id,))
                db.execute("DELETE FROM column_rules WHERE scope_id=?", (session_id,))
            db.execute("DELETE FROM session_owners WHERE session_id=?", (session_id,))
            # should the chat still be in use, its next request is searched in full (1.8.1)
            db.execute("INSERT OR REPLACE INTO session_forgotten (session_id) VALUES (?)", (session_id,))
            db.execute("DELETE FROM session_seen WHERE session_id=?", (session_id,))
            # its diary lines go at once (docs/plan-loeschen-dsgvo.md, stage 4), not with the purge
            db.execute("DELETE FROM events WHERE session_id=?", (session_id,))
            self.store.commit()
            getattr(self, "_seen_days", {}).pop(session_id, None)
            self.vaults.pop(session_id, None)
            self.unattended.discard(session_id)
            self.global_epoch += 1
            self.store.event("session_deleted", session_id)

    def purge(self, older_than_days: int) -> int:
        with self.lock:
            # A chat is as old as its last request (since 1.8.1; before, the last thing found in
            # it – a chat in use lost its values); one from before 1.8.1 without a request since
            # goes by its values and findings.
            rows = self.store.db.execute(
                "SELECT session_id FROM (SELECT session_id, created_at FROM entities UNION ALL "
                "SELECT session_id, created_at FROM findings UNION ALL SELECT session_id, last_used FROM session_seen) "
                "GROUP BY session_id HAVING MAX(created_at) < datetime('now', ?)",
                (f"-{int(older_than_days)} days",)).fetchall()
            for (session_id,) in rows:
                self.delete_session(session_id)
            self.known.purge(older_than_days)
            # a mark of a deleted chat that never came back (deleted in opencode as well)
            self.store.db.execute("DELETE FROM session_forgotten WHERE at < datetime('now', '-400 days')")
            self.store.db.execute("DELETE FROM session_seen WHERE last_used < datetime('now', ?)", (f"-{int(older_than_days)} days",))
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

    # ---- which types are found (1.10.0) ---------------------------------------------

    def type_settings(self) -> dict:
        """Every type with its state, the states it can take and whether it was set by the
        administration (else the starting value of the environment holds)."""
        stored = self.store.type_states()
        states = nz.states()
        return {"states": states, "types": [{"entity_type": entity_type, "state": state, "allowed": list(nz.allowed(entity_type)),
                                             "stored": entity_type in stored} for entity_type, state in states.items()]}

    def set_type_states(self, changes: dict[str, str], by: str = "", request_id: str = "") -> dict:
        """Sets the state of some types; holds for every request from now on, without a restart.
        Nothing stored is deleted: a type switched on again finds and masks its values as before.
        Raises ValueError for an unknown type or a state it cannot take."""
        for entity_type, state in changes.items():
            if entity_type not in nz.TYPES:
                raise ValueError("unbekannte Art: " + str(entity_type)[:64])
            if state not in nz.allowed(entity_type):
                raise ValueError("Zustand »%s« gibt es für %s nicht" % (str(state)[:20], entity_type))
        with self.lock:
            before = nz.states()
            changed = {entity_type: state for entity_type, state in changes.items() if before.get(entity_type) != state}
            if changed:
                self.store.set_type_states(changed, by)
                after = nz.apply(changed)
                # What was masked or read for a chat with the old settings is void (vaults are read
                # anew on their next use, the caches are keyed by the settings).
                self.global_epoch += 1
                for entity_type, state in changed.items():
                    self.store.event("type_state", request_id=request_id, entity_type=entity_type, before=before[entity_type],
                                     after=after[entity_type], by=by)
        return self.type_settings()

    def stats(self) -> dict:
        with self.lock:
            db = self.store.db
            return {
                "sessions_in_memory": len(self.vaults),
                "sessions": db.execute("SELECT COUNT(DISTINCT session_id) FROM entities").fetchone()[0],
                "entities": db.execute("SELECT COUNT(*) FROM entities").fetchone()[0],
                "entities_by_type": dict(db.execute("SELECT entity_type, COUNT(*) FROM entities GROUP BY entity_type").fetchall()),
                "decisions": dict(db.execute("SELECT decision, COUNT(*) FROM decisions WHERE scope_id=? AND decision<>'blocked' GROUP BY decision",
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
