// The skill tambas: Windows only, the office Python's path and the script's path written in, the
// copy of opencode4brain ≤ 0.22.2 replaced whole (one tambas skill), never downgraded; no tool, no hook.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { installAssets, packageInstallConfigured, pythonEnvDir, retireLocalCopy, shellOf, shellPath } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-tambas-"))
const pkg = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8"))
const envDir = "C:\\Users\\Max Muster\\AppData\\Roaming\\opencode\\python-env"
const skill = (config) => path.join(config, "skills", "tambas")

test("plugin id, files, no tool and no hook", () => {
  assert.equal(plugin.id, "opencode-tambas")
  assert.equal(pkg.name, "opencode-tambas")
  assert.deepEqual(Object.keys(plugin).sort(), ["id", "setup"])
  assert.doesNotMatch(fs.readFileSync(path.join(root, "server.js"), "utf8"), /tool\s*:|\.hook\(|registerTool|mcp\.transform/)
  for (const entry of pkg.files) assert.ok(fs.existsSync(path.join(root, entry)), entry)
})

test("Git Bash: paths with /, quoted; pyodbc and the access fields beside the skill", () => {
  const config = temp()
  const result = installAssets({ config, envDir, platform: "win32", shell: "bash" })
  assert.equal(result.changed, true)
  const text = fs.readFileSync(path.join(skill(config), "SKILL.md"), "utf8")
  assert.doesNotMatch(text, /__[A-Z0-9]+__/)
  assert.ok(text.includes('"C:/Users/Max Muster/AppData/Roaming/opencode/python-env/venv/Scripts/python.exe" '), text.slice(0, 900))
  assert.ok(text.includes("/skills/tambas/scripts/tambas.py"))
  assert.ok(text.includes("C:/Users/Max Muster/AppData/Roaming/opencode/python-env/status.json"))
  assert.ok(!text.includes("PowerShell"))
  for (const file of ["zugang.json", "scripts/vendor/win_amd64/pyodbc.cp312-win_amd64.pyd", "references/katalog.md"]) {
    assert.ok(fs.existsSync(path.join(skill(config), file)), file)
  }
  assert.equal(fs.readFileSync(path.join(skill(config), ".opencode-tambas-version"), "utf8"), `${pkg.version}\n${envDir}\nbash\n`)
  assert.equal(installAssets({ config, envDir, platform: "win32", shell: "bash" }).changed, false)
  assert.equal(installAssets({ config, envDir, platform: "win32", shell: "powershell" }).changed, true, "another shell: the text follows")
  assert.match(fs.readFileSync(path.join(skill(config), "SKILL.md"), "utf8"), /The shell is PowerShell: join commands with `;`, not `&&`\. The path is quoted: put `&` before it[^\n]*\n\nIf `"C:\/Users/)
})

test("not on macOS", () => {
  const config = temp()
  assert.equal(installAssets({ config, envDir: "/env", platform: "darwin" }).changed, false)
  assert.ok(!fs.existsSync(skill(config)))
})

test("the copy of opencode4brain 0.22.2 is replaced whole: one skill, old files gone", () => {
  const config = temp()
  fs.mkdirSync(path.join(skill(config), "scripts"), { recursive: true })
  fs.writeFileSync(path.join(skill(config), "SKILL.md"), "old")
  fs.writeFileSync(path.join(skill(config), "scripts", "alt.py"), "")
  fs.writeFileSync(path.join(skill(config), ".opencode4brain-version"), "0.22.2\n" + envDir + "\nbash\n")
  assert.equal(installAssets({ config, envDir, platform: "win32", shell: "bash" }).previous, "opencode4brain")
  assert.ok(!fs.existsSync(path.join(skill(config), ".opencode4brain-version")))
  assert.ok(!fs.existsSync(path.join(skill(config), "scripts", "alt.py")))
  // An old opencode4brain wrote over it again (a device between two updates): taken back.
  fs.writeFileSync(path.join(skill(config), ".opencode4brain-version"), "0.22.2\n")
  assert.equal(installAssets({ config, envDir, platform: "win32", shell: "bash" }).changed, true)
})

test("a newer copy is not downgraded", () => {
  const config = temp()
  installAssets({ config, envDir, platform: "win32", shell: "bash" })
  fs.writeFileSync(path.join(skill(config), ".opencode-tambas-version"), "9.0.0\nx\ny\n")
  fs.writeFileSync(path.join(skill(config), "SKILL.md"), "newer")
  assert.equal(installAssets({ config, envDir, platform: "win32", shell: "bash" }).changed, false)
  assert.equal(fs.readFileSync(path.join(skill(config), "SKILL.md"), "utf8"), "newer")
})

test("the office Python's folder and the shell as opencode4brain reckons them", () => {
  assert.equal(pythonEnvDir({ APPDATA: "C:\\Users\\A\\AppData\\Roaming" }, "C:\\Users\\A", "win32"), path.join("C:\\Users\\A\\AppData\\Roaming", "opencode", "python-env"))
  assert.equal(pythonEnvDir({ XDG_CONFIG_HOME: "/x" }, "/h", "win32"), path.join("/x", "opencode", "python-env"))
  assert.equal(pythonEnvDir({ OPENCODE_PYTHON_ENV: "/e" }), "/e")
  assert.equal(shellOf("win32", { SHELL: "C:\\Program Files\\Git\\bin\\bash.exe" }), "bash")
  assert.equal(shellOf("win32", {}), "powershell")
  assert.equal(shellPath("C:\\A B\\x.py", "win32", "bash"), '"C:/A B/x.py"')
})

test("the skill: read-only, the connector first, no access data in the text", () => {
  const text = fs.readFileSync(path.join(root, "skills", "tambas", "SKILL.md"), "utf8")
  assert.match(text, /^---\nname: tambas\ndescription: /)
  assert.match(text, /connector TAMBAS \(tools `tambas_query`/)
  assert.match(text, /Read-only/)
  assert.ok(text.length < 9000, `SKILL.md has ${text.length} characters`)
  const fields = JSON.parse(fs.readFileSync(path.join(root, "skills", "tambas", "zugang.json"), "utf8")).fields.map((f) => f.key)
  assert.ok(fields.includes("TAMBAS_PASSWORD") && fields.includes("TAMBAS_HOST"))
})

test("a package install in opencode.json retires a local copy", () => {
  const config = temp()
  const local = path.join(config, "plugins", "opencode-tambas")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-tambas" }))
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugin: ["git+https://x/y.git#tambas-v1.0.0::path:tambas"] }))
  assert.equal(packageInstallConfigured(config), true)
  assert.match(retireLocalCopy({ root, config }), /opencode-tambas\.local-copy-/)
})

// A Python 3 to run the script's message with (none on the machine: the test is skipped).
const python = ["python3", "python"].find((name) => {
  try { return execFileSync(name, ["-c", "import sys; print(sys.version_info[0])"]).toString().trim() === "3" } catch { return false }
})

test("no connection: one message and stop, no list of drivers to try one after the other", { skip: !python }, () => {
  const text = fs.readFileSync(path.join(root, "skills", "tambas", "SKILL.md"), "utf8")
  assert.match(text, /or that the connection failed, tell the user exactly that in one sentence and stop: no second try/)
  assert.match(text, /If the connector is on but does not work \(a system line says so, or its tools are missing\), tell the user and stop/)
  const scripts = path.join(root, "skills", "tambas", "scripts")
  const run = (error) => execFileSync(python, ["-I", "-c", "import sys; sys.path.insert(0, sys.argv[1]); import tambas\n" +
    "print(tambas.connection_failed(Exception(sys.argv[2]), 'ODBC Driver 17 for SQL Server', lambda: ['SQL Server'], 'Geheim-1'))", scripts, error]).toString()
  const host = run("('08001', '[08001] TCP Provider: No such host is known. PWD=Geheim-1')")
  assert.match(host, /^Connection failed: .*No such host is known.*and stop: no other driver, server, option or Python/)
  assert.doesNotMatch(host, /Geheim-1|installed:/)
  assert.match(run("('IM002', '[IM002] Data source name not found and no default driver specified')"),
    /the ODBC driver "ODBC Driver 17 for SQL Server" of the access data is not installed \(installed: SQL Server\)/)
})
