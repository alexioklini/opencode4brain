"""Helpers for scenes.py: a calm dark look and scenes timed to the narration (timings.json).

    from explainer import *

    class S1(Base):
        def construct(self):
            title = txt("Ein Satz, der hängen bleibt", 44, weight=BOLD)
            self.at(0, FadeIn(title))          # with sentence 0 of scene S1
            self.at(1, title.animate.to_edge(UP))
            self.finish()                       # waits to the end of the sound

Everything Manim offers can be used; LaTeX is not installed: write formulas with Text (x², √, ≤).
"""
import json
import os
import sys

from manim import *  # noqa: F401,F403

FONT = "Segoe UI" if sys.platform == "win32" else "Helvetica Neue"
BG, TX, MU, LN, CD = "#1f1e1d", "#e9e7df", "#9d9b93", "#4a4945", "#2a2a28"
OK, WN, BAD, HI = "#5cc27e", "#e0a04a", "#e0645c", "#6aa7e8"
config.background_color = BG

_TIMINGS = None


def timings():
    global _TIMINGS
    if _TIMINGS is None:
        if not os.path.exists("timings.json"):
            raise SystemExit("timings.json fehlt: zuerst `video.py voice`")
        with open("timings.json", encoding="utf-8") as f:
            _TIMINGS = json.load(f)
    return _TIMINGS


def txt(s, size=30, color=TX, weight=NORMAL):
    return Text(s, font=FONT, font_size=size, color=color, weight=weight)


def fit(mobject, width):
    if mobject.width > width:
        mobject.scale_to_fit_width(width)
    return mobject


def card(w, h, stroke=LN):
    return RoundedRectangle(corner_radius=0.14, width=w, height=h, stroke_color=stroke, stroke_width=1.6, fill_color=CD, fill_opacity=1)


def box(label, w=2.7, h=1.1, size=26, stroke=LN):
    frame = card(w, h, stroke)
    return VGroup(frame, fit(txt(label, size), w - 0.3).move_to(frame))


def arrow(a, b, color=MU):
    return Arrow(a.get_right(), b.get_left(), buff=0.12, color=color, stroke_width=3, max_tip_length_to_length_ratio=0.18)


def bullets(lines, size=28, gap=0.35):
    group = VGroup(*[VGroup(Dot(radius=0.06, color=MU), txt(line, size)).arrange(RIGHT, buff=0.25) for line in lines])
    return group.arrange(DOWN, aligned_edge=LEFT, buff=gap)


class Base(Scene):
    """A scene named like its key in script.json; at(i) starts with sentence i."""

    def setup(self):
        data = timings()[type(self).__name__]
        self.beats, self.total, self.clock = data["beats"], data["total"], 0.0

    def at(self, i, *anims, rt=0.8):
        start = self.beats[i]["start"]
        if start - self.clock > 0.02:
            self.wait(start - self.clock)
            self.clock = start
        if anims:
            self.play(*anims, run_time=rt)
            self.clock += rt

    def later(self, *anims, rt=0.6):
        self.play(*anims, run_time=rt)
        self.clock += rt

    def finish(self):
        if self.total - self.clock > 0.02:
            self.wait(self.total - self.clock)
