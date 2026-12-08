// Builds the packages of the translations' environment (umgebung.js). Nothing here runs on a user's machine.
// Run from uebersetzungen/ on a Mac with Apple silicon: uv, python3 with pip, swiftc (Xcode command line tools), zip.
//   node build.mjs           -> ../release/uebersetzungen/uebersetzungen-libs-<v>-<platform>.zip
//                               ../release/uebersetzungen/uebersetzungen-helper-<v>-macos_arm64.zip
//                               ../release/uebersetzungen/uebersetzungen-model-<v>.zip (the Whisper model)
//                               and the checksums in packages.json
//   node build.mjs --lock    -> requirements-<platform>.lock from requirements-<platform>.in
//   node build.mjs --force   -> rebuild packages that are already there
// A package that was published must not be rebuilt under the same version: raise it first.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.dirname(here)
const out = path.join(root, "release", "uebersetzungen")
const cache = path.join(out, "cache")
const packagesFile = path.join(here, "packages.json")
const packages = JSON.parse(fs.readFileSync(packagesFile, "utf8"))
const office = JSON.parse(fs.readFileSync(path.join(root, "office", "packages.json"), "utf8"))
const force = process.argv.includes("--force")
const minor = office.python.cpython.split(".").slice(0, 2).join(".")
const PLATFORMS = {
  macos_arm64: { triple: "aarch64-apple-darwin", pip: [`macosx_${packages.libs.macos.split(".")[0]}_0_arm64`] },
  win_amd64: { triple: "x86_64-pc-windows-msvc", pip: ["win_amd64"] },
}
const run = (command, args, options = {}) => execFileSync(command, args, { stdio: ["ignore", "inherit", "inherit"], ...options })
const sha256 = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")
const zip = (folder, target) => { fs.rmSync(target, { force: true }); run("zip", ["-qryX", target, "."], { cwd: folder }) }

function lock(platform) {
  run("uv", ["pip", "compile", path.join(here, `requirements-${platform}.in`), "--python-version", minor, "--python-platform", PLATFORMS[platform].triple,
    "--no-annotate", "--custom-compile-command", "node build.mjs --lock", "-o", path.join(here, `requirements-${platform}.lock`), "-q"])
}

function buildLibs(platform) {
  const file = `uebersetzungen-libs-${packages.libs.version}-${platform}.zip`
  const target = path.join(out, file)
  if (fs.existsSync(target) && !force) return file
  const stage = path.join(cache, "libs-" + platform)
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(path.join(stage, "wheels"), { recursive: true })
  const lockFile = path.join(here, `requirements-${platform}.lock`)
  fs.copyFileSync(lockFile, path.join(stage, "requirements.txt"))
  run("python3", ["-m", "pip", "--quiet", "--disable-pip-version-check", "download", "--no-deps", "--only-binary=:all:",
    "--python-version", minor, "--implementation", "cp", "--abi", "cp" + minor.replace(".", ""),
    ...PLATFORMS[platform].pip.flatMap((tag) => ["--platform", tag]), "-d", path.join(stage, "wheels"), "-r", lockFile])
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return file
}

function buildHelper() {
  const file = `uebersetzungen-helper-${packages.helper.version}-macos_arm64.zip`
  const target = path.join(out, file)
  if (fs.existsSync(target) && !force) return file
  const stage = path.join(cache, "helper")
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(stage, { recursive: true })
  run("swiftc", ["-O", "-parse-as-library", "-target", `arm64-apple-macos${packages.libs.macos}`, "-o", path.join(stage, "brain-erkennen"),
    path.join(here, "native", "macos", "brain-erkennen.swift")])
  // Signed as setup/build.mjs signs Brain Setup: ad hoc with a fixed identifier (node sets no quarantine).
  run("codesign", ["--force", "--sign", "-", "--identifier", "dev.opencode4brain.brain-erkennen", path.join(stage, "brain-erkennen")])
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return file
}

// Whisper small for Windows, converted once to CTranslate2 int8 with a throwaway environment.
function buildModel() {
  const { version, name, upstream } = packages.model
  const file = `uebersetzungen-model-${version}.zip`
  const target = path.join(out, file)
  if (fs.existsSync(target) && !force) return file
  // $UEBERSETZUNGEN_CONVERT_VENV: a venv that has ctranslate2, transformers, torch and faster-whisper already.
  const venv = process.env.UEBERSETZUNGEN_CONVERT_VENV || path.join(cache, "convert-venv")
  if (!fs.existsSync(venv)) {
    run("uv", ["venv", "-q", "-p", "3.12", venv])
    run("uv", ["pip", "install", "-q", "-p", path.join(venv, "bin", "python"), "ctranslate2", "transformers", "torch", "faster-whisper", "av<16"])
  }
  const stage = path.join(cache, "model")
  fs.rmSync(stage, { recursive: true, force: true })
  fs.mkdirSync(stage, { recursive: true })
  run(path.join(venv, "bin", "ct2-transformers-converter"), ["--model", upstream, "--output_dir", path.join(stage, name), "--quantization", "int8",
    "--copy_files", "tokenizer.json", "preprocessor_config.json"])
  // It has to load and transcribe with faster-whisper as the devices run it (int8 on the CPU).
  const check = "import sys, numpy; from faster_whisper import WhisperModel; m = WhisperModel(sys.argv[1], device='cpu', compute_type='int8');" +
    " s, i = m.transcribe(numpy.zeros(16000, dtype='float32'), language='de'); list(s); print('model ok', i.language)"
  run(path.join(venv, "bin", "python"), ["-c", check, path.join(stage, name)])
  zip(stage, target)
  fs.rmSync(stage, { recursive: true, force: true })
  return file
}

if (process.argv.includes("--lock")) for (const p of Object.keys(PLATFORMS)) lock(p)
fs.mkdirSync(cache, { recursive: true })
const record = (part, key, file) => {
  const full = path.join(out, file)
  const url = `https://github.com/alexioklini/opencode4brain/releases/download/uebersetzungen-${part}-v${packages[part].version}/${file}`
  packages[part].files = { ...packages[part].files, [key]: { name: file, url, sha256: sha256(full), size: fs.statSync(full).size } }
  console.log(`${file}  ${(fs.statSync(full).size / 1048576).toFixed(1)} MB`)
}
for (const platform of Object.keys(PLATFORMS)) record("libs", platform, buildLibs(platform))
record("helper", "macos_arm64", buildHelper())
{
  const model = buildModel() // one file for both: the same Whisper on Windows and on a Mac
  record("model", "win_amd64", model)
  record("model", "macos_arm64", model)
}
fs.writeFileSync(packagesFile, JSON.stringify(packages, null, 2) + "\n")
console.log("written", packagesFile)
