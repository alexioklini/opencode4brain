---
name: belege
description: Check a report or table the assistant produced for figures that do not add up – sums, shares, percent changes, weekdays of dates, the same figure with two values. Use it when the user asks to check a produced Excel, Word, Markdown or CSV file in detail ("prüfe die Datei gründlich", "stimmen die Summen?").
---

# Belege prüfen

Not installed into the model's skills yet (phase 1): the plugin runs the script itself after each
turn that wrote such a file (src/belege.js) and shows the findings in the strip »Belege« under the
answer. Phase 2 (docs/plan-belege-pruefen.md, Detailprüfung) installs this skill.

- **Python:** `__PYTHON__` – the office Python, never the system's
- **Check a file:** `__PYTHON__ <this folder>/scripts/belege.py pruefen <file> --json <out.json>`

Formats: .xlsx/.xlsm, .docx, .md, .csv. It prints a short German summary; the JSON file holds
`{"datei", "befunde": [{"art", "text", "where"}]}`. Exit 2: file missing or unreadable; 3: run with
the wrong Python; 4: format not supported.
