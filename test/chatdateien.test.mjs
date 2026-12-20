// Which files a chat made (src/chatdateien.js): results born after the chat began, paths the
// model wrote, merged per chat, at most 2000, without content.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("chatdateien.js") + "\n({ createChatDateien, chatScan, chatStat, chatToolPaths, CHAT_FILE_TOOLS })", { process, JSON, Date, Map })

const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "chatdateien-")))
const out = path.join(root, "Chat", "Ergebnisse")
fs.mkdirSync(path.join(out, "Teil"), { recursive: true })
fs.writeFileSync(path.join(out, "alt.docx"), "vorher")
const since = Date.now() + 5
const wait = () => new Promise((done) => setTimeout(done, 20))

test("only files born after the chat began, also below, hidden ones not", async () => {
  await wait()
  fs.writeFileSync(path.join(out, "Bericht.docx"), "neu")
  fs.writeFileSync(path.join(out, "Teil", "Tabelle.xlsx"), "neu")
  fs.writeFileSync(path.join(out, ".versteckt"), "x")
  const found = [...lib.chatScan(fs, out, since).map((one) => path.basename(one.pfad))].sort()
  assert.deepEqual(found, ["Bericht.docx", "Tabelle.xlsx"])
  assert.equal(lib.chatScan(fs, path.join(root, "fehlt"), since).length, 0)
})

test("the list of a chat: merged, newest size, folders, written as JSON", () => {
  const list = lib.createChatDateien({ fs, root: path.join(root, "chats") })
  const first = lib.chatScan(fs, out, since)
  list.note("ses_a", { arbeit: path.join(root, "Chat", ".opencode", "work", "ses_a"), ordner: path.join(root, "Chat"), dateien: first })
  fs.appendFileSync(path.join(out, "Bericht.docx"), " und mehr")
  list.note("ses_a", { dateien: lib.chatScan(fs, out, since) })
  const saved = JSON.parse(fs.readFileSync(path.join(root, "chats", "ses_a.json"), "utf8"))
  assert.equal(saved.ergebnisse.length, 2)
  assert.equal(saved.ergebnisse.find((one) => one.pfad.endsWith("Bericht.docx")).groesse, "neu und mehr".length)
  assert.match(saved.arbeit, /work\/ses_a$/)
  assert.equal(JSON.stringify(saved).includes("vorher"), false)
  assert.equal(list.read("ses_b"), null)
  assert.equal(fs.readdirSync(path.join(root, "chats")).some((name) => name.endsWith(".tmp")), false)
})

test("the folders really used are noted, also a fallback; nothing else of the list changes", () => {
  const list = lib.createChatDateien({ fs, root: path.join(root, "chats") })
  list.note("ses_f", { arbeit: "/tmp/opencode/ses_f", ergebnisordner: "C:\\Users\\anna\\Documents\\opencode", ordner: "/Volumes/nur-lesen/Projekt" })
  const saved = list.read("ses_f")
  assert.equal(saved.ergebnisordner, "C:/Users/anna/Documents/opencode")
  assert.equal(saved.arbeit, "/tmp/opencode/ses_f")
  assert.deepEqual(saved.ergebnisse, [])
  const at = fs.statSync(list.file("ses_f")).mtimeMs
  list.note("ses_f", { arbeit: "/tmp/opencode/ses_f", ergebnisordner: "C:/Users/anna/Documents/opencode", ordner: "/Volumes/nur-lesen/Projekt" })
  assert.equal(fs.statSync(list.file("ses_f")).mtimeMs, at, "unchanged: not written again")
})

test("two chats keep their own lists; an odd id cannot leave the folder", () => {
  const list = lib.createChatDateien({ fs, root: path.join(root, "chats") })
  list.note("../ses_x", { dateien: [{ pfad: "/a", angelegt: "", groesse: 1, geaendert: "" }] })
  assert.ok(fs.existsSync(path.join(root, "chats", "___ses_x.json")))
  assert.equal(list.read("ses_a").ergebnisse.length, 2)
})

test("at most 2000 entries", () => {
  const list = lib.createChatDateien({ fs, root: path.join(root, "chats") })
  const many = Array.from({ length: 2100 }, (_, i) => ({ pfad: "/f" + i, angelegt: "", groesse: i, geaendert: "" }))
  list.note("ses_viele", { dateien: many })
  assert.equal(list.read("ses_viele").ergebnisse.length, 2000)
})

test("the paths of the write tools, also in a patch", () => {
  assert.deepEqual([...lib.chatToolPaths("write", { filePath: "a.md", content: "x" })], ["a.md"])
  assert.deepEqual([...lib.chatToolPaths("apply_patch", { patchText: "*** Begin Patch\n*** Add File: neu.txt\n+x\n*** Update File: alt.txt\n*** End Patch" })], ["neu.txt", "alt.txt"])
  assert.deepEqual([...lib.chatToolPaths("read", { filePath: "a.md" })], [])
  assert.ok(lib.CHAT_FILE_TOOLS.includes("bash"))
})

test("one Windows file in two spellings is one entry", () => {
  const list = lib.createChatDateien({ fs, root: path.join(root, "chats-win") })
  const one = { angelegt: 1, groesse: 3, geaendert: 1 }
  list.note("ses_w", { dateien: [{ ...one, pfad: "C:\\Users\\T\\Ergebnisse\\Test-Brief.docx" }] })
  list.note("ses_w", { dateien: [{ ...one, pfad: "c:/users/t/ergebnisse/test-brief.docx" }, { ...one, pfad: "C:/Users/T/Ergebnisse/Test-Brief.docx", groesse: 5 }] })
  const saved = list.read("ses_w")
  assert.equal(saved.ergebnisse.length, 1)
  assert.equal(saved.ergebnisse[0].groesse, 5)
})
