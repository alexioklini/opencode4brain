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
    // Enter must not send an unmasked picture: marked and focused is the safe answer (win-test, Beta 295)
    assert.equal(await page.textContent(".cv-frage .cv-primary"), "Nicht senden")
    assert.equal(await page.evaluate(() => document.activeElement.getAttribute("data-a")), "nein")
    // two pictures on one card: the same (acceptance of Beta 297)
    srv.set({ fragen: [{ id: "inh-b2", items: ["x", "y"].map((id) => ({ id, art: "bild", quelle: "", erklaerung: [], vorschau: PNG, frage: `Das Bild »${id}.png« geht ungeschwärzt an Rhapsody. Senden?` })) }], fragenFrom: Date.now() })
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForSelector('.cv-frage[data-frage="inh-b2"]', { timeout: 8000 })
    assert.equal(await page.evaluate(() => document.activeElement.getAttribute("data-i") + document.activeElement.getAttribute("data-a")), "xnein")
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
    // a link inside an underlined sentence opens its file, not »Belege« (mac-test, Beta 291)
    await page.evaluate(() => { const u = document.querySelector(".cv-bel-u"), l = document.createElement("a"); l.id = "probe"; l.setAttribute("data-href", "/Users/x/a.pptx"); l.textContent = "a.pptx"; u.appendChild(l); l.click(); l.remove() })
    await until(() => window.saidToWindow.some((x) => x && x.brain === "link"))
    assert.deepEqual(await page.evaluate(() => [window.saidToWindow.filter((x) => x.brain === "link").map((x) => x.url), window.saidToWindow.some((x) => x.brain === "belege-open")]), [["file:///Users/x/a.pptx"], false])
    // »In diesem Chat prüfen« off: the underlines go though there are findings, the marker stays; on: back
    const lines = () => page.$$eval(".cv-bel-u", (x) => x.length)
    const shown = await lines()
    assert.ok(shown > 0)
    const turn = (on) => page.evaluate((on) => window.postMessage({ brain: "belege", session: "ses_custom", entries: [], on }, "*"), on)
    await turn(false)
    await until(() => !document.querySelector(".cv-bel-u"))
    assert.equal((await mark()).level, "bad")
    assert.match(await page.textContent(".cv-text"), /4,53 Mio\. Euro/)
    await turn(true)
    await until((n) => document.querySelectorAll(".cv-bel-u").length === n, shown)
    // a check that runs and ends without a new result (Beta 287: »wird geprüft« stayed): as it was before
    await send([{ kind: "laeuft", messageID: "msg_2" }])
    await until(() => document.querySelector(".cv-bel-mark.cv-bel-running"))
    await send([{ kind: "aus", messageID: "msg_2" }])
    await until((n) => !document.querySelector(".cv-bel-running") && document.querySelectorAll(".cv-bel-u").length === n, shown)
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

// ---------- feat/belege-gross: underlines, tooltip, filters, many findings, the two fixes ----------

const UNDER_TEXT = "Der Umsatz stieg auf **4,53 Mio. Euro**. Der Zins lag bei 20 %.\n\n- Verantwortlich ist Hans Peter Wimmer.\n\nDie Lage ist insgesamt stabil."
const UNDER = (at, extra = {}) => ({ kind: "pruefung", at: new Date(at).toISOString(), messageID: "msg_2", status: "fertig", counts: { belegt: 1, ohne: 2, widerspruch: 1, offen: 1 },
  summary: "1 belegt · 2 ohne Beleg · 1 Widerspruch · 1 nicht geprüft", geprueft: 4, gesamt: 5,
  aussagen: [
    { id: "s0", text: "Der Umsatz stieg auf 4,53 Mio. Euro.", status: "widerspruch", quote: { text: "Der Umsatz stieg auf 4,35 Mio. Euro.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 2 } },
    { id: "s1", text: "Der Zins lag bei 20 %.", status: "ohne" },
    { id: "s2", text: "Verantwortlich ist Hans Peter Wimmer.", status: "belegt", quote: { text: "Verantwortlich ist Hans Peter Wimmer.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 3 } },
    { id: "s9", text: "Dieser Satz steht so nicht in der Antwort.", status: "ohne" },
    { id: "s3", text: "Die Lage ist insgesamt stabil.", status: "offen" },
  ], dateien: [], ...extra })

test("chat view: checked sentences underlined (red wavy, orange dotted, faint belegt), tooltip on hover and focus, a click opens the popover there; text and copy unchanged, kept on redraw", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const now = Date.now()
    srv.set({ messages: [
      { id: "msg_1", type: "user", text: "Fasse den Bericht zusammen.", time: { created: now - 3000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: UNDER_TEXT }], time: { created: now - 2000, completed: now - 1000 } },
    ] })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector(".cv-text", { timeout: 8000 })
    await page.evaluate(() => { window.saidToWindow = []; window.addEventListener("message", (ev) => window.saidToWindow.push(ev.data)) })
    const before = await page.$eval('.cv-msg[data-id="msg_2"] .cv-text', (e) => ({ text: e.textContent, html: e.innerHTML.replace(/<span class="cv-bel-u[^>]*>|<\/span>/g, "") }))
    await page.evaluate((e) => window.postMessage({ brain: "belege", session: "ses_custom", entries: [e] }, "*"), UNDER(now))
    await page.waitForSelector(".cv-bel-u", { timeout: 4000 })
    const marks = await page.$$eval(".cv-bel-u", (x) => x.map((e) => ({ n: e.getAttribute("data-n"), status: e.getAttribute("data-status"), text: e.textContent,
      style: getComputedStyle(e).textDecorationStyle, line: getComputedStyle(e).textDecorationLine, tab: e.tabIndex })))
    const byN = {}
    for (const m of marks) (byN[m.n] = byN[m.n] || []).push(m)
    assert.deepEqual(Object.keys(byN).sort(), ["0", "1", "2"], "found: the three sentences; not the missing one, not the unchecked one")
    assert.equal(byN["0"].map((m) => m.text).join(""), "Der Umsatz stieg auf 4,53 Mio. Euro.", "across the bold part")
    assert.ok(byN["0"].length >= 2)
    assert.equal(byN["0"][0].style, "wavy")
    assert.equal(byN["1"][0].style, "dotted")
    assert.equal(byN["2"][0].status, "belegt")
    assert.equal(byN["0"][0].tab, 0, "a problem can be reached by keyboard")
    assert.equal(byN["2"][0].tab, -1)
    // text and copy unchanged
    const after = await page.$eval('.cv-msg[data-id="msg_2"] .cv-text', (e) => e.textContent)
    assert.equal(after, before.text)
    const copied = await page.evaluate(() => { const r = document.createRange(); r.selectNodeContents(document.querySelector('.cv-msg[data-id="msg_2"] .cv-text')); const s = getSelection(); s.removeAllRanges(); s.addRange(r); const t = s.toString(); s.removeAllRanges(); return t })
    assert.match(copied, /Der Umsatz stieg auf 4,53 Mio\. Euro\. Der Zins lag bei 20 %\./)
    // hover: the tooltip with status, quote and source
    await page.hover('.cv-bel-u[data-n="0"]')
    await page.waitForSelector(".cv-bel-tip:not([hidden])", { timeout: 4000 })
    const tip = await page.$eval(".cv-bel-tip", (e) => e.textContent)
    assert.match(tip, /^WiderspruchDie Quelle sagt: „Der Umsatz stieg auf 4,35 Mio\. Euro\.“bericht\.pdf, S\. 2Klicken für alle Belege$/)
    // focus: the same
    await page.mouse.move(0, 0)
    await page.focus('.cv-bel-u[data-n="1"]')
    await page.waitForFunction(() => /ohne Beleg/.test(document.querySelector(".cv-bel-tip").textContent) && !document.querySelector(".cv-bel-tip").hidden, null, { timeout: 4000 })
    // a click: the popover at that claim
    await page.click('.cv-bel-u[data-n="1"]')
    await page.waitForFunction(() => window.saidToWindow.some((x) => x && x.brain === "belege-open" && x.claim === 1), null, { timeout: 4000 })
    // drawn again (a newer check, the answer redrawn): the marks are back
    await page.evaluate((e) => window.postMessage({ brain: "belege", session: "ses_custom", entries: [e] }, "*"), UNDER(now + 1000, { aussagen: UNDER(now).aussagen.map((a, i) => i === 1 ? { ...a, status: "belegt" } : a) }))
    await page.waitForFunction(() => document.querySelector('.cv-bel-u[data-n="1"]') && document.querySelector('.cv-bel-u[data-n="1"]').getAttribute("data-status") === "belegt", null, { timeout: 4000 })
    // from the popover: the sentence comes into view, marked for a moment
    await page.evaluate(() => window.postMessage({ brain: "belege-show", session: "ses_custom", message: "msg_2", claim: 0 }, "*"))
    await page.waitForSelector('.cv-bel-u[data-n="0"].cv-bel-u-flash', { timeout: 4000 })
    // »Alle prüfen« from the popover: the plugin's method »belege«; no answer: the window hears it
    const calls = []
    await page.route("**/rpc/**", async (route) => { calls.push(route.request().url()); await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ output: { ok: false } }) }) })
    await page.evaluate(() => window.postMessage({ brain: "belege-alle", session: "ses_custom", message: "msg_2" }, "*"))
    await page.waitForFunction(() => window.saidToWindow.some((x) => x && x.brain === "belege-alle-failed"), null, { timeout: 4000 })
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

// a check with many findings: n claims, every 25th a contradiction, every 5th without proof, the
// last ones not checked
function MANY(n, at) {
  const aussagen = Array.from({ length: n }, (_, i) => {
    const status = i >= n - 20 ? "offen" : i % 25 === 0 ? "widerspruch" : i % 5 === 0 ? "ohne" : "belegt"
    const src = i % 2 ? "bericht.pdf" : "notiz.docx"
    return { id: "s" + i, text: `Position ${i + 1} beträgt ${1000 + i} Euro.`, status, ...(status === "offen" || status === "ohne" ? {} : { quote: { text: `Position ${i + 1}: ${1000 + i} Euro`, path: "/work/" + src, name: src, page: 1 + (i % 7) } }) }
  })
  aussagen.push({ id: "d0s0", text: "Im Bericht steht 4,53 Mio. Euro.", status: "widerspruch", datei: "/work/out/Bericht.docx", stelle: "Abschnitt »Ergebnis«", quote: { text: "4,35 Mio. Euro", path: "/work/bericht.pdf", name: "bericht.pdf", page: 2 } })
  const counts = { belegt: 0, ohne: 0, widerspruch: 0, offen: 0 }
  for (const a of aussagen) counts[a.status]++
  return { kind: "pruefung", at: new Date(at).toISOString(), messageID: "msg_002", status: "fertig", counts, summary: "", aussagen, dateien: [], geprueft: aussagen.length - counts.offen, gesamt: aussagen.length }
}

test("window: popover with many findings – chips, problems open, belegt folded, grouped by source, »N von M« with »Alle prüfen«, 500 findings fast, export link; the dot beside »Antwort 1« is a dot; the button shows orange plainly", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    srv.set({ belege: { entries: [MANY(160, Date.now())], berichte: [] } })
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    await page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege.sec-locked"), null, { timeout: 8000 })
    await page.click("#chat-belege")
    await page.waitForSelector("#popup.bel-pop", { timeout: 4000 })
    const pop = () => page.$eval("#popup", (e) => ({
      chips: Array.from(e.querySelectorAll(".bel-chip")).map((c) => c.textContent + (c.getAttribute("aria-pressed") === "true" ? "*" : "")),
      statuses: [...new Set(Array.from(e.querySelectorAll(".bel-item")).map((i) => i.className.replace("bel-item bel-", "")))],
      items: e.querySelectorAll(".bel-item").length, groups: Array.from(e.querySelectorAll(".bel-group-head")).map((g) => g.textContent),
      cover: (e.querySelector(".bel-cover") || {}).textContent || "", folded: (e.querySelector(".bel-folded") || {}).textContent || "", more: (e.querySelector("#bel-more") || {}).textContent || "" }))
    let p = await pop()
    assert.deepEqual(p.chips, ["7 Widersprüche", "22 ohne Beleg", "112 belegt", "20 nicht geprüft"])
    assert.deepEqual(p.statuses, ["widerspruch", "ohne"], "the problems open, nothing belegt")
    assert.equal(p.items, 29)
    assert.ok(p.groups.includes("In Bericht.docx"), "a written file's claim under that file")
    assert.ok(p.groups.includes("Quelle: bericht.pdf") && p.groups.includes("Quelle: notiz.docx") && p.groups.includes("Ohne Quelle"))
    assert.equal(p.cover, "141 von 161 Aussagen geprüftAlle prüfen")
    assert.equal(p.folded, "112 belegt anzeigen20 nicht geprüft anzeigen")
    assert.match(await page.$eval('#popup .bel-group .bel-widerspruch[data-n="0"] .bel-quote', (e) => e.textContent), /^Die Quelle sagt: „Position 1: 1000 Euro“ – notiz\.docx, S\. 1$/)
    // the dot beside »Antwort 1 · …« is a dot, not a bar
    const dot = await page.$eval("#popup .bel-go-answer .bel-dot", (e) => { const r = e.getBoundingClientRect(); return [Math.round(r.width), Math.round(r.height)] })
    assert.deepEqual(dot, [8, 8])
    // a chip: only that kind; again: back to the problems
    await page.click('#popup .bel-chip[data-f="belegt"]')
    await page.waitForFunction(() => document.querySelector('#popup .bel-chip[data-f="belegt"][aria-pressed="true"]'), null, { timeout: 4000 })
    p = await pop()
    assert.deepEqual(p.statuses, ["belegt"])
    assert.equal(p.items, 60, "at most 60 drawn")
    assert.equal(p.more, "Weitere anzeigen (52)")
    await page.click("#bel-more")
    await page.waitForFunction(() => document.querySelectorAll("#popup .bel-item").length === 112, null, { timeout: 4000 })
    await page.click('#popup .bel-chip[data-f="belegt"]')
    await page.waitForFunction(() => !document.querySelector('#popup .bel-chip[aria-pressed="true"]'), null, { timeout: 4000 })
    // a finding: its sentence in the chat (the window tells the chat view)
    const frame = page.frames().find((f) => /__brain\/chat/.test(f.url()))
    await frame.evaluate(() => { window.saidFromWindow = []; window.addEventListener("message", (ev) => window.saidFromWindow.push(ev.data)) })
    await page.click('#popup .bel-claim[data-n="5"]')
    await frame.waitForFunction(() => window.saidFromWindow.some((x) => x && x.brain === "belege-show" && x.claim === 5), null, { timeout: 4000 })
    // »Alle prüfen«: »wird geprüft …«, the chat view asks the plugin; the newer entry ends it
    await page.click("#popup .bel-alle")
    await page.waitForSelector("#popup .bel-alle-run", { timeout: 4000 })
    assert.equal(await page.$eval("#popup .bel-cover", (e) => e.textContent), "141 von 161 Aussagen geprüftwird geprüft …")
    await frame.waitForFunction(() => window.saidFromWindow.some((x) => x && x.brain === "belege-alle" && x.message === "msg_002"), null, { timeout: 4000 })
    const done = MANY(160, Date.now() + 5000)
    done.aussagen = done.aussagen.map((a) => a.status === "offen" ? { ...a, status: "belegt" } : a)
    done.counts = { belegt: 132, ohne: 22, widerspruch: 7 }; done.geprueft = 161; done.alle = true
    srv.windowEvent("belege", { sessionID: "ses_a1", entry: done })
    await page.waitForFunction(() => !document.querySelector("#popup .bel-cover"), null, { timeout: 4000 })
    // »Als Tabelle speichern«: the link to the file
    await page.route("**/api/belege/export", (route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ path: "/Users/x/Brain/Chats/2026-12-18/Belege Kreditportfolio 2026-12-21.xlsx", name: "Belege Kreditportfolio 2026-12-21.xlsx" }) }))
    await page.click("#bel-export")
    await page.waitForSelector("#popup .bel-export a.bel-file", { timeout: 4000 })
    assert.equal(await page.$eval("#popup .bel-export a", (e) => e.textContent), "Belege Kreditportfolio 2026-12-21.xlsx")
    // in sight without scrolling: it comes below the button (win-test, Beta 307)
    await page.waitForFunction(() => { const a = document.querySelector("#popup .bel-export a").getBoundingClientRect(), p = document.querySelector("#popup").getBoundingClientRect(); return a.bottom <= p.bottom + 1 && a.top >= p.top }, null, { timeout: 4000 })
    // 500 findings: drawn fast, at most 60 at a time
    srv.windowEvent("belege", { sessionID: "ses_a1", entry: MANY(500, Date.now() + 9000) })
    await page.waitForFunction(() => /500 von|481 von/.test((document.querySelector("#popup .bel-cover") || {}).textContent || ""), null, { timeout: 4000 })
    const ms = await page.evaluate(() => { const t = performance.now(); belState.pop.filter = "belegt"; belPopDraw(true); return performance.now() - t })
    assert.ok(ms < 150, "drawn in " + ms + " ms")
    assert.equal(await page.$$eval("#popup .bel-item", (x) => x.length), 60)
    // the button: orange with its frame, like the red one
    await page.evaluate(() => closePopup())
    srv.windowEvent("belege", { sessionID: "ses_a1", entry: { ...MANY(10, Date.now() + 20000), aussagen: [{ text: "x", status: "ohne" }], counts: { belegt: 0, ohne: 1, widerspruch: 0 } } })
    await page.waitForFunction(() => document.querySelector("#chat-belege.sec-asked"), null, { timeout: 4000 })
    const look = await page.$eval("#chat-belege", (e) => { const c = getComputedStyle(e); return { border: c.borderColor, bg: c.backgroundColor, color: c.color } })
    assert.equal(look.border, look.color, "the frame in the colour of the text")
    assert.notEqual(look.bg, "rgb(255, 255, 255)")
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

// ---------- »In diesem Chat prüfen« (2026-12-22) ----------

test("window: a chat switched off – grey button, still the popover; switching on stores it and asks the plugin to catch up", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    srv.set({ belege: { entries: [], berichte: [] }, belegeSchalter: { vorgabe: "recherche", on: false, eigen: true } })
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    const posted = () => srv.saved().posts.filter((x) => x.k === "belege/schalter").map((x) => x.body)
    const rpcs = () => srv.rpcs().filter((x) => x.k.endsWith("/belegeNachholen")).map((x) => JSON.parse(x.body).input)
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    try {
      await page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege.bel-off"), null, { timeout: 8000 })
    } catch (e) {
      throw new Error(e.message + " " + JSON.stringify(await page.evaluate(() => ({ cls: (document.querySelector("#chat-belege") || {}).className, on: belState.on, ready: state.frame && state.frame.ready, view: state.view }))))
    }
    assert.equal(await page.$eval("#chat-belege", (e) => e.title || e.getAttribute("aria-label")), "Belege – aus in diesem Chat")
    // the click opens the popover as always; the switch at its top is off
    await page.click("#chat-belege")
    await page.waitForSelector("#popup.bel-pop #bel-chat-on", { timeout: 4000 })
    assert.equal(await page.$eval("#bel-chat-on", (e) => e.checked), false)
    assert.match(await page.$eval("#popup .bel-switch", (e) => e.textContent), /In diesem Chat prüfen/)
    assert.equal(posted().length, 0, "opening switches nothing")
    await page.click("#bel-chat-on")
    await page.waitForFunction(() => !document.querySelector("#chat-belege.bel-off"), null, { timeout: 4000 })
    for (let i = 0; i < 60 && !rpcs().length; i++) await page.waitForTimeout(50)
    assert.deepEqual(posted(), [{ id: "ses_a1", on: true }])
    assert.deepEqual(rpcs(), [{ sessionID: "ses_a1" }], "the plugin catches up")
    // off again: stored, no catching up
    await page.click("#bel-chat-on")
    await page.waitForFunction(() => document.querySelector("#chat-belege.bel-off"), null, { timeout: 4000 })
    assert.deepEqual(posted()[1], { id: "ses_a1", on: false })
    await page.waitForTimeout(300)
    assert.equal(rpcs().length, 1)
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

test("chat view: an answer not checked has »Belege prüfen« (the plugin checks that round) and »Gründlich prüfen« (to the window)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const now = Date.now()
    srv.set({ messages: [
      { id: "msg_1", type: "user", text: "Fasse den Bericht zusammen.", time: { created: now - 3000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Der Umsatz stieg auf 4,53 Mio. Euro." }], time: { created: now - 2000, completed: now - 1000 } },
    ] })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector(".cv-bel-acts", { state: "attached", timeout: 8000 })
    await page.evaluate(() => { window.saidToWindow = []; window.addEventListener("message", (ev) => window.saidToWindow.push(ev.data)) })
    assert.deepEqual(await page.$$eval(".cv-bel-act", (l) => l.map((e) => e.textContent)), ["Belege prüfen", "Gründlich prüfen"])
    await page.hover(".cv-msg:not(.cv-user)")
    await page.click('.cv-bel-act[data-bel-act="gruendlich"]')
    await page.waitForFunction(() => window.saidToWindow.some((x) => x && x.brain === "belege-gruendlich"), null, { timeout: 4000 })
    const said = await page.evaluate(() => window.saidToWindow.find((x) => x.brain === "belege-gruendlich"))
    assert.equal(said.message, "msg_2")
    assert.equal(said.session, "ses_custom")
    assert.ok(said.umfang > 10)
    await page.hover(".cv-msg:not(.cv-user)")
    await page.click('.cv-bel-act[data-bel-act="pruefen"]')
    for (let i = 0; i < 60 && !srv.rpcs().some((x) => x.k.endsWith("/belegeNachholen")); i++) await page.waitForTimeout(50)
    const call = srv.rpcs().find((x) => x.k.endsWith("/belegeNachholen"))
    assert.deepEqual(JSON.parse(call.body).input, { sessionID: "ses_custom", messageID: "msg_2" })
    // an answer with a check: the marker instead of the buttons
    await page.evaluate(() => window.postMessage({ brain: "belege", session: "ses_custom", entries: [{ kind: "pruefung", messageID: "msg_2", status: "fertig", counts: { belegt: 1, ohne: 0, widerspruch: 0 }, aussagen: [] }] }, "*"))
    await page.waitForSelector(".cv-bel-mark", { timeout: 4000 })
    assert.equal(await page.$$eval(".cv-bel-act", (l) => l.length), 0)
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

// ---------- »Korrigieren lassen« (2026-12-21) ----------

test("window: »Korrigieren lassen« shows only with a Widerspruch or ohne Beleg in the last answer; a click sends one message into the chat", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    srv.set({ belege: { entries: [], berichte: [] } })
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    await page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege"), null, { timeout: 8000 })
    const ev = (entry) => srv.windowEvent("belege", { sessionID: "ses_a1", entry })
    let at = Date.now()
    // the last answer all belegt (an earlier one had a finding): no button
    ev({ ...BEL_FULL(at += 1000), messageID: "msg_1" })
    ev({ ...BEL_FULL(at += 1000), messageID: "msg_2", counts: { belegt: 1, ohne: 0, widerspruch: 0 }, summary: "1 belegt",
      aussagen: [BEL_FULL(0).aussagen[1]], dateien: [] })
    await page.waitForFunction(() => belLatest("ses_a1").length === 2, null, { timeout: 4000 })
    await page.click("#chat-belege")
    await page.waitForSelector("#popup.bel-pop", { timeout: 4000 })
    assert.equal(await page.$$eval("#popup #bel-fix", (x) => x.length), 0, "no findings in the last answer: no button")
    await page.evaluate(() => closePopup())
    // a newer check of the last answer with a contradiction and a sentence without proof in a written file
    ev({ ...BEL_FULL(at += 1000), messageID: "msg_2", counts: { belegt: 1, ohne: 1, widerspruch: 1 }, summary: "1 belegt · 1 ohne Beleg · 1 Widerspruch",
      aussagen: [...BEL_FULL(0).aussagen, { text: "Der Bestand wuchs um 12 %.", status: "ohne", datei: "/work/Bericht.docx", stelle: "Absatz 3" }] })
    await page.waitForFunction(() => belLatest("ses_a1")[1].counts.ohne === 1, null, { timeout: 4000 })
    await page.click("#chat-belege")
    await page.waitForSelector("#popup #bel-fix", { timeout: 4000 })
    assert.equal(await page.$eval("#popup .bel-fix", (e) => e.textContent), "Korrigieren lassenWidersprüche und Aussagen ohne Beleg")
    const sent = []
    await page.context().route("**/api/session/*/prompt", async (route) => { const body = JSON.parse(route.request().postData()); sent.push({ url: route.request().url(), body }); await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ id: "msg_" + (3 + sent.length), payload: { text: body.text } }) }) })
    await page.click("#bel-fix")
    await page.waitForSelector("#bel-fix-go", { timeout: 4000 })
    const ask = await page.$eval("#popup .bel-fix-ask", (e) => ({ text: e.textContent, checked: e.querySelector("input:checked").value }))
    assert.match(ask.text, /Letzte Antwort und ihre Dateien.*Alle Dateien des Chats/)
    assert.equal(ask.checked, "antwort", "the last answer by default")
    assert.doesNotMatch(ask.text, /Clef|Router|RPC/)
    await page.click("#bel-fix-go")
    await page.waitForFunction(() => /Korrektur angefordert/.test(document.querySelector("#popup .bel-fix").textContent), null, { timeout: 4000 })
    for (let i = 0; i < 50 && !sent.length; i++) await page.waitForTimeout(50)
    await page.waitForTimeout(300)
    assert.equal(sent.length, 1, "one message")
    assert.match(sent[0].url, /\/api\/session\/ses_a1\/prompt$/)
    assert.deepEqual(Object.keys(sent[0].body), ["text"])
    const text = sent[0].body.text
    assert.match(text, /Widerspruch: »Der Umsatz stieg auf 4,53 Mio\. Euro\.«/)
    assert.match(text, /Die Quelle sagt: »Der Umsatz stieg auf 4,35 Mio\. Euro\.« \(\/work\/bericht\.pdf, S\. 2\)/)
    assert.match(text, /Ohne Beleg: »Der Bestand wuchs um 12 %\.« – in der Datei \/work\/Bericht\.docx, Stelle: Absatz 3/)
    assert.match(text, /Entferne sie nur, wenn sie weder in den Quellen steht/)
    assert.match(text, /»<Name> \(korrigiert\)\.<Endung>«/)
    assert.match(text, /Umfang: nur die letzte Antwort und ihre Dateien\./)
    assert.doesNotMatch(text, /Lukas Maier/, "belegt is no finding")
    // the message stands in the chat as the user's own
    const frame = page.frames().find((f) => /__brain\/chat/.test(f.url()))
    await frame.waitForFunction(() => Array.from(document.querySelectorAll(".cv-msg")).some((m) => /korrigiere/.test(m.textContent)), null, { timeout: 4000 })
    // the other choice: all files of the chat
    await page.evaluate(() => { delete belState.fix["ses_a1 msg_2"]; belPopDraw(true) })
    await page.click("#bel-fix")
    await page.check('input[name="bel-fix-scope"][value="chat"]')
    await page.click("#bel-fix-go")
    for (let i = 0; i < 50 && sent.length < 2; i++) await page.waitForTimeout(50)
    assert.equal(sent.length, 2)
    assert.match(sent[1].body.text, /Umfang: alle Dateien dieses Chats/)
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})

// Bank feedback 24.12.2026: »Kann nicht angezeigt werden« stayed above the corrected view
test("a failed attempt at a view goes once the corrected one stands; a view of its own that fails says so", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui), now = Date.now()
  const block = (title, state) => "```brain-ansicht\n" + JSON.stringify({ title, state }) + "\n```"
  const say = (id, type, text) => type === "user" ? { id, type, text, time: { created: now } } : { id, type, content: [{ type: "text", text }], time: { created: now, completed: now } }
  try {
    srv.set({ messages: [say("m1", "user", "Mails?"), say("m2", "assistant", block("Mails", "invalid") + "\n\n" + block("Neueste Mails", "ok")),
      say("m3", "user", "Zwei?"), say("m4", "assistant", block("A", "invalid") + "\n\n" + block("B", "ok") + "\n\n" + block("C", "ok")), say("m5", "user", "Noch?"), say("m6", "assistant", block("D", "fixing"))] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 } })
    let fixing = 0
    await page.route("**/__brain/board", (r) => {
      const d = JSON.parse(JSON.parse(r.request().postData()).text)
      if (d.state === "fixing" && ++fixing > 1) return r.fulfill({ json: { state: "wait" } })
      return r.fulfill({ json: d.state === "ok" ? { state: "ok", message: d.title, index: 0, board: { title: d.title } } : { state: d.state, message: d.title, index: 0 } })
    })
    await page.route("**/__brain/board.js", (r) => r.fulfill({ contentType: "text/javascript", body: "window.drawBoard = (h, b) => { h.textContent = 'Ansicht ' + b.title }" }))
    await page.route("**/__brain/board.css", (r) => r.fulfill({ contentType: "text/css", body: "" }))
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForFunction(() => document.querySelectorAll(".cv-bv[data-sig]").length === 3 && document.querySelectorAll(".cv-bv[data-bad]").length === 3)
    const shown = () => page.$$eval(".cv-bv", (x) => x.filter((e) => e.offsetParent).map((e) => e.textContent))
    assert.deepEqual(await shown(), ["Ansicht Neueste Mails", "Kann nicht angezeigt werden", "Ansicht B", "Ansicht C", "Wird korrigiert …"])
    await page.waitForFunction(() => document.querySelectorAll(".cv-bv")[5].hidden, null, { timeout: 5000 })
  } finally { srv.close(); await b.close() }
})

// 24.12.2026, Mac and Windows: with the wheel or a trackpad the chat jumped back as soon as something was drawn again
test("slow scrolling keeps its place while answers are drawn again; a long table has no scroll window of its own", async (t) => {
  const pw = await import(process.env.PLAYWRIGHT_CORE || "playwright-core").catch(() => null)
  const engines = pw ? [await pw.webkit.launch().catch(() => null), await browser()].filter(Boolean) : []
  if (!engines.length) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const file = (n) => fs.readFileSync(new URL("../ansichten/skills/brain-ansichten/ui/" + n, import.meta.url), "utf8")
  const rows = Array.from({ length: 45 }, (_, i) => ({ k: "Kunde " + i, b: 1000 * i })), messages = []
  for (let i = 0; i < 8; i++) {
    messages.push({ id: "m" + i + "a", type: "user", text: "Frage " + i, time: { created: 1 } })
    messages.push({ id: "m" + i + "b", type: "assistant", time: { created: 1, completed: 2 }, content: [{ type: "text",
      text: "Davor\n\n```brain-ansicht\n" + JSON.stringify({ board: 1, title: "T" + i, data: { d: { columns: { k: "text", b: "money" }, rows } }, layout: [{ type: "table", data: "d" }] }) + "\n```\n\nDanach" }] })
  }
  for (const b of engines) {
    const srv = await start(ui)
    try {
      srv.set({ messages })
      const page = await b.newPage({ viewport: { width: 900, height: 700 } })
      await page.route("**/__brain/board", (r) => { const board = JSON.parse(JSON.parse(r.request().postData()).text); return r.fulfill({ json: { state: "ok", message: board.title, index: 0, board } }) })
      await page.route("**/__brain/board.js", (r) => r.fulfill({ contentType: "text/javascript", body: file("board.js") }))
      await page.route("**/__brain/board.css", (r) => r.fulfill({ contentType: "text/css", body: file("board.css") }))
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
      await page.waitForFunction(() => document.querySelectorAll(".cv-bv[data-sig]").length >= 3)
      await page.waitForTimeout(800)
      assert.ok(await page.$$eval(".cv-bv .bb-scroll", (x) => x.every((e) => e.scrollHeight <= e.clientHeight + 1)), "the table scrolls with the chat")
      // what the reader sees at the upper edge, and how far it moved
      const mark = () => page.evaluate(() => { const top = document.querySelector("#cv-scroll").getBoundingClientRect().top
        window.seen = [...document.querySelectorAll(".bb-scroll tr, .cv-text p")].find((e) => e.getBoundingClientRect().top >= top + 5); window.at = window.seen.getBoundingClientRect().top })
      await page.mouse.move(450, 350)
      for (let k = 0; k < 40; k++) {
        const step = k < 20 ? 2 : 30
        await mark()
        await page.mouse.wheel(0, -step)
        await page.waitForTimeout(20)
        if (k % 5 === 4) {
          await page.evaluate(() => { const l = [...document.querySelectorAll(".cv-msg:not(.cv-user)")].slice(-2).map((e) => e.getAttribute("data-id"))
            window.postMessage({ brain: "belege", session: "ses_custom", entries: l.map((messageID) => ({ kind: "pruefung", at: new Date().toISOString(), messageID, status: "fertig", art: "zitate", counts: { zitiert: 1 }, summary: "1 mit Quelle", aussagen: [], dateien: [] })) }, "*") })
          await page.waitForTimeout(40)
        }
        const moved = await page.evaluate(() => window.seen.isConnected ? window.seen.getBoundingClientRect().top - window.at : null)
        if (moved !== null) assert.ok(Math.abs(moved - step) < 6, `step ${k}: ${moved} instead of ${step}`)
      }
    } finally { srv.close(); await b.close() }
  }
})

test("a chat with several long rounds: Home, End and the arrow reach their end with one press; a page key's own movement is not cut off (mac-test, Beta 297)", async (t) => {
  const pw = await import(process.env.PLAYWRIGHT_CORE || "playwright-core").catch(() => null)
  const engines = pw ? [["webkit", await pw.webkit.launch().catch(() => null)], ["chrome", await pw.chromium.launch({ headless: true, executablePath: CHROME }).catch(() => null)]].filter((e) => e[1]) : []
  t.after(() => Promise.all(engines.map((e) => e[1].close())))
  if (!engines.length) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const file = (n) => fs.readFileSync(new URL("../ansichten/skills/brain-ansichten/ui/" + n, import.meta.url), "utf8")
  const rows = Array.from({ length: 45 }, (_, i) => ({ k: "Kunde " + i, b: 1000 * i })), messages = []
  for (let i = 0; i < 5; i++) {
    messages.push({ id: "m" + i + "a", type: "user", text: "Frage " + i, time: { created: 1 } })
    messages.push({ id: "m" + i + "b", type: "assistant", time: { created: 1, completed: 2 }, content: [{ type: "text",
      text: Array.from({ length: 90 }, (_, k) => `Absatz ${k} der Runde ${i}: ein erfundener Satz, der eine Zeile füllt.`).join("\n\n") + (i % 2 ? "\n\n```brain-ansicht\n" + JSON.stringify({ board: 1, title: "T" + i, data: { d: { columns: { k: "text", b: "money" }, rows } }, layout: [{ type: "table", data: "d" }] }) + "\n```\n\nDanach" : "") }] })
  }
  for (const [name, b] of engines) {
    const srv = await start(ui)
    try {
      srv.set({ messages })
      const page = await b.newPage({ viewport: { width: 900, height: 700 } })
      await page.route("**/__brain/board", (r) => { const board = JSON.parse(JSON.parse(r.request().postData()).text); return r.fulfill({ json: { state: "ok", message: board.title, index: 0, board } }) })
      await page.route("**/__brain/board.js", (r) => r.fulfill({ contentType: "text/javascript", body: file("board.js") }))
      await page.route("**/__brain/board.css", (r) => r.fulfill({ contentType: "text/css", body: file("board.css") }))
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
      await page.waitForFunction(() => document.querySelectorAll(".cv-msg").length === 10)
      await page.waitForTimeout(800)
      const left = () => page.evaluate(() => { const s = document.querySelector("#cv-scroll"); return { top: Math.round(s.scrollTop), end: Math.round(s.scrollHeight - s.clientHeight - s.scrollTop) } })
      // the place once nothing moves any more
      const rest = async () => { let a = await left(), same = 0
        for (let k = 0; k < 60 && same < 4; k++) { await page.waitForTimeout(100); const n = await left(); same = n.top === a.top && n.end === a.end ? same + 1 : 0; a = n }
        return a }
      const focus = () => page.mouse.click(450, 300)   // into the text, as a reader does: the keys go to the chat
      assert.ok((await left()).end <= 1, name + ": opens at the end")
      for (let k = 0; k < 3; k++) {
        await focus()
        await page.keyboard.press("Home")
        let r = await rest()
        assert.ok(r.top <= 1, `${name}: Home ${k} stops at ${r.top}`)
        assert.ok(await page.$eval('.cv-msg[data-id="m0a"]', (e) => /Frage 0/.test(e.textContent)), name + ": the first message is drawn")
        if (k === 1) await page.click("#cv-down"); else await page.keyboard.press("End")
        r = await rest()
        assert.ok(r.end <= 1, `${name}: ${k === 1 ? "the arrow" : "End"} ${k} stops ${r.end} before the end`)
      }
      // in the input Home and End belong to the text
      await page.fill("#cv-input", "abc")
      await page.keyboard.press("Home")
      assert.ok((await rest()).end <= 1, name + ": Home in the input leaves the chat where it is")
      // messages drawn again unchanged do not write the place: that cuts off a movement under way
      await page.evaluate(() => { const s = document.querySelector("#cv-scroll"); s.scrollTop = s.scrollHeight / 2 })
      await rest()
      const wrote = await page.evaluate(async () => {
        const s = document.querySelector("#cv-scroll"), d = Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop"); let n = 0
        Object.defineProperty(s, "scrollTop", { configurable: true, get() { return d.get.call(this) }, set(v) { n++; d.set.call(this, v) } })
        const l = [...document.querySelectorAll(".cv-msg:not(.cv-user):not([data-away])")].map((e) => e.getAttribute("data-id"))
        window.postMessage({ brain: "belege", session: "ses_custom", entries: l.map((messageID) => ({ kind: "pruefung", at: new Date().toISOString(), messageID, status: "laeuft" })) }, "*")
        s.scrollBy({ top: -3000, behavior: "smooth" })
        await new Promise((ok) => setTimeout(ok, 1500))
        delete s.scrollTop
        return n
      })
      assert.equal(wrote, 0, name + ": the place written although nothing moved")
    } finally { srv.close() }
  }
})

test("a running answer: one notch up or Page Up lets go of the end for good, down to the end follows again (mac-test, Beta 298)", async (t) => {
  const pw = await import(process.env.PLAYWRIGHT_CORE || "playwright-core").catch(() => null)
  const engines = pw ? [["webkit", await pw.webkit.launch().catch(() => null)], ["chrome", await pw.chromium.launch({ headless: true, executablePath: CHROME }).catch(() => null)]].filter((e) => e[1]) : []
  t.after(() => Promise.all(engines.map((e) => e[1].close())))
  if (!engines.length) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const old = Array.from({ length: 60 }, (_, k) => "Alter Absatz " + k).join("\n\n"), sessionID = "ses_custom", assistantMessageID = "m9"
  for (const [name, b] of engines) for (const how of ["wheel", "late", "PageUp"]) {
    const srv = await start(ui)
    let iv = null
    try {
      srv.set({ messages: [{ id: "m0a", type: "user", text: "Frage", time: { created: 1 } }, { id: "m0b", type: "assistant", time: { created: 1, completed: 2 }, content: [{ type: "text", text: old }] }] })
      const page = await b.newPage({ viewport: { width: 900, height: 700 } })
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=${sessionID}`)
      await page.waitForFunction(() => document.querySelectorAll(".cv-msg").length === 2)
      for (const e of ["execution.started", "step.started", "text.started"]) srv.event("session." + e, { sessionID, assistantMessageID, ordinal: 0 })
      let k = 0
      iv = setInterval(() => srv.event("session.text.delta", { sessionID, assistantMessageID, ordinal: 0, delta: `Zeile ${k++} einer langen Antwort.${k % 3 ? " " : "\n\n"}` }), 15)
      await page.waitForFunction(() => document.querySelector("#cv-scroll").scrollHeight > 3600, null, { timeout: 15000 })
      const pos = () => page.evaluate(() => { const s = document.querySelector("#cv-scroll"); return { top: s.scrollTop, left: s.scrollHeight - s.clientHeight - s.scrollTop } })
      assert.ok((await pos()).left <= 40, `${name}: follows the running answer`)
      await page.mouse.click(450, 300)
      if (how === "wheel") await page.mouse.wheel(0, -40)
      else if (how === "PageUp") await page.keyboard.press("PageUp")
      // the scroll event of the last write to the end, after the notch
      else await page.evaluate(() => { const s = document.querySelector("#cv-scroll"); s.dispatchEvent(new WheelEvent("wheel", { deltaY: -40, bubbles: true })); s.scrollTop = s.scrollHeight; s.dispatchEvent(new Event("scroll")) })
      await page.waitForTimeout(700)
      const a = await pos()
      await page.waitForTimeout(900)
      const c = await pos()
      assert.ok(Math.abs(c.top - a.top) < 2 && c.left > a.left + 100, `${name}, ${how}: thrown back from ${a.top} to ${c.top}`)
      for (let i = 0; i < 12; i++) { await page.mouse.wheel(0, 2000); await page.waitForTimeout(40) }
      await page.waitForTimeout(900)
      assert.ok((await pos()).left <= 80, `${name}, ${how}: at the end again it follows`)
      await page.close()
    } finally { clearInterval(iv); srv.close() }
  }
})

test("a running answer grows in place: what is written stays the same element, a list that ends takes nobody along (mac- and win-test, Beta 299)", async (t) => {
  const pw = await import(process.env.PLAYWRIGHT_CORE || "playwright-core").catch(() => null)
  const engines = pw ? [["webkit", await pw.webkit.launch().catch(() => null)], ["chrome", await pw.chromium.launch({ headless: true, executablePath: CHROME }).catch(() => null)]].filter((e) => e[1]) : []
  t.after(() => Promise.all(engines.map((e) => e[1].close())))
  if (!engines.length) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const sessionID = "ses_custom", assistantMessageID = "m9"
  const rich = "# Titel\n\nEin **fetter** Satz mit `code` und [Link](https://example.org/a).\nZweite Zeile.\n\n1. Eins\n2. Zwei\n   - innen a\n   - innen *b*\n\n3. Drei\n\n- [ ] offen\n- [x] fertig\n\n> Ein Zitat\n> geht weiter\n\n| A | B |\n|---|---:|\n| x | 1 |\n| y | 2 |\n\n```js\nconst a = 1\n\nconst b = '<b>'\n```\n\nDanach ein Absatz.\n\n---\n\n12. Zwölf\n\n13. Dreizehn & Schluss"
  for (const [name, b] of engines) {
    const srv = await start(ui)
    let iv = null
    try {
      srv.set({ messages: [{ id: "m0a", type: "user", text: "Frage", time: { created: 1 } }] })
      const open = async () => {
        const page = await b.newPage({ viewport: { width: 900, height: 700 } })
        await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=${sessionID}`)
        await page.waitForFunction(() => document.querySelectorAll(".cv-msg").length === 1)
        await page.waitForTimeout(300)
        for (const e of ["execution.started", "step.started", "text.started"]) srv.event("session." + e, { sessionID, assistantMessageID, ordinal: 0 })
        await page.waitForSelector(".cv-text[data-live]", { state: "attached" })
        return page
      }
      const delta = (d) => srv.event("session.text.delta", { sessionID, assistantMessageID, ordinal: 0, delta: d })
      // 1. piece by piece it is exactly what drawing it anew gives
      let page = await open()
      for (const size of [3, 11]) {
        if (size === 11) { await page.close(); page = await open() }
        for (let at = 0; at < rich.length; at += size) {
          delta(rich.slice(at, at + size))
          const n = Math.min(at + size, rich.length)
          const r = await page.evaluate(async ({ text, first }) => {
            const md = window.brainMarkdown, box = document.querySelector(".cv-text[data-live]")
            if (first) window.want = { from: 0, done: "" }
            const w = window.want, b = Math.max(w.from, md.safeBoundary(text))
            if (b > w.from) { w.done += md.render(text.slice(w.from, b)); w.from = b }
            const d = document.createElement("div"); d.innerHTML = w.done + md.render(text.slice(b))
            for (let k = 0; k < 60 && box.innerHTML !== d.innerHTML; k++) await new Promise((ok) => setTimeout(ok, 10))
            return { got: box.innerHTML, want: d.innerHTML }
          }, { text: rich.slice(0, n), first: at === 0 })
          assert.equal(r.got, r.want, `${name}, pieces of ${size}, after ${n} characters`)
        }
      }
      await page.close()
      // 2. a long list, open for seconds, then ended by a piece that stops at a blank line
      page = await open()
      const begin = (n) => `${n}. Ein kurzer erfun`, rest = "dener Satz über Musik.\n\n"
      let k = 1, ends = 0
      delta(begin(1))
      const item = () => { k++; delta(rest + begin(k)) }
      while (k < 80) { item(); await new Promise((ok) => setTimeout(ok, 8)) }
      await page.waitForFunction(() => document.querySelectorAll(".cv-text[data-live] li").length >= 80)
      await page.evaluate(() => { window.kept = document.querySelectorAll(".cv-text[data-live] li")[40] })
      await page.mouse.move(450, 300)
      iv = setInterval(() => { if (k % 30 === 0) { ends++; delta(rest); k++; delta(begin(k)) } else item() }, 40)
      await page.waitForTimeout(200)
      await page.mouse.wheel(0, -600)
      await page.waitForTimeout(900)
      const pos = () => page.evaluate(() => document.querySelector("#cv-scroll").scrollTop)
      const a = await pos()
      const until = ends + 2
      while (ends < until) await page.waitForTimeout(100)
      await page.waitForTimeout(300)
      assert.ok(Math.abs(await pos() - a) < 2, `${name}: from ${a} to ${await pos()} without the reader`)
      assert.ok(await page.evaluate(() => window.kept.isConnected), name + ": a finished line stays the same element")
      await page.close()
    } finally { clearInterval(iv); srv.close() }
  }
})

test("a running answer: a chat that gets shorter and grows again is still followed, the scroll bar and a finger let go (mac-test, Beta 300)", async (t) => {
  const pw = await import(process.env.PLAYWRIGHT_CORE || "playwright-core").catch(() => null)
  const engines = pw ? [["webkit", await pw.webkit.launch().catch(() => null)], ["chrome", await pw.chromium.launch({ headless: true, executablePath: CHROME }).catch(() => null)]].filter((e) => e[1]) : []
  t.after(() => Promise.all(engines.map((e) => e[1].close())))
  if (!engines.length) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const old = Array.from({ length: 60 }, (_, k) => "Alter Absatz " + k).join("\n\n"), sessionID = "ses_custom", assistantMessageID = "m9"
  for (const [name, b] of engines) for (const how of ["shorter", "bar", "finger"]) {
    const srv = await start(ui)
    let iv = null
    try {
      srv.set({ messages: [{ id: "m0a", type: "user", text: "Frage", time: { created: 1 } }, { id: "m0b", type: "assistant", time: { created: 1, completed: 2 }, content: [{ type: "text", text: old }] }] })
      const page = await b.newPage({ viewport: { width: 900, height: 700 } })
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=${sessionID}`)
      await page.waitForFunction(() => document.querySelectorAll(".cv-msg").length === 2)
      for (const e of ["execution.started", "step.started", "text.started"]) srv.event("session." + e, { sessionID, assistantMessageID, ordinal: 0 })
      let k = 0
      const write = () => { iv = setInterval(() => srv.event("session.text.delta", { sessionID, assistantMessageID, ordinal: 0, delta: `Zeile ${k++} einer langen Antwort.\n\n` }), 40) }
      write()
      await page.waitForTimeout(800)
      const left = () => page.evaluate(() => { const s = document.querySelector("#cv-scroll"); return s.scrollHeight - s.clientHeight - s.scrollTop })
      const move = (how) => page.evaluate((how) => {
        const s = document.querySelector("#cv-scroll"), old = document.querySelectorAll(".cv-msg")[1]
        if (how === "shorter") {
          // the text of a view gives way to its short placeholder, then the view comes, all before the next scroll event
          old.style.display = "none"; void s.scrollTop
          const v = document.createElement("div"); v.style.height = "9000px"; old.after(v); void s.scrollTop
          return
        }
        if (how === "bar") s.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, buttons: 1 }))
        else for (const [type, y] of [["touchstart", 300], ["touchmove", 340]]) { const e = new Event(type, { bubbles: true }); e.touches = [{ clientY: y }]; s.dispatchEvent(e) }
        s.scrollTop -= 200
      }, how)
      await move(how)
      await page.waitForTimeout(700)
      const a = await left()
      if (how === "shorter") assert.ok(a <= 80, `${name}: stays behind by ${a} though nobody scrolled`)
      else assert.ok(a > 250, `${name}, ${how}: pulled back to the end (${a})`)
      await page.close()
    } finally { clearInterval(iv); srv.close() }
  }
})

test("window: a check that ends while its list is being fetched stays (mac-test, Beta 294: »Noch nichts geprüft« beside a red marker)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    let hold = null
    await page.route("**/api/belege?*", async (r) => { if (hold) await hold; await r.fulfill({ json: { entries: [], berichte: [] } }) })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    await page.waitForFunction(() => document.querySelector("#chat-belege") && !belState.loading.ses_a1, null, { timeout: 8000 })
    let release
    hold = new Promise((ok) => { release = ok })
    await page.evaluate(() => { belLoad("ses_a1") })
    srv.windowEvent("belege", { sessionID: "ses_a1", entry: BEL_FULL(Date.now(), { messageID: "msg_002" }) })
    await page.waitForFunction(() => document.querySelector("#chat-belege.sec-locked"), null, { timeout: 4000 })
    release()
    await page.waitForFunction(() => !belState.loading.ses_a1)
    assert.ok(await page.$("#chat-belege.sec-locked"), "the finding is still there")
    await page.click("#chat-belege")
    assert.match(await page.textContent("#popup .bel-total"), /^Geprüft: /)
  } finally { srv.close(); await b.close() }
})

test("chat view: an unchecked content marks »Nicht verwenden«; stopping the chat closes the question (win-test, Beta 296)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    srv.set({ fragen: [{ id: "inh-m1", items: [{ id: "0", art: "inhalt", quelle: "Mail", erklaerung: [], frage: "Diese Mail konnte nicht geprüft werden. Für den Assistenten verwenden?" }] }], fragenFrom: Date.now() })
    const page = await b.newPage(), said = []
    await page.route("**/api/session/active*", (r) => r.fulfill({ json: { data: { ses_empty: { type: "running" } } } }))
    page.on("request", (r) => { if (r.method() === "POST") said.push(r.url().replace(/^.*?127\.0\.0\.1:\d+/, "") + " " + (r.postData() || "")) })
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForSelector(".cv-frage", { timeout: 8000 })
    assert.equal(await page.textContent(".cv-frage .cv-primary"), "Nicht verwenden")
    assert.equal(await page.evaluate(() => document.activeElement.getAttribute("data-a")), "nein")
    await page.waitForFunction(() => /Anhalten|Stopp|Abbrechen/i.test(document.querySelector("#cv-box button[type=submit]")?.getAttribute("aria-label") || document.querySelector("#cv-box button[type=submit]")?.title || ""), null, { timeout: 5000 })
    await page.click("#cv-box button[type=submit]")
    await page.waitForFunction(() => !document.querySelector(".cv-frage"), null, { timeout: 4000 })
    const stopped = said.findIndex((x) => x.includes("/interrupt")), no = said.findIndex((x) => x.includes("inh-m1") && x.includes('"nein"'))
    assert.ok(stopped >= 0 && no > stopped, JSON.stringify(said).slice(0, 600))
  } finally { srv.close(); await b.close() }
})

test("chat view: a command shows what the person typed, not the text written out for the model (win-test, Beta 307)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const user = (id, text) => ({ id, type: "user", text, time: { created: 1 } })
    srv.set({ messages: [
      user("msg_001", "<!-- opencode4brain: tiefe -->\nLade den Skill »tiefenrecherche« und folge ihm für diese Frage: Wie stehen die Zinsen?\n"),
      user("msg_002", "<!-- opencode4brain: tiefe -->\nLade den Skill »gremium« und folge ihm für diese Frage: Fix oder variabel?"),
      user("msg_003", "<!-- opencode4brain: belege -->\nbericht.docx"),
      user("msg_004", "Was heißt <!-- opencode4brain: tiefe --> in dieser Datei?"),
    ] })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForFunction(() => document.querySelectorAll(".cv-user .cv-bubble").length === 4, null, { timeout: 8000 })
    assert.deepEqual(await page.$$eval(".cv-user .cv-bubble", (l) => l.map((e) => e.textContent.trim())),
      ["/tiefenrecherche Wie stehen die Zinsen?", "/gremium Fix oder variabel?", "bericht.docx", "Was heißt <!-- opencode4brain: tiefe --> in dieser Datei?"])
  } finally { srv.close(); await b.close() }
})

test("a KI-Applikation whose run ended while another page was open shows its data on return; an overtaken answer changes nothing (mac-test, Beta 307)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const page = await b.newPage({ viewport: { width: 1400, height: 900 } })
    const agent = { key: "local:abn", id: "abn", name: "Probe", board: { blocks: [] }, output: { type: "board" } }
    const empty = { agent, states: [], running: false, installed: true }
    const at = "2026-12-25T18:00:00Z", full = { ...empty, states: [{ id: "s1", at }], state: { id: "s1", at, data: {} } }
    let answer = empty, hold = null
    await page.route(/\/api\/board\?/, async (r) => { const mine = answer, wait = hold; if (wait) await wait; await r.fulfill({ json: mine }) })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    const says = (re) => page.waitForFunction((x) => new RegExp(x).test(document.querySelector("#main").textContent), re, { timeout: 5000 })
    await page.evaluate(() => go({ kind: "board", id: "local:abn" }))
    await says("Noch keine Daten")
    await page.evaluate(() => go({ kind: "boards" }))
    answer = full
    await page.evaluate(() => go({ kind: "board", id: "local:abn" }))
    await says("Stand 25\\.12\\.2026")
    // asked before the end of the run, answered after the newer question
    let release
    hold = new Promise((ok) => { release = ok }); answer = empty
    await page.evaluate(() => { window.late = loadBoard("local:abn") })
    await page.waitForTimeout(100)
    hold = null; answer = full
    await page.evaluate(() => loadBoard("local:abn"))
    release()
    await page.evaluate(() => window.late)
    assert.match(await page.textContent("#main"), /Stand 25\.12\.2026/)
  } finally { srv.close(); await b.close() }
})

test("chat view: the menus of model and thinking explain the chosen row, then the one under the mouse or the keyboard (operator, 2026-12-27)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const page = await b.newPage({ viewport: { width: 900, height: 700 } })
    const sent = []
    await page.route("**/api/model*", (r) => r.fulfill({ json: [["lyric-4", "Lyric"], ["rhapsody-4.1", "Rhapsody 4.1"], ["saga-3.5", "Saga"], ["zz-1", "Neuling"]].map(([id, name]) => ({ id, name, providerID: "brain", variants: ["high", "none"] })) }))
    await page.route("**/api/config*", (r) => r.fulfill({ json: [{ info: { model: { providerID: "brain", model: "rhapsody-4.1" } } }] }))
    await page.route("**/api/session/*/model", (r) => { sent.push(r.request().postDataJSON()); return r.fulfill({ json: {} }) })
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForFunction(() => { const v = document.querySelector("#cv-variant"); return v && v.style.display !== "none" })
    const about = () => page.textContent(".cv-menu-about"), row = (n) => page.locator("#cv-menu button", { hasText: n })
    const top = async () => Math.round((await row(/^(Lyric|Standard)/).boundingBox()).y)
    await page.click("#cv-model")
    assert.match(await about(), /^Vielseitig/) // the chosen one, its name with a version
    assert.deepEqual(await page.$$eval("#cv-menu .cv-menu-tag", (x) => x.map((e) => e.parentNode.textContent)), ["Rhapsody 4.1Empfohlen", "SagaDeutlich teurer"])
    const y = await top()
    await row("Lyric").hover()
    assert.match(await about(), /fremdsprachige/)
    assert.equal(await top(), y) // no row moves
    await row("Neuling").hover()
    assert.equal(await about(), "") // no text for it: nothing made up
    assert.equal(await top(), y)
    await page.mouse.move(5, 5)
    assert.match(await about(), /^Vielseitig/)
    // no text says where a model comes from
    for (const n of ["Lyric", "Rhapsody", "Saga"]) { await row(n).hover(); assert.doesNotMatch(await about(), /Anbieter|europ|china|amerik/i) }
    await row("Lyric").click()
    assert.equal(await page.textContent("#cv-model"), "Lyric")
    assert.deepEqual(sent.pop(), { model: { id: "lyric-4", providerID: "brain" } })
    await page.click("#cv-variant")
    assert.match(await about(), /^Die übliche Einstellung/)
    assert.deepEqual(await page.$$eval("#cv-menu .cv-menu-name", (x) => x.map((e) => e.textContent)), ["Standard", "Aus", "Viel"])
    await page.keyboard.press("ArrowDown")
    assert.match(await about(), /^Antwortet sofort/)
    await page.keyboard.press("ArrowDown")
    assert.match(await about(), /kostet mehr/)
    await page.keyboard.press("Enter")
    assert.equal(await page.textContent("#cv-variant"), "Denken: viel")
    assert.deepEqual(sent.pop(), { model: { id: "lyric-4", providerID: "brain", variant: "high" } })
  } finally { srv.close(); await b.close() }
})

test("popover of the quick check: the cited sources head their claims, never »Ohne Quelle« beside »mit Quelle« (both VMs, Beta 319)", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const z = (name, over = {}) => ({ name, stand: "gelesen", teil: "", ...over })
    const aussagen = [
      { id: "s0", text: "Der Umsatz lag bei 4,35 Mio. Euro.", status: "zitiert", zitate: [z("quartalsbericht.pdf", { path: "/work/quartalsbericht.pdf", ort: "S. 2", page: 2 }), z("notiz.md", { path: "/work/notiz.md", ort: "Abschnitt Zahlen" })] },
      { id: "s1", text: "Der Leitzins liegt bei 2,75 %.", status: "zitiert", zitate: [z("EZB", { adresse: "https://ecb.europa.eu/x" })] },
      { id: "s2", text: "Die Summe beträgt 2.500 Euro.", status: "zitiert" },
      { id: "s3", text: "Personal kostet 1.200 Euro.", status: "zitiert", zitate: [z("plan.xlsx", { path: "/work/plan.xlsx", ort: "via Analyse, excel.py" })] },
      { id: "s4", text: "Beta zahlt 5 %.", status: "ungelesen", zitate: [z("quartalsbericht.pdf", { path: "/work/quartalsbericht.pdf" }), z("fremd.docx", { stand: "ungelesen", ort: "§ 4" })] },
      { id: "s5", text: "Gamma zahlt 6 %.", status: "ohne" }]
    const entry = { kind: "pruefung", art: "zitate", at: new Date().toISOString(), messageID: "msg_002", status: "fertig", counts: { belegt: 0, ohne: 1, widerspruch: 0, zitiert: 4, ungelesen: 1 }, summary: "", aussagen, dateien: [], geprueft: 6, gesamt: 6 }
    srv.set({ belege: { entries: [entry], berichte: [] } })
    const page = await b.newPage({ viewport: { width: 1200, height: 800 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
    await page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege.sec-locked"), null, { timeout: 8000 })
    await page.click("#chat-belege")
    await page.waitForSelector("#popup.bel-pop", { timeout: 4000 })
    const groups = () => page.$$eval("#popup .bel-group", (x) => x.map((g) => [g.querySelector(".bel-group-head").textContent, [...g.querySelectorAll(".bel-item")].map((i) => i.querySelector(".bel-claim").textContent + ((i.querySelector(".bel-where") || {}).textContent ? " | " + i.querySelector(".bel-where").textContent : ""))]))
    assert.deepEqual((await groups()).sort(), [["Ohne Quelle", ["Gamma zahlt 6 %."]], ["Quelle: fremd.docx", ["Beta zahlt 5 %. | § 4 · auch: quartalsbericht.pdf"]]])
    await page.click('#popup .bel-chip[data-f="zitiert"]')
    await page.waitForFunction(() => document.querySelector('#popup .bel-chip[data-f="zitiert"][aria-pressed="true"]'))
    if (process.env.ZITATE_BILDER) await page.screenshot({ path: process.env.ZITATE_BILDER + "/popover.png" })
    assert.deepEqual((await groups()).sort(), [["Aus den gelesenen Unterlagen", ["Die Summe beträgt 2.500 Euro."]], ["Quelle: EZB", ["Der Leitzins liegt bei 2,75 %."]],
      ["Quelle: plan.xlsx", ["Personal kostet 1.200 Euro."]], ["Quelle: quartalsbericht.pdf", ["Der Umsatz lag bei 4,35 Mio. Euro. | S. 2 · auch: notiz.md, Abschnitt Zahlen"]]])
  } finally {
    srv.close()
    await b.close()
  }
})
