// Documents a connector hands over (src/quellen.js): fetched past the model, into the chat's folder, no token left.
import assert from "node:assert/strict"
import fs from "node:fs"
import http from "node:http"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const lib = vm.runInNewContext(fs.readFileSync(new URL("../src/quellen.js", import.meta.url), "utf8") + "\n({ createQuellen, queName })", { Buffer, URL, AbortSignal, console })
const token = (n) => String(n).repeat(64).slice(0, 64)

async function world(t, { files = {}, join } = {}) {
  const chat = fs.mkdtempSync(path.join(os.tmpdir(), "quellen-")), asked = []
  const server = http.createServer((q, r) => {
    asked.push([q.url, q.headers["x-brain-datei"]])
    const data = files[q.headers["x-brain-datei"]]
    delete files[q.headers["x-brain-datei"]]
    if (q.url !== "/brain/datei" || !data) { r.statusCode = 404; return r.end() }
    r.end(data)
  })
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok))
  t.after(() => server.close())
  const q = lib.createQuellen({ fs, path, fetch, folder: async () => chat, join, address: async (name) => (name === "onbase" ? `http://127.0.0.1:${server.address().port}/mcp` : "") })
  const run = async (dateien, extra = {}) => {
    const input = { tool: "onbase_onbase_document_file", sessionID: "ses_1", status: "completed", ...extra,
      result: { content: [{ type: "text", text: "Document 123: Vertrag, 1 file\nThese are test files made up by the connector, not the real document: tell the user so.\nOnly Brain Agent can fetch the file.\nBRAIN-DATEI " + JSON.stringify({ v: 1, dokument: 123, dateien }) }] } }
    await q.after(input)
    return input.result.content[0].text
  }
  return { chat, asked, run, folder: path.join(chat, ".opencode", "quellen", "ses_1") }
}

test("a document lands in the chat's folder; the model reads its path and never the token", async (t) => {
  const w = await world(t, { files: { [token("a")]: "%PDF-1.7 Vertrag" } })
  const text = await w.run([{ token: token("a"), name: "Vertrag: Muster/GmbH.pdf", bytes: 16 }])
  const file = path.join(w.folder, "123 Vertrag Muster GmbH.pdf")
  assert.equal(fs.readFileSync(file, "utf8"), "%PDF-1.7 Vertrag")
  assert.ok(text.includes(path.join(".opencode", "quellen", "ses_1", "123 Vertrag Muster GmbH.pdf")) && !text.includes(w.chat) && text.startsWith("Document 123") && !text.includes(token("a")) && !text.includes("BRAIN-DATEI") && !text.includes("Only Brain Agent"), text)
  assert.deepEqual(w.asked, [["/brain/datei", token("a")]])
})

test("the pages of a scan become one PDF; without the joining they stay pages", async (t) => {
  const files = () => ({ [token("a")]: "II*1", [token("b")]: "II*2" })
  const pages = [{ token: token("a"), name: "Brief - Seite 001.tif" }, { token: token("b"), name: "Brief - Seite 002.tif" }]   // as onbase-konnektor names them
  const w = await world(t, { files: files(), join: async (all, target) => fs.writeFileSync(target, all.map((f) => fs.readFileSync(f, "utf8")).join("+")) })
  assert.match(await w.run(pages), /123 Brief\.pdf/)
  assert.deepEqual(fs.readdirSync(w.folder), ["123 Brief.pdf"])
  assert.equal(fs.readFileSync(path.join(w.folder, "123 Brief.pdf"), "utf8"), "II*1+II*2")
  const x = await world(t, { files: files(), join: async () => { throw new Error("kein Pillow") } })
  await x.run(pages)
  assert.deepEqual(fs.readdirSync(x.folder), ["123 Brief 001.tif", "123 Brief 002.tif"])
})

test("what goes wrong leaves no file and no token: expired, a program, a way out of the folder, another tool", async (t) => {
  const w = await world(t, { files: { [token("a")]: "MZ", [token("b")]: "x" } })
  for (const one of [{ token: token("9"), name: "weg.pdf" }, { token: token("a"), name: "lauf.exe" }, { token: "../x", name: "a.pdf" }]) {
    const text = await w.run([one])
    assert.match(text, /could not be fetched/)
    assert.ok(!text.includes(String(one.token)) && !text.includes("BRAIN-DATEI"))
  }
  assert.deepEqual(fs.existsSync(w.folder) ? fs.readdirSync(w.folder) : [], [])
  await w.run([{ token: token("b"), name: "../../../aussen.pdf" }])
  assert.deepEqual(fs.readdirSync(w.folder), ["123 aussen.pdf"])
  assert.ok((await w.run([{ token: token("c"), name: "a.pdf" }], { tool: "read" })).includes("BRAIN-DATEI"), "only a connector's tool")
  const n = w.asked.length
  assert.match(await w.run([{ token: token("c"), name: "a.pdf" }], { tool: "fremd_document_file" }), /could not be fetched/)
  assert.equal(w.asked.length, n, "a connector without an address is not asked")
})
