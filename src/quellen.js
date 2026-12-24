// Documents a connector hands over (operator 2026-12-24: the connector only fetches a file; it is read
// in Brain Agent like any other document – text version, check for personal data, preview, Belege).
// The connector's tool answers with a line »BRAIN-DATEI {json}«: one-time tokens for the files. They
// are fetched here, past the model, from the address of that connector in opencode.json, and put into
// <chat's folder>/.opencode/quellen/<chat>/ – not the helper folder, whose files nobody checks: these
// are outside data. The line becomes the paths. The folder goes with the chat (setup/chat_loeschen.go).
// Plain script without imports or exports, like zugang.js: build.mjs inlines it into the server half.

const QUE_MARK = "BRAIN-DATEI "
const QUE_TOOLS = /^([a-z0-9-]+)_[a-z0-9_]*document_file$/i
const QUE_MAX_FILES = 100
const QUE_MAX_BYTES = 60 * 1024 * 1024
const QUE_TIMEOUT = 90000
const QUE_PICTURES = /\.(tiff?|jpe?g|png)$/i
const QUE_ENDINGS = /\.(pdf|docx?|xlsx?|pptx?|tiff?|jpe?g|png|txt|xml|html?|msg|rtf|csv|gif|ppt|json|eml)$/i

/** A file name of the connector as one of this device: no folders, no signs Windows refuses. */
function queName(name, fallback) {
  const clean = String(name || "").replace(/[\u0000-\u001f<>:"/\\|?*]+/g, " ").replace(/\s+/g, " ").replace(/^[. ]+|[. ]+$/g, "").trim()
  const ending = (/\.[A-Za-z0-9]{2,5}$/.exec(clean) || [""])[0]
  const stem = clean.slice(0, clean.length - ending.length).slice(0, 48).trim()
  return stem ? stem + ending.toLowerCase() : fallback + ending.toLowerCase()
}

/** The strings of a tool's result, each passed through `change`. */
function queMap(value, change, depth) {
  const level = depth || 0
  if (typeof value === "string") return change(value)
  if (level > 8 || !value || typeof value !== "object") return value
  if (Array.isArray(value)) return value.map((item) => queMap(item, change, level + 1))
  if (Object.prototype.toString.call(value) !== "[object Object]") return value
  return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, queMap(item, change, level + 1)]))
}

function queLines(value) {
  const found = []
  queMap(value, (text) => { for (const line of text.split("\n")) if (line.startsWith(QUE_MARK)) found.push(line); return text })
  return [...new Set(found)]
}

/**
 * deps: fs, path, fetch, address(server) → the connector's address in opencode.json, folder(sessionID)
 * → the chat's folder, join(files, target) → one PDF of the pages of a scan (optional), shown(path).
 */
function createQuellen(deps) {
  const { fs, path } = deps
  const shown = deps.shown || String
  async function fetchOne(origin, file) {
    if (!/^[0-9a-f]{32,128}$/i.test(String(file && file.token))) throw new Error("ungültig")
    const answer = await deps.fetch(origin + "/brain/datei", { headers: { "X-Brain-Datei": file.token }, redirect: "error", signal: AbortSignal.timeout(QUE_TIMEOUT) })
    if (!answer.ok) throw new Error("HTTP " + answer.status)
    if (Number(answer.headers.get("content-length")) > QUE_MAX_BYTES) throw new Error("zu groß")
    const data = Buffer.from(await answer.arrayBuffer())
    if (!data.length || data.length > QUE_MAX_BYTES) throw new Error("leer oder zu groß")
    return data
  }
  async function take(server, sessionID, line) {
    let order
    try { order = JSON.parse(line.slice(QUE_MARK.length)) } catch { return "The file could not be fetched (unreadable answer of the connector). Tell the user." }
    const list = Array.isArray(order && order.dateien) ? order.dateien.slice(0, QUE_MAX_FILES) : []
    let origin = ""
    try { const url = new URL(await deps.address(server)); if (/^https?:$/.test(url.protocol)) origin = url.origin } catch {}
    const chat = await deps.folder(sessionID)
    if (!list.length || !origin || !chat) return "The file could not be fetched. Tell the user to open the document in OnBase."
    const id = String(sessionID).replace(/[^A-Za-z0-9_-]/g, "_")
    const folder = path.join(chat, ".opencode", "quellen", id)
    fs.mkdirSync(folder, { recursive: true })
    const number = String(order.dokument || "").replace(/\D/g, "").slice(0, 20)
    const saved = []
    try {
      for (const [n, file] of list.entries()) {
        // the connector numbers the pages itself (»… - Seite 001.tif«): the number comes once, and not into the joined PDF's name
        const name = queName(list.length > 1 ? String(file.name || "").replace(/ - Seite \d+(?=\.[A-Za-z0-9]{2,5}$)/, "") : file.name, "Dokument")
        if (!QUE_ENDINGS.test(name)) throw new Error("Dateiart")
        const data = await fetchOne(origin, file)
        const page = list.length > 1 ? " " + String(n + 1).padStart(3, "0") : ""
        const target = path.join(folder, `${number ? number + " " : ""}${name.replace(/\.[^.]+$/, "")}${page}${path.extname(name)}`)
        fs.writeFileSync(target, data, { mode: 0o600 })
        saved.push(target)
      }
    } catch (error) {
      for (const one of saved) { try { fs.unlinkSync(one) } catch {} }
      return "The file could not be fetched from the connector. Try the tool once more; if it fails again, tell the user to open the document in OnBase."
    }
    // the pages of a scan lie in OnBase as one picture each: one document here
    let files = saved
    if (saved.length > 1 && saved.every((one) => QUE_PICTURES.test(one)) && deps.join) {
      const whole = saved[0].replace(/ 001\.[^.]+$/, ".pdf")
      try {
        await deps.join(saved, whole)
        for (const one of saved) { try { fs.unlinkSync(one) } catch {} }
        files = [whole]
      } catch {}
    }
    // short, from the chat's folder: a small model copied the long path wrong in 3 of 3 runs (canto, 24.12.2026)
    return "Saved in this chat's folder (use the path exactly like this, nothing in front of it):\n" + files.map((one) => shown(path.relative(chat, one))).join("\n") + "\nRead it now like any other document (skill office-files; txt, xml and csv with `read`). Do not call this tool again for the same document."
  }
  return {
    async after(input) {
      const tool = QUE_TOOLS.exec(String((input && (input.tool || input.name)) || ""))
      if (!tool || input.status !== "completed" || !input.sessionID) return
      const lines = queLines(input.result)
      if (!lines.length) return
      const done = new Map()
      for (const line of lines) {
        let text = "The file could not be fetched. Tell the user to open the document in OnBase."
        try { text = await take(tool[1].toLowerCase(), String(input.sessionID), line) } catch {}
        done.set(line, text)
      }
      // whatever happened: no token stays in what the model reads
      input.result = queMap(input.result, (text) => text.split("\n").map((line) => (line.startsWith(QUE_MARK) ? done.get(line) || "" : line)).filter((line) => line !== "Only Brain Agent can fetch the file.").join("\n"))
    },
  }
}
