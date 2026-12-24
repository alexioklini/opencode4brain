// The folders of a chat (operator's decision 2026-12-17): the model's own tools work in the chat's
// folder, its helper and results folders and the folders the user added for this chat – nowhere
// else. Outside them nothing is read, searched or written; programs, skills and the system's own
// files stay readable (to run them), temporary folders writable.
// opencode 2.5.1 keeps its file tools to the working folder only when told (external_directory)
// and does not look at the shell at all except for `cd`/workdir (docs/ordner-regeln-messung.md);
// a link inside the folder that points out of it gets past both. So the plugin decides, for every
// tool: file tools by their path, shell commands and code mode by every path they name (also
// after `cd`, `~`, $HOME, %USERPROFILE%), each followed through links (realpath).
// The folders the user added are rules of the session ({external_directory, "<dir>/*", allow},
// read-only with {edit, "<dir>/*", deny}) – Brain Setup writes them from the folder button above
// the chat; the session's parents count (subagents). An agent that may work outside its folder
// »ohne Nachfrage« has {external_directory, "*", allow}: then nothing is checked here.
// The personal folder itself and a drive root are no working folder (the chat gets a folder of its
// own, Brain Setup 0.33.4): a chat there has only its helper and results folders and the list.
// A script that builds a path at run time can still get round it – the operating system is the
// wall, this is the agent's own rule.
// »Wissen« is never affected: the collections the chat uses (pages and sources, asked from
// wiki.py), the collections' own program wiki.py, and the runs that build knowledge (Brain Setup
// gives them {external_directory, "*", allow}).
// Plain script without imports or exports: build.mjs inlines it after zugang.js and konfig.js,
// whose helpers it uses.

const ORD_READ_TOOLS = ["read", "view", "glob", "grep", "list", "ls"]
const ORD_WRITE_TOOLS = ["write", "edit", "multiedit", "patch", "apply_patch"]
const ORD_SHELL_TOOLS = ["bash", "shell"]
const ORD_CODE_TOOLS = ["execute"]

/** Says which path and what the user can do; the model reads it as the last word. */
function ordRefusal(path, write) {
  return `Not allowed: ${path} lies outside the folders this chat may ${write ? "write to" : "use"}. ` +
    "Do not try another way (no other tool, program, link, copy or spelling). Tell the user; they can add the folder " +
    "for this chat with the folder button above the chat in Brain Agent, or start the chat in that folder."
}

/** The folders that are always readable (programs, the system's and opencode's own files) and writable (temporary). */
function ordFixed({ env, home, tmp, windows }) {
  const e = env || {}
  const h = String(home || "")
  const read = [
    `${e.XDG_CONFIG_HOME || h + "/.config"}/opencode`, h + "/.config/opencode",
    `${e.XDG_DATA_HOME || h + "/.local/share"}/opencode`, `${e.XDG_CACHE_HOME || h + "/.cache"}/opencode`,
    e.BRAIN_SETUP_HOME || h + "/.brain-setup",
    // brain-mail's results (a search writes them there, the model reads them back): whether the
    // chat may, says the mail lock (postfach.js: refused while the skill is off there) – win-test,
    // Beta 216: the folder lock refused them although the skill was on
    h + "/Library/Caches/opencode4brain/mail", `${e.XDG_CACHE_HOME || h + "/.cache"}/opencode4brain/mail`,
  ]
  const write = [tmp, "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty"]
  if (windows) {
    for (const name of ["APPDATA", "LOCALAPPDATA"]) if (e[name]) read.push(e[name] + "/opencode")
    if (e.LOCALAPPDATA) read.push(e.LOCALAPPDATA + "/Programs")
    read.push((e.LOCALAPPDATA || h + "/AppData/Local") + "/opencode4brain/mail")
    const root = (e.SystemDrive || "C:") + "/"
    read.push(e.SystemRoot || e.windir || root + "Windows", e.ProgramFiles || root + "Program Files",
      e["ProgramFiles(x86)"] || root + "Program Files (x86)", e.ProgramData || e.PROGRAMDATA || root + "ProgramData")
    if (e.TEMP) write.push(e.TEMP)
    if (e.TMP) write.push(e.TMP)
  } else {
    read.push("/usr", "/bin", "/sbin", "/opt", "/etc", "/private/etc", "/System", "/Library", "/Applications", "/dev", "/var/run", "/nix")
    write.push("/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp")
  }
  // what Brain Setup keeps about the chats (which files each made, the lists of a data protection
  // search): file names can carry people's names, and the model never reads another chat's list
  const brain = e.BRAIN_SETUP_HOME || h + "/.brain-setup"
  const closed = h || e.BRAIN_SETUP_HOME ? [brain + "/chats", brain + "/dsgvo"] : []
  return { read: read.filter(Boolean), write: write.filter(Boolean), closed }
}

/**
 * The places of one chat: {read, write} lists of zugSame folders (both spellings), or null when
 * nothing is checked (an agent allowed everywhere). place: the plugin's `folders()` result
 * ({directory, work, out, extra}); rules: the permission lists of the session and its parents.
 */
function ordPlaces({ place, rules, fixed, home, real }) {
  const lists = Array.isArray(rules) ? rules : []
  const added = new Map()   // folder -> writable
  const readOnly = new Set()
  const flat = new Set()     // folders without their subfolders: {external_directory, "<dir>/*/*", deny}
  for (const list of lists) {
    for (const rule of Array.isArray(list) ? list : []) {
      if (!rule || typeof rule !== "object") continue
      const resource = String(rule.resource || "")
      if (rule.action === "external_directory" && rule.effect === "allow") {
        if (resource === "*" || resource === "**") return null
        if (/[\\/]\*$/.test(resource)) added.set(resource.slice(0, -2), true)
      }
      if (rule.action === "external_directory" && rule.effect === "deny" && /[\\/]\*[\\/]\*$/.test(resource)) { flat.add(zugSame(resource.slice(0, -4))); continue }
      if (rule.action === "edit" && rule.effect === "deny" && /[\\/]\*$/.test(resource)) readOnly.add(zugSame(resource.slice(0, -2)))
    }
  }
  const norm = (dir) => zugSpellings(zugResolve(zugSame(real ? real(dir) : dir), ""))
  const write = []
  const read = []
  const directory = String((place && place.directory) || "")
  const homeDir = zugSame(home)
  const dirSame = zugResolve(zugSame(directory), "")
  const noProject = !directory || dirSame === homeDir || dirSame === "/" || /^[a-z]:\/?$/.test(dirSame)
  if (directory && !noProject) write.push(...norm(directory))
  for (const dir of [place && place.work, place && place.out, ...((place && place.extra) || [])]) if (dir) write.push(...norm(dir))
  // »Wissen«: the collections the chat uses – their pages (written where the collection may be
  // written) and the files they are made from (operator's decision 2026-12-17: the folder lock
  // has no effect on building and using knowledge)
  for (const dir of (place && place.wissen && place.wissen.write) || []) write.push(...norm(dir))
  for (const dir of (place && place.wissen && place.wissen.read) || []) read.push(...norm(dir))
  const readFlat = []
  const writeFlat = []
  for (const [dir] of added) {
    const ro = readOnly.has(zugSame(dir))
    if (flat.has(zugSame(dir))) (ro ? readFlat : writeFlat).push(...norm(dir))
    else (ro ? read : write).push(...norm(dir))
  }
  for (const dir of fixed.write) write.push(...norm(dir))
  for (const dir of fixed.read) read.push(...norm(dir))
  const closed = []
  for (const dir of fixed.closed || []) closed.push(...norm(dir))
  return { read: [...new Set([...read, ...write])], write: [...new Set(write)],
    readFlat: [...new Set([...readFlat, ...writeFlat])], writeFlat: [...new Set(writeFlat)], closed }
}

/**
 * The words of one command segment that may be paths, resolved against `base`. Unlike zugWords a
 * path in quotes stays one word with its spaces (»C:/Users/anna/Brain Agent/Chats/…« – every
 * chat's own folder has one); quoted code (`python3 -c "open('/x','w')"`) is cut further.
 */
// In code (the tool »execute«) a dotted name is mostly not a file: tools.tambas.tambas_query,
// JSON.stringify, QSYS2.SYSCOLUMNS, H000DTA.KDNR, M.MWWSZPWK (TAMBAS SQL in a code call, Bank
// feedback 22.12.2026: 60 of 123 calls refused, the model then spelled dots as fromCharCode(46)).
// There a word without a slash counts only with a file ending.
const ORD_FILE_END = /\.(txt|md|markdown|csv|tsv|json|jsonl|xml|html?|ya?ml|toml|ini|cfg|conf|log|sql|py|js|mjs|cjs|ts|sh|ps1|bat|cmd|docx?|xlsx?|xlsm|pptx?|pdf|rtf|odt|ods|odp|png|jpe?g|gif|svg|webp|zip|7z|tar|gz|tgz|eml|msg|ics|vcf|db|sqlite|parquet|env|key|pem)$/i

function ordWords(segment, base, vars, code) {
  const out = []
  const take = (raw) => {
    const word = zugExpand(zugSame(raw), vars)
    if (!word || word.startsWith("-") || /^[a-z]+:\/\//.test(word)) return
    if (code && !/[\/\\]/.test(word) && !/^~/.test(word) && word !== "." && word !== ".." && !ORD_FILE_END.test(word)) return
    if (word === "." || word === ".." || word.includes("/") || word.includes(".")) out.push(zugResolve(word, base))
  }
  const cut = (text) => { for (const raw of String(text).split(/[\s"'`;|&()<>=,]+/)) take(raw) }
  // a whole path in quotes: it may hold » (2)« or » (final)« – a bracket after a space, as Brain
  // Agent names a second attachment (win Beta 252) and a second chat of the same minute, also
  // with more path after it (»…/16.00.05 (2)/.opencode/work/…«, Bank 22.12.2026) – but no code like
  // open('…') (a bracket right after a name)
  const whole = (q) => /^(~|\/|[a-zA-Z]:[\\/]|\.{1,2}[\\/]|\$home\b|\$\{home\}|%userprofile%|\$env:)/i.test(q) &&
    !/['"`;|&<>]/.test(q) && !/[^\s(]\(|\)[^\s.)\/\\]/.test(q)
  // quoted code (`python -c "p = r'C:/…/Anhänge/x (2).csv'"`): its own quoted paths stay whole
  const inner = (code) => String(code).replace(/\br?'([^']*)'|\br?"([^"]*)"|(?<![\w])'([^']*)'/g, (all, a, b, c) => {
    const q = a !== undefined ? a : b !== undefined ? b : c
    if (q !== undefined && whole(q)) { take(q); return " " }
    return all
  })
  for (const match of String(segment || "").matchAll(/"([^"]*)"|'([^']*)'|([^\s"']+)/g)) {
    const quoted = match[1] !== undefined ? match[1] : match[2]
    if (quoted === undefined) cut(match[3])
    else if (whole(quoted)) take(quoted)
    else cut(inner(quoted))
  }
  return out
}

/**
 * Words with escaped blanks (»/Users/x/Brain\\ Agent/…«, as a shell takes them) as words in quotes: cut
 * at the blank, the chat's own folder »/users/x/brain« lay outside (mac-test, Beta 293). Only where
 * the blank goes on with a name: »a/\\ /etc« stays two words, as PowerShell reads it, and a word with
 * other backslashes (a Windows path) stays as it is.
 */
function ordEscapes(command) {
  const s = String(command || "")
  let out = "", i = 0
  while (i < s.length) {
    const c = s[i]
    if (c === '"' || c === "'") {
      let end = i + 1
      while (end < s.length && s[end] !== c) end += c === '"' && s[end] === "\\" ? 2 : 1
      out += s.slice(i, end + 1)
      i = end + 1
      continue
    }
    const word = /^(?:[^\s"'\\;|&()<>`$]|\\[ ()&'](?![/~]|\\[^ ()&']|[a-zA-Z]:))+/.exec(s.slice(i))
    if (word && word[0].includes("\\ ") && /[/]/.test(word[0]) && s[i + word[0].length] !== "\\" && !/['`]/.test(word[0].replace(/\\'/g, ""))) {
      const plain = word[0].replace(/\\([ ()&'])/g, "$1")
      out += /["$`]/.test(plain) ? word[0] : '"' + plain + '"'
      i += word[0].length
      continue
    }
    if (word) { out += word[0]; i += word[0].length; continue }
    out += c
    i++
  }
  return out
}

/** The targets of the redirections in a command segment, quoted ones with their spaces. */
function ordRedirects(segment) {
  const out = []
  for (const match of String(segment || "").matchAll(/(?:^|[^<>&=-])\d?>>?\s*(?!&)(?:"([^"]+)"|'([^']+)'|([^\s"';|&)<>]+))/g)) out.push(match[1] || match[2] || match[3])
  return out
}

/** `path` lies in one of `folders`, or directly in one of `flat` (not in a subfolder of it). */
function ordIn(path, folders, flat) {
  if (folders.some((folder) => zugInside(path, folder))) return true
  const parent = path.replace(/\/[^/]*$/, "")
  return (flat || []).some((folder) => path === folder || parent === folder)
}

/**
 * Why the model's own call may not run: it reaches outside the chat's folders (null when it may).
 * places: ordPlaces (null: everything allowed); base: the chat's folder; real(path) → the path
 * with links followed (as far as it exists); exists(path) → bool.
 */
function ordReason(tool, args, places, base, vars, real, exists) {
  if (!places || !args || typeof args !== "object") return null
  const name = String(tool || "").toLowerCase()
  const here = zugResolve(zugSame(base), "")
  const known = vars || {}
  const full = (word, from) => zugResolve(zugExpand(zugSame(word), known), from || here)
  // A word is a path when the first folder of it exists (`/api/v1` in a grep pattern is none).
  const isPath = (path) => {
    const parts = path.split("/").filter(Boolean)
    const first = /^[a-z]:$/.test(parts[0] || "") ? parts.slice(0, 2) : parts.slice(0, 1)
    const head = (/^[a-z]:$/.test(first[0] || "") ? "" : "/") + first.join("/")
    return first.length > 0 && exists(head)
  }
  const followed = (path) => zugResolve(zugSame(real(path)), "")
  const may = (path, write) => {
    const target = followed(path)
    if ((places.closed || []).some((folder) => zugInside(target, folder) || zugInside(path, folder))) return false
    const folders = write ? places.write : places.read
    const flatOnes = write ? places.writeFlat : places.readFlat
    return ordIn(target, folders, flatOnes) || (!write && ordIn(path, places.read) && ordIn(target, places.read))
  }
  const refuse = (path, write) => ordRefusal(path, write)
  if (ORD_READ_TOOLS.includes(name) || ORD_WRITE_TOOLS.includes(name)) {
    const write = ORD_WRITE_TOOLS.includes(name)
    const paths = []
    for (const [key, value] of Object.entries(args)) {
      if (typeof value === "string" && /^(filepath|file_path|path|file|directory|dir)$/i.test(key) && value.trim()) paths.push(value.trim())
      if (typeof value === "string" && write) {
        for (const match of value.matchAll(/^\*\*\*\s+(?:add|update|delete)\s+file:\s*(.+)$|^\*\*\*\s+move\s+to:\s*(.+)$/gim)) paths.push((match[1] || match[2]).trim())
      }
    }
    // a glob pattern that leaves the folder: `../x/*`, `/Users/x/**`
    if (name === "glob" && typeof args.pattern === "string" && /^(\/|~|[a-zA-Z]:|\.\.)/.test(args.pattern.trim())) paths.push(args.pattern.trim().replace(/[*?[{].*$/, "") || "/")
    for (const given of paths) {
      const path = full(given, typeof args.path === "string" && given !== args.path ? full(args.path) : here)
      if (!may(path, write)) return refuse(given, write)
    }
    return null
  }
  const code = ORD_CODE_TOOLS.includes(name)
  if (!ORD_SHELL_TOOLS.includes(name) && !code) return null
  const command = code ? String(args.code || "") : ordEscapes(args.command)
  const start = args.workdir ? full(args.workdir) : here
  if (args.workdir && !may(start, false)) return refuse(args.workdir, false)
  let at = start
  for (const segment of konfSegments(command)) {
    const cdMatch = /^\s*(?:cd|pushd|set-location|sl)\s+(?:"([^"]+)"|'([^']+)'|([^"'\s;|&]+))/i.exec(segment)
    const cd = cdMatch ? [cdMatch[0], cdMatch[1] || cdMatch[2] || cdMatch[3]] : null
    // »Wissen«: the collections' own program builds and reads them wherever they lie
    if (/(^|[\\/\s"'])wiki(_cmd)?\.py(["'\s]|$)/i.test(segment)) { if (cd) at = full(cd[1], at); continue }
    const words = ordWords(segment, at, known, code).filter(isPath)
    for (const path of words) if (!may(path, false)) return refuse(path, false)
    if (!code) {
      const { name: program, rest } = konfProgram(segment)
      const writes = KONF_WRITERS.test(program) || (/^(sed|perl|ruby)$/i.test(program) && KONF_INPLACE.test(rest.join(" ")))
      if (writes) for (const path of words) if (!may(path, true)) return refuse(path, true)
      for (const target of ordRedirects(segment)) {
        const path = full(target, at)
        if (isPath(path) && !may(path, true)) return refuse(target, true)
      }
    } else if (KONF_CODE_WRITES.test(segment)) {
      for (const path of words) if (!may(path, true)) return refuse(path, true)
    }
    if (cd) at = full(cd[1], at)
  }
  return null
}

/**
 * The lock as the server half uses it. deps: {fs, env, home, tmp, windows, folders(sessionID),
 * rules(sessionID), directory(sessionID)}. check(tool, args, sessionID) → refusal or null.
 */
function createOrdnerLock(deps) {
  const { fs } = deps
  const fixed = deps.fixed || ordFixed({ env: deps.env, home: deps.home, tmp: deps.tmp, windows: deps.windows })
  const vars = zugVariables(deps.env || {}, deps.home)
  // links followed as far as the path exists; the rest as written
  const real = (path) => {
    let head = String(path)
    let tail = ""
    for (let i = 0; i < 64 && head; i++) {
      try {
        const found = fs.realpathSync.native ? fs.realpathSync.native(head) : fs.realpathSync(head)
        return tail ? found.replace(/[\\/]+$/, "") + "/" + tail : found
      } catch {
        const cut = head.replace(/[\\/]+$/, "").lastIndexOf("/")
        if (cut <= 0) return path
        tail = head.slice(cut + 1).replace(/[\\/]+$/, "") + (tail ? "/" + tail : "")
        head = head.slice(0, cut) || "/"
      }
    }
    return path
  }
  const exists = (path) => { try { return fs.existsSync(path) } catch { return false } }
  return {
    async check(tool, args, sessionID) {
      const name = String(tool || "").toLowerCase()
      if (![...ORD_READ_TOOLS, ...ORD_WRITE_TOOLS, ...ORD_SHELL_TOOLS, ...ORD_CODE_TOOLS].includes(name)) return null
      const place = await deps.folders(sessionID)
      if (!place) return null
      let rules = []
      try { rules = await deps.rules(sessionID) } catch {}
      const places = ordPlaces({ place, rules, fixed, home: deps.home, real })
      return ordReason(name, args, places, place.directory || deps.home, vars, real, exists)
    },
    /** `file` lies in a folder the user added for this chat to write, or in a collection it may write. */
    async addedWritable(file, sessionID) {
      const place = await deps.folders(sessionID)
      if (!place || !file) return false
      let rules = []
      try { rules = await deps.rules(sessionID) } catch {}
      const places = ordPlaces({ place: { wissen: place.wissen }, rules, fixed: { read: [], write: [] }, home: deps.home, real })
      if (!places) return false
      const target = zugResolve(zugSame(real(String(file))), zugSame(place.directory || deps.home))
      return ordIn(target, places.write, places.writeFlat)
    },
  }
}

// ---- What the model is told when the folders change (operator, 2026-12-19) -----------------------
// win-test, Beta 222: a folder switched off, a write refused (right), the folder switched on again –
// and Rhapsody did not try again, it went by the refusal earlier in the chat. Now the model gets a
// short German note with the next message of that chat whenever its releases changed: a folder
// added, no longer released (»Nicht mehr freigeben« or »Verwenden« off), released again, read-only ↔
// read-write, with ↔ without subfolders, or another working folder (»Als Arbeitsordner
// verwenden«). The source is what the folder lock itself goes by – the rules of the chat's session
// and its folder – compared with what the model was last told, kept in the chat's note
// (~/.brain-setup/chats/<chat>.json, key `freigaben`): so it holds however the change was made.
// The first message of a chat brings no note (it only sets what was told), nor does a message
// with nothing changed. The note is the session entry `ordner` (ctx.session.instructions.entry, as
// for »Wissen«): set while the chat has messages, opencode appends it to the conversation as a
// <system-update> once – the beginning of the request stays as it was (prompt cache), the chat view
// does not show it as the user's message. Not for subagents and runs nobody watches.

const ORD_NOTE_KEY = "ordner"
const ORD_NOTE_HEAD = "Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: "
const ORD_NOTE_AGAIN = "Frühere Ablehnungen für diese Ordner gelten nicht mehr."
const ORD_GONE_MAX = 100

/** The folders the user added for the chat, from its session's rules: [{pfad, schreiben, ohneUnterordner}]; null when it may work everywhere. */
function ordReleases(rules) {
  const allowed = new Map()
  const readOnly = new Set()
  const flat = new Set()
  for (const rule of Array.isArray(rules) ? rules : []) {
    if (!rule || typeof rule !== "object") continue
    const resource = String(rule.resource || "")
    if (rule.action === "external_directory" && rule.effect === "allow" && (resource === "*" || resource === "**")) return null
    if (!/[\\/]\*$/.test(resource) || resource.length < 3) continue
    if (rule.action === "external_directory" && rule.effect === "deny" && /[\\/]\*[\\/]\*$/.test(resource)) { flat.add(resource.slice(0, -4)); continue }
    const dir = resource.slice(0, -2)
    if (rule.action === "external_directory" && rule.effect === "allow") allowed.set(dir, true)
    if (rule.action === "edit" && rule.effect === "deny") readOnly.add(dir)
  }
  return [...allowed.keys()].sort((a, b) => (a.toLowerCase() < b.toLowerCase() ? -1 : 1))
    .map((dir) => ({ pfad: dir, schreiben: !readOnly.has(dir), ohneUnterordner: flat.has(dir) }))
}

/** The state of a chat's releases: {arbeitsordner, ordner}; null when it may work everywhere. */
function ordState(directory, rules) {
  const ordner = ordReleases(rules)
  return ordner && { arbeitsordner: String(directory || ""), ordner }
}

/**
 * What changed between `before` (what the model was last told) and `after` (ordState): {text, state}
 * – text "" when nothing did; state is `after` with the folders released before and no longer
 * (`frueher`: »wieder freigegeben« when one comes back). opts: {nocase, shown(path), umzug} –
 * umzug: what Brain Setup did with the chat's files when it moved to this working folder
 * (setup/chat_umzug.go: {ordner, von, mitgenommen, ergebnisse, arbeit, liegen}), told with it.
 */
function ordChangeNote(before, after, opts) {
  const o = opts || {}
  const key = (p) => { const k = String(p || "").replace(/\\/g, "/").replace(/\/+$/, ""); return o.nocase ? k.toLowerCase() : k }
  const shown = o.shown || ((p) => String(p))
  const rights = (f) => (f.schreiben ? "lesen und schreiben" : "nur lesen") + (f.ohneUnterordner ? ", ohne Unterordner" : "")
  const old = new Map(((before && before.ordner) || []).map((f) => [key(f.pfad), f]))
  const now = new Map(((after && after.ordner) || []).map((f) => [key(f.pfad), f]))
  const gone = new Set(((before && before.frueher) || []).map(key))
  const said = []
  let more = false
  if (after.arbeitsordner && key(after.arbeitsordner) !== key(before && before.arbeitsordner)) {
    said.push("Der Arbeitsordner ist jetzt " + shown(after.arbeitsordner) + ".")
    more = true
    const move = o.umzug
    if (move && typeof move === "object" && key(move.ordner) === key(after.arbeitsordner)) {
      if (move.ergebnisse) said.push("Die bisherigen Ergebnisse dieses Chats liegen jetzt in " + shown(move.ergebnisse) + ".")
      if (move.arbeit) said.push("Seine Arbeitsdateien liegen jetzt in " + shown(move.arbeit) + ".")
      if (move.liegen) said.push("Die bisherigen Dateien dieses Chats liegen weiter in " + shown(move.liegen) + " (nur lesen).")
    }
  }
  for (const [k, f] of now) {
    const had = old.get(k)
    if (!had) {
      said.push(shown(f.pfad) + " ist jetzt " + (gone.has(k) ? "wieder " : "") + "freigegeben (" + rights(f) + ").")
      more = true
    } else if (Boolean(had.schreiben) !== Boolean(f.schreiben) || Boolean(had.ohneUnterordner) !== Boolean(f.ohneUnterordner)) {
      said.push(shown(f.pfad) + " ist jetzt freigegeben (" + rights(f) + (had.ohneUnterordner && !f.ohneUnterordner ? ", mit Unterordnern" : "") + ").")
      if ((f.schreiben && !had.schreiben) || (had.ohneUnterordner && !f.ohneUnterordner)) more = true
    }
  }
  for (const [k, f] of old) {
    if (!now.has(k)) { said.push(shown(f.pfad) + " ist jetzt nicht mehr freigegeben."); gone.add(k) }
  }
  for (const k of now.keys()) gone.delete(k)
  const state = { arbeitsordner: after.arbeitsordner, ordner: after.ordner, frueher: [...gone].slice(-ORD_GONE_MAX) }
  if (!said.length) return { text: "", state }
  return { text: ORD_NOTE_HEAD + said.join(" ") + (more ? " " + ORD_NOTE_AGAIN : ""), state }
}

/**
 * The note as the server half uses it. deps: {session(sessionID) → opencode's session, entries
 * (ctx.session.instructions.entry), store: {read(sessionID) → state|null, write(sessionID, state)},
 * nocase, shown(path)}. prompt(input) runs before each message of the user enters the chat.
 */
function createOrdnerHinweis(deps) {
  const queues = new Map()
  async function step(sessionID) {
    const session = await deps.session(sessionID)
    if (!session) return
    if (session.parentID || (session.parent && session.parent.id)) return
    if (session.metadata && session.metadata.unattended === true) return
    const directory = (session.location && session.location.directory) || session.directory || ""
    const now = ordState(directory, session.permissions)
    if (!now) return
    const before = deps.store.read(sessionID)
    // the first message: the model learns the folders the usual way, nothing to tell yet
    if (!before || typeof before !== "object") { deps.store.write(sessionID, { ...now, frueher: [] }); return }
    const umzug = deps.store.umzug ? deps.store.umzug(sessionID) : null
    const { text, state } = ordChangeNote(before, now, { nocase: deps.nocase, shown: deps.shown, umzug })
    if (!text) return
    // the same words as the last note would not reach the model (opencode appends only a change)
    const list = await deps.entries.list({ sessionID })
    const have = (Array.isArray(list) ? list : []).find((item) => item && item.key === ORD_NOTE_KEY)
    const value = have && have.value === text ? text + " (erneut)" : text
    await deps.entries.put({ sessionID, key: ORD_NOTE_KEY, value })
    deps.store.write(sessionID, state)
    // told once; a move to another folder than the one now is no longer true either
    if (umzug && deps.store.umzugDone) deps.store.umzugDone(sessionID)
  }
  return {
    prompt(input) {
      const sessionID = input && input.sessionID
      if (!sessionID) return Promise.resolve()
      const id = String(sessionID)
      const next = (queues.get(id) || Promise.resolve()).then(() => step(id)).catch(() => {})
      if (queues.size > 500) queues.clear()
      queues.set(id, next)
      return next
    },
  }
}
