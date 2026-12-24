# Step 3: Interactive HTML page

You write **one JSON file** with the content; a program builds the page: layout, sliders, calculation, charts,
dark mode, phones. Never write HTML, CSS or JavaScript yourself.

1. Write the JSON with `write` (helper folder), e.g. `kredit-erklaert.json`.
2. Run `__PYTHON__ __SCRIPTS__/seite.py kredit-erklaert.json --out "<folder for results>"`.
3. `ok: <path>` means done and checked, also at both ends of every slider. The results for the opening values stand
   below it: take figures for your answer from there. Tell the user the path and stop – no screenshots, no browser,
   no test scripts, no polishing. `error: …` names the place in the JSON: correct it and run again.

This page describes the whole format: do not read the program. The topic itself is enough for an explanation: read files only when the user names them.

```json
{"titel": "Was kostet ein Kredit wirklich?",
 "antwort": "Eine längere Laufzeit senkt die Rate, erhöht aber die Zinsen, die Sie insgesamt zahlen.",
 "regler": [
  {"id": "betrag", "label": "Kreditbetrag", "min": 50000, "max": 500000, "schritt": 10000, "wert": 200000, "format": "eur0"},
  {"id": "zins", "label": "Zinssatz pro Jahr", "min": 1, "max": 8, "schritt": 0.1, "wert": 4, "format": "prozent"},
  {"id": "jahre", "label": "Laufzeit", "min": 5, "max": 35, "schritt": 1, "wert": 20, "format": "jahre"}],
 "ergebnisse": [
  {"id": "rate", "label": "Rate pro Monat", "formel": "pmt(zins, jahre*12, betrag)", "format": "eur"},
  {"id": "gesamt", "label": "Zinsen insgesamt", "formel": "rate*jahre*12 - betrag", "format": "eur0", "hinweis": "über die ganze Laufzeit"}],
 "diagramme": [{"titel": "Rate und Laufzeit", "x": "jahre", "reihen": ["rate"]}, {"titel": "Zinsen und Laufzeit", "x": "jahre", "reihen": ["gesamt"]}],
 "faelle": [{"titel": "Kurz", "werte": {"jahre": 10}, "text": "Hohe Rate, wenig Zinsen."}, {"titel": "Lang", "werte": {"jahre": 30}, "text": "Niedrige Rate, viele Zinsen."}],
 "abschnitte": [
  {"titel": "Warum ist das so?", "text": "Zinsen zahlen Sie auf den Betrag, der noch offen ist.", "offen": true},
  {"titel": "So gehen Sie im Gespräch vor", "schritte": [["Rate klären", "Was kann der Kunde im Monat zahlen?"], ["Laufzeit wählen", "Die kürzeste, die zur Rate passt."]]},
  {"titel": "Begriffe", "tabelle": [["Begriff", "Bedeutung"], ["Annuität", "Gleich hohe Rate aus Zinsen und Tilgung"]]}],
 "quiz": [{"frage": "Was passiert, wenn die Laufzeit steigt?", "antworten": ["Die Rate sinkt", "Die Rate steigt"], "richtig": 0, "erklaerung": "Der Betrag verteilt sich auf mehr Monate."}],
 "merken": ["Kürzer ist insgesamt günstiger.", "Die Rate muss zum Haushalt passen."],
 "quelle": "Eigene Rechnung, gleich hohe Monatsraten."}
```

- Every part is optional except `titel`; a page about a process has no `regler`, only `abschnitte` (and a `quiz`).
- `antwort`: the main point in one sentence. Two or three `regler`, two to four `ergebnisse`, one or two `diagramme`,
  two to four `faelle`, three to five `merken`: more hides the point.
- `formel`: the ids of sliders and of results above it, `+ - * / ^ ( )`, comparisons, `pmt(percent per year, months, amount)`,
  `restschuld(percent per year, months, amount, after months)`, `if(a>b, x, y)`, min, max, round, abs, sqrt, ln, exp.
  A percent slider holds 4 for 4 %: divide by 100 in your own formulas.
- `diagramme`: `x` is a slider, `reihen` one to three results of the same format.
- Formats: `eur`, `eur0`, `prozent`, `zahl`, `zahl1`, `zahl2`, `jahre`, `monate`.
- `abschnitte`: `text` (with **bold** and `- ` lists), `schritte`, `tabelle` or `bild` (an .svg made with skill infografik).

All text follows the rules in `ste-writing.md`.
