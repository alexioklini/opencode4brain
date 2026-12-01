// Builds brain-setup for every platform and, on request, publishes that version in a channel.
//   node setup/build.mjs                       -> release/setup/brain-setup-<platform>[.exe]
//   node setup/build.mjs --publish beta        -> also: the "setup" part of channels/beta.json, its serial
//                                                 raised, signed; checksums into install.sh/install.ps1
//   node setup/build.mjs --sign stable         -> only raise the serial of channels/stable.json and sign it
//                                                 (after editing the manifest by hand)
// The secret key lies outside the repository: $BRAIN_SETUP_KEY, else ~/.config/opencode4brain/setup-signing.key.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const out = path.join(here, "..", "release", "setup")
const version = readFileSync(path.join(here, "version.txt"), "utf8").trim()
const key = process.env.BRAIN_SETUP_KEY || path.join(os.homedir(), ".config", "opencode4brain", "setup-signing.key")
const release = `https://github.com/alexioklini/opencode4brain/releases/download/setup-v${version}/`
// macOS needs cgo (menu bar, window); Windows gets a console program and the app without a
// console window ("-app"), both without cgo.
const targets = [
  { platform: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64", cgo: true },
  { platform: "darwin-x64", GOOS: "darwin", GOARCH: "amd64", cgo: true },
  { platform: "windows-x64", GOOS: "windows", GOARCH: "amd64" },
  { platform: "windows-arm64", GOOS: "windows", GOARCH: "arm64" },
  { platform: "windows-x64-app", GOOS: "windows", GOARCH: "amd64", gui: true },
  { platform: "windows-arm64-app", GOOS: "windows", GOARCH: "arm64", gui: true },
]
const quiet = { CGO_CFLAGS: "-Wno-deprecated-literal-operator", CGO_CXXFLAGS: "-Wno-deprecated-literal-operator" }
const go = (args, env = {}) => execFileSync("go", args, { cwd: here, stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, ...env } }).toString()
const arg = (name) => {
  const i = process.argv.indexOf(name)
  return i < 0 ? [] : (process.argv[i + 1] || "").split(",").filter(Boolean)
}

// Serial up, date of today, signature beside it. The program itself signs, and refuses a
// key it would not trust.
const sign = (channel, change = () => {}) => {
  const file = path.join(here, "channels", `${channel}.json`)
  const manifest = JSON.parse(readFileSync(file, "utf8"))
  change(manifest)
  manifest.serial += 1
  manifest.released = new Date().toISOString().slice(0, 10)
  writeFileSync(file, JSON.stringify(manifest, null, 2) + "\n")
  process.stdout.write(go(["run", ".", "sign", file, "--key", key]))
  console.log(`${channel}: serial ${manifest.serial}`)
}

if (arg("--sign").length) {
  for (const channel of arg("--sign")) sign(channel)
  process.exit(0)
}

go(["vet", "."], quiet)
go(["vet", "."], { GOOS: "windows", GOARCH: "amd64" })
go(["test", "."], quiet)
mkdirSync(out, { recursive: true })
const files = {}
for (const t of targets) {
  const base = t.gui ? `brain-setup-app-${t.platform.replace(/-app$/, "")}` : `brain-setup-${t.platform}`
  const name = base + (t.GOOS === "windows" ? ".exe" : "")
  const flags = `-s -w -X main.version=${version}` + (t.gui ? " -X main.guiBuild=1 -H=windowsgui" : "")
  // Without paths and version-control data the same source gives the same file.
  go(["build", "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", path.join(out, name), "."],
    { ...quiet, GOOS: t.GOOS, GOARCH: t.GOARCH, CGO_ENABLED: t.cgo ? "1" : "0" })
  const data = readFileSync(path.join(out, name))
  files[t.platform] = {
    file: name.replace(/^brain-setup-(app-)?/, (m, app) => `brain-setup-${app || ""}${version}-`),
    url: release + name,
    sha256: createHash("sha256").update(data).digest("hex"),
    size: data.length,
  }
  console.log("built", name, files[t.platform].sha256)
}

// The app for a double click on macOS: "Brain Setup.app", zipped per processor.
for (const arch of ["arm64", "x64"]) {
  const bundle = path.join(out, `app-${arch}`, "Brain Setup.app")
  rmSync(path.dirname(bundle), { recursive: true, force: true })
  execFileSync(path.join(out, "brain-setup-darwin-arm64"), ["makebundle", bundle, path.join(out, `brain-setup-darwin-${arch}`), "--version", version])
  execFileSync("codesign", ["--force", "--sign", "-", bundle])
  const zip = path.join(out, `Brain-Setup-macOS-${arch}.zip`)
  rmSync(zip, { force: true })
  execFileSync("ditto", ["-c", "-k", "--keepParent", bundle, zip])
  console.log("built", path.basename(zip))
}

if (arg("--publish").length) {
  for (const channel of arg("--publish")) sign(channel, (manifest) => { manifest.setup = { version, files } })
  // The two scripts for the first installation name the version and check what they load.
  const stamp = (name, edits) => {
    const file = path.join(here, name)
    let text = readFileSync(file, "utf8")
    for (const [pattern, value] of edits) {
      if (!pattern.test(text)) throw new Error(`${name}: ${pattern} not found`)
      text = text.replace(pattern, value)
    }
    writeFileSync(file, text)
  }
  stamp("install.sh", [
    [/^VERSION=.*$/m, `VERSION=${version}`],
    [/^SHA_ARM64=.*$/m, `SHA_ARM64=${files["darwin-arm64"].sha256}`],
    [/^SHA_X64=.*$/m, `SHA_X64=${files["darwin-x64"].sha256}`],
  ])
  stamp("install.ps1", [
    [/^\$Version = .*$/m, `$Version = '${version}'`],
    [/^\$ShaX64 = .*$/m, `$ShaX64 = '${files["windows-x64"].sha256}'`],
    [/^\$ShaArm64 = .*$/m, `$ShaArm64 = '${files["windows-arm64"].sha256}'`],
  ])
}
