"""mkdoc.py as built (dist/skills/office-create/scripts): the Markdown with design blocks, and the three results.

Run with the Python of the office environment (libs 1.1.0 or newer), after `node build.mjs`:
    <python-env>/venv/bin/python -m unittest test/test_mkdoc.py
`node test/office.e2e.mjs` sets up an environment from the packages and runs this.
"""

from __future__ import annotations

import contextlib
import io
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent.parent / "dist" / "skills" / "office-create" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import mkdoc  # noqa: E402
from docgen.assets import Icons  # noqa: E402
from docgen.parse import Problems, number, parse, split_value  # noqa: E402

SAMPLE = """---
title: Jahresbericht
subtitle: Was 2026 gebracht hat
kicker: Bericht 2026
author: Stabsstelle
date: 30. November 2026
organisation: Beispiel GmbH
---

# Auf einen Blick

> Ein Satz zur Einleitung.

Text mit **fett** und *kursiv*.

- erster Punkt
- zweiter Punkt

::: kpi
14,1 Tsd. | Anfragen | + 26 % | message-square
602 Std. | Zeitersparnis | clock
:::

## Verlauf

::: columns
::: chart bar Anfragen pro Monat
Jän | 1,2
Feb | 1,9
Mär | 2,8
:::
::: next
::: callout tip Kernaussage
Ein Hinweis.
:::
::: end

| Standort | Anteil | Stunden | Status |
|---|---|---|---|
| Innsbruck | 92 % | 1.840 | [ok] im Plan |
| Graz | 74 % | 890 | [warn] Aufholbedarf |
| Klagenfurt | 63 % | 540 | [bad] Maßnahmen |

# Ausblick

::: chart donut Anteile
A | 34
B | 27
C | 39
:::

::: chart line Entwicklung
2024 | 3,8
2025 | 3,9
2026 | 4,2
:::

::: chart hbar Dauer
Ziel | 5 Tage
Ist | 9 Tage
:::

::: cards
Budget | Lizenzen und Schulung. | € 480.000 | wallet
Personal | Zwei Stellen. | 2,0 VZÄ | users
:::

::: timeline
Q4 2026 | Pilot | Abgeschlossen. | done
Q1 2027 | Sprache | Diktat.
Q2 2027 | Anbindung
:::

::: steps
Beschluss im Vorstand | 15. Jänner 2027
Start der Schulungen
:::

::: quote
Ein Satz, den jemand gesagt hat.
-- Name, Rolle
:::

::: banner
10.000 Stunden pro Jahr | Eine Zeile darunter | Ziel 2027 | target
:::
"""


def read(text):
    problems = Problems()
    meta, blocks = parse(text, Icons(), problems)
    return meta, blocks, problems


def run(folder, text, *args):
    source = Path(folder) / "dokument.md"
    source.write_text(text, encoding="utf-8")
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        code = mkdoc.main([str(source), *args])
    return code, out.getvalue(), err.getvalue()


class Numbers(unittest.TestCase):
    def test_german_and_english_notation(self):
        for text, value in (("14,1 Tsd.", 14.1), ("1.840", 1840), ("92 %", 92), ("€ 480.000", 480000), ("1.2", 1.2),
                            ("1.234,5", 1234.5), ("1,234.5", 1234.5), ("3,8", 3.8), ("-4", -4), ("5 Tage", 5)):
            self.assertEqual(number(text), value, text)
        self.assertIsNone(number("keine Zahl"))

    def test_a_value_and_its_unit(self):
        self.assertEqual(split_value("14,1 Tsd."), ("14,1", "Tsd."))
        self.assertEqual(split_value("€ 480.000"), ("€ 480.000", ""))
        self.assertEqual(split_value("6,1 → 4,3"), ("6,1 → 4,3", ""))
        self.assertEqual(split_value("4,3"), ("4,3", ""))
        self.assertEqual(split_value("92 %"), ("92", "%"))


class Reading(unittest.TestCase):
    def test_every_block_of_the_sample(self):
        meta, blocks, problems = read(SAMPLE)
        self.assertEqual((problems.errors, problems.warnings), ([], []))
        self.assertEqual(meta["title"], "Jahresbericht")
        kinds = [b["kind"] for b in blocks]
        for kind in ("h1", "lead", "text", "list", "kpi", "h2", "columns", "table", "chart", "cards", "timeline", "steps", "quote", "banner"):
            self.assertIn(kind, kinds)
        table = next(b for b in blocks if b["kind"] == "table")
        self.assertEqual(table["cols"], ["text", "bar", "num", "text"])
        self.assertEqual(table["rows"][1][3], {"pill": "warn", "text": "Aufholbedarf"})
        _, periods, _ = read("| Zeitraum | Funktion |\n|---|---|\n| 2007 – 2010 | Vorstand |\n| seit 2025 | CFO |\n")
        self.assertEqual(periods[0]["cols"], ["text", "text"], "a span of years is text, not a number")
        kpi = next(b for b in blocks if b["kind"] == "kpi")
        self.assertEqual((kpi["items"][0]["value"], kpi["items"][0]["unit"], kpi["items"][0]["icon"]), ("14,1", "Tsd.", "message-square"))
        self.assertEqual((kpi["items"][1]["delta"], kpi["items"][1]["icon"]), ("", "clock"))
        hbar = next(b for b in blocks if b["kind"] == "chart" and b["style"] == "hbar")
        self.assertEqual((hbar["unit"], hbar["series"][0][1]), ("Tage", [5.0, 9.0]))
        self.assertTrue(next(b for b in blocks if b["kind"] == "timeline")["items"][0]["done"])

    def test_what_small_models_get_wrong(self):
        _, blocks, problems = read("# A\n\n::: callout tip Titel\nText ohne Ende\n\n# B\n\n---\n\n# C\n\nText\n\n---\n")
        self.assertEqual([b["kind"] for b in blocks], ["h1", "callout", "h1", "h1", "text"], "page breaks beside a chapter are dropped")
        self.assertEqual((problems.errors, problems.warnings), ([], []), "closed by itself, no round for it (since 23.12.2026)")
        # the slips every model made: columns closed with ':::', a heading in open columns, a block on its opening line
        _, blocks, problems = read("# A\n\n::: columns\nlinks\n\n::: next\nrechts\n:::\n\n# B\n\n::: banner Titel | Text\n:::\n\n::: columns\neins\n::: next\nzwei\n\n# C\n\nText\n")
        self.assertEqual(problems.errors, [])
        self.assertEqual([b["kind"] for b in blocks], ["h1", "columns", "h1", "banner", "columns", "h1", "text"])
        self.assertEqual([len(b["cols"]) for b in blocks if b["kind"] == "columns"], [2, 2])
        _, blocks, problems = read("# A\n\n::: kpi\n6,1 | Tage | trending-down | hospital\n:::\n")
        self.assertEqual((blocks[1]["items"][0]["delta"], blocks[1]["items"][0]["icon"]), ("", "hospital"), "a second icon name is no text")
        _, _, problems = read("# A\n\n::: kasten\nText\n:::\n")
        self.assertIn("Unknown block", problems.errors[0][1])
        self.assertEqual(problems.errors[0][0], 3)
        _, _, problems = read("# A\n\n::: chart torte Titel\nA | 1\nB | 2\n:::\n")
        self.assertIn("kinds: bar, hbar, line, donut", problems.errors[0][1])
        _, blocks, problems = read("# A\n\n::: kpi\n5 | Wert | kein-symbol-xyz\n:::\n")
        self.assertEqual(blocks[1]["items"][0]["delta"], "kein-symbol-xyz", "an unknown word stays text")


class Building(unittest.TestCase):
    def test_the_three_formats(self):
        with tempfile.TemporaryDirectory() as folder:
            result = Path(folder) / "ergebnis"
            code, out, err = run(folder, SAMPLE, "--to", "docx,pdf", "--out", str(result))
            self.assertEqual((code, err), (0, ""), err)
            # The sample is a report: as slides it is too full, which is said and does not stop the build.
            code, more, err = run(folder, SAMPLE, "--to", "pptx", "--out", str(result))
            self.assertEqual(code, 0, err)
            self.assertEqual(err.count("holds too much"), 2, err)
            self.assertNotIn("error", err)
            out += more
            self.assertEqual(sorted(p.name for p in result.iterdir()), ["dokument.docx", "dokument.pdf", "dokument.pptx"])
            self.assertEqual(out.count("ok: "), 3)

            import docx
            document = docx.Document(str(result / "dokument.docx"))
            headings = [p.text for p in document.paragraphs if p.style.name.startswith("Heading")]
            self.assertEqual(headings, ["Auf einen Blick", "Verlauf", "Ausblick"], "chapters are real headings")
            self.assertIn("PAGE", document.sections[-1].footer._element.xml)

            import pptx
            deck = pptx.Presentation(str(result / "dokument.pptx"))
            self.assertEqual(len(deck.slides), 3, "a title slide and one slide per '#'")
            charts = [s for slide in deck.slides for s in slide.shapes if s.has_chart]
            self.assertEqual(len(charts), 4, "charts are real charts of PowerPoint")

            import pypdf
            pdf = pypdf.PdfReader(str(result / "dokument.pdf"))
            text = "".join(page.extract_text() for page in pdf.pages)
            self.assertIn("Jahresbericht", text)
            self.assertIn("10.000 Stunden pro Jahr", text)

    def test_an_error_writes_nothing(self):
        with tempfile.TemporaryDirectory() as folder:
            code, out, err = run(folder, "# A\n\n::: kasten\nText\n:::\n", "--to", "pdf")
            self.assertEqual((code, out), (2, ""))
            self.assertIn("error line 3: Unknown block", err)
            self.assertEqual([p.name for p in Path(folder).iterdir()], ["dokument.md"])
            code, _, err = run(folder, "# A\n\nText\n")
            self.assertEqual(code, 2)
            self.assertIn("--to", err)

    def test_years_as_names_of_the_series(self):
        """»Monat | 2025 | 2026« is what the skill shows; the years were drawn as values of a month »Monat«."""
        chart = lambda rows: next(b for b in read(f"# A\n\n::: chart line T\n{rows}\n:::\n")[1] if b["kind"] == "chart")
        b = chart("Monat | 2025 | 2026\nQ1 | 28 | 32,4\nQ2 | 29 | 40,9")
        self.assertEqual((b["labels"], [n for n, _ in b["series"]]), (["Q1", "Q2"], ["2025", "2026"]))
        b = chart("Gründung | 1999 | 2004\nUmzug | 2010 | 2012")
        self.assertEqual(b["labels"], ["Gründung", "Umzug"], "years as values stay values")

    def test_the_axis_of_a_powerpoint_line_has_round_steps(self):
        import pptx
        with tempfile.TemporaryDirectory() as folder:
            code, _, err = run(folder, "---\ntitle: T\n---\n\n# A\n\n::: chart line V\nQ1 | 829\nQ2 | 901\nQ3 | 954\nQ4 | 1214\n:::\n", "--to", "pptx")
            self.assertEqual(code, 0, err)
            chart = next(s.chart for s in pptx.Presentation(str(Path(folder) / "dokument.pptx")).slides[1].shapes if s.has_chart)
            axis = chart.value_axis
            self.assertEqual([axis.minimum_scale % axis.major_unit, axis.maximum_scale % axis.major_unit], [0, 0])
            self.assertTrue(axis.minimum_scale <= 829 and axis.maximum_scale >= 1214 and axis.major_unit in (100, 200, 250), axis.major_unit)

    def test_a_curve_never_swings_beyond_the_values(self):
        import re
        from docgen.assets import monotone
        ys = [10, 10, 80, 20, 20, 90, 5]
        p = [(float(a), float(b)) for a, b in re.findall(r"(-?[\d.]+) (-?[\d.]+)", monotone([(k * 30, y) for k, y in enumerate(ys)]))]
        for k in range(len(ys) - 1):
            low, high = sorted(ys[k:k + 2])
            self.assertTrue(all(low - 0.1 <= y <= high + 0.1 for _, y in p[3 * k:3 * k + 4]))

    def test_a_theme_colours_the_document(self):
        with tempfile.TemporaryDirectory() as folder:
            code, _, err = run(folder, SAMPLE.replace("organisation: Beispiel GmbH", "organisation: Beispiel GmbH\ntheme: bordeaux"), "--to", "docx")
            self.assertEqual((code, err), (0, ""))
            with zipfile.ZipFile(Path(folder) / "dokument.docx") as archive:
                xml = archive.read("word/document.xml").decode("utf-8")
            self.assertIn("4A1528", xml)
            self.assertNotIn("123A54", xml)
            code, _, err = run(folder, SAMPLE, "--to", "docx", "--theme", "gibtesnicht")
            self.assertEqual(code, 0)
            self.assertIn("No theme 'gibtesnicht'", err)

    def test_second_level_headings_as_slides(self):
        text = "---\ntitle: Deck\n---\n\n# Deck\n\n## Eins\n\n- a\n- b\n\n## Zwei\n\n::: callout tip T\nText\n:::\n\n## Danke\n"
        with tempfile.TemporaryDirectory() as folder:
            code, _, err = run(folder, text, "--to", "pptx")
            self.assertEqual((code, err), (0, ""))
            import pptx
            self.assertEqual(len(pptx.Presentation(str(Path(folder) / "dokument.pptx")).slides), 4, "title, two slides, a closing section slide")

    def test_slides_say_when_they_hold_too_much(self):
        many = "# Zu viel\n\n" + "\n\n".join(f"::: callout info Punkt {n}\nEin Satz mit etwas Text, der Platz braucht.\n:::" for n in range(9)) + "\n"
        with tempfile.TemporaryDirectory() as folder:
            code, _, err = run(folder, many, "--to", "pptx")
            self.assertEqual(code, 0)
            self.assertIn("holds too much", err)


if __name__ == "__main__":
    unittest.main()
