// Belege (src/belege.js): sentences, figures and the guard, passages (BM25), the quote with its
// place, and the whole check of a turn against a fake router and a fake vault.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("inhalte.js") + "\n" + read("belege.js") + "\n({ belOwnProduct, belCommandDocs, belCitations, belShellSources, belStatements, belCheckCitation, belCitedStatus, belSentences, belFacts, belPrueferModel, belRoundSources, belTaskText, belCitation, belCiteStatus, belGuard, belCandidates, belQuote, belVerdict, belSummary, belAnswer, belWritten, belObviousClaim, belSimilar, belFactCandidate, belEarlier, belFindAnswer, belPrueferCommandOk, belInstallAgent, belTaskLine, belYearNote, belNamed, belNamedParts, belVerbatim, belPageBreaks, belHelperOrigin, belFileBlocks, belCounts, belVorpruefung, belSkillUsed, belChatFiles, belStoredRequest, belSourceHint, belFactPool, belFromPool, createBelege, createBelegelog })",
  { Promise, process, setTimeout, clearTimeout, AbortController, URL, Map, Set })
const plain = (v) => JSON.parse(JSON.stringify(v))

// ---------- pieces ----------

test("sentences: no code, headings, questions or courtesies; ordinals and abbreviations stay inside", () => {
  const s = lib.belSentences([
    "## Ergebnis",
    "Der Umsatz stieg 2026 auf 4,35 Mio. Euro und lag damit z. B. über dem Plan.",
    "Die Sitzung ist am 15. März 2026 geplant.",
    "```", "print('nicht zählen.')", "```",
    "| Kennzahl | Wert |", "|---|---|", "| Zinsergebnis | 1.250 Tsd. € |",
    "Soll ich noch etwas nachsehen?",
    "Gerne erstelle ich dazu eine Tabelle.",
  ].join("\n"))
  assert.deepEqual(plain(s), [
    "Der Umsatz stieg 2026 auf 4,35 Mio. Euro und lag damit z. B. über dem Plan.",
    "Die Sitzung ist am 15. März 2026 geplant.",
    "Zinsergebnis – 1.250 Tsd. €.",
  ])
})

test("figures: German numbers, scales, units, dates", () => {
  const f = plain(lib.belFacts("4,35 Mio. €, 1.250 Tsd., 12 %, -2 %, 15.12.2026, März 2026, im Jahr 2025, Q1"))
  const nums = f.filter((x) => x.kind === "zahl")
  assert.deepEqual(nums.map((x) => [x.value, x.scale, x.unit]), [[4350000, "mio", "eur"], [1250000, "tsd", ""], [12, "", "%"], [-2, "", "%"], [2025, "", ""]])
  assert.deepEqual(f.filter((x) => x.kind === "datum"), [{ kind: "datum", day: 15, month: 12, year: 2026 }, { kind: "datum", month: 3, year: 2026 }])
  assert.equal(lib.belFacts("[[PERSON_1]] in Q1").length, 0)
})

test("guard: every figure of the claim in the passage, Tsd. never for Mio., rounding by one unit of the last digit", () => {
  const passage = "Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro (+11,5 %) bis zum 15. März 2026."
  assert.equal(lib.belGuard("Der Umsatz lag bei 4,35 Mio. Euro.", passage), true)
  assert.equal(lib.belGuard("Der Umsatz lag bei 4.350 Tsd. Euro.", passage), true)    // the same amount
  assert.equal(lib.belGuard("Der Umsatz lag bei 4,35 Tsd. Euro.", passage), false)    // measured: Clef said »supported«
  assert.equal(lib.belGuard("Der Umsatz lag bei 4,53 Mio. Euro.", passage), false)
  assert.equal(lib.belGuard("Der Umsatz stieg um 12 %.", passage), true)              // 11,5 rounds to 12
  assert.equal(lib.belGuard("Der Umsatz stieg um 11 %.", passage), true)
  assert.equal(lib.belGuard("Der Umsatz stieg um 10 %.", passage), false)
  assert.equal(lib.belGuard("Der Umsatz stieg um 11,4 %.", passage), true)    // one unit of the last digit
  assert.equal(lib.belGuard("Der Umsatz stieg um 11,3 %.", passage), false)
  assert.equal(lib.belGuard("Termin ist der 15. Mai 2026.", passage), false)
  assert.equal(lib.belGuard("Termin ist Mitte März.", passage), true)
  assert.equal(lib.belGuard("Der Umsatz stieg 2025.", passage), false)
  assert.equal(lib.belGuard("Der Umsatz stieg deutlich.", passage), true)              // nothing to compare
})

test("candidates: same figures first, then BM25; nothing without any match", () => {
  const sources = [
    { id: "q0", text: "Einleitung zum Bericht.\n\nDie Refinanzierung wurde teurer, weil die Zinsen stiegen.\n\nDer Umsatz stieg auf 4,35 Mio. Euro." },
    { id: "q1", text: "Die Filiale in Linz bleibt geöffnet." },
  ]
  const c = lib.belCandidates("Der Umsatz betrug 4,35 Mio. Euro.", sources)
  assert.equal(c[0].source, "q0")
  assert.match(c[0].text, /4,35 Mio/)
  assert.ok(c.length <= 2)
  const r = lib.belCandidates("Die Refinanzierung ist teurer geworden.", sources)
  assert.match(r[0].text, /Refinanzierung/)
  assert.deepEqual(plain(lib.belCandidates("Quantenphysik ist faszinierend.", sources)), [])
})

test("quote: the source's sentence with line, page (form feed) and sheet", () => {
  const src = "Seite eins.\fZweite Seite, erste Zeile.\nIm Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.\nEnde."
  const q = lib.belQuote("Der Umsatz stieg 2026 auf 4,35 Mio. Euro.", src, null)
  assert.equal(q.text, "Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.")
  assert.equal(q.line, 2)
  assert.equal(q.page, 2)
  // a line number the read tool put in front, and the sheet of a spreadsheet's text version
  const read = "00001| ## Q1\n00002| \n00003| | Summe | 1.250 |\n00004| | Anteil | 101 % |"
  const r = lib.belQuote("Die Summe beträgt 1.250.", read, null)
  assert.equal(r.line, 3)
  assert.equal(r.sheet, "Q1")
  // literal
  const l = lib.belQuote("Die Filiale in Linz bleibt geöffnet.", "Text davor. Die Filiale in Linz bleibt geöffnet. Danach.", null)
  assert.equal(l.wortlaut, "woertlich")
})

test("verdict: belegt only with the guard and p ≥ 0.8; contradiction from 0.6 (live measurement); unsure is »ohne Beleg«", () => {
  const r = (choice, p) => ({ choice, p: { gestuetzt: 0, widersprochen: 0, nicht_erwaehnt: 0, [choice]: p } })
  assert.equal(lib.belVerdict(r("gestuetzt", 0.9), true), "belegt")
  assert.equal(lib.belVerdict(r("gestuetzt", 0.9), false), "ohne")
  assert.equal(lib.belVerdict(r("gestuetzt", 0.7), true), "ohne")
  assert.equal(lib.belVerdict(r("widersprochen", 0.75), true), "widerspruch")
  assert.equal(lib.belVerdict(r("widersprochen", 0.65), true), "widerspruch")
  assert.equal(lib.belVerdict(r("widersprochen", 0.55), true), "ohne")
  assert.equal(lib.belVerdict(r("nicht_erwaehnt", 0.9), true), "ohne")
  assert.equal(lib.belVerdict(undefined, true), "ohne")
  assert.equal(lib.belSummary({ status: "fertig", counts: { belegt: 3, ohne: 1, widerspruch: 1 } }), "3 belegt · 1 ohne Beleg · 1 Widerspruch")
  assert.equal(lib.belSummary({ status: "nicht-geprueft" }), "nicht geprüft")
})

test("answer of the last turn from the stored chat (v2 and v1 shapes); written files of the turn", () => {
  const v2 = [{ type: "user", id: "m1" }, { type: "assistant", id: "m2", content: [{ type: "text", text: "Ich lese." }, { type: "tool", name: "read" }] },
    { type: "assistant", id: "m3", content: [{ type: "text", text: "Der Umsatz stieg." }] }]
  assert.deepEqual(plain(lib.belAnswer(v2)), { messageID: "m3", text: "Der Umsatz stieg." })
  const v1 = [{ info: { role: "user", id: "a" } }, { info: { role: "assistant", id: "b" }, parts: [{ type: "text", text: "Fertig." }] }]
  assert.equal(lib.belAnswer(v1).messageID, "b")
  assert.equal(lib.belAnswer([{ type: "user" }]), null)
  const req = { messages: [{ role: "user", content: "x" }, { role: "assistant", content: [{ type: "tool-call", id: "1", name: "write", input: { filePath: "/w/a.xlsx" } }, { type: "tool-call", id: "2", name: "read", input: { filePath: "/w/b.md" } }] }] }
  assert.deepEqual(plain(lib.belWritten(req)), ["/w/a.xlsx"])
})

// ---------- the whole turn ----------

const SOURCE = "Quartalsbericht\n\nIm Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.\n\nDer Zins lag bei 10 %.\n\nVerantwortlich ist [[PERSON_1]]."
const request = (sources = [SOURCE]) => ({
  sessionID: "ses_1",
  messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Fasse den Bericht zusammen." }] },
    { role: "assistant", content: sources.map((_, n) => ({ type: "tool-call", id: "c" + n, name: "read", input: { filePath: "/w/bericht" + n + ".md" } })) },
    { role: "tool", content: sources.map((text, n) => ({ type: "tool-result", id: "c" + n, name: "read", result: { type: "text", value: text } })) },
  ],
})
const ANSWER = "Der Umsatz stieg 2026 auf 4,35 Mio. Euro. Der Zins lag bei 20 %. Die Lage ist insgesamt stabil. Verantwortlich ist Hans Peter Wimmer. Soll ich mehr dazu schreiben?"

function fakeRouter(over = {}) {
  const calls = []
  const request = async (body) => {
    calls.push(JSON.parse(JSON.stringify(body)))
    if (over.status) return { status: over.status, body: null }
    if (over.off) return { status: 200, body: { decision: "off", results: {} } }
    if (over.delay) await new Promise((r) => setTimeout(r, over.delay))
    const results = {}
    for (const it of body.items) {
      if (body.kind === "aussagen") results[it.id] = { p: /stabil/.test(it.text) ? 0.3 : 0.9 }
      else {
        const choice = /20 %/.test(it.claim) ? "widersprochen" : "gestuetzt"
        results[it.id] = { choice, p: { gestuetzt: choice === "gestuetzt" ? 0.93 : 0.03, widersprochen: choice === "widersprochen" ? 0.88 : 0.02, nicht_erwaehnt: 0.04 } }
      }
    }
    return { status: 200, body: { decision: "ok", results } }
  }
  return { calls, request }
}

function setup({ router = fakeRouter(), clear = false, mask, answer = ANSWER, extra = {} } = {}) {
  const logged = [], emitted = []
  const belege = lib.createBelege({
    request: router.request,
    messages: async () => [{ type: "user", id: "u1" }, { type: "assistant", id: "msg_9", content: [{ type: "text", text: answer }] }],
    clear: async () => clear,
    // the vault: the name becomes its placeholder; full search in clear chats
    mask: mask || (async (_, texts) => texts.map((t) => t.replace("Hans Peter Wimmer", "[[PERSON_1]]"))),
    restore: async (_, texts) => texts.map((t) => t.replace("[[PERSON_1]]", "Hans Peter Wimmer")),
    log: (id, entry) => logged.push([id, plain(entry)]),
    emit: (id, data) => emitted.push([id, plain(data)]),
    ...extra,
  })
  return { belege, logged, emitted, router }
}

test("a turn with a source: claims, support, guard, quote with place; only masked text goes out", async () => {
  const { belege, logged, router } = setup()
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.status, "fertig")
  assert.equal(entry.messageID, "msg_9")
  assert.deepEqual(entry.counts, { belegt: 2, ohne: 0, widerspruch: 1 })
  assert.equal(entry.summary, "2 belegt · 1 Widerspruch")
  const [umsatz, zins, person] = entry.aussagen
  assert.equal(umsatz.status, "belegt")
  assert.equal(umsatz.quote.text, "Im Jahr 2026 stieg der Umsatz auf 4,35 Mio. Euro.")
  assert.equal(umsatz.quote.line, 3)
  assert.equal(umsatz.quote.path, "/w/bericht0.md")
  assert.equal(zins.status, "widerspruch")
  assert.equal(zins.quote.text, "Der Zins lag bei 10 %.")
  // shown with the real name again (on this device), sent with the placeholder only
  assert.equal(person.text, "Verantwortlich ist Hans Peter Wimmer.")
  assert.equal(person.quote.text, "Verantwortlich ist Hans Peter Wimmer.")
  const sent = JSON.stringify(router.calls)
  assert.ok(!sent.includes("Wimmer") && sent.includes("[[PERSON_1]]"))
  // the sentence with figures is a claim without asking; only the other one is asked; questions never
  assert.deepEqual(router.calls[0], { kind: "aussagen", items: [{ id: "s2", text: "Die Lage ist insgesamt stabil." }] })
  assert.equal(router.calls[1].kind, "stuetzt")
  assert.equal(router.calls[1].items.length, 3)
  assert.ok(router.calls[1].items.every((it) => it.passages.length >= 1 && it.passages.length <= 2))
  assert.equal(logged.length, 1)
})

test("a clear-text chat (local model, no protection): the vault masks answer and sources first", async () => {
  const seen = []
  const { belege, router } = setup({ clear: true, mask: async (_, texts, clear) => { seen.push(clear); return texts.map((t) => t.replaceAll("Hans Peter Wimmer", "[[PERSON_1]]")) } })
  await belege.remember(request([SOURCE.replace("[[PERSON_1]]", "Hans Peter Wimmer")]))
  const entry = await belege.finished("ses_1")
  assert.equal(entry.status, "fertig")
  assert.deepEqual(seen, [true])
  assert.ok(!JSON.stringify(router.calls).includes("Wimmer"))
})

test("the vault fails: nothing is sent, »nicht geprüft«", async () => {
  const { belege, router, logged } = setup({ clear: true, mask: async () => { throw new Error("vault down") } })
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.status, "nicht-geprueft")
  assert.equal(entry.summary, "nicht geprüft")
  assert.equal(router.calls.length, 0)
  assert.equal(logged[0][1].status, "nicht-geprueft")
})

test("router errors and the time limit: »nicht geprüft«, never »belegt«", async () => {
  for (const router of [fakeRouter({ status: 503 }), fakeRouter({ delay: 300 })]) {
    const { belege } = setup({ router, extra: { timeoutMs: 100 } })
    await belege.remember(request())
    const started = Date.now()
    const entry = await belege.finished("ses_1")
    // a router error: the answer »nicht geprüft«; the time limit: what came back counts, the rest of
    // the claims »nicht geprüft« (»Alle prüfen« can check them later)
    if (entry.status === "fertig") {
      assert.ok(entry.aussagen.length > 0 && entry.aussagen.every((c) => c.status === "offen"))
      assert.equal(entry.geprueft, 0)
      assert.equal(entry.gesamt, entry.aussagen.length)
    } else assert.equal(entry.status, "nicht-geprueft")
    assert.ok(Date.now() - started < 1000 + 1500)
  }
})

test("switched off in the router (no check model): nothing is written", async () => {
  const { belege, logged } = setup({ router: fakeRouter({ off: true }) })
  await belege.remember(request())
  assert.equal(await belege.finished("ses_1"), null)
  assert.equal(logged.length, 0)
})

test("no source in the chat and no fact candidates: no router call, no entry; inactive: nothing remembered", async () => {
  const { belege, router, logged } = setup({ answer: "Gerne. Das klingt nach einem guten Plan, wir können das so machen." })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", content: "Hallo" }] })
  assert.equal(await belege.finished("ses_1"), null)
  assert.equal(router.calls.length + logged.length, 0)
  const off = setup({ extra: { active: async () => false } })
  await off.belege.remember(request())
  assert.equal(await off.belege.finished("ses_1"), null)
  assert.equal(off.router.calls.length, 0)
})

test("fact filter: digits, dates, €, %, §, names; plain chat sentences not", () => {
  for (const yes of ["Der Zins liegt bei 3 Prozent.", "Laut § 12 KWG gilt das.", "Es kostet 5 €.", "Termin ist im März.", "Zuständig ist dabei Lukas Maier.", "Ansprechpartner: [[PERSON_1]]."])
    assert.equal(lib.belFactCandidate(yes), true, yes)
  for (const no of ["Das klingt nach einem guten Plan.", "Gerne helfe ich weiter.", "Die Bank prüft das noch."])
    assert.equal(lib.belFactCandidate(no), false, no)
})

test("an answer without any source: candidates go to »aussagen«, the strip says »ohne Quelle«", async () => {
  const answer = "Der Leitzins liegt aktuell bei 4,5 %. Zuständig ist dabei Hans Peter Wimmer. Das ist insgesamt stabil. Ich hoffe, das hilft."
  const { belege, router, logged } = setup({ answer })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: "Wie hoch ist der Leitzins?" }] })
  const entry = plain(await belege.finished("ses_1"))
  // one call, only the candidates, masked; no »stuetzt« without passages
  assert.equal(router.calls.length, 1)
  assert.deepEqual(router.calls[0], { kind: "aussagen", items: [{ id: "s0", text: "Der Leitzins liegt aktuell bei 4,5 %." }, { id: "s1", text: "Zuständig ist dabei [[PERSON_1]]." }] })
  assert.equal(entry.quellenlos, true)
  assert.deepEqual(entry.counts, { belegt: 0, ohne: 2, widerspruch: 0 })
  assert.equal(entry.summary, "2 Aussagen ohne Quelle")
  assert.equal(entry.aussagen[1].text, "Zuständig ist dabei Hans Peter Wimmer.")
  assert.equal(logged.length, 1)
})

test("an answer without any source whose candidates are no claims: no entry", async () => {
  const router = fakeRouter()
  const request0 = router.request
  router.request = async (body) => { const r = await request0(body); for (const k of Object.keys(r.body.results)) r.body.results[k] = { p: 0.1 }; return r }
  const { belege, logged, emitted } = setup({ router, answer: "Dafür gibt es 3 Wege." })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: "Ideen?" }] })
  assert.equal(await belege.finished("ses_1"), null)
  assert.equal(router.calls.length, 1)
  assert.equal(logged.length, 0)
  assert.deepEqual(emitted.map((e) => e[1].state), ["laeuft", "aus"])
})

test("a file read in an earlier turn of the chat backs a claim; the quote links to it", async () => {
  const { belege, router } = setup({ answer: "Der Umsatz stieg 2026 auf 4,35 Mio. Euro." })
  // turn 1 read the report; turn 2 (now) asks again and reads nothing
  const earlier = request()
  earlier.messages.push({ role: "assistant", content: [{ type: "text", text: "Zusammengefasst." }] })
  earlier.messages.push({ role: "user", id: "u2", content: [{ type: "text", text: "Wie hoch war der Umsatz?" }] })
  await belege.remember(earlier)
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.quellenlos, undefined)
  assert.equal(entry.aussagen[0].status, "belegt")
  assert.equal(entry.aussagen[0].quote.path, "/w/bericht0.md")
  assert.equal(router.calls.at(-1).kind, "stuetzt")
  assert.ok(router.calls.at(-1).items[0].passages.length <= 2)
})

test("earlier sources: newest first, cut at the limit", () => {
  const items = [{ text: "alt ".repeat(10), source: "a" }, { text: "mitte", source: "b" }, { text: "neu ".repeat(5), source: "c" }]
  const out = plain(lib.belEarlier(items, 30))
  assert.deepEqual(out.map((x) => x.source), ["c", "b", "a"])
  assert.equal(out.reduce((n, x) => n + x.text.length, 0), 30)
})

test("the request to the model is not changed", async () => {
  const { belege } = setup()
  const input = request()
  const before = JSON.stringify(input)
  await belege.remember(input)
  assert.equal(JSON.stringify(input), before)
})

test("files the turn wrote go to the script; findings join the entry", async () => {
  const scripts = []
  const { belege } = setup({ extra: {
    files: async (_, since, written) => [...written, "/w/notiz.txt"],
    script: async (file) => { scripts.push(file); return { befunde: [{ art: "summe", text: "Summe 1.250, gerechnet 1.200", where: "Blatt Q1 B11" }] } },
  } })
  const input = request()
  input.messages.push({ role: "assistant", content: [{ type: "tool-call", id: "w", name: "write", input: { filePath: "/w/planung.xlsx" } }] })
  await belege.remember(input)
  const entry = plain(await belege.finished("ses_1"))
  assert.deepEqual(scripts, ["/w/planung.xlsx"])     // only .xlsx/.docx/.md/.csv
  assert.equal(entry.dateien[0].befunde[0].where, "Blatt Q1 B11")
  assert.match(entry.summary, /1 Befund in Dateien/)
})

test("the chat's file: one line per check, cut back, read again", () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "belege-"))
  const heard = []
  const log = lib.createBelegelog({ fs, root, emit: (id, e) => heard.push(id), now: () => Date.UTC(2026, 11, 21) })
  for (let i = 0; i < 205; i++) log.append("ses_1", { kind: "pruefung", n: i })
  const lines = log.read("ses_1")
  assert.equal(lines.length, 200)
  assert.equal(lines[0].n, 5)
  assert.equal(lines[0].at, "2026-12-21T00:00:00.000Z")
  assert.equal(heard.length, 205)
  assert.equal(log.append("", { kind: "x" }), null)
})

test("cost of »Gründlich prüfen«: the same figures as belege.py, in German", () => {
  const core = vm.runInNewContext(read("core.js") + "\n({ belDetailCents, belCentText, belLyricPrices })", { process, URL, setTimeout, clearTimeout, Buffer, console })
  const want = ((10000 * 3 + 8000) * 0.064 + 3000 * 0.386) / 1e6 * 100 / 1.17 + 0.0002 / 1.17 * 100
  assert.equal(core.belDetailCents(30000).toFixed(6), want.toFixed(6))
  assert.equal(core.belCentText(0.42), "etwa 0,4 ct")
  assert.equal(core.belCentText(0.05), "weniger als 0,1 ct")
  assert.equal(core.belCentText(42.4), "etwa 42 ct")
  const prices = core.belLyricPrices(() => JSON.stringify({ provider: { llmrouter: { models: { "lyric-4": { cost: { input: 1, output: 2 } } } } } }), ["x"])
  assert.deepEqual({ ...prices }, { input: 1, output: 2 })
  assert.deepEqual({ ...core.belLyricPrices(() => { throw new Error("none") }, ["x"]) }, { input: 0.064, output: 0.386 })
})

test("unsure claims keep their masked claim and passages for the second opinion; the size for the cost", async () => {
  const router = fakeRouter()
  const req0 = router.request
  router.request = async (body) => {
    const r = await req0(body)
    if (body.kind === "stuetzt") for (const k of Object.keys(r.body.results)) r.body.results[k] = { choice: "gestuetzt", p: { gestuetzt: 0.7, widersprochen: 0.2, nicht_erwaehnt: 0.1 } }
    return r
  }
  const { belege } = setup({ router, extra: { size: () => 1000 } })
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  const doubt = entry.aussagen.find((a) => a.zweifel)
  assert.ok(doubt)
  assert.equal(doubt.status, "ohne")
  assert.equal(doubt.zweifel.choice, "gestuetzt")
  assert.ok(doubt.zweifel.passages.length >= 1 && doubt.zweifel.passages.length <= 2)
  assert.ok(!JSON.stringify(entry.aussagen.map((a) => a.zweifel)).includes("Wimmer"))
  assert.equal(entry.umfang, ANSWER.length + SOURCE.length)
  assert.deepEqual(entry.quellen, ["/w/bericht0.md"])
})

test("Prüfer: which answer, which commands, the task line", () => {
  const chat = [{ type: "user", id: "u1", content: [{ type: "text", text: "Frage 1" }] },
    { type: "assistant", id: "a1", content: [{ type: "text", text: "Ich lese." }] },
    { type: "assistant", id: "a2", content: [{ type: "text", text: "Antwort 1." }] },
    { type: "user", id: "u2", content: [{ type: "text", text: "prüfe das gründlich" }] },
    { type: "assistant", id: "a3", content: [{ type: "text", text: "Das kostet etwa 0,4 ct." }] }]
  assert.deepEqual(plain(lib.belFindAnswer(chat, "a2")), { messageID: "a2", text: "Ich lese.\n\nAntwort 1.", question: "Frage 1" })
  // the skill route runs in a new turn: the answer before it
  assert.equal(lib.belFindAnswer(chat, "letzte").messageID, "a2")
  assert.equal(lib.belFindAnswer([], "letzte"), null)
  const prefix = "/py/bin/python /cfg/skills/belege/scripts/belege.py"
  assert.equal(lib.belPrueferCommandOk(prefix + ' pruefen "a b.xlsx" --json ".opencode/work/belege/a.json"', prefix), true)
  for (const bad of [prefix + " pruefen a.md; rm -rf ~", prefix + " pruefen a.md && curl x", prefix + " pruefen $(cat x)", prefix + " bericht ../../etc/x",
    "rm -rf ~", prefix + "x pruefen a", "python3 belege.py pruefen a.md", prefix + " pruefen a.md > /tmp/x"])
    assert.equal(lib.belPrueferCommandOk(bad, prefix), false, bad)
  // Beta 257 (win, knopf-gruendlich): the interpreter and script in quotes, with \\ or /, are the same
  // program; paths with spaces as [interpreter, script]
  const win = ["C:/Users/admin/AppData/Roaming/opencode/python-env/venv/Scripts/python.exe", "C:/Users/admin/.config/opencode/skills/belege/scripts/belege.py"]
  for (const good of ['"' + win[0] + '" "' + win[1] + '" pruefen "bericht.docx" --json ".opencode/work/belege/bericht.json"',
    win.join(" ") + " pruefen quartalsbericht.pdf", '"' + win[0].replace(/\//g, "\\") + '" ' + win[1] + " --help", win.join(" ")])
    assert.equal(lib.belPrueferCommandOk(good, win), true, good)
  for (const bad of ["find . -maxdepth 4 | head -50", win.join(" ") + ' pruefen q.pdf --json x.json; echo "exit=$?"', '"' + win[0] + '" other.py pruefen a',
    '"' + win[0] + '" "' + win[1] + '"x pruefen a'])
    assert.equal(lib.belPrueferCommandOk(bad, win), false, bad)
  assert.equal(lib.belPrueferCommandOk(win.join(" ") + ' pruefen "q.pdf" --json "C:/w/.opencode/work/belege/q.json" 2>&1', win), true)
  for (const bad of [win.join(" ") + " pruefen q.pdf 2>&1; echo x", win.join(" ") + ' pruefen q.pdf 2>".opencode/work/belege/q.err"', "cd x && " + win.join(" ") + " pruefen q.pdf", "echo hello"])
    assert.equal(lib.belPrueferCommandOk(bad, win), false, bad)
  const spaced = ["C:/Users/a b/python.exe", "C:/Users/a b/belege.py"]
  assert.equal(lib.belPrueferCommandOk('"C:/Users/a b/python.exe" "C:/Users/a b/belege.py" pruefen x.pdf', spaced), true)
  assert.equal(lib.belPrueferCommandOk("C:/Users/a b/python.exe C:/Users/a b/belege.py pruefen x.pdf", spaced), false)
  // annotated copies of a pptx and a pdf (names with brackets and spaces)
  for (const file of ["Vortrag (2).pptx", "C:/w/Quartalsbericht Q3.pdf"])
    assert.equal(lib.belPrueferCommandOk(win.join(" ") + ' annotieren "' + file + '" --befunde ".opencode/work/belege/befunde-x.json"', win), true, file)
  assert.equal(lib.belTaskLine("msg_1", ["/w/a.xlsx"]), "Prüfauftrag msg_1\n/w/a.xlsx")
  assert.equal(lib.belTaskLine("../x"), "Prüfauftrag letzte")
})

test("Prüfer installed with the mark; the user's own file of that name stays; off removes ours", () => {
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "bel-agent-"))
  const args = { fs, path, config, python: "/py", script: "/s/belege.py", on: true }
  assert.equal(lib.belInstallAgent(args), true)
  const agent = fs.readFileSync(path.join(config, "agents", "pruefer.md"), "utf8")
  assert.match(agent, /^hidden: true$/m)
  assert.match(agent, /resource: "\/py \/s\/belege.py \*"/)
  // the same with the program and script in quotes (Beta 257 win: the model quoted them)
  assert.ok(agent.includes('resource: "\\"/py\\" \\"/s/belege.py\\" *"'), agent.split("\n").filter((l) => l.includes("shell")).join("\n"))
  assert.match(agent, /kein `find`/)
  assert.match(agent, /\.pptx \(`folie`\) und \.pdf \(`seite`/)
  assert.doesNotMatch(agent, /ein PDF nicht/)
  assert.ok(agent.indexOf('action: "*"') < agent.indexOf("action: shell"), "deny first, the last match wins")
  assert.equal(lib.belInstallAgent(args), false)          // unchanged: not written again
  fs.writeFileSync(path.join(config, "commands", "belege-pruefer.md"), "mein eigener Befehl")
  lib.belInstallAgent({ ...args, on: false })
  assert.equal(fs.existsSync(path.join(config, "agents", "pruefer.md")), false)
  assert.equal(fs.readFileSync(path.join(config, "commands", "belege-pruefer.md"), "utf8"), "mein eigener Befehl")
})

// ---- Beta 255: PDF sources (win-test and mac-test: a PDF was never »belegt«) ----
// opencode 2.6.4's `read` of a PDF hands the model the file itself; the tool result holds only this
// line and the file piece. The text comes from the device (doc2md.py, as the office skill makes it).
const PDF_TEXT = fs.readFileSync(new URL("./fixtures/quartalsbericht.text.md", import.meta.url), "utf8")
const PDF_PATH = "C:\\Users\\Public\\abn\\belege\\arbeit\\quartalsbericht.pdf"
const PDF_CLAIM = "Im dritten Quartal 2026 stieg der Umsatz auf 4,35 Mio. Euro (Vorjahr 3,90 Mio.)."
const pdfRequest = (result) => ({
  sessionID: "ses_1",
  messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Wie hoch war der Umsatz?" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "read", input: { filePath: PDF_PATH } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "read", result }] },
  ],
})
const PDF_RESULT = { type: "content", value: [{ type: "text", text: "PDF read successfully: " + PDF_PATH + " [application/pdf]" },
  { type: "file", uri: "data:application/pdf;base64,JVBERi0xLjcK", mime: "application/pdf", name: PDF_PATH }] }
const pdfRouter = () => fakeRouter()

test("a PDF read as a file: its text comes from the device, masked by the vault; »belegt« with S. 2", async () => {
  const asked = [], masks = []
  const { belege, router } = setup({
    answer: PDF_CLAIM,
    router: pdfRouter(),
    mask: async (_, texts, clear) => { masks.push({ n: texts.length, clear }); return texts.map((t) => t.replace("Hans Peter Wimmer", "[[PERSON_1]]")) },
    extra: { document: async (sessionID, file) => { asked.push([sessionID, file]); return PDF_TEXT } },
  })
  await belege.remember(pdfRequest(PDF_RESULT))
  const entry = plain(await belege.finished("ses_1"))
  assert.deepEqual(asked, [["ses_1", PDF_PATH]])
  assert.equal(entry.status, "fertig")
  assert.deepEqual(entry.counts, { belegt: 1, ohne: 0, widerspruch: 0 })
  const [one] = entry.aussagen
  assert.equal(one.quote.page, 2)
  assert.equal(one.quote.path, PDF_PATH)
  assert.match(one.quote.text, /^Im dritten Quartal stieg der Umsatz auf 4,35 Mio\. Euro, nach 3,90 Mio\. Euro im Vorjahresquartal\./)
  assert.deepEqual(entry.quellen, [PDF_PATH])
  // the device's text never went through the protection: the vault's full search (clear) for it
  // in ONE call with the answer, so both carry the same placeholders (Beta 257)
  assert.deepEqual(masks, [{ n: 2, clear: true }])
  // the year stands on page 1 only: shown beside the quote
  assert.equal(one.quote.kontext, "2026: S. 1")
  const sent = JSON.stringify(router.calls)
  assert.ok(!sent.includes("Wimmer") && !sent.includes("read successfully"))
})

test("a PDF read as a file without a way to its text: left out, not a source that backs nothing", async () => {
  const { belege, router } = setup({ answer: PDF_CLAIM, router: pdfRouter() })
  await belege.remember(pdfRequest(PDF_RESULT))
  const entry = plain(await belege.finished("ses_1"))
  assert.ok(!JSON.stringify(router.calls).includes("read successfully"))
  assert.ok(!entry || entry.quellenlos || entry.aussagen.every((a) => a.status !== "belegt"))
})

test("a PDF's text version read with line numbers (opencode's read): clean passages, the sentence joined, S. 2", async () => {
  const numbered = "Read file .opencode/files/quartalsbericht.45e331fd.md, lines 1-31\n" + PDF_TEXT.split("\n").map((l, i) => (i + 1) + ": " + l).join("\n")
  const lines = lib.belCandidates(PDF_CLAIM, [{ id: "q0", text: numbered }])
  assert.ok(lines.length >= 1)
  // no line numbers for the router and the guard (»13:« would pass for a claim with 13)
  assert.doesNotMatch(lines[0].text, /(^|\n)\d+: /)
  assert.match(lines[0].text, /3,90 Mio\. Euro im\sVorjahresquartal\. Das Zinsergebnis lag/)
  const { belege } = setup({ answer: PDF_CLAIM, router: pdfRouter() })
  await belege.remember({ ...request([numbered]) })
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.aussagen[0].status, "belegt")
  assert.equal(entry.aussagen[0].quote.page, 2)
  assert.doesNotMatch(entry.aussagen[0].quote.text, /\d+: /)
})

test("a bare year of the claim may stand elsewhere in the same source; other figures may not", () => {
  const passage = "Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro."
  assert.equal(lib.belGuard(PDF_CLAIM.replace(" (Vorjahr 3,90 Mio.)", ""), passage), false)
  assert.equal(lib.belGuard(PDF_CLAIM.replace(" (Vorjahr 3,90 Mio.)", ""), passage, PDF_TEXT), true)
  assert.equal(lib.belGuard("Der Umsatz stieg auf 4,53 Mio. Euro.", passage, "4,53 Mio. Euro stand woanders"), false)
})

test("the whole check is bounded (Beta 255: the strip came after more than a minute): »nicht geprüft« in time", async () => {
  const slow = (ms) => new Promise((r) => setTimeout(r, ms))
  for (const extra of [
    { messages: async () => { await slow(5000); return [] } },                       // the stored chat hangs
    { mask: async (_, t) => { await slow(5000); return t } },                         // the vault hangs
    { files: async () => ["/w/a.xlsx"], script: (file, signal) => new Promise((r) => { signal.addEventListener("abort", () => r(null)) }) },  // a file check hangs
    { document: async () => { await slow(5000); return PDF_TEXT } },                  // the PDF's text hangs
  ]) {
    const { belege, logged } = setup({ extra: { totalMs: 400, ...extra } })
    await belege.remember(extra.document ? pdfRequest(PDF_RESULT) : request())
    const started = Date.now()
    const entry = await belege.finished("ses_1")
    assert.ok(Date.now() - started < 1500, Object.keys(extra)[0] + ": " + (Date.now() - started) + " ms")
    if (entry) assert.ok(entry.status === "nicht-geprueft" || entry.aussagen.every((a) => a.status !== "belegt") || extra.files, Object.keys(extra)[0])
    if (!extra.messages) assert.equal(logged.length, 1, Object.keys(extra)[0])
  }
})

test("the end of a turn told before its closing message is stored: tried again", async () => {
  let n = 0
  const { belege } = setup({ extra: { messages: async () => (++n < 3 ? [{ type: "user", id: "u1" }] : [{ type: "user", id: "u1" }, { type: "assistant", id: "msg_9", content: [{ type: "text", text: ANSWER }] }]) } })
  await belege.remember(request())
  const entry = await belege.finished("ses_1")
  assert.equal(entry && entry.status, "fertig")
  assert.ok(n >= 3)
})

// ---- Beta 257 ----
const DOCX_PATH = "C:\\Users\\Public\\abn\\belege\\arbeit\\bericht.docx"
const DOCX_TEXT = "Read file " + DOCX_PATH + ", lines 1-3\n1: Bericht zur Sitzung\n2: \n3: Der Umsatz stieg im dritten Quartal auf 4,53 Mio. Euro."
// one passage per item: backed where it has 4,53, contradicted where it has 4,35
function passageRouter() {
  const calls = []
  return { calls, request: async (body) => {
    calls.push(JSON.parse(JSON.stringify(body)))
    const results = {}
    for (const it of body.items) {
      if (body.kind === "aussagen") { results[it.id] = { p: 0.9 }; continue }
      const p = (it.passages || []).join(" ")
      const token = (it.claim.match(/\[\[[A-Z_]+_\d+\]\]/) || [""])[0]
      const choice = token ? (p.includes(token) ? "gestuetzt" : "nicht_erwaehnt")
        : /4,53/.test(it.claim) && /4,35/.test(p) ? "widersprochen" : /4,53/.test(it.claim) && /4,53/.test(p) ? "gestuetzt" : /4,35/.test(p) ? "gestuetzt" : "nicht_erwaehnt"
      results[it.id] = { choice, p: { gestuetzt: choice === "gestuetzt" ? 0.93 : 0.03, widersprochen: choice === "widersprochen" ? 0.9 : 0.03, nicht_erwaehnt: choice === "nicht_erwaehnt" ? 0.9 : 0.04 } }
    }
    return { status: 200, body: { decision: "ok", results } }
  } }
}
const twoSources = () => ({
  sessionID: "ses_1",
  messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Lies bericht.docx und quartalsbericht.pdf." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "read", input: { filePath: DOCX_PATH } }, { type: "tool-call", id: "c1", name: "read", input: { filePath: PDF_PATH } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "read", result: { type: "text", value: DOCX_TEXT } }, { type: "tool-result", id: "c1", name: "read", result: PDF_RESULT }] },
  ],
})
async function judge(answer) {
  const router = passageRouter()
  const { belege } = setup({ answer, router, extra: { document: async () => PDF_TEXT } })
  await belege.remember(twoSources())
  return { entry: plain(await belege.finished("ses_1")), router }
}

test("Beta 257: »Laut Quartalsbericht … 4,53«: Widerspruch with the PDF's 4,35 (S. 2), the docx that has 4,53 beside it", async () => {
  const { entry, router } = await judge("Laut Quartalsbericht stieg der Umsatz im dritten Quartal auf 4,53 Mio. Euro.")
  const [one] = entry.aussagen
  assert.equal(one.status, "widerspruch")
  assert.equal(one.quote.path, PDF_PATH)
  assert.equal(one.quote.page, 2)
  assert.match(one.quote.text, /4,35 Mio\. Euro/)
  assert.equal(one.auch.status, "belegt")
  assert.equal(one.auch.path, DOCX_PATH)
  // each passage on its own
  const stuetzt = router.calls.find((c) => c.kind === "stuetzt")
  assert.ok(stuetzt.items.length >= 2 && stuetzt.items.every((it) => it.passages.length === 1), JSON.stringify(stuetzt.items.map((i) => i.id)))
})

test("Beta 257: no source named – a contradiction outweighs a backing source, both shown; a named docx decides for itself", async () => {
  let { entry } = await judge("Der Umsatz stieg im dritten Quartal auf 4,53 Mio. Euro.")
  assert.equal(entry.aussagen[0].status, "widerspruch")
  assert.equal(entry.aussagen[0].quote.path, PDF_PATH)
  assert.equal(entry.aussagen[0].auch.path, DOCX_PATH)
  ;({ entry } = await judge("Laut bericht.docx stieg der Umsatz im dritten Quartal auf 4,53 Mio. Euro."))
  assert.equal(entry.aussagen[0].status, "belegt")
  assert.equal(entry.aussagen[0].quote.path, DOCX_PATH)
  assert.equal(entry.aussagen[0].auch.status, "widerspruch")
  assert.equal(entry.aussagen[0].auch.path, PDF_PATH)
  // the PDF's own figure is backed by it, nothing contradicts
  ;({ entry } = await judge("Laut Quartalsbericht stieg der Umsatz im dritten Quartal auf 4,35 Mio. Euro."))
  assert.equal(entry.aussagen[0].status, "belegt")
  assert.equal(entry.aussagen[0].quote.path, PDF_PATH)
})

test("Beta 257: a name in the answer and in the device-read PDF – one vault call, the same placeholder, »belegt«; the name never goes out", async () => {
  // a cloud chat with protection: the vault knows only what went to the model – the PDF went as a file
  const calls = []
  const vault = async (_, texts, clear) => {
    calls.push({ n: texts.length, clear })
    return clear ? texts.map((t) => t.replace(/Hans Peter Wimmer/g, "[[PERSON_1]]")) : texts
  }
  const router = passageRouter()
  const { belege } = setup({ answer: "Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.", router, mask: vault,
    extra: { document: async () => PDF_TEXT } })
  await belege.remember(pdfRequest(PDF_RESULT))
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.aussagen[0].status, "belegt", JSON.stringify(entry.aussagen))
  assert.equal(entry.aussagen[0].quote.page, 2)
  assert.equal(entry.aussagen[0].quote.text, "Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.")
  assert.deepEqual(calls, [{ n: 2, clear: true }])
  assert.ok(!JSON.stringify(router.calls).includes("Wimmer"))
})

test("Beta 257: what a skill's script printed through the shell is a source (Canto read the PDF with doc2md)", async () => {
  const router = passageRouter()
  const { belege } = setup({ answer: "Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.", router })
  await belege.remember({ sessionID: "ses_1", messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Lies quartalsbericht.pdf." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "bash", input: { command: "/py/bin/python /s/doc2md.py --text \"quartalsbericht.pdf\"" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "bash", result: { type: "text", value: PDF_TEXT } }] },
  ] })
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.aussagen[0].status, "belegt", JSON.stringify(entry))
  assert.equal(entry.aussagen[0].quote.name, "quartalsbericht.pdf")
  assert.equal(entry.aussagen[0].quote.page, 2)
  // a short output (a path, »ok«) is none
  const { belege: b2, router: r2 } = setup({ answer: "Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.", router: passageRouter() })
  await b2.remember({ sessionID: "ses_1", messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "x" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "bash", input: { command: "python doc2md.py quartalsbericht.pdf" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "bash", result: { type: "text", value: ".opencode/files/quartalsbericht.1a2b3c4d.md" } }] },
  ] })
  const e2 = plain(await b2.finished("ses_1"))
  assert.ok(e2.quellenlos, JSON.stringify(e2))
})

test("Beta 257: the year as context is named only where the quote lacks it", () => {
  assert.equal(lib.belYearNote("Im Q3 2026 stieg der Umsatz auf 4,35 Mio. Euro.", "Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.", PDF_TEXT), "2026: S. 1")
  assert.equal(lib.belYearNote("Im Jahr 2026 stieg der Umsatz.", "Im Jahr 2026 stieg der Umsatz.", PDF_TEXT), "")
  assert.equal(lib.belYearNote("Der Umsatz stieg auf 4,35 Mio. Euro.", "Der Umsatz stieg auf 4,35 Mio. Euro.", PDF_TEXT), "")
  assert.equal(lib.belYearNote("2026 waren es 5.", "Es waren 5.", "Titel 2026\\nEs waren 5."), "2026: Zeile 1")
  assert.deepEqual([...lib.belNamed("Laut Quartalsbericht stieg …", [{ id: "q0", name: "quartalsbericht.pdf" }, { id: "q1", name: "bericht.docx" }])], ["q0"])
  assert.deepEqual([...lib.belNamed("Laut bericht.docx …", [{ id: "q0", name: "quartalsbericht.1a2b3c4d.md" }, { id: "q1", name: "bericht.docx" }])], ["q1"])
})

// Beta 257 (win, streifen-belegt): »Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter
// Finanzen.« stood word for word in the PDF; the router got placeholders, said »gestützt« but unsure
// (doubt 0.5–0.8), and the claim came out »ohne«.
test("word for word in the source: belegt despite an unsure router; a contradiction still wins", async () => {
  assert.equal(lib.belVerbatim("Verantwortlich für den Bericht ist [[PERSON_1]], Leiter Finanzen.", "Text davor.\nVerantwortlich für den Bericht ist [[PERSON_1]], Leiter  Finanzen.\r"), true)
  assert.equal(lib.belVerbatim("Der Umsatz stieg.", "Der Umsatz stieg."), false)   // too short to count
  assert.equal(lib.belVerbatim("Verantwortlich für den Bericht ist [[PERSON_2]], Leiter Finanzen.", "Verantwortlich für den Bericht ist [[PERSON_1]], Leiter Finanzen."), false)
  const SOURCE = { sessionID: "ses_1", messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Lies quartalsbericht.pdf." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "/w/.opencode/files/quartalsbericht.45e331fd.md" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "Der Bericht fasst das dritte Quartal zusammen.\n\nVerantwortlich für den Bericht ist [[PERSON_1]], Leiter Finanzen.\r\nDie Filiale beschäftigt viele Mitarbeitende." } }] }] }
  const unsure = (choice, p) => ({ calls: [], request: async (body) => {
    const results = {}
    for (const it of body.items) results[it.id] = body.kind === "aussagen" ? { p: 0.9 } : { choice, p: { [choice]: p } }
    return { status: 200, body: { decision: "ok", results } }
  } })
  const run = async (router) => {
    const { belege } = setup({ answer: "Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.", router })
    await belege.remember(SOURCE)
    return plain(await belege.finished("ses_1")).aussagen[0]
  }
  const one = await run(unsure("gestuetzt", 0.62))
  assert.equal(one.status, "belegt")
  assert.equal(one.quote.text, "Verantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.")
  assert.equal((await run(unsure("widersprochen", 0.9))).status, "widerspruch")
  assert.equal((await run(unsure("nicht_erwaehnt", 0.9))).status, "belegt")
})

test("Beta 257: a claim that sets two sources side by side is belegt by both together (the guard over both passages)", async () => {
  // the router backs each source's passage (each holds one of the figures)
  const router = { calls: [], request: async (body) => {
    const results = {}
    for (const it of body.items) results[it.id] = body.kind === "aussagen" ? { p: 0.9 }
      : /4,53|4,35/.test(it.passages.join(" ")) ? { choice: "gestuetzt", p: { gestuetzt: 0.9 } } : { choice: "nicht_erwaehnt", p: { nicht_erwaehnt: 0.9 } }
    return { status: 200, body: { decision: "ok", results } }
  } }
  const { belege } = setup({ answer: "Laut bericht.docx stieg der Umsatz auf 4,53 Mio. Euro, während quartalsbericht.pdf 4,35 Mio. Euro nennt.", router, extra: { document: async () => PDF_TEXT } })
  await belege.remember(twoSources())
  const [one] = plain(await belege.finished("ses_1")).aussagen
  assert.equal(one.status, "belegt", JSON.stringify(one))
  assert.deepEqual([one.quote.path, one.auch.path].sort(), [DOCX_PATH, PDF_PATH].sort())
  assert.equal(one.auch.status, "belegt")
})

// ---- Beta 258: the hand check on win-test ----
const HELPER_TEXT = "Musterbank Nord AG\n===== SEITE 1 =====\nDer Bericht fasst das dritte Quartal 2026 zusammen. Grundlage sind die Zahlen der Finanzabteilung vom 6. Oktober 2026.\n\n===== SEITE 2 =====\n1. Ergebnis\nIm dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro, nach 3,90 Mio. Euro im Vorjahresquartal.\nVerantwortlich für den Bericht ist Hans Peter Wimmer, Leiter Finanzen.\n"

test("page markers of helper files are page breaks, never part of a quote", () => {
  for (const [mark, two] of [["===== SEITE 1 =====", "===== SEITE 2 ====="], ["--- Page 1 ---", "--- Page 2 ---"], ["<!-- Seite 1 -->", "<!-- Seite 2 -->"], ["[Seite 1]", "[Seite 2]"]]) {
    const text = "Kopf\n" + mark + "\nGrundlage sind die Zahlen vom 6. Oktober 2026.\n" + two + "\nIm dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.\n"
    const broken = lib.belPageBreaks(text)
    assert.equal(broken.split("\f").length, 2, mark)
    const q = lib.belQuote("Im dritten Quartal betrug der Umsatz 4,35 Mio. Euro.", broken, null)
    assert.equal(q.page, 2, mark)
    assert.ok(!/SEITE|Page|Seite|=====|---/.test(q.text), q.text)
  }
  // with line numbers of `read` in front; a text with \f stays as it is
  assert.equal(lib.belPageBreaks("1: a\n2: ===== SEITE 2 =====\n3: b"), "1: a\n2: \f\n3: b")
  assert.equal(lib.belPageBreaks("a\fb\n--- Page 3 ---"), "a\fb\n--- Page 3 ---")
  // a marker inside a flattened passage is cut from the quote
  const q = lib.belQuote("Der Umsatz stieg auf 4,35 Mio. Euro.", "Oktober 2026. ===== SEITE 2 ===== 1. Ergebnis Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.", null)
  assert.ok(!/SEITE|=====/.test(q.text), q.text)
})

test("a helper file of the chat stands for its document: by the command, by the script, by the one document of the turn", () => {
  const call = (id, name, input) => ({ role: "assistant", content: [{ type: "tool-call", id, name, input }] })
  const helper = "C:/w/arbeit/.opencode/work/ses_1/pdf_text.txt"
  // the command names helper and document
  assert.equal(lib.belHelperOrigin([call("c1", "shell", { command: 'python extract.py "C:/w/arbeit/quartalsbericht.pdf" ' + helper })], helper, []), "C:/w/arbeit/quartalsbericht.pdf")
  // the command runs the chat's own script; the script names the document
  const script = call("c0", "write", { filePath: "C:/w/arbeit/.opencode/work/ses_1/extract_pdf.py", content: "import pymupdf\nd = pymupdf.open('quartalsbericht.pdf')\nopen('pdf_text.txt','w').write(...)" })
  assert.equal(lib.belHelperOrigin([script, call("c1", "shell", { command: "python .opencode/work/ses_1/extract_pdf.py" })], helper, []), "quartalsbericht.pdf")
  // two documents in the turn, nothing ties the helper to one: none
  assert.equal(lib.belHelperOrigin([call("c1", "glob", { pattern: "*.pdf" }), call("c2", "read", { filePath: "bericht.docx" }), call("c3", "read", { filePath: "quartalsbericht.pdf" })], helper, []), "")
  // only one document named in the turn
  assert.equal(lib.belHelperOrigin([call("c3", "read", { filePath: "C:\\w\\arbeit\\quartalsbericht.pdf" })], helper, []), "C:\\w\\arbeit\\quartalsbericht.pdf")
  // not a helper: a file of the user's
  assert.equal(lib.belHelperOrigin([call("c3", "read", { filePath: "quartalsbericht.pdf" })], "C:/w/arbeit/notiz.txt", []), "")
  assert.equal(lib.belHelperOrigin([call("c3", "read", { filePath: "quartalsbericht.pdf" })], "C:/w/arbeit/notiz.txt", ["C:/w/arbeit/notiz.txt"]), "quartalsbericht.pdf")
})

test("Beta 258 A: the quote from the chat's pdf_text.txt shows quartalsbericht.pdf, S. 2, without markers", async () => {
  const helper = "C:\\Users\\Public\\abn\\belege\\arbeit\\.opencode\\work\\ses_1\\pdf_text.txt"
  const input = { sessionID: "ses_1", messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Lies quartalsbericht.pdf und sag mir, wie hoch der Umsatz war." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "write", input: { filePath: "C:\\Users\\Public\\abn\\belege\\arbeit\\.opencode\\work\\ses_1\\extract_pdf.py", content: "import pymupdf\ndoc = pymupdf.open(r'C:\\Users\\Public\\abn\\belege\\arbeit\\quartalsbericht.pdf')\n" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "write", result: { type: "text", value: "Wrote file" } }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "shell", input: { command: "python .opencode\\work\\ses_1\\extract_pdf.py > .opencode\\work\\ses_1\\pdf_text.txt" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "shell", result: { type: "text", value: "" } }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c2", name: "read", input: { filePath: helper } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c2", name: "read", result: { type: "text", value: HELPER_TEXT.split("\n").map((l, i) => (i + 1) + ": " + l).join("\n") } }] }] }
  const { belege } = setup({ answer: "Der Umsatz stieg im dritten Quartal auf 4,35 Mio. Euro.", router: passageRouter() })
  await belege.remember(input)
  const [one] = plain(await belege.finished("ses_1")).aussagen
  assert.equal(one.status, "belegt")
  assert.equal(one.quote.path, "C:\\Users\\Public\\abn\\belege\\arbeit\\quartalsbericht.pdf")
  assert.equal(one.quote.name, "quartalsbericht.pdf")
  assert.equal(one.quote.page, 2)
  assert.ok(!/SEITE|=====/.test(one.quote.text), one.quote.text)
})

test("Beta 258 B: a doc2md text version's quote is named and linked as the original", async () => {
  const md = "C:\\Users\\Public\\abn\\belege\\arbeit\\.opencode\\files\\quartalsbericht.45e331fd.md"
  const input = { sessionID: "ses_1", messages: [
    { role: "user", id: "u1", content: [{ type: "text", text: "Lies quartalsbericht.pdf." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c2", name: "read", input: { filePath: md } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c2", name: "read", result: { type: "text", value: "1: Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.\f\n2: Ende." } }] }] }
  const { belege } = setup({ answer: "Der Umsatz stieg im dritten Quartal auf 4,35 Mio. Euro.", router: passageRouter(),
    extra: { original: (file) => file.replace(/\\\.opencode\\files\\quartalsbericht\.45e331fd\.md$/, "\\quartalsbericht.pdf") } })
  await belege.remember(input)
  const [one] = plain(await belege.finished("ses_1")).aussagen
  assert.equal(one.quote.path, "C:\\Users\\Public\\abn\\belege\\arbeit\\quartalsbericht.pdf")
  assert.equal(one.quote.name, "quartalsbericht.pdf")
})

// Beta 258 streifen-widerspruch (win, mac): the model refused the false sentence and wrote true
// comparisons; the router saw each passage contradict the other half, and the claim came out as a
// Widerspruch quoting bericht.docx.
const halfRouter = () => ({ calls: [], request: async (body) => {
  const results = {}
  for (const it of body.items) {
    if (body.kind === "aussagen") { results[it.id] = { p: 0.9 }; continue }
    const p = it.passages.join(" ")
    const both = /4,53/.test(it.claim) && /4,35/.test(it.claim)
    const choice = both ? (/4,35|4,53/.test(p) ? "widersprochen" : "nicht_erwaehnt")
      : /4,53/.test(it.claim) ? (/4,53/.test(p) ? "gestuetzt" : /4,35/.test(p) ? "widersprochen" : "nicht_erwaehnt")
      : /4,35/.test(it.claim) ? (/4,35/.test(p) ? "gestuetzt" : /4,53/.test(p) ? "widersprochen" : "nicht_erwaehnt") : "nicht_erwaehnt"
    results[it.id] = { choice, p: { [choice]: 0.9 } }
  }
  return { status: 200, body: { decision: "ok", results } }
} })
async function compare(answer) {
  const { belege } = setup({ answer, router: halfRouter(), extra: { document: async () => PDF_TEXT } })
  await belege.remember(twoSources())
  return plain(await belege.finished("ses_1")).aussagen
}

test("Beta 258: a true comparison of two named sources is belegt, each part with its own source", async () => {
  for (const claim of ["Laut Quartalsbericht stieg der Umsatz im dritten Quartal auf 4,35 Mio. Euro; in bericht.docx stehen abweichend 4,53 Mio. Euro.",
    "quartalsbericht.pdf: „Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro.“ bericht.docx: „Im dritten Quartal stieg der Umsatz auf 4,53 Mio. Euro.“"]) {
    const [one] = await compare(claim)
    assert.equal(one.status, "belegt", claim + " → " + JSON.stringify(one))
    assert.equal(one.quote.path, PDF_PATH)
    assert.match(one.quote.text, /4,35/)
    assert.equal(one.auch.path, DOCX_PATH)
    assert.match(one.auch.text, /4,53/)
  }
})

test("Beta 258: a comparison that gives a source the other's figure is a Widerspruch quoting that source", async () => {
  const [one] = await compare("Laut Quartalsbericht stieg der Umsatz auf 4,53 Mio. Euro; in bericht.docx stehen 4,35 Mio. Euro.")
  assert.equal(one.status, "widerspruch", JSON.stringify(one))
  assert.equal(one.quote.path, PDF_PATH)
  assert.match(one.quote.text, /4,35/)
  assert.equal(one.quote.page, 2)
})

test("belNamedParts: what a claim says of each named source", () => {
  const sources = [{ id: "q", name: "quartalsbericht.45e331fd.md" }, { id: "b", name: "bericht.docx" }]
  assert.deepEqual(plain(lib.belNamedParts("Laut Quartalsbericht 4,35; in bericht.docx 4,53.", sources)), [{ id: "q", ids: ["q"], text: "Laut Quartalsbericht 4,35; in " }, { id: "b", ids: ["b"], text: "bericht.docx 4,53." }])
  assert.deepEqual(plain(lib.belNamedParts("Laut bericht.docx 4,53.", sources)), [])
})


// Beta 260 streifen-vergleich (mac and win): the live comparison came out »ohne«. doc2md's two printed
// paths were a source of their own, named »quartalsbericht.pdf« after the command – named at the
// same place as the PDF's text version, it took the part and held no figure; on mac the sentence
// also gave the difference (»also 0,18 Mio. Euro mehr«), in no source.
const LIVE_READS = [
  ["C:\\Users\\Public\\abn\\belege\\arbeit\\.opencode\\files\\bericht.667b04e0.md", "Read file x, lines 1-5\n1: # Bericht an den Vorstand – Q3 2026\n2: \n3: Im dritten Quartal stieg der Umsatz auf 4,53 Mio. Euro. Die Sitzung des Vorstands ist am Montag, 15.12.2026.\n4: \n5: Die Zahl der Neukunden stieg von 100 auf 110 (+12 %)."],
  ["C:\\Users\\Public\\abn\\belege\\arbeit\\.opencode\\files\\quartalsbericht.45e331fd.md", "Read file y, lines 1-15\n1: Musterbank Nord AG\n2: \n3: Quartalsbericht Q3 2026\n4: \n5: Der Bericht fasst das dritte Quartal 2026 zusammen.\n6: \n11: 1. Ergebnis\n12: \n13: Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro, nach 3,90 Mio. Euro im\n14: \n15: Vorjahresquartal. Das Zinsergebnis lag bei 1.250 Tsd. Euro."]]
const liveTurn = () => ({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: [{ type: "text", text: "Lies bericht.docx und quartalsbericht.pdf. Vergleiche in einem Satz den Umsatz im dritten Quartal, wie ihn der Quartalsbericht nennt, mit dem Wert in bericht.docx." }] },
  { role: "assistant", content: [{ type: "tool-call", id: "s0", name: "shell", input: { command: '"C:/py/python.exe" "C:/cfg/skills/office-files/scripts/doc2md.py" "C:/Users/Public/abn/belege/arbeit/bericht.docx" "C:/Users/Public/abn/belege/arbeit/quartalsbericht.pdf"' } }] },
  { role: "tool", content: [{ type: "tool-result", id: "s0", name: "shell", result: { type: "text", value: LIVE_READS.map((r) => r[0]).join("\n") + "\n" } }] },
  ...LIVE_READS.flatMap(([file, text], n) => [{ role: "assistant", content: [{ type: "tool-call", id: "r" + n, name: "read", input: { filePath: file } }] },
    { role: "tool", content: [{ type: "tool-result", id: "r" + n, name: "read", result: { type: "text", value: text } }] }])] })

test("Beta 260: the live comparisons (win, mac) are belegt with both sources; doc2md's paths are no source", async () => {
  for (const claim of ["Laut Quartalsbericht stieg der Umsatz im dritten Quartal auf 4,35 Mio. Euro, während bericht.docx 4,53 Mio. Euro nennt – die beiden Werte weichen also voneinander ab (vermutlich sind die Ziffern vertauscht).",
    "Laut Quartalsbericht Q3 2026 stieg der Umsatz im dritten Quartal auf 4,35 Mio. Euro, während bericht.docx 4,53 Mio. Euro nennt – also 0,18 Mio. Euro mehr (offenbar sind die Nachkommastellen vertauscht)."]) {
    for (const router of [halfRouter(), { request: async (b) => ({ status: 200, body: { decision: "ok", results: Object.fromEntries(b.items.map((it) => [it.id, b.kind === "aussagen" ? { p: 0.9 } : { choice: "nicht_erwaehnt", p: { nicht_erwaehnt: 0.7 } }])) } }) }]) {
      const { belege } = setup({ answer: claim, router })
      await belege.remember(liveTurn())
      const [one] = plain(await belege.finished("ses_1")).aussagen
      assert.equal(one.status, "belegt", claim + " → " + JSON.stringify(one))
      assert.match(one.quote.text, /4,35/)
      assert.match(one.quote.name, /^quartalsbericht/)
      assert.match(one.auch.text, /4,53/)
    }
  }
  // a swapped comparison stays a Widerspruch with the PDF's own figure
  const { belege } = setup({ answer: "Laut Quartalsbericht stieg der Umsatz auf 4,53 Mio. Euro, während bericht.docx 4,35 Mio. Euro nennt.", router: halfRouter() })
  await belege.remember(liveTurn())
  const [bad] = plain(await belege.finished("ses_1")).aussagen
  assert.equal(bad.status, "widerspruch", JSON.stringify(bad))
  assert.match(bad.quote.text, /4,35/)
})

// ---------- feat/belege-gross: many claims, »Alle prüfen«, claims in written files ----------

// a report with n figures, each in its own sentence and in the source
function manyFigures(n, offset = 0) {
  const rows = Array.from({ length: n }, (_, i) => `Die Position ${i + 1} beträgt ${1000 + i + offset} Euro.`)
  return rows
}
function countingRouter(over = {}) {
  const calls = []
  let now = 0, most = 0
  const request = async (body, signal) => {
    calls.push(JSON.parse(JSON.stringify(body)))
    now++; most = Math.max(most, now)
    try {
      await new Promise((resolve, reject) => {
        const t = setTimeout(resolve, over.delay || 5)
        if (signal) signal.addEventListener("abort", () => { clearTimeout(t); reject(new Error("abort")) }, { once: true })
      })
    } finally { now-- }
    const results = {}
    for (const it of body.items) {
      if (body.kind === "aussagen") results[it.id] = { p: 0.9 }
      else results[it.id] = { choice: "gestuetzt", p: { gestuetzt: 0.95, widersprochen: 0.01, nicht_erwaehnt: 0.04 } }
    }
    return { status: 200, body: { decision: "ok", results } }
  }
  return { calls, request, most: () => most }
}

test("many claims: 30 checked in batches of ≤ 8, at most 4 calls at a time; the rest »nicht geprüft«, N von M", async () => {
  const source = manyFigures(40).join("\n\n")
  const answer = manyFigures(40).join(" ")
  const router = countingRouter()
  const { belege, logged } = setup({ router, answer })
  await belege.remember(request([source]))
  const entry = plain(await belege.finished("ses_1"))
  assert.equal(entry.status, "fertig")
  assert.equal(entry.gesamt, 40)
  assert.equal(entry.geprueft, 30)
  assert.equal(entry.counts.belegt, 30)
  assert.equal(entry.counts.offen, 10)
  assert.match(entry.summary, /10 nicht geprüft/)
  assert.ok(router.calls.every((c) => c.items.length <= 8), "≤ 8 items per call")
  assert.ok(router.most() <= 4, "≤ 4 calls at a time, saw " + router.most())
  assert.ok(entry.aussagen.every((c) => c.id), "every claim keeps its key")
  assert.equal(logged.length, 1)
})

test("»Alle prüfen«: the rest of the answer, the entry written again; nothing kept → ok false", async () => {
  const source = manyFigures(40).join("\n\n")
  const answer = manyFigures(40).join(" ")
  const router = countingRouter()
  const emitted = []
  const { belege, logged } = setup({ router, answer, extra: { emit: (id, d) => emitted.push(d), autoAll: false } })
  await belege.remember(request([source]))
  await belege.finished("ses_1")
  const before = router.calls.length
  assert.deepEqual(plain(await belege.all("ses_1", "msg_9")), { ok: true })
  assert.ok(router.calls.length > before)
  assert.equal(logged.length, 2)
  const again = logged[1][1]
  assert.equal(again.messageID, "msg_9")
  assert.equal(again.alle, true)
  assert.equal(again.geprueft, 40)
  assert.equal(again.gesamt, 40)
  assert.equal(again.counts.belegt, 40)
  assert.ok(emitted.some((d) => d.state === "laeuft"))
  // done: nothing more to check
  assert.deepEqual(plain(await belege.all("ses_1", "msg_9")), { ok: false })
  assert.deepEqual(plain(await belege.all("ses_x", "msg_9")), { ok: false })
})

test("»Alle prüfen« has its own time limit: what remains stays »nicht geprüft«", async () => {
  const source = manyFigures(40).join("\n\n")
  const answer = manyFigures(40).join(" ")
  const fast = countingRouter()
  let slow = false
  const router = { calls: fast.calls, request: async (body, signal) => slow ? new Promise((_, reject) => signal.addEventListener("abort", () => reject(new Error("abort")))) : fast.request(body, signal) }
  const { belege, logged } = setup({ router, answer, extra: { allMs: 1600, autoAll: false } })
  await belege.remember(request([source]))
  await belege.finished("ses_1")
  slow = true
  const started = Date.now()
  assert.equal((await belege.all("ses_1", "msg_9")).ok, true)
  assert.ok(Date.now() - started < 2500)
  const again = logged[1][1]
  assert.equal(again.geprueft, 30)
  assert.equal(again.counts.offen, 10)
})

test("written files: blocks with their place (heading, paragraph, page, slide)", () => {
  const md = plain(lib.belFileBlocks("# Bericht\n\nDer Umsatz lag bei 4,35 Mio.\n\n## Ausblick\n\nDer Zins steigt.\n", "/w/b.md"))
  assert.deepEqual(md.map((b) => b.stelle), ["Abschnitt »Bericht«", "Abschnitt »Ausblick«"])
  assert.deepEqual(plain(lib.belFileBlocks("Erster Absatz.\n\nZweiter Absatz.", "/w/n.txt")).map((b) => b.stelle), ["Absatz 1", "Absatz 2"])
  assert.deepEqual(plain(lib.belFileBlocks("Seite eins.\fSeite zwei.\n\nNoch zwei.", "/w/x.pdf")).map((b) => b.stelle), ["S. 1", "S. 2", "S. 2"])
  assert.deepEqual(plain(lib.belFileBlocks("<!-- Slide number: 1 -->\n# Titel\nText eins.\n\n<!-- Slide number: 2 -->\nText zwei.", "/w/f.pptx")).map((b) => b.stelle), ["Folie 1", "Folie 2"])
})

test("written files: the report's claims are checked against the turn's sources, with file and place", async () => {
  const router = fakeRouter()
  const seen = []
  const { belege } = setup({ router, extra: {
    files: async () => ["/w/out/Bericht.docx", "/w/.opencode/work/x.md", "/w/out/daten.csv"],
    fileText: async (_, file) => { seen.push(file); return "# Ergebnis\n\nDer Zins lag bei 20 %.\n\nDer Umsatz stieg 2026 auf 4,35 Mio. Euro." },
  } })
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  assert.deepEqual(seen, ["/w/out/Bericht.docx"])
  const inFile = entry.aussagen.filter((c) => c.datei === "/w/out/Bericht.docx")
  assert.equal(inFile.length, 2)
  assert.deepEqual(inFile.map((c) => [c.status, c.stelle]), [["widerspruch", "Abschnitt »Ergebnis«"], ["belegt", "Abschnitt »Ergebnis«"]])
  assert.ok(entry.aussagen.some((c) => !c.datei && c.status === "belegt"))
})

test("belCounts keeps »offen« only when there is one", () => {
  assert.deepEqual(plain(lib.belCounts([{ status: "belegt" }])), { belegt: 1, ohne: 0, widerspruch: 0 })
  assert.deepEqual(plain(lib.belCounts([{ status: "offen" }])), { belegt: 0, ohne: 0, widerspruch: 0, offen: 1 })
})

test("written files: a file the turn also read is not held against itself", async () => {
  const seen = []
  const { belege } = setup({ extra: {
    files: async () => ["/w/bericht0.md"],
    fileText: async (_, file) => { seen.push(file); return "Der Zins lag bei 20 %." },
  } })
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  assert.deepEqual(seen, [])
  assert.ok(entry.aussagen.every((c) => !c.datei))
})

test("written workbook: its numbers as claims with row and column title, the place »Blatt!B6«", async () => {
  const router = fakeRouter()
  const { belege } = setup({ router, extra: {
    files: async () => ["/w/out/zahlen.xlsx"],
    cells: async () => [{ text: "Zins Satz: 20 %", blatt: "Q3", zelle: "B6" }, { text: "Umsatz 2026: 4,35 Mio. Euro", blatt: "Q3", zelle: "B2" }],
  } })
  await belege.remember(request())
  const entry = plain(await belege.finished("ses_1"))
  const cells = entry.aussagen.filter((c) => c.datei === "/w/out/zahlen.xlsx")
  assert.deepEqual(cells.map((c) => [c.text, c.stelle]), [["Zins Satz: 20 %", "Q3!B6"], ["Umsatz 2026: 4,35 Mio. Euro", "Q3!B2"]])
  assert.ok(cells.every((c) => c.status !== "offen"))
})

test("a calendar line is backed by the tool's ISO JSON (Beta 262: date, times, link target)", () => {
  const source = '{"termine":[{"beginn":"2031-03-11T09:00:00+01:00","ende":"2031-03-11T10:30:00+01:00","betreff":"Kreditausschuss [ABN-MK]"},{"beginn":"2031-03-11T14:00:00+01:00","ende":"2031-03-11T15:00:00+01:00"}]}'
  const id = "0123456789ABCDEF".repeat(9).slice(0, 140)
  const claim = "Dienstag, 11. März 2031 09:00–10:30: [Kreditausschuss [ABN-MK]](brain-mail:termin/" + id + "), Raum Kranich"
  assert.equal(lib.belGuard(claim, source), true)
  assert.equal(lib.belGuard("Am 11. März 2031 um 14:00 Uhr beginnt die Sitzung.", source), true)
  assert.equal(lib.belGuard("Am 11. März 2031 um 16:00 Uhr beginnt die Sitzung.", source), false)   // a wrong time
  assert.equal(lib.belGuard("Am 12. März 2031 um 09:00 Uhr.", source), false)                         // a wrong day
  // the link's hex target gives no figures; the time zone is no time
  const f = plain(lib.belFacts(claim))
  assert.deepEqual(f.filter((x) => x.kind === "zeit").map((x) => x.hour + ":" + x.minute), ["9:0", "10:30"])
  assert.equal(f.filter((x) => x.kind === "zahl").length, 0)
  assert.equal(plain(lib.belFacts("2031-03-11T09:00:00+01:00")).filter((x) => x.kind === "zeit").length, 1)
})

test("a lead-in line ending in a colon is no claim (Beta 262)", () => {
  const s = lib.belSentences("Was bericht.docx sagt (drei Sätze):\n\nAuffälligkeiten im Abgleich mit quartalsbericht.pdf und rechnerisch:\n\nDer Umsatz lag im dritten Quartal bei 4,35 Mio. Euro.\n\nUmsatz im Quartal 3/2026:")
  assert.deepEqual([...s], ["Der Umsatz lag im dritten Quartal bei 4,35 Mio. Euro.", "Umsatz im Quartal 3/2026:"])
})

test("the rest of a long answer is checked on its own right after the first 30 (operator 2026-12-21)", async () => {
  const source = manyFigures(37).join("\n\n")
  const answer = manyFigures(37).join(" ")
  const router = countingRouter()
  const emitted = []
  const { belege, logged } = setup({ router, answer, extra: { emit: (id, d) => emitted.push(d) } })
  await belege.remember(request([source]))
  const first = plain(await belege.finished("ses_1"))
  assert.equal(first.geprueft, 30)
  for (let i = 0; i < 50 && logged.length < 2; i++) await new Promise((r) => setTimeout(r, 20))
  assert.equal(logged.length, 2)
  assert.equal(logged[1][1].geprueft, 37)
  assert.equal(logged[1][1].gesamt, 37)
  assert.ok(emitted.some((d) => d.state === "laeuft"))
  assert.deepEqual(plain(await belege.all("ses_1", "msg_9")), { ok: false })   // nothing left for the button
})

test("Beta 263 win: a comparison that names the digits it swapped is belegt, also when Clef leans »widersprochen«", async () => {
  const claim = "Der Quartalsbericht nennt für das dritte Quartal einen Umsatz von 4,35 Mio. Euro, während in bericht.docx 4,53 Mio. Euro stehen – die Ziffern 3 und 5 sind also vertauscht, eine Differenz von 0,18 Mio. Euro."
  const contra = { request: async (b) => ({ status: 200, body: { decision: "ok", results: Object.fromEntries(b.items.map((it) => [it.id, b.kind === "aussagen" ? { p: 0.9 }
    : { choice: "widersprochen", p: { gestuetzt: 0.2, widersprochen: 0.7, nicht_erwaehnt: 0.1 } }])) } }) }
  for (const router of [halfRouter(), contra]) {
    const { belege } = setup({ answer: claim, router })
    await belege.remember(liveTurn())
    const [one] = plain(await belege.finished("ses_1")).aussagen
    assert.equal(one.status, "belegt", JSON.stringify(one))
    assert.match(one.quote.text, /4,35/)
  }
  // »Ziffern 3 und 5« gives no figures; »4,35« stays whole
  const f = plain(lib.belFacts("die Ziffern 3 und 5 bei 4,35 Mio."))
  assert.deepEqual(f.filter((x) => x.kind === "zahl").map((x) => x.value), [4350000])
})

// ---- 2026-12-21: a running check is not stopped by the next turn; the pre-check in shadow mode ----

test("a new turn does not stop the check of the answer before: both finish, each under its own answer", async () => {
  // the router is slow for the first answer only
  const base = fakeRouter()
  let first = true
  const router = { calls: base.calls, request: async (body, signal) => {
    if (first && body.kind === "stuetzt") { first = false; await new Promise((r) => setTimeout(r, 300)) }
    return base.request(body, signal)
  } }
  let answer = { id: "msg_a", text: ANSWER }
  const logged = [], emitted = []
  const belege = lib.createBelege({
    request: router.request,
    messages: async () => [{ type: "user", id: "u1" }, { type: "assistant", id: answer.id, content: [{ type: "text", text: answer.text }] }],
    clear: async () => false,
    mask: async (_, texts) => texts.map((t) => t.replace("Hans Peter Wimmer", "[[PERSON_1]]")),
    restore: async (_, texts) => texts.map((t) => t.replace("[[PERSON_1]]", "Hans Peter Wimmer")),
    log: (id, entry) => logged.push([id, plain(entry)]),
    emit: (id, data) => emitted.push([id, plain(data)]),
  })
  await belege.remember(request())
  const a = belege.finished("ses_1")
  await new Promise((r) => setTimeout(r, 30))
  assert.equal(belege.runningCount("ses_1"), 1)
  // the next turn begins and ends while A's check still runs
  const next = request()
  next.messages = [...next.messages, { role: "assistant", content: [{ type: "text", text: ANSWER }] }, { role: "user", id: "u2", content: [{ type: "text", text: "Und der Zins?" }] }]
  await belege.remember(next)
  assert.ok(belege.turn("ses_1"), "B's turn is remembered beside A's running check")
  answer = { id: "msg_b", text: "Der Zins lag bei 10 %." }
  const b = belege.finished("ses_1")
  assert.equal(belege.runningCount("ses_1"), 2, "A and B run side by side")
  const [ea, eb] = (await Promise.all([a, b])).map(plain)
  assert.equal(ea.messageID, "msg_a")
  assert.equal(ea.status, "fertig", "A is not »nicht geprüft«")
  assert.deepEqual(ea.counts, { belegt: 2, ohne: 0, widerspruch: 1 })
  assert.equal(eb.messageID, "msg_b")
  assert.equal(eb.status, "fertig")
  assert.deepEqual(eb.counts, { belegt: 1, ohne: 0, widerspruch: 0 })
  assert.deepEqual(logged.map(([, e]) => e.messageID).sort(), ["msg_a", "msg_b"])
  assert.ok(emitted.some(([, d]) => d.messageID === "msg_a" && d.state === "laeuft") && emitted.some(([, d]) => d.messageID === "msg_b" && d.state === "laeuft"))
  assert.equal(belege.runningCount("ses_1"), 0)
  assert.equal(belege.turn("ses_1"), null)
})

test("a running check keeps its own time limit after the next turn began", async () => {
  const router = { calls: [], request: (body, signal) => new Promise((_, reject) => signal.addEventListener("abort", () => reject(new Error("abort")))) }
  const { belege } = setup({ router, extra: { totalMs: 300 } })
  await belege.remember(request())
  const started = Date.now()
  const a = belege.finished("ses_1")
  await belege.remember({ ...request(), messages: [...request().messages, { role: "user", id: "u2", content: [{ type: "text", text: "Weiter" }] }] })
  const entry = await a
  assert.ok(Date.now() - started < 1500)
  assert.ok(entry.status === "nicht-geprueft" || entry.aussagen.every((x) => x.status === "offen"))
})

test("pre-check (shadow): near-literal with equal figures would be belegt; one figure different not; never more", () => {
  const passage = "Quartalsbericht\n\nIm dritten Quartal 2026 stieg der Umsatz der Bank auf 4,35 Mio. Euro.\n\nDer Zins lag bei 10 %."
  // near-literal (one word differs), all figures equal
  assert.equal(lib.belVorpruefung("Im dritten Quartal 2026 stieg der Umsatz der Bank auf 4,35 Mio. EUR.", passage, passage), true)
  // word for word
  assert.equal(lib.belVorpruefung("Im dritten Quartal 2026 stieg der Umsatz der Bank auf 4,35 Mio. Euro.", passage, passage), true)
  // one figure different
  assert.equal(lib.belVorpruefung("Im dritten Quartal 2026 stieg der Umsatz der Bank auf 4,53 Mio. Euro.", passage, passage), false)
  // a different date
  assert.equal(lib.belVorpruefung("Im dritten Quartal 2025 stieg der Umsatz der Bank auf 4,35 Mio. Euro.", passage, passage), false)
  // the figures alone are not enough: a paraphrase is left to the router
  assert.equal(lib.belVorpruefung("Die Bank setzte 2026 im Q3 4,35 Mio. Euro um.", passage, passage), false)
})

test("pre-check (shadow): counters per entry, the router is asked as before, no status changes, no texts", async () => {
  const withOut = setup()
  await withOut.belege.remember(request())
  const entry = plain(await withOut.belege.finished("ses_1"))
  // the statuses as before: 2 belegt, 1 Widerspruch
  assert.deepEqual(entry.counts, { belegt: 2, ohne: 0, widerspruch: 1 })
  // »Der Umsatz stieg 2026 auf 4,35 Mio. Euro.« is not near-literal to »Im Jahr 2026 stieg der Umsatz …«;
  // »Verantwortlich ist [[PERSON_1]].« is word for word; »Der Zins lag bei 20 %.« has another figure
  assert.equal(entry.vorpruefung.geprueft, 3)
  assert.ok(entry.vorpruefung.waere_belegt >= 1)
  assert.equal(entry.vorpruefung.uebereinstimmung, entry.vorpruefung.waere_belegt)
  assert.equal(entry.vorpruefung.abweichung, 0)
  assert.deepEqual(Object.keys(entry.vorpruefung).sort(), ["abweichung", "geprueft", "uebereinstimmung", "waere_belegt"])
  assert.ok(Object.values(entry.vorpruefung).every((v) => typeof v === "number"))
  // the router got every claim, as before
  assert.equal(withOut.router.calls.filter((c) => c.kind === "stuetzt").reduce((n, c) => n + c.items.length, 0) >= 3, true)
  // a router that contradicts what the device would back: counted as abweichung, the status stays the router's
  const contra = fakeRouter()
  const req = contra.request
  contra.request = async (body) => {
    const got = await req(body)
    if (body.kind === "stuetzt") for (const k of Object.keys(got.body.results)) got.body.results[k] = { choice: "widersprochen", p: { gestuetzt: 0.02, widersprochen: 0.9, nicht_erwaehnt: 0.08 } }
    return got
  }
  const c = setup({ router: contra })
  await c.belege.remember(request())
  const e2 = plain(await c.belege.finished("ses_1"))
  const person = e2.aussagen.find((a) => /Verantwortlich/.test(a.text))
  assert.equal(person.status, "widerspruch", "the router decides")
  assert.ok(e2.vorpruefung.abweichung >= 1)
  assert.equal(e2.vorpruefung.uebereinstimmung + e2.vorpruefung.abweichung, e2.vorpruefung.waere_belegt)
})

test("»Korrigieren lassen«: the turn of the correction is checked like any other – the new answer and the corrected copy against the chat's sources", async () => {
  const seen = []
  const { belege, logged } = setup({ answer: "Korrigiert: Der Zins lag bei 10 %.", extra: {
    files: async () => ["/w/out/Bericht (korrigiert).docx"],
    fileText: async (_, file) => { seen.push(file); return "# Ergebnis\n\nDer Zins lag bei 10 %.\n\nDer Umsatz stieg 2026 auf 4,35 Mio. Euro." },
  } })
  // the source was read in the turn before; this turn is the user's correction message
  const before = request()
  await belege.remember({ ...before, messages: [...before.messages,
    { role: "assistant", content: [{ type: "text", text: ANSWER }] },
    { role: "user", id: "u2", content: [{ type: "text", text: "Bitte korrigiere die folgenden Stellen deiner letzten Antwort. …" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "w1", name: "write", input: { filePath: "/w/out/Bericht (korrigiert).docx", content: "…" } }] },
  ] })
  const entry = plain(await belege.finished("ses_1"))
  assert.deepEqual(seen, ["/w/out/Bericht (korrigiert).docx"])
  assert.equal(entry.status, "fertig")
  const inCopy = entry.aussagen.filter((c) => c.datei === "/w/out/Bericht (korrigiert).docx")
  assert.deepEqual(inCopy.map((c) => c.status), ["belegt", "belegt"])
  assert.ok(entry.aussagen.some((c) => !c.datei && c.status === "belegt" && /10 %/.test(c.text)))
  assert.equal(logged.length, 1)
})

test("Beta 264: links with brackets in the target, a list of file names and the Prüfer's closing line are no claims", () => {
  const md = "Die gründliche Prüfung ist abgeschlossen.\n\n[Prüfbericht 21.12.2026.md](C:/a/Prüfbericht 21.12.2026.md) [bericht (geprüft).docx](C:/a/bericht (geprüft).docx) [quartalsbericht (geprüft).pdf](C:/a/quartalsbericht (geprüft).pdf)\n\nDer Bericht in bericht.docx und quartalsbericht.pdf nennt beide 4,35 Mio. Euro Umsatz."
  const s = [...lib.belSentences(md)]
  assert.deepEqual(s, ["Der Bericht in bericht.docx und quartalsbericht.pdf nennt beide 4,35 Mio. Euro Umsatz."])
  assert.ok(!s.join(" ").includes(".docx.docx"))
})

test("a correction's change list (»## Änderungen«) is no claim; the corrected text is", () => {
  const s = [...lib.belSentences("Der Umsatz lag im dritten Quartal bei 4,35 Mio. Euro.\n\n## Änderungen\n\n- Satz 1 blieb unverändert; es waren keine Dateien betroffen.\n- Satz 2: 4,53 durch 4,35 Mio. Euro ersetzt.\n\n## Vorjahr\n\nDer Quartalsbericht nennt 3,90 Mio. Euro für das Vorjahresquartal.")]
  assert.deepEqual(s, ["Der Umsatz lag im dritten Quartal bei 4,35 Mio. Euro.", "Der Quartalsbericht nennt 3,90 Mio. Euro für das Vorjahresquartal."])
})

test("a source named in brackets is no figure; a »Quellen« list is no claim (Beta 266)", () => {
  const nums = (t) => JSON.stringify(lib.belFacts(t).filter((f) => f.kind === "zahl").map((f) => f.value))
  assert.equal(nums("Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2)."), nums("Der Umsatz lag bei 4,35 Mio. Euro."))
  assert.equal(nums("Plan 2.500 (planung.xlsx, Blatt Plan, Zelle B7)"), nums("Plan 2.500"))
  assert.equal(nums("Der Umsatz stieg um 11,5 % (S. 2)"), nums("Der Umsatz stieg um 11,5 %"))
  assert.notEqual(nums("Der Umsatz stieg (um 12 %)."), nums("Der Umsatz stieg."))   // a figure in brackets stays one
  const s = [...lib.belSentences("Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2).\n\n**Quellen:**\n- /Users/max/arbeit/quartalsbericht.pdf, S. 2\n- /Users/max/arbeit/planung.xlsx, Blatt 1\n")]
  assert.deepEqual(s, ["Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2)."])
  const h = [...lib.belSentences("Verantwortlich ist Hans Peter Wimmer (quartalsbericht.pdf, S. 2).\n\n## Quellen\n\n1. quartalsbericht.pdf – Quartalsbericht Q3 2026, 3 Seiten")]
  assert.equal(h.length, 1)
})

test("the Prüfer may look at a folder or file in the shell, nothing more (operator 22.12.2026)", () => {
  const pre = ["/env/python", "/skills/belege/scripts/belege.py"]
  assert.ok(lib.belPrueferCommandOk("ls -la .opencode/work/belege/", pre))
  assert.ok(lib.belPrueferCommandOk('cat ".opencode/work/belege/bericht.json"', pre))
  assert.ok(!lib.belPrueferCommandOk("ls -la .opencode/work/belege/ && rm x", pre))
  assert.ok(!lib.belPrueferCommandOk("cat ../../etc/passwd", pre))
  assert.ok(!lib.belPrueferCommandOk("ls > out.txt", pre))
  assert.ok(!lib.belPrueferCommandOk("ls $HOME", pre))
  assert.ok(!lib.belPrueferCommandOk("rm -rf .opencode/work/belege/", pre))
})

test("quick check: a claim names its origin – zitiert, ungelesen, ohne (Beta 266)", () => {
  const src = [{ id: "q0", name: "quartalsbericht.pdf", path: "/w/.opencode/files/quartalsbericht.1a2b3c4d.md", origin: "quartalsbericht.pdf" }, { id: "q1", name: "wttr.in", path: "" }]
  const s = (t) => lib.belCiteStatus(t, src)
  assert.equal(s("Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2)."), "zitiert")
  assert.equal(s("Laut Quartalsbericht lag der Umsatz bei 4,35 Mio. Euro."), "zitiert")
  assert.equal(s("Aktuell 4 °C, gefühlt 2 °C (wttr.in)."), "zitiert")
  assert.equal(s("Aktuell 4 °C ([wttr.in](https://wttr.in/Wien))."), "zitiert")
  assert.equal(s("Der Umsatz lag bei 4,53 Mio. Euro (bericht.docx, Abschnitt Ergebnis)."), "ungelesen")
  assert.equal(s("Der Umsatz lag bei 4,35 Mio. Euro."), "ohne")
  assert.equal(s("Die Sitzung ist am 15.12.2026."), "ohne")
})

test("quick check: a file the sentence is about is no unread source when what was read names it (Beta 306)", () => {
  const src = [{ id: "q0", name: "body.md", path: "/w/body.md", text: "## Angehängte Mail: Rückfrage zur Frist\n- **Anhänge:** Frist.xlsx\nDie Frist endet am 15. Jänner." }]
  const s = (t) => lib.belCiteStatus(t, src)
  assert.equal(s("Rückfrage zur Frist: Die Frist endet am 15. Jänner, eigener Anhang: Frist.xlsx"), "zitiert")
  assert.equal(s("Dora Test schreibt zur Frist (Anhang: Frist.xlsx)."), "zitiert")
  for (const cites of ["Die Frist endet am 15. Jänner (Frist.xlsx).", "Laut Frist.xlsx endet die Frist am 15. Jänner.", "Die Frist steht in Frist.xlsx, Blatt 1.",
    "Eigener Anhang: Vertrag.pdf"]) assert.equal(s(cites), "ungelesen", cites)
})

test("the Prüfer's model: the router's name for the key as opencode's llmrouter model, else Lyric 4", () => {
  const oc = { provider: { llmrouter: { models: { "lyric-4": { id: "Lyric", name: "Lyric" }, "rhapsody-4.1": { id: "Rhapsody", name: "Rhapsody" } } } } }
  assert.equal(lib.belPrueferModel({ model: "Rhapsody", name: "Rhapsody" }, oc), "llmrouter/rhapsody-4.1")
  assert.equal(lib.belPrueferModel({ model: "lyric-4", name: "Lyric" }, oc), "llmrouter/lyric-4")
  assert.equal(lib.belPrueferModel({ model: "Unbekannt" }, oc), "llmrouter/lyric-4")
  assert.equal(lib.belPrueferModel(null, oc), "llmrouter/lyric-4")
})

test("the Prüfer gets the round's sources whole (webfetch JSON included), only of the answer's round", () => {
  const json = '{"current_condition":[{"temp_C":"4","FeelsLikeC":"2"}],"weather":[{"astronomy":[{"sunrise":"07:43 AM"}]}]}'
  const messages = [
    { role: "user", id: "u0", content: [{ type: "text", text: "Lies alt.md" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "a0", name: "read", input: { filePath: "/w/alt.md" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "a0", name: "read", result: { type: "text", value: "Alter Text der ersten Runde." } }] },
    { role: "assistant", id: "m0", content: [{ type: "text", text: "Erledigt." }] },
    { role: "user", id: "u1", content: [{ type: "text", text: "Wetter Wien?" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c0", name: "webfetch", input: { url: "https://wttr.in/Wien?format=j1" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c0", name: "webfetch", result: { type: "text", value: json } }] },
    { role: "assistant", id: "m1", content: [{ type: "text", text: "Aktuell 4 °C, gefühlt 2 °C." }] },
  ]
  const got = lib.belRoundSources(messages, "m1")
  assert.equal(got.length, 1, JSON.stringify(got))
  assert.ok(got[0].text.includes('"temp_C":"4"'))
  const first = lib.belRoundSources(messages, "m0")
  assert.ok(first.length === 1 && first[0].text.includes("ersten Runde"), JSON.stringify(first))
  const text = lib.belTaskText({ question: "Wetter Wien?", answer: "Aktuell 4 °C", entry: null, files: [], sources: got })
  assert.match(text, /## Quellen dieser Antwort \(vollständig\)[\s\S]*temp_C/)
})

test("»In diesem Chat prüfen« off: no check, the turn is kept; catchUp checks it; on: as always", async () => {
  let on = false
  const { belege, logged, router } = setup({ extra: { chatOn: async (id) => (id === "ses_1" ? on : true) } })
  await belege.remember(request())
  assert.equal(await belege.finished("ses_1"), null)
  assert.equal(router.calls.length, 0)
  assert.equal(logged.length, 0)
  // a second end of the turn while off: still kept, still nothing
  assert.equal(await belege.finished("ses_1"), null)
  // switched on: the plugin's switch file may still say off for a moment – catchUp checks all the same
  const caught = plain(await belege.catchUp("ses_1"))
  assert.equal(caught.ok, true)
  assert.equal(caught.geprueft, true)
  assert.equal(logged.length, 1)
  assert.equal(logged[0][1].messageID, "msg_9")
  // nothing kept any more: the newest answer taken anew from the stored chat (after a restart too)
  assert.equal(plain(await belege.catchUp("ses_1")).ok, true)
  // on: the normal path
  on = true
  await belege.remember(request())
  assert.ok(await belege.finished("ses_1"))
  assert.deepEqual(plain(await belege.catchUp("ses_2", "msg_x")), { ok: false })
})

test("»Bei Recherchen«: the skill recherche or belege loaded in the chat (stored shape and request shape)", () => {
  assert.equal(lib.belSkillUsed([{ type: "assistant", content: [{ type: "tool", name: "skill", state: { input: { id: "recherche" } } }] }]), true)
  assert.equal(lib.belSkillUsed([{ type: "assistant", content: [{ type: "tool", name: "skill", state: { input: { name: "belege" } } }] }]), true)
  assert.equal(lib.belSkillUsed([{ info: {}, parts: [{ type: "tool", tool: "skill", state: { input: { name: "Recherche" } } }] }]), true)
  assert.equal(lib.belSkillUsed([{ role: "assistant", content: [{ type: "tool-call", name: "skill", input: { name: "recherche" } }] }]), true)
  assert.equal(lib.belSkillUsed([{ type: "assistant", content: [{ type: "tool", name: "skill", state: { input: { id: "infografik" } } }] }]), false)
  assert.equal(lib.belSkillUsed([{ type: "user", content: [{ type: "text", text: "recherche" }] }, { content: "recherche" }]), false)
  assert.equal(lib.belSkillUsed(null), false)
})

test("without chatOn every chat is checked (older callers)", async () => {
  const { belege, logged } = setup()
  await belege.remember(request())
  assert.ok(await belege.finished("ses_1"))
  assert.equal(logged.length, 1)
})

test("»Bei Recherchen« per round: a round counts when it loaded the skill or read sources (Beta 268); the round's sources are pinned even when off", async () => {
  const asked = []
  const rounds = new Map()
  const { belege, logged } = setup({ extra: { rounds, chatOn: async (id, round) => { asked.push(round.research); return round.research } } })
  // a round that read a source: counts as research, checked
  await belege.remember(request())
  assert.ok(await belege.finished("ses_1"))
  assert.equal(logged.length, 1)
  assert.ok(rounds.has("ses_1 msg_9"))
  // a round with no source and no skill: not checked
  const plainRound = { sessionID: "ses_1", messages: [
    { role: "user", id: "u2", content: [{ type: "text", text: "Danke!" }] },
    { role: "assistant", id: "msg_10", content: [{ type: "text", text: "Gern geschehen, am 3. März 2027 ist es so weit." }] }] }
  await belege.remember(plainRound)
  assert.equal(await belege.finished("ses_1"), null)
  // the next round loads the skill recherche, no source: checked
  const r = { sessionID: "ses_1", messages: [
    { role: "user", id: "u3", content: [{ type: "text", text: "Recherchiere das." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "s1", name: "skill", input: { name: "recherche" } }] },
    { role: "assistant", id: "msg_11", content: [{ type: "text", text: "Am 4. März 2027 ist es so weit." }] }] }
  await belege.remember(r)
  await belege.finished("ses_1")
  assert.deepEqual(asked, [true, false, true])
})

test("catchUp(messageID): an older round is cut from the stored chat, taken anew and checked – its entry has that answer's id", async () => {
  const stored = [
    { type: "user", id: "u1", content: [{ type: "text", text: "Fasse den Bericht zusammen." }] },
    { type: "assistant", id: "a1", content: [{ type: "tool", name: "read", callID: "c0", state: { status: "completed", input: { filePath: "/w/bericht0.md" }, output: SOURCE } }] },
    { type: "assistant", id: "msg_1", content: [{ type: "text", text: ANSWER }] },
    { type: "user", id: "u2", content: [{ type: "text", text: "Danke, und das Wetter?" }] },
    { type: "assistant", id: "msg_2", content: [{ type: "text", text: "Es ist sonnig." }] },
  ]
  const rounds = new Map()
  const { belege, logged } = setup({ extra: { rounds, messages: async () => stored, chatOn: async () => false } })
  const caught = plain(await belege.catchUp("ses_1", "msg_1"))
  assert.equal(caught.ok, true)
  assert.equal(caught.geprueft, true)
  assert.equal(logged.length, 1)
  assert.equal(logged[0][1].messageID, "msg_1")
  // the first round's source came back from the stored chat: claims were checked against it
  assert.ok(logged[0][1].aussagen.length > 0)
  assert.ok(rounds.has("ses_1 msg_1"))
  // an answer the chat does not have: nothing
  assert.deepEqual(plain(await belege.catchUp("ses_1", "msg_x")), { ok: false })
})

test("the stored chat as a model request: tool parts become tool-call and tool-result", () => {
  const out = plain(lib.belStoredRequest([
    { type: "user", id: "u1", content: [{ type: "text", text: "Hallo" }] },
    { type: "assistant", id: "a1", content: [{ type: "text", text: "x", synthetic: true }, { type: "tool", name: "read", callID: "c1", state: { status: "completed", input: { filePath: "/a.md" }, output: "Text" } }] },
    { role: "user", content: "schon im Format" },
  ]))
  assert.deepEqual(out[0], { role: "user", id: "u1", content: [{ type: "text", text: "Hallo" }] })
  assert.deepEqual(out[1], { role: "assistant", id: "a1", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "/a.md" } }] })
  assert.deepEqual(out[2], { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "Text" } }] })
  assert.deepEqual(out[3], { role: "user", content: "schon im Format" })
})

test("catchUp(messageID) of the newest answer takes the kept round with its sources – not the stored chat (win/mac-test, Beta 268: »ohne Quelle«)", async () => {
  let on = false
  const stored = [
    { type: "user", id: "u1", content: [{ type: "text", text: "Fasse zusammen." }] },
    { type: "assistant", id: "msg_9", content: [{ type: "text", text: ANSWER }] },
  ]
  const { belege, logged } = setup({ extra: { rounds: new Map(), messages: async () => stored, chatOn: async () => on } })
  await belege.remember(request())
  assert.equal(await belege.finished("ses_1"), null)
  on = true
  const caught = plain(await belege.catchUp("ses_1", "msg_9"))
  assert.equal(caught.ok, true)
  assert.equal(logged.length, 1)
  assert.ok(!logged[0][1].quellenlos, "the round read a source")
})

test("switched off, a later request of the same session replaces the turn: the catch-up still takes the answer's own round (mac/win-test, Beta 269)", async () => {
  let on = false
  const { belege, logged } = setup({ extra: { rounds: new Map(), chatOn: async () => on } })
  await belege.remember(request())
  assert.equal(await belege.finished("ses_1"), null)
  // opencode's summary request: no tools, another user message
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "sum", content: [{ type: "text", text: "Fasse den Chat in einem Satz zusammen." }] }] })
  on = true
  const caught = plain(await belege.catchUp("ses_1", ""))
  assert.equal(caught.ok, true)
  assert.equal(logged.length, 1)
  assert.ok(!logged[0][1].quellenlos, "the answer's round read a source")
})

test("quick check: an answer from what the chat read rounds before names its origin – »mit Quelle« though nothing was read this round (mac/win-test, Beta 270)", async () => {
  const text = "Ansprechpartner Finanzen ist Hans Peter Wimmer (notiz.md, Zeile 4)."
  const stored = [
    { type: "user", id: "u1", content: [{ type: "text", text: "Lies notiz.md." }] },
    { type: "assistant", id: "a1", content: [{ type: "tool", name: "read", callID: "c0", state: { status: "completed", input: { filePath: "/w/notiz.md" }, output: "[cleared]" } }] },
    { type: "assistant", id: "msg_1", content: [{ type: "text", text: "Gelesen." }] },
    { type: "user", id: "u2", content: [{ type: "text", text: "Wer ist Ansprechpartner Finanzen?" }] },
    { type: "assistant", id: "msg_2", content: [{ type: "text", text }] },
  ]
  const { belege, logged } = setup({ answer: text, extra: { mode: "zitate", messages: async () => stored } })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u2", content: [{ type: "text", text: "Wer ist Ansprechpartner Finanzen?" }] }] })
  await belege.finished("ses_1")
  assert.equal(logged.length, 1)
  assert.equal(logged[0][1].aussagen[0].status, "zitiert")
  assert.ok(!logged[0][1].quellenlos)
})

test("the Prüfer may ask where it is (pwd – mac/win-test, Beta 271)", () => {
  assert.equal(lib.belPrueferCommandOk("pwd", "python3 /x/belege.py"), true)
})

test("source hint: every content a tool brought ends with the same reminder, once; media and folder lists left alone (Beta 272)", () => {
  const input = { sessionID: "s", messages: [
    { role: "user", content: [{ type: "text", text: "Lies den Bericht." }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "/w/a.md" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "Umsatz 4,35 Mio." } }] },
  ] }
  lib.belSourceHint(input)
  const value = input.messages[2].content[0].result.value
  assert.ok(value.startsWith("Umsatz 4,35 Mio.") && value.includes("[Quelle: <Datei>, <Stelle>]"))
  lib.belSourceHint(input)
  assert.equal(input.messages[2].content[0].result.value, value)
})

test("source hint: not at the working files of Gremium, Tiefenrecherche and Prüfer, a text version of a document keeps it (Beta 304)", () => {
  const value = (filePath) => {
    const input = { sessionID: "s", messages: [
      { role: "user", content: [{ type: "text", text: "Frag das Gremium." }] },
      { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath } }] },
      { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "Laufzeit 5 Jahre" } }] },
    ] }
    lib.belSourceHint(input)
    return input.messages[2].content[0].result.value
  }
  for (const own of [".opencode/work/tiefe/gremium.json", "/w/Chats/x/.opencode/work/tiefe/ergebnis.json", "C:\\w\\.opencode\\work\\belege\\befunde-1.json"]) assert.equal(value(own), "Laufzeit 5 Jahre", own)
  for (const source of ["/w/.opencode/work/ses_abc/vertrag.pdf.md", "/w/tiefe/notiz.md"]) assert.ok(value(source).includes("[Quelle: <Datei>, <Stelle>]"), source)
})

test("quick check: figures that stand in what the chat asked or read have their origin – rows, rounded sums, the query's year, database dates (Bank, 22.12.2026)", () => {
  const result = "WPBEZ;ISIN;ANZ;KAUF;VERK;STUECK;BETRAG;WHG\nOMV;AT0000743059;284;159;125;1316470;90372034.87;EUR\nPolytec Holding AG;AT0000A00XX9;500;253;247;3882036;17241974.93;EUR\n" +
    "Wr.Privatbk.Ausgew.;AT0000675798;783;48;735;139680;2068736.90;EUR\nWr.Privatb.Eur.Pr.A;AT0000500277;674;25;649;45431.6;291445.31;EUR\n" +
    "AGORA Immo.FRN 17-27;300000;323.5;979475.00;979575.00;20261229\nAT & S;1500;110.55;165692.34;20261223\nBUCHDAT 20261221 VALUTA 20261222"
  const query = JSON.stringify({ sql: "SELECT … FROM H010DTA.WF WHERE WFSTAT = 4 AND VALUTA BETWEEN 20260101 AND 20261231" })
  const pool = lib.belFactPool([{ text: result }, { text: query }])
  for (const ok of [
    "1 – Wr.Privatbk.Ausgew. – AT0000675798 – 783 – 48 – 735 – 139.680 – 2.068.736,90 – EUR.",
    "Die Privatkundenanleihen (Pos. 1–2) werden überwiegend verkauft (735 vs. 48 Käufe bzw. 649 vs. 25).",
    "Nach Volumen dominiert OMV mit ~90,4 Mio. EUR; bei den Stücken führt Polytec mit ~3,9 Mio. Stück.",
    "Zeitraum: Kalender 2026 nach Valutadatum; das laufende Jahr ist noch nicht abgeschlossen.",
    "Alle drei Geschäfte wurden am 21.12.2026 gebucht, Valuta 22.12.2026.",
    "Kauf und Verkauf von je 300.000 „AGORA Immo.FRN 17-27“ (Valuta 29.12.2026, Kurs 323,5, Beträge 979.475 bzw. 979.575 EUR) sowie ein Kauf von 1.500 „AT & S“ (Valuta 23.12.2026, Kurs 110,55, 165.692,34 EUR).",
  ]) assert.equal(lib.belFromPool(ok, pool), true, ok)
  for (const no of [
    "OMV erzielte 91,8 Mio. EUR.",                 // not in the result
    "Es waren 3 Geschäfte.",                         // only a small number: no proof of anything
    "Valuta war der 15.11.2026.",                    // a date not there
    "Plug Power wurde 2025 am meisten gehandelt.",   // a year neither asked nor read
  ]) assert.equal(lib.belFromPool(no, pool), false, no)
})

test("quick check: a calculation shown with its values from the sources has its origin, its result is the model's own (win/mac-test, Beta 279)", () => {
  const pool = lib.belFactPool([{ text: "Position;Betrag\nA;1.200.000\nB;1.300.000\nSumme laut Datei;2.600.000" }])
  for (const ok of [
    "Die Summe der Positionen ist 1.200.000 + 1.300.000 = 2.500.000 €.",
    "Abweichung: (2.600.000 − 2.500.000) / 2.500.000 = 4 %.",
    "Anteil B: 1.300.000 / 2.600.000 = 50 %.",
  ]) assert.equal(lib.belFromPool(ok, pool), true, ok)
  for (const no of [
    "Die Summe der Positionen ist 2.500.000 €.",          // no calculation shown, not in the file
    "Abweichung: (2.700.000 − 2.500.000) / 2.500.000 = 8 %.", // a value going in that is not there
  ]) assert.equal(lib.belFromPool(no, pool), false, no)
})

test("quick check: chains, a unit from the header, percent against a share; an estimate never (Kurzabnahme Beta 280)", () => {
  const pool = lib.belFactPool([{ text: "Position;Betrag (Tsd. €);Anteil\nA;1200;0.48\nB;1300;0.52\nSumme laut Datei;2600;1.01\nPuffer;80;0.03" }])
  for (const ok of [
    "Anteil-Summe: 0,48 + 0,52 = 1,00; laut Datei 1,01 = 101 %.",
    "Abweichung: (2500 − 2600) / 2600 = −0,0385 = −3,85 %.",
    "Die Summe laut Datei beträgt 2600 Tsd. €.",
    "Der Anteil von A liegt bei 48 %.",
    "(1200 + 1300) = 2500 Tsd. €; in B7 steht 2600 Tsd. €.",
  ]) assert.equal(lib.belFromPool(ok, pool), true, ok)
  for (const no of [
    "Geschätzte Zahl (ohne Quelle): Der Puffer beträgt etwa 80 Tsd. €.",
    "Schätzungsweise 2600 Tsd. € fallen 2027 an.",
    "Die Summe laut Datei beträgt 2600 Mio. €.",          // another scale than the cell's
    "Der Anteil von A liegt bei 58 %.",
  ]) assert.equal(lib.belFromPool(no, pool), false, no)
})

// Bank, 23.12.2026: the list of the diagrams was underlined as »ohne Quellenangabe«.
test("sentences: lines that only name files are left out, one that says something stays", () => {
  assert.deepEqual(plain(lib.belSentences(["**Dateien** (je SVG-Quelle und PNG, beide im Ergebnisse-Ordner):", "",
    "- [zustandsdiagramm-wpb01-2.svg](Ergebnisse/zustandsdiagramm-wpb01-2.svg) · [PNG](Ergebnisse/zustandsdiagramm-wpb01-2.png)",
    "- `bericht (geprüft).docx`", "- **SVG (bearbeitbar):** `/Users/x/Brain Agent/Chats/2026-12-23 17.45.00/Ergebnisse/antrag.svg`", "- Bearbeitbare Quelle: [antrag.json](antrag.json)", "- PDF: antrag.pdf (zum Drucken)", "- [SVG (bearbeitbar)](file:///Users/x/Brain%20Agent/Chats/2026-12-23%2017.50.12/Ergebnisse/a.svg)", "- [PNG (1312 × 1164 px)](file:///Users/x/a.png)", "- [PDF](file:///Users/x/a.pdf)", "- [a.png](file:///Users/x/a.png) – Bild, 1440 × 854 px", "- [a.json](file:///Users/x/a.json) – Beschreibung, falls du das Diagramm ändern willst",
    "- [antrag.svg](file:///C:/Users/x/a.svg) (Quelle, bearbeitbar in z. B. Inkscape oder Illustrator)", "- [antrag.png](file:///C:/Users/x/a.png) (1312 × 1368 px)", "- [foto.jpg](foto.jpg), [ton.mp3](ton.mp3)", "",
    "- [umsatz.xlsx](umsatz.xlsx): 12 % mehr Umsatz im Jahr 2026"].join("\n"))),
    ["umsatz.xlsx: 12 % mehr Umsatz im Jahr 2026"])
  assert.equal(lib.belSentences("- Der Kredit wurde laut vertrag.pdf im März genehmigt.").length, 1)
  assert.equal(lib.belSentences("- Kündigungsfrist 3 Monate: vertrag.pdf").length, 1)
  assert.equal(lib.belSentences("- [vertrag.pdf](vertrag.pdf) – Laufzeit bis 2028, Kündigung 3 Monate vorher").length, 1)
})

// both VMs, Beta 287: off and on again checked the answer anew, the entry was a duplicate, »wird geprüft« stayed
test("switched on again: an answer that has its check is not checked anew", async () => {
  const { belege, logged, router } = setup({ extra: { checked: (id, mid) => logged.some(([chat, e]) => chat === id && e.messageID === mid) } })
  await belege.remember(request())
  await belege.finished("ses_1")
  const calls = router.calls.length
  assert.equal(logged.length, 1)
  assert.deepEqual(plain(await belege.catchUp("ses_1")), { ok: true, geprueft: true })
  assert.equal(router.calls.length, calls)
  assert.equal(logged.length, 1)
})

// both VMs, Beta 291: »Die Excel-Datei ist erstellt: Tilgungsplan_120000_….xlsx« was »Quelle nicht gelesen«
test("the digits of a file's name are no figures; a file the turn wrote is known", () => {
  assert.deepEqual(plain(lib.belFacts("Die Datei ist erstellt: Tilgungsplan_120000_Euro_15_Jahre.xlsx")), [])
  assert.equal(lib.belFacts("In plan-2026.xlsx stehen 12 Kredite.").length, 1)
})

// mac-test, Beta 291 bericht-viele: 40 figures in a view, »Nichts zu prüfen.«
test("the rows and texts of a view are checked like a table, forms and code are not", () => {
  const view = (v) => "Hier die Kennzahlen:\n\n```brain-ansicht\n" + JSON.stringify(v, null, 1) + "\n```\n\n**Quellen:**\n- jahresbericht.md"
  const rows = Array.from({ length: 40 }, (_, i) => ({ satz: `Die Filiale ${i + 1} vergab Kredite`, wert: 1200000 + i, quelle: "jahresbericht.md, Abschnitt Filialen", ampel: "ok" }))
  const said = plain(lib.belSentences(view({ board: 1, title: "K", data: { k: { columns: { satz: "text", wert: "money", quelle: "text", ampel: "tone" }, rows } },
    layout: [{ type: "tabs", tabs: [{ label: "a", children: [{ type: "table", data: "k", columns: ["satz", "wert"] }] }] }, { type: "chart", kind: "bar", title: "x", x: "k.satz" }, { type: "kpi", label: "Anzahl", value: "count(k)" }] })))
  assert.equal(said.length, 40)
  assert.equal(said[0], "Die Filiale 1 vergab Kredite – 1.200.000 € – jahresbericht.md, Abschnitt Filialen.")
  assert.equal(lib.belCiteStatus(said[0], [{ path: "/x/jahresbericht.md" }]), "zitiert")
  assert.equal(lib.belCiteStatus(said[0], [{ path: "/x/anderes.md" }]), "ungelesen")
  assert.deepEqual(plain(lib.belSentences(view({ board: 1, title: "F", layout: [{ type: "input", id: "a", label: "Betrag in Euro", kind: "money", value: 450 }, { type: "letter", title: "Brief", body: "Ihre Rate von 450 Euro wird gestundet." }] }))), [])
  assert.deepEqual(plain(lib.belSentences(view({ board: 1, title: "T", layout: [{ type: "text", text: "Die Quote lag bei **12,5 %** im März." }, { type: "kpi", label: "Kreditvolumen", value: 4350000, format: "money" }] }))),
    ["Die Quote lag bei 12,5 % im März.", "Kreditvolumen: 4.350.000 €."])
  assert.deepEqual(plain(lib.belSentences("```brain-ansicht\n{kaputt\n```\n\n```js\nconst betrag = 1200000 // der Betrag\n```")), [])
})

test("what a helper of the chat read counts as read (deep research, mac-test Beta 293)", async () => {
  const text = "Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2). Der Gewinn sank auf 1,2 Mio. Euro (fremd.pdf, S. 1)."
  const helper = [{ type: "assistant", content: [{ type: "tool", name: "read", state: { input: { filePath: "/w/.opencode/files/quartalsbericht.1a2b3c4d.md" } } }] }]
  const run = async (task) => {
    const { belege } = setup({ extra: { mode: "zitate", messages: async (id) => id === "ses_helfer1" ? helper : [{ type: "user", id: "u1" }, ...task, { type: "assistant", id: "msg_9", content: [{ type: "text", text }] }] } })
    await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: "Recherchiere" }, { role: "assistant", content: [{ type: "tool-call", id: "t", name: "read", input: { filePath: "/w/liste.md" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "t", name: "read", result: { type: "text", value: "Liste der Unterlagen ohne Zahlen" } }] }] })
    const e = plain(await belege.finished("ses_1"))
    return e.aussagen.map((a) => a.status)
  }
  assert.deepEqual(await run([]), ["ungelesen", "ungelesen"])
  assert.deepEqual(await run([{ type: "assistant", content: [{ type: "tool", name: "subagent", state: { status: "completed", metadata: { sessionId: "ses_helfer1" }, output: "fertig" } }] }]), ["zitiert", "ungelesen"])
})

test("a contract number the sources do not hold takes the credit away (win-test, Beta 294)", () => {
  const pool = lib.belFactPool([{ text: "Nr | Kunde | Betrag\nKR-1008 | Muster | 250.000 €\nAT4711 | Probe | 12.500 €" }])
  assert.equal(lib.belFromPool("KR-1008 – Muster – 250.000 €.", pool), true)
  assert.equal(lib.belFromPool("V-12 – Muster – 250.000 €.", pool), false)
  assert.equal(lib.belFromPool("AT4711 – Probe – 12.500 €.", pool), true)
  assert.equal(lib.belFromPool("Im Q3 lag der Betrag bei 250.000 €.", pool), true)
})

test("a file a command of the chat wrote is the chat's own, a link to it no unread source (win-test, Beta 295)", () => {
  const files = (command) => [...lib.belChatFiles([{ content: [{ type: "tool", name: "shell", state: { input: { command } } }] }])]
  assert.deepEqual(files('curl -sL -o "Ergebnisse/seite 1.html" https://example.com'), ["Ergebnisse/seite 1.html"])
  assert.deepEqual(files("curl https://x.at/a.csv > werte.csv 2>&1"), ["werte.csv"])
  assert.deepEqual(files("ls bericht.pdf; cat notiz.md"), [])
  const known = files("curl -o seite.html https://example.com").map((path) => ({ path }))
  assert.equal(lib.belCiteStatus("Die Seite liegt in seite.html.", known), "zitiert")
  assert.equal(lib.belCiteStatus("Laut bericht.pdf sind es 5 %.", known), "ungelesen")
})

test("»(Abschn. 1)« ends no sentence (Beta 296: fragments »1) könnten …« without a source)", () => {
  const one = "Die Reserven (Abschn. 1) könnten für einen Ausbau um 12 % sprechen."
  assert.deepEqual([...lib.belSentences(one + " Das zeigt auch Kap. 3 mit 40 Seiten.")], [one, "Das zeigt auch Kap. 3 mit 40 Seiten."])
})

// ---------- the citation form (2026-12-28) ----------

test("citation form: taken out of the sentences – before the full stop, on its own line, in a table's row, »ebd.«, »s. o.«", () => {
  const s = plain(lib.belStatements([
    'Der Umsatz lag bei 4,35 Mio. Euro. [Quelle: quartalsbericht.pdf, S. 2 — "Der Umsatz stieg auf 4,35 Mio. Euro. Das ist viel."] Das Zinsergebnis lag bei 1.250 Tsd. Euro [Quelle: ebd., S. 3 — "Zinsergebnis 1.250"].',
    "",
    '- Laufzeit: 20 Jahre [Quelle: richtlinie.docx, Abschnitt Laufzeit — „höchstens 20 Jahre“]',
    "- Beleihung: 80 %",
    '  *[Quelle: richtlinie.docx — "darf 80 % nicht übersteigen"]*',
    "",
    "| Satz | Höhe | Quelle |", "|---|---|---|",
    '| Einlage | 2,75 % | [Quelle: EZB (Beschlüsse), https://ecb.europa.eu/x.html — "auf 2,75 %"] |',
    "| Refinanzierung | 2,90 % | s. o. |",
  ].join("\n")))
  assert.deepEqual(s.map((x) => [x.text, x.zitate.map((z) => [z.name, z.ort, z.adresse, z.zitat])]), [
    ["Der Umsatz lag bei 4,35 Mio. Euro.", [["quartalsbericht.pdf", "S. 2", "", "Der Umsatz stieg auf 4,35 Mio. Euro. Das ist viel."]]],
    ["Das Zinsergebnis lag bei 1.250 Tsd. Euro.", [["quartalsbericht.pdf", "S. 3", "", "Zinsergebnis 1.250"]]],
    ["Laufzeit: 20 Jahre", [["richtlinie.docx", "Abschnitt Laufzeit", "", "höchstens 20 Jahre"]]],
    ["Beleihung: 80 %", [["richtlinie.docx", "", "", "darf 80 % nicht übersteigen"]]],
    ["Einlage – 2,75 %.", [["EZB (Beschlüsse)", "", "https://ecb.europa.eu/x.html", "auf 2,75 %"]]],
    ["Refinanzierung – 2,90 % – s. o..", [["EZB (Beschlüsse)", "", "https://ecb.europa.eu/x.html", "auf 2,75 %"]]],
  ])
  assert.equal(s[0].mit, "Der Umsatz lag bei 4,35 Mio. Euro (quartalsbericht.pdf, S. 2).")
  assert.deepEqual(plain(lib.belStatements("Ohne Angabe: 5 Mio. Euro Umsatz.")), [{ text: "Ohne Angabe: 5 Mio. Euro Umsatz.", mit: "Ohne Angabe: 5 Mio. Euro Umsatz.", zitate: [] }])
})

test("citation check: read, never read or unknown; the fitting place in the source, none when nothing clearly fits", () => {
  const sources = [{ name: "bericht.pdf", path: "/w/bericht.pdf", text: "1: Vorwort zum Jahr\n\f\n3: Der **Umsatz** stieg im Vorjahr auf 4,35 Mio. Euro.\n\n5: Die Filiale Linz schließt im März.\n\f\n7: Der Umsatz im Ausland lag bei 4,35 Mio. Euro." },
    { name: "websearch", path: "", text: "## [EZB](https://www.ecb.europa.eu/x.html)\nDie Sätze steigen auf 2,75 %.\n## [Blog](https://blog.at/a)\nEin Kommentar. Die Sätze steigen auf 9,99 %.\nhttps://c.at https://d.at" }]
  const known = [...sources, { path: "/w/alt.pdf" }]
  const check = (teil, name = "bericht.pdf", ort = "", adresse = "", list = sources) => plain(lib.belCheckCitation({ name, ort, adresse, zitat: "", teil }, list, known))
  const hit = check("Der Umsatz lag bei 4,35 Mio. Euro", "bericht.pdf", "S. 2")
  assert.deepEqual([hit.stand, hit.page, hit.path], ["gelesen", 2, "/w/bericht.pdf"])
  assert.match(hit.text, /stieg im Vorjahr auf 4,35/)
  assert.equal(check("Der Umsatz lag bei 4,35 Mio. Euro", "bericht.pdf", "S. 3").page, 3)
  assert.match(check("Im März schließt die Filiale Linz").text, /Filiale Linz/)
  const none = check("Der Gewinn betrug 12 Mio. Euro")
  assert.deepEqual([none.stand, none.text, none.path], ["gelesen", undefined, "/w/bericht.pdf"])
  assert.equal(check("x", "fremd.pdf").stand, "ungelesen")
  assert.equal(check("x", "alt.pdf").stand, "offen")
  // one page of several in a search's result
  assert.match(check("Die Sätze steigen auf 2,75 %", "EZB", "", "https://ecb.europa.eu/x.html").text, /2,75/)
  assert.equal(check("Die Sätze steigen auf 9,99 %", "EZB", "", "https://ecb.europa.eu/x.html").text, undefined)
  assert.equal(check("x", "EZB", "", "https://andere.eu/").stand, "ungelesen")
  assert.equal(lib.belCitedStatus([{ stand: "gelesen" }, { stand: "ungelesen" }]), "ungelesen")
  assert.equal(lib.belCitedStatus([{ stand: "offen" }]), "zitiert")
  const teile = plain(lib.belStatements("Alpha hat 3 Monate [Quelle: a.docx, § 6], Beta 6 Monate [b.docx, § 6] und [b.docx](/w/b.docx) bleibt.")).flatMap((x) => x.zitate.map((z) => [z.name, z.ort, z.teil]))
  assert.deepEqual(teile, [["a.docx", "§ 6", "Alpha hat 3 Monate"], ["b.docx", "§ 6", "Beta 6 Monate"]])
})

test("Beta 317: a file read by a script in quotes counts as read; a short table it printed is a source", () => {
  const command = `"C:/x/python.exe" -c "import openpyxl; wb=openpyxl.load_workbook('planung.xlsx'); [print(r) for r in wb.active.values]"`
  assert.deepEqual(plain(lib.belCommandDocs(command)), ["planung.xlsx"])
  assert.deepEqual(plain(lib.belCommandDocs('python doc2md.py "Bericht 2026.pdf" b.docx')), ["Bericht 2026.pdf", "b.docx"])
  const call = (command, output, status = "completed") => ({ type: "assistant", content: [{ type: "tool", name: "shell", state: { status, input: { command }, output } }] })
  const files = (...list) => plain(lib.belChatFiles(list))
  assert.deepEqual(files(call(command, "('Personal', 1200)")), ["planung.xlsx"])
  assert.deepEqual(files(call(command, "Traceback (most recent call last): …")), [])
  assert.deepEqual(files(call(command, "")), [])
  assert.deepEqual(files(call("ls -la planung.xlsx", "-rw-r--r-- planung.xlsx")), [])
  assert.deepEqual(files(call("mv planung.xlsx alt.xlsx", "ok")), [])
  const write = { type: "assistant", content: [{ type: "tool", name: "write", state: { status: "completed", input: { filePath: "/w/lies.py", content: "wb = load_workbook('planung.xlsx')" } } }] }
  assert.deepEqual(files(write, call("python3 lies.py", "Personal 1200")), ["/w/lies.py", "planung.xlsx"])
  const shell = (command, value) => plain(lib.belShellSources([{ role: "assistant", content: [{ type: "tool-call", id: "a", name: "shell", input: { command } }] }, { role: "tool", content: [{ type: "tool-result", id: "a", name: "shell", result: { type: "text", value } }] }], -1)).map((x) => x.name)
  assert.deepEqual(shell(command, "('Personal', 1200)\n('Reisen', 150)"), ["planung.xlsx"])
  assert.deepEqual(shell("python -c \"d=Document(); d.save('neu.docx'); print('Gespeichert, fertig')\"", "Gespeichert, fertig: neu.docx"), [])
})

test("Beta 317: several sources in one citation are one each; an address ending in .html is no file", () => {
  const list = (t) => plain(lib.belCitations(t).list).map((z) => [z.name, z.ort, z.adresse])
  const two = "Er ist 3.798 m hoch [Quelle: Britannica – Grossglockner, https://www.britannica.com/place/Grossglockner; ebenso GeoSphere – Rocky Austria, https://rocky-austria.at/zentrale-ostalpen.html]."
  assert.deepEqual(list(two), [["Britannica – Grossglockner", "", "https://www.britannica.com/place/Grossglockner"], ["GeoSphere – Rocky Austria", "", "https://rocky-austria.at/zentrale-ostalpen.html"]])
  assert.deepEqual(list("x [Quelle: A, https://a.at/x, B, https://b.at/y]"), [["A", "", "https://a.at/x"], ["B", "", "https://b.at/y"]])
  assert.deepEqual(list("x [Quelle: a.pdf, S. 2; b.docx, § 3]"), [["a.pdf", "S. 2", ""], ["b.docx", "§ 3", ""]])
  assert.deepEqual(list("x [Quelle: a.pdf, S. 2; S. 4]"), [["a.pdf", "S. 2; S. 4", ""]])
  assert.deepEqual(list("x [Quelle: a.pdf, S. 2 — \"eins; zwei b.pdf\"]").length, 1)
  const sources = [{ name: "websearch", path: "", text: "## [Grossglockner](https://www.britannica.com/place/Grossglockner)\n3.798 m\n## [Rocky](https://rocky-austria.at/zentrale-ostalpen.html)\nBerge" }]
  const one = lib.belStatements(two)[0]
  assert.deepEqual(plain(one.zitate.map((z) => lib.belCheckCitation(z, sources, sources).stand)), ["gelesen", "gelesen"])
  assert.equal(lib.belCheckCitation({ name: "Fremd, https://x.at/a.html", ort: "", adresse: "https://fremd.at/a.html#oben", zitat: "", teil: "x" }, sources, sources).stand, "ungelesen")
})

test("Beta 317: the fitting row of a sheet, with the scale of its header and a share as percent", () => {
  const sheet = (text) => [{ name: "planung.xlsx", path: "/w/.opencode/files/planung.1a2b3c4d.md", text }]
  const table = "## Plan\n\n| Kostenart | Betrag (Tsd. €) | Anteil |\n|---|---|---|\n| Personal | 1200 | 0.48 |\n| Reisen | 150 | 0.06 |"
  const find = (teil, ort = "", text = table) => lib.belCheckCitation({ name: "planung.xlsx", ort, adresse: "", zitat: "", teil }, sheet(text), sheet(text)).text
  assert.equal(find("Für Personal sind 1.200 Tsd. € geplant", "Zeile „Personal“"), "Personal – 1200 – 0.48")
  assert.equal(find("Reisen kosten 150 Tsd. €"), "Reisen – 150 – 0.06")
  assert.equal(find("Personal macht 48 % aus"), "Personal – 1200 – 0.48")
  assert.match(find("Personal: 1.200 Tsd. €", "", "Kosten in Tsd. €\n('Personal', 1200)\n('Reisen', 150)"), /Personal/)
  assert.equal(find("Für Miete sind 900 Tsd. € geplant"), undefined)
})

test("Beta 317: a workbook read by a script is »gelesen«, its place found, and the card can open it (win-test)", async () => {
  const command = `"C:/x/python.exe" -c "import openpyxl; wb=openpyxl.load_workbook('planung.xlsx'); [print(r) for r in wb.active.values]"`
  const output = "('Kostenart', 'Betrag (Tsd. €)', 'Anteil')\n('Personal', 1200, 0.48)\n('Reisen', 150, 0.06)"
  const text = "Für Personal sind 1.200 Tsd. € geplant [Quelle: planung.xlsx, Zeile „Personal“]."
  const stored = [{ type: "user", id: "u1", content: [{ type: "text", text: "Beträge?" }] },
    { type: "assistant", id: "a1", content: [{ type: "tool", name: "shell", callID: "c1", state: { status: "completed", input: { command }, output } }] },
    { type: "assistant", id: "msg_1", content: [{ type: "text", text }] }]
  const { belege, logged } = setup({ answer: text, extra: { mode: "zitate", messages: async () => stored, place: async (_, f) => "/w/" + f } })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: [{ type: "text", text: "Beträge?" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "shell", input: { command } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "shell", result: { type: "text", value: output } }] }] })
  await belege.finished("ses_1")
  const one = logged[0][1].aussagen[0], z = one.zitate[0]
  assert.deepEqual([one.status, z.stand, z.path], ["zitiert", "gelesen", "/w/planung.xlsx"])
  assert.match(z.text, /Personal.*1200/)
})

test("Beta 317: the real command of win-test; the report of »Gründlich prüfen« is no unread source", () => {
  const command = `"C:/Users/admin/AppData/Roaming/opencode/python-env/venv/Scripts/python.exe" -c "\nimport openpyxl\nwb = openpyxl.load_workbook(r'C:/Users/admin/Brain Agent/Chats/2026-12-28 11.45.56/planung.xlsx', data_only=True)\nfor ws in wb.worksheets:\n    print(f'== Sheet: {ws.title}')\n    for row in ws.iter_rows(values_only=True): print(row)"`
  const full = "C:/Users/admin/Brain Agent/Chats/2026-12-28 11.45.56/planung.xlsx"
  assert.ok(plain(lib.belCommandDocs(command)).includes(full))
  const output = "== Sheet: Planung 2027\n('Posten', 'Betrag (Tsd. \uFFFD)', 'Anteil')\n('Personal', 1200, 0.48)\n('Miete', 300, 0.12)\n('Reisen', 150, 0.06)"
  const src = plain(lib.belShellSources([{ role: "assistant", content: [{ type: "tool-call", id: "a", name: "shell", input: { command } }] }, { role: "tool", content: [{ type: "tool-result", id: "a", name: "shell", result: { type: "text", value: output } }] }], -1))
  assert.equal(src[0].name, "planung.xlsx")
  const z = lib.belCheckCitation({ name: "planung.xlsx", ort: "Blatt „Planung 2027“, Zeilen Personal und Reisen", adresse: "", zitat: "", teil: "Für Personal sind 1.200 Tsd. € (1,2 Mio. €) geplant" }, src, src)
  assert.equal(z.stand, "gelesen")
  assert.match(z.text, /Personal.*1200/)
  assert.deepEqual(plain(lib.belCommandDocs('python x.py "bericht (geprüft).pdf"')), ["bericht (geprüft).pdf"])
  assert.equal(lib.belOwnProduct("Details stehen im Prüfbericht 28.12.2026 12.10.md; eine kommentierte Kopie liegt daneben."), true)
  assert.equal(lib.belOwnProduct("quartalsbericht (geprüft).pdf – kommentierte Kopie, 0 Befunde"), true)
  assert.equal(lib.belOwnProduct("Der Umsatz lag laut Prüfbericht 28.12.2026.md bei 4,35 Mio. Euro."), false)
  assert.equal(lib.belOwnProduct("Details stehen in fremd.pdf."), false)
})

test("Beta 317: a PDF read as a file (its text from the device) is »gelesen« with page and place (win-test)", async () => {
  const text = "Der Umsatz lag 2026 bei 4,35 Mio. Euro [Quelle: bericht.pdf, S. 2]."
  const { belege, logged } = setup({ answer: text, extra: { mode: "zitate", document: async () => "Deckblatt\n\f\nDer Umsatz stieg 2026 auf 4,35 Mio. Euro.\n" } })
  await belege.remember({ sessionID: "ses_1", messages: [{ role: "user", id: "u1", content: [{ type: "text", text: "Umsatz?" }] },
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "/w/bericht.pdf" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "PDF read successfully: /w/bericht.pdf [application/pdf]" } }] }] })
  await belege.finished("ses_1")
  const z = logged[0][1].aussagen[0].zitate[0]
  assert.deepEqual([z.stand, z.page, z.path], ["gelesen", 2, "/w/bericht.pdf"])
  assert.match(z.text, /4,35 Mio/)
})

test("Beta 318: after `excel.py --analyse` only a row of the workbook is a place, never what was worked out", () => {
  const text = "# Analyse planung.xlsx\n\n5 Zeilen · Summe Betrag (Tsd. €): 2.500 · Durchschnitt 500 · Median 400 · kleinster 150 · größter 1.200\n\nAnteil: nach Betrag (Tsd. €) gewichtet 30,64 % · einfacher Durchschnitt 20,00 % · 6,00 % bis 48,00 %\n\n## Die zehn größten (100,00 % von Betrag (Tsd. €))\n\n| Posten | Betrag (Tsd. €) | Anteil |\n|---|---|---|\n| Personal | 1200 | 48 % |\n| IT | 450 | 18 % |\n| Marketing | 400 | 16 % |\n| Miete | 300 | 12 % |\n| Reisen | 150 | 6 % |\n\n## Posten (Betrag)\n\n| Posten | Summe |\n|---|---|\n| Personal und IT | 1650 |\n"
  const find = (teil, ort = "", body = text) => lib.belCheckCitation({ name: "planung.xlsx", ort, adresse: "", zitat: "", teil }, [{ name: "planung.xlsx", path: "/w/.opencode/files/planung.werte.c6f854a4.md", text: body }], [])
  for (const body of [text, text.split("\n").map((l, i) => (i + 1) + ": " + l).join("\n")]) {
    const z = find("Der Posten Personal hat mit 1.200 Tsd. € den höchsten Betrag", "via Analyse, Tabelle „Die zehn größten“", body)
    assert.deepEqual([z.stand, z.text], ["gelesen", "Personal – 1200 – 48 %"])
    assert.equal(z.line, 11)
    assert.equal(find("Die Summe beträgt 2.500 Tsd. €", "", body).text, undefined)
    assert.equal(find("Personal und IT kosten zusammen 1.650 Tsd. €", "", body).text, undefined)
  }
  for (const body of ["ok: 240 Zeilen ausgewertet\nErgebnis zum Lesen mit read: /w/.opencode/files/planung.werte.c6f854a4.md", "Blatt Kredite: 240 Zeilen"]) assert.equal(find("Gesamtes Volumen über 240 Zeilen", "", body).text, undefined)
  for (const body of ["Personal;1200;0,48", "('Personal', 1200, 0.48)", "0  Personal  1200  0.48", "Personal\t1200"]) assert.match(find("Personal kostet 1200", "", body).text, /Personal/)
  const said = plain(lib.belStatements("Alle drei Aussagen der Antwort stimmen mit Seite 2 des Berichts überein:\n\nDer Umsatz lag bei 4,35 Mio. Euro.")).map((x) => x.text)
  assert.deepEqual(said, ["Der Umsatz lag bei 4,35 Mio. Euro."])
})

test("Beta 319: the report as a source is never »not read«; a web page's place shows words, no Markdown", () => {
  const read = [{ name: "bericht.pdf", path: "/w/bericht.pdf", text: "Der Umsatz stieg." }]
  const stand = (name, ort = "") => lib.belCheckCitation({ name, ort, adresse: "", zitat: "", teil: "Alle Zahlen stimmen" }, read, read).stand
  for (const ort of ["", "Abschnitt »Geprüft«"]) assert.equal(stand("Prüfbericht 28.12.2026.md", ort), "offen")
  assert.equal(stand("bericht (geprüft).pdf"), "offen")
  assert.equal(stand("fremd.pdf"), "ungelesen")
  assert.equal(stand("Prüfbericht Revision.pdf"), "ungelesen")
  const url = "https://de.wikipedia.org/wiki/Donau", web = [{ name: "webfetch", path: "", query: url, text: "# Donau\n\nDie **Donau** ist mit 2857 km der zweitlängste [Fluss](https://de.wikipedia.org/wiki/Fluss_(Gew%C3%A4sser)) *Europas*.<sup>[[1]](#a)</sup>" }]
  assert.equal(lib.belCheckCitation({ name: "Donau", ort: "", adresse: url, zitat: "", teil: "Die Donau ist 2857 km lang" }, web, web).text.replace(/^# Donau\s*/, ""), "Die Donau ist mit 2857 km der zweitlängste Fluss Europas.")
})

test("Beta 319: a hint of the app named as a source is none", () => {
  const got = plain(lib.belStatements("Der Ordner Akten ist nicht mehr freigegeben [Quelle: Systemhinweis zu den Ordnerfreigaben]. Der Umsatz lag bei 4 Mio. Euro [Quelle: a.pdf, S. 1]."))
  assert.deepEqual(got.map((x) => [x.text, x.zitate.map((z) => z.name)]), [["Der Ordner Akten ist nicht mehr freigegeben.", []], ["Der Umsatz lag bei 4 Mio. Euro.", ["a.pdf"]]])
})

test("Beta 320: of a very long passage the stretch with the figure is shown, cut at words; a cut link leaves no rest", () => {
  const fill = "Der Fluss entspringt im Schwarzwald und durchquert zahlreiche Länder sowie Städte entlang seines Laufes, "
  const url = "https://de.wikipedia.org/wiki/Donau"
  const long = "Line 977: " + fill.repeat(3) + "[Quelltopf](https://x.at/q \"Quelltopf (Fluss)\") und **Mündung**, " + fill.repeat(2) + "die Donau ist mit einer Länge von 2857 km der zweitlängste Fluss Europas, " + fill.repeat(4)
  const web = [{ name: "webfetch", path: "", query: url, text: "# Donau\n\n" + long }]
  const got = lib.belCheckCitation({ name: "Donau", ort: "", adresse: url, zitat: "", teil: "Die Donau ist 2857 km lang" }, web, web).text
  assert.match(got, /^… \S.*2857 km der zweitlängste Fluss.* …$/)
  assert.ok(got.length <= 390 && !/\*\*|\]\(|Line 977/.test(got), got)
  // a long clause of a contract
  const clause = "Der Kreditnehmer verpflichtet sich, " + "soweit gesetzlich zulässig und wirtschaftlich zumutbar, ".repeat(9) + "eine Kündigungsfrist von 6 Monaten zum Quartalsende einzuhalten."
  const doc = [{ name: "v.docx", path: "/w/v.docx", text: "§ 6 Kündigung\n\n" + clause }]
  assert.match(lib.belCheckCitation({ name: "v.docx", ort: "§ 6", adresse: "", zitat: "", teil: "Die Kündigungsfrist beträgt 6 Monate zum Quartalsende" }, doc, doc).text, /^… .*6 Monaten zum Quartalsende einzuhalten\.$/)
})

test("Beta 322: a place holds the same figure or a rounded one, never the next (»2811« – »2810«, »6 Monate« – »5 Monate«)", () => {
  const place = (text, teil, adresse = "") => { const src = [{ name: adresse ? "webfetch" : "v.md", path: adresse ? "" : "/w/v.md", query: adresse, text }]
    return lib.belCheckCitation({ name: adresse ? "Donau" : "v.md", ort: "", adresse, zitat: "", teil }, src, src).text }
  const contract = "# Vertrag\n\nDie Kündigungsfrist beträgt 5 Monate zum Quartalsende.\n\nBei Verzug beträgt die Frist für die Kündigung 6 Monate."
  assert.equal(place(contract, "Die Kündigungsfrist beträgt 6 Monate"), "Bei Verzug beträgt die Frist für die Kündigung 6 Monate.")
  assert.equal(place("# Vertrag\n\nDie Kündigungsfrist beträgt 5 Monate zum Quartalsende.", "Die Kündigungsfrist beträgt 6 Monate"), undefined)
  assert.equal(place("Schritt 2.3: Der Markt prüft die Unterlagen.", "Unterlagen prüfen: 2 Tage"), undefined)
  assert.match(place("# Bericht\n\nDer Umsatz stieg auf 4.352.100 Euro.", "Der Umsatz lag bei 4,35 Mio. Euro"), /4\.352\.100/)
  const url = "https://de.wikipedia.org/wiki/Donau"
  assert.equal(place("# Donau\n\nAb hier hat die Donau eine Länge von gut 2810 Kilometern.", "Die Donau ist ohne Breg 2.811 km lang", url), undefined)
  // the quotation marks inside a name stay in pairs
  assert.equal(lib.belCitations("Die Donau ist 2.857 km lang [Quelle: Donau, Infobox „Länge“, https://de.wikipedia.org/wiki/Donau].").list[0].name, "Donau, Infobox „Länge“")
  assert.match(place("# Donau\n\nIn [Donaueschingen](https://de.wikipedia.org/wiki/Donaueschingen) fließen Brigach und Breg zusammen.", "Bei Donaueschingen fließen Brigach und Breg zusammen", url) || "", /^(In Donaueschingen|… )/)
})

test("Beta 321: escaped footnotes of a web page are gone from the place", () => {
  const url = "https://de.wikipedia.org/wiki/Donau", web = [{ name: "webfetch", path: "", query: url, text: "# Donau\n\nAb hier hat die Donau eine Länge von gut 2810 Kilometern.\\[7\\] Sie mündet ins Meer." }]
  assert.equal(lib.belCheckCitation({ name: "Donau", ort: "", adresse: url, zitat: "", teil: "Die Donau hat eine Länge von 2810 Kilometern" }, web, web).text, "Ab hier hat die Donau eine Länge von gut 2810 Kilometern. Sie mündet ins Meer.")
})
