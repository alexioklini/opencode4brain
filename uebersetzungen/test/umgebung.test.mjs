// The environment of the translations: only what this platform needs, checked against its checksum,
// swapped in whole; nothing fetched twice; a wrong file never installed.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { ensure, needed, platformKey, readPackages, ueDir, wantedParts } from "../umgebung.js"

const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "ue-umgebung-"))
const sha = (file) => createHash("sha256").update(fs.readFileSync(file)).digest("hex")

function pack(source, name, files) {
  const stage = temp()
  for (const [file, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(stage, file)), { recursive: true })
    fs.writeFileSync(path.join(stage, file), text)
  }
  execFileSync("zip", ["-qr", path.join(source, name), "."], { cwd: stage })
  return { name, sha256: sha(path.join(source, name)), size: fs.statSync(path.join(source, name)).size }
}

test("platforms: Mac with Apple silicon, Windows x64 and ARM (through emulation)", () => {
  assert.equal(platformKey("darwin", "arm64"), "macos_arm64")
  assert.equal(platformKey("win32", "x64"), "win_amd64")
  assert.equal(platformKey("win32", "arm64"), "win_amd64")
  assert.equal(platformKey("darwin", "x64"), "")
  assert.equal(platformKey("linux", "x64"), "")
})

test("the packages of this repository: model only for Windows, helper only for the Mac", () => {
  const p = readPackages()
  assert.equal(p.model.name, "whisper-small-int8")
  p.libs.files = { macos_arm64: {}, win_amd64: {} }
  p.helper.files = { macos_arm64: {} }
  p.model.files = { win_amd64: {} }
  assert.deepEqual(wantedParts(p, "macos_arm64"), ["libs", "helper"])
  assert.deepEqual(wantedParts(p, "win_amd64"), ["libs", "model"])
})

test("helper (Mac) and model (Windows) are set up once, checked, and kept current", async () => {
  const source = temp()
  const helper = pack(source, "helper.zip", { "brain-erkennen": "#!/bin/sh\necho ok\n" })
  const model = pack(source, "model.zip", { "whisper-small-int8/model.bin": "gewichte", "whisper-small-int8/tokenizer.json": "{}" })
  const packages = {
    libs: { version: "1.0.0", files: {} },
    helper: { version: "1.0.0", languages: ["de-DE"], files: { macos_arm64: helper } },
    model: { version: "1.0.0", name: "whisper-small-int8", files: { win_amd64: model } },
  }
  // Mac: the helper, and its speech models are prepared right after.
  let envDir = temp(), prepared = []
  let result = await ensure({ packages, envDir, platform: "darwin", arch: "arm64", source, afterHelper: async (file, langs) => { prepared = [file, langs] } })
  assert.equal(result.state, "ready", result.error)
  const bin = path.join(ueDir(envDir), "bin", "brain-erkennen")
  assert.ok(fs.existsSync(bin))
  assert.deepEqual(prepared, [bin, ["de-DE"]])
  assert.equal(fs.existsSync(path.join(ueDir(envDir), "modelle")), false)
  assert.equal((await ensure({ packages, envDir, platform: "darwin", arch: "arm64", source })).changed, false)
  // A newer version is fetched again and swapped in.
  packages.helper.version = "1.0.1"
  assert.equal(needed(envDir, packages, "darwin", "macos_arm64").need.helper, true)
  result = await ensure({ packages, envDir, platform: "darwin", arch: "arm64", source, afterHelper: async () => {} })
  assert.equal(result.state, "ready")
  assert.equal(JSON.parse(fs.readFileSync(path.join(ueDir(envDir), "versions.json"), "utf8")).helper, "1.0.1")
  // Windows: the model, in advance.
  envDir = temp()
  result = await ensure({ packages, envDir, platform: "win32", arch: "x64", source })
  assert.equal(result.state, "ready", result.error)
  assert.equal(fs.readFileSync(path.join(ueDir(envDir), "modelle", "whisper-small-int8", "model.bin"), "utf8"), "gewichte")
  assert.equal(fs.existsSync(path.join(ueDir(envDir), "bin")), false)
})

test("a file with the wrong checksum is never installed", async () => {
  const source = temp()
  const helper = pack(source, "helper.zip", { "brain-erkennen": "x" })
  const packages = {
    libs: { version: "1.0.0", files: {} },
    helper: { version: "1.0.0", files: { macos_arm64: { ...helper, sha256: "0".repeat(64) } } },
    model: { version: "1.0.0", name: "m", files: {} },
  }
  const envDir = temp()
  const result = await ensure({ packages, envDir, platform: "darwin", arch: "arm64", source, afterHelper: async () => {} })
  assert.equal(result.state, "failed")
  assert.match(result.error, /Prüfsumme/)
  assert.equal(fs.existsSync(path.join(ueDir(envDir), "bin", "brain-erkennen")), false)
  assert.equal(JSON.parse(fs.readFileSync(path.join(ueDir(envDir), "status.json"), "utf8")).state, "failed")
})

test("the libraries wait for opencode4brain's Python", async () => {
  const packages = {
    libs: { version: "1.0.0", files: { macos_arm64: { name: "x.zip", sha256: "0", size: 1 } } },
    helper: { version: "1.0.0", files: {} },
    model: { version: "1.0.0", name: "m", files: {} },
  }
  const result = await ensure({ packages, envDir: temp(), platform: "darwin", arch: "arm64" })
  assert.equal(result.state, "waiting")
})
