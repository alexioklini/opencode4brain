// The halves as opencode loads them (tui.js, gui-experimental.cjs, server.js) against stand-ins
// for the terminal, the desktop app and opencode's client.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import vm from "node:vm"
import { fakeClient, SKILLS, SERVERS, LEVELS } from "./helpers.mjs"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const settle = () => new Promise((resolve) => setTimeout(resolve, 5))

// The device for both halves: a configuration folder with the levels file and two marked skills.
function configFolder() {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode-konnektoren-"))
  const config = path.join(base, "opencode")
  const skills = SKILLS.map((skill) => ({ ...skill, path: path.join(config, "skills", skill.id, "SKILL.md") }))
  for (const skill of skills) fs.mkdirSync(path.dirname(skill.path), { recursive: true })
  fs.writeFileSync(path.join(config, "skills", "office-files", ".opencode4brain-version"), "0.19.1\n")
  fs.writeFileSync(path.join(config, "skills", "llm-wiki", ".opencode-wiki-version"), "2.0.0\n")
  fs.writeFileSync(path.join(config, "brain-faehigkeiten.json"), LEVELS)
  return { base, skills }
}

test("the built files are what src/ gives", () => {
  execFileSync("node", ["build.mjs", "--check"], { cwd: root, stdio: "pipe" })
})

test("nothing in the plugin changes the start of what the model is sent: no tool, no system text", () => {
  const code = (file) => fs.readFileSync(path.join(root, file), "utf8").split("\n").filter((line) => !/^\s*(\/\/|\*|\/\*)/.test(line)).join("\n")
  for (const file of ["tui.js", "gui-experimental.cjs"]) {
    assert.doesNotMatch(code(file), /\.hook\(|ctx\.tool\b|input\.system|instructions/, file)
  }
  // The server half: only the session's entry about connectors that do not work, before a message.
  const server = code("server.js")
  assert.doesNotMatch(server, /ctx\.tool\b|input\.system|"context"|"system"/)
  assert.deepEqual([...server.matchAll(/\.hook\("([^"]+)"/g)].map((match) => match[1]), ["prompt"])
})

test("no word of the inside in what people read", () => {
  for (const file of ["src/core.js", "src/tui.js", "src/gui.js"]) {
    const strings = [...fs.readFileSync(path.join(root, file), "utf8").split("\n").filter((line) => !/^\s*(\/\/|\*|\/\*)/.test(line)).join("\n")
      .matchAll(/"((?:\\.|[^"\\])*)"/g)].map((match) => match[1]).filter((text) => /[A-ZÄÖÜ][a-zäöüß]+/.test(text))
    for (const text of strings) assert.doesNotMatch(text, /\bMCP\b|permission|Sitzung|Regel|Plugin/i, `${file}: ${text}`)
  }
})

// ---- terminal ----------------------------------------------------------------------------

async function terminal({ sessions, servers = SERVERS, route = { type: "session", sessionID: "root" }, failUpdate } = {}) {
  const { base, skills } = configFolder()
  process.env.XDG_CONFIG_HOME = base
  const { default: plugin } = await import(path.join(root, "tui.js") + "?" + Date.now() + Math.random())
  const client = fakeClient({ sessions: sessions || { root: { permissions: [] } }, skills, servers, failUpdate })
  const toasts = []
  const dialogs = []
  const script = []
  let commands = []
  const ctx = {
    client,
    data: { session: { family: () => [] } },
    keymap: { layer: (make) => { commands = make().commands } },
    ui: {
      router: { current: () => route },
      toast: { show: (toast) => toasts.push(toast) },
      dialog: {
        clear: () => {},
        select: async (options) => {
          dialogs.push(options)
          const step = script.shift()
          return step ? step(options) : undefined
        },
      },
    },
  }
  assert.equal(plugin.id, "opencode-konnektoren")
  plugin.setup(ctx)
  const run = async (name, ...steps) => {
    script.push(...steps)
    commands.find((command) => command.slash.name === name).run()
    for (let i = 0; i < 40 && (script.length || dialogs.length <= steps.length - 1); i++) await settle()
    await settle()
  }
  return { client, toasts, dialogs, commands, run }
}

const rows = (dialog) => dialog.options.map((option) => `${option.category}: ${option.title} [${option.footer}]${option.description ? " " + option.description : ""}`)

test("terminal: /skills and /konnektoren are slash commands with plain titles", async () => {
  const app = await terminal()
  assert.deepEqual(app.commands.map((command) => [command.slash.name, command.title, command.palette]), [
    ["skills-chat", "Skills in diesem Chat", true], ["konnektoren", "Konnektoren in diesem Chat", true]])
})

test("terminal /skills: groups, Enter switches and writes the session's rule, ctrl+r resets", async () => {
  const app = await terminal()
  await app.run("skills-chat",
    () => "office-files",
    () => "eigener",
    (dialog) => { dialog.actions.find((action) => action.title === "Zurücksetzen").onTrigger() },
    () => undefined)
  assert.equal(app.dialogs[0].title, "Skills in diesem Chat")
  assert.equal(app.dialogs[0].placeholder, "Suchen")
  assert.deepEqual(rows(app.dialogs[0]), ["Dabei: Agenten [an] Agenten anlegen und ändern", "Dabei: Office-Dateien [an] Word, Excel, PowerPoint, PDF bearbeiten", "Dabei: Wissen [an] Sammlungen durchsuchen und ergänzen", "Nicht dabei: Mein Skill [aus] Prüft Kreditanträge auf Vollständigkeit"])
  assert.deepEqual(app.dialogs[0].actions, [], "nothing to reset yet")
  assert.deepEqual(rows(app.dialogs[1]), ["Dabei: Agenten [an] Agenten anlegen und ändern", "Dabei: Wissen [an] Sammlungen durchsuchen und ergänzen", "Nicht dabei: Mein Skill [aus] Prüft Kreditanträge auf Vollständigkeit", "Nicht dabei: Office-Dateien [aus] Word, Excel, PowerPoint, PDF bearbeiten"])
  assert.equal(app.dialogs[1].current, "office-files", "the cursor stays on what was switched")
  assert.equal(app.dialogs[1].actions[0].bind, "ctrl+r")
  assert.deepEqual(rows(app.dialogs[2]).filter((row) => row.startsWith("Dabei")), ["Dabei: Agenten [an] Agenten anlegen und ändern", "Dabei: Mein Skill [an] Prüft Kreditanträge auf Vollständigkeit", "Dabei: Wissen [an] Sammlungen durchsuchen und ergänzen"])
  assert.deepEqual(app.client.calls.filter((call) => call[0] === "update").map((call) => call[2]), [
    [{ action: "skill", resource: "office-files", effect: "deny" }],
    [{ action: "skill", resource: "office-files", effect: "deny" }, { action: "skill", resource: "eigener", effect: "allow" }],
    [],
  ])
  assert.deepEqual(rows(app.dialogs[3]), rows(app.dialogs[0]), "after the reset: as at the start")
  assert.deepEqual(app.toasts, [])
})

test("terminal /konnektoren: names from the file, the state in words, a subagent's chat is its parent's", async () => {
  const app = await terminal({ sessions: { root: { permissions: [] }, kid: { parentID: "root" } }, route: { type: "session", sessionID: "kid" } })
  await app.run("konnektoren", () => "mail", () => "crm", () => undefined)
  assert.equal(app.dialogs[0].title, "Konnektoren in diesem Chat")
  assert.deepEqual(rows(app.dialogs[0]), ["Dabei: Kundendaten [an]", "Nicht dabei: archiv [aus] Nicht erreichbar", "Nicht dabei: mail [aus] Anmeldung nötig", "Nicht dabei: neu [aus] wird verbunden"])
  const wanted = [{ action: "mail_*", resource: "*", effect: "allow" }, { action: "crm_*", resource: "*", effect: "deny" }]
  assert.deepEqual(app.client.rules("root"), wanted)
  assert.deepEqual(app.client.rules("kid"), wanted)
})

test("terminal: no chat, nothing there, and an error show a short message only", async () => {
  const home = await terminal({ route: { type: "home" } })
  await home.run("skills-chat")
  assert.deepEqual(home.toasts, [{ variant: "info", title: "Skills", message: "Kein Chat geöffnet." }])
  assert.equal(home.dialogs.length, 0)

  const empty = await terminal({ servers: [] })
  await empty.run("konnektoren", () => undefined)
  assert.deepEqual(empty.dialogs[0].options, [{ title: "Keine Konnektoren.", value: null, disabled: true }])

  const broken = await terminal({ failUpdate: ["root"] })
  await broken.run("konnektoren", () => "crm", () => undefined)
  assert.deepEqual(broken.toasts, [{ variant: "error", title: "Konnektoren", message: "Das hat nicht geklappt." }])
  assert.equal(broken.dialogs.length, 2, "the list stays open")
})

test("terminal: a suggested „always“ is switched off like any other (an old fixed part counts for nothing), „Aus“ is not listed", async () => {
  const { base } = configFolder()
  const app = await terminal()
  fs.writeFileSync(path.join(process.env.XDG_CONFIG_HOME, "opencode", "brain-faehigkeiten.json"),
    JSON.stringify({ skills: { eigener: "off", abgeschaltet: "off" }, defaults: { skills: { "office-files": "always" } }, fixed: { skills: { "office-files": "always" } } }))
  await app.run("skills-chat", () => "office-files", () => undefined)
  assert.deepEqual(rows(app.dialogs[0]), ["Dabei: Agenten [an] Agenten anlegen und ändern", "Dabei: Office-Dateien [an] Word, Excel, PowerPoint, PDF bearbeiten", "Dabei: Wissen [an] Sammlungen durchsuchen und ergänzen"])
  assert.deepEqual(rows(app.dialogs[1]), ["Dabei: Agenten [an] Agenten anlegen und ändern", "Dabei: Wissen [an] Sammlungen durchsuchen und ergänzen", "Nicht dabei: Office-Dateien [aus] Word, Excel, PowerPoint, PDF bearbeiten"])
  assert.deepEqual(app.client.calls.filter((call) => call[0] === "update").map((call) => call[2]), [[{ action: "skill", resource: "office-files", effect: "deny" }]])
  assert.deepEqual(app.toasts, [])
  fs.rmSync(base, { recursive: true, force: true })
})

// ---- desktop -----------------------------------------------------------------------------

class Node {
  constructor(tag) {
    this.tag = tag
    this.children = []
    this.style = { cssText: "" }
    this.attributes = {}
    this.listeners = {}
    this.textContent = ""
  }
  append(...nodes) { this.children.push(...nodes.flat()) }
  replaceChildren(...nodes) { this.children = nodes.flat() }
  setAttribute(name, value) { this.attributes[name] = value }
  addEventListener(name, listener) { this.listeners[name] = listener }
  click() { return (this.onclick || this.listeners.click)({ target: this }) }
  get text() { return [this.textContent, ...this.children.map((child) => child.text)].join(" ").replace(/\s+/g, " ").trim() }
  find(predicate, out = []) {
    for (const child of this.children) {
      if (predicate(child)) out.push(child)
      child.find(predicate, out)
    }
    return out
  }
}

function desktop({ sessions, servers = SERVERS, current = "root", levels } = {}) {
  const { base, skills } = configFolder()
  if (levels !== undefined) fs.writeFileSync(path.join(base, "opencode", "brain-faehigkeiten.json"), levels)
  const client = fakeClient({ sessions: sessions || { root: { permissions: [] } }, skills, servers })
  const host = new Node("host")
  const toasts = []
  const commands = []
  const modules = {
    "@opencode/plugin/gui": { Plugin: { define: (definition) => definition }, Command: "Command", Ipc: { define: (spec) => spec } },
    effect: { Schema: new Proxy({}, { get: () => (value) => value }) },
    "solid-js": { createRoot: (fn) => fn(() => {}), createComponent: (Component, props) => Component(props), getOwner: () => ({}), onCleanup: (fn) => { host.cleanup = fn } },
    "solid-js/web": { insert: (parent, value) => parent.append(value) },
    "node:fs": fs, "node:os": os, "node:path": path,
  }
  const exports = {}
  vm.runInNewContext(fs.readFileSync(path.join(root, "gui-experimental.cjs"), "utf8"), {
    require: (name) => modules[name], exports, module: { exports }, process: { env: { XDG_CONFIG_HOME: base } },
    JSON, Object, Array, String, Boolean, Error, Promise, Set, RegExp,
    document: { createElement: (tag) => new Node(tag) }, queueMicrotask: (fn) => fn(),
    setInterval: () => { throw new Error("the desktop half must not poll") },
  })
  // The main process answers what the window asks, as the app's IPC does.
  let provided = null
  exports.default.main({ provide: (_ipc, methods) => { provided = methods } })
  exports.default.setup({
    main: () => provided,
    toast: { show: (toast) => toasts.push(JSON.parse(JSON.stringify(toast))) },
    dialogs: { open: (render) => {
      const handle = { close: () => { host.replaceChildren(); if (host.cleanup) host.cleanup() } }
      host.replaceChildren(render(handle))
      return handle
    } },
    ui: {
      Button: (props) => { const node = new Node("button"); node.textContent = [].concat(props.children).join(""); node.onclick = props.onClick; return node },
      Dialog: (props) => { const node = new Node("section"); node.title = props.title; node.append(props.children, props.footer); return node },
    },
    sessions: { current: () => (current ? { id: current, server: { client } } : undefined) },
    add: (_registry, make) => commands.push(make()),
  })
  const switches = () => host.find((node) => node.attributes.role === "switch")
  const flip = async (label) => { await switches().find((node) => node.attributes["aria-label"] === label).click(); await settle() }
  const button = (label) => host.find((node) => node.tag === "button" && node.textContent === label)[0]
  const open = async (id) => { commands.find((command) => command.id === id).run(); await settle() }
  return { client, host, toasts, commands, switches, flip, button, open, provided }
}

test("desktop: the two commands, and the window with search, groups, switches and Zurücksetzen", async () => {
  const app = desktop()
  assert.deepEqual(app.commands.map((command) => [command.id, command.slash.name, command.title, command.section]), [
    ["skills-chat", "skills-chat", "Skills in diesem Chat", "session"], ["konnektoren", "konnektoren", "Konnektoren in diesem Chat", "session"]])
  await app.open("skills-chat")
  assert.equal(app.host.children[0].title, "Skills in diesem Chat")
  assert.equal(app.host.text, "Dabei Agenten Agenten anlegen und ändern Office-Dateien Word, Excel, PowerPoint, PDF bearbeiten Wissen Sammlungen durchsuchen und ergänzen Nicht dabei Mein Skill Prüft Kreditanträge auf Vollständigkeit Schließen")
  assert.deepEqual(app.switches().map((node) => [node.attributes["aria-label"], node.attributes["aria-checked"]]),
    [["Agenten", "true"], ["Office-Dateien", "true"], ["Wissen", "true"], ["Mein Skill", "false"]])
  assert.equal(app.button("Zurücksetzen"), undefined)

  await app.flip("Wissen")
  assert.deepEqual(app.client.rules("root"), [{ action: "skill", resource: "llm-wiki", effect: "deny" }])
  assert.equal(app.host.text, "Dabei Agenten Agenten anlegen und ändern Office-Dateien Word, Excel, PowerPoint, PDF bearbeiten Nicht dabei Mein Skill Prüft Kreditanträge auf Vollständigkeit Wissen Sammlungen durchsuchen und ergänzen Zurücksetzen Schließen")

  const search = app.host.find((node) => node.tag === "input")[0]
  search.value = "office"
  search.listeners.input()
  assert.deepEqual(app.switches().map((node) => node.attributes["aria-label"]), ["Office-Dateien"])
  search.value = "zzz"
  search.listeners.input()
  assert.match(app.host.text, /Keine Treffer\./)
  search.value = ""
  search.listeners.input()

  await app.button("Zurücksetzen").click()
  await settle()
  assert.deepEqual(app.client.rules("root"), [])
  assert.equal(app.button("Zurücksetzen"), undefined)
  app.button("Schließen").click()
  assert.equal(app.host.children.length, 0)
  assert.deepEqual(app.toasts, [])
})

test("desktop /konnektoren: the state in words, a suggested „always“ and „ask“ both have a switch, subagents follow", async () => {
  const app = desktop({ sessions: { root: { permissions: [{ action: "question", resource: "*", effect: "deny" }] }, kid: { parentID: "root" } },
    levels: JSON.stringify({ connector_info: { crm: { title: "Kundendaten" } }, defaults: { connectors: { crm: "always", mail: "ask" } }, fixed: { connectors: { crm: "always" } } }) })
  await app.open("konnektoren")
  assert.equal(app.host.text, "Dabei Kundendaten Nicht dabei archiv Nicht erreichbar mail Anmeldung nötig neu wird verbunden Schließen")
  assert.deepEqual(app.switches().map((node) => node.attributes["aria-label"]), ["Kundendaten", "archiv", "mail", "neu"])
  await app.flip("mail")
  const allow = { action: "mail_*", resource: "*", effect: "allow" }
  assert.deepEqual(app.client.rules("root"), [{ action: "question", resource: "*", effect: "deny" }, allow])
  assert.deepEqual(app.client.rules("kid"), [allow])
  assert.deepEqual(app.switches().find((node) => node.attributes["aria-label"] === "mail").attributes["aria-checked"], "true")
  await app.flip("Kundendaten")
  const deny = { action: "crm_*", resource: "*", effect: "deny" }
  assert.deepEqual(app.client.rules("kid"), [allow, deny])
  assert.deepEqual(app.switches().find((node) => node.attributes["aria-label"] === "Kundendaten").attributes["aria-checked"], "false")
})

test("desktop: no chat and an error show a short message, no window", async () => {
  const none = desktop({ current: "" })
  await none.open("skills-chat")
  assert.deepEqual(none.toasts, [{ variant: "default", title: "Skills", description: "Kein Chat geöffnet." }])
  const gone = desktop({ current: "ses_missing" })
  await gone.open("konnektoren")
  assert.deepEqual(gone.toasts, [{ variant: "error", title: "Konnektoren", description: "Das hat nicht geklappt." }])
  assert.equal(gone.host.children.length, 0)
})

test("desktop main process: answers the levels file and the marked skills, whatever it is asked", async () => {
  const app = desktop()
  const answer = JSON.parse(await app.provided.device({ paths: "not json" }))
  assert.deepEqual(answer.marked, [])
  assert.equal(JSON.parse(answer.text).connector_info.crm.title, "Kundendaten")
})

// ---- server half -------------------------------------------------------------------------

test("server half: the line about a connector that does not work, in the session's entry, before each message", async () => {
  const { default: plugin } = await import("../server.js")
  const { base } = configFolder()
  const saved = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = base
  const hooks = {}
  const store = {}
  const writes = []
  let servers = SERVERS
  const sessions = { root: { permissions: [{ action: "archiv_*", resource: "*", effect: "allow" }] }, plain: { permissions: [] } }
  const ctx = {
    session: {
      hook: async (name, callback) => { hooks[name] = callback },
      get: async ({ sessionID }) => ({ id: sessionID, location: { directory: "/work" }, ...sessions[sessionID] }),
      instructions: { entry: {
        list: async ({ sessionID }) => Object.entries(store[sessionID] || {}).map(([key, value]) => ({ key, value })),
        put: async ({ sessionID, key, value }) => { writes.push(["put", sessionID, key]); (store[sessionID] ||= {})[key] = value },
        remove: async ({ sessionID, key }) => { writes.push(["remove", sessionID, key]); delete (store[sessionID] || {})[key] },
      } },
    },
    mcp: { list: async () => ({ data: servers }) },
  }
  try {
    await plugin.setup(ctx)
    assert.deepEqual(Object.keys(hooks), ["prompt"])
    await hooks.prompt({ sessionID: "root" })
    assert.match(store.root.konnektoren, /^A connector the user switched on in this chat does not work at the moment: archiv \(cannot be reached right now\)/)
    await hooks.prompt({ sessionID: "root" })
    await hooks.prompt({ sessionID: "plain" })
    assert.deepEqual(writes, [["put", "root", "konnektoren"]], "written once; a chat without it gets nothing")
    servers = SERVERS.map((server) => (server.name === "archiv" ? { ...server, status: { status: "connected" } } : server))
    await hooks.prompt({ sessionID: "root" })
    assert.deepEqual(writes.at(-1), ["remove", "root", "konnektoren"], "reachable again: the line goes")
    assert.equal(store.root.konnektoren, undefined)
  } finally {
    process.env.XDG_CONFIG_HOME = saved
  }
})

test("server half: an opencode without entries gets no hook; a local copy is retired once a package install is named", async () => {
  const { default: plugin, packageInstallConfigured, retireLocalCopy } = await import("../server.js")
  assert.equal(plugin.id, "opencode-konnektoren")
  const touched = []
  const ctx = new Proxy({}, { get: (_target, name) => { touched.push(String(name)); return undefined } })
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "opencode-konnektoren-"))
  const local = path.join(config, "plugins", "opencode-konnektoren")
  fs.mkdirSync(local, { recursive: true })
  fs.writeFileSync(path.join(local, "package.json"), JSON.stringify({ name: "opencode-konnektoren" }))
  assert.equal(retireLocalCopy({ root: local, config }), "", "the only copy stays")
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ plugins: ["git+https://example.invalid/opencode4brain.git#konnektoren-v1.0.0::path:konnektoren"] }))
  assert.equal(packageInstallConfigured(config), true)
  const backup = retireLocalCopy({ root: local, config })
  assert.match(backup, /opencode-konnektoren\.local-copy-\d+$/)
  assert.equal(fs.existsSync(local), false)
  const saved = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = fs.mkdtempSync(path.join(os.tmpdir(), "opencode-konnektoren-"))
  await plugin.setup(ctx)
  process.env.XDG_CONFIG_HOME = saved
  assert.deepEqual(touched, ["session"], "only looked for the session's entries: no hook, no tool, no command for the model")
})
