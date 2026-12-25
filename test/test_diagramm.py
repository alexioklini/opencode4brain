"""diagramm.py of the skill infografik: a short list in, an SVG with a computed layout out."""
import json
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1] / "skills" / "infografik" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import diagramm as D  # noqa: E402

HARD = {"titel": "Workflow", "knoten": [{"id": str(i), "text": f"Zustand {i}"} for i in range(1, 10)],
        "pfeile": [p.split("-") for p in "1-2,2-3,2-4,3-5,4-5,5-6,6-7,6-2,7-8,8-9,7-3,5-1,4-9,3-9".split(",")]}


def boxes(svg):
    return [tuple(float(x) for x in m) for m in re.findall(r'<rect x="([\d.-]+)" y="([\d.-]+)" width="([\d.]+)" height="([\d.]+)" rx="[\d.]+" fill="#(?:e4eef9|ffffff|123a54|0f8b8d)"', svg.split('id="legende"')[0])]


class Diagramm(unittest.TestCase):
    def test_the_task_models_ran_in_circles_with(self):
        for way in ("", "rechts", "unten"):
            svg, notes, n, m = D.draw({**HARD, "richtung": way})
            self.assertEqual((n, m, notes), (9, 14, []))
            b = boxes(svg)
            self.assertEqual(len(b), 9)
            for i, (x, y, w, h) in enumerate(b):
                for X, Y, W, H in b[i + 1:]:
                    self.assertFalse(x < X + W and X < x + w and y < Y + H and Y < y + h, "boxes overlap")
            self.assertEqual(svg.count("marker-end"), 14)

    def test_examples_and_lenient_input(self):
        for name, e in D.EXAMPLES.items():
            self.assertIn(e["titel"], D.draw(e)[0], name)
        svg, notes, n, m = D.draw({"nodes": ["A & B", {"label": "C", "type": "end"}], "edges": [{"from": "a & b", "to": "C"}, ["C", "C", "wartet"], ["C", "Neu"]]})
        self.assertEqual((n, m), (3, 3))
        self.assertIn("A &amp; B", svg)
        self.assertEqual(len(notes), 1)

    def test_names_cannot_leave_the_picture(self):
        svg = D.draw({"titel": '"><script>', "knoten": ["<image href='x'/>", "Donaudampfschifffahrtsgesellschaftskapitänsmütze" * 3]})[0]
        self.assertNotIn("<script", svg)
        self.assertNotIn("<image", svg)

    def test_errors_in_one_line(self):
        with tempfile.TemporaryDirectory() as t:
            f = Path(t) / "x.json"
            for text, want in (("{\"a", "no valid JSON"), ("{", "no boxes"), ("{}", "no boxes"), ('{"knoten":["A"],"pfeile":["A"]}', "an arrow must be"), (json.dumps({"knoten": [str(i) for i in range(61)]}), "too many")):
                f.write_text(text, encoding="utf-8")
                r = subprocess.run([sys.executable, str(SCRIPTS / "diagramm.py"), str(f)], capture_output=True, text=True, encoding="utf-8")
                self.assertEqual(r.returncode, 1)
                self.assertIn(want, r.stderr)
                self.assertEqual(len(r.stderr.strip().splitlines()), 1)

    def test_never_into_the_hidden_helper_folder(self):
        with tempfile.TemporaryDirectory() as t:
            chat = Path(t).resolve()
            work = chat / ".opencode" / "work" / "ses"
            work.mkdir(parents=True)
            (work / "p.json").write_text('{"knoten": ["A", "B"], "pfeile": [["A", "B"]]}', encoding="utf-8")
            run = lambda *a: subprocess.run([sys.executable, str(SCRIPTS / "diagramm.py"), str(work / "p.json"), *a], capture_output=True, text=True, encoding="utf-8", cwd=t)
            run()
            self.assertTrue((chat / "p.svg").exists())
            (chat / "Ergebnisse").mkdir()
            run()
            self.assertTrue((chat / "Ergebnisse" / "p.svg").exists())
            run("--out", str(chat / "Neu"))
            self.assertTrue((chat / "Neu" / "p.svg").exists())

    def test_the_same_list_gives_the_same_picture(self):
        self.assertEqual(D.draw(HARD)[0], D.draw(json.loads(json.dumps(HARD)))[0])

    def test_render_takes_a_folder_like_diagramm(self):
        with tempfile.TemporaryDirectory() as d:
            d = Path(d)
            (d / "b.svg").write_text('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 90 60"><rect width="80" height="40" fill="#357"/></svg>', "utf-8")
            (d / "da").mkdir()
            for out, png in (("da", "da/b.png"), ("neu", "neu/b.png"), ("x.png", "x.png")):
                r = subprocess.run([sys.executable, str(Path(D.__file__).with_name("render.py")), str(d / "b.svg"), "--out", str(d / out)], capture_output=True, text=True)
                self.assertEqual(r.returncode, 0, r.stderr)
                self.assertTrue((d / png).is_file(), out)


if __name__ == "__main__":
    unittest.main()
