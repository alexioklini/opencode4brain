// The office part of the server half as built (dist/server.js): where the environment lies,
// when something is set up, the skill copy, and the ways a package is fetched. Nothing is
// installed here; test/office.e2e.mjs sets up a real environment.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"

process.env.OPENCODE4BRAIN_OFFICE = "off"
const root = fileURLToPath(new URL("..", import.meta.url))
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const { office } = await import("../dist/server.js?office" + Date.now())
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "office-test-"))
const sha = (text) => createHash("sha256").update(text).digest("hex")

// An environment that looks set up, for the checks that only read versions.json.
function fakeEnv(versions) {
  const dir = temp()
  for (const file of ["python/bin/python3", "venv/bin/python"]) {
    fs.mkdirSync(path.dirname(path.join(dir, file)), { recursive: true })
    fs.writeFileSync(path.join(dir, file), "")
  }
  if (versions) fs.writeFileSync(path.join(dir, "versions.json"), JSON.stringify(versions))
  return dir
}
const packages = (python, libs, files = { macos_arm64: { name: "x.zip", sha256: sha("zip"), size: 3 } }) =>
  ({ python: { version: python, files }, libs: { version: libs, files } })

test("packages exist for macOS arm64 and Windows x64, which Windows on ARM takes too", () => {
  assert.equal(office.platform("darwin", "arm64"), "macos_arm64")
  assert.equal(office.platform("win32", "x64"), "win_amd64")
  assert.equal(office.platform("win32", "arm64"), "win_amd64", "through Windows 11's emulation")
  for (const [platform, arch] of [["darwin", "x64"], ["linux", "x64"], ["win32", "ia32"]]) assert.equal(office.platform(platform, arch), "")
  for (const part of ["python", "libs"]) {
    for (const platform of ["macos_arm64", "win_amd64"]) {
      const entry = office.packages[part].files[platform]
      const version = (office.packages[part].platformVersion || {})[platform] || office.packages[part].version
      assert.match(entry.name, new RegExp(`^office-${part}-${version}-${platform}\\.zip$`))
      assert.match(entry.sha256, /^[0-9a-f]{64}$/)
    }
  }
})

test("the environment lies beside opencode's configuration, on Windows below APPDATA", () => {
  assert.equal(office.envDir({}, "/Users/a", "darwin"), path.join("/Users/a", ".config", "opencode", "python-env"))
  assert.equal(office.envDir({ XDG_CONFIG_HOME: "/x" }, "/Users/a", "darwin"), path.join("/x", "opencode", "python-env"))
  assert.equal(office.envDir({ APPDATA: "C:\\Users\\a\\AppData\\Roaming" }, "C:\\Users\\a", "win32"),
    path.join("C:\\Users\\a\\AppData\\Roaming", "opencode", "python-env"))
  assert.equal(office.envDir({ OPENCODE_PYTHON_ENV: "/elsewhere" }, "/Users/a", "darwin"), "/elsewhere")
  assert.equal(office.interpreter("/e", "darwin"), path.join("/e", "venv", "bin", "python"))
  assert.equal(office.interpreter("E:", "win32"), path.join("E:", "venv", "Scripts", "python.exe"))
})

test("only a part older than the one named is set up; a newer one stays", () => {
  const need = (versions, python, libs) => {
    const { python: p, libs: l } = office.needed(fakeEnv(versions), packages(python, libs), "darwin")
    return [p, l]
  }
  assert.deepEqual(need({ python: "1.0.0", libs: "1.0.0" }, "1.0.0", "1.0.0"), [false, false])
  assert.deepEqual(need({ python: "1.0.0", libs: "1.0.0" }, "1.0.0", "1.1.0"), [false, true], "only the libraries")
  assert.deepEqual(need({ python: "1.0.0", libs: "1.2.0" }, "1.1.0", "1.0.0"), [true, true], "a new Python takes new libraries with it")
  assert.deepEqual(need({ python: "2.0.0", libs: "1.5.0" }, "1.0.0", "1.0.0"), [false, false], "an older plugin leaves a newer environment")
  assert.deepEqual(need(null, "1.0.0", "1.0.0"), [true, true], "no versions.json: a setup that did not finish")
  assert.deepEqual(office.needed(temp(), packages("1.0.0", "1.0.0"), "darwin").python, true)
  // One platform moves on alone (Windows: the Python with the Visual C++ runtime).
  const split = { ...packages("1.0.0", "1.0.0"), python: { version: "1.0.0", platformVersion: { win_amd64: "1.0.1" }, files: {} } }
  assert.equal(office.needed(fakeEnv({ python: "1.0.0", libs: "1.0.0" }), split, "darwin", "arm64").python, false, "the Mac keeps its Python")
})

test("the skill is copied with this machine's paths written into it", (t) => {
  // macOS paths are taken as they are; on Windows the temporary folders have `\`, so this
  // macOS case only runs there (Windows: the tests of office.shellPath).
  if (process.platform === "win32") return t.skip("macOS paths")
  const config = temp()
  // Paths in the skill text as the shell takes them (office.shellPath; on Windows with `/`).
  const shown = (file) => office.shellPath(file, "darwin", "posix")
  const first = office.installSkill({ root: path.join(root, "dist"), config, envDir: "/env dir", platform: "darwin", shell: "posix", version: "0.8.0" })
  assert.equal(first.changed, true)
  const skill = path.join(config, "skills", "office-files")
  const text = fs.readFileSync(path.join(skill, "SKILL.md"), "utf8")
  assert.ok(!/__[A-Z0-9]+__/.test(text), "a placeholder is left")
  assert.ok(text.includes(`${shown(path.join("/env dir", "venv", "bin", "python"))} ${shown(path.join(skill, "scripts", "doc2md.py"))} <file>`), text.slice(0, 900))
  assert.ok(text.includes(path.join("/env dir", "status.json").replace(/\\/g, "/")))
  for (const script of ["doc2md.py", "msg_extract.py"]) assert.ok(fs.existsSync(path.join(skill, "scripts", script)), script)
  // The second skill, for new documents, comes with it: its program, building blocks, icons, fonts and themes.
  const create = path.join(config, "skills", "office-create")
  const createText = fs.readFileSync(path.join(create, "SKILL.md"), "utf8")
  assert.ok(!/__[A-Z0-9]+__/.test(createText), "a placeholder is left in office-create")
  assert.ok(createText.includes(`${shown(path.join("/env dir", "venv", "bin", "python"))} ${shown(path.join(create, "scripts", "mkdoc.py"))} <file.md> --to pdf`), createText.slice(0, 1400))
  for (const file of ["scripts/mkdoc.py", "scripts/docgen/base.typ", "assets/icons/target.svg", "assets/fonts/Inter-Regular.ttf", "themes/standard.json"]) {
    assert.ok(fs.existsSync(path.join(create, file)), file)
  }

  fs.appendFileSync(path.join(skill, "SKILL.md"), "\nmarker")
  const same = { root: path.join(root, "dist"), config, envDir: "/env dir", platform: "darwin", shell: "posix" }
  assert.equal(office.installSkill({ ...same, version: "0.8.0" }).changed, false)
  assert.equal(office.installSkill({ ...same, version: "0.7.0" }).changed, false, "an older plugin does not take the skill back")
  assert.ok(fs.readFileSync(path.join(skill, "SKILL.md"), "utf8").endsWith("marker"))
  assert.equal(office.installSkill({ ...same, version: "0.9.0" }).changed, true)
  assert.equal(office.installSkill({ ...same, envDir: "/other", version: "0.1.0" }).changed, true, "another environment: the paths must follow")
  assert.ok(fs.readFileSync(path.join(skill, "SKILL.md"), "utf8").includes(shown(path.join("/other", "venv", "bin", "python")) + " "))
  assert.equal(office.installSkill({ ...same, envDir: "/other", shell: "bash", version: "0.1.0" }).changed, true, "another shell: the text must follow")

  const windows = temp()
  const envDir = "C:\\Users\\Max Muster\\AppData\\Roaming\\opencode\\python-env"
  office.installSkill({ root: path.join(root, "dist"), config: windows, envDir, platform: "win32", shell: "powershell", version: "1" })
  assert.match(fs.readFileSync(path.join(windows, "skills", "office-create", "SKILL.md"), "utf8"), /The shell is PowerShell: join commands with `;`, not `&&`\.[^\n]*put `&` before it[^\n]*\n\nIf `"C:\/Users\/Max Muster\/AppData\/Roaming\/opencode\/python-env\/venv\/Scripts\/python\.exe"/)
  assert.match(fs.readFileSync(path.join(windows, "skills", "office-files", "SKILL.md"), "utf8"), /The shell is PowerShell: join commands with `;`, not `&&`\. Change a file with `edit`, never with `Get-Content`\/`Set-Content`: they read it in the wrong encoding and ruin umlauts\. The path is quoted: put `&` before it/)
  // Git Bash (what brain-setup sets up): no PowerShell rules; every path with `/`, quoted where needed.
  const bash = temp()
  office.installSkill({ root: path.join(root, "dist"), config: bash, envDir, platform: "win32", shell: "bash", version: "1" })
  const files = fs.readFileSync(path.join(bash, "skills", "office-files", "SKILL.md"), "utf8")
  assert.ok(!files.includes("PowerShell"), files.slice(0, 1200))
  assert.ok(files.includes('`"C:/Users/Max Muster/AppData/Roaming/opencode/python-env/venv/Scripts/python.exe" '), files.slice(0, 1200))
  assert.ok(!/__[A-Z0-9]+__/.test(files) && !/\\(?!n)/.test(files.split("\n").filter((line) => line.includes("python.exe")).join("\n")), "no backslash in a path")
  assert.ok(files.includes("C:/Users/Max Muster/AppData/Roaming/opencode/python-env/status.json"))
  assert.equal(fs.readFileSync(path.join(bash, "skills", "office-files", ".opencode4brain-version"), "utf8"), "1\n" + envDir + "\nbash\n")
  // tambas comes from the plugin opencode-tambas since 0.22.3: none here, on no platform
  for (const dir of [config, windows, bash]) assert.ok(!fs.existsSync(path.join(dir, "skills", "tambas")), "tambas from opencode4brain")
  assert.ok(!fs.existsSync(path.join(root, "dist", "skills", "tambas")), "tambas in dist/")
  for (const dir of [config, bash]) assert.ok(fs.existsSync(path.join(dir, "skills", "infografik", "SKILL.md")), "infografik")
  for (const dir of [config, windows, bash]) assert.ok(!fs.existsSync(path.join(dir, "skills", "recherche")), "recherche: in the system text since 0.36.52")
})

test("every skill the system text tells the model to load is installed by a plugin (Bank WPBNB245, 22.12.2026: »recherche« was not)", () => {
  const core = fs.readFileSync(path.join(root, "src", "core.js"), "utf8")
  const named = [...core.matchAll(/lade (?:zuerst )?den Skill »([a-z0-9-]+)«/g)].map((m) => m[1])
  const config = temp()
  office.installSkill({ root: path.join(root, "dist"), config, envDir: temp(), version: "1" })
  // belege is installed by the server part (with »Gründlich prüfen«), the others by installSkill
  for (const name of named.filter((n) => n !== "belege")) assert.ok(fs.existsSync(path.join(config, "skills", name, "SKILL.md")), name)
})

test("the copy of recherche goes: its rules are in the system text (2026-12-28)", () => {
  const config = temp(), dir = path.join(config, "skills", "recherche")
  fs.mkdirSync(dir, { recursive: true })
  fs.writeFileSync(path.join(dir, "SKILL.md"), "x")
  fs.writeFileSync(path.join(dir, ".opencode4brain-version"), "0.36.51\n")
  office.retireMovedSkills({ config })
  assert.equal(fs.existsSync(dir), false)
  // one the person made stays
  fs.mkdirSync(dir, { recursive: true })
  fs.writeFileSync(path.join(dir, "SKILL.md"), "x")
  office.retireMovedSkills({ config })
  assert.equal(fs.existsSync(dir), true)
})

test("the copy of tambas from 0.22.2 goes, a copy of the plugin opencode-tambas stays", () => {
  const config = temp()
  const skill = path.join(config, "skills", "tambas")
  fs.mkdirSync(skill, { recursive: true })
  fs.writeFileSync(path.join(skill, "SKILL.md"), "old")
  fs.writeFileSync(path.join(skill, ".opencode4brain-version"), "0.22.2\n")
  assert.deepEqual(office.retireMovedSkills({ config }), ["tambas"])
  assert.ok(!fs.existsSync(skill))
  fs.mkdirSync(skill, { recursive: true })
  fs.writeFileSync(path.join(skill, "SKILL.md"), "new")
  fs.writeFileSync(path.join(skill, ".opencode-tambas-version"), "1.0.0\n")
  assert.deepEqual(office.retireMovedSkills({ config }), [])
  fs.writeFileSync(path.join(skill, ".opencode4brain-version"), "0.22.2\n")
  assert.deepEqual(office.retireMovedSkills({ config }), [], "an old plugin wrote over the new copy: the new plugin repairs it")
  assert.ok(fs.existsSync(path.join(skill, "SKILL.md")))
})

test("a path in a skill text: `/` on Windows, double quotes unless it is plain", () => {
  assert.equal(office.shellPath("/a/b/c.py", "darwin", "posix"), "/a/b/c.py")
  assert.equal(office.shellPath("/a b/c.py", "darwin", "posix"), '"/a b/c.py"')
  assert.equal(office.shellPath("/a/$x`y\\z", "darwin", "posix"), '"/a/\\$x\\`y\\\\z"')
  assert.equal(office.shellPath("C:\\Temp\\doc2md.py", "win32", "bash"), "C:/Temp/doc2md.py")
  assert.equal(office.shellPath("C:\\Users\\A B\\py.exe", "win32", "bash"), '"C:/Users/A B/py.exe"')
  assert.equal(office.shellPath("\\\\server\\share\\x.py", "win32", "bash"), "//server/share/x.py")
  assert.equal(office.shellPath("C:\\A B\\$x", "win32", "powershell"), '"C:/A B/$x"')
  assert.equal(office.shell("darwin", {}), "posix")
  assert.equal(office.shell("win32", { SHELL: "C:\\Program Files\\Git\\bin\\bash.exe" }), "bash")
  assert.equal(office.shell("win32", { OPENCODE_GIT_BASH_PATH: "C:/Program Files/Git/bin/bash.exe" }), "bash")
  assert.equal(office.shell("win32", { SHELL: "pwsh.exe", OPENCODE_GIT_BASH_PATH: "C:/Git/bin/bash.exe" }), "powershell")
  assert.equal(office.shell("win32", {}), "powershell")
})

test("nothing is fetched while the environment is as new as named, and none on other platforms", async () => {
  const fetchImpl = async () => { throw new Error("fetched") }
  const envDir = fakeEnv({ python: "1.0.0", libs: "1.0.0" })
  assert.deepEqual(await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", fetchImpl }),
    { state: "ready", changed: false, versions: { python: "1.0.0", libs: "1.0.0" } })
  assert.deepEqual(await office.ensure({ envDir: temp(), platform: "linux", arch: "x64", fetchImpl }), { state: "unsupported" })
})

test("a package with the wrong checksum is not unpacked; the reason is left for the skill", async () => {
  const source = temp()
  fs.writeFileSync(path.join(source, "x.zip"), "tampered")
  const envDir = path.join(temp(), "python-env")
  const result = await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source })
  assert.equal(result.state, "failed")
  assert.match(result.error, /Prüfsumme von x\.zip stimmt nicht/)
  const status = JSON.parse(fs.readFileSync(path.join(envDir, "status.json"), "utf8"))
  assert.equal(status.state, "failed")
  assert.match(status.error, /Prüfsumme/)
  assert.ok(!fs.existsSync(path.join(envDir, "python")) && !fs.existsSync(path.join(envDir, ".lock")), "something was unpacked or the lock is left")
  assert.match((await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source: temp() })).error, /x\.zip fehlt in/)
})

test("from GitHub: the open address first, then the release through the API with the user's access", async () => {
  const calls = []
  const fetchImpl = async (url, init = {}) => {
    calls.push([url, (init.headers || {}).Authorization || "", (init.headers || {}).Accept || ""])
    if (url.startsWith("https://github.com/")) return new Response("", { status: 404 })
    if (url.includes("/releases/tags/")) return new Response(JSON.stringify({ assets: [{ name: "other.zip", url: "https://api.github.com/a/1" }, { name: "x.zip", url: "https://api.github.com/a/2" }] }))
    return new Response("not the package")
  }
  const envDir = path.join(temp(), "python-env")
  const result = await office.ensure({ packages: packages("1.2.3", "1.0.0"), envDir, platform: "darwin", arch: "arm64", fetchImpl, env: { GH_TOKEN: "tok" } })
  assert.deepEqual(calls, [
    ["https://github.com/alexioklini/opencode4brain/releases/download/office-python-v1.2.3/x.zip", "", ""],
    ["https://api.github.com/repos/alexioklini/opencode4brain/releases/tags/office-python-v1.2.3", "Bearer tok", "application/vnd.github+json"],
    ["https://api.github.com/a/2", "Bearer tok", "application/octet-stream"],
  ])
  assert.match(result.error, /Prüfsumme/, "what came from the network is checked too")

  // A public mirror or an internal server: one request, no access asked for.
  calls.length = 0
  await office.ensure({ packages: packages("1.2.3", "1.0.0"), envDir, platform: "darwin", arch: "arm64", fetchImpl, source: "https://intern.example/office/" })
  assert.deepEqual(calls, [["https://intern.example/office/x.zip", "", ""]])
})

test("a second process does not set up at the same time", async () => {
  const envDir = temp()
  fs.writeFileSync(path.join(envDir, ".lock"), String(process.ppid))
  assert.deepEqual(await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source: temp() }), { state: "busy" })
  // The lock of a process that is gone is taken over.
  fs.writeFileSync(path.join(envDir, ".lock"), "999999999")
  assert.equal((await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source: temp() })).state, "failed")
})

test("opencode loads the plugin once per project: copies in one process share one setup", async () => {
  // A second copy of the module, as a second project gets it: own variables, same process number.
  const { office: second } = await import("../dist/server.js?office-second" + Date.now())
  const envDir = path.join(temp(), "python-env")
  let fetched = 0
  const fetchImpl = async () => {
    fetched++
    await new Promise((resolve) => setTimeout(resolve, 60))
    return new Response("not the package")
  }
  const options = { packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source: "https://pakete.example/office", fetchImpl }
  const results = await Promise.all([office.ensure(options), second.ensure(options), office.ensure(options)])
  assert.equal(fetched, 1, "the package was fetched more than once")
  assert.deepEqual(results.map((result) => result.state), ["failed", "failed", "failed"])
  assert.match(results[0].error, /Prüfsumme/)
  assert.ok(!fs.existsSync(path.join(envDir, ".lock")), "the lock is left")
  // Afterwards a new run starts again.
  await office.ensure(options)
  assert.equal(fetched, 2)
})

test("a download that breaks off is a failed setup, with nothing half left behind", async () => {
  const envDir = path.join(temp(), "python-env")
  const body = new ReadableStream({
    start(controller) { controller.enqueue(new TextEncoder().encode("half")) },
    pull(controller) { controller.error(new Error("Verbindung getrennt")) },
  })
  const fetchImpl = async () => new Response(body)
  const result = await office.ensure({ packages: packages("1.0.0", "1.0.0"), envDir, platform: "darwin", arch: "arm64", source: "https://pakete.example/office", fetchImpl })
  assert.equal(result.state, "failed")
  assert.match(result.error, /Verbindung getrennt/)
  assert.deepEqual(fs.readdirSync(path.join(envDir, "downloads")), [], "a part file is left")
  assert.equal(JSON.parse(fs.readFileSync(path.join(envDir, "status.json"), "utf8")).state, "failed")
})

// Bank WPBNB220, 23.12.2026: the model wrote `python x.py` in a chat about mails and got the Store's stub.
test("`python` and `python3` in the chat's shell are the shared environment", async () => {
  const { execFileSync } = await import("node:child_process")
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "office-py ")) // a blank in the path
  try {
    const real = path.join(dir, "venv", "bin", "python")
    const hook = office.shellHook({ envDir: dir, platform: "linux", env: { PATH: "/usr/bin:/bin" } })
    const early = {}
    hook(early)
    assert.equal(early.env, undefined, "the environment is not there yet: nothing changes")
    fs.mkdirSync(path.dirname(real), { recursive: true })
    fs.writeFileSync(real, '#!/bin/sh\necho "echt [$1] [$2] $PYTHONIOENCODING"\n', { mode: 0o755 })
    const shell = { command: "python x.py", env: { EIGEN: "1" } }
    hook(shell)
    hook(shell) // twice: once in the PATH
    assert.deepEqual(shell.env, { EIGEN: "1", PATH: path.join(dir, "bin") + ":/usr/bin:/bin" })
    if (process.platform !== "win32") {
      for (const name of ["python", "python3"]) assert.equal(execFileSync("/bin/sh", ["-c", name + ' "a b" c'], { env: shell.env }).toString(), "echt [a b] [c] utf-8\n")
      assert.throws(() => execFileSync("/bin/sh", ["-c", "python -m pip install x"], { env: shell.env, stdio: "pipe" }), /shared by all chats/)
    }
    // Windows: the variable keeps the process's spelling, so there are never two
    fs.mkdirSync(path.join(dir, "venv", "Scripts"), { recursive: true })
    fs.writeFileSync(office.interpreter(dir, "win32"), "")
    const win = {}
    office.shellHook({ envDir: dir, platform: "win32", env: { Path: "C:\\Windows" } })(win)
    assert.deepEqual(win.env, { Path: path.join(dir, "bin") + ";C:\\Windows" })
    const files = office.starters("C:\\Users\\x\\AppData\\Roaming\\opencode\\python-env", "win32")
    assert.deepEqual(Object.keys(files).sort(), ["py", "python", "python.cmd", "python3", "python3.cmd"])
    assert.match(files.python, /exec ".*python-env\/venv\/Scripts\/python\.exe" "\$@"/)
    assert.ok(!files.python.includes("\r"))
    if (process.platform !== "win32") for (const text of [files.py, files.python]) execFileSync("/bin/sh", ["-n", "-c", text])
  } finally {
    fs.rmSync(dir, { recursive: true, force: true })
  }
})

test("/usr/bin/python3 in the model's command on a Mac becomes the shared python3 (mac-test, Beta 294)", () => {
  const envDir = temp(), run = (command, platform = "darwin", tool = "bash") => { const input = { tool, input: { command } }; office.plainPython(input, { platform, envDir }); return input.input.command }
  assert.equal(run("/usr/bin/python3 a.py"), "/usr/bin/python3 a.py", "no environment yet: as it is")
  fs.mkdirSync(path.join(envDir, "venv", "bin"), { recursive: true }); fs.writeFileSync(path.join(envDir, "venv", "bin", "python"), "")
  assert.equal(run("cd x && /usr/bin/python3 a.py; echo $(/usr/bin/python3 -V)"), "cd x && python3 a.py; echo $(python3 -V)")
  assert.equal(run("ls /usr/bin/python3.9 /x/usr/bin/python3"), "ls /usr/bin/python3.9 /x/usr/bin/python3")
  assert.equal(run("/usr/bin/python3 a.py", "win32"), "/usr/bin/python3 a.py")
  assert.equal(run("/usr/bin/python3 a.py", "darwin", "read"), "/usr/bin/python3 a.py")
})
