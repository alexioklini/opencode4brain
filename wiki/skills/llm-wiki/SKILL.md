---
name: llm-wiki
description: Lightweight Markdown knowledge base for OpenCode. Create one shared wiki plus private wikis per working directory; bulk-import a folder or network share; ingest PDFs, Office files, Outlook .msg, text, CSV, XML and source code (Python, HTML, SQL, JCL/REXX/COBOL, DB2 scripts) into linked Markdown pages, then answer questions with citations. Converts .pdf/.docx/.xlsx/.pptx/.msg with markitdown before reading. Also keeps a project corpus: the files of a folder, converted and listed without written pages, found by file name. Trigger on "create a wiki", "import this share", "add this to my wiki", "ingest", "what does the wiki say", "lint the wiki", "create a corpus for this folder", "lege einen Korpus an", "which files do we have on X".
---

# LLM Wiki (lightweight)

A small, local, Markdown-only knowledge base. No embeddings, no vector database, no graph server: pages are plain files, retrieval is index-first plus keyword search, and Office/PDF sources are converted with markitdown before they are read. Text, CSV, XML and source code are read directly.

## Where the wiki lives

Several wikis can coexist: one shared wiki for all users, one per project, additional private ones by name. Resolve the target wiki in this order:

1. a name or path the user states ("im Kunden-Wiki", "in ~/wiki"),
2. `--wiki NAME|PATH` or the `LLM_WIKI` env var,
3. the nearest project config (see below),
4. the pinned selection from `wiki.py use` (persisted in the registry),
5. the nearest `wiki/` or `.wiki/` directory from the current working directory upwards,
6. the registry default (usually the shared or global wiki),
7. `~/wiki`.

**Project config** — the nearest file walking up from the working directory:

```json
// .opencode/llm-wiki.json, llm-wiki.json or .wiki.json
{ "wiki": "projekt-x" }
```

```json
{ "path": "wiki" }
```

Relative paths resolve against the project root. For compatibility, `.opencode/config.json` is also read, but only its `llmWiki` block (`{"llmWiki": {"wiki": "..."}}`); OpenCode itself does not read that file — its own config is `opencode.json(c)`.

A project config beats `use`, so a repository can pin its wiki; `--wiki` and `LLM_WIKI` still win. `python scripts/wiki.py use NAME` pins every later call to one wiki until `python scripts/wiki.py use auto`. `python scripts/wiki.py list` shows all wikis with scope, search mode and read/write/create rights and marks the default (`*`) and the active one (`>`).

This resolves the one **active** wiki: the target of every write (ingest, edits, synthesis pages). Reading is wider, see "Which wikis a search covers". If a write could target two wikis, ask which one and offer the list. Never write into a wiki other than the active one by accident, and never write into a `global` or `team` wiki unless the user names it.

## Create a wiki

Creating a wiki is a first-class operation, not a prerequisite the user has to run by hand. When the user says "erstelle ein Wiki", "create a wiki", "init wiki" or asks for one implicitly (first ingest, no wiki present), do it right away:

1. Ask exactly one question: **shared for all users**, **personal global**, or **in this project** (default suggestion is this project when the user is inside a repo, otherwise personal).
2. Create it:

   ```bash
   python scripts/wiki.py init --shared --name shared     # C:\Users\Public\llm-wiki, all users
   python scripts/wiki.py init --global                   # ~/wiki, this user, all projects
   python scripts/wiki.py init --name projekt-x           # ./wiki, registered as projekt-x
   python scripts/wiki.py init D:\pfad\zum\wiki --name kunde-a
   ```

3. Confirm the path in one sentence and continue with the user's actual request (ingest or query). Do not stop at "wiki created".

`init` is idempotent: it never overwrites existing pages, `index.md` or `log.md`.

## Corpus: the files of a folder, without pages

A corpus is the second kind of project next to a wiki. It takes in the files of a folder, converts them to text and lists them. No page is written, no summary, no model is involved, so taking in a folder costs nothing. It sits in the same lists (global, team, private) with the same search modes and rights as a wiki; `list` shows `corpus` in its `kind` column.

Use a corpus when the user wants to work with the files of a folder as they are ("lege einen Korpus für diesen Ordner an", "nimm den Ordner als Korpus auf"). Use a wiki when the user wants knowledge written up in linked pages. When it is unclear, ask once.

```bash
python scripts/wiki.py init --corpus --name projekt-x          # ./.wiki in the current folder
python scripts/wiki.py init D:\pfad\korpus --corpus --name kunde-a
python scripts/wiki.py import "<folder>" --wiki projekt-x       # convert and list; one folder per corpus
python scripts/wiki.py sync --wiki projekt-x                    # look at the folder again
python scripts/wiki.py search "<words>"                         # files, with the text to read
python scripts/wiki.py files --wiki projekt-x                   # all files (--offset N for the next 50)
python scripts/wiki.py files --wiki projekt-x --unreadable      # files that gave no text, and why
```

1. **Create and take in.** The user names the folder in the chat. Run `init --corpus --name <name>` (in the folder itself: the corpus then lives in `.wiki` there and never takes itself in), then `import <folder> --wiki <name>`. After the import there is nothing to write: tell the user how many files are listed and how many gave no text, and go on with their request.
2. **At the start of work with a corpus run `sync`.** It converts new and changed files, drops files that are gone and rewrites the list. It is cheap: unchanged files are not read again. A folder that cannot be reached (share offline) keeps its files in the list. `sync` only does something for users with `write`; for everybody else it says so and exits 0 – then simply go on reading.
3. **Find files with `search`.** For a corpus the search looks at file name, folder, title and headings – **not at the content** – and answers with a list of files, no excerpts. You choose which file to read. Search with words that would be in a file name or title ("angebot 2025", "mietvertrag"), not with the question itself. No hit: look through `files`, or as an explicit second step search inside the texts with `python scripts/wiki.py grep "<pattern>"`.
4. **Read the path given as `Text:` with `read`** – never the original. A PDF or Office file gives `read` nothing; `Text:` is its converted text. For a text file `Text:` is the file itself. Read long texts in parts.
5. **Cite the file by its name and its `Original:` link**, not by the path of the converted text.
6. **Never write pages into a corpus** (no `sources/`, no `synthesis/`, no edits to `index.md` or `log.md`; the script keeps both). If the user wants written knowledge, offer a wiki.

Scans follow the central `ocr` setting like in a wiki: with `reject` a scanned PDF is listed under `files --unreadable` and is not readable; say so, do not read it as an image. Remove a folder from a corpus with `sync --drop <folder>`.

`import` and `sync` also announce the texts to the PII vault service when it is configured, so that reading them in a chat costs no detection (`pii:` line in the output). That is an extra: without the service, or with `--no-pii`, everything else works the same. `sync` on a wiki does only this announcing.

## Wiki lists: global, team, private

In an organisation the registry file `~/.config/opencode/llm-wiki.json` only points at list files:

```json
{
  "sources": [
    { "file": "\\\\server\\share\\llm-wiki\\global.json", "scope": "global" },
    { "file": "\\\\server\\share\\llm-wiki\\team-vertrieb.json", "scope": "team" },
    { "file": "llm-wiki.private.json", "scope": "private" }
  ],
  "default": "handbuch",
  "permissions": { "create": true }
}
```

A list file names wikis and says how each takes part in searches:

```json
{
  "scope": "team",
  "wikis": {
    "vertrieb":  { "path": "\\\\server\\wiki\\vertrieb" },
    "angebote":  { "path": "\\\\server\\wiki\\angebote", "search": "on-demand",
                   "permissions": { "write": false } }
  }
}
```

- `global` and `team` lists are maintained centrally and rolled out. They are read-only for the user: `config`, `register` and `unregister` refuse to change their entries (exit 3). Which teams a user belongs to is decided by which team lists the registry file names.
- The `private` list is the user's own (`llm-wiki.private.json` next to the registry file when none is named). `init --name`, `register`, `use` and `config` write there; it also keeps the user's `active`, `default` and personal rights. The registry file itself is never written once it has `sources`, so it can be rolled out again at any time.
- Paths may use `~`, `$HOME` or `%USERPROFILE%`; a relative `file` is relative to the registry file. A list that cannot be reached (share offline) is skipped with a warning in `list`; the other lists keep working.
- The same name in two lists: `global` wins over `team`, `team` over `private`; `list` reports the hidden entry.
- `permissions` in the registry file are the general rights; a `false` there cannot be switched on by the user. `permissions` on a central entry are that wiki's rights for everyone.
- Without `sources` the registry file holds the wikis itself, as for a single user.

### Which wikis a search covers

Every wiki has a search mode (`search` in its list entry):

| Mode | Meaning | Default for |
|---|---|---|
| `always` | part of every search | `global`, `team` |
| `on-demand` | only when asked for | — |
| `active` | only while it is the active wiki | `private` |

```bash
python scripts/wiki.py search "<query>"                    # active wiki + all `always` wikis
python scripts/wiki.py search "<query>" --on-demand        # … plus all `on-demand` wikis
python scripts/wiki.py search "<query>" --with angebote    # … plus the named wikis
python scripts/wiki.py search "<query>" --all              # every readable wiki
python scripts/wiki.py search "<query>" --only-active      # only the active wiki
python scripts/wiki.py search "<query>" --wiki vertrieb    # only this wiki
```

`grep` takes the same switches. A corpus among the searched projects answers with files instead of pages, in a block of its own below the pages (see "Corpus"). With more than one wiki every hit is prefixed with `[name]`, and the last line names what was searched and which `on-demand` wikis were left out. The user sets the mode of an own wiki with `/wiki mode NAME always|on-demand|active` in the chat or `python scripts/wiki.py config --wiki NAME --search always|on-demand|active`; central entries keep the mode from their list. When the user asks in plain words ("nimm mein Notizen-Wiki immer in die Suche"), run that command for them.

Start with the plain search. Add `--on-demand` only when the first result does not answer the question or the user asks for more, and say that you widened the search. Do not use `--all` unless the user asks for everything.

## Several wikis

| Kind | Where | Registry name |
|---|---|---|
| Shared, all users | `C:\Users\Public\llm-wiki` | `shared` |
| Personal, all projects | `~/wiki` | `global` |
| Project | `<project>/wiki` (auto-detected from subfolders) | any, optional |
| Extra private | any path | via `init --name` / `register` |

- `python scripts/wiki.py list` shows all registered wikis, scope, read/write/create rights, page count and the current one; `which` prints the resolved root; `use NAME|auto` pins or unpins the target for all later calls.
- `python scripts/wiki.py search "<query>"` covers the active wiki and all `always` wikis and labels each hit with its wiki name; see "Which wikis a search covers".
- A shared wiki is a commons: append to `log.md` instead of rewriting it, never delete other users' pages, and end log lines with the author, e.g. `## [2026-11-27] ingest | Titel [aklinsky]`.
- Nothing is locked. Two simultaneous writes can overwrite each other: re-read a page immediately before a targeted edit, prefer appends for index/log, and put the shared wiki in git or on a versioned file share if several people write often.
- Names win over paths only when they match a registry entry; otherwise the value is treated as a path.
- Rename a wiki with `python scripts/wiki.py rename OLD NEW` (chat: `/wiki rename OLD NEW`). It renames the list entry and keeps `default` and `active` pointing at it. The folder is renamed too when it carried the old wiki name (`…/notizen` → `…/merkzettel`); a folder with another name, such as `wiki` inside a project, stays unless `--folder NAME` is given, and `--keep-folder` never touches it. Paths in the conversion cache are repaired. Never rename a wiki folder with `mv` or the file manager: the list entry and the cache would point at the old place. Entries from global and team lists are renamed by their maintainer with `--list FILE`; for the user the command refuses them (exit 3).

## Permissions

Three rights, checked by `wiki.py` and honoured by the agent:

| Right | Covers |
|---|---|
| `read` | searching, reading pages, answering questions |
| `write` | ingest, edits, deletions, policy changes in an existing wiki |
| `create` | creating new wikis (`init`) |

Rights apply on two levels:

1. **General** — the user's default for every wiki.
2. **Per wiki** — an override for one wiki; it replaces the general value, so it may also *loosen* it (e.g. read-only everywhere except your own project wiki).
3. **Wiki policy** — `<root>/.wiki-policy.json`, set by the wiki owner. It is a ceiling: a deny there always wins over both user levels.

**User config** — `~/.config/opencode/llm-wiki.json` (this user):

```json
{
  "permissions": { "read": true, "write": true, "create": true },
  "default": "shared",
  "wikis": {
    "projekt": { "path": "C:\\work\\projekt\\wiki", "scope": "private" },
    "shared":  { "path": "C:\\Users\\Public\\llm-wiki", "scope": "shared",
                 "permissions": { "write": false } }
  }
}
```

**Wiki policy** — `<root>/.wiki-policy.json` (one file per wiki, managed by whoever owns it):

```json
{
  "default": { "read": true, "write": false },
  "users": { "aklinsky": { "read": true, "write": true } }
}
```

Check and change rights:

```bash
python scripts/wiki.py permissions --wiki shared        # effective rights + origin
python scripts/wiki.py guard --right write --wiki .     # exit 3 = denied

python scripts/wiki.py config --no-write                # general: read-only everywhere
python scripts/wiki.py config --wiki projekt --write    # exception: writable in projekt
python scripts/wiki.py config --no-create               # may not create wikis
python scripts/wiki.py config --default shared          # default wiki

python scripts/wiki.py grant --wiki shared --user gast --read --no-write
python scripts/wiki.py grant --wiki shared --no-write   # all users
```

`create` is only evaluated against the general level; `grant` manages `read`/`write` in the central wiki policy. A policy deny also blocks `grant` for that user, so lifting a deny on yourself requires editing `.wiki-policy.json` as the wiki owner (or an admin). Before every ingest or edit run `guard --right write`; before answering run `guard --right read`. On exit 3 do not touch the wiki: explain which right is missing and which config file to change.

This is a guardrail, not a security boundary — plain Markdown stays reachable outside the CLI. For hard limits use NTFS ACLs:

```powershell
icacls "C:\Users\Public\llm-wiki" /grant:r "Gast:(OI)(CI)RX"
icacls "C:\Users\Public\llm-wiki\.wiki-policy.json" /inheritance:r /grant:r "Administratoren:(F)" "Gast:(R)"
```

## Layout

```
<root>/
  index.md      entry point: one line per page
  log.md        append-only operations log
  sources/      one summary page per ingested source
  entities/     people, organisations, products, documents
  concepts/     methods, ideas, frameworks
  synthesis/    answers worth keeping
  raw/          immutable source files (never edited)
  .wiki-cache/  markitdown output (derived, deletable)
  .wiki-policy.json  per-wiki read/write policy (shared wikis)
```

## Ingest a source

1. Resolve the wiki and run `python scripts/wiki.py guard --right write --wiki <root>`. On exit 3 the wiki is read-only: answer from it and stop. Then place the source: copy it into `<root>/raw/` when the wiki should be self-contained, otherwise leave it where it is and record the absolute path in `raw:`.
2. Convert Office, PDF and Outlook sources before reading:

   ```bash
   python scripts/markitdown_convert.py "<file>" --json
   ```

   - `.pdf .docx .doc .xlsx .xls .pptx .ppt .odt .ods .odp .rtf .epub` → read the `markdown` path from the JSON.
   - `.msg` → subject, participants and body plus attachments; Office/PDF attachments are converted automatically and listed under "Anhänge" in the mail Markdown.
   - Everything else (text, CSV, XML, code) comes back with `"reason": "text-source"`: read the original file.

   Results are cached by content hash, so re-reads are free. Never read Office/PDF files directly.

   **Scans** (a PDF without a text layer, or an image file) follow the central `ocr` setting in `llm-wiki.json`:
   - `reject` (default): the converter fails with "OCR is switched off" for a PDF, or returns `"reason": "ocr-disabled"` for an image. Tell the user the file is a scan and that OCR is not enabled; do not read the file yourself as an image, do not guess its content and do not send it to a model on your own.
   - `router`: the converter sends each page to the configured vision model through the LLM router and returns `"kind": "ocr"` with the Markdown path. Image files (`.png .jpg .jpeg .tif .tiff .bmp .webp .gif`) are then accepted like PDFs. Treat OCR text as less reliable than a text layer: say in the source page that it comes from OCR (`ocr: <model>` in the frontmatter) and re-check numbers, names and tables that matter.
   `python scripts/wiki.py list` shows the current setting in its `ocr:` line. Changing it is the administrator's job, not yours.
3. Read the source. If it is longer than ~5,000 words, read the headings first and then go section by section; never load a huge source in one pass.
4. Give the user three or four takeaways before writing anything.
5. Survey the wiki: read `index.md` to find existing pages the source touches, then read those pages. `python scripts/wiki.py search "<key terms>" --wiki <root>` is a fallback, not the default.
6. Write `sources/<slug>.md`:

   ```yaml
   ---
   type: source
   title: "Original title"
   authors: ["..."]
   url: "https://..."        # if applicable
   raw: "raw/<slug>.<ext>"   # or the absolute/UNC source path for in-place sources
   ingested: YYYY-MM-DD
   updated: YYYY-MM-DD
   tags: [tag1, tag2]
   ---
   ```

   Body: key claims, method, conclusions, open questions. End with a "Where this fits" section linking the affected pages.
7. Update touched entity/concept pages with targeted edits only (add a sentence plus a `[[sources/<slug>]]` citation). Do not rewrite whole pages.
8. Create pages only for first-class topics. Every new page needs at least one inbound link.
9. Add one line per new page to `index.md`: `- [[path]] — one-sentence summary` (or run `wiki.py reindex`).
10. Append to `log.md`: `## [YYYY-MM-DD] ingest | <title>` (add `[<user>]` in a shared wiki).
11. Run `python scripts/wiki.py relink --wiki <root>` so every source page and every concept's "Quellen" list links the original file, then `reindex`.
12. Tell the user what was created or changed, and flag contradictions and follow-ups.

### Text, data and code sources

`.txt .md .rst .log .csv .tsv .xml .json .yaml .ini .properties .html .css .py .sql .ddl .jcl .cbl .cob .rexx .sh .ps1` and similar plain-text files need no conversion. They are raw sources too: never edit them, write a summary page instead.

- **Text, XML, config**: read the file; summarize purpose, structure (elements, keys, namespaces), and the parts that matter. Quote only short excerpts.
- **CSV/TSV**: do not load a large table whole. Read the header, ~20 sample rows and the row count; document columns, units, key columns, gaps and quirks. Quote only representative rows.
- **Code** (Python, HTML, SQL, JCL, REXX, COBOL, DB2 DDL, shell/PowerShell): create one source page per component with purpose, entry points, inputs/outputs, data touched (files, tables, jobs, queues), external dependencies and risks. Cite `raw/<file>` and, where useful, line ranges (`raw/job.jcl:40-88`). Split multi-file programs into one page per module and link them.
- **Encoding**: if a file is not UTF-8 (Windows-1252, EBCDIC), transcode a working copy into `.wiki-cache/text/` and read that; keep `raw/` untouched. For EBCDIC use `iconv -f IBM-1141 -t UTF-8` (or the matching code page).

### Email sources (.msg)

- Add `from`, `to` and `date` to the source page frontmatter; `raw:` points at the `.msg` file.
- Summarize subject, participants, decisions, deadlines and action items. Keep forwarded documents as separate sources.
- Attachments live under `<root>/.wiki-cache/parsed/<slug>.<hash>/attachments/`; converted ones are linked from the mail Markdown. Copy an attachment that matters into `raw/` and ingest it as its own source.
- An email proves what was said, not that it is true: cite the original document for factual claims.


## Ingest a file, folder or share

One command prepares the source; you then write the pages in the same turn. It scans, converts and records what to ingest — it does not write wiki pages itself.

```bash
python scripts/wiki.py ingest "\\\\server\\share\\abteilung" --wiki . --dry-run
python scripts/wiki.py ingest "\\\\server\\share\\abteilung" --wiki .
```

`ingest` accepts a single file or a whole tree (alias: `import`). There is deliberately no second manual step: after the command, continue with the page writing below without asking the user to run anything else.

- `raw:` in the source pages points at the original absolute/UNC path; the share stays the single source of truth.
- Only converted Markdown is cached locally, in `<root>/.wiki-cache/parsed/`; text and code are read in place.
- Duplicates are detected by SHA-256 across runs (`<root>/.wiki-cache/imports/index.json`); `~$` lock files, hidden/system folders, unsupported extensions and files above `--max-size` (default 50 MB) are skipped.
- A manifest is written to `.wiki-cache/imports/import-<timestamp>.json` with `source`, `raw`, `markdown`, `kind` and `status` per file.
- `--copy` copies into `raw/` first, for a self-contained wiki (offline use, share retired).
- `--limit N` is a smoke test; re-running only adds new or changed files.
- `-v` prints per-file progress (scan, convert, skip) on stderr; `--json` stays clean on stdout. The agent should relay that progress in its own messages, because OpenCode shows tool output collapsed, not as a live stream.

Then write the pages from the manifest in batches:

1. Read the manifest and process 10–20 files per pass, smallest first. Reuse the normal ingest steps, but keep bulk mode concise: shorter summaries, fewer new concept pages, one `## [date] import | <source> (<n> files)` log line per batch.
2. For hundreds of files, ask the user for priority folders or extensions first instead of writing hundreds of pages; offer a per-folder overview page as the entry point.
3. The manifest is operational data and never belongs in the index.
4. After the batch run `python scripts/wiki.py relink --wiki <root>` and `reindex --wiki <root>` so the new pages link the original files and appear in the index.


## Answer a question

1. Run `python scripts/wiki.py guard --right read --wiki <root>`. Exit 3 means no access: explain it, do not read the files.
2. Read the active wiki's `index.md` first; never grep the wiki blindly. Then run `python scripts/wiki.py search "<key terms>"` once: it also covers the `always` wikis (global and team), whose pages you would otherwise miss. `Wiki:` in each hit is the page path inside the wiki named in `[brackets]`; take that wiki's root from `python scripts/wiki.py list`. Hits under `files` come from a corpus: read their `Text:` path (see "Corpus").
3. Read only the candidate pages and follow the `[[links]]` that matter. A wiki that was skipped for missing read permission stays unread. When a page is not enough and you need the source itself, read the path given as `Text:` (in the search hit and in the source page), never the original PDF or Office file.
4. Answer with `[[wikilink]]` citations and name the wiki when a page is not from the active one (`[[concepts/reisekosten]]` in `handbuch`). If the wikis lack coverage, say so instead of guessing; mention `on-demand` wikis the search left out.
5. Offer to keep a substantive answer as `synthesis/<slug>.md`, linked from the index and the log (needs `write`).

## Health check

```bash
python scripts/wiki.py status [--wiki <root>] [--json]   # pages, last import, recent activity
python scripts/wiki.py lint --wiki <root>                # exit 1 on structural errors
python scripts/wiki.py stats --wiki <root>
```

`status` is the quick dashboard: the active wiki with its origin (global, team, private) and search mode, page counts, words, links, broken links, orphans, cache size, every wiki with origin, search mode and whether a plain search covers it, the OCR setting, last import with counters, the newest `log.md` entries and the most recently changed pages. The global OpenCode command `/wiki` runs it and summarizes the result; `/wiki use <name>` switches the active wiki, `/wiki use` lists the candidates, `/wiki list` shows the rights table, `/wiki search <terms>` searches, `/wiki lint` checks.

`lint` reports broken and ambiguous `[[wikilinks]]`, orphan pages, missing frontmatter or `type`, oversized pages (soft 400 / hard 800 lines) and stale `updated` dates. Present findings as proposed fixes; never rewrite the user's pages silently.

## Conventions

- Slugs: lowercase, hyphens, ASCII (`privatbank-jahresbericht-2025`).
- Frontmatter on every page: `type`, `title`, `tags`, `updated`. Source pages also carry `raw` and `ingested`.
- Links: `[[sources/slug]]`, optionally `[[sources/slug|Short label]]`. A bare `[[slug]]` works when the filename is unique.
- One topic per page. Split above ~400 lines.
- Raw sources are immutable: cite them, never edit them.
- In-place sources keep their absolute or UNC path in `raw:`; never move, rename or edit them.
- Every source page carries a clickable `- **Original:** [file](file://…)` line, and concept "Quellen" list both the wiki page and the original file. `wiki.py relink` generates those links (drive letters are resolved to the UNC share, e.g. `file://server/share/...`).
- `relink` also writes `- **Text:** \`.wiki-cache/parsed/…\`` below the Original line of a source page whose original was converted: the path, relative to the wiki root, of the text to read instead of the original. `search` and `grep` print the same as `Text:` with the full path.
- `reindex` writes the `[Original](file://…)` link into every index entry, and `search` prints title, `Original:`, `Text:` (when the original was converted) and the wiki page per hit. In user-facing answers lead with the document **title** and the **original link**; the wiki page (`sources/…`) is only a secondary reference for follow-up work inside the wiki.
- Dates: `YYYY-MM-DD`.

## Anti-patterns

- Reading a PDF or Office file directly instead of the markitdown output (the `Text:` path).
- Writing pages or summaries into a corpus, or searching a corpus with a whole question instead of words from a file name.
- Pasting whole source files into wiki pages: summarize and cite path plus line range.
- Rewriting whole pages instead of targeted edits.
- Creating pages nothing links to.
- Treating wiki prose as ground truth: re-read the raw source before changing a claim.
