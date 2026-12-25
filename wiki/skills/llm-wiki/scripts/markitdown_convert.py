#!/usr/bin/env python3
"""Convert Office, PDF and Outlook .msg sources to cached Markdown.

Usage:
    python markitdown_convert.py <source> [--cache-dir DIR] [--force] [--json]

Formats:
    - .pdf .docx .xlsx .xls .pptx .epub are converted with the markitdown CLI.
    - .rtf .odt .ods .odp (and .doc on macOS) are read by doc2md.py of the office-files skill,
      which needs the shared Python environment; .ppt and, without that skill, these formats fail.
    - .msg (Outlook) is extracted with extract-msg (via uv): subject, sender,
      recipients and body become one Markdown file; attachments are saved next
      to it and Office/PDF attachments are converted too.
    - Text, data and code (.txt .csv .xml .py .html .sql .jcl .rexx ...) are
      not converted; the original path is returned.

Output is cached as <stem>.<sha256[:8]>.md. The cache directory is
<parent-of-raw>/.wiki-cache/parsed when the source lives under a `raw`
directory, otherwise <source-dir>/.wiki-cache/parsed. Override with
--cache-dir or LLM_WIKI_PARSE_CACHE. Unchanged sources are converted once;
--force re-converts.

Converters, in this order:
    1. the Python environment the opencode4brain plugin sets up for Office and PDF files
       (~/.config/opencode/python-env, on Windows %APPDATA%\\opencode\\python-env): it holds
       markitdown, extract-msg and what OCR needs to render pages. Nothing else is needed then.
    2. markitdown installed through uv:  uv tool install "markitdown[all]" --with "lxml<6"
       .msg extraction and OCR then run through `uv run --with …`.

One version per original: where the office-files skill (opencode4brain) already made a
Markdown version in `.opencode/files` beside a file, `wiki.py import` refers to that version
instead of converting again (see shared_store).

The lxml pin matters: lxml >= 6 makes markitdown's DOCX pre-processor drop
XML namespace prefixes, so every .docx fails with "Could not find the body
element". Re-apply the pin after `uv tool upgrade`.

Exit codes: 0 ok/no-op, 2 conversion failed or source missing, 3 no converter.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent

CONVERTIBLE = {
    ".pdf", ".docx", ".doc", ".docm", ".xlsx", ".xls", ".xlsm", ".pptx", ".ppt", ".pptm",
    ".odt", ".ods", ".odp", ".rtf", ".epub",
}

# Read directly: no conversion, the raw file is the working copy.
TEXT_SOURCES = {
    ".txt", ".md", ".markdown", ".rst", ".log",
    ".csv", ".tsv", ".xml", ".json", ".jsonl", ".yaml", ".yml", ".ini", ".cfg", ".conf", ".properties",
    ".html", ".htm", ".css", ".scss", ".js", ".ts", ".jsx", ".tsx", ".vue",
    ".py", ".ipynb", ".sql", ".ddl", ".dml", ".jcl", ".cbl", ".cob", ".cpy", ".rexx", ".rex",
    ".sh", ".bash", ".ps1", ".bat", ".cmd", ".java", ".cs", ".go", ".rs", ".rb", ".php", ".scl",
}

# Only readable through OCR; taken in when `ocr.mode` is `router`.
IMAGE_SOURCES = {".png", ".jpg", ".jpeg", ".tif", ".tiff", ".bmp", ".webp", ".gif"}

OCR_HINT = (
    "OCR is switched off (ocr.mode = reject). To read scans, set "
    '"ocr": {"mode": "router", "model": "<vision model>"} in llm-wiki.json.'
)

LXML_HINT = (
    "Reinstall the tool environment with the lxml pin: "
    'uv tool install --force "markitdown[all]" --with "lxml<6"'
)


def fail(message: str, code: int = 2) -> int:
    print(f"markitdown_convert: {message}", file=sys.stderr)
    return code


def config_dir() -> Path:
    base = os.environ.get("XDG_CONFIG_HOME")
    return (Path(base) if base else Path.home() / ".config") / "opencode"


def office_python() -> str | None:
    """The interpreter of the shared Python environment (opencode4brain), once it is set up."""
    override = os.environ.get("OPENCODE_PYTHON_ENV")
    if override:
        base = Path(override)
    elif os.environ.get("XDG_CONFIG_HOME"):
        base = config_dir() / "python-env"
    elif os.name == "nt" and os.environ.get("APPDATA"):
        base = Path(os.environ["APPDATA"]) / "opencode" / "python-env"
    else:
        base = config_dir() / "python-env"
    python = base / "venv" / ("Scripts/python.exe" if os.name == "nt" else "bin/python")
    # versions.json is written last: without it a setup is still running or did not finish.
    return str(python) if python.is_file() and (base / "versions.json").is_file() else None


_shared_store: list = []


def shared_store():
    """doc2md.py of the office-files skill, or None when that skill is not installed.

    It keeps Markdown versions in `.opencode/files` beside the originals, named exactly like
    the ones here (`<stem>.<sha256[:8]>.md`). Used from it: `lookup(source, digest)` (the valid
    version of a file, if any), `in_store(path)` and `cleanup(folder)`.
    """
    if not _shared_store:
        module = None
        scripts = config_dir() / "skills" / "office-files" / "scripts"
        if (scripts / "doc2md.py").is_file():
            try:
                import importlib.util
                spec = importlib.util.spec_from_file_location("office_files_doc2md", scripts / "doc2md.py")
                module = importlib.util.module_from_spec(spec)
                spec.loader.exec_module(module)
                if not all(callable(getattr(module, name, None)) for name in ("lookup", "in_store", "cleanup")):
                    module = None
            except Exception:
                module = None
        _shared_store.append(module)
    return _shared_store[0]


def find_markitdown() -> list[str] | None:
    candidates: list[Path] = []
    override = os.environ.get("MARKITDOWN_BIN")
    if override:
        candidates.append(Path(override))
    elif office_python():
        return [office_python(), "-m", "markitdown"]
    on_path = shutil.which("markitdown")
    if on_path:
        candidates.append(Path(on_path))
    home = Path.home()
    candidates.extend(
        [
            home / ".local" / "bin" / "markitdown.exe",
            home / ".local" / "bin" / "markitdown",
            home / "AppData" / "Roaming" / "uv" / "tools" / "markitdown" / "Scripts" / "markitdown.exe",
        ]
    )
    for candidate in candidates:
        if candidate.is_file():
            return [str(candidate)]

    uvx = shutil.which("uvx")
    if uvx:
        return [uvx, "--from", "markitdown[all]", "--with", "lxml<6", "markitdown"]
    return None


def python_with(*packages: str) -> list[str] | None:
    """A Python that has these packages: the shared environment, else one made by uv."""
    shared = office_python()
    if shared:
        return [shared]
    uv = find_uv()
    if uv is None:
        return None
    command = [uv, "run", "--quiet", "--no-project"]
    for package in packages:
        command += ["--with", package]
    return [*command, "python"]


def find_uv() -> str | None:
    on_path = shutil.which("uv")
    if on_path:
        return on_path
    for candidate in (Path.home() / ".local" / "bin" / "uv.exe", Path.home() / ".local" / "bin" / "uv"):
        if candidate.is_file():
            return str(candidate)
    return None


def registry_file() -> Path:
    override = os.environ.get("LLM_WIKI_REGISTRY")
    if override:
        return Path(override).expanduser()
    return Path.home() / ".config" / "opencode" / "llm-wiki.json"


def _resolve(value, base: Path) -> str:
    """`{file:name}` (relative to the registry folder, `~` allowed) and `{env:NAME}`."""
    text = str(value or "").strip()
    if text.startswith("{file:") and text.endswith("}"):
        target = Path(os.path.expandvars(text[6:-1].strip())).expanduser()
        if not target.is_absolute():
            target = base / target
        try:
            return target.read_text(encoding="utf-8").strip()
        except OSError:
            return ""
    if text.startswith("{env:") and text.endswith("}"):
        return os.environ.get(text[5:-1].strip(), "").strip()
    return text


def ocr_settings() -> dict:
    """The central OCR setting from llm-wiki.json.

    {"ocr": {"mode": "reject"}}                       scans are refused (default)
    {"ocr": {"mode": "router", "model": "<id>"}}      scans go to this vision model
    Optional with `router`: base_url and api_key (default {file:llmrouter.url} and
    {file:llmrouter.key}, the files opencode4brain uses), max_pages (50), dpi (150),
    prompt, timeout. The setting is read from the registry file only, never from a
    private list, so it can be rolled out centrally.
    """
    path = registry_file()
    try:
        raw = json.loads(path.read_text(encoding="utf-8")).get("ocr")
    except (OSError, ValueError, AttributeError):
        raw = None
    if not isinstance(raw, dict):
        return {"mode": "reject"}
    mode = str(raw.get("mode") or "reject").strip().lower()
    if mode != "router":
        return {"mode": "reject"}
    settings = {
        "mode": "router",
        "model": str(raw.get("model") or "").strip(),
        "base_url": _resolve(raw.get("base_url") or "{file:llmrouter.url}", path.parent),
        "api_key": _resolve(raw.get("api_key") or "{file:llmrouter.key}", path.parent),
    }
    for key in ("max_pages", "dpi", "prompt", "timeout", "max_tokens"):
        if raw.get(key):
            settings[key] = raw[key]
    return settings


def ocr_image_sources() -> set[str]:
    """Image extensions the wiki accepts: none unless OCR goes to a model."""
    return set(IMAGE_SOURCES) if ocr_settings()["mode"] == "router" else set()


def run_ocr(source: Path, target: Path, settings: dict) -> tuple[str | None, dict]:
    """Read a scan through the configured model; returns (error, info)."""
    if not settings.get("model"):
        return "ocr.mode is router but ocr.model is missing in llm-wiki.json.", {}
    if not settings.get("base_url"):
        return "ocr.base_url is empty (default: the file llmrouter.url next to llm-wiki.json).", {}
    runner = python_with("pypdfium2", "pillow")
    if runner is None:
        return "uv not found; OCR renders pages through uv. Install uv from https://docs.astral.sh/uv/", {}
    target.parent.mkdir(parents=True, exist_ok=True)
    proc = subprocess.run(
        [*runner, str(SCRIPT_DIR / "ocr_router.py"), str(source), str(target)],
        input=json.dumps(settings),
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=dict(os.environ, PYTHONWARNINGS="ignore", PYTHONUTF8="1", PYTHONIOENCODING="utf-8"),
    )
    if proc.returncode != 0:
        target.unlink(missing_ok=True)
        return f"OCR failed ({proc.returncode}): {(proc.stderr or '').strip()[-600:]}", {}
    try:
        info = json.loads(proc.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError):
        info = {}
    if not target.is_file() or target.stat().st_size == 0:
        target.unlink(missing_ok=True)
        return "OCR produced no text.", {}
    return None, info


def file_sha256(path: Path, chunk_size: int = 1024 * 1024) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(chunk_size), b""):
            digest.update(chunk)
    return digest.hexdigest()


def default_cache_dir(source: Path) -> Path:
    for parent in [source.parent, *source.parents]:
        if parent.name.lower() == "raw":
            return parent.parent / ".wiki-cache" / "parsed"
    return source.parent / ".wiki-cache" / "parsed"


NO_TEXT = "markitdown produced no text (scanned PDF?)."


def run_markitdown(markitdown: list[str], source: Path, target: Path) -> str | None:
    """Convert source into target; return an error message or None."""
    target.parent.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ, PYTHONWARNINGS="ignore", PYTHONUTF8="1", PYTHONIOENCODING="utf-8")
    proc = subprocess.run(
        [*markitdown, str(source), "-o", str(target)],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=env,
    )
    stderr = (proc.stderr or "").strip()
    if proc.returncode != 0:
        hint = f"\n{LXML_HINT}" if "body element" in stderr else ""
        return f"markitdown failed ({proc.returncode}):\n{stderr[-1500:]}{hint}"
    empty = not target.is_file() or target.stat().st_size == 0
    if not empty and target.stat().st_size < 4096:
        empty = not target.read_text(encoding="utf-8", errors="replace").strip()
    if empty:
        target.unlink(missing_ok=True)
        return NO_TEXT
    return None


# markitdown reads none of these (RTF comes out as its raw source). doc2md.py of the office-files
# skill does, with the libraries of the shared environment.
OWN_READERS = {".rtf", ".odt", ".ods", ".odp", ".doc"}
OWN_READER_CODE = (
    "import sys, pathlib; sys.path.insert(0, sys.argv[1]); import doc2md\n"
    "source, target = pathlib.Path(sys.argv[2]), pathlib.Path(sys.argv[3])\n"
    "try:\n    text = doc2md.to_markdown(source, target.with_suffix(''))\n"
    "except doc2md.Failure as error:\n    raise SystemExit(str(error))\n"
    "target.write_text(text, encoding='utf-8')\n"
)


def convert_file(markitdown: list[str], source: Path, target: Path) -> str | None:
    """Convert one Office or PDF file into target; return an error message or None."""
    if source.suffix.lower() not in OWN_READERS:
        return run_markitdown(markitdown, source, target)
    python = office_python()
    scripts = config_dir() / "skills" / "office-files" / "scripts"
    if not python or not (scripts / "doc2md.py").is_file():
        return (f"{source.suffix} needs the Python environment and the office-files skill of the "
                "opencode4brain plugin (0.8.0 or newer); markitdown alone does not read this format.")
    target.parent.mkdir(parents=True, exist_ok=True)
    proc = subprocess.run([python, "-c", OWN_READER_CODE, str(scripts), str(source), str(target)],
                          capture_output=True, text=True, encoding="utf-8", errors="replace",
                          env=dict(os.environ, PYTHONUTF8="1", PYTHONIOENCODING="utf-8"))
    if proc.returncode != 0:
        target.unlink(missing_ok=True)
        return (proc.stderr or "").strip()[-600:] or f"could not read {source.name}"
    if not target.is_file() or not target.read_text(encoding="utf-8", errors="replace").strip():
        target.unlink(missing_ok=True)
        return NO_TEXT
    return None


def msg_current(work: Path) -> bool:
    """Made by the reader of today? An older one left out mails attached to the mail."""
    from msg_extract import READER

    try:
        return json.loads((work / "meta.json").read_text(encoding="utf-8")).get("reader", 1) >= READER
    except (OSError, ValueError):
        return False


def convert_msg(source: Path, target: Path, work: Path, force: bool) -> tuple[str | None, dict]:
    """Extract an Outlook .msg into Markdown plus converted attachments."""
    runner = python_with("extract-msg")
    if runner is None:
        return (
            "uv not found; .msg extraction runs extract-msg through uv. "
            "Install uv from https://docs.astral.sh/uv/",
            {},
        )
    if target.is_file() and target.stat().st_size > 0 and not force and msg_current(work):
        return None, {"cached": True}

    if work.exists():
        shutil.rmtree(work)
    work.mkdir(parents=True, exist_ok=True)

    proc = subprocess.run(
        [*runner, str(SCRIPT_DIR / "msg_extract.py"), str(source), str(work)],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        env=dict(os.environ, PYTHONWARNINGS="ignore", PYTHONUTF8="1", PYTHONIOENCODING="utf-8"),
    )
    if proc.returncode != 0:
        return f"extract-msg failed ({proc.returncode}):\n{(proc.stderr or '').strip()[-1500:]}", {}
    try:
        info = json.loads(proc.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError):
        return f"extract-msg returned no JSON:\n{(proc.stdout or '')[:500]}", {}

    body_path = Path(info["body"])
    body = body_path.read_text(encoding="utf-8", errors="replace")
    attach_dir = body_path.parent / "attachments"
    markitdown = find_markitdown()

    lines: list[str] = []
    converted: list[dict] = []
    for name in info.get("attachments", []):
        path = attach_dir / name
        suffix = path.suffix.lower()
        entry = f"- `{name}`"
        if suffix in CONVERTIBLE and markitdown is not None:
            md_path = path.with_name(path.name + ".md")
            error = run_markitdown(markitdown, path, md_path)
            if error is None:
                rel = md_path.relative_to(target.parent).as_posix()
                entry += f" - siehe [{md_path.name}]({rel})"
                converted.append({"source": name, "markdown": str(md_path)})
            else:
                entry += f" - Konvertierung fehlgeschlagen: {error.splitlines()[0]}"
        elif suffix == ".msg":
            entry += " - angehängte Mail, nicht lesbar"
        lines.append(entry)

    combined = body
    if lines:
        combined += "\n## Anhänge\n\n" + "\n".join(lines) + "\n"

    temp = target.with_name(target.name + ".part")
    temp.write_text(combined, encoding="utf-8")
    os.replace(temp, target)
    return None, {
        "cached": False,
        "subject": info.get("subject", ""),
        "attachments": info.get("attachments", []),
        "converted_attachments": converted,
    }


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(
        description="Convert Office/PDF/Outlook sources to cached Markdown."
    )
    parser.add_argument("source", help="Path to the source file")
    parser.add_argument(
        "--cache-dir",
        default=os.environ.get("LLM_WIKI_PARSE_CACHE"),
        help="Where to store converted Markdown (default: <wiki>/.wiki-cache/parsed)",
    )
    parser.add_argument("--force", action="store_true", help="Re-convert even if cached")
    parser.add_argument("-v", "--verbose", action="store_true", help="Progress on stderr")
    parser.add_argument("--json", action="store_true", help="Emit a JSON result object")
    args = parser.parse_args(argv)

    source = Path(args.source).expanduser().resolve()
    if not source.is_file():
        return fail(f"source not found: {source}")

    suffix = source.suffix.lower()
    digest = file_sha256(source)
    cache_dir = Path(args.cache_dir).expanduser() if args.cache_dir else default_cache_dir(source)

    if suffix == ".msg":
        target = cache_dir / f"{source.stem}.{digest[:8]}.md"
        work = cache_dir / f"{source.stem}.{digest[:8]}"
        if args.verbose:
            print(f"msg: {source} -> {target}", file=sys.stderr, flush=True)
        cached = target.is_file() and target.stat().st_size > 0 and not args.force and msg_current(work)
        error, info = convert_msg(source, target, work, args.force)
        if error:
            return fail(error)

        result = {
            "source": str(source),
            "markdown": str(target),
            "converted": True,
            "kind": "msg",
            "cached": cached,
            "bytes": target.stat().st_size,
            "sha256": digest,
            "attachments": info.get("attachments", []),
            "converted_attachments": info.get("converted_attachments", []),
        }
    elif suffix in IMAGE_SOURCES:
        ocr = ocr_settings()
        if ocr["mode"] != "router":
            if args.verbose:
                print(f"skip: {source} (image, OCR off)", file=sys.stderr, flush=True)
            result = {"source": str(source), "markdown": None, "converted": False,
                      "reason": "ocr-disabled", "hint": OCR_HINT}
        else:
            target = cache_dir / f"{source.stem}.{digest[:8]}.md"
            cached = target.is_file() and target.stat().st_size > 0 and not args.force
            if args.verbose:
                print(f"{'cached' if cached else 'ocr'}: {source} -> {target}", file=sys.stderr, flush=True)
            info: dict = {}
            if not cached:
                error, info = run_ocr(source, target, ocr)
                if error:
                    return fail(error)
            result = {"source": str(source), "markdown": str(target), "converted": True, "kind": "ocr",
                      "cached": cached, "bytes": target.stat().st_size, "sha256": digest,
                      "ocr_model": ocr["model"], "pages": info.get("pages")}
    elif suffix not in CONVERTIBLE:
        text_like = suffix in TEXT_SOURCES
        if args.verbose:
            print(f"{'text' if text_like else 'skip'}: {source}", file=sys.stderr, flush=True)
        result = {
            "source": str(source),
            "markdown": str(source) if text_like else None,
            "converted": False,
            "reason": "text-source" if text_like else "unsupported-extension",
        }
    else:
        markitdown = find_markitdown()
        if markitdown is None:
            return fail(
                "markitdown not found. Install it with: "
                'uv tool install "markitdown[all]" --with "lxml<6"',
                3,
            )
        target = cache_dir / f"{source.stem}.{digest[:8]}.md"
        cached = target.is_file() and target.stat().st_size > 0 and not args.force
        kind = "markitdown"
        if args.verbose:
            print(f"{'cached' if cached else 'convert'}: {source} -> {target}",
                  file=sys.stderr, flush=True)
        if not cached:
            cache_dir.mkdir(parents=True, exist_ok=True)
            handle, tmp_name = tempfile.mkstemp(
                prefix=f"{source.stem}.", suffix=".part", dir=str(cache_dir)
            )
            os.close(handle)
            tmp = Path(tmp_name)
            try:
                error = convert_file(markitdown, source, tmp)
                if error == NO_TEXT and suffix == ".pdf":
                    # A PDF without a text layer is a scan: read it through the
                    # configured model, or refuse and say how to switch OCR on.
                    ocr = ocr_settings()
                    if ocr["mode"] != "router":
                        return fail(f"{NO_TEXT} {OCR_HINT}", 7)
                    if args.verbose:
                        print(f"ocr: {source} ({ocr['model']})", file=sys.stderr, flush=True)
                    error, _ = run_ocr(source, tmp, ocr)
                    kind = "ocr"
                if error:
                    return fail(error)
                os.replace(tmp, target)
            finally:
                if tmp.exists():
                    tmp.unlink()
            if kind == "ocr":
                (target.with_name(target.name + ".ocr")).write_text(ocr["model"] + "\n", encoding="utf-8")
        elif target.with_name(target.name + ".ocr").is_file():
            kind = "ocr"
        result = {
            "source": str(source),
            "markdown": str(target),
            "converted": True,
            "kind": kind,
            "cached": cached,
            "bytes": target.stat().st_size,
            "sha256": digest,
            "empty": target.stat().st_size == 0,
        }

    if args.json:
        print(json.dumps(result, ensure_ascii=False))
    else:
        print(result["markdown"])
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
