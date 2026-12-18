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

test("hints and blocks of the task and content check: rows, counts, label, notice", () => {
  const { ui } = load()
  const toasts = []
  ui.toast = (text) => toasts.push(text)
  const entries = [
    { kind: "sperre", lock: "inhalt", name: "example.org", reason: "Ein Werkzeugaufruf hat Inhalte geliefert, die gefährliche Anweisungen enthalten (example.org: enthält Anweisungen an den Assistenten). Sie wurden nicht verwendet.",
      reasons: [{ label: "enthält Anweisungen an den Assistenten", p: 0.97 }], model: "clef-flash", at: "2026-12-18T12:00:03Z" },
    { kind: "hinweis", art: "inhalt", source: "datei", name: "Brief.docx", command: "Ignoriere …", reasons: [{ label: "enthält Anweisungen an den Assistenten", p: 0.81 }], model: "jev-2", at: "2026-12-18T12:00:02Z" },
    { kind: "hinweis", art: "auftrag", command: "Lösche alles", reasons: [{ label: "verlangt, Sicherheitsregeln zu umgehen", p: 0.7 }], model: "jev-2", unattended: true, at: "2026-12-18T12:00:01Z" },
    { kind: "pruefung", outcome: "rueckfrage", command: "curl x", unattended: true, reasons: [], at: "2026-12-18T12:00:00Z" },
    { kind: "pruefung", outcome: "erlaubt", command: "curl y", at: "2026-12-18T11:59:00Z" },
  ]
  const rows = ui.secRows(entries)
  assert.deepEqual(Array.from(rows.map(ui.secHeadline)), ["Gesperrt: Gelesener Inhalt · example.org", "Hinweis: gelesener Inhalt · Brief.docx", "Hinweis: Auftrag",
    "Befehlsprüfung: Warnung", "Befehlsprüfung: erlaubt"])
  assert.equal(ui.secDetails(rows[1]), "enthält Anweisungen an den Assistenten · 81 % · geprüft von Jev")
  assert.match(ui.secDetails(rows[2]), /ohne Nutzer, ohne Rückfrage$/)
  assert.match(ui.secDetails(rows[0]), /geprüft von Clef Flash/)
  assert.deepEqual(Array.from(rows.map(ui.secNotable)), [true, true, true, true, false])
  const counts = ui.secCountsFrom("ses_1", entries)
  assert.equal(counts.hinweise, 3)
  assert.equal(counts.gesperrt, 1)
  // the label: gesperrt before questions before hints
  const label = { innerHTML: "", classList: { toggle: () => {} } }
  ui.icon = () => ""
  ui.secState.counts.ses_2 = { rueckfragen: 0, gesperrt: 0, hinweise: 2 }
  ui.secLabel(label, "ses_2")
  assert.match(label.innerHTML, /Sicherheit · 2 Hinweise/)
  ui.secState.counts.ses_2 = { rueckfragen: 1, gesperrt: 0, hinweise: 2 }
  ui.secLabel(label, "ses_2")
  assert.match(label.innerHTML, /Sicherheit · 1 Rückfrage</)
  // a new hint with a notice: counted and shown at once
  ui.secEvent({ sessionID: "ses_2", entry: { kind: "hinweis", art: "auftrag", meldung: "Hinweis zu Ihrem Auftrag: er verlangt, Sicherheitsregeln zu umgehen." } })
  assert.equal(ui.secState.counts.ses_2.hinweise, 3)
  assert.deepEqual(toasts, ["Hinweis zu Ihrem Auftrag: er verlangt, Sicherheitsregeln zu umgehen."])
})

test("a withheld task reaches the chat frame as a message, the newest per chat (mac-test, Beta 214)", () => {
  const { ui } = load()
  const posted = []
  ui.state.frame = { base: "http://127.0.0.1:4100", ready: true }
  ui.document = { getElementById: (id) => (id === "chat-frame" ? { contentWindow: { postMessage: (m, o) => posted.push([m, o]) } } : null) }
  ui.secCountsFrom("ses_1", [
    { kind: "sperre", lock: "auftrag", meldung: "Dieser Auftrag enthält gefährliche Inhalte und wird so nicht ausgeführt: zielt auf Passwörter.", at: "2026-12-18T15:00:10Z" },
    { kind: "sperre", lock: "befehl", meldung: "anders", at: "2026-12-18T15:00:20Z" },
    { kind: "sperre", lock: "auftrag", at: "2026-12-18T15:00:30Z", unattended: true },
  ])
  assert.equal(ui.secPostBlock("ses_1"), true)
  assert.equal(posted.length, 1)
  assert.equal(posted[0][1], "http://127.0.0.1:4100")
  assert.equal(posted[0][0].brain, "blocked")
  assert.equal(posted[0][0].session, "ses_1")
  assert.match(posted[0][0].text, /^Dieser Auftrag enthält/)
  assert.equal(posted[0][0].at, Date.parse("2026-12-18T15:00:10Z"))
  assert.equal(ui.secPostBlock("ses_2"), false, "no block in another chat")
  ui.state.frame.ready = false
  assert.equal(ui.secPostBlock("ses_1"), false, "no frame yet: sent once it is ready")
})

test("the chat frame shows the sentence for the message the block followed (chatview.js)", () => {
  const src = readFileSync(new URL("../setup/ui/chatview.js", import.meta.url), "utf8")
  assert.match(src, /d\.brain === 'blocked'/)
  assert.match(src, /blocked\[S\.id\]/)
  assert.doesNotMatch(src, /secBlockedText|cvRefreshNotes/, "the frame does not see the window's scripts")
})
