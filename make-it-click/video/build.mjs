// Builds the packages the make-it-click skill makes explainer videos with: the libraries as
// wheels (one package per platform) and the voice (one package for all). The Python they run
// on is the office one of opencode4brain (../office/packages.json). Nothing here runs on a user's machine.
//
// Run from make-it-click/ (npm run video-packages); release/ is the repository's.
//   node video/build.mjs            -> ../release/video/video-libs-<v>-<platform>.zip
//                                      ../release/video/video-voice-<v>.zip
//                                      ../release/video/SHA256SUMS, and the checksums in video/packages.json
//   node video/build.mjs --lock     -> video/requirements.lock from video/requirements.in (then build)
//   node video/build.mjs --force    -> rebuild packages that are already there
//
// Needs on the build machine (a Mac with Apple silicon): uv, python3 with pip, zip, the office
// Python (~/.config/opencode/python-env/python) and Homebrew's cairo with pkg-config: pycairo has
// no wheel for macOS and is built here, with cairo and its libraries put into the wheel (delocate).
// A package that was published must not be rebuilt under the same version: raise it first.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
// The repository: the office packages and release/ lie there, beside this plugin's folder.
const root = path.dirname(path.dirname(here))
const out = path.join(root, "release", "video")
const cache = path.join(out, "cache")
const packagesFile = path.join(here, "packages.json")
const packages = JSON.parse(fs.readFileSync(packagesFile, "utf8"))
const office = JSON.parse(fs.readFileSync(path.join(root, "office", "packages.json"), "utf8"))
const force = process.argv.includes("--force")
const cpython = office.python.cpython
const minor = cpython.split(".").slice(0, 2).join(".")

const PLATFORMS = {
  macos_arm64: { triple: "aarch64-apple-darwin", pip: [`macosx_${packages.libs.macos.replace(".", "_")}_arm64`] },
  win_amd64: { triple: "x86_64-pc-windows-msvc", pip: ["win_amd64"] },
}

const run = (command, args, options = {}) => execFileSync(command, args, { stdio: ["ignore", "inherit", "inherit"], ...options })
const sha256 = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")
const zip = (folder, target) => {
  fs.rmSync(target, { force: true })
  run("zip", ["-qryX", target, "."], { cwd: folder })
}
const name = (line) => line.split("==")[0].trim().toLowerCase()

async function download(url, target, want) {
  if (!fs.existsSync(target)) {
    console.log("fetch", url)
    const response = await fetch(url)
    if (!response.ok) throw new Error(`${response.status} for ${url}`)
    fs.writeFileSync(target + ".part", Buffer.from(await response.arrayBuffer()))
    fs.renameSync(target + ".part", target)
  }
  if (want && sha256(target) !== want) throw new Error(`checksum of ${path.basename(target)} is not the one in video/packages.json`)
}

function lock() {
  run("uv", ["pip", "compile", path.join(here, "requirements.in"), "--universal", "--python-version", minor,
    "--no-annotate", "--custom-compile-command", "node video/build.mjs --lock", "-o", path.join(here, "requirements.lock"), "-q"])
  console.log("locked", path.join(here, "requirements.lock"))
}

// pycairo for macOS: built from its source with the office Python (the same CPython the devices
// run), against Homebrew's cairo; delocate copies cairo and everything it loads into the wheel.
function buildMacWheel(line, wheels) {
  const python = path.join(os.homedir(), ".config", "opencode", "python-env", "python", "bin", "python3")
  if (!fs.existsSync(python)) throw new Error("the office Python is missing: " + python)
  const raw = path.join(cache, "mac-raw")
  fs.rmSync(raw, { recursive: true, force: true })
  const brew = "/opt/homebrew"
  const env = {
    ...process.env,
    MACOSX_DEPLOYMENT_TARGET: packages.libs.macos,
    PKG_CONFIG_PATH: [`${brew}/lib/pkgconfig`, `${brew}/share/pkgconfig`, `${brew}/Library/Homebrew/os/mac/pkgconfig/${packages.libs.macos.split(".")[0]}`].join(":"),
  }
  run(python, ["-m", "pip", "wheel", "--quiet", "--disable-pip-version-check", "--no-deps", "--no-binary", name(line), "-w", raw, line], { env })
  const built = fs.readdirSync(raw).filter((file) => file.endsWith(".whl"))
  if (built.length !== 1) throw new Error("pycairo: expected one wheel, got " + built.join(", "))
  // Homebrew builds its libraries for the newest minor release (27.2 and later), but pip on macOS 11
  // and later only takes wheels tagged <major>_0: delocate may raise the target to what the
  // libraries name, and the wheel is tagged for the major release again afterwards.
  const fixed = path.join(cache, "mac-fixed")
  fs.rmSync(fixed, { recursive: true, force: true })
  run("uvx", ["--from", "delocate", "delocate-wheel", "-w", fixed, path.join(raw, built[0])], { env: { ...env, MACOSX_DEPLOYMENT_TARGET: packages.libs.macosLibraries || packages.libs.macos } })
  const [delocated] = fs.readdirSync(fixed).filter((file) => file.endsWith(".whl"))
  run("uvx", ["--from", "wheel", "wheel", "tags", "--remove", "--platform-tag", PLATFORMS.macos_arm64.pip[0], path.join(fixed, delocated)])
  const [tagged] = fs.readdirSync(fixed).filter((file) => file.endsWith(".whl"))
  fs.renameSync(path.join(fixed, tagged), path.join(wheels, tagged))
  for (const folder of [raw, fixed]) fs.rmSync(folder, { recursive: true, force: true })
}

function buildLibs(platform) {
  const file = `video-libs-${packages.libs.version}-${platform}.zip`
  const target = path.join(out, file)
  if (fs.existsSync(target) && !force) return file
  const stage = path.join(cache, "libs-" + platform)
  const wheels = path.join(stage, "wheels")
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(wheels, { recursive: true })
  const requirements = path.join(stage, "requirements.txt")
  run("uv", ["pip", "compile", path.join(here, "requirements.in"), "-c", path.join(here, "requirements.lock"), "--python-version", minor,
    "--python-platform", PLATFORMS[platform].triple, "--no-header", "--no-annotate", "-o", requirements, "-q"],
    { env: { ...process.env, MACOSX_DEPLOYMENT_TARGET: packages.libs.macos } })
  const lines = fs.readFileSync(requirements, "utf8").split("\n").filter((line) => line && !line.startsWith("#"))
  const fromSource = new Set(packages.libs.fromSource || [])
  const buildMac = new Set(platform === "macos_arm64" ? packages.libs.buildMac || [] : [])
  const binary = path.join(stage, "binary.txt")
  fs.writeFileSync(binary, lines.filter((line) => !fromSource.has(name(line)) && !buildMac.has(name(line))).join("\n") + "\n")
  const pip = ["-m", "pip", "--quiet", "--disable-pip-version-check"]
  run("python3", [...pip, "download", "--no-deps", "--only-binary=:all:",
    "--python-version", minor, "--implementation", "cp", "--abi", "cp" + minor.replace(".", ""),
    ...PLATFORMS[platform].pip.flatMap((tag) => ["--platform", tag]), "-d", wheels, "-r", binary])
  fs.rmSync(binary)
  for (const line of lines.filter((line) => fromSource.has(name(line)))) run("python3", [...pip, "wheel", "--no-deps", "-w", wheels, line])
  for (const line of lines.filter((line) => buildMac.has(name(line)))) buildMacWheel(line, wheels)
  const list = fs.readdirSync(wheels)
  const impure = list.filter((wheel) => [...fromSource].some((item) => wheel.toLowerCase().startsWith(item.replaceAll("-", "_") + "-")) && !wheel.endsWith("-none-any.whl"))
  if (impure.length) throw new Error("built from source but not pure Python: " + impure.join(", "))
  if (list.length !== lines.length) throw new Error(`${lines.length} requirements but ${list.length} wheels for ${platform}`)
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return file
}

// The voice is the same for every platform: the model and its settings, unchanged from the
// upstream folder, with the model card (licence CC0).
async function buildVoice() {
  const { version, model, upstream, sha256: sums = {} } = packages.voice
  const file = `video-voice-${version}.zip`
  const target = path.join(out, file)
  if (fs.existsSync(target) && !force) return file
  const stage = path.join(cache, "voice")
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(stage, { recursive: true })
  for (const part of [`${model}.onnx`, `${model}.onnx.json`, "MODEL_CARD"]) {
    const local = path.join(cache, part)
    await download(upstream + part, local, sums[part])
    sums[part] = sha256(local)
    fs.copyFileSync(local, path.join(stage, part))
  }
  packages.voice.sha256 = sums
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return file
}

if (process.argv.includes("--lock") || !fs.existsSync(path.join(here, "requirements.lock"))) lock()
fs.mkdirSync(cache, { recursive: true })
const sums = []
const record = (part, key, file) => {
  const full = path.join(out, file)
  const entry = { name: file, sha256: sha256(full), size: fs.statSync(full).size }
  packages[part].files = { ...(packages[part].files || {}), [key]: entry }
  sums.push(`${entry.sha256}  ${file}`)
  console.log(`${file}  ${(entry.size / 1048576).toFixed(1)} MB`)
}
for (const platform of Object.keys(PLATFORMS)) record("libs", platform, buildLibs(platform))
record("voice", "all", await buildVoice())
fs.writeFileSync(packagesFile, JSON.stringify(packages, null, 2) + "\n")
fs.writeFileSync(path.join(out, "SHA256SUMS"), sums.sort((a, b) => a.slice(66).localeCompare(b.slice(66))).join("\n") + "\n")
console.log("written", packagesFile, "and", path.join(out, "SHA256SUMS"))
