---
name: uebersetzen
description: Translate a Word, PowerPoint, Excel, PDF or text file, a photo or a scanned letter into another language and keep its layout (pictures, tables, formatting). Use it when the user asks to translate a document or file, e.g. "übersetze die Datei ins Englische", "Dokument auf Französisch". Not for a short text in the chat: translate that directly.
---

# Translate a document

A script cuts the document into numbered pieces, you translate the pieces, the script writes them back into a copy. Never change the original.

- **Script:** `python scripts/uebersetzen.py` – if it does not start (»not found«, »Python wurde nicht gefunden«), do not look for another Python or search the disk: say in one line that translations are not ready on this device yet.
- **Work folder:** a new folder in your helper folder of this chat (not beside the document, not in the skill folder).

## Steps

1. `python scripts/uebersetzen.py extract "<document>" "<work folder>"` – prints `parts` and `pieces`. Supported: .docx .pptx .xlsx .pdf .txt .md and pictures .png .jpg .heic .tif .bmp (the text is recognised on this computer or the company's server). On `"ok": false` tell the user the `error` and stop.
2. `read` the parts (never `cat`) – up to six **in one message, all calls at once** – then translate every piece and `write` for each `teil-N.json` its `uebersetzt-N.json`, again all in one message, directly (no program that puts them together), into the work folder as one JSON object `{"<id>": "<translation>", …}` with every id of that part.
   - Translate `text`. Keep the marks `⟦1⟧…⟦/1⟧` exactly (these characters, not `[1]`) around the matching words: they carry bold, italic and links. If a mark cannot stay, translate `plain` instead.
   - `context` (short Excel cells, sheet names) says what the piece is about: use it for the right term, do not translate or copy it. A sheet name stays short (≤ 31 characters).
   - Keep amounts, percentages, dates, numbers, IBAN, BIC, codes, § references, e-mail and web addresses character for character as in the original (`15.02.2027` stays `15.02.2027`, `12.345,67` stays). Do not translate names of people, streets, companies or banks (`Musterbank` stays `Musterbank`). Keep placeholders like `[[PERSON_1]]` exactly as they are.
   - Only the translation – no notes, no quotes around it.
3. `python scripts/uebersetzen.py check "<work folder>"` – lists `missing` ids. Translate those and write them in a further `uebersetzt-N.json`.
4. `python scripts/uebersetzen.py apply "<document>" "<work folder>" "<target>"` – target beside the original, named `<name> (<language>).<ext>`; a PDF stays `.pdf` (pictures, lines, fonts, sizes and colours stay; a little smaller where needed; scanned pages are recognised and translated); a picture stays a picture (HEIC becomes `.jpg`) or becomes `.pdf`; `.docx` only if the user asks for Word. The script never overwrites a file; choose another name if it exists.
5. Tell the user the path of the new file in one sentence; if `apply` prints a `note`, add it.

More than six parts: six at a time. Repeated passages come only once; the script fills in the others. When `apply` says `"ok": true` you are done: do not open or check the result.
