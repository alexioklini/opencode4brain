#!/usr/bin/env python3
"""OCR for scanned PDFs and images through a vision model behind the LLM router.

Called by markitdown_convert.py when `ocr.mode` is `router`:

    uv run --with pypdfium2 --with pillow python ocr_router.py <source> <target.md>

The settings arrive as JSON on stdin (model, base_url, api_key, max_pages, dpi,
prompt, timeout), so the API key never shows up in a process list. Every page
goes to POST <base_url>/chat/completions as one image; the answers are joined
into one Markdown file. The last line on stdout is a JSON object.
"""

from __future__ import annotations

import base64
import io
import json
import sys
import urllib.error
import urllib.request
from pathlib import Path

PROMPT = (
    "Gib den gesamten Text dieser Seite wörtlich als Markdown wieder: Überschriften, "
    "Absätze, Listen und Tabellen in ihrer Reihenfolge. Nichts weglassen, nichts "
    "ergänzen, nichts übersetzen, kein Kommentar. Ist die Seite leer, antworte mit "
    "einer leeren Antwort."
)
MAX_SIDE = 2200  # pixels; larger pages are scaled down before sending


def fail(message: str, code: int = 2) -> int:
    print(f"ocr_router: {message}", file=sys.stderr)
    return code


def png_bytes(image) -> bytes:
    if image.mode not in ("RGB", "L"):
        image = image.convert("RGB")
    longest = max(image.size)
    if longest > MAX_SIDE:
        scale = MAX_SIDE / longest
        image = image.resize((max(1, int(image.width * scale)), max(1, int(image.height * scale))))
    buffer = io.BytesIO()
    image.save(buffer, format="PNG", optimize=True)
    return buffer.getvalue()


def pages_of(source: Path, dpi: int, max_pages: int) -> list[bytes]:
    from PIL import Image

    if source.suffix.lower() == ".pdf":
        import pypdfium2 as pdfium

        document = pdfium.PdfDocument(str(source))
        count = len(document)
        if count > max_pages:
            raise ValueError(f"{count} pages, more than ocr.max_pages ({max_pages})")
        return [png_bytes(document[index].render(scale=dpi / 72).to_pil()) for index in range(count)]

    image = Image.open(source)
    frames = getattr(image, "n_frames", 1)
    if frames > max_pages:
        raise ValueError(f"{frames} pages, more than ocr.max_pages ({max_pages})")
    result = []
    for index in range(frames):
        image.seek(index)
        result.append(png_bytes(image.copy()))
    return result


def recognise(page: bytes, settings: dict) -> str:
    body = {
        "model": settings["model"],
        "max_tokens": int(settings.get("max_tokens") or 8000),
        "messages": [{"role": "user", "content": [
            {"type": "text", "text": settings.get("prompt") or PROMPT},
            {"type": "image_url", "image_url": {"url": "data:image/png;base64," + base64.b64encode(page).decode()}},
        ]}],
    }
    headers = {"Content-Type": "application/json"}
    if settings.get("api_key"):
        headers["Authorization"] = "Bearer " + settings["api_key"]
    request = urllib.request.Request(
        settings["base_url"].rstrip("/") + "/chat/completions",
        data=json.dumps(body).encode("utf-8"), headers=headers,
    )
    try:
        with urllib.request.urlopen(request, timeout=float(settings.get("timeout") or 180)) as response:
            data = json.load(response)
    except urllib.error.HTTPError as error:
        detail = error.read().decode("utf-8", "replace")[:300]
        raise RuntimeError(f"router answered {error.code}: {detail}") from error
    except (urllib.error.URLError, TimeoutError, OSError) as error:
        raise RuntimeError(f"router not reachable: {error}") from error
    try:
        content = data["choices"][0]["message"].get("content")
    except (KeyError, IndexError, TypeError, AttributeError) as error:
        raise RuntimeError("router answer has no message content") from error
    if isinstance(content, list):
        content = "".join(part.get("text", "") for part in content if isinstance(part, dict))
    return str(content or "").strip()


def main(argv: list[str]) -> int:
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    if len(argv) != 2:
        return fail("usage: ocr_router.py <source> <target.md> (settings as JSON on stdin)")
    source, target = Path(argv[0]), Path(argv[1])
    try:
        settings = json.load(sys.stdin)
    except ValueError as error:
        return fail(f"settings are not JSON: {error}")
    if not settings.get("model") or not settings.get("base_url"):
        return fail("ocr.model and ocr.base_url are required")

    try:
        pages = pages_of(source, int(settings.get("dpi") or 150), int(settings.get("max_pages") or 50))
    except ValueError as error:
        return fail(f"{source.name}: {error}", 4)
    except Exception as error:  # unreadable or damaged file
        return fail(f"{source.name}: cannot be rendered: {error}", 4)

    parts: list[str] = []
    empty = 0
    for number, page in enumerate(pages, 1):
        try:
            text = recognise(page, settings)
        except RuntimeError as error:
            return fail(f"{source.name}, page {number}: {error}", 5)
        if not text:
            empty += 1
            continue
        parts.append(f"## Seite {number}\n\n{text}" if len(pages) > 1 else text)
    if not parts:
        return fail(f"{source.name}: the model found no text on {len(pages)} page(s)", 6)

    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text("\n\n".join(parts) + "\n", encoding="utf-8")
    print(json.dumps({"pages": len(pages), "empty_pages": empty, "model": settings["model"],
                      "chars": target.stat().st_size}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
