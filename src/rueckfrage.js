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
