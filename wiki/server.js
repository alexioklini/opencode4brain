// Server half of opencode-wiki: keeps the llm-wiki skill and the /wiki command in
// ~/.config/opencode in step with this package. Plain JavaScript on purpose: it has
// to load from a Git install, a release zip and a local folder without a build.
import { execFile, spawnSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const MARKER = ".opencode-wiki-version"
const NAME = "opencode-wiki"

export function configDirectory(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

/** -1, 0 or 1 for dotted numeric versions; anything unreadable counts as 0.0.0. */
export function compareVersions(a, b) {
  const parts = (value) => String(value || "").trim().split(/[.+-]/).slice(0, 3).map((part) => Number.parseInt(part, 10) || 0)
  const left = parts(a), right = parts(b)
  for (let i = 0; i < 3; i++) {
    const difference = (left[i] || 0) - (right[i] || 0)
    if (difference) return difference < 0 ? -1 : 1
  }
  return 0
}

// macOS: /usr/bin/python3 is Apple's stub, which opens a dialog to install the command line tools
// when it runs, or with them Python 3.9 – too old either way, so it is never started.
function appleStub(command, platform = process.platform, env = process.env) {
  if (platform !== "darwin" || command.includes("/")) return false
  for (const dir of String(env.PATH || "").split(":")) {
    if (dir && fs.existsSync(path.join(dir, command))) return path.resolve(dir) === "/usr/bin"
  }
  return false
}

function runs(command, args) {
  if (appleStub(command)) return false
  try {
    const result = spawnSync(command, [...args, "-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)"], {
      stdio: "ignore", timeout: 8000, windowsHide: true,
    })
    return result.status === 0
  } catch {
    return false
  }
}

/**
 * The command line that starts Python 3.10+ on this machine. macOS has no `python`,
 * Windows often only `python` or the `py` launcher.
 */
export function findPython(platform = process.platform, probe = runs, shared = sharedPython(platform)) {
  // The Python the opencode4brain plugin set up for Office and PDF files first (the scripts need
  // the standard library only; on a fresh Mac there is no other), else one on the search path.
  // the shared one is set up and checked by the plugin: no probe (a cold start on Windows can take longer than its 8 s)
  if (shared) return quote(shared)
  const candidates = platform === "win32"
    ? [["python", []], ["py", ["-3"]], ["python3", []]]
    : [["python3", []], ["python", []]]
  for (const [command, args] of candidates) {
    if (probe(command, args)) return [command, ...args].join(" ")
  }
  return platform === "win32" ? "python" : "python3"
}

/** The interpreter of ~/.config/opencode/python-env (Windows: %APPDATA%\\opencode\\python-env), if set up. */
export function sharedPython(platform = process.platform, env = process.env, home = os.homedir()) {
  const base = env.OPENCODE_PYTHON_ENV || (env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
    : platform === "win32" && env.APPDATA ? path.join(env.APPDATA, "opencode", "python-env") : path.join(home, ".config", "opencode", "python-env"))
  const python = platform === "win32" ? path.join(base, "venv", "Scripts", "python.exe") : path.join(base, "venv", "bin", "python")
  // Always this fixed path, as the Office skills of opencode4brain name it: the skill is written
  // once at opencode's start, and an environment set up after it was named only »python« until the
  // next start (Bank, 22.12.2026). Until it is ready brain-setup and the window wait, and the skill
  // says it is not ready yet.
  return python
}

function quote(file) {
  return /\s/.test(file) ? `"${file}"` : file
}

/**
 * A path as written into skill and command for the shell: with `/` on Windows (a backslash path
 * breaks in Git Bash; PowerShell and Python take `/`), in double quotes unless it is plain.
 */
export function shellPath(file, platform = process.platform) {
  const windows = platform === "win32"
  const text = windows ? String(file).replace(/\\/g, "/") : String(file)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${windows ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

/** The command line of findPython() for the shell: its program as shellPath, the rest as it is. */
export function shellCommand(command, platform = process.platform) {
  const [file, ...args] = splitCommand(command)
  return file ? [shellPath(file, platform), ...args].join(" ") : String(command || "")
}

function readVersion(file) {
  try {
    return fs.readFileSync(file, "utf8").trim()
  } catch {
    return ""
  }
}

/**
 * Copies skill and command when they are missing or come from an older package.
 * A newer installed version is left alone, so an older copy of the plugin (for
 * example a forgotten local folder) never downgrades them.
 */
export function installAssets({ root = packageRoot, config = configDirectory(), python } = {}) {
  const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
  const skill = path.join(config, "skills", "llm-wiki")
  const command = path.join(config, "commands", "wiki.md")
  const marker = path.join(skill, MARKER)
  const installed = readVersion(marker)
  const present = fs.existsSync(path.join(skill, "SKILL.md")) && fs.existsSync(command)
  // The same version again when the skill should name another Python (the shared one came after
  // the copy: Bank, 22.12.2026, `python` was the Store's stub on Windows).
  const interpreter = python || findPython()
  const shown = shellCommand(interpreter)
  const order = installed ? compareVersions(installed, version) : -1
  let text = ""
  try { text = fs.readFileSync(path.join(skill, "SKILL.md"), "utf8") } catch {}
  if (present && (order > 0 || (order === 0 && text.includes(shown + " " + shellPath(path.join(skill, "scripts", "wiki.py")))))) {
    return { changed: false, version: installed }
  }
  fs.mkdirSync(skill, { recursive: true })
  fs.cpSync(path.join(root, "skills", "llm-wiki"), skill, { recursive: true, force: true })
  const skillFile = path.join(skill, "SKILL.md")
  // The skill text says `python scripts/wiki.py`; write the command that works here, with the
  // script's full path: a model in the chat's folder found no `scripts/` there (skills-wissen,
  // 10.12.2026) and searched the disk for it.
  const wikiScript = shellPath(path.join(skill, "scripts", "wiki.py"))
  fs.writeFileSync(skillFile, fs.readFileSync(skillFile, "utf8").replace(/\bpython scripts\/wiki\.py\b/g, () => shown + " " + wikiScript))
  const script = shellPath(path.join(skill, "scripts", "wiki_cmd.py"))
  const template = fs.readFileSync(path.join(root, "commands", "wiki.md.template"), "utf8")
  fs.mkdirSync(path.dirname(command), { recursive: true })
  fs.writeFileSync(command, template.replaceAll("__PYTHON__", () => shown).replaceAll("__WIKI_CMD__", () => script))
  fs.writeFileSync(marker, version + "\n")
  return { changed: true, version, previous: installed, python: interpreter }
}

/**
 * True when opencode.json names a package install of this plugin (Git or registry).
 * Searched in the raw text, so comments in the file do not matter.
 */
export function packageInstallConfigured(config = configDirectory()) {
  for (const name of ["opencode.json", "opencode.jsonc"]) {
    let text = ""
    try {
      text = fs.readFileSync(path.join(config, name), "utf8")
    } catch {
      continue
    }
    for (const match of text.matchAll(/"((?:\\.|[^"\\])*)"/g)) {
      const value = match[1]
      if (/^(?:[./~]|[A-Za-z]:[\\/]|file:)/.test(value)) continue
      if (/::path:wiki$/.test(value) || /^(?:npm:)?opencode-wiki(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/**
 * A plugin folder under plugins/ loads on its own, next to a package install of the
 * same plugin. opencode then lists it twice and runs only the first one, the folder.
 * So the folder is moved out of plugins/ and kept as a backup: by the package copy
 * when it gets to run, and by the folder copy itself once opencode.json names a
 * package install.
 */
export function retireLocalCopy({ root = packageRoot, config = configDirectory() } = {}) {
  for (const folder of ["plugins", "plugin"]) {
    const local = path.join(config, folder, NAME)
    let same = false
    try {
      same = fs.realpathSync(local) === fs.realpathSync(root)
    } catch {
      continue
    }
    if (same && !packageInstallConfigured(config)) continue
    try {
      if (JSON.parse(fs.readFileSync(path.join(local, "package.json"), "utf8")).name !== NAME) continue
      const backup = path.join(config, `${NAME}.local-copy-${Date.now()}`)
      fs.renameSync(local, backup)
      return backup
    } catch {
      // Unreadable or locked (Windows): leave it; `opencode plugin list` shows two entries.
    }
  }
  return ""
}

/** The command line of findPython() as [file, ...args] for execFile. */
export function splitCommand(command) {
  const text = String(command || "").trim()
  if (text.startsWith('"')) {
    const end = text.indexOf('"', 1)
    return [text.slice(1, end), ...text.slice(end + 1).split(/\s+/).filter(Boolean)]
  }
  return text.split(/\s+/).filter(Boolean)
}

/** wiki.py: the copy installed for the agent, else the one in this package. */
export function wikiScript({ root = packageRoot, config = configDirectory() } = {}) {
  const installed = path.join(config, "skills", "llm-wiki", "scripts", "wiki.py")
  return fs.existsSync(installed) ? installed : path.join(root, "skills", "llm-wiki", "scripts", "wiki.py")
}

/** Runs wiki.py with arguments; resolves to the parsed JSON on stdout or null. Never rejects. */
export function runWiki(args, { python, script = wikiScript(), timeout = 15000, env = process.env } = {}) {
  return new Promise((resolve) => {
    const [command, ...prefix] = splitCommand(python || findPython())
    // Never as a chat's agent: wiki.py keeps the places of off collections from the agent (2.0.12),
    // the lock needs them.
    const { OPENCODE_SESSION_ID, LLM_WIKI_SESSION, ...own } = env
    try {
      execFile(command, [...prefix, script, ...args], { timeout, windowsHide: true, env: { ...own, PYTHONUTF8: "1" }, maxBuffer: 16 * 1024 * 1024 },
        (error, stdout) => {
          try {
            resolve(error ? null : JSON.parse(String(stdout || "")))
          } catch {
            resolve(null)
          }
        })
    } catch {
      resolve(null)
    }
  })
}

/**
 * One short line for the model: the collections of this chat, and that the ones that are off stay
 * off. Empty when there are no collections, undefined when wiki.py gave no answer (then nothing is
 * known and nothing must change). Since wiki 2.0.12 also a line when none is on: without one,
 * Rhapsody 4.1 went looking for the answer – `wiki.py list`, then grep and find in the folders it
 * named (skills-wissen, beta 109 and 112).
 */
export function chatNote(report, command = "") {
  if (!report || !Array.isArray(report.collections)) return undefined
  const rows = report.collections.filter((row) => row.on && row.reachable !== false)
  const off = report.collections.some((row) => !row.on)
  // The full command: a model that ran `wiki.py` before loading the skill looked for it in the
  // chat's folder or searched the disk for it (skills-wissen, 10.12.2026).
  const run = command ? `\`${command} search "<words>"\`` : "`wiki.py search`"
  // Not "no file search" alone: Rhapsody 4.1 still listed the folder above the chat's and went into
  // the collections beside it (`ls ..`, then `find`).
  const stays = (these) => `the user switches collections on and off in the bar above the chat (Wissen). What is off stays off: look for answers only in ${these}the chat and the files of its folder – not in folders above it, elsewhere on the disk or on the web – unless the user names a place`
  if (!rows.length) {
    if (!off) return ""
    const named = command ? `\`${command} search "<words>" --with NAME --named\`` : "`wiki.py search … --with NAME --named`"
    return `No knowledge collection is on in this chat; ${stays("")}. If the answer may lie in a collection, tell the user to switch it on. One the user names in their own message: ${named}.`
  }
  const names = rows.map((row) => row.name + (row.writable ? " (writable)" : "")).join(", ")
  // »Wissenssammlung«/»Wissen« in a question means these collections, not the chat's folder: every
  // model searched for the word or asked which document was meant (skills-wissen/wissen-ueberblick,
  // 19.12.2026); a question about them as a whole gets an overview from their file list.
  const list = command ? `\`${command} files\`` : "`wiki.py files`"
  return `Knowledge collections in this chat: ${names}. Search them with ${run} in the shell (there is no tool named search; skill llm-wiki for more); it covers exactly these. "Wissen"/"Wissenssammlung" means these, not the chat's folder; asked what they hold: ${list} and an overview of the topics, no search for the words, no asking back. Answer questions about them from them, never from the web. Another collection only when the user names it in their own message (--with NAME --named)` +
    (off ? `; ${stays("these collections, ")}.` : ".")
}

/** A path as compared here: forward slashes, lower case, no slash at the end. */
function samePath(text) {
  return String(text || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase()
}

/** A Windows path also as Git Bash writes it (`c:/x` and `/c/x`), so either spelling is caught. */
function bothSpellings(path) {
  const drive = /^([a-z]):\/(.*)$/.exec(path)
  return drive ? [path, `/${drive[1]}/${drive[2]}`] : [path]
}

/** `inner` is `outer` or lies in it. */
function inside(inner, outer) {
  return inner === outer || inner.startsWith(outer + "/")
}

/**
 * The places of the collections that are off in this chat (wiki.py chat: not `on`): the folder of
 * its pages and, since wiki 2.0.8, its sources, folders and files of the user (skills-wissen beta
 * 102: a model found a switched-off collection's documents in its source folder and read them
 * there). Left out: a place the chat works in (or above it), a place a collection that is on uses
 * too, and a place that holds or lies in one of those; the home folder itself and anything above.
 */
export function offRoots(report, directory = "", home = "") {
  if (!report || !Array.isArray(report.collections)) return []
  const here = samePath(directory)
  const homeDir = samePath(home)
  const places = (row) => [row.root, ...(Array.isArray(row.sources) ? row.sources : [])]
    .map(samePath).filter((path) => path.length > 3)
  const open = report.collections.filter((row) => row.on).flatMap(places)
  const out = []
  for (const row of report.collections.filter((item) => !item.on)) {
    for (const root of places(row)) {
      if (here && inside(here, root)) continue
      if (homeDir && inside(homeDir, root)) continue
      if (open.some((path) => inside(path, root) || inside(root, path))) continue
      for (const spelling of bothSpellings(root)) {
        if (!out.some((item) => item.root === spelling)) out.push({ name: row.name, root: spelling })
      }
    }
  }
  return out
}

/** `text` names `path` (the place itself or something in it), not merely a longer name that starts like it. */
function mentions(text, path) {
  let at = text.indexOf(path)
  while (at >= 0) {
    const next = text.charAt(at + path.length)
    if (!next || /[\/\s"'`;|&)<>,]/.test(next)) return true
    at = text.indexOf(path, at + 1)
  }
  return false
}

const READ_TOOLS = ["read", "glob", "grep", "list", "view"]
const SHELL_TOOLS = ["bash", "shell"]
const WRITE_TOOLS = ["write", "edit", "multiedit", "patch", "apply_patch"]
const SEARCH_TOOLS = ["glob", "grep", "list"]   // they go through a folder and everything in it
// opencode's code mode: JavaScript that calls the other tools (tools.read, tools.grep, tools.shell …).
const CODE_TOOLS = ["execute"]

/** `path` with `.` and `..` worked out; relative paths against `base` (both already samePath). */
function resolvePath(path, base) {
  let text = path
  if (!/^([a-z]:)?\//.test(text)) {
    if (!base) return text
    text = base + "/" + text
  }
  const drive = /^[a-z]:/.exec(text)
  const head = drive ? drive[0] : ""
  const parts = []
  for (const part of text.slice(head.length).split("/")) {
    if (!part || part === ".") continue
    if (part === "..") parts.pop()
    else parts.push(part)
  }
  return head + "/" + parts.join("/")
}

/** The words of a command or argument that may be paths, as compared here and resolved against `base`. */
function pathWords(text, base) {
  const out = []
  for (const raw of String(text || "").split(/[\s"'`;|&()<>=,]+/)) {
    const word = samePath(raw)
    if (!word || word.startsWith("-") || /^[a-z]+:\/\//.test(word)) continue
    if (word === "." || word === ".." || word.includes("/")) out.push(resolvePath(word, base))
  }
  return out
}

/** The command searches through folders (grep -r, rg, find, Select-String -Recurse …). */
function searchesDeep(command) {
  return /(^|[\s;|&(])(rg|ag|ack|find|tree|findstr)(\.exe)?(\s|$)/i.test(command) ||
    /(^|[\s;|&(])(e|f)?grep(\s[^;|&]*)?\s-(-recursive|-dereference-recursive|[a-zA-Z]*[rR][a-zA-Z]*)\b/.test(command) ||
    /(^|[\s;|&(])ls\s[^;|&]*-[a-zA-Z]*R/.test(command) ||
    /-recurse\b|\bdir\s[^;|&]*\/s\b|\bos\.walk\b|\brglob\b|\*\*\//i.test(command)
}

// Says plainly that the user decided, that there is no way round, and what to do instead: the
// shorter refusal left Rhapsody 4.1 trying the next path (skills-wissen, beta 109 and 112).
const refusal = (name) => `Not read: this lies in the knowledge collection "${name}", which is not on in this chat – the user's choice, in the bar above the chat (Wissen). Do not look for its content another way (other paths, file search, scripts, the web): answer from what you have and tell the user they can switch "${name}" on. Only when the user named it in their own message: \`wiki.py search … --with "${name}" --named\`.`

/**
 * Why the agent's own call may not run: it reads in the folder of a collection that is off in this
 * chat (null when it may). wiki.py refuses such a collection itself (off_in_chat); this keeps the
 * model from going round it with `read` or `cat` on a path it saw earlier (skills-wissen,
 * 10.12.2026: values of a switched-off collection reached the chat that way). Since wiki 2.0.10
 * (beta 105, win-test) also: a relative path (against the chat's folder or the shell's workdir), a
 * search through a folder above such a place (`grep -r` in the parent), a script the model writes
 * with such a path in it, and switching collections with `wiki.py chat --set` – the user's alone.
 */
export function offReason(tool, args, roots, directory = "") {
  if (!args || typeof args !== "object") return null
  const name = String(tool || "").toLowerCase()
  const here = samePath(directory)
  const code = CODE_TOOLS.includes(name)
  if (SHELL_TOOLS.includes(name) || code) {
    const command = String((code ? args.code : args.command) || "")
    // The chat's own word on what the user named is the plugin's to give, never the command's.
    if (/LLM_WIKI_NAMED/.test(command)) return "Not run: LLM_WIKI_NAMED is set by the chat, not in a command."
    if (/wiki(?:_cmd)?\.py/.test(command) && /\schat\b/.test(command) && /\s--(set|reset|head)\b/.test(command)) {
      return "Not run: which knowledge collections are on in this chat is the user's choice, in the bar above the chat (Wissen). Do not switch them yourself; tell the user which one to switch on if it is needed."
    }
  }
  if (!roots || !roots.length) return null
  let texts = []
  let searched = []
  if (SHELL_TOOLS.includes(name) || code) {
    const command = String((code ? args.code : args.command) || "")
    if (!code && /wiki(?:_cmd)?\.py/.test(command)) return null  // wiki.py checks for itself
    const base = args.workdir ? resolvePath(samePath(args.workdir), here) : here
    const words = pathWords(command, base)
    texts = [samePath(command), ...words]
    // without a path they search where they run; in code mode tools.grep/glob/list search too
    if (searchesDeep(command) || (code && /\btools\s*\.\s*(grep|glob|list)\b/.test(command))) searched = [...words, base]
  } else if (READ_TOOLS.includes(name)) {
    const values = Object.values(args).filter((value) => typeof value === "string")
    texts = [...values.map(samePath), ...values.flatMap((value) => pathWords(value, here))]
    if (SEARCH_TOOLS.includes(name)) searched = typeof args.path === "string" && args.path ? pathWords(args.path, here).concat(resolvePath(samePath(args.path), here)) : [here]
  } else if (WRITE_TOOLS.includes(name)) {
    // A script that reads there for the model (beta 105: read_docx.py with the path in it).
    const values = Object.entries(args).filter(([key, value]) => typeof value === "string" && !/path|file/i.test(key)).map(([, value]) => value)
    texts = [...values.map(samePath), ...values.flatMap((value) => pathWords(value, here))]
  } else {
    return null
  }
  for (const row of roots) {
    const relative = here ? relativeTo(row.root, here) : ""
    if (texts.some((text) => mentions(text, row.root) || (relative && mentions(text, relative)))) return refusal(row.name)
    // A search through a folder above it; the chat's own folder and what lies in it stay open.
    if (searched.some((path) => path && inside(row.root, path) && !(here && inside(path, here)))) return refusal(row.name)
  }
  return null
}

/** `path` as written from `base` when it lies near it (`../quellen/produkte`), else "". */
function relativeTo(path, base) {
  const a = path.split("/")
  const b = base.split("/")
  let same = 0
  while (same < a.length && same < b.length && a[same] === b[same]) same++
  if (same < 2) return ""
  const up = b.length - same
  if (up > 3) return ""
  const rest = a.slice(same).join("/")
  return up ? "../".repeat(up) + rest : rest
}

/** A name as compared with what the user wrote: lower case, NFC, dashes and runs of space as one space. */
function plainName(text) {
  return String(text || "").normalize("NFC").toLowerCase().replace(/[\s_\-]+/g, " ").trim()
}

/**
 * The collections the user names in `message` (their own words in the chat), as a whole word: so
 * `--named` holds only for a collection the user really named (skills-wissen beta 102: a model set
 * --named on its own and so used a collection that was off).
 */
export function namedIn(message, collections) {
  const said = plainName(message)
  if (!said) return []
  return (collections || []).filter((name) => {
    const plain = plainName(name)
    if (!plain) return false
    let at = said.indexOf(plain)
    while (at >= 0) {
      const before = said.charAt(at - 1)
      const after = said.charAt(at + plain.length)
      if (!/[\p{L}\p{N}]/u.test(before) && !/[\p{L}\p{N}]/u.test(after)) return true
      at = said.indexOf(plain, at + 1)
    }
    return false
  })
}

export const NOTE_KEY = "wissen"   // the session's instruction entry that carries the line

const PENDING_MS = 60000   // a shell call waits this long for its shell
const RESOLVE_MS = 2000    // longest wait for opencode to name the chat of a session
const GUARD_MS = 8000      // longest a read waits for the chat's collections when nothing is known yet
const NOTE_MS = 1500       // longest a message waits for the line; a slow lookup finishes in the background

/** `promise`, or `fallback` once `ms` have passed. */
const LATE = Symbol("late")

export function within(promise, ms, fallback) {
  let timer
  const late = new Promise((resolve) => {
    timer = setTimeout(() => resolve(fallback), ms)
  })
  return Promise.race([promise, late]).finally(() => clearTimeout(timer))
}

/**
 * Hands the chat to every wiki.py the agent runs: `tool` `execute.before` remembers command ->
 * chat, `shell` `create.before` sets LLM_WIKI_SESSION and LLM_WIKI_DIR for exactly that command
 * (the shell hook does not say which chat it belongs to). A shell whose command matches no call
 * is left alone: wiki.py then takes OPENCODE_SESSION_ID, which opencode sets for the agent's
 * shells. `resolve(sessionID)` gives the chat ({session, directory}: the root session, so a
 * subagent searches what its chat chose).
 *
 * The line about the chat's collections is an instruction entry of the session (`entries`:
 * opencode's list/put/remove), never text a hook writes into the system prompt. opencode puts an
 * entry set before the first message into the system prompt and appends every later change as a
 * message, so the start of the conversation stays byte for byte what the model has cached,
 * whatever the user switches. `sync` runs before a message enters a session and writes only
 * when the line differs from the entry.
 */
export function createChatPlumbing({ resolve, chat, entries, command = "", home = os.homedir(), now = Date.now, ttl = 20000, wait = NOTE_MS, guardWait = GUARD_MS, key = NOTE_KEY }) {
  const pending = []
  const said = new Map()        // session -> the user's last message in it
  const notes = new Map()       // chat -> { at, text, order }: for the subagents of a chat
  const refreshing = new Map()  // chat -> lookup under way
  const queues = new Map()      // session -> its writes, one after the other
  const applied = new Map()     // session -> number of the lookup its entry comes from
  let lookups = 0
  // every collection's places from the newest answer of wiki.py (any chat): what a read is held
  // against while this chat's own answer is not there yet (Beta 262, win-test: the lookup at a chat's
  // start took longer than guardWait and reads in a switched-off collection went through)
  let everyPlace = []
  const tidy = () => {
    const limit = now() - PENDING_MS
    while (pending.length && (pending[0].at < limit || pending.length > 200)) pending.shift()
  }
  const remember = (map, name, value) => {
    if (map.size > 200) map.clear()
    map.set(name, value)
  }
  /** { text, order } of a chat; text undefined when wiki.py gave no answer. */
  const lookup = (place, fresh) => {
    const id = place.session + "\n" + (place.directory || "")
    const known = notes.get(id)
    if (!fresh && known && known.at > now() - ttl) return Promise.resolve(known)
    if (!fresh && refreshing.has(id)) return refreshing.get(id)
    const order = ++lookups
    const work = Promise.resolve()
      .then(() => chat(place))
      .then((report) => {
        const found = { at: now(), text: chatNote(report, typeof command === "function" ? command() : command), order,
          off: offRoots(report, place.directory, home),
          names: report && Array.isArray(report.collections) ? report.collections.map((row) => String(row.name)) : [] }
        if (found.text !== undefined) remember(notes, id, found)
        if (report && Array.isArray(report.collections) && report.collections.length) {
          everyPlace = report.collections.map((row) => ({ ...row, on: false }))
        }
        return found
      })
      .catch(() => ({ text: undefined, order }))
      .finally(() => {
        if (refreshing.get(id) === work) refreshing.delete(id)
      })
    refreshing.set(id, work)
    return work
  }
  /** Makes the session's entry say `text`: reads it, writes only on a difference. */
  const apply = (sessionID, { text, order }) => {
    const step = (queues.get(sessionID) || Promise.resolve()).then(async () => {
      // An older lookup that ends after a newer one must not bring the old choice back.
      if (text === undefined || (applied.get(sessionID) || 0) > order) return false
      remember(applied, sessionID, order)
      const list = await entries.list({ sessionID })
      const have = (Array.isArray(list) ? list : []).find((entry) => entry && entry.key === key)
      if (text ? have && have.value === text : !have) return false
      if (text) await entries.put({ sessionID, key, value: text })
      else await entries.remove({ sessionID, key })
      return true
    }).catch(() => false)
    remember(queues, sessionID, step)
    return step
  }
  return {
    pending,
    /**
     * Why this call reads where it may not (offReason), or null. What the chat was told last counts
     * at once, also when it is older than `ttl` (then it is asked anew in the background): a lookup
     * that took longer than `wait` let a read through (beta 103, win-test: `cat` in the sources of a
     * collection that was off). Without anything known it waits up to `guardWait`.
     */
    async guard(input) {
      const name = String((input && (input.tool || input.name)) || "").toLowerCase()
      if (!input || !input.sessionID || (!READ_TOOLS.includes(name) && !SHELL_TOOLS.includes(name) && !WRITE_TOOLS.includes(name) && !CODE_TOOLS.includes(name))) return null
      let directory = ""
      const work = (async () => {
        const place = await resolve(input.sessionID)
        if (!place || !place.session) return null
        directory = place.directory || ""
        const known = notes.get(place.session + "\n" + (place.directory || ""))
        let found = known
        if (!known) found = await lookup(place, false)
        else if (known.at <= now() - ttl) void lookup(place, false)
        if (!found || found.text === undefined) return LATE
        return offReason(name, input.input, found && found.off, place.directory)
      })().catch(() => LATE)
      const why = await within(work, guardWait, LATE)
      if (why !== LATE) return why
      // this chat's collections are not known (yet): held against every collection known, as if
      // off – the model reads a collection through wiki.py, never by path, so this costs nothing
      return offReason(name, input.input, offRoots({ collections: everyPlace }, directory, home), directory)
    },
    /** Remembers what the user wrote last in a session (the `prompt` hook: their message, before it goes in). */
    heard(input) {
      const prompt = input && input.prompt
      const text = typeof prompt === "string" ? prompt : prompt && typeof prompt.text === "string" ? prompt.text : null
      if (!input || !input.sessionID || text === null) return
      remember(said, String(input.sessionID), text)
    },
    async toolBefore(input) {
      const args = input && input.input
      const command = args && typeof args === "object" && typeof args.command === "string" ? args.command : ""
      if (!command || !input.sessionID) return
      const place = await resolve(input.sessionID)
      if (!place || !place.session) return
      // Which collections the user named in their last message of the chat: wiki.py lets --named
      // through only for these. Unknown (no message seen since opencode started): nothing is set.
      let named
      if (/wiki(?:_cmd)?\.py/.test(command) && said.has(place.session)) {
        const found = await within(lookup(place, false), wait, null).catch(() => null)
        if (found && found.names) named = namedIn(said.get(place.session), found.names)
      }
      tidy()
      pending.push({ command, session: place.session, directory: place.directory || "", named, at: now() })
    },
    shellBefore(input) {
      if (!input || !input.env) return
      tidy()
      const command = String(input.command || "")
      const index = pending.findIndex((item) => item.command === command)
      if (index < 0) return
      const [hit] = pending.splice(index, 1)
      input.env.LLM_WIKI_SESSION = hit.session
      if (hit.directory) input.env.LLM_WIKI_DIR = hit.directory
      if (hit.named) input.env.LLM_WIKI_NAMED = JSON.stringify(hit.named)
    },
    /**
     * Brings the entry of `sessionID` in step with the chat's collections; resolves to true when
     * it wrote. The chat itself is asked anew every time (the app and `wiki.py chat --set` change
     * the choice from outside); a subagent takes what its chat was told in the last `ttl` ms.
     * Never holds a message up for longer than `wait`: a slow lookup still writes when it is
     * done, and opencode appends the change to the next request.
     */
    sync(sessionID) {
      if (!entries || !sessionID) return Promise.resolve(false)
      const work = (async () => {
        const place = await resolve(sessionID)
        if (!place || !place.session) return false
        return apply(String(sessionID), await lookup(place, place.session === String(sessionID)))
      })().catch(() => false)
      return within(work, wait, false)
    },
  }
}

/** The root session of a chat and its folder, asked from opencode; the session itself when opencode is slow. */
export function sessionResolver(ctx, { timeout = RESOLVE_MS } = {}) {
  const cache = new Map()
  return async (sessionID) => {
    if (!sessionID) return null
    if (cache.has(sessionID)) return cache.get(sessionID)
    const lookup = async () => {
      let root = sessionID
      let directory = ""
      try {
        for (let depth = 0; depth < 8; depth++) {
          const session = await ctx.session.get({ sessionID: root })
          directory = String((session && ((session.location && session.location.directory) || session.directory)) || directory)
          const parent = session && (session.parentID || (session.parent && session.parent.id))
          if (!parent) break
          root = parent
        }
      } catch {
        // Without an answer the chat is the session itself.
      }
      return { session: String(root), directory }
    }
    const place = await within(lookup(), timeout, null)
    if (!place) return { session: String(sessionID), directory: "" }  // not kept: next time opencode may answer
    if (cache.size > 500) cache.clear()
    cache.set(sessionID, place)
    return place
  }
}

async function register(step) {
  try {
    await step()
  } catch {
    // An opencode without this hook: the agent's commands run without the chat's choice.
  }
}

export default {
  id: NAME,
  async setup(ctx) {
    let python = ""
    try {
      // Assets first: this may be the folder copy on its last run.
      const installed = installAssets()
      python = installed.python || ""
      retireLocalCopy()
      if (installed.changed) {
        // A new version: earlier corpora and wikis become the one kind of collection (idempotent).
        void runWiki(["migrate", "--json"], { python: python || undefined, timeout: 10 * 60000 })
      }
    } catch {
      // The plugin must never keep opencode from starting; /wiki reports what is missing.
    }
    if (!ctx || !ctx.tool || !ctx.shell || !ctx.session) return
    const interpreter = () => python || (python = findPython())
    const entry = ctx.session.instructions && ctx.session.instructions.entry
    const entries = entry && entry.list && entry.put && entry.remove ? entry : null
    const plumbing = createChatPlumbing({
      resolve: sessionResolver(ctx),
      entries,
      command: () => shellCommand(interpreter()) + " " + shellPath(wikiScript()),
      chat: (place) => runWiki(["chat", "--session", place.session, ...(place.directory ? ["--dir", place.directory] : []), "--json"],
        { python: interpreter() }),
    })
    await register(() => ctx.tool.hook("execute.before", async (input) => {
      // A read in a collection that is off in this chat is refused: the model reads why.
      const why = await plumbing.guard(input).catch(() => null)
      if (why) throw new Error(why)
      await plumbing.toolBefore(input).catch(() => {})
    }))
    await register(() => ctx.shell.hook("create.before", (input) => {
      try {
        plumbing.shellBefore(input)
      } catch {
        // Without the variables wiki.py falls back to OPENCODE_SESSION_ID.
      }
    }))
    // The line about the chat's collections: an entry of the session, brought in step before each
    // message. No `context` hook: text written there sits in the system prompt, and a change of
    // it makes the model read the whole conversation again.
    await register(() => ctx.session.hook("prompt", (input) => {
      try {
        plumbing.heard(input)
      } catch {
        // Without it --named stays as the model gives it.
      }
      return entries ? plumbing.sync(input && input.sessionID).then(() => {}, () => {}) : undefined
    }))
  },
}
