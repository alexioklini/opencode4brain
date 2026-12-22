// Pictures in a chat protected on its way to the cloud (operator 2026-12-21): a picture leaves the
// device only after »Senden« of the person in the chat (the question of the content check, shown by
// the terminal and by Brain Agent). »Nicht senden«, no answer, a run without a person: it stays out,
// with a note for the model. The answer holds per chat and per picture, in this chat only.
import { test } from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import { execFileSync } from "node:child_process"
import { fileURLToPath } from "node:url"

const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
const OTHER = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

let plugin
async function host(sessions) {
  if (!plugin) {
    process.env.XDG_CONFIG_HOME = fs.mkdtempSync(os.tmpdir() + "/pii-bilder-")
    delete process.env.OPENCODE_CONFIG
    process.env.BRAIN_SETUP_HOME = "/nonexistent-brain-setup-test"
    process.env.OPENCODE4BRAIN_OFFICE = "off"
    execFileSync("node", ["build.mjs"], { cwd: fileURLToPath(new URL("..", import.meta.url)), stdio: "ignore" })
    plugin = (await import("../dist/server.js?bilder" + Date.now())).default
  }
  globalThis.__brainInhFragen = new Map()
  globalThis.fetch = async (url, init = {}) => {
    const { pathname } = new URL(url)
    if (/^\/v1\/sessions\/.+\/tokens$/.test(pathname)) return new Response(JSON.stringify({ tokens: {} }), { status: 200 })
    if (pathname === "/v1/anonymize") return new Response(JSON.stringify({ texts: JSON.parse(init.body).items.map((item) => item.text), review: null }), { status: 200 })
    return new Response("{}", { status: 404 })
  }
  const events = []
  const hooks = {}
  let methods = null
  await plugin.setup({
    options: { vaultURL: "http://vault.test/", vaultKey: "geheim", userKey: "lru-nutzer", baseURL: "http://router.test/v1", apiKey: "lr-key",
      folders: false, shellNote: false, confidentialNote: false, sourcesNote: false, modelNote: false, keepNames: false, contentCheck: false, belege: false },
    rpc: { register: async (def, handlers) => { if (def.methods && def.methods.fragen) methods = handlers; return { events: { emit: async (name, data) => { events.push({ name, data }) } } } } },
    session: { hook: async (name, callback) => { hooks[name] = callback }, get: async ({ sessionID }) => sessions[sessionID] || { id: sessionID } },
    tool: { hook: async (name, callback) => { hooks[name] = callback } },
    shell: { hook: async () => {} },
  })
  return { hooks, events, get methods() { return methods } }
}
const sessions = { ses_bild: { id: "ses_bild", agent: "Chat" }, ses_auto: { id: "ses_auto", agent: "Chat", metadata: { unattended: true } } }
const request = (sessionID, uri = PNG) => ({ sessionID, model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [], messages: [
  { role: "user", content: [{ type: "text", text: "Was steht auf dem Scan?" }] },
  { role: "assistant", content: [{ type: "tool-call", id: "r1", name: "read", input: { filePath: "/tmp/scan.png" } }] },
  { role: "tool", content: [{ type: "tool-result", id: "r1", name: "read", result: { type: "content", value: [
    { type: "text", text: "Image read successfully: /tmp/scan.png [image/png]" },
    { type: "file", uri, mime: "image/png", name: "/tmp/scan.png" }] } }] }] })
const pieces = (input) => input.messages[2].content[0].result.value
async function question(h) {
  for (let n = 0; n < 200 && !h.events.some((e) => e.name === "frage"); n++) await wait(10)
  const open = await h.methods.fragen({ sessionID: "ses_bild" })
  return open.fragen[0]
}

test("a picture goes only after »Senden«; the answer holds for this picture in this chat", async () => {
  const h = await host(sessions)
  const input = request("ses_bild")
  const held = h.hooks.context(input)
  const frage = await question(h)
  const item = frage.items[0]
  assert.equal(item.art, "bild")
  assert.equal(item.frage, "Das Bild »scan.png« geht ungeschwärzt an Rhapsody. Senden?")
  assert.equal(item.vorschau, PNG)   // small: shown as it is
  // nothing goes while the question is open
  let done = false
  void held.then(() => { done = true })
  await wait(30)
  assert.equal(done, false)
  assert.deepEqual(await h.methods.antworten({ id: frage.id, answers: { [item.id]: "ja" } }), { ok: true })
  await held
  assert.equal(pieces(input)[1].type, "file")
  assert.equal(pieces(input)[1].uri, PNG)
  // the next request of the chat: not asked again
  h.events.length = 0
  const again = request("ses_bild")
  await h.hooks.context(again)
  assert.equal(h.events.filter((e) => e.name === "frage").length, 0)
  assert.equal(pieces(again)[1].uri, PNG)
})

test("»Nicht senden« and no answer: the picture stays out with a note; no answer is asked again", async () => {
  const h = await host(sessions)
  const input = request("ses_bild", OTHER)
  const held = h.hooks.context(input)
  const frage = await question(h)
  await h.methods.antworten({ id: frage.id, answers: { [frage.items[0].id]: "nein" } })
  await held
  assert.deepEqual(pieces(input).map((p) => p.type), ["text", "text"])
  assert.equal(pieces(input)[1].text, "Bild »scan.png«: wurde zum Schutz der Daten nicht mitgeschickt (nicht freigegeben).")
  assert.ok(!JSON.stringify(input).includes("base64"))
  // no screen takes the question (attend time 5 s in the plugin): out, and asked again next time
  const third = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNgYPgPAAEDAQAIicLsAAAAAElFTkSuQmCC"
  h.events.length = 0
  const late = request("ses_bild", third)
  const t0 = Date.now()
  const alive = setInterval(() => {}, 200)   // the plugin's timers do not hold the process
  await h.hooks.context(late).finally(() => clearInterval(alive))
  assert.ok(Date.now() - t0 >= 4000)
  assert.equal(pieces(late)[1].type, "text")
  const store = globalThis.__brainInhFragen
  assert.equal(store.size, 0)
})

test("a run without a person never sends a picture and asks nothing", async () => {
  const h = await host(sessions)
  const input = request("ses_auto")
  await h.hooks.context(input)
  assert.equal(h.events.filter((e) => e.name === "frage").length, 0)
  assert.equal(pieces(input)[1].type, "text")
  assert.match(pieces(input)[1].text, /^Bild »scan\.png«: wurde zum Schutz der Daten nicht mitgeschickt/)
})

// Beta 258 mac-test: a picture attached with »+« in Brain Agent went out without the question. opencode
// 2.6.4 hands it to the hook as a `media` part, not as `file` (the class instance as plain fields).
const attached = (sessionID, data = PNG.split(",")[1]) => ({ sessionID, model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [], messages: [
  { role: "user", content: [{ type: "text", text: "Was steht auf dem Bild?" },
    { type: "media", media: { source: { type: "base64", data, mediaType: "image/png" }, mediaType: "image/png" }, filename: "pii-bild.png" }] }] })

test("an attached picture (opencode's `media` part) waits for »Senden«; »Nicht senden« leaves a note", async () => {
  const h = await host(sessions)
  const input = attached("ses_bild", OTHER.split(",")[1])
  const held = h.hooks.context(input)
  const frage = await question(h)
  assert.equal(frage.items[0].frage, "Das Bild »pii-bild.png« geht ungeschwärzt an Rhapsody. Senden?")
  await h.methods.antworten({ id: frage.id, answers: { [frage.items[0].id]: "nein" } })
  await held
  assert.deepEqual(input.messages[0].content.map((p) => p.type), ["text", "text"])
  assert.match(input.messages[0].content[1].text, /^Bild »pii-bild\.png«: wurde zum Schutz der Daten nicht mitgeschickt/)
  assert.ok(!JSON.stringify(input).includes("iVBOR"))
  // »Senden«: the part goes as it was
  h.events.length = 0
  const again = attached("ses_bild")
  const held2 = h.hooks.context(again)
  const f2 = await question(h)
  await h.methods.antworten({ id: f2.id, answers: { [f2.items[0].id]: "ja" } })
  await held2
  assert.equal(again.messages[0].content[1].type, "media")
})

test("sound attached in a protected chat is asked like a picture; left out with its own note", async () => {
  const h = await host(sessions)
  const input = { sessionID: "ses_bild", model: { providerID: "llmrouter", modelID: "rhapsody-4.1" }, system: [], messages: [
    { role: "user", content: [{ type: "text", text: "Fass die Aufnahme zusammen." },
      { type: "media", media: { source: { type: "base64", data: "UklGRgAAAABXQVZF", mediaType: "audio/wav" }, mediaType: "audio/wav" }, filename: "gespraech.wav" }] }] }
  const held = h.hooks.context(input)
  const frage = await question(h)
  assert.equal(frage.items[0].frage, "Die Tonaufnahme »gespraech.wav« geht ungeschwärzt an Rhapsody. Senden?")
  await h.methods.antworten({ id: frage.id, answers: { [frage.items[0].id]: "nein" } })
  await held
  assert.equal(input.messages[0].content[1].text, "Tonaufnahme »gespraech.wav«: wurde zum Schutz der Daten nicht mitgeschickt (nicht freigegeben).")
})

test("a document's text version: marked pages also for one page, and not worded like a note", async () => {
  const vm = await import("node:vm")
  const src = fs.readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
  const core = vm.runInNewContext(src + "\n({ piiDocumentText })", { Buffer, URL, console })
  const one = core.piiDocumentText("/w/pii-test.pdf", "Name: Hans Peter Wimmer")
  assert.equal(one, "Datei »pii-test.pdf« als Text, auf diesem Gerät gelesen:\n\n<!-- Seite 1 -->\nName: Hans Peter Wimmer")
  assert.ok(!one.includes("nicht mitgeschickt"))
  // a Word file has no pages: no marks
  assert.equal(core.piiDocumentText("a.docx", "Text"), "Datei »a.docx« als Text, auf diesem Gerät gelesen:\n\nText")
})

