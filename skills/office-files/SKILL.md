---
name: office-files
description: Read EXISTING PDF (also scans), Word, Excel, PowerPoint, OpenDocument, RTF and mail files (.pdf .docx .xlsx .xls .pptx .odt .ods .odp .rtf .msg .eml, scans as .tif .jpg .png) and change Word, PowerPoint and PDF files. Use it BEFORE reading such a file – `read` returns no text for them – and before writing Python for one (its Python has the libraries: never `pip install`). Trigger on "lies die PDF", "was steht in der Excel-Datei", "ändere das Word-Dokument". To create, evaluate, compare or change Excel files use skill excel, for a NEW Word, PowerPoint or PDF document skill office-create – when they are in your list of skills; when not, this one.
---

# Office and PDF files

A Python with the libraries for these files is installed. Use only this one, never the system's `python`, and never install anything (no `pip install`, also not when an import fails – then you used the wrong Python):

- **Python:** `__PYTHON__` – type this full path in every command; there is no command `PY`
- **Markdown version of a file:** `__PYTHON__ __DOC2MD__ <file>`

If this Python does not exist or does not start, its setup is still running or failed: read `__STATUS__`, tell the user what it says and stop: no repair, no `pip install`, no other Python.

## Reading

1. A wiki or corpus search (llm-wiki skill) named a `Text:` path for the file: read that.
2. Otherwise run the helper above (several files: one path per line). It prints **only the path** of the Markdown version, converting when there is none. Read that path with `read`.
3. Only for what Markdown cannot answer – one cell or page, formulas, formatting, comments, metadata – write Python with the libraries.

**Never print a document's content to the shell** (no `cat`, no `print(text)`): only `read` is checked in full for personal data. Write what a script extracts from a document of the user to a file beside that document and `read` that; never into the helper folder, whose files are not checked.

The versions lie in `.opencode/files` beside the original; the helper keeps them current. Do not build their paths, edit or delete them.

Helper messages (stderr):

- `note: … Git project that does not ignore it`: tell the user once and suggest `**/.opencode/files/` for `.gitignore`; do not add it yourself.
- Exit 7: no text: a scan, and the text recognition found nothing or is not set up on this device. Say so; do not take the page pictures out and look at them yourself.
- Exit 4: format not readable (`.ppt`; `.doc` outside macOS). Ask for `.pptx`/`.docx`.

## Libraries

| For | Import |
|---|---|
| Word | `docx` (python-docx) |
| Excel | `openpyxl`; new files with charts: `xlsxwriter`; tables as data, old `.xls` (read only): `pandas` |
| PowerPoint | `pptx` (python-pptx) |
| PDF: text by page, tables | `pypdf`, `pdfplumber` |
| PDF: merge, split, rotate | `pypdf` |
| Outlook, RTF | `extract_msg`, `striprtf`; `.eml`: `email` |

Not installed: PyMuPDF, LibreOffice. Scans: the helper above recognises their text by itself (says so in the first line). Answer from that text and tell the person in one sentence to compare important figures with the original. Never render, crop or look at the pages yourself and never recognise them a second time.

## Creating and changing

A new Word, PowerPoint or PDF document: load the skill **office-create** (one Markdown file, a designed result) instead of writing Python – but only if it is in your list of skills. If it is not, it is switched off for this chat: do not call it and do not look for its files; write the document with `python-docx` / `python-pptx` as below, plain but complete: one short script, headings and paragraphs, no own styles or helpers.

**Excel** – figures out of a table, create, compare, change: load the skill **excel** (one command, no Python, no Markdown version), if it is in your list. The rest of this section is for changing other files and for what those two cannot do.

Write a short script to a file (`write`, in the helper folder; never named like a library – `inspect.py`, `copy.py`, `docx.py` break the imports – but e.g. `aendere_liste.py`) and run it with the `shell` tool: `__PYTHON__ script.py`. Not `-c "…"` with several lines (the quoting breaks), and not the `execute` tool (it runs JavaScript, not Python).

- **One script, one run, done.** When the script ran without an error, tell the user the path and stop. Check only with a line at the end of the same script (sheet names, number of rows, one computed value). Do not turn the file into a PDF or pictures, do not look for LibreOffice, do not read the source of a library, do not write test files, do not polish unasked.
- A folder for the result that may not exist yet: create it in the same command as the script (`mkdir -p "<folder>" && __PYTHON__ script.py`); do not read or list it first.
- **Save** where the system note "Files in this chat" says: scripts and other helper files in the helper folder, the result in the folder for results unless the user names a place. Without that note: the result in the working directory. Tell the user the full path; do not copy it anywhere else unasked.
- **Change** a file by opening and saving it with the library, so that styles, formulas and layout stay. Never rebuild a document from its Markdown version.
- `openpyxl.load_workbook(path, data_only=True)` gives computed values but **loses the formulas on save**: never save a workbook opened that way.
- A PDF is not edited in place: create a new one (office-create, if listed), or rearrange pages with `pypdf`.
- Do not overwrite a file the user did not ask you to replace; write beside it under a new name.
- The Markdown version of a changed file renews itself on the next helper call.

## Excel without the skill excel

New files with `xlsxwriter`: inputs on top, formulas that refer to them, `write_formula(row, col, "=…", format, value)` with the computed value as last argument (previews show it). Formulas in English with commas, also for a German Excel. A change:

```python
import openpyxl
wb = openpyxl.load_workbook("liste.xlsx"); s = wb.active
col = {c.value: c.column for c in s[1]}                     # columns by their heading
for r in range(2, s.max_row + 1):
    if s.cell(r, col["Kunde"]).value == "Beispiel KG": s.cell(r, col["Betrag"]).value = 95000
n, L = s.max_row, openpyxl.utils.get_column_letter(col["Betrag"])
s.cell(n + 1, col["Kunde"]).value = "Summe"; s.cell(n + 1, col["Betrag"]).value = f"=SUM({L}2:{L}{n})"
s.cell(n + 1, col["Betrag"]).number_format = s.cell(n, col["Betrag"]).number_format
wb.save("liste-neu.xlsx"); print("ok", n + 1, "Zeilen")
```

Unknown file: read its Markdown version first (above), then write this one script.
