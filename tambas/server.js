// Server half of opencode-tambas: keeps the skill »tambas« (TAMBAS core banking, read-only) in
// ~/.config/opencode/skills/tambas in step with this package. Windows only: the script reaches
// TAMBAS through SQL Server and ODBC (pyodbc beside it) and runs on the office Python of the plugin
// opencode4brain (python-env). No tool and no hook. The connector TAMBAS (MCP, the central
// tambas-konnektor service) is set up by the manifest, not here: brain-setup lists, switches and
// signs in only the connectors of opencode.json, and opencode fills {file:…} only there.
// Plain JavaScript on purpose: it has to load from a Git install, a release zip and a local folder.
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const MARKER = ".opencode-tambas-version"
// The marker of the copy the plugin opencode4brain wrote up to 0.22.2.
const OLD_MARKER = ".opencode4brain-version"
const NAME = "opencode-tambas"
const SKILL = "tambas"

export function configDirectory(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

/** The office Python's folder, as the plugin opencode4brain sets it up (src/office.js officeEnvDir). */
export function pythonEnvDir(env = process.env, home = os.homedir(), platform = process.platform) {
  if (env.OPENCODE_PYTHON_ENV) return env.OPENCODE_PYTHON_ENV
  if (env.XDG_CONFIG_HOME) return path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
  if (platform === "win32" && env.APPDATA) return path.join(env.APPDATA, "opencode", "python-env")
  return path.join(home, ".config", "opencode", "python-env")
}

export function interpreter(envDir, platform = process.platform) {
  return platform === "win32" ? path.join(envDir, "venv", "Scripts", "python.exe") : path.join(envDir, "venv", "bin", "python")
}

/** The shell the skill is written for: "bash" (Git Bash, what brain-setup sets up), else "powershell". */
export function shellOf(platform = process.platform, env = process.env) {
  if (platform !== "win32") return "posix"
  const name = (value) => String(value || "").split(/[\\/]/).pop().toLowerCase().replace(/\.exe$/, "")
  return /^(ba|z)?sh$/.test(name(env.SHELL) || name(env.OPENCODE_GIT_BASH_PATH)) ? "bash" : "powershell"
}

const slashes = (file, platform) => (platform === "win32" ? String(file).replace(/\\/g, "/") : String(file))

/** A path as written into the skill: `/` on Windows, in double quotes unless it is plain. */
export function shellPath(file, platform = process.platform, shell = shellOf(platform)) {
  const text = slashes(file, platform)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${shell === "powershell" ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

export function compareVersions(a, b) {
  const parts = (value) => String(value || "").trim().split(/[.+-]/).slice(0, 3).map((part) => Number.parseInt(part, 10) || 0)
  const left = parts(a), right = parts(b)
  for (let i = 0; i < 3; i++) if (left[i] !== right[i]) return left[i] < right[i] ? -1 : 1
  return 0
}

function readLines(file) {
  try {
    return fs.readFileSync(file, "utf8").split("\n")
  } catch {
    return []
  }
}

/**
 * Copies the skill (Windows only) when it is missing, comes from an older package, names another
 * Python or shell, or is the copy of opencode4brain ≤ 0.22.2: that one is replaced whole, so one
 * tambas skill is left. A newer copy of this plugin is left alone.
 */
export function installAssets({ root = packageRoot, config = configDirectory(), envDir = pythonEnvDir(), platform = process.platform,
  shell = shellOf(platform) } = {}) {
  if (platform !== "win32") return { changed: false, skipped: true }
  const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
  const target = path.join(config, "skills", SKILL)
  const [installed, usedEnv, usedShell] = readLines(path.join(target, MARKER))
  const old = fs.existsSync(path.join(target, OLD_MARKER))
  const order = installed ? compareVersions(installed, version) : -1
  if (!old && fs.existsSync(path.join(target, "SKILL.md")) && (order > 0 || (order === 0 && usedEnv === envDir && usedShell === shell))) {
    return { changed: false, version: installed }
  }
  fs.rmSync(target, { recursive: true, force: true, maxRetries: 4, retryDelay: 200 })
  fs.mkdirSync(target, { recursive: true })
  fs.cpSync(path.join(root, "skills", SKILL), target, { recursive: true, force: true })
  const quote = (file) => shellPath(file, platform, shell)
  const python = quote(interpreter(envDir, platform))
  let text = fs.readFileSync(path.join(target, "SKILL.md"), "utf8")
    .replaceAll("__PYTHON__", () => python)
    .replaceAll("__TAMBAS__", () => quote(path.join(target, "scripts", "tambas.py")))
    .replaceAll("__STATUS__", () => slashes(path.join(envDir, "status.json"), platform))
  if (shell === "powershell") {
    // As in the office skills: `a && b` is no PowerShell 5.1, and a quoted path alone is a string.
    const call = python.startsWith('"') ? " The path is quoted: put `&` before it (`& \"…python.exe\" …`)." : ""
    text = text.replace(/\n(If `[^`\n]+` does not exist)/, (_, start) => "\nThe shell is PowerShell: join commands with `;`, not `&&`." + call + "\n\n" + start)
  }
  fs.writeFileSync(path.join(target, "SKILL.md"), text)
  fs.writeFileSync(path.join(target, MARKER), version + "\n" + envDir + "\n" + shell + "\n")
  return { changed: true, version, previous: installed || (old ? "opencode4brain" : "") }
}

/** True when opencode.json names a package install of this plugin (Git or registry). */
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
      if (/::path:tambas$/.test(value) || /^(?:npm:)?opencode-tambas(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/** A copy under plugins/ is moved aside once opencode.json names a package install (as in the other plugins). */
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

export default {
  id: NAME,
  async setup() {
    try {
      installAssets()
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting; the skill is then missing or old.
    }
  },
}
