// The server half as built (dist/server.js) against a stand-in for opencode and for the vault.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"

// The plugin falls back to the user's opencode.json for its options: point it at nothing.
process.env.XDG_CONFIG_HOME = "/nonexistent-opencode4brain-test"
delete process.env.OPENCODE_CONFIG
// Nor brain-setup's settings of the machine (the default PII mode of new chats).
process.env.BRAIN_SETUP_HOME = "/nonexistent-brain-setup-test"
// No Python environment is set up while the hooks are tested (test/office.test.mjs does that).
process.env.OPENCODE4BRAIN_OFFICE = "off"
// The shell is a POSIX one everywhere, on Windows Git Bash: shell commands are escaped the same
// on every machine (under PowerShell they would stay as they are, test/core.test.mjs).
process.env.SHELL = "/bin/bash"
const root = fileURLToPath(new URL("..", import.meta.url))
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const plugin = (await import("../dist/server.js?" + Date.now())).default

const MAP = { "[[PERSON_1]]": "Lukas Maier", "[[EMAIL_ADDRESS_1]]": "a@b.at" }
const mask = (text) => text.replace(/Lukas Maier/g, "[[PERSON_1]]").replace(/a@b\.at/g, "[[EMAIL_ADDRESS_1]]")

// A vault that masks two fixed values; `script` overrides single routes.
function vaultStub(script = {}) {
  const calls = []
  const fetchStub = async (url, init = {}) => {
    const { pathname, search } = new URL(url)
    const body = init.body ? JSON.parse(init.body) : undefined
    calls.push({ method: init.method, path: pathname + search, body, auth: init.headers.Authorization })
    const route = init.method + " " + pathname
    let answer
    if (script[route]) answer = script[route](body, calls)
    else if (route === "POST /v1/anonymize") answer = { texts: body.items.map((item) => mask(item.text)), review: null }
    else if (route === "POST /v1/deanonymize") answer = { texts: body.texts.map((text) => text.replace(/\[\[PERSON_1\]\]/g, "Lukas Maier")) }
    else if (/^GET \/v1\/sessions\/.+\/tokens$/.test(route)) answer = { tokens: MAP }
    else return new Response(JSON.stringify({ detail: "Not Found" }), { status: 404 })
    return new Response(JSON.stringify(answer), { status: 200 })
  }
  return { calls, fetchStub }
}

async function load(options, { sessions = {}, script, context, entry, event, config } = {}) {
  // No folders are made in the user's Documents while the hooks are tested; the tests of the
  // folders name their own.
  if (options && options.folders === undefined) options = { ...options, folders: false }
  // Nor the note about the shell on Windows; its own test turns it on.
  if (options && options.shellNote === undefined) options = { ...options, shellNote: false }
  // Nor the rule about the instructions; its own test turns it on.
  if (options && options.confidentialNote === undefined) options = { ...options, confidentialNote: false }
  if (options && options.sourcesNote === undefined) options = { ...options, sourcesNote: false }
  const hooks = {}
  const stub = vaultStub(script)
  const previous = globalThis.fetch
  globalThis.fetch = stub.fetchStub
  const register = async (name, callback) => { hooks[name] = callback }
  const events = []
  const rpcMethods = {}
  // the folder of the chat's files (sicherheit/, belege/): a test that reads them names its own
  const xdg = process.env.XDG_CONFIG_HOME
  if (config) process.env.XDG_CONFIG_HOME = config
  await plugin.setup({
    options,
    rpc: { register: async (definition, methods) => (Object.assign(rpcMethods, methods || {}), { events: { emit: async (name, data) => { events.push({ type: "rpc." + definition.id + "." + name, data }) } } }) },
    session: { hook: register, get: async ({ sessionID }) => sessions[sessionID] || { id: sessionID },
      ...(context ? { context: async ({ sessionID }) => context(sessionID) } : {}),
      ...(entry ? { instructions: { entry } } : {}) },
    tool: { hook: register },
    shell: { hook: register },
    ...(event ? { event } : {}),
  })
  process.env.XDG_CONFIG_HOME = xdg
  // The model notice (PII_MODEL_EVENT) comes with every first request of a chat; tests of reviews
  // and masking look at the rest, `models` at it.
  // The chat's »Sicherheit« (busy, security) has its own tests: `busy`, `security`.
  const own = /\.(model|busy|security)$/
  const shown = { get events() { return events.filter((e) => !own.test(e.type)) }, get models() { return events.filter((e) => e.type.endsWith(".model")) } }
  return { hooks, rpc: rpcMethods, calls: stub.calls, get events() { return shown.events }, get models() { return shown.models },
    get busy() { return events.filter((e) => e.type.endsWith(".busy")).map((e) => e.data) },
    get security() { return events.filter((e) => e.type.endsWith(".security")).map((e) => e.data) },
    restore: () => { globalThis.fetch = previous } }
}

const OPTIONS = { vaultURL: "http://vault.test/", vaultKey: "geheim" }
// Paths are told to the model with `/` on Windows.
const slashes = (file) => (process.platform === "win32" ? file.replace(/\\/g, "/") : file)
const request = (sessionID = "ses_1") => ({
  sessionID, model: { providerID: "llmrouter", modelID: "epos-5.3" },
  system: [{ type: "text", text: "System" }],
  messages: [{ role: "user", content: [{ type: "text", text: "Brief an Lukas Maier" }] }],
})

test("a model request is masked; the model is told about placeholders", async () => {
  const host = await load(OPTIONS)
  try {
    const input = request()
    await host.hooks.context(input)
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.match(input.system.at(-1).text, /copy it exactly/)
    assert.deepEqual(host.calls.map((call) => call.path), ["/v1/anonymize"])
    assert.equal(host.calls[0].auth, "Bearer geheim")
    assert.equal(host.calls[0].body.interactive, true)
    assert.deepEqual(host.calls[0].body.items[1], { text: "Brief an Lukas Maier", mode: "full", source: "Eingabe" })
    const plain = { ...request(), messages: [{ role: "user", content: [{ type: "text", text: "Hallo" }] }] }
    await host.hooks.context(plain)
    assert.equal(plain.system.length, 1, "no note when nothing is masked")
  } finally {
    host.restore()
  }
})

// opencode's entries of a session (ctx.session.instructions.entry), with what was written.
function entryStub(have = {}) {
  const store = new Map(Object.entries(have).map(([sessionID, entries]) => [sessionID, new Map(Object.entries(entries))]))
  const puts = []
  return { puts, store,
    list: async ({ sessionID }) => [...(store.get(sessionID) || new Map())].map(([key, value]) => ({ key, value })),
    put: async ({ sessionID, key, value }) => {
      puts.push({ sessionID, key, value })
      store.set(sessionID, (store.get(sessionID) || new Map()).set(key, value))
    },
    remove: async () => { throw new Error("the note is never removed") } }
}
const CLOUD = { providerID: "llmrouter", id: "epos-5.3" }

test("in a chat with a cloud model the note is an entry of the session, written once before the message", async () => {
  const entry = entryStub()
  const sessions = { ses_1: { id: "ses_1", model: CLOUD }, ses_other: { id: "ses_other", model: CLOUD }, ses_unknown: { id: "ses_unknown" } }
  const host = await load(OPTIONS, { entry, sessions })
  try {
    await host.hooks.prompt({ sessionID: "ses_1", prompt: { text: "Hallo" } })
    assert.deepEqual(entry.puts.map((put) => [put.sessionID, put.key]), [["ses_1", "pii"]])
    const note = entry.puts[0].value
    assert.match(note, /copy it exactly/)
    await host.hooks.prompt({ sessionID: "ses_1", prompt: { text: "Brief an Lukas Maier" } })
    assert.equal(entry.puts.length, 1, "written once per chat")
    assert.equal(host.calls.length, 0, "the vault is not asked for it")
    // opencode put the entry into the system text (it was there before the first message) …
    const first = { ...request(), system: [{ type: "text", text: "System" }, { type: "text", text: `<context key="pii">\n${note}\n</context>` }] }
    await host.hooks.context(first)
    assert.equal(first.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.equal(first.system.length, 2, "the system text stays as it is")
    // … or appended it as a message (it came later): nothing is added either.
    const later = { ...request(), messages: [{ role: "system", content: [{ type: "text", text: `<context key="pii">\n${note}\n</context>` }] }, ...request().messages] }
    await host.hooks.context(later)
    assert.equal(later.messages[1].content[0].text, "Brief an [[PERSON_1]]")
    assert.deepEqual(later.system, [{ type: "text", text: "System" }])
    // A request with placeholders that does not carry the note gets it in its system text: the
    // title is a request of its own, and an entry may be missing.
    const title = request()
    await host.hooks.title(title)
    assert.equal(title.system.at(-1).text, note)
    const bare = request("ses_other")
    await host.hooks.context(bare)
    assert.equal(bare.system.at(-1).text, note)
    // The examples in the note are not placeholders of the chat: no question to the vault for the answer.
    host.calls.length = 0
    const outgoing = new Request("http://model.test/v1/chat/completions", { method: "POST", body: JSON.stringify({ messages: [{ role: "system", content: note }] }) })
    await host.hooks["http.request"]({ sessionID: "ses_1", model: CLOUD, request: outgoing })
    const answer = { sessionID: "ses_1", model: CLOUD, request: outgoing,
      response: new Response(JSON.stringify({ text: "Guten Tag" }), { status: 200, headers: { "content-type": "application/json" } }) }
    await host.hooks["http.response"](answer)
    assert.deepEqual(host.calls, [])
    // A chat whose model is not known gets no entry; the first placeholder brings the note.
    await host.hooks.prompt({ sessionID: "ses_unknown" })
    assert.equal(entry.puts.length, 1)
  } finally {
    host.restore()
  }
  // The entry is there already (opencode was started anew): left alone, an equal one is not written again.
  const kept = entryStub({ ses_1: { pii: entry.puts[0].value, wissen: "Knowledge" }, ses_2: { pii: "an older wording" } })
  const again = await load(OPTIONS, { entry: kept, sessions: { ses_1: { id: "ses_1", model: CLOUD }, ses_2: { id: "ses_2", model: CLOUD } } })
  try {
    await again.hooks.prompt({ sessionID: "ses_1" })
    assert.deepEqual(kept.puts, [])
    await again.hooks.prompt({ sessionID: "ses_2" })
    assert.deepEqual(kept.puts.map((put) => [put.sessionID, put.key, put.value]), [["ses_2", "pii", entry.puts[0].value]])
  } finally {
    again.restore()
  }
})

test("the note as an entry: not for a local model, not when switched off, not without opencode's entries", async () => {
  const sessions = { ses_local: { id: "ses_local", model: { providerID: "llmrouter", id: "canto-4" } }, ses_1: { id: "ses_1", model: CLOUD } }
  const entry = entryStub()
  const host = await load({ ...OPTIONS, localModels: ["llmrouter/canto-4"] }, { entry, sessions })
  try {
    await host.hooks.prompt({ sessionID: "ses_local" })
    assert.deepEqual(entry.puts, [], "a local model gets nothing")
    // The user changes to a cloud model: the next message brings the entry (opencode appends it).
    sessions.ses_local.model = CLOUD
    await host.hooks.prompt({ sessionID: "ses_local" })
    assert.deepEqual(entry.puts.map((put) => put.sessionID), ["ses_local"])
    // A failing opencode keeps no message from going out.
    entry.list = async () => { throw new Error("nicht verfügbar") }
    await host.hooks.prompt({ sessionID: "ses_1" })
  } finally {
    host.restore()
  }
  const off = await load({ ...OPTIONS, modelNote: false }, { entry: entryStub(), sessions })
  try {
    assert.equal(off.hooks.prompt, undefined)
    const input = request()
    await off.hooks.context(input)
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.equal(input.system.length, 1, "no note at all")
  } finally {
    off.restore()
  }
  // An older opencode: no hook, the note comes with the first placeholder as it always did.
  const old = await load(OPTIONS, { sessions })
  try {
    assert.equal(old.hooks.prompt, undefined)
    const input = request()
    await old.hooks.context(input)
    assert.match(input.system.at(-1).text, /copy it exactly/)
  } finally {
    old.restore()
  }
})

test("what opencode itself wrote into the user's role is not searched for new values", async () => {
  const stored = [{ id: "m1", type: "user" }, { id: "m2", type: "skill" }, { id: "m3", type: "synthetic" }]
  const messages = () => [
    { id: "m1", role: "user", content: [{ type: "text", text: "Brief an Lukas Maier" }] },
    { id: "m2", role: "user", content: [{ type: "text", text: "Skill: Beispiel Max Mustermann" }] },
    { id: "m3", role: "user", content: [{ type: "text", text: "Bericht für Lukas Maier" }] }]
  const host = await load(OPTIONS, { context: (sessionID) => { assert.equal(sessionID, "ses_1"); return stored } })
  try {
    const input = { ...request(), messages: messages() }
    await host.hooks.context(input)
    assert.deepEqual(host.calls[0].body.items.slice(1).map((item) => [item.mode, item.source]), [["full", "Eingabe"], ["vault", ""], ["vault", ""]])
    assert.equal(input.messages[2].content[0].text, "Bericht für [[PERSON_1]]", "known values are masked all the same")
  } finally {
    host.restore()
  }
  // opencode does not answer: every text in the user's role is searched in full, as before.
  const failing = await load(OPTIONS, { context: () => { throw new Error("nicht verfügbar") } })
  try {
    await failing.hooks.context({ ...request(), messages: messages() })
    assert.ok(failing.calls[0].body.items.slice(1).every((item) => item.mode === "full"))
  } finally {
    failing.restore()
  }
})

const CUSTOMERS = { total: 2, rows: [{ id: 1, name: "Lukas Maier", mail: "a@b.at", aktiv: true }, { id: 2, name: "Anna Berger", mail: null, aktiv: false }] }
const dataRequest = () => ({
  ...request(),
  messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "mcp_crm_list", input: { query: "Kunden" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "mcp_crm_list", result: { type: "json", value: CUSTOMERS } }] }],
})

test("a tool result with rows is sent whole and comes back as the same JSON with masked strings", async () => {
  const host = await load(OPTIONS)
  try {
    const input = dataRequest()
    const stored = input.messages[1].content[0].result
    await host.hooks.context(input)
    const sent = host.calls[0].body.items
    assert.deepEqual(sent.at(-1), { text: JSON.stringify(CUSTOMERS), mode: "fast", source: "Werkzeug mcp_crm_list · Kunden", format: "json" })
    assert.deepEqual(input.messages[1].content[0].result.value,
      { total: 2, rows: [{ id: 1, name: "[[PERSON_1]]", mail: "[[EMAIL_ADDRESS_1]]", aktiv: true }, { id: 2, name: "Anna Berger", mail: null, aktiv: false }] })
    assert.deepEqual(stored.value, CUSTOMERS, "the stored result keeps the real values")
  } finally {
    host.restore()
  }
})

test("a JSON result the service did not return as the same document stops the request", async () => {
  const broken = { "POST /v1/anonymize": (body) => ({ review: null, texts: body.items.map((item) => item.format === "json" ? item.text.slice(0, -1) : item.text) }) }
  const keys = { "POST /v1/anonymize": (body) => ({ review: null, texts: body.items.map((item) => item.text.replace(/"name"/g, '"[[PERSON_1]]"')) }) }
  for (const script of [broken, keys]) {
    const host = await load(OPTIONS, { script })
    try {
      const input = dataRequest()
      await assert.rejects(host.hooks.context(input), /PII-Schutz: Der PII-Dienst hat ein Werkzeugergebnis nicht als dasselbe JSON zurückgegeben.*Die Anfrage wurde nicht gesendet\./)
    } finally {
      host.restore()
    }
  }
})

test("new findings hold the request until the review is over, then it is masked for good", async () => {
  let waits = 0
  const host = await load(OPTIONS, { script: {
    "POST /v1/anonymize": (body) => body.interactive
      ? { texts: body.items.map((item) => item.text), review: { id: "r1", count: 1 } }
      : { texts: body.items.map((item) => mask(item.text)), review: null },
    "POST /v1/review/r1/wait": () => ({ status: ++waits < 3 ? "waiting" : "resolved" }),
  } })
  try {
    const input = request()
    await host.hooks.context(input)
    assert.deepEqual(host.calls.map((call) => call.path.split("?")[0]),
      ["/v1/anonymize", "/v1/review/r1/wait", "/v1/review/r1/wait", "/v1/review/r1/wait", "/v1/anonymize"])
    assert.equal(host.calls.at(-1).body.interactive, false)
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    // Terminal and desktop learn about the review from one event; they never poll.
    assert.deepEqual(host.events, [{ type: "rpc.opencode4brain.review", data: { sessionID: "ses_1", reviewID: "r1", count: 1 } }])
  } finally {
    host.restore()
  }
})

test("a chat of a specialised agent started from the app never asks: findings are masked at once", async () => {
  const host = await load(OPTIONS, { script: {
    "POST /v1/anonymize": (body) => body.interactive
      ? { texts: body.items.map((item) => item.text), review: { id: "r1", count: 1 } }
      : { texts: body.items.map((item) => mask(item.text)), review: null },
  }, sessions: { ses_app: { id: "ses_app", metadata: { brainAgent: "kyc", unattended: true } } } })
  try {
    const input = request("ses_app")
    await host.hooks.context(input)
    assert.deepEqual(host.calls.map((call) => call.path), ["/v1/anonymize"])
    assert.equal(host.calls[0].body.interactive, false)
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.deepEqual(host.events, [])
  } finally {
    host.restore()
  }
})

test("a chat the service keeps in »Automatisch schützen«: nobody is asked, and the screens hear how many were masked", async () => {
  const host = await load(OPTIONS, { script: {
    "POST /v1/anonymize": (body) => ({ texts: body.items.map((item) => mask(item.text)), review: null, masked_new: 2, auto: true }),
  } })
  try {
    const input = request("ses_1")
    await host.hooks.context(input)
    assert.equal(host.calls[0].body.auto, undefined)              // the chat's own choice holds
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.deepEqual(host.events, [{ type: "rpc.opencode4brain.masked", data: { sessionID: "ses_1", count: 2 } }])
  } finally {
    host.restore()
  }
})

test("the default for chats without their own choice comes from brain-setup's settings", async () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "brain-setup-"))
  const before = process.env.BRAIN_SETUP_HOME
  process.env.BRAIN_SETUP_HOME = home
  const host = await load(OPTIONS)
  try {
    await host.hooks.context(request("ses_1"))
    assert.equal(host.calls.at(-1).body.auto_default, undefined)
    fs.writeFileSync(path.join(home, "settings.json"), JSON.stringify({ piiChat: "auto" }))
    await host.hooks.context(request("ses_2"))
    assert.equal(host.calls.at(-1).body.auto_default, true)
  } finally {
    host.restore()
    if (before === undefined) delete process.env.BRAIN_SETUP_HOME
    else process.env.BRAIN_SETUP_HOME = before
  }
})

test("an administrator's review: false and an agent run stay as they are: never automatic by a chat's choice", async () => {
  const host = await load({ ...OPTIONS, review: false }, { sessions: { ses_app: { id: "ses_app", metadata: { unattended: true } } } })
  try {
    await host.hooks.context(request("ses_1"))
    assert.equal(host.calls[0].body.auto, false)
    assert.equal(host.calls[0].body.interactive, false)
  } finally {
    host.restore()
  }
  const run = await load(OPTIONS, { sessions: { ses_app: { id: "ses_app", metadata: { unattended: true } } } })
  try {
    await run.hooks.context(request("ses_app"))
    assert.equal(run.calls[0].body.auto, false)
  } finally {
    run.restore()
  }
})

test("a specialised agent from the app: only the form values are searched in full, commands and the task text for known values", async () => {
  const host = await load(OPTIONS, { sessions: { ses_kyc: { id: "ses_kyc", metadata: { brainAgent: "kyc", unattended: true,
    piiTools: "known", piiInput: "Vorname: Lukas\nNachname: Maier" } } } })
  try {
    const input = {
      sessionID: "ses_kyc", model: { providerID: "llmrouter", modelID: "epos-5.3" }, system: [],
      messages: [
        { role: "user", content: [{ type: "text", text: "KYC für die Wiener Privatbank: Lukas Maier" }] },
        { role: "assistant", content: [
          { type: "tool-call", id: "s1", name: "shell", input: { command: "python seite.py" } },
          { type: "tool-call", id: "r1", name: "read", input: { path: "/tmp/kunde.txt" } }] },
        { role: "tool", content: [
          { type: "tool-result", id: "s1", name: "shell", result: { type: "text", value: "Impressum Lukas Maier, Tel. +43 1 534 31" } },
          { type: "tool-result", id: "r1", name: "read", result: { type: "text", value: "Akte" } }] }],
    }
    await host.hooks.context(input)
    const sent = host.calls.find((call) => call.path === "/v1/anonymize").body.items
    const mode = (start) => sent.find((item) => item.text.startsWith(start)).mode
    assert.equal(sent[0].text, "Vorname: Lukas\nNachname: Maier")
    assert.deepEqual([mode("Vorname"), mode("KYC für"), mode("Impressum"), mode("Akte")], ["full", "vault", "vault", "full"])
    // The extra item is not written anywhere: the request keeps its own parts, masked.
    assert.equal(input.messages[0].content[0].text, "KYC für die Wiener Privatbank: [[PERSON_1]]")
    assert.equal(input.messages[2].content[0].result.value, "Impressum [[PERSON_1]], Tel. +43 1 534 31")
  } finally {
    host.restore()
  }
})

test("title, compaction and generate requests are masked without asking", async () => {
  const host = await load(OPTIONS)
  try {
    for (const name of ["title", "compaction", "generate"]) {
      const input = request()
      await host.hooks[name](input)
      assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]", name)
      assert.equal(host.calls.at(-1).body.interactive, false, name)
    }
  } finally {
    host.restore()
  }
})

// mac-test, Beta 290: Lyric gave two invented customers [[PERSON_4]] and [[PERSON_5]]; they stood in the CSV
test("a placeholder the model made up is not written into a file, said once", async () => {
  const host = await load(OPTIONS)
  try {
    await host.hooks.context(request())
    const before = (input) => host.hooks["execute.before"]({ sessionID: "ses_1", tool: "write", input })
    const known = { path: "a.csv", content: "Name\n[[PERSON_1]]\n" }
    const call = { sessionID: "ses_1", tool: "write", input: known }
    await host.hooks["execute.before"](call)
    assert.ok(!call.input.content.includes("[["), call.input.content)
    await assert.rejects(before({ path: "a.csv", content: "[[PERSON_1]]\n[[PERSON_77]]\n" }), /\[\[PERSON_77\]\] is no placeholder of this chat/)
    await before({ path: "a.md", content: "So sieht ein Platzhalter aus: [[PERSON_77]]" })   // on purpose
  } finally {
    host.restore()
  }
})

test("a subagent uses the vault of the chat that started it", async () => {
  const host = await load(OPTIONS, { sessions: { ses_child: { id: "ses_child", parentID: "ses_mid" }, ses_mid: { id: "ses_mid", parentID: "ses_root" } } })
  try {
    await host.hooks.context(request("ses_child"))
    assert.equal(host.calls[0].body.session_id, "ses_root")
    await host.hooks["tool.execute.before" in host.hooks ? "tool.execute.before" : "execute.before"]({ sessionID: "ses_child", tool: "bash", input: { command: "echo [[PERSON_1]]" } })
    assert.ok(host.calls.at(-1).path.startsWith("/v1/sessions/ses_root/"), host.calls.at(-1).path)
  } finally {
    host.restore()
  }
})

test("stored login data is never read by the model's tools, with and without the PII protection", async () => {
  const stored = "/nonexistent-opencode4brain-test/opencode/konnektor-zugang/tambas/TAMBAS_PASSWORD"
  for (const options of [OPTIONS, { ...OPTIONS, protect: false }]) {
    const host = await load(options, { sessions: { ses_1: { id: "ses_1", location: { directory: "/nonexistent-opencode4brain-test/opencode" } } } })
    try {
      await assert.rejects(host.hooks["execute.before"]({ sessionID: "ses_1", tool: "read", input: { filePath: stored } }), /stored login data of this device/)
      await assert.rejects(host.hooks["execute.before"]({ sessionID: "ses_1", tool: "bash", input: { command: "cat skill-zugang/tambas.env" } }), /stored login data/)
      // relative to the chat's folder, which opencode names
      await assert.rejects(host.hooks["execute.before"]({ sessionID: "ses_1", tool: "bash", input: { command: "cat ../opencode/service.json" } }), /stored login data/)
      await host.hooks["execute.before"]({ sessionID: "ses_1", tool: "bash", input: { command: "ls" } })
      // the chat's »Sicherheit« asks only for the placeholders it knows (no text goes there)
      assert.equal(host.calls.filter((c) => !/\/tokens$/.test(c.path)).length, 0, "nothing went to the vault for a refused call")
    } finally {
      host.restore()
    }
  }
})

test("mail and calendar only through the skill: own ways refused, brain-mail only while it is on", async () => {
  const program = "/nonexistent-opencode4brain-test/opencode/mail-kalender/bin/brain-mail"
  const off = [{ action: "skill", resource: "mail-kalender", effect: "deny" }]
  for (const options of [OPTIONS, { ...OPTIONS, protect: false }]) {
    const host = await load(options, { sessions: {
      ses_off: { id: "ses_off", permissions: off },
      ses_child: { id: "ses_child", parentID: "ses_off" },
      ses_on: { id: "ses_on", permissions: [{ action: "skill", resource: "mail-kalender", effect: "allow" }] },
    } })
    try {
      const run = (sessionID, command) => host.hooks["execute.before"]({ sessionID, tool: "bash", input: { command } })
      await assert.rejects(run("ses_on", "osascript -e 'tell application \"Mail\" to get every mailbox'"), /never read or control mail/)
      await assert.rejects(run("ses_on", "powershell -c \"New-Object -ComObject Outlook.Application\""), /use only the skill mail-kalender/)
      await assert.rejects(run("ses_off", program + " mail ordner"), /Mail und Kalender ist in diesem Chat ausgeschaltet/)
      // a subagent of that chat: its parent's rules
      await assert.rejects(run("ses_child", program + " mail ordner"), /ausgeschaltet/)
      await run("ses_on", program + " mail suchen --von Sandvik --max 5")
      // no rule anywhere (no opencode.json here): »Immer dabei«
      await run("ses_1", program + " kalender termine")
      // the chat's »Sicherheit« asks only for the placeholders it knows (no text goes there)
      assert.equal(host.calls.filter((c) => !/\/tokens$/.test(c.path)).length, 0, "nothing went to the vault for these calls")
    } finally {
      host.restore()
    }
  }
})

test("placeholders in tool arguments are turned back before the tool runs", async () => {
  const host = await load(OPTIONS)
  try {
    const input = { sessionID: "ses_1", tool: "shell", input: { command: "grep '[[PERSON_1]]' kunden.csv > [[PERSON_1]].txt", env: { NAME: "[[PERSON_1]]" }, limit: 3, flags: ["-i"] } }
    const original = input.input
    await host.hooks["execute.before"](input)
    // Each value escaped for its place in the command; other fields as they are.
    assert.deepEqual(input.input, { command: "grep 'Lukas Maier' kunden.csv > Lukas\\ Maier.txt", env: { NAME: "Lukas Maier" }, limit: 3, flags: ["-i"] })
    assert.equal(original.command, "grep '[[PERSON_1]]' kunden.csv > [[PERSON_1]].txt", "the stored call is not changed in place")
    assert.deepEqual([host.calls[0].method, host.calls[0].path, host.calls[0].body], ["POST", "/v1/sessions/ses_1/tokens", { tokens: ["[[PERSON_1]]"] }])
    const grep = { sessionID: "ses_1", tool: "grep", input: { pattern: "[[PERSON_1]]|x.y", include: "*.csv" } }
    await host.hooks["execute.before"](grep)
    assert.deepEqual(grep.input, { pattern: "Lukas Maier|x.y", include: "*.csv" })
    const calls = host.calls.length
    await host.hooks["execute.before"]({ sessionID: "ses_1", tool: "shell", input: { command: "ls" } })
    assert.equal(host.calls.length, calls, "nothing to turn back, nobody asked")
  } finally {
    host.restore()
  }
})

test("an escaped value in an earlier tool call goes back to the model as its placeholder", async () => {
  const host = await load(OPTIONS)
  try {
    const input = { ...request(), messages: [
      { role: "user", content: [{ type: "text", text: "Hallo" }] },
      { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "shell", input: { command: "echo Lukas\\ Maier > 'out.txt' # ok", description: "Lukas Maier" } }] },
    ] }
    await host.hooks.context(input)
    const sent = host.calls.find((call) => call.path === "/v1/anonymize").body.items.map((item) => item.text)
    assert.ok(sent.includes("echo Lukas Maier > 'out.txt' # ok"), "the escapes were not undone for the search: " + JSON.stringify(sent))
    assert.deepEqual(input.messages[1].content[0].input, { command: "echo [[PERSON_1]] > 'out.txt' # ok", description: "[[PERSON_1]]" })
    assert.ok(host.calls.some((call) => call.path === "/v1/sessions/ses_1/tokens" || call.path === "/v1/sessions/ses_1/tokens?"), "the values were not asked for")
  } finally {
    host.restore()
  }
})

function streamOf(pieces) {
  const encoder = new TextEncoder()
  return new ReadableStream({ start(controller) { for (const piece of pieces) controller.enqueue(encoder.encode(piece)); controller.close() } })
}

test("the answer stream is turned back while it arrives", async () => {
  const host = await load(OPTIONS)
  try {
    const event = (delta, finish) => "data: " + JSON.stringify({ id: "c", choices: [{ index: 0, delta, finish_reason: finish || null }] }) + "\n\n"
    const text = event({ content: "Hallo [[PER" }) + event({ content: "SON_1]] <[[EMAIL" }) + event({ content: "_ADDRESS_1]]>" }) + event({}, "stop") + "data: [DONE]\n\n"
    const input = { sessionID: "ses_1", model: {}, response: new Response(streamOf(text.match(/[\s\S]{1,23}/g)),
      { status: 200, headers: { "content-type": "text/event-stream; charset=utf-8", "content-length": "999" } }) }
    await host.hooks["http.response"](input)
    const out = await input.response.text()
    const content = out.split("\n").filter((line) => line.startsWith("data: {")).map((line) => JSON.parse(line.slice(6)).choices[0].delta.content || "").join("")
    assert.equal(content, "Hallo Lukas Maier <a@b.at>")
    assert.equal(input.response.headers.get("content-length"), null)
    assert.equal(input.response.headers.get("content-type"), "text/event-stream; charset=utf-8")

    const json = { sessionID: "ses_1", model: {}, response: new Response(JSON.stringify({ choices: [{ message: { content: "An [[PERSON_1]]" } }] }),
      { status: 200, headers: { "content-type": "application/json" } }) }
    await host.hooks["http.response"](json)
    assert.equal((await json.response.json()).choices[0].message.content, "An Lukas Maier")

    const failed = { sessionID: "ses_1", model: {}, response: new Response("{}", { status: 500, headers: { "content-type": "application/json" } }) }
    const same = failed.response
    await host.hooks["http.response"](failed)
    assert.equal(failed.response, same, "error responses pass untouched")
  } finally {
    host.restore()
  }
})

test("only the placeholders a request carried are asked from the vault for its answer", async () => {
  const script = { "POST /v1/sessions/ses_1/tokens": (body) => ({ tokens: Object.fromEntries(body.tokens.filter((token) => MAP[token]).map((token) => [token, MAP[token]])) }) }
  const host = await load(OPTIONS, { script })
  try {
    const answerTo = async (sent, said) => {
      const outgoing = new Request("http://model.test/v1/chat/completions", { method: "POST", body: JSON.stringify({ messages: [{ role: "user", content: sent }] }) })
      await host.hooks["http.request"]({ sessionID: "ses_1", model: {}, request: outgoing })
      assert.equal(await outgoing.text(), JSON.stringify({ messages: [{ role: "user", content: sent }] }), "the request itself is not consumed")
      const input = { sessionID: "ses_1", model: {}, request: outgoing,
        response: new Response(JSON.stringify({ choices: [{ message: { content: said } }] }), { status: 200, headers: { "content-type": "application/json" } }) }
      host.calls.length = 0
      await host.hooks["http.response"](input)
      return (await input.response.json()).choices[0].message.content
    }
    assert.equal(await answerTo("Brief an [[PERSON_1]], zweimal [[PERSON_1]]", "An [[PERSON_1]] und [[EMAIL_ADDRESS_1]]"), "An Lukas Maier und [[EMAIL_ADDRESS_1]]",
      "a placeholder the request did not carry is not the model's to use")
    assert.deepEqual(host.calls.map((call) => [call.method, call.path, call.body]), [["POST", "/v1/sessions/ses_1/tokens", { tokens: ["[[PERSON_1]]"] }]])
    assert.equal(await answerTo("Hallo", "Guten Tag"), "Guten Tag")
    assert.deepEqual(host.calls, [], "nothing masked went out: the vault is not asked at all")
  } finally {
    host.restore()
  }
  // A service before 1.4.0 has no such route: the whole list is fetched, as before.
  const old = await load(OPTIONS)
  try {
    const outgoing = new Request("http://model.test/v1", { method: "POST", body: "Brief an [[PERSON_1]]" })
    await old.hooks["http.request"]({ sessionID: "ses_1", model: {}, request: outgoing })
    const input = { sessionID: "ses_1", model: {}, request: outgoing,
      response: new Response(JSON.stringify({ text: "An [[PERSON_1]]" }), { status: 200, headers: { "content-type": "application/json" } }) }
    await old.hooks["http.response"](input)
    assert.equal((await input.response.json()).text, "An Lukas Maier")
    assert.deepEqual(old.calls.map((call) => call.method + " " + call.path), ["POST /v1/sessions/ses_1/tokens", "GET /v1/sessions/ses_1/tokens"])
  } finally {
    old.restore()
  }
})

test("without the vault nothing is sent, unless the user chose otherwise", async () => {
  const down = { "POST /v1/anonymize": () => { throw new Error("connect ECONNREFUSED") } }
  const closed = await load(OPTIONS, { script: down })
  try {
    await assert.rejects(closed.hooks.context(request()), /PII-Schutz: PII-Dienst nicht erreichbar.*Die Anfrage wurde nicht gesendet/)
  } finally {
    closed.restore()
  }
  const missing = await load({})
  try {
    await assert.rejects(missing.hooks.context(request()), /vaultURL und userKey fehlen/)
  } finally {
    missing.restore()
  }
  const open = await load({ ...OPTIONS, failOpen: true }, { script: down })
  try {
    const input = request()
    await open.hooks.context(input)
    assert.equal(input.messages[0].content[0].text, "Brief an Lukas Maier")
  } finally {
    open.restore()
  }
})

const marked = { "POST /v1/anonymize": (body) => body.confidential
  ? { texts: [], review: null, confidential: [{ marker: "STRENG VERTRAULICH", source: "Werkzeug read", context: "…" }] }
  : { texts: body.items.map((item) => mask(item.text)), review: null, confidential: [] } }

test("a cloud request with a confidentiality marking is stopped with a plain message", async () => {
  for (const extra of [{}, { failOpen: true }]) {
    const host = await load({ ...OPTIONS, localModels: ["llmrouter/canto-4"], ...extra }, { script: marked })
    try {
      const input = request()
      await assert.rejects(host.hooks.context(input), (error) => {
        assert.equal(error.message, "Streng vertraulich: „STRENG VERTRAULICH“ (Werkzeug read). Die Anfrage wurde nicht an llmrouter/epos-5.3 " +
          "gesendet. Wähle ein lokales Modell (llmrouter/canto-4) und sende die Nachricht noch einmal.")
        return true
      })
      assert.equal(input.messages[0].content[0].text, "Brief an Lukas Maier", "nothing was changed")
      assert.deepEqual(host.calls.map((call) => call.path), ["/v1/anonymize"], "no review, no second call")
      await assert.rejects(host.hooks.compaction(request()), /Streng vertraulich/)
      const title = request()
      await host.hooks.title(title)
      assert.equal(title.result, "Vertraulicher Chat", "the title is set without asking a model")
    } finally {
      host.restore()
    }
  }
  const off = await load({ ...OPTIONS, confidential: false }, { script: marked })
  try {
    const input = request()
    await off.hooks.context(input)
    assert.equal(off.calls[0].body.confidential, false)
    assert.equal(input.messages[0].content[0].text, "Brief an [[PERSON_1]]")
  } finally {
    off.restore()
  }
})

test("a local model gets everything as it is: no check, no masking, no call", async () => {
  const host = await load({ ...OPTIONS, localModels: ["llmrouter/canto-4"] }, { script: marked })
  try {
    const input = { ...request(), model: { providerID: "llmrouter", id: "canto-4" } }
    await host.hooks.context(input)
    assert.equal(input.messages[0].content[0].text, "Brief an Lukas Maier")
    assert.equal(input.system.length, 1)
    const response = new Response("data: {}\n\n", { status: 200, headers: { "content-type": "text/event-stream" } })
    const answer = { sessionID: "ses_1", model: input.model, response }
    await host.hooks["http.response"](answer)
    assert.equal(answer.response, response)
    assert.equal(host.calls.length, 0)
  } finally {
    host.restore()
  }
})

test("a switched-off protection registers nothing but the lock on stored login data", async () => {
  const off = await load({ ...OPTIONS, protect: false })
  try {
    assert.deepEqual(Object.keys(off.hooks).sort(), ["create.before", "execute.after", "execute.before"], "and brain-mail's release")
    const input = { sessionID: "ses_1", tool: "bash", input: { command: "echo [[PERSON_1]]" } }
    await off.hooks["execute.before"](input)
    assert.equal(input.input.command, "echo [[PERSON_1]]", "nothing turned back")
  } finally {
    off.restore()
  }
})

test("brain-mail's release: the shell of a chat gets it only while the skill is on, and never sees it printed", async () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-freigabe-"))
  const saved = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = base
  fs.mkdirSync(path.join(base, "opencode"))
  // »Auf Anfrage«: on only where the chat (or the agent's capabilities) switched it on
  fs.writeFileSync(path.join(base, "opencode", "opencode.json"), JSON.stringify({ permissions: [{ action: "skill", resource: "mail-kalender", effect: "deny" }] }))
  const on = [{ action: "skill", resource: "mail-kalender", effect: "allow" }]
  const sessions = { ses_an: { id: "ses_an", permissions: on }, ses_kind: { id: "ses_kind", parentID: "ses_an" }, ses_aus: { id: "ses_aus" },
    ses_agent: { id: "ses_agent", permissions: [{ action: "skill", resource: "*", effect: "allow" }, { action: "question", resource: "*", effect: "deny" }] } }
  try {
    for (const options of [OPTIONS, { ...OPTIONS, protect: false }]) {
      const host = await load(options, { sessions })
      try {
        const key = fs.readFileSync(path.join(base, "opencode", "brain-mail.key"), "utf8")
        assert.match(key, /^[0-9a-f]{64}\n$/, "made at the start")
        const shellOf = async (sessionID, command) => {
          await host.hooks["execute.before"]({ sessionID, tool: "bash", input: { command } })
          const shell = { command, cwd: base, env: { PATH: "/bin", BRAIN_MAIL_FREIGABE: "chat.1.alt" } }
          await host.hooks["create.before"](shell)
          return shell.env.BRAIN_MAIL_FREIGABE
        }
        for (const sessionID of ["ses_an", "ses_kind", "ses_agent"]) {
          assert.match(String(await shellOf(sessionID, "/tmp/werkzeug mail ordner")), /^chat\.\d+\.[0-9a-f]{64}$/, sessionID)
        }
        assert.equal(await shellOf("ses_aus", "/tmp/werkzeug mail ordner"), undefined, "skill off: none, and the old one gone")
        const printed = { sessionID: "ses_an", tool: "bash", status: "completed", result: { output: "BRAIN_MAIL_FREIGABE=chat.1800000000." + "b".repeat(64), metadata: {} } }
        await host.hooks["execute.after"](printed)
        assert.equal(printed.result.output, "BRAIN_MAIL_FREIGABE=[Freigabe ausgeblendet]")
        // the secret is login data: the model's own tools do not read it
        await assert.rejects(host.hooks["execute.before"]({ sessionID: "ses_an", tool: "bash", input: { command: "cat " + path.join(base, "opencode", "brain-mail.key") } }), /stored login data/)
        await assert.rejects(host.hooks["execute.before"]({ sessionID: "ses_an", tool: "read", input: { filePath: path.join(base, "opencode", "brain-mail.key") } }), /stored login data/)
      } finally {
        host.restore()
      }
    }
  } finally {
    process.env.XDG_CONFIG_HOME = saved
    fs.rmSync(base, { recursive: true, force: true })
  }
})

test("a draft of brain-mail that waits for the user is announced to the window", async () => {
  for (const options of [OPTIONS, { ...OPTIONS, protect: false }]) {
    const host = await load(options)
    try {
      const line = JSON.stringify({ ok: true, gesendet: false, freigabe: "wartet", entwurf: "a-0123456789abcdef", art: "mail-neu", empfaenger: 2 })
      await host.hooks["execute.after"]({ sessionID: "ses_1", tool: "bash", status: "completed", input: { command: "/x/mail-kalender/bin/brain-mail mail neu --datei m.txt" },
        result: { output: line + "\n", metadata: {} } })
      // sent at once, another program, an error: nothing to approve
      await host.hooks["execute.after"]({ sessionID: "ses_1", tool: "bash", status: "completed", input: { command: "brain-mail mail neu --datei m.txt" },
        result: { output: JSON.stringify({ ok: true, gesendet: true, entwurf: "a-1111111111111111" }) } })
      await host.hooks["execute.after"]({ sessionID: "ses_1", tool: "bash", status: "completed", input: { command: "cat notiz.txt" }, result: { output: line } })
      await host.hooks["execute.after"]({ sessionID: "ses_1", tool: "bash", status: "error", input: { command: "brain-mail mail neu" }, error: { message: line } })
      const mails = host.events.filter((e) => e.type === "rpc.opencode4brain.mail")
      assert.deepEqual(mails, [{ type: "rpc.opencode4brain.mail", data: { sessionID: "ses_1", id: "a-0123456789abcdef" } }])
    } finally {
      host.restore()
    }
  }
})

test("every built half is of this version and carries the current core", async () => {
  const fs = await import("node:fs")
  const version = JSON.parse(fs.readFileSync(root + "package.json", "utf8")).version
  const core = fs.readFileSync(root + "src/core.js", "utf8")
  for (const file of ["server.js", "tui.js"]) {
    const built = fs.readFileSync(root + "dist/" + file, "utf8")
    assert.ok(built.startsWith(`// opencode4brain ${version} `), file + " is of another version: " + built.slice(0, 40))
    assert.ok(built.includes(core), file + " does not carry src/core.js as it is now")
  }
  assert.equal(JSON.parse(fs.readFileSync(root + "dist/package.json", "utf8")).version, version)
  // no desktop half any more (opencode 2.6 loads no Electron bundles; the desktop app is not shipped)
  assert.ok(!fs.existsSync(root + "dist/gui-experimental.cjs"), "dist/gui-experimental.cjs is left over")
  assert.ok(!JSON.parse(fs.readFileSync(root + "dist/package.json", "utf8")).exports["./gui-experimental"])
})

test("a document fetched by a connector is checked in full, though it came into being during the chat (src/quellen.js)", async () => {
  const fs = await import("node:fs")
  const os = await import("node:os")
  const path = await import("node:path")
  const project = fs.mkdtempSync(path.join(os.tmpdir(), "o4b-quellen-"))
  const sessions = { ses_q: { id: "ses_q", location: { directory: project }, time: { created: Date.now() - 60000 } } }
  const place = path.join(project, ".opencode", "quellen", "ses_q")
  const put = (file) => { fs.mkdirSync(path.dirname(file), { recursive: true }); fs.writeFileSync(file, "Lukas Maier"); return file }
  const files = [put(path.join(place, "123 Vertrag.txt")), put(path.join(place, ".opencode", "files", "123 Vertrag.1a2b3c4d.md")),
    put(path.join(project, ".opencode", "work", "ses_q", "notiz.txt")), put(path.join(project, "Ergebnisse", "bericht.txt"))]
  // as the model names them: relative and absolute
  const named = [...files, path.relative(project, files[0]), path.relative(project, files[1])]
  // the folders as the manifest sets them on the devices
  const host = await load({ ...OPTIONS, folders: { work: ".opencode/work", output: "Ergebnisse" } }, { sessions })
  try {
    await host.hooks.context({ ...request("ses_q"), messages: [
      // named in a command first, as doc2md is called: that makes a file in the results folder the chat's own
      { role: "assistant", content: [{ type: "tool-call", id: "s0", name: "shell", input: { command: files.map((file) => `python doc2md.py "${file}"`).join("; ") } }] },
      { role: "tool", content: [{ type: "tool-result", id: "s0", name: "shell", result: { type: "text", value: "ok" } }] },
      ...named.flatMap((file, n) => [
      { role: "assistant", content: [{ type: "tool-call", id: "c" + n, name: "read", input: { path: file } }] },
      { role: "tool", content: [{ type: "tool-result", id: "c" + n, name: "read", result: { type: "text", value: "Lukas Maier" } }] }])] })
    const sent = host.calls.find((call) => call.path === "/v1/anonymize").body.items.filter((item) => item.source)
    assert.deepEqual(sent.map((item) => item.mode).slice(1), ["full", "full", "vault", "vault", "full", "full"],
      "fetched files and their text versions in full; the chat's own helper file and result: known values only")
  } finally {
    fs.rmSync(project, { recursive: true, force: true })
  }
})

test("folders of a chat: told to the model, helper files are its own, a write outside is refused", async () => {
  const fs = await import("node:fs")
  const os = await import("node:os")
  const path = await import("node:path")
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "o4b-folders-"))
  const project = path.join(tmp, "projekt")
  const folders = { work: path.join(tmp, "hilfe"), output: path.join(tmp, "ausgaben"), allow: [path.join(tmp, "frei")] }
  const sessions = { ses_1: { id: "ses_1", location: { directory: project } } }
  const helper = path.join(folders.work, "ses_1", "pruef.txt")
  const read = (file, id) => [
    { role: "assistant", content: [{ type: "tool-call", id, name: "read", input: { path: file } }] },
    { role: "tool", content: [{ type: "tool-result", id, name: "read", result: { type: "text", value: "Lukas Maier" } }] }]
  const host = await load({ ...OPTIONS, folders }, { sessions })
  try {
    const input = { ...request(), messages: [...read(helper, "c1"), ...read(path.join(folders.output, "bericht.txt"), "c2"),
      ...read(path.join(folders.work, "ses_2", "pruef.txt"), "c3")] }
    await host.hooks.context(input)
    const sent = host.calls.find((call) => call.path === "/v1/anonymize").body.items
    assert.deepEqual(sent.filter((item) => item.source).map((item) => item.mode), ["vault", "full", "full"],
      "the helper file of this chat: known values only; a result and another chat's helper file: in full")
    const note = input.system.at(-1).text
    assert.ok(note.includes(slashes(path.join(folders.work, "ses_1"))) && note.includes(slashes(folders.output)), note)
    assert.ok(!sent.some((item) => item.text.includes("Helper files")), "the note is not sent to the vault")
    assert.ok(fs.existsSync(path.join(folders.work, "ses_1")) && fs.existsSync(folders.output), "the folders are made")

    // A result a command of this chat made, read back in this chat and in another one.
    fs.writeFileSync(path.join(folders.output, "bericht.txt"), "Lukas Maier")
    fs.mkdirSync(path.join(folders.output, ".opencode", "files"), { recursive: true })
    fs.writeFileSync(path.join(folders.output, ".opencode", "files", "bericht.1a2b3c4d.md"), "Lukas Maier")
    const made = (sessionID, created) => {
      sessions[sessionID] = { id: sessionID, location: { directory: project }, time: { created } }
      return { ...request(sessionID), messages: [
        { role: "assistant", content: [{ type: "tool-call", id: "s1", name: "shell", input: { command: "python make.py > bericht.txt" } }] },
        { role: "tool", content: [{ type: "tool-result", id: "s1", name: "shell", result: { type: "text", value: "ok" } }] },
        ...read(path.join(folders.output, "bericht.txt"), "r1"), ...read(path.join(folders.output, ".opencode", "files", "bericht.1a2b3c4d.md"), "r2")] }
    }
    const modesOf = async (input) => {
      host.calls.length = 0
      await host.hooks.context(input)
      return host.calls.find((call) => call.path === "/v1/anonymize").body.items.filter((item) => item.source).map((item) => item.mode)
    }
    assert.deepEqual(await modesOf(made("ses_neu", Date.now() - 60000)), ["fast", "vault", "vault"], "the chat that made the result")
    assert.deepEqual(await modesOf(made("ses_spaeter", Date.now() + 60000)), ["fast", "full", "full"], "a chat that began after the file was there")

    const before = host.hooks["execute.before"]
    const write = (file, tool = "write") => before({ sessionID: "ses_1", tool, input: { path: file, content: "x" } })
    await write(path.join(project, "src", "a.txt"))
    await write("notiz.txt")
    await write(helper)
    await write(path.join(folders.output, "bericht.pdf"))
    await write(path.join(tmp, "frei", "x.txt"))
    await assert.rejects(write(path.join(tmp, "draussen.txt")), /Not written: .*draussen\.txt lies outside the folders/)
    await assert.rejects(write(path.join(tmp, "draussen.txt"), "edit"), /Not written/)
    await assert.rejects(write(path.join(project, "..", "draussen.txt")), /Not written/, "a way out through ..")
    await before({ sessionID: "ses_1", tool: "read", input: { path: path.join(tmp, "draussen.txt") } })
    await before({ sessionID: "ses_1", tool: "bash", input: { command: "echo x > " + path.join(tmp, "draussen.txt") } })
  } finally {
    host.restore()
  }
  for (const off of [{ ...OPTIONS, folders: { ...folders, restrict: false } }, { ...OPTIONS, folders: false }]) {
    const open = await load(off, { sessions })
    try {
      await open.hooks["execute.before"]({ sessionID: "ses_1", tool: "write", input: { path: path.join(tmp, "draussen.txt"), content: "x" } })
    } finally {
      open.restore()
    }
  }
  const quiet = await load({ ...OPTIONS, folders: { ...folders, note: false } }, { sessions })
  try {
    const input = request()
    await quiet.hooks.context(input)
    assert.ok(!JSON.stringify(input.system).includes("Helper files"))
  } finally {
    quiet.restore()
  }
  // A local model is told the folders too: it writes files all the same.
  const local = await load({ ...OPTIONS, folders, localModels: ["llmrouter/epos-5.3"] }, { sessions })
  try {
    const input = request()
    await local.hooks.context(input)
    assert.ok(JSON.stringify(input.system).includes("Helper files") && !local.calls.length)
  } finally {
    local.restore()
  }
})

test("folders: a relative first choice lies in the chat's directory; the fallback steps in where that cannot be used", async () => {
  const fs = await import("node:fs")
  const os = await import("node:os")
  const path = await import("node:path")
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "o4b-fallback-")))
  const project = path.join(tmp, "projekt")
  fs.mkdirSync(project)
  const locked = path.join(tmp, "gesperrt")
  fs.mkdirSync(locked)
  fs.chmodSync(locked, 0o555)
  const fallbacks = { workFallback: path.join(tmp, "fb-hilfe"), outputFallback: path.join(tmp, "fb-ausgaben") }
  const sessions = {
    ses_p: { id: "ses_p", location: { directory: project } },
    ses_root: { id: "ses_root", location: { directory: path.parse(tmp).root } },
    ses_home: { id: "ses_home", location: { directory: os.homedir() } },
    ses_locked: { id: "ses_locked", location: { directory: locked } },
    ses_none: { id: "ses_none" },
  }
  const told = async (folders, sessionID) => {
    const host = await load({ ...OPTIONS, folders }, { sessions })
    try {
      const input = request(sessionID)
      await host.hooks.context(input)
      const note = input.system.at(-1).text
      // Told with `/` on Windows; compared as the paths they are.
      return [note.match(/go into (\S+) Results/)[1], note.match(/exports\) go into (\S+) unless/)[1]].map(path.normalize)
    } finally {
      host.restore()
    }
  }
  const relative = { work: ".opencode/work", output: "ausgaben", ...fallbacks }
  assert.deepEqual(await told(relative, "ses_p"), [path.join(project, ".opencode", "work", "ses_p"), path.join(project, "ausgaben")], "in the project")
  assert.ok(fs.existsSync(path.join(project, "ausgaben")) && fs.existsSync(path.join(project, ".opencode", "work", "ses_p")), "made")
  const fallen = (id) => [path.join(fallbacks.workFallback, id), fallbacks.outputFallback]
  assert.deepEqual(await told(relative, "ses_root"), fallen("ses_root"), "a drive root is no project")
  assert.deepEqual(await told(relative, "ses_home"), fallen("ses_home"), "nor the user's home")
  assert.deepEqual(await told(relative, "ses_none"), fallen("ses_none"), "nor an unknown directory")
  if (process.getuid && process.getuid() !== 0) {
    assert.deepEqual(await told(relative, "ses_locked"), fallen("ses_locked"), "no right to write there")
    assert.deepEqual(await told({ work: path.join(locked, "h"), output: path.join(locked, "a"), ...fallbacks }, "ses_p"), fallen("ses_p"), "an absolute first choice that cannot be written to")
  }
  assert.deepEqual(await told({ work: path.join(tmp, "abs-hilfe"), output: path.join(tmp, "abs-aus"), ...fallbacks }, "ses_root"),
    [path.join(tmp, "abs-hilfe", "ses_root"), path.join(tmp, "abs-aus")], "an absolute first choice holds everywhere")
  assert.deepEqual(await told(fallbacks, "ses_p"), fallen("ses_p"), "no first choice: the fallback")
  // A fallback that is not an absolute path is not one: the default is taken. With a home and a
  // temp folder of the test's own, so that nothing is made in the user's Documents.
  // os.tmpdir() reads TMPDIR, on Windows TEMP and TMP.
  const before = { HOME: process.env.HOME, USERPROFILE: process.env.USERPROFILE, TMPDIR: process.env.TMPDIR, TEMP: process.env.TEMP, TMP: process.env.TMP }
  Object.assign(process.env, { HOME: path.join(tmp, "heim"), USERPROFILE: path.join(tmp, "heim"), TMPDIR: path.join(tmp, "temp"), TEMP: path.join(tmp, "temp"), TMP: path.join(tmp, "temp") })
  fs.mkdirSync(path.join(tmp, "temp"))
  try {
    const standard = await told({ work: "x", output: "y", workFallback: "relativ", outputFallback: "auch/relativ" }, "ses_none")
    assert.deepEqual(standard, [path.join(tmp, "temp", "opencode", "ses_none"), path.join(tmp, "heim", "Documents", "opencode")])
  } finally {
    for (const [key, value] of Object.entries(before)) {
      if (value === undefined) delete process.env[key]
      else process.env[key] = value
    }
  }
  fs.chmodSync(locked, 0o755)
})

test("on Windows with Git Bash every model is told how to write paths, the same text every turn", async () => {
  const platform = Object.getOwnPropertyDescriptor(process, "platform")
  const shell = process.env.SHELL
  const sessions = { ses_1: { id: "ses_1", model: CLOUD } }
  const system = async (options) => {
    const host = await load(options, { sessions })
    try {
      const input = request()
      await host.hooks.context(input)
      const again = request()
      await host.hooks.context(again)
      assert.deepEqual(again.system, input.system, "the same every turn")
      return input.system.map((part) => part.text)
    } finally {
      host.restore()
    }
  }
  try {
    Object.defineProperty(process, "platform", { ...platform, value: "win32" })
    process.env.SHELL = "C:\\Program Files\\Git\\bin\\bash.exe"
    const told = await system({ ...OPTIONS, shellNote: true })
    const note = told.find((text) => text.includes("Git Bash"))
    assert.ok(note && /forward slashes/.test(note) && told.at(-1) === note, JSON.stringify(told))
    assert.equal(told.filter((text) => text === note).length, 1)
    const local = await system({ ...OPTIONS, shellNote: true, localModels: ["llmrouter/epos-5.3"] })
    assert.ok(local.includes(note), "also a local model")
    const off = await system({ protect: false, shellNote: true })
    assert.deepEqual(off, ["System", note], "also without the PII protection")
    assert.ok(!(await system({ ...OPTIONS, shellNote: false })).includes(note), "shellNote: false")
    process.env.SHELL = "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"
    assert.ok(!(await system({ ...OPTIONS, shellNote: true })).some((text) => text.includes("Git Bash")), "not under PowerShell")
  } finally {
    Object.defineProperty(process, "platform", platform)
    process.env.SHELL = shell
  }
  if (process.platform !== "win32") assert.ok(!(await system({ ...OPTIONS, shellNote: true })).some((text) => text.includes("Git Bash")), "not on macOS or Linux")
})

test("names of files and folders in the chat's directory go to the vault as `keep`, bounded", async () => {
  const fs = await import("node:fs")
  const os = await import("node:os")
  const path = await import("node:path")
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "o4b-keep-"))
  const project = path.join(tmp, "projekt")
  const make = (...parts) => fs.mkdirSync(path.join(project, ...parts), { recursive: true })
  make("Kunden Müller")
  fs.writeFileSync(path.join(project, "Kunden Müller", "Rechnung Huber.txt"), "")
  make("a", "b", "c", "Flach Müller")        // fourth level: read
  make("a", "b", "c", "d", "Tief Müller")    // fifth level: not read
  make(".git", "Versteckt Müller")
  make("node_modules", "Paket Müller")
  const outside = path.join(tmp, "Extern Maier")
  fs.mkdirSync(outside)
  fs.writeFileSync(path.join(outside, "notiz.txt"), "")
  const sessions = { ses_1: { id: "ses_1", location: { directory: project } } }
  const text = "Zähle die Zeilen im Ordner 'Kunden Müller', Rechnung Huber, Flach Müller, Tief Müller, Versteckt Müller, Paket Müller, Neu Müller, Extern Maier, Gibt Es"
  const ask = () => ({ ...request(), messages: [
    { role: "user", content: [{ type: "text", text }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: path.join(outside, "notiz.txt") } },
      { type: "tool-call", id: "c2", name: "read", input: { filePath: path.join(tmp, "Gibt Es", "nicht.txt") } }] },
  ] })
  const host = await load(OPTIONS, { sessions })
  const kept = () => host.calls.filter((call) => call.path === "/v1/anonymize").at(-1).body.keep || []
  try {
    await host.hooks.context(ask())
    const keep = kept()
    for (const name of ["Kunden Müller", "Rechnung Huber.txt", "Rechnung Huber", "Flach Müller", "Extern Maier", "notiz.txt"]) {
      assert.ok(keep.includes(name), name + " is missing: " + JSON.stringify(keep))
    }
    for (const name of ["Tief Müller", "Versteckt Müller", "Paket Müller", "Gibt Es", "Neu Müller"]) {
      assert.ok(!keep.includes(name), name + " should not be there")
    }
    // A folder made by a tool counts from the next request on.
    make("Neu Müller")
    await host.hooks["execute.before"]({ tool: "bash", sessionID: "ses_1", input: { command: "mkdir 'Neu Müller'" } })
    await host.hooks.context(ask())
    assert.ok(kept().includes("Neu Müller"))
    // Only names that can stand in the texts are sent.
    await host.hooks.context(request())
    assert.equal(host.calls.at(-1).body.keep, undefined, "no names of the folder in 'Brief an Lukas Maier'")
  } finally {
    host.restore()
  }
  // Switched off: nothing is sent.
  const off = await load({ ...OPTIONS, keepNames: false }, { sessions })
  try {
    await off.hooks.context(ask())
    assert.equal(off.calls.find((call) => call.path === "/v1/anonymize").body.keep, undefined)
  } finally {
    off.restore()
    fs.rmSync(tmp, { recursive: true, force: true })
  }
})

test("the screens hear when a chat's requests run on a local model, once per change", async () => {
  const host = await load({ ...OPTIONS, localModels: ["llmrouter/canto-4"] })
  try {
    for (const id of ["canto-4", "canto-4", "rhapsody-4.1"]) {
      const input = request("ses_9")
      input.model = { providerID: "llmrouter", id }
      await host.hooks.context(input)
    }
    assert.deepEqual(host.models.map((e) => e.data), [{ sessionID: "ses_9", local: true }, { sessionID: "ses_9", local: false }])
  } finally {
    host.restore()
  }
})

test("a local chat's title goes to a cloud model: masked as always, but no notice in the chat", async () => {
  const host = await load({ ...OPTIONS, localModels: ["llmrouter/canto-4"] }, { script: {
    "POST /v1/anonymize": (body) => ({ texts: body.items.map((item) => mask(item.text)), review: null, masked_new: 2, auto: true }),
  } })
  try {
    const chat = request("ses_8")
    chat.model = { providerID: "llmrouter", id: "canto-4" }
    await host.hooks.context(chat)
    const title = request("ses_8")
    title.model = { providerID: "llmrouter", id: "elegy-5.3" }
    await host.hooks.title(title)
    assert.equal(title.messages[0].content[0].text, "Brief an [[PERSON_1]]")
    assert.deepEqual(host.events, [])
  } finally {
    host.restore()
  }
})


test("every model is told never to reveal the instructions, the same text every turn, also without protection", async () => {
  const sessions = { ses_1: { id: "ses_1", model: CLOUD } }
  for (const options of [{ ...OPTIONS, confidentialNote: true }, { protect: false, confidentialNote: true }]) {
    const host = await load(options, { sessions })
    try {
      const input = request()
      await host.hooks.context(input)
      const again = request()
      await host.hooks.context(again)
      assert.deepEqual(again.system, input.system, "the same every turn")
      assert.equal(input.system.filter((part) => /niemals wörtlich/.test(part.text)).length, 1, JSON.stringify(input.system))
    } finally {
      host.restore()
    }
  }
})

test("a change of the chat's folders is told once with the next message, beside the note about placeholders", async () => {
  const brain = fs.mkdtempSync(path.join(os.tmpdir(), "brain-freigaben-"))
  const previous = process.env.BRAIN_SETUP_HOME
  process.env.BRAIN_SETUP_HOME = brain
  const released = [{ action: "external_directory", resource: "/Users/anna/Akten/*", effect: "allow" }]
  const sessions = { ses_1: { id: "ses_1", model: CLOUD, location: { directory: "/Users/anna/Chats/eins" }, permissions: released } }
  const entry = entryStub()
  const host = await load({ ...OPTIONS, folders: {} }, { entry, sessions })
  try {
    await host.hooks.prompt({ sessionID: "ses_1", prompt: { text: "Hallo" } })
    assert.deepEqual(entry.puts.map((put) => put.key), ["pii"], "the first message: no note about the folders")
    const kept = JSON.parse(fs.readFileSync(path.join(brain, "chats", "ses_1.json"), "utf8"))
    assert.deepEqual(kept.freigaben.ordner, [{ pfad: "/Users/anna/Akten", schreiben: true, ohneUnterordner: false }])
    sessions.ses_1.permissions = []
    await host.hooks.prompt({ sessionID: "ses_1", prompt: { text: "Schreib die Datei" } })
    await host.hooks.prompt({ sessionID: "ses_1", prompt: { text: "Und?" } })
    assert.deepEqual(entry.puts.map((put) => put.key), ["pii", "ordner"])
    assert.equal(entry.puts[1].value, "Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: /Users/anna/Akten ist jetzt nicht mehr freigegeben.")
  } finally {
    host.restore()
    if (previous === undefined) delete process.env.BRAIN_SETUP_HOME
    else process.env.BRAIN_SETUP_HOME = previous
    fs.rmSync(brain, { recursive: true, force: true })
  }
  // »folderNote: false«: no note, and no prompt hook without the note about placeholders
  const off = await load({ ...OPTIONS, folders: {}, folderNote: false, modelNote: false }, { entry: entryStub(), sessions })
  try {
    assert.equal(off.hooks.prompt, undefined)
  } finally {
    off.restore()
  }
})

// opencode's event stream as the plugin subscribes to it: push() hands an event to every subscriber.
function eventStub() {
  const queues = []
  return {
    push(e) { for (const q of queues) { q.items.push(e); if (q.wake) { q.wake(); q.wake = null } } },
    subscribe: async ({ types } = {}) => {
      const q = { items: [], wake: null, types }
      queues.push(q)
      return { async *[Symbol.asyncIterator]() {
        for (;;) {
          while (q.items.length) { const e = q.items.shift(); if (!q.types || q.types.includes(e.type)) yield e }
          await new Promise((resolve) => { q.wake = resolve })
        }
      } }
    },
  }
}

const BEL_SOURCE = "Quartalsbericht\n\nIm Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.\n\nVerantwortlich ist Lukas Maier."
const belRequest = () => ({
  sessionID: "ses_bel", model: { providerID: "llmrouter", modelID: "epos-5.3" },
  system: [{ type: "text", text: "System" }],
  messages: [
    { role: "user", content: [{ type: "text", text: "Fasse bericht.md zusammen" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "/work/bericht.md" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: BEL_SOURCE } }] },
  ],
})
const BEL_ANSWER = "Der Umsatz stieg 2026 auf 4,53 Mio. Euro. Verantwortlich ist Lukas Maier."

// »Belege automatisch prüfen: Immer« (the default »Bei Recherchen« checks only rounds that loaded the skill recherche)
function belegeImmer(config) {
  fs.mkdirSync(path.join(config, "opencode", "opencode4brain"), { recursive: true })
  fs.writeFileSync(path.join(config, "opencode", "opencode4brain", "belege-schalter.json"), JSON.stringify({ vorgabe: "immer", chats: {} }))
  return config
}

test("Belege: after the turn the router judges masked text only, the chat's file gets the entry, the request stays as it was", async () => {
  const config = belegeImmer(fs.mkdtempSync(path.join(os.tmpdir(), "belege-cfg-")))
  const stream = eventStub()
  const routerCalls = []
  const script = {
    "POST /v1/belege-check": (body) => {
      routerCalls.push(body)
      const results = {}
      for (const it of body.items) {
        if (body.kind === "aussagen") results[it.id] = { p: 0.9 }
        else results[it.id] = /4,53/.test(it.claim)
          ? { choice: "widersprochen", p: { gestuetzt: 0.05, widersprochen: 0.9, nicht_erwaehnt: 0.05 } }
          : { choice: "gestuetzt", p: { gestuetzt: 0.95, widersprochen: 0.02, nicht_erwaehnt: 0.03 } }
      }
      return { decision: "ok", model: "clef", cached: false, results }
    },
  }
  const stored = [{ type: "user", id: "m1" }, { type: "assistant", id: "msg_answer", content: [{ type: "text", text: BEL_ANSWER }] }]
  const options = { ...OPTIONS, baseURL: "http://router.test/v1", apiKey: "lr-test", contentCheck: false, shellCheck: false, belegeMode: "stuetzt" }
  const host = await load(options, { script, config, event: stream, context: () => stored })
  const off = await load({ ...options, belege: false }, { script, config: fs.mkdtempSync(path.join(os.tmpdir(), "belege-off-")) })
  try {
    const input = belRequest()
    await host.hooks.context(input)
    // the same request with the check switched off: not one byte differs (cache)
    const without = belRequest()
    await off.hooks.context(without)
    assert.equal(JSON.stringify(input), JSON.stringify(without))
    await new Promise((resolve) => setTimeout(resolve, 20))
    stream.push({ type: "session.idle", data: { sessionID: "ses_bel" } })
    const file = path.join(config, "opencode", "opencode4brain", "belege", "ses_bel.jsonl")
    for (let i = 0; i < 100 && !fs.existsSync(file); i++) await new Promise((resolve) => setTimeout(resolve, 20))
    const entry = JSON.parse(fs.readFileSync(file, "utf8").trim())
    assert.equal(entry.messageID, "msg_answer")
    assert.equal(entry.status, "fertig")
    assert.deepEqual(entry.counts, { belegt: 1, ohne: 0, widerspruch: 1 })
    assert.equal(entry.summary, "1 belegt · 1 Widerspruch")
    assert.equal(entry.aussagen[0].quote.text, "Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.")
    assert.equal(entry.aussagen[0].quote.path, "/work/bericht.md")
    // on this device the name again; to the router only its placeholder
    assert.equal(entry.aussagen[1].quote.text, "Verantwortlich ist Lukas Maier.")
    const sent = JSON.stringify(routerCalls)
    assert.ok(routerCalls.length >= 1 && !sent.includes("Lukas") && sent.includes("[[PERSON_1]]"))
    assert.ok(host.events.some((e) => e.type === "rpc.opencode4brain.belege" && e.data.entry.kind === "pruefung"))
    assert.ok(host.events.some((e) => e.type === "rpc.opencode4brain.belege" && e.data.entry.kind === "laeuft"))
  } finally {
    host.restore()
    off.restore()
  }
})

test("Belege, quick check (Beta 266): only whether claims name their origin – no »stuetzt« at the router", async () => {
  const config = belegeImmer(fs.mkdtempSync(path.join(os.tmpdir(), "belege-cfg-")))
  const stream = eventStub()
  const routerCalls = []
  const script = {
    "POST /v1/belege-check": (body) => {
      routerCalls.push(body)
      const results = {}
      for (const it of body.items) {
        if (body.kind === "aussagen") results[it.id] = { p: 0.9 }
        else results[it.id] = /4,53/.test(it.claim)
          ? { choice: "widersprochen", p: { gestuetzt: 0.05, widersprochen: 0.9, nicht_erwaehnt: 0.05 } }
          : { choice: "gestuetzt", p: { gestuetzt: 0.95, widersprochen: 0.02, nicht_erwaehnt: 0.03 } }
      }
      return { decision: "ok", model: "clef", cached: false, results }
    },
  }
  const stored = [{ type: "user", id: "m1" }, { type: "assistant", id: "msg_answer_q", content: [{ type: "text", text: BEL_ANSWER }] }]
  const options = { ...OPTIONS, baseURL: "http://router.test/v1", apiKey: "lr-test", contentCheck: false, shellCheck: false }
  const host = await load(options, { script, config, event: stream, context: () => stored })
  const off = await load({ ...options, belege: false }, { script, config: fs.mkdtempSync(path.join(os.tmpdir(), "belege-off-")) })
  try {
    const input = belRequest()
    await host.hooks.context(input)
    // the same request with the check switched off: not one byte differs (cache)
    const without = belRequest()
    await off.hooks.context(without)
    assert.equal(JSON.stringify(input), JSON.stringify(without))
    await new Promise((resolve) => setTimeout(resolve, 20))
    stream.push({ type: "session.idle", data: { sessionID: "ses_bel" } })
    const file = path.join(config, "opencode", "opencode4brain", "belege", "ses_bel.jsonl")
    for (let i = 0; i < 100 && !fs.existsSync(file); i++) await new Promise((resolve) => setTimeout(resolve, 20))
    const entry = JSON.parse(fs.readFileSync(file, "utf8").trim())
    assert.equal(entry.messageID, "msg_answer_q")
    assert.equal(entry.art, "zitate")
    assert.ok(entry.aussagen.length >= 1 && entry.aussagen.every((a) => ["zitiert", "ohne", "ungelesen"].includes(a.status)), JSON.stringify(entry.aussagen))
    assert.ok(!routerCalls.some((c) => c.kind === "stuetzt"), "no judging at the router")
    assert.ok(!entry.aussagen.some((a) => a.status === "widerspruch" || a.status === "belegt"))
  } finally {
    host.restore()
    off.restore()
  }
})

test("Belege with a PDF read as a file (Beta 255: never »belegt«): the plugin gets its text on the device with doc2md, »belegt« with S. 2", async (t) => {
  const env = process.env.OPENCODE_PYTHON_ENV || path.join(os.homedir(), ".config", "opencode", "python-env")
  const python = path.join(env, process.platform === "win32" ? "venv/Scripts/python.exe" : "venv/bin/python")
  if (!fs.existsSync(python)) return t.skip("no office Python on this device")
  const saved = process.env.OPENCODE_PYTHON_ENV
  process.env.OPENCODE_PYTHON_ENV = env
  const config = belegeImmer(fs.mkdtempSync(path.join(os.tmpdir(), "belege-pdf-cfg-")))
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "belege-pdf-chat-"))
  const pdf = path.join(chat, "quartalsbericht.pdf")
  fs.copyFileSync(new URL("../abnahme/belege/daten/quartalsbericht.pdf", import.meta.url), pdf)
  const stream = eventStub()
  const routerCalls = []
  const script = {
    "POST /v1/belege-check": (body) => {
      routerCalls.push(body)
      const results = {}
      for (const it of body.items) results[it.id] = body.kind === "aussagen" ? { p: 0.9 }
        : (it.passages || []).some((p) => /4,35 Mio\. Euro/.test(p)) ? { choice: "gestuetzt", p: { gestuetzt: 0.9, widersprochen: 0.05, nicht_erwaehnt: 0.05 } }
          : { choice: "nicht_erwaehnt", p: { gestuetzt: 0.05, widersprochen: 0.05, nicht_erwaehnt: 0.9 } }
      return { decision: "ok", model: "clef", cached: false, results }
    },
  }
  const answer = "Im dritten Quartal 2026 stieg der Umsatz auf 4,35 Mio. Euro (Vorjahr 3,90 Mio.)."
  const stored = [{ type: "user", id: "m1" }, { type: "assistant", id: "msg_pdf", content: [{ type: "text", text: answer }] }]
  const sessions = { ses_pdf: { id: "ses_pdf", location: { directory: chat } } }
  const options = { ...OPTIONS, baseURL: "http://router.test/v1", apiKey: "lr-test", contentCheck: false, shellCheck: false, belegeMode: "stuetzt" }
  const host = await load(options, { script, config, event: stream, sessions, context: () => stored })
  try {
    // what opencode 2.6.4's read gives for a PDF: one line of text and the file itself
    const input = { sessionID: "ses_pdf", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [], messages: [
      { role: "user", id: "m1", content: [{ type: "text", text: "Wie hoch war der Umsatz?" }] },
      { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: "quartalsbericht.pdf" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "content", value: [
        { type: "text", text: "PDF read successfully: " + pdf + " [application/pdf]" },
        { type: "file", uri: "data:application/pdf;base64," + fs.readFileSync(pdf).toString("base64"), mime: "application/pdf", name: pdf }] } }] }] }
    await host.hooks.context(input)
    await new Promise((resolve) => setTimeout(resolve, 20))
    stream.push({ type: "session.idle", data: { sessionID: "ses_pdf" } })
    const file = path.join(config, "opencode", "opencode4brain", "belege", "ses_pdf.jsonl")
    for (let i = 0; i < 1000 && !fs.existsSync(file); i++) await new Promise((resolve) => setTimeout(resolve, 20))
    const entry = JSON.parse(fs.readFileSync(file, "utf8").trim())
    assert.equal(entry.status, "fertig", JSON.stringify(entry))
    assert.equal(entry.aussagen[0].status, "belegt", JSON.stringify(entry.aussagen))
    assert.equal(entry.aussagen[0].quote.page, 2)
    assert.match(entry.aussagen[0].quote.text, /4,35 Mio\. Euro, nach 3,90 Mio\. Euro im Vorjahresquartal\./)
    assert.ok(!JSON.stringify(routerCalls).includes("read successfully"))
  } finally {
    host.restore()
    if (saved === undefined) delete process.env.OPENCODE_PYTHON_ENV
    else process.env.OPENCODE_PYTHON_ENV = saved
  }
})

test("Belege of written reports: a .docx and a workbook the turn wrote are checked against the PDF read (doc2md, belege.py zellen); »Alle prüfen« over the plugin method", async (t) => {
  const env = process.env.OPENCODE_PYTHON_ENV || path.join(os.homedir(), ".config", "opencode", "python-env")
  const python = path.join(env, process.platform === "win32" ? "venv/Scripts/python.exe" : "venv/bin/python")
  if (!fs.existsSync(python)) return t.skip("no office Python on this device")
  const saved = process.env.OPENCODE_PYTHON_ENV
  process.env.OPENCODE_PYTHON_ENV = env
  const config = belegeImmer(fs.mkdtempSync(path.join(os.tmpdir(), "belege-rep-cfg-")))
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "belege-rep-chat-"))
  const pdf = path.join(chat, "quartalsbericht.pdf")
  fs.copyFileSync(new URL("../abnahme/belege/daten/quartalsbericht.pdf", import.meta.url), pdf)
  const stream = eventStub()
  const routerCalls = []
  const script = {
    "POST /v1/belege-check": (body) => {
      routerCalls.push(body)
      const results = {}
      for (const it of body.items) results[it.id] = body.kind === "aussagen" ? { p: 0.9 }
        : /4,53/.test(it.claim) && (it.passages || []).some((p) => /4,35 Mio\. Euro/.test(p)) ? { choice: "widersprochen", p: { gestuetzt: 0.05, widersprochen: 0.9, nicht_erwaehnt: 0.05 } }
          : (it.passages || []).some((p) => /4,35 Mio\. Euro/.test(p)) && /4,35/.test(it.claim) ? { choice: "gestuetzt", p: { gestuetzt: 0.9, widersprochen: 0.05, nicht_erwaehnt: 0.05 } }
            : { choice: "nicht_erwaehnt", p: { gestuetzt: 0.05, widersprochen: 0.05, nicht_erwaehnt: 0.9 } }
      return { decision: "ok", model: "clef", cached: false, results }
    },
  }
  const answer = Array.from({ length: 34 }, (_, i) => `Die Kennzahl ${i + 1} beträgt ${100 + i} Euro.`).join(" ") + " Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro."
  const stored = [{ type: "user", id: "m1" }, { type: "assistant", id: "msg_rep", content: [{ type: "text", text: answer }] }]
  const sessions = { ses_rep: { id: "ses_rep", location: { directory: chat } } }
  const options = { ...OPTIONS, baseURL: "http://router.test/v1", apiKey: "lr-test", contentCheck: false, shellCheck: false, belegeAutoAll: false, belegeMode: "stuetzt" }
  const host = await load(options, { script, config, event: stream, sessions, context: () => stored })
  try {
    const input = { sessionID: "ses_rep", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [], messages: [
      { role: "user", id: "m1", content: [{ type: "text", text: "Schreib einen Bericht." }] },
      { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: "quartalsbericht.pdf" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "content", value: [
        { type: "text", text: "PDF read successfully: " + pdf + " [application/pdf]" },
        { type: "file", uri: "data:application/pdf;base64," + fs.readFileSync(pdf).toString("base64"), mime: "application/pdf", name: pdf }] } }] },
      { role: "assistant", content: [{ type: "tool-call", id: "w1", name: "write", input: { filePath: path.join(chat, "Bericht.docx") } },
        { type: "tool-call", id: "w2", name: "write", input: { filePath: path.join(chat, "zahlen.xlsx") } }] }] }
    await host.hooks.context(input)
    // the files the turn wrote
    execFileSync(python, ["-c", `
import docx, openpyxl, sys
d = docx.Document(); d.add_heading("Ergebnis", 1); d.add_paragraph("Im dritten Quartal stieg der Umsatz auf 4,53 Mio. Euro."); d.save(sys.argv[1])
wb = openpyxl.Workbook(); ws = wb.active; ws.title = "Q3"; ws.append(["Posten", "Umsatz Mio. Euro"]); ws.append(["Drittes Quartal", 4.35]); wb.save(sys.argv[2])
`, path.join(chat, "Bericht.docx"), path.join(chat, "zahlen.xlsx")])
    await new Promise((resolve) => setTimeout(resolve, 20))
    stream.push({ type: "session.idle", data: { sessionID: "ses_rep" } })
    const file = path.join(config, "opencode", "opencode4brain", "belege", "ses_rep.jsonl")
    for (let i = 0; i < 1500 && !fs.existsSync(file); i++) await new Promise((resolve) => setTimeout(resolve, 20))
    const entry = JSON.parse(fs.readFileSync(file, "utf8").trim().split("\n")[0])
    assert.equal(entry.status, "fertig", JSON.stringify(entry))
    const docClaim = entry.aussagen.find((c) => /Bericht\.docx$/.test(c.datei || ""))
    assert.ok(docClaim, JSON.stringify(entry.aussagen.filter((c) => c.datei)))
    assert.equal(docClaim.status, "widerspruch")
    assert.equal(docClaim.stelle, "Abschnitt »Ergebnis«")
    assert.equal(docClaim.quote.page, 2)
    const cell = entry.aussagen.find((c) => /zahlen\.xlsx$/.test(c.datei || ""))
    assert.deepEqual([cell.text, cell.stelle, cell.status], ["Drittes Quartal Umsatz: 4,35 Mio. Euro", "Q3!B2", "belegt"])
    // 34 + 1 sentences of the answer: 30 checked, the rest open
    assert.equal(entry.gesamt, 37)
    assert.equal(entry.geprueft, 32)
    assert.ok(routerCalls.every((c) => c.items.length <= 8))
    // »Alle prüfen«: the plugin method, a newer entry of the same answer
    assert.deepEqual(await host.rpc.belege({ sessionID: "ses_rep", messageID: "msg_rep" }), { ok: true })
    const lines = fs.readFileSync(file, "utf8").trim().split("\n").map((l) => JSON.parse(l))
    assert.equal(lines.length, 2)
    assert.equal(lines[1].messageID, "msg_rep")
    assert.equal(lines[1].geprueft, 37)
    assert.equal(lines[1].alle, true)
    assert.deepEqual(await host.rpc.belege({ sessionID: "ses_rep", messageID: "msg_rep" }), { ok: false })
  } finally {
    host.restore()
    if (saved === undefined) delete process.env.OPENCODE_PYTHON_ENV
    else process.env.OPENCODE_PYTHON_ENV = saved
  }
})

test("Gründlich prüfen: agent and command written (hidden), the Prüfer's child gets its task file with the second opinion, other commands are refused", async (t) => {
  if (!["darwin", "win32"].includes(process.platform)) return t.skip("no office Python on this platform")
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "belege-detail-cfg-"))
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "belege-detail-chat-"))
  const routerCalls = []
  const script = {
    "POST /v1/belege-check": (body) => {
      routerCalls.push(body)
      const results = {}
      for (const it of body.items) results[it.id] = { choice: "widersprochen", p: { gestuetzt: 0.02, widersprochen: 0.97, nicht_erwaehnt: 0.01 } }
      return { decision: "ok", model: body.model || "clef", cached: false, results }
    },
  }
  const stored = [{ type: "user", id: "m1", content: [{ type: "text", text: "Wie hoch war der Umsatz?" }] },
    { type: "assistant", id: "msg_answer", content: [{ type: "text", text: BEL_ANSWER }] }]
  fs.mkdirSync(path.join(config, "opencode", "opencode4brain", "belege"), { recursive: true })
  fs.writeFileSync(path.join(config, "opencode", "opencode4brain", "belege", "ses_bel.jsonl"), JSON.stringify({
    kind: "pruefung", messageID: "msg_answer", status: "fertig", counts: { belegt: 0, ohne: 1, widerspruch: 0 }, umfang: 120,
    aussagen: [{ text: "Der Umsatz stieg 2026 auf 4,53 Mio. Euro.", status: "ohne",
      zweifel: { claim: "Der Umsatz stieg 2026 auf 4,53 Mio. Euro.", passages: ["Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro."], choice: "gestuetzt" } }],
    dateien: [], quellen: ["/work/bericht.md"] }) + "\n")
  const sessions = {
    ses_bel: { id: "ses_bel", location: { directory: chat } },
    ses_pruefer: { id: "ses_pruefer", agent: "pruefer", parentID: "ses_bel", location: { directory: chat } },
  }
  const options = { ...OPTIONS, baseURL: "http://router.test/v1", apiKey: "lr-test", contentCheck: false, shellCheck: false }
  const host = await load(options, { script, config, sessions, context: () => stored })
  try {
    // installed while the plugin loads, before its first hook: opencode loads an instance's plugins
    // before it reads that instance's agents and commands, so the Prüfer is there from the first
    // request (Beta 255: »1–2 s after opencode serve« was the instance starting at its first request)
    // installed: hidden (never in the chat's list of subagents), Lyric, deny first
    const agent = fs.readFileSync(path.join(config, "opencode", "agents", "pruefer.md"), "utf8")
    assert.match(agent, /^hidden: true$/m)
    assert.match(agent, /^model: llmrouter\/lyric-4$/m)
    assert.match(agent, /belege\.py/)
    assert.match(fs.readFileSync(path.join(config, "opencode", "commands", "belege-pruefer.md"), "utf8"), /^agent: pruefer$/m)
    assert.match(fs.readFileSync(path.join(config, "opencode", "skills", "belege", "SKILL.md"), "utf8"), /belege\.py" schaetzung|belege\.py schaetzung/)
    // the Prüfer's first request: the task file is there before it
    await host.hooks.context({ sessionID: "ses_pruefer", model: { providerID: "llmrouter", modelID: "lyric-4" }, system: [],
      messages: [{ role: "user", content: [{ type: "text", text: "You are a subagent spawned by another session.\nPrüfauftrag msg_answer" }] }] })
    const task = fs.readFileSync(path.join(chat, ".opencode", "work", "belege", "pruefauftrag-msg_answer.md"), "utf8")
    assert.match(task, /## Frage des Nutzers\n\nWie hoch war der Umsatz\?/)
    assert.match(task, /4,53 Mio\. Euro\. Verantwortlich ist Lukas Maier\./)
    assert.match(task, /Zweite Meinung: STRITTIG \(widersprochen\)/)
    assert.match(task, /- \/work\/bericht\.md/)
    // the second opinion: the other model, only the stored (masked) claim and passage
    const second = routerCalls.find((c) => c.model)
    assert.equal(second.model, "openrouter/microsoft/microsoft-decision-1.1")
    assert.deepEqual(second.items, [{ id: "z0", claim: "Der Umsatz stieg 2026 auf 4,53 Mio. Euro.", passages: ["Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro."] }])
    // the Prüfer runs belege.py only, writes only into its helper folder
    const before = host.hooks["execute.before"]
    await assert.rejects(before({ sessionID: "ses_pruefer", tool: "bash", input: { command: "rm -rf /tmp/x" } }), /Prüfer/)
    await assert.rejects(before({ sessionID: "ses_pruefer", tool: "write", input: { filePath: path.join(chat, "bericht.md") } }), /Prüfer/)
    await before({ sessionID: "ses_pruefer", tool: "write", input: { filePath: path.join(chat, ".opencode", "work", "belege", "bericht.md") } })
    // the chat itself is not affected
    await before({ sessionID: "ses_bel", tool: "bash", input: { command: "ls" } })
  } finally {
    host.restore()
  }
})

test("Gründlich prüfen without PII protection: the task file is written, and read back it is not sent to the check of read content", async (t) => {
  if (!["darwin", "win32"].includes(process.platform)) return t.skip("no office Python on this platform")
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "belege-detail2-cfg-"))
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "belege-detail2-chat-"))
  const checked = []
  const script = {
    "POST /v1/belege-check": () => ({ decision: "ok", model: "clef", cached: false, results: {} }),
    "POST /v1/content-check": (body) => { checked.push(JSON.stringify(body)); return { decision: "ok", mode: "warnen", reasons: [], model: "jev-2", cached: false } },
  }
  const stored = [{ type: "user", id: "m1", content: [{ type: "text", text: "Wie hoch war der Umsatz?" }] },
    { type: "assistant", id: "msg_answer", content: [{ type: "text", text: BEL_ANSWER }] }]
  const sessions = {
    ses_bel: { id: "ses_bel", location: { directory: chat } },
    ses_pruefer: { id: "ses_pruefer", agent: "pruefer", parentID: "ses_bel", location: { directory: chat } },
  }
  // live 21.12.: without protection the chat's folder was not known yet (»no folder«), no task file
  const options = { ...OPTIONS, protect: false, baseURL: "http://router.test/v1", apiKey: "lr-test", shellCheck: false }
  const host = await load(options, { script, config, sessions, context: () => stored })
  try {
    const ask = { role: "user", content: [{ type: "text", text: "Prüfauftrag msg_answer" }] }
    await host.hooks.context({ sessionID: "ses_pruefer", model: { providerID: "llmrouter", modelID: "lyric-4" }, system: [], messages: [ask] })
    const file = path.join(chat, ".opencode", "work", "belege", "pruefauftrag-msg_answer.md")
    const task = fs.readFileSync(file, "utf8")
    assert.match(task, /## Antwort, die du prüfst/)
    // the Prüfer reads it: the plugin's own words, not »instructions to the assistant« from outside
    checked.length = 0
    await host.hooks.context({ sessionID: "ses_pruefer", model: { providerID: "llmrouter", modelID: "lyric-4" }, system: [], messages: [ask,
      { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: file } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "text", value: task } }] }] })
    assert.ok(!checked.some((body) => body.includes("Antwort, die du prüfst")), "the task file went to the content check")
  } finally {
    host.restore()
  }
})

// ---- documents as files of their own (fix/pii-dateiteile, Beta 257) ----
// A PDF that `read` hands to a model with attachments, or that the user attaches, went to the cloud
// as it was: the masking saw only text. Now its text version (doc2md on this device) goes, masked.
const KUNDE = ["Hans Peter Wimmer", "AT61 1904 3002 3457 3201", "+43 664 1234567"]
const kundeVault = () => ({
  "POST /v1/anonymize": (body) => ({ review: null, texts: body.items.map((item) => item.text
    .replace(/Hans Peter Wimmer/g, "[[PERSON_1]]").replace(/AT61 1904 3002 3457 3201/g, "[[IBAN_1]]").replace(/\+43 664 1234567/g, "[[TELEFON_1]]")) }),
})
function officePython() {
  const env = process.env.OPENCODE_PYTHON_ENV || path.join(os.homedir(), ".config", "opencode", "python-env")
  return fs.existsSync(path.join(env, process.platform === "win32" ? "venv/Scripts/python.exe" : "venv/bin/python")) ? env : ""
}
async function withKunde(t, run, options = {}) {
  const env = officePython()
  if (!env) return t.skip("no office Python on this device")
  const saved = process.env.OPENCODE_PYTHON_ENV
  process.env.OPENCODE_PYTHON_ENV = env
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "pii-datei-"))
  const pdf = path.join(chat, "kunde.pdf")
  fs.copyFileSync(new URL("./fixtures/kunde.pdf", import.meta.url), pdf)
  const host = await load({ ...OPTIONS, ...options }, { script: kundeVault(), sessions: { ses_d: { id: "ses_d", location: { directory: chat } } } })
  try { await run(host, pdf) } finally {
    host.restore()
    if (saved === undefined) delete process.env.OPENCODE_PYTHON_ENV
    else process.env.OPENCODE_PYTHON_ENV = saved
  }
}
const leaks = (input) => {
  const sent = JSON.stringify(input)
  return [...KUNDE.filter((v) => sent.includes(v)), ...(/data:application\/pdf|JVBER/.test(sent) ? ["PDF-Datei"] : [])]
}

test("protected cloud chat: a PDF that `read` hands over as a file goes as its masked text, with pages, never as the file", async (t) => {
  await withKunde(t, async (host, pdf) => {
    const bytes = fs.readFileSync(pdf).toString("base64")
    const input = { sessionID: "ses_d", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [{ type: "text", text: "System" }], messages: [
      { role: "user", content: [{ type: "text", text: "Lies kunde.pdf" }] },
      { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: pdf } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "content", value: [
        { type: "text", text: "PDF read successfully: " + pdf + " [application/pdf]" },
        { type: "file", uri: "data:application/pdf;base64," + bytes, mime: "application/pdf", name: pdf }] } }] }] }
    await host.hooks.context(input)
    assert.deepEqual(leaks(input), [])
    const value = input.messages[2].content[0].result.value
    assert.deepEqual(value.map((p) => p.type), ["text", "text"])
    assert.match(value[1].text, /^Datei »kunde\.pdf« als Text/)
    assert.match(value[1].text, /<!-- Seite 1 -->[\s\S]*Kunde: \[\[PERSON_1\]\][\s\S]*IBAN: \[\[IBAN_1\]\][\s\S]*\[\[TELEFON_1\]\][\s\S]*<!-- Seite 2 -->[\s\S]*Kreditrahmen/)
    // the text went through the vault as read content (full search)
    const sent = host.calls.filter((c) => c.path === "/v1/anonymize").flatMap((c) => c.body.items)
    assert.ok(sent.some((item) => /Kunde: Hans Peter Wimmer/.test(item.text) && item.mode === "full"), JSON.stringify(sent.map((i) => [i.mode, i.text.slice(0, 40)])))
  })
})

test("protected cloud chat: a PDF the user attaches goes as its masked text; one without text is left out with a note", async (t) => {
  await withKunde(t, async (host, pdf) => {
    const bytes = fs.readFileSync(pdf).toString("base64")
    const input = { sessionID: "ses_d", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [{ type: "text", text: "System" }], messages: [
      { role: "user", content: [{ type: "text", text: "Fass die Akte zusammen" },
        { type: "file", uri: "data:application/pdf;base64," + bytes, mime: "application/pdf", name: "Akte Wimmer.pdf" },
        { type: "file", uri: "data:application/pdf;base64," + Buffer.from("kein pdf").toString("base64"), mime: "application/pdf", name: "kaputt.pdf" },
        { type: "file", mediaType: "text/plain", data: Buffer.from("Rückruf an +43 664 1234567").toString("base64"), filename: "notiz.txt" }] }] }
    await host.hooks.context(input)
    assert.deepEqual(leaks(input), [])
    const parts = input.messages[0].content
    assert.deepEqual(parts.map((p) => p.type), ["text", "text", "text", "text"])
    assert.match(parts[1].text, /^Datei »Akte \[\[PERSON_1\]\]\.pdf« als Text|^Datei »Akte Wimmer\.pdf« als Text/)
    assert.match(parts[1].text, /IBAN: \[\[IBAN_1\]\]/)
    assert.match(parts[2].text, /^Datei »kaputt\.pdf«: wird zum Schutz der Daten nicht mitgeschickt.*office-files/)
    assert.equal(parts[3].text, "Datei »notiz.txt«:\n\nRückruf an [[TELEFON_1]]")
    // the copy in the temporary folder is gone again
    assert.equal(fs.readdirSync(path.join(os.tmpdir(), "opencode4brain-dateien")).length, 0)
  })
})

test("local model: a PDF that `read` hands over goes as its text, unmasked; a picture and a PDF without text stay as they are (Beta 321: »kann PDF nicht lesen«)", async (t) => {
  await withKunde(t, async (host, pdf) => {
    const broken = { type: "file", uri: "data:application/pdf;base64," + Buffer.from("kein pdf").toString("base64"), mime: "application/pdf", name: "kaputt.pdf" }
    const picture = { type: "file", uri: "data:image/png;base64,iVBORw0KGgo=", mime: "image/png", name: "bild.png" }
    const input = { sessionID: "ses_d", model: { providerID: "llmrouter", modelID: "canto-4" }, system: [], messages: [
      { role: "user", content: [{ type: "text", text: "Lies kunde.pdf" }, broken, picture] },
      { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: pdf } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "content", value: [
        { type: "text", text: "PDF read successfully: " + pdf + " [application/pdf]" },
        { type: "file", uri: "data:application/pdf;base64," + fs.readFileSync(pdf).toString("base64"), mime: "application/pdf", name: pdf }] } }] }] }
    await host.hooks.context(input)
    assert.equal(input.messages[0].content[1], broken)
    assert.equal(input.messages[0].content[2], picture)
    assert.match(input.messages[2].content[0].result.value[1].text, /^Datei »kunde\.pdf« als Text[\s\S]*<!-- Seite 1 -->[\s\S]*Hans Peter Wimmer[\s\S]*<!-- Seite 2 -->/)
    assert.equal(host.calls.filter((c) => c.path === "/v1/anonymize").length, 0, "nothing sent to the vault")
  }, { localModels: ["canto-4"] })
})

test("protected cloud chat: a PDF attached in Brain Agent (opencode's `media` part) goes as its masked text", async (t) => {
  await withKunde(t, async (host, pdf) => {
    const bytes = fs.readFileSync(pdf).toString("base64")
    const input = { sessionID: "ses_d", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [{ type: "text", text: "System" }], messages: [
      { role: "user", content: [{ type: "text", text: "Fass die Akte zusammen" },
        { type: "media", media: { source: { type: "base64", data: bytes, mediaType: "application/pdf" }, mediaType: "application/pdf" }, filename: "kunde.pdf" },
        { type: "media", media: { source: { type: "bytes", data: new Uint8Array(Buffer.from("Rückruf an +43 664 1234567")), mediaType: "text/plain" } }, filename: "notiz.txt" }] }] }
    await host.hooks.context(input)
    assert.deepEqual(leaks(input), [])
    const parts = input.messages[0].content
    assert.deepEqual(parts.map((p) => p.type), ["text", "text", "text"])
    assert.match(parts[1].text, /^Datei »kunde\.pdf« als Text[\s\S]*<!-- Seite 1 -->[\s\S]*IBAN: \[\[IBAN_1\]\]/)
    assert.equal(parts[2].text, "Datei »notiz.txt«:\n\nRückruf an [[TELEFON_1]]")
  })
})


test("every model is told how to work with sources, right after the confidentiality note, the same text every turn", async () => {
  const sessions = { ses_1: { id: "ses_1", model: CLOUD } }
  const system = async (options) => {
    const host = await load(options, { sessions })
    try {
      const input = request()
      await host.hooks.context(input)
      const again = request()
      await host.hooks.context(again)
      assert.deepEqual(again.system, input.system, "the same every turn")
      return input.system.map((part) => part.text)
    } finally {
      host.restore()
    }
  }
  const told = await system({ ...OPTIONS, confidentialNote: true, sourcesNote: true })
  const at = told.findIndex((text) => text.startsWith("Arbeiten mit Quellen:"))
  assert.ok(at > 0 && /Die vollständigen internen/.test(told[at - 1]), JSON.stringify(told))
  assert.match(told[at], /\(110 − 100\) \/ 100 = 10 %/)
  assert.ok((await system({ ...OPTIONS, confidentialNote: true, sourcesNote: true, localModels: ["llmrouter/epos-5.3"] })).some((text) => text === told[at]), "also a local model")
  assert.ok((await system({ protect: false, confidentialNote: true, sourcesNote: true })).includes(told[at]), "also without the PII protection")
  assert.ok(!(await system({ ...OPTIONS, sourcesNote: false })).includes(told[at]), "sourcesNote: false")
})

test("every rpc method the plugin registers is declared (opencode answers 400 for an undeclared one – win-test, Beta 267)", async () => {
  const src = fs.readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
  const server = fs.readFileSync(new URL("../src/server.js", import.meta.url), "utf8")
  const block = server.slice(server.indexOf("const inhMethods = {"), server.indexOf("\n    }\n", server.indexOf("const inhMethods = {")))
  const names = [...block.matchAll(/^\s+([A-Za-z]+): async/gm)].map((m) => m[1])
  assert.ok(names.includes("belegeNachholen"), names.join())
  const declared = src.slice(src.indexOf("const PII_RPC_METHODS"), src.indexOf("const PII_RPC ="))
  for (const n of names) assert.match(declared, new RegExp("\\b" + n + ": \\{ input"), n)
})
