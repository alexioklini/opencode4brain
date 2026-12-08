#!/usr/bin/env python3
"""Translate documents and keep their layout (skill uebersetzen, plugin opencode-uebersetzungen).

Office files and text need only the Python standard library. PDF, pictures and scans use PyMuPDF
(commercially licensed) and the text recognition of the computer (ue_ocr.py); without PyMuPDF a PDF
is written with pypdf and reportlab in one plain font.
The text is cut into numbered pieces, someone translates the pieces (the local model through
brain-setup, or the model of a chat with this skill), and the translated pieces are written back
into a copy of the file. Nothing in this script talks to a model or to the network.

    uebersetzen.py extract <file> <work folder>       pieces into teil-1.json, teil-2.json, …
    uebersetzen.py check <work folder>                which pieces still lack a translation
    uebersetzen.py apply <file> <work folder> <out>   the translated copy (never over a file)

A piece is one paragraph (Word, PowerPoint), one text cell (Excel) or one block of lines (text,
Markdown, PDF). Parts of a paragraph with their own formatting (bold, italic, a link) are marked
⟦1⟧…⟦/1⟧ in "text"; a translation that keeps the marks keeps the formatting of each part, one
without them goes into the first part, the others are emptied. "plain" is the same text without
marks, for translators that cannot keep them.

Word (.docx), PowerPoint (.pptx) and Excel (.xlsx) are copied as they are; only the text inside
the paragraphs changes, so pictures, tables, styles and page layout stay. Text and Markdown keep
their lines between the pieces. A PDF stays a PDF: the text of every translated block is taken
out and written anew at its place, in the size that fits, in the embedded font when it holds the
letters, else in a close font of the computer (ue_pdf.py). A scanned page and a picture are read
by text recognition; the old lines are covered in their background colour and the translation
written on top (searchable text in a PDF). Asked for .docx, a PDF or a picture becomes a Word file.
Pieces without words (numbers, amounts, web and e-mail addresses) are not asked for and stay.

Output: one line of JSON on stdout ({"ok": true, …} or {"ok": false, "error": "…"}).
"""

import html
import json
import os
import re
import sys
import zipfile

PART_PIECES = 40      # pieces per part file
PART_CHARS = 6000     # characters per part file (a long paragraph still goes alone)
MAX_BYTES = 30 << 20  # the file to translate
MAX_UNPACKED = 300 << 20
MARK = re.compile(r"⟦(/?)(\d+)⟧")

OOXML = {
    # kind: [(members to translate, paragraph tag, run tag, run-properties tag, text tag)]
    ".docx": [(re.compile(r"^word/(document|header\d*|footer\d*|footnotes|endnotes|comments)\.xml$"), "w:p", "w:r", "w:rPr", "w:t")],
    ".pptx": [(re.compile(r"^ppt/(slides/slide\d+|notesSlides/notesSlide\d+)\.xml$"), "a:p", "a:r", "a:rPr", "a:t")],
    # Excel: the shared texts, and texts written into a sheet itself (inline strings).
    ".xlsx": [(re.compile(r"^xl/sharedStrings\.xml$"), "si", "r", "rPr", "t"),
              (re.compile(r"^xl/worksheets/sheet\d+\.xml$"), "is", "r", "rPr", "t")],
}


def soft_hyphens(text):
    """A soft hyphen (U+00AD) at a line's end is a hyphen (the lines are joined as »Kredit-« »rahmen«);
    inside a word it is dropped: it is invisible and the model wrote it as »­« into the translation."""
    return re.sub("\u00ad\\s*$", "-", text).replace("\u00ad", "")

def spec_for(kind, name):
    for spec in OOXML[kind]:
        if spec[0].match(name):
            return spec
    return None
TEXT = (".txt", ".md", ".markdown")
IMAGES = (".png", ".jpg", ".jpeg", ".tif", ".tiff", ".heic", ".bmp")
SCAN_DPI = 200
HERE = os.path.dirname(os.path.abspath(__file__))
if HERE not in sys.path:
    sys.path.insert(0, HERE)


class Problem(Exception):
    pass


def out(data, code=0):
    sys.stdout.write(json.dumps(data, ensure_ascii=False) + "\n")
    sys.exit(code)


def natural(name):
    return [int(x) if x.isdigit() else x for x in re.split(r"(\d+)", name)]


# ---- Office files ---------------------------------------------------------------------------

def tag_pattern(para, run, props, text):
    names = "|".join(re.escape(x) for x in (para, run, props, text))
    # <name …>, </name>, <name …/>; text elements with their content in one match.
    return re.compile(
        r"<(?P<tt>%s)(?P<ta>(?:\s[^>]*)?)>(?P<tx>[^<]*)</%s>|<(?P<tt2>%s)(?:\s[^>]*)?/>|<(?P<close>/?)(?P<name>%s)(?P<rest>(?:\s[^>]*)?)>"
        % (re.escape(text), re.escape(text), re.escape(text), names)
    )


def paragraphs(xml, spec):
    """The paragraphs of one XML part: [[(start, end, attrs, text, props), …], …] for the text elements."""
    _, para, run, props, text = spec
    pattern = tag_pattern(para, run, props, text)
    found, stack, run_props, i = [], [], "", 0
    while True:
        m = pattern.search(xml, i)
        if not m:
            break
        i = m.end()
        if m.group("tt"):
            if stack:
                stack[-1].append((m.start("tx"), m.end("tx"), m.group("ta"), html.unescape(m.group("tx")), run_props, m.start(), m.end()))
            continue
        if m.group("tt2"):
            continue
        name, closing, rest = m.group("name"), m.group("close") == "/", m.group("rest") or ""
        if name == para:
            if rest.rstrip().endswith("/"):
                continue
            if closing:
                if stack:
                    items = stack.pop()
                    if any(x[3].strip() for x in items):
                        found.append(items)
            else:
                stack.append([])
        elif name == run and not closing:
            run_props = ""
        elif name == props and not closing:
            if rest.rstrip().endswith("/"):
                run_props = m.group(0)
            else:
                end = xml.find("</" + props + ">", m.end())
                run_props = xml[m.start(): end] if end >= 0 else m.group(0)
                # properties hold no text elements; go on after them
                i = max(i, end) if end >= 0 else i
    return found


def groups(items):
    """Neighbouring text elements with the same formatting form one part of the paragraph."""
    out_groups = []
    for index, item in enumerate(items):
        if out_groups and out_groups[-1]["props"] == item[4]:
            out_groups[-1]["items"].append(index)
        else:
            out_groups.append({"props": item[4], "items": [index]})
    return out_groups


NOTHING = re.compile(r"^\s*(?:https?://\S+|www\.\S+|[\w.+-]+@[\w-]+(?:\.[\w-]+)+|[\W\d_]*)\s*$")


def translatable(plain):
    """False for a piece without words: numbers, amounts, dates, web and e-mail addresses."""
    return not NOTHING.match(plain)


def piece_text(items):
    parts = groups(items)
    texts = ["".join(items[i][3] for i in g["items"]) for g in parts]
    plain = "".join(texts)
    if len([t for t in texts if t.strip()]) <= 1:
        return plain, plain
    tagged = "".join("⟦%d⟧%s⟦/%d⟧" % (n + 1, t, n + 1) for n, t in enumerate(texts))
    return tagged, plain


def split_marked(text, count):
    """The parts of a translation with marks, or None when they do not fit the original."""
    parts, pos, opened = {}, 0, None
    for m in MARK.finditer(text):
        closing, number = m.group(1) == "/", int(m.group(2))
        if not closing:
            if opened is not None or text[pos:m.start()].strip():
                return None
            opened, pos = number, m.end()
        else:
            if opened != number:
                return None
            parts[number] = parts.get(number, "") + text[pos:m.start()]
            opened, pos = None, m.end()
    if opened is not None or text[pos:].strip() or not parts:
        return None
    if any(n < 1 or n > count for n in parts):
        return None
    return [parts.get(n + 1, "") for n in range(count)]


def office_members(path, kind):
    try:
        archive = zipfile.ZipFile(path)
    except zipfile.BadZipFile:
        raise Problem("Die Datei ist beschädigt oder keine %s-Datei." % kind[1:].upper())
    total = 0
    for info in archive.infolist():
        total += info.file_size
        name = info.filename
        if name.startswith("/") or ".." in name.split("/"):
            raise Problem("Die Datei enthält ungültige Pfade.")
    if total > MAX_UNPACKED:
        raise Problem("Die Datei ist ausgepackt zu groß.")
    return archive


def office_extract(path, kind):
    pieces = []
    with office_members(path, kind) as archive:
        names = sorted((n for n in archive.namelist() if spec_for(kind, n)), key=natural)
        for name in names:
            spec = spec_for(kind, name)
            xml = archive.read(name).decode("utf-8")
            for number, items in enumerate(paragraphs(xml, spec)):
                text, plain = piece_text(items)
                if translatable(plain):
                    pieces.append({"id": "%s#%d" % (name, number), "text": text, "plain": plain})
    return pieces


def write_text_element(attrs, text, kind):
    value = html.escape(text, quote=False)
    if kind == ".docx" and "xml:space" not in attrs and text != text.strip():
        attrs += ' xml:space="preserve"'
    return attrs, value


AUTOFIT = re.compile(r"<a:(?:normAutofit|spAutoFit|noAutofit)\b")


def add_autofit(xml):
    """Text boxes without a fitting rule get »shrink text on overflow« (PowerPoint applies it)."""
    def body(m):
        whole = m.group(0)
        if whole.endswith("/>"):
            return whole[:-2] + "><a:normAutofit/></a:bodyPr>"
        end = xml.find("</a:bodyPr>", m.end())
        inner = xml[m.end():end] if end >= 0 else ""
        if AUTOFIT.search(inner) or "<a:prstTxWarp" in inner:
            return whole
        return whole + "<a:normAutofit/>"
    return re.sub(r"<a:bodyPr\b[^>]*>", body, xml)


def office_apply(path, kind, translated, target):
    with office_members(path, kind) as archive, zipfile.ZipFile(target + ".part", "w", zipfile.ZIP_DEFLATED) as copy:
        done = 0
        for info in archive.infolist():
            data = archive.read(info.filename)
            spec = spec_for(kind, info.filename)
            if spec:
                text_tag = spec[4]
                xml = data.decode("utf-8")
                edits, grown = [], False
                for number, items in enumerate(paragraphs(xml, spec)):
                    key = "%s#%d" % (info.filename, number)
                    if key not in translated:
                        continue
                    parts = groups(items)
                    original = sum(len(x[3]) for x in items)
                    grown = grown or len(MARK.sub("", translated[key])) > original * 1.1 + 3
                    split = split_marked(translated[key], len(parts)) if len(parts) > 1 else None
                    texts = split if split is not None else [MARK.sub("", translated[key])] + [""] * (len(parts) - 1)
                    for group, value in zip(parts, texts):
                        for position, index in enumerate(group["items"]):
                            item = items[index]
                            edits.append((item[5], item[6], item[2], value if position == 0 else ""))
                    done += 1
                for start, end, attrs, value in sorted(edits, reverse=True):
                    attrs, escaped = write_text_element(attrs, value, kind)
                    xml = xml[:start] + "<%s%s>%s</%s>" % (text_tag, attrs, escaped, text_tag) + xml[end:]
                if kind == ".pptx" and grown:
                    xml = add_autofit(xml)
                data = xml.encode("utf-8")
            copy.writestr(info, data)
    return done


# ---- text, Markdown, PDF --------------------------------------------------------------------

def text_blocks(content):
    """Blocks of lines between empty lines: [(text, separator after it)]."""
    blocks = []
    for m in re.finditer(r"(.+?)(\n\s*\n|\s*$)", content, re.S):
        if m.group(1).strip():
            blocks.append((m.group(1), m.group(2)))
    return blocks


def read_text(path):
    with open(path, "rb") as handle:
        raw = handle.read()
    for encoding in ("utf-8-sig", "cp1252"):
        try:
            return raw.decode(encoding)
        except UnicodeDecodeError:
            continue
    raise Problem("Die Textdatei lässt sich nicht lesen.")


PDF_BLOCKS = "pdf-bloecke.json"


def pdf_lines(path):
    """Per page its size and its text lines with place, size, weight and colour (pdfplumber)."""
    try:
        import pdfplumber  # the Python of opencode4brain has it
    except ImportError:
        raise Problem("PDF-Dateien lassen sich hier nicht lesen.")
    pages = []
    with pdfplumber.open(path) as pdf:
        for page in pdf.pages:
            lines = []
            for line in page.extract_text_lines(return_chars=True, strip=True):
                chars = [c for c in line.get("chars", []) if c.get("text", "").strip()]
                if not chars or not line["text"].strip():
                    continue
                first = chars[0]
                lines.append({"text": soft_hyphens(line["text"]), "x0": line["x0"], "x1": line["x1"], "top": line["top"], "bottom": line["bottom"],
                              "size": round(sorted(c.get("size", 10) for c in chars)[len(chars) // 2], 1),
                              "bold": "bold" in str(first.get("fontname", "")).lower(),
                              "color": list(first.get("non_stroking_color") or []) if isinstance(first.get("non_stroking_color"), (list, tuple)) else []})
            pages.append({"width": float(page.width), "height": float(page.height), "lines": lines})
    return pages


def pdf_layout(path):
    """Text blocks of a PDF: lines of one paragraph (same size and left edge, no gap) come together."""
    blocks = []
    for number, page in enumerate(pdf_lines(path)):
        current = None
        for line in page["lines"]:
            size = line["size"] or 10
            same = current and abs(line["size"] - current["size"]) <= 0.6 and line["bold"] == current["bold"] \
                and line["top"] - current["bottom"] < size * 0.9 and line["top"] >= current["top"] \
                and (abs(line["x0"] - current["x0"]) < size * 1.5 or current["x0"] - size < line["x0"] < current["x1"])
            if same:
                text = current["text"]
                if text.endswith("-") and line["text"][:1].islower():
                    current["text"] = text[:-1] + line["text"]
                else:
                    current["text"] = text + " " + line["text"]
                current["x0"], current["x1"] = min(current["x0"], line["x0"]), max(current["x1"], line["x1"])
                current["bottom"] = line["bottom"]
                current["lines"] += 1
                continue
            current = dict(line, page=number, lines=1, id="pdf#%d" % len(blocks), width=page["width"], height=page["height"])
            blocks.append(current)
    if not blocks:
        raise Problem("Die PDF-Datei enthält keinen lesbaren Text (vielleicht nur Bilder).")
    return blocks


# Fonts that also hold Greek, Cyrillic and more; the first found is used, else Helvetica.
PDF_FONTS = [
    ("/System/Library/Fonts/Supplemental/Arial Unicode.ttf", None),
    ("/System/Library/Fonts/Supplemental/Arial.ttf", "/System/Library/Fonts/Supplemental/Arial Bold.ttf"),
    ("C:/Windows/Fonts/arial.ttf", "C:/Windows/Fonts/arialbd.ttf"),
    ("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"),
]


def pdf_fonts():
    from reportlab.pdfbase import pdfmetrics
    from reportlab.pdfbase.ttfonts import TTFont
    for regular, bold in PDF_FONTS:
        if os.path.exists(regular):
            try:
                pdfmetrics.registerFont(TTFont("UeText", regular))
                name_bold = "UeText"
                if bold and os.path.exists(bold):
                    pdfmetrics.registerFont(TTFont("UeTextBold", bold))
                    name_bold = "UeTextBold"
                return "UeText", name_bold
            except Exception:
                continue
    return "Helvetica", "Helvetica-Bold"


def wrap(text, font, size, width):
    from reportlab.pdfbase.pdfmetrics import stringWidth
    lines, current = [], ""
    for word in text.split():
        candidate = (current + " " + word).strip()
        if current and stringWidth(candidate, font, size) > width:
            lines.append(current)
            current = word
        else:
            current = candidate
    if current:
        lines.append(current)
    return lines


def pdf_color(values):
    from reportlab.lib.colors import CMYKColor, Color
    if len(values) == 1:
        return Color(values[0], values[0], values[0])
    if len(values) == 3:
        return Color(*values)
    if len(values) == 4:
        return CMYKColor(*values)
    return Color(0, 0, 0)


def pdf_write(path, blocks, target):
    """The PDF again: its text removed, every block written anew in its place (translated or as it
    was), in the size that fits its box. Pictures, lines, colours of areas and pages stay."""
    try:
        from pypdf import PdfReader, PdfWriter
        from reportlab.pdfgen import canvas
    except ImportError:
        raise Problem("PDF-Dateien lassen sich hier nicht schreiben.")
    import io
    regular, bold = pdf_fonts()
    reader = PdfReader(path)
    writer = PdfWriter(clone_from=reader)
    writer.remove_text()
    for number, page in enumerate(writer.pages):
        mine = [b for b in blocks if b["page"] == number]
        if not mine:
            continue
        box = page.mediabox
        buffer = io.BytesIO()
        c = canvas.Canvas(buffer, pagesize=(float(box.width), float(box.height)))
        for b in mine:
            font = bold if b.get("bold") else regular
            width = max(b["x1"] - b["x0"], 20) * 1.03
            height = max(b["bottom"] - b["top"], b["size"]) * 1.05
            size = b["size"] or 10
            lines = wrap(b["new"], font, size, width)
            # Smaller until it fits its box, as far as it stays readable.
            while size > 5 and len(lines) * size * 1.15 > height + size * 0.3:
                size -= 0.5
                lines = wrap(b["new"], font, size, width)
            c.setFont(font, size)
            c.setFillColor(pdf_color(b.get("color") or []))
            y = float(box.height) - b["top"] - size * 0.85 + float(box.bottom)
            for line in lines:
                c.drawString(b["x0"] + float(box.left), y, line)
                y -= size * 1.15
        c.save()
        buffer.seek(0)
        page.merge_page(PdfReader(buffer).pages[0])
    with open(target + ".part", "wb") as handle:
        writer.write(handle)


DOCX_PARTS = {
    "[Content_Types].xml": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
    '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
    '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
    '<Default Extension="xml" ContentType="application/xml"/>'
    '<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>'
    "</Types>",
    "_rels/.rels": '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
    '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
    '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>'
    "</Relationships>",
}


def write_docx(paragraph_texts, target):
    body = "".join(
        '<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>' % html.escape(t, quote=False) for t in paragraph_texts
    )
    document = (
        '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
        '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>%s</w:body></w:document>' % body
    )
    with zipfile.ZipFile(target + ".part", "w", zipfile.ZIP_DEFLATED) as archive:
        for name, content in DOCX_PARTS.items():
            archive.writestr(name, content)
        archive.writestr("word/document.xml", document)


# ---- the commands ---------------------------------------------------------------------------

def kind_of(path):
    kind = os.path.splitext(path)[1].lower()
    if kind in OOXML or kind in TEXT or kind == ".pdf" or kind in IMAGES:
        return kind
    raise Problem("Dieses Dateiformat lässt sich nicht übersetzen. Möglich: Word (.docx), PowerPoint (.pptx), Excel (.xlsx), PDF, Text (.txt, .md), Bilder (.png, .jpg, .heic, .tif).")


def pymupdf():
    try:
        import ue_pdf
    except ImportError:
        return None
    return ue_pdf if ue_pdf.available() else None


def ocr_blocks(image, scale, languages):
    """Paragraphs of a picture in points (pixels × scale) from the computer's text recognition. The
    router gives no places: its paragraphs are "flow" blocks, written as text over the whole page."""
    import ue_ocr
    try:
        found = ue_ocr.recognize(image, languages)
    except ue_ocr.OcrError as error:
        raise Problem(str(error))
    if found.get("paragraphs"):
        return [{"text": t, "flow": True, "bbox": [0, 0, 0, 0], "lines": [], "size": 11, "engine": found["engine"]}
                for t in found["paragraphs"]]
    blocks = []
    for b in ue_ocr.paragraphs(found["lines"]):
        blocks.append({"text": b["text"], "bbox": [b["x0"] * scale, b["y0"] * scale, b["x1"] * scale, b["y1"] * scale],
                       "lines": [[v * scale for v in l] for l in b["lines"]], "size": round(max(b["h"] * scale * 0.72, 5), 1),
                       "engine": found["engine"]})
    return blocks


def as_png(path, work):
    """A picture fitz can draw: HEIC through the system (sips on macOS)."""
    if not path.lower().endswith(".heic"):
        return path
    target = os.path.join(work, "bild.png")
    if sys.platform == "darwin":
        import subprocess
        subprocess.run(["sips", "-s", "format", "png", path, "--out", target], capture_output=True, check=False)
        if os.path.exists(target):
            return target
    raise Problem("HEIC-Bilder lassen sich hier nicht lesen; bitte als JPG oder PNG speichern.")


def languages_for(source):
    codes = {"de": "de-DE", "en": "en-US", "fr": "fr-FR", "es": "es-ES", "it": "it-IT", "pt": "pt-BR", "nl": "nl-NL", "pl": "pl-PL",
             "uk": "uk-UA", "ru": "ru-RU", "tr": "tr-TR", "ar": "ar-SA", "zh": "zh-Hans", "ja": "ja-JP"}
    first = codes.get(source or "", "")
    return [c for c in [first, "de-DE", "en-US"] if c]


def extract_pieces(path, work):
    kind = kind_of(path)
    if not os.path.isfile(path):
        raise Problem("Die Datei gibt es nicht.")
    if os.path.getsize(path) > MAX_BYTES:
        raise Problem("Die Datei ist größer als 30 MB.")
    if kind in OOXML:
        return office_extract(path, kind)
    lib = pymupdf()
    if kind in IMAGES:
        if not lib:
            raise Problem("Bilder lassen sich hier nicht übersetzen (PyMuPDF fehlt).")
        image = as_png(path, work)
        pix = lib.fitz.Pixmap(image)
        scale = 72 / SCAN_DPI
        blocks = ocr_blocks(image, scale, languages_for(SOURCE))
        for n, b in enumerate(blocks):
            b.update(id="bild#%d" % n, page=0, scan=True)
        data = {"engine": "scan", "pages": [{"png": image, "width": pix.width * scale, "height": pix.height * scale, "blocks": blocks}]}
        with open(os.path.join(work, PDF_BLOCKS), "w", encoding="utf-8") as handle:
            json.dump(data, handle, ensure_ascii=False)
        if not blocks:
            raise Problem("Im Bild wurde kein Text erkannt.")
        return [{"id": b["id"], "text": b["text"], "plain": b["text"]} for b in blocks if translatable(b["text"])]
    if kind == ".pdf" and lib:
        blocks = lib.blocks(path)
        for number in lib.scanned(path):
            image = os.path.join(work, "seite-%d.png" % (number + 1))
            width, height, pw, ph = lib.render_page(path, number, SCAN_DPI, image)
            for b in ocr_blocks(image, width / pw, languages_for(SOURCE)):
                b.update(id="scan#%d" % len(blocks), page=number, scan=True, png=image)
                blocks.append(b)
        if not blocks:
            raise Problem("In der PDF-Datei wurde kein Text gefunden.")
        with open(os.path.join(work, PDF_BLOCKS), "w", encoding="utf-8") as handle:
            json.dump({"engine": "pymupdf", "blocks": blocks}, handle, ensure_ascii=False)
        return [{"id": b["id"], "text": b["text"] if b.get("scan") else lib.piece(b), "plain": b["text"]}
                for b in blocks if translatable(b["text"])]
    if kind == ".pdf":
        blocks = pdf_layout(path)
        with open(os.path.join(work, PDF_BLOCKS), "w", encoding="utf-8") as handle:
            json.dump(blocks, handle, ensure_ascii=False)
        return [{"id": b["id"], "text": b["text"], "plain": b["text"]} for b in blocks if translatable(b["text"])]
    return [{"id": "t#%d" % n, "text": b[0], "plain": b[0]} for n, b in enumerate(text_blocks(read_text(path))) if translatable(b[0])]


def extract(path, work):
    os.makedirs(work, exist_ok=True)
    for old in os.listdir(work):
        if re.match(r"^(teil|uebersetzt)-\d+\.json$", old) or old == PDF_BLOCKS or re.match(r"^seite-\d+\.png$", old):
            os.remove(os.path.join(work, old))
    pieces = extract_pieces(path, work)
    if not pieces:
        raise Problem("Die Datei enthält keinen Text zum Übersetzen.")
    parts, current, size = [], [], 0
    for piece in pieces:
        if current and (len(current) >= PART_PIECES or size + len(piece["text"]) > PART_CHARS):
            parts.append(current)
            current, size = [], 0
        current.append(piece)
        size += len(piece["text"])
    if current:
        parts.append(current)
    for number, part in enumerate(parts, 1):
        with open(os.path.join(work, "teil-%d.json" % number), "w", encoding="utf-8") as handle:
            json.dump(part, handle, ensure_ascii=False, indent=1)
    return {"ok": True, "parts": len(parts), "pieces": len(pieces), "characters": sum(len(p["plain"]) for p in pieces),
            "files": ["teil-%d.json" % n for n in range(1, len(parts) + 1)]}


def load_translations(work):
    translated = {}
    for name in sorted(os.listdir(work), key=natural):
        if not re.match(r"^uebersetzt-\d+\.json$", name):
            continue
        try:
            with open(os.path.join(work, name), encoding="utf-8") as handle:
                data = json.load(handle)
        except (OSError, ValueError):
            raise Problem("%s ist kein gültiges JSON." % name)
        if isinstance(data, list):  # [{"id": …, "text": …}] is taken as well
            data = {str(x.get("id")): x.get("text") for x in data if isinstance(x, dict)}
        if not isinstance(data, dict):
            raise Problem("%s muss ein Objekt {\"id\": \"Übersetzung\"} sein." % name)
        for key, value in data.items():
            if isinstance(value, str):
                translated[str(key)] = value
    return translated


def wanted(work):
    ids = []
    for name in sorted(os.listdir(work), key=natural):
        if re.match(r"^teil-\d+\.json$", name):
            with open(os.path.join(work, name), encoding="utf-8") as handle:
                ids += [p["id"] for p in json.load(handle)]
    if not ids:
        raise Problem("Im Arbeitsordner fehlen die Teile (zuerst extract).")
    return ids


def check(work):
    ids, translated = wanted(work), load_translations(work)
    missing = [i for i in ids if i not in translated]
    return {"ok": not missing, "pieces": len(ids), "missing": missing[:50], "missing_count": len(missing)}


def apply(path, work, target):
    ids, translated = wanted(work), load_translations(work)
    missing = [i for i in ids if i not in translated]
    if missing:
        raise Problem("Es fehlen noch %d Übersetzungen, zuerst: %s" % (len(missing), ", ".join(missing[:5])))
    kind = kind_of(path)
    out_kind = os.path.splitext(target)[1].lower()
    if kind == ".pdf" and out_kind not in (".pdf", ".docx"):
        raise Problem("Eine PDF-Datei wird als PDF oder als Word-Datei (.docx) geschrieben.")
    if kind in IMAGES and out_kind not in (kind if kind != ".heic" else ".jpg", ".pdf", ".docx"):
        raise Problem("Ein Bild wird als Bild im selben Format (HEIC als JPG), als PDF oder als Word-Datei geschrieben.")
    if kind != ".pdf" and kind not in IMAGES and out_kind != kind:
        raise Problem("Die Übersetzung bekommt das Format des Originals (%s)." % kind)
    if os.path.exists(target):
        raise Problem("Die Zieldatei gibt es schon; es wird nichts überschrieben.")
    os.makedirs(os.path.dirname(os.path.abspath(target)), exist_ok=True)
    try:
        if kind in OOXML:
            office_apply(path, kind, translated, target)
        elif kind in IMAGES or (kind == ".pdf" and isinstance(saved_blocks(work), dict)):
            data, lib = saved_blocks(work), pymupdf()
            if not lib:
                raise Problem("PDF-Dateien lassen sich hier nicht schreiben (PyMuPDF fehlt).")
            items = data["blocks"] if data["engine"] == "pymupdf" else data["pages"][0]["blocks"]
            for b in items:
                b["new"] = translated.get(b["id"]) if b["id"] in translated else None
            if out_kind == ".docx":
                write_docx([MARK.sub("", b["new"] if b.get("new") else b["text"]) for b in items], target + ".tmp")
                os.replace(target + ".tmp.part", target + ".part")
            elif data["engine"] == "scan":
                for b in items:
                    if b.get("new") is not None:
                        b["new"] = MARK.sub("", b["new"])
                lib.write_scan(data["pages"], target + ".part", out_kind)
            else:
                for b in items:
                    if b.get("scan") and b.get("new") is not None:
                        b["new"] = MARK.sub("", b["new"])
                lib.write(path, items, target + ".part")
        elif kind == ".pdf":
            blocks = saved_blocks(work)
            for b in blocks:
                b["new"] = MARK.sub("", translated.get(b["id"], b["text"]))
            if out_kind == ".pdf":
                pdf_write(path, blocks, target)
            else:
                write_docx([b["new"] for b in blocks], target)
        else:
            content, result = read_text(path), []
            for n, (original, separator) in enumerate(text_blocks(content)):
                result.append(MARK.sub("", translated.get("t#%d" % n, original)) + separator)
            with open(target + ".part", "w", encoding="utf-8") as handle:
                handle.write("".join(result))
        os.replace(target + ".part", target)
    finally:
        if os.path.exists(target + ".part"):
            os.remove(target + ".part")
    return {"ok": True, "file": target, "pieces": len(ids)}


def saved_blocks(work):
    with open(os.path.join(work, PDF_BLOCKS), encoding="utf-8") as handle:
        return json.load(handle)


SOURCE = ""  # the language of the original, for the text recognition (extract … --from de)


def main(argv):
    global SOURCE
    if len(argv) >= 2 and argv[-2] == "--from":
        SOURCE, argv = argv[-1], argv[:-2]
    try:
        if len(argv) == 3 and argv[0] == "extract":
            out(extract(argv[1], argv[2]))
        if len(argv) == 2 and argv[0] == "check":
            result = check(argv[1])
            out(result, 0 if result["ok"] else 1)
        if len(argv) == 4 and argv[0] == "apply":
            out(apply(argv[1], argv[2], argv[3]))
        out({"ok": False, "error": "Aufruf: extract <Datei> <Ordner> | check <Ordner> | apply <Datei> <Ordner> <Ziel>"}, 2)
    except Problem as problem:
        out({"ok": False, "error": str(problem)}, 1)


if __name__ == "__main__":
    main(sys.argv[1:])
