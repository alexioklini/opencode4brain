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
    uebersetzen.py pruefe < {"source", "result", …}     what is wrong with one answer (codes)

A piece is one paragraph (Word, PowerPoint), one text cell (Excel) or one block of lines (text,
Markdown, PDF). Parts of a paragraph with their own formatting (bold, italic, a link) are marked
⟦1⟧…⟦/1⟧ in "text"; a translation that keeps the marks keeps the formatting of each part, one
without them goes into the first part, the others are emptied. Marks a model wrote otherwise
(»[1]…[/1]«, »【1】«, a closing mark missing) are read as well; no mark ever reaches the copy. "plain"
is the same text without marks, for translators that cannot keep them. A short Excel cell has
"context" (sheet, title, column heading) for the model; sheet names are pieces too (references in
formulas follow the new name). apply names the pieces that came back unchanged ("unchanged", "note").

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

SAME_PIECES = "gleiche.json"   # pieces with the words of an earlier one: {id: id of the first}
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


# What models write instead of ⟦1⟧ / ⟦/1⟧: [1] [/1], 【1】, ⟦ 1 ⟧, ⟦1/⟧, <1>, {1}.
# Also with an angle bracket (canto-4, beta 90: »⟦3⟩«, »⟨3⟩«).
MARK_LIKE = re.compile(r"(?:⟦|⟨|〈|【|〚|\[|<|\{)\s*(/?)\s*(\d{1,3})\s*(/?)\s*(?:⟧|⟩|〉|】|〛|\]|>|\})")
# The signs of a mark: none of them reaches a document whose original lacks it.
MARK_CHAR = re.compile(r"[⟦⟧⟨⟩〈〉]")


def strip_marks(text, source=""):
    """The text without any mark or mark-like token the original does not have itself (a »[1]« of a
    footnote in the original stays), without a stray sign of a mark, and without the double space
    a mark leaves between two words (beta 90: »fixed for  3,85 %«)."""
    text = MARK.sub("", text)
    text = MARK_LIKE.sub(lambda m: m.group(0) if m.group(0) in source else "", text)
    if not MARK_CHAR.search(source or ""):
        text = MARK_CHAR.sub("", text)
    if "  " not in (source or ""):
        text = re.sub(r"(?<=\S) {2,}(?=\S)", " ", text)
    return text


def normal_marks(text, source=""):
    """Mark-like tokens as ⟦n⟧ / ⟦/n⟧ (»[1]…[/1]«, »【1】«, »⟦ 1 ⟧«); tokens of the original stay."""
    def one(m):
        if m.group(0) in source:
            return m.group(0)
        return "⟦%s%s⟧" % ("/" if m.group(1) or m.group(3) else "", m.group(2))
    return MARK_LIKE.sub(one, text)


def split_marked(text, count):
    """The parts of a translation with marks, or None when they do not fit the original. Tolerant of
    what models do: a missing or repeated closing mark (»⟦1⟧a⟦1⟧⟦2⟧b«), text between the parts
    (goes to the part before it), a part twice (joined). A part number the original lacks: None."""
    tokens = list(MARK.finditer(text))
    if not tokens or any(not 1 <= int(m.group(2)) <= count for m in tokens):
        return None
    parts, pos, opened = {}, 0, None
    last = None  # the part loose text after it belongs to

    def put(number, value):
        parts[number] = parts.get(number, "") + value

    for m in tokens:
        closing, number = m.group(1) == "/", int(m.group(2))
        between = text[pos:m.start()]
        if opened is not None:
            put(opened, between)
            if closing or number == opened:
                last, opened, pos = opened, None, m.end()
                continue
            # a new part opens without the old one being closed
            last, opened, pos = opened, number, m.end()
            continue
        # nothing is open: loose text goes to the part before (or to the next one)
        if between.strip():
            put(last if last is not None else number, between)
        if closing:
            if number not in parts:
                put(number, "")
            last, pos = number, m.end()
        else:
            opened, pos = number, m.end()
    rest = text[pos:]
    if opened is not None:
        put(opened, rest)
    elif rest.strip():
        if last is None:
            return None
        put(last, rest)
    if not parts:
        return None
    return [parts.get(n + 1, "") for n in range(count)]


def canonical_marks(text, source=""):
    """»⟦1⟧a⟦/1⟧⟦2⟧b⟦/2⟧« from what a model wrote (»[1]a[1][2]b«); without marks when they do not fit."""
    text = normal_marks(text, source)
    numbers = [int(m.group(2)) for m in MARK.finditer(text)]
    if not numbers:
        return text
    split = split_marked(text, max(numbers))
    if split is None:
        return strip_marks(text, source)
    return "".join("⟦%d⟧%s⟦/%d⟧" % (n + 1, strip_marks(x, source), n + 1) for n, x in enumerate(split) if x)


def marked_parts(translation, count, source=""):
    """The text for each of the count parts of a paragraph: by the marks (also by mark-like tokens a
    model wrote instead), else the whole translation in the first part. Never with marks left."""
    split = split_marked(normal_marks(translation, source), count) if count > 1 else None
    if split is None:
        split = [translation] + [""] * (count - 1)
    split = [strip_marks(x, source) for x in split]
    if count > 1 and not "".join(split).strip():
        split = [strip_marks(translation, source)] + [""] * (count - 1)
    if count > 1 and "  " not in (source or ""):
        split = join_spaces(split)
    return split


def join_spaces(parts):
    """One space where two parts meet: a model often keeps the space on both sides of a mark
    (»amounts to ⟦2⟧ 3,85 % ⟦/2⟧ and«), and each run kept its own (win-test beta 94, case 28:
    »amounts to  3,85 % p.a.  and«). The space stays with the part before; empty parts between
    count as not there."""
    parts = list(parts)
    before = ""  # the text so far, over the parts already seen
    for i, part in enumerate(parts):
        if part and before[-1:] in (" ", "\u00a0") and part[0] == " ":
            part = part.lstrip(" ")
            parts[i] = part
        before += part
    return parts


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
        context = xlsx_context(archive) if kind == ".xlsx" else {}
        for name in names:
            spec = spec_for(kind, name)
            xml = archive.read(name).decode("utf-8")
            for number, items in enumerate(paragraphs(xml, spec)):
                text, plain = piece_text(items)
                if translatable(plain):
                    piece = {"id": "%s#%d" % (name, number), "text": text, "plain": plain}
                    if context.get(piece["id"]):
                        piece["context"] = context[piece["id"]]
                    pieces.append(piece)
        if kind == ".xlsx":
            for number, name in enumerate(sheet_names(archive)):
                if translatable(name):
                    pieces.append({"id": "%s#blatt%d" % (WORKBOOK, number), "text": name, "plain": name,
                                   "context": "Name eines Tabellenblatts (kurz, höchstens 31 Zeichen)"})
    return pieces


# ---- Excel: sheet names and what a short cell is about ----------------------------------------

WORKBOOK = "xl/workbook.xml"
SHEET_TAG = re.compile(r'(<sheet\b[^>]*?\bname=")([^"]*)(")')
CELL = re.compile(r"<c\b([^>]*?)(?:/>|>(.*?)</c>)", re.S)
CELL_REF = re.compile(r'\br="([A-Z]+)(\d+)"')
CONTEXT_CHARS = 80  # cells up to this length get their context


def sheet_names(archive):
    try:
        xml = archive.read(WORKBOOK).decode("utf-8")
    except KeyError:
        return []
    return [html.unescape(m.group(2)) for m in SHEET_TAG.finditer(xml)]


def sheet_files(archive):
    """[(sheet name, member of its cells)] in the order of the workbook."""
    try:
        xml = archive.read(WORKBOOK).decode("utf-8")
        rels = archive.read("xl/_rels/workbook.xml.rels").decode("utf-8")
    except KeyError:
        return []
    targets = {}
    for m in re.finditer(r"<Relationship\b[^>]*>", rels):
        rid, target = re.search(r'\bId="([^"]*)"', m.group(0)), re.search(r'\bTarget="([^"]*)"', m.group(0))
        if rid and target:
            t = target.group(1)
            targets[rid.group(1)] = t.lstrip("/") if t.startswith("/") else "xl/" + t
    found = []
    for m in re.finditer(r"<sheet\b[^>]*>", xml):
        name, rid = re.search(r'\bname="([^"]*)"', m.group(0)), re.search(r'\br:id="([^"]*)"', m.group(0))
        if name and rid and rid.group(1) in targets:
            found.append((html.unescape(name.group(1)), targets[rid.group(1)]))
    return found


def cell_text(inner):
    return html.unescape("".join(re.findall(r"<t\b[^>]*>([^<]*)</t>", inner or "")))


def xlsx_context(archive):
    """For short cells a hint the model needs (»Leistung« in a price list is a service, not energy):
    the sheet, the title of the sheet and the column heading. {piece id: text}."""
    try:
        shared = [cell_text(m.group(1)) for m in re.finditer(r"<si\b[^>]*>(.*?)</si>", archive.read("xl/sharedStrings.xml").decode("utf-8"), re.S)]
    except KeyError:
        shared = []
    shared_ids, n = {}, 0
    for index, text in enumerate(shared):
        if text.strip():
            shared_ids[index] = "xl/sharedStrings.xml#%d" % n
            n += 1
    result = {}
    for sheet, member_name in sheet_files(archive):
        try:
            xml = archive.read(member_name).decode("utf-8")
        except KeyError:
            continue
        grid, ids, inline = {}, {}, 0
        for m in CELL.finditer(xml):
            attrs, inner = m.group(1), m.group(2) or ""
            ref = CELL_REF.search(attrs)
            kind = re.search(r'\bt="([^"]*)"', attrs)
            kind = kind.group(1) if kind else ""
            text, pid = "", None
            if kind == "s":
                v = re.search(r"<v>(\d+)</v>", inner)
                if v and int(v.group(1)) < len(shared):
                    text, pid = shared[int(v.group(1))], shared_ids.get(int(v.group(1)))
            elif kind == "inlineStr":
                text = cell_text(inner)
                if text.strip():
                    pid = "%s#%d" % (member_name, inline)
                    inline += 1
            if not ref or not text.strip():
                continue
            cell = (int(ref.group(2)), ref.group(1))
            grid[cell] = text.strip()
            if pid and pid not in ids:
                ids[pid] = cell
        order = sorted(grid, key=lambda k: (k[0], len(k[1]), k[1]))  # rows, then columns A, B, … AA
        in_row = lambda r: [k for k in order if k[0] == r]
        rows = sorted({r for r, _ in grid})
        # the heading row: the first with two texts or more; a lone text above it is the title
        header = next((r for r in rows if len(in_row(r)) >= 2), None)
        title = in_row(rows[0])[0] if rows and rows[0] != header and len(in_row(rows[0])) == 1 else None
        for pid, cell in ids.items():
            row, col = cell
            if pid in result or len(grid[cell]) > CONTEXT_CHARS:
                continue
            hint = ["Zelle im Tabellenblatt „%s“" % sheet]
            if title and cell != title:
                hint.append("Titel „%s“" % grid[title][:60])
            if header is not None and row > header and grid.get((header, col)):
                hint.append("Spalte „%s“" % grid[(header, col)][:40])
            elif row == header:
                hint.append("Spaltenköpfe: " + " | ".join(grid[k][:30] for k in in_row(header)))
            result[pid] = "; ".join(hint)[:240]
    return result


def sheet_name(new, taken, source):
    """A sheet name Excel takes: ≤ 31 characters, none of []:*?/\\, not »History«, not twice."""
    name = re.sub(r"[\[\]:*?/\\]+", " ", strip_marks(new, source))
    name = re.sub(r"\s+", " ", name).strip().strip("'").strip()
    if len(name) > 31:  # at a word's end where there is one
        cut = name[:32]
        name = (cut[:cut.rfind(" ")] if " " in cut[8:] else name[:31]).strip()
    if not name or name.lower() == "history":
        return source
    base, n = name, 2
    while name.lower() in taken:
        suffix = " (%d)" % n
        name, n = base[:31 - len(suffix)].rstrip() + suffix, n + 1
    return name


def sheet_renames(archive, translated):
    """{old name: new name} of the translated sheet names."""
    names = sheet_names(archive)
    final = list(names)
    for number, old in enumerate(names):
        key = "%s#blatt%d" % (WORKBOOK, number)
        if key in translated:
            taken = {x.lower() for i, x in enumerate(final) if i != number}
            final[number] = sheet_name(translated[key], taken, old)
    return {old: new for old, new in zip(names, final) if old != new}


FORMULA_TAG = re.compile(r"(<(?P<tag>(?:\w+:)?(?:f|formula\d?|definedName))\b[^>]*>)([^<]*)(</(?P=tag)>)")
SHEET_REF = re.compile(r"'((?:[^']|'')+)'!|(?<![\w.\]'])([^\W\d][\w.]*)!")


def rename_in_formula(formula, renames):
    def ref(m):
        old = m.group(1).replace("''", "'") if m.group(1) is not None else m.group(2)
        if old not in renames:
            return m.group(0)
        return "'%s'!" % renames[old].replace("'", "''")
    # not inside "text" of the formula
    pieces = re.split(r'("(?:[^"]|"")*")', formula)
    return "".join(p if p.startswith('"') else SHEET_REF.sub(ref, p) for p in pieces)


def attr(value):
    return html.escape(value, quote=False).replace('"', "&quot;")


def rename_sheets(name, xml, renames):
    """The new sheet names in the workbook and everywhere a formula, a name, a link or a pivot
    table points at a sheet."""
    if name == WORKBOOK:
        def tag(m):
            old = html.unescape(m.group(2))
            return m.group(1) + attr(renames.get(old, old)) + m.group(3) if old in renames else m.group(0)
        xml = SHEET_TAG.sub(tag, xml)
    xml = FORMULA_TAG.sub(lambda m: m.group(1) + html.escape(rename_in_formula(html.unescape(m.group(3)), renames), quote=False) + m.group(4), xml)
    xml = re.sub(r'(\blocation=")([^"]*)(")', lambda m: m.group(1) + attr(rename_in_formula(html.unescape(m.group(2)), renames)) + m.group(3), xml)
    xml = re.sub(r'(<worksheetSource\b[^>]*?\bsheet=")([^"]*)(")',
                 lambda m: m.group(1) + attr(renames.get(html.unescape(m.group(2)), html.unescape(m.group(2)))) + m.group(3), xml)
    if name == "docProps/app.xml":
        def part(m):
            return re.sub(r"(<vt:lpstr>)([^<]*)(</vt:lpstr>)", lambda x: x.group(1) + html.escape(renames.get(html.unescape(x.group(2)), html.unescape(x.group(2))), quote=False) + x.group(3), m.group(0))
        xml = re.sub(r"<TitlesOfParts>.*?</TitlesOfParts>", part, xml, flags=re.S)
    return xml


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
        renames = sheet_renames(archive, translated) if kind == ".xlsx" else {}
        for info in archive.infolist():
            data = archive.read(info.filename)
            spec = spec_for(kind, info.filename)
            if renames and info.filename.endswith((".xml", ".rels")) and not spec:
                data = rename_sheets(info.filename, data.decode("utf-8"), renames).encode("utf-8")
            if spec:
                text_tag = spec[4]
                xml = data.decode("utf-8")
                edits, grown = [], False
                for number, items in enumerate(paragraphs(xml, spec)):
                    key = "%s#%d" % (info.filename, number)
                    if key not in translated:
                        continue
                    parts = groups(items)
                    source = "".join(x[3] for x in items)
                    texts = marked_parts(translated[key], len(parts), source)
                    grown = grown or len("".join(texts)) > len(source) * 1.1 + 3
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
                if renames:
                    xml = rename_sheets(info.filename, xml, renames)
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


# ---- checks of a model's answer ---------------------------------------------------------------

GAP = re.compile(r"\[\s*(?:\.\.\.|…)\s*\]|(?:\.\.\.|…)\]")
FORMAL = re.compile(r"\b(Sie|Ihnen|Ihr|Ihre|Ihrem|Ihren|Ihrer|Ihres)\b")
INFORMAL = re.compile(r"\b(du|dich|dir|dein|deine|deinem|deinen|deiner|deines|euch|euer|eure)\b", re.I)
SENTENCE_START = re.compile(r"(?:^|[.!?:;]\s+|[\n„\"«»(–-]\s*)$")
DOUBLED = re.compile(r"([^\W\d_]{3,})\1", re.I)
WORD = re.compile(r"[^\W\d_]+")


def problems(source, result, to="", formality="", kind=""):
    """What is wrong with a model's answer, as codes for one more try (empty: nothing found):
    marken (marks or mark-like tokens left), auslassung (»[...]« the original lacks), anrede (»Sie«, »Ihnen«,
    »Ihr« inside a sentence although »du« was asked for, or the other way round; German only), tippfehler (a word with a doubled
    syllable whose single form is in the original, »Nochmalmals«)."""
    found = []
    if any(m.group(0) not in source for m in MARK_LIKE.finditer(result)):  # ⟦1⟧ of the original is fine
        found.append("marken")
    if len(GAP.findall(result)) > len(GAP.findall(source)):
        found.append("auslassung")
    if to == "de" or kind == "verbessern":
        if formality == "du" and any(m.group(1) == "Ihnen" or not SENTENCE_START.search(result[:m.start()]) for m in FORMAL.finditer(result)):
            found.append("anrede")
        elif formality == "sie" and INFORMAL.search(result) and not INFORMAL.search(source if kind == "verbessern" else ""):
            found.append("anrede")
    words = {w.lower() for w in WORD.findall(source)}
    for word in set(WORD.findall(result)):
        low = word.lower()
        if low in words:
            continue
        m = DOUBLED.search(low)
        if m and low[:m.start()] + m.group(1) + low[m.end():] in words:
            found.append("tippfehler")
            break
    return found


COMPANY = re.compile(r"\b(?:AG|GmbH|KG|KGaA|SE|eG|e\.\s?V\.|OHG|Ltd|Inc|LLC|PLC|S\.A\.|N\.V\.)\b\.?")


GERMAN_PARTS = ("sch", "tz", "konto", "weise", "haber", "zahl", "kredit", "steuer", "betrag", "auftrag", "pflicht", "zeit", "nehmer", "geber")
GERMAN_ENDS = ("ung", "ungen", "keit", "heit", "schaft", "lich", "isch", "chen", "bar", "los", "ig", "en", "lage", "zins", "frist")


def german_word(word):
    """A word that looks German, not like an English word used in German (»Limit«, »girocard«):
    an umlaut or ß, a German part or ending, a past participle (ge…t). As the app's check."""
    low = word.lower()
    if re.search("[äöüß]", low) or any(p in low for p in GERMAN_PARTS) or low.endswith(GERMAN_ENDS):
        return True
    return low.startswith("ge") and len(low) >= 6 and low.endswith("t")


def unchanged(ids, pieces, translated):
    """The pieces that came back exactly as they were (a model could not translate them) and have
    German words in them: not a bare company name, an amount (»EUR 5,0 Mio.«), an English word
    (»Limit«) or a line of an address, place and date (digits, names only), which stay as they are
    (acceptance beta 78)."""
    def wording(plain):
        rest = COMPANY.sub("", plain)
        words = [w for w in WORD.findall(rest) if re.search(r"[^\W\d_]{2}", w)]
        if not re.search(r"[^\W\d_]{3}", plain) or (COMPANY.search(plain) and all(w[:1].isupper() for w in words)):
            return False
        if re.search(r"\d", plain) and all(w[:1].isupper() for w in words):
            return False  # an address, place and date, an amount
        return any(german_word(w) or w[:1].islower() for w in words if not w.isupper())
    return [pieces[i] for i in ids if i in pieces and translated.get(i) == pieces[i]["text"] and wording(pieces[i]["plain"])]


def unchanged_note(kept):
    """For the user: which places are still as in the original (short, at most five named)."""
    if not kept:
        return ""
    names = ["„%s“" % (p["plain"].strip() if len(p["plain"].strip()) <= 40 else p["plain"].strip()[:38].rstrip() + "…") for p in kept[:5]]
    more = " und %d weitere" % (len(kept) - 5) if len(kept) > 5 else ""
    if len(kept) == 1:
        return "Diese Stelle ist noch in der Originalsprache: %s." % names[0]
    return "Diese Stellen sind noch in der Originalsprache: %s%s." % (", ".join(names), more)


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
    # the same words in the same surroundings (table cells, headers, clauses) are translated once; the
    # others take that translation (load_translations)
    first, same, once = {}, {}, []
    for piece in pieces:
        key = json.dumps([piece["text"], piece.get("context")], ensure_ascii=False)
        if key in first:
            same[piece["id"]] = first[key]
        else:
            first[key] = piece["id"]
            once.append(piece)
    with open(os.path.join(work, SAME_PIECES), "w", encoding="utf-8") as handle:
        json.dump(same, handle)
    pieces = once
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
    try:
        with open(os.path.join(work, SAME_PIECES), encoding="utf-8") as handle:
            for piece, first in json.load(handle).items():
                if first in translated:
                    translated.setdefault(piece, translated[first])
    except FileNotFoundError:
        pass
    return translated


def wanted(work, with_pieces=False):
    ids, by_id = [], {}
    for name in sorted(os.listdir(work), key=natural):
        if re.match(r"^teil-\d+\.json$", name):
            with open(os.path.join(work, name), encoding="utf-8") as handle:
                for p in json.load(handle):
                    ids.append(p["id"])
                    by_id[p["id"]] = p
    if not ids:
        raise Problem("Im Arbeitsordner fehlen die Teile (zuerst extract).")
    return (ids, by_id) if with_pieces else ids


def check(work):
    ids, translated = wanted(work), load_translations(work)
    missing = [i for i in ids if i not in translated]
    return {"ok": not missing, "pieces": len(ids), "missing": missing[:50], "missing_count": len(missing)}


def apply(path, work, target):
    (ids, by_id), translated = wanted(work, True), load_translations(work)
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
                write_docx([strip_marks(b["new"], b["text"]) if b.get("new") else strip_marks(b["text"]) for b in items], target + ".tmp")
                os.replace(target + ".tmp.part", target + ".part")
            elif data["engine"] == "scan":
                for b in items:
                    if b.get("new") is not None:
                        b["new"] = strip_marks(b["new"], b["text"])
                lib.write_scan(data["pages"], target + ".part", out_kind)
            else:
                for b in items:
                    if b.get("new") is None:
                        continue
                    # a scan has no parts; the parts of a text block by their marks (also »[1]«)
                    b["new"] = strip_marks(b["new"], b["text"]) if b.get("scan") else canonical_marks(b["new"], b["text"])
                lib.write(path, items, target + ".part")
        elif kind == ".pdf":
            blocks = saved_blocks(work)
            for b in blocks:
                b["new"] = strip_marks(translated.get(b["id"], b["text"]), b["text"])
            if out_kind == ".pdf":
                pdf_write(path, blocks, target)
            else:
                write_docx([b["new"] for b in blocks], target)
        else:
            content, result = read_text(path), []
            for n, (original, separator) in enumerate(text_blocks(content)):
                result.append(strip_marks(translated.get("t#%d" % n, original), original) + separator)
            with open(target + ".part", "w", encoding="utf-8") as handle:
                handle.write("".join(result))
        os.replace(target + ".part", target)
    finally:
        if os.path.exists(target + ".part"):
            os.remove(target + ".part")
    result = {"ok": True, "file": target, "pieces": len(ids)}
    kept = unchanged(ids, by_id, translated)
    if kept:
        # pieces back as they were: the job tells the user which places are still in the original
        result.update(unchanged=[p["id"] for p in kept], note=unchanged_note(kept))
    return result


def saved_blocks(work):
    with open(os.path.join(work, PDF_BLOCKS), encoding="utf-8") as handle:
        return json.load(handle)


SOURCE = ""  # the language of the original, for the text recognition (extract … --from de)


def recognize_pages(images):
    """The text of page pictures, in the order given, several at once: {"text", "engine"} or {"error"} each.
    For the text versions of scans (office-files, doc2md.py)."""
    from concurrent.futures import ThreadPoolExecutor
    import ue_ocr

    def one(image):
        try:
            found = ue_ocr.recognize(image, languages_for(SOURCE))
        except ue_ocr.OcrError as error:
            return {"error": str(error)}
        texts = found.get("paragraphs") or [b["text"] for b in ue_ocr.paragraphs(found["lines"])]
        return {"text": "\n\n".join(texts), "engine": found["engine"]}

    with ThreadPoolExecutor(4) as pool:
        return list(pool.map(one, images))


def main(argv):
    global SOURCE
    for stream in (sys.stdin, sys.stdout, sys.stderr):      # whoever calls: UTF-8, not Windows' code page
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", **({} if stream is sys.stdin else {"errors": "replace"}))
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
        if len(argv) >= 2 and argv[0] == "erkennen":
            out({"ok": True, "pages": recognize_pages(argv[1:])})
        if len(argv) == 1 and argv[0] == "pruefe":
            # {"source", "result", "to", "formality", "kind"} on stdin → {"ok": true, "problems": [codes]}
            ask = json.loads(sys.stdin.read() or "{}")
            out({"ok": True, "problems": problems(ask.get("source", ""), ask.get("result", ""), ask.get("to", ""),
                                                  ask.get("formality", ""), ask.get("kind", ""))})
        out({"ok": False, "error": "Aufruf: extract <Datei> <Ordner> | check <Ordner> | apply <Datei> <Ordner> <Ziel> | pruefe"}, 2)
    except Problem as problem:
        out({"ok": False, "error": str(problem)}, 1)


if __name__ == "__main__":
    main(sys.argv[1:])
