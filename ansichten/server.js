// Server half of opencode-ansichten: keeps the skill brain-ansichten (text, check script and
// renderer) in ~/.config/opencode/skills/brain-ansichten in step with this package. brain-setup
// reads ui/board.js and ui/board.css from there and runs scripts/ansichten.py to check pages.
// Plain JavaScript on purpose: it has to load from a Git install, a release zip and a local
// folder without a build.
import { spawnSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const MARKER = ".opencode-ansichten-version"
const NAME = "opencode-ansichten"
const SKILL = "brain-ansichten"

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

/**
 * A path as written into the skill for the shell: with `/` on Windows (a backslash path breaks in
 * Git Bash; PowerShell and Python take `/`), in double quotes unless it holds only plain characters.
 */
export function shellPath(file, platform = process.platform) {
  const windows = platform === "win32"
  const text = windows ? String(file).replace(/\\/g, "/") : String(file)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${windows ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

/**
 * The command line that starts Python 3.10+: the shared python-env of opencode4brain first (as
 * brain-setup does), else python3, python or the py launcher (Windows).
 */
export function findPython(platform = process.platform, probe = runs, shared = sharedPython(platform)) {
  // the shared one is set up and checked by the plugin: no probe (a cold start on Windows can take longer than its 8 s)
  if (shared) return shellPath(shared, platform)
  const candidates = platform === "win32"
    ? [["python", []], ["py", ["-3"]], ["python3", []]]
    : [["python3", []], ["python", []]]
  for (const [command, args] of candidates) {
    if (probe(command, args)) return [command, ...args].join(" ")
  }
  return platform === "win32" ? "python" : "python3"
}

/** True when the installed SKILL.md calls its script with this interpreter. */
function names(skillFile, interpreter) {
  try {
    return fs.readFileSync(skillFile, "utf8").includes(interpreter + " " + shellPath(path.join(path.dirname(skillFile), "scripts", "ansichten.py")))
  } catch {
    return false
  }
}

function readVersion(file) {
  try {
    return fs.readFileSync(file, "utf8").trim()
  } catch {
    return ""
  }
}

/**
 * Copies the skill (SKILL.md, scripts/, ui/) when it is missing or comes from an older package.
 * A newer installed version is left alone, so an older copy of the plugin never downgrades it.
 * In SKILL.md and references/ `python scripts/ansichten.py` becomes the interpreter and the full path of the
 * installed script.
 */
export function installAssets({ root = packageRoot, config = configDirectory(), python } = {}) {
  const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
  const skill = path.join(config, "skills", SKILL)
  const marker = path.join(skill, MARKER)
  const installed = readVersion(marker)
  const present = ["SKILL.md", path.join("scripts", "ansichten.py"), path.join("ui", "board.js"), path.join("ui", "board.css")]
    .every((file) => fs.existsSync(path.join(skill, file)))
  // The same version again when the skill should name another Python: the shared one came after
  // the copy (Bank, 22.12.2026: SKILL.md said `python`, on Windows the Store's stub – »Python wurde
  // nicht gefunden« – and the model searched the disk for another one).
  const interpreter = python || findPython()
  const order = installed ? compareVersions(installed, version) : -1
  if (present && (order > 0 || (order === 0 && names(path.join(skill, "SKILL.md"), interpreter)))) {
    return { changed: false, version: installed }
  }
  fs.rmSync(skill, { recursive: true, force: true })
  fs.mkdirSync(skill, { recursive: true })
  fs.cpSync(path.join(root, "skills", SKILL), skill, {
    recursive: true, force: true, filter: (source) => !/__pycache__|\.pyc$/.test(source),
  })
  const script = shellPath(path.join(skill, "scripts", "ansichten.py"))
  for (const file of [path.join(skill, "SKILL.md"), path.join(skill, "references", "ki-applikation.md")]) {
    fs.writeFileSync(file, fs.readFileSync(file, "utf8").replace(/\bpython scripts\/ansichten\.py\b/g, () => `${interpreter} ${script}`))
  }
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
      if (/::path:ansichten$/.test(value) || /^(?:npm:)?opencode-ansichten(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/**
 * A plugin folder under plugins/ loads on its own, next to a package install of the same
 * plugin; opencode then runs only the folder. So the folder is moved out of plugins/ and kept as
 * a backup once opencode.json names a package install (same as opencode-wiki).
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

/**
 * Told to the model in every chat: smaller models do not open the skill on their own (canto-4 on
 * 06.12.2026 answered comparisons and deadline lists with Markdown tables). Short on purpose.
 */
export const VIEW_NOTE = [
  "This chat runs in the Brain-Agent app, which can draw a view (table, chart, key figures, form) from a ```brain-ansicht block.",
  "When your answer compares options, lists several records, numbers or deadlines, needs details the user has not given, or prepares an action with several steps:",
  "load the skill brain-ansichten first, check the block as it says, then answer with the view. Never write a brain-ansicht block without the skill. Short answers and explanations stay text.",
  "»Erstelle/Zeig ein Dashboard, eine Übersicht, Auswertung, Tabelle oder ein Diagramm« means such a view in this chat, not a file: do not write an HTML, Markdown or image file for it unless the user names a file or a format (PNG, PDF, Excel …).",
].join(" ")

export default {
  id: NAME,
  async setup(ctx) {
    const options = (ctx && ctx.options) || {}
    try {
      installAssets()
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting; brain-setup reports a missing skill.
    }
    if (!ctx || !ctx.session || options.note === false) return
    try {
      await ctx.session.hook("context", async (input) => {
        if (Array.isArray(input.system)) input.system.push({ type: "text", text: VIEW_NOTE })
      })
    } catch {
      // An opencode without this hook: the skill is still offered by its description.
    }
  },
}
