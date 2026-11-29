"""The vault: per session, which values are personal and which token stands for each spelling.

One entity (a person, a phone number …) has a number; every spelling of it has its own
token: [[PERSON_1]] for the first spelling seen, [[PERSON_1v2]] for the next. A token
therefore turns back into exactly the text it replaced, which tool calls depend on
(paths, search patterns), while the model still sees that both mean the same person.
"""
from __future__ import annotations

import hashlib
import re
import sqlite3
import threading
from collections import OrderedDict
from dataclasses import dataclass, field

from rapidfuzz import fuzz

from . import normalize as nz

SOFT_HYPHEN = chr(0xAD)
# Between the words of a value: any white space, a soft hyphen, or an escaped break in JSON text.
GAP = r"(?:[\s" + SOFT_HYPHEN + r"]|\\[nrt])+"
GAP_RE = re.compile(GAP)
TOKEN_ALTERNATIVE = r"\[\[[A-Z][A-Z_]*_\d+(?:v\d+)?\]\]"
WORD_RE = re.compile(r"\w+")
ESCAPED_BREAK_RE = re.compile(r"\\[nrt]")
ORIGIN_RANK = {"auto": 0, "once": 1, "confirmed": 2}

SCHEMA = """
CREATE TABLE IF NOT EXISTS entities (
    session_id TEXT NOT NULL, entity_type TEXT NOT NULL, idx INTEGER NOT NULL,
    norm_key TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', origin TEXT NOT NULL DEFAULT 'auto',
    extra_key TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (session_id, entity_type, idx));
CREATE TABLE IF NOT EXISTS surfaces (
    session_id TEXT NOT NULL, entity_type TEXT NOT NULL, idx INTEGER NOT NULL,
    variant INTEGER NOT NULL, surface TEXT NOT NULL, scope TEXT,
    PRIMARY KEY (session_id, entity_type, idx, variant));
CREATE TABLE IF NOT EXISTS aliases (
    session_id TEXT NOT NULL, alias TEXT NOT NULL, ignore_case INTEGER NOT NULL,
    entity_type TEXT NOT NULL, idx INTEGER NOT NULL,
    PRIMARY KEY (session_id, alias));
CREATE TABLE IF NOT EXISTS decisions (
    scope_id TEXT NOT NULL, entity_type TEXT NOT NULL, norm_key TEXT NOT NULL,
    raw_sample TEXT NOT NULL, decision TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (scope_id, entity_type, norm_key));
CREATE INDEX IF NOT EXISTS entities_by_key ON entities (entity_type, norm_key);
CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now')),
    session_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, request_id TEXT NOT NULL DEFAULT '',
    duration_ms REAL, data TEXT NOT NULL DEFAULT '{}');
CREATE INDEX IF NOT EXISTS events_by_session ON events (session_id, id);
CREATE INDEX IF NOT EXISTS events_by_kind ON events (kind, id);
"""

GLOBAL = "GLOBAL"


def digest(text: str) -> str:
    return hashlib.blake2b(text.encode("utf-8"), digest_size=16).hexdigest()


def token_for(entity_type: str, idx: int, variant: int) -> str:
    return f"[[{entity_type}_{idx}]]" if variant == 1 else f"[[{entity_type}_{idx}v{variant}]]"


class Store:
    """SQLite behind one lock; every caller holds `lock` for a whole operation."""

    def __init__(self, path: str = ":memory:"):
        self.lock = threading.RLock()
        self.db = sqlite3.connect(path, check_same_thread=False)
        self.db.executescript(SCHEMA)
        self._migrate()
        self.db.commit()

    def _migrate(self) -> None:
        """Columns added after the first release; a database from before gets them here."""
        # surfaces.scope: NULL = a spelling that is looked for everywhere; 'cell' = a spelling that
        # only stands in a table cell (a first name, a postal code) and is never searched for.
        if "scope" not in {row[1] for row in self.db.execute("PRAGMA table_info(surfaces)")}:
            self.db.execute("ALTER TABLE surfaces ADD COLUMN scope TEXT")

    def event(self, kind: str, session_id: str = "", request_id: str = "", duration_ms: float | None = None, **data) -> None:
        """One line of the service's diary: what happened, for which chat, how long it took.
        Never the texts of a request; values appear only as placeholders and types."""
        import json
        with self.lock:
            self.db.execute("INSERT INTO events (session_id, kind, request_id, duration_ms, data) VALUES (?,?,?,?,?)",
                            (session_id or "", kind, request_id or "",
                             None if duration_ms is None else round(duration_ms, 1),
                             json.dumps(data, ensure_ascii=False, default=str)))
            self.db.commit()

    def events(self, session_id: str | None = None, kind: str | None = None, before: int | None = None,
               limit: int = 200) -> list[dict]:
        import json
        where, values = [], []
        for column, value in (("session_id=?", session_id), ("kind=?", kind), ("id<?", before)):
            if value not in (None, ""):
                where.append(column)
                values.append(value)
        sql = "SELECT id, ts, session_id, kind, request_id, duration_ms, data FROM events"
        with self.lock:
            rows = self.db.execute(sql + (" WHERE " + " AND ".join(where) if where else "") + " ORDER BY id DESC LIMIT ?",
                                   (*values, max(1, min(int(limit), 1000)))).fetchall()
        return [{"id": r[0], "ts": r[1], "session_id": r[2], "kind": r[3], "request_id": r[4], "duration_ms": r[5],
                 "data": json.loads(r[6] or "{}")} for r in rows]

    def decision(self, session_id: str, entity_type: str, raw: str) -> str | None:
        """'confirmed', 'false_positive' or None; a decision for this chat wins over the general one."""
        key = nz.decision_key(raw, entity_type)
        for scope in (session_id, GLOBAL):
            row = self.db.execute(
                "SELECT decision FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                (scope, entity_type, key)).fetchone()
            if row:
                return row[0]
        return None

    def decision_scope(self, session_id: str, entity_type: str, raw: str) -> tuple[str, str] | None:
        key = nz.decision_key(raw, entity_type)
        for scope in (session_id, GLOBAL):
            row = self.db.execute(
                "SELECT decision FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                (scope, entity_type, key)).fetchone()
            if row:
                return (row[0], "session" if scope != GLOBAL else "global")
        return None

    def set_decision(self, scope_id: str, entity_type: str, raw: str, decision: str) -> None:
        self.db.execute(
            "INSERT INTO decisions (scope_id, entity_type, norm_key, raw_sample, decision) VALUES (?,?,?,?,?) "
            "ON CONFLICT(scope_id, entity_type, norm_key) DO UPDATE SET decision=excluded.decision, "
            "raw_sample=excluded.raw_sample, created_at=CURRENT_TIMESTAMP",
            (scope_id, entity_type, nz.decision_key(raw, entity_type), nz.collapse_space(raw), decision))

    def set_decisions(self, scope_id: str, entity_type: str, rows: list[tuple[str, str]], decision: str) -> None:
        """Many decisions of one type at once; rows are (key from normalize.decision_key, sample text)."""
        self.db.executemany(
            "INSERT INTO decisions (scope_id, entity_type, norm_key, raw_sample, decision) VALUES (?,?,?,?,?) "
            "ON CONFLICT(scope_id, entity_type, norm_key) DO UPDATE SET decision=excluded.decision, "
            "raw_sample=excluded.raw_sample, created_at=CURRENT_TIMESTAMP",
            [(scope_id, entity_type, key, sample, decision) for key, sample in rows])

    def decision_map(self, session_id: str, entity_type: str) -> dict[str, tuple[str, str]]:
        """Every decision of one type that holds in this chat: key -> (decision, 'session' | 'global')."""
        found: dict[str, tuple[str, str]] = {}
        for scope in (GLOBAL, session_id):   # the chat's own decision is read last and wins
            for key, decision in self.db.execute(
                    "SELECT norm_key, decision FROM decisions WHERE scope_id=? AND entity_type=?", (scope, entity_type)):
                found[key] = (decision, "session" if scope != GLOBAL else "global")
        return found

    def delete_decision(self, scope_id: str, entity_type: str, raw: str) -> int:
        cur = self.db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                              (scope_id, entity_type, nz.decision_key(raw, entity_type)))
        return cur.rowcount


@dataclass
class Entity:
    entity_type: str
    idx: int
    norm_key: str
    status: str = "active"   # 'released': no longer masked, its tokens still turn back
    origin: str = "auto"     # 'confirmed' | 'once' | 'auto' (masked without a decision)
    extra_key: str | None = None
    surfaces: list[str] = field(default_factory=list)
    cells: set[int] = field(default_factory=set)   # variants that only stand in table cells, never searched for
    seq: int = 0                                   # order of arrival in the chat

    @property
    def key(self) -> tuple[str, int]:
        return (self.entity_type, self.idx)

    def token(self, variant: int = 1) -> str:
        return token_for(self.entity_type, self.idx, variant)


class SessionVault:
    def __init__(self, store: Store, session_id: str):
        self.store = store
        self.session_id = session_id
        self.epoch = 1
        self.entities: dict[tuple[str, int], Entity] = {}
        self.by_norm: dict[tuple[str, str], tuple[str, int]] = {}
        self.by_surface: dict[str, tuple[str, int]] = {}          # lower-cased surface -> entity
        self.aliases: dict[str, tuple[bool, tuple[str, int]]] = {}  # text -> (ignore case, entity)
        self.alias_lower: dict[str, tuple[str, int]] = {}
        self.persons: dict[tuple[str, int], dict[str, str]] = {}
        self.orgs: dict[tuple[str, int], str] = {}
        # Which spellings can occur in a text is answered by its words, not by trying every value:
        # first word of a spelling (lower case) -> (order, spelling, is an alias, entity, its other words).
        self.heads: dict[str, list[tuple]] = {}
        self.loose: list[tuple] = []                                      # spellings without a letter or digit
        self.keyed: list[Entity] = []                                    # values with a digit or code key
        self.next_idx: dict[str, int] = {}
        self._alias_seq = 0
        self._rows: dict[str, list] | None = None                         # what a bulk registration will write
        self._bulk_changed = False
        self._load()

    # ---- persistence ------------------------------------------------------------

    def _load(self) -> None:
        db = self.store.db
        for etype, idx, norm_key, status, origin, extra in db.execute(
                "SELECT entity_type, idx, norm_key, status, origin, extra_key FROM entities WHERE session_id=? "
                "ORDER BY entity_type, idx", (self.session_id,)):
            entity = Entity(etype, idx, norm_key, status, origin, extra)
            self._adopt(entity)
        for etype, idx, surface, scope in db.execute(
                "SELECT entity_type, idx, surface, scope FROM surfaces WHERE session_id=? ORDER BY entity_type, idx, variant",
                (self.session_id,)):
            entity = self.entities.get((etype, idx))
            if entity:
                entity.surfaces.append(surface)
                if scope == "cell":
                    entity.cells.add(len(entity.surfaces))
                    continue
                self.by_surface.setdefault(surface.lower(), entity.key)
                self._profile(entity, surface)
                self._index(surface, False, entity.key, (0, entity.seq, len(entity.surfaces)))
        for alias, ignore_case, etype, idx in db.execute(
                "SELECT alias, ignore_case, entity_type, idx FROM aliases WHERE session_id=?", (self.session_id,)):
            if (etype, idx) in self.entities:
                self._index_alias(alias, bool(ignore_case), (etype, idx))

    def _adopt(self, entity: Entity) -> None:
        entity.seq = len(self.entities)
        self.entities[entity.key] = entity
        self.by_norm[(entity.entity_type, entity.norm_key)] = entity.key
        self.next_idx[entity.entity_type] = max(self.next_idx.get(entity.entity_type, 1), entity.idx + 1)
        if entity.extra_key:
            self.keyed.append(entity)

    def _index(self, literal: str, is_alias: bool, key: tuple[str, int], order: tuple) -> None:
        # Every run of letters and digits of a spelling stands in a matching text as a word of its
        # own (the pattern ends at word boundaries, and only white space may come between its words).
        words = WORD_RE.findall(literal.lower())
        exact = WORD_RE.search(literal)
        entry = (order, literal, is_alias, key, tuple(dict.fromkeys(words[1:])), exact.group(0) if exact else "")
        if words:
            self.heads.setdefault(words[0], []).append(entry)
        else:
            self.loose.append(entry)

    def _index_alias(self, alias: str, ignore_case: bool, key: tuple[str, int]) -> None:
        self.aliases[alias] = (ignore_case, key)
        if ignore_case:
            self.alias_lower.setdefault(alias.lower(), key)
        self._alias_seq += 1
        self._index(alias, True, key, (1, self._alias_seq, 0))

    def _profile(self, entity: Entity, surface: str) -> None:
        if entity.entity_type == "PERSON":
            initial, first, last = nz.name_parts(surface)
            current = self.persons.get(entity.key)
            if not current or (first and not current["first"]) or len(last) > len(current["last"]):
                self.persons[entity.key] = {"initial": initial, "first": first, "last": last,
                                            "phonetic": nz.phonetic_code(last) if len(last) >= 4 else ""}
        elif entity.entity_type == "ORGANIZATION":
            core = nz.org_core(surface)
            if len(core) >= 4 and len(core) > len(self.orgs.get(entity.key, "")):
                self.orgs[entity.key] = core

    # ---- linking: is this a value we already know? ---------------------------------

    def _match_person(self, surface: str) -> tuple[str, int] | None:
        initial, first, last = nz.name_parts(surface)
        if len(last) < 4:
            return None
        phonetic = nz.phonetic_code(last)
        hits: list[tuple[str, int]] = []
        for key, profile in self.persons.items():
            if not profile["last"]:
                continue
            # Two people with different first names stay two people, however alike the surname.
            if initial and profile["initial"] and initial != profile["initial"]:
                continue
            if first and profile["first"] and len(first) > 1 and len(profile["first"]) > 1 \
                    and fuzz.ratio(first, profile["first"]) < 80:
                continue
            # Same sound alone is too coarse (Müller/Mahler): the levelled spellings must be close as well.
            alike = fuzz.ratio(nz.sound_spelling(last), nz.sound_spelling(profile["last"]))
            if (profile["phonetic"].split(":")[0] == phonetic.split(":")[0] and alike >= 80) \
                    or fuzz.ratio(last, profile["last"]) >= 85:
                hits.append(key)
        # A bare surname is linked only when exactly one person fits.
        if len(hits) == 1 or (hits and first):
            return hits[0]
        return None

    def _match_org(self, surface: str) -> tuple[str, int] | None:
        core = nz.org_core(surface)
        if len(core) < 4:
            return None
        best, best_score = None, 0.0
        for key, known in self.orgs.items():
            if known == core:
                return key
            score = fuzz.ratio(core, known)
            if score >= 90 and score > best_score:
                best, best_score = key, score
        return best

    def find(self, surface: str, entity_type: str) -> Entity | None:
        clean = nz.collapse_space(surface)
        key = self.by_norm.get((entity_type, nz.decision_key(clean, entity_type)))
        # The same text is the same value, whatever a detector called it this time.
        if key is None:
            key = self.by_surface.get(clean.lower())
        if key is None:
            hit = self.aliases.get(clean)
            key = hit[1] if hit else self.alias_lower.get(clean.lower())
        if key is None and entity_type == "PERSON":
            key = self._match_person(clean)
        if key is None and entity_type == "ORGANIZATION":
            key = self._match_org(clean)
        return self.entities.get(key) if key else None

    # ---- registering ------------------------------------------------------------

    def register(self, surface: str, entity_type: str, origin: str = "auto") -> Entity | None:
        clean = nz.collapse_space(surface)
        if entity_type == "PERSON":
            clean = nz.strip_titles(clean) or clean
        if nz.is_noise(clean, entity_type):
            return None
        db = self.store.db
        entity = self.find(clean, entity_type)
        changed = False
        if entity is None:
            idx = self.next_idx.get(entity_type, 1)
            extra = self._extra_key(clean, entity_type)
            entity = Entity(entity_type, idx, nz.decision_key(clean, entity_type), "active", origin, extra)
            self._adopt(entity)
            db.execute("INSERT INTO entities (session_id, entity_type, idx, norm_key, status, origin, extra_key) "
                       "VALUES (?,?,?,?,?,?,?)",
                       (self.session_id, entity_type, idx, entity.norm_key, "active", origin, extra))
            changed = True
        else:
            if ORIGIN_RANK.get(origin, 0) > ORIGIN_RANK.get(entity.origin, 0):
                self.set_origin(entity, origin)
                changed = True
        known = len(entity.surfaces)
        self._add_surface(entity, clean)
        changed = changed or len(entity.surfaces) != known
        for alias, ignore_case in nz.aliases(clean, entity.entity_type):
            if alias in self.aliases or alias.lower() in self.by_surface:
                continue
            self._index_alias(alias, ignore_case, entity.key)
            db.execute("INSERT OR IGNORE INTO aliases (session_id, alias, ignore_case, entity_type, idx) VALUES (?,?,?,?,?)",
                       (self.session_id, alias, int(ignore_case), entity.entity_type, entity.idx))
            changed = True
        if changed:
            db.commit()
            # Only a real change moves the epoch: it is what keeps cached maskings valid.
            self.epoch += 1
        return entity

    @staticmethod
    def _extra_key(clean: str, entity_type: str) -> str | None:
        """What a value is found by besides its spellings: the digits of a phone number, a code
        without separators, the key of an address."""
        if entity_type == "PHONE_NUMBER":
            national = nz.canonical_phone(clean)[1]
            return national if len(national) >= 6 else None
        if entity_type in nz.CODE_TYPES:
            compact = nz.compact_code(clean)
            return compact if len(compact) >= 5 else None
        if entity_type == "STREET_ADDRESS":
            return nz.street_key(clean)
        return None

    def _add_surface(self, entity: Entity, surface: str, cell: bool = False) -> int:
        """The variant number of this exact spelling, new when it has not been seen.
        `cell`: the spelling of a table cell that has a token but is not looked for in other texts."""
        if surface in entity.surfaces:
            return entity.surfaces.index(surface) + 1
        entity.surfaces.append(surface)
        variant = len(entity.surfaces)
        if cell:
            entity.cells.add(variant)
        else:
            self.by_surface.setdefault(surface.lower(), entity.key)
            self._profile(entity, surface)
            self._index(surface, False, entity.key, (0, entity.seq, variant))
        row = (self.session_id, entity.entity_type, entity.idx, variant, surface, "cell" if cell else None)
        if self._rows is not None:
            self._rows["surfaces"].append(row)
        else:
            self.store.db.execute(
                "INSERT OR REPLACE INTO surfaces (session_id, entity_type, idx, variant, surface, scope) VALUES (?,?,?,?,?,?)", row)
        return variant

    # ---- values of table columns: many at once ------------------------------------------

    def lookup(self, surface: str, entity_type: str, norm_key: str | None = None, spellings: bool = True) -> Entity | None:
        """A value this chat already knows, by key, spelling or alias. Unlike `find` nothing is
        compared by sound or likeness: two rows of a table with similar names are two records."""
        key = self.by_norm.get((entity_type, norm_key if norm_key is not None else nz.decision_key(surface, entity_type)))
        if key is None and spellings:
            key = self.by_surface.get(surface.lower())
            if key is None:
                hit = self.aliases.get(surface)
                key = hit[1] if hit else self.alias_lower.get(surface.lower())
        return self.entities.get(key) if key else None

    def add_record(self, surface: str, entity_type: str, origin: str = "auto", *, norm_key: str | None = None,
                   searchable: bool = True, bound: bool = False, texts: tuple[str, ...] = ()) -> Entity:
        """One value of a table column. Nothing is committed until `flush`.

        `texts` are the spellings that stand in the cells (a first name and a surname for one
        person). `searchable` False: the value is masked in its cells only (a postal code, "Max").
        `bound`: a single name is looked for as written and in capitals, never in lower case."""
        if self._rows is None:
            self._rows = {"entities": [], "surfaces": [], "aliases": []}
        rows = self._rows
        before = len(rows["entities"]) + len(rows["surfaces"]) + len(rows["aliases"])
        entity = self.lookup(surface, entity_type, norm_key, searchable)
        if entity is None:
            key = norm_key if norm_key is not None else nz.decision_key(surface, entity_type)
            entity = Entity(entity_type, self.next_idx.get(entity_type, 1), key, "active", origin,
                            self._extra_key(surface, entity_type) if searchable else None)
            self._adopt(entity)
            rows["entities"].append(entity)
        elif ORIGIN_RANK.get(origin, 0) > ORIGIN_RANK.get(entity.origin, 0):
            self.set_origin(entity, origin)
            self._bulk_changed = True

        def alias(text: str, ignore_case: bool) -> None:
            if text in self.aliases or text.lower() in self.by_surface:
                return
            self._index_alias(text, ignore_case, entity.key)
            rows["aliases"].append((self.session_id, text, int(ignore_case), entity.entity_type, entity.idx))

        if searchable and surface not in entity.surfaces:
            if bound:
                alias(surface, False)
            self._add_surface(entity, surface)
            if bound:
                spelled = surface.replace("ä", "ae").replace("ö", "oe").replace("ü", "ue").replace("Ä", "Ae") \
                    .replace("Ö", "Oe").replace("Ü", "Ue").replace("ß", "ss")
                for variant in (surface.upper(), spelled, spelled.upper()):
                    if len(variant) >= 3 and variant not in self.aliases:
                        self._index_alias(variant, False, entity.key)
                        rows["aliases"].append((self.session_id, variant, 0, entity.entity_type, entity.idx))
            else:
                for text, ignore_case in nz.aliases(surface, entity.entity_type):
                    alias(text, ignore_case)
        for text in texts:
            if text not in entity.surfaces:
                owner = self.aliases.get(text)
                self._add_surface(entity, text, cell=not (searchable and owner is not None and owner[1] == entity.key))
        if len(rows["entities"]) + len(rows["surfaces"]) + len(rows["aliases"]) != before:
            self._bulk_changed = True
        return entity

    def flush(self) -> bool:
        """Writes what `add_record` collected, in one transaction. True when the chat's values changed."""
        rows, self._rows = self._rows, None
        changed, self._bulk_changed = self._bulk_changed, False
        if rows is None:
            return False
        db = self.store.db
        db.executemany("INSERT INTO entities (session_id, entity_type, idx, norm_key, status, origin, extra_key) "
                       "VALUES (?,?,?,?,?,?,?)",
                       [(self.session_id, e.entity_type, e.idx, e.norm_key, e.status, e.origin, e.extra_key) for e in rows["entities"]])
        db.executemany("INSERT OR REPLACE INTO surfaces (session_id, entity_type, idx, variant, surface, scope) "
                       "VALUES (?,?,?,?,?,?)", rows["surfaces"])
        db.executemany("INSERT OR IGNORE INTO aliases (session_id, alias, ignore_case, entity_type, idx) VALUES (?,?,?,?,?)",
                       rows["aliases"])
        if changed:
            db.commit()
            self.epoch += 1
        return changed

    def cell_token(self, entity: Entity, text: str) -> str | None:
        """The token of one spelling of a value, None when the spelling is not known."""
        try:
            return entity.token(entity.surfaces.index(text) + 1)
        except ValueError:
            return None

    def set_status(self, entity: Entity, status: str) -> None:
        if entity.status == status:
            return
        entity.status = status
        self.store.db.execute("UPDATE entities SET status=? WHERE session_id=? AND entity_type=? AND idx=?",
                              (status, self.session_id, entity.entity_type, entity.idx))
        self.epoch += 1

    def set_origin(self, entity: Entity, origin: str) -> None:
        entity.origin = origin
        self.store.db.execute("UPDATE entities SET origin=? WHERE session_id=? AND entity_type=? AND idx=?",
                              (origin, self.session_id, entity.entity_type, entity.idx))

    # ---- masking ----------------------------------------------------------------

    @staticmethod
    def _flex(text: str, ignore_case: bool) -> str:
        words = text.split(" ")
        body = GAP.join(re.escape(word) for word in words if word)
        left = r"(?<!\w)" if re.match(r"\w", text) else ""
        right = r"(?!\w)" if re.search(r"\w$", text) else ""
        return left + ("(?i:" + body + ")" if ignore_case else body) + right

    def _candidates(self, text: str) -> list[tuple[str, tuple[str, int]]]:
        """Patterns of the known values that can occur in this text, longest first."""
        lowered = text.lower()
        bare = nz.TOKEN_RE.sub(" ", text) if "[[" in text else text
        digits = re.sub(r"\D", "", bare)
        compact = re.sub(r"[\s\-/.]", "", bare.lower())
        folded = nz.fold_german(text)
        found: list[tuple[tuple, str, tuple[str, int]]] = []
        # A spelling can only match where all its words stand as words of the text.
        words = set(WORD_RE.findall(lowered))
        written = set(WORD_RE.findall(text))
        if "\\" in text:
            # An escaped break in JSON text ("Markus\nWeber") stands between two words as well.
            words.update(WORD_RE.findall(ESCAPED_BREAK_RE.sub(" ", lowered)))
            written.update(WORD_RE.findall(ESCAPED_BREAK_RE.sub(" ", text)))

        def offer(entry: tuple) -> None:
            order, literal, is_alias, key, others, exact = entry
            entity = self.entities[key]
            if entity.status != "active":
                return
            for other in others:
                if other not in words:
                    return
            if is_alias:
                ignore_case = self.aliases[literal][0]
            else:
                # A spelling that came in through a case-bound alias (Müller, MÜLLER) stays case-bound:
                # otherwise "müller" would be masked as soon as "Müller" was seen once.
                bound = self.aliases.get(literal)
                ignore_case = not (bound is not None and not bound[0] and bound[1] == key)
            if not ignore_case and exact not in written:
                return
            found.append(((-len(literal),) + order, self._flex(literal, ignore_case), key))

        if len(words) <= len(self.heads):
            for word in words:
                for entry in self.heads.get(word, ()):
                    offer(entry)
        else:
            for word, entries in self.heads.items():
                if word in words:
                    for entry in entries:
                        offer(entry)
        for entry in self.loose:
            offer(entry)
        for entity in self.keyed:
            if entity.status != "active":
                continue
            order = (0, entity.seq, 1 << 30)
            if entity.entity_type == "PHONE_NUMBER":
                if entity.extra_key in digits:
                    found.append(((-len(entity.extra_key) - 40,) + order, nz.phone_regex(entity.extra_key), entity.key))
            elif entity.entity_type == "STREET_ADDRESS":
                # Offered when its numbers and the start of its name occur at all.
                numbers = re.findall(r"\d+", entity.extra_key)
                word = re.search(r"[a-z]{3,}", entity.extra_key)
                if all(number in digits for number in numbers) and (not word or word.group(0)[0] in folded):
                    found.append(((-len(entity.extra_key) - 30,) + order, nz.street_regex(entity.extra_key), entity.key))
            elif entity.extra_key.lower() in compact:
                found.append(((-len(entity.extra_key) - 20,) + order, "(?i:" + nz.code_regex(entity.extra_key) + ")", entity.key))
        # Longest first; among equals the value and spelling that came first.
        found.sort(key=lambda item: item[0])
        seen: set[str] = set()
        out: list[tuple[str, tuple[str, int]]] = []
        for _, pattern, key in found:
            if pattern not in seen:
                seen.add(pattern)
                out.append((pattern, key))
        return out

    def replace(self, text: str) -> str:
        """Every known value in `text` replaced by the token of its spelling."""
        if not text or not self.entities:
            return text
        candidates = self._candidates(text)
        if not candidates:
            return text
        keys = [None] + [key for _, key in candidates]
        pattern = re.compile("(" + TOKEN_ALTERNATIVE + ")|" + "|".join("(" + p + ")" for p, _ in candidates))
        changed = False

        def substitute(match: re.Match) -> str:
            nonlocal changed
            key = keys[match.lastindex - 1]
            if key is None:  # an existing token: leave it alone
                return match.group(0)
            entity = self.entities[key]
            if entity.entity_type == "STREET_ADDRESS" and entity.extra_key \
                    and not nz.street_abbreviations_fit(match.group(0), entity.extra_key):
                return match.group(0)
            surface = nz.collapse_space(GAP_RE.sub(" ", match.group(0)))
            before = len(entity.surfaces)
            variant = self._add_surface(entity, surface)
            changed = changed or len(entity.surfaces) != before
            return entity.token(variant)

        result = pattern.sub(substitute, text)
        if changed:
            self.store.db.commit()
            self.epoch += 1
        return result

    def restore(self, text: str) -> str:
        """Tokens back to the text they stand for; unknown tokens stay as they are."""
        if not text or "[[" not in text:
            return text

        def substitute(match: re.Match) -> str:
            entity = self.entities.get((match.group(1), int(match.group(2))))
            variant = int(match.group(3) or 1)
            if not entity or variant > len(entity.surfaces):
                return match.group(0)
            return entity.surfaces[variant - 1]

        return nz.TOKEN_RE.sub(substitute, text)

    def tokens(self) -> dict[str, str]:
        return {entity.token(variant): surface
                for entity in self.entities.values()
                for variant, surface in enumerate(entity.surfaces, start=1)}

    def tokens_in(self, text: str) -> set[tuple[str, int]]:
        return {key for key in ((m.group(1), int(m.group(2))) for m in nz.TOKEN_RE.finditer(text)) if key in self.entities}


class Cache:
    """Bounded LRU for results that cost time: detection per text, masking per session state."""

    def __init__(self, max_entries: int = 8192):
        self.max_entries = max_entries
        self.entries: OrderedDict[tuple, object] = OrderedDict()
        self.hits = 0
        self.misses = 0

    def get(self, key: tuple):
        value = self.entries.get(key)
        if value is None:
            self.misses += 1
            return None
        self.hits += 1
        self.entries.move_to_end(key)
        return value

    def put(self, key: tuple, value) -> None:
        self.entries[key] = value
        self.entries.move_to_end(key)
        while len(self.entries) > self.max_entries:
            self.entries.popitem(last=False)
