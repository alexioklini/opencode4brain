// Server half of opencode-wiki: keeps the llm-wiki skill and the /wiki command in
// ~/.config/opencode in step with this package. Plain JavaScript on purpose: it has
// to load from a Git install, a release zip and a local folder without a build.
import { spawnSync } from "node:child_process"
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

function runs(command, args) {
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
export function findPython(platform = process.platform, probe = runs) {
  const candidates = platform === "win32"
    ? [["python", []], ["py", ["-3"]], ["python3", []]]
    : [["python3", []], ["python", []]]
  for (const [command, args] of candidates) {
    if (probe(command, args)) return [command, ...args].join(" ")
  }
  // No Python on the machine: the one the opencode4brain plugin set up for Office and PDF
  // files runs the scripts as well (they need the standard library only).
  const shared = sharedPython(platform)
  if (shared && probe(shared, [])) return quote(shared)
  return platform === "win32" ? "python" : "python3"
}

/** The interpreter of ~/.config/opencode/python-env (Windows: %APPDATA%\\opencode\\python-env), if set up. */
export function sharedPython(platform = process.platform, env = process.env, home = os.homedir()) {
  const base = env.OPENCODE_PYTHON_ENV || (env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
    : platform === "win32" && env.APPDATA ? path.join(env.APPDATA, "opencode", "python-env") : path.join(home, ".config", "opencode", "python-env"))
  const python = platform === "win32" ? path.join(base, "venv", "Scripts", "python.exe") : path.join(base, "venv", "bin", "python")
  return fs.existsSync(python) && fs.existsSync(path.join(base, "versions.json")) ? python : ""
}

function quote(file) {
  return /\s/.test(file) ? `"${file}"` : file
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
  if (present && installed && compareVersions(installed, version) >= 0) {
    return { changed: false, version: installed }
  }
  const interpreter = python || findPython()
  fs.mkdirSync(skill, { recursive: true })
  fs.cpSync(path.join(root, "skills", "llm-wiki"), skill, { recursive: true, force: true })
  const skillFile = path.join(skill, "SKILL.md")
  if (interpreter !== "python") {
    // The skill text says `python scripts/…`; write the command that works here.
    fs.writeFileSync(skillFile, fs.readFileSync(skillFile, "utf8").replace(/\bpython (?=scripts\/)/g, interpreter + " "))
  }
  const script = quote(path.join(skill, "scripts", "wiki_cmd.py"))
  const template = fs.readFileSync(path.join(root, "commands", "wiki.md.template"), "utf8")
  fs.mkdirSync(path.dirname(command), { recursive: true })
  fs.writeFileSync(command, template.replaceAll("__PYTHON__", interpreter).replaceAll("__WIKI_CMD__", script))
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

export default {
  id: NAME,
  setup() {
    try {
      // Assets first: this may be the folder copy on its last run.
      installAssets()
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting; /wiki reports what is missing.
    }
  },
}
