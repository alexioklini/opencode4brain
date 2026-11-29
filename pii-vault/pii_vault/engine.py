"""What the service does with a request: detect, ask or decide, mask, turn back.

All state lives here and in SQLite; the opencode plugin keeps nothing.
"""
from __future__ import annotations

import json
import threading
import time
import uuid
from dataclasses import dataclass, field

from . import normalize as nz
from . import structured
from .vault import GLOBAL, ORIGIN_RANK, Cache, SessionVault, Store, digest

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


class Engine:
    def __init__(self, store: Store, detector, *, grace: float = 2.0, grace_unattended: float = 0.5,
                 review_timeout: float = 7200.0, max_full_chars: int = 400_000, clock=time.monotonic,
                 confidential_markers=nz.CONFIDENTIAL_MARKERS):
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
        self.vaults: dict[str, SessionVault] = {}
        self.reviews: dict[str, Review] = {}
        self.global_epoch = 1
        self.confidential = nz.confidential_pattern(confidential_markers or ())
        self.detections = Cache(4096)
        self.masked = Cache(8192)
        self.structures = Cache(1024)         # tables of a text and the types of their columns
        self._decision_maps: dict[tuple[str, str], tuple[int, dict]] = {}

    @property
    def lock(self):
        return self.store.lock

    def vault(self, session_id: str) -> SessionVault:
        if session_id not in self.vaults:
            self.vaults[session_id] = SessionVault(self.store, session_id)
        return self.vaults[session_id]

    # ---- detection --------------------------------------------------------------

    def _detect(self, text: str, mode: str) -> list[Finding]:
        if mode == "full" and len(text) > self.max_full_chars:
            mode = "fast"
        key = (mode, digest(text))
        cached = self.detections.get(key)
        if cached is None:
            cached = self.detector.analyze(text, mode)
            self.detections.put(key, cached)
        return cached

    def _mask(self, vault: SessionVault, text: str) -> str:
        key = (vault.session_id, self.global_epoch, vault.epoch, digest(text))
        cached = self.masked.get(key)
        if cached is not None:
            return cached
        result = vault.replace(text)
        # Masking can learn a new spelling, which moves the epoch: store under the state it is valid for.
        self.masked.put((vault.session_id, self.global_epoch, vault.epoch, digest(text)), result)
        return result

    # ---- tables ------------------------------------------------------------------

    def _structure(self, text: str, mode: str, strict: bool) -> structured.Plan | None:
        """The tables of a text and their personal columns; like detection it depends on the
        text alone and is kept for all chats. None: nothing but plain text."""
        if mode == "full" and len(text) > self.max_full_chars:
            mode = "fast"
        key = (mode, strict, digest(text))
        cached = self.structures.get(key)
        if cached is None:
            cached = structured.analyze(text, self.detector if mode in ("full", "fast") else None, mode, strict) or False
            self.structures.put(key, cached)
        return cached or None

    def _decisions(self, session_id: str, entity_type: str) -> dict[str, tuple[str, str]]:
        """Decisions of one type for this chat, read once per state of the decisions: a column
        asks for thousands of them."""
        cached = self._decision_maps.get((session_id, entity_type))
        if cached is None or cached[0] != self.global_epoch:
            if len(self._decision_maps) > 256:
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
        key = lambda: (vault.session_id, self.global_epoch, vault.epoch, digest(text), plan.mode, plan.strict)  # noqa: E731
        cached = self.masked.get(key())
        if cached is not None:
            return cached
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
        # Masking can learn a new spelling, which moves the epoch: store under the state it is valid for.
        self.masked.put(key(), result)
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
        with self.lock:
            waited = time.perf_counter()
            vault = self.vault(session_id)
            known_before = set(vault.entities)
            misses_before = (self.detections.misses, self.masked.misses)
            pending: dict[tuple, dict] = {}
            plans: list[structured.Plan | None] = []
            covered: set[tuple[str, int]] = set()   # values that are asked about as part of a column
            tables: list[dict] = []
            for item in items:
                text = item.get("text") or ""
                mode = item.get("mode") or "vault"
                strict = item.get("format") == "json"
                plan = self._structure(text, mode, strict) if text and (strict or mode in ("full", "fast")) else None
                plans.append(plan)
                if not text or mode not in ("full", "fast"):
                    continue
                parts = [(text, mode)]
                if plan is not None and plan.groups:
                    # Personal columns go in as a whole; around the tables the text is checked as ever,
                    # and what is left of the tables by the patterns only (no language model over cells).
                    self._columns(session_id, vault, plan, item.get("source") or "", interactive, pending, covered)
                    parts = [(plan.outside, mode), (plan.inside, "fast")]
                if plan is not None:
                    tables.extend(plan.tables)
                for part, how in parts:
                    if not part.strip():
                        continue
                    for found in self._detect(part, how):
                        surface = nz.collapse_space(found.text)
                        if found.entity_type == "PERSON":
                            surface = nz.strip_titles(surface) or surface
                        if nz.is_noise(surface, found.entity_type):
                            continue
                        decision = self.store.decision_scope(session_id, found.entity_type, surface)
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
                            key = (found.entity_type, nz.decision_key(surface, found.entity_type))
                            if key not in pending:
                                pending[key] = {"entity_type": found.entity_type, "text": surface,
                                                "score": round(float(found.score), 2), "context": found.context,
                                                "source": item.get("source") or "", "masked": known is not None}
                        else:
                            vault.register(surface, found.entity_type, "auto")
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
                lock_wait_ms=round((waited - started) * 1000, 1), detect_ms=round((detected - waited) * 1000, 1),
                mask_ms=round((done - detected) * 1000, 1),
                detected_texts=self.detections.misses - misses_before[0], masked_texts=self.masked.misses - misses_before[1],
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
                old.event.set()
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

    def wait_review(self, review_id: str, timeout: float = 25.0) -> str:
        """Blocks up to `timeout` seconds. 'waiting' means: call again."""
        with self.lock:
            review = self.reviews.get(review_id)
        if review is None:
            return "not_found"
        deadline = self.clock() + timeout
        while review.state == "open":
            now = self.clock()
            with self.lock:
                age = now - review.created
                if age > self.review_timeout:
                    review.state = "timeout"
                elif not review.attended and age > (
                        self.grace_unattended if review.session_id in self.unattended else self.grace):
                    review.state = "unattended"
                    self.unattended.add(review.session_id)
                if review.state != "open":
                    review.event.set()
                    self.store.event("review_closed", review.session_id, review=review.id, reason=review.state,
                                     attended=review.attended, open_ms=round(age * 1000),
                                     waited_short=review.state == "unattended" and age < self.grace)
                    break
            if now >= deadline:
                return "waiting"
            # Sleep until something can change: a decision (the event), the end of the grace period, the deadline.
            grace = self.grace_unattended if review.session_id in self.unattended else self.grace
            until_grace = grace - age if not review.attended else 0.5
            review.event.wait(max(0.01, min(0.5, deadline - now, until_grace + 0.005)))
        return review.state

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
            review.event.set()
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
                for other in [sid for sid in self.vaults if sid != session_id]:
                    del self.vaults[other]
        store.db.commit()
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
            for other in [sid for sid in self.vaults if sid != session_id]:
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
        db.commit()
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
            db.commit()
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
            self.store.db.execute("DELETE FROM events WHERE ts < datetime('now', ?)", (f"-{int(older_than_days)} days",))
            self.store.db.commit()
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
                "cache": {"detections": len(self.detections.entries), "masked": len(self.masked.entries),
                          "structures": len(self.structures.entries),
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
