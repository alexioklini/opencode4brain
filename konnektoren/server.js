// Server half of opencode-konnektoren. The choice per chat lives in the terminal half (tui.js)
// and the desktop half (gui-experimental.cjs); it is written into the session's own rules.
// On purpose this half registers no hook and no tool: nothing here may change what the model
// is sent, or switching would change the start of the conversation and cost the model's cache
// (docs/plan-skills-konnektoren-0-ergebnis.md, 7). It only keeps one copy of the plugin loaded.
// Plain JavaScript: it has to load from a Git install, a release zip and a local folder.
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const NAME = "opencode-konnektoren"

export function configDirectory(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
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
      if (/::path:konnektoren$/.test(value) || /^(?:npm:)?opencode-konnektoren(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/**
 * A plugin folder under plugins/ loads on its own, next to a package install of the same
 * plugin; the commands would then be there twice. So the folder is moved out of plugins/ and
 * kept as a backup once opencode.json names a package install (same as opencode-ansichten).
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
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting.
    }
  },
}
