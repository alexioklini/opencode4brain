---
name: brain-ansichten
description: Answer with a view (brain-ansicht) in the Brain-Agent chat – table, chart, key figures, form, confirmation before an action, draft – and save one as a KI-Applikation that reloads its data. Use when the answer compares options, holds many numbers or records, needs details the user has not given, or prepares an action with several steps; also for "zeig mir …", "erstelle ein Dashboard / eine Übersicht", "Auswertung", "Tabelle", "Diagramm", "Formular" – in the chat, never as an HTML or image file unless a file is asked for.
---

# Views (brain-ansicht)

The Brain-Agent app draws a view from JSON made of fixed blocks – no HTML, no code, no links.

**Write the block straight into your answer: one step, no file, no program.** This page holds all you need. The app checks the block and sends you a list if something is wrong; then answer only with the whole corrected block. Do not run `check` or `schema` for a view in the chat and never read this skill's program files – how things behave is written below.

A view helps to see or decide: comparisons, many numbers or records, missing details (a form), an action with several steps (confirm first), a draft to check. Short answers, explanations and single figures stay text. Workflows and state diagrams with arrows are no view: skill infografik.

## Form of the block

    ```brain-ansicht
    {"board": 1, "title": "…", "data": {"antraege": {"columns": {"kunde": "text", "betrag": "money"}, "rows": [{"kunde": "Huber", "betrag": 120000}]}}, "layout": [ … ]}
    ```

- Column types: `text`, `number`, `money` (120000), `percent` (12.5 = 12,5 %), `date` ("2026-11-28"), `month` ("2026-11"), `bool`, `tone` (`ok` green, `warn` yellow, `bad` red). No value: null. Plain numbers, never "120.000 €".
- Every block: `{"type": …}` with these fields (`?` = optional):

| type | fields |
| --- | --- |
| `row`, `section` | `children`; section also `title` |
| `grid` | `cols`, `children` |
| `tabs` | `tabs`: [{"label", "children"}] |
| `kpi` | `label`, `value` (expression), `format`? number/money/percent, `tone`? ok/warn/bad/neutral |
| `table` | `data`, `columns`?, `sort`? ("-datum" = newest first), `total`? [columns to sum] |
| `list` | `data`, `text` (column), `detail`? (column) |
| `chart` | `kind` bar/stacked/line/area/donut, `title`, `x` ("set.column"), `y`? (column to sum; without it rows are counted), `series`? (column: one colour each) |
| `text` | `text` (simple Markdown) |
| `input` | `id`, `label`, `kind` text/number/money/percent/date/choice/check/slider, `options`? for choice, `min`/`max` for slider, `value`?, `hint`? |
| `buttons` | `buttons`: [{"label", "action": "send" or "cancel"}] |
| `letter` | `title`, `body` with `{{id}}` where an input goes |
| `checklist` | `id`, `items` [texts] |

- Expressions: `count(set)`, `count(set, status = 'offen')`, `sum(set.betrag, status = 'offen')`, `avg`, `min`, `max`, `share(set, bedingung)` in percent, `round(x, 2)`, `if(a, b, c)`, `rate(zins_prozent, monate, betrag)` = monthly instalment, `+ - * /`, `= != < > <= >=`, `and`, `or`. An input is `$id`.
- An empty input has no value, and an expression with it shows –. For a sum that runs along write each part as `if($hotel, $hotel, 0)`.
- Figures from an Excel or CSV file: skill excel, `--analyse` – its groups are your `rows`, no script.
- What you can work out yourself, work out and put into `rows` (instalment, difference, total); expressions are for counting, summing and inputs.
- At most 40 blocks. Usually 3–4 kpi, one chart, one table are enough.

## Examples – take the nearest and change it

Overview (key figures, chart, table):

```json
{"board": 1, "title": "Dokumente Steiner KG",
 "data": {"dok": {"columns": {"datum": "date", "titel": "text", "art": "text", "stand": "text", "ampel": "tone"}, "rows": [
  {"datum": "2026-11-12", "titel": "Kreditvertrag", "art": "Vertrag", "stand": "offen", "ampel": "warn"},
  {"datum": "2026-06-30", "titel": "Jahresabschluss 2025", "art": "Bilanz", "stand": "geprüft", "ampel": "ok"}]}},
 "layout": [
  {"type": "row", "children": [
   {"type": "kpi", "label": "Dokumente", "value": "count(dok)"},
   {"type": "kpi", "label": "Offen", "value": "count(dok, stand = 'offen')", "tone": "warn"}]},
  {"type": "chart", "kind": "bar", "title": "Je Art", "x": "dok.art"},
  {"type": "table", "data": "dok", "columns": ["datum", "titel", "art", "stand", "ampel"], "sort": "-datum"}]}
```

Two series over time: one row per month and series, never one column per series – `{"monat": "2026-01", "gruppe": "Privat", "wert": 2.1}` with `{"type": "chart", "kind": "stacked", "title": "Neugeschäft", "x": "gesch.monat", "y": "wert", "series": "gruppe"}`. A table with one column per series gets a second data set.

Form that calculates; inputs start EMPTY (a `value` only if the user gave it):

```json
{"board": 1, "title": "Reisekosten", "layout": [
 {"type": "section", "title": "Reise", "children": [
  {"type": "row", "children": [{"type": "input", "id": "ziel", "label": "Reiseziel", "kind": "text"}, {"type": "input", "id": "von", "label": "Von", "kind": "date"}]},
  {"type": "input", "id": "mittel", "label": "Verkehrsmittel", "kind": "choice", "options": ["Bahn", "Auto"]}]},
 {"type": "row", "children": [{"type": "input", "id": "km", "label": "Kilometer", "kind": "number"}, {"type": "input", "id": "hotel", "label": "Hotel", "kind": "money"}]},
 {"type": "kpi", "label": "Summe", "value": "if($km, $km * 0.42, 0) + if($hotel, $hotel, 0)", "format": "money"},
 {"type": "buttons", "buttons": [{"label": "Weiter", "action": "send"}, {"label": "Abbrechen", "action": "cancel"}]}]}
```

Draft with confirmation:

```json
{"board": 1, "title": "Brief an Frau Berger", "layout": [
 {"type": "row", "children": [{"type": "input", "id": "betrag", "label": "Betrag", "kind": "money", "value": 450}, {"type": "input", "id": "termin", "label": "Termin", "kind": "date", "value": "2027-01-15"}]},
 {"type": "letter", "title": "Ratenstundung", "body": "Sehr geehrte Frau Berger,\n\nwir stunden Ihre Rate von {{betrag}} bis {{termin}}.\n\nMit freundlichen Grüßen"},
 {"type": "buttons", "buttons": [{"label": "Absenden", "action": "send"}, {"label": "Abbrechen", "action": "cancel"}]}]}
```

A button sends the values as the user's next message, with JSON `{"ansicht": title, "knopf": label, "aktion": "send|cancel", "werte": {id: value}}`. Go on with the task from there; `cancel` means stop. A pure calculator needs no buttons.

Protected values reach you as placeholders like `[[PERSON_1]]`; copy them character for character, the user sees the real value. Never leave an invented `[[TYPE_n]]` standing.

## KI-Applikation

"Als KI-Applikation speichern", a view that reloads its data, a dashboard that updates itself: read `references/ki-applikation.md` in this skill's folder first; there the page is checked with `python scripts/ansichten.py check <page>`.

Talk to the user in plain words ("Ansicht", "KI-Applikation", "Rückfrage") – never JSON, problem codes or paths of this program.
