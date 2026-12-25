// Fewer questions before deleting and moving (src/rueckfrage.js, docs/plan-rueckfragen.md stage 1):
// what cannot be lost goes through, what would be lost is copied into the wastebasket first.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("zugang.js") + "\n" + read("postfach.js") + "\n" + read("programme.js") + "\n" + read("rueckfrage.js") +
  "\n({ rueDecide, rueParse, rueKeep, rueTidy, rueOverwrites, rueOverwriteMessage, zugVariables, zugSame })", { Buffer, Date })

const setup = () => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "rue-")))
  const chat = path.join(root, "Projekt")
  const work = path.join(chat, ".opencode", "work", "ses_1")
  fs.mkdirSync(work, { recursive: true })
  fs.writeFileSync(path.join(chat, "Bericht.docx"), "alt")
  fs.writeFileSync(path.join(chat, "Notiz.txt"), "alt")
  fs.mkdirSync(path.join(chat, "leer"))
  fs.mkdirSync(path.join(chat, "voll"))
  fs.writeFileSync(path.join(chat, "voll", "a.txt"), "a")
  fs.writeFileSync(path.join(work, "inspect.py"), "x")
  return { root, chat, work }
}
const vars = lib.zugVariables({}, os.homedir())
const decide = (where, resources, since = 0, extra = {}) => lib.rueDecide({ action: "shell", effect: "ask", resources, ...extra },
  { directory: where.chat, vars, fs, windows: false, places: [path.join(where.root, "tmp")], since })

test("nothing to lose: the work folder, own places, things the chat made, empty folders, moves to a free place", () => {
  const w = setup()
  const W = w.work
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, [`mv ${W}/inspect.py ${W}/check.py`]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, [`rm -f ${W}/inspect.py`, "ls -la"]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["rm -rf .opencode/files"]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, [`rm ${w.root}/tmp/x.csv`]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["rmdir leer"]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["mv Bericht.docx Archiv-Bericht.docx"]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["mv Bericht.docx voll"]))), { backup: [] })
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["rm gibt-es-nicht.txt"]))), { backup: [] })
  // made after the chat began
  const before = Date.now() - 60000
  fs.writeFileSync(path.join(w.chat, "Ergebnis.xlsx"), "neu")
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["rm Ergebnis.xlsx"], before))), { backup: [] })
  // what existed before: kept first
  assert.deepEqual(JSON.parse(JSON.stringify(decide(w, ["rm Bericht.docx"], Date.now() + 60000))).backup, [lib.zugSame(path.join(w.chat, "Bericht.docx"))])
})

test("what would be lost is kept: deleted files, a full folder, an overwritten target, a pattern", () => {
  const w = setup()
  const later = Date.now() + 60000   // the chat »began« after everything here: nothing counts as made by it
  const same = (file) => lib.zugSame(path.join(w.chat, file))
  assert.deepEqual([...decide(w, ["rm Bericht.docx Notiz.txt"], later).backup], [same("Bericht.docx"), same("Notiz.txt")])
  assert.deepEqual([...decide(w, ["rmdir voll"], later).backup], [same("voll")])
  assert.deepEqual([...decide(w, ["rm -r voll"], later).backup], [same("voll")])
  assert.deepEqual([...decide(w, ["mv Notiz.txt Bericht.docx"], later).backup], [same("Bericht.docx")])
  assert.deepEqual([...decide(w, ["rm *.txt"], later).backup], [same("notiz.txt")])
  assert.deepEqual([...decide(w, ["Remove-Item -Path Notiz.txt -Force"], later).backup], [same("Notiz.txt")])
  assert.deepEqual([...decide(w, ["Move-Item Notiz.txt -Destination Bericht.docx"], later).backup], [same("Bericht.docx")])
})

test("the question stays where it cannot be worked out", () => {
  const w = setup()
  assert.equal(decide(w, ["cd voll", "rm a.txt"]), null)
  assert.equal(decide(w, ["rm $ZIEL/x"]), null)
  assert.equal(decide(w, ["rm */a.txt"]), null)
  assert.equal(decide(w, ["find . -name '*.tmp' -delete"]), null)
  assert.equal(decide(w, ["git clean -fdx"]), null)
  assert.equal(decide(w, ["rm"]), null)
  assert.equal(decide(w, ["rm a,b"]), null)
  assert.equal(decide(w, ["mv a.txt b.txt Bericht.docx"]), null)   // several into a file
  assert.equal(decide(w, ["rm Bericht.docx"], 0, { metadata: { reason: "eval" } }), null)
  assert.equal(decide(w, ["ls -la"]), null)                         // nothing to decide
  assert.equal(lib.rueDecide({ action: "shell", effect: "allow", resources: ["rm x"] }, { directory: w.chat, vars, fs }), null)
  assert.equal(lib.rueDecide({ action: "read", effect: "ask", resources: ["x"] }, { directory: w.chat, vars, fs }), null)
  assert.equal(lib.rueDecide({ action: "shell", effect: "ask", resources: ["rm x"] }, { directory: "", vars, fs }), null)
})

test("the wastebasket keeps a copy with its list, and old days go", () => {
  const w = setup()
  const bin = path.join(w.root, "papierkorb")
  const files = [lib.zugSame(path.join(w.chat, "Bericht.docx")), lib.zugSame(path.join(w.chat, "voll"))]
  const folder = lib.rueKeep(files, { fs, root: bin, windows: false, sessionID: "ses_1", command: "rm -r Bericht.docx voll", now: Date.UTC(2026, 11, 16, 12) })
  assert.ok(folder && fs.readdirSync(folder).includes("1-Bericht.docx") && fs.existsSync(path.join(folder, "2-voll", "a.txt")))
  const list = JSON.parse(fs.readFileSync(path.join(folder, "liste.json"), "utf8"))
  assert.equal(list.chat, "ses_1")
  assert.equal(list.dateien.length, 2)
  assert.equal(list.dateien[0].ort, path.join(w.chat, "Bericht.docx"))
  // a second keeping in the same second gets its own folder
  const second = lib.rueKeep(files.slice(0, 1), { fs, root: bin, windows: false, now: Date.UTC(2026, 11, 16, 12) })
  assert.notEqual(second, folder)
  // a copy that fails leaves nothing and says so
  assert.equal(lib.rueKeep([lib.zugSame(path.join(w.chat, "gibt-es-nicht"))], { fs, root: bin, windows: false }), null)
  fs.mkdirSync(path.join(bin, "2026-10-01"), { recursive: true })
  lib.rueTidy(fs, bin, Date.UTC(2026, 11, 16, 12))
  assert.equal(fs.existsSync(path.join(bin, "2026-10-01")), false)
  assert.ok(fs.existsSync(folder))
})

test("too much to keep: the question stays", () => {
  const w = setup()
  const big = path.join(w.chat, "gross")
  fs.mkdirSync(big)
  for (let i = 0; i < 5002; i++) fs.writeFileSync(path.join(big, `f${i}`), "")
  assert.equal(decide(w, ["rm -r gross"], Date.now() + 60000), null)
})

test("copying over a file of the user is named (mac-test, Beta 303: cp over the template)", () => {
  const w = setup()
  const later = Date.now() + 60000
  fs.writeFileSync(path.join(w.chat, "neu x.docx"), "neuer Stand")
  fs.writeFileSync(path.join(w.chat, "gleich.docx"), "alt")
  fs.mkdirSync(path.join(w.chat, "quelle"))
  fs.writeFileSync(path.join(w.chat, "quelle", "a.txt"), "anders")
  const same = (file) => lib.zugSame(path.join(w.chat, file))
  const over = (command, since = later) => [...lib.rueOverwrites(command, { directory: w.chat, vars, fs, windows: false, places: [path.join(w.root, "tmp")], since })]
  const report = [same("Bericht.docx")]
  for (const command of ['cp "neu x.docx" Bericht.docx', "cp neu\\ x.docx ./Bericht.docx", `/bin/cp -f 'neu x.docx' "${w.chat}/Bericht.docx"`,
    'cd voll && cp "../neu x.docx" ../Bericht.docx', 'ZIEL="Bericht.docx"\ncp "neu x.docx" "$ZIEL"', "python3 a.py\ncp gibt-es-noch-nicht.docx Bericht.docx",
    'cp "$UNBEKANNT" Bericht.docx', `bash -c "cp Notiz.txt gleich.docx; cp quelle/a.txt Bericht.docx"`, 'Copy-Item "neu x.docx" -Destination Bericht.docx -Force',
    'cp "neu x.docx" Bericht.docx 2>/dev/null || echo nein'])
    assert.deepEqual(over(command), report, command)
  assert.deepEqual(over("cp quelle/a.txt voll/"), [same("voll/a.txt")])
  assert.deepEqual(over("cp quelle/*.txt voll"), [same("voll/a.txt")])
  assert.deepEqual(over("cp -t voll quelle/a.txt"), [same("voll/a.txt")])
  assert.deepEqual(over("cp -R quelle/ voll"), [same("voll/a.txt")])
  assert.deepEqual(over("cp -R quelle/. voll"), [same("voll/a.txt")])
  assert.equal(lib.rueOverwriteMessage(report, fs, false), "Brain Agent möchte die vorhandene Datei »Bericht.docx« überschreiben.")
  assert.equal(lib.rueOverwriteMessage([same("Bericht.docx"), same("Notiz.txt")], fs, false), "Brain Agent möchte 2 vorhandene Dateien überschreiben: »Bericht.docx« und »Notiz.txt«.")
  // nothing replaced, nothing lost, or not to be worked out: as before
  for (const command of ['cp "neu x.docx" Kopie.docx', "cp Bericht.docx voll", "cp -R quelle voll", "cp -n quelle/a.txt Bericht.docx", "cp gleich.docx Bericht.docx",
    "cp Bericht.docx Bericht.docx", 'cp a "$ZIEL"', "cd $WO && cp quelle/a.txt Bericht.docx", `cp quelle/a.txt ${w.work}/inspect.py`, "echo cp quelle/a.txt Bericht.docx",
    "grep -c cp Bericht.docx", "cp", "cp Bericht.docx"])
    assert.deepEqual(over(command), [], command)
  // made in this chat
  assert.deepEqual(over("cp quelle/a.txt Bericht.docx", Date.now() - 60000), [])
})
