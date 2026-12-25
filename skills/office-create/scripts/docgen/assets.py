"""Theme, icons and generated pictures (badges, bars, charts) as SVG, and their PNG form."""
import difflib
import hashlib
import json
import math
import os
import re
from pathlib import Path

HOME = Path(__file__).resolve().parent.parent.parent
ICON_DIR = HOME / "assets" / "icons"
FONT_DIR = HOME / "assets" / "fonts"
THEME_DIR = HOME / "themes"

ALIASES = {"warning": "triangle-alert", "alert": "triangle-alert", "check": "circle-check", "done": "circle-check", "time": "clock",
           "money": "wallet", "people": "users", "team": "users", "security": "shield-check", "idea": "lightbulb", "chart": "chart-column",
           "growth": "trending-up", "home": "house", "doc": "file-text", "document": "file-text", "email": "mail", "chat": "message-square",
           "ai": "bot", "robot": "bot", "data": "database", "privacy": "lock", "goal": "target", "speed": "gauge", "health": "heart-pulse",
           "bar-chart": "chart-column", "pie-chart": "chart-pie", "line-chart": "chart-line", "help-circle": "circle-help",
           "alert-triangle": "triangle-alert", "check-circle": "circle-check", "x-circle": "circle-x", "alert-circle": "circle-alert"}


class Icons:
    def __init__(self):
        self.names = sorted(p.stem for p in ICON_DIR.glob("*.svg"))

    def known(self, name):
        return name in self.names or name in ALIASES

    def resolve(self, name, problems=None, line=0):
        name = name.strip().lower().replace("_", "-").replace(" ", "-")
        if name in self.names:
            return name
        if name in ALIASES:
            return ALIASES[name]
        close = difflib.get_close_matches(name, self.names, n=1, cutoff=0.6)
        if close:
            return close[0]
        if problems is not None:
            problems.warn(line, f"No icon '{name}'; a neutral one is used. See the icon list in the skill.")
        return "circle-check"

    def inner(self, name):
        text = (ICON_DIR / f"{name}.svg").read_text(encoding="utf-8")
        return re.search(r"<svg[^>]*>(.*)</svg>", text, re.S).group(1).strip()


def mix(a, b, share):
    """share of b in a, both '#RRGGBB'."""
    pa, pb = (int(a[i:i + 2], 16) for i in (1, 3, 5)), (int(b[i:i + 2], 16) for i in (1, 3, 5))
    return "#" + "".join(f"{round(x + (y - x) * share):02X}" for x, y in zip(pa, pb))


class Theme:
    def __init__(self, name, problems, extra_dirs=()):
        data, source = None, None
        candidates = [Path(name)] if name.endswith(".json") else []
        for folder in [*extra_dirs, THEME_DIR]:
            candidates.append(Path(folder) / f"{name}.json")
        for file in candidates:
            if file.is_file():
                try:
                    data, source = json.loads(file.read_text(encoding="utf-8")), file
                except ValueError as error:
                    problems.error(0, f"Theme file {file} is not valid JSON: {error}")
                break
        if data is None:
            if name != "standard":
                have = sorted({p.stem for folder in [*extra_dirs, THEME_DIR] if Path(folder).is_dir() for p in Path(folder).glob("*.json")})
                problems.warn(0, f"No theme '{name}'; 'standard' is used. Themes: {', '.join(have)}.")
            data, source = json.loads((THEME_DIR / "standard.json").read_text(encoding="utf-8")), THEME_DIR / "standard.json"
        colors = data.get("colors", {})

        def color(key, default):
            value = str(colors.get(key, default)).strip()
            if not re.fullmatch(r"#[0-9A-Fa-f]{6}", value):
                problems.warn(0, f"Theme colour '{key}' is not '#RRGGBB'; the default is used.")
                value = default
            return value.upper()

        self.name = data.get("name", name)
        self.primary = color("primary", "#123A54")
        self.accent = color("accent", "#0F8B8D")
        self.highlight = color("highlight", "#F2A541")
        self.ink = color("text", "#1F2A37")
        self.muted = color("muted", "#6B7785")
        self.line = color("line", "#DDE3EA")
        self.paper = color("paper", "#F4F6F8")
        self.bad = color("bad", "#C4392D")
        self.ok = color("ok", "#2E8A4F")
        self.white = "#FFFFFF"
        self.accent_l = mix(self.accent, "#FFFFFF", 0.85)
        self.accent_d = mix(self.accent, "#000000", 0.22)
        self.highlight_l = mix(self.highlight, "#FFFFFF", 0.82)
        self.highlight_d = mix(self.highlight, "#000000", 0.28)
        self.bad_l = mix(self.bad, "#FFFFFF", 0.84)
        self.primary_l = mix(self.primary, "#FFFFFF", 0.88)
        self.primary_2 = mix(self.primary, "#FFFFFF", 0.09)
        self.primary_3 = mix(self.primary, "#FFFFFF", 0.26)
        self.soft = mix(self.primary, "#FFFFFF", 0.78)       # text on the primary colour
        self.soft_2 = mix(self.primary, "#FFFFFF", 0.55)
        # parts of a whole: shades of the accent, then greys – as the views of the chat draw them (board.css, --bb-c1 …)
        self.palette = [self.accent, mix(self.accent, "#FFFFFF", 0.58), mix(self.accent, "#FFFFFF", 0.3), mix(self.ink, "#FFFFFF", 0.55),
                        mix(self.ink, "#FFFFFF", 0.8), self.primary, mix(self.primary, "#FFFFFF", 0.45), self.highlight]
        fonts = data.get("fonts", {})
        self.font_office = fonts.get("office", "Calibri")
        self.font_pdf = fonts.get("pdf", "Inter")
        self.org = data.get("organisation", "")
        self.org_icon = data.get("icon", "")
        logo = data.get("logo", "")
        self.logo = str((source.parent / logo).resolve()) if logo else ""
        if self.logo and not os.path.isfile(self.logo):
            problems.warn(0, f"Theme logo {self.logo} does not exist; left out.")
            self.logo = ""
        self.footer = data.get("footer", "")

    def tone(self, tone):
        """(fill, strong colour, text colour, icon)"""
        return {"info": (self.primary_l, self.primary, self.primary, "info"),
                "tip": (self.accent_l, self.accent, self.accent_d, "lightbulb"),
                "ok": (mix(self.ok, "#FFFFFF", 0.86), self.ok, self.ok, "circle-check"),
                "warn": (self.highlight_l, self.highlight, self.highlight_d, "triangle-alert"),
                "bad": (self.bad_l, self.bad, self.bad, "circle-x")}[tone]


def fmt(value, digits=None):
    """German number: 1840 -> '1.840', 14.1 -> '14,1'."""
    if digits is None:
        digits = 0 if abs(value - round(value)) < 1e-9 else (1 if abs(value * 10 - round(value * 10)) < 1e-9 else 2)
    text = f"{value:,.{digits}f}"
    return text.replace(",", " ").replace(".", ",").replace(" ", ".")


def esc(text):
    return str(text).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace('"', "&quot;")


def ticks(top):
    """A pleasant axis maximum and step for values from 0 to top."""
    if top <= 0:
        return 1.0, 0.25
    raw = top / 4
    power = 10 ** math.floor(math.log10(raw))
    step = next(s * power for s in (1, 2, 2.5, 5, 10) if s * power >= raw)
    return step * math.ceil(top / step - 1e-9), step


def monotone(points):
    """An SVG path through every point that never swings beyond them: no peak that is not in the data (as board.js)."""
    n = len(points)
    if n < 3:
        return " ".join(f"{'M' if k == 0 else 'L'}{x:.1f} {y:.1f}" for k, (x, y) in enumerate(points))
    dx = [points[k + 1][0] - points[k][0] for k in range(n - 1)]
    m = [(points[k + 1][1] - points[k][1]) / dx[k] for k in range(n - 1)]
    t = [m[0], *(0.0 if a * b <= 0 else 2 * a * b / (a + b) for a, b in zip(m, m[1:])), m[-1]]
    out = [f"M{points[0][0]:.1f} {points[0][1]:.1f}"]
    for k in range(n - 1):
        (x0, y0), (x1, y1), d = points[k], points[k + 1], dx[k] / 3
        out.append(f"C{x0 + d:.1f} {y0 + t[k] * d:.1f} {x1 - d:.1f} {y1 - t[k + 1] * d:.1f} {x1:.1f} {y1:.1f}")
    return " ".join(out)


class Pictures:
    """Writes SVG files into a work folder; png() gives their PNG form."""

    def __init__(self, theme, icons, folder):
        self.t, self.icons, self.folder = theme, icons, Path(folder)
        self.folder.mkdir(parents=True, exist_ok=True)

    def _save(self, name, svg):
        file = self.folder / (re.sub(r"[^A-Za-z0-9-]", "", name)[:40] + "-" + hashlib.md5(svg.encode()).hexdigest()[:8] + ".svg")
        if not file.exists():
            file.write_text(svg, encoding="utf-8")
        return file

    def png(self, svg_file, width=600):
        import resvg_py
        out = Path(svg_file).with_suffix(f".{width}.png")
        if not out.exists():
            out.write_bytes(bytes(resvg_py.svg_to_bytes(svg_path=str(svg_file), width=int(width), font_dirs=[str(FONT_DIR)],
                                                         skip_system_fonts=True, font_family="Inter", sans_serif_family="Inter")))
        return str(out)

    def icon(self, name, color):
        svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="{color}" stroke-width="2" '
               f'stroke-linecap="round" stroke-linejoin="round">{self.icons.inner(name)}</svg>')
        return self._save(f"icon-{name}", svg)

    def badge(self, name, color, fill, round_=False):
        svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><rect width="48" height="48" rx="{24 if round_ else 11}" fill="{fill}"/>'
               f'<g transform="translate(12 12)" fill="none" stroke="{color}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">'
               f'{self.icons.inner(name)}</g></svg>')
        return self._save(f"badge-{name}", svg)

    def number(self, n, color, fill):
        svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40"><circle cx="20" cy="20" r="20" fill="{fill}"/>'
               f'<text x="20" y="27" text-anchor="middle" font-family="Inter" font-weight="700" font-size="19" fill="{color}">{n}</text></svg>')
        return self._save(f"num-{n}", svg)

    def bar(self, percent, color):
        svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 14"><rect width="200" height="14" rx="7" fill="{self.t.line}"/>'
               f'<rect width="{max(14, 2 * percent):.0f}" height="14" rx="7" fill="{color}"/></svg>')
        return self._save(f"bar-{percent:.0f}", svg)

    def dot(self, done):
        t = self.t
        inner = (f'<g transform="translate(12 12)" fill="none" stroke="#FFFFFF" stroke-width="2.6" stroke-linecap="round" '
                 f'stroke-linejoin="round"><path d="m6 12 4 4 8-8"/></g>') if done else ""
        svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><circle cx="24" cy="24" r="20" '
               f'fill="{t.accent if done else t.white}" stroke="{t.accent}" stroke-width="5"/>{inner}</svg>')
        return self._save(f"dot-{int(done)}", svg)

    def rule(self, color, width=48):
        return self._save("rule", f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {width} 4"><rect width="{width}" height="4" rx="2" fill="{color}"/></svg>')

    def cover(self, w=595, h=842):
        """Background of a title page (A4 portrait by default); the same shapes scale to a slide."""
        t = self.t
        s = w / 595
        if w > h:      # slide
            shapes = (f'<circle cx="{w * 0.92:.0f}" cy="{h * 0.15:.0f}" r="{h * 0.87:.0f}" fill="{t.primary_2}"/>'
                      f'<circle cx="{w * 0.93:.0f}" cy="{h * 0.11:.0f}" r="{h * 0.575:.0f}" fill="{t.accent}"/>'
                      f'<circle cx="{w * 0.672:.0f}" cy="{h * 0.537:.0f}" r="{h * 0.097:.0f}" fill="{t.highlight}"/>'
                      f'<circle cx="{w * 0.81:.0f}" cy="{h * 0.707:.0f}" r="{h * 0.24:.0f}" fill="none" stroke="{t.primary_3}" stroke-width="{h * 0.0022:.2f}"/>'
                      f'<circle cx="{w * 0.03:.0f}" cy="{h * 0.99:.0f}" r="{h * 0.373:.0f}" fill="none" stroke="{t.primary_3}" stroke-width="{h * 0.0022:.2f}" opacity="0.6"/>')
        else:
            shapes = (f'<circle cx="{455 * s:.0f}" cy="{120 * s:.0f}" r="{290 * s:.0f}" fill="{t.primary_2}"/>'
                      f'<circle cx="{495 * s:.0f}" cy="{80 * s:.0f}" r="{190 * s:.0f}" fill="{t.accent}"/>'
                      f'<circle cx="{399 * s:.0f}" cy="{236 * s:.0f}" r="{46 * s:.0f}" fill="{t.highlight}"/>'
                      f'<circle cx="{435 * s:.0f}" cy="{370 * s:.0f}" r="{120 * s:.0f}" fill="none" stroke="{t.primary_3}" stroke-width="1.2"/>'
                      f'<circle cx="{90 * s:.0f}" cy="{h - 60 * s:.0f}" r="{210 * s:.0f}" fill="none" stroke="{t.primary_3}" stroke-width="1.2" opacity="0.6"/>')
        return self._save("cover", f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}"><rect width="{w}" height="{h}" fill="{t.primary}"/>{shapes}</svg>')

    # ----- charts -----
    def chart(self, block, width=640, height=300):
        style = block["style"]
        if style == "donut":
            return self._donut(block, width, height)
        if style == "hbar":
            return self._hbar(block, width, height)
        if height >= 270 and len(block["labels"]) <= 8:
            height = 235
        return self._bars(block, width, height, lines=(style == "line"))

    def _frame(self, width, height, body):
        return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {width} {height}" font-family="Inter" font-size="11" '
                f'fill="{self.t.muted}">{body}</svg>')

    def _legend(self, names, colors, x, y):
        out, pos = [], x
        for name, color in zip(names, colors):
            if not name:
                continue
            out.append(f'<rect x="{pos}" y="{y - 9}" width="10" height="10" rx="2.5" fill="{color}"/>'
                       f'<text x="{pos + 15}" y="{y}" font-size="10.5">{esc(name)}</text>')
            pos += 15 + len(name) * 6.2 + 16
        return "".join(out)

    def _bars(self, block, width, height, lines=False):
        t = self.t
        labels, series = block["labels"], block["series"]
        unit = " %" if block.get("unit") == "%" else ""
        colors = [t.accent, t.primary, t.highlight]
        named = any(name for name, _ in series)
        top_pad = 30 if named else 18
        left, right, bottom = 44, 12, 26
        plot_w, plot_h = width - left - right, height - top_pad - bottom
        low, high = min(min(v) for _, v in series), max(max(v) for _, v in series)
        base = 0.0
        if lines and low > 0 and low >= 0.5 * high and high > low:
            _, step = ticks((high - low) * 1.4)
            base = max(0.0, math.floor(low / step - 0.5) * step)
            top = step * math.ceil(high / step + 0.2)
        else:
            top, step = ticks(high)

        def ypos(v):
            return top_pad + plot_h - plot_h * (max(v, base) - base) / (top - base)

        out = [self._legend([n for n, _ in series], colors, left, 14)] if named else []
        value = base
        while value <= top + 1e-9:
            y = ypos(value)
            out.append(f'<line x1="{left}" x2="{width - right}" y1="{y:.1f}" y2="{y:.1f}" stroke="{t.line}" stroke-width="1" stroke-dasharray="3 5"/>'
                       f'<text x="{left - 8}" y="{y + 3.5:.1f}" text-anchor="end" font-size="10">{fmt(value)}</text>')
            value += step
        slot = plot_w / len(labels)
        every = max(1, math.ceil(len(labels) * max(len(l) for l in labels) * 6.4 / plot_w))
        for k, label in enumerate(labels):
            if k % every == 0:
                out.append(f'<text x="{left + slot * (k + 0.5):.1f}" y="{height - 8}" text-anchor="middle" font-size="10">{esc(label)}</text>')
        if lines:
            for s, (_, values) in enumerate(series):
                points = [(left + slot * (k + 0.5), ypos(v)) for k, v in enumerate(values)]
                path = monotone(points)
                if s == 0 and len(series) == 1:
                    area = path + f" L{points[-1][0]:.1f} {top_pad + plot_h} L{points[0][0]:.1f} {top_pad + plot_h} Z"
                    out.append(f'<defs><linearGradient id="flaeche" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{colors[s]}" stop-opacity="0.32"/>'
                               f'<stop offset="1" stop-color="{colors[s]}" stop-opacity="0.03"/></linearGradient></defs><path d="{area}" fill="url(#flaeche)"/>')
                out.append(f'<path d="{path}" fill="none" stroke="{colors[s]}" stroke-width="2.6" stroke-linejoin="round" stroke-linecap="round"/>')
                if len(points) <= 16:
                    out += [f'<circle cx="{x:.1f}" cy="{y:.1f}" r="{5.2 if k == len(points) - 1 else 3.6}" fill="#FFFFFF" stroke="{colors[s]}" stroke-width="2"/>' for k, (x, y) in enumerate(points)]
                if len(series) == 1:
                    for k, (x, y) in enumerate(points):
                        if len(points) <= 8 or k == len(points) - 1:
                            out.append(f'<text x="{x:.1f}" y="{y - 10:.1f}" text-anchor="middle" font-size="10.5" font-weight="700" fill="{t.primary}">{fmt(values[k])}{unit}</text>')
        else:
            group = min(slot * (0.62 if len(series) == 1 else 0.74), 52 * len(series))
            bar_w = group / len(series)
            radius = min(6, bar_w / 3)
            for s, (_, values) in enumerate(series):
                for k, v in enumerate(values):
                    h = plot_h * max(v, 0) / top
                    x = left + slot * k + (slot - group) / 2 + bar_w * s
                    y = top_pad + plot_h - h
                    color = colors[s]
                    gap = 0 if len(series) == 1 else 1.5
                    out.append(f'<path d="M{x + gap:.1f} {y + h:.1f} V{y + radius:.1f} Q{x + gap:.1f} {y:.1f} {x + gap + radius:.1f} {y:.1f} '
                               f'H{x + bar_w - gap - radius:.1f} Q{x + bar_w - gap:.1f} {y:.1f} {x + bar_w - gap:.1f} {y + radius:.1f} V{y + h:.1f} Z" fill="{color}"/>'
                               if h > radius else f'<rect x="{x + gap:.1f}" y="{y:.1f}" width="{bar_w - 2 * gap:.1f}" height="{h:.1f}" fill="{color}"/>')
                    if len(series) == 1 and len(values) <= 14:
                        out.append(f'<text x="{x + bar_w / 2:.1f}" y="{y - 5:.1f}" text-anchor="middle" font-size="9.5" font-weight="700" fill="{t.ink}">{fmt(v)}{unit if len(values) <= 8 else ""}</text>')
        return self._save("chart-bars", self._frame(width, height, "".join(out)))

    def _hbar(self, block, width, height):
        t = self.t
        labels, values = block["labels"], block["series"][0][1]
        unit = block.get("unit", "")
        height = 14 + 38 * len(labels)
        top = max(values) or 1.0
        percent = unit == "%" or (not unit and all(0 <= v <= 100 for v in values) and top > 50)
        shown = [fmt(v) + (" %" if percent else f" {unit}" if unit else "") for v in values]
        left = min(width * 0.36, 16 + max(len(l) for l in labels) * 6.6)
        right = 18 + max(len(x) for x in shown) * 7.2
        scale = 100.0 if percent else top
        row = (height - 8) / len(labels)
        out = []
        for k, (label, v) in enumerate(zip(labels, values)):
            y = 4 + row * k + row / 2
            w = (width - left - right) * max(v, 0) / scale
            color = t.accent  # a low share is not bad in itself: only a label ([ok], [bad]) judges
            out.append(f'<text x="{left - 12}" y="{y + 4:.1f}" text-anchor="end" font-size="11.5" fill="{t.ink}">{esc(label)}</text>'
                       f'<rect x="{left}" y="{y - 7:.1f}" width="{width - left - right}" height="14" rx="7" fill="{t.paper}"/>'
                       f'<rect x="{left}" y="{y - 7:.1f}" width="{max(w, 14):.1f}" height="14" rx="7" fill="{color}"/>'
                       f'<text x="{width - right + 8}" y="{y + 4:.1f}" font-size="11.5" font-weight="700" fill="{t.ink}">{esc(shown[k])}</text>')
        return self._save("chart-hbar", self._frame(width, f"{height:.0f}", "".join(out)))

    def donut_parts(self, block):
        labels, values = block["labels"], block["series"][0][1]
        total = sum(values) or 1.0
        return [(label, v, v / total, self.t.palette[k % len(self.t.palette)]) for k, (label, v) in enumerate(zip(labels, values))]

    def _donut(self, block, width, height, legend=True):
        t = self.t
        parts = self.donut_parts(block)
        size = min(height, width * 0.42) if legend else min(width, height)
        cx, cy, r, inner = size / 2, height / 2, size / 2 - 4, (size / 2 - 4) * 0.64
        out, angle = [], -math.pi / 2
        for _, _, share, color in parts:
            end = angle + 2 * math.pi * min(share, 0.9999)
            large = 1 if share > 0.5 else 0
            p = [cx + r * math.cos(angle), cy + r * math.sin(angle), cx + r * math.cos(end), cy + r * math.sin(end),
                 cx + inner * math.cos(end), cy + inner * math.sin(end), cx + inner * math.cos(angle), cy + inner * math.sin(angle)]
            out.append(f'<path d="M{p[0]:.2f} {p[1]:.2f} A{r:.2f} {r:.2f} 0 {large} 1 {p[2]:.2f} {p[3]:.2f} L{p[4]:.2f} {p[5]:.2f} '
                       f'A{inner:.2f} {inner:.2f} 0 {large} 0 {p[6]:.2f} {p[7]:.2f} Z" fill="{color}" stroke="#FFFFFF" stroke-width="2.5"/>')
            angle = end
        best = max(parts, key=lambda p: p[2])
        short = len(best[0]) <= 14
        out.append(f'<text x="{cx:.1f}" y="{cy + (4 if short else size * 0.055):.1f}" text-anchor="middle" font-size="{size * 0.15:.1f}" font-weight="700" fill="{t.primary}">{fmt(best[2] * 100, 0)} %</text>')
        if short:
            out.append(f'<text x="{cx:.1f}" y="{cy + size * 0.11:.1f}" text-anchor="middle" font-size="{max(8.5, size * 0.05):.1f}">{esc(best[0])}</text>')
        if legend:
            x = size + 26
            row = min(30, (height - 10) / len(parts))
            y0 = height / 2 - row * len(parts) / 2
            label_w = min(200, 28 + max(len(p[0][:24]) for p in parts) * 7.2)
            track = width - x - 52 - label_w
            for k, (label, _, share, color) in enumerate(parts):
                y = y0 + row * (k + 0.5)
                out.append(f'<rect x="{x}" y="{y - 5:.1f}" width="10" height="10" rx="2.5" fill="{color}"/>'
                           f'<text x="{x + 17}" y="{y + 4:.1f}" font-size="11.5" fill="{t.ink}">{esc(label[:24])}</text>')
                if track > 40:
                    out.append(f'<rect x="{x + label_w}" y="{y - 3:.1f}" width="{track:.0f}" height="6" rx="3" fill="{t.paper}"/>'
                               f'<rect x="{x + label_w}" y="{y - 3:.1f}" width="{max(6, track * share / best[2]):.0f}" height="6" rx="3" fill="{color}"/>')
                out.append(f'<text x="{width - 4}" y="{y + 4:.1f}" text-anchor="end" font-size="11.5" font-weight="700" fill="{t.primary}">{fmt(share * 100, 0)} %</text>')
        return self._save("chart-donut", self._frame(width, height, "".join(out)))
