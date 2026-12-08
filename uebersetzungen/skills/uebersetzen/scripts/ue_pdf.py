"""PDF with PyMuPDF (commercially licensed): read the text with its fonts, write the translation in its place.

Reading: every text block of a page with its spans (font, size, colour, bold, italic, serif, mono).
Neighbouring spans with the same look are one part; several parts go to the model as ⟦n⟧…⟦/n⟧.

Writing: only the blocks that are translated lose their text (redaction that keeps pictures and
lines); the translation goes into the same box as HTML (insert_htmlbox: wraps, shrinks to fit,
shapes Arabic and other scripts). The font of every part is
  1. the font embedded in the PDF, when it holds every character of the translation (subset fonts
     often lack letters the original did not use, and symbolic fonts have no usable character map),
  2. else a close font of this computer: the same family when installed (Calibri, Arial, Times …),
     else one of its kind (serif, sans serif, monospace) in the same weight and slant,
  3. else a font that holds the script (Arial Unicode, Noto, Microsoft YaHei …).
Colours and sizes come from the original. Untranslated blocks (amounts, dates) stay untouched.
"""
import glob
import os
import re

MARK = re.compile(r"⟦(/?)(\d+)⟧")
SUBSET = re.compile(r"^[A-Z]{6}\+")
BOLD, ITALIC, SERIF, MONO = 16, 2, 4, 8

try:
    import pymupdf as fitz  # PyMuPDF ≥ 1.24
except ImportError:  # pragma: no cover - older name
    try:
        import fitz  # type: ignore
    except ImportError:
        fitz = None


def available():
    return fitz is not None


# ---- reading ---------------------------------------------------------------------------------

def _style(span):
    flags = span.get("flags", 0)
    name = SUBSET.sub("", span.get("font", ""))
    low = name.lower()
    bold = bool(flags & BOLD) or any(w in low for w in ("bold", "black", "heavy", "semibold", "demi"))
    italic = bool(flags & ITALIC) or "italic" in low or "oblique" in low
    mono = bool(flags & MONO) or any(w in low for w in ("courier", "mono", "consolas", "menlo"))
    serif = not mono and (bool(flags & SERIF) or any(w in low for w in ("times", "serif", "georgia", "garamond", "cambria", "minion", "palatino", "book")))
    if "sans" in low:
        serif = False
    return {"font": name, "size": round(span.get("size", 10), 1), "color": span.get("color", 0),
            "bold": bold, "italic": italic, "serif": serif, "mono": mono}


def _same(a, b):
    return all(a[k] == b[k] for k in ("font", "bold", "italic", "color")) and abs(a["size"] - b["size"]) < 0.6


def postscript_name(content):
    """The PostScript name of a font file (what a span names), through fontTools."""
    try:
        import io
        from fontTools.ttLib import TTFont
        return str(TTFont(io.BytesIO(content), lazy=True)["name"].getDebugName(6) or "")
    except Exception:
        return ""


def blocks(path):
    """All text blocks with their parts; raises ValueError for a PDF without text."""
    doc = fitz.open(path)
    out, names = [], {}
    try:
        for number, page in enumerate(doc):
            # A span names the font by its own (PostScript) name, the page by its base font: both lead to it.
            fonts = {}
            for xref, ext, ftype, basefont, _name, _enc in page.get_fonts(full=False):
                fonts.setdefault(SUBSET.sub("", basefont), xref)
                if xref not in names:
                    names[xref] = ""
                    try:
                        content = doc.extract_font(xref)[3]
                        if content:
                            names[xref] = SUBSET.sub("", postscript_name(content) or fitz.Font(fontbuffer=content).name)
                    except Exception:
                        pass
                if names[xref]:
                    fonts.setdefault(names[xref], xref)
            data = page.get_text("dict", flags=fitz.TEXTFLAGS_TEXT & ~fitz.TEXT_PRESERVE_IMAGES)
            for block in data.get("blocks", []):
                if block.get("type") != 0:
                    continue
                parts, lines = [], []
                for line in block.get("lines", []):
                    if line.get("dir", (1, 0))[0] < 0.99:  # rotated text stays as it is
                        parts, lines = [], []
                        break
                    text_line = "".join(s.get("text", "") for s in line.get("spans", []))
                    if not text_line.strip():
                        continue
                    # joined lines: a word split with a hyphen at the end of a line comes together again
                    first = True
                    for span in line.get("spans", []):
                        # a soft hyphen in a PDF's text is drawn: a hyphen at a line's end (joined
                        # below) or a hyphen the font maps to U+00AD (»KD\u00ad4711«)
                        text = span.get("text", "").replace("\u00ad", "-")
                        if not text:
                            continue
                        st = _style(span)
                        if first and parts:
                            prev = parts[-1]
                            if prev["text"].endswith("-") and text[:1].islower():
                                prev["text"] = prev["text"][:-1]
                            elif not prev["text"].endswith(" "):
                                prev["text"] += " "
                        first = False
                        if parts and _same(parts[-1]["style"], st):
                            parts[-1]["text"] += text
                        else:
                            parts.append({"text": text, "style": st, "xref": fonts.get(st["font"], 0)})
                    lines.append(line["bbox"])
                if not parts:
                    continue
                text = re.sub(r"\s+", " ", "".join(p["text"] for p in parts)).strip()
                if not text:
                    continue
                x0 = min(b[0] for b in lines); y0 = min(b[1] for b in lines)
                x1 = max(b[2] for b in lines); y1 = max(b[3] for b in lines)
                for p in parts:
                    p["text"] = re.sub(r"\s+", " ", p["text"])
                out.append({"id": "pdf#%d" % len(out), "page": number, "bbox": [x0, y0, x1, y1], "lines": [list(b) for b in lines],
                            "text": text, "parts": parts})
    finally:
        doc.close()
    return out


def piece(block):
    """What the model gets: one look → plain text; several → ⟦n⟧ marks around each part, the
    spaces between the parts outside the marks."""
    parts = [p for p in block["parts"] if p["text"].strip()]
    if len(parts) <= 1:
        return block["text"]
    out = []
    for n, p in enumerate(parts, 1):
        text = p["text"]
        core = text.strip()
        lead = " " if text[:1].isspace() and out else ""
        trail = " " if text[-1:].isspace() and n < len(parts) else ""
        out.append("%s⟦%d⟧%s⟦/%d⟧%s" % (lead, n, core, n, trail))
    return re.sub(r" {2,}", " ", "".join(out)).strip()


def scanned(path, min_chars=20):
    """Page numbers with (almost) no text but a picture: those need text recognition."""
    doc = fitz.open(path)
    try:
        return [n for n, page in enumerate(doc) if len(page.get_text("text").strip()) < min_chars and page.get_images(full=False)]
    finally:
        doc.close()


# ---- fonts -----------------------------------------------------------------------------------

FONT_DIRS = {
    "darwin": ["/System/Library/Fonts", "/System/Library/Fonts/Supplemental", "/Library/Fonts", os.path.expanduser("~/Library/Fonts")],
    "win32": [os.path.join(os.environ.get("WINDIR", "C:/Windows"), "Fonts"),
              os.path.join(os.environ.get("LOCALAPPDATA", ""), "Microsoft", "Windows", "Fonts")],
    "linux": ["/usr/share/fonts", "/usr/local/share/fonts", os.path.expanduser("~/.local/share/fonts")],
}

# Files per family: regular, bold, italic, bold italic (Windows names first, then macOS, then Linux).
FAMILIES = {
    "arial": [["arial.ttf", "Arial.ttf", "LiberationSans-Regular.ttf"], ["arialbd.ttf", "Arial Bold.ttf", "LiberationSans-Bold.ttf"],
              ["ariali.ttf", "Arial Italic.ttf", "LiberationSans-Italic.ttf"], ["arialbi.ttf", "Arial Bold Italic.ttf", "LiberationSans-BoldItalic.ttf"]],
    "times": [["times.ttf", "Times New Roman.ttf", "LiberationSerif-Regular.ttf"], ["timesbd.ttf", "Times New Roman Bold.ttf", "LiberationSerif-Bold.ttf"],
              ["timesi.ttf", "Times New Roman Italic.ttf", "LiberationSerif-Italic.ttf"], ["timesbi.ttf", "Times New Roman Bold Italic.ttf", "LiberationSerif-BoldItalic.ttf"]],
    "courier": [["cour.ttf", "Courier New.ttf", "LiberationMono-Regular.ttf"], ["courbd.ttf", "Courier New Bold.ttf", "LiberationMono-Bold.ttf"],
                ["couri.ttf", "Courier New Italic.ttf", "LiberationMono-Italic.ttf"], ["courbi.ttf", "Courier New Bold Italic.ttf", "LiberationMono-BoldItalic.ttf"]],
    "calibri": [["calibri.ttf", "Carlito-Regular.ttf"], ["calibrib.ttf", "Carlito-Bold.ttf"], ["calibrii.ttf", "Carlito-Italic.ttf"], ["calibriz.ttf", "Carlito-BoldItalic.ttf"]],
    "cambria": [["cambria.ttc", "Caladea-Regular.ttf"], ["cambriab.ttf", "Caladea-Bold.ttf"], ["cambriai.ttf", "Caladea-Italic.ttf"], ["cambriaz.ttf", "Caladea-BoldItalic.ttf"]],
    "verdana": [["verdana.ttf", "Verdana.ttf"], ["verdanab.ttf", "Verdana Bold.ttf"], ["verdanai.ttf", "Verdana Italic.ttf"], ["verdanaz.ttf", "Verdana Bold Italic.ttf"]],
    "georgia": [["georgia.ttf", "Georgia.ttf"], ["georgiab.ttf", "Georgia Bold.ttf"], ["georgiai.ttf", "Georgia Italic.ttf"], ["georgiaz.ttf", "Georgia Bold Italic.ttf"]],
    "tahoma": [["tahoma.ttf", "Tahoma.ttf"], ["tahomabd.ttf", "Tahoma Bold.ttf"], [], []],
    "segoe": [["segoeui.ttf"], ["segoeuib.ttf"], ["segoeuii.ttf"], ["segoeuiz.ttf"]],
    "dejavusans": [["DejaVuSans.ttf"], ["DejaVuSans-Bold.ttf"], ["DejaVuSans-Oblique.ttf"], ["DejaVuSans-BoldOblique.ttf"]],
    "dejavuserif": [["DejaVuSerif.ttf"], ["DejaVuSerif-Bold.ttf"], ["DejaVuSerif-Italic.ttf"], ["DejaVuSerif-BoldItalic.ttf"]],
    "dejavumono": [["DejaVuSansMono.ttf"], ["DejaVuSansMono-Bold.ttf"], ["DejaVuSansMono-Oblique.ttf"], ["DejaVuSansMono-BoldOblique.ttf"]],
}
ALIASES = [("helvetica", "arial"), ("arial", "arial"), ("liberationsans", "arial"), ("times", "times"), ("liberationserif", "times"),
           ("courier", "courier"), ("calibri", "calibri"), ("carlito", "calibri"), ("cambria", "cambria"), ("verdana", "verdana"),
           ("georgia", "georgia"), ("tahoma", "tahoma"), ("segoe", "segoe")]
KIND = {"sans": ["arial", "segoe", "dejavusans"], "serif": ["times", "georgia", "dejavuserif"], "mono": ["courier", "dejavumono"]}
# Fonts for scripts the fonts above lack (CJK, Arabic, Hebrew, Thai …).
WIDE = ["Arial Unicode.ttf", "ArialUnicodeMS.ttf", "arialuni.ttf", "msyh.ttc", "YuGothR.ttc", "malgun.ttf", "PingFang.ttc",
        "Hiragino Sans GB.ttc", "NotoSans-Regular.ttf", "NotoSansCJK-Regular.ttc", "GeezaPro.ttc", "segoeui.ttf", "DejaVuSans.ttf"]

_index = None


def _files():
    global _index
    if _index is None:
        _index = {}
        key = "win32" if os.name == "nt" else ("darwin" if os.uname().sysname == "Darwin" else "linux")
        for root in FONT_DIRS[key]:
            for f in glob.glob(os.path.join(root, "**", "*.tt[fc]"), recursive=True) + glob.glob(os.path.join(root, "**", "*.otf"), recursive=True):
                _index.setdefault(os.path.basename(f).lower(), f)
    return _index


def _find(names):
    files = _files()
    for n in names:
        if n.lower() in files:
            return files[n.lower()]
    return ""


_fonts = {}
_clean = {}


# A character that shares its glyph with a plain one: the written PDF maps the glyph back to the
# last of them, so a reader gets a no-break space for every space and a soft hyphen (U+00AD) for
# every hyphen (»KD\u00ad4711\u00ad0815«, beta 71) – search and copy then find nothing.
SHARED = {0xA0: 0x20, 0xAD: 0x2D}


def clean(data):
    """The font without the characters of SHARED that only repeat the glyph of the plain one."""
    key = hash(data)
    if key not in _clean:
        _clean[key] = data
        try:
            import io
            from fontTools.ttLib import TTFont
            font = TTFont(io.BytesIO(data), lazy=False)
            changed = False
            for table in font["cmap"].tables:
                if not table.isUnicode():
                    continue
                for twin, plain in SHARED.items():
                    if twin in table.cmap and table.cmap.get(plain) == table.cmap[twin]:
                        del table.cmap[twin]
                        changed = True
            if changed:
                buf = io.BytesIO()
                font.save(buf)
                _clean[key] = buf.getvalue()
        except Exception:
            pass  # without fontTools or for a collection (.ttc): as it is
    return _clean[key]


def font_bytes(path):
    with open(path, "rb") as handle:
        data = handle.read()
    return data if path.lower().endswith(".ttc") else clean(data)


def _font(path=None, buffer=None, key=None):
    k = key or path
    if k not in _fonts:
        try:
            _fonts[k] = fitz.Font(fontfile=path) if path else fitz.Font(fontbuffer=buffer)
        except Exception:
            _fonts[k] = None
    return _fonts[k]


def covers(font, text):
    return font is not None and all(ch.isspace() or font.has_glyph(ord(ch)) for ch in text)


def system_font(style, text):
    """A font file of this computer close to the style that holds every character of text."""
    variant = (1 if style["bold"] else 0) + (2 if style["italic"] else 0)
    low = re.sub(r"[^a-z]", "", style["font"].lower())
    families = [fam for alias, fam in ALIASES if alias in low]
    families += KIND["mono" if style["mono"] else "serif" if style["serif"] else "sans"]
    for fam in families:
        names = FAMILIES[fam]
        for v in (variant, variant & 1, 0):  # bold italic → bold → regular
            path = _find(names[v]) if names[v] else ""
            if path and covers(_font(path), text):
                return path, v != variant
    for name in WIDE:
        path = _find([name])
        if path and covers(_font(path), text):
            return path, True
    return "", True


# ---- writing ---------------------------------------------------------------------------------

def _split(text, count):
    """[(part number or 0 for text between the marks, text)] when every part came back, else None."""
    pieces, seen, at = [], set(), 0
    for m in re.finditer(r"⟦(\d+)⟧(.*?)⟦/\1⟧", text, re.S):
        if m.start() > at:
            pieces.append((0, MARK.sub("", text[at:m.start()])))
        number = int(m.group(1))
        if 1 <= number <= count:
            seen.add(number)
        pieces.append((number, MARK.sub("", m.group(2))))
        at = m.end()
    if at < len(text):
        pieces.append((0, MARK.sub("", text[at:])))
    return pieces if count > 1 and len(seen) == count else None


def _css_color(value):
    return "#%06x" % (value & 0xFFFFFF)


def _esc(s):
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


RTL = re.compile(r"[\u0590-\u08ff\ufb1d-\ufdff\ufe70-\ufefc]")


def write(path, items, target, report=None):
    """items: the blocks from blocks() with "new" (the translation, maybe with marks). Writes target."""
    doc = fitz.open(path)
    used = {}
    report = report if report is not None else {}
    report.setdefault("embedded", 0); report.setdefault("system", 0); report.setdefault("fallback", 0)
    try:
        by_page, flows = {}, {}
        for b in items:
            if b.get("flow"):
                flows.setdefault(b["page"], []).append(b)
            elif b.get("new") is not None and b["new"] != b["text"]:
                by_page.setdefault(b["page"], []).append(b)
        for number, blocks in flows.items():
            flow_page(doc[number], blocks)
        for number, todo in by_page.items():
            page = doc[number]
            scans = [b for b in todo if b.get("scan")]
            todo = [b for b in todo if not b.get("scan")]
            if scans:
                pix = fitz.Pixmap(scans[0]["png"])
                for b in scans:
                    scan_block(page, pix, b)
            for b in todo:
                for box in b["lines"]:
                    page.add_redact_annot(fitz.Rect(box), fill=False)
            if todo:
                page.apply_redactions(images=fitz.PDF_REDACT_IMAGE_NONE, graphics=fitz.PDF_REDACT_LINE_ART_NONE)
            for b in todo:
                parts = [p for p in b["parts"] if p["text"].strip()]
                split = _split(b["new"], len(parts)) if len(parts) > 1 else None
                main = max(parts, key=lambda p: len(p["text"]))
                if split is None:
                    # without marks: the whole block in the look of its longest part
                    pairs = [(main, MARK.sub("", b["new"]))]
                else:
                    # text between the marks takes the look of the part before it
                    pairs, before = [], parts[0]
                    for number, t in split:
                        p = parts[number - 1] if number else before
                        before = p
                        pairs.append((p, t))
                archive, faces, html = fitz.Archive(), [], []
                for p, t in pairs:
                    st, family = p["style"], None
                    embedded = None
                    if p.get("xref"):
                        key = ("x", path, p["xref"])
                        if key not in used:
                            try:
                                name, ext, _t, content = doc.extract_font(p["xref"])
                                used[key] = (content if content and ext in ("ttf", "otf", "cff", "ttc") else None)
                            except Exception:
                                used[key] = None
                        if used[key] and covers(_font(buffer=used[key], key=key), t):
                            embedded = clean(used[key])
                    if embedded:
                        family = "e%d" % p["xref"]
                        archive.add(embedded, family + ".font")
                        faces.append("@font-face {font-family: %s; src: url(%s.font);}" % (family, family))
                        report["embedded"] += 1
                        weight = style = ""  # the embedded font already has its weight and slant
                    else:
                        file, approx = system_font(st, t)
                        if file:
                            family = "s%d" % (abs(hash(file)) % 10 ** 8)
                            archive.add(font_bytes(file), family + os.path.splitext(file)[1])
                            faces.append("@font-face {font-family: %s; src: url(%s%s);}" % (family, family, os.path.splitext(file)[1]))
                            report["system" if not approx else "fallback"] += 1
                            # the file has the weight and slant, unless it is a stand-in for them
                            weight = "font-weight: bold;" if st["bold"] and approx else ""
                            style = "font-style: italic;" if st["italic"] and approx else ""
                        else:
                            family = "sans-serif" if not st["serif"] else "serif"
                            report["fallback"] += 1
                            weight = "font-weight: bold;" if st["bold"] else ""
                            style = "font-style: italic;" if st["italic"] else ""
                    html.append('<span style="font-family: %s; font-size: %.1fpt; color: %s; %s%s">%s</span>' % (
                        family, st["size"], _css_color(st["color"]), weight, style, _esc(t)))
                body = "".join(html)
                direction = ' dir="rtl"' if RTL.search(b["new"]) else ""
                rect = fitz.Rect(b["bbox"])
                rect.x1 = min(page.rect.x1 - 2, rect.x1 + max(4, rect.width * 0.04))  # a little air on the right
                rect.y1 = rect.y1 + 2
                css = "\n".join(faces) + "\n* {margin: 0; padding: 0; line-height: 1.15;}"
                page.insert_htmlbox(rect, "<div%s>%s</div>" % (direction, body), css=css, archive=archive, scale_low=0.35)
        doc.subset_fonts()
        doc.save(target, garbage=3, deflate=True)
    finally:
        doc.close()
    return report


# ---- scanned pages and pictures ---------------------------------------------------------------

def render_page(path, number, dpi=200, out_png=None):
    doc = fitz.open(path)
    try:
        pix = doc[number].get_pixmap(dpi=dpi)
        pix.save(out_png)
        return doc[number].rect.width, doc[number].rect.height, pix.width, pix.height
    finally:
        doc.close()


def _background(pix, rect):
    """The colour around a box in a picture (median of its edge), for covering the old text."""
    xs = [int(rect.x0) - 2, int(rect.x1) + 2]
    ys = [int(rect.y0) - 2, int(rect.y1) + 2]
    samples = []
    for x in range(max(0, int(rect.x0)), min(pix.width - 1, int(rect.x1)), 4):
        for y in ys:
            if 0 <= y < pix.height:
                samples.append(pix.pixel(x, y)[:3])
    for y in range(max(0, int(rect.y0)), min(pix.height - 1, int(rect.y1)), 4):
        for x in xs:
            if 0 <= x < pix.width:
                samples.append(pix.pixel(x, y)[:3])
    if not samples:
        return (1, 1, 1)
    samples.sort(key=sum)
    r, g, bl = samples[len(samples) // 2]
    return (r / 255, g / 255, bl / 255)


def _ink(pix, rect, back):
    """The darkest colour inside a box: the colour of its text."""
    best, dark = (0, 0, 0), 10 ** 9
    for x in range(max(0, int(rect.x0)), min(pix.width - 1, int(rect.x1)), 3):
        for y in range(max(0, int(rect.y0)), min(pix.height - 1, int(rect.y1)), 3):
            px = pix.pixel(x, y)[:3]
            if sum(px) < dark:
                dark, best = sum(px), px
    return "#%02x%02x%02x" % best


def scan_block(page, pix, b):
    """One recognised block of a scanned page: its lines covered in the colour around them, the
    translation written on top in the colour of the old text, as real text."""
    sx, sy = pix.width / page.rect.width, pix.height / page.rect.height
    r = fitz.Rect(b["bbox"])
    pr = fitz.Rect(r.x0 * sx, r.y0 * sy, r.x1 * sx, r.y1 * sy)
    back = _background(pix, pr)
    ink = _ink(pix, pr, back)
    for line in b.get("lines", [b["bbox"]]):
        page.draw_rect(fitz.Rect(line) + (-1, -1, 1, 1), color=None, fill=back, overlay=True)
    file, _ = system_font({"font": "", "bold": False, "italic": False, "serif": b.get("serif", False), "mono": False}, b["new"])
    archive, css = fitz.Archive(), "* {margin:0; padding:0; line-height: 1.15;}"
    family = "sans-serif"
    if file:
        archive.add(font_bytes(file), "f" + os.path.splitext(file)[1])
        css = "@font-face {font-family: f; src: url(f%s);}\n" % os.path.splitext(file)[1] + css
        family = "f"
    direction = ' dir="rtl"' if RTL.search(b["new"]) else ""
    html = '<div%s style="font-family: %s; font-size: %.1fpt; color: %s;">%s</div>' % (direction, family, b.get("size", 11), ink, _esc(b["new"]))
    rect = fitz.Rect(r.x0, r.y0, min(page.rect.x1 - 2, r.x1 + max(4, r.width * 0.05)), r.y1 + 2)
    page.insert_htmlbox(rect, html, css=css, archive=archive, scale_low=0.35)


def flow_page(page, blocks):
    """Text recognised without places (the router): the page covered in white, the paragraphs (the
    translation, else the original) written on it from the top, made smaller where needed."""
    if not any(b.get("new") is not None and b["new"] != b["text"] for b in blocks):
        return
    texts = [b["new"] if b.get("new") is not None else b["text"] for b in blocks]
    page.draw_rect(page.rect, color=None, fill=(1, 1, 1), overlay=True)
    file, _ = system_font({"font": "", "bold": False, "italic": False, "serif": False, "mono": False}, " ".join(texts))
    archive, css = fitz.Archive(), "* {margin:0; padding:0; line-height: 1.2;} p {margin-bottom: 0.6em;}"
    family = "sans-serif"
    if file:
        archive.add(font_bytes(file), "f" + os.path.splitext(file)[1])
        css = "@font-face {font-family: f; src: url(f%s);}\n" % os.path.splitext(file)[1] + css
        family = "f"
    body = "".join('<p%s>%s</p>' % (' dir="rtl"' if RTL.search(t) else "", _esc(t)) for t in texts)
    margin = min(page.rect.width, page.rect.height) * 0.07
    page.insert_htmlbox(page.rect + (margin, margin, -margin, -margin),
                        '<div style="font-family: %s; font-size: 11pt; color: #000;">%s</div>' % (family, body),
                        css=css, archive=archive, scale_low=0.2)


def write_scan(pages, target, kind, source_image=None):
    """pages: [{"png": rendered page, "width"/"height" in points, "blocks": [{"bbox" in points, "new", "size"}]}].
    kind ".pdf": a PDF with the scan as picture, the old lines covered in their background colour
    and the translation as real (searchable) text on top; an image kind: the same, as a picture."""
    doc = fitz.open()
    for pg in pages:
        page = doc.new_page(width=pg["width"], height=pg["height"])
        page.insert_image(page.rect, filename=pg["png"])
        pix = fitz.Pixmap(pg["png"])
        for b in pg["blocks"]:
            if not b.get("flow") and b.get("new") is not None and b["new"] != b["text"]:
                scan_block(page, pix, b)
        flow_page(page, [b for b in pg["blocks"] if b.get("flow")])
    if kind == ".pdf":
        doc.subset_fonts()
        doc.save(target, garbage=3, deflate=True)
    else:
        # one picture: the page drawn again in the size of the original
        page = doc[0]
        pix = fitz.Pixmap(pages[0]["png"])
        out = page.get_pixmap(matrix=fitz.Matrix(pix.width / page.rect.width, pix.height / page.rect.height))
        if kind in (".jpg", ".jpeg"):
            out.save(target, output="jpg", jpg_quality=90)
        else:
            out.save(target, output="png" if kind == ".png" else kind.strip("."))
    doc.close()
