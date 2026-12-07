// Knowledge per chat (/wissen): which collections of the wiki plugin take part in one chat.
// Read and changed only through the wiki plugin's script (`wiki.py chat --session ID --dir D
// [--set NAME --on|--off | --reset] --json`, see docs/plan-wissen-vereint.md).
// Plain script without imports or exports, like core.js: build.mjs inlines it into the
// terminal half and the desktop half (main process and window). Not part of the app's core.

const WISSEN_MISSING = "Wissen ist noch nicht eingerichtet."
const WISSEN_FAILED = "Das hat nicht geklappt."
// wiki.py's `reason` → the fixed sentence people see; its `error` text is for the model only.
const WISSEN_REASONS = {
  unknown: "Die Sammlung gibt es nicht mehr.",
  exists: "Den Namen gibt es schon.",
  invalid_name: "Der Name ist nicht zulässig.",
  not_empty: "Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen.",
  inside_source: "Der Speicherort darf nicht in einer Quelle liegen.",
  not_source: "Die Quelle gibt es nicht mehr.",
  unreachable: "Nicht erreichbar.",
  no_permission: "Keine Berechtigung.",
  busy: "Läuft gerade schon.",
}

/** The sentence for an error answer of wiki.py (unknown or missing reason: WISSEN_FAILED). */
function wissenReason(data) {
  const reason = data && typeof data.reason === "string" ? data.reason : ""
  return Object.prototype.hasOwnProperty.call(WISSEN_REASONS, reason) ? WISSEN_REASONS[reason] : WISSEN_FAILED
}

/** What to show for an error: only our own fixed sentences, never a raw message. */
function wissenMessage(error) {
  const text = String((error && error.message) || error || "")
  return text === WISSEN_MISSING || text === WISSEN_FAILED || Object.values(WISSEN_REASONS).includes(text) ? text : WISSEN_FAILED
}

/** Where the wiki plugin puts its script, and the Python the opencode4brain plugin set up. */
function wissenPaths(path, env, home, platform) {
  const config = env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
  const base = env.OPENCODE_PYTHON_ENV || (env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
    : platform === "win32" && env.APPDATA ? path.join(env.APPDATA, "opencode", "python-env") : path.join(home, ".config", "opencode", "python-env"))
  return {
    script: path.join(config, "skills", "llm-wiki", "scripts", "wiki.py"),
    shared: platform === "win32" ? path.join(base, "venv", "Scripts", "python.exe") : path.join(base, "venv", "bin", "python"),
  }
}

/** The arguments of `wiki.py chat`; change: "" (read), "on", "off" (with name) or "reset". */
function wissenChatArgs(sessionID, directory, change, name) {
  const args = ["chat", "--session", String(sessionID)]
  if (directory) args.push("--dir", String(directory))
  if ((change === "on" || change === "off") && name) args.push("--set", String(name), "--" + change)
  else if (change === "reset") args.push("--reset")
  args.push("--json")
  return args
}

/**
 * Runs wiki.py with the given arguments and returns its JSON answer. The script needs the
 * standard library only: the plugin's own Python first (it is there for Office files), else
 * the one on the search path. deps: {spawn, exists, path, env, home, platform, timeout}.
 */
function createWissenRunner(deps) {
  const { spawn, exists, path, env, home, platform } = deps
  const timeout = deps.timeout || 60000
  const where = wissenPaths(path, env || {}, home, platform)
  // macOS: /usr/bin/python3 is Apple's stub (a dialog to install the command line tools when it
  // runs) or Python 3.9 – never started.
  const appleStub = (command) => {
    if (platform !== "darwin") return false
    for (const dir of String((env || {}).PATH || "").split(":")) {
      if (dir && exists(path.join(dir, command))) return path.resolve(dir) === "/usr/bin"
    }
    return false
  }
  const pythons = () => [
    ...(exists(where.shared) ? [[where.shared, []]] : []),
    ...(platform === "win32" ? [["python", []], ["py", ["-3"]], ["python3", []]] : [["python3", []], ["python", []]]),
  ].filter(([command]) => !appleStub(command))
  const once = (command, args) => new Promise((resolve, reject) => {
    let child
    try {
      child = spawn(command, args, { windowsHide: true, env: { ...(env || {}), PYTHONIOENCODING: "utf-8" } })
    } catch (error) {
      return reject(error)
    }
    let out = ""
    let err = ""
    const timer = setTimeout(() => { try { child.kill() } catch {} reject(new Error(WISSEN_FAILED)) }, timeout)
    child.stdout.setEncoding("utf8")
    child.stderr.setEncoding("utf8")
    child.stdout.on("data", (chunk) => { out += chunk })
    child.stderr.on("data", (chunk) => { err += chunk })
    child.on("error", (error) => { clearTimeout(timer); reject(error) })
    child.on("close", (code) => { clearTimeout(timer); resolve({ code, out, err }) })
  })
  const run = async (args) => {
    if (!exists(where.script)) throw new Error(WISSEN_MISSING)
    let ran = false
    for (const [command, pre] of pythons()) {
      let result
      try {
        result = await once(command, [...pre, where.script, ...args])
      } catch (error) {
        if (error && error.code === "ENOENT") continue
        throw new Error(WISSEN_FAILED)
      }
      // 9009: the Windows Store alias that only offers to install Python.
      if (result.code === 9009) continue
      let data = null
      try { data = JSON.parse(result.out) } catch {}
      // No JSON of ours (empty, another program, a Python too old for the script): next one.
      if (!data || typeof data !== "object" || Array.isArray(data)) { ran = true; continue }
      if (result.code === 0 && !("error" in data)) return data
      throw new Error(wissenReason(data))
    }
    throw new Error(ran ? WISSEN_FAILED : WISSEN_MISSING)
  }
  run.available = () => exists(where.script)
  return run
}

/** The collections of a chat in the two groups of the window, filtered by a text in the name. */
function wissenGroups(data, query) {
  const needle = String(query || "").trim().toLowerCase()
  const list = ((data && data.collections) || [])
    .filter((item) => item && item.name && (!needle || String(item.name).toLowerCase().includes(needle)))
    .sort((a, b) => String(a.name).localeCompare(String(b.name), "de"))
  return { on: list.filter((item) => item.on), off: list.filter((item) => !item.on) }
}

/** „1.240 Dateien“, „1 Datei“. */
function wissenFiles(count) {
  const n = Number(count) || 0
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ".") + (n === 1 ? " Datei" : " Dateien")
}
