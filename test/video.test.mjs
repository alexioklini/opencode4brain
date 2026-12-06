// The explainer-video part of the server half as built (dist/server.js): when its environment is
// set up again, the skill copy with this machine's paths, and that it waits for the office Python.
// Nothing is installed here.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"

process.env.OPENCODE4BRAIN_OFFICE = "off"
process.env.OPENCODE4BRAIN_VIDEO = "off"
const root = fileURLToPath(new URL("..", import.meta.url))
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const { video } = await import("../dist/server.js?video" + Date.now())
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "video-test-"))
const touch = (file) => {
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, "")
}
const packages = (libs, voice) => ({ libs: { version: libs, files: {} }, voice: { version: voice, model: "stimme", files: {} } })

// An office environment with Python 1.0.0 and, if given, a video environment with versions.
function fakeEnv(installed) {
  const dir = temp()
  touch(path.join(dir, "python", "bin", "python3"))
  fs.writeFileSync(path.join(dir, "versions.json"), JSON.stringify({ python: "1.0.0", libs: "1.1.0" }))
  if (installed) {
    touch(path.join(dir, "video", "venv", "bin", "python"))
    touch(path.join(dir, "video", "voice", "stimme.onnx"))
    fs.writeFileSync(path.join(dir, "video", "versions.json"), JSON.stringify(installed))
  }
  return dir
}

test("packages exist for macOS arm64 and Windows x64, the voice once for both", () => {
  for (const platform of ["macos_arm64", "win_amd64"]) {
    assert.match(video.packages.libs.files[platform].name, new RegExp(`^video-libs-${video.packages.libs.version}-${platform}\\.zip$`))
    assert.match(video.packages.libs.files[platform].sha256, /^[0-9a-f]{64}$/)
  }
  assert.match(video.packages.voice.files.all.name, /^video-voice-.+\.zip$/)
  assert.equal(video.packages.voice.model, "de_DE-thorsten-high")
})

test("only an older part, or libraries built on another office Python, are set up again", () => {
  const p = packages("1.0.0", "1.0.0")
  assert.deepEqual(pick(video.needed(fakeEnv(), p, "darwin")), { libs: true, voice: true })
  assert.deepEqual(pick(video.needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "1.0.0" }), p, "darwin")), { libs: false, voice: false })
  assert.deepEqual(pick(video.needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "1.0.0" }), packages("1.1.0", "1.0.0"), "darwin")), { libs: true, voice: false })
  assert.deepEqual(pick(video.needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "0.9.0" }), p, "darwin")), { libs: false, voice: true })
  assert.deepEqual(pick(video.needed(fakeEnv({ python: "0.9.0", libs: "1.0.0", voice: "1.0.0" }), p, "darwin")), { libs: true, voice: false })
  assert.deepEqual(pick(video.needed(fakeEnv({ python: "1.0.0", libs: "2.0.0", voice: "2.0.0" }), p, "darwin")), { libs: false, voice: false })
})
const pick = ({ libs, voice }) => ({ libs, voice })

test("without the office Python nothing is fetched yet", async () => {
  const dir = temp()
  const fetchImpl = () => { throw new Error("no fetch") }
  const result = await video.ensure({ envDir: dir, platform: "darwin", arch: "arm64", fetchImpl })
  assert.equal(result.state, "waiting")
  assert.equal((await video.ensure({ envDir: dir, platform: "linux", arch: "x64", fetchImpl })).state, "unsupported")
})

test("the skill is copied with this machine's paths; on Windows it names PowerShell", () => {
  for (const platform of ["darwin", "win32"]) {
    const config = temp()
    const envDir = path.join(temp(), "python env")
    const result = video.installSkill({ root: path.join(root, "dist"), config, envDir, platform, version: "9.9.9" })
    assert.equal(result.changed, true)
    const skill = path.join(config, "skills", "make-it-click")
    const text = fs.readFileSync(path.join(skill, "references", "explainer-videos.md"), "utf8")
    assert.doesNotMatch(text + fs.readFileSync(path.join(skill, "SKILL.md"), "utf8"), /__[A-Z]+__/)
    const python = platform === "win32" ? path.join(envDir, "video", "venv", "Scripts", "python.exe") : path.join(envDir, "video", "venv", "bin", "python")
    assert.ok(text.includes(`"${python}"`), "quoted interpreter path")
    assert.equal(text.includes("PowerShell"), platform === "win32")
    for (const file of ["video.py", "explainer.py", "ste_check.py"]) assert.ok(fs.existsSync(path.join(skill, "scripts", file)))
    assert.equal(video.installSkill({ root: path.join(root, "dist"), config, envDir, platform, version: "9.9.9" }).changed, false)
    assert.equal(video.installSkill({ root: path.join(root, "dist"), config, envDir, platform, version: "9.9.10" }).changed, true)
  }
})

test("the skill is used on request only", () => {
  const head = fs.readFileSync(path.join(root, "skills", "make-it-click", "SKILL.md"), "utf8").split("---")[1]
  assert.match(head, /ONLY when the user asks/)
})
