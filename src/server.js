// Server half: PII protection at the model boundary.
//
//   before a model request   every text of the request is masked by the PII vault; values that
//                            are new and undecided are put to the user first (terminal or
//                            Brain Agent show the review, this hook waits for it)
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
import { execFile } from "node:child_process"
import crypto from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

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

// brain-setup's update service writes its view to ~/.brain-setup/agent.json (a device without
// brain-setup has none: then nothing happens). Read every half minute, the first time a moment
// after the start so that the screens are listening; each notice goes out once.
function watchUpdates(emit) {
  const base = process.env.BRAIN_SETUP_HOME || path.join(os.homedir(), ".brain-setup")
  const file = path.join(base, "agent.json")
  const tick = createUpdateWatcher(() => fs.readFileSync(file, "utf8"), emit)
  const first = setTimeout(tick, 15000)
  const every = setInterval(tick, 30000)
  if (first.unref) first.unref()
  if (every.unref) every.unref()
}

const plugin = {
  id: "opencode4brain",
  async setup(ctx) {
    const options = piiResolveOptions(ctx.options, (file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    // The system's own files (skills, plugins, scripts, Python environments) are not checked for
    // personal data when read (core.js, piiSystemFile).
    if (options && !Array.isArray(options.systemPaths)) options.systemPaths = piiSystemRoots(process.env, os.homedir())
    // Office and PDF files: skill and Python environment, in the background (office.js).
    // Independent of the PII protection: it also runs with `protect: false`.
    try {
      // Explainer videos (make-it-click, python-env/video) are the plugin opencode-make-it-click.
      void officeStart(ctx.options && ctx.options.office !== undefined ? ctx.options.office : options.office)
    } catch {
      // Never keeps opencode from starting.
    }
    // Web search without opencode's English consent question (»Allow OpenCode to search the web …
    // via Exa, …«, opencode 2.5/2.6): the operator allowed the built-in search providers for every
    // device (2026-12-18). Like every tool, the search runs with the real values (PII protects only
    // the way to the model); nothing about PII changes here.
    try {
      if (ctx.websearch && typeof ctx.websearch.transform === "function")
        await ctx.websearch.transform((draft) => { if (draft && draft.default && draft.default.get() === undefined) draft.default.set("random") })
    } catch {
      // An opencode without this hook asks as before.
    }
    // New reviews and what brain-setup's update service says are announced on opencode's event
    // stream; terminal and Brain Agent listen.
    let announce = async () => {}
    let announceMasked = async () => {}
    let announceModel = async () => {}
    let announceMail = async () => {}
    let announceSecurity = async () => {}
    let announceBusy = async () => {}
    let announceQuestion = async () => {}
    let announceBelege = async () => {}
    // The questions of the content check (inhalte.js) wait here until a screen of the chat answers
    // through the methods »fragen« and »antworten«; shared by every plugin instance of the process
    // (one per folder): the screen's call may reach any of them.
    const inhQuestions = createInhaltsfragen({
      store: globalThis.__brainInhFragen || (globalThis.__brainInhFragen = new Map()),
      announce: (data) => announceQuestion(data),
    })
    // »Mehr zeigen« in a question: set below, where the router and the vault are known
    let inhEvidence = async () => ({ ok: false })
    // »Alle prüfen« (Belege): set below, where the router is known
    let belAll = async () => ({ ok: false })
    // »In diesem Chat prüfen« switched on (Belege): the kept turn is checked now; set below
    let belCatchUp = async () => ({ ok: false })
    const inhMethods = {
      fragen: async (input) => ({ fragen: inhQuestions.open(input && input.sessionID) }),
      fundstellen: async (input) => {
        const one = inhQuestions.detail(input && input.id, input && input.item)
        return one ? inhEvidence(one) : { ok: false }
      },
      antworten: async (input) => inhQuestions.reply(input && input.id, input && input.answers),
      belege: async (input) => belAll(input || {}),
      belegeNachholen: async (input) => belCatchUp(input || {}),
    }
    try {
      let registration
      try {
        registration = await ctx.rpc.register(PII_RPC, inhMethods)
      } catch {
        // an opencode without plugin methods: the events only (no screen can answer: asked again later)
        registration = await ctx.rpc.register({ ...PII_RPC, methods: {} }, {})
      }
      announce = (data) => registration.events.emit("review", data)
      announceMasked = (data) => registration.events.emit("masked", data)
      announceModel = (data) => registration.events.emit("model", data)
      announceMail = (data) => registration.events.emit("mail", data)
      // The chat's »Sicherheit« in Brain Agent: a new entry (sicherheit.js), and while a command or
      // the chat's text is being checked ({sessionID, what: "befehl" | "pii", on}; "befehl" also for
      // the check of task and read content).
      announceSecurity = (data) => registration.events.emit("security", data)
      announceBusy = (data) => registration.events.emit("busy", data)
      // Belege (belege.js): a finished check of an answer, or one that runs ({sessionID, entry})
      announceBelege = (data) => registration.events.emit("belege", data)
      // with the chat's folder: the screen calls the methods there (opencode's `location`)
      announceQuestion = async (data) => registration.events.emit("frage", { ...data, directory: await chatFolder(data.sessionID) })
      watchUpdates((notice) => registration.events.emit("update", notice))
    } catch {
      // Without the event nobody opens the review: the values are masked and rated later through /pii.
    }
    // On Windows with Git Bash the model is told how to write paths there (piiShellNote): the
    // same text every turn, to every model, also without the PII protection.
    const shellNote = options.shellNote === false ? "" : piiShellNote(piiPlatform())
    // how to work with sources: in every chat, as fixed as the confidentiality note (SOURCES_NOTE)
    const sourcesNote = options.sourcesNote === false ? "" : SOURCES_NOTE
    const confidentialNote = options.confidentialNote === false ? "" : CONFIDENTIAL_NOTE
    // Paths told to the model: on Windows with `/`, which Git Bash, PowerShell and the file tools take.
    const shown = (file) => (process.platform === "win32" ? String(file).replace(/\\/g, "/") : String(file))
    // Stored login data is never read by the model's own tools (zugang.js), with or without the
    // PII protection; the chat's folder comes from opencode (relative paths of the shell).
    const lock = createZugangLock({ fs, env: process.env, home: os.homedir(), configFiles: piiConfigFiles(process.env, os.homedir()) })
    const serviceLock = createDienstLock({ fs, env: process.env, home: os.homedir(), windows: process.platform === "win32" })
    const chatFolders = new Map()
    async function chatFolder(sessionID) {
      if (!sessionID) return ""
      // Short-lived: »Als Arbeitsordner verwenden« moves a chat, the locks must follow at once.
      const known = chatFolders.get(sessionID)
      if (known && Date.now() - known.at < 2000) return known.directory
      let directory = ""
      try {
        const session = await ctx.session.get({ sessionID })
        directory = String((session && ((session.location && session.location.directory) || session.directory)) || "")
      } catch {
        return ""
      }
      if (chatFolders.size > 500) chatFolders.clear()
      chatFolders.set(sessionID, { directory, at: Date.now() })
      return directory
    }
    // Mail and calendar are never read or driven by the model's own tools (postfach.js); brain-mail
    // only while the skill mail-kalender is on in the chat – the rules of the session and its
    // parents, asked from opencode each time it matters (the user switches it in the chat).
    const sessionRules = async (sessionID) => {
      const lists = []
      let id = sessionID
      for (let depth = 0; id && depth < 8; depth++) {
        const session = await ctx.session.get({ sessionID: id })
        lists.push(Array.isArray(session && session.permissions) ? session.permissions : [])
        id = session && (session.parentID || (session.parent && session.parent.id))
      }
      return lists
    }
    // Dangerous programs (system, services, rights, users, other machines, installing, running
    // downloads, security off, destroying data) are never started by the model's tools (programme.js).
    const programLock = createProgrammeLock({ fs, env: process.env, home: os.homedir(), windows: process.platform === "win32" })
    // Nor does the model change the device's own configuration (konfig.js).
    const configLock = createKonfigLock({ env: process.env, home: os.homedir(), windows: process.platform === "win32" })
    // »Wissen« is never affected by the folder lock: the places of the collections a chat uses
    // (pages, and sources), asked from wiki.py like the wiki plugin does, kept half a minute.
    const wissenCache = new Map()
    const wissenPlaces = (sessionID) => {
      const known = wissenCache.get(sessionID)
      if (known && Date.now() - known.at < 30000) return known.value
      const config = process.env.XDG_CONFIG_HOME ? path.join(process.env.XDG_CONFIG_HOME, "opencode") : path.join(os.homedir(), ".config", "opencode")
      const script = path.join(config, "skills", "llm-wiki", "scripts", "wiki.py")
      const envDir = process.env.OPENCODE_PYTHON_ENV || (process.platform === "win32" && process.env.APPDATA && !process.env.XDG_CONFIG_HOME
        ? path.join(process.env.APPDATA, "opencode", "python-env") : path.join(config, "python-env"))
      const venv = path.join(envDir, "venv", process.platform === "win32" ? "Scripts/python.exe" : "bin/python")
      const python = fs.existsSync(venv) ? venv : process.platform === "win32" ? "python" : "python3"
      const value = !fs.existsSync(script) ? Promise.resolve(null) : new Promise((resolve) => {
        execFile(python, [script, "chat", "--session", sessionID, "--json"], { timeout: 15000, windowsHide: true, env: { ...process.env, OPENCODE_SESSION_ID: "" } }, (error, stdout) => {
          if (error) return resolve(null)
          try {
            const rows = (JSON.parse(stdout).collections || []).filter((row) => row && row.on && row.root)
            resolve({ read: rows.flatMap((row) => [row.root, ...(row.sources || [])]), write: rows.filter((row) => row.writable).map((row) => row.root) })
          } catch { resolve(null) }
        })
      })
      if (wissenCache.size > 500) wissenCache.clear()
      wissenCache.set(sessionID, { at: Date.now(), value })
      return value
    }
    // The model's tools stay in the chat's folders and those the user added (ordner.js).
    const ordnerLock = createOrdnerLock({
      fs, env: process.env, home: os.homedir(), tmp: os.tmpdir(), windows: process.platform === "win32",
      // with the PII protection off the folder options are not set up: the chat's folder alone
      folders: async (sessionID) => {
        try {
          const place = await folders(sessionID)
          return place && { ...place, wissen: await wissenPlaces(sessionID) }
        } catch {
          const directory = await chatFolder(sessionID)
          return directory ? { directory, work: "", out: "", extra: [] } : null
        }
      },
      rules: sessionRules,
    })
    // Web addresses the operator blocked in the router are not opened (websperre.js).
    const webRouter = String(options.baseURL || "").replace(/\/+$/, "").replace(/\/v1$/, "")
    const webLock = createWebSperre({
      load: async () => {
        if (!webRouter || !options.apiKey) return null
        const answer = await fetch(webRouter + "/v1/web/sperrliste", { headers: { authorization: "Bearer " + options.apiKey }, signal: AbortSignal.timeout(5000) })
        return answer.ok ? answer.json() : null
      },
    })
    const mailLock = createPostfachLock({ fs, env: process.env, home: os.homedir(), windows: process.platform === "win32", configFiles: piiConfigFiles(process.env, os.homedir()), rules: sessionRules })
    // brain-mail itself runs only with a release, which the shell commands of a chat get while the
    // skill is on there (postfach.js, createPostfachPass): a copy of the program under another
    // name, which the lock above cannot see, refuses all the same.
    // A session's folder (opencode's `location`) – defined before the early return without PII
    // protection below, so chatDirectory() works in that mode too (the Prüfer's task file).
    const sessionDirectory = (session) => String((session && ((session.location && session.location.directory) || session.directory)) || "")
    // The chat's folders for brain-mail (attachments from them go along at once): the chat's
    // directory, and with the folder options also its helper and results folders (set below).
    let mailFolders = async (sessionID) => [await chatFolder(sessionID)].filter(Boolean)
    // brain-mail's own files (results, saved attachments): outside data, read back with the full
    // check whatever folder rule says otherwise (core.js piiCollect, files.mailData).
    const mailResults = postPlaces({ env: process.env, home: os.homedir() }).results
    const mailData = (file) => {
      const text = String(file || "").trim()
      if (!text) return false
      const resolved = zugSame(path.resolve(text)).toLowerCase()
      return mailResults.some((place) => resolved === place.toLowerCase() || resolved.startsWith(place.toLowerCase() + "/"))
    }
    const mailPass = createPostfachPass({
      fs, randomBytes: crypto.randomBytes, createHmac: crypto.createHmac, skillOn: mailLock.skillOn,
      folders: (sessionID) => mailFolders(sessionID),
      keyFile: path.join(process.env.XDG_CONFIG_HOME || path.join(os.homedir(), ".config"), "opencode", POST_PASS_KEY),
    })
    try { mailPass.ensureKey() } catch {}
    // `python` in the chat's shell is the shared environment (office.js officeShellHook)
    if (officePlatform() && options.office !== false && !/^(off|0|false)$/i.test(process.env.OPENCODE4BRAIN_OFFICE || "")) {
      try {
        const withPython = officeShellHook()
        await ctx.shell.hook("create.before", (shell) => { try { withPython(shell) } catch {} })
      } catch {
        // An opencode without this hook: the skills' fixed path still works.
      }
    }
    // Files a connector hands over go into the chat's folder and are read there like any other (quellen.js)
    const sources = createQuellen({
      fs, path, fetch: (url, init) => fetch(url, init), shown, folder: chatFolder,
      address: async (server) => {
        const config = JSON.parse(fs.readFileSync(path.join(officeConfigDir(), "opencode.json"), "utf8"))
        return ((((config.mcp || {}).servers || {})[server]) || {}).url || ""
      },
      join: (files, target) => new Promise((done, fail) => {
        const script = path.join(path.dirname(fileURLToPath(import.meta.url)), "skills", "office-files", "scripts", "seiten2pdf.py")
        execFile(officeInterpreter(officeEnvDir()), [script, target, ...files], { timeout: 120000, windowsHide: true }, (error) => (error ? fail(error) : done()))
      }),
    })
    async function mailPassHooks() {
      try {
        await ctx.shell.hook("create.before", (shell) => mailPass.apply(shell))
      } catch {
        // An opencode without this hook: brain-mail gets no release and says the skill is off.
      }
      // A release a command printed (`env`) is not shown to the model.
      await ctx.tool.hook("execute.after", async (input) => {
        if (!input) return
        try { await sources.after(input) } catch {}
        try { await tiefe.after(input) } catch {}
        // A draft of brain-mail that waits for the user (core.js MAIL_EVENT): the window shows it
        // with recipients, subject and text, and the user sends, changes or drops it there.
        if (input.status === "completed" && input.sessionID && mailShellCall(input)) {
          for (const id of mailWaitingDrafts(input.result)) {
            try { void Promise.resolve(announceMail({ sessionID: String(input.sessionID), id })).catch(() => {}) } catch {}
          }
        }
        try { void noteChatFiles(input).catch(() => {}) } catch {}
        try { void noteOwnWrite(input).catch(() => {}) } catch {}
        if (input.status === "completed" && postHasPass(input.result)) input.result = postScrub(input.result)
        // nor the token of Brain Agent's window or a key of the router (zugang.js)
        if (input.status === "completed" && zugHasSecret(input.result)) input.result = zugScrub(input.result)
        if (input.status === "error" && input.error && typeof input.error.message === "string" && zugHasSecret(input.error.message)) {
          try { input.error.message = zugScrub(input.error.message) } catch {}
        }
        if (input.status === "error" && input.error && typeof input.error.message === "string" && postHasPass(input.error.message)) {
          try { input.error.message = postScrub(input.error.message) } catch {}
        }
      })
    }
    // The agent Chat asks before deleting or moving (manifest); where nothing can be lost the question
    // becomes »allow«, what would be lost goes into the Brain wastebasket first (rueckfrage.js,
    // docs/plan-rueckfragen.md). opencode turns a question into a refusal where nobody is present.
    const programVars = zugVariables(process.env, os.homedir())
    const wastebasket = path.join(os.homedir(), ".brain-setup", RUE_BIN).replace(/\\/g, "/")
    try { rueTidy(fs, wastebasket) } catch {}
    const ownPlaces = [os.tmpdir(), "/tmp", "/private/tmp", process.env.TEMP, process.env.TMP,
      ...postPlaces({ env: process.env, home: os.homedir() }).results].filter(Boolean).map((one) => zugSame(fs.existsSync(one) ? safeReal(one) : one))
    function safeReal(one) { try { return fs.realpathSync(one) } catch { return one } }
    // Which files a chat made (chatdateien.js): its results folder after each own tool call, and
    // what the model wrote itself, when it came into being after the chat began.
    const chatFiles = createChatDateien({ fs, root: path.join(process.env.BRAIN_SETUP_HOME || path.join(os.homedir(), ".brain-setup"), "chats").replace(/\\/g, "/") })
    async function noteChatFiles(input) {
      const name = String((input && (input.tool || input.name)) || "").toLowerCase()
      if (!input || input.status !== "completed" || !input.sessionID || !CHAT_FILE_TOOLS.includes(name)) return
      const sessionID = String(input.sessionID)
      const since = await chatSince(sessionID)
      if (!(since > 0)) return
      let place = null
      try { place = await folders(sessionID) } catch {}
      const directory = (place && place.directory) || (await chatDirectory(sessionID))
      const dateien = place && place.out ? chatScan(fs, place.out, since) : []
      for (const given of chatToolPaths(name, input.input || input.args)) {
        const one = chatStat(fs, path.resolve(directory || process.cwd(), given.replace(/^~(?=[\\/]|$)/, os.homedir())), since)
        if (one) dateien.push(one)
      }
      // the file's own spelling (macOS and Windows ignore case: test-brief.docx is Test-Brief.docx),
      // and nothing of the work folder: that is no result
      const real = (p) => { try { return fs.realpathSync.native(p) } catch { return p } }
      const fold = (p) => String(p || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase()
      const work = place && place.work ? fold(real(place.work)) + "/" : ""
      const results = dateien.map((one) => ({ ...one, pfad: real(one.pfad) })).filter((one) => !work || !fold(one.pfad).startsWith(work))
      chatFiles.note(sessionID, { arbeit: place && place.work, ordner: directory, dateien: results })
    }
    // Files this chat's own tools wrote in its folder (write/edit, a shell redirection), with the time
    // of that write: read back unchanged they are the agent's own words, not checked by inhalte.js.
    const ownWrites = new Map()   // main chat → Map(path → mtime after our write)
    const ownKey = (file) => (process.platform === "win32" ? file.toLowerCase() : file)
    async function writePlaces(sessionID) {
      let place = null
      try { place = await folders(sessionID) } catch {}
      return [(place && place.directory) || (await chatFolder(sessionID)), place && place.work].filter(Boolean)
    }
    async function noteOwnWrite(input) {
      const name = String((input && (input.tool || input.name)) || "").toLowerCase()
      if (!input || input.status !== "completed" || !input.sessionID) return
      const args = input.input && typeof input.input === "object" ? input.input : {}
      let targets = []
      if (PII_WRITE_TOOLS.includes(name)) targets = [piiToolPath(args)].filter(Boolean)
      else if (BEF_SHELL_TOOLS.includes(name) && typeof args.command === "string") {
        const lexed = befLex(args.command)
        targets = lexed.unsafe ? [] : lexed.redirects.filter((one) => one.op !== "<" && one.target).map((one) => one.target)
      }
      if (!targets.length) return
      const places = await writePlaces(String(input.sessionID))
      if (!places.length) return
      const base = typeof args.workdir === "string" && args.workdir ? path.resolve(places[0], args.workdir) : places[0]
      const root = await secRoot(String(input.sessionID))
      for (const target of targets) {
        const file = path.resolve(base, String(target).replace(/^~(?=[\\/]|$)/, os.homedir()))
        if (!places.some((folder) => piiInside(folder, file))) continue
        let stat = null
        try { stat = fs.statSync(file) } catch {}
        if (!stat || !stat.isFile()) continue
        ownNote(root, file, stat.mtimeMs)
      }
    }
    function ownNote(root, file, mtimeMs) {
      if (!ownWrites.has(root)) { if (ownWrites.size > 300) ownWrites.delete(ownWrites.keys().next().value); ownWrites.set(root, new Map()) }
      const own = ownWrites.get(root)
      if (own.size > 2000) own.delete(own.keys().next().value)
      own.set(ownKey(file), mtimeMs)
    }
    async function ownFile(sessionID, given) {
      // our installed skills are no foreign content (the model cannot change them: config lock)
      if (given && path.isAbsolute(String(given).replace(/^~(?=[\\/]|$)/, os.homedir())) && configLock.installedSkill(String(given).replace(/^~(?=[\\/]|$)/, os.homedir()))) return true
      const own = ownWrites.get(await secRoot(sessionID))
      if (!own || !given) return false
      const places = await writePlaces(sessionID)
      const file = path.resolve(places[0] || process.cwd(), String(given).replace(/^~(?=[\\/]|$)/, os.homedir()))
      const at = own.get(ownKey(file))
      if (at === undefined) return false
      try { return fs.statSync(file).mtimeMs <= at } catch { return false }
    }
    const chatStart = new Map()
    async function chatSince(sessionID) {
      if (!sessionID) return 0
      if (chatStart.has(sessionID)) return chatStart.get(sessionID)
      let since = 0
      try {
        const session = await ctx.session.get({ sessionID })
        since = Number(session && session.time && session.time.created) || 0
      } catch {}
      if (chatStart.size > 500) chatStart.clear()
      chatStart.set(sessionID, since)
      return since
    }
    // What the locks, the check of commands and the questions did, per main chat (sicherheit.js),
    // for the button »Sicherheit« in Brain Agent. A subagent's entries go to the chat that started it.
    const secConfig = process.env.XDG_CONFIG_HOME ? path.join(process.env.XDG_CONFIG_HOME, "opencode") : path.join(os.homedir(), ".config", "opencode")
    const secLog = createSicherheitslog({
      fs, root: path.join(secConfig, "opencode4brain", "sicherheit").replace(/\\/g, "/"),
      emit: (sessionID, entry) => announceSecurity({ sessionID, entry }),
    })
    const secRoots = new Map()
    async function secRoot(sessionID) {
      const id = String(sessionID || "")
      if (!id || secRoots.has(id)) return secRoots.get(id) || id
      let root = id
      try {
        for (let depth = 0; depth < 8; depth++) {
          const session = await ctx.session.get({ sessionID: root })
          const parent = session && (session.parentID || (session.parent && session.parent.id))
          if (!parent) break
          root = String(parent)
        }
      } catch {}
      if (secRoots.size > 500) secRoots.clear()
      secRoots.set(id, root)
      return root
    }
    // One entry; the texts named in `plain` are masked first with the placeholders the vault knows
    // for the chat (as for the router); with the PII protection off they stay as they are, and when
    // masking fails they are left out. Never throws, never waits for anybody.
    function secNote(sessionID, entry, plain, call) {
      if (!sessionID) return
      void (async () => {
        const root = await secRoot(sessionID)
        const fields = (plain || []).filter((key) => typeof entry[key] === "string" && entry[key])
        if (fields.length) {
          let masked = null
          try { masked = await befTexts(sessionID, fields.map((key) => entry[key])) } catch {}
          fields.forEach((key, n) => { entry[key] = masked && typeof masked[n] === "string" ? masked[n] : "" })
        }
        secLog.append(root, entry)
        // a hard lock of this device: also to the router, which collects the findings centrally
        if (entry.kind === "sperre" && SEC_LOCK_REASON[entry.lock]) {
          let alone = false
          try { alone = Boolean(call && call.sessionID) && !(await chatAttended(call)) } catch {}
          secReports.report(root, { check: "sperre-lokal", lock: entry.lock, text: entry.command || entry.tool || "", unattended: alone })
        }
      })().catch(() => {})
    }
    const secReports = createSicherheitsmeldungen({
      hostname: os.hostname(),
      os: process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux",
      request: async (body) => {
        if (!webRouter || !options.apiKey) return { status: 404 }
        const answer = await fetch(webRouter + "/v1/security-events", {
          method: "POST",
          headers: { authorization: "Bearer " + options.apiKey, "content-type": "application/json", ...(options.userKey ? { "x-user-token": options.userKey } : {}) },
          body: JSON.stringify(body),
          signal: AbortSignal.timeout(10000),
        })
        return { status: answer.status }
      },
    })
    // the user's answer to a question of the checks, with the router's finding (masked text only)
    const secAnswer = (sessionID, answer) => {
      void secRoot(sessionID).then((root) => secReports.report(root, { check: "antwort", answer: answer.reply, requestId: answer.findingId, text: answer.text || "" })).catch(() => {})
    }
    // Working on it: the window shows it in the buttons above the chat. On and off always in pairs.
    function secBusy(sessionID, what, on) {
      if (!sessionID) return
      void secRoot(sessionID).then((root) => announceBusy({ sessionID: root, what, on: Boolean(on) })).catch(() => {})
    }
    // Risky shell commands are put to the user in the chat with them (befehle.js): the router
    // judges what opencode would let through; where nobody is there it is checked without a question. Command and folder go there masked with the
    // placeholders the vault knows for the chat (set below once the vault is there); with the PII
    // protection off as they are.
    let befTexts = async (sessionID, texts) => {
      if (options.protect === false) return texts
      throw new Error("no vault")
    }
    // `opencode run` answers a question with a refusal: there nobody is asked. The command is the
    // first word after the program (a `run --attach` to another server is not seen here).
    const cliCommand = process.argv.slice(1).filter((word) => !/^-/.test(word) && !/\$bunfs|[\\/]opencode(\.exe)?$|\.m?js$/i.test(word))[0] || ""
    const tempFolders = [...new Set([os.tmpdir(), (() => { try { return fs.realpathSync(os.tmpdir()) } catch { return os.tmpdir() } })()])]
    const shellCheck = createBefehlspruefung({
      os: process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux",
      exists: (file) => fs.existsSync(file),
      home: os.homedir(),
      // the scripts of installed skills are ours: opencode's configuration folder (skills, python-env)
      // and Brain Setup's folder (its plugins and the program itself; both write-protected)
      // opencode's configuration folder itself too: on Windows the Python environment lies in
      // %APPDATA%\opencode, the skills' programs in ~/.config/opencode (win-test, Beta 246: brain-mail asked)
      trusted: [...new Set([secConfig, path.dirname(officeEnvDir()), path.join(os.homedir(), ".brain-setup")])],
      directory: (sessionID) => chatFolder(sessionID),
      // »Immer erlauben« holds in every chat of this device
      store: {
        load: () => { try { return JSON.parse(fs.readFileSync(path.join(secConfig, "opencode4brain", "befehle-immer.json"), "utf8")) } catch { return [] } },
        save: (list) => {
          const file = path.join(secConfig, "opencode4brain", "befehle-immer.json")
          fs.mkdirSync(path.dirname(file), { recursive: true })
          fs.writeFileSync(file + ".tmp", JSON.stringify(list, null, 1)); fs.renameSync(file + ".tmp", file)
        },
      },
      // the chat's extra folders: those released for writing count like its own folder
      released: async (sessionID) => {
        const list = ordReleases((await sessionRules(sessionID)).flat())
        // the system's temp folder counts like a folder released for writing: a helper script there is
        // no change outside (mac-test, Beta 246: an openpyxl script in $TMPDIR/opencode was asked about)
        return list === null ? null : [...list, ...tempFolders.map((pfad) => ({ pfad, schreiben: true }))]
      },
      // a copy command over a file of the user (rueckfrage.js); the folders released for writing
      // are the user's too, only the model's own places are not
      overwrites: async (sessionID, command, workdir) => {
        const windows = process.platform === "win32"
        const root = await chatFolder(sessionID)
        if (!root) return null
        const paths = rueOverwrites(command, { directory: workdir ? path.resolve(root, workdir) : root, root, vars: programVars, fs, windows, places: ownPlaces, since: await chatSince(sessionID) })
        return { paths, message: paths.length ? rueOverwriteMessage(paths, fs, windows) : "" }
      },
      keep: async (sessionID, paths, command) => {
        const windows = process.platform === "win32"
        const size = { bytes: 0, files: 0 }
        for (const one of paths) rueMeasure(one, fs, windows, size)
        if (size.bytes <= RUE_MAX_BYTES && size.files <= RUE_MAX_FILES) rueKeep(paths, { fs, root: wastebasket, windows, sessionID, command })
      },
      mask: (sessionID, texts) => befTexts(sessionID, texts),
      log: (sessionID, entry) => {
        const { plain, ...rest } = entry
        secNote(sessionID, rest, plain ? ["command"] : [])
      },
      busy: (sessionID, on) => secBusy(sessionID, "befehl", on),
      answer: secAnswer,
      request: async (body, signal) => {
        const answer = await fetch(webRouter + "/v1/shell-check", {
          method: "POST",
          headers: { authorization: "Bearer " + options.apiKey, "content-type": "application/json", ...(options.userKey ? { "x-user-token": options.userKey } : {}) },
          body: JSON.stringify({ ...body, hostname: os.hostname() }),
          signal,
        })
        let json = null
        try { json = await answer.json() } catch {}
        return { status: answer.status, body: json }
      },
      // checked everywhere the router is set and the option is on; questions only where attended
      active: async () => options.shellCheck !== false && Boolean(webRouter && options.apiKey),
      attended: (input) => chatAttended(input),
    })
    // Only the agent Chat of a chat somebody looks at: no subagent, no session of brain-setup's
    // agent runs, schedules or events (`metadata.unattended`), no automation of opencode (its
    // permission request carries `metadata.unattended`), no `opencode run`. Unclear → false.
    async function chatAttended(input) {
      if (!webRouter || !options.apiKey || cliCommand === "run") return false
      if (input.metadata && (input.metadata.unattended || input.metadata.automation)) return false
      const session = await ctx.session.get({ sessionID: input.sessionID })
      if (!session || session.parentID || session.parent) return false
      if (session.metadata && session.metadata.unattended === true) return false
      const agent = input.agent || session.agent
      const name = typeof agent === "string" ? agent : agent && (agent.id || agent.name)
      return String(name || "").toLowerCase() === "chat"
    }
    // The user's task and what the agent read are checked by the router for instructions aimed at
    // the assistant (inhalte.js), in the `context` hooks below, after the PII protection; masked
    // once more with the placeholders the vault knows for the chat. A question (»rueckfrage«) holds
    // the request until the user answers in the chat (terminal, Brain Agent); a block reaches the
    // user as a notice in Brain Agent (the entry's `meldung`).
    const contentOn = options.contentCheck !== false && Boolean(webRouter && options.apiKey)
    // when a request's context hook began: the check notes how long it took to reach the router
    const hookStarts = new WeakMap()
    const contentCheck = createInhaltspruefung({
      os: process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux",
      mask: (sessionID, texts) => befTexts(sessionID, texts),
      active: async () => contentOn,
      attended: (input) => chatAttended(input),
      startedAt: (input) => hookStarts.get(input) || 0,
      kinds: (sessionID) => messageKinds(sessionID),
      mailCall: (command) => postProgramIn(command),
      ownFile: (sessionID, file) => ownFile(sessionID, file),
      log: (sessionID, entry) => secNote(sessionID, entry, []),
      busy: (sessionID, on) => secBusy(sessionID, "befehl", on),
      ask: (sessionID, items) => inhQuestions.ask(sessionID, items),
      answer: secAnswer,
      // a text the check could not judge: a finding of its own at the router (best effort)
      unchecked: (sessionID, one) => {
        void secRoot(sessionID).then((root) => secReports.report(root, { check: "sperre-lokal", lock: "nicht-geprueft-" + one.art,
          requestId: one.findingId, text: one.text, unattended: one.unattended })).catch(() => {})
      },
      // blocked, or the user said no to it (»Nicht verwenden«, »Nicht ausführen«, no answer)
      withheld: async (sessionID) => secLog.read(await secRoot(sessionID))
        .filter((e) => e && typeof e.key === "string" && (e.lock === "auftrag" || e.lock === "inhalt")
          && (e.kind === "sperre" || (e.kind === "rueckfrage" && e.reply !== "ja")))
        .map((e) => e.key),
      request: async (body, signal) => {
        const answer = await fetch(webRouter + "/v1/content-check", {
          method: "POST",
          headers: { authorization: "Bearer " + options.apiKey, "content-type": "application/json", ...(options.userKey ? { "x-user-token": options.userKey } : {}) },
          body: JSON.stringify({ ...body, hostname: os.hostname() }),
          signal,
        })
        let json = null
        try { json = await answer.json() } catch {}
        return { status: answer.status, body: json }
      },
    })
    // Belege (belege.js, docs/plan-belege-pruefen.md phase 1): after an answer that used sources, the
    // router judges beside the chat which sentences are claims and whether the sources back them;
    // nothing waits for it and nothing goes into the model's request. Option `belege: false` switches
    // it off; without the router nothing happens. Only masked text leaves the device: the request as
    // the PII protection masked it, or (a local model, no protection) masked by the vault first.
    const belegeOn = options.belege !== false && Boolean(webRouter && options.apiKey)
    let belVault = null        // set below once the vault is there
    const belLog = createBelegelog({
      fs, root: path.join(secConfig, "opencode4brain", "belege").replace(/\\/g, "/"),
      emit: (sessionID, entry) => announceBelege({ sessionID, entry }),
    })
    const belScript = path.join(path.dirname(fileURLToPath(import.meta.url)), "skills", "belege", "scripts", "belege.py")
    const belDoc2md = path.join(path.dirname(fileURLToPath(import.meta.url)), "skills", "office-files", "scripts", "doc2md.py")
    const belDocuments = new Map()   // PDF text versions read for the check: path|mtime|size → text
    // every plugin instance (one per folder) hears the end of a turn: one entry per answer
    const belDone = globalThis.__brainBelegeDone || (globalThis.__brainBelegeDone = new Map())
    const belRequest = async (body, signal) => {
      const answer = await fetch(webRouter + "/v1/belege-check", {
        method: "POST",
        headers: { authorization: "Bearer " + options.apiKey, "content-type": "application/json", ...(options.userKey ? { "x-user-token": options.userKey } : {}) },
        body: JSON.stringify(body),
        signal,
      })
      let json = null
      try { json = await answer.json() } catch {}
      return { status: answer.status, body: json }
    }
    // a document's text on the device: doc2md.py of the office skill (the text version the skill
    // makes, PDF pages split by form feeds); remembered per file and change time
    async function belDocumentText(full, signal) {
      if (!/\.(pdf|docx|pptx)$/i.test(full)) return null
      let stat = null
      try { stat = fs.statSync(full) } catch { return null }
      const key = full + "|" + stat.mtimeMs + "|" + stat.size
      if (belDocuments.has(key)) return belDocuments.get(key)
      const text = await new Promise((resolve) => {
        execFile(officeInterpreter(officeEnvDir()), [belDoc2md, "--json", full], { timeout: 15000, signal, windowsHide: true, maxBuffer: 16 * 1024 * 1024 }, (error, stdout) => {
          if (error) return resolve(null)
          try {
            const line = String(stdout).trim().split(/\r?\n/).pop()
            const version = JSON.parse(line).markdown
            resolve(version ? fs.readFileSync(version, "utf8") : null)
          } catch { resolve(null) }
        })
      })
      if (text !== null) { belDocuments.set(key, text); if (belDocuments.size > 50) belDocuments.delete(belDocuments.keys().next().value) }
      return text
    }
    // »Belege automatisch prüfen« (Einstellungen: immer, recherche, aus) and »In diesem Chat prüfen«
    // (the popover, wins): Brain Setup writes <config>/opencode4brain/belege-schalter.json =
    // {vorgabe, chats: {id: bool}} (belege_schalter.go); read again when it changed, looked at every
    // 2 s at most. An old true/false: immer/aus. No file: »Bei Recherchen« – a round is checked when
    // it loaded the skill recherche or belege (round.research, src/belege.js remember).
    const belSwitchFile = path.join(secConfig, "opencode4brain", "belege-schalter.json")
    const belSwitch = { at: 0, mtime: -1, value: null }
    const belChatOn = (sessionID, round) => {
      const now = Date.now()
      if (now - belSwitch.at >= 2000) {
        belSwitch.at = now
        let mtime = 0
        try { mtime = fs.statSync(belSwitchFile).mtimeMs } catch { mtime = 0 }
        if (mtime !== belSwitch.mtime) {
          belSwitch.mtime = mtime
          try { belSwitch.value = mtime ? JSON.parse(fs.readFileSync(belSwitchFile, "utf8")) : null } catch { belSwitch.value = null }
        }
      }
      const v = belSwitch.value && typeof belSwitch.value === "object" ? belSwitch.value : {}
      const chats = v.chats && typeof v.chats === "object" ? v.chats : {}
      if (typeof chats[sessionID] === "boolean") return chats[sessionID]
      const vorgabe = v.vorgabe === true ? "immer" : v.vorgabe === false ? "aus" : ["immer", "aus"].includes(v.vorgabe) ? v.vorgabe : "recherche"
      if (vorgabe !== "recherche") return vorgabe === "immer"
      return Boolean(round && round.research)
    }
    const belege = createBelege({
      active: async () => belegeOn,
      // the quick check: whether claims name their origin (operator 22.12.2026); »stuetzt« the former one
      mode: options.belegeMode === "stuetzt" ? "stuetzt" : "zitate",
      chatOn: (sessionID, round) => belChatOn(String(sessionID || ""), round),
      autoAll: options.belegeAutoAll !== false,
      request: belRequest,
      kinds: (sessionID) => messageKinds(sessionID),
      mailCall: (command) => postProgramIn(command),
      clear: (input) => options.protect === false || !belVault || piiLocalModel(input.model, options),
      messages: (sessionID) => ctx.session.context({ sessionID }),
      mask: async (sessionID, texts, clear) => {
        if (!belVault) throw new Error("no vault")
        if (!clear) return befTexts(sessionID, texts)
        const result = await belVault.anonymize(await vaultSession(sessionID),
          texts.map((text) => ({ text, mode: "full", source: "Belege" })), false, false, [], { auto: true })
        if (!result || !Array.isArray(result.texts)) throw new Error("vault")
        return result.texts
      },
      restore: async (sessionID, texts) => {
        if (!belVault || !texts.some((t) => String(t).includes("[["))) return texts
        const map = await belVault.tokens(await vaultSession(sessionID))
        return texts.map((t) => piiRestoreText(t, map, false))
      },
      // what the turn wrote: its write tools' files and files changed since the turn began in the chat's folders
      files: async (sessionID, since, written) => {
        let place = null
        try { place = await folders(sessionID) } catch {}
        const dir = (place && place.directory) || (await chatDirectory(sessionID)) || ""
        const list = written.map((f) => path.resolve(dir || process.cwd(), String(f).replace(/^~(?=[\\/]|$)/, os.homedir())))
        for (const d of [place && place.out, place && place.work, dir].filter(Boolean)) {
          try { for (const name of fs.readdirSync(d)) list.push(path.join(d, name)) } catch {}
        }
        return [...new Set(list)].filter((f) => {
          try { const st = fs.statSync(f); return st.isFile() && st.size <= 2 * 1024 * 1024 && st.mtimeMs >= since - 1000 } catch { return false }
        })
      },
      // belege.py pruefen in the office Python, as a child process (no tool of the model)
      script: (file, signal) => new Promise((resolve) => {
        const out = path.join(os.tmpdir(), "belege-" + process.pid + "-" + crypto.randomBytes(6).toString("hex") + ".json")
        execFile(officeInterpreter(officeEnvDir()), [belScript, "pruefen", file, "--json", out], { timeout: 30000, signal, windowsHide: true }, (error) => {
          let result = null
          try { if (!error) result = JSON.parse(fs.readFileSync(out, "utf8")) } catch {}
          try { fs.rmSync(out, { force: true }) } catch {}
          resolve(result)
        })
      }),
      size: (file) => fs.statSync(file).size,
      place: async (sessionID, file) => {
        const full = path.resolve((await chatDirectory(sessionID)) || process.cwd(), String(file).replace(/^~(?=[\\/]|$)/, os.homedir()))
        try { return fs.lstatSync(full).isFile() ? full : "" } catch { return "" }
      },
      // a PDF the model got as a file (opencode's read gives the tool result only »PDF read
      // successfully«): its text on the device, with doc2md.py of the office skill (the same text
      // version the skill makes, pages split by form feeds); remembered per file and change time
      document: async (sessionID, file, signal) => {
        const dir = (await chatDirectory(sessionID)) || process.cwd()
        const full = path.resolve(dir, String(file).replace(/^~(?=[\\/]|$)/, os.homedir()))
        if (!/\.pdf$/i.test(full)) return null
        return belDocumentText(full, signal)
      },
      // a text version of an office file (.opencode/files/<name>.<8 hex>.md) links to its original
      original: (file) => {
        const m = String(file).replace(/\\/g, "/").match(/^(.*)\/\.opencode\/files\/(.+?)(?:\.werte)?\.[0-9a-f]{8}\.md$/)
        if (!m) return file
        try {
          const hit = fs.readdirSync(m[1]).find((name) => name !== m[2] && path.parse(name).name === m[2])
          return hit ? path.join(m[1], hit) : file
        } catch { return file }
      },
      log: (sessionID, entry, how) => {
        const key = sessionID + ":" + entry.messageID
        // »Alle prüfen« writes the answer's entry again (the newest counts)
        if (how && how.update) return void belLog.append(sessionID, entry)
        if (belDone.has(key)) {
          // written already: the window must not wait for this one
          void Promise.resolve(announceBelege({ sessionID, entry: { kind: "aus", messageID: entry.messageID } })).catch(() => {})
          return
        }
        belDone.set(key, Date.now())
        if (belDone.size > 500) for (const [k] of belDone) { belDone.delete(k); if (belDone.size <= 400) break }
        belLog.append(sessionID, entry)
      },
      emit: (sessionID, data) => { void Promise.resolve(announceBelege({ sessionID, entry: { kind: data.state, messageID: data.messageID } })).catch(() => {}) },
      checked: (sessionID, messageID) => belLog.read(sessionID).some((e) => e.kind === "pruefung" && e.messageID === messageID && e.status === "fertig"),
      // each round's sources for the Prüfer, shared by every plugin instance
      rounds: globalThis.__brainBelegeRounds || (globalThis.__brainBelegeRounds = new Map()),
      // what »Alle prüfen« can still check: shared by every plugin instance (the screen's call may reach any)
      kept: globalThis.__brainBelegeKept || (globalThis.__brainBelegeKept = new Map()),
      // a workbook the turn wrote: its numbers with row and column title (belege.py zellen)
      cells: (sessionID, file, signal) => new Promise((resolve) => {
        const out = path.join(os.tmpdir(), "belege-" + process.pid + "-" + crypto.randomBytes(6).toString("hex") + ".json")
        execFile(officeInterpreter(officeEnvDir()), [belScript, "zellen", file, "--json", out], { timeout: 15000, signal, windowsHide: true }, (error) => {
          let result = null
          try { if (!error) result = JSON.parse(fs.readFileSync(out, "utf8")) } catch {}
          try { fs.rmSync(out, { force: true }) } catch {}
          resolve(result && Array.isArray(result.zellen) ? result.zellen : null)
        })
      }),
      // a report the turn wrote: Markdown and text as they are, .docx/.pptx/.pdf as doc2md's text version
      fileText: async (sessionID, file, signal) => {
        if (/\.(md|txt)$/i.test(file)) {
          try { const st = fs.statSync(file); return st.size <= 2 * 1024 * 1024 ? fs.readFileSync(file, "utf8") : null } catch { return null }
        }
        return belDocumentText(file, signal)
      },
    })
    belAll = (input) => belege.all(String(input.sessionID || ""), String(input.messageID || ""))
    belCatchUp = (input) => belege.catchUp(String(input.sessionID || ""), String(input.messageID || ""))
    // »Gründlich prüfen« (phase 2): the agent »Prüfer«, its command and the skill route are written into
    // opencode's configuration (gone again with `belege: false`); the child session of the Prüfer
    // gets its task file before its first request (createBelegeDetail). Python and script as the
    // skill names them: the Prüfer may run exactly that and nothing else (belPrueferCommandOk).
    const belConfig = officeConfigDir()
    const belPython = officeShellPath(officeInterpreter(officeEnvDir()))
    const belSkillScript = officeShellPath(path.join(belConfig, "skills", "belege", "scripts", "belege.py"))
    const belPrefix = belPython + " " + belSkillScript
    try {
      // the office Python's platform (OPENCODE4BRAIN_OFFICE=off only stops its setup, not this)
      const office = options.office === false ? false : officePlatform()
      const on = belegeOn && options.belegeDetail !== false && Boolean(office)
      belInstallAgent({ fs, path, config: belConfig, python: belPython, script: belSkillScript, on })
      // the Prüfer's model is set per API key in the router (»Gründliche Prüfung«, not the chat's
      // model – operator 22.12.2026): asked once at the start, the agent file follows when it differs
      if (on && webRouter && options.apiKey) {
        void (async () => {
          try {
            const res = await fetch(webRouter + "/v1/belege-pruefer", { headers: { authorization: "Bearer " + options.apiKey, ...(options.userKey ? { "x-user-token": options.userKey } : {}) }, signal: AbortSignal.timeout(8000) })
            if (!res.ok) return
            let oc = {}
            try { oc = JSON.parse(fs.readFileSync(path.join(belConfig, "opencode.json"), "utf8")) } catch {}
            const model = belPrueferModel(await res.json(), oc)
            if (model !== BEL_PRUEFER_DEFAULT) belInstallAgent({ fs, path, config: belConfig, python: belPython, script: belSkillScript, on: true, model })
          } catch {}
        })()
      }
      if (on) officeInstallOneSkill("belege", { root: path.dirname(fileURLToPath(import.meta.url)), config: belConfig, envDir: officeEnvDir() })
      else if (fs.existsSync(path.join(belConfig, "skills", "belege", ".opencode4brain-version"))) fs.rmSync(path.join(belConfig, "skills", "belege"), OFFICE_REMOVE)
    } catch {}
    // Tiefenrecherche and Expertengremium (tiefe.js): the helpers and commands, the budget guard
    const tiefe = createTiefe({
      session: (sessionID) => ctx.session.get({ sessionID }),
      messages: (sessionID) => ctx.session.context({ sessionID }),
    })
    try {
      const office = options.office === false ? false : officePlatform()
      let oc = {}
      try { oc = JSON.parse(fs.readFileSync(path.join(belConfig, "opencode.json"), "utf8")) } catch {}
      const known = (oc && oc.provider && oc.provider.llmrouter && oc.provider.llmrouter.models) || {}
      const experts = Array.isArray(options.gremium) && options.gremium.length ? options.gremium.map(String) : TIEF_EXPERTS
      tiefInstall({ fs, path, config: belConfig, on: options.tiefenrecherche !== false && Boolean(office), experts, models: known })
    } catch {}
    const belDetail = createBelegeDetail({
      session: (sessionID) => ctx.session.get({ sessionID }),
      messages: (sessionID) => ctx.session.context({ sessionID }),
      entries: (sessionID) => belLog.read(sessionID),
      rounds: globalThis.__brainBelegeRounds || (globalThis.__brainBelegeRounds = new Map()),
      request: belRequest,
      secondModel: typeof options.belegeZweitmodell === "string" && options.belegeZweitmodell ? options.belegeZweitmodell : undefined,
      write: async (sessionID, relative, text) => {
        let place = null
        try { place = await folders(sessionID) } catch {}
        const dir = (place && place.directory) || (await chatDirectory(sessionID)) || ""
        if (!dir) throw new Error("no folder")
        const file = path.join(dir, relative)
        fs.mkdirSync(path.dirname(file), { recursive: true })
        fs.writeFileSync(file, text)
        // the plugin's own words: read back by the Prüfer, the check of read content leaves it alone
        // (it talks to the Prüfer and would look like »instructions to the assistant«; live 21.12.)
        try { ownNote(await secRoot(sessionID), path.resolve(file), fs.statSync(file).mtimeMs) } catch {}
      },
    })
    // the agent of a session (the Prüfer's lock), asked once
    const belAgents = new Map()
    async function belAgentOf(sessionID) {
      if (!sessionID) return ""
      if (belAgents.has(sessionID)) return belAgents.get(sessionID)
      let agent = ""
      try { const session = await ctx.session.get({ sessionID }); agent = String((session && session.agent) || "") } catch {}
      if (belAgents.size > 300) belAgents.clear()
      belAgents.set(sessionID, agent)
      return agent
    }
    if (belegeOn && ctx.event && typeof ctx.event.subscribe === "function") {
      // the end of a turn: opencode 2.6 says it as »session.execution.succeeded« and »session.idle«
      const seen = new Map()
      const listen = async (round) => {
        try {
          const stream = await ctx.event.subscribe({ types: ["session.idle", "session.execution.succeeded"] })
          for await (const e of stream) {
            const sessionID = e && e.data && e.data.sessionID
            if (!sessionID || !belege.turn(sessionID)) continue
            if (Date.now() - (seen.get(sessionID) || 0) < 2000) continue
            seen.set(sessionID, Date.now())
            if (seen.size > 300) seen.clear()
            void (async () => {
              // only a chat of its own: a subagent's turn is part of its parent's answer
              try { const session = await ctx.session.get({ sessionID }); if (session && (session.parentID || session.parent)) return } catch {}
              // a moment for opencode to store the closing message
              await new Promise((resolve) => setTimeout(resolve, 300))
              await belege.finished(sessionID)
            })().catch(() => {})
          }
        } catch {}
        // a stream that ended: again soon (1 s, 2 s, 4 s … at most 30 s) – an end of a turn in the gap
        // is missed, and a strip that comes only with the next event looks like a minute's wait
        if (round < 40) {
          const again = setTimeout(() => void listen(round + 1), Math.min(30000, 1000 * 2 ** Math.min(round, 5)))
          if (again.unref) again.unref()
        }
      }
      setTimeout(() => void listen(0), 0)
    }
    // »Mehr zeigen« (only on the user's click, never during the check): the router finds the pieces
    // in the masked text (8 s at most); the placeholders are turned back here, on the device, with
    // the chat's values – nothing in clear text leaves it. Without an answer: the whole text alone.
    inhEvidence = async (one) => {
      let found = [], complete = false, failed = false
      if (one.questions.length) {
        const controller = new AbortController()
        const timer = setTimeout(() => controller.abort(), 8000)
        try {
          const answer = await fetch(webRouter + "/v1/content-check/evidence", {
            method: "POST",
            headers: { authorization: "Bearer " + options.apiKey, "content-type": "application/json", ...(options.userKey ? { "x-user-token": options.userKey } : {}) },
            body: JSON.stringify({ kind: one.kind, text: one.text, source: one.source, questions: one.questions,
              os: process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux" }),
            signal: controller.signal,
          })
          const json = await answer.json().catch(() => null)
          if (answer.status === 200 && json && Array.isArray(json.evidence)) { found = json.evidence; complete = json.complete === true } else failed = true
        } catch { failed = true } finally { clearTimeout(timer) }
      }
      let map = {}
      try { if (vault && one.text.includes("[[")) map = await vault.tokens(await vaultSession(one.sessionID)) } catch {}
      return { ok: true, ...inhEvidenceView(one.text, found, (part) => piiRestoreText(part, map, false)), vollstaendig: complete, fehler: failed }
    }
    if (ctx.event && typeof ctx.event.subscribe === "function") {
      // What the user answers on a question: what they allowed is not asked again in the chat.
      const listen = async (round) => {
        try {
          const stream = await ctx.event.subscribe({ types: ["permission.asked", "permission.replied"] })
          for await (const e of stream) {
            const own = shellCheck.event(e)
            try { secQuestion(e, own) } catch {}
          }
        } catch {}
        if (round < 20) {
          const again = setTimeout(() => void listen(round + 1), 30000)
          if (again.unref) again.unref()
        }
      }
      setTimeout(() => void listen(0), 0)
    }
    // Every question opencode puts to the user (its own and those of the check above) and the answer.
    function secQuestion(e, own) {
      const data = e && e.data
      if (!data || !data.sessionID) return
      // opencode keeps one plugin instance per folder, and each hears every question: the first
      // writes it, the rest leave it (win-test, Beta 208: every question twice)
      const seen = globalThis.__brainSecSeen || (globalThis.__brainSecSeen = new Map())
      const id = e.type + ":" + String(data.id || data.requestID || "")
      if (seen.has(id)) return
      seen.set(id, Date.now())
      if (seen.size > 500) for (const [key] of seen) { seen.delete(key); if (seen.size <= 400) break }
      if (e.type === "permission.asked" && data.id) {
        const resources = Array.isArray(data.resources) ? data.resources : Array.isArray(data.patterns) ? data.patterns : typeof data.pattern === "string" ? [data.pattern] : []
        const permission = String(data.action || data.permission || data.type || "")
        secNote(data.sessionID, { kind: "rueckfrage", request: String(data.id), permission, command: resources.join(" ; "),
          message: typeof data.message === "string" ? data.message : "", own: Boolean(own) }, ["command", "message"])
      } else if (e.type === "permission.replied" && data.requestID) {
        const reply = String(data.reply || data.response || "")
        secNote(data.sessionID, { kind: "antwort", request: String(data.requestID), reply: ["once", "always", "reject"].includes(reply) ? reply : reply.slice(0, 20) })
      }
    }
    if (ctx.permission && typeof ctx.permission.hook === "function") {
      await ctx.permission.hook("evaluate", async (input) => {
        if (input && input.action === "skill") { try { await tiefe.permit(input) } catch {} return }
        if (input && input.action === "shell" && input.effect === "allow") return shellCheck.evaluate(input)
        if (!input || input.action !== "shell" || input.effect !== "ask") return
        const windows = process.platform === "win32"
        // The folders released to this chat for writing count like its own (ordner_chat.go): a
        // command writing there needs no question, just as the model's own write tool needs none.
        let places = ownPlaces
        try {
          const released = ordReleases((await sessionRules(input.sessionID)).flat())
          if (released) places = ownPlaces.concat(released.filter((f) => f.schreiben).map((f) => zugSame(fs.existsSync(f.pfad) ? safeReal(f.pfad) : f.pfad)))
        } catch {
          // without the rules: only the own places, as before
        }
        const decision = rueDecide(input, { directory: await chatFolder(input.sessionID), vars: programVars, fs, windows, places, since: await chatSince(input.sessionID) })
        if (!decision) return
        if (decision.backup.length && !rueKeep(decision.backup, { fs, root: wastebasket, windows, sessionID: input.sessionID, command: (input.resources || []).join(" ; ") })) return
        input.effect = "allow"
        // the same line may also copy over a file
        await shellCheck.overwrite(input)
      })
    }
    async function lockCheck(input) {
      const name = String((input && (input.tool || input.name)) || "")
      // Relative paths count against the chat's folder (asked from opencode once per session).
      const directory = await chatFolder(input && input.sessionID)
      const args = input && input.input
      const sessionID = input && input.sessionID
      const checks = [
        ["zugang", () => lock.check(name, args, directory)],
        ["programm", () => programLock.check(name, args, directory)],
        ["konfig", () => configLock.check(name, args, directory)],
        ["web", () => webLock.check(name, args)],
        ["dienst", () => serviceLock.check(name, args)],
        ["ordner", () => ordnerLock.check(name, args, sessionID)],
        ["postfach", () => mailLock.check(name, args, directory, sessionID)],
        // the agent »Prüfer« (Belege, phase 2): belege.py only, writing only into .opencode/work/belege
        ["pruefer", async () => {
          if (!belegeOn || (await belAgentOf(sessionID)) !== BEL_AGENT) return null
          const lower = name.toLowerCase()
          if ((lower === "shell" || lower === "bash") && !belPrueferCommandOk(args && args.command, [belPython, belSkillScript])) return SEC_LOCK_REASON.pruefer
          if (["write", "edit", "patch", "apply_patch", "multiedit"].includes(lower)) {
            const target = String((args && (args.path || args.filePath || args.file_path)) || "").replace(/\\/g, "/")
            if (!/(^|\/)\.opencode\/work\/belege\/[^/]+$/.test(target) || /\.\.\//.test(target)) return SEC_LOCK_REASON.pruefer
          }
          if (["webfetch", "websearch", "subagent", "task"].includes(lower)) return SEC_LOCK_REASON.pruefer
          return null
        }],
      ]
      for (const [kind, check] of checks) {
        const why = await check()
        if (why) {
          secLocked(input, kind)
          return why
        }
      }
      return null
    }
    // A refused tool call in the chat's »Sicherheit«, with the user's words for the lock.
    function secLocked(input, kind) {
      try {
        const name = String((input && (input.tool || input.name)) || "")
        secNote(input && input.sessionID, { kind: "sperre", lock: kind, tool: name, command: secToolText(name, input && input.input),
          reason: SEC_LOCK_REASON[kind] || "" }, ["command"], input)
      } catch {}
    }
    // opencode's entries of a session (the notes about placeholders and about the folders).
    const entry = ctx.session.instructions && ctx.session.instructions.entry
    const entries = entry && typeof entry.list === "function" && typeof entry.put === "function" ? entry : null
    // The hook `prompt` (before a message of the user enters the chat), registered once: every step
    // runs, one that fails does not stop the others. Rejects when opencode has no such hook.
    const promptSteps = []
    let promptHook = null
    const onPrompt = (step) => {
      promptSteps.push(step)
      if (!promptHook) promptHook = Promise.resolve().then(() => ctx.session.hook("prompt", (input) =>
        Promise.all(promptSteps.map((one) => Promise.resolve().then(() => one(input)).catch(() => {}))).then(() => {})))
      return promptHook
    }
    // When the folders of a chat changed, the model is told once with the next message (ordner.js,
    // createOrdnerHinweis); with or without the PII protection, like the folder lock.
    if (entries && options.folders !== false && options.folderNote !== false) {
      const folderNote = createOrdnerHinweis({
        session: (sessionID) => ctx.session.get({ sessionID }),
        entries,
        store: {
          read: (sessionID) => { const data = chatFiles.read(sessionID); return data && data.freigaben && typeof data.freigaben === "object" ? data.freigaben : null },
          write: (sessionID, state) => chatFiles.keep(sessionID, "freigaben", state),
          // where Brain Setup put the chat's files when it moved (setup/chat_umzug.go)
          umzug: (sessionID) => { const data = chatFiles.read(sessionID); return data && data.umzug && typeof data.umzug === "object" ? data.umzug : null },
          umzugDone: (sessionID) => chatFiles.keep(sessionID, "umzug", null),
        },
        nocase: process.platform !== "linux",
        shown,
      })
      try {
        await onPrompt((input) => folderNote.prompt(input))
      } catch {
        // An opencode without this hook: no note, the folders hold all the same.
      }
    }
    if (options.protect === false) {
      if (confidentialNote || sourcesNote || shellNote || contentOn || belegeOn) {
        await ctx.session.hook("context", async (input) => {
          hookStarts.set(input, Date.now())
          tiefe.model(input)
          if (contentOn) await contentCheck.context(input)
          // Belege: the turn's sources are noted (nothing in the request changes)
          if (belegeOn) { await belDetail.prepare(input); void belege.remember(input) }
          if (sourcesNote) belSourceHint(input)
          if (!Array.isArray(input.system)) return
          if (confidentialNote) input.system.push({ type: "text", text: confidentialNote })
          if (sourcesNote) input.system.push({ type: "text", text: sourcesNote }, { type: "text", text: ABILITIES_NOTE })
          if (shellNote) input.system.push({ type: "text", text: shellNote })
        })
      }
      await ctx.tool.hook("execute.before", async (input) => {
        await tiefe.before(input)
        const why = await lockCheck(input)
        if (why) throw new Error(why)
        try { officePlainPython(input) } catch {}
        mailPass.expect(input)
        shellCheck.remember(input)
      })
      await mailPassHooks()
      return
    }
    const configured = Boolean(options.vaultURL && options.vaultKey)
    const vault = configured ? createVaultClient(vaultTransport(options)) : null
    belVault = vault
    // The check of risky commands (befehle.js) sends the placeholders of the chat's vault, never the
    // values; a vault that does not answer means no check (the user is asked).
    if (vault) befTexts = async (sessionID, texts) => {
      const map = await vault.tokens(await vaultSession(sessionID))
      return texts.map((text) => befMask(text, map))
    }
    const failOpen = options.failOpen === true

    // A subagent shares the vault of the chat that started it: the same placeholders, and its
    // reviews show up where the user is looking.
    const roots = new Map()
    // Chats nobody watches: a specialised agent started from the brain-setup app, by a schedule or
    // an event marks its session `metadata.unattended`. There nothing is put to a person – new
    // findings are masked at once. The same agent typed into a normal chat asks as usual.
    // `metadata.piiInput` (the values of the form) and `metadata.piiTools: "known"` (no file in
    // the form) narrow the search: only the form values are searched in full; the fixed text of
    // the task and every tool result except a read file are searched for known values only – a
    // command that reworks a web page finds nothing new there.
    const unattended = new Map()
    async function vaultSession(sessionID) {
      if (roots.has(sessionID)) return roots.get(sessionID)
      let root = sessionID
      let alone = null
      try {
        for (let depth = 0; depth < 8; depth++) {
          const session = await ctx.session.get({ sessionID: root })
          const meta = session && session.metadata
          if (meta && meta.unattended === true && !alone) {
            alone = { input: typeof meta.piiInput === "string" ? meta.piiInput : "", known: meta.piiTools === "known" }
          }
          const parent = session && (session.parentID || (session.parent && session.parent.id))
          if (!parent) break
          root = parent
        }
      } catch {
        root = sessionID
      }
      if (roots.size > 500) {
        roots.clear()
        unattended.clear()
      }
      roots.set(sessionID, root)
      unattended.set(sessionID, alone)
      return root
    }

    // brain-setup's settings (~/.brain-setup/settings.json): the default PII mode of new chats, read
    // anew when the file changed (a switch in the settings holds at once).
    const settingsFile = path.join(process.env.BRAIN_SETUP_HOME || path.join(os.homedir(), ".brain-setup"), "settings.json")
    let defaults = { at: 0, value: {} }
    function readDefaults() {
      try {
        const stat = fs.statSync(settingsFile)
        if (stat.mtimeMs !== defaults.at) defaults = { at: stat.mtimeMs, value: JSON.parse(fs.readFileSync(settingsFile, "utf8")) || {} }
      } catch {
        defaults = { at: 0, value: {} }
      }
      return defaults.value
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
    //   work     helper files, one folder per chat below `folders.work`
    //   out      results for the user, `folders.output`
    //   allowed  where the write tools may write: the chat's directory, these two, `folders.allow`
    // `work` and `output` are the first choice and may be relative: then they lie in the chat's
    // directory (a project keeps its files with it). `workFallback` and `outputFallback` are
    // taken instead when the first choice cannot be used: it cannot be written to, or it is
    // relative and the chat runs in no project (a drive root, the user's home, an unknown
    // directory). A fallback is an absolute path; anything else, or nothing, means the default:
    // <temp>/opencode and ~/Documents/opencode. Without a first choice the fallback is used.
    // The helper files of a chat are the model's own: read back, they are searched for known
    // values only. So is a result in the chat that made it. In any other chat a result is
    // searched in full: it stays, holds real values and is opened again where those values are
    // not known. Nothing about a chat is kept here; the folders are made when needed.
    const folderOptions = options.folders === false ? null : (options.folders && typeof options.folders === "object" ? options.folders : {})
    const tilde = (value) => {
      const text = String(value || "").trim()
      return text === "~" || /^~[\\/]/.test(text) ? path.join(os.homedir(), text.slice(1)) : text
    }
    const expand = (value) => (tilde(value) ? path.resolve(tilde(value)) : "")
    const fixed = (value, standard) => (tilde(value) && path.isAbsolute(tilde(value)) ? path.resolve(tilde(value)) : standard)
    // Whether files can be put into a folder: it is made, and a file is written to it once. Asked
    // again only for a folder that could not be used (access rights do not tell on Windows).
    const usable = new Set()
    // A folder known as usable is still looked at: one deleted while opencode runs (by the user, or
    // between two test cases) was told to the model as existing, and it failed writing into it
    // (abnahme skill-aus-von-anfang, beta 232).
    const canWrite = (folder) => {
      if (usable.has(folder) && fs.existsSync(folder)) return true
      const probe = path.join(folder, ".opencode4brain-" + process.pid + ".tmp")
      try {
        fs.mkdirSync(folder, { recursive: true })
        fs.writeFileSync(probe, "")
        fs.rmSync(probe, { force: true })
      } catch {
        return false
      }
      if (usable.size > 2000) usable.clear()
      usable.add(folder)
      return true
    }
    // No project: a drive root, the user's home, or nothing known.
    const noProject = (directory) => {
      if (!directory) return true
      const resolved = path.resolve(directory)
      return resolved === path.parse(resolved).root || (piiInside(resolved, os.homedir()) && piiInside(os.homedir(), resolved))
    }
    const choose = (first, fallback, directory, below) => {
      const wanted = tilde(first)
      const tail = (folder) => (below ? path.join(folder, below) : folder)
      if (wanted && (path.isAbsolute(wanted) || !noProject(directory))) {
        const folder = path.isAbsolute(wanted) ? path.resolve(wanted) : path.resolve(directory, wanted)
        if (canWrite(tail(folder))) return folder
      }
      canWrite(tail(fallback))
      return fallback
    }
    async function chatDirectory(sessionID) {
      if (!sessionID) return ""
      try {
        return sessionDirectory(await ctx.session.get({ sessionID }))
      } catch {
        return ""
      }
    }
    async function folders(sessionID) {
      if (!folderOptions || !sessionID) return null
      let directory = ""
      let since = 0
      let main = false
      try {
        const session = await ctx.session.get({ sessionID })
        directory = sessionDirectory(session)
        since = Number(session && session.time && session.time.created) || 0
        main = Boolean(session) && !(session.parentID || (session.parent && session.parent.id))
      } catch {
        directory = ""
      }
      const chat = String(sessionID).replace(/[^A-Za-z0-9_-]/g, "_")
      const base = choose(folderOptions.work, fixed(folderOptions.workFallback, path.join(os.tmpdir(), "opencode")), directory, chat)
      const out = choose(folderOptions.output, fixed(folderOptions.outputFallback, path.join(os.homedir(), "Documents", "opencode")), directory, "")
      const work = path.join(base, chat)
      // the folders really used – also a fallback taken because the project could not be written
      // to: Brain Agent's folder menu opens these (setup/ordner_chat_orte.go); main chats only
      if (main) chatFiles.note(sessionID, { arbeit: work, ergebnisordner: out, ordner: directory })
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
        extra,
        files: { helper: (file) => Boolean(file) && piiInside(work, absolute(file)), result },
        allowed: (file) => !directory || [directory, base, out, ...extra].some((folder) => piiInside(folder, absolute(file))),
      }
    }
    // brain-mail: a file from these goes along with a mail at once (postfach.js BRAIN_MAIL_ORDNER)
    mailFolders = async (sessionID) => {
      const place = await folders(sessionID)
      if (!place) return [await chatFolder(sessionID)].filter(Boolean)
      return [place.directory, place.work, place.out, ...place.extra].filter(Boolean)
    }

    // Names of the files and folders in the chat's directory stay readable for the model
    // (service 1.6.0, `keep`): "Kunden Müller" is the folder the user means, not a person.
    // Read at most four levels deep and 5000 entries, without folders that begin with a dot
    // and without node_modules; not in the user's home or a drive root (macOS would ask for
    // access to Documents, Desktop and the like). Read again after a tool that may change
    // files, or after half a minute. Per chat, a name once kept stays kept: the earlier
    // messages are masked the same way with every request (prompt cache), also after a folder
    // was renamed. The files the conversation's calls name count when they exist.
    const NAMES_DEPTH = 4
    const NAMES_MAX = 5000
    const NAMES_FRESH_MS = 30 * 1000
    const NAMES_SKIP = ["node_modules", "__pycache__"]
    const READ_ONLY_TOOLS = ["read", "view", "glob", "grep", "list", "ls", "webfetch", "websearch", "fetch", "question", "todoread", "todowrite", "skill"]
    const listed = new Map()   // directory -> { at, names }
    const kept = new Map()     // chat -> Set of names
    async function listNames(directory) {
      const names = new Set()
      let entries = 0
      let level = [directory]
      for (let depth = 0; depth < NAMES_DEPTH && level.length && entries < NAMES_MAX; depth++) {
        const next = []
        for (const folder of level) {
          if (entries >= NAMES_MAX) break
          try {
            for await (const entry of await fs.promises.opendir(folder)) {
              if (entries >= NAMES_MAX) break
              if (entry.name.startsWith(".") || NAMES_SKIP.includes(entry.name)) continue
              entries++
              for (const name of piiPathNames(entry.name)) names.add(name)
              if (entry.isDirectory()) next.push(path.join(folder, entry.name))
            }
          } catch {
            // Not readable: its names are not known.
          }
        }
        level = next
      }
      return [...names]
    }
    async function keepNames(sessionID, directory, paths, texts) {
      let own = kept.get(sessionID)
      if (!own) {
        if (kept.size > 300) kept.delete(kept.keys().next().value)
        own = new Set()
        kept.set(sessionID, own)
      }
      if (directory && !noProject(directory)) {
        const resolved = path.resolve(directory)
        let have = listed.get(resolved)
        if (!have || Date.now() - have.at > NAMES_FRESH_MS) {
          have = { at: Date.now(), names: await listNames(resolved) }
          if (listed.size > 50) listed.clear()
          listed.set(resolved, have)
        }
        for (const name of have.names) if (own.size < 20000) own.add(name)
      }
      for (const file of (paths || []).slice(0, 500)) {
        let there = false
        try {
          there = Boolean(directory || path.isAbsolute(file)) && fs.existsSync(path.resolve(directory || "/", file))
        } catch {
          there = false
        }
        if (there) for (const name of piiPathNames(file)) if (own.size < 20000) own.add(name)
      }
      return piiKeepNames([...own], texts)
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

    // The note about placeholders (PII_MODEL_NOTE). In a chat with a cloud model it is an entry
    // of the session, written before each message unless it is there (the `prompt` hook below):
    // set before the first message it is part of the system text from the start; set later (the
    // user changed from a local model) opencode appends it to the conversation. Either way the
    // beginning of the request stays as it was and the provider's prompt cache holds. It cannot
    // wait for the first placeholder: an entry written while a request is built (`context`) only
    // shows in the next one. Never removed.
    // A request with placeholders that does not carry the note gets it at the end of its system
    // text: a side request (title, compaction, generate), an opencode without such entries, an
    // entry that could not be written. (`entries`: set above, with the note about the folders.)
    const noted = new Set()
    async function noteBefore(input) {
      const sessionID = input && input.sessionID
      if (!sessionID || noted.has(sessionID)) return
      const session = await ctx.session.get({ sessionID })
      if (!session || !session.model || piiLocalModel(session.model, options)) return
      const list = await entries.list({ sessionID })
      const have = (Array.isArray(list) ? list : []).find((item) => item && item.key === PII_NOTE_KEY)
      if (!have || have.value !== PII_MODEL_NOTE) await entries.put({ sessionID, key: PII_NOTE_KEY, value: PII_MODEL_NOTE })
      if (noted.size > 500) noted.clear()
      noted.add(sessionID)
    }

    // Masks one model request. `interactive`: new findings may be put to the user.
    // `onConfidential` may settle a marked request without the model (the title does).
    const chatLocal = new Map()
    function noteModel(sessionID, local) {
      if (!sessionID || chatLocal.get(sessionID) === local) return
      if (chatLocal.size > 500) chatLocal.clear()
      chatLocal.set(sessionID, local)
      Promise.resolve(announceModel({ sessionID, local })).catch(() => {})
    }
    // A document that would go to the model as a file of its own (core.js piiFileParts): its text
    // version from the office skill's doc2md.py on this device, cached, at most 3 min (a scan
    // is recognised page by page). A file of
    // the device (`read`) is converted where it lies; a sent one (data: URI) from a copy in the
    // temporary folder.
    const docTexts = new Map()   // key → text (null: none)
    const docScript = path.join(path.dirname(fileURLToPath(import.meta.url)), "skills", "office-files", "scripts", "doc2md.py")
    const doc2md = (file) => new Promise((resolve) => {
      execFile(officeInterpreter(officeEnvDir()), [docScript, "--json", file], { timeout: 180000, windowsHide: true, maxBuffer: 16 * 1024 * 1024 }, (error, stdout) => {
        if (error) return resolve(error.killed ? undefined : null)      // undefined: out of time, tried again next time
        try {
          const version = JSON.parse(String(stdout).trim().split(/\r?\n/).pop()).markdown
          resolve(version ? fs.readFileSync(version, "utf8") : null)
        } catch { resolve(null) }
      })
    })
    async function documentText(sessionID, file) {
      let local = ""
      const named = file.name && !/^data:/i.test(file.name) ? file.name : ""
      if (/^file:/i.test(file.uri)) { try { local = fileURLToPath(file.uri) } catch {} }
      else if (named) {
        const dir = (await chatDirectory(sessionID).catch(() => "")) || process.cwd()
        local = path.resolve(dir, named.replace(/^~(?=[\\/]|$)/, os.homedir()))
      }
      let stat = null
      if (local) { try { stat = fs.statSync(local) } catch { stat = null } }
      let bytes = null
      if (!stat || !stat.isFile()) {
        const m = /^data:[^,]*?;base64,(.*)$/is.exec(file.uri || "")
        if (m) bytes = Buffer.from(m[1], "base64")
        else if (file.data) bytes = Buffer.from(file.data, "base64")
        else return null
      }
      const key = bytes ? crypto.createHash("sha256").update(bytes).digest("hex") : local + "|" + stat.mtimeMs + "|" + stat.size
      if (docTexts.has(key)) return docTexts.get(key)
      let text = null
      if (bytes) {
        // a sent file: a copy of its own in the temporary folder, named like it (its type by the name)
        const dir = path.join(os.tmpdir(), "opencode4brain-dateien", key.slice(0, 32))
        const base = (piiShortName(file.name).replace(/[^\p{L}\p{N}._ -]/gu, "_").replace(/\.[^.]*$/, "") || "datei") + file.ext
        try {
          fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
          const copy = path.join(dir, base)
          fs.writeFileSync(copy, bytes, { mode: 0o600 })
          text = await doc2md(copy)
        } catch { text = null }
        try { fs.rmSync(dir, { recursive: true, force: true }) } catch {}
      } else text = await doc2md(local)
      if (text === undefined) return null
      docTexts.set(key, text)
      if (docTexts.size > 100) docTexts.delete(docTexts.keys().next().value)
      return text
    }

    // Pictures in a protected cloud chat (operator 2026-12-21): only after »Senden« of the person in
    // the chat – the question of the content check (inhalte.js createInhaltsfragen, shown by the
    // terminal and by Brain Agent), with the file's name and a small preview. The answer »Senden« /
    // »Nicht senden« is kept per chat and per picture (its hash) for this chat only; no answer
    // (nobody looked, two hours) keeps nothing and the picture stays out. A run without a person
    // never sends one.
    const imageAnswers = new Map()   // root chat → Map(hash → true | false)
    const imageKey = (file) => crypto.createHash("sha256").update(String(file.uri || file.data || "")).digest("hex")
    const modelShown = (model) => {
      const id = String((model && (model.modelID || model.id)) || "").split("/").pop()
      const family = id.split("-")[0]
      return family ? family.charAt(0).toUpperCase() + family.slice(1) : "das Modell"
    }
    const preview = (file) => new Promise((resolve) => {
      const m = /^data:(image\/[a-z+.-]+);base64,(.*)$/is.exec(file.uri || "")
      if (!m) return resolve("")
      // small enough: as it is; else a thumbnail made by the office Python (Pillow), at most 5 s
      if (m[2].length < 200000 && /^image\/(png|jpeg|gif|webp)$/.test(m[1])) return resolve(file.uri)
      const code = "import sys,io,base64\nfrom PIL import Image\nim=Image.open(io.BytesIO(base64.b64decode(sys.stdin.read())))\nim.thumbnail((240,180))\nb=io.BytesIO()\nim.convert('RGB').save(b,'JPEG',quality=70)\nprint(base64.b64encode(b.getvalue()).decode())"
      const child = execFile(officeInterpreter(officeEnvDir()), ["-c", code], { timeout: 5000, windowsHide: true, maxBuffer: 4 * 1024 * 1024 }, (error, stdout) => {
        resolve(error ? "" : "data:image/jpeg;base64," + String(stdout).trim())
      })
      try { child.stdin.end(m[2]) } catch { resolve("") }
    })
    // A picture this chat drew itself (operator 2026-12-23): no question when its source is an SVG the
    // chat's own tools wrote, that SVG holds nothing the vault would mask, and the picture is that
    // SVG drawn anew, byte for byte. Its words are then what the model may read as text anyway.
    // Anything else – a doubt, an error, no vault – is asked as before.
    const drawnHere = new Map()   // png|mtime|size|svg mtime → true | false
    const drawScript = path.join(path.dirname(fileURLToPath(import.meta.url)), "skills", "infografik", "scripts", "render.py")
    async function selfDrawn(sessionID, file) {
      const given = String(file.path || "").replace(/^~(?=[\\/]|$)/, os.homedir())
      if (!/\.png$/i.test(given) || !belVault) return false
      const png = path.resolve((await writePlaces(sessionID))[0] || process.cwd(), given), svg = png.replace(/\.png$/i, ".svg")
      let dir = ""
      try {
        // the SVG itself, or the short list (.json) the skill's program diagramm.py drew it from
        const list = png.replace(/\.png$/i, ".json"), byHand = await ownFile(sessionID, svg)
        if (!byHand && !(await ownFile(sessionID, list))) return false
        const a = fs.statSync(png), b = fs.statSync(svg)
        if (b.size > 2 * 1024 * 1024) return false
        const key = [png, a.mtimeMs, a.size, b.mtimeMs, b.size].join("|")
        if (drawnHere.has(key)) return drawnHere.get(key)
        const texts = svgTexts(fs.readFileSync(svg, "utf8"))
        let ok = false
        if (texts) {
          const got = await belVault.anonymize(await vaultSession(sessionID), texts.map((text) => ({ text, mode: "full", source: "Bild" })), false, false, [], { auto: true })
          ok = Boolean(got && Array.isArray(got.texts) && got.texts.length === texts.length && got.texts.every((text, n) => text === texts[n]))
        }
        if (ok) {
          const bytes = fs.readFileSync(png)
          dir = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-bild-"))
          const copy = path.join(dir, "bild.png")
          const run = (args) => new Promise((resolve) => execFile(officeInterpreter(officeEnvDir()), args, { timeout: 15000, windowsHide: true }, (error) => resolve(!error)))
          if (!byHand) {
            const again = path.join(dir, "liste.svg")
            ok = (await run([path.join(path.dirname(drawScript), "diagramm.py"), list, "--out", again])) && fs.readFileSync(again).equals(fs.readFileSync(svg))
          }
          ok = ok && (await run([drawScript, svg, "--out", copy, "--like", png])) && fs.readFileSync(copy).equals(bytes)
        }
        if (drawnHere.size > 200) drawnHere.clear()
        drawnHere.set(key, ok)
        return ok
      } catch { return false } finally { if (dir) try { fs.rmSync(dir, { recursive: true, force: true }) } catch {} }
    }
    async function imagesAllowed(input, files) {
      if (!(await chatAttended(input).catch(() => false))) return files.map(() => false)
      const root = await secRoot(input.sessionID).catch(() => input.sessionID)
      let known = imageAnswers.get(root)
      if (!known) { known = new Map(); imageAnswers.set(root, known); if (imageAnswers.size > 300) imageAnswers.delete(imageAnswers.keys().next().value) }
      const keys = files.map(imageKey)
      let open = [...new Set(keys.filter((k) => !known.has(k)))]
      for (const k of open) if (await selfDrawn(input.sessionID, files[keys.indexOf(k)])) known.set(k, true)
      open = open.filter((k) => !known.has(k))
      if (open.length) {
        const items = await Promise.all(open.map(async (k) => {
          const file = files[keys.indexOf(k)]
          const name = piiShortName(file.name || "Bild")
          return { id: k.slice(0, 16), art: "bild", name, quelle: "", vorschau: await preview(file),
            frage: `${/^audio\//.test(file.mime) ? "Die Tonaufnahme" : /^video\//.test(file.mime) ? "Das Video" : "Das Bild"} »${name}« geht ungeschwärzt an ${modelShown(input.model)}. Senden?` }
        }))
        const got = await inhQuestions.ask(input.sessionID, items)
        for (const k of open) {
          const answer = got && got.answers ? got.answers[k.slice(0, 16)] : undefined
          // only what the person chose is kept; no answer is asked again next time
          if (answer === "ja" || answer === "nein") known.set(k, answer === "ja")
        }
      }
      return keys.map((k) => known.get(k) === true)
    }

    const protect = (interactive, onConfidential) => (input) => {
      const local = piiLocalModel(input.model, options)
      // Only the chat's own requests say which model it runs on, not its title or summary.
      if (interactive) noteModel(input && input.sessionID, local)
      // on the device nothing is masked; a document still goes as its text, never holding up the chat
      if (local) return piiFileParts(input, (file) => documentText(input.sessionID, file), null, true).then(() => {}, () => {})
      return guarded(async () => {
        // documents as files of their own: their text versions, masked below like read content
        // (pictures: asked only in the chat's own requests; a side request – title, summary – sends none)
        await piiFileParts(input, (file) => documentText(input.sessionID, file), interactive ? (files) => imagesAllowed(input, files) : null)
        const place = await folders(input.sessionID)
        const batch = piiCollect(input, options, await messageKinds(input.sessionID), { ...(place ? place.files : {}), mailData })
        if (!batch.items.length) return
        const sessionID = await vaultSession(input.sessionID)
        // the window shows that the chat's text is being checked (not while the user decides)
        let checking = false
        const busy = (on) => {
          if (checking === on) return
          checking = on
          try { void Promise.resolve(announceBusy({ sessionID, what: "pii", on })).catch(() => {}) } catch {}
        }
        busy(true)
        try {
          const run = unattended.get(input.sessionID)
          // »Automatisch schützen«: the service holds the chat's own choice; a chat without one takes
          // the default of brain-setup's settings. An agent run and a mode the administrator fixed
          // stay as they are (auto: false).
          const fixed = Boolean(run) || piiModeFixed(options)
          const mode = fixed ? { auto: false } : { autoDefault: piiDefaultAuto(readDefaults()) }
          const ask = interactive && options.review !== false && !run
          let items = batch.items
          if (run && run.input) {
            // The form values are searched in full on their own; the rest of the task only for them.
            items = [{ text: run.input, mode: "full", source: "Eingabe" }, ...batch.items.map((item) =>
              item.source === "Eingabe" && item.mode === "full" ? { ...item, mode: "vault" }
                : run.known && item.mode === "fast" ? { ...item, mode: "vault" } : item)]
          } else if (run && run.known) {
            items = batch.items.map((item) => item.mode === "fast" ? { ...item, mode: "vault" } : item)
          }
          const skip = items.length - batch.items.length
          const keep = options.keepNames === false ? [] : await keepNames(input.sessionID,
            place ? place.directory : await chatDirectory(input.sessionID), batch.paths, items.map((item) => item.text))
          // Asked before anything is masked: the note is found as it was written.
          const told = options.modelNote === false || piiHasNote(input)
          let result = await vault.anonymize(sessionID, items, ask, options.confidential !== false, keep, mode)
          if (result.confidential && result.confidential.length) {
            if (onConfidential && onConfidential(input)) return
            throw new Confidential(piiConfidentialMessage(result.confidential, input.model, options))
          }
          if (result.review) {
            busy(false)
            await Promise.resolve(announce({ sessionID, reviewID: result.review.id, count: result.review.count })).catch(() => {})
            // Held until the user decided, no review screen took it, or the review timed out.
            for (;;) {
              const status = await vault.wait(result.review.id)
              if (status !== "waiting") break
            }
            busy(true)
            result = await vault.anonymize(sessionID, items, false, false, keep)
          }
          // A local chat's side requests (its title by the cloud's small model, beta 86) are masked
          // all the same, but no notice: the chat itself is never checked.
          if (result.auto && result.masked_new > 0 && chatLocal.get(input.sessionID) !== true) {
            await Promise.resolve(announceMasked({ sessionID, count: result.masked_new })).catch(() => {})
          }
          const texts = skip ? result.texts.slice(skip) : result.texts
          // Escaped values in earlier tool calls become their placeholders again, in their place;
          // for that the values of the placeholders found there are needed (piiRemask).
          const wanted = batch.tokens(texts)
          const values = wanted.length ? await vault.tokens(sessionID, wanted).catch(() => ({})) : {}
          const masked = batch.apply(texts, values)
          if (masked && !told && Array.isArray(input.system)) input.system.push({ type: "text", text: PII_MODEL_NOTE })
        } finally {
          busy(false)
        }
      })
    }

    // The folders are told to every model, also a local one: it writes files all the same.
    const check = protect(true)
    await ctx.session.hook("context", async (input) => {
      hookStarts.set(input, Date.now())
      tiefe.model(input)
      await check(input)
      // the task and what was read, as masked above (throws only for a task withheld)
      if (contentOn) await contentCheck.context(input)
      // Belege: the turn's sources as masked above are noted (nothing in the request changes)
      if (belegeOn) { await belDetail.prepare(input); void belege.remember(input) }
      if (sourcesNote) belSourceHint(input)
      if (confidentialNote && Array.isArray(input.system)) input.system.push({ type: "text", text: confidentialNote })
      if (sourcesNote && Array.isArray(input.system)) input.system.push({ type: "text", text: sourcesNote }, { type: "text", text: ABILITIES_NOTE })
      // Added after the check: the note is the plugin's own text and is not sent to the vault.
      if (folderOptions && folderOptions.note !== false && Array.isArray(input.system)) {
        const place = await folders(input.sessionID)
        if (place) {
          input.system.push({ type: "text", text: piiFoldersNote(shown(place.work), shown(place.out)) })
        }
      }
      if (shellNote && Array.isArray(input.system)) input.system.push({ type: "text", text: shellNote })
    })
    if (vault && entries && options.modelNote !== false) {
      try {
        await onPrompt(noteBefore)
      } catch {
        // An opencode without this hook: the note goes into the system text with the first placeholder.
      }
    }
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
          // The note names placeholders as examples: they are not values of this chat.
          carried.set(input.request, piiTokensIn((await input.request.clone().text()).split(PII_MODEL_NOTE).join("")))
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
      // the answer's values turned back: the PII button shows it as part of the check (operator, 2026-12-18)
      const sessionID = input.sessionID
      if (!stream) {
        secBusy(sessionID, "pii", true)
        try { input.response = new Response(piiRestoreBody(await response.text(), map), init) } finally { secBusy(sessionID, "pii", false) }
        return
      }
      let restoring = true
      const done = () => { if (restoring) { restoring = false; secBusy(sessionID, "pii", false) } }
      secBusy(sessionID, "pii", true)
      const rewriter = createPiiSseRewriter(map)
      const decoder = new TextDecoder()
      const encoder = new TextEncoder()
      const body = response.body.pipeThrough(new TransformStream({
        transform(chunk, controller) {
          const text = rewriter.push(decoder.decode(chunk, { stream: true }))
          if (text) controller.enqueue(encoder.encode(text))
        },
        flush(controller) {
          done()
          const text = rewriter.push(decoder.decode()) + rewriter.flush()
          if (text) controller.enqueue(encoder.encode(text))
        },
        cancel() { done() },
      }))
      input.response = new Response(body, init)
    })

    await ctx.tool.hook("execute.before", async (input) => {
      await tiefe.before(input)
      await beforeTool(input)
      // The shell command as it will run (placeholders turned back): noted for its release.
      mailPass.expect(input)
      // … and for the check of risky commands (befehle.js), which asks the router after this hook.
      shellCheck.remember(input)
    })
    const toldUnknown = new Set()   // chat + placeholder the model made up, said once
    async function beforeTool(input) {
      // Stored login data first: the model reads why it may not, before anything else happens.
      const locked = await lockCheck(input)
      if (locked) throw new Error(locked)
      try { officePlainPython(input) } catch {}
      // A tool that may add, move or delete files: the names are read again for the next request.
      if (!READ_ONLY_TOOLS.includes(String(input.tool || input.name || "").toLowerCase())) listed.clear()
      // A write tool outside the allowed folders is refused; the model reads why and where to.
      if (folderOptions && folderOptions.restrict !== false && PII_WRITE_TOOLS.includes(String(input.tool || input.name || "").toLowerCase())) {
        const file = piiToolPath(input.input)
        const place = file ? await folders(input.sessionID) : null
        // the folders the user added for this chat to write, and collections it may write (ordner.js)
        if (place && !place.allowed(file) && !(await ordnerLock.addedWritable(file, input.sessionID))) {
          secLocked(input, "ordner")
          throw new Error(`Not written: ${file} lies outside the folders for this chat. Helper files go into ${shown(place.work)}, results for the user into ${shown(place.out)}, project files into ${shown(place.directory)}.`)
        }
      }
      if (!vault) return
      // What the answer stream left: placeholders turned back here, each value escaped for its
      // place like in the stream (piiRestoreToolInput). Values the stream put in stay as they are.
      const args = piiClone(input.input)
      const only = piiTokensIn(typeof args === "string" ? args : JSON.stringify(args === undefined ? "" : args))
      if (!only.length) return
      let invented = ""
      await guarded(async () => {
        const map = await vault.tokens(await vaultSession(input.sessionID), only)
        const name = String(input.tool || input.name || "")
        if (typeof args === "string") input.input = piiRestoreText(args, map, false)
        else if (args && typeof args === "object" && !Array.isArray(args)) input.input = piiRestoreToolInput(name, args, map)
        else {
          piiStrings(args, (text, set) => { if (text.includes("[[")) set(piiRestoreText(text, map, false)) }, () => {})
          input.input = args
        }
        // A placeholder the model made up (mac-test, Beta 290: [[PERSON_4]] for an invented customer) would
        // stand in the user's file as it is. Said once per placeholder; written again on purpose it goes.
        if (!PII_WRITE_TOOLS.includes(name.toLowerCase()) || !input.input || typeof input.input !== "object") return
        const fresh = ["content", "newString", "new_string"].map((k) => input.input[k]).filter((v) => typeof v === "string").join("\n")
        const unknown = piiTokensIn(fresh).filter((token) => !Object.prototype.hasOwnProperty.call(map, token) && !toldUnknown.has(input.sessionID + token))
        if (!unknown.length) return
        for (const token of unknown) toldUnknown.add(input.sessionID + token)
        if (toldUnknown.size > 2000) toldUnknown.clear()
        invented = `Not written: ${unknown.join(", ")} ${unknown.length > 1 ? "are no placeholders" : "is no placeholder"} of this chat; it would stand in the file like that. Only placeholders you were given turn into values. Write an invented person or company as a plain name, then write the file again.`
      })
      if (invented) throw new Error(invented)
    }
    await mailPassHooks()
  },
}

export default plugin
