import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import plugin, { chatNote, compareVersions, createChatPlumbing, findPython, installAssets, namedIn, offReason, offRoots, packageInstallConfigured, retireLocalCopy, runWiki, sessionResolver, shellCommand, shellPath, splitCommand } from "../server.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "opencode-wiki-"))
const version = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8")).version

test("versions compare numerically", () => {
  assert.equal(compareVersions("1.10.0", "1.9.9"), 1)
  assert.equal(compareVersions("1.1.0", "1.1.0"), 0)
  assert.equal(compareVersions("", "1.0.0"), -1)
})

test("python is chosen per platform and by what actually runs", () => {
  assert.equal(findPython("darwin", (command) => command === "python3", ""), "python3")
  assert.equal(findPython("darwin", (command) => command === "python", ""), "python")
  assert.equal(findPython("win32", (command) => command === "py", ""), "py -3")
  assert.equal(findPython("win32", () => false, ""), "python")
  assert.equal(findPython("linux", () => false, ""), "python3")
  // The shared Python of opencode4brain comes first: on a fresh Mac python3 is Apple's stub.
  assert.equal(findPython("darwin", () => true, "/Users/u/.config/opencode/python-env/venv/bin/python"), "/Users/u/.config/opencode/python-env/venv/bin/python")
})

test("a path in skill and command: `/` on Windows, double quotes unless it is plain", () => {
  assert.equal(shellPath("/a/wiki_cmd.py", "darwin"), "/a/wiki_cmd.py")
  assert.equal(shellPath("/a b/$x.py", "darwin"), '"/a b/\\$x.py"')
  assert.equal(shellPath("C:\\Temp\\wiki_cmd.py", "win32"), "C:/Temp/wiki_cmd.py")
  assert.equal(shellPath("\\\\server\\share\\A B\\x.py", "win32"), '"//server/share/A B/x.py"')
  assert.equal(shellCommand('"C:\\Users\\A B\\python.exe"', "win32"), '"C:/Users/A B/python.exe"')
  assert.equal(shellCommand("py -3", "win32"), "py -3")
  assert.equal(shellCommand("python3", "darwin"), "python3")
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
  assert.match(skill, /python3 \S*\/skills\/llm-wiki\/scripts\/wiki\.py/)
  assert.doesNotMatch(skill, /python3 scripts\//)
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

/** opencode's instruction entries of sessions, with a record of every write. */
function fakeEntries() {
  const store = new Map()
  const writes = []
  const of = (sessionID) => store.get(sessionID) || store.set(sessionID, new Map()).get(sessionID)
  return {
    writes,
    value: (sessionID) => of(sessionID).get("wissen"),
    list: async ({ sessionID }) => [...of(sessionID)].map(([key, value]) => ({ key, value })),
    put: async ({ sessionID, key, value }) => { writes.push(["put", sessionID, key, value]); of(sessionID).set(key, value) },
    remove: async ({ sessionID, key }) => { writes.push(["remove", sessionID, key]); of(sessionID).delete(key) },
  }
}
const report = (...names) => ({ collections: names.map((name) => ({ name, on: true, writable: name === "projekt", reachable: true })) })
const tick = (ms = 5) => new Promise((done) => setTimeout(done, ms))

test("a slow opencode or wiki.py never holds up a tool call or a message", async () => {
  const hang = new Promise(() => {})
  const resolve = sessionResolver({ session: { get: () => hang } }, { timeout: 30 })
  const started = Date.now()
  assert.deepEqual(await resolve("s"), { session: "s", directory: "" })
  assert.ok(Date.now() - started < 1000)
  const entries = fakeEntries()
  const stuck = createChatPlumbing({ resolve: async (id) => ({ session: id }), chat: () => hang, entries, wait: 30 })
  assert.equal(await stuck.sync("s"), false)             // the lookup hangs: the message goes on without it
  assert.deepEqual(entries.writes, [])
  let release
  const slow = createChatPlumbing({
    resolve: async (id) => ({ session: id }),
    chat: () => new Promise((done) => { release = () => done(report("neu")) }),
    entries, wait: 30,
  })
  assert.equal(await slow.sync("t"), false)              // too slow for this message …
  release()
  await tick()
  assert.match(entries.value("t"), /neu/)                // … but written once it is there
  // An older lookup that ends after a newer one does not bring the old choice back.
  const answers = []
  const race = createChatPlumbing({
    resolve: async (id) => ({ session: id }),
    chat: () => new Promise((done) => answers.push(done)),
    entries, wait: 30,
  })
  await race.sync("r")
  const second = race.sync("r")
  await tick()
  answers[1](report("neu"))
  assert.equal(await second, true)
  answers[0](report("alt"))
  await tick()
  assert.match(entries.value("r"), /neu/)
})

test("the line about the chat's collections is an entry of the session, written only when it changes", async () => {
  const entries = fakeEntries()
  let state = report("handbuch", "projekt")
  let calls = 0
  let clock = 0
  const plumbing = createChatPlumbing({
    resolve: async (id) => ({ session: id.startsWith("child") ? "root" : id, directory: "/p" }),
    chat: async (place) => (calls++, assert.equal(place.session, "root"), state),
    entries,
    now: () => clock,
  })
  assert.equal(await plumbing.sync("root"), true)
  assert.deepEqual(entries.writes, [["put", "root", "wissen",
    "Knowledge collections in this chat: handbuch, projekt (writable). Search them with `wiki.py search` in the shell (there is no tool named search; skill llm-wiki for more); it covers exactly these. \"Wissen\"/\"Wissenssammlung\" means these, not the chat's folder; asked what they hold: `wiki.py files` and an overview of the topics, no search for the words, no asking back. Answer questions about them from them, never from the web. Another collection only when the user names it in their own message (--with NAME --named)."]])
  assert.ok(entries.value("root").length < 560)  // since 2.0.13 with the overview hint (wissen-ueberblick)
  // The same choice again: asked (it may have been changed from outside), nothing written.
  assert.equal(await plumbing.sync("root"), false)
  assert.equal(calls, 2)
  assert.equal(entries.writes.length, 1)
  // A subagent gets the line of its chat in its own session, without a lookup of its own.
  assert.equal(await plumbing.sync("child1"), true)
  assert.equal(entries.value("child1"), entries.value("root"))
  assert.equal(calls, 2)
  clock += 30000
  await plumbing.sync("child2")
  assert.equal(calls, 3)
  // Changed from outside (the app, `wiki.py chat --set`): the next message of the chat carries it.
  state = report("handbuch")
  assert.equal(await plumbing.sync("root"), true)
  assert.deepEqual(entries.writes.at(-1), ["put", "root", "wissen",
    "Knowledge collections in this chat: handbuch. Search them with `wiki.py search` in the shell (there is no tool named search; skill llm-wiki for more); it covers exactly these. \"Wissen\"/\"Wissenssammlung\" means these, not the chat's folder; asked what they hold: `wiki.py files` and an overview of the topics, no search for the words, no asking back. Answer questions about them from them, never from the web. Another collection only when the user names it in their own message (--with NAME --named)."])
  // Nothing chosen any more: the entry goes; no answer from wiki.py: it stays as it is.
  state = report()
  assert.equal(await plumbing.sync("root"), true)
  assert.deepEqual(entries.writes.at(-1), ["remove", "root", "wissen"])
  assert.equal(await plumbing.sync("root"), false)
  state = report("handbuch")
  await plumbing.sync("root")
  state = null
  assert.equal(await plumbing.sync("root"), false)
  assert.match(entries.value("root"), /handbuch/)
  // After a restart of opencode the plugin knows nothing, the session still has its entry.
  state = report("handbuch")
  const restarted = createChatPlumbing({ resolve: async (id) => ({ session: id }), chat: async () => state, entries })
  assert.equal(await restarted.sync("root"), false)
  // An opencode without instruction entries: no line, no error.
  const without = createChatPlumbing({ resolve: async (id) => ({ session: id }), chat: async () => state })
  assert.equal(await without.sync("root"), false)
  // None on, some off (wiki 2.0.12): the model is told that knowledge is off and that it must not
  // go looking for it – without the line Rhapsody 4.1 grepped the collections' folders (beta 112).
  const none = chatNote({ collections: [{ name: "x", on: false, root: "/w/x" }] }, "py wiki.py")
  assert.match(none, /^No knowledge collection is on in this chat; the user switches collections on and off in the bar above the chat \(Wissen\)\. What is off stays off: look for answers only in the chat and the files of its folder – not in folders above it, elsewhere on the disk or on the web – unless the user names a place\. If the answer may lie in a collection, tell the user to switch it on\./)
  assert.match(none, /`py wiki\.py search "<words>" --with NAME --named`/)
  assert.ok(!none.includes("/w/x") && !none.includes("x,"), "neither the place nor the name of an off collection")
  assert.ok(none.length < 480)
  const some = chatNote({ collections: [{ name: "a", on: true }, { name: "x", on: false }] })
  assert.match(some, /^Knowledge collections in this chat: a\. .*\(--with NAME --named\); the user switches collections on and off .*What is off stays off: look for answers only in these collections, the chat and the files of its folder – not in folders above it/)
  assert.equal(chatNote({ collections: [] }), "")
  assert.equal(chatNote({ collections: [{ name: "x", on: true, reachable: false }] }), "")
  assert.equal(chatNote(null), undefined)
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
    const entry = { list: async () => [], put: async () => {}, remove: async () => {} }
    await plugin.setup({ tool: { hook: hook("tool") }, shell: { hook: hook("shell") }, session: { hook: hook("session"), get: async () => ({}), instructions: { entry } } })
    // No `context` hook: nothing of this plugin may sit in the system prompt and change there.
    assert.deepEqual(Object.keys(hooks).sort(), ["session:prompt", "shell:create.before", "tool:execute.before"])
    for (const name of Object.keys(hooks)) delete hooks[name]
    await plugin.setup({ tool: { hook: hook("tool") }, shell: { hook: hook("shell") }, session: { hook: hook("session"), get: async () => ({}) } })
    // without instruction entries the prompt hook still hears what the user names (--named)
    assert.deepEqual(Object.keys(hooks).sort(), ["session:prompt", "shell:create.before", "tool:execute.before"])
    await plugin.setup({ tool: { hook: async () => { throw new Error("unknown hook") } }, shell: {}, session: {} })
    await plugin.setup(undefined)
  } finally {
    for (const key of keys) {
      if (saved[key] === undefined) delete process.env[key]
      else process.env[key] = saved[key]
    }
  }
})

const PY = process.platform === "win32" ? "python" : "python3"

test("wiki.py runs through the plugin and answers the chat", async () => {
  const home = fs.realpathSync(temp())
  const env = { ...process.env, HOME: home, USERPROFILE: home, LLM_WIKI_REGISTRY: path.join(home, "reg.json") }
  for (const key of ["LLM_WIKI", "LLM_WIKI_SESSION", "OPENCODE_SESSION_ID", "LLM_WIKI_DIR", "XDG_CONFIG_HOME"]) delete env[key]
  const script = path.join(root, "skills", "llm-wiki", "scripts", "wiki.py")
  assert.ok(await runWiki(["init", "--name", "notizen", "--json"], { python: PY, script, env }))
  const report = await runWiki(["chat", "--session", "s1", "--dir", home, "--json"], { python: PY, script, env })
  assert.equal(chatNote(report), "Knowledge collections in this chat: notizen (writable). Search them with `wiki.py search` in the shell (there is no tool named search; skill llm-wiki for more); it covers exactly these. \"Wissen\"/\"Wissenssammlung\" means these, not the chat's folder; asked what they hold: `wiki.py files` and an overview of the topics, no search for the words, no asking back. Answer questions about them from them, never from the web. Another collection only when the user names it in their own message (--with NAME --named).")
  assert.equal(await runWiki(["nichts"], { python: PY, script, env }), null)
  assert.deepEqual(splitCommand('"C:\\Program Files\\py.exe" -3'), ["C:\\Program Files\\py.exe", "-3"])
  assert.deepEqual(splitCommand("py -3"), ["py", "-3"])
})

test("the line names the full command, and reads in a collection that is off are refused", () => {
  const rows = { collections: [
    { name: "handbuch", on: true, reachable: true, root: "/w/handbuch" },
    { name: "Produkte", on: false, reachable: true, root: "C:\\abn\\speicher\\produkte" },
    { name: "hier", on: false, reachable: true, root: "/p" },
  ] }
  assert.match(chatNote(rows, '/py/python3 "/c/skills/llm-wiki/scripts/wiki.py"'),
    /Search them with `\/py\/python3 "\/c\/skills\/llm-wiki\/scripts\/wiki\.py" search "<words>"`/)
  // the chat's own folder is never closed, even when its collection is off
  const roots = offRoots(rows, "/p/arbeit")
  assert.deepEqual([...new Set(roots.map((row) => row.name))], ["Produkte"])
  assert.match(offReason("read", { filePath: "C:/abn/speicher/produkte/.wiki-cache/parsed/x.md" }, roots), /"Produkte", which is not on/)
  assert.match(offReason("bash", { command: "cat 'C:\\abn\\speicher\\produkte\\index.md'" }, roots), /not on/)
  assert.match(offReason("glob", { path: "c:/abn/speicher/produkte", pattern: "**/*.md" }, roots), /not on/)
  assert.equal(offReason("bash", { command: 'py -3 C:/c/wiki.py search x --wiki "C:/abn/speicher/produkte"' }, roots), null)
  assert.equal(offReason("read", { filePath: "C:/abn/speicher/produkte-alt/x.md" }, roots), null)
  assert.equal(offReason("write", { filePath: "C:/abn/speicher/produkte/x.md" }, roots), null)
  assert.equal(offReason("read", { filePath: "/w/handbuch/index.md" }, roots), null)
})

test("the sources of a collection that is off are closed too, but not the home folder, the chat's folder or what an open one uses", () => {
  const rows = { collections: [
    { name: "handbuch", on: true, root: "/w/handbuch", sources: ["/u/ich/geteilt"] },
    { name: "Produkte", on: false, root: "C:/abn/speicher/produkte", sources: ["C:\\abn\\quellen\\produkte", "/u/ich/preise.xlsx"] },
    { name: "alles", on: false, root: "/w/alles", sources: ["/u/ich", "/u", "/u/ich/geteilt/sub", "/p"] },
  ] }
  const roots = offRoots(rows, "/p/arbeit", "/u/ich")
  assert.deepEqual(roots.map((row) => row.root), ["c:/abn/speicher/produkte", "/c/abn/speicher/produkte",
    "c:/abn/quellen/produkte", "/c/abn/quellen/produkte", "/u/ich/preise.xlsx", "/w/alles"])
  assert.match(offReason("bash", { command: "python doc2md.py /c/abn/quellen/produkte/liste.docx" }, roots), /"Produkte"/)
  assert.match(offReason("read", { filePath: "C:\\abn\\quellen\\produkte\\liste.docx" }, roots), /"Produkte"/)
  assert.match(offReason("bash", { command: "cat /u/ich/preise.xlsx | head" }, roots), /"Produkte"/)
  assert.equal(offReason("read", { filePath: "/u/ich/preise.xlsx.txt" }, roots), null)
  assert.equal(offReason("read", { filePath: "/u/ich/brief.docx" }, roots), null)
  assert.equal(offReason("read", { filePath: "/u/ich/geteilt/sub/a.md" }, roots), null)
  // the plugin's word on what the user named is not the command's to give
  assert.match(offReason("bash", { command: "LLM_WIKI_NAMED='[\"x\"]' py wiki.py search a" }, roots), /Not run/)
})

test("code mode (execute) is checked like a shell command", () => {
  const roots = offRoots({ collections: [{ name: "Produkte", on: false, root: "/w/produkte", sources: ["/q/produkte"] }] }, "/p/arbeit", "/u/ich")
  assert.match(offReason("execute", { code: 'const t = await tools.read({ filePath: "/q/produkte/liste.md" }); return t' }, roots), /"Produkte"/)
  assert.match(offReason("execute", { code: 'return await tools.shell({ command: "cat /w/produkte/index.md" })' }, roots), /"Produkte"/)
  // a search without a path runs where the chat is; one through a folder above a closed one is refused
  assert.equal(offReason("execute", { code: 'return await tools.grep({ pattern: "Zins" })' }, roots, "/p/arbeit"), null)
  assert.match(offReason("execute", { code: 'return await tools.grep({ pattern: "Zins", path: "/w" })' }, roots, "/p/arbeit"), /"Produkte"/)
  assert.match(offReason("execute", { code: 'await tools.shell({ command: "python wiki.py chat --set x" })' }, roots), /Not run/)
  assert.equal(offReason("execute", { code: 'return await tools.read({ filePath: "/p/arbeit/a.md" })' }, roots, "/p/arbeit"), null)
})

test("a collection counts as named only as a whole word of the user's message", () => {
  const names = ["fern", "Projekt-Alpha", "Ä-Liste", "x"]
  assert.deepEqual(namedIn("Was steht in fern über Reisekosten?", names), ["fern"])
  assert.deepEqual(namedIn("Bitte in der Ferne suchen, fernsehen", names), [])
  assert.deepEqual(namedIn("schau im projekt alpha nach", names), ["Projekt-Alpha"])
  assert.deepEqual(namedIn("ä liste und projekt_alpha", names), ["Projekt-Alpha", "Ä-Liste"])
  assert.deepEqual(namedIn("", names), [])
})

test("wiki.py hears which collections the user named in the chat's last message", async () => {
  const report = { collections: [{ name: "fern", on: false, root: "/w/fern" }, { name: "immer", on: true, root: "/w/immer" }] }
  const plumbing = createChatPlumbing({ resolve: async (id) => ({ session: id === "sub" ? "s1" : id, directory: "/p" }), chat: async () => report, home: "/u" })
  const run = async (sessionID, command) => {
    await plumbing.toolBefore({ sessionID, input: { command } })
    const shell = { command, env: {} }
    plumbing.shellBefore(shell)
    return shell.env
  }
  // nothing heard yet (opencode just started): wiki.py keeps the model's --named
  assert.equal((await run("s1", "py wiki.py search a --with fern --named")).LLM_WIKI_NAMED, undefined)
  plumbing.heard({ sessionID: "s1", prompt: { text: "Was sagt fern dazu?" } })
  assert.equal((await run("s1", "py wiki.py search b")).LLM_WIKI_NAMED, '["fern"]')
  // a subagent of the chat: the chat's message counts, not the task the model gave it
  plumbing.heard({ sessionID: "sub", prompt: { text: "Nimm immer" } })
  assert.equal((await run("sub", "py wiki.py search c")).LLM_WIKI_NAMED, '["fern"]')
  plumbing.heard({ sessionID: "s1", prompt: { text: "Und sonst?" } })
  assert.equal((await run("s1", "py wiki.py search d")).LLM_WIKI_NAMED, "[]")
  // other commands get nothing
  assert.equal((await run("s1", "ls")).LLM_WIKI_NAMED, undefined)
})

test("a read is judged by what the chat was told last, also when asking anew is slow (beta 103)", async () => {
  let clock = 0
  let slow = false
  const report = { collections: [{ name: "Produkte", on: false, root: "/w/produkte", sources: ["/q/produkte"] }] }
  const plumbing = createChatPlumbing({
    resolve: async (id) => ({ session: id, directory: "/p" }), home: "/u", now: () => clock, ttl: 1000, wait: 50, guardWait: 50,
    chat: () => (slow ? new Promise((resolve) => setTimeout(() => resolve(report), 500)) : Promise.resolve(report)),
  })
  const read = { tool: "bash", sessionID: "s1", input: { command: "cat /q/produkte/Moewe-Plus.md" } }
  assert.match(await plumbing.guard(read), /"Produkte"/)
  clock = 60000
  slow = true
  assert.match(await plumbing.guard(read), /"Produkte"/)   // stale, the new lookup slow: still refused
  // a new chat whose lookup is too slow: held against every collection known from another chat
  // (beta 262, win-test: reads in a switched-off collection went through at a chat's start)
  assert.match(await plumbing.guard({ ...read, sessionID: "s2" }), /"Produkte"/)
  assert.equal(await plumbing.guard({ ...read, sessionID: "s2", input: { command: "cat /p/notiz.md" } }), null)
  // nothing known at all and the lookup too slow: the call goes through (opencode must not hang)
  const fresh = createChatPlumbing({
    resolve: async (id) => ({ session: id, directory: "/p" }), home: "/u", now: () => clock, ttl: 1000, wait: 50, guardWait: 50,
    chat: () => new Promise((resolve) => setTimeout(() => resolve(report), 500)),
  })
  assert.equal(await fresh.guard(read), null)
})

test("wiki 2.0.10: relative paths, searches above a closed place, scripts with its path and switching are refused (beta 105, win-test)", () => {
  const rows = { collections: [
    { name: "Filialen", on: true, root: "C:/u/abn/speicher/filialen", sources: ["C:/u/abn/skills-wissen/quellen/filialen"] },
    { name: "Produkte", on: false, root: "C:/u/abn/speicher/produkte", sources: ["C:\\u\\abn\\skills-wissen\\quellen\\produkte"] },
  ] }
  const dir = "C:\\u\\abn\\skills-wissen\\arbeit"
  const roots = offRoots(rows, dir, "C:/u/abn")
  // relative to the chat's folder, or to the shell's workdir
  assert.match(offReason("read", { filePath: "..\\quellen\\produkte\\Moewe-Plus.md" }, roots, dir), /"Produkte"/)
  assert.match(offReason("bash", { command: "cat ../quellen/produkte/Moewe-Plus.md" }, roots, dir), /"Produkte"/)
  assert.match(offReason("bash", { command: "cat produkte/Moewe-Plus.md", workdir: "C:/u/abn/skills-wissen/quellen" }, roots, dir), /"Produkte"/)
  // a search through the folder above
  assert.match(offReason("bash", { command: 'grep -rn "Notfallkennziffer" "C:\\u\\abn\\skills-wissen"' }, roots, dir), /"Produkte"/)
  assert.match(offReason("bash", { command: "grep -ri moewe .." }, roots, dir), /"Produkte"/)
  assert.match(offReason("bash", { command: 'rg "Möwe" C:/u/abn' }, roots, dir), /"Produkte"/)
  assert.match(offReason("grep", { pattern: "Möwe", path: "C:/u/abn/skills-wissen" }, roots, dir), /"Produkte"/)
  assert.match(offReason("bash", { command: "Get-ChildItem -Recurse C:\\u\\abn\\skills-wissen | Select-String Möwe" }, roots, dir), /"Produkte"/)
  // the chat's own folder, a plain listing and the open collection stay open
  assert.equal(offReason("grep", { pattern: "Möwe" }, roots, dir), null)
  assert.equal(offReason("bash", { command: "grep -rn Möwe ." }, roots, dir), null)
  assert.equal(offReason("bash", { command: "ls .." }, roots, dir), null)
  assert.equal(offReason("bash", { command: "grep Möwe ../notiz.txt" }, roots, dir), null)
  assert.equal(offReason("read", { filePath: "../quellen/filialen/a.md" }, roots, dir), null)
  assert.equal(offReason("grep", { pattern: "x", path: "C:/u/abn/skills-wissen/quellen/filialen" }, roots, dir), null)
  // a script the model writes with the closed path in it; writing a file there is no read
  assert.match(offReason("write", { filePath: "C:/u/abn/skills-wissen/arbeit/read_docx.py",
    content: 'from docx import Document\nd = Document(r"C:\\u\\abn\\skills-wissen\\quellen\\produkte\\Sparplan.docx")' }, roots, dir), /"Produkte"/)
  assert.match(offReason("write", { filePath: "x.py", content: "open('../quellen/produkte/a.md')" }, roots, dir), /"Produkte"/)
  assert.equal(offReason("write", { filePath: "x.py", content: "print('hallo')" }, roots, dir), null)
  // switching collections is the user's, in the bar – even with nothing closed
  assert.match(offReason("bash", { command: 'py C:/c/wiki.py chat --set "Abnahme Produkte" --on' }, [], dir), /user's choice/)
  assert.match(offReason("bash", { command: "python3 wiki.py chat --reset" }, roots, dir), /user's choice/)
  assert.equal(offReason("bash", { command: "python3 wiki.py chat --json" }, roots, dir), null)
})
