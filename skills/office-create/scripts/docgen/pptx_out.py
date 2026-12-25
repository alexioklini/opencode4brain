"""PowerPoint: every '#' heading is a slide; its blocks are laid out in rows and columns by themselves."""
import math

from lxml import etree
from pptx import Presentation
from pptx.chart.data import CategoryChartData
from pptx.dml.color import RGBColor
from pptx.enum.dml import MSO_LINE
from pptx.enum.chart import XL_CHART_TYPE, XL_LABEL_POSITION, XL_LEGEND_POSITION
from pptx.enum.shapes import MSO_SHAPE
from pptx.enum.text import MSO_ANCHOR, PP_ALIGN
from pptx.oxml.ns import qn
from pptx.util import Inches, Pt

from .assets import fmt, ticks
from .parse import chapters

W, H, MX = 13.333, 7.5, 0.75
BOTTOM = 6.62
GAP = 0.24
WIDE = ("kpi", "cards", "timeline", "table", "steps", "banner", "columns")
PROSE = ("text", "list", "h2", "lead")


def rgb(color):
    return RGBColor.from_string(color.strip("#"))


def text_height(chars, width, size, spacing=1.2, glyph=0.5):
    """Inches a text of `chars` characters takes at `size` pt in a box `width` inches wide."""
    per_line = max(4, width * 72 / (size * glyph))
    return math.ceil(max(1, chars) / per_line) * size * spacing / 72


def render(doc, out_file):
    t, pics, meta, problems = doc.theme, doc.pictures, doc.meta, doc.problems
    font = t.font_office
    prs = Presentation()
    prs.slide_width, prs.slide_height = Inches(W), Inches(H)
    blank = prs.slide_layouts[6]
    prs.core_properties.title = meta.get("title", "")
    prs.core_properties.author = meta.get("author", "")

    # ---------- drawing helpers ----------
    def shape(s, kind, x, y, w, h, fill=None, line=None, lw=0.75, radius=None):
        sh = s.shapes.add_shape(kind, Inches(x), Inches(y), Inches(max(w, 0.01)), Inches(max(h, 0.01)))
        style = sh._element.find(qn("p:style"))
        if style is not None:
            sh._element.remove(style)
        if fill:
            sh.fill.solid()
            sh.fill.fore_color.rgb = rgb(fill)
        else:
            sh.fill.background()
        if line:
            sh.line.color.rgb = rgb(line)
            sh.line.width = Pt(lw)
        else:
            sh.line.fill.background()
        if radius is not None and kind == MSO_SHAPE.ROUNDED_RECTANGLE:
            sh.adjustments[0] = min(0.5, radius / max(0.01, min(w, h)))
        return sh

    def box(s, x, y, w, h, fill=t.white, line=None, radius=0.12, lw=0.75):
        return shape(s, MSO_SHAPE.ROUNDED_RECTANGLE, x, y, w, h, fill, line, lw, radius)

    def oval(s, x, y, d, fill=None, line=None, lw=1.0):
        return shape(s, MSO_SHAPE.OVAL, x, y, d, d, fill, line, lw)

    def rule(s, x, y, w, color):
        return shape(s, MSO_SHAPE.RECTANGLE, x, y, w, 0.012, color)

    def text(s, x, y, w, h, paras, size=14, color=None, bold=False, align="l", anchor="t", track=None, line=None, fit=False, after=0):
        """paras: a string, or a list of paragraphs; a paragraph is a string or a list of (text, {size, color, bold, italic})."""
        tb = s.shapes.add_textbox(Inches(x), Inches(y), Inches(max(w, 0.1)), Inches(max(h, 0.1)))
        tf = tb.text_frame
        tf.word_wrap = True
        tf.margin_left = tf.margin_right = tf.margin_top = tf.margin_bottom = 0
        tf.vertical_anchor = {"t": MSO_ANCHOR.TOP, "m": MSO_ANCHOR.MIDDLE, "b": MSO_ANCHOR.BOTTOM}[anchor]
        # `fit` marks boxes whose text length is not known beforehand. No autofit is set: the programs
        # shrink such text each in their own way; the sizes are chosen here instead.
        paras = paras if isinstance(paras, list) else [paras]
        for n, par in enumerate(paras):
            p = tf.paragraphs[0] if n == 0 else tf.add_paragraph()
            p.alignment = {"l": PP_ALIGN.LEFT, "c": PP_ALIGN.CENTER, "r": PP_ALIGN.RIGHT}[align]
            if line:
                p.line_spacing = line
            if after and n:
                p.space_before = Pt(after)
            for part, o in (par if isinstance(par, list) else [(par, {})]):
                if o.get("indent"):
                    ppr = p._p.get_or_add_pPr()
                    ppr.set("marL", str(int(Inches(o["indent"]))))
                    ppr.set("indent", str(-int(Inches(o["indent"]))))
                    continue
                r = p.add_run()
                r.text = part
                f = r.font
                f.name = font
                f.size = Pt(o.get("size", size))
                f.bold = o.get("bold", bold)
                f.italic = o.get("italic", False)
                f.color.rgb = rgb(o.get("color", color or t.ink))
                if track:
                    r._r.get_or_add_rPr().set("spc", str(track))
        return tb

    def runs(parts, **base):
        return [(part, {**base, **({"bold": True} if style == "b" else {"italic": True} if style == "i" else {})}) for part, style in parts if part]

    def length(parts):
        return sum(len(p) for p, _ in parts)

    def icon(s, name, color, x, y, size):
        s.shapes.add_picture(pics.png(pics.icon(name, color), 256), Inches(x), Inches(y), Inches(size), Inches(size))

    def badge(s, name, x, y, d, fill, color, round_=False):
        (oval(s, x, y, d, fill) if round_ else box(s, x, y, d, d, fill, radius=d * 0.2))
        pad = d * 0.25
        icon(s, name, color, x + pad, y + pad, d - 2 * pad)

    def wordmark(s, x, y, dark=False):
        if t.logo and not dark:
            file = doc.raster(t.logo, 0)
            if file:
                s.shapes.add_picture(file, Inches(x), Inches(y), height=Inches(0.36))
            return
        if not doc.org:
            return
        dx = 0
        if t.org_icon:
            badge(s, t.org_icon, x, y, 0.36, t.accent, t.white)
            dx = 0.48
        text(s, x + dx, y, 6, 0.36, doc.org.upper(), size=10.5, color=t.white if dark else t.primary, bold=True, anchor="m", track=200)

    def background(s, color):
        s.background.fill.solid()
        s.background.fill.fore_color.rgb = rgb(color)

    # ---------- natural heights ----------
    def prose_size(unit, w, h):
        chars = sum(length(b["runs"]) if b["kind"] in ("text", "lead") else len(b["text"]) if b["kind"] == "h2"
                    else sum(length(i) + 30 for i in b["items"]) for b in unit["blocks"])
        paragraphs = sum(1 if b["kind"] != "list" else len(b["items"]) for b in unit["blocks"])
        for size in (24, 22, 20, 18, 17, 16, 15, 14, 13, 12, 11):
            if text_height(chars, w, size, 1.25) + paragraphs * size * 0.55 / 72 <= h + 0.06:
                return size
        return 11

    def natural(unit, w):
        kind = unit["kind"]
        b = unit.get("block")
        if kind == "prose":
            chars = sum(length(x["runs"]) if x["kind"] in ("text", "lead") else len(x["text"]) if x["kind"] == "h2"
                        else sum(length(i) + 30 for i in x["items"]) for x in unit["blocks"])
            paragraphs = sum(1 if x["kind"] != "list" else len(x["items"]) for x in unit["blocks"])
            return text_height(chars, w, 16, 1.25) + paragraphs * 16 * 0.55 / 72
        if kind == "kpi":
            cw = (w - GAP * (len(b["items"]) - 1)) / len(b["items"])
            if cw < 1.9:
                return 0.62 * len(b["items"])
            return 1.66 + max(text_height(len(k["label"]), cw - 0.56, 11.5, 1.3) for k in b["items"])
        if kind == "cards":
            cw = (w - GAP * (len(b["items"]) - 1)) / len(b["items"]) - 0.7
            body = max(text_height(length(k["text"]), cw, 14, 1.25) for k in b["items"]) + 0.25
            numbers = any(len(k["title"]) <= 6 and any(ch.isdigit() for ch in k["title"]) for k in b["items"])
            return 1.5 + body + (0.75 if any(k["value"] for k in b["items"]) else 0.0) + (0.0 if any(k["icon"] for k in b["items"]) else -0.75) + (0.25 if numbers else 0.0)
        if kind == "timeline":
            cw = w / len(b["items"]) - 0.8
            return 2.15 + max(text_height(len(k["text"]), cw, 12.5, 1.25) for k in b["items"])
        if kind == "steps":
            return 0.58 * len(b["items"])
        if kind == "banner":
            return 1.3 + (0.3 if b["text"] else 0)
        if kind == "callout":
            return 0.55 + (0.3 if b["title"] else 0) + text_height(length(b["runs"]), w - 1.5, 12.5, 1.25)
        if kind == "quote":
            return 0.3 + text_height(len(b["text"]), w - 1.0, 20, 1.25) + (0.4 if b["source"] else 0)
        if kind == "table":
            return 0.75 + 0.5 * len(b["rows"]) + 0.2
        if kind == "chart":
            return 3.3
        if kind == "image":
            return 3.3
        if kind == "columns":
            cw = (w - GAP * (len(unit["cols"]) - 1)) / len(unit["cols"])
            return max(sum(natural(u, cw) for u in col) + GAP * (len(col) - 1) for col in unit["cols"])
        return 1.0

    def flexible(unit):
        return unit["kind"] in ("chart", "image", "table") or (unit["kind"] == "columns" and any(flexible(u) for col in unit["cols"] for u in col))

    def units(blocks):
        out = []
        for b in blocks:
            if b["kind"] == "pagebreak":
                continue
            if b["kind"] in PROSE:
                if out and out[-1]["kind"] == "prose":
                    out[-1]["blocks"].append(b)
                else:
                    out.append({"kind": "prose", "blocks": [b]})
            elif b["kind"] == "columns":
                out.append({"kind": "columns", "cols": [units(col) for col in b["cols"]], "block": b})
            else:
                out.append({"kind": b["kind"], "block": b})
        return out

    def stack(s, items, x, y, w, h, nested=False):
        """Units below each other in the rect; free room goes to charts, pictures and tables."""
        if not items:
            return
        wants = [natural(u, w) for u in items]
        free = h - GAP * (len(items) - 1)
        total = sum(wants)
        if total > free:
            # a chart or picture gives way first: figures and cards squeezed below their text lay over
            # their own edge (picture for the news of Beta 292)
            soft = sum(v for v, u in zip(wants, items) if u["kind"] in ("chart", "image"))
            keep = free - (total - soft)
            if soft and keep >= soft * 0.55:
                wants = [v * keep / soft if u["kind"] in ("chart", "image") else v for v, u in zip(wants, items)]
            else:
                wants = [v * free / total for v in wants]
        else:
            left = free - total
            flex = [k for k, u in enumerate(items) if flexible(u)]
            for k in flex:
                add = min(left / len(flex), 1.3 if items[k]["kind"] == "table" else 9.0)
                wants[k] += add
            left = free - sum(wants)
            caps = {"cards": 0.8, "timeline": 0.5, "kpi": 0.5, "callout": 0.5, "banner": 0.3, "quote": 0.5, "steps": 0.5, "prose": 1.5, "columns": 0.5}
            grow = [(k, caps[u["kind"]] * wants[k]) for k, u in enumerate(items) if u["kind"] in caps and not flexible(u)]
            for k, cap in grow:
                wants[k] += min(cap, left / len(grow))
        rest = h - sum(wants) - GAP * (len(items) - 1)
        top = y + max(0.0, rest) * (0.5 if nested else 0.3)
        for u, height in zip(items, wants):
            draw(s, u, x, top, w, height)
            top += height + GAP

    # ---------- blocks ----------
    def draw(s, unit, x, y, w, h):
        kind = unit["kind"]
        b = unit.get("block")
        z = max(1.0, min(1.5, h / max(0.1, natural(unit, w))))     # a block with room to spare is drawn larger
        if kind == "columns":
            cols = unit["cols"]
            weights = [1.0 + (0.35 if any(u["kind"] in ("chart", "image") for u in col) else 0.0)
                       + (0.6 if any(u["kind"] == "table" for u in col) else 0.0) if len(cols) == 2 else 1.0 for col in cols]
            if len(set(weights)) == 1:
                weights = [1.0] * len(cols)
            free = w - GAP * (len(cols) - 1)
            left = x
            for col, weight in zip(cols, weights):
                cw = free * weight / sum(weights)
                stack(s, col, left, y, cw, h, nested=True)
                left += cw + GAP
        elif kind == "prose":
            size = prose_size(unit, w, h)
            paras = []
            for item in unit["blocks"]:
                if item["kind"] == "h2":
                    paras.append([(item["text"], {"size": size + 2, "bold": True, "color": t.primary})])
                elif item["kind"] == "lead":
                    paras.append(runs(item["runs"], color=t.muted))
                elif item["kind"] == "text":
                    paras.append(runs(item["runs"]))
                else:
                    for n, entry in enumerate(item["items"]):
                        mark = f"{n + 1}." if item["ordered"] else "●"
                        paras.append([("", {"indent": 0.32}), (mark + "\t", {"color": t.accent, "bold": True, "size": size if item["ordered"] else size * 0.6})]
                                     + runs(entry))
            tb = text(s, x, y, w, h, paras, size=size, line=1.12, after=size * 0.55, fit=True)
            for p in tb.text_frame.paragraphs:
                ppr = p._p.get_or_add_pPr()
                if ppr.get("marL"):
                    tabs = etree.SubElement(ppr, qn("a:tabLst"))
                    etree.SubElement(tabs, qn("a:tab")).set("pos", ppr.get("marL"))
        elif kind == "kpi":
            items = b["items"]
            cw = (w - GAP * (len(items) - 1)) / len(items)
            if cw < 1.9:      # too narrow for cards (inside a column): one line per number
                row = min(0.8, h / len(items))
                for n, k in enumerate(items):
                    ry = y + n * row
                    value = k["value"] + (" " + k["unit"] if k["unit"] else "")
                    vw = min(w * 0.5, 0.3 + len(value) * 0.2)
                    text(s, x, ry, vw, row, value, size=22, color=t.primary, bold=True, anchor="m")
                    text(s, x + vw + 0.15, ry, w - vw - 0.15, row, k["label"], size=12.5, color=t.muted, anchor="m")
                    rule(s, x, ry + row - 0.006, w, t.line)
                return
            fits = [len(k["value"]) + len(k["unit"]) * 0.6 for k in items]
            share = (cw - 0.56 * z) * 3.3 / z
            big = (30 if max(fits) <= share else 22 if max(fits) <= share * 1.4 else 16) * z
            icons = h > natural(unit, w) - 0.1       # squeezed: without the row of icons
            for n, k in enumerate(items):
                cx = x + n * (cw + GAP)
                color, tint = doc.kpi_colors(n)
                box(s, cx, y, cw, h, t.white, t.line, radius=0.2)
                pad = 0.28 * z
                top = y + (0.24 if icons else 0.06) * z
                if k["icon"] and icons:
                    badge(s, k["icon"], cx + pad, top, 0.56 * z, tint, color)
                if k["delta"]:
                    dw = min(cw - 2 * pad - 0.7 * z, (0.3 + len(k["delta"]) * 0.085) * z)
                    box(s, cx + cw - pad - dw, top + 0.13 * z, dw, 0.3 * z, t.accent_l, radius=0.15 * z)
                    text(s, cx + cw - pad - dw, top + 0.13 * z, dw, 0.3 * z, k["delta"], size=9.5 * z, color=t.accent_d, bold=True, align="c", anchor="m")
                vy = top + (0.68 if icons and (k["icon"] or k["delta"]) else 0.1) * z
                text(s, cx + pad, vy, cw - 2 * pad, 0.6 * z, [[(k["value"], {"size": big, "bold": True, "color": t.primary})]
                     + ([(" " + k["unit"], {"size": 13 * z, "bold": True, "color": t.muted})] if k["unit"] else [])], anchor="m")
                text(s, cx + pad, vy + 0.6 * z, cw - 2 * pad, 0.4 * z, k["label"], size=max(11, 11.5 * z), color=t.muted)
        elif kind == "cards":
            items = b["items"]
            cw = (w - GAP * (len(items) - 1)) / len(items)
            tops = [t.accent, t.primary, t.highlight, t.accent]
            # squeezed on a full slide: without the row of icons, else value and text lay over each other
            # (mac-test, Beta 290)
            icons = h > natural(unit, w) - 0.25
            for n, k in enumerate(items):
                cx = x + n * (cw + GAP)
                box(s, cx, y, cw, h, t.white, t.line, radius=0.2)
                box(s, cx, y, cw, 0.09, tops[n % 4], radius=0.04)
                pad = 0.34
                top = y + (0.38 if icons else 0.2)
                if k["icon"] and icons:
                    color, tint = doc.kpi_colors(n)
                    badge(s, k["icon"], cx + pad, top, 0.66, tint, color)
                    text(s, cx + cw - 1.2, top, 0.86, 0.66, f"{n + 1:02d}", size=30, color=t.primary_l, bold=True, align="r", anchor="m")
                    top += 0.9
                number_title = len(k["title"]) <= 6 and any(ch.isdigit() for ch in k["title"])
                title_size = 36 if number_title else 19 if len(k["title"]) * 0.14 < cw - 2 * pad else 15
                text(s, cx + pad, top, cw - 2 * pad, 0.65 if number_title else 0.45, k["title"], size=title_size, color=t.accent if number_title else t.primary, bold=True, anchor="m")
                top += 0.78 if number_title else 0.55
                room = y + h - top - (0.95 if k["value"] else 0.25)
                longest = max(length(i["text"]) for i in items)
                size = next((v for v in (16, 15, 14, 13, 12.5, 12) if text_height(longest, cw - 2 * pad, v, 1.25) <= room * 0.85), 12)
                text(s, cx + pad, top, cw - 2 * pad, max(0.3, room), [runs(k["text"], color=t.muted)], size=size, line=1.15, fit=True)
                if k["value"]:
                    rule(s, cx + pad, y + h - 0.88, cw - 2 * pad, t.line)
                    text(s, cx + pad, y + h - 0.76, cw - 2 * pad, 0.5, k["value"], size=20, color=t.accent, bold=True, anchor="m")
        elif kind == "timeline":
            items = b["items"]
            sw = w / len(items)
            ly = y + 0.36
            rule(s, x + 0.4, ly - 0.02, w - sw + 0.0, t.line).height = Inches(0.04)
            done = sum(1 for k in items if k["done"])
            if done:
                rule(s, x + 0.4, ly - 0.02, sw * min(done, len(items) - 1), t.accent).height = Inches(0.04)
            for n, k in enumerate(items):
                cx = x + n * sw
                oval(s, cx + 0.08, ly - 0.32, 0.64, t.accent if k["done"] else t.white, t.accent, 2.25)
                if k["done"]:
                    icon(s, "check", t.white, cx + 0.24, ly - 0.16, 0.32)
                else:
                    text(s, cx + 0.08, ly - 0.32, 0.64, 0.64, str(n + 1), size=14, color=t.accent, bold=True, align="c", anchor="m")
                top = y + 0.95
                box(s, cx, top, sw - 0.22, h - 0.95, t.accent_l if k["done"] else t.paper, radius=0.14)
                text(s, cx + 0.26, top + 0.2, sw - 0.74, 0.25, k["when"].upper(), size=10, color=t.accent_d if k["done"] else t.accent, bold=True, track=200)
                title_size = 16 if len(k["title"]) * 0.115 < sw - 0.74 else 13
                text(s, cx + 0.26, top + 0.48, sw - 0.74, 0.4, k["title"], size=title_size, color=t.primary, bold=True, anchor="m")
                if k["text"]:
                    room = h - 2.08
                    longest = max(len(i["text"]) for i in items)
                    size = next((v for v in (14, 13, 12.5, 12, 11.5, 11) if text_height(longest, sw - 0.74, v, 1.25) <= room), 11)
                    text(s, cx + 0.26, top + 0.98, sw - 0.74, max(0.3, room), k["text"], size=size, color=t.muted, line=1.15, fit=True)
        elif kind == "steps":
            row = min(0.95, h / len(b["items"]))
            size = 20 if row >= 0.8 else 17 if row >= 0.66 else 15 if row >= 0.55 else 12
            for n, k in enumerate(b["items"]):
                ry = y + n * row
                d = min(0.42, row - 0.12)
                oval(s, x, ry + (row - d) / 2, d, t.accent_l)
                text(s, x, ry + (row - d) / 2, d, d, str(n + 1), size=size - 2, color=t.accent_d, bold=True, align="c", anchor="m")
                when = 2.8 if k["when"] else 0
                text(s, x + d + 0.22, ry, w - d - 0.22 - when, row, [runs(k["text"])], size=size, anchor="m")
                if k["when"]:
                    text(s, x + w - when, ry, when, row, k["when"], size=size - 3, color=t.muted, align="r", anchor="m")
                rule(s, x, ry + row - 0.006, w, t.line)
        elif kind == "callout":
            fill, strong, _, name = t.tone(b["tone"])
            box(s, x, y, w, h, fill, radius=0.2)
            d = min(0.62 * z, h - 0.3)
            badge(s, name, x + 0.28, y + (h - d) / 2, d, t.white, strong, True)
            paras = ([[(b["title"], {"bold": True, "color": t.primary, "size": 14 * z})]] if b["title"] else []) + [runs(b["runs"])]
            text(s, x + 0.28 + d + 0.24, y + 0.2, w - d - 0.8, h - 0.4, paras, size=12.5 * z, line=1.15, anchor="m", fit=True)
        elif kind == "quote":
            text(s, x, y - 0.25, 0.9, 1.2, "“", size=80, color=t.accent, bold=True)
            size = next((z for z in (24, 22, 20, 18, 16, 14) if text_height(len(b["text"]), w - 1.0, z, 1.25) <= h - (0.5 if b["source"] else 0.1)), 14)
            paras = [[(b["text"], {"italic": True, "color": t.primary, "size": size})]]
            if b["source"]:
                paras.append([(b["source"], {"color": t.muted, "size": 12})])
            text(s, x + 1.0, y, w - 1.0, h, paras, line=1.15, after=10, fit=True)
        elif kind == "banner":
            box(s, x, y, w, h, t.primary, radius=0.2)
            oval(s, x + w - 1.25, y + h * 0.18, min(0.8, h * 0.6), t.accent)
            oval(s, x + w - 0.72, y + h * 0.48, min(0.42, h * 0.32), t.highlight)
            d = min(0.78, h - 0.4)
            badge(s, b["icon"], x + 0.38, y + (h - d) / 2, d, t.highlight, t.primary, True)
            paras = ([[(b["kicker"].upper(), {"size": 10, "bold": True, "color": t.highlight})]] if b["kicker"] else []) \
                + [[(b["title"], {"size": 22 if len(b["title"]) < 48 else 18, "bold": True, "color": t.white})]] \
                + ([[(b["text"], {"size": 12.5, "color": t.soft})]] if b["text"] else [])
            text(s, x + 0.38 + d + 0.3, y + 0.12, w - d - 2.4, h - 0.24, paras, anchor="m", line=1.1, fit=True)
        elif kind == "image":
            file = doc.raster(b["path"], b["line"])
            if not file:
                return
            from PIL import Image
            with Image.open(file) as im:
                ratio = im.width / im.height
            cap = 0.32 if b["caption"] else 0
            ph = h - cap
            pw = min(w, ph * ratio)
            ph = pw / ratio
            s.shapes.add_picture(file, Inches(x + (w - pw) / 2), Inches(y), Inches(pw), Inches(ph))
            if b["caption"]:
                text(s, x, y + ph + 0.08, w, 0.26, b["caption"], size=10, color=t.muted, align="c")
        elif kind == "chart":
            chart(s, b, x, y, w, h)
        elif kind == "table":
            table(s, b, x, y, w, h)

    def chart(s, b, x, y, w, h):
        box(s, x, y, w, h, t.white, t.line, radius=0.2)
        top = y + 0.2
        if b["title"]:
            text(s, x + 0.3, top, w - 0.6, 0.3, b["title"], size=12.5, color=t.primary, bold=True, anchor="m")
            top += 0.42
        style = b["style"]
        data = CategoryChartData()
        data.categories = b["labels"]
        series = b["series"] if style != "donut" else b["series"][:1]
        for name, values in series:
            data.add_series(name or " ", values)
        ch_h = y + h - top - 0.12
        if style == "donut":
            d = min(ch_h, w * 0.42)
            frame = s.shapes.add_chart(XL_CHART_TYPE.DOUGHNUT, Inches(x + 0.12), Inches(top + (ch_h - d) / 2), Inches(d), Inches(d), data)
            ch = frame.chart
            ch.has_legend = False
            ch.has_title = False
            parts = pics.donut_parts(b)
            for n, (_, _, _, color) in enumerate(parts):
                point = ch.plots[0].series[0].points[n]
                point.format.fill.solid()
                point.format.fill.fore_color.rgb = rgb(color)
                point.format.line.color.rgb = rgb(t.white)
                point.format.line.width = Pt(2)
            node = ch._chartSpace.find(".//" + qn("c:doughnutChart"))
            hole = node.find(qn("c:holeSize"))
            if hole is None:
                hole = etree.SubElement(node, qn("c:holeSize"))
            hole.set("val", "66")
            best = max(parts, key=lambda p: p[2])
            text(s, x + 0.12, top + (ch_h - d) / 2, d, d, f"{fmt(best[2] * 100, 0)} %", size=max(14, d * 9), color=t.primary, bold=True, align="c", anchor="m")
            lx = x + 0.12 + d + 0.25
            lw = x + w - lx - 0.3
            row = min(0.5, ch_h / len(parts))
            ly = top + (ch_h - row * len(parts)) / 2
            for n, (label, _, share, color) in enumerate(parts):
                ry = ly + n * row
                box(s, lx, ry + row / 2 - 0.08, 0.16, 0.16, color, radius=0.04)
                text(s, lx + 0.26, ry, lw - 0.95, row, label, size=11.5 if lw > 3 else 10, anchor="m")
                text(s, lx + lw - 0.7, ry, 0.7, row, f"{fmt(share * 100, 0)} %", size=12, color=t.primary, bold=True, align="r", anchor="m")
            return
        kind = {"bar": XL_CHART_TYPE.COLUMN_CLUSTERED, "hbar": XL_CHART_TYPE.BAR_CLUSTERED, "line": XL_CHART_TYPE.LINE_MARKERS}[style]
        frame = s.shapes.add_chart(kind, Inches(x + 0.12), Inches(top), Inches(w - 0.24), Inches(ch_h), data)
        ch = frame.chart
        ch.has_title = False
        ch.font.name, ch.font.size = font, Pt(10)
        ch.font.color.rgb = rgb(t.muted)
        named = len(series) > 1 and any(n for n, _ in series)
        ch.has_legend = named
        if named:
            ch.legend.position = XL_LEGEND_POSITION.TOP
            ch.legend.include_in_layout = False
            ch.legend.font.size = Pt(10)
        plot = ch.plots[0]
        colors = [t.accent, t.primary, t.highlight]
        for n, ser in enumerate(plot.series):
            if style == "line":
                ser.format.line.color.rgb = rgb(colors[n])
                ser.format.line.width = Pt(2.5)
                ser.smooth = False  # PowerPoint's own smoothing swings beyond the values
                ser.marker.format.fill.solid()
                ser.marker.format.fill.fore_color.rgb = rgb(t.white)
                ser.marker.format.line.color.rgb = rgb(colors[n])
                ser.marker.size = 7
            else:
                ser.format.fill.solid()
                ser.format.fill.fore_color.rgb = rgb(colors[n])
        if style != "line":
            plot.gap_width = 55 if style == "bar" else 70
            if style == "hbar":
                ch.category_axis.reverse_order = True
        if len(series) == 1 and len(b["labels"]) <= 14:
            plot.has_data_labels = True
            labels = plot.data_labels
            decimals = any(abs(v - round(v)) > 1e-9 for v in series[0][1])
            labels.number_format = "#,##0.0" if decimals else "#,##0"
            labels.number_format_is_linked = False
            labels.font.size, labels.font.bold = Pt(9.5), True
            labels.font.color.rgb = rgb(t.primary)
            labels.position = XL_LABEL_POSITION.ABOVE if style == "line" else XL_LABEL_POSITION.OUTSIDE_END
        value_axis, category_axis = ch.value_axis, ch.category_axis
        value_axis.major_gridlines.format.line.color.rgb = rgb(t.line)
        value_axis.major_gridlines.format.line.dash_style = MSO_LINE.DASH
        value_axis.format.line.fill.background()
        value_axis.tick_labels.font.size = Pt(9.5)
        low, high = min(min(v) for _, v in series), max(max(v) for _, v in series)
        if style == "line" and low > 0 and low >= 0.5 * high and high > low:
            # round steps, as in Word and PDF (assets.py): the axis began at 746 (win-test, Beta 307)
            _, step = ticks((high - low) * 1.4)
            value_axis.minimum_scale = max(0.0, math.floor(low / step - 0.5) * step)
            value_axis.maximum_scale = step * math.ceil(high / step + 0.2)
            value_axis.major_unit = step
        else:
            value_axis.minimum_scale = 0
        category_axis.format.line.color.rgb = rgb(t.line)
        category_axis.tick_labels.font.size = Pt(10)
        category_axis.has_major_gridlines = False

    def table(s, b, x, y, w, h):
        rows = b["rows"]
        box(s, x, y, w, h, t.white, t.line, radius=0.2)
        pad = 0.2
        ix, iw = x + pad, w - 2 * pad
        head = 0.44
        row = min(0.62, (h - 2 * pad - head - 0.06) / len(rows))
        size = 12 if row >= 0.5 else 10.5 if row >= 0.4 else 9
        if row < 0.3 and len(rows) > 7:
            problems.warn(b["line"], f"The table has {len(rows)} rows, too many for one slide: split it over two slides.")
        pills = [any("pill" in r[k] for r in rows) for k in range(len(b["cols"]))]
        weights = []
        for k, c in enumerate(b["cols"]):
            longest = max([len(b["head"][k])] + [len(r[k]["text"]) for r in rows])
            weights.append(18 if c == "bar" else max(len(b["head"][k]) * 0.95, min(10, longest + 2)) if c == "num"
                           else max(12, longest + 4) if pills[k] else max(8, min(34, longest + 3)))
        widths = [iw * v / sum(weights) for v in weights]
        box(s, ix, y + pad, iw, head, t.primary, radius=0.08)
        cx = ix
        for k, title in enumerate(b["head"]):
            align = "r" if b["cols"][k] == "num" else "c" if pills[k] else "l"
            text(s, cx + 0.16, y + pad, widths[k] - 0.32, head, title.upper(), size=9 if len(b["cols"]) < 6 else 8, color=t.white, bold=True, anchor="m", align=align, track=100)
            cx += widths[k]
        for n, r in enumerate(rows):
            ry = y + pad + head + 0.06 + n * row
            if n % 2 == 1:
                box(s, ix, ry, iw, row - 0.03, t.paper, radius=0.08)
            cx = ix
            for k, cell in enumerate(r):
                cw = widths[k] - 0.32
                if "pill" in cell:
                    fill, _, fg, _ = t.tone(cell["pill"])
                    pw = min(cw, 0.4 + len(cell["text"]) * 0.085)
                    ph = min(0.3, row - 0.1)
                    box(s, cx + 0.16 + (cw - pw) / 2, ry + (row - ph) / 2, pw, ph, fill, radius=ph / 2)
                    text(s, cx + 0.16 + (cw - pw) / 2, ry + (row - ph) / 2, pw, ph, cell["text"], size=min(9.5, size - 1.5), color=fg, bold=True, align="c", anchor="m")
                elif "bar" in cell:
                    bw = max(0.4, cw - 0.75)
                    box(s, cx + 0.16, ry + row / 2 - 0.05, bw, 0.1, t.line, radius=0.05)
                    box(s, cx + 0.16, ry + row / 2 - 0.05, max(0.1, bw * cell["bar"] / 100), 0.1, doc.bar_color(cell["bar"]), radius=0.05)
                    text(s, cx + 0.16 + bw + 0.08, ry, 0.67, row, cell["text"], size=size - 1, bold=True, anchor="m", align="r")
                else:
                    align = "r" if b["cols"][k] == "num" else "l"
                    text(s, cx + 0.16, ry, cw, row, [runs(cell["runs"], **({"bold": True, "color": t.primary} if k == 0 else {}))], size=size, anchor="m", align=align)
                cx += widths[k]

    # ---------- slides ----------
    count = 0
    if meta.get("title"):
        s = prs.slides.add_slide(blank)
        background(s, t.primary)
        s.shapes.add_picture(pics.png(pics.cover(1333, 750), 2666), 0, 0, Inches(W), Inches(H))
        wordmark(s, MX, 0.6, dark=True)
        title = meta["title"]
        longest = max(len(w) for w in title.split())
        size = max(24, min(50 if len(title) <= 40 else 40 if len(title) <= 70 else 32, int(547 / (0.56 * longest))))
        th = text_height(len(title), 7.6, size, 1.2, 0.56)
        top = max(1.5, 3.7 - th / 2)
        if meta.get("kicker"):
            text(s, MX, top - 0.42, 7.6, 0.3, meta["kicker"].upper(), size=12, color=t.highlight, bold=True, track=300)
        text(s, MX, top, 7.6, th, title, size=size, color=t.white, bold=True, line=0.95)
        box(s, MX, top + th + 0.18, 0.8, 0.07, t.accent, radius=0.035)
        if meta.get("subtitle"):
            text(s, MX, top + th + 0.45, 6.8, 1.0, meta["subtitle"], size=16, color=t.soft, line=1.15, fit=True)
        facts = [(doc.words[k], meta[f]) for k, f in (("date", "date"), ("author", "author")) if meta.get(f)]
        for n, (label, value) in enumerate(facts):
            text(s, MX + n * 3.0, 6.35, 2.9, 0.2, label.upper(), size=8.5, color=t.soft_2, bold=True, track=150)
            text(s, MX + n * 3.0, 6.58, 2.9, 0.3, value, size=12, color=t.white)
        count = 1

    # Seen with a small model: one '#' for the whole deck and '##' for every slide. Then '##' are the slides.
    all_blocks = doc.blocks
    if sum(b["kind"] == "h1" for b in all_blocks) <= 1 and sum(b["kind"] == "h2" for b in all_blocks) >= 2:
        all_blocks = [dict(b, kind="h1") if b["kind"] == "h2" else b for b in all_blocks]
        groups = chapters(all_blocks)
        if count and groups and groups[0][0] is not None and not groups[0][2]:
            groups = groups[1:]      # the deck's own heading again, right after the title slide
    else:
        groups = chapters(all_blocks)
    for title, line_no, blocks in groups:
        if title is None:
            problems.warn(blocks[0]["line"], "Content before the first '# heading' has no slide title. Start every slide with a '# title' line.")
            title = ""
        count += 1
        s = prs.slides.add_slide(blank)
        lead = None
        if blocks and blocks[0]["kind"] == "lead":
            lead, blocks = blocks[0], blocks[1:]
        if not blocks or all(b["kind"] == "pagebreak" for b in blocks):
            # A heading alone (a section title, a closing "thank you"): a slide in the look of the title slide.
            background(s, t.primary)
            s.shapes.add_picture(pics.png(pics.cover(1333, 750), 2666), 0, 0, Inches(W), Inches(H))
            wordmark(s, MX, 0.6, dark=True)
            size = 44 if len(title) <= 40 else 34
            th = text_height(len(title), 7.6, size, 1.2, 0.56)
            text(s, MX, 3.6 - th / 2, 7.6, th, title, size=size, color=t.white, bold=True, line=0.95)
            box(s, MX, 3.6 + th / 2 + 0.18, 0.8, 0.07, t.accent, radius=0.035)
            if lead:
                text(s, MX, 3.6 + th / 2 + 0.45, 6.8, 1.0, [runs(lead["runs"])], size=16, color=t.soft, line=1.15)
            continue
        background(s, t.white)
        if meta.get("title") and len(meta["title"]) <= 60:
            text(s, MX, 0.52, 10, 0.3, meta["title"].upper(), size=10, color=t.accent, bold=True, track=250)
        size = 30 if len(title) <= 52 else 24 if len(title) <= 70 else 20
        if len(title) > 90:
            problems.warn(line_no, "The slide title is long; keep it under 70 characters.")
        text(s, MX, 0.84, W - 2 * MX, 0.72, title, size=size, color=t.primary, bold=True, anchor="m", fit=True)
        box(s, MX, 1.6, 0.6, 0.06, t.highlight, radius=0.03)
        top = 1.95
        if lead:
            text(s, MX, 1.8, W - 2 * MX, 0.5, [runs(lead["runs"])], size=16, color=t.muted, anchor="m", fit=True)
            top = 2.45
        rule(s, MX, 6.88, W - 2 * MX, t.line)
        wordmark(s, MX, 6.99)
        text(s, 6, 6.99, W - MX - 6 - 0.6, 0.36, doc.footer if doc.footer != doc.org else "", size=9, color=t.muted, align="r", anchor="m")
        box(s, W - MX - 0.46, 7.03, 0.46, 0.28, t.primary, radius=0.14)
        text(s, W - MX - 0.46, 7.03, 0.46, 0.28, str(count), size=9, color=t.white, bold=True, align="c", anchor="m")

        items = units(blocks)
        # Narrow blocks that follow each other share a row.
        rows = []
        def wide(u):
            return u["kind"] in WIDE and not (u["kind"] == "table" and len(u["block"]["cols"]) <= 4 and len(items) > 1)

        for u in items:
            if not wide(u) and rows and rows[-1]["kind"] == "pair" and len(rows[-1]["cols"]) < 2:
                rows[-1]["cols"].append([u])
            elif not wide(u):
                rows.append({"kind": "pair", "cols": [[u]]})
            else:
                rows.append(u)
        rows = [r["cols"][0][0] if r["kind"] == "pair" and len(r["cols"]) == 1 else ({"kind": "columns", "cols": r["cols"]} if r["kind"] == "pair" else r) for r in rows]
        width = W - 2 * MX
        need = sum(natural(u, width) for u in rows) + GAP * (len(rows) - 1)
        if need > (BOTTOM - top) * 1.18:
            problems.warn(line_no, f"Slide '{title}' holds too much ({len(blocks)} blocks): it was squeezed. Every slide needs its own line that starts with one '#': split this one into several.")
        stack(s, rows, MX, top, width, BOTTOM - top)

    if count == 0:
        problems.error(0, "No slides: a presentation needs '# heading' lines, one per slide.")
        return
    prs.save(str(out_file))
