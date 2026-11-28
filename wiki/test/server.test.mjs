import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import { compareVersions, findPython, installAssets, packageInstallConfigured, retireLocalCopy } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-wiki-"))
const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version

test("versions compare numerically", () => {
  assert.equal(compareVersions("1.10.0", "1.9.9"), 1)
  assert.equal(compareVersions("1.1.0", "1.1.0"), 0)
  assert.equal(compareVersions("", "1.0.0"), -1)
})

test("python is chosen per platform and by what actually runs", () => {
  assert.equal(findPython("darwin", (command) => command === "python3"), "python3")
  assert.equal(findPython("darwin", (command) => command === "python"), "python")
  assert.equal(findPython("win32", (command) => command === "py"), "py -3")
  assert.equal(findPython("win32", () => false), "python")
  assert.equal(findPython("linux", () => false), "python3")
})

test("first install writes skill, command and marker with the local interpreter", () => {
  const config = temp()
  const result = installAssets({ root, config, python: "python3" })
  assert.equal(result.changed, true)
  const command = fs.readFileSync(path.join(config, "commands", "wiki.md"), "utf8")
  assert.match(command, /!`python3 \S*wiki_cmd\.py \$ARGUMENTS`/)
  assert.doesNotMatch(command, /__PYTHON__|__WIKI_CMD__/)
  const skill = fs.readFileSync(path.join(config, "skills", "llm-wiki", "SKILL.md"), "utf8")
  assert.doesNotMatch(skill, /\bpython scripts\//)
  assert.match(skill, /python3 scripts\/wiki\.py/)
  assert.equal(fs.readFileSync(path.join(config, "skills", "llm-wiki", ".opencode-wiki-version"), "utf8").trim(), version)
  assert.equal(installAssets({ root, config, python: "python3" }).changed, false)
})

test("an older or unmarked install is updated, a newer one is kept", () => {
  const config = temp()
  installAssets({ root, config, python: "python" })
  const skillFile = path.join(config, "skills", "llm-wiki", "SKILL.md")
  const marker = path.join(config, "skills", "llm-wiki", ".opencode-wiki-version")
  fs.writeFileSync(skillFile, "old")
  fs.writeFileSync(marker, "0.9.0\n")
  assert.equal(installAssets({ root, config, python: "python" }).changed, true)
  assert.notEqual(fs.readFileSync(skillFile, "utf8"), "old")
  fs.writeFileSync(skillFile, "legacy")
  fs.rmSync(marker)
  assert.equal(installAssets({ root, config, python: "python" }).changed, true)
  fs.writeFileSync(skillFile, "newer")
  fs.writeFileSync(marker, "99.0.0\n")
  assert.equal(installAssets({ root, config, python: "python" }).changed, false)
  assert.equal(fs.readFileSync(skillFile, "utf8"), "newer")
})

test("a path with spaces is quoted in the command", () => {
  const config = path.join(temp(), "with space")
  installAssets({ root, config, python: "py -3" })
  assert.match(fs.readFileSync(path.join(config, "commands", "wiki.md"), "utf8"), /!`py -3 "[^"]+wiki_cmd\.py" \$ARGUMENTS`/)
})

test("a second local copy under plugins/ is moved away, the running copy stays", () => {
  const config = temp()
  const local = path.join(config, "plugins", "opencode-wiki")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-wiki" }))
  assert.equal(retireLocalCopy({ root: local, config }), "")
  assert.ok(fs.existsSync(local))
  const backup = retireLocalCopy({ root, config })
  assert.ok(backup && fs.existsSync(path.join(backup, "package.json")))
  assert.ok(!fs.existsSync(local))
  const other = path.join(config, "plugins", "opencode-wiki")
  fs.mkdirSync(other, { recursive: true })
  fs.writeFileSync(path.join(other, "package.json"), JSON.stringify({ name: "something-else" }))
  assert.equal(retireLocalCopy({ root, config }), "")
  assert.ok(fs.existsSync(other))
})

test("the folder copy retires itself once opencode.json names a package install", () => {
  const config = temp()
  const local = path.join(config, "plugins", "opencode-wiki")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-wiki" }))
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugins: [{ package: local, options: { wiki: "D:/kunden/opencode-wiki" } }] }))
  assert.equal(packageInstallConfigured(config), false)
  assert.equal(retireLocalCopy({ root: local, config }), "")
  fs.writeFileSync(path.join(config, "opencode.json"),
    '{ // comment\n "plugins": ["git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.1.0::path:wiki"] }')
  assert.equal(packageInstallConfigured(config), true)
  const backup = retireLocalCopy({ root: local, config })
  assert.ok(backup && !fs.existsSync(local))
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugins: ["git+https://github.com/alexioklini/opencode4brain.git#v0.3.3"] }))
  assert.equal(packageInstallConfigured(config), false)
})
