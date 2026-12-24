---
name: excel
description: Create, analyse, compare and change Excel files (.xlsx, also from .csv); also for figures out of a table for a report, slides or a dashboard – tables, evaluations by group, comparison of two lists, loan and business plans, scenarios, charts. Use it BEFORE writing Python for a spreadsheet and before reading one with office-files. Trigger on "Excel", "Tabelle als Datei", "Tilgungsplan", "Planrechnung", "werte die Liste aus", "vergleiche die Listen", "ergänze eine Spalte", "Summenzeile".
---

# Excel

## Questions about a table: one step

A question, a report, slides or a dashboard about an Excel or CSV file needs no workbook and no script of your own:

`__PYTHON__ __EXCEL__ --analyse "<file.xlsx>"` – or with an older version of the same list to compare: `--analyse "<new.xlsx>" "<old.xlsx>"`

It works out sums, shares and weighted averages per group, the ten largest, due dates per year and quarter with the single items of this and the next year, a cross table and – with two files – what is new, gone and changed. `read` the one file it names: all figures for your answer stand there. `--wenn "[Rating]>=4"` (repeatable, formulas as below) adds the rows that meet a condition with their number and sum – give all you need in the first call. `--betrag "<column>"` if another column than the main amount counts, `--schluessel "<column>"` for the key of the comparison. Build a workbook only if the user wants an Excel file, or for a figure that is not there.

## A workbook

You describe the workbook in **one short JSON file**; a program places the cells, writes every formula, works it out, styles the sheets and draws the charts. Never write Python for it, never `pip install`.

1. The user names a file: get its columns first (structure only, no contents), several files in one command:
   `__PYTHON__ __EXCEL__ --info "<file.xlsx>"`
   Do not read the whole file and do not convert it.
2. Write the JSON with `write` (helper folder of the system note "Files in this chat", e.g. `plan.json`).
3. Run with the `shell` tool: `__PYTHON__ __EXCEL__ plan.json --out "<folder for results>"`. Without the system note leave `--out` away. The folder is created. Relative names of source files count from the working directory; full paths always work.
4. `ok: <path>` means done and checked: every formula was worked out, no reference is wrong. The results stand below it. **Take the figures of your answer from there, never from your head**, name the path as printed, and stop: no second look with Python, no doc2md, no pictures. If you need the rows of a table with text (names, the largest group), `read` the file it names under `Werte`.
   `error: …` means nothing was written: correct that place in the JSON (`edit`) and run again.

This page describes everything; do not read the program. 

If `__PYTHON__` does not exist or does not start, read `__STATUS__`, tell the user what it says and stop.

## Formulas

Excel functions in English with commas and decimal points. **Never cell addresses** – name things; the program turns names into cells:

| Write | Means |
|---|---|
| `betrag` | an input or result by its short name |
| `[Rate]` | column Rate, same row |
| `VOR[Restschuld;betrag]` | column Restschuld, row before; in the first row `betrag` |
| `Plan[Zinsen]` | the whole column Zinsen of the table Plan |
| `Basis[Ergebnis;2030]` | one cell: the row whose first column is 2030 (`;Summe` = total row; `;[Jahr]` = the value of this row) |
| `NR` | number of the row: 1, 2, 3 … |
| `'offen'` | a text, in single quotes |

Functions: SUM AVERAGE MIN MAX COUNT COUNTA COUNTIF(S) SUMIF(S) AVERAGEIF(S) MAXIFS MINIFS MEDIAN RANK LARGE SMALL SUMPRODUCT, IF IFERROR AND OR NOT, ROUND ROUNDUP ROUNDDOWN INT MOD ABS, PMT IPMT PPMT PV FV NPER RATE NPV IRR, XLOOKUP(value,column,column,missing) INDEX MATCH, DATE YEAR MONTH DAY EDATE EOMONTH TODAY DAYS, LEFT RIGHT MID LEN TRIM CONCAT and `&`.

Formats: `eur` `eur0` (no cents) `prozent` (0.036 or "3,6 %") `prozent0` `zahl` `zahl2` `jahr` `datum` `monat` `text`. Dates as "2027-01-15".

## A sheet

`{"name", "titel"?, "eingaben"?, "ergebnisse"?, "tabelle"? or "tabellen"? [each with "name"], "diagramm"? or "diagramme"?, "hinweis"?}`

- `eingaben` (yellow, for the user to change) and `ergebnisse`: rows `[label, value or "=formula", format, short name]`. A short name counts for the whole file: use each once.
- A table is called like its sheet unless it has a `name`. Its rows come from exactly ONE of:
  `daten` (typed rows) · `aus` (a file, or another table by name) · `je` (`"Daten[Branche]"`: one row per different value) · `kreuz` (cross table, below) · `zeilen` (a number or formula, e.g. `"=jahre*12"`)
- `spalten`: `[title, "=formula", format]`; without a formula for typed `daten`. With `aus` all columns of the source come along; list only additional ones (`nur`: [titles] takes a selection). Several files below each other: `"aus": ["jan.xlsx", "feb.xlsx"]`; all sheets of a file: `"blatt": "*"`; both add a column `Quelle`.
- Further, all optional: `wenn` (condition, keeps only these rows), `sortiert` (`"-Summe"` = largest first), `hoechstens` (number of rows), `summe` ([titles], or `["Quote", "=SUM([A])/SUM([B])"]`; in it `[A]` is the whole column), `hervorheben` ([{"wenn": "[Rating]=5", "farbe": "rot|gelb|gruen|blau|grau"}]), `quer` (true: the rows run to the right, for years side by side).
- `diagramm`: `art` saeule, gestapelt, balken, linie, flaeche, kreis; `titel`; `x` and `y` ([titles]); `aus` (table, if not the first on the sheet).

## Examples – take the nearest and change it

Loan plan:

```json
{"datei": "tilgungsplan.xlsx", "blaetter": [
 {"name": "Plan", "titel": "Tilgungsplan",
  "eingaben": [["Kreditbetrag", 200000, "eur", "betrag"], ["Zinssatz p.a.", "4,1 %", "prozent", "zins"], ["Laufzeit in Jahren", 20, "zahl", "jahre"]],
  "ergebnisse": [["Monatsrate", "=-PMT(zins/12,jahre*12,betrag)", "eur", "rate"], ["Zinsen gesamt", "=SUM(Plan[Zinsen])", "eur"]],
  "tabelle": {"zeilen": "=jahre*12", "spalten": [["Monat", "=NR"], ["Jahr", "=ROUNDUP([Monat]/12,0)"], ["Rate", "=rate", "eur"],
   ["Zinsen", "=VOR[Restschuld;betrag]*zins/12", "eur"], ["Tilgung", "=[Rate]-[Zinsen]", "eur"], ["Restschuld", "=VOR[Restschuld;betrag]-[Tilgung]", "eur"]]}},
 {"name": "Jahre", "tabelle": {"zeilen": "=jahre", "spalten": [["Jahr", "=NR"], ["Zinsen", "=SUMIF(Plan[Jahr],[Jahr],Plan[Zinsen])", "eur"], ["Tilgung", "=SUMIF(Plan[Jahr],[Jahr],Plan[Tilgung])", "eur"]], "summe": ["Zinsen", "Tilgung"]},
  "diagramm": {"art": "gestapelt", "titel": "Zinsen und Tilgung je Jahr", "x": "Jahr", "y": ["Zinsen", "Tilgung"]}}]}
```

Say that the number of rows stays when the term is changed later in Excel; another term needs a new file.

Evaluate a file by group:

```json
{"datei": "auswertung.xlsx", "blaetter": [
 {"name": "Übersicht", "titel": "Verträge nach Region", "ergebnisse": [["Verträge", "=COUNTA(Daten[Vertragsnr])", "zahl"], ["Volumen", "=SUM(Daten[Volumen])", "eur0"]],
  "tabelle": {"name": "Regionen", "je": "Daten[Region]", "sortiert": "-Volumen", "summe": ["Anzahl", "Volumen", "Anteil"], "spalten": [
   ["Anzahl", "=COUNTIF(Daten[Region],[Region])", "zahl"], ["Volumen", "=SUMIF(Daten[Region],[Region],Daten[Volumen])", "eur0"], ["Anteil", "=[Volumen]/SUM(Daten[Volumen])", "prozent"]]},
  "diagramm": {"art": "balken", "titel": "Volumen je Region", "x": "Region", "y": ["Volumen"]}},
 {"name": "Daten", "tabelle": {"aus": "vertraege.xlsx"}}]}
```

Cross table, columns and sums come by themselves: `"tabelle": {"kreuz": {"aus": "Daten", "zeilen": "Region", "spalten": "Jahr", "wert": "Volumen", "teiler": 1000}, "hervorheben": [{"wenn": ">6000", "farbe": "gelb"}]}` (without `wert` it counts; `teiler` for thousands). A weighted sum or average over the raw rows: give Daten an additional column (`"spalten": [["Gewichtet", "=[Volumen]*[Quote]", "eur"]]`) and sum that with SUMIF.

Compare two files by their key:

```json
{"datei": "abgleich.xlsx", "blaetter": [
 {"name": "Zusammenfassung", "ergebnisse": [["Neu", "=COUNTA(Neu[Nr])"], ["Entfallen", "=COUNTA(Entfallen[Nr])"], ["Geändert", "=COUNTA(Geändert[Nr])"]]},
 {"name": "Neu", "tabelle": {"aus": "Aktuell", "wenn": "COUNTIF(Vorher[Nr],[Nr])=0"}},
 {"name": "Entfallen", "tabelle": {"aus": "Vorher", "wenn": "COUNTIF(Aktuell[Nr],[Nr])=0"}},
 {"name": "Geändert", "tabelle": {"aus": "Aktuell", "nur": ["Nr", "Name", "Betrag"], "wenn": "AND(COUNTIF(Vorher[Nr],[Nr])>0,[Differenz]<>0)", "summe": ["Differenz"], "spalten": [
  ["Betrag vorher", "=XLOOKUP([Nr],Vorher[Nr],Vorher[Betrag],0)", "eur"], ["Differenz", "=[Betrag]-[Betrag vorher]", "eur"]]}},
 {"name": "Aktuell", "tabelle": {"aus": "liste_neu.xlsx"}}, {"name": "Vorher", "tabelle": {"aus": "liste_alt.xlsx"}}]}
```

Plan over years, years side by side; one such sheet per scenario, each with its own growth. Cost-income ratio of a bank: (staff + other operating costs) / income, without risk costs.

```json
{"datei": "planung.xlsx", "blaetter": [
 {"name": "Annahmen", "eingaben": [["Umsatz 2027", 900000, "eur0", "umsatz"], ["Wachstum Basis", "3 %", "prozent", "w_basis"], ["Kostenquote", "60 %", "prozent", "quote"]]},
 {"name": "Basis", "tabelle": {"quer": true, "daten": [2027, 2028, 2029], "spalten": [["Jahr", "jahr"], ["Umsatz", "=umsatz*(1+w_basis)^(NR-1)", "eur0"], ["Kosten", "=[Umsatz]*quote", "eur0"], ["Ergebnis", "=[Umsatz]-[Kosten]", "eur0"]]},
  "diagramm": {"art": "linie", "titel": "Ergebnis", "x": "Jahr", "y": ["Ergebnis"]}},
 {"name": "Vergleich", "tabelle": {"daten": [2027, 2028, 2029], "spalten": [["Jahr", "jahr"], ["Basis", "=Basis[Ergebnis;[Jahr]]", "eur0"]]}}]}
```

A list from what the user wrote: `"tabelle": {"daten": [["Muster GmbH", 120000, "2027-01-15", "offen"]], "spalten": [["Kunde"], ["Betrag", "eur"], ["Fällig", "datum"], ["Status"]], "summe": ["Betrag"], "hervorheben": [{"wenn": "AND([Status]='offen',[Fällig]<DATE(2026,12,24))", "farbe": "rot"}]}`

## Change an existing file

Its looks, other sheets and formulas stay. The original is kept; the result is a new file. Any of these parts:

```json
{"aendern": "liste.xlsx", "datei": "liste-neu.xlsx",
 "setzen": [{"wenn": "[Kunde]='Beispiel KG'", "Betrag": 95000}],
 "neue_zeilen": [{"Kunde": "Neu GmbH", "Betrag": 10000}], "loeschen": "[Status]='storniert'",
 "neue_spalten": [["Zinsen", "=[Betrag]*[Zinssatz]", "eur"]],
 "summe": ["Betrag", "Zinsen"], "hervorheben": [{"wenn": "[Rating]=5", "farbe": "rot"}]}
```

`"blatt"` names the sheet if it is not the first. New sheets (evaluation, chart) for existing data: a new workbook with `aus`. Only what this page cannot do (pivot tables, macros, other layouts) is a Python script: skill office-files.
