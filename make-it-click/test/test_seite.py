"""scripts/seite.py: the example builds, formulas agree with the browser's, errors name the place."""
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "skills" / "make-it-click" / "scripts" / "seite.py"
sys.path.insert(0, str(SCRIPT.parent))
import seite as S  # noqa: E402


class Seite(unittest.TestCase):
    def test_example_and_the_guide(self):
        guide = (SCRIPT.parents[1] / "references" / "html-explainers.md").read_text(encoding="utf-8")
        for d in (S.EXAMPLE, json.loads(guide.split("```json\n")[1].split("```")[0])):
            page, results = S.build(json.loads(json.dumps(d)), Path("."))
            self.assertEqual(results, [("Rate pro Monat", "1.211,96 €"), ("Zinsen insgesamt", "90.871 €")])
            self.assertNotIn("http", page.replace("http://www.w3.org/2000/svg", ""), "nothing is loaded from outside")

    def test_formulas(self):
        v = {"a": 2.0, "b": 10.0}
        for text, want in (("a+b*2", 22), ("-a^2", -4), ("(a+b)/4", 3), ("if(a>b, 1, 0)", 0), ("round(b/3, 2)", 3.33), ("pmt(0, 10, 1000)", 100), ("restschuld(4, 240, 200000, 240)", 0), ("pow(a,3)", 8), ("max(a,b,3)", 10)):
            self.assertAlmostEqual(S.value(S.parse(text, v), v), want, 6, text)

    def test_errors_in_one_line_and_text_is_no_html(self):
        page = S.build({"titel": "<script>alert(1)</script>", "abschnitte": [{"titel": "a", "text": "<img src=x onerror=1>"}]}, Path("."))[0]
        self.assertNotIn("<script>alert", page)
        self.assertNotIn("<img", page)
        slider = {"id": "n", "min": 0, "max": 5, "wert": 2}
        with tempfile.TemporaryDirectory() as t:
            for d, want in (({}, "titel"), ({"titel": "x", "regler": [slider], "ergebnisse": [{"id": "r", "formel": "1/n"}]}, "auf 0 steht"), ({"titel": "x", "ergebnisse": [{"id": "r", "formel": "foo*2"}]}, '"foo"'),
                            ({"titel": "x", "regler": [slider], "diagramme": [{"x": "n", "reihen": ["weg"]}]}, '"weg"'), ({"titel": "x", "farbe": 1}, '"farbe"'), ({"titel": "x", "regler": [{**slider, "wert": 9}]}, "min < max")):
                f = Path(t) / "s.json"
                f.write_text(json.dumps(d), encoding="utf-8")
                r = subprocess.run([sys.executable, str(SCRIPT), str(f)], capture_output=True, text=True, encoding="utf-8")
                self.assertEqual((r.returncode, len(r.stderr.strip().splitlines())), (1, 1), r.stderr)
                self.assertIn(want, r.stderr)


if __name__ == "__main__":
    unittest.main()
