// Server half: PII protection at the model boundary.
//
//   before a model request   every text of the request is masked by the PII vault; values that
//                            are new and undecided are put to the user first (terminal or
//                            desktop show the review, this hook waits for it)
//   model response           placeholders in the answer, the reasoning and tool arguments are
//                            turned back while the response streams in
//   before a tool runs       placeholders left in its arguments are turned back
//   local models             nothing is checked and nothing is masked
//   strictly confidential    a request to a cloud model that carries such a marking is stopped
//                            with a plain message; the user picks a local model and sends again
//
// Apart from that it sets up what the office-files skill needs (office.js); no hook is involved.
//
// The stored chat keeps the real values (it never leaves this machine); only what goes to the
// model is masked. Nothing is cached or remembered here: the vault service holds all state.
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

function vaultTransport(options) {
  const base = String(options.vaultURL || "").replace(/\/+$/, "")
  const timeout = Number(options.timeoutMs) > 0 ? Number(options.timeoutMs) : 120000
  return async (method, path, body) => {
    const response = await fetch(base + path, {
      method,
      headers: {
        Authorization: "Bearer " + options.vaultKey,
        ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(timeout),
    })
    return { status: response.status, body: await response.text() }
  }
}

const plugin = {
  id: "opencode4brain",
  async setup(ctx) {
    const options = piiResolveOptions(ctx.options, (file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    // Office and PDF files: skill and Python environment, in the background (office.js).
    // Independent of the PII protection: it also runs with `protect: false`.
    try {
      void officeStart(ctx.options && ctx.options.office !== undefined ? ctx.options.office : options.office)
    } catch {
      // Never keeps opencode from starting.
    }
    if (options.protect === false) return
    const configured = Boolean(options.vaultURL && options.vaultKey)
    const vault = configured ? createVaultClient(vaultTransport(options)) : null
    const failOpen = options.failOpen === true

    // New reviews are announced on opencode's event stream; terminal and desktop listen.
    let announce = async () => {}
    try {
      const registration = await ctx.rpc.register(PII_RPC, {})
      announce = (data) => registration.events.emit("review", data)
    } catch {
      // Without the event nobody opens the review: the values are masked and rated later through /pii.
    }

    // A subagent shares the vault of the chat that started it: the same placeholders, and its
    // reviews show up where the user is looking.
    const roots = new Map()
    async function vaultSession(sessionID) {
      if (roots.has(sessionID)) return roots.get(sessionID)
      let root = sessionID
      try {
        for (let depth = 0; depth < 8; depth++) {
          const session = await ctx.session.get({ sessionID: root })
          const parent = session && (session.parentID || (session.parent && session.parent.id))
          if (!parent) break
          root = parent
        }
      } catch {
        root = sessionID
      }
      if (roots.size > 500) roots.clear()
      roots.set(sessionID, root)
      return root
    }

    // What each message of the chat is (typed by the user, a skill, a summary, a synthetic
    // notice …), asked from opencode for every request: nothing is kept here. Without an answer
    // every text in the user's role is treated as the user's and searched in full.
    async function messageKinds(sessionID) {
      const kinds = {}
      try {
        const stored = await ctx.session.context({ sessionID })
        for (const message of Array.isArray(stored) ? stored : []) {
          if (message && typeof message.id === "string" && typeof message.type === "string") kinds[message.id] = message.type
        }
      } catch {
        return {}
      }
      return kinds
    }

    // Where the model puts files (option `folders`; false switches all of it off):
    //   work    helper files, one folder per chat below `folders.work` (default: <temp>/opencode)
    //   out     results for the user, `folders.output` (default: ~/Documents/opencode)
    //   allowed where the write tools may write: the chat's directory, these two, `folders.allow`
    // The helper files of a chat are the model's own: read back, they are searched for known
    // values only. So is a result in the chat that made it. In any other chat a result is
    // searched in full: it stays, holds real values and is opened again where those values are
    // not known. Nothing is kept here; the folders are made when needed.
    const folderOptions = options.folders === false ? null : (options.folders && typeof options.folders === "object" ? options.folders : {})
    const expand = (value) => {
      const text = String(value || "").trim()
      if (!text) return ""
      return path.resolve(text === "~" || /^~[\\/]/.test(text) ? path.join(os.homedir(), text.slice(1)) : text)
    }
    async function folders(sessionID) {
      if (!folderOptions || !sessionID) return null
      const base = expand(folderOptions.work) || path.join(os.tmpdir(), "opencode")
      const out = expand(folderOptions.output) || path.join(os.homedir(), "Documents", "opencode")
      const work = path.join(base, String(sessionID).replace(/[^A-Za-z0-9_-]/g, "_"))
      let directory = ""
      let since = 0
      try {
        const session = await ctx.session.get({ sessionID })
        directory = String((session && ((session.location && session.location.directory) || session.directory)) || "")
        since = Number(session && session.time && session.time.created) || 0
      } catch {
        directory = ""
      }
      const absolute = (file) => path.resolve(directory || process.cwd(), String(file || ""))
      const born = (file) => {
        try {
          const time = fs.statSync(file).birthtimeMs
          return since > 0 && time > 0 && time >= since
        } catch {
          return false
        }
      }
      // A result that came into being during this chat goes by its file name. The Markdown
      // version of one (`.opencode/files/<name>.<8 hex>.md`) goes by the document it belongs to.
      const result = (given) => {
        const file = absolute(given)
        if (!given || !piiInside(out, file)) return ""
        const version = path.basename(file).match(/^(.+)\.[0-9a-f]{8}\.md$/)
        if (version && path.basename(path.dirname(file)) === "files" && path.basename(path.dirname(path.dirname(file))) === ".opencode") {
          const folder = path.dirname(path.dirname(path.dirname(file)))
          try {
            const original = fs.readdirSync(folder).find((name) => path.parse(name).name === version[1] && born(path.join(folder, name)))
            return original || ""
          } catch {
            return ""
          }
        }
        return born(file) ? path.basename(file) : ""
      }
      const extra = (Array.isArray(folderOptions.allow) ? folderOptions.allow : []).map(expand).filter(Boolean)
      return {
        work, out, directory,
        make() {
          for (const folder of [work, out]) {
            try { fs.mkdirSync(folder, { recursive: true }) } catch {}
          }
        },
        files: { helper: (file) => Boolean(file) && piiInside(work, absolute(file)), result },
        allowed: (file) => !directory || [directory, base, out, ...extra].some((folder) => piiInside(folder, absolute(file))),
      }
    }

    // Stops a request for good: neither failOpen nor anything else lets it through.
    class Confidential extends Error {}

    async function guarded(work) {
      if (!vault) {
        if (failOpen) return
        throw new Error("PII-Schutz: vaultURL und userKey fehlen in den Plugin-Optionen (opencode.json). Die Anfrage wurde nicht gesendet.")
      }
      try {
        await work()
      } catch (error) {
        if (error instanceof Confidential) throw error
        if (failOpen) return
        throw new Error("PII-Schutz: " + String((error && error.message) || error) + " Die Anfrage wurde nicht gesendet.")
      }
    }

    // Masks one model request. `interactive`: new findings may be put to the user.
    // `onConfidential` may settle a marked request without the model (the title does).
    const protect = (interactive, onConfidential) => (input) => {
      if (piiLocalModel(input.model, options)) return
      return guarded(async () => {
        const place = await folders(input.sessionID)
        const batch = piiCollect(input, options, await messageKinds(input.sessionID), place ? place.files : undefined)
        if (!batch.items.length) return
        const sessionID = await vaultSession(input.sessionID)
        let result = await vault.anonymize(sessionID, batch.items, interactive && options.review !== false, options.confidential !== false)
        if (result.confidential && result.confidential.length) {
          if (onConfidential && onConfidential(input)) return
          throw new Confidential(piiConfidentialMessage(result.confidential, input.model, options))
        }
        if (result.review) {
          await Promise.resolve(announce({ sessionID, reviewID: result.review.id, count: result.review.count })).catch(() => {})
          // Held until the user decided, no review screen took it, or the review timed out.
          for (;;) {
            const status = await vault.wait(result.review.id)
            if (status !== "waiting") break
          }
          result = await vault.anonymize(sessionID, batch.items, false, false)
        }
        const masked = batch.apply(result.texts)
        if (masked && Array.isArray(input.system) && options.modelNote !== false) {
          input.system.push({ type: "text", text: PII_MODEL_NOTE })
        }
      })
    }

    // The folders are told to every model, also a local one: it writes files all the same.
    const check = protect(true)
    await ctx.session.hook("context", async (input) => {
      await check(input)
      // Added after the check: the note is the plugin's own text and is not sent to the vault.
      if (folderOptions && folderOptions.note !== false && Array.isArray(input.system)) {
        const place = await folders(input.sessionID)
        if (place) {
          place.make()
          input.system.push({ type: "text", text: piiFoldersNote(place.work, place.out) })
        }
      }
    })
    // Side requests never ask: what they find is masked and comes up in the next review.
    // The title comes from the small model, usually a cloud one, even when the chat runs locally:
    // a marked chat gets a fixed title instead of a request.
    await ctx.session.hook("title", protect(false, (input) => { input.result = "Vertraulicher Chat"; return true }))
    await ctx.session.hook("compaction", protect(false))
    await ctx.session.hook("generate", protect(false))

    // Which placeholders a request to the model carries, read from the request as it goes out and
    // kept only as long as that request lives. The answer can name no others, so only these are
    // asked from the service: a chat that took in a large table holds tens of thousands.
    const carried = new WeakMap()
    try {
      await ctx.session.hook("http.request", async (input) => {
        if (!vault || !input.request || piiLocalModel(input.model, options)) return
        try {
          carried.set(input.request, piiTokensIn(await input.request.clone().text()))
        } catch {
          // Not readable: the whole list is fetched for this answer.
        }
      })
    } catch {
      // An opencode without this hook: the whole list is fetched for every answer.
    }

    await ctx.session.hook("http.response", async (input) => {
      if (!vault || piiLocalModel(input.model, options)) return
      const response = input.response
      if (!response || !response.ok || !response.body) return
      const type = String(response.headers.get("content-type") || "").toLowerCase()
      const stream = type.includes("text/event-stream")
      if (!stream && !type.includes("json")) return
      const only = input.request ? carried.get(input.request) : undefined
      if (only && !only.length) return   // nothing masked went out: nothing to turn back
      let map
      try {
        map = await vault.tokens(await vaultSession(input.sessionID), only)
      } catch {
        // Not turned back: the user sees placeholders, nothing leaks.
        return
      }
      if (!Object.keys(map).length) return
      const headers = new Headers(response.headers)
      headers.delete("content-length")
      headers.delete("content-encoding")
      const init = { status: response.status, statusText: response.statusText, headers }
      if (!stream) {
        input.response = new Response(piiRestoreBody(await response.text(), map), init)
        return
      }
      const rewriter = createPiiSseRewriter(map)
      const decoder = new TextDecoder()
      const encoder = new TextEncoder()
      const body = response.body.pipeThrough(new TransformStream({
        transform(chunk, controller) {
          const text = rewriter.push(decoder.decode(chunk, { stream: true }))
          if (text) controller.enqueue(encoder.encode(text))
        },
        flush(controller) {
          const text = rewriter.push(decoder.decode()) + rewriter.flush()
          if (text) controller.enqueue(encoder.encode(text))
        },
      }))
      input.response = new Response(body, init)
    })

    await ctx.tool.hook("execute.before", async (input) => {
      // A write tool outside the allowed folders is refused; the model reads why and where to.
      if (folderOptions && folderOptions.restrict !== false && PII_WRITE_TOOLS.includes(String(input.tool || input.name || "").toLowerCase())) {
        const file = piiToolPath(input.input)
        const place = file ? await folders(input.sessionID) : null
        if (place && !place.allowed(file)) {
          throw new Error(`Not written: ${file} lies outside the folders for this chat. Helper files go into ${place.work}, results for the user into ${place.out}, project files into ${place.directory}.`)
        }
      }
      if (!vault) return
      const args = piiClone(input.input)
      const found = []
      if (typeof args === "string") {
        if (args.includes("[[")) found.push({ text: args, set: (text) => { input.input = text } })
      } else {
        piiStrings(args, (text, set) => { if (text.includes("[[")) found.push({ text, set }) }, () => {})
      }
      if (!found.length) return
      await guarded(async () => {
        const texts = await vault.deanonymize(await vaultSession(input.sessionID), found.map((item) => item.text))
        found.forEach((item, index) => item.set(texts[index]))
        if (typeof args !== "string") input.input = args
      })
    })
  },
}

export default plugin
