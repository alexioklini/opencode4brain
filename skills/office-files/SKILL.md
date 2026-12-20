---
name: office-files
description: Read and change EXISTING PDF, Word, Excel, PowerPoint, OpenDocument, RTF and Outlook files (.pdf .docx .xlsx .xls .pptx .odt .ods .odp .rtf .msg), and create Excel files. Use it BEFORE reading such a file – `read` returns no text for them – and before writing Python for one (its Python has the libraries: never `pip install`). Trigger on "lies die PDF", "was steht in der Excel-Datei", "ändere das Word-Dokument", "erstelle eine Excel-Tabelle". A NEW Word, PowerPoint or PDF document (Merkblatt, Bericht, Präsentation) is skill office-create when it is in your list of skills; when it is not, this one.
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
- Exit 7: no text, a scan. There is no OCR; say so.
- Exit 4: format not readable (`.ppt`; `.doc` outside macOS). Ask for `.pptx`/`.docx`.

## Libraries

| For | Import |
|---|---|
| Word | `docx` (python-docx) |
| Excel | `openpyxl`; new files with charts: `xlsxwriter`; tables as data, old `.xls` (read only): `pandas` |
| PowerPoint | `pptx` (python-pptx) |
| PDF: text by page, tables | `pypdf`, `pdfplumber` |
| PDF: merge, split, rotate | `pypdf` |
| Outlook, RTF | `extract_msg`, `striprtf` |

Not installed: PyMuPDF, OCR, LibreOffice.

## Creating and changing

A new Word, PowerPoint or PDF document: load the skill **office-create** (one Markdown file, a designed result) instead of writing Python – but only if it is in your list of skills. If it is not, it is switched off for this chat: do not call it and do not look for its files; write the document with `python-docx` / `python-pptx` as below, plain but complete: one short script, headings and paragraphs, no own styles or helpers. The rest of this section is for Excel and for changing files.

Write a short script to a file (`write`, in the helper folder) and run it with the `shell` tool: `__PYTHON__ script.py`. Not `-c "…"` with several lines (the quoting breaks), and not the `execute` tool (it runs JavaScript, not Python).

- A folder for the result that may not exist yet: create it in the same command as the script (`mkdir -p "<folder>" && __PYTHON__ script.py`); do not read or list it first.
- **Save** where the system note "Files in this chat" says: scripts and other helper files in the helper folder, the result in the folder for results unless the user names a place. Without that note: the result in the working directory. Tell the user the full path; do not copy it anywhere else unasked.
- **Change** a file by opening and saving it with the library, so that styles, formulas and layout stay. Never rebuild a document from its Markdown version.
- `openpyxl.load_workbook(path, data_only=True)` gives computed values but **loses the formulas on save**: never save a workbook opened that way.
- A PDF is not edited in place: create a new one (office-create, if listed), or rearrange pages with `pypdf`.
- Do not overwrite a file the user did not ask you to replace; write beside it under a new name.
- The Markdown version of a changed file renews itself on the next helper call.
