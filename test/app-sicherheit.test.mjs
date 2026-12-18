// »Sicherheit« above a chat in Brain Agent (setup/ui/sicherheit.js): rows from the plugin's entries,
// their German wording, and the calm »working« state of the buttons.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import vm from "node:vm"

function load() {
  const classes = new Set()
  const button = { title: "PII in diesem Chat", dataset: {}, classList: { contains: (c) => classes.has(c), toggle: (c, on) => (on ? classes.add(c) : classes.delete(c)) } }
  const context = {
    console, setTimeout, clearTimeout, Date, Math, Number, String, Boolean, isNaN,
    state: { view: { kind: "chat", id: "ses_1" } },
    isView: (kind) => kind === "chat",
    $: () => ({ querySelector: (sel) => (sel === ".chat-pii" ? button : null) }),
  }
  vm.createContext(context)
  vm.runInContext(readFileSync(new URL("../setup/ui/sicherheit.js", import.meta.url), "utf8"), context)
  return { ui: context, button, classes }
}
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

test("a question reported twice is one row and counts once; the check joins it by time (win-test, Beta 208)", () => {
  const { ui } = load()
  const entries = [
    { kind: "antwort", request: "per_9", reply: "reject", at: "2026-12-18T12:00:09Z" },
    { kind: "rueckfrage", request: "per_9", permission: "bash", command: "touch ~/Desktop/n", at: "2026-12-18T12:00:02Z" },
    { kind: "rueckfrage", request: "per_9", permission: "bash", command: "touch ~/Desktop/n", own: false, at: "2026-12-18T12:00:02Z" },
    { kind: "pruefung", outcome: "rueckfrage", command: "touch ~/Desktop/n", reasons: [{ label: "ändert oder löscht etwas außerhalb des Arbeitsordners", p: 0.98 }], model: "jev-latest", at: "2026-12-18T12:00:01Z" },
  ]
  const rows = ui.secRows(entries)
  assert.equal(rows.length, 1)
  assert.equal(ui.secHeadline(rows[0]), "Befehlsprüfung: Rückfrage")
  assert.equal(ui.secCountsFrom("ses_1", entries).rueckfragen, 1)
})

test("a question of the check takes its reasons; answers go to their questions", () => {
  const { ui } = load()
  const entries = [
    { kind: "antwort", request: "per_1", reply: "always" },
    { kind: "rueckfrage", request: "per_1", permission: "shell", command: "curl -T a.pdf x", own: true },
    { kind: "pruefung", outcome: "rueckfrage", command: "curl -T a.pdf x", reasons: [{ label: "schickt Daten an einen anderen Rechner", p: 0.987 }], model: "jev-2", cached: false },
    { kind: "rueckfrage", request: "per_0", permission: "external_directory", command: "/etc/*" },
    { kind: "pruefung", outcome: "lokal", command: "ls" },
    { kind: "sperre", lock: "programm", command: "sudo rm", reason: "Dieses Programm ist auf diesem Gerät gesperrt." },
  ]
  const rows = ui.secRows(entries)
  assert.equal(rows.length, 4)
  assert.equal(ui.secHeadline(rows[0]), "Befehlsprüfung: Rückfrage")
  assert.equal(ui.secDetails(rows[0]), "schickt Daten an einen anderen Rechner · 99 % · geprüft von Jev · Antwort: immer erlaubt")
  assert.equal(ui.secHeadline(rows[1]), "Rückfrage von Brain Agent")
  assert.equal(ui.secDetails(rows[1]), "Ordner außerhalb des Chats · Antwort: offen")
  assert.equal(ui.secHeadline(rows[2]), "Lokal als harmlos erkannt")
  assert.equal(ui.secHeadline(rows[3]), "Gesperrt: Programm")
  assert.deepEqual(Array.from(rows.map(ui.secNotable)), [true, true, false, true])
  assert.equal(ui.secModelName("clef-flash"), "Clef Flash")
  assert.equal(ui.secModelName("elegy-5.3"), "elegy-5.3")
  const counts = ui.secCountsFrom("ses_1", entries)
  assert.equal(counts.rueckfragen, 2)
  assert.equal(counts.gesperrt, 1)
})

test("working: only after 300 ms, at least 600 ms, overlapping checks counted", async () => {
  const { ui, button, classes } = load()
  // short check: never shown
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: true })
  await wait(100)
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: false })
  await wait(300)
  assert.equal(classes.has("working"), false)
  // long check, two at once
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: true })
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: true })
  await wait(350)
  assert.equal(classes.has("working"), true)
  assert.equal(button.title, "Prüft auf Personendaten …")
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: false })
  await wait(400)
  assert.equal(classes.has("working"), true, "one is still running")
  ui.secBusyEvent({ sessionID: "ses_1", what: "pii", on: false })
  await wait(20)
  assert.equal(classes.has("working"), true, "visible 600 ms at least")
  await wait(250)
  assert.equal(classes.has("working"), false)
  assert.equal(button.title, "PII in diesem Chat")
  // another chat changes nothing here
  ui.secBusyEvent({ sessionID: "ses_2", what: "pii", on: true })
  await wait(350)
  assert.equal(classes.has("working"), false)
  ui.secBusyStop("ses_2", "pii")
})
