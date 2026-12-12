// The program brain-mail for this platform, fetched by this plugin in the background (as
// uebersetzungen/umgebung.js fetches its helper):
//
//   <configDir>/mail-kalender/bin/brain-mail[.exe]   the program the skill calls
//   <configDir>/mail-kalender/status.json            what the skill reads while it is not there
//   <configDir>/mail-kalender/versions.json          the version installed
//
// The program has its own version (packages.json, filled by build.mjs). It is fetched only when the
// installed one is older or missing, from the release mail-kalender-bin-v<version> of this
// repository (or OPENCODE4BRAIN_MAIL_SOURCE: a folder or base URL), checked against its checksum,
// unpacked beside the old one and swapped in whole. Nothing of it keeps running: the skill starts
// one short process per command. Never throws; a failure is written to status.json.
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const REPO = "alexioklini/opencode4brain"
const REMOVE = { recursive: true, force: true, maxRetries: 8, retryDelay: 250 }

export function configDirectory(env = process.env, home = os.homedir()) {
  return env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

export const programDir = (config) => path.join(config, "mail-kalender")
export const programName = (platform = process.platform) => (platform === "win32" ? "brain-mail.exe" : "brain-mail")
export const programPath = (config, platform = process.platform) => path.join(programDir(config), "bin", programName(platform))
export const statusPath = (config) => path.join(programDir(config), "status.json")

/** The program's version and its files per platform (packages.json). */
export function readPackages(root = packageRoot) {
  const spec = JSON.parse(fs.readFileSync(path.join(root, "packages.json"), "utf8"))
  return { ...(spec.program || {}), files: (spec.program && spec.program.files) || {} }
}

/** The file of this platform; Windows on ARM takes the x64 one when there is no ARM64 file. */
export function platformKey(platform = process.platform, arch = process.arch, files = null) {
  let key = ""
  if (platform === "darwin" && (arch === "arm64" || arch === "x64")) key = `darwin-${arch}`
  if (platform === "win32" && (arch === "x64" || arch === "arm64")) key = `windows-${arch}`
  if (files && key && !files[key] && key === "windows-arm64" && files["windows-x64"]) return "windows-x64"
  return key
}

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
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file + ".tmp", JSON.stringify(data) + "\n")
  fs.renameSync(file + ".tmp", file)
}

/** True while the program is missing or older than packages.json names. */
export function needed(config, packages = readPackages(), platform = process.platform) {
  const installed = readJSON(path.join(programDir(config), "versions.json")).program
  return !fs.existsSync(programPath(config, platform)) || compareVersions(installed, packages.version) < 0
}

function run(command, args, { timeoutMs = 120000 } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: ["ignore", "pipe", "pipe"], windowsHide: true })
    let out = "", err = ""
    child.stdout.on("data", (chunk) => { out = (out + chunk).slice(-4000) })
    child.stderr.on("data", (chunk) => { err = (err + chunk).slice(-4000) })
    const timer = setTimeout(() => child.kill(), timeoutMs)
    child.on("error", (error) => { clearTimeout(timer); reject(error) })
    child.on("close", (code) => {
      clearTimeout(timer)
      if (code === 0) resolve(out)
      else reject(new Error(`${path.basename(command)} endete mit ${code}: ${(err || out).trim().split("\n").slice(-2).join(" ")}`))
    })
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

/** The zip of this platform, checked: from `source` (folder or base URL) or the GitHub release. */
export async function obtain(entry, version, { source = "", dir, fetchImpl = fetch } = {}) {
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
    : entry.url || `https://github.com/${REPO}/releases/download/mail-kalender-bin-v${version}/${entry.name}`
  await save(await fetchImpl(url), file)
  return check(file)
}

// tar of the system unpacks zip files: bsdtar on macOS, tar.exe on Windows 10 and later.
function tar(platform = process.platform, env = process.env) {
  if (platform === "win32") {
    const system = path.join(env.SystemRoot || env.windir || "C:\\Windows", "System32", "tar.exe")
    return fs.existsSync(system) ? system : "tar"
  }
  return fs.existsSync("/usr/bin/tar") ? "/usr/bin/tar" : "tar"
}

async function rename(from, to) {
  for (let attempt = 0; ; attempt++) {
    try {
      fs.renameSync(from, to)
      return
    } catch (error) {
      // Windows: a running brain-mail.exe (a command of a chat) holds the old folder for a moment.
      if (attempt >= 40 || !["EPERM", "EBUSY", "EACCES", "ENOTEMPTY"].includes(error && error.code)) throw error
      await new Promise((resolve) => setTimeout(resolve, 250))
    }
  }
}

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

function lock(dir) {
  const file = path.join(dir, ".lock")
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      fs.writeFileSync(file, String(process.pid), { flag: "wx" })
      return () => fs.rmSync(file, { force: true })
    } catch {
      try {
        const pid = Number(fs.readFileSync(file, "utf8"))
        if (pid > 0 && pid !== process.pid && Date.now() - fs.statSync(file).mtimeMs < 600000) {
          process.kill(pid, 0)
          return null
        }
      } catch {}
      fs.rmSync(file, { force: true })
    }
  }
  return null
}

const RUNNING = (globalThis.__opencodeMailKalenderSetup ??= new Map())

/**
 * Puts the program of this platform in place when it is missing or older. Resolves with the state;
 * never throws: ready, unsupported, busy, failed.
 */
export function ensure(options = {}) {
  const config = options.config || configDirectory()
  if (RUNNING.get(config)) return RUNNING.get(config)
  const work = ensureOnce({ ...options, config }).finally(() => RUNNING.delete(config))
  RUNNING.set(config, work)
  return work
}

async function ensureOnce({ packages = readPackages(), config, platform = process.platform, arch = process.arch, source = "",
  fetchImpl = fetch, probe = true } = {}) {
  const key = platformKey(platform, arch, packages.files)
  const entry = packages.files[key]
  const dir = programDir(config)
  if (!key || !entry) return { state: "unsupported" }
  if (!needed(config, packages, platform)) return { state: "ready", changed: false, version: packages.version }
  let unlock = null
  try {
    fs.mkdirSync(dir, { recursive: true })
    unlock = lock(dir)
    if (!unlock) return { state: "busy" }
    writeJSON(statusPath(config), { state: "installing", at: new Date().toISOString() })
    const zip = await obtain(entry, packages.version, { source, dir, fetchImpl })
    const fresh = path.join(dir, `bin.new.${process.pid}.${Date.now().toString(36)}`)
    fs.rmSync(fresh, REMOVE)
    fs.mkdirSync(fresh, { recursive: true })
    await run(tar(platform), ["-xf", zip, "-C", fresh])
    const program = path.join(fresh, programName(platform))
    if (!fs.existsSync(program)) throw new Error(`${programName(platform)} fehlt im Paket`)
    if (platform !== "win32") fs.chmodSync(program, 0o755)
    // It has to start here (a wrong file for the platform, a blocked download) before it is used.
    if (probe) {
      const said = (await run(program, ["version"], { timeoutMs: 30000 })).trim()
      if (said !== packages.version) throw new Error(`brain-mail meldet ${said || "nichts"} statt ${packages.version}`)
    }
    await swap(fresh, path.join(dir, "bin"))
    writeJSON(path.join(dir, "versions.json"), { program: packages.version })
    writeJSON(statusPath(config), { state: "ready", version: packages.version, at: new Date().toISOString() })
    try { fs.rmSync(path.join(dir, "downloads"), REMOVE) } catch {}
    return { state: "ready", changed: true, version: packages.version }
  } catch (error) {
    const message = String((error && error.message) || error)
    try { writeJSON(statusPath(config), { state: "failed", error: message, at: new Date().toISOString() }) } catch {}
    return { state: "failed", error: message }
  } finally {
    if (unlock) unlock()
  }
}
