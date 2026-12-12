// Server half of opencode-konnektoren. The choice per chat lives in the terminal half (tui.js)
// and the desktop half (gui-experimental.cjs); it is written into the session's own rules.
// Nothing here changes the start of what the model is sent: switching would otherwise cost the
// model's cache (docs/plan-skills-konnektoren-0-ergebnis.md, 7). This half keeps one copy of the
// plugin loaded and, since 1.0.4, tells the model which connector that is on in the chat does not
// work right now (konnModelNote in src/core.js): an entry of the session, brought in step before
// each message – opencode appends a change, the start stays as it was (the same way as the wiki's
// line about knowledge, wiki/server.js).
// Built by build.mjs from src/server.js with src/core.js inlined, and kept in the repository: an
// install from it runs no build.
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

const NOTE_MS = 1500   // longest a message waits for the line; a slow answer still writes when it is done

/** `promise`, or `fallback` once `ms` have passed. */
function within(promise, ms, fallback) {
  let timer
  const late = new Promise((resolve) => { timer = setTimeout(() => resolve(fallback), ms) })
  return Promise.race([promise, late]).finally(() => clearTimeout(timer))
}

/**
 * Keeps the entry KONN_NOTE_KEY of a session in step with its connectors: written only when the
 * line differs, taken away when there is nothing to say. deps: {client: {session.get, mcp.list},
 * device, entries: {list, put, remove}}. sync(sessionID) resolves to true when it wrote.
 */
export function createNoteSync({ client, device, entries, wait = NOTE_MS }) {
  const queues = new Map()   // session -> its writes, one after the other
  return {
    sync(sessionID) {
      if (!sessionID) return Promise.resolve(false)
      const id = String(sessionID)
      const step = (queues.get(id) || Promise.resolve()).then(async () => {
        const text = await konnNoteFor({ client, device }, id)
        const list = await entries.list({ sessionID: id })
        const have = (Array.isArray(list) ? list : []).find((entry) => entry && entry.key === KONN_NOTE_KEY)
        if (text ? have && have.value === text : !have) return false
        if (text) await entries.put({ sessionID: id, key: KONN_NOTE_KEY, value: text })
        else await entries.remove({ sessionID: id, key: KONN_NOTE_KEY })
        return true
      }).catch(() => false)
      if (queues.size > 200) queues.clear()
      queues.set(id, step)
      return within(step, wait, false)
    },
  }
}

/** The levels file of brain-setup, read when asked (it changes while opencode runs). */
function readDevice() {
  return konnReadDevice({ read: (file) => fs.readFileSync(file, "utf8"), exists: fs.existsSync, path, env: process.env, home: os.homedir() }, [])
}

export default {
  id: NAME,
  async setup(ctx) {
    try {
      retireLocalCopy()
    } catch {
      // The plugin must never keep opencode from starting.
    }
    const entry = ctx && ctx.session && ctx.session.instructions && ctx.session.instructions.entry
    if (!entry || !entry.list || !entry.put || !entry.remove || !ctx.mcp || !ctx.mcp.list || !ctx.session.get || !ctx.session.hook) return
    const notes = createNoteSync({ client: { session: ctx.session, mcp: ctx.mcp }, device: async () => readDevice(), entries: entry })
    try {
      await ctx.session.hook("prompt", (input) => notes.sync(input && input.sessionID).then(() => {}, () => {}))
    } catch {
      // An opencode without this hook: the model is not told about a connector that does not work.
    }
  },
}
