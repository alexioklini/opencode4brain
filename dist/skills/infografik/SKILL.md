---
name: infografik
description: Create a graphic as a FILE (SVG, PNG, PDF) in a clean corporate style - state diagram, workflow, process or flow chart, org chart, infographic, one-pager, timeline, comparison, 2x2 matrix, KPI tiles, bar/line/donut chart, cycle, pyramid, funnel, schematic location map. Trigger on "Zustandsdiagramm", "Workflow als Diagramm", "Flussdiagramm", "Prozessgrafik", "Organigramm", "Infografik", "Onepager", "Zeitstrahl", "Diagramm als PNG", "Grafik im Corporate-Stil". Not for a dashboard, overview, table or number chart shown in the Brain-Agent chat (brain-ansichten), not for an explanation inside the answer or an explainer video (make-it-click), not for Word, PowerPoint or PDF documents (office-create).
---

# Graphics as SVG, PNG and PDF

Two ways. Boxes with arrows or lines (workflow, states, process, decision, org chart): **A**, always. Everything else: **B**.
Files go into the results folder of the system note "Files in this chat"; without the note into the working folder. Names without spaces.

## A – Workflow, state diagram, process, org chart: give the content, the program draws

Never work out coordinates and read no reference for these. Write a short JSON file with `write`, e.g. `kreditantrag.json`:

```json
{"titel": "Kreditantrag", "untertitel": "Zustände und Übergänge",
 "knoten": [
  {"id": "neu", "text": "Neu eingelangt", "art": "start"},
  {"id": "pruefung", "text": "Unterlagen prüfen", "unter": "Sachbearbeitung"},
  {"id": "freigabe", "text": "Zweite Freigabe", "unter": "seit 18.12.", "art": "aktiv"},
  {"id": "genehmigt", "text": "Genehmigt", "art": "ende"},
  {"id": "abgelehnt", "text": "Abgelehnt", "art": "ende"}],
 "pfeile": [["neu", "pruefung"], ["pruefung", "freigabe", "vollständig"], ["freigabe", "genehmigt", "ja"],
  ["freigabe", "abgelehnt", "nein"], ["freigabe", "pruefung", "Rückfrage"]],
 "hinweis": "Rückfragen gehen an die Sachbearbeitung zurück."}
```

Then run: `__PYTHON__ __DIAGRAMM__ kreditantrag.json --out "<folder for results>"` (`--pdf` for a PDF too). It places the boxes, routes the arrows, draws ways back dashed, adds a legend and writes `kreditantrag.svg` and `kreditantrag.png`.

- `art`: `start`, `ende`, `aktiv` (highlighted: where something is now), `frage` (decision); leave it out for a normal step. `unter`, `untertitel`, `hinweis` and arrow texts are optional; arrow texts at most 3 words.
- Org chart: `"art": "organigramm"` at the top, no `pfeile`; each box names its superior: `{"id": "firmen", "text": "Firmenkunden", "chef": "leitung"}`.
- Many arrows, ways back and crossings are fine: list what is true, the program sorts it. `"richtung": "rechts"` forces left to right.
- `ok:` lines: done, tell the user the paths. Do not open the PNG to check the layout. `error:` or `note:` names what to correct in the JSON; then run again once.
- Several diagrams: one JSON file each, all runs in one `shell` call. A change: `edit` the JSON and run again.

## B – Every other graphic: write the SVG

`assets/…` and `references/…` lie in this skill's folder, the folder above `scripts/` in `__RENDER__`.

1. Pick type and format (tables below). Read `references/design-system.md` and the one reference of your type; `references/paletten.md` only for another colour scheme.
2. Read the nearest example from `assets/` and take over its `<defs>`, head and footer. Copy the icons you need as `<symbol>` from `assets/icons.svg` into `<defs>`; a `<use>` that points into another file shows nothing.
3. Write the SVG with `write`, e.g. `quartalsvergleich.svg`. Lay it out on a simple grid of equal columns and rows; a plain layout that fits beats a clever one.
4. Run with the `shell` tool: `__PYTHON__ __RENDER__ <file.svg>`, with `--pdf` also a PDF. It prints `ok: <path>` per file; the PNG (2x, `--scale 1`–`4`) lies beside the SVG. An `error:` line means nothing usable was written: correct the SVG and run again. Act on a `warning`.
5. Go through the checklist once. If you can see images, open the PNG with `read`. Correct what is wrong, at most two rounds, then deliver.
6. Tell the user the full paths: SVG (source, editable in Illustrator, Inkscape, Figma) and PNG, the PDF if asked. To change the graphic, `edit` the SVG and run again.

If `__PYTHON__` does not exist or does not start, read `__STATUS__`, tell the user what it says and stop: no repair, no `pip install`, no other Python.

## Types

| Type | Reference | Example in `assets/` |
| --- | --- | --- |
| One-pager / principle: title, hero, two cards, steps, note | `onepager.md` | `beispiel-4-augen.svg`, `variante-3-schritte.svg`, `variante-quer-16-9.svg` |
| Cycle (3–6 stations in a ring) | `prozess.md` | – |
| Timeline | `zeitstrahl.md` | `beispiel-zeitstrahl-quer.svg` |
| Comparison (2–4 columns), 2×2 matrix, KPI tiles | `vergleich.md` | – |
| Bar, line, donut/pie, stacked chart | `diagramme.md` | `beispiel-balken-quadrat.svg` |
| Pyramid, funnel | `pyramide.md` | – |
| Schematic map, location list | `karte.md` | – |

## Formats

| Format | Size (px) | For |
| --- | --- | --- |
| Portrait | 875 × 1085 (height follows content) | notice, intranet, A4-like |
| Slide 16:9 | 1280 × 720 | presentation |
| Square | 1080 × 1080 | tile, social media |
| A4 landscape | 1123 × 794 | print |

Margins, head and footer per format and the column formula: `references/formate.md`. Too much content: drop blocks or make two graphics; never squeeze spacing or shrink fonts.

## Rules for every graphic

- Two colour families: ink `#123a54` and accent `#0f8b8d` with their tints. No third colour, no red or yellow as decoration. Another scheme only completely: swap its hex values with `edit` (`replaceAll`), then search that no old value is left.
- Background a very light gradient `#ffffff` → `#eef6f8`. Radii: cards 12, pills half their height, icon circles round.
- Root `<svg>` with `width`, `height`, `viewBox` and `font-family="'Segoe UI','Helvetica Neue',Arial,sans-serif"`. Only presentation attributes (`fill`, `font-size`, `font-weight`): no `<style>`, no CSS classes, no external fonts or files, no `<foreignObject>`, no bitmaps, no filter except `feDropShadow`.
- Text stays text, never paths. Umlauts and dashes as UTF-8 characters; `&` as `&amp;`.
- Text width ≈ characters × 0.50 × font-size (bold × 0.55); it ends ≥ 15 px before its box edge. Too long: shorten the text.
- Named groups: `kopf`, `fusszeile` and one per block (`diagramm`, `ablauf`, `hinweis` …), so the user finds the layers in an editor.
- Only facts from the conversation: never invent numbers, names, dates or a footer.

## Checklist

- Nothing outside the margin, nothing cut off, no text over another element
- Equal elements have equal sizes; baselines on the grid
- Body text contrast ≥ 4.5:1, never lighter than the meta colour; white icons on the accent ≥ 3:1
- Charts: every bar, point and segment computed from its value (`diagramme.md`); bars start at 0
