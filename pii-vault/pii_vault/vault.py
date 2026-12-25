"""The vault: per session, which values are personal and which token stands for each spelling.

One entity (a person, a phone number …) has a number; every spelling of it has its own
token: [[PERSON_1]] for the first spelling seen, [[PERSON_1v2]] for the next. A token
therefore turns back into exactly the text it replaced, which tool calls depend on
(paths, search patterns), while the model still sees that both mean the same person.
"""
from __future__ import annotations

import contextlib
import functools
import hashlib
import re
import sqlite3
import threading
import unicodedata
from collections import OrderedDict
from dataclasses import dataclass, field

from rapidfuzz import fuzz, process

from . import normalize as nz

SOFT_HYPHEN = chr(0xAD)
# Between the words of a value: any white space, a soft hyphen, or an escaped break in JSON text.
GAP = r"(?:[\s" + SOFT_HYPHEN + r"]|\\[nrt])+"
GAP_RE = re.compile(GAP)
TOKEN_ALTERNATIVE = r"\[\[[A-Z][A-Z_]*_\d+(?:v\d+)?\]\]"
WORD_RE = re.compile(r"\w+")
ESCAPED_BREAK_RE = re.compile(r"\\[nrt]")
ORIGIN_RANK = {"auto": 0, "once": 1, "confirmed": 2}
TOKEN_ALTERNATIVE_RE = re.compile(TOKEN_ALTERNATIVE)
# Where a known value can begin in a text (see SessionVault._spots).
# Outside these characters lower case can change the length of a text or match more loosely than
# str.lower() does (ſ and s, ı and i, µ and μ): such texts are searched the slow way.
NOT_PLAIN_RE = re.compile("[^\x00-\u024f]|[\u00b5\u0130\u0131\u017f]")
PHONE_START_RE = re.compile(r"(?<![\w+])[+(\d]")
CODE_START_RE = re.compile(r"(?<!\w)\S")
STREET_START_RE = re.compile(r"(?<![\w/\-])\S")
CODE_SEPARATORS = "-/."
# Before and after a value no letter, digit or combining mark: »Schubertov« does not match in
# »Schubertová«, also not where »á« is written as »a« + U+0301 (since 1.11.1).
WORD_BEFORE = r"(?<![\w" + nz.MARKS + r"])"
WORD_AFTER = r"(?![\w" + nz.MARKS + r"])"


@functools.lru_cache(maxsize=4096)
def _letters(word: str) -> str:
    """A word as a pattern that matches it composed and decomposed (»á« and »a« + U+0301)."""
    word = nz.nfc(word)
    out = []
    for ch in word:
        apart = unicodedata.normalize("NFD", ch)
        out.append(re.escape(ch) if apart == ch else "(?:" + re.escape(ch) + "|" + re.escape(apart) + ")")
    return "".join(out)


@functools.lru_cache(maxsize=20000)
def _compiled(pattern: str) -> re.Pattern:
    return re.compile(pattern)


@functools.lru_cache(maxsize=64)
def _phone_run(digits: int) -> re.Pattern:
    """What a phone number can be written with, up to `digits` digits."""
    return re.compile(r"(?:[+()\s\-/.]*\d){1,%d}" % digits)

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
CREATE INDEX IF NOT EXISTS decisions_by_key ON decisions (entity_type, norm_key);
-- The list of remembered decisions is paged, newest first: per scope and over all.
CREATE INDEX IF NOT EXISTS decisions_by_scope ON decisions (scope_id, created_at);
CREATE INDEX IF NOT EXISTS decisions_by_time ON decisions (created_at);
CREATE INDEX IF NOT EXISTS entities_by_key ON entities (entity_type, norm_key);
CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now')),
    session_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, request_id TEXT NOT NULL DEFAULT '',
    duration_ms REAL, data TEXT NOT NULL DEFAULT '{}');
CREATE INDEX IF NOT EXISTS events_by_session ON events (session_id, id);
CREATE INDEX IF NOT EXISTS events_by_kind ON events (kind, id);
CREATE TABLE IF NOT EXISTS session_owners (
    session_id TEXT PRIMARY KEY, user_id INTEGER NOT NULL, user_name TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
CREATE INDEX IF NOT EXISTS session_owners_by_user ON session_owners (user_id);
CREATE TABLE IF NOT EXISTS people (
    user_id INTEGER PRIMARY KEY, name TEXT NOT NULL DEFAULT '', display_name TEXT NOT NULL DEFAULT '',
    teams TEXT NOT NULL DEFAULT '[]', seen_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS column_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT, scope_id TEXT NOT NULL, entity_type TEXT NOT NULL,
    header TEXT NOT NULL, table_mark TEXT NOT NULL, label TEXT NOT NULL, source TEXT NOT NULL DEFAULT '',
    decision TEXT NOT NULL, origin TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (scope_id, entity_type, header, table_mark));
CREATE TABLE IF NOT EXISTS findings (
    session_id TEXT NOT NULL, entity_type TEXT NOT NULL, norm_key TEXT NOT NULL,
    how TEXT NOT NULL, sample TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (session_id, entity_type, norm_key));
CREATE TABLE IF NOT EXISTS session_counts (session_id TEXT PRIMARY KEY, placements INTEGER NOT NULL DEFAULT 0);
-- The last day a chat sent a request (since 1.8.1): the purge goes by it, so a chat in use keeps
-- its values however long ago the last new one was found.
CREATE TABLE IF NOT EXISTS session_seen (session_id TEXT PRIMARY KEY, last_used TEXT NOT NULL);
-- Chats whose values were deleted (purge, delete-session; since 1.8.1). Their next request is
-- searched in full, every text of it: the model's replies, a summary and command output are
-- otherwise checked for known values only, and after the deletion nothing is known.
CREATE TABLE IF NOT EXISTS session_forgotten (session_id TEXT PRIMARY KEY,
    at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
-- The PII mode of a chat: auto = »Automatisch schützen« (a Fehlalarm of a team or of all does not
-- unmask a value there, only the owner's own decisions count); chosen = the user set it for this
-- chat (else the default the plugin sends holds).
CREATE TABLE IF NOT EXISTS session_modes (session_id TEXT PRIMARY KEY, auto INTEGER NOT NULL DEFAULT 0,
    chosen INTEGER NOT NULL DEFAULT 0);
-- Which table column a value of a chat came from (the first one it stood in): the chat's list
-- shows such values per column, and a column can be rated anew as a whole.
CREATE TABLE IF NOT EXISTS column_members (
    session_id TEXT NOT NULL, entity_type TEXT NOT NULL, norm_key TEXT NOT NULL,
    header TEXT NOT NULL, table_mark TEXT NOT NULL, label TEXT NOT NULL, source TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (session_id, entity_type, norm_key));
-- Which types are found and masked (1.10.0, set in the web GUI): on | columns | off. A type
-- without a row has the starting value of the environment (normalize.py).
CREATE TABLE IF NOT EXISTS type_states (entity_type TEXT PRIMARY KEY, state TEXT NOT NULL,
    changed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, changed_by TEXT NOT NULL DEFAULT '');
"""

# Everything a chat's texts were found to hold is noted once (table `findings`), with how it was
# settled, whether it got a placeholder or not:
#   open      asked about, no decision yet
#   auto      masked without anybody deciding
#   known     masked by a decision or column rule from before (another chat, the administration)
#   user      masked because somebody decided so in this chat
#   fp_known  left as it is by a decision or column rule from before
#   fp_user   called a false positive in this chat
# A finding that belongs to a value of the chat is noted under that value's key.
HOWS = ("open", "auto", "known", "user", "fp_known", "fp_user")
DECIDED_HERE = ("user", "fp_user")

GLOBAL = "GLOBAL"
# Whom a decision holds for is its `scope_id`: a chat's id, "user:<id>", "team:<id>" or GLOBAL (all).
# The narrowest wins: chat, then user, then team, then all.
USER, TEAM = "user:", "team:"


def user_scope(user_id: int) -> str:
    return USER + str(int(user_id))


def team_scope(team_id: int) -> str:
    return TEAM + str(int(team_id))


def level(scope_id: str) -> str:
    """'global' | 'team' | 'user' | 'session'"""
    if scope_id == GLOBAL:
        return "global"
    return "user" if scope_id.startswith(USER) else "team" if scope_id.startswith(TEAM) else "session"


def digest(text: str) -> str:
    return hashlib.blake2b(text.encode("utf-8"), digest_size=16).hexdigest()


NAME_PARTICLES = {"von", "van", "de", "der", "den", "zu", "zur", "vom", "und", "am", "an", "im", "in", "of", "the", "and", "&"}


def _usual_spelling(text: str) -> bool:
    """Written the way a name is: every word begins with a capital and goes on in lower case.
    Small words in between (von, und) and short words in capitals (SE, AG, IT) may be there."""
    words = [word for word in re.split(r"[\s\-/]+", text.strip()) if word]
    if not words:
        return False
    for position, word in enumerate(words):
        letters = re.sub(r"[^A-Za-zÄÖÜäöüß]", "", word)
        if not letters:
            continue
        if position and word.lower() in NAME_PARTICLES:
            continue
        if letters.isupper() and len(letters) <= 4 and len(words) > 1:
            continue
        if not (letters[0].isupper() and letters[1:] == letters[1:].lower()):
            return False
    return True


def token_for(entity_type: str, idx: int, variant: int) -> str:
    return f"[[{entity_type}_{idx}]]" if variant == 1 else f"[[{entity_type}_{idx}v{variant}]]"


# Raised whenever detection finds something else in the same text (detect.py): what was
# remembered under the old rules is then thrown away.
DETECTION_RULES = 21

class Detections:
    """What pieces of text hold, kept across restarts: a file that was searched once, by any chat
    or in advance, costs only masking from then on. A connection and a lock of its own, so that
    looking a piece up does not wait for the store.

    Kept are the findings (type, value, a little context): real values, protected like the rest
    of the database. How long: the pieces of a file that a wiki or a project corpus holds stay
    while the file is held there (`set_ref` under the file's reference, `release` when it is
    gone); every other piece is dropped by `purge` when nobody asked for it in `days` days."""

    def __init__(self, path: str = ":memory:", memory: int = 500_000, memory_bytes: int | None = None):
        self.lock = threading.Lock()
        self.recent = Cache(memory, memory_bytes, findings_weight)
        self.db = sqlite3.connect(path, check_same_thread=False, timeout=60)
        if path != ":memory:":
            self.db.execute("PRAGMA journal_mode=WAL")
            self.db.execute("PRAGMA synchronous=NORMAL")
        self.db.execute("CREATE TABLE IF NOT EXISTS detections (mode TEXT NOT NULL, digest TEXT NOT NULL, findings TEXT NOT NULL, "
                        "used_day INTEGER NOT NULL, PRIMARY KEY (mode, digest)) WITHOUT ROWID")
        self.db.execute("CREATE TABLE IF NOT EXISTS detection_refs (ref TEXT NOT NULL, digest TEXT NOT NULL, "
                        "PRIMARY KEY (ref, digest)) WITHOUT ROWID")
        self.db.execute("CREATE INDEX IF NOT EXISTS detection_refs_by_digest ON detection_refs (digest)")
        # What is remembered was found by the rules of its day. When the rules change, a text is
        # read again: otherwise a name the old rules missed stays missed for as long as it is kept.
        self.db.execute("CREATE TABLE IF NOT EXISTS detection_rules (version INTEGER NOT NULL)")
        if self.db.execute("SELECT version FROM detection_rules").fetchone() != (DETECTION_RULES,):
            self.db.execute("DELETE FROM detections")
            self.db.execute("DELETE FROM detection_rules")
            self.db.execute("INSERT INTO detection_rules (version) VALUES (?)", (DETECTION_RULES,))
        self.db.commit()

    def set_ref(self, ref: str, digests: list[str]) -> None:
        """The pieces of the file `ref` as it is now; what it held before and holds no longer is let go."""
        with self.lock:
            self.db.execute("DELETE FROM detection_refs WHERE ref=?", (ref,))
            self.db.executemany("INSERT OR IGNORE INTO detection_refs (ref, digest) VALUES (?,?)", [(ref, digest) for digest in digests])
            self.db.commit()

    def release(self, refs: list[str] = (), prefix: str = "") -> int:
        """Files that are no longer held: by reference, or all whose reference begins with `prefix`
        (a whole project). Their pieces then live as long as any other piece."""
        with self.lock:
            gone = 0
            for ref in refs:
                gone += self.db.execute("DELETE FROM detection_refs WHERE ref=?", (ref,)).rowcount
            if prefix:
                like = prefix.replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_") + "%"
                gone += self.db.execute("DELETE FROM detection_refs WHERE ref LIKE ? ESCAPE '\\'", (like,)).rowcount
            self.db.commit()
            return gone

    def refs(self, prefix: str = "") -> list[str]:
        with self.lock:
            rows = self.db.execute("SELECT DISTINCT ref FROM detection_refs ORDER BY ref").fetchall()
        return [ref for (ref,) in rows if ref.startswith(prefix)]

    @staticmethod
    def today() -> int:
        import time
        return int(time.time() // 86400)

    def get_many(self, mode: str, digests: list[str]) -> dict[str, list]:
        import json
        from .engine import Finding
        out: dict[str, list] = {}
        with self.lock:
            missing = []
            for digest in dict.fromkeys(digests):
                hit = self.recent.get((mode, digest))
                if hit is None:
                    missing.append(digest)
                else:
                    out[digest] = hit
            today, stale = self.today(), []
            for offset in range(0, len(missing), 400):
                part = missing[offset:offset + 400]
                for digest, findings, used in self.db.execute(
                        "SELECT digest, findings, used_day FROM detections WHERE mode=? AND digest IN (%s)" % ",".join("?" * len(part)),
                        (mode, *part)):
                    out[digest] = [Finding(*entry) for entry in json.loads(findings)]
                    self.recent.put((mode, digest), out[digest])
                    if used != today:
                        stale.append((today, mode, digest))
            if stale:
                self.db.executemany("UPDATE detections SET used_day=? WHERE mode=? AND digest=?", stale)
                self.db.commit()
        return out

    def put_many(self, mode: str, entries: list[tuple[str, list]]) -> None:
        import json
        today = self.today()
        with self.lock:
            for digest, findings in entries:
                self.recent.put((mode, digest), findings)
            self.db.executemany("INSERT OR REPLACE INTO detections (mode, digest, findings, used_day) VALUES (?,?,?,?)", [
                (mode, digest, json.dumps([[f.entity_type, f.text, f.score, f.context] for f in findings], ensure_ascii=False), today)
                for digest, findings in entries])
            self.db.commit()

    def purge(self, days: int) -> int:
        with self.lock:
            gone = self.db.execute("DELETE FROM detections WHERE used_day < ? AND digest NOT IN (SELECT digest FROM detection_refs)",
                                   (self.today() - int(days),)).rowcount
            self.db.commit()
            self.recent.clear()
            return gone

    def count(self) -> int:
        with self.lock:
            return self.db.execute("SELECT COUNT(*) FROM detections").fetchone()[0]


class Store:
    """SQLite behind one lock; every caller holds `lock` for a whole operation."""

    def __init__(self, path: str = ":memory:"):
        self.path = path
        self.lock = threading.RLock()
        self.db = sqlite3.connect(path, check_same_thread=False, timeout=60)
        if path != ":memory:":
            # A commit no longer waits for the disk each time; after a power cut the last
            # moments can be missing, the database stays whole.
            self.db.execute("PRAGMA journal_mode=WAL")
            self.db.execute("PRAGMA synchronous=NORMAL")
        # fold(): case-insensitive search beyond ASCII (SQLite's lower() and LIKE know ASCII only).
        self.db.create_function("fold", 1, lambda text: text.casefold() if isinstance(text, str) else "", deterministic=True)
        self.db.executescript(SCHEMA)
        self._migrate()
        self.db.commit()
        self._batch = 0

    def commit(self) -> None:
        """Writes what was changed, unless a request is collecting its changes (`batch`)."""
        if self._batch == 0:
            self.db.commit()

    @contextlib.contextmanager
    def batch(self):
        """One commit for everything a request changes: a tool result can bring hundreds of values."""
        self._batch += 1
        try:
            yield
        finally:
            self._batch -= 1
            self.commit()

    def _migrate(self) -> None:
        """Columns added after the first release; a database from before gets them here."""
        # surfaces.scope: NULL = a spelling that is looked for everywhere; 'cell' = a spelling that
        # only stands in a table cell (a first name, a postal code) and is never searched for.
        if "scope" not in {row[1] for row in self.db.execute("PRAGMA table_info(surfaces)")}:
            self.db.execute("ALTER TABLE surfaces ADD COLUMN scope TEXT")
        # decisions.origin: '' = said by the one it holds for | 'bestand' = general decisions from
        # before there were users | 'rule' = derived from votes | 'admin' = set in the administration.
        if "origin" not in {row[1] for row in self.db.execute("PRAGMA table_info(decisions)")}:
            self.db.execute("ALTER TABLE decisions ADD COLUMN origin TEXT NOT NULL DEFAULT ''")
            self.db.execute("UPDATE decisions SET origin='bestand' WHERE scope_id=?", (GLOBAL,))
        # findings: values kept before findings were noted are findings as well. Who decided is
        # not known for them: a rated value counts as decided before.
        self.db.execute(
            "INSERT OR IGNORE INTO findings (session_id, entity_type, norm_key, how, created_at) "
            "SELECT session_id, entity_type, norm_key, CASE WHEN status='released' THEN 'fp_known' "
            "WHEN origin='auto' THEN 'auto' ELSE 'known' END, created_at FROM entities")

    def event(self, kind: str, session_id: str = "", request_id: str = "", duration_ms: float | None = None, **data) -> None:
        """One line of the service's diary: what happened, for which chat, how long it took.
        Never the texts of a request; values appear only as placeholders and types."""
        import json
        with self.lock:
            self.db.execute("INSERT INTO events (session_id, kind, request_id, duration_ms, data) VALUES (?,?,?,?,?)",
                            (session_id or "", kind, request_id or "",
                             None if duration_ms is None else round(duration_ms, 1),
                             json.dumps(data, ensure_ascii=False, default=str)))
            self.commit()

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

    # ---- which types are found (1.10.0) ----

    def type_states(self) -> dict[str, str]:
        """The states the administration stored, by type (types without one: not listed)."""
        with self.lock:
            return dict(self.db.execute("SELECT entity_type, state FROM type_states").fetchall())

    def set_type_states(self, changes: dict[str, str], by: str = "") -> None:
        """Stores states, written at once: never left open for the next request (1.8.1)."""
        with self.lock:
            try:
                self.db.executemany(
                    "INSERT INTO type_states (entity_type, state, changed_by) VALUES (?,?,?) ON CONFLICT(entity_type) DO UPDATE "
                    "SET state=excluded.state, changed_by=excluded.changed_by, changed_at=CURRENT_TIMESTAMP",
                    [(entity_type, state, by) for entity_type, state in changes.items()])
                self.db.commit()
            except BaseException:
                self.db.rollback()
                raise

    # ---- whose chat it is (the users live in the router; here only their id and name) ----

    def session_mode(self, session_id: str) -> tuple[bool, bool]:
        """(auto, chosen) of a chat; (False, False) for one never seen."""
        row = self.db.execute("SELECT auto, chosen FROM session_modes WHERE session_id=?", (session_id,)).fetchone()
        return (bool(row[0]), bool(row[1])) if row else (False, False)

    def auto_mode(self, session_id: str) -> bool:
        return self.session_mode(session_id)[0]

    def set_auto_mode(self, session_id: str, auto: bool, chosen: bool | None = None) -> bool:
        """Notes the chat's mode (and whether the user chose it); true when the mode changed."""
        was, had = self.session_mode(session_id)
        pick = had if chosen is None else chosen
        if was == bool(auto) and had == pick:
            return False
        self.db.execute("INSERT INTO session_modes (session_id, auto, chosen) VALUES (?,?,?) "
                        "ON CONFLICT(session_id) DO UPDATE SET auto=excluded.auto, chosen=excluded.chosen",
                        (session_id, int(bool(auto)), int(bool(pick))))
        return was != bool(auto)

    def owner(self, session_id: str) -> int | None:
        with self.lock:
            row = self.db.execute("SELECT user_id FROM session_owners WHERE session_id=?", (session_id,)).fetchone()
            return row[0] if row else None

    def claim(self, session_id: str, user_id: int, user_name: str) -> int:
        """The chat belongs to the first user who works in it; returns the owner's id."""
        with self.lock:
            self.db.execute("INSERT OR IGNORE INTO session_owners (session_id, user_id, user_name) VALUES (?,?,?)",
                            (session_id, user_id, user_name))
            self.commit()
            return self.owner(session_id)

    def owned(self, user_id: int) -> set[str]:
        with self.lock:
            return {row[0] for row in self.db.execute("SELECT session_id FROM session_owners WHERE user_id=?", (user_id,))}

    def owners(self) -> dict[str, dict]:
        with self.lock:
            return {row[0]: {"id": row[1], "name": row[2]}
                    for row in self.db.execute("SELECT session_id, user_id, user_name FROM session_owners")}

    def holds(self, session_id: str) -> bool:
        """Whether anything is stored for this chat."""
        with self.lock:
            return any(self.db.execute(sql, (session_id,)).fetchone() for sql in (
                "SELECT 1 FROM entities WHERE session_id=? LIMIT 1", "SELECT 1 FROM decisions WHERE scope_id=? LIMIT 1"))

    # ---- people as the router named them, and whom a decision holds for ----

    def see(self, user: dict) -> set[int]:
        """Remembers a caller's name and teams; returns the teams joined or left since last time."""
        import json
        teams = json.dumps(sorted(({"id": team["id"], "name": team["name"]} for team in user.get("teams") or []),
                                  key=lambda team: team["id"]), ensure_ascii=False)
        with self.lock:
            row = self.db.execute("SELECT teams FROM people WHERE user_id=?", (user["id"],)).fetchone()
            self.db.execute(
                "INSERT INTO people (user_id, name, display_name, teams) VALUES (?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET "
                "name=excluded.name, display_name=excluded.display_name, teams=excluded.teams, seen_at=CURRENT_TIMESTAMP",
                (user["id"], user.get("name") or "", user.get("display_name") or "", teams))
            self.commit()
            before = {team["id"] for team in json.loads(row[0])} if row else set()
            return before ^ {team["id"] for team in user.get("teams") or []}

    def teams(self, user_id: int) -> list[dict]:
        import json
        row = self.db.execute("SELECT teams FROM people WHERE user_id=?", (user_id,)).fetchone()
        return json.loads(row[0]) if row else []

    def names(self) -> dict[str, str]:
        """scope id -> name, for people and teams seen so far."""
        import json
        out: dict[str, str] = {}
        for user_id, name, display, teams in self.db.execute("SELECT user_id, name, display_name, teams FROM people"):
            out[user_scope(user_id)] = display or name or str(user_id)
            for team in json.loads(teams):
                out[team_scope(team["id"])] = team["name"]
        return out

    def scopes(self, session_id: str = GLOBAL, user_id: int | None = None) -> list[str]:
        """Whose decisions hold in a chat, the widest first: all, the owner's teams, the owner, the chat."""
        if user_id is None and session_id != GLOBAL:
            user_id = self.owner(session_id)
        out = [GLOBAL]
        if user_id is not None:
            out += [team_scope(team["id"]) for team in self.teams(user_id)] + [user_scope(user_id)]
        if session_id != GLOBAL:
            out.append(session_id)
        return out

    def effective(self, scopes: list[str], entity_type: str, key: str) -> tuple[str, str, str, str] | None:
        """The decision that holds: (decision, level, scope id, origin); the narrowest scope wins."""
        for scope in reversed(scopes):
            row = self.db.execute(
                "SELECT decision, origin FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=? AND decision<>'blocked'",
                (scope, entity_type, key)).fetchone()
            if row:
                return (row[0], level(scope), scope, row[1])
        return None

    def effective_all(self, scopes: list[str]):
        """`effective` for many values at once: every decision of these scopes is read in one
        query, and the returned function answers from memory. For lists of a whole chat."""
        marks = ",".join("?" * len(scopes))
        held: dict[tuple[str, str], dict[str, tuple[str, str]]] = {}
        for scope, entity_type, key, decision, origin in self.db.execute(
                f"SELECT scope_id, entity_type, norm_key, decision, origin FROM decisions "
                f"WHERE scope_id IN ({marks}) AND decision<>'blocked'", scopes):
            held.setdefault((entity_type, key), {})[scope] = (decision, origin)

        def lookup(entity_type: str, key: str) -> tuple[str, str, str, str] | None:
            found = held.get((entity_type, key))
            if found:
                for scope in reversed(scopes):
                    if scope in found:
                        return (found[scope][0], level(scope), scope, found[scope][1])
            return None

        return lookup

    def set_decision(self, scope_id: str, entity_type: str, raw: str, decision: str, origin: str = "") -> None:
        self.set_decisions(scope_id, entity_type, [(nz.decision_key(raw, entity_type), nz.collapse_space(raw))], decision, origin)

    def set_decisions(self, scope_id: str, entity_type: str, rows: list[tuple[str, str]], decision: str, origin: str = "") -> None:
        """Many decisions of one type at once; rows are (key from normalize.decision_key, sample text)."""
        self.db.executemany(
            "INSERT INTO decisions (scope_id, entity_type, norm_key, raw_sample, decision, origin) VALUES (?,?,?,?,?,?) "
            "ON CONFLICT(scope_id, entity_type, norm_key) DO UPDATE SET decision=excluded.decision, "
            "raw_sample=excluded.raw_sample, origin=excluded.origin, created_at=CURRENT_TIMESTAMP",
            [(scope_id, entity_type, key, sample, decision, origin) for key, sample in rows])

    def decision_map(self, scopes: list[str], entity_type: str) -> dict[str, tuple[str, str]]:
        """Every decision of one type that holds for these scopes: key -> (decision, level)."""
        found: dict[str, tuple[str, str]] = {}
        for scope in scopes:   # the narrowest is read last and wins
            for key, decision in self.db.execute(
                    "SELECT norm_key, decision FROM decisions WHERE scope_id=? AND entity_type=? AND decision<>'blocked'",
                    (scope, entity_type)):
                found[key] = (decision, level(scope))
        return found

    def delete_decision(self, scope_id: str, entity_type: str, raw: str) -> int:
        cur = self.db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?",
                              (scope_id, entity_type, nz.decision_key(raw, entity_type)))
        return cur.rowcount

    # ---- rules for whole columns: one line instead of a decision per value ----

    def column_rules(self, scopes: list[str]) -> dict[tuple[str, str, str], tuple[str, str]]:
        """(type, header, table) -> (decision, level); the narrowest scope wins."""
        found: dict[tuple[str, str, str], tuple[str, str]] = {}
        for scope in scopes:
            for etype, header, mark, decision in self.db.execute(
                    "SELECT entity_type, header, table_mark, decision FROM column_rules WHERE scope_id=?", (scope,)):
                found[(etype, header, mark)] = (decision, level(scope))
        return found

    def set_column_rule(self, scope_id: str, entity_type: str, header: str, mark: str, label: str, source: str,
                        decision: str, origin: str = "") -> None:
        self.db.execute(
            "INSERT INTO column_rules (scope_id, entity_type, header, table_mark, label, source, decision, origin) "
            "VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(scope_id, entity_type, header, table_mark) DO UPDATE SET "
            "decision=excluded.decision, label=excluded.label, source=excluded.source, origin=excluded.origin, "
            "created_at=CURRENT_TIMESTAMP", (scope_id, entity_type, header, mark, label, source, decision, origin))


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


# A word hyphenated at the end of a line ("Stadl-\nbauer"), as the detection reads it together
# (normalize.detection_view): the break, a line number a reading tool set in front of the next
# line, and the indent. Also where the break is an escaped one in JSON text.
BREAK_HINT_RE = re.compile(r"-[ \t]*(?:\r?\n|\\[nr])")
BREAK_RE = re.compile(r"(?<=[A-Za-zÄÖÜäöüß])-[ \t]*(?:\r?\n|\\r\\n|\\n)(?:[ \t]*\d{1,7}(?:: |\| ?|\t))?[ \t]*(?=[a-zäöüß])")


def unbroken(text: str) -> tuple[str, list[tuple[int, int]]]:
    """The text with hyphenated words put together, and where the breaks were: (position in the
    joined text, characters taken out). Known values are looked for in this text; a name that
    was found across a line end is otherwise only masked up to the hyphen."""
    if not BREAK_HINT_RE.search(text):
        return text, []
    parts: list[str] = []
    breaks: list[tuple[int, int]] = []
    done = removed = 0
    for match in BREAK_RE.finditer(text):
        parts.append(text[done:match.start()])
        breaks.append((match.start() - removed, match.end() - match.start()))
        removed += match.end() - match.start()
        done = match.end()
    if not breaks:
        return text, []
    parts.append(text[done:])
    return "".join(parts), breaks


def text_words(text: str) -> tuple[set[str], set[str]]:
    """The words of a text, in lower case and as written. A spelling can only match where all
    its words stand as words of the text."""
    # a text with decomposed letters (»a« + U+0301) has the words of its composed spelling too
    text = text if unicodedata.is_normalized("NFC", text) else text + "\n" + unicodedata.normalize("NFC", text)
    lowered = text.lower()
    words = set(WORD_RE.findall(lowered))
    written = set(WORD_RE.findall(text))
    if "\\" in text:
        # An escaped break in JSON text ("Markus\nWeber") stands between two words as well.
        words.update(WORD_RE.findall(ESCAPED_BREAK_RE.sub(" ", lowered)))
        written.update(WORD_RE.findall(ESCAPED_BREAK_RE.sub(" ", text)))
    return words, written


KEPT_TYPES = ("PERSON", "ORGANIZATION", "LOCATION")
KEPT_MAX = 20000          # names per request; more are not looked at
KEPT_MAX_LENGTH = 255     # characters of one name (a file name)
KEPT_PLAIN_RE = re.compile(r"[^\W\d_]+")
KEPT_QUOTES = "\"'`«»„“”‚‘’"
KEPT_PATH = "/\\"


class KeptNames:
    """Names of existing files and folders in the chat's working folder (sent by the plugin):
    where one of them stands in a text, a name the language model found inside it is not
    masked, and neither is a known person, organisation or place. "Kunden Müller" stays the
    folder the user means; "Müller" elsewhere in the text is masked as ever.

    A name counts where it stands exactly as written (case and all) and not inside a longer
    word. A name of letters only ("Müller", a folder of that name) counts only where it is
    part of a path (a / or \\ next to it) or stands in quotes: otherwise "Herr Müller" in a
    sentence would no longer be masked. Only names of at least three characters with a letter
    in them are taken."""

    def __init__(self, names=()):
        self.index: dict[str, list[tuple[str, tuple[str, ...], str]]] = {}
        seen: set[str] = set()
        for name in list(names or ())[:KEPT_MAX]:
            if not isinstance(name, str):
                continue
            name = name.strip()
            if len(name) < 3 or len(name) > KEPT_MAX_LENGTH or name in seen or not re.search(r"[^\W\d_]", name):
                continue
            words = tuple(WORD_RE.findall(name))
            if not words:
                continue
            seen.add(name)
            left = r"(?<!\w)" if re.match(r"\w", name) else ""
            right = r"(?!\w)" if re.search(r"\w$", name) else ""
            self.index.setdefault(words[0], []).append((name, words, left + re.escape(name) + right))
        self.id = digest("\x00".join(sorted(seen))) if seen else ""

    def __bool__(self) -> bool:
        return bool(self.index)

    def spans(self, text: str) -> list[tuple[int, int]]:
        """Where kept names stand in the text: (start, end), in order, overlapping ones joined."""
        if not self.index or not text:
            return []
        written = text_words(text)[1]
        heads = written if len(written) < len(self.index) else self.index.keys()
        found: list[tuple[int, int]] = []
        for head in heads:
            if head not in written:
                continue
            for name, words, pattern in self.index.get(head, ()):
                if any(word not in written for word in words):
                    continue
                plain = KEPT_PLAIN_RE.fullmatch(name) is not None
                for match in _compiled(pattern).finditer(text):
                    start, end = match.span()
                    if plain:
                        before = text[start - 1] if start else ""
                        after = text[end] if end < len(text) else ""
                        if not ((before and before in KEPT_PATH) or (after and after in KEPT_PATH)
                                or (before and after and before in KEPT_QUOTES and after in KEPT_QUOTES)):
                            continue
                    found.append((start, end))
        found.sort()
        merged: list[tuple[int, int]] = []
        for start, end in found:
            if merged and start <= merged[-1][1]:
                if end > merged[-1][1]:
                    merged[-1] = (merged[-1][0], end)
            else:
                merged.append((start, end))
        return merged


KEPT_WORD_RE = re.compile(r"\w*[^\W\d_]\w*")


def covered(spans, text: str, start: int, end: int) -> bool:
    """Whether a name found at [start, end) belongs to the name of a file or folder: it lies
    within one, or reaches beyond it by one word at most. The language model often takes a
    word next to the name along ("Ordner 'Kunden Müller'" as an organisation)."""
    outside, position, touched = [], start, False
    for left, right in spans or ():
        if right <= start:
            continue
        if left >= end:
            break
        touched = True
        if left > position:
            outside.append(text[position:left])
        position = max(position, right)
    if not touched:
        return False
    if position < end:
        outside.append(text[position:end])
    return len(KEPT_WORD_RE.findall(" ".join(outside))) <= 1


def within(spans, start: int, end: int) -> bool:
    """Whether [start, end) lies within one of the spans (sorted, apart)."""
    for left, right in spans or ():
        if left > start:
            return False
        if end <= right:
            return True
    return False


# Since when a value of a table column is noted as such (column_members, service 1.5.5, on the M4
# from 05.12.2026 evening, UTC): of an organisation stored before, nobody can tell whether it came
# from a column, and it stays masked (the safe side).
COLUMN_MEMBERS_SINCE = "2026-12-05 20:00:00"


class SessionVault:
    spot_search = True   # False: always one pattern over the whole text (the tests compare both ways)
    _serials = 0

    def __init__(self, store: Store, session_id: str):
        # Values of table columns that are a false positive in this chat (by the rule for the
        # column): not kept, gathered again whenever the table passes.
        self.waived: set[tuple[str, str]] = set()
        self.store = store
        self.session_id = session_id
        self.epoch = 1
        SessionVault._serials += 1
        self.serial = SessionVault._serials                               # this object, among all vaults ever loaded
        # Everything that can change how a text is masked, in order: a spelling to look for (its
        # entry in `heads`), ("e", a new value), ("c", a spelling that only stands in table cells),
        # None for a change that can touch any text. A masked text stays valid while nothing
        # after it touches it.
        self.log: list = []
        self.applied: set[tuple] = set()   # texts whose findings were taken in (engine.anonymize)
        self.entities: dict[tuple[str, int], Entity] = {}
        self.by_norm: dict[tuple[str, str], tuple[str, int]] = {}
        self.by_surface: dict[str, tuple[str, int]] = {}          # lower-cased surface -> entity
        self.aliases: dict[str, tuple[bool, tuple[str, int]]] = {}  # text -> (ignore case, entity)
        self.alias_lower: dict[str, tuple[str, int]] = {}
        self.persons: dict[tuple[str, int], dict[str, str]] = {}
        self.orgs: dict[tuple[str, int], str] = {}
        # Who a new name is compared with is looked up, not gone through: persons by the sound
        # and by the spelling of their surname, firms by their core. `order` keeps the order of
        # arrival, which decides among several that fit.
        self.person_sound: dict[str, set[tuple[str, int]]] = {}
        self.person_last: dict[str, set[tuple[str, int]]] = {}
        self.org_core: dict[str, set[tuple[str, int]]] = {}
        self.order: dict[tuple[str, int], int] = {}
        # Which spellings can occur in a text is answered by its words, not by trying every value:
        # first word of a spelling (lower case) -> (order, spelling, is an alias, entity, its other words).
        self.heads: dict[str, list[tuple]] = {}
        self.loose: list[tuple] = []                                      # spellings without a letter or digit
        self.keyed: list[Entity] = []                                    # values with a digit or code key
        self.next_idx: dict[str, int] = {}
        self._alias_seq = 0
        self._rows: dict[str, list] | None = None                         # what a bulk registration will write
        self.noted: dict[tuple[str, str], str] = {}                       # every finding of this chat -> how it was settled
        self.placements = 0                                               # most placeholders one request of this chat carried
        self.members: set[tuple[str, str]] | None = None                 # values noted in column_members (read when first needed)
        self._bulk_changed = False
        # Values of a type switched off (1.9.0), or of a type found only as a table column that
        # came from free text: kept, so that their placeholders still turn back, but neither
        # looked for nor masked nor listed. Switched on again, they are as before.
        self.hidden: dict[tuple[str, int], Entity] = {}
        self.hidden_norm: dict[tuple[str, str], tuple[str, int]] = {}
        self.hidden_aliases: dict[tuple[str, int], list[tuple[str, bool]]] = {}
        self._load()

    # ---- persistence ------------------------------------------------------------

    def _load(self) -> None:
        db = self.store.db
        born: set = set()
        # The settings of the types this vault was read with: when they change, the engine reads it anew.
        self.types = nz.types_tag()
        if nz.current()[1]:
            # What came from a table column: noted as a column's value, or written in its cells.
            born = set(db.execute("SELECT entity_type, norm_key FROM column_members WHERE session_id=?", (self.session_id,)))
            born |= {("#", etype, idx) for etype, idx in db.execute(
                "SELECT DISTINCT entity_type, idx FROM surfaces WHERE session_id=? AND scope='cell'", (self.session_id,))}
        for etype, idx, norm_key, status, origin, extra, created in db.execute(
                "SELECT entity_type, idx, norm_key, status, origin, extra_key, created_at FROM entities WHERE session_id=? "
                "ORDER BY entity_type, idx", (self.session_id,)):
            entity = Entity(etype, idx, norm_key, status, origin, extra)
            hidden = nz.type_off(etype) or (
                nz.column_only(etype) and (etype, norm_key) not in born and ("#", etype, idx) not in born
                and (created or "") >= COLUMN_MEMBERS_SINCE)
            self._adopt(entity, hidden)
        for etype, idx, surface, scope in db.execute(
                "SELECT entity_type, idx, surface, scope FROM surfaces WHERE session_id=? ORDER BY entity_type, idx, variant",
                (self.session_id,)):
            entity = self.entities.get((etype, idx))
            if entity:
                entity.surfaces.append(surface)
                if entity.key in self.hidden:
                    if scope == "cell":
                        entity.cells.add(len(entity.surfaces))
                    continue
                if scope == "cell":
                    entity.cells.add(len(entity.surfaces))
                    continue
                self.by_surface.setdefault(surface.lower(), entity.key)
                self._profile(entity, surface)
                self._index(surface, False, entity.key, (0, entity.seq, len(entity.surfaces)))
        for alias, ignore_case, etype, idx in db.execute(
                "SELECT alias, ignore_case, entity_type, idx FROM aliases WHERE session_id=?", (self.session_id,)):
            if (etype, idx) in self.hidden:
                self.hidden_aliases.setdefault((etype, idx), []).append((alias, bool(ignore_case)))
            elif (etype, idx) in self.entities:
                self._index_alias(alias, bool(ignore_case), (etype, idx))
        for etype, key, how in db.execute("SELECT entity_type, norm_key, how FROM findings WHERE session_id=?", (self.session_id,)):
            self.noted[(etype, key)] = how
        row = db.execute("SELECT placements FROM session_counts WHERE session_id=?", (self.session_id,)).fetchone()
        self.placements = row[0] if row else 0

    def note(self, entity_type: str, key: str, how: str, sample: str = "", decided: bool = False) -> None:
        """Notes a finding of this chat and how it was settled. What somebody decided in this chat
        stays, whatever the same value is found by later; only a new decision (`decided`) moves it.
        A question never replaces an answer, and "nobody decided" never a decision."""
        old = self.noted.get((entity_type, key))
        if old == how:
            return
        if not decided and old is not None:
            if old in DECIDED_HERE or how == "open" or (how == "auto" and old == "known"):
                return
        self.noted[(entity_type, key)] = how
        self.store.db.execute(
            "INSERT INTO findings (session_id, entity_type, norm_key, how, sample) VALUES (?,?,?,?,?) "
            "ON CONFLICT (session_id, entity_type, norm_key) DO UPDATE SET how=excluded.how, "
            "sample=CASE WHEN excluded.sample<>'' THEN excluded.sample ELSE sample END",
            (self.session_id, entity_type, key, how, sample))

    def forget(self, entity_type: str, key: str) -> None:
        """A finding whose decision was taken back and that holds no value: found anew when it comes again."""
        if self.noted.pop((entity_type, key), None) is not None:
            self.store.db.execute("DELETE FROM findings WHERE session_id=? AND entity_type=? AND norm_key=?",
                                  (self.session_id, entity_type, key))

    def placed(self, count: int) -> None:
        """How many placeholders a request of this chat carried; the most is kept."""
        if count > self.placements:
            self.placements = count
            self.store.db.execute(
                "INSERT INTO session_counts (session_id, placements) VALUES (?,?) "
                "ON CONFLICT (session_id) DO UPDATE SET placements=excluded.placements", (self.session_id, count))

    def _adopt(self, entity: Entity, hidden: bool = False) -> None:
        entity.seq = len(self.entities)
        self.entities[entity.key] = entity
        self.next_idx[entity.entity_type] = max(self.next_idx.get(entity.entity_type, 1), entity.idx + 1)
        if hidden:
            self.hidden[entity.key] = entity
            self.hidden_norm[(entity.entity_type, entity.norm_key)] = entity.key
            return
        self.by_norm[(entity.entity_type, entity.norm_key)] = entity.key
        if entity.extra_key:
            self.keyed.append(entity)
        self.log.append(("e", entity))

    def _reveal(self, entity: Entity) -> None:
        """A hidden value (an organisation from free text) now stands in a table column: looked
        for and masked from now on, with every spelling it had."""
        self.hidden.pop(entity.key, None)
        self.hidden_norm.pop((entity.entity_type, entity.norm_key), None)
        self.by_norm[(entity.entity_type, entity.norm_key)] = entity.key
        if entity.extra_key:
            self.keyed.append(entity)
        self.log.append(("e", entity))
        for variant, surface in enumerate(entity.surfaces, start=1):
            if variant in entity.cells:
                continue
            self.by_surface.setdefault(surface.lower(), entity.key)
            self._profile(entity, surface)
            self._index(surface, False, entity.key, (0, entity.seq, variant))
        for alias, ignore_case in self.hidden_aliases.pop(entity.key, ()):
            self._index_alias(alias, ignore_case, entity.key)
        self.epoch += 1
        self.log.append(None)

    def _index(self, literal: str, is_alias: bool, key: tuple[str, int], order: tuple) -> None:
        # Every run of letters and digits of a spelling stands in a matching text as a word of its
        # own (the pattern ends at word boundaries, and only white space may come between its words).
        words = WORD_RE.findall(nz.nfc(literal).lower())
        exact = WORD_RE.search(nz.nfc(literal))
        entry = (order, literal, is_alias, key, tuple(dict.fromkeys(words[1:])), exact.group(0) if exact else "")
        if words:
            self.heads.setdefault(words[0], []).append(entry)
        else:
            self.loose.append(entry)
        self.log.append(entry)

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
                if current:
                    self.person_sound.get(current["phonetic"].split(":")[0], set()).discard(entity.key)
                    self.person_last.get(current["last"], set()).discard(entity.key)
                profile = {"initial": initial, "first": first, "last": last,
                           "phonetic": nz.phonetic_code(last) if len(last) >= 4 else ""}
                self.persons[entity.key] = profile
                self.order.setdefault(entity.key, len(self.order))
                if last:
                    self.person_sound.setdefault(profile["phonetic"].split(":")[0], set()).add(entity.key)
                    self.person_last.setdefault(last, set()).add(entity.key)
        elif entity.entity_type == "ORGANIZATION":
            core = nz.org_core(surface)
            if len(core) >= 4 and len(core) > len(self.orgs.get(entity.key, "")):
                self.org_core.get(self.orgs.get(entity.key, ""), set()).discard(entity.key)
                self.orgs[entity.key] = core
                self.order.setdefault(entity.key, len(self.order))
                self.org_core.setdefault(core, set()).add(entity.key)

    # ---- linking: is this a value we already know? ---------------------------------

    def _match_person(self, surface: str) -> tuple[str, int] | None:
        initial, first, last = nz.name_parts(surface)
        if len(last) < 4:
            return None
        phonetic = nz.phonetic_code(last)
        hits: list[tuple[str, int]] = []
        # Only who sounds alike or is spelled nearly alike can fit: looked up, then checked as ever.
        near = set(self.person_sound.get(phonetic.split(":")[0], ()))
        for known, _, _ in process.extract(last, self.person_last.keys(), scorer=fuzz.ratio, score_cutoff=85, limit=None):
            near.update(self.person_last[known])
        for key in sorted(near, key=self.order.__getitem__):
            profile = self.persons[key]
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
        # The first firm with the same core; failing that the most alike of those close enough,
        # among equals the one that came first.
        same = self.org_core.get(core)
        if same:
            return min(same, key=self.order.__getitem__)
        best, best_rank = None, (0.0, 0)
        for known, score, _ in process.extract(core, self.org_core.keys(), scorer=fuzz.ratio, score_cutoff=90, limit=None):
            for key in self.org_core[known]:
                rank = (score, -self.order[key])
                if best is None or rank > best_rank:
                    best, best_rank = key, rank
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
        elif entity_type == "PHONE_NUMBER":
            clean = nz.phone_surface(clean) or clean
        if nz.is_noise(clean, entity_type) or nz.type_off(entity_type):
            return None
        db = self.store.db
        entity = self.find(clean, entity_type)
        if entity is None and nz.column_only(entity_type):
            return None   # found only as a table column: not taken in from free text (1.9.0)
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
            self.store.commit()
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

    def _usual_takes_over(self, entity: Entity, variant: int) -> bool:
        """Somebody typed "stefan selden", a document writes "Stefan Selden": the usual spelling
        becomes the main one (the token without a suffix), the typed one keeps a token of its own.
        The model mostly copies the main token, and what it writes should carry the name as it is
        written. True when the new spelling (just appended as `variant`) took the first place."""
        if entity.entity_type not in ("PERSON", "ORGANIZATION", "LOCATION") or 1 in entity.cells:
            return False
        first, new = entity.surfaces[0], entity.surfaces[variant - 1]
        if first.lower() != new.lower() or _usual_spelling(first) or not _usual_spelling(new):
            return False
        entity.surfaces[0], entity.surfaces[variant - 1] = new, first
        self.by_surface.setdefault(new.lower(), entity.key)
        self._profile(entity, new)
        self._index(new, False, entity.key, (0, entity.seq, 1))
        rows = [(self.session_id, entity.entity_type, entity.idx, 1, new, None),
                (self.session_id, entity.entity_type, entity.idx, variant, first, None)]
        if self._rows is not None:
            self._rows["surfaces"].extend(rows)
        else:
            self.store.db.executemany(
                "INSERT OR REPLACE INTO surfaces (session_id, entity_type, idx, variant, surface, scope) VALUES (?,?,?,?,?,?)", rows)
        # Two tokens changed what they stand for: nothing masked so far may be kept.
        self.epoch += 1
        self.log.append(None)
        return True

    def _add_surface(self, entity: Entity, surface: str, cell: bool = False) -> int:
        """The variant number of this exact spelling, new when it has not been seen.
        `cell`: the spelling of a table cell that has a token but is not looked for in other texts."""
        if surface in entity.surfaces:
            return entity.surfaces.index(surface) + 1
        entity.surfaces.append(surface)
        variant = len(entity.surfaces)
        if not cell and self._usual_takes_over(entity, variant):
            return 1
        if cell:
            entity.cells.add(variant)
            self.log.append(("c", surface))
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
                   searchable: bool = True, bound: bool = False, texts: tuple[str, ...] = (),
                   aliases: tuple | None = None) -> Entity:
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
            hidden = self.hidden_norm.get((entity_type, norm_key if norm_key is not None else nz.decision_key(surface, entity_type)))
            if hidden is not None and not nz.type_off(entity_type):
                entity = self.entities[hidden]
                self._reveal(entity)
                self._bulk_changed = True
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
                # `aliases`: worked out with the table (structured.Record), else here.
                for text, ignore_case in (aliases if aliases is not None else nz.aliases(surface, entity.entity_type)):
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
            self.store.commit()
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
        self.log.append(None)

    def set_origin(self, entity: Entity, origin: str) -> None:
        entity.origin = origin
        self.store.db.execute("UPDATE entities SET origin=? WHERE session_id=? AND entity_type=? AND idx=?",
                              (origin, self.session_id, entity.entity_type, entity.idx))

    # ---- masking ----------------------------------------------------------------

    @staticmethod
    def _flex(text: str, ignore_case: bool) -> str:
        words = text.split(" ")
        body = GAP.join(_letters(word) for word in words if word)
        left = WORD_BEFORE if re.match(r"\w", text) else ""
        right = WORD_AFTER if re.search(r"[\w" + nz.MARKS + r"]$", text) else ""
        return left + ("(?i:" + body + ")" if ignore_case else body) + right

    def _candidates(self, text: str) -> list[tuple[str, tuple[str, int], str, str]]:
        """Patterns of the known values that can occur in this text, longest first: (pattern,
        value, kind, anchor). The kind says where such a pattern can begin: "i" and "c" at their
        first word (any case, or as written), "p" a phone number with these digits, "k" a code
        with these characters, "s" an address."""
        lowered = text.lower()
        bare = nz.TOKEN_RE.sub(" ", text) if "[[" in text else text
        digits = re.sub(r"\D", "", bare)
        compact = re.sub(r"[\s\-/.]", "", bare.lower())
        folded = nz.fold_german(text)
        found: list[tuple[tuple, str, tuple[str, int], str, str]] = []
        words, written = text_words(text)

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
            found.append(((-len(literal),) + order, self._flex(literal, ignore_case), key,
                          "i" if ignore_case else "c", next((word for word in nz.nfc(literal).split(" ") if word), "")))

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
                    found.append(((-len(entity.extra_key) - 40,) + order, nz.phone_regex(entity.extra_key), entity.key, "p", entity.extra_key))
            elif entity.entity_type == "STREET_ADDRESS":
                # Offered when its numbers and the start of its name occur at all.
                numbers = re.findall(r"\d+", entity.extra_key)
                word = re.search(r"[a-z]{3,}", entity.extra_key)
                if all(number in digits for number in numbers) and (not word or word.group(0)[0] in folded):
                    found.append(((-len(entity.extra_key) - 30,) + order, nz.street_regex(entity.extra_key), entity.key, "s", entity.extra_key))
            elif entity.extra_key.lower() in compact:
                found.append(((-len(entity.extra_key) - 20,) + order, "(?i:" + nz.code_regex(entity.extra_key) + ")", entity.key,
                              "k", entity.extra_key.lower()))
        # Longest first; among equals the value and spelling that came first.
        found.sort(key=lambda item: item[0])
        seen: set[str] = set()
        out: list[tuple[str, tuple[str, int], str, str]] = []
        for _, pattern, key, kind, anchor in found:
            if pattern not in seen:
                seen.add(pattern)
                out.append((pattern, key, kind, anchor))
        return out

    def _spots(self, text: str, candidates: list[tuple[str, tuple[str, int], str, str]]) -> dict[int, set[int]] | None:
        """Position in the text -> candidates that can begin there (-1: a token that is already
        there). One pattern of all candidates, run over the whole text, tries every candidate at
        every character; with hundreds of values that is nearly all the time masking takes. A
        candidate can only begin where its first word, its digits or its first characters stand,
        and those places are found by plain search. Every place a candidate matches at must be
        among them, more do no harm. None: this text cannot be searched that way."""
        if NOT_PLAIN_RE.search(text):
            return None
        lowered = text.lower()
        if len(lowered) != len(text):
            return None
        spots: dict[int, set[int]] = {}
        for match in TOKEN_ALTERNATIVE_RE.finditer(text):
            spots.setdefault(match.start(), set()).add(-1)
        words: dict[tuple[str, bool], list[int]] = {}
        phones: dict[str, list[int]] = {}
        codes: dict[str, list[int]] = {}
        streets: list[tuple[int, str, str]] = []
        for index, (pattern, _, kind, anchor) in enumerate(candidates):
            if kind in ("i", "c"):
                if not anchor or (kind == "i" and NOT_PLAIN_RE.search(anchor)):
                    return None
                words.setdefault((anchor.lower(), True) if kind == "i" else (anchor, False), []).append(index)
            elif kind == "p":
                phones.setdefault(anchor, []).append(index)
            elif kind == "k":
                if len(anchor) < 5 or NOT_PLAIN_RE.search(anchor) or any(ch.isspace() or ch in CODE_SEPARATORS for ch in anchor[:5]):
                    return None
                codes.setdefault(anchor[:5], []).append(index)
            else:
                streets.append((index, pattern, anchor))
        for (word, ignore_case), indexes in words.items():
            hay = lowered if ignore_case else text
            position = hay.find(word)
            while position >= 0:
                spots.setdefault(position, set()).update(indexes)
                position = hay.find(word, position + 1)
        if phones:
            # In front of the number at most a country code and a trunk zero: six digits.
            lengths = sorted({len(digits) for digits in phones})
            run = _phone_run(6 + lengths[-1])
            for match in PHONE_START_RE.finditer(text):
                position = match.start()
                written = run.match(text, position)
                digits = re.sub(r"\D", "", written.group(0)) if written else ""
                for offset in range(7):
                    for length in lengths:
                        indexes = phones.get(digits[offset:offset + length])
                        if indexes:
                            spots.setdefault(position, set()).update(indexes)
        if codes:
            firsts = {anchor[0] for anchor in codes}
            for match in CODE_START_RE.finditer(text):
                position = match.start()
                if lowered[position] not in firsts:
                    continue
                # Five characters of the code, with at most one separator between two of them.
                got = [ch for ch in lowered[position:position + 9] if not ch.isspace() and ch not in CODE_SEPARATORS][:5]
                indexes = codes.get("".join(got))
                if indexes:
                    spots.setdefault(position, set()).update(indexes)
        if streets:
            starts = [match.start() for match in STREET_START_RE.finditer(text)]
            for index, pattern, key in streets:
                firsts = self._street_firsts(key)
                if firsts is None:
                    for match in _compiled("(?=" + pattern + ")").finditer(text):
                        spots.setdefault(match.start(), set()).add(index)
                    continue
                for position in starts:
                    if lowered[position] in firsts:
                        spots.setdefault(position, set()).add(index)
        return spots

    @staticmethod
    def _street_firsts(key: str) -> set[str] | None:
        """The characters the spelling of an address can begin with (nz.street_regex), lower case.
        None when that cannot be said from its key."""
        if not key or not key[0].isalnum() or key.startswith(("strasse", "gasse", "platz")):
            return None
        firsts = {key[0]}
        for folded, umlaut in (("ae", "ä"), ("oe", "ö"), ("ue", "ü"), ("ss", "ß")):
            if key.startswith(folded):
                firsts.add(umlaut)
        if re.match(r"\d{4,5} ", key):
            firsts.update("adc")   # the country in front of a postal code: A-1070, D-…, CH-…
        return firsts

    def untouched(self, since: int, text: str, cells: frozenset | set | None = None) -> bool:
        """True when nothing that happened after `since` (a length of `log`) can change how
        `text` is masked. Asks what `_candidates` asks, only wider: in doubt the text is touched.

        `cells`: for a text with tables, what its personal cells are looked up by – (type, key)
        of every value and its spellings in lower case. A new value or spelling among them
        changes the token of a cell."""
        digits = compact = folded = words = None
        text = unbroken(text)[0]   # what `replace` looks at
        for item in self.log[since:]:
            if item is None:
                return False
            if item[0] == "c":
                if cells and item[1].lower() in cells:
                    return False
                continue
            if item[0] == "e":
                item = item[1]
                if cells and (item.entity_type, item.norm_key) in cells:
                    return False
                if not item.extra_key:
                    continue
                if digits is None:
                    bare = nz.TOKEN_RE.sub(" ", text) if "[[" in text else text
                    digits = re.sub(r"\D", "", bare)
                    compact = re.sub(r"[\s\-/.]", "", bare.lower())
                    folded = nz.fold_german(text)
                key = item.extra_key or ""
                if item.entity_type == "PHONE_NUMBER":
                    if key in digits:
                        return False
                elif item.entity_type == "STREET_ADDRESS":
                    word = re.search(r"[a-z]{3,}", key)
                    if all(number in digits for number in re.findall(r"\d+", key)) and (not word or word.group(0)[0] in folded):
                        return False
                elif key.lower() in compact:
                    return False
                continue
            if cells and item[1].lower() in cells:
                return False
            if words is None:
                words = text_words(text)[0]
            head = WORD_RE.search(nz.nfc(item[1]).lower())
            if head is None or (head.group(0) in words and all(other in words for other in item[4])):
                return False
        return True

    def replace(self, text: str, keep: KeptNames | None = None) -> str:
        """Every known value in `text` replaced by the token of its spelling. A person,
        organisation or place that stands within a name of `keep` (a file or folder) stays."""
        if not text or not self.entities:
            return text
        # Looked for with hyphenated words put together; the text itself keeps its breaks
        # wherever nothing is replaced.
        flat, breaks = unbroken(text)
        candidates = self._candidates(flat)
        if not candidates:
            return text
        changed = False
        kept = keep.spans(flat) if keep else []

        def substitute(match: re.Match, key: tuple[str, int] | None) -> str:
            nonlocal changed
            if key is None:  # an existing token: leave it alone
                return match.group(0)
            entity = self.entities[key]
            if kept and entity.entity_type in KEPT_TYPES and covered(kept, flat, match.start(), match.end()):
                return match.group(0)
            if entity.entity_type == "STREET_ADDRESS" and entity.extra_key \
                    and not nz.street_abbreviations_fit(match.group(0), entity.extra_key):
                return match.group(0)
            surface = nz.collapse_space(GAP_RE.sub(" ", match.group(0)))
            before = len(entity.surfaces)
            variant = self._add_surface(entity, surface)
            changed = changed or len(entity.surfaces) != before
            return entity.token(variant)

        # (start, end, what stands there instead), in the joined text and in its order.
        spans: list[tuple[int, int, str]] = []
        spots = self._spots(flat, candidates) if self.spot_search else None
        if spots is None:
            # One pattern of everything, over the whole text: at each place the first candidate that fits.
            keys = [None] + [candidate[1] for candidate in candidates]
            pattern = re.compile("(" + TOKEN_ALTERNATIVE + ")|" + "|".join("(" + candidate[0] + ")" for candidate in candidates))
            for match in pattern.finditer(flat):
                instead = substitute(match, keys[match.lastindex - 1])
                if instead != match.group(0):
                    spans.append((match.start(), match.end(), instead))
        else:
            # The same, tried only where a candidate can begin, and there only those that can.
            done = 0
            for position in sorted(spots):
                if position < done:
                    continue
                for index in sorted(spots[position]):
                    match = (TOKEN_ALTERNATIVE_RE if index < 0 else _compiled(candidates[index][0])).match(flat, position)
                    if match:
                        instead = substitute(match, None if index < 0 else candidates[index][1])
                        if instead != match.group(0):   # what stays, stays as it came, breaks and all
                            spans.append((position, match.end(), instead))
                        done = match.end()
                        break
        pieces, done, shift, at = [], 0, 0, 0
        for start, end, instead in spans:
            # Back to the places in the text as it came: every break before a place moves it.
            while at < len(breaks) and breaks[at][0] <= start:
                shift += breaks[at][1]
                at += 1
            begin = start + shift
            while at < len(breaks) and breaks[at][0] < end:
                shift += breaks[at][1]
                at += 1
            pieces.append(text[done:begin])
            pieces.append(instead)
            done = end + shift
        pieces.append(text[done:])
        result = "".join(pieces)
        if changed:
            self.store.commit()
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

    def tokens(self, only=None) -> dict[str, str]:
        """Placeholder -> value. `only`: just these placeholders, looked up one by one; a chat that
        took in a large table holds tens of thousands, a model answer names a handful."""
        if only is None:
            return {entity.token(variant): surface
                    for entity in self.entities.values()
                    for variant, surface in enumerate(entity.surfaces, start=1)}
        out: dict[str, str] = {}
        for token in only:
            match = nz.TOKEN_RE.fullmatch(str(token))
            if not match:
                continue
            entity = self.entities.get((match.group(1), int(match.group(2))))
            variant = int(match.group(3) or 1)
            if entity and 1 <= variant <= len(entity.surfaces):
                out[match.group(0)] = entity.surfaces[variant - 1]
        return out

    def tokens_in(self, text: str) -> set[tuple[str, int]]:
        return {key for key in ((m.group(1), int(m.group(2))) for m in nz.TOKEN_RE.finditer(text)) if key in self.entities}


def findings_weight(findings) -> int:
    """About the bytes a list of findings takes in memory."""
    return 120 + sum(len(f.text) + len(f.context) + 80 for f in findings)


class Cache:
    """Bounded LRU for results that cost time: detection per text, masking per chat.

    Bounded by number and, with `weigh`, by size: a masked text can be a few characters or a
    whole document, and a count says nothing about the memory it takes. What was used least
    recently goes first; the newest entry always stays."""

    def __init__(self, max_entries: int = 8192, max_weight: int | None = None, weigh=None):
        self.max_entries = max_entries
        self.max_weight = max_weight
        self.weigh = weigh
        self.entries: OrderedDict[tuple, object] = OrderedDict()
        self.weights: dict[tuple, int] = {}
        self.weight = 0
        self.hits = 0
        self.misses = 0

    def clear(self) -> None:
        self.entries.clear()
        self.weights.clear()
        self.weight = 0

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
        if self.weigh is not None:
            weight = int(self.weigh(value))
            self.weight += weight - self.weights.get(key, 0)
            self.weights[key] = weight
        while len(self.entries) > 1 and (len(self.entries) > self.max_entries
                                         or (self.max_weight is not None and self.weight > self.max_weight)):
            old, _ = self.entries.popitem(last=False)
            self.weight -= self.weights.pop(old, 0)
