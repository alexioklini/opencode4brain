// Server half of opencode-make-it-click: keeps the skill make-it-click in ~/.config/opencode
// in step with this package and sets up what it makes explainer videos with. Plain JavaScript
// on purpose: it has to load from a Git install, a release zip and a local folder without a build.
//
// No tool and no hook. The environment lies in python-env/video, inside the Python environment of
// opencode4brain (python-env, the office one): venv/ with Manim, Piper and ffmpeg, built from that
// Python, and voice/ with the German voice. The video libraries are wheels for exactly that Python,
// so this plugin does not bring a Python of its own; without opencode4brain it waits and says so
// in python-env/video/status.json, which the skill reads. Both parts carry their own version
// (video/packages.json); only a part that is older than named, or whose Python changed, is fetched
// again. Everything runs in the background, after the office setup, never in parallel with it.
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const NAME = "opencode-make-it-click"
const SKILL = "make-it-click"
const MARKER = ".opencode-make-it-click-version"
// Written by opencode4brain 0.18.0, which brought the skill before this plugin did.
const LEGACY_MARKER = ".opencode4brain-version"
const REPO = "alexioklini/opencode4brain"
const MODULES = "manim, cairo, av, piper_tts, onnxruntime, imageio_ffmpeg, srt"

/** Versions and checksums of the two parts (video/packages.json, built by video/build.mjs). */
export function readPackages(root = packageRoot) {
  const spec = JSON.parse(fs.readFileSync(path.join(root, "video", "packages.json"), "utf8"))
  return {
    libs: { version: spec.libs.version, files: spec.libs.files || {} },
    voice: { version: spec.voice.version, model: spec.voice.model, files: spec.voice.files || {} },
  }
}

function packageVersion(root = packageRoot) {
  return JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
}

export function platformKey(platform = process.platform, arch = process.arch) {
  if (platform === "darwin" && arch === "arm64") return "macos_arm64"
  // Windows on ARM: the x64 packages through Windows 11's emulation, as for the Office Python.
  if (platform === "win32" && (arch === "x64" || arch === "arm64")) return "win_amd64"
  return ""
}

export function configDirectory(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

/** opencode4brain's environment; the same rules as there, so both name the same folder. */
export function pythonEnvDirectory(env = process.env, home = os.homedir(), platform = process.platform) {
  if (env.OPENCODE_PYTHON_ENV) return env.OPENCODE_PYTHON_ENV
  if (env.XDG_CONFIG_HOME) return path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
  if (platform === "win32" && env.APPDATA) return path.join(env.APPDATA, "opencode", "python-env")
  return path.join(home, ".config", "opencode", "python-env")
}

function videoDir(envDir) {
  return path.join(envDir, "video")
}

function venvPython(venv, platform = process.platform) {
  return platform === "win32" ? path.join(venv, "Scripts", "python.exe") : path.join(venv, "bin", "python")
}

// The standalone Python of opencode4brain the video environment is built from.
function basePython(envDir, platform = process.platform) {
  return platform === "win32" ? path.join(envDir, "python", "python.exe") : path.join(envDir, "python", "bin", "python3")
}

/** -1, 0 or 1 for dotted numeric versions; anything unreadable counts as 0.0.0. */
export function compareVersions(a, b) {
  const parts = (value) => String(value || "").trim().split(/[.+-]/).slice(0, 3).map((part) => Number.parseInt(part, 10) || 0)
  const left = parts(a), right = parts(b)
  for (let i = 0; i < 3; i++) {
    if (left[i] !== right[i]) return left[i] < right[i] ? -1 : 1
  }
  return 0
}

function readJSON(file) {
  try {
    const data = JSON.parse(fs.readFileSync(file, "utf8"))
    return data && typeof data === "object" ? data : {}
  } catch {
    return {}
  }
}

function writeJSON(file, data) {
  fs.writeFileSync(file + ".tmp", JSON.stringify(data) + "\n")
  fs.renameSync(file + ".tmp", file)
}

/** What has to be set up: nothing while the installed parts are as new as named and built on this Python. */
export function needed(envDir, packages = readPackages(), platform = process.platform) {
  const dir = videoDir(envDir)
  const installed = readJSON(path.join(dir, "versions.json"))
  const python = readJSON(path.join(envDir, "versions.json")).python
  const libs = !python || !fs.existsSync(venvPython(path.join(dir, "venv"), platform)) || installed.python !== python
    || compareVersions(installed.libs, packages.libs.version) < 0
  const voice = !fs.existsSync(path.join(dir, "voice", packages.voice.model + ".onnx")) || compareVersions(installed.voice, packages.voice.version) < 0
  return { libs, voice, python, installed }
}

/**
 * The shell the skill is written for: "posix" (macOS, Linux), "bash" (Git Bash on Windows: SHELL
 * names a POSIX shell, or without SHELL OPENCODE_GIT_BASH_PATH names bash) or "powershell".
 */
export function shellKind(platform = process.platform, env = process.env) {
  if (platform !== "win32") return "posix"
  const name = (value) => String(value || "").split(/[\\/]/).pop().toLowerCase().replace(/\.exe$/, "")
  return /^(ba|z)?sh$/.test(name(env.SHELL) || name(env.OPENCODE_GIT_BASH_PATH)) ? "bash" : "powershell"
}

const slashes = (file, platform) => (platform === "win32" ? String(file).replace(/\\/g, "/") : String(file))

/**
 * A path as written into the skill for the shell: with `/` on Windows (a backslash path breaks in
 * Git Bash; PowerShell and Python take `/`), in double quotes unless it holds only plain characters.
 */
export function shellPath(file, platform = process.platform, shell = shellKind(platform)) {
  const text = slashes(file, platform)
  if (/^[\w./:@%+=,-]+$/.test(text)) return text
  return `"${shell === "powershell" ? text : text.replace(/["$`\\]/g, "\\$&")}"`
}

const SHELL_LINES = {
  posix: "The shell is zsh or bash.",
  bash: "The shell is Git Bash: paths with `/`, in double quotes.",
  powershell: "The shell is PowerShell: join commands with `;`, not `&&`. A quoted path is called with `&` before it (`& \"…python.exe\" …`).",
}

/**
 * Copies the skill and writes this machine's paths into it. A copy from a newer package stays,
 * as long as it names the same environment. A copy opencode4brain 0.18.0 put there (its marker)
 * is taken over, also when that plugin wrote it after this one.
 */
export function installSkill({ root = packageRoot, config = configDirectory(), envDir = pythonEnvDirectory(), platform = process.platform,
  shell = shellKind(platform), version = packageVersion(root), packages = readPackages(root) } = {}) {
  const source = path.join(root, "skills", SKILL)
  if (!fs.existsSync(path.join(source, "SKILL.md"))) return { changed: false, missing: true }
  const target = path.join(config, "skills", SKILL)
  const marker = path.join(target, MARKER)
  const legacy = path.join(target, LEGACY_MARKER)
  let installed = []
  try { installed = fs.readFileSync(marker, "utf8").split("\n") } catch {}
  if (fs.existsSync(path.join(target, "SKILL.md")) && !fs.existsSync(legacy) && installed[1] === envDir && installed[2] === shell && compareVersions(installed[0], version) >= 0) {
    return { changed: false, version: installed[0] }
  }
  fs.mkdirSync(target, { recursive: true })
  fs.cpSync(source, target, { recursive: true, force: true })
  const quote = (file) => shellPath(file, platform, shell)
  const dir = videoDir(envDir)
  // __PYTHON__ and __VIDEO__ stand in commands; __SCRIPTS__ and __STATUS__ name files to read.
  const fill = (text) => text
    .replaceAll("__PYTHON__", quote(venvPython(path.join(dir, "venv"), platform)))
    .replaceAll("__VIDEO__", quote(path.join(target, "scripts", "video.py")))
    .replaceAll("__SCRIPTS__", slashes(path.join(target, "scripts"), platform))
    .replaceAll("__VOICE__", quote(path.join(dir, "voice", packages.voice.model + ".onnx")))
    .replaceAll("__STATUS__", slashes(path.join(dir, "status.json"), platform))
    .replaceAll("__SHELL__", SHELL_LINES[shell] || SHELL_LINES.posix)
  for (const file of ["SKILL.md", path.join("references", "explainer-videos.md"), path.join("references", "html-explainers.md"), path.join("references", "diagrams.md")]) {
    const full = path.join(target, file)
    if (fs.existsSync(full)) fs.writeFileSync(full, fill(fs.readFileSync(full, "utf8")))
  }
  fs.writeFileSync(marker, version + "\n" + envDir + "\n" + shell + "\n")
  fs.rmSync(legacy, { force: true })
  return { changed: true, version, previous: installed[0] || "" }
}

function run(command, args, { timeoutMs = 900000, input, env } = {}) {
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

function sha256(file) {
  return new Promise((resolve, reject) => {
    const hash = createHash("sha256")
    fs.createReadStream(file).on("data", (chunk) => hash.update(chunk)).on("error", reject).on("end", () => resolve(hash.digest("hex")))
  })
}

// The repository is public and a release file comes from its open address. Only if that address
// refuses is the user's GitHub access used: from the environment, Git's credential store, then the
// GitHub CLI, sent to api.github.com only.
async function githubToken(env = process.env) {
  if (env.GH_TOKEN || env.GITHUB_TOKEN) return env.GH_TOKEN || env.GITHUB_TOKEN
  const quiet = { timeoutMs: 8000 }
  try {
    const answer = await run("git", ["credential", "fill"], { ...quiet, input: "protocol=https\nhost=github.com\n\n", env: { ...env, GIT_TERMINAL_PROMPT: "0" } })
    const found = /^password=(.+)$/m.exec(answer)
    if (found) return found[1].trim()
  } catch {}
  try {
    return (await run("gh", ["auth", "token"], quiet)).trim()
  } catch {}
  return ""
}

// Written beside its place and moved there when complete: a half download is never taken for a
// whole one. A failure of the stream is a rejection here, never an uncaught error of opencode.
async function save(response, file) {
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
 * The package file of one part, checked against its checksum. `source` is a folder or a base URL;
 * without it the file comes from the GitHub release `video-<part>-v<version>`.
 */
async function obtain(part, entry, version, { source, dir, fetchImpl = fetch, env = process.env }) {
  const check = async (file) => {
    if ((await sha256(file)) !== entry.sha256) throw new Error(`Prüfsumme von ${entry.name} stimmt nicht`)
    return file
  }
  if (source && !/^https?:\/\//i.test(source)) {
    const local = path.join(source, entry.name)
    if (!fs.existsSync(local)) throw new Error(`${entry.name} fehlt in ${source}`)
    return check(local)
  }
  const downloads = path.join(dir, "downloads")
  fs.mkdirSync(downloads, { recursive: true })
  const file = path.join(downloads, entry.name)
  if (fs.existsSync(file)) {
    try {
      return await check(file)
    } catch {
      fs.rmSync(file, { force: true })
    }
  }
  const tag = `video-${part}-v${version}`
  if (source) {
    await save(await fetchImpl(source.replace(/\/+$/, "") + "/" + entry.name), file)
    return check(file)
  }
  const open = await fetchImpl(`https://github.com/${REPO}/releases/download/${tag}/${entry.name}`)
  if (open.ok) {
    await save(open, file)
    return check(file)
  }
  const token = await githubToken(env)
  if (!token) throw new Error(`${entry.name} ist auf GitHub nicht ohne Anmeldung abrufbar (HTTP ${open.status}) und es wurde kein GitHub-Zugang gefunden`)
  const headers = { Authorization: "Bearer " + token, "X-GitHub-Api-Version": "2022-11-28", "User-Agent": NAME }
  const release = await fetchImpl(`https://api.github.com/repos/${REPO}/releases/tags/${tag}`, { headers: { ...headers, Accept: "application/vnd.github+json" } })
  if (!release.ok) throw new Error(`Veröffentlichung ${tag} nicht gefunden (HTTP ${release.status})`)
  const asset = ((await release.json()).assets || []).find((item) => item.name === entry.name)
  if (!asset) throw new Error(`${entry.name} fehlt in der Veröffentlichung ${tag}`)
  await save(await fetchImpl(asset.url, { headers: { ...headers, Accept: "application/octet-stream" } }), file)
  return check(file)
}

// bsdtar unpacks zip and keeps permissions and links. Windows ships it as System32\tar.exe; a
// `tar` from Git for Windows earlier in PATH is GNU tar and cannot read zip.
function tar(platform = process.platform, env = process.env) {
  if (platform === "win32") {
    const system = path.join(env.SystemRoot || env.windir || "C:\\Windows", "System32", "tar.exe")
    return fs.existsSync(system) ? system : "tar"
  }
  return fs.existsSync("/usr/bin/tar") ? "/usr/bin/tar" : "tar"
}

async function unpack(zip, target, platform) {
  fs.rmSync(target, REMOVE)
  fs.mkdirSync(target, { recursive: true })
  await run(tar(platform), ["-xf", zip, "-C", target])
}

// Removing or renaming a folder a program still reads (Windows) fails at first; later it works.
const REMOVE = { recursive: true, force: true, maxRetries: 8, retryDelay: 250 }

async function rename(from, to) {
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

// What an earlier run left behind when its process ended in the middle.
function tidy(dir) {
  let names = []
  try { names = fs.readdirSync(dir) } catch {}
  for (const name of names) {
    if (!/^(venv\.new|venv\.old|libs\.new|voice\.new)(\.|$)/.test(name)) continue
    try { fs.rmSync(path.join(dir, name), { recursive: true, force: true, maxRetries: 2, retryDelay: 100 }) } catch {}
  }
}

// One lock file per folder across opencode processes; one taken over when its process is gone,
// it is older than half an hour, or it carries this process's number (only left over).
function lockAlive(file) {
  try {
    const pid = Number(fs.readFileSync(file, "utf8"))
    if (!(pid > 0) || pid === process.pid || Date.now() - fs.statSync(file).mtimeMs >= 1800000) return false
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}

function lock(dir) {
  const file = path.join(dir, ".lock")
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      fs.writeFileSync(file, String(process.pid), { flag: "wx" })
      return () => fs.rmSync(file, { force: true })
    } catch {
      if (lockAlive(file)) return null
      fs.rmSync(file, { force: true })
    }
  }
  return null
}

// Shared with opencode4brain up to 0.18.0, which ran this setup itself: hangs on globalThis
// because each copy of the module (one per project) has its own variables.
const RUNNING = (globalThis.__opencode4brainVideoSetup ??= new Map())

/** True while opencode4brain sets its environment up, in this process or in another one. */
export function officeBusy(envDir) {
  const running = globalThis.__opencode4brainOfficeSetup
  if (running && running.get && running.get(envDir)) return true
  return lockAlive(path.join(envDir, ".lock"))
}

/** opencode4brain's Python is there and complete. */
export function officeReady(envDir, platform = process.platform) {
  return fs.existsSync(basePython(envDir, platform)) && !!readJSON(path.join(envDir, "versions.json")).python && !officeBusy(envDir)
}

/**
 * Waits for opencode4brain's environment: while it is being set up, and at first for `grace`
 * rounds in case that plugin has not started yet. Resolves true when its Python is there. The
 * timer does not hold the process: a short command (`opencode plugin list`) ends at once.
 */
export async function waitForOffice(envDir, { platform = process.platform, interval = 15000, grace = 4, limit = 240, hold = false } = {}) {
  for (let round = 0; ; round++) {
    const running = globalThis.__opencode4brainOfficeSetup && globalThis.__opencode4brainOfficeSetup.get && globalThis.__opencode4brainOfficeSetup.get(envDir)
    if (running) {
      try { await running } catch {}
    }
    if (officeReady(envDir, platform)) return true
    if (round >= limit || (round >= grace && !officeBusy(envDir))) return false
    await new Promise((resolve) => {
      const timer = setTimeout(resolve, interval)
      if (!hold && timer.unref) timer.unref()
    })
  }
}

const WAITING_HINT = "Die Video-Umgebung baut auf der Python-Umgebung des Plugins opencode4brain (python-env) auf. "
  + "Sie fehlt noch oder wird gerade eingerichtet; danach opencode neu starten."

/**
 * Sets up what is missing or older than named. Resolves with the state; never throws.
 *   ready        nothing to do, or done
 *   unsupported  no package for this platform
 *   waiting      opencode4brain's Python is not there (yet)
 *   busy         another process is setting up
 *   failed       see `error`, also written to status.json for the skill
 */
export function ensure(options = {}) {
  const envDir = options.envDir || pythonEnvDirectory()
  const running = RUNNING.get(envDir)
  if (running) return running
  const work = ensureOnce({ ...options, envDir }).finally(() => RUNNING.delete(envDir))
  RUNNING.set(envDir, work)
  return work
}

async function ensureOnce({ packages = readPackages(), envDir = pythonEnvDirectory(), platform = process.platform, arch = process.arch,
  source = "", fetchImpl = fetch, env = process.env } = {}) {
  const key = platformKey(platform, arch)
  if (!key || !packages.libs.files || !packages.libs.files[key] || !packages.voice.files || !packages.voice.files.all) return { state: "unsupported" }
  const dir = videoDir(envDir)
  const statusFile = path.join(dir, "status.json")
  let need = needed(envDir, packages, platform)
  if (!need.libs && !need.voice) return { state: "ready", changed: false, versions: need.installed }
  if (!need.python || !fs.existsSync(basePython(envDir, platform))) {
    try {
      fs.mkdirSync(dir, { recursive: true })
      writeJSON(statusFile, { state: "waiting", hint: WAITING_HINT, at: new Date().toISOString() })
    } catch {}
    return { state: "waiting" }
  }
  let unlock = null
  try {
    fs.mkdirSync(dir, { recursive: true })
    unlock = lock(dir)
    if (!unlock) return { state: "busy" }
    need = needed(envDir, packages, platform)   // another process may just have finished
    if (!need.libs && !need.voice) return { state: "ready", changed: false, versions: need.installed }
    const started = new Date().toISOString()
    const step = (text) => writeJSON(statusFile, { state: "installing", step: text, started })
    const versions = { python: need.installed.python, libs: need.installed.libs, voice: need.installed.voice }
    const get = (part, entry, version) => obtain(part, entry, version, { source, dir, fetchImpl, env })
    const record = () => writeJSON(path.join(dir, "versions.json"), versions)

    if (need.voice) {
      step("Stimme wird geholt")
      const zip = await get("voice", packages.voice.files.all, packages.voice.version)
      step("Stimme wird entpackt")
      const fresh = path.join(dir, `voice.new.${process.pid}`)
      await unpack(zip, fresh, platform)
      if (!fs.existsSync(path.join(fresh, packages.voice.model + ".onnx"))) throw new Error("Die Stimme fehlt im Paket")
      fs.rmSync(path.join(dir, "voice"), REMOVE)
      await rename(fresh, path.join(dir, "voice"))
      versions.voice = packages.voice.version
      record()
    }
    if (need.libs) {
      step("Video-Bibliotheken werden geholt")
      const zip = await get("libs", packages.libs.files[key], packages.libs.version)
      step("Video-Bibliotheken werden installiert")
      tidy(dir)
      const mark = `${process.pid}.${Date.now().toString(36)}`
      const wheels = path.join(dir, "libs.new." + mark)
      const fresh = path.join(dir, "venv.new." + mark)
      const venv = path.join(dir, "venv")
      const old = path.join(dir, "venv.old." + mark)
      const imports = ["-c", "import " + MODULES]
      await unpack(zip, wheels, platform)
      await run(basePython(envDir, platform), ["-m", "venv", fresh])
      await run(venvPython(fresh, platform), ["-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-index",
        "--find-links", path.join(wheels, "wheels"), "-r", path.join(wheels, "requirements.txt")])
      await run(venvPython(fresh, platform), imports, { timeoutMs: 180000 })
      step("Video-Bibliotheken werden eingesetzt")
      const had = fs.existsSync(venv)
      if (had) await rename(venv, old)
      try {
        await rename(fresh, venv)
        await run(venvPython(venv, platform), imports, { timeoutMs: 180000 })
      } catch (error) {
        try {
          fs.rmSync(venv, REMOVE)
          if (had) fs.renameSync(old, venv)
        } catch {}
        throw error
      }
      versions.libs = packages.libs.version
      versions.python = need.python
      record()
      for (const folder of [wheels, old]) {
        try { fs.rmSync(folder, REMOVE) } catch {}
      }
    }
    writeJSON(statusFile, { state: "ready", ...versions, at: new Date().toISOString() })
    try { fs.rmSync(path.join(dir, "downloads"), REMOVE) } catch {}
    return { state: "ready", changed: true, versions }
  } catch (error) {
    const message = String((error && error.message) || error)
    try {
      writeJSON(statusFile, { state: "failed", error: message, at: new Date().toISOString(),
        hint: "Beim nächsten Start von opencode wird es erneut versucht." })
    } catch {}
    return { state: "failed", error: message }
  } finally {
    if (unlock) unlock()
  }
}

/**
 * Plugin options: `{ "enabled": false }` (or OPENCODE4BRAIN_VIDEO=off) switches skill and
 * environment off; `{ "source": "<folder or URL>" }` (or OPENCODE4BRAIN_VIDEO_SOURCE) names where
 * the packages lie instead of GitHub.
 */
export function start(options = {}, env = process.env, { wait = {} } = {}) {
  const option = options && typeof options === "object" ? options : {}
  if (option.enabled === false || /^(off|0|false)$/i.test(env.OPENCODE4BRAIN_VIDEO || "")) return null
  if (!platformKey()) return null
  const envDir = pythonEnvDirectory(env)
  try {
    installSkill({ config: configDirectory(env), envDir })
  } catch {
    // Without the skill the model only does not know about videos.
  }
  const source = (typeof option.source === "string" && option.source) || env.OPENCODE4BRAIN_VIDEO_SOURCE || ""
  return waitForOffice(envDir, wait).then(() => ensure({ envDir, source, env })).catch(() => null)
}

/**
 * True when opencode.json names a package install of this plugin (Git or registry).
 * Searched in the raw text, so comments in the file do not matter.
 */
export function packageInstallConfigured(config = configDirectory()) {
  for (const name of ["opencode.json", "opencode.jsonc"]) {
    let text = ""
    try {
      text = fs.readFileSync(path.join(config, name), "utf8")
    } catch {
      continue
    }
    for (const match of text.matchAll(/"((?:\\.|[^"\\])*)"/g)) {
      const value = match[1]
      if (/^(?:[./~]|[A-Za-z]:[\\/]|file:)/.test(value)) continue
      if (/::path:make-it-click$/.test(value) || /^(?:npm:)?opencode-make-it-click(?:@|$)/.test(value)) return true
    }
  }
  return false
}

/**
 * A plugin folder under plugins/ (install.sh) loads beside a package install of the same plugin;
 * opencode then runs only the folder. Once opencode.json names a package install, the folder is
 * moved out of plugins/ and kept as a backup.
 */
export function retireLocalCopy({ root = packageRoot, config = configDirectory() } = {}) {
  for (const folder of ["plugins", "plugin"]) {
    const local = path.join(config, folder, NAME)
    let same = false
    try {
      same = fs.realpathSync(local) === fs.realpathSync(root)
    } catch {
      continue
    }
    if (same && !packageInstallConfigured(config)) continue
    try {
      if (JSON.parse(fs.readFileSync(path.join(local, "package.json"), "utf8")).name !== NAME) continue
      const backup = path.join(config, `${NAME}.local-copy-${Date.now()}`)
      fs.renameSync(local, backup)
      return backup
    } catch {
      // Unreadable or locked (Windows): leave it; `opencode plugin list` shows two entries.
    }
  }
  return ""
}

export default {
  id: NAME,
  async setup(ctx) {
    try {
      void start(ctx && ctx.options)
      retireLocalCopy()
    } catch {
      // Never keeps opencode from starting.
    }
  },
}
