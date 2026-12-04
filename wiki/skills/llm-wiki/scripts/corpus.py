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
import shutil
import time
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
RESEND_AFTER = 3600                    # a text the service does not hold yet is sent again after this

INDEX_HEAD = """# Corpus Index

Files of this corpus, one per line: `- name — title  (folder, changed)`. Nothing here is a
summary; read the file itself. `python scripts/wiki.py search "<words>"` lists matching files
with the path to read (`Text:`), `python scripts/wiki.py files` lists all.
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
    write_json(root / MARKER, data, indent=2)


def write_json(path: Path, data, indent: int | None = None) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_name(path.name + ".tmp")
    temp.write_text(json.dumps(data, ensure_ascii=False, indent=indent) + "\n", encoding="utf-8")
    os.replace(temp, path)


def add_source(root: Path, source: Path, mode: str, max_size: float = 50.0) -> None:
    """Remembers a folder or file that was imported, so that `sync` can look at it again."""
    data = load_marker(root)
    entry = {"path": str(source), "mode": mode, "max_size": max_size, "file": source.is_file()}
    if entry not in data["sources"]:
        data["sources"] = [item for item in data["sources"] if item.get("path") != str(source)] + [entry]
        save_marker(root, data)


def drop_source(root: Path, source: Path) -> bool:
    data = load_marker(root)
    kept = [item for item in data["sources"] if item.get("path") != str(source)]
    if len(kept) == len(data["sources"]):
        return False
    data["sources"] = kept
    save_marker(root, data)
    return True


def below(base: Path, path: Path) -> bool:
    return base == path or base in path.parents


def local_text(root: Path, markdown: str) -> Path:
    """The converted text as this user reaches it. The records keep the path as the one who
    imported saw it; on a share another user has the same folder under another drive or mount."""
    path = Path(markdown)
    if path.is_file():
        return path
    parts = markdown.replace("\\", "/").split("/")
    if ".wiki-cache" in parts:
        moved = root.joinpath(*parts[parts.index(".wiki-cache"):])
        if moved.is_file():
            return moved
    return path


def text_of(root: Path, entry: dict, source: str) -> Path:
    """What an agent reads for a file: a text file where it lies, everything else as converted."""
    text = local_text(root, str(entry["markdown"]))
    if (entry.get("kind") or "text") == "text" and not below(root, text):
        return Path(source)
    if not text.is_file() and text.parent.parts[-2:] == (".opencode", "files"):
        # A version the office-files skill keeps beside the original: on a share it is found
        # from where this user reaches the original.
        beside = Path(source).parent / ".opencode" / "files" / text.name
        if beside.is_file():
            return beside
    return text


def imports_index(root: Path) -> dict:
    path = root / ".wiki-cache" / "imports" / "index.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}
    return data if isinstance(data, dict) else {}


def tokens(text: str) -> list[str]:
    return [t for t in TOKEN_RE.findall(text.lower()) if len(t) > 1]


def describe(text_path: Path, fallback: str, converted: bool = False) -> tuple[str, list[str]]:
    """Title and headings of a text, read from its first lines; no model. A converted
    document without headings is called by its first line, which is usually its title."""
    title, first, headings = "", "", []
    try:
        with text_path.open("r", encoding="utf-8", errors="replace") as handle:
            for number, line in enumerate(handle):
                if number > 400 or len(headings) >= 25:
                    break
                if converted and not first:
                    plain = re.sub(r"\s+", " ", re.sub(r"[*_`#|>]", "", line)).strip()
                    if len(plain) > 3 and any(char.isalpha() for char in plain):
                        first = plain[:120]
                match = HEADING_RE.match(line) if text_path.suffix.lower() in (".md", ".markdown") else None
                if match:
                    heading = re.sub(r"[*_`]", "", match.group(2)).strip()[:120]
                    if heading:
                        headings.append(heading)
                        title = title or heading
    except OSError:
        pass
    return title or first or fallback, headings


def entry_paths(entry: dict) -> dict:
    """The files that carry the content of an import record: path -> [size, mtime_ns] or None.
    Records written before `seen` existed name one file, their `source`."""
    seen = entry.get("seen")
    if isinstance(seen, dict):
        return seen
    return {str(entry["source"]): None} if entry.get("source") else {}


def files(root: Path, previous: list[dict] = ()) -> list[dict]:
    """The files of the corpus as they are now: every file an import record names that has a
    text to read. Two files with the same content are two rows. A file that cannot be reached
    just now (its share is offline) keeps the row it had in `previous`."""
    before = {row.get("original"): row for row in previous if isinstance(row, dict)}
    newest: dict[str, tuple[str, dict, object]] = {}
    for digest, entry in imports_index(root).items():
        if not isinstance(entry, dict) or not entry.get("markdown"):
            continue
        for source, stat in entry_paths(entry).items():
            known = newest.get(source)
            if known is None or str(entry.get("imported") or "") >= str(known[1].get("imported") or ""):
                newest[source] = (digest, entry, stat)
    out = []
    for source, (digest, entry, stat) in sorted(newest.items(), key=lambda item: (Path(item[0]).name.lower(), item[0].lower())):
        original = Path(source)
        text = text_of(root, entry, source)
        try:
            text_stat = text.stat()
        except OSError:
            if source in before:
                out.append(before[source])
            continue
        size, mtime = (stat if isinstance(stat, list) and len(stat) == 2 else (None, None))
        if not mtime:
            try:
                original_stat = original.stat()
                size, mtime = original_stat.st_size, original_stat.st_mtime_ns
            except OSError:
                size, mtime = text_stat.st_size, text_stat.st_mtime_ns
        title, headings = describe(text, original.stem, (entry.get("kind") or "text") != "text")
        out.append({
            "name": original.name,
            "folder": original.parent.name,
            "original": source,
            "text": text.relative_to(root).as_posix() if below(root, text) else str(text),
            "title": title,
            "headings": headings,
            "bytes": int(size or 0),
            "text_bytes": text_stat.st_size,
            "modified": dt.datetime.fromtimestamp(mtime / 1e9).strftime("%Y-%m-%d"),
            "kind": entry.get("kind") or "text",
            "sha256": digest,
        })
    return out


def reason(error: str) -> str:
    """A fixed code for why a file gave no text, for a surface that says it in its own words:
    scan (OCR is off), ocr (OCR ran and found nothing), reader (a reader is missing for this
    format), empty (the conversion gave nothing), error (anything else)."""
    text = (error or "").lower()
    if "ocr is switched off" in text or "ocr.mode = reject" in text or "scanned pdf" in text:
        return "scan"
    if "ocr" in text:
        return "ocr"
    if "not installed" in text or "no reader" in text or "python-env" in text or "office-files" in text \
            or "cannot read" in text or "not supported" in text:
        return "reader"
    if not text or text == "no text" or "produced no text" in text:
        return "empty"
    return "error"


def unreadable(root: Path) -> list[dict]:
    """Files that were taken in but gave no text (a scan while OCR is off, a broken file)."""
    out = []
    for entry in imports_index(root).values():
        if isinstance(entry, dict) and not entry.get("markdown"):
            for source in entry_paths(entry):
                error = str(entry.get("error") or "no text")
                out.append({"original": source, "error": error, "reason": reason(error)})
    return sorted(out, key=lambda row: row["original"].lower())


def source_folders(root: Path) -> list[dict]:
    """The folders (or single files) the corpus took in, with how many listed files and files
    without text lie below each and whether it can be reached just now."""
    listed = [Path(row.get("original") or "") for row in listing(root)]
    without = [Path(row["original"]) for row in unreadable(root)]
    out = []
    for item in load_marker(root).get("sources", []):
        path = Path(str(item.get("path") or ""))
        if not str(path):
            continue
        try:
            reachable = path.exists()
        except OSError:
            reachable = False
        out.append({
            "path": str(path),
            "file": bool(item.get("file")),
            "max_size": item.get("max_size", 50.0),
            "reachable": reachable,
            "files": sum(1 for f in listed if f == path or below(path, f)),
            "unreadable": sum(1 for f in without if f == path or below(path, f)),
        })
    return out


def rebuild(root: Path) -> list[dict]:
    """Writes the file list and index.md from the import records."""
    path = root / ".wiki-cache" / "corpus" / "files.json"
    try:
        previous = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        previous = []
    listing = files(root, previous if isinstance(previous, list) else [])
    write_json(path, listing, indent=1)
    listing = [located(root, entry) for entry in listing]
    lines = [INDEX_HEAD, f"{len(listing)} files, as of {dt.datetime.now():%Y-%m-%d %H:%M}.", ""]
    for entry in listing[:INDEX_LINES]:
        title = "" if entry["title"] == Path(entry["name"]).stem else f" — {entry['title']}"
        lines.append(f"- {entry['name']}{title}  ({entry['folder']}, {entry['modified']})")
    missing = unreadable(root)
    if missing:
        lines += ["", f"{len(missing)} more files gave no text (scans while OCR is off, or broken files); "
                      "`wiki.py files --unreadable` lists them."]
    if len(listing) > INDEX_LINES:
        lines.append(f"- … and {len(listing) - INDEX_LINES} more: use `wiki.py search` or `wiki.py files`.")
    temp = root / "index.md.tmp"
    temp.write_text("\n".join(lines) + "\n", encoding="utf-8")
    os.replace(temp, root / "index.md")
    return listing


def located(root: Path, entry: dict) -> dict:
    """A row with the full path of its text: the list keeps texts below the corpus relative to
    it, so that it holds for every user of a share."""
    text = Path(entry["text"])
    return entry if text.is_absolute() else dict(entry, text=str(root / text))


def listing(root: Path) -> list[dict]:
    """The file list; never writes (a reader of a central corpus may not)."""
    path = root / ".wiki-cache" / "corpus" / "files.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        rows = data if isinstance(data, list) else []
    except (OSError, ValueError):
        rows = files(root)
    return [located(root, entry) for entry in rows if isinstance(entry, dict) and entry.get("text")]


def search(root: Path, query: str, limit: int, wiki_name: str) -> list[dict]:
    """Files whose name, folder, title or headings carry the words of the query. The text of
    the files is not searched and nothing of it is returned: the answer is a list of files."""
    terms = tokens(query)
    rows = []
    for entry in listing(root):
        name = entry["name"].lower()
        name_tokens = set(tokens(entry["name"]))
        title_tokens = set(tokens(entry["title"])) - name_tokens  # a title that only repeats the name adds nothing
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


def prune(root: Path, reachable: list[Path], dropped: list[Path] = ()) -> list[str]:
    """Drops the files that are gone, and the records no file carries any more (the earlier
    state of a file that changed). Only below folders that could be read just now: a share
    that is offline loses nothing. Everything below `dropped` goes, whether it exists or not."""
    index = imports_index(root)
    gone: list[str] = []
    orphaned: list[str] = []
    changed = False
    for digest, entry in list(index.items()):
        if not isinstance(entry, dict):
            continue
        paths = dict(entry_paths(entry))
        for source in list(paths):
            path = Path(source)
            if any(below(base, path) for base in dropped) or (
                    any(below(base, path) for base in reachable) and not path.exists()):
                del paths[source]
                gone.append(source)
        if not paths:
            if entry.get("markdown"):
                orphaned.append(str(entry["markdown"]))
            del index[digest]
            changed = True
        elif paths != entry_paths(entry):
            entry["seen"] = paths
            if entry.get("source") not in paths:
                entry["source"] = next(iter(paths))
            markdown = entry.get("markdown")
            if markdown and (entry.get("kind") or "text") == "text" and markdown not in paths and not below(root, Path(markdown)):
                entry["markdown"] = entry["source"]  # a text file is its own text
            changed = True
    if changed:
        write_json(root / ".wiki-cache" / "imports" / "index.json", index, indent=2)
        used = {str(entry.get("markdown")) for entry in index.values() if isinstance(entry, dict)}
        parsed = root / ".wiki-cache" / "parsed"
        for markdown in orphaned:
            text = local_text(root, markdown)
            if markdown in used or text.parent != parsed:
                continue
            # The converted text of a file that is gone, and a mail's attachments beside it.
            text.unlink(missing_ok=True)
            shutil.rmtree(text.with_suffix(""), ignore_errors=True)
    return sorted(set(gone))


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


def pii_call(config: tuple[str, str], method: str, path: str, body: dict | None = None, timeout: float = 30.0) -> dict:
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
    if not isinstance(state.get("sent"), dict):
        state["sent"] = {}
    return path, state


def mark_of(text: str) -> str:
    return hashlib.sha1(text.encode("utf-8", "surrogatepass")).hexdigest()


def readable_texts(root: Path, pages: list[tuple[str, Path]]) -> dict[str, Path]:
    """Reference -> file, for everything an agent reads from this wiki or corpus."""
    out: dict[str, Path] = {}
    for entry in files(root):
        out["file/" + entry["original"].replace("\\", "/")] = Path(located(root, entry)["text"])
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
        held = set(pii_call(config, "GET", "/v1/prepare/refs?prefix=" + urllib.parse.quote(prefix, safe=""),
                            timeout=10.0).get("refs", []))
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
        if not answer.get("refused"):
            # The service does not say which text it turned down: such a batch goes again next time.
            for item in batch:
                state["sent"][item["ref"]] = {"mark": mark_of(item["text"]), "at": int(time.time())}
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
            sent = state["sent"].get(ref)
            sent = sent if isinstance(sent, dict) else {}
            if sent.get("mark") == mark_of(text) and (ref in held or time.time() - int(sent.get("at") or 0) < RESEND_AFTER):
                # Held, or sent a moment ago and still waiting for its turn at the service.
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
    try:
        write_json(state_path, state)
    except OSError as error:
        report.setdefault("error", str(error)[:200])
    return report


def pii_release(root: Path) -> dict:
    """Lets go everything this wiki or corpus announced (before it is deleted or unregistered)."""
    config = pii_config()
    if config is None:
        return {"status": "not configured"}
    if not (root / ".wiki-cache" / "pii" / "state.json").is_file():
        return {"status": "ok", "released": 0}
    state_path, state = pii_state(root)
    try:
        released = pii_call(config, "POST", "/v1/prepare/release", {"prefix": f"wiki:{state['id']}/"}).get("released", 0)
    except (OSError, ValueError, urllib.error.URLError) as error:
        return {"status": "not reachable", "error": str(error)[:200]}
    state["sent"] = {}
    try:
        write_json(state_path, state)
    except OSError:
        pass
    return {"status": "ok", "released": released}
