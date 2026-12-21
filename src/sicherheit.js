// What happened for safety in a chat (operator's decision 2026-12-18): the button »Sicherheit« above
// the chat in Brain Agent shows it. One file per main chat,
// <opencode config dir>/opencode4brain/sicherheit/<chat>.jsonl, one JSON line per entry
// {at (ISO), kind, …}; a subagent's entries go to the chat that started it. Kinds:
//   sperre      a hard lock refused a tool call: {lock, tool, command, reason}; the router blocked a
//               command (lock "befehl") or withheld a task or read content (lock "auftrag"/"inhalt",
//               inhalte.js: also name, key, reasons, model)
//   pruefung    the check of a shell command (befehle.js): {outcome: lokal | erlaubt | rueckfrage |
//               fehler, command, reasons [{label, p}], model, cached}
//   hinweis     the check of task or read content found something (inhalte.js): {art: auftrag |
//               inhalt, source, name, command (masked excerpt), reasons, model, cached}
// `meldung`: a German sentence the window shows at once (a hint, a block); `unattended`: a run
// nobody watches (no question, no notice).
//   rueckfrage  opencode asked the user: {request, permission, command, message, own}; or the check of
//               task and read content asked (inhalte.js): {lock: auftrag | inhalt, frage, reply: ja |
//               nein | zeit, key, art, source, name, command, reasons, model, ms {vorher, pruefung, anzeige,
//               antwort} (ms from the request to the router, the check, a screen taking it, the answer)}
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
  pruefer: "Der Prüfer darf nur belege.py ausführen und nur in seinen Hilfsordner schreiben.",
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
    } else if (key === "ms" && typeof value === "object") {
      // how long the check of task and read content took (inhalte.js): numbers only
      const ms = {}
      for (const [name, n] of Object.entries(value)) if (/^[a-z]{1,20}$/.test(name) && Number.isFinite(n)) ms[name] = Math.round(n)
      if (Object.keys(ms).length) out.ms = ms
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

// What only the plugin knows goes to the router as well, which collects the findings of all
// devices (POST /v1/security-events; the router records its own check answers itself):
//   sperre-lokal  a hard lock of this device refused a tool call: {lock, text: the masked command,
//                 unattended: true in a run nobody watches}
//   antwort       the user's answer to a question of the command check: {answer: erlaubt-einmal |
//                 erlaubt-immer | abgelehnt, request_id: what the router returned for that check, text};
//                 of the check of task and read content: erlaubt | abgelehnt | keine-antwort
// Gathered and sent every SEC_REPORT_MS or at SEC_REPORT_BATCH events, without waiting for it; an
// error drops the batch, 404 (an older router) stops sending for this process.
const SEC_REPORT_MS = 10000
const SEC_REPORT_BATCH = 20
const SEC_REPORT_TEXT = 4000
const SEC_ANSWER_LABEL = { once: "erlaubt-einmal", always: "erlaubt-immer", reject: "abgelehnt", ja: "erlaubt", nein: "abgelehnt", zeit: "keine-antwort" }

/**
 * deps: {request(body) → {status}, hostname, os, now() (ms, optional), everyMs, batch (≤ 50)}.
 * report(sessionID, {check, lock?, answer?, requestId?, text, unattended?}) queues one as `type` (`unattended`:
 * a run nobody watches); flush() sends what is there.
 */
function createSicherheitsmeldungen(deps) {
  const now = typeof deps.now === "function" ? deps.now : () => Date.now()
  const every = Number(deps.everyMs) > 0 ? Number(deps.everyMs) : SEC_REPORT_MS
  const batch = Math.min(50, Number(deps.batch) > 0 ? Number(deps.batch) : SEC_REPORT_BATCH)
  let queue = []
  let timer = null
  let stopped = false
  function flush() {
    if (timer) { clearTimeout(timer); timer = null }
    if (stopped || !queue.length) return Promise.resolve()
    const events = queue.slice(0, batch)
    queue = queue.slice(batch)
    if (queue.length && !timer) { timer = setTimeout(() => { timer = null; void flush() }, every); if (timer && timer.unref) timer.unref() }
    return Promise.resolve().then(() => deps.request({ events })).then((answer) => {
      if (answer && Number(answer.status) === 404) { stopped = true; queue = [] }
    }).catch(() => {})
  }
  return {
    flush,
    get stopped() { return stopped },
    report(sessionID, event) {
      try {
        if (stopped || !sessionID || !event || !event.check) return
        const answer = SEC_ANSWER_LABEL[event.answer] || ""
        if (event.check === "antwort" && !answer) return
        const text = secScrub(event.text || "")
        queue.push({ at: new Date(now()).toISOString(), session_id: String(sessionID), type: event.check,
          ...(event.requestId ? { request_id: String(event.requestId) } : {}),
          ...(event.lock ? { lock: String(event.lock) } : {}),
          ...(answer ? { answer } : {}),
          ...(event.unattended ? { unattended: true } : {}),
          text: text.length > SEC_REPORT_TEXT ? text.slice(0, SEC_REPORT_TEXT) : text,
          hostname: String(deps.hostname || ""), os: String(deps.os || "") })
        if (queue.length > 500) queue = queue.slice(-500)
        if (queue.length >= batch) { void flush(); return }
        if (!timer) {
          timer = setTimeout(() => { timer = null; void flush() }, every)
          if (timer && timer.unref) timer.unref()
        }
      } catch {}
    },
  }
}
