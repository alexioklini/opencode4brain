// The server half: the skill is copied with the program's path, kept when as new, never downgraded;
// the plugin registers no tool and no hook; the package carries what a Git install needs.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { compareVersions, installAssets, packageInstallConfigured, retireLocalCopy, shellPath } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-mail-kalender-"))
const pkg = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8"))
const skillDir = (config) => path.join(config, "skills", "mail-kalender")

test("plugin id, version 1.x, no tool and no hook", () => {
  assert.equal(plugin.id, "opencode-mail-kalender")
  assert.equal(pkg.name, "opencode-mail-kalender")
  assert.equal(compareVersions(pkg.version, "1.0.0") >= 0, true)
  assert.deepEqual(Object.keys(plugin).sort(), ["id", "setup"])
  for (const file of ["server.js", "programm.js"]) {
    assert.doesNotMatch(fs.readFileSync(path.join(root, file), "utf8"), /tool\s*:|\.hook\(|registerTool/)
  }
})

test("the files list holds everything server.js loads and the skill", () => {
  for (const entry of pkg.files) assert.ok(fs.existsSync(path.join(root, entry)), entry)
  assert.ok(pkg.files.includes("programm.js") && pkg.files.includes("packages.json") && pkg.files.includes("skills/"))
})

test("first install writes the program's path and the status file into the skill", () => {
  const config = temp()
  const result = installAssets({ config, platform: "darwin" })
  assert.equal(result.changed, true)
  const text = fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8")
  assert.doesNotMatch(text, /__BRAIN_MAIL__|__STATUS__/)
  assert.ok(text.includes(`${path.join(config, "mail-kalender", "bin", "brain-mail")} <command>`))
  assert.ok(text.includes(path.join(config, "mail-kalender", "status.json")))
  assert.equal(fs.readFileSync(path.join(skillDir(config), ".opencode-mail-kalender-version"), "utf8").split("\n")[0], pkg.version)
  assert.equal(installAssets({ config, platform: "darwin" }).changed, false)
})

test("Windows: the path with / and .exe, quoted when it holds a space", () => {
  assert.equal(shellPath("C:\\Users\\Max Muster\\.config\\opencode\\mail-kalender\\bin\\brain-mail.exe", "win32"),
    '"C:/Users/Max Muster/.config/opencode/mail-kalender/bin/brain-mail.exe"')
  const config = temp()
  installAssets({ config, platform: "win32" })
  const text = fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8")
  assert.match(text, /brain-mail\.exe/)
  assert.doesNotMatch(text.split("\n").find((line) => line.includes("brain-mail.exe")), /\\/)
})

test("a newer installed skill is not downgraded", () => {
  const config = temp()
  installAssets({ config, platform: "darwin" })
  fs.writeFileSync(path.join(skillDir(config), ".opencode-mail-kalender-version"), "9.0.0\nx\n")
  fs.writeFileSync(path.join(skillDir(config), "SKILL.md"), "newer")
  assert.equal(installAssets({ config, platform: "darwin" }).changed, false)
  assert.equal(fs.readFileSync(path.join(skillDir(config), "SKILL.md"), "utf8"), "newer")
})

test("the skill: name, description, the rules for writing, read instead of cat", () => {
  const text = fs.readFileSync(path.join(root, "skills", "mail-kalender", "SKILL.md"), "utf8")
  assert.match(text, /^---\nname: mail-kalender\ndescription: /)
  assert.ok(text.length < 5500, `SKILL.md has ${text.length} characters`)
  assert.match(text, /Never send it yourself, never run `ausgang senden`/)
  assert.match(text, /with `read`/)
  assert.match(text, /__BRAIN_MAIL__/)
  assert.match(text, /__STATUS__/)
})

test("a package install in opencode.json retires a local copy", () => {
  const config = temp()
  const local = path.join(config, "plugins", "opencode-mail-kalender")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-mail-kalender" }))
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugin: ["git+https://x/y.git#mail-kalender-v1.0.0::path:mail-kalender"] }))
  assert.equal(packageInstallConfigured(config), true)
  assert.match(retireLocalCopy({ root, config }), /opencode-mail-kalender\.local-copy-/)
  assert.equal(fs.existsSync(local), false)
})
