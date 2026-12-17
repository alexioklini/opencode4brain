"""Data protection: a person deleted, values searched and deleted (docs/plan-loeschen-dsgvo.md, stage 4).

- `erase_user(engine, user_id)`: every chat of the person (`session_owners`), the person's own
  decisions and column rules (`user:<id>` – that are also their votes), what was derived from
  the votes is worked out anew without them (owner's decision 6: »Neu nachrechnen«), the row in
  `people`, and the diary lines that name the person.
- `search(engine, terms)`: where the terms stand – values of chats (surfaces, aliases, findings),
  remembered decisions, the detection cache. Per place: kind, chat, owner, date, hits per term;
  never the value itself.
- `erase_hits(engine, hits)`: what `search` found goes (a chat as a whole, owner's decision 2).

Comparison: case, umlauts (ä = ae), soft hyphens and runs of space do not count; a term with at
least 6 digits is also found by its digits alone (IBAN, phone, account number written otherwise).
"""

from __future__ import annotations

import json
import re
import unicodedata

from .normalize import collapse_space, fold_german
from .vault import USER, level, user_scope

_NOT_DIGIT = re.compile(r"\D+")


def fold(text: str) -> str:
    return collapse_space(fold_german(unicodedata.normalize("NFKC", str(text or ""))))


class Term:
    def __init__(self, raw: str):
        self.raw = str(raw or "").strip()
        self.folded = fold(self.raw)
        digits = _NOT_DIGIT.sub("", self.raw)
        self.digits = digits if len(digits) >= 6 else ""

    def count(self, text: str) -> int:
        if not text:
            return 0
        n = fold(text).count(self.folded) if self.folded else 0
        if not n and self.digits:
            n = _NOT_DIGIT.sub("", text).count(self.digits)
        return n


def terms_of(raw: list[str]) -> list[Term]:
    out = [Term(t) for t in raw or []]
    return [t for t in out if len(t.folded) >= 3 or t.digits][:50]


def _hits(terms: list[Term], texts) -> dict[int, int]:
    found: dict[int, int] = {}
    for text in texts:
        for i, term in enumerate(terms):
            n = term.count(text)
            if n:
                found[i] = found.get(i, 0) + n
    return found


def search(engine, raw_terms: list[str]) -> list[dict]:
    """Every place a term stands, without the value: [{art, ref, chat, besitzer, datum, treffer}]."""
    terms = terms_of(raw_terms)
    if not terms:
        return []
    db = engine.store.db
    out: list[dict] = []
    with engine.lock:
        owners = dict(db.execute("SELECT session_id, user_id FROM session_owners").fetchall())
        chats: dict[str, dict[int, int]] = {}
        dates: dict[str, str] = {}

        def add(session_id: str, text: str, when: str = "") -> None:
            found = _hits(terms, [text])
            if not found:
                return
            into = chats.setdefault(session_id, {})
            for i, n in found.items():
                into[i] = into.get(i, 0) + n
            if when and when > dates.get(session_id, ""):
                dates[session_id] = when

        for session_id, surface in db.execute("SELECT session_id, surface FROM surfaces"):
            add(session_id, surface)
        for session_id, alias in db.execute("SELECT session_id, alias FROM aliases"):
            add(session_id, alias)
        for session_id, sample, when in db.execute("SELECT session_id, sample, created_at FROM findings"):
            add(session_id, sample, when)
        for session_id, found in chats.items():
            if not dates.get(session_id):
                row = db.execute("SELECT MAX(created_at) FROM entities WHERE session_id=?", (session_id,)).fetchone()
                dates[session_id] = (row and row[0]) or ""
            out.append({"art": "chat", "ref": session_id, "chat": session_id, "besitzer": owners.get(session_id),
                        "datum": dates.get(session_id, ""), "treffer": {terms[i].raw: n for i, n in sorted(found.items())}})
        for scope, etype, key, sample, when in db.execute(
                "SELECT scope_id, entity_type, norm_key, raw_sample, created_at FROM decisions"):
            found = _hits(terms, [sample])
            if found:
                owner = int(scope[len(USER):]) if scope.startswith(USER) and scope[len(USER):].isdigit() else owners.get(scope)
                out.append({"art": "entscheidung", "ref": json.dumps([scope, etype, key]), "ebene": level(scope),
                            "chat": scope if level(scope) == "session" else "", "besitzer": owner, "datum": when or "",
                            "treffer": {terms[i].raw: n for i, n in sorted(found.items())}})
    known = engine.known
    with known.lock:
        for mode, digest, findings, day in known.db.execute("SELECT mode, digest, findings, used_day FROM detections"):
            try:
                items = json.loads(findings)
            except ValueError:
                continue
            found = _hits(terms, [str(part) for item in items for part in (item[1], item[3]) if part])
            if found:
                out.append({"art": "zwischenspeicher", "ref": json.dumps([mode, digest]), "chat": "", "besitzer": None,
                            "datum": str(day), "treffer": {terms[i].raw: n for i, n in sorted(found.items())}})
    return out


def erase_hits(engine, hits: list[dict]) -> dict:
    """Deletes what `search` found ({art, ref}); returns how many of each kind went."""
    done = {"chat": 0, "entscheidung": 0, "zwischenspeicher": 0}
    votes: set[tuple[str, str]] = set()
    for hit in hits or []:
        kind, ref = hit.get("art"), hit.get("ref")
        if kind == "chat" and isinstance(ref, str) and ref:
            engine.delete_session(ref)
            done["chat"] += 1
        elif kind == "entscheidung":
            try:
                scope, etype, key = json.loads(ref)
            except (TypeError, ValueError):
                continue
            with engine.lock:
                cur = engine.store.db.execute("DELETE FROM decisions WHERE scope_id=? AND entity_type=? AND norm_key=?", (scope, etype, key))
                engine.store.commit()
            if cur.rowcount:
                done["entscheidung"] += 1
                if scope.startswith(USER):
                    votes.add((etype, key))
        elif kind == "zwischenspeicher":
            try:
                mode, digest = json.loads(ref)
            except (TypeError, ValueError):
                continue
            known = engine.known
            with known.lock:
                cur = known.db.execute("DELETE FROM detections WHERE mode=? AND digest=?", (mode, digest))
                known.db.execute("DELETE FROM detection_refs WHERE digest=?", (digest,))
                known.db.commit()
                known.recent.clear()
            if cur.rowcount:
                done["zwischenspeicher"] += 1
    _rederive(engine, votes)
    with engine.lock:
        engine.global_epoch += 1
    engine.store.event("dsgvo_deleted", **done)
    return done


def _rederive(engine, keys: set[tuple[str, str]]) -> None:
    """What the users' votes on these values add up to, worked out anew; the chats follow."""
    if not keys:
        return
    with engine.lock:
        for etype, key in sorted(keys):
            engine._follow(etype, key, "", engine._derive(etype, key))
        engine.store.commit()


def _names_user(data: str, user_id: int) -> bool:
    try:
        d = json.loads(data or "{}")
    except ValueError:
        return False
    if not isinstance(d, dict):
        return False
    for key in ("user_id", "user", "owner", "by"):
        if d.get(key) == user_id or d.get(key) == str(user_id):
            return True
    for key in ("voters", "votes_free", "votes_mask", "users"):
        value = d.get(key)
        if isinstance(value, list) and (user_id in value or str(user_id) in value):
            return True
    return False


def erase_user(engine, user_id: int) -> dict:
    """Everything of one person, as described above; returns the counts."""
    user_id = int(user_id)
    db = engine.store.db
    mine = user_scope(user_id)
    with engine.lock:
        sessions = [row[0] for row in db.execute("SELECT session_id FROM session_owners WHERE user_id=?", (user_id,))]
    for session_id in sessions:
        engine.delete_session(session_id)
    with engine.lock:
        voted = {(etype, key) for etype, key in db.execute("SELECT entity_type, norm_key FROM decisions WHERE scope_id=?", (mine,))}
        decisions = db.execute("DELETE FROM decisions WHERE scope_id=?", (mine,)).rowcount
        columns = db.execute("DELETE FROM column_rules WHERE scope_id=?", (mine,)).rowcount
        db.execute("DELETE FROM people WHERE user_id=?", (user_id,))
        engine.people.pop(user_id, None)
        like = f"%{user_id}%"
        gone = [row_id for row_id, data in db.execute("SELECT id, data FROM events WHERE data LIKE ?", (like,))
                if _names_user(data, user_id)]
        db.executemany("DELETE FROM events WHERE id=?", [(row_id,) for row_id in gone])
        engine.store.commit()
    _rederive(engine, voted)
    with engine.lock:
        engine.global_epoch += 1
    result = {"chats": len(sessions), "entscheidungen": decisions, "spaltenregeln": columns, "protokollzeilen": len(gone)}
    engine.store.event("user_erased", **result)
    return result
