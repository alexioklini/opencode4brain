"""Tests for ansichten.py (cd ansichten && python3 -m unittest discover -s test): the cases in test/boards (as
board.test.mjs reads them), plus the PII placeholders (pii.json)."""

import importlib.util
import json
import math
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
BOARDS = HERE / "boards"
SCRIPT = HERE.parent / "skills" / "brain-ansichten" / "scripts" / "ansichten.py"

spec = importlib.util.spec_from_file_location("ansichten", SCRIPT)
A = importlib.util.module_from_spec(spec)
spec.loader.exec_module(A)


def keys(problems):
    return sorted(p.code + (" " + p.at if p.at else "") for p in problems)


def load(name):
    """A case file read as Go reads it: numbers keep their text."""
    return A.decode_board_json((BOARDS / name).read_bytes())


def page_bytes(board):
    """A case's page: a text is the page itself (broken JSON), an object its JSON."""
    if isinstance(board, str):
        return board.encode("utf-8")
    return A.go_marshal(board).encode("utf-8")


def run(*args, stdin=None):
    return subprocess.run([sys.executable, str(SCRIPT), *args], input=stdin, capture_output=True,
                          env={**os.environ, "PYTHONUTF8": "1"})


class ValidPages(unittest.TestCase):
    def test_real_answers_are_valid(self):
        files = sorted((BOARDS / "valid").glob("*.json"))
        self.assertGreaterEqual(len(files), 20)
        for f in files:
            info, problems = A.check_board(f.read_bytes())
            self.assertEqual(keys(problems), [], f.name)
            self.assertGreater(info.blocks, 0, f.name)

    def test_preview_page_is_valid(self):
        _, problems = A.check_board((BOARDS / "preview-all.json").read_bytes())
        self.assertEqual(keys(problems), [])


class Mistakes(unittest.TestCase):
    def check_cases(self, cases):
        for case in cases:
            with self.subTest(case["name"]):
                _, problems = A.check_board(page_bytes(case["board"]))
                self.assertEqual(keys(problems), sorted(case["want"]))

    def test_invalid_cases(self):
        cases = load("invalid.json")
        self.assertGreaterEqual(len(cases), 44)
        self.check_cases(cases)

    def test_pii_placeholders_in_pages(self):
        self.check_cases(load("pii.json")["pages"])

    def test_placeholder_detail_names_them(self):
        _, problems = A.check_board(b'{"board":1,"title":"[[PERSON_1]] und [[IBAN_2v3]]","layout":[{"type":"text","text":"x"}]}')
        self.assertEqual([str(p) for p in problems], ["pii-placeholder [[PERSON_1]], [[IBAN_2v3]] (title)"])

    def test_too_large(self):
        big = b'{"board":1,"title":"T","layout":[{"type":"text","text":"' + b"x" * (65 << 10) + b'"}]}'
        self.assertEqual(keys(A.check_board(big)[1]), ["too-large"])
        bigger = b" " * (201 << 10)
        self.assertEqual(keys(A.check_board(bigger)[1]), ["too-large"])


class DataFile(unittest.TestCase):
    def check_spec(self, spec):
        info, problems = A.check_board(page_bytes(spec["board"]))
        self.assertEqual(keys(problems), [])
        for case in spec["cases"]:
            with self.subTest(case["name"]):
                got = keys(A.check_board_data(info, page_bytes(case["data"])))
                self.assertEqual(got, sorted(case["want"]))
        return info

    def test_data_cases(self):
        info = self.check_spec(load("data.json"))
        big = '{"kunden": [' + '{"name":"A"},' * A.BOARD_MAX_ROWS + '{"name":"B"}]}'
        got = keys(A.check_board_data(info, big.encode()))
        self.assertEqual(len(got), 1)
        self.assertTrue(got[0].startswith("too-many-rows"), got)

    def test_pii_placeholders_in_data(self):
        self.check_spec(load("pii.json")["data"])


class Expressions(unittest.TestCase):
    def test_same_results_as_go_and_board_js(self):
        spec = json.loads((BOARDS / "expressions.json").read_text("utf-8"))
        c = A.Checker()
        for ds, rows in spec["rows"].items():
            c.info.datasets[ds] = {col: "text" for r in rows for col in r}
        for ident in spec["inputs"]:
            c.ids[ident] = "test"
        env = A.Env(spec["rows"], spec["inputs"])
        for case in spec["cases"]:
            with self.subTest(case["expr"]):
                e = A.parse_expr(case["expr"])
                c.problems = []
                c.check_expr(e, "", "x")
                self.assertEqual(keys(c.problems), [])
                got, want = A.eval_expr(e, env), case["want"]
                if isinstance(want, (int, float)) and not isinstance(want, bool):
                    self.assertIsInstance(got, float)
                    self.assertLess(abs(got - want), 1e-9 * max(1, abs(want)))
                else:
                    self.assertEqual(type(got), type(want))
                    self.assertEqual(got, want)

    def test_rounding_and_text(self):
        self.assertEqual(A.round_half_away(2.5, 0), 3)
        self.assertEqual(A.round_half_away(-2.5, 0), -3)
        self.assertEqual(A.round_half_away(1.005, 2), 1.01)
        self.assertEqual(A.expr_text(1e21), "1000000000000000000000")
        self.assertEqual(A.expr_text(0.5), "0.5")
        self.assertEqual(A.expr_text(-0.0), "-0")
        # strconv.ParseFloat: underscores only between digits, hex floats need p, no +nan
        self.assertEqual(A.go_parse_float("1_0"), (10.0, True))
        self.assertEqual(A.go_parse_float("1__0"), (0.0, False))
        self.assertEqual(A.go_parse_float("0x1p4"), (16.0, True))
        self.assertEqual(A.go_parse_float("0x10"), (0.0, False))
        self.assertEqual(A.go_parse_float("+nan"), (0.0, False))
        self.assertEqual(A.go_pow(1 + 2.5 / 1200, -60), 0.8826116591499363)  # Go; the C library gives …376
        self.assertTrue(math.isinf(A.go_parse_float("1e400")[0]) and not A.go_parse_float("1e400")[1])


class Schema(unittest.TestCase):
    def test_names_every_block_and_example_is_valid(self):
        schema = A.board_schema()
        for b in A.BOARD_BLOCKS:
            self.assertIn("\n- " + b["name"] + ": ", schema)
        _, problems = A.check_board(A.extract_board(A.BOARD_EXAMPLE.encode()))
        self.assertEqual(keys(problems), [])

    def test_schema_command(self):
        r = run("schema")
        self.assertEqual(r.returncode, 0)
        self.assertIn("## Bausteine", r.stdout.decode())


class CommandLine(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)

    def write(self, name, text):
        path = Path(self.dir.name) / name
        path.write_text(text, "utf-8")
        return str(path)

    def test_reply_with_block_is_valid(self):
        f = self.write("antwort.md", "Hier die Übersicht:\n\n" + A.BOARD_EXAMPLE + "\n\nSoll ich noch etwas ergänzen?")
        r = run("check", f)
        self.assertEqual(r.returncode, 0, r.stdout)
        self.assertEqual(json.loads(r.stdout), {"ok": True, "blocks": 6})

    def test_problems_as_in_go(self):
        page = self.write("b.json", '{"board":1,"title":"T","data":{"a":{"columns":{"x":"number"}}},"layout":[{"type":"kpi","label":"K","value":"sum(a.y)"}]}')
        r = run("check", page)
        self.assertEqual(r.returncode, 1)
        self.assertIn("unknown-column a.y (layout[0].value)", r.stdout.decode())
        self.assertEqual(json.loads(r.stdout)["ok"], False)

    def test_chart_of_ones(self):
        def check(chart, rows):
            page = self.write("b.json", json.dumps({"board": 1, "title": "T", "data": {"a": {"columns": {"m": "text", "umsatz": "money"}, "rows": rows}},
                                                    "layout": [{"type": "chart", "kind": "bar", "title": "Umsatz", **chart}]}))
            return run("check", page)
        once = [{"m": "Jan", "umsatz": 5}, {"m": "Feb", "umsatz": 7}]
        for x in ("a.m", "m"):
            r = check({"x": x}, once)
            self.assertEqual(r.returncode, 1)
            self.assertIn("chart.y (Spalte mit Zahlen: umsatz)", r.stdout.decode())
        self.assertEqual(check({"x": "a.m", "y": "umsatz"}, once).returncode, 0)
        self.assertEqual(check({"x": "a.m", "agg": "count"}, once).returncode, 0)
        self.assertEqual(check({"x": "a.m"}, once + [{"m": "Jan", "umsatz": 1}]).returncode, 0)

    def test_data_file(self):
        page = self.write("b.json", '{"board":1,"title":"T","data":{"a":{"columns":{"x":"number"}}},"layout":[{"type":"kpi","label":"K","value":"sum(a.x)"}]}')
        data = self.write("d.json", '{"a":[{"x":"eins"}]}')
        r = run("check", page, "--data", data)
        self.assertEqual(r.returncode, 1)
        self.assertIn("bad-value a.x=eins", r.stdout.decode())
        r = run("check-data", page, data, "--json")
        self.assertEqual(r.returncode, 1)
        out = json.loads(r.stdout)
        self.assertEqual(out["problems"], [{"code": "bad-value", "detail": "a.x=eins; erwartet Zahl", "at": "a[0]"}])
        good = self.write("ok.json", '{"a":[{"x":1}]}')
        r = run("check-data", page, good, "--json")
        self.assertEqual((r.returncode, json.loads(r.stdout)["ok"]), (0, True))

    def test_mail_and_termin_columns(self):
        page = self.write("m.json", '{"board":1,"title":"T","data":{"m":{"columns":{"b":"text","mail":"mail","t":"termin"},'
                                    '"rows":[{"b":"x","mail":"a1.QXJiZWl0","t":"6C1E:AB/CD@x.de"},{"b":"y","mail":"00AF12","t":null}]}},'
                                    '"layout":[{"type":"table","data":"m"}]}')
        self.assertEqual(run("check", page).returncode, 0)
        bad = self.write("m2.json", '{"board":1,"title":"T","data":{"m":{"columns":{"mail":"mail"},"rows":[{"mail":"<b>x</b>"}]}},'
                                    '"layout":[{"type":"table","data":"m"}]}')
        r = run("check", bad)
        self.assertEqual(r.returncode, 1)
        self.assertIn("erwartet id aus mail suchen", r.stdout.decode())

    def test_eval(self):
        page = self.write("b.json", '{"board":1,"title":"T","data":{"a":{"columns":{"x":"number","s":"text"}},'
                                    '"k":{"columns":{"n":"number"},"rows":[{"n":4},{"n":6}]}},'
                                    '"layout":[{"type":"kpi","label":"K","value":"sum(a.x)"}]}')
        data = self.write("d.json", '{"a":[{"x":1.5,"s":"o"},{"x":2,"s":"z"},{"x":3,"s":"o"}]}')
        cases = [("sum(a.x)", 6.5), ("count(a, s = 'o')", 2.0), ("avg(k.n) + 1", 6.0), ("count(a) > 2", True),
                 ("sum(a.x) / 0", None), ("$zins", None)]
        for expr, want in cases:
            with self.subTest(expr):
                r = run("eval", page, data, expr, "--json")
                self.assertEqual(r.returncode, 0, r.stdout)
                self.assertEqual(json.loads(r.stdout), {"ok": True, "value": want})
        r = run("eval", page, data, "sum(a.x)")
        self.assertEqual(r.stdout.decode().strip(), "6.5")
        for expr in ("sum(a.y)", "sum(", "nix(a)"):
            with self.subTest(expr):
                r = run("eval", page, data, expr, "--json")
                self.assertEqual(r.returncode, 2)
                self.assertEqual(json.loads(r.stdout)["ok"], False)
        bad = self.write("bad.json", '{"a":[{"x":"eins"}]}')
        r = run("eval", page, bad, "sum(a.x)", "--json")
        self.assertEqual((r.returncode, json.loads(r.stdout)["ok"]), (2, False))
        self.assertEqual(run("eval", page, data).returncode, 2)

    def test_json_from_stdin(self):
        r = run("check", "-", "--json", stdin=('{"board":1,"title":"[[PERSON_1]]","data":{"a":{"columns":{"x":"number"}}},'
                                                 '"layout":[{"type":"kpi","label":"K","value":"sum(a.x)"}]}').encode())
        self.assertEqual(r.returncode, 1)
        out = json.loads(r.stdout)
        self.assertEqual(out["ok"], False)
        self.assertEqual(out["problems"], [{"code": "pii-placeholder", "detail": "[[PERSON_1]]", "at": "title"}])
        self.assertEqual(out["info"], {"datasets": {"a": {"x": "number"}}, "inline": [], "blocks": 1, "types": ["kpi"]})

    def test_unreadable_file_and_usage(self):
        r = run("check", str(Path(self.dir.name) / "fehlt.json"), "--json")
        self.assertEqual(r.returncode, 2)
        self.assertEqual(json.loads(r.stdout)["ok"], False)
        self.assertIn("error", json.loads(r.stdout))
        self.assertEqual(run().returncode, 2)
        self.assertEqual(run("check").returncode, 2)


if __name__ == "__main__":
    unittest.main()
