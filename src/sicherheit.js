// What happened for safety in a chat (operator's decision 2026-12-18): the button »Sicherheit« above
// the chat in Brain Agent shows it. One file per main chat,
// <opencode config dir>/opencode4brain/sicherheit/<chat>.jsonl, one JSON line per entry
// {at (ISO), kind, …}; a subagent's entries go to the chat that started it. Kinds:
//   sperre      a hard lock refused a tool call: {lock, tool, command, reason}
//   pruefung    the check of a shell command (befehle.js): {outcome: lokal | erlaubt | rueckfrage |
//               fehler, command, reasons [{label, p}], model, cached}
//   rueckfrage  opencode asked the user: {request, permission, command, message, own}
//   antwort     the user's answer to it: {request, reply: once | always | reject}
// The command is kept as it went to the router (placeholders of the PII vault); what never went there
// is masked the same way before it is written (server.js). Known kinds of secrets are blanked as
// well. At most SEC_MAX lines: the file is cut back now and then. The window reads it (Brain Setup,
// GET /api/sicherheit) and deletes it with the chat. Writing never throws.
// Plain script without imports or exports, like websperre.js: build.mjs inlines it into the server half.

const SEC_MAX = 500
// A file is cut back on its first entry in this process and after every SEC_TRIM_EVERY entries.
const SEC_TRIM_EVERY = 50
const SEC_TEXT_MAX = 2000
// The user-facing reason of each hard lock (the model reads its own, longer text).
const SEC_LOCK_REASON = {
  programm: "Dieses Programm ist auf diesem Gerät gesperrt.",
  zugang: "Gespeicherte Zugangsdaten bleiben für das Modell gesperrt.",
  postfach: "Mail und Kalender nur über den Skill »Mail und Kalender«.",
  konfig: "Die Einstellungen von Brain Agent ändert nur der Nutzer.",
  web: "Diese Webadresse ist gesperrt.",
  ordner: "Liegt außerhalb der Ordner dieses Chats.",
}

/** `text` without what looks like a password or key (router keys, bearer tokens, password=…, user:password@). */
function secScrub(text) {
  return String(text === undefined || text === null ? "" : text)
    .replace(/\blru?-[A-Za-z0-9_-]{8,}/g, "***")
    .replace(/\b(bearer|basic)\s+[A-Za-z0-9._~+\/=-]{8,}/gi, "$1 ***")
    .replace(/\b((?:pass(?:word|wort)?|passwd|pwd|token|secret|api[_-]?key|apikey|access[_-]?key)\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s&;|'"]+)/gi, "$1***")
    .replace(/(\/\/[^\s\/:@]+:)[^\s\/@]+@/g, "$1***@")
    .replace(/(\s-u\s+['"]?[^\s:'"]+:)[^\s'"]+/g, "$1***")
}

/** One entry as it is written: known fields only, texts scrubbed and cut. */
function secClean(entry) {
  const text = (value) => {
    const s = secScrub(value)
    return s.length > SEC_TEXT_MAX ? s.slice(0, SEC_TEXT_MAX) + " …" : s
  }
  const out = { kind: String(entry.kind) }
  for (const [key, value] of Object.entries(entry)) {
    if (key === "kind" || key === "at" || value === undefined || value === null) continue
    if (key === "reasons") {
      out.reasons = (Array.isArray(value) ? value : []).slice(0, 10)
        .map((one) => ({ label: text(one && one.label).slice(0, 200), p: Number(one && one.p) || 0 }))
        .filter((one) => one.label)
    } else if (typeof value === "string") out[key] = text(value)
    else if (typeof value === "boolean" || typeof value === "number") out[key] = value
  }
  return out
}

/**
 * The log. deps: {fs, root (folder), emit(sessionID, entry) (optional), now() (ms, optional)}.
 * append(sessionID, entry) writes one line and returns it (null when nothing was written);
 * read(sessionID) gives the entries, oldest first; file(sessionID) its path.
 */
function createSicherheitslog(deps) {
  const { fs, root } = deps
  const now = typeof deps.now === "function" ? deps.now : () => Date.now()
  const safe = (id) => String(id || "").replace(/[^A-Za-z0-9_-]/g, "_").slice(0, 120)
  const file = (id) => `${root}/${safe(id)}.jsonl`
  const written = new Map()   // file → entries since its last cut
  const trim = (target) => {
    try {
      const lines = fs.readFileSync(target, "utf8").split("\n").filter((line) => line.trim())
      if (lines.length <= SEC_MAX) return
      const tmp = `${target}.${typeof process === "undefined" ? 0 : process.pid}.tmp`
      fs.writeFileSync(tmp, lines.slice(-SEC_MAX).join("\n") + "\n")
      fs.renameSync(tmp, target)
    } catch {}
  }
  return {
    file,
    append(sessionID, entry) {
      try {
        if (!sessionID || !entry || !entry.kind) return null
        const line = { at: new Date(now()).toISOString(), ...secClean(entry) }
        const target = file(sessionID)
        fs.mkdirSync(root, { recursive: true })
        fs.appendFileSync(target, JSON.stringify(line) + "\n")
        const count = written.has(target) ? written.get(target) + 1 : SEC_TRIM_EVERY
        if (count >= SEC_TRIM_EVERY) {
          trim(target)
          written.delete(target)
          if (written.size > 500) written.clear()
          written.set(target, 0)
        } else written.set(target, count)
        try { if (deps.emit) void Promise.resolve(deps.emit(String(sessionID), line)).catch(() => {}) } catch {}
        return line
      } catch {
        return null
      }
    },
    read(sessionID) {
      try {
        return fs.readFileSync(file(sessionID), "utf8").split("\n").filter((line) => line.trim())
          .map((line) => { try { return JSON.parse(line) } catch { return null } }).filter(Boolean)
      } catch {
        return []
      }
    },
  }
}

/** What a tool call is about, as one line: the shell command, else the path or address, else its arguments. */
function secToolText(tool, args) {
  if (typeof args === "string") return args
  if (!args || typeof args !== "object") return String(tool || "")
  for (const key of ["command", "code", "url", "filePath", "file_path", "path", "pattern"]) {
    if (typeof args[key] === "string" && args[key].trim()) return args[key]
  }
  try { return String(tool || "") + " " + JSON.stringify(args) } catch { return String(tool || "") }
}
