// The program of this platform: fetched only when missing or older, checked against its checksum,
// swapped in whole, a wrong file never installed; a failure lands in status.json.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { ensure, needed, platformKey, programPath, readPackages, statusPath } from "../programm.js"

const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "mail-kalender-programm-"))
const sha = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")

// A zip with a stand-in brain-mail (a shell script that names its version).
function pack(source, name, script) {
  const stage = temp()
  fs.writeFileSync(path.join(stage, "brain-mail"), script, { mode: 0o755 })
  execFileSync("zip", ["-qj", path.join(source, name), path.join(stage, "brain-mail")])
  return { name, sha256: sha(path.join(source, name)), size: fs.statSync(path.join(source, name)).size }
}

const posix = process.platform !== "win32"

test("platform keys: Macs, Windows x64 and ARM64; ARM64 falls back to x64 without its own file", () => {
  assert.equal(platformKey("darwin", "arm64"), "darwin-arm64")
  assert.equal(platformKey("darwin", "x64"), "darwin-x64")
  assert.equal(platformKey("win32", "x64"), "windows-x64")
  assert.equal(platformKey("win32", "arm64"), "windows-arm64")
  assert.equal(platformKey("win32", "arm64", { "windows-x64": {} }), "windows-x64")
  assert.equal(platformKey("linux", "x64"), "")
})

test("packages.json of this repository names every platform with a checksum", () => {
  const p = readPackages()
  assert.match(p.version, /^\d+\.\d+\.\d+$/)
  for (const key of ["darwin-arm64", "darwin-x64", "windows-x64", "windows-arm64"]) {
    const f = p.files[key]
    assert.ok(f, key)
    assert.match(f.sha256, /^[0-9a-f]{64}$/)
    assert.equal(f.name, `brain-mail-${p.version}-${key}.zip`)
    assert.equal(f.url, `https://github.com/alexioklini/opencode4brain/releases/download/mail-kalender-bin-v${p.version}/${f.name}`)
  }
})

test("installs from a folder, checks the version it reports, then leaves it alone", { skip: !posix }, async () => {
  const config = temp(), source = temp()
  const entry = pack(source, "brain-mail-2.0.0-darwin-arm64.zip", "#!/bin/sh\necho 2.0.0\n")
  const packages = { version: "2.0.0", files: { "darwin-arm64": entry } }
  assert.equal(needed(config, packages, "darwin"), true)
  const first = await ensure({ config, packages, platform: "darwin", arch: "arm64", source })
  assert.equal(first.state, "ready", first.error)
  assert.equal(first.changed, true)
  assert.ok(fs.existsSync(programPath(config, "darwin")))
  assert.equal(JSON.parse(fs.readFileSync(statusPath(config), "utf8")).state, "ready")
  const again = await ensure({ config, packages, platform: "darwin", arch: "arm64", source })
  assert.equal(again.changed, false)
})

test("a wrong checksum installs nothing and says so in status.json", { skip: !posix }, async () => {
  const config = temp(), source = temp()
  const entry = pack(source, "brain-mail-2.0.0-darwin-arm64.zip", "#!/bin/sh\necho 2.0.0\n")
  const packages = { version: "2.0.0", files: { "darwin-arm64": { ...entry, sha256: "0".repeat(64) } } }
  const result = await ensure({ config, packages, platform: "darwin", arch: "arm64", source })
  assert.equal(result.state, "failed")
  assert.match(result.error, /Prüfsumme/)
  assert.equal(fs.existsSync(programPath(config, "darwin")), false)
  assert.equal(JSON.parse(fs.readFileSync(statusPath(config), "utf8")).state, "failed")
})

test("a program that reports another version is not swapped in; the old one stays", { skip: !posix }, async () => {
  const config = temp(), source = temp()
  const good = pack(source, "brain-mail-1.0.0-darwin-arm64.zip", "#!/bin/sh\necho 1.0.0\n")
  assert.equal((await ensure({ config, packages: { version: "1.0.0", files: { "darwin-arm64": good } }, platform: "darwin", arch: "arm64", source })).state, "ready")
  const bad = pack(source, "brain-mail-1.1.0-darwin-arm64.zip", "#!/bin/sh\necho 0.9.0\n")
  const result = await ensure({ config, packages: { version: "1.1.0", files: { "darwin-arm64": bad } }, platform: "darwin", arch: "arm64", source })
  assert.equal(result.state, "failed")
  assert.match(result.error, /0\.9\.0/)
  assert.equal(execFileSync(programPath(config, "darwin"), ["version"]).toString().trim(), "1.0.0")
})

test("downloads from the address in packages.json when no folder is named", { skip: !posix }, async () => {
  const config = temp(), source = temp()
  const entry = pack(source, "brain-mail-3.0.0-darwin-arm64.zip", "#!/bin/sh\necho 3.0.0\n")
  const asked = []
  const fetchImpl = async (url) => {
    asked.push(url)
    return new Response(fs.readFileSync(path.join(source, entry.name)))
  }
  const packages = { version: "3.0.0", files: { "darwin-arm64": { ...entry, url: "https://example.org/x.zip" } } }
  const result = await ensure({ config, packages, platform: "darwin", arch: "arm64", fetchImpl })
  assert.equal(result.state, "ready", result.error)
  assert.deepEqual(asked, ["https://example.org/x.zip"])
})

test("a platform without a file is unsupported, nothing written", async () => {
  const config = temp()
  const result = await ensure({ config, packages: { version: "1.0.0", files: {} }, platform: "linux", arch: "x64" })
  assert.equal(result.state, "unsupported")
  assert.equal(fs.existsSync(statusPath(config)), false)
})

test("the real zip of this Mac starts and reports the version of packages.json", { skip: process.platform !== "darwin" || process.arch !== "arm64" }, async (t) => {
  const p = readPackages()
  const release = path.join(path.dirname(path.dirname(path.dirname(new URL(import.meta.url).pathname))), "release", "mail-kalender")
  if (!fs.existsSync(path.join(release, p.files["darwin-arm64"].name))) return t.skip("node build.mjs has not run")
  const config = temp()
  const result = await ensure({ config, packages: p, platform: "darwin", arch: "arm64", source: release })
  assert.equal(result.state, "ready", result.error)
})
