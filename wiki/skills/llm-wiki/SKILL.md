---
name: llm-wiki
description: Markdown knowledge base and project corpus for OpenCode. A wiki holds knowledge written up in linked pages, built by ingesting files, folders or shares (PDF, Office, Outlook .msg, text, CSV, code); a corpus lists the files of a folder, converted to text, without pages. Use for "create a wiki", "import this share", "add this to my wiki", "what does the wiki say", "lint the wiki", "lege einen Korpus an", "which files do we have on X".
---

# LLM Wiki

Plain Markdown files, no embeddings: retrieval is `index.md` first, then keyword search. Every command is `python scripts/wiki.py <command>`; `--json` gives machine output, `--wiki NAME|PATH` names the target.

Three rules hold everywhere:

- **Read the text version, never the original.** `read` gives nothing for a PDF or Office file. Search hits, file lists and source pages name the text to read as `Text:` (it may lie in the wiki's `.wiki-cache/parsed/` or in `.opencode/files` beside the original). For a text file `Text:` is the file itself.
- **Originals are never edited, moved or renamed.**
- **Rights are checked first.** Before any write run `python scripts/wiki.py guard --right write --wiki <root>`, before answering `guard --right read`. Exit 3 means denied: do not touch or read the wiki, say which right is missing.

## Which wiki

One wiki is **active**: the target of every write. It is resolved in this order: a name or path the user states · `--wiki` / `LLM_WIKI` · the nearest project config (`.opencode/llm-wiki.json`, `llm-wiki.json` or `.wiki.json` with `{"wiki": "name"}` or `{"path": "wiki"}`) · the pin set by `wiki.py use NAME` (`use auto` removes it) · the nearest `wiki/` or `.wiki/` folder upwards · the registry default · `~/wiki`.

`wiki.py list` shows all wikis with kind, scope, search mode, rights and the OCR setting; `which` prints the active root. If a write could go to two wikis, ask which. Never write into a `global` or `team` wiki unless the user names it.

## Create a wiki

Do it when asked or when the first ingest finds no wiki. Ask one question – shared for all users, personal, or in this project (suggest the project inside a repository) – then:

```bash
python scripts/wiki.py init --shared --name shared     # all users of the machine
python scripts/wiki.py init --global                   # ~/wiki
python scripts/wiki.py init --name projekt-x           # ./wiki, registered as projekt-x
python scripts/wiki.py init <path> --name kunde-a
```

`init` never overwrites anything. Confirm the path in one sentence and go on with the user's request.

## Corpus: the files of a folder, without pages

A corpus converts and lists the files of a folder. No page is written and no model is involved. Use it when the user wants to work with the files as they are; use a wiki for written knowledge; ask once when unclear.

```bash
python scripts/wiki.py init --corpus --name projekt-x     # in the folder itself: lives in ./.wiki
python scripts/wiki.py import "<folder>" --wiki projekt-x
python scripts/wiki.py sync --wiki projekt-x              # new, changed and removed files
python scripts/wiki.py search "<words>"
python scripts/wiki.py files --wiki projekt-x             # --offset N: next 50 · --unreadable: no text, and why
python scripts/wiki.py sources --wiki projekt-x           # its folders, reachable or not
```

1. **Create and take in:** `init --corpus`, then `import`. Afterwards say how many files are listed and how many gave no text.
2. **Run `sync` when you start working with a corpus.** It is cheap. Without `write` it says so and exits 0; go on reading. `sync --drop <folder>` removes a folder.
3. **`search` looks at file name, folder, title and headings, not at the content,** and answers with files, no excerpts. Search with words a file name or title would hold ("angebot 2025"), not with the question. No hit: `files`, or search inside the texts with `wiki.py grep "<pattern>"`.
4. **Read the `Text:` path** of the file you choose, long texts in parts.
5. **Cite the file by name and its `Original:` link.**
6. **Never write into a corpus** (no pages, no edits to `index.md` or `log.md`). For written knowledge offer a wiki.

A scan is listed under `files --unreadable` while OCR is off: say so, do not read it as an image.

## Lists and search scope

Wikis come from lists: `global` and `team` lists are maintained centrally and are read-only here (`config`, `register`, `unregister`, `rename` refuse their entries with exit 3); the `private` list is the user's own. `list` warns about a list that cannot be reached.

Every wiki has a search mode: `always` (default for global and team), `on-demand`, `active` (default for private: only while it is the active wiki).

```bash
python scripts/wiki.py search "<query>"                 # active wiki + all `always` wikis
python scripts/wiki.py search "<query>" --on-demand     # … plus `on-demand` wikis
python scripts/wiki.py search "<query>" --with a,b      # … plus the named ones
python scripts/wiki.py search "<query>" --all | --only-active | --wiki NAME
```

`grep` takes the same switches. Hits carry `[wiki name]`; corpus files come in a block of their own; the last line says what was searched and which `on-demand` wikis were left out. Start with the plain search; widen with `--on-demand` only when it does not answer the question, and say so. `--all` only when the user asks for everything.

The user's own wikis: `config --wiki NAME --search always|on-demand|active` sets the mode; `rename OLD NEW` renames entry and folder (never rename a wiki folder with `mv`); `register NAME PATH` / `unregister NAME`.

## Permissions

`read` (search, read, answer), `write` (ingest, edit, delete), `create` (`init`). A general value per user, an override per wiki, and the wiki's own `.wiki-policy.json` as a ceiling whose deny always wins.

```bash
python scripts/wiki.py permissions --wiki NAME            # effective rights and where they come from
python scripts/wiki.py config --no-write                  # general; --wiki NAME --write for one wiki
python scripts/wiki.py grant --wiki NAME --user U --read --no-write   # the wiki's policy (owner)
```

This is a guardrail, not a security boundary; hard limits are file permissions.

## Layout of a wiki

```
index.md  one line per page          sources/    one page per ingested source
log.md    append-only log            entities/   people, organisations, products
raw/      copied originals           concepts/   methods, ideas
.wiki-cache/  derived, deletable     synthesis/  answers worth keeping
```

## Ingest

One command prepares any source – a file, a folder or a share – and you write the pages in the same turn:

```bash
python scripts/wiki.py ingest "<file|folder|share>" --wiki <root> [--dry-run] [--limit N] [-v]
```

It scans, converts PDF, Office and `.msg` to Markdown, skips duplicates (by checksum), lock files, hidden folders, unknown extensions and files above `--max-size` (50 MB), and writes a manifest `.wiki-cache/imports/import-<time>.json` with `source`, `markdown`, `kind` and `status` per file. It writes no pages; `wiki.py pending --wiki <root>` lists imported sources that still have none. Originals stay where they are (`--copy` puts a copy into `raw/` for a self-contained wiki). A file that already has a Markdown version in `.opencode/files` is not converted again. Relay progress yourself; OpenCode shows tool output collapsed.

Formats: `.pdf .docx .xlsx .xls .pptx .epub .msg`; `.rtf .odt .ods .odp` when the opencode4brain Python environment is installed; `.doc` and `.ppt` usually fail – ask for `.docx`/`.pptx`. Text, data and code are read in place. A failed conversion is in the manifest as `error`.

**Scans** (a PDF without text, image files) follow the central `ocr` setting (`list` shows it). `reject`: the file gives no text – tell the user it is a scan and OCR is off; do not read it as an image or guess. `router`: pages are read by a vision model and the result has `"kind": "ocr"` – note `ocr: <model>` in the page's frontmatter and re-check numbers, names and tables that matter.

Then, per source (for many files: 10–20 per pass, smallest first, shorter summaries; for hundreds ask for priority folders first and offer one overview page per folder):

1. Read the `markdown` path from the manifest; above ~5,000 words headings first, then section by section.
2. For a single source give the user three or four takeaways before writing.
3. Read `index.md` and the existing pages the source touches.
4. Write `sources/<slug>.md`:

   ```yaml
   ---
   type: source
   title: "Original title"
   authors: ["..."]
   raw: "<absolute or UNC path of the original, or raw/<file>>"
   ingested: YYYY-MM-DD
   updated: YYYY-MM-DD
   tags: [tag1, tag2]
   ---
   ```

   Body: key claims, method, conclusions, open questions; end with "Where this fits", linking the affected pages.
5. Update touched entity and concept pages with targeted edits (a sentence plus a `[[sources/<slug>]]` citation); do not rewrite pages. Create a page only for a first-class topic, and give it at least one inbound link.
6. Append to `log.md`: `## [YYYY-MM-DD] ingest | <title>` (one `import | <source> (<n> files)` line per batch; add `[<user>]` in a shared wiki).
7. Run `wiki.py relink --wiki <root>` and `wiki.py reindex --wiki <root>`: they write the `Original:` and `Text:` lines and the index entries.
8. Say what was created or changed; flag contradictions and follow-ups.

By kind of source:

- **CSV/TSV:** never load a large table whole. Header, ~20 sample rows, row count; document columns, units, keys, gaps.
- **Code** (Python, SQL, JCL, REXX, COBOL, DDL, shell …): one page per component with purpose, entry points, inputs and outputs, data touched, dependencies, risks; cite file and line range. One page per module for multi-file programs.
- **Not UTF-8** (Windows-1252, EBCDIC): transcode a working copy into `.wiki-cache/text/` (`iconv -f IBM-1141 -t UTF-8`) and read that.
- **Mail (`.msg`):** add `from`, `to`, `date` to the frontmatter; summarise subject, participants, decisions, deadlines, action items. Converted attachments are linked from the mail's Markdown under "Anhänge" and lie in the folder of the same name beside it; ingest one that matters as its own source. A mail proves what was said, not that it is true.

## Answer a question

1. `guard --right read`. Then read the active wiki's `index.md`, and run `wiki.py search "<key terms>"` once – it also covers the `always` wikis.
2. Read only the candidate pages and the `[[links]]` that matter. When a page is not enough, read the source's `Text:` path. Corpus hits: read their `Text:` path.
3. Answer with `[[wikilink]]` citations; lead with the document title and its `Original:` link, and name the wiki when a page is not from the active one. Where the wikis lack coverage, say so instead of guessing, and mention `on-demand` wikis the search left out.
4. Offer to keep a substantive answer as `synthesis/<slug>.md`, linked from index and log (needs `write`).

## Health check

`wiki.py status` (pages, links, last import, recent activity, all wikis; the command `/wiki` shows it) · `wiki.py lint` (broken and ambiguous links, orphans, missing frontmatter, pages over 400/800 lines, stale dates; exit 1 on errors) · `wiki.py stats`. Present lint findings as proposed fixes; never rewrite the user's pages silently.

## Conventions

- Slugs: lowercase, hyphens, ASCII. Dates: `YYYY-MM-DD`. One topic per page; split above ~400 lines.
- Frontmatter on every page: `type`, `title`, `tags`, `updated`; source pages also `raw` and `ingested`.
- Links: `[[sources/slug]]` or `[[sources/slug|label]]`; a bare `[[slug]]` when the file name is unique.
- Summarise and cite path plus line range; do not paste whole sources into pages.
- Wiki prose is not ground truth: re-read the source before changing a claim.
- A shared wiki is a commons: append to `log.md`, never delete other users' pages. Nothing is locked – re-read a page right before a targeted edit.
