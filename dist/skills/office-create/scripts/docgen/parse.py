"""Reads the document Markdown into blocks. Problems are collected with their line number."""
import re

FENCED = ("kpi", "cards", "timeline", "steps", "callout", "quote", "banner", "chart")
CHARTS = ("bar", "hbar", "line", "donut")
CALLOUTS = {"info": "info", "tip": "tip", "tipp": "tip", "idea": "tip", "warn": "warn", "warning": "warn", "warnung": "warn",
            "ok": "ok", "good": "ok", "gut": "ok", "success": "ok", "bad": "warn", "note": "info", "hinweis": "info"}
PILLS = {"ok": "ok", "good": "ok", "gut": "ok", "warn": "warn", "warning": "warn", "bad": "bad", "schlecht": "bad",
         "error": "bad", "info": "info", "neutral": "info"}
DONE = ("done", "erledigt", "fertig", "x", "✓", "✔", "ja", "yes")


class Problems:
    def __init__(self):
        self.errors, self.warnings = [], []

    def error(self, line, text):
        self.errors.append((line, text))

    def warn(self, line, text):
        self.warnings.append((line, text))


def inline(text):
    """'a **b** *c*' -> [("a ", ""), ("b", "b"), (" ", ""), ("c", "i")]"""
    text = re.sub(r"`([^`]*)`", r"\1", text)
    text = re.sub(r"\[([^\]]+)\]\((?:[^)]*)\)", r"\1", text)
    out = []
    for part in re.split(r"(\*\*[^*]+\*\*|__[^_]+__|\*[^*\s][^*]*\*|(?<!\w)_[^_]+_(?!\w))", text):
        if not part:
            continue
        if part[:2] in ("**", "__") and len(part) > 4:
            out.append((part[2:-2], "b"))
        elif part[0] in "*_" and part[-1] in "*_" and len(part) > 2:
            out.append((part[1:-1], "i"))
        else:
            out.append((part, ""))
    return out or [("", "")]


def plain(text):
    return "".join(t for t, _ in inline(text))


def number(text):
    """German and English notation: '14,1 Tsd.' 14.1, '1.840' 1840, '92 %' 92, '€ 480.000' 480000, '1.2' 1.2."""
    found = re.search(r"-?\d[\d.,]*", text.replace(" ", " ").replace("−", "-"))
    if not found:
        return None
    raw = found.group(0).rstrip(".,")
    if "," in raw and "." in raw:
        raw = raw.replace(".", "").replace(",", ".") if raw.rfind(",") > raw.rfind(".") else raw.replace(",", "")
    elif "," in raw:
        raw = raw.replace(",", ".") if raw.count(",") == 1 and not re.fullmatch(r"-?\d{1,3},\d{3}", raw) else raw.replace(",", "")
    elif raw.count(".") > 1 or re.fullmatch(r"-?[1-9]\d{0,2}\.\d{3}", raw):
        raw = raw.replace(".", "")
    try:
        return float(raw)
    except ValueError:
        return None


def cells(line):
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|") and not line.endswith("\\|"):
        line = line[:-1]
    return [c.strip().replace("\\|", "|") for c in re.split(r"(?<!\\)\|", line)]


def split_value(value):
    """'14,1 Tsd.' -> ('14,1', 'Tsd.'); '€ 480.000' stays whole."""
    found = re.fullmatch(r"([+\-−]?\d[\d.,]*?)\s*([^\d\s.,].{0,12})", value.strip())
    if found and not re.match(r"(→|->|–|-|/|bis\b)", found.group(2).strip()):
        return found.group(1), found.group(2).strip()
    return value.strip(), ""


def parse(text, icons, problems):
    lines = text.replace("\r\n", "\n").replace("\t", "    ").split("\n")
    meta, start = {}, 0
    if lines and lines[0].strip() == "---":
        for i in range(1, len(lines)):
            if lines[i].strip() == "---":
                start = i + 1
                break
            found = re.match(r"\s*([A-Za-zäöüÄÖÜ_-]+)\s*:\s*(.*)$", lines[i])
            if found:
                meta[found.group(1).lower()] = found.group(2).strip().strip("\"'")
        else:
            problems.error(1, "The head block that starts with '---' on line 1 has no closing '---' line.")
            start = 1

    root, target = [], None       # target: list that takes the next block
    columns = None                # open columns block
    target = root
    i = start
    n = len(lines)

    def is_icon(cell):
        return bool(re.fullmatch(r"(icon\s*[:=]\s*)?[a-z][a-z0-9-]*", cell)) and icons.known(re.sub(r"^icon\s*[:=]\s*", "", cell))

    def take_icon(row):
        """Removes the cell that names an icon (never the first) and returns the name."""
        for k in range(len(row) - 1, 0, -1):
            cell = row[k]
            if cell.startswith("icon") and re.match(r"icon\s*[:=]", cell):
                name = re.sub(r"^icon\s*[:=]\s*", "", cell)
                del row[k]
                return icons.resolve(name, problems, i)
            if is_icon(cell):
                del row[k]
                # A second icon name in the row (seen with small models) is no text to show.
                for other in range(len(row) - 1, 1, -1):
                    if is_icon(row[other]):
                        del row[other]
                return icons.resolve(cell, problems, i)
        return ""

    while i < n:
        raw = lines[i]
        line = raw.strip()
        no = i + 1
        if not line:
            i += 1
            continue

        fence = re.match(r"^:{3,}\s*([A-Za-zäöü]+)?\s*(.*)$", line)
        if fence:
            kind = (fence.group(1) or "").lower()
            args = fence.group(2).strip()
            if kind in ("columns", "spalten"):
                if columns is not None:
                    problems.error(no, "'::: columns' inside columns is not possible. Close the first with '::: end'.")
                columns = {"kind": "columns", "line": no, "cols": [[]]}
                root.append(columns)
                target = columns["cols"][0]
                i += 1
                continue
            if kind in ("next", "weiter"):
                if columns is None:
                    problems.error(no, "'::: next' without '::: columns' before it.")
                else:
                    columns["cols"].append([])
                    target = columns["cols"][-1]
                i += 1
                continue
            if kind in ("end", "ende"):
                columns, target = None, root
                i += 1
                continue
            if not kind:
                # Models close the columns with ':::' as every other block (measured 23.12.2026: it cost each
                # of them a round): it ends them, unless '::: next' or '::: end' follows; else it does nothing.
                after = next((l.strip().lower() for l in lines[i + 1:] if l.strip()), "")
                if columns is not None and not re.match(r"^:{3,}\s*(next|weiter|end|ende)\b", after):
                    columns, target = None, root
                i += 1
                continue
            if kind not in FENCED:
                problems.error(no, f"Unknown block '::: {kind}'. Blocks: {', '.join(FENCED)}, columns.")
            body = []
            i += 1
            closed = False
            while i < n:
                inner = lines[i].strip()
                if re.fullmatch(r":{3,}", inner):
                    closed = True
                    i += 1
                    break
                if re.match(r"^:{3,}\s*\w", inner) or re.match(r"^#{1,3}\s", inner):
                    break
                if inner:
                    body.append((i + 1, inner))
                i += 1
            if not body and args and kind in ("banner", "quote", "callout", "kpi", "cards", "steps", "timeline"):
                # the whole block written on its opening line
                body = [(no, args if kind != "callout" else re.sub(r"^(\w+)\s+", "", args))]
            if kind in FENCED:
                block = fenced(kind, args, body, no, take_icon, icons, problems)
                if block:
                    target.append(block)
            continue

        head = re.match(r"^(#{1,4})\s+(.*?)\s*#*$", line)
        if head:
            if columns is not None:
                columns, target = None, root
            level = len(head.group(1))
            root.append({"kind": "h1" if level == 1 else "h2", "line": no, "text": plain(head.group(2))})
            i += 1
            continue

        if re.fullmatch(r"(-{3,}|\*{3,}|_{3,})", line):
            if columns is None:
                root.append({"kind": "pagebreak", "line": no})
            i += 1
            continue

        if line.startswith("|") or (line.count("|") >= 1 and i + 1 < n and re.fullmatch(r"\|?[\s:|-]*-[\s:|-]*\|?", lines[i + 1].strip() or "x")):
            rows = []
            while i < n and lines[i].strip() and "|" in lines[i]:
                current = lines[i].strip()
                if not re.fullmatch(r"\|?[\s:|-]*-[\s:|-]*\|?", current):
                    rows.append(cells(current))
                i += 1
            if len(rows) < 2:
                problems.error(no, "A table needs a header row and at least one more row.")
                continue
            width = len(rows[0])
            rows = [(r + [""] * width)[:width] for r in rows]
            target.append(table(rows, no))
            continue

        image = re.fullmatch(r"!\[([^\]]*)\]\(([^)\s]+)(?:\s+\"[^\"]*\")?\)", line)
        if image:
            target.append({"kind": "image", "line": no, "caption": image.group(1).strip(), "path": image.group(2)})
            i += 1
            continue

        bullet = re.match(r"^([-*+]|\d+[.)])\s+(.*)$", line)
        if bullet:
            ordered = bullet.group(1)[0].isdigit()
            items = []
            while i < n:
                found = re.match(r"^\s*([-*+]|\d+[.)])\s+(.*)$", lines[i])
                if found:
                    items.append(found.group(2).strip())
                elif lines[i].strip() and lines[i].startswith(" ") and items:
                    items[-1] += " " + lines[i].strip()
                else:
                    break
                i += 1
            target.append({"kind": "list", "line": no, "ordered": ordered, "items": [inline(t) for t in items]})
            continue

        lead = line.startswith(">")
        parts = []
        while i < n:
            current = lines[i].strip()
            if not current or re.match(r"^(:{3,}|#{1,4}\s|\||!\[|([-*+]|\d+[.)])\s)", current) or current.startswith(">") != lead:
                break
            parts.append(current.lstrip("> ").strip() if lead else current)
            i += 1
        if parts:
            target.append({"kind": "lead" if lead else "text", "line": no, "runs": inline(" ".join(parts))})
        else:
            i += 1

    if columns is not None:
        columns = None
    for block in root:
        if block["kind"] == "columns":
            block["cols"] = [c for c in block["cols"] if c]
            if len(block["cols"]) > 3:
                problems.error(block["line"], "At most three columns.")
    root = [b for b in root if b["kind"] != "columns" or b["cols"]]
    # A page break before a chapter, at the start, at the end or after another one does nothing useful.
    kept = []
    for k, b in enumerate(root):
        if b["kind"] == "pagebreak" and (not kept or kept[-1]["kind"] in ("pagebreak", "h1") or k + 1 >= len(root) or root[k + 1]["kind"] in ("h1", "pagebreak")):
            continue
        kept.append(b)
    return meta, kept


def table(rows, no):
    head, body = rows[0], rows[1:]
    kinds = []
    for c in range(len(head)):
        column = [r[c] for r in body]
        if all(re.fullmatch(r"\d{1,3}([.,]\d)?\s?%", v) for v in column) and len(column) > 1:
            kinds.append("bar")
        elif all(number(v) is not None and len(re.sub(r"[\d.,\s%€$+\-−]", "", v)) <= 4 and not re.search(r"\d\s*[–—-]\s*\d", v)
                 for v in column if v) and any(column):
            kinds.append("num")
        else:
            kinds.append("text")
    out = []
    for r in body:
        line = []
        for c, value in enumerate(r):
            pill = re.match(r"^\[(\w+)\]\s*(.+)$", value)
            if pill and pill.group(1).lower() in PILLS:
                line.append({"pill": PILLS[pill.group(1).lower()], "text": plain(pill.group(2))})
            elif kinds[c] == "bar":
                line.append({"bar": max(0.0, min(100.0, number(value) or 0.0)), "text": plain(value)})
            else:
                line.append({"runs": inline(value), "text": plain(value)})
        out.append(line)
    return {"kind": "table", "line": no, "head": [plain(h) for h in head], "rows": out, "cols": kinds}


def fenced(kind, args, body, no, take_icon, icons, problems):
    rows = [(ln, cells(text)) for ln, text in body]
    if not body and kind != "chart":
        problems.error(no, f"'::: {kind}' is empty.")
        return None
    if kind == "kpi":
        items = []
        for ln, row in rows:
            icon = take_icon(row)
            if len(row) < 2:
                problems.error(ln, "A kpi row is: value | label | change | icon  (change and icon may be left out).")
                continue
            main, unit = split_value(plain(row[0]))
            items.append({"value": main, "unit": unit, "label": plain(row[1]), "delta": plain(row[2]) if len(row) > 2 else "", "icon": icon})
        if len(items) > 4:
            problems.warn(no, "More than four kpi rows; only the first four are shown in one row.")
        return {"kind": "kpi", "line": no, "items": items[:4]} if items else None
    if kind == "cards":
        items = []
        for ln, row in rows:
            icon = take_icon(row)
            if len(row) < 2:
                problems.error(ln, "A cards row is: title | text | value | icon  (value and icon may be left out).")
                continue
            items.append({"title": plain(row[0]), "text": inline(row[1]), "value": plain(row[2]) if len(row) > 2 else "", "icon": icon})
        if len(items) > 4:
            problems.warn(no, "More than four cards; only the first four are shown.")
        return {"kind": "cards", "line": no, "items": items[:4]} if items else None
    if kind == "timeline":
        items = []
        for ln, row in rows:
            done = False
            for k in range(len(row) - 1, 0, -1):
                if row[k].lower() in DONE:
                    done = True
                    del row[k]
                    break
            if len(row) < 2:
                problems.error(ln, "A timeline row is: when | title | text | done  (text and 'done' may be left out).")
                continue
            items.append({"when": plain(row[0]), "title": plain(row[1]), "text": plain(row[2]) if len(row) > 2 else "", "done": done})
        if len(items) > 5:
            problems.warn(no, "More than five timeline rows; only the first five are shown.")
        return {"kind": "timeline", "line": no, "items": items[:5]} if items else None
    if kind == "steps":
        items = []
        for ln, row in rows:
            first = re.sub(r"^(\d+[.)]|[-*])\s+", "", row[0])
            items.append({"text": inline(first), "when": plain(row[1]) if len(row) > 1 else ""})
        return {"kind": "steps", "line": no, "items": items}
    if kind == "callout":
        words = args.split(None, 1)
        tone = "info"
        title = args
        if words and words[0].lower() in CALLOUTS:
            tone = CALLOUTS[words[0].lower()]
            title = words[1] if len(words) > 1 else ""
        return {"kind": "callout", "line": no, "tone": tone, "title": plain(title), "runs": inline(" ".join(t for _, t in body))}
    if kind == "quote":
        source, text = "", []
        for _, t in body:
            if re.match(r"^(--|—|–)\s*", t):
                source = re.sub(r"^(--|—|–)\s*", "", t)
            else:
                text.append(t.lstrip("> ").strip())
        return {"kind": "quote", "line": no, "text": plain(" ".join(text)).strip("\"„“”"), "source": plain(source)}
    if kind == "banner":
        row = rows[0][1] if len(rows) == 1 else [t for _, t in body]
        icon = take_icon(row) if len(rows) == 1 else ""
        return {"kind": "banner", "line": no, "title": plain(row[0]), "text": plain(row[1]) if len(row) > 1 else "",
                "kicker": plain(row[2]) if len(row) > 2 else "", "icon": icon or "target"}
    if kind == "chart":
        words = args.split(None, 1)
        style = words[0].lower() if words else ""
        style = {"balken": "bar", "column": "bar", "columns": "bar", "pie": "donut", "kreis": "donut", "linie": "line", "barh": "hbar"}.get(style, style)
        if style not in CHARTS:
            problems.error(no, f"A chart starts with '::: chart <kind> <title>'; kinds: {', '.join(CHARTS)}.")
            return None
        title = words[1] if len(words) > 1 else ""
        series_names, labels, data, units = [], [], [], []
        for k, (ln, row) in enumerate(rows):
            if re.fullmatch(r"[\s:|-]+", "|".join(row)):
                continue
            values = [number(c) for c in row[1:]]
            # the row of names, also when one holds a figure (»davon Rating 4/5«, Bericht 24.12.2026)
            # and years: »Monat | 2025 | 2026« are names unless the next row holds years as well
            years = len(row) > 2 and all(re.fullmatch(r"(19|20)\d\d", plain(c).strip()) for c in row[1:]) and k + 1 < len(rows) \
                and not all(re.fullmatch(r"(19|20)\d\d", plain(c).strip()) for c in rows[k + 1][1][1:])
            if not labels and not series_names and row[1:] and (years or all(v is None for v in values) or (len(row) > 2 and values[0] is None)):
                series_names = [plain(c) for c in row[1:]]
                continue
            if len(row) < 2 or values[0] is None:
                problems.error(ln, "A chart row is: label | number  (a second number gives a second series).")
                continue
            labels.append(plain(row[0]))
            units.append(re.sub(r"^[\s\d.,+\-−]*", "", plain(row[1])).strip())
            data.append([v if v is not None else 0.0 for v in values])
        if len(labels) < 2:
            problems.error(no, "A chart needs at least two rows 'label | number'.")
            return None
        count = max(len(d) for d in data)
        if style == "donut":
            count = 1
        series = [(series_names[s] if s < len(series_names) else "", [d[s] if s < len(d) else 0.0 for d in data]) for s in range(min(count, 3))]
        if style in ("donut", "hbar") and len(labels) > 8:
            problems.warn(no, f"A {style} chart with more than eight rows is hard to read.")
        unit = units[0] if units and len(set(units)) == 1 and 0 < len(units[0]) <= 8 else ""
        return {"kind": "chart", "line": no, "style": style, "title": plain(title), "labels": labels, "series": series, "unit": unit}
    return None


def chapters(blocks):
    """Groups blocks under their '#' heading: [(title or None, line, [blocks])]."""
    out = [[None, 0, []]]
    for b in blocks:
        if b["kind"] == "h1":
            out.append([b["text"], b["line"], []])
        else:
            out[-1][2].append(b)
    return [c for c in out if c[0] is not None or c[2]]
