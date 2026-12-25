"""Check an SVG and render it to PNG (and on request PDF).

Usage: render.py <file.svg> [--out <file.png or folder>] [--scale 2] [--pdf]

Prints "ok: <path>" per written file. On an error it prints one line
"error: ..." and exits with 1. Messages are ASCII; a character the console
cannot show is written as an escape, never an error.
"""

import argparse
import re
import struct
import sys
import xml.etree.ElementTree as ET
import zlib
from pathlib import Path


for _stream in (sys.stdout, sys.stderr):
    # Never crash on a console that cannot show a character (Windows code pages); messages are ASCII,
    # only file paths of the user may hold other characters.
    _stream.reconfigure(errors="backslashreplace")


def say(text, stream=sys.stdout):
    print(text, file=stream, flush=True)


def fail(text):
    say("error: " + text, sys.stderr)
    sys.exit(1)


def length(value):
    """'875', '875px' -> 875.0; other units or nothing -> None."""
    m = re.fullmatch(r"\s*([0-9]*\.?[0-9]+)\s*(px)?\s*", value or "")
    return float(m.group(1)) if m else None


def svg_size(svg_file):
    try:
        root = ET.parse(svg_file).getroot()
    except ET.ParseError as e:
        fail(f"invalid XML in {svg_file.name}: {e}")
    if root.tag.rsplit("}", 1)[-1] != "svg":
        fail(f"root element of {svg_file.name} is not <svg>")
    w, h = length(root.get("width")), length(root.get("height"))
    if not (w and h):
        parts = re.split(r"[\s,]+", (root.get("viewBox") or "").strip())
        if len(parts) != 4:
            fail("the <svg> element has no size: give it width and height in px or a viewBox (assets/icons.svg is a library, not a picture)")
        w, h = float(parts[2]), float(parts[3])
    if w <= 0 or h <= 0:
        fail("width and height must be greater than 0")
    return w, h


def rgba_rows(png):
    """Pixel rows of an 8-bit RGBA PNG as written by resvg."""
    pos, idat = 8, b""
    while pos < len(png):
        size, kind = struct.unpack(">I4s", png[pos:pos + 8])
        if kind == b"IHDR":
            width, height, depth, ctype = struct.unpack(">IIBB", png[pos + 8:pos + 18])
        elif kind == b"IDAT":
            idat += png[pos + 8:pos + 8 + size]
        pos += 12 + size
    if depth != 8 or ctype != 6:
        return []
    raw, stride, prev, rows = zlib.decompress(idat), width * 4, bytearray(width * 4), []
    for y in range(height):
        f, line = raw[y * (stride + 1)], bytearray(raw[y * (stride + 1) + 1:(y + 1) * (stride + 1)])
        for i in range(stride):
            a = line[i - 4] if i >= 4 else 0
            b, c = prev[i], prev[i - 4] if i >= 4 else 0
            if f == 1:
                line[i] = (line[i] + a) & 255
            elif f == 2:
                line[i] = (line[i] + b) & 255
            elif f == 3:
                line[i] = (line[i] + (a + b) // 2) & 255
            elif f == 4:
                pa, pb, pc = abs(b - c), abs(a - c), abs(a + b - 2 * c)
                line[i] = (line[i] + (a if pa <= pb and pa <= pc else b if pb <= pc else c)) & 255
        rows.append(line)
        prev = line
    return rows


def nearly_empty(svg_file):
    """True when a small render is almost one colour (drawing only in <defs> or off the page)."""
    import resvg_py

    try:
        rows = rgba_rows(bytes(resvg_py.svg_to_bytes(svg_path=str(svg_file), width=160)))
    except Exception:
        return False
    pixels = [tuple(r[i:i + 4]) for r in rows for i in range(0, len(r), 4)]
    if not pixels:
        return False
    base = max(set(pixels), key=pixels.count)
    other = sum(1 for p in pixels if max(abs(p[k] - base[k]) for k in range(4)) > 24)
    return other < 0.005 * len(pixels)


def render_png(svg_file, out, scale, w, h):
    import resvg_py  # system fonts are loaded: Segoe UI (Windows), Helvetica Neue (macOS), Arial

    try:
        data = bytes(resvg_py.svg_to_bytes(svg_path=str(svg_file), zoom=scale,
                                           sans_serif_family="Arial", resources_dir=str(svg_file.parent)))
    except Exception as e:
        fail(f"rendering failed: {e}")
    out.write_bytes(data)
    pw, ph = struct.unpack(">II", data[16:24]) if data[:8] == b"\x89PNG\r\n\x1a\n" else (0, 0)
    say(f"ok: {out}  ({pw}x{ph} px, {len(data) // 1024} KB, SVG {w:g}x{h:g} at {scale:g}x)")
    if pw < w * scale * 0.9 or ph < h * scale * 0.9:
        say(f"warning: the PNG is smaller than the SVG size times {scale:g}. Check width, height and viewBox.")
    if nearly_empty(svg_file):
        say("warning: the picture is almost empty. Is the drawing only in <defs>, outside the viewBox or in white on white?")


def render_pdf(svg_file, out, w, h):
    import typst

    # 1 px = 0.75 pt; one page exactly the size of the SVG
    name = svg_file.name.replace("\\", "\\\\").replace('"', '\\"')
    source = (f'#set page(width: {w * 0.75:g}pt, height: {h * 0.75:g}pt, margin: 0pt)\n'
              f'#image("{name}", width: 100%, height: 100%)\n')
    try:
        typst.compile(source.encode("utf-8"), output=str(out), root=str(svg_file.parent))
    except Exception as e:
        fail(f"PDF failed: {e}")
    say(f"ok: {out}  ({out.stat().st_size // 1024} KB)")


def main():
    p = argparse.ArgumentParser(description="Check an SVG and render it to PNG (and PDF).")
    p.add_argument("svg")
    p.add_argument("--out", help="PNG file or folder (default: beside the SVG)")
    p.add_argument("--scale", type=float, default=2.0, help="PNG zoom, 1 to 4 (default 2)")
    p.add_argument("--like", help=argparse.SUPPRESS)  # the plugin: at the zoom of this PNG, to compare both
    p.add_argument("--pdf", action="store_true", help="also write a PDF beside the PNG")
    a = p.parse_args()

    svg_file = Path(a.svg).resolve()
    if not svg_file.is_file():
        fail(f"file not found: {a.svg}")
    if not 1 <= a.scale <= 4:
        fail("--scale must be between 1 and 4")
    out = Path(a.out).resolve() if a.out else svg_file.with_suffix(".png")
    if a.out and (out.is_dir() or a.out.endswith(("/", "\\")) or not out.suffix):  # a folder, as diagramm.py takes it
        out = out / (svg_file.stem + ".png")
    out.parent.mkdir(parents=True, exist_ok=True)

    w, h = svg_size(svg_file)
    if a.like:
        a.scale = struct.unpack(">I", Path(a.like).read_bytes()[16:20])[0] / w
    render_png(svg_file, out, a.scale, w, h)
    if a.pdf:
        render_pdf(svg_file, out.with_suffix(".pdf"), w, h)


if __name__ == "__main__":
    main()
