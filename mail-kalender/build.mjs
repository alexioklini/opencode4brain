// Builds the program brain-mail for the devices (programm.js fetches it). Nothing here runs on a user's machine.
// Run from mail-kalender/ on a Mac with Go ≥ 1.26 and zip:
//   node build.mjs           -> ../release/mail-kalender/brain-mail-<v>-<platform>.zip
//                               (darwin-arm64, darwin-x64, windows-x64, windows-arm64) and the
//                               names, addresses, checksums and sizes in packages.json
//   node build.mjs --force   -> rebuild zips that are already there
// BRAIN_MAIL_LISTE_SCHLUESSEL=<base64>[,<base64>] is required: the router's public key(s) of the signed
// allow-list (llm-router: `python -m router.main mail-schluessel`), at most two for a change of key; built
// in as main.listKeys. brain-mail sends without approval only on a list signed with one of them.
// --ohne-direktversand builds without (such a program never sends directly – for trying only).
// The zips belong to the GitHub release mail-kalender-bin-v<version> (program.version in packages.json).
// A version that was published must not be rebuilt: raise it first. Windows programs go out zipped
// (firewalls refuse .exe downloads), like every file of brain-setup.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.dirname(here)
const source = path.join(here, "brain-mail")
const out = path.join(root, "release", "mail-kalender")
const packagesFile = path.join(here, "packages.json")
const packages = JSON.parse(fs.readFileSync(packagesFile, "utf8"))
const version = packages.program.version
const force = process.argv.includes("--force")
const listKeys = (process.env.BRAIN_MAIL_LISTE_SCHLUESSEL || "").split(",").map((s) => s.trim()).filter(Boolean)
if (listKeys.length > 2) throw new Error("BRAIN_MAIL_LISTE_SCHLUESSEL: höchstens zwei Schlüssel (neu,alt)")
for (const k of listKeys) {
  if (!/^[A-Za-z0-9+/]{43}=$/.test(k) || Buffer.from(k, "base64").length !== 32)
    throw new Error(`BRAIN_MAIL_LISTE_SCHLUESSEL: kein öffentlicher Ed25519-Schlüssel (Base64, 32 Bytes): ${k}`)
}
if (!listKeys.length && !process.argv.includes("--ohne-direktversand"))
  throw new Error("BRAIN_MAIL_LISTE_SCHLUESSEL fehlt (öffentlicher Schlüssel des Routers); --ohne-direktversand baut ein Programm, das nie direkt sendet")
// Go's names for each platform key of packages.json (the keys brain-setup uses for its own files).
const PLATFORMS = {
  "darwin-arm64": { goos: "darwin", goarch: "arm64" },
  "darwin-x64": { goos: "darwin", goarch: "amd64" },
  "windows-x64": { goos: "windows", goarch: "amd64" },
  "windows-arm64": { goos: "windows", goarch: "arm64" },
}
const run = (command, args, options = {}) => execFileSync(command, args, { stdio: ["ignore", "inherit", "inherit"], ...options })
const sha256 = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")

run("go", ["test", "./..."], { cwd: source })
fs.mkdirSync(out, { recursive: true })
for (const [key, { goos, goarch }] of Object.entries(PLATFORMS)) {
  const file = `brain-mail-${version}-${key}.zip`
  const target = path.join(out, file)
  if (!fs.existsSync(target) || force) {
    const stage = fs.mkdtempSync(path.join(out, "stage-"))
    const program = path.join(stage, goos === "windows" ? "brain-mail.exe" : "brain-mail")
    run("go", ["build", "-trimpath", "-ldflags", `-s -w -X main.version=${version} -X main.listKeys=${listKeys.join(",")}`, "-o", program, "."],
      { cwd: source, env: { ...process.env, GOOS: goos, GOARCH: goarch, CGO_ENABLED: "0" } })
    // Signed as setup/build.mjs signs Brain Setup: ad hoc with a fixed identifier (node sets no quarantine).
    if (goos === "darwin") run("codesign", ["--force", "--sign", "-", "--identifier", "dev.opencode4brain.brain-mail", program])
    // Same bytes for the same program: no extra fields, a fixed time.
    fs.utimesSync(program, new Date("2026-01-01T00:00:00Z"), new Date("2026-01-01T00:00:00Z"))
    fs.rmSync(target, { force: true })
    run("zip", ["-q", "-X", "-j", target, program])
    fs.rmSync(stage, { recursive: true, force: true })
  }
  const url = `https://github.com/alexioklini/opencode4brain/releases/download/mail-kalender-bin-v${version}/${file}`
  packages.program.files[key] = { name: file, url, sha256: sha256(target), size: fs.statSync(target).size }
  console.log(`${file}  ${(fs.statSync(target).size / 1048576).toFixed(1)} MB`)
}
fs.writeFileSync(packagesFile, JSON.stringify(packages, null, 2) + "\n")
console.log("written", packagesFile)
