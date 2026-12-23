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

Write a short script to a file (`write`, in the helper folder; never named like a library – `inspect.py`, `copy.py`, `docx.py` break the imports – but e.g. `aendere_liste.py`) and run it with the `shell` tool: `__PYTHON__ script.py`. Not `-c "…"` with several lines (the quoting breaks), and not the `execute` tool (it runs JavaScript, not Python).

- **One script, one run, done.** When the script ran without an error, tell the user the path and stop. Check only with a line at the end of the same script (sheet names, number of rows, one computed value). Do not turn the file into a PDF or pictures, do not look for LibreOffice, do not read the source of a library, do not write test files, do not polish unasked.
- A folder for the result that may not exist yet: create it in the same command as the script (`mkdir -p "<folder>" && __PYTHON__ script.py`); do not read or list it first.
- **Save** where the system note "Files in this chat" says: scripts and other helper files in the helper folder, the result in the folder for results unless the user names a place. Without that note: the result in the working directory. Tell the user the full path; do not copy it anywhere else unasked.
- **Change** a file by opening and saving it with the library, so that styles, formulas and layout stay. Never rebuild a document from its Markdown version.
- `openpyxl.load_workbook(path, data_only=True)` gives computed values but **loses the formulas on save**: never save a workbook opened that way.
- A PDF is not edited in place: create a new one (office-create, if listed), or rearrange pages with `pypdf`.
- Do not overwrite a file the user did not ask you to replace; write beside it under a new name.
- The Markdown version of a changed file renews itself on the next helper call.

## New Excel file – take this and change it

Inputs on top, formulas below, a second sheet with sums and a chart. Give every formula its computed value as the last argument (`value`): previews and mail programs show it, Excel calculates anew.

```python
import xlsxwriter
wb = xlsxwriter.Workbook("tilgungsplan.xlsx")
bold, eur, pct = wb.add_format({"bold": True}), wb.add_format({"num_format": '#,##0.00 "€"'}), wb.add_format({"num_format": "0.00%"})
inp = wb.add_format({"num_format": '#,##0.00 "€"', "bg_color": "#FFF7D6"}); inp_pct = wb.add_format({"num_format": "0.00%", "bg_color": "#FFF7D6"}); inp_n = wb.add_format({"bg_color": "#FFF7D6"})
head = wb.add_format({"bold": True, "bg_color": "#123A54", "font_color": "white"})
K, z, years = 120000, 0.036, 15
s = wb.add_worksheet("Plan"); s.set_column("A:F", 15)
s.write("A1", "Betrag", bold); s.write("B1", K, inp); s.write("A2", "Zins p.a.", bold); s.write("B2", z, inp_pct); s.write("A3", "Jahre", bold); s.write("B3", years, inp_n)
q = z / 12; rate = K * q / (1 - (1 + q) ** (-years * 12))
s.write("A4", "Monatsrate", bold); s.write_formula("B4", "=-PMT(B2/12,B3*12,B1)", eur, rate)
for c, t in enumerate(["Monat", "Jahr", "Rate", "Zinsen", "Tilgung", "Restschuld"]): s.write(5, c, t, head)
rest, sums = K, {}
for m in range(1, years * 12 + 1):
    r, before = m + 6, "$B$1" if m == 1 else f"F{m + 5}"          # r: row in Excel, counted from 1
    interest = rest * q; paid = rate - interest; rest -= paid
    y = (m - 1) // 12 + 1; a, b = sums.get(y, (0, 0)); sums[y] = (a + interest, b + paid)
    s.write(r - 1, 0, m); s.write(r - 1, 1, y)
    s.write_formula(r - 1, 2, "=$B$4", eur, rate); s.write_formula(r - 1, 3, f"={before}*$B$2/12", eur, interest)
    s.write_formula(r - 1, 4, f"=C{r}-D{r}", eur, paid); s.write_formula(r - 1, 5, f"={before}-E{r}", eur, rest)
last = years * 12 + 6; s.freeze_panes(6, 0); s.autofilter(5, 0, last - 1, 5)
j = wb.add_worksheet("Jahre"); j.set_column("A:C", 15)
for c, t in enumerate(["Jahr", "Zinsen", "Tilgung"]): j.write(0, c, t, head)
for y, (a, b) in sums.items():
    j.write(y, 0, y)
    for c, col, v in ((1, "D", a), (2, "E", b)): j.write_formula(y, c, f"=SUMIF(Plan!$B$7:$B${last},A{y + 1},Plan!${col}$7:${col}${last})", eur, v)
ch = wb.add_chart({"type": "column", "subtype": "stacked"})
for c in (1, 2): ch.add_series({"name": ["Jahre", 0, c], "categories": ["Jahre", 1, 0, years, 0], "values": ["Jahre", 1, c, years, c]})
ch.set_title({"name": "Zinsen und Tilgung je Jahr"}); ch.set_size({"width": 620, "height": 320}); j.insert_chart("E2", ch)
wb.close(); print("ok", last - 6, "Monate, Rate", round(rate, 2))
```

Formulas in English with commas (`=SUM(A1:A9)`, `=IF(A1>0,1,0)`), also for a German Excel. A formula must work when an input changes: refer to the input cells. Rows and chart ranges are made for the values given (here 15 years); do not build dynamic ranges or named formulas for other sizes, say in one sentence that another term needs a new file. What the library writes is right: no unpacking of the .xlsx, no look into its XML.

## Change an Excel file – one script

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
