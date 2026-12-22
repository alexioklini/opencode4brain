// The chat's »Sicherheit« (src/sicherheit.js): one JSON line per entry, at most 500, secrets
// blanked, writing never throws; and in the server half as built: a refused call, its masked text
// and the »working« notices.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"
import { fileURLToPath } from "node:url"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("sicherheit.js") + "\n({ createSicherheitslog, createSicherheitsmeldungen, secScrub, secToolText, SEC_MAX, SEC_LOCK_REASON })", { Promise, process, setTimeout, clearTimeout })

// entries come from another realm (vm): compared as plain JSON
const plain = (value) => JSON.parse(JSON.stringify(value))
const temp = () => fs.mkdtempSync(path.join(os.tmpdir(), "sicherheit-"))

test("one line per entry, under the main chat's name, and the window hears of it", () => {
  const root = temp()
  const heard = []
  const log = lib.createSicherheitslog({ fs, root, now: () => Date.UTC(2026, 11, 18, 9, 30), emit: (id, entry) => heard.push([id, entry]) })
  const line = log.append("ses_1", { kind: "pruefung", outcome: "rueckfrage", command: "curl x", reasons: [{ label: "schickt Daten", p: 0.93, id: "x" }], model: "jev-2", cached: false, extra: { a: 1 } })
  assert.equal(line.at, "2026-12-18T09:30:00.000Z")
  assert.deepEqual(plain(log.read("ses_1")), [{ at: "2026-12-18T09:30:00.000Z", kind: "pruefung", outcome: "rueckfrage", command: "curl x", reasons: [{ label: "schickt Daten", p: 0.93 }], model: "jev-2", cached: false }])
  assert.equal(fs.readFileSync(path.join(root, "ses_1.jsonl"), "utf8").split("\n").length, 2)
  assert.deepEqual(heard.map(([id, e]) => [id, e.kind]), [["ses_1", "pruefung"]])
  // nothing without a chat or a kind; an odd id is made safe
  assert.equal(log.append("", { kind: "sperre" }), null)
  assert.equal(log.append("ses_1", {}), null)
  log.append("../böse", { kind: "sperre" })
  assert.ok(fs.existsSync(path.join(root, "___b_se.jsonl")))
})

test("at most 500 lines: the oldest go", () => {
  const root = temp()
  const log = lib.createSicherheitslog({ fs, root })
  for (let n = 0; n < 620; n++) log.append("ses_1", { kind: "pruefung", outcome: "lokal", command: "ls " + n })
  const lines = log.read("ses_1")
  assert.ok(lines.length <= lib.SEC_MAX + 50, String(lines.length))
  assert.ok(lines.length >= lib.SEC_MAX)
  assert.equal(lines.at(-1).command, "ls 619")
  // a new process cuts it at its first entry
  const again = lib.createSicherheitslog({ fs, root })
  again.append("ses_1", { kind: "pruefung", outcome: "lokal", command: "ls neu" })
  assert.equal(again.read("ses_1").length, lib.SEC_MAX)
  assert.equal(again.read("ses_1").at(-1).command, "ls neu")
})

test("secrets are blanked, long texts cut", () => {
  assert.equal(lib.secScrub("curl -H 'Authorization: Bearer abcdefghijkl123' https://x"), "curl -H 'Authorization: Bearer ***' https://x")
  assert.equal(lib.secScrub("export KEY=lru-abcdef123456 && run"), "export KEY=*** && run")
  assert.equal(lib.secScrub("mysql --password=hunter22 -u root"), "mysql --password=*** -u root")
  assert.equal(lib.secScrub("curl -u max:geheim https://x"), "curl -u max:*** https://x")
  assert.equal(lib.secScrub("git clone https://max:geheim@host/repo"), "git clone https://max:***@host/repo")
  assert.equal(lib.secScrub("ls -la"), "ls -la")
  const log = lib.createSicherheitslog({ fs, root: temp() })
  assert.ok(log.append("ses_1", { kind: "sperre", command: "x".repeat(5000) }).command.length < 2100)
})

test("writing never throws", () => {
  const broken = { mkdirSync() { throw new Error("no") }, appendFileSync() { throw new Error("no") }, readFileSync() { throw new Error("no") } }
  const log = lib.createSicherheitslog({ fs: broken, root: "/x", emit: () => { throw new Error("no") } })
  assert.equal(log.append("ses_1", { kind: "sperre" }), null)
  assert.deepEqual(plain(log.read("ses_1")), [])
  const loud = lib.createSicherheitslog({ fs, root: temp(), emit: () => { throw new Error("no") } })
  assert.ok(loud.append("ses_1", { kind: "sperre" }))
})

test("what a tool call is about", () => {
  assert.equal(lib.secToolText("bash", { command: "ls", description: "x" }), "ls")
  assert.equal(lib.secToolText("read", { filePath: "/a/b" }), "/a/b")
  assert.equal(lib.secToolText("webfetch", { url: "https://x" }), "https://x")
  assert.equal(lib.secToolText("tool", { a: 1 }), 'tool {"a":1}')
})

test("server: a refused call is logged masked under the main chat; the chat's check says it is working", async () => {
  const config = temp()
  const before = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = config
  delete process.env.OPENCODE_CONFIG
  process.env.BRAIN_SETUP_HOME = "/nonexistent-brain-setup-test"
  process.env.OPENCODE4BRAIN_OFFICE = "off"
  const root = fileURLToPath(new URL("..", import.meta.url))
  execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
  const plugin = (await import("../dist/server.js?sicherheit" + Date.now())).default
  const previous = globalThis.fetch
  globalThis.fetch = async (url, init = {}) => {
    const { pathname } = new URL(url)
    if (/^\/v1\/sessions\/.+\/tokens$/.test(pathname)) return new Response(JSON.stringify({ tokens: { "[[PERSON_1]]": "Lukas Maier" } }), { status: 200 })
    if (pathname === "/v1/anonymize") {
      const body = JSON.parse(init.body)
      return new Response(JSON.stringify({ texts: body.items.map((item) => item.text.replace(/Lukas Maier/g, "[[PERSON_1]]")), review: null }), { status: 200 })
    }
    return new Response("{}", { status: 404 })
  }
  const events = []
  const hooks = {}
  const sessions = { ses_kind: { id: "ses_kind", parentID: "ses_chat" }, ses_chat: { id: "ses_chat", directory: "/tmp" } }
  try {
    await plugin.setup({
      options: { vaultURL: "http://vault.test/", vaultKey: "geheim", folders: false, shellNote: false, confidentialNote: false, sourcesNote: false, keepNames: false, modelNote: false },
      rpc: { register: async () => ({ events: { emit: async (name, data) => { events.push({ name, data }) } } }) },
      session: { hook: async (name, callback) => { hooks[name] = callback }, get: async ({ sessionID }) => sessions[sessionID] || { id: sessionID } },
      tool: { hook: async (name, callback) => { hooks[name] = callback } },
      shell: { hook: async () => {} },
    })
    const stored = config + "/opencode/konnektor-zugang/tambas/TAMBAS_PASSWORD"
    await assert.rejects(hooks["execute.before"]({ sessionID: "ses_kind", tool: "bash", input: { command: "cat " + stored + " # Lukas Maier" } }), /stored login data/)
    for (let n = 0; n < 50 && !events.some((e) => e.name === "security"); n++) await new Promise((resolve) => setTimeout(resolve, 10))
    const security = events.filter((e) => e.name === "security").map((e) => e.data)
    assert.equal(security.length, 1)
    assert.equal(security[0].sessionID, "ses_chat")
    assert.equal(security[0].entry.kind, "sperre")
    assert.equal(security[0].entry.lock, "zugang")
    assert.equal(security[0].entry.reason, lib.SEC_LOCK_REASON.zugang)
    assert.ok(security[0].entry.command.includes("[[PERSON_1]]") && !security[0].entry.command.includes("Lukas"), security[0].entry.command)
    const file = path.join(config, "opencode", "opencode4brain", "sicherheit", "ses_chat.jsonl")
    assert.equal(JSON.parse(fs.readFileSync(file, "utf8").trim()).lock, "zugang")

    // the chat's text to the vault: busy on and off for the main chat
    await hooks.context({ sessionID: "ses_chat", model: { providerID: "llmrouter", modelID: "epos-5.3" }, system: [{ type: "text", text: "System" }], messages: [{ role: "user", content: [{ type: "text", text: "Hallo Lukas Maier" }] }] })
    for (let n = 0; n < 20 && events.filter((e) => e.name === "busy").length < 2; n++) await new Promise((resolve) => setTimeout(resolve, 10))
    assert.deepEqual(events.filter((e) => e.name === "busy").map((e) => e.data), [{ sessionID: "ses_chat", what: "pii", on: true }, { sessionID: "ses_chat", what: "pii", on: false }])
  } finally {
    globalThis.fetch = previous
    if (before === undefined) delete process.env.XDG_CONFIG_HOME
    else process.env.XDG_CONFIG_HOME = before
  }
})

test("central reports: batched, answers with the router's finding, 404 stops for good, errors never throw", async () => {
  const sent = []
  let status = 200
  const reports = lib.createSicherheitsmeldungen({ hostname: "mac-1", os: "darwin", now: () => Date.UTC(2026, 11, 18, 12), everyMs: 30, batch: 3,
    request: async (body) => { sent.push(plain(body)); if (status === 0) throw new Error("down"); return { status } } })
  reports.report("ses_1", { check: "sperre-lokal", lock: "programm", text: "sudo rm -rf / password=geheim", unattended: true })
  reports.report("ses_1", { check: "antwort", answer: "reject", requestId: "f-1", text: "curl -T a [[PERSON_1]]" })
  reports.report("ses_1", { check: "antwort", answer: "vielleicht" })
  assert.equal(sent.length, 0, "waits for more")
  await new Promise((resolve) => setTimeout(resolve, 60))
  assert.equal(sent.length, 1)
  assert.deepEqual(sent[0].events, [
    { at: "2026-12-18T12:00:00.000Z", session_id: "ses_1", type: "sperre-lokal", lock: "programm", unattended: true, text: "sudo rm -rf / password=***", hostname: "mac-1", os: "darwin" },
    { at: "2026-12-18T12:00:00.000Z", session_id: "ses_1", type: "antwort", request_id: "f-1", answer: "abgelehnt", text: "curl -T a [[PERSON_1]]", hostname: "mac-1", os: "darwin" },
  ])
  // a full batch goes at once; a long text is cut
  for (let n = 0; n < 3; n++) reports.report("ses_1", { check: "sperre-lokal", lock: "web", text: "x".repeat(5000) })
  await new Promise((resolve) => setTimeout(resolve, 5))
  assert.equal(sent.length, 2)
  assert.equal(sent[1].events[0].text.length, 4000)
  status = 0
  reports.report("ses_1", { check: "sperre-lokal", lock: "web", text: "a" })
  await reports.flush()
  status = 404
  reports.report("ses_1", { check: "sperre-lokal", lock: "web", text: "b" })
  await reports.flush()
  assert.equal(reports.stopped, true)
  reports.report("ses_1", { check: "sperre-lokal", lock: "web", text: "c" })
  await reports.flush()
  assert.equal(sent.length, 4)
})
