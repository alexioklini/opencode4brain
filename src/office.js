// Office and PDF files: the Python environment the office-files skill runs on, and the skill.
//
// No tool is registered. The plugin puts a standalone Python and the libraries on this machine
// (~/.config/opencode/python-env, shared with the wiki plugin) and copies the skill that tells
// the model how to use them. Both parts carry their own version (office/packages.json, inlined
// here by build.mjs as OFFICE_PACKAGES); only a part whose version is older than the one named
// here is fetched and set up again. Everything runs in the background: opencode starts at once,
// and until the environment is there the skill reads status.json and says so.
//
// The plugin opencode-make-it-click builds its explainer videos on this Python (python-env/video,
// left alone here) and waits for this setup: keep the name of OFFICE_RUNNING's global and the
// lock file python-env/.lock as they are.
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import path from "node:path"
import { fileURLToPath } from "node:url"

const OFFICE_REPO = "alexioklini/opencode4brain"
// office-files reads and changes files; office-create builds new designed documents from Markdown;
// excel builds, evaluates and changes workbooks from a short JSON file (excel.py works out every formula);
// infografik draws graphics as SVG and renders them (resvg_py, typst). All run on the office Python.
const OFFICE_SKILLS = ["office-files", "office-create", "excel", "infografik", "tiefenrecherche", "gremium"]
const OFFICE_SKILL_PLATFORMS = {}
// Skills this plugin shipped once and that now come from a plugin of their own (tambas: the plugin
// opencode-tambas since 0.22.3). The copy written here – our marker, none of the new plugin – goes.
// recherche: its rules are in the system text of every chat since 0.36.52 (SOURCES_NOTE; operator
// 2026-12-28: the model decides whether it loads a skill, the rules for sources must always hold).
const OFFICE_MOVED_SKILLS = { tambas: ".opencode-tambas-version", recherche: ".opencode4brain-moved" }
const OFFICE_MODULES = "markitdown, docx, openpyxl, xlsxwriter, pptx, pypdf, pdfplumber, reportlab, extract_msg, striprtf, typst, resvg_py"

// Windows on ARM takes the x64 packages: Windows 11 runs them through its emulation, and some
// libraries (typst, lxml before 6) publish nothing for ARM.
function officePlatform(platform = process.platform, arch = process.arch) {
  if (platform === "darwin" && arch === "arm64") return "macos_arm64"
  if (platform === "win32" && (arch === "x64" || arch === "arm64")) return "win_amd64"
  return ""
}

// The Python package's version on a platform: one platform can move on alone.
function officePythonVersion(packages, key) {
  return ((packages.python && packages.python.platformVersion) || {})[key] || packages.python.version
}

function officeConfigDir(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

function officeEnvDir(env = process.env, home = os.homedir(), platform = process.platform) {
  if (env.OPENCODE_PYTHON_ENV) return env.OPENCODE_PYTHON_ENV
  if (env.XDG_CONFIG_HOME) return path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
  if (platform === "win32" && env.APPDATA) return path.join(env.APPDATA, "opencode", "python-env")
  return path.join(home, ".config", "opencode", "python-env")
}

/**
 * The words of an SVG, twice (parts apart and joined, a name may be split over two <tspan>), or null
 * when it could show something its text does not say: a picture or another file inside, a DTD.
 */
function svgTexts(svg) {
  const s = String(svg || "").replace(/<!--[\s\S]*?-->/g, "")
  if (!/<svg[\s>]/i.test(s) || /<!DOCTYPE|<!ENTITY|<\?xml-stylesheet|<\s*(?:\w+:)?(?:image|feImage|foreignObject|script|iframe)\b|@import|data:/i.test(s)) return null
  for (const m of s.matchAll(/\bhref\s*=\s*(["'])\s*([^"']*)\1/gi)) if (!m[2].startsWith("#")) return null
  for (const m of s.matchAll(/url\(\s*["']?\s*([^)"']*)/gi)) if (!m[1].startsWith("#")) return null
  const plain = (joint) => s.replace(/<style\b[\s\S]*?<\/style\s*>/gi, joint).replace(/<!\[CDATA\[([\s\S]*?)\]\]>/g, (_, t) => t.replace(/&/g, "&amp;").replace(/</g, "&lt;"))
    .replace(/<[^>]*>/g, joint)
    .replace(/&#x([\da-f]+);/gi, (_, n) => String.fromCodePoint(Math.min(parseInt(n, 16), 0x10ffff))).replace(/&#(\d+);/g, (_, n) => String.fromCodePoint(Math.min(Number(n), 0x10ffff)))
    .replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, "&")
    .replace(/\s+/g, " ").trim()
  return [plain(" "), plain("")]
}

// The interpreter the skill names (the one with the libraries) and the one it is built from.
function officeInterpreter(envDir, platform = process.platform) {
  return platform === "win32" ? path.join(envDir, "venv", "Scripts", "python.exe") : path.join(envDir, "venv", "bin", "python")
}

// The interpreter of an environment folder, wherever that folder lies.
function officeVenvPython(venv, platform = process.platform) {
  return platform === "win32" ? path.join(venv, "Scripts", "python.exe") : path.join(venv, "bin", "python")
}

function officeBasePython(envDir, platform = process.platform) {
  return platform === "win32" ? path.join(envDir, "python", "python.exe") : path.join(envDir, "python", "bin", "python3")
}

function officeCompare(a, b) {
  const parts = (value) => String(value || "").trim().split(/[.+-]/).slice(0, 3).map((part) => Number.parseInt(part, 10) || 0)
  const left = parts(a), right = parts(b)
  for (let i = 0; i < 3; i++) {
    if (left[i] !== right[i]) return left[i] < right[i] ? -1 : 1
  }
  return 0
}

function officeReadJSON(file) {
  try {
    const data = JSON.parse(fs.readFileSync(file, "utf8"))
    return data && typeof data === "object" ? data : {}
  } catch {
    return {}
  }
}

function officeWriteJSON(file, data) {
  fs.writeFileSync(file + ".tmp", JSON.stringify(data) + "\n")
  fs.renameSync(file + ".tmp", file)
}

/** What has to be set up: nothing while the installed parts are as new as the ones named. */
function officeNeeded(envDir, packages = OFFICE_PACKAGES, platform = process.platform, arch = process.arch) {
  const installed = officeReadJSON(path.join(envDir, "versions.json"))
  const python = !fs.existsSync(officeBasePython(envDir, platform)) || officeCompare(installed.python, officePythonVersion(packages, officePlatform(platform, arch))) < 0
  const libs = python || !fs.existsSync(officeInterpreter(envDir, platform)) || officeCompare(installed.libs, packages.libs.version) < 0
  return { python, libs, installed }
}

/**
 * Copies the skills to ~/.config/opencode/skills and writes this machine's paths into them.
 * A copy from a newer plugin is left alone, as long as it names the same environment.
 * Answers for the first skill; `changed` is true when any of them was written.
 */
function officeInstallSkill(options = {}) {
  const platform = options.platform || process.platform
  const results = OFFICE_SKILLS.filter((name) => !OFFICE_SKILL_PLATFORMS[name] || OFFICE_SKILL_PLATFORMS[name].includes(platform))
    .map((name) => officeInstallOneSkill(name, options))
  return { ...results[0], changed: results.some((result) => result.changed) }
}

/** Removes the copies of skills that moved to a plugin of their own; a copy of that plugin stays. */
function officeRetireMovedSkills({ config = officeConfigDir() } = {}) {
  const removed = []
  for (const [name, marker] of Object.entries(OFFICE_MOVED_SKILLS)) {
    const target = path.join(config, "skills", name)
    if (!fs.existsSync(path.join(target, ".opencode4brain-version")) || fs.existsSync(path.join(target, marker))) continue
    try {
      fs.rmSync(target, OFFICE_REMOVE)
      removed.push(name)
    } catch {
      // Locked (Windows): the next start tries again.
    }
  }
  return removed
}

// The shell the skills are written for: "posix" (macOS, Linux), "bash" (Git Bash on Windows) or
// "powershell" (Windows without it).
function officeShell(platform = process.platform, env = process.env) {
  if (platform !== "win32") return "posix"
  return piiWindowsBash(env) ? "bash" : "powershell"
}

// A path with `/` on Windows: a backslash path breaks in Git Bash; PowerShell and Python take `/`.
function officeSlashes(file, platform = process.platform) {
  return platform === "win32" ? String(file).replace(/\\/g, "/") : String(file)
}

// A path as written into a skill for the shell: with `/` on Windows, in double quotes unless it
// holds only plain characters.
function officeShellPath(file, platform = process.platform, shell = officeShell(platform)) {
  const text = officeSlashes(file, platform)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${shell === "powershell" ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

function officeInstallOneSkill(name, { root, config = officeConfigDir(), envDir = officeEnvDir(), platform = process.platform,
  shell = officeShell(platform), version = OFFICE_PLUGIN_VERSION } = {}) {
  const source = path.join(root, "skills", name)
  if (!fs.existsSync(path.join(source, "SKILL.md"))) return { changed: false, missing: true }
  const target = path.join(config, "skills", name)
  const marker = path.join(target, ".opencode4brain-version")
  let installed = []
  try {
    installed = fs.readFileSync(marker, "utf8").split("\n")
  } catch {}
  if (fs.existsSync(path.join(target, "SKILL.md")) && installed[1] === envDir && installed[2] === shell && officeCompare(installed[0], version) >= 0) {
    return { changed: false, version: installed[0] }
  }
  fs.mkdirSync(target, { recursive: true })
  fs.cpSync(source, target, { recursive: true, force: true })
  const quote = (file) => officeShellPath(file, platform, shell)
  const python = quote(officeInterpreter(envDir, platform))
  let text = fs.readFileSync(path.join(source, "SKILL.md"), "utf8")
    .replaceAll("__PYTHON__", python)
    .replaceAll("__DOC2MD__", quote(path.join(target, "scripts", "doc2md.py")))
    .replaceAll("__MKDOC__", quote(path.join(target, "scripts", "mkdoc.py")))
    .replaceAll("__EXCEL__", quote(path.join(target, "scripts", "excel.py")))
    .replaceAll("__RENDER__", quote(path.join(target, "scripts", "render.py")))
    .replaceAll("__DIAGRAMM__", quote(path.join(target, "scripts", "diagramm.py")))
    .replaceAll("__BELEGE__", quote(path.join(target, "scripts", "belege.py")))
    .replaceAll("__TIEFE__", quote(path.join(config, "skills", "tiefenrecherche", "scripts", "tiefe.py")))
    .replaceAll("__STATUS__", officeSlashes(path.join(envDir, "status.json"), platform))
  if (shell === "powershell") {
    // Seen in a chat on Windows: `a && b` is no PowerShell (5.1), and a quoted path alone is a string, not a call.
    const call = python.startsWith('"') ? " The path is quoted: put `&` before it (`& \"…python.exe\" …`)." : ""
    // Both skills carry a paragraph that starts with "If " and says what to do when the interpreter is missing.
    text = text.replace(/\n(If (?:PY|this Python|`[^`\n]+`) does not exist)/, (_, start) => "\nThe shell is PowerShell: join commands with `;`, not `&&`. Change a file with `edit`, never with `Get-Content`/`Set-Content`: they read it in the wrong encoding and ruin umlauts." + call + "\n\n" + start)
  }
  fs.writeFileSync(path.join(target, "SKILL.md"), text)
  fs.writeFileSync(marker, version + "\n" + envDir + "\n" + shell + "\n")
  return { changed: true, version }
}

function officeRun(command, args, { timeoutMs = 900000, input, env } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: [input === undefined ? "ignore" : "pipe", "pipe", "pipe"], windowsHide: true, ...(env ? { env } : {}) })
    let out = "", err = ""
    child.stdout.on("data", (chunk) => { out = (out + chunk).slice(-4000) })
    child.stderr.on("data", (chunk) => { err = (err + chunk).slice(-4000) })
    const timer = setTimeout(() => child.kill(), timeoutMs)
    child.on("error", (error) => { clearTimeout(timer); reject(error) })
    child.on("close", (code) => {
      clearTimeout(timer)
      if (code === 0) resolve(out)
      else reject(new Error(`${path.basename(command)} ${args[0] || ""} endete mit ${code}: ${(err || out).trim().split("\n").slice(-3).join(" ")}`))
    })
    if (input !== undefined) child.stdin.end(input)
  })
}

function officeSha256(file) {
  return new Promise((resolve, reject) => {
    const hash = createHash("sha256")
    fs.createReadStream(file).on("data", (chunk) => hash.update(chunk)).on("error", reject).on("end", () => resolve(hash.digest("hex")))
  })
}

// The repository is public and a release file comes from its open address. Only if that
// address refuses (the repository made private again, a mirror behind a login) is the user's
// GitHub access used: asked from the environment, from Git's credential store, then from the
// GitHub CLI, and sent to api.github.com only.
async function officeGithubToken(env = process.env) {
  if (env.GH_TOKEN || env.GITHUB_TOKEN) return env.GH_TOKEN || env.GITHUB_TOKEN
  const quiet = { timeoutMs: 8000 }
  try {
    // Never asks: without stored access Git answers with an error.
    const answer = await officeRun("git", ["credential", "fill"], { ...quiet, input: "protocol=https\nhost=github.com\n\n", env: { ...env, GIT_TERMINAL_PROMPT: "0" } })
    const found = /^password=(.+)$/m.exec(answer)
    if (found) return found[1].trim()
  } catch {}
  try {
    return (await officeRun("gh", ["auth", "token"], quiet)).trim()
  } catch {}
  return ""
}

// Written beside its place under a name of its own and moved there when complete: two writers
// never share a file, and a half download is never taken for a whole one. A failure of the
// stream is a rejection here; without a listener it would be an uncaught error of the process,
// which is opencode itself.
async function officeSave(response, file) {
  if (!response.ok || !response.body) throw new Error(`HTTP ${response.status}`)
  const temp = `${file}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.part`
  const stream = fs.createWriteStream(temp)
  let failed = null
  stream.on("error", (error) => { failed = failed || error })
  try {
    for await (const chunk of response.body) {
      if (failed) throw failed
      if (!stream.write(chunk)) await new Promise((resolve) => { stream.once("drain", resolve); stream.once("error", resolve) })
    }
    if (failed) throw failed
    await new Promise((resolve) => { stream.once("error", resolve); stream.end(resolve) })
    if (failed) throw failed
    fs.renameSync(temp, file)
  } catch (error) {
    stream.destroy()
    try { fs.rmSync(temp, { force: true }) } catch {}
    throw error
  }
}

/**
 * The package file of one part, checked against its checksum. `source` is a folder (a share,
 * a download folder) or a base URL; without it the file comes from the GitHub release
 * `office-<part>-v<version>`.
 */
async function officeObtain(part, entry, version, { source, envDir, fetchImpl = fetch, env = process.env }) {
  const check = async (file) => {
    if ((await officeSha256(file)) !== entry.sha256) throw new Error(`Prüfsumme von ${entry.name} stimmt nicht`)
    return file
  }
  if (source && !/^https?:\/\//i.test(source)) {
    const local = path.join(source, entry.name)
    if (!fs.existsSync(local)) throw new Error(`${entry.name} fehlt in ${source}`)
    return check(local)
  }
  const downloads = path.join(envDir, "downloads")
  fs.mkdirSync(downloads, { recursive: true })
  const file = path.join(downloads, entry.name)
  if (fs.existsSync(file)) {
    try {
      return await check(file)
    } catch {
      fs.rmSync(file, { force: true })
    }
  }
  const tag = `office-${part}-v${version}`
  if (source) {
    await officeSave(await fetchImpl(source.replace(/\/+$/, "") + "/" + entry.name), file)
    return check(file)
  }
  const open = await fetchImpl(`https://github.com/${OFFICE_REPO}/releases/download/${tag}/${entry.name}`)
  if (open.ok) {
    await officeSave(open, file)
    return check(file)
  }
  const token = await officeGithubToken(env)
  if (!token) throw new Error(`${entry.name} ist auf GitHub nicht ohne Anmeldung abrufbar (HTTP ${open.status}) und es wurde kein GitHub-Zugang gefunden`)
  const headers = { Authorization: "Bearer " + token, "X-GitHub-Api-Version": "2022-11-28", "User-Agent": "opencode4brain" }
  const release = await fetchImpl(`https://api.github.com/repos/${OFFICE_REPO}/releases/tags/${tag}`, { headers: { ...headers, Accept: "application/vnd.github+json" } })
  if (!release.ok) throw new Error(`Veröffentlichung ${tag} nicht gefunden (HTTP ${release.status})`)
  const asset = ((await release.json()).assets || []).find((item) => item.name === entry.name)
  if (!asset) throw new Error(`${entry.name} fehlt in der Veröffentlichung ${tag}`)
  await officeSave(await fetchImpl(asset.url, { headers: { ...headers, Accept: "application/octet-stream" } }), file)
  return check(file)
}

// bsdtar unpacks zip and keeps permissions and links. Windows ships it as System32\tar.exe;
// a `tar` from Git for Windows earlier in PATH is GNU tar and cannot read zip.
function officeTar(platform = process.platform, env = process.env) {
  if (platform === "win32") {
    const system = path.join(env.SystemRoot || env.windir || "C:\\Windows", "System32", "tar.exe")
    return fs.existsSync(system) ? system : "tar"
  }
  return fs.existsSync("/usr/bin/tar") ? "/usr/bin/tar" : "tar"
}

async function officeUnpack(zip, target, platform) {
  fs.rmSync(target, OFFICE_REMOVE)
  fs.mkdirSync(target, { recursive: true })
  await officeRun(officeTar(platform), ["-xf", zip, "-C", target])
}

// Removing a folder that a program still reads (Windows: python.exe of the old environment, a
// virus scanner on new files) fails at first; a few tries later it works.
const OFFICE_REMOVE = { recursive: true, force: true, maxRetries: 8, retryDelay: 250 }

// Renaming a folder fails on Windows while a program in it still runs; it is tried for a while.
async function officeRename(from, to) {
  for (let attempt = 0; ; attempt++) {
    try {
      fs.renameSync(from, to)
      return
    } catch (error) {
      if (attempt >= 24 || !["EPERM", "EBUSY", "EACCES", "ENOTEMPTY"].includes(error && error.code)) throw error
      await new Promise((resolve) => setTimeout(resolve, 250))
    }
  }
}

// What an earlier run left behind when its process ended in the middle (a short command such
// as `opencode plugin list` loads the plugin too and is gone a second later).
function officeTidy(envDir) {
  let names = []
  try { names = fs.readdirSync(envDir) } catch {}
  for (const name of names) {
    if (!/^(venv\.new|venv\.old|libs\.new)(\.|$)/.test(name)) continue
    try { fs.rmSync(path.join(envDir, name), { recursive: true, force: true, maxRetries: 2, retryDelay: 100 }) } catch {}
  }
}

// One setup at a time in this process: opencode loads a plugin once per project, so several
// copies of this code start at the same moment, with the same process number. They share one
// run. The list hangs on globalThis because each copy of the module has its own variables.
const OFFICE_RUNNING = (globalThis.__opencode4brainOfficeSetup ??= new Map())

// One setup at a time across several opencode processes. A lock whose process is gone, or that
// is older than half an hour, is taken over; so is one with this process's own number, which
// can only be left over (runs of this process are held apart by OFFICE_RUNNING).
function officeLock(envDir) {
  const file = path.join(envDir, ".lock")
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      fs.writeFileSync(file, String(process.pid), { flag: "wx" })
      return () => fs.rmSync(file, { force: true })
    } catch {
      let alive = false
      try {
        const pid = Number(fs.readFileSync(file, "utf8"))
        alive = pid > 0 && pid !== process.pid && Date.now() - fs.statSync(file).mtimeMs < 1800000
        if (alive) process.kill(pid, 0)
      } catch {
        alive = false
      }
      if (alive) return null
      fs.rmSync(file, { force: true })
    }
  }
  return null
}

/**
 * Sets up what is missing or older than named. Resolves with the state; never throws.
 *   ready        nothing to do, or done
 *   unsupported  no package for this platform
 *   busy         another process is setting up
 *   failed       see `error`, also written to status.json for the skill
 */
function officeEnsure(options = {}) {
  const envDir = options.envDir || officeEnvDir()
  const running = OFFICE_RUNNING.get(envDir)
  if (running) return running
  const work = officeEnsureOnce({ ...options, envDir }).finally(() => OFFICE_RUNNING.delete(envDir))
  OFFICE_RUNNING.set(envDir, work)
  return work
}

async function officeEnsureOnce({ packages = OFFICE_PACKAGES, envDir = officeEnvDir(), platform = process.platform, arch = process.arch,
  source = "", fetchImpl = fetch, env = process.env } = {}) {
  const key = officePlatform(platform, arch)
  if (!key || !packages.python.files || !packages.python.files[key] || !packages.libs.files[key]) return { state: "unsupported" }
  let need = officeNeeded(envDir, packages, platform, arch)
  if (!need.python && !need.libs) return { state: "ready", changed: false, versions: need.installed }
  const statusFile = path.join(envDir, "status.json")
  let unlock = null
  try {
    fs.mkdirSync(envDir, { recursive: true })
    unlock = officeLock(envDir)
    if (!unlock) return { state: "busy" }
    need = officeNeeded(envDir, packages, platform, arch)   // another process may just have finished
    if (!need.python && !need.libs) return { state: "ready", changed: false, versions: need.installed }
    const started = new Date().toISOString()
    const step = (text) => officeWriteJSON(statusFile, { state: "installing", step: text, started })
    const options = { source, envDir, fetchImpl, env }
    const versions = { python: need.installed.python, libs: need.installed.libs }

    if (need.python) {
      step("Python wird geholt")
      const zip = await officeObtain("python", packages.python.files[key], officePythonVersion(packages, key), options)
      step("Python wird entpackt")
      fs.rmSync(path.join(envDir, "versions.json"), { force: true })
      fs.rmSync(path.join(envDir, "venv"), OFFICE_REMOVE)
      await officeUnpack(zip, path.join(envDir, "python"), platform)
      versions.python = officePythonVersion(packages, key)
    }
    step("Bibliotheken werden geholt")
    const zip = await officeObtain("libs", packages.libs.files[key], packages.libs.version, options)
    step("Bibliotheken werden installiert")
    // The new environment is built beside the one in use, under a name of this process, and
    // takes its place only when it is complete. A run that ends in the middle (see officeTidy)
    // leaves the working environment as it was, and no two runs ever build in the same folder.
    officeTidy(envDir)
    const mark = `${process.pid}.${Date.now().toString(36)}`
    const wheels = path.join(envDir, "libs.new." + mark)
    const fresh = path.join(envDir, "venv.new." + mark)
    const venv = path.join(envDir, "venv")
    const old = path.join(envDir, "venv.old." + mark)
    const imports = ["-c", "import " + OFFICE_MODULES]
    await officeUnpack(zip, wheels, platform)
    await officeRun(officeBasePython(envDir, platform), ["-m", "venv", fresh])
    await officeRun(officeVenvPython(fresh, platform), ["-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-index",
      "--find-links", path.join(wheels, "wheels"), "-r", path.join(wheels, "requirements.txt")])
    await officeRun(officeVenvPython(fresh, platform), imports, { timeoutMs: 120000 })
    step("Bibliotheken werden eingesetzt")
    fs.rmSync(path.join(envDir, "versions.json"), { force: true })
    const had = fs.existsSync(venv)
    if (had) await officeRename(venv, old)
    try {
      await officeRename(fresh, venv)
      // The interpreter must also start from its final place.
      await officeRun(officeInterpreter(envDir, platform), imports, { timeoutMs: 120000 })
    } catch (error) {
      // Back to the environment that worked, with its versions.
      try {
        fs.rmSync(venv, OFFICE_REMOVE)
        if (had) {
          fs.renameSync(old, venv)
          if (!need.python && need.installed.libs) officeWriteJSON(path.join(envDir, "versions.json"), need.installed)
        }
      } catch {}
      throw error
    }
    versions.libs = packages.libs.version
    // The environment is complete here: say so first. Tidying up may fail (a file still held
    // open) and must not turn a finished setup into a failed one that starts again next time.
    officeWriteJSON(path.join(envDir, "versions.json"), versions)
    officeWriteJSON(statusFile, { state: "ready", ...versions, at: new Date().toISOString() })
    for (const folder of [wheels, old, path.join(envDir, "downloads")]) {
      try { fs.rmSync(folder, OFFICE_REMOVE) } catch {}
    }
    return { state: "ready", changed: true, versions }
  } catch (error) {
    const message = String((error && error.message) || error)
    try {
      officeWriteJSON(statusFile, { state: "failed", error: message, at: new Date().toISOString(),
        hint: "Beim nächsten Start von opencode wird es erneut versucht. Von Hand: office-install.sh bzw. office-install.ps1 aus der Veröffentlichung." })
    } catch {}
    return { state: "failed", error: message }
  } finally {
    if (unlock) unlock()
  }
}

/**
 * Called once when the plugin loads: the skill is copied at once, the environment is set up in
 * the background. Plugin option `office: false` (or OPENCODE4BRAIN_OFFICE=off) switches both
 * off; `office: { "source": "<folder or URL>" }` (or OPENCODE4BRAIN_OFFICE_SOURCE) names where
 * the packages lie instead of GitHub.
 */
function officeStart(option, env = process.env) {
  if (option === false || /^(off|0|false)$/i.test(env.OPENCODE4BRAIN_OFFICE || "")) return null
  if (!officePlatform()) return null
  const root = path.dirname(fileURLToPath(import.meta.url))
  const envDir = officeEnvDir(env)
  try {
    officeInstallSkill({ root, config: officeConfigDir(env), envDir })
    officeRetireMovedSkills({ config: officeConfigDir(env) })
  } catch {
    // A missing skill only means the model does not know about the environment.
  }
  const source = (option && typeof option === "object" && typeof option.source === "string" && option.source) || env.OPENCODE4BRAIN_OFFICE_SOURCE || ""
  // Said at once, before opencode counts the plugin as loaded: brain-setup and the window go by
  // status.json, and a »ready« of the version before must not stand while the new one is set up.
  const statusFile = path.join(envDir, "status.json")
  let marked = false
  try {
    const key = officePlatform()
    if (OFFICE_PACKAGES.python.files && OFFICE_PACKAGES.python.files[key] && OFFICE_PACKAGES.libs.files && OFFICE_PACKAGES.libs.files[key]) {
      const need = officeNeeded(envDir)
      if (need.python || need.libs) {
        fs.mkdirSync(envDir, { recursive: true })
        officeWriteJSON(statusFile, { state: "installing", step: "Wird vorbereitet", started: new Date().toISOString(), by: process.pid })
        marked = true
      }
    }
  } catch {}
  return officeEnsure({ envDir, source, env }).then((result) => {
    // another process had just finished it: the mark of this one must not stay
    if (marked && result && result.state === "ready" && !result.changed) {
      const now = officeReadJSON(statusFile)
      if (now.state === "installing" && now.by === process.pid) officeWriteJSON(statusFile, { state: "ready", ...result.versions, at: new Date().toISOString() })
    }
    return result
  }).catch(() => null)
}

// ---- `python` in the chat's shell ----------------------------------------------------------------
// The skills that need Python name its fixed path. In any other chat the model writes `python` or
// `python3` – on Windows the Microsoft Store's stub (»Python wurde nicht gefunden«), on a Mac without
// Apple's tools a dialog to install them – and then searches the whole disk (Bank WPBNB220,
// 23.12.2026: counting mails). So these names lead to the shared environment: small starters in
// python-env/bin, that folder first in the PATH of the shells opencode starts.
const OFFICE_NO_PIP = "This Python is shared by all chats: packages are not installed into it. Make an environment in the work folder: python -m venv <work folder>/venv"

function officeStarters(envDir, platform = process.platform) {
  const python = officeSlashes(officeInterpreter(envDir, platform), platform)
  const sh = `#!/bin/sh
# opencode4brain: the shared Python under its usual name
if [ "$1" = "-m" ] && [ "$2" = "pip" ]; then
  case "$3" in install|uninstall) echo "${OFFICE_NO_PIP}" >&2; exit 1;; esac
fi
PYTHONIOENCODING="\${PYTHONIOENCODING:-utf-8}" exec "${python.replace(/["$`\\]/g, "\\$&")}" "$@"
`
  const out = { python: sh, python3: sh }
  if (platform === "win32") {
    // `py -3 x.py`: the launcher's version switch is not Python's own
    out.py = sh.replace("if [", 'case "$1" in -3|-3.*) shift;; esac\nif [')
    // PowerShell and programs that start another through cmd
    out["python.cmd"] = out["python3.cmd"] = "@echo off\r\nsetlocal\r\nif not defined PYTHONIOENCODING set PYTHONIOENCODING=utf-8\r\n" +
      `"${officeInterpreter(envDir, platform)}" %*\r\n`
  }
  return out
}

/** Writes the starters (only what differs); the folder, "" when it cannot be written. */
function officeWriteStarters(envDir, platform = process.platform) {
  const folder = path.join(envDir, "bin")
  try {
    fs.mkdirSync(folder, { recursive: true })
    for (const [name, text] of Object.entries(officeStarters(envDir, platform))) {
      const file = path.join(folder, name)
      let had = null
      try { had = fs.readFileSync(file, "utf8") } catch {}
      if (had !== text) {
        const temp = `${file}.${process.pid}.tmp`
        fs.writeFileSync(temp, text, { mode: 0o755 })
        fs.renameSync(temp, file)
      }
    }
    return folder
  } catch {
    return ""
  }
}

/**
 * The hook of a new shell: the starters first in its PATH, once the environment is there. The name
 * of the variable stays as the process has it (Windows: `Path`), so there are never two.
 */
function officeShellHook({ envDir = officeEnvDir(), platform = process.platform, env = process.env } = {}) {
  let folder = null
  return (shell) => {
    if (!shell || typeof shell !== "object" || !fs.existsSync(officeInterpreter(envDir, platform))) return
    if (folder === null) folder = officeWriteStarters(envDir, platform)
    if (!folder) return
    if (!shell.env || typeof shell.env !== "object") shell.env = {}
    const name = [...Object.keys(shell.env), ...Object.keys(env)].find((key) => (platform === "win32" ? key.toUpperCase() : key) === "PATH") || "PATH"
    const before = shell.env[name] !== undefined ? shell.env[name] : env[name] || ""
    const mark = platform === "win32" ? ";" : ":"
    if (String(before).split(mark)[0] === folder) return
    shell.env[name] = before ? folder + mark + before : folder
  }
}

/**
 * `/usr/bin/python3` in a command of the model on a Mac: Apple's stand-in, which opens the installer of
 * the developer tools where they are missing (mac-test, Beta 294 – with the full path the device's own
 * replacement in PATH is passed by). It becomes `python3`, the shared environment.
 */
function officePlainPython(input, { platform = process.platform, envDir = officeEnvDir() } = {}) {
  const args = input && (input.input || input.args)
  if (platform !== "darwin" || !args || typeof args.command !== "string" || !/^(bash|shell)$/i.test(String(input.tool || input.name || ""))) return
  if (!fs.existsSync(officeInterpreter(envDir, platform))) return
  args.command = args.command.replace(/(^|[\s;&|(`])\/usr\/bin\/(python3?)(?=[\s;&|)]|$)/g, "$1$2")
}

export const office = {
  plainPython: officePlainPython,
  starters: officeStarters, writeStarters: officeWriteStarters, shellHook: officeShellHook,
  platform: officePlatform, envDir: officeEnvDir, interpreter: officeInterpreter, needed: officeNeeded,
  installSkill: officeInstallSkill, retireMovedSkills: officeRetireMovedSkills, shell: officeShell, shellPath: officeShellPath, ensure: officeEnsure, compare: officeCompare, packages: OFFICE_PACKAGES,
}
