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
  // a second attachment is »Name (2).ext« in the chat's folder (win Beta 252)
  fs.mkdirSync(path.join(chat, "Anhänge"), { recursive: true })
  for (const command of [
    `cat "${chat}/Anhänge/kunden-test (2).csv"`,
    `python -c "import csv; p = r'${chat}/Anhänge/kunden-test (2).csv'; print(sum(float(r[1]) for r in csv.reader(open(p), delimiter=';')))"`,
    `python3 -c "print(open('${chat}/Anhänge/Bericht (final).txt').read())"`,
  ]) assert.equal(await sh(command), null, command)
  for (const command of [`cat "${spaced}/x (2).txt"`, `python -c "p = r'${spaced}/x (2).csv'; open(p)"`, `python3 -c "open('${foreign}/x (2).txt','w')"`])
    assert.match(String(await sh(command)), /outside the folders/, command)
  for (const command of [`cat "${spaced}/x.txt"`, `echo x > "${spaced}/y.txt"`, `cd "${spaced}" && ls`])
    assert.match(String(await sh(command)), /outside the folders/, command)
})

test("a chat folder »… (2)« with more path after it stays whole (Bank WPBNB245, 22.12.2026)", async () => {
  // the second chat of the same minute is »2026-12-22 16.00.05 (2)«; the view check read
  // ».../16.00.05 (2)/.opencode/work/…/block.json« and the lock cut it at the space (»…/brain«)
  const second = path.join(home, "Brain Agent", "Chats", "2026-12-22 16.00.05 (2)")
  const secondWork = path.join(second, ".opencode", "work", "ses_x")
  fs.mkdirSync(secondWork, { recursive: true })
  const lock2 = lib.createOrdnerLock({
    fs, env: {}, home, fixed, windows: false,
    folders: async () => ({ directory: second, work: path.join(second, ".opencode", "work"), out: path.join(second, "Ergebnisse"), extra: [] }),
    rules: async () => [[]],
  })
  const py = `"${cfg}/python-env/venv/bin/python" "${cfg}/skills/office/scripts/ansichten.py"`
  for (const command of [
    `${py} check "${secondWork}/block.json"`,
    `cd "${secondWork}" && ${py} check block.json`,
    `cd "${secondWork}" && cat block.json | ${py} check -`,
    `cat "${second}/Anhänge (2)/x.csv"`,
  ]) assert.equal(await lock2.check("bash", { command }, "ses_2"), null, command)
  const other = path.join(home, "Brain Agent", "Chats", "2026-12-22 16.00.05 (3)")
  assert.match(String(await lock2.check("bash", { command: `cat "${other}/.opencode/work/x/block.json"` }, "ses_2")), /outside the folders/)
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

// ---- the note when the chat's folders change (operator, 2026-12-19; win-test, Beta 222) ----------

const note = vm.runInNewContext(read("zugang.js") + "\n" + read("rueckfrage.js") + "\n" + read("konfig.js") + "\n" + read("ordner.js") +
  "\n({ createOrdnerHinweis, ordChangeNote, ordReleases })", { Buffer, console })

// opencode's sessions and entries, and the chats' notes, as the server half hands them over
function noteHost() {
  const sessions = {}
  const entries = new Map()   // chat -> Map(key -> value)
  const puts = []
  const kept = new Map()
  const moves = new Map()   // chat -> what Brain Setup did with its files when it moved (`umzug`)
  const hint = note.createOrdnerHinweis({
    session: async (sessionID) => sessions[sessionID],
    entries: {
      list: async ({ sessionID }) => [...(entries.get(sessionID) || new Map())].map(([key, value]) => ({ key, value })),
      put: async ({ sessionID, key, value }) => { puts.push({ sessionID, key, value }); entries.set(sessionID, (entries.get(sessionID) || new Map()).set(key, value)) },
    },
    store: { read: (id) => (kept.has(id) ? JSON.parse(kept.get(id)) : null), write: (id, state) => kept.set(id, JSON.stringify(state)),
      umzug: (id) => moves.get(id) || null, umzugDone: (id) => moves.delete(id) },
    nocase: true,
    shown: (p) => String(p).replace(/\\/g, "/"),
  })
  const chat = (id, directory, rules = []) => { sessions[id] = { id, location: { directory }, permissions: rules } }
  // the rules Brain Setup writes (setup/ordner_chat.go withFolder)
  const folder = (dir, { write = true, flat = false } = {}) => [
    { action: "external_directory", resource: dir + "/*", effect: "allow" },
    ...(write ? [] : [{ action: "edit", resource: dir + "/*", effect: "deny" }]),
    ...(flat ? [{ action: "external_directory", resource: dir + "/*/*", effect: "deny" }] : [])]
  const send = (id) => hint.prompt({ sessionID: id, prompt: { text: "weiter" } })
  return { sessions, entries, puts, kept, moves, chat, folder, send }
}

test("no note on a chat's first message, nor while nothing changed", async () => {
  const h = noteHost()
  const skill = { action: "skill", resource: "office", effect: "allow" }
  h.chat("ses_a", "C:\\Users\\anna\\Brain Agent\\Chats\\eins", [...h.folder("C:/Users/Public/abn-frei"), skill])
  await h.send("ses_a")
  assert.equal(h.puts.length, 0, "the first message only sets what was told")
  assert.ok(h.kept.has("ses_a"))
  await h.send("ses_a")
  // other rules (a skill switched on) are no folder change
  h.sessions.ses_a.permissions = [...h.folder("C:/Users/Public/abn-frei")]
  await h.send("ses_a")
  assert.equal(h.puts.length, 0)
})

test("off, then on again: one note each, with the rights, and only once", async () => {
  const h = noteHost()
  h.chat("ses_a", "C:\\Users\\anna\\Chats\\eins", h.folder("C:/Users/Public/abn-frei"))
  await h.send("ses_a")
  h.sessions.ses_a.permissions = []   // »Verwenden« off: the folder's rules are gone
  await h.send("ses_a")
  assert.equal(h.puts.length, 1)
  assert.deepEqual([h.puts[0].sessionID, h.puts[0].key], ["ses_a", "ordner"])
  assert.equal(h.puts[0].value, "Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: C:/Users/Public/abn-frei ist jetzt nicht mehr freigegeben.")
  await h.send("ses_a")
  assert.equal(h.puts.length, 1, "told once")
  h.sessions.ses_a.permissions = h.folder("C:/Users/Public/abn-frei")
  await h.send("ses_a")
  assert.equal(h.puts.length, 2)
  assert.equal(h.puts[1].value, "Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: C:/Users/Public/abn-frei ist jetzt wieder freigegeben (lesen und schreiben). Frühere Ablehnungen für diese Ordner gelten nicht mehr.")
  await h.send("ses_a")
  assert.equal(h.puts.length, 2, "told once")
  h.sessions.ses_a.permissions = []
  await h.send("ses_a")
  h.sessions.ses_a.permissions = h.folder("C:/Users/Public/abn-frei")
  await h.send("ses_a")
  assert.equal(h.puts.length, 4)
  assert.equal(h.puts[3].value, h.puts[1].value)
  // the entry still says the same words: changed a little, else opencode would not append them
  h.entries.get("ses_a").set("ordner", h.puts[0].value)
  h.sessions.ses_a.permissions = []
  await h.send("ses_a")
  assert.equal(h.puts.at(-1).value, h.puts[0].value + " (erneut)")
})

test("rights, subfolders, a new folder and another working folder are told", async () => {
  const h = noteHost()
  h.chat("ses_a", "/Users/anna/Brain Agent/Chats/eins", h.folder("/Users/anna/Akten"))
  await h.send("ses_a")
  h.sessions.ses_a.permissions = h.folder("/Users/anna/Akten", { write: false })
  await h.send("ses_a")
  assert.match(h.puts.at(-1).value, /\/Users\/anna\/Akten ist jetzt freigegeben \(nur lesen\)\.$/)
  h.sessions.ses_a.permissions = h.folder("/Users/anna/Akten", { flat: true })
  await h.send("ses_a")
  assert.match(h.puts.at(-1).value, /Akten ist jetzt freigegeben \(lesen und schreiben, ohne Unterordner\)\. Frühere Ablehnungen/)
  h.sessions.ses_a.permissions = [...h.folder("/Users/anna/Akten"), ...h.folder("/Users/anna/Vorlagen", { write: false })]
  await h.send("ses_a")
  assert.match(h.puts.at(-1).value, /Akten ist jetzt freigegeben \(lesen und schreiben, mit Unterordnern\)\. \/Users\/anna\/Vorlagen ist jetzt freigegeben \(nur lesen\)\./)
  const count = h.puts.length
  h.sessions.ses_a.location.directory = "/Users/anna/Projekt"   // »Als Arbeitsordner verwenden«
  await h.send("ses_a")
  assert.equal(h.puts.length, count + 1)
  assert.equal(h.puts.at(-1).value, "Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: Der Arbeitsordner ist jetzt /Users/anna/Projekt. Frühere Ablehnungen für diese Ordner gelten nicht mehr.")
  await h.send("ses_a")
  assert.equal(h.puts.length, count + 1)
})

test("each chat is told only of its own changes; subagents and runs nobody watches not at all", async () => {
  const h = noteHost()
  h.chat("ses_a", "/Users/anna/Chats/a", h.folder("/Users/anna/Akten"))
  h.chat("ses_b", "/Users/anna/Chats/b", h.folder("/Users/anna/Akten"))
  await h.send("ses_a")
  await h.send("ses_b")
  h.sessions.ses_a.permissions = []
  await h.send("ses_b")
  assert.equal(h.puts.length, 0, "chat b did not change")
  await h.send("ses_a")
  assert.deepEqual(h.puts.map((p) => p.sessionID), ["ses_a"])
  h.chat("ses_child", "/Users/anna/Chats/a", [])
  h.sessions.ses_child.parentID = "ses_a"
  h.chat("ses_run", "/Users/anna", [])
  h.sessions.ses_run.metadata = { unattended: true }
  for (const id of ["ses_child", "ses_run"]) {
    await h.send(id)
    h.sessions[id].permissions = h.folder("/Users/anna/Akten")
    await h.send(id)
    assert.ok(!h.kept.has(id))
  }
  assert.equal(h.puts.length, 1)
  // an agent allowed everywhere has no releases to tell
  h.chat("ses_frei", "/Users/anna", [{ action: "external_directory", resource: "*", effect: "allow" }])
  await h.send("ses_frei")
  assert.ok(!h.kept.has("ses_frei"))
})

test("a move tells where the chat's files are now, once (setup/chat_umzug.go)", async () => {
  const h = noteHost()
  h.chat("ses_m", "/Users/anna/Brain Agent/Chats/alt")
  await h.send("ses_m")
  h.sessions.ses_m.location.directory = "/Users/anna/Projekte/neu"
  h.moves.set("ses_m", { ordner: "/Users/anna/Projekte/neu", von: "/Users/anna/Brain Agent/Chats/alt", mitgenommen: true,
    ergebnisse: "/Users/anna/Projekte/neu/Ergebnisse", arbeit: "/Users/anna/Projekte/neu/.opencode/work/ses_m" })
  await h.send("ses_m")
  assert.match(h.puts.at(-1).value, /Der Arbeitsordner ist jetzt \/Users\/anna\/Projekte\/neu\. Die bisherigen Ergebnisse dieses Chats liegen jetzt in \/Users\/anna\/Projekte\/neu\/Ergebnisse\. Seine Arbeitsdateien liegen jetzt in \/Users\/anna\/Projekte\/neu\/\.opencode\/work\/ses_m\./)
  assert.ok(!h.moves.has("ses_m"), "told once")
  // left behind: the old folder, readable
  h.sessions.ses_m.location.directory = "/Users/anna/Projekte/drei"
  h.sessions.ses_m.permissions = h.folder("/Users/anna/Projekte/neu", { write: false })
  h.moves.set("ses_m", { ordner: "/Users/anna/Projekte/drei", liegen: "/Users/anna/Projekte/neu" })
  await h.send("ses_m")
  assert.match(h.puts.at(-1).value, /Die bisherigen Dateien dieses Chats liegen weiter in \/Users\/anna\/Projekte\/neu \(nur lesen\)\./)
  // a note about another folder than the one now is not told
  h.sessions.ses_m.location.directory = "/Users/anna/Projekte/vier"
  h.moves.set("ses_m", { ordner: "/Users/anna/Projekte/fuenf", liegen: "/Users/anna/Projekte/drei" })
  await h.send("ses_m")
  assert.ok(!/liegen weiter/.test(h.puts.at(-1).value))
})

test("code (»execute«): dotted names are no files – tools.tambas.x, QSYS2.SYSCOLUMNS, H000DTA.KDNR (Bank feedback 22.12.2026); real files still are", async () => {
  const homeLock = lib.createOrdnerLock({
    fs, env: {}, home, fixed, windows: false,
    folders: async () => ({ directory: home, work, out, extra: [] }), rules: async () => [[]],
  })
  const code = (c) => homeLock.check("execute", { code: c }, "s")
  for (const c of [
    "const g = await tools.tambas.tambas_guide({}); return JSON.stringify(g).slice(0, 20000);",
    "const q = await tools.tambas.tambas_query({sql: \"SELECT COLUMN_NAME FROM QSYS2.SYSCOLUMNS WHERE TABLE_SCHEMA = 'H010DTA'\"}); return q;",
    "return await tools.tambas.tambas_query({sql: \"SELECT M.MWWSZPWK FROM H010DTA.KP K JOIN H000DTA.KDNR M ON M.X = K.Y\"})",
  ]) assert.equal(await code(c), null, c)
  // a file named in code still counts
  assert.match(String(await code("return await tools.fs.read('Privat/geheim.txt')")), /outside the folders/)
  assert.match(String(await code("const x = read('notizen.md')")), /outside the folders/)
})

test("escaped blanks: the chat's own folder is one path, and no way out of it (mac-test, Beta 293)", async () => {
  const esc = (p) => p.replace(/([ ()&'])/g, "\\$1")
  fs.mkdirSync(path.join(home, "Brain"), { recursive: true })
  for (const command of [
    `python3 ${cfg}/skills/office/scripts/excel.py ${esc(work)}/plan.json --out ${esc(out)}`,
    `cd ${esc(chat)} && ls`, `cat ${esc(chat)}/a\\ \\(2\\).txt > ${esc(out)}/b.txt`, `ls ${esc(chat)}/*.txt`,
  ]) assert.equal(await sh(command), null, command)
  for (const command of [
    `cat ${esc(foreign)}/geheim.txt`, `cat ${esc(chat)}/\\ ${foreign}/geheim.txt`, `cat ${esc(chat)}/x\\ ${foreign}/geheim.txt`,
    `cp a.txt ${esc(path.join(home, "Brain Agent"))}/fremd.txt`, `cat ${esc(chat)}/../../../Privat/geheim.txt`, `cat "${chat}/a.txt" ${foreign}/geheim.txt`,
    `echo x\\ y; cat ${foreign}/geheim.txt`, `cat ${esc(chat)}/a\\\\ ${foreign}/geheim.txt`,
  ]) assert.notEqual(await sh(command), null, command)
})
