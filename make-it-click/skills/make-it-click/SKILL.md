---
name: make-it-click
description: Make an explanation easy to understand, in the format the user asks for - plain controlled writing (Simplified Technical English), a diagram, an interactive HTML page or a narrated explainer video (Erklärvideo). Use it ONLY when the user asks for such an explanation, e.g. "erkläre das verständlich", "erkläre es so, dass ein Kunde es versteht", "einfach erklärt", "in einfachem Deutsch", "für Laien", "STE", "mach ein Diagramm", "Schaubild", "als HTML-Seite", "interaktive Erklärung", "mach ein Erklärvideo", "Video mit Sprecher". Not for ordinary answers.
---

# Make It Click

Use this skill only on request. Normal answers stay as they are.

## The ladder

Pick the step the user names. If they only say "verständlich", pick the lowest step that does the job.

| Step | Format | Best for | Read |
|---|---|---|---|
| 1 | Controlled writing | Instructions, explanations, summaries | `references/ste-writing.md` |
| 2 | Diagram | Structure, flow, relations, timelines | `references/diagrams.md` |
| 3 | Interactive HTML page | Layers, data to explore, values to change | `references/html-explainers.md` |
| 4 | Narrated explainer video | Ideas that change over time, step-by-step build-up | `references/explainer-videos.md` |

Read only the file of the step you use, plus `ste-writing.md`: the words in diagrams, pages and narration follow its rules. Write in the user's language (usually German). The facts come from the user's files or knowledge collections when they name them; read those first, and only those: a topic you can explain needs no search through the folder.

Python, only where a reference file says so: `__PYTHON__` (never the system's `python`, never `pip install`). `__SCRIPTS__/ste_check.py <file>` checks English text only; skip it for German.

## STE strength

Default "80%": follow the sentence, verb and structure rules, allow normal words when no simple word exists. "Strict": every rule. "Light": short sentences, active voice, one idea per sentence.

## Checking someone's work

When the user must check what a model or agent did, answer in this order: what changed or was found (one sentence), why, what is the risk, what must the human check (a short list). Mark what you did not verify.

## Before you deliver

- The main point is clear in ten seconds.
- One idea per sentence, label or scene; one term for one thing.
- Pages and videos are files in the user's folder: one `.html`, or one `.mp4` with its `.srt`. Say where they are.
