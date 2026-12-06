import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { chatNote, compareVersions, createChatPlumbing, findPython, installAssets, packageInstallConfigured, retireLocalCopy, runWiki, sessionResolver, splitCommand } from "../server.js"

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

test("the chat of a bash call reaches its shell as environment", async () => {
  let clock = 1000
  const plumbing = createChatPlumbing({
    resolve: async (id) => ({ session: id === "child" ? "root" : id, directory: "/proj/" + id }),
    chat: async () => null,
    now: () => clock,
  })
  await plumbing.toolBefore({ tool: "bash", sessionID: "a", input: { command: "python3 wiki.py search x" } })
  await plumbing.toolBefore({ tool: "bash", sessionID: "child", input: { command: "ls" } })
  await plumbing.toolBefore({ tool: "read", sessionID: "a", input: { filePath: "/x" } })
  const ls = { command: "ls", env: {} }
  plumbing.shellBefore(ls)
  assert.deepEqual(ls.env, { LLM_WIKI_SESSION: "root", LLM_WIKI_DIR: "/proj/child" })
  const search = { command: "python3 wiki.py search x", env: { PATH: "/bin" } }
  plumbing.shellBefore(search)
  assert.deepEqual(search.env, { PATH: "/bin", LLM_WIKI_SESSION: "a", LLM_WIKI_DIR: "/proj/a" })
  assert.equal(plumbing.pending.length, 0)
  // Only the exact command: a shell whose text another plugin changed, or one of another chat
  // started at the same moment, keeps its own environment (wiki.py then takes OPENCODE_SESSION_ID).
  await plumbing.toolBefore({ tool: "bash", sessionID: "b", input: { command: "echo [[PERSON_1]]" } })
  const changed = { command: "echo Anna", env: { OPENCODE_SESSION_ID: "b" } }
  plumbing.shellBefore(changed)
  assert.deepEqual(changed.env, { OPENCODE_SESSION_ID: "b" })
  const other = { command: "echo [[PERSON_1]] && ls", env: {} }
  plumbing.shellBefore(other)
  assert.deepEqual(other.env, {})
  await plumbing.toolBefore({ tool: "bash", sessionID: "c", input: { command: "echo 1" } })
  clock += 70000
  plumbing.shellBefore({ command: "echo 1", env: {} })
  assert.equal(plumbing.pending.length, 0)
})

test("a slow opencode or wiki.py never holds up a tool call or a model turn", async () => {
  const hang = new Promise(() => {})
  const resolve = sessionResolver({ session: { get: () => hang } }, { timeout: 30 })
  const started = Date.now()
  assert.deepEqual(await resolve("s"), { session: "s", directory: "" })
  assert.ok(Date.now() - started < 1000)
  let answer = null
  let calls = 0
  const plumbing = createChatPlumbing({
    resolve: async (id) => ({ session: id, directory: "/p" }),
    chat: () => (calls++, answer ? Promise.resolve(answer) : hang),
    wait: 30,
    ttl: 0,
  })
  assert.equal(await plumbing.note("s"), "")            // nothing known yet, the refresh hangs
  answer = { collections: [{ name: "akten", on: true, writable: true, reachable: true }] }
  const plumbing2 = createChatPlumbing({ resolve: async (id) => ({ session: id }), chat: async () => answer, wait: 30, ttl: 0 })
  assert.match(await plumbing2.note("s"), /akten \(writable\)/)
  let release
  const slow = createChatPlumbing({
    resolve: async (id) => ({ session: id }),
    chat: () => new Promise((done) => { release = () => done({ collections: [{ name: "neu", on: true, reachable: true }] }) }),
    wait: 30, ttl: 0,
  })
  assert.equal(await slow.note("t"), "")                  // too slow for this turn …
  release()
  await new Promise((done) => setTimeout(done, 5))
  assert.match(await slow.note("t"), /neu/)                // … its answer is there for the next one
  let second
  const stale = createChatPlumbing({
    resolve: async (id) => ({ session: id }),
    chat: () => (second ? hang : Promise.resolve({ collections: [{ name: "alt", on: true, reachable: true }] })),
    wait: 30, ttl: 0,
  })
  assert.match(await stale.note("u"), /alt/)
  second = true
  assert.match(await stale.note("u"), /alt/)               // refresh slow: the last note, at once
  assert.ok(calls >= 1)
})

test("the model hears the collections of its chat, briefly and cached", async () => {
  let calls = 0
  let clock = 0
  const plumbing = createChatPlumbing({
    resolve: async (id) => ({ session: id, directory: "/p" }),
    chat: async (place) => (calls++, { session: place.session, collections: [
      { name: "handbuch", on: true, writable: false, reachable: true },
      { name: "projekt", on: true, writable: true, reachable: true },
      { name: "archiv", on: false, writable: true, reachable: true }] }),
    now: () => clock,
  })
  const text = await plumbing.note("s")
  assert.match(text, /^Knowledge collections in this chat: handbuch, projekt \(writable\)\./)
  assert.doesNotMatch(text, /archiv/)
  assert.ok(text.length < 200)
  await plumbing.note("s")
  assert.equal(calls, 1)
  clock += 30000
  await plumbing.note("s")
  assert.equal(calls, 2)
  assert.equal(chatNote({ collections: [{ name: "x", on: false }] }), "")
  assert.equal(chatNote(null), "")
})

test("a subagent's session resolves to its chat and that chat's folder", async () => {
  const sessions = { child: { parentID: "root", location: { directory: "/sub" } }, root: { location: { directory: "/proj" } } }
  const resolve = sessionResolver({ session: { get: async ({ sessionID }) => sessions[sessionID] } })
  assert.deepEqual(await resolve("child"), { session: "root", directory: "/proj" })
  const broken = sessionResolver({ session: { get: async () => { throw new Error("gone") } } })
  assert.deepEqual(await broken("x"), { session: "x", directory: "" })
})

test("the plugin registers its hooks and survives an opencode without them", async () => {
  const hooks = {}
  const hook = (domain) => async (name, callback) => { hooks[domain + ":" + name] = callback }
  // A fresh install starts `wiki.py migrate`: it must only ever see this sandbox.
  const home = fs.realpathSync(temp())
  const keys = ["XDG_CONFIG_HOME", "HOME", "USERPROFILE", "LLM_WIKI_REGISTRY"]
  const saved = Object.fromEntries(keys.map((key) => [key, process.env[key]]))
  Object.assign(process.env, { XDG_CONFIG_HOME: path.join(home, ".config"), HOME: home, USERPROFILE: home,
    LLM_WIKI_REGISTRY: path.join(home, "reg.json") })
  try {
    await plugin.setup({ tool: { hook: hook("tool") }, shell: { hook: hook("shell") }, session: { hook: hook("session"), get: async () => ({}) } })
    assert.deepEqual(Object.keys(hooks).sort(), ["session:context", "shell:create.before", "tool:execute.before"])
    await plugin.setup({ tool: { hook: async () => { throw new Error("unknown hook") } }, shell: {}, session: {} })
    await plugin.setup(undefined)
  } finally {
    for (const key of keys) {
      if (saved[key] === undefined) delete process.env[key]
      else process.env[key] = saved[key]
    }
  }
})

test("wiki.py runs through the plugin and answers the chat", async () => {
  const home = fs.realpathSync(temp())
  const env = { ...process.env, HOME: home, USERPROFILE: home, LLM_WIKI_REGISTRY: path.join(home, "reg.json") }
  for (const key of ["LLM_WIKI", "LLM_WIKI_SESSION", "OPENCODE_SESSION_ID", "LLM_WIKI_DIR", "XDG_CONFIG_HOME"]) delete env[key]
  const script = path.join(root, "skills", "llm-wiki", "scripts", "wiki.py")
  assert.ok(await runWiki(["init", "--name", "notizen", "--json"], { python: "python3", script, env }))
  const report = await runWiki(["chat", "--session", "s1", "--dir", home, "--json"], { python: "python3", script, env })
  assert.equal(chatNote(report), "Knowledge collections in this chat: notizen (writable). `wiki.py search` covers exactly these; others only when the user asks (--with NAME).")
  assert.equal(await runWiki(["nichts"], { python: "python3", script, env }), null)
  assert.deepEqual(splitCommand('"C:\\Program Files\\py.exe" -3'), ["C:\\Program Files\\py.exe", "-3"])
  assert.deepEqual(splitCommand("py -3"), ["py", "-3"])
})
