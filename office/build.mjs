// Builds the packages the office-files skill runs on: a standalone Python and the libraries
// as wheels, one pair per platform. Nothing here runs on a user's machine.
//
//   node office/build.mjs            -> release/office/office-python-<v>-<platform>.zip
//                                       release/office/office-libs-<v>-<platform>.zip
//                                       release/office/SHA256SUMS, and the checksums in office/packages.json
//   node office/build.mjs --lock     -> office/requirements.lock from office/requirements.in (then build)
//   node office/build.mjs --force    -> rebuild packages that are already there
//
// Needs on the build machine: uv, python3 with pip, tar, zip and the network.
// A package that was published must not be rebuilt under the same version: its checksum is what
// the plugin checks. Change requirements.in or the Python release -> raise the version in
// office/packages.json ("python" or "libs") first. A change for one platform only raises
// python.platformVersion[<platform>] (the other platforms keep their packages).
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.dirname(here)
const out = path.join(root, "release", "office")
const cache = path.join(out, "cache")
const packagesFile = path.join(here, "packages.json")
const packages = JSON.parse(fs.readFileSync(packagesFile, "utf8"))
const force = process.argv.includes("--force")

const PLATFORMS = {
  macos_arm64: { triple: "aarch64-apple-darwin", pip: [`macosx_${packages.libs.macos.replace(".", "_")}_arm64`] },
  win_amd64: { triple: "x86_64-pc-windows-msvc", pip: ["win_amd64"] },
}

const run = (command, args, options = {}) => execFileSync(command, args, { stdio: ["ignore", "inherit", "inherit"], ...options })
const sha256 = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")
const zip = (folder, target) => {
  fs.rmSync(target, { force: true })
  // -y keeps the symbolic links of the macOS Python (bin/python3 -> python3.12), -X leaves out extra fields.
  run("zip", ["-qryX", target, "."], { cwd: folder })
}

async function download(url, target) {
  if (fs.existsSync(target)) return
  console.log("fetch", url)
  const response = await fetch(url)
  if (!response.ok) throw new Error(`${response.status} for ${url}`)
  fs.writeFileSync(target + ".part", Buffer.from(await response.arrayBuffer()))
  fs.renameSync(target + ".part", target)
}

function lock() {
  run("uv", ["pip", "compile", path.join(here, "requirements.in"), "--universal", "--python-version", packages.python.cpython.split(".").slice(0, 2).join("."),
    "--no-annotate", "--custom-compile-command", "node office/build.mjs --lock", "-o", path.join(here, "requirements.lock"), "-q"])
  console.log("locked", path.join(here, "requirements.lock"))
}

const pythonVersion = (platform) => (packages.python.platformVersion || {})[platform] || packages.python.version

async function buildPython(platform) {
  const { cpython, release, sha256: sums } = packages.python.upstream ? { ...packages.python.upstream, cpython: packages.python.cpython } : {}
  const name = `office-python-${pythonVersion(platform)}-${platform}.zip`
  const target = path.join(out, name)
  if (fs.existsSync(target) && !force) return name
  const archive = `cpython-${cpython}+${release}-${PLATFORMS[platform].triple}-install_only_stripped.tar.gz`
  const local = path.join(cache, archive)
  await download(`https://github.com/astral-sh/python-build-standalone/releases/download/${release}/${archive}`, local)
  if (sha256(local) !== sums[platform]) throw new Error(`checksum of ${archive} is not the one in office/packages.json`)
  const stage = path.join(cache, "python-" + platform)
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(stage, { recursive: true })
  run("tar", ["-xzf", local, "-C", stage, "--strip-components", "1"])
  const vc = packages.python.vcruntime
  if (platform === "win_amd64" && vc) {
    // Beside python.exe, where Windows looks first for the DLLs of every module: no installer,
    // no administrator rights. Microsoft allows these files to go out with a program.
    const wheel = path.join(cache, vc.wheel)
    await download(vc.url, wheel)
    if (sha256(wheel) !== vc.sha256) throw new Error(`checksum of ${vc.wheel} is not the one in office/packages.json`)
    run("unzip", ["-q", "-j", "-o", wheel, "*.data/data/*.dll", "-x", "*/Scripts/*", "-d", stage])
  }
  fs.writeFileSync(path.join(stage, "OFFICE-PYTHON.txt"), [
    `CPython ${cpython}, build ${release} of python-build-standalone (${PLATFORMS[platform].triple}, install_only_stripped),`,
    "unchanged: https://github.com/astral-sh/python-build-standalone/releases/tag/" + release,
    "",
    "Python is under the PSF License Agreement (LICENSE.txt in this folder or under lib/python3.x/).",
    "The build links OpenSSL, SQLite, zlib, bzip2, xz, libffi, Tcl/Tk and others; their licences are",
    "listed at https://gregoryszorc.com/docs/python-build-standalone/main/running.html#licensing",
    ...(platform === "win_amd64" && vc ? ["", `The Visual C++ runtime DLLs (msvcp140*.dll, concrt140.dll, vcomp140.dll …) come unchanged from ${vc.wheel}`,
      "(PyPI msvc-runtime); they are Microsoft's redistributable files under the Visual Studio licence terms."] : []),
    "",
  ].join("\n"))
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return name
}

function buildLibs(platform) {
  const name = `office-libs-${packages.libs.version}-${platform}.zip`
  const target = path.join(out, name)
  if (fs.existsSync(target) && !force) return name
  const stage = path.join(cache, "libs-" + platform)
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(path.join(stage, "wheels"), { recursive: true })
  const version = packages.python.cpython.split(".").slice(0, 2).join(".")
  const requirements = path.join(stage, "requirements.txt")
  // The lock holds every version; this picks the lines that apply to the platform.
  run("uv", ["pip", "compile", path.join(here, "requirements.in"), "-c", path.join(here, "requirements.lock"), "--python-version", version,
    "--python-platform", PLATFORMS[platform].triple, "--no-header", "--no-annotate", "-o", requirements, "-q"])
  // Packages that publish no wheel are named in packages.json and built here; they must be pure Python.
  const fromSource = new Set(packages.libs.fromSource || [])
  const lines = fs.readFileSync(requirements, "utf8").split("\n").filter(Boolean)
  const binary = path.join(stage, "binary.txt")
  fs.writeFileSync(binary, lines.filter((line) => !fromSource.has(line.split("==")[0])).join("\n") + "\n")
  const pip = ["-m", "pip", "--quiet", "--disable-pip-version-check"]
  run("python3", [...pip, "download", "--no-deps", "--only-binary=:all:",
    "--python-version", version, "--implementation", "cp", "--abi", "cp" + version.replace(".", ""),
    ...PLATFORMS[platform].pip.flatMap((tag) => ["--platform", tag]), "-d", path.join(stage, "wheels"), "-r", binary])
  for (const line of lines.filter((line) => fromSource.has(line.split("==")[0]))) {
    run("python3", [...pip, "wheel", "--no-deps", "-w", path.join(stage, "wheels"), line])
  }
  fs.rmSync(binary)
  const wheels = fs.readdirSync(path.join(stage, "wheels"))
  const impure = wheels.filter((file) => [...fromSource].some((name) => file.toLowerCase().startsWith(name.replaceAll("-", "_") + "-")) && !file.endsWith("-none-any.whl"))
  if (impure.length) throw new Error("built from source but not pure Python: " + impure.join(", "))
  if (wheels.length !== lines.length) throw new Error(`${lines.length} requirements but ${wheels.length} wheels for ${platform}`)
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return name
}

if (process.argv.includes("--lock") || !fs.existsSync(path.join(here, "requirements.lock"))) lock()
fs.mkdirSync(cache, { recursive: true })
const sums = []
for (const platform of Object.keys(PLATFORMS)) {
  for (const [part, name] of [["python", await buildPython(platform)], ["libs", buildLibs(platform)]]) {
    const file = path.join(out, name)
    const entry = { name, sha256: sha256(file), size: fs.statSync(file).size }
    packages[part].files = { ...(packages[part].files || {}), [platform]: entry }
    sums.push(`${entry.sha256}  ${name}`)
    console.log(`${name}  ${(entry.size / 1048576).toFixed(1)} MB`)
  }
}
fs.writeFileSync(packagesFile, JSON.stringify(packages, null, 2) + "\n")
fs.writeFileSync(path.join(out, "SHA256SUMS"), sums.sort((a, b) => a.slice(66).localeCompare(b.slice(66))).join("\n") + "\n")
for (const script of ["install.sh", "install.ps1"]) {
  if (fs.existsSync(path.join(here, script))) fs.copyFileSync(path.join(here, script), path.join(out, "office-" + script))
}
console.log("written", packagesFile, "and", path.join(out, "SHA256SUMS"))
