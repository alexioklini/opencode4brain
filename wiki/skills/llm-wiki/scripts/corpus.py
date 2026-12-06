#!/usr/bin/env python3
"""File layer of a collection and PII preparation for wiki.py (stdlib only).

Every collection has a file layer: the files of its sources are converted and listed, nothing
is summarised and no model is involved. Summary pages (written by the agent) are optional.

Marker: `collection.json` in the storage location, with the sources and their filters and the
choice of what gets a summary. `corpus.json` (the earlier corpus marker) is read the same way.
The files are those of `.wiki-cache/imports/index.json`, which `wiki.py` maintains;
`.wiki-cache/corpus/files.json` is the list derived from it and `files.md` its readable form.

PII preparation: the texts an agent will read later – converted originals, text sources,
pages – are announced to the PII vault service, which searches them in the background and keeps
what it found while the file is held here. Reading the file in a chat then costs no detection.
Without `~/.config/opencode/piivault.url` and `piivault.key` (or PII_VAULT_URL / PII_VAULT_KEY)
nothing is sent; everything else works the same.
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

MARKER = "collection.json"
LEGACY_MARKER = "corpus.json"
TYPE_MODES = ("all", "only", "except")
TOKEN_RE = re.compile(r"[^\W_]+", re.UNICODE)
HEADING_RE = re.compile(r"^\s{0,3}(#{1,4})\s+(.+?)\s*#*\s*$")
MAX_TEXT_BYTES = 30 * 1024 * 1024      # a text longer than this is not announced
BATCH_CHARS = 2_000_000                # per request to the service
INDEX_LINES = 2000                     # files.md lists at most this many files
RESEND_AFTER = 3600                    # a text the service does not hold yet is sent again after this

FILES_HEAD = """# Files

Files of this collection, one per line: `- name — title  (folder, changed)`. Nothing here is a
summary. `wiki.py search "<words>"` or `wiki.py files` name the text to read (`Text:`).
"""

# wiki.py sets this to its kind table (extension -> pdf, word, excel, ppt, mail, text, image, code).
FILE_KIND = lambda path: "text"  # noqa: E731


def is_corpus(root: Path) -> bool:
    """A collection still marked the earlier way (`corpus.json`)."""
    return (root / LEGACY_MARKER).is_file() and not (root / MARKER).is_file()


def has_marker(root: Path) -> bool:
    return (root / MARKER).is_file() or (root / LEGACY_MARKER).is_file()


def _size(value) -> float | int:
    try:
        number = float(value)
    except (TypeError, ValueError):
        number = 50.0
    return int(number) if number.is_integer() else number


def normalize_source(item) -> dict | None:
    """One source with all its fields; earlier records (`mode`, no filters) included."""
    if not isinstance(item, dict) or not item.get("path"):
        return None
    types = item.get("types") if isinstance(item.get("types"), dict) else {}
    mode = str(types.get("mode") or "all").lower()
    mode = mode if mode in TYPE_MODES else "all"
    kinds = [str(kind) for kind in types.get("kinds") or [] if kind] if mode != "all" else []
    return {
        "path": str(item["path"]),
        "file": bool(item.get("file")),
        "recursive": item.get("recursive") is not False,
        "exclude": [str(entry) for entry in item.get("exclude") or [] if entry],
        "types": {"mode": mode, "kinds": kinds},
        "max_size": _size(item.get("max_size", 50)),
    }


def load_marker(root: Path) -> dict:
    data = None
    for name in (MARKER, LEGACY_MARKER):
        try:
            data = json.loads((root / name).read_text(encoding="utf-8"))
            break
        except (OSError, ValueError):
            continue
    data = data if isinstance(data, dict) else {}
    out = {key: value for key, value in data.items() if key not in ("kind", "version", "sources", "summaries")}
    out = {"kind": "collection", "version": 1, **out}
    out["sources"] = [source for source in map(normalize_source, data.get("sources") or []) if source]
    summaries = data.get("summaries") if isinstance(data.get("summaries"), dict) else {}
    out["summaries"] = {
        "kinds": [str(kind) for kind in summaries.get("kinds") or [] if kind],
        "files": [str(file) for file in summaries.get("files") or [] if file],
    }
    return out


def save_marker(root: Path, data: dict) -> None:
    write_json(root / MARKER, data, indent=2)


def write_json(path: Path, data, indent: int | None = None) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    write_text(path, json.dumps(data, ensure_ascii=False, indent=indent) + "\n")


def write_text(path: Path, text: str) -> None:
    """Whole or not at all; a temporary name of its own, so two writers never share one."""
    temp = path.with_name(f"{path.name}.{os.getpid()}.{uuid.uuid4().hex[:8]}.tmp")
    try:
        temp.write_text(text, encoding="utf-8")
        os.replace(temp, path)
    finally:
        try:
            temp.unlink()
        except OSError:
            pass


def add_source(root: Path, source: dict) -> dict:
    """Remembers a source (folder or file) with its filters, so that `sync` looks at it again."""
    data = load_marker(root)
    entry = normalize_source(source)
    data["sources"] = [item for item in data["sources"] if item["path"] != entry["path"]] + [entry]
    save_marker(root, data)
    return entry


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
            "modified": dt.datetime.fromtimestamp(mtime / 1e9).isoformat(timespec="seconds"),
            "kind": FILE_KIND(source),
            "conversion": entry.get("kind") or "text",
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
    """The sources with their filters, how many listed files and files without text lie below
    each, and whether it can be reached just now."""
    listed = [Path(row.get("original") or "") for row in listing(root)]
    without = [Path(row["original"]) for row in unreadable(root)]
    out = []
    for item in load_marker(root).get("sources", []):
        path = Path(item["path"])
        try:
            reachable = path.exists()
        except OSError:
            reachable = False
        out.append({
            **item,
            "reachable": reachable,
            "files": sum(1 for f in listed if below(path, f)),
            "unreadable": sum(1 for f in without if below(path, f)),
        })
    return out


def rebuild(root: Path) -> list[dict]:
    """Writes the file list (`.wiki-cache/corpus/files.json` and `files.md`) from the import records."""
    path = root / ".wiki-cache" / "corpus" / "files.json"
    try:
        previous = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        previous = []
    listing = files(root, previous if isinstance(previous, list) else [])
    write_json(path, listing, indent=1)
    listing = [located(root, entry) for entry in listing]
    lines = [FILES_HEAD, f"{len(listing)} files, as of {dt.datetime.now():%Y-%m-%d %H:%M}.", ""]
    for entry in listing[:INDEX_LINES]:
        title = "" if entry["title"] == Path(entry["name"]).stem else f" — {entry['title']}"
        lines.append(f"- {entry['name']}{title}  ({entry['folder']}, {str(entry['modified'])[:10]})")
    missing = unreadable(root)
    if missing:
        lines += ["", f"{len(missing)} more files gave no text (scans while OCR is off, or broken files); "
                      "`wiki.py files --unreadable` lists them."]
    if len(listing) > INDEX_LINES:
        lines.append(f"- … and {len(listing) - INDEX_LINES} more: use `wiki.py search` or `wiki.py files`.")
    write_text(root / "files.md", "\n".join(lines) + "\n")
    return listing


def located(root: Path, entry: dict) -> dict:
    """A row with the full path of its text: the list keeps texts below the corpus relative to
    it, so that it holds for every user of a share."""
    text = Path(entry["text"])
    return entry if text.is_absolute() else dict(entry, text=str(root / text))


def stored_count(root: Path) -> int:
    """How many files the stored list holds; reads nothing else (for quick overviews)."""
    try:
        data = json.loads((root / ".wiki-cache" / "corpus" / "files.json").read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return 0
    return len(data) if isinstance(data, list) else 0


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
                "wiki": str(root), "wiki_name": wiki_name, "kind": "file", "score": round(score, 2),
                "title": entry["name"], "path": entry["text"], "original": entry["original"],
                "folder": entry["folder"], "bytes": entry["bytes"], "updated": entry["modified"],
                "document_title": entry["title"], "type": "file", "snippet": "",
            })
    rows.sort(key=lambda row: (-row["score"], row["title"].lower()))
    return rows[:limit] if limit else rows


def prune(root: Path, reachable: list[Path], dropped: list[Path] = (), kept: set[str] | None = None,
          protected: list[Path] = (), protect=None) -> list[str]:
    """Drops the files that are gone or no longer taken in, and the records no file carries any
    more (the earlier state of a file that changed).

    Only below the sources in `reachable` that could be read just now: a share that is offline
    loses nothing. With `kept` (the files the last run took in, filters applied) a file below
    them that is not in it goes; without, a file that no longer exists. Everything below
    `dropped` goes, whether it exists or not. Nothing below `protected` (sources offline just now)
    goes, nor a file `protect(path)` says another source takes in."""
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
            if any(below(base, path) for base in protected) or (protect is not None and protect(source)):
                continue
            if any(below(base, path) for base in dropped) or (
                    any(below(base, path) for base in reachable)
                    and (source not in kept if kept is not None else not path.exists())):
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
