#!/usr/bin/env python3
"""Convert Office, PDF and Outlook .msg sources to cached Markdown.

Usage:
    python markitdown_convert.py <source> [--cache-dir DIR] [--force] [--json]

Formats:
    - .pdf .docx .doc .xlsx .xls .pptx .ppt .odt .ods .odp .rtf .epub
      are converted with the markitdown CLI.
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

Install (uv):
    uv tool install "markitdown[all]" --with "lxml<6"

.msg extraction only needs uv; extract-msg is resolved on demand via
`uv run --with extract-msg`.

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

LXML_HINT = (
    "Reinstall the tool environment with the lxml pin: "
    'uv tool install --force "markitdown[all]" --with "lxml<6"'
)


def fail(message: str, code: int = 2) -> int:
    print(f"markitdown_convert: {message}", file=sys.stderr)
    return code


def find_markitdown() -> list[str] | None:
    candidates: list[Path] = []
    override = os.environ.get("MARKITDOWN_BIN")
    if override:
        candidates.append(Path(override))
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


def find_uv() -> str | None:
    on_path = shutil.which("uv")
    if on_path:
        return on_path
    for candidate in (Path.home() / ".local" / "bin" / "uv.exe", Path.home() / ".local" / "bin" / "uv"):
        if candidate.is_file():
            return str(candidate)
    return None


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
    if not target.is_file() or target.stat().st_size == 0:
        target.unlink(missing_ok=True)
        return "markitdown produced no text (scanned PDF? OCR it first)."
    return None


def convert_msg(source: Path, target: Path, work: Path, force: bool) -> tuple[str | None, dict]:
    """Extract an Outlook .msg into Markdown plus converted attachments."""
    uv = find_uv()
    if uv is None:
        return (
            "uv not found; .msg extraction runs extract-msg through uv. "
            "Install uv from https://docs.astral.sh/uv/",
            {},
        )
    if target.is_file() and target.stat().st_size > 0 and not force:
        return None, {"cached": True}

    if work.exists() and force:
        shutil.rmtree(work)
    work.mkdir(parents=True, exist_ok=True)

    proc = subprocess.run(
        [
            uv, "run", "--quiet", "--no-project", "--with", "extract-msg", "python",
            str(SCRIPT_DIR / "msg_extract.py"), str(source), str(work),
        ],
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
            entry += " - verschachtelte Mail, bitte separat ingestieren"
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
        cached = target.is_file() and target.stat().st_size > 0 and not args.force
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
                error = run_markitdown(markitdown, source, tmp)
                if error:
                    return fail(error)
                os.replace(tmp, target)
            finally:
                if tmp.exists():
                    tmp.unlink()
        result = {
            "source": str(source),
            "markdown": str(target),
            "converted": True,
            "kind": "markitdown",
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
