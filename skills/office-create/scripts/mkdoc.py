#!/usr/bin/env python3
"""Builds a Word, PowerPoint or PDF file from one Markdown file with design blocks.

    python mkdoc.py report.md --to docx,pdf [--out DIR] [--theme NAME]

Prints one line per written file ("ok: <path>"), warnings and errors with the line of the
Markdown file. With an error nothing is written and the exit code is 2.
"""
import argparse
import importlib.util
import os
import shutil
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from docgen.assets import HOME, Icons, Pictures, Theme  # noqa: E402
from docgen.parse import Problems, parse  # noqa: E402

WORDS = {
    "de": {"chapter": "Kapitel", "page": "Seite", "date": "Stand", "author": "Erstellt von", "version": "Fassung"},
    "en": {"chapter": "Chapter", "page": "Page", "date": "Date", "author": "Prepared by", "version": "Version"},
}
FORMATS = ("docx", "pptx", "pdf")


class Document:
    def __init__(self, meta, blocks, theme, pictures, problems, base):
        self.meta, self.blocks, self.theme, self.pictures, self.problems, self.base = meta, blocks, theme, pictures, problems, base
        self.lang = "en" if meta.get("lang", "de").lower().startswith("en") else "de"
        self.words = WORDS[self.lang]
        self.org = meta.get("organisation") or meta.get("organization") or theme.org
        self.footer = meta.get("footer") or theme.footer or self.org

    def find_image(self, path, line):
        file = Path(os.path.expanduser(path))
        if not file.is_absolute():
            file = self.base / file
        if not file.is_file():
            self.problems.error(line, f"Picture {path} does not exist (looked for {file}).")
            return None
        if file.suffix.lower() not in (".png", ".jpg", ".jpeg", ".gif", ".svg"):
            self.problems.error(line, f"Picture {path}: only png, jpg, gif and svg.")
            return None
        return str(file)

    def raster(self, path, line):
        """A user's picture in a form Word and PowerPoint take."""
        file = self.find_image(path, line)
        if file and file.lower().endswith(".svg"):
            return self.pictures.png(file, 1600)
        return file

    def kpi_colors(self, n):
        t = self.theme
        return [(t.accent, t.accent_l), (t.highlight_d, t.highlight_l), (t.accent, t.accent_l), (t.primary, t.primary_l)][n % 4]

    def bar_color(self, value):
        return self.theme.accent  # 48 % beside »in Ordnung« stood in red: only a label ([ok], [bad]) judges


def report(problems, stream):
    for line, text in problems.errors:
        print(f"error{f' line {line}' if line else ''}: {text}", file=stream)
    for line, text in problems.warnings:
        print(f"warning{f' line {line}' if line else ''}: {text}", file=stream)


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):      # a name outside Windows' code page must not end the run
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("input")
    parser.add_argument("--to", default="", help="docx, pptx, pdf; several with commas")
    parser.add_argument("--out", default="", help="folder for the result (default: the folder of the input)")
    parser.add_argument("--theme", default="")
    args = parser.parse_args(argv)

    missing = [name for name in ("typst", "resvg_py", "docx", "pptx") if importlib.util.find_spec(name) is None]
    if missing:
        print(f"error: the document libraries are not installed here ({', '.join(missing)} missing). Tell the user that the Office "
              "environment of opencode4brain needs its update (libs 1.1.0 or newer); do not install anything yourself.", file=sys.stderr)
        return 3
    source = Path(args.input).expanduser()
    if not source.is_file():
        print(f"error: {source} does not exist. Write the Markdown file first.", file=sys.stderr)
        return 2
    problems = Problems()
    icons = Icons()
    meta, blocks = parse(source.read_text(encoding="utf-8-sig"), icons, problems)
    wanted = [f.strip().lower().lstrip(".") for f in (args.to or meta.get("format", "")).replace(";", ",").split(",") if f.strip()]
    wanted = [{"word": "docx", "powerpoint": "pptx", "ppt": "pptx", "doc": "docx"}.get(f, f) for f in wanted]
    if not wanted or any(f not in FORMATS for f in wanted):
        print(f"error: name the format with --to: {', '.join(FORMATS)} (several with commas).", file=sys.stderr)
        return 2
    if not blocks:
        problems.error(0, "The file has no content.")
    config = HOME.parent.parent
    theme = Theme(args.theme or meta.get("theme", "standard"), problems, extra_dirs=[config / "office-themes", source.parent])
    out_dir = Path(args.out).expanduser() if args.out else source.parent
    work = Path(tempfile.mkdtemp(prefix="mkdoc-"))
    written = []
    try:
        doc = Document(meta, blocks, theme, Pictures(theme, icons, work), problems, source.parent)
        if not problems.errors:
            out_dir.mkdir(parents=True, exist_ok=True)
            for kind in dict.fromkeys(wanted):
                target = out_dir / f"{source.stem}.{kind}"
                temp = work / f"result.{kind}"
                before = len(problems.errors)
                try:
                    if kind == "pdf":
                        from docgen import pdf_out as module
                    elif kind == "docx":
                        from docgen import docx_out as module
                    else:
                        from docgen import pptx_out as module
                    module.render(doc, temp)
                except Exception as error:  # a message the model can act on, not a traceback
                    if os.environ.get("MKDOC_DEBUG"):
                        raise
                    problems.error(0, f"{kind}: {type(error).__name__}: {str(error).strip().splitlines()[0][:300] if str(error).strip() else ''}")
                if len(problems.errors) == before and temp.is_file():
                    try:
                        shutil.copyfile(temp, target)
                    except PermissionError:
                        problems.error(0, f"{target} cannot be written; it is probably open in another program. Close it or use another --out folder.")
                        continue
                    written.append(target)
    finally:
        if not os.environ.get("MKDOC_KEEP"):
            shutil.rmtree(work, ignore_errors=True)
        else:
            print(f"work folder: {work}", file=sys.stderr)
    report(problems, sys.stderr)
    for target in written:
        print(f"ok: {target}")
    if problems.errors:
        print("Nothing is finished until there is no error: correct the Markdown file and run the command again.", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
