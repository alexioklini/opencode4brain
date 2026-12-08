"""Scenes of the explainer »Übersetzungen«: the screens of the mockup (bilder/*.png) with the narration."""
import os

from PIL import Image

from explainer import *  # noqa: F401,F403

HERE = os.path.dirname(os.path.abspath(__file__))
CUT = (52, 228, 1809, 1320)  # the window inside the 1845x1320 screenshot


def screen(name, h=7.2):
    """The app window of a mockup screenshot, without the note above it."""
    path = os.path.join(HERE, "bilder", name + ".png")
    cut = os.path.join(HERE, "bilder", "_" + name + ".png")
    if not os.path.exists(cut):
        img = Image.open(path)
        img.crop(CUT).save(cut)
    pic = ImageMobject(cut)
    pic.height = h
    return pic


def mark(pic, x0, y0, x1, y1, color=HI):
    """A frame around a part of the picture, given in pixels of the whole screenshot."""
    cw, ch = CUT[2] - CUT[0], CUT[3] - CUT[1]
    x0, x1 = (x0 - CUT[0]) / cw, (x1 - CUT[0]) / cw
    y0, y1 = (y0 - CUT[1]) / ch, (y1 - CUT[1]) / ch
    w, h = pic.width, pic.height
    left, top = pic.get_left()[0], pic.get_top()[1]
    r = RoundedRectangle(corner_radius=0.08, width=(x1 - x0) * w, height=(y1 - y0) * h, stroke_color=color, stroke_width=4)
    return r.move_to([left + (x0 + x1) / 2 * w, top - (y0 + y1) / 2 * h, 0])


def label(s, pic_mark, side=DOWN, color=HI):
    t = txt(s, 24, color=color, weight=BOLD)
    bg = BackgroundRectangle(t, color=BG, fill_opacity=0.85, buff=0.12)
    return VGroup(bg, t).next_to(pic_mark, side, buff=0.12)


class S1(Base):
    def construct(self):
        title = txt("Übersetzungen", 60, weight=BOLD).shift(UP * 1.6)
        parts = VGroup(box("Text"), box("Audio"), box("Dokumente")).arrange(RIGHT, buff=0.6)
        write = box("Text verbessern", w=4.2, stroke=HI)
        local = box("Lokal: Gerät und M4", w=5.0, stroke=OK)
        self.at(0, FadeIn(title, shift=UP))
        self.at(1, LaggedStart(*[FadeIn(p, shift=UP) for p in parts], lag_ratio=0.3), rt=1.2)
        self.at(2, FadeIn(write.next_to(parts, DOWN, buff=0.5), shift=UP))
        self.at(3, FadeIn(local.next_to(write, DOWN, buff=0.5), shift=UP))
        self.finish()


class S2(Base):
    def construct(self):
        pic = screen("text")
        self.at(0, FadeIn(pic))
        m = mark(pic, 44, 694, 372, 748)
        self.later(Create(m))
        steps = [
            (1, (430, 539, 1086, 920), "Hier tippen"),
            (2, (1100, 539, 1757, 920), "Übersetzung"),
            (3, (652, 444, 828, 486), "Erkannt"),
            (4, (1064, 441, 1600, 489), "Sie / du, Stil"),
            (5, (1356, 621, 1452, 659), "Glossar"),
        ]
        for i, box_, text in steps:
            n = mark(pic, *box_, color=WN if text == "Glossar" else HI)
            lab = label(text, n, color=WN if text == "Glossar" else HI)
            self.at(i, ReplacementTransform(m, n), FadeIn(lab))
            m = VGroup(n, lab)
        self.finish()


class S3(Base):
    def construct(self):
        pic = screen("write")
        self.at(0, FadeIn(pic))
        m = mark(pic, 430, 441, 876, 489)
        self.at(1, Create(m), FadeIn(label("Ton wählen", m)))
        d = mark(pic, 1100, 499, 1757, 654, color=OK)
        self.at(2, FadeIn(d), FadeIn(label("Rot gestrichen, grün neu", d, color=OK)))
        words = VGroup(txt("übermittle ich Ihnen", 22), txt("erhalten Sie anbei", 22), txt("schicke ich Ihnen", 22))
        alt = VGroup(card(3.6, 1.6, HI), words.arrange(DOWN, aligned_edge=LEFT, buff=0.15))
        alt[1].move_to(alt[0])
        alt.move_to([3.2, -1.2, 0])
        self.at(3, FadeIn(alt, shift=UP))
        self.finish()


class S4(Base):
    def construct(self):
        cap = txt("Gleiches Format", 30, color=OK, weight=BOLD).to_edge(UP, buff=0.25)
        self.at(0, FadeIn(cap))
        shown = None
        for i, name in [(1, "word"), (2, "ppt"), (3, "excel"), (4, "pdf")]:
            pic = screen(name, h=6.8).next_to(cap, DOWN, buff=0.2)
            self.at(i, FadeOut(shown) if shown else Wait(0.01), FadeIn(pic))
            shown = pic
        m = mark(shown, 695, 750, 1600, 935, color=OK)
        self.at(5, Create(m))
        self.finish()


class S5(Base):
    def construct(self):
        pic = screen("audio")
        self.at(0, FadeIn(pic))
        rec = mark(pic, 1545, 533, 1740, 598)
        self.later(Create(rec))
        t = mark(pic, 430, 783, 1087, 1240)
        self.at(1, ReplacementTransform(rec, t), FadeIn(label("Text mit Zeitangaben", t)))
        u = mark(pic, 1095, 783, 1759, 1164, color=OK)
        self.at(2, FadeIn(u), FadeIn(label("Übersetzung", u, color=OK)))
        s = mark(pic, 544, 1253, 741, 1303, color=WN)
        self.at(3, Create(s), FadeIn(label("Untertitel", s, side=UP, color=WN)))
        self.finish()


class S5L(Base):
    def construct(self):
        pic = screen("live")
        self.at(0, FadeIn(pic))
        r = mark(pic, 455, 772, 712, 808, color=WN)
        self.later(Create(r), FadeIn(label("sofort", r, side=UP, color=WN)))
        t = mark(pic, 460, 812, 1730, 905)
        self.at(1, ReplacementTransform(r, t), FadeIn(label("Text beim Sprechen", t)))
        g = mark(pic, 470, 862, 720, 900, color=WN)
        self.at(2, Create(g), FadeIn(label("noch offen", g, color=WN)))
        dev = box("Auf dem Gerät", 3.6, 0.9, 24, stroke=OK).move_to([3.4, -2.6, 0])
        self.at(3, FadeIn(dev, shift=UP))
        self.finish()


class S5O(Base):
    def construct(self):
        pic = screen("scan")
        self.at(0, FadeIn(pic))
        f = mark(pic, 435, 500, 1753, 632)
        self.later(Create(f), FadeIn(label("Scan", f)))
        k = mark(pic, 1225, 755, 1510, 792, color=OK)
        self.at(1, ReplacementTransform(f, k), FadeIn(label("auf dem Gerät erkannt", k, color=OK)))
        th = mark(pic, 458, 674, 685, 962, color=OK)
        self.at(2, Create(th), FadeIn(label("PDF, durchsuchbar", th, side=RIGHT, color=OK)))
        self.at(3, FadeOut(pic), FadeOut(k), FadeOut(th))
        foto = screen("foto")
        self.later(FadeIn(foto))
        self.finish()


class S6(Base):
    def construct(self):
        pic = screen("glossar")
        self.at(0, FadeIn(pic))
        m = mark(pic, 430, 436, 1757, 766, color=WN)
        self.later(Create(m))
        uses = VGroup(box("Text", 2.0, 0.8, 22), box("Audio", 2.0, 0.8, 22), box("Dokumente", 2.4, 0.8, 22)).arrange(RIGHT, buff=0.3)
        uses.move_to([2.2, -2.2, 0])
        self.at(1, FadeIn(uses, shift=UP))
        self.at(2, FadeOut(uses), FadeOut(m), FadeOut(pic))
        hist = screen("text")
        self.later(FadeIn(hist))
        h = mark(hist, 430, 999, 1757, 1270)
        self.later(Create(h), FadeIn(label("Verlauf", h, side=UP)))
        c = mark(hist, 1444, 926, 1712, 972, color=OK)
        self.at(3, Create(c), FadeIn(label("Im Chat weiterarbeiten", c, side=UP, color=OK)))
        self.finish()


class S7(Base):
    def construct(self):
        app = box("Brain-Agent", 2.8, 1.0)
        router = box("Router", 2.4, 1.0)
        tr = box("Apple Übersetzung", 3.4, 0.9, 22, stroke=OK)
        fm = box("Lokales Sprachmodell", 3.4, 0.9, 22, stroke=OK)
        models = VGroup(tr, fm).arrange(DOWN, buff=0.35)
        row = VGroup(app, router, models).arrange(RIGHT, buff=1.0).shift(UP * 1.0)
        dev = box("Sprache zu Text: Gerät", 3.6, 0.9, 22, stroke=OK).next_to(app, DOWN, buff=0.9)
        self.at(0, FadeIn(app))
        self.at(1, FadeIn(dev, shift=UP), GrowArrow(arrow(app, dev)))
        self.at(2, FadeIn(router), GrowArrow(arrow(app, router)), FadeIn(models), *[GrowArrow(arrow(router, m)) for m in models], rt=1.2)
        frame = SurroundingRectangle(models, color=OK, buff=0.25, corner_radius=0.12)
        lab = txt("M4 · lokal", 24, OK, weight=BOLD).next_to(frame, UP, buff=0.1)
        self.at(3, Create(frame), FadeIn(lab))
        chat = box("Chat mit Cloud-Modell", 4.0, 0.9, 22, stroke=WN)
        pii = box("PII-Schutz", 2.6, 0.9, 22, stroke=HI)
        line = VGroup(chat, pii).arrange(RIGHT, buff=1.0).move_to([0, -2.9, 0])
        self.at(4, FadeIn(line), GrowArrow(arrow(chat, pii)))
        self.finish()


class S7C(Base):
    def construct(self):
        pic = screen("text")
        self.at(0, FadeIn(pic))
        w = mark(pic, 1583, 372, 1756, 424)
        wl = label("Lokal oder Cloud", w)
        self.later(Create(w), FadeIn(wl))
        self.at(1, FadeOut(pic), FadeOut(w), FadeOut(wl))
        ask = screen("cloud")
        self.later(FadeIn(ask))
        q = mark(ask, 604, 601, 1238, 985, color=WN)
        self.later(Create(q))
        self.at(2, FadeOut(ask), FadeOut(q))
        rev = screen("pruefung")
        self.later(FadeIn(rev))
        rows = mark(rev, 630, 790, 1212, 1000, color=WN)
        self.later(Create(rows), FadeIn(label("Prüfen wie im Chat", rows, side=RIGHT, color=WN)))
        flow = VGroup(box("Anna Huber", 2.8, 0.8, 22), box("[[PERSON_1]]", 3.0, 0.8, 22, stroke=HI), box("Anna Huber", 2.8, 0.8, 22, stroke=OK)).arrange(RIGHT, buff=0.7)
        flow.move_to([0, -2.9, 0])
        arrows = VGroup(arrow(flow[0], flow[1]), arrow(flow[1], flow[2]))
        self.at(3, FadeIn(flow), *[GrowArrow(a) for a in arrows], rt=1.2)
        self.finish()


class S8(Base):
    def construct(self):
        title = txt("Zusammengefasst", 44, weight=BOLD).to_edge(UP, buff=0.8)
        self.at(0, FadeIn(title))
        lines = ["Text übersetzen und verbessern, live", "Dokumente, Scans, Fotos; Audio auf dem Gerät", "Lokal als Standard, Cloud nur mit Prüfung"]
        items = bullets(lines, 32, 0.55).next_to(title, DOWN, buff=0.8)
        for i, item in enumerate(items):
            self.at(i + 1, FadeIn(item, shift=RIGHT))
        self.finish()
