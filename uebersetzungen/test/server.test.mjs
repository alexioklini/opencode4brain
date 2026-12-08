// The server half: the skill is copied with the full command, kept when as new, never downgraded;
// the plugin registers no tool and no hook.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { compareVersions, findPython, installAssets, packageInstallConfigured, shellPath } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-uebersetzungen-"))
const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version
const skillDir = (config) => path.join(config, "skills", "uebersetzen")

test("plugin id, version 1.x, no tool and no hook", () => {
  assert.equal(plugin.id, "opencode-uebersetzungen")
  assert.equal(compareVersions(version, "1.0.0") >= 0, true)
  assert.deepEqual(Object.keys(plugin).sort(), ["id", "setup"])
  const source = fs.readFileSync(path.join(root, "server.js"), "utf8")
  assert.doesNotMatch(source, /tool\s*:|\.hook\(|registerTool/)
})

test("python: the shared python-env first", () => {
  assert.equal(findPython("darwin", () => true, "/h/python-env/venv/bin/python"), "/h/python-env/venv/bin/python")
  assert.equal(findPython("win32", (command) => command === "py", ""), "py -3")
  assert.equal(shellPath("C:\\A B\\x.py", "win32"), '"C:/A B/x.py"')
})

test("first install copies skill and script and writes the full command", () => {
  const config = temp()
  const result = installAssets({ root, config, python: "python3" })
  assert.equal(result.changed, true)
  const skill = fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8")
  const script = path.join(skillDir(config), "scripts", "uebersetzen.py")
  assert.ok(fs.existsSync(script))
  assert.ok(skill.includes(`python3 ${shellPath(script)} extract`))
  assert.doesNotMatch(skill, /python scripts\/uebersetzen\.py/)
  assert.equal(fs.readFileSync(path.join(skillDir(config), ".opencode-uebersetzungen-version"), "utf8").split("\n")[0], version)
})

test("same or newer version stays, older is replaced, missing script is restored", () => {
  const config = temp()
  installAssets({ root, config, python: "python3" })
  assert.equal(installAssets({ root, config, python: "python3" }).changed, false)
  fs.writeFileSync(path.join(skillDir(config), ".opencode-uebersetzungen-version"), "99.0.0\n")
  assert.equal(installAssets({ root, config, python: "python3" }).changed, false)
  fs.writeFileSync(path.join(skillDir(config), ".opencode-uebersetzungen-version"), "0.1.0\n")
  assert.equal(installAssets({ root, config, python: "python3" }).changed, true)
  fs.rmSync(path.join(skillDir(config), "scripts", "uebersetzen.py"))
  assert.equal(installAssets({ root, config, python: "python3" }).changed, true)
})

test("a package install is recognised in opencode.json", () => {
  const config = temp()
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugin: ["git+https://github.com/x/opencode4brain.git#uebersetzungen-v1.0.0::path:uebersetzungen"] }))
  assert.equal(packageInstallConfigured(config), true)
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugin: ["./uebersetzungen"] }))
  assert.equal(packageInstallConfigured(config), false)
})
