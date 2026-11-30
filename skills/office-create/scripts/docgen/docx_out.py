"""Word: real headings, header and footer; the design blocks are tables and generated pictures."""
from copy import deepcopy

from docx import Document
from docx.enum.section import WD_SECTION
from docx.enum.table import WD_CELL_VERTICAL_ALIGNMENT, WD_TABLE_ALIGNMENT
from docx.enum.text import WD_ALIGN_PARAGRAPH, WD_TAB_ALIGNMENT
from docx.oxml import OxmlElement, parse_xml
from docx.oxml.ns import nsdecls, qn
from docx.shared import Cm, Pt, RGBColor

from .parse import chapters

CW = 16.6   # width of the text area in cm
AL = {"l": WD_ALIGN_PARAGRAPH.LEFT, "c": WD_ALIGN_PARAGRAPH.CENTER, "r": WD_ALIGN_PARAGRAPH.RIGHT}
MIDDLE = WD_CELL_VERTICAL_ALIGNMENT.CENTER


def rgb(color):
    return RGBColor.from_string(color.strip("#"))


def render(doc, out_file):
    t, pics, meta, words = doc.theme, doc.pictures, doc.meta, doc.words
    font = t.font_office

    # ---------- small helpers ----------
    def run(p, text, size=10, color=None, bold=False, italic=False, track=None, shade=None):
        r = p.add_run(text)
        f = r.font
        f.name = font
        rpr = r._r.get_or_add_rPr()
        fonts = rpr.find(qn("w:rFonts"))
        for a in ("w:eastAsia", "w:cs", "w:hAnsi"):
            fonts.set(qn(a), font)
        f.size, f.bold, f.italic = Pt(size), bold, italic
        f.color.rgb = rgb(color or t.ink)
        if track:
            sp = OxmlElement("w:spacing")
            sp.set(qn("w:val"), str(track))
            rpr.append(sp)
        if shade:
            sh = OxmlElement("w:shd")
            sh.set(qn("w:val"), "clear"); sh.set(qn("w:color"), "auto"); sh.set(qn("w:fill"), shade[1:])
            rpr.append(sh)
        return r

    def para(where, text="", size=10, color=None, bold=False, first=False, align="l", before=0, after=0, line=None, keep=False, style=None, **opts):
        p = where.paragraphs[0] if first else where.add_paragraph(style=style)
        pf = p.paragraph_format
        p.alignment = AL[align]
        pf.space_before, pf.space_after = Pt(before), Pt(after)
        if line:
            pf.line_spacing = line
        if keep:
            pf.keep_with_next = True
        if isinstance(text, str):
            text = [(text, "")] if text else []
        for part, style_ in text:
            if part:
                run(p, part, size=size, color=color, bold=bold or style_ == "b", italic=style_ == "i", **opts)
        return p

    def pic(p, svg, width_cm, px=None):
        file = pics.png(svg, px or max(160, int(width_cm * 110))) if str(svg).endswith(".svg") else str(svg)
        return p.add_run().add_picture(file, width=Cm(width_cm))

    def shade(cell, color):
        cell._tc.get_or_add_tcPr().append(parse_xml(f'<w:shd {nsdecls("w")} w:val="clear" w:color="auto" w:fill="{color[1:]}"/>'))

    def borders(cell, **edges):
        tc_pr = cell._tc.get_or_add_tcPr()
        b = tc_pr.find(qn("w:tcBorders"))
        if b is None:
            b = OxmlElement("w:tcBorders")
            tc_pr.append(b)
        for edge, (size, color) in edges.items():
            e = OxmlElement(f"w:{edge}")
            e.set(qn("w:val"), "single"); e.set(qn("w:sz"), str(size)); e.set(qn("w:space"), "0"); e.set(qn("w:color"), color[1:])
            b.append(e)

    def box(cell, top=None):
        edge = (6, t.line)
        borders(cell, top=top or edge, left=edge, bottom=edge, right=edge)

    def margins(cell, top=0.2, bottom=0.2, left=0.25, right=0.25):
        m = OxmlElement("w:tcMar")
        for k, v in (("top", top), ("left", left), ("bottom", bottom), ("right", right)):
            e = OxmlElement(f"w:{k}")
            e.set(qn("w:w"), str(int(v * 567))); e.set(qn("w:type"), "dxa")
            m.append(e)
        cell._tc.get_or_add_tcPr().append(m)

    def table(where, rows, widths, split=False):
        tb = where.add_table(rows=rows, cols=len(widths))
        if hasattr(where, "sections"):
            tb.alignment = WD_TABLE_ALIGNMENT.CENTER
        tb.autofit = False
        pr = tb._tbl.tblPr
        pr.append(parse_xml(f'<w:tblLayout {nsdecls("w")} w:type="fixed"/>'))
        pr.append(parse_xml(f'<w:tblCellMar {nsdecls("w")}><w:left w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar>'))
        for r in tb.rows:
            if not split:
                r._tr.get_or_add_trPr().append(parse_xml(f'<w:cantSplit {nsdecls("w")}/>'))
            for c, w in zip(r.cells, widths):
                c.width = Cm(w)
        for col, w in zip(tb.columns, widths):
            col.width = Cm(w)
        return tb

    def tiny(p, pt=1):
        pf = p.paragraph_format
        pf.space_before = pf.space_after = Pt(0)
        pf.line_spacing = Pt(pt)

    def gap(where, pt=10):
        tiny(where.add_paragraph(), pt)

    def tidy(cell):
        """Empty paragraphs of a cell (python-docx needs one before and after a table) take no room."""
        for p in cell.paragraphs:
            if not p.runs and not p._p.findall(".//" + qn("w:drawing")):
                tiny(p)

    def field(p, code, size, color, bold=False):
        for kind in ("begin", None, "end"):
            r = run(p, "", size=size, color=color, bold=bold)
            if kind:
                fc = OxmlElement("w:fldChar")
                fc.set(qn("w:fldCharType"), kind)
                r._r.append(fc)
            else:
                it = OxmlElement("w:instrText")
                it.set(qn("xml:space"), "preserve")
                it.text = code
                r._r.append(it)

    def para_border(p, edge, color, size=6, space=6):
        b = OxmlElement("w:pBdr")
        e = OxmlElement(f"w:{edge}")
        e.set(qn("w:val"), "single"); e.set(qn("w:sz"), str(size)); e.set(qn("w:space"), str(space)); e.set(qn("w:color"), color[1:])
        b.append(e)
        p._p.get_or_add_pPr().append(b)

    def behind_page(p, file):
        inline = p.add_run().add_picture(file, width=Cm(21.0), height=Cm(29.7))._inline
        anchor = parse_xml(
            f'<wp:anchor {nsdecls("wp", "a", "pic", "r")} distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="0" '
            'behindDoc="1" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>'
            '<wp:positionH relativeFrom="page"><wp:posOffset>0</wp:posOffset></wp:positionH>'
            '<wp:positionV relativeFrom="page"><wp:posOffset>0</wp:posOffset></wp:positionV></wp:anchor>')
        for tag in ("wp:extent", "wp:effectExtent"):
            el = inline.find(qn(tag))
            if el is not None:
                anchor.append(deepcopy(el))
        anchor.append(OxmlElement("wp:wrapNone"))
        for tag in ("wp:docPr", "wp:cNvGraphicFramePr", "a:graphic"):
            anchor.append(deepcopy(inline.find(qn(tag))))
        inline.getparent().replace(inline, anchor)

    def wordmark(p, color, size):
        if t.logo and color != t.white:
            pic(p, doc.raster(t.logo, 0) or t.logo, 2.6)
            return
        if not doc.org:
            return
        if t.org_icon:
            pic(p, pics.badge(t.org_icon, t.white, t.accent), 0.66)
            run(p, "   ", size=size)
        run(p, doc.org.upper(), size=size, color=color, bold=True, track=32)

    # ---------- the document ----------
    d = Document()
    sec = d.sections[0]
    sec.page_width, sec.page_height = Cm(21.0), Cm(29.7)
    sec.left_margin = sec.right_margin = Cm(2.2)
    styles = d.styles
    normal = styles["Normal"]
    normal.font.name, normal.font.size = font, Pt(10)
    normal.font.color.rgb = rgb(t.ink)
    normal.element.rPr.rFonts.set(qn("w:eastAsia"), font)
    normal.paragraph_format.space_after = Pt(0)
    normal.paragraph_format.line_spacing = 1.25
    for name, size, before, after in (("Heading 1", 25, 0, 2), ("Heading 2", 13.5, 16, 6)):
        h = styles[name]
        h.font.name, h.font.size, h.font.bold = font, Pt(size), True
        h.font.color.rgb = rgb(t.primary)
        fonts = h.element.get_or_add_rPr().get_or_add_rFonts()
        for a in ("w:ascii", "w:hAnsi", "w:eastAsia", "w:cs"):
            fonts.set(qn(a), font)
        for a in ("w:asciiTheme", "w:hAnsiTheme", "w:eastAsiaTheme", "w:cstheme"):
            fonts.attrib.pop(qn(a), None)
        h.paragraph_format.space_before, h.paragraph_format.space_after = Pt(before), Pt(after)
        h.paragraph_format.keep_with_next = True
        h.paragraph_format.line_spacing = 1.05
    d.core_properties.title = meta.get("title", "")
    d.core_properties.author = meta.get("author", "")

    def inner_section(section):
        section.top_margin, section.bottom_margin = Cm(3.0), Cm(2.3)
        section.header_distance, section.footer_distance = Cm(1.1), Cm(1.0)
        for part in (section.header, section.footer):
            part.is_linked_to_previous = False
        hp = section.header.paragraphs[0]
        hp.style = normal
        tiny(hp, 14)
        hp.paragraph_format.tab_stops.add_tab_stop(Cm(CW), WD_TAB_ALIGNMENT.RIGHT)
        wordmark(hp, t.primary, 9.5)
        run(hp, "\t" + meta.get("title", ""), size=8, color=t.muted)
        para_border(hp, "bottom", t.line, space=8)
        fp = section.footer.paragraphs[0]
        fp.style = normal
        fp.paragraph_format.tab_stops.add_tab_stop(Cm(CW), WD_TAB_ALIGNMENT.RIGHT)
        para_border(fp, "top", t.line, space=8)
        run(fp, doc.footer + "\t", size=7.5, color=t.muted)
        run(fp, words["page"] + " ", size=8, color=t.muted)
        field(fp, "PAGE", 8, t.primary, bold=True)

    if meta.get("title"):
        sec.top_margin, sec.bottom_margin = Cm(2.2), Cm(2.0)
        p = d.paragraphs[0] if d.paragraphs else d.add_paragraph()
        tiny(p, 22)
        behind_page(p, pics.png(pics.cover(), 1786))
        wordmark(p, t.white, 10)
        title = meta["title"]
        longest = max(len(w) for w in title.split())
        size = max(22, min(44 if len(title) <= 44 else 34, int(470 / (0.56 * longest))))
        wide = longest * 0.56 * size > 380
        lines = max(1, -(-len(title) // int((470 if wide else 383) / (0.5 * size))))
        p = para(d, before=max(120, 270 - 46 * (lines - 1)), after=10)
        if meta.get("kicker"):
            run(p, meta["kicker"].upper(), size=10, color=t.highlight, bold=True, track=48)
        tb = table(d, 1, [CW - 0.1, 0.1] if wide else [13.5, CW - 13.5])
        para(tb.cell(0, 0), title, size=size, color=t.white, bold=True, first=True, line=0.95, after=8)
        pic(para(d, after=12), pics.rule(t.accent, 56), 2.0, 336)
        if meta.get("subtitle"):
            tb = table(d, 1, [11.5, CW - 11.5])
            para(tb.cell(0, 0), meta["subtitle"], size=13.5, color=t.soft, first=True, line=1.3)
        facts = [(words[k], meta[f]) for k, f in (("date", "date"), ("author", "author"), ("version", "version")) if meta.get(f)]
        if facts:
            frame = parse_xml(f'<w:framePr {nsdecls("w")} w:w="{int(CW * 567)}" w:hAnchor="margin" w:vAnchor="page" w:xAlign="left" w:y="{int(26.0 * 567)}" w:wrap="around"/>')
            p = para(d)
            p._p.get_or_add_pPr().append(frame)
            p.paragraph_format.tab_stops.add_tab_stop(Cm(5.4))
            p.paragraph_format.tab_stops.add_tab_stop(Cm(11.4))
            for k, (label, _) in enumerate(facts):
                run(p, ("\t" if k else "") + label.upper(), size=7.5, color=t.soft_2, bold=True, track=24)
            run(p, "\n", size=4)
            for k, (_, value) in enumerate(facts):
                run(p, ("\t" if k else "") + value, size=10, color=t.white)
        inner_section(d.add_section(WD_SECTION.NEW_PAGE))
    else:
        inner_section(sec)

    # ---------- blocks ----------
    def block(where, b, W):
        kind = b["kind"]
        top = hasattr(where, "sections")
        if kind == "h2":
            if top:
                where.add_heading(b["text"], level=2)
            else:
                para(where, b["text"], size=12, color=t.primary, bold=True, after=5)
        elif kind == "text":
            para(where, b["runs"], after=8, line=1.3)
        elif kind == "lead":
            para(where, b["runs"], size=11.5, color=t.muted, after=12, line=1.3)
        elif kind == "list":
            for n, item in enumerate(b["items"]):
                p = para(where, after=4, line=1.25)
                p.paragraph_format.left_indent, p.paragraph_format.first_line_indent = Cm(0.55), Cm(-0.55)
                p.paragraph_format.tab_stops.add_tab_stop(Cm(0.55))
                run(p, (f"{n + 1}." if b["ordered"] else "●") + "\t", size=10 if b["ordered"] else 7, color=t.accent, bold=True)
                for part, style_ in item:
                    run(p, part, bold=style_ == "b", italic=style_ == "i")
            gap(where, 5)
        elif kind == "pagebreak":
            if top:
                where.add_page_break()
        elif kind == "kpi":
            items = b["items"]
            g = 0.28
            w = (W - g * (len(items) - 1)) / len(items)
            widths = [x for k in range(len(items)) for x in ([w] if k == 0 else [g, w])]
            tb = table(where, 1, widths)
            for n, k in enumerate(items):
                c = tb.cell(0, n * 2)
                color, tint = doc.kpi_colors(n)
                box(c, top=(24, color if n % 4 != 1 else t.highlight))
                margins(c, 0.3, 0.3, 0.32, 0.2)
                first = True
                if k["icon"]:
                    pic(para(c, first=True, after=5), pics.badge(k["icon"], color, tint), 0.95)
                    first = False
                big = 24 if len(k["value"]) + len(k["unit"]) <= 9 and W > 12 else 18
                p = para(c, first=first, line=1.0)
                run(p, k["value"], size=big, color=t.primary, bold=True)
                if k["unit"]:
                    run(p, " " + k["unit"], size=11 if len(k["unit"]) <= 5 else 9, color=t.muted, bold=True)
                para(c, k["label"], size=8.5, color=t.muted, after=3)
                if k["delta"]:
                    para(c, k["delta"], size=8, color=t.accent_d, bold=True)
                tidy(c)
            gap(where, 12)
        elif kind == "cards":
            items = b["items"]
            g = 0.28
            w = (W - g * (len(items) - 1)) / len(items)
            widths = [x for k in range(len(items)) for x in ([w] if k == 0 else [g, w])]
            tb = table(where, 1, widths)
            for n, k in enumerate(items):
                c = tb.cell(0, n * 2)
                box(c)
                margins(c, 0.35, 0.3, 0.38, 0.3)
                first = True
                if k["icon"]:
                    pic(para(c, first=True, after=5), pics.badge(k["icon"], t.white, t.primary), 0.95)
                    first = False
                para(c, k["title"], size=11.5, color=t.primary, bold=True, first=first)
                p = para(c, k["text"], size=9, color=t.muted, line=1.25, after=4)
                if k["value"]:
                    para_border(p, "bottom", t.line, space=7)
                    para(c, k["value"], size=16, color=t.accent, bold=True, before=6)
            gap(where, 12)
        elif kind == "timeline":
            items = b["items"]
            tb = table(where, 1, [W / len(items)] * len(items))
            for c, k in zip(tb.rows[0].cells, items):
                borders(c, top=(24, t.accent if k["done"] else t.line))
                margins(c, 0.25, 0.1, 0, 0.3)
                pic(para(c, first=True, after=3), pics.dot(k["done"]), 0.55)
                p = para(c)
                run(p, k["when"].upper(), size=8, color=t.accent, bold=True, track=24)
                para(c, k["title"], size=11, color=t.primary, bold=True)
                if k["text"]:
                    para(c, k["text"], size=9, color=t.muted, line=1.25)
            gap(where, 12)
        elif kind == "steps":
            has_when = any(k["when"] for k in b["items"])
            widths = [1.1, W - 1.1 - (3.8 if has_when else 0)] + ([3.8] if has_when else [])
            tb = table(where, len(b["items"]), widths)
            for n, (r, k) in enumerate(zip(tb.rows, b["items"])):
                for c in r.cells:
                    borders(c, bottom=(4, t.line))
                    margins(c, 0.16, 0.16, 0, 0)
                    c.vertical_alignment = MIDDLE
                pic(para(r.cells[0], first=True), pics.number(n + 1, t.accent_d, t.accent_l), 0.62)
                para(r.cells[1], k["text"], size=10, first=True)
                if has_when:
                    para(r.cells[2], k["when"], size=8.5, color=t.muted, first=True, align="r")
            gap(where, 12)
        elif kind == "callout":
            fill, strong, _, icon = t.tone(b["tone"])
            tb = table(where, 1, [1.55, W - 1.55])
            a, c = tb.rows[0].cells
            shade(a, fill); shade(c, fill)
            margins(a, 0.32, 0.3, 0.4, 0); margins(c, 0.3, 0.3, 0.1, 0.4)
            pic(para(a, first=True), pics.badge(icon, strong, t.white, True), 0.85)
            if b["title"]:
                para(c, b["title"], size=10.5, color=t.primary, bold=True, first=True)
            para(c, b["runs"], size=9.5, line=1.3, first=not b["title"])
            gap(where, 12)
        elif kind == "quote":
            tb = table(where, 1, [1.5, W - 1.5])
            para(tb.cell(0, 0), "“", size=60, color=t.accent, bold=True, first=True, line=0.8)
            c = tb.cell(0, 1)
            p = para(c, first=True, line=1.3, after=6)
            run(p, b["text"], size=14, color=t.primary, italic=True)
            if b["source"]:
                para(c, b["source"], size=9, color=t.muted)
            gap(where, 12)
        elif kind == "banner":
            tb = table(where, 1, [2.0, W - 2.0])
            a, c = tb.rows[0].cells
            for x in (a, c):
                shade(x, t.primary)
                x.vertical_alignment = MIDDLE
            margins(a, 0.45, 0.45, 0.5, 0); margins(c, 0.45, 0.45, 0.2, 0.5)
            pic(para(a, first=True), pics.badge(b["icon"], t.primary, t.highlight, True), 1.15)
            first = True
            if b["kicker"]:
                p = para(c, first=True)
                run(p, b["kicker"].upper(), size=8, color=t.highlight, bold=True, track=32)
                first = False
            para(c, b["title"], size=16, color=t.white, bold=True, first=first)
            if b["text"]:
                para(c, b["text"], size=9.5, color=t.soft)
            gap(where, 12)
        elif kind == "chart":
            narrow = W < 11
            svg = pics.chart(b, 360 if narrow else (540 if b["style"] == "donut" else 640), 250 if narrow else (230 if b["style"] == "donut" else 290))
            tb = table(where, 1, [W])
            c = tb.cell(0, 0)
            box(c)
            margins(c, 0.3, 0.25, 0.3, 0.3)
            if b["title"]:
                para(c, b["title"], size=9, color=t.primary, bold=True, first=True, after=4)
            width = (W - 0.7) * (0.86 if b["style"] == "donut" and not narrow else 1.0)
            pic(para(c, first=not b["title"], align="c"), svg, width, 1800)
            gap(where, 12)
        elif kind == "image":
            file = doc.raster(b["path"], b["line"])
            if file:
                pic(para(where, after=3), file, W)
                if b["caption"]:
                    para(where, b["caption"], size=8, color=t.muted)
                gap(where, 10)
        elif kind == "table":
            weights = []
            for k, c in enumerate(b["cols"]):
                longest = max([len(b["head"][k])] + [len(r[k]["text"]) for r in b["rows"]])
                pill = any("pill" in r[k] for r in b["rows"])
                weights.append(17 if c == "bar" else max(len(b["head"][k]) * 0.9, min(10, longest + 2)) if c == "num"
                               else max(11, longest + 3) if pill else max(7, min(32, longest + 2)))
            widths = [W * w / sum(weights) for w in weights]
            tb = table(where, 1 + len(b["rows"]), widths, split=True)
            aligns = ["r" if c == "num" else "c" if any("pill" in r[k] for r in b["rows"]) else "l" for k, c in enumerate(b["cols"])]
            small = W / len(b["cols"]) < 2.6
            for c, h, a in zip(tb.rows[0].cells, b["head"], aligns):
                shade(c, t.primary)
                margins(c, 0.22, 0.22, 0.25, 0.25)
                c.vertical_alignment = MIDDLE
                p = para(c, first=True, align=a)
                run(p, h.upper(), size=7 if small else 7.5, color=t.white, bold=True, track=10)
            tb.rows[0]._tr.get_or_add_trPr().append(parse_xml(f'<w:tblHeader {nsdecls("w")}/>'))
            for n, row in enumerate(b["rows"]):
                r = tb.rows[n + 1]
                r._tr.get_or_add_trPr().append(parse_xml(f'<w:cantSplit {nsdecls("w")}/>'))
                for k, (c, cell) in enumerate(zip(r.cells, row)):
                    margins(c, 0.2, 0.2, 0.25, 0.25)
                    c.vertical_alignment = MIDDLE
                    borders(c, bottom=(4, t.line))
                    if n % 2 == 1:
                        shade(c, t.paper)
                    size = 9 if small else 10
                    if "pill" in cell:
                        fill, _, fg, _ = t.tone(cell["pill"])
                        p = para(c, first=True, align="c")
                        run(p, f" {cell['text']} ", size=8, color=fg, bold=True, shade=fill)
                    elif "bar" in cell:
                        p = para(c, first=True)
                        pic(p, pics.bar(cell["bar"], doc.bar_color(cell["bar"])), max(1.0, min(2.3, widths[k] - 2.0)), 600)
                        run(p, "  " + cell["text"].replace(" ", " "), size=9, bold=True)
                    else:
                        para(c, cell["runs"], size=size, color=t.primary if k == 0 else None, bold=k == 0, first=True, align=aligns[k])
            gap(where, 12)
        elif kind == "columns":
            cols = b["cols"]
            weights = [1.5 if any(x["kind"] in ("chart", "table", "image") for x in col) and len(cols) == 2 else 1.0 for col in cols]
            if len(set(weights)) == 1:
                weights = [1.0] * len(cols)
            g = 0.45
            free = W - g * (len(cols) - 1)
            widths_c = [free * w / sum(weights) for w in weights]
            widths = [x for k, w in enumerate(widths_c) for x in ([w] if k == 0 else [g, w])]
            tb = table(where, 1, widths, split=True)
            for n, col in enumerate(cols):
                c = tb.cell(0, n * 2)
                for x in col:
                    block(c, x, widths_c[n])
                tidy(c)
            gap(where, 4)

    groups = chapters(doc.blocks)
    numbered = sum(1 for g in groups if g[0]) > 1
    number = 0
    for title, _, blocks in groups:
        if title is not None:
            number += 1
            if numbered:
                p = para(d, keep=True, before=30 if number > 1 else 0)
                run(p, f"{words['chapter'].upper()} {number:02d}", size=8.5, color=t.accent, bold=True, track=40)
            h = d.add_heading(title, level=1)
            if number > 1 and not numbered:
                h.paragraph_format.space_before = Pt(30)
            pic(para(d, after=8, keep=True), pics.rule(t.highlight, 40), 1.4, 320)
        for b in blocks:
            block(d, b, CW)

    # A first paragraph that python-docx leaves empty when the document has no title page.
    first = d.paragraphs[0] if d.paragraphs else None
    if first is not None and not meta.get("title") and not first.runs and not first._p.findall(".//" + qn("w:drawing")):
        first._p.getparent().remove(first._p)
    d.save(str(out_file))
