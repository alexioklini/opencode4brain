// The approval of a draft of brain-mail (src/core.js, »Mail und Kalender: the approval«): what the
// window shows, the file it writes for a change, its release and how it runs brain-mail. Fakes only:
// no brain-mail, no Mail, no Outlook.
import assert from "node:assert/strict"
import crypto from "node:crypto"
import { EventEmitter } from "node:events"
import { readFileSync } from "node:fs"
import test from "node:test"
import vm from "node:vm"

const source = readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
const core = vm.runInNewContext(source + `\n({ MAIL_EVENT, MAIL_TEXT, mailWaitingDrafts, mailApprovalView, mailDraftFile, mailPeople, mailWindowToken,
  mailPaths, createMailOutbox, mailWithout, PII_RPC })`, { Buffer })
const plain = (value) => JSON.parse(JSON.stringify(value))

const VIEW = {
  id: "a-0123456789abcdef", status: "wartet", art: "mail-antworten", grund: "Nicht alle Empfänger stehen auf der Freigabeliste.",
  empfaenger: ["erika@firma.example", "max@partner.example"], hash: "h1",
  inhalt: { art: "mail-antworten", bezug: "x", bezug_betreff: "Angebot Mai", cc: ["chef@firma.example"], betreff: "AW: Angebot Mai",
    text: "Hallo Erika,\n\ndanke.", anhaenge: [{ pfad: "/tmp/a.pdf", name: "a.pdf", groesse: 3 }] },
}

test("the event is part of the plugin's events", () => {
  assert.equal(core.MAIL_EVENT, "rpc.opencode4brain.mail")
  assert.ok(core.PII_RPC.events.mail)
})

test("a waiting draft is found in a tool's result, in whatever shape it comes", () => {
  const line = JSON.stringify({ ok: true, gesendet: false, freigabe: "wartet", entwurf: "a-0123456789abcdef" })
  assert.deepEqual(plain(core.mailWaitingDrafts(line)), ["a-0123456789abcdef"])
  assert.deepEqual(plain(core.mailWaitingDrafts({ output: line + "\n" + line })), ["a-0123456789abcdef"], "inside an object, each once")
  assert.deepEqual(plain(core.mailWaitingDrafts(JSON.stringify({ ok: true, gesendet: true, entwurf: "a-0123456789abcdef" }))), [], "sent: nothing waits")
  assert.deepEqual(plain(core.mailWaitingDrafts('{"freigabe":"wartet","entwurf":"../../x"}')), [], "only ids of the outbox")
})

test("the dialog shows recipients, subject, attachments and text in plain words", () => {
  const view = core.mailApprovalView(VIEW)
  assert.equal(view.title, "Antwort senden?")
  assert.deepEqual(plain(view.rows), [
    { label: "Empfänger", value: "erika@firma.example, max@partner.example" },
    { label: "Antwort auf", value: "Angebot Mai" },
    { label: "Betreff", value: "AW: Angebot Mai" },
    { label: "Warum", value: "Nicht alle Empfänger stehen auf der Freigabeliste." },
  ])
  assert.equal(view.text, "Hallo Erika,\n\ndanke.")
  assert.deepEqual(plain(view.attachments), [{ key: "own:0", name: "a.pdf", size: "1 KB", note: "" }])
  assert.ok(!JSON.stringify(view).includes("a-0123"), "no id")
  const invite = core.mailApprovalView({ art: "termin-neu", empfaenger: ["a@firma.example", "raum@firma.example"],
    inhalt: { art: "termin-neu", betreff: "Kreditausschuss", beginn: "2031-03-11T10:00:00+01:00", ende: "2031-03-11T11:30:00+01:00", ort: "Wien", raeume: ["raum@firma.example"] } })
  assert.equal(invite.title, "Einladung senden?")
  assert.deepEqual(plain(invite.rows.map((row) => row.label)), ["Empfänger", "Betreff", "Wann", "Ort", "Räume"])
  assert.equal(invite.rows[2].value, "Di, 11.03.2031, 10:00 – 11:30")
  assert.equal(core.mailApprovalView({ inhalt: { art: "termin-antwort", antwort: "absage" } }).title, "Absage senden?")
})

test("a change goes back to brain-mail as a file of its kind", () => {
  assert.equal(core.mailDraftFile(VIEW, { betreff: "AW: Angebot Juni", text: "Neu" }),
    "Cc: chef@firma.example\nBetreff: AW: Angebot Juni\nAnhang: /tmp/a.pdf\n\nNeu\n")
  assert.equal(core.mailDraftFile({ inhalt: { art: "termin-neu", betreff: "Urlaub", beginn: "2031-03-11T00:00:00+01:00", ende: "2031-03-14T00:00:00+01:00", ganztags: true } }),
    "Betreff: Urlaub\nBeginn: 2031-03-11\nEnde: 2031-03-14\nGanztags: ja\n\n\n")
  assert.equal(core.mailDraftFile({ inhalt: { art: "termin-antwort", text: "Leider nicht" } }), "\n\nLeider nicht\n")
  assert.deepEqual(plain(core.mailPeople("a@x.example; Erika <e@y.example>,\n")), ["a@x.example", "Erika <e@y.example>"])
})

test("the window's release is brain-mail's kind »fenster«, without a subject", () => {
  const key = Buffer.alloc(32, 7)
  const token = core.mailWindowToken(crypto.createHmac, key, 1_800_000_000_000)
  const expiry = 1_800_000_300
  const mac = crypto.createHmac("sha256", key).update("brain-mail-freigabe\nfenster\n\n" + expiry).digest("hex")
  assert.equal(token, "fenster." + expiry + "." + mac)
})

// A stand-in for brain-mail: records arguments and environment, answers what `answers` says.
function fakeSpawn(calls, answers) {
  return (program, args, options) => {
    calls.push({ program, args, env: options.env })
    const child = new EventEmitter()
    child.stdout = new EventEmitter()
    child.stdout.setEncoding = () => {}
    child.kill = () => {}
    setImmediate(() => {
      child.stdout.emit("data", JSON.stringify(answers(args)) + "\n")
      child.emit("close", 0)
    })
    return child
  }
}

test("the outbox runs brain-mail with a fresh release and the hash it showed", async () => {
  const calls = []
  const temp = []
  const outbox = core.createMailOutbox({
    spawn: fakeSpawn(calls, (args) => (args[1] === "zeigen" ? VIEW : args[1] === "senden" && args[4] !== "h1" ? { ok: false, fehler: "Geändert." } : { ok: true })),
    readFile: () => "ab".repeat(32) + "\n",
    writeTemp: (text) => { temp.push(text); return "/tmp/entwurf.txt" },
    remove: (file) => temp.push("weg " + file),
    createHmac: crypto.createHmac, env: { HOME: "/Users/x", BRAIN_MAIL_FREIGABE: "chat.1.alt" }, home: "/Users/x", platform: "darwin", now: () => 1_800_000_000_000,
  })
  assert.equal((await outbox.show(VIEW.id)).hash, "h1")
  assert.equal(calls[0].program, "/Users/x/.config/opencode/mail-kalender/bin/brain-mail")
  assert.deepEqual(plain(calls[0].args), ["ausgang", "zeigen", VIEW.id, "--ausgabe", "-"])
  assert.match(calls[0].env.BRAIN_MAIL_FREIGABE, /^fenster\.1800000300\.[0-9a-f]{64}$/, "its own release, not the chat's")
  await outbox.send(VIEW.id, "h1")
  assert.deepEqual(plain(calls[1].args), ["ausgang", "senden", VIEW.id, "--hash", "h1", "--ausgabe", "-"])
  await assert.rejects(outbox.send(VIEW.id, "h0"), /Geändert/)
  await outbox.change(VIEW.id, "Betreff: x\n\ny\n")
  assert.deepEqual(plain(calls[3].args), ["ausgang", "aendern", VIEW.id, "--datei", "/tmp/entwurf.txt", "--ausgabe", "-"])
  assert.deepEqual(temp, ["Betreff: x\n\ny\n", "weg /tmp/entwurf.txt"], "the file is gone after the change")
  assert.deepEqual(plain(calls[4].args.slice(0, 2)), ["ausgang", "zeigen"], "and shown again")
  await outbox.drop(VIEW.id)
  assert.deepEqual(plain(calls[5].args.slice(0, 3)), ["ausgang", "verwerfen", VIEW.id])
  await assert.rejects(outbox.show("../x"), /Nicht gesendet/)
  assert.equal(core.mailPaths({ APPDATA: "C:\\x" }, "C:\\Users\\x", "win32").program, "C:\\Users\\x\\.config\\opencode\\mail-kalender\\bin\\brain-mail.exe")
  // without the secret: nothing runs
  const none = core.createMailOutbox({ spawn: fakeSpawn(calls, () => ({ ok: true })), readFile: () => "", createHmac: crypto.createHmac, env: {}, home: "/x", platform: "darwin" })
  await assert.rejects(none.show(VIEW.id), /nicht eingerichtet/)
})

test("attachments: each with name, size and why to look; one can be taken away before sending", () => {
  const view = { art: "mail-weiterleiten", empfaenger: ["max@partner.example"], inhalt: { art: "mail-weiterleiten", an: ["max@partner.example"],
    anhaenge: [{ pfad: "/u/ausgaben/angebot.pdf", name: "angebot.pdf", groesse: 1258291, pruefen: "" },
      { pfad: "/u/Library/Caches/opencode4brain/mail/lesen-1.json", name: "lesen-1.json", groesse: 900, pruefen: "ergebnisse" },
      { pfad: "/tmp/fremd.xlsx", name: "fremd.xlsx", groesse: 4000, pruefen: "ausserhalb" }],
    originale: [{ name: "vertrag.pdf", groesse: 2048 }, { name: "logo.png", groesse: 100 }], ohne_original: ["logo.png"] } }
  assert.deepEqual(plain(core.mailApprovalView(view).attachments), [
    { key: "own:0", name: "angebot.pdf", size: "1,2 MB", note: "" },
    { key: "own:1", name: "lesen-1.json", size: "1 KB", note: "stammt aus Mail und Kalender (Inhalt anderer Mails)" },
    { key: "own:2", name: "fremd.xlsx", size: "4 KB", note: "liegt nicht in den Ordnern dieses Chats" },
    { key: "orig:vertrag.pdf", name: "vertrag.pdf", size: "2 KB", note: "aus der weitergeleiteten Mail" },
  ])
  assert.equal(core.mailDraftFile(view, core.mailWithout(view, "own:1")),
    "An: max@partner.example\nAnhang: /u/ausgaben/angebot.pdf\nAnhang: /tmp/fremd.xlsx\nOhne-Anhang: logo.png\n\n\n")
  assert.equal(core.mailDraftFile(view, core.mailWithout(view, "orig:vertrag.pdf")).split("\n").filter((l) => l.startsWith("Ohne-Anhang")).join("|"),
    "Ohne-Anhang: logo.png|Ohne-Anhang: vertrag.pdf")
  const event = { inhalt: { art: "termin-neu", betreff: "Kreditausschuss", beginn: "2031-03-11T10:00:00+01:00", anhaenge: [{ pfad: "/u/agenda.docx", name: "agenda.docx", groesse: 10 }] } }
  assert.match(core.mailDraftFile(event), /\nAnhang: \/u\/agenda\.docx\n/)
})
