---
name: infografik
description: Create a graphic as a FILE (SVG, PNG, PDF) in a clean corporate style - infographic, one-pager, process or flow chart, timeline, org chart, comparison, 2x2 matrix, KPI tiles, bar/line/donut chart, cycle, pyramid, funnel, schematic location map. Trigger on "Infografik", "Onepager", "Prozessgrafik", "Organigramm", "Zeitstrahl", "Diagramm als PNG", "Grafik im Corporate-Stil". Not for a dashboard, overview, table or chart shown in the Brain-Agent chat (brain-ansichten), not for a diagram or explanation inside the answer or an explainer video (make-it-click), not for Word, PowerPoint or PDF documents (office-create).
---

# Graphics as SVG, PNG and PDF

You write one SVG file by hand; a script checks it and renders the PNG (and on request a PDF). Never `pip install` anything, no browser, no PowerShell code: the script below needs nothing else.

`assets/…` and `references/…` lie in this skill's folder, the folder above `scripts/` in `__RENDER__`.

1. Pick type and format (tables below). Read `references/design-system.md` and the one reference of your type; `references/paletten.md` only for another colour scheme.
2. Read the nearest example from `assets/` and take over its `<defs>`, head and footer. Copy the icons you need as `<symbol>` from `assets/icons.svg` into `<defs>`; a `<use>` that points into another file shows nothing.
3. Write the SVG with `write` into the results folder of the system note "Files in this chat" (drafts into its helper folder), name without spaces, e.g. `freigabe-ablauf.svg`. Without the system note: the working folder.
4. Run with the `shell` tool: `__PYTHON__ __RENDER__ <file.svg>`, with `--pdf` also a PDF. It prints `ok: <path>` per file; the PNG (2x, `--scale 1`–`4`) lies beside the SVG. An `error:` line means nothing usable was written: correct the SVG and run again. Act on a `warning`.
5. Check the result against the checklist and correct at least once. If you can see images, open the PNG with `read`; otherwise compare the pixel size that render.py prints with the SVG size, and recheck the text widths and coordinates in the SVG.
6. Tell the user the full paths: SVG (source, editable in Illustrator, Inkscape, Figma) and PNG, the PDF if asked. To change the graphic, `edit` the SVG and run again.

If `__PYTHON__` does not exist or does not start, read `__STATUS__`, tell the user what it says and stop: no repair, no `pip install`, no other Python.

## Types

| Type | Reference | Example in `assets/` |
| --- | --- | --- |
| One-pager / principle: title, hero, two cards, steps, note | `onepager.md` | `beispiel-4-augen.svg`, `variante-3-schritte.svg`, `variante-quer-16-9.svg` |
| Process / flow, linear or branching; cycle | `prozess.md` | – |
| Timeline | `zeitstrahl.md` | `beispiel-zeitstrahl-quer.svg` |
| Org chart / hierarchy | `organigramm.md` | `beispiel-organigramm-a4-quer.svg` |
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
| A4 landscape | 1123 × 794 | print, wide processes, org charts |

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
- Equal elements have equal sizes; baselines on the grid; arrows and connectors meet the middle of their targets
- Body text contrast ≥ 4.5:1, never lighter than the meta colour; white icons on the accent ≥ 3:1
- Charts: every bar, point and segment computed from its value (`diagramme.md`); bars start at 0
