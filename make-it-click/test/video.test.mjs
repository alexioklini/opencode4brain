// The server half: when the video environment is set up again, the skill copy with this machine's
// paths (and taking over the copy opencode4brain 0.18.0 installed), and that it waits for the
// Python of opencode4brain. Nothing is installed or fetched here.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { compareVersions, platformKey, ensure, installSkill, needed, officeReady, packageInstallConfigured, readPackages, retireLocalCopy, shellKind, shellPath, start, waitForOffice } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "make-it-click-test-"))
const touch = (file) => {
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, "")
}
const packages = (libs, voice) => ({ libs: { version: libs, files: {} }, voice: { version: voice, model: "stimme", files: {} } })
const pick = ({ libs, voice }) => ({ libs, voice })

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

test("plugin id and version", () => {
  assert.equal(plugin.id, "opencode-make-it-click")
  assert.equal(typeof plugin.setup, "function")
  assert.equal(compareVersions(version, "1.0.0") >= 0, true)
})

test("packages exist for macOS arm64 and Windows x64, the voice once for both", () => {
  const spec = readPackages(root)
  for (const platform of ["macos_arm64", "win_amd64"]) {
    assert.match(spec.libs.files[platform].name, new RegExp(`^video-libs-${spec.libs.version}-${platform}\\.zip$`))
    assert.match(spec.libs.files[platform].sha256, /^[0-9a-f]{64}$/)
  }
  assert.match(spec.voice.files.all.name, /^video-voice-.+\.zip$/)
  assert.equal(spec.voice.model, "de_DE-thorsten-high")
})

test("only an older part, or libraries built on another office Python, are set up again", () => {
  const p = packages("1.0.0", "1.0.0")
  assert.deepEqual(pick(needed(fakeEnv(), p, "darwin")), { libs: true, voice: true })
  assert.deepEqual(pick(needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "1.0.0" }), p, "darwin")), { libs: false, voice: false })
  assert.deepEqual(pick(needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "1.0.0" }), packages("1.1.0", "1.0.0"), "darwin")), { libs: true, voice: false })
  assert.deepEqual(pick(needed(fakeEnv({ python: "1.0.0", libs: "1.0.0", voice: "0.9.0" }), p, "darwin")), { libs: false, voice: true })
  assert.deepEqual(pick(needed(fakeEnv({ python: "0.9.0", libs: "1.0.0", voice: "1.0.0" }), p, "darwin")), { libs: true, voice: false })
  assert.deepEqual(pick(needed(fakeEnv({ python: "1.0.0", libs: "2.0.0", voice: "2.0.0" }), p, "darwin")), { libs: false, voice: false })
})

test("an environment set up by opencode4brain 0.18.0 stays as it is", async () => {
  // Same folder (python-env/video), same versions file: nothing to fetch.
  const envDir = fakeEnv({ python: "1.0.0", ...Object.fromEntries(Object.entries(readPackages(root)).map(([part, spec]) => [part, spec.version])) })
  touch(path.join(envDir, "video", "voice", readPackages(root).voice.model + ".onnx"))
  const fetchImpl = () => { throw new Error("no fetch") }
  const result = await ensure({ envDir, platform: "darwin", arch: "arm64", fetchImpl })
  assert.equal(result.state, "ready")
  assert.equal(result.changed, false)
})

test("without the Python of opencode4brain nothing is fetched and status.json says why", async () => {
  const dir = temp()
  const fetchImpl = () => { throw new Error("no fetch") }
  const result = await ensure({ envDir: dir, platform: "darwin", arch: "arm64", fetchImpl })
  assert.equal(result.state, "waiting")
  const status = JSON.parse(fs.readFileSync(path.join(dir, "video", "status.json"), "utf8"))
  assert.equal(status.state, "waiting")
  assert.match(status.hint, /opencode4brain/)
  assert.equal((await ensure({ envDir: dir, platform: "linux", arch: "x64", fetchImpl })).state, "unsupported")
})

test("waits while opencode4brain sets its Python up, gives up when it never comes", async () => {
  const missing = temp()
  assert.equal(await waitForOffice(missing, { platform: "darwin", interval: 1, grace: 2, hold: true }), false)

  const envDir = temp()
  let resolve
  globalThis.__opencode4brainOfficeSetup ??= new Map()
  globalThis.__opencode4brainOfficeSetup.set(envDir, new Promise((done) => { resolve = done }))
  const waiting = waitForOffice(envDir, { platform: "darwin", interval: 1, grace: 0, hold: true })
  setTimeout(() => {
    touch(path.join(envDir, "python", "bin", "python3"))
    fs.writeFileSync(path.join(envDir, "versions.json"), JSON.stringify({ python: "1.0.0", libs: "1.0.0" }))
    globalThis.__opencode4brainOfficeSetup.delete(envDir)
    resolve()
  }, 20)
  assert.equal(await waiting, true)
  assert.equal(officeReady(envDir, "darwin"), true)

  // A lock of another live process (this test's parent) counts as busy.
  fs.writeFileSync(path.join(envDir, ".lock"), String(process.ppid))
  assert.equal(officeReady(envDir, "darwin"), false)
})

test("the skill is copied with this machine's paths; on Windows it names the shell", () => {
  // The temporary folders are this machine's: on Windows only the Windows cases.
  const cases = [["darwin", "posix"], ["win32", "powershell"], ["win32", "bash"]].filter(([platform]) => platform === "win32" || process.platform !== "win32")
  for (const [platform, shell] of cases) {
    const config = temp()
    const envDir = path.join(temp(), "python env")
    const result = installSkill({ root, config, envDir, platform, shell, version: "9.9.9" })
    assert.equal(result.changed, true)
    const skill = path.join(config, "skills", "make-it-click")
    const text = fs.readFileSync(path.join(skill, "references", "explainer-videos.md"), "utf8")
    assert.doesNotMatch(text + fs.readFileSync(path.join(skill, "SKILL.md"), "utf8"), /__[A-Z]+__/)
    const python = platform === "win32" ? path.join(envDir, "video", "venv", "Scripts", "python.exe") : path.join(envDir, "video", "venv", "bin", "python")
    const slash = (file) => (platform === "win32" ? file.replace(/\\/g, "/") : file)
    assert.ok(text.includes(`\`"${slash(python)}" ${shellPath(path.join(skill, "scripts", "video.py"), platform, shell)}\``), "quoted paths: " + text.slice(0, 800))
    assert.ok(text.includes(`\`${slash(path.join(skill, "scripts"))}/explainer.py\``), "a file to read: not quoted")
    assert.equal(text.includes("PowerShell"), shell === "powershell")
    assert.equal(text.includes("Git Bash"), shell === "bash")
    for (const file of ["video.py", "explainer.py", "ste_check.py"]) assert.ok(fs.existsSync(path.join(skill, "scripts", file)))
    assert.equal(fs.readFileSync(path.join(skill, ".opencode-make-it-click-version"), "utf8"), "9.9.9\n" + envDir + "\n" + shell + "\n")
    assert.equal(installSkill({ root, config, envDir, platform, shell, version: "9.9.9" }).changed, false)
    assert.equal(installSkill({ root, config, envDir, platform, shell, version: "9.9.8" }).changed, false, "an older package leaves a newer copy")
    assert.equal(installSkill({ root, config, envDir, platform, shell, version: "9.9.10" }).changed, true)
    assert.equal(installSkill({ root, config, envDir: path.join(temp(), "other"), platform, shell, version: "9.9.10" }).changed, true, "another environment")
    assert.equal(installSkill({ root, config, envDir: path.join(temp(), "other"), platform, shell: shell === "bash" ? "powershell" : "bash", version: "9.9.10" }).changed, true, "another shell")
  }
})

test("a path in the skill: `/` on Windows, double quotes unless it is plain; the shell from SHELL", () => {
  assert.equal(shellPath("/a/b.py", "darwin", "posix"), "/a/b.py")
  assert.equal(shellPath("/a b/$x.py", "darwin", "posix"), '"/a b/\\$x.py"')
  assert.equal(shellPath("C:\\Users\\A B\\v.py", "win32", "bash"), '"C:/Users/A B/v.py"')
  assert.equal(shellPath("\\\\server\\share\\v.py", "win32", "bash"), "//server/share/v.py")
  assert.equal(shellKind("darwin", {}), "posix")
  assert.equal(shellKind("win32", { SHELL: "C:\\Program Files\\Git\\bin\\bash.exe" }), "bash")
  assert.equal(shellKind("win32", { OPENCODE_GIT_BASH_PATH: "C:/Program Files/Git/bin/bash.exe" }), "bash")
  assert.equal(shellKind("win32", { SHELL: "powershell.exe" }), "powershell")
  assert.equal(shellKind("win32", {}), "powershell")
})

test("the copy opencode4brain 0.18.0 installed is taken over, also when it wrote it again later", () => {
  const config = temp()
  const envDir = temp()
  const skill = path.join(config, "skills", "make-it-click")
  touch(path.join(skill, "SKILL.md"))
  fs.writeFileSync(path.join(skill, ".opencode4brain-version"), "0.18.0\n" + envDir + "\n")
  assert.equal(installSkill({ root, config, envDir, platform: "darwin" }).changed, true)
  assert.equal(fs.existsSync(path.join(skill, ".opencode4brain-version")), false)
  assert.match(fs.readFileSync(path.join(skill, "SKILL.md"), "utf8"), /^---\nname: make-it-click/)
  assert.equal(installSkill({ root, config, envDir, platform: "darwin" }).changed, false)
  // An old opencode4brain started once more (going back a release) and wrote its copy again.
  fs.writeFileSync(path.join(skill, ".opencode4brain-version"), "0.18.0\n" + envDir + "\n")
  assert.equal(installSkill({ root, config, envDir, platform: "darwin" }).changed, true)
})

test("switched off: neither skill nor environment", () => {
  assert.equal(start({ enabled: false }, {}), null)
  assert.equal(start({}, { OPENCODE4BRAIN_VIDEO: "off" }), null)
})

test("a folder copy under plugins/ steps aside once opencode.json names the Git install", () => {
  const config = temp()
  const local = path.join(config, "plugins", "opencode-make-it-click")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-make-it-click" }))
  assert.equal(packageInstallConfigured(config), false)
  assert.equal(retireLocalCopy({ root: local, config }), "")
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugin: ["git+https://github.com/alexioklini/opencode4brain.git#make-it-click-v1.0.0::path:make-it-click"] }))
  assert.equal(packageInstallConfigured(config), true)
  assert.match(retireLocalCopy({ root: local, config }), /opencode-make-it-click\.local-copy-/)
  assert.equal(fs.existsSync(local), false)
})

test("the skill is used on request only", () => {
  const head = fs.readFileSync(path.join(root, "skills", "make-it-click", "SKILL.md"), "utf8").split("---")[1]
  assert.match(head, /ONLY when the user asks/)
})

test("Windows on ARM takes the x64 packages, through Windows 11's emulation", () => {
  assert.equal(platformKey("win32", "arm64"), "win_amd64")
  assert.equal(platformKey("win32", "x64"), "win_amd64")
  assert.equal(platformKey("darwin", "arm64"), "macos_arm64")
  assert.equal(platformKey("darwin", "x64"), "")
})
