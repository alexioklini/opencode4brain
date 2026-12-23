# Saved KI-Applikation

A KI-Applikation (reloads its data) is an own agent with output type `board` and its `capabilities`: the page goes into the field `board` of the definition, saved with `agents local save` as described in the skill brain-agenten (load it: it names the program; do not search for it). Its prompt fetches the data and writes `daten.json` into the working folder: `{"<dataset>": [{"<column>": value}]}` for each dataset without `rows` in the page. Check both with `python scripts/ansichten.py check <page> --data daten.json`.

Should it update itself – every morning, or when an event of a connector comes (a new mail, a new file)? Save an execution with mode `schedule` or `event` for it (`exec-save`, skill brain-agenten); each run then reloads it like »Neu laden«. The user can set the same on its page with »Automatisch aktualisieren«.

Fixed source whose data need no understanding of text (Excel/CSV in the working folder, folder contents, output of an installed program, `wiki.py files|search|grep --wiki <name> --json`)? Then also write a program into the field `fetch`: Python, standard library or the shared environment, no questions, done in 60 s. It runs in the working folder and writes the JSON to the file in `os.environ["BRAIN_DATEN"]` (not to daten.json); `BRAIN_WIKI` is the path of wiki.py (call it with `sys.executable`), `BRAIN_WERTE` the values as JSON. Every reload then runs only the program; the prompt stays as fallback. Try it after going live: `agents board-refresh local:<id>` with the program from the skill brain-agenten.

The whole format with every block: `python scripts/ansichten.py schema`.
