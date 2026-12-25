// Fewer questions before deleting and moving (docs/plan-rueckfragen.md, stage 1; plugin 0.27.0).
// The agent Chat asks before shell commands that delete or move (manifest `permission.bash`, beta
// 166). opencode calls `permission` `evaluate` of the plugins before every question, with the line
// already cut into its commands. Here such a question becomes »allow« when nothing can be lost:
//   - every path lies where the model's own things lie: <chat>/.opencode (work folder, text versions
//     of Office files), the system's temp folder, brain-mail's results;
//   - the file or folder came into being after the chat began (made by the chat – also a file the
//     user saved meanwhile counts, the price of not keeping a list);
//   - `rmdir` of an empty folder;
//   - a move whose target does not exist yet (the content stays, only its place changes);
//   - everything else that would be deleted or overwritten is first copied into the Brain
//     wastebasket ~/.brain-setup/papierkorb/<date>/<time>-<n>/ (liste.json: from where, when,
//     which chat, which command) – up to 500 MB and 5000 files per command, kept 30 days.
// The question stays for what cannot be worked out: a line opencode could not take apart, a `cd` in
// it, a variable, a pattern over several folders, more than the limits, `find -delete`, `git clean`.
// Uses the path helpers of zugang.js and progName of programme.js (inlined before this file).

const RUE_DELETE = /^(rm|rmdir|unlink|del|erase|rd|remove-item|ri)$/
const RUE_MOVE = /^(mv|move|move-item|mi)$/
const RUE_RMDIR = /^(rmdir|rd)$/
const RUE_CHANGE_DIR = /^(cd|pushd|popd|set-location|sl|chdir)$/
const RUE_MAX_BYTES = 500 * 1024 * 1024
const RUE_MAX_FILES = 5000
const RUE_KEEP_DAYS = 30
const RUE_BIN = "papierkorb"
// PowerShell parameters that take a value which is no path to delete or move
const RUE_PS_VALUE = /^-(filter|include|exclude|credential|stream)$/i

/**
 * One command as opencode passes it: its kind and its paths, resolved (zugSame form).
 * { kind: "other" } – neither deletes nor moves; { kind: "no" } – cannot be worked out;
 * { kind: "delete", paths, recursive, rmdir } / { kind: "move", sources, target }.
 */
function rueParse(command, directory, vars) {
  const text = String(command || "")
  const words = [...text.matchAll(/"([^"]*)"|'([^']*)'|(\S+)/g)].map((m) => m[1] ?? m[2] ?? m[3])
  if (!words.length) return { kind: "other" }
  const name = progName(words[0])
  if (RUE_CHANGE_DIR.test(name)) return { kind: "no" }
  const deletes = RUE_DELETE.test(name)
  const moves = RUE_MOVE.test(name)
  if (!deletes && !moves) return /(^|\s)-delete\b|\bgit\s+clean\b/i.test(text) ? { kind: "no" } : { kind: "other" }
  const here = zugSame(directory)
  if (!/^([a-z]:)?\//.test(here)) return { kind: "no" }
  let recursive = false
  let target = null
  const paths = []
  for (let i = 1; i < words.length; i++) {
    const word = words[i]
    if (/^--?$/.test(word)) continue
    if (/^-/.test(word)) {
      if (/^-[a-z]*r|^--recursive$|^-recurse$/i.test(word)) recursive = true
      if (/^-(destination|dest)$/i.test(word)) { target = words[++i]; continue }
      if (RUE_PS_VALUE.test(word)) { i++; continue }
      continue
    }
    if (/^\/[a-z]{1,2}$/i.test(word)) { if (/^\/s$/i.test(word)) recursive = true; continue }  // cmd's /q /s /f
    if (/,/.test(word)) return { kind: "no" }
    paths.push(word)
  }
  if (target !== null) paths.push(target)
  const resolved = []
  for (const word of paths) {
    const expanded = zugExpand(zugSame(word), vars || {})
    if (/[`$%]|^~[^/]/.test(expanded)) return { kind: "no" }
    resolved.push(zugResolve(expanded, here))
  }
  if (deletes) return resolved.length ? { kind: "delete", paths: resolved, recursive, rmdir: RUE_RMDIR.test(name) } : { kind: "no" }
  if (resolved.length < 2) return { kind: "no" }
  return { kind: "move", sources: resolved.slice(0, -1), target: resolved[resolved.length - 1] }
}

/** A zugSame path as the file system takes it (`c:/x`, `/c/x` on Windows). */
function rueNative(path, windows) {
  if (!windows) return path
  const bash = /^\/([a-z])\/(.*)$/.exec(path)
  return bash ? `${bash[1]}:/${bash[2]}` : path
}

/** The files a path with `*`/`?` names – only in its last part; null when it cannot be worked out. */
function rueExpand(path, fs, windows) {
  if (!/[*?[]/.test(path)) return [path]
  const cut = path.lastIndexOf("/")
  const folder = path.slice(0, cut) || "/"
  const pattern = path.slice(cut + 1)
  if (/[*?[]/.test(folder) || /\[/.test(pattern)) return null
  const glob = zugGlob(pattern)
  if (!glob) return null
  let names
  try { names = fs.readdirSync(rueNative(folder, windows)) } catch { return [] }
  return names.filter((one) => glob.test(one.toLowerCase())).map((one) => (folder === "/" ? "" : folder) + "/" + one.toLowerCase())
}

/** Size and count of what lies at a path (a folder through all of it); stops past the limits. */
function rueMeasure(path, fs, windows, sum) {
  const total = sum || { bytes: 0, files: 0 }
  if (total.bytes > RUE_MAX_BYTES || total.files > RUE_MAX_FILES) return total
  let stat
  try { stat = fs.lstatSync(rueNative(path, windows)) } catch { return total }
  if (stat.isDirectory()) {
    let names = []
    try { names = fs.readdirSync(rueNative(path, windows)) } catch {}
    for (const name of names) rueMeasure(path + "/" + name.toLowerCase(), fs, windows, total)
  } else {
    total.files += 1
    total.bytes += stat.size
  }
  return total
}

/**
 * The decision for opencode's question on a shell line: null (the question stays) or
 * { backup: [paths] } – allow, after copying these paths into the wastebasket.
 * `o`: { directory, vars, fs, windows, places: [zugSame folders of the model's own], since: ms }.
 */
function rueDecide(input, o) {
  if (!input || input.action !== "shell" || input.effect !== "ask") return null
  if (input.metadata && typeof input.metadata.reason === "string") return null
  const resources = Array.isArray(input.resources) ? input.resources : []
  const { directory, vars, fs, windows } = o || {}
  if (!resources.length || !directory || !fs) return null
  const here = zugSame(directory)
  const places = [here + "/.opencode", ...((o.places || []).map(zugSame))].filter(Boolean)
  const since = Number(o.since) || 0
  const exists = (path) => { try { fs.lstatSync(rueNative(path, windows)); return true } catch { return false } }
  const own = (path) => places.some((place) => zugInside(path, place) && path !== place)
  // made in this chat: the thing itself came into being after the chat began
  const made = (path) => {
    if (!since) return false
    try {
      const stat = fs.lstatSync(rueNative(path, windows))
      const born = stat.birthtimeMs > 0 ? stat.birthtimeMs : stat.ctimeMs
      return born >= since
    } catch { return false }
  }
  const empty = (path) => {
    try { return fs.lstatSync(rueNative(path, windows)).isDirectory() && fs.readdirSync(rueNative(path, windows)).length === 0 } catch { return false }
  }
  const backup = []
  let relevant = false
  for (const resource of resources) {
    const parsed = rueParse(resource, directory, vars)
    if (parsed.kind === "other") continue
    if (parsed.kind === "no") return null
    relevant = true
    if (parsed.kind === "delete") {
      for (const pattern of parsed.paths) {
        const files = rueExpand(pattern, fs, windows)
        if (files === null) return null
        for (const path of files) {
          if (own(path) || !exists(path) || made(path) || (parsed.rmdir && empty(path))) continue
          backup.push(path)
        }
      }
    } else {
      const sources = []
      for (const pattern of parsed.sources) {
        const files = rueExpand(pattern, fs, windows)
        if (files === null) return null
        sources.push(...files)
      }
      let folder = false
      try { folder = fs.statSync(rueNative(parsed.target, windows)).isDirectory() } catch {}
      if (sources.length > 1 && !folder) return null
      for (const source of sources) {
        const landing = folder ? parsed.target + "/" + source.split("/").pop() : parsed.target
        // what would be overwritten is lost: the source content itself goes on living at the target
        if (exists(landing) && !own(landing) && !made(landing)) backup.push(landing)
      }
    }
  }
  if (!relevant) return null
  const unique = [...new Set(backup)]
  if (unique.length) {
    const size = { bytes: 0, files: 0 }
    for (const path of unique) rueMeasure(path, fs, windows, size)
    if (size.bytes > RUE_MAX_BYTES || size.files > RUE_MAX_FILES) return null
  }
  return { backup: unique }
}

/** A lower-case path (zugSame) in the spelling the file system keeps, part by part. */
function rueRealCase(path, fs, windows) {
  const native = rueNative(path, windows)
  const drive = /^[a-z]:/i.exec(native)
  let out = drive ? drive[0].toUpperCase() : ""
  for (const part of native.slice(out.length).split("/").filter(Boolean)) {
    let names = []
    try { names = fs.readdirSync(out + "/" ) } catch {}
    const found = names.find((name) => name.toLowerCase() === part.toLowerCase())
    out += "/" + (found || part)
  }
  return out || native
}

/**
 * Copies `paths` into the wastebasket below `root` (~/.brain-setup/papierkorb) and notes them in
 * liste.json. Returns the folder, or null when a copy failed (then the question stays).
 */
function rueKeep(paths, o) {
  const { fs, root, windows, now, sessionID, command } = o
  if (!paths.length) return ""
  const when = new Date(now || Date.now())
  const pad = (n) => String(n).padStart(2, "0")
  const day = `${when.getFullYear()}-${pad(when.getMonth() + 1)}-${pad(when.getDate())}`
  const time = `${pad(when.getHours())}${pad(when.getMinutes())}${pad(when.getSeconds())}`
  let folder = ""
  for (let n = 1; n < 1000; n++) {
    folder = `${root}/${day}/${time}-${n}`
    try { fs.mkdirSync(folder, { recursive: false }); break } catch (error) {
      if (error && error.code === "ENOENT") { fs.mkdirSync(`${root}/${day}`, { recursive: true }); n--; continue }
      if (!error || error.code !== "EEXIST") return null
    }
  }
  const list = []
  try {
    paths.forEach((path, i) => {
      const from = rueRealCase(path, fs, windows)
      const name = String(i + 1) + "-" + from.split("/").pop()
      fs.cpSync(from, `${folder}/${name}`, { recursive: true, preserveTimestamps: true })
      list.push({ datei: name, ort: from })
    })
    fs.writeFileSync(`${folder}/liste.json`, JSON.stringify({ zeit: when.toISOString(), chat: sessionID || "", befehl: String(command || ""), dateien: list }, null, 2))
    return folder
  } catch {
    try { fs.rmSync(folder, { recursive: true, force: true }) } catch {}
    return null
  }
}

/** Day folders of the wastebasket older than RUE_KEEP_DAYS go. */
function rueTidy(fs, root, now) {
  const limit = (now || Date.now()) - RUE_KEEP_DAYS * 24 * 3600 * 1000
  let names = []
  try { names = fs.readdirSync(root) } catch { return }
  for (const name of names) {
    const day = /^(\d{4})-(\d{2})-(\d{2})$/.exec(name)
    if (day && new Date(Number(day[1]), Number(day[2]) - 1, Number(day[3])).getTime() < limit) {
      try { fs.rmSync(`${root}/${name}`, { recursive: true, force: true }) } catch {}
    }
  }
}

// ---- copying over a file that is there (operator, 2026-12-25) ----------------------------------
// `cp neu.xlsx Vorlage.xlsx` replaced the user's file without a word (mac-test, Beta 303). befehle.js
// asks before; rueOverwrites names the files. What cannot be worked out (an unknown variable) counts
// as nothing: the copy runs as it always did.
const RUE_COPY = /^(cp|copy|copy-item|cpi)$/
const RUE_NESTED = /^(bash|sh|zsh|powershell|pwsh|cmd)$/
const RUE_COPY_MAX = 2000

/** The commands of a line as lists of words: quotes, `\ `, line breaks, variables set in the line itself. */
function rueCommands(text, windows) {
  const s = String(text || "")
  const set = {}
  const out = []
  let words = [], word = "", has = false, quote = ""
  const end = () => { if (has) words.push(word); word = ""; has = false }
  const close = () => {
    end()
    while (words.length && /^[a-z_]\w*=/i.test(words[0])) {
      const cut = words[0].indexOf("=")
      set[words[0].slice(0, cut)] = words[0].slice(cut + 1)
      words.shift()
    }
    if (words.length) out.push(words)
    words = []
  }
  for (let i = 0; i < s.length; i++) {
    const c = s[i], next = s[i + 1]
    if (quote && c === quote) { quote = ""; continue }
    if (quote === "'") { word += c; continue }
    if (c === "\\" && next !== undefined) {
      if (next === "\n") { i++; continue }
      if (quote ? '"\\$`'.includes(next) : !(windows && /[\w.]/.test(next))) { word += next; has = true; i++; continue }
    }
    if (c === "$") {
      const name = /^\$(?:\{(\w+)\}|(\w+))/.exec(s.slice(i))
      const key = name && (name[1] || name[2])
      if (key && Object.hasOwn(set, key)) { word += set[key]; has = true; i += name[0].length - 1; continue }
    }
    if (quote) { word += c; continue }
    if (c === "'" || c === '"') { quote = c; has = true; continue }
    if (/[;\n\r|&()]/.test(c)) { close(); continue }
    if (c === " " || c === "\t") { end(); continue }
    word += c
    has = true
  }
  close()
  return out
}

/** The same content already: then nothing is lost. */
function rueSameFile(a, b, fs, windows) {
  try {
    const one = fs.statSync(rueNative(a, windows)), two = fs.statSync(rueNative(b, windows))
    if (one.ino && one.ino === two.ino && one.dev === two.dev) return true
    if (one.size !== two.size || one.size > 50 * 1024 * 1024) return false
    return fs.readFileSync(rueNative(a, windows)).equals(fs.readFileSync(rueNative(b, windows)))
  } catch { return false }
}

/**
 * The files (zugSame form) the copy commands of `command` would replace: there before the chat, not
 * among the model's own things. `o`: as for rueDecide.
 */
function rueOverwrites(command, o, depth) {
  const { directory, vars, fs, windows } = o || {}
  if (!directory || !fs || !/\b(cp|copy|copy-item|cpi)\b/i.test(String(command || ""))) return []
  let here = zugSame(directory)
  const places = [zugSame(o.root || directory) + "/.opencode", ...((o.places || []).map(zugSame))]
  const since = Number(o.since) || 0
  const stat = (path) => { try { return fs.statSync(rueNative(path, windows)) } catch { return null } }
  const found = new Set()
  let steps = 0
  const landing = (source, target) => {
    if (++steps > RUE_COPY_MAX || source === target) return
    const there = stat(target)
    if (!there) return
    const from = stat(source)
    if (from && from.isDirectory()) {
      let names = []
      try { names = fs.readdirSync(rueNative(source, windows)) } catch {}
      for (const name of names) landing(source + "/" + name.toLowerCase(), target + "/" + name.toLowerCase())
      return
    }
    if (!there.isFile() || places.some((place) => zugInside(target, place))) return
    const born = there.birthtimeMs > 0 ? there.birthtimeMs : there.ctimeMs
    if (since && born >= since) return
    if (!rueSameFile(source, target, fs, windows)) found.add(target)
  }
  const resolve = (word) => {
    const expanded = zugExpand(zugSame(word), vars || {})
    return !expanded && word !== "/" || /[`$%]|^~[^/]/.test(expanded) ? null : zugResolve(expanded, here)
  }
  for (const words of rueCommands(command, windows)) {
    const name = progName(words[0])
    if (RUE_CHANGE_DIR.test(name)) {
      const to = words.slice(1).find((one) => !/^-/.test(one))
      here = to && /^(cd|set-location|sl|chdir)$/.test(name) ? resolve(to) : null
      if (!here) break
      continue
    }
    if (RUE_NESTED.test(name) && !(depth > 1)) {
      const at = words.findIndex((one, i) => i > 0 && /^(-[a-z]*c|-command|\/{1,2}c)$/i.test(one))
      const inner = at < 0 ? "" : /^(bash|sh|zsh)$/.test(name) ? words[at + 1] : words.slice(at + 1).join(" ")
      for (const one of rueOverwrites(inner, { ...o, directory: here, root: o.root || directory }, (depth || 0) + 1)) found.add(one)
      continue
    }
    if (!RUE_COPY.test(name)) continue
    let target = null, skip = false
    const given = []
    for (let i = 1; i < words.length; i++) {
      const word = words[i]
      if (/^\d*[<>]/.test(word)) { if (/^\d*[<>]+$/.test(word)) i++; continue }
      if (/^(-n|--no-clobber|-[a-z]*n[a-z]*)$/.test(word) && name === "cp") { skip = true; break }
      if (/^(-t|--target-directory|-destination|-dest)$/i.test(word)) { target = words[++i]; continue }
      if (/^--target-directory=/.test(word)) { target = word.slice(word.indexOf("=") + 1); continue }
      if (RUE_PS_VALUE.test(word)) { i++; continue }
      if (/^-/.test(word) || (name === "copy" && /^\/{1,2}-?[a-z]$/i.test(word))) continue
      given.push(word)
    }
    if (skip) continue
    if (target === null) target = given.pop()
    const to = target && given.length ? resolve(target) : null
    if (!to) continue
    const there = stat(to)
    const folder = Boolean(there && there.isDirectory())
    for (const word of given) {
      const source = resolve(word)
      const files = source === null ? null : rueExpand(source, fs, windows)
      if (files === null) {
        // the source is unknown, the file it lands on is not
        if (!folder) landing("", to)
        continue
      }
      // `cp -r a/ b` on macOS and `a/.` anywhere: what is in the folder, not the folder itself
      const inside = /[\\/]\.$/.test(word) || (!windows && /\/$/.test(word))
      for (const file of files) landing(file, folder && !(inside && (stat(file) || { isDirectory() {} }).isDirectory()) ? to + "/" + file.split("/").pop() : to)
    }
  }
  return [...found]
}

/** The sentence of the question. */
function rueOverwriteMessage(paths, fs, windows) {
  const names = paths.slice(0, 3).map((path) => "»" + rueRealCase(path, fs, windows).split("/").pop() + "«")
  if (paths.length === 1) return `Brain Agent möchte die vorhandene Datei ${names[0]} überschreiben.`
  const more = paths.length - names.length
  const list = more ? names.join(", ") + " und " + more + " weitere" : names.slice(0, -1).join(", ") + " und " + names[names.length - 1]
  return `Brain Agent möchte ${paths.length} vorhandene Dateien überschreiben: ${list}.`
}
