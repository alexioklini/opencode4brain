# opencode4brain

opencode plugin and agents for **llm-router**. The plugin lets the user classify the router's PII findings
as **correct**, **false positive** or **partial false positive**, the same way as in
FM Showcase Web. It works in the opencode **terminal UI (CLI)** and in the
**desktop app**, on macOS and Windows. No opencode fork is needed.

It also ships two agents: **MoA** (expert panel through the router) and **Deep Research**
(see [Agents](#agents)).

Requirements: opencode ≥ 2.4.1, llm-router ≥ 0.1.276, and a router API key with
PII protection.

## How it works

1. opencode sends its session ID with every request. The router keeps a stable PII
   session for each opencode session.
2. With the provider header `x-llmrouter-pii-review: attended`, the router decides at the
   start of every request: if a review screen is open for this session, it holds a request
   with new findings until they are decided.
3. The plugin asks the router about the open session only around a running turn: once
   when a chat is opened, every second while its turn runs and for three seconds after,
   and while the dialog is open or findings wait. An idle chat sends nothing. If findings
   are open, it opens the review dialog and sends a system notification. When everything
   is decided, the request continues.
4. **Once interactive, always interactive.** A chat the plugin has reported in for holds
   for your decisions from then on, without expiry; nothing is decided automatically,
   also when the app is closed or the chat is continued by `opencode run -s`. A request
   that is not decided within two hours ends with an error and the turn stops; the
   findings stay open, so decide them (`/pii`) and send the message again. The limit is
   the router setting `pii_review_timeout_seconds` (0 = no limit). The router remembers
   interactive chats for the 5000 asked about most recently and forgets them on a
   restart; then the next turn waits up to 2.5 s for the plugin to report in again.
5. **Headless** (`opencode run`, scripts, servers): no plugin reports in, so the router
   handles the request like a scheduled run in FM Showcase Web (automatic review). No
   open findings remain and nothing waits. Only the first request of such a session
   waits 2.5 s once for a review client.

If opencode does not tell the plugin whether a turn runs, it asks every second as before.
**`/pii-status`** (palette: "PII-Status") shows which it is: the status opencode reports
for the open chat (läuft, ruht, unbekannt), when the router was last asked and how often
in the last minute, and a one-line verdict. Check it after a minute of idling (expected:
"ruht", at most one ask) and during a long turn (expected: "läuft"). The command asks
nobody; it reads what the plugin counted since it started.

Decisions apply to the current session. With the `user` option, a false positive is
also stored as that user's vote and applies in later sessions.

## Installation

### 1. Plugin

**Option A: from Git (recommended, for the CLI and desktop app together)**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#v0.3.7"
```

The repository is private, so `git` needs access to GitHub (for example through
`gh auth login` or a credential manager).

**Option B: release zip**

Download `opencode4brain-<version>.zip` from
[Releases](https://github.com/alexioklini/opencode4brain/releases) and extract it into
the plugin directory:

| System | Target |
|---|---|
| macOS / Linux | `~/.config/opencode/plugins/` → `~/.config/opencode/plugins/opencode4brain/` |
| Windows | `%USERPROFILE%\.config\opencode\plugins\` → `…\plugins\opencode4brain\` |

### 2. Configuration

Everything goes into **one** file, which the CLI and the desktop app share:
`~/.config/opencode/opencode.json` (Windows: `%USERPROFILE%\.config\opencode\opencode.json`).

**Recommended: [`opencode.example.json`](opencode.example.json) unchanged, URL and key in
two separate files.** The example reads both with opencode placeholders, so the same
`opencode.json` works on every machine and an update is a plain copy:

| File (next to `opencode.json`) | Content, one line |
|---|---|
| `llmrouter.url` | `https://llmrouter.alexklinsky.dev/v1` (or `http://192.168.1.214:8424/v1` in the LAN) |
| `llmrouter.key` | your router API key `lr-…` |

```sh
# macOS / Linux
cd ~/.config/opencode
printf 'https://llmrouter.alexklinsky.dev/v1\n' > llmrouter.url
printf 'lr-…\n' > llmrouter.key && chmod 600 llmrouter.key
```

```powershell
# Windows
cd $env:USERPROFILE\.config\opencode
Set-Content llmrouter.url 'https://llmrouter.alexklinsky.dev/v1' -NoNewline
Set-Content llmrouter.key 'lr-…' -NoNewline
```

Then copy `opencode.example.json` as `opencode.json`. The placeholders are opencode's
own: `{file:name}` reads a file relative to the folder of `opencode.json` (`~/…` = home
folder), `{env:NAME}` an environment variable. The plugin resolves them the same way.
Never commit `llmrouter.key`.

The relevant parts of the example:

```jsonc
{
  "plugins": [{
    // Option A: the Git specifier as installed by `opencode plugin add`
    // Option B: the local path, e.g. "/Users/anna/.config/opencode/plugins/opencode4brain"
    //           or "C:/Users/anna/.config/opencode/plugins/opencode4brain"
    "package": "git+https://github.com/alexioklini/opencode4brain.git#v0.3.7",
    "options": {
      "baseURL": "{file:llmrouter.url}",
      "apiKey": "{file:llmrouter.key}"
      // "user": "anna",      optional: store false positives as your vote
      // "autoReview": false  optional: no automatic dialog, only /pii
    }
  }],
  "provider": {
    "llmrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "options": {
        "baseURL": "{file:llmrouter.url}",
        "apiKey": "{file:llmrouter.key}",
        "headers": { "x-llmrouter-pii-review": "attended" }
      },
      "models": { "rhapsody-4.1": { "id": "deepseek/deepseek-v4.1-flash", "name": "Rhapsody 4.1 (Standard)" } }
    }
  }
}
```

`opencode plugin add` writes only the bare entry (`"git+…"`). Turn it into the object
above with `package` and `options`. Without the header, the router never holds a
request, and the plugin only shows findings through `/pii`.

### 3. Agents and commands (optional)

Copy the files from [`agents/`](agents) into `~/.config/opencode/agents/` and from
[`commands/`](commands) into `~/.config/opencode/commands/` (Windows:
`%USERPROFILE%\.config\opencode\agents\` and `…\commands\`). Both folders are also
in the release zip. MoA needs the model entry `epos-5.3-moa` from
[`opencode.example.json`](opencode.example.json). See [Agents](#agents).

### 4. Restart

- **CLI:** `opencode service restart`, then restart `opencode`.
- **Desktop app:** quit and reopen the app. It uses the same background service and
  the same configuration.

`opencode plugin list` shows `opencode4brain` with its source.

## Usage

Built for many findings, for example after `read` on a large file, like FM Showcase Web
and codex4brain.

| | Terminal UI | Desktop app |
|---|---|---|
| Opens | automatically while the request is held, or `/pii` | automatically with a system notification, or `/pii` / command palette "PII-Prüfung" |
| Overview | one block per person (name, then everything assigned to it): "Neue Funde" listed, "Bereits bewertet" folded behind one line | one block per person: "Neue Funde" open, "Bereits bewertet" collapsed; at most 50 rows per part, then "Weitere anzeigen" |
| Rating as a whole | "Alles zu dieser Identität bewerten …", "Alle neuen Funde bewerten …", "Alle bewerteten neu bewerten …" | "Alle korrekt" / "Alle fehlalarm" on the person and on each part |
| Rating again | a rated finding can be changed: confirmed → false positive, and an own release back to confirmed (not one set by a team or a chat rule) | same |
| Search and filter | `ctrl+t`: search in value, context, variants, occurrences and reason; kind, status, origin, source, validity. The quick search in the list is only for finding entries. | search field, kind chips, selection fields (only filters that have more than one value) |
| Bulk actions | `ctrl+g` all / filtered correct, `ctrl+f` all / filtered false positive (asks first) | "Angezeigte korrekt / Fehlalarm", plus "Alle korrekt / Alle Fehlalarm" per group |
| One finding | Enter → correct, false positive, partial false positive, single variant, rule, details | buttons; "Details ▾" shows variants (each decidable), occurrences, reason, partial false positive, rules |
| Chat rules | `ctrl+r` | "Chat-Regeln" |

- **Decisions** go to the router in batches of at most 200, so any number of findings can
  be decided at once.
- **Partial false positive**: enter the words that are *not* PII, separated by commas
  (for example `Mein` in the finding "Mein Name"). At most 8 words of up to 80 characters each.
- **Chat rules** decide every finding from one place, either a column (spreadsheet, sheet
  and column), a source (for example the `read` tool) or the whole chat, as correct or false
  positive. They apply only in this chat, create no vote and can be revoked.

## Models with their display names

The model key in the config can be any name; `id` is the router ID:

```jsonc
"canto-4":      { "id": "qwen3.6-35b-a3b:16gb",         "name": "Canto 4 (Lokal)" },
"rhapsody-4.1": { "id": "deepseek/deepseek-v4.1-flash", "name": "Rhapsody 4.1 (Standard)" },
"epos-5.3":     { "id": "glm-5.3",                      "name": "Epos 5.3 (Top-Tier)" },
"epos-5.3-moa": { "id": "glm-5.3",                      "name": "Epos 5.3 MoA (Expertengremium)",
                  "options": { "metadata": { "llmrouter_moa": true } } },
"elegy-5.3":    { "id": "glm-5.3-flash",                "name": "Elegy 5.3 (Schnell)" },
"saga-3.5":     { "id": "mistral-medium-3.5",           "name": "Saga 3.5 (Komplex)" },
"ballad-4":     { "id": "mistral-small-latest",         "name": "Ballad 4 (Einfach)" }
```

The picker then shows the display names, and `opencode run -m llmrouter/canto-4` works.

- **`attachment: true`**: the model accepts images (router capability `vision`):
  Rhapsody 4.1, Saga 3.5, Ballad 4. The router's PII protection checks text only, not
  images or PDFs.
- **`cost`**: list prices in USD per million tokens (`input`, `output`, `cache_read`,
  `cache_write`), taken from the router. opencode computes the cost per message from
  them and shows it in the session. Without `cost` it shows 0,00 $. These are list
  prices, not what a flat or credit plan actually bills. Restart the service after
  changing them (`opencode service restart`); older messages keep their stored cost.

## Agents

opencode has Build and Plan built in. Agent files in `~/.config/opencode/agents/` add
more, command files in `~/.config/opencode/commands/` add slash commands; both work in
the CLI and the desktop app.

| | File | What it does |
|---|---|---|
| **`/gremium <Frage>`** | [`commands/gremium.md`](commands/gremium.md) + [`agents/moa.md`](agents/moa.md) | Asks the expert panel **once**: the router lets several models draft an answer independently, condenses the drafts, and Epos 5.3 answers. The answer flows back into the chat; the next turn runs normally in your agent (e.g. Build) again. |
| **`/recherche <Frage>`** | [`commands/recherche.md`](commands/recherche.md) + [`agents/deep-research.md`](agents/deep-research.md) | Thorough research **once**: splits the question, searches several times, reads primary sources, cross-checks and returns a report with a numbered source list into the chat. Web search, web fetch, reading local files and the `general` subagent; writing a report file asks first. |

Both are one-offs on purpose: as chat agents every turn would start a new panel or a
new research run, and follow-ups ("ok, do that") would be researched or debated again
instead of carried out. `moa` and `deep-research` are therefore subagents, not in the
Tab list; the chat stays in your agent (e.g. Build). Build can also hand them a question
itself when you ask it to consult the panel or to research something.

**MoA requirements**

- The router API key needs MoA enabled (router GUI → API keys → "MoA · Expertengremium":
  enabled, at least two expert models). Otherwise the router answers 403.
- The model entry `epos-5.3-moa` must be in `opencode.json`. opencode 2.4 does **not**
  send an agent's `request.body`, but it does send a model's `options`, so the switch
  `metadata.llmrouter_moa` lives on the model.
- MoA runs on every request of that model, so the subagent has no tools: each tool round
  would start a new panel. Don't pick "Epos 5.3 MoA" in the model picker.
- The cost display counts only the final answer; the drafts and the synthesis are billed
  by the router separately.

**Which models contributed** (llm-router ≥ 0.1.271): after each panel the plugin
shows a short line, e.g. `MoA ✓ 9,0 s · Rhapsody 4.1 ✓ 2,4 s · Elegy 5.3 ✓ 4,0 s ·
Synthese Epos 5.3 ✓ 4,5 s`. `/moa` (desktop: command palette "MoA-Details") lists the
runs of the chat with status, duration, tokens and list cost per model; failed experts
show their HTTP status. The router keeps only this metadata, never the drafts, in memory
for one hour.

## PII check of a chat (`/pii-check`)

A command plus a skill that review the current chat critically: what was not covered,
what was not turned back, whether the model was confused by cover values or went in
circles, and what that did to the result.

Copy [`commands/pii-check.md`](commands/pii-check.md) into `~/.config/opencode/commands/`
and the folder [`skills/pii-check`](skills/pii-check) into `~/.config/opencode/skills/`
(both are in the release zip), then restart opencode. Needs Python 3.10+ and `opencode`
on the PATH; router address and key come from `opencode.json`.

```
/pii-check                    # this chat
/pii-check --session <id>     # another chat (ids: opencode session list)
```

**How it works.** The reviewing model sees the chat through the same PII filter: a cover
value that was never turned back and a value that was covered correctly look the same to
it, and whatever it writes is turned back before you read it. So the skill first runs
`skills/pii-check/scripts/pii_check.py` on your machine. The script exports the chat,
reads the session's PII data from the router and checks with the real values:

| Code | Finding |
|---|---|
| `KEIN_SCHUTZ`, `KEINE_SITZUNG` | key without PII protection, or no PII record for the chat although a cloud model answered |
| `ERKANNT_NICHT_GEDECKT` | values the PII service detected but sent on unchanged |
| `NICHT_ERKANNT` | e-mail addresses, IBANs and phone numbers the PII service has no record of |
| `DECKWERT_IM_WERKZEUG`, `DECKWERT_IN_ANTWORT`, `DECKWERT_IN_DATEN` | a cover value reached a tool, an answer or a file |
| `DURCHGERUTSCHT`, `DECKWERT_VERBLIEBEN`, `DIENSTFEHLER`, `PRUEFUNG_OFFEN` | what the PII service itself counted |
| `SCHLEIFE`, `FEHLERSERIE`, `WERKZEUGFEHLER`, `LANGER_ZUG`, `WIEDERHOLTE_ANTWORT` | the same tool call three times or more, failed calls, turns with many steps |
| `OHNE_MODELLHINWEIS`, `OHNE_PRUEFDIALOG`, `MODELL_AUSSERHALB` | setup |

The model then takes these findings as facts and adds what only reading can find: names
and other personal details that are not in the list of cover values, covers that change
the meaning, signs that the model doubted or "corrected" a cover value, and whether a
loop has to do with PII. It writes the report into the chat and into a local file.

**The report file** (`~/.opencode4brain/pii-check/pii-check-<session>-<time>.md`, readable
only by you) is written by the script and holds the real values next to the cover values.
Do not pass it on.

**Limits.** The script does not see the exact text a provider received, only what the PII
service recorded and what the chat shows. Names and free text are judged by the model and
can be missed. Long tool results are shortened in the evidence. The review itself runs on
the model you are chatting with and costs one more request through the router.

## Wiki (optional)

[`wiki/`](wiki) holds **opencode-wiki**, a separate plugin in this repository: a Markdown
knowledge base with markitdown ingestion, a `/wiki` command and a desktop side panel. It
does not need the router and is installed on its own, with its own version and tags
(`wiki-vX.Y.Z`):

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.4.0::path:wiki"
```

or from `opencode-wiki-<version>.zip` in the releases. Details: [`wiki/README.md`](wiki/README.md).

## Limits

- **opencode in the browser** (web version via `opencode service`): the plugin's router
  calls run in the desktop app's main process, and the web version doesn't have one.
  Automatic review is therefore available only in the terminal UI and the desktop app.
- opencode 2.4 passes empty `ctx.options` to local terminal plugins. The plugin reads its
  options from its own entry in `opencode.json`, in this order: `$OPENCODE_CONFIG`,
  `~/.config/opencode`, `%APPDATA%\opencode`.
- Local models are not checked by the router, so nothing is held for them.
- **Windows, project on a mapped or network drive** (e.g. `X:\`): opencode 2.4.2 may fail
  to load the configuration there (`opencode debug config` → 500), and model prices and
  other settings are missing. Use a local project folder.
- **Skills**: opencode also loads Claude Code skills (`~/.claude/skills/`). A machine
  with Claude Code therefore has more skills than one without.

## Development

```sh
npm run bundle         # dist/ from src/ (core is inlined, no bundler)
npm run check          # node --test (core) and Python tests (pii_check.py)
PLAYWRIGHT=…/node_modules/playwright npm run check-gui   # desktop dialog with 250 findings in Chromium
npm run pack-release   # release/opencode4brain-<version>.zip and release/opencode-wiki-<version>.zip
```

`dist/` is committed so that `opencode plugin add` can install straight from Git.
There is deliberately no `build` script: opencode cannot run the Git preparation it
would trigger.
