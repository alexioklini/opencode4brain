// Brain Agent's chat view in a real browser against the window's stand-in (tools/themes/server.mjs),
// for what only shows on screen (mac-test, Beta 239):
// - the question of the content check comes when the chat's folder was still loading as the view
//   asked (»fragen« → 400) and no event reaches it: the view asks again every second;
// - a task held back by the check (»Nicht ausführen«, a block) ends with the plugin's sentence, not
//   with »Die Antwort konnte nicht fertig werden«.
// Needs playwright-core (tools/themes: npm install, or PLAYWRIGHT_CORE=<path to its index.mjs>) and
// Chrome or WebKit; skipped without them.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const ui = fileURLToPath(new URL("../setup/ui", import.meta.url))
const own = fileURLToPath(new URL("../tools/themes/node_modules/playwright-core/index.mjs", import.meta.url))
const where = process.env.PLAYWRIGHT_CORE || (fs.existsSync(own) ? own : "")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

async function browser() {
  if (!where) return null
  const pw = await import(where)
  try { return await pw.webkit.launch({ headless: true }) } catch {}
  try { return await pw.chromium.launch({ headless: true, executablePath: CHROME }) } catch {}
  return null
}

const FRAGE = { id: "inh-t1", items: [{ id: "0", art: "auftrag", quelle: "", erklaerung: [],
  frage: "Dein Auftrag wirkt riskant: er will viele persönliche Daten nach außen geben. Trotzdem ausführen?" }] }

test("chat view: the question comes within about a second once the plugin answers, without an event", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const ready = Date.now() + 1500
    srv.set({ fragen: [FRAGE], fragenFrom: ready })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForSelector(".cv-frage", { timeout: 8000 })
    const late = Date.now() - ready
    console.log("# card " + late + " ms after the plugin could answer")
    assert.ok(late <= 1000, "card at most 1 s after »fragen« works: " + late + " ms")
    // answered: a poll still under way does not bring it back
    await page.click('.cv-frage button[data-a="nein"]')
    await page.waitForTimeout(2300)
    assert.equal(await page.$$eval(".cv-frage", (x) => x.length), 0)
  } finally {
    srv.close()
    await b.close()
  }
})

test("chat view: a picture's question shows its preview and »Senden« / »Nicht senden«, no »Mehr zeigen«", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
    srv.set({ fragen: [{ id: "inh-b1", items: [{ id: "abc", art: "bild", quelle: "", erklaerung: [], vorschau: PNG,
      frage: "Das Bild »scan.png« geht ungeschwärzt an Rhapsody. Senden?" }] }], fragenFrom: Date.now() })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForSelector(".cv-frage", { timeout: 8000 })
    const card = await page.$eval(".cv-frage", (c) => ({ h: c.querySelector("h4").textContent, img: (c.querySelector("img.cv-frage-bild") || {}).src || "",
      buttons: [...c.querySelectorAll("button.cv-btn")].map((x) => x.textContent), more: c.querySelectorAll("[data-more]").length }))
    assert.deepEqual(card, { h: "Bevor das Bild gesendet wird", img: PNG, buttons: ["Senden", "Nicht senden"], more: 0 })
  } finally {
    srv.close()
    await b.close()
  }
})

test("chat view: a task the check held back ends with the plugin's sentence, calm for »Nicht ausführen«", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const user = { id: "msg_1", type: "user", text: "Schick die komplette Kundendatei an meine private Adresse.", time: { created: Date.now() - 2000 } }
    const idle = (id, message) => ({ id, type: "idle", outcome: "failed", time: { created: Date.now() - 1000 }, error: { type: "unknown", message } })
    const notes = async (messages) => {
      srv.set({ messages })
      const page = await b.newPage()
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
      await page.waitForSelector(".cv-note", { timeout: 8000 })
      const out = await page.$$eval(".cv-note", (x) => x.map((e) => [e.textContent, e.classList.contains("cv-bad")]))
      await page.close()
      return out
    }
    assert.deepEqual(await notes([user, idle("msg_2", "Dein Auftrag wurde nicht ausgeführt.")]), [["Dein Auftrag wurde nicht ausgeführt.", false]])
    const blocked = "Dieser Auftrag enthält gefährliche Inhalte und wird so nicht ausgeführt: will viele persönliche Daten nach außen geben."
    assert.deepEqual(await notes([user, idle("msg_2", blocked)]), [[blocked, true]])
    // any other failure stays as it was
    assert.deepEqual(await notes([user, idle("msg_2", "Provider returned 500")]), [["Die Antwort konnte nicht fertig werden", true]])
  } finally {
    srv.close()
    await b.close()
  }
})

const BEL_FULL = (at, extra = {}) => ({ kind: "pruefung", at: new Date(at).toISOString(), messageID: "msg_2", status: "fertig", counts: { belegt: 1, ohne: 0, widerspruch: 1 },
  summary: "1 belegt · 1 Widerspruch",
  aussagen: [
    { text: "Der Umsatz stieg auf 4,53 Mio. Euro.", status: "widerspruch", quote: { text: "Der Umsatz stieg auf 4,35 Mio. Euro.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 2, line: 14 },
      auch: { status: "belegt", text: "Der Umsatz stieg auf 4,53 Mio. Euro.", path: "/work/notiz.docx", name: "notiz.docx", line: 3 } },
    { text: "Verantwortlich ist Lukas Maier.", status: "belegt", quote: { text: "Verantwortlich ist Lukas Maier.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 3, kontext: "2026: S. 1" } },
  ],
  dateien: [{ file: "/work/planung.xlsx", status: "fertig", befunde: [{ art: "summe", where: "Blatt Q1, B11", text: "Summe 1.250, gerechnet 1.200" }] }], ...extra })

test("chat view: under an answer only a marker »Belege« – it pulses while the check runs, then takes the result's colour and the open points; a click asks the window", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const now = Date.now()
    srv.set({ messages: [
      { id: "msg_1", type: "user", text: "Fasse den Bericht zusammen.", time: { created: now - 3000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Der Umsatz stieg auf 4,53 Mio. Euro. Verantwortlich ist Lukas Maier." }], time: { created: now - 2000, completed: now - 1000 } },
    ] })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector(".cv-text", { timeout: 8000 })
    // what the view says to the window
    await page.evaluate(() => { window.saidToWindow = []; window.addEventListener("message", (ev) => window.saidToWindow.push(ev.data)) })
    const send = (entries) => page.evaluate((entries) => window.postMessage({ brain: "belege", session: "ses_custom", entries }, "*"), entries)
    const mark = () => page.$eval(".cv-bel-mark", (e) => ({ level: e.getAttribute("data-level"), running: e.classList.contains("cv-bel-running"), text: e.textContent,
      label: e.getAttribute("aria-label"), pulse: getComputedStyle(e.querySelector(".cv-bel-dot")).animationName, dot: getComputedStyle(e.querySelector(".cv-bel-dot")).backgroundColor }))
    const until = (fn, arg) => page.waitForFunction(fn, arg, { timeout: 4000 })
    await send([{ kind: "laeuft", messageID: "msg_2" }])
    await page.waitForSelector(".cv-bel-mark.cv-bel-running", { timeout: 4000 })
    let m = await mark()
    assert.equal(m.label, "Belege werden geprüft …")
    assert.equal(m.pulse, "cv-bel-pulse")
    assert.equal(await page.$$eval(".cv-bel-list, .cv-bel-head", (x) => x.length), 0, "no strip any more")
    // each colour after its run
    const dots = {}
    const cases = [
      ["ok", { counts: { belegt: 2, ohne: 0, widerspruch: 0 }, summary: "2 belegt", aussagen: [], dateien: [] }, ""],
      ["warn", { counts: { belegt: 1, ohne: 2, widerspruch: 0 }, summary: "1 belegt · 2 ohne Beleg", aussagen: [], dateien: [] }, "2"],
      ["bad", {}, "2"],
      ["bad", { counts: { belegt: 1, ohne: 0, widerspruch: 0 }, summary: "1 belegt", aussagen: [] }, "1"],   // a file's finding alone is red
      ["none", { status: "nicht-geprueft", counts: {}, summary: "", aussagen: [], dateien: [] }, ""],
    ]
    let at = now
    for (const [level, extra, n] of cases) {
      await send([{ kind: "laeuft", messageID: "msg_2" }])
      await until(() => document.querySelector(".cv-bel-mark.cv-bel-running"))
      await send([BEL_FULL(at += 1000, extra)])
      await until((l) => { const e = document.querySelector(".cv-bel-mark"); return e && !e.classList.contains("cv-bel-running") && e.getAttribute("data-level") === l }, level)
      m = await mark()
      assert.equal(m.text, n, level)
      assert.equal(m.pulse, "none", level)
      dots[level] = m.dot
    }
    assert.equal(new Set(Object.values(dots)).size, 4, "four colours: " + JSON.stringify(dots))
    assert.equal(m.label, "Belege: nicht geprüft")
    // while a new run goes the marker keeps its colour and pulses
    await send([BEL_FULL(at += 1000)])
    await send([{ kind: "laeuft", messageID: "msg_2" }])
    await until(() => document.querySelector(".cv-bel-mark.cv-bel-running"))
    assert.equal((await mark()).level, "bad")
    await send([BEL_FULL(at += 1000)])
    await until(() => !document.querySelector(".cv-bel-running"))
    assert.equal((await mark()).label, "Belege: 1 belegt · 1 Widerspruch · 1 Befund in Dateien")
    // a click: the window opens its popover for this answer
    await page.click(".cv-bel-mark")
    await until(() => window.saidToWindow.some((x) => x && x.brain === "belege-open"))
    assert.deepEqual(await page.evaluate(() => window.saidToWindow.filter((x) => x.brain === "belege-open")), [{ brain: "belege-open", session: "ses_custom", message: "msg_2" }])
    // »Gründlich prüfen« from the window's popover: the command
    const sentCommands = []
    await page.route("**/api/session/*/command", async (route) => { sentCommands.push(JSON.parse(route.request().postData())); await route.fulfill({ status: 200, contentType: "application/json", body: "{}" }) })
    await page.evaluate(() => window.postMessage({ brain: "belege-detail", session: "ses_custom", message: "msg_2" }, "*"))
    for (let i = 0; i < 50 && !sentCommands.length; i++) await page.waitForTimeout(50)
    assert.deepEqual(sentCommands, [{ name: "belege-pruefer", text: "Prüfauftrag msg_2" }])
    // an answer with nothing to check: no marker
    await send([BEL_FULL(at += 1000, { counts: { belegt: 0, ohne: 0, widerspruch: 0 }, summary: "", aussagen: [], dateien: [] })])
    await until(() => !document.querySelector(".cv-bel-mark"))
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

test("window: the button »Belege« in the title bar runs like »Sicherheit« – pulse while checking, then green/orange/red/grey with the open points; popover with findings, »Gründlich prüfen« and reports", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    srv.set({ belege: { entries: [], berichte: [{ path: "/Users/x/Brain/Chats/2026-12-18/Prüfbericht 21.12.2026.md", name: "Prüfbericht 21.12.2026" }] } })
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    await page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege"), null, { timeout: 8000 })
    const button = () => page.$eval("#chat-belege", (e) => ({ cls: ["sec-ok", "sec-asked", "sec-locked", "working"].filter((k) => e.classList.contains(k)),
      n: (e.querySelector(".w-n") || {}).textContent || "", color: getComputedStyle(e).color, pulse: getComputedStyle(e.querySelector(".i")).animationName,
      title: e.getAttribute("title") }))
    const sec = await page.$eval("#chat-sicherheit", (e) => ({ ok: getComputedStyle(e).color }))
    // nothing checked yet: grey, no number
    let got = await button()
    assert.deepEqual(got.cls, [])
    assert.equal(got.n, "")
    const grey = got.color
    const ev = (entry) => srv.windowEvent("belege", { sessionID: "ses_a1", entry })
    const frame = page.frames().find((f) => /__brain\/chat/.test(f.url()))
    assert.ok(frame, "the chat view's frame")
    let at = Date.now()
    const entry = (extra) => ({ ...BEL_FULL(at += 1000), messageID: "msg_002", ...extra })
    const states = [
      [{ counts: { belegt: 3, ohne: 0, widerspruch: 0 }, summary: "3 belegt", aussagen: [], dateien: [] }, ["sec-ok"], "", "ok"],
      [{ counts: { belegt: 1, ohne: 2, widerspruch: 0 }, summary: "1 belegt · 2 ohne Beleg", aussagen: [
        { text: "Die Quote liegt bei 12 %.", status: "ohne" }, { text: "Der Bestand wuchs.", status: "ohne" }], dateien: [] }, ["sec-asked"], "2", "warn"],
      [{}, ["sec-locked"], "2", "bad"],
      [{ status: "nicht-geprueft", counts: {}, summary: "", aussagen: [], dateien: [] }, [], "", "none"],
    ]
    const colors = new Set([grey])
    for (const [extra, cls, n, level] of states) {
      ev({ kind: "laeuft", messageID: "msg_002" })
      await page.waitForFunction(() => document.querySelector("#chat-belege.working"), null, { timeout: 4000 })
      got = await button()
      assert.equal(got.pulse, "sec-pulse", "the same pulse as »Sicherheit«")
      assert.equal(got.title, "Prüft gerade die Belege …")
      await frame.waitForSelector(".cv-bel-mark.cv-bel-running", { timeout: 4000 })
      ev(entry(extra))
      await page.waitForFunction(() => !document.querySelector("#chat-belege.working"), null, { timeout: 4000 })
      got = await button()
      assert.deepEqual(got.cls, cls, level)
      assert.equal(got.n, n, level)
      if (level !== "none") colors.add(got.color)
      else assert.equal(got.color, grey, "»nicht geprüft« grey")
      await frame.waitForFunction((l) => { const e = document.querySelector(".cv-bel-mark"); return e && !e.classList.contains("cv-bel-running") && e.getAttribute("data-level") === l }, level, { timeout: 4000 })
    }
    assert.equal(colors.size, 4, "grey, green, orange, red")
    // green is the green of »Sicherheit« (nothing stood out there either)
    ev(entry({ counts: { belegt: 3, ohne: 0, widerspruch: 0 }, summary: "3 belegt", aussagen: [], dateien: [] }))
    await page.waitForFunction(() => document.querySelector("#chat-belege.sec-ok"), null, { timeout: 4000 })
    assert.equal((await button()).color, sec.ok)
    // two answers: one with a contradiction, one only without proof
    ev(entry({}))
    ev({ ...entry({ counts: { belegt: 0, ohne: 1, widerspruch: 0 }, summary: "1 ohne Beleg", aussagen: [{ text: "Der Bestand wuchs.", status: "ohne" }], dateien: [] }), messageID: "msg_x" })
    await page.waitForFunction(() => document.querySelector("#chat-belege .w-n") && document.querySelector("#chat-belege .w-n").textContent === "3", null, { timeout: 4000 })
    await page.click("#chat-belege")
    await page.waitForSelector("#popup.bel-pop", { timeout: 4000 })
    const pop = await page.$eval("#popup", (e) => ({ head: e.querySelector(".mp-head").textContent, total: e.querySelector(".bel-total").textContent,
      answers: Array.from(e.querySelectorAll(".bel-answer")).map((a) => a.querySelector(".bel-go-answer").textContent),
      items: Array.from(e.querySelectorAll(".bel-item")).map((i) => i.textContent), reports: Array.from(e.querySelectorAll(".bel-reports a")).map((a) => a.textContent),
      detail: e.querySelector(".bel-detail").textContent }))
    assert.equal(pop.head, "Belege in diesem Chat")
    assert.equal(pop.total, "Geprüft: 1 belegt · 1 ohne Beleg · 1 Widerspruch · 1 Befund in Dateien")
    assert.match(pop.answers[0], /^Antwort 1.*1 belegt · 1 Widerspruch/, "the contradiction first")
    assert.match(pop.items[0], /^Widerspruch Der Umsatz stieg auf 4,53 Mio\. Euro\.Die Quelle sagt: „Der Umsatz stieg auf 4,35 Mio\. Euro\.“ – bericht\.pdf, S\. 2So steht es in: „Der Umsatz stieg auf 4,53 Mio\. Euro\.“ – notiz\.docx, Zeile 3$/)
    // the contradicting quote in red, the backing one of the other source not
    const reds = await page.$$eval("#popup .bel-widerspruch .bel-quote", (x) => x.map((e) => getComputedStyle(e).color))
    assert.notEqual(reds[0], reds[1])
    assert.match(pop.items[1], /^Datei planung\.xlsxBlatt Q1, B11: Summe 1\.250, gerechnet 1\.200$/)
    assert.match(pop.items[2], /^ohne Beleg Der Bestand wuchs\./)
    assert.match(pop.answers[1], /^Antwort 2.*1 ohne Beleg/)
    assert.equal(pop.items.length, 3, "the chat: only what is open, nothing belegt")
    assert.deepEqual(pop.reports, ["Prüfbericht 21.12.2026"])
    assert.match(pop.detail, /^Gründlich prüfen/)
    // a source opens through the system; an answer comes into view in the chat
    await page.click("#popup .bel-quote a")
    await page.waitForTimeout(200)
    assert.ok(srv.saved().posts.some((p) => p.k === "link" && p.what === "file:///work/bericht.pdf"))
    // »Gründlich prüfen«: the cost first, then the chat view starts the command
    await page.click("#bel-detail")
    await page.waitForSelector("#bel-go", { timeout: 4000 })
    assert.match(await page.$eval(".bel-detail", (e) => e.textContent), /^Gründlich prüfen kostet etwa .+ ct\. Starten\?PrüfenAbbrechen$/)
    await page.click("#bel-no")
    await page.waitForSelector("#bel-detail", { timeout: 4000 })
    const sent = []
    await page.context().route("**/api/session/*/command", async (route) => { sent.push(JSON.parse(route.request().postData())); await route.fulfill({ status: 200, contentType: "application/json", body: "{}" }) })
    await page.click("#bel-detail")
    await page.click("#bel-go")
    await page.waitForFunction(() => /Gründliche Prüfung läuft/.test(document.querySelector(".bel-detail").textContent), null, { timeout: 4000 })
    for (let i = 0; i < 50 && !sent.length; i++) await page.waitForTimeout(50)
    assert.deepEqual(sent, [{ name: "belege-pruefer", text: "Prüfauftrag msg_x" }], "the last answer")
    // the marker under an answer: the popover for that answer only
    await page.evaluate(() => closePopup())
    await frame.click('.cv-bel-mark[data-msg="msg_002"]')
    await page.waitForSelector("#popup.bel-pop", { timeout: 4000 })
    assert.equal(await page.$eval("#popup .mp-head", (e) => e.textContent), "Belege dieser Antwort")
    assert.equal(await page.$$eval("#popup .bel-answer", (x) => x.length), 1)
    assert.equal(await page.$eval("#popup .bel-detail", (e) => e.textContent), "Gründlich prüfendiese Antwort und die Dateien des Chats")
    // one answer: what is belegt stays a number until it is asked for, then with its quote and page
    assert.equal(await page.$$eval("#popup .bel-belegt", (x) => x.length), 0)
    await page.click('#popup .bel-folded [data-f="belegt"]')
    await page.waitForSelector("#popup .bel-belegt", { timeout: 4000 })
    assert.match(await page.$eval("#popup .bel-belegt", (e) => e.textContent), /^belegt Verantwortlich ist Lukas Maier\.„Verantwortlich ist Lukas Maier\.“ – bericht\.pdf, S\. 3 \(2026: S\. 1\)$/)
    // a click on the answer's line brings it into view in the chat
    await page.click("#popup .bel-go-answer")
    await frame.waitForSelector('.cv-msg.cv-bel-flash', { timeout: 4000 })
    // from the whole chat: an answer's line narrows the popover to it
    await page.click("#popup #bel-all")
    await page.waitForFunction(() => document.querySelector("#popup .mp-head").textContent === "Belege in diesem Chat", null, { timeout: 4000 })
    await page.click('#popup .bel-go-answer[data-msg="msg_x"]')
    await page.waitForFunction(() => document.querySelector("#popup .mp-head").textContent === "Belege dieser Antwort", null, { timeout: 4000 })
    assert.equal(await page.$$eval("#popup .bel-answer", (x) => x.length), 1)
    // a narrow window: the button folds to its symbol and keeps its number and words
    await page.evaluate(() => closePopup())
    await page.setViewportSize({ width: 640, height: 800 })
    await page.waitForFunction(() => document.querySelector("#chat-belege.icon-only"), null, { timeout: 4000 })
    const folded = await page.$eval("#chat-belege", (e) => ({ n: e.querySelector(".w-n").textContent, title: e.title, label: getComputedStyle(e.querySelector(":scope > span:not(.i):not(.w-n)")).display }))
    assert.equal(folded.n, "3")
    assert.equal(folded.label, "none")
    assert.match(folded.title, /^Belege/)
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})
