---
name: office-create
description: Create a NEW designed Word, PowerPoint or PDF document (.docx .pptx .pdf): report, presentation, slides, handout, concept. Use it BEFORE writing Python for one. Trigger on "erstelle einen Bericht", "mach eine Präsentation", "Folien", "als PDF", "als Word". Not for existing files (office-files), not for Excel.
---

# New Word, PowerPoint and PDF documents

You write **one Markdown file**; a program turns it into the designed document. Never write Python for a new document, and never `pip install` anything (python-docx, python-pptx, reportlab …): the program below needs nothing else.

1. Write the Markdown file with `write` (helper folder of the system note "Files in this chat", name without spaces, e.g. `bericht.md`).
2. Run with the `shell` tool: `__PYTHON__ __MKDOC__ <file.md> --to pdf --out <folder for results>`
   `--to` is `docx`, `pptx` or `pdf`; several with commas (`--to docx,pdf`). Without the system note leave `--out` away.
3. It prints `ok: <path>` per file. An `error line N` means nothing was written: correct that line and run again. Act on a `warning` that a slide holds too much.
4. **`ok` means done: tell the user the path exactly as the `ok:` line prints it and stop.** The program sets sizes, breaks and colours and checks them itself. Do not convert the result into pictures, do not open or measure its pages, do not polish it unasked. To change the document, change the Markdown file and run again.

This page describes the whole format. Do not read the program's files and do not look for LibreOffice or other programs. Three calls are enough: `skill`, `write`, `shell`.

If `__PYTHON__` does not exist or does not start, read `__STATUS__`, tell the user what it says and stop: no repair, no `pip install`, no other Python.

## The Markdown file

```
---
title: Title of the document
subtitle: One sentence below the title
kicker: Small line above the title, e.g. Jahresbericht 2026
author: Who wrote it
date: 30. November 2026
organisation: Name shown in header and footer
theme: standard
---

# First chapter (in a presentation: title of one slide)

> One or two sentences that introduce the chapter.

Normal text with **bold** and *italic*.

- a list
- of points

## A subheading

::: kpi
14,1 Tsd. | Anfragen im Dezember | + 26 % | message-square
602 Std. | Zeitersparnis pro Monat | + 31 % | clock
:::

::: chart bar Anfragen pro Monat
Jän | 1,2
Feb | 1,9
Mär | 2,8
:::

| Standort | Durchdringung | Stunden | Status |
|---|---|---|---|
| Innsbruck | 92 % | 1.840 | [ok] im Plan |
| Graz | 74 % | 890 | [warn] Aufholbedarf |
| Klagenfurt | 63 % | 540 | [bad] Maßnahmen |

::: callout tip Kernaussage
One or two sentences that must not be missed.
:::

::: cards
Budget | Lizenzen und Schulung für zwölf Standorte. | € 480.000 | wallet
Personal | Zwei Stellen für die Betreuung. | 2,0 VZÄ | users
:::

::: timeline
Q4 2026 | Pilot abgeschlossen | Fünf Standorte, Auswertung liegt vor. | done
Q1 2027 | Spracheingabe | Diktat direkt am Krankenbett.
:::

::: steps
Beschluss des Budgets im Vorstand | 15. Jänner 2027
Start der Schulungen | Februar 2027
:::

::: quote
A sentence somebody said.
-- Name, role
:::

::: banner
10.000 eingesparte Stunden pro Jahr | One line below it | Ziel 2027 | target
:::

![Caption](picture.png)
```

Rules:

- A block opens with `::: name` and closes with `:::`, each on its own line. Rows use ` | ` between the parts; parts after the second may be left out.
- `kpi`: value | label | change | icon (2 to 4 rows). `cards`: title | text | value | icon (2 to 4 rows). `timeline`: when | title | text | `done` (3 to 5 rows). `steps`: text | when. `banner`: headline | text | small line above | icon.
- `chart`: `bar`, `hbar`, `line` or `donut`, then the title. Rows are `label | number`; a second number per row gives a second series, then put a first row with the names: `Monat | 2025 | 2026`.
- `callout`: `info`, `tip`, `ok` or `warn`, then the title.
- Table: a column of percentages becomes bars by itself. `[ok]`, `[warn]`, `[bad]`, `[info]` before a text makes a coloured label.
- Two blocks side by side: a line `::: columns`, the left blocks, a line `::: next`, the right blocks, a line `::: end`.
- Leave the head block's lines you do not need away; without `title` there is no title page. Do not put `---` lines into the text: pages break by themselves.
- Icons (last part of a row, optional): activity, award, banknote, bell, book-open, bot, brain, briefcase, building, calculator, calendar, chart-column, chart-line, chart-pie, circle-check, clipboard-list, clock, cloud, coins, cpu, database, euro, file-text, flag, gauge, globe, graduation-cap, handshake, heart-pulse, hospital, house, key, landmark, laptop, layers, leaf, lightbulb, lock, mail, map-pin, megaphone, message-square, network, package, phone, puzzle, rocket, scale, search, server, settings, shield-check, shopping-cart, sparkles, star, stethoscope, target, thumbs-up, timer, trending-down, trending-up, triangle-alert, trophy, truck, user, users, wallet, wrench, zap.
- Themes: `standard` (dark blue, teal), `bordeaux`, `schiefer` (dark grey, blue). Another one only if the user names it.
- Numbers as the user reads them (`14,1`, `1.840`, `92 %`). Only facts from the conversation; never invent numbers or statements to fill a block.

## Presentation (`--to pptx`)

- Every `# heading` is one slide; the head block gives the title slide. Write the heading as the slide's message, under 60 characters.
- **One or two blocks per slide**, three only if small (kpi + callout). They arrange themselves; two narrow ones (chart, text, callout, small table) stand side by side.
- Little text: at most five list points of one line each; no long paragraphs. A table has at most seven rows.
- Never put `kpi`, `cards` or `timeline` into `::: columns`; they need the full width. A `kpi` value is one short number (`4,3`, `38.000 €`), what it was before belongs in the label or the change.
- A `# heading` with nothing below it is a section slide in the look of the title slide. No slide that only lists the contents.
- A good deck: main messages (`cards`), numbers (`kpi`, `chart`), comparison (table), next steps (`timeline` or `steps`).

## Report (`--to docx` or `--to pdf`)

- `# heading` starts a chapter; open it with a `>` sentence. Use `##` inside. Three to five chapters; the short title in the head block (long words do not fit a title page).
- Mix text with blocks: no page of text without a block, no chain of blocks without a sentence that says what they show. A chart stands well beside its explanation (`::: columns`).
