"""PDF through Typst: the blocks become calls of the functions in base.typ."""
import os
import shutil
from pathlib import Path

from .assets import FONT_DIR
from .parse import chapters

BASE = Path(__file__).with_name("base.typ")


def s(text):
    return '"' + str(text).replace("\\", "\\\\").replace('"', '\\"').replace("\n", " ") + '"'


def rich(runs):
    out = []
    for text, style in runs:
        if not text:
            continue
        out.append(f"#strong[#{s(text)}]" if style == "b" else f"#emph[#{s(text)}]" if style == "i" else f"#{s(text)}")
    return "[" + "".join(out) + "]"


def render(doc, out_file):
    t, pics, meta, words = doc.theme, doc.pictures, doc.meta, doc.words
    work = pics.folder

    def rel(file):
        return s(os.path.relpath(file, work).replace(os.sep, "/")) if file else "none"

    def local(path, line):
        """A picture of the user, copied beside the Typst file."""
        source = doc.find_image(path, line)
        if not source:
            return None
        target = work / ("user-" + str(abs(hash(source)) % 10 ** 8) + Path(source).suffix.lower())
        if not target.exists():
            shutil.copyfile(source, target)
        return target

    title = meta.get("title", "")
    longest = max([len(w) for w in title.split()] + [1])
    title_size = max(22, min(44 if len(title) <= 44 else 34, int(459 / (0.62 * longest))))
    title_width = "13.5cm" if longest * 0.62 * title_size <= 380 else "16.2cm"
    facts = [(words[key], meta[field]) for key, field in (("date", "date"), ("author", "author"), ("version", "version")) if meta.get(field)]
    logo = None
    if t.logo:
        logo = work / ("logo" + Path(t.logo).suffix.lower())
        shutil.copyfile(t.logo, logo)
    head = [
        "#let c = (" + ", ".join(f'{k}: rgb("{v}")' for k, v in (
            ("primary", t.primary), ("primary2", t.primary_2), ("accent", t.accent), ("accentl", t.accent_l), ("accentd", t.accent_d),
            ("highlight", t.highlight), ("ink", t.ink), ("muted", t.muted), ("line", t.line), ("paper", t.paper), ("soft", t.soft),
            ("soft2", t.soft_2))) + ")",
        "#let meta = (" + ", ".join((
            f"title: {s(meta.get('title', ''))}", f"subtitle: {s(meta.get('subtitle', ''))}", f"kicker: {s(meta.get('kicker', ''))}",
            f"author: {s(meta.get('author', ''))}", f"font: {s(t.font_pdf)}", f"lang: {s(doc.lang)}", f"org: {s(doc.org)}",
            f"orgicon: {rel(pics.badge(t.org_icon, '#FFFFFF', t.accent)) if t.org_icon else 'none'}", f"logo: {rel(logo)}",
            f"cover: {rel(pics.cover())}", f"titlesize: {title_size}pt", f"titlewidth: {title_width}", f"footer: {s(doc.footer)}",
            "facts: (" + "".join(f"({s(a)}, {s(b)})," for a, b in facts) + ")")) + ")",
        f"#let words = (chapter: {s(words['chapter'])})",
        BASE.read_text(encoding="utf-8"),
    ]

    def block(b, narrow=False):
        kind = b["kind"]
        if kind == "h2":
            return f"#h2({s(b['text'])})"
        if kind == "text":
            return f"#para({rich(b['runs'])})"
        if kind == "lead":
            return f"#lead({rich(b['runs'])})"
        if kind == "list":
            return f"#bullets(({''.join(rich(i) + ',' for i in b['items'])}), ordered: {'true' if b['ordered'] else 'false'})"
        if kind == "pagebreak":
            return "#pagebreak(weak: true)"
        if kind == "kpi":
            items = "".join(
                f"(icon: {rel(pics.badge(k['icon'], *doc.kpi_colors(n))) if k['icon'] else 'none'}, value: {s(k['value'])}, unit: {s(k['unit'])}, "
                f"label: {s(k['label'])}, delta: {s(k['delta'])})," for n, k in enumerate(b["items"]))
            return f"#kpis(({items}))"
        if kind == "cards":
            items = "".join(
                f"(icon: {rel(pics.badge(k['icon'], '#FFFFFF', t.primary)) if k['icon'] else 'none'}, title: {s(k['title'])}, "
                f"body: {rich(k['text'])}, value: {s(k['value'])})," for k in b["items"])
            return f"#cards(({items}))"
        if kind == "timeline":
            items = "".join(f"(when: {s(k['when'])}, title: {s(k['title'])}, body: {s(k['text'])}, done: {'true' if k['done'] else 'false'}),"
                            for k in b["items"])
            return f"#timeline(({items}))"
        if kind == "steps":
            return "#steps((" + "".join(f"(body: {rich(k['text'])}, when: {s(k['when'])})," for k in b["items"]) + "))"
        if kind == "callout":
            fill, strong, _, icon = t.tone(b["tone"])
            return f"#callout({rel(pics.badge(icon, strong, '#FFFFFF', True))}, rgb(\"{fill}\"), {s(b['title'])}, {rich(b['runs'])})"
        if kind == "quote":
            return f"#quote-block({s(b['text'])}, {s(b['source'])})"
        if kind == "banner":
            return (f"#banner({rel(pics.badge(b['icon'], t.primary, t.highlight, True))}, {s(b['title'])}, {s(b['text'])}, {s(b['kicker'])})")
        if kind == "chart":
            wide = 360 if narrow else 640
            height = 250 if narrow else (230 if b["style"] == "donut" else 290)
            width = "100%" if b["style"] != "donut" or narrow else "86%"
            return f"#chart({rel(pics.chart(b, wide if b["style"] != "donut" or narrow else 540, height))}, {s(b['title'])}, width: {width})"
        if kind == "image":
            file = local(b["path"], b["line"])
            return f"#picture({rel(file)}, {s(b['caption'])})" if file else ""
        if kind == "table":
            aligns, widths = [], []
            for k, c in enumerate(b["cols"]):
                aligns.append("right" if c == "num" else "left")
                longest = max([len(b["head"][k])] + [len(r[k]["text"]) for r in b["rows"]])
                widths.append("auto" if c in ("num", "bar") or longest < 14 else f"{min(3.0, max(1.0, longest / 14)):.1f}fr")
            if "fr" not in "".join(widths):
                widths = ["1fr" if c == "text" else w for c, w in zip(b["cols"], widths)]
                if "fr" not in "".join(widths):
                    widths[0] = "1fr"
            cells = []
            for row in b["rows"]:
                for k, cell in enumerate(row):
                    if "pill" in cell:
                        _, _, fg, _ = t.tone(cell["pill"])
                        cells.append(f"pill({s(cell['text'])}, rgb(\"{fg}\"), rgb(\"{t.tone(cell['pill'])[0]}\"))")
                    elif "bar" in cell:
                        cells.append(f"[#bar({cell['bar']:.1f}, rgb(\"{doc.bar_color(cell['bar'])}\")) #h(5pt) #text(9pt, weight: \"bold\", {s(cell['text'])})]")
                    elif k == 0:
                        cells.append(f"strong({rich(cell['runs'])})")
                    else:
                        cells.append(rich(cell["runs"]))
            return (f"#tbl(({''.join(s(h) + ',' for h in b['head'])}), ({''.join(a + ',' for a in aligns)}), ({''.join(w + ',' for w in widths)}), "
                    f"({''.join(c + ',' for c in cells)}))")
        if kind == "columns":
            weights = [1.5 if any(x["kind"] in ("chart", "table", "image") for x in col) and len(b["cols"]) == 2 else 1.0 for col in b["cols"]]
            if len(set(weights)) == 1:
                weights = [1.0] * len(weights)
            parts = ", ".join("[" + "\n".join(block(x, narrow=True) for x in col) + "]" for col in b["cols"])
            return f"#block(below: 14pt, cols(({''.join(f'{w}fr,' for w in weights)}), {parts}))"
        return ""

    body = []
    if meta.get("title"):
        body.append("#cover()")
    body.append("#show: inner")
    groups = chapters(doc.blocks)
    numbered = sum(1 for g in groups if g[0]) > 1
    number = 0
    for title, _, blocks in groups:
        if title is not None:
            number += 1
            if number > 1:
                body.append(f"#chapter-gap({number})")
            body.append(f"#chapter({s(f'{number:02d}' if numbered else '')}, {s(title)})")
        body += [block(b) for b in blocks]

    source = work / "document.typ"
    source.write_text("\n".join(head) + "\n" + "\n".join(x for x in body if x) + "\n", encoding="utf-8")
    import typst
    typst.compile(str(source), output=str(out_file), root=str(work), font_paths=[str(FONT_DIR)])
