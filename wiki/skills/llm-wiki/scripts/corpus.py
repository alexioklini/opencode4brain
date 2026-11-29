#!/usr/bin/env python3
"""Project corpus and PII preparation for wiki.py (stdlib only).

A corpus is a wiki without written pages: the files of a project are converted and listed,
nothing is summarised and no model is involved. A search answers with a list of files; the
agent picks which to read. It lives in the same lists (global, team, private) and takes part
in searches the same way a wiki does.

Marker: `corpus.json` in the root. The files are those of `.wiki-cache/imports/index.json`,
which `wiki.py import` maintains; `.wiki-cache/corpus/files.json` is the list derived from it.

PII preparation (both kinds): the texts an agent will read later – converted originals, text
sources, wiki pages – are announced to the PII vault service, which searches them in the
background and keeps what it found while the file is held here. Reading the file in a chat
then costs no detection. Without `~/.config/opencode/piivault.url` and `piivault.key` (or
PII_VAULT_URL / PII_VAULT_KEY) nothing is sent; everything else works the same.
"""

from __future__ import annotations

import datetime as dt
import hashlib
import json
import os
import re
import urllib.error
import urllib.parse
import urllib.request
import uuid
from pathlib import Path

MARKER = "corpus.json"
TOKEN_RE = re.compile(r"[^\W_]+", re.UNICODE)
HEADING_RE = re.compile(r"^\s{0,3}(#{1,4})\s+(.+?)\s*#*\s*$")
MAX_TEXT_BYTES = 30 * 1024 * 1024      # a text longer than this is not announced
BATCH_CHARS = 2_000_000                # per request to the service
INDEX_LINES = 2000                     # index.md lists at most this many files

INDEX_HEAD = """# Corpus Index

Files of this corpus, one per line: `- name — title`. Nothing here is a summary; read the
file itself. `python scripts/wiki.py search "<words>"` lists matching files with the path to
read, `python scripts/wiki.py files` lists all.
"""


def is_corpus(root: Path) -> bool:
    return (root / MARKER).is_file()


def load_marker(root: Path) -> dict:
    try:
        data = json.loads((root / MARKER).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        data = {}
    data.setdefault("kind", "corpus")
    data.setdefault("sources", [])
    return data


def save_marker(root: Path, data: dict) -> None:
    (root / MARKER).write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def add_source(root: Path, source: Path, mode: str) -> None:
    """Remembers a folder or file that was imported, so that `sync` can look at it again."""
    data = load_marker(root)
    entry = {"path": str(source), "mode": mode}
    if entry not in data["sources"]:
        data["sources"] = [item for item in data["sources"] if item.get("path") != str(source)] + [entry]
        save_marker(root, data)


def imports_index(root: Path) -> dict:
    path = root / ".wiki-cache" / "imports" / "index.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    return data if isinstance(data, dict) else {}


def tokens(text: str) -> list[str]:
    return [t for t in TOKEN_RE.findall(text.lower()) if len(t) > 1]


def describe(text_path: Path, fallback: str) -> tuple[str, list[str]]:
    """Title and headings of a text, read from its first lines; no model."""
    title, headings = "", []
    try:
        with text_path.open("r", encoding="utf-8", errors="replace") as handle:
            for number, line in enumerate(handle):
                if number > 400 or len(headings) >= 25:
                    break
                match = HEADING_RE.match(line) if text_path.suffix.lower() in (".md", ".markdown") else None
                if match:
                    heading = re.sub(r"[*_`]", "", match.group(2)).strip()[:120]
                    if heading:
                        headings.append(heading)
                        title = title or heading
    except OSError:
        pass
    return title or fallback, headings


def files(root: Path) -> list[dict]:
    """The files of the corpus as they are now: the newest record of each source that still
    has a text to read."""
    newest: dict[str, tuple[str, dict]] = {}
    for digest, entry in imports_index(root).items():
        source = str(entry.get("source") or "")
        if not source or not entry.get("markdown"):
            continue
        known = newest.get(source)
        if known is None or str(entry.get("imported") or "") >= str(known[1].get("imported") or ""):
            newest[source] = (digest, entry)
    out = []
    for source, (digest, entry) in sorted(newest.items(), key=lambda item: item[0].lower()):
        text = Path(entry["markdown"])
        if not text.is_file():
            continue
        original = Path(source)
        title, headings = describe(text, original.stem)
        try:
            stat = text.stat()
            modified = dt.datetime.fromtimestamp(entry.get("mtime", 0) / 1e9 if entry.get("mtime") else stat.st_mtime)
        except OSError:
            continue
        out.append({
            "name": original.name,
            "folder": original.parent.name,
            "original": source,
            "text": str(text),
            "title": title,
            "headings": headings,
            "bytes": int(entry.get("bytes") or 0),
            "text_bytes": stat.st_size,
            "modified": modified.strftime("%Y-%m-%d"),
            "kind": entry.get("kind") or "text",
            "sha256": digest,
        })
    return out


def rebuild(root: Path) -> list[dict]:
    """Writes the file list and index.md from the import records."""
    listing = files(root)
    target = root / ".wiki-cache" / "corpus"
    target.mkdir(parents=True, exist_ok=True)
    (target / "files.json").write_text(json.dumps(listing, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    lines = [INDEX_HEAD, f"{len(listing)} files, as of {dt.datetime.now():%Y-%m-%d %H:%M}.", ""]
    for entry in listing[:INDEX_LINES]:
        title = "" if entry["title"] == Path(entry["name"]).stem else f" — {entry['title']}"
        lines.append(f"- {entry['name']}{title}  (`{entry['text']}`)")
    if len(listing) > INDEX_LINES:
        lines.append(f"- … and {len(listing) - INDEX_LINES} more: use `wiki.py search` or `wiki.py files`.")
    (root / "index.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    return listing


def listing(root: Path) -> list[dict]:
    path = root / ".wiki-cache" / "corpus" / "files.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        return data if isinstance(data, list) else []
    except (OSError, ValueError):
        return rebuild(root) if is_corpus(root) else []


def search(root: Path, query: str, limit: int, wiki_name: str) -> list[dict]:
    """Files whose name, folder, title or headings carry the words of the query. The text of
    the files is not searched and nothing of it is returned: the answer is a list of files."""
    terms = tokens(query)
    rows = []
    for entry in listing(root):
        name = entry["name"].lower()
        name_tokens = set(tokens(entry["name"]))
        title_tokens = set(tokens(entry["title"]))
        other = set(tokens(entry["folder"])) | {t for heading in entry.get("headings", []) for t in tokens(heading)}
        score = 0.0
        for term in terms:
            if term in name_tokens:
                score += 3
            elif term in name:
                score += 2
            if term in title_tokens:
                score += 2
            if term in other:
                score += 1
        if score > 0 or not terms:
            rows.append({
                "wiki": str(root), "wiki_name": wiki_name, "kind": "corpus", "score": round(score, 2),
                "title": entry["name"], "path": entry["text"], "original": entry["original"],
                "folder": entry["folder"], "bytes": entry["bytes"], "updated": entry["modified"],
                "document_title": entry["title"], "type": "file", "snippet": "",
            })
    rows.sort(key=lambda row: (-row["score"], row["title"].lower()))
    return rows[:limit] if limit else rows


def prune(root: Path, reachable: list[Path]) -> list[str]:
    """Drops the records of files that are gone or were replaced by a newer state. Only below
    folders that could be read just now: a share that is offline loses nothing."""
    path = root / ".wiki-cache" / "imports" / "index.json"
    index = imports_index(root)
    newest: dict[str, str] = {}
    for digest, entry in index.items():
        source = str(entry.get("source") or "")
        if source not in newest or str(entry.get("imported") or "") >= str(index[newest[source]].get("imported") or ""):
            newest[source] = digest
    gone = []
    for digest, entry in list(index.items()):
        source = Path(str(entry.get("source") or ""))
        below = any(base == source or base in source.parents for base in reachable)
        if newest.get(str(source)) != digest or (below and not source.exists()):
            if newest.get(str(source)) == digest:
                gone.append(str(source))
            del index[digest]
    if len(index) != len(imports_index(root)):
        path.write_text(json.dumps(index, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return gone


# --------------------------------------------------------------------------
# PII vault service


def pii_config() -> tuple[str, str] | None:
    url = os.environ.get("PII_VAULT_URL", "").strip()
    key = os.environ.get("PII_VAULT_KEY", "").strip()
    base = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config") / "opencode"
    try:
        url = url or (base / "piivault.url").read_text(encoding="utf-8").strip()
        key = key or (base / "piivault.key").read_text(encoding="utf-8").strip()
    except OSError:
        pass
    return (url.rstrip("/"), key) if url and key else None


def pii_call(config: tuple[str, str], method: str, path: str, body: dict | None = None, timeout: float = 60.0) -> dict:
    request = urllib.request.Request(
        config[0] + path, data=None if body is None else json.dumps(body).encode("utf-8"), method=method,
        headers={"Authorization": "Bearer " + config[1], "Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=timeout) as response:
        return json.loads(response.read().decode("utf-8") or "{}")


def pii_state(root: Path) -> tuple[Path, dict]:
    path = root / ".wiki-cache" / "pii" / "state.json"
    try:
        state = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        state = {}
    if not state.get("id"):
        state["id"] = uuid.uuid4().hex
    state.setdefault("sent", {})
    return path, state


def readable_texts(root: Path, pages: list[tuple[str, Path]]) -> dict[str, Path]:
    """Reference -> file, for everything an agent reads from this wiki or corpus."""
    out: dict[str, Path] = {}
    for entry in files(root):
        out["file/" + entry["original"].replace("\\", "/")] = Path(entry["text"])
    for rel, path in pages:
        out["page/" + rel.replace("\\", "/")] = path
    return out


def pii_sync(root: Path, pages: list[tuple[str, Path]], say=lambda message: None) -> dict:
    """Announces what is new or changed, lets go what is gone. Never fails the caller: a
    service that is not configured or not reachable is reported and that is all."""
    config = pii_config()
    if config is None:
        return {"status": "not configured"}
    state_path, state = pii_state(root)
    prefix = f"wiki:{state['id']}/"
    wanted = readable_texts(root, pages)
    try:
        held = set(pii_call(config, "GET", "/v1/prepare/refs?prefix=" + urllib.parse.quote(prefix, safe="")).get("refs", []))
    except (OSError, ValueError, urllib.error.URLError) as error:
        return {"status": "not reachable", "error": str(error)[:200]}
    report = {"status": "ok", "held": len(wanted), "sent": 0, "released": 0, "skipped": 0, "refused": 0}
    batch: list[dict] = []
    size = 0

    def flush() -> None:
        nonlocal batch, size
        if not batch:
            return
        answer = pii_call(config, "POST", "/v1/prepare", {"items": batch}, timeout=300.0)
        report["sent"] += int(answer.get("queued", 0))
        report["refused"] += int(answer.get("refused", 0))
        for item in batch:
            state["sent"][item["ref"]] = hashlib.sha1(item["text"].encode("utf-8", "surrogatepass")).hexdigest()
        batch, size = [], 0

    try:
        for name, path in wanted.items():
            ref = prefix + name
            try:
                if path.stat().st_size > MAX_TEXT_BYTES:
                    report["skipped"] += 1
                    continue
                text = path.read_text(encoding="utf-8", errors="replace")
            except OSError:
                report["skipped"] += 1
                continue
            if not text.strip():
                continue
            mark = hashlib.sha1(text.encode("utf-8", "surrogatepass")).hexdigest()
            if ref in held and state["sent"].get(ref) == mark:
                continue
            if size + len(text) > BATCH_CHARS:
                flush()
            batch.append({"ref": ref, "text": text})
            size += len(text)
            say(f"pii: {name}")
        flush()
        gone = sorted(ref for ref in held | set(state["sent"]) if ref.startswith(prefix) and ref[len(prefix):] not in wanted)
        for offset in range(0, len(gone), 200):
            report["released"] += int(pii_call(config, "POST", "/v1/prepare/release", {"refs": gone[offset:offset + 200]}).get("released", 0))
        for ref in gone:
            state["sent"].pop(ref, None)
    except (OSError, ValueError, urllib.error.URLError) as error:
        report.update(status="interrupted", error=str(error)[:200])
    state_path.parent.mkdir(parents=True, exist_ok=True)
    state_path.write_text(json.dumps(state, ensure_ascii=False) + "\n", encoding="utf-8")
    return report


def pii_release(root: Path) -> dict:
    """Lets go everything this wiki or corpus announced (before it is deleted or unregistered)."""
    config = pii_config()
    state_path, state = pii_state(root)
    if config is None:
        return {"status": "not configured"}
    try:
        released = pii_call(config, "POST", "/v1/prepare/release", {"prefix": f"wiki:{state['id']}/"}).get("released", 0)
    except (OSError, ValueError, urllib.error.URLError) as error:
        return {"status": "not reachable", "error": str(error)[:200]}
    state["sent"] = {}
    state_path.parent.mkdir(parents=True, exist_ok=True)
    state_path.write_text(json.dumps(state, ensure_ascii=False) + "\n", encoding="utf-8")
    return {"status": "ok", "released": released}
