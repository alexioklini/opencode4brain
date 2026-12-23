---
name: llm-wiki
description: Knowledge collections (Wissen) – folders and files made searchable, optional summary pages. Use to search or answer from the user's knowledge, make a folder searchable, add sources, or write summaries ("was steht in …", "mach diesen Ordner durchsuchbar", "fasse die PDFs zusammen").
---

# Knowledge collections

Every command is `python scripts/wiki.py <command>` – exactly this line, from any folder; never search for wiki.py. If it does not start (»not found«, »Python wurde nicht gefunden«), do not look for another Python or search the disk: say in one line that Wissen is not ready on this device yet. Below, `wiki.py X` means this command. `--json` gives machine output, `--wiki NAME` names the collection.

A **collection** has one storage location (`index.md` pages, `files.md` file list, `log.md`, page folders, `.wiki-cache/`) and **sources** (folders or files) that are read where they lie, never copied. Every collection lists and converts its files; **summary pages exist only for file kinds or files the user chose**, never for everything.

Rules:

- **Read the text version, never the original.** `read` gives nothing for PDF or Office. Hits, file lists and source pages name the text as `Text:`; for a text file it is the file itself.
- **Answer from the collections, not from the web.** A question about the user's knowledge (Handbuch, Produkte, Richtlinien …) is never looked up with web search; when `search` finds nothing, say so and name what was searched.
- **Originals are never edited, moved or renamed.**
- **Rights first.** Before writing `guard --right write --wiki NAME`; reading needs no check of its own, `search` and `files` refuse by themselves. Exit 3 = denied: say which right is missing.

## Which collections

The chat's collections are listed in a system note and by `wiki.py chat`. `search` and `grep` cover exactly these. Others only when the user asks: `--with NAME`, `--on-demand` (all on-demand ones), `--all`, or `--wiki NAME` (only that one). A collection that is not on in this chat is refused (exit 2, `off_in_chat`) – use it only when the user wrote its name in their own message, then add `--named`. Otherwise it is the user's choice: do not try other switches or paths, and do not look for its files, folders or sources (`grep`, `find`, `ls`, the web); answer from what you have and tell the user which collection to switch on above the chat (Wissen). Write commands without `--wiki` take the one writable collection of the chat; with several they stop with exit 2 and the names – then ask which one. Never write into a collection that is not in the chat.

`wiki.py list` shows all collections (visibility `always` = every chat, `on-demand` = when chosen), rights and counts.

## Make a folder searchable

```bash
python scripts/wiki.py init --name "Projekt X"                       # stored in ~/Wissen/Projekt X
python scripts/wiki.py source add "<folder or file>" --wiki "Projekt X" [-v]
```

A storage location is an empty folder of its own (`init PATH` refuses anything else), never the source folder. Filters of a source: `--no-recursive` (no subfolders), `--exclude DIR` (repeatable), `--types only|except --kinds pdf,word`, `--max-size MB` (50). Change later with `source set PATH …` (`--recursive`, `--clear-exclude`, `--types all`), drop with `source remove PATH`. Kinds: pdf, word, excel, ppt, mail, text, image, code. Afterwards say how many files are listed and how many gave no text. `sources` shows sources, filters and reachability.

Run `sync --wiki NAME` when you start working with a collection: cheap; it takes in new, changed and removed files. Without `write` it says so and exits 0 – go on reading.

## Answer a question

A question about a collection as a whole ("worum geht es in …", "was steht im Wissen"): do not search for the words of the question and do not ask which document. Run `files` (and read `index.md` if there is one), skim the titles and the start of a few texts, and answer with a short overview of the topics, naming some files.

1. `wiki.py search "<words>"`. One call with the words of the question finds pages, files by name and headings, and the files whose text holds the words, with the lines to read. Mostly that is all you need: no `chat`, `guard`, `list`, `sync` or `files` before it. Nothing fitting: once more with other words, then `grep "<pattern>"`; still nothing: say so.
2. Read the `Text:` path of the best files (long texts at the lines named) and the candidate pages with their `[[links]]`. As soon as the question is answered, answer.
3. Answer with `[[wikilink]]` citations or the file name and its `Original:` link; name the collection. Where nothing covers it, say so; mention collections the last line of `search` lists as not in this chat.
4. Offer to keep a substantive answer as `synthesis/<slug>.md` (needs `write`).

A scan is listed under `files --unreadable` while OCR is off: say so, do not read it as an image.

## Summaries – only on request

```bash
python scripts/wiki.py summaries --wiki N --kinds pdf,word     # kinds to summarise ('' = none)
python scripts/wiki.py summaries --wiki N --pick "<file>"      # single files (--unpick)
python scripts/wiki.py pending --wiki N                        # what to write: old (file changed) and miss (no page)
python scripts/wiki.py files --wiki N --status ok|old|miss|none
```

Write pages only for `pending` files or files the user names; for many, 10–20 per pass, smallest first. Per file:

1. Read its `Text:`; above ~5,000 words headings first. For one file give three or four takeaways first.
2. Read `index.md` and the pages the file touches.
3. Write `sources/<slug>.md`:

   ```yaml
   ---
   type: source
   title: "Original title"
   raw: "<absolute or UNC path of the original, exactly as `pending` shows it>"
   updated: YYYY-MM-DD
   tags: [tag1, tag2]
   ---
   ```

   Body: key claims, conclusions, open questions; end with "Where this fits" linking affected pages. `raw` links page and file; `updated` makes the status `ok`.
4. Touch entity/concept pages with targeted edits (a sentence plus `[[sources/<slug>]]`); create a page only for a first-class topic, with an inbound link.
5. Append `## [YYYY-MM-DD] ingest | <title>` to `log.md`.
6. Run `relink --wiki N` and `reindex --wiki N` (writes `Original:`/`Text:` lines, `index.md`, `files.md`).

By kind: **tables** – header, ~20 rows, row count, columns and units, never the whole table; **code** – one page per component (purpose, entry points, data, dependencies, file and line range); **mail** – add `from`, `to`, `date`; attachments lie in the folder beside the mail's text; **not UTF-8** – transcode a working copy into `.wiki-cache/text/`. With OCR (`ocr: <model>` in `list`) re-check numbers and names.

## Upkeep

`status --wiki N` (counts, sources, last sync) · `lint --wiki N` (broken links, orphans, frontmatter, size; propose fixes, never rewrite silently) · `stats`. Own collections: `config --wiki N --search always|on-demand`, `config --wiki N --description "one line"`, `rename OLD NEW` (never `mv` the folder), `register NAME PATH`, `unregister NAME`. Central (`global`, `team`) entries are read-only here (exit 3). Rights: `permissions --wiki N`; `grant --wiki N --user U --read --no-write` edits the collection's `.wiki-policy.json`. Old corpora and wikis: `migrate`.

## Conventions

Slugs lowercase ASCII with hyphens; dates `YYYY-MM-DD`; one topic per page, split above ~400 lines; frontmatter `type`, `title`, `tags`, `updated` on every page. Links `[[sources/slug]]` or `[[slug]]`. Summarise and cite, do not paste. Page prose is not ground truth: re-read the text before changing a claim. In a shared collection append to `log.md` and never delete others' pages.
