// The environment the translations run in, set up by this plugin in the background (as make-it-click
// does for videos): python-env/uebersetzungen inside opencode4brain's Python environment.
//
//   venv/        built from opencode4brain's Python with the wheels of this platform: PyMuPDF (PDF,
//                pictures, scans; commercially licensed), fontTools, and on Windows faster-whisper
//                (speech to text) and winrt (Windows' own text recognition)
//   bin/         macOS: brain-erkennen (Apple's on-device speech and text recognition)
//   modelle/     the Whisper model (small, int8), here in advance so a recording starts at once (Windows;
//                a Mac where Apple's speech recognition has no models or not the language)
//   status.json  what the skill and brain-setup read; versions.json what is installed
//
// Each part has its own version (packages.json); only a part that is older than named, or whose
// Python changed, is fetched again, checked against its checksum, unpacked beside the old one and
// swapped in. Nothing of it runs while a job is not running: programs and models are loaded by a
// short-lived process per job (brain-setup) and are gone when it ends.
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const NAME = "opencode-uebersetzungen"
const REPO = "alexioklini/opencode4brain"
const PARTS = ["libs", "helper", "model"]
const IMPORTS = { macos_arm64: "pymupdf, fontTools, faster_whisper, ctranslate2", win_amd64: "pymupdf, fontTools, faster_whisper, ctranslate2, winrt.windows.media.ocr" }
const REMOVE = { recursive: true, force: true, maxRetries: 8, retryDelay: 250 }

/** Versions and files of the parts (packages.json, built by build.mjs). */
export function readPackages(root = packageRoot) {
  const spec = JSON.parse(fs.readFileSync(path.join(root, "packages.json"), "utf8"))
  const out = {}
  for (const part of PARTS) out[part] = { ...(spec[part] || {}), files: (spec[part] && spec[part].files) || {} }
  return out
}

export function platformKey(platform = process.platform, arch = process.arch) {
  if (platform === "darwin" && arch === "arm64") return "macos_arm64"
  // Windows on ARM: the x64 packages through Windows 11's emulation, as for the Office Python.
  if (platform === "win32" && (arch === "x64" || arch === "arm64")) return "win_amd64"
  return ""
}

export function pythonEnvDirectory(env = process.env, home = os.homedir(), platform = process.platform) {
  if (env.OPENCODE_PYTHON_ENV) return env.OPENCODE_PYTHON_ENV
  if (env.XDG_CONFIG_HOME) return path.join(env.XDG_CONFIG_HOME, "opencode", "python-env")
  if (platform === "win32" && env.APPDATA) return path.join(env.APPDATA, "opencode", "python-env")
  return path.join(home, ".config", "opencode", "python-env")
}

export const ueDir = (envDir) => path.join(envDir, "uebersetzungen")
const venvPython = (venv, platform = process.platform) => platform === "win32" ? path.join(venv, "Scripts", "python.exe") : path.join(venv, "bin", "python")
const basePython = (envDir, platform = process.platform) => platform === "win32" ? path.join(envDir, "python", "python.exe") : path.join(envDir, "python", "bin", "python3")

export function compareVersions(a, b) {
  const parts = (value) => String(value || "").trim().split(/[.+-]/).slice(0, 3).map((part) => Number.parseInt(part, 10) || 0)
  const left = parts(a), right = parts(b)
  for (let i = 0; i < 3; i++) if (left[i] !== right[i]) return left[i] < right[i] ? -1 : 1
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

/** The parts this platform has (a part without a file for it is not wanted here). */
export function wantedParts(packages, key) {
  return PARTS.filter((part) => packages[part].files[key] || packages[part].files.all)
}

/** What has to be set up. */
export function needed(envDir, packages = readPackages(), platform = process.platform, key = platformKey(platform)) {
  const dir = ueDir(envDir)
  const installed = readJSON(path.join(dir, "versions.json"))
  const python = readJSON(path.join(envDir, "versions.json")).python
  const want = wantedParts(packages, key)
  const need = {}
  for (const part of want) need[part] = compareVersions(installed[part], packages[part].version) < 0
  if (want.includes("libs") && (!python || installed.python !== python || !fs.existsSync(venvPython(path.join(dir, "venv"), platform)))) need.libs = true
  if (want.includes("helper") && !fs.existsSync(path.join(dir, "bin", "brain-erkennen"))) need.helper = true
  if (want.includes("model") && !fs.existsSync(path.join(dir, "modelle", packages.model.name || "", "model.bin"))) need.model = true
  return { need, python, installed, any: Object.values(need).some(Boolean) }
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

async function save(response, file) {
  if (!response.ok || !response.body) throw new Error(`HTTP ${response.status}`)
  const temp = `${file}.${process.pid}.${Math.random().toString(36).slice(2, 8)}.part`
  const stream = fs.createWriteStream(temp)
  let failed = null
  stream.on("error", (error) => { failed = failed || error })
  try {
    for await (const chunk of response.body) {
      if (failed) throw failed
      if (!stream.write(chunk)) {
        await new Promise((resolve) => {
          const done = () => { stream.off("drain", done); stream.off("error", done); resolve() }
          stream.on("drain", done)
          stream.on("error", done)
        })
      }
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

/** A part's file, checked: from `source` (folder or base URL) or the GitHub release uebersetzungen-<part>-v<version>. */
export async function obtain(part, entry, version, { source = "", dir, fetchImpl = fetch } = {}) {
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
    try { return await check(file) } catch { fs.rmSync(file, { force: true }) }
  }
  const url = source ? source.replace(/\/+$/, "") + "/" + entry.name
    : entry.url || `https://github.com/${REPO}/releases/download/uebersetzungen-${part}-v${version}/${entry.name}`
  await save(await fetchImpl(url), file)
  return check(file)
}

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

// Swaps a fresh folder in for an old one; the old one comes back if that fails.
async function swap(fresh, target) {
  const old = target + ".old." + process.pid
  const had = fs.existsSync(target)
  if (had) await rename(target, old)
  try {
    await rename(fresh, target)
  } catch (error) {
    if (had) try { fs.renameSync(old, target) } catch {}
    throw error
  }
  if (had) try { fs.rmSync(old, REMOVE) } catch {}
}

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

/** opencode4brain's Python is there and not being set up. */
export function officeReady(envDir, platform = process.platform) {
  const running = globalThis.__opencode4brainOfficeSetup
  if (running && running.get && running.get(envDir)) return false
  return fs.existsSync(basePython(envDir, platform)) && !!readJSON(path.join(envDir, "versions.json")).python && !lockAlive(path.join(envDir, ".lock"))
}

export async function waitForOffice(envDir, { platform = process.platform, interval = 15000, grace = 4, limit = 240 } = {}) {
  for (let round = 0; ; round++) {
    if (officeReady(envDir, platform)) return true
    if (round >= limit || (round >= grace && !lockAlive(path.join(envDir, ".lock")))) return false
    await new Promise((resolve) => { const t = setTimeout(resolve, interval); if (t.unref) t.unref() })
  }
}

const RUNNING = (globalThis.__opencodeUebersetzungenSetup ??= new Map())

/**
 * Sets up what is missing or older than named. Resolves with the state; never throws:
 * ready, unsupported, waiting (no Python of opencode4brain yet), busy, failed.
 */
export function ensure(options = {}) {
  const envDir = options.envDir || pythonEnvDirectory()
  if (RUNNING.get(envDir)) return RUNNING.get(envDir)
  const work = ensureOnce({ ...options, envDir }).finally(() => RUNNING.delete(envDir))
  RUNNING.set(envDir, work)
  return work
}

async function ensureOnce({ packages = readPackages(), envDir, platform = process.platform, arch = process.arch, source = "",
  fetchImpl = fetch, afterHelper = prepareSpeech } = {}) {
  const key = platformKey(platform, arch)
  if (!key || !wantedParts(packages, key).length) return { state: "unsupported" }
  const dir = ueDir(envDir)
  const statusFile = path.join(dir, "status.json")
  let state = needed(envDir, packages, platform, key)
  if (!state.any) return { state: "ready", changed: false, versions: state.installed }
  if (state.need.libs && (!state.python || !fs.existsSync(basePython(envDir, platform)))) {
    fs.mkdirSync(dir, { recursive: true })
    writeJSON(statusFile, { state: "waiting", at: new Date().toISOString() })
    return { state: "waiting" }
  }
  let unlock = null
  try {
    fs.mkdirSync(dir, { recursive: true })
    unlock = lock(dir)
    if (!unlock) return { state: "busy" }
    state = needed(envDir, packages, platform, key)
    const versions = { ...state.installed }
    const step = (text) => writeJSON(statusFile, { state: "installing", step: text, at: new Date().toISOString() })
    const record = () => writeJSON(path.join(dir, "versions.json"), versions)
    const get = (part) => obtain(part, packages[part].files[key] || packages[part].files.all, packages[part].version, { source, dir, fetchImpl })
    const mark = `${process.pid}.${Date.now().toString(36)}`
    if (state.need.model) {
      step("Sprachmodell wird geholt")
      const fresh = path.join(dir, "modelle.new." + mark)
      await unpack(await get("model"), fresh, platform)
      if (!fs.existsSync(path.join(fresh, packages.model.name, "model.bin"))) throw new Error("Das Sprachmodell fehlt im Paket")
      await swap(fresh, path.join(dir, "modelle"))
      versions.model = packages.model.version
      record()
    }
    if (state.need.helper) {
      step("Erkennung wird eingerichtet")
      const fresh = path.join(dir, "bin.new." + mark)
      await unpack(await get("helper"), fresh, platform)
      if (!fs.existsSync(path.join(fresh, "brain-erkennen"))) throw new Error("brain-erkennen fehlt im Paket")
      fs.chmodSync(path.join(fresh, "brain-erkennen"), 0o755)
      await swap(fresh, path.join(dir, "bin"))
      versions.helper = packages.helper.version
      record()
      await afterHelper(path.join(dir, "bin", "brain-erkennen"), packages.helper.languages || ["de-DE", "en-US"]).catch(() => {})
    }
    if (state.need.libs) {
      step("Bibliotheken werden installiert")
      const wheels = path.join(dir, "libs.new." + mark)
      const fresh = path.join(dir, "venv.new." + mark)
      await unpack(await get("libs"), wheels, platform)
      await run(basePython(envDir, platform), ["-m", "venv", fresh])
      await run(venvPython(fresh, platform), ["-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-index",
        "--find-links", path.join(wheels, "wheels"), "-r", path.join(wheels, "requirements.txt")])
      await run(venvPython(fresh, platform), ["-c", "import " + IMPORTS[key]], { timeoutMs: 180000 })
      await swap(fresh, path.join(dir, "venv"))
      try { fs.rmSync(wheels, REMOVE) } catch {}
      versions.libs = packages.libs.version
      versions.python = state.python
      record()
    }
    writeJSON(statusFile, { state: "ready", ...versions, at: new Date().toISOString() })
    try { fs.rmSync(path.join(dir, "downloads"), REMOVE) } catch {}
    return { state: "ready", changed: true, versions }
  } catch (error) {
    const message = String((error && error.message) || error)
    try { writeJSON(statusFile, { state: "failed", error: message, at: new Date().toISOString() }) } catch {}
    return { state: "failed", error: message }
  } finally {
    if (unlock) unlock()
  }
}

/** macOS: Apple's speech models of the languages are put on the Mac now, not at the first recording. */
export async function prepareSpeech(helper, languages) {
  for (const language of languages) await run(helper, ["vorbereiten", language], { timeoutMs: 600000 })
}
