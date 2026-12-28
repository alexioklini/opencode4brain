// Citations in the chat view: small numbers, the card with the quote, the source at its place.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const at = (p) => fileURLToPath(new URL(p, import.meta.url))
const own = at("../tools/themes/node_modules/playwright-core/index.mjs")
const where = process.env.PLAYWRIGHT_CORE || (fs.existsSync(own) ? own : "")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
const R = "/Users/x/Akten/richtlinie.md"
const answer = [
  'Die Laufzeit beträgt höchstens 20 Jahre [Quelle: richtlinie.md, Abschnitt Laufzeit]. Der Leitzins liegt bei 2,75 % [Quelle: EZB, https://ecb.europa.eu/x.html].', "",
  "| Punkt | Wert | Quelle |", "|---|---|---|", '| Beleihung | 85 % | [Quelle: fremd.docx, § 4] |', "", 'Personal kostet 1.200 Tsd. € [Quelle: .opencode/files/plan.werte.1a2b3c4d.md, via Analyse, excel.py].', "", "Gamma zahlt 6 Prozent Zinsen."].join("\n")
const Z1 = { name: "richtlinie.md", ort: "Abschnitt Laufzeit", text: "Die Laufzeit gewerblicher Kredite beträgt höchstens 20 Jahre.", stand: "gelesen", path: R, line: 5 }
const entry = { kind: "pruefung", art: "zitate", at: new Date().toISOString(), messageID: "msg_2", status: "fertig", counts: { belegt: 0, ohne: 0, widerspruch: 0, zitiert: 2, ungelesen: 1 }, aussagen: [
  { id: "s0", text: "Die Laufzeit beträgt höchstens 20 Jahre.", status: "zitiert", zitate: [Z1] },
  { id: "s1", text: "Der Leitzins liegt bei 2,75 %.", status: "zitiert", zitate: [{ name: "EZB", adresse: "https://ecb.europa.eu/x.html", stand: "gelesen" }] },
  { id: "s2", text: "Beleihung – 85 %.", status: "ungelesen", zitate: [{ name: "fremd.docx", ort: "§ 4", stand: "ungelesen" }] },
  { id: "s3", text: "Personal kostet 1.200 Tsd. €.", status: "zitiert", zitate: [{ name: "plan.xlsx", wie: ".opencode/files/plan.werte.1a2b3c4d.md", ort: "via Analyse, excel.py", text: "Personal – 1200", stand: "gelesen", path: "/Users/x/Akten/plan.xlsx" }] },
  { id: "s4", text: "Gamma zahlt 6 Prozent Zinsen.", status: "ohne" }] }

test("citations: numbers counted per answer, the card with the quote and what the check found, the source opened at the words", async (t) => {
  if (!where || !fs.existsSync(CHROME)) return t.skip("no browser")
  const pw = await import(where), { start } = await import("../tools/themes/server.mjs")
  const b = await pw.chromium.launch({ executablePath: CHROME }), srv = await start(at("../setup/ui"))
  const shot = async (page, name) => { if (process.env.ZITATE_BILDER) await page.screenshot({ path: process.env.ZITATE_BILDER + "/" + name + ".png" }) }
  try {
    srv.set({ files: { [R]: { art: "text", inhalt: { art: "text", text: "# Richtlinie\n\n" + "Füllzeile.\n\n".repeat(60) + "Die **Laufzeit** gewerblicher Kredite beträgt höchstens 20 Jahre.\n\n" + "Ende.\n\n".repeat(60) } } },
      messages: [{ id: "msg_1", type: "user", text: "Was sagt die Richtlinie?", time: { created: Date.now() - 9000 } },
        { id: "msg_2", type: "assistant", content: [{ type: "text", text: answer }], time: { created: Date.now() - 8000, completed: Date.now() - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 820, height: 640 } }), errors = []
    page.on("pageerror", (e) => errors.push(String(e)))
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForFunction(() => document.querySelectorAll(".cv-cite").length === 4)
    assert.ok(!(await page.textContent(".cv-msg:last-of-type .cv-text")).includes("[Quelle"))
    await page.evaluate(() => { window.said = []; window.addEventListener("message", (e) => window.said.push(e.data)) })
    await page.evaluate((e) => window.postMessage({ brain: "belege", session: "ses_custom", entries: [e] }, "*"), entry)
    await page.waitForSelector('.cv-cite[data-stand="ungelesen"]')
    // the sentences are found and underlined all the same
    assert.equal(await page.$$eval('.cv-bel-u[data-n="0"]', (x) => x.map((e) => e.textContent).join("")), "Die Laufzeit beträgt höchstens 20 Jahre.")
    await page.mouse.move(5, 5)
    await shot(page, "chat")
    await page.click(".cv-cite >> nth=0")
    // no hint of the system over the card (WebKit showed it after the click, mac-test Beta 318)
    assert.equal(await page.getAttribute(".cv-cite >> nth=0", "title"), null)
    assert.equal(await page.getAttribute(".cv-cite >> nth=0", "aria-label"), "Quelle: richtlinie.md, Abschnitt Laufzeit")
    const card = () => page.$eval(".cv-cite-card", (c) => [...c.children].map((x) => x.textContent))
    assert.deepEqual(await card(), ["richtlinie.md", "Abschnitt Laufzeit", "Passende Stelle:", Z1.text, "Im Dokument zeigen"])
    await shot(page, "karte")
    await page.click(".cv-cite-go")
    await page.waitForSelector(".vs-over mark.vs-mark")
    assert.equal(await page.$$eval(".vs-over mark", (x) => x.map((e) => e.textContent).join("")), "Die Laufzeit gewerblicher Kredite beträgt höchstens 20 Jahre")
    await page.waitForFunction(() => { const r = document.querySelector(".vs-over mark").getBoundingClientRect(); return r.top > 0 && r.bottom < innerHeight })
    await shot(page, "quelle")
    await page.keyboard.press("Escape")
    await page.waitForFunction(() => !document.querySelector(".vs-over"))
    // a click on a statement with a source is a click on text; one without still opens »Belege«
    const opened = () => page.evaluate(() => window.said.filter((x) => x && x.brain === "belege-open").length)
    await page.click('.cv-bel-u[data-n="0"]')
    await page.waitForTimeout(100)
    assert.equal(await opened(), 0)
    assert.equal(await page.$eval('.cv-bel-u[data-n="0"]', (e) => getComputedStyle(e).cursor + " " + e.tabIndex), "auto -1")
    await page.hover('.cv-bel-u[data-n="4"]')
    assert.equal(await page.textContent(".cv-bel-tip-quote"), "Die Antwort nennt dafür keine Quelle.")
    await page.click('.cv-bel-u[data-n="4"]')
    await page.waitForFunction(() => window.said.some((x) => x && x.brain === "belege-open" && x.claim === 4))
    // a web page opens through the window; a source never read says so; Escape closes the card
    await page.click(".cv-cite >> nth=1")
    await page.click(".cv-cite-go")
    await page.waitForFunction(() => window.said.some((x) => x.brain === "link" && x.url === "https://ecb.europa.eu/x.html"))
    await page.focus(".cv-cite >> nth=2")
    await page.keyboard.press("Enter")
    assert.ok((await card()).includes("Diese Quelle wurde in diesem Chat nicht gelesen."))
    await shot(page, "fehlt")
    await page.keyboard.press("Escape")
    assert.equal(await page.$(".cv-cite-card"), null)
    await page.click(".cv-cite >> nth=3")
    assert.deepEqual(await card(), ["plan.xlsx", "Passende Stelle:", "Personal – 1200", "Im Dokument zeigen"])
    await page.keyboard.press("Escape")
    // copied: the source in brackets instead of the number
    const copied = await page.evaluate(() => {
      const p = document.querySelector(".cv-msg:last-of-type .cv-text p") || document.querySelector(".cv-text p"), r = document.createRange(), s = getSelection()
      r.selectNodeContents(document.querySelector(".cv-cite").closest("p")); s.removeAllRanges(); s.addRange(r)
      const d = new DataTransfer(); document.dispatchEvent(new ClipboardEvent("copy", { clipboardData: d, bubbles: true, cancelable: true })); return d.getData("text/plain")
    })
    assert.equal(copied.trim(), "Die Laufzeit beträgt höchstens 20 Jahre (richtlinie.md, Abschnitt Laufzeit). Der Leitzins liegt bei 2,75 % (EZB, https://ecb.europa.eu/x.html).")
    // a narrow table breaks between words, never inside one
    const whole = await page.$eval(".cv-table table", (t) => {
      t.parentNode.style.width = "120px"
      const r = document.createRange(); r.selectNodeContents(t.tBodies[0].rows[0].cells[0]); return [r.getClientRects().length, t.parentNode.scrollWidth > 120]
    })
    assert.deepEqual(whole, [1, true])
    assert.deepEqual(errors, [])
  } finally {
    srv.close()
    await b.close()
  }
})
