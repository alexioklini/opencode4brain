// Builds brain-setup for every platform and, on request, publishes that version in a channel.
//   node setup/build.mjs                       -> release/setup/brain-setup-<platform>[.exe]
//   node setup/build.mjs --publish beta        -> also: the "setup" part of channels/beta.json, its serial
//                                                 raised, signed; checksums into install.sh/install.ps1
//   node setup/build.mjs --sign stable         -> only raise the serial of channels/stable.json and sign it
//                                                 (after editing the manifest by hand)
// The secret key lies outside the repository: $BRAIN_SETUP_KEY, else ~/.config/opencode4brain/setup-signing.key.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import { mkdirSync, readFileSync, writeFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const out = path.join(here, "..", "release", "setup")
const version = readFileSync(path.join(here, "version.txt"), "utf8").trim()
const key = process.env.BRAIN_SETUP_KEY || path.join(os.homedir(), ".config", "opencode4brain", "setup-signing.key")
const release = `https://github.com/alexioklini/opencode4brain/releases/download/setup-v${version}/`
const targets = [
  { platform: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64" },
  { platform: "darwin-x64", GOOS: "darwin", GOARCH: "amd64" },
  { platform: "windows-x64", GOOS: "windows", GOARCH: "amd64" },
  { platform: "windows-arm64", GOOS: "windows", GOARCH: "arm64" },
]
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

go(["vet", "."])
go(["test", "."])
mkdirSync(out, { recursive: true })
const files = {}
for (const t of targets) {
  const name = `brain-setup-${t.platform}${t.GOOS === "windows" ? ".exe" : ""}`
  // Without paths and version-control data the same source gives the same file.
  go(["build", "-trimpath", "-buildvcs=false", "-ldflags", `-s -w -X main.version=${version}`, "-o", path.join(out, name), "."],
    { GOOS: t.GOOS, GOARCH: t.GOARCH, CGO_ENABLED: "0" })
  const data = readFileSync(path.join(out, name))
  files[t.platform] = {
    file: name.replace("brain-setup-", `brain-setup-${version}-`),
    url: release + name,
    sha256: createHash("sha256").update(data).digest("hex"),
    size: data.length,
  }
  console.log("built", name, files[t.platform].sha256)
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
