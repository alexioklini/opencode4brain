// Server half of opencode-uebersetzungen: keeps the skill »uebersetzen« (text and the script
// scripts/uebersetzen.py, Python standard library only) in ~/.config/opencode/skills/uebersetzen in
// step with this package. brain-setup shows »Übersetzungen« in its window when the skill is there
// and runs the script for documents; a chat uses the skill to translate a document with its own
// model. No tool and no hook (docs/vorschlag-uebersetzungen.md). Plain JavaScript on purpose: it
// has to load from a Git install, a release zip and a local folder without a build.
import { spawnSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { ensure, pythonEnvDirectory, platformKey, ueDir, waitForOffice } from "./umgebung.js"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const MARKER = ".opencode-uebersetzungen-version"
const NAME = "opencode-uebersetzungen"
const SKILL = "uebersetzen"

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

function readVersion(file) {
  try {
    return fs.readFileSync(file, "utf8").trim()
  } catch {
    return ""
  }
}

/**
 * Copies the skill (SKILL.md, scripts/) when it is missing or comes from an older package. A
 * newer installed version is left alone, so an older copy of the plugin never downgrades it.
 * In SKILL.md `python scripts/uebersetzen.py` becomes the interpreter and the full path of the
 * installed script.
 */
export function installAssets({ root = packageRoot, config = configDirectory(), python, envDir = pythonEnvDirectory() } = {}) {
  const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
  const skill = path.join(config, "skills", SKILL)
  const marker = path.join(skill, MARKER)
  const [installed, used = ""] = readVersion(marker).split("\n")
  // The environment of the translations (PyMuPDF, recognition) once it is there, else any Python 3.10+.
  const interpreter = python || ownPython(envDir) || findPython()
  const present = ["SKILL.md", path.join("scripts", "uebersetzen.py")].every((file) => fs.existsSync(path.join(skill, file)))
  // Never downgraded; the same version again only when the skill should name another Python.
  const order = installed ? compareVersions(installed, version) : -1
  if (present && (order > 0 || (order === 0 && (!used || used === interpreter)))) {
    return { changed: false, version: installed }
  }
  fs.rmSync(skill, { recursive: true, force: true })
  fs.mkdirSync(skill, { recursive: true })
  fs.cpSync(path.join(root, "skills", SKILL), skill, {
    recursive: true, force: true, filter: (source) => !/__pycache__|\.pyc$/.test(source),
  })
  const skillFile = path.join(skill, "SKILL.md")
  const script = shellPath(path.join(skill, "scripts", "uebersetzen.py"))
  fs.writeFileSync(skillFile, fs.readFileSync(skillFile, "utf8").replace(/\bpython scripts\/uebersetzen\.py\b/g, () => `${interpreter} ${script}`))
  fs.writeFileSync(marker, version + "\n" + interpreter + "\n")
  return { changed: true, version, previous: installed, python: interpreter }
}

/** The Python of python-env/uebersetzungen (umgebung.js), as a shell path; "" while it is not set up. */
export function ownPython(envDir = pythonEnvDirectory(), platform = process.platform) {
  const venv = path.join(ueDir(envDir), "venv")
  const python = platform === "win32" ? path.join(venv, "Scripts", "python.exe") : path.join(venv, "bin", "python")
  return fs.existsSync(python) ? shellPath(python, platform) : ""
}

/**
 * The environment in the background: once opencode4brain's Python is there, the parts this platform
 * needs are fetched and checked (umgebung.js); then the skill names its Python. Never in the way of
 * opencode's start. OPENCODE4BRAIN_UEBERSETZUNGEN=off switches it off, OPENCODE4BRAIN_UEBERSETZUNGEN_SOURCE
 * names a folder or URL with the packages instead of GitHub.
 */
export function startEnvironment(env = process.env, { wait = {} } = {}) {
  if (/^(off|0|false)$/i.test(env.OPENCODE4BRAIN_UEBERSETZUNGEN || "") || !platformKey()) return null
  const envDir = pythonEnvDirectory(env)
  return waitForOffice(envDir, wait)
    .then(() => ensure({ envDir, source: env.OPENCODE4BRAIN_UEBERSETZUNGEN_SOURCE || "" }))
    .then((result) => {
      if (result && result.state === "ready") installAssets({ config: configDirectory(env), envDir })
      return result
    })
    .catch(() => null)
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
      if (/::path:uebersetzungen$/.test(value) || /^(?:npm:)?opencode-uebersetzungen(?:@|$)/.test(value)) return true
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

export default {
  id: NAME,
  async setup() {
    try {
      installAssets()
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting; brain-setup shows no »Übersetzungen« then.
    }
    startEnvironment()
  },
}
