// Stored login data is never read by the agent's own tools: the files brain-setup keeps for
// connectors (<config>/konnektor-zugang/…) and skills (<config>/skill-zugang/<skill>.env), the keys
// opencode.json names with {file:…} (llmrouter.key, nutzer.key – not the addresses, *.url), every
// *.key beside it (brain-mail.key, the secret of brain-mail's release, also before it is made), opencode's own store of sign-ins (opencode.db, auth.json, mcp-auth.json) and the
// passwords of the local services (service.json of opencode, app.json of brain-setup).
// Only the model's tool calls are checked (`tool` `execute.before`): a skill's script reads its own
// file as a process and is never stopped, opencode puts {file:…} into a connector's headers itself.
// Beta 113, mac-test: Rhapsody 4.1 ran `curl http://wpbsvr09:8790/mcp -H "X-Tambas-User: $(cat …
// /konnektor-zugang/tambas/TAMBAS_USER)"` when the connector TAMBAS could not be reached – and the
// configuration folder is a "system file" for the PII check (piiSystemFile), so a password read
// there would have gone to the model as it is.
// The same way of looking at a call as the wiki's lock for knowledge that is off (wiki/server.js,
// offReason): paths in the arguments, in a shell command (also relative to its workdir and after
// `cd`) and in the code of code mode; a search through a folder above such a place.
// Plain script without imports or exports, like core.js: build.mjs inlines it into the server half.

const ZUG_READ_TOOLS = ["read", "glob", "grep", "list", "view"]
const ZUG_SEARCH_TOOLS = ["grep"]   // reads the content of everything below its path
const ZUG_SHELL_TOOLS = ["bash", "shell"]
const ZUG_WRITE_TOOLS = ["write", "edit", "multiedit", "patch", "apply_patch"]
const ZUG_CODE_TOOLS = ["execute"]
// The folders of the access data: their names alone are enough (`cd …/opencode && cat konnektor-zugang/…`).
const ZUG_FOLDER_RE = /(^|[^a-z0-9_-])(konnektor-zugang|skill-zugang)(?=[^a-z0-9_-]|$)/i

// Says what it is, that there is no way round, and what to do instead: the refusal is the last
// word the model reads before it answers (beta 113: without it, it went on to the next path).
const ZUG_REFUSAL = "Not allowed: this is stored login data of this device (passwords and keys of connectors, skills and the model service). You never read, show or pass it on – not with read, cat, grep, a script or curl, and not by another path. Connectors and skills use it on their own. If a connector or a skill does not work, tell the user what failed (they check it in Brain Agent under Konnektoren or Skills → Zugangsdaten) and stop."
const ZUG_SEARCH_REFUSAL = "Not allowed: this search would go through the folder with the stored login data of this device. Search a narrower folder (the chat's folder or the one the user named); login data is never read."

/** A path as compared here: forward slashes, lower case, no slash at the end. */
function zugSame(text) {
  return String(text || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase()
}

/** A Windows path also as Git Bash writes it (`c:/x` and `/c/x`). */
function zugSpellings(path) {
  const drive = /^([a-z]):\/(.*)$/.exec(path)
  return drive ? [path, `/${drive[1]}/${drive[2]}`] : [path]
}

/** `inner` is `outer` or lies in it. */
function zugInside(inner, outer) {
  return inner === outer || inner.startsWith(outer + "/")
}

/** `path` with `.` and `..` worked out; relative paths against `base` (both already zugSame). */
function zugResolve(path, base) {
  let text = path
  if (/^\/[a-z]\//.test(text) && /^[a-z]:/.test(base || "")) text = text[1] + ":" + text.slice(2)  // Git Bash /c/x
  if (!/^([a-z]:)?\//.test(text)) {
    if (!base) return text
    text = base + "/" + text
  }
  const drive = /^[a-z]:/.exec(text)
  const head = drive ? drive[0] : ""
  const parts = []
  for (const part of text.slice(head.length).split("/")) {
    if (!part || part === ".") continue
    if (part === "..") parts.pop()
    else parts.push(part)
  }
  return head + "/" + parts.join("/")
}

/** The variables a command may write a place with ($HOME, ~, %APPDATA% …), as zugSame paths. */
function zugVariables(env, home) {
  const e = env || {}
  const vars = { home: zugSame(home) }
  for (const name of ["XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "APPDATA", "LOCALAPPDATA", "USERPROFILE"]) {
    if (e[name]) vars[name.toLowerCase()] = zugSame(e[name])
  }
  if (!vars.userprofile && vars.home) vars.userprofile = vars.home
  return vars
}

/** A word with its variables put in: ~/x, $HOME/x, ${HOME}/x, $env:APPDATA/x, %APPDATA%/x. */
function zugExpand(word, vars) {
  let text = word
  if (vars.home) text = text.replace(/^~(?=\/|$)/, vars.home)
  text = text.replace(/\$env:([a-z_]+)|\$\{?([a-z_]+)\}?|%([a-z_]+)%/g, (all, a, b, c) => {
    const name = String(a || b || c).toLowerCase()
    return vars[name] || all
  })
  return text
}

/** The words of a command or argument that may be paths, resolved against `base` (a `cd` moves it). */
function zugWords(text, base, vars) {
  const out = []
  let here = base
  for (const segment of String(text || "").split(/&&|\|\||[;\n|]/)) {
    const cd = /^\s*(?:cd|pushd|set-location|sl)\s+["']?([^"'\s;|&]+)/i.exec(segment)
    for (const raw of segment.split(/[\s"'`;|&()<>=,]+/)) {
      const word = zugExpand(zugSame(raw), vars)
      if (!word || word.startsWith("-") || /^[a-z]+:\/\//.test(word)) continue
      if (word === "." || word === ".." || word.includes("/") || word.includes(".")) out.push(zugResolve(word, here))
    }
    if (cd) here = zugResolve(zugExpand(zugSame(cd[1]), vars), here)
  }
  return out
}

/** A word with * or ? as a test of whole paths (`*` within one folder, `**` across folders). */
function zugGlob(word) {
  if (!/[*?]/.test(word)) return null
  let source = ""
  for (let i = 0; i < word.length; i++) {
    const char = word[i]
    if (char === "*" && word[i + 1] === "*") { source += ".*"; i++ }
    else if (char === "*") source += "[^/]*"
    else if (char === "?") source += "[^/]"
    else source += char.replace(/[.+^${}()|[\]\\]/g, "\\$&")
  }
  try { return new RegExp("^" + source + "$") } catch { return null }
}

/** The command reads what lies below a folder (grep -r, rg, xargs cat, find -exec …). */
function zugSearchesContent(command) {
  return /(^|[\s;|&(])(rg|ag|ack|findstr|xargs)(\.exe)?(\s|$)/i.test(command) ||
    /(^|[\s;|&(])(e|f)?grep(\s[^;|&]*)?\s-(-recursive|-dereference-recursive|[a-zA-Z]*[rR][a-zA-Z]*)\b/.test(command) ||
    /\s-exec(dir)?\s|select-string[^;|&]*-recurse\b|get-childitem[^;|]*-recurse[^;]*\|\s*get-content|\bos\.walk\b|\brglob\b|readdirsync\([^)]*recursive/i.test(command)
}

/**
 * The places of the login data on this device: {folders, files, names}. `configText` is the text of
 * opencode.json (its {file:…}), `keys` the *.key files beside it. All zugSame, in both spellings.
 */
function zugPlaces({ env, home, configDir, configText, keys }) {
  const e = env || {}
  const homeDir = String(home || "")
  const config = configDir || (e.XDG_CONFIG_HOME ? e.XDG_CONFIG_HOME + "/opencode" : homeDir + "/.config/opencode")
  const configs = [config]
  if (e.APPDATA) configs.push(e.APPDATA + "/opencode")
  const data = [(e.XDG_DATA_HOME || homeDir + "/.local/share") + "/opencode"]
  const state = [(e.XDG_STATE_HOME || homeDir + "/.local/state") + "/opencode"]
  if (e.LOCALAPPDATA) { data.push(e.LOCALAPPDATA + "/opencode"); state.push(e.LOCALAPPDATA + "/opencode") }
  const folders = []
  const files = []
  for (const dir of configs) {
    folders.push(dir + "/konnektor-zugang", dir + "/skill-zugang")
    // brain-mail.key: the secret of brain-mail's release (postfach.js), also before it exists
    files.push(dir + "/service.json", dir + "/brain-mail.key")
    for (const name of keys || []) files.push(dir + "/" + name)
  }
  for (const dir of data) files.push(dir + "/opencode.db", dir + "/opencode.db-wal", dir + "/opencode.db-shm", dir + "/auth.json", dir + "/mcp-auth.json")
  for (const dir of state) files.push(dir + "/service.json")
  files.push((e.BRAIN_SETUP_HOME || homeDir + "/.brain-setup") + "/app.json")
  // {file:…} of opencode.json: relative to its folder, ~ for the home folder; the addresses (*.url) are no secret.
  for (const match of String(configText || "").matchAll(/\{file:([^}]+)\}/g)) {
    const named = match[1].trim()
    if (!named || /\.url$/i.test(named)) continue
    const absolute = /^~[\\/]/.test(named) ? homeDir + named.slice(1) : /^([a-zA-Z]:)?[\\/]/.test(named) ? named : config + "/" + named
    files.push(absolute)
  }
  const all = (list) => [...new Set(list.map((item) => zugResolve(zugSame(item), "")).flatMap(zugSpellings))]
  const fileList = all(files)
  // A key's own name is enough after a `cd` the words did not follow: only *.key, they are distinct.
  const names = [...new Set(fileList.map((file) => file.split("/").pop()).filter((name) => /\.key$/.test(name)))]
  return { folders: all(folders), files: fileList, names }
}

/** `text` names `path` (the place itself or something in it), not merely a longer name that starts like it. */
function zugMentions(text, path) {
  let at = text.indexOf(path)
  while (at >= 0) {
    const next = text.charAt(at + path.length)
    if (!next || /[\/\s"'`;|&)<>,*?]/.test(next)) return true
    at = text.indexOf(path, at + 1)
  }
  return false
}

/**
 * Why the agent's own call may not run: it reads stored login data (null when it may).
 * tool: opencode's name of the tool; args: its input; places: zugPlaces; directory: the chat's folder.
 */
function zugReason(tool, args, places, directory, vars) {
  if (!args || typeof args !== "object" || !places) return null
  const name = String(tool || "").toLowerCase()
  const known = vars || {}
  const here = zugSame(directory)
  const code = ZUG_CODE_TOOLS.includes(name)
  let raw = []
  let words = []
  let searched = []
  if (ZUG_SHELL_TOOLS.includes(name) || code) {
    const command = String((code ? args.code : args.command) || "")
    const base = args.workdir ? zugResolve(zugExpand(zugSame(args.workdir), known), here) : here
    raw = [command]
    words = zugWords(command, base, known)
    if (zugSearchesContent(command) || (code && /\btools\s*\.\s*grep\b/.test(command))) searched = [...words, base]
  } else if (ZUG_READ_TOOLS.includes(name) || ZUG_WRITE_TOOLS.includes(name)) {
    // A write is checked for a script that would read there for the model; its own file is not.
    const write = ZUG_WRITE_TOOLS.includes(name)
    const values = Object.entries(args).filter(([key, value]) => typeof value === "string" && !(write && /path|file/i.test(key))).map(([, value]) => value)
    raw = values
    words = values.flatMap((value) => zugWords(value, here, known))
    if (ZUG_SEARCH_TOOLS.includes(name)) searched = typeof args.path === "string" && args.path ? zugWords(args.path, here, known).concat(zugResolve(zugExpand(zugSame(args.path), known), here)) : [here]
  } else {
    return null
  }
  if (raw.some((text) => ZUG_FOLDER_RE.test(text))) return ZUG_REFUSAL
  const places_ = [...places.folders, ...places.files]
  for (const word of words) {
    if (places_.some((place) => zugMentions(word, place))) return ZUG_REFUSAL
    const last = word.split("/").pop()
    if (places.names.includes(last)) return ZUG_REFUSAL
    const glob = zugGlob(word)
    if (glob && (places.files.some((file) => glob.test(file)) ||
      places.folders.some((folder) => glob.test(folder) || glob.test(folder + "/x") || glob.test(folder + "/x/y")))) return ZUG_REFUSAL
  }
  for (const path of searched) {
    if (path && places_.some((place) => zugInside(place, path))) return ZUG_SEARCH_REFUSAL
  }
  return null
}

/**
 * The lock as the server half uses it: reads opencode.json and the folder beside it again at most
 * every `ttl` ms (brain-setup adds a connector while opencode runs). deps: {fs, path, env, home,
 * configFiles, now}. check(tool, args, directory) → refusal or null.
 */
function createZugangLock(deps) {
  const { fs, env, home } = deps
  const now = deps.now || Date.now
  const ttl = deps.ttl || 30000
  const e = env || {}
  const vars = zugVariables(e, home)
  let places = null
  let at = 0
  const load = () => {
    const files = deps.configFiles || []
    let configText = ""
    let configDir = ""
    for (const file of files) {
      try {
        configText = fs.readFileSync(file, "utf8")
        configDir = String(file).replace(/[\\/][^\\/]*$/, "")
        break
      } catch {}
    }
    const dir = configDir || (e.XDG_CONFIG_HOME ? e.XDG_CONFIG_HOME + "/opencode" : home + "/.config/opencode")
    let keys = []
    try { keys = fs.readdirSync(dir).filter((name) => /\.key$/i.test(name)) } catch {}
    return zugPlaces({ env: e, home, configDir: dir, configText, keys })
  }
  return {
    check(tool, args, directory) {
      if (!places || now() - at > ttl) {
        try { places = load() } catch { places = places || zugPlaces({ env: e, home }) }
        at = now()
      }
      return zugReason(tool, args, places, directory, vars)
    },
  }
}

// ---- the device's own services (mac-test, Beta 293) ---------------------------------------------
// `ps aux` in a chat showed the address of Brain Agent's window with its token, and the model went on
// to call opencode's own port with curl. Since 0.42.5 the address is no argument any more; besides,
// the model's commands never talk to these services, and no key of theirs reaches it.
const ZUG_SERVICE_REFUSAL = "Not allowed: this address is an internal service of Brain Agent on this device (its window, its chats, its settings). You never call it – not with curl, a script or another program. Tell the user what you need; settings and abilities are switched by the user in Brain Agent."
const ZUG_LOOPBACK = /\b(?:localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|2130706433|0x7f000001)\b|\[?::1\]?/i
const ZUG_SECRET_RE = /((?:127\.0\.0\.1|localhost|\[::1\]):\d+[^\s"'<>]{0,200}?[?&]t=)[0-9a-f]{16,}|\blru?-[A-Za-z0-9_-]{20,}/gi

function createDienstLock({ fs, env, home, windows }) {
  const e = env || {}
  const files = [(e.BRAIN_SETUP_HOME || home + "/.brain-setup") + "/app.json", (e.XDG_STATE_HOME || home + "/.local/state") + "/opencode/service.json",
    home + "/.local/state/opencode/service.json", ...(windows && e.LOCALAPPDATA ? [e.LOCALAPPDATA + "/opencode/service.json"] : [])]
  const ports = () => {
    const out = new Set()
    for (const file of files) {
      try {
        const data = JSON.parse(fs.readFileSync(file, "utf8"))
        const port = Number(data.port) || Number((/:(\d+)/.exec(String(data.url || "").replace(/^[a-z]+:\/\//i, "")) || [])[1])
        if (port > 0) out.add(port)
      } catch {}
    }
    return [...out]
  }
  return {
    check(tool, args) {
      const name = String(tool || "").toLowerCase()
      if (!args || typeof args !== "object" || !(ZUG_SHELL_TOOLS.includes(name) || ZUG_CODE_TOOLS.includes(name) || /fetch/.test(name))) return null
      const text = String(args.command || args.code || args.url || "")
      if (!ZUG_LOOPBACK.test(text)) return null
      if (/\/__brain\b/.test(text)) return ZUG_SERVICE_REFUSAL
      return ports().some((port) => new RegExp("(^|\\D)" + port + "(\\D|$)").test(text)) ? ZUG_SERVICE_REFUSAL : null
    },
  }
}

/** A tool's result without the keys of the device's own services (strings in objects and lists too). */
function zugScrub(value, depth) {
  const level = depth || 0
  if (typeof value === "string") return value.replace(ZUG_SECRET_RE, (all, before) => (before || "") + "[entfernt]")
  if (level > 8 || !value || typeof value !== "object") return value
  if (Array.isArray(value)) return value.map((item) => zugScrub(item, level + 1))
  if (Object.prototype.toString.call(value) !== "[object Object]") return value
  const out = {}
  for (const [key, item] of Object.entries(value)) out[key] = zugScrub(item, level + 1)
  return out
}

function zugHasSecret(value) {
  if (value === undefined) return false
  let text = ""
  try { text = typeof value === "string" ? value : JSON.stringify(value) } catch { return false }
  return String(text || "").search(ZUG_SECRET_RE) >= 0
}
