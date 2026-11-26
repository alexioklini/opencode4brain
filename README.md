# opencode4brain

opencode plugin for **llm-router**. The user classifies the router's PII findings
as **correct**, **false positive** or **partial false positive**, the same way as in
FM Showcase Web. It works in the opencode **terminal UI (CLI)** and in the
**desktop app**, on macOS and Windows. No opencode fork is needed.

Requirements: opencode ≥ 2.4.1, llm-router ≥ 0.1.270, and a router API key with
PII protection.

## How it works

1. opencode sends its session ID with every request. The router keeps a stable PII
   session for each opencode session.
2. With the provider header `x-llmrouter-pii-review: attended`, the router decides at the
   start of every request: if a review screen is open for this session, it holds a request
   with new findings until they are decided.
3. The plugin checks the open session every second. If findings are open, it opens the
   review dialog and sends a system notification. When everything is decided, the
   request continues. Values left undecided stay pseudonymized.
4. **Headless** (`opencode run`, scripts, servers): no plugin is watching, so the router
   handles the request like a scheduled run in FM Showcase Web (automatic review). No open
   findings remain and nothing waits. Only the first request of a new session waits at
   most 2.5 s once for a review screen.

Decisions apply to the current session. With the `user` option, a false positive is
also stored as that user's vote and applies in later sessions.

## Installation

### 1. Plugin

**Option A: from Git (recommended, for the CLI and desktop app together)**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#v0.2.0"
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
A complete example is [`opencode.example.json`](opencode.example.json).

```jsonc
{
  "plugins": [{
    // Option A: the Git specifier as installed by `opencode plugin add`
    // Option B: the local path, e.g. "/Users/anna/.config/opencode/plugins/opencode4brain"
    //           or "C:/Users/anna/.config/opencode/plugins/opencode4brain"
    "package": "git+https://github.com/alexioklini/opencode4brain.git#v0.2.0",
    "options": {
      "baseURL": "https://llmrouter.alexklinsky.dev/v1",
      "apiKey": "lr-…"
      // "user": "anna",      optional: store false positives as your vote
      // "autoReview": false  optional: no automatic dialog, only /pii
    }
  }],
  "provider": {
    "llmrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "options": {
        "baseURL": "https://llmrouter.alexklinsky.dev/v1",
        "apiKey": "lr-…",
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

### 3. Restart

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
| Overview | grouped by kind, with "x open of y" per group | groups per kind with counts, collapsed when there are many; at most 50 rows per group, then "Weitere anzeigen" |
| Search and filter | `ctrl+t`: search in value, context, variants, occurrences and reason; kind, status, origin, source, validity. The quick search in the list is only for finding entries. | search field, kind chips, selection fields (only filters that have more than one value) |
| Bulk actions | `ctrl+g` all / filtered correct, `ctrl+f` all / filtered false positive (asks first) | "Angezeigte korrekt / Fehlalarm", plus "Alle korrekt / Alle Fehlalarm" per group |
| One finding | Enter → correct, false positive, partial false positive, single variant, rule, details | buttons; "Details ▾" shows variants (each decidable), occurrences, reason, partial false positive, rules |
| Rules and votes | `ctrl+r` | "Regeln und Bewertungen" |

- **Decisions** go to the router in batches of at most 200, so any number of findings can
  be decided at once.
- **Partial false positive**: enter the words that are *not* PII, separated by commas
  (for example `Mein` in the finding "Mein Name"). At most 8 words of up to 80 characters each.
- **Chat rules** decide every finding from one place, either a column (spreadsheet, sheet
  and column), a source (for example the `read` tool) or the whole chat, as correct or false
  positive. They apply only in this chat, create no vote and can be revoked.
- **Own votes** (false positives that apply in all your chats) exist only with the `user`
  option. They can be searched and withdrawn.

## Models with their display names

The model key in the config can be any name; `id` is the router ID:

```jsonc
"canto-4":      { "id": "qwen3.6-35b-a3b:16gb",         "name": "Canto 4 (Lokal)" },
"rhapsody-4.1": { "id": "deepseek/deepseek-v4.1-flash", "name": "Rhapsody 4.1 (Standard)" },
"epos-5.3":     { "id": "glm-5.3",                      "name": "Epos 5.3 (Top-Tier)" },
"elegy-5.3":    { "id": "glm-5.3-flash",                "name": "Elegy 5.3 (Schnell)" },
"saga-3.5":     { "id": "mistral-medium-3.5",           "name": "Saga 3.5 (Komplex)" },
"ballad-4":     { "id": "mistral-small-latest",         "name": "Ballad 4 (Einfach)" }
```

The picker then shows the display names, and `opencode run -m llmrouter/canto-4` works.

## Limits

- **opencode in the browser** (web version via `opencode service`): the plugin's router
  calls run in the desktop app's main process, and the web version doesn't have one.
  Automatic review is therefore available only in the terminal UI and the desktop app.
- opencode 2.4 passes empty `ctx.options` to local terminal plugins. The plugin reads its
  options from its own entry in `opencode.json`, in this order: `$OPENCODE_CONFIG`,
  `~/.config/opencode`, `%APPDATA%\opencode`.
- Local models are not checked by the router, so nothing is held for them.

## Development

```sh
npm run bundle         # dist/ from src/ (core is inlined, no bundler)
npm run check          # node --test (core)
PLAYWRIGHT=…/node_modules/playwright npm run check-gui   # desktop dialog with 250 findings in Chromium
npm run pack-release   # release/opencode4brain-<version>.zip
```

`dist/` is committed so that `opencode plugin add` can install straight from Git.
There is deliberately no `build` script: opencode cannot run the Git preparation it
would trigger.
