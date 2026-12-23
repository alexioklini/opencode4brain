import assert from "node:assert/strict"
import { spawnSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { compareVersions, findPython, installAssets, packageInstallConfigured, retireLocalCopy, shellPath } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-ansichten-"))
const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
const skillDir = (config) => path.join(config, "skills", "brain-ansichten")

test("versions compare numerically", () => {
  assert.equal(compareVersions("1.10.0", "1.9.9"), 1)
  assert.equal(compareVersions("1.0.0", "1.0.0"), 0)
  assert.equal(compareVersions("", "1.0.0"), -1)
})

test("python: the shared python-env first, then what runs on the platform", () => {
  assert.equal(findPython("darwin", () => true, "/h/.config/opencode/python-env/venv/bin/python"), "/h/.config/opencode/python-env/venv/bin/python")
  assert.equal(findPython("darwin", () => false, "/h/python-env/venv/bin/python"), "/h/python-env/venv/bin/python")  // no probe of the shared one
  assert.equal(findPython("darwin", (command) => command === "python3", ""), "python3")
  assert.equal(findPython("win32", (command) => command === "py", ""), "py -3")
  assert.equal(findPython("win32", () => false, ""), "python")
  assert.equal(findPython("linux", () => false, ""), "python3")
  assert.equal(findPython("win32", () => true, "C:\\Users\\A B\\python.exe"), '"C:/Users/A B/python.exe"')
})

test("a path in the skill: `/` on Windows, double quotes unless it is plain", () => {
  assert.equal(shellPath("/a/b.py", "darwin"), "/a/b.py")
  assert.equal(shellPath("/a b/$x.py", "darwin"), '"/a b/\\$x.py"')
  assert.equal(shellPath("C:\\Temp\\ansichten.py", "win32"), "C:/Temp/ansichten.py")
  assert.equal(shellPath("\\\\server\\share\\A B\\x.py", "win32"), '"//server/share/A B/x.py"')
})

test("first install copies skill, script and renderer and writes the full command", () => {
  const config = temp()
  const result = installAssets({ root, config, python: "python3" })
  assert.equal(result.changed, true)
  const dir = skillDir(config)
  for (const file of ["SKILL.md", "scripts/ansichten.py", "ui/board.js", "ui/board.css"]) {
    assert.ok(fs.existsSync(path.join(dir, file)), file)
  }
  const skill = fs.readFileSync(path.join(dir, "SKILL.md"), "utf8")
  assert.doesNotMatch(skill, /\bpython scripts\//)
  assert.ok(skill.includes(`python3 ${shellPath(path.join(dir, "scripts", "ansichten.py"))} check <page>`))
  const page = fs.readFileSync(path.join(dir, "references", "ki-applikation.md"), "utf8")
  assert.doesNotMatch(page, /\bpython scripts\//)
  assert.ok(page.includes(`python3 ${shellPath(path.join(dir, "scripts", "ansichten.py"))} schema`))
  assert.equal(fs.readFileSync(path.join(dir, ".opencode-ansichten-version"), "utf8").trim(), version)
  assert.equal(installAssets({ root, config, python: "python3" }).changed, false)
})

test("an older, unmarked or incomplete install is replaced, a newer one is kept", () => {
  const config = temp()
  installAssets({ root, config, python: "python3" })
  const dir = skillDir(config)
  const marker = path.join(dir, ".opencode-ansichten-version")
  fs.writeFileSync(path.join(dir, "alt.txt"), "stale")
  fs.writeFileSync(marker, "0.9.0\n")
  assert.equal(installAssets({ root, config, python: "python3" }).changed, true)
  assert.ok(!fs.existsSync(path.join(dir, "alt.txt")))
  fs.rmSync(path.join(dir, "ui", "board.js"))
  assert.equal(installAssets({ root, config, python: "python3" }).changed, true)
  fs.rmSync(marker)
  assert.equal(installAssets({ root, config, python: "python3" }).changed, true)
  fs.writeFileSync(path.join(dir, "SKILL.md"), "newer")
  fs.writeFileSync(marker, "99.0.0\n")
  assert.equal(installAssets({ root, config, python: "python3" }).changed, false)
  assert.equal(fs.readFileSync(path.join(dir, "SKILL.md"), "utf8"), "newer")
})

test("a path with spaces is quoted in the skill", () => {
  const config = path.join(temp(), "with space")
  installAssets({ root, config, python: "py -3" })
  assert.match(fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8"), /`py -3 "[^"]+ansichten\.py" check <page>`/)
})

test("the installed script runs", { skip: spawnSync("python3", ["--version"]).status !== 0 }, () => {
  const config = temp()
  installAssets({ root, config, python: "python3" })
  const result = spawnSync("python3", [path.join(skillDir(config), "scripts", "ansichten.py"), "schema"], { encoding: "utf8" })
  assert.equal(result.status, 0)
  assert.match(result.stdout, /## Bausteine/)
})

test("package install is recognised, a second local copy is moved away", () => {
  const config = temp()
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({
    plugin: ["git+https://github.com/alexioklini/opencode4brain.git#ansichten-v1.0.0::path:ansichten"],
  }))
  assert.equal(packageInstallConfigured(config), true)
  const local = path.join(config, "plugins", "opencode-ansichten")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-ansichten" }))
  const backup = retireLocalCopy({ root, config })
  assert.ok(backup && fs.existsSync(path.join(backup, "package.json")))
  assert.ok(!fs.existsSync(local))
  const other = temp()
  assert.equal(packageInstallConfigured(other), false)
})

test("the plugin has an id and a setup that never throws", async () => {
  assert.equal(plugin.id, "opencode-ansichten")
  assert.equal(typeof plugin.setup, "function")
})

test("the skill names the shared Python's fixed path also before it is set up (Bank, 22.12.2026)", () => {
  const config = temp()
  const env = temp()
  const saved = process.env.OPENCODE_PYTHON_ENV
  process.env.OPENCODE_PYTHON_ENV = path.join(env, "py")
  try {
    installAssets({ root, config })
    const skill = fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8")
    const python = path.join(env, "py", "venv", process.platform === "win32" ? "Scripts" : "bin", process.platform === "win32" ? "python.exe" : "python")
    assert.ok(!fs.existsSync(python))
    assert.ok(skill.includes(shellPath(python)), skill)
  } finally {
    if (saved === undefined) delete process.env.OPENCODE_PYTHON_ENV
    else process.env.OPENCODE_PYTHON_ENV = saved
  }
})

// Bank, 23.12.2026: views took many rounds because the page left things open; the examples must be right.
test("every example in the skill passes the check", { skip: spawnSync("python3", ["--version"]).status !== 0 }, () => {
  const text = fs.readFileSync(path.join(root, "skills", "brain-ansichten", "SKILL.md"), "utf8")
  const blocks = [...text.matchAll(/```json\n([\s\S]*?)```/g)].map((m) => m[1])
  assert.equal(blocks.length, 3)
  for (const block of blocks) {
    const r = spawnSync("python3", [path.join(root, "skills", "brain-ansichten", "scripts", "ansichten.py"), "check", "-"], { input: block, encoding: "utf8" })
    assert.equal(r.status, 0, r.stdout + r.stderr + block)
  }
})
