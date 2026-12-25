#!/usr/bin/env python3
"""The Markdown version of a PDF, Office or Outlook file: look first, convert only if needed.

    <python of the office environment> doc2md.py <file> [<file> ...] [--force] [--json]

Prints one line per file: the path of the Markdown version to read. Nothing else goes to
stdout, so no content of the document passes through the shell; notes and errors go to stderr.

Where a version lies, in this order:
  1. The file belongs to a wiki or corpus (llm-wiki skill) that already holds its text:
     that path is printed, nothing is written.
  2. `<folder of the file>/.opencode/files/<name without extension>.<sha256[:8]>.md`
     Outlook attachments lie beside it in the folder `<name>.<sha256[:8]>/`.
  3. The folder cannot be written (read-only share, medium): the same name below
     `~/.cache/opencode4brain/files/<id of the folder>/`.

The checksum of the original is part of the name: a version whose checksum fits no original of
its folder any more is stale. Every call tidies the one store it works in: stale versions and
versions without an original are removed, an emptied store folder too.

`index.json` in each store remembers size, change time and checksum of the originals, so that
an unchanged file is not read again just to know its checksum.

Formats: .pdf .docx .docm .xlsx .xlsm .xls .pptx .pptm .epub (markitdown), .msg (extract-msg), .eml,
.rtf (striprtf), .odt .ods .odp (read directly), .doc (macOS only, through textutil). Text, data and
code files are their own text: their path is printed unchanged. Scans (.tif .jpg .png .heic, and the
pages of a PDF that hold only a picture) go through the text recognition of the plugin opencode-uebersetzungen
on this computer (or the company's own server); without it a scan gives no text and is reported as such.

Exit codes: 0 ok · 2 file missing or conversion failed · 3 libraries missing (run this with
the Python of the office environment) · 4 format not supported · 7 no text in the file (scan).

The wiki scripts import this file for `lookup`, `in_store` and `cleanup`, with any Python
from 3.10 on: nothing but the standard library is imported at the top.
"""

from __future__ import annotations

import argparse
import contextlib
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import time
from pathlib import Path

STORE = (".opencode", "files")
INDEX = "index.json"
VERSION_RE = re.compile(r"^(?P<stem>.+)\.(?P<digest>[0-9a-f]{8})$")

PICTURES = {".tif", ".tiff", ".jpg", ".jpeg", ".png", ".heic", ".bmp"}
MAX_SCAN_PAGES = 150
MARKITDOWN = {".pdf", ".docx", ".docm", ".xlsx", ".xlsm", ".xls", ".pptx", ".pptm", ".epub"}
MAILS = {".msg", ".eml"}
OWN = {".msg", ".eml", ".rtf", ".odt", ".ods", ".odp", ".doc"}
CONVERTIBLE = MARKITDOWN | OWN | PICTURES
UNSUPPORTED = {
    ".ppt": "the old binary PowerPoint format; save it as .pptx first",
    ".dot": "an old binary Word template; save it as .docx first",
}
NO_TEXT = "no text in the file (a scan, and the text recognition found nothing or is not set up)"


class Failure(Exception):
    def __init__(self, message: str, code: int = 2) -> None:
        super().__init__(message)
        self.code = code


# --------------------------------------------------------------------------
# The store: where versions lie and what is known about the originals. Everything that reads
# or writes index.json is in this block, so that the lists can move to a database later.


def fallback_root() -> Path:
    override = os.environ.get("OPENCODE4BRAIN_FILES")
    if override:
        return Path(override).expanduser()
    cache = os.environ.get("XDG_CACHE_HOME")
    return (Path(cache) if cache else Path.home() / ".cache") / "opencode4brain" / "files"


def primary_store(folder: Path) -> Path:
    return folder.joinpath(*STORE)


def fallback_store(folder: Path) -> Path:
    key = hashlib.sha256(os.path.normcase(str(folder)).encode("utf-8")).hexdigest()[:16]
    return fallback_root() / key


def stores(folder: Path) -> list[Path]:
    return [primary_store(folder), fallback_store(folder)]


def in_store(path: Path) -> bool:
    """True for a version this script wrote (as opposed to one in a wiki's own cache)."""
    parent = Path(path).parent
    return parent.parts[-2:] == STORE or parent.parent == fallback_root()


def load_index(store: Path) -> dict:
    try:
        data = json.loads((store / INDEX).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        data = {}
    if not isinstance(data, dict) or not isinstance(data.get("files"), dict):
        data = {"files": {}}
    return data


def save_index(store: Path, index: dict) -> None:
    """Best effort: without the index a checksum is computed again, nothing else."""
    try:
        temp = store / (INDEX + ".tmp")
        temp.write_text(json.dumps(index, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        os.replace(temp, store / INDEX)
    except OSError:
        pass


def file_sha256(path: Path, chunk_size: int = 1024 * 1024) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(chunk_size), b""):
            digest.update(chunk)
    return digest.hexdigest()


def checksum(source: Path, index: dict | None = None) -> str:
    """sha256 of the original; taken from the index while size and change time are the same."""
    stat = source.stat()
    known = (index or {}).get("files", {}).get(source.name)
    if isinstance(known, list) and len(known) == 3 and known[:2] == [stat.st_size, stat.st_mtime_ns]:
        return str(known[2])
    digest = file_sha256(source)
    if index is not None:
        index["files"][source.name] = [stat.st_size, stat.st_mtime_ns, digest]
        index["changed"] = True
    return digest


def version_name(source: Path, digest: str) -> str:
    return f"{source.stem}.{digest[:8]}.md"


def lookup(source: Path, digest: str | None = None) -> Path | None:
    """The valid version of `source` in its store, if there is one. Never writes."""
    source = Path(source)
    for store in stores(source.parent):
        try:
            if not store.is_dir():
                continue
            name = version_name(source, digest or checksum(source, load_index(store)))
            candidate = store / name
            if candidate.is_file() and candidate.stat().st_size > 0:
                return candidate
        except OSError:
            continue
    return None


def writable_store(folder: Path) -> Path:
    """`.opencode/files` beside the original, or the fallback below the user's cache."""
    for store in stores(folder):
        try:
            store.mkdir(parents=True, exist_ok=True)
            probe = store / f".write-test-{os.getpid()}"
            probe.write_bytes(b"")
            probe.unlink()
            return store
        except OSError:
            continue
    raise Failure(f"neither {primary_store(folder)} nor {fallback_store(folder)} can be written")


def cleanup(store: Path, folder: Path | None = None, index: dict | None = None) -> list[str]:
    """Removes the versions of `store` whose original is gone or has changed, and the store
    itself once it is empty. `folder` is where the originals lie; a fallback store names it in
    its index. A folder that cannot be reached just now loses nothing."""
    store = Path(store)
    index = index if index is not None else load_index(store)
    if folder is None:
        folder = store.parent.parent if store.parts[-2:] == STORE else Path(index.get("folder") or "")
    removed: list[str] = []
    try:
        if not str(folder) or not folder.is_dir() or not store.is_dir():
            return removed
        originals: dict[str, list[Path]] = {}
        present = set()
        with os.scandir(folder) as entries:
            for entry in entries:
                if entry.is_file():
                    present.add(entry.name)
                    originals.setdefault(Path(entry.name).stem, []).append(Path(entry.path))
        for item in sorted(store.iterdir()):
            name = item.name
            if item.is_dir():
                base = name
            elif name.endswith(".md"):
                base = name[:-3]
            elif name.endswith(".md.ocr") or name.endswith(".md.part"):
                base = name.rsplit(".md.", 1)[0]
            else:
                continue
            match = VERSION_RE.match(base)
            if not match:
                continue  # not one of ours
            # what excel.py worked out (»kredite.werte.<digest>.md«): kept for a day – tidied at once it
            # was gone before the model could read it when both programs ran together
            if match["stem"].endswith(".werte") and time.time() - item.stat().st_mtime < 86400:
                continue
            alive = False
            for original in originals.get(match["stem"], []):
                try:
                    alive = alive or checksum(original, index)[:8] == match["digest"]
                except OSError:
                    alive = True  # cannot be read just now: keep what belongs to it
            if not alive:
                if item.is_dir():
                    shutil.rmtree(item, ignore_errors=True)
                else:
                    item.unlink(missing_ok=True)
                removed.append(name)
        gone = [name for name in index["files"] if name not in present]
        for name in gone:
            del index["files"][name]
        if gone or removed:
            index["changed"] = True
        if not any(item.name not in (INDEX, INDEX + ".tmp") for item in store.iterdir()):
            shutil.rmtree(store, ignore_errors=True)
            index.pop("changed", None)
            if store.parts[-2:] == STORE:
                with contextlib.suppress(OSError):
                    store.parent.rmdir()  # .opencode, only when nothing else is in it
    except OSError:
        pass
    return removed


def flush(store: Path, index: dict) -> None:
    if index.pop("changed", False) and store.is_dir():
        save_index(store, index)


# --------------------------------------------------------------------------
# Wikis and corpora: one version per original


def config_dir() -> Path:
    base = os.environ.get("XDG_CONFIG_HOME")
    return (Path(base) if base else Path.home() / ".config") / "opencode"


def wiki_version(source: Path, digest: str) -> Path | None:
    """The text a wiki or corpus already holds for this file in its current state."""
    scripts = config_dir() / "skills" / "llm-wiki" / "scripts"
    if not (scripts / "wiki.py").is_file():
        return None
    try:
        if str(scripts) not in sys.path:
            sys.path.insert(0, str(scripts))
        with contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()):
            import wiki  # the llm-wiki skill's script
            registry = wiki.load_registry()
            roots = [Path(str(entry.get("path") or "")).expanduser() for entry in registry.get("wikis", {}).values()
                     if isinstance(entry, dict) and entry.get("path")]
            for root in roots:
                text = wiki.text_version(wiki.text_versions(root), str(source))
                if not text:
                    continue
                path = Path(text)
                if path.name == version_name(source, digest) and path.is_file() and path.stat().st_size > 0:
                    return path
    except (Exception, SystemExit):
        return None
    return None


# --------------------------------------------------------------------------
# Conversion


def need(module: str):
    try:
        return __import__(module, fromlist=["_"])
    except ImportError as error:
        raise Failure(f"{error}. Run this script with the Python of the office environment "
                      "(the office-files skill names it); do not install anything.", 3)


_markitdown = None


def markitdown_text(path: Path) -> str:
    global _markitdown
    if _markitdown is None:
        import warnings
        warnings.filterwarnings("ignore")
        _markitdown = need("markitdown").MarkItDown(enable_plugins=False)
    try:
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            return _markitdown.convert(str(path)).text_content or ""
    except Exception as error:  # the library raises its own kinds
        raise Failure(f"markitdown could not read {path.name}: {str(error).strip().splitlines()[0][:300]}")


def table(rows: list[list[str]]) -> str:
    rows = [[str(cell).replace("|", "\\|").replace("\n", " ").strip() for cell in row] for row in rows]
    rows = [row for row in rows if any(row)]
    if not rows:
        return ""
    width = max(len(row) for row in rows)
    rows = [row + [""] * (width - len(row)) for row in rows]
    lines = ["| " + " | ".join(rows[0]) + " |", "|" + " --- |" * width]
    lines += ["| " + " | ".join(row) + " |" for row in rows[1:]]
    return "\n".join(lines)


def opendocument_text(path: Path) -> str:
    """Text documents, spreadsheets and presentations of LibreOffice: content.xml of the
    archive, read with the standard library."""
    import zipfile
    from xml.etree import ElementTree

    with zipfile.ZipFile(path) as archive:
        body = ElementTree.fromstring(archive.read("content.xml"))
    out: list[str] = []
    local = lambda element: element.tag.rsplit("}", 1)[-1]
    attribute = lambda element, name: next((v for k, v in element.attrib.items() if k.rsplit("}", 1)[-1] == name), "")

    def inline(element) -> str:
        parts = [element.text or ""]
        for child in element:
            name = local(child)
            if name == "s":
                parts.append(" " * int(attribute(child, "c") or 1))
            elif name == "tab":
                parts.append("\t")
            elif name == "line-break":
                parts.append("\n")
            elif name not in ("annotation", "note"):
                parts.append(inline(child))
            parts.append(child.tail or "")
        return "".join(parts)

    def cells(row) -> list[str]:
        values: list[str] = []
        for cell in row:
            if local(cell) not in ("table-cell", "covered-table-cell"):
                continue
            value = " ".join(inline(p) for p in cell.iter() if local(p) in ("p", "h")).strip()
            repeat = int(attribute(cell, "number-columns-repeated") or 1)
            values.extend([value] * (repeat if value else min(repeat, 1)))
        while values and not values[-1]:
            values.pop()
        return values

    def walk(node) -> None:
        for child in node:
            name = local(child)
            if name == "h":
                level = int(attribute(child, "outline-level") or 1)
                out.append("#" * min(max(level, 1), 6) + " " + inline(child).strip())
            elif name == "p":
                out.append(inline(child).strip())
            elif name == "table":
                if path.suffix.lower() == ".ods" and attribute(child, "name"):
                    out.append("## " + attribute(child, "name"))
                out.append(table([cells(row) for row in child.iter() if local(row) == "table-row"]))
            elif name == "page":
                out.append("## " + (attribute(child, "name") or "Folie"))
                walk(child)
            elif name not in ("annotation", "note", "tracked-changes"):
                walk(child)

    walk(body)
    return "\n\n".join(part for part in out if part) + "\n"


def word97_text(path: Path) -> str:
    if sys.platform != "darwin" or not shutil.which("textutil"):
        raise Failure(f"{path.name}: the old binary Word format can only be read on macOS here; "
                      "save it as .docx first", 4)
    proc = subprocess.run(["textutil", "-convert", "txt", "-encoding", "UTF-8", "-stdout", str(path)], capture_output=True)
    if proc.returncode != 0:
        raise Failure(f"textutil could not read {path.name}: {proc.stderr.decode('utf-8', 'replace').strip()[:300]}")
    return proc.stdout.decode("utf-8", "replace")


def outlook_text(path: Path, work: Path) -> str:
    """Subject, sender, recipients and body, attached mails below it; attachments go to `work` and are converted there."""
    if path.suffix.lower() == ".msg":
        need("extract_msg")
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import msg_extract  # shipped beside this script, the wiki's extractor

    shutil.rmtree(work, ignore_errors=True)
    work.mkdir(parents=True)
    try:
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            code = msg_extract.main(["msg_extract.py", str(path), str(work)])
        if code != 0:
            raise Failure(f"could not read the mail {path.name}")
        info = json.loads((work / "meta.json").read_text(encoding="utf-8"))
    except Failure:
        raise
    except Exception as error:
        raise Failure(f"could not read the mail {path.name}: {(str(error).splitlines() or [type(error).__name__])[0][:300]}")
    body = Path(info["body"]).read_text(encoding="utf-8", errors="replace")
    lines = []
    for name in info.get("attachments", []):
        attachment = work / "attachments" / name
        entry = f"- `{name}`"
        suffix = attachment.suffix.lower()
        if suffix in MAILS:
            entry += " - angehängte Mail, nicht lesbar"
        elif suffix in CONVERTIBLE:
            try:
                text = to_markdown(attachment, attachment.with_suffix(""))
                if not text.strip():
                    raise Failure(NO_TEXT, 7)
                target = attachment.with_name(attachment.name + ".md")
                target.write_text(text, encoding="utf-8")
                entry += f" - siehe [{target.name}]({work.name}/attachments/{target.name})"
            except Failure as error:
                entry += f" - Umwandlung fehlgeschlagen: {error}"
        else:
            entry += f" - unverändert: [{name}]({work.name}/attachments/{name})"
        lines.append(entry)
    if lines:
        body += "\n## Anhänge\n\n" + "\n".join(lines) + "\n"
    return body


def recognizer() -> tuple[str, str] | None:
    """(python, script) of the text recognition: the skill uebersetzen with its own environment."""
    script = Path(__file__).resolve().parents[2] / "uebersetzen" / "scripts" / "uebersetzen.py"
    base = Path(sys.executable).parent.parent.parent / "uebersetzungen" / "venv"
    python = base / ("Scripts/python.exe" if sys.platform == "win32" else "bin/python")
    if os.environ.get("DOC2MD_OCR"):                        # a test's own
        return sys.executable, os.environ["DOC2MD_OCR"]
    return (str(python), str(script)) if python.exists() and script.exists() else None


def scan_pages(source: Path, folder: Path) -> tuple[list[tuple[int, Path]], int]:
    """[(page number, picture)] of the pages that hold only a picture, and the number of pages."""
    suffix = source.suffix.lower()
    out: list[tuple[int, Path]] = []
    if suffix == ".pdf":
        pdfium = need("pypdfium2")
        pdf = pdfium.PdfDocument(str(source))
        try:
            for n in range(len(pdf)):
                page = pdf[n]
                if page.get_textpage().count_chars() >= 20 or not any(o.type == 3 for o in page.get_objects(max_depth=3)):
                    continue                                # text, or an empty page
                if len(out) < MAX_SCAN_PAGES:
                    target = folder / f"{n + 1:04d}.png"
                    page.render(scale=200 / 72, grayscale=True).to_pil().save(target)
                    out.append((n + 1, target))
            return out, len(pdf)
        finally:
            pdf.close()
    if suffix == ".heic":
        return [(1, source)], 1
    image = need("PIL.Image")
    frames = need("PIL.ImageSequence")
    with image.open(source) as picture:
        total = getattr(picture, "n_frames", 1)
        for n, frame in enumerate(frames.Iterator(picture)):
            if n >= MAX_SCAN_PAGES:
                break
            target = folder / f"{n + 1:04d}.png"
            frame.convert("L").save(target)
            out.append((n + 1, target))
    return out, total


def recognized(source: Path) -> str:
    """The text of a scan, page by page, with a line that says so; "" without scanned pages or recognition."""
    found = recognizer()
    if found is None:
        return ""
    import tempfile

    with tempfile.TemporaryDirectory(prefix="doc2md-") as folder:
        try:
            pages, total = scan_pages(source, Path(folder))
            if not pages:
                return ""
            flags = {"creationflags": 0x08000000} if sys.platform == "win32" else {}
            proc = subprocess.run([*found, "erkennen", *(str(p) for _, p in pages)], capture_output=True, timeout=60 + 20 * len(pages),
                                  # Windows writes a pipe in its code page: »•« and »ä« broke every scan (win-test, Beta 295)
                                  env={**os.environ, "PYTHONUTF8": "1", "PYTHONIOENCODING": "utf-8"}, **flags)
            got = json.loads(proc.stdout.decode("utf-8", "replace").strip().splitlines()[-1])["pages"]
        except (OSError, ValueError, KeyError, IndexError, TypeError, subprocess.SubprocessError) as error:
            print(f"doc2md: text recognition of {source.name} failed ({type(error).__name__})", file=sys.stderr)
            return ""
    parts = [f"## Seite {n}\n\n{one['text'].strip()}" for (n, _), one in zip(pages, got) if (one.get("text") or "").strip()]
    if not parts:
        return ""
    lost = [str(n) for (n, _), one in zip(pages, got) if not (one.get("text") or "").strip()]
    note = f"> Mit Texterkennung gelesen: {len(parts)} von {total} Seiten. Einzelne Zeichen, Zahlen und Namen können falsch erkannt sein. Das ist der vollständige erkannte Text: die Seiten nicht zusätzlich als Bild ansehen und nicht noch einmal erkennen. In der Antwort steht ein Satz, dass die Person wichtige Werte am Original vergleicht."
    if lost:
        note += f" Ohne erkannten Text: Seite {', '.join(lost)}."
    return note + "\n\n" + "\n\n".join(parts)


def to_markdown(source: Path, work: Path) -> str:
    suffix = source.suffix.lower()
    if suffix in PICTURES:
        return recognized(source)
    if suffix in MAILS:
        return outlook_text(source, work)
    if suffix == ".rtf":
        return need("striprtf.striprtf").rtf_to_text(source.read_text(encoding="utf-8", errors="replace"))
    if suffix in (".odt", ".ods", ".odp"):
        try:
            return opendocument_text(source)
        except Failure:
            raise
        except Exception as error:
            raise Failure(f"could not read {source.name}: {str(error).splitlines()[0][:300]}")
    if suffix == ".doc":
        return word97_text(source)
    # markitdown falls back to "plain text" for anything it does not recognise; a broken or
    # mislabelled file would come out as its raw bytes.
    with source.open("rb") as handle:
        head = handle.read(1024)
    wanted = b"%PDF" if suffix == ".pdf" else (b"\xd0\xcf\x11\xe0" if suffix == ".xls" else b"PK")
    if wanted not in (head if suffix == ".pdf" else head[:4]):
        raise Failure(f"{source.name} is not a {suffix[1:]} file (damaged, or another format under this name)")
    if suffix != ".pdf":
        return markitdown_text(source)
    text = markitdown_text(source)
    scans = recognized(source)                              # a contract with a scanned annex holds both
    return (text.rstrip() + "\n\n# Eingescannte Seiten\n\n" + scans) if text.strip() and scans else text if text.strip() else scans


def current(version: Path, suffix: str) -> bool:
    """A mail's version made before attached mails were read lacks them: it is made anew."""
    if suffix not in MAILS:
        return True
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    try:
        import msg_extract
        return json.loads((version.with_suffix("") / "meta.json").read_text(encoding="utf-8")).get("reader", 1) >= msg_extract.READER
    except (OSError, ValueError, ImportError, AttributeError):
        return False


def git_note(store: Path) -> str:
    """Says so when the store lies in a Git project that does not ignore it."""
    try:
        proc = subprocess.run(["git", "-C", str(store), "check-ignore", "-q", str(store)],
                              capture_output=True, timeout=5)
    except (OSError, subprocess.TimeoutExpired):
        return ""
    if proc.returncode != 1:
        return ""  # 0 ignored, 128 not a Git project
    return (f"note: {store} holds the plain text of documents and lies in a Git project that does not "
            "ignore it. Tell the user; suggest the line `**/.opencode/files/` in .gitignore, do not add it yourself.")


def version_of(source: Path, force: bool = False) -> dict:
    """Finds or makes the Markdown version of one file, and tidies the stores of its folder."""
    source = source.expanduser().resolve()
    if not source.is_file():
        raise Failure(f"file not found: {source}")
    folder = source.parent
    indexes = {store: load_index(store) for store in stores(folder) if store.is_dir()}

    def tidy() -> None:
        for store, index in indexes.items():
            cleanup(store, folder, index)
            flush(store, index)

    suffix = source.suffix.lower()
    if suffix not in CONVERTIBLE:
        tidy()
        if suffix in UNSUPPORTED:
            raise Failure(f"{source.name}: {UNSUPPORTED[suffix]}", 4)
        # Text, data and code are read where they lie.
        return {"source": str(source), "markdown": str(source), "where": "original", "cached": True}

    digest = None
    for index in indexes.values():
        digest = digest or checksum(source, index)
    digest = digest or file_sha256(source)
    result = {"source": str(source), "sha256": digest}

    held = None if force else wiki_version(source, digest)
    if held is not None:
        tidy()
        return dict(result, markdown=str(held), where="wiki", cached=True)

    name = version_name(source, digest)
    if not force:
        for store in indexes:
            candidate = store / name
            if candidate.is_file() and candidate.stat().st_size > 0 and current(candidate, suffix):
                tidy()
                return dict(result, markdown=str(candidate), cached=True,
                            where="files" if store == primary_store(folder) else "fallback")

    store = writable_store(folder)
    index = indexes.setdefault(store, load_index(store))
    index["folder"] = str(folder)
    stat = source.stat()
    index["files"][source.name] = [stat.st_size, stat.st_mtime_ns, digest]
    index["changed"] = True
    target = store / name
    try:
        text = to_markdown(source, target.with_suffix(""))
        if not text.strip():
            raise Failure(f"{source.name}: {NO_TEXT}", 7)
        temp = target.with_name(target.name + ".part")
        temp.write_text(text.rstrip("\n") + "\n", encoding="utf-8")
        os.replace(temp, target)
    except Failure:
        shutil.rmtree(target.with_suffix(""), ignore_errors=True)
        tidy()
        raise
    tidy()
    primary = store == primary_store(folder)
    result.update(markdown=str(target), cached=False, where="files" if primary else "fallback")
    note = git_note(store) if primary else ""
    if note:
        result["note"] = note
    return result


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    parser = argparse.ArgumentParser(description="Path of the Markdown version of PDF, Office and Outlook files.")
    parser.add_argument("files", nargs="+", help="the original file(s)")
    parser.add_argument("--force", action="store_true", help="convert again even if a version is there")
    parser.add_argument("--json", action="store_true", help="one JSON object per file instead of the path")
    args = parser.parse_args(argv)

    worst = 0
    for name in args.files:
        try:
            result = version_of(Path(name), args.force)
        except Failure as error:
            print(f"doc2md: {error}", file=sys.stderr)
            worst = max(worst, error.code)
            if args.json:
                print(json.dumps({"source": name, "markdown": None, "error": str(error)}, ensure_ascii=False))
            continue
        except OSError as error:
            print(f"doc2md: {name}: {error}", file=sys.stderr)
            worst = max(worst, 2)
            continue
        if result.get("note"):
            print(result["note"], file=sys.stderr)
        print(json.dumps(result, ensure_ascii=False) if args.json else result["markdown"])
    return worst


if __name__ == "__main__":
    raise SystemExit(main())
