"""Draw a flow, state diagram or org chart from a short JSON file: the layout is computed here.

Usage: diagramm.py <file.json> [--out <folder or file.svg>] [--pdf]     writes <file>.svg and <file>.png
       diagramm.py --beispiel [ablauf|organigramm]            prints an example to copy

Prints "ok: <path>" per written file; a "note:" is no error. On an error one line "error: ..." and
exit code 1. Only the standard library here; render.py beside it makes the PNG.
"""

import argparse
import html
import json
import re
import subprocess
import sys
from pathlib import Path

for _s in (sys.stdout, sys.stderr):
    _s.reconfigure(encoding="utf-8", errors="backslashreplace")

NAVY, TEAL, TEAL_DARK, TEXT, META = "#123a54", "#0f8b8d", "#0d7a72", "#35617a", "#5c8398"
FONT = "'Segoe UI','Helvetica Neue',Arial,sans-serif"
# fill, border, title colour, text colour, radius ("" = 12, "pill" = half the height), border width
STYLE = {
    "normal": ("#e4eef9", "#bcd3e8", NAVY, TEXT, "", 1.2),
    "start": ("#ffffff", TEAL, TEAL_DARK, TEXT, "pill", 2),
    "ende": (NAVY, NAVY, "#ffffff", "#d5e4ee", "pill", 1),
    "aktiv": (TEAL, TEAL_DARK, "#ffffff", "#e3f5f3", "", 1.5),
    "frage": ("#ffffff", NAVY, NAVY, TEXT, "", 2),
}
LEGEND = {"start": "Start", "normal": "Schritt", "aktiv": "Hervorgehoben", "frage": "Entscheidung", "ende": "Ende"}
KINDS = {"start": "start", "anfang": "start", "ende": "ende", "end": "ende", "ziel": "ende", "aktiv": "aktiv", "aktuell": "aktiv",
         "hervorgehoben": "aktiv", "frage": "frage", "entscheidung": "frage", "normal": "normal", "schritt": "normal", "zustand": "normal", "": "normal"}

EXAMPLES = {
    "ablauf": {
        "art": "ablauf", "titel": "Kreditantrag", "untertitel": "Zustände und Übergänge",
        "knoten": [
            {"id": "neu", "text": "Neu eingelangt", "art": "start"},
            {"id": "pruefung", "text": "Unterlagen prüfen", "unter": "Sachbearbeitung"},
            {"id": "nachforderung", "text": "Unterlagen nachfordern"},
            {"id": "freigabe", "text": "Zweite Freigabe", "unter": "seit 18.12.", "art": "aktiv"},
            {"id": "genehmigt", "text": "Genehmigt", "art": "ende"},
            {"id": "abgelehnt", "text": "Abgelehnt", "art": "ende"}],
        "pfeile": [["neu", "pruefung"], ["pruefung", "nachforderung", "fehlt etwas"], ["nachforderung", "pruefung"],
                   ["pruefung", "freigabe", "vollständig"], ["freigabe", "genehmigt", "ja"], ["freigabe", "abgelehnt", "nein"], ["freigabe", "pruefung", "Rückfrage"]],
        "hinweis": "Rückfragen gehen immer an die Sachbearbeitung zurück."},
    "organigramm": {
        "art": "organigramm", "titel": "Kreditabteilung",
        "knoten": [
            {"id": "leitung", "text": "Abteilungsleitung", "art": "aktiv"},
            {"id": "privat", "text": "Privatkunden", "unter": "4 Personen", "chef": "leitung"},
            {"id": "firmen", "text": "Firmenkunden", "unter": "6 Personen", "chef": "leitung"},
            {"id": "risiko", "text": "Risikoprüfung", "chef": "firmen"}]},
}


def fail(text):
    print("error: " + text, file=sys.stderr, flush=True)
    sys.exit(1)


def esc(s):
    return html.escape(str(s), quote=True)


def width(text, size, bold=False):
    wide = sum(1.45 if c in "MWmw@%" else 0.55 if c in "iljtfrI.,;:'|!()[] " else 1.0 for c in text)
    return wide * size * (0.575 if bold else 0.535)


def wrap(text, size, bold, limit):
    lines, line = [], ""
    for word in str(text).split():
        # a word longer than the line is cut at a joint, else hard
        while width(word, size, bold) > limit:
            cut = max(4, int(len(word) * limit / width(word, size, bold)) - 1)
            joint = max(word.rfind(c, 3, cut) for c in "-/_.")
            cut = joint + 1 if joint > 2 else cut
            head, word = word[:cut], word[cut:]
            if line:
                lines.append(line)
            lines.append(head if head[-1] in "-/_." else head + "-")
            line = ""
        if line and width(line + " " + word, size, bold) > limit:
            lines.append(line)
            line = word
        else:
            line = (line + " " + word).strip()
    return lines + [line] if line else lines or [""]


# ---- reading ---------------------------------------------------------------------------------------

def read(d):
    """→ (nodes {id: node}, edges [(from, to, label)], notes); names are taken as leniently as possible."""
    if not isinstance(d, dict):
        fail('the file must hold one JSON object with "knoten" and "pfeile" (see --beispiel)')
    raw = d.get("knoten") or d.get("nodes") or []
    if not isinstance(raw, list):
        fail('"knoten" must be a list')
    nodes, by_name, notes = {}, {}, []
    tree = str(d.get("art", "")).lower().startswith("orga")

    def add(n):
        n = {"text": n} if isinstance(n, str) else dict(n) if isinstance(n, dict) else fail("a box must be a text or an object: " + str(n)[:60])
        text = str(n.get("text") or n.get("titel") or n.get("label") or n.get("name") or n.get("id") or "").strip()
        if not text:
            fail("a box has no text: " + json.dumps(n, ensure_ascii=False)[:80])
        key = str(n.get("id") or text).strip()
        if key in nodes:
            fail(f'two boxes have the id "{key}"')
        kind = KINDS.get(str(n.get("art") or n.get("typ") or n.get("type") or "").strip().lower())
        if kind is None:
            notes.append(f'"{n.get("art") or n.get("typ") or n.get("type")}" is no kind of box, drawn as normal (start, normal, aktiv, frage, ende)')
        nodes[key] = {"id": key, "text": text, "unter": str(n.get("unter") or n.get("untertext") or "").strip(), "art": kind or "normal", "chef": n.get("chef")}
        by_name.setdefault(key.lower(), key)
        by_name.setdefault(text.lower(), key)

    for n in raw:
        add(n)

    def find(name):
        name = str(name).strip()
        if name.lower() not in by_name:
            add(name)
            notes.append(f'box "{name}" was only named by an arrow and has been added; fix the spelling if it should be another one')
        return by_name[name.lower()]

    edges, seen = [], set()
    for p in d.get("pfeile") or d.get("edges") or []:
        if isinstance(p, dict):
            p = [p.get("von", p.get("from")), p.get("nach", p.get("to")), p.get("text", p.get("label", ""))]
        if not isinstance(p, (list, tuple)) or len(p) < 2 or p[0] in (None, "") or p[1] in (None, ""):
            fail('an arrow must be ["from", "to"] or ["from", "to", "label"]: ' + json.dumps(p, ensure_ascii=False)[:80])
        a, b, label = find(p[0]), find(p[1]), str(p[2] if len(p) > 2 and p[2] else "").strip()
        if (a, b, label) not in seen:
            seen.add((a, b, label))
            edges.append((a, b, label))
    if tree:
        for n in list(nodes.values()):
            if n["chef"]:
                edges.append((find(n["chef"]), n["id"], ""))
    if not nodes:
        fail('no boxes: "knoten" is empty (see --beispiel)')
    if len(nodes) > 60:
        fail(f"{len(nodes)} boxes are too many for one picture (at most 60): split it into two")
    return nodes, edges, notes, tree


# ---- layout: layers, few crossings, straight lines ---------------------------------------------------

def layers(nodes, edges):
    """Rank of each node; edges that lead back are turned for the layout (set of their numbers)."""
    out = {k: [] for k in nodes}
    for i, (a, b, _) in enumerate(edges):
        if a != b:
            out[a].append((b, i))
    has_in = {b for a, b, _ in edges if a != b}
    order = [k for k in nodes if nodes[k]["art"] == "start"] + [k for k in nodes if k not in has_in] + list(nodes)
    back, state = set(), {}
    for root in order:
        if root in state:
            continue
        state[root] = 1
        stack = [(root, iter(out[root]))]
        while stack:
            node, it = stack[-1]
            for b, i in it:
                if state.get(b) == 1:
                    back.add(i)
                elif b not in state:
                    state[b] = 1
                    stack.append((b, iter(out[b])))
                    break
            else:
                state[node] = 2
                stack.pop()
    dag = [(b, a) if i in back else (a, b) for i, (a, b, _) in enumerate(edges) if a != b]
    rank = {k: 0 for k in nodes}
    for _ in range(len(nodes) + 1):
        moved = False
        for a, b in dag:
            if rank[b] < rank[a] + 1:
                rank[b] = rank[a] + 1
                moved = True
        if not moved:
            break
    # a source nobody leads to stands right before its first target, not at the far start
    for k in nodes:
        after = [rank[b] for a, b in dag if a == k]
        if after and not any(b == k for _, b in dag) and nodes[k]["art"] != "start":
            rank[k] = max(rank[k], min(after) - 1)
    return rank, back


def crossings(rows, links):
    total = 0
    for r in range(len(rows) - 1):
        pos = {v: i for i, v in enumerate(rows[r + 1])}
        ends = [pos[w] for v in rows[r] for w in sorted(links[v], key=pos.get)]
        for i, a in enumerate(ends):
            total += sum(1 for b in ends[i + 1:] if b < a)
    return total


def place(sizes, rows, ups, downs, gap, tree=False):
    """Cross coordinate of every item: near its neighbours, order and distance kept."""
    x = {}
    for row in rows:
        at = 0
        for v in row:
            x[v] = at + sizes[v] / 2
            at += sizes[v] + gap
    for turn in range(120):
        turn = 1 if tree and turn > 110 else turn      # an org chart ends with the chiefs above their people
        for row in (rows if turn % 2 == 0 else rows[::-1]):
            want = []
            for v in row:
                near = (ups[v] if turn % 2 == 0 else downs[v]) if turn < 90 else ups[v] + downs[v]
                if isinstance(v, tuple):      # a long arrow: in line with its own bends above and below
                    near = ups[v] + downs[v]
                pull = [(x[n], 10 if isinstance(n, tuple) and isinstance(v, tuple) else 1) for n in near]
                want.append(sum(a * b for a, b in pull) / sum(b for _, b in pull) if pull else x[v])
            # least squares with order and distance: pool neighbours that would overlap
            off, at = [], 0
            for i, v in enumerate(row):
                at += (sizes[row[i - 1]] / 2 + gap + sizes[v] / 2) if i else 0
                off.append(at)
            blocks = []
            for i, v in enumerate(row):
                weight = 4 if isinstance(v, tuple) else 1     # bends of long arrows stay straight
                blocks.append([want[i] - off[i], weight, 1])
                while len(blocks) > 1 and blocks[-2][0] > blocks[-1][0]:
                    b, a = blocks.pop(), blocks.pop()
                    blocks.append([(a[0] * a[1] + b[0] * b[1]) / (a[1] + b[1]), a[1] + b[1], a[2] + b[2]])
            i = 0
            for value, _, n in blocks:
                for _ in range(n):
                    x[row[i]] = value + off[i]
                    i += 1
    low = min(x[v] - sizes[v] / 2 for v in x)
    return {v: x[v] - low for v in x}


def layout(nodes, edges, across, tree=False):
    """across: True = the flow runs from left to right. → boxes, arrows, labels, width, height."""
    rank, back = layers(nodes, edges)
    # every arrow gets a middle layer of its own, where its label has room
    size, item_rank, chains, links = {}, {}, {}, {}
    for k, n in nodes.items():
        size[k] = (n["h"], n["w"]) if across else (n["w"], n["h"])
        item_rank[k] = 2 * rank[k]
        links[k] = []
    for i, (a, b, label) in enumerate(edges):
        if a == b:
            continue
        s, t = (b, a) if i in back else (a, b)
        chain, mid = [s], (2 * rank[s] + 2 * rank[t]) // 2
        for r in range(2 * rank[s] + 1, 2 * rank[t]):
            v = ("bend", i, r)
            w, h = (label_size(label) if label and r == mid | 1 and not any(x[0] == "label" for x in chain if isinstance(x, tuple)) else (0, 0))
            if w:
                v = ("label", i, r)
            size[v] = ((h, w) if across else (w, h)) if w else (6, 0)
            item_rank[v], links[v] = r, []
            chain.append(v)
        chain.append(t)
        chains[i] = chain
        for u, v in zip(chain, chain[1:]):
            links[u].append(v)
    rows = [[] for _ in range(max(item_rank.values()) + 1)]
    for v in list(nodes) + [v for c in chains.values() for v in c[1:-1]]:
        rows[item_rank[v]].append(v)
    ups = {v: [] for v in links}
    for u, vs in links.items():
        for v in vs:
            ups[v].append(u)
    best, best_n = [r[:] for r in rows], crossings(rows, links)
    for turn in range(30):
        down = turn % 2 == 0
        for r in (range(1, len(rows)) if down else range(len(rows) - 2, -1, -1)):
            pos = {v: i for i, v in enumerate(rows[r - 1 if down else r + 1])}
            near = ups if down else links
            here = {v: i for i, v in enumerate(rows[r])}
            rows[r].sort(key=lambda v: (sum(pos[n] for n in near[v]) / len(near[v]) if near[v] else here[v], here[v]))
        n = crossings(rows, links)
        if n < best_n:
            best, best_n = [r[:] for r in rows], n
        if best_n == 0:
            break
    rows = best
    cross = place({v: size[v][0] for v in size}, rows, ups, links, 26, tree)
    main, at, thick = {}, 0, []
    for r, row in enumerate(rows):
        t = max((size[v][1] for v in row), default=0)
        thick.append(t)
        for v in row:
            main[v] = at + t / 2
        at += t + (24 if r + 1 < len(rows) else 0)
    # arrows of one side spread along it, in the order of where they go
    ports = {}
    for i, chain in chains.items():
        ports.setdefault((chain[0], "out"), []).append((cross[chain[1]], i))
        ports.setdefault((chain[-1], "in"), []).append((cross[chain[-2]], i))
    where = {}
    for (v, side), list_ in ports.items():
        room = size[v][0] * 0.62
        step = min(30, room / max(1, len(list_) - 1)) if len(list_) > 1 else 0
        for n, (_, i) in enumerate(sorted(list_)):
            where[(i, side)] = cross[v] + (n - (len(list_) - 1) / 2) * step
    arrows = []
    for i, chain in chains.items():
        pts = [(where[(i, "out")], main[chain[0]] + size[chain[0]][1] / 2)]
        for v in chain[1:-1]:
            half = thick[item_rank[v]] / 2
            if half:     # a layer without boxes and labels needs no bend
                pts += [(cross[v], main[v] - half), (cross[v], main[v] + half)]
        pts.append((where[(i, "in")], main[chain[-1]] - size[chain[-1]][1] / 2))
        arrows.append((i, i in back, pts))
    labels = [(v[1], cross[v], main[v]) for v in size if isinstance(v, tuple) and v[0] == "label"]
    wide = max(cross[v] + size[v][0] / 2 for v in size)
    return {"cross": cross, "main": main, "arrows": arrows, "labels": labels, "w": at if across else wide, "h": wide if across else at, "crossings": best_n}


# ---- drawing ---------------------------------------------------------------------------------------

def label_size(text):
    lines = wrap(text, 12.5, True, 150)
    return max(width(x, 12.5, True) for x in lines) + 14, 16 * len(lines) + 6


def measure(n):
    n["zeilen"] = wrap(n["text"], 15, True, 170)
    n["klein"] = wrap(n["unter"], 12.5, False, 176) if n["unter"] else []
    n["w"] = max(120, max([width(x, 15, True) for x in n["zeilen"]] + [width(x, 12.5) for x in n["klein"]]) + 36)
    n["h"] = max(46, 26 + 19 * len(n["zeilen"]) + (4 + 16 * len(n["klein"]) if n["klein"] else 0))


def curve(pts, across, turned):
    """A smooth line through the points, leaving and entering boxes at right angles to their side."""
    if turned:
        pts = pts[::-1]
    p = [(m, c) if across else (c, m) for c, m in pts]
    # the head must not lie under the box: stop short of it
    (x1, y1), (x0, y0) = p[-1], p[-2]
    sign = -1 if turned else 1
    p[-1] = (x1 - 7 * sign, y1) if across else (x1, y1 - 7 * sign)
    d = f"M{p[0][0]:.1f} {p[0][1]:.1f}"
    for (ax, ay), (bx, by) in zip(p, p[1:]):
        if abs(ax - bx) < 0.6 or abs(ay - by) < 0.6:
            d += f" L{bx:.1f} {by:.1f}"
        elif across:
            m = (ax + bx) / 2
            d += f" C{m:.1f} {ay:.1f} {m:.1f} {by:.1f} {bx:.1f} {by:.1f}"
        else:
            m = (ay + by) / 2
            d += f" C{ax:.1f} {m:.1f} {bx:.1f} {m:.1f} {bx:.1f} {by:.1f}"
    return d


def text_block(x, y, lines, size, colour, weight, step, anchor="middle"):
    return "".join(f'<text x="{x:.1f}" y="{y + i * step:.1f}" font-size="{size}" font-weight="{weight}" fill="{colour}" text-anchor="{anchor}">{esc(t)}</text>' for i, t in enumerate(lines))


def draw(d):
    nodes, edges, notes, tree = read(d)
    for n in nodes.values():
        measure(n)
    ways = {}
    for across in ((False,) if tree else (False, True)):
        ways[across] = layout(nodes, edges, across, tree)
    want = str(d.get("richtung", "")).lower()
    if tree or want.startswith(("unten", "hoch", "senk")):
        across = False
    elif want.startswith(("rechts", "quer", "waag")):
        across = True
    else:  # the one that is nearer to a landscape page
        across = min(ways, key=lambda k: abs((ways[k]["w"] + 1) / (ways[k]["h"] + 160) - 1.5))
    g = ways[across]
    title, sub = str(d.get("titel") or "").strip(), str(d.get("untertitel") or "").strip()
    margin = 48
    loops = [i for i, e in enumerate(edges) if e[0] == e[1]]
    wide = max(g["w"] + (70 if loops else 0), 560)
    title_lines = wrap(title, 32, True, wide) if title else []
    sub_lines = wrap(sub, 17, True, wide) if sub else []
    top = margin + (38 * len(title_lines) + (24 * len(sub_lines) + 4 if sub_lines else 0) + 22 if title_lines or sub_lines else 0)
    used = [k for k in LEGEND if any(n["art"] == k for n in nodes.values())]
    names = {**LEGEND, **{KINDS.get(str(k).lower(), str(k)): str(v) for k, v in (d.get("legende") or {}).items()}} if isinstance(d.get("legende"), dict) else LEGEND
    back = any(a[1] for a in g["arrows"]) and not tree
    hint = wrap(str(d["hinweis"]), 14, False, wide - 60) if d.get("hinweis") else []
    ox, oy = margin + (wide - g["w"]) / 2, top
    y = oy + g["h"] + 30
    body = []
    for i, turned, pts in g["arrows"]:
        if tree:         # right-angled, from the middle of one box to the middle of the other
            (n0, n1) = (nodes[k] for k in edges[i][:2])
            (x0, y0), (x1, y1) = [(g["cross"][n["id"]], g["main"][n["id"]]) for n in (n0, n1)]
            a, b = y0 + n0["h"] / 2, pts[-1][1]
            body.append(f'<path d="M{x0:.1f} {a:.1f} V{b - 22:.1f} H{x1:.1f} V{y1 - n1["h"] / 2:.1f}" fill="none" stroke="#9dbecb" stroke-width="2" stroke-linejoin="round"/>')
            continue
        colour = "#c08a4a" if turned else "#6f9db0"
        head = f' marker-end="url(#{"zurueck" if turned else "pfeil"})"'
        dash = ' stroke-dasharray="6 5"' if turned else ""
        body.append(f'<path d="{curve(pts, across, turned)}" fill="none" stroke="{colour}" stroke-width="2"{dash}{head}/>')
    lines = "".join(body)
    boxes, words = [], []
    for k, n in nodes.items():
        cx, cy = (g["main"][k], g["cross"][k]) if across else (g["cross"][k], g["main"][k])
        fill, border, ink, small, radius, bw = STYLE[n["art"]]
        r = min(n["h"] / 2, 26) if radius else 12
        boxes.append(f'<rect x="{cx - n["w"] / 2:.1f}" y="{cy - n["h"] / 2:.1f}" width="{n["w"]:.1f}" height="{n["h"]:.1f}" rx="{r:.1f}" fill="{fill}" stroke="{border}" stroke-width="{bw}"/>')
        high = 19 * len(n["zeilen"]) + (4 + 16 * len(n["klein"]) if n["klein"] else 0)
        t = cy - high / 2 + 14.5
        boxes.append(text_block(cx, t, n["zeilen"], 15, ink, 700, 19))
        if n["klein"]:
            boxes.append(text_block(cx, t + 19 * len(n["zeilen"]) + 2, n["klein"], 12.5, small, 400, 16))
    for i in loops:
        n = nodes[edges[i][0]]
        k = n["id"]
        cx, cy = (g["main"][k], g["cross"][k]) if across else (g["cross"][k], g["main"][k])
        x = cx + n["w"] / 2
        boxes.append(f'<path d="M{x:.1f} {cy - 10:.1f} C{x + 34:.1f} {cy - 26:.1f} {x + 34:.1f} {cy + 26:.1f} {x + 7:.1f} {cy + 10:.1f}" fill="none" stroke="#c08a4a" stroke-width="2" marker-end="url(#zurueck)"/>')
        if edges[i][2]:
            boxes.append(text_block(x + 32, cy + 4, [edges[i][2]], 12.5, TEAL_DARK, 700, 16, "start"))
    for i, c, m in g["labels"]:
        cx, cy = (m, c) if across else (c, m)
        rows = wrap(edges[i][2], 12.5, True, 150)
        w, h = label_size(edges[i][2])
        words.append(f'<rect x="{cx - w / 2:.1f}" y="{cy - h / 2:.1f}" width="{w:.1f}" height="{h:.1f}" rx="6" fill="#f7fbfc"/>' + text_block(cx, cy - 8 * len(rows) + 12.3, rows, 12.5, TEAL_DARK, 700, 16))
    foot = []
    if (len(used) > 1 or back) and not tree:
        x, row = margin, y
        entries = [(k, names[k]) for k in used] if len(used) > 1 else []
        entries += [("zurueck", names.get("zurueck", "Rückweg"))] if back else []
        for k, name in entries:
            w = 34 + width(name, 13) + 24
            if x + w > margin + wide:
                x, row = margin, row + 26
            if k == "zurueck":
                foot.append(f'<line x1="{x}" y1="{row}" x2="{x + 24}" y2="{row}" stroke="#c08a4a" stroke-width="2" stroke-dasharray="6 5"/>')
            else:
                fill, border, _, _, radius, bw = STYLE[k]
                foot.append(f'<rect x="{x}" y="{row - 8}" width="24" height="16" rx="{8 if radius else 4}" fill="{fill}" stroke="{border}" stroke-width="{bw}"/>')
            foot.append(text_block(x + 32, row + 4.5, [name], 13, META, 400, 0, "start"))
            x += w
        y = row + 30
    if hint:
        h = 20 * len(hint) + 24
        foot.append(f'<g id="hinweis"><rect x="{margin}" y="{y:.1f}" width="{wide:.1f}" height="{h}" rx="12" fill="#eff7f7" stroke="#dceceb"/><rect x="{margin + 15}" y="{y + 11:.1f}" width="5" height="{h - 22}" rx="2.5" fill="{TEAL}"/>'
                    + text_block(margin + 36, y + 27, hint, 14, TEXT, 400, 20, "start") + "</g>")
        y += h + 20
    full_w, full_h = round(wide + 2 * margin), round(y + 14)
    head = text_block(margin, margin + 24, title_lines, 32, NAVY, 800, 38, "start") + text_block(margin, margin + 38 * len(title_lines) + 14, sub_lines, 17, TEAL, 600, 24, "start")
    marker = lambda name, colour: f'<marker id="{name}" viewBox="0 0 10 10" refX="3" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path d="M0 0 10 5 0 10z" fill="{colour}"/></marker>'
    svg = (f'<svg xmlns="http://www.w3.org/2000/svg" width="{full_w}" height="{full_h}" viewBox="0 0 {full_w} {full_h}" font-family="{FONT}">\n'
           f'<defs><linearGradient id="grund" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#ffffff"/><stop offset="1" stop-color="#eef6f8"/></linearGradient>{marker("pfeil", "#6f9db0")}{marker("zurueck", "#c08a4a")}</defs>\n'
           f'<rect width="{full_w}" height="{full_h}" fill="url(#grund)"/>\n<g id="kopf">{head}</g>\n<g id="diagramm" transform="translate({ox:.1f} {oy:.1f})">\n{lines}\n' + "\n".join(boxes) + "\n" + "\n".join(words) + f'\n</g>\n<g id="legende">{"".join(foot)}</g>\n</svg>\n')
    return svg, notes, len(nodes), len(edges)


def balanced(text):
    """The JSON with the brackets a model forgot or wrote too often: closed where the structure asks for it."""
    out, stack, quoted, skip, comma = [], [], False, False, None
    for c in text:
        if quoted:
            out.append(c)
            quoted, skip = (True, not skip and c == "\\") if skip or c != '"' else (False, False)
            continue
        if c == '"':
            quoted = True
        elif c in "[{":
            stack.append("]" if c == "[" else "}")
        elif c in "]}":
            if c not in stack:
                continue
            while stack[-1] != c:
                out.append(stack.pop())
            stack.pop()
        elif c == ",":
            comma = len(out)
        elif c == ":" and comma is not None:                           # a name inside a list: the list ended before it
            while "}" in stack and stack[-1] == "]":
                out.insert(comma, stack.pop())
                comma += 1
        out.append(c)
    return re.sub(r",(\s*[\]}])", r"\1", "".join(out) + "".join(reversed(stack)))


def visible(folder):
    """The chat's folder for results instead of its hidden helper folder (.opencode/work/…)."""
    parts = folder.parts
    if ".opencode" not in parts:
        return folder
    base = Path(*parts[:parts.index(".opencode")])
    return base / "Ergebnisse" if (base / "Ergebnisse").is_dir() else base


def main():
    p = argparse.ArgumentParser(description="Draw a flow, state diagram or org chart from a short JSON file.")
    p.add_argument("file", nargs="?")
    p.add_argument("--out")
    p.add_argument("--pdf", action="store_true")
    p.add_argument("--beispiel", nargs="?", const="ablauf", choices=sorted(EXAMPLES))
    a = p.parse_args()
    if a.beispiel:
        print(json.dumps(EXAMPLES[a.beispiel], ensure_ascii=False, indent=1))
        return
    if not a.file:
        fail("give the JSON file (an example: --beispiel)")
    source = Path(a.file).resolve()
    try:
        raw = source.read_text(encoding="utf-8-sig")
        d = json.loads(raw)
    except OSError:
        fail(f"file not found: {a.file}")
    except ValueError as e:
        try:
            d = json.loads(balanced(raw))
        except ValueError:
            d = None
        if d is None:
            fail(f"{source.name} is no valid JSON: {e}")
    svg, notes, n, m = draw(d)
    # --out: a file or a folder. Without it never into the hidden helper folder, where nobody finds the
    # picture (win-test, Beta 292): beside the chat's other results.
    if a.out:
        out = Path(a.out).resolve()
        out = out if out.suffix.lower() == ".svg" else out / (source.stem + ".svg")
    else:
        out = visible(source.parent) / (source.stem + ".svg")
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(svg, encoding="utf-8")
    for x in notes:
        print("note: " + x)
    print(f"ok: {out}  ({n} boxes, {m} arrows)", flush=True)
    sys.exit(subprocess.call([sys.executable, str(Path(__file__).with_name("render.py")), str(out)] + (["--pdf"] if a.pdf else [])))


if __name__ == "__main__":
    main()
