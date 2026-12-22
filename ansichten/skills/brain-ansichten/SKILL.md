---
name: brain-ansichten
description: Answer with a view (brain-ansicht) in the Brain-Agent chat – table, chart, key figures, form, confirmation before an action, draft – and save one as a KI-Applikation that reloads its data. Use when the answer compares options, holds many numbers or records, needs details the user has not given, or prepares an action with several steps; also for "zeig mir …", "erstelle ein Dashboard / eine Übersicht", "Auswertung", "Tabelle", "Diagramm", "Formular" – in the chat, never as an HTML or image file unless a file is asked for.
---

# Views (brain-ansicht)

The Brain-Agent app draws a view from JSON made of fixed blocks – no HTML, no code, no links.

## View or text

A view when it helps the user to see or decide:
- comparisons (offers, options, before and after),
- numbers in quantity (lists, sums, trends, deadlines),
- details missing for the task → a form the user fills in; its inputs start EMPTY – no `value` the user has not given (no guessed amount, rate or term),
- an action with several steps → show what will happen and let the user confirm first,
- drafts the user checks (letter, mail, text block).

Short answers, explanations, a single figure and small talk stay text.

## In the chat

Put the view as a code block into your reply, with the data in the block (`rows`):

    ```brain-ansicht
    {"board": 1, "title": "…", "data": {…}, "layout": […]}
    ```

If `python scripts/ansichten.py` does not start (»Python wurde nicht gefunden«, »not found«), do not look for another Python or search the disk: answer with text and say in one line that views are not ready on this device yet.

Read the format once per chat: `python scripts/ansichten.py schema` (blocks, expressions, limits, example). Do not guess fields. Columns of type `percent` take 12.5 for 12,5 % (not 0.125).

## Check – always, also in the chat

Before you show a view, check it: `python scripts/ansichten.py check -` with the block on stdin, or `python scripts/ansichten.py check <file>`. Fix every problem it lists (code, detail, place) and check again – at most 3 rounds. Still broken after 3: answer with text.

Protected values reach you as placeholders like `[[PERSON_1]]`; copy them character for character, then the user sees the real value. `pii-placeholder` means one was not recognised: use exactly the placeholder from the conversation or leave the value out – never leave a `[[TYPE_n]]` standing.

If the app still finds problems, it sends you their list: answer only with the whole corrected block.

## Forms

A view with inputs and `buttons` waits for the user. A button sends the values back as the user's next message: a line like `Weiter – Kunde: Steiner KG · Betrag: 250.000 €`, below it JSON `{"ansicht": title, "knopf": label, "aktion": "send|cancel", "werte": {id: value}}`. Take the values from the JSON and go on with the task; `cancel` means stop. Give every input a clear `label`. A calculator needs no buttons: `kpi` with expressions over `$id` recompute while the user types.

"Als KI-Applikation speichern": the user asks you to save a view from your answer as a KI-Applikation – see "Saved KI-Applikation".

## Saved KI-Applikation

A KI-Applikation (reloads its data) is an own agent with output type `board` and its `capabilities`: the page goes into the field `board` of the definition, saved with `agents local save` as described in the skill brain-agenten (load it: it names the program; do not search for it). Its prompt fetches the data and writes `daten.json` into the working folder: `{"<dataset>": [{"<column>": value}]}` for each dataset without `rows` in the page. Check both with `python scripts/ansichten.py check <page> --data daten.json`.

Should it update itself – every morning, or when an event of a connector comes (a new mail, a new file)? Save an execution with mode `schedule` or `event` for it (`exec-save`, skill brain-agenten); each run then reloads it like »Neu laden«. The user can set the same on its page with »Automatisch aktualisieren«.

Fixed source whose data need no understanding of text (Excel/CSV in the working folder, folder contents, output of an installed program, `wiki.py files|search|grep --wiki <name> --json`)? Then also write a program into the field `fetch`: Python, standard library or the shared environment, no questions, done in 60 s. It runs in the working folder and writes the JSON to the file in `os.environ["BRAIN_DATEN"]` (not to daten.json); `BRAIN_WIKI` is the path of wiki.py (call it with `sys.executable`), `BRAIN_WERTE` the values as JSON. Every reload then runs only the program; the prompt stays as fallback. Try it after going live: `agents board-refresh local:<id>` with the program from the skill brain-agenten.

Talk to the user in plain words ("Ansicht", "KI-Applikation", "Rückfrage") – never JSON, problem codes or paths of this program.
