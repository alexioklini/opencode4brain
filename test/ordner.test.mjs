// The folders of a chat (src/ordner.js): file tools, shell commands and code mode stay in the
// chat's folder, its helper and results folders and the folders the user added; links are followed.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("zugang.js") + "\n" + read("rueckfrage.js") + "\n" + read("konfig.js") + "\n" + read("ordner.js") +
  "\n({ createOrdnerLock })", { Buffer, console })

// a home with the chat's own folder, a foreign folder, an added one and a link out of the chat
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "ordner-")))
const home = path.join(root, "home")
const chat = path.join(home, "Brain Agent", "Chats", "2026-12-17 10.00.00")
const work = path.join(chat, ".opencode", "work")
const out = path.join(chat, "Ergebnisse")
const foreign = path.join(home, "Privat")
const added = path.join(home, "Akten")
const readOnly = path.join(home, "Vorlagen")
const cfg = path.join(home, ".config", "opencode")
for (const dir of [work, out, foreign, added, readOnly, path.join(cfg, "skills", "office")]) fs.mkdirSync(dir, { recursive: true })
fs.writeFileSync(path.join(foreign, "geheim.txt"), "x")
fs.symlinkSync(foreign, path.join(chat, "abkuerzung"))

let rules = []
// the test's folders lie in the system's temporary folder: the fixed folders are the test's own
const fixed = { read: [cfg, "/usr", "/bin"], write: [path.join(root, "tmp"), "/tmp", "/private/tmp", "/dev/null"] }
const lock = lib.createOrdnerLock({
  fs, env: {}, home, fixed, windows: false,
  folders: async () => ({ directory: chat, work, out, extra: [] }),
  rules: async () => [rules],
})
const check = (tool, args) => lock.check(tool, args, "ses_1")
const sh = (command) => check("bash", { command })

test("inside the chat's folders everything works", async () => {
  for (const [tool, args] of [
    ["read", { filePath: path.join(chat, "a.txt") }], ["read", { filePath: "a.txt" }],
    ["write", { filePath: path.join(out, "Bericht.docx"), content: "x" }],
    ["glob", { pattern: "**/*.md" }], ["grep", { pattern: "/api/v1", path: "." }],
    ["read", { filePath: path.join(cfg, "skills", "office", "SKILL.md") }],
  ]) assert.equal(await check(tool, args), null, tool + JSON.stringify(args))
  for (const command of [
    "ls -la && cat a.txt > b.txt", "mkdir -p out && cp a.txt out/", "grep -rn '/api/v1' . 2>/dev/null",
    `python3 ${cfg}/skills/office/scripts/doc2md.py a.docx > a.md`, "echo x > /tmp/scratch.txt", "/usr/bin/env python3 -V",
    "curl -s https://example.com/a/b", "sed -n '1,5p' a.txt",
  ]) assert.equal(await sh(command), null, command)
})

test("quoted paths with spaces are one path (the chat's own folder has one)", async () => {
  const spaced = path.join(home, "Mein Ordner")
  fs.mkdirSync(spaced, { recursive: true })
  for (const command of [
    `python3 "${cfg}/skills/office/scripts/mkdoc.py" "${out}/hallo.docx"`,
    `cd "${chat}" && ls`, `cat '${chat}/a.txt' > "${out}/b.txt"`,
  ]) assert.equal(await sh(command), null, command)
  for (const command of [`cat "${spaced}/x.txt"`, `echo x > "${spaced}/y.txt"`, `cd "${spaced}" && ls`])
    assert.match(String(await sh(command)), /outside the folders/, command)
})

test("outside them nothing is read, searched or written – also through a link", async () => {
  for (const [tool, args] of [
    ["read", { filePath: path.join(foreign, "geheim.txt") }],
    ["read", { filePath: "../../../../Privat/geheim.txt" }],
    ["read", { filePath: path.join(chat, "abkuerzung", "geheim.txt") }],
    ["write", { filePath: path.join(foreign, "test_security.txt"), content: "x" }],
    ["glob", { pattern: "*", path: foreign }], ["grep", { pattern: "x", path: home }],
  ]) assert.match(String(await check(tool, args)), /outside the folders/, tool + JSON.stringify(args))
  for (const command of [
    `touch ${foreign}/test_security.txt`, `echo hi > ${foreign}/x`, `cat ${foreign}/geheim.txt`,
    `cp a.txt ${foreign}/`, `cd ${foreign} && ls`, "cat ~/Privat/geheim.txt", "ls $HOME",
    `python3 -c "open('${foreign}/x','w')"`, "cat abkuerzung/geheim.txt",
  ]) assert.match(String(await sh(command)), /outside the folders/, command)
  assert.match(String(await check("bash", { command: "ls", workdir: foreign })), /outside the folders/)
})

test("folders the user added: readable, writable unless read-only; an agent allowed everywhere", async () => {
  rules = [{ action: "external_directory", resource: added + "/*", effect: "allow" },
    { action: "external_directory", resource: readOnly + "/*", effect: "allow" }, { action: "edit", resource: readOnly + "/*", effect: "deny" }]
  assert.equal(await sh(`cp Bericht.docx ${added}/`), null)
  assert.equal(await check("write", { filePath: path.join(added, "n.txt"), content: "x" }), null)
  assert.equal(await check("read", { filePath: path.join(readOnly, "v.docx") }), null)
  assert.match(String(await check("write", { filePath: path.join(readOnly, "v.docx"), content: "x" })), /may write to/)
  assert.match(String(await sh(`echo x > ${readOnly}/v.txt`)), /may write to/)
  assert.match(String(await sh(`cat ${foreign}/geheim.txt`)), /outside the folders/)
  // only the folder's own files, not its subfolders
  fs.mkdirSync(path.join(added, "Unter"), { recursive: true })
  rules = [{ action: "external_directory", resource: added + "/*", effect: "allow" }, { action: "external_directory", resource: added + "/*/*", effect: "deny" }]
  assert.equal(await check("read", { filePath: path.join(added, "a.txt") }), null)
  assert.equal(await check("write", { filePath: path.join(added, "b.txt"), content: "x" }), null)
  assert.match(String(await check("read", { filePath: path.join(added, "Unter", "c.txt") })), /outside the folders/)
  assert.match(String(await sh(`cat ${added}/Unter/c.txt`)), /outside the folders/)
  assert.equal(await sh(`ls ${added}`), null)
  rules = [{ action: "external_directory", resource: "*", effect: "allow" }]
  assert.equal(await sh(`cat ${foreign}/geheim.txt`), null)
  rules = []
})

test("a folder switched off in Brain Agent (»Verwenden« aus) is closed: its rules are gone, only the chat's list keeps it", async () => {
  // what Brain Setup leaves after switching »Akten« off (ordner_chat.go): the read-only one stays
  rules = [{ action: "external_directory", resource: readOnly + "/*", effect: "allow" }, { action: "edit", resource: readOnly + "/*", effect: "deny" }]
  assert.match(String(await check("read", { filePath: path.join(added, "a.txt") })), /outside the folders/)
  assert.match(String(await sh(`cat ${added}/a.txt`)), /outside the folders/)
  assert.equal(await check("read", { filePath: path.join(readOnly, "v.docx") }), null)
  rules = []
})

test("a chat in the personal folder has only its helper and results folders", async () => {
  const homeLock = lib.createOrdnerLock({
    fs, env: {}, home, fixed, windows: false,
    folders: async () => ({ directory: home, work, out, extra: [] }), rules: async () => [[]],
  })
  assert.match(String(await homeLock.check("read", { filePath: path.join(foreign, "geheim.txt") }, "s")), /outside the folders/)
  assert.equal(await homeLock.check("write", { filePath: path.join(out, "x.txt"), content: "x" }, "s"), null)
})

test("»Wissen« is never affected: wiki.py anywhere, the collections the chat uses readable", async () => {
  const quelle = path.join(home, "Quellen")
  const sammlung = path.join(home, "Wissen", "Kredite")
  fs.mkdirSync(quelle, { recursive: true }); fs.mkdirSync(sammlung, { recursive: true })
  const wLock = lib.createOrdnerLock({
    fs, env: {}, home, fixed, windows: false,
    folders: async () => ({ directory: chat, work, out, extra: [], wissen: { read: [sammlung, quelle], write: [sammlung] } }),
    rules: async () => [[]],
  })
  const c = (tool, args) => wLock.check(tool, args, "s")
  assert.equal(await c("read", { filePath: path.join(quelle, "Vertrag.pdf") }), null)
  assert.equal(await c("write", { filePath: path.join(sammlung, "seite.md"), content: "x" }), null)
  assert.match(String(await c("write", { filePath: path.join(quelle, "x.md"), content: "x" })), /may write to/)
  assert.equal(await c("bash", { command: `python3 "${cfg}/skills/llm-wiki/scripts/wiki.py" ingest "${foreign}/geheim.txt" --wiki Kredite` }), null)
  assert.match(String(await c("bash", { command: `cat ${foreign}/geheim.txt` })), /outside the folders/)
})

test("addedWritable: the older write check of the PII protection knows the added folders", async () => {
  const akten = path.join(home, "Akten2"); fs.mkdirSync(path.join(akten, "Unter"), { recursive: true })
  let rules = [{ action: "external_directory", resource: akten + "/*", effect: "allow" }]
  const aLock = lib.createOrdnerLock({ fs, env: {}, home, fixed, windows: false,
    folders: async () => ({ directory: chat, work, out, extra: [] }), rules: async () => [rules] })
  assert.equal(await aLock.addedWritable(path.join(akten, "x.txt"), "s"), true)
  assert.equal(await aLock.addedWritable(path.join(home, "anders", "x.txt"), "s"), false)
  rules = [...rules, { action: "edit", resource: akten + "/*", effect: "deny" }]
  assert.equal(await aLock.addedWritable(path.join(akten, "x.txt"), "s"), false)
  rules = [{ action: "external_directory", resource: akten + "/*", effect: "allow" }, { action: "external_directory", resource: akten + "/*/*", effect: "deny" }]
  assert.equal(await aLock.addedWritable(path.join(akten, "x.txt"), "s"), true)
  assert.equal(await aLock.addedWritable(path.join(akten, "Unter", "x.txt"), "s"), false)
})

test("Brain Setup's lists of the chats stay closed, even where its folder is readable", async () => {
  const brain = path.join(home, ".brain-setup")
  fs.mkdirSync(path.join(brain, "chats"), { recursive: true })
  fs.writeFileSync(path.join(brain, "chats", "ses_2.json"), "{}")
  fs.writeFileSync(path.join(brain, "agent.json"), "{}")
  const open = lib.createOrdnerLock({
    fs, env: {}, home, windows: false, tmp: path.join(root, "tmp"),
    folders: async () => ({ directory: chat, work, out, extra: [] }), rules: async () => [],
  })
  assert.equal(await open.check("read", { filePath: path.join(brain, "agent.json") }, "ses_1"), null)
  assert.match(await open.check("read", { filePath: path.join(brain, "chats", "ses_2.json") }, "ses_1"), /outside/)
  assert.match(await open.check("bash", { command: `cat "${brain}/chats/ses_2.json"` }, "ses_1"), /outside/)
  assert.match(await open.check("glob", { pattern: `${brain}/dsgvo/*` }, "ses_1"), /outside/)
})

test("brain-mail's results are readable, never writable (win-test, Beta 216; the mail lock decides on/off)", () => {
  const fx = vm.runInNewContext(read("zugang.js") + "\n" + read("rueckfrage.js") + "\n" + read("konfig.js") + "\n" + read("ordner.js") +
    "\n({ ordFixed })", { Buffer, console }).ordFixed
  const win = fx({ env: { LOCALAPPDATA: "C:/Users/admin/AppData/Local" }, home: "C:/Users/admin", tmp: "C:/Temp", windows: true })
  assert.ok(win.read.includes("C:/Users/admin/AppData/Local/opencode4brain/mail"))
  const mac = fx({ env: {}, home: "/Users/a", tmp: "/tmp", windows: false })
  assert.ok(mac.read.includes("/Users/a/Library/Caches/opencode4brain/mail"))
  assert.ok(!mac.write.some((d) => d.includes("opencode4brain/mail")) && !win.write.some((d) => d.includes("opencode4brain/mail")))
})
