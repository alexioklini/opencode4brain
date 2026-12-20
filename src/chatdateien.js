// Which files a chat made (docs/plan-loeschen-dsgvo.md, stage 1; plugin 0.30.0). After the model's
// own tools (write, edit, patch, shell, code mode) the plugin notes in
// ~/.brain-setup/chats/<chat>.json the files of the chat's results folder that came into being
// after the chat began, and the files the model wrote itself that did:
//   { "chat", "arbeit": "<work folder>", "ergebnisordner": "<results folder>", "ordner": "<chat's folder>",
//     "ergebnisse": [{ "pfad", "angelegt", "groesse", "geaendert" }] }
// Only paths, no content. Brain Setup deletes from it (»Ergebnisse mitlöschen«) only what is still
// as the chat left it (size and time of the last change unchanged): a file the user changed since
// stays. The model may not read these lists (src/ordner.js closes the folder).
// Plain script without imports or exports, like zugang.js: build.mjs inlines it into the server half.

const CHAT_FILE_TOOLS = ["write", "edit", "multiedit", "patch", "apply_patch", "bash", "shell", "execute"]
const CHAT_FILES_MAX = 2000
const CHAT_SCAN_MAX = 5000
const CHAT_SCAN_DEPTH = 4

/** Files below `folder` that came into being at or after `since` (ms): [{pfad, angelegt, groesse, geaendert}]. */
function chatScan(fs, folder, since, limit) {
  const out = []
  if (!folder || !(since > 0)) return out
  let seen = 0
  const walk = (dir, depth) => {
    let names = []
    try { names = fs.readdirSync(dir, { withFileTypes: true }) } catch { return }
    for (const entry of names) {
      if (++seen > (limit || CHAT_SCAN_MAX) || out.length >= CHAT_FILES_MAX) return
      if (entry.name.startsWith(".")) continue
      const file = dir + "/" + entry.name
      if (entry.isDirectory()) {
        if (depth < CHAT_SCAN_DEPTH) walk(file, depth + 1)
        continue
      }
      if (!entry.isFile()) continue
      const one = chatStat(fs, file, since)
      if (one) out.push(one)
    }
  }
  walk(String(folder).replace(/\\/g, "/").replace(/\/+$/, ""), 0)
  return out
}

/** One file as noted, or null when it is older than the chat (or gone). */
function chatStat(fs, file, since) {
  try {
    const stat = fs.statSync(file)
    if (!stat.isFile()) return null
    const born = stat.birthtimeMs > 0 ? stat.birthtimeMs : stat.ctimeMs
    if (!(born >= since)) return null
    return { pfad: String(file).replace(/\\/g, "/"), angelegt: new Date(born).toISOString(), groesse: stat.size, geaendert: new Date(stat.mtimeMs).toISOString() }
  } catch {
    return null
  }
}

/** The paths a write tool names (also in an apply_patch text). */
function chatToolPaths(tool, args) {
  const name = String(tool || "").toLowerCase()
  if (!args || typeof args !== "object" || !["write", "edit", "multiedit", "patch", "apply_patch"].includes(name)) return []
  const paths = []
  for (const [key, value] of Object.entries(args)) {
    if (typeof value === "string" && /^(filepath|file_path|path|file)$/i.test(key) && value.trim()) paths.push(value.trim())
    if (typeof value === "string") {
      for (const match of value.matchAll(/^\*\*\*\s+(?:add|update)\s+file:\s*(.+)$|^\*\*\*\s+move\s+to:\s*(.+)$/gim)) paths.push((match[1] || match[2]).trim())
    }
  }
  return paths
}

/**
 * The list of each chat. deps: {fs, root (~/.brain-setup/chats)}. note(sessionID, {arbeit, ordner,
 * dateien}) merges: a known path keeps when it came, gets the newest size and time (the chat
 * changed it again); a new one is added; at most CHAT_FILES_MAX. Written atomically (tmp + rename).
 */
function createChatDateien(deps) {
  const { fs, root } = deps
  const safe = (id) => String(id || "").replace(/[^A-Za-z0-9_-]/g, "_")
  const file = (id) => `${root}/${safe(id)}.json`
  const read = (id) => {
    try {
      const data = JSON.parse(fs.readFileSync(file(id), "utf8"))
      return data && typeof data === "object" ? data : null
    } catch {
      return null
    }
  }
  const note = (sessionID, info) => {
    if (!sessionID || !info) return null
    const before = read(sessionID) || { chat: String(sessionID), ergebnisse: [] }
    const list = Array.isArray(before.ergebnisse) ? before.ergebnisse : []
    // one file, one entry: macOS and Windows ignore case (C:\a\B.docx is c:/a/b.docx)
    const nocase = typeof process === "undefined" || process.platform !== "linux"
    const key = (p) => { const k = String(p || "").replace(/\\/g, "/"); return nocase ? k.toLowerCase() : k }
    const byPath = new Map(list.map((one) => [key(one.pfad), one]))
    let changed = !read(sessionID)
    for (const one of info.dateien || []) {
      if (!one || !one.pfad) continue
      const had = byPath.get(key(one.pfad))
      if (had) {
        if (had.groesse !== one.groesse || had.geaendert !== one.geaendert) {
          had.groesse = one.groesse
          had.geaendert = one.geaendert
          changed = true
        }
      } else if (byPath.size < CHAT_FILES_MAX) {
        const entry = { pfad: one.pfad, angelegt: one.angelegt, groesse: one.groesse, geaendert: one.geaendert }
        byPath.set(key(one.pfad), entry)
        list.push(entry)
        changed = true
      }
    }
    for (const key of ["arbeit", "ergebnisordner", "ordner"]) {
      const value = info[key] ? String(info[key]).replace(/\\/g, "/") : ""
      if (value && before[key] !== value) { before[key] = value; changed = true }
    }
    if (!changed) return before
    before.ergebnisse = list
    save(sessionID, before)
    return before
  }
  const save = (sessionID, data) => {
    try {
      fs.mkdirSync(root, { recursive: true })
      const tmp = `${file(sessionID)}.${process.pid}.tmp`
      fs.writeFileSync(tmp, JSON.stringify(data, null, 1))
      fs.renameSync(tmp, file(sessionID))
    } catch {}
  }
  /** Sets one more key of the chat's note (e.g. `freigaben`, ordner.js); the rest stays. */
  const keep = (sessionID, key, value) => {
    if (!sessionID || !key) return
    const before = read(sessionID) || { chat: String(sessionID), ergebnisse: [] }
    before[key] = value
    save(sessionID, before)
  }
  return { note, read, file, keep }
}
