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

test("chat view: the strip »Belege« under its answer, collapsed with the counts, open with quotes and a red contradiction", async (t) => {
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
    const send = (entries) => page.evaluate((entries) => window.postMessage({ brain: "belege", session: "ses_custom", entries }, "*"), entries)
    await send([{ kind: "laeuft", messageID: "msg_2" }])
    await page.waitForSelector(".cv-bel-running", { timeout: 4000 })
    assert.equal(await page.$eval(".cv-bel", (e) => e.textContent), "Belege werden geprüft …")
    await send([{ kind: "pruefung", at: new Date().toISOString(), messageID: "msg_2", status: "fertig", counts: { belegt: 1, ohne: 0, widerspruch: 1 },
      summary: "1 belegt · 1 Widerspruch",
      aussagen: [
        { text: "Der Umsatz stieg auf 4,53 Mio. Euro.", status: "widerspruch", quote: { text: "Der Umsatz stieg auf 4,35 Mio. Euro.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 2, line: 14 } },
        { text: "Verantwortlich ist Lukas Maier.", status: "belegt", quote: { text: "Verantwortlich ist Lukas Maier.", path: "/work/bericht.pdf", name: "bericht.pdf", page: 3 } },
      ],
      dateien: [{ file: "/work/planung.xlsx", status: "fertig", befunde: [{ art: "summe", where: "Blatt Q1, B11", text: "Summe 1.250, gerechnet 1.200" }] }] }])
    await page.waitForFunction(() => document.querySelector(".cv-bel-head") && /Widerspruch/.test(document.querySelector(".cv-bel-head").textContent), null, { timeout: 4000 })
    assert.equal(await page.$eval(".cv-bel-head", (e) => e.textContent), "Belege: 1 belegt · 1 Widerspruch")
    assert.equal(await page.$$eval(".cv-bel-list", (x) => x.length), 0, "collapsed")
    await page.click(".cv-bel-head")
    await page.waitForSelector(".cv-bel-list", { timeout: 4000 })
    const items = await page.$$eval(".cv-bel-list > li", (x) => x.map((e) => e.className + " | " + e.textContent))
    assert.match(items[0], /cv-bel-widerspruch \| Widerspruch Der Umsatz stieg auf 4,53 Mio\. Euro\.Die Quelle sagt: „Der Umsatz stieg auf 4,35 Mio\. Euro\.“ – bericht\.pdf, S\. 2/)
    assert.match(items[1], /cv-bel-belegt \| belegt Verantwortlich ist Lukas Maier\..*S\. 3/)
    assert.match(items[2], /planung\.xlsx.*Blatt Q1, B11: Summe 1\.250, gerechnet 1\.200/)
    assert.deepEqual(await page.$$eval(".cv-bel-list a", (x) => x.map((a) => a.getAttribute("data-href"))), ["/work/bericht.pdf", "/work/bericht.pdf", "/work/planung.xlsx"])
    // in red: the contradiction's quote takes the error colour
    const colors = await page.$eval(".cv-bel-widerspruch .cv-bel-quote", (e) => [getComputedStyle(e).color, getComputedStyle(document.querySelector(".cv-bel-belegt .cv-bel-quote")).color])
    assert.notEqual(colors[0], colors[1])
    // »Gründlich prüfen«: the cost first (the Prüfer's prices from the window), then the command
    const sentCommands = []
    await page.route("**/api/session/*/command", async (route) => { sentCommands.push(JSON.parse(route.request().postData())); await route.fulfill({ status: 200, contentType: "application/json", body: "{}" }) })
    await page.evaluate(() => window.postMessage({ brain: "belege", session: "ses_custom", entries: [], prices: { input: 0.064, output: 0.386 } }, "*"))
    await page.click(".cv-bel-detail")
    await page.waitForSelector(".cv-bel-ask", { timeout: 4000 })
    assert.match(await page.$eval(".cv-bel-ask", (e) => e.textContent), /^Gründlich prüfen kostet etwa 0,\d ct\. Starten\?PrüfenAbbrechen$/)
    await page.click(".cv-bel-no")
    await page.waitForSelector(".cv-bel-detail", { timeout: 4000 })
    assert.equal(sentCommands.length, 0, "»Abbrechen« starts nothing")
    await page.click(".cv-bel-detail")
    await page.click(".cv-bel-go")
    await page.waitForSelector(".cv-bel-state", { timeout: 4000 })
    for (let i = 0; i < 50 && !sentCommands.length; i++) await page.waitForTimeout(50)
    assert.deepEqual(sentCommands, [{ name: "belege-pruefer", text: "Prüfauftrag msg_2" }])
    // an answer without any source: »ohne Quelle« with the note
    await send([{ kind: "pruefung", at: new Date(Date.now() + 1000).toISOString(), messageID: "msg_2", status: "fertig", quellenlos: true, counts: { belegt: 0, ohne: 1, widerspruch: 0 },
      summary: "1 Aussage ohne Quelle", aussagen: [{ text: "Der Leitzins liegt bei 4,5 %.", status: "ohne" }], dateien: [] }])
    await page.waitForFunction(() => /ohne Quelle/.test(document.querySelector(".cv-bel-head").textContent), null, { timeout: 4000 })
    assert.equal(await page.$eval(".cv-bel-note", (e) => e.textContent), "Diese Aussagen stammen nicht aus gelesenen Unterlagen.")
    assert.equal(await page.$eval(".cv-bel-ohne .cv-bel-tag", (e) => e.textContent), "ohne Quelle")
    await page.close()
  } finally {
    srv.close()
    await b.close()
  }
})
