#!/usr/bin/env python3
"""Extract an Outlook .msg into body.md plus attachments/ (needs extract-msg).

Run through uv, which supplies the dependency:

    uv run --quiet --no-project --with extract-msg python msg_extract.py <file.msg> <outdir>

Writes:
    <outdir>/body.md            subject, sender, recipients, date, body
    <outdir>/attachments/*      attachments as files

Prints one JSON line: {"body": "...", "subject": "...", "attachments": [...]}.
"""

from __future__ import annotations

import json
import re
import sys
from html.parser import HTMLParser
from pathlib import Path


class _HtmlText(HTMLParser):
    BLOCK = {"p", "br", "div", "tr", "li", "h1", "h2", "h3", "h4", "table"}

    def __init__(self) -> None:
        super().__init__()
        self.parts: list[str] = []
        self.skip = 0

    def handle_starttag(self, tag, attrs):
        if tag in ("script", "style"):
            self.skip += 1
        elif tag in self.BLOCK:
            self.parts.append("\n")

    def handle_endtag(self, tag):
        if tag in ("script", "style") and self.skip:
            self.skip -= 1

    def handle_data(self, data):
        if not self.skip:
            self.parts.append(data)


def html_to_text(html: str) -> str:
    parser = _HtmlText()
    parser.feed(html)
    text = "".join(parser.parts)
    text = re.sub(r"[ \t]+", " ", text)
    text = re.sub(r"\n{3,}", "\n\n", text)
    return text.strip()


def safe_name(name: str, fallback: str) -> str:
    name = re.sub(r"^[\x00-\x1f\s]+|[\x00-\x1f\s]+$", "", name or "")
    name = name.replace("\\", "_").replace("/", "_")
    name = re.sub(r'[<>:"|?*\x00-\x1f]', "_", name)
    return name[:120] or fallback


def fmt_date(value) -> str:
    try:
        return value.strftime("%Y-%m-%d %H:%M")
    except (AttributeError, ValueError):
        return str(value or "")


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2

    import extract_msg  # provided by uv

    msg_path = Path(argv[1])
    outdir = Path(argv[2])
    (outdir / "attachments").mkdir(parents=True, exist_ok=True)

    with extract_msg.openMsg(str(msg_path)) as msg:
        subject = (msg.subject or "").strip() or msg_path.stem
        sender = msg.sender or ""
        recipient = msg.to or ""
        cc = msg.cc or ""
        date = fmt_date(msg.date)
        body = (msg.body or "").strip()
        if not body and msg.htmlBody:
            html = msg.htmlBody
            if isinstance(html, bytes):
                html = html.decode("utf-8", errors="replace")
            body = html_to_text(html)

        saved: list[str] = []
        seen: dict[str, int] = {}
        for index, attachment in enumerate(msg.attachments, 1):
            # A signed mail carries its parts as another kind of attachment, without getFilename().
            getter = getattr(attachment, "getFilename", None)
            base = safe_name(
                (getter() if callable(getter) else "") or getattr(attachment, "longFilename", "")
                or getattr(attachment, "name", "") or "",
                f"attachment-{index}",
            )
            count = seen.get(base, 0) + 1
            seen[base] = count
            if count > 1:
                stem, dot, ext = base.rpartition(".")
                name = f"{stem}-{count}.{ext}" if dot else f"{base}-{count}"
            else:
                name = base
            data = getattr(attachment, "data", None)
            if not isinstance(data, (bytes, bytearray)):
                continue  # embedded message or unsupported attachment
            target = outdir / "attachments" / name
            target.write_bytes(bytes(data))
            saved.append(name)

    header = [f"# {subject}", ""]
    for label, value in (
        ("Von", sender),
        ("An", recipient),
        ("CC", cc),
        ("Datum", date),
    ):
        if value:
            header.append(f"- **{label}:** {value}")
    header.append("")

    body_md = "\n".join(header) + "\n## Nachricht\n\n" + (body or "_(kein Textkörper)_") + "\n"
    body_path = outdir / "body.md"
    body_path.write_text(body_md, encoding="utf-8")

    (outdir / "meta.json").write_text(
        json.dumps(
            {"body": str(body_path), "subject": subject, "attachments": saved},
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )
    print(json.dumps({"body": str(body_path), "subject": subject, "attachments": saved}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
