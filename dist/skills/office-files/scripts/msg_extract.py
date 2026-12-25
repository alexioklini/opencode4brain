#!/usr/bin/env python3
"""Extract a mail – Outlook .msg (needs extract-msg) or .eml – into body.md plus attachments/.

A mail attached to the mail (forwarded as an attachment) stands in body.md below it, with its own
attachments; what cannot be taken out is named there.

Run through uv, which supplies the dependency:

    uv run --quiet --no-project --with extract-msg python msg_extract.py <file.msg> <outdir>

Writes:
    <outdir>/body.md            subject, sender, recipients, date, body
    <outdir>/attachments/*      attachments as files

Prints one JSON line: {"body": "...", "subject": "...", "attachments": [...]}.
"""

from __future__ import annotations

import json
import mimetypes
import re
import sys
from email import message_from_bytes, policy
from email.utils import parsedate_to_datetime
from html.parser import HTMLParser
from pathlib import Path


# raised when more of a mail is read than before: versions of an older reader are made anew
READER = 2
MAX_DEPTH = 5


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


def _new(subject="", sender="", to="", cc="", date="") -> dict:
    return {"subject": str(subject or "").strip(), "sender": str(sender or ""), "to": str(to or ""), "cc": str(cc or ""),
            "date": date, "body": "", "files": [], "mails": [], "missing": []}


def _attach(mail: dict, name: str, data: bytes, depth: int) -> None:
    """A file of the mail; a mail saved as a file is read like one that was attached."""
    suffix = Path(name).suffix.lower()
    if suffix in (".msg", ".eml") and depth < MAX_DEPTH:
        try:
            mail["mails"].append(read_mail(data, suffix, depth + 1))
            return
        except Exception:  # no mail after all, or damaged: it stays a file
            pass
    mail["files"].append((name, data))


def from_outlook(msg, depth: int = 0) -> dict:
    mail = _new(msg.subject, msg.sender, msg.to, msg.cc, fmt_date(msg.date))
    body = (msg.body or "").strip()
    if not body and msg.htmlBody:
        html = msg.htmlBody
        body = html_to_text(html.decode("utf-8", errors="replace") if isinstance(html, bytes) else html)
    mail["body"] = body
    for index, attachment in enumerate(msg.attachments, 1):
        # A signed mail carries its parts as another kind of attachment, without getFilename().
        getter = getattr(attachment, "getFilename", None)
        name = safe_name(
            (getter() if callable(getter) else "") or getattr(attachment, "longFilename", "")
            or getattr(attachment, "name", "") or "",
            f"attachment-{index}",
        )
        data = getattr(attachment, "data", None)
        if isinstance(data, (bytes, bytearray)):
            _attach(mail, name, bytes(data), depth)
        elif hasattr(data, "attachments") and hasattr(data, "subject") and depth < MAX_DEPTH:
            try:
                mail["mails"].append(from_outlook(data, depth + 1))
            except Exception:
                mail["missing"].append(name)
        else:
            mail["missing"].append(name)
    return mail


def _part_text(part) -> str:
    data = part.get_payload(decode=True) or b""
    for charset in (part.get_content_charset(), "utf-8", "cp1252"):
        try:
            text = data.decode(charset or "utf-8")
            break
        except (LookupError, UnicodeDecodeError):
            continue
    else:
        text = data.decode("utf-8", errors="replace")
    return html_to_text(text) if part.get_content_type() == "text/html" else text.strip()


def from_eml(message, depth: int = 0) -> dict:
    def head(name):
        try:
            return " ".join(str(message.get(name) or "").split())
        except Exception:  # a header the parser cannot take apart
            return ""

    date = head("date")
    try:
        date = fmt_date(parsedate_to_datetime(date))
    except (TypeError, ValueError, IndexError):
        pass
    mail = _new(head("subject"), head("from"), head("to"), head("cc"), date)
    texts: list[str] = []

    def walk(part, wanted: bool) -> None:
        kind = part.get_content_type()
        if kind == "message/rfc822":
            inner = part.get_payload()
            inner = inner[0] if isinstance(inner, list) and inner else None
            if inner is not None and depth < MAX_DEPTH:
                mail["mails"].append(from_eml(inner, depth + 1))
            else:
                mail["missing"].append(safe_name(part.get_filename() or "", "Mail"))
            return
        if part.is_multipart():
            parts = list(part.iter_parts()) if hasattr(part, "iter_parts") else part.get_payload()
            chosen = None
            if kind == "multipart/alternative":  # the same text several times: once, the plain one first
                plain = [p for p in parts if p.get_content_type() == "text/plain" and _part_text(p)]
                chosen = plain[0] if plain else parts[-1] if parts else None
            for one in parts:
                walk(one, wanted and (chosen is None or one is chosen))
            return
        name = part.get_filename()
        if kind in ("text/plain", "text/html") and not name and part.get_content_disposition() != "attachment":
            if wanted:
                texts.append(_part_text(part))
            return
        name = safe_name(name or "", f"attachment-{len(mail['files']) + 1}{mimetypes.guess_extension(kind) or ''}")
        _attach(mail, name, part.get_payload(decode=True) or b"", depth)

    walk(message, True)
    mail["body"] = "\n\n".join(t for t in texts if t)
    return mail


def read_mail(source, suffix: str, depth: int = 0) -> dict:
    """The mail in `source` (path or bytes) as a dict, attached mails inside it."""
    if suffix == ".eml":
        message = message_from_bytes(source if isinstance(source, bytes) else Path(source).read_bytes(), policy=policy.default)
        if not any(message.get(h) for h in ("from", "subject", "date", "to")):
            raise ValueError("no mail: neither sender nor subject, date or recipient")
        return from_eml(message, depth)

    import extract_msg  # provided by uv or the office environment

    with extract_msg.openMsg(source if isinstance(source, bytes) else str(source)) as msg:
        return from_outlook(msg, depth)


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2

    msg_path = Path(argv[1])
    outdir = Path(argv[2])
    (outdir / "attachments").mkdir(parents=True, exist_ok=True)

    mail = read_mail(msg_path, msg_path.suffix.lower())
    subject = mail["subject"] or msg_path.stem
    saved: list[str] = []
    taken: set[str] = set()

    def write(one: dict, title: str, level: str) -> list[str]:
        names = []
        for base, data in one["files"]:
            stem, dot, ext = base.rpartition(".")
            name, count = base, 1
            while name.lower() in taken:  # macOS and Windows ignore case
                count += 1
                name = f"{stem}-{count}.{ext}" if dot and stem else f"{base}-{count}"
            taken.add(name.lower())
            (outdir / "attachments" / name).write_bytes(data)
            names.append(name)
        saved.extend(names)
        lines = [f"{level} {title}", ""]
        for label, value in (("Von", one["sender"]), ("An", one["to"]), ("CC", one["cc"]), ("Datum", one["date"]),
                             ("Anhänge", ", ".join(names) if level != "#" else ""),
                             ("Nicht lesbare Anhänge", ", ".join(one["missing"]))):
            if value:
                lines.append(f"- **{label}:** {value}")
        lines += ["", "## Nachricht", ""] if level == "#" else [""]
        lines += [one["body"] or "_(kein Textkörper)_", ""]
        for inner in one["mails"]:
            lines += write(inner, "Angehängte Mail: " + (inner["subject"] or "(ohne Betreff)"), "#" * min(max(len(level) + 1, 2), 6))
        return lines

    body_path = outdir / "body.md"
    body_path.write_text("\n".join(write(mail, subject, "#")), encoding="utf-8")
    info = {"body": str(body_path), "subject": subject, "attachments": saved, "reader": READER}
    (outdir / "meta.json").write_text(json.dumps(info, ensure_ascii=False, indent=2), encoding="utf-8")
    print(json.dumps(info, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
