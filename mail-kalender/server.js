// Server half of opencode-mail-kalender: keeps the skill »mail-kalender« in
// ~/.config/opencode/skills/mail-kalender in step with this package and puts the program brain-mail
// of this platform beside it (programm.js) – the user's own mail and calendar, read-only (Outlook
// classic on Windows, Apple Mail and Calendar on the Mac). No tool and no hook
// (docs/plan-mail-kalender.md). Plain JavaScript on purpose: it has to load from a Git install, a
// release zip and a local folder without a build.
import fs from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { compareVersions, configDirectory, ensure, programPath, statusPath } from "./programm.js"

export { compareVersions, configDirectory }

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const MARKER = ".opencode-mail-kalender-version"
const NAME = "opencode-mail-kalender"
const SKILL = "mail-kalender"

/**
 * A path as written into the skill for the shell: with `/` on Windows (a backslash path breaks in
 * Git Bash), in double quotes unless it holds only plain characters.
 */
export function shellPath(file, platform = process.platform) {
  const windows = platform === "win32"
  const text = windows ? String(file).replace(/\\/g, "/") : String(file)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${windows ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

function readVersion(file) {
  try {
    return fs.readFileSync(file, "utf8").trim()
  } catch {
    return ""
  }
}

/**
 * Copies the skill when it is missing or comes from an older package; a newer one is left alone,
 * so an older copy of the plugin never downgrades it. In SKILL.md __BRAIN_MAIL__ becomes the
 * program's path and __STATUS__ the path of status.json (with `/` on Windows).
 */
export function installAssets({ root = packageRoot, config = configDirectory(), platform = process.platform } = {}) {
  const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
  const skill = path.join(config, "skills", SKILL)
  const marker = path.join(skill, MARKER)
  const program = shellPath(programPath(config, platform), platform)
  const [installed, used = ""] = readVersion(marker).split("\n")
  const order = installed ? compareVersions(installed, version) : -1
  if (fs.existsSync(path.join(skill, "SKILL.md")) && (order > 0 || (order === 0 && used === program))) {
    return { changed: false, version: installed }
  }
  fs.rmSync(skill, { recursive: true, force: true })
  fs.mkdirSync(skill, { recursive: true })
  fs.cpSync(path.join(root, "skills", SKILL), skill, { recursive: true, force: true })
  const skillFile = path.join(skill, "SKILL.md")
  const status = platform === "win32" ? statusPath(config).replace(/\\/g, "/") : statusPath(config)
  fs.writeFileSync(skillFile, fs.readFileSync(skillFile, "utf8").replaceAll("__BRAIN_MAIL__", () => program).replaceAll("__STATUS__", () => status))
  fs.writeFileSync(marker, version + "\n" + program + "\n")
  return { changed: true, version, previous: installed, program }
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
      if (/::path:mail-kalender$/.test(value) || /^(?:npm:)?opencode-mail-kalender(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/**
 * A plugin folder under plugins/ loads on its own, next to a package install of the same plugin;
 * opencode then runs only the folder. So the folder is moved out of plugins/ and kept as a backup
 * once opencode.json names a package install (same as the other plugins of this repository).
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
 * The program in the background, never in the way of opencode's start. OPENCODE4BRAIN_MAIL=off
 * switches it off, OPENCODE4BRAIN_MAIL_SOURCE names a folder or URL with the zips instead of GitHub.
 * A failure is in status.json, which the skill reads.
 */
export function startProgram(env = process.env) {
  if (/^(off|0|false)$/i.test(env.OPENCODE4BRAIN_MAIL || "")) return null
  return ensure({ config: configDirectory(env), source: env.OPENCODE4BRAIN_MAIL_SOURCE || "" }).catch(() => null)
}

export default {
  id: NAME,
  async setup() {
    try {
      installAssets()
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting; the skill is then missing.
    }
    startProgram()
  },
}
